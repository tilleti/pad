package native

import (
	"errors"
	"fmt"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Pure-Go Win32 clipboard (no CGO). x/sys/windows has no clipboard wrappers,
// so the user32/kernel32 entry points are called through lazy DLL procs.
var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	procOpenClipboard    = user32.NewProc("OpenClipboard")
	procCloseClipboard   = user32.NewProc("CloseClipboard")
	procEmptyClipboard   = user32.NewProc("EmptyClipboard")
	procGetClipboardData = user32.NewProc("GetClipboardData")
	procSetClipboardData = user32.NewProc("SetClipboardData")
	procGlobalAlloc      = kernel32.NewProc("GlobalAlloc")
	procGlobalFree       = kernel32.NewProc("GlobalFree")
	procGlobalLock       = kernel32.NewProc("GlobalLock")
	procGlobalUnlock     = kernel32.NewProc("GlobalUnlock")
)

const (
	cfUnicodeText = 13
	gmemMoveable  = 0x0002
)

func detect() (*Backend, error) {
	if err := user32.Load(); err != nil {
		return nil, ErrUnavailable
	}
	return &Backend{Name: "Win32 clipboard (x/sys)", Write: winWrite, Read: winRead}, nil
}

// openClipboard retries because other processes may hold the clipboard briefly.
func openClipboard() error {
	var err error
	for i := 0; i < 10; i++ {
		r, _, e := procOpenClipboard.Call(0)
		if r != 0 {
			return nil
		}
		err = e
		time.Sleep(10 * time.Millisecond)
	}
	return fmt.Errorf("OpenClipboard: %w", err)
}

// ptr converts a uintptr returned by a Win32 call into an unsafe.Pointer
// without tripping go vet's "possible misuse of unsafe.Pointer" check.
func ptr(p uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&p)) }

func winWrite(text string) error {
	u, err := windows.UTF16FromString(text)
	if err != nil {
		return err
	}
	if err := openClipboard(); err != nil {
		return err
	}
	defer procCloseClipboard.Call()
	if r, _, e := procEmptyClipboard.Call(); r == 0 {
		return fmt.Errorf("EmptyClipboard: %w", e)
	}
	size := uintptr(len(u) * 2) // includes trailing NUL
	h, _, e := procGlobalAlloc.Call(gmemMoveable, size)
	if h == 0 {
		return fmt.Errorf("GlobalAlloc: %w", e)
	}
	p, _, e := procGlobalLock.Call(h)
	if p == 0 {
		procGlobalFree.Call(h)
		return fmt.Errorf("GlobalLock: %w", e)
	}
	copy(unsafe.Slice((*uint16)(ptr(p)), len(u)), u)
	procGlobalUnlock.Call(h)
	if r, _, e := procSetClipboardData.Call(cfUnicodeText, h); r == 0 {
		procGlobalFree.Call(h) // ownership was not transferred
		return fmt.Errorf("SetClipboardData: %w", e)
	}
	return nil // the system owns h now
}

func winRead() (string, error) {
	if err := openClipboard(); err != nil {
		return "", err
	}
	defer procCloseClipboard.Call()
	h, _, _ := procGetClipboardData.Call(cfUnicodeText)
	if h == 0 {
		return "", errors.New("clipboard has no text")
	}
	p, _, e := procGlobalLock.Call(h)
	if p == 0 {
		return "", fmt.Errorf("GlobalLock: %w", e)
	}
	defer procGlobalUnlock.Call(h)
	// Walk to the NUL terminator.
	n := 0
	for *(*uint16)(unsafe.Add(ptr(p), n*2)) != 0 {
		n++
	}
	return windows.UTF16ToString(unsafe.Slice((*uint16)(ptr(p)), n)), nil
}
