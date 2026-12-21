package cli

import (
	"fmt"
	"strings"

	"github.com/sgnd/trady/internal/inventory"
	"github.com/sgnd/trady/internal/media"
	"github.com/sgnd/trady/internal/out"
)

// transcriptEngines is the error for the first program or model that a
// transcription needs and this computer lacks, or nil.
func transcriptEngines(name string) error {
	if ff, _ := media.LookPath(); ff == "" {
		return errc(codeEngineMissing, "transcribing %s needs ffmpeg, which is not installed", name)
	}
	if media.WhisperPath() == "" {
		return errc(codeEngineMissing, "transcribing %s needs whisper-cli, which is not installed", name)
	}
	if media.ModelPath() == "" {
		return errc(codeModelMissing, "transcribing %s needs a whisper model, which is not on this computer", name)
	}
	return nil
}

func transcriptCreate(c call) int {
	src, err := findSource(c)
	if err != nil {
		return c.fail(err)
	}
	if err := transcriptEngines(src.Name); err != nil {
		return c.fail(err)
	}
	tctx, cancel := media.WithTimeout(c.ctx)
	defer cancel()
	segs, model, err := media.Transcribe(tctx, src.Path)
	if err != nil {
		return c.fail(err)
	}
	t, err := inventory.SaveTranscript(c.ctx, src.ID, model, segs)
	if err != nil {
		return c.fail(storeErr(err))
	}
	out.P.Print(transcriptData(t))
	return 0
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
			WithHint("make one with `trady transcript create " + shellQuote(src.Name) + "`")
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
