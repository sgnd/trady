package cli

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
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

// Modes of `clip create --heading`, `--teaser`, `--cut-pauses` and `--loudness`.
const (
	modeOn  = "on"
	modeOff = "off"
)

// headingForDefault is how long a heading stands, in seconds, without
// --heading-for; headingForAll makes it stand the whole clip.
const (
	headingForDefault = "3"
	headingForAll     = "all"
)

// Bounds of --heading-for, in seconds.
const (
	minHeadingFor = 1.0
	maxHeadingFor = 60.0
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
	style, styleFile := media.DefaultStyle, ""
	if v := c.vals["--style"]; v != "" {
		s, file, err := findStyle(v)
		if err != nil {
			return c.fail(err)
		}
		style, styleFile = s, file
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
	src, _ = sizeNow(c.ctx, src)
	folder, folderNote := toFlag(c.vals["--to"])
	frame, ok := media.ParseFrame(c.vals["--frame"])
	if !ok {
		return c.fail(c.usage("--frame is original, crop or blur, not %q", c.vals["--frame"]))
	}
	if frame != media.FrameOriginal && hasNoPicture(src) {
		return c.fail(errc(codeFrameUnsupported, "%s has no picture, so it has no %s frame; no clip was cut", out.SafeText(src.Name), frame).
			WithHint("cut it in its own frame: `trady clip create " + shellQuote(src.Name) + folder + " --frame original`" + nameNote(src.Name) + folderNote))
	}
	head, herr := parseHeading(c)
	if herr != nil {
		return c.fail(herr)
	}
	if _, given := c.vals["--heading-for"]; head.on() && !given {
		head.For = style.Heading.For()
	}
	if head.on() && hasNoPicture(src) {
		return c.fail(errc(codeHeadingUnsupported, "%s has no picture, so its clips cannot get a heading; no clip was cut", out.SafeText(src.Name)).
			WithHint("cut it without --heading, --heading-text and --heading-for: `trady clip create " + shellQuote(src.Name) + folder + "`" + nameNote(src.Name) + folderNote))
	}
	teaser := modeOff
	if v := c.vals["--teaser"]; v != "" {
		if v != modeOn && v != modeOff {
			return c.fail(c.usage("--teaser is on or off, not %q", v))
		}
		teaser = v
	}
	pauses := modeOff
	if v := c.vals["--cut-pauses"]; v != "" {
		if v != modeOn && v != modeOff {
			return c.fail(c.usage("--cut-pauses is on or off, not %q", v))
		}
		pauses = v
	}
	loudness := modeOff
	if v := c.vals["--loudness"]; v != "" {
		if v != modeOn && v != modeOff {
			return c.fail(c.usage("--loudness is on or off, not %q", v))
		}
		loudness = v
	}
	if ff, _ := media.LookPath(); ff == "" {
		return c.fail(errc(codeEngineMissing, "cutting clips of %s needs ffmpeg, which is not installed", src.Name).
			WithHint("`trady engine install ffmpeg` shows how to install it; then run `trady clip create " + shellQuote(src.Name) + folder + "` again" + nameNote(src.Name) + folderNote))
	}
	outDir := c.vals["--to"]
	if outDir == "" {
		outDir = exportsFolder(src)
	}
	abs, err := filepath.Abs(outDir)
	if err != nil {
		return c.fail(err)
	}
	if e := clipFolder(c, abs); e != nil {
		return c.fail(e)
	}
	flags := map[string]string{"--to": abs, "--style": style.Name, "--captions": mode, "--frame": string(frame), "--sidecar": sidecar, "--teaser": teaser, "--cut-pauses": pauses, "--loudness": loudness}
	if styleFile != "" {
		// the run cuts with the style as it was read now, also when the
		// file changes before the run gets to it
		flags["--style"], flags["--style-json"] = styleFile, string(style.JSON())
	}
	head.into(flags)
	if c.on("--overwrite") {
		flags["--overwrite"] = "true"
	}
	moments, known, note, err := plannedMoments(c.ctx, src)
	if err != nil {
		return c.fail(storeErr(err))
	}
	noCaptions, err := noCaptionsWhy(c.ctx, src)
	if err != nil {
		return c.fail(storeErr(err))
	}
	srt, err := srtPlanned(c.ctx, mode, src, teaser == modeOn, pauses == modeOn, noCaptions == "")
	if err != nil {
		return c.fail(storeErr(err))
	}
	targets := clipTargets(abs, moments, srt, sidecar == sidecarOn)
	if known {
		made, err := madeByTrady(c.ctx, src.ID)
		if err != nil {
			return c.fail(storeErr(err))
		}
		if e := checkTargets(targets, made, c.on("--overwrite"), src.Name, c.vals["--to"]); e != nil {
			return c.fail(e)
		}
	}
	if c.on("--dry-run") {
		out.P.DryRun()
		if !known && len(media.SuggestMoments(src.ID, src.DurationSec)) == 0 {
			return c.fail(noMomentToCut(src))
		}
		w, h := frame.Size(src.Width, src.Height)
		captions := mode
		if noCaptions != "" && mode != captionsOff {
			captions = "off: " + noCaptions
		}
		p := clipPlan{Source: src.Name, To: abs, Style: style.Name, StyleFile: styleFile, Captions: captions, Frame: frame,
			Width: w, Height: h, Filter: frame.Filter(), Heading: head.mode(), HeadingText: head.Text, HeadingFor: head.For,
			Teaser: teaser, pausesShown: pausesShown{CutPauses: pauses}, Loudness: loudness, Sidecar: sidecar, Moments: note, Files: targets, Queued: run.HeavyBusy()}
		if pauses == modeOn && known {
			if err := p.pausesShown.plan(c.ctx, src, moments, teaser == modeOn, noCaptions == ""); err != nil {
				return c.fail(storeErr(err))
			}
		}
		if teaser == modeOn {
			p.Graph = media.TeaserGraph(frame, hasNoPicture(src), loudness == modeOn)
		}
		out.P.Print(p)
		return 0
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return c.fail(errc(codeWriteFailed, "Trady cannot make the folder %s for the clips: %s", pathLine(abs), pathLine(err.Error())))
	}
	if e := tryFolder(abs); e != nil {
		return c.fail(e)
	}
	return startRun(c, src, flags, wait)
}

// exportsFolder is where the clips of src go without --to.
func exportsFolder(src inventory.Source) string {
	return filepath.Join(store.Path(""), "exports", src.ID)
}

// givenTo is the --to of a run that cuts src into dir, "" when dir is
// the folder clips go to without it.
func givenTo(src inventory.Source, dir string) string {
	if abs, err := filepath.Abs(exportsFolder(src)); err == nil && abs == dir {
		return ""
	}
	return dir
}

// toFlag is --to dir as a printed command has it after the name, and the
// note that says which folder FILE stands for (fileNote); both are ""
// without a dir.
func toFlag(dir string) (words, note string) {
	if dir == "" {
		return "", ""
	}
	return " --to " + fileQuote(dir), fileNote(dir)
}

// clipFolder checks before a run starts that dir is a folder it may write
// in, or can be made one, so a --to that names a file, or a folder this user
// may not write in, stops here and not in the run.
// The real run makes the folder after its last check, just before it
// starts, so a refused run leaves no empty folder.
func clipFolder(c call, dir string) *out.Error {
	for p := dir; ; p = filepath.Dir(p) {
		if st, err := os.Stat(p); err == nil {
			if !st.IsDir() {
				return c.usage("--to %s: %s is a file; give a folder for the clips", pathLine(dir), pathLine(p))
			}
			if err := mayWrite(p); err != nil {
				return noClipFolder(p, err)
			}
			break
		}
		if filepath.Dir(p) == p {
			break
		}
	}
	return nil
}

// tryFolder makes a folder in dir and removes it, as a cut does, just
// before a run starts: on Windows nothing else tells that dir may be written.
func tryFolder(dir string) *out.Error {
	tmp, err := os.MkdirTemp(dir, ".trady-cut-")
	if err != nil {
		return noClipFolder(dir, err)
	}
	_ = os.Remove(tmp) // empty, and made by the line above
	return nil
}

func noClipFolder(dir string, err error) *out.Error {
	return errc(codeWriteFailed, "Trady may not write in the folder %s (%s); no clip was cut", pathLine(dir), pathLine(err.Error()))
}

// clipPlan is what `clip create --dry-run` says the run would do.
type clipPlan struct {
	Source string `json:"source"`
	To     string `json:"to"`
	Style  string `json:"style"`
	// StyleFile is the style file of --style, made absolute; none for a
	// built-in style.
	StyleFile string      `json:"style_file,omitempty"`
	Captions  string      `json:"captions"` // burn, file or off; "off: " and why when the run can make no captions
	Frame     media.Frame `json:"frame"`
	Width     int         `json:"width,omitempty"`  // of each clip; 0 when the recording's size is unknown
	Height    int         `json:"height,omitempty"` // of each clip
	Filter    string      `json:"filter,omitempty"` // the ffmpeg video filter that makes the frame
	// Heading is on or off; HeadingText the text --heading-text gave (none:
	// each moment's title); HeadingFor how long it stands, seconds or all.
	Heading     string   `json:"heading"`
	HeadingText string   `json:"heading_text,omitempty"`
	HeadingFor  string   `json:"heading_for,omitempty"`
	Teaser      string   `json:"teaser"` // on: the moment's peak before each clip
	pausesShown          // what the run would cut out, when the moments and the transcript are known now
	Graph       string   `json:"graph,omitempty"` // with a teaser: the ffmpeg -filter_complex that joins it to the clip, with the frame and the loudness
	Loudness    string   `json:"loudness"`        // on: the sound of each clip brought to one level (media.Loudnorm)
	Sidecar     string   `json:"sidecar"`         // on: a .json beside each clip
	Moments     string   `json:"moments"`
	Files       []string `json:"files"` // the files it would write, when the moments are known now
	Queued      bool     `json:"queued"`
}

func (p clipPlan) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "would start a run that cuts the clips of %s into %s\nmoments: %s\ncaptions: %s, style %s\nframe: %s",
		out.SafeText(p.Source), pathLine(p.To), p.Moments, p.Captions, styleText(p.Style, p.StyleFile), frameText(p.Frame, p.Width, p.Height))
	if p.Filter != "" {
		fmt.Fprintf(&b, "; ffmpeg -vf %s", p.Filter)
	}
	if p.Heading == modeOn {
		h := heading{Text: p.HeadingText, For: p.HeadingFor}
		fmt.Fprintf(&b, "\nheading: %s", h.describe())
	}
	if p.Teaser == modeOn {
		fmt.Fprintf(&b, "\nteaser: 2 to 3 s of the moment's speech before it; ffmpeg -filter_complex %s", p.Graph)
	}
	b.WriteString(p.pausesShown.text(true))
	if p.Loudness == modeOn {
		fmt.Fprintf(&b, "\nloudness: one level, ffmpeg filter %s", media.Loudnorm)
	}
	for _, f := range p.Files {
		fmt.Fprintf(&b, "\nwould write %s", pathLine(f))
	}
	if p.Queued {
		b.WriteString("\nit would wait for the run that works now")
	}
	return b.String()
}

