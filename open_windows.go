package main

import (
	"runtime"
	"syscall"
	"unsafe"
)

func openURL(url string) bool {
	p := syscall.StringToUTF16(url)
	n, _, _ := syscall.NewLazyDLL("shell32.dll").NewProc("ShellExecuteW").Call(0, 0, uintptr(unsafe.Pointer(&p[0])), 0, 0, 1)
	runtime.KeepAlive(p)
	return n > 32
}
