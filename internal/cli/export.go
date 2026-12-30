package cli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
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

// mayExport checks that an export may write path: nothing is there, or
// with --overwrite a file that is still as Trady wrote it.
func mayExport(c call, path string) error {
	if _, err := os.Lstat(path); err != nil {
		return nil // nothing there, or the write says what is wrong
	}
	stop := errc(codeFileExists, "%s is there already; nothing was written", pathLine(path))
	w, made, err := inventory.WrittenAt(c.ctx, path)
	switch {
	case err != nil:
		return storeErr(err)
	case !made:
		return stop.WithHint("Trady did not make it, so it never replaces it: give another file with --to")
	case !unchanged(w):
		return stop.WithHint("it changed since Trady wrote it, so Trady does not replace it: give another file with --to")
	case !c.on("--overwrite"):
		return stop.WithHint("Trady made it: add --overwrite to replace it, or give another file with --to")
	}
	return nil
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

// export writes body to path for src, after mayExport, and records it as
// Trady's.
func export(ctx context.Context, src inventory.Source, path, body string, overwrite bool) error {
	if err := media.WriteFile(path, []byte(body), overwrite); err != nil {
		return errc(codeWriteFailed, "%s", pathLine(err.Error()))
	}
	sum := sha256.Sum256([]byte(body))
	err := inventory.SaveWritten(ctx, inventory.Written{SourceID: src.ID, Path: path, Size: int64(len(body)), SHA256: hex.EncodeToString(sum[:])})
	return storeErr(err)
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
			WithHint("make it again with `trady transcript create " + shellQuote(src.Name) + "`"))
	}
	if err := mayExport(c, to); err != nil {
		return c.fail(err)
	}
	d := transcriptExportData{Source: src.Name, File: to, Format: format, CueCount: cues}
	if c.on("--dry-run") {
		out.P.DryRun()
		d.dryRun = true
	} else if err := export(c.ctx, src, to, body, c.on("--overwrite")); err != nil {
		return c.fail(err)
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
