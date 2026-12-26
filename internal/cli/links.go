package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/sgnd/trady/internal/inventory"
	"github.com/sgnd/trady/internal/link"
	"github.com/sgnd/trady/internal/media"
	"github.com/sgnd/trady/internal/out"
	"github.com/sgnd/trady/internal/sealrow"
	"github.com/sgnd/trady/internal/store"
)

// `trady source add [NAME] LINK` fetches the one video of a YouTube or
// TikTok link with the yt-dlp the person installed (package link), when a
// person turned links on (config.go). The recording's NAME is only its
// label in the store: the video goes into a new folder named by a random
// ID, TRADY_HOME/sources/<id>/source.<ext>.

// linkLimits are the limits of a fetch; tests make them small.
var linkLimits = link.DefaultLimits

// isLinkWord says whether a word of `source add` is a link: not a file on
// disk, and starts with a scheme.
func isLinkWord(w string) bool { return !isFile(w) && link.LooksLikeLink(w) }

// linkFetch is what `source add LINK` says about the fetch: the link Trady
// built, the folder, and the whole call of yt-dlp.
type linkFetch struct {
	URL         string   `json:"url"`
	Host        string   `json:"host"`
	Folder      string   `json:"folder"`
	Command     []string `json:"command"`      // yt-dlp's path, then its arguments
	CommandLine string   `json:"command_line"` // the same call as a POSIX shell line
	KeepInfo    bool     `json:"keep_info"`
	Info        string   `json:"info,omitempty"`
	Subtitles   []string `json:"subtitles,omitempty"`
	Sent        string   `json:"sent"` // what went where
}

func (f *linkFetch) text(d sourceAddData) string {
	var b strings.Builder
	if d.dryRun {
		fmt.Fprintf(&b, "would fetch %s with yt-dlp into %s\n", f.URL, out.SafeText(f.Folder))
	} else {
		for _, s := range d.Sources {
			fmt.Fprintf(&b, "added %s (%s) %s\n", out.SafeText(s.Name), seconds(s), out.SafeText(s.Path))
		}
	}
	fmt.Fprintf(&b, "%s\nrun: %s\n", f.Sent, out.SafeText(f.CommandLine))
	if f.Info != "" {
		fmt.Fprintf(&b, "info: %s\n", out.SafeText(f.Info))
	}
	if !d.dryRun && len(d.Sources) == 1 {
		fmt.Fprintf(&b, "next: trady clip create %s", shellQuote(d.Sources[0].Name))
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// linkFailData is the data of LINK_FETCH_FAILED: the end of what yt-dlp
// printed, cleaned, in a field of its own, never in Trady's message.
type linkFailData struct {
	EngineOutput string `json:"engine_output"`
}

func (d linkFailData) Text() string {
	if d.EngineOutput == "" {
		return ""
	}
	return "yt-dlp printed:\n" + out.SafeText(d.EngineOutput)
}

func sourceAddLink(c call) int {
	var name, raw string
	switch {
	case len(c.pos) == 1:
		raw = c.pos[0]
	case len(c.pos) == 2 && !isFile(c.pos[0]) && !isLinkWord(c.pos[0]) && isLinkWord(c.pos[1]):
		name, raw = c.pos[0], c.pos[1]
	default:
		return c.fail(c.usage("give one link a call, alone or after its name, and no file with it: `trady source add [NAME] LINK`"))
	}
	if _, on, err := linksSetting(c.ctx); err != nil {
		return c.fail(storeErr(err))
	} else if !on {
		return c.fail(errc(codeLinksOnRequired, "links are off, so Trady adds no link"))
	}
	l, err := link.Parse(raw)
	if err != nil {
		var ie *link.InvalidError
		if errors.As(err, &ie) {
			return c.fail(errc(codeLinkInvalid, "%s", ie.Error()))
		}
		return c.fail(err)
	}
	if name == "" {
		name = l.DefaultName()
	}
	if err := checkName(c, name); err != nil {
		return c.fail(err)
	}
	if _, err := inventory.GetSource(c.ctx, name); err == nil {
		return c.fail(errc(codeSourceExists, "a recording named %q is in Trady's list already", name).
			WithHint("give it another name: `trady source add NAME " + link.Quote(l.URL) + "`"))
	} else if !isNotFound(err) {
		return c.fail(storeErr(err))
	}
	exe := link.Find()
	if exe == "" {
		return c.fail(errc(codeEngineMissing, "adding a link needs yt-dlp, which is not installed").
			WithHint("`trady engine install yt-dlp` shows how to install it"))
	}
	id, err := sealrow.NewID()
	if err != nil {
		return c.fail(err)
	}
	keep := c.on("--keep-info")
	dir := filepath.Join(store.Path(""), "sources", id)
	args := link.Args(l, keep)
	f := &linkFetch{URL: l.URL, Host: l.Host(), Folder: dir, KeepInfo: keep,
		Command: append([]string{exe}, args...), CommandLine: link.CommandLine(dir, exe, args),
		Sent: "the link and your IP address go to " + l.Host() + " (and to a proxy you set) through yt-dlp; nothing goes to Efolusi"}
	if c.on("--dry-run") {
		out.P.DryRun()
		out.P.Print(sourceAddData{Count: 1, Sources: []inventory.Source{{Name: name, Link: l.URL}}, Link: f, dryRun: true})
		return 0
	}
	if _, err := link.Check(c.ctx, exe); err != nil {
		return c.fail(errc(codeEngineFailed, "yt-dlp is not run: %s", out.SafeText(err.Error())).
			WithHint("update yt-dlp to " + link.Floor + " or newer: `trady engine install yt-dlp` shows how; `trady engine test yt-dlp` checks it"))
	}
	var probe inventory.Source
	res, err := link.Fetch(c.ctx, link.Request{Exe: exe, Link: l, Dir: dir, KeepInfo: keep, Limits: linkLimits,
		Probe: func(ctx context.Context, path string) float64 {
			pctx, cancel := media.WithTimeout(ctx)
			defer cancel()
			probe, _ = media.Probe(pctx, path)
			return probe.DurationSec
		}})
	var fe *link.FetchError
	switch {
	case errors.Is(err, link.ErrExists):
		return c.fail(errc(codeFileExists, "the folder %s is there already; nothing was touched", out.SafeText(dir)).
			WithHint("run it again: each run picks a new folder"))
	case errors.As(err, &fe):
		return out.P.FailData(errc(codeLinkFetchFailed, "%s", fe.Reason), linkFailData{EngineOutput: fe.Output})
	case err != nil:
		return c.fail(err)
	}
	f.Info, f.Subtitles = res.Info, res.Subtitles
	f.Sent = "the link and your IP address went to " + l.Host() + " (and to a proxy you set) through yt-dlp; nothing went to Efolusi"
	probe.Link = l.URL
	s, err := inventory.AddSource(c.ctx, name, res.File, probe)
	if err != nil {
		_ = os.RemoveAll(dir)
		if errors.Is(err, inventory.ErrConflict) {
			return c.fail(errc(codeSourceExists, "a recording named %q is in Trady's list already", name))
		}
		return c.fail(storeErr(err))
	}
	out.P.Print(sourceAddData{Count: 1, Sources: []inventory.Source{s}, Link: f})
	return 0
}
