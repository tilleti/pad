package atomic

import (
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

// fileRenameInfo mirrors FILE_RENAME_INFO (Flags form of the first union).
// On amd64/arm64: Flags@0, 4 bytes padding, RootDirectory@8, FileNameLength@16,
// FileName@20. unsafe.Offsetof gives the real offset on any arch.
type fileRenameInfo struct {
	Flags          uint32
	RootDirectory  windows.Handle
	FileNameLength uint32 // bytes, excluding terminator
	FileName       [1]uint16
}

const (
	renameReplaceIfExists = 0x1 // FILE_RENAME_FLAG_REPLACE_IF_EXISTS
	renamePosixSemantics  = 0x2 // FILE_RENAME_FLAG_POSIX_SEMANTICS
)

// posixRename renames src over dst with POSIX semantics (Windows 10 1607+,
// NTFS): succeeds even when other handles to dst are open. src must be closed
// by us; it is reopened here with DELETE access.
func posixRename(src, dst string) error {
	abs, err := filepath.Abs(dst)
	if err != nil {
		return err
	}
	name, err := windows.UTF16FromString(abs) // includes trailing NUL
	if err != nil {
		return err
	}
	chars := len(name) - 1

	sp, err := windows.UTF16PtrFromString(src)
	if err != nil {
		return err
	}
	h, err := windows.CreateFile(sp, windows.DELETE|windows.SYNCHRONIZE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)

	off := unsafe.Offsetof(fileRenameInfo{}.FileName)
	size := off + uintptr(chars)*2 + 2
	// uint64 backing array guarantees 8-byte alignment for the struct header.
	buf := make([]uint64, (size+7)/8)
	info := (*fileRenameInfo)(unsafe.Pointer(&buf[0]))
	info.Flags = renameReplaceIfExists | renamePosixSemantics
	info.FileNameLength = uint32(chars * 2)
	copy(unsafe.Slice((*uint16)(unsafe.Add(unsafe.Pointer(info), off)), chars+1), name)

	return windows.SetFileInformationByHandle(h, windows.FileRenameInfoEx,
		(*byte)(unsafe.Pointer(info)), uint32(size))
}
