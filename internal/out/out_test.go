package out

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestParseOutputFlag(t *testing.T) {
	cases := []struct {
		in   []string
		rest []string
		fmt  string
	}{
		{[]string{"list"}, []string{"list"}, "auto"},
		{[]string{"list", "-o", "json"}, []string{"list"}, "json"},
		{[]string{"-o=text", "list"}, []string{"list"}, "text"},
		{[]string{"list", "--output=json"}, []string{"list"}, "json"},
		{[]string{"list", "--output", "text", "x"}, []string{"list", "x"}, "text"},
	}
	for _, c := range cases {
		rest, f, err := ParseOutputFlag(c.in)
		if err != nil || !reflect.DeepEqual(rest, c.rest) || f != c.fmt {
			t.Errorf("%v: got %v %q %v, want %v %q", c.in, rest, f, err, c.rest, c.fmt)
		}
	}
}

// -o is the output format and nothing else: a format trady does not have,
// or -o with no value, is a usage error instead of a silent fall back.
func TestParseOutputFlagRefusesUnknownFormats(t *testing.T) {
	for _, in := range [][]string{
		{"list", "-o", "yaml"},
		{"list", "-o"},
		{"list", "--output="},
		{"list", "-o=xml"},
	} {
		_, _, err := ParseOutputFlag(in)
		if err == nil || err.Exit != ExitUsage {
			t.Errorf("%v: got %v, want a usage error", in, err)
		}
	}
}

// The exit codes are komando's: an agent that knows one knows the other.
// Exits 4 and 5 are komando's for servers; trady has none.
func TestExitCodesAreKomandos(t *testing.T) {
	want := map[int]int{ExitOK: 0, ExitError: 1, ExitUsage: 2, ExitNotFound: 3, ExitPolicy: 6, ExitTimeout: 7, ExitConflict: 8}
	for got, w := range want {
		if got != w {
			t.Errorf("exit constant %d, want %d", got, w)
		}
	}
	var listed []int
	for _, e := range ExitCodes {
		if e.Meaning == "" {
			t.Errorf("exit %d has no meaning", e.Exit)
		}
		listed = append(listed, e.Exit)
	}
	if !reflect.DeepEqual(listed, []int{0, 1, 2, 3, 6, 7, 8}) {
		t.Errorf("ExitCodes lists %v, want 0 1 2 3 6 7 8", listed)
	}
}

// A list cut at --limit says so: meta.truncated in JSON, a note on stderr
// in text, so neither reader takes the first N for all.
func TestTruncatedListSaysSo(t *testing.T) {
	var b bytes.Buffer
	p := &Printer{Out: &b, Format: "json"}
	p.Reset("source list")
	p.Truncated(2, "first")
	p.Print(map[string]int{"count": 2})
	var e Envelope
	if err := json.Unmarshal(b.Bytes(), &e); err != nil || !e.Meta.Truncated {
		t.Fatalf("meta.truncated not set: %s %v", b.String(), err)
	}

	b.Reset()
	var errb bytes.Buffer
	p = &Printer{Out: &b, Err: &errb, Format: "text"}
	p.Reset("source list")
	p.Truncated(2, "first")
	p.Print("two rows")
	if !strings.Contains(errb.String(), "showing the first 2; --limit 0 shows all") || strings.Contains(b.String(), "--limit") {
		t.Fatalf("text note: stdout %q, stderr %q", b.String(), errb.String())
	}

	b.Reset()
	p = &Printer{Out: &b, Format: "json"}
	p.Reset("source list")
	p.Print(map[string]int{"count": 2})
	if strings.Contains(b.String(), "truncated") {
		t.Fatalf("a whole list says truncated: %s", b.String())
	}
}

func TestPrintJSON(t *testing.T) {
	var b bytes.Buffer
	p := &Printer{Out: &b, Format: "json", Version: "v1"}
	p.Reset("demo")
	p.Print(map[string]int{"n": 1})
	var e Envelope
	if err := json.Unmarshal(b.Bytes(), &e); err != nil {
		t.Fatal(err)
	}
	if !e.OK || e.Command != "demo" || e.Meta.Contract != Contract || e.Meta.Version != "v1" {
		t.Fatalf("bad envelope: %+v", e)
	}
}

func TestFail(t *testing.T) {
	var b bytes.Buffer
	p := &Printer{Out: &b, Format: "json"}
	if code := p.Fail(errors.New("boom")); code != ExitError {
		t.Fatalf("plain error: exit %d", code)
	}
	if !strings.Contains(b.String(), `"code":"ERROR"`) {
		t.Fatalf("plain error: %s", b.String())
	}

	var errb bytes.Buffer
	p = &Printer{Out: &b, Err: &errb, Format: "text"}
	if code := p.Fail(Usage("bad %s", "arg")); code != ExitUsage {
		t.Fatalf("usage: exit %d", code)
	}
	if want := "Error: bad arg\nHint: " + UsageHint + "\n(code USAGE, exit 2)\n"; errb.String() != want {
		t.Fatalf("usage text: %q, want %q", errb.String(), want)
	}
}

