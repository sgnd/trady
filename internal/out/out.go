// Package out renders every command result as a stable envelope.
package out

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"golang.org/x/term"
)

// Exit codes are part of the contract, with komando's meanings, so an
// agent that knows one knows the other. Exits 4 and 5 are komando's for a
// server that cannot be reached or that failed; trady has no server.
const (
	ExitOK       = 0
	ExitError    = 1
	ExitUsage    = 2
	ExitNotFound = 3
	ExitPolicy   = 6
	ExitTimeout  = 7
	ExitConflict = 8
)

// ExitCodes is the exit table `trady schema` prints.
var ExitCodes = []struct {
	Exit    int    `json:"exit"`
	Meaning string `json:"meaning"`
}{
	{ExitOK, "done"},
	{ExitError, "failed on this computer; error.code says what failed"},
	{ExitUsage, "a command, flag or argument is wrong"},
	{ExitNotFound, "a recording, file, item or program it needs is not there"},
	{ExitPolicy, "stopped for safety: it needs a person, or a person's yes"},
	{ExitTimeout, "a wait ran out"},
	{ExitConflict, "the state is not what the command expected (a name is taken)"},
}

const Contract = 1

type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Hint    string `json:"hint,omitempty"`
	Exit    int    `json:"-"`
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }
func (e *Error) WithHint(h string) *Error {
	e.Hint = h
	return e
}

func Errf(exit int, code, hint, format string, a ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, a...), Hint: hint, Exit: exit}
}

// The hints of the codes this package makes itself.
const (
	UsageHint       = "see how to use it with `trady --help`, or every command with `trady schema`"
	NeedsPersonHint = "ask a person to run this in their own terminal"
	ErrorHint       = "read the message; `trady doctor` checks this computer"
)

func Usage(format string, a ...any) *Error {
	return Errf(ExitUsage, "USAGE", UsageHint, format, a...)
}

type Envelope struct {
	OK      bool   `json:"ok"`
	Command string `json:"command"`
	Data    any    `json:"data,omitempty"`
	Error   *Error `json:"error,omitempty"`
	Meta    Meta   `json:"meta"`
}

type Meta struct {
	Contract   int    `json:"contract"`
	Version    string `json:"version"`
	DurationMS int64  `json:"duration_ms"`
	DryRun     bool   `json:"dry_run,omitempty"`
	Truncated  bool   `json:"truncated,omitempty"`
}

type Texter interface{ Text() string }

type Printer struct {
	mu      sync.Mutex
	Out     io.Writer
	Err     io.Writer
	Format  string // json | text | auto
	Version string
	start   time.Time
	cmd     string
	limit   int    // the --limit a list stopped at; 0 when it showed all
	shown   string // which items that list shows: first or newest
	dryRun  bool   // the command only said what it would change
}

var P = &Printer{Out: os.Stdout, Err: os.Stderr, Format: "auto", start: time.Now()}

func (p *Printer) Reset(command string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.cmd = command
	p.start = time.Now()
	p.limit = 0
	p.dryRun = false
}

// DryRun says the result printed next is what the command would change;
// it changed nothing.
func (p *Printer) DryRun() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.dryRun = true
}

// Truncated says the list printed next stopped at --limit n, and which n
// items it shows: the first or the newest.
func (p *Printer) Truncated(n int, which string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.limit, p.shown = n, which
}

// JSON says whether the result goes out as JSON. Text output may stream
// while a command waits; JSON output is one envelope at the end.
func (p *Printer) JSON() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.useJSON()
}

func (p *Printer) useJSON() bool {
	f := p.Format
	if f == "" || f == "auto" {
		if os.Getenv("TRADY_OUTPUT") == "json" {
			return true
		}
		return !term.IsTerminal(int(os.Stdout.Fd()))
	}
	return f == "json"
}

func (p *Printer) meta() Meta {
	return Meta{
		Contract:   Contract,
		Version:    p.Version,
		DurationMS: time.Since(p.start).Milliseconds(),
		DryRun:     p.dryRun,
		Truncated:  p.limit > 0,
	}
}

