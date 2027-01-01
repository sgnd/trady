package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sgnd/trady/internal/inventory"
	"github.com/sgnd/trady/internal/media"
	"github.com/sgnd/trady/internal/out"
)

// withPause gives ep1 words from 10 to 12 s and from 15 to 18 s with a
// silence between them, and the picked moment of withSpeech, 5 to 40 s.
func withPause(t *testing.T) (inventory.Source, inventory.Moment, string) {
	t.Helper()
	src, m, to := withSpeech(t)
	segs := []inventory.Segment{
		{StartSec: 10, EndSec: 12, Text: "One secret.", Words: []inventory.Word{{Text: "One", StartSec: 10, EndSec: 11}, {Text: "secret.", StartSec: 11, EndSec: 12}}},
		{StartSec: 15, EndSec: 18, Text: "Never four five.", Words: []inventory.Word{{Text: "Never", StartSec: 15, EndSec: 16}, {Text: "four", StartSec: 16, EndSec: 17}, {Text: "five.", StartSec: 17, EndSec: 18}}},
	}
	if _, err := inventory.SaveTranscript(t.Context(), src.ID, "test", "", segs); err != nil {
		t.Fatal(err)
	}
	// on the clock of the moment, which starts at 5 s
	t.Setenv("FAKE_SILENCES", "[silencedetect @ 0x1] silence_start: 7\n[silencedetect @ 0x1] silence_end: 10 | silence_duration: 3")
	return src, m, to
}

func TestClipCreateCutPausesFlag(t *testing.T) {
	ctx, _ := withVideo(t)
	fakeFFmpegWithLibass(t)
	for _, v := range []string{"yes", "ON", "0.5"} {
		code, env := trady(t, "clip", "create", "ep1", "--cut-pauses", v)
		cd, msg, _ := errorOf(env)
		if code != out.ExitUsage || cd != codeUsage || !strings.Contains(msg, "--cut-pauses is on or off, not") {
			t.Errorf("--cut-pauses %q: exit %d, %v", v, code, env)
		}
	}
	if runs, _ := inventory.ListRuns(ctx); len(runs) != 0 {
		t.Errorf("a wrong flag started a run: %v", runs)
	}
}

