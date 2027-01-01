package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"

	"github.com/sgnd/trady/internal/out"
)

// `trady agent mcp start` serves the commands as MCP tools on stdin and
// stdout: JSON-RPC 2.0, one message a line (the MCP stdio transport). It
// listens on no port and makes no network call. It answers initialize,
// ping, tools/list and tools/call, one call at a time.

// mcpVersions are the MCP versions the server speaks, newest first. A
// client that asks for another gets the newest.
var mcpVersions = []string{"2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"}

// mcpMaxLine is the longest message the server reads. A longer one ends
// the server: the stream cannot be read on from there.
const mcpMaxLine = 1 << 20

// JSON-RPC 2.0 error codes.
const (
	rpcParseError     = -32700
	rpcInvalidRequest = -32600
	rpcMethodNotFound = -32601
	rpcInvalidParams  = -32602
)

const mcpInstructions = "Trady makes short captioned clips from long recordings on this computer. " +
	"Start with doctor and list. Flow: source_add (name and an absolute path), then clip_create, then clip_list. " +
	"Each tool is the Trady command of the same name, and its result is that command's JSON envelope: on an error read error.code and error.hint. " +
	"NEEDS_PERSON and CONFIRM_REQUIRED (exit 6) mean: ask the user. Add yes only after the user agreed. " +
	"Change tools take dry_run, which says what would change and changes nothing."

// mcpStdin is what the server reads. Tests replace it.
var mcpStdin io.Reader = os.Stdin

func agentMCPStart(c call) int {
	if err := c.want(); err != nil {
		return c.fail(err)
	}
	tools := mcpTools()
	if c.on("--dry-run") {
		out.P.DryRun()
		p := mcpPlan{Count: len(tools), Tools: []mcpToolLine{}}
		for _, t := range tools {
			p.Tools = append(p.Tools, mcpToolLine{Name: t.name(), Command: "trady " + t.cmd.Path})
		}
		out.P.Print(p)
		return 0
	}
	if f, ok := mcpStdin.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		fmt.Fprintln(out.P.Err, "Trady serves MCP on stdin and stdout; an MCP client starts this command (docs/features/mcp.md). Ctrl-D ends it.")
	}
	if err := serveMCP(c.ctx, mcpStdin, out.P.Out, tools); err != nil {
		// stdout belongs to the protocol, so the error goes to stderr only
		fmt.Fprintf(out.P.Err, "trady agent mcp start: %v\n", pathLine(err.Error()))
		return out.ExitError
	}
	return 0
}

// mcpPlan is what `agent mcp start --dry-run` says: the tools it would serve.
type mcpPlan struct {
	Count int           `json:"count"`
	Tools []mcpToolLine `json:"tools"`
}

type mcpToolLine struct {
	Name    string `json:"name"`
	Command string `json:"command"`
}

