package rline

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/xo/rline/ansi"
)

// fakeTerminal is a Terminal for the tests: what the test writes to keys is
// what the user types, and what rline writes is kept.
type fakeTerminal struct {
	in   *io.PipeReader
	keys *io.PipeWriter

	mu         sync.Mutex
	out        bytes.Buffer
	cols, rows int
	raw        []bool
	resized    chan struct{}
}

func newFakeTerminal() *fakeTerminal {
	in, keys := io.Pipe()
	return &fakeTerminal{in: in, keys: keys, cols: 80, rows: 24, resized: make(chan struct{}, 1)}
}

func (f *fakeTerminal) Read(p []byte) (int, error) {
	return f.in.Read(p) //nolint:wrapcheck // a Reader returns io.EOF itself, as io.Reader asks
}

func (f *fakeTerminal) Write(p []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.out.Write(p) //nolint:wrapcheck // a Writer passes on what its buffer says
}

func (f *fakeTerminal) Size() (int, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.cols, f.rows
}

func (f *fakeTerminal) SetRaw(on bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.raw = append(f.raw, on)
	return nil
}

func (f *fakeTerminal) Resized() <-chan struct{} { return f.resized }

func (f *fakeTerminal) output() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.out.String()
}

// settled returns the output when nothing was written for 100 ms. A pause of
// a fixed length after the keys is too short on a busy machine, where the
// editor can still be drawing the last of them.
func (f *fakeTerminal) settled(t *testing.T) string {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	out, since := f.output(), time.Now()
	for time.Since(since) < 100*time.Millisecond {
		if time.Now().After(deadline) {
			t.Fatal("the output did not stop changing")
		}
		time.Sleep(5 * time.Millisecond)
		if now := f.output(); now != out {
			out, since = now, time.Now()
		}
	}
	return out
}

// typed sends each part as one read, as keys arrive from a host one message
// at a time. A part that starts with a tab comes at once, without the pause
// that comes before the others, so that one escape sequence can arrive in two
// reads, as a host can deliver it.
func (f *fakeTerminal) typed(t *testing.T, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if rest, ok := strings.CutPrefix(p, "\t"); ok {
			p = rest
		} else {
			time.Sleep(20 * time.Millisecond)
		}
		if _, err := io.WriteString(f.keys, p); err != nil {
			t.Error(err)
			return
		}
	}
	time.Sleep(20 * time.Millisecond)
}

// readLineFrom reads one line from s while keys are typed on f, and returns
// it with its error.
func readLineFrom(t *testing.T, s *Prompt, f *fakeTerminal, parts ...string) (string, error) {
	t.Helper()
	type result struct {
		line string
		err  error
	}
	done := make(chan result, 1)
	go func() {
		line, err := s.ReadLine("$ ")
		done <- result{line, err}
	}()
	f.typed(t, parts...)
	select {
	case r := <-done:
		return r.line, r.err
	case <-time.After(5 * time.Second):
		t.Fatalf("the line never came back, and the terminal got %q", f.output())
	}
	return "", nil
}

// newHostSession returns a Session on a fake terminal.
func newHostSession(t *testing.T, f *fakeTerminal, opts ...Option) *Prompt {
	t.Helper()
	p, err := New(append([]Option{WithTerminal(f)}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = f.keys.Close()
		_ = p.Close()
	})
	return p
}

// TestWithTerminalEditsLines checks that a Session on a Terminal edits lines
// as it does on a real terminal: an escape sequence that arrives in two
// reads is one key, a paste is one line, raw mode starts and stops around
// each line, and the draw goes to the Terminal (D79).
func TestWithTerminalEditsLines(t *testing.T) {
	f := newFakeTerminal()
	p := newHostSession(t, f)
	if !p.Interactive() {
		t.Fatal("a Session on a Terminal does not edit lines")
	}
	// Left comes as ESC [ in one read and D in the next.
	if line, err := readLineFrom(t, p, f, "ab", "\x1b[", "\tDX\r"); err != nil || line != "aXb" {
		t.Errorf("the line is %q, %v, want %q", line, err, "aXb")
	}
	if line, err := readLineFrom(t, p, f, "\x1b[200~one\ntwo\x1b[201~", "\r"); err != nil || line != "one\ntwo" {
		t.Errorf("the paste gave %q, %v, want %q", line, err, "one\ntwo")
	}
	out := f.output()
	for _, want := range []string{pasteOn, pasteOff} {
		if !strings.Contains(out, want) {
			t.Errorf("the terminal did not get %q:\n%q", want, out)
		}
	}
	// The default marker follows the prompt text.
	if screen := screenOf(out, 80); len(screen) == 0 || screen[0] != "$ > aXb" {
		t.Errorf("the terminal shows %q, want the first row to be %q", screen, "$ > aXb")
	}
	f.mu.Lock()
	raw := append([]bool(nil), f.raw...)
	f.mu.Unlock()
	if want := []bool{true, false, true, false}; !slicesEqualBool(raw, want) {
		t.Errorf("raw mode went %v, want %v", raw, want)
	}
}