// With --cut-pauses on, the clip, its captions, its teaser, its heading and
// its sidecar are on one clock without the pause, and the dry run counts
// what the run cuts.
func TestClipCreateCutPauses(t *testing.T) {
	_, m, to := withPause(t)
	rec := recordArgs(t)
	args := []string{"clip", "create", "ep1", "--to", to, "--cut-pauses", "on", "--teaser", "on", "--heading-for", "all"}
	_, plan := trady(t, append(args, "--dry-run")...)
	code, env := trady(t, args...)
	r, p := resultOf(env), dataOf(plan)
	if code != 0 || r["cut_pauses"] != "on" || r["pauses_cut"] != 1.0 || r["pauses_sec"] != 2.69 || r["pauses_note"] != nil {
		t.Fatalf("exit %d: %v", code, env)
	}
	for _, k := range []string{"cut_pauses", "pauses_cut", "pauses_sec", "pauses_note"} {
		if p[k] != r[k] {
			t.Errorf("%s: the dry run says %v, the run %v", k, p[k], r[k])
		}
	}
	if mustJSON(t, p["files"]) != mustJSON(t, r["files"]) {
		t.Errorf("files: the dry run says %v, the run %v", p["files"], r["files"])
	}
	// "secret. Never" scores highest: 10.8 to 16 s, 2.51 s once the pause is out
	ff := argsOf(t, rec)
	if i := slices.Index(ff, "-ss"); ff[i+1] != "10.800" || ff[i+3] != "5.200" {
		t.Errorf("the teaser's span:\n%s", strings.Join(ff, "\n"))
	}
	graph := ff[slices.Index(ff, "-filter_complex")+1]
	for _, want := range []string{"gte(t,1.3505)*lt(t,4.0405)", "gte(t,7.1505)*lt(t,9.8405)", "[pv0][pa0][pv1][pa1]concat=n=2:v=1:a=1[c][a]"} {
		if !strings.Contains(graph, want) {
			t.Errorf("no %s in %s", want, graph)
		}
	}
	ass, err := os.ReadFile(rec + ".ass")
	if err != nil {
		t.Fatal(err)
	}
	// Never plays 1.51 s into the teaser, and 7.31 s into the moment after it
	for _, want := range []string{"Dialogue: 0,0:00:01.51,0:00:02.51,", "Dialogue: 0,0:00:09.82,0:00:12.82,"} {
		if !strings.Contains(string(ass), want) {
			t.Errorf("no caption %s in\n%s", want, ass)
		}
	}
	sc := sidecarOf(t, to, m)
	if sc.StartSec != 5 || sc.EndSec != 40 || sc.Teaser == nil || *sc.Teaser != (sidecarSpan{10.8, 16}) ||
		!slices.Equal(sc.Pauses, []sidecarSpan{{12.1505, 14.8405}}) || sc.Text != "One secret. Never four five." {
		t.Errorf("sidecar %+v, teaser %+v", sc, sc.Teaser)
	}
	if sc.Heading == nil || sc.Heading.StartSec != 2.51 || sc.Heading.EndSec != 34.82 {
		t.Errorf("heading %+v; want it from 2.51 s to the end at 34.82 s", sc.Heading)
	}
	_, text, _ := tradyText(t, append(args, "--dry-run", "--overwrite")...)
	if !strings.Contains(text, "\npauses: a silence of 0.7 s or more between words is cut to 0.3 s; 1 pause to cut, 2.7 s in all\n") {
		t.Errorf("dry run text:\n%s", text)
	}
}

// Off by default: the same arguments as before, no search for silences and
// no pauses in the sidecar.
func TestClipCreateKeepsPausesByDefault(t *testing.T) {
	_, m, to := withPause(t)
	rec := recordArgs(t)
	code, env := trady(t, "clip", "create", "ep1", "--to", to)
	if r := resultOf(env); code != 0 || r["cut_pauses"] != "off" || r["pauses_cut"] != nil || r["pauses_sec"] != nil {
		t.Fatalf("exit %d: %v", code, env)
	}
	args := argsOf(t, rec)
	if i := slices.Index(args, "-t"); args[i+1] != "35.000" || slices.Contains(args, "-af") {
		t.Errorf("ffmpeg arguments:\n%s", strings.Join(args, "\n"))
	}
	if sc := sidecarOf(t, to, m); sc.Pauses != nil {
		t.Errorf("pauses %v", sc.Pauses)
	}
}

// A transcript without word times keeps its pauses, with a note in the
// result, in the dry run and on the clip.
func TestClipCreateCutPausesWithoutWordTimes(t *testing.T) {
	src, m, to := withPause(t)
	if _, err := inventory.SaveTranscript(t.Context(), src.ID, "", "en", []inventory.Segment{{StartSec: 10, EndSec: 18, Text: "One secret. Never four five."}}); err != nil {
		t.Fatal(err)
	}
	args := []string{"clip", "create", "ep1", "--to", to, "--cut-pauses", "on"}
	const why = "1 of 1 clips keep their pauses: their moments have no speech with word times"
	_, plan := trady(t, append(args, "--dry-run")...)
	if d := dataOf(plan); d["pauses_cut"] != 0.0 || !strings.HasPrefix(d["pauses_note"].(string), why) {
		t.Errorf("dry run: %v", plan)
	}
	code, env := trady(t, args...)
	r := resultOf(env)
	if note, _ := r["pauses_note"].(string); code != 0 || r["pauses_cut"] != 0.0 || !strings.HasPrefix(note, why) || !strings.Contains(note, "trady clip list ep1") {
		t.Fatalf("exit %d: %v", code, env)
	}
	clips, _ := inventory.ListClips(t.Context(), src.ID)
	if len(clips) != 1 || clips[0].MomentID != m.ID || !strings.Contains(clips[0].Note, "pauses kept: the moment has no speech with word times") {
		t.Errorf("clips %+v", clips)
	}
}

