//go:build (linux && !wasip2) || darwin

package rline

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/xo/rline/internal/capture"
	"github.com/xo/terminfo"
)

// TestNothingIsWrittenWhereRlineDoesNotEdit checks that a session that does
// not edit writes nothing that the program did not write (D120). bash 5.3
// wrote nothing but its prompt under a pseudo-terminal with TERM=emacs, and
// with TERM=dumb and INSIDE_EMACS set, on 2026-11-30. Before D120, rline
// wrote ESC [m when the session was made, and Close sent it.
func TestNothingIsWrittenWhereRlineDoesNotEdit(t *testing.T) {
	for _, tc := range []struct {
		name string
		env  map[string]string
		pipe bool
	}{
		{"TERM=emacs", map[string]string{"TERM": "emacs"}, false},
		{"inside Emacs", map[string]string{"TERM": "dumb", "INSIDE_EMACS": "30.1,comint"}, false},
		{"EMACS=t", map[string]string{"TERM": "dumb", "EMACS": "t"}, false},
		{"input from a pipe", map[string]string{"TERM": "xterm"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			leader, follower, err := capture.OpenPTY()
			if err != nil {
				t.Skipf("no pseudo-terminal available, so the output of a session that does not edit was not checked: %v", err)
			}
			t.Cleanup(func() {
				_ = leader.Close()
				_ = follower.Close()
			})
			in := follower
			if tc.pipe {
				r, w, err := os.Pipe()
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					_ = r.Close()
					_ = w.Close()
				})
				in = r
			}
			out := readPTY(leader)
			s, err := New(WithStdin(in), WithStdout(follower))
			if err != nil {
				t.Fatal(err)
			}
			if s.Interactive() {
				t.Fatal("the session edits, and it must not")
			}
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			// What a session writes arrives at once, so a short wait is
			// enough to see it.
			if out.waitFor("\x1b", 300*time.Millisecond) || out.String() != "" {
				t.Errorf("the session wrote %q, and bash writes nothing", out.String())
			}
		})
	}
}

// TestDumbTerminalOnARealTerminal reads lines with TERM=dumb under a
// pseudo-terminal, through New and ReadLine (D119, D121). The want is what
// bash 5.3.20 wrote for the same keys on 2026-11-30, as
// TestDumbTerminalDrawsAsBash describes, with trap 'echo TRAP' INT. The
// program here writes what that trap wrote, and the newline, after ReadLine
// returns ErrInterrupted. The terminal turns each newline into a carriage
// return and a newline, for bash and for rline.
func TestDumbTerminalOnARealTerminal(t *testing.T) {
	t.Setenv("TERM", "dumb")
	leader, follower, err := capture.OpenPTY()
	if err != nil {
		t.Skipf("no pseudo-terminal available, so editing on a dumb terminal was not checked: %v", err)
	}
	t.Cleanup(func() {
		_ = leader.Close()
		_ = follower.Close()
	})
	out := readPTY(leader)
	s, err := New(WithStdin(follower), WithStdout(follower), WithPrompt("test$ ", "> "),
		WithManualInterruptNewline(true))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 3 {
			_, err := s.ReadLine("")
			if errors.Is(err, ErrInterrupted) {
				_, _ = s.WriteString("TRAP\n\n")
			}
		}
	}()
	steps := []struct{ key, want string }{
		{"", "test$ "},
		{"ab", "ab"},
		{"\x7f", "\b \b"},
		{"\x01", "\b"},
		{"\x05", "\rtest$ a"},
		{"\x0c", "\r\ntest$ a"},
		{"\x02", "\b"},
		{"\x03", "^CTRAP\r\n\r\ntest$ "},
		{"x", "x"},
		{"\x03", "^CTRAP\r\n\r\ntest$ "},
	}
	var want strings.Builder
	for _, step := range steps {
		if step.key != "" {
			if _, err := leader.WriteString(step.key); err != nil {
				t.Fatal(err)
			}
		}
		want.WriteString(step.want)
		if !out.waitFor(want.String(), 3*time.Second) {
			t.Fatalf("after %q the terminal got\n%q\nand bash wrote\n%q", step.key, out.String(), want.String())
		}
	}
	if got := out.String(); got != want.String() {
		t.Errorf("the terminal got\n%q\nand bash wrote\n%q", got, want.String())
	}
	if _, err := leader.WriteString("\x04"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("Ctrl-D on an empty line did not end ReadLine")
	}
}

