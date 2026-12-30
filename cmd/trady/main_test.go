package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

// envelope is the part of the JSON output the tests check.
type envelope struct {
	OK    bool            `json:"ok"`
	Data  json.RawMessage `json:"data"`
	Error *struct {
		Code string `json:"code"`
	} `json:"error"`
}

// buildBinary compiles trady once into a temp folder.
func buildBinary(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "trady")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	cmd := exec.Command("go", "build", "-o", bin, ".")
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, b)
	}
	return bin
}

type runner struct {
	t    *testing.T
	bin  string
	home string
	pass string
	path string // PATH for trady; none: the test's own
}

func (r runner) run(args ...string) (envelope, int) {
	r.t.Helper()
	cmd := exec.Command(r.bin, append(args, "-o", "json")...)
	cmd.Env = append(os.Environ(), "TRADY_HOME="+r.home, "TRADY_VAULT_PASS="+r.pass, "TRADY_AGENT=1")
	if r.path != "" {
		cmd.Env = append(cmd.Env, "PATH="+r.path)
	}
	b, err := cmd.Output()
	code := 0
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		code = ee.ExitCode()
	} else if err != nil {
		r.t.Fatalf("%v: %v", args, err)
	}
	var e envelope
	if err := json.Unmarshal(b, &e); err != nil {
		r.t.Fatalf("%v: bad JSON %q: %v", args, b, err)
	}
	return e, code
}

func (r runner) ok(args ...string) envelope {
	r.t.Helper()
	e, code := r.run(args...)
	if !e.OK || code != 0 {
		r.t.Fatalf("%v: want ok, got exit %d, error %+v", args, code, e.Error)
	}
	return e
}

func (r runner) fail(wantCode string, wantExit int, args ...string) {
	r.t.Helper()
	e, code := r.run(args...)
	if e.OK || e.Error == nil || e.Error.Code != wantCode || code != wantExit {
		r.t.Fatalf("%v: want %s exit %d, got exit %d, error %+v", args, wantCode, wantExit, code, e.Error)
	}
}

