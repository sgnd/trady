package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/sgnd/trady/internal/inventory"
	"github.com/sgnd/trady/internal/link"
	"github.com/sgnd/trady/internal/media"
	"github.com/sgnd/trady/internal/out"
	"github.com/sgnd/trady/internal/store"
)

// sourceAdd adds `NAME PATH`, or one recording per PATH named after its
// file. When the first of two words is a file, both are paths; when it is
// not a file but looks like a path, it is a missing file. Every path
// and name is checked before anything is added, so a bad one adds none.
func sourceAdd(c call) int {
	if len(c.pos) == 0 {
		return c.fail(c.usage("source add needs NAME PATH, PATH, or [NAME] LINK"))
	}
	if slices.ContainsFunc(c.pos, isLinkWord) {
		return sourceAddLink(c)
	}
	if c.on("--keep-info") {
		return c.fail(c.usage("--keep-info is for a link: `trady source add [NAME] LINK --keep-info`"))
	}
	type entry struct{ name, path string }
	var add []entry
	if len(c.pos) == 2 && !isFile(c.pos[0]) {
		if looksLikePath(c.pos[0]) {
			abs, _ := filepath.Abs(c.pos[0])
			return c.fail(errc(codeFileNotFound, "no file at %s", pathLine(abs)).
				WithHint("give NAME PATH, or the paths of files that are there"))
		}
		add = []entry{{c.pos[0], c.pos[1]}}
	} else {
		for _, p := range c.pos {
			add = append(add, entry{"", p})
		}
	}
	taken := map[string]bool{}
	for i, e := range add {
		if e.path == "" { // Abs would make it the current folder
			return c.fail(c.usage("source add: the path is empty; give the path of a recording"))
		}
		abs, err := filepath.Abs(e.path)
		if err != nil {
			return c.fail(err)
		}
		st, err := os.Stat(abs)
		switch {
		case err != nil:
			return c.fail(errc(codeFileNotFound, "no file at %s", pathLine(abs)))
		case st.IsDir():
			return c.fail(errc(codeFileNotFound, "%s is a folder; give the recordings in it", pathLine(abs)).
				WithHint("give the files, for example `trady source add ./talks/*.mp4`"))
		}
		if e.name == "" {
			e.name = strings.TrimSuffix(filepath.Base(abs), filepath.Ext(abs))
		}
		if err := checkName(c, e.name); err != nil {
			return c.fail(err)
		}
		_, err = inventory.GetSource(c.ctx, e.name)
		if err == nil || taken[e.name] {
			return c.fail(errc(codeSourceExists, "a recording named %q is in Trady's list already", e.name).
				WithHint("give it another name: `trady source add NAME " + fileQuote(abs) + "`" + fileNote(abs)))
		}
		if !isNotFound(err) {
			return c.fail(storeErr(err))
		}
		taken[e.name] = true
		add[i] = entry{e.name, abs}
	}
	if c.on("--dry-run") {
		out.P.DryRun()
		d := sourceAddData{Sources: []inventory.Source{}, dryRun: true}
		for _, e := range add {
			d.Sources = append(d.Sources, inventory.Source{Name: e.name, Path: e.path})
		}
		d.Count = len(d.Sources)
		out.P.Print(d)
		return 0
	}
	// the store is opened first, so a store or passphrase problem is
	// reported as such; then every file is read before any is added, so a
	// file that is no recording stops the command with nothing added.
	// Ready makes the store when there is none, so a refused first add
	// leaves an empty store behind; that store is what the next add uses.
	if err := inventory.Ready(c.ctx); err != nil {
		return c.fail(storeErr(err))
	}
	probes := make([]inventory.Source, len(add))
	for i, e := range add {
		pctx, cancel := media.WithTimeout(c.ctx)
		probe, err := media.Probe(pctx, e.path)
		cancel()
		if errors.Is(err, media.ErrNotMedia) {
			return c.fail(errc(codeFileUnsupported, "%s is not a recording Trady can cut (%v); nothing was added", pathLine(e.path), pathLine(err.Error())))
		}
		if errors.Is(err, media.ErrUnreadable) {
			return c.fail(errc(codeFileNotFound, "Trady cannot open %s (%s); nothing was added", pathLine(e.path),
				out.SafeText(strings.TrimPrefix(err.Error(), media.ErrUnreadable.Error()+": "))).
				WithHint("check that you may read the file, then add it again"))
		}
		if errors.Is(err, media.ErrProbeFailed) {
			return c.fail(errc(codeEngineFailed, "ffprobe stopped while it read %s (%s); nothing was added", pathLine(e.path), pathLine(err.Error())).
				WithHint("`ffprobe FILE` shows why; `trady engine test ffmpeg` checks ffprobe"))
		}
		if err != nil {
			return c.fail(err)
		}
		probes[i] = probe
	}
	d := sourceAddData{Sources: []inventory.Source{}}
	for i, e := range add {
		s, err := inventory.AddSource(c.ctx, e.name, e.path, probes[i])
		if errors.Is(err, inventory.ErrConflict) {
			return c.fail(errc(codeSourceExists, "a recording named %q is in Trady's list already", e.name))
		}
		if err != nil {
			return c.fail(storeErr(err))
		}
		d.Sources = append(d.Sources, s)
	}
	d.Count = len(d.Sources)
	out.P.Print(d)
	return 0
}

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

