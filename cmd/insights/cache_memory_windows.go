package main

import (
	"syscall"
	"unsafe"
)

var memoryStatus = syscall.NewLazyDLL("kernel32.dll").NewProc("GlobalMemoryStatusEx")

func availableMemory() uint64 {
	var s struct {
		Length, Load     uint32
		Total, Available uint64
		Other            [5]uint64
	}
	s.Length = uint32(unsafe.Sizeof(s))
	if ok, _, _ := memoryStatus.Call(uintptr(unsafe.Pointer(&s))); ok == 0 {
		return 0
	}
	return s.Available
}
