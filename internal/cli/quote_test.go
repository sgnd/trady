package cli

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sgnd/trady/internal/inventory"
)

// powerShellWords splits line as PowerShell does, for words that are plain
// or in single quotes.
func powerShellWords(line string) ([]string, error) {
	var words []string
	var w strings.Builder
	in, quoted := false, false
	r := []rune(line)
	single := func(c rune) bool { return strings.ContainsRune("'\u2018\u2019\u201a\u201b", c) }
	for i := 0; i < len(r); i++ {
		switch {
		case quoted && single(r[i]) && i+1 < len(r) && single(r[i+1]):
			i++
			w.WriteRune(r[i])
		case quoted && single(r[i]):
			quoted = false
		case quoted:
			w.WriteRune(r[i])
		case single(r[i]):
			in, quoted = true, true
		case r[i] == ' ':
			if in {
				words = append(words, w.String())
				w.Reset()
				in = false
			}
		case strings.ContainsRune("\"`$&|;<>(){}@#,%!*?[]", r[i]):
			return nil, fmt.Errorf("%q outside quotes means something to PowerShell", r[i])
		default:
			w.WriteRune(r[i])
			in = true
		}
	}
	if quoted {
		return nil, fmt.Errorf("a ' is not closed")
	}
	if in {
		words = append(words, w.String())
	}
	return words, nil
}

// pasteWords are the words a shell of goos reads from a pasted line.
func pasteWords(goos, line string) ([]string, error) {
	if goos == "windows" {
		return powerShellWords(line)
	}
	return shellWords(line)
}

func TestPasteQuote(t *testing.T) {
	for _, c := range []struct{ goos, in, want string }{ // want "": it cannot be written
		{"linux", "/home/me/.trady/models/m.bin", "/home/me/.trady/models/m.bin"},
		{"linux", "/home/me/my models/m.bin", `"/home/me/my models/m.bin"`},
		{"linux", `/tmp/a"b`, `"/tmp/a\"b"`},
		{"darwin", "/tmp/$HOME", `"/tmp/\$HOME"`},
		{"linux", "/tmp/a`id`", "\"/tmp/a\\`id\\`\""},
		{"linux", "ep\x1b[31m\x07", `"ep\e[31m\x07"`},
		{"linux", `ep1\`, `"ep1\\"`}, // a last \ would escape the closing quote
		{"linux", `a\b`, `"a\\b"`},
		{"linux", "it's $5!", `'it'\''s $5!'`},
		{"linux", "~me", `"~me"`},
		{"windows", `C:\Users\RUNNER~1\ep1.srt`, `C:\Users\RUNNER~1\ep1.srt`},
		{"windows", `C:\my talks\ep1.srt`, `'C:\my talks\ep1.srt'`},
		{"windows", "it's $(calc) `x` ;,", "'it''s $(calc) `x` ;,'"},
		{"windows", "a\u2019; calc \u2018b", "'a\u2019\u2019; calc \u2018\u2018b'"},
		{"windows", "~me", "'~me'"},
		{"windows", "a & calc", ""},
		{"windows", "a|b", ""},
		{"windows", "%PATH%", ""},
		{"windows", "a^b", ""},
		{"windows", `a"b`, ""},
		{"windows", "a\nb", ""},
		{"windows", `C:\my talks\`, ""},
	} {
		got, ok := pasteQuote(c.goos, c.in)
		if got != c.want || ok != (c.want != "") {
			t.Errorf("%s: %q is %s (%v), want %s", c.goos, c.in, got, ok, c.want)
			continue
		}
		if !ok {
			if w := quoteOr(c.goos, c.in, fileWord); w != "FILE" {
				t.Errorf("%s: %q prints as %s, want FILE", c.goos, c.in, w)
			}
			continue
		}
		words, err := pasteWords(c.goos, "trady "+got+" --x")
		if strings.Contains(c.in, "\x1b") {
			continue // shown as text on purpose, so it is another word
		}
		if err != nil || len(words) != 3 || words[1] != c.in {
			t.Errorf("%s: %s reads back as %q (%v), want %q", c.goos, got, words, err, c.in)
		}
	}
}

// pasteFor makes Trady print commands for the shells of goos.
func pasteFor(t *testing.T, goos string) {
	t.Helper()
	old := pasteGOOS
	pasteGOOS = goos
	t.Cleanup(func() { pasteGOOS = old })
}

// Where a command has a placeholder, the answer says apart from it which
// name or file it stands for; where the name is written, it says nothing more.
func TestPlaceholdersNameWhatTheyStandFor(t *testing.T) {
	pasteFor(t, "windows")
	for _, c := range []struct{ got, want string }{
		{nameNote("rock & roll"), ` (NAME is "rock & roll")`},
		{nameNote("a\nb\x1b"), ` (NAME is "a\nb\e")`},
		{fileNote(`C:\50%.bin`), ` (FILE is "C:\50%.bin")`},
		{nameNote("my talk"), ""},
		{fileNote(`C:\my talks\a.srt`), ""},
	} {
		if c.got != c.want {
			t.Errorf("note %q, want %q", c.got, c.want)
		}
	}
	ctx, _ := withRecording(t, 600)
	if _, err := inventory.AddSource(ctx, "rock & roll", "/media/r.mp4", inventory.Source{DurationSec: 600}); err != nil {
		t.Fatal(err)
	}
	_, env := trady(t, "transcript", "read", "rock & roll")
	if _, _, hint := errorOf(env); hint != "make one with `trady transcript create NAME` (NAME is \"rock & roll\")" {
		t.Errorf("hint %q", hint)
	}
	// a file: the name rock & roll is taken, so the hint has the path
	file := filepath.Join(t.TempDir(), "rock & roll.mp4")
	writeFile(t, file, "x")
	_, env = trady(t, "source", "add", "rock & roll", file)
	if _, _, hint := errorOf(env); !strings.Contains(hint, "source add NAME FILE`") || !strings.Contains(hint, `(FILE is "`+file+`")`) {
		t.Errorf("hint %q", hint)
	}
}
