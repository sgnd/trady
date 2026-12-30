//go:build windows

package cli

import (
	"syscall"
	"testing"
)

// openTTY opens both halves of the console and hands back one device that
// closes cleanly. A process without a console gets one for the test, so
// the check runs also where go test has none.
func TestOpenTTYOpensTheConsole(t *testing.T) {
	kernel32 := syscall.NewLazyDLL("kernel32.dll")
	if r, _, _ := kernel32.NewProc("AllocConsole").Call(); r != 0 {
		t.Cleanup(func() { _, _, _ = kernel32.NewProc("FreeConsole").Call() })
	}
	dev, err := openTTY()
	if err != nil {
		t.Fatalf("openTTY with a console: %v", err)
	}
	if dev == nil {
		t.Fatal("openTTY gave no device and no error")
	}
	if err := dev.Close(); err != nil {
		t.Errorf("close: %v", err)
	}
}
