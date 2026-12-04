//go:build !linux

package gitwork

import "os"

// Platforms without /proc/self/fd use the bounded copy from the open handle.
func linkReviewObject(*os.File, string) bool { return false }
