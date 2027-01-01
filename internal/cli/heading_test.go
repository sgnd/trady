package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sgnd/trady/internal/inventory"
	"github.com/sgnd/trady/internal/media"
	"github.com/sgnd/trady/internal/out"
)

// argsOf are the arguments the stand-in ffmpeg got, one a line.
func argsOf(t *testing.T, rec string) []string {
	t.Helper()
	b, err := os.ReadFile(rec)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

// sidecarOf reads the .json beside the clip of moment m in to.
func sidecarOf(t *testing.T, to string, m inventory.Moment) clipSidecar {
	t.Helper()
	var sc clipSidecar
	b, err := os.ReadFile(filepath.Join(to, shortID(m.ID)+".json"))
	if err == nil {
		err = json.Unmarshal(b, &sc)
	}
	if err != nil {
		t.Fatal(err)
	}
	return sc
}

// Without --heading and --teaser a run passes ffmpeg the argument list it
// passed before they existed, written out by hand: the moment as one span,
// the word captions as the only filter.
func TestClipCreateDefaultArguments(t *testing.T) {
	src, _, to := withSpeech(t)
	rec := recordArgs(t)
	if code, env := trady(t, "clip", "create", "ep1", "--to", to); code != 0 {
		t.Fatalf("exit %d: %v", code, env)
	}
	args := argsOf(t, rec)
	want := []string{"-y", "-v", "error", "-ss", "5.000", "-protocol_whitelist", "file", "-i", src.Path, "-t", "35.000", "-vf", "ass=captions.ass",
		"-c:v", "libx264", "-preset", "veryfast", "-crf", "23", "-c:a", "aac", "-movflags", "+faststart"}
	if !slices.Equal(args[:len(args)-1], want) {
		t.Errorf("ffmpeg arguments:\n%s\nwant:\n%s", strings.Join(args, "\n"), strings.Join(want, "\n"))
	}
	if _, err := os.Stat(rec + ".heading.ass"); err == nil {
		t.Error("a heading was drawn without --heading")
	}
}

// Wrong values of the heading and teaser flags stop before a run starts,
// with USAGE.
func TestClipCreateHeadingTeaserFlags(t *testing.T) {
	ctx, _ := withVideo(t)
	fakeFFmpegWithLibass(t)
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"--heading", "loud"}, "--heading is on or off"},
		{[]string{"--heading", "title"}, "--heading is on or off"},
		{[]string{"--teaser", "yes"}, "--teaser is on or off"},
		{[]string{"--heading", "off", "--heading-text", "Watch"}, "go with --heading on"},
		{[]string{"--heading", "off", "--heading-for", "5"}, "go with --heading on"},
		{[]string{"--heading-for", "0"}, "--heading-for is 1 to 60 seconds, or all"},
		{[]string{"--heading-for", "0.5"}, "--heading-for is 1 to 60 seconds, or all"},
		{[]string{"--heading-for", "61"}, "--heading-for is 1 to 60 seconds, or all"},
		{[]string{"--heading-for", "NaN"}, "--heading-for is 1 to 60 seconds, or all"},
		{[]string{"--heading-for", "Inf"}, "--heading-for is 1 to 60 seconds, or all"},
		{[]string{"--heading-for", "ALL"}, "--heading-for is 1 to 60 seconds, or all"},
		{[]string{"--heading-text", strings.Repeat("a", 121)}, "--heading-text is at most 120 characters"},
		{[]string{"--heading-text", "two\nlines"}, "--heading-text is plain text"},
	}
	for _, c := range cases {
		code, env := trady(t, append([]string{"clip", "create", "ep1"}, c.args...)...)
		cd, msg, _ := errorOf(env)
		if code != out.ExitUsage || cd != codeUsage || !strings.Contains(msg, c.want) {
			t.Errorf("%q: exit %d, %v; want %q", c.args, code, env, c.want)
		}
	}
	if runs, _ := inventory.ListRuns(ctx); len(runs) != 0 {
		t.Errorf("a wrong flag started a run: %v", runs)
	}
}

