package home

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestEnsureTRADY_HOME(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "trady-home")
	t.Setenv("TRADY_HOME", home)
	got, err := Ensure()
	if err != nil {
		t.Fatal(err)
	}
	if got != home {
		t.Fatalf("Dir = %q, want %q", got, home)
	}
	st, err := os.Stat(got)
	if err != nil {
		t.Fatal(err)
	}
	if !st.IsDir() {
		t.Fatalf("%s is not a directory", got)
	}
}

// Private says whether only the user trady runs as may open a folder.
func TestPrivate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix modes; home_windows_test.go has the Windows test")
	}
	d := filepath.Join(t.TempDir(), "home")
	t.Setenv("TRADY_HOME", d)
	if _, err := Ensure(); err != nil {
		t.Fatal(err)
	}
	if ok, err := Private(d); err != nil || !ok {
		t.Fatalf("a home trady made: private %v, %v", ok, err)
	}
	if err := os.Chmod(d, 0o755); err != nil {
		t.Fatal(err)
	}
	if ok, err := Private(d); err != nil || ok {
		t.Fatalf("a home others may read: private %v, %v", ok, err)
	}
}
