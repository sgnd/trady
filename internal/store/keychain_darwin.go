//go:build darwin

package store

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"time"
)

const securityTool = "/usr/bin/security"

func keychainService() string {
	h := sha256.Sum256([]byte(Path("")))
	return "trady vault " + hex.EncodeToString(h[:6])
}

// keychainWait is how long trady waits for the keychain. With no keychain
// for the home folder, or a locked one, security waits for a window on the
// screen; trady does not wait with it.
var keychainWait = 20 * time.Second

// runSecurity runs the security tool with stdin until ctx ends; tests
// replace it.
var runSecurity = func(ctx context.Context, stdin string, args ...string) ([]byte, error) {
	return securityCommand(ctx, stdin, args...).Output()
}

// securityCommand is the security tool with args and stdin, until ctx ends.
func securityCommand(ctx context.Context, stdin string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, securityTool, args...)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	cmd.Env = ChildEnv()
	cmd.Stderr = io.Discard
	cmd.WaitDelay = time.Second
	return cmd
}

// security runs the security tool for at most keychainWait. No answer in
// that time is an error that says what to do.
func security(stdin string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), keychainWait)
	defer cancel()
	out, err := runSecurity(ctx, stdin, args...)
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return nil, fmt.Errorf("%w: the macOS keychain gave no answer in %s; unlock the login keychain, or set TRADY_VAULT_PASS or TRADY_KEYCHAIN=off before the first store", ErrKey, keychainWait)
	}
	return out, err
}

func keychainGet() ([]byte, error) {
	out, err := security("", "find-generic-password", "-s", keychainService(), "-a", "trady", "-w")
	if err != nil {
		return nil, err
	}
	s := strings.TrimSpace(string(out))
	b, err := hex.DecodeString(s)
	if err != nil {
		return []byte(s), nil
	}
	return b, nil
}

// keychainNewKey keeps a new key in the keychain. ok false means there is
// no keychain to use, and the caller keeps the key in a file; an error
// means the keychain did not answer, already holds a key for this home
// (ErrKeyExists), or does not hold the new key, and the caller stops.
//
// It never replaces an item: the stores and backups an item opens would
// never open again. The key is read back before a store is sealed with it.
func keychainNewKey() (key []byte, ok bool, err error) {
	_, err = security("", "find-generic-password", "-s", keychainService(), "-a", "trady")
	switch {
	case err == nil:
		return nil, false, fmt.Errorf("%w (keychain item %q)", ErrKeyExists, keychainService())
	case errors.Is(err, ErrKey):
		return nil, false, err
	}
	key = make([]byte, keyLen)
	if _, err := rand.Read(key); err != nil {
		return nil, false, err
	}
	// `security -i` reads the command from stdin, so the key stays out of
	// the process list.
	line := fmt.Sprintf("add-generic-password -a trady -s %q -w %s\n", keychainService(), hex.EncodeToString(key))
	if _, err := security(line, "-i"); err != nil {
		if errors.Is(err, ErrKey) {
			return nil, false, err
		}
		return nil, false, nil
	}
	got, err := keychainGet()
	if err != nil {
		return nil, false, fmt.Errorf("%w: the new key could not be read back from the keychain: %v", ErrKey, err)
	}
	if !hmac.Equal(got, key) {
		return nil, false, fmt.Errorf("%w: the keychain does not hold the new key (keychain item %q)", ErrKey, keychainService())
	}
	return key, true, nil
}
