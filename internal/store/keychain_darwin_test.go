//go:build darwin

package store

import (
	"context"
	"encoding/hex"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

func TestKeychainKeyNotInArguments(t *testing.T) {
	t.Setenv("TRADY_HOME", t.TempDir())
	var gotArgs []string
	var gotStdin string
	old := runSecurity
	runSecurity = func(_ context.Context, stdin string, args ...string) ([]byte, error) {
		gotArgs, gotStdin = args, stdin
		return nil, nil
	}
	t.Cleanup(func() { runSecurity = old })

	key, ok, err := keychainNewKey()
	if !ok || err != nil {
		t.Fatalf("keychainNewKey failed: %v", err)
	}
	hexKey := hex.EncodeToString(key)
	if strings.Contains(strings.Join(gotArgs, " "), hexKey) {
		t.Fatalf("key is in the arguments: %v", gotArgs)
	}
	if len(gotArgs) != 1 || gotArgs[0] != "-i" {
		t.Fatalf("want security -i, got %v", gotArgs)
	}
	if !strings.Contains(gotStdin, hexKey) || !strings.HasPrefix(gotStdin, "add-generic-password -U") {
		t.Fatalf("stdin does not add the key: %q", gotStdin)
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
