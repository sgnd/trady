package link

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

// The limits of one fetch. The length and size limits are also in the
// argument list, so yt-dlp stops early when it can; Trady checks them
// itself after the run.
const (
	MaxSeconds = 4 * 60 * 60 // the longest video, 4 hours
	GiB        = int64(1) << 30
)

// Limits bound one fetch.
type Limits struct {
	MaxSeconds float64       // the longest video
	MaxFile    int64         // the largest video file, by its length in bytes
	MaxFolder  int64         // the most the folder may hold while yt-dlp runs (parts and the merged file)
	MinFree    int64         // the free disk space a fetch needs before it starts
	Timeout    time.Duration // the whole run
	Watch      time.Duration // how often the folder size is read
}

// DefaultLimits are the limits of `trady source add LINK`.
var DefaultLimits = Limits{
	MaxSeconds: MaxSeconds,
	MaxFile:    4 * GiB,
	MaxFolder:  8 * GiB,
	MinFree:    9 * GiB,
	Timeout:    60 * time.Minute,
	Watch:      time.Second,
}

// mediaExts are the video and audio files Trady takes from yt-dlp, and
// sideExts the files it keeps beside one with --keep-info.
var (
	mediaExts = []string{".mp4", ".webm", ".mkv", ".m4a", ".mp3", ".opus", ".mov"}
	sideExts  = []string{".vtt", ".srt", ".ass", ".ttml", ".srv1", ".srv2", ".srv3", ".json3"}
)

// Request is one fetch.
type Request struct {
	Exe      string // the path of yt-dlp, checked with Check
	Link     Link
	Dir      string // the new folder for the video; its parent may exist
	KeepInfo bool
	Limits   Limits
	// Probe gives the length of the video in seconds, 0 when it is not
	// known. A video longer than Limits.MaxSeconds is refused.
	Probe func(ctx context.Context, path string) float64
}

// Result is what a fetch left in its folder.
type Result struct {
	File      string   // the video
	Info      string   // the info file, rewritten to its allowlist; "" without one
	Subtitles []string // the subtitle files
	Seconds   float64  // the length Probe gave
}

// ErrExists means the folder is there already; nothing was touched.
var ErrExists = errors.New("the folder for the video is there already")

// FetchError is a fetch that failed. Output is the end of what yt-dlp
// printed, cleaned with Clean.
type FetchError struct {
	Reason string
	Output string
}

func (e *FetchError) Error() string { return e.Reason }

// outputKeep is how much of yt-dlp's output Trady keeps while it runs,
// and outputShow how much of it an error shows.
const (
	outputKeep = 8 << 10
	outputShow = 2 << 10
)

// freeSpace is the free disk space of the folder dir; tests replace it.
var freeSpace = diskFree

// Fetch runs yt-dlp for r.Link into a new folder r.Dir, within r.Limits,
// and checks what it wrote: exactly one video with an extension Trady
// takes, no file it does not take, the size and the length within the
// limits. On any failure it removes the folder it made, and only that.
func Fetch(ctx context.Context, r Request) (Result, error) {
	parent := filepath.Dir(r.Dir)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return Result{}, err
	}
	if free, err := freeSpace(parent); err == nil && free < r.Limits.MinFree {
		return Result{}, &FetchError{Reason: fmt.Sprintf("the disk has %s free; a fetch needs %s (the video and its parts side by side)",
			bytesText(free), bytesText(r.Limits.MinFree))}
	}
	if err := os.Mkdir(r.Dir, 0o700); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return Result{}, ErrExists
		}
		return Result{}, err
	}
	res, err := fetch(ctx, r)
	if err != nil {
		if rerr := removeFolder(r.Dir); rerr != nil {
			return Result{}, notRemoved(err, r.Dir, rerr)
		}
		return Result{}, err
	}
	return res, nil
}

// removeAll, removeTries and removeWait remove a failed fetch's folder;
// tests replace them.
var (
	removeAll   = os.RemoveAll
	removeTries = 20
	removeWait  = 100 * time.Millisecond
)

// removeFolder removes dir, trying again for a short while: on Windows a
// file stays in use for a moment after the process that held it ended.
func removeFolder(dir string) error {
	var err error
	for i := 0; i < removeTries; i++ {
		if err = removeAll(dir); err == nil {
			return nil
		}
		time.Sleep(removeWait)
	}
	return err
}

