package store

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"testing"

	"github.com/sgnd/trady/internal/sealdb"
)

func TestPassphraseMode(t *testing.T) {
	t.Setenv("TRADY_HOME", t.TempDir())
	t.Setenv("TRADY_VAULT_PASS", "a-test-passphrase-long-enough")
	ctx := context.Background()
	db, _, err := Open(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	if m, err := KeyMode(ctx); err != nil || m != "passphrase" {
		t.Fatalf("key mode %q, %v", m, err)
	}
	// reopen with the same passphrase works
	db, _, err = Open(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	// without it the store is locked
	t.Setenv("TRADY_VAULT_PASS", "")
	if _, _, err := Open(ctx, false); !errors.Is(err, ErrLocked) {
		t.Fatalf("want ErrLocked, got %v", err)
	}
}

func TestShortPassphrase(t *testing.T) {
	t.Setenv("TRADY_HOME", t.TempDir())
	t.Setenv("TRADY_VAULT_PASS", "short")
	if _, _, err := Open(context.Background(), true); !errors.Is(err, ErrKey) {
		t.Fatalf("want ErrKey, got %v", err)
	}
}

func TestKeyfileMode(t *testing.T) {
	t.Setenv("TRADY_HOME", t.TempDir())
	t.Setenv("TRADY_VAULT_PASS", "")
	t.Setenv("TRADY_KEYCHAIN", "off")
	ctx := context.Background()
	db, _, err := Open(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	if m, _ := KeyMode(ctx); m != "keyfile" {
		t.Fatalf("key mode %q", m)
	}
	db, _, err = Open(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
}

func TestNoStore(t *testing.T) {
	t.Setenv("TRADY_HOME", t.TempDir())
	if _, _, err := Open(context.Background(), false); !errors.Is(err, ErrNoStore) {
		t.Fatalf("want ErrNoStore, got %v", err)
	}
	if _, err := KeyMode(context.Background()); !errors.Is(err, ErrNoStore) {
		t.Fatalf("KeyMode: want ErrNoStore, got %v", err)
	}
}

func TestUnknownKeyMode(t *testing.T) {
	if _, err := ResolveMaster(map[string]string{"key_mode": "weird"}); !errors.Is(err, ErrKey) {
		t.Fatalf("want ErrKey, got %v", err)
	}
}

// setStoredVersion rewrites the version in store.db as an older or newer
// trady would have left it; "" leaves the field out, as before versions.
func setStoredVersion(t *testing.T, v string) {
	t.Helper()
	path := Path(DBFile)
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var file map[string]any
	if err := json.Unmarshal(b, &file); err != nil {
		t.Fatal(err)
	}
	meta, _ := file["meta"].(map[string]any)
	if v == "" {
		delete(meta, "version")
	} else {
		meta["version"] = v
	}
	if b, err = json.Marshal(file); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func newKeyfileStore(t *testing.T) context.Context {
	t.Helper()
	t.Setenv("TRADY_HOME", t.TempDir())
	t.Setenv("TRADY_VAULT_PASS", "")
	t.Setenv("TRADY_KEYCHAIN", "off")
	ctx := context.Background()
	db, _, err := Open(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	return ctx
}

func TestNewStoreRecordsItsVersion(t *testing.T) {
	ctx := newKeyfileStore(t)
	meta, err := sealdb.Peek(ctx, Path(DBFile))
	if err != nil {
		t.Fatal(err)
	}
	if meta["version"] != strconv.Itoa(Version) {
		t.Fatalf("version in a new store %q, want %d", meta["version"], Version)
	}
	if v, err := StoredVersion(meta); err != nil || v != Version {
		t.Fatalf("StoredVersion = %d, %v; want %d", v, err, Version)
	}
}

// A store written before trady kept a version is version 1, and opens.
func TestStoreWithoutVersionIsVersion1(t *testing.T) {
	ctx := newKeyfileStore(t)
	setStoredVersion(t, "")
	db, _, err := Open(ctx, false)
	if err != nil {
		t.Fatalf("a store without a version does not open: %v", err)
	}
	db.Close()
	meta, err := sealdb.Peek(ctx, Path(DBFile))
	if err != nil {
		t.Fatal(err)
	}
	if v, err := StoredVersion(meta); err != nil || v != 1 {
		t.Fatalf("StoredVersion = %d, %v; want 1", v, err)
	}
}

// A store from a newer trady is refused before its key is looked for, and
// the file is left as it was.
func TestNewerStoreIsRefused(t *testing.T) {
	ctx := newKeyfileStore(t)
	setStoredVersion(t, strconv.Itoa(Version+1))
	before, err := os.ReadFile(Path(DBFile))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(Path(KeyFile)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Open(ctx, false); !errors.Is(err, ErrNewerStore) {
		t.Fatalf("want ErrNewerStore, got %v", err)
	}
	if after, _ := os.ReadFile(Path(DBFile)); string(after) != string(before) {
		t.Error("opening a newer store changed the file")
	}
}

func TestStoredVersionRefusesNonsense(t *testing.T) {
	for _, v := range []string{"0", "-1", "two", "1.5"} {
		if _, err := StoredVersion(map[string]string{"version": v}); err == nil {
			t.Errorf("version %q: want an error", v)
		}
	}
}
