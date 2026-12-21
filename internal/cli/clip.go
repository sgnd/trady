package cli

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/sgnd/trady/internal/inventory"
	"github.com/sgnd/trady/internal/media"
	"github.com/sgnd/trady/internal/out"
	"github.com/sgnd/trady/internal/run"
	"github.com/sgnd/trady/internal/store"
)

// clipCreate is the one-line journey (spec exception E1): it makes the
// transcript when whisper.cpp is here and there is none, the moments when
// there are none, then cuts one clip per moment with burned captions. A new
// run replaces the clips of the last one. 0 of N clips cut is a failure,
// and k of N is partial: both exit 1 with RENDER_FAILED.
func clipCreate(c call) int {
	src, err := findSource(c)
	if err != nil {
		return c.fail(err)
	}
	outDir := c.vals["--to"]
	if outDir == "" {
		outDir = filepath.Join(store.Path(""), "exports", src.ID)
	}
	id, err := run.NewID()
	if err != nil {
		return c.fail(err)
	}
	job := inventory.Run{ID: id, Kind: "clip create", SourceID: src.ID, Status: "running", Message: "choosing moments", StartedAt: time.Now().UTC()}
	if err := inventory.AddRun(c.ctx, job); err != nil {
		return c.fail(storeErr(err))
	}
	segs, captionNote, newTranscript := captionsFor(c.ctx, src, &job)
	// moments scored before this transcript existed do not come from it
	moments, selection, err := chooseMoments(c.ctx, src, segs, newTranscript)
	if err != nil {
		return failJob(c, job, err)
	}
	if err := inventory.ClearClips(c.ctx, src.ID); err != nil {
		return failJob(c, job, err)
	}
	job.Message = "cutting clips"
	saveRun(c.ctx, job)

	ffmpeg, _ := media.LookPath()
	rendered := 0
	for _, m := range moments {
		cl := inventory.Clip{SourceID: src.ID, MomentID: m.ID, Status: "pending"}
		clipPath := filepath.Join(outDir, shortID(m.ID)+".mp4")
		if ffmpeg == "" {
			cl.Status = "skipped"
			cl.Note = "ffmpeg not installed; moment kept, no file"
		} else {
			pctx, cancel := media.WithTimeout(c.ctx)
			caps := media.Captions{
				ASS: media.ASS(segs, m.StartSec, m.EndSec, src.Width, src.Height),
				SRT: media.SRT(segs, m.StartSec, m.EndSec),
			}
			burned, err := media.Cut(pctx, src.Path, m.StartSec, m.EndSec, clipPath, caps)
			cancel()
			if err != nil {
				cl.Status = "failed"
				cl.Note = err.Error()
			} else {
				cl.Status = "rendered"
				cl.Path = clipPath
				rendered++
				if note := noLibassNote(caps, burned, clipPath); note != "" {
					cl.Note = note
					captionNote = "this ffmpeg has no ass filter (libass), so captions are not burned in; each clip with speech has an .srt beside it; see `trady doctor`"
				}
			}
		}
		if _, err := inventory.AddClip(c.ctx, cl); err != nil {
			return failJob(c, job, err)
		}
	}

	now := time.Now().UTC()
	job.FinishedAt = &now
	job.Message = fmt.Sprintf("%d of %d clips rendered", rendered, len(moments))
	switch {
	case rendered == len(moments):
		job.Status = "done"
	case rendered == 0:
		job.Status = "failed"
	default:
		job.Status = "partial"
	}
	saveRun(c.ctx, job)
	if rendered < len(moments) {
		if ffmpeg == "" { // the moments are kept; only the clips are missing
			return c.fail(errc(codeEngineMissing, "%s: ffmpeg was not found, so no clip was cut", job.Message).
				WithHint("install ffmpeg (`trady doctor` shows the command), then run `trady clip create " + shellQuote(src.Name) + "` again"))
		}
		return c.fail(errc(codeRenderFailed, "%s", job.Message).
			WithHint("see why each clip failed with `trady clip list " + shellQuote(src.Name) + "`"))
	}
	out.P.Print(clipCreateData{Source: src.Name, Run: job, MomentCount: len(moments), Rendered: rendered,
		OutDir: outDir, Captions: captionNote, Selection: selection})
	return 0
}

type clipCreateData struct {
	Source      string        `json:"source"`
	Run         inventory.Run `json:"run"`
	MomentCount int           `json:"moment_count"`
	Rendered    int           `json:"rendered"`
	OutDir      string        `json:"out_dir"`
	Captions    string        `json:"captions"`
	Selection   string        `json:"selection"`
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
func captionsFor(ctx context.Context, src inventory.Source, job *inventory.Run) (segs []inventory.Segment, note string, made bool) {
	if t, err := inventory.GetTranscript(ctx, src.ID); err == nil {
		return t.Segments, captionNote("from the saved transcript", t.Segments), false
	}
	if media.WhisperPath() == "" || media.ModelPath() == "" {
		return nil, "off: install whisper-cli and a model to burn in captions (see `trady doctor`)", false
	}
	job.Message = "transcribing"
	saveRun(ctx, *job)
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

// saveRun writes the state of a run; a failure to write it does not stop
// the run.
func saveRun(ctx context.Context, r inventory.Run) {
	_, _ = inventory.UpdateRun(ctx, r.ID, func(old *inventory.Run) error {
		*old = r
		return nil
	})
}

func failJob(c call, job inventory.Run, err error) int {
	now := time.Now().UTC()
	job.Status = "failed"
	job.FinishedAt = &now
	job.Message = err.Error()
	saveRun(c.ctx, job)
	return c.fail(storeErr(err))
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
