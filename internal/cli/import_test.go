package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/sgnd/trady/internal/inventory"
	"github.com/sgnd/trady/internal/out"
)

const talkSRT = "1\n00:00:00,000 --> 00:00:09,000\nWhy is this the biggest mistake?\n\n2\n00:00:09,000 --> 00:00:30,000\n<i>Nobody</i> asked the users.\n\n3\n00:00:31,000 --> 00:00:33,000\n[Music]\n"

func subtitleFile(t *testing.T, name, body string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), name)
	writeFile(t, file, body)
	return file
}

func TestTranscriptImport(t *testing.T) {
	ctx, src := withRecording(t, 600)
	file := subtitleFile(t, "ep1.srt", talkSRT)
	code, env := trady(t, "transcript", "import", "ep1", "--from", file, "--language", "en")
	d := dataOf(env)
	if code != 0 || d["segment_count"] != 2.0 || d["word_count"] != 0.0 || d["skipped_count"] != 1.0 || d["format"] != "srt" ||
		d["file"] != file || d["replaced"] != false || !strings.Contains(d["note"].(string), "no word times") {
		t.Fatalf("import: exit %d, %v", code, env)
	}
	tr, err := inventory.GetTranscript(ctx, src.ID)
	if err != nil || tr.Imported != "srt" || tr.Model != "" || tr.Language != "en" || len(tr.Segments) != 2 ||
		tr.Segments[1].Text != "Nobody asked the users." || tr.Segments[1].Words != nil {
		t.Fatalf("saved %+v, %v", tr, err)
	}
	// again, from a .vtt: it takes the place of the first
	file = subtitleFile(t, "ep1.vtt", "WEBVTT\n\n00:01.000 --> 00:02.000\nhalo\n")
	code, text, _ := tradyText(t, "transcript", "import", "ep1", "--from", file)
	for _, want := range []string{"(vtt, 1 segment), in place of the one it had", "no word times", "English cue words", "next: trady moment create ep1"} {
		if code != 0 || !strings.Contains(text, want) {
			t.Errorf("exit %d, no %q in:\n%s", code, want, text)
		}
	}
	if tr, _ = inventory.GetTranscript(ctx, src.ID); tr.Imported != "vtt" || len(tr.Segments) != 1 || tr.Language != "" {
		t.Errorf("after the second import: %+v", tr)
	}
}

func TestTranscriptImportRefuses(t *testing.T) {
	ctx, src := withRecording(t, 600)
	good := subtitleFile(t, "ep1.srt", talkSRT)
	bad := subtitleFile(t, lineBreakName("bad", "name.srt"), "MARKERTEXT no cues here\n")
	for _, c := range []struct {
		args []string
		exit int
		code string
	}{
		{[]string{"ep1"}, out.ExitUsage, codeUsage},
		{[]string{"ep1", "--from", good, "--language", "klingon"}, out.ExitUsage, codeUsage},
		{[]string{"ep1", "--from", good, "--language", "auto"}, out.ExitUsage, codeUsage},
		{[]string{"nosuch", "--from", good}, out.ExitNotFound, codeSourceNotFound},
		{[]string{"ep1", "--from", good + ".none"}, out.ExitNotFound, codeFileNotFound},
		{[]string{"ep1", "--from", t.TempDir()}, out.ExitNotFound, codeFileNotFound},
		{[]string{"ep1", "--from", bad}, out.ExitUsage, codeSubtitleInvalid},
	} {
		code, env := trady(t, append([]string{"transcript", "import"}, c.args...)...)
		got, msg, _ := errorOf(env)
		if code != c.exit || got != c.code || strings.Contains(msg, "MARKERTEXT") || strings.Contains(msg, "\n") {
			t.Errorf("%q: exit %d, %s %q; want %d %s", c.args, code, got, msg, c.exit, c.code)
		}
	}
	if _, err := inventory.GetTranscript(ctx, src.ID); !isNotFound(err) {
		t.Errorf("a refused import left a transcript: %v", err)
	}
}

// Clips of an imported transcript get one caption line per segment and no
// teaser, and the result says why for both.
func TestClipCreateFromAnImportedTranscript(t *testing.T) {
	_, src := withRecording(t, 600)
	fakeFFmpegWithLibass(t)
	if code, env := trady(t, "transcript", "import", "ep1", "--from", subtitleFile(t, "ep1.srt", talkSRT)); code != 0 {
		t.Fatal(env)
	}
	pickWindow(t, src, 0, 30)
	code, env := trady(t, "clip", "create", "ep1", "--to", t.TempDir(), "--teaser", "on")
	r := resultOf(env)
	captions, _ := r["captions"].(string)
	teaser, _ := r["teaser_note"].(string)
	if code != 0 || !strings.Contains(captions, "one line per segment") || !strings.Contains(captions, "no word times") || strings.Contains(captions, "word by word") ||
		!strings.Contains(teaser, "1 of 1 clips have no teaser") {
		t.Errorf("exit %d, captions %q, teaser_note %q", code, captions, teaser)
	}
}
