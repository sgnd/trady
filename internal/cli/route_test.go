package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/sgnd/trady/internal/inventory"
	"github.com/sgnd/trady/internal/out"
)

// trady runs the words as a command line, with -o json, and returns the
// exit code and the JSON envelope.
func trady(t *testing.T, args ...string) (int, map[string]any) {
	t.Helper()
	old := out.P
	var buf bytes.Buffer
	out.P = &out.Printer{Out: &buf, Err: &bytes.Buffer{}, Format: "json"}
	t.Cleanup(func() { out.P = old })
	code := route(args)
	env := map[string]any{}
	if buf.Len() > 0 {
		if err := json.Unmarshal(buf.Bytes(), &env); err != nil {
			t.Fatalf("%v: not JSON: %q", args, buf.String())
		}
	}
	return code, env
}

// tradyText runs the words with -o text and returns the exit code, stdout
// and stderr.
func tradyText(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	old := out.P
	var stdout, stderr bytes.Buffer
	out.P = &out.Printer{Out: &stdout, Err: &stderr, Format: "text"}
	t.Cleanup(func() { out.P = old })
	code := route(args)
	return code, stdout.String(), stderr.String()
}

func errorOf(env map[string]any) (code, message, hint string) {
	e, _ := env["error"].(map[string]any)
	code, _ = e["code"].(string)
	message, _ = e["message"].(string)
	hint, _ = e["hint"].(string)
	return code, message, hint
}

func dataOf(env map[string]any) map[string]any {
	d, _ := env["data"].(map[string]any)
	return d
}

// resultOf is the result of a run that a command started or came back to.
func resultOf(env map[string]any) map[string]any {
	r, _ := dataOf(env)["result"].(map[string]any)
	return r
}

// withRecording makes an empty trady home with one recording, ep1, of the
// given length, as `source add` would have left it.
func withRecording(t *testing.T, durationSec float64) (context.Context, inventory.Source) {
	t.Helper()
	t.Setenv("TRADY_HOME", t.TempDir())
	t.Setenv("TRADY_VAULT_PASS", "")
	t.Setenv("TRADY_KEYCHAIN", "off")
	useWorkers(t)
	ctx := context.Background()
	src, err := inventory.AddSource(ctx, "ep1", "/media/ep1.mp4", inventory.Source{DurationSec: durationSec})
	if err != nil {
		t.Fatal(err)
	}
	return ctx, src
}

// A name an older trady stored with control characters prints as visible
// text in every hint and next step, never as a terminal command.
func TestStoredNameWithEscapePrintsSafely(t *testing.T) {
	ctx, _ := withRecording(t, 600)
	name := "ep\x1b[31m"
	if _, err := inventory.AddSource(ctx, name, "/media/ep2.mp4", inventory.Source{DurationSec: 600}); err != nil {
		t.Fatal(err)
	}
	for _, goos := range []string{"linux", "windows"} {
		pasteFor(t, goos)
		for _, args := range [][]string{
			{"transcript", "read", name},
			{"moment", "list", name},
			{"moment", "remove", name, "nope0000"},
			{"clip", "list", name},
		} {
			_, stdout, stderr := tradyText(t, args...)
			if strings.Contains(stdout+stderr, "\x1b") || !strings.Contains(stdout+stderr, `"ep\e[31m"`) {
				t.Errorf("%s: %v: the name is not shown as visible text:\n%q\n%q", goos, args, stdout, stderr)
			}
		}
	}
}

// The commands spec v2.1 removes answer "unknown command", as any word
// trady does not have: no alias, no special message.
func TestRemovedCommandsAreUnknown(t *testing.T) {
	withRecording(t, 600)
	for _, args := range [][]string{
		{"project", "create", "ep1"}, {"project", "run", "ep1"}, {"job", "list"}, {"job", "get", "x"},
		{"secret", "set", "api"}, {"secret", "list"}, {"guide"}, {"guide", "install"}, {"help"},
		{"source", "transcribe", "ep1"}, {"source", "transcript", "ep1"}, {"source", "rm", "ep1"},
		{"moment", "set", "ep1", "--clear"}, {"clip", "export", "ep1"},
	} {
		code, env := trady(t, args...)
		c, msg, hint := errorOf(env)
		if code != out.ExitUsage || c != codeUsage || !strings.HasPrefix(msg, "unknown command") || !strings.Contains(hint, "--help`") {
			t.Errorf("%v: exit %d, %s %q, hint %q; want exit 2 USAGE unknown command", args, code, c, msg, hint)
		}
	}
}

