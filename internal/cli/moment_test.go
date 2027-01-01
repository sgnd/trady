package cli

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/sgnd/trady/internal/inventory"
	"github.com/sgnd/trady/internal/media"
	"github.com/sgnd/trady/internal/out"
)

func TestMomentAddPicksAndRemovePickedClears(t *testing.T) {
	ctx, src := withRecording(t, 600)

	code, env := trady(t, "moment", "add", "ep1", "--start", "30", "--end", "62.5", "--title", "Why the plan failed")
	if code != 0 || dataOf(env)["next"] != "trady clip create ep1" {
		t.Fatalf("exit %d: %v", code, env)
	}
	ms, _ := inventory.ListMoments(ctx, src.ID)
	if len(ms) != 1 || !ms[0].Picked || ms[0].StartSec != 30 || ms[0].EndSec != 62.5 || ms[0].Title != "Why the plan failed" {
		t.Fatalf("moments %+v", ms)
	}

	code, env = trady(t, "moment", "list", "ep1")
	if code != 0 || dataOf(env)["count"] != 1.0 {
		t.Errorf("list: exit %d %v", code, env)
	}

	if code, env := trady(t, "moment", "remove", "ep1", "--picked"); code != 0 || dataOf(env)["removed_count"] != 1.0 {
		t.Fatalf("remove --picked: exit %d %v", code, env)
	}
	if ms, _ := inventory.ListMoments(ctx, src.ID); len(ms) != 0 {
		t.Errorf("after --picked: %+v", ms)
	}
}

func TestMomentAddRefusesBadInput(t *testing.T) {
	withRecording(t, 600)
	cases := []struct {
		name string
		args []string
		exit int
		code string
	}{
		{"no range", []string{"add", "ep1"}, out.ExitUsage, codeUsage},
		{"only start", []string{"add", "ep1", "--start", "5"}, out.ExitUsage, codeUsage},
		{"not a number", []string{"add", "ep1", "--start", "abc", "--end", "40"}, out.ExitUsage, codeUsage},
		{"too short", []string{"add", "ep1", "--start", "10", "--end", "11"}, out.ExitUsage, codeUsage},
		{"past the end", []string{"add", "ep1", "--start", "590", "--end", "640"}, out.ExitUsage, codeUsage},
		{"a removed flag", []string{"add", "ep1", "--clear"}, out.ExitUsage, codeUsage},
		{"no such recording", []string{"add", "nope", "--start", "10", "--end", "40"}, out.ExitNotFound, codeSourceNotFound},
	}
	for _, c := range cases {
		code, env := trady(t, append([]string{"moment"}, c.args...)...)
		if got, _, _ := errorOf(env); code != c.exit || got != c.code {
			t.Errorf("%s: exit %d, error %v", c.name, code, env["error"])
		}
	}
}

func TestMomentAddRefusesOverlapAndTooMany(t *testing.T) {
	ctx, src := withRecording(t, 3000)
	asAgent(t, false) // a person: removing all the picks at the end needs no --yes
	add := func(start, end string) (int, string) {
		code, env := trady(t, "moment", "add", "ep1", "--start", start, "--end", end)
		c, _, _ := errorOf(env)
		return code, c
	}
	if code, _ := add("100", "130"); code != 0 {
		t.Fatalf("first pick: exit %d", code)
	}
	for name, w := range map[string][2]string{
		"the same window": {"100", "130"},
		"inside":          {"105", "125"},
		"overlapping":     {"120", "150"},
	} {
		if code, c := add(w[0], w[1]); code != out.ExitUsage || c != codeUsage {
			t.Errorf("%s: exit %d, code %q, want exit %d USAGE", name, code, c, out.ExitUsage)
		}
	}
	if code, _ := add("130", "160"); code != 0 {
		t.Errorf("a window that only touches the first: exit %d", code)
	}
	if ms, _ := inventory.ListMoments(ctx, src.ID); len(ms) != 2 {
		t.Fatalf("%d picks stored, want 2", len(ms))
	}

	for i := 2; i < media.MaxMoments; i++ {
		start := 200 + 100*i
		if code, _ := add(strconv.Itoa(start), strconv.Itoa(start+30)); code != 0 {
			t.Fatalf("pick %d: exit %d", i+1, code)
		}
	}
	if code, c := add("2000", "2030"); code != out.ExitUsage || c != codeUsage {
		t.Errorf("pick %d: exit %d, code %q, want exit %d USAGE", media.MaxMoments+1, code, c, out.ExitUsage)
	}
	if ms, _ := inventory.ListMoments(ctx, src.ID); len(ms) != media.MaxMoments {
		t.Errorf("%d picks stored, want %d", len(ms), media.MaxMoments)
	}
	if code, _ := trady(t, "moment", "remove", "ep1", "--picked"); code != 0 {
		t.Fatalf("remove --picked: exit %d", code)
	}
	if code, _ := add("100", "130"); code != 0 {
		t.Errorf("after remove --picked: exit %d", code)
	}
}

