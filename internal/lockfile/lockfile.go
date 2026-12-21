// Package lockfile takes a lock that every trady process on this computer
// sees: the store's lock, so one process writes it at a time, and the lock
// of the one heavy run. The system lets the lock go when its process ends,
// so a crash never leaves it held.
package lockfile

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"
)

// ErrBusy means another process held the lock until the wait ended.
var ErrBusy = errors.New("held by another trady process")

// poll is how often Lock tries again.
const poll = 50 * time.Millisecond

// TryLock takes the lock at path when it is free now. The file is made
// (0600) when it is not there. unlock lets the lock go and closes the file.
func TryLock(path string) (unlock func(), ok bool, err error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, false, err
	}
	ok, err = tryLock(f)
	if err != nil || !ok {
		f.Close()
		return nil, false, err
	}
	return func() {
		_ = unlockFile(f)
		f.Close()
	}, true, nil
}

// Lock takes the lock at path, trying again until ctx ends; then it
// returns ErrBusy.
func Lock(ctx context.Context, path string) (unlock func(), err error) {
	t := time.NewTimer(0)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("%s: %w", path, ErrBusy)
		case <-t.C:
		}
		unlock, ok, err := TryLock(path)
		if err != nil {
			return nil, err
		}
		if ok {
			return unlock, nil
		}
		t.Reset(poll)
	}
}