// --help works at every level, from the table, and so do -h and a bare group.
func TestHelpAtEveryLevel(t *testing.T) {
	cases := []struct {
		args []string
		want []string
	}{
		{nil, []string{"trady source add NAME PATH", "trady agent skill install", "trady schema"}},
		{[]string{"--help"}, []string{"trady moment add NAME --start SEC --end SEC"}},
		{[]string{"source"}, []string{"Recordings in Trady's list", "trady source remove NAME"}},
		{[]string{"moment", "--help"}, []string{"trady moment remove NAME --picked"}},
		{[]string{"agent"}, []string{"trady agent skill install"}},
		{[]string{"agent", "skill", "-h"}, []string{"trady agent skill install"}},
		{[]string{"moment", "add", "--help"}, []string{"Pick a moment", "--start SEC", "Examples:", "Tier: change"}},
		{[]string{"clip", "create", "ep1", "-h"}, []string{"--to DIR", "Needs ffmpeg"}},
	}
	for _, c := range cases {
		code, stdout, _ := tradyText(t, c.args...)
		if code != 0 {
			t.Errorf("%v: exit %d", c.args, code)
		}
		for _, w := range c.want {
			if !strings.Contains(stdout, w) {
				t.Errorf("%v: help lacks %q:\n%s", c.args, w, stdout)
			}
		}
	}
}

// A help flag that is the value of another flag is that value, not help.
func TestHelpWordAsFlagValue(t *testing.T) {
	withRecording(t, 600)
	code, env := trady(t, "moment", "add", "ep1", "--start", "30", "--end", "60", "--title", "--help")
	m, _ := dataOf(env)["moment"].(map[string]any)
	if code != 0 || m["title"] != "--help" {
		t.Fatalf("exit %d, %v", code, env)
	}
}

func TestUsageErrorsPointAtTheCommandsHelp(t *testing.T) {
	withRecording(t, 600)
	for _, args := range [][]string{
		{"source", "list", "extra"},
		{"source", "show"},
		{"source", "add", "--bogus"},
		{"moment", "list", "ep1", "--limit", "-1"},
		{"moment", "list", "ep1", "--limit", "lots"},
		{"version", "extra"},
	} {
		code, env := trady(t, args...)
		c, _, hint := errorOf(env)
		if code != out.ExitUsage || c != codeUsage || !strings.Contains(hint, "trady "+args[0]) {
			t.Errorf("%v: exit %d, %s, hint %q", args, code, c, hint)
		}
	}
}

func TestVersionFlag(t *testing.T) {
	for _, f := range []string{"-v", "--version", "version"} {
		code, env := trady(t, f)
		if code != 0 || dataOf(env)["version"] != Version || env["command"] != "version" {
			t.Errorf("%s: exit %d, %v", f, code, env)
		}
	}
}

// A list stopped at --limit says so; a list that fits does not.
func TestLimit(t *testing.T) {
	ctx, src := withRecording(t, 600)
	for i := 0; i < 3; i++ {
		if _, err := inventory.AddMoment(ctx, inventory.Moment{SourceID: src.ID, StartSec: float64(i * 60), EndSec: float64(i*60 + 30)}); err != nil {
			t.Fatal(err)
		}
	}
	code, env := trady(t, "moment", "list", "ep1", "--limit", "2")
	meta, _ := env["meta"].(map[string]any)
	if code != 0 || dataOf(env)["count"] != 2.0 || meta["truncated"] != true {
		t.Fatalf("--limit 2: exit %d, %v", code, env)
	}
	_, env = trady(t, "moment", "list", "ep1", "--limit", "0")
	meta, _ = env["meta"].(map[string]any)
	if dataOf(env)["count"] != 3.0 || meta["truncated"] != nil {
		t.Fatalf("--limit 0: %v", env)
	}
}

