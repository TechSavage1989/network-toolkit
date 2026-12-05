package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"time"
	"unsafe"

	"networktoolkit/internal/capture"
)

// Windows' built-in NDIS packet capture (the ndiscap filter that
// "netsh trace start capture=yes" turns on) is the capture source on Windows
// versions without Packet Monitor (Windows Server 2016, Windows 10 before
// 2004). Its events come from the Microsoft-Windows-NDIS-PacketCapture
// provider. Event 1001 (packet fragment) carries, in order: MiniportIfIndex
// (UInt32), LowerIfIndex (UInt32), FragmentSize (UInt32) and FragmentSize
// bytes of the frame; newer Windows versions add fields after it that are not
// packet data. The keywords say the media type, the direction and whether the
// event starts or ends a packet (only Windows before 8.1 split a packet over
// several events). This mirrors Microsoft's etl2pcapng (MIT).
var ndisCapProvider = [16]byte{0x6e, 0x00, 0xd6, 0x2e, 0x29, 0x47, 0x09, 0x46, 0xb4, 0x23, 0x3e, 0xe7, 0xbc, 0xd6, 0x78, 0xef} // {2ED6006E-4729-4609-B423-3EE7BCD678EF} as a Windows GUID in memory

const (
	ndisCapFragmentEvent   = 1001
	ndisKeywordWWAN        = 0x200
	ndisKeyword80211       = 0x10000
	ndisKeywordPacketEnd   = 0x80000000
	ndisKeywordPacketStart = 0x40000000
	ndisKeywordSend        = 0x100000000
	ndisKeywordReceive     = 0x200000000
	ndisCapMaxPacket       = 65535
	filetimeUnixEpoch      = int64(116444736000000000)
)

type ndisCapEvent struct {
	Provider [16]byte
	ID       uint16
	Keyword  uint64
	FileTime int64
	UserData []byte
}

// ndisCapAssembler turns NDIS capture events into packet records. Only events
// of the chosen interfaces are kept (nil keeps all); names labels them.
type ndisCapAssembler struct {
	Interfaces map[uint32]bool
	Names      map[uint32]string
	pending    []byte
	pendingIf  uint32
	Lost       uint64
}

func (a *ndisCapAssembler) add(ev ndisCapEvent) (capture.Record, bool) {
	if ev.Provider != ndisCapProvider || ev.ID != ndisCapFragmentEvent {
		return capture.Record{}, false
	}
	if len(ev.UserData) < 12 {
		a.Lost++
		return capture.Record{}, false
	}
	miniport := binary.LittleEndian.Uint32(ev.UserData)
	lower := binary.LittleEndian.Uint32(ev.UserData[4:])
	size := binary.LittleEndian.Uint32(ev.UserData[8:])
	// Newer Windows versions add fields after the fragment (16 bytes on
	// Windows Server 2022); only the fragment is the packet.
	if uint64(size) > uint64(len(ev.UserData)-12) {
		a.Lost++
		a.pending = nil
		return capture.Record{}, false
	}
	if a.Interfaces != nil && !a.Interfaces[lower] && !a.Interfaces[miniport] {
		a.pending = nil
		return capture.Record{}, false
	}
	if ev.Keyword&ndisKeywordPacketStart != 0 || a.pendingIf != lower {
		a.pending = a.pending[:0]
	}
	a.pendingIf = lower
	if len(a.pending)+int(size) > ndisCapMaxPacket {
		a.Lost++
		a.pending = nil
		return capture.Record{}, false
	}
	a.pending = append(a.pending, ev.UserData[12:12+int(size)]...)
	if ev.Keyword&ndisKeywordPacketEnd == 0 {
		return capture.Record{}, false
	}
	data := append([]byte(nil), a.pending...)
	a.pending = a.pending[:0]
	if len(data) == 0 {
		return capture.Record{}, false
	}
	link := uint16(1)
	switch {
	case ev.Keyword&ndisKeyword80211 != 0:
		link = 105
	case ev.Keyword&ndisKeywordWWAN != 0:
		link = 101
	}
	direction := ""
	switch {
	case ev.Keyword&ndisKeywordSend != 0:
		direction = "out"
	case ev.Keyword&ndisKeywordReceive != 0:
		direction = "in"
	}
	stamp := time.Time{}
	if ev.FileTime >= filetimeUnixEpoch && ev.FileTime < filetimeUnixEpoch+72581184000000000 {
		t := ev.FileTime - filetimeUnixEpoch
		stamp = time.Unix(t/10000000, (t%10000000)*100).UTC()
	}
	name := a.Names[lower]
	if name == "" {
		name = a.Names[miniport]
	}
	if name == "" {
		name = fmt.Sprintf("Interface %d", lower)
	}
	return capture.Record{Time: stamp, Data: data, OriginalLength: nativePacketLength(data, link), LinkType: link, Interface: name, Direction: direction}, true
}