func TestMomentAddRefusesControlCharactersInTitle(t *testing.T) {
	ctx, src := withRecording(t, 600)
	for name, title := range map[string]string{
		"escape":          "a\x1b[2Jb",
		"bell":            "a\x07b",
		"newline inside":  "a\nb",
		"tab inside":      "a\tb",
		"delete":          "a\x7fb",
		"C1 control code": "a\u009bb",
	} {
		code, env := trady(t, "moment", "add", "ep1", "--start", "30", "--end", "60", "--title", title)
		if c, _, _ := errorOf(env); code != out.ExitUsage || c != codeUsage {
			t.Errorf("%s: exit %d, error %v", name, code, env["error"])
		}
	}
	if ms, _ := inventory.ListMoments(ctx, src.ID); len(ms) != 0 {
		t.Errorf("a refused title was stored: %+v", ms)
	}
	if code, _ := trady(t, "moment", "add", "ep1", "--start", "30", "--end", "60", "--title", "Ünïcode, fine"); code != 0 {
		t.Errorf("a plain title with accents was refused: exit %d", code)
	}
}

func TestMomentListTextShowsStoredTitlesSafely(t *testing.T) {
	ctx, src := withRecording(t, 600)
	if _, err := inventory.AddMoment(ctx, inventory.Moment{SourceID: src.ID, Title: "x\x1b[31mred\x07", Category: "picked", StartSec: 30, EndSec: 60, Picked: true}); err != nil {
		t.Fatal(err)
	}
	code, got, _ := tradyText(t, "moment", "list", "ep1")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	if strings.ContainsAny(got, "\x1b\x07") {
		t.Errorf("control characters reached the terminal text: %q", got)
	}
	if !strings.Contains(got, `x\e[31mred\x07`) {
		t.Errorf("the title is not shown as visible text: %q", got)
	}
}

// moment create scores the transcript, replaces the scored moments of the
// last scoring and keeps the picks.
func TestMomentCreateKeepsPicks(t *testing.T) {
	ctx, src := withRecording(t, 600)
	if _, err := inventory.AddMoment(ctx, inventory.Moment{SourceID: src.ID, Title: "old score", StartSec: 0, EndSec: 30}); err != nil {
		t.Fatal(err)
	}
	if _, err := inventory.AddMoment(ctx, inventory.Moment{SourceID: src.ID, Title: "mine", StartSec: 100, EndSec: 140, Picked: true}); err != nil {
		t.Fatal(err)
	}
	code, env := trady(t, "moment", "create", "ep1")
	d := dataOf(env)
	if code != 0 || d["picked_count"] != 1.0 || d["count"].(float64) < 1 {
		t.Fatalf("exit %d, %v", code, env)
	}
	ms, _ := inventory.ListMoments(ctx, src.ID)
	titles := ""
	for _, m := range ms {
		titles += m.Title + ";"
	}
	if !strings.Contains(titles, "mine;") || strings.Contains(titles, "old score") {
		t.Errorf("moments after moment create: %s", titles)
	}
}