// mediaExts are the file endings of the recordings trady is given most.
var mediaExts = map[string]bool{
	".mp4": true, ".m4v": true, ".mov": true, ".mkv": true, ".webm": true, ".avi": true,
	".mpg": true, ".mpeg": true, ".ts": true, ".flv": true, ".wmv": true,
	".mp3": true, ".m4a": true, ".wav": true, ".aac": true, ".flac": true, ".ogg": true, ".opus": true,
}

// looksLikePath says whether a word that is not a file was meant as one: it
// has a folder separator or a recording's file ending. In `source add A B`
// such an A is a missing file, not the name of B.
func looksLikePath(w string) bool {
	return strings.ContainsRune(w, '/') || strings.ContainsRune(w, filepath.Separator) ||
		mediaExts[strings.ToLower(filepath.Ext(w))]
}

type sourceAddData struct {
	Count   int                `json:"count"`
	Sources []inventory.Source `json:"sources"`
	Link    *linkFetch         `json:"link,omitempty"` // only for a link
	dryRun  bool
}

func (d sourceAddData) Text() string {
	var b strings.Builder
	if d.Link != nil {
		return d.Link.text(d)
	}
	if d.dryRun {
		for _, s := range d.Sources {
			fmt.Fprintf(&b, "would add %s: %s\n", out.SafeText(s.Name), pathLine(s.Path))
		}
		return strings.TrimSuffix(b.String(), "\n")
	}
	for _, s := range d.Sources {
		fmt.Fprintf(&b, "added %s (%s) %s\n", out.SafeText(s.Name), seconds(s), pathLine(s.Path))
	}
	if len(d.Sources) == 1 {
		fmt.Fprintf(&b, "next: trady clip create %s", shellQuote(d.Sources[0].Name))
	}
	return strings.TrimSuffix(b.String(), "\n")
}

func seconds(s inventory.Source) string {
	if s.DurationSec <= 0 {
		return "length unknown"
	}
	return fmt.Sprintf("%.1f s", s.DurationSec)
}

type sourceListData struct {
	Count   int                `json:"count"`
	Sources []inventory.Source `json:"sources"`
}

