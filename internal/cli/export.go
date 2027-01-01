package cli

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/sgnd/trady/internal/inventory"
	"github.com/sgnd/trady/internal/media"
	"github.com/sgnd/trady/internal/out"
)

// exportTo reads --to of an export command: a file with one of the
// endings, made absolute. It gives the ending without its dot, in lower case.
func exportTo(c call, endings ...string) (abs, ending string, err error) {
	to := c.vals["--to"]
	ending = strings.TrimPrefix(strings.ToLower(filepath.Ext(to)), ".")
	if !slices.Contains(endings, ending) {
		return "", "", c.usage("%s: --to FILE is the file to write, ending in .%s", c.cmd.Path, strings.Join(endings, " or ."))
	}
	abs, err = filepath.Abs(to)
	return abs, ending, err
}

// noRecord starts the hint about a file Trady finds no record of: another
// program made it, or Trady did and the record went since.
const noRecord = "Trady has no record of making it, so it never replaces it: "

// exportFolder checks that a file can be written in dir, so a dry run
// fails where the write would; an export makes no folder.
func exportFolder(dir string) *out.Error {
	st, err := os.Stat(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return errc(codeWriteFailed, "there is no folder %s; nothing was written", pathLine(dir)).
			WithHint("make the folder first, or give another file with --to")
	case err == nil && !st.IsDir():
		return errc(codeWriteFailed, "%s is not a folder; nothing was written", pathLine(dir)).
			WithHint("give another file with --to")
	case err == nil:
		err = mayWrite(dir)
	}
	if err != nil {
		return errc(codeWriteFailed, "Trady may not write in the folder %s (%s); nothing was written", pathLine(dir), pathLine(err.Error()))
	}
	return nil
}

// mayExport checks that an export may write path: nothing is there, or
// with --overwrite a file that is still as Trady wrote it; only then is
// replace true.
func mayExport(c call, path string) (replace bool, err error) {
	if _, err := os.Lstat(path); err != nil {
		return false, nil // nothing there, or the write says what is wrong
	}
	stop := errc(codeFileExists, "%s is there already; nothing was written", pathLine(path))
	w, made, err := inventory.WrittenAt(c.ctx, path)
	switch {
	case err != nil:
		return false, storeErr(err)
	case !made:
		return false, stop.WithHint(noRecord + "give another file with --to")
	case !unchanged(w):
		return false, stop.WithHint("it changed since Trady wrote it, so Trady does not replace it: give another file with --to")
	case !c.on("--overwrite"):
		return false, stop.WithHint("Trady made it: add --overwrite to replace it, or give another file with --to")
	}
	return true, nil
}

// unchanged says whether the file of w is still what Trady wrote.
func unchanged(w inventory.Written) bool {
	if fi, err := os.Lstat(w.Path); err != nil || !fi.Mode().IsRegular() || fi.Size() != w.Size {
		return false
	}
	f, err := media.OpenRegular(w.Path)
	if err != nil {
		return false
	}
	defer f.Close()
	h := sha256.New()
	_, err = io.Copy(h, io.LimitReader(f, w.Size+1))
	return err == nil && hex.EncodeToString(h.Sum(nil)) == w.SHA256
}

// export writes body, which is ready, to path for src and records the file
// as Trady's; a dry run only checks. mayExport looks right before the
// write, and a file that comes to path after a look that found none stays.
func export(c call, src inventory.Source, path, body string) error {
	replace, err := mayExport(c, path)
	if err != nil {
		return err
	}
	if e := exportFolder(filepath.Dir(path)); e != nil {
		return e
	}
	if c.on("--dry-run") {
		return nil
	}
	if err := media.WriteFile(path, []byte(body), replace); err != nil {
		return errc(codeWriteFailed, "%s", pathLine(err.Error()))
	}
	sum := sha256.Sum256([]byte(body))
	err = inventory.SaveWritten(c.ctx, inventory.Written{SourceID: src.ID, Path: path, Size: int64(len(body)), SHA256: hex.EncodeToString(sum[:])})
	if err == nil {
		return nil
	}
	what := fmt.Sprintf("%s was written, but Trady could not record it as its own, so --overwrite will not replace it", pathLine(path))
	var known *out.Error
	if errors.As(storeErr(err), &known) {
		known.Message = what + ": " + known.Message
		return known
	}
	return fmt.Errorf("%s: %w", what, err)
}

// transcriptExport writes the whole transcript as one .srt file, on the
// recording's own clock.
func transcriptExport(c call) int {
	src, err := findSource(c)
	if err != nil {
		return c.fail(err)
	}
	to, format, err := exportTo(c, media.SubtitlesSRT)
	if err != nil {
		return c.fail(err)
	}
	t, err := inventory.GetTranscript(c.ctx, src.ID)
	if err != nil {
		return c.fail(transcriptErr(src, err))
	}
	body, cues := media.WholeSRT(t.Segments)
	if cues == 0 {
		return c.fail(errc(codeTranscriptNotFound, "the transcript of %q has no speech, so there is nothing to write", src.Name).
			WithHint("make it again with `trady transcript create " + shellQuote(src.Name) + "`" + nameNote(src.Name)))
	}
	if err := export(c, src, to, body); err != nil {
		return c.fail(err)
	}
	d := transcriptExportData{Source: src.Name, File: to, Format: format, CueCount: cues, dryRun: c.on("--dry-run")}
	if d.dryRun {
		out.P.DryRun()
	}
	out.P.Print(d)
	return 0
}

