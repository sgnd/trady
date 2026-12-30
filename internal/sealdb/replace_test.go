package sealdb

import (
	"context"
	"errors"
	"testing"
	"time"
)

// failRename makes the next n renames of the store fail as if another
// program had the file open, and takes the pauses between tries out. It
// returns the number of renames tried so far.
func failRename(t *testing.T, n int) (tried *int) {
	t.Helper()
	realRename, realInUse, realPause := rename, inUse, renamePause
	t.Cleanup(func() { rename, inUse, renamePause = realRename, realInUse, realPause })
	open := errors.New("the file is open in another program")
	tried = new(int)
	rename = func(from, to string) error {
		*tried++
		if *tried <= n {
			return open
		}
		return realRename(from, to)
	}
	inUse = func(err error) bool { return errors.Is(err, open) }
	renamePause = func() {}
	return tried
}

func setNote(db *DB, v string) error {
	return db.Update(context.Background(), func(tx *Tx) error { return tx.SetMeta("note", v) })
}

func noteOnDisk(t *testing.T, path string) string {
	t.Helper()
	meta, err := Peek(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	return meta["note"]
}

// A reader that has the store file open for a moment does not cost a
// change: the write tries again until the file is free.
func TestWriteOutlastsAReader(t *testing.T) {
	path, key, _ := newStore(t)
	db, err := Open(context.Background(), path, key)
	if err != nil {
		t.Fatal(err)
	}
	tried := failRename(t, 3)
	if err := setNote(db, "kept"); err != nil {
		t.Fatalf("a write while a reader had the file open: %v", err)
	}
	if got := noteOnDisk(t, path); got != "kept" || *tried != 4 {
		t.Errorf("note on disk %q after %d renames, want \"kept\" after 4", got, *tried)
	}
}

// A file that never gets free ends the write with its error, and any other
// failure ends it at the first try; the old store stays as it was.
func TestWriteGivesUp(t *testing.T) {
	path, key, _ := newStore(t)
	db, err := Open(context.Background(), path, key)
	if err != nil {
		t.Fatal(err)
	}
	tried := failRename(t, 1<<30)
	if err := setNote(db, "lost"); err == nil || !inUse(err) || *tried != renameTries {
		t.Errorf("a file that stays open: %v after %d renames, want its error after %d", err, *tried, renameTries)
	}
	*tried = 0
	inUse = func(error) bool { return false }
	if err := setNote(db, "lost"); err == nil || *tried != 1 {
		t.Errorf("another failure: %v after %d renames, want its error after 1", err, *tried)
	}
	if got := noteOnDisk(t, path); got != "" {
		t.Errorf("a write that failed changed the store: note %q", got)
	}
}

// The pause between rename tries is long enough for a reader to let go:
// 100 tries cover about 2 seconds.
func TestRenamePauseWaits(t *testing.T) {
	start := time.Now()
	renamePause()
	if d := time.Since(start); d < 15*time.Millisecond {
		t.Errorf("renamePause took %v, want about 20ms", d)
	}
}
