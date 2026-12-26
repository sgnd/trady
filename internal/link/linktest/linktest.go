// Package linktest is a stand-in yt-dlp for tests: the test binary itself,
// placed on PATH under the name yt-dlp. It never touches the network. It
// does what fake.json beside it says, and writes every call (its
// arguments, environment and working folder) to calls.jsonl beside it.
package linktest

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// File is a file the fake writes into its working folder.
type File struct {
	Name string `json:"name"`
	Body string `json:"body,omitempty"`
	Size int64  `json:"size,omitempty"` // a sparse file of this length, instead of Body
}

// Fake says what the stand-in does.
type Fake struct {
	Version string `json:"version,omitempty"` // printed for --version; 2026.12.12 when empty
	Files   []File `json:"files,omitempty"`
	Output  string `json:"output,omitempty"` // printed to stderr
	Exit    int    `json:"exit,omitempty"`
	HangMS  int    `json:"hang_ms,omitempty"` // wait this long before it ends
	Grow    bool   `json:"grow,omitempty"`    // write to source.mp4.part until it is stopped
	Child   bool   `json:"child,omitempty"`   // start a child that beats into child.beat until it is stopped
}

// Call is one run of the stand-in.
type Call struct {
	Args []string `json:"args"`
	Env  []string `json:"env"`
	Dir  string   `json:"dir"`
}

// Main runs the stand-in and exits when this process was started as
// yt-dlp. TestMain calls it first.
func Main() {
	base := strings.TrimSuffix(strings.ToLower(filepath.Base(os.Args[0])), ".exe")
	if base != "yt-dlp" {
		return
	}
	os.Exit(run())
}

func run() int {
	self := os.Args[0]
	home := filepath.Dir(self)
	if len(os.Args) > 1 && os.Args[1] == "--fake-child" {
		_ = os.WriteFile(filepath.Join(home, "child.pid"), []byte(fmt.Sprint(os.Getpid())), 0o600)
		for {
			f, err := os.OpenFile(filepath.Join(home, "child.beat"), os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
			if err == nil {
				fmt.Fprintln(f, time.Now().UnixNano())
				f.Close()
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	var fake Fake
	if b, err := os.ReadFile(filepath.Join(home, "fake.json")); err == nil {
		_ = json.Unmarshal(b, &fake)
	}
	dir, _ := os.Getwd()
	record(home, Call{Args: os.Args[1:], Env: os.Environ(), Dir: dir})
	if slices.Contains(os.Args[1:], "--version") {
		v := fake.Version
		if v == "" {
			v = "2026.12.12"
		}
		fmt.Println(v)
		return 0
	}
	if fake.Child {
		time.Sleep(200 * time.Millisecond) // after Trady put this process in its job
		c := exec.Command(self, "--fake-child")
		_ = c.Start()
	}
	for _, f := range fake.Files {
		p := filepath.Join(dir, f.Name)
		if f.Size > 0 {
			w, err := os.Create(p)
			if err != nil {
				return 9
			}
			_ = w.Truncate(f.Size)
			w.Close()
			continue
		}
		if err := os.WriteFile(p, []byte(f.Body), 0o600); err != nil {
			return 9
		}
	}
	fmt.Fprint(os.Stderr, fake.Output)
	if fake.Grow {
		w, err := os.Create(filepath.Join(dir, "source.mp4.part"))
		if err != nil {
			return 9
		}
		chunk := make([]byte, 64<<10)
		for {
			_, _ = w.Write(chunk)
			time.Sleep(10 * time.Millisecond)
		}
	}
	if fake.HangMS > 0 {
		time.Sleep(time.Duration(fake.HangMS) * time.Millisecond)
	}
	return fake.Exit
}

func record(home string, c Call) {
	b, _ := json.Marshal(c)
	f, err := os.OpenFile(filepath.Join(home, "calls.jsonl"), os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(append(b, '\n'))
}

// Install puts the stand-in in a new folder as yt-dlp (yt-dlp.exe on
// Windows), with fake as what it does, and returns the folder. The caller
// puts the folder on PATH.
func Install(t *testing.T, fake Fake) string {
	t.Helper()
	dir := t.TempDir()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	name := "yt-dlp"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	dst := filepath.Join(dir, name)
	if err := os.Link(self, dst); err != nil {
		if err := copyFile(self, dst); err != nil {
			t.Fatal(err)
		}
	}
	Set(t, dir, fake)
	return dir
}

// Set changes what the stand-in in dir does.
func Set(t *testing.T, dir string, fake Fake) {
	t.Helper()
	b, err := json.Marshal(fake)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "fake.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o700)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// StopChild ends the child the stand-in in dir started, if it still runs,
// so a failed test leaves no process behind.
func StopChild(dir string) {
	b, err := os.ReadFile(filepath.Join(dir, "child.pid"))
	if err != nil {
		return
	}
	var pid int
	if _, err := fmt.Sscan(string(b), &pid); err != nil || pid <= 0 {
		return
	}
	if p, err := os.FindProcess(pid); err == nil {
		_ = p.Kill()
		_ = p.Release()
	}
}

// Calls are the runs of the stand-in in dir, oldest first; none when it
// never ran.
func Calls(t *testing.T, dir string) []Call {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "calls.jsonl"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var calls []Call
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var c Call
		if err := json.Unmarshal([]byte(line), &c); err != nil {
			t.Fatal(err)
		}
		calls = append(calls, c)
	}
	return calls
}

// Has says whether the call's environment holds the variable name, in any
// case.
func (c Call) Has(name string) bool {
	return slices.ContainsFunc(c.Env, func(kv string) bool {
		n, _, _ := strings.Cut(kv, "=")
		return strings.EqualFold(n, name)
	})
}