// TestALineThatGoesOnOnARealTerminal reads a line that the function of
// WithContinue says goes on, with TERM=dumb under a pseudo-terminal, through
// New and ReadLine, as hail reads one (D139). hail found on 2026-12-03 that
// rline v0.16.0 wrote "if true^J" here. The want is what bash 5.3.20 wrote for
// the same keys on 2026-12-03, run as for TestDumbTerminalOnARealTerminal
// with PS2='> ' and 80 columns. bash printed yes after the line, and the
// program here prints it. ReadLine returns both rows as one text, and the
// history holds them as one entry, as on any terminal.
func TestALineThatGoesOnOnARealTerminal(t *testing.T) {
	t.Setenv("TERM", "dumb")
	leader, follower, err := capture.OpenPTY()
	if err != nil {
		t.Skipf("no pseudo-terminal available, so a line that goes on was not checked on a dumb terminal: %v", err)
	}
	t.Cleanup(func() {
		_ = leader.Close()
		_ = follower.Close()
	})
	out := readPTY(leader)
	s, err := New(WithStdin(follower), WithStdout(follower), WithPrompt("", ""),
		WithContinue(shIncomplete))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	s.SetPrompt("", "> ")
	type result struct {
		text string
		err  error
	}
	done := make(chan result, 1)
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		text, err := s.ReadLine("test$ ")
		if err == nil {
			_, _ = s.WriteString("yes\n")
		}
		done <- result{text, err}
		_, _ = s.ReadLine("test$ ")
	}()
	steps := []struct{ key, want string }{
		{"", "test$ "},
		{"if true", "if true"},
		{"\r", "\r\n> "},
		{"then echo yes; fi", "then echo yes; fi"},
		{"\r", "\r\nyes\r\ntest$ "},
	}
	var want strings.Builder
	for _, step := range steps {
		if step.key != "" {
			if _, err := leader.WriteString(step.key); err != nil {
				t.Fatal(err)
			}
		}
		want.WriteString(step.want)
		if !out.waitFor(want.String(), 3*time.Second) {
			t.Fatalf("after %q the terminal got\n%q\nand bash wrote\n%q", step.key, out.String(), want.String())
		}
	}
	const line = "if true\nthen echo yes; fi"
	select {
	case r := <-done:
		if r.err != nil || r.text != line {
			t.Errorf("ReadLine returned %q, %v, want %q", r.text, r.err, line)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("ReadLine did not return")
	}
	if h := s.History(); len(h) != 1 || h[0] != line {
		t.Errorf("the history holds %q, want %q", h, []string{line})
	}
	if got := out.String(); got != want.String() {
		t.Errorf("the terminal got\n%q\nand bash wrote\n%q", got, want.String())
	}
	if _, err := leader.WriteString("\x04"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-finished:
	case <-time.After(3 * time.Second):
		t.Fatal("Ctrl-D on an empty line did not end ReadLine")
	}
}

// TestManualInterruptNewlineWithBracketedPaste checks where the cursor is
// when ReadLine returns ErrInterrupted on a terminal with bracketed paste
// mode, with and without WithManualInterruptNewline (D121). bash 5.3.20,
// with TERM=xterm and trap 'echo TRAP' INT on 2026-11-30, wrote ^C, then
// ESC [?2004l and a carriage return, which turn the mode off, then TRAP and
// the newline. rline writes the same around the output of the program,
// which writes TRAP and the newline. Without the option, ReadLine writes the
// newline itself, before the program writes anything.
func TestManualInterruptNewlineWithBracketedPaste(t *testing.T) {
	t.Setenv("TERM", "xterm")
	for _, tc := range []struct {
		name   string
		manual bool
		want   string
	}{
		{"the program writes the newline", true, "^C" + pasteOff + "TRAP\r\n\r\n"},
		{"ReadLine writes the newline", false, "^C" + pasteOff + "\r\nTRAP\r\n\r\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			leader, follower, err := capture.OpenPTY()
			if err != nil {
				t.Skipf("no pseudo-terminal available, so the newline after Ctrl-C was not checked: %v", err)
			}
			t.Cleanup(func() {
				_ = leader.Close()
				_ = follower.Close()
			})
			out := readPTY(leader)
			s, err := New(WithStdin(follower), WithStdout(follower),
				WithManualInterruptNewline(tc.manual))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = s.Close() })
			done := make(chan error, 1)
			go func() {
				_, err := s.ReadLine("")
				if errors.Is(err, ErrInterrupted) {
					_, _ = s.WriteString("TRAP\n\n")
				}
				done <- err
			}()
			if !out.waitFor(pasteOn, 3*time.Second) {
				t.Fatalf("no prompt was drawn, and the terminal got %q", out.String())
			}
			if _, err := leader.WriteString("abc\x03"); err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-done:
				if !errors.Is(err, ErrInterrupted) {
					t.Fatalf("ReadLine returned %v, want ErrInterrupted", err)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("Ctrl-C did not end ReadLine")
			}
			if !out.waitFor(tc.want, 3*time.Second) {
				t.Errorf("the terminal got\n%q\nwhich does not hold\n%q", out.String(), tc.want)
			}
		})
	}
}