func TestMomentRemoveOneOrAll(t *testing.T) {
	ctx, src := withRecording(t, 600)
	a, _ := inventory.AddMoment(ctx, inventory.Moment{SourceID: src.ID, Title: "a", StartSec: 0, EndSec: 30})
	if _, err := inventory.AddMoment(ctx, inventory.Moment{SourceID: src.ID, Title: "b", StartSec: 60, EndSec: 90, Picked: true}); err != nil {
		t.Fatal(err)
	}
	if code, env := trady(t, "moment", "remove", "ep1", a.ID[:7]); code != out.ExitNotFound {
		t.Errorf("an ID shorter than lists print: exit %d %v", code, env)
	}
	if code, env := trady(t, "moment", "remove", "ep1", "nope0000"); code != out.ExitNotFound {
		t.Errorf("no such moment: exit %d %v", code, env)
	} else if c, _, hint := errorOf(env); c != codeMomentNotFound || !strings.Contains(hint, "trady moment list ep1") {
		t.Errorf("no such moment: %s, %q", c, hint)
	}
	if code, env := trady(t, "moment", "remove", "ep1", a.ID[:8]); code != 0 {
		t.Fatalf("remove by the short ID: exit %d %v", code, env)
	}
	if ms, _ := inventory.ListMoments(ctx, src.ID); len(ms) != 1 || ms[0].Title != "b" {
		t.Fatalf("after removing a: %+v", ms)
	}
	for _, bad := range [][]string{
		{"moment", "remove", "ep1"},
		{"moment", "remove", "ep1", "--picked", "--all"},
		{"moment", "remove", "ep1", "x", "--all"},
	} {
		if code, _ := trady(t, bad...); code != out.ExitUsage {
			t.Errorf("%v: exit %d, want a usage error", bad, code)
		}
	}
	if code, env := trady(t, "moment", "remove", "ep1", "--all"); code != 0 || dataOf(env)["removed_count"] != 1.0 {
		t.Fatalf("--all: exit %d %v", code, env)
	}
	if ms, _ := inventory.ListMoments(ctx, src.ID); len(ms) != 0 {
		t.Errorf("after --all: %+v", ms)
	}
}

// asAgent makes the rest of the test run as an AI agent (agent true) or as
// a person.
func asAgent(t *testing.T, agent bool) {
	t.Helper()
	oldAgent, oldSignal := isAgent, hasAgentSignal
	isAgent, hasAgentSignal = func() bool { return agent }, func() bool { return agent }
	t.Cleanup(func() { isAgent, hasAgentSignal = oldAgent, oldSignal })
}

// atTerminal runs the real caller check with stdin and stderr as terminals and no
// agent variable set: a person, until a test sets one.
func atTerminal(t *testing.T) { t.Helper(); realCaller(t, true) }

// piped runs the real caller check with stdin or stderr not a terminal and
// no agent variable set: a person running a script, until a test sets one.
func piped(t *testing.T) { t.Helper(); realCaller(t, false) }

func realCaller(t *testing.T, terminal bool) {
	t.Helper()
	noAgentVariables(t)
	t.Setenv("SSH_CONNECTION", "")
	t.Setenv("SSH_CLIENT", "")
	oldTerminal, oldAgent, oldSignal := personTerminal, isAgent, hasAgentSignal
	personTerminal = func() bool { return terminal }
	isAgent, hasAgentSignal = callerIsAgent, func() bool { return out.AgentSignal(os.LookupEnv) }
	t.Cleanup(func() { personTerminal, isAgent, hasAgentSignal = oldTerminal, oldAgent, oldSignal })
}

// addMoments adds n moments of src, 60 s apart, picked or scored.
func addMoments(t *testing.T, src inventory.Source, n int, picked bool) {
	t.Helper()
	for i := range n {
		start := float64(i * 60)
		if _, err := inventory.AddMoment(context.Background(), inventory.Moment{SourceID: src.ID, Title: "m" + strconv.Itoa(i),
			StartSec: start, EndSec: start + 30, Picked: picked}); err != nil {
			t.Fatal(err)
		}
	}
}

