//go:build windows

package sealdb

import (
	"context"
	"os"
	"testing"
)

// Windows itself refuses the rename while a reader has the store open, as
// Peek does for a moment without the store's lock. The reader here lets go
// at the first pause, so the test proves that the refusal happens, that
// inUse knows it, and that the write is kept.
func TestWriteOutlastsARealReader(t *testing.T) {
	path, key, _ := newStore(t)
	db, err := Open(context.Background(), path, key)
	if err != nil {
		t.Fatal(err)
	}
	reader, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	pauses, real := 0, renamePause
	t.Cleanup(func() { renamePause = real })
	renamePause = func() {
		pauses++
		reader.Close()
		real()
	}
	if err := setNote(db, "kept"); err != nil {
		t.Fatalf("a write while a reader had the file open: %v", err)
	}
	if got := noteOnDisk(t, path); got != "kept" || pauses == 0 {
		t.Errorf("note on disk %q after %d pauses, want \"kept\" after at least 1", got, pauses)
	}
}
