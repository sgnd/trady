// Package inventory stores the sealed media records: sources, and the
// transcripts, moments, clips and runs that hang on a source.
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
	TypeRun    = "run"

	TypeTranscript = "transcript"
	TypeSetting    = "setting"
)

type Source struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Path        string  `json:"path"`
	DurationSec float64 `json:"duration_sec,omitempty"`
	Width       int     `json:"width,omitempty"`
	Height      int     `json:"height,omitempty"`
	Codec       string  `json:"codec,omitempty"`
	ProbeNote   string  `json:"probe_note,omitempty"`
	// Link is the link the recording was fetched from with yt-dlp, as
	// Trady rebuilt it; empty for a file the person gave.
	Link    string    `json:"link,omitempty"`
	AddedAt time.Time `json:"added_at"`
}

// Setting is one of Trady's settings in the sealed store, set with
// `trady config set`. A different TRADY_HOME is a different store, with
// its own settings.
type Setting struct {
	Key   string    `json:"key"`
	Value string    `json:"value"`
	SetAt time.Time `json:"set_at"`
	How   string    `json:"how"` // how it was set, in words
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
	// Signals say what each signal added to the score, when `moment create
	// --signals` named more than the words; none for the words alone.
	Signals []MomentSignal `json:"signals,omitempty"`
}

// MomentSignal is what one signal added to the score of a scored moment.
type MomentSignal struct {
	Signal string   `json:"signal"`         // words, loudness, chat, scene or topic
	Part   *float64 `json:"part,omitempty"` // how strong it is in the moment, 0 to 1; none for the words
	Points float64  `json:"points"`         // what it added to the score
}

type Clip struct {
	ID       string `json:"id"`
	SourceID string `json:"source_id"`
	MomentID string `json:"moment_id"`
	Path     string `json:"path,omitempty"`
	SRT      string `json:"srt,omitempty"`     // the .srt beside the clip, when trady wrote it
	Sidecar  string `json:"sidecar,omitempty"` // the .json beside the clip, when trady wrote it
	Status   string `json:"status"`            // pending|rendered|failed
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

// Transcript is the timed text of a source, made locally by whisper.cpp or
// read from a subtitle file.
type Transcript struct {
	ID       string `json:"id"`
	SourceID string `json:"source_id"`
	Model    string `json:"model"` // whisper.cpp's model; "" for an imported transcript
	// Imported is the form of the subtitle file the transcript was read
	// from, srt or vtt; "" for one whisper.cpp made.
	Imported string `json:"imported,omitempty"`
	// Language is the code of the language of the speech: the one given
	// with --language, else the one whisper.cpp found. Empty when neither
	// is known, as in a transcript made before Trady kept it or one
	// imported without --language.
	Language  string    `json:"language,omitempty"`
	Segments  []Segment `json:"segments"`
	CreatedAt time.Time `json:"created_at"`
}

// Run is one long piece of work that a worker process does: making a
// transcript or cutting clips. Its ID is the run ID (package run).
type Run struct {
	ID       string            `json:"id"`
	Kind     string            `json:"kind"` // the command: "clip create" or "transcript create"
	SourceID string            `json:"source_id,omitempty"`
	Flags    map[string]string `json:"flags,omitempty"` // the command's flags, for the worker
	// Status is starting (recorded, the worker not yet up), queued (waiting
	// for another heavy run), running, then done, partial, failed or stopped.
	Status     string     `json:"status"`
	Message    string     `json:"message,omitempty"`
	PID        int        `json:"pid,omitempty"` // the worker's process ID, written by the worker
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	// StopAsked says --stop was given. It is written before the signal, so a
	// worker that sees its program end first knows why.
	StopAsked bool `json:"stop_asked,omitempty"`
	ExitCode  *int `json:"exit_code,omitempty"`
	// Result is the command's data when the run ended well; Error its error
	// envelope (code, message, hint) when it did not.
	Result json.RawMessage `json:"result,omitempty"`
	Error  json.RawMessage `json:"error,omitempty"`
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
	// scrypt runs here, before the lock, so the open under it is quick
	store.DeriveKey(ctx)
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

// getByID reads the record id of type typ; a record of another type is
// not found.
func getByID[T any](ctx context.Context, typ, id string, decode func([]byte) (T, error)) (T, error) {
	var zero T
	var found T
	err := withDB(ctx, false, func(db *sealdb.DB) error {
		return db.View(ctx, func(tx *sealdb.Tx) error {
			r, err := tx.Get(id)
			if err != nil {
				return err
			}
			if r.Deleted || r.Type != typ {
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