// status --limit N shows the N newest runs, oldest of them first, whatever
// order the store keeps them in.
func TestStatusLimitShowsTheNewestRuns(t *testing.T) {
	ctx, src := withRecording(t, 600)
	t0 := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	for _, h := range []int{3, 1, 4, 2} {
		if err := inventory.AddRun(ctx, inventory.Run{ID: "r" + strconv.Itoa(h), Kind: "clip create", SourceID: src.ID, Status: "done",
			Message: "run " + strconv.Itoa(h), StartedAt: t0.Add(time.Duration(h) * time.Hour)}); err != nil {
			t.Fatal(err)
		}
	}
	code, env := trady(t, "status", "--limit", "2")
	runs, _ := dataOf(env)["runs"].([]any)
	var got []string
	for _, r := range runs {
		got = append(got, r.(map[string]any)["message"].(string))
	}
	meta, _ := env["meta"].(map[string]any)
	if code != 0 || strings.Join(got, ",") != "run 3,run 4" || meta["truncated"] != true {
		t.Errorf("status --limit 2: exit %d, runs %v, meta %v; want run 3,run 4, truncated", code, got, meta)
	}
	_, env = trady(t, "status")
	runs, _ = dataOf(env)["runs"].([]any)
	got = nil
	for _, r := range runs {
		got = append(got, r.(map[string]any)["message"].(string))
	}
	if strings.Join(got, ",") != "run 1,run 2,run 3,run 4" {
		t.Errorf("status: runs %v, want oldest first", got)
	}
}

