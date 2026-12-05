//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"networktoolkit/internal/capture"
	"networktoolkit/internal/platform"
)

// Capture on Windows versions without Packet Monitor (Windows Server 2016 and
// Windows 10 before 2004): "netsh trace" turns on Windows' own NDIS packet
// capture and records a bounded circular ETL file; after Stop the file is read
// with the Windows event trace API (OpenTrace/ProcessTrace, present on every
// supported Windows) and its packet events become records. Nothing is
// installed: netsh.exe and the ndiscap filter ship with Windows.

func packetNetshAvailable() bool {
	if localSystemDirectoryError != nil {
		return false
	}
	info, e := os.Stat(filepath.Join(localSystemDirectory, "netsh.exe"))
	return e == nil && !info.IsDir()
}

var packetNetshRun = func(ctx context.Context, timeout time.Duration, args ...string) (string, error) {
	child, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(child, filepath.Join(localSystemDirectory, "netsh.exe"), args...)
	platform.ConfigureCommand(cmd)
	var out localOutputBuffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	e := cmd.Run()
	text := string(out.data)
	if decoded, _, err := localDecodeLegacy(out.data); err == nil {
		text = decoded
	}
	text = strings.TrimSpace(text)
	if e != nil {
		if text == "" {
			text = e.Error()
		}
		return text, fmt.Errorf("Windows network tracing (netsh trace %s) failed: %s", args[1], text)
	}
	return text, nil
}

// packetNetshStartArgs are the arguments of "netsh trace start". A trace of
// packets only: no scenario, no report or correlation, not kept across a
// restart, a circular file of the chosen size.
func packetNetshStartArgs(etl string, o capture.Options, minimal bool) []string {
	args := []string{"trace", "start", "capture=yes", "traceFile=" + etl, "maxSize=" + strconv.Itoa(o.MaxMB), "fileMode=circular", "overwrite=yes", "report=disabled", "persistent=no"}
	if minimal {
		return args
	}
	args = append(args, "correlation=disabled")
	if o.SnapLen > 0 {
		args = append(args, "packetTruncateBytes="+strconv.Itoa(o.SnapLen))
	}
	return args
}

// packetNetshOwns says whether the running trace writes to etl. "netsh trace
// show status" exits with an error when no trace runs, so only its text counts.
func packetNetshOwns(ctx context.Context, etl string) (bool, error) {
	status, e := packetNetshRun(ctx, 30*time.Second, "trace", "show", "status")
	if e != nil && status == "" {
		return false, e
	}
	return strings.Contains(strings.ToLower(status), strings.ToLower(etl)), nil
}

// packetNetshStart starts the trace. A start can fail for a moment while
// Windows sets up packet capture, and an older build may not know an optional
// argument, so it tries up to three times (the last with the arguments every
// supported Windows accepts). A start that reports an error but left our trace
// running counts as started.
func packetNetshStart(ctx context.Context, etl string, o capture.Options) error {
	var first error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return first
			case <-time.After(2 * time.Second):
			}
		}
		_, e := packetNetshRun(ctx, 2*time.Minute, packetNetshStartArgs(etl, o, attempt == 2)...)
		if e == nil {
			return nil
		}
		if first == nil {
			first = e
		}
		owned, statusError := packetNetshOwns(context.Background(), etl)
		if statusError == nil && owned {
			return nil
		}
	}
	return fmt.Errorf("%v If another network trace is running, stop it with \"netsh trace stop\" in an administrator prompt, then try again.", first)
}

// packetNetshObserve sees every event of the trace file (hosted check only).
var packetNetshObserve func(ndisCapEvent)

