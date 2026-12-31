package cli

import (
	"fmt"
	"strings"
	"testing"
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
