package rline

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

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
