package cli

import (
	"context"
	"fmt"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/sgnd/trady/internal/link"
	"github.com/sgnd/trady/internal/media"
	"github.com/sgnd/trady/internal/out"
	"github.com/sgnd/trady/internal/store"
)

// trady downloads nothing and installs nothing: `engine install` and
// `model install` say where a program or a model comes from and print the
// command for this system; the person runs it. The binary has no network
// code (TestNoNetworkCode); with links on, the person's yt-dlp fetches a
// link as a separate program (package link).

// engine is a program trady runs and never ships.
type engine struct {
	Name     string            `json:"name"`
	NeededBy string            `json:"needed_by"`
	Source   string            `json:"source"`
	Licence  string            `json:"licence"`
	Size     string            `json:"size"`
	install  map[string]string // the command for each system, by GOOS
	// find gives the path of the engine's main program, and the name of a
	// program of it that is missing ("" when it is all there)
	find func() (path, missing string)
	// probes are the commands that show it works, each with a word its
	// output holds
	probes [][]string
	// check, when set, is engine test's check instead of probes: it gives
	// the version, or why the program is not run
	check func(ctx context.Context, path string) (string, error)
	// forLinks: only `source add LINK` needs it, so doctor asks for it
	// only when links are on
	forLinks bool
}

var engines = []engine{
	{
		Name: "ffmpeg", NeededBy: "clip create and transcript create; its ffprobe reads the length of a recording",
		Source:  "https://ffmpeg.org, through the system's package manager",
		Licence: "LGPL-2.1-or-later for FFmpeg itself; packaged builds have GPL parts and are GPL (Homebrew's is GPL-3.0-or-later)",
		Size:    "the package manager shows it before it installs",
		install: map[string]string{"darwin": macFFmpeg, "linux": "sudo apt install ffmpeg", "windows": "winget install Gyan.FFmpeg"},
		find: func() (string, string) {
			ff, fp := media.LookPath()
			switch {
			case ff == "":
				return "", "ffmpeg"
			case fp == "":
				return ff, "ffprobe"
			}
			return ff, ""
		},
		probes: [][]string{{"ffmpeg", "-version", "ffmpeg version"}, {"ffprobe", "-version", "ffprobe version"}},
	},
	{
		Name: "whisper-cli", NeededBy: "transcript create, and the captions of clip create",
		Source:  "https://github.com/ggml-org/whisper.cpp",
		Licence: "MIT",
		Size:    "the package manager shows it before it installs; the Windows zip is listed on the releases page",
		install: map[string]string{
			"darwin":  "brew install whisper-cpp",
			"linux":   "git clone https://github.com/ggml-org/whisper.cpp && cd whisper.cpp && cmake -B build && cmake --build build -j --config Release, then put build/bin/whisper-cli on your PATH",
			"windows": "download whisper-bin-x64.zip from https://github.com/ggml-org/whisper.cpp/releases, unzip it, and put whisper-cli.exe in a folder on your PATH",
		},
		find: func() (string, string) {
			if p := media.WhisperPath(); p != "" {
				return p, ""
			}
			return "", "whisper-cli"
		},
		probes: [][]string{{"whisper-cli", "-h", "usage"}},
	},
	{
		Name: "yt-dlp", NeededBy: "source add LINK, only when links are on (`trady config set links on`); version " + link.Floor + " or newer",
		Source:  "https://github.com/yt-dlp/yt-dlp",
		Licence: "Unlicense for yt-dlp itself; its executables bundle parts under other licences",
		Size:    "the package manager shows it before it installs",
		install: map[string]string{"darwin": "brew install yt-dlp", "linux": "pipx install yt-dlp", "windows": "winget install yt-dlp.yt-dlp"},
		find: func() (string, string) {
			if p := link.Find(); p != "" {
				return p, ""
			}
			return "", "yt-dlp"
		},
		check:    link.Check,
		forLinks: true,
	},
}

// macFFmpeg is the one macOS line for ffmpeg, in help, doctor and docs.
// Homebrew's ffmpeg has no libass, so it cannot burn captions in; its
// ffmpeg-full has, and is keg-only, so its folder goes first on PATH.
const macFFmpeg = `brew install ffmpeg-full && export PATH="$(brew --prefix ffmpeg-full)/bin:$PATH"`

