package cli

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/term"

	"github.com/sgnd/trady/internal/out"
)

// call is one run of a command: its words after the path and its flags.
type call struct {
	ctx  context.Context
	cmd  *command
	pos  []string
	vals map[string]string
}

func (c call) on(name string) bool { return c.vals[name] == "true" }

// usage is a usage error of this command, with its own --help as the hint.
func (c call) usage(format string, a ...any) *out.Error {
	return out.Usage(format, a...).WithHint("see how to use it with `trady " + c.cmd.Path + " --help`")
}

// fail prints err and returns its exit code.
func (c call) fail(err error) int { return out.P.Fail(err) }

// want checks that the command got exactly the words in names.
func (c call) want(names ...string) *out.Error {
	switch {
	case len(c.pos) < len(names):
		return c.usage("%s needs %s", c.cmd.Path, strings.Join(names[len(c.pos):], " "))
	case len(c.pos) > len(names):
		return c.usage("%s: unexpected argument %q", c.cmd.Path, c.pos[len(names)])
	}
	return nil
}

// limit reads --limit: a whole number, 0 for no limit.
func (c call) limit() (int, *out.Error) {
	v, ok := c.vals["--limit"]
	if !ok {
		return 0, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return 0, c.usage("--limit is a whole number of items, 0 for all, not %q", v)
	}
	return n, nil
}

// limited cuts list to n items (0 keeps all) and tells the printer when
// it did.
func limited[T any](list []T, n int) []T {
	if n > 0 && len(list) > n {
		out.P.Truncated(n, "first")
		return list[:n]
	}
	return list
}

// maxRemoveWithoutYes is how many items an AI agent may remove at once
// without --yes (spec section 7.2).
const maxRemoveWithoutYes = 3

// confirmMany stops an AI agent that removes more than maxRemoveWithoutYes
// items at once without --yes, which it adds only after the person agreed.
// A person is not asked. seeThem is the command that lists the items.
func confirmMany(c call, n int, what, seeThem string) *out.Error {
	if n <= maxRemoveWithoutYes || c.on("--yes") || !isAgent() {
		return nil
	}
	if !hasAgentSignal() { // a person whose stdin or stderr is not a terminal
		typed, why := askAtDevice(fmt.Sprintf("trady: remove %d %s? Type %q to go on: ", n, what, personPhrase))
		if why != nil {
			return notAsked(fmt.Sprintf("removing %d %s without --yes", n, what), why).
				WithHint("run it in a terminal; in a script, a person adds --yes to remove them without the question; --dry-run shows the steps")
		}
		if typed == personPhrase {
			return nil
		}
	}
	return errc(codeConfirmRequired, "removing %d %s at once needs the person's yes", n, what).
		WithHint("see them with `" + seeThem + "`, check with --dry-run, ask the user; once they agree, run it again with --yes")
}

// checkName refuses a NAME that would not print safely or would read as a flag.
func checkName(c call, name string) *out.Error {
	if name == "" || strings.HasPrefix(name, "-") || len([]rune(name)) > 64 || strings.ContainsFunc(name, unicode.IsControl) {
		return c.usage("the name %q: use at most 64 characters, no line breaks or control characters, and do not start it with -", name)
	}
	return nil
}

func isHelp(a string) bool { return a == "-h" || a == "--help" }

// route runs the command that args name. It is the whole command line but
// -o, which Execute takes out first.
func route(args []string) int {
	if len(args) == 0 || isHelp(args[0]) {
		out.P.Reset("")
		out.P.Print(rootHelp())
		return 0
	}
	if args[0] == "-v" || args[0] == "--version" {
		args = append([]string{"version"}, args[1:]...)
	}
	cmd, n := lookup(args)
	if cmd == nil {
		return unknown(args)
	}
	return runCommand(context.Background(), cmd, args[n:])
}

