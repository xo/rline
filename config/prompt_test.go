package config

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xo/rline"
	"github.com/xo/rline/ansi"
)

// keyTerminal is an rline.Terminal of the test. Each read gives the next
// part of what the user types, after a pause, so that an escape is a key of
// its own and not the start of a sequence. After the last part a read gives
// io.EOF. What rline writes is kept.
type keyTerminal struct {
	parts []string

	mu  sync.Mutex
	out bytes.Buffer
}

func (k *keyTerminal) Read(p []byte) (int, error) {
	if len(k.parts) == 0 {
		return 0, io.EOF
	}
	time.Sleep(20 * time.Millisecond)
	n := copy(p, k.parts[0])
	if k.parts[0] = k.parts[0][n:]; k.parts[0] == "" {
		k.parts = k.parts[1:]
	}
	return n, nil
}

func (k *keyTerminal) Write(p []byte) (int, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.out.Write(p) //nolint:wrapcheck // a Writer passes on what its buffer says
}

func (k *keyTerminal) Size() (int, int) { return 80, 24 }

// Palette says that the terminal shows every color, so that a color of a
// style reaches the output as it is written.
func (k *keyTerminal) Palette() ansi.Palette { return ansi.PaletteTrueColor }

func (k *keyTerminal) output() string {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.out.String()
}

// readAll builds a Prompt from the options of c on a terminal that types
// parts, defines the styles, and reads entries until the input ends. It
// returns the entries, the Prompt and what was drawn.
func readAll(t *testing.T, c Config, p Program, parts ...string) ([]string, *rline.Prompt, string) {
	t.Helper()
	r := Options(c, p)
	if len(r.Warnings) != 0 {
		t.Fatalf("warnings: %q", r.Warnings)
	}
	k := &keyTerminal{parts: parts}
	// The options of the program come first, and those of the config module
	// after them, as the documentation of Result.Options asks.
	pr, err := rline.New(append([]rline.Option{rline.WithTerminal(k), rline.WithPrompt("", "")}, r.Options...)...)
	if err != nil {
		t.Fatal(err)
	}
	if r.Styles != nil {
		r.Styles.Define(pr)
	}
	var entries []string
	done := make(chan error, 1)
	go func() {
		for {
			line, err := pr.ReadLine("> ")
			if err != nil {
				done <- err
				return
			}
			entries = append(entries, line)
		}
	}()
	select {
	case err := <-done:
		if !errors.Is(err, io.EOF) {
			t.Fatalf("ReadLine ended with %v, want io.EOF", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("ReadLine did not end when the input ended")
	}
	return entries, pr, k.output()
}

// TestOptionsReachAPromptThatReads builds a Prompt from Result.Options on a
// terminal of the test, types lines into it, and holds that each key of the
// two stanzas reaches the lines that the user types. The other tests of
// this package add to the history by hand, or ask the Prompt what it holds,
// and type nothing.
//
// The history that is wanted is what bash 5.3 kept with the same
// variables, run as bash --norc -i on 2026-11-30: HISTCONTROL=ignoreboth
// drops the line that starts with a space and the second "three", an
// earlier copy of a line stays, HISTIGNORE=ls drops ls, HISTSIZE=4 keeps
// the four newest, and
// HISTFILESIZE=1 leaves the newest in the file. Each key of the history
// stanza changes the history that is wanted, so a key that does not reach
// the Prompt fails the test.
func TestOptionsReachAPromptThatReads(t *testing.T) {
	t.Parallel()
	p := testProgram(t)
	p.Highlighter = func(s *Styles) rline.Highlighter {
		return rline.HighlighterFunc(func(l *rline.LineStyle) {
			l.Style(0, len(l.Text()), s.Name("keyword"))
		})
	}
	c := Default()
	c.History = History{
		File:     "~/history",
		Size:     "4",
		FileSize: "1",
		Control:  []string{"ignoreboth"},
		Ignore:   []string{"ls"},
	}
	c.Editor.Style = "test"
	c.Editor.Styles = map[string]string{"keyword": "#010203"}
	c.Editor.Bindings = []string{`"\C-o": "select 1"`}
	entries, pr, out := readAll(t, c, p,
		"zero\r", "one\r", "three\r", " two\r", "three\r", "ls\r", "one\r", "\x0f\r")

	if want := []string{"zero", "one", "three", " two", "three", "ls", "one", "select 1"}; !slices.Equal(entries, want) {
		t.Errorf("the entries are %q, want %q: editor.bindings did not bind ctrl+o", entries, want)
	}
	h := pr.History()
	slices.Reverse(h)
	if want := []string{"one", "three", "one", "select 1"}; !slices.Equal(h, want) {
		t.Errorf("the history is %q, oldest first, want %q", h, want)
	}
	// editor.styles wins over the style for keyword, and the highlighter of
	// the program draws the line in it.
	if !strings.Contains(out, "38;2;1;2;3") {
		t.Errorf("the line is not drawn in the color of editor.styles: %q", out)
	}
	if err := pr.Close(); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(p.Home, "history"))
	if err != nil {
		t.Fatalf("history.file: %v", err)
	}
	if want := "select 1\n"; string(b) != want {
		t.Errorf("the history file holds %q, want %q", b, want)
	}
}

// TestViReachesAPromptThatReads holds that editor.vi edits the typed line
// in vi mode, and that editor.color off draws no color at all.
func TestViReachesAPromptThatReads(t *testing.T) {
	t.Parallel()
	p := testProgram(t)
	c := Default()
	c.Editor.Vi = true
	c.Editor.Color = false
	// In vi mode, escape leaves insert mode, 0 goes to the start of the
	// line, and x deletes the character there.
	entries, pr, out := readAll(t, c, p, "abc", "\x1b", "0", "x", "\r")
	if want := []string{"bc"}; !slices.Equal(entries, want) {
		t.Errorf("the entries are %q, want %q", entries, want)
	}
	if strings.Contains(out, "\x1b[3") || strings.Contains(out, ";2;") {
		t.Errorf("editor.color off drew color: %q", out)
	}
	if err := pr.Close(); err != nil {
		t.Fatal(err)
	}
}