// libassHint is how to get an ffmpeg that burns captions in, by GOOS.
var libassHint = map[string]string{
	"darwin":  macFFmpeg,
	"linux":   "sudo apt install ffmpeg (the Debian and Ubuntu package has libass)",
	"windows": "winget install Gyan.FFmpeg (that build has libass)",
}

func installCommand(m map[string]string, goos string) string {
	if c, ok := m[goos]; ok {
		return c
	}
	return m["linux"]
}

func findEngine(name string) (engine, bool) {
	i := slices.IndexFunc(engines, func(e engine) bool { return e.Name == name })
	if i < 0 {
		return engine{}, false
	}
	return engines[i], true
}

func engineNames() string {
	var names []string
	for _, e := range engines {
		names = append(names, e.Name)
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

// engineRow is one engine as `engine list` and `doctor` show it.
type engineRow struct {
	Name  string `json:"name"`
	Found bool   `json:"found"`
	Path  string `json:"path,omitempty"`
	Note  string `json:"note,omitempty"`
	Next  string `json:"next,omitempty"` // the command that installs or fixes it
}

// engineRows looks for every engine on this computer. ffmpeg without the
// ass filter is found, with a note and the command for one that has it.
func engineRows(ctx context.Context) []engineRow {
	var rows []engineRow
	for _, e := range engines {
		path, missing := e.find()
		r := engineRow{Name: e.Name, Found: missing == "", Path: path}
		switch {
		case missing != "" && missing != e.Name:
			r.Note = missing + " is missing; it comes with " + e.Name
			r.Next = installCommand(e.install, runtime.GOOS)
		case missing != "":
			r.Next = installCommand(e.install, runtime.GOOS)
			if e.forLinks {
				r.Note = "needed only for links: `trady config set links on`, then `trady source add LINK`"
			}
		case e.Name == "ffmpeg" && !media.CanBurnCaptions(ctx):
			r.Note = libassNote
			r.Next = installCommand(libassHint, runtime.GOOS)
		}
		rows = append(rows, r)
	}
	return rows
}

// libassNote says what an ffmpeg without the ass filter means for clips.
const libassNote = "this ffmpeg has no ass filter (libass): captions and headings are not burned into clips; captions are saved as an .srt beside each clip"

type engineListData struct {
	Engines []engineRow `json:"engines"`
}

func (d engineListData) Text() string {
	var b strings.Builder
	for _, r := range d.Engines {
		state := "missing"
		if r.Found {
			state = out.SafeText(r.Path)
		}
		fmt.Fprintf(&b, "%-12s %s\n", r.Name, state)
		if r.Note != "" {
			fmt.Fprintf(&b, "  note: %s\n", r.Note)
		}
		if r.Next != "" {
			fmt.Fprintf(&b, "  next: %s\n", r.Next)
		}
	}
	return strings.TrimSuffix(b.String(), "\n")
}

func engineList(c call) int {
	if err := c.want(); err != nil {
		return c.fail(err)
	}
	out.P.Print(engineListData{Engines: engineRows(c.ctx)})
	return 0
}

// engineArgs are the engines a command names, or all of them.
func engineArgs(c call) ([]engine, *out.Error) {
	if len(c.pos) == 0 {
		return engines, nil
	}
	var list []engine
	for _, name := range c.pos {
		e, ok := findEngine(name)
		if !ok {
			return nil, c.usage("Trady knows no engine %q; it knows %s", name, engineNames())
		}
		list = append(list, e)
	}
	return list, nil
}

type engineTestRow struct {
	Name    string `json:"name"`
	Works   bool   `json:"works"`
	Path    string `json:"path,omitempty"`
	Version string `json:"version,omitempty"`
	Note    string `json:"note,omitempty"`
}

type engineTestData struct {
	Engines []engineTestRow `json:"engines"`
}

func (d engineTestData) Text() string {
	var b strings.Builder
	for _, r := range d.Engines {
		state := "works: " + out.SafeText(r.Version)
		if !r.Works {
			state = "does not work: " + out.SafeText(r.Note)
		}
		fmt.Fprintf(&b, "%-12s %s\n", r.Name, state)
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// engineTest runs each engine once (ffmpeg -version, whisper-cli -h,
// yt-dlp --ignore-config --version) to see that it starts and answers. A
// missing one is ENGINE_MISSING (exit 3), one that does not answer, or a
// yt-dlp older than link.Floor, ENGINE_FAILED (exit 1). A missing yt-dlp
// counts only when it is named or links are on.
func engineTest(c call) int {
	list, uerr := engineArgs(c)
	if uerr != nil {
		return c.fail(uerr)
	}
	d := engineTestData{Engines: []engineTestRow{}}
	var missing, broken []string
	for _, e := range list {
		path, gone := e.find()
		row := engineTestRow{Name: e.Name, Path: path}
		if gone != "" && e.forLinks && len(c.pos) == 0 && !linksOn(c.ctx) {
			// nothing needs it while links are off
			row.Note = gone + " is not installed; only links need it"
			d.Engines = append(d.Engines, row)
			continue
		}
		if gone != "" {
			row.Note = gone + " is not installed"
			missing = append(missing, e.Name)
			d.Engines = append(d.Engines, row)
			continue
		}
		row.Works = true
		if e.check != nil {
			v, err := e.check(c.ctx, path)
			if err != nil {
				row.Works, row.Note = false, err.Error()
				broken = append(broken, e.Name)
			}
			row.Version = v
			d.Engines = append(d.Engines, row)
			continue
		}
		for _, p := range e.probes {
			first, err := probe(c.ctx, p[0], p[1], p[2])
			if err != nil {
				row.Works, row.Note = false, err.Error()
				broken = append(broken, e.Name)
				break
			}
			if row.Version == "" {
				row.Version = first
			}
		}
		d.Engines = append(d.Engines, row)
	}
	switch {
	case len(missing) > 0:
		return out.P.FailData(errc(codeEngineMissing, "%s not installed", strings.Join(missing, " and ")+isOrAre(missing)).
			WithHint("`trady engine install "+missing[0]+"` shows how to install it"), d)
	case len(broken) > 0:
		return out.P.FailData(errc(codeEngineFailed, "%s did not answer", strings.Join(broken, " and ")).
			WithHint("install it again: `trady engine install "+broken[0]+"` shows how"), d)
	}
	out.P.Print(d)
	return 0
}

func isOrAre(list []string) string {
	if len(list) == 1 {
		return " is"
	}
	return " are"
}

// probe runs name with arg and says the first line of what it printed. It
// fails when the program fails, takes more than 10 seconds, or its output
// lacks want.
func probe(ctx context.Context, name, arg, want string) (string, error) {
	path, err := exec.LookPath(name)
	if err != nil {
		return "", fmt.Errorf("%s is not on PATH", name)
	}
	pctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(pctx, path, arg) // #nosec G204 -- a program trady knows, a fixed argument
	cmd.Env = store.ChildEnv()
	cmd.WaitDelay = time.Second
	b, err := cmd.CombinedOutput()
	if pctx.Err() != nil {
		return "", fmt.Errorf("%s %s gave no answer in 10 seconds", name, arg)
	}
	if err != nil || !strings.Contains(strings.ToLower(string(b)), want) {
		return "", fmt.Errorf("%s %s failed: %v", name, arg, err)
	}
	return strings.TrimSpace(strings.SplitN(strings.TrimSpace(string(b)), "\n", 2)[0]), nil
}

// engineInfo is what `engine install` says: where the engine comes from and
// the command that installs it here. trady runs none of it.
type engineInfo struct {
	engine
	System  string `json:"system"`
	Command string `json:"command"`
	Then    string `json:"then"`
}

func (d engineInfo) Text() string {
	return fmt.Sprintf("%s: needed by %s\nsource: %s\nlicence: %s\nsize: %s\nto install it on %s, run:\n  %s\nthen check it: %s\ntrady downloads and installs nothing itself",
		d.Name, d.NeededBy, d.Source, d.Licence, d.Size, d.System, d.Command, d.Then)
}

// engineInstall prints where an engine comes from and the command that
// installs it on this system. It downloads nothing and changes nothing;
// a person runs the command.
func engineInstall(c call) int {
	if err := c.want("NAME"); err != nil {
		return c.fail(err)
	}
	e, ok := findEngine(c.pos[0])
	if !ok {
		return c.fail(c.usage("Trady knows no engine %q; it knows %s", c.pos[0], engineNames()))
	}
	dry := c.on("--dry-run")
	if isAgent() && !dry {
		return c.fail(out.NeedsPerson("engine install"))
	}
	if dry {
		out.P.DryRun()
	}
	out.P.Print(engineInfo{engine: e, System: runtime.GOOS, Command: installCommand(e.install, runtime.GOOS),
		Then: "trady engine test " + e.Name})
	return 0
}
