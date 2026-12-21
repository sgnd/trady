// Package home resolves TRADY_HOME (default ~/.trady) and keeps it private.
package home

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// Dir is the folder for the sealed store and runtime files.
// Override with TRADY_HOME.
func Dir() (string, error) {
	if h := os.Getenv("TRADY_HOME"); h != "" {
		return filepath.Clean(h), nil
	}
	d, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("home: user home: %w", err)
	}
	return filepath.Join(d, ".trady"), nil
}

// Ensure creates Dir if missing, open to the user trady runs as only:
// mode 0700, and on Windows an access list with that user alone. A folder
// that is there already is left as it is; doctor warns when it is not
// private (Private). When Windows does not take the access list, Ensure
// goes on, and doctor warns.
func Ensure() (string, error) {
	d, err := Dir()
	if err != nil {
		return "", err
	}
	_, err = os.Stat(d)
	missing := errors.Is(err, fs.ErrNotExist)
	if err := os.MkdirAll(d, 0o700); err != nil {
		return "", fmt.Errorf("home: make %s: %w", d, err)
	}
	if missing {
		_ = restrict(d)
	}
	return d, nil
}
