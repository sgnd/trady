package inventory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/sgnd/trady/internal/run"
	"github.com/sgnd/trady/internal/sealdb"
	"github.com/sgnd/trady/internal/store"
)

// ErrUpgrade means a store written by an older trady could not be brought
// to this version. Nothing was changed: the upgrade is one write.
var ErrUpgrade = errors.New("store: upgrade failed")

// steps[v] brings a store of version v to version v+1.
var steps = map[int]func(*sealdb.Tx) error{1: version1To2, 2: version2To3}

// upgrade brings a store that an older trady wrote to store.Version, every
// step in one write: an upgrade that fails changes nothing. Before it the
// old file is copied beside the store (store.db.v<N>.bak), so nothing is
// lost. A newer store never gets here: store.Open refuses it.
func upgrade(ctx context.Context, db *sealdb.DB) error {
	var v string
	if err := db.View(ctx, func(tx *sealdb.Tx) error {
		v, _ = tx.Meta("version")
		return nil
	}); err != nil {
		return err
	}
	have, err := store.StoredVersion(map[string]string{"version": v})
	if err != nil || have >= store.Version {
		return err
	}
	if err := keepCopy(store.Path(store.DBFile), store.Path(store.DBFile+".v"+strconv.Itoa(have)+".bak")); err != nil {
		return fmt.Errorf("%w: could not keep a copy of the old store: %v", ErrUpgrade, err)
	}
	err = db.Update(ctx, func(tx *sealdb.Tx) error {
		for from := have; from < store.Version; from++ {
			if err := steps[from](tx); err != nil {
				return err
			}
		}
		return tx.SetMeta("version", strconv.Itoa(store.Version))
	})
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUpgrade, err)
	}
	return nil
}

// version1To2: version 1 kept moments, clips and jobs on a project, and
// each project on a source. Version 2 keeps them on the source and has no
// projects: a recording's moments are those of all its projects together.
// A moment or clip whose project or recording is gone is dropped; a job
// keeps no recording then. A record that already hangs on a recording is
// of version 2 or later: the store's version was changed, and nothing is
// dropped.
func version1To2(tx *sealdb.Tx) error {
	const typeProject = "project"
	projects, err := tx.List(typeProject)
	if err != nil {
		return err
	}
	sources, err := tx.List(TypeSource)
	if err != nil {
		return err
	}
	isSource := map[string]bool{}
	for _, r := range sources {
		isSource[r.ID] = true
	}
	sourceOf := map[string]string{} // only projects whose recording is still there
	for _, r := range projects {
		var p struct {
			SourceID string `json:"source_id"`
		}
		if err := json.Unmarshal(r.Data, &p); err != nil {
			return fmt.Errorf("project %s: %w", r.ID, err)
		}
		if isSource[p.SourceID] {
			sourceOf[r.ID] = p.SourceID
		}
	}
	const typeJob = "job"
	for _, typ := range []string{TypeMoment, TypeClip, typeJob} {
		rows, err := tx.List(typ)
		if err != nil {
			return err
		}
		for _, r := range rows {
			var rec map[string]json.RawMessage
			if err := json.Unmarshal(r.Data, &rec); err != nil {
				return fmt.Errorf("%s %s: %w", typ, r.ID, err)
			}
			if _, ok := rec["source_id"]; ok {
				return fmt.Errorf("%s %s hangs on a recording, which a version 1 store does not have: %w", typ, r.ID, sealdb.ErrTampered)
			}
			var pid string
			if raw, ok := rec["project_id"]; ok {
				if err := json.Unmarshal(raw, &pid); err != nil {
					return fmt.Errorf("%s %s: %w", typ, r.ID, err)
				}
				delete(rec, "project_id")
			}
			src, known := sourceOf[pid]
			switch {
			case known:
				b, _ := json.Marshal(src)
				rec["source_id"] = b
			case typ != typeJob: // a moment or clip of a project or recording that is gone
				if err := tx.Delete(r.ID); err != nil {
					return err
				}
				continue
			}
			b, err := json.Marshal(rec)
			if err != nil {
				return err
			}
			if _, err := tx.Put(typ, r.ID, b); err != nil {
				return err
			}
		}
	}
	for _, r := range projects {
		if err := tx.Delete(r.ID); err != nil {
			return err
		}
	}
	return nil
}

// version2To3: version 2 kept the clip runs as "job" rows; version 3 calls
// them runs, as the commands do, and gives each a run ID. The fields stay.
func version2To3(tx *sealdb.Tx) error {
	jobs, err := tx.List("job")
	if err != nil {
		return err
	}
	for _, r := range jobs {
		var rec map[string]json.RawMessage
		if err := json.Unmarshal(r.Data, &rec); err != nil {
			return fmt.Errorf("job %s: %w", r.ID, err)
		}
		id, err := run.NewID()
		if err != nil {
			return err
		}
		rec["id"], _ = json.Marshal(id)
		b, err := json.Marshal(rec)
		if err != nil {
			return err
		}
		if _, err := tx.Put(TypeRun, id, b); err != nil {
			return err
		}
		if err := tx.Delete(r.ID); err != nil {
			return err
		}
	}
	return nil
}

// keepCopy copies the file at from to a new file at to, or beside it under a
// name with the time when to is taken: an older copy is never written over.
// When to, or a copy beside it, already holds the same bytes, it writes
// nothing, so an upgrade that fails again and again keeps one copy.
func keepCopy(from, to string) error {
	b, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	dir, base := filepath.Split(to)
	entries, err := os.ReadDir(filepath.Clean(dir))
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.Name() != base && !strings.HasPrefix(e.Name(), base+".") {
			continue
		}
		if old, err := os.ReadFile(filepath.Join(dir, e.Name())); err == nil && bytes.Equal(old, b) {
			return nil
		}
	}
	stamp := to + "." + time.Now().UTC().Format("20060102T150405Z")
	for i := 0; i < 100; i++ {
		name := to
		switch {
		case i == 1:
			name = stamp
		case i > 1:
			name = stamp + "-" + strconv.Itoa(i)
		}
		err := writeNew(name, b)
		if !errors.Is(err, os.ErrExist) {
			return err
		}
	}
	return fmt.Errorf("%s and 99 names beside it are taken", to)
}

// writeNew writes b to a file at name that must not exist yet.
func writeNew(name string, b []byte) error {
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
