package rline

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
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