func (d sourceListData) Text() string {
	if d.Count == 0 {
		return "no recordings yet: trady source add NAME PATH"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%-20s %10s  %s\n", "NAME", "SECONDS", "PATH")
	for _, s := range d.Sources {
		length := "-" // not known: added without ffprobe
		if s.DurationSec > 0 {
			length = fmt.Sprintf("%.1f", s.DurationSec)
		}
		fmt.Fprintf(&b, "%-20s %10s  %s\n", out.SafeText(s.Name), length, pathLine(s.Path))
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// listSources prints the recordings for `trady list` and `trady source list`.
func listSources(c call) int {
	if err := c.want(); err != nil {
		return c.fail(err)
	}
	n, lerr := c.limit()
	if lerr != nil {
		return c.fail(lerr)
	}
	list, err := inventory.ListSources(c.ctx)
	if err != nil {
		return c.fail(storeErr(err))
	}
	list = limited(list, n)
	out.P.Print(sourceListData{Count: len(list), Sources: list})
	return 0
}

func sourceList(c call) int { return listSources(c) }

func cmdList(c call) int { return listSources(c) }

// findSource checks the words of a command that takes NAME and then the
// words in more, and finds the recording NAME.
func findSource(c call, more ...string) (inventory.Source, error) {
	if err := c.want(append([]string{"NAME"}, more...)...); err != nil {
		return inventory.Source{}, err
	}
	s, err := inventory.GetSource(c.ctx, c.pos[0])
	if err != nil {
		return inventory.Source{}, sourceErr(c.pos[0], err)
	}
	return s, nil
}

type sourceShowData struct {
	Source        inventory.Source `json:"source"`
	HasTranscript bool             `json:"has_transcript"`
	MomentCount   int              `json:"moment_count"`
	PickedCount   int              `json:"picked_count"`
	ClipCount     int              `json:"clip_count"`
}

func (d sourceShowData) Text() string {
	s := d.Source
	var b strings.Builder
	length := seconds(s)
	if s.DurationSec <= 0 {
		length = "unknown"
	}
	fmt.Fprintf(&b, "name: %s\npath: %s\nlength: %s\n", out.SafeText(s.Name), pathLine(s.Path), length)
	if s.Link != "" {
		fmt.Fprintf(&b, "link: %s\n", out.SafeText(s.Link))
	}
	if s.Width > 0 {
		fmt.Fprintf(&b, "video: %dx%d %s\n", s.Width, s.Height, out.SafeText(s.Codec))
	}
	if s.ProbeNote != "" {
		fmt.Fprintf(&b, "note: %s\n", pathLine(s.ProbeNote))
	}
	t := "none: trady transcript create " + shellQuote(s.Name)
	if d.HasTranscript {
		t = "yes: trady transcript read " + shellQuote(s.Name)
	}
	fmt.Fprintf(&b, "transcript: %s\nmoments: %d (%d picked)\nclips: %d", t, d.MomentCount, d.PickedCount, d.ClipCount)
	return b.String()
}

func sourceShow(c call) int {
	s, err := findSource(c)
	if err != nil {
		return c.fail(err)
	}
	d := sourceShowData{Source: s}
	if _, err = inventory.GetTranscript(c.ctx, s.ID); err == nil {
		d.HasTranscript = true
	} else if !isNotFound(err) {
		return c.fail(storeErr(err))
	}
	moments, err := inventory.ListMoments(c.ctx, s.ID)
	if err != nil {
		return c.fail(storeErr(err))
	}
	for _, m := range moments {
		if m.Picked {
			d.PickedCount++
		}
	}
	clips, err := inventory.ListClips(c.ctx, s.ID)
	if err != nil {
		return c.fail(storeErr(err))
	}
	d.MomentCount, d.ClipCount = len(moments), len(clips)
	out.P.Print(d)
	return 0
}

type removedData struct {
	Source  string `json:"source"`
	Removed string `json:"removed"`
	Count   int    `json:"removed_count"`
	// Folder is the folder Trady made for a recording fetched from a link,
	// removed (or, in a dry run, to be removed) with it
	Folder string `json:"folder_removed,omitempty"`
	note   string
}

func (d removedData) Text() string { return d.note }

func sourceRemove(c call) int {
	s, err := findSource(c)
	if err != nil {
		return c.fail(err)
	}
	if err := sourceBusy(c.ctx, s); err != nil {
		return c.fail(err)
	}
	if c.on("--dry-run") {
		out.P.DryRun()
		moments, err := inventory.ListMoments(c.ctx, s.ID)
		if err != nil {
			return c.fail(storeErr(err))
		}
		clips, err := inventory.ListClips(c.ctx, s.ID)
		if err != nil {
			return c.fail(storeErr(err))
		}
		_, terr := inventory.GetTranscript(c.ctx, s.ID)
		d := removedData{Source: s.Name, Removed: "source", Count: 1,
			note: fmt.Sprintf("would remove %s from Trady's list, with %s, %s and %s; files on disk would stay",
				out.SafeText(s.Name), map[bool]string{true: "its transcript", false: "no transcript"}[terr == nil], plural(len(moments), "moment"), plural(len(clips), "clip record"))}
		if s.Link != "" {
			dir, err := link.FetchedFolder(fetchedRoot(), s.Path)
			switch {
			case err == nil:
				d.Folder = dir
				d.note += ", but the folder Trady made for the link, " + pathLine(dir) + ", would be removed with the video in it"
			case errors.Is(err, link.ErrGone):
			default:
				d.note += "; the folder of the link would stay: " + pathLine(err.Error())
			}
		}
		out.P.Print(d)
		return 0
	}
	if err := inventory.RemoveSource(c.ctx, s.ID); err != nil {
		return c.fail(sourceErr(s.Name, err))
	}
	d := removedData{Source: s.Name, Removed: "source", Count: 1,
		note: "removed " + out.SafeText(s.Name) + " and its transcript, moments and clips from Trady's list; files on disk are untouched"}
	if s.Link != "" {
		dir, err := link.RemoveFetched(fetchedRoot(), s.Path)
		switch {
		case err == nil:
			d.Folder = dir
			d.note = "removed " + out.SafeText(s.Name) + " and its transcript, moments and clips from Trady's list, and the folder Trady made for the link, " + pathLine(dir) + "; clips you cut stay"
		case errors.Is(err, link.ErrGone):
		case dir != "":
			d.note += ", but the folder of the link, " + pathLine(dir) + ", could not be removed: " + pathLine(err.Error())
		default:
			d.note += "; the folder of the link was left on disk: " + pathLine(err.Error())
		}
	}
	out.P.Print(d)
	return 0
}

// fetchedRoot is the folder Trady makes link folders in.
func fetchedRoot() string { return filepath.Join(store.Path(""), "sources") }
