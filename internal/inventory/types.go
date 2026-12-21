// Package inventory stores the sealed media records: sources, and the
// transcripts, moments, clips and jobs that hang on a source.
package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/sgnd/trady/internal/lockfile"
	"github.com/sgnd/trady/internal/sealdb"
	"github.com/sgnd/trady/internal/store"
)

const (
	TypeSource = "source"
	TypeMoment = "moment"
	TypeClip   = "clip"
	TypeJob    = "job"

	TypeTranscript = "transcript"
)

type Source struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Path        string    `json:"path"`
	DurationSec float64   `json:"duration_sec,omitempty"`
	Width       int       `json:"width,omitempty"`
	Height      int       `json:"height,omitempty"`
	Codec       string    `json:"codec,omitempty"`
	ProbeNote   string    `json:"probe_note,omitempty"`
	AddedAt     time.Time `json:"added_at"`
}

type Moment struct {
	ID       string  `json:"id"`
	SourceID string  `json:"source_id"`
	Title    string  `json:"title"`
	Category string  `json:"category"`
	Score    int     `json:"score"`
	StartSec float64 `json:"start_sec"`
	EndSec   float64 `json:"end_sec"`
	Picked   bool    `json:"picked,omitempty"` // set by a person or an agent with `moment add`, not scored
}

type Clip struct {
	ID       string `json:"id"`
	SourceID string `json:"source_id"`
	MomentID string `json:"moment_id"`
	Path     string `json:"path,omitempty"`
	Status   string `json:"status"` // pending|rendered|failed|skipped
	Note     string `json:"note,omitempty"`
}

// Segment is one timed piece of a transcript.
type Segment struct {
	StartSec float64 `json:"start_sec"`
	EndSec   float64 `json:"end_sec"`
	Text     string  `json:"text"`
	Words    []Word  `json:"words,omitempty"` // word times, when whisper.cpp gave them
}

// Word is one spoken word with its time in the source.
type Word struct {
	Text     string  `json:"text"`
	StartSec float64 `json:"start_sec"`
	EndSec   float64 `json:"end_sec"`
}

// Transcript is the timed text of a source, made locally by whisper.cpp.
type Transcript struct {
	ID        string    `json:"id"`
	SourceID  string    `json:"source_id"`
	Model     string    `json:"model"`
	Segments  []Segment `json:"segments"`
	CreatedAt time.Time `json:"created_at"`
}

type Job struct {
	ID         string     `json:"id"`
	Kind       string     `json:"kind"`
	SourceID   string     `json:"source_id,omitempty"`
	Status     string     `json:"status"` // running|done|partial|failed
	Message    string     `json:"message,omitempty"`
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
}

// lockWait is how long a command waits for another trady process to let
// the store go.
var lockWait = 30 * time.Second

// withDB opens the store, brings it to this version, and runs fn, while it
// holds the store's lock. fn never calls withDB again: the lock is not
// taken twice.
func withDB(ctx context.Context, create bool, fn func(*sealdb.DB) error) error {
	if err := store.EnsureHome(); err != nil {
		return err
	}
	lctx, cancel := context.WithTimeout(ctx, lockWait)
	defer cancel()
	unlock, err := lockfile.Lock(lctx, store.Path(store.LockFile))
	if errors.Is(err, lockfile.ErrBusy) {
		return fmt.Errorf("%w: waited %s", store.ErrBusy, lockWait)
	}
	if err != nil {
		return err
	}
	defer unlock()
	db, _, err := store.Open(ctx, create)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := upgrade(ctx, db); err != nil {
		return err
	}
	return fn(db)
}

func putJSON(ctx context.Context, typ, id string, v any) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	var outID string
	err = withDB(ctx, true, func(db *sealdb.DB) error {
		return db.Update(ctx, func(tx *sealdb.Tx) error {
			r, err := tx.Put(typ, id, b)
			if err != nil {
				return err
			}
			outID = r.ID
			return nil
		})
	})
	return outID, err
}

func listJSON[T any](ctx context.Context, typ string, decode func([]byte) (T, error)) ([]T, error) {
	out := []T{}
	err := withDB(ctx, false, func(db *sealdb.DB) error {
		return db.View(ctx, func(tx *sealdb.Tx) error {
			rows, err := tx.List(typ)
			if err != nil {
				return err
			}
			for _, r := range rows {
				v, err := decode(r.Data)
				if err != nil {
					return err
				}
				out = append(out, v)
			}
			return nil
		})
	})
	if errors.Is(err, store.ErrNoStore) {
		return []T{}, nil
	}
	return out, err
}

func getByID[T any](ctx context.Context, id string, decode func([]byte) (T, error)) (T, error) {
	var zero T
	var found T
	err := withDB(ctx, false, func(db *sealdb.DB) error {
		return db.View(ctx, func(tx *sealdb.Tx) error {
			r, err := tx.Get(id)
			if err != nil {
				return err
			}
			if r.Deleted {
				return sealdb.ErrNotFound
			}
			v, err := decode(r.Data)
			if err != nil {
				return err
			}
			found = v
			return nil
		})
	})
	if err != nil {
		return zero, err
	}
	return found, nil
}

func deleteID(ctx context.Context, id string) error {
	return withDB(ctx, false, func(db *sealdb.DB) error {
		return db.Update(ctx, func(tx *sealdb.Tx) error {
			return tx.Delete(id)
		})
	})
}
