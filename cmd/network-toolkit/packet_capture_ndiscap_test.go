package main

import (
	"encoding/binary"
	"strings"
	"testing"
	"unsafe"

	"networktoolkit/internal/capture"
)

func TestETWLayouts(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) != 8 {
		t.Skip("64-bit layouts")
	}
	if got := unsafe.Sizeof(etwEventRecord{}); got != 112 {
		t.Fatalf("EVENT_RECORD is %d bytes, want 112", got)
	}
	var r etwEventRecord
	for name, pair := range map[string][2]uintptr{
		"TimeStamp": {unsafe.Offsetof(r.TimeStamp), 16}, "ProviderId": {unsafe.Offsetof(r.ProviderID), 24}, "Id": {unsafe.Offsetof(r.ID), 40},
		"Keyword": {unsafe.Offsetof(r.Keyword), 48}, "UserDataLength": {unsafe.Offsetof(r.UserDataLength), 86}, "UserData": {unsafe.Offsetof(r.UserData), 96}, "UserContext": {unsafe.Offsetof(r.UserContext), 104},
	} {
		if pair[0] != pair[1] {
			t.Errorf("EVENT_RECORD.%s at %d, want %d", name, pair[0], pair[1])
		}
	}
	var l etwLogFile
	if got := unsafe.Sizeof(l); got != 448 {
		t.Fatalf("EVENT_TRACE_LOGFILEW is %d bytes, want 448", got)
	}
	if unsafe.Offsetof(l.ProcessTraceMode) != 28 || unsafe.Offsetof(l.BufferCallback) != 400 || unsafe.Offsetof(l.EventRecordCallback) != 424 || unsafe.Offsetof(l.Context) != 440 {
		t.Fatal("EVENT_TRACE_LOGFILEW field offsets changed")
	}
	var p etwTraceProperties
	if got := unsafe.Sizeof(p); got != 120 {
		t.Fatalf("EVENT_TRACE_PROPERTIES is %d bytes, want 120", got)
	}
	if unsafe.Offsetof(p.BufferSize) != 48 || unsafe.Offsetof(p.LoggerThreadID) != 104 || unsafe.Offsetof(p.LogFileNameOffset) != 112 || unsafe.Offsetof(p.LoggerNameOffset) != 116 {
		t.Fatal("EVENT_TRACE_PROPERTIES field offsets changed")
	}
	q := newETWTraceQuery()
	if q.Properties.WnodeBufferSize != 120+4*etwNameChars || q.Properties.LoggerNameOffset != 120 || q.Properties.LogFileNameOffset != 120+2*etwNameChars {
		t.Fatal("trace query buffer layout changed")
	}
}

func ndisFragment(miniport, lower uint32, data []byte) []byte {
	out := make([]byte, 12, 12+len(data))
	binary.LittleEndian.PutUint32(out, miniport)
	binary.LittleEndian.PutUint32(out[4:], lower)
	binary.LittleEndian.PutUint32(out[8:], uint32(len(data)))
	return append(out, data...)
}

func syntheticFrame() []byte {
	frame := make([]byte, 14+20+8)
	copy(frame, []byte{0, 0x15, 0x5d, 1, 2, 3, 0, 0x15, 0x5d, 4, 5, 6, 8, 0})
	ip := frame[14:]
	ip[0], ip[9] = 0x45, 17
	binary.BigEndian.PutUint16(ip[2:], 28)
	copy(ip[12:], []byte{192, 0, 2, 10})
	copy(ip[16:], []byte{192, 0, 2, 20})
	binary.BigEndian.PutUint16(ip[20:], 5353)
	binary.BigEndian.PutUint16(ip[22:], 53)
	binary.BigEndian.PutUint16(ip[24:], 8)
	return frame
}

