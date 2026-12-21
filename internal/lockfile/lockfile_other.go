//go:build !unix && !windows

package lockfile

import "os"

// trady is built for macOS, Linux and Windows; elsewhere the lock is not
// taken.
func tryLock(*os.File) (bool, error) { return true, nil }

func unlockFile(*os.File) error { return nil }
