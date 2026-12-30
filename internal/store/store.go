// Package store opens the sealed trady home under TRADY_HOME / ~/.trady.
package store

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/crypto/scrypt"

	"github.com/sgnd/trady/internal/home"
	"github.com/sgnd/trady/internal/sealdb"
	"github.com/sgnd/trady/internal/sealrow"
)

const (
	keyLen = 32
	// PassphraseN is the scrypt cost of a new passphrase store, and
	// maxPassphraseN the most trady takes from a store's meta: a larger
	// value would only make scrypt ask for more memory than a computer has.
	PassphraseN    = 1 << 17
	maxPassphraseN = 1 << 20
	DBFile         = "store.db"
	KeyFile        = "store.key"
	// LockFile is held while one trady process reads or writes store.db,
	// so a run's worker and a command never write it at once.
	LockFile = "store.lock"
)

// Version is the format of the records in store.db that this trady reads
// and writes. It is kept in the store's meta as "version"; a store without
// one was written before trady kept it, and is version 1. Version 2 keeps
// moments, clips and jobs on their source; version 3 calls the jobs runs
// (package inventory upgrades an older store when it opens it).
const Version = 3

var (
	ErrNoStore    = errors.New("store: no store yet")
	ErrNewerStore = errors.New("store: made by a newer Trady")
	ErrLocked     = errors.New("store: locked (set TRADY_VAULT_PASS or unlock the keychain)")
	ErrKey        = errors.New("store: key problem")
	ErrBusy       = errors.New("store: busy (another Trady process holds it)")
	// ErrPassphraseForm: a new store takes only a passphrase a generator
	// made, never one a person made up (GeneratedForm).
	// ErrKeyExists: the keychain holds a store key for this home but the
	// home has no store; a new store would make the stores that key opens
	// unreadable, so trady does not make one.
	ErrKeyExists      = errors.New("store: the macOS keychain holds a store key for this home, but the home has no store.db")
	ErrPassphraseForm = errors.New("store: TRADY_VAULT_PASS is not a 256-bit value as a generator writes it (64 hex, 43 base64url or 52 base32 characters)")
)

// GeneratedForm reports whether p is 256 random bits as a generator writes
// them: 64 hex characters, 43 base64url characters without padding, or 52
// base32 characters without padding. Hex and base32 may be in either case.
func GeneratedForm(p string) bool {
	switch len(p) {
	case 64:
		b, err := hex.DecodeString(p)
		return err == nil && len(b) == keyLen
	case 43:
		b, err := base64.RawURLEncoding.Strict().DecodeString(p)
		return err == nil && len(b) == keyLen
	case 52:
		enc := base32.StdEncoding.WithPadding(base32.NoPadding)
		up := strings.ToUpper(p)
		b, err := enc.DecodeString(up)
		return err == nil && len(b) == keyLen && enc.EncodeToString(b) == up
	}
	return false
}

// Path joins name under the home directory.
func Path(name string) string {
	d, err := home.Dir()
	if err != nil {
		return name
	}
	if name == "" {
		return d
	}
	return filepath.Join(d, name)
}

func EnsureHome() error {
	_, err := home.Ensure()
	return err
}

