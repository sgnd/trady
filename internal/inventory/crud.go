package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/sgnd/trady/internal/sealdb"
	"github.com/sgnd/trady/internal/sealrow"
)

func decodeSource(b []byte) (Source, error) {
	var s Source
	return s, json.Unmarshal(b, &s)
}
func decodeMoment(b []byte) (Moment, error) {
	var m Moment
	return m, json.Unmarshal(b, &m)
}
func decodeClip(b []byte) (Clip, error) {
	var c Clip
	return c, json.Unmarshal(b, &c)
}
func decodeJob(b []byte) (Job, error) {
	var j Job
	return j, json.Unmarshal(b, &j)
}

// ErrConflict means a source with that name already exists.
var ErrConflict = errors.New("already exists")

func AddSource(ctx context.Context, name, path string, probe Source) (Source, error) {
	if name == "" {
		name = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	}
	if _, err := GetSource(ctx, name); err == nil {
		return Source{}, fmt.Errorf("source %q: %w", name, ErrConflict)
	}
	id, err := sealrow.NewID()
	if err != nil {
		return Source{}, err
	}
	s := Source{
		ID: id, Name: name, Path: path,
		DurationSec: probe.DurationSec, Width: probe.Width, Height: probe.Height,
		Codec: probe.Codec, ProbeNote: probe.ProbeNote, AddedAt: time.Now().UTC(),
	}
	_, err = putJSON(ctx, TypeSource, id, s)
	return s, err
}

func ListSources(ctx context.Context) ([]Source, error) {
	return listJSON(ctx, TypeSource, decodeSource)
}

func GetSource(ctx context.Context, idOrName string) (Source, error) {
	all, err := ListSources(ctx)
	if err != nil {
		return Source{}, err
	}
	for _, s := range all {
		if s.ID == idOrName || s.Name == idOrName {
			return s, nil
		}
	}
	return Source{}, sealdb.ErrNotFound
}

// RemoveSource takes a recording out of trady's list with every record that
// hangs on it: its transcript, moments, clips and jobs. Files on disk stay.
func RemoveSource(ctx context.Context, idOrName string) error {
	s, err := GetSource(ctx, idOrName)
	if err != nil {
		return err
	}
	if err := RemoveTranscript(ctx, s.ID); err != nil && !errors.Is(err, sealdb.ErrNotFound) {
		return err
	}
	if _, err := ClearOutput(ctx, s.ID); err != nil {
		return err
	}
	jobs, err := ListJobs(ctx)
	if err != nil {
		return err
	}
	for _, j := range jobs {
		if j.SourceID == s.ID {
			if err := deleteID(ctx, j.ID); err != nil {
				return err
			}
		}
	}
	return deleteID(ctx, s.ID)
}

// SaveTranscript stores the transcript of a source, replacing an older one.
func SaveTranscript(ctx context.Context, sourceID, model string, segs []Segment) (Transcript, error) {
	id := ""
	if old, err := GetTranscript(ctx, sourceID); err == nil {
		id = old.ID
	} else {
		var err error
		if id, err = sealrow.NewID(); err != nil {
			return Transcript{}, err
		}
	}
	t := Transcript{ID: id, SourceID: sourceID, Model: model, Segments: segs, CreatedAt: time.Now().UTC()}
	_, err := putJSON(ctx, TypeTranscript, id, t)
	return t, err
}

// GetTranscript returns the transcript of a source.
func GetTranscript(ctx context.Context, sourceID string) (Transcript, error) {
	all, err := listJSON(ctx, TypeTranscript, func(b []byte) (Transcript, error) {
		var t Transcript
		return t, json.Unmarshal(b, &t)
	})
	if err != nil {
		return Transcript{}, err
	}
	for _, t := range all {
		if t.SourceID == sourceID {
			return t, nil
		}
	}
	return Transcript{}, sealdb.ErrNotFound
}

// RemoveTranscript removes the transcript of a source.
func RemoveTranscript(ctx context.Context, sourceID string) error {
	t, err := GetTranscript(ctx, sourceID)
	if err != nil {
		return err
	}
	return deleteID(ctx, t.ID)
}

// ClearOutput removes every moment and clip of a source and says how many
// moments went.
func ClearOutput(ctx context.Context, sourceID string) (int, error) {
	moments, err := ListMoments(ctx, sourceID)
	if err != nil {
		return 0, err
	}
	for _, m := range moments {
		if err := deleteID(ctx, m.ID); err != nil {
			return 0, err
		}
	}
	clips, err := ListClips(ctx, sourceID)
	if err != nil {
		return 0, err
	}
	for _, c := range clips {
		if err := deleteID(ctx, c.ID); err != nil {
			return 0, err
		}
	}
	return len(moments), nil
}