// styleText is a style's name, with the file it came from.
func styleText(name, file string) string {
	if file == "" {
		return name
	}
	return name + " (from " + pathLine(file) + ")"
}

// frameText is a frame with the size of its clips, when known.
func frameText(f media.Frame, width, height int) string {
	if width <= 0 || height <= 0 {
		return string(f)
	}
	return fmt.Sprintf("%s, %dx%d", f, width, height)
}

// heading is the heading `clip create` draws on each clip: Text, the
// same on every clip, or each moment's title when it is ""; For, how long
// it stands from the clip's start, in seconds or headingForAll; For is ""
// when there is no heading.
type heading struct {
	Text string
	For  string
}

func (h heading) on() bool { return h.For != "" }

func (h heading) mode() string {
	if h.on() {
		return modeOn
	}
	return modeOff
}

// seconds is how long the heading stands, 0 for the whole moment.
func (h heading) seconds() float64 {
	sec, _ := strconv.ParseFloat(h.For, 64) // all, or a number parseHeading checked
	return sec
}

func (h heading) describe() string {
	text, long := "the moment's title", "the whole moment"
	if h.Text != "" {
		text = strconv.Quote(h.Text)
	}
	if h.For != headingForAll {
		long = "the first " + h.For + " s of the moment"
	}
	return text + ", " + long + ", at the top"
}

