package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"time"

	"github.com/sgnd/trady/internal/sealdb"
	"github.com/sgnd/trady/internal/sealrow"
	"github.com/sgnd/trady/internal/store"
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
func decodeRun(b []byte) (Run, error) {
	var r Run
	return r, json.Unmarshal(b, &r)
}

// ErrConflict means a source with that name already exists.
var ErrConflict = errors.New("already exists")

// Ready opens the store, making it when there is none, and lets it go:
// a command checks the store and its key with it before slower work.
func Ready(ctx context.Context) error {
	return withDB(ctx, true, func(*sealdb.DB) error { return nil })
}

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
		Codec: probe.Codec, ProbeNote: probe.ProbeNote, Link: probe.Link, AddedAt: time.Now().UTC(),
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

// SetSourceSize corrects the picture size of recording id, in one step
// under the store's lock, and leaves the rest of its record as it is.
func SetSourceSize(ctx context.Context, id string, width, height int) error {
	return withDB(ctx, false, func(db *sealdb.DB) error {
		return db.Update(ctx, func(tx *sealdb.Tx) error {
			rec, err := tx.Get(id)
			if err != nil {
				return err
			}
			if rec.Deleted || rec.Type != TypeSource {
				return sealdb.ErrNotFound
			}
			s, err := decodeSource(rec.Data)
			if err != nil {
				return err
			}
			s.Width, s.Height = width, height
			b, err := json.Marshal(s)
			if err != nil {
				return err
			}
			_, err = tx.Put(TypeSource, id, b)
			return err
		})
	})
}

// RemoveSource takes a recording out of trady's list with every record that
// hangs on it: its transcript, moments, clips, runs and the records of the
// files an export wrote. Files on disk stay.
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
	runs, err := ListRuns(ctx)
	if err != nil {
		return err
	}
	for _, r := range runs {
		if r.SourceID == s.ID {
			if err := deleteID(ctx, r.ID); err != nil {
				return err
			}
		}
	}
	files, err := ListWritten(ctx)
	if err != nil {
		return err
	}
	for _, f := range files {
		if f.SourceID == s.ID {
			if err := deleteID(ctx, f.ID); err != nil {
				return err
			}
		}
	}
	return deleteID(ctx, s.ID)
}

// SaveTranscript stores the transcript of a source in the language lang
// ("" when it is not known), replacing an older one.
func SaveTranscript(ctx context.Context, sourceID, model, lang string, segs []Segment) (Transcript, error) {
	return saveTranscript(ctx, Transcript{SourceID: sourceID, Model: model, Language: lang, Segments: segs})
}

// ImportTranscript stores the segments read from a subtitle file of the
// given format as the transcript of a source, replacing an older one.
func ImportTranscript(ctx context.Context, sourceID, format, lang string, segs []Segment) (Transcript, error) {
	return saveTranscript(ctx, Transcript{SourceID: sourceID, Imported: format, Language: lang, Segments: segs})
}

