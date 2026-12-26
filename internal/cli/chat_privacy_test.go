package cli

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/sgnd/trady/internal/inventory"
	"github.com/sgnd/trady/internal/out"
)

// chatMarker is in every name and message of the test chat, and in the
// chat file's name: none of it may reach an output, a record or a file.
const chatMarker = "Zq7ChatSecret"

// privateChat writes a text chat of a 300-second recording, a message
// every 3 seconds and a spike at 120 s, each line naming chatMarker, and
// one broken line that holds it too.
func privateChat(t *testing.T) string {
	t.Helper()
	var b strings.Builder
	for s := 0; s < 300; s += 3 {
		b.WriteString(strconv.Itoa(s) + "\t" + chatMarker + "Alice: hello " + chatMarker + "\n")
	}
	for k := 0; k < 40; k++ {
		b.WriteString("0:02:00\t" + chatMarker + "Bob: wow\n")
	}
	b.WriteString("not a time " + chatMarker + "\n")
	path := filepath.Join(t.TempDir(), chatMarker+".chat.txt")
	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// textOf runs trady with -o text and gives its stdout and stderr together.
func textOf(t *testing.T, args ...string) (int, string) {
	t.Helper()
	code, stdout, stderr := tradyText(t, args...)
	return code, stdout + stderr
}

// noMarker fails when what holds the chat marker.
func noMarker(t *testing.T, where string, what []byte) {
	t.Helper()
	if bytes.Contains(what, []byte(chatMarker)) {
		t.Errorf("%s holds the chat's names, text or file name: %s", where, what)
	}
}

// noMarkerUnder fails when a file under dir holds the chat marker in its
// name or its bytes.
func noMarkerUnder(t *testing.T, where, dir string) {
	t.Helper()
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		noMarker(t, where+" file name", []byte(path))
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		noMarker(t, where+" "+filepath.Base(path), b)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// The chat signal keeps only the per-second counts, and from them only
// each moment's chat part and points: no name, no text and not the chat
// file's path reaches the --dry-run or the result (JSON and text), the
// notes, the records in the store, the clip's sidecar, the run's log or a
// temporary file.
func TestChatTextReachesNoOutputRecordOrFile(t *testing.T) {
	ctx, src := withRecording(t, 300)
	t.Setenv("PATH", t.TempDir())
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	chat := privateChat(t)

	code, env := trady(t, "moment", "create", "ep1", "--chat", chat, "--dry-run")
	b, _ := json.Marshal(env)
	if code != 0 || !strings.Contains(string(b), `"signals":["chat"]`) {
		t.Fatalf("dry run: exit %d, %s", code, b)
	}
	noMarker(t, "the --dry-run result", b)
	code, text := textOf(t, "moment", "create", "ep1", "--chat", chat, "--dry-run")
	if code != 0 {
		t.Fatalf("dry run text: exit %d, %s", code, text)
	}
	noMarker(t, "the --dry-run text", []byte(text))

	code, text = textOf(t, "moment", "create", "ep1", "--chat", chat)
	if code != 0 || !strings.Contains(text, "chat: 1 lines of the file were skipped") {
		t.Fatalf("text: exit %d, %s", code, text)
	}
	noMarker(t, "the text result", []byte(text))
	code, env = trady(t, "moment", "create", "ep1", "--chat", chat)
	b, _ = json.Marshal(env)
	if code != 0 || len(strs(dataOf(env)["signal_notes"])) != 1 {
		t.Fatalf("json: exit %d, %s", code, b)
	}
	noMarker(t, "the -o json result", b)

	fakeFFmpegWithLibass(t)
	to := filepath.Join(t.TempDir(), "clips")
	if code, env := trady(t, "clip", "create", "ep1", "--to", to, "--captions", "off"); code != 0 {
		t.Fatalf("clip create: exit %d, %v", code, env)
	}
	sidecars, _ := filepath.Glob(filepath.Join(to, "*.json"))
	if len(sidecars) == 0 {
		t.Fatal("clip create wrote no sidecar")
	}
	for _, p := range sidecars {
		s, _ := os.ReadFile(p)
		if !strings.Contains(string(s), `"signal": "chat"`) {
			t.Errorf("sidecar %s has no chat signal: %s", filepath.Base(p), s)
		}
	}
	noMarkerUnder(t, "the clips folder", to)

	moments, _ := inventory.ListMoments(ctx, src.ID)
	sources, _ := inventory.ListSources(ctx)
	clips, _ := inventory.ListClips(ctx, src.ID)
	runs, _ := inventory.ListRuns(ctx)
	records, _ := json.Marshal([]any{moments, sources, clips, runs})
	if !strings.Contains(string(records), `"signal":"chat"`) {
		t.Fatalf("the moments have no chat signal: %s", records)
	}
	noMarker(t, "the records in the store", records)
	if strings.Contains(string(records), filepath.Dir(chat)) {
		t.Errorf("the records hold the chat file's folder %s", filepath.Dir(chat))
	}
	noMarkerUnder(t, "Trady's home (store, run logs)", os.Getenv("TRADY_HOME"))
	noMarkerUnder(t, "the temporary folder", tmp)
}

// CHAT_INVALID names the file and why, and never echoes a line of it.
func TestChatInvalidDoesNotEchoTheFile(t *testing.T) {
	withRecording(t, 300)
	path := filepath.Join(t.TempDir(), "chat.txt")
	body := "hello " + chatMarker + "\n" + `{"name": "` + chatMarker + `"}` + "\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	code, env := trady(t, "moment", "create", "ep1", "--chat", path)
	e, _ := env["error"].(map[string]any)
	b, _ := json.Marshal(env)
	if code != out.ExitUsage || e["code"] != codeChatInvalid {
		t.Fatalf("exit %d, %s; want CHAT_INVALID", code, b)
	}
	noMarker(t, "the CHAT_INVALID error", b)
	if _, text := textOf(t, "moment", "create", "ep1", "--chat", path); strings.Contains(text, chatMarker) {
		t.Errorf("the CHAT_INVALID text holds a line of the file: %s", text)
	}
}