// into puts the heading into the flags of a run; a run whose flags have
// none draws none.
func (h heading) into(flags map[string]string) {
	if !h.on() {
		return
	}
	flags["--heading"] = modeOn
	flags["--heading-for"] = h.For
	if h.Text != "" {
		flags["--heading-text"] = h.Text
	}
}

// headingOf is the heading in the flags of a run.
func headingOf(flags map[string]string) heading {
	if flags["--heading"] != modeOn {
		return heading{}
	}
	h := heading{Text: flags["--heading-text"], For: flags["--heading-for"]}
	if h.For == "" {
		h.For = headingForDefault
	}
	return h
}

// parseHeading reads --heading, --heading-text and --heading-for. Either
// of the last two turns the heading on; with --heading off they are a
// usage error.
func parseHeading(c call) (heading, *out.Error) {
	mode := c.vals["--heading"]
	text, hasText := c.vals["--heading-text"]
	forVal, hasFor := c.vals["--heading-for"]
	switch {
	case mode != "" && mode != modeOn && mode != modeOff:
		return heading{}, c.usage("--heading is on or off, not %q", mode)
	case mode == modeOff && (hasText || hasFor):
		return heading{}, c.usage("--heading-text and --heading-for go with --heading on")
	case mode != modeOn && !hasText && !hasFor:
		return heading{}, nil
	}
	h := heading{Text: strings.TrimSpace(text), For: headingForDefault}
	if p := titleProblem(h.Text); p != "" {
		return heading{}, c.usage("--heading-text %s", p)
	}
	if hasText && h.Text == "" {
		return heading{}, c.usage("--heading-text needs a text")
	}
	if hasFor {
		sec, err := strconv.ParseFloat(forVal, 64)
		if forVal != headingForAll && (err != nil || math.IsNaN(sec) || sec < minHeadingFor || sec > maxHeadingFor) {
			return heading{}, c.usage("--heading-for is %g to %g seconds, or %s, not %q", minHeadingFor, maxHeadingFor, headingForAll, forVal)
		}
		h.For = forVal
		if forVal != headingForAll {
			h.For = strconv.FormatFloat(sec, 'f', -1, 64)
		}
	}
	return h, nil
}

