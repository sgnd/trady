package link

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

const testID = "0123456789abcdef0123456789abcdef"

// FetchedFolder allows exactly root/<32 hex>/source.<ext> as a real
// folder in root; every other path is refused, and RemoveFetched then
// removes nothing.
func TestFetchedFolder(t *testing.T) {
	root := filepath.Join(t.TempDir(), "sources")
	dir := filepath.Join(root, testID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	video := filepath.Join(dir, "source.webm")
	if err := os.WriteFile(video, []byte("v"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := FetchedFolder(root, video); err != nil || got != dir {
		t.Fatalf("FetchedFolder = %q, %v; want %q", got, err, dir)
	}
	other := filepath.Join(t.TempDir(), testID)
	if err := os.MkdirAll(other, 0o700); err != nil {
		t.Fatal(err)
	}
	refused := map[string]string{
		"the root itself":              filepath.Join(root, "source.mp4"),
		"two folders below":            filepath.Join(dir, testID, "source.mp4"),
		"a folder not named by an ID":  filepath.Join(root, "ep1", "source.mp4"),
		"an upper-case ID":             filepath.Join(root, "0123456789ABCDEF0123456789ABCDEF", "source.mp4"),
		"another file name":            filepath.Join(dir, "talk.mp4"),
		"the info file":                filepath.Join(dir, "source.info.json"),
		"an extension Trady not takes": filepath.Join(dir, "source.desktop"),
		"a folder outside root":        filepath.Join(other, "source.mp4"),
		"dot segments":                 root + "/../sources/" + testID + "/../" + testID + "x/source.mp4",
		"a relative path":              filepath.Join("sources", testID, "source.mp4"),
	}
	for what, p := range refused {
		if got, err := FetchedFolder(root, p); err == nil {
			t.Errorf("%s: %s allowed as %s", what, p, got)
		}
	}
	if _, err := FetchedFolder(root, filepath.Join(root, "fedcba9876543210fedcba9876543210", "source.mp4")); !errors.Is(err, ErrGone) {
		t.Errorf("a folder that is gone: %v, want ErrGone", err)
	}
	if runtime.GOOS != "windows" {
		link := filepath.Join(root, "fedcba9876543210fedcba9876543210")
		if err := os.Symlink(other, link); err != nil {
			t.Fatal(err)
		}
		if _, err := RemoveFetched(root, filepath.Join(link, "source.mp4")); err == nil {
			t.Error("a symbolic link in root was allowed")
		}
		if _, err := os.Stat(other); err != nil {
			t.Errorf("the folder a link points to was touched: %v", err)
		}
	}
	if got, err := RemoveFetched(root, video); err != nil || got != dir {
		t.Fatalf("RemoveFetched = %q, %v", got, err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("the folder is still there: %v", err)
	}
	if _, err := os.Stat(root); err != nil {
		t.Errorf("the root was touched: %v", err)
	}
}
