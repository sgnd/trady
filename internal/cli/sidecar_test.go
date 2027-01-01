package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/sgnd/trady/internal/inventory"
	"github.com/sgnd/trady/internal/media"
	"github.com/sgnd/trady/internal/out"
)

// withSpeech makes ep1 a 1920x1080 video with a transcript that has words
// at 10 to 14 s and 50 to 52 s, and picks the moment 5 to 40 s titled
// "The plan & why".
func withSpeech(t *testing.T) (inventory.Source, inventory.Moment, string) {
	t.Helper()
	ctx, src := reAdd(t, inventory.Source{DurationSec: 600, Width: 1920, Height: 1080, Codec: "h264"})
	fakeFFmpegWithLibass(t)
	segs := []inventory.Segment{
		{StartSec: 10, EndSec: 14, Text: "Hello there friend.", Words: []inventory.Word{
			{Text: "Hello", StartSec: 10, EndSec: 11}, {Text: "there", StartSec: 11, EndSec: 12}, {Text: "friend.", StartSec: 12, EndSec: 14}}},
		{StartSec: 50, EndSec: 52, Text: "Later words.", Words: []inventory.Word{{Text: "Later", StartSec: 50, EndSec: 51}, {Text: "words.", StartSec: 51, EndSec: 52}}},
	}
	if _, err := inventory.SaveTranscript(ctx, src.ID, "test", "", segs); err != nil {
		t.Fatal(err)
	}
	m, err := inventory.AddMoment(ctx, inventory.Moment{SourceID: src.ID, Title: "The plan & why", Category: "picked", Score: 100, StartSec: 5, EndSec: 40, Picked: true})
	if err != nil {
		t.Fatal(err)
	}
	return src, m, filepath.Join(t.TempDir(), "out")
}

// clip create writes a .json beside each clip that says what it is, and
// the clip's record names it as Trady's.
func TestClipCreateWritesSidecar(t *testing.T) {
	src, m, to := withSpeech(t)
	code, env := trady(t, "clip", "create", "ep1", "--to", to)
	if code != 0 {
		t.Fatalf("exit %d: %v", code, env)
	}
	if r := resultOf(env); r["sidecar"] != "on" {
		t.Errorf("result sidecar %v, want on", r["sidecar"])
	}
	clip := filepath.Join(to, shortID(m.ID)+".mp4")
	path := filepath.Join(to, shortID(m.ID)+".json")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatalf("not JSON: %q", b)
	}
	want := map[string]any{
		"contract": 1.0, "version": Version, "clip": shortID(m.ID) + ".mp4", "source": "ep1", "moment": m.ID,
		"title": "The plan & why", "category": "picked", "score": 100.0, "picked": true,
		"start_sec": 5.0, "end_sec": 40.0, "frame": "original", "width": 1920.0, "height": 1080.0,
		"captions": map[string]any{"mode": "burn", "style": "highlight", "burned": true},
		"text":     "Hello there friend.",
	}
	if mustJSON(t, got) != mustJSON(t, want) {
		t.Errorf("sidecar\n got %s\nwant %s", mustJSON(t, got), mustJSON(t, want))
	}
	if !strings.Contains(string(b), "The plan & why") {
		t.Errorf("the title is escaped in the file: %s", b)
	}
	if runtime.GOOS != "windows" {
		if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
			t.Errorf("mode %v, want 0600", fi.Mode().Perm())
		}
	}
	clips, _ := inventory.ListClips(t.Context(), src.ID)
	if len(clips) != 1 || clips[0].Path != clip || clips[0].Sidecar != path {
		t.Errorf("clip records %+v: want the clip with its sidecar", clips)
	}
	if left, _ := filepath.Glob(filepath.Join(to, ".trady-cut-*")); len(left) != 0 {
		t.Errorf("left %v", left)
	}
}

// The sidecar names the .srt beside the clip when the captions went there,
// and the frame and size of a vertical clip.
func TestSidecarNamesSRTAndFrame(t *testing.T) {
	_, m, to := withSpeech(t)
	if code, env := trady(t, "clip", "create", "ep1", "--to", to, "--captions", "file", "--frame", "crop"); code != 0 {
		t.Fatalf("exit %d: %v", code, env)
	}
	var got clipSidecar
	b, _ := os.ReadFile(filepath.Join(to, shortID(m.ID)+".json"))
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	want := sidecarCaptions{Mode: "file", Style: "highlight", Burned: false, SRT: shortID(m.ID) + ".srt"}
	if got.Captions != want || got.Frame != media.FrameCrop || got.Width != 1080 || got.Height != 1920 {
		t.Errorf("captions %+v, frame %s %dx%d", got.Captions, got.Frame, got.Width, got.Height)
	}
}

