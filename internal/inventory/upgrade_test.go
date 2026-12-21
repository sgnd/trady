package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/sgnd/trady/internal/sealdb"
	"github.com/sgnd/trady/internal/store"
	"github.com/sgnd/trady/internal/store/storetest"
)

// v1Store writes a store as trady wrote it before store versions: moments,
// clips and jobs hang on a project, a project on a source, and the meta has
// no version. One moment's project is gone, and one project's source. It returns the source ID and the file's bytes.
func v1Store(t *testing.T) (context.Context, string, []byte) {
	t.Helper()
	ctx := setup(t)
	db, _, err := store.Open(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	put := func(tx *sealdb.Tx, typ, id string, v map[string]any) {
		b, _ := json.Marshal(v)
		if _, err := tx.Put(typ, id, b); err != nil {
			t.Fatal(err)
		}
	}
	err = db.Update(ctx, func(tx *sealdb.Tx) error {
		put(tx, "source", "src1", map[string]any{"id": "src1", "name": "ep1", "path": "/media/ep1.mp4", "duration_sec": 600})
		put(tx, "project", "prj1", map[string]any{"id": "prj1", "name": "ep1-cuts", "source_id": "src1", "status": "done"})
		put(tx, "moment", "m1", map[string]any{"id": "m1", "project_id": "prj1", "title": "scored", "start_sec": 10, "end_sec": 40})
		put(tx, "moment", "m2", map[string]any{"id": "m2", "project_id": "prj1", "title": "mine", "start_sec": 100, "end_sec": 130, "picked": true})
		put(tx, "moment", "m9", map[string]any{"id": "m9", "project_id": "gone", "title": "orphan"})
		// v0.0.1 removed a source and left its project
		put(tx, "project", "prj2", map[string]any{"id": "prj2", "name": "ep0-cuts", "source_id": "src0", "status": "done"})
		put(tx, "moment", "m3", map[string]any{"id": "m3", "project_id": "prj2", "title": "of a removed recording", "start_sec": 10, "end_sec": 40})
		put(tx, "clip", "c3", map[string]any{"id": "c3", "project_id": "prj2", "moment_id": "m3", "status": "rendered", "path": "/out/m3.mp4"})
		put(tx, "clip", "c1", map[string]any{"id": "c1", "project_id": "prj1", "moment_id": "m1", "status": "rendered", "path": "/out/m1.mp4"})
		put(tx, "job", "j1", map[string]any{"id": "j1", "kind": "project.run", "project_id": "prj1", "status": "done"})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	db.Close()

	path := store.Path(store.DBFile)
	storetest.SetMeta(t, path, "version", "")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return ctx, "src1", b
}

// A version 1 store is upgraded the first time trady opens it: moments,
// clips and jobs move from their project to its source, projects go, and
// the old file is kept beside the store.
func TestUpgradeFromVersion1(t *testing.T) {
	ctx, src, old := v1Store(t)

	ms, err := ListMoments(ctx, src)
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 2 || ms[0].Title != "scored" || ms[1].Title != "mine" || !ms[1].Picked {
		t.Fatalf("moments of the source after the upgrade: %+v", ms)
	}
	cs, _ := ListClips(ctx, src)
	if len(cs) != 1 || cs[0].MomentID != "m1" || cs[0].Path != "/out/m1.mp4" {
		t.Fatalf("clips of the source after the upgrade: %+v", cs)
	}
	rs, _ := ListRuns(ctx)
	if len(rs) != 1 || rs[0].SourceID != src || rs[0].Kind != "project.run" {
		t.Fatalf("runs after the upgrade: %+v", rs)
	}
	if all, _ := ListMoments(ctx, ""); len(all) != 2 {
		t.Errorf("a moment of a project or recording that no longer exists is left: %+v", all)
	}
	if all, _ := ListClips(ctx, ""); len(all) != 1 {
		t.Errorf("a clip of a recording that no longer exists is left: %+v", all)
	}

	db, _, err := store.Open(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	err = db.View(ctx, func(tx *sealdb.Tx) error {
		if ps, err := tx.List("project"); err != nil || len(ps) != 0 {
			t.Errorf("projects left: %d, %v", len(ps), err)
		}
		if v, _ := tx.Meta("version"); v != strconv.Itoa(store.Version) {
			t.Errorf("version after the upgrade %q, want %d", v, store.Version)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	kept, err := os.ReadFile(store.Path(store.DBFile + ".v1.bak"))
	if err != nil || string(kept) != string(old) {
		t.Fatalf("the version 1 file is not kept as it was: %v", err)
	}
	// Windows keeps no Unix mode bits: a file there reads as 0666
	if fi, err := os.Stat(store.Path(store.DBFile + ".v1.bak")); err != nil {
		t.Error(err)
	} else if runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Errorf("backup mode: %v, want 0600", fi.Mode().Perm())
	}

	// a second open finds this version and leaves everything alone
	if ms2, _ := ListMoments(ctx, src); len(ms2) != 2 {
		t.Errorf("second open: %d moments", len(ms2))
	}
}

// An upgrade never writes over a backup that is there already.
func TestUpgradeKeepsAnEarlierBackup(t *testing.T) {
	ctx, src, _ := v1Store(t)
	bak := store.Path(store.DBFile + ".v1.bak")
	if err := os.WriteFile(bak, []byte("an earlier copy"), 0o600); err != nil {
		t.Fatal(err)
	}
	if ms, err := ListMoments(ctx, src); err != nil || len(ms) != 2 {
		t.Fatalf("upgrade: %d moments, %v", len(ms), err)
	}
	if b, _ := os.ReadFile(bak); string(b) != "an earlier copy" {
		t.Error("the earlier backup was written over")
	}
	entries, _ := os.ReadDir(store.Path(""))
	n := 0
	for _, e := range entries {
		if len(e.Name()) > len(store.DBFile+".v1.bak") && e.Name()[:len(store.DBFile+".v1.bak")] == store.DBFile+".v1.bak" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("want one more backup beside the earlier one, found %d", n)
	}
}

// brokenV1Store writes a version 1 store whose upgrade fails: one moment
// is not JSON.
func brokenV1Store(t *testing.T) context.Context {
	t.Helper()
	ctx := setup(t)
	db, _, err := store.Open(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	err = db.Update(ctx, func(tx *sealdb.Tx) error {
		_, err := tx.Put("moment", "m1", []byte("not json"))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	storetest.SetMeta(t, store.Path(store.DBFile), "version", "")
	return ctx
}

// backups lists the copies of the version 1 store.
func backups(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(store.Path(""))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), store.DBFile+".v1.bak") {
			names = append(names, e.Name())
		}
	}
	return names
}

// An upgrade that keeps failing keeps one copy of the unchanged store, and
// each failure is the upgrade's own, not one of making the copy.
func TestFailingUpgradeKeepsOneCopy(t *testing.T) {
	ctx := brokenV1Store(t)
	for i := range 3 {
		_, err := ListMoments(ctx, "")
		if !errors.Is(err, ErrUpgrade) || strings.Contains(err.Error(), "copy") {
			t.Fatalf("open %d: %v; want the upgrade's own failure", i+1, err)
		}
	}
	if got := backups(t); len(got) != 1 || got[0] != store.DBFile+".v1.bak" {
		t.Errorf("copies after three failed upgrades: %v, want one", got)
	}
}

// With an earlier, different copy in the way, repeated failures in the
// same second add one copy beside it and never fail on its name.
func TestFailingUpgradeBesideAnEarlierCopy(t *testing.T) {
	ctx := brokenV1Store(t)
	if err := os.WriteFile(store.Path(store.DBFile+".v1.bak"), []byte("an earlier copy"), 0o600); err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		_, err := ListMoments(ctx, "")
		if !errors.Is(err, ErrUpgrade) || strings.Contains(err.Error(), "copy") {
			t.Fatalf("open %d: %v; want the upgrade's own failure", i+1, err)
		}
	}
	if got := backups(t); len(got) != 2 {
		t.Errorf("copies: %v, want the earlier one and one more", got)
	}
}

// v2Store writes a store as the trady of store version 2 left it: one
// recording with one finished clip job.
func v2Store(t *testing.T) (context.Context, []byte) {
	t.Helper()
	ctx := setup(t)
	db, _, err := store.Open(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	err = db.Update(ctx, func(tx *sealdb.Tx) error {
		for typ, v := range map[string]map[string]any{
			"source": {"id": "src1", "name": "ep1", "path": "/media/ep1.mp4"},
			"job": {"id": "j1", "kind": "clip create", "source_id": "src1", "status": "partial",
				"message": "2 of 3 clips rendered", "started_at": "2026-12-20T10:00:00Z", "finished_at": "2026-12-20T10:05:00Z"},
		} {
			b, _ := json.Marshal(v)
			if _, err := tx.Put(typ, v["id"].(string), b); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	path := store.Path(store.DBFile)
	storetest.SetMeta(t, path, "version", "2")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return ctx, b
}

// A version 2 store keeps its clip runs as "job" rows; version 3 calls
// them runs, as every command does, and gives each a run ID. Nothing of
// the old row is lost, and the old file is kept beside the store.
func TestUpgradeFromVersion2(t *testing.T) {
	ctx, old := v2Store(t)
	runs, err := ListRuns(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 1 {
		t.Fatalf("runs after the upgrade: %+v", runs)
	}
	r := runs[0]
	if len(r.ID) != 52 || r.Kind != "clip create" || r.SourceID != "src1" || r.Status != "partial" ||
		r.Message != "2 of 3 clips rendered" || r.FinishedAt == nil || r.StartedAt.Format(time.RFC3339) != "2026-12-20T10:00:00Z" {
		t.Fatalf("run after the upgrade: %+v", r)
	}
	db, _, err := store.Open(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	err = db.View(ctx, func(tx *sealdb.Tx) error {
		if js, err := tx.List("job"); err != nil || len(js) != 0 {
			t.Errorf("job rows left: %d, %v", len(js), err)
		}
		if v, _ := tx.Meta("version"); v != strconv.Itoa(store.Version) {
			t.Errorf("version after the upgrade %q, want %d", v, store.Version)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if kept, err := os.ReadFile(store.Path(store.DBFile + ".v2.bak")); err != nil || string(kept) != string(old) {
		t.Fatalf("the version 2 file is not kept as it was: %v", err)
	}
}
