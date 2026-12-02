//go:build (linux && !wasip2) || darwin

package rline

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/xo/rline/internal/capture"
)

// The case of the consumer contract layer that needs a real terminal. It has
// the build tag of tty_pty_test.go, because capture.OpenPTY is written for
// Linux and macOS only. The fake of usql is in consumer_test.go.

// TestConsumerReleasesTheTerminal holds usql issue 508: while usql runs a
// pager through Release, rline reads no key, so the pager gets every key
// that is typed. Two programs that read one terminal split the keys between
// them, which is what the reporter saw. The reporter also saw the first
// pager after startup behave and the later ones not, so the child runs
// three times. After each, the next entry is read as typed.
func TestConsumerReleasesTheTerminal(t *testing.T) {
	t.Setenv("TERM", "xterm")
	leader, follower, err := capture.OpenPTY()
	if err != nil {
		t.Skipf("no pseudo-terminal available, so Release was not checked for usql issue 508: %v", err)
	}
	t.Cleanup(func() {
		_ = leader.Close()
		_ = follower.Close()
	})
	out := readPTY(leader)
	history := filepath.Join(t.TempDir(), "history")
	c := newConsumer(t, history, []Option{WithStdin(follower), WithStdout(follower)})
	// The child reads a line from the terminal, as a pager reads it before
	// rline takes it back. It says when it starts, and hands on what it read.
	started, got := make(chan struct{}, 1), make(chan string, 1)
	c.child = func(tty *os.File) error {
		started <- struct{}{}
		var line []byte
		b := make([]byte, 64)
		for !bytes.HasSuffix(line, []byte("\n")) {
			n, err := tty.Read(b)
			line = append(line, b[:n]...)
			if err != nil {
				got <- string(line)
				return err //nolint:wrapcheck // the child hands on what the terminal said
			}
		}
		got <- string(line)
		return nil
	}
	c.start()
	t.Cleanup(func() {
		_ = leader.Close()
		select {
		case <-c.done:
		case <-time.After(5 * time.Second):
			t.Error("the read loop did not end when the terminal closed")
		}
		_ = c.p.Close()
	})
	next := func() consumerEvent {
		t.Helper()
		select {
		case ev := <-c.events:
			return ev
		case <-time.After(5 * time.Second):
			t.Fatalf("no entry came back, and the terminal got %q", out.String())
		}
		return consumerEvent{}
	}
	const keys = "0123456789\n"
	if !out.waitFor("=> ", 2*time.Second) {
		t.Fatalf("no prompt was drawn, and the terminal got %q", out.String())
	}
	for run := 1; run <= 3; run++ {
		if _, err := leader.WriteString(`\!` + "\r"); err != nil {
			t.Fatal(err)
		}
		select {
		case <-started:
		case <-time.After(5 * time.Second):
			t.Fatalf("run %d: the child did not start, and the terminal got %q", run, out.String())
		}
		if _, err := leader.WriteString(keys); err != nil {
			t.Fatal(err)
		}
		select {
		case line := <-got:
			if line != keys {
				t.Errorf("run %d: the child read %q, want every key, %q", run, line, keys)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("run %d: the child read none of %q, so something else took the keys", run, keys)
		}
		if ev := next(); ev.err != nil {
			t.Fatalf("run %d: \\! gave %v", run, ev.err)
		}
		if _, err := leader.WriteString("select 1;\r"); err != nil {
			t.Fatal(err)
		}
		if ev := next(); ev.err != nil || ev.entry != "select 1;" {
			t.Errorf("run %d: after the child the entry is %q, %v, want %q", run, ev.entry, ev.err, "select 1;")
		}
	}
	if c.released != 3 {
		t.Errorf("Release ran the child %d times, want 3", c.released)
	}
}