// notRemoved adds to a fetch's error that its folder is still on disk,
// naming it, so it is never left without a word.
func notRemoved(err error, dir string, rerr error) error {
	left := fmt.Sprintf("; Trady could not remove its folder %s: %v", dir, rerr)
	var fe *FetchError
	if errors.As(err, &fe) {
		return &FetchError{Reason: fe.Reason + left, Output: fe.Output}
	}
	return fmt.Errorf("%w%s", err, left)
}

func fetch(ctx context.Context, r Request) (_ Result, err error) {
	rctx, cancel := context.WithTimeout(ctx, r.Limits.Timeout)
	defer cancel()
	var mu sync.Mutex
	why := "" // why Trady ended the run, when it did
	stop := func(reason string) {
		mu.Lock()
		if why == "" {
			why = reason
		}
		mu.Unlock()
		cancel()
	}
	tail := &tailBuffer{max: outputKeep}
	cmd := exec.CommandContext(rctx, r.Exe, Args(r.Link, r.KeepInfo)...) // #nosec G204 -- the person's yt-dlp, an argument list Trady built
	cmd.Dir = r.Dir
	cmd.Env = Env(os.Environ(), runtime.GOOS)
	cmd.Stdout, cmd.Stderr = tail, tail
	cmd.WaitDelay = 2 * time.Second
	t := newTree(cmd)
	cmd.Cancel = t.kill // set before Start: exec reads it from its own goroutine
	if err := cmd.Start(); err != nil {
		return Result{}, &FetchError{Reason: "yt-dlp did not start: " + err.Error()}
	}
	t.started()
	defer t.release()
	defer func() {
		if err != nil {
			// a failed run: end what yt-dlp started before Fetch removes the folder
			_ = t.kill()
		}
	}()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	tick := time.NewTicker(r.Limits.Watch)
	defer tick.Stop()
	var werr error
wait:
	for {
		select {
		case werr = <-done:
			break wait
		case <-tick.C:
			if n := folderSize(r.Dir); n > r.Limits.MaxFolder {
				stop(fmt.Sprintf("the download grew past %s, so Trady stopped it", bytesText(r.Limits.MaxFolder)))
			}
		case <-rctx.Done():
			if errors.Is(rctx.Err(), context.DeadlineExceeded) && ctx.Err() == nil {
				stop(fmt.Sprintf("yt-dlp took longer than %s, so Trady stopped it", r.Limits.Timeout))
			}
			_ = t.kill() // cmd.Cancel does not run once the process has ended
			werr = <-done
			break wait
		}
	}
	mu.Lock()
	reason := why
	mu.Unlock()
	output := tail.clean()
	switch {
	case reason != "":
		return Result{}, &FetchError{Reason: reason, Output: output}
	case ctx.Err() != nil:
		return Result{}, ctx.Err()
	case werr != nil:
		return Result{}, &FetchError{Reason: "yt-dlp failed: " + werr.Error(), Output: output}
	}
	res, ferr := checkFolder(r.Dir, r.KeepInfo, r.Limits)
	if ferr != nil {
		if errors.Is(ferr, errNoMedia) && strings.Contains(output, "does not pass filter") {
			ferr = errors.New("the video is a live stream, or longer than 4 hours, so yt-dlp skipped it")
		}
		return Result{}, &FetchError{Reason: ferr.Error(), Output: output}
	}
	if r.Probe != nil {
		res.Seconds = r.Probe(ctx, res.File)
		if res.Seconds > r.Limits.MaxSeconds {
			return Result{}, &FetchError{Reason: fmt.Sprintf("the video is %.0f seconds long, more than the %.0f Trady takes", res.Seconds, r.Limits.MaxSeconds)}
		}
	}
	if res.Info != "" {
		if err := RewriteInfo(res.Info); err != nil {
			_ = os.Remove(res.Info)
			res.Info = ""
		}
	}
	return res, nil
}

var errNoMedia = errors.New("yt-dlp wrote no video file")

