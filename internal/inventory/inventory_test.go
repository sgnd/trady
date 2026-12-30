package inventory

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/sgnd/trady/internal/lockfile"
	"github.com/sgnd/trady/internal/sealdb"
	"github.com/sgnd/trady/internal/store"
)

func setup(t *testing.T) context.Context {
	t.Helper()
	t.Setenv("TRADY_HOME", t.TempDir())
	t.Setenv("TRADY_VAULT_PASS", "")
	t.Setenv("TRADY_KEYCHAIN", "off")
	return context.Background()
}

func TestEmptyListsAreNotNil(t *testing.T) {
	ctx := setup(t)
	s, err := ListSources(ctx)
	if err != nil || s == nil {
		t.Fatalf("sources %v, %v", s, err)
	}
	m, err := ListMoments(ctx, "")
	if err != nil || m == nil {
		t.Fatalf("moments %v, %v", m, err)
	}
}

func TestSourceNames(t *testing.T) {
	ctx := setup(t)
	s, err := AddSource(ctx, "", "/media/ep1.mp4", Source{})
	if err != nil {
		t.Fatal(err)
	}
	if s.Name != "ep1" {
		t.Fatalf("default name %q", s.Name)
	}
	if _, err := AddSource(ctx, "ep1", "/other.mp4", Source{}); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate source: want ErrConflict, got %v", err)
	}
	if got, err := GetSource(ctx, s.ID); err != nil || got.Name != "ep1" {
		t.Fatalf("get by id: %+v, %v", got, err)
	}
	if _, err := GetSource(ctx, "nope"); !errors.Is(err, sealdb.ErrNotFound) {
		t.Fatalf("missing source: want ErrNotFound, got %v", err)
	}
}