// Open opens store.db, creating it when create is true.
func Open(ctx context.Context, create bool) (*sealdb.DB, string, error) {
	if err := EnsureHome(); err != nil {
		return nil, "", err
	}
	path := Path(DBFile)
	meta, err := sealdb.Peek(ctx, path)
	if errors.Is(err, os.ErrNotExist) {
		if !create {
			return nil, "", ErrNoStore
		}
		master, newMeta, err := newMaster()
		if err != nil {
			return nil, "", err
		}
		newMeta["version"] = strconv.Itoa(Version)
		key, err := sealrow.NewKey(master)
		if err != nil {
			return nil, "", err
		}
		db, err := sealdb.Open(ctx, path, key)
		if err != nil {
			return nil, "", err
		}
		err = db.Update(ctx, func(tx *sealdb.Tx) error {
			for k, v := range newMeta {
				if err := tx.SetMeta(k, v); err != nil {
					return err
				}
			}
			return nil
		})
		// ErrNotSynced counts as written, as in Update: the file holds the
		// meta, and the next write syncs the folder again.
		if err != nil && !errors.Is(err, sealdb.ErrNotSynced) {
			db.Close()
			return nil, "", err
		}
		return db, newMeta["key_mode"], nil
	}
	if err != nil {
		return nil, "", err
	}
	if err := checkVersion(meta); err != nil {
		return nil, meta["key_mode"], err
	}
	master, err := ResolveMaster(meta)
	if err != nil {
		return nil, "", err
	}
	key, err := sealrow.NewKey(master)
	if err != nil {
		return nil, "", err
	}
	db, err := sealdb.Open(ctx, path, key)
	if err != nil {
		return nil, meta["key_mode"], err
	}
	return db, meta["key_mode"], nil
}

// StoredVersion is the version a store's meta says it has.
func StoredVersion(meta map[string]string) (int, error) {
	v, ok := meta["version"]
	if !ok || v == "" {
		return 1, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 {
		return 0, fmt.Errorf("store: version %q is not a version Trady wrote", v)
	}
	return n, nil
}

// checkVersion refuses a store that a newer trady wrote, so this one never
// reads or rewrites records it does not know.
func checkVersion(meta map[string]string) error {
	v, err := StoredVersion(meta)
	if err != nil {
		return err
	}
	if v > Version {
		return fmt.Errorf("%w: its version is %d, this Trady knows %d", ErrNewerStore, v, Version)
	}
	return nil
}

// ResolveMaster returns the 32-byte store master from meta + env/keychain/keyfile.
func ResolveMaster(meta map[string]string) ([]byte, error) {
	return loadMaster(meta)
}

func KeyMode(ctx context.Context) (string, error) {
	path := Path(DBFile)
	meta, err := sealdb.Peek(ctx, path)
	if errors.Is(err, os.ErrNotExist) {
		return "", ErrNoStore
	}
	if err != nil {
		return "", err
	}
	return meta["key_mode"], nil
}

func loadMaster(meta map[string]string) ([]byte, error) {
	switch meta["key_mode"] {
	case "passphrase":
		p := os.Getenv("TRADY_VAULT_PASS")
		if p == "" {
			return nil, ErrLocked
		}
		salt, err := hex.DecodeString(meta["salt"])
		n, nerr := strconv.Atoi(meta["scrypt_n"])
		// scrypt takes a power of two above 1; more than maxPassphraseN is
		// no store trady wrote
		if err != nil || len(salt) < 16 || nerr != nil || n < 2 || n > maxPassphraseN || n&(n-1) != 0 {
			return nil, fmt.Errorf("%w: passphrase settings damaged", ErrKey)
		}
		return passphraseKey(p, salt, n)
	case "keychain":
		k, err := keychainGet()
		if err != nil {
			return nil, err
		}
		if len(k) < keyLen {
			return nil, fmt.Errorf("%w: keychain item too short", ErrKey)
		}
		return k[:keyLen], nil
	case "keyfile":
		b, err := os.ReadFile(Path(KeyFile))
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("%w: %s missing", ErrKey, Path(KeyFile))
		}
		if err != nil {
			return nil, err
		}
		if len(b) < keyLen {
			return nil, fmt.Errorf("%w: %s too short", ErrKey, Path(KeyFile))
		}
		return b[:keyLen], nil
	default:
		return nil, fmt.Errorf("%w: unknown key_mode %q", ErrKey, meta["key_mode"])
	}
}

// deriveKey is scrypt.Key; a test counts its calls.
var deriveKey = scrypt.Key

// derived is the last key passphraseKey made, with what it was made from.
var derived struct {
	sync.Mutex
	pass []byte
	salt []byte
	n    int
	key  []byte
}