// TestDumbTerminalWritesNoColor checks that rline writes no SGR sequence on a
// dumb terminal, for the markup of a program too (D119). A dumb terminal
// shows no color, and bash writes none there.
func TestDumbTerminalWritesNoColor(t *testing.T) {
	t.Setenv("TERM", "dumb")
	leader, follower, err := capture.OpenPTY()
	if err != nil {
		t.Skipf("no pseudo-terminal available, so the color on a dumb terminal was not checked: %v", err)
	}
	t.Cleanup(func() {
		_ = leader.Close()
		_ = follower.Close()
	})
	out := readPTY(leader)
	p, err := New(WithStdin(follower), WithStdout(follower))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Markup().WriteString("[red]x[/red] [b]y[/b]\n"); err != nil {
		t.Fatal(err)
	}
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	if !out.waitFor("x y\r\n", 3*time.Second) || out.String() != "x y\r\n" {
		t.Errorf("the terminal got %q, want %q", out.String(), "x y\r\n")
	}
}

// TestATerminalWithNoEntryEditsWithEscapeSequences checks that rline edits
// with escape sequences when terminfo has no entry for the name in TERM
// (D123). This is a departure from bash. bash 5.3.20 edited as on a dumb
// terminal under a pseudo-terminal on 2026-12-01 with TERM=DUMB, CONS25 and
// rline-no-such-terminal: it wrote no sequence of bracketed paste, and moved
// the cursor with backspaces only. rline turns bracketed paste mode on there,
// as on any terminal that it edits with escape sequences.
func TestATerminalWithNoEntryEditsWithEscapeSequences(t *testing.T) {
	for _, name := range []string{"DUMB", "CONS25", "rline-no-such-terminal"} {
		t.Run(name, func(t *testing.T) {
			if loadTerminfo(name) != nil {
				t.Skipf("terminfo has an entry for %s on this host, so a missing entry was not checked with it", name)
			}
			editsWithEscapeSequences(t, name)
		})
	}
}

// TestATerminalThatCannotMoveUpEditsWithEscapeSequences checks that rline
// edits with escape sequences when the terminfo entry for TERM has no
// sequence that moves the cursor up (D124). This is a departure from bash.
// bash 5.3.20 edited in one row that scrolls sideways under a
// pseudo-terminal on 2026-12-01 with TERM=glasstty and TERM=lpr: on a row of
// 20 columns it wrote "\r<mnopqrstuvwij\b\b" as the line passed the edge.
// It still turned bracketed paste mode on there, as rline does.
func TestATerminalThatCannotMoveUpEditsWithEscapeSequences(t *testing.T) {
	for _, name := range []string{"glasstty", "lpr"} {
		t.Run(name, func(t *testing.T) {
			ti := loadTerminfo(name)
			if ti == nil {
				t.Skipf("terminfo has no entry for %s on this host, so an entry that cannot move the cursor up was not checked with it", name)
			}
			if len(ti.Strings[terminfo.CursorUp]) != 0 {
				t.Fatalf("the terminfo entry for %s on this host moves the cursor up, so the case checks nothing", name)
			}
			editsWithEscapeSequences(t, name)
		})
	}
}

// editsWithEscapeSequences checks that a session with TERM set to name edits
// with escape sequences: it is not dumb, it turns bracketed paste mode on,
// and Enter ends the line.
func editsWithEscapeSequences(t *testing.T, name string) {
	t.Helper()
	t.Setenv("TERM", name)
	leader, follower, err := capture.OpenPTY()
	if err != nil {
		t.Skipf("no pseudo-terminal available, so editing with TERM=%s was not checked: %v", name, err)
	}
	t.Cleanup(func() {
		_ = leader.Close()
		_ = follower.Close()
	})
	out := readPTY(leader)
	s, err := New(WithStdin(follower), WithStdout(follower))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	if !s.Interactive() || s.env.dumb {
		t.Fatalf("with TERM=%s the session edits %t and is dumb %t, want it to edit with escape sequences",
			name, s.Interactive(), s.env.dumb)
	}
	done := make(chan error, 1)
	go func() {
		_, err := s.ReadLine("")
		done <- err
	}()
	if !out.waitFor(pasteOn, 3*time.Second) {
		t.Fatalf("bracketed paste mode was not turned on, and the terminal got %q", out.String())
	}
	if _, err := leader.WriteString("abc\r"); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("ReadLine returned %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Enter did not end ReadLine")
	}
}