func (p *Printer) Print(data any) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.useJSON() {
		enc := json.NewEncoder(p.Out)
		enc.SetEscapeHTML(false)
		_ = enc.Encode(Envelope{OK: true, Command: p.cmd, Data: data, Meta: p.meta()})
		return
	}
	if p.limit > 0 {
		fmt.Fprintf(p.Err, "Note: showing the %s %d; --limit 0 shows all\n", p.shown, p.limit)
	}
	switch t := data.(type) {
	case Texter:
		fmt.Fprintln(p.Out, t.Text())
	case string:
		fmt.Fprintln(p.Out, t)
	case nil:
	default:
		b, _ := json.MarshalIndent(data, "", "  ")
		fmt.Fprintln(p.Out, string(b))
	}
}

func (p *Printer) Fail(err error) int { return p.FailData(err, nil) }

// text is the error for a person, in komando's shape: what happened, the
// next step, then the code and exit code to look up. A stop for safety
// comes before anything ran, so it says that nothing was changed.
func (e *Error) text() string {
	s := "Error: " + e.Message
	if e.Exit == ExitPolicy {
		s = "Stopped: " + e.Message
		if !strings.Contains(e.Message, "nothing was changed") {
			s += "; nothing was changed"
		}
	}
	if e.Hint != "" {
		s += "\nHint: " + e.Hint
	}
	return fmt.Sprintf("%s\n(code %s, exit %d)\n", s, e.Code, e.Exit)
}

// FailData prints err with data beside it: in JSON both are in the
// envelope; as text the data goes to stdout and the error to stderr.
func (p *Printer) FailData(err error, data any) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	e, ok := err.(*Error)
	if !ok {
		// a path in it may have a line break; the message stays on one line
		e = Errf(ExitError, "ERROR", ErrorHint, "%s", strings.ReplaceAll(SafeText(err.Error()), "\n", `\n`))
	}
	if e.Exit == 0 {
		e.Exit = ExitError
	}
	if p.useJSON() {
		enc := json.NewEncoder(p.Out)
		enc.SetEscapeHTML(false)
		_ = enc.Encode(Envelope{OK: false, Command: p.cmd, Data: data, Error: e, Meta: p.meta()})
	} else {
		if t, ok := data.(Texter); ok {
			fmt.Fprintln(p.Out, t.Text())
		}
		fmt.Fprint(p.Err, e.text())
	}
	return e.Exit
}

// PersonTerminal says whether a person could answer at a terminal: stdin
// and stderr are both terminals, as komando checks.
func PersonTerminal() bool {
	return bothTerminals(term.IsTerminal, int(os.Stdin.Fd()), int(os.Stderr.Fd()))
}

// bothTerminals says whether isTerminal holds for both file descriptors.
func bothTerminals(isTerminal func(int) bool, stdin, stderr int) bool {
	return isTerminal(stdin) && isTerminal(stderr)
}

// CallerIsAgent says whether the caller an environment lookup describes is
// an AI agent or a script, so prompts must not run and person-only commands
// refuse. It is the one check every person-only command uses, with the
// signals komando reads: TRADY_AGENT=1, any agent variable (agentVariables),
// stdin or stderr that is not a terminal, or an ssh login from this computer (a
// program that logs in to its own machine gets a terminal from sshd, so
// that terminal proves no person).
func CallerIsAgent(lookup func(string) (string, bool), terminal bool) bool {
	return AgentSignal(lookup) || !terminal
}

// AgentSignal says whether the environment alone marks an AI agent:
// TRADY_AGENT=1, an agent variable, or an ssh login from this computer.
// A caller without one whose stdin or stderr is not a terminal may be a
// person running a script; person-only commands ask such a caller at the
// terminal device instead of refusing.
func AgentSignal(lookup func(string) (string, bool)) bool {
	if v, _ := lookup("TRADY_AGENT"); v == "1" {
		return true
	}
	return AgentVariableIn(lookup) != "" || fromThisComputer(lookup)
}