func TestNDISCaptureEventsBecomeRecords(t *testing.T) {
	frame := syntheticFrame()
	a := &ndisCapAssembler{Names: map[uint32]string{7: "Ethernet0"}}
	stamp := filetimeUnixEpoch + 1_700_000_000*10_000_000 + 5
	r, ok := a.add(ndisCapEvent{Provider: ndisCapProvider, ID: 1001, Keyword: ndisKeywordPacketStart | ndisKeywordPacketEnd | ndisKeywordSend | 1, FileTime: stamp, UserData: ndisFragment(7, 7, frame)})
	if !ok || r.LinkType != 1 || r.Direction != "out" || r.Interface != "Ethernet0" || string(r.Data) != string(frame) || r.OriginalLength != uint32(len(frame)) || r.Time.Unix() != 1_700_000_000 {
		t.Fatalf("single-event packet: ok=%v %+v", ok, r)
	}
	p := capture.Decode(r)
	if !strings.Contains(p.Protocol+p.Info, "DNS") && p.Protocol != "UDP" {
		t.Fatalf("decoded as %q %q", p.Protocol, p.Info)
	}
	// Windows before 8.1 split a packet over several events.
	if _, ok := a.add(ndisCapEvent{Provider: ndisCapProvider, ID: 1001, Keyword: ndisKeywordPacketStart | ndisKeywordReceive, UserData: ndisFragment(9, 9, frame[:10])}); ok {
		t.Fatal("a start fragment is not a packet yet")
	}
	r, ok = a.add(ndisCapEvent{Provider: ndisCapProvider, ID: 1001, Keyword: ndisKeywordPacketEnd | ndisKeywordReceive, UserData: ndisFragment(9, 9, frame[10:])})
	if !ok || string(r.Data) != string(frame) || r.Direction != "in" || r.Interface != "Interface 9" {
		t.Fatalf("multi-event packet: ok=%v %+v", ok, r)
	}
	// Windows Server 2022 adds 16 bytes after the fragment.
	trailing := append(ndisFragment(7, 7, frame), make([]byte, 16)...)
	if r, ok := a.add(ndisCapEvent{Provider: ndisCapProvider, ID: 1001, Keyword: ndisKeywordPacketStart | ndisKeywordPacketEnd, UserData: trailing}); !ok || string(r.Data) != string(frame) {
		t.Fatalf("fields after the fragment: ok=%v %d bytes", ok, len(r.Data))
	}
	// Wireless and mobile broadband media types.
	if r, _ := a.add(ndisCapEvent{Provider: ndisCapProvider, ID: 1001, Keyword: ndisKeywordPacketStart | ndisKeywordPacketEnd | ndisKeyword80211, UserData: ndisFragment(7, 7, frame)}); r.LinkType != 105 {
		t.Fatalf("802.11 link type %d", r.LinkType)
	}
	if r, _ := a.add(ndisCapEvent{Provider: ndisCapProvider, ID: 1001, Keyword: ndisKeywordPacketStart | ndisKeywordPacketEnd | ndisKeywordWWAN, UserData: ndisFragment(7, 7, frame[14:])}); r.LinkType != 101 {
		t.Fatalf("WWAN link type %d", r.LinkType)
	}
	// Other providers and events, and malformed data, are never packets.
	other := ndisCapProvider
	other[0]++
	for _, ev := range []ndisCapEvent{
		{Provider: other, ID: 1001, Keyword: ndisKeywordPacketStart | ndisKeywordPacketEnd, UserData: ndisFragment(7, 7, frame)},
		{Provider: ndisCapProvider, ID: 1002, Keyword: ndisKeywordPacketStart | ndisKeywordPacketEnd, UserData: ndisFragment(7, 7, frame)},
	} {
		if _, ok := a.add(ev); ok {
			t.Fatalf("event %+v became a packet", ev)
		}
	}
	lost := a.Lost
	bad := ndisFragment(7, 7, frame)
	binary.LittleEndian.PutUint32(bad[8:], uint32(len(frame)+1))
	if _, ok := a.add(ndisCapEvent{Provider: ndisCapProvider, ID: 1001, Keyword: ndisKeywordPacketStart | ndisKeywordPacketEnd, UserData: bad}); ok || a.Lost != lost+1 {
		t.Fatal("a fragment larger than its data must be counted lost")
	}
	if _, ok := a.add(ndisCapEvent{Provider: ndisCapProvider, ID: 1001, Keyword: ndisKeywordPacketEnd, UserData: []byte{1, 2}}); ok || a.Lost != lost+2 {
		t.Fatal("a truncated event must be counted lost")
	}
}

func TestNDISCaptureKeepsOnlyTheChosenAdapter(t *testing.T) {
	adapters := []packetSystemAdapter{{ID: "{A0000000-0000-0000-0000-000000000001}", Name: "Ethernet0", Index: 7}, {ID: "{A0000000-0000-0000-0000-000000000002}", Name: "Backup", Index: 12}}
	all, names, e := ndisCapInterfaces("nics", adapters)
	if e != nil || all != nil || names[12] != "Backup" {
		t.Fatalf("all adapters: %v %v %v", all, names, e)
	}
	chosen, names, e := ndisCapInterfaces("adapter:{a0000000-0000-0000-0000-000000000002}", adapters)
	if e != nil || len(chosen) != 1 || !chosen[12] {
		t.Fatalf("one adapter: %v %v", chosen, e)
	}
	a := &ndisCapAssembler{Interfaces: chosen, Names: names}
	full := ndisKeywordPacketStart | ndisKeywordPacketEnd
	if _, ok := a.add(ndisCapEvent{Provider: ndisCapProvider, ID: 1001, Keyword: uint64(full), UserData: ndisFragment(7, 7, syntheticFrame())}); ok {
		t.Fatal("another adapter's packet was kept")
	}
	if r, ok := a.add(ndisCapEvent{Provider: ndisCapProvider, ID: 1001, Keyword: uint64(full), UserData: ndisFragment(12, 12, syntheticFrame())}); !ok || r.Interface != "Backup" {
		t.Fatalf("the chosen adapter's packet: %v %+v", ok, r)
	}
	if _, _, e := ndisCapInterfaces("adapter:{a0000000-0000-0000-0000-000000000009}", adapters); e == nil {
		t.Fatal("a missing adapter must refuse the capture")
	}
}
