package lockfile

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

// A lock held through one open file stops a second taker until it is let
// go. Two open files of the same process conflict as two processes do, so
// this shows what another trady would see.
func TestTryLockIsExclusive(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.lock")
	unlock, ok, err := TryLock(path)
	if err != nil || !ok {
		t.Fatalf("first take: ok %v, %v", ok, err)
	}
	if _, ok, err := TryLock(path); err != nil || ok {
		t.Fatalf("second take while held: ok %v, %v; want busy", ok, err)
	}
	unlock()
	unlock2, ok, err := TryLock(path)
	if err != nil || !ok {
		t.Fatalf("take after unlock: ok %v, %v", ok, err)
	}
	unlock2()
}

// Lock waits for the holder and gives up when its context ends, with
// ErrBusy.
func TestLockWaitsAndGivesUp(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.lock")
	unlock, ok, err := TryLock(path)
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	if _, err := Lock(ctx, path); !errors.Is(err, ErrBusy) {
		t.Fatalf("Lock on a held lock: %v, want ErrBusy", err)
	}

	got := make(chan error, 1)
	go func() {
		u, err := Lock(context.Background(), path)
		if err == nil {
			u()
		}
		got <- err
	}()
	time.Sleep(100 * time.Millisecond)
	unlock()
	select {
	case err := <-got:
		if err != nil {
			t.Fatalf("Lock after the holder let go: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Lock did not take a lock that was let go")
	}
}
