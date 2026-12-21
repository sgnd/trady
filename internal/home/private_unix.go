//go:build !windows

package home

import "os"

// restrict has nothing to do here: MkdirAll made the folder with mode 0700.
func restrict(string) error { return nil }

// Private reports whether only the user trady runs as may open path: no
// permission bit for its group or for others.
func Private(path string) (bool, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return false, err
	}
	return fi.Mode().Perm()&0o077 == 0, nil
}
