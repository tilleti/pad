package main

import (
	"os"
	"syscall"
)

const (
	fileShareRead   = 0x1
	fileShareWrite  = 0x2
	fileShareDelete = 0x4
)

// openHolder opens path for reading with the given sharing, like another program would.
func openHolder(kind, path string) (*os.File, error) {
	var share uint32
	switch kind {
	case "gostd":
		return os.Open(path) // Go itself: FILE_SHARE_READ|WRITE, no DELETE
	case "nodelete": // Notepad-like / antivirus-like: no FILE_SHARE_DELETE
		share = fileShareRead | fileShareWrite
	case "sharedelete": // well-behaved: allows delete/rename
		share = fileShareRead | fileShareWrite | fileShareDelete
	default:
		return os.Open(path)
	}
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := syscall.CreateFile(p, syscall.GENERIC_READ, share, nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(h), path), nil
}

func kinds() []string { return []string{"gostd", "nodelete", "sharedelete"} }
