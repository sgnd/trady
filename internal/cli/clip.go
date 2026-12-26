package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/sgnd/trady/internal/inventory"
	"github.com/sgnd/trady/internal/media"
	"github.com/sgnd/trady/internal/out"
	"github.com/sgnd/trady/internal/run"
	"github.com/sgnd/trady/internal/store"
)

// Caption modes of `clip create --captions`.
const (
	captionsBurn = "burn" // into the picture; an .srt beside the clip when this ffmpeg has no libass
	captionsFile = "file" // an .srt beside the clip
	captionsOff  = "off"
)

// clipCreate is the one-line journey (spec exception E1) as a long run:
// the worker makes the transcript when whisper.cpp is here and there is
// none, the moments when there are none, then cuts one clip per moment
// with its captions. ffmpeg, the style, the caption mode, the frame and the
// files the run would write over are checked before the run starts.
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
	style := media.DefaultStyle.Name
	if v := c.vals["--style"]; v != "" {
		if _, err := styleNamed(v); err != nil {
			return c.fail(err)
		}
		style = v
	}
	mode := captionsBurn
	if v := c.vals["--captions"]; v != "" {
		if v != captionsBurn && v != captionsFile && v != captionsOff {
			return c.fail(c.usage("--captions is burn, file or off, not %q", v))
		}
		mode = v
	}
	sidecar := sidecarOn
	if v := c.vals["--sidecar"]; v != "" {
		if v != sidecarOn && v != sidecarOff {
			return c.fail(c.usage("--sidecar is on or off, not %q", v))
		}
		sidecar = v
	}
	frame, ok := media.ParseFrame(c.vals["--frame"])
	if !ok {
		return c.fail(c.usage("--frame is original, crop or blur, not %q", c.vals["--frame"]))
	}
	if frame != media.FrameOriginal && hasNoPicture(src) {
		return c.fail(errc(codeFrameUnsupported, "%s has no picture, so it has no %s frame; no clip was cut", out.SafeText(src.Name), frame).
			WithHint("cut it in its own frame: `trady clip create " + shellQuote(src.Name) + " --frame original`"))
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
	flags := map[string]string{"--to": abs, "--style": style, "--captions": mode, "--frame": string(frame), "--sidecar": sidecar}
	if c.on("--overwrite") {
		flags["--overwrite"] = "true"
	}
	moments, known, note, err := plannedMoments(c.ctx, src)
	if err != nil {
		return c.fail(storeErr(err))
	}
	targets := clipTargets(abs, moments, writesSRT(c.ctx, mode), sidecar == sidecarOn)
	if known {
		made, err := madeByTrady(c.ctx, src.ID)
		if err != nil {
			return c.fail(storeErr(err))
		}
		if e := checkTargets(targets, made, c.on("--overwrite"), src.Name); e != nil {
			return c.fail(e)
		}
	}
	if c.on("--dry-run") {
		out.P.DryRun()
		w, h := frame.Size(src.Width, src.Height)
		out.P.Print(clipPlan{Source: src.Name, To: abs, Style: style, Captions: mode, Frame: frame,
			Width: w, Height: h, Filter: frame.Filter(), Sidecar: sidecar, Moments: note, Files: targets, Queued: run.HeavyBusy()})
		return 0
	}
	return startRun(c, src, flags, wait)
}

// clipPlan is what `clip create --dry-run` says the run would do.
type clipPlan struct {
	Source   string      `json:"source"`
	To       string      `json:"to"`
	Style    string      `json:"style"`
	Captions string      `json:"captions"`
	Frame    media.Frame `json:"frame"`
	Width    int         `json:"width,omitempty"`  // of each clip; 0 when the recording's size is unknown
	Height   int         `json:"height,omitempty"` // of each clip
	Filter   string      `json:"filter,omitempty"` // the ffmpeg video filter that makes the frame
	Sidecar  string      `json:"sidecar"`          // on: a .json beside each clip
	Moments  string      `json:"moments"`
	Files    []string    `json:"files"` // the files it would write, when the moments are known now
	Queued   bool        `json:"queued"`
}

