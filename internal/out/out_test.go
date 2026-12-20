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
	p.Truncated(2)
	p.Print(map[string]int{"count": 2})
	var e Envelope
	if err := json.Unmarshal(b.Bytes(), &e); err != nil || !e.Meta.Truncated {
		t.Fatalf("meta.truncated not set: %s %v", b.String(), err)
	}

	b.Reset()
	var errb bytes.Buffer
	p = &Printer{Out: &b, Err: &errb, Format: "text"}
	p.Reset("source list")
	p.Truncated(2)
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
	if !strings.Contains(errb.String(), "USAGE: bad arg") || !strings.Contains(errb.String(), "hint:") {
		t.Fatalf("usage text: %q", errb.String())
	}
}
