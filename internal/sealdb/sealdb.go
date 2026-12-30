// Package sealdb is trady's local store: one file of sealed rows
// (AES-256-GCM via sealrow). Pure Go: no cgo, no SQLite.
//
// Each row is sealed on its own. Since file format 2 the file also keeps
// an HMAC (mac) over its index: the format, the meta, and the ID, type,
// version, time, deleted flag and SHA-256 of every row, in order. So a
// changed meta field, a removed row, or an older copy of a row put back
// is refused with ErrTampered. An older copy of the whole file is not
// noticed: it is a store trady wrote.
//
// A store of format 1 (every trady before format 2) has no mac and only
// rows of row format 1. It opens as it is, and the first write turns it
// into format 2 with every row sealed again in row format 2, so a format 2
// store cannot be made to look like a format 1 one.
package sealdb

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/sgnd/trady/internal/sealrow"
)

// Format is the file format this trady writes; it reads format 1 too.
const Format = 2

var (
	ErrNewerFormat = errors.New("sealdb: store made by a newer Trady; update Trady")
	ErrNotFound    = errors.New("sealdb: record not found")
	ErrReadOnly    = errors.New("sealdb: change inside a read step")
	ErrTampered    = errors.New("sealdb: store was changed outside Trady")
	ErrWrongKey    = errors.New("sealdb: the key does not open this store")
	// ErrNotSynced: the change is in the store file and counts, but the
	// folder that holds it did not sync, so a power cut may still lose it.
	ErrNotSynced = errors.New("sealdb: the change is saved, but the store's folder did not sync")
)

const keycheckID, keycheckType = "keycheck", "keycheck"

type fileStore struct {
	Format  int               `json:"format"`
	Meta    map[string]string `json:"meta"`
	Records []diskRec         `json:"records"`
	MAC     string            `json:"mac,omitempty"` // hex; format 2 and later
}

type diskRec struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	Version uint64 `json:"version"`
	MTime   int64  `json:"mtime"`
	Deleted bool   `json:"deleted"`
	Data    []byte `json:"data"`
}

type DB struct {
	path string
	key  *sealrow.Key
	mu   sync.Mutex
	fs   *fileStore
}

