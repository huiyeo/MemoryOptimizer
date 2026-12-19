package main

import (
	"encoding/binary"
	"runtime"
	"testing"
	"unicode/utf16"
	"unsafe"
)

func TestSystemProcessInfoOffsetsMatchAMD64(t *testing.T) {
	if runtime.GOARCH != "amd64" {
		t.Skip("SYSTEM_PROCESS_INFORMATION offsets apply to amd64")
	}
	var s systemProcessInfo
	checks := []struct {
		name string
		got  uintptr
		want uintptr
	}{
		{"NextEntryOffset", unsafe.Offsetof(s.NextEntryOffset), procOffNextEntryOffset},
		{"HardFaultCount", unsafe.Offsetof(s.HardFaultCount), procOffHardFaultCount},
		{"CreateTime", unsafe.Offsetof(s.CreateTime), procOffCreateTime},
		{"ImageName.Length", unsafe.Offsetof(s.ImageName), procOffImageNameLen},
		{"ImageName.Buffer", unsafe.Offsetof(s.ImageName) + unsafe.Offsetof(s.ImageName.Buffer), procOffImageNameBuffer},
		{"UniqueProcessId", unsafe.Offsetof(s.UniqueProcessId), procOffUniqueProcessID},
		{"WorkingSetSize", unsafe.Offsetof(s.WorkingSetSize), procOffWorkingSetSize},
		{"PagefileUsage", unsafe.Offsetof(s.PagefileUsage), procOffPagefileUsage},
		{"PrivatePageCount+ptr", unsafe.Offsetof(s.PrivatePageCount) + unsafe.Sizeof(s.PrivatePageCount), procInfoMinEntrySize},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Fatalf("offset %s = %#x, want %#x", c.name, c.got, c.want)
		}
	}
}

func writeSynthProcessEntry(buf []byte, off int, nextOff uint32, pid uint32, ws, priv uint64, faults uint32, createTime int64, namePtr uintptr, nameBytes uint16) {
	e := buf[off:]
	binary.LittleEndian.PutUint32(e[procOffNextEntryOffset:], nextOff)
	binary.LittleEndian.PutUint32(e[procOffHardFaultCount:], faults)
	binary.LittleEndian.PutUint64(e[procOffCreateTime:], uint64(createTime))
	binary.LittleEndian.PutUint16(e[procOffImageNameLen:], nameBytes)
	binary.LittleEndian.PutUint64(e[procOffImageNameBuffer:], uint64(namePtr))
	binary.LittleEndian.PutUint64(e[procOffUniqueProcessID:], uint64(pid))
	binary.LittleEndian.PutUint64(e[procOffWorkingSetSize:], ws)
	binary.LittleEndian.PutUint64(e[procOffPagefileUsage:], priv)
}

func appendUTF16Name(buf []byte, off int, name string) (ptrOff int, byteLen uint16) {
	units := utf16.Encode([]rune(name))
	for i, u := range units {
		binary.LittleEndian.PutUint16(buf[off+i*2:], u)
	}
	return off, uint16(len(units) * 2)
}

func TestParseProcessBufferNormal(t *testing.T) {
	const entryStride = procInfoMinEntrySize + 16
	buf := make([]byte, entryStride*3+128)
	base := uintptr(0x10000)

	n1Off, n1Len := appendUTF16Name(buf, entryStride*3, "alpha.exe")
	n2Off, n2Len := appendUTF16Name(buf, entryStride*3+32, "chrome.exe")

	writeSynthProcessEntry(buf, 0, entryStride, 100, 10*testMB, 20*testMB, 3, 111, base+uintptr(n1Off), n1Len)
	writeSynthProcessEntry(buf, entryStride, entryStride, 200, 50*testMB, 90*testMB, 9, 222, base+uintptr(n2Off), n2Len)
	// Third entry with out-of-bounds name pointer must still parse with empty name.
	writeSynthProcessEntry(buf, entryStride*2, 0, 300, 30*testMB, 40*testMB, 1, 333, base+uintptr(len(buf)+16), 8)

	procs := parseProcessBuffer(buf, base)
	if len(procs) != 3 {
		t.Fatalf("len(procs) = %d, want 3", len(procs))
	}
	if procs[0].PID != 100 || procs[0].Name != "alpha.exe" || procs[0].WorkingSetBytes != 10*testMB || procs[0].PrivateBytes != 20*testMB || procs[0].HardFaults != 3 || procs[0].CreateTime != 111 {
		t.Fatalf("procs[0] = %+v", procs[0])
	}
	if procs[1].PID != 200 || procs[1].Name != "chrome.exe" || procs[1].WorkingSetBytes != 50*testMB || procs[1].PrivateBytes != 90*testMB {
		t.Fatalf("procs[1] = %+v", procs[1])
	}
	if procs[2].PID != 300 || procs[2].Name != "" || procs[2].WorkingSetBytes != 30*testMB {
		t.Fatalf("procs[2] = %+v, want empty name for OOB pointer", procs[2])
	}
}

func TestParseProcessBufferRejectsLoopAndOOB(t *testing.T) {
	if got := parseProcessBuffer(make([]byte, procInfoMinEntrySize-1), 0x1000); len(got) != 0 {
		t.Fatalf("short buffer yielded %d entries", len(got))
	}

	// Self-looping NextEntryOffset == 0 after second check via overflow/non-advancing offset.
	buf := make([]byte, procInfoMinEntrySize*2)
	writeSynthProcessEntry(buf, 0, uint32(len(buf)), 42, 100, 200, 0, 1, 0, 0)
	got := parseProcessBuffer(buf, 0x1000)
	if len(got) != 1 || got[0].PID != 42 {
		t.Fatalf("OOB nextOffset got %+v, want single entry PID=42", got)
	}

	// Overflowing negative int32/huge uint32 NextEntryOffset must stop cleanly.
	writeSynthProcessEntry(buf, 0, 0xFFFFFFFF, 77, 100, 200, 0, 1, 0, 0)
	got = parseProcessBuffer(buf, 0x1000)
	if len(got) != 1 || got[0].PID != 77 {
		t.Fatalf("wrap nextOffset got %+v, want single entry PID=77", got)
	}
}
