//go:build unix

package run

import (
	"syscall"
	"testing"
)

// Stop never signals process ID 1: on Unix a signal to -1 reaches every
// process of the user. The signal call is replaced, so nothing is sent.
func TestStopRefusesProcessOne(t *testing.T) {
	var sent []int
	old := kill
	kill = func(pid int, _ syscall.Signal) error {
		sent = append(sent, pid)
		return nil
	}
	t.Cleanup(func() { kill = old })
	for _, hard := range []bool{false, true} {
		if err := Stop(1, hard); err == nil {
			t.Errorf("hard %v: Stop(1) went on", hard)
		}
	}
	if len(sent) != 0 {
		t.Errorf("signals sent to %v", sent)
	}
	if err := Stop(4242, false); err != nil || len(sent) != 1 || sent[0] != -4242 {
		t.Errorf("Stop(4242): %v, sent %v; want one signal to its group", err, sent)
	}
}
