package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sgnd/trady/internal/inventory"
	"github.com/sgnd/trady/internal/out"
)

// mcpClient talks to a server that serveMCP runs on pipes, as an MCP
// client does over stdin and stdout.
type mcpClient struct {
	t    *testing.T
	in   *io.PipeWriter
	outs *bufio.Scanner
	done chan error
}

func startMCP(t *testing.T) *mcpClient {
	t.Helper()
	return startMCPWith(t, mcpTools())
}

// startMCPWith serves the given tools.
func startMCPWith(t *testing.T, tools []mcpTool) *mcpClient {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	c := &mcpClient{t: t, in: inW, outs: bufio.NewScanner(outR), done: make(chan error, 1)}
	c.outs.Buffer(make([]byte, 64*1024), 16<<20)
	go func() {
		err := serveMCP(context.Background(), inR, outW, tools)
		_ = outW.Close()
		c.done <- err
	}()
	t.Cleanup(func() {
		_ = inW.Close()
		go func() { _, _ = io.Copy(io.Discard, outR) }() // a reply nobody read must not hold the server
		select {
		case <-c.done:
		case <-time.After(30 * time.Second):
			t.Error("the server did not end when stdin closed")
		}
	})
	return c
}

// sendLine writes one line, as it is, to the server.
func (c *mcpClient) sendLine(line string) {
	c.t.Helper()
	if _, err := io.WriteString(c.in, line+"\n"); err != nil {
		c.t.Fatal(err)
	}
}

func (c *mcpClient) send(msg map[string]any) {
	c.t.Helper()
	b, err := json.Marshal(msg)
	if err != nil {
		c.t.Fatal(err)
	}
	c.sendLine(string(b))
}

// recv reads the next message the server wrote.
func (c *mcpClient) recv() map[string]any {
	c.t.Helper()
	got := make(chan bool, 1)
	go func() { got <- c.outs.Scan() }()
	select {
	case ok := <-got:
		if !ok {
			c.t.Fatalf("the server wrote nothing more: %v", c.outs.Err())
		}
	case <-time.After(60 * time.Second):
		c.t.Fatal("no answer from the server in 60 s")
	}
	line := c.outs.Bytes()
	if bytes.Count(line, []byte("\n")) > 0 {
		c.t.Fatalf("a message spans lines: %q", line)
	}
	m := map[string]any{}
	if err := json.Unmarshal(line, &m); err != nil {
		c.t.Fatalf("not JSON: %q", line)
	}
	if m["jsonrpc"] != "2.0" {
		c.t.Fatalf("no jsonrpc 2.0: %s", line)
	}
	return m
}

// request sends a request and returns the answer, which must carry its ID.
func (c *mcpClient) request(id int, method string, params any) map[string]any {
	c.t.Helper()
	msg := map[string]any{"jsonrpc": "2.0", "id": id, "method": method}
	if params != nil {
		msg["params"] = params
	}
	c.send(msg)
	m := c.recv()
	if got, _ := m["id"].(float64); int(got) != id {
		c.t.Fatalf("%s: answer to id %v, want %d: %v", method, m["id"], id, m)
	}
	return m
}

// callTool calls a tool and returns its result; a JSON-RPC error fails.
func (c *mcpClient) callTool(name string, args map[string]any) map[string]any {
	c.t.Helper()
	m := c.request(7, "tools/call", map[string]any{"name": name, "arguments": args})
	r, ok := m["result"].(map[string]any)
	if !ok {
		c.t.Fatalf("%s %v: no result: %v", name, args, m)
	}
	return r
}

// envelopeOf is the command's envelope in a tool result. Its text and its
// structured content are the same envelope.
func envelopeOf(t *testing.T, r map[string]any) map[string]any {
	t.Helper()
	content, _ := r["content"].([]any)
	if len(content) != 1 {
		t.Fatalf("content %v: want one text", r["content"])
	}
	item, _ := content[0].(map[string]any)
	text, _ := item["text"].(string)
	var fromText map[string]any
	if item["type"] != "text" || json.Unmarshal([]byte(text), &fromText) != nil {
		t.Fatalf("content %v: want the envelope as text", item)
	}
	env, _ := r["structuredContent"].(map[string]any)
	if !reflect.DeepEqual(env, fromText) {
		t.Fatalf("structuredContent %v differs from the text %v", env, fromText)
	}
	ok, _ := env["ok"].(bool)
	if isErr, _ := r["isError"].(bool); isErr == ok {
		t.Fatalf("isError %v with ok %v", r["isError"], env["ok"])
	}
	return env
}

func rpcErrorOf(t *testing.T, m map[string]any) (code float64, trady string, exit float64) {
	t.Helper()
	e, ok := m["error"].(map[string]any)
	if !ok {
		t.Fatalf("want a JSON-RPC error, got %v", m)
	}
	code, _ = e["code"].(float64)
	if d, ok := e["data"].(map[string]any); ok {
		trady, _ = d["code"].(string)
		exit, _ = d["exit"].(float64)
	}
	return code, trady, exit
}

