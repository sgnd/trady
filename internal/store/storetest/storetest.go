// Package storetest holds helpers for tests that need a store.db as an
// older or newer trady would have left it, or as a change outside trady
// would leave it.
package storetest

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"os"
	"testing"
	"time"
)

// SetMeta rewrites one meta field of the store file at path; an empty
// value leaves the field out. Only the meta is decoded: the records keep
// their bytes, because a record time is sealed into the record and a time
// rounded through float64 reads as a store changed outside trady.
func SetMeta(t testing.TB, path, key, value string) {
	t.Helper()
	Edit(t, path, func(file map[string]json.RawMessage) {
		var meta map[string]string
		if err := json.Unmarshal(file["meta"], &meta); err != nil {
			t.Fatal(err)
		}
		if meta == nil {
			meta = map[string]string{}
		}
		if value == "" {
			delete(meta, key)
		} else {
			meta[key] = value
		}
		b, err := json.Marshal(meta)
		if err != nil {
			t.Fatal(err)
		}
		file["meta"] = b
	})
}

// Edit decodes the top level of the store file at path, lets change edit
// it, and writes it back. Each field keeps its bytes unless change sets it.
func Edit(t testing.TB, path string, change func(file map[string]json.RawMessage)) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var file map[string]json.RawMessage
	if err := json.Unmarshal(b, &file); err != nil {
		t.Fatal(err)
	}
	change(file)
	if b, err = json.Marshal(file); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// Row is one record of a store written by WriteFormat1.
type Row struct {
	Type, ID string
	Data     []byte
}

// WriteFormat1 writes a store file at path as every trady before file
// format 2 wrote it: the meta in plain JSON with nothing over it, and each
// row sealed in row format 1 with AES-256-GCM under a key that HKDF-SHA256
// makes from master. It writes the layout itself, apart from trady's code,
// so a test of an older store holds the bytes such a trady wrote.
func WriteFormat1(t testing.TB, path string, master []byte, meta map[string]string, rows []Row) {
	t.Helper()
	k, err := hkdf.Key(sha256.New, master, nil, "trady local store v1", 32)
	if err != nil {
		t.Fatal(err)
	}
	blk, err := aes.NewCipher(k)
	if err != nil {
		t.Fatal(err)
	}
	aead, err := cipher.NewGCM(blk)
	if err != nil {
		t.Fatal(err)
	}
	type rec struct {
		ID      string `json:"id"`
		Type    string `json:"type"`
		Version uint64 `json:"version"`
		MTime   int64  `json:"mtime"`
		Deleted bool   `json:"deleted"`
		Data    []byte `json:"data"`
	}
	var recs []rec
	now := time.Now().UnixNano()
	for i, r := range append([]Row{{Type: "keycheck", ID: "keycheck", Data: []byte("trady")}}, rows...) {
		mtime := now + int64(i)
		plain := binary.BigEndian.AppendUint64([]byte{0}, uint64(mtime))
		plain = append(plain, r.Data...)
		aad := []byte{1, 1}
		aad = binary.BigEndian.AppendUint64(aad, uint64(len(r.ID)))
		aad = append(aad, r.ID...)
		aad = binary.BigEndian.AppendUint64(aad, uint64(len(r.Type)))
		aad = append(aad, r.Type...)
		aad = binary.BigEndian.AppendUint64(aad, 1)
		sealed := make([]byte, 2+12)
		sealed[0], sealed[1] = 1, 1
		if _, err := rand.Read(sealed[2:]); err != nil {
			t.Fatal(err)
		}
		sealed = aead.Seal(sealed, sealed[2:], plain, aad)
		recs = append(recs, rec{ID: r.ID, Type: r.Type, Version: 1, MTime: mtime, Data: sealed})
	}
	m := map[string]string{"format": "1"}
	for k, v := range meta {
		m[k] = v
	}
	b, err := json.Marshal(struct {
		Format  int               `json:"format"`
		Meta    map[string]string `json:"meta"`
		Records []rec             `json:"records"`
	}{1, m, recs})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
}