func (p mcpPlan) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "would serve %d tools over MCP on stdin and stdout:\n", p.Count)
	for _, t := range p.Tools {
		fmt.Fprintf(&b, "  %-18s %s\n", t.Name, t.Command)
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// rpcMessage is a message from the client: a request (with an ID), a
// notification (without), or a response the server never asked for.
type rpcMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   json.RawMessage `json:"error,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

// rpcTradyError carries Trady's error code in a JSON-RPC error.
type rpcTradyError struct {
	Code string `json:"code"`
	Hint string `json:"hint,omitempty"`
	Exit int    `json:"exit"`
}

func tradyRPCError(e *out.Error) *rpcError {
	return &rpcError{Code: rpcInvalidParams, Message: e.Message, Data: rpcTradyError{Code: e.Code, Hint: e.Hint, Exit: e.Exit}}
}

// toolResult is the result of tools/call: the command's envelope as text,
// and as structured content. isError is true when the command failed.
type toolResult struct {
	Content           []toolContent   `json:"content"`
	StructuredContent json.RawMessage `json:"structuredContent"`
	IsError           bool            `json:"isError"`
}

type toolContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type mcpServer struct {
	enc     *json.Encoder
	tools   map[string]mcpTool
	list    []toolInfo
	lines   chan []byte
	readErr error // set before lines is closed
	pending [][]byte
}

// serveMCP answers the messages on r on w until r ends. It returns an
// error when r cannot be read on, or w cannot be written.
func serveMCP(ctx context.Context, r io.Reader, w io.Writer, tools []mcpTool) error {
	s := &mcpServer{enc: json.NewEncoder(w), tools: map[string]mcpTool{}, list: []toolInfo{}, lines: make(chan []byte)}
	s.enc.SetEscapeHTML(false)
	for _, t := range tools {
		s.tools[t.name()] = t
		s.list = append(s.list, t.info())
	}
	done := make(chan struct{})
	defer close(done)
	go s.read(r, done)
	for {
		line, ok := s.next()
		if !ok {
			return s.readErr
		}
		if err := s.handle(ctx, line); err != nil {
			return err
		}
	}
}

// read sends each line of r to s.lines until r ends or the server is done.
func (s *mcpServer) read(r io.Reader, done <-chan struct{}) {
	defer close(s.lines)
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), mcpMaxLine)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		select {
		case s.lines <- bytes.Clone(line):
		case <-done:
			return
		}
	}
	if errors.Is(sc.Err(), bufio.ErrTooLong) {
		s.readErr = fmt.Errorf("a message is longer than %d bytes", mcpMaxLine)
	} else if sc.Err() != nil {
		s.readErr = sc.Err()
	}
}

// next is the next message: one read while a call ran first.
func (s *mcpServer) next() ([]byte, bool) {
	if len(s.pending) > 0 {
		line := s.pending[0]
		s.pending = s.pending[1:]
		return line, true
	}
	line, ok := <-s.lines
	return line, ok
}

func (s *mcpServer) reply(id json.RawMessage, result any) error {
	return s.enc.Encode(rpcResponse{JSONRPC: "2.0", ID: id, Result: result})
}

func (s *mcpServer) fail(id json.RawMessage, e *rpcError) error {
	if id == nil {
		id = json.RawMessage("null")
	}
	return s.enc.Encode(rpcResponse{JSONRPC: "2.0", ID: id, Error: e})
}

// handle answers one message. A notification and a response get no answer.
func (s *mcpServer) handle(ctx context.Context, line []byte) error {
	var m rpcMessage
	if err := json.Unmarshal(line, &m); err != nil {
		if len(line) > 0 && line[0] == '[' {
			return s.fail(nil, &rpcError{Code: rpcInvalidRequest, Message: "batches are not part of MCP; send one message a line"})
		}
		return s.fail(nil, &rpcError{Code: rpcParseError, Message: "not JSON: " + err.Error()})
	}
	isRequest := m.ID != nil
	switch {
	case m.Method == "" && (m.Result != nil || m.Error != nil):
		return nil // the server sends no requests, so it expects no responses
	case m.JSONRPC != "2.0" || m.Method == "":
		if !isRequest {
			return nil
		}
		return s.fail(m.ID, &rpcError{Code: rpcInvalidRequest, Message: `a request has "jsonrpc": "2.0" and a method`})
	case !isRequest:
		return nil // notifications/initialized, notifications/cancelled of a call that ended, and others
	case !validID(m.ID):
		return s.fail(nil, &rpcError{Code: rpcInvalidRequest, Message: "a request's id is a string or a number"})
	}
	switch m.Method {
	case "initialize":
		return s.reply(m.ID, s.initialize(m.Params))
	case "ping":
		return s.reply(m.ID, struct{}{})
	case "tools/list":
		return s.reply(m.ID, map[string]any{"tools": s.list})
	case "tools/call":
		return s.callTool(ctx, m.ID, m.Params)
	}
	return s.fail(m.ID, &rpcError{Code: rpcMethodNotFound, Message: "Trady's MCP server has no method " + m.Method})
}

func (s *mcpServer) initialize(params json.RawMessage) map[string]any {
	var p struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	_ = json.Unmarshal(params, &p) // a client without a version gets the newest
	version := mcpVersions[0]
	for _, v := range mcpVersions {
		if v == p.ProtocolVersion {
			version = v
		}
	}
	return map[string]any{
		"protocolVersion": version,
		"capabilities":    map[string]any{"tools": map[string]bool{"listChanged": false}},
		"serverInfo":      map[string]string{"name": "trady", "title": "Trady", "version": Version},
		"instructions":    mcpInstructions,
	}
}

// callTool runs one tool. While it runs, the server reads on: it answers a
// ping, stops the call on notifications/cancelled for it (and then sends
// no answer, as MCP says), and keeps every other message for after.
func (s *mcpServer) callTool(ctx context.Context, id, params json.RawMessage) error {
	var p struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(params, &p); err != nil {
		return s.fail(id, &rpcError{Code: rpcInvalidParams, Message: "tools/call takes {\"name\": ..., \"arguments\": {...}}"})
	}
	t, ok := s.tools[p.Name]
	if !ok {
		return s.fail(id, tradyRPCError(out.Usage("Trady has no tool %q", p.Name).WithHint("see the tools with tools/list")))
	}
	args := map[string]json.RawMessage{}
	if len(p.Arguments) > 0 && string(p.Arguments) != "null" {
		if err := json.Unmarshal(p.Arguments, &args); err != nil {
			return s.fail(id, tradyRPCError(out.Usage("the arguments of %s are an object", p.Name).WithHint(toolHint)))
		}
	}
	type done struct {
		envelope json.RawMessage
		exit     int
	}
	cctx, cancel := context.WithCancel(ctx)
	defer cancel()
	result := make(chan done, 1)
	go func() {
		envelope, exit := t.call(cctx, args)
		result <- done{envelope, exit}
	}()
	lines, cancelled := s.lines, false
	for {
		select {
		case r := <-result:
			if cancelled {
				return nil
			}
			return s.reply(id, toolResult{Content: []toolContent{{Type: "text", Text: string(r.envelope)}},
				StructuredContent: r.envelope, IsError: r.exit != 0})
		case line, ok := <-lines:
			if !ok {
				lines = nil // the client closed stdin; the call ends on its own
				continue
			}
			var m rpcMessage
			if json.Unmarshal(line, &m) == nil {
				switch {
				case m.Method == "notifications/cancelled" && m.ID == nil && sameID(m.Params, id):
					cancelled = true
					cancel()
					continue
				case m.Method == "ping" && m.ID != nil:
					if err := s.reply(m.ID, struct{}{}); err != nil {
						return err
					}
					continue
				}
			}
			s.pending = append(s.pending, line)
		}
	}
}

// validID says whether id is a string or a number, as JSON-RPC wants it.
func validID(id json.RawMessage) bool {
	var v any
	if json.Unmarshal(id, &v) != nil {
		return false
	}
	switch v.(type) {
	case string, float64:
		return true
	}
	return false
}

// sameID says whether the requestId of a notifications/cancelled is id.
func sameID(params, id json.RawMessage) bool {
	var p struct {
		RequestID json.RawMessage `json:"requestId"`
	}
	if json.Unmarshal(params, &p) != nil || p.RequestID == nil {
		return false
	}
	var a, b bytes.Buffer
	return json.Compact(&a, p.RequestID) == nil && json.Compact(&b, id) == nil && bytes.Equal(a.Bytes(), b.Bytes())
}
