package cli

import (
	"context"
	"fmt"

	"github.com/sgnd/trady/internal/inventory"
	"github.com/sgnd/trady/internal/media"
)

// cutPlan is how one moment is cut: what of the recording ffmpeg plays,
// and the clock its captions and its heading are timed on.
type cutPlan struct {
	parts  []media.Span // of the recording: a teaser when it has one, then the moment
	cuts   []media.Span // the pauses taken out of the parts
	played []media.Span // the parts on the clock without the cuts
	segs   []inventory.Segment
	teaser *media.Span // the first of parts; nil without one
	// pauseNote is why the pauses stay, when they were to be cut; ""
	// when they were looked for, also when there are none
	pauseNote string
	left      int // the pauses that stay because the moment has more than media.MaxPauses
}

// planCut plans the clip of moment m from the transcript segs in the
// language lang. The pauses are taken out first, so the teaser is chosen,
// and the captions are timed, on what the clip plays. Without pauses that
// is the recording's own clock.
func planCut(ctx context.Context, src inventory.Source, segs []inventory.Segment, lang string, m inventory.Moment, teaser, pauses bool) cutPlan {
	moment := media.Span{Start: m.StartSec, End: m.EndSec}
	p := cutPlan{segs: segs}
	if pauses {
		p.cuts, p.left, p.pauseNote = findPauses(ctx, src, segs, moment)
	}
	if len(p.cuts) > 0 {
		p.segs = media.PlayedSegments(segs, moment.Start, moment.End, p.cuts)
	}
	played := media.Played(moment, p.cuts)
	p.parts, p.played = []media.Span{moment}, []media.Span{played}
	if !teaser {
		return p
	}
	if t, ok := media.Teaser(p.segs, lang, played.Start, played.End); ok {
		at := media.Recorded(t, p.cuts)
		at = media.Span{Start: msRound(at.Start), End: msRound(at.End)}
		p.teaser = &at
		p.parts, p.played = append([]media.Span{at}, p.parts...), append([]media.Span{t}, p.played...)
	}
	return p
}

// findPauses are the pauses to cut out of a moment of src and how many
// more it has, or why they all stay. A moment without word times keeps them: without the times, soft
// speech cannot be told from silence.
func findPauses(ctx context.Context, src inventory.Source, segs []inventory.Segment, moment media.Span) ([]media.Span, int, string) {
	if !media.HasTimedWords(segs, moment.Start, moment.End) {
		return nil, 0, "pauses kept: the moment has no speech with word times"
	}
	sctx, cancel := media.WithTimeout(ctx)
	defer cancel()
	silent, err := media.Silences(sctx, src.Path, moment.Start, moment.End)
	if err != nil {
		return nil, 0, "pauses kept: ffmpeg could not read the sound"
	}
	cuts, left := media.Pauses(segs, moment.Start, moment.End, silent)
	return cuts, left, ""
}

// pausesShown is what `clip create` says about pauses, in its result and in
// its --dry-run.
type pausesShown struct {
	CutPauses  string   `json:"cut_pauses"`            // on: the pauses between words are cut short
	PausesCut  *int     `json:"pauses_cut,omitempty"`  // how many, over all clips; none with off, and in a dry run that cannot know yet
	PausesSec  *float64 `json:"pauses_sec,omitempty"`  // how many seconds shorter that makes the moments
	PausesNote string   `json:"pauses_note,omitempty"` // how many clips keep their pauses, and why; how many pauses stay past media.MaxPauses
	kept       int      // the clips of PausesNote
	left       int      // the pauses that stay past media.MaxPauses
}

// newPausesShown is --cut-pauses on, with nothing cut yet.
func newPausesShown() pausesShown {
	return pausesShown{CutPauses: modeOn, PausesCut: new(int), PausesSec: new(float64)}
}

// add counts the pauses of one clip. It changes no number that a result
// given earlier points to.
func (s *pausesShown) add(p cutPlan) {
	if s.CutPauses != modeOn {
		return
	}
	n, sec := *s.PausesCut+len(p.cuts), msRound(*s.PausesSec+clipLength(p.cuts))
	s.PausesCut, s.PausesSec = &n, &sec
	if p.pauseNote != "" {
		s.kept++
	}
	s.left += p.left
}

// leftNote says how many pauses stay because a moment has too many.
func leftNote(left int) string {
	if left == 0 {
		return ""
	}
	stay := "stay"
	if left == 1 {
		stay = "stays"
	}
	return fmt.Sprintf("%s %s: at most %d are cut in one clip, the longest", plural(left, "pause"), stay, media.MaxPauses)
}

func (s pausesShown) note(clips int) string {
	if s.kept == 0 {
		return leftNote(s.left)
	}
	return joinNotes([]string{fmt.Sprintf("%d of %d clips keep their pauses: their moments have no speech with word times, or ffmpeg could not read the sound", s.kept, clips), leftNote(s.left)})
}

// plan counts what a run would cut out of moments. When the run makes the
// transcript first (canCaption without a saved one), nothing is known yet.
func (s *pausesShown) plan(ctx context.Context, src inventory.Source, moments []inventory.Moment, teaser, canCaption bool) error {
	t, err := inventory.GetTranscript(ctx, src.ID)
	if err != nil && !isNotFound(err) {
		return err
	}
	if err != nil && canCaption {
		return nil
	}
	*s = newPausesShown()
	for _, m := range moments {
		s.add(planCut(ctx, src, t.Segments, t.Language, m, teaser, true))
	}
	s.PausesNote = s.note(len(moments))
	return nil
}

// text is the line about pauses, with its line break; "" when they stay.
func (s pausesShown) text(plan bool) string {
	if s.CutPauses != modeOn {
		return ""
	}
	line := fmt.Sprintf("\npauses: a silence of %g s or more between words is cut to %g s", media.PauseMin, media.PauseKeep)
	if s.PausesCut != nil {
		done := "cut"
		if plan {
			done = "to cut"
		}
		line += fmt.Sprintf("; %s %s, %.1f s in all", plural(*s.PausesCut, "pause"), done, *s.PausesSec)
	}
	if s.PausesNote != "" {
		line += "; " + s.PausesNote
	}
	return line
}