// ndisCapInterfaces returns the interface indexes the selection names and a
// label for every known index. A nil set keeps every interface.
func ndisCapInterfaces(selection string, adapters []packetSystemAdapter) (map[uint32]bool, map[uint32]string, error) {
	names := map[uint32]string{}
	for _, adapter := range adapters {
		if adapter.Index != 0 {
			names[adapter.Index] = adapter.Name
		}
	}
	if selection == "nics" {
		return nil, names, nil
	}
	chosen := map[uint32]bool{}
	for _, adapter := range adapters {
		if adapter.Index != 0 && validAdapterID(adapter.ID) && packetCaptureSourceSelected(selection, "", adapter.ID) {
			chosen[adapter.Index] = true
		}
	}
	if len(chosen) == 0 {
		return nil, nil, errors.New("That capture adapter is no longer available. Refresh adapters and try again.")
	}
	return chosen, names, nil
}

func nativePacketLength(data []byte, link uint16) uint32 {
	offset := 0
	ether := uint16(0)
	if link == 1 && len(data) >= 14 {
		offset = 14
		ether = binary.BigEndian.Uint16(data[12:])
		for (ether == 0x8100 || ether == 0x88a8) && len(data) >= offset+4 {
			ether = binary.BigEndian.Uint16(data[offset+2:])
			offset += 4
		}
	} else if link == 101 && len(data) > 0 {
		if data[0]>>4 == 4 {
			ether = 0x800
		} else if data[0]>>4 == 6 {
			ether = 0x86dd
		}
	}
	length := len(data)
	if ether == 0x800 && len(data) >= offset+20 {
		length = max(length, offset+int(binary.BigEndian.Uint16(data[offset+2:])))
	} else if ether == 0x86dd && len(data) >= offset+40 {
		length = max(length, offset+40+int(binary.BigEndian.Uint16(data[offset+4:])))
	}
	return uint32(length)
}

// Event trace API (evntrace.h / evntcons.h), 64-bit layouts. Sizes are pinned
// by TestETWLayouts.
type etwEventRecord struct {
	Size              uint16
	HeaderType        uint16
	Flags             uint16
	EventProperty     uint16
	ThreadID          uint32
	ProcessID         uint32
	TimeStamp         int64
	ProviderID        [16]byte
	ID                uint16
	Version           uint8
	Channel           uint8
	Level             uint8
	Opcode            uint8
	Task              uint16
	Keyword           uint64
	ProcessorTime     uint64
	ActivityID        [16]byte
	BufferContext     uint32
	ExtendedDataCount uint16
	UserDataLength    uint16
	ExtendedData      uintptr
	UserData          uintptr
	UserContext       uintptr
}

type etwLogFile struct {
	LogFileName         *uint16
	LoggerName          *uint16
	CurrentTime         int64
	BuffersRead         uint32
	ProcessTraceMode    uint32
	CurrentEvent        [88]byte
	LogfileHeader       [280]byte
	BufferCallback      uintptr
	BufferSize          uint32
	Filled              uint32
	EventsLost          uint32
	_                   uint32
	EventRecordCallback uintptr
	IsKernelTrace       uint32
	_                   uint32
	Context             uintptr
}

// EVENT_TRACE_PROPERTIES (WNODE_HEADER first), followed in the same buffer by
// room for the logger name and the log file name that a query fills in.
type etwTraceProperties struct {
	WnodeBufferSize     uint32
	WnodeProviderID     uint32
	WnodeHistorical     uint64
	WnodeTimeStamp      int64
	WnodeGUID           [16]byte
	WnodeClientContext  uint32
	WnodeFlags          uint32
	BufferSize          uint32
	MinimumBuffers      uint32
	MaximumBuffers      uint32
	MaximumFileSize     uint32
	LogFileMode         uint32
	FlushTimer          uint32
	EnableFlags         uint32
	AgeLimit            int32
	NumberOfBuffers     uint32
	FreeBuffers         uint32
	EventsLost          uint32
	BuffersWritten      uint32
	LogBuffersLost      uint32
	RealTimeBuffersLost uint32
	LoggerThreadID      uintptr
	LogFileNameOffset   uint32
	LoggerNameOffset    uint32
}

// etwNameChars is the room, in UTF-16 units, for each name after the
// properties (MAX_PATH-sized names fit with plenty to spare).
const etwNameChars = 1024

type etwTraceQuery struct {
	Properties etwTraceProperties
	LoggerName [etwNameChars]uint16
	LogFile    [etwNameChars]uint16
}

func newETWTraceQuery() *etwTraceQuery {
	q := &etwTraceQuery{}
	q.Properties.WnodeBufferSize = uint32(unsafe.Sizeof(*q))
	q.Properties.WnodeFlags = 0x00020000 // WNODE_FLAG_TRACED_GUID
	q.Properties.LoggerNameOffset = uint32(unsafe.Offsetof(q.LoggerName))
	q.Properties.LogFileNameOffset = uint32(unsafe.Offsetof(q.LogFile))
	return q
}
