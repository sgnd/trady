package cli

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/sgnd/trady/internal/inventory"
	"github.com/sgnd/trady/internal/media"
	"github.com/sgnd/trady/internal/out"
)

// A missing program or model is a thing that is not there: exit 3 with its
// own code, and the hint names the command that shows how to get it.
func TestTranscriptCreateNamesWhatIsMissing(t *testing.T) {
	withRecording(t, 600)
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	t.Setenv("TRADY_WHISPER_MODEL", filepath.Join(t.TempDir(), "no-model.bin"))
	check := func(want, mentions, hint string) {
		t.Helper()
		code, env := trady(t, "transcript", "create", "ep1")
		c, msg, h := errorOf(env)
		if code != out.ExitNotFound || c != want || !strings.Contains(msg, mentions) || !strings.Contains(h, hint) {
			t.Errorf("exit %d, %s %q %q; want exit 3 %s naming %s, hint %q", code, c, msg, h, want, mentions, hint)
		}
	}
	check(codeEngineMissing, "ffmpeg", "trady engine install ffmpeg")
	if runtime.GOOS == "windows" {
		t.Skip("shell script stand-ins")
	}
	for _, name := range []string{"ffmpeg", "ffprobe"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	check(codeEngineMissing, "whisper-cli", "trady engine install whisper-cli")
	if err := os.WriteFile(filepath.Join(bin, "whisper-cli"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	check(codeModelMissing, "whisper model", "trady model install base")
}

func TestTranscriptReadAndRemove(t *testing.T) {
	ctx, src := withRecording(t, 600)
	code, env := trady(t, "transcript", "read", "ep1")
	if c, _, hint := errorOf(env); code != out.ExitNotFound || c != codeTranscriptNotFound || !strings.Contains(hint, "trady transcript create ep1") {
		t.Errorf("read with none: exit %d %v", code, env)
	}
	if _, err := inventory.SaveTranscript(ctx, src.ID, "m", "", []inventory.Segment{{StartSec: 1, EndSec: 2, Text: "hello"}}); err != nil {
		t.Fatal(err)
	}
	code, env = trady(t, "transcript", "read", "ep1")
	if segs, _ := dataOf(env)["segments"].([]any); code != 0 || len(segs) != 1 {
		t.Errorf("read: exit %d %v", code, env)
	}
	if code, _ := trady(t, "transcript", "remove", "ep1"); code != 0 {
		t.Fatal("remove")
	}
	if code, _ := trady(t, "transcript", "remove", "ep1"); code != out.ExitNotFound {
		t.Errorf("second remove: exit %d", code)
	}
}

// --language takes auto or a code whisper.cpp knows; anything else is a
// usage error and starts no run.
func TestTranscriptCreateRefusesAnUnknownLanguage(t *testing.T) {
	ctx, _ := withRecording(t, 600)
	fakeFFmpegWithLibass(t)
	fakeWhisper(t)
	for _, lang := range []string{"xx", "ID", "indonesian", "id;rm", "-l"} {
		code, env := trady(t, "transcript", "create", "ep1", "--language", lang)
		if c, msg, _ := errorOf(env); code != out.ExitUsage || c != codeUsage || !strings.Contains(msg, "--language") {
			t.Errorf("--language %q: exit %d %s %q; want a usage error that names --language", lang, code, c, msg)
		}
	}
	if runs, _ := inventory.ListRuns(ctx); len(runs) != 0 {
		t.Errorf("a refused --language started %d runs", len(runs))
	}
}

// whisperArgsOf runs `transcript create ep1` with args and returns the
// arguments whisper-cli got and the result of the run.
func whisperArgsOf(t *testing.T, args ...string) ([]string, map[string]any) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "args")
	t.Setenv("FAKE_WHISPER_ARGS", file)
	code, env := trady(t, append([]string{"transcript", "create", "ep1"}, args...)...)
	if code != 0 {
		t.Fatalf("%v: exit %d %v", args, code, env)
	}
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n"), resultOf(env)
}

// langArg is the value after -l in whisper-cli's arguments.
func langArg(args []string) string {
	for i, a := range args {
		if a == "-l" && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

// The language goes to whisper-cli as its own argument and is kept in the
// transcript: the one given, else the one whisper.cpp found; a whisper.cpp
// that says none leaves it out, as before.
func TestTranscriptCreateLanguage(t *testing.T) {
	ctx, src := withRecording(t, 600)
	fakeFFmpegWithLibass(t)
	fakeWhisper(t)
	cases := []struct {
		args            []string
		found, l, saved string
	}{
		{[]string{"--language", "id"}, "en", "id", "id"},
		{nil, "id", "auto", "id"},
		{[]string{"--language", "auto"}, "en", "auto", "en"},
		{nil, "", "auto", ""},
	}
	for _, c := range cases {
		t.Setenv("FAKE_WHISPER_LANG", c.found)
		args, res := whisperArgsOf(t, c.args...)
		if got := langArg(args); got != c.l {
			t.Errorf("%v: whisper-cli got -l %q (%q), want %q", c.args, got, args, c.l)
		}
		if got, _ := res["language"].(string); got != c.saved {
			t.Errorf("%v: result language %q, want %q", c.args, got, c.saved)
		}
		tr, err := inventory.GetTranscript(ctx, src.ID)
		if err != nil || tr.Language != c.saved {
			t.Errorf("%v: saved language %q (%v), want %q", c.args, tr.Language, err, c.saved)
		}
		_, env := trady(t, "transcript", "read", "ep1")
		if got, _ := dataOf(env)["language"].(string); got != c.saved {
			t.Errorf("%v: transcript read language %q, want %q", c.args, got, c.saved)
		}
	}
}

// A language Trady has no cue words for is transcribed all the same; the
// result says its moments are scored without cue words.
func TestTranscriptCreateNotesALanguageWithoutCueWords(t *testing.T) {
	withRecording(t, 600)
	fakeFFmpegWithLibass(t)
	fakeWhisper(t)
	_, res := whisperArgsOf(t, "--language", "de")
	if note, _ := res["note"].(string); !strings.Contains(note, "without cue words") || !strings.Contains(note, "en and id") {
		t.Errorf("de: note %q, want one that says moments are scored without cue words", note)
	}
	_, res = whisperArgsOf(t, "--language", "id")
	if note, ok := res["note"]; ok {
		t.Errorf("id: note %q, want none", note)
	}
}

// A dry run names the language and keeps it in the run's flags; without
// --language the plan is as before.
func TestTranscriptCreateDryRunNamesTheLanguage(t *testing.T) {
	withRecording(t, 600)
	fakeFFmpegWithLibass(t)
	fakeWhisper(t)
	code, env := trady(t, "transcript", "create", "ep1", "--language", "id", "--dry-run")
	d := dataOf(env)
	flags, _ := d["flags"].(map[string]any)
	if code != 0 || flags["--language"] != "id" {
		t.Errorf("--language id --dry-run: exit %d %v", code, env)
	}
	code, stdout, _ := tradyText(t, "transcript", "create", "ep1", "--language", "id", "--dry-run")
	if code != 0 || !strings.Contains(stdout, "in the language id") {
		t.Errorf("--dry-run text %q, want the language", stdout)
	}
	code, env = trady(t, "transcript", "create", "ep1", "--dry-run")
	if _, ok := dataOf(env)["flags"]; code != 0 || ok {
		t.Errorf("--dry-run without --language: exit %d %v; want no flags", code, env)
	}
}

// The worker checks the language of a stored run again: a run record that
// names an unknown language fails before any program runs.
func TestTranscriptWorkRefusesAStoredUnknownLanguage(t *testing.T) {
	ctx, src := withRecording(t, 600)
	fakeFFmpegWithLibass(t)
	fakeWhisper(t)
	file := filepath.Join(t.TempDir(), "args")
	t.Setenv("FAKE_WHISPER_ARGS", file)
	res := transcriptWork(ctx, src, map[string]string{"--language": "en;rm"}, &runLog{w: io.Discard})
	if res.status != "failed" || res.err == nil || res.err.Code != codeError || !strings.Contains(res.err.Message, `unknown language "en;rm"`) {
		t.Fatalf("result %+v, want a failure that names the language", res)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("whisper-cli ran for an unknown language (%v)", err)
	}
	if _, err := inventory.GetTranscript(ctx, src.ID); !isNotFound(err) {
		t.Errorf("a transcript was saved: %v", err)
	}
}

// --voice-detection on passes whisper-cli its own option with the model of
// TRADY_VAD_MODEL; the dry run says so. Without it whisper-cli gets the
// arguments it got before.
func TestTranscriptCreateVoiceDetection(t *testing.T) {
	withRecording(t, 600)
	fakeFFmpegWithLibass(t)
	fakeWhisper(t)
	t.Setenv("FAKE_WHISPER_HELP", "--vad-model FNAME")
	model := filepath.Join(t.TempDir(), "vad model.bin")
	writeFile(t, model, "x")
	t.Setenv(media.VoiceModelEnv, model)
	args, res := whisperArgsOf(t, "--voice-detection", "on")
	if n := len(args); n < 3 || !slices.Equal(args[n-3:], []string{"--vad", "--vad-model", model}) || res["voice_detection"] != "on" {
		t.Errorf("on: whisper-cli got %q, result %v", args, res)
	}
	for _, off := range [][]string{nil, {"--voice-detection", "off"}} {
		if args, res := whisperArgsOf(t, off...); slices.Contains(args, "--vad") || res["voice_detection"] != "off" {
			t.Errorf("%v: whisper-cli got %q, result %v", off, args, res)
		}
	}
	_, env := trady(t, "transcript", "create", "ep1", "--voice-detection", "on", "--dry-run")
	if flags, _ := dataOf(env)["flags"].(map[string]any); flags["--voice-detection"] != "on" {
		t.Errorf("dry run: %v", env)
	}
	if _, text, _ := tradyText(t, "transcript", "create", "ep1", "--voice-detection", "on", "--dry-run"); !strings.Contains(text, "leaving out what voice detection hears as no speech") {
		t.Errorf("dry run text %q", text)
	}
}

// A wrong value, a model that is not there and a whisper-cli without the
// option each stop before a run starts, with their own code.
func TestTranscriptCreateVoiceDetectionNeeds(t *testing.T) {
	ctx, src := withRecording(t, 600)
	fakeFFmpegWithLibass(t)
	fakeWhisper(t)
	model := filepath.Join(t.TempDir(), "vad.bin")
	check := func(name, value string, exit int, want, mentions string) {
		t.Helper()
		code, env := trady(t, "transcript", "create", "ep1", "--voice-detection", value)
		if c, msg, _ := errorOf(env); code != exit || c != want || !strings.Contains(msg, mentions) {
			t.Errorf("%s: exit %d %s %q; want %d %s that says %q", name, code, c, msg, exit, want, mentions)
		}
	}
	check("a wrong value", "yes", out.ExitUsage, codeUsage, "--voice-detection is on or off")
	t.Setenv(media.VoiceModelEnv, "")
	check("no model named", "on", out.ExitNotFound, codeModelMissing, media.VoiceModelEnv)
	t.Setenv(media.VoiceModelEnv, model)
	check("the named model is not there", "on", out.ExitNotFound, codeModelMissing, media.VoiceModelEnv)
	writeFile(t, model, "x")
	check("an old whisper-cli", "on", out.ExitError, codeEngineFailed, "no voice detection")
	if runs, _ := inventory.ListRuns(ctx); len(runs) != 0 {
		t.Errorf("%d runs were started", len(runs))
	}
	// the worker checks again: the model can go before its turn comes
	t.Setenv(media.VoiceModelEnv, "")
	res := transcriptWork(ctx, src, map[string]string{"--voice-detection": "on"}, &runLog{w: io.Discard})
	if res.status != "failed" || res.err == nil || res.err.Code != codeModelMissing {
		t.Errorf("the worker: %+v", res)
	}
}

// A model named by a relative path is refused before a run starts, since
// the run works in another folder; the file being there changes nothing.
func TestTranscriptCreateRefusesARelativeModel(t *testing.T) {
	ctx, _ := withRecording(t, 600)
	fakeFFmpegWithLibass(t)
	fakeWhisper(t)
	t.Setenv("FAKE_WHISPER_HELP", "--vad-model FNAME")
	t.Chdir(t.TempDir())
	writeFile(t, filepath.Join("models", "m.bin"), "x")
	check := func(env string, args ...string) {
		t.Helper()
		t.Setenv(env, filepath.Join("models", "m.bin"))
		code, res := trady(t, append([]string{"transcript", "create", "ep1"}, args...)...)
		if c, msg, hint := errorOf(res); code != out.ExitNotFound || c != codeModelMissing || !strings.Contains(msg, env+" is ") ||
			!strings.Contains(msg, "not an absolute path") || !strings.Contains(hint, env) {
			t.Errorf("%s: exit %d %s %q %q", env, code, c, msg, hint)
		}
	}
	check(media.VoiceModelEnv, "--voice-detection", "on")
	check(media.ModelEnv)
	if runs, _ := inventory.ListRuns(ctx); len(runs) != 0 {
		t.Errorf("%d runs were started", len(runs))
	}
	for _, r := range modelRows() {
		if r.Name == "custom" && (r.Found || !strings.Contains(r.Note, "not an absolute path")) {
			t.Errorf("model list: %+v", r)
		}
	}
}

// whisper-cli fails on a file that is no voice detection model: the hint
// names the variable, and only when voice detection was on.
func TestTranscriptCreateWrongVoiceModel(t *testing.T) {
	withRecording(t, 600)
	fakeFFmpegWithLibass(t)
	fakeWhisper(t)
	t.Setenv("FAKE_WHISPER_HELP", "--vad-model FNAME")
	t.Setenv("FAKE_WHISPER_FAIL", "failed to compute VAD")
	model := filepath.Join(t.TempDir(), "vad.bin")
	writeFile(t, model, "x")
	t.Setenv(media.VoiceModelEnv, model)
	code, env := trady(t, "transcript", "create", "ep1", "--voice-detection", "on")
	if c, msg, hint := errorOf(env); code != out.ExitError || c != codeError || !strings.Contains(msg, "failed to compute VAD") || !strings.Contains(hint, media.VoiceModelEnv) {
		t.Errorf("on: exit %d %s %q %q", code, c, msg, hint)
	}
	code, env = trady(t, "transcript", "create", "ep1")
	if _, _, hint := errorOf(env); code != out.ExitError || strings.Contains(hint, media.VoiceModelEnv) {
		t.Errorf("off: exit %d, hint %q", code, hint)
	}
}