func (p clipPlan) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "would start a run that cuts the clips of %s into %s\nmoments: %s\ncaptions: %s, style %s\nframe: %s",
		out.SafeText(p.Source), out.SafeText(p.To), p.Moments, p.Captions, p.Style, frameText(p.Frame, p.Width, p.Height))
	if p.Filter != "" {
		fmt.Fprintf(&b, "; ffmpeg -vf %s", p.Filter)
	}
	for _, f := range p.Files {
		fmt.Fprintf(&b, "\nwould write %s", out.SafeText(f))
	}
	if p.Queued {
		b.WriteString("\nit would wait for the run that works now")
	}
	return b.String()
}

// frameText is a frame with the size of its clips, when known.
func frameText(f media.Frame, width, height int) string {
	if width <= 0 || height <= 0 {
		return string(f)
	}
	return fmt.Sprintf("%s, %dx%d", f, width, height)
}

// hasNoPicture says whether ffprobe read the recording and found no video
// in it. A recording ffprobe could not read may still have one.
func hasNoPicture(src inventory.Source) bool {
	return src.ProbeNote == "" && src.DurationSec > 0 && src.Width == 0 && src.Height == 0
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

// plannedMoments are the moments a run of `clip create` would cut, as far as
// they are known before it starts: the picks, or the moments an earlier
// scoring saved. They are not known when the run scores new ones; those
// get new IDs, so their files are new.
func plannedMoments(ctx context.Context, src inventory.Source) ([]inventory.Moment, bool, string, error) {
	all, err := inventory.ListMoments(ctx, src.ID)
	if err != nil {
		return nil, false, "", err
	}
	var picks, scored []inventory.Moment
	for _, m := range all {
		if m.Picked {
			picks = append(picks, m)
		} else {
			scored = append(scored, m)
		}
	}
	_, terr := inventory.GetTranscript(ctx, src.ID)
	if terr != nil && !isNotFound(terr) {
		return nil, false, "", terr
	}
	newTranscript := terr != nil && media.WhisperPath() != "" && media.ModelPath() != ""
	switch {
	case len(picks) > 0:
		return picks, true, fmt.Sprintf("the %d picked with `trady moment add`", len(picks)), nil
	case len(scored) > 0 && !newTranscript:
		return scored, true, fmt.Sprintf("the %d an earlier scoring saved", len(scored)), nil
	case newTranscript:
		return nil, false, "scored from the transcript the run makes first", nil
	}
	return nil, false, "scored in the run", nil
}

// writesSRT says whether a run in caption mode writes an .srt beside each
// clip: always with file, and with burn when this ffmpeg cannot burn.
func writesSRT(ctx context.Context, mode string) bool {
	return mode == captionsFile || mode == captionsBurn && !media.CanBurnCaptions(ctx)
}

// clipPath is the file the clip of a moment is cut to.
func clipPath(outDir, momentID string) string {
	return filepath.Join(outDir, shortID(momentID)+".mp4")
}

// clipTargets are the files the clips of moments are cut to, the .srt
// beside each when the run writes one, and the .json beside each when it
// writes the sidecar.
func clipTargets(outDir string, moments []inventory.Moment, srt, sidecar bool) []string {
	targets := []string{}
	for _, m := range moments {
		p := clipPath(outDir, m.ID)
		targets = append(targets, p)
		if srt {
			targets = append(targets, media.SRTPath(p))
		}
		if sidecar {
			targets = append(targets, sidecarPath(p))
		}
	}
	return targets
}

// madeByTrady are the files trady made for recording sourceID, by its clip
// records: each clip, and the .srt and .json beside it when trady wrote them.
func madeByTrady(ctx context.Context, sourceID string) (map[string]bool, error) {
	clips, err := inventory.ListClips(ctx, sourceID)
	if err != nil {
		return nil, err
	}
	return madeBy(clips), nil
}

// madeBy are the files that clips name: each clip, and the .srt and .json
// beside it that trady wrote. A clip names its file from the moment trady
// starts to write it, and its .srt and .json once trady wrote them; a
// person's own file beside a clip is not trady's.
func madeBy(clips []inventory.Clip) map[string]bool {
	made := map[string]bool{}
	for _, cl := range clips {
		if cl.Path != "" {
			made[cl.Path] = true
		}
		if cl.SRT != "" {
			made[cl.SRT] = true
		}
		if cl.Sidecar != "" {
			made[cl.Sidecar] = true
		}
	}
	return made
}

// checkTargets refuses to write over a file that is there: only with
// --overwrite, and only a file trady made (spec 7.2). Anything else stops
// with FILE_EXISTS, and nothing is cut.
func checkTargets(targets []string, made map[string]bool, overwrite bool, source string) *out.Error {
	for _, t := range targets {
		if _, err := os.Lstat(t); err != nil {
			continue
		}
		if overwrite && made[t] {
			continue
		}
		e := errc(codeFileExists, "%s is there already; no clip was cut", out.SafeText(t))
		if made[t] {
			return e.WithHint("Trady made it: replace the clips with `trady clip create " + shellQuote(source) + " --overwrite`, or give another folder with --to")
		}
		return e.WithHint("Trady did not make it, so it never replaces it: give another folder with --to")
	}
	return nil
}

// clipWork cuts the clips of a run of `clip create`. A new run replaces
// the clip records of the last one: each as it starts to write over that
// clip's file, and the rest once it has gone through every moment. A run
// that is stopped keeps the records of the files it did not reach, and
// each record names its file before the cut starts, so a later --overwrite
// knows every file trady made. 0 of N clips cut is a failure, and k of N
// is partial: both end with RENDER_FAILED.
func clipWork(ctx context.Context, src inventory.Source, flags map[string]string, log *runLog) workResult {
	ffmpeg, _ := media.LookPath()
	if ffmpeg == "" {
		return failed(errc(codeEngineMissing, "cutting clips needs ffmpeg, which is not installed"))
	}
	outDir, mode := flags["--to"], flags["--captions"]
	// a run started before --sidecar existed has none: on, the default
	sidecarMode := sidecarOn
	if flags["--sidecar"] == sidecarOff {
		sidecarMode = sidecarOff
	}
	sidecar := sidecarMode == sidecarOn
	style, serr := styleNamed(flags["--style"])
	if serr != nil {
		return failed(serr)
	}
	// a run started before --frame existed has none: the recording's frame
	frame, ok := media.ParseFrame(flags["--frame"])
	if !ok {
		return failed(errc(codeError, "the run names an unknown frame %q", flags["--frame"]))
	}
	style = style.ForFrame(frame)
	width, height := frame.Size(src.Width, src.Height)
	segs, from, newTranscript := captionsFor(ctx, src, log)
	// moments scored before this transcript existed do not come from it
	log.step(ctx, "choosing moments")
	moments, selection, err := chooseMoments(ctx, src, segs, newTranscript)
	if err != nil {
		return failed(storeErr(err))
	}
	last, err := inventory.ListClips(ctx, src.ID)
	if err != nil {
		return failed(storeErr(err))
	}
	made := madeBy(last)
	overwrite := flags["--overwrite"] == "true"
	if e := checkTargets(clipTargets(outDir, moments, writesSRT(ctx, mode), sidecar), made, overwrite, src.Name); e != nil {
		return failed(e)
	}
	// the records go to the store also after a stop: they name the files
	// this run wrote
	db := context.WithoutCancel(ctx)
	captionNote := captionsNote(mode, from, segs)
	rendered := 0
	for i, m := range moments {
		if ctx.Err() != nil {
			break
		}
		log.step(ctx, "cutting clip %d of %d (moment %s, %.1f to %.1f s)", i+1, len(moments), shortID(m.ID), m.StartSec, m.EndSec)
		path := clipPath(outDir, m.ID)
		// the .srt and .json an earlier run wrote beside this clip stay
		// trady's until this run replaces or removes them
		srt, side := "", ""
		for _, old := range last {
			if old.Path == path {
				srt, side = old.SRT, old.Sidecar
			}
		}
		cl, err := inventory.AddClip(db, inventory.Clip{SourceID: src.ID, MomentID: m.ID, Path: path, SRT: srt, Sidecar: side, Status: "pending"})
		if err != nil {
			return failed(storeErr(err))
		}
		if last, err = dropClips(db, last, func(old inventory.Clip) bool { return old.Path == path }); err != nil {
			return failed(storeErr(err))
		}
		var caps media.Captions
		if mode != captionsOff {
			caps = media.Captions{
				ASS:  media.ASS(segs, m.StartSec, m.EndSec, width, height, style),
				SRT:  media.SRT(segs, m.StartSec, m.EndSec),
				Burn: mode == captionsBurn,
			}
		}
		pctx, cancel := media.WithTimeout(ctx)
		res, err := media.Cut(pctx, src.Path, m.StartSec, m.EndSec, path, frame, caps, overwrite && made[path])
		cancel()
		if err != nil {
			cl.Status = "failed"
			cl.Note = err.Error()
			log.line("clip %d failed: %s", i+1, out.SafeText(cl.Note))
		} else {
			cl.Status = "rendered"
			rendered++
			log.line("clip %d: %s", i+1, out.SafeText(path))
			if res.Burned && cl.SRT != "" { // an .srt an earlier run left
				if err := os.Remove(cl.SRT); err == nil || os.IsNotExist(err) {
					cl.SRT = ""
				}
			}
			if res.SRT != "" {
				cl.SRT = res.SRT
			}
			if note := srtNote(caps, res); note != "" {
				cl.Note = note
				if mode == captionsBurn {
					captionNote = "this ffmpeg has no ass filter (libass), so captions are not burned in; each clip with speech has an .srt beside it; see `trady doctor`"
				}
			}
			writeSidecar(&cl, sidecar, made, overwrite, log, func() ([]byte, error) {
				return sidecarJSON(src, m, path, frame, width, height, mode, style, res.Burned, cl.SRT, segs)
			})
		}
		if err := inventory.SaveClip(db, cl); err != nil {
			return failed(storeErr(err))
		}
	}
	if ctx.Err() == nil {
		if _, err := dropClips(db, last, func(inventory.Clip) bool { return true }); err != nil {
			return failed(storeErr(err))
		}
	}
	d := clipCreateData{Source: src.Name, MomentCount: len(moments), Rendered: rendered,
		OutDir: outDir, Captions: captionNote, Selection: selection, Style: style.Name,
		Frame: frame, Width: width, Height: height, Sidecar: sidecarMode}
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

// writeSidecar writes the .json beside the rendered clip cl when the run
// writes sidecars, and records it on cl. With the sidecar off, a .json
// that an earlier run wrote beside it goes: it says what that cut was. A
// sidecar that cannot be written leaves the clip rendered, with a note.
func writeSidecar(cl *inventory.Clip, on bool, made map[string]bool, overwrite bool, log *runLog, body func() ([]byte, error)) {
	path := sidecarPath(cl.Path)
	if !on {
		if cl.Sidecar != "" {
			if err := os.Remove(cl.Sidecar); err == nil || os.IsNotExist(err) {
				cl.Sidecar = ""
			}
		}
		return
	}
	b, err := body()
	if err == nil {
		err = media.WriteFile(path, b, overwrite && made[path])
	}
	if err != nil {
		note := "the .json beside the clip was not written: " + err.Error()
		if cl.Note != "" {
			note = cl.Note + "; " + note
		}
		cl.Note = note
		log.line("clip %s: %s", out.SafeText(filepath.Base(cl.Path)), out.SafeText(note))
		return
	}
	cl.Sidecar = path
}

// dropClips removes the records in clips that match, and returns the
// others. A record that is gone already is no error.
func dropClips(ctx context.Context, clips []inventory.Clip, match func(inventory.Clip) bool) ([]inventory.Clip, error) {
	var kept []inventory.Clip
	for _, cl := range clips {
		if !match(cl) {
			kept = append(kept, cl)
			continue
		}
		if err := inventory.RemoveClip(ctx, cl.ID); err != nil && !isNotFound(err) {
			return clips, err
		}
	}
	return kept, nil
}

type clipCreateData struct {
	Source      string      `json:"source"`
	Style       string      `json:"style"`
	Frame       media.Frame `json:"frame"`
	Width       int         `json:"width,omitempty"`  // of each clip; 0 when the recording's size is unknown
	Height      int         `json:"height,omitempty"` // of each clip
	Sidecar     string      `json:"sidecar"`          // on: a .json beside each clip
	MomentCount int         `json:"moment_count"`
	Rendered    int         `json:"rendered"`
	OutDir      string      `json:"out_dir"`
	Captions    string      `json:"captions"`
	Selection   string      `json:"selection"`
}

func (d clipCreateData) Text() string {
	return fmt.Sprintf("cut %d of %d clips of %s into %s\nmoments: %s\ncaptions: %s\nframe: %s\nnext: trady clip list %s",
		d.Rendered, d.MomentCount, out.SafeText(d.Source), out.SafeText(d.OutDir), d.Selection, d.Captions,
		frameText(d.Frame, d.Width, d.Height), shellQuote(d.Source))
}

// srtNote is the note of a clip whose captions went into the .srt beside
// it: because this ffmpeg has no libass, or because the run asked for a
// file. A clip with no caption text (a window with no speech) gets none.
func srtNote(caps media.Captions, res media.CutResult) string {
	if res.Burned || caps.ASS == "" && caps.SRT == "" {
		return ""
	}
	note := "captions saved"
	if caps.Burn {
		note = "captions not burned in (this ffmpeg has no libass)"
	}
	if res.SRT != "" {
		return note + "; saved as " + res.SRT
	}
	if caps.Burn {
		return note
	}
	return ""
}

// captionsFor returns the source's transcript, making it first when
// whisper.cpp and a model are on this machine. from says where the text
// came from, or why there is none, and made says the transcript is new.
func captionsFor(ctx context.Context, src inventory.Source, log *runLog) (segs []inventory.Segment, from string, made bool) {
	if t, err := inventory.GetTranscript(ctx, src.ID); err == nil {
		return t.Segments, "from the saved transcript", false
	}
	if media.WhisperPath() == "" || media.ModelPath() == "" {
		return nil, "install whisper-cli and a model for captions (see `trady doctor`)", false
	}
	log.step(ctx, "making the transcript with whisper.cpp")
	tctx, cancel := media.WithTimeout(ctx)
	defer cancel()
	segs, model, err := media.Transcribe(tctx, src.Path)
	if err != nil {
		return nil, "transcription failed: " + err.Error(), false
	}
	if _, err := inventory.SaveTranscript(ctx, src.ID, model, segs); err != nil {
		return nil, "could not save the transcript: " + err.Error(), false
	}
	return segs, "from a new transcript", true
}

// captionsNote says how the captions of a run are made: burned in or saved
// beside each clip, word by word when the transcript has word times, else
// one line per segment (an older transcript); or why there are none.
func captionsNote(mode, from string, segs []inventory.Segment) string {
	switch {
	case mode == captionsOff:
		return "off: --captions off"
	case segs == nil:
		return "off: " + from
	}
	how := "burned in"
	if mode == captionsFile {
		how = "saved as an .srt beside each clip"
	}
	for _, s := range segs {
		if len(s.Words) > 0 && mode == captionsBurn {
			return fmt.Sprintf("%s word by word, %s (%d segments)", how, from, len(segs))
		}
	}
	if mode == captionsFile {
		return fmt.Sprintf("%s, %s (%d segments)", how, from, len(segs))
	}
	return fmt.Sprintf("%s one line per segment, %s (%d segments); run `trady transcript create` again for word by word", how, from, len(segs))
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
		if extra == "" || cl.Status == "failed" {
			extra = cl.Note
		}
		fmt.Fprintf(&b, "%-10s %-8s %s\n", cl.Status, shortID(cl.MomentID), out.SafeText(extra))
	}
	return strings.TrimSuffix(b.String(), "\n")
}
