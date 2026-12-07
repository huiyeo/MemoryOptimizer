package main

import (
	_ "embed"
	"encoding/binary"
	"unsafe"
)

//go:embed app.ico
var embeddedAppICO []byte

var (
	procCreateIconFromResourceEx = modUser32.NewProc("CreateIconFromResourceEx")
	procLoadIconW                = modUser32.NewProc("LoadIconW")
	procDestroyIcon              = modUser32.NewProc("DestroyIcon")
)

const idiApplication = 32512

// selectBestICOImage picks the closest icon image >= desiredSize (or the largest available)
// from a standard Windows .ico payload.
func selectBestICOImage(data []byte, desiredSize int) ([]byte, bool) {
	if len(data) < 6 {
		return nil, false
	}
	reserved := binary.LittleEndian.Uint16(data[0:2])
	typ := binary.LittleEndian.Uint16(data[2:4])
	count := int(binary.LittleEndian.Uint16(data[4:6]))
	if reserved != 0 || typ != 1 || count <= 0 {
		return nil, false
	}
	if len(data) < 6+count*16 {
		return nil, false
	}

	bestIdx := -1
	bestWidth := 0
	largestIdx := -1
	largestWidth := -1

	for i := 0; i < count; i++ {
		off := 6 + i*16
		w := int(data[off])
		if w == 0 {
			w = 256
		}
		imgSize := binary.LittleEndian.Uint32(data[off+8 : off+12])
		imgOffset := binary.LittleEndian.Uint32(data[off+12 : off+16])
		if imgSize == 0 || uint64(imgOffset)+uint64(imgSize) > uint64(len(data)) {
			continue
		}
		if w > largestWidth {
			largestWidth = w
			largestIdx = i
		}
		if w >= desiredSize && (bestIdx == -1 || w < bestWidth) {
			bestIdx = i
			bestWidth = w
		}
	}

	idx := bestIdx
	if idx == -1 {
		idx = largestIdx
	}
	if idx == -1 {
		return nil, false
	}

	off := 6 + idx*16
	imgSize := binary.LittleEndian.Uint32(data[off+8 : off+12])
	imgOffset := binary.LittleEndian.Uint32(data[off+12 : off+16])
	return data[imgOffset : imgOffset+imgSize], true
}

func loadEmbeddedTrayIcon(size int32) uintptr {
	if img, ok := selectBestICOImage(embeddedAppICO, int(size)); ok && len(img) > 0 {
		hIcon, _, _ := procCreateIconFromResourceEx.Call(
			uintptr(unsafe.Pointer(&img[0])),
			uintptr(len(img)),
			1,          // TRUE = icon
			0x00030000, // default version
			uintptr(size),
			uintptr(size),
			0,
		)
		if hIcon != 0 {
			return hIcon
		}
	}
	hIcon, _, _ := procLoadIconW.Call(0, idiApplication)
	return hIcon
}