// As text a failure reads as komando's does: what happened, the next step,
// then the code to look up. A stop for safety is no error: it says
// Stopped and that nothing was changed, once.
func TestFailTextShape(t *testing.T) {
	for _, c := range []struct {
		err  error
		want string
	}{
		{errors.New("boom"), "Error: boom\nHint: " + ErrorHint + "\n(code ERROR, exit 1)\n"},
		{Errf(ExitNotFound, "SOURCE_NOT_FOUND", "", "no recording named %q", "ep1"), "Error: no recording named \"ep1\"\n(code SOURCE_NOT_FOUND, exit 3)\n"},
		{Errf(ExitPolicy, "CONFIRM_REQUIRED", "ask", "it needs a yes"), "Stopped: it needs a yes; nothing was changed\nHint: ask\n(code CONFIRM_REQUIRED, exit 6)\n"},
		{Errf(ExitPolicy, "NEEDS_PERSON", "ask", "it needs a person; nothing was changed"), "Stopped: it needs a person; nothing was changed\nHint: ask\n(code NEEDS_PERSON, exit 6)\n"},
	} {
		var b bytes.Buffer
		p := &Printer{Out: &b, Err: &b, Format: "text"}
		p.Fail(c.err)
		if b.String() != c.want {
			t.Errorf("got  %q\nwant %q", b.String(), c.want)
		}
	}
}

// A failure can carry data: a run that is still going says how to come
// back to it. JSON has both; text prints the data and then the error.
func TestFailWithData(t *testing.T) {
	var b, e bytes.Buffer
	p := &Printer{Out: &b, Err: &e, Format: "json"}
	p.Reset("clip create")
	code := p.FailData(Errf(ExitTimeout, "RUN_WAIT_TIMEOUT", "attach", "still running"), map[string]any{"run": "abc", "next_from": 7})
	var env struct {
		OK    bool           `json:"ok"`
		Data  map[string]any `json:"data"`
		Error *Error         `json:"error"`
	}
	if err := json.Unmarshal(b.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if code != ExitTimeout || env.OK || env.Error == nil || env.Error.Code != "RUN_WAIT_TIMEOUT" || env.Data["run"] != "abc" {
		t.Fatalf("exit %d, %s", code, b.String())
	}
	b.Reset()
	p.Format = "text"
	p.FailData(Errf(ExitTimeout, "RUN_WAIT_TIMEOUT", "attach", "still running"), textData("run abc"))
	if b.String() != "run abc\n" || !strings.HasPrefix(e.String(), "Error: still running\nHint: attach\n(code RUN_WAIT_TIMEOUT, exit 7)\n") {
		t.Fatalf("text: %q %q", b.String(), e.String())
	}
}

type textData string

func (d textData) Text() string { return string(d) }

// A dry run says so in the envelope's meta.
func TestDryRunMeta(t *testing.T) {
	var b bytes.Buffer
	p := &Printer{Out: &b, Err: &b, Format: "json"}
	p.Reset("source add")
	p.DryRun()
	p.Print(textData("would add"))
	if !strings.Contains(b.String(), `"dry_run":true`) {
		t.Fatalf("no dry_run in meta: %s", b.String())
	}
	b.Reset()
	p.Reset("source add")
	p.Print(textData("added"))
	if strings.Contains(b.String(), "dry_run") {
		t.Fatalf("dry_run kept after Reset: %s", b.String())
	}
}

// CallerIsAgent treats every komando agent signal as an agent, whatever the
// variable's value, and a plain terminal session as a person.
func TestCallerIsAgent(t *testing.T) {
	cases := []struct {
		name     string
		env      map[string]string
		terminal bool
		agent    bool
	}{
		{"plain terminal", map[string]string{"TERM": "xterm"}, true, false},
		{"no terminal", nil, false, true},
		{"TRADY_AGENT=1", map[string]string{"TRADY_AGENT": "1"}, true, true},
		{"TRADY_AGENT=0", map[string]string{"TRADY_AGENT": "0"}, true, false},
		{"CLAUDECODE", map[string]string{"CLAUDECODE": "1"}, true, true},
		{"CLAUDECODE=0", map[string]string{"CLAUDECODE": "0"}, true, true},
		{"CLAUDECODE empty", map[string]string{"CLAUDECODE": ""}, true, true},
		{"CLAUDE_CODE_ENTRYPOINT", map[string]string{"CLAUDE_CODE_ENTRYPOINT": "cli"}, true, true},
		{"GEMINI_CLI", map[string]string{"GEMINI_CLI": "1"}, true, true},
		{"CODEX_SANDBOX", map[string]string{"CODEX_SANDBOX": "seatbelt"}, true, true},
		{"CODEX_THREAD_ID", map[string]string{"CODEX_THREAD_ID": "t1"}, true, true},
		{"CURSOR_AGENT", map[string]string{"CURSOR_AGENT": "1"}, true, true},
		{"AI_AGENT", map[string]string{"AI_AGENT": "x"}, true, true},
		{"KOMANDO_AGENT", map[string]string{"KOMANDO_AGENT": "1"}, true, true},
		{"KOMANDO_SSH_GATE", map[string]string{"KOMANDO_SSH_GATE": "deploy-key"}, true, true},
		{"ssh from this computer", map[string]string{"SSH_CONNECTION": "127.0.0.1 50000 127.0.0.1 22"}, true, true},
		{"ssh from this computer, IPv6", map[string]string{"SSH_CONNECTION": "::1 50000 ::1 22"}, true, true},
		{"ssh from another computer", map[string]string{"SSH_CONNECTION": "203.0.113.5 50000 192.0.2.1 22"}, true, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			lookup := func(k string) (string, bool) { v, ok := c.env[k]; return v, ok }
			if got := CallerIsAgent(lookup, c.terminal); got != c.agent {
				t.Errorf("CallerIsAgent = %v, want %v", got, c.agent)
			}
		})
	}
}

