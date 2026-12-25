//go:build !wasip2

package rline

import (
	"runtime"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/xo/rline/internal/capture"
)

// TestASignalOfTheRuntimeDoesNotEndAWait checks that a signal that reaches the
// thread that waits for a key does not end the wait. The Go runtime sends
// SIGURG to its own threads, to stop a goroutine that runs for long, and the
// wait then fails with EINTR. Linux can send a signal to one thread, so the
// test is for Linux.
func TestASignalOfTheRuntimeDoesNotEndAWait(t *testing.T) {
	t.Parallel()
	leader, follower, err := capture.OpenPTY()
	if err != nil {
		t.Skipf("no pseudo-terminal available, so a signal was not checked: %v", err)
	}
	t.Cleanup(func() {
		_ = leader.Close()
		_ = follower.Close()
	})
	d, err := openTTY(int(follower.Fd()))
	if err != nil {
		t.Fatalf("opening the terminal: %v", err)
	}
	t.Cleanup(func() { _ = d.close() })
	if err := d.startRaw(); err != nil {
		t.Fatal(err)
	}
	type result struct {
		b    byte
		ok   bool
		took time.Duration
	}
	for _, tc := range []struct {
		name    string
		timeout time.Duration
		send    string
	}{
		{"a wait for a key", -1, "x"},
		{"a wait with a time", 400 * time.Millisecond, ""},
	} {
		tid, done := make(chan int, 1), make(chan result, 1)
		go func() {
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			tid <- unix.Gettid()
			start := time.Now()
			b, ok := d.readByte(tc.timeout)
			done <- result{b, ok, time.Since(start)}
		}()
		id := <-tid
		for range 10 {
			time.Sleep(10 * time.Millisecond)
			if err := unix.Tgkill(unix.Getpid(), id, unix.SIGURG); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := leader.WriteString(tc.send); err != nil {
			t.Fatal(err)
		}
		select {
		case r := <-done:
			if r.ok != (tc.send != "") || r.ok && r.b != tc.send[0] {
				t.Errorf("%s: the read gave %q, %v, want %q", tc.name, r.b, r.ok, tc.send)
			}
			if tc.timeout > 0 && (r.took < tc.timeout-10*time.Millisecond || r.took > tc.timeout+2*time.Second) {
				t.Errorf("%s: the wait took %v, want %v", tc.name, r.took, tc.timeout)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: the read did not return", tc.name)
		}
	}
}
