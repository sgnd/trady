package cli

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/sgnd/trady/internal/inventory"
	"github.com/sgnd/trady/internal/media"
	"github.com/sgnd/trady/internal/out"
	"github.com/sgnd/trady/internal/store"
)

// clipCreate is the one-line journey (spec exception E1) as a long run:
// the worker makes the transcript when whisper.cpp is here and there is
// none, the moments when there are none, then cuts one clip per moment
// with burned captions. ffmpeg is checked before the run starts.
func clipCreate(c call) int {
	src, err := findSource(c)
	if err != nil {
		return c.fail(err)
	}
	if c.vals["--attach"] != "" {
		return attachRun(c, src)
	}
	if err := noAttachFlags(c); err != nil {
		return c.fail(err)
	}
	wait, werr := c.wait()
	if werr != nil {
		return c.fail(werr)
	}
	if ff, _ := media.LookPath(); ff == "" {
		return c.fail(errc(codeEngineMissing, "cutting clips of %s needs ffmpeg, which is not installed", src.Name).
			WithHint("`trady engine install ffmpeg` shows how to install it; then run `trady clip create " + shellQuote(src.Name) + "` again"))
	}
	outDir := c.vals["--to"]
	if outDir == "" {
		outDir = filepath.Join(store.Path(""), "exports", src.ID)
	}
	abs, err := filepath.Abs(outDir)
	if err != nil {
		return c.fail(err)
	}
	flags := map[string]string{"--to": abs}
	if c.on("--dry-run") {
		return planRun(c, src, flags, "cuts the clips of "+out.SafeText(src.Name)+" into "+out.SafeText(abs))
	}
	return startRun(c, src, flags, wait)
}

// noAttachFlags refuses the flags that need --attach on a command without it.
func noAttachFlags(c call) *out.Error {
	for _, f := range []string{"--offset", "--stop", "--remove"} {
		if _, ok := c.vals[f]; ok {
			return c.usage("%s goes with --attach ID", f)
		}
	}
	return nil
}

// clipWork cuts the clips of a run of `clip create`. A new run replaces
// the clip records of the last one. 0 of N clips cut is a failure, and k
// of N is partial: both end with RENDER_FAILED.
func clipWork(ctx context.Context, src inventory.Source, flags map[string]string, log *runLog) workResult {
	ffmpeg, _ := media.LookPath()
	if ffmpeg == "" {
		return failed(errc(codeEngineMissing, "cutting clips needs ffmpeg, which is not installed"))
	}
	outDir := flags["--to"]
	segs, captionNote, newTranscript := captionsFor(ctx, src, log)
	// moments scored before this transcript existed do not come from it
	log.step(ctx, "choosing moments")
	moments, selection, err := chooseMoments(ctx, src, segs, newTranscript)
	if err != nil {
		return failed(storeErr(err))
	}
	if err := inventory.ClearClips(ctx, src.ID); err != nil {
		return failed(storeErr(err))
	}
	rendered := 0
	for i, m := range moments {
		if ctx.Err() != nil {
			break
		}
		log.step(ctx, "cutting clip %d of %d (moment %s, %.1f to %.1f s)", i+1, len(moments), shortID(m.ID), m.StartSec, m.EndSec)
		cl := inventory.Clip{SourceID: src.ID, MomentID: m.ID, Status: "pending"}
		clipPath := filepath.Join(outDir, shortID(m.ID)+".mp4")
		pctx, cancel := media.WithTimeout(ctx)
		caps := media.Captions{
			ASS: media.ASS(segs, m.StartSec, m.EndSec, src.Width, src.Height),
			SRT: media.SRT(segs, m.StartSec, m.EndSec),
		}
		burned, err := media.Cut(pctx, src.Path, m.StartSec, m.EndSec, clipPath, caps)
		cancel()
		if err != nil {
			cl.Status = "failed"
			cl.Note = err.Error()
			log.line("clip %d failed: %s", i+1, out.SafeText(cl.Note))
		} else {
			cl.Status = "rendered"
			cl.Path = clipPath
			rendered++
			log.line("clip %d: %s", i+1, out.SafeText(clipPath))
			if note := noLibassNote(caps, burned, clipPath); note != "" {
				cl.Note = note
				captionNote = "this ffmpeg has no ass filter (libass), so captions are not burned in; each clip with speech has an .srt beside it; see `trady doctor`"
			}
		}
		if _, err := inventory.AddClip(ctx, cl); err != nil {
			return failed(storeErr(err))
		}
	}
	d := clipCreateData{Source: src.Name, MomentCount: len(moments), Rendered: rendered,
		OutDir: outDir, Captions: captionNote, Selection: selection}
	msg := fmt.Sprintf("%d of %d clips rendered", rendered, len(moments))
	switch {
	case rendered == len(moments):
		return workResult{status: "done", data: d}
	case rendered == 0:
		return workResult{status: "failed", data: d, err: errc(codeRenderFailed, "%s", msg).
			WithHint("see why each clip failed with `trady clip list " + shellQuote(src.Name) + "`")}
	}
	return workResult{status: "partial", data: d, err: errc(codeRenderFailed, "%s", msg).
		WithHint("see why each clip failed with `trady clip list " + shellQuote(src.Name) + "`")}
}