func Open(ctx context.Context, path string, key *sealrow.Key) (*DB, error) {
	_ = ctx
	if key == nil {
		return nil, errors.New("sealdb: no key")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	d := &DB{path: path, key: key}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		d.fs = &fileStore{Format: Format, Meta: map[string]string{"format": strconv.Itoa(Format)}}
		// ErrNotSynced counts as written, as in Update: the file holds the
		// key check, and the next write syncs the folder again.
		if err := d.Update(ctx, func(tx *Tx) error {
			_, err := tx.Put(keycheckType, keycheckID, []byte("trady"))
			return err
		}); err != nil && !errors.Is(err, ErrNotSynced) {
			return nil, err
		}
		_ = os.Chmod(path, 0o600)
		return d, nil
	}
	if err != nil {
		return nil, err
	}
	var fs fileStore
	if err := json.Unmarshal(b, &fs); err != nil {
		return nil, fmt.Errorf("sealdb: corrupt store: %w", err)
	}
	if fs.Format > Format {
		return nil, ErrNewerFormat
	}
	if fs.Format < 1 {
		return nil, fmt.Errorf("sealdb: corrupt store: format %d", fs.Format)
	}
	if fs.Meta == nil {
		fs.Meta = map[string]string{}
	}
	d.fs = &fs
	err = d.View(ctx, func(tx *Tx) error {
		_, err := tx.Get(keycheckID)
		switch {
		case errors.Is(err, sealrow.ErrOpen):
			return ErrWrongKey
		case errors.Is(err, ErrNotFound):
			return fmt.Errorf("the keycheck record is gone: %w", ErrTampered)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	if err := d.check(); err != nil {
		return nil, err
	}
	_ = os.Chmod(path, 0o600)
	return d, nil
}

// check refuses a store that trady did not write as it is: a format 2
// store whose mac does not match its index, or a format 1 store with a row
// that is not row format 1.
func (d *DB) check() error {
	if d.fs.Format == 1 {
		for _, r := range d.fs.Records {
			if sealrow.RowFormat(r.Data) != 1 {
				return fmt.Errorf("record %s is newer than its format 1 store: %w", r.ID, ErrTampered)
			}
		}
		return nil
	}
	got, err := hex.DecodeString(d.fs.MAC)
	if err != nil || !hmac.Equal(got, d.key.Sum(index(d.fs))) {
		return fmt.Errorf("its index does not match: %w", ErrTampered)
	}
	return nil
}

// index is the bytes the mac covers: the format, the meta in key order,
// and each record's ID, type, version, time, deleted flag and the SHA-256
// of its sealed data, in file order. Every string has its length before it.
func index(fs *fileStore) []byte {
	b := []byte("trady store index\x00")
	str := func(s string) {
		b = binary.BigEndian.AppendUint64(b, uint64(len(s)))
		b = append(b, s...)
	}
	b = binary.BigEndian.AppendUint64(b, uint64(fs.Format))
	keys := make([]string, 0, len(fs.Meta))
	for k := range fs.Meta {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	b = binary.BigEndian.AppendUint64(b, uint64(len(keys)))
	for _, k := range keys {
		str(k)
		str(fs.Meta[k])
	}
	b = binary.BigEndian.AppendUint64(b, uint64(len(fs.Records)))
	for _, r := range fs.Records {
		str(r.ID)
		str(r.Type)
		b = binary.BigEndian.AppendUint64(b, r.Version)
		b = binary.BigEndian.AppendUint64(b, uint64(r.MTime))
		if r.Deleted {
			b = append(b, 1)
		} else {
			b = append(b, 0)
		}
		sum := sha256.Sum256(r.Data)
		b = append(b, sum[:]...)
	}
	return b
}

func (d *DB) Close() error { return nil }

func Peek(ctx context.Context, path string) (map[string]string, error) {
	_ = ctx
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var fs fileStore
	if err := json.Unmarshal(b, &fs); err != nil {
		return nil, err
	}
	if fs.Meta == nil {
		fs.Meta = map[string]string{}
	}
	out := map[string]string{}
	for k, v := range fs.Meta {
		out[k] = v
	}
	out["format"] = fmt.Sprintf("%d", fs.Format)
	return out, nil
}

func (d *DB) View(ctx context.Context, fn func(*Tx) error) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	return fn(&Tx{ctx: ctx, db: d, write: false})
}

func (d *DB) Update(ctx context.Context, fn func(*Tx) error) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	snap := cloneStore(d.fs)
	tx := &Tx{ctx: ctx, db: d, write: true}
	if err := fn(tx); err != nil {
		d.fs = snap
		return err
	}
	next, err := d.persist()
	if next == nil {
		d.fs = snap
		return err
	}
	// the file holds the change: it counts, also with ErrNotSynced
	d.fs = next
	return err
}

func cloneStore(fs *fileStore) *fileStore {
	out := &fileStore{Format: fs.Format, Meta: map[string]string{}, Records: append([]diskRec{}, fs.Records...), MAC: fs.MAC}
	for k, v := range fs.Meta {
		out.Meta[k] = v
	}
	return out
}

// persist writes the store as format Format: a row of an older row format
// is sealed again, unchanged, and the mac covers the new index. It returns
// what it wrote once the file holds it, with ErrNotSynced when only the
// folder sync failed, and nil when the file was not written.
func (d *DB) persist() (*fileStore, error) {
	next := cloneStore(d.fs)
	for i, r := range next.Records {
		if sealrow.RowFormat(r.Data) == sealrow.Format {
			continue
		}
		row := sealrow.Row{ID: r.ID, Type: r.Type, Version: r.Version}
		plain, err := d.key.Open(row, r.Data)
		if err != nil {
			return nil, fmt.Errorf("record %s: %w", r.ID, ErrTampered)
		}
		if next.Records[i].Data, err = d.key.Seal(row, plain); err != nil {
			return nil, err
		}
	}
	next.Format = Format
	if _, ok := next.Meta["format"]; ok {
		next.Meta["format"] = strconv.Itoa(Format)
	}
	next.MAC = hex.EncodeToString(d.key.Sum(index(next)))
	b, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := writeSynced(d.path, b); err != nil {
		if errors.Is(err, ErrNotSynced) {
			return next, err
		}
		return nil, err
	}
	return next, nil
}

// writeSynced puts b at path through path.tmp: the data reaches the disk
// before the rename, and the rename before writeSynced returns, so a power
// cut leaves the old file or the new one, never an empty one. Once the
// rename is done, a failed folder sync is ErrNotSynced: path holds b.
func writeSynced(path string, b []byte) error {
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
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
	if err := f.Close(); err != nil {
		return err
	}
	if err := replace(tmp, path); err != nil {
		return err
	}
	if err := syncDir(filepath.Dir(path)); err != nil {
		return fmt.Errorf("%w: %v", ErrNotSynced, err)
	}
	return nil
}

// renameTries is how often replace tries: about 2 seconds, well inside the
// time another process waits for the store's lock.
const renameTries = 100

// replace renames tmp over path. Windows refuses that while any program has
// path open: a virus scanner, or a trady that reads the store's meta before
// it takes the lock (store.DeriveKey). Such a reader is gone in a moment,
// so replace tries again; any other failure ends it at once.
func replace(tmp, path string) error {
	for try := 1; ; try++ {
		err := rename(tmp, path)
		if err == nil || !inUse(err) || try == renameTries {
			return err
		}
		renamePause()
	}
}

// rename and renamePause are what replace works with. A test replaces them.
var (
	rename      = os.Rename
	renamePause = func() { time.Sleep(20 * time.Millisecond) }
)

// syncDir makes a rename in dir reach the disk. Windows has no handle of a
// folder to sync, and keeps the rename by itself. A test replaces it.
var syncDir = func(dir string) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	f, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}

type Record struct {
	ID      string
	Type    string
	Version uint64
	MTime   time.Time
	Deleted bool
	Data    []byte
}

type Tx struct {
	ctx   context.Context
	db    *DB
	write bool
}

const headLen = 9

func head(del bool, mtime int64, data []byte) []byte {
	b := make([]byte, headLen, headLen+len(data))
	if del {
		b[0] = 1
	}
	binary.BigEndian.PutUint64(b[1:], uint64(mtime))
	return append(b, data...)
}

func (t *Tx) open(r diskRec) (Record, error) {
	plain, err := t.db.key.Open(sealrow.Row{ID: r.ID, Type: r.Type, Version: r.Version}, r.Data)
	if err != nil {
		return Record{}, fmt.Errorf("record %s: %w", r.ID, err)
	}
	if len(plain) < headLen || (plain[0] != 0) != r.Deleted || int64(binary.BigEndian.Uint64(plain[1:])) != r.MTime {
		return Record{}, fmt.Errorf("record %s: %w", r.ID, ErrTampered)
	}
	return Record{ID: r.ID, Type: r.Type, Version: r.Version, MTime: time.Unix(0, r.MTime), Deleted: r.Deleted, Data: plain[headLen:]}, nil
}

func (t *Tx) Get(id string) (Record, error) {
	for _, r := range t.db.fs.Records {
		if r.ID == id {
			return t.open(r)
		}
	}
	return Record{}, ErrNotFound
}

func (t *Tx) List(typ string) ([]Record, error) {
	var out []Record
	for _, r := range t.db.fs.Records {
		if r.Type != typ || r.Deleted {
			continue
		}
		rec, err := t.open(r)
		if err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].MTime.Equal(out[j].MTime) {
			return out[i].ID < out[j].ID
		}
		return out[i].MTime.Before(out[j].MTime)
	})
	return out, nil
}

