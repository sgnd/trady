package link

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// folderID is the shape of the folder name Fetch's caller gives: the
// 32 hex digits of a source ID.
var folderID = regexp.MustCompile(`^[0-9a-f]{32}$`)

// ErrGone means the folder of a fetched recording is not there any more.
var ErrGone = errors.New("the folder is gone already")

// FetchedFolder says which folder `source remove` may remove for a
// recording fetched from a link: the folder file is in, but only when it
// is exactly a folder Trady makes. file must be root/<32 hex>/source.<ext>
// with an extension Trady takes; root and the folder must be real
// folders, not symbolic links; and the folder, resolved, must sit directly
// in root, resolved. Any other path is an error, and nothing may be
// removed.
func FetchedFolder(root, file string) (string, error) {
	refuse := func(why string) (string, error) {
		return "", fmt.Errorf("%s is not a folder Trady made for a link: %s", file, why)
	}
	if root == "" || !filepath.IsAbs(root) || !filepath.IsAbs(file) {
		return refuse("the paths are not absolute")
	}
	root = filepath.Clean(root)
	file = filepath.Clean(file)
	dir := filepath.Dir(file)
	name := filepath.Base(file)
	ext := strings.ToLower(filepath.Ext(name))
	switch {
	case filepath.Dir(dir) != root:
		return refuse("it is not one folder below " + root)
	case !folderID.MatchString(filepath.Base(dir)):
		return refuse("its folder is not named by a source ID")
	case name != File+filepath.Ext(name) || !slices.Contains(mediaExts, ext):
		return refuse("it is not a video Trady fetched")
	}
	for _, p := range []string{root, dir} {
		st, err := os.Lstat(p)
		if errors.Is(err, os.ErrNotExist) {
			return "", ErrGone
		}
		if err != nil {
			return refuse(err.Error())
		}
		if !st.IsDir() {
			return refuse(p + " is not a folder (a link or a file)")
		}
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return refuse(err.Error())
	}
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return refuse(err.Error())
	}
	if realDir != filepath.Join(realRoot, filepath.Base(dir)) || realDir == realRoot {
		return refuse("it does not resolve to a folder directly in " + root)
	}
	return dir, nil
}

// RemoveFetched removes the folder FetchedFolder allows, with what is in
// it. It removes nothing when the check fails.
func RemoveFetched(root, file string) (string, error) {
	dir, err := FetchedFolder(root, file)
	if err != nil {
		return "", err
	}
	if err := os.RemoveAll(dir); err != nil && !errors.Is(err, os.ErrNotExist) {
		return dir, err
	}
	return dir, nil
}
