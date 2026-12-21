package run

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/sgnd/trady/internal/home"
	"github.com/sgnd/trady/internal/lockfile"
)

const (
	// LogFile is what the worker prints: one line per step.
	LogFile   = "log"
	lockFile  = "lock"       // held by the worker for its whole life
	heavyLock = "heavy.lock" // held by the one heavy run that works now
	readMax   = 1 << 20      // the most one Read returns
)

var (
	ErrBadID  = errors.New("a run ID is 52 letters: a to z and 2 to 7")
	ErrAlive  = errors.New("the run is still running")
	ErrOffset = errors.New("the offset is past the end of the log")
)

// Root is the folder of every run, TRADY_HOME/runs (never the system's
// temporary folder). It is made 0700 when it is not there, and refused
// when it is a link or a file.
func Root() (string, error) {
	h, err := home.Ensure()
	if err != nil {
		return "", err
	}
	root := filepath.Join(h, "runs")
	if err := os.Mkdir(root, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return "", err
	}
	fi, err := os.Lstat(root)
	if err != nil {
		return "", err
	}
	if !fi.IsDir() {
		return "", fmt.Errorf("%s is not a folder; trady keeps its runs there", root)
	}
	if runtime.GOOS != "windows" && fi.Mode().Perm() != 0o700 {
		if err := os.Chmod(root, 0o700); err != nil {
			return "", err
		}
	}
	return root, nil
}

// Dir is the folder of run id. The ID is checked first, so no other path
// can come out of it.
func Dir(id string) (string, error) {
	if !ValidID(id) {
		return "", ErrBadID
	}
	root, err := Root()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, id), nil
}

// Make creates the folder of a new run (0700) with an empty log (0600).
// A folder that is there already is refused.
func Make(id string) error {
	dir, err := Dir(id)
	if err != nil {
		return err
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(dir, LogFile), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	return f.Close()
}

// Hold takes the lock of run id for the life of its worker. It waits a
// little, so a check of another process (Alive) that holds the lock for a
// moment does not stop the worker.
func Hold(id string) (release func(), err error) {
	dir, err := Dir(id)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return lockfile.Lock(ctx, filepath.Join(dir, lockFile))
}

// Alive says whether a worker holds the lock of run id. The system lets a
// lock go when its process ends, so a run whose worker died is not alive.
// A run whose folder is gone is not alive.
func Alive(id string) (bool, error) {
	dir, err := Dir(id)
	if err != nil {
		return false, err
	}
	if _, err := os.Lstat(dir); errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	unlock, ok, err := lockfile.TryLock(filepath.Join(dir, lockFile))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if ok {
		unlock()
	}
	return !ok, nil
}

// WaitHeavy waits until no other heavy run (a transcription or a render)
// works, then holds that place until release, or until ctx ends.
func WaitHeavy(ctx context.Context) (release func(), err error) {
	root, err := Root()
	if err != nil {
		return nil, err
	}
	return lockfile.Lock(ctx, filepath.Join(root, heavyLock))
}

// HeavyBusy says whether a heavy run works now.
func HeavyBusy() bool {
	root, err := Root()
	if err != nil {
		return false
	}
	unlock, ok, err := lockfile.TryLock(filepath.Join(root, heavyLock))
	if err != nil {
		return false
	}
	if ok {
		unlock()
	}
	return !ok
}

// Read returns the log of run id from byte from, at most 1 MiB. While the
// run may still write (whole false) it stops after the last full line, so
// the next read starts at a line start. next is where the next read
// starts. A run whose folder is gone has an empty log.
func Read(id string, from int64, whole bool) (text string, next int64, err error) {
	dir, err := Dir(id)
	if err != nil {
		return "", from, err
	}
	f, err := os.Open(filepath.Join(dir, LogFile))
	if errors.Is(err, os.ErrNotExist) {
		return "", from, nil
	}
	if err != nil {
		return "", from, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return "", from, err
	}
	if from < 0 || from > fi.Size() {
		return "", from, fmt.Errorf("%w: %d bytes", ErrOffset, fi.Size())
	}
	b, err := io.ReadAll(io.NewSectionReader(f, from, readMax))
	if err != nil {
		return "", from, err
	}
	if !whole || len(b) == readMax {
		if i := strings.LastIndexByte(string(b), '\n'); i >= 0 {
			b = b[:i+1]
		} else {
			b = nil
		}
	}
	return string(b), from + int64(len(b)), nil
}

// Remove removes the folder of run id: its log and its lock. A running
// run is refused (ErrAlive). A folder that is gone is no error, and a link
// in its place is refused: only a folder under Root is removed.
func Remove(id string) error {
	dir, err := Dir(id)
	if err != nil {
		return err
	}
	fi, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !fi.IsDir() {
		return fmt.Errorf("%s is not a run folder; nothing was removed", dir)
	}
	alive, err := Alive(id)
	if err != nil {
		return err
	}
	if alive {
		return ErrAlive
	}
	return os.RemoveAll(dir)
}

// Folder is the folder of one run and when it last changed.
type Folder struct {
	ID      string
	ModTime time.Time
}

// Folders lists the run folders under Root; any other name there is left
// out.
func Folders() ([]Folder, error) {
	root, err := Root()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	var list []Folder
	for _, e := range entries {
		if !e.IsDir() || !ValidID(e.Name()) {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		list = append(list, Folder{ID: e.Name(), ModTime: fi.ModTime()})
	}
	return list, nil
}
