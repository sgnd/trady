//go:build windows

package sealdb

import (
	"errors"

	"golang.org/x/sys/windows"
)

// inUse says whether a rename failed because another program has one of the
// two files open. Windows answers a rename over an open file with either
// error; a folder without write permission gives the first one too.
var inUse = func(err error) bool {
	return errors.Is(err, windows.ERROR_ACCESS_DENIED) || errors.Is(err, windows.ERROR_SHARING_VIOLATION)
}