type transcriptExportData struct {
	Source   string `json:"source"`
	File     string `json:"file"`
	Format   string `json:"format"` // srt
	CueCount int    `json:"cue_count"`
	dryRun   bool
}

func (d transcriptExportData) Text() string {
	return fmt.Sprintf("%s the subtitles of %s, %s, to %s", wroteOrWould(d.dryRun), out.SafeText(d.Source), plural(d.CueCount, "cue"), pathLine(d.File))
}

func wroteOrWould(dryRun bool) string {
	if dryRun {
		return "would write"
	}
	return "wrote"
}

// momentExport writes the moments `clip create` would cut as one edit
// list: an .edl for a video editor, or a .csv table, by the ending of --to.
func momentExport(c call) int {
	src, err := findSource(c)
	if err != nil {
		return c.fail(err)
	}
	to, format, err := exportTo(c, media.EditListEDL, media.EditListCSV)
	if err != nil {
		return c.fail(err)
	}
	all, err := inventory.ListMoments(c.ctx, src.ID)
	if err != nil {
		return c.fail(storeErr(err))
	}
	moments, picked := momentsToCut(all)
	if len(moments) == 0 {
		return c.fail(errc(codeMomentNotFound, "recording %q has no moments", src.Name).
			WithHint("make them with `trady moment create " + shellQuote(src.Name) + "`" + nameNote(src.Name)))
	}
	slices.SortStableFunc(moments, func(a, b inventory.Moment) int { return cmp.Compare(a.StartSec, b.StartSec) })
	d := momentExportData{Source: src.Name, File: to, Format: format, Count: len(moments), Selection: "scored", dryRun: c.on("--dry-run")}
	if picked {
		d.Selection = "picked"
	}
	clip, body := filepath.Base(src.Path), ""
	if format == media.EditListEDL {
		if d.FrameRate, err = frameRate(c, src); err != nil {
			return c.fail(err)
		}
		body, err = media.EDL(src.Name, clip, d.FrameRate, moments)
	} else {
		body, err = media.MomentsCSV(clip, moments)
	}
	if errors.Is(err, media.ErrPastOneDay) {
		return c.fail(c.usage("moment export: %v; give a file ending in .csv", err))
	}
	if err != nil {
		return c.fail(err)
	}
	if err := export(c, src, to, body); err != nil {
		return c.fail(err)
	}
	if d.dryRun {
		out.P.DryRun()
	}
	out.P.Print(d)
	return 0
}

// frameRate is the frame rate of src's picture, which an .edl counts in.
func frameRate(c call, src inventory.Source) (float64, error) {
	if !isFile(src.Path) {
		return 0, errc(codeFileNotFound, "the recording is not at %s, and an .edl needs its frame rate", pathLine(src.Path)).
			WithHint("put the file back, or give a file ending in .csv")
	}
	ctx, cancel := media.WithTimeout(c.ctx)
	defer cancel()
	rate, err := media.FrameRate(ctx, src.Path)
	switch {
	case errors.Is(err, media.ErrNoFFprobe):
		return 0, errc(codeEngineMissing, "an .edl needs the recording's frame rate, and ffprobe, which reads it, is not installed").
			WithHint("`trady engine install ffmpeg` shows how to install it; a file ending in .csv needs none")
	case errors.Is(err, media.ErrNoFrameRate):
		return 0, c.usage("moment export: %v; give a file ending in .csv", err)
	case err != nil:
		return 0, errc(codeEngineFailed, "ffprobe did not read the frame rate of %s", pathLine(src.Path)).
			WithHint("`trady engine test ffmpeg` checks ffprobe; a file ending in .csv needs no frame rate")
	}
	return rate, nil
}

type momentExportData struct {
	Source    string  `json:"source"`
	File      string  `json:"file"`
	Format    string  `json:"format"` // edl or csv
	Count     int     `json:"count"`
	Selection string  `json:"selection"`            // picked, when there are picked moments, else scored
	FrameRate float64 `json:"frame_rate,omitempty"` // of an .edl: the frames a second its times count in
	dryRun    bool
}

func (d momentExportData) Text() string {
	rate := ""
	if d.FrameRate > 0 {
		rate = fmt.Sprintf(" at %.5g frames a second", d.FrameRate)
	}
	return fmt.Sprintf("%s %s of %s%s to %s", wroteOrWould(d.dryRun), plural(d.Count, d.Selection+" moment"), out.SafeText(d.Source), rate, pathLine(d.File))
}