// runCommand runs cmd with the words after its path: it reads them by the
// command's flags and prints its --help or its result. The command line
// and the MCP server both run a command through it.
func runCommand(ctx context.Context, cmd *command, rest []string) int {
	out.P.Reset(cmd.Path)
	known := map[string]bool{"-h": false, "--help": false}
	for _, f := range cmd.Flags {
		known[f.Name] = f.Value != ""
	}
	pos, vals, perr := parseArgs(cmd.Path, rest, known)
	if perr != nil {
		return out.P.Fail(perr.WithHint("see how to use it with `trady " + cmd.Path + " --help`"))
	}
	if vals["-h"] == "true" || vals["--help"] == "true" {
		out.P.Print(commandHelp{entryOf(cmd)})
		return 0
	}
	return cmd.run(call{ctx: ctx, cmd: cmd, pos: pos, vals: vals})
}

// lookup finds the command whose path is the longest run of leading words.
func lookup(args []string) (*command, int) {
	var best *command
	n := 0
	for _, c := range commands {
		f := strings.Fields(c.Path)
		if len(f) > n && len(f) <= len(args) && slices.Equal(f, args[:len(f)]) {
			best, n = c, len(f)
		}
	}
	return best, n
}

// unknown answers words that name no command: the help of a group when
// they name one, else "unknown command" with the help to read. A removed
// command gets the same answer; there are no aliases.
func unknown(args []string) int {
	group := ""
	for i := len(args); i > 0; i-- {
		if g := strings.Join(args[:i], " "); groups[g] != "" {
			group = g
			break
		}
	}
	if group == "" {
		out.P.Reset(args[0])
		return out.P.Fail(out.Usage("unknown command %q", args[0]).WithHint("see the commands with `trady --help`"))
	}
	out.P.Reset(group)
	rest := args[len(strings.Fields(group)):]
	if len(rest) == 0 || isHelp(rest[0]) {
		out.P.Print(groupHelp(group))
		return 0
	}
	return out.P.Fail(out.Usage("unknown command %q", group+" "+rest[0]).
		WithHint("see the commands of " + group + " with `trady " + group + " --help`"))
}

// commandHelp is the --help of one command.
type commandHelp struct{ schemaEntry }

func (h commandHelp) Text() string {
	var b strings.Builder
	width := screenWidth()
	b.WriteString(h.Short + "\n\n")
	for i, u := range h.Usage {
		lead := "       "
		if i == 0 {
			lead = "Usage: "
		}
		b.WriteString(wrap(u, lead, strings.Repeat(" ", 11), width) + "\n")
	}
	if len(h.Flags) > 0 {
		b.WriteString("\nFlags:\n")
		writeFlags(&b, h.Flags, width)
	}
	b.WriteString("\nExamples:\n")
	for _, e := range h.Examples {
		b.WriteString("  " + e + "\n")
	}
	tier := fmt.Sprintf("Tier: %s. An AI agent %s.", h.Tier, h.Agent)
	if len(h.Engines) > 0 {
		tier += " Needs " + strings.Join(h.Engines, " and ") + "."
	}
	b.WriteString("\n" + wrap(tier, "", "", width))
	if h.Experimental != "" {
		b.WriteString("\n" + wrap("Note: "+h.Experimental+".", "", "", width))
	}
	return b.String()
}

// writeFlags writes each flag with its meaning beside it, in lines of at
// most width characters.
func writeFlags(b *strings.Builder, flags []flag, width int) {
	for _, f := range flags {
		name := f.Name
		if f.Value != "" {
			name += " " + f.Value
		}
		b.WriteString(wrap(f.Meaning, fmt.Sprintf("  %-16s ", name), strings.Repeat(" ", 19), width) + "\n")
	}
}

// helpList is the help of a group or of trady itself: a line about it and
// its commands.
type helpList struct {
	Group    string        `json:"group,omitempty"`
	About    string        `json:"about"`
	Commands []schemaEntry `json:"commands"`
	footer   string
}

func (h helpList) Text() string { return h.text(screenWidth()) }

