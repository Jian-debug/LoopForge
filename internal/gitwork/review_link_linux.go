package gitwork

import (
	"os"
	"strconv"

	"golang.org/x/sys/unix"
)

func linkReviewObject(file *os.File, target string) bool {
	fdPath := "/proc/self/fd/" + strconv.FormatUint(uint64(file.Fd()), 10)
	return unix.Linkat(unix.AT_FDCWD, fdPath, unix.AT_FDCWD, target, unix.AT_SYMLINK_FOLLOW) == nil
}