func (t *Tx) Put(typ, id string, data []byte) (Record, error) {
	if !t.write {
		return Record{}, ErrReadOnly
	}
	var ver uint64
	idx := -1
	for i, r := range t.db.fs.Records {
		if r.ID == id && id != "" {
			if r.Type != typ {
				return Record{}, fmt.Errorf("sealdb: record %s is a %s, not a %s", id, r.Type, typ)
			}
			ver = r.Version
			idx = i
			break
		}
	}
	if id == "" {
		var err error
		id, err = sealrow.NewID()
		if err != nil {
			return Record{}, err
		}
	}
	now := time.Now().UnixNano()
	sealed, err := t.db.key.Seal(sealrow.Row{ID: id, Type: typ, Version: ver + 1}, head(false, now, data))
	if err != nil {
		return Record{}, err
	}
	rec := diskRec{ID: id, Type: typ, Version: ver + 1, MTime: now, Deleted: false, Data: sealed}
	if idx >= 0 {
		t.db.fs.Records[idx] = rec
	} else {
		t.db.fs.Records = append(t.db.fs.Records, rec)
	}
	return Record{ID: id, Type: typ, Version: ver + 1, MTime: time.Unix(0, now), Data: data}, nil
}

func (t *Tx) Delete(id string) error {
	if !t.write {
		return ErrReadOnly
	}
	for i, r := range t.db.fs.Records {
		if r.ID != id {
			continue
		}
		now := time.Now().UnixNano()
		sealed, err := t.db.key.Seal(sealrow.Row{ID: id, Type: r.Type, Version: r.Version + 1}, head(true, now, nil))
		if err != nil {
			return err
		}
		t.db.fs.Records[i] = diskRec{ID: id, Type: r.Type, Version: r.Version + 1, MTime: now, Deleted: true, Data: sealed}
		return nil
	}
	return ErrNotFound
}

func (t *Tx) Meta(k string) (string, error) {
	return t.db.fs.Meta[k], nil
}

func (t *Tx) SetMeta(k, v string) error {
	if !t.write {
		return ErrReadOnly
	}
	if k == "format" {
		return errors.New("sealdb: the format is set by the store itself")
	}
	t.db.fs.Meta[k] = v
	return nil
}
