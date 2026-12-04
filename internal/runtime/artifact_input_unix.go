//go:build !windows

package runtime

import "os"

func publishArtifactInput(base *os.Root, temp, target string) error {
	return base.Rename(temp, target)
}
