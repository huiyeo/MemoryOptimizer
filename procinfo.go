package main

import (
	"encoding/binary"
	"unicode/utf16"
)

type unicodeString struct {
	Length        uint16
	MaximumLength uint16
	_             uint32
	Buffer        uintptr
}

// systemProcessInfo matches Windows x64 SYSTEM_PROCESS_INFORMATION through PrivatePageCount (source: phnt).
type systemProcessInfo struct {
	NextEntryOffset              uint32
	NumberOfThreads              uint32
	WorkingSetPrivateSize        int64
	HardFaultCount               uint32
	NumberOfThreadsHighWatermark uint32
	CycleTime                    uint64
	CreateTime                   int64
	UserTime                     int64
	KernelTime                   int64
	ImageName                    unicodeString
	BasePriority                 int32
	_                            uint32
	UniqueProcessId              uintptr
	InheritedFromUniqueProcessId uintptr
	HandleCount                  uint32
	SessionId                    uint32
	UniqueProcessKey             uintptr
	PeakVirtualSize              uintptr
	VirtualSize                  uintptr
	PageFaultCount               uint32
	_                            uint32
	PeakWorkingSetSize           uintptr
	WorkingSetSize               uintptr
	QuotaPeakPagedPoolUsage      uintptr
	QuotaPagedPoolUsage          uintptr
	QuotaPeakNonPagedPoolUsage   uintptr
	QuotaNonPagedPoolUsage       uintptr
	PagefileUsage                uintptr
	PeakPagefileUsage            uintptr
	PrivatePageCount             uintptr
}

const (
	// Byte offsets within Windows x64 SYSTEM_PROCESS_INFORMATION (source: phnt).
	procOffNextEntryOffset = 0x00
	procOffHardFaultCount  = 0x10
	procOffCreateTime      = 0x20
	procOffImageNameLen    = 0x38
	procOffImageNameBuffer = 0x40
	procOffUniqueProcessID = 0x50
	procOffWorkingSetSize  = 0x90
	procOffPagefileUsage   = 0xB8
	procInfoMinEntrySize   = 0xD0
)

// parseProcessBuffer decodes a SYSTEM_PROCESS_INFORMATION buffer into ProcessInfo entries.
// Name pointers are resolved with pure integer arithmetic against base to stay within buf bounds.
func parseProcessBuffer(buf []byte, base uintptr) []ProcessInfo {
	if len(buf) < procInfoMinEntrySize {
		return nil
	}

	bufLen := uintptr(len(buf))
	var procs []ProcessInfo
	offset := 0

	for {
		if offset < 0 || offset+procInfoMinEntrySize > len(buf) {
			break
		}
		entry := buf[offset:]

		nextOffset := binary.LittleEndian.Uint32(entry[procOffNextEntryOffset:])
		hardFaults := binary.LittleEndian.Uint32(entry[procOffHardFaultCount:])
		createTime := int64(binary.LittleEndian.Uint64(entry[procOffCreateTime:]))
		nameLen := binary.LittleEndian.Uint16(entry[procOffImageNameLen:])
		namePtr := uintptr(binary.LittleEndian.Uint64(entry[procOffImageNameBuffer:]))
		pid := uint32(binary.LittleEndian.Uint64(entry[procOffUniqueProcessID:]))
		workingSet := binary.LittleEndian.Uint64(entry[procOffWorkingSetSize:])
		privateBytes := binary.LittleEndian.Uint64(entry[procOffPagefileUsage:])

		name := decodeUTF16FromBuffer(buf, bufLen, base, namePtr, nameLen)

		procs = append(procs, ProcessInfo{
			PID:             pid,
			Name:            name,
			WorkingSetBytes: workingSet,
			PrivateBytes:    privateBytes,
			HardFaults:      hardFaults,
			CreateTime:      createTime,
		})

		if nextOffset == 0 {
			break
		}
		nextPos := offset + int(nextOffset)
		if nextPos <= offset || nextPos >= len(buf) {
			break
		}
		offset = nextPos
	}

	return procs
}

func decodeUTF16FromBuffer(buf []byte, bufLen, base, ptr uintptr, byteLen uint16) string {
	if byteLen == 0 || byteLen%2 != 0 || ptr < base {
		return ""
	}
	rel := ptr - base
	n := uintptr(byteLen)
	if rel > bufLen || n > bufLen-rel {
		return ""
	}
	slice := buf[int(rel):int(rel+n)]
	units := make([]uint16, len(slice)/2)
	for i := range units {
		units[i] = binary.LittleEndian.Uint16(slice[i*2:])
	}
	return string(utf16.Decode(units))
}
