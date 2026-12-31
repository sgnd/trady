package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/sgnd/trady/internal/inventory"
	"github.com/sgnd/trady/internal/out"
)

// besideTalk adds a recording "my talk" at "talk.mp4" in a new folder with
// these files in it.
func besideTalk(t *testing.T, files map[string]string) string {
	t.Helper()
	withRecording(t, 600)
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "talk.mp4"), "x")
	for name, body := range files {
		writeFile(t, filepath.Join(dir, name), body)
	}
	if _, err := inventory.AddSource(context.Background(), "my talk", filepath.Join(dir, "talk.mp4"), inventory.Source{DurationSec: 600}); err != nil {
		t.Fatal(err)
	}
	return dir
}

const (
	savedInfoJSON = `{"id":"x","title":"A \u001b[2Jtalk\nabout","uploader":"Someone","upload_date":"20261201","duration":600,"language":null,
"chapters":[{"start_time":0,"end_time":60,"title":"Intro"},{"start_time":90,"end_time":60,"title":"backward"}],
"heatmap":[{"start_time":0,"end_time":6,"value":0.2},{"start_time":6,"end_time":12,"value":1},{"start_time":12,"end_time":18,"value":0.5},{"start_time":18,"end_time":24,"value":7}],
"formats":[{"url":"https://cdn.test/SECRETMARK"}],"description":"SECRETMARK"}`
	savedChatJSON = `{"replayChatItemAction":{"actions":[{"addChatItemAction":{"item":{"liveChatTextMessageRenderer":{"message":{"runs":[{"text":"SECRETMARK"}]},"authorName":{"simpleText":"SECRETMARK"}}}}}],"videoOffsetTimeMsec":"5000"}}` + "\n"
	savedVTT      = "WEBVTT\n\n00:01.000 --> 00:02.000\nhalo\n"
)

func TestSourceRead(t *testing.T) {
	dir := besideTalk(t, map[string]string{
		"talk.info.json": savedInfoJSON, "talk.id-orig.vtt": savedVTT, "talk.srt": talkSRT, "talk.live_chat.json": savedChatJSON,
		"talk.xx.srt": "nothing here", "talk.part2.en.vtt": savedVTT, "other.en.vtt": savedVTT, "talk.jpg": "x",
	})
	before := homeFiles(t)
	code, env := trady(t, "source", "read", "my talk")
	if code != 0 {
		t.Fatal(env)
	}
	raw, _ := json.Marshal(env)
	if strings.Contains(string(raw), "SECRETMARK") {
		t.Errorf("the result holds text Trady does not read out: %s", raw)
	}
	d := dataOf(env)
	info, _ := d["info"].(map[string]any)
	if info["title"] != "A [2Jtalk about" || info["uploader"] != "Someone" ||
		!reflect.DeepEqual(info["chapters"], []any{map[string]any{"start_sec": 0.0, "end_sec": 60.0, "title": "Intro"}}) {
		t.Errorf("info %v", info)
	}
	if r, _ := info["most_replayed"].([]any); len(r) != 3 || r[0].(map[string]any)["start_sec"] != 6.0 || r[1].(map[string]any)["start_sec"] != 12.0 {
		t.Errorf("most replayed %v", info["most_replayed"])
	}
	subs, _ := d["subtitles"].([]any)
	if len(subs) != 2 {
		t.Fatalf("subtitles %v", subs)
	}
	chat, _ := d["chat"].(map[string]any)
	if chat["messages"] != 1.0 {
		t.Errorf("chat %v", chat)
	}
	notes, _ := d["notes"].([]any)
	if len(notes) != 1 || !strings.Contains(notes[0].(string), "talk.xx.srt not used: it has no cue") {
		t.Errorf("notes %v", notes)
	}
	if !reflect.DeepEqual(before, homeFiles(t)) {
		t.Error("source read changed the store")
	}
	if d["has_transcript"] != false {
		t.Errorf("has_transcript %v", d["has_transcript"])
	}
	// each next step runs as printed
	first := subs[0].(map[string]any)
	if first["language"] != "id-orig" || first["cue_count"] != 1.0 || !strings.HasSuffix(first["next"].(string), " --language id") {
		t.Errorf("subtitles %v", first)
	}
	for _, n := range []any{first["next"], subs[1].(map[string]any)["next"], chat["next"]} {
		words, err := pasteWords(runtime.GOOS, n.(string))
		if err != nil {
			t.Fatal(err)
		}
		if code, env := trady(t, words[1:]...); code != 0 {
			t.Errorf("%s: exit %d, %v", n, code, env)
		}
	}
	code, text, _ := tradyText(t, "source", "read", "my talk")
	for _, want := range []string{"title: A [2Jtalk about", "chapter 0.0 to 60.0 s: Intro", "most replayed 6.0 to 12.0 s: 1.00", "(id-orig, vtt, 1 cue)", "(1 message)", "the recording has a transcript: an import takes its place", filepath.Join(dir, "talk.srt")} {
		if code != 0 || !strings.Contains(text, want) {
			t.Errorf("exit %d, no %q in:\n%s", code, want, text)
		}
	}
}

