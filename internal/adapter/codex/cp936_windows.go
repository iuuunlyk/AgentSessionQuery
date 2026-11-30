//go:build windows

package codex

import (
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32DLL              = windows.NewLazySystemDLL("kernel32.dll")
	procWideCharToMultiByte  = kernel32DLL.NewProc("WideCharToMultiByte")
)

// encodeCP936 calls Win32 WideCharToMultiByte(936) so Windows CP936 PUA mappings
// match .NET Encoding.GetEncoding(936) bit-for-bit.
func encodeCP936(s string) ([]byte, bool) {
	u16 := utf16.Encode([]rune(s))
	if len(u16) == 0 {
		return nil, true
	}
	n, _, _ := procWideCharToMultiByte.Call(
		936,
		0,
		uintptr(unsafe.Pointer(&u16[0])),
		uintptr(len(u16)),
		0,
		0,
		0,
		0,
	)
	if n == 0 {
		return nil, false
	}
	buf := make([]byte, n)
	written, _, _ := procWideCharToMultiByte.Call(
		936,
		0,
		uintptr(unsafe.Pointer(&u16[0])),
		uintptr(len(u16)),
		uintptr(unsafe.Pointer(&buf[0])),
		n,
		0,
		0,
	)
	if written == 0 {
		return nil, false
	}
	return buf[:written], true
}