type clipCreateData struct {
	Source      string `json:"source"`
	MomentCount int    `json:"moment_count"`
	Rendered    int    `json:"rendered"`
	OutDir      string `json:"out_dir"`
	Captions    string `json:"captions"`
	Selection   string `json:"selection"`
}

func (d clipCreateData) Text() string {
	return fmt.Sprintf("cut %d of %d clips of %s into %s\nmoments: %s\ncaptions: %s\nnext: trady clip list %s",
		d.Rendered, d.MomentCount, out.SafeText(d.Source), out.SafeText(d.OutDir), d.Selection, d.Captions, shellQuote(d.Source))
}

// noLibassNote is the note of a clip that had caption text but was cut without
// burned captions. A clip with no caption text (a window with no speech) gets
// none, and the .srt is named only when Cut wrote one.
func noLibassNote(caps media.Captions, burned bool, clipPath string) string {
	if burned || (caps.ASS == "" && caps.SRT == "") {
		return ""
	}
	note := "captions not burned in (this ffmpeg has no libass)"
	if caps.SRT != "" {
		note += "; saved as " + strings.TrimSuffix(clipPath, ".mp4") + ".srt"
	}
	return note
}

// captionsFor returns the source's transcript, making it first when
// whisper.cpp and a model are on this machine. The note says what happened,
// and made says the transcript is new.
func captionsFor(ctx context.Context, src inventory.Source, log *runLog) (segs []inventory.Segment, note string, made bool) {
	if t, err := inventory.GetTranscript(ctx, src.ID); err == nil {
		return t.Segments, captionNote("from the saved transcript", t.Segments), false
	}
	if media.WhisperPath() == "" || media.ModelPath() == "" {
		return nil, "off: install whisper-cli and a model to burn in captions (see `trady doctor`)", false
	}
	log.step(ctx, "making the transcript with whisper.cpp")
	tctx, cancel := media.WithTimeout(ctx)
	defer cancel()
	segs, model, err := media.Transcribe(tctx, src.Path)
	if err != nil {
		return nil, "off: transcription failed: " + err.Error(), false
	}
	if _, err := inventory.SaveTranscript(ctx, src.ID, model, segs); err != nil {
		return nil, "off: could not save the transcript: " + err.Error(), false
	}
	return segs, captionNote("from a new transcript", segs), true
}

// captionNote says how the captions are made: word by word when the
// transcript has word times, else one line per segment (an older transcript).
func captionNote(from string, segs []inventory.Segment) string {
	for _, s := range segs {
		if len(s.Words) > 0 {
			return fmt.Sprintf("burned in word by word, %s (%d segments)", from, len(segs))
		}
	}
	return fmt.Sprintf("burned in one line per segment, %s (%d segments); run `trady transcript create` again for word by word", from, len(segs))
}

func clipList(c call) int {
	src, err := findSource(c)
	if err != nil {
		return c.fail(err)
	}
	n, lerr := c.limit()
	if lerr != nil {
		return c.fail(lerr)
	}
	list, err := inventory.ListClips(c.ctx, src.ID)
	if err != nil {
		return c.fail(storeErr(err))
	}
	list = limited(list, n)
	out.P.Print(clipListData{Count: len(list), Clips: list, source: src.Name})
	return 0
}

type clipListData struct {
	Count  int              `json:"count"`
	Clips  []inventory.Clip `json:"clips"`
	source string
}

func (d clipListData) Text() string {
	if d.Count == 0 {
		return "no clips yet: trady clip create " + shellQuote(d.source)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%-10s %-8s %s\n", "STATUS", "MOMENT", "PATH OR NOTE")
	for _, cl := range d.Clips {
		extra := cl.Path
		if extra == "" {
			extra = cl.Note
		}
		fmt.Fprintf(&b, "%-10s %-8s %s\n", cl.Status, shortID(cl.MomentID), out.SafeText(extra))
	}
	return strings.TrimSuffix(b.String(), "\n")
}