// sizeNow is src with the size ffprobe reads from its file now, and
// whether that differs from the record: an older Trady kept the stored size
// of a turned picture. A file that gives no size keeps the one it had.
func sizeNow(ctx context.Context, src inventory.Source) (inventory.Source, bool) {
	pctx, cancel := media.WithTimeout(ctx)
	defer cancel()
	p, err := media.Probe(pctx, src.Path)
	if err != nil || p.Width <= 0 || p.Height <= 0 || p.Width == src.Width && p.Height == src.Height {
		return src, false
	}
	src.Width, src.Height = p.Width, p.Height
	return src, true
}

// noMomentToCut is the failure of a recording too short for a moment.
func noMomentToCut(src inventory.Source) *out.Error {
	return errc(codeRenderFailed, "%s has no moment to cut: it is shorter than 5 seconds; no clip was cut", out.SafeText(src.Name)).
		WithHint("add a longer recording with `trady source add NAME PATH`")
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
	cut, picked := momentsToCut(all)
	_, terr := inventory.GetTranscript(ctx, src.ID)
	if terr != nil && !isNotFound(terr) {
		return nil, false, "", terr
	}
	newTranscript := terr != nil && media.WhisperPath() != "" && media.ModelPath() != ""
	switch {
	case picked:
		return cut, true, fmt.Sprintf("%d picked with `trady moment add`", len(cut)), nil
	case len(cut) > 0 && !newTranscript:
		return cut, true, fmt.Sprintf("%d saved by an earlier scoring", len(cut)), nil
	case newTranscript:
		return nil, false, "scored from the transcript the run makes first", nil
	}
	return nil, false, "scored in the run", nil
}

// noWhisperNote is why a run makes no captions when the recording has no
// transcript: it names what of whisper-cli and its model is missing, and
// is "" when both are here.
func noWhisperNote() string {
	noCLI, noModel := media.WhisperPath() == "", media.ModelPath() == ""
	switch {
	case noCLI && noModel:
		return "install whisper-cli and a model for captions (see `trady doctor`)"
	case noCLI:
		return "install whisper-cli for captions: `trady engine install whisper-cli` shows how"
	case noModel && media.RelativePath(media.ModelEnv):
		return media.ModelEnv + " is not an absolute path: set it to the whole path of the model file for captions"
	case noModel:
		return "install a whisper model for captions: `trady model install base` shows how"
	}
	return ""
}

// noCaptionsWhy says why a run of `clip create` would make no captions for
// src: it has no saved transcript, and whisper.cpp or its model is not
// here to make one. It is "" when the run can caption.
func noCaptionsWhy(ctx context.Context, src inventory.Source) (string, error) {
	_, err := inventory.GetTranscript(ctx, src.ID)
	switch {
	case err == nil:
		return "", nil
	case !isNotFound(err):
		return "", err
	}
	return noWhisperNote(), nil
}

// srtWritten says for which moments a run in caption mode, with the
// transcript segs in lang, writes an .srt beside the clip: those with
// speech, with file, and with burn when the captions cannot be burned in.
// That is so when this ffmpeg has no libass, and for a teaser joined to a
// clip of a recording without a picture.
func srtWritten(ctx context.Context, mode string, src inventory.Source, segs []inventory.Segment, lang string, teaser, pauses bool) func(inventory.Moment) bool {
	all := mode == captionsFile || mode == captionsBurn && !media.CanBurnCaptions(ctx)
	return func(m inventory.Moment) bool {
		if mode == captionsOff || media.SRT(segs, []media.Span{{Start: m.StartSec, End: m.EndSec}}) == "" {
			return false
		}
		if all || !teaser || !hasNoPicture(src) {
			return all
		}
		return planCut(ctx, src, segs, lang, m, true, pauses).teaser != nil
	}
}

// srtPlanned is srtWritten before a run of src starts. Without a saved
// transcript the run makes one first when it can caption: which moments
// have speech is not known then, so each may get an .srt.
func srtPlanned(ctx context.Context, mode string, src inventory.Source, teaser, pauses, canCaption bool) (func(inventory.Moment) bool, error) {
	t, err := inventory.GetTranscript(ctx, src.ID)
	switch {
	case err == nil:
		return srtWritten(ctx, mode, src, t.Segments, t.Language, teaser, pauses), nil
	case !isNotFound(err):
		return nil, err
	}
	may := canCaption && (mode == captionsFile || mode == captionsBurn && (!media.CanBurnCaptions(ctx) || teaser && hasNoPicture(src)))
	return func(inventory.Moment) bool { return may }, nil
}

// clipPath is the file the clip of a moment is cut to.
func clipPath(outDir, momentID string) string {
	return filepath.Join(outDir, shortID(momentID)+".mp4")
}

