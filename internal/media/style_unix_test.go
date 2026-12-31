//go:build unix

package media

import (
	"errors"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// A pipe put where the style file was, after the look at it, does not make
// the read wait for a writer: the file is opened without waiting and is
// checked on the open handle.
func TestReadStyleFileRefusesAPipe(t *testing.T) {
	fifo := filepath.Join(t.TempDir(), "style.json")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skipf("mkfifo: %v", err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := ReadStyleFile(fifo)
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, ErrStyleInvalid) {
			t.Errorf("a pipe: %v, want ErrStyleInvalid", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("opening a pipe waited for a writer")
	}
}