// Removing a recording removes every record that hangs on it, and nothing
// of another recording. Files on disk are not trady's to remove.
func TestRemoveSourceRemovesItsRecords(t *testing.T) {
	ctx := setup(t)
	var ids []string
	for _, name := range []string{"keep", "gone"} {
		s, err := AddSource(ctx, name, "/"+name+".mp4", Source{})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, s.ID)
		m, err := AddMoment(ctx, Moment{SourceID: s.ID, StartSec: 0, EndSec: 10})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := AddClip(ctx, Clip{SourceID: s.ID, MomentID: m.ID}); err != nil {
			t.Fatal(err)
		}
		if err := AddRun(ctx, Run{ID: name + "-run", Kind: "clip create", SourceID: s.ID}); err != nil {
			t.Fatal(err)
		}
		if _, err := SaveTranscript(ctx, s.ID, "m", "", nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := RemoveSource(ctx, "gone"); err != nil {
		t.Fatal(err)
	}
	ms, _ := ListMoments(ctx, "")
	cs, _ := ListClips(ctx, "")
	rs, _ := ListRuns(ctx)
	if len(ms) != 1 || ms[0].SourceID != ids[0] || len(cs) != 1 || cs[0].SourceID != ids[0] || len(rs) != 1 || rs[0].SourceID != ids[0] {
		t.Fatalf("left moments %+v clips %+v runs %+v", ms, cs, rs)
	}
	if _, err := GetTranscript(ctx, ids[1]); !errors.Is(err, sealdb.ErrNotFound) {
		t.Errorf("the transcript of a removed recording is left: %v", err)
	}
	if _, err := GetTranscript(ctx, ids[0]); err != nil {
		t.Errorf("the other recording lost its transcript: %v", err)
	}
	if err := RemoveSource(ctx, "gone"); !errors.Is(err, sealdb.ErrNotFound) {
		t.Fatalf("second remove: want ErrNotFound, got %v", err)
	}
}

// A run record is added under the ID its caller made, changed in one step
// that reads and writes it under the store's lock, and removed.
func TestRuns(t *testing.T) {
	ctx := setup(t)
	if err := AddRun(ctx, Run{ID: "r1", Kind: "clip create", SourceID: "s1", Status: "starting"}); err != nil {
		t.Fatal(err)
	}
	if err := AddRun(ctx, Run{ID: "r1", Kind: "clip create"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("a second run with the same ID: %v, want ErrConflict", err)
	}
	r, err := UpdateRun(ctx, "r1", func(r *Run) error {
		r.Status = "done"
		return nil
	})
	if err != nil || r.Status != "done" || r.StartedAt.IsZero() {
		t.Fatalf("update: %+v, %v", r, err)
	}
	if _, err := UpdateRun(ctx, "r1", func(*Run) error { return errors.New("no") }); err == nil {
		t.Fatal("an update whose function fails: want its error")
	}
	got, err := GetRun(ctx, "r1")
	if err != nil || got.Status != "done" || got.SourceID != "s1" {
		t.Fatalf("get: %+v, %v", got, err)
	}
	if err := RemoveRun(ctx, "r1"); err != nil {
		t.Fatal(err)
	}
	if _, err := GetRun(ctx, "r1"); !errors.Is(err, sealdb.ErrNotFound) {
		t.Fatalf("get after remove: %v", err)
	}
	if _, err := UpdateRun(ctx, "r1", func(*Run) error { return nil }); !errors.Is(err, sealdb.ErrNotFound) {
		t.Fatalf("update after remove: %v", err)
	}
}

func TestTranscript(t *testing.T) {
	ctx := setup(t)
	s, err := AddSource(ctx, "src", "/a.mp4", Source{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := GetTranscript(ctx, s.ID); !errors.Is(err, sealdb.ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	first, err := SaveTranscript(ctx, s.ID, "m1", "", []Segment{{StartSec: 0, EndSec: 1, Text: "a"}})
	if err != nil {
		t.Fatal(err)
	}
	second, err := SaveTranscript(ctx, s.ID, "m2", "id", []Segment{{StartSec: 0, EndSec: 2, Text: "b"}})
	if err != nil {
		t.Fatal(err)
	}
	if first.ID != second.ID {
		t.Fatal("saving again should replace, not add")
	}
	got, err := GetTranscript(ctx, s.ID)
	if err != nil || got.Model != "m2" || got.Language != "id" || got.Segments[0].Text != "b" {
		t.Fatalf("got %+v, %v", got, err)
	}
	if err := RemoveTranscript(ctx, s.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := GetTranscript(ctx, s.ID); !errors.Is(err, sealdb.ErrNotFound) {
		t.Fatalf("transcript left after RemoveTranscript: %v", err)
	}
	if err := RemoveTranscript(ctx, s.ID); !errors.Is(err, sealdb.ErrNotFound) {
		t.Fatalf("second RemoveTranscript: want ErrNotFound, got %v", err)
	}
}

func TestPickedMomentsSurviveARun(t *testing.T) {
	ctx := setup(t)
	if _, err := AddMoment(ctx, Moment{SourceID: "s1", Title: "scored", StartSec: 0, EndSec: 20}); err != nil {
		t.Fatal(err)
	}
	if _, err := AddMoment(ctx, Moment{SourceID: "s1", Title: "mine", StartSec: 30, EndSec: 50, Picked: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := AddMoment(ctx, Moment{SourceID: "s2", Title: "other recording", Picked: true}); err != nil {
		t.Fatal(err)
	}

	if _, _, err := ReplaceScored(ctx, "s1", nil); err != nil {
		t.Fatal(err)
	}
	ms, _ := ListMoments(ctx, "s1")
	if len(ms) != 1 || ms[0].Title != "mine" {
		t.Fatalf("moments after ReplaceScored: %+v", ms)
	}
	if other, _ := ListMoments(ctx, "s2"); len(other) != 1 {
		t.Error("another recording's pick was touched")
	}

	if n, err := ClearPicks(ctx, "s1"); err != nil || n != 1 {
		t.Fatal(err)
	}
	if ms, _ := ListMoments(ctx, "s1"); len(ms) != 0 {
		t.Errorf("moments after ClearPicks: %+v", ms)
	}
	if other, _ := ListMoments(ctx, "s2"); len(other) != 1 {
		t.Error("ClearPicks touched another recording")
	}
}

// A new scoring keeps the ID of a scored moment whose window it makes
// again, so that moment's clip records (and the files they name) stay its
// own. A scored window that is not made again goes with its clip records;
// picks and their clips, and other recordings, are not touched.
func TestReplaceScoredKeepsTheIDsOfWindowsMadeAgain(t *testing.T) {
	ctx := setup(t)
	a, _ := AddMoment(ctx, Moment{SourceID: "s1", Title: "a", Score: 60, StartSec: 0, EndSec: 20})
	b, _ := AddMoment(ctx, Moment{SourceID: "s1", Title: "b", Score: 50, StartSec: 40, EndSec: 60})
	p, _ := AddMoment(ctx, Moment{SourceID: "s1", Title: "mine", StartSec: 30, EndSec: 35, Picked: true})
	o, _ := AddMoment(ctx, Moment{SourceID: "s2", Title: "other", StartSec: 0, EndSec: 20})
	for _, m := range []Moment{a, b, p, o} {
		if _, err := AddClip(ctx, Clip{SourceID: m.SourceID, MomentID: m.ID, Path: "/clips/" + m.Title + ".mp4", Status: "rendered"}); err != nil {
			t.Fatal(err)
		}
	}
	made := []Moment{
		{SourceID: "s1", Title: "a again", Score: 70, StartSec: 0.0004, EndSec: 20},
		{SourceID: "s1", Title: "c", Score: 40, StartSec: 70, EndSec: 90},
	}
	saved, dropped, err := ReplaceScored(ctx, "s1", made)
	if err != nil {
		t.Fatal(err)
	}
	if len(saved) != 2 || saved[0].ID != a.ID || saved[0].Title != "a again" || saved[0].Score != 70 ||
		saved[1].ID == "" || saved[1].ID == b.ID || saved[1].Title != "c" || dropped != 1 {
		t.Fatalf("saved %+v, %d clip records dropped", saved, dropped)
	}
	ids := map[string]string{}
	ms, _ := ListMoments(ctx, "s1")
	for _, m := range ms {
		ids[m.ID] = m.Title
	}
	if len(ids) != 3 || ids[a.ID] != "a again" || ids[p.ID] != "mine" || ids[saved[1].ID] != "c" {
		t.Errorf("moments of s1: %v", ids)
	}
	left := map[string]bool{}
	cs, _ := ListClips(ctx, "")
	for _, c := range cs {
		left[c.MomentID] = true
	}
	if len(cs) != 3 || !left[a.ID] || !left[p.ID] || !left[o.ID] || left[b.ID] {
		t.Errorf("clip records left: %+v", cs)
	}
	if other, _ := ListMoments(ctx, "s2"); len(other) != 1 || other[0].Title != "other" {
		t.Errorf("another recording was touched: %+v", other)
	}
}

// moment remove NAME ITEM takes out one moment and the clips cut from it.
func TestRemoveMoment(t *testing.T) {
	ctx := setup(t)
	a, _ := AddMoment(ctx, Moment{SourceID: "s1", Title: "a", StartSec: 0, EndSec: 20})
	b, _ := AddMoment(ctx, Moment{SourceID: "s1", Title: "b", StartSec: 30, EndSec: 50, Picked: true})
	if _, err := AddClip(ctx, Clip{SourceID: "s1", MomentID: a.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := AddClip(ctx, Clip{SourceID: "s1", MomentID: b.ID}); err != nil {
		t.Fatal(err)
	}
	if err := RemoveMoment(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	ms, _ := ListMoments(ctx, "s1")
	cs, _ := ListClips(ctx, "s1")
	if len(ms) != 1 || ms[0].ID != b.ID || len(cs) != 1 || cs[0].MomentID != b.ID {
		t.Fatalf("left moments %+v clips %+v", ms, cs)
	}
	if err := RemoveMoment(ctx, a.ID); !errors.Is(err, sealdb.ErrNotFound) {
		t.Fatalf("second remove: want ErrNotFound, got %v", err)
	}
}

// moment remove NAME --all takes out every moment and clip of one recording.
func TestClearOutput(t *testing.T) {
	ctx := setup(t)
	for _, src := range []string{"s1", "s2"} {
		m, _ := AddMoment(ctx, Moment{SourceID: src, StartSec: 0, EndSec: 20})
		if _, err := AddMoment(ctx, Moment{SourceID: src, StartSec: 30, EndSec: 50, Picked: true}); err != nil {
			t.Fatal(err)
		}
		if _, err := AddClip(ctx, Clip{SourceID: src, MomentID: m.ID}); err != nil {
			t.Fatal(err)
		}
	}
	n, err := ClearOutput(ctx, "s1")
	if err != nil || n != 2 {
		t.Fatalf("ClearOutput = %d, %v; want 2 moments", n, err)
	}
	if ms, _ := ListMoments(ctx, "s1"); len(ms) != 0 {
		t.Errorf("moments left: %+v", ms)
	}
	if cs, _ := ListClips(ctx, "s1"); len(cs) != 0 {
		t.Errorf("clips left: %+v", cs)
	}
	if ms, _ := ListMoments(ctx, "s2"); len(ms) != 2 {
		t.Errorf("another recording lost moments: %+v", ms)
	}
}

// One trady writes the store at a time: while another process holds the
// store's lock, a change waits, and gives up with store.ErrBusy when the
// wait ends. Without the lock two processes that write at once (a run's
// worker and a command) would lose one of the two changes.
func TestStoreLockStopsASecondWriter(t *testing.T) {
	ctx := setup(t)
	if _, err := ListSources(ctx); err != nil {
		t.Fatal(err)
	}
	if err := store.EnsureHome(); err != nil {
		t.Fatal(err)
	}
	unlock, ok, err := lockfile.TryLock(store.Path(store.LockFile))
	if err != nil || !ok {
		t.Fatalf("take the store lock: %v %v", ok, err)
	}
	old := lockWait
	lockWait = 100 * time.Millisecond
	t.Cleanup(func() { lockWait = old })
	if _, err := AddSource(ctx, "ep1", "/media/ep1.mp4", Source{}); !errors.Is(err, store.ErrBusy) {
		t.Fatalf("add while another process holds the store: %v, want store.ErrBusy", err)
	}
	unlock()
	if _, err := AddSource(ctx, "ep1", "/media/ep1.mp4", Source{}); err != nil {
		t.Fatalf("add after the lock was let go: %v", err)
	}
}
