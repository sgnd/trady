//go:build !windows

package cli

import "golang.org/x/sys/unix"

// mayWrite says why this user may not make files in the folder dir, or
// nil. It only asks the system, so a dry run may call it.
func mayWrite(dir string) error { return unix.Access(dir, unix.W_OK|unix.X_OK) }