// A person is counted only when stdin and stderr are both terminals.
func TestBothTerminals(t *testing.T) {
	const stdin, stderr = 0, 2
	cases := []struct {
		name      string
		terminals map[int]bool
		want      bool
	}{
		{"both", map[int]bool{stdin: true, stderr: true}, true},
		{"stdin only", map[int]bool{stdin: true}, false},
		{"stderr only", map[int]bool{stderr: true}, false},
		{"neither", nil, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := bothTerminals(func(fd int) bool { return c.terminals[fd] }, stdin, stderr); got != c.want {
				t.Errorf("bothTerminals = %v, want %v", got, c.want)
			}
		})
	}
}

// fromThisComputer reads the ssh client address as text: loopback forms
// are this computer, a remote address or junk is not.
func TestFromThisComputer(t *testing.T) {
	cases := []struct {
		env  map[string]string
		want bool
	}{
		{map[string]string{"SSH_CONNECTION": "127.0.0.1 50000 127.0.0.1 22"}, true},
		{map[string]string{"SSH_CONNECTION": "127.1.2.3 50000 127.0.0.1 22"}, true},
		{map[string]string{"SSH_CONNECTION": "::1 50000 ::1 22"}, true},
		{map[string]string{"SSH_CONNECTION": "::ffff:127.0.0.1 50000 ::1 22"}, true},
		{map[string]string{"SSH_CONNECTION": "localhost 50000 localhost 22"}, true},
		{map[string]string{"SSH_CLIENT": "127.0.0.1 50000 22"}, true},
		{map[string]string{"SSH_CONNECTION": "203.0.113.5 50000 192.0.2.1 22"}, false},
		{map[string]string{"SSH_CLIENT": "2001:db8::1 50000 22"}, false},
		{map[string]string{"SSH_CONNECTION": "127.0.0 50000 127.0.0.1 22"}, false},
		{map[string]string{"SSH_CONNECTION": "127.0.0.x 50000 127.0.0.1 22"}, false},
		{map[string]string{"SSH_CONNECTION": "1127.0.0.1 50000 127.0.0.1 22"}, false},
		{map[string]string{"SSH_CONNECTION": ""}, false},
		{nil, false},
	}
	for _, c := range cases {
		lookup := func(k string) (string, bool) { v, ok := c.env[k]; return v, ok }
		if got := fromThisComputer(lookup); got != c.want {
			t.Errorf("%v: fromThisComputer = %v, want %v", c.env, got, c.want)
		}
	}
}

// An error without a code of its own keeps a path in it on one line.
func TestPlainErrorStaysOnOneLine(t *testing.T) {
	var b bytes.Buffer
	p := &Printer{Out: &b, Format: "json"}
	p.Fail(errors.New("open /media/a\nb: permission denied"))
	var e Envelope
	if err := json.Unmarshal(b.Bytes(), &e); err != nil || e.Error == nil || e.Error.Message != `open /media/a\nb: permission denied` {
		t.Errorf("%s (%v)", b.String(), err)
	}
}
