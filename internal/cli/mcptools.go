package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sgnd/trady/internal/media"
	"github.com/sgnd/trady/internal/out"
)

// The tools of the MCP server are the commands of the table. A tool's
// input schema comes from its command's flags and words, and a call runs
// the command through runCommand, the way the command line does, so its
// result is the command's own JSON envelope.

// mcpHidden are the commands an agent may run that the server does not
// serve: the server itself, and the skill install, which writes into a
// folder for an agent that is not connected over MCP.
var mcpHidden = map[string]bool{"agent mcp start": true, "agent skill install": true}

// mcpWait is how long a tool that starts or follows a long run waits when
// the call gives no wait: less than the minute of the command line, so the
// answer comes before an MCP client gives up on the call.
const mcpWait = 30 * time.Second

// toolArg is one word a command takes after its path, as a property of
// its tool.
type toolArg struct {
	name     string // the property
	word     string // the word in the command's usage
	meaning  string
	list     bool // more than one word: an array of strings
	required bool
	path     bool // a path on this computer, which must be absolute
	// styleFile: a style name, or a style file whose path must be absolute
	styleFile bool
}

var (
	argName    = toolArg{name: "name", word: "NAME", meaning: "the recording's name in Trady's list", required: true}
	argItem    = toolArg{name: "item", word: "ITEM", meaning: "the ID of one moment, as moment_list shows it; or give picked or all"}
	argPath    = toolArg{name: "path", word: "PATH", meaning: "the absolute path of the video or audio file", required: true, path: true}
	argStyle   = toolArg{name: "name", word: "STYLE", meaning: "the caption style: a name style_list shows, or the absolute path of a style file (ending in .json)", required: true, styleFile: true}
	argEngines = toolArg{name: "names", word: "NAME...", meaning: "the programs to test (ffmpeg, whisper-cli, yt-dlp); every one when not given", list: true}
	argKey     = toolArg{name: "key", word: "KEY", meaning: "the setting: links", required: true}
	argKeyAny  = toolArg{name: "key", word: "KEY", meaning: "the setting: links; every setting when not given"}
	argValue   = toolArg{name: "value", word: "VALUE", meaning: "the value: off (on is for a person at a terminal and stops with NEEDS_PERSON here)", required: true}
	argModels  = toolArg{name: "names", word: "NAME...", meaning: "the models to test; every one when not given", list: true}
	argEngine  = toolArg{name: "name", word: "NAME", meaning: "the program whose install command to show: ffmpeg, whisper-cli or yt-dlp", required: true}
	argModel   = toolArg{name: "name", word: "NAME", meaning: "the model to check and copy in, as model_list shows it", required: true}
	argCommand = toolArg{name: "command", word: "COMMAND...", meaning: "the words of commands, such as [\"moment\", \"add\"]; every command when not given", list: true}
)

// toolArgs are the words of each served command, in the order the command
// reads them. A command not listed takes none. `source add` takes one
// recording a call, with its name, and an absolute path: no link, so the
// server never runs yt-dlp.
var toolArgs = map[string][]toolArg{
	"schema":            {argCommand},
	"source add":        {argName, argPath},
	"source show":       {argName},
	"source read":       {argName},
	"source remove":     {argName},
	"transcript create": {argName},
	"transcript import": {argName},
	"transcript read":   {argName},
	"transcript export": {argName},
	"transcript remove": {argName},
	"moment create":     {argName},
	"moment add":        {argName},
	"moment list":       {argName},
	"moment export":     {argName},
	"moment remove":     {argName, argItem},
	"clip create":       {argName},
	"clip list":         {argName},
	"style show":        {argStyle},
	"style export":      {argStyle},
	"engine test":       {argEngines},
	"engine install":    {argEngine},
	"config get":        {argKeyAny},
	"config set":        {argKey, argValue},
	"model test":        {argModels},
	"model install":     {argModel},
}

// mcpTool is one command of the table served as a tool.
type mcpTool struct {
	cmd  *command
	args []toolArg
}

func (t mcpTool) name() string { return strings.ReplaceAll(t.cmd.Path, " ", "_") }

// mcpTools are the commands an AI agent may run, as tools: tier read and
// change, without the hidden ones, in the order of the table.
func mcpTools() []mcpTool {
	var tools []mcpTool
	for _, c := range commands {
		if mcpHidden[c.Path] || c.Tier != tierRead && c.Tier != tierChange {
			continue
		}
		tools = append(tools, mcpTool{cmd: c, args: toolArgs[c.Path]})
	}
	return tools
}

// propName is the property of a flag: --dry-run is dry_run.
func propName(f flag) string {
	return strings.ReplaceAll(strings.TrimPrefix(f.Name, "--"), "-", "_")
}

// isPathFlag says whether a flag's value is a path on this computer.
func isPathFlag(f flag) bool { return f.Value == "DIR" || f.Value == "FILE" }

