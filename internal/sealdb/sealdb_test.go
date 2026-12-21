package sealdb

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/sgnd/trady/internal/sealrow"
	"github.com/sgnd/trady/internal/store/storetest"
)

func TestPutGetList(t *testing.T) {
	dir := t.TempDir()
	master := make([]byte, sealrow.MasterLen)
	for i := range master {
		master[i] = byte(i + 3)
	}
	key, err := sealrow.NewKey(master)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	db, err := Open(ctx, filepath.Join(dir, "store.db"), key)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	var id string
	err = db.Update(ctx, func(tx *Tx) error {
		r, err := tx.Put("source", "", []byte(`{"name":"a"}`))
		if err != nil {
			return err
		}
		id = r.ID
		return tx.SetMeta("key_mode", "keyfile")
	})
	if err != nil {
		t.Fatal(err)
	}
	err = db.View(ctx, func(tx *Tx) error {
		r, err := tx.Get(id)
		if err != nil {
			return err
		}
		if string(r.Data) != `{"name":"a"}` {
			t.Fatalf("data %s", r.Data)
		}
		list, err := tx.List("source")
		if err != nil {
			return err
		}
		if len(list) != 1 {
			t.Fatalf("list %d", len(list))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func testKey(t *testing.T) ([]byte, *sealrow.Key) {
	t.Helper()
	master := make([]byte, sealrow.MasterLen)
	for i := range master {
		master[i] = byte(i + 7)
	}
	key, err := sealrow.NewKey(master)
	if err != nil {
		t.Fatal(err)
	}
	return master, key
}

// newStore makes a store with meta version 3 and two sources, a and b,
// and returns its path, its key and the ID of a.
func newStore(t *testing.T) (string, *sealrow.Key, string) {
	t.Helper()
	_, key := testKey(t)
	path := filepath.Join(t.TempDir(), "store.db")
	ctx := context.Background()
	db, err := Open(ctx, path, key)
	if err != nil {
		t.Fatal(err)
	}
	var a string
	err = db.Update(ctx, func(tx *Tx) error {
		r, err := tx.Put("source", "", []byte(`{"name":"a"}`))
		if err != nil {
			return err
		}
		a = r.ID
		if _, err := tx.Put("source", "", []byte(`{"name":"b"}`)); err != nil {
			return err
		}
		return tx.SetMeta("version", "3")
	})
	if err != nil {
		t.Fatal(err)
	}
	return path, key, a
}

// records returns the records of the store file at path as raw JSON, each
// with its bytes.
func records(t *testing.T, path string) []json.RawMessage {
	t.Helper()
	var recs []json.RawMessage
	storetest.Edit(t, path, func(file map[string]json.RawMessage) {
		if err := json.Unmarshal(file["records"], &recs); err != nil {
			t.Fatal(err)
		}
	})
	return recs
}

func setRecords(t *testing.T, path string, recs []json.RawMessage) {
	t.Helper()
	storetest.Edit(t, path, func(file map[string]json.RawMessage) {
		b, err := json.Marshal(recs)
		if err != nil {
			t.Fatal(err)
		}
		file["records"] = b
	})
}

// A change to the store that trady did not make is refused with
// ErrTampered: a changed meta field, a removed record, an older copy of a
// record put back, a record marked deleted, or a store turned back into
// format 1.
func TestChangesOutsideTradyAreTampered(t *testing.T) {
	cases := map[string]func(t *testing.T, path string, key *sealrow.Key, a string){
		"version changed": func(t *testing.T, path string, _ *sealrow.Key, _ string) {
			storetest.SetMeta(t, path, "version", "1")
		},
		"version removed": func(t *testing.T, path string, _ *sealrow.Key, _ string) {
			storetest.SetMeta(t, path, "version", "")
		},
		"key mode changed": func(t *testing.T, path string, _ *sealrow.Key, _ string) {
			storetest.SetMeta(t, path, "key_mode", "keyfile")
		},
		"record removed": func(t *testing.T, path string, _ *sealrow.Key, _ string) {
			recs := records(t, path)
			setRecords(t, path, recs[:len(recs)-1])
		},
		"older record put back": func(t *testing.T, path string, key *sealrow.Key, a string) {
			old := records(t, path)
			ctx := context.Background()
			db, err := Open(ctx, path, key)
			if err != nil {
				t.Fatal(err)
			}
			if err := db.Update(ctx, func(tx *Tx) error { return tx.Delete(a) }); err != nil {
				t.Fatal(err)
			}
			now := records(t, path)
			put := false
			for i := range now {
				var r struct{ ID string }
				if err := json.Unmarshal(now[i], &r); err != nil {
					t.Fatal(err)
				}
				if r.ID == a {
					now[i], put = old[i], true
				}
			}
			if !put {
				t.Fatal("no record of a to put back")
			}
			setRecords(t, path, now)
		},
		"record marked deleted": func(t *testing.T, path string, _ *sealrow.Key, a string) {
			// a list skips a deleted record without opening it, so only the
			// mac sees this change
			recs := records(t, path)
			marked := false
			for i := range recs {
				var r map[string]json.RawMessage
				if err := json.Unmarshal(recs[i], &r); err != nil {
					t.Fatal(err)
				}
				if string(r["id"]) == `"`+a+`"` {
					r["deleted"] = json.RawMessage("true")
					b, err := json.Marshal(r)
					if err != nil {
						t.Fatal(err)
					}
					recs[i], marked = b, true
				}
			}
			if !marked {
				t.Fatal("no record of a to mark")
			}
			setRecords(t, path, recs)
		},
		"back to format 1": func(t *testing.T, path string, _ *sealrow.Key, _ string) {
			storetest.Edit(t, path, func(file map[string]json.RawMessage) {
				file["format"] = json.RawMessage("1")
				delete(file, "mac")
			})
			storetest.SetMeta(t, path, "format", "1")
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			path, key, a := newStore(t)
			change(t, path, key, a)
			before, _ := os.ReadFile(path)
			if _, err := Open(context.Background(), path, key); !errors.Is(err, ErrTampered) {
				t.Fatalf("want ErrTampered, got %v", err)
			}
			if after, _ := os.ReadFile(path); !bytes.Equal(before, after) {
				t.Error("opening a changed store wrote to it")
			}
		})
	}
	// the unchanged store opens: the check is not what fails
	path, key, _ := newStore(t)
	if _, err := Open(context.Background(), path, key); err != nil {
		t.Fatalf("an unchanged store: %v", err)
	}
}

// A store of file format 1, as every trady before format 2 wrote it, opens
// and reads, and is left as it is until trady writes to it. The first write
// turns it into format 2, with every record sealed again: it can then not
// be turned back into format 1 with a record left out.
func TestFormat1StoreOpensAndMovesOnWrite(t *testing.T) {
	master, key := testKey(t)
	path := filepath.Join(t.TempDir(), "store.db")
	storetest.WriteFormat1(t, path, master, map[string]string{"key_mode": "keyfile", "version": "3"},
		[]storetest.Row{{Type: "source", ID: "s1", Data: []byte(`{"name":"a"}`)}, {Type: "source", ID: "s2", Data: []byte(`{"name":"b"}`)}})
	before, _ := os.ReadFile(path)
	ctx := context.Background()
	db, err := Open(ctx, path, key)
	if err != nil {
		t.Fatalf("a format 1 store does not open: %v", err)
	}
	if after, _ := os.ReadFile(path); !bytes.Equal(before, after) {
		t.Fatal("opening a format 1 store wrote to it")
	}
	err = db.View(ctx, func(tx *Tx) error {
		list, err := tx.List("source")
		if err != nil || len(list) != 2 || string(list[0].Data) != `{"name":"a"}` {
			t.Fatalf("sources %+v, %v", list, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Update(ctx, func(tx *Tx) error { return tx.SetMeta("note", "x") }); err != nil {
		t.Fatal(err)
	}
	if meta, _ := Peek(ctx, path); meta["format"] != "2" {
		t.Fatalf("format after a write: %q", meta["format"])
	}
	db, err = Open(ctx, path, key)
	if err != nil {
		t.Fatalf("the store after the move: %v", err)
	}
	err = db.View(ctx, func(tx *Tx) error {
		if r, err := tx.Get("s2"); err != nil || string(r.Data) != `{"name":"b"}` {
			t.Fatalf("s2 after the move: %+v, %v", r, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// format 1 again, with s2 left out: its records are not format 1
	recs := records(t, path)
	setRecords(t, path, recs[:len(recs)-1])
	storetest.Edit(t, path, func(file map[string]json.RawMessage) {
		file["format"] = json.RawMessage("1")
		delete(file, "mac")
	})
	if _, err := Open(ctx, path, key); !errors.Is(err, ErrTampered) {
		t.Fatalf("a moved store turned back into format 1: want ErrTampered, got %v", err)
	}
}

// A format 1 store with a record that is not format 1 is refused: only a
// format 2 store holds those.
func TestFormat1StoreWithANewerRecordIsTampered(t *testing.T) {
	path, key, _ := newStore(t)
	master, _ := testKey(t)
	newer := records(t, path)
	storetest.WriteFormat1(t, path, master, map[string]string{"key_mode": "keyfile"}, nil)
	setRecords(t, path, append(records(t, path), newer[len(newer)-1]))
	if _, err := Open(context.Background(), path, key); !errors.Is(err, ErrTampered) {
		t.Fatalf("want ErrTampered, got %v", err)
	}
}

// A store whose keycheck record is gone is changed outside trady.
func TestMissingKeycheckIsTampered(t *testing.T) {
	path, key, _ := newStore(t)
	recs := records(t, path)
	setRecords(t, path, recs[1:])
	if _, err := Open(context.Background(), path, key); !errors.Is(err, ErrTampered) {
		t.Fatalf("want ErrTampered, got %v", err)
	}
}

// A format 1 store has no mac, so only the keycheck lookup sees that its
// keycheck record is gone.
func TestFormat1StoreWithoutKeycheckIsTampered(t *testing.T) {
	master, key := testKey(t)
	path := filepath.Join(t.TempDir(), "store.db")
	storetest.WriteFormat1(t, path, master, map[string]string{"key_mode": "keyfile"},
		[]storetest.Row{{Type: "source", ID: "s1", Data: []byte(`{"name":"a"}`)}})
	recs := records(t, path)
	setRecords(t, path, recs[1:]) // WriteFormat1 writes the keycheck first
	if _, err := Open(context.Background(), path, key); !errors.Is(err, ErrTampered) {
		t.Fatalf("want ErrTampered, got %v", err)
	}
}

// A write that fails leaves the store file as it was, and the change it
// carried is not seen by a later read.
func TestFailedWriteChangesNothing(t *testing.T) {
	path, key, a := newStore(t)
	ctx := context.Background()
	db, err := Open(ctx, path, key)
	if err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(path)
	if err := os.Mkdir(path+".tmp", 0o700); err != nil { // the write's temporary file cannot be made
		t.Fatal(err)
	}
	if err := db.Update(ctx, func(tx *Tx) error { return tx.Delete(a) }); err == nil {
		t.Fatal("the write did not fail")
	}
	if after, _ := os.ReadFile(path); !bytes.Equal(before, after) {
		t.Error("a failed write changed the file")
	}
	err = db.View(ctx, func(tx *Tx) error {
		r, err := tx.Get(a)
		if err != nil || r.Deleted {
			t.Errorf("after a failed delete: %+v, %v", r, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Once the store file holds a change, a failed sync of its folder does not
// undo it: Update reports ErrNotSynced, and later reads see the change, as
// the file on disk has it.
func TestFailedFolderSyncKeepsTheWrite(t *testing.T) {
	path, key, a := newStore(t)
	ctx := context.Background()
	db, err := Open(ctx, path, key)
	if err != nil {
		t.Fatal(err)
	}
	real := syncDir
	syncDir = func(string) error { return errors.New("no sync") }
	t.Cleanup(func() { syncDir = real })
	if err := db.Update(ctx, func(tx *Tx) error { return tx.Delete(a) }); !errors.Is(err, ErrNotSynced) {
		t.Fatalf("want ErrNotSynced, got %v", err)
	}
	syncDir = real
	err = db.View(ctx, func(tx *Tx) error {
		if r, err := tx.Get(a); err != nil || !r.Deleted {
			t.Errorf("in memory after the write: %+v, %v", r, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// the next write builds on the change, and the file opens with it
	if err := db.Update(ctx, func(tx *Tx) error { return tx.SetMeta("note", "x") }); err != nil {
		t.Fatal(err)
	}
	db, err = Open(ctx, path, key)
	if err != nil {
		t.Fatalf("the store after the write: %v", err)
	}
	err = db.View(ctx, func(tx *Tx) error {
		if r, err := tx.Get(a); err != nil || !r.Deleted {
			t.Errorf("on disk after the write: %+v, %v", r, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// The first write of a new store holds the key check. When only the folder
// sync of that write fails, Open returns the store, as Update keeps such a
// write, and the file opens again with its key check.
func TestFailedFolderSyncOnTheFirstWriteOpens(t *testing.T) {
	_, key := testKey(t)
	path := filepath.Join(t.TempDir(), "store.db")
	ctx := context.Background()
	real := syncDir
	syncDir = func(string) error { return errors.New("no sync") }
	t.Cleanup(func() { syncDir = real })
	db, err := Open(ctx, path, key)
	if err != nil {
		t.Fatalf("Open with a failed folder sync: %v", err)
	}
	syncDir = real
	if err := db.Update(ctx, func(tx *Tx) error { return tx.SetMeta("note", "x") }); err != nil {
		t.Fatal(err)
	}
	db, err = Open(ctx, path, key)
	if err != nil {
		t.Fatalf("the store after the first write: %v", err)
	}
	err = db.View(ctx, func(tx *Tx) error {
		if _, err := tx.Get(keycheckID); err != nil {
			t.Errorf("key check on disk: %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
