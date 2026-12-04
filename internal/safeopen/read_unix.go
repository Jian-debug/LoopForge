//go:build unix

package safeopen

import (
	"os"
	"syscall"
)

// Read opens a file or directory beneath root without following a final symlink.
func Read(root *os.Root, path string) (*os.File, error) {
	return root.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
}