// isRunCommand says whether the command starts a long run.
func (t mcpTool) isRunCommand() bool {
	_, ok := t.cmd.flag("--attach")
	return ok
}

// toolInfo is a tool as tools/list gives it.
type toolInfo struct {
	Name        string          `json:"name"`
	Title       string          `json:"title"`
	Description string          `json:"description"`
	InputSchema inputSchema     `json:"inputSchema"`
	Annotations toolAnnotations `json:"annotations"`
}

type inputSchema struct {
	Type                 string                 `json:"type"`
	Properties           map[string]*propSchema `json:"properties"`
	Required             []string               `json:"required,omitempty"`
	AdditionalProperties bool                   `json:"additionalProperties"`
}

type propSchema struct {
	Type        string      `json:"type"`
	Description string      `json:"description,omitempty"`
	Items       *propSchema `json:"items,omitempty"`
	Minimum     *float64    `json:"minimum,omitempty"`
}

type toolAnnotations struct {
	ReadOnlyHint    bool `json:"readOnlyHint"`
	DestructiveHint bool `json:"destructiveHint"`
	IdempotentHint  bool `json:"idempotentHint"`
	OpenWorldHint   bool `json:"openWorldHint"`
}

var zeroMin = 0.0 // the minimum of a count or a time in seconds

// flagSchema is the property of a flag: a switch is a boolean, N a whole
// number, SEC seconds, and any other value a string.
func flagSchema(f flag) *propSchema {
	p := &propSchema{Type: "string", Description: f.Meaning}
	switch f.Value {
	case "":
		p.Type = "boolean"
	case "N":
		p.Type, p.Minimum = "integer", &zeroMin
	case "SEC":
		p.Type, p.Minimum = "number", &zeroMin
	}
	if isPathFlag(f) {
		p.Description += "; an absolute path"
	}
	return p
}

func (t mcpTool) info() toolInfo {
	s := inputSchema{Type: "object", Properties: map[string]*propSchema{}}
	for _, a := range t.args {
		p := &propSchema{Type: "string", Description: a.meaning}
		if a.list {
			p = &propSchema{Type: "array", Description: a.meaning, Items: &propSchema{Type: "string"}}
		}
		s.Properties[a.name] = p
		if a.required {
			s.Required = append(s.Required, a.name)
		}
	}
	for _, f := range t.cmd.Flags {
		s.Properties[propName(f)] = flagSchema(f)
	}
	_, verb := t.cmd.words()
	d := t.cmd.Short + ". An AI agent " + t.cmd.Agent + "."
	if t.isRunCommand() {
		d += fmt.Sprintf(" A long run: the call waits for it as long as wait says, %s when not given. A run still going ends with RUN_WAIT_TIMEOUT and the run's ID: call this tool again with attach (the ID) and offset (next_from) to read on; status lists the runs.", mcpWait)
	}
	d += " The result is the JSON envelope of `trady " + t.cmd.Path + " -o json`; on an error, read error.code and error.hint."
	return toolInfo{
		Name: t.name(), Title: t.cmd.Short, Description: d, InputSchema: s,
		Annotations: toolAnnotations{ReadOnlyHint: t.cmd.Tier == tierRead, DestructiveHint: t.destructive(verb),
			IdempotentHint: t.cmd.Tier == tierRead, OpenWorldHint: false},
	}
}

// destructive says whether the tool can take away something that was
// there: a remove, or a command that replaces files with --overwrite.
func (t mcpTool) destructive(verb string) bool {
	_, overwrite := t.cmd.flag("--overwrite")
	return verb == "remove" || overwrite
}

// argv turns the arguments of a call into the words of the command line:
// the flags, then "--" and the words, so a word is never read as a flag.
// A call that starts a run or reads one waits mcpWait unless it says;
// --stop and --remove take no wait. An argument that does not fit the
// tool's input schema is a usage error.
func (t mcpTool) argv(in map[string]json.RawMessage) ([]string, *out.Error) {
	known := map[string]bool{}
	for _, a := range t.args {
		known[a.name] = true
	}
	flags := map[string]flag{}
	for _, f := range t.cmd.Flags {
		flags[propName(f)] = f
	}
	for k := range in {
		if _, ok := flags[k]; !known[k] && !ok {
			return nil, out.Usage("%s has no argument %q", t.name(), k).WithHint(toolHint)
		}
	}
	var words, pos []string
	readsRun := true // --stop and --remove end or clear a run; they do not wait for one
	for _, f := range t.cmd.Flags {
		raw, ok := in[propName(f)]
		if !ok || string(raw) == "null" {
			continue
		}
		w, err := flagWords(f, raw)
		if err != nil {
			return nil, out.Usage("%s: %s", t.name(), err).WithHint(toolHint)
		}
		words = append(words, w...)
		if len(w) > 0 && (f.Name == "--stop" || f.Name == "--remove") {
			readsRun = false
		}
	}
	if _, ok := t.cmd.flag("--wait"); ok && readsRun {
		if raw, given := in["wait"]; !given || string(raw) == "null" {
			words = append(words, "--wait="+mcpWait.String())
		}
	}
	for _, a := range t.args {
		raw, ok := in[a.name]
		if !ok || string(raw) == "null" {
			if a.required {
				return nil, out.Usage("%s needs %s", t.name(), a.name).WithHint(toolHint)
			}
			continue
		}
		var vals []string
		if a.list {
			if err := json.Unmarshal(raw, &vals); err != nil {
				return nil, out.Usage("%s: %s is a list of strings", t.name(), a.name).WithHint(toolHint)
			}
		} else {
			var v string
			if err := json.Unmarshal(raw, &v); err != nil {
				return nil, out.Usage("%s: %s is a string", t.name(), a.name).WithHint(toolHint)
			}
			vals = []string{v}
		}
		if a.path || a.styleFile {
			for _, v := range vals {
				if !filepath.IsAbs(v) && (a.path || media.IsStyleFile(v)) {
					return nil, out.Usage("%s: %s %q is not an absolute path; the server's working folder is not yours", t.name(), a.name, v).WithHint(toolHint)
				}
			}
		}
		pos = append(pos, vals...)
	}
	if len(pos) > 0 {
		words = append(append(words, "--"), pos...)
	}
	return words, nil
}

