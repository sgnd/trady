package main

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// `trady agent mcp start` is an MCP server on stdin and stdout, as an MCP
// client starts it: it answers initialize, tools/list and tools/call, a
// tool changes what its command changes, stdout carries only JSON-RPC
// lines, and the server ends with exit 0 when stdin closes.
func TestMCPServerEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the binary")
	}
	home := t.TempDir()
	media := filepath.Join(home, "ep.mp4")
	if err := os.WriteFile(media, []byte("not really a video"), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(buildBinary(t), "agent", "mcp", "start")
	cmd.Env = append(os.Environ(), "TRADY_HOME="+home,
		"TRADY_VAULT_PASS=4f1c9a0e7b2d58c3a6e09f1b7d4c2a8e5b0f3d6c9a1e4b7d0c3f6a9e2b5d8c1f", "PATH="+stubProbePath(t))
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan error, 1)
	waiting := false
	t.Cleanup(func() {
		_ = stdin.Close()
		if !waiting {
			go func() { ended <- cmd.Wait() }()
		}
		select {
		case <-ended:
		case <-time.After(30 * time.Second):
			_ = cmd.Process.Kill()
			<-ended
		}
	})
	lines := bufio.NewScanner(stdout)
	lines.Buffer(make([]byte, 64*1024), 16<<20)
	send := func(msg string) {
		t.Helper()
		if _, err := io.WriteString(stdin, msg+"\n"); err != nil {
			t.Fatal(err)
		}
	}
	recv := func(id float64) map[string]any {
		t.Helper()
		if !lines.Scan() {
			t.Fatalf("no answer: %v; stderr %q", lines.Err(), stderr.String())
		}
		m := map[string]any{}
		if err := json.Unmarshal(lines.Bytes(), &m); err != nil || m["jsonrpc"] != "2.0" || m["id"] != id {
			t.Fatalf("answer %q, want JSON-RPC id %v", lines.Bytes(), id)
		}
		return m
	}
	envelope := func(m map[string]any) map[string]any {
		t.Helper()
		r, _ := m["result"].(map[string]any)
		env, _ := r["structuredContent"].(map[string]any)
		if env == nil {
			t.Fatalf("no envelope: %v", m)
		}
		return env
	}

	send(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`)
	if r, _ := recv(1)["result"].(map[string]any); r["protocolVersion"] != "2025-06-18" {
		t.Fatalf("initialize: %v", r)
	}
	send(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	send(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	r, _ := recv(2)["result"].(map[string]any)
	if tools, _ := r["tools"].([]any); len(tools) < 20 {
		t.Fatalf("tools/list: %d tools", len(tools))
	}
	send(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"moment_add","arguments":{"name":"nosuch","start":1,"end":10}}}`)
	if env := envelope(recv(3)); env["ok"] != false || env["error"].(map[string]any)["code"] != "SOURCE_NOT_FOUND" {
		t.Fatalf("moment_add on no recording: %v", env)
	}
	send(`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"source_add","arguments":{"name":"ep1","path":` + quote(media) + `}}}`)
	if env := envelope(recv(4)); env["ok"] != true {
		t.Fatalf("source_add: %v", env)
	}
	send(`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"source_list","arguments":{}}}`)
	if env := envelope(recv(5)); env["data"].(map[string]any)["count"] != 1.0 {
		t.Fatalf("source_list: %v", env)
	}

	_ = stdin.Close()
	if lines.Scan() {
		t.Errorf("a line after the last answer: %q", lines.Bytes())
	}
	waiting = true
	go func() { ended <- cmd.Wait() }()
	select {
	case err := <-ended:
		ended <- err
		if err != nil || stderr.Len() != 0 {
			t.Errorf("exit %v, stderr %q; want exit 0 and nothing on stderr", err, stderr.String())
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the server did not end when stdin closed")
	}
}

func quote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
