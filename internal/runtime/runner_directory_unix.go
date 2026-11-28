//go:build !windows

package runtime

import (
	"fmt"
	"os"
	"syscall"
)

func repositoryCacheParent() string {
	return fmt.Sprintf("/tmp/.loopforge-repository-cache-%d", os.Geteuid())
}

func ensureRunnerDirectory(dir string, mode os.FileMode) error {
	if err := os.Mkdir(dir, mode); err != nil && !os.IsExist(err) {
		return err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	owner, ok := info.Sys().(*syscall.Stat_t)
	if !ok || int(owner.Uid) != os.Geteuid() || !info.IsDir() || info.Mode().Perm()&^mode != 0 {
		return fmt.Errorf("directory must be owned by the Runner with permissions %o or stricter: %s", mode, dir)
	}
	return nil
}
