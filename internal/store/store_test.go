package store

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/crypto/scrypt"

	"github.com/sgnd/trady/internal/sealdb"
	"github.com/sgnd/trady/internal/sealrow"
	"github.com/sgnd/trady/internal/store/storetest"
)

// generated is a passphrase as `openssl rand -hex 32` writes it.
const generated = "4f1c9a0e7b2d58c3a6e09f1b7d4c2a8e5b0f3d6c9a1e4b7d0c3f6a9e2b5d8c1f"

func TestPassphraseMode(t *testing.T) {
	t.Setenv("TRADY_HOME", t.TempDir())
	t.Setenv("TRADY_VAULT_PASS", generated)
	ctx := context.Background()
	db, _, err := Open(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	if m, err := KeyMode(ctx); err != nil || m != "passphrase" {
		t.Fatalf("key mode %q, %v", m, err)
	}
	meta, err := sealdb.Peek(ctx, Path(DBFile))
	if err != nil {
		t.Fatal(err)
	}
	if meta["scrypt_n"] != "131072" {
		t.Errorf("scrypt_n of a new store %q, want 131072 (2^17)", meta["scrypt_n"])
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

// A new store takes a passphrase only in a generator's form: 256 bits as
// 64 hex, 43 base64url (no padding) or 52 base32 characters.
func TestGeneratedForm(t *testing.T) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	good := map[string]string{
		"hex":               generated,
		"hex upper":         strings.ToUpper(generated),
		"hex of random":     hex.EncodeToString(b),
		"base64url":         base64.RawURLEncoding.EncodeToString(b),
		"base32":            base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b),
		"base32 lower":      strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b)),
		"base64url literal": "T3E-q_9XyZ0aBcDeFgHiJkLmNoPqRsTuVwXyZ01234w",
		"base32 literal":    "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXPJBSQ",
	}
	for name, p := range good {
		if !GeneratedForm(p) {
			t.Errorf("%s %q: refused", name, p)
		}
	}
	bad := map[string]string{
		"empty":               "",
		"a phrase":            "a-test-passphrase-long-enough",
		"15 characters":       "fifteen-chars-x",
		"63 hex":              generated[:63],
		"65 hex":              generated + "a",
		"64 not hex":          strings.Repeat("g", 64),
		"base64 with padding": base64.URLEncoding.EncodeToString(b),
		"base64 std alphabet": "T3E+q/9XyZ0aBcDeFgHiJkLmNoPqRsTuVwXyZ012345",
		"base64url 42":        base64.RawURLEncoding.EncodeToString(b)[:42],
		"base64url high bits": "T3E-q_9XyZ0aBcDeFgHiJkLmNoPqRsTuVwXyZ012347",
		"base32 with padding": base32.StdEncoding.EncodeToString(b),
		"base32 51":           base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b)[:51],
		// the last character carries 4 bits past the 256: a generator writes them as 0
		"base32 trailing bits": "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXPJBSR",
		"hex with a space":     generated[:32] + " " + generated[33:],
		"hex with a line end":  generated + "\n",
	}
	for name, p := range bad {
		if GeneratedForm(p) {
			t.Errorf("%s %q: taken", name, p)
		}
	}
}

// A passphrase a person makes up is refused for a new store, with
// ErrPassphraseForm, before any file is written.
func TestNewStoreRefusesAMadeUpPassphrase(t *testing.T) {
	for _, p := range []string{"short", "a-test-passphrase-long-enough", generated[:63]} {
		t.Setenv("TRADY_HOME", t.TempDir())
		t.Setenv("TRADY_VAULT_PASS", p)
		if _, _, err := Open(context.Background(), true); !errors.Is(err, ErrPassphraseForm) {
			t.Fatalf("%q: want ErrPassphraseForm, got %v", p, err)
		}
		for _, name := range []string{DBFile, KeyFile} {
			if _, err := os.Stat(Path(name)); !os.IsNotExist(err) {
				t.Errorf("%q: %s was written: %v", p, name, err)
			}
		}
	}
}

