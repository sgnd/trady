//go:build darwin

package store

import (
	"context"
	"encoding/hex"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// fakeKeychain stands in for the security tool with one keychain item for
// this home, or none. It keeps what add-generic-password stores, answers
// find-generic-password, and records every call.
type fakeKeychain struct {
	item  string // hex, "" when there is none
	calls []string
	stdin []string
}

func (k *fakeKeychain) use(t *testing.T) {
	t.Helper()
	old := runSecurity
	runSecurity = func(_ context.Context, stdin string, args ...string) ([]byte, error) {
		k.calls = append(k.calls, strings.Join(args, " "))
		k.stdin = append(k.stdin, stdin)
		switch {
		case len(args) == 1 && args[0] == "-i":
			f := strings.Fields(stdin)
			if len(f) > 0 && f[0] == "add-generic-password" && !slices.Contains(f, "-U") && k.item != "" {
				return nil, nil // like security -i: the item is there, so nothing is added
			}
			k.item = f[len(f)-1]
			return nil, nil
		case args[0] == "find-generic-password" && k.item == "":
			return nil, errors.New("exit status 44")
		case args[0] == "find-generic-password" && slices.Contains(args, "-w"):
			return []byte(k.item + "\n"), nil
		case args[0] == "find-generic-password":
			return []byte("keychain: item\n"), nil
		}
		return nil, errors.New("unexpected call")
	}
	t.Cleanup(func() { runSecurity = old })
}

func keychainHome(t *testing.T) {
	t.Helper()
	t.Setenv("TRADY_HOME", t.TempDir())
	t.Setenv("TRADY_VAULT_PASS", "")
	t.Setenv("TRADY_KEYCHAIN", "")
}

func TestKeychainKeyNotInArguments(t *testing.T) {
	keychainHome(t)
	kc := &fakeKeychain{}
	kc.use(t)

	key, ok, err := keychainNewKey()
	if !ok || err != nil {
		t.Fatalf("keychainNewKey failed: %v", err)
	}
	hexKey := hex.EncodeToString(key)
	for i, c := range kc.calls {
		if strings.Contains(c, hexKey) {
			t.Fatalf("key is in the arguments: %v", c)
		}
		if c == "-i" && !strings.Contains(kc.stdin[i], hexKey) {
			t.Fatalf("stdin does not add the key: %q", kc.stdin[i])
		}
	}
	if kc.item != hexKey {
		t.Fatalf("the keychain holds %q, want the new key", kc.item)
	}
}

// A new store never replaces a keychain item that is there: the stores and
// backups it opens would then never open again. It stops with
// ErrKeyExists, sends no add, and writes no file.
func TestNewStoreKeepsAnExistingKeychainItem(t *testing.T) {
	keychainHome(t)
	kc := &fakeKeychain{item: strings.Repeat("ab", 32)}
	kc.use(t)
	if _, _, err := Open(context.Background(), true); !errors.Is(err, ErrKeyExists) {
		t.Fatalf("want ErrKeyExists, got %v", err)
	}
	if kc.item != strings.Repeat("ab", 32) {
		t.Errorf("the keychain item was replaced")
	}
	for _, c := range kc.calls {
		if c == "-i" {
			t.Errorf("an add was sent: %v", kc.stdin)
		}
	}
	for _, name := range []string{DBFile, KeyFile} {
		if _, err := os.Stat(Path(name)); !os.IsNotExist(err) {
			t.Errorf("%s was written: %v", name, err)
		}
	}
}

// The add never replaces an item (no -U), and the new key is read back
// before a store is sealed with it: a key the keychain does not hold
// stops the new store.
func TestNewKeychainKeyIsReadBack(t *testing.T) {
	keychainHome(t)
	kc := &fakeKeychain{}
	kc.use(t)
	if _, ok, err := keychainNewKey(); !ok || err != nil {
		t.Fatalf("keychainNewKey: %v %v", ok, err)
	}
	for i, c := range kc.calls {
		if c == "-i" && strings.Contains(kc.stdin[i], " -U") {
			t.Errorf("the add may replace an item: %q", kc.stdin[i])
		}
	}
	if last := kc.calls[len(kc.calls)-1]; !strings.HasPrefix(last, "find-generic-password") || !strings.Contains(last, "-w") {
		t.Errorf("the key was not read back: %v", kc.calls)
	}

	// an item that comes between the look and the add is not replaced
	kc2 := &fakeKeychain{}
	kc2.use(t)
	old := runSecurity
	runSecurity = func(ctx context.Context, stdin string, args ...string) ([]byte, error) {
		if len(args) == 1 && args[0] == "-i" {
			kc2.item = strings.Repeat("cd", 32)
		}
		return old(ctx, stdin, args...)
	}
	if _, _, err := keychainNewKey(); !errors.Is(err, ErrKey) {
		t.Fatalf("a key the keychain does not hold: want ErrKey, got %v", err)
	}
	if kc2.item != strings.Repeat("cd", 32) {
		t.Error("the item that came first was replaced")
	}
}

// A keychain that gives no answer (a home folder with no keychain makes
// security wait for a window) stops trady within keychainWait with a clear
// error, in place of hanging; a new store does not fall back to a key file
// then, because a window may be open on the person's screen.
func TestSlowKeychainTimesOut(t *testing.T) {
	t.Setenv("TRADY_HOME", t.TempDir())
	t.Setenv("TRADY_VAULT_PASS", "")
	t.Setenv("TRADY_KEYCHAIN", "")
	old, oldWait := runSecurity, keychainWait
	runSecurity = func(ctx context.Context, stdin string, args ...string) ([]byte, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	keychainWait = 100 * time.Millisecond
	t.Cleanup(func() { runSecurity, keychainWait = old, oldWait })

	start := time.Now()
	_, _, err := Open(context.Background(), true)
	if !errors.Is(err, ErrKey) || !strings.Contains(err.Error(), "keychain gave no answer") {
		t.Fatalf("a new store with a slow keychain: %v", err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("took %s", d)
	}
	if _, err := os.Stat(Path(KeyFile)); !os.IsNotExist(err) {
		t.Errorf("fell back to a key file: %v", err)
	}
	if _, err := keychainGet(); !errors.Is(err, ErrKey) || !strings.Contains(err.Error(), "keychain gave no answer") {
		t.Errorf("reading the key from a slow keychain: %v", err)
	}
}

// The security tool gets trady's environment without the passphrase. The
// command is only built here, never run.
func TestSecurityGetsNoPassphrase(t *testing.T) {
	t.Setenv("TRADY_VAULT_PASS", "pass-marker")
	cmd := securityCommand(context.Background(), "", "-h")
	if cmd.Env == nil {
		t.Fatal("security would get all of trady's environment")
	}
	for _, kv := range cmd.Env {
		if strings.Contains(kv, "pass-marker") {
			t.Errorf("the passphrase is in its environment: %q", kv)
		}
	}
}
