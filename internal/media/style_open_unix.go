//go:build unix

package media

import "syscall"

// openNoWait opens a pipe without waiting for its writer.
const openNoWait = syscall.O_NONBLOCK