// clipTargets are the files the clips of moments are cut to, the .srt
// beside each that srt says gets one, and the .json beside each when the
// run writes the sidecar.
func clipTargets(outDir string, moments []inventory.Moment, srt func(inventory.Moment) bool, sidecar bool) []string {
	targets := []string{}
	for _, m := range moments {
		p := clipPath(outDir, m.ID)
		targets = append(targets, p)
		if srt(m) {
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
// with FILE_EXISTS, and nothing is cut. to is the --to the person gave, for
// the command in the hint.
func checkTargets(targets []string, made map[string]bool, overwrite bool, source, to string) *out.Error {
	for _, t := range targets {
		if _, err := os.Lstat(t); err != nil {
			continue
		}
		if overwrite && made[t] {
			continue
		}
		e := errc(codeFileExists, "%s is there already; no clip was cut", pathLine(t))
		if made[t] {
			folder, folderNote := toFlag(to)
			return e.WithHint("Trady made it: replace the clips with `trady clip create " + shellQuote(source) + folder + " --overwrite`, or give another folder with --to" + nameNote(source) + folderNote)
		}
		return e.WithHint(noRecord + "give another folder with --to")
	}
	return nil
}

// clipWork cuts the clips of a run of `clip create`. A new run replaces
// the clip records of the last one: each as it starts to write over that
// clip's file, and the rest once it has gone through every moment. A run
// that is stopped keeps the records of the files it did not reach, and
// each record names its file before the cut starts, so a later --overwrite
// knows every file trady made. No moment to cut and 0 of N clips cut are failures, and k of N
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
	style, serr := styleOf(flags)
	if serr != nil {
		return failed(serr)
	}
	styleFile := ""
	if _, ok := flags["--style-json"]; ok {
		styleFile = flags["--style"]
	}
	// a run started before --frame existed has none: the recording's frame
	frame, ok := media.ParseFrame(flags["--frame"])
	if !ok {
		return failed(errc(codeError, "the run names an unknown frame %q", flags["--frame"]))
	}
	style = style.ForFrame(frame)
	if now, changed := sizeNow(ctx, src); changed {
		src = now
		// the cut needs only the size it read; a record that cannot be
		// written now is corrected by the next run
		_ = inventory.SetSourceSize(ctx, src.ID, src.Width, src.Height)
	}
	width, height := frame.Size(src.Width, src.Height)
	// a run started before --heading, --teaser, --cut-pauses and --loudness existed has none
	head := headingOf(flags)
	teaserOn := flags["--teaser"] == modeOn
	pausesOn := flags["--cut-pauses"] == modeOn
	pauses := pausesShown{CutPauses: modeOff}
	if pausesOn {
		pauses = newPausesShown()
	}
	loudnessMode := modeOff
	if flags["--loudness"] == modeOn {
		loudnessMode = modeOn
	}
	segs, lang, from, newTranscript := captionsFor(ctx, src, log)
	// moments scored before this transcript existed do not come from it
	log.step(ctx, "choosing moments")
	moments, selection, err := chooseMoments(ctx, src, segs, lang, newTranscript)
	if err != nil {
		return failed(storeErr(err))
	}
	last, err := inventory.ListClips(ctx, src.ID)
	if err != nil {
		return failed(storeErr(err))
	}
	made := madeBy(last)
	overwrite := flags["--overwrite"] == "true"
	if e := checkTargets(clipTargets(outDir, moments, srtWritten(ctx, mode, src, segs, lang, teaserOn, pausesOn), sidecar), made, overwrite, src.Name, givenTo(src, outDir)); e != nil {
		return failed(e)
	}
	// the records go to the store also after a stop: they name the files
	// this run wrote
	db := context.WithoutCancel(ctx)
	captionNote := captionsNote(mode, from, segs)
	rendered, untitled, unburned, noTeaser := 0, 0, 0, 0
	files := []string{} // what this run wrote, also of a clip that failed after its cut
	teaserMode := modeOff
	if teaserOn {
		teaserMode = modeOn
	}
	result := func() clipCreateData {
		d := clipCreateData{Source: src.Name, MomentCount: len(moments), Rendered: rendered,
			OutDir: outDir, Captions: captionNote, Selection: selection, Style: style.Name, StyleFile: styleFile,
			Frame: frame, Width: width, Height: height, Heading: head.mode(), Teaser: teaserMode, pausesShown: pauses, Loudness: loudnessMode, Sidecar: sidecarMode, Files: files}
		var headNotes []string
		if untitled > 0 {
			headNotes = append(headNotes, fmt.Sprintf("%d of %d clips have no heading: their moments have no title of their own", untitled, len(moments)))
		}
		if unburned > 0 {
			headNotes = append(headNotes, fmt.Sprintf("%d of %d clips have no heading burned in: this ffmpeg has no libass (see `trady doctor`)", unburned, len(moments)))
		}
		if len(headNotes) > 0 {
			d.HeadingNote = strings.Join(headNotes, "; ") + "; see `trady clip list " + shellQuote(src.Name) + "`" + nameNote(src.Name)
		}
		if noTeaser > 0 {
			d.TeaserNote = fmt.Sprintf("%d of %d clips have no teaser: their moments have no 2 to 3 seconds of speech with word times; see `trady clip list %s`%s",
				noTeaser, len(moments), shellQuote(src.Name), nameNote(src.Name))
		}
		d.PausesNote = pauses.note(len(moments))
		if d.PausesNote != "" {
			d.PausesNote += "; see `trady clip list " + shellQuote(src.Name) + "`" + nameNote(src.Name)
		}
		return d
	}
	// a run that fails here still says what it wrote
	failedAfter := func(err error) workResult {
		res := failed(storeErr(err))
		res.data = result()
		return res
	}
	for i, m := range moments {
		if log.stopped(ctx) {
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
			return failedAfter(err)
		}
		if last, err = dropClips(db, last, func(old inventory.Clip) bool { return old.Path == path }); err != nil {
			return failedAfter(err)
		}
		// the clip plays its teaser first, when it has one, then the moment
		plan := planCut(ctx, src, segs, lang, m, teaserOn, pausesOn)
		var notes []string
		if teaserOn && plan.teaser == nil {
			noTeaser++
			notes = append(notes, "no teaser: the moment has no 2 to 3 seconds of speech with word times")
		}
		notes = append(notes, plan.pauseNote, leftNote(plan.left))
		var caps media.Captions
		if mode != captionsOff {
			caps = media.Captions{
				ASS:  media.ASS(plan.segs, plan.played, width, height, style),
				SRT:  media.SRT(plan.segs, plan.played),
				Burn: mode == captionsBurn,
			}
		}
		job := media.CutJob{Src: src.Path, Parts: plan.parts, Cuts: plan.cuts, Out: path, Frame: frame, Captions: caps,
			NoPicture: hasNoPicture(src), Loudness: loudnessMode == modeOn, Replace: overwrite && made[path]}
		// the heading stands over the moment, from where it starts in the
		// clip (after a teaser); a title Trady gave in place of one is no heading
		var headText string
		var headFrom, headEnd float64
		switch {
		case !head.on():
		case head.Text == "" && !media.HasOwnTitle(m.Title):
			untitled++
			notes = append(notes, "no heading: the moment has no title of its own; give it one with `trady moment add --title`, or use --heading-text")
		default:
			headText = head.Text
			if headText == "" {
				headText = m.Title
			}
			moment := len(plan.played) - 1
			headFrom = msRound(clipLength(plan.played[:moment]))
			headEnd = msRound(headFrom + media.HeadingUntil(head.seconds(), clipLength(plan.played[moment:])))
			job.Heading = media.HeadingASS(headText, headFrom, headEnd, width, height, frame, style)
			if job.Heading == "" {
				notes = append(notes, "no heading: its text has nothing left to draw once markup is dropped")
			}
		}
		pctx, cancel := media.WithTimeout(ctx)
		res, err := media.Cut(pctx, job)
		cancel()
		for _, f := range []string{res.Clip, res.SRT} {
			if f != "" {
				files = append(files, f)
			}
		}
		if err != nil {
			cl.Status = "failed"
			cl.Note = err.Error()
			if log.stopped(ctx) { // what ffmpeg printed until then explains nothing
				cl.Note = "the run was stopped before this clip was done"
			}
			log.line("clip %d failed: %s", i+1, out.SafeText(cl.Note))
		} else {
			cl.Status = "rendered"
			rendered++
			pauses.add(plan)
			if res.PausesUnchecked {
				notes = append(notes, "ffprobe gave no length of the clip, so Trady could not check that its pauses are out")
			}
			log.line("clip %d: %s", i+1, pathLine(path))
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
			var sideHead *sidecarHeading
			if job.Heading != "" {
				sideHead = &sidecarHeading{Text: headText, StartSec: headFrom, EndSec: headEnd, Burned: res.Heading}
				if !res.Heading {
					unburned++
					notes = append(notes, "heading not burned in (this ffmpeg has no libass)")
				}
			}
			cl.Note = joinNotes(append([]string{cl.Note}, notes...))
			wrote := writeSidecar(&cl, sidecar, made, overwrite, log, func() ([]byte, error) {
				return sidecarJSON(src, m, path, frame, width, height, mode, style, styleFile, res.Burned, cl.SRT, segs, sideHead, plan.teaser, plan.cuts, job.Loudness)
			})
			if wrote {
				files = append(files, cl.Sidecar)
			}
		}
		// kept clip by clip, for a run that is killed and cannot say how it ended
		log.keep(db, result())
		if err := inventory.SaveClip(db, cl); err != nil {
			return failedAfter(err)
		}
	}
	if !log.stopped(ctx) {
		if _, err := dropClips(db, last, func(inventory.Clip) bool { return true }); err != nil {
			return failedAfter(err)
		}
	}
	d := result()
	msg := fmt.Sprintf("%d of %d clips rendered", rendered, len(moments))
	switch {
	case len(moments) == 0:
		return workResult{status: "failed", data: d, err: noMomentToCut(src)}
	case rendered == len(moments):
		return workResult{status: "done", data: d}
	case rendered == 0:
		return workResult{status: "failed", data: d, err: errc(codeRenderFailed, "%s", msg).
			WithHint("see why each clip failed with `trady clip list " + shellQuote(src.Name) + "`" + nameNote(src.Name))}
	}
	return workResult{status: "partial", data: d, err: errc(codeRenderFailed, "%s", msg).
		WithHint("see why each clip failed with `trady clip list " + shellQuote(src.Name) + "`" + nameNote(src.Name))}
}

// writeSidecar writes the .json beside the rendered clip cl when the run
// writes sidecars, and records it on cl. With the sidecar off, a .json
// that an earlier run wrote beside it goes: it says what that cut was. A
// sidecar that cannot be written leaves the clip rendered, with a note. It
// says whether it wrote the .json.
func writeSidecar(cl *inventory.Clip, on bool, made map[string]bool, overwrite bool, log *runLog, body func() ([]byte, error)) (wrote bool) {
	path := sidecarPath(cl.Path)
	if !on {
		if cl.Sidecar != "" {
			if err := os.Remove(cl.Sidecar); err == nil || os.IsNotExist(err) {
				cl.Sidecar = ""
			}
		}
		return false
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
		log.line("clip %s: %s", out.SafeText(filepath.Base(cl.Path)), pathLine(note))
		return false
	}
	cl.Sidecar = path
	return true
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
	StyleFile   string      `json:"style_file,omitempty"` // the style file of --style; none for a built-in style
	Frame       media.Frame `json:"frame"`
	Width       int         `json:"width,omitempty"`        // of each clip; 0 when the recording's size is unknown
	Height      int         `json:"height,omitempty"`       // of each clip
	Heading     string      `json:"heading"`                // on: a heading at the top of each clip; `clip list` notes a clip without one
	HeadingNote string      `json:"heading_note,omitempty"` // how many clips have no heading: their moment has no title of its own, or this ffmpeg has no libass
	Teaser      string      `json:"teaser"`                 // on: the moment's peak before each clip; `clip list` notes a clip without one
	TeaserNote  string      `json:"teaser_note,omitempty"`  // how many clips have no teaser because their moment has no speech with word times
	pausesShown
	Loudness    string   `json:"loudness"` // on: the sound of each clip brought to one level
	Sidecar     string   `json:"sidecar"`  // on: a .json beside each clip
	MomentCount int      `json:"moment_count"`
	Rendered    int      `json:"rendered"`
	OutDir      string   `json:"out_dir"`
	Files       []string `json:"files"` // the full path of each file the run wrote: clips, and the .srt and .json beside them
	Captions    string   `json:"captions"`
	Selection   string   `json:"selection"`
}

func (d clipCreateData) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "cut %d of %d clips of %s into %s\nmoments: %s\ncaptions: %s\nframe: %s",
		d.Rendered, d.MomentCount, out.SafeText(d.Source), pathLine(d.OutDir), d.Selection, pathLine(d.Captions),
		frameText(d.Frame, d.Width, d.Height))
	if d.Heading == modeOn {
		b.WriteString("\nheading: on")
		if d.HeadingNote != "" {
			b.WriteString("; " + d.HeadingNote)
		}
	}
	if d.Teaser == modeOn {
		b.WriteString("\nteaser: on")
		if d.TeaserNote != "" {
			b.WriteString("; " + d.TeaserNote)
		}
	}
	b.WriteString(d.pausesShown.text(false))
	if d.Loudness == modeOn {
		b.WriteString("\nloudness: on")
	}
	for _, f := range d.Files {
		b.WriteString("\n" + wroteLine(f))
	}
	fmt.Fprintf(&b, "\nnext: trady clip list %s", shellQuote(d.Source))
	return b.String()
}

