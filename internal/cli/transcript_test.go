package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/sgnd/trady/internal/inventory"
	"github.com/sgnd/trady/internal/out"
)

// A missing program or model is a thing that is not there: exit 3 with its
// own code, and the hint names `trady doctor`, which prints the command.
func TestTranscriptCreateNamesWhatIsMissing(t *testing.T) {
	withRecording(t, 600)
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	t.Setenv("TRADY_WHISPER_MODEL", filepath.Join(t.TempDir(), "no-model.bin"))
	check := func(want, mentions string) {
		t.Helper()
		code, env := trady(t, "transcript", "create", "ep1")
		c, msg, hint := errorOf(env)
		if code != out.ExitNotFound || c != want || !strings.Contains(msg, mentions) || !strings.Contains(hint, "trady doctor") {
			t.Errorf("exit %d, %s %q %q; want exit 3 %s naming %s", code, c, msg, hint, want, mentions)
		}
	}
	check(codeEngineMissing, "ffmpeg")
	if runtime.GOOS == "windows" {
		t.Skip("shell script stand-ins")
	}
	for _, name := range []string{"ffmpeg", "ffprobe"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	check(codeEngineMissing, "whisper-cli")
	if err := os.WriteFile(filepath.Join(bin, "whisper-cli"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	check(codeModelMissing, "whisper model")
}

func TestTranscriptReadAndRemove(t *testing.T) {
	ctx, src := withRecording(t, 600)
	code, env := trady(t, "transcript", "read", "ep1")
	if c, _, hint := errorOf(env); code != out.ExitNotFound || c != codeTranscriptNotFound || !strings.Contains(hint, "trady transcript create ep1") {
		t.Errorf("read with none: exit %d %v", code, env)
	}
	if _, err := inventory.SaveTranscript(ctx, src.ID, "m", []inventory.Segment{{StartSec: 1, EndSec: 2, Text: "hello"}}); err != nil {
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