// fromThisComputer reports an ssh login (SSH_CONNECTION or SSH_CLIENT)
// whose client is a loopback address. It reads the text only: trady holds
// no network code.
func fromThisComputer(lookup func(string) (string, bool)) bool {
	for _, k := range []string{"SSH_CONNECTION", "SSH_CLIENT"} {
		v, _ := lookup(k)
		if client, _, _ := strings.Cut(strings.TrimSpace(v), " "); isLoopback(client) {
			return true
		}
	}
	return false
}

// isLoopback says whether a written address is this computer: localhost,
// ::1, or 127.x.y.z, also as ::ffff:127.x.y.z.
func isLoopback(addr string) bool {
	addr = strings.ToLower(addr)
	if addr == "localhost" || addr == "::1" {
		return true
	}
	addr = strings.TrimPrefix(addr, "::ffff:")
	parts := strings.Split(addr, ".")
	if len(parts) != 4 || parts[0] != "127" {
		return false
	}
	for _, p := range parts {
		if p == "" || len(p) > 3 || strings.Trim(p, "0123456789") != "" {
			return false
		}
	}
	return true
}

// agentVariables are environment variables that AI agent tools set in the
// shell they run commands in, the same list komando reads; KOMANDO_AGENT
// and AI_AGENT are for any other agent. A tool that sets more than one is listed with each, so
// clearing one does not make the agent a person. The list cannot be
// complete. KOMANDO_SSH_GATE is set by komando's ssh gate for a
// session through it. It is the one list; AgentVariableIn reads it.
var agentVariables = []string{"CLAUDECODE", "CLAUDE_CODE_ENTRYPOINT", "GEMINI_CLI", "CODEX_SANDBOX", "CODEX_THREAD_ID", "CURSOR_AGENT", "KOMANDO_AGENT", "AI_AGENT", "KOMANDO_SSH_GATE"}

// AgentVariableIn is the first agent variable the lookup has, or "". A
// variable that is there counts whatever its value, also 0, false and
// empty: an agent told to run `CLAUDECODE=0 trady ...` stays an agent.
func AgentVariableIn(lookup func(string) (string, bool)) string {
	for _, v := range agentVariables {
		if _, ok := lookup(v); ok {
			return v
		}
	}
	return ""
}

// AgentVariables is the list AgentVariableIn reads, for docs and tests.
func AgentVariables() []string { return append([]string(nil), agentVariables...) }

// NeedsPerson stops an agent that needs a human at a TTY.
func NeedsPerson(what string) *Error {
	if v := AgentVariableIn(os.LookupEnv); v != "" {
		return Errf(ExitPolicy, "NEEDS_PERSON", NeedsPersonHint, "%s needs a person at a terminal, and %s is set, which an AI agent's shell sets", what, v)
	}
	return Errf(ExitPolicy, "NEEDS_PERSON", NeedsPersonHint, "%s needs a person at a terminal", what)
}

// ParseOutputFlag takes -o/--output FORMAT out of args. FORMAT is json,
// text or auto (JSON when stdout is not a terminal, or TRADY_OUTPUT=json).
// Words after "--" are left alone.
func ParseOutputFlag(args []string) (rest []string, format string, err *Error) {
	format = "auto"
	for i := 0; i < len(args); i++ {
		a := args[i]
		val, has := "", true
		switch {
		case a == "--":
			return append(rest, args[i:]...), format, checkFormat(format)
		case a == "-o" || a == "--output":
			if i+1 >= len(args) {
				return nil, "", Usage("%s needs a format: json, text or auto", a)
			}
			i++
			val = args[i]
		case strings.HasPrefix(a, "-o="):
			val = strings.TrimPrefix(a, "-o=")
		case strings.HasPrefix(a, "--output="):
			val = strings.TrimPrefix(a, "--output=")
		default:
			has = false
			rest = append(rest, a)
		}
		if has {
			format = val
			if err := checkFormat(format); err != nil {
				return nil, "", err
			}
		}
	}
	return rest, format, nil
}

func checkFormat(f string) *Error {
	switch f {
	case "json", "text", "auto":
		return nil
	}
	return Usage("unknown output format %q: use json, text or auto", f)
}
