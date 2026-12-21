package storetest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Record times are nanoseconds and sealed into the record, so a rewrite of
// the meta must keep every other byte: a time rounded through float64
// reads as a store changed outside trady.
func TestSetMetaKeepsRecordsExact(t *testing.T) {
	const mtime = "1797849212345678901"
	path := filepath.Join(t.TempDir(), "store.db")
	in := `{"format":1,"meta":{"key_mode":"keyfile","version":"2"},"records":[{"id":"r1","type":"moment","version":1,"mtime":` + mtime + `,"deleted":false,"data":"AAEC"}]}`
	if err := os.WriteFile(path, []byte(in), 0o600); err != nil {
		t.Fatal(err)
	}

	SetMeta(t, path, "version", "")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"mtime":`+mtime+`,`) {
		t.Fatalf("mtime not kept exactly:\n%s", b)
	}
	if strings.Contains(string(b), `"version":"2"`) || !strings.Contains(string(b), `"key_mode":"keyfile"`) {
		t.Fatalf("meta after removing version:\n%s", b)
	}

	SetMeta(t, path, "version", "3")
	if b, _ = os.ReadFile(path); !strings.Contains(string(b), `"version":"3"`) || !strings.Contains(string(b), `"mtime":`+mtime+`,`) {
		t.Fatalf("after setting version 3:\n%s", b)
	}
}
