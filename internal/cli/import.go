package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/sgnd/trady/internal/inventory"
	"github.com/sgnd/trady/internal/media"
	"github.com/sgnd/trady/internal/out"
)

// noWordTimes says what a transcript read from a subtitle file lacks.
const noWordTimes = "no word times: captions show one line per segment, and clips get no teaser"

// transcriptImport reads the .srt or .vtt file of --from as the transcript
// of a recording, in place of the one it has.
func transcriptImport(c call) int {
	src, err := findSource(c)
	if err != nil {
		return c.fail(err)
	}
	from, lang := c.vals["--from"], c.vals["--language"]
	if from == "" {
		return c.fail(c.usage("transcript import: --from FILE is the .srt or .vtt file to read"))
	}
	if lang != "" && (lang == media.AutoLanguage || !media.ValidLanguage(lang)) {
		return c.fail(c.usage("--language is here the code of the file's language, such as en or id, not %q; leave it out when you do not know it", lang))
	}
	if err := sourceBusy(c.ctx, src); err != nil {
		return c.fail(err)
	}
	abs, subs, err := readSubtitles(from, src.DurationSec)
	if err != nil {
		return c.fail(err)
	}
	_, err = inventory.GetTranscript(c.ctx, src.ID)
	if err != nil && !isNotFound(err) {
		return c.fail(storeErr(err))
	}
	d := transcriptImportData{Source: src.Name, File: abs, Format: subs.Format, Language: lang,
		SegmentCount: len(subs.Segments), SkippedCount: subs.Skipped + subs.Outside, Replaced: err == nil,
		Note: importNote(subs, lang), Next: "trady moment create " + shellQuote(src.Name)}
	if c.on("--dry-run") {
		out.P.DryRun()
		d.dryRun = true
		out.P.Print(d)
		return 0
	}
	if _, err := inventory.ImportTranscript(c.ctx, src.ID, subs.Format, lang, subs.Segments); err != nil {
		return c.fail(storeErr(err))
	}
	out.P.Print(d)
	return 0
}

// readSubtitles reads the subtitle file at path for a recording of
// durationSec seconds, and gives its absolute path. A path that is not a
// readable file is FILE_NOT_FOUND, a file Trady cannot use SUBTITLE_INVALID.
func readSubtitles(path string, durationSec float64) (string, media.Subtitles, error) {
	const hint = "give the path of an .srt or .vtt file"
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", media.Subtitles{}, errc(codeFileNotFound, "%v", pathLine(err.Error()))
	}
	subs, err := media.ReadSubtitles(abs, durationSec)
	var pe *fs.PathError
	switch {
	case err == nil:
		return abs, subs, nil
	case media.SubtitleError(err):
		return abs, subs, errc(codeSubtitleInvalid, "%s: %v", pathLine(abs), pathLine(err.Error()))
	case errors.Is(err, fs.ErrNotExist):
		return abs, subs, errc(codeFileNotFound, "no file at %s", pathLine(abs)).WithHint(hint)
	case errors.As(err, &pe):
		err = pe.Err // the message names the path
	}
	return abs, subs, errc(codeFileNotFound, "%s: %v", pathLine(abs), pathLine(err.Error())).WithHint(hint)
}

// importNote says what the transcript made of subs lacks, and what of the
// file was changed or left out.
func importNote(subs media.Subtitles, lang string) string {
	notes := []string{noWordTimes}
	switch {
	case lang == "":
		notes = append(notes, "no --language given: moments are scored with the English cue words")
	case !media.HasCueWords(lang):
		notes = append(notes, "moments are scored without cue words: "+cueWordsFor(lang))
	}
	for _, n := range []struct {
		count int
		what  string
	}{
		{subs.Skipped, "skipped: no spoken text, broken times, or too short or too long"},
		{subs.Outside, "skipped: after the end of the recording"},
		{subs.Moved, "out of order, put in order"},
		{subs.Overlaps, "overlapping, cut or joined"},
	} {
		if n.count > 0 {
			notes = append(notes, plural(n.count, "cue")+" "+n.what)
		}
	}
	return joinNotes(notes)
}

type transcriptImportData struct {
	Source       string `json:"source"`
	File         string `json:"file"`
	Format       string `json:"format"`             // srt or vtt, by what the file holds
	Language     string `json:"language,omitempty"` // given with --language
	SegmentCount int    `json:"segment_count"`
	WordCount    int    `json:"word_count"` // 0: a subtitle file gives no word its own time
	SkippedCount int    `json:"skipped_count"`
	Replaced     bool   `json:"replaced"` // the recording had a transcript, which this one replaces
	Note         string `json:"note"`
	Next         string `json:"next"`
	dryRun       bool
}

func (d transcriptImportData) Text() string {
	var b strings.Builder
	verb, instead := "imported", ", in place of the one it had"
	if d.dryRun {
		verb, instead = "would import", ", in place of the one it has"
	}
	if !d.Replaced {
		instead = ""
	}
	fmt.Fprintf(&b, "%s the transcript of %s from %s (%s, %s)%s\nnote: %s",
		verb, out.SafeText(d.Source), pathLine(d.File), d.Format, plural(d.SegmentCount, "segment"), instead, d.Note)
	if !d.dryRun {
		b.WriteString("\nnext: " + d.Next)
	}
	return b.String()
}