// An agent that removes more than 3 moments at once stops with
// CONFIRM_REQUIRED, exit 6, and nothing goes; with --yes, given after the
// person agreed, they go. 3 or fewer need no --yes.
func TestMomentRemoveManyNeedsYesFromAnAgent(t *testing.T) {
	for _, flag := range []string{"--all", "--picked"} {
		t.Run(flag, func(t *testing.T) {
			ctx, src := withRecording(t, 600)
			asAgent(t, true)
			addMoments(t, src, 4, true)

			code, env := trady(t, "moment", "remove", "ep1", flag)
			c, msg, hint := errorOf(env)
			if code != out.ExitPolicy || c != codeConfirmRequired || !strings.Contains(msg, "4 moments") ||
				!strings.Contains(hint, "--yes") || !strings.Contains(hint, "trady moment list ep1") || !strings.Contains(hint, "--dry-run") {
				t.Fatalf("4 moments, no --yes: exit %d, %s %q %q", code, c, msg, hint)
			}
			if ms, _ := inventory.ListMoments(ctx, src.ID); len(ms) != 4 {
				t.Fatalf("a refused remove removed moments: %d left", len(ms))
			}

			if code, env := trady(t, "moment", "remove", "ep1", flag, "--yes"); code != 0 || dataOf(env)["removed_count"] != 4.0 {
				t.Fatalf("with --yes: exit %d %v", code, env)
			}
			if ms, _ := inventory.ListMoments(ctx, src.ID); len(ms) != 0 {
				t.Errorf("after --yes: %d moments left", len(ms))
			}

			addMoments(t, src, 3, true)
			if code, env := trady(t, "moment", "remove", "ep1", flag); code != 0 || dataOf(env)["removed_count"] != 3.0 {
				t.Errorf("3 moments: exit %d %v", code, env)
			}
		})
	}
}

// --all counts every moment, picks and scored ones together; --picked
// counts only the picks.
func TestMomentRemoveCountsWhatGoes(t *testing.T) {
	_, src := withRecording(t, 600)
	asAgent(t, true)
	addMoments(t, src, 2, true)
	addMoments(t, src, 2, false)
	if code, _ := trady(t, "moment", "remove", "ep1", "--picked"); code != 0 {
		t.Errorf("--picked of 2 picks among 4 moments: exit %d", code)
	}
	addMoments(t, src, 2, true)
	if code, env := trady(t, "moment", "remove", "ep1", "--all"); code != out.ExitPolicy {
		t.Errorf("--all of 4 moments: exit %d %v", code, env)
	}
}

// A person is not asked: --all removes every moment without --yes.
func TestMomentRemoveManyByAPerson(t *testing.T) {
	ctx, src := withRecording(t, 600)
	asAgent(t, false)
	addMoments(t, src, 5, false)
	if code, env := trady(t, "moment", "remove", "ep1", "--all"); code != 0 || dataOf(env)["removed_count"] != 5.0 {
		t.Fatalf("a person's --all: exit %d %v", code, env)
	}
	if ms, _ := inventory.ListMoments(ctx, src.ID); len(ms) != 0 {
		t.Errorf("after --all: %d moments left", len(ms))
	}
}

func TestPickedMomentsReplaceScoring(t *testing.T) {
	ctx, src := withRecording(t, 600)
	segs := []inventory.Segment{{StartSec: 0, EndSec: 30, Text: "Honestly, why is this the biggest mistake?"}, {StartSec: 30, EndSec: 60, Text: "Because nobody checks the first step."}}

	got, how, err := chooseMoments(ctx, src, segs, "", false)
	if err != nil || len(got) == 0 || how == "" || got[0].Picked {
		t.Fatalf("without picks: %+v %q %v", got, how, err)
	}
	again, how, err := chooseMoments(ctx, src, segs, "", false)
	if err != nil || len(again) != len(got) || again[0].ID != got[0].ID || !strings.Contains(how, "earlier scoring") {
		t.Fatalf("a second run does not reuse the saved moments: %+v %q %v", again, how, err)
	}
	if _, err := inventory.AddMoment(ctx, inventory.Moment{SourceID: src.ID, Title: "mine", StartSec: 100, EndSec: 140, Picked: true}); err != nil {
		t.Fatal(err)
	}
	got, how, err = chooseMoments(ctx, src, segs, "", true)
	if err != nil || len(got) != 1 || got[0].Title != "mine" || !got[0].Picked {
		t.Fatalf("with a pick: %+v %v", got, err)
	}
	if want := "picked with `trady moment add`"; how != want {
		t.Errorf("selection note %q, want %q", how, want)
	}
}