func packetCaptureNetsh(ctx context.Context, o capture.Options, emit func(packetCaptureMessage) error) error {
	adapters, e := packetReadSystemAdapters(ctx)
	if e != nil {
		return e
	}
	chosen, names, e := ndisCapInterfaces(o.Interface, adapters)
	if e != nil {
		return e
	}
	dir, e := os.MkdirTemp("", "NetworkToolkit-Capture-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(dir)
	etl := filepath.Join(dir, "capture.etl")
	if e = packetNetshStart(ctx, etl, o); e != nil {
		return e
	}
	owned := true
	stop := func() error {
		if !owned {
			return nil
		}
		cleanup, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
		defer cancel()
		mine, e := packetNetshOwns(cleanup, etl)
		if e != nil {
			return e
		}
		if !mine {
			owned = false
			return errors.New("The network trace was changed outside this app. The other trace was left running.")
		}
		_, e = packetNetshRun(cleanup, 3*time.Minute, "trace", "stop")
		if e == nil {
			owned = false
		}
		return e
	}
	defer func() {
		if owned {
			_ = stop()
		}
	}()
	if e = emit(packetCaptureMessage{Version: 1, Type: "ready", Engine: "file", Note: "Recording with Windows network tracing (this Windows has no Packet Monitor). Packets appear after you stop."}); e != nil {
		return e
	}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for waiting := true; waiting; {
		select {
		case <-ctx.Done():
			waiting = false
		case <-ticker.C:
			if info, e := os.Stat(etl); e == nil {
				if e = emit(packetCaptureMessage{Version: 1, Type: "status", Note: fmt.Sprintf("Recording file: %.1f MiB. Packet details appear after Stop.", float64(info.Size())/(1<<20))}); e != nil {
					return e
				}
			}
		}
	}
	// Stopping the trace session directly closes the file at once; "netsh
	// trace stop" also post-processes the file, which can take minutes on
	// Windows Server 2016, so it runs only after the packets are shown.
	quick, why := packetNetshQuickStop(etl)
	packetNetshQuickStopNote = why
	if !quick {
		_ = emit(packetCaptureMessage{Version: 1, Type: "status", Note: "Stopping Windows network tracing. This can take up to a minute."})
		if e = stop(); e != nil {
			return e
		}
	}
	_ = emit(packetCaptureMessage{Version: 1, Type: "status", Note: "Reading the recorded packets."})
	assembler := &ndisCapAssembler{Interfaces: chosen, Names: names}
	records := []capture.Record{}
	total := 0
	full := false
	if e = readETLFile(etl, func(ev ndisCapEvent) {
		if packetNetshObserve != nil {
			packetNetshObserve(ev)
		}
		if full {
			return
		}
		if r, ok := assembler.add(ev); ok {
			if total+len(r.Data) > capture.MaxFileBytes {
				full = true
				return
			}
			total += len(r.Data)
			records = append(records, r)
		}
	}); e != nil {
		return e
	}
	count := len(records)
	if e = packetEmitRecords(records, assembler.Lost, emit); e != nil {
		return e
	}
	if quick {
		_ = emit(packetCaptureMessage{Version: 1, Type: "status", Note: fmt.Sprintf("Read %s. Windows is still closing its network trace; the packets can be used now.", packetCountText(count))})
		// netsh keeps its own record of the trace; let it end the trace it
		// still names. A trace that no longer names our file is not ours.
		if mine, e := packetNetshOwns(context.Background(), etl); e == nil && mine {
			cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
			_, _ = packetNetshRun(cleanup, 3*time.Minute, "trace", "stop")
			cancel()
		}
		owned = false
	}
	_ = emit(packetCaptureMessage{Version: 1, Type: "status", Note: "Read " + packetCountText(count) + " from the Windows network trace."})
	return nil
}

func packetCountText(n int) string {
	if n == 1 {
		return "1 packet"
	}
	return packetGroupDigits(n) + " packets"
}

func packetGroupDigits(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

var (
	etwControlTrace   = etwAdvapi.NewProc("ControlTraceW")
	etwQueryAllTraces = etwAdvapi.NewProc("QueryAllTracesW")
)

// packetNetshQuickStop stops the trace session that writes etl (the one
// "netsh trace start" created; its name differs between Windows versions)
// through the event trace API. It reports whether it stopped it (and otherwise
// why not); the caller then stops the trace with netsh.
func packetNetshQuickStop(etl string) (bool, string) {
	if e := etwQueryAllTraces.Find(); e != nil {
		return false, e.Error()
	}
	if e := etwControlTrace.Find(); e != nil {
		return false, e.Error()
	}
	const most = 64
	queries := make([]*etwTraceQuery, most)
	pointers := make([]uintptr, most)
	for i := range queries {
		queries[i] = newETWTraceQuery()
		pointers[i] = uintptr(unsafe.Pointer(queries[i]))
	}
	var count uint32
	status, _, _ := etwQueryAllTraces.Call(uintptr(unsafe.Pointer(&pointers[0])), most, uintptr(unsafe.Pointer(&count)))
	runtime.KeepAlive(queries)
	if status != 0 && status != 234 { // ERROR_MORE_DATA still fills the first entries
		return false, fmt.Sprintf("list trace sessions: error %d", status)
	}
	sessions := []string{}
	for i := 0; i < int(count) && i < most; i++ {
		name := syscall.UTF16ToString(queries[i].LoggerName[:])
		file := syscall.UTF16ToString(queries[i].LogFile[:])
		if !packetSameFile(file, etl) {
			sessions = append(sessions, name)
			continue
		}
		logger, e := syscall.UTF16PtrFromString(name)
		if e != nil || name == "" {
			return false, "the trace session writing the file has no usable name"
		}
		q := newETWTraceQuery()
		if status, _, _ := etwControlTrace.Call(0, uintptr(unsafe.Pointer(logger)), uintptr(unsafe.Pointer(q)), 1); status != 0 { // EVENT_TRACE_CONTROL_STOP
			return false, fmt.Sprintf("stop %s: error %d", name, status)
		}
		return true, ""
	}
	return false, fmt.Sprintf("no trace session writes %q (sessions: %s)", etl, strings.Join(sessions, ", "))
}

// packetNetshQuickStopNote records why the last direct stop did not happen
// (hosted check only).
var packetNetshQuickStopNote string

func packetSameFile(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if strings.EqualFold(filepath.Clean(a), filepath.Clean(b)) {
		return true
	}
	x, e := os.Stat(a)
	if e != nil {
		return false
	}
	y, e := os.Stat(b)
	return e == nil && os.SameFile(x, y)
}

// packetEmitRecords sends records in batches the helper pipe accepts.
func packetEmitRecords(records []capture.Record, lost uint64, emit func(packetCaptureMessage) error) error {
	for len(records) > 0 || lost > 0 {
		n, size := 0, 0
		for n < len(records) && n < 64 && (n == 0 || size+len(records[n].Data) <= 2<<20) {
			size += len(records[n].Data)
			n++
		}
		if e := emit(packetCaptureMessage{Version: 1, Type: "packets", Packets: records[:n], Lost: lost}); e != nil {
			return e
		}
		records, lost = records[n:], 0
	}
	return nil
}

const etwProcessTraceModeEventRecord = 0x10000000

var (
	etwAdvapi       = syscall.NewLazyDLL("advapi32.dll")
	etwOpenTrace    = etwAdvapi.NewProc("OpenTraceW")
	etwProcessTrace = etwAdvapi.NewProc("ProcessTrace")
	etwCloseTrace   = etwAdvapi.NewProc("CloseTrace")
	etwReaders      sync.Map
	etwNext         atomic.Uint64
)

// One fixed callback for every read: Windows keeps callback thunks for the
// life of the process. The opaque context is an integer registry key.
var etwRecordCallback = syscall.NewCallback(func(record uintptr) uintptr {
	r := (*etwEventRecord)(unsafe.Pointer(record))
	value, ok := etwReaders.Load(r.UserContext)
	if !ok {
		return 0
	}
	ev := ndisCapEvent{Provider: r.ProviderID, ID: r.ID, Keyword: r.Keyword, FileTime: r.TimeStamp}
	if ev.Provider == ndisCapProvider && r.UserData != 0 && r.UserDataLength > 0 {
		ev.UserData = append([]byte(nil), unsafe.Slice((*byte)(unsafe.Pointer(r.UserData)), int(r.UserDataLength))...)
	}
	value.(func(ndisCapEvent))(ev)
	return 0
})

func readETLFile(path string, each func(ndisCapEvent)) error {
	if e := etwOpenTrace.Find(); e != nil {
		return e
	}
	name, e := syscall.UTF16PtrFromString(path)
	if e != nil {
		return e
	}
	key := uintptr(etwNext.Add(1))
	etwReaders.Store(key, each)
	defer etwReaders.Delete(key)
	log := etwLogFile{LogFileName: name, ProcessTraceMode: etwProcessTraceModeEventRecord, EventRecordCallback: etwRecordCallback, Context: key}
	handle, _, callError := etwOpenTrace.Call(uintptr(unsafe.Pointer(&log)))
	if handle == ^uintptr(0) || handle == 0 {
		return fmt.Errorf("Windows could not open the network trace file: %v", callError)
	}
	defer etwCloseTrace.Call(handle)
	handles := [1]uint64{uint64(handle)}
	status, _, _ := etwProcessTrace.Call(uintptr(unsafe.Pointer(&handles[0])), 1, 0, 0)
	// ERROR_CANCELLED is how a completed read of a file can end.
	if status != 0 && status != 1223 {
		return fmt.Errorf("Windows could not read the network trace file (error %d).", status)
	}
	return nil
}