// passphraseKey is the scrypt key of passphrase p with salt and cost n.
// A process derives it once and keeps it: every open of the store holds
// the store's lock, and scrypt at 2^17 under heavy load took long enough
// there that another process waited out lockWait (STORE_BUSY).
func passphraseKey(p string, salt []byte, n int) ([]byte, error) {
	derived.Lock()
	defer derived.Unlock()
	if derived.key != nil && derived.n == n && slices.Equal(derived.salt, salt) &&
		subtle.ConstantTimeCompare(derived.pass, []byte(p)) == 1 {
		return slices.Clone(derived.key), nil
	}
	k, err := deriveKey([]byte(p), salt, n, 8, 1, keyLen)
	if err != nil {
		return nil, err
	}
	derived.pass, derived.salt, derived.n, derived.key = []byte(p), slices.Clone(salt), n, slices.Clone(k)
	return k, nil
}

// DeriveKey derives the key of a passphrase store and keeps it, so that
// the Open after it, under the store's lock, does not run scrypt. It
// reads the store's meta without the lock and reports nothing: a store
// that is missing, being written or damaged is Open's to report. A new
// store gets a new salt, so its first open still derives under the lock.
func DeriveKey(ctx context.Context) {
	meta, err := sealdb.Peek(ctx, Path(DBFile))
	if err != nil || meta["key_mode"] != "passphrase" {
		return
	}
	_, _ = loadMaster(meta)
}

func newMaster() ([]byte, map[string]string, error) {
	if p := os.Getenv("TRADY_VAULT_PASS"); p != "" {
		if !GeneratedForm(p) {
			return nil, nil, ErrPassphraseForm
		}
		salt := make([]byte, 16)
		if _, err := rand.Read(salt); err != nil {
			return nil, nil, err
		}
		k, err := passphraseKey(p, salt, PassphraseN)
		if err != nil {
			return nil, nil, err
		}
		return k, map[string]string{
			"key_mode": "passphrase",
			"salt":     hex.EncodeToString(salt),
			"scrypt_n": strconv.Itoa(PassphraseN),
		}, nil
	}
	if os.Getenv("TRADY_KEYCHAIN") != "off" {
		k, ok, err := keychainNewKey()
		if err != nil {
			return nil, nil, err
		}
		if ok && len(k) >= keyLen {
			return k[:keyLen], map[string]string{"key_mode": "keychain"}, nil
		}
	}
	k, err := writeKeyFile(Path(KeyFile))
	if err != nil {
		return nil, nil, err
	}
	return k, map[string]string{"key_mode": "keyfile"}, nil
}

func writeKeyFile(kp string) ([]byte, error) {
	key := make([]byte, keyLen)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(kp), ".tmp-key-*")
	if err != nil {
		return nil, err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(key); err != nil {
		tmp.Close()
		return nil, err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return nil, err
	}
	if err := tmp.Close(); err != nil {
		return nil, err
	}
	if err := os.Link(tmpName, kp); err == nil {
		return key, nil
	} else if !errors.Is(err, os.ErrExist) {
		f, err2 := os.OpenFile(kp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err2, os.ErrExist) {
			return os.ReadFile(kp)
		}
		if err2 != nil {
			return nil, err2
		}
		if _, err := f.Write(key); err != nil {
			f.Close()
			os.Remove(kp)
			return nil, err
		}
		if err := f.Sync(); err != nil {
			f.Close()
			os.Remove(kp)
			return nil, err
		}
		if err := f.Close(); err != nil {
			os.Remove(kp)
			return nil, err
		}
		return key, nil
	}
	return os.ReadFile(kp)
}

// ChildEnv is the environment for a program trady starts that is not
// trady itself (ffmpeg, ffprobe, whisper-cli, security): this process's,
// without TRADY_VAULT_PASS. Only trady's own worker gets the passphrase.
// The name is matched in any case, as Windows reads it.
func ChildEnv() []string {
	var env []string
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if !strings.EqualFold(name, "TRADY_VAULT_PASS") {
			env = append(env, kv)
		}
	}
	return env
}
