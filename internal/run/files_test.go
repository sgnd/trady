package run

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func newRun(t *testing.T) string {
	t.Helper()
	t.Setenv("TRADY_HOME", t.TempDir())
	id, err := NewID()
	if err != nil {
		t.Fatal(err)
	}
	if err := Make(id); err != nil {
		t.Fatal(err)
	}
	return id
}

// A run's folder is 0700 under TRADY_HOME/runs and its log 0600, so no
// other user reads what a run printed. A second Make of one ID is refused.
func TestMakeKeepsTheRunPrivate(t *testing.T) {
	id := newRun(t)
	dir, err := Dir(id)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(os.Getenv("TRADY_HOME"), "runs", id); dir != want {
		t.Fatalf("Dir %s, want %s", dir, want)
	}
	if err := Make(id); err == nil {
		t.Error("a second Make of the same run: want an error")
	}
	if runtime.GOOS == "windows" {
		t.Skip("Windows keeps no Unix mode bits")
	}
	for path, want := range map[string]os.FileMode{filepath.Dir(dir): 0o700, dir: 0o700, filepath.Join(dir, LogFile): 0o600} {
		if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != want {
			t.Errorf("%s: %v %v, want %v", path, fi.Mode().Perm(), err, want)
		}
	}
}

// Every path comes from a checked ID: a made-up one names nothing.
func TestDirRefusesABadID(t *testing.T) {
	t.Setenv("TRADY_HOME", t.TempDir())
	for _, id := range []string{"../../etc", "", "ABC"} {
		if _, err := Dir(id); !errors.Is(err, ErrBadID) {
			t.Errorf("Dir(%q): %v, want ErrBadID", id, err)
		}
		if err := Remove(id); !errors.Is(err, ErrBadID) {
			t.Errorf("Remove(%q): %v, want ErrBadID", id, err)
		}
	}
}

// While a run may still write, a read ends at the last full line, so the
// next one starts at a line start; a whole read takes the rest. An offset
// past the end is an error, not an empty read.
func TestReadStopsAtALineEnd(t *testing.T) {
	id := newRun(t)
	dir, _ := Dir(id)
	if err := os.WriteFile(filepath.Join(dir, LogFile), []byte("one\ntwo\nthr"), 0o600); err != nil {
		t.Fatal(err)
	}
	text, next, err := Read(id, 0, false)
	if err != nil || text != "one\ntwo\n" || next != 8 {
		t.Fatalf("read while running: %q %d %v", text, next, err)
	}
	text, next, err = Read(id, next, true)
	if err != nil || text != "thr" || next != 11 {
		t.Fatalf("whole read: %q %d %v", text, next, err)
	}
	if _, _, err := Read(id, 12, true); !errors.Is(err, ErrOffset) {
		t.Fatalf("read past the end: %v, want ErrOffset", err)
	}
}

// Remove takes the folder away, refuses a link in its place, and lists
// nothing but run folders.
func TestRemoveAndFolders(t *testing.T) {
	id := newRun(t)
	root, _ := Root()
	if err := os.WriteFile(filepath.Join(root, "notes.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	list, err := Folders()
	if err != nil || len(list) != 1 || list[0].ID != id {
		t.Fatalf("Folders: %+v %v", list, err)
	}
	if err := Remove(id); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, id)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the folder is still there: %v", err)
	}
	if err := Remove(id); err != nil {
		t.Errorf("removing a run that is gone: %v", err)
	}
	if runtime.GOOS == "windows" {
		t.Skip("a link needs extra rights on Windows")
	}
	elsewhere := t.TempDir()
	keep := filepath.Join(elsewhere, "keep")
	if err := os.WriteFile(keep, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	other, _ := NewID()
	if err := os.Symlink(elsewhere, filepath.Join(root, other)); err != nil {
		t.Fatal(err)
	}
	if err := Remove(other); err == nil {
		t.Error("Remove followed a link")
	}
	if _, err := os.Stat(keep); err != nil {
		t.Errorf("a file behind the link is gone: %v", err)
	}
}
