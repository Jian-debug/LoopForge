//go:build unix

package runtime

import (
	"fmt"
	"os"
	"syscall"
)

func makePrivateDependencyCacheDirectory(path string) error {
	if err := os.Mkdir(path, 0700); err != nil && !os.IsExist(err) {
		return err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !privateDependencyCacheDirectory(path, info) {
		return fmt.Errorf("dependency cache must be a private, service-owned directory")
	}
	return nil
}

func privateDependencyCacheDirectory(_ string, info os.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(stat.Uid) == os.Geteuid() && info.IsDir() && info.Mode().Perm() == 0700
}
