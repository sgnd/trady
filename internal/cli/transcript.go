package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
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
	if err := relativeModel(media.ModelEnv); err != nil {
		return err
	}
	if media.ModelPath() == "" {
		return errc(codeModelMissing, "transcribing %s needs a whisper model, which is not on this computer", name).
			WithHint("`trady model install base` shows how to get it")
	}
	return nil
}

// relativeModel is the error for a model named by a relative path in the
// variable env, or nil.
func relativeModel(env string) error {
	if !media.RelativePath(env) {
		return nil
	}
	return errc(codeModelMissing, "%s is %s, which is not an absolute path; a run works in another folder and would not find the file", env, pathLine(os.Getenv(env))).
		WithHint("set " + env + " to the whole path of the model file, from the root of the disk, then run it again")
}

// voiceModel is the voice detection model a run with --voice-detection on
// uses, or the error for what is missing: the model, or a whisper-cli that
// has the option.
func voiceModel(ctx context.Context, name string) (string, error) {
	if err := relativeModel(media.VoiceModelEnv); err != nil {
		return "", err
	}
	model := media.VoiceModelPath()
	if model == "" {
		return "", errc(codeModelMissing, "voice detection for %s needs a voice detection model, and %s names no file that is there", name, media.VoiceModelEnv).
			WithHint("get a Silero VAD model for whisper.cpp (docs/features/captions.md#voice-detection says where), set " + media.VoiceModelEnv + " to its path, then run it again; or leave out --voice-detection")
	}
	if !media.WhisperHasVoice(ctx) {
		return "", errc(codeEngineFailed, "this whisper-cli has no voice detection: it is older than the option --vad").
			WithHint("install a newer one: `trady engine install whisper-cli` shows how; or leave out --voice-detection")
	}
	return model, nil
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
	voice := modeOff
	if v := c.vals["--voice-detection"]; v != "" {
		if v != modeOn && v != modeOff {
			return c.fail(c.usage("--voice-detection is on or off, not %q", v))
		}
		voice = v
	}
	if err := transcriptEngines(src.Name); err != nil {
		return c.fail(err)
	}
	if voice == modeOn {
		if _, err := voiceModel(c.ctx, src.Name); err != nil {
			return c.fail(err)
		}
		if flags == nil {
			flags = map[string]string{}
		}
		flags["--voice-detection"] = modeOn
	}
	if c.on("--dry-run") {
		what := "makes the transcript of " + out.SafeText(src.Name) + " with " + filepath.Base(media.ModelPath())
		if v := flags["--language"]; v != "" && v != media.AutoLanguage {
			what += " in the language " + v
		}
		if voice == modeOn {
			what += ", leaving out what voice detection hears as no speech"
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
	// a run started before --voice-detection existed has none: off
	voice, model := modeOff, ""
	if flags["--voice-detection"] == modeOn {
		m, err := voiceModel(ctx, src.Name)
		if err != nil {
			return failed(err)
		}
		voice, model = modeOn, m
	}
	log.step(ctx, "transcribing %s with %s", out.SafeText(src.Name), filepath.Base(media.ModelPath()))
	tctx, cancel := media.WithTimeout(ctx)
	defer cancel()
	tr, err := media.Transcribe(tctx, src.Path, lang, model)
	var we *media.WhisperError
	if voice == modeOn && errors.As(err, &we) {
		return failed(errc(codeError, "%v", err).
			WithHint("check that " + media.VoiceModelEnv + " names a Silero VAD model in whisper.cpp's form (docs/features/captions.md#voice-detection): whisper-cli fails on any other file; without --voice-detection it is not used"))
	}
	if err != nil {
		return failed(err)
	}
	t, err := inventory.SaveTranscript(ctx, src.ID, tr.Model, tr.Language, tr.Segments)
	if err != nil {
		return failed(storeErr(err))
	}
	d := transcriptCreateData{Source: src.Name, Model: t.Model, Language: t.Language, VoiceDetection: voice, SegmentCount: len(t.Segments),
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
	Source   string `json:"source"`
	Model    string `json:"model"`
	Language string `json:"language,omitempty"` // given with --language, else found by whisper.cpp
	// VoiceDetection is on when whisper.cpp left out the parts without speech
	VoiceDetection string `json:"voice_detection"`
	SegmentCount   int    `json:"segment_count"`
	WordCount      int    `json:"word_count"` // words with their own time, for word-by-word captions
	Note           string `json:"note,omitempty"`
	Next           string `json:"next"`
}

func (d transcriptCreateData) Text() string {
	lang := ""
	if d.Language != "" {
		lang = " in " + d.Language
	}
	s := fmt.Sprintf("transcript of %s%s: %s, %s (%s)",
		out.SafeText(d.Source), lang, plural(d.SegmentCount, "segment"), plural(d.WordCount, "timed word"), d.Model)
	if d.VoiceDetection == modeOn {
		s += "\nvoice detection: on"
	}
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