// toolHint is the hint of an argument that does not fit a tool.
const toolHint = "see the tool's input schema in tools/list, or the command with `trady schema`"

// flagWords are the command-line words of one flag argument.
func flagWords(f flag, raw json.RawMessage) ([]string, error) {
	name := propName(f)
	switch s := flagSchema(f); s.Type {
	case "boolean":
		var on bool
		if err := json.Unmarshal(raw, &on); err != nil {
			return nil, fmt.Errorf("%s is true or false", name)
		}
		if on {
			return []string{f.Name}, nil
		}
		return nil, nil
	case "integer", "number":
		var n float64
		if err := json.Unmarshal(raw, &n); err != nil || n < 0 || math.IsInf(n, 0) {
			return nil, fmt.Errorf("%s is a number, 0 or more", name)
		}
		if s.Type == "integer" {
			if n != math.Trunc(n) || n > 1<<53 {
				return nil, fmt.Errorf("%s is a whole number, 0 or more", name)
			}
			return []string{f.Name + "=" + strconv.FormatInt(int64(n), 10)}, nil
		}
		return []string{f.Name + "=" + strconv.FormatFloat(n, 'f', -1, 64)}, nil
	}
	var v string
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, fmt.Errorf("%s is a string", name)
	}
	if (isPathFlag(f) || f.Name == flagStyle.Name && media.IsStyleFile(v)) && !filepath.IsAbs(v) {
		return nil, fmt.Errorf("%s %q is not an absolute path; the server's working folder is not yours", name, v)
	}
	return []string{f.Name + "=" + v}, nil
}

// callMu makes calls one at a time: a call swaps the package's printer,
// its agent switch and overMCP, which commands read.
var callMu sync.Mutex

// overMCP says whether the command that runs now is an MCP call.
var overMCP bool

// call runs the tool's command with the arguments, as an AI agent, and
// returns its JSON envelope and exit code. An argument that does not fit
// the tool is a USAGE envelope, and the command does not run. A command
// that panics gives an ERROR envelope; the server goes on.
func (t mcpTool) call(ctx context.Context, in map[string]json.RawMessage) (envelope json.RawMessage, code int) {
	callMu.Lock()
	defer callMu.Unlock()
	var buf bytes.Buffer
	p := &out.Printer{Out: &buf, Err: io.Discard, Format: "json", Version: Version}
	oldP, oldAgent, oldSignal := out.P, isAgent, hasAgentSignal
	out.P, isAgent, hasAgentSignal = p, func() bool { return true }, func() bool { return true }
	overMCP = true
	defer func() { out.P, isAgent, hasAgentSignal, overMCP = oldP, oldAgent, oldSignal, false }()
	fail := func(err error) (json.RawMessage, int) {
		buf.Reset()
		code := p.Fail(err)
		return bytes.TrimSpace(buf.Bytes()), code
	}
	defer func() {
		if r := recover(); r != nil {
			envelope, code = fail(errc(codeError, "Trady failed inside %s: %v", t.cmd.Path, r))
		}
	}()
	p.Reset(t.cmd.Path)
	words, uerr := t.argv(in)
	if uerr != nil {
		return fail(uerr)
	}
	code = runCommand(ctx, t.cmd, words)
	envelope = bytes.TrimSpace(buf.Bytes())
	if !json.Valid(envelope) || bytes.Count(envelope, []byte("\n")) > 0 {
		// every command prints one envelope; anything else is a bug in Trady
		return fail(fmt.Errorf("%s printed no single JSON envelope", t.cmd.Path))
	}
	return envelope, code
}