// text lays the help out for a screen width columns wide: a table when
// every command and its line fit, else each usage with its line under it.
func (h helpList) text(width int) string {
	var b strings.Builder
	b.WriteString(wrap(h.About, "", "", width) + "\n\n")
	col := 0
	for _, c := range h.Commands {
		for _, u := range c.Usage {
			col = max(col, len(u))
		}
	}
	table := true
	for _, c := range h.Commands {
		if 2+col+2+len(c.Short) > width {
			table = false
		}
	}
	for _, c := range h.Commands {
		for i, u := range c.Usage {
			if table {
				short := ""
				if i == 0 {
					short = c.Short
				}
				b.WriteString(strings.TrimRight(fmt.Sprintf("  %-*s  %s", col, u, short), " ") + "\n")
				continue
			}
			b.WriteString(wrap(u, "  ", "      ", width) + "\n")
		}
		if !table {
			b.WriteString(wrap(c.Short, "    ", "    ", width) + "\n")
		}
	}
	b.WriteString("\n")
	for i, line := range strings.Split(h.footer, "\n") {
		if i > 0 {
			b.WriteString("\n")
		}
		b.WriteString(wrap(line, "", "", width))
	}
	return b.String()
}

// screenWidth is how wide help text may be: COLUMNS when set, else the
// terminal's width, else 80.
func screenWidth() int {
	if n, err := strconv.Atoi(os.Getenv("COLUMNS")); err == nil && n > 0 {
		return n
	}
	if w, err := terminalWidth(); err == nil && w > 0 {
		return w
	}
	return 80
}

// terminalWidth reads the width of the terminal on stdout. Tests replace it.
var terminalWidth = func() (int, error) {
	w, _, err := term.GetSize(int(os.Stdout.Fd()))
	return w, err
}

// wrap breaks s at spaces into lines of at most width bytes: the first
// line starts with lead, the others with indent. A command in backticks
// stays on one line, so it can be copied whole; a word or command longer
// than a line stays whole on a line of its own.
func wrap(s, lead, indent string, width int) string {
	var b strings.Builder
	line := lead
	empty := true
	for _, w := range unbroken(s) {
		if !empty && len(line)+1+len(w) > width {
			b.WriteString(line + "\n")
			line, empty = indent, true
		}
		if !empty {
			line += " "
		}
		line += w
		empty = false
	}
	b.WriteString(line)
	return b.String()
}

// unbroken are the words of s, with each span in backticks as one word.
// A backtick that is never closed is plain text: its words stay apart,
// so one stray mark cannot join the rest of s into one long word.
func unbroken(s string) []string {
	var words []string
	open := false
	for _, w := range strings.Fields(s) {
		if open {
			words[len(words)-1] += " " + w
		} else {
			words = append(words, w)
		}
		if strings.Count(w, "`")%2 == 1 {
			open = !open
		}
	}
	if open {
		last := words[len(words)-1]
		words = append(words[:len(words)-1], strings.Fields(last)...)
	}
	return words
}

func groupHelp(group string) helpList {
	h := helpList{Group: group, About: groups[group]}
	for _, c := range commands {
		if strings.HasPrefix(c.Path, group+" ") {
			h.Commands = append(h.Commands, entryOf(c))
		}
	}
	if len(h.Commands) > 0 {
		h.footer = "Add --help to a command for its flags and examples, such as `trady " + h.Commands[0].Path + " --help`."
	}
	if n := groupNotes[group]; n != "" {
		h.footer = strings.TrimSuffix(n+"\n"+h.footer, "\n")
	}
	return h
}

func rootHelp() helpList {
	h := helpList{
		About: "Trady: short captioned clips from long recordings, made on this computer",
		footer: `Every command takes -o json|text|auto (auto when not given) and --help; without -o it prints JSON when its output is not a terminal, errors too, on stdout. ` + "`trady schema`" + ` prints them all as data.
State lives under ~/.trady (TRADY_HOME), sealed with AES-256-GCM. Trady has no network code; with links on
(` + "`trady config set links on`" + `, a person at a terminal), the yt-dlp you installed fetches the links you give.
AI agents: set TRADY_AGENT=1, use -o json, and read error.hint. ` + "`trady agent skill install --project`" + ` teaches your agent.
Without Homebrew, on macOS too: install.sh, or a release archive (trady_darwin_arm64.tar.gz on Apple silicon); see docs/features/install.md.
To uninstall, see docs/features/install.md: removing ~/.trady deletes your records.`,
	}
	for _, c := range commands {
		h.Commands = append(h.Commands, entryOf(c))
	}
	return h
}