func slicesEqualBool(a, b []bool) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// TestWithTerminalEndsTheInput checks that io.EOF from the Terminal ends the
// input (D79).
func TestWithTerminalEndsTheInput(t *testing.T) {
	f := newFakeTerminal()
	p := newHostSession(t, f)
	done := make(chan error, 1)
	go func() {
		_, err := p.ReadLine("$ ")
		done <- err
	}()
	f.typed(t, "ab")
	_ = f.keys.Close()
	select {
	case err := <-done:
		if !errors.Is(err, io.EOF) {
			t.Errorf("the end of the input gave %v, want io.EOF", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the end of the input did not end the read")
	}
}

// TestWithTerminalFollowsTheSize checks that a change of size reaches a read
// that waits for a key, as SIGWINCH does, and that Size gives the size of the
// Terminal (D79).
func TestWithTerminalFollowsTheSize(t *testing.T) {
	f := newFakeTerminal()
	p := newHostSession(t, f)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = p.ReadLine("$ ")
	}()
	f.typed(t, "abc")
	drawn := len(f.output())
	f.mu.Lock()
	f.cols, f.rows = 40, 10
	f.mu.Unlock()
	f.resized <- struct{}{}
	// The read waits for a key while the size changes, so the change must
	// wake it: the line is drawn again before the next key arrives.
	deadline := time.Now().Add(5 * time.Second)
	for len(f.output()) == drawn {
		if time.Now().After(deadline) {
			t.Fatal("nothing was drawn after the size changed")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if cols, rows := p.Size(); cols != 40 || rows != 10 {
		t.Errorf("Size gives %d by %d, want 40 by 10", cols, rows)
	}
	f.typed(t, "\r")
	<-done
}

// paletteTerminal is a fakeTerminal that says which colors it shows.
type paletteTerminal struct {
	*fakeTerminal

	palette ansi.Palette
}

func (p paletteTerminal) Palette() ansi.Palette { return p.palette }

// TestWithTerminalTakesItsColors checks that the colors come from the
// Terminal, and are 256 when it does not say (D79).
func TestWithTerminalTakesItsColors(t *testing.T) {
	t.Setenv("COLORTERM", "truecolor")
	t.Setenv("NO_COLOR", "")
	for _, tc := range []struct {
		term Terminal
		want ansi.Palette
	}{
		{newFakeTerminal(), ansi.PaletteANSI256},
		{paletteTerminal{newFakeTerminal(), ansi.PaletteANSI16}, ansi.PaletteANSI16},
		{paletteTerminal{newFakeTerminal(), ansi.PaletteTrueColor}, ansi.PaletteTrueColor},
	} {
		p, err := New(WithTerminal(tc.term))
		if err != nil {
			t.Fatal(err)
		}
		if got := p.env.term.palette; got != tc.want {
			t.Errorf("the palette is %v, want %v", got, tc.want)
		}
		_ = p.Close()
	}
}

// bareNewlines counts the newlines in s that have no carriage return in front
// of them.
func bareNewlines(s string) int {
	n := 0
	for i := range len(s) {
		if s[i] == '\n' && (i == 0 || s[i-1] != '\r') {
			n++
		}
	}
	return n
}

// TestWithTerminalWritesACarriageReturnBeforeEachNewline checks that a
// Terminal gets a carriage return in front of each newline, as a terminal of
// Unix puts one there with its flag ONLCR, so that xterm.js and ghostty-web
// need no conversion of their own (D152). It holds for the output of the
// program, for the draw of the line and the newline of Enter, and for the
// errors when WithStderr is given the Terminal. A writer that is not the
// Terminal gets the bytes as the program wrote them, as a file of the program
// gets them on a real terminal.
func TestWithTerminalWritesACarriageReturnBeforeEachNewline(t *testing.T) {
	t.Run("the Terminal", func(t *testing.T) {
		f := newFakeTerminal()
		p := newHostSession(t, f, WithStderr(f))
		if _, err := p.WriteString("one\ntwo\n"); err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(p.Stderr(), "err\n"); err != nil {
			t.Fatal(err)
		}
		// A line of 100 letters wraps at the 80 columns of the Terminal.
		long := strings.Repeat("x", 100)
		if line, err := readLineFrom(t, p, f, long+"\r"); err != nil || line != long {
			t.Fatalf("the line is %q, %v, want %q", line, err, long)
		}
		out := f.output()
		for _, want := range []string{"one\r\ntwo\r\n", "err\r\n"} {
			if !strings.Contains(out, want) {
				t.Errorf("the Terminal did not get %q:\n%q", want, out)
			}
		}
		if n := bareNewlines(out); n != 0 {
			t.Errorf("the Terminal got %d newlines with no carriage return in front:\n%q", n, out)
		}
		if !strings.HasSuffix(out, "\n") {
			t.Errorf("the Terminal did not get the newline of Enter at the end:\n%q", out)
		}
	})
	t.Run("another writer", func(t *testing.T) {
		f := newFakeTerminal()
		var errs bytes.Buffer
		p := newHostSession(t, f, WithStderr(&errs))
		if _, err := io.WriteString(p.Stderr(), "err\none\n"); err != nil {
			t.Fatal(err)
		}
		if got, want := errs.String(), "err\none\n"; got != want {
			t.Errorf("WithStderr got %q, want %q", got, want)
		}
		var out bytes.Buffer
		q, err := New(WithStdout(&out), WithStdin(strings.NewReader("")))
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = q.Close() }()
		if _, err := q.WriteString("one\ntwo\n"); err != nil {
			t.Fatal(err)
		}
		if got, want := out.String(), "one\ntwo\n"; !strings.HasSuffix(got, want) || strings.Contains(got, "\r") {
			t.Errorf("WithStdout got %q, want %q at the end and no carriage return", got, want)
		}
	})
}

// TestTheBellGoesToWithStderr checks that the bell goes to the writer of
// WithStderr, and to os.Stderr without it, as readline writes the bell to
// standard error (D153). A Tab on a word that has no completion rings it
// once, as in bash 5.3, where "zzzz" and Tab under a pseudo-terminal wrote
// one BEL on 2026-12-04. A Terminal gets the bell when WithStderr is given
// the Terminal, and not otherwise.
func TestTheBellGoesToWithStderr(t *testing.T) {
	none := WithCompleter(CompleterFunc(func(*Completion, string) {}))
	t.Run("a writer", func(t *testing.T) {
		f := newFakeTerminal()
		var errs bytes.Buffer
		p := newHostSession(t, f, none, WithStderr(&errs))
		if _, err := readLineFrom(t, p, f, "zzzz\t", "\r"); err != nil {
			t.Fatal(err)
		}
		if got, want := errs.String(), "\a"; got != want {
			t.Errorf("WithStderr got %q, want %q", got, want)
		}
		if out := f.output(); strings.Contains(out, "\a") {
			t.Errorf("the Terminal got the bell, which goes to WithStderr:\n%q", out)
		}
	})
	t.Run("the Terminal", func(t *testing.T) {
		f := newFakeTerminal()
		p := newHostSession(t, f, none, WithStderr(f))
		if _, err := readLineFrom(t, p, f, "zzzz\t", "\r"); err != nil {
			t.Fatal(err)
		}
		if got := strings.Count(f.output(), "\a"); got != 1 {
			t.Errorf("the Terminal got %d bells, want 1:\n%q", got, f.output())
		}
	})
	t.Run("no WithStderr", func(t *testing.T) {
		p := newHostSession(t, newFakeTerminal())
		if p.env.term.stderr != os.Stderr {
			t.Errorf("the bell goes to %v, want os.Stderr", p.env.term.stderr)
		}
	})
}

// TestRunAtPromptWhileTheLineWaits checks that RunAtPrompt, called from
// another goroutine while ReadLine waits for a key, runs at once, writes
// where the line was, and draws the line again below with what was typed
// (D87).
func TestRunAtPromptWhileTheLineWaits(t *testing.T) {
	f := newFakeTerminal()
	p := newHostSession(t, f)
	done := make(chan string, 1)
	go func() {
		line, _ := p.ReadLine("$ ")
		done <- line
	}()
	f.typed(t, "ab")
	p.RunAtPrompt(writeAtPrompt("[1]+  Done\n", nil))
	deadline := time.Now().Add(5 * time.Second)
	// The line is drawn again below the notice before the next key.
	for screen := screenOf(f.output(), 80); len(screen) < 2 || screen[0] != "[1]+  Done" || screen[1] != "$ > ab"; screen = screenOf(f.output(), 80) {
		if time.Now().After(deadline) {
			t.Fatalf("RunAtPrompt did not run and draw the line again while the line waited:\n%q", screen)
		}
		time.Sleep(10 * time.Millisecond)
	}
	f.typed(t, "c\r")
	if line := <-done; line != "abc" {
		t.Errorf("the line is %q, want %q", line, "abc")
	}
	if screen := screenOf(f.output(), 80); len(screen) < 2 || screen[0] != "[1]+  Done" || screen[1] != "$ > abc" {
		t.Errorf("the terminal shows %q, want %q and then %q", screen, "[1]+  Done", "$ > abc")
	}
}

// TestAddHistoryAtThePrompt checks that AddHistory, called from the
// function of RunAtPrompt while a line is read, adds the entry before the
// line, as bash adds what history -s gives from a trap at its prompt. bash
// 5.3.20 ran under a pseudo-terminal on 2026-11-30 with trap
// 'history -s fromtrap' WINCH, and SIGWINCH was sent while readline waited
// for a key. After "echo one", then "ab", the signal and "c", history listed
// "echo one", "fromtrap" and "abc". At the next prompt, after the signal
// again, Up found "fromtrap". With HISTCONTROL=ignoredups, history -s
// "echo one" from the trap after the line "echo one" added nothing. Before
// the fix, the entry of the function was lost, and an empty entry stayed.
func TestAddHistoryAtThePrompt(t *testing.T) {
	f := newFakeTerminal()
	p := newHostSession(t, f, WithHistoryDuplicates(true))
	p.AddHistory("echo one")
	if line := readWithWork(t, p, f, func() { p.AddHistory("fromtrap") }, "ab", "", "c\r"); line != "abc" {
		t.Errorf("the line is %q, want %q", line, "abc")
	}
	if got, want := oldestFirst(p), []string{"echo one", "fromtrap", "abc"}; !slices.Equal(got, want) {
		t.Errorf("the history holds %q, oldest first, want %q", got, want)
	}
	if line := readWithWork(t, p, f, func() { p.AddHistory("again") }, "", "", "\x1b[A\r"); line != "again" {
		t.Errorf("Up after the entry went in gave %q, want %q", line, "again")
	}

	g := newFakeTerminal()
	q := newHostSession(t, g, WithHistoryDuplicates(true), WithHistoryControl(HistoryIgnoreDups))
	q.AddHistory("echo one")
	if line := readWithWork(t, q, g, func() { q.AddHistory("echo one") }, "x", "", "\r"); line != "x" {
		t.Errorf("the line is %q, want %q", line, "x")
	}
	if got, want := oldestFirst(q), []string{"echo one", "x"}; !slices.Equal(got, want) {
		t.Errorf("with ignoredups the history holds %q, oldest first, want %q", got, want)
	}
}

// TestChangeHistoryAtThePrompt checks that RemoveLastHistory and
// ClearHistory, called from the function of RunAtPrompt while a line is
// read, change what Up finds, as history -d -1 and history -c do from a trap
// at bash's prompt. In the run of TestAddHistoryAtThePrompt, after "echo
// one" and "echo two", Up after history -d -1 found "echo one". After
// history -c, Up rang the bell, and the line "x" was the only entry.
// WithHistoryControl keeps a line of one character, as bash does (D103).
func TestChangeHistoryAtThePrompt(t *testing.T) {
	f := newFakeTerminal()
	p := newHostSession(t, f, WithHistoryDuplicates(true), WithHistoryControl(0))
	p.AddHistory("echo one")
	p.AddHistory("echo two")
	if line := readWithWork(t, p, f, p.RemoveLastHistory, "", "", "\x1b[A\r"); line != "echo one" {
		t.Errorf("Up after the newest entry went gave %q, want %q", line, "echo one")
	}
	if line := readWithWork(t, p, f, p.ClearHistory, "", "", "\x1b[Ax\r"); line != "x" {
		t.Errorf("Up after the history was cleared gave %q, want %q", line, "x")
	}
	if got, want := oldestFirst(p), []string{"x"}; !slices.Equal(got, want) {
		t.Errorf("the history holds %q, oldest first, want %q", got, want)
	}

	// LoadHistory reads the file in place of what is held, and Up finds
	// its newest entry.
	name := filepath.Join(t.TempDir(), "history")
	w := newHistoryPrompt(t, WithHistoryFile(name))
	w.AddHistory("from the file")
	if err := w.SaveHistory(); err != nil {
		t.Fatal(err)
	}
	p.SetHistoryFile(name)
	load := func() {
		if err := p.LoadHistory(); err != nil {
			t.Error(err)
		}
	}
	if line := readWithWork(t, p, f, load, "", "", "\x1b[A\r"); line != "from the file" {
		t.Errorf("Up after the file was read gave %q, want %q", line, "from the file")
	}
}

// TestWakeInAKeySequence checks that a wake from RunAtPrompt, while the
// decoder waits until the rest of a key sequence comes, runs what it asked
// for, and that the wait goes on, and that a wake ends a wait with a time
// as though it ran out. bash 5.3.20 ran under a pseudo-terminal on
// 2026-11-30 with trap 'echo TRAP' WINCH. SIGWINCH came 200 ms after ESC [,
// and a second before D, and the same after Esc and before f in emacs mode.
// bash wrote TRAP during the wait, and then read Left, and M-f. In vi insert
// mode with "\ex" bound, SIGWINCH 100 ms after Esc, and x 150 ms after that,
// ran Esc and then x, where x alone 250 ms after Esc ran "\ex". In emacs
// mode with "\C-t" and "\C-tq" bound, SIGWINCH 200 ms after \C-t, and q 100
// ms after that, ran "\C-t" and typed q, where q alone 300 ms after \C-t ran
// "\C-tq".
func TestWakeInAKeySequence(t *testing.T) {
	for _, tc := range []struct {
		name               string
		opts               []Option
		before, mid, after string
		want               string
	}{
		{"the rest of ESC [ D", nil, "ab", "\x1b[", "DX\r", "aXb"},
		{"Esc and f in emacs mode", nil, "ab cd", "\x01\x1b", "fX\r", "abX cd"},
		{"Esc in vi insert mode", []Option{WithViMode(true), WithInputrcLines([]string{"set keymap vi-insert", `"\ex": "EX"`})},
			"ab", "\x1b", "x\r", "a"},
		{"a bound key that could go on", []Option{WithInputrcLines([]string{`"\C-t": "T1"`, `"\C-tq": "T2"`})},
			"", "\x14", "q\r", "T1q"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeTerminal()
			p := newHostSession(t, f, tc.opts...)
			if line := readWithWork(t, p, f, func() {}, tc.before, tc.mid, tc.after); line != tc.want {
				t.Errorf("the line is %q, want %q", line, tc.want)
			}
		})
	}
}

// TestRunAtPromptEndsTheLineInAKeySequence checks that an error from what
// RunAtPrompt runs, while the decoder waits until the rest of a key
// sequence comes, gives the line up, as it does between keys (D94).
func TestRunAtPromptEndsTheLineInAKeySequence(t *testing.T) {
	f := newFakeTerminal()
	p := newHostSession(t, f)
	done := make(chan error, 1)
	go func() {
		_, err := p.ReadLine("$ ")
		done <- err
	}()
	f.typed(t, "ab")
	f.typed(t, "\x1b[")
	time.Sleep(50 * time.Millisecond)
	p.RunAtPrompt(writeAtPrompt("bye\n", errTrapExit))
	select {
	case err := <-done:
		if !errors.Is(err, errTrapExit) {
			t.Errorf("ReadLine gave %v, want the error of the function", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the error did not end the line while the rest of the sequence was awaited")
	}
}

// TestResizeInAKeySequence checks that a change of size, while the decoder
// waits until the rest of a key sequence comes, is drawn, and that the wait
// goes on, as SIGWINCH in TestWakeInAKeySequence.
func TestResizeInAKeySequence(t *testing.T) {
	f := newFakeTerminal()
	p := newHostSession(t, f)
	done := make(chan string, 1)
	go func() {
		line, _ := p.ReadLine("$ ")
		done <- line
	}()
	f.typed(t, "ab")
	f.typed(t, "\x1b[")
	drawn := len(f.output())
	f.mu.Lock()
	f.cols, f.rows = 40, 10
	f.mu.Unlock()
	f.resized <- struct{}{}
	// The resize is drawn while the wait goes on.
	deadline := time.Now().Add(5 * time.Second)
	for len(f.output()) == drawn {
		if time.Now().After(deadline) {
			t.Fatal("nothing was drawn after the size changed")
		}
		time.Sleep(10 * time.Millisecond)
	}
	f.typed(t, "DX\r")
	select {
	case line := <-done:
		if line != "aXb" {
			t.Errorf("the line is %q, want %q", line, "aXb")
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("the line never came back, and the terminal got %q", f.output())
	}
}

// readWithWork reads a line from p while before is typed on f, and then mid,
// runs work through RunAtPrompt while the line waits, types after, and
// returns the line. The line shows before, which holds no control key.
func readWithWork(t *testing.T, p *Prompt, f *fakeTerminal, work func(), before, mid, after string) string {
	t.Helper()
	done := make(chan string, 1)
	go func() {
		line, _ := p.ReadLine("$ ")
		done <- line
	}()
	f.typed(t, before)
	// The work runs while the line waits, once the line shows what was
	// typed, and not before the line starts.
	shown := strings.TrimRight("$ > "+before, " ")
	deadline := time.Now().Add(5 * time.Second)
	for screen := screenOf(f.output(), 80); len(screen) == 0 || screen[len(screen)-1] != shown; screen = screenOf(f.output(), 80) {
		if time.Now().After(deadline) {
			t.Fatalf("the line does not show %q:\n%q", before, screen)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if mid != "" {
		f.typed(t, mid)
		time.Sleep(50 * time.Millisecond)
	}
	ran := make(chan struct{})
	p.RunAtPrompt(func(io.Writer) error {
		work()
		close(ran)
		return nil
	})
	select {
	case <-ran:
	case <-time.After(5 * time.Second):
		t.Fatal("the function of RunAtPrompt did not run while the line waited")
	}
	f.typed(t, after)
	select {
	case line := <-done:
		return line
	case <-time.After(5 * time.Second):
		t.Fatalf("the line never came back, and the terminal got %q", f.output())
	}
	return ""
}

// TestRunAtPromptBeforeTheLine checks that what RunAtPrompt asked for while
// no line was read runs before the next prompt is drawn (D87).
func TestRunAtPromptBeforeTheLine(t *testing.T) {
	f := newFakeTerminal()
	p := newHostSession(t, f)
	p.RunAtPrompt(writeAtPrompt("notice\n", nil))
	if line, err := readLineFrom(t, p, f, "x\r"); err != nil || line != "x" {
		t.Fatalf("the line is %q, %v, want %q", line, err, "x")
	}
	if screen := screenOf(f.output(), 80); len(screen) < 2 || screen[0] != "notice" || screen[1] != "$ > x" {
		t.Errorf("the terminal shows %q, want %q and then %q", screen, "notice", "$ > x")
	}
	// It ran before the prompt was drawn, not over a prompt drawn first.
	if out := f.output(); strings.Index(out, "notice") > strings.Index(out, "$ ") {
		t.Errorf("the prompt was drawn before the notice:\n%q", out)
	}
}

// writeAtPrompt returns a function for RunAtPrompt that writes text and
// then returns end, which ends the line when it is not nil.
func writeAtPrompt(text string, end error) func(io.Writer) error {
	return func(w io.Writer) error {
		if _, err := io.WriteString(w, text); err != nil {
			return fmt.Errorf("writing at the prompt: %w", err)
		}
		return end
	}
}

// errTrapExit stands for a trap that calls exit.
const errTrapExit Error = "trap exit"

// TestRunAtPromptCanEndTheLine checks that an error from what RunAtPrompt
// runs gives up the line and that ReadLine returns it, with raw mode ended,
// as a trap that calls exit ends bash's line. What else was asked for waits
// for the next line (D94).
func TestRunAtPromptCanEndTheLine(t *testing.T) {
	f := newFakeTerminal()
	p := newHostSession(t, f)
	done := make(chan error, 1)
	go func() {
		_, err := p.ReadLine("$ ")
		done <- err
	}()
	f.typed(t, "ab")
	p.RunAtPrompt(writeAtPrompt("bye\n", errTrapExit))
	select {
	case err := <-done:
		if !errors.Is(err, errTrapExit) {
			t.Errorf("ReadLine gave %v, want the error of the function", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the error did not end the line")
	}
	f.mu.Lock()
	raw := append([]bool(nil), f.raw...)
	f.mu.Unlock()
	if len(raw) == 0 || raw[len(raw)-1] {
		t.Errorf("raw mode went %v, want it to end off", raw)
	}
	if screen := screenOf(f.output(), 80); len(screen) == 0 || screen[0] != "bye" || slices.Contains(screen, "$ > ab") {
		t.Errorf("the terminal shows %q, want %q and no line drawn again", screen, "bye")
	}

	// Before a line: the error ends it before the prompt, and the function
	// after it runs at the next line.
	g := newFakeTerminal()
	q := newHostSession(t, g)
	q.RunAtPrompt(writeAtPrompt("first\n", errTrapExit))
	q.RunAtPrompt(writeAtPrompt("second\n", nil))
	ended := make(chan error, 1)
	go func() {
		_, err := q.ReadLine("$ ")
		ended <- err
	}()
	select {
	case err := <-ended:
		if !errors.Is(err, errTrapExit) {
			t.Errorf("ReadLine gave %v, want the error of the function", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the error did not end the line before its prompt")
	}
	if strings.Contains(g.output(), "$ ") || strings.Contains(g.output(), "second") {
		t.Errorf("the prompt or the next function came after the error:\n%q", g.output())
	}
	if line, err := readLineFrom(t, q, g, "x\r"); err != nil || line != "x" {
		t.Fatalf("the next line is %q, %v, want %q", line, err, "x")
	}
	if !strings.Contains(g.output(), "second") {
		t.Errorf("the function after the error did not run at the next line:\n%q", g.output())
	}

	// With no terminal, the error comes back from the plain read.
	r, err := New(WithStdin(strings.NewReader("typed\n")), WithStdout(io.Discard))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	r.RunAtPrompt(writeAtPrompt("", errTrapExit))
	if _, err := r.ReadLine(""); !errors.Is(err, errTrapExit) {
		t.Errorf("the plain read gave %v, want the error of the function", err)
	}
}

// TestWithRowPromptReachesTheRows checks that the option reaches a Session,
// and that the rows of a line that ends keep their prompts (D96).
func TestWithRowPromptReachesTheRows(t *testing.T) {
	t.Parallel()
	f := newFakeTerminal()
	// prefix is read by the Session's goroutine only while a line is read,
	// and set here only between lines.
	prefix := ""
	s := newHostSession(t, f,
		WithPrompt("=> ", "-> "),
		WithContinue(func(text string) bool { return !strings.HasSuffix(text, ";") }),
		WithRowPrompt(func(before string) string { return prefix + psqlRowPrompt(before) }))
	line, err := readLineFrom(t, s, f, "select 'a\r", "b\r", "c';\r")
	if err != nil || line != "select 'a\nb\nc';" {
		t.Fatalf("ReadLine gave %q, %v", line, err)
	}
	screen := screenOf(f.output(), 80)
	want := []string{"$ => select 'a", " 2'> b", " 3'> c';"}
	if len(screen) < 3 || !slices.Equal(screen[:3], want) {
		t.Errorf("the rows are %q, want %q", screen, want)
	}

	// The program changes its prompt between lines, and starts the next
	// line with the same text, which must ask for the prompts again.
	prefix = "~"
	before := len(f.output())
	done := make(chan error, 1)
	go func() {
		_, err := s.ReadLineWith("$ ", "select 'a\nb\nc';")
		done <- err
	}()
	f.typed(t, "\r")
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the second ReadLine did not return")
	}
	screen = screenOf(f.output()[before:], 80)
	want = []string{"$ => select 'a", "~2'> b", "~3'> c';"}
	if len(screen) < 3 || !slices.Equal(screen[:3], want) {
		t.Errorf("after the prompt changed the rows are %q, want %q", screen, want)
	}
}

// readLinePaced reads one line from s while the keys are typed on f, each
// part as one read after its wait.
func readLinePaced(t *testing.T, s *Prompt, f *fakeTerminal, parts ...pacedKey) (string, error) {
	t.Helper()
	type result struct {
		line string
		err  error
	}
	done := make(chan result, 1)
	go func() {
		line, err := s.ReadLine("$ ")
		done <- result{line, err}
	}()
	for _, p := range parts {
		time.Sleep(p.after)
		if _, err := io.WriteString(f.keys, p.keys); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case r := <-done:
		return r.line, r.err
	case <-time.After(5 * time.Second):
		t.Fatalf("the line never came back, and the terminal got %q", f.output())
	}
	return "", nil
}

// TestWithTerminalWaitsForTheRestOfASequence checks that a Session on a
// Terminal reads the Delete key with its bytes 30 ms apart as Delete, as
// readline does, which usql found it did not (D98, backlog 81).
func TestWithTerminalWaitsForTheRestOfASequence(t *testing.T) {
	f := newFakeTerminal()
	p := newHostSession(t, f)
	const ms = time.Millisecond
	line, err := readLinePaced(t, p, f,
		pacedKey{0, "select abc def\x02\x02\x02\x1b"},
		pacedKey{30 * ms, "["}, pacedKey{30 * ms, "3"}, pacedKey{30 * ms, "~"}, pacedKey{30 * ms, "\r"})
	if err != nil || line != "select abc ef" {
		t.Errorf("the line is %q, %v, want %q", line, err, "select abc ef")
	}
}

// TestKeyseqTimeoutCanBeSet checks that keyseq-timeout from an inputrc file,
// from SetVariable and from ParseAndBind changes how long a sequence that is
// bound and could go on waits, on a Session with a Terminal, and that
// Variables and dump-variables show the wait in use (D98, backlog 68). The
// values are read as bash 5.3's bind -v printed them: 0 for abc, and 250 for
// 250x.
func TestKeyseqTimeoutCanBeSet(t *testing.T) {
	const ms = time.Millisecond
	binds := `"\C-t": "XX"` + "\n" + `"\C-tq": "QQ"` + "\n" + `"\C-xv": dump-variables` + "\n"
	for _, test := range []struct {
		name string
		rc   string // what the inputrc file sets
		set  func(p *Prompt) error
		gap  time.Duration
		want string
		vars string // what Variables and dump-variables show
	}{
		{"the default waits 500 ms", "", nil, 300 * ms, "aQQ", "500"},
		{"an inputrc file", "set keyseq-timeout 100\n", nil, 300 * ms, "aXXq", "100"},
		{"an inputrc file with 250x", "set keyseq-timeout 250x\n", nil, 300 * ms, "aXXq", "250"},
		{"SetVariable", "", func(p *Prompt) error { return p.SetVariable("keyseq-timeout", "100") }, 300 * ms, "aXXq", "100"},
		{"SetVariable with abc waits for a key", "", func(p *Prompt) error {
			return p.SetVariable("keyseq-timeout", "abc")
		}, 700 * ms, "aQQ", "0"},
		{"ParseAndBind", "", func(p *Prompt) error { return p.ParseAndBind("set keyseq-timeout 100") }, 300 * ms, "aXXq", "100"},
	} {
		t.Run(test.name, func(t *testing.T) {
			rc := filepath.Join(t.TempDir(), "inputrc")
			if err := os.WriteFile(rc, []byte(binds+test.rc), 0o600); err != nil {
				t.Fatal(err)
			}
			f := newFakeTerminal()
			p := newHostSession(t, f, WithInputrcFile(rc))
			if test.set != nil {
				if err := test.set(p); err != nil {
					t.Fatal(err)
				}
			}
			if got := p.Variables()["keyseq-timeout"]; got != test.vars {
				t.Errorf("Variables gives keyseq-timeout %q, want %q", got, test.vars)
			}
			line, err := readLinePaced(t, p, f,
				pacedKey{0, "\x18v"}, pacedKey{50 * ms, "a\x14"}, pacedKey{test.gap, "q"}, pacedKey{50 * ms, "\r"})
			if err != nil || line != test.want {
				t.Errorf("the line is %q, %v, want %q", line, err, test.want)
			}
			if want := "keyseq-timeout is set to `" + test.vars + "'"; !strings.Contains(f.output(), want) {
				t.Errorf("dump-variables did not print %q:\n%q", want, f.output())
			}
		})
	}
}

// rowPromptOpts gives the rows after the first a prompt of 23 columns, and
// breaks the line after "a".
func rowPromptOpts() []Option {
	return []Option{
		WithRowPrompt(func(string) string { return strings.Repeat("Q", 21) + "> " }),
		WithContinue(func(text string) bool { return text == "a" }),
	}
}

// TestAResizeMeasuresTheRowsAsTheyWereDrawn checks that a resize finds the
// first row of the line where the last draw left it, so that the draw after
// it starts there and no row of the old draw stays on the screen. Each row
// that rline drew spills over the rows of the new width on its own, as a
// terminal that reflows its rows shows it, and the rows that a prompt wider
// than the terminal wrapped onto spill with the first row of the text. The
// line is drawn at 20 columns and the terminal goes to 10 (items 84, 89 and 122
// of docs/BACKLOG.md).
func TestAResizeMeasuresTheRowsAsTheyWereDrawn(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, prompt, keys string
		opts               []Option
		up                 int
	}{
		// In readline's layout "$> " and 17 characters fill the first row,
		// 20 fill the second, and the cursor waits on a third (D91). Each
		// full row takes two rows of 10 columns, so the cursor is 4 rows
		// below the first.
		{"readline's layout", "$", strings.Repeat("a", 37), []Option{WithWrapMark(false)}, 4},
		// The prompt is 26 columns, and fills one row on its own. With
		// "abc" after it, the prompt and the text are 29 columns of one
		// row as the terminal wrapped them, which take 3 rows of 10.
		{"a wide prompt in readline's layout", strings.Repeat("p", 24), "abc", []Option{WithWrapMark(false)}, 2},
		{"a wide prompt with the wrap mark", strings.Repeat("p", 24), "abc", nil, 2},
		// The prompt of the second row is 23 columns, and fills one row on
		// its own. With "b" after it, it is 24 columns of one row as the
		// terminal wrapped them, which take 3 rows of 10 below the row of
		// "$> a" (backlog item 122).
		{"a wide row prompt in readline's layout", "$", "a\rb", append(rowPromptOpts(), WithWrapMark(false)), 3},
		{"a wide row prompt with the wrap mark", "$", "a\rb", rowPromptOpts(), 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newFakeTerminal()
			f.cols = 20
			p := newHostSession(t, f, tc.opts...)
			done := make(chan struct{})
			go func() {
				defer close(done)
				_, _ = p.ReadLine(tc.prompt)
			}()
			f.typed(t, tc.keys)
			drawn := len(f.output())
			f.mu.Lock()
			f.cols = 10
			f.mu.Unlock()
			f.resized <- struct{}{}
			deadline := time.Now().Add(5 * time.Second)
			for len(f.output()) == drawn {
				if time.Now().After(deadline) {
					t.Fatal("nothing was drawn after the size changed")
				}
				time.Sleep(10 * time.Millisecond)
			}
			time.Sleep(20 * time.Millisecond)
			after := f.output()[drawn:]
			want := fmt.Sprintf("\r\x1b[%dA", tc.up)
			if !strings.HasPrefix(after, want) {
				t.Errorf("the draw after the resize starts with %q, want it to go up %d rows with %q", after, tc.up, want)
			}
			f.typed(t, "\r")
			<-done
		})
	}
}

// reflowTerminal is a fakeTerminal that says whether it reflows the row of
// the cursor when its width changes.
type reflowTerminal struct {
	*fakeTerminal

	reflows bool
}

func (r reflowTerminal) Reflows() bool { return r.reflows }

// TestAResizeFindsTheLineWhereTheTerminalLeftIt checks that a Terminal that
// does not reflow, as xterm.js 6.0.0 does not, gets the line drawn again from
// the first row that the last draw used, as bash 5.3 draws it, and that a
// Terminal that reflows, or does not say, gets it drawn from the first row of
// the rows as they reflowed (D155).
//
// The line is "$ " and the letters, at 40 columns, and the terminal goes to
// 20. The first two cases were measured on 2026-12-04, as D155 records.
// xterm.js 6.0.0 cut the row at column 20 and kept the cursor on it, and
// bash was right there, where rline went up one row. In native Ghostty the
// row reflowed onto two rows, with the cursor on the second, and rline was
// right to go up one row. bash 5.3.20 under a pseudo-terminal gave the up of
// the third and the fourth case on 2026-12-04: it cleared the rows of the
// last draw from the last one up, and drew from the first.
func TestAResizeFindsTheLineWhereTheTerminalLeftIt(t *testing.T) {
	t.Parallel()
	letters := "abcdefghijklmnopqrstuvwxyz0123"
	for _, tc := range []struct {
		name string
		keys string
		// up is how many rows the draw goes up when the terminal does not
		// reflow, and upReflow when it does.
		up, upReflow int
	}{
		// 32 columns, one row. Reflowed, the cursor is on the second row.
		{"the cursor after the end", letters, 0, 1},
		// The cursor is on the x, in column 25, which reflows onto the
		// second row.
		{"the cursor on the x", letters + strings.Repeat("\x1b[D", 7), 0, 1},
		// 52 columns, two rows, the cursor in column 12 of the second.
		// Reflowed, the first row takes two rows of 20, and the cursor is
		// on the third.
		{"two rows, the cursor after the end", letters + "ABCDEFGHIJKLMNOPQRST", 1, 2},
		// 92 columns, three rows, the cursor in column 7 of the second.
		// Reflowed, the first row takes two rows, and the cursor is on the
		// third.
		{"three rows, the cursor on the second", letters + "ABCDEFGHIJKLMNOPQRST" + letters + "ZYXWVUTSRQ" +
			"\x01" + strings.Repeat("\x1b[C", 45), 1, 2},
	} {
		for _, term := range []struct {
			name string
			wrap func(*fakeTerminal) Terminal
			// reflows says whether the terminal reflows its rows.
			reflows bool
		}{
			{"Reflows false", func(f *fakeTerminal) Terminal { return reflowTerminal{f, false} }, false},
			{"Reflows true", func(f *fakeTerminal) Terminal { return reflowTerminal{f, true} }, true},
			{"no Reflows", func(f *fakeTerminal) Terminal { return f }, true},
		} {
			t.Run(tc.name+", "+term.name, func(t *testing.T) {
				t.Parallel()
				f := newFakeTerminal()
				f.cols, f.rows = 40, 10
				p, err := New(WithTerminal(term.wrap(f)), WithPrompt("$ ", "> "), WithWrapMark(false),
					WithMultilineIndent(false), WithHints(false), WithInlineHelp(false))
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					_ = f.keys.Close()
					_ = p.Close()
				})
				done := make(chan struct{})
				go func() {
					defer close(done)
					_, _ = p.ReadLine("")
				}()
				f.typed(t, tc.keys)
				drawn := len(f.settled(t))
				f.mu.Lock()
				f.cols = 20
				f.mu.Unlock()
				f.resized <- struct{}{}
				deadline := time.Now().Add(5 * time.Second)
				for len(f.output()) == drawn {
					if time.Now().After(deadline) {
						t.Fatal("nothing was drawn after the size changed")
					}
					time.Sleep(10 * time.Millisecond)
				}
				after := f.settled(t)[drawn:]
				up := tc.up
				if term.reflows {
					up = tc.upReflow
				}
				if got := rowsUp(after); got != up {
					t.Errorf("the draw after the resize goes up %d rows, want %d. It is %q", got, up, after)
				}
				// The first row of the draw is as wide as the new width.
				first, _, _ := strings.Cut(strings.TrimPrefix(stripEscapes(after), "\r"), "\r\n")
				if want := "$ " + letters[:18]; first != want {
					t.Errorf("the first row of the draw after the resize is %q, want %q", first, want)
				}
				f.typed(t, "\r")
				<-done
			})
		}
	}
}

// TestAResizeKeepsTheCompletionHint checks that Right takes a completion hint
// after the terminal changed its size. The draw after the resize shows the
// hint, so Right has to take it.
func TestAResizeKeepsTheCompletionHint(t *testing.T) {
	t.Parallel()
	f := newFakeTerminal()
	p, err := New(WithTerminal(f), WithPrompt("$ ", "> "), WithCompleter(manyWords("connect", "describe")),
		WithHints(true), WithHintDelay(0))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = f.keys.Close()
		_ = p.Close()
	})
	done := make(chan string, 1)
	go func() {
		line, _ := p.ReadLine("")
		done <- line
	}()
	f.typed(t, "con")
	drawn := len(f.settled(t))
	f.mu.Lock()
	f.cols = 40
	f.mu.Unlock()
	f.resized <- struct{}{}
	deadline := time.Now().Add(5 * time.Second)
	for len(f.output()) == drawn {
		if time.Now().After(deadline) {
			t.Fatal("nothing was drawn after the size changed")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if after := stripEscapes(f.settled(t)[drawn:]); !strings.Contains(after, "connect") {
		t.Errorf("the draw after the resize is %q, want the hint in it", after)
	}
	f.typed(t, "\x1b[C", "\r")
	if line := <-done; line != "connect" {
		t.Errorf("the line is %q, want connect", line)
	}
}

// TestAWakeDoesNotChangeWhatIsRead checks a password and a paste on a
// Terminal while the wait for the next byte ends with no byte, at RunAtPrompt
// and at a change of size. A password got a zero byte for each such wait, and
// a paste ended there, so that the rest of it was read as keys.
func TestAWakeDoesNotChangeWhatIsRead(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name          string
		read          func(p *Prompt) (string, error)
		before, after string
		want          string
	}{
		{"a password", func(p *Prompt) (string, error) { return p.Password("password: ") }, "sec", "ret\r", "secret"},
		{"a paste", func(p *Prompt) (string, error) { return p.ReadLine("") }, "\x1b[200~ab", "\ncd\x1b[201~\r", "ab\ncd"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newFakeTerminal()
			p, err := New(WithTerminal(f), WithPrompt("$ ", "> "))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				_ = f.keys.Close()
				_ = p.Close()
			})
			type result struct {
				text string
				err  error
			}
			done := make(chan result, 1)
			go func() {
				s, err := tc.read(p)
				done <- result{s, err}
			}()
			f.typed(t, tc.before)
			f.settled(t)
			p.RunAtPrompt(func(io.Writer) error { return nil })
			time.Sleep(50 * time.Millisecond)
			f.mu.Lock()
			f.cols = 60
			f.mu.Unlock()
			f.resized <- struct{}{}
			time.Sleep(50 * time.Millisecond)
			f.typed(t, tc.after)
			select {
			case r := <-done:
				if r.err != nil || r.text != tc.want {
					t.Errorf("the read gave %q, %v, want %q", r.text, r.err, tc.want)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("the read did not return")
			}
		})
	}
}

// rowsUp returns how many rows a draw goes up after the carriage return that
// starts it, or -1 when it does not start with one.
func rowsUp(draw string) int {
	rest, ok := strings.CutPrefix(draw, "\r")
	if !ok {
		return -1
	}
	var n int
	if _, err := fmt.Sscanf(rest, "\x1b[%dA", &n); err != nil {
		return 0
	}
	return n
}

// summingTerminal is a fakeTerminal that says whether it gives a grapheme
// cluster the sum of the widths of its code points.
type summingTerminal struct {
	*fakeTerminal

	sums bool
}

func (s summingTerminal) SumsCodePoints() bool { return s.sums }

// clusterSample is a character of more than one code point, or a wide one,
// with the columns that a terminal gave it on 2026-12-04, as "Widths
// measured on 2026-12-04" in docs/PORT.md records them.
type clusterSample struct {
	name string
	text string
	// byCluster is what foot, kitty and Ghostty drew, which measure a
	// cluster as one character, and give U+2764 U+FE0F 2 columns, as
	// go-runewidth does since v0.0.32.
	// summed is what VTE drew, which adds the code points, and what bash
	// 5.3 counted.
	byCluster, summed int
}

// clusterSamples are the samples of D156, and a wide character.
var clusterSamples = []clusterSample{
	{"jamo LVT", "\u1100\u1161\u11a8", 2, 2},
	{"tag flag", "\U0001f3f4\U000e0067\U000e0062\U000e0065\U000e006e\U000e0067\U000e007f", 2, 2},
	{"RI flag", "\U0001f1ef\U0001f1f5", 2, 2},
	{"ZWJ family", "\U0001f468\u200d\U0001f469\u200d\U0001f467", 2, 6},
	{"skin tone", "\U0001f44d\U0001f3fd", 2, 4},
	{"VS16", "\u2764\ufe0f", 2, 1},
	{"combining", "e\u0301", 1, 1},
	{"wide", "\u6f22", 2, 2},
}

// cursorColumn returns the column that the cursor ends in when a terminal
// draws out, in a row of 80 columns. The terminal gives each sample the
// width that width returns, and every other code point 1 column. It reads
// a carriage return, a backspace, and the sequences that move the cursor
// left and right or to a column, and leaves out every other sequence.
func cursorColumn(out string, width func(clusterSample) int) int {
	col := 0
	for i := 0; i < len(out); {
		switch c := out[i]; {
		case c == '\r':
			col = 0
			i++
		case c == '\b':
			col = max(col-1, 0)
			i++
		case c == 0x1b && i+1 < len(out) && out[i+1] == '[':
			j := i + 2
			for j < len(out) && (out[j] < 0x40 || out[j] > 0x7e) {
				j++
			}
			if j >= len(out) {
				return col
			}
			n, err := strconv.Atoi(out[i+2 : j])
			if err != nil || n == 0 {
				n = 1
			}
			switch out[j] {
			case 'C':
				col = min(col+n, 79)
			case 'D':
				col = max(col-n, 0)
			case 'G':
				col = n - 1
			}
			i = j + 1
		case c == 0x1b:
			i += 2
		case c < ' ':
			i++
		default:
			found := false
			for _, s := range clusterSamples {
				if strings.HasPrefix(out[i:], s.text) {
					col += width(s)
					i += len(s.text)
					found = true
					break
				}
			}
			if !found {
				_, size := utf8.DecodeRuneInString(out[i:])
				col++
				i += size
			}
		}
	}
	return col
}

// TestAClusterIsOneCharacter checks that the cursor moves over a grapheme
// cluster, and Backspace and Delete take it, as one character, and that the
// cursor lands where the terminal drew it (D158). A Terminal that says
// SumsCodePoints gets the widths that bash 5.3 counts, and one that does not
// say, or says false, gets the widths of a terminal that measures each
// cluster. Each sample is typed between a and b, after the prompt "$ ".
//
// The columns of the terminal are those of WezTerm and VTE in "Widths
// measured on 2026-12-04" in docs/PORT.md. bash 5.3 steps over each sample
// in one step but the RI flag, the ZWJ family and the skin tone, where it
// steps over each wide code point (D156). The cases cluster-* of
// testdata/readline-emacs.txt record the others.
func TestAClusterIsOneCharacter(t *testing.T) {
	t.Parallel()
	for _, term := range []struct {
		name string
		wrap func(*fakeTerminal) Terminal
		sums bool
	}{
		{"SumsCodePoints true", func(f *fakeTerminal) Terminal { return summingTerminal{f, true} }, true},
		{"SumsCodePoints false", func(f *fakeTerminal) Terminal { return summingTerminal{f, false} }, false},
		{"no SumsCodePoints", func(f *fakeTerminal) Terminal { return f }, false},
	} {
		width := func(s clusterSample) int {
			if term.sums {
				return s.summed
			}
			return s.byCluster
		}
		for _, s := range clusterSamples {
			w := width(s)
			line := "a" + s.text + "b"
			for _, tc := range []struct {
				name string
				keys string
				col  int
				line string
			}{
				{"typed", "", 4 + w, line},
				{"C-a", kCtrlA, 2, line},
				{"C-e", kCtrlA + kCtrlE, 4 + w, line},
				{"C-b", kCtrlB + kCtrlB, 3, line},
				{"C-f", kCtrlA + kCtrlF + kCtrlF, 3 + w, line},
				{"Backspace", kCtrlB + kBackspace, 3, "ab"},
				{"Delete", kCtrlA + kCtrlF + kDel, 3, "ab"},
			} {
				t.Run(term.name+", "+s.name+", "+tc.name, func(t *testing.T) {
					t.Parallel()
					f := newFakeTerminal()
					p, err := New(WithTerminal(term.wrap(f)), WithPrompt("$ ", "> "), WithHints(false), WithInlineHelp(false))
					if err != nil {
						t.Fatal(err)
					}
					t.Cleanup(func() {
						_ = f.keys.Close()
						_ = p.Close()
					})
					type result struct {
						line string
						err  error
					}
					done := make(chan result, 1)
					go func() {
						got, err := p.ReadLine("")
						done <- result{got, err}
					}()
					f.typed(t, line)
					if tc.keys != "" {
						f.typed(t, tc.keys)
					}
					if got := cursorColumn(f.output(), width); got != tc.col {
						t.Errorf("the cursor is in column %d, want %d. The terminal got %q", got, tc.col, f.output())
					}
					f.typed(t, "\r")
					select {
					case r := <-done:
						if r.err != nil || r.line != tc.line {
							t.Errorf("the line is %q, %v, want %q", r.line, r.err, tc.line)
						}
					case <-time.After(5 * time.Second):
						t.Fatalf("the line never came back, and the terminal got %q", f.output())
					}
				})
			}
		}
	}
}

// TestBytesThatAreNotUTF8TakeAColumnEach checks that rline keeps every byte
// that is not part of a code point of UTF-8, gives each one column and puts
// the cursor where bash puts it (D156, D158, backlog item 178). The bytes
// ED A0 80 are the form of the UTF-16 surrogate half U+D800, which UTF-8
// does not allow. 80 is a continuation byte with no lead byte, and E2 is a
// lead byte that ASCII follows. ED 80 80 is U+D000, a character of UTF-8
// of 2 columns, which the decoder of keys reads as one key, as bash 5.3.20
// did on 2026-12-04 and 2026-12-06: M-3 and U+D000 put in U+D000 three
// times (backlog item 182).
//
// bash 5.3.20, with readline 8.3, read each line with "read -e" under a
// pseudo-terminal on this Linux host on 2026-12-04, in en_US.UTF-8 with no
// inputrc. It wrote each byte as it came, one column wide, and moved back
// over each column with a backspace. C-f and Delete took one byte. C-b and
// Backspace took the bytes back to the nearest lead byte, as D118 says, so
// one C-b went back over ED A0 80, 3 columns. The line held every byte that
// was typed. The cursor is checked before Z is typed, and the line after it,
// so that the line shows where the cursor was. The prompt "$ " takes 2
// columns.
func TestBytesThatAreNotUTF8TakeAColumnEach(t *testing.T) {
	t.Parallel()
	const (
		surrogate = "x\xed\xa0\x80y"
		lone      = "x\x80y"
		lead      = "x\xe2Ay"
		hangul    = "x\xed\x80\x80y"
	)
	for _, tc := range []struct {
		name  string
		typed string
		keys  string
		col   int
		line  string
	}{
		{"a surrogate half, typed", surrogate, "", 7, surrogate + "Z"},
		{"a surrogate half, C-b over y", surrogate, kCtrlB, 6, "x\xed\xa0\x80Zy"},
		{"a surrogate half, C-b over the half", surrogate, kCtrlB + kCtrlB, 3, "xZ\xed\xa0\x80y"},
		{"a surrogate half, C-b over x", surrogate, kCtrlB + kCtrlB + kCtrlB, 2, "Zx\xed\xa0\x80y"},
		{"a surrogate half, C-f over ED", surrogate, kCtrlA + kCtrlF + kCtrlF, 4, "x\xedZ\xa0\x80y"},
		{"a surrogate half, C-f over A0", surrogate, kCtrlA + kCtrlF + kCtrlF + kCtrlF, 5, "x\xed\xa0Z\x80y"},
		{"a surrogate half, C-f over 80", surrogate, kCtrlA + kCtrlF + kCtrlF + kCtrlF + kCtrlF, 6, "x\xed\xa0\x80Zy"},
		{"a surrogate half, C-e", surrogate, kCtrlA + kCtrlE, 7, surrogate + "Z"},
		{"a surrogate half, Backspace", "x\xed\xa0\x80", kBackspace, 3, "xZ"},
		{"a surrogate half, Delete", surrogate, kCtrlA + kCtrlF + kCtrlD, 3, "xZ\xa0\x80y"},
		{"a lone continuation byte, typed", lone, "", 5, lone + "Z"},
		{"a lone continuation byte, C-b", lone, kCtrlB + kCtrlB, 3, "xZ\x80y"},
		{"a lone continuation byte, C-f", lone, kCtrlA + kCtrlF + kCtrlF, 4, "x\x80Zy"},
		{"a lone continuation byte, Backspace", "x\x80", kBackspace, 3, "xZ"},
		{"a lead byte before ASCII, typed", lead, "", 6, lead + "Z"},
		{"a lead byte before ASCII, C-b over A", lead, kCtrlB + kCtrlB, 4, "x\xe2ZAy"},
		{"a lead byte before ASCII, C-b over E2", lead, kCtrlB + kCtrlB + kCtrlB, 3, "xZ\xe2Ay"},
		{"a lead byte before ASCII, C-f", lead, kCtrlA + kCtrlF + kCtrlF, 4, "x\xe2ZAy"},
		{"a lead byte before ASCII, Backspace", "x\xe2A", kBackspace + kBackspace, 3, "xZ"},
		{"U+D000, typed", hangul, "", 6, hangul + "Z"},
		{"U+D000, C-b", hangul, kCtrlB + kCtrlB, 3, "xZ\xed\x80\x80y"},
		{"U+D000, M-3", "x", "\x1b3\xed\x80\x80", 9, "x\xed\x80\x80\xed\x80\x80\xed\x80\x80Z"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newFakeTerminal()
			p, err := New(WithTerminal(f), WithPrompt("$ ", "> "), WithHints(false), WithInlineHelp(false))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				_ = f.keys.Close()
				_ = p.Close()
			})
			type result struct {
				line string
				err  error
			}
			done := make(chan result, 1)
			go func() {
				got, err := p.ReadLine("")
				done <- result{got, err}
			}()
			f.typed(t, tc.typed)
			if tc.keys != "" {
				f.typed(t, tc.keys)
			}
			// Each byte that is not UTF-8 is one column on this screen, as
			// bash counted it.
			if _, _, col := screenAtIn(f.output(), 80, true); col != tc.col {
				t.Errorf("the cursor is in column %d, want %d. The terminal got %q", col, tc.col, f.output())
			}
			f.typed(t, "Z\r")
			var r result
			select {
			case r = <-done:
			case <-time.After(5 * time.Second):
				t.Fatalf("the line never came back, and the terminal got %q", f.output())
			}
			if r.err != nil || r.line != tc.line {
				t.Fatalf("the line is %q, %v, want %q", r.line, r.err, tc.line)
			}
			if h := p.History(); len(h) == 0 || h[len(h)-1] != tc.line {
				t.Errorf("the history holds %q, want %q last", h, tc.line)
			}
			// A program that prints the line back, as _examples/bash does,
			// writes every byte of it.
			before := len(f.output())
			if _, err := io.WriteString(p, tc.line); err != nil {
				t.Fatal(err)
			}
			if got := f.output()[before:]; got != tc.line {
				t.Errorf("writing the line put %q on the terminal, want %q", got, tc.line)
			}
		})
	}
}