// wroteLine is the line that names a file a run wrote.
func wroteLine(path string) string { return "wrote " + pathLine(path) }

// pathLine is path as text shows it, on one line: a line break in it is
// shown as \n, so the rest of a path never reads as a line of its own.
func pathLine(path string) string { return strings.ReplaceAll(out.SafeText(path), "\n", `\n`) }

// clipLength is how long a clip of parts plays, in seconds.
func clipLength(parts []media.Span) float64 {
	sec := 0.0
	for _, p := range parts {
		sec += p.End - p.Start
	}
	return sec
}

// msRound rounds sec to whole milliseconds, as the sidecar and ffmpeg
// get times.
func msRound(sec float64) float64 { return math.Round(sec*1000) / 1000 }

// joinNotes joins the notes of a clip that are not empty.
func joinNotes(notes []string) string {
	return strings.Join(slices.DeleteFunc(notes, func(n string) bool { return n == "" }), "; ")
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

// captionsFor returns the source's transcript and its language, making it
// first, in the language whisper.cpp finds, when whisper.cpp and a model
// are on this machine. from says where the text came from, or why there is
// none, and made says the transcript is new.
func captionsFor(ctx context.Context, src inventory.Source, log *runLog) (segs []inventory.Segment, lang, from string, made bool) {
	if t, err := inventory.GetTranscript(ctx, src.ID); err == nil {
		return t.Segments, t.Language, "from the saved transcript", false
	}
	if note := noWhisperNote(); note != "" {
		return nil, "", note, false
	}
	log.step(ctx, "making the transcript with whisper.cpp")
	tctx, cancel := media.WithTimeout(ctx)
	defer cancel()
	tr, err := media.Transcribe(tctx, src.Path, "", "")
	if err != nil {
		return nil, "", "transcription failed: " + err.Error(), false
	}
	if _, err := inventory.SaveTranscript(ctx, src.ID, tr.Model, tr.Language, tr.Segments); err != nil {
		return nil, "", "could not save the transcript: " + err.Error(), false
	}
	return tr.Segments, tr.Language, "from a new transcript", true
}

// captionsNote says how the captions of a run are made: burned in or saved
// beside each clip, word by word when the transcript has word times, else
// one line per segment (an imported or an older transcript); or why there are none.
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
			return fmt.Sprintf("%s word by word, %s (%s)", how, from, plural(len(segs), "segment"))
		}
	}
	if mode == captionsFile {
		return fmt.Sprintf("%s, %s (%s)", how, from, plural(len(segs), "segment"))
	}
	return fmt.Sprintf("%s one line per segment, %s (%s); the transcript has no word times; `trady transcript create` makes one that has", how, from, plural(len(segs), "segment"))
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
		return "no clips yet: trady clip create " + shellQuote(d.source) + nameNote(d.source)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%-10s %-8s %s\n", "STATUS", "MOMENT", "PATH OR NOTE")
	cut := false // a row shows less than the whole note
	for _, cl := range d.Clips {
		extra := cl.Path
		if extra == "" || cl.Status == "failed" {
			extra = shortNote(cl.Note)
			cut = cut || extra != cl.Note
		}
		fmt.Fprintf(&b, "%-10s %-8s %s\n", cl.Status, shortID(cl.MomentID), pathLine(extra))
	}
	if cut {
		fmt.Fprintf(&b, "whole notes: trady clip list %s -o json%s\n", shellQuote(d.source), nameNote(d.source))
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// maxNote is how many characters of a note a row of `clip list` shows.
const maxNote = 160

// ffmpegHead is how a note of a failed ffmpeg starts: how the program ended.
var ffmpegHead = regexp.MustCompile(`^ffmpeg[^:]*: (exit status [^:\s]+|signal: [^:\r\n]+|context [a-z ]+)`)

// shortNote is the note of a clip for its row in `clip list`, at most
// maxNote characters. Of what ffmpeg printed it is the last line that may
// name the cause (ffmpegCause); without one, or when a signal ended ffmpeg,
// it is how ffmpeg ended. JSON has the whole note.
func shortNote(note string) string {
	if head := ffmpegHead.FindString(note); head != "" {
		cause := ffmpegCause(strings.TrimPrefix(note[len(head):], ":"))
		if cause == "" || !strings.Contains(head, ": exit status ") {
			note = head
		} else {
			note = "ffmpeg failed: " + cause
		}
	}
	if r := []rune(note); len(r) > maxNote {
		return string(r[:maxNote-3]) + "..."
	}
	return note
}

// Lines ffmpeg prints after the cause. Notes of older runs have all of
// them; a cut now prints errors only (media.Cut).
var (
	// ffmpegNoise says nothing of a failure: progress, the statistics of the
	// encoders, and what ffmpeg ends with after any failure.
	ffmpegNoise = regexp.MustCompile(`^(frame=|size=|Conversion failed!$|Last message repeated )` +
		`|Nothing was written into output file|muxing overhead|\] Qavg: ` +
		`|^\[libx264 @ [^\]]*\] (frame [IPB]:|mb [IPB] |8x8 transform |direct mvs |coded y|i16 v,|i8 v,|i4 v,|i8c dc,|Weighted P-Frames|ref [PB] |kb/s:|consecutive B-frames|final ratefactor|slice [IPB]:)`)
	// ffmpegEnding says that a part of ffmpeg stopped, after the line that
	// says why.
	ffmpegEnding = regexp.MustCompile(`(Task finished|Terminating thread) with (error|return code)|Could not open encoder before EOF|Error reinitializing filters!`)
)

// ffmpegCause is the last line of printed that may name the cause: one
// that is neither ffmpegNoise nor ffmpegEnding, else the last ffmpegEnding,
// else "".
func ffmpegCause(printed string) string {
	ending := ""
	lines := strings.FieldsFunc(printed, func(r rune) bool { return r == '\n' || r == '\r' })
	for _, l := range slices.Backward(lines) {
		l = strings.TrimSpace(l)
		switch {
		case l == "" || ffmpegNoise.MatchString(l):
		case !ffmpegEnding.MatchString(l):
			return l
		case ending == "":
			ending = l
		}
	}
	return ending
}