// A run started before --cut-pauses existed has none in its flags: its
// pauses stay.
func TestClipWorkWithoutCutPausesFlag(t *testing.T) {
	src, _, to := withPause(t)
	flags := map[string]string{"--to": filepath.Join(to, "old"), "--style": media.DefaultStyle.Name, "--captions": captionsOff}
	res := clipWork(t.Context(), src, flags, &runLog{w: io.Discard})
	if d, ok := res.data.(clipCreateData); res.err != nil || !ok || d.CutPauses != modeOff || d.PausesCut != nil {
		t.Fatalf("result %+v", res)
	}
}

// A moment with more pauses than one clip has cut: the dry run, the result
// and the clip say how many stay.
func TestClipCreateSaysHowManyPausesStay(t *testing.T) {
	ctx, src := reAdd(t, inventory.Source{DurationSec: 600, Width: 1920, Height: 1080, Codec: "h264"})
	fakeFFmpegWithLibass(t)
	pickWindow(t, src, 0, 180)
	const pauses = media.MaxPauses + 2
	var words []inventory.Word
	var silences strings.Builder
	for i := range pauses + 1 { // a word of 0.3 s, then 0.8 s of silence
		at := float64(i) * 1.1
		words = append(words, inventory.Word{Text: "la", StartSec: at, EndSec: at + 0.3})
		if i < pauses {
			fmt.Fprintf(&silences, "[silencedetect @ 0x1] silence_start: %.1f\n[silencedetect @ 0x1] silence_end: %.1f\n", at+0.3, at+1.1)
		}
	}
	segs := []inventory.Segment{{StartSec: 0, EndSec: words[pauses].EndSec, Text: "la", Words: words}}
	if _, err := inventory.SaveTranscript(ctx, src.ID, "test", "en", segs); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_SILENCES", silences.String())
	const want = "2 pauses stay: at most 150 are cut in one clip, the longest"
	args := []string{"clip", "create", "ep1", "--to", filepath.Join(t.TempDir(), "out"), "--cut-pauses", "on"}
	_, plan := trady(t, append(args, "--dry-run")...)
	if d := dataOf(plan); d["pauses_cut"] != 150.0 || d["pauses_note"] != want {
		t.Errorf("dry run: cut %v, note %v", d["pauses_cut"], d["pauses_note"])
	}
	code, env := trady(t, args...)
	r := resultOf(env)
	if note, _ := r["pauses_note"].(string); code != 0 || r["pauses_cut"] != 150.0 || !strings.HasPrefix(note, want+"; see `trady clip list ep1`") {
		t.Fatalf("exit %d: cut %v, note %v", code, r["pauses_cut"], r["pauses_note"])
	}
	clips, _ := inventory.ListClips(ctx, src.ID)
	if len(clips) != 1 || !strings.Contains(clips[0].Note, want) {
		t.Errorf("clips %+v", clips)
	}
}

func TestPausesNote(t *testing.T) {
	const kept = "1 of 3 clips keep their pauses: their moments have no speech with word times, or ffmpeg could not read the sound"
	for _, c := range []struct {
		s    pausesShown
		want string
	}{
		{pausesShown{}, ""},
		{pausesShown{left: 1}, "1 pause stays: at most 150 are cut in one clip, the longest"},
		{pausesShown{kept: 1}, kept},
		{pausesShown{kept: 1, left: 4}, kept + "; 4 pauses stay: at most 150 are cut in one clip, the longest"},
	} {
		if got := c.s.note(3); got != c.want {
			t.Errorf("%+v: %q, want %q", c.s, got, c.want)
		}
	}
}