func TestCaptionsNoteSaysHow(t *testing.T) {
	words := []inventory.Segment{{Text: "hi", Words: []inventory.Word{{Text: "hi", EndSec: 1}}}}
	lines := []inventory.Segment{{Text: "hi"}}
	cases := []struct {
		mode string
		segs []inventory.Segment
		want string
	}{
		{captionsBurn, words, "burned in word by word, from the saved transcript (1 segment)"},
		{captionsBurn, lines, "burned in one line per segment, from the saved transcript (1 segment); the transcript has no word times; `trady transcript create` makes one that has"},
		{captionsFile, words, "saved as an .srt beside each clip, from the saved transcript (1 segment)"},
		{captionsOff, words, "off: --captions off"},
		{captionsBurn, nil, "off: from the saved transcript"},
	}
	for _, c := range cases {
		if got := captionsNote(c.mode, "from the saved transcript", c.segs); got != c.want {
			t.Errorf("%s: %q, want %q", c.mode, got, c.want)
		}
	}
}

// The fallback note tells a recording without a transcript from one whose
// speech holds no window to score.
func TestScoredNoteSaysWhyItFellBack(t *testing.T) {
	src := inventory.Source{ID: "s", DurationSec: 600}
	if _, how := scored(context.Background(), src, nil, "", media.Signals{}); how != "evenly spaced windows, not analysed, so no score (no transcript, or no speech in it)" {
		t.Errorf("no transcript: note %q", how)
	}
	speech := []inventory.Segment{{StartSec: 0, EndSec: 30, Text: "and then we talked"}}
	if _, how := scored(context.Background(), src, speech, "", media.Signals{}); how != "evenly spaced windows, not analysed, so no score (no 15 to 60 s span of the transcript ends on a sentence end)" {
		t.Errorf("speech without a full stop: note %q", how)
	}
	flat := media.Signals{Parts: map[media.Signal][]float64{media.SignalLoudness: make([]float64, 600), media.SignalScene: make([]float64, 600)}}
	if _, how := scored(context.Background(), src, nil, "", flat); how != "evenly spaced windows, not analysed, so no score (no transcript, or no speech in it; no peak in loudness and scene)" {
		t.Errorf("signals with no peak: note %q", how)
	}
}

// Moments are scored with the cue words of the transcript's language, and
// the selection note says so; English and a transcript without a language
// read as before.
func TestMomentCreateScoresInTheTranscriptsLanguage(t *testing.T) {
	ctx, src := withRecording(t, 600)
	segs := []inventory.Segment{
		{StartSec: 0, EndSec: 10, Text: "Jujur saja, rahasianya sangat sederhana."},
		{StartSec: 10, EndSec: 20, Text: "Langkah pertama itu kunci yang paling penting."},
	}
	cases := map[string]string{
		"":   "scored from the transcript",
		"en": "scored from the transcript",
		"id": "scored from the transcript, with the cue words for id",
		"de": "scored from the transcript without cue words: Trady has cue words for en and id, not for de",
	}
	scores := map[string]float64{}
	for lang, want := range cases {
		if _, err := inventory.SaveTranscript(ctx, src.ID, "test", lang, segs); err != nil {
			t.Fatal(err)
		}
		code, env := trady(t, "moment", "create", "ep1")
		d := dataOf(env)
		ms, _ := d["moments"].([]any)
		if code != 0 || d["selection"] != want || len(ms) != 1 {
			t.Errorf("%q: exit %d, selection %q, %d moments; want %q and one moment", lang, code, d["selection"], len(ms), want)
			continue
		}
		scores[lang], _ = ms[0].(map[string]any)["score"].(float64)
	}
	if scores["id"] <= scores["de"] || scores["en"] != scores["de"] || scores[""] != scores["en"] {
		t.Errorf("scores %v; want id above de, and en, de and no language alike on Indonesian speech", scores)
	}
}

