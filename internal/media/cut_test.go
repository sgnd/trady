package media

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// fakeFFmpeg puts an ffmpeg on PATH that writes down its arguments and the
// captions file it was given, so Cut can be checked without a real ffmpeg.
// The cached answer of CanBurnCaptions belongs to the ffmpeg that gave it, so
// it is forgotten before and after.
func fakeFFmpeg(t *testing.T) (record string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell script stand-in")
	}
	freshFilters(t)
	bin := t.TempDir()
	record = filepath.Join(t.TempDir(), "record")
	script := "#!/bin/sh\n" +
		"export -p >> '" + record + ".env'\n" +
		"if [ \"$1\" = -hide_banner ] && [ \"$2\" = -filters ]; then [ -n \"$FAKE_NO_ASS\" ] || printf ' ... ass               V->V       Render ASS subtitles\\n ... subtitles         V->V       Render text subtitles\\n'; exit 0; fi\n" +
		"case \"$*\" in *framecrc*) exit 0;; esac\n" + // Cut's look at where the sound begins
		"for a in \"$@\"; do printf '%s\\n' \"$a\" >> '" + record + ".args'; done\n" +
		"[ -n \"$FAKE_FAIL\" ] && { echo 'cut failed' >&2; exit 1; }\n" +
		"[ -n \"$FAKE_PLANT\" ] && ln -s \"$FAKE_PLANT_TO\" \"$FAKE_PLANT\"\n" +
		"for f in captions.ass captions.srt heading.ass; do [ -f \"$f\" ] && cp \"$f\" '" + record + ".'\"$f\"; done\n" +
		"eval last=\\${$#}; [ \"$last\" = - ] || : > \"$last\"\n"
	if err := os.WriteFile(filepath.Join(bin, "ffmpeg"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	probe := "#!/bin/sh\nexport -p >> '" + record + ".env'\nfor a in \"$@\"; do printf '%s\\n' \"$a\" >> '" + record + ".probe-args'; done\n"
	if err := os.WriteFile(filepath.Join(bin, "ffprobe"), []byte(probe), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return record
}

func TestCutPrefersWordCaptions(t *testing.T) {
	rec := fakeFFmpeg(t)
	out := filepath.Join(t.TempDir(), "clip.mp4")
	_, err := Cut(context.Background(), CutJob{Src: "in.mp4", Parts: []Span{{1, 4}}, Out: out, Frame: FrameOriginal, Captions: Captions{SRT: "1\n00:00:00,000 --> 00:00:01,000\nline\n\n", ASS: "[Script Info]\nPlayResX: 1080\n", Burn: true}})
	if err != nil {
		t.Fatal(err)
	}
	args, _ := os.ReadFile(rec + ".args")
	if !strings.Contains(string(args), "ass=captions.ass") || strings.Contains(string(args), "subtitles=") {
		t.Errorf("ffmpeg arguments:\n%s", args)
	}
	if b, err := os.ReadFile(rec + ".captions.ass"); err != nil || !strings.Contains(string(b), "PlayResX: 1080") {
		t.Errorf("the ASS file was not given to ffmpeg: %v %q", err, b)
	}
}

func TestCutFallsBackToLineCaptions(t *testing.T) {
	rec := fakeFFmpeg(t)
	out := filepath.Join(t.TempDir(), "clip.mp4")
	if _, err := Cut(context.Background(), CutJob{Src: "in.mp4", Parts: []Span{{1, 4}}, Out: out, Frame: FrameOriginal, Captions: Captions{SRT: "1\n00:00:00,000 --> 00:00:01,000\nline\n\n", Burn: true}}); err != nil {
		t.Fatal(err)
	}
	args, _ := os.ReadFile(rec + ".args")
	if !strings.Contains(string(args), "subtitles=captions.srt") || strings.Contains(string(args), "ass=") {
		t.Errorf("ffmpeg arguments:\n%s", args)
	}
}

func TestCutWithoutCaptionsHasNoFilter(t *testing.T) {
	rec := fakeFFmpeg(t)
	out := filepath.Join(t.TempDir(), "clip.mp4")
	if _, err := Cut(context.Background(), CutJob{Src: "in.mp4", Parts: []Span{{1, 4}}, Out: out, Frame: FrameOriginal}); err != nil {
		t.Fatal(err)
	}
	args, _ := os.ReadFile(rec + ".args")
	if strings.Contains(string(args), "-vf") {
		t.Errorf("a clip without captions got a video filter:\n%s", args)
	}
}

// An ffmpeg without the ass filter (no libass) still cuts the clip, without
// burned captions, and writes the captions as an .srt beside it.
func TestCutWithoutAssFilterWritesSRT(t *testing.T) {
	rec := fakeFFmpeg(t)
	t.Setenv("FAKE_NO_ASS", "1")
	out := filepath.Join(t.TempDir(), "clip.mp4")
	srt := "1\n00:00:00,000 --> 00:00:01,000\nline\n\n"
	res, err := Cut(context.Background(), CutJob{Src: "in.mp4", Parts: []Span{{1, 4}}, Out: out, Frame: FrameOriginal, Captions: Captions{SRT: srt, ASS: "[Script Info]\n", Burn: true}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Burned || res.SRT != strings.TrimSuffix(out, ".mp4")+".srt" {
		t.Error("reported burned captions without the ass filter")
	}
	args, _ := os.ReadFile(rec + ".args")
	if strings.Contains(string(args), "-vf") {
		t.Errorf("a caption filter was passed:\n%s", args)
	}
	if b, err := os.ReadFile(strings.TrimSuffix(out, ".mp4") + ".srt"); err != nil || string(b) != srt {
		t.Errorf("no .srt beside the clip: %v %q", err, b)
	}
}

func TestCanBurnCaptions(t *testing.T) {
	fakeFFmpeg(t)
	if !CanBurnCaptions(context.Background()) {
		t.Error("ffmpeg with the ass filter: want true")
	}
	t.Setenv("FAKE_NO_ASS", "1")
	resetFilters()
	if CanBurnCaptions(context.Background()) {
		t.Error("ffmpeg without the ass filter: want false")
	}
}

// A probe that was cancelled says nothing about ffmpeg, so its "no" is not
// kept: the next call with a live context asks again.
func TestCanBurnCaptionsDoesNotKeepACancelledProbe(t *testing.T) {
	fakeFFmpeg(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if CanBurnCaptions(ctx) {
		t.Error("a cancelled probe answered true")
	}
	if !CanBurnCaptions(context.Background()) {
		t.Error("ffmpeg with the ass filter: want true after a cancelled probe")
	}
}

// The .srt beside a clip is written only once the cut worked: a cut that
// fails leaves no .srt of a clip that is not there.
func TestFailedCutLeavesNoSRT(t *testing.T) {
	fakeFFmpeg(t)
	t.Setenv("FAKE_NO_ASS", "1")
	t.Setenv("FAKE_FAIL", "1")
	out := filepath.Join(t.TempDir(), "clip.mp4")
	if _, err := Cut(context.Background(), CutJob{Src: "in.mp4", Parts: []Span{{1, 4}}, Out: out, Frame: FrameOriginal, Captions: Captions{SRT: "1\n00:00:00,000 --> 00:00:01,000\nline\n\n", ASS: "[Script Info]\n", Burn: true}}); err == nil {
		t.Fatal("the cut should fail")
	}
	if _, err := os.Stat(strings.TrimSuffix(out, ".mp4") + ".srt"); !os.IsNotExist(err) {
		t.Errorf("a failed cut left an .srt: %v", err)
	}
}

// Without Burn the captions are saved beside the clip, never burned in,
// whatever this ffmpeg can do.
func TestCutCaptionsAsFile(t *testing.T) {
	rec := fakeFFmpeg(t)
	out := filepath.Join(t.TempDir(), "clip.mp4")
	srt := "1\n00:00:00,000 --> 00:00:01,000\nline\n\n"
	res, err := Cut(context.Background(), CutJob{Src: "in.mp4", Parts: []Span{{1, 4}}, Out: out, Frame: FrameOriginal, Captions: Captions{SRT: srt, ASS: "[Script Info]\n"}})
	if err != nil {
		t.Fatal(err)
	}
	args, _ := os.ReadFile(rec + ".args")
	if res.Burned || strings.Contains(string(args), "-vf") {
		t.Errorf("captions burned without Burn:\n%s", args)
	}
	if b, err := os.ReadFile(res.SRT); err != nil || string(b) != srt {
		t.Errorf("no .srt beside the clip: %v %q", err, b)
	}
}

// linkTo puts a symbolic link at at, to a file of another place that holds
// "victim", and returns that file.
func linkTo(t *testing.T, at string) string {
	t.Helper()
	victim := filepath.Join(t.TempDir(), "victim")
	if err := os.WriteFile(victim, []byte("victim"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(victim, at); err != nil {
		t.Fatal(err)
	}
	return victim
}

// leftUntouched fails t unless the file victim still holds "victim" and a
// link to it is still at at.
func leftUntouched(t *testing.T, victim, at string) {
	t.Helper()
	if b, err := os.ReadFile(victim); err != nil || string(b) != "victim" {
		t.Errorf("the file the link points to was written: %q, %v", b, err)
	}
	if fi, err := os.Lstat(at); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link at %s is gone: %v", at, err)
	}
}

// noTemporaryFiles fails t when Cut left a file or folder of its own in dir.
func noTemporaryFiles(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".trady-") {
			t.Errorf("left behind: %s", e.Name())
		}
	}
}

// A link at the clip's name is never written through: the cut stops, and
// the link and the file it points to stay as they were.
func TestCutDoesNotWriteThroughALinkAtTheClip(t *testing.T) {
	fakeFFmpeg(t)
	for _, replace := range []bool{false, true} {
		dir := t.TempDir()
		out := filepath.Join(dir, "clip.mp4")
		victim := linkTo(t, out)
		if _, err := Cut(context.Background(), CutJob{Src: "in.mp4", Parts: []Span{{1, 4}}, Out: out, Frame: FrameOriginal, Replace: replace}); err == nil {
			t.Errorf("replace %v: the cut went on over a link", replace)
		}
		leftUntouched(t, victim, out)
		noTemporaryFiles(t, dir)
	}
}

// A link at the .srt's name is never written through, also one that comes
// while ffmpeg cuts: the .srt is not saved, and the link and the file it
// points to stay as they were.
func TestCutDoesNotWriteThroughALinkAtTheSRT(t *testing.T) {
	srt := "1\n00:00:00,000 --> 00:00:01,000\nline\n\n"
	for _, during := range []bool{false, true} {
		fakeFFmpeg(t)
		dir := t.TempDir()
		out := filepath.Join(dir, "clip.mp4")
		at := SRTPath(out)
		victim := filepath.Join(t.TempDir(), "victim")
		if during {
			if err := os.WriteFile(victim, []byte("victim"), 0o600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("FAKE_PLANT", at)
			t.Setenv("FAKE_PLANT_TO", victim)
		} else {
			victim = linkTo(t, at)
		}
		res, err := Cut(context.Background(), CutJob{Src: "in.mp4", Parts: []Span{{1, 4}}, Out: out, Frame: FrameOriginal, Captions: Captions{SRT: srt}})
		if err == nil {
			t.Errorf("link made during the cut %v: the .srt went on over a link", during)
		}
		// the clip was in place before its .srt failed, so the result names it
		if _, serr := os.Stat(out); serr != nil || res.Clip != out || res.SRT != "" {
			t.Errorf("link made during the cut %v: result %+v, clip on disk: %v", during, res, serr)
		}
		leftUntouched(t, victim, at)
		noTemporaryFiles(t, dir)
	}
}

// A file at the clip's name is replaced only when the caller says trady
// may replace it; without that the cut stops and the file keeps its bytes.
func TestCutReplacesAFileOnlyWhenAllowed(t *testing.T) {
	fakeFFmpeg(t)
	for _, replace := range []bool{false, true} {
		dir := t.TempDir()
		out := filepath.Join(dir, "clip.mp4")
		if err := os.WriteFile(out, []byte("old clip"), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := Cut(context.Background(), CutJob{Src: "in.mp4", Parts: []Span{{1, 4}}, Out: out, Frame: FrameOriginal, Replace: replace})
		b, _ := os.ReadFile(out)
		switch {
		case replace && (err != nil || string(b) == "old clip"):
			t.Errorf("replace: %v, the file holds %q", err, b)
		case !replace && (err == nil || string(b) != "old clip"):
			t.Errorf("no replace: %v, the file holds %q", err, b)
		}
		noTemporaryFiles(t, dir)
	}
}

// A file that comes to the name after place looked, and before it moves
// the clip there, stays as it is when replace is off: the move fails.
func TestPlaceKeepsAFileThatCameAfterTheLook(t *testing.T) {
	dir := t.TempDir()
	tmp, path := filepath.Join(dir, "tmp.mp4"), filepath.Join(dir, "clip.mp4")
	if err := os.WriteFile(tmp, []byte("new clip"), 0o600); err != nil {
		t.Fatal(err)
	}
	afterLook = func(p string) {
		if err := os.WriteFile(p, []byte("a person's file"), 0o600); err != nil {
			t.Error(err)
		}
	}
	t.Cleanup(func() { afterLook = func(string) {} })
	if err := place(tmp, path, false); err == nil || !strings.Contains(err.Error(), "is there already") {
		t.Errorf("place over a file that came after the look: %v", err)
	}
	if b, _ := os.ReadFile(path); string(b) != "a person's file" {
		t.Errorf("the file that came after the look holds %q", b)
	}
}

// WriteFile replaces a file only with replace, also one that comes to the
// name after it looked: there the hard link refuses the name.
func TestWriteFileKeepsAFileThatCameAfterTheLook(t *testing.T) {
	path := filepath.Join(t.TempDir(), "clip.json")
	afterLook = func(p string) {
		if err := os.WriteFile(p, []byte("a person's file"), 0o600); err != nil {
			t.Error(err)
		}
	}
	t.Cleanup(func() { afterLook = func(string) {} })
	if err := WriteFile(path, []byte("{}"), false); err == nil || !strings.Contains(err.Error(), "is there already") {
		t.Errorf("WriteFile over a file that came after the look: %v", err)
	}
	if b, _ := os.ReadFile(path); string(b) != "a person's file" {
		t.Errorf("the file that came after the look holds %q", b)
	}
	noTemporaryFiles(t, filepath.Dir(path))

	afterLook = func(string) {}
	if err := WriteFile(path, []byte("{}"), false); err == nil {
		t.Error("WriteFile over a file there, without replace: no error")
	}
	if err := WriteFile(path, []byte("{}"), true); err != nil {
		t.Errorf("WriteFile with replace: %v", err)
	}
	if b, _ := os.ReadFile(path); string(b) != "{}" {
		t.Errorf("with replace the file holds %q", b)
	}
	noTemporaryFiles(t, filepath.Dir(path))
}

// ffmpeg and ffprobe get trady's environment without the passphrase.
func TestOutsideProgramsGetNoPassphrase(t *testing.T) {
	rec := fakeFFmpeg(t)
	t.Setenv("TRADY_VAULT_PASS", "pass-marker")
	t.Setenv("TRADY_TEST_KEEP", "kept")
	media := filepath.Join(t.TempDir(), "in.mp4")
	if err := os.WriteFile(media, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Probe(context.Background(), media); err != nil {
		t.Fatal(err)
	}
	if _, err := Cut(context.Background(), CutJob{Src: media, Parts: []Span{{1, 4}}, Out: filepath.Join(t.TempDir(), "clip.mp4"), Frame: FrameOriginal, Captions: Captions{SRT: "1\n00:00:00,000 --> 00:00:01,000\nline\n\n", Burn: true}}); err != nil {
		t.Fatal(err)
	}
	env, err := os.ReadFile(rec + ".env")
	if err != nil {
		t.Fatal(err)
	}
	// ffprobe once, ffmpeg for its filters, ffmpeg for the cut
	if n := strings.Count(string(env), "TRADY_TEST_KEEP"); n != 3 {
		t.Errorf("the programs ran with trady's environment %d times, want 3", n)
	}
	if strings.Contains(string(env), "pass-marker") {
		t.Error("the passphrase reached ffmpeg or ffprobe")
	}
}

// argLines are the lines of a recorded argument file.
func argLines(t *testing.T, path string) []string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

// readsLocalFilesOnly fails t unless "-protocol_whitelist file" comes
// right before the input in args, or before the last argument when the
// input is last (ffprobe).
func readsLocalFilesOnly(t *testing.T, args []string, input string) {
	t.Helper()
	i := slices.Index(args, input)
	switch {
	case i < 0:
		t.Errorf("no input %s in %q", input, args)
	case i >= 3 && args[i-1] == "-i" && args[i-3] == "-protocol_whitelist" && args[i-2] == "file":
	case i >= 2 && args[i-1] != "-i" && slices.Contains(args[:i], "-protocol_whitelist") && args[slices.Index(args, "-protocol_whitelist")+1] == "file":
	default:
		t.Errorf("the input %s is read without -protocol_whitelist file: %q", input, args)
	}
}

// ffmpeg and ffprobe read the recording through the file protocol only.
func TestRecordingIsReadAsALocalFileOnly(t *testing.T) {
	rec := fakeFFmpeg(t)
	media := filepath.Join(t.TempDir(), "in.mp4")
	if err := os.WriteFile(media, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Probe(context.Background(), media); err != nil {
		t.Fatal(err)
	}
	readsLocalFilesOnly(t, argLines(t, rec+".probe-args"), media)
	if _, err := Cut(context.Background(), CutJob{Src: media, Parts: []Span{{1, 4}}, Out: filepath.Join(t.TempDir(), "clip.mp4"), Frame: FrameOriginal}); err != nil {
		t.Fatal(err)
	}
	readsLocalFilesOnly(t, argLines(t, rec+".args"), media)

	// the audio for whisper.cpp too
	if err := os.Remove(rec + ".args"); err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	whisper := "#!/bin/sh\nwhile [ $# -gt 0 ]; do [ \"$1\" = -of ] && out=\"$2\"; shift; done\necho '{\"transcription\":[]}' > \"$out.json\"\n"
	if err := os.WriteFile(filepath.Join(bin, "whisper-cli"), []byte(whisper), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	model := filepath.Join(t.TempDir(), "ggml-base.bin")
	if err := os.WriteFile(model, []byte("m"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TRADY_WHISPER_MODEL", model)
	if _, err := Transcribe(context.Background(), media, "", ""); err != nil {
		t.Fatal(err)
	}
	readsLocalFilesOnly(t, argLines(t, rec+".args"), media)
}

// Silences reads only the span asked for, from the recording's own file,
// with silencedetect.
func TestSilencesReadsTheSpan(t *testing.T) {
	rec := fakeFFmpeg(t)
	spans, err := Silences(context.Background(), "talk.mp4", 9, 10.5)
	if err != nil || len(spans) != 0 {
		t.Fatalf("spans %v, err %v", spans, err)
	}
	b, err := os.ReadFile(rec + ".args")
	if err != nil {
		t.Fatal(err)
	}
	args := strings.Split(strings.TrimSpace(string(b)), "\n")
	for _, want := range [][]string{{"-ss", "9.000"}, {"-protocol_whitelist", "file", "-i", "talk.mp4"}, {"-t", "1.500"}, {"-af", "silencedetect=n=-35dB:d=0.1"}} {
		i := slices.Index(args, want[0])
		if i < 0 || i+len(want) > len(args) || !slices.Equal(args[i:i+len(want)], want) {
			t.Errorf("args %q lack %q", args, want)
		}
	}
}

// A recording with a picture but no sound joins a teaser and the moment
// as picture only: concat asks for no sound stream, none is mapped, and
// loudness has nothing to level. ffmpeg stops (exit 234) when concat asks
// for a sound stream that is not there.
func TestJoinPartsWithoutSound(t *testing.T) {
	cases := []struct {
		chain    string
		loudness bool
		want     []string
	}{
		{"", false, []string{"-filter_complex", "[0:v][1:v]concat=n=2:v=1:a=0[v]", "-map", "[v]"}},
		{"crop=ih*9/16:ih", true, []string{"-filter_complex", "[0:v][1:v]concat=n=2:v=1:a=0[c];[c]crop=ih*9/16:ih[v]", "-map", "[v]"}},
	}
	for _, c := range cases {
		if got := joinParts(make([]Span, 2), nil, 0, false, true, c.chain, c.loudness); !slices.Equal(got, c.want) {
			t.Errorf("chain %q, loudness %v: got %q, want %q", c.chain, c.loudness, got, c.want)
		}
	}
	// with sound the join is as before
	want := []string{"-filter_complex", "[0:v][0:a][1:v][1:a]concat=n=2:v=1:a=1[v][a]", "-map", "[v]", "-map", "[a]"}
	if got := joinParts(make([]Span, 2), nil, 0, false, false, "", false); !slices.Equal(got, want) {
		t.Errorf("with sound: got %q, want %q", got, want)
	}
}
