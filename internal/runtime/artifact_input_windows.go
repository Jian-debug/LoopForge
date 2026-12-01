package runtime

import (
	"errors"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

func publishArtifactInput(base *os.Root, temp, target string) error {
	if err := base.Rename(temp, target); !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		return err
	}
	// Windows denies a normal rename over the previous node's read-only input.
	// Replace the directory entry atomically without changing the old file's
	// attributes (it may have other links). Pin both names to the staged parent.
	parent, err := base.Open(filepath.Dir(temp))
	if err != nil {
		return err
	}
	defer parent.Close()
	source, err := windows.NewNTUnicodeString(filepath.Base(temp))
	if err != nil {
		return err
	}
	dir := windows.Handle(parent.Fd())
	attrs := windows.OBJECT_ATTRIBUTES{RootDirectory: dir, ObjectName: source}
	attrs.Length = uint32(unsafe.Sizeof(attrs))
	var handle windows.Handle
	var status windows.IO_STATUS_BLOCK
	err = windows.NtCreateFile(&handle, windows.DELETE, &attrs, &status, nil, 0,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		windows.FILE_OPEN, windows.FILE_OPEN_REPARSE_POINT|windows.FILE_NON_DIRECTORY_FILE, 0, 0)
	if err != nil {
		return &os.PathError{Op: "open staged input", Path: temp, Err: err}
	}
	defer windows.CloseHandle(handle)
	name, err := windows.UTF16FromString(filepath.Base(target))
	if err != nil {
		return err
	}
	// FILE_RENAME_INFORMATION_EX contains a variable-length UTF-16 basename.
	var info struct {
		Flags          uint32
		RootDirectory  windows.Handle
		FileNameLength uint32
		FileName       [windows.MAX_PATH]uint16
	}
	if len(name)-1 > len(info.FileName) {
		return &os.PathError{Op: "rename input", Path: target, Err: windows.ERROR_FILENAME_EXCED_RANGE}
	}
	info.Flags = windows.FILE_RENAME_REPLACE_IF_EXISTS | windows.FILE_RENAME_POSIX_SEMANTICS | windows.FILE_RENAME_IGNORE_READONLY_ATTRIBUTE
	info.RootDirectory = dir
	info.FileNameLength = uint32(copy(info.FileName[:], name[:len(name)-1])) * 2
	const fileRenameInformationEx = 65
	if err := windows.NtSetInformationFile(handle, &status, (*byte)(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)), fileRenameInformationEx); err != nil {
		return &os.LinkError{Op: "replace read-only input", Old: temp, New: target, Err: err}
	}
	return nil
}
