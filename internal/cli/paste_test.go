package cli

import (
	"fmt"
	"strings"
	"testing"

	"github.com/sgnd/trady/internal/inventory"
)

// shellWords splits a command line as sh, bash and zsh do for the plain
// forms help uses: spaces, '...' and "..." with \ before " $ ` and \. It
// refuses a character the shell would read as something else when it
// stands outside quotes, such as ? and * (file name patterns in zsh).
func shellWords(line string) ([]string, error) {
	var words []string
	var w strings.Builder
	in := false // inside a word
	for i := 0; i < len(line); i++ {
		ch := line[i]
		switch {
		case ch == ' ':
			if in {
				words = append(words, w.String())
				w.Reset()
				in = false
			}
		case ch == '\'':
			end := strings.IndexByte(line[i+1:], '\'')
			if end < 0 {
				return nil, fmt.Errorf("a ' is not closed")
			}
			w.WriteString(line[i+1 : i+1+end])
			i += end + 1
			in = true
		case ch == '\\' && strings.HasPrefix(line[i+1:], "'"): // between two words in single quotes
			i++
			w.WriteByte(line[i])
			in = true
		case ch == '"':
			i++
			for ; i < len(line) && line[i] != '"'; i++ {
				if line[i] == '\\' && i+1 < len(line) && strings.IndexByte("\"$`\\", line[i+1]) >= 0 {
					i++
				} else if line[i] == '$' || line[i] == '`' {
					return nil, fmt.Errorf("%q inside double quotes is expanded", line[i])
				}
				w.WriteByte(line[i])
			}
			if i >= len(line) {
				return nil, fmt.Errorf(`a " is not closed`)
			}
			in = true
		case strings.IndexByte("*?[]{}|&;<>()$`\\!#~", ch) >= 0:
			return nil, fmt.Errorf("%q outside quotes means something to the shell", ch)
		default:
			w.WriteByte(ch)
			in = true
		}
	}
	if in {
		words = append(words, w.String())
	}
	return words, nil
}

// pasted reads line as a person who pastes it would run it: the trady
// command it names and the words and flags that command gets.
func pasted(line string) (*command, []string, error) {
	words, err := shellWords(line)
	if err != nil {
		return nil, nil, err
	}
	if len(words) < 2 || words[0] != "trady" {
		return nil, nil, fmt.Errorf("does not start with trady and a command")
	}
	cmd, n := lookup(words[1:])
	if cmd == nil {
		return nil, nil, fmt.Errorf("names no command")
	}
	known := map[string]bool{"-h": false, "--help": false}
	for _, f := range cmd.Flags {
		known[f.Name] = f.Value != ""
	}
	pos, _, perr := parseArgs(cmd.Path, words[1+n:], known)
	if perr != nil {
		return nil, nil, perr
	}
	return cmd, pos, nil
}

// mostWords is how many words, flags left out, the usage lines of cmd
// take at most; -1 when one ends in "..." and takes any number.
func mostWords(cmd *command) int {
	most := 0
	for _, u := range cmd.Usage {
		f := strings.Fields(u)[1+len(strings.Fields(cmd.Path)):]
		n := 0
		for i := 0; i < len(f); i++ {
			t := strings.Trim(f[i], "[]")
			if strings.HasPrefix(t, "-") {
				if fl, ok := cmd.flag(t); ok && fl.Value != "" {
					i++
				}
				continue
			}
			if strings.HasSuffix(t, "...") {
				return -1
			}
			n++
		}
		most = max(most, n)
	}
	return most
}

// Every example in help runs as written when pasted into sh, bash or zsh:
// it names a command, its flags are known, and it gives no more words
// than a usage line takes.
func TestEveryHelpExampleRunsWhenPasted(t *testing.T) {
	for _, c := range commands {
		for _, e := range c.Examples {
			cmd, pos, err := pasted(e)
			switch {
			case err != nil:
				t.Errorf("%s: %q: %v", c.Path, e, err)
			case cmd != c:
				t.Errorf("%s: %q runs %s", c.Path, e, cmd.Path)
			case mostWords(c) >= 0 && len(pos) > mostWords(c):
				t.Errorf("%s: %q gives %d words, the usage takes %d", c.Path, e, len(pos), mostWords(c))
			}
		}
	}
}

// A next step that trady prints names the recording as one word, also
// when its name has a space, so it runs as written.
func TestPrintedNextStepsRunWhenPasted(t *testing.T) {
	ctx, _ := withRecording(t, 600)
	name := "my talk"
	src, err := inventory.AddSource(ctx, name, "/media/talk.mp4", inventory.Source{DurationSec: 600})
	if err != nil {
		t.Fatal(err)
	}
	_, show, _ := tradyText(t, "source", "show", name)
	added := sourceAddData{Count: 1, Sources: []inventory.Source{src}}.Text()
	for _, c := range []struct{ text, after, path string }{
		{show, "transcript: none: ", "transcript create"},
		{added, "next: ", "clip create"},
	} {
		i := strings.Index(c.text, c.after)
		if i < 0 {
			t.Fatalf("no %q in:\n%s", c.after, c.text)
		}
		line, _, _ := strings.Cut(c.text[i+len(c.after):], "\n")
		cmd, pos, err := pasted(line)
		if err != nil || cmd.Path != c.path || len(pos) != 1 || pos[0] != name {
			t.Errorf("%q: runs %v with %q (%v); want %s with %q", line, cmd, pos, err, c.path, name)
		}
	}
}