// A recording without a picture gets no heading: HEADING_UNSUPPORTED, exit
// 2, before a run starts. Its teaser is sound, so --teaser on is fine.
func TestClipCreateHeadingNeedsAPicture(t *testing.T) {
	ctx, _ := withRecording(t, 600) // audio: a length, no picture
	fakeFFmpegWithLibass(t)
	for _, args := range [][]string{{"--heading", "on"}, {"--heading-text", "Watch"}, {"--heading-for", "all", "--dry-run"}} {
		code, env := trady(t, append([]string{"clip", "create", "ep1"}, args...)...)
		c, _, hint := errorOf(env)
		if code != out.ExitUsage || c != codeHeadingUnsupported || !strings.Contains(hint, "without --heading") {
			t.Errorf("audio %q: exit %d, %v", args, code, env)
		}
	}
	if runs, _ := inventory.ListRuns(ctx); len(runs) != 0 {
		t.Errorf("HEADING_UNSUPPORTED started a run: %v", runs)
	}
	code, env := trady(t, "clip", "create", "ep1", "--to", filepath.Join(t.TempDir(), "a"), "--teaser", "on", "--dry-run")
	if d := dataOf(env); code != 0 || d["graph"] != media.TeaserGraph(media.FrameOriginal, true, false) {
		t.Errorf("audio --teaser on: exit %d, %v", code, env)
	}
}

// The dry run says the heading and the teaser: off by default, with no
// more fields; on, with the text, how long, and the ffmpeg graph that
// joins the teaser and the clip.
func TestClipCreateHeadingTeaserDryRun(t *testing.T) {
	withVideo(t)
	fakeFFmpegWithLibass(t)
	to := filepath.Join(t.TempDir(), "out")
	code, env := trady(t, "clip", "create", "ep1", "--to", to, "--dry-run")
	d := dataOf(env)
	if code != 0 || d["heading"] != "off" || d["teaser"] != "off" {
		t.Fatalf("default: exit %d, %v", code, env)
	}
	for _, k := range []string{"heading_text", "heading_for", "graph"} {
		if _, ok := d[k]; ok {
			t.Errorf("default dry run has %s: %v", k, d)
		}
	}
	_, text, _ := tradyText(t, "clip", "create", "ep1", "--to", to, "--dry-run")
	if strings.Contains(text, "heading") || strings.Contains(text, "teaser") {
		t.Errorf("default dry run text:\n%s", text)
	}

	code, env = trady(t, "clip", "create", "ep1", "--to", to, "--heading", "on", "--dry-run")
	if d := dataOf(env); code != 0 || d["heading"] != "on" || d["heading_for"] != "3" || d["heading_text"] != nil {
		t.Errorf("--heading on: exit %d, %v", code, env)
	}

	args := []string{"clip", "create", "ep1", "--to", to, "--heading-text", "Watch this", "--heading-for", "all", "--teaser", "on", "--frame", "crop", "--dry-run"}
	code, env = trady(t, args...)
	d = dataOf(env)
	graph := media.TeaserGraph(media.FrameCrop, false, false)
	if code != 0 || d["heading"] != "on" || d["heading_text"] != "Watch this" || d["heading_for"] != "all" || d["teaser"] != "on" || d["graph"] != graph {
		t.Errorf("heading and teaser: exit %d, %v", code, env)
	}
	if graph != "[0:v][0:a][1:v][1:a]concat=n=2:v=1:a=1[c][a];[c]"+media.FrameCrop.Filter()+"[v]" {
		t.Errorf("graph %s", graph)
	}
	_, text, _ = tradyText(t, args...)
	for _, want := range []string{"\nheading: \"Watch this\", the whole moment, at the top\n",
		"\nteaser: 2 to 3 s of the moment's speech before it; ffmpeg -filter_complex " + graph} {
		if !strings.Contains(text, want) {
			t.Errorf("dry run text lacks %q:\n%s", want, text)
		}
	}
}

// --heading on draws the moment's title for the first 3 seconds of the
// moment, after the captions; --heading-text and --heading-for all change
// the text and make it stand the whole moment. The sidecar and the result say so.
func TestClipCreateHeadingRun(t *testing.T) {
	_, m, to := withSpeech(t)
	rec := recordArgs(t)
	code, env := trady(t, "clip", "create", "ep1", "--to", to, "--heading", "on")
	if code != 0 || resultOf(env)["heading"] != "on" || resultOf(env)["teaser"] != "off" {
		t.Fatalf("exit %d: %v", code, env)
	}
	if vf := vfOf(t, rec); vf != "ass=captions.ass,ass=heading.ass" {
		t.Errorf("-vf %q", vf)
	}
	h, _ := os.ReadFile(rec + ".heading.ass")
	if !strings.Contains(string(h), "Dialogue: 0,0:00:00.00,0:00:03.00,Heading,,0,0,0,,{\\fad(200,200)}The plan & why\n") ||
		!strings.Contains(string(h), "PlayResX: 1920\nPlayResY: 1080\n") {
		t.Errorf("heading file:\n%s", h)
	}
	if sc := sidecarOf(t, to, m); sc.Heading == nil || *sc.Heading != (sidecarHeading{Text: "The plan & why", StartSec: 0, EndSec: 3, Burned: true}) || sc.Teaser != nil {
		t.Errorf("sidecar heading %+v, teaser %+v", sc.Heading, sc.Teaser)
	}

	rec = recordArgs(t)
	if code, env := trady(t, "clip", "create", "ep1", "--to", to, "--heading-text", "Watch this", "--heading-for", "all", "--frame", "crop", "--overwrite"); code != 0 {
		t.Fatalf("exit %d: %v", code, env)
	}
	h, _ = os.ReadFile(rec + ".heading.ass")
	if !strings.Contains(string(h), "Dialogue: 0,0:00:00.00,0:00:35.00,Heading,,0,0,0,,{\\fad(200,200)}Watch this\n") ||
		!strings.Contains(string(h), ",8,67,67,230,1\n") {
		t.Errorf("heading file:\n%s", h)
	}
	if sc := sidecarOf(t, to, m); sc.Heading == nil || *sc.Heading != (sidecarHeading{Text: "Watch this", StartSec: 0, EndSec: 35, Burned: true}) {
		t.Errorf("sidecar heading %+v", sc.Heading)
	}
}

