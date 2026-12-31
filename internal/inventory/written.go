package inventory

import (
	"context"
	"encoding/json"
	"time"

	"github.com/sgnd/trady/internal/sealrow"
)

// TypeWritten is the type of a Written record.
const TypeWritten = "written"

// Written is a file an export command wrote for a source: where it is and
// what Trady wrote, so a later export replaces only a file that is still
// as Trady left it.
type Written struct {
	ID        string    `json:"id"`
	SourceID  string    `json:"source_id"`
	Path      string    `json:"path"`
	Size      int64     `json:"size"`
	SHA256    string    `json:"sha256"`
	WrittenAt time.Time `json:"written_at"`
}

// ListWritten are the records of every file an export wrote.
func ListWritten(ctx context.Context) ([]Written, error) {
	return listJSON(ctx, TypeWritten, func(b []byte) (Written, error) {
		var w Written
		return w, json.Unmarshal(b, &w)
	})
}

// WrittenAt is the record of the file Trady wrote at path, and whether
// there is one.
func WrittenAt(ctx context.Context, path string) (Written, bool, error) {
	all, err := ListWritten(ctx)
	if err != nil {
		return Written{}, false, err
	}
	for _, w := range all {
		if w.Path == path {
			return w, true, nil
		}
	}
	return Written{}, false, nil
}

// SaveWritten records a file Trady wrote, in place of an older record of
// the same path.
func SaveWritten(ctx context.Context, w Written) error {
	old, there, err := WrittenAt(ctx, w.Path)
	if err != nil {
		return err
	}
	if w.ID = old.ID; !there {
		if w.ID, err = sealrow.NewID(); err != nil {
			return err
		}
	}
	w.WrittenAt = time.Now().UTC()
	_, err = putJSON(ctx, TypeWritten, w.ID, w)
	return err
}