// --sidecar off writes none, and lists none in --dry-run; a .json an
// earlier run wrote goes when the clip is cut again with --overwrite.
// Any other value is a usage error.
func TestClipCreateSidecarOff(t *testing.T) {
	src, m, to := withSpeech(t)
	path := filepath.Join(to, shortID(m.ID)+".json")
	_, env := trady(t, "clip", "create", "ep1", "--to", to, "--dry-run")
	if files := mustJSON(t, dataOf(env)["files"]); !strings.Contains(files, path) || dataOf(env)["sidecar"] != "on" {
		t.Errorf("--dry-run: %v, want %s listed", env, path)
	}
	_, env = trady(t, "clip", "create", "ep1", "--to", to, "--sidecar", "off", "--dry-run")
	if files := mustJSON(t, dataOf(env)["files"]); strings.Contains(files, ".json") || dataOf(env)["sidecar"] != "off" {
		t.Errorf("--sidecar off --dry-run: %v", env)
	}
	if code, env := trady(t, "clip", "create", "ep1", "--to", to, "--sidecar", "loud"); code != out.ExitUsage || !strings.Contains(mustJSON(t, env), "--sidecar is on or off") {
		t.Errorf("--sidecar loud: exit %d, %v", code, env)
	}

	if code, env := trady(t, "clip", "create", "ep1", "--to", to); code != 0 {
		t.Fatalf("first run: exit %d, %v", code, env)
	}
	if code, env := trady(t, "clip", "create", "ep1", "--to", to, "--sidecar", "off", "--overwrite"); code != 0 || resultOf(env)["sidecar"] != "off" {
		t.Fatalf("again with --sidecar off: exit %d, %v", code, env)
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Errorf("the old sidecar is still there: %v", err)
	}
	clips, _ := inventory.ListClips(t.Context(), src.ID)
	if len(clips) != 1 || clips[0].Sidecar != "" {
		t.Errorf("clip records %+v: want no sidecar", clips)
	}
}

// A .json that Trady did not write stops clip create with FILE_EXISTS, also
// with --overwrite, and nothing is cut; one Trady wrote is replaced only
// with --overwrite.
func TestClipCreateSidecarNeverReplacesAPersonsFile(t *testing.T) {
	src, m, to := withSpeech(t)
	path := filepath.Join(to, shortID(m.ID)+".json")
	writeFile(t, path, "a person's own notes")
	for _, args := range [][]string{{"clip", "create", "ep1", "--to", to}, {"clip", "create", "ep1", "--to", to, "--overwrite"}} {
		code, env := trady(t, args...)
		if c, msg, _ := errorOf(env); code != out.ExitConflict || c != codeFileExists || !strings.Contains(msg, path) {
			t.Fatalf("%v: exit %d, %v", args, code, env)
		}
	}
	if b, _ := os.ReadFile(path); string(b) != "a person's own notes" {
		t.Fatal("the person's file was written over")
	}
	if _, err := os.Lstat(filepath.Join(to, shortID(m.ID)+".mp4")); !os.IsNotExist(err) {
		t.Errorf("a clip was cut: %v", err)
	}

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if code, env := trady(t, "clip", "create", "ep1", "--to", to); code != 0 {
		t.Fatalf("first run: exit %d, %v", code, env)
	}
	if code, env := trady(t, "clip", "create", "ep1", "--to", to); code != out.ExitConflict {
		t.Fatalf("again without --overwrite: exit %d, %v", code, env)
	}
	writeFile(t, path, "stale")
	if code, env := trady(t, "clip", "create", "ep1", "--to", to, "--overwrite"); code != 0 {
		t.Fatalf("again with --overwrite: exit %d, %v", code, env)
	}
	if b, _ := os.ReadFile(path); !json.Valid(b) {
		t.Errorf("Trady's own sidecar was not replaced: %q", b)
	}
	clips, _ := inventory.ListClips(t.Context(), src.ID)
	if len(clips) != 1 || clips[0].Sidecar != path {
		t.Errorf("clip records %+v", clips)
	}
}

// A sidecar that cannot be written leaves the clip rendered, with a note
// that says why. Here a folder stands where the .json would go.
func TestSidecarThatCannotBeWritten(t *testing.T) {
	src, m, to := withSpeech(t)
	ms := []inventory.Moment{m}
	if err := os.MkdirAll(filepath.Join(to, shortID(m.ID)+".json", "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	// the folder is not a file Trady made, so the checks before the cut refuse it
	if e := checkTargets(clipTargets(to, ms, func(inventory.Moment) bool { return false }, true), map[string]bool{}, false, "ep1", ""); e == nil || e.Code != codeFileExists {
		t.Fatalf("checkTargets: %v, want FILE_EXISTS", e)
	}
	cl := inventory.Clip{SourceID: src.ID, MomentID: m.ID, Path: filepath.Join(to, shortID(m.ID)+".mp4"), Status: "rendered"}
	wrote := writeSidecar(&cl, true, map[string]bool{}, false, &runLog{w: &strings.Builder{}}, func() ([]byte, error) { return []byte("{}\n"), nil })
	if wrote || cl.Status != "rendered" || cl.Sidecar != "" || !strings.Contains(cl.Note, "the .json beside the clip was not written") {
		t.Errorf("clip %+v", cl)
	}
}

// SpokenText takes each word whose middle is in the window, and a segment
// without word times when it overlaps the window; markup and control
// characters do not reach the text.
func TestSpokenText(t *testing.T) {
	segs := []inventory.Segment{
		{StartSec: 0, EndSec: 4, Text: "one two", Words: []inventory.Word{{Text: "one", StartSec: 0, EndSec: 2}, {Text: "two", StartSec: 2, EndSec: 4}}},
		{StartSec: 4, EndSec: 6, Text: "old {\\an8}line\nbreak"},
		{StartSec: 6, EndSec: 9, Text: "x", Words: []inventory.Word{{Text: "three", StartSec: 6, EndSec: 7}, {Text: "four", StartSec: 8.5, EndSec: 9.5}}},
	}
	for _, tc := range []struct {
		start, end float64
		want       string
	}{
		{0, 10, "one two old an8line break three four"},
		{1.5, 8.9, "two old an8line break three"},
		{3.1, 4, ""},
		{20, 30, ""},
	} {
		if got := media.SpokenText(segs, tc.start, tc.end); got != tc.want {
			t.Errorf("%v to %v: %q, want %q", tc.start, tc.end, got, tc.want)
		}
	}
	if got := media.SpokenText(nil, 0, 10); got != "" {
		t.Errorf("no transcript: %q", got)
	}
}