func saveTranscript(ctx context.Context, t Transcript) (Transcript, error) {
	if old, err := GetTranscript(ctx, t.SourceID); err == nil {
		t.ID = old.ID
	} else if t.ID, err = sealrow.NewID(); err != nil {
		return Transcript{}, err
	}
	t.CreatedAt = time.Now().UTC()
	_, err := putJSON(ctx, TypeTranscript, t.ID, t)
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

// SameWindow says whether two moments cover the same span of their
// recording, to the millisecond.
func SameWindow(a, b Moment) bool {
	ms := func(sec float64) int64 { return int64(math.Round(sec * 1000)) }
	return a.SourceID == b.SourceID && ms(a.StartSec) == ms(b.StartSec) && ms(a.EndSec) == ms(b.EndSec)
}

// MatchWindows gives each moment in made the ID of a scored moment in old
// over the same window, so a new scoring keeps the IDs of the windows it
// makes again; the others get no ID. It returns the IDs of the scored
// moments in old that are not made again. Picks in old are left alone.
func MatchWindows(old, made []Moment) (matched []Moment, gone map[string]bool) {
	gone = map[string]bool{}
	for _, m := range old {
		if !m.Picked {
			gone[m.ID] = true
		}
	}
	matched = make([]Moment, len(made))
	for i, m := range made {
		m.ID = ""
		for _, o := range old {
			if gone[o.ID] && SameWindow(o, m) {
				m.ID = o.ID
				delete(gone, o.ID)
				break
			}
		}
		matched[i] = m
	}
	return matched, gone
}

// ReplaceScored puts the scored moments made in place of the scored
// moments of a source, in one change of the store. A moment made over the
// window of a saved scored one keeps that one's ID (MatchWindows), so its
// clip records, and the files they name, stay its own. The saved scored
// moments that are not made again go with their clip records; the files
// stay. Picked moments and their clips stay. It returns the saved moments
// and how many clip records went.
func ReplaceScored(ctx context.Context, sourceID string, made []Moment) ([]Moment, int, error) {
	var saved []Moment
	dropped := 0
	err := withDB(ctx, true, func(db *sealdb.DB) error {
		return db.Update(ctx, func(tx *sealdb.Tx) error {
			saved, dropped = nil, 0
			old, err := listOf(tx, TypeMoment, decodeMoment, func(m Moment) bool { return m.SourceID == sourceID })
			if err != nil {
				return err
			}
			clips, err := listOf(tx, TypeClip, decodeClip, func(c Clip) bool { return c.SourceID == sourceID })
			if err != nil {
				return err
			}
			matched, gone := MatchWindows(old, made)
			for _, m := range matched {
				if m.ID == "" {
					if m.ID, err = sealrow.NewID(); err != nil {
						return err
					}
				}
				m.SourceID = sourceID
				b, err := json.Marshal(m)
				if err != nil {
					return err
				}
				if _, err := tx.Put(TypeMoment, m.ID, b); err != nil {
					return err
				}
				saved = append(saved, m)
			}
			for id := range gone {
				if err := tx.Delete(id); err != nil {
					return err
				}
			}
			for _, c := range clips {
				if gone[c.MomentID] {
					if err := tx.Delete(c.ID); err != nil {
						return err
					}
					dropped++
				}
			}
			return nil
		})
	})
	return saved, dropped, err
}

// listOf decodes the records of type typ in tx that keep says to keep.
func listOf[T any](tx *sealdb.Tx, typ string, decode func([]byte) (T, error), keep func(T) bool) ([]T, error) {
	rows, err := tx.List(typ)
	if err != nil {
		return nil, err
	}
	var out []T
	for _, r := range rows {
		v, err := decode(r.Data)
		if err != nil {
			return nil, err
		}
		if keep(v) {
			out = append(out, v)
		}
	}
	return out, nil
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
	m, err := getByID(ctx, TypeMoment, id, decodeMoment)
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

// RemoveClip removes one clip record; its file stays.
func RemoveClip(ctx context.Context, id string) error {
	return deleteID(ctx, id)
}

// AddRun records a new run under the ID its caller made.
func AddRun(ctx context.Context, r Run) error {
	if r.StartedAt.IsZero() {
		r.StartedAt = time.Now().UTC()
	}
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return withDB(ctx, true, func(db *sealdb.DB) error {
		return db.Update(ctx, func(tx *sealdb.Tx) error {
			if _, err := tx.Get(r.ID); err == nil {
				return fmt.Errorf("run %s: %w", r.ID, ErrConflict)
			}
			_, err := tx.Put(TypeRun, r.ID, b)
			return err
		})
	})
}

func GetRun(ctx context.Context, id string) (Run, error) {
	return getByID(ctx, TypeRun, id, decodeRun)
}

func ListRuns(ctx context.Context) ([]Run, error) {
	return listJSON(ctx, TypeRun, decodeRun)
}

// UpdateRun reads run id, lets change change it, and writes it, in one
// step under the store's lock: a worker and a command that change the
// same run at once both keep their change. An error from change writes
// nothing.
func UpdateRun(ctx context.Context, id string, change func(*Run) error) (Run, error) {
	var r Run
	err := withDB(ctx, false, func(db *sealdb.DB) error {
		return db.Update(ctx, func(tx *sealdb.Tx) error {
			rec, err := tx.Get(id)
			if err != nil {
				return err
			}
			if rec.Deleted || rec.Type != TypeRun {
				return sealdb.ErrNotFound
			}
			if r, err = decodeRun(rec.Data); err != nil {
				return err
			}
			if err := change(&r); err != nil {
				return err
			}
			b, err := json.Marshal(r)
			if err != nil {
				return err
			}
			_, err = tx.Put(TypeRun, id, b)
			return err
		})
	})
	return r, err
}

func RemoveRun(ctx context.Context, id string) error {
	return deleteID(ctx, id)
}

// settingID is the record ID of the setting key.
func settingID(key string) string { return "setting-" + key }

// GetSetting reads the setting key. A store with no such setting, or no
// store yet, is sealdb.ErrNotFound.
func GetSetting(ctx context.Context, key string) (Setting, error) {
	s, err := getByID(ctx, TypeSetting, settingID(key), decodeSetting)
	if errors.Is(err, store.ErrNoStore) {
		return Setting{}, sealdb.ErrNotFound
	}
	return s, err
}

// ReadSetting reads the setting key in a store that is open already, as
// doctor has it. ok is false when it is not set.
func ReadSetting(tx *sealdb.Tx, key string) (s Setting, ok bool, err error) {
	r, err := tx.Get(settingID(key))
	if errors.Is(err, sealdb.ErrNotFound) {
		return Setting{}, false, nil
	}
	if err != nil {
		return Setting{}, false, err
	}
	if r.Deleted || r.Type != TypeSetting {
		return Setting{}, false, nil
	}
	s, err = decodeSetting(r.Data)
	return s, err == nil, err
}

// SetSetting writes the setting s.Key, making the store when there is none.
func SetSetting(ctx context.Context, s Setting) error {
	if s.SetAt.IsZero() {
		s.SetAt = time.Now().UTC()
	}
	_, err := putJSON(ctx, TypeSetting, settingID(s.Key), s)
	return err
}

func decodeSetting(b []byte) (Setting, error) {
	var s Setting
	return s, json.Unmarshal(b, &s)
}
