package cli

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/sgnd/trady/internal/inventory"
	"github.com/sgnd/trady/internal/media"
	"github.com/sgnd/trady/internal/out"
)

// transcriptEngines is the error for the first program or model that a
// transcription needs and this computer lacks, or nil. The hint names the
// command that shows how to get it.
func transcriptEngines(name string) error {
	if ff, _ := media.LookPath(); ff == "" {
		return errc(codeEngineMissing, "transcribing %s needs ffmpeg, which is not installed", name).
			WithHint("`trady engine install ffmpeg` shows how to install it")
	}
	if media.WhisperPath() == "" {
		return errc(codeEngineMissing, "transcribing %s needs whisper-cli, which is not installed", name).
			WithHint("`trady engine install whisper-cli` shows how to install it")
	}
	if media.ModelPath() == "" {
		return errc(codeModelMissing, "transcribing %s needs a whisper model, which is not on this computer", name).
			WithHint("`trady model install base` shows how to get it")
	}
	return nil
}

// transcriptCreate makes the timed text of a recording as a long run. The
// programs and the model it needs are checked before the run starts.
func transcriptCreate(c call) int {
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
	var flags map[string]string
	if v := c.vals["--language"]; v != "" {
		if !media.ValidLanguage(v) {
			return c.fail(c.usage("--language is auto or a language code whisper.cpp knows, such as en or id, not %q", v))
		}
		flags = map[string]string{"--language": v}
	}
	if err := transcriptEngines(src.Name); err != nil {
		return c.fail(err)
	}
	if c.on("--dry-run") {
		what := "makes the transcript of " + out.SafeText(src.Name) + " with " + filepath.Base(media.ModelPath())
		if v := flags["--language"]; v != "" && v != media.AutoLanguage {
			what += " in the language " + v
		}
		if _, err := inventory.GetTranscript(c.ctx, src.ID); err == nil {
			what += ", in place of the one it has"
		}
		return planRun(c, src, flags, what)
	}
	return startRun(c, src, flags, wait)
}

// transcriptWork transcribes the recording of a run of `transcript
// create` and saves the transcript in place of an older one.
func transcriptWork(ctx context.Context, src inventory.Source, flags map[string]string, log *runLog) workResult {
	// a run started before --language existed has none: auto
	lang := flags["--language"]
	if lang != "" && !media.ValidLanguage(lang) {
		return failed(errc(codeError, "the run names an unknown language %q", lang))
	}
	if err := transcriptEngines(src.Name); err != nil {
		return failed(err)
	}
	log.step(ctx, "transcribing %s with %s", out.SafeText(src.Name), filepath.Base(media.ModelPath()))
	tctx, cancel := media.WithTimeout(ctx)
	defer cancel()
	tr, err := media.Transcribe(tctx, src.Path, lang)
	if err != nil {
		return failed(err)
	}
	t, err := inventory.SaveTranscript(ctx, src.ID, tr.Model, tr.Language, tr.Segments)
	if err != nil {
		return failed(storeErr(err))
	}
	d := transcriptCreateData{Source: src.Name, Model: t.Model, Language: t.Language, SegmentCount: len(t.Segments),
		Next: "trady transcript read " + shellQuote(src.Name)}
	if !media.HasCueWords(t.Language) {
		d.Note = "moments are scored without cue words: " + cueWordsFor(t.Language)
	}
	for _, s := range t.Segments {
		d.WordCount += len(s.Words)
	}
	return workResult{status: "done", data: d}
}

// transcriptCreateData is the result of `transcript create`; the text
// itself is printed by `transcript read`.
type transcriptCreateData struct {
	Source       string `json:"source"`
	Model        string `json:"model"`
	Language     string `json:"language,omitempty"` // given with --language, else found by whisper.cpp
	SegmentCount int    `json:"segment_count"`
	WordCount    int    `json:"word_count"` // words with their own time, for word-by-word captions
	Note         string `json:"note,omitempty"`
	Next         string `json:"next"`
}

func (d transcriptCreateData) Text() string {
	lang := ""
	if d.Language != "" {
		lang = " in " + d.Language
	}
	s := fmt.Sprintf("transcript of %s%s: %s, %s (%s)",
		out.SafeText(d.Source), lang, plural(d.SegmentCount, "segment"), plural(d.WordCount, "timed word"), d.Model)
	if d.Note != "" {
		s += "\nnote: " + d.Note
	}
	return s + "\nnext: " + d.Next
}

// cueWordsFor says which languages have cue words, and that lang is not
// one of them.
func cueWordsFor(lang string) string {
	return "Trady has cue words for " + strings.Join(media.CueLanguages(), " and ") + ", not for " + out.SafeText(lang)
}

func transcriptRead(c call) int {
	src, err := findSource(c)
	if err != nil {
		return c.fail(err)
	}
	t, err := inventory.GetTranscript(c.ctx, src.ID)
	if err != nil {
		return c.fail(transcriptErr(src, err))
	}
	out.P.Print(transcriptData(t))
	return 0
}

func transcriptRemove(c call) int {
	src, err := findSource(c)
	if err != nil {
		return c.fail(err)
	}
	if err := sourceBusy(c.ctx, src); err != nil {
		return c.fail(err)
	}
	if c.on("--dry-run") {
		if _, err := inventory.GetTranscript(c.ctx, src.ID); err != nil {
			return c.fail(transcriptErr(src, err))
		}
		out.P.DryRun()
		out.P.Print(removedData{Source: src.Name, Removed: "transcript", Count: 1,
			note: "would remove the transcript of " + out.SafeText(src.Name)})
		return 0
	}
	if err := inventory.RemoveTranscript(c.ctx, src.ID); err != nil {
		return c.fail(transcriptErr(src, err))
	}
	out.P.Print(removedData{Source: src.Name, Removed: "transcript", Count: 1,
		note: "removed the transcript of " + out.SafeText(src.Name)})
	return 0
}

func transcriptErr(src inventory.Source, err error) error {
	if isNotFound(err) {
		return errc(codeTranscriptNotFound, "recording %q has no transcript", src.Name).
			WithHint("make one with `trady transcript create " + shellQuote(src.Name) + "`" + nameNote(src.Name))
	}
	return storeErr(err)
}

type transcriptData inventory.Transcript

func (d transcriptData) Text() string {
	if len(d.Segments) == 0 {
		return "transcript is empty (no speech found)"
	}
	var b strings.Builder
	for _, s := range d.Segments {
		fmt.Fprintf(&b, "%7.1f %7.1f  %s\n", s.StartSec, s.EndSec, out.SafeText(s.Text))
	}
	return strings.TrimSuffix(b.String(), "\n")
}
