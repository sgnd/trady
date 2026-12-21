//go:build windows

package home

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

// letUsersRead gives the folder d an inherited rule that lets every user
// of the computer read it and what is made in it.
func letUsersRead(t *testing.T, d string) {
	t.Helper()
	me, err := currentUser()
	if err != nil {
		t.Fatal(err)
	}
	sd, err := windows.SecurityDescriptorFromString("D:(A;OICI;FA;;;" + me.String() + ")(A;OICI;GR;;;BU)")
	if err != nil {
		t.Fatal(err)
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		t.Fatal(err)
	}
	if err := windows.SetNamedSecurityInfo(d, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION, nil, nil, dacl, nil); err != nil {
		t.Fatal(err)
	}
}

// A home trady makes in a folder that every user may read is open to its
// own user only, and so is a file made in it, such as the store key. A
// folder made there without trady is not: the check can fail.
func TestEnsureMakesAnOwnerOnlyHome(t *testing.T) {
	parent := t.TempDir()
	letUsersRead(t, parent)
	other := filepath.Join(parent, "other")
	if err := os.Mkdir(other, 0o700); err != nil {
		t.Fatal(err)
	}
	if ok, err := Private(other); err != nil || ok {
		t.Fatalf("a folder every user may read: private %v, %v", ok, err)
	}

	t.Setenv("TRADY_HOME", filepath.Join(parent, "home"))
	d, err := Ensure()
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := Private(d); err != nil || !ok {
		t.Fatalf("the home trady made: private %v, %v", ok, err)
	}
	key := filepath.Join(d, "store.key")
	if err := os.WriteFile(key, []byte("k"), 0o600); err != nil {
		t.Fatal(err)
	}
	if ok, err := Private(key); err != nil || !ok {
		t.Fatalf("a file in the home: private %v, %v", ok, err)
	}
}