// checkFolder reads what yt-dlp left in dir. The size of the video is its
// length in bytes (Stat), so a sparse file counts at its full length.
func checkFolder(dir string, keepInfo bool, lim Limits) (Result, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return Result{}, err
	}
	var res Result
	var media []string
	for _, e := range entries {
		name := e.Name()
		ext := strings.ToLower(filepath.Ext(name))
		switch {
		case !e.Type().IsRegular():
			return Result{}, fmt.Errorf("yt-dlp left %q, which is not a plain file", Clean([]byte(name), 120))
		case slices.Contains(mediaExts, ext) && name == File+ext:
			media = append(media, name)
		case slices.Contains(mediaExts, ext):
			return Result{}, fmt.Errorf("yt-dlp left a second media file, %q, besides the video", Clean([]byte(name), 120))
		case keepInfo && name == File+".info.json":
			res.Info = filepath.Join(dir, name)
		case keepInfo && strings.HasPrefix(name, File+".") && slices.Contains(sideExts, ext):
			res.Subtitles = append(res.Subtitles, filepath.Join(dir, name))
		default:
			return Result{}, fmt.Errorf("yt-dlp left %q, a file Trady does not take", Clean([]byte(name), 120))
		}
	}
	if len(media) == 0 {
		return Result{}, errNoMedia
	}
	res.File = filepath.Join(dir, media[0])
	st, err := os.Stat(res.File)
	if err != nil {
		return Result{}, err
	}
	if st.Size() > lim.MaxFile {
		return Result{}, fmt.Errorf("the video is %s, more than the %s Trady takes", bytesText(st.Size()), bytesText(lim.MaxFile))
	}
	return res, nil
}

// folderSize is the length of every plain file under dir, in bytes. Each
// size comes from os.Lstat of the file: on Windows the directory listing
// keeps the old size of a file that is still open for writing.
func folderSize(dir string) int64 {
	var n int64
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return nil
		}
		if info, err := os.Lstat(path); err == nil && info.Mode().IsRegular() {
			n += info.Size()
		}
		return nil
	})
	return n
}

func bytesText(n int64) string {
	if n >= GiB {
		return fmt.Sprintf("%.1f GiB", float64(n)/float64(GiB))
	}
	return fmt.Sprintf("%d bytes", n)
}

// tailBuffer keeps the last max bytes written to it.
type tailBuffer struct {
	mu  sync.Mutex
	max int
	b   []byte
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b = append(t.b, p...)
	if len(t.b) > t.max {
		t.b = append([]byte(nil), t.b[len(t.b)-t.max:]...)
	}
	return len(p), nil
}

func (t *tailBuffer) clean() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return Clean(t.b, outputShow)
}

// Clean makes program output safe to show: escape sequences and control
// characters other than line breaks are removed, bytes that are not UTF-8
// are replaced, and only the last max bytes are kept.
func Clean(b []byte, max int) string {
	var out strings.Builder
	for i := 0; i < len(b); i++ {
		c := b[i]
		switch {
		case c == 0x1b: // an escape sequence: ESC [ ... final, ESC ] ... BEL or ESC \, or ESC and one byte
			i = skipEscape(b, i)
		case c == '\n':
			out.WriteByte('\n')
		case c == '\t':
			out.WriteByte(' ')
		case c < 0x20 || c == 0x7f:
		default:
			out.WriteByte(c)
		}
	}
	s := strings.ToValidUTF8(out.String(), "?")
	// C1 controls (U+0080 to U+009F) can act as escapes in some terminals,
	// and direction marks reorder the text around them
	s = strings.Map(func(r rune) rune {
		if r >= 0x80 && r <= 0x9f || r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069 {
			return -1
		}
		return r
	}, s)
	if len(s) > max {
		s = s[len(s)-max:]
		s = strings.ToValidUTF8(s, "")
	}
	return strings.TrimSpace(s)
}

// skipEscape returns the index of the last byte of the escape sequence
// that starts at b[i].
func skipEscape(b []byte, i int) int {
	if i+1 >= len(b) {
		return i
	}
	switch b[i+1] {
	case '[':
		for j := i + 2; j < len(b); j++ {
			if b[j] >= 0x40 && b[j] <= 0x7e {
				return j
			}
		}
		return len(b) - 1
	case ']', 'P', '_', '^':
		for j := i + 2; j < len(b); j++ {
			if b[j] == 0x07 {
				return j
			}
			if b[j] == 0x1b && j+1 < len(b) && b[j+1] == '\\' {
				return j + 1
			}
		}
		return len(b) - 1
	}
	return i + 1
}
