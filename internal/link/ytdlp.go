package link

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

// Floor is the oldest yt-dlp Trady runs. It is the first release with the
// fixes of yt-dlp's security advisories and the certificate fix of its
// executables (docs/features/links.md says which).
const Floor = "2026.10.26"

// Find is the path of yt-dlp on PATH, or "" when it is not there.
func Find() string {
	p, err := exec.LookPath("yt-dlp")
	if err != nil {
		return ""
	}
	return p
}

// File is the name yt-dlp gives the video in the folder Trady made. The
// folder is the program's working folder, so the template holds nothing
// but this fixed name and yt-dlp's own extension field.
const File = "source"

// Args is the whole argument list for yt-dlp, after its path. Each option
// and its reason is in docs/features/links.md.
func Args(l Link, keepInfo bool) []string {
	args := []string{
		"--ignore-config",
		"--no-plugin-dirs",
		"--no-cookies",
		"--no-cookies-from-browser",
		"--no-exec",
		"--no-playlist",
		"--match-filters", fmt.Sprintf("!is_live & duration <= %d", MaxSeconds),
		"--max-filesize", "4G",
		"--socket-timeout", "30",
		"-f", "bv*[height<=?1080]+ba/b[height<=?1080]/wv*+ba/w",
		"--no-progress",
		"-o", File + ".%(ext)s",
	}
	if keepInfo {
		args = append(args, "--write-info-json", "--no-write-comments", "--write-subs", "--sub-langs", "all,-live_chat")
	}
	return append(args, "--", l.URL)
}

// envKeep are the variables yt-dlp gets from Trady's environment; on
// Windows envKeepWindows too, and the names match in any case there.
// The proxy variables are kept in either case: a proxy the person set is
// honoured. Everything else is left out, such as PYTHONPATH,
// SSLKEYLOGFILE, custom certificate files, tokens and TRADY_*.
var (
	envKeep        = []string{"PATH", "HOME", "TMPDIR", "LANG", "LC_ALL", "XDG_CACHE_HOME"}
	envProxy       = []string{"http_proxy", "https_proxy", "all_proxy", "no_proxy"}
	envKeepWindows = []string{"USERPROFILE", "APPDATA", "LOCALAPPDATA", "SystemRoot", "TEMP", "TMP", "PATHEXT", "ComSpec"}
)

// envSet are the variables Trady sets for yt-dlp: no colour codes, no
// plugins.
var envSet = []string{"NO_COLOR=1", "YTDLP_NO_PLUGINS=1"}

// Env is the environment for yt-dlp, from environ on the system goos.
func Env(environ []string, goos string) []string {
	keep := func(name string) bool {
		for _, k := range envProxy {
			if strings.EqualFold(name, k) {
				return true
			}
		}
		list := envKeep
		if goos == "windows" {
			list = append(append([]string{}, envKeep...), envKeepWindows...)
		}
		for _, k := range list {
			if name == k || goos == "windows" && strings.EqualFold(name, k) {
				return true
			}
		}
		return false
	}
	var env []string
	for _, kv := range environ {
		name, _, _ := strings.Cut(kv, "=")
		if name != "" && keep(name) {
			env = append(env, kv)
		}
	}
	return append(env, envSet...)
}

var versionShape = regexp.MustCompile(`^([0-9]{4}\.[0-9]{2}\.[0-9]{2})(\.[0-9]{6})?$`)

// ErrTooOld, ErrNotExe and ErrVersion say why a yt-dlp is not run.
var (
	ErrTooOld  = errors.New("yt-dlp is older than " + Floor)
	ErrNotExe  = errors.New("on Windows Trady runs only a yt-dlp that ends in .exe")
	ErrVersion = errors.New("yt-dlp did not answer with a version")
)

// ParseVersion reads the version yt-dlp prints: YYYY.MM.DD, or the
// nightly YYYY.MM.DD.HHMMSS, at least Floor.
func ParseVersion(out string) (string, error) {
	v := strings.TrimSpace(out)
	if i := strings.IndexByte(v, '\n'); i >= 0 {
		v = strings.TrimSpace(v[:i])
	}
	m := versionShape.FindStringSubmatch(v)
	if m == nil {
		return "", fmt.Errorf("%w: it printed %q", ErrVersion, Clean([]byte(v), 80))
	}
	// the date part has a fixed width, so text order is date order
	if m[1] < Floor {
		return v, fmt.Errorf("%w: it is %s", ErrTooOld, v)
	}
	return v, nil
}

// Check runs `yt-dlp --ignore-config --version` with the environment yt-dlp
// gets, and says its version. It refuses a yt-dlp older than Floor, and on
// Windows one that is not an .exe (a .cmd or .bat runs through cmd.exe).
func Check(ctx context.Context, exe string) (string, error) {
	if runtime.GOOS == "windows" && !strings.EqualFold(filepath.Ext(exe), ".exe") {
		return "", ErrNotExe
	}
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, exe, "--ignore-config", "--version") // #nosec G204 -- the person's yt-dlp from PATH, fixed arguments
	cmd.Env = Env(os.Environ(), runtime.GOOS)
	cmd.WaitDelay = time.Second
	b, err := cmd.Output()
	if cctx.Err() != nil {
		return "", fmt.Errorf("%w: no answer in 30 seconds", ErrVersion)
	}
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrVersion, err)
	}
	return ParseVersion(string(b))
}

// Quote quotes a word for a POSIX shell, in single quotes when it needs
// any, so a person can paste the command line and run the same call.
func Quote(s string) string {
	if s != "" && strings.IndexFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("/._-:=,@+", r))
	}) < 0 {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// CommandLine is the call as one POSIX shell line: into the folder, then
// yt-dlp with its arguments.
func CommandLine(dir, exe string, args []string) string {
	words := []string{"cd", Quote(dir), "&&", Quote(exe)}
	for _, a := range args {
		words = append(words, Quote(a))
	}
	return strings.Join(words, " ")
}