// Every command prints words for a person with -o text, never the JSON
// fallback (a map printed as JSON). One row per command; a command without
// a row fails the test.
func TestEveryCommandPrintsText(t *testing.T) {
	ctx, src := withRecording(t, 600)
	fakeFFmpegWithLibass(t)
	fakeWhisper(t)
	if _, err := inventory.SaveTranscript(ctx, src.ID, "test", "", []inventory.Segment{{StartSec: 0, EndSec: 30, Text: "Why is this the biggest mistake?"}}); err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	oldAgent := isAgent
	isAgent = func() bool { return false }
	t.Cleanup(func() { isAgent = oldAgent })
	media := t.TempDir() + "/ep2.mp4"
	writeFile(t, media, "x")
	writeFile(t, filepath.Join(os.Getenv("TRADY_HOME"), "models", "ggml-base.bin"), string(fakeModel(t)))

	rows := []struct {
		args []string
		want string
	}{
		{[]string{"list"}, "ep1"},
		{[]string{"status"}, "no runs yet"},
		{[]string{"version"}, "trady "},
		{[]string{"schema"}, "Error codes:"},
		{[]string{"doctor"}, "network:"},
		{[]string{"source", "add", "ep2", media}, "added ep2"},
		{[]string{"source", "list"}, "ep1"},
		{[]string{"source", "show", "ep1"}, "transcript: yes"},
		{[]string{"source", "read", "ep2"}, "no info file, subtitles or live chat"},
		{[]string{"transcript", "read", "ep1"}, "biggest mistake"},
		{[]string{"transcript", "create", "ep2"}, "transcript of ep2: 1 segment,"},
		{[]string{"transcript", "import", "ep2", "--from", subtitleFile(t, "ep2.srt", talkSRT)}, "imported the transcript of ep2"},
		{[]string{"transcript", "export", "ep1", "--to", filepath.Join(t.TempDir(), "ep1.srt")}, "wrote the subtitles of ep1, 1 cue"},
		{[]string{"moment", "create", "ep1"}, "scored from the transcript"},
		{[]string{"moment", "add", "ep1", "--start", "300", "--end", "330"}, "picked Picked moment"},
		{[]string{"moment", "list", "ep1"}, "picked"},
		{[]string{"moment", "export", "ep1", "--to", filepath.Join(t.TempDir(), "ep1.csv")}, "wrote 1 picked moment of ep1"},
		{[]string{"clip", "create", "ep1", "--to", t.TempDir()}, "cut 1 of 1 clips"},
		{[]string{"clip", "list", "ep1"}, "rendered"},
		{[]string{"moment", "remove", "ep1", "--picked"}, "removed 1 picked moment of ep1, with its clip records"},
		{[]string{"transcript", "remove", "ep1"}, "removed the transcript"},
		{[]string{"source", "remove", "ep2"}, "files on disk are untouched"},
		{[]string{"style", "list"}, "highlight"},
		{[]string{"style", "show", "highlight"}, "colours: text #FFFFFF"},
		{[]string{"style", "export", "karaoke", "--to", filepath.Join(t.TempDir(), "big.json")}, "wrote the style karaoke"},
		{[]string{"config", "get"}, "links: off"},
		{[]string{"config", "set", "links", "off"}, "links: off"},
		{[]string{"engine", "list"}, "whisper-cli"},
		{[]string{"engine", "test"}, "works: ffmpeg version fake"},
		{[]string{"engine", "install", "ffmpeg"}, "then check it: trady engine test ffmpeg"},
		{[]string{"model", "list"}, "base"},
		{[]string{"model", "test"}, "checksum matches"},
		{[]string{"model", "install", "base"}, "trady model install base --from ggml-base.bin"},
		{[]string{"agent", "skill", "install", "--dry-run"}, "would create"},
		{[]string{"agent", "mcp", "start", "--dry-run"}, "source_add         trady source add"},
	}
	covered := map[string]bool{}
	for _, r := range rows {
		cmd, _ := lookup(r.args)
		covered[cmd.Path] = true
		code, stdout, stderr := tradyText(t, r.args...)
		if code != 0 {
			t.Errorf("%v: exit %d, %s", r.args, code, stderr)
			continue
		}
		if strings.HasPrefix(strings.TrimSpace(stdout), "{") || !strings.Contains(stdout, r.want) {
			t.Errorf("%v: text output is not words for a person, or lacks %q:\n%s", r.args, r.want, stdout)
		}
	}
	for _, c := range commands {
		if !covered[c.Path] {
			t.Errorf("%s has no row in this test", c.Path)
		}
	}
	// the three ways to remove moments all print text; the two not run above
	if _, err := inventory.AddMoment(ctx, inventory.Moment{SourceID: src.ID, StartSec: 0, EndSec: 30}); err != nil {
		t.Fatal(err)
	}
	ms, _ := inventory.ListMoments(ctx, src.ID)
	for _, args := range [][]string{{"moment", "remove", "ep1", ms[0].ID[:8]}, {"moment", "remove", "ep1", "--all"}} {
		if code, stdout, _ := tradyText(t, args...); code != 0 || !strings.HasPrefix(stdout, "removed") {
			t.Errorf("%v: exit %d, %q", args, code, stdout)
		}
	}
}

