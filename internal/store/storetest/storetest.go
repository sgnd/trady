// Package storetest holds helpers for tests that need a store.db as an
// older or newer trady would have left it.
package storetest

import (
	"encoding/json"
	"os"
	"testing"
)

// SetMeta rewrites one meta field of the store file at path; an empty
// value leaves the field out. Only the meta is decoded: the records keep
// their bytes, because a record time is sealed into the record and a time
// rounded through float64 reads as a store changed outside trady.
func SetMeta(t testing.TB, path, key, value string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var file map[string]json.RawMessage
	if err := json.Unmarshal(b, &file); err != nil {
		t.Fatal(err)
	}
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
	if file["meta"], err = json.Marshal(meta); err != nil {
		t.Fatal(err)
	}
	if b, err = json.Marshal(file); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
}
