//go:build !unix

package media

// openNoWait is 0 where open does not wait on a pipe the way Unix does.
const openNoWait = 0
