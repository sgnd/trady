//go:build !darwin && !linux && !windows

package link

import "errors"

// diskFree is not read on this system; the folder cap still holds.
func diskFree(string) (int64, error) {
	return 0, errors.New("free disk space is not read on this system")
}