// --teaser on plays the moment's strongest 2 to 3 seconds of speech before
// the clip, in the same ffmpeg run: "Hello there" (9.8 to 12 s) before the
// moment 5 to 40 s. The captions run on the clip's clock, the heading
// starts with the moment, 2.2 s in, and stands 3 s from there (the teaser
// shows none), and the sidecar names the teaser's span.
func TestClipCreateTeaserRun(t *testing.T) {
	src, m, to := withSpeech(t)
	rec := recordArgs(t)
	code, env := trady(t, "clip", "create", "ep1", "--to", to, "--teaser", "on", "--heading", "on")
	if code != 0 || resultOf(env)["teaser"] != "on" {
		t.Fatalf("exit %d: %v", code, env)
	}
	if note, has := resultOf(env)["teaser_note"]; has {
		t.Errorf("every clip has a teaser, yet a teaser note: %v", note)
	}
	args := argsOf(t, rec)
	want := []string{"-y", "-v", "error", "-ss", "9.800", "-t", "2.200", "-protocol_whitelist", "file", "-i", src.Path,
		"-ss", "5.000", "-t", "35.000", "-protocol_whitelist", "file", "-i", src.Path,
		"-filter_complex", "[0:v][0:a][1:v][1:a]concat=n=2:v=1:a=1[c][a];[c]ass=captions.ass,ass=heading.ass[v]", "-map", "[v]", "-map", "[a]",
		"-c:v", "libx264", "-preset", "veryfast", "-crf", "23", "-c:a", "aac", "-movflags", "+faststart"}
	if !slices.Equal(args[:len(args)-1], want) {
		t.Errorf("ffmpeg arguments:\n%s\nwant:\n%s", strings.Join(args, "\n"), strings.Join(want, "\n"))
	}
	ass, _ := os.ReadFile(rec + ".ass")
	for _, line := range []string{"Dialogue: 0,0:00:00.20,0:00:02.20,", "Dialogue: 0,0:00:07.20,"} {
		if !strings.Contains(string(ass), line) {
			t.Errorf("captions lack %q:\n%s", line, ass)
		}
	}
	if h, _ := os.ReadFile(rec + ".heading.ass"); !strings.Contains(string(h), "Dialogue: 0,0:00:02.20,0:00:05.20,Heading,") {
		t.Errorf("heading file:\n%s", h)
	}
	sc := sidecarOf(t, to, m)
	if sc.Heading == nil || *sc.Heading != (sidecarHeading{Text: "The plan & why", StartSec: 2.2, EndSec: 5.2, Burned: true}) {
		t.Errorf("sidecar heading %+v", sc.Heading)
	}
	if sc.Teaser == nil || *sc.Teaser != (sidecarTeaser{StartSec: 9.8, EndSec: 12}) || sc.StartSec != 5 || sc.EndSec != 40 {
		t.Errorf("sidecar teaser %+v, moment %v to %v", sc.Teaser, sc.StartSec, sc.EndSec)
	}
}