// writeFile writes body to path, making its folder first.
func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// fakeWhisper puts a whisper-cli on PATH that writes one spoken line, and a
// model file where trady looks for it. Call it after fakeFFmpegWithLibass.
// With FAKE_WHISPER_ARGS set it writes its arguments there, one a line;
// with FAKE_WHISPER_HELP set its help says that too;
// with FAKE_WHISPER_FAIL set it says that and fails;
// with FAKE_WHISPER_LANG set its JSON says it found that language.
func fakeWhisper(t *testing.T) {
	t.Helper()
	bin := t.TempDir()
	script := "#!/bin/sh\n" +
		"if [ \"$1\" = -h ]; then echo \"usage: whisper-cli [options] file0 $FAKE_WHISPER_HELP\"; exit 0; fi\n" +
		"[ -n \"$FAKE_WHISPER_ARGS\" ] && { : > \"$FAKE_WHISPER_ARGS\"; for a in \"$@\"; do printf '%s\\n' \"$a\" >> \"$FAKE_WHISPER_ARGS\"; done; }\n" +
		"[ -n \"$FAKE_WHISPER_FAIL\" ] && { echo \"$FAKE_WHISPER_FAIL\" >&2; exit 10; }\n" +
		"while [ $# -gt 0 ]; do [ \"$1\" = -of ] && base=$2; shift; done\n" +
		"res=; [ -n \"$FAKE_WHISPER_LANG\" ] && res=\"\\\"result\\\":{\\\"language\\\":\\\"$FAKE_WHISPER_LANG\\\"},\"\n" +
		"printf '{%s\"transcription\":[{\"offsets\":{\"from\":0,\"to\":2000},\"text\":\" hello there\"}]}' \"$res\" > \"$base.json\"\n"
	writeFile(t, bin+"/whisper-cli", script)
	if err := os.Chmod(bin+"/whisper-cli", 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	model := t.TempDir() + "/model.bin"
	writeFile(t, model, "x")
	t.Setenv("TRADY_WHISPER_MODEL", model)
}

// The overview and the help of a group fit the screen: no line is wider
// than COLUMNS, or 80 columns, and every command still shows its usage
// and its line.
func TestHelpFitsTheScreen(t *testing.T) {
	for _, columns := range []string{"80", "60", "200"} {
		t.Setenv("COLUMNS", columns)
		width, _ := strconv.Atoi(columns)
		for _, args := range [][]string{nil, {"source"}, {"agent"}, {"clip"}} {
			code, stdout, _ := tradyText(t, args...)
			if code != 0 {
				t.Fatalf("%v: exit %d", args, code)
			}
			for _, line := range strings.Split(stdout, "\n") {
				if len(line) > width {
					t.Errorf("COLUMNS=%s %v: a line of %d characters: %q", columns, args, len(line), line)
				}
				if strings.HasSuffix(line, " ") {
					t.Errorf("COLUMNS=%s %v: a line ends in spaces: %q", columns, args, line)
				}
			}
			flat := strings.Join(strings.Fields(stdout), " ")
			for _, c := range commands {
				if len(args) > 0 && !strings.HasPrefix(c.Path, args[0]+" ") {
					continue
				}
				if !strings.Contains(flat, strings.Join(strings.Fields(c.Usage[0]), " ")) || !strings.Contains(flat, c.Short) {
					t.Errorf("COLUMNS=%s %v: %s lacks its usage or its line", columns, args, c.Path)
				}
			}
		}
	}
}

// The overview says what -o does when it is not given: JSON when the
// output is not a terminal, as a pipe or a script sees it.
func TestOverviewSaysJSONWhenNotATerminal(t *testing.T) {
	_, stdout, _ := tradyText(t, "--help")
	if !strings.Contains(strings.Join(strings.Fields(stdout), " "), "without -o it prints JSON when its output is not a terminal") {
		t.Errorf("the overview does not say when trady prints JSON:\n%s", stdout)
	}
}

// A dry run of config set says only what it would do: it does not start
// with the setting as if it were set.
func TestConfigSetDryRunSaysOnlyWould(t *testing.T) {
	withRecording(t, 600)
	for _, value := range []string{"on", "off"} {
		code, stdout, _ := tradyText(t, "config", "set", "links", value, "--dry-run")
		if code != 0 || !strings.HasPrefix(stdout, "would ") || strings.Contains(stdout, "links: ") {
			t.Errorf("links %s --dry-run: exit %d:\n%s", value, code, stdout)
		}
	}
	if _, stdout, _ := tradyText(t, "config", "get", "links"); !strings.HasPrefix(stdout, "links: off") {
		t.Errorf("after the dry runs: %s", stdout)
	}
}

// config and status show a time on one clock: this computer's, with its
// zone. config showed UTC and status the local time without a zone.
func TestOneClockWithItsZone(t *testing.T) {
	old := time.Local
	time.Local = time.FixedZone("WIB", 7*60*60)
	t.Cleanup(func() { time.Local = old })
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	want := "2026-12-01 16:00 WIB"
	if got := linksText(settingRow{Key: keyLinks, Value: "on", SetAt: &at, How: "typed at a terminal"}); !strings.Contains(got, want) {
		t.Errorf("config: %q lacks %q", got, want)
	}
	if got := (statusData{Count: 1, Runs: []runRow{{ID: "r1", Kind: "clip create", Status: "done", StartedAt: at}}}).Text(); !strings.Contains(got, want) {
		t.Errorf("status: %q lacks %q", got, want)
	}
}

// Text reads as plain sentences: one thing is singular, a missing
// transcript says "no transcript", an unknown length is said once, and
// the help of a group names a command it has.
func TestWordingReadsAsSentences(t *testing.T) {
	ctx, src := withRecording(t, 0)
	if _, err := inventory.AddMoment(ctx, inventory.Moment{SourceID: src.ID, Title: "mine", StartSec: 0, EndSec: 30, Picked: true}); err != nil {
		t.Fatal(err)
	}
	rows := []struct {
		args       []string
		want, nope string
	}{
		{[]string{"source", "show", "ep1"}, "length: unknown\n", "length unknown"},
		{[]string{"source", "remove", "ep1", "--dry-run"}, "with no transcript, 1 moment and 0 clip records", "(false)"},
		{[]string{"moment", "remove", "ep1", "--picked", "--dry-run"}, "would remove 1 picked moment of ep1, with its clip records", "moments"},
		{[]string{"agent"}, "`trady agent skill install --help`", "VERB"},
	}
	for _, r := range rows {
		code, stdout, _ := tradyText(t, r.args...)
		if code != 0 || !strings.Contains(stdout, r.want) || strings.Contains(stdout, r.nope) {
			t.Errorf("%v: exit %d, want %q and no %q:\n%s", r.args, code, r.want, r.nope, stdout)
		}
	}
	got := momentCreateData{Source: "ep1", Count: 1, Selection: "scored from the transcript", PickedCount: 1}.Text()
	if !strings.Contains(got, "1 moment of ep1") || !strings.Contains(got, "1 picked moment stays") {
		t.Errorf("moment create: %s", got)
	}
}

// A COLUMNS that is no positive number, or none, falls back to 80 when
// the output is not a terminal, as in a test or a pipe.
func TestScreenWidthFallsBackTo80(t *testing.T) {
	for _, columns := range []string{"", "abc", "0", "-5"} {
		t.Setenv("COLUMNS", columns)
		if got := screenWidth(); got != 80 {
			t.Errorf("COLUMNS=%q: width %d, want 80", columns, got)
		}
	}
}

// wrap keeps a command in backticks on one line, so it can be copied
// whole, and still breaks the words around it.
func TestWrapKeepsACommandWhole(t *testing.T) {
	got := wrap("Add --help to a command, such as `trady agent skill install --help`.", "", "", 40)
	want := "Add --help to a command, such as\n`trady agent skill install --help`."
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// A backtick that is never closed is text: the words after it still
// break, instead of joining into one word wider than the screen.
func TestWrapTreatsAnUnmatchedBacktickAsText(t *testing.T) {
	got := wrap("Run `trady doctor first and read each line it prints.", "", "", 20)
	want := "Run `trady doctor\nfirst and read each\nline it prints."
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// With COLUMNS unset, help is as wide as the terminal on stdout says; a
// width of 0, or one read with an error, falls back to 80.
func TestScreenWidthReadsTheTerminal(t *testing.T) {
	t.Setenv("COLUMNS", "")
	old := terminalWidth
	t.Cleanup(func() { terminalWidth = old })
	for _, c := range []struct {
		w    int
		err  error
		want int
	}{
		{120, nil, 120},
		{0, nil, 80},
		{100, errors.New("not a terminal"), 80},
	} {
		terminalWidth = func() (int, error) { return c.w, c.err }
		if got := screenWidth(); got != c.want {
			t.Errorf("terminal %d, %v: width %d, want %d", c.w, c.err, got, c.want)
		}
	}
}

// Help is a table while every usage and its line fit the width exactly,
// and a list one column narrower. Footer lines follow the commands after
// one blank line, one under the other, and a line exactly as wide as the
// screen stays whole.
func TestHelpLayoutAtAnExactFit(t *testing.T) {
	h := helpList{
		About: "About this group.",
		Commands: []schemaEntry{
			{Usage: []string{"trady x one"}, Short: "Do one thing."},
			{Usage: []string{"trady x two NAME"}, Short: "Do two."},
		},
		footer: "First footer line.\nSecond line.",
	}
	// 2 + 16 (the widest usage) + 2 + 13 (the widest line) = 33
	table := "About this group.\n\n" +
		"  trady x one       Do one thing.\n" +
		"  trady x two NAME  Do two.\n" +
		"\nFirst footer line.\nSecond line."
	if got := h.text(33); got != table {
		t.Errorf("width 33:\n%q\nwant\n%q", got, table)
	}
	list := "About this group.\n\n" +
		"  trady x one\n    Do one thing.\n" +
		"  trady x two NAME\n    Do two.\n" +
		"\nFirst footer line.\nSecond line."
	if got := h.text(32); got != list {
		t.Errorf("width 32:\n%q\nwant\n%q", got, list)
	}
	if got := wrap("exactly seven", "", "", 13); got != "exactly seven" {
		t.Errorf("a line as wide as the screen: %q", got)
	}
}

// A group with no commands has help with no pointer to a command's help.
func TestGroupHelpWithNoCommands(t *testing.T) {
	h := groupHelp("no-such-group")
	if len(h.Commands) != 0 || strings.Contains(h.Text(), "--help") {
		t.Errorf("help of a group with no commands: %+v", h)
	}
}

// A list cut at --limit says in text which items it shows: status keeps the
// newest runs, every other list the first items.
func TestLimitNoteSaysWhichItems(t *testing.T) {
	ctx, src := withRecording(t, 600)
	for i := range 3 {
		if err := inventory.AddRun(ctx, inventory.Run{ID: "r" + strconv.Itoa(i), Kind: "clip create", SourceID: src.ID, Status: "done", StartedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	addMoments(t, src, 3, false)
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"status", "--limit", "2"}, "Note: showing the newest 2; --limit 0 shows all\n"},
		{[]string{"moment", "list", "ep1", "--limit", "2"}, "Note: showing the first 2; --limit 0 shows all\n"},
	} {
		if _, _, stderr := tradyText(t, c.args...); stderr != c.want {
			t.Errorf("%v: %q, want %q", c.args, stderr, c.want)
		}
	}
}

// The help of every command, and `trady schema` as text, fit 80 columns. An
// example stays on one line, so it can be copied whole.
func TestCommandHelpFitsTheScreen(t *testing.T) {
	t.Setenv("COLUMNS", "80")
	pages := [][]string{{"schema"}}
	for _, c := range commands {
		pages = append(pages, append(strings.Fields(c.Path), "--help"))
	}
	for _, args := range pages {
		_, stdout, _ := tradyText(t, args...)
		for _, line := range strings.Split(stdout, "\n") {
			if len(line) > 80 && !strings.HasPrefix(line, "  trady ") {
				t.Errorf("%v: a line of %d characters: %q", args, len(line), line)
			}
		}
	}
	_, stdout, _ := tradyText(t, "source", "add", "--help")
	flat := strings.Join(strings.Fields(stdout), " ")
	for _, want := range []string{flagKeepInfo.Meaning, "Tier: change. An AI agent may run; a LINK needs links on"} {
		if !strings.Contains(flat, want) {
			t.Errorf("source add --help lacks %q:\n%s", want, stdout)
		}
	}
}

// The overview, the README and the output guide say the same three things
// of -o: its three formats, JSON when the output is not a terminal, and
// that an error is then JSON on stdout too.
func TestDocsSayWhenOutputIsJSON(t *testing.T) {
	_, help, _ := tradyText(t, "--help")
	pages := map[string]string{"trady --help": help}
	for _, f := range []string{"README.md", "docs/features/output.md"} {
		pages[f] = readFile(t, filepath.Join("..", "..", filepath.FromSlash(f)))
	}
	for name, body := range pages {
		flat := strings.ReplaceAll(strings.Join(strings.Fields(body), " "), "`", "")
		for _, want := range []string{"-o json|text|auto", "JSON when its output is not a terminal", "errors too, on stdout"} {
			if !strings.Contains(flat, want) {
				t.Errorf("%s does not say %q", name, want)
			}
		}
	}
}