// Removing moments removes their clip records and leaves the clip files on
// disk, and the text says so: it never claims the clips went.
func TestMomentRemoveSaysClipFilesStay(t *testing.T) {
	ctx, src := withRecording(t, 600)
	file := filepath.Join(t.TempDir(), "clip.mp4")
	writeFile(t, file, "")
	for _, args := range [][]string{{"moment", "remove", "ep1", "ITEM"}, {"moment", "remove", "ep1", "--all"}} {
		m, err := inventory.AddMoment(ctx, inventory.Moment{SourceID: src.ID, Title: "a", StartSec: 0, EndSec: 30})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := inventory.AddClip(ctx, inventory.Clip{SourceID: src.ID, MomentID: m.ID, Path: file, Status: "rendered"}); err != nil {
			t.Fatal(err)
		}
		if args[3] == "ITEM" {
			args[3] = shortID(m.ID)
		}
		code, stdout, _ := tradyText(t, args...)
		if code != 0 || !strings.Contains(stdout, "clip records; files on disk stay") || strings.Contains(stdout, "with their clips") || strings.Contains(stdout, "with its clips") {
			t.Errorf("%v: exit %d, %q", args, code, stdout)
		}
		if clips, _ := inventory.ListClips(ctx, src.ID); len(clips) != 0 {
			t.Errorf("%v: clip records left %+v", args, clips)
		}
		if _, err := os.Stat(file); err != nil {
			t.Errorf("%v: the clip file went: %v", args, err)
		}
	}
}

// A window that nothing analysed lists "-" for its score and "none" for
// its category, never a number that reads as a ranking.
func TestMomentListShowsNoScoreForBlindWindows(t *testing.T) {
	d := momentListData{Count: 1, Moments: []inventory.Moment{{ID: "abcdefgh1", Title: "Moment 1", Category: media.NoCategory, StartSec: 0, EndSec: 45}}}
	fields := strings.Fields(strings.Split(d.Text(), "\n")[1])
	if len(fields) < 3 || fields[1] != "-" || fields[2] != "none" {
		t.Errorf("row %q", fields)
	}
}

// moment create run again over the same windows keeps their IDs and their
// clip records, so the clip files Trady cut stay its own and a later
// `clip create --overwrite` may replace them. A pick's clip record stays.
func TestMomentCreateAgainKeepsIDsAndClipRecords(t *testing.T) {
	ctx, src := withRecording(t, 600) // no transcript: the same even windows each time
	pick, err := inventory.AddMoment(ctx, inventory.Moment{SourceID: src.ID, Title: "mine", StartSec: 50, EndSec: 60, Picked: true})
	if err != nil {
		t.Fatal(err)
	}
	ids := func(env map[string]any) []string {
		var out []string
		ms, _ := dataOf(env)["moments"].([]any)
		for _, m := range ms {
			out = append(out, m.(map[string]any)["id"].(string))
		}
		return out
	}
	code, env := trady(t, "moment", "create", "ep1")
	first := ids(env)
	if code != 0 || len(first) == 0 {
		t.Fatalf("exit %d, %v", code, env)
	}
	for _, id := range []string{first[0], pick.ID} {
		if _, err := inventory.AddClip(ctx, inventory.Clip{SourceID: src.ID, MomentID: id, Path: "/clips/" + id + ".mp4", Status: "rendered"}); err != nil {
			t.Fatal(err)
		}
	}
	code, env = trady(t, "moment", "create", "ep1", "--dry-run")
	if code != 0 || dataOf(env)["clip_records_dropped"] != nil {
		t.Errorf("--dry-run: exit %d, %v", code, env)
	}
	code, env = trady(t, "moment", "create", "ep1")
	if again := ids(env); code != 0 || !slices.Equal(again, first) || dataOf(env)["clip_records_dropped"] != nil {
		t.Errorf("second moment create: exit %d, IDs %v, want %v; %v", code, again, first, env)
	}
	if clips, _ := inventory.ListClips(ctx, src.ID); len(clips) != 2 {
		t.Errorf("clip records after moment create: %+v", clips)
	}
}