// A moment without speech that has word times gets no teaser: the clip is
// cut as before, with a note that says why, and its sidecar names none.
func TestClipCreateTeaserWithoutSpeech(t *testing.T) {
	ctx, src := withVideo(t) // a pick from 10 to 40 s, no transcript
	fakeFFmpegWithLibass(t)
	rec := recordArgs(t)
	to := filepath.Join(t.TempDir(), "out")
	code, env := trady(t, "clip", "create", "ep1", "--to", to, "--teaser", "on")
	if note, _ := resultOf(env)["teaser_note"].(string); code != 0 || !strings.Contains(note, "1 of 1 clips have no teaser") {
		t.Fatalf("exit %d: %v", code, env)
	}
	if args := argsOf(t, rec); slices.Contains(args, "-filter_complex") || strings.Count("\n"+strings.Join(args, "\n")+"\n", "\n-ss\n") != 1 {
		t.Errorf("ffmpeg arguments:\n%s", strings.Join(args, "\n"))
	}
	clips, _ := inventory.ListClips(ctx, src.ID)
	if len(clips) != 1 || clips[0].Status != "rendered" || !strings.Contains(clips[0].Note, "no teaser: the moment has no 2 to 3 seconds of speech with word times") {
		t.Errorf("clips %+v", clips)
	}
	var sc map[string]any
	b, _ := os.ReadFile(clips[0].Sidecar)
	if err := json.Unmarshal(b, &sc); err != nil || sc["teaser"] != nil || sc["heading"] != nil {
		t.Errorf("sidecar %s, %v", b, err)
	}
}

// Without libass the clip is cut without its heading, with a note on the
// clip, and the sidecar says the heading is not burned in.
func TestClipCreateHeadingWithoutLibass(t *testing.T) {
	_, m, to := withSpeech(t)
	t.Setenv("FAKE_NO_ASS", "1")
	code, env := trady(t, "clip", "create", "ep1", "--to", to, "--heading", "on")
	if note, _ := resultOf(env)["heading_note"].(string); code != 0 || !strings.Contains(note, "1 of 1 clips have no heading burned in: this ffmpeg has no libass") {
		t.Fatalf("exit %d: %v", code, env)
	}
	clips, _ := inventory.ListClips(t.Context(), m.SourceID)
	if len(clips) != 1 || !strings.Contains(clips[0].Note, "heading not burned in (this ffmpeg has no libass)") {
		t.Errorf("clips %+v", clips)
	}
	if sc := sidecarOf(t, to, m); sc.Heading == nil || sc.Heading.Burned {
		t.Errorf("sidecar heading %+v", sc.Heading)
	}
}

// A moment without a title of its own (a pick without --title, an even
// window) gets no heading from --heading on: the clip is cut without one,
// with a note, and the result counts it. --heading-text still draws one.
func TestClipCreateHeadingSkipsPlaceholderTitles(t *testing.T) {
	ctx, src := withVideo(t) // a pick titled "pick", 10 to 40 s
	fakeFFmpegWithLibass(t)
	if _, err := inventory.AddMoment(ctx, inventory.Moment{SourceID: src.ID, Title: media.PickTitle, Category: "picked", Score: 100, StartSec: 50, EndSec: 70, Picked: true}); err != nil {
		t.Fatal(err)
	}
	to := filepath.Join(t.TempDir(), "out")
	code, env := trady(t, "clip", "create", "ep1", "--to", to, "--heading", "on")
	r := resultOf(env)
	if note, _ := r["heading_note"].(string); code != 0 || !strings.Contains(note, "1 of 2 clips have no heading") {
		t.Fatalf("exit %d: %v", code, env)
	}
	clips, _ := inventory.ListClips(ctx, src.ID)
	for _, cl := range clips {
		raw, _ := os.ReadFile(cl.Sidecar)
		var sc clipSidecar
		if err := json.Unmarshal(raw, &sc); err != nil {
			t.Fatal(err)
		}
		placeholder := sc.Title == media.PickTitle
		if placeholder != strings.Contains(cl.Note, "no heading: the moment has no title of its own") || placeholder != (sc.Heading == nil) {
			t.Errorf("clip %q: note %q, heading %+v", sc.Title, cl.Note, sc.Heading)
		}
	}
	rec := recordArgs(t)
	if code, env := trady(t, "clip", "create", "ep1", "--to", to, "--heading-text", "Watch this", "--overwrite"); code != 0 || resultOf(env)["heading_note"] != nil {
		t.Fatalf("--heading-text: exit %d: %v", code, env)
	}
	if h, _ := os.ReadFile(rec + ".heading.ass"); !strings.Contains(string(h), "}Watch this\n") {
		t.Errorf("heading file:\n%s", h)
	}
}

// The result's text names how many clips got no teaser, so "teaser: on"
// never stands alone over clips that have none.
func TestClipCreateTextCountsMissingTeasers(t *testing.T) {
	d := clipCreateData{Source: "ep1", MomentCount: 2, Rendered: 2, Teaser: modeOn,
		TeaserNote: "2 of 2 clips have no teaser: their moments have no 2 to 3 seconds of speech with word times"}
	if text := d.Text(); !strings.Contains(text, "\nteaser: on; 2 of 2 clips have no teaser:") {
		t.Errorf("text:\n%s", text)
	}
}
