package cli

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/sgnd/trady/internal/inventory"
	"github.com/sgnd/trady/internal/media"
	"github.com/sgnd/trady/internal/out"
)

// fakeFFmpegSignals puts an ffmpeg on PATH that writes each run's
// arguments as one line to the file it returns, and prints what ebur128
// and scdet would: a 300-second recording at -30 LUFS, 20 LU louder in
// second 201, and one change of the picture at 250.2 s. With FAKE_QUIET
// set, scdet prints nothing.
func fakeFFmpegSignals(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell script stand-in")
	}
	bin := t.TempDir()
	log := filepath.Join(t.TempDir(), "runs")
	script := "#!/bin/sh\n" +
		"printf '%s\\n' \"$*\" >> \"$FAKE_LOG\"\n" +
		"case \"$*\" in\n" +
		"*ebur128*) i=0; while [ $i -lt 300 ]; do m=-30; [ $i -eq 201 ] && m=-10; echo \"[Parsed_ebur128_0 @ 0x1] t: $i.5  TARGET:-23 LUFS    M: $m S:-120.7\"; i=$((i+1)); done >&2 ;;\n" +
		"*scdet*) [ -n \"$FAKE_QUIET\" ] || echo '[Parsed_scdet_0 @ 0x1] lavfi.scd.score: 50, lavfi.scd.time: 250.2' >&2 ;;\n" +
		"esac\nexit 0\n"
	if err := os.WriteFile(filepath.Join(bin, "ffmpeg"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE_LOG", log)
	return log
}

// runsOf are the ffmpeg runs in log whose arguments hold word.
func runsOf(t *testing.T, log, word string) []string {
	t.Helper()
	b, err := os.ReadFile(log)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	var runs []string
	for _, l := range strings.Split(string(b), "\n") {
		if strings.Contains(l, word) {
			runs = append(runs, l)
		}
	}
	return runs
}

// withFlatTranscript is a 300-second recording, ep1, with a transcript of
// one dull sentence every 5 seconds.
func withFlatTranscript(t *testing.T) (inventory.Source, []inventory.Segment) {
	t.Helper()
	ctx, src := withRecording(t, 300)
	var segs []inventory.Segment
	for s := 0.0; s < 300; s += 5 {
		segs = append(segs, inventory.Segment{StartSec: s, EndSec: s + 5, Text: "We talked about the weather a bit."})
	}
	if _, err := inventory.SaveTranscript(ctx, src.ID, "test", "en", segs); err != nil {
		t.Fatal(err)
	}
	return src, segs
}

func strs(v any) []string {
	var out []string
	list, _ := v.([]any)
	for _, s := range list {
		str, _ := s.(string)
		out = append(out, str)
	}
	return out
}

// covering is the moment of ms that spans the second at.
func covering(ms []inventory.Moment, at float64) (inventory.Moment, bool) {
	for _, m := range ms {
		if m.StartSec <= at && m.EndSec > at {
			return m, true
		}
	}
	return inventory.Moment{}, false
}

// --signals runs ffmpeg once for loudness and once for scene changes,
// through the file protocol only; the moments they find are saved with
// what each signal added.
func TestMomentCreateWithSignalsRunsOnePassEach(t *testing.T) {
	src, _ := withFlatTranscript(t)
	log := fakeFFmpegSignals(t)
	code, env := trady(t, "moment", "create", "ep1", "--signals", "words,loudness,scene")
	d := dataOf(env)
	if code != 0 {
		t.Fatalf("exit %d: %v", code, env)
	}
	loud, scene := runsOf(t, log, "ebur128"), runsOf(t, log, "scdet")
	if len(loud) != 1 || len(scene) != 1 {
		t.Fatalf("ffmpeg runs: %d with ebur128, %d with scdet; want one each", len(loud), len(scene))
	}
	for _, r := range append(loud, scene...) {
		if !strings.Contains(r, "-protocol_whitelist file -i /media/ep1.mp4") {
			t.Errorf("run %q does not read the recording through the file protocol only", r)
		}
	}
	if got := strs(d["signals"]); !slices.Equal(got, []string{"words", "loudness", "scene"}) || d["signal_notes"] != nil {
		t.Errorf("signals %v, notes %v; want words, loudness and scene, no notes", got, d["signal_notes"])
	}
	if d["selection"] != "scored from the transcript; also by loudness and scene" {
		t.Errorf("selection %q", d["selection"])
	}
	ms, _ := inventory.ListMoments(t.Context(), src.ID)
	m, ok := covering(ms, 201)
	if !ok {
		t.Fatalf("no saved moment spans the loud second 201: %+v", ms)
	}
	var loudness *inventory.MomentSignal
	for i, s := range m.Signals {
		if s.Signal == "loudness" {
			loudness = &m.Signals[i]
		}
	}
	if loudness == nil || loudness.Part == nil || *loudness.Part != 1 || loudness.Points != 15 || m.Signals[0].Signal != "words" {
		t.Errorf("saved signals %+v; want words first and loudness at part 1, 15 points", m.Signals)
	}
}

// Without --signals, nothing changes: no extra ffmpeg run, and the result
// and the moments have no signal fields.
func TestMomentCreateWithoutSignalsIsAsBefore(t *testing.T) {
	_, _ = withFlatTranscript(t)
	log := fakeFFmpegSignals(t)
	code, env := trady(t, "moment", "create", "ep1")
	d := dataOf(env)
	if code != 0 || d["selection"] != "scored from the transcript" {
		t.Fatalf("exit %d: %v", code, env)
	}
	if n := len(runsOf(t, log, "ebur128")) + len(runsOf(t, log, "scdet")); n != 0 {
		t.Errorf("%d signal runs of ffmpeg; want none", n)
	}
	for _, k := range []string{"signals", "signal_notes"} {
		if _, ok := d[k]; ok {
			t.Errorf("the result has %s", k)
		}
	}
	for _, m := range d["moments"].([]any) {
		if _, ok := m.(map[string]any)["signals"]; ok {
			t.Errorf("moment %v has signals", m)
		}
	}
}

// A signal that cannot be read is a note, not a failure; when none can be
// read and the words were left out, the words score after all.
func TestMomentCreateNotesASignalItCannotRead(t *testing.T) {
	_, _ = withFlatTranscript(t)
	t.Setenv("PATH", t.TempDir())
	code, env := trady(t, "moment", "create", "ep1", "--signals", "loudness,scene")
	d := dataOf(env)
	want := []string{"loudness not used: ffmpeg not found in PATH", "scene not used: ffmpeg not found in PATH", "no signal could be read, so the words score instead"}
	if code != 0 || !slices.Equal(strs(d["signal_notes"]), want) || d["selection"] != "scored from the transcript" {
		t.Fatalf("exit %d, notes %q, selection %q; want 0, %q", code, strs(d["signal_notes"]), d["selection"], want)
	}
	if got := strs(d["signals"]); !slices.Equal(got, []string{"words"}) {
		t.Errorf("signals %v, want words", got)
	}
}

func TestMomentCreateSignalUsage(t *testing.T) {
	_, _ = withFlatTranscript(t)
	dir := t.TempDir()
	garbage := filepath.Join(dir, "chat.txt")
	if err := os.WriteFile(garbage, []byte("hello there\nnot a chat\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		args []string
		exit int
		code string
	}{
		{[]string{"--signals", "volume"}, out.ExitUsage, codeUsage},
		{[]string{"--signals", "words,"}, out.ExitUsage, codeUsage},
		{[]string{"--signals", "chat"}, out.ExitUsage, codeUsage},
		{[]string{"--chat", filepath.Join(dir, "none.json")}, out.ExitNotFound, codeFileNotFound},
		{[]string{"--chat", dir}, out.ExitNotFound, codeFileNotFound},
		{[]string{"--chat", garbage}, out.ExitUsage, codeChatInvalid},
	}
	for _, c := range cases {
		code, env := trady(t, append([]string{"moment", "create", "ep1"}, c.args...)...)
		e, _ := env["error"].(map[string]any)
		if code != c.exit || e["code"] != c.code {
			t.Errorf("%v: exit %d, %v; want %d %s", c.args, code, e, c.exit, c.code)
		}
	}
}

// --chat turns the chat signal on. Without a transcript, the moments sit
// on the chat's spike; only the times of the file are read.
func TestMomentCreateFindsAChatSpike(t *testing.T) {
	withRecording(t, 300)
	t.Setenv("PATH", t.TempDir())
	var b strings.Builder
	b.WriteString("# a chat\n")
	for s := 0; s < 300; s += 3 {
		b.WriteString(strconv.Itoa(s) + "\tAlice: hi\n")
	}
	for k := 0; k < 40; k++ {
		b.WriteString("0:02:00\tBob: wow\n")
	}
	b.WriteString("bad line\n")
	chat := filepath.Join(t.TempDir(), "ep1.chat.txt")
	if err := os.WriteFile(chat, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	code, env := trady(t, "moment", "create", "ep1", "--chat", chat)
	d := dataOf(env)
	if code != 0 || d["selection"] != "found on the peaks of chat (no transcript, or no speech in it)" {
		t.Fatalf("exit %d: %v", code, env)
	}
	if got := strs(d["signals"]); !slices.Equal(got, []string{"chat"}) {
		t.Errorf("signals %v, want chat", got)
	}
	if got := strs(d["signal_notes"]); !slices.Equal(got, []string{"chat: 1 line of the file skipped: broken, or a time before the recording or past 48 hours"}) {
		t.Errorf("notes %q", got)
	}
	raw, _ := json.Marshal(d["moments"])
	var ms []inventory.Moment
	if err := json.Unmarshal(raw, &ms); err != nil {
		t.Fatal(err)
	}
	if _, ok := covering(ms, 120); !ok {
		t.Errorf("no moment spans the spike at 120 s: %+v", ms)
	}
	if strings.Contains(string(raw), "Alice") || strings.Contains(string(raw), "Bob") {
		t.Errorf("a name of the chat reached the result: %s", raw)
	}
}

// The text result shows each note on its own line, above the moments.
func TestMomentCreateTextShowsNotes(t *testing.T) {
	d := momentCreateData{Source: "ep1", Count: 1, Moments: []inventory.Moment{{ID: "abcdefgh1", Title: "Why", Score: 50}}, Selection: "scored from the transcript",
		signalsShown: signalsShown{SignalNotes: []string{"scene not used: x"}}}
	if got := d.Text(); !strings.Contains(got, "scored from the transcript\nscene not used: x\nID ") {
		t.Errorf("text %q", got)
	}
	d.dryRun = true
	if got := d.Text(); !strings.HasSuffix(got, "\nscene not used: x") {
		t.Errorf("dry run text %q", got)
	}
}

// The sidecar carries the moment's signals; a moment without them gives
// none.
func TestSidecarCarriesSignals(t *testing.T) {
	part := 0.5
	m := inventory.Moment{ID: "m1", Signals: []inventory.MomentSignal{{Signal: "words", Points: 12.5}, {Signal: "chat", Part: &part, Points: 10}}}
	b, err := sidecarJSON(inventory.Source{Name: "ep1"}, m, "/x/c.mp4", media.FrameOriginal, 0, 0, "off", media.DefaultStyle, "", false, "", nil, nil, nil, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"signals": [`) || !strings.Contains(string(b), `"signal": "chat",`) || !strings.Contains(string(b), `"part": 0.5,`) {
		t.Errorf("sidecar %s", b)
	}
	m.Signals = nil
	b, _ = sidecarJSON(inventory.Source{Name: "ep1"}, m, "/x/c.mp4", media.FrameOriginal, 0, 0, "off", media.DefaultStyle, "", false, "", nil, nil, nil, nil, false)
	if strings.Contains(string(b), "signals") {
		t.Errorf("sidecar without signals %s", b)
	}
}

func TestWordsNoteNamesTheSignals(t *testing.T) {
	parts := func(sigs ...media.Signal) map[media.Signal][]float64 {
		m := map[media.Signal][]float64{}
		for _, s := range sigs {
			m[s] = []float64{0}
		}
		return m
	}
	cases := []struct {
		lang string
		sig  media.Signals
		want string
	}{
		{"", media.Signals{}, "scored from the transcript"},
		{"en", media.Signals{Parts: parts()}, "scored from the transcript"},
		{"", media.Signals{Parts: parts(media.SignalScene, media.SignalLoudness, media.SignalChat)}, "scored from the transcript; also by loudness, chat and scene"},
		{"id", media.Signals{Parts: parts(media.SignalLoudness)}, "scored from the transcript, with the cue words for id; also by loudness"},
		{"de", media.Signals{Parts: parts(media.SignalScene)}, "scored from the transcript without cue words: Trady has cue words for en and id, not for de; also by scene"},
		{"en", media.Signals{NoWords: true, Parts: parts(media.SignalChat)}, "scored from the transcript's windows by chat, not by its words"},
		{"en", media.Signals{Parts: parts(media.SignalChat), Topics: []float64{0}}, "scored from the transcript; also by chat and topic"},
		{"en", media.Signals{NoWords: true, Parts: parts(), Topics: []float64{0}}, "scored from the transcript's windows by topic, not by its words"},
	}
	for _, c := range cases {
		if got := wordsNote(c.lang, c.sig); got != c.want {
			t.Errorf("%q %+v: got %q\nwant %q", c.lang, c.sig, got, c.want)
		}
	}
}

// --signals topic reads the saved transcript, runs no ffmpeg for it, and
// the saved moment names the topic; the dry run gives the same moments.
func TestMomentCreateOnTopics(t *testing.T) {
	ctx, src := withRecording(t, 100)
	log := fakeFFmpegSignals(t)
	bread := []string{"The bread needs flour and water.", "Mix the flour into a dough.", "The dough rests in a bowl.", "Bake the dough in the oven.", "The oven makes the bread crisp."}
	train := []string{"The train left the station early.", "A ticket for the train is cheap.", "The station sells no ticket.", "My seat on the train was wet.", "The station had no seat."}
	var segs []inventory.Segment
	for i, text := range slices.Concat(bread, bread, train, train) {
		segs = append(segs, inventory.Segment{StartSec: float64(i * 5), EndSec: float64(i*5 + 5), Text: text})
	}
	if _, err := inventory.SaveTranscript(ctx, src.ID, "test", "en", segs); err != nil {
		t.Fatal(err)
	}
	_, plan := trady(t, "moment", "create", "ep1", "--signals", "words,topic", "--dry-run")
	code, env := trady(t, "moment", "create", "ep1", "--signals", "words,topic")
	d := dataOf(env)
	if code != 0 || d["selection"] != "scored from the transcript; also by topic" || !slices.Equal(strs(d["signals"]), []string{"words", "topic"}) || d["signal_notes"] != nil {
		t.Fatalf("exit %d: %v", code, env)
	}
	ms, _ := inventory.ListMoments(ctx, src.ID)
	if len(ms) != 1 || ms[0].StartSec != 50 && ms[0].EndSec != 50 || len(ms[0].Signals) != 2 || ms[0].Signals[1].Signal != "topic" {
		t.Fatalf("saved %+v; want one moment with an edge at 50 s and the topic's points", ms)
	}
	planned := dataOf(plan)["moments"].([]any)[0].(map[string]any)
	if planned["start_sec"] != ms[0].StartSec || planned["end_sec"] != ms[0].EndSec {
		t.Errorf("the dry run planned %v, the run saved %+v", planned, ms[0])
	}
	if n := len(runsOf(t, log, "ebur128")) + len(runsOf(t, log, "scdet")); n != 0 {
		t.Errorf("%d signal runs of ffmpeg; want none", n)
	}
}

// Without a transcript, or in one that keeps to one topic, the topic is a
// note, not a failure.
func TestMomentCreateNotesNoTopic(t *testing.T) {
	_, _ = withFlatTranscript(t)
	t.Setenv("PATH", t.TempDir())
	code, env := trady(t, "moment", "create", "ep1", "--signals", "topic")
	want := []string{"topic not used: the words of the transcript show no change of topic", "no signal could be read, so the words score instead"}
	if d := dataOf(env); code != 0 || !slices.Equal(strs(d["signal_notes"]), want) || d["selection"] != "scored from the transcript" {
		t.Errorf("one topic: exit %d, %v", code, env)
	}
	if code, env := trady(t, "transcript", "remove", "ep1"); code != 0 {
		t.Fatalf("exit %d: %v", code, env)
	}
	code, env = trady(t, "moment", "create", "ep1", "--signals", "words,topic")
	want = []string{"topic not used: the recording has no transcript, or no speech in it"}
	if d := dataOf(env); code != 0 || !slices.Equal(strs(d["signal_notes"]), want) {
		t.Errorf("no transcript: exit %d, %v", code, env)
	}
}

// A scene run that prints no score is a note, never a scene signal of
// zeros.
func TestMomentCreateNotesASceneRunThatGaveNothing(t *testing.T) {
	_, _ = withFlatTranscript(t)
	fakeFFmpegSignals(t)
	t.Setenv("FAKE_QUIET", "1")
	code, env := trady(t, "moment", "create", "ep1", "--signals", "words,scene")
	d := dataOf(env)
	if code != 0 || !slices.Equal(strs(d["signal_notes"]), []string{"scene not used: ffmpeg gave no scene score for the recording"}) {
		t.Fatalf("exit %d, notes %q", code, strs(d["signal_notes"]))
	}
	if got := strs(d["signals"]); !slices.Equal(got, []string{"words"}) {
		t.Errorf("signals %v, want words", got)
	}
}

// Messages after the recording ends do not count, and a recording that
// claims to be very long gives a chat signal of at most 48 hours.
func TestChatSignalKeepsToTheRecording(t *testing.T) {
	counts := make([]float64, 501)
	counts[10], counts[500] = 3, 40
	parts, err := chatSignal(media.ChatCounts{PerSecond: counts}, 300)
	if err != nil || len(parts) != 300 || parts[10] == 0 {
		t.Fatalf("got %d seconds, %v at 10, %v; want 300 and the message at 10", len(parts), parts[min(10, len(parts)-1)], err)
	}
	late := make([]float64, 501)
	late[500] = 40
	if _, err := chatSignal(media.ChatCounts{PerSecond: late}, 300); err != errNoChat {
		t.Errorf("only a message after the end: %v, want errNoChat", err)
	}
	if parts, err := chatSignal(media.ChatCounts{PerSecond: counts}, 1e12); err != nil || len(parts) != 48*3600 {
		t.Errorf("a 1e12 s recording: %d seconds, %v; want 48 hours", len(parts), err)
	}
	if parts, err := chatSignal(media.ChatCounts{PerSecond: counts}, math.NaN()); err != nil || len(parts) != 501 {
		t.Errorf("a length that is not a number: %d seconds, %v; want the chat's own 501", len(parts), err)
	}
}