// A dry run of moment create counts the scored moments it would remove
// and the clip records that would go with them, and changes nothing; the
// real run then removes exactly those.
func TestMomentCreateDryRunCountsWhatWouldGo(t *testing.T) {
	ctx, src := withRecording(t, 600) // no transcript: even windows, none at 7 to 17 s
	old, err := inventory.AddMoment(ctx, inventory.Moment{SourceID: src.ID, Title: "old", StartSec: 7, EndSec: 17, Score: 40})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := inventory.AddClip(ctx, inventory.Clip{SourceID: src.ID, MomentID: old.ID, Path: "/clips/old.mp4", Status: "rendered"}); err != nil {
		t.Fatal(err)
	}
	code, env := trady(t, "moment", "create", "ep1", "--dry-run")
	if d := dataOf(env); code != 0 || d["replaced"] != float64(1) || d["clip_records_dropped"] != float64(1) {
		t.Errorf("--dry-run: exit %d, replaced %v, clip_records_dropped %v; want 1 and 1", code, d["replaced"], d["clip_records_dropped"])
	}
	moments, _ := inventory.ListMoments(ctx, src.ID)
	clips, _ := inventory.ListClips(ctx, src.ID)
	if len(moments) != 1 || moments[0].ID != old.ID || len(clips) != 1 {
		t.Fatalf("--dry-run changed the store: %+v, %+v", moments, clips)
	}
	code, env = trady(t, "moment", "create", "ep1")
	if code != 0 || dataOf(env)["clip_records_dropped"] != float64(1) {
		t.Errorf("moment create: exit %d, %v", code, env)
	}
	if clips, _ := inventory.ListClips(ctx, src.ID); len(clips) != 0 {
		t.Errorf("the clip record of the removed moment stays: %+v", clips)
	}
}

// The text of moment create names dropped clip records only when there
// are some, and the dry run agrees "is" or "are" with how many it removes.
func TestMomentCreateTextCounts(t *testing.T) {
	base := momentCreateData{Source: "ep1", Count: 1, Selection: "scored from the transcript"}
	if got := base.Text(); strings.Contains(got, "removed") || strings.Contains(got, "picked moment") {
		t.Errorf("no dropped clips and no picked moments, but: %s", got)
	}
	two := base
	two.ClipsDropped = 2
	if got := two.Text(); !strings.Contains(got, "removed 2 clip records of moments not made again") {
		t.Errorf("two dropped clips: %s", got)
	}
	one := base
	one.dryRun, one.Replaced = true, 1
	if got := one.Text(); !strings.Contains(got, "1 scored moment that is not made again") {
		t.Errorf("dry run, one replaced: %s", got)
	}
	many := base
	many.dryRun, many.Replaced = true, 3
	if got := many.Text(); !strings.Contains(got, "3 scored moments that are not made again") {
		t.Errorf("dry run, three replaced: %s", got)
	}
}

// A recording too short for a moment gets no moment, and moment create
// says why; it once printed `trady moment create ` without a name.
func TestMomentCreateOfATooShortRecordingSaysSo(t *testing.T) {
	withRecording(t, 3)
	for _, more := range [][]string{nil, {"--dry-run"}} {
		args := append([]string{"moment", "create", "ep1"}, more...)
		code, stdout, _ := tradyText(t, args...)
		if code != 0 || !strings.Contains(stdout, "shorter than 5 seconds") || strings.Contains(stdout, "trady moment create") {
			t.Errorf("%v: exit %d:\n%s", args, code, stdout)
		}
		_, env := trady(t, args...)
		if d := dataOf(env); d["count"] != 0.0 || !strings.Contains(d["selection"].(string), "shorter than 5 seconds") {
			t.Errorf("%v: %v", args, d)
		}
	}
}