// stubProbePath is PATH with an ffprobe in front that reads every file as
// a recording with sound, 60 s long, so a test's stand-in file is added as
// one; ffmpeg stays the machine's own, so a cut of that file still fails.
func stubProbePath(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	name, body := "ffprobe", "#!/bin/sh\necho '"+probeJSON+"'\n"
	if runtime.GOOS == "windows" {
		name, body = "ffprobe.bat", "@echo "+probeJSON+"\r\n"
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir + string(os.PathListSeparator) + os.Getenv("PATH")
}

const probeJSON = `{"format":{"duration":"60"},"streams":[{"codec_type":"audio","codec_name":"aac"}]}`

func count(t *testing.T, e envelope) int {
	t.Helper()
	var d struct {
		Count int `json:"count"`
	}
	if err := json.Unmarshal(e.Data, &d); err != nil {
		t.Fatal(err)
	}
	return d.Count
}

func TestEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the binary")
	}
	home := t.TempDir()
	r := runner{t: t, bin: buildBinary(t), home: home, pass: "4f1c9a0e7b2d58c3a6e09f1b7d4c2a8e5b0f3d6c9a1e4b7d0c3f6a9e2b5d8c1f", path: stubProbePath(t)}
	media := filepath.Join(home, "ep.mp4")
	if err := os.WriteFile(media, []byte("not really a video"), 0o600); err != nil {
		t.Fatal(err)
	}

	r.ok("version")
	r.ok("doctor")
	r.ok("schema")

	// empty lists are [] in JSON, never null
	e := r.ok("source", "list")
	var sl struct {
		Sources []any `json:"sources"`
	}
	if err := json.Unmarshal(e.Data, &sl); err != nil || sl.Sources == nil {
		t.Fatalf("source list: want [], got %s", e.Data)
	}

	r.ok("source", "add", "ep1", media)
	r.fail("SOURCE_EXISTS", 8, "source", "add", "ep1", media)
	r.fail("FILE_NOT_FOUND", 3, "source", "add", "ep9", filepath.Join(home, "missing.mp4"))
	// The machine's own ffprobe reads the same file and finds no video or
	// audio in it, so trady refuses it and adds nothing.
	if _, err := exec.LookPath("ffprobe"); err == nil {
		own := r
		own.path = ""
		own.fail("FILE_UNSUPPORTED", 2, "source", "add", "ep8", media)
	}
	r.ok("source", "show", "ep1")

	// The file is not a video, so no clip renders. With ffmpeg the run
	// starts in a worker process, the cut fails and the run says so
	// (RENDER_FAILED, exit 1); without ffmpeg nothing starts (ENGINE_MISSING,
	// exit 3).
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		r.fail("ENGINE_MISSING", 3, "clip", "create", "ep1", "--to", filepath.Join(home, "out"))
		if n := count(t, r.ok("status")); n != 0 {
			t.Fatalf("status: %d runs, want none", n)
		}
	} else {
		r.fail("RENDER_FAILED", 1, "clip", "create", "ep1", "--to", filepath.Join(home, "out"))
		if e := r.ok("status"); !bytes.Contains(e.Data, []byte(`"status":"failed"`)) || !bytes.Contains(e.Data, []byte("0 of ")) {
			t.Fatalf("status after a run with no clip: %s", e.Data)
		}
		if n := count(t, r.ok("moment", "list", "ep1")); n == 0 {
			t.Fatal("moment list: want at least one moment")
		}
		if n := count(t, r.ok("clip", "list", "ep1")); n == 0 {
			t.Fatal("clip list: want at least one clip")
		}
		// --wait 0 returns at once and the worker goes on; --attach finds how
		// it ended. The second run cuts the same moments instead of adding more.
		before := count(t, r.ok("moment", "list", "ep1"))
		e, code := r.run("clip", "create", "ep1", "--to", filepath.Join(home, "out"), "--wait", "0")
		var d struct {
			Run string `json:"run"`
		}
		if err := json.Unmarshal(e.Data, &d); err != nil || len(d.Run) != 52 || (code != 7 && code != 1) {
			t.Fatalf("--wait 0: exit %d, %s", code, e.Data)
		}
		r.fail("RENDER_FAILED", 1, "clip", "create", "ep1", "--attach", d.Run, "--wait", "30s")
		if after := count(t, r.ok("moment", "list", "ep1")); after != before {
			t.Fatalf("second run: %d moments, want %d", after, before)
		}
	}
	r.ok("list")

	r.ok("moment", "add", "ep1", "--start", "1", "--end", "10")
	r.ok("moment", "remove", "ep1", "--picked")

	// removing a recording removes its moments and clips
	r.ok("source", "remove", "ep1")
	r.fail("SOURCE_NOT_FOUND", 3, "moment", "list", "ep1")
	r.ok("source", "add", "ep1", media)
	if n := count(t, r.ok("moment", "list", "ep1")); n != 0 {
		t.Fatalf("moment list after remove and add: want 0, got %d", n)
	}

	r.ok("source", "remove", "ep1")
	r.fail("SOURCE_NOT_FOUND", 3, "source", "remove", "ep1")

	// removed commands are unknown, with no alias
	for _, old := range [][]string{{"project", "list"}, {"job", "list"}, {"secret", "list"}, {"guide"}, {"help"}, {"nosuchcommand"}, {"source", "rm", "ep1"}} {
		r.fail("USAGE", 2, old...)
	}

	// argument checks
	r.fail("USAGE", 2, "source", "list", "extra")
	r.fail("USAGE", 2, "source", "add")
	r.fail("USAGE", 2, "source", "add", media, "--name", "x")
	r.fail("USAGE", 2, "source", "add", media, "--bogus")
	r.fail("USAGE", 2, "source", "show", "a", "b")
	r.fail("USAGE", 2, "version", "extra")
	r.fail("USAGE", 2, "doctor", "--bogus")
	r.fail("USAGE", 2, "list", "extra")
	r.fail("USAGE", 2, "list", "-o", "yaml")
	r.ok("source", "add", media)
	r.fail("TRANSCRIPT_NOT_FOUND", 3, "transcript", "read", "ep")
}

// A passphrase a person made up is refused for a new store.
func TestMadeUpPassphrase(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the binary")
	}
	home := t.TempDir()
	r := runner{t: t, bin: buildBinary(t), home: home, pass: "a-test-passphrase-long-enough"}
	media := filepath.Join(home, "ep.mp4")
	if err := os.WriteFile(media, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.fail("STORE_PASSPHRASE_INVALID", 2, "source", "add", media)
}