// passphraseStore writes a store as an older trady made it from a
// passphrase it took then, with scrypt cost n.
func passphraseStore(t *testing.T, pass string, n int) {
	t.Helper()
	t.Setenv("TRADY_HOME", t.TempDir())
	if err := EnsureHome(); err != nil {
		t.Fatal(err)
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		t.Fatal(err)
	}
	master, err := scrypt.Key([]byte(pass), salt, n, 8, 1, keyLen)
	if err != nil {
		t.Fatal(err)
	}
	key, err := sealrow.NewKey(master)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	db, err := sealdb.Open(ctx, Path(DBFile), key)
	if err != nil {
		t.Fatal(err)
	}
	err = db.Update(ctx, func(tx *sealdb.Tx) error {
		for k, v := range map[string]string{"key_mode": "passphrase", "salt": hex.EncodeToString(salt), "scrypt_n": strconv.Itoa(n), "version": strconv.Itoa(Version)} {
			if err := tx.SetMeta(k, v); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// A store an older trady made with a passphrase a person chose still opens.
func TestOldMadeUpPassphraseStillOpens(t *testing.T) {
	passphraseStore(t, "a-test-passphrase-long-enough", 1<<10)
	t.Setenv("TRADY_VAULT_PASS", "a-test-passphrase-long-enough")
	db, mode, err := Open(context.Background(), false)
	if err != nil {
		t.Fatalf("an older passphrase store does not open: %v", err)
	}
	db.Close()
	if mode != "passphrase" {
		t.Errorf("key mode %q", mode)
	}
}

// The scrypt cost read from a store is a power of two of at most 2^20;
// anything else is a damaged store, refused before scrypt runs.
func TestScryptCostIsBounded(t *testing.T) {
	t.Setenv("TRADY_VAULT_PASS", generated)
	salt := strings.Repeat("ab", 16)
	for _, n := range []string{"1099511627776", "2097152", "3", "1000", "1", "0", "-1024", "x"} {
		_, err := ResolveMaster(map[string]string{"key_mode": "passphrase", "salt": salt, "scrypt_n": n})
		if !errors.Is(err, ErrKey) {
			t.Errorf("scrypt_n %s: want ErrKey, got %v", n, err)
		}
	}
	for _, n := range []string{"1024", "1048576"} {
		if _, err := ResolveMaster(map[string]string{"key_mode": "passphrase", "salt": salt, "scrypt_n": n}); err != nil {
			t.Errorf("scrypt_n %s: %v", n, err)
		}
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
	storetest.SetMeta(t, Path(DBFile), "version", v)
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
	master, err := os.ReadFile(Path(KeyFile))
	if err != nil {
		t.Fatal(err)
	}
	storetest.WriteFormat1(t, Path(DBFile), master[:keyLen], map[string]string{"key_mode": "keyfile"}, nil)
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

// Programs trady starts that are not trady get its environment without
// the passphrase, whatever the case of its name.
func TestChildEnvLeavesOutThePassphrase(t *testing.T) {
	t.Setenv("TRADY_VAULT_PASS", "pass-marker")
	t.Setenv("TRADY_TEST_KEEP", "kept")
	env := ChildEnv()
	if !slices.Contains(env, "TRADY_TEST_KEEP=kept") {
		t.Errorf("another variable was left out: %v", env)
	}
	for _, kv := range env {
		if strings.Contains(kv, "pass-marker") || strings.HasPrefix(strings.ToUpper(kv), "TRADY_VAULT_PASS=") {
			t.Errorf("the passphrase is in the environment: %q", kv)
		}
	}
	if os.Getenv("TRADY_VAULT_PASS") != "pass-marker" {
		t.Error("ChildEnv changed trady's own environment")
	}
}

// A new store is two writes: the key check, then the meta. When the folder
// cannot be synced (here: it cannot be read, so it cannot be opened to
// sync), both writes are in the file and count, so the store opens with its
// meta. Before, the first write's ErrNotSynced left a key check without meta.
func TestNewStoreWhoseFolderDoesNotSync(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows does not sync a folder; syncDir returns nil there")
	}
	if os.Geteuid() == 0 {
		t.Skip("root reads a folder without its read permission")
	}
	dir := t.TempDir()
	t.Setenv("TRADY_HOME", dir)
	t.Setenv("TRADY_VAULT_PASS", "")
	t.Setenv("TRADY_KEYCHAIN", "off")
	// write and search, no read: a rename works, opening the folder does not
	if err := os.Chmod(dir, 0o300); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o700) })
	ctx := context.Background()
	db, _, err := Open(ctx, true)
	if err != nil {
		t.Fatalf("a new store whose folder does not sync: %v", err)
	}
	db.Close()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	meta, err := sealdb.Peek(ctx, Path(DBFile))
	if err != nil {
		t.Fatal(err)
	}
	if meta["key_mode"] != "keyfile" || meta["version"] != strconv.Itoa(Version) {
		t.Fatalf("meta of the new store: %v", meta)
	}
	db, _, err = Open(ctx, false)
	if err != nil {
		t.Fatalf("the store opens again: %v", err)
	}
	db.Close()
}

// One process runs scrypt once for its passphrase store, not on every
// open: each open holds the store's lock, and an end-to-end run under
// heavy load once waited out that lock (STORE_BUSY, exit 8) behind
// another process that ran scrypt on each of its opens. Another
// passphrase is still derived, and does not open the store.
func TestPassphraseKeyIsDerivedOncePerProcess(t *testing.T) {
	t.Setenv("TRADY_HOME", t.TempDir())
	t.Setenv("TRADY_VAULT_PASS", generated)
	calls := 0
	old := deriveKey
	deriveKey = func(p, salt []byte, n, r, pp, l int) ([]byte, error) {
		calls++
		return old(p, salt, n, r, pp, l)
	}
	t.Cleanup(func() { deriveKey = old })
	ctx := context.Background()
	for i := range 3 {
		db, _, err := Open(ctx, i == 0)
		if err != nil {
			t.Fatal(err)
		}
		db.Close()
	}
	if calls != 1 {
		t.Errorf("scrypt ran %d times for three opens, want 1", calls)
	}
	t.Setenv("TRADY_VAULT_PASS", strings.Repeat("0", 64))
	if _, _, err := Open(ctx, false); !errors.Is(err, sealdb.ErrWrongKey) {
		t.Errorf("another passphrase: want ErrWrongKey, got %v", err)
	}
	if calls != 2 {
		t.Errorf("scrypt ran %d times, want 2 after another passphrase", calls)
	}
}

// DeriveKey runs scrypt before the lock is taken, and the Open after it
// runs none: the first open of a process no longer holds the store's
// lock while scrypt runs.
func TestDeriveKeyRunsScryptBeforeOpen(t *testing.T) {
	t.Setenv("TRADY_HOME", t.TempDir())
	t.Setenv("TRADY_VAULT_PASS", generated)
	ctx := context.Background()
	db, _, err := Open(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	derived.Lock()
	derived.key = nil // as in a new process
	derived.Unlock()
	calls := 0
	old := deriveKey
	deriveKey = func(p, salt []byte, n, r, pp, l int) ([]byte, error) {
		calls++
		return old(p, salt, n, r, pp, l)
	}
	t.Cleanup(func() { deriveKey = old })
	DeriveKey(ctx)
	if calls != 1 {
		t.Fatalf("DeriveKey ran scrypt %d times, want 1", calls)
	}
	db, _, err = Open(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	if calls != 1 {
		t.Errorf("Open after DeriveKey ran scrypt again (%d calls)", calls)
	}
}
