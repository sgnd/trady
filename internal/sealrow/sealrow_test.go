package sealrow

import (
	"bytes"
	"testing"
)

func TestSealOpen(t *testing.T) {
	master := make([]byte, MasterLen)
	for i := range master {
		master[i] = byte(i + 1)
	}
	k, err := NewKey(master)
	if err != nil {
		t.Fatal(err)
	}
	r := Row{ID: "abc", Type: "source", Version: 1}
	sealed, err := k.Seal(r, []byte("hello"))
	if err != nil {
		t.Fatal(err)
	}
	plain, err := k.Open(r, sealed)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(plain, []byte("hello")) {
		t.Fatalf("got %q", plain)
	}
	r.Version = 2
	if _, err := k.Open(r, sealed); err != ErrOpen {
		t.Fatalf("want ErrOpen, got %v", err)
	}
}

// The format byte is part of what a row is bound to: a row of format 2
// does not open as format 1, so a newer row cannot pass for an older one.
func TestFormatByteIsBound(t *testing.T) {
	k, err := NewKey(make([]byte, MasterLen))
	if err != nil {
		t.Fatal(err)
	}
	r := Row{ID: "abc", Type: "source", Version: 1}
	sealed, err := k.Seal(r, []byte("hello"))
	if err != nil {
		t.Fatal(err)
	}
	if RowFormat(sealed) != 2 {
		t.Fatalf("Seal wrote row format %d, want 2", RowFormat(sealed))
	}
	sealed[0] = 1
	if _, err := k.Open(r, sealed); err != ErrOpen {
		t.Fatalf("a format 2 row marked format 1: want ErrOpen, got %v", err)
	}
}