// ClearSuggested removes the scored moments and every clip of a source and
// keeps the moments a person or an agent picked with `moment add`.
func ClearSuggested(ctx context.Context, sourceID string) error {
	moments, err := ListMoments(ctx, sourceID)
	if err != nil {
		return err
	}
	for _, m := range moments {
		if m.Picked {
			continue
		}
		if err := deleteID(ctx, m.ID); err != nil {
			return err
		}
	}
	return ClearClips(ctx, sourceID)
}

// ClearClips removes every clip record of a source; the files stay.
func ClearClips(ctx context.Context, sourceID string) error {
	clips, err := ListClips(ctx, sourceID)
	if err != nil {
		return err
	}
	for _, c := range clips {
		if err := deleteID(ctx, c.ID); err != nil {
			return err
		}
	}
	return nil
}

// ClearPicks removes the picked moments of a source, so the next run scores
// the transcript again, and says how many went. Their clips go with them.
func ClearPicks(ctx context.Context, sourceID string) (int, error) {
	moments, err := ListMoments(ctx, sourceID)
	if err != nil {
		return 0, err
	}
	picked := map[string]bool{}
	for _, m := range moments {
		if m.Picked {
			picked[m.ID] = true
			if err := deleteID(ctx, m.ID); err != nil {
				return 0, err
			}
		}
	}
	return len(picked), removeClipsOf(ctx, sourceID, picked)
}

// RemoveMoment removes one moment and the clips cut from it.
func RemoveMoment(ctx context.Context, id string) error {
	m, err := getByID(ctx, id, decodeMoment)
	if err != nil {
		return err
	}
	if err := deleteID(ctx, m.ID); err != nil {
		return err
	}
	return removeClipsOf(ctx, m.SourceID, map[string]bool{m.ID: true})
}

func removeClipsOf(ctx context.Context, sourceID string, moments map[string]bool) error {
	clips, err := ListClips(ctx, sourceID)
	if err != nil {
		return err
	}
	for _, c := range clips {
		if moments[c.MomentID] {
			if err := deleteID(ctx, c.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

func AddMoment(ctx context.Context, m Moment) (Moment, error) {
	id, err := sealrow.NewID()
	if err != nil {
		return Moment{}, err
	}
	m.ID = id
	_, err = putJSON(ctx, TypeMoment, id, m)
	return m, err
}

// ListMoments lists the moments of a source, or every moment for "".
func ListMoments(ctx context.Context, sourceID string) ([]Moment, error) {
	all, err := listJSON(ctx, TypeMoment, decodeMoment)
	if err != nil {
		return nil, err
	}
	out := []Moment{}
	for _, m := range all {
		if sourceID == "" || m.SourceID == sourceID {
			out = append(out, m)
		}
	}
	return out, nil
}

func AddClip(ctx context.Context, c Clip) (Clip, error) {
	id, err := sealrow.NewID()
	if err != nil {
		return Clip{}, err
	}
	c.ID = id
	_, err = putJSON(ctx, TypeClip, id, c)
	return c, err
}

// ListClips lists the clips of a source, or every clip for "".
func ListClips(ctx context.Context, sourceID string) ([]Clip, error) {
	all, err := listJSON(ctx, TypeClip, decodeClip)
	if err != nil {
		return nil, err
	}
	out := []Clip{}
	for _, c := range all {
		if sourceID == "" || c.SourceID == sourceID {
			out = append(out, c)
		}
	}
	return out, nil
}

func SaveClip(ctx context.Context, c Clip) error {
	_, err := putJSON(ctx, TypeClip, c.ID, c)
	return err
}

func AddJob(ctx context.Context, j Job) (Job, error) {
	id, err := sealrow.NewID()
	if err != nil {
		return Job{}, err
	}
	j.ID = id
	if j.StartedAt.IsZero() {
		j.StartedAt = time.Now().UTC()
	}
	_, err = putJSON(ctx, TypeJob, id, j)
	return j, err
}

func ListJobs(ctx context.Context) ([]Job, error) {
	return listJSON(ctx, TypeJob, decodeJob)
}

func SaveJob(ctx context.Context, j Job) error {
	_, err := putJSON(ctx, TypeJob, j.ID, j)
	return err
}