func TestSourceReadBrokenAndMissing(t *testing.T) {
	dir := besideTalk(t, map[string]string{"talk.info.json": `{"title":`, "talk.live_chat.json": "{}\n"})
	code, env := trady(t, "source", "read", "my talk")
	d := dataOf(env)
	if notes, _ := d["notes"].([]any); code != 0 || len(notes) != 2 || d["info"] != nil || d["chat"] != nil {
		t.Errorf("broken files: exit %d, %v", code, env)
	}
	for _, f := range []string{"talk.info.json", "talk.live_chat.json"} {
		if err := os.Remove(filepath.Join(dir, f)); err != nil {
			t.Fatal(err)
		}
	}
	// a link beside the recording is not followed
	secret := filepath.Join(t.TempDir(), "far.vtt")
	writeFile(t, secret, savedVTT)
	_ = os.Symlink(secret, filepath.Join(dir, "talk.en.vtt")) // Windows may not allow it
	code, text, _ := tradyText(t, "source", "read", "my talk")
	if code != 0 || !strings.HasPrefix(text, "no info file, subtitles or live chat") {
		t.Errorf("nothing beside it: exit %d, %q", code, text)
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	code, env = trady(t, "source", "read", "my talk")
	if c, _, _ := errorOf(env); code != out.ExitNotFound || c != codeFileNotFound {
		t.Errorf("folder gone: exit %d, %v", code, env)
	}
}

// The subtitles Trady exported beside the recording are its own transcript,
// so source read does not offer them for an import.
func TestSourceReadLeavesOutTradysExport(t *testing.T) {
	dir := besideTalk(t, map[string]string{"talk.en.srt": talkSRT})
	if code, env := trady(t, "transcript", "import", "my talk", "--from", filepath.Join(dir, "talk.en.srt")); code != 0 {
		t.Fatal(env)
	}
	if code, env := trady(t, "transcript", "export", "my talk", "--to", filepath.Join(dir, "talk.srt")); code != 0 {
		t.Fatal(env)
	}
	code, env := trady(t, "source", "read", "my talk")
	d := dataOf(env)
	subs, _ := d["subtitles"].([]any)
	if code != 0 || d["has_transcript"] != true || len(subs) != 1 || subs[0].(map[string]any)["file"] != filepath.Join(dir, "talk.en.srt") {
		t.Errorf("exit %d, %v", code, d)
	}
	// one that a person changed since is theirs, so it is read
	writeFile(t, filepath.Join(dir, "talk.srt"), strings.Replace(readFile(t, filepath.Join(dir, "talk.srt")), "Nobody", "Noone!", 1))
	_, env = trady(t, "source", "read", "my talk")
	if subs, _ := dataOf(env)["subtitles"].([]any); len(subs) != 2 {
		t.Errorf("after a change: %v", subs)
	}
}

// At most 100 subtitle files are read, the ones Trady cannot use too.
func TestSourceReadLimitsTheFilesItReads(t *testing.T) {
	files := map[string]string{"talk.zz.srt": talkSRT} // the last by name
	for i := range maxSavedSubtitles + 1 {
		files[fmt.Sprintf("talk.a%03d.srt", i)] = "nothing"
	}
	besideTalk(t, files)
	code, env := trady(t, "source", "read", "my talk")
	notes, _ := dataOf(env)["notes"].([]any)
	subs, _ := dataOf(env)["subtitles"].([]any)
	if code != 0 || len(subs) != 0 || len(notes) != maxSavedSubtitles+1 || !strings.Contains(notes[maxSavedSubtitles].(string), "the others were not read") {
		t.Errorf("exit %d, %d subtitles, %d notes, last %v", code, len(subs), len(notes), notes[len(notes)-1])
	}
}