// A message is one line of JSON-RPC 2.0. What is not JSON, a batch and a
// request without "jsonrpc" get their JSON-RPC errors; a notification and
// a response get no answer; a method the server lacks is not found.
func TestMCPFraming(t *testing.T) {
	withRecording(t, 600)
	c := startMCP(t)

	c.sendLine(`{"jsonrpc":"2.0","id":1,"method":`)
	if code, _, _ := rpcErrorOf(t, c.recv()); code != rpcParseError {
		t.Errorf("broken JSON: code %v, want %d", code, rpcParseError)
	}
	c.sendLine(`[{"jsonrpc":"2.0","id":2,"method":"ping"}]`)
	if code, _, _ := rpcErrorOf(t, c.recv()); code != rpcInvalidRequest {
		t.Errorf("a batch: code %v, want %d", code, rpcInvalidRequest)
	}
	c.sendLine(`{"id":3,"method":"ping"}`)
	if m := c.recv(); m["id"] != 3.0 {
		t.Errorf("no jsonrpc: answer %v", m)
	} else if code, _, _ := rpcErrorOf(t, m); code != rpcInvalidRequest {
		t.Errorf("no jsonrpc: code %v, want %d", code, rpcInvalidRequest)
	}
	// no answer to these: the next line out answers the ping after them
	c.sendLine(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	c.sendLine(`{"jsonrpc":"2.0","method":"tools/call","params":{"name":"list"}}`)
	c.sendLine(`{"jsonrpc":"2.0","id":99,"result":{}}`)
	c.sendLine(``)
	if m := c.request(4, "ping", nil); m["result"] == nil || m["error"] != nil {
		t.Errorf("ping: %v", m)
	}
	if code, _, _ := rpcErrorOf(t, c.request(5, "resources/list", nil)); code != rpcMethodNotFound {
		t.Errorf("resources/list: code %v, want %d", code, rpcMethodNotFound)
	}
	// JSON-RPC: an id is a string or a number; a string id is answered as it came
	for _, id := range []string{`null`, `{"a":1}`, `[1]`, `true`} {
		c.sendLine(`{"jsonrpc":"2.0","id":` + id + `,"method":"ping"}`)
		m := c.recv()
		if code, _, _ := rpcErrorOf(t, m); code != rpcInvalidRequest || m["id"] != nil {
			t.Errorf("id %s: %v, want %d with id null", id, m, rpcInvalidRequest)
		}
	}
	c.sendLine(`{"jsonrpc":"2.0","id":"a-1","method":"ping"}`)
	if m := c.recv(); m["id"] != "a-1" || m["result"] == nil {
		t.Errorf("a string id: %v", m)
	}
}

// initialize answers with the version the client asked for when the server
// speaks it, else the newest, and says the server has tools.
func TestMCPInitialize(t *testing.T) {
	withRecording(t, 600)
	c := startMCP(t)
	for i, tc := range []struct{ ask, want string }{
		{"2025-06-18", "2025-06-18"},
		{"2024-11-05", "2024-11-05"},
		{"2025-11-25", "2025-11-25"},
		{"1999-01-01", "2025-11-25"},
		{"", "2025-11-25"},
	} {
		m := c.request(i+1, "initialize", map[string]any{"protocolVersion": tc.ask, "capabilities": map[string]any{},
			"clientInfo": map[string]any{"name": "test", "version": "1"}})
		r, _ := m["result"].(map[string]any)
		caps, _ := r["capabilities"].(map[string]any)
		info, _ := r["serverInfo"].(map[string]any)
		if r["protocolVersion"] != tc.want || caps["tools"] == nil || info["name"] != "trady" || info["version"] != Version {
			t.Errorf("asked %q: %v", tc.ask, r)
		}
		if s, _ := r["instructions"].(string); !strings.Contains(s, "doctor") || !strings.Contains(s, "error.hint") {
			t.Errorf("instructions %q", s)
		}
	}
}

var toolName = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`)

// tools/list has one tool for every command an agent may run (tier read or
// change) but the server and the skill install, and no other. Each schema
// is an object whose properties are the command's flags and the words its
// usage names, with a JSON type for each.
func TestMCPToolsList(t *testing.T) {
	withRecording(t, 600)
	c := startMCP(t)
	r, _ := c.request(1, "tools/list", map[string]any{})["result"].(map[string]any)
	list, _ := r["tools"].([]any)
	byName := map[string]map[string]any{}
	for _, item := range list {
		tool, _ := item.(map[string]any)
		name, _ := tool["name"].(string)
		if !toolName.MatchString(name) || byName[name] != nil {
			t.Errorf("tool name %q: bad or listed twice", name)
		}
		byName[name] = tool
	}
	want := 0
	for _, cmd := range commands {
		name := strings.ReplaceAll(cmd.Path, " ", "_")
		served := (cmd.Tier == tierRead || cmd.Tier == tierChange) && cmd.Path != "agent mcp start" && cmd.Path != "agent skill install"
		tool := byName[name]
		if served != (tool != nil) {
			t.Errorf("%s (tier %s): served %v, want %v", cmd.Path, cmd.Tier, tool != nil, served)
			continue
		}
		if !served {
			continue
		}
		want++
		checkToolSchema(t, cmd, tool)
	}
	for name, destructive := range map[string]bool{"clip_create": true, "moment_remove": true, "source_remove": true, "moment_add": false, "source_list": false} {
		if ann, _ := byName[name]["annotations"].(map[string]any); ann["destructiveHint"] != destructive {
			t.Errorf("%s: destructiveHint %v, want %v", name, ann["destructiveHint"], destructive)
		}
	}
	if len(byName) != want || want < 20 {
		t.Errorf("%d tools, want %d (at least 20)", len(byName), want)
	}
	for path := range toolArgs {
		if cmd, _ := lookup(strings.Fields(path)); cmd == nil || cmd.Path != path || byName[strings.ReplaceAll(path, " ", "_")] == nil {
			t.Errorf("toolArgs has %q, which is no served command", path)
		}
	}
}

func checkToolSchema(t *testing.T, cmd *command, tool map[string]any) {
	t.Helper()
	s, _ := tool["inputSchema"].(map[string]any)
	props, ok := s["properties"].(map[string]any)
	if s["type"] != "object" || !ok || s["additionalProperties"] != false {
		t.Errorf("%s: input schema %v", cmd.Path, s)
		return
	}
	if d, _ := tool["description"].(string); !strings.HasPrefix(d, cmd.Short) || !strings.Contains(d, "trady "+cmd.Path+" -o json") {
		t.Errorf("%s: description %q", cmd.Path, d)
	}
	ann, _ := tool["annotations"].(map[string]any)
	_, verb := cmd.words()
	_, overwrite := cmd.flag("--overwrite")
	if ann["readOnlyHint"] != (cmd.Tier == tierRead) || ann["openWorldHint"] != false || ann["destructiveHint"] != (verb == "remove" || overwrite) {
		t.Errorf("%s: annotations %v", cmd.Path, ann)
	}
	for name, p := range props {
		pm, _ := p.(map[string]any)
		switch pm["type"] {
		case "string", "boolean", "integer", "number":
		case "array":
			if items, _ := pm["items"].(map[string]any); items["type"] != "string" {
				t.Errorf("%s: %s is an array of %v", cmd.Path, name, pm["items"])
			}
		default:
			t.Errorf("%s: %s has type %v", cmd.Path, name, pm["type"])
		}
		if d, _ := pm["description"].(string); d == "" {
			t.Errorf("%s: %s has no description", cmd.Path, name)
		}
	}
	required, _ := s["required"].([]any)
	for _, r := range required {
		if props[r.(string)] == nil {
			t.Errorf("%s: %v is required but no property", cmd.Path, r)
		}
	}
	for _, f := range cmd.Flags {
		if props[propName(f)] == nil {
			t.Errorf("%s: flag %s has no property", cmd.Path, f.Name)
		}
	}
	var words []string
	for _, w := range strings.Fields(strings.Join(cmd.Usage, " ")) {
		words = append(words, strings.Trim(w, "[]"))
	}
	for _, a := range toolArgs[cmd.Path] {
		if !slices.Contains(words, a.word) {
			t.Errorf("%s: the tool takes %s, which its usage does not name", cmd.Path, a.word)
		}
	}
	if len(props) != len(cmd.Flags)+len(toolArgs[cmd.Path]) {
		t.Errorf("%s: %d properties, want a flag or a word each", cmd.Path, len(props))
	}
}

// The types of the properties follow the flags' value words.
func TestMCPPropertyTypes(t *testing.T) {
	want := map[string]map[string]string{
		"source list": {"limit": "integer"},
		"moment add":  {"name": "string", "start": "number", "end": "number", "title": "string", "dry_run": "boolean"},
		"clip create": {"name": "string", "to": "string", "frame": "string", "sidecar": "string", "wait": "string", "attach": "string", "offset": "integer", "stop": "boolean"},
		"engine test": {"names": "array"},
		"schema":      {"command": "array"},
	}
	for _, tool := range mcpTools() {
		for prop, typ := range want[tool.cmd.Path] {
			if p := tool.info().InputSchema.Properties[prop]; p == nil || p.Type != typ {
				t.Errorf("%s: %s is %+v, want %s", tool.cmd.Path, prop, p, typ)
			}
		}
	}
}

func toolNamed(t *testing.T, name string) mcpTool {
	t.Helper()
	for _, tool := range mcpTools() {
		if tool.name() == name {
			return tool
		}
	}
	t.Fatalf("no tool %s", name)
	return mcpTool{}
}

// argv puts the flags first and the words after "--", so a word is never
// read as a flag, and a long run waits mcpWait unless the call says.
func TestToolArgv(t *testing.T) {
	// absolute on this system: /tmp/... here, C:\...\ on Windows
	to := filepath.Join(t.TempDir(), "out")
	media := filepath.Join(t.TempDir(), "ep2.mp4")
	cases := []struct {
		tool string
		args string
		want []string
	}{
		{"source_list", `{}`, nil},
		{"source_list", `{"limit": 3}`, []string{"--limit=3"}},
		{"moment_add", `{"name": "ep1", "start": 30, "end": 62.5, "title": "A -b", "dry_run": true}`,
			[]string{"--start=30", "--end=62.5", "--title=A -b", "--dry-run", "--", "ep1"}},
		{"moment_remove", `{"name": "-x", "all": true, "yes": false}`, []string{"--all", "--", "-x"}},
		{"clip_create", `{"name": "ep1"}`, []string{"--wait=30s", "--", "ep1"}},
		{"clip_create", `{"name": "ep1", "wait": "0"}`, []string{"--wait=0", "--", "ep1"}},
		{"clip_create", `{"name": "ep1", "to": ` + mustJSON(t, to) + `, "wait": null}`, []string{"--to=" + to, "--wait=30s", "--", "ep1"}},
		{"clip_create", `{"name": "ep1", "attach": "x", "offset": 12}`, []string{"--attach=x", "--offset=12", "--wait=30s", "--", "ep1"}},
		{"clip_create", `{"name": "ep1", "attach": "x", "stop": true}`, []string{"--attach=x", "--stop", "--", "ep1"}},
		{"transcript_create", `{"name": "ep1", "attach": "x", "remove": true, "dry_run": true}`, []string{"--attach=x", "--remove", "--dry-run", "--", "ep1"}},
		{"clip_create", `{"name": "ep1", "attach": "x", "stop": false}`, []string{"--attach=x", "--wait=30s", "--", "ep1"}},
		{"source_add", `{"name": "ep2", "path": ` + mustJSON(t, media) + `}`, []string{"--", "ep2", media}},
		{"schema", `{"command": ["moment", "add"]}`, []string{"--", "moment", "add"}},
	}
	for _, tc := range cases {
		var in map[string]json.RawMessage
		if err := json.Unmarshal([]byte(tc.args), &in); err != nil {
			t.Fatal(err)
		}
		got, err := toolNamed(t, tc.tool).argv(in)
		if err != nil || !slices.Equal(got, tc.want) {
			t.Errorf("%s %s: %q, %v; want %q", tc.tool, tc.args, got, err, tc.want)
		}
	}
}

// An argument that does not fit the tool's input schema is a tool result
// with isError and the USAGE envelope of the tool's command, as MCP wants
// for errors the model can fix; nothing runs. A tool that is not there and
// arguments that are no object are JSON-RPC errors (invalid params).
func TestMCPArgumentErrors(t *testing.T) {
	ctx, src := withRecording(t, 600)
	c := startMCP(t)
	for _, tc := range []struct {
		tool, args string
		want       string // a word of the message
	}{
		{"source_list", `{"bogus": 1}`, "no argument"},
		{"source_list", `{"limit": "3"}`, "number"},
		{"source_list", `{"limit": -1}`, "0 or more"},
		{"source_list", `{"limit": 1.5}`, "whole number"},
		{"moment_add", `{"name": "ep1", "start": 1, "end": 20, "dry_run": "yes"}`, "true or false"},
		{"moment_add", `{"start": 1, "end": 20}`, "needs name"},
		{"moment_add", `{"name": 5, "start": 1, "end": 20}`, "string"},
		{"engine_test", `{"names": "ffmpeg"}`, "list of strings"},
		{"source_add", `{"name": "ep2", "path": "ep2.mp4"}`, "absolute path"},
		{"clip_create", `{"name": "ep1", "to": "clips"}`, "absolute path"},
		{"clip_create", `{"name": "ep1", "style": "brand.json"}`, "absolute path"},
		{"style_show", `{"name": "./brand.json"}`, "absolute path"},
		{"style_export", `{"name": "highlight", "to": "brand.json"}`, "absolute path"},
	} {
		var args map[string]any
		_ = json.Unmarshal([]byte(tc.args), &args)
		env := envelopeOf(t, c.callTool(tc.tool, args))
		code, msg, hint := errorOf(env)
		cmd := strings.ReplaceAll(tc.tool, "_", " ")
		if code != codeUsage || env["command"] != cmd || !strings.Contains(msg, tc.want) || hint != toolHint {
			t.Errorf("%s %s: %v; want USAGE of %s with %q", tc.tool, tc.args, env, cmd, tc.want)
		}
	}
	for i, params := range []string{
		`{"name": "nosuch", "arguments": {}}`,
		`{"name": "source_list", "arguments": [1]}`,
		`[1]`,
	} {
		var v any
		_ = json.Unmarshal([]byte(params), &v)
		code, tcode, _ := rpcErrorOf(t, c.request(i+1, "tools/call", v))
		if code != rpcInvalidParams {
			t.Errorf("%s: code %v, %s; want %d", params, code, tcode, rpcInvalidParams)
		}
	}
	moments, _ := inventory.ListMoments(ctx, src.ID)
	if len(moments) != 0 {
		t.Errorf("a refused call added moments: %v", moments)
	}
}

// A command that panics answers its call with an ERROR envelope and
// isError; the server goes on, and the printer and agent switch are back.
func TestMCPToolPanic(t *testing.T) {
	withRecording(t, 600)
	boom := mcpTool{cmd: &command{Path: "boom", Short: "Panic", Tier: tierRead, Agent: agentMayRun,
		run: func(call) int { panic("a bug") }}}
	before := out.P
	c := startMCPWith(t, append(mcpTools(), boom))
	env := envelopeOf(t, c.callTool("boom", nil))
	if code, msg, _ := errorOf(env); code != codeError || !strings.Contains(msg, "a bug") || env["command"] != "boom" {
		t.Errorf("a panic: %v", env)
	}
	if env := envelopeOf(t, c.callTool("version", nil)); env["ok"] != true {
		t.Errorf("version after a panic: %v", env)
	}
	if out.P != before {
		t.Error("the panic left the printer swapped")
	}
}

// withoutTimes drops what differs between two runs of one command: how
// long it took and the version the printer was given.
func withoutTimes(env map[string]any) map[string]any {
	e := maps.Clone(env)
	if m, ok := e["meta"].(map[string]any); ok {
		m = maps.Clone(m)
		delete(m, "duration_ms")
		delete(m, "version")
		e["meta"] = m
	}
	return e
}

// Every tool gives what its command gives on the command line, for the
// same fixtures: the same envelope, error codes too. A change command is
// called with dry_run here, so both see the same state. The one tool that
// differs is model_install with a file that is not the model
// (TestMCPModelInstallRefusesEveryWrongFileTheSame).
func TestMCPToolsAnswerAsTheirCommands(t *testing.T) {
	_, src := withRecording(t, 600)
	fakeFFmpegWithLibass(t)
	pickWindow(t, src, 10, 40)
	media := filepath.Join(t.TempDir(), "ep2.mp4")
	writeFile(t, media, "x")
	to := filepath.Join(t.TempDir(), "out")
	modelFile := filepath.Join(t.TempDir(), "good.bin")
	writeFile(t, modelFile, string(fakeModel(t)))
	subs := subtitleFile(t, "ep1.srt", talkSRT)
	c := startMCP(t)
	cases := []struct {
		tool string
		args map[string]any
		argv []string
	}{
		{"list", nil, []string{"list"}},
		{"status", map[string]any{"limit": 1}, []string{"status", "--limit", "1"}},
		{"version", nil, []string{"version"}},
		{"schema", map[string]any{"command": []string{"moment", "add"}}, []string{"schema", "moment", "add"}},
		{"doctor", nil, []string{"doctor"}},
		{"source_add", map[string]any{"name": "ep2", "path": media, "dry_run": true}, []string{"source", "add", "ep2", media, "--dry-run"}},
		{"source_add", map[string]any{"name": "ep1", "path": media, "dry_run": true}, []string{"source", "add", "ep1", media, "--dry-run"}},
		{"source_list", nil, []string{"source", "list"}},
		{"source_show", map[string]any{"name": "ep1"}, []string{"source", "show", "ep1"}},
		{"source_show", map[string]any{"name": "nosuch"}, []string{"source", "show", "nosuch"}},
		{"source_read", map[string]any{"name": "ep1"}, []string{"source", "read", "ep1"}},
		{"source_remove", map[string]any{"name": "ep1", "dry_run": true}, []string{"source", "remove", "ep1", "--dry-run"}},
		{"transcript_create", map[string]any{"name": "ep1", "dry_run": true}, []string{"transcript", "create", "ep1", "--dry-run"}},
		{"transcript_import", map[string]any{"name": "ep1", "from": subs, "language": "id", "dry_run": true},
			[]string{"transcript", "import", "ep1", "--from", subs, "--language", "id", "--dry-run"}},
		{"transcript_read", map[string]any{"name": "ep1"}, []string{"transcript", "read", "ep1"}},
		{"transcript_export", map[string]any{"name": "ep1", "to": filepath.Join(to, "ep1.srt"), "dry_run": true},
			[]string{"transcript", "export", "ep1", "--to", filepath.Join(to, "ep1.srt"), "--dry-run"}},
		{"transcript_remove", map[string]any{"name": "ep1", "dry_run": true}, []string{"transcript", "remove", "ep1", "--dry-run"}},
		{"moment_create", map[string]any{"name": "ep1", "dry_run": true}, []string{"moment", "create", "ep1", "--dry-run"}},
		{"moment_add", map[string]any{"name": "ep1", "start": 100, "end": 130.5, "title": "Why", "dry_run": true},
			[]string{"moment", "add", "ep1", "--start", "100", "--end", "130.5", "--title", "Why", "--dry-run"}},
		{"moment_add", map[string]any{"name": "ep1", "start": 20, "end": 30, "dry_run": true},
			[]string{"moment", "add", "ep1", "--start", "20", "--end", "30", "--dry-run"}},
		{"moment_list", map[string]any{"name": "ep1"}, []string{"moment", "list", "ep1"}},
		{"moment_export", map[string]any{"name": "ep1", "to": filepath.Join(to, "ep1.csv"), "dry_run": true},
			[]string{"moment", "export", "ep1", "--to", filepath.Join(to, "ep1.csv"), "--dry-run"}},
		{"moment_remove", map[string]any{"name": "ep1", "picked": true, "dry_run": true}, []string{"moment", "remove", "ep1", "--picked", "--dry-run"}},
		{"clip_create", map[string]any{"name": "ep1", "to": to, "frame": "crop", "dry_run": true},
			[]string{"clip", "create", "ep1", "--to", to, "--frame", "crop", "--dry-run"}},
		{"clip_create", map[string]any{"name": "ep1", "captions": "loud", "dry_run": true}, []string{"clip", "create", "ep1", "--captions", "loud", "--dry-run"}},
		{"clip_list", map[string]any{"name": "ep1"}, []string{"clip", "list", "ep1"}},
		{"style_list", nil, []string{"style", "list"}},
		{"style_show", map[string]any{"name": "highlight"}, []string{"style", "show", "highlight"}},
		{"style_show", map[string]any{"name": "nosuch"}, []string{"style", "show", "nosuch"}},
		{"style_export", map[string]any{"name": "karaoke", "to": filepath.Join(to, "big.json"), "dry_run": true},
			[]string{"style", "export", "karaoke", "--to", filepath.Join(to, "big.json"), "--dry-run"}},
		{"clip_create", map[string]any{"name": "ep1", "style": "boxed", "dry_run": true}, []string{"clip", "create", "ep1", "--style", "boxed", "--dry-run"}},
		{"engine_list", nil, []string{"engine", "list"}},
		{"engine_test", map[string]any{"names": []string{"ffmpeg"}}, []string{"engine", "test", "ffmpeg"}},
		{"model_list", nil, []string{"model", "list"}},
		{"model_test", nil, []string{"model", "test"}},
		{"engine_install", map[string]any{"name": "ffmpeg"}, []string{"engine", "install", "ffmpeg"}},
		{"model_install", map[string]any{"name": "base", "dry_run": true}, []string{"model", "install", "base", "--dry-run"}},
		{"model_install", map[string]any{"name": "base", "from": modelFile, "dry_run": true}, []string{"model", "install", "base", "--from", modelFile, "--dry-run"}},
		{"config_get", map[string]any{"key": "links"}, []string{"config", "get", "links"}},
		{"config_set", map[string]any{"key": "links", "value": "off", "dry_run": true}, []string{"config", "set", "links", "off", "--dry-run"}},
	}
	seen := map[string]bool{}
	for _, tc := range cases {
		seen[tc.tool] = true
		env := envelopeOf(t, c.callTool(tc.tool, tc.args))
		code, want := trady(t, tc.argv...)
		if !reflect.DeepEqual(withoutTimes(env), withoutTimes(want)) {
			t.Errorf("%s %v:\n tool    %v\n command %v", tc.tool, tc.args, env, want)
		}
		if ok, _ := env["ok"].(bool); ok != (code == 0) {
			t.Errorf("%s: ok %v, but the command exits %d", tc.tool, ok, code)
		}
	}
	for _, tool := range mcpTools() {
		if !seen[tool.name()] {
			t.Errorf("no case for the tool %s", tool.name())
		}
	}
}

// A call changes what its command changes: a moment added over MCP is in
// the list, and the call is an AI agent's, so removing more than 3 moments
// at once stops with CONFIRM_REQUIRED (exit 6) also when Trady takes the
// caller for a person, and goes with yes.
func TestMCPCallsChangeAndAreAgents(t *testing.T) {
	_, src := withRecording(t, 600)
	asAgent(t, false)
	c := startMCP(t)
	env := envelopeOf(t, c.callTool("moment_add", map[string]any{"name": "ep1", "start": 10, "end": 40, "title": "The plan"}))
	if env["ok"] != true {
		t.Fatalf("moment_add: %v", env)
	}
	if _, list := trady(t, "moment", "list", "ep1"); dataOf(list)["count"] != 1.0 {
		t.Fatalf("moment list after moment_add: %v", list)
	}
	addMoments(t, src, 4, false)
	env = envelopeOf(t, c.callTool("moment_remove", map[string]any{"name": "ep1", "all": true}))
	if c, _, _ := errorOf(env); c != codeConfirmRequired {
		t.Fatalf("moment_remove all: %v, want CONFIRM_REQUIRED", env)
	}
	if _, list := trady(t, "moment", "list", "ep1"); dataOf(list)["count"] != 5.0 {
		t.Fatalf("a refused remove removed moments: %v", list)
	}
	env = envelopeOf(t, c.callTool("moment_remove", map[string]any{"name": "ep1", "all": true, "yes": true}))
	if env["ok"] != true {
		t.Fatalf("moment_remove all with yes: %v", env)
	}
	if isAgent() {
		t.Error("a call left isAgent changed")
	}
}

// Over MCP, model install --from gives one answer for every path that is
// not the model: a missing one, a folder, a file of another size and a file
// of the model's size, dry run or not, also with a model in place already.
// It names no size and no checksum it found. A person at the command line
// still reads what is wrong. The model itself is copied in.
func TestMCPModelInstallRefusesEveryWrongFileTheSame(t *testing.T) {
	withRecording(t, 600)
	body := fakeModel(t)
	asPerson(t)
	dir := t.TempDir()
	good, short, same := filepath.Join(dir, "good.bin"), filepath.Join(dir, "short.bin"), filepath.Join(dir, "same.bin")
	writeFile(t, good, string(body))
	writeFile(t, short, "seven b")
	writeFile(t, same, strings.Repeat("x", len(body)))
	paths := []string{filepath.Join(dir, "none.bin"), dir, short, same}
	c := startMCP(t)
	refusals := func(when string) {
		t.Helper()
		for _, dry := range []bool{false, true} {
			first := ""
			for _, p := range paths {
				env := envelopeOf(t, c.callTool("model_install", map[string]any{"name": "base", "from": p, "dry_run": dry}))
				code, msg, hint := errorOf(env)
				if env["ok"] != false || code != codeModelChecksumMismatch ||
					msg != p+" cannot be used as model base: it is missing, is not a regular file, or is not that model; nothing was copied" {
					t.Errorf("%s, dry run %v, %s: %v", when, dry, p, env)
				}
				got := code + "|" + strings.TrimPrefix(msg, p) + "|" + hint + "|" + mustJSON(t, env["data"])
				if first == "" {
					first = got
				}
				if got != first {
					t.Errorf("%s, dry run %v, %s answers\n%s\nand the first path\n%s", when, dry, p, got, first)
				}
			}
		}
	}
	refusals("no model in place")

	if _, msg, _ := errorOf(second(trady(t, "model", "install", "base", "--from", short))); !strings.Contains(msg, "it is 7 bytes") {
		t.Errorf("a person is not told the size: %q", msg)
	}
	env := envelopeOf(t, c.callTool("model_install", map[string]any{"name": "base", "from": good}))
	if env["ok"] != true || dataOf(env)["action"] != "copied" {
		t.Fatalf("the model over MCP: %v", env)
	}
	refusals("the model in place")
	writeFile(t, filepath.Join(os.Getenv("TRADY_HOME"), "models", "ggml-base.bin"), "a broken model")
	refusals("another file in place")
}

// second is the envelope of a trady call.
func second(_ int, env map[string]any) map[string]any { return env }

// A long run over MCP returns its run ID when the wait runs out; status
// lists it; the same tool with attach reads it to its end.
func TestMCPLongRun(t *testing.T) {
	_, src := withRecording(t, 600)
	fakeFFmpegWithLibass(t)
	pickWindow(t, src, 10, 40)
	release := holdRuns(t)
	c := startMCP(t)
	env := envelopeOf(t, c.callTool("clip_create", map[string]any{"name": "ep1", "to": filepath.Join(t.TempDir(), "out"), "wait": "0"}))
	code, _, hint := errorOf(env)
	id, _ := dataOf(env)["run"].(string)
	if code != codeRunWaitTimeout || len(id) != 52 || !strings.Contains(hint, "--attach "+id) {
		t.Fatalf("clip_create wait 0: %v", env)
	}
	if st := envelopeOf(t, c.callTool("status", nil)); !strings.Contains(mustJSON(t, st), id) {
		t.Errorf("status does not list run %s: %v", id, st)
	}
	release()
	env = envelopeOf(t, c.callTool("clip_create", map[string]any{"name": "ep1", "attach": id, "wait": "30s"}))
	if env["ok"] != true || dataOf(env)["status"] != "done" {
		t.Fatalf("clip_create attach: %v", env)
	}
}

// A run started over MCP can be stopped and its record removed over MCP:
// stop and remove take no wait, which the command refuses beside them.
func TestMCPStopAndRemove(t *testing.T) {
	_, src := withRecording(t, 600)
	fakeFFmpegWithLibass(t)
	pickWindow(t, src, 10, 40)
	holdRuns(t)
	c := startMCP(t)
	env := envelopeOf(t, c.callTool("clip_create", map[string]any{"name": "ep1", "to": filepath.Join(t.TempDir(), "out"), "wait": "0"}))
	id, _ := dataOf(env)["run"].(string)
	if len(id) != 52 {
		t.Fatalf("clip_create wait 0: %v", env)
	}
	waitRunning(t, id)
	env = envelopeOf(t, c.callTool("clip_create", map[string]any{"name": "ep1", "attach": id, "stop": true}))
	if env["ok"] != true || dataOf(env)["status"] != "stopped" || alive(t, id) {
		t.Fatalf("clip_create stop: %v", env)
	}
	env = envelopeOf(t, c.callTool("clip_create", map[string]any{"name": "ep1", "attach": id, "remove": true}))
	if env["ok"] != true {
		t.Fatalf("clip_create remove: %v", env)
	}
	if st := envelopeOf(t, c.callTool("status", nil)); strings.Contains(mustJSON(t, st), id) {
		t.Errorf("status still lists run %s: %v", id, st)
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// notifications/cancelled for a call stops it, and the call gets no
// answer, as MCP says; a ping is answered while the call runs, and the
// server goes on with the next request.
func TestMCPCancel(t *testing.T) {
	_, src := withRecording(t, 600)
	fakeFFmpegWithLibass(t)
	pickWindow(t, src, 10, 40)
	holdRuns(t)
	c := startMCP(t)
	c.send(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": "clip_create", "arguments": map[string]any{"name": "ep1", "to": filepath.Join(t.TempDir(), "out"), "wait": "1m"}}})
	waitUntil(t, "the run starts", func() bool {
		runs, _ := inventory.ListRuns(context.Background())
		return len(runs) == 1
	})
	if m := c.request(2, "ping", nil); m["result"] == nil {
		t.Fatalf("ping during a call: %v", m)
	}
	c.send(map[string]any{"jsonrpc": "2.0", "method": "notifications/cancelled", "params": map[string]any{"requestId": 1, "reason": "test"}})
	start := time.Now()
	if m := c.request(3, "ping", nil); m["result"] == nil {
		t.Fatalf("ping after the cancel: %v", m)
	}
	// a call waits for the call before it, so its answer comes after the
	// cancelled call ended: the next answer is its, not the cancelled one's
	m := c.request(4, "tools/call", map[string]any{"name": "version", "arguments": map[string]any{}})
	if env := envelopeOf(t, m["result"].(map[string]any)); env["command"] != "version" {
		t.Fatalf("the call after the cancel: %v", env)
	}
	if time.Since(start) > 20*time.Second {
		t.Errorf("the cancelled call held the server for %s", time.Since(start))
	}
}

// `agent mcp start --dry-run` names the tools it would serve and serves
// nothing; without it the command serves what stdin says until it ends,
// and stdout carries only the answers.
func TestAgentMCPStart(t *testing.T) {
	withRecording(t, 600)
	_, env := trady(t, "agent", "mcp", "start", "--dry-run")
	d := dataOf(env)
	meta, _ := env["meta"].(map[string]any)
	tools, _ := d["tools"].([]any)
	if meta["dry_run"] != true || d["count"] != float64(len(mcpTools())) || len(tools) != len(mcpTools()) {
		t.Fatalf("--dry-run: %v", env)
	}
	if first, _ := tools[0].(map[string]any); first["name"] != "list" || first["command"] != "trady list" {
		t.Errorf("first tool %v", tools[0])
	}

	old := mcpStdin
	t.Cleanup(func() { mcpStdin = old })
	mcpStdin = strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}` + "\n" +
		`{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n" +
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"source_list","arguments":{}}}` + "\n")
	code, stdout, stderr := tradyText(t, "agent", "mcp", "start")
	lines := strings.Split(strings.TrimSpace(stdout), "\n")
	if code != 0 || stderr != "" || len(lines) != 2 {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(lines[1]), &m); err != nil || m["id"] != 2.0 {
		t.Fatalf("second answer %q", lines[1])
	}
	env = envelopeOf(t, m["result"].(map[string]any))
	if env["command"] != "source list" || env["ok"] != true {
		t.Errorf("source_list: %v", env)
	}

	// a message longer than the server reads ends it with exit 1 and a line on stderr
	mcpStdin = strings.NewReader(`{"x":"` + strings.Repeat("a", mcpMaxLine) + `"}` + "\n")
	code, stdout, stderr = tradyText(t, "agent", "mcp", "start")
	if code != out.ExitError || stdout != "" || !strings.Contains(stderr, "longer than") {
		t.Errorf("a long line: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

// A call swaps the package's printer, so calls run one at a time: calls
// from many goroutines each get their own command's envelope.
func TestMCPCallsOneAtATime(t *testing.T) {
	withRecording(t, 600)
	tools := []mcpTool{toolNamed(t, "version"), toolNamed(t, "source_list")}
	var wg sync.WaitGroup
	for i := range 16 {
		tool := tools[i%2]
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, code := tool.call(context.Background(), nil)
			var e map[string]any
			if json.Unmarshal(got, &e) != nil || code != 0 || e["command"] != tool.cmd.Path {
				t.Errorf("%s: exit %d, %s", tool.name(), code, got)
			}
		}()
	}
	wg.Wait()
}
