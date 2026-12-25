package rline

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/xo/inputrc"
	"github.com/xo/terminfo"

	"github.com/xo/rline/ansi"
	"github.com/xo/rline/internal/capture"
	"github.com/xo/rline/internal/editor"
	"github.com/xo/rline/internal/readline"
	"github.com/xo/rline/internal/text"
	"github.com/xo/rline/key"
)

// --------------------------------------------------------------------------
// feed_test.go

// Driving the whole editor over a fixed set of keystrokes.
//
// The recorded corpora check that each function answers correctly, and the
// recorded sessions check that a program works, but neither checks the key
// dispatch: which key reaches which operation, and what the line looks like
// afterwards. That is the layer this file covers.
//
// The shape is taken from python-prompt-toolkit, whose tests/test_cli.py feeds
// a string of keys to the editor and asserts on the text and the cursor that
// come out. It is the only comparable project with a test suite worth copying:
// GNU readline has example programs rather than tests.

// The keys these tests send. A terminal sends these bytes, and the decoder
// turns them back into the keys they name.
const (
	kEnter     = "\r"
	kLinefeed  = "\n" // ctrl+J, which readline treats as Enter
	kTab       = "\t"
	kEsc       = "\x1b"
	kBackspace = "\x7f"
	kDel       = "\x1b[3~"
	kLeft      = "\x1b[D"
	kRight     = "\x1b[C"
	kUp        = "\x1b[A"
	kDown      = "\x1b[B"
	kHome      = "\x1b[H"
	kPageDown  = "\x1b[6~"
	kEnd       = "\x1b[F"
	kCtrlA     = "\x01"
	kCtrlB     = "\x02"
	kCtrlD     = "\x04"
	kCtrlE     = "\x05"
	kCtrlF     = "\x06"
	kCtrlK     = "\x0b"
	kCtrlT     = "\x14"
	kCtrlU     = "\x15"
	kCtrlW     = "\x17"
	kUndo      = "\x1f" // ctrl+_, which is undo
	kAltB      = "\x1bb"
	kAltD      = "\x1bd"
	kAltF      = "\x1bf"

	// kPause makes the reader answer nothing once, which is how a terminal
	// looks when the user stops typing.
	kPause = "\x00"
)

// feedKeys hands out a fixed set of keystrokes one byte at a time.
type feedKeys struct {
	keys  string
	pos   int
	spent bool

	// zeroIsKey sends a zero byte as the key ctrl+space, rather than as a
	// pause.
	zeroIsKey bool

	// pauses are the places in keys where the reader answers nothing once
	// before it goes on, as a pause in typing does.
	pauses map[int]bool

	// typeahead says the keys are all waiting at once, as a paste is. When
	// it is false, the user types one key at a time, so nothing is waiting
	// when the decoder asks, and the line is drawn after every key.
	typeahead bool

	// gaps are the places in keys where the user waits, and for how long,
	// after the byte before, in real time. A wait that ends sooner answers
	// nothing. last is when the byte before went out.
	gaps map[int]time.Duration
	last time.Time
}

// readByte satisfies byteReader.
//
// When the keys run out it gives one Ctrl-C, which ends the line. Without that
// a sequence that never finishes the line would hang the whole suite rather
// than failing, and the empty answer it produces instead is easy to read.
//
// A wait of zero is how the decoder asks whether more is waiting (D67). No
// test that uses this reader sets the wait for an escape to zero, so a wait
// of zero means that question and nothing else.
func (f *feedKeys) readByte(timeout time.Duration) (byte, bool) {
	if timeout == 0 && !f.typeahead {
		return 0, false
	}
	if f.pauses[f.pos] {
		// Nothing more arrives until the reader waits for it, so a look at
		// what waits finds nothing as often as it looks (D147).
		if timeout != 0 {
			delete(f.pauses, f.pos)
		}
		return 0, false
	}
	if d, ok := f.gaps[f.pos]; ok {
		if f.last.IsZero() {
			f.last = time.Now()
		}
		if left := d - time.Since(f.last); left > 0 {
			if timeout >= 0 && timeout < left {
				time.Sleep(timeout)
				return 0, false
			}
			time.Sleep(left)
		}
		delete(f.gaps, f.pos)
	}
	f.last = time.Now()
	if f.pos < len(f.keys) {
		c := f.keys[f.pos]
		f.pos++
		if c == 0 && !f.zeroIsKey {
			// A pause. Nothing arrives, which is what the decoder waits for.
			return 0, false
		}
		return c, true
	}
	if !f.spent {
		f.spent = true
		return 0x03, true
	}
	return 0, false
}

// feedOpts are the settings a test changes from the plain ones.
type feedOpts struct {
	// NotUTF8 says the terminal sends something other than UTF-8, so a byte
	// above 0x7f is kept as the byte it was rather than read as a character.
	NotUTF8 bool

	// CLocale says the locale is C or POSIX, where readline reads a byte
	// above 0x7f as a key with Meta (D112). It implies NotUTF8.
	CLocale bool

	// Inputrc holds lines of an inputrc file, applied before the keys.
	Inputrc []string

	// Completer offers completions, which the menu and the hints need.
	Completer Completer

	// Hints turns the inline suggestion back on.
	Hints bool

	// Highlighter marks up the line as it is typed. Supplying one is what
	// turns highlighting on; there is no separate switch.
	Highlighter Highlighter

	// Continue decides whether Enter finishes the line or starts another row
	// inside it, which is how a statement spans rows.
	Continue func(string) bool

	// ZeroIsKey sends a zero byte in the keys as ctrl+space, which readline
	// calls \C-@, rather than as a pause.
	ZeroIsKey bool

	// Pauses are the places in the keys where typing pauses, which ends the
	// wait of the decoder for the rest of an escape sequence.
	Pauses map[int]bool

	// Gaps are the places in the keys where the user waits, in real time,
	// before the byte there, as paced gives them.
	Gaps map[int]time.Duration

	// Out also gets what is written to the terminal, as it is written.
	Out io.Writer

	// CompletionMenu binds Tab to isocline's completion menu (D51), and
	// AutoTab completes again after the menu completes.
	CompletionMenu bool
	AutoTab        bool

	// Typeahead sends the keys all at once, as a paste without bracketed
	// paste arrives, rather than one at a time as a user types them.
	Typeahead bool
}

// feed runs the keys through a fresh editor and returns the line and where the
// cursor ended up.
//
// Highlighting, brace matching and hints are off, so that what comes back is
// the text and nothing about how it was drawn.
func feed(t *testing.T, keys string) (string, int) {
	t.Helper()
	text, cursor, _ := feedWith(t, keys, feedOpts{})
	return text, cursor
}

// feedWith runs the keys through an editor set up as the options say, and also
// returns the key that finished the line, which is what tells an ordinary
// finish from an interrupt or the end of the input.
func feedWith(t *testing.T, keys string, opt feedOpts) (string, int, key.Code) {
	t.Helper()
	text, cursor, ended, _ := feedSession(t, keys, opt)
	return text, cursor, ended
}

// feedSession is feedWith with what was written to the terminal as well,
// which is the only way to see something that is drawn but never reaches the
// line, such as the list of every completion.
func feedSession(t *testing.T, keys string, opt feedOpts) (string, int, key.Code, string) {
	t.Helper()
	ev, sink := feedEnv(t, keys, opt)
	e := &editor.Editor{Opts: ev.opts, TermW: 80, CurRows: 1}
	c := ev.runEditLoop(e)
	ev.term.flush()
	return e.Input.String(), e.Pos, c, sink.String()
}

// feedEnv builds an editor environment that reads the keys and writes to a
// buffer, which is what every test here drives.
func feedEnv(t *testing.T, keys string, opt feedOpts) (*env, *bytes.Buffer) {
	t.Helper()
	sink := &bytes.Buffer{}
	var out io.Writer = sink
	if opt.Out != nil {
		out = io.MultiWriter(sink, opt.Out)
	}
	tm := newTerm(out, termOptions{Sizer: fixedSize{cols: 80, rows: 24}})
	h := &history{}
	_ = h.loadFrom("", DefaultHistoryEntries)
	ev := &env{
		term:          tm,
		keys:          newDecoder(&feedKeys{keys: keys, zeroIsKey: opt.ZeroIsKey, pauses: opt.Pauses, typeahead: opt.Typeahead, gaps: opt.Gaps}),
		bb:            newBBCode(tm),
		history:       h,
		completions:   &completions{},
		promptMarker:  "> ",
		cpromptMarker: "> ",
		opts: editor.EditOptions{
			MatchPairs:   DefaultMatchPairs,
			AutoPairs:    DefaultAutoPairs,
			MultilineEOL: DefaultMultilineEOL,
			AutoPair:     true,
		},
		braceMatching:   false,
		hints:           false,
		inlineHelp:      true,
		multilineIndent: true,
		multiline:       true,
		completePreview: true,
	}
	if opt.NotUTF8 || opt.CLocale {
		ev.keys.isUTF8 = false
	}
	ev.keys.cLocale = opt.CLocale
	for _, line := range opt.Inputrc {
		if err := ev.parseAndBind(line); err != nil {
			t.Fatalf("%s: %v", line, err)
		}
	}
	if opt.Completer != nil {
		ev.completions.setCompleter(opt.Completer, nil)
	}
	if opt.Hints {
		ev.hints = true
		ev.hintDelay = 0
	}
	if opt.Highlighter != nil {
		ev.highlighter = opt.Highlighter
	}
	if opt.Continue != nil {
		ev.cont = opt.Continue
	}
	ev.completionMenu = opt.CompletionMenu
	ev.completeAutoTab = opt.AutoTab
	return ev, sink
}

// TestFeedEditing drives the editor over a set of keystrokes and checks the
// line and the cursor that come out.
func TestFeedEditing(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		keys   string
		want   string
		cursor int
	}{
		// Typing and taking back.
		{"plain text", "hello" + kEnter, "hello", 5},
		{"nothing typed", kEnter, "", 0},
		{"backspace takes off the last", "hello" + kBackspace + kEnter, "hell", 4},
		{"backspace at the start does nothing", kBackspace + "a" + kEnter, "a", 1},
		{"delete takes off the next", "hello" + kCtrlA + kDel + kEnter, "ello", 0},
		{"delete at the end does nothing", "hi" + kDel + kEnter, "hi", 2},

		// Moving about.
		{"left and right", "abc" + kLeft + kLeft + kRight + kEnter, "abc", 2},
		{"left at the start stops", "ab" + kCtrlA + kLeft + kEnter, "ab", 0},
		{"right at the end stops", "ab" + kRight + kEnter, "ab", 2},
		{"home and end", "abc" + kHome + kEnd + kEnter, "abc", 3},
		{"ctrl-a and ctrl-e", "abc" + kCtrlA + kCtrlE + kEnter, "abc", 3},
		{"ctrl-b and ctrl-f", "abc" + kCtrlB + kCtrlB + kCtrlF + kEnter, "abc", 2},
		{"typing in the middle", "abc" + kCtrlA + "X" + kEnter, "Xabc", 1},

		// Words, as readline moves over them: back to the start of a word,
		// and forward to its end.
		{"back a word", "one two" + kAltB + kEnter, "one two", 4},
		{"back two words", "one two" + kAltB + kAltB + kEnter, "one two", 0},
		{"forward a word", "one two" + kCtrlA + kAltF + kEnter, "one two", 3},
		{"delete the word before", "one two" + kCtrlW + kEnter, "one ", 4},
		{"delete the word after", "one two" + kCtrlA + kAltD + kEnter, " two", 0},

		// Esc is a prefix, as in readline: Esc and f is forward-word however
		// long the wait between them (D46).
		{"escape waits for the next key", "one two" + kCtrlA + kEsc + kPause + "f" + kEnter, "one two", 3},

		// Killing.
		{"kill to the end", "hello" + kCtrlA + kCtrlK + kEnter, "", 0},
		{"kill to the start", "hello" + kCtrlU + kEnter, "", 0},
		{"kill to the start from the middle", "hello" + kLeft + kLeft + kCtrlU + kEnter, "lo", 0},
		{"kill to the end from the middle", "hello" + kLeft + kLeft + kCtrlK + kEnter, "hel", 3},

		// Swapping. The cursor lands after the pair, as in readline.
		{"swap two characters", "ab" + kLeft + kCtrlT + kEnter, "ba", 2},
		{"swap at the start does nothing", "ab" + kCtrlA + kCtrlT + kEnter, "ab", 0},

		// Undo. readline takes back a run of typing as one change, and has
		// no redo.
		{"undo takes back the typing", "abc" + kUndo + kEnter, "", 0},
		{"undo takes back a kill", "abc" + kCtrlA + kCtrlK + kUndo + kEnter, "abc", 3},

		// Braces close themselves.
		{"an opening brace closes itself", "(" + kEnter, "()", 1},
		{"typing the closing brace steps over it", "()" + kEnter, "()", 2},
		{"a second opening brace closes itself too", "(" + kCtrlA + "(" + kEnter, "()()", 1},

		// Text outside ASCII.
		{"accented letters", "éàü" + kEnter, "éàü", 6},
		{"backspace takes off a whole character", "éà" + kBackspace + kEnter, "é", 2},
		{"left moves over a whole character", "éà" + kLeft + "X" + kEnter, "éXà", 3},
		{"wide characters", "日本" + kEnter, "日本", 6},
		{"backspace over a wide character", "日本" + kBackspace + kEnter, "日", 3},

		// The line continuation character.
		{"a trailing backslash starts another row", `a\` + kEnter + "b" + kEnter, "a\nb", 3},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			got, cursor := feed(t, test.keys)
			if got != test.want {
				t.Errorf("the line is %q, want %q", got, test.want)
			}
			if cursor != test.cursor {
				t.Errorf("the cursor is at %d, want %d", cursor, test.cursor)
			}
		})
	}
}

// TestRowsOfAStatement drives a statement over more than one row. The rows
// come from WithContinue, which readline does not have (D45), and readline's
// commands treat the rows as one line (D46).
func TestRowsOfAStatement(t *testing.T) {
	t.Parallel()
	unfinished := func(s string) bool { return !strings.HasSuffix(s, ";") }
	for _, test := range []struct {
		name   string
		keys   string
		want   string
		cursor int
	}{
		{"enter carries on until the statement ends", "a" + kEnter + "b;" + kEnter, "a\nb;", 4},
		{"ctrl-j carries on as enter does", "a" + kLinefeed + "b;" + kLinefeed, "a\nb;", 4},
		{"home goes to the start of the statement", "a" + kEnter + "b;" + kHome + "X" + kEnter, "Xa\nb;", 1},
		{"backspace joins the rows", "a" + kEnter + kBackspace + "b;" + kEnter, "ab;", 3},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			got, cursor, _ := feedWith(t, test.keys, feedOpts{Continue: unfinished})
			if got != test.want {
				t.Errorf("the line is %q, want %q", got, test.want)
			}
			if cursor != test.cursor {
				t.Errorf("the cursor is at %d, want %d", cursor, test.cursor)
			}
		})
	}
}

// --------------------------------------------------------------------------
// behaviour_test.go

// The behaviours jline3 tests that nothing here covered: how a line ends, what
// happens to input that is not UTF-8, and a completion list too long to show.
//
// Named after LineReaderInterruptTest, LineReaderEofTest, MultiByteCharTest,
// EncodingTest and TooManyCandidatesTest in
// reader/src/test/java/org/jline/reader/impl.

// TestHowALineEnds checks which key finishes a line and what is left in it.
//
// The key that finished it is what tells the caller apart: Enter hands the
// line back, Ctrl-D on an empty line says the input has ended, and Ctrl-C says
// the line was abandoned.
func TestHowALineEnds(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		keys    string
		want    string
		endedBy key.Code
	}{
		{"enter hands back what was typed", "abc" + kEnter, "abc", key.Enter},
		{"enter on an empty line hands back nothing", kEnter, "", key.Enter},

		// Ctrl-D ends the input, but only with nothing typed. Anywhere else it
		// is a delete, which is what every shell does.
		{"ctrl-d on an empty line ends the input", kCtrlD, "", key.CtrlD},
		{"ctrl-d with text deletes instead", "abc" + kCtrlA + kCtrlD + kEnter, "bc", key.Enter},
		{"ctrl-d at the end of text does nothing", "abc" + kCtrlD + kEnter, "abc", key.Enter},

		// Ctrl-C gives the line up and stops, whatever is in it. The text
		// stays in the editor, as it stays on the screen (D122), and
		// editLine gives none of it back.
		{"ctrl-c abandons an empty line", "\x03", "", key.CtrlC},
		{"ctrl-c abandons a line with text", "abc\x03", "abc", key.CtrlC},

		// Ctrl-G is readline's abort. It rings the bell and leaves the line
		// as it was (D45).
		{"ctrl-g leaves the line", "abc\x07" + kEnter, "abc", key.Enter},

		// Ctrl-J is accept-line in readline, as Enter is.
		{"ctrl-j hands back the line", "abc" + kLinefeed, "abc", key.Enter},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			got, _, endedBy := feedWith(t, test.keys, feedOpts{})
			if got != test.want {
				t.Errorf("the line is %q, want %q", got, test.want)
			}
			if endedBy != test.endedBy {
				t.Errorf("the line was ended by %#x, want %#x", endedBy, test.endedBy)
			}
		})
	}
}

// TestInputThatIsNotUTF8 checks that a byte the terminal sends which is not
// UTF-8 survives being edited and comes back as the byte it was.
//
// isocline reads such a byte as a code point in a private plane, and its
// encoder turns that code point back into the one byte, so the line holds the
// byte itself. Until now nothing exercised that through the editor, only the
// codec on its own.
//
// The line holds the same bytes whether or not the terminal was said to send
// UTF-8, because both paths reach the same encoder. What the setting decides
// is how the bytes arrive: as one code point each, or as characters.
func TestInputThatIsNotUTF8(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		keys   string
		want   string
		cursor int
	}{
		// Latin-1 for "é" and "ü", neither of which is UTF-8.
		{"one byte above ASCII", "\xe9" + kEnter, "\xe9", 1},
		{"several", "\xe9\xfc" + kEnter, "\xe9\xfc", 2},
		{"mixed with ASCII", "a\xe9b" + kEnter, "a\xe9b", 3},
		{"backspace takes off the whole byte", "a\xe9" + kBackspace + kEnter, "a", 1},
		{"the cursor steps over it", "a\xe9b" + kLeft + kLeft + "X" + kEnter, "aX\xe9b", 2},
		// readline's words are letters and digits, and a byte that is not
		// UTF-8 is neither, so the word before the cursor is the x.
		{"a word after them", "\xe9\xfc x" + kAltB + kEnter, "\xe9\xfc x", 3},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			got, cursor, _ := feedWith(t, test.keys, feedOpts{NotUTF8: true})
			if got != test.want {
				t.Errorf("the line holds %q, want %q", got, test.want)
			}
			if cursor != test.cursor {
				t.Errorf("the cursor is at %d, want %d", cursor, test.cursor)
			}
			// Handing the line to a terminal that does not read UTF-8 gives
			// back the bytes it sent.
			var b text.Buffer
			b.Replace(got)
			if decoded := string(b.DecodeFromLocale()); decoded != test.want {
				t.Errorf("the line came back as %q, want %q", decoded, test.want)
			}
		})
	}
}

// TestEachByteIsACharacterWithoutUTF8 checks that on a terminal that does
// not send UTF-8 each byte is one character, also two bytes that happen to
// form a character of UTF-8 (D111). The bytes C3 A9 are Latin-1 "Ã©", and
// UTF-8 for "é".
//
// isocline read them as one character, and gave back nothing for them. The
// expected values are what bash 5.3.20 did with readline 8.3 in the locale
// en_US.ISO-8859-1 under a pseudo-terminal on 2026-11-30, with no inputrc.
func TestEachByteIsACharacterWithoutUTF8(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name   string
		keys   string
		want   string
		cursor int
	}{
		{"left stops between the bytes", "\xc3\xa9" + kLeft + "X" + kEnter, "\xc3X\xa9", 2},
		{"right stops between the bytes", "\xc3\xa9" + kCtrlA + kRight + "X" + kEnter, "\xc3X\xa9", 2},
		{"backspace takes off one byte", "\xc3\xa9" + kBackspace + kEnter, "\xc3", 1},
		{"delete takes off one byte", "\xc3\xa9" + kCtrlA + kCtrlD + kEnter, "\xa9", 0},
		{"transpose swaps one byte", "\xc3\xa9b" + kLeft + kCtrlT + kEnter, "\xc3b\xa9", 3},
		// Every byte above 0x7f is a letter here, as é and ü were in
		// Latin-1.
		{"back a word stops in front of them", "x \xe9\xfc" + kAltB + "X" + kEnter, "x X\xe9\xfc", 3},
		{"forward a word goes past them", "x \xfc\xe9." + kCtrlA + kAltF + kAltF + "X" + kEnter, "x \xfc\xe9X.", 5},
		{"kill a word back takes them", "x \xe9\xfc" + kEsc + kBackspace + kEnter, "x ", 2},
		// readline left é as it was in Latin-1, and so does rline, which
		// cannot read the case of a byte.
		{"upcase leaves them", "ab\xe9" + kCtrlA + "\x1bu" + kEnter, "AB\xe9", 3},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			got, cursor, _ := feedWith(t, test.keys, feedOpts{NotUTF8: true})
			if got != test.want {
				t.Errorf("the line holds %q, want %q", got, test.want)
			}
			if cursor != test.cursor {
				t.Errorf("the cursor is at %d, want %d", cursor, test.cursor)
			}
		})
	}
}

// TestALineWithoutUTF8ComesBackAsTyped checks that ReadLine gives back the
// bytes that a terminal that does not send UTF-8 sent, as bash 5.3 did in
// Latin-1 (D111). isocline dropped C3 A9, which it read as one character
// that such a terminal cannot show.
func TestALineWithoutUTF8ComesBackAsTyped(t *testing.T) {
	t.Parallel()
	const typed = "\xc3\xa9 \x85\xe9"
	ev, _ := feedEnv(t, typed+kEnter, feedOpts{NotUTF8: true})
	line, ok, _ := ev.editLine("")
	if !ok || line != typed {
		t.Errorf("the line came back as %q, %v, want %q, true", line, ok, typed)
	}
}

// TestEachByteTakesOneColumnWithoutUTF8 checks the redraw on a terminal that
// does not send UTF-8: readline wrote each byte above 0x7f as the byte, one
// column wide, 0x85 too, which is a control character in Latin-1. bash 5.3
// wrote "a", 85, a backspace and "X" for the first case (D111).
func TestEachByteTakesOneColumnWithoutUTF8(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name           string
		output, prompt string
		keys           string
		want           string
		col            int
	}{
		{"a control character of Latin-1", "", "", "a\x85" + kLeft + "X", "> aX\u0085", 4},
		{"two bytes that look like UTF-8", "", "", "\xc3\xa9" + kLeft + "X", "> \u00c3X\u00a9", 4},
		// Text from the program is measured the same way: the two bytes of
		// UTF-8 for é take two columns on such a terminal (D111).
		{"a prompt in UTF-8", "", "\xc3\xa9", "ab" + kLeft, "\u00c3\u00a9> ab", 5},
		{"output in UTF-8", "\xc3\xa9", "", "ab" + kLeft, "\u00c3\u00a9> ab", 5},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			got, _ := byteScreenAfterKeys(t, test.output, test.prompt, test.keys, feedOpts{NotUTF8: true}, true)
			if len(got.rows) != 1 || got.rows[0] != test.want || got.col != test.col {
				t.Errorf("the screen shows %q with the cursor in column %d, want %q in column %d",
					got.rows, got.col, test.want, test.col)
			}
		})
	}
}

// byteScreenAfterKeys reads a line on a terminal 40 columns wide, set up as
// opt says, after the program wrote output, with prompt in front of the
// marker "> ". It returns what the screen shows when the keys ran out.
// oneByte reads the screen as Latin-1. It also returns what was written,
// in color when opt has a highlighter.
func byteScreenAfterKeys(t *testing.T, output, prompt, keys string, opt feedOpts, oneByte bool) (shownScreen, string) {
	t.Helper()
	ev, _ := feedEnv(t, "", opt)
	sink := &bytes.Buffer{}
	ev.term = newTerm(sink, termOptions{Sizer: fixedSize{cols: 40, rows: 24}, Color: opt.Highlighter != nil})
	ev.bb = newBBCode(ev.term)
	var out string
	src := &snapKeys{feedKeys: &feedKeys{keys: keys}}
	src.snap = func() {
		ev.term.flush()
		out = sink.String()
	}
	isUTF8, cLocale := ev.keys.isUTF8, ev.keys.cLocale
	ev.keys = newDecoder(src)
	ev.keys.isUTF8, ev.keys.cLocale = isUTF8, cLocale
	if output != "" {
		p := &Prompt{Session: &Session{env: ev}, markup: &MarkupWriter{env: ev}}
		if _, err := p.Write([]byte(output)); err != nil {
			t.Fatal(err)
		}
	}
	ev.editLine(prompt)
	if !src.snapped {
		t.Fatalf("the line ended before the keys %q ran out", keys)
	}
	rows, row, col := screenAtIn(out, 40, oneByte)
	for len(rows) > 0 && rows[len(rows)-1] == "" {
		rows = rows[:len(rows)-1]
	}
	return shownScreen{rows, row, col}, out
}

// TestTheCLocaleReadsMetaKeys checks what a byte above 0x7f does in the C
// and POSIX locales, and what convert-meta and output-meta change (D112).
// The expected values are what bash 5.3.20 did with readline 8.3 under a
// pseudo-terminal on 2026-11-30, with the inputrc lines of each case.
func TestTheCLocaleReadsMetaKeys(t *testing.T) {
	t.Parallel()
	const paste = "\x1b[200~"
	c := feedOpts{CLocale: true}
	convertOff := feedOpts{CLocale: true, Inputrc: []string{"set convert-meta off"}}
	utf8On := feedOpts{Inputrc: []string{"set convert-meta on"}}
	for _, test := range []struct {
		name   string
		opt    feedOpts
		keys   string
		want   string
		cursor int
	}{
		// E2 is b with the eighth bit, so it is M-b.
		{"a byte is a key with Meta", c, "one two\xe2X" + kEnter, "one Xtwo", 5},
		{"a key with Meta types nothing", c, "a\xc3\xa9" + kEnter, "a", 1},
		{"quoted-insert takes the byte", c, "a\x16\xe9" + kEnter, "a\xe9", 2},
		{"a paste keeps its bytes", c, "a" + paste + "\xe9\xfc" + pasteEnd + kEnter, "a\xe9\xfc", 3},
		// No byte above 0x7f is a letter in C.
		{"back a word passes the bytes", c, paste + "x \xe9\xfc" + pasteEnd + kAltB + "X" + kEnter, "Xx \xe9\xfc", 1},
		{"forward a word passes them", c, paste + "x \xe9\xfc" + pasteEnd + kCtrlA + kAltF + kAltF + "X" + kEnter, "x \xe9\xfcX", 5},
		{"with convert-meta off a byte is a character", convertOff, "\xc3\xa9" + kLeft + "X" + kEnter, "\xc3X\xa9", 2},
		{"with convert-meta off M-b is not typed", convertOff, "one two\xe2X" + kEnter, "one two\xe2X", 9},
		// convert-meta works on the bytes of UTF-8 as well.
		{"convert-meta on in UTF-8", utf8On, "a\xc3\xa9" + kEnter, "a", 1},
		{"M-b in UTF-8", utf8On, "one two\xe2X" + kEnter, "one Xtwo", 5},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			got, cursor, _ := feedWith(t, test.keys, test.opt)
			if got != test.want {
				t.Errorf("the line holds %q, want %q", got, test.want)
			}
			if cursor != test.cursor {
				t.Errorf("the cursor is at %d, want %d", cursor, test.cursor)
			}
		})
	}
}

// TestOutputMetaShowsBytesInOctal checks the redraw of a byte above 0x7f
// with output-meta off, which is its default in the C locale: a backslash
// and three octal digits, four columns wide (D112). bash 5.3 wrote "\\303"
// and "\\251" for C3 A9 in C with convert-meta off, and the byte itself with
// output-meta on. In UTF-8 it wrote a lone E9 in octal, and é as é.
func TestOutputMetaShowsBytesInOctal(t *testing.T) {
	t.Parallel()
	convertOff := feedOpts{CLocale: true, Inputrc: []string{"set convert-meta off"}}
	allOn := feedOpts{CLocale: true, Inputrc: []string{"set convert-meta off", "set output-meta on"}}
	utf8Off := feedOpts{Inputrc: []string{"set output-meta off"}}
	// A highlighter colors each of the four bytes as the byte they stand for.
	colored := convertOff
	colored.Highlighter = HighlighterFunc(func(ls *LineStyle) {
		ls.Style(0, len(ls.Text()), "red")
	})
	for _, test := range []struct {
		name    string
		opt     feedOpts
		oneByte bool
		keys    string
		want    string
		col     int
	}{
		{"in C", convertOff, true, "\xc3\xa9" + kCtrlA + kRight + "X", `> \303X\251`, 7},
		{"a control character of Latin-1", convertOff, true, "a\x85" + kLeft + "X", `> aX\205`, 4},
		{"highlighted", colored, true, "a\x85" + kLeft + "X", `> aX\205`, 4},
		{"with output-meta on", allOn, true, "\xc3\xa9" + kCtrlA + kRight + "X", "> \u00c3X\u00a9", 4},
		// Left moves back over all four columns, as bash moved back over
		// "\\205" in UTF-8.
		{"a lone byte in UTF-8", utf8Off, false, "a\xe9" + kLeft, `> a\351`, 3},
		{"a character in UTF-8", utf8Off, false, "a\xc3\xa9", "> aé", 4},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			got, raw := byteScreenAfterKeys(t, "", "", test.keys, test.opt, test.oneByte)
			if len(got.rows) != 1 || got.rows[0] != test.want || got.col != test.col {
				t.Errorf("the screen shows %q with the cursor in column %d, want %q in column %d",
					got.rows, got.col, test.want, test.col)
			}
			// Red is ESC [ 91 m on Linux and macOS, and ESC [ 38;5;196 m on
			// Windows, where the terminal of the test takes more colors.
			if test.opt.Highlighter != nil && !regexp.MustCompile(`\x1b\[[0-9;]*maX\\205\x1b\[39m`).MatchString(raw) {
				t.Errorf("the four bytes are not written in the color of X: %q", raw)
			}
		})
	}
}

// TestTheCursorFollowsTheTerminalAfterARawByte checks where the cursor ends
// on a terminal that reads UTF-8, in the C locale with the four meta
// variables of /etc/inputrc set. The two bytes of é go out as they are, and
// the terminal shows them in one column, where rline counts two. bash 5.3.20
// kept its cursor on the text in kitty, ghostty, wezterm, gnome-terminal,
// tmux and foot on 2026-12-02 (backlog item 112), because readline moves
// right by writing the text again (D137). The keys are those of the uitest
// session c-locale-meta.
func TestTheCursorFollowsTheTerminalAfterARawByte(t *testing.T) {
	t.Parallel()
	meta := feedOpts{CLocale: true, Inputrc: []string{
		"set meta-flag on", "set input-meta on", "set convert-meta off", "set output-meta on",
	}}
	// The text before the cursor is written again in the colors that the
	// highlighter gave it, so that the move changes nothing on the screen.
	colored := meta
	colored.Highlighter = HighlighterFunc(func(ls *LineStyle) {
		ls.Style(0, len(ls.Text()), "red")
	})
	for _, test := range []struct {
		name string
		opt  feedOpts
		keys string
		want string
		col  int
	}{
		{"after é", meta, "caf\xc3\xa9", "> café", 6},
		{"back a word", meta, "caf\xc3\xa9 ok" + kAltB, "> café ok", 7},
		{"back two words", meta, "caf\xc3\xa9 ok" + kAltB + kAltB, "> café ok", 2},
		{"to the end", meta, "caf\xc3\xa9 ok" + kAltB + kAltB + kCtrlE, "> café ok", 9},
		{"onto the space", meta, "caf\xc3\xa9 ok" + kAltB + kLeft, "> café ok", 6},
		{"highlighted", colored, "caf\xc3\xa9 ok" + kAltB, "> café ok", 7},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			got, raw := byteScreenAfterKeys(t, "", "", test.keys, test.opt, false)
			if len(got.rows) != 1 || got.rows[0] != test.want || got.col != test.col {
				t.Errorf("the screen shows %q with the cursor in column %d, want %q in column %d",
					got.rows, got.col, test.want, test.col)
			}
			// Red is ESC [ 91 m on Linux and macOS, and ESC [ 38;5;196 m on
			// Windows, where the terminal of the test takes more colors.
			if test.opt.Highlighter != nil && !regexp.MustCompile(`\r\x1b\[2C\x1b\[[0-9;]*mcafé \x1b\[39m$`).MatchString(raw) {
				t.Errorf("the text before the cursor is not written again in its color: %q", raw)
			}
		})
	}
}

// TestThePromptIsWrittenAgainToMovePastIt checks where the cursor ends on a
// screen that reads UTF-8, in the C locale, when the prompt holds the two
// bytes of é (D138). bash 5.3.20 was run as bash --norc --noprofile -i under a
// pseudo-terminal on Linux amd64 on 2026-12-03, with TERM=xterm, LC_ALL=C, a
// terminal of 20 columns, PS1 set to the prompt and an inputrc file with the
// lines of the case. Each step was sent in one write. bash moved past the
// prompt by writing it again, so its cursor stayed on the text. rline moved
// past it with ESC [ n C, and counted a column for each byte, so the text
// started one column too far right.
//
// A prompt that fills a row of its own has its last row written again, as
// bash wrote it with PS1 set to 0123456789abcdefghij and café> on 2026-12-06
// (backlog item 152). bash wrote a carriage return and café> , the bytes
// after the first 20, to move past the prompt, and wrote the whole prompt
// first as 0123456789abcdefghijc, a carriage return and café> . The steps
// keep the line on the row of café> , because bash counts the bytes of the
// row and wraps the line where the screen has one more column (point 7 of
// D138), where rline ends the row with a line break (D91).
//
// rline draws the row again for each key, where bash writes what changed, so
// the screens are compared and not the bytes.
func TestThePromptIsWrittenAgainToMovePastIt(t *testing.T) {
	t.Parallel()
	const (
		cafe = "caf\xc3\xa9> "
		row  = "0123456789abcdefghij"
	)
	short := []rowStep{
		{"ab", "ab"},
		{kCtrlB, "\b"},
		{kCtrlB, "\b"},
		{kCtrlF, "a"},
		{kCtrlA, "\b"},
		{kCtrlE, "ab"},
		{kAltB, "\b\b"},
		{"cd", "\x1b[2@cd"},
		{kCtrlA, "\b\b"},
		{kCtrlF, "c"},
	}
	back := []rowStep{
		{"0123456789", "0123456789"},
		{kCtrlA, "\r" + cafe},
		{kCtrlE, "0123456789"},
		{kAltB, "\r" + cafe},
		{kCtrlF, "0"},
	}
	for _, tc := range []struct {
		name    string
		inputrc []string
		// prompt is the prompt, cafe when it is empty, and start what
		// bash wrote for it.
		prompt, start string
		steps         []rowStep
	}{
		{"with the meta variables", metaInputrc, "", "", short},
		// The prompt is written as it is with output-meta off too (D112).
		{"with output-meta off", nil, "", "", short},
		{"back past the prompt", metaInputrc, "", "", back},
		{"a prompt of two rows", metaInputrc, row + cafe, row + "c\r" + cafe, short},
		{"back past a prompt of two rows", metaInputrc, row + cafe, row + "c\r" + cafe, back},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ev, sink := feedEnv(t, "", feedOpts{CLocale: true, Inputrc: tc.inputrc})
			ev.term.sz = fixedSize{cols: 20, rows: 24}
			ev.term.updateDim()
			ev.promptMarker, ev.cpromptMarker = "", ""
			ev.multilineIndent = false
			ev.noWrapMark = true
			keys := newStepKeys(tc.steps, func() int {
				ev.term.flush()
				return sink.Len()
			})
			isUTF8, cLocale := ev.keys.isUTF8, ev.keys.cLocale
			ev.keys = newDecoder(keys)
			ev.keys.isUTF8, ev.keys.cLocale = isUTF8, cLocale
			prompt, start := cafe, cafe
			if tc.prompt != "" {
				prompt, start = tc.prompt, tc.start
			}
			_, _, _ = ev.editLine(prompt)
			out := sink.String()
			if len(keys.marks) != len(tc.steps)+1 {
				t.Fatalf("the line waited %d times for keys, want %d\n%q", len(keys.marks), len(tc.steps)+1, out)
			}
			got, bash := out[:keys.marks[0]], start
			for i, s := range tc.steps {
				step := out[keys.marks[i]:keys.marks[i+1]]
				got += step
				bash += s.wrote
				rows, row, col := screenSized(got, 20, 0, false)
				wantRows, wantRow, wantCol := screenSized(bash, 20, 0, false)
				if !slices.Equal(rows, wantRows) || row != wantRow || col != wantCol {
					t.Fatalf("after step %d, %q, the screen shows\n%q\nwith the cursor at %d,%d, bash showed\n%q\nat %d,%d\nrline wrote %q",
						i, s.keys, rows, row, col, wantRows, wantRow, wantCol, step)
				}
			}
		})
	}
}

// TestOtherPromptsAreWrittenAgainToMovePastThem checks what bash does not
// have, in the C locale, when a prompt holds the two bytes of é (D138): the
// prompt after the program's output, which rline moves past (D67), the mode
// string (D53), the marker of the first row, and the prompt in front of a row
// after the first. The screen reads UTF-8, and the cursor must stay on the
// text after the prompt.
func TestOtherPromptsAreWrittenAgainToMovePastThem(t *testing.T) {
	t.Parallel()
	t.Run("after the program's output", func(t *testing.T) {
		t.Parallel()
		got, raw := byteScreenAfterKeys(t, "out ", "caf\xc3\xa9", "ab"+kLeft,
			feedOpts{CLocale: true, Inputrc: metaInputrc}, false)
		if want := []string{"out café> ab"}; !slices.Equal(got.rows, want) || got.col != 11 {
			t.Errorf("the screen shows %q with the cursor in column %d, want %q in column 11\nrline wrote %q",
				got.rows, got.col, want, raw)
		}
	})
	const twoRows = "ab" + kEnter + "cd" + kLeft
	for _, tc := range []struct {
		name    string
		inputrc []string
		setup   func(ev *env)
		// output is what the program writes before the line.
		output   string
		keys     string
		want     []string
		row, col int
	}{
		{
			name:    "the mode string",
			inputrc: []string{"set show-mode-in-prompt on", "set emacs-mode-string \xc3\xa9:"},
			keys:    "ab" + kLeft,
			want:    []string{"é:$ ab"}, col: 5,
		},
		{
			name:  "the marker of the first row",
			setup: func(ev *env) { ev.promptMarker = "\xc3\xa9> " },
			keys:  "ab" + kLeft,
			want:  []string{"$ é> ab"}, col: 6,
		},
		{
			name:  "the continuation marker",
			setup: func(ev *env) { ev.cpromptMarker = "\xc3\xa9> " },
			keys:  twoRows,
			want:  []string{"$ ab", "é> cd"}, row: 1, col: 4,
		},
		{
			// A row after the first starts at the left edge.
			name:   "the continuation marker after the program's output",
			setup:  func(ev *env) { ev.cpromptMarker = "\xc3\xa9> " },
			output: "out ",
			keys:   twoRows,
			want:   []string{"out $ ab", "é> cd"}, row: 1, col: 4,
		},
		{
			name: "the prompt of a row",
			setup: func(ev *env) {
				ev.rowPrompt = func(string) string { return "\xc3\xa9> " }
			},
			keys: twoRows,
			want: []string{"$ ab", "é> cd"}, row: 1, col: 4,
		},
		{
			// In readline's layout a row that only wraps has no prompt
			// (D91), so nothing is written in front of it.
			name: "a row that only wraps",
			setup: func(ev *env) {
				ev.cpromptMarker = "\xc3\xa9> "
				ev.noWrapMark = true
			},
			keys: strings.Repeat("a", 45) + kLeft,
			want: []string{"$ " + strings.Repeat("a", 38), "aaaaaaa"}, row: 1, col: 6,
		},
		{
			// A marker wider than the terminal fills a row of its own.
			// Only its last row is written again on the row of the text,
			// as bash writes the last row of PS1 (backlog item 152).
			// Writing the whole marker would take the cursor down a row.
			name:  "a marker that fills a row",
			setup: func(ev *env) { ev.cpromptMarker = strings.Repeat("x", 40) + "\xc3\xa9> " },
			keys:  twoRows,
			want:  []string{"$ ab", strings.Repeat("x", 40), "é> cd"}, row: 2, col: 4,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ev, sink := feedEnv(t, "", feedOpts{
				CLocale:  true,
				Inputrc:  append(slices.Clone(metaInputrc), tc.inputrc...),
				Continue: func(string) bool { return true },
			})
			ev.term.sz = fixedSize{cols: 40, rows: 24}
			ev.term.updateDim()
			ev.promptMarker, ev.cpromptMarker = "", ""
			if tc.setup != nil {
				tc.setup(ev)
			}
			var out string
			src := &snapKeys{feedKeys: &feedKeys{keys: tc.keys}}
			src.snap = func() {
				ev.term.flush()
				out = sink.String()
			}
			isUTF8, cLocale := ev.keys.isUTF8, ev.keys.cLocale
			ev.keys = newDecoder(src)
			ev.keys.isUTF8, ev.keys.cLocale = isUTF8, cLocale
			if tc.output != "" {
				p := &Prompt{Session: &Session{env: ev}, markup: &MarkupWriter{env: ev}}
				if _, err := p.Write([]byte(tc.output)); err != nil {
					t.Fatal(err)
				}
			}
			ev.editLine("$ ")
			if !src.snapped {
				t.Fatal("the line ended before the keys ran out")
			}
			rows, row, col := screenSized(out, 40, 0, false)
			if !slices.Equal(rows, tc.want) || row != tc.row || (tc.col >= 0 && col != tc.col) {
				t.Errorf("the screen shows %q with the cursor at %d,%d, want %q at %d,%d\nrline wrote %q",
					rows, row, col, tc.want, tc.row, tc.col, out)
			}
		})
	}
}

// TestTheMetaVariablesFollowTheLocale checks the values that dump-variables
// shows for the four variables that follow the locale. bash 5.3 printed
// these with bind -v in C and POSIX, and in en_US.UTF-8 and Latin-1, on
// 2026-11-30 (D112).
func TestTheMetaVariablesFollowTheLocale(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name string
		opt  feedOpts
		on   bool
	}{
		{"C", feedOpts{CLocale: true}, false},
		{"Latin-1", feedOpts{NotUTF8: true}, true},
		{"UTF-8", feedOpts{}, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			ev, _ := feedEnv(t, "", test.opt)
			vars := ev.allVars()
			want := map[string]bool{"convert-meta": !test.on, "input-meta": test.on, "meta-flag": test.on, "output-meta": test.on}
			for name, w := range want {
				if got := vars[name]; got != w {
					t.Errorf("%s is %v, want %v", name, got, w)
				}
			}
		})
	}
}

// TestUTF8Editing checks editing over characters that take more than one byte
// and more than one column.
func TestUTF8Editing(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		keys   string
		want   string
		cursor int
	}{
		{"two byte characters", "éà" + kEnter, "éà", 4},
		{"three byte characters", "日本" + kEnter, "日本", 6},
		{"four byte characters", "😀🎉" + kEnter, "😀🎉", 8},
		{"delete a four byte character", "😀🎉" + kBackspace + kEnter, "😀", 4},
		{"move over a four byte character", "😀x" + kLeft + kLeft + "Y" + kEnter, "Y😀x", 1},
		// bash 5.3 rubs out e and U+0301 together, as the case
		// cluster-combining-rubout of testdata/readline-emacs.txt records
		// (D158).
		{"a combining mark goes with its letter", "e\u0301" + kBackspace + kEnter, "", 0},
		{"mixed widths", "a日b😀" + kEnter, "a日b😀", 9},
		{"home and end over wide characters", "日本語" + kHome + kEnd + kEnter, "日本語", 9},
		// readline's backward-word goes to the start of the word.
		{"word motion over wide characters", "日本 語" + kAltB + kEnter, "日本 語", 7},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			got, cursor := feed(t, test.keys)
			if got != test.want {
				t.Errorf("the line is %q, want %q", got, test.want)
			}
			if cursor != test.cursor {
				t.Errorf("the cursor is at %d, want %d", cursor, test.cursor)
			}
		})
	}
}

// manyWords returns a completer offering the words that carry on from what
// has been typed.
//
// A completer is handed the line up to the cursor, and says with deleteBefore
// how much of it its answer replaces. Passing zero would leave the typed word
// in place and put the whole answer after it.
func manyWords(words ...string) Completer {
	words = slices.Sorted(slices.Values(words))
	return CompleterFunc(func(c *Completion, prefix string) {
		for _, w := range words {
			if strings.HasPrefix(w, prefix) && w != prefix {
				if !c.AddCandidate(Candidate{Replacement: w, DeleteBefore: len(prefix)}) {
					return
				}
			}
		}
	})
}

// wordsStartingWith returns n words that all start with start and agree on
// nothing after it, so that completing start cannot narrow them down and
// every one of them reaches the menu.
//
// The letter after start cycles through an alphabet in the order bytes sort
// in, which is what keeps the words from sharing anything: had they all begun
// "x0", Tab would have filled that in before drawing the menu.
func wordsStartingWith(start string, n int) []string {
	const alphabet = "0123456789abcdefghijklmnopqrstuvwxyz"
	words := make([]string, n)
	for i := range words {
		words[i] = fmt.Sprintf("%s%c-%03d", start, alphabet[i%len(alphabet)], i)
	}
	return words
}

// TestCompletionList checks how readline shows completions (D45): Tab fills
// in what they share, a second Tab lists them below the line in columns, and
// the line is drawn again below the list.
func TestCompletionList(t *testing.T) {
	t.Parallel()
	words := wordsStartingWith("x", 30)
	complete := feedOpts{Completer: manyWords(words...)}
	for _, test := range []struct {
		name   string
		keys   string
		want   string
		listed bool
	}{
		{"one tab rings and lists nothing", "x" + kTab + kEnter, "x", false},
		{"a second tab lists them", "x" + kTab + kTab + kEnter, "x", true},
		{"esc ? lists them at once", "x" + kEsc + "?" + kPause + kEnter, "x", true},
		{"a key between the tabs lists nothing", "x" + kTab + kCtrlB + kCtrlF + kTab + kEnter, "x", false},
		{"a single answer goes in", "x1-" + kTab + kEnter, "x1-001", false},
		{"no answer leaves the line", "zz" + kTab + kTab + kEnter, "zz", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			line, _, _, out := feedSession(t, test.keys, complete)
			if line != test.want {
				t.Errorf("the line is %q, want %q", line, test.want)
			}
			drawn := stripEscapes(out)
			for _, w := range words {
				if strings.Contains(drawn, w) != test.listed && w != test.want {
					t.Fatalf("%q drawn is %v, want %v\ndrawn: %q", w, !test.listed, test.listed, drawn)
				}
			}
		})
	}

	// Thirty words of six columns fit nine to a row of 80, so the list is
	// four rows that run down and then across: x0-000 heads the first column
	// and x4-004 the second.
	_, _, _, out := feedSession(t, "x"+kTab+kTab+kEnter, complete)
	drawn := stripEscapes(out)
	if !strings.Contains(drawn, "x0-000  x4-004  x8-008") {
		t.Errorf("the list does not run down the columns\ndrawn: %q", drawn)
	}
	// The line is drawn again below the list.
	if i, j := strings.LastIndex(drawn, "x29"), strings.LastIndex(drawn, "> x"); j < i {
		t.Errorf("the line was not drawn again below the list\ndrawn: %q", drawn)
	}
}

// TestTabKeepsTheWordWhenTheAnswersShareNothing checks Tab when a completer
// gives answers that do not start with the word, as a completion function of
// a shell can. Each want is what bash 5.3.20 did under a pseudo-terminal on
// Linux amd64 on 2026-12-25, with INPUTRC=/dev/null, after
//
//	f() { COMPREPLY=(alpha beta); }; complete -F f c1
//
// with the words of the case in place of alpha and beta. The answers that
// share a start put it in place of the word, also when it is shorter than the
// word. The answers that share none leave the word, and the next Tab lists
// them.
func TestTabKeepsTheWordWhenTheAnswersShareNothing(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, keys string
		answers    []string
		inputrc    []string
		want       string
		listed     bool
	}{
		{"nothing shared", "c1 1" + kTab, []string{"alpha", "beta"}, nil, "c1 1", false},
		{"nothing shared, a second tab", "c1 1" + kTab + kTab, []string{"alpha", "beta"}, nil, "c1 1", true},
		{"a difference of case", "c1 1" + kTab, []string{"Alpha", "alpine"}, nil, "c1 1", false},
		{"half a character shared", "c1 1" + kTab, []string{"日", "旧"}, nil, "c1 1", false},
		{"an empty word", "c1 " + kTab, []string{"alpha", "beta"}, nil, "c1 ", false},
		{"the cursor in the word", "c1 12" + kCtrlB + kTab, []string{"alpha", "beta"}, nil, "c1 12", false},
		{"show-all-if-ambiguous", "c1 1" + kTab, []string{"alpha", "beta"}, []string{"set show-all-if-ambiguous on"}, "c1 1", true},
		{"show-all-if-unmodified", "c1 1" + kTab, []string{"alpha", "beta"}, []string{"set show-all-if-unmodified on"}, "c1 1", true},
		{"a shared start", "c1 1" + kTab, []string{"alpha", "alpine"}, nil, "c1 alp", false},
		{"a shared start shorter than the word", "c1 alphaXYZ" + kTab, []string{"alpha", "alpine"}, nil, "c1 alp", false},
		{"one answer", "c1 1" + kTab, []string{"alpha"}, nil, "c1 alpha", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			line, _, _, out := feedSession(t, tc.keys+kEnter, feedOpts{
				Inputrc: tc.inputrc,
				Completer: CompleterFunc(func(c *Completion, prefix string) {
					word := prefix[strings.LastIndexByte(prefix, ' ')+1:]
					for _, a := range tc.answers {
						c.AddCandidate(Candidate{Replacement: a, DeleteBefore: len(word)})
					}
				}),
			})
			if line != tc.want {
				t.Errorf("the line is %q, want %q", line, tc.want)
			}
			if drawn := stripEscapes(out); len(tc.answers) > 1 && strings.Contains(drawn, strings.Join(tc.answers, "  ")) != tc.listed {
				t.Errorf("the answers were listed is %v, want %v\ndrawn: %q", !tc.listed, tc.listed, drawn)
			}
		})
	}
}

// TestCompletionMenu checks isocline's completion menu, which
// WithCompletionMenu binds to Tab (D51). The menu itself is checked against
// the C in menu_test.go. This checks that the edit loop hands it the keys,
// runs the key that closes it, and keeps what it put in the line.
func TestCompletionMenu(t *testing.T) {
	t.Parallel()
	// The menu puts the shortest first, as isocline sorts them, so it reads
	// 1 alpha, 2 alpine, 3 alphabet and 4 alphanumeric.
	words := manyWords("alpha", "alphabet", "alphanumeric", "alpine")
	menu := feedOpts{Completer: words, CompletionMenu: true}
	for _, test := range []struct {
		name string
		keys string
		opt  feedOpts
		want string
	}{
		// Tab puts in "alp", which all four share, and opens the menu. With
		// the preview on nothing is selected, so Enter closes the menu and
		// the edit loop runs it, which finishes the line.
		{"enter with nothing selected", "al" + kTab + kEnter, menu, "alp"},
		{"tab selects the first", "al" + kTab + kTab + kEnter + kEnter, menu, "alpha"},
		{"down selects the next", "al" + kTab + kDown + kDown + kEnter + kEnter, menu, "alpine"},
		{"up selects the last", "al" + kTab + kUp + kEnter + kEnter, menu, "alphanumeric"},
		{"a digit picks an entry", "al" + kTab + "3" + kEnter, menu, "alphabet"},
		{"esc closes the menu", "al" + kTab + kEsc + kEnter, menu, "alp"},
		{"typing takes the preview", "al" + kTab + kTab + "x" + kEnter, menu, "alphax"},
		{"undo takes the pick back", "al" + kTab + "4" + kUndo + kEnter, menu, "alp"},
		{"one answer goes in", "alpi" + kTab + kEnter, menu, "alpine"},
		{"no answer leaves the line", "zz" + kTab + kEnter, menu, "zz"},
		// With WithAutoTab, picking alpha leaves alphabet and alphanumeric,
		// which share nothing more, so the menu opens again and 2 picks
		// alphanumeric.
		{"auto tab opens the menu again", "al" + kTab + "1" + "2" + kEnter,
			feedOpts{Completer: words, CompletionMenu: true, AutoTab: true}, "alphanumeric"},
		{"without auto tab the digit is typed", "al" + kTab + "1" + "2" + kEnter, menu, "alpha2"},
		// Without the option, Tab is readline's complete, which puts in what
		// the answers share and opens no menu.
		{"without the option tab is readline's", "al" + kTab + "1" + kEnter,
			feedOpts{Completer: words}, "alp1"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			line, _, _, _ := feedSession(t, test.keys, test.opt)
			if line != test.want {
				t.Errorf("the line is %q, want %q", line, test.want)
			}
		})
	}

	// The menu is numbered, and the number goes in front of each entry.
	_, _, _, out := feedSession(t, "al"+kTab+kEsc+kEnter, menu)
	if drawn := stripEscapes(out); !strings.Contains(drawn, "4 alphanumeric") {
		t.Errorf("the menu was not drawn\ndrawn: %q", drawn)
	}

	// F1 shows the help, and the menu stays open, so 2 still picks alpine.
	// Outside the menu F1 runs nothing, and the 2 would be typed.
	_, _, _, out = feedSession(t, "al"+kTab+"\x1bOP2"+kEnter, menu)
	// The prompt is written once (D90), so the line is read off the screen:
	// the last row that the closed menu did not leave empty.
	screen := slices.DeleteFunc(screenOf(out, 80), func(r string) bool { return r == "" })
	if !strings.Contains(stripEscapes(out), "In the completion menu:") ||
		len(screen) == 0 || screen[len(screen)-1] != "> alpine" {
		t.Errorf("F1 in the menu did not show the help and keep the menu\nscreen: %q", screen)
	}

	// A wait that ends with no key, as a signal ends it, leaves the menu
	// open, so 3 still picks alphabet. When the menu closed here, the 3 was
	// typed into the line, and TestExampleOpensTheCompletionMenu failed on
	// macOS in CI.
	opened := menu
	opened.Pauses = map[int]bool{len("al" + kTab): true}
	if line, _, _, _ := feedSession(t, "al"+kTab+"3"+kEnter, opened); line != "alphabet" {
		t.Errorf("after a wait with no key the line is %q, want %q", line, "alphabet")
	}

	// Ctrl-C closes the menu, and the edit loop then gives the line up.
	if _, _, c, _ := feedSession(t, "al"+kTab+"\x03", menu); c != key.CtrlC {
		t.Errorf("Ctrl-C in the menu finished the line with %v, want Ctrl-C", c)
	}

	// vi's insert mode binds Tab to the menu as well.
	ev, _ := feedEnv(t, "al"+kTab+"2"+kEnter, menu)
	ev.viMode = true
	e := &editor.Editor{Opts: ev.opts, TermW: 80, CurRows: 1}
	ev.runEditLoop(e)
	if got := e.Input.String(); got != "alpine" {
		t.Errorf("in vi insert mode the line is %q, want %q", got, "alpine")
	}
}

// TestCompletionMenuInInputrc checks that an inputrc file goes over
// WithCompletionMenu, and can bind rline-menu-complete without it (D51).
func TestCompletionMenuInInputrc(t *testing.T) {
	t.Parallel()
	words := manyWords("alpha", "alphabet", "alphanumeric", "alpine")
	for _, test := range []struct {
		name, inputrc string
		menu          bool
		want          string
	}{
		{"the file binds tab back", "TAB: complete\n", true, "alp2"},
		{"a file that leaves tab alone keeps the menu", "set bell-style none\n", true, "alpine"},
		{"the file binds the menu", "\"\\C-xm\": rline-menu-complete\n", false, "alpine"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "inputrc")
			if err := os.WriteFile(path, []byte(test.inputrc), 0o600); err != nil {
				t.Fatal(err)
			}
			keys := "al" + kTab + "2" + kEnter
			if !test.menu {
				keys = "al\x18m2" + kEnter
			}
			ev, _ := feedEnv(t, keys, feedOpts{Completer: words, CompletionMenu: test.menu})
			ev.readInputrc(&config{inputrcFile: path, appName: DefaultAppName})
			if len(ev.notices) > 0 {
				t.Errorf("notices: %q", ev.notices)
			}
			e := &editor.Editor{Opts: ev.opts, TermW: 80, CurRows: 1}
			ev.runEditLoop(e)
			if got := e.Input.String(); got != test.want {
				t.Errorf("the line is %q, want %q", got, test.want)
			}
		})
	}
}

// TestInputrcModeAfterEditingMode checks that "set editing-mode vi" changes
// the mode that a later "$if mode=vi" tests, as it does in readline, where
// bash 5.3 binds d in vi-command from a file of this shape. In inputrc v0.7.0
// the block was skipped.
func TestInputrcModeAfterEditingMode(t *testing.T) {
	t.Parallel()
	const inputrc = "set editing-mode vi\n" +
		"$if mode=vi\n" +
		"  set keymap vi-command\n" +
		"  \"d\": backward-char\n" +
		"$endif\n"
	path := filepath.Join(t.TempDir(), "inputrc")
	if err := os.WriteFile(path, []byte(inputrc), 0o600); err != nil {
		t.Fatal(err)
	}
	// Esc leaves the cursor on c, d moves it back to b, and x deletes b.
	// Without the binding, d waits for a motion and x cancels it.
	ev, _ := feedEnv(t, "abc"+kEsc+"dx"+kEnter, feedOpts{})
	ev.readInputrc(&config{inputrcFile: path, appName: DefaultAppName})
	e := &editor.Editor{Opts: ev.opts, TermW: 80, CurRows: 1}
	ev.runEditLoop(e)
	if got := e.Input.String(); got != "ac" {
		t.Errorf("the line is %q, want %q", got, "ac")
	}
}

// TestInputrcLinesComeAfterTheFile checks that the lines of
// WithInputrcLines apply after the inputrc file, as one more file (D100).
// The first case is the one of the config module, whose editor.vi gives
// "set editing-mode vi" after editor.bindings: the user's file says emacs,
// and the lines win. The keys and their lines come from rline's own tests
// of vi mode and of the inputrc file.
func TestInputrcLinesComeAfterTheFile(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, file, keys string
		lines            []string
		want             string
	}{
		{"vi over emacs", "set editing-mode emacs\n", "one two" + kEsc + "0dw" + kEnter,
			[]string{`"\C-xa": beginning-of-line`, "set editing-mode vi"}, "two"},
		{"a binding over the file's", `"\C-xa": end-of-line` + "\n", "ab" + kCtrlA + "\x18aX" + kEnter,
			[]string{`"\C-xa": beginning-of-line`}, "Xab"},
		// The lines start in the keymap of the mode that the file chose.
		{"in the keymap of vi mode", "set editing-mode vi\n", "ab\x18aX" + kEnter,
			[]string{`"\C-xa": beginning-of-line`}, "Xab"},
		{"with no file", "", "ab\x18aX" + kEnter, []string{`"\C-xa": beginning-of-line`}, "Xab"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c := &config{appName: DefaultAppName, inputrcLines: tc.lines}
			if tc.file != "" {
				c.inputrcFile = filepath.Join(t.TempDir(), "inputrc")
				if err := os.WriteFile(c.inputrcFile, []byte(tc.file), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			ev, _ := feedEnv(t, tc.keys, feedOpts{})
			ev.readInputrc(c)
			if len(ev.notices) > 0 {
				t.Errorf("notices: %q", ev.notices)
			}
			e := &editor.Editor{Opts: ev.opts, TermW: 80, CurRows: 1}
			ev.runEditLoop(e)
			if got := e.Input.String(); got != tc.want {
				t.Errorf("the line is %q, want %q", got, tc.want)
			}
		})
	}
}

// TestInputrcLinesReachNew checks that New applies WithInputrcLines over the
// user's inputrc file, and with no file at all (D100).
func TestInputrcLinesReachNew(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "inputrc")
	if err := os.WriteFile(file, []byte("set editing-mode emacs\nset comment-begin ::\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		opts []Option
		vi   bool
		want string
	}{
		{"after the file", []Option{WithInputrcFile(file), WithInputrcLines([]string{"set editing-mode vi"})}, true, "::"},
		{"alone", []Option{WithInputrcLines([]string{"set comment-begin --"})}, false, "--"},
		{"the file alone", []Option{WithInputrcFile(file)}, false, "::"},
	} {
		p := newHistoryPrompt(t, tc.opts...)
		if p.env.viMode != tc.vi {
			t.Errorf("%s: vi mode is %t, want %t", tc.name, p.env.viMode, tc.vi)
		}
		if got := p.Variables()["comment-begin"]; got != tc.want {
			t.Errorf("%s: comment-begin is %q, want %q", tc.name, got, tc.want)
		}
	}
}

// TestInputrcLinesNameTheLineAtFault checks that a line of WithInputrcLines
// that cannot be parsed is a notice with its number in the lines, counted
// from 1, and that the lines after it still apply, as readline reads on
// past a line of a file that it cannot parse (D100, D104).
func TestInputrcLinesNameTheLineAtFault(t *testing.T) {
	t.Parallel()
	ev, _ := feedEnv(t, "", feedOpts{})
	ev.readInputrc(&config{appName: DefaultAppName, inputrcLines: []string{
		"set comment-begin --",
		"set editing-mode ed",
		`"\C-xa": no-such-command`,
		"set bell-style none",
	}})
	s := &Session{env: ev}
	if got := s.Variables()["bell-style"]; got != "none" {
		t.Errorf("the line after the fault set bell-style to %q, want none", got)
	}
	// The notice of the line at fault has the form of a line of a file
	// (D104), with the lines named in the place of the file.
	want := []string{
		"the inputrc lines of the program: line 2: editing-mode: could not set value to `ed'",
		"the command no-such-command is not supported",
	}
	if !slices.Equal(ev.notices, want) {
		t.Errorf("the notices are %q, want %q", ev.notices, want)
	}
}

// TestOperateAndGetNext checks that Ctrl-O accepts the line, and that the
// next line starts with the history line after it, as readline does under
// bash: here the line after "second" is "third".
func TestOperateAndGetNext(t *testing.T) {
	t.Parallel()
	ev, _ := feedEnv(t, "\x10\x10\x0f"+kEnter, feedOpts{})
	for _, h := range []string{"first", "second", "third"} {
		ev.history.push(h)
	}
	e := &editor.Editor{Opts: ev.opts, TermW: 80, CurRows: 1}
	if c := ev.runEditLoop(e); c != key.Enter || e.Input.String() != "second" {
		t.Fatalf("Ctrl-O ended the line with %#x and %q, want Enter and %q", c, e.Input.String(), "second")
	}
	// editLine keeps the accepted line as the newest one.
	ev.history.push("second")
	e = &editor.Editor{Opts: ev.opts, TermW: 80, CurRows: 1}
	ev.runEditLoop(e)
	if got := e.Input.String(); got != "third" {
		t.Errorf("the next line is %q, want %q", got, "third")
	}
	// The line after that starts empty again.
	if ev.hasNext {
		t.Errorf("a line that Enter accepted asks for the history line %q next", ev.next)
	}
}

// TestReReadInitFile checks that C-x C-r reads the inputrc file again and
// uses its new bindings at once, and that without a file it changes nothing.
func TestReReadInitFile(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "inputrc")
	write := func(macro string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(`"\C-xa": "`+macro+`"`+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("one")
	keys := "\x18a\x18\x12\x18a" + kEnter
	ev, _ := feedEnv(t, keys, feedOpts{})
	ev.readInputrc(&config{inputrcFile: path, appName: DefaultAppName})
	write("two")
	e := &editor.Editor{Opts: ev.opts, TermW: 80, CurRows: 1}
	ev.runEditLoop(e)
	if got := e.Input.String(); got != "onetwo" {
		t.Errorf("the line is %q, want %q", got, "onetwo")
	}

	// With no inputrc file, the keys keep readline's defaults.
	line, _, _, _ := feedSession(t, "ab"+"\x18\x12"+kEnter, feedOpts{})
	if line != "ab" {
		t.Errorf("without a file the line is %q, want %q", line, "ab")
	}
}

// TestScreenLineUsesTheTerminal checks that next-screen-line moves by the
// width of the terminal, counting the prompt, as readline does. On a
// terminal 20 wide, with the prompt "> " two wide, the row below the start
// of the line begins at the 18th character, and the cursor lands on the 20th.
func TestScreenLineUsesTheTerminal(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "inputrc")
	if err := os.WriteFile(path, []byte(`"\C-xn": next-screen-line`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ev, _ := feedEnv(t, strings.Repeat("a", 30)+kCtrlA+"\x18n"+"X"+kEnter, feedOpts{})
	ev.readInputrc(&config{inputrcFile: path, appName: DefaultAppName})
	ev.term = newTerm(&bytes.Buffer{}, termOptions{Sizer: fixedSize{cols: 20, rows: 24}})
	ev.bb = newBBCode(ev.term)
	e := &editor.Editor{Opts: ev.opts, TermW: 20, CurRows: 1}
	ev.runEditLoop(e)
	want := strings.Repeat("a", 20) + "X" + strings.Repeat("a", 10)
	if got := e.Input.String(); got != want {
		t.Errorf("the line is %q, want %q", got, want)
	}
}

// TestCompletionWithManyAnswers checks a list as long as readline's
// completion-query-items, which is 100. readline asks before it lists them,
// and stops at each screenful with --More--.
func TestCompletionWithManyAnswers(t *testing.T) {
	t.Parallel()
	words := wordsStartingWith("x", 300)
	complete := feedOpts{Completer: manyWords(words...)}
	const ask = "Display all 300 possibilities? (y or n)"

	_, _, _, out := feedSession(t, "x"+kTab+kTab+"n"+kEnter, complete)
	drawn := stripEscapes(out)
	if !strings.Contains(drawn, ask) {
		t.Errorf("readline's question was never asked\ndrawn: %q", drawn)
	}
	if strings.Contains(drawn, words[0]) {
		t.Errorf("n was answered and the list was drawn\ndrawn: %q", drawn)
	}

	// 300 words of six columns are 34 rows of nine, and a screen of 24
	// shows 23 rows before it asks for more. The columns run down, so the
	// 23rd word is at the foot of the first screenful and the 34th is on the
	// next. q stops there.
	sorted := slices.Sorted(slices.Values(words))
	line, _, _, out := feedSession(t, "x"+kTab+kTab+"y"+"q"+kEnter, complete)
	drawn = stripEscapes(out)
	if !strings.Contains(drawn, "--More--") {
		t.Errorf("a list taller than the screen did not stop\ndrawn: %q", drawn)
	}
	if !strings.Contains(drawn, sorted[22]) || strings.Contains(drawn, sorted[33]) {
		t.Errorf("q did not stop the list after the first screenful\ndrawn: %q", drawn)
	}
	if line != "x" {
		t.Errorf("the line is %q, want %q", line, "x")
	}

	// Space shows the rest.
	_, _, _, out = feedSession(t, "x"+kTab+kTab+"y"+" "+kEnter, complete)
	if drawn := stripEscapes(out); !strings.Contains(drawn, sorted[33]) {
		t.Errorf("space did not show the rest of the list\ndrawn: %q", drawn)
	}
	// A wait for a key that ends with no key, as at a change of size, is no
	// answer either, and the list waits on. A zero byte is such a wait.
	_, _, _, out = feedSession(t, "x"+kTab+kTab+"y"+"\x00\x00 "+kEnter, complete)
	if drawn := stripEscapes(out); !strings.Contains(drawn, sorted[33]) {
		t.Errorf("a wake at --More-- ended the list\ndrawn: %q", drawn)
	}
	// Another key is no answer, and the bell rings until one comes.
	if line, _, _, _ := feedSession(t, "x"+kTab+kTab+"z"+"n"+kEnter, complete); line != "x" {
		t.Errorf("the line is %q after a key that is no answer, want %q", line, "x")
	}
}

// TestHintIsOfferedAndTaken checks the inline suggestion end to end: it is
// offered when one answer fits, and the right arrow takes it.
func TestHintIsOfferedAndTaken(t *testing.T) {
	t.Parallel()
	completer := manyWords("select", "settle")
	tests := []struct {
		name string
		keys string
		want string
	}{
		{"the right arrow takes the suggestion", "sel" + kRight + kEnter, "select"},
		// Only Right takes a hint (D46).
		{"the end key leaves it", "sel" + kEnd + kEnter, "sel"},
		{"nothing is taken when two answers fit", "se" + kRight + kEnter, "se"},
		{"typing on carries past it", "selec" + "t" + kEnter, "select"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			got, _, _ := feedWith(t, test.keys, feedOpts{
				Completer: completer,
				Hints:     true,
			})
			if got != test.want {
				t.Errorf("the line is %q, want %q", got, test.want)
			}
		})
	}
}

// TestAWakeWithNoKeyKeepsTheCompletionHint checks that Right still takes a
// completion hint after the wait for a key ended with no key, as it does at a
// signal. A zero byte in the keys is such a wait. The hint stays on the
// screen, so Right has to take it.
func TestAWakeWithNoKeyKeepsTheCompletionHint(t *testing.T) {
	t.Parallel()
	const right = "\x1b[C"
	for _, tc := range []struct {
		name, keys string
		delay      time.Duration
		want       string
	}{
		{"no wake", "con" + right + kEnter, 0, "connect"},
		{"a wake", "con\x00" + right + kEnter, 0, "connect"},
		{"three wakes", "con\x00\x00\x00" + right + kEnter, 0, "connect"},
		{"wakes with a delay", "con\x00\x00\x00" + right + kEnter, time.Millisecond, "connect"},
		// A key that does not take the hint still drops it.
		{"a wake, and Enter", "con\x00" + kEnter, 0, "con"},
		{"a wake, and a character that does not fit", "con\x00x" + right + kEnter, 0, "conx"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ev, _ := feedEnv(t, tc.keys, feedOpts{Hints: true, Completer: manyWords("connect", "describe")})
			ev.hintDelay = tc.delay
			line, _, err := ev.readLine("")
			if err != nil || line != tc.want {
				t.Errorf("the line is %q with the error %v, want %q", line, err, tc.want)
			}
		})
	}
}

// TestHintIsShown checks the suggestion is drawn after the cursor.
func TestHintIsShown(t *testing.T) {
	t.Parallel()
	_, _, _, out := feedSession(t, "sel"+kEnter, feedOpts{
		Completer: manyWords("select", "settle"),
		Hints:     true,
	})
	if drawn := stripEscapes(out); !strings.Contains(drawn, "select") {
		t.Errorf("the rest of the word was never drawn\ndrawn: %s", drawn)
	}
}

// TestEditLineSaysWhenTheInputEnded checks the answer the caller gets, rather
// than the key the loop finished on.
//
// A line that ends is handed back with true. Ctrl-D on an empty line and a
// stop event are the only two that say the input is over, which is what
// ReadLine turns into io.EOF. Ctrl-C is not one of them: the C cancels the
// line and hands back an empty one, so a caller cannot tell it from Enter on
// an empty line. The port keeps that.
func TestEditLineSaysWhenTheInputEnded(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		keys  string
		want  string
		ended bool
	}{
		{"a line that was typed", "abc" + kEnter, "abc", false},
		{"an empty line", kEnter, "", false},
		{"ctrl-d on an empty line", kCtrlD, "", true},
		{"ctrl-d with something typed", "abc" + kCtrlD + kEnter, "abc", false},
		{"ctrl-c", "abc\x03", "", false},
		{"escape on an empty line", kEsc + kPause, "", false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			ev, _ := feedEnv(t, test.keys, feedOpts{})
			line, ok, _ := ev.editLine("")
			if line != test.want {
				t.Errorf("the line is %q, want %q", line, test.want)
			}
			if ok == test.ended {
				t.Errorf("the input ended: %v, want %v", !ok, test.ended)
			}
		})
	}
}

// TestALineThatEndedIsRemembered checks what reaches the history, which is
// the other thing that happens when a line ends.
func TestALineThatEndedIsRemembered(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		keys string
		want []string
	}{
		{"a line is kept", "select" + kEnter, []string{"select"}},
		// Neither an empty line nor a single character is worth keeping.
		{"an empty line is not", kEnter, nil},
		{"one character is not", "a" + kEnter, nil},
		{"an abandoned line is not", "select\x03", nil},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			ev, _ := feedEnv(t, test.keys, feedOpts{})
			_, _, _ = ev.editLine("")
			// The newest entry is at zero.
			var got []string
			for i := 0; ; i++ {
				entry, ok := ev.history.get(i)
				if !ok {
					break
				}
				got = append(got, entry)
			}
			if !slices.Equal(got, test.want) {
				t.Errorf("the history holds %q, want %q", got, test.want)
			}
		})
	}
}

// TestTabFillsInWhatEveryAnswerShares checks the step Tab takes before it
// opens the menu.
//
// The menu recordings drive the menu alone, so this is the only check on the
// Tab entry point: that nothing beeps into the line, that one answer goes
// straight in, and that several answers fill in as much of themselves as they
// agree on.
func TestTabFillsInWhatEveryAnswerShares(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		words  []string
		keys   string
		want   string
		cursor int
	}{
		{
			// Every answer carries on "select", so that much goes in.
			name:  "as much as they share",
			words: []string{"select", "selected", "selecting"},
			keys:  "se" + kTab + kEnter,
			want:  "select", cursor: 6,
		},
		{
			name:  "nothing when they share nothing",
			words: []string{"select", "settle"},
			keys:  "se" + kTab + kEnter,
			want:  "se", cursor: 2,
		},
		{
			name:  "the whole answer when there is one",
			words: []string{"select", "settle"},
			keys:  "sel" + kTab + kEnter,
			want:  "select", cursor: 6,
		},
		{
			name:  "nothing at all when none fits",
			words: []string{"select"},
			keys:  "zz" + kTab + kEnter,
			want:  "zz", cursor: 2,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			got, cursor, _ := feedWith(t, test.keys, feedOpts{Completer: manyWords(test.words...)})
			if got != test.want {
				t.Errorf("the line is %q, want %q", got, test.want)
			}
			if cursor != test.cursor {
				t.Errorf("the cursor is at %d, want %d", cursor, test.cursor)
			}
		})
	}
}

// TestHelpLeavesTheLineAsItWas checks the help screen drawn over a line that
// is being edited, outside the completion menu: the help goes above the
// line, the line is drawn again under it with the cursor where it was, and
// the keys after it edit the same line. ctrl+x h is bound to rline-help, and
// ctrl+b before it leaves the cursor before the last character.
func TestHelpLeavesTheLineAsItWas(t *testing.T) {
	t.Parallel()
	line, cursor, _, out := feedSession(t, "select 1"+"\x02"+"\x18h"+"X"+kEnter, feedOpts{
		Inputrc: []string{`"\C-xh": rline-help`},
	})
	// The X went in where ctrl+b left the cursor, and the cursor is after it.
	if line != "select X1" || cursor != len("select X") {
		t.Errorf("the line is %q with the cursor at %d, want %q at %d", line, cursor, "select X1", len("select X"))
	}
	drawn := stripEscapes(out)
	help := strings.Index(drawn, "In the completion menu:")
	if help < 0 {
		t.Fatalf("the help was not drawn: %q", drawn)
	}
	// The line is drawn again after the help, as it stood, and then with
	// the X that went in before the 1.
	after := drawn[help:]
	if !strings.Contains(after, "select 1") || !strings.Contains(after, "select X1") {
		t.Errorf("the line was not drawn again under the help: %q", after)
	}
	screen := slices.DeleteFunc(screenOf(out, 80), func(r string) bool { return r == "" })
	if len(screen) < 2 || screen[len(screen)-1] != "> select X1" {
		t.Fatalf("the last row of the screen is not the line: %q", screen)
	}
	lastHelp := screen[len(screen)-2]

	// A line of three rows, with the cursor on the third. The line is drawn
	// again under the help, and the last row of the help stays above it.
	long := strings.Repeat("a", 200)
	_, _, _, out = feedSession(t, long+"\x18h"+kEnter, feedOpts{
		Inputrc: []string{`"\C-xh": rline-help`},
	})
	screen = slices.DeleteFunc(screenOf(out, 80), func(r string) bool { return r == "" })
	// Each row starts with the marker, and the first ends with the mark of a
	// row that filled the terminal.
	n := len(screen)
	if n < 4 || screen[n-4] != lastHelp || strings.Count(strings.Join(screen[n-3:], ""), "a") != len(long) {
		t.Errorf("a line of three rows was not drawn under the help, after %q: %q", lastHelp, screen)
	}
}

// TestTabEndsAtAWholeCharacter checks that the shared start that Tab puts in
// ends at a whole character, with the menu of isocline and with readline's
// complete. The bytes of "日本" and "日曜" share "日" and the first byte of
// the next character. bash 5.3, run with complete -W "日本 日曜" in the locale
// C.UTF-8 on 2026-11-30, put in "日" and nothing more. The C puts the byte in
// too, and docs/PORT.md lists the departure.
func TestTabEndsAtAWholeCharacter(t *testing.T) {
	t.Parallel()
	for _, menu := range []bool{false, true} {
		keys := kTab + kEnter
		if menu {
			// Escape closes the menu, and leaves what Tab put in.
			keys = kTab + kEsc + kEnter
		}
		got, cursor, _ := feedWith(t, keys, feedOpts{
			Completer:      manyWords("日本", "日曜"),
			CompletionMenu: menu,
		})
		if got != "日" || cursor != len("日") {
			t.Errorf("with the menu %v, the line is %q with the cursor at %d, want %q at %d",
				menu, got, cursor, "日", len("日"))
		}
	}
}

// TestReadLineTellsAnInterruptFromAnEmptyLine checks the one behaviour the
// port does not take from the C.
//
// The C clears the line on Ctrl-C and hands back an empty string, so a caller
// cannot tell an abandoned line from Enter on an empty one. usql has to: it
// resets its statement buffer on an interrupt and carries on, and would
// otherwise run whatever Ctrl-C left behind. So ReadLine answers
// ErrInterrupted instead.
func TestReadLineTellsAnInterruptFromAnEmptyLine(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		keys string
		want string
		err  error
	}{
		{"a line that was typed", "abc" + kEnter, "abc", nil},
		{"enter on an empty line", kEnter, "", nil},
		// Ctrl-C means that the line was given up rather than finished.
		{"ctrl-c with something typed", "abc\x03", "", ErrInterrupted},
		{"ctrl-c on an empty line", "\x03", "", ErrInterrupted},
		// Ctrl-G is readline's abort, and the line goes on (D45). The C
		// gives the line up here too.
		{"ctrl-g leaves the line", "abc\x07" + kEnter, "abc", nil},
		// Ctrl-D on an empty line is the input ending, which is a different
		// answer and must not be folded into the one above.
		{"ctrl-d on an empty line", kCtrlD, "", io.EOF},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			ev, _ := feedEnv(t, test.keys, feedOpts{})
			r := &Session{env: ev, canEdit: true}
			line, err := r.ReadLine("")
			if !errors.Is(err, test.err) {
				t.Errorf("ReadLine gave %v, want %v", err, test.err)
			}
			if line != test.want {
				t.Errorf("ReadLine gave the line %q, want %q", line, test.want)
			}
		})
	}
}

// TestInterruptLeavesTheLineAsBash checks what the screen shows after
// Ctrl-C gives a line up (D122). Each want is what bash 5.3.20 wrote under a
// pseudo-terminal on Linux amd64 on 2026-12-01, run as bash --norc
// --noprofile -i with TERM=xterm, or dumb where the case says so, 24 rows,
// PS1='test$ ', LANG=C.UTF-8 and an empty inputrc file, or the lines that a
// case names. Each key was sent alone, and bash wrote all it would before
// the next. before is what bash wrote up to Ctrl-C, and interrupt what it
// wrote for Ctrl-C, up to the next prompt. For a case with trap, bash ran
// trap 'echo TRAP' INT first, and the test writes what the trap wrote.
//
// bash wrote ^C where the cursor was, over the text after it. When the line
// went on below the cursor, it then went down to the left edge of the last
// row of the line. It also turned bracketed paste mode on and off once more,
// which changes nothing on the screen, and rline leaves that out. The screen
// that rline leaves must be the screen that bash left, with the cursor in
// the same place, and rline must write what bash wrote from ^C on.
func TestInterruptLeavesTheLineAsBash(t *testing.T) {
	t.Parallel()
	const (
		pasteOnOff = "\x1b[?2004h\x1b[?2004l\r"
		up         = "\x1b[A"
		right      = "\x1b[C"
	)
	listing := func() string {
		var sb strings.Builder
		for _, n := range moreNames()[:23] {
			sb.WriteString(n + "\r\n")
		}
		return sb.String()
	}
	for _, tc := range []struct {
		name  string
		width int
		// height is how many rows the terminal has, when it is not 24.
		height  int
		inputrc []string
		// prompt is the text in front of the prompt test$, and history
		// the entry that the history holds.
		prompt, history string
		// names are the files that complete, when they are not alpha,
		// alps and beta.
		names []string
		dumb  bool
		// trap leaves the newline to the program, which writes what bash's
		// trap 'echo TRAP' INT wrote, and the newline (D121).
		trap      bool
		keys      string
		before    string
		interrupt string
	}{
		{
			name:      "at the end of the line",
			width:     80,
			keys:      "abc",
			before:    pasteOn + "test$ abc",
			interrupt: "^C" + pasteOff + pasteOnOff + "\r\n",
		},
		{
			name:      "in the middle of the line",
			width:     80,
			keys:      "abcdef" + kCtrlB + kCtrlB + kCtrlB,
			before:    pasteOn + "test$ abcdef\b\b\b",
			interrupt: "^C" + pasteOff + pasteOnOff + "\r\n",
		},
		{
			name:      "on the first of three rows",
			width:     20,
			keys:      "0123456789abcdefghijklmnopqrstuvwxyz" + kCtrlA + kCtrlF + kCtrlF,
			before:    pasteOn + "test$ 0123456789abcdefghijklmnopqrstuvwxyz" + up + up + strings.Repeat(right, 6),
			interrupt: "^C\r\n\r\n\r" + pasteOff + pasteOnOff + "\r\n",
		},
		{
			// The C of ^C went to the next row, and bash counted the rows
			// from the one the cursor was on, so a row stays empty.
			name:      "in the last column",
			width:     20,
			keys:      "0123456789abcdefghijklmnopqrstuvwxyz" + kCtrlA + strings.Repeat(kCtrlF, 13),
			before:    pasteOn + "test$ 0123456789abcdefghijklmnopqrstuvwxyz" + up + up + strings.Repeat(right, 17),
			interrupt: "^C\r\n\r\n\r" + pasteOff + pasteOnOff + "\r\n",
		},
		{
			name:      "after a row that is full",
			width:     20,
			keys:      "0123456789abcd",
			before:    pasteOn + "test$ 0123456789abcd \r",
			interrupt: "^C" + pasteOff + pasteOnOff + "\r\n",
		},
		{
			name:      "with a prompt of two lines",
			width:     80,
			prompt:    "first\n",
			keys:      "abcdef" + kCtrlB + kCtrlB,
			before:    pasteOn + "first\r\ntest$ abcdef\b\b",
			interrupt: "^C" + pasteOff + pasteOnOff + "\r\n",
		},
		{
			name:      "with a prompt of two lines, on the first of three rows",
			width:     20,
			prompt:    "first\n",
			keys:      "0123456789abcdefghijklmnopqrstuvwxyz" + kCtrlA,
			before:    pasteOn + "first\r\ntest$ 0123456789abcdefghijklmnopqrstuvwxyz" + up + up + strings.Repeat(right, 4),
			interrupt: "^C\r\n\r\n\r" + pasteOff + pasteOnOff + "\r\n",
		},
		{
			name:      "with a newline in the line",
			width:     80,
			keys:      "select\x16\nfrom t" + kCtrlA,
			before:    pasteOn + "test$ select\r\n\rfrom t" + up,
			interrupt: "^C\r\n\r" + pasteOff + pasteOnOff + "\r\n",
		},
		{
			name:      "in vi's command mode",
			width:     80,
			inputrc:   []string{"set editing-mode vi"},
			keys:      "abcdef" + kEsc + kPause + "hh",
			before:    pasteOn + "test$ abcdef\b\b\b",
			interrupt: "^C" + pasteOff + pasteOnOff + "\r\n",
		},
		{
			name:    "in vi's command mode with the mode in the prompt",
			width:   80,
			inputrc: []string{"set editing-mode vi", "set show-mode-in-prompt on"},
			keys:    "abcdef" + kEsc + kPause + "hh",
			before: pasteOn + "(ins)test$ abcdef\r" + right + "cmd" + strings.Repeat(right, 12) +
				"\b\b",
			interrupt: "^C" + pasteOff + pasteOnOff + "\r\n",
		},
		{
			// bash drew its own prompt in place of the prompt of the
			// search, with the entry that the search found, and the
			// cursor where the search found it.
			name:    "in an incremental search",
			width:   80,
			history: ": hello world",
			keys:    "abc\x12hel",
			before: pasteOn + "test$ abc\r(reverse-i-search)`': abc\b\b\b\b\b\b" +
				"h': : \x1b[7mh\x1b[27mello world" + strings.Repeat("\b", 16) +
				"\x1b[1@e': : \x1b[7mhe\x1b[27m" + strings.Repeat("\b", 7) +
				"\x1b[1@l': : \x1b[7mhel\x1b[27m\b\b\b",
			interrupt: "\r\x1b[19Ptest$ : hel\b\b\b^C" + pasteOff + pasteOnOff + "\r\n",
		},
		{
			name:    "in an incremental search that failed",
			width:   80,
			history: ": hello world",
			keys:    "\x12xyz",
			before: pasteOn + "test$ \r(reverse-i-search)`': \a\r" + right + "\x1b[8@failed reverse-i-search)`x" +
				strings.Repeat(right, 3) + "\a\b\b\b\x1b[1@y" + strings.Repeat(right, 3) +
				"\a\b\b\b\x1b[1@z" + strings.Repeat(right, 3),
			interrupt: "\rtest$ \x1b[K^C" + pasteOff + pasteOnOff + "\r\n",
		},
		{
			name:      "with echo-control-characters off",
			width:     20,
			inputrc:   []string{"set echo-control-characters off"},
			keys:      "0123456789abcdefghijklmnopqrstuvwxyz" + kCtrlA,
			before:    pasteOn + "test$ 0123456789abcdefghijklmnopqrstuvwxyz" + up + up + strings.Repeat(right, 4),
			interrupt: "\r\n\r\n\r" + pasteOff + pasteOnOff + "\r\n",
		},
		{
			name:      "without bracketed paste",
			width:     20,
			inputrc:   []string{"set enable-bracketed-paste off"},
			keys:      "0123456789abcdefghijklmnopqrstuvwxyz" + kCtrlA,
			before:    "test$ 0123456789abcdefghijklmnopqrstuvwxyz" + up + up + strings.Repeat(right, 4),
			interrupt: "^C\r\n\r\n\r\r\n",
		},
		{
			name:      "with the newline left to the program",
			width:     20,
			trap:      true,
			keys:      "0123456789abcdefghijklmnopqrstuvwxyz" + kCtrlA,
			before:    pasteOn + "test$ 0123456789abcdefghijklmnopqrstuvwxyz" + up + up + strings.Repeat(right, 4),
			interrupt: "^C\r\n\r\n\r" + pasteOff + pasteOnOff + "TRAP\r\n\r\n",
		},
		{
			name:      "with the newline left to the program, without bracketed paste",
			width:     20,
			trap:      true,
			inputrc:   []string{"set enable-bracketed-paste off"},
			keys:      "0123456789abcdefghijklmnopqrstuvwxyz" + kCtrlA,
			before:    "test$ 0123456789abcdefghijklmnopqrstuvwxyz" + up + up + strings.Repeat(right, 4),
			interrupt: "^C\r\n\r\n\rTRAP\r\n\r\n",
		},
		{
			name:      "after a list of completions",
			width:     80,
			keys:      "ls f/\t\t" + kCtrlB + kCtrlB,
			before:    pasteOn + "test$ ls f/\a\r\nalpha  alps   beta   \r\ntest$ ls f/\b\b",
			interrupt: "^C" + pasteOff + pasteOnOff + "\r\n",
		},
		{
			name:      "at --More--",
			width:     80,
			inputrc:   []string{"set page-completions on", "set completion-display-width 0", "set completion-query-items 0"},
			names:     moreNames(),
			keys:      "ls f/\t\t",
			before:    pasteOn + "test$ ls f/\a\r\n" + listing() + "--More--",
			interrupt: "^C" + pasteOff + pasteOnOff + "\r\n",
		},
		{
			name:      "at --More-- on a dumb terminal",
			width:     80,
			dumb:      true,
			inputrc:   []string{"set page-completions on", "set completion-display-width 0", "set completion-query-items 0"},
			names:     moreNames(),
			keys:      "ls f/\t\t",
			before:    "test$ ls f/\a\r\n" + listing() + "--More--",
			interrupt: "^C\r\n",
		},
		{
			name:      "at the question before a list",
			width:     80,
			inputrc:   []string{"set completion-query-items 2"},
			keys:      "ls f/\t\t",
			before:    pasteOn + "test$ ls f/\a\r\nDisplay all 3 possibilities? (y or n)",
			interrupt: "^C" + pasteOff + pasteOnOff + "\r\n",
		},
		// These were recorded on 2026-12-02, on a terminal of 5 rows, with
		// a line of 8 rows. before is what bash wrote after it last
		// cleared the screen, and the screen showed the rows from the
		// first. When the line went on below the screen, bash went down to
		// the row below the last row that the screen showed, and the
		// screen scrolled (D134).
		{
			name:      "on a line taller than the terminal, at its start",
			width:     20,
			height:    5,
			keys:      strings.Repeat("a", 150) + kCtrlA,
			before:    pasteOn + "test$ " + strings.Repeat("a", 94) + strings.Repeat(up, 4) + "\r" + strings.Repeat(right, 6),
			interrupt: "^C\r\n\r\n\r\n\r\n\r\n\r" + pasteOff + pasteOnOff + "\r\n",
		},
		{
			name:   "on a line taller than the terminal, on the bottom row of the screen",
			width:  20,
			height: 5,
			keys:   strings.Repeat("a", 150) + kCtrlA + strings.Repeat(kCtrlF, 90),
			before: pasteOn + "test$ " + strings.Repeat("a", 94) + up + up + "\r" + strings.Repeat(right, 19) +
				"\r\n\r" + strings.Repeat(right, 19) + "\r\n\r" + strings.Repeat(right, 16),
			interrupt: "^C\r\n\r" + pasteOff + pasteOnOff + "\r\n",
		},
		{
			name:   "on a line taller than the terminal, with its last row on the screen",
			width:  20,
			height: 5,
			keys:   strings.Repeat("a", 150) + strings.Repeat(kCtrlB, 30),
			before: pasteOn + "test$ " + strings.Repeat("a", 150) + strings.Repeat("\b", 15) + "\r" + up +
				strings.Repeat(right, 19) + strings.Repeat("\b", 13),
			interrupt: "^C\r\n\r" + pasteOff + pasteOnOff + "\r\n",
		},
		// These were recorded on 2026-12-02. bash wrote the question on a
		// row of its own below the line, and after the answer the list or
		// the line below the question (D134).
		{
			name:      "after no to the question",
			width:     80,
			inputrc:   []string{"set completion-query-items 2"},
			keys:      "ls f/\t\tn",
			before:    pasteOn + "test$ ls f/\a\r\nDisplay all 3 possibilities? (y or n)\r\ntest$ ls f/",
			interrupt: "^C" + pasteOff + pasteOnOff + "\r\n",
		},
		{
			name:      "after yes to the question",
			width:     80,
			inputrc:   []string{"set completion-query-items 2"},
			keys:      "ls f/\t\ty",
			before:    pasteOn + "test$ ls f/\a\r\nDisplay all 3 possibilities? (y or n)\r\nalpha  alps   beta   \r\ntest$ ls f/",
			interrupt: "^C" + pasteOff + pasteOnOff + "\r\n",
		},
		{
			name:      "after a key that answers nothing",
			width:     80,
			inputrc:   []string{"set completion-query-items 2"},
			keys:      "ls f/\t\tz",
			before:    pasteOn + "test$ ls f/\a\r\nDisplay all 3 possibilities? (y or n)\a",
			interrupt: "^C" + pasteOff + pasteOnOff + "\r\n",
		},
		{
			name:    "after no to the question on a line of two rows",
			width:   20,
			inputrc: []string{"set completion-query-items 2"},
			keys:    "ls f/ " + strings.Repeat("x", 20) + kCtrlA + strings.Repeat(kCtrlF, 5) + "\t\tn",
			before: pasteOn + "test$ ls f/ xxxxxxxx \rxxxxxxxxxxxx" + up + strings.Repeat("\b", 6) + strings.Repeat(right, 5) +
				"\a\r\n\r\r\nDisplay all 3 possibilities? (y or n)\r\ntest$ ls f/ xxxxxxxxxxxxxxxxxxxx" + up + "\b",
			interrupt: "^C\r\n\r" + pasteOff + pasteOnOff + "\r\n",
		},
		{
			name:    "after yes to the question on a line of two rows",
			width:   20,
			inputrc: []string{"set completion-query-items 2"},
			keys:    "ls f/ " + strings.Repeat("x", 20) + kCtrlA + strings.Repeat(kCtrlF, 5) + "\t\ty",
			before: pasteOn + "test$ ls f/ xxxxxxxx \rxxxxxxxxxxxx" + up + strings.Repeat("\b", 6) + strings.Repeat(right, 5) +
				"\a\r\n\r\r\nDisplay all 3 possibilities? (y or n)\r\nalpha  beta\r\nalps   \r\n" +
				"test$ ls f/ xxxxxxxxxxxxxxxxxxxx" + up + "\b",
			interrupt: "^C\r\n\r" + pasteOff + pasteOnOff + "\r\n",
		},
		{
			name:      "at the question before a list on a dumb terminal",
			width:     80,
			dumb:      true,
			inputrc:   []string{"set completion-query-items 2"},
			keys:      "ls f/\t\t",
			before:    "test$ ls f/\a\r\nDisplay all 3 possibilities? (y or n)",
			interrupt: "^C\r\n",
		},
		{
			name:    "in an incremental search on a dumb terminal",
			width:   80,
			dumb:    true,
			history: ": hello world",
			keys:    "abc\x12hel",
			before: "test$ abc\r(reverse-i-search)`': abc\b\b\b\b\b\b" +
				"h': : hello world" + strings.Repeat("\b", 16) +
				"e': : hello world" + strings.Repeat("\b", 16) +
				"l': : hello world" + strings.Repeat("\b", 11),
			interrupt: "\rtest$ : hello world" + strings.Repeat(" ", 19) + "\r\rtest$ : ^C\r\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			names := tc.names
			if names == nil {
				names = []string{"alpha", "alps", "beta"}
			}
			opts := feedOpts{Inputrc: tc.inputrc, Completer: filesCompleter(names...)}
			height := tc.height
			if height == 0 {
				height = 24
			}
			var (
				ev   *env
				sink *bytes.Buffer
			)
			if tc.dumb {
				ev, sink = dumbEnv(t, tc.keys+"\x03", tc.width, opts)
			} else {
				ev, sink = feedEnv(t, tc.keys+"\x03", opts)
				ev.keys.ctrl = &pasteTerminal{feedKeys: ev.keys.src.(*feedKeys), out: sink}
				ev.term.sz = fixedSize{cols: tc.width, rows: height}
				ev.term.updateDim()
				ev.promptMarker, ev.cpromptMarker = bashDumbPrompt, ""
				ev.multilineIndent = false
				// bash marks no wrapped row.
				ev.noWrapMark = true
			}
			if tc.history != "" {
				ev.history.push(tc.history)
			}
			ev.manualInterruptNewline = tc.trap
			if _, _, err := ev.readLine(tc.prompt); !errors.Is(err, ErrInterrupted) {
				t.Fatalf("readLine gave %v, want ErrInterrupted", err)
			}
			if tc.trap {
				ev.term.write("TRAP\n\n")
				ev.term.flush()
			}
			got := onlcr(sink.String())
			bash := tc.before + tc.interrupt
			gotRows, gotRow, gotCol := screenSized(got, tc.width, height, false)
			bashRows, bashRow, bashCol := screenSized(bash, tc.width, height, false)
			if !slices.Equal(gotRows, bashRows) || gotRow != bashRow || gotCol != bashCol {
				t.Errorf("rline left the screen\n%q\nwith the cursor at %d, %d, and bash left\n%q\nwith the cursor at %d, %d\nrline wrote %q",
					gotRows, gotRow, gotCol, bashRows, bashRow, bashCol, got)
			}
			tail := strings.Replace(tc.interrupt, pasteOnOff, "", 1)
			if i := strings.Index(tail, "^C"); i >= 0 {
				tail = tail[i:]
			}
			if !strings.HasSuffix(got, tail) {
				t.Errorf("rline wrote\n%q\nwhich does not end as bash ended it, with\n%q", got, tail)
			}
			if slices.Contains(ev.history.all(), tc.keys) {
				t.Errorf("the history keeps the line that Ctrl-C gave up: %q", ev.history.all())
			}
		})
	}
}

// resizingTerminal is pasteTerminal that reports a change of size once,
// after the test made one, or after every key when always is set, as the
// decoder reports one when there is no terminal to ask.
type resizingTerminal struct {
	pasteTerminal

	resized, always bool
}

func (r *resizingTerminal) resizeEvent() bool {
	was := r.resized
	r.resized = false
	return was || r.always
}

// TestAResizeAtTheQuestionDrawsTheLineAsBash checks what a change of size
// draws while the question before a list waits for its answer, and what the
// answer draws after it (D136). Each case is what bash 5.3.20
// wrote, run as bash --norc --noprofile -i under a pseudo-terminal on Linux
// amd64 on 2026-12-02, with TERM=xterm, LANG=C.UTF-8, PS1='test$ ', an
// inputrc file with set completion-query-items 2, and the files alpha, alps
// and beta in the folder f. The keys of each step were sent in one write,
// and bash wrote all it would before the next step. The kernel sent bash
// SIGWINCH for each change of size.
//
// bash cleared the row of the question, and the rows of the line above it,
// as many as the line had below its first row. It drew the prompt and the
// line from the top one, with the cursor where it was in the line. The
// question still waited, and the answer went on from the cursor in the
// line, so a list went over the rows of the line below the cursor. rline
// writes the list below the last row of the line instead, as the maintainer
// chose (D136), and a case that shows the difference says so. The
// screens are read on xterm, which cuts its rows when it gets narrower, and
// on a terminal that reflows its rows. The screen that rline shows after
// each step must be the screen that bash showed, except where a case says
// why the two differ on a terminal that reflows.
func TestAResizeAtTheQuestionDrawsTheLineAsBash(t *testing.T) {
	t.Parallel()
	const (
		pasteOnOff = "\x1b[?2004h\x1b[?2004l\r"
		up         = "\x1b[A"
		right      = "\x1b[C"
		ask        = "\r\nDisplay all 3 possibilities? (y or n)"
		askBelow   = "\r\n\r\r\nDisplay all 3 possibilities? (y or n)"
		list       = "\r\nalpha  alps   beta   \r\n"
	)
	long := "ls f/ " + strings.Repeat("x", 20)
	// C-a and five C-f put the cursor after "ls f/" on the first of two
	// rows of 20 columns.
	into := []rowStep{
		{long, long},
		{kCtrlA + strings.Repeat(kCtrlF, 5), up + strings.Repeat("\b", 6) + strings.Repeat(right, 5)},
		{"\t", "\a"},
		{"\t", askBelow},
	}
	short := []rowStep{{"ls f/", "ls f/"}, {"\t", "\a"}, {"\t", ask}}
	// The line drawn again over the question, at 10 and at 40 columns.
	narrow := "\r\x1b[K\r" + up + "\x1b[K\rtest$ " + long + up + up + "\b"
	wide := "\r\x1b[K\r" + up + "\x1b[K\rtest$ " + long + "\r" + strings.Repeat(right, 11)
	// rline ends each full row with a line break, where bash lets the
	// terminal wrap it. So a terminal that reflows joins the rows of
	// bash's line when it gets wider, and not those of rline's, and the
	// first row of rline's line stays on the screen, as D91 says.
	const joined = "a wider terminal that reflows joins bash's rows and not rline's (D91)"
	for _, tc := range []struct {
		name    string
		width   int
		steps   []rowStep
		resizes map[int][2]int
		// reflow says why the screens differ on a terminal that reflows,
		// when they do.
		reflow string
		// always reports a change of size after every key, with no change.
		always bool
		// below holds, for a step, the bytes that take the cursor from the
		// line to its last row before the list, where rline departs from
		// bash. The want of the step is these and then what bash wrote.
		below map[int]string
	}{
		{
			// Before any change of size, a key that answers nothing draws
			// nothing over the question.
			name: "one row, a key that answers nothing, y", width: 80,
			steps: append(slices.Clone(short), rowStep{"z", "\a"}, rowStep{"y", list + "test$ ls f/"}),
		},
		{
			// The keys and both Tabs come in one write, so the line is
			// not drawn before the Tab that asks. The question draws it,
			// and after that nothing is drawn over the question until the
			// answer (D134, backlog item 147).
			name: "one row, the keys and the question at once, a key that answers nothing, n", width: 80,
			steps: []rowStep{{"ls f/\t\t", "ls f/\a" + ask}, {"z", "\a"}, {"n", "\r\ntest$ ls f/"}},
		},
		{
			name: "one row, the keys and the question at once, y", width: 80,
			steps: []rowStep{{"ls f/\t\t", "ls f/\a" + ask}, {"y", list + "test$ ls f/"}},
		},
		{
			// Only a change that happened draws the line again.
			name: "one row, a change reported with no change, y", width: 80, always: true,
			steps: append(slices.Clone(short), rowStep{"y", list + "test$ ls f/"}),
		},
		{
			name: "one row, narrower, y", width: 80,
			steps:   append(slices.Clone(short), rowStep{"", "\r\x1b[K\rtest$ ls f/"}, rowStep{"y", list + "test$ ls f/"}),
			resizes: map[int][2]int{3: {40, 24}},
		},
		{
			name: "one row, narrower, n", width: 80,
			steps:   append(slices.Clone(short), rowStep{"", "\r\x1b[K\rtest$ ls f/"}, rowStep{"n", "\r\ntest$ ls f/"}),
			resizes: map[int][2]int{3: {40, 24}},
		},
		{
			name: "one row, wider, y", width: 80,
			steps:   append(slices.Clone(short), rowStep{"", "\r\x1b[K\rtest$ ls f/"}, rowStep{"y", list + "test$ ls f/"}),
			resizes: map[int][2]int{3: {100, 24}},
		},
		{
			name: "one row, two changes, y", width: 80,
			steps: append(slices.Clone(short), rowStep{"", "\r\x1b[K\rtest$ ls f/"},
				rowStep{"", "\r\x1b[K\rtest$ ls f/"}, rowStep{"y", list + "test$ ls f/"}),
			resizes: map[int][2]int{3: {40, 24}, 4: {60, 24}},
		},
		{
			name: "one row, narrower, a key that answers nothing, y", width: 80,
			steps: append(slices.Clone(short), rowStep{"", "\r\x1b[K\rtest$ ls f/"},
				rowStep{"z", "\a"}, rowStep{"y", list + "test$ ls f/"}),
			resizes: map[int][2]int{3: {40, 24}},
		},
		{
			name: "one row, narrower, Ctrl-C", width: 80,
			steps: append(slices.Clone(short), rowStep{"", "\r\x1b[K\rtest$ ls f/"},
				rowStep{"\x03", "^C" + pasteOff + pasteOnOff + "\r\n"}),
			resizes: map[int][2]int{3: {40, 24}},
		},
		{
			name: "two rows, narrower, y", width: 20,
			steps: append(slices.Clone(into), rowStep{"", narrow},
				rowStep{"y", "\r\nalpha\r\nalps\r\nbeta\r\ntest$ " + long + up + up + "\b"}),
			resizes: map[int][2]int{4: {10, 24}},
			// The cursor is on the second of four rows.
			below: map[int]string{5: "\x1b[B\x1b[B"},
		},
		{
			name: "two rows, narrower, n", width: 20,
			steps:   append(slices.Clone(into), rowStep{"", narrow}, rowStep{"n", "\r\ntest$ " + long + up + up + "\b"}),
			resizes: map[int][2]int{4: {10, 24}},
		},
		{
			name: "two rows, wider, y", width: 20,
			steps: append(slices.Clone(into), rowStep{"", wide},
				rowStep{"y", list + "test$ " + long + "\r" + strings.Repeat(right, 11)}),
			resizes: map[int][2]int{4: {40, 24}},
			reflow:  joined,
		},
		{
			// The second change draws the line as a change of size draws
			// it at any time.
			name: "two rows, narrower, wider, y", width: 20,
			steps: append(slices.Clone(into), rowStep{"", narrow},
				rowStep{"", "\r\r\n\r\n\r\x1b[K\r" + up + "\x1b[K\r" + up + "\x1b[K\r" + up + "\x1b[K\rtest$ " + long + "\r" + strings.Repeat(right, 11)},
				rowStep{"y", list + "test$ " + long + "\r" + strings.Repeat(right, 11)}),
			resizes: map[int][2]int{4: {10, 24}, 5: {40, 24}},
			reflow:  joined,
		},
		{
			name: "two rows, fewer rows, n", width: 20,
			steps: append(slices.Clone(into), rowStep{"", "\r\x1b[K\r" + up + "\x1b[K\rtest$ " + long + up + "\b"},
				rowStep{"n", "\r\ntest$ " + long + up + "\b"}),
			resizes: map[int][2]int{4: {20, 10}},
		},
		{
			name: "two rows, narrower, Ctrl-C", width: 20,
			steps: append(slices.Clone(into), rowStep{"", narrow},
				rowStep{"\x03", "^C\r\n\r\n\r" + pasteOff + pasteOnOff + "\r\n"}),
			resizes: map[int][2]int{4: {10, 24}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ev, sink := feedEnv(t, "", feedOpts{
				Inputrc:   []string{"set completion-query-items 2"},
				Completer: filesCompleter("alpha", "alps", "beta"),
			})
			size := &resizableSize{cols: tc.width, rows: 24}
			ev.term.sz = size
			ev.term.updateDim()
			ev.promptMarker, ev.cpromptMarker = bashDumbPrompt, ""
			ev.multilineIndent = false
			// bash marks no wrapped row.
			ev.noWrapMark = true
			keys := newStepKeys(tc.steps, func() int {
				ev.term.flush()
				return sink.Len()
			})
			ctrl := &resizingTerminal{pasteTerminal: pasteTerminal{feedKeys: keys.feedKeys, out: sink}, always: tc.always}
			keys.resize = func(step int) bool {
				to, ok := tc.resizes[step]
				if ok {
					size.cols, size.rows = to[0], to[1]
					ctrl.resized = true
				}
				return ok
			}
			ev.keys = newDecoder(keys)
			ev.keys.ctrl = ctrl
			_, _, _ = ev.readLine("")
			ev.term.flush()
			out := sink.String()
			// The line waits before each step, and after the last one
			// unless the last one ended the line.
			if len(keys.marks) != len(tc.steps) && len(keys.marks) != len(tc.steps)+1 {
				t.Fatalf("the line waited %d times for keys, want %d\n%q", len(keys.marks), len(tc.steps)+1, out)
			}
			marks := append(slices.Clone(keys.marks), len(out))
			for _, truncate := range []bool{true, false} {
				got := capture.NewTerminal(tc.width, 24)
				bash := capture.NewTerminal(tc.width, 24)
				got.Truncate, bash.Truncate = truncate, truncate
				_, _ = got.Write([]byte(onlcr(out[:marks[0]])))
				_, _ = bash.Write([]byte(pasteOn + "test$ "))
				differed := false
				for i, s := range tc.steps {
					if to, ok := tc.resizes[i]; ok {
						got.Resize(to[0], to[1])
						bash.Resize(to[0], to[1])
					}
					step := onlcr(out[marks[i]:marks[i+1]])
					_, _ = got.Write([]byte(step))
					_, _ = bash.Write([]byte(tc.below[i] + s.wrote))
					diff := got.Screen().Diff(bash.Screen())
					switch {
					case diff != "" && !truncate && tc.reflow != "":
						differed = true
					case diff != "":
						t.Fatalf("after step %d, %q, with Truncate %v: %s\nrline shows\n%s\nbash showed\n%s\nrline wrote %q",
							i, s.keys, truncate, diff, got.Screen(), bash.Screen(), step)
					}
				}
				if !truncate && tc.reflow != "" && !differed {
					t.Errorf("on a terminal that reflows, rline shows what bash showed now, and the case says "+
						"that they differ because %s. Take the reason out.", tc.reflow)
				}
			}
			// The first change of size at the question clears the rows as
			// bash cleared them.
			for i, s := range tc.steps {
				if _, ok := tc.resizes[i]; ok {
					clear, _, _ := strings.Cut(s.wrote, "test$")
					if step := onlcr(out[marks[i]:marks[i+1]]); !strings.HasPrefix(step, clear) {
						t.Errorf("after the change of size at step %d, rline wrote %q, which does not start "+
							"as bash cleared the rows, with %q", i, step, clear)
					}
					break
				}
			}
		})
	}
}

// TestAChangeOfTheRowsDrawsTheLineAsBash checks that a change of the rows of
// the terminal alone draws the line again, as a change of the width draws it
// (backlog item 146). Each case is what bash 5.3.20 wrote, run as
// bash --norc --noprofile -i under a pseudo-terminal on Linux amd64 on
// 2026-12-06, with TERM=xterm, LANG=C.UTF-8, PS1='test$ ', INPUTRC=/dev/null
// and a terminal of 20 columns and 24 rows. The keys of each step were sent
// in one write, and bash wrote all it would before the next step. The kernel
// sent bash SIGWINCH for each change of size.
//
// bash cleared the row of the cursor and each row of the line above it, and
// drew the prompt and the line from the first row, with the cursor where it
// was in the line. The screen does not change, so each step must also draw
// the prompt and the whole line, as bash drew them.
func TestAChangeOfTheRowsDrawsTheLineAsBash(t *testing.T) {
	t.Parallel()
	const (
		up    = "\x1b[A"
		right = "\x1b[C"
	)
	long := "ls f/ " + strings.Repeat("x", 20)
	for _, tc := range []struct {
		name  string
		steps []rowStep
		// heights are the steps that change the rows of the terminal to
		// the rows they give, with no keys.
		heights map[int]int
	}{
		{
			name: "one row",
			steps: []rowStep{
				{"ls f/", "ls f/"},
				{"", "\r\x1b[K\rtest$ ls f/"},
				{"\x02\x02", "\b\b"},
				{"", "\r\x1b[K\rtest$ ls f/\b\b"},
			},
			heights: map[int]int{1: 10, 3: 30},
		},
		{
			name: "two rows",
			steps: []rowStep{
				{long, long},
				{"", "\r\x1b[K\r" + up + "\x1b[K\rtest$ " + long},
				{"", "\r\x1b[K\r" + up + "\x1b[K\rtest$ " + long},
			},
			heights: map[int]int{1: 10, 2: 12},
		},
		{
			name: "two rows, the cursor on the first",
			steps: []rowStep{
				{long, long},
				{"", "\r\x1b[K\r" + up + "\x1b[K\rtest$ " + long},
				{kCtrlA + strings.Repeat(kCtrlF, 5), up + strings.Repeat("\b", 6) + strings.Repeat(right, 5)},
				{"", "\r\r\n\r\x1b[K\r" + up + "\x1b[K\rtest$ " + long + up + "\b"},
			},
			heights: map[int]int{1: 10, 3: 12},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ev, sink := feedEnv(t, "", feedOpts{})
			size := &resizableSize{cols: 20, rows: 24}
			ev.term.sz = size
			ev.term.updateDim()
			ev.promptMarker, ev.cpromptMarker = bashDumbPrompt, ""
			ev.multilineIndent = false
			// bash marks no wrapped row.
			ev.noWrapMark = true
			keys := newStepKeys(tc.steps, func() int {
				ev.term.flush()
				return sink.Len()
			})
			ctrl := &resizingTerminal{pasteTerminal: pasteTerminal{feedKeys: keys.feedKeys, out: sink}}
			keys.resize = func(step int) bool {
				h, ok := tc.heights[step]
				if ok {
					size.rows = h
					ctrl.resized = true
				}
				return ok
			}
			ev.keys = newDecoder(keys)
			ev.keys.ctrl = ctrl
			_, _, _ = ev.readLine("")
			ev.term.flush()
			out := sink.String()
			if len(keys.marks) != len(tc.steps)+1 {
				t.Fatalf("the line waited %d times for keys, want %d\n%q", len(keys.marks), len(tc.steps)+1, out)
			}
			// flat is what a draw writes, without escape sequences and
			// row breaks.
			flat := strings.NewReplacer("\r", "", "\n", "", "\b", "").Replace
			for _, truncate := range []bool{true, false} {
				got := capture.NewTerminal(20, 24)
				bash := capture.NewTerminal(20, 24)
				got.Truncate, bash.Truncate = truncate, truncate
				_, _ = got.Write([]byte(onlcr(out[:keys.marks[0]])))
				_, _ = bash.Write([]byte(pasteOn + "test$ "))
				for i, s := range tc.steps {
					h, resized := tc.heights[i]
					if resized {
						got.Resize(20, h)
						bash.Resize(20, h)
					}
					step := onlcr(out[keys.marks[i]:keys.marks[i+1]])
					_, _ = got.Write([]byte(step))
					_, _ = bash.Write([]byte(s.wrote))
					if diff := got.Screen().Diff(bash.Screen()); diff != "" {
						t.Fatalf("after step %d, %q, with Truncate %v: %s\nrline shows\n%s\nbash showed\n%s\nrline wrote %q",
							i, s.keys, truncate, diff, got.Screen(), bash.Screen(), step)
					}
					if resized && !strings.Contains(flat(stripEscapes(step)), flat(stripEscapes(s.wrote))) {
						t.Fatalf("after the change of the rows at step %d, rline wrote %q, which does not draw the prompt "+
							"and the line as bash drew them with %q", i, step, s.wrote)
					}
				}
			}
		})
	}
}

// TestASearchPromptGoesAfterThePromptAsBash checks where the prompt of a
// non-incremental search and of execute-named-command goes on a terminal that
// draws rows (backlog item 161). Each case is what bash 5.3.20 wrote, run as
// bash --norc --noprofile -i under a pseudo-terminal on Linux amd64 on
// 2026-12-06, with TERM=xterm, LANG=C.UTF-8, INPUTRC=/dev/null or a file
// with the lines of the case, the PS1 of the case and a terminal of 20
// columns. The history held echo one and echo two. The keys of each step were
// sent in one write, and bash wrote all it would before the next step.
//
// bash wrote the : of M-p and the ! of M-x after PS1, in place of the text of
// the line, and drew the line again after PS1 when the search ended. With
// show-mode-in-prompt on, it wrote PS1 and the : without the mode string, as
// rline writes the prompt of an incremental search without it. The screen
// that rline shows after each step must be the screen that bash showed.
//
// The cases with cont ran with PS2='> ' on 2026-12-06, and the history held
// the same two lines. bash read if true and Enter as a line, and wrote the
// : of M-p and the ! of M-x after the PS2 of the next line, and the line
// above stayed (D165). rline reads the rows as one line, which the
// function of WithContinue goes on. When the search finds an entry, rline
// puts it in place of the whole line, as point 8 of D46 says, where bash
// put it in place of the line after PS2, so no case ends a search with an
// entry found.
func TestASearchPromptGoesAfterThePromptAsBash(t *testing.T) {
	t.Parallel()
	const (
		so = "\x1b[7m"
		se = "\x1b[27m"
	)
	found := "\b\b\becho " + so + "on" + se + "e\b\b\b"
	for _, tc := range []struct {
		name string
		// prompt is the text in front of the prompt $, as PS1 had it.
		prompt  string
		inputrc []string
		// cont goes on with a line that shIncomplete says goes on, after
		// the continuation prompt "> ".
		cont  bool
		start string
		steps []rowStep
	}{
		{
			name:  "M-p, a key rubbed out, and Enter",
			start: "$ ",
			steps: []rowStep{
				{"ab", "ab"},
				{"\x1bp", "\b\b\x1b[1P:"},
				{"on", "on"},
				{"\x7f", "\b\x1b[K"},
				{"n", "n"},
				{"\r", found},
			},
		},
		{
			name:  "M-p given up with C-g",
			start: "$ ",
			steps: []rowStep{
				{"ab", "ab"},
				{"\x1bp", "\b\b\x1b[1P:"},
				{"tw", "tw"},
				{"\x07", "\a\b\b\b\x1b[1Pab"},
			},
		},
		{
			name:  "M-x given up with Rubout",
			start: "$ ",
			steps: []rowStep{
				{"ab", "ab"},
				{"\x1bx", "\b\b\x1b[1P!"},
				{"ki", "ki"},
				{"\x7f", "\b\x1b[K"},
				{"\x7f", "\b\x1b[K"},
				{"\x7f", "\bab"},
			},
		},
		{
			name:   "a prompt of two lines",
			prompt: "top\n",
			start:  "top\r\n$ ",
			steps: []rowStep{
				{"ab", "ab"},
				{"\x1bp", "\b\b\x1b[1P:"},
				{"on", "on"},
				{"\r", found},
			},
		},
		{
			name:  "M-p after PS2, given up with C-g",
			cont:  true,
			start: "$ ",
			steps: []rowStep{
				{"if true\r", "if true\r\n\x1b[?2004l\r\x1b[?2004h> "},
				{"ab", "ab"},
				{"\x1bp", "\b\b\x1b[1P:"},
				{"on", "on"},
				{"\x7f", "\b\x1b[K"},
				{"n", "n"},
				{"\x07", "\a\b\b\b\x1b[1Pab"},
			},
		},
		{
			name:  "M-x after PS2, given up with Rubout",
			cont:  true,
			start: "$ ",
			steps: []rowStep{
				{"if true\r", "if true\r\n\x1b[?2004l\r\x1b[?2004h> "},
				{"ab", "ab"},
				{"\x1bx", "\b\b\x1b[1P!"},
				{"ki", "ki"},
				{"\x7f", "\b\x1b[K"},
				{"\x7f", "\b\x1b[K"},
				{"\x7f", "\bab"},
			},
		},
		{
			// bash drew the text of the search without its prompt, and
			// then ^C (D122).
			name:  "M-p after PS2, given up with Ctrl-C",
			cont:  true,
			start: "$ ",
			steps: []rowStep{
				{"if true\r", "if true\r\n\x1b[?2004l\r\x1b[?2004h> "},
				{"ab", "ab"},
				{"\x1bp", "\b\b\x1b[1P:"},
				{"o", "o"},
				{"\x03", "\b\b\x1b[1Po^C\x1b[?2004l\r\x1b[?2004h\x1b[?2004l\r\r\n"},
			},
		},
		{
			name:    "show-mode-in-prompt",
			inputrc: []string{"set show-mode-in-prompt on"},
			start:   "@$ ",
			steps: []rowStep{
				{"ab", "ab"},
				{"\x1bp", "\r\x1b[2P$ :"},
				{"on", "on"},
				{"\r", "\r@$ echo " + so + "on" + se + "e\b\b\b"},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ev, sink := feedEnv(t, "", feedOpts{Inputrc: tc.inputrc})
			ev.term.sz = &resizableSize{cols: 20, rows: 24}
			ev.term.updateDim()
			ev.promptMarker, ev.cpromptMarker = "$ ", ""
			ev.multilineIndent = false
			ev.noWrapMark = true
			if tc.cont {
				ev.cont, ev.cpromptMarker = shIncomplete, "> "
			}
			ev.history.add("echo one")
			ev.history.add("echo two")
			keys := newStepKeys(tc.steps, func() int {
				ev.term.flush()
				return sink.Len()
			})
			ev.keys = newDecoder(keys)
			_, _, _ = ev.readLine(tc.prompt)
			ev.term.flush()
			out := sink.String()
			if len(keys.marks) != len(tc.steps)+1 && len(keys.marks) != len(tc.steps) {
				t.Fatalf("the line waited %d times for keys, want %d\n%q", len(keys.marks), len(tc.steps)+1, out)
			}
			marks := append(slices.Clone(keys.marks), len(out))
			got := capture.NewTerminal(20, 24)
			bash := capture.NewTerminal(20, 24)
			_, _ = got.Write([]byte(onlcr(out[:marks[0]])))
			_, _ = bash.Write([]byte(tc.start))
			if diff := got.Screen().Diff(bash.Screen()); diff != "" {
				t.Fatalf("before the first key: %s\nrline shows\n%s\nbash showed\n%s", diff, got.Screen(), bash.Screen())
			}
			for i, s := range tc.steps {
				step := onlcr(out[marks[i]:marks[i+1]])
				_, _ = got.Write([]byte(step))
				_, _ = bash.Write([]byte(s.wrote))
				if diff := got.Screen().Diff(bash.Screen()); diff != "" {
					t.Fatalf("after step %d, %q: %s\nrline shows\n%s\nbash showed\n%s\nrline wrote %q",
						i, s.keys, diff, got.Screen(), bash.Screen(), step)
				}
			}
		})
	}
}

// TestASearchPromptAfterPS2IsDrawnAsAPrompt checks that the : of M-p after
// the prompt of a row after the first, on a terminal that draws rows, is
// drawn in the style of the prompt, and that the highlighter does not color
// it as text (D165). The highlighter here colors all of the text red.
func TestASearchPromptAfterPS2IsDrawnAsAPrompt(t *testing.T) {
	t.Parallel()
	red := HighlighterFunc(func(l *LineStyle) { l.Style(0, len(l.Text()), "ansi-red") })
	ev, sink := feedEnv(t, "if true\rab\x1bpo", feedOpts{Highlighter: red})
	ev.term.color = true
	ev.promptMarker, ev.cpromptMarker = "$ ", "> "
	ev.cont = shIncomplete
	ev.bb.styleDef("rline-prompt", "ansi-green")
	_, _, _ = ev.readLine("")
	out, _, _ := strings.Cut(sink.String(), "^C")
	const (
		green = "\x1b[32m"
		bred  = "\x1b[91m"
	)
	if !strings.Contains(out, "> \x1b[39m"+green+":"+bred+"o") {
		t.Errorf("rline did not draw > :o with the : in the style of the prompt:\n%q", out)
	}
	if strings.Contains(out, bred+":") {
		t.Errorf("rline drew the : of the search as text of the line:\n%q", out)
	}
}

// TestASearchPromptOnTheFirstRowGoesAfterPS1 checks a non-incremental search
// that starts with the cursor on the first row of a line of two rows, on a
// terminal that draws rows. bash never shows such a row, because it reads
// the line after PS2 on its own. The first row has PS1, so the : goes after
// PS1, and the search shows its text in place of the whole line, as before
// D165. C-a takes the cursor to the start of the whole line (point 8 of
// D46).
func TestASearchPromptOnTheFirstRowGoesAfterPS1(t *testing.T) {
	t.Parallel()
	ev, sink := feedEnv(t, "", feedOpts{})
	ev.term.sz = &resizableSize{cols: 20, rows: 24}
	ev.term.updateDim()
	ev.promptMarker, ev.cpromptMarker = "$ ", "> "
	ev.multilineIndent = false
	ev.cont = shIncomplete
	keys := newStepKeys([]rowStep{{"if true\rab\x01", ""}, {"\x1bpo", ""}}, func() int {
		ev.term.flush()
		return sink.Len()
	})
	ev.keys = newDecoder(keys)
	_, _, _ = ev.readLine("")
	if len(keys.marks) < 3 {
		t.Fatalf("the line waited %d times for keys, want 3", len(keys.marks))
	}
	out := sink.String()
	rows, row, col := screenSized(onlcr(out[:keys.marks[2]]), 20, 0, false)
	if strings.TrimRight(strings.Join(rows, "|"), "|") != "$ :o" || row != 0 || col != 4 {
		t.Errorf("the screen shows %q with the cursor at %d,%d, want $ :o alone and the cursor at 0,4\n%q", rows, row, col, out)
	}
}

// TestAnArgumentDrawsItsStepsInRows checks the steps of a numeric argument
// on a terminal that draws rows (D164). Each case is what bash 5.3.20 wrote,
// run as bash --norc --noprofile -i under a pseudo-terminal on Linux amd64 on
// 2026-12-06, with TERM=xterm, LANG=C.UTF-8, PS1='$ ', HISTFILE in a folder
// of its own and a terminal of 20 columns. The inputrc file bound C-x u to
// universal-argument, and in the case of vi set editing-mode vi and
// keyseq-timeout 100. Each step was sent in one write, 400 ms after the step
// before. With all the keys of a case in one write, bash wrote the same
// bytes. None of it was read from readline's C (D47).
//
// draws holds what bash wrote for each step, cut where each draw ends, with
// the cursor where the line has it. The bytes of rline cannot be the bytes
// of bash, because the two draw rows in different ways: bash puts in and
// takes out characters with ESC [ n @ and ESC [ n P and moves right with
// ESC [ C, where rline writes each row that changed again, wipes the rest of
// it with ESC [ K, and moves from the left edge. So the test compares the
// screen after each draw. rline writes each draw to the terminal in one
// write, and a draw that changes nothing on the screen does not count.
//
// bash drew each step of the argument: (arg: 1) before the digit of an
// M-digit that starts an argument, the argument after each key that adds to
// it, and the line with PS1 before a key that ends the argument, at the Esc
// or C-x of a key sequence too. The maintainer chose on 2026-12-06 that rline
// draws them on rows too, also while keys wait. A key that is not part of the
// argument is still drawn once, when no key waits (D125), such as the Esc
// of vi that comes with a digit. So for each write of keys, rline must show
// the screens of bash that are steps of the argument, in order, and then the
// screen that bash showed at the end of the write. A step of the argument is
// a draw that shows the argument, or the draw after one. The region of the
// last case is drawn in standout, which the screen does not show, so the
// bytes of rline must hold it.
func TestAnArgumentDrawsItsStepsInRows(t *testing.T) {
	t.Parallel()
	type rowsStep struct {
		keys  string
		draws []string
	}
	for _, tc := range []struct {
		name string
		// vi edits in vi mode, and binds no C-x u.
		vi bool
		// region is what rline must write in the last step, the active
		// region between the standout sequences of xterm (backlog item
		// 199). The screen shows no colors.
		region string
		steps  []rowsStep
	}{
		{name: "M-2 and a move", steps: []rowsStep{
			{"abc", []string{"abc"}},
			{"\x1b2", []string{"\r\x1b[7@(arg: 1)\x1b[C\x1b[C\x1b[C\x1b[C", "\b\b\b\b\b\b2\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C"}},
			{"\x02", []string{"\r\x1b[7P$\x1b[C\x1b[C\x1b[C\x1b[C", "\b\b"}},
		}},
		{name: "M-3 and a character", steps: []rowsStep{
			{"\x1b3", []string{"\r(arg: 1) ", "\b\b\b3\x1b[C\x1b[C"}},
			{"x", []string{"\r$ \x1b[K", "xxx"}},
		}},
		{name: "M-- and a character", steps: []rowsStep{
			{"abc", []string{"abc"}},
			{"\x1b-", []string{"\r\x1b[7@(arg: 1)\x1b[C\x1b[C\x1b[C\x1b[C", "\b\b\b\b\b\b\x1b[1@-\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C"}},
			{"x", []string{"\r\x1b[8P$\x1b[C\x1b[C\x1b[C\x1b[C"}},
		}},
		{name: "an M-digit while an argument shows", steps: []rowsStep{
			{"\x1b1", []string{"\r(arg: 1) "}},
			{"\x1b2", []string{"\r$ \x1b[K", "\r(arg: 1) ", "\b\b2) "}},
			{"x", []string{"\r$ \x1b[K", "xxxxxxxxxxxx"}},
		}},
		{name: "a plain digit", steps: []rowsStep{
			{"\x1b1", []string{"\r(arg: 1) "}},
			{"2", []string{"\b\b2) "}},
			{"x", []string{"\r$ \x1b[K", "xxxxxxxxxxxx"}},
		}},
		{name: "M-- and a digit", steps: []rowsStep{
			{"abc", []string{"abc"}},
			{"\x1b-", []string{"\r\x1b[7@(arg: 1)\x1b[C\x1b[C\x1b[C\x1b[C", "\b\b\b\b\b\b\x1b[1@-\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C"}},
			{"3", []string{"\b\b\b\b\b\b3\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C"}},
			{"\x06", []string{"\r\x1b[8P$\x1b[C\x1b[C\x1b[C\x1b[C", "\b\b\b"}},
		}},
		{name: "Esc after an argument", steps: []rowsStep{
			{"ab", []string{"ab"}},
			{"\x1b2", []string{"\r\x1b[7@(arg: 1)\x1b[C\x1b[C\x1b[C", "\b\b\b\b\b2\x1b[C\x1b[C\x1b[C\x1b[C"}},
			{"\x1b", []string{"\r\x1b[7P$\x1b[C\x1b[C\x1b[C"}},
			{"b", []string{"\b\b"}},
		}},
		{name: "Esc and a digit after an argument", steps: []rowsStep{
			{"abc", []string{"abc"}},
			{"\x1b2", []string{"\r\x1b[7@(arg: 1)\x1b[C\x1b[C\x1b[C\x1b[C", "\b\b\b\b\b\b2\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C"}},
			{"\x1b", []string{"\r\x1b[7P$\x1b[C\x1b[C\x1b[C\x1b[C"}},
			{"4", []string{"\r\x1b[7@(arg: 2)\x1b[C\x1b[C\x1b[C\x1b[C", "\b\b\b\b\b\x1b[1@4\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C"}},
			{"\x05", []string{"\r\x1b[8P$\x1b[C\x1b[C\x1b[C\x1b[C"}},
		}},
		{name: "M-- after a digit", steps: []rowsStep{
			{"\x1b2", []string{"\r(arg: 1) ", "\b\b\b2\x1b[C\x1b[C"}},
			{"\x1b-", []string{"\r$ \x1b[K", "\r(arg: 2) ", "\r$ \x1b[K", "--"}},
			{"x", []string{"x"}},
		}},
		{name: "C-g", steps: []rowsStep{
			{"ab", []string{"ab"}},
			{"\x1b2", []string{"\r\x1b[7@(arg: 1)\x1b[C\x1b[C\x1b[C", "\b\b\b\b\b2\x1b[C\x1b[C\x1b[C\x1b[C"}},
			{"\a", []string{"\r\x1b[7P$\x1b[C\x1b[C\x1b[C", "\a"}},
		}},
		{name: "an incremental search", steps: []rowsStep{
			{"abc", []string{"abc"}},
			{"\x1b3", []string{"\r\x1b[7@(arg: 1)\x1b[C\x1b[C\x1b[C\x1b[C", "\b\b\b\b\b\b3\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C"}},
			{"\x12", []string{"\r\x1b[7P$\x1b[C\x1b[C\x1b[C\x1b[C", "\r(reverse-i-search)`': abc"}},
			{"\a", []string{"\x1b[A\r$ abc\x1b[K\r\x0a\r\x1b[K\x1b[A\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C"}},
		}},
		{name: "universal-argument twice", steps: []rowsStep{
			{"ab", []string{"ab"}},
			{"\x18u", []string{"\r\x1b[7@(arg: 4)\x1b[C\x1b[C\x1b[C"}},
			{"\x18u", []string{"\r\x1b[7P$\x1b[C\x1b[C\x1b[C", "\r\x1b[8@(arg: 16)\x1b[C\x1b[C\x1b[C"}},
			{"x", []string{"\r\x1b[8P$\x1b[C\x1b[C\x1b[C", "xxxxxxxxxxxxxxxx \r"}},
		}},
		{name: "universal-argument and a minus", steps: []rowsStep{
			{"ab", []string{"ab"}},
			{"\x18u", []string{"\r\x1b[7@(arg: 4)\x1b[C\x1b[C\x1b[C"}},
			{"-", []string{"\b\b\b\b\b\x1b[1@-1\x1b[C\x1b[C\x1b[C\x1b[C"}},
			{"2", []string{"\b\b\b\b\b2\x1b[C\x1b[C\x1b[C\x1b[C"}},
			{"\x06", []string{"\r\x1b[8P$\x1b[C\x1b[C\x1b[C", "\b\b"}},
		}},
		{name: "universal-argument and a digit", steps: []rowsStep{
			{"\x18u", []string{"\r(arg: 4) "}},
			{"3", []string{"\b\b\b3\x1b[C\x1b[C"}},
			{"x", []string{"\r$ \x1b[K", "xxx"}},
		}},
		{name: "a prefix after an argument", region: "\x1b[7mab\x1b[27m", steps: []rowsStep{
			{"ab", []string{"ab"}},
			{"\x1b2", []string{"\r\x1b[7@(arg: 1)\x1b[C\x1b[C\x1b[C", "\b\b\b\b\b2\x1b[C\x1b[C\x1b[C\x1b[C"}},
			{"\x18", []string{"\r\x1b[7P$\x1b[C\x1b[C\x1b[C"}},
			{"\x18", []string{"\b\b\x1b[7mab\x1b[27m\b\b"}},
		}},
		{name: "vi command mode", vi: true, steps: []rowsStep{
			{"abcdef", []string{"abcdef"}},
			{"\x1b2", []string{"\b", "\r\x1b[7@(arg: 1)\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C", "\r\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C2\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C"}},
			{"h", []string{"\r\x1b[7P$\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C", "\b\b"}},
			{"1", []string{"\r\x1b[7@(arg: 1)\x1b[C\x1b[C\x1b[C\x1b[C"}},
			{"2", []string{"\b\b\b\b\b\x1b[1@2\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C"}},
			{"h", []string{"\r\x1b[8P$\x1b[C\x1b[C\x1b[C\x1b[C", "\a\b\b\b"}},
		}},
	} {
		inputrc := []string{`"\C-xu": universal-argument`}
		if tc.vi {
			inputrc = []string{"set editing-mode vi", "set keyseq-timeout 100"}
		}
		for _, atOnce := range []bool{false, true} {
			name := tc.name
			steps := make([]rowStep, 0, len(tc.steps))
			for _, s := range tc.steps {
				steps = append(steps, rowStep{s.keys, strings.Join(s.draws, "")})
			}
			if atOnce {
				name += ", in one write"
				var keys strings.Builder
				for _, s := range tc.steps {
					keys.WriteString(s.keys)
				}
				steps = []rowStep{{keys.String(), ""}}
			}
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				draws := &drawLog{}
				ev, sink := feedEnv(t, "", feedOpts{Inputrc: inputrc, Out: draws})
				ev.term.sz = &resizableSize{cols: 20, rows: 24}
				ev.term.updateDim()
				ev.promptMarker, ev.cpromptMarker = "$ ", ""
				ev.multilineIndent = false
				ev.noWrapMark = true
				ev.termVars = map[string]any{
					"active-region-start-color": "\x1b[7m",
					"active-region-end-color":   "\x1b[27m",
				}
				// What the line drew reaches the terminal before the reader
				// waits, without a flush of the test: the line with PS1 at
				// an Esc that comes alone too, which the reader waits after.
				keys := newStepKeys(steps, func() int { return sink.Len() })
				ev.keys = newDecoder(keys)
				_, _, _ = ev.readLine("")
				ev.term.flush()
				out := sink.String()
				if len(keys.marks) != len(steps)+1 {
					t.Fatalf("the line waited %d times for keys, want %d\n%q", len(keys.marks), len(steps)+1, out)
				}

				// The screens of bash that rline must show in each write of
				// keys: those of the steps of the argument, and the screen
				// at the end of the write.
				bash := capture.NewTerminal(20, 24)
				_, _ = bash.Write([]byte("$ "))
				shownLast := bash.Screen()
				var want [][]capture.Screen
				var seen []capture.Screen
				add := func(scr capture.Screen) {
					if scr.Diff(shownLast) != "" {
						seen = append(seen, scr)
						shownLast = scr
					}
				}
				shown := false
				for i, s := range tc.steps {
					for _, d := range s.draws {
						_, _ = bash.Write([]byte(d))
						scr := bash.Screen()
						arg := strings.Contains(strings.Join(scr.Text, ""), "(arg:")
						if arg || shown {
							add(scr)
						}
						shown = arg
					}
					if !atOnce || i == len(tc.steps)-1 {
						add(bash.Screen())
						want = append(want, seen)
						seen = nil
					}
				}

				got := capture.NewTerminal(20, 24)
				_, _ = got.Write([]byte(onlcr(out[:keys.marks[0]])))
				last := got.Screen()
				ends := draws.ends
				for i, s := range steps {
					var shows []capture.Screen
					from := keys.marks[i]
					for _, end := range ends {
						if end <= from || end > keys.marks[i+1] {
							continue
						}
						_, _ = got.Write([]byte(onlcr(out[from:end])))
						from = end
						if scr := got.Screen(); scr.Diff(last) != "" {
							shows = append(shows, scr)
							last = scr
						}
					}
					step := out[keys.marks[i]:keys.marks[i+1]]
					for j := range max(len(shows), len(want[i])) {
						switch {
						case j >= len(shows):
							t.Fatalf("in step %d, %q, rline drew %d screens, bash drew %d, and next showed\n%s\nrline wrote %q",
								i, s.keys, len(shows), len(want[i]), shortScreen(want[i][j]), step)
						case j >= len(want[i]):
							t.Fatalf("in step %d, %q, rline drew %d screens, bash drew %d, and rline next showed\n%s\nrline wrote %q",
								i, s.keys, len(shows), len(want[i]), shortScreen(shows[j]), step)
						}
						if diff := shows[j].Diff(want[i][j]); diff != "" {
							t.Fatalf("in step %d, %q, draw %d: %s\nrline shows\n%s\nbash showed\n%s\nrline wrote %q",
								i, s.keys, j, diff, shortScreen(shows[j]), shortScreen(want[i][j]), step)
						}
					}
				}
				if tc.region != "" && !strings.Contains(out[keys.marks[len(steps)-1]:], tc.region) {
					t.Errorf("rline did not write the region as %q in the last step\n%q", tc.region, out)
				}
			})
		}
	}
}

// TestAnArgumentIsNotDrawnInRowsBeforeCtrlC checks a numeric argument that
// comes in one write with the keys before it and a Ctrl-C after it, on a
// terminal that draws rows. bash 5.3.20 was run as for
// TestAnArgumentDrawsItsStepsInRows, with an empty inputrc file, and was
// sent abc, M-2, C-b and Ctrl-C in one write on 2026-12-06. The tty sent the
// signal at once and threw away the keys before it, so bash wrote ^C after
// the prompt and drew none of the keys (D122). The steps of the argument are
// not drawn either (D164).
func TestAnArgumentIsNotDrawnInRowsBeforeCtrlC(t *testing.T) {
	t.Parallel()
	ev, sink := feedEnv(t, "", feedOpts{})
	ev.term.sz = &resizableSize{cols: 20, rows: 24}
	ev.term.updateDim()
	ev.promptMarker, ev.cpromptMarker = "$ ", ""
	ev.multilineIndent = false
	keys := newStepKeys([]rowStep{{"abc\x1b2\x02\x03", ""}}, func() int { return sink.Len() })
	ev.keys = newDecoder(keys)
	if _, _, err := ev.readLine(""); !errors.Is(err, ErrInterrupted) {
		t.Fatalf("readLine gave %v, want ErrInterrupted", err)
	}
	ev.term.flush()
	out := sink.String()
	rows, row, col := screenSized(out, 20, 24, false)
	if rows[0] != "$ ^C" || strings.Join(rows[1:], "") != "" || row != 1 || col != 0 {
		t.Errorf("the screen shows %q with the cursor at %d,%d, want $ ^C alone and the cursor at 1,0\n%q", rows, row, col, out)
	}
}

// shortScreen returns the rows of scr down to the last that shows text or
// the cursor, and the cursor, for a message.
func shortScreen(scr capture.Screen) string {
	n := scr.Row + 1
	for i, row := range scr.Text {
		if row != "" {
			n = max(n, i+1)
		}
	}
	scr.Text = scr.Text[:min(n, len(scr.Text))]
	return scr.String()
}

// drawLog notes where each write to the terminal ends, counted in bytes from
// the first write. The edit loop writes each draw in one write, so a test
// can look at the screen after each draw.
type drawLog struct {
	n    int
	ends []int
}

// Write satisfies io.Writer.
func (d *drawLog) Write(p []byte) (int, error) {
	d.n += len(p)
	d.ends = append(d.ends, d.n)
	return len(p), nil
}

// TestInterruptClosesTheCompletionMenu checks that Ctrl-C with isocline's
// menu open closes the menu, as any other key closes it, and then gives the
// line up with ^C where the cursor is (D51, D122). bash has no such menu.
// The entry that the menu showed in the line goes, as Esc takes it away.
func TestInterruptClosesTheCompletionMenu(t *testing.T) {
	t.Parallel()
	for _, keys := range []string{"ls f/\t\t", "ls f/\t\t\t", "ls f/\t\t" + kDown} {
		ev, sink := feedEnv(t, keys+"\x03", feedOpts{CompletionMenu: true, Completer: filesCompleter("alpha", "alps", "beta")})
		ev.promptMarker = "$ "
		if _, _, err := ev.readLine(""); !errors.Is(err, ErrInterrupted) {
			t.Fatalf("%q: readLine gave %v, want ErrInterrupted", keys, err)
		}
		rows, row, col := screenSized(sink.String(), 80, 24, false)
		if len(rows) == 0 || rows[0] != "$ ls f/^C" || strings.Join(rows[1:], "") != "" || row != 1 || col != 0 {
			t.Errorf("%q: the screen shows %q with the cursor at %d, %d, want %q alone and the cursor at 1, 0",
				keys, rows, row, col, "$ ls f/^C")
		}
	}
}

// moreNames returns the names of thirty files, from a10 to a24 and from b10
// to b24, which fill more than a screen of 24 rows when each is on its own
// row.
func moreNames() []string {
	var names []string
	for _, c := range "ab" {
		for i := 10; i <= 24; i++ {
			names = append(names, string(c)+strconv.Itoa(i))
		}
	}
	return names
}

// TestSetCompleterReplacesTheCompleter checks that a completer can be changed
// after the reader exists, which is what a program whose completions depend on
// something that changes while it runs needs.
func TestSetCompleterReplacesTheCompleter(t *testing.T) {
	t.Parallel()
	ev, _ := feedEnv(t, "se"+kTab+kEnter, feedOpts{})
	r := &Session{env: ev, canEdit: true}

	// Nothing is offered until a completer is set.
	if ev.completions.completer != nil {
		t.Fatal("a reader with no completer has one")
	}
	r.SetCompleter(manyWords("select", "selected"))
	line, err := r.ReadLine("")
	if err != nil {
		t.Fatalf("ReadLine: %v", err)
	}
	// The shared start went in, so the completer that was set is the one that
	// ran.
	if line != "select" {
		t.Errorf("the line is %q, want %q", line, "select")
	}

	// And it can be replaced, including with nothing.
	r.SetCompleter(nil)
	if ev.completions.completer != nil {
		t.Error("setting a nil completer left the old one in place")
	}
}

// TestAKeyThatChangesNothingDrawsNothing checks the value every editing
// operation returns: whether it changed anything, which is the only thing
// deciding whether the line is drawn again.
//
// Nothing checked it before. The operations are recorded against the C, but
// the C has no such value — it returns early instead — so the corpus cannot
// carry it, and the tests here read the line that came back rather than what
// was drawn, and the line is right either way because the position still
// moves. Making cursorLeft always answer false, or always answer true, left
// the whole suite green.
//
// Both directions matter. Always false means a key does nothing on screen
// until something else forces a redraw, with the cursor left behind. Always
// true means drawing the line again for a key that did nothing, which is the
// flicker the value exists to avoid.
//
// It is checked by adding one key to a session and comparing what was drawn
// against the same session without it, because "changed nothing" is exactly
// the claim that the extra key put nothing on the terminal.
func TestAKeyThatChangesNothingDrawsNothing(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name  string
		typed string
		key   string
		draws bool
	}{
		// Nowhere to go, so nothing should be sent at all.
		{"left at the start", kCtrlA, kLeft, false},
		{"right at the end", "", kRight, false},
		{"backspace at the start", kCtrlA, kBackspace, false},
		{"delete at the end", "", kDel, false},
		// Somewhere to go, so the screen has to follow.
		{"left with room to move", "", kLeft, true},
		{"home from the end", "", kHome, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			// No Enter ends the line: the Ctrl-C that the reader sends when
			// the keys run out ends it without a draw. An Enter would draw
			// the line once more when the one before the key left it to be
			// drawn, and the key under test would hide that by drawing it.
			const typed = "abc"
			_, _, _, without := feedSession(t, typed+test.typed, feedOpts{})
			_, _, _, with := feedSession(t, typed+test.typed+test.key, feedOpts{})
			switch {
			case test.draws && with == without:
				t.Errorf("the key drew nothing, so the screen never followed it.\nBoth drew:\n%q", without)
			case !test.draws && with != without:
				t.Errorf("the key drew something although it changed nothing.\nWithout it:\n%q\nWith it:\n%q",
					without, with)
			}
		})
	}
}

// TestHighlighterSeesTheWholeStatement checks the claim the plan rests usql's
// path on: that a statement spanning rows reaches the highlighter whole.
//
// usql accumulates a statement across reads and re-parses it every keystroke,
// because the reader it uses today hands it one line at a time. With
// WithContinue the rows are one buffer, so the highlighter is handed all of
// it and the accumulation has nothing left to do. That is the argument for
// usql dropping SetOutput rather than this package growing a string filter,
// so it is worth holding rather than asserting.
func TestHighlighterSeesTheWholeStatement(t *testing.T) {
	t.Parallel()

	// Every line the highlighter was handed, in order.
	var seen []string
	h := HighlighterFunc(func(l *LineStyle) {
		seen = append(seen, l.Text())
	})
	// Unfinished until a semicolon, which is what a SQL prompt does.
	unfinished := func(line string) bool {
		return !strings.HasSuffix(strings.TrimSpace(line), ";")
	}

	// Three rows: Enter carries on twice, and the semicolon ends it.
	line, _, _, _ := feedSession(t, "select a,"+kEnter+"b"+kEnter+"c from t;"+kEnter, feedOpts{
		Highlighter: h,
		Continue:    unfinished,
	})

	const want = "select a,\nb\nc from t;"
	if line != want {
		t.Fatalf("the line came back as %q, want %q", line, want)
	}
	if len(seen) == 0 {
		t.Fatal("the highlighter was never called")
	}
	// The last call is the one that matters: by then the whole statement is
	// in the buffer, and the highlighter is handed all of it rather than the
	// row being typed.
	last := seen[len(seen)-1]
	if last != want {
		t.Errorf("the highlighter was last handed %q, want the whole statement %q", last, want)
	}
	// And it saw the rows join rather than only ever one row.
	sawTwoRows := false
	for _, s := range seen {
		if strings.Count(s, "\n") >= 2 {
			sawTwoRows = true
			break
		}
	}
	if !sawTwoRows {
		t.Errorf("the highlighter never saw more than two rows at once, so it is being handed one row at a time: %q", seen)
	}
}

// TestTheHintAndTheMenuKeepTheirStyles checks that the layout of rows draws a
// hint in the style rline-hint, and isocline's menu in its styles, also when
// there is no highlighter and brace matching is off. Before, the rows read
// the attributes only for a highlighter or brace matching, and the hint and
// the menu showed plain (backlog item 136).
func TestTheHintAndTheMenuKeepTheirStyles(t *testing.T) {
	t.Parallel()
	// rline-hint and rline-info are ansi-darkgray.
	const darkgray = "\x1b[90m"
	for _, brace := range []bool{false, true} {
		for _, tc := range []struct {
			name, keys, want string
			opts             feedOpts
		}{
			{"a hint", "ls f/b", darkgray + "eta", feedOpts{Hints: true}},
			{"the number of an entry of the menu", "ls f/al\t", darkgray + " 2 ", feedOpts{CompletionMenu: true}},
		} {
			t.Run(fmt.Sprintf("%s, brace matching %t", tc.name, brace), func(t *testing.T) {
				t.Parallel()
				tc.opts.Completer = filesCompleter("alpha", "alps", "beta")
				ev, sink := feedEnv(t, tc.keys+kEnter, tc.opts)
				ev.braceMatching = brace
				ev.term.color = true
				ev.term.palette = ansi.PaletteANSI16
				for _, st := range defaultStyles {
					ev.bb.styleDef(st[0], st[1])
				}
				ev.runEditLoop(&editor.Editor{Opts: ev.opts, TermW: 80, CurRows: 1})
				ev.term.flush()
				if out := sink.String(); !strings.Contains(out, tc.want) {
					t.Errorf("rline wrote no %q:\n%q", tc.want, out)
				}
			})
		}
	}
}

// TestHintsCanBeTurnedOff checks the switch in the direction a user would
// notice.
//
// Seven tests exercise hints being on and none exercised them being off, so
// the guard that honours the switch could be removed entirely and the whole
// suite stayed green. Tests that all point the same way look like coverage
// of a switch and are coverage of one of its positions.
func TestHintsCanBeTurnedOff(t *testing.T) {
	t.Parallel()
	const typed = "sel"
	words := manyWords("select", "settle")

	_, _, _, on := feedSession(t, typed+kEnter, feedOpts{Completer: words, Hints: true})
	if drawn := stripEscapes(on); !strings.Contains(drawn, "select") {
		t.Fatalf("with hints on the suggestion was never drawn, so this test "+
			"cannot tell the two apart\ndrawn: %s", drawn)
	}

	_, _, _, off := feedSession(t, typed+kEnter, feedOpts{Completer: words})
	if drawn := stripEscapes(off); strings.Contains(drawn, "select") {
		t.Errorf("with hints off the suggestion was drawn anyway\ndrawn: %s", drawn)
	}
}

// TestBraceMatchingDrawsTheMatch checks that a matching brace is drawn
// differently from the text around it.
//
// Nothing asserted this. The menu recording notices brace matching being
// wrongly on, which is the opposite direction and is why it felt covered:
// emptying the set of pairs, so that nothing ever matches, left the whole
// suite green.
//
// The assertion is that the drawing changes rather than that a particular
// style is used, because which style is bbcode's business and is recorded
// against the C elsewhere. What is being pinned here is that the switch
// reaches the drawing at all.
func TestBraceMatchingDrawsTheMatch(t *testing.T) {
	t.Parallel()

	// The driven harness builds a terminal with no colour, which is right
	// for reading the text it drew and no use for seeing an attribute. So
	// this builds its own with colour on.
	//
	// That harness asks for no colour by writing termOptions{Sizer: ...},
	// which mentions a sizer and nothing else. Since the switches went
	// positive, an unset Color means off, so the literal is asking for
	// something by saying nothing and the request has no line to point at.
	// This one says Color: true for that reason as much as for the colour.
	drawnWith := func(matching bool) string {
		var sink bytes.Buffer
		tm := newTerm(&sink, termOptions{Color: true, Sizer: fixedSize{cols: 80, rows: 24}})
		bb := newBBCode(tm)
		for _, s := range defaultStyles {
			bb.styleDef(s[0], s[1])
		}
		ev := &env{
			term:          tm,
			bb:            bb,
			promptMarker:  "> ",
			cpromptMarker: "> ",
			opts:          editor.EditOptions{MatchPairs: DefaultMatchPairs},
			braceMatching: matching,
		}
		e := &editor.Editor{TermW: 80, CurRows: 1}
		e.Input.Replace("(x)")
		// Just after the closing brace. A brace counts as under the cursor
		// when the cursor is the position after it, which is what
		// highlightMatchBraces means by i == cursorPos-1, so a cursor sitting
		// on the brace itself matches nothing. An earlier version of this
		// test used 2 and failed, and the case was wrong rather than the code.
		e.Pos = 3
		ev.refresh(e)
		tm.flush()
		return sink.String()
	}

	on, off := drawnWith(true), drawnWith(false)
	if on == off {
		t.Errorf("a matching brace was drawn the same as the text around it, so "+
			"brace matching reaches nothing\ndrawn: %q", on)
	}
}

// TestSessionMatchesReadline replays each case that tools/probe-readline.c
// recorded from GNU readline 8.3 through the whole loop: the decoder, the
// keymap, the line and the editor. The package internal/readline checks each
// key against the recording. This checks that the keys reach the commands
// and the line reaches the editor, so it compares the line and the cursor at
// the end of each case.
//
// It runs in the readline configuration of D45: no rows, no hints, no brace
// insertion and no highlighting, which readline does not have.
func TestSessionMatchesReadline(t *testing.T) {
	// tilde-expand reads HOME, and the probe set it to /home/probe.
	t.Setenv("HOME", "/home/probe")
	const path = "testdata/readline-emacs.txt"
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}
	type rlCase struct {
		name    string
		history []string
		binds   map[string]inputrc.Bind
		keys    []string
		line    string
		point   int
		done    bool
		words   []string
		listed  []string
		rc      []string
		printed []string
	}
	var cases []*rlCase
	at := func(name string) *rlCase {
		if len(cases) == 0 || cases[len(cases)-1].name != name {
			cases = append(cases, &rlCase{name: name, binds: map[string]inputrc.Bind{}})
		}
		return cases[len(cases)-1]
	}
	text := func(h string) string {
		if h == "-" {
			return ""
		}
		return string(mustHex(t, h))
	}
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n")[1:] {
		f := strings.Fields(line)
		switch {
		case len(f) == 3 && f[0] == "history":
			c := at(f[1])
			c.history = append(c.history, text(f[2]))
		case len(f) == 4 && f[0] == "bind":
			at(f[1]).binds[inputrc.Unescape(text(f[3]))] = inputrc.Bind{Action: f[2]}
		case len(f) == 3 && f[0] == "rc":
			c := at(f[1])
			c.rc = append(c.rc, text(f[2]))
		case len(f) == 3 && f[0] == "prompt":
			// internal/readline compares the prompts. Here only the line
			// and the cursor are.
		case len(f) == 3 && f[0] == "out":
			// internal/readline compares what the commands print. Here the
			// first line of it has to be drawn.
			if c := at(f[1]); !c.done {
				first, _, _ := strings.Cut(strings.TrimLeft(text(f[2]), "\r\n"), "\n")
				c.printed = append(c.printed, first)
			}
		case len(f) >= 2 && (f[0] == "words" || f[0] == "list"):
			c := at(f[1])
			for _, h := range f[2:] {
				if f[0] == "words" {
					c.words = append(c.words, text(h))
				} else if !c.done {
					c.listed = append(c.listed, text(h))
				}
			}
		case len(f) == 6:
			c := at(f[0])
			if c.done {
				continue
			}
			keys := text(f[5])
			if f[1] != "-" {
				keys = text(f[1])
			}
			c.keys = append(c.keys, keys)
			c.line, c.point, c.done = text(f[5]), mustInt(t, f[2]), f[4] == "1"
		default:
			t.Fatalf("%s: cannot read %q", path, line)
		}
	}
	if len(cases) < 60 {
		t.Fatalf("%s holds %d cases, expected at least 60", path, len(cases))
	}
	for _, c := range cases {
		binds := c.binds
		// Typing pauses between the keys, as it does between the steps of the
		// probe, so that the decoder does not join the end of one key to the
		// start of the next.
		keys := ""
		pauses := map[int]bool{}
		for _, k := range c.keys {
			pauses[len(keys)] = true
			keys += k
		}
		if !c.done {
			// Enter hands the line back as it stands, so that it can be
			// compared.
			pauses[len(keys)] = true
			keys += kEnter
		}
		ev, sink := feedEnv(t, keys, feedOpts{ZeroIsKey: true, Pauses: pauses, Completer: wordsCompleter(c.words)})
		ev.keymap = emacsKeymap()
		bindAll(ev.keymap, binds)
		if c.rc != nil {
			// The lines go through the Session's own reading of an inputrc
			// file, with the case's bindings before them.
			rc := ""
			for seq, b := range c.binds {
				rc += fmt.Sprintf("\"%s\": %s\n", inputrc.Escape(seq), b.Action)
			}
			rc += strings.Join(c.rc, "\n") + "\n"
			path := filepath.Join(t.TempDir(), "inputrc")
			if err := os.WriteFile(path, []byte(rc), 0o600); err != nil {
				t.Fatal(err)
			}
			ev.readInputrc(&config{inputrcFile: path, appName: "rline-probe"})
			if len(ev.notices) > 0 {
				t.Errorf("%s: the notices are %q", c.name, ev.notices)
			}
		}
		ev.multiline = false
		ev.opts.AutoPair = false
		// The probe has no prompt, and next-screen-line counts the prompt.
		ev.promptMarker = ""
		for _, h := range c.history {
			ev.history.push(h)
		}
		e := &editor.Editor{Opts: ev.opts, TermW: 80, CurRows: 1}
		ended := ev.runEditLoop(e)
		if c.done {
			// readline handed the line back, by accept-line or at the end of
			// the input.
			if ended != key.Enter && ended != key.CtrlD {
				t.Errorf("%s: the line was ended by %#x, want Enter or Ctrl-D", c.name, ended)
			}
			continue
		}
		if ended != key.Enter {
			t.Errorf("%s: the line was ended by %#x, want Enter", c.name, ended)
			continue
		}
		if got := e.Input.String(); got != c.line || e.Pos != c.point {
			t.Errorf("%s: the line is %q with the cursor at %d, and readline left %q with the cursor at %d",
				c.name, got, e.Pos, c.line, c.point)
		}
		ev.term.flush()
		for _, w := range c.listed {
			if !strings.Contains(sink.String(), w) {
				t.Errorf("%s: readline listed %q, and it was never drawn", c.name, w)
			}
		}
		for _, w := range c.printed {
			if !strings.Contains(sink.String(), w) {
				t.Errorf("%s: readline printed %q, and it was never drawn", c.name, w)
			}
		}
	}
}

// wordsCompleter completes the word before the cursor from words, as the
// probe's completion function does. A word ends at readline's default word
// break characters, and a single completion is followed by a space.
func wordsCompleter(words []string) Completer {
	if words == nil {
		return nil
	}
	return CompleterFunc(func(c *Completion, prefix string) {
		start := strings.LastIndexAny(prefix, " \t\n\"\\'`@$><=;|&{(") + 1
		for _, w := range words {
			if strings.HasPrefix(w, prefix[start:]) {
				c.AddCandidate(Candidate{Replacement: w, DeleteBefore: len(prefix) - start, Suffix: " "})
			}
		}
	})
}

// testInputrc is an inputrc file for the tests: a macro, bindings in two
// keymaps, bindings behind $if, a variable that rline reads, one it does not
// know, and a command that it does not have.
const testInputrc = `set show-all-if-ambiguous on
set no-such-variable on
"\C-xa": "hello "
"\C-xq": no-such-command
set keymap emacs-ctlx
"y": capitalize-word
set keymap emacs
$if rline
"\C-xz": unix-line-discard
$endif
$if other
"\C-xw": kill-line
$endif
`

// TestSessionReadsInputrc checks that the bindings, the macros and the
// variables of an inputrc file reach the keys, and that what rline does not
// support is listed (D41, D43, D108).
func TestSessionReadsInputrc(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "inputrc")
	if err := os.WriteFile(path, []byte(testInputrc), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name, keys, want string
	}{
		{"a macro types its text", "\x18a\x18a" + kEnter, "hello hello "},
		{"a binding in the Ctrl-X keymap", "abc" + kCtrlA + "\x18y" + kEnter, "Abc"},
		{"a binding for this program", "abc\x18z" + kEnter, ""},
		{"a binding for another program", "abc\x18w" + kEnter, "abc"},
		{"the defaults stay", "abc" + kCtrlA + kCtrlK + kEnter, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			ev, _ := feedEnv(t, test.keys, feedOpts{})
			ev.readInputrc(&config{inputrcFile: path, appName: DefaultAppName})
			e := &editor.Editor{Opts: ev.opts, TermW: 80, CurRows: 1}
			ev.runEditLoop(e)
			if got := e.Input.String(); got != test.want {
				t.Errorf("the line is %q, want %q", got, test.want)
			}
		})
	}

	// show-all-if-ambiguous lists the completions at the first Tab.
	ev, sink := feedEnv(t, "x"+kTab+kEnter, feedOpts{Completer: manyWords(wordsStartingWith("x", 5)...)})
	ev.readInputrc(&config{inputrcFile: path, appName: DefaultAppName})
	ev.runEditLoop(&editor.Editor{Opts: ev.opts, TermW: 80, CurRows: 1})
	ev.term.flush()
	if !strings.Contains(stripEscapes(sink.String()), "x4-004") {
		t.Errorf("show-all-if-ambiguous did not list the completions at once\ndrawn: %q", sink.String())
	}

	// readline has no variable no-such-variable, and bash 5.3 reports its
	// line as one it cannot parse (D108). It comes first, as the faults of
	// the parser do (D104).
	want := []string{
		path + ": line 2: no-such-variable: unknown variable name",
		"the command no-such-command is not supported",
	}
	if !slices.Equal(ev.notices, want) {
		t.Errorf("the notices are %q, want %q", ev.notices, want)
	}
}

// faultyInputrc writes an inputrc file with lines that readline cannot
// parse, and a file that it includes with one more, into a new directory.
// It returns the name of the file, and the notices that the lines must give.
//
// bash 5.3.20, run on 2026-11-30 with bind -f, and with INPUTRC, naming a
// file with these lines, printed "readline: " and then these notices, and
// nothing for line 11, which binds \C-x, the key before the space, without a
// word. rline leaves out "readline: ".
func faultyInputrc(t *testing.T) (string, []string) {
	t.Helper()
	dir := t.TempDir()
	file, inc := filepath.Join(dir, "inputrc"), filepath.Join(dir, "included")
	lines := []string{
		"# a comment",
		`"\C-xa": end-of-line`,
		`"\C-xb end-of-line`,
		"set editing-mode nothing",
		"$else",
		"$endif",
		`"\C-xc": "abc`,
		"set keymap nothing",
		`"\C-xf": end-of-line`,
		"$foo",
		`\C-xd end-of-line`,
		"set no-such-variable on",
		"$include " + inc,
		"set bell-style none",
	}
	if err := os.WriteFile(file, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(inc, []byte("set comment-begin\n\"\\C-xe\": end-of-line\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return file, []string{
		file + `: line 3: "\C-xb end-of-line: no closing ` + "`" + `"' in key binding`,
		file + ": line 4: editing-mode: could not set value to `nothing'",
		file + ": line 5: $else found without matching $if",
		file + ": line 6: $endif without matching $if",
		file + ": line 7: `\"abc': missing closing quote for macro",
		file + ": line 8: keymap: could not set value to `nothing'",
		file + ": line 10: foo: unknown parser directive",
		file + ": line 12: no-such-variable: unknown variable name",
		inc + ": line 1: comment-begin: could not set value to `'",
	}
}

// checkFaultyInputrc checks that the lines of faultyInputrc that readline
// can parse apply, as they did in bash: the lines around the faults, the
// binding after the keymap that readline does not have, which goes to the
// keymap in use, the line with a space after its key name, which binds the
// key before the space, and the line of the included file after its fault.
func checkFaultyInputrc(t *testing.T, p *Prompt) {
	t.Helper()
	if got := p.Variables()["bell-style"]; got != "none" {
		t.Errorf("the line after the faults set bell-style to %q, want none", got)
	}
	if got := p.Variables()["comment-begin"]; got != "#" {
		t.Errorf("comment-begin is %q after a line that set it to nothing, want readline's #", got)
	}
	if _, ok := p.Variables()["no-such-variable"]; ok {
		t.Error("a variable that readline does not have has a value")
	}
	all, err := p.Bindings("emacs")
	if err != nil {
		t.Fatal(err)
	}
	for _, keys := range []string{`\C-xa`, `\C-xe`, `\C-xf`, `\C-x`} {
		if b := (Binding{Keys: keys, Command: "end-of-line"}); !slices.Contains(all, b) {
			t.Errorf("the file did not bind %s to %s", b.Keys, b.Command)
		}
	}
	for _, b := range all {
		if b.Keys == `\C-xd` {
			t.Errorf("a line with a space after the key name \\C-x bound %s, and readline binds \\C-x", b.Keys)
		}
	}
}

// TestInputrcFileNamesTheLineAtFault checks that each line of the file of
// WithInputrcFile, and of a file that it includes, that cannot be parsed is
// a notice, in the form and the words in which readline reports such a
// line, that the lines after it still apply, and that New still succeeds
// (D104, D108).
func TestInputrcFileNamesTheLineAtFault(t *testing.T) {
	t.Parallel()
	file, want := faultyInputrc(t)
	p, err := New(WithInputrcFile(file), WithStdin(strings.NewReader("")), WithStdout(&bytes.Buffer{}))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()
	if n := p.Notices(); !slices.Equal(n, want) {
		t.Errorf("the notices are\n%q\nwant\n%q", n, want)
	}
	checkFaultyInputrc(t, p)
}

// TestUsersInputrcNamesTheLineAtFault checks that the file of
// WithUserInputrc gives the same notices as that of WithInputrcFile, with
// the name that $INPUTRC gives it (D108).
func TestUsersInputrcNamesTheLineAtFault(t *testing.T) {
	file, want := faultyInputrc(t)
	t.Setenv("INPUTRC", file)
	p, err := New(WithUserInputrc(true), WithStdin(strings.NewReader("")), WithStdout(&bytes.Buffer{}))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()
	if n := p.Notices(); !slices.Equal(n, want) {
		t.Errorf("the notices are\n%q\nwant\n%q", n, want)
	}
	checkFaultyInputrc(t, p)
}

// TestInputrcLinesNameAnIncludedFile checks that a fault of a file that a
// line of WithInputrcLines includes names that file and its own line, and
// not the lines of the program (D108).
func TestInputrcLinesNameAnIncludedFile(t *testing.T) {
	t.Parallel()
	file, want := faultyInputrc(t)
	ev, _ := feedEnv(t, "", feedOpts{})
	ev.readInputrc(&config{appName: DefaultAppName, inputrcLines: []string{
		"set comment-begin --",
		"$include " + file,
	}})
	if !slices.Equal(ev.notices, want) {
		t.Errorf("the notices are\n%q\nwant\n%q", ev.notices, want)
	}
}

// TestIncludeThatCannotBeReadIsSilent checks that an $include of a file that
// cannot be read gives no notice, and that the lines after it still apply:
// a file that is missing, and a directory, which can be opened and not read.
// bash 5.3.20 printed nothing for either on 2026-11-30, and applied the line
// after it (D109).
func TestIncludeThatCannotBeReadIsSilent(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for _, inc := range []string{filepath.Join(dir, "missing"), dir} {
		file := filepath.Join(t.TempDir(), "inputrc")
		text := "$include " + inc + "\nset bell-style none\n"
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		ev, _ := feedEnv(t, "", feedOpts{})
		ev.readInputrc(&config{inputrcFile: file, appName: DefaultAppName})
		if len(ev.notices) != 0 {
			t.Errorf("$include %s gave the notices %q, want none", inc, ev.notices)
		}
		if got := ev.vars["bell-style"]; got != "none" {
			t.Errorf("the line after $include %s set bell-style to %v, want none", inc, got)
		}
	}
}

// TestIncludeOfItselfIsANotice checks that a file that includes itself is
// one notice, at the line of the $include, once inputrc has followed the
// $include 16 levels deep, and that the line after it still applies. readline
// has no limit: bash 5.3.20 ended with a segmentation fault on such a file on
// 2026-11-30 (D109).
func TestIncludeOfItselfIsANotice(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "inputrc")
	if err := os.WriteFile(file, []byte("$include "+file+"\nset bell-style none\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ev, _ := feedEnv(t, "", feedOpts{})
	ev.readInputrc(&config{inputrcFile: file, appName: DefaultAppName})
	want := []string{file + ": line 1: " + inputrc.ErrIncludeTooDeep.Error()}
	if !slices.Equal(ev.notices, want) {
		t.Errorf("the notices are %q, want %q", ev.notices, want)
	}
	if got := ev.vars["bell-style"]; got != "none" {
		t.Errorf("the line after the $include set bell-style to %v, want none", got)
	}
}

// TestUnreadableInputrcIsANotice checks that an inputrc file that cannot be
// read is one notice, and that New still succeeds: a file that is missing,
// and a directory, which can be opened and not read.
func TestUnreadableInputrcIsANotice(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for _, file := range []string{filepath.Join(dir, "missing"), dir} {
		p, err := New(WithInputrcFile(file), WithStdin(strings.NewReader("")), WithStdout(&bytes.Buffer{}))
		if err != nil {
			t.Fatal(err)
		}
		n := p.Notices()
		if len(n) != 1 || !strings.Contains(n[0], file) {
			t.Errorf("reading %s gave the notices %q, want one that names it", file, n)
		}
		_ = p.Close()
	}
}

// TestSessionReadsTheUsersInputrc checks that WithUserInputrc reads the file
// that $INPUTRC names, as readline does, and that nothing is read without it.
func TestSessionReadsTheUsersInputrc(t *testing.T) {
	path := filepath.Join(t.TempDir(), "inputrc")
	if err := os.WriteFile(path, []byte(testInputrc), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("INPUTRC", path)
	for _, read := range []bool{true, false} {
		p, err := New(WithUserInputrc(read), WithStdin(strings.NewReader("")), WithStdout(&bytes.Buffer{}))
		if err != nil {
			t.Fatal(err)
		}
		if got := len(p.Notices()) > 0; got != read {
			t.Errorf("with WithUserInputrc(%v) the notices are %q", read, p.Notices())
		}
		_ = p.Close()
	}

	// When $INPUTRC names a file that is missing, readline reads nothing,
	// and does not go on to ~/.inputrc. The home here holds one that the
	// search would find, and that would give a notice.
	home := t.TempDir()
	// Windows names the file _inputrc, as readline does there.
	name := ".inputrc"
	if runtime.GOOS == "windows" {
		name = "_inputrc"
	}
	if err := os.WriteFile(filepath.Join(home, name), []byte(testInputrc), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("INPUTRC", filepath.Join(home, "missing"))
	p, err := New(WithUserInputrc(true), WithStdin(strings.NewReader("")), WithStdout(&bytes.Buffer{}))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()
	if n := p.Notices(); len(n) > 0 {
		t.Errorf("with $INPUTRC naming a missing file, ~/.inputrc was read: the notices are %q", n)
	}
	// Without $INPUTRC, ~/.inputrc is the one read.
	t.Setenv("INPUTRC", "")
	q, err := New(WithUserInputrc(true), WithStdin(strings.NewReader("")), WithStdout(&bytes.Buffer{}))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = q.Close() }()
	if len(q.Notices()) == 0 {
		t.Error("with no $INPUTRC, ~/.inputrc was not read")
	}
}

// TestViMode checks that WithViMode edits as vi does, and that a line that
// switches the mode leaves the next line in that mode, as readline does.
func TestViMode(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, keys, want string
	}{
		{"typing goes in as in emacs", "abc" + kEnter, "abc"},
		{"esc and x delete in command mode", "abc" + kEsc + "0x" + kEnter, "bc"},
		{"dw deletes a word", "one two" + kEsc + "0dw" + kEnter, "two"},
		{"an arrow still moves in insert mode", "ac" + kLeft + "b" + kEnter, "abc"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			ev, _ := feedEnv(t, test.keys, feedOpts{})
			ev.viMode = true
			e := &editor.Editor{Opts: ev.opts, TermW: 80, CurRows: 1}
			ev.runEditLoop(e)
			if got := e.Input.String(); got != test.want {
				t.Errorf("the line is %q, want %q", got, test.want)
			}
		})
	}

	// Ctrl-E in command mode switches to emacs, and the next line starts
	// there: Ctrl-A goes to the start instead of being typed.
	ev, _ := feedEnv(t, "x"+kEsc+"\x05"+kEnter+"bc"+kCtrlA+"a"+kEnter, feedOpts{})
	ev.viMode = true
	ev.runEditLoop(&editor.Editor{Opts: ev.opts, TermW: 80, CurRows: 1})
	if ev.viMode {
		t.Fatal("the line switched to emacs, and the Session kept vi")
	}
	e := &editor.Editor{Opts: ev.opts, TermW: 80, CurRows: 1}
	ev.runEditLoop(e)
	if got := e.Input.String(); got != "abc" {
		t.Errorf("the second line is %q, want %q", got, "abc")
	}
}

// TestModeStringInThePrompt checks show-mode-in-prompt (D53): the mode string
// of the editing mode goes in front of the prompt, and changes with the mode.
func TestModeStringInThePrompt(t *testing.T) {
	t.Parallel()
	on := map[string]any{"show-mode-in-prompt": true}
	for _, test := range []struct {
		name   string
		vars   map[string]any
		vi     bool
		keys   string
		first  string
		want   []string
		absent []string
	}{
		{"off by default", nil, true, "a" + kEnter, "> ", nil, []string{"(ins)", "@"}},
		{"emacs shows @", on, false, "a" + kEnter, "@> ", []string{"@> a"}, nil},
		{"vi starts in insert mode", on, true, "a" + kEnter, "(ins)> ", []string{"(ins)> a"}, []string{"(cmd)"}},
		{"Esc shows command mode", on, true, "a" + kEsc + kPause + kEnter, "(ins)> ", []string{"(cmd)> a"}, nil},
		{"the strings come from the file", map[string]any{
			"show-mode-in-prompt": true,
			"vi-ins-mode-string":  "I:",
			"vi-cmd-mode-string":  `\e[1mC\e[m:`,
		}, true, "a" + kEsc + kPause + kEnter, "I:> ", []string{"C:> a"}, []string{"(ins)", "(cmd)"}},
		{"a search prompt has no mode", on, false, "a\x12\x07" + kEnter, "@> ", []string{"(reverse-i-search)"}, []string{"@(reverse"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			ev, sink := feedEnv(t, test.keys, feedOpts{})
			ev.vars, ev.viMode = test.vars, test.vi
			ev.editLine("")
			ev.term.flush()
			drawn := stripEscapes(sink.String())
			// The prompt is written once, and a draw after that moves past it
			// (D90), so what a row shows is read off the screen as well.
			screen := strings.Join(screenOf(sink.String(), 80), "\n")
			// The first prompt, drawn before any key, already holds the mode.
			if !strings.HasPrefix(drawn, test.first) {
				t.Errorf("the first prompt is not %q\ndrawn: %q", test.first, drawn)
			}
			for _, w := range test.want {
				if !strings.Contains(drawn, w) && !strings.Contains(screen, w) {
					t.Errorf("%q was not drawn\ndrawn: %q\nscreen: %q", w, drawn, screen)
				}
			}
			for _, a := range test.absent {
				if strings.Contains(drawn, a) {
					t.Errorf("%q was drawn\ndrawn: %q", a, drawn)
				}
			}
		})
	}
}

// TestModeStringHidesWhatIsBetweenOneAndTwo checks that what a mode string
// holds between the bytes 1 and 2 goes to the terminal and takes no column,
// as readline reads them, so that a cursor shape can be set from the
// inputrc file (D53).
func TestModeStringHidesWhatIsBetweenOneAndTwo(t *testing.T) {
	t.Parallel()
	ev, sink := feedEnv(t, "ab"+kEnter, feedOpts{})
	ev.viMode = true
	ev.vars = map[string]any{
		"show-mode-in-prompt": true,
		"vi-ins-mode-string":  `\1\e[6 q\2I`,
	}
	ev.editLine("")
	ev.term.flush()
	out := sink.String()
	if !strings.Contains(out, "\x1b[6 qI> ") {
		t.Errorf("the cursor sequence and the mode were not drawn\nout: %q", out)
	}
	if strings.ContainsAny(out, "\x01\x02") {
		t.Errorf("the bytes 1 and 2 reached the terminal\nout: %q", out)
	}
	e := &editor.Editor{TermW: 80}
	if got, _ := ev.promptWidth(e, false); got != len("I> ") {
		t.Errorf("the prompt is %d columns, want %d", got, len("I> "))
	}
}

// TestModeStringLinesUpTheRows checks that the rows after the first line up
// under the text of the first, past the mode string (D53).
func TestModeStringLinesUpTheRows(t *testing.T) {
	t.Parallel()
	ev, sink := feedEnv(t, "a"+kEnter+"b"+kEnter, feedOpts{
		Continue: func(s string) bool { return !strings.HasSuffix(s, "b") },
	})
	ev.vars = map[string]any{"show-mode-in-prompt": true, "emacs-mode-string": "EM"}
	ev.editLine("")
	ev.term.flush()
	// The prompt is written once (D90), so the rows are read off the screen.
	if screen := screenOf(sink.String(), 80); !slices.Equal(screen, []string{"EM> a", "  > b"}) {
		t.Errorf("the second row does not line up under the first\nscreen: %q", screen)
	}
}

// testCommands are the program's own commands that TestProgramCommands binds.
func testCommands() map[string]Command {
	return map[string]Command{
		"test-upcase": CommandFunc(func(l *Line) {
			l.Replace(strings.ToUpper(l.Text()), l.Cursor())
		}),
		"test-repeat": CommandFunc(func(l *Line) {
			l.Insert(strings.Repeat(string(rune(l.Key()&0xff)), l.Count()))
		}),
		"test-finish": CommandFunc(func(l *Line) {
			l.Insert(";")
			l.AcceptLine()
		}),
	}
}

// TestProgramCommands checks that a command of the program's own runs from a
// key that an inputrc file binds to it, and from execute-named-command, and
// that it sees the line, the count and the key and changes the line (D58).
func TestProgramCommands(t *testing.T) {
	t.Parallel()
	binds := map[string]inputrc.Bind{
		"\x18u": {Action: "test-upcase"},
		"\x18r": {Action: "test-repeat"},
		"\x18f": {Action: "test-finish"},
	}
	for _, test := range []struct {
		name  string
		keys  string
		want  string
		point int
		end   key.Code
	}{
		{"a bound key runs it", "ab\x18u" + kEnter, "AB", 2, key.Enter},
		{"the cursor stays where the command put it", "ab" + kCtrlA + "\x18u" + kEnter, "AB", 0, key.Enter},
		{"it sees the count and the key", "\x1b3\x18r" + kEnter, "rrr", 3, key.Enter},
		{"undo takes it back in one step", "ab\x18u" + kUndo + kEnter, "ab", 2, key.Enter},
		{"it can finish the line", "ab\x18f", "ab;", 3, key.Enter},
		{"execute-named-command finds it", "ab\x1bxtest-upcase\r" + kEnter, "AB", 2, key.Enter},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			ev, _ := feedEnv(t, test.keys, feedOpts{})
			ev.commands = testCommands()
			ev.keymap = emacsKeymap()
			bindAll(ev.keymap, binds)
			e := &editor.Editor{Opts: ev.opts, TermW: 80, CurRows: 1}
			end := ev.runEditLoop(e)
			if got := e.Input.String(); got != test.want || e.Pos != test.point || end != test.end {
				t.Errorf("the line is %q at %d, ended by %08x, want %q at %d, ended by %08x",
					got, e.Pos, end, test.want, test.point, test.end)
			}
		})
	}
}

// TestProgramCommandRingsTheBell checks Line.Bell (D58).
func TestProgramCommandRingsTheBell(t *testing.T) {
	t.Parallel()
	ev, _ := feedEnv(t, "", feedOpts{})
	rl := readline.New(nil, nil)
	ev.runCommand(nil, rl, CommandFunc(func(l *Line) { l.Bell() }), 'x')
	if rl.Bells() != 1 {
		t.Errorf("the bell rang %d times, want once", rl.Bells())
	}
	ev.runCommand(nil, rl, CommandFunc(func(*Line) {}), 'x')
	if rl.Bells() != 1 {
		t.Errorf("a command that changed nothing rang the bell")
	}
}

// TestWithCommandRefusesANameInUse checks that a program cannot add a
// command that readline or rline already has (D58), and that an inputrc
// file that binds a command of the program's gives no notice.
func TestWithCommandRefusesANameInUse(t *testing.T) {
	t.Parallel()
	cmd := CommandFunc(func(*Line) {})
	for _, name := range []string{"accept-line", "rline-help"} {
		_, err := New(WithCommand(name, cmd), WithStdin(strings.NewReader("")), WithStdout(&bytes.Buffer{}))
		if !errors.Is(err, ErrCommandExists) {
			t.Errorf("WithCommand(%q) gave %v, want ErrCommandExists", name, err)
		}
	}
	rc := filepath.Join(t.TempDir(), "inputrc")
	if err := os.WriteFile(rc, []byte(`"\C-xu": test-upcase`+"\n"+`"\C-xv": test-missing`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := New(WithCommand("test-upcase", cmd), WithInputrcFile(rc),
		WithStdin(strings.NewReader("")), WithStdout(&bytes.Buffer{}))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()
	want := []string{"the command test-missing is not supported"}
	if n := p.Notices(); !slices.Equal(n, want) {
		t.Errorf("the notices are %q, want %q", n, want)
	}
}

// TestTerminfoGivesTheActiveRegionColors checks that the two colors of the
// active region come from the standout sequences of the terminfo entry, as
// readline takes them, and that an inputrc file goes over them (D55).
func TestTerminfoGivesTheActiveRegionColors(t *testing.T) {
	t.Parallel()
	ti := &terminfo.Terminfo{Strings: map[int][]byte{
		terminfo.EnterStandoutMode: []byte("\x1b[7m"),
		terminfo.ExitStandoutMode:  []byte("\x1b[27m"),
	}}
	want := map[string]any{"active-region-start-color": "\x1b[7m", "active-region-end-color": "\x1b[27m"}
	if got := terminfoVarsOf(ti); !maps.Equal(got, want) {
		t.Errorf("the variables are %q, want %q", got, want)
	}
	if got := terminfoVarsOf(&terminfo.Terminfo{}); len(got) != 0 {
		t.Errorf("an entry with no standout gave %q", got)
	}
	for _, name := range []string{"", "rline-no-such-terminal"} {
		if ti := loadTerminfo(name); ti != nil {
			t.Errorf("loadTerminfo(%q) gave an entry, want none", name)
		}
	}
	if got := terminfoVarsOf(nil); got != nil {
		t.Errorf("no entry gave %q, want nothing", got)
	}

	keys := "\x1bxdump-variables\r" + kEnter
	ev, sink := feedEnv(t, keys, feedOpts{})
	ev.termVars = want
	ev.vars = map[string]any{"active-region-end-color": "end"}
	ev.editLine("")
	ev.term.flush()
	out := sink.String()
	for _, w := range []string{"active-region-start-color is set to `\\e[7m'", "active-region-end-color is set to `end'"} {
		if !strings.Contains(out, w) {
			t.Errorf("dump-variables did not print %q\nout: %q", w, out)
		}
	}
}

// TestTerminfoReadsTheSystemEntry checks that loadTerminfo reads the entry of
// xterm from the system's terminfo database, where xterm's standout is
// reverse video.
func TestTerminfoReadsTheSystemEntry(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no terminfo database, so reading xterm's entry from one is not checked")
	}
	want := map[string]any{"active-region-start-color": "\x1b[7m", "active-region-end-color": "\x1b[27m"}
	if got := terminfoVarsOf(loadTerminfo("xterm")); !maps.Equal(got, want) {
		t.Errorf("xterm's variables are %q, want %q", got, want)
	}
}

// TestNewReadsTerminfoForATerminal checks that New reads the terminfo entry of
// $TERM when the output is a terminal, and not when it is a pipe (D55).
func TestNewReadsTerminfoForATerminal(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no terminfo database, so New reading one is not checked")
	}
	t.Setenv("TERM", "xterm")
	p, err := New(WithStdin(strings.NewReader("")), WithStdout(&bytes.Buffer{}))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()
	if got := p.env.termVars["active-region-start-color"]; got != "\x1b[7m" {
		t.Errorf("with a terminal the start color is %q, want %q", got, "\x1b[7m")
	}
	if p.env.term.ti == nil {
		t.Errorf("with a terminal the bell has no terminfo entry")
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close(); _ = w.Close() }()
	q, err := New(WithStdin(strings.NewReader("")), WithStdout(w))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = q.Close() }()
	if q.env.termVars != nil {
		t.Errorf("with a pipe the terminfo variables are %q, want none", q.env.termVars)
	}
	if q.env.term.ti != nil {
		t.Errorf("with a pipe the bell has a terminfo entry, want none")
	}
}

// TestBellStyleFollowsReadline checks the bell style that an inputrc file
// gives against what bash 5.3, with readline 8.3, does with each value of
// bell-style and prefer-visible-bell, and with both in either order. A value
// that readline does not know is a fault of its line, which bash 5.3.20
// reported on 2026-12-04, and the style stays as it was (backlog item 134).
func TestBellStyleFollowsReadline(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		file  string
		want  bellStyle
		fault bool
	}{
		{"nothing set is audible", "", bellAudible, false},
		{"visible", "set bell-style visible\n", bellVisible, false},
		{"the case does not matter", "set bell-style VISIBLE\n", bellVisible, false},
		{"None is none", "set bell-style None\n", bellNone, false},
		{"audible", "set prefer-visible-bell on\nset bell-style audible\n", bellAudible, false},
		{"on is audible", "set prefer-visible-bell on\nset bell-style on\n", bellAudible, false},
		{"off is none", "set bell-style off\n", bellNone, false},
		{"an unknown value changes nothing", "set bell-style visible\nset bell-style foo\n", bellVisible, true},
		{"prefer-visible-bell on is visible", "set prefer-visible-bell on\n", bellVisible, false},
		{"prefer-visible-bell off is audible", "set bell-style visible\nset prefer-visible-bell off\n", bellAudible, false},
		{"the preference after bell-style wins", "set bell-style none\nset prefer-visible-bell on\n", bellVisible, false},
		{"bell-style after the preference wins", "set prefer-visible-bell on\nset bell-style none\n", bellNone, false},
	}
	for _, test := range tests {
		cfg := inputrc.NewConfig()
		if err := inputrc.ParseBytes([]byte(test.file), cfg); (err != nil) != test.fault {
			t.Fatalf("%s: the error is %v, want a fault: %v", test.name, err, test.fault)
		}
		if got := bellStyleOf(cfg.Vars); got != test.want {
			t.Errorf("%s: the style is %d, want %d", test.name, got, test.want)
		}
	}
}

// TestVisibleBellFlashesTheScreen checks the bytes of the visible bell
// against what bash 5.3 wrote under TERM=xterm and TERM=linux. xterm has no
// pad character, so its delay is a wait. linux pads with NUL bytes, 853 of
// them at the 38400 bits a second of a pseudo-terminal on Linux.
func TestVisibleBellFlashesTheScreen(t *testing.T) {
	t.Parallel()
	xterm := &terminfo.Terminfo{
		Bools:   map[int]bool{terminfo.NoPadChar: true},
		Strings: map[int][]byte{terminfo.FlashScreen: []byte("\x1b[?5h$<100/>\x1b[?5l")},
	}
	linux := &terminfo.Terminfo{
		Bools:   map[int]bool{terminfo.XonXoff: true},
		Strings: map[int][]byte{terminfo.FlashScreen: []byte("\x1b[?5h$<200/>\x1b[?5l")},
	}
	dumb := &terminfo.Terminfo{Strings: map[int][]byte{terminfo.Bell: []byte("\a")}}
	vt100 := &terminfo.Terminfo{Strings: map[int][]byte{terminfo.FlashScreen: {}}}
	tests := []struct {
		name    string
		ti      *terminfo.Terminfo
		visible bool
		beep    bool
		want    string
		stderr  string
	}{
		{"xterm", xterm, true, true, "pending\x1b[?5h\x1b[?5l", ""},
		{"linux", linux, true, true, "pending\x1b[?5h" + strings.Repeat("\x00", 853) + "\x1b[?5l", ""},
		{"a terminal with no flash rings on standard error", dumb, true, true, "", "\a"},
		{"an empty flash rings on standard error", vt100, true, true, "", "\a"},
		{"no entry rings on standard error", nil, true, true, "", "\a"},
		{"the audible style does not flash", xterm, false, true, "", "\a"},
		{"no beep does nothing", xterm, true, false, "", ""},
	}
	for _, test := range tests {
		var out, stderr bytes.Buffer
		tm := newTerm(&out, termOptions{Beep: test.beep})
		tm.stderr = &stderr
		tm.visible, tm.ti, tm.baud = test.visible, test.ti, 38400
		tm.buf.AppendString("pending")
		tm.bell()
		got := out.String()
		if test.want == "" {
			got = strings.TrimPrefix(got, "pending")
		}
		if got != test.want {
			t.Errorf("%s: the bell wrote %q, want %q", test.name, got, test.want)
		}
		if stderr.String() != test.stderr {
			t.Errorf("%s: the bell wrote %q to standard error, want %q", test.name, stderr.String(), test.stderr)
		}
	}
}

// TestInputrcSetsBracketedPaste checks that bracketed paste mode is on by
// default, as in readline 8.1 and later, that an inputrc file can turn it
// off without a notice, and that it stays off when the output is not a
// terminal (D66).
func TestInputrcSetsBracketedPaste(t *testing.T) {
	t.Parallel()
	off := filepath.Join(t.TempDir(), "inputrc")
	if err := os.WriteFile(off, []byte("set enable-bracketed-paste off\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// A pipe is a file that is not a terminal. A writer that is not a file
	// counts as a terminal.
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close(); _ = w.Close() }()
	p, err := New(WithStdin(strings.NewReader("")), WithStdout(w))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()
	ev := p.env
	if ev.bracketedPaste() {
		t.Error("bracketed paste mode is on for an output that is not a terminal")
	}
	ev.term.passThrough = false
	if !ev.bracketedPaste() {
		t.Error("bracketed paste mode is off with no inputrc file")
	}
	ev.readInputrc(&config{inputrcFile: off})
	if n := ev.notices; len(n) != 0 {
		t.Errorf("enable-bracketed-paste gave the notices %q", n)
	}
	if ev.bracketedPaste() {
		t.Error("enable-bracketed-paste off left bracketed paste mode on")
	}
}

// TestInputrcSetsTheBellStyle checks that an inputrc file sets the bell
// style of the terminal, that WithBeep(false) keeps the bell off whatever the
// file says, and that reading a file again can turn the bell back on.
func TestInputrcSetsTheBellStyle(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write := func(name, body string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	visible := write("visible", "set prefer-visible-bell on\n")
	none := write("none", "set bell-style none\n")
	audible := write("audible", "set bell-style audible\n")
	p, err := New(WithInputrcFile(visible), WithStdin(strings.NewReader("")), WithStdout(&bytes.Buffer{}))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()
	if n := p.Notices(); len(n) != 0 {
		t.Errorf("prefer-visible-bell gave the notices %q", n)
	}
	tm := p.env.term
	if !tm.beep || !tm.visible {
		t.Errorf("prefer-visible-bell on gave beep %t and visible %t, want both", tm.beep, tm.visible)
	}
	p.env.readInputrc(&config{inputrcFile: none, beep: true})
	if tm.beep {
		t.Errorf("bell-style none left the bell on")
	}
	p.env.readInputrc(&config{inputrcFile: audible, beep: true})
	if !tm.beep || tm.visible {
		t.Errorf("bell-style audible gave beep %t and visible %t, want the bell and no flash", tm.beep, tm.visible)
	}
	p.env.readInputrc(&config{inputrcFile: visible, beep: false})
	if tm.beep {
		t.Errorf("WithBeep(false) did not keep the bell off")
	}
}

// TestAPasteIsDrawnOnceItIsAllRead checks that the line is not drawn, and the
// highlighter not called, while more keys are waiting, as readline skips its
// redisplay while typeahead is pending (D67). usql measured a paste of 26,583
// bytes at 128 seconds before this, because each character drew the whole
// entry again.
func TestAPasteIsDrawnOnceItIsAllRead(t *testing.T) {
	t.Parallel()
	row := "insert into t values (1, 'one'); "
	paste := strings.Repeat(row, 20)
	// A terminal that draws rows draws once for keys that move too, where one
	// row draws before each of them (D125, D147).
	moved := strings.Repeat(row+kCtrlB+kCtrlF, 20)
	for _, tc := range []struct {
		name      string
		keys      string
		typeahead bool
		most      int
		least     int
	}{
		{"typed one key at a time", paste, false, len(paste) * 2, len(paste)},
		{"pasted", paste, true, 3, 1},
		{"pasted with moves", moved, true, 3, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			calls := 0
			h := HighlighterFunc(func(*LineStyle) { calls++ })
			// editLine draws the line once more when it is finished, which
			// is the draw that shows a paste.
			// The pause keeps the test reader from giving the Ctrl-C that
			// ends its keys with them, because no line is drawn while a
			// Ctrl-C waits (D147).
			ev, sink := feedEnv(t, tc.keys+kEnter, feedOpts{
				Highlighter: h,
				Typeahead:   tc.typeahead,
				Pauses:      map[int]bool{len(tc.keys + kEnter): true},
			})
			line, _, _ := ev.editLine("")
			ev.term.flush()
			drawn := sink.String()
			if line != paste {
				t.Fatalf("the line came back as %q, want %q", line, paste)
			}
			if calls < tc.least || calls > tc.most {
				t.Errorf("the highlighter ran %d times, want from %d to %d", calls, tc.least, tc.most)
			}
			if !strings.Contains(drawn, "(1, 'one');") {
				t.Errorf("the paste was never drawn: %q", drawn)
			}
		})
	}
}

// screenOf draws out on a screen of the given width and returns its rows, with
// the spaces at their ends taken off. It reads printable text, a carriage
// return, a line feed, a tab, a backspace, and the sequences that move the
// cursor, clear a row, and insert and delete characters in it. It leaves out
// every other sequence, OSC included. A row wraps the way xterm wraps one:
// the character after the last column goes to the next row.
func screenOf(out string, width int) []string {
	rows, _, _ := screenAt(out, width)
	return rows
}

// screenAt is screenOf with the row and the column the cursor ends in.
func screenAt(out string, width int) ([]string, int, int) {
	return screenAtIn(out, width, false)
}

// screenAtIn is screenAt on a terminal that reads UTF-8, or one that reads
// Latin-1 when oneByte is true. Then each byte from 0x80 up is one character
// of one column, and a row shows it as the code point of the same number.
func screenAtIn(out string, width int, oneByte bool) ([]string, int, int) {
	return screenSized(out, width, 0, oneByte)
}

// screenSized is screenAtIn on a terminal of height rows, or of as many rows
// as the output needs when height is 0. A line feed or a wrap on the bottom
// row scrolls the screen up by a row, as xterm scrolls it, and the top row
// goes. A move up stops at the top row, and a move down at the bottom row
// (backlog item 105).
func screenSized(out string, width, height int, oneByte bool) ([]string, int, int) {
	var rows [][]rune
	row, col := 0, 0
	// down moves the cursor to the next row, and scrolls when it is on the
	// bottom row.
	down := func() {
		row++
		if height > 0 && row >= height {
			if len(rows) > 0 {
				rows = rows[1:]
			}
			row = height - 1
		}
	}
	put := func(r rune) {
		if col >= width {
			down()
			col = 0
		}
		for len(rows) <= row {
			rows = append(rows, nil)
		}
		for len(rows[row]) <= col {
			rows[row] = append(rows[row], ' ')
		}
		rows[row][col] = r
		col++
	}
	for i := 0; i < len(out); {
		switch c := out[i]; {
		case c == '\r':
			col = 0
			i++
		case c == '\n':
			down()
			col = 0
			i++
		case c == '\t':
			col = min(col+8-col%8, width-1)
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
				return trimRows(rows), row, col
			}
			n, err := strconv.Atoi(out[i+2 : j])
			if err != nil || n == 0 {
				n = 1
			}
			switch out[j] {
			case 'A':
				row = max(row-n, 0)
			case 'B':
				row += n
				if height > 0 {
					row = min(row, height-1)
				}
			case 'C':
				col = min(col+n, width-1)
			case 'D':
				col = max(col-n, 0)
			case 'K':
				if row < len(rows) && col < len(rows[row]) {
					rows[row] = rows[row][:min(col, width)]
				}
			case '@':
				// Insert n blanks at the cursor, which push the rest of
				// the row right and off its end, as readline asks for
				// when it inserts a character.
				if row < len(rows) && col < len(rows[row]) {
					r := append(slices.Repeat([]rune{' '}, n), rows[row][col:]...)
					rows[row] = append(rows[row][:col:col], r[:min(len(r), width-col)]...)
				}
			case 'P':
				// Delete n characters at the cursor, which pull the rest
				// of the row left.
				if row < len(rows) && col < len(rows[row]) {
					rows[row] = append(rows[row][:col:col], rows[row][min(col+n, len(rows[row])):]...)
				}
			}
			i = j + 1
		case c == 0x1b && i+1 < len(out) && out[i+1] == ']':
			// An OSC sequence, such as the one that sets the title, shows
			// nothing. It ends at a bell or at ESC backslash.
			j := i + 2
			for j < len(out) && out[j] != '\a' && (out[j] != 0x1b || j+1 >= len(out) || out[j+1] != '\\') {
				j++
			}
			switch {
			case j >= len(out):
				i = j
			case out[j] == '\a':
				i = j + 1
			default:
				i = j + 2
			}
		case c == 0x1b:
			// Any other sequence is ESC, the bytes from 0x20 to 0x2F, and
			// one final byte, as "\x1b(B" that tput sgr0 writes.
			j := i + 1
			for j < len(out) && out[j] >= 0x20 && out[j] <= 0x2f {
				j++
			}
			i = j + 1
		case c < ' ':
			i++
		case oneByte:
			put(rune(c))
			i++
		default:
			r, size := utf8.DecodeRuneInString(out[i:])
			put(r)
			i += size
		}
	}
	return trimRows(rows), row, col
}

// trimRows turns the rows of screenOf into strings without trailing spaces.
func trimRows(rows [][]rune) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = strings.TrimRight(string(r), " ")
	}
	return out
}

// TestThePromptStartsAfterTheProgramsOutput checks that a prompt drawn after
// output that did not end its row starts where that output stopped, and that
// no redraw goes over it, as readline and psql leave it (D67). usql found
// this with "\echo -n foo".
func TestThePromptStartsAfterTheProgramsOutput(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		output string
		keys   string
		want   []string
	}{
		{"after a newline", "foo\n", "xy" + kEnter, []string{"foo", "> xy"}},
		{"in the middle of a row", "foo", "xy" + kLeft + kLeft + "w" + kEnter, []string{"foo> wxy"}},
		{"after a color", "\x1b[31mfoo\x1b[0m", "x" + kBackspace + "yz" + kEnter, []string{"foo> yz"}},
		{"after a tab", "a\tb", "x" + kEnter, []string{"a       b> x"}},
		{"after a backspace", "fooo\b", "x" + kEnter, []string{"foo> x"}},
		{"through the markup", "[rline-error]foo[/]", "x" + kEnter, []string{"foo> x"}},
		{"after a cleared screen", "foo", "x" + "\x0c" + "y" + kEnter, []string{"> xy"}},
		{
			"when the line wraps", "foo", strings.Repeat("a", 30) + kCtrlA + "b" + kEnter,
			// rline wraps a row itself, and starts each row after the first
			// with the marker, at the left edge.
			[]string{"foo> b" + strings.Repeat("a", 12), "> " + strings.Repeat("a", 16), "> aa"},
		},
		{
			"when the prompt does not fit", strings.Repeat("o", 18), "x" + kEnter,
			[]string{strings.Repeat("o", 18), "> x"},
		},
		{
			"when the row is full", strings.Repeat("o", 20), "x" + kEnter,
			[]string{strings.Repeat("o", 20), "> x"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ev, _ := feedEnv(t, tc.keys, feedOpts{})
			sink := &bytes.Buffer{}
			ev.term = newTerm(sink, termOptions{Sizer: fixedSize{cols: 20, rows: 24}})
			ev.bb = newBBCode(ev.term)
			// The wrap mark is not what this checks.
			ev.keys.isUTF8 = false
			p := &Prompt{Session: &Session{env: ev}, markup: &MarkupWriter{env: ev}}
			w := io.Writer(p)
			if strings.HasPrefix(tc.output, "[") {
				w = p.Markup()
			}
			// Write, rather than WriteString, which the password case below
			// uses.
			if _, err := w.Write([]byte(tc.output)); err != nil {
				t.Fatal(err)
			}
			ev.editLine("")
			ev.term.flush()
			got := screenOf(sink.String(), 20)
			if tc.name == "after a cleared screen" {
				// The clear moves the line to the top of the screen, which
				// this screen does not follow, so only the row the line is
				// on is checked.
				got = got[len(got)-1:]
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("the screen shows\n%q\nwant\n%q\nfrom %q", got, tc.want, sink.String())
			}
		})
	}
}

// snapKeys is feedKeys that keeps what the terminal shows when the keys run
// out, before the end of the input ends the line and the line is taken off
// the screen.
type snapKeys struct {
	*feedKeys

	snapped bool
	snap    func()
}

// readByte satisfies byteReader. The first wait for a key after the last one
// takes the snapshot.
func (k *snapKeys) readByte(timeout time.Duration) (byte, bool) {
	if k.pos >= len(k.keys) && !k.snapped && timeout != 0 {
		k.snapped = true
		k.snap()
	}
	return k.feedKeys.readByte(timeout)
}

// shownScreen is what a screen shows: its rows, without the empty rows at
// the bottom, and the row and the column of the cursor.
type shownScreen struct {
	rows     []string
	row, col int
}

// screenAfterKeys reads a line with prompt on a terminal width columns wide,
// with history in the history, and returns what the screen shows when keys
// are read and the line waits for the next key. noWrapMark picks readline's
// layout (D91).
func screenAfterKeys(t *testing.T, width int, prompt string, history []string, keys string, noWrapMark bool) shownScreen {
	t.Helper()
	return screenAfterKeysIn(t, width, 0, prompt, history, keys, noWrapMark)
}

// screenAfterKeysIn is screenAfterKeys on a terminal of height rows, whose
// screen scrolls at the bottom row. A height of 0 is a terminal of 24 rows
// whose screen holds every row that was written.
func screenAfterKeysIn(t *testing.T, width, height int, prompt string, history []string, keys string, noWrapMark bool, rc ...string) shownScreen {
	t.Helper()
	return screenAfterKeysWith(t, width, height, prompt, history, keys, noWrapMark, nil, rc...)
}

// screenAfterKeysWith is screenAfterKeysIn where Enter starts a new row
// when rowPrompt is not nil, and rowPrompt gives the prompt of each row
// after a newline (D96).
func screenAfterKeysWith(t *testing.T, width, height int, prompt string, history []string, keys string, noWrapMark bool,
	rowPrompt func(string) string, rc ...string,
) shownScreen {
	t.Helper()
	var opts feedOpts
	if rowPrompt != nil {
		opts.Continue = func(string) bool { return true }
	}
	ev, _ := feedEnv(t, "", opts)
	ev.rowPrompt = rowPrompt
	for _, line := range rc {
		if err := ev.parseAndBind(line); err != nil {
			t.Fatalf("%s: %v", line, err)
		}
	}
	sink := &bytes.Buffer{}
	termh := height
	if termh == 0 {
		termh = 24
	}
	ev.term = newTerm(sink, termOptions{Sizer: fixedSize{cols: width, rows: termh}})
	ev.bb = newBBCode(ev.term)
	ev.noWrapMark = noWrapMark
	ev.promptMarker, ev.cpromptMarker = "", ""
	for _, h := range history {
		ev.history.push(h)
	}
	var out string
	src := &snapKeys{feedKeys: &feedKeys{keys: keys}}
	src.snap = func() {
		ev.term.flush()
		out = sink.String()
	}
	ev.keys = newDecoder(src)
	ev.editLine(prompt)
	if !src.snapped {
		t.Fatalf("the line ended before the keys %q ran out", keys)
	}
	rows, row, col := screenSized(out, width, height, false)
	for len(rows) > 0 && rows[len(rows)-1] == "" {
		rows = rows[:len(rows)-1]
	}
	return shownScreen{rows, row, col}
}

// TestAPromptTallerThanTheTerminal checks the draw of a line on a terminal
// 20 columns wide and 5 rows high, whose screen scrolls, when the prompt has
// more rows than the terminal, when it fills every row but the last, or when
// the text pushes it off the screen (backlog item 105). Each screen is what
// bash 5.3.20 showed under tmux on 2026-11-30, with the same PS1, TERM=xterm
// and no inputrc, each group of keys in one write. Where bash drew a row that
// it did not change again, or left a row empty that holds text, the screen
// is the line as it is: those rows are marked.
//
// The screen shows the same rows while the cursor stays among them. When the
// cursor leaves them, the screen shows the rows that end with the row of the
// cursor, or the first rows of the line.
func TestAPromptTallerThanTheTerminal(t *testing.T) {
	t.Parallel()
	// The prompt is A 20 times, then B 20 times, and so on, so that each of
	// its rows shows which row of it it is.
	letters := ""
	for c := 'A'; c <= 'H'; c++ {
		letters += strings.Repeat(string(c), 20)
	}
	// p gives the rows of the prompt from the row from, to the row before to.
	p := func(from, to int) []string {
		var r []string
		for i := from; i < to; i++ {
			r = append(r, letters[i*20:i*20+20])
		}
		return r
	}
	one := func(s ...string) []string { return s }
	a, b := strings.Repeat("a", 20), strings.Repeat("b", 20)
	// shifted gives the rows of the prompt from the row from, to the row
	// before to, with "(ins)" in front of the prompt, and then the rows
	// text.
	shifted := func(from, to int, text ...string) []string {
		all := "(ins)" + letters
		var r []string
		for i := from; i < to-1; i++ {
			r = append(r, all[i*20:i*20+20])
		}
		return append(r, text...)
	}
	for _, tc := range []struct {
		name   string
		prompt int
		rc     []string
		keys   []string
		want   []shownScreen
	}{
		{"a prompt of seven rows", 130, nil, []string{"abc", "defghijklmnopq", "rstuvwxyz", kCtrlA, "X"}, []shownScreen{
			{slices.Concat(p(2, 6), one("GGGGGGGGGG")), 4, 10},
			{slices.Concat(p(2, 6), one("GGGGGGGGGGabc")), 4, 13},
			{slices.Concat(p(3, 6), one("GGGGGGGGGGabcdefghij", "klmnopq")), 4, 7},
			{slices.Concat(p(3, 6), one("GGGGGGGGGGabcdefghij", "klmnopqrstuvwxyz")), 4, 16},
			{slices.Concat(p(3, 6), one("GGGGGGGGGGabcdefghij", "klmnopqrstuvwxyz")), 3, 10},
			{slices.Concat(p(3, 6), one("GGGGGGGGGGXabcdefghi", "jklmnopqrstuvwxyz")), 3, 11},
		}},
		{"text that pushes a prompt of seven rows off", 130, nil, []string{
			strings.Repeat("a", 50) + strings.Repeat("b", 50), kCtrlA, "X", kCtrlE,
		}, []shownScreen{
			{slices.Concat(p(2, 6), one("GGGGGGGGGG")), 4, 10},
			{one(a, a, b, b, "bbbbbbbbbb"), 4, 10},
			// bash left the last two rows empty.
			{slices.Concat(p(2, 6), one("GGGGGGGGGGaaaaaaaaaa")), 4, 10},
			// bash left the last two rows empty.
			{slices.Concat(p(2, 6), one("GGGGGGGGGGXaaaaaaaaa")), 4, 11},
			{one(a, a, "a"+strings.Repeat("b", 19), b, "bbbbbbbbbbb"), 4, 11},
		}},
		{"a prompt of four rows", 75, nil, []string{"abcdefghij", "klmnopqrstuvwxyz", kCtrlA, "X", kCtrlE, "Y"}, []shownScreen{
			{slices.Concat(p(0, 3), one("DDDDDDDDDDDDDDD")), 3, 15},
			{slices.Concat(p(0, 3), one("DDDDDDDDDDDDDDDabcde", "fghij")), 4, 5},
			{slices.Concat(p(1, 3), one("DDDDDDDDDDDDDDDabcde", "fghijklmnopqrstuvwxy", "z")), 4, 1},
			{slices.Concat(p(1, 3), one("DDDDDDDDDDDDDDDabcde", "fghijklmnopqrstuvwxy", "z")), 2, 15},
			// bash left "z" on the last row.
			{slices.Concat(p(1, 3), one("DDDDDDDDDDDDDDDXabcd", "efghijklmnopqrstuvwx", "yz")), 2, 16},
			{slices.Concat(p(1, 3), one("DDDDDDDDDDDDDDDXabcd", "efghijklmnopqrstuvwx", "yz")), 4, 2},
			{slices.Concat(p(1, 3), one("DDDDDDDDDDDDDDDXabcd", "efghijklmnopqrstuvwx", "yzY")), 4, 3},
		}},
		{"a prompt that fills every row but the last", 80, nil, []string{"abcdefghij", "klmnopqrstuvwxyz", kCtrlA, "X", kCtrlE, "Y"}, []shownScreen{
			{p(0, 4), 4, 0},
			{slices.Concat(p(0, 4), one("abcdefghij")), 4, 10},
			{slices.Concat(p(1, 4), one("abcdefghijklmnopqrst", "uvwxyz")), 4, 6},
			{slices.Concat(p(1, 4), one("abcdefghijklmnopqrst", "uvwxyz")), 3, 0},
			// bash left "uvwxyz" on the last row.
			{slices.Concat(p(1, 4), one("Xabcdefghijklmnopqrs", "tuvwxyz")), 3, 1},
			{slices.Concat(p(1, 4), one("Xabcdefghijklmnopqrs", "tuvwxyz")), 4, 7},
			{slices.Concat(p(1, 4), one("Xabcdefghijklmnopqrs", "tuvwxyzY")), 4, 8},
		}},
		{"text that pushes a prompt of three rows off", 50, nil, []string{
			strings.Repeat("a", 40) + strings.Repeat("b", 40) + strings.Repeat("c", 30), kCtrlA, "X", kCtrlE, "Y",
		}, []shownScreen{
			{slices.Concat(p(0, 2), one("CCCCCCCCCC")), 2, 10},
			{one("aaaaaaaaaabbbbbbbbbb", b, "bbbbbbbbbbcccccccccc", strings.Repeat("c", 20)), 4, 0},
			{slices.Concat(p(0, 2), one("CCCCCCCCCCaaaaaaaaaa", a, "aaaaaaaaaabbbbbbbbbb")), 2, 10},
			{slices.Concat(p(0, 2), one("CCCCCCCCCCXaaaaaaaaa", a, "aaaaaaaaaaabbbbbbbbb")), 2, 11},
			{one("aaaaaaaaaaabbbbbbbbb", b, "bbbbbbbbbbbccccccccc", strings.Repeat("c", 20), "c"), 4, 1},
			{one("aaaaaaaaaaabbbbbbbbb", b, "bbbbbbbbbbbccccccccc", strings.Repeat("c", 20), "cY"), 4, 2},
		}},
		{"a line that gets shorter", 50, nil, []string{
			strings.Repeat("a", 40) + strings.Repeat("b", 40) + strings.Repeat("c", 30), strings.Repeat(kBackspace, 30),
		}, []shownScreen{
			{slices.Concat(p(0, 2), one("CCCCCCCCCC")), 2, 10},
			{one("aaaaaaaaaabbbbbbbbbb", b, "bbbbbbbbbbcccccccccc", strings.Repeat("c", 20)), 4, 0},
			{one("aaaaaaaaaabbbbbbbbbb", b, "bbbbbbbbbb"), 2, 10},
		}},
		// The mode string changes, so the prompt is written again, without
		// the rows of it above the screen. bash 5.3 showed the rows of the
		// prompt one row too high after the Esc, and the cursor on an empty
		// row.
		{"a prompt written again after the line got shorter", 125, []string{
			"set editing-mode vi", "set show-mode-in-prompt on",
		}, []string{"abcdefghijklmnopq", strings.Repeat(kBackspace, 8), kEsc + kPause}, []shownScreen{
			{shifted(2, 7, "FFFFFGGGGG"), 4, 10},
			{shifted(3, 7, "FFFFFGGGGGabcdefghij", "klmnopq"), 4, 7},
			{shifted(3, 7, "FFFFFGGGGGabcdefghi"), 3, 19},
			{shifted(3, 7, "FFFFFGGGGGabcdefghi"), 3, 18},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			prompt := letters[:tc.prompt]
			for n := range len(tc.keys) + 1 {
				keys := strings.Join(tc.keys[:n], "")
				got := screenAfterKeysIn(t, 20, 5, prompt, nil, keys, true, tc.rc...)
				want := tc.want[n]
				if !slices.Equal(got.rows, want.rows) || got.row != want.row || got.col != want.col {
					t.Errorf("after %d groups of keys the screen shows\n%q with the cursor at %d,%d\nwant\n%q with the cursor at %d,%d",
						n, got.rows, got.row, got.col, want.rows, want.row, want.col)
				}
			}
		})
	}
}

// TestARowPromptWiderThanTheTerminal checks that the prompt of a row after a
// newline, as wide as the terminal or wider, wraps onto rows of its own that
// are counted, in both layouts, on a terminal 20 columns wide (backlog item
// 106). In readline's layout each screen is what bash 5.3.20 showed under
// tmux on 2026-11-30 for a PS2 of the same width, in a command that goes on
// after "echo 'a", with TERM=xterm and no inputrc. bash reads the second line
// apart from the first, so C-a there is C-b to the start of the row here. A
// PS2 that ends at the edge has the cursor on the row below it, as for a wide
// first prompt. In isocline's layout the screens are from the intent: every
// row after the first has a prompt, which wraps in the same way, and a row
// wraps one column early with the wrap mark.
func TestARowPromptWiderThanTheTerminal(t *testing.T) {
	t.Parallel()
	q := strings.Repeat("Q", 20)
	keys := []string{"echo 'a", kEnter, "b", "cdefghijklmnopqrstuvwxyz", strings.Repeat(kBackspace, 10),
		strings.Repeat(kCtrlB, 15), "X"}
	for _, tc := range []struct {
		name       string
		width      int
		noWrapMark bool
		want       []shownScreen
	}{
		{"25 columns", 25, true, []shownScreen{
			{[]string{"$"}, 0, 2},
			{[]string{"$ echo 'a"}, 0, 9},
			{[]string{"$ echo 'a", q, "QQQ>"}, 2, 5},
			{[]string{"$ echo 'a", q, "QQQ> b"}, 2, 6},
			{[]string{"$ echo 'a", q, "QQQ> bcdefghijklmnop", "qrstuvwxyz"}, 3, 10},
			{[]string{"$ echo 'a", q, "QQQ> bcdefghijklmnop"}, 3, 0},
			{[]string{"$ echo 'a", q, "QQQ> bcdefghijklmnop"}, 2, 5},
			{[]string{"$ echo 'a", q, "QQQ> Xbcdefghijklmno", "p"}, 2, 6},
		}},
		{"20 columns", 20, true, []shownScreen{
			{[]string{"$"}, 0, 2},
			{[]string{"$ echo 'a"}, 0, 9},
			{[]string{"$ echo 'a", "QQQQQQQQQQQQQQQQQQ>"}, 2, 0},
			{[]string{"$ echo 'a", "QQQQQQQQQQQQQQQQQQ>", "b"}, 2, 1},
			{[]string{"$ echo 'a", "QQQQQQQQQQQQQQQQQQ>", "bcdefghijklmnopqrstu", "vwxyz"}, 3, 5},
			{[]string{"$ echo 'a", "QQQQQQQQQQQQQQQQQQ>", "bcdefghijklmnop"}, 2, 15},
			{[]string{"$ echo 'a", "QQQQQQQQQQQQQQQQQQ>", "bcdefghijklmnop"}, 2, 0},
			{[]string{"$ echo 'a", "QQQQQQQQQQQQQQQQQQ>", "Xbcdefghijklmnop"}, 2, 1},
		}},
		// A row that only wraps has the continuation marker, which is empty
		// here, padded to the width of the prompts of the rows after a
		// newline. The padding wraps as the prompt does, and leaves an empty
		// row.
		{"25 columns with the wrap mark", 25, false, []shownScreen{
			{[]string{"$"}, 0, 2},
			{[]string{"$ echo 'a"}, 0, 9},
			{[]string{"$ echo 'a", q, "QQQ>"}, 2, 5},
			{[]string{"$ echo 'a", q, "QQQ> b"}, 2, 6},
			{[]string{"$ echo 'a", q, "QQQ> bcdefghijklmn←", "", "     opqrstuvwxyz"}, 4, 17},
			{[]string{"$ echo 'a", q, "QQQ> bcdefghijklmn←", "", "     op"}, 4, 7},
			{[]string{"$ echo 'a", q, "QQQ> bcdefghijklmn←", "", "     op"}, 2, 5},
			{[]string{"$ echo 'a", q, "QQQ> Xbcdefghijklm←", "", "     nop"}, 2, 6},
		}},
		{"20 columns with the wrap mark", 20, false, []shownScreen{
			{[]string{"$"}, 0, 2},
			{[]string{"$ echo 'a"}, 0, 9},
			{[]string{"$ echo 'a", "QQQQQQQQQQQQQQQQQQ>"}, 2, 0},
			{[]string{"$ echo 'a", "QQQQQQQQQQQQQQQQQQ>", "b"}, 2, 1},
			{[]string{"$ echo 'a", "QQQQQQQQQQQQQQQQQQ>", "bcdefghijklmnopqrs←", "", "tuvwxyz"}, 4, 7},
			{[]string{"$ echo 'a", "QQQQQQQQQQQQQQQQQQ>", "bcdefghijklmnop"}, 2, 15},
			{[]string{"$ echo 'a", "QQQQQQQQQQQQQQQQQQ>", "bcdefghijklmnop"}, 2, 0},
			{[]string{"$ echo 'a", "QQQQQQQQQQQQQQQQQQ>", "Xbcdefghijklmnop"}, 2, 1},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			marker := strings.Repeat("Q", tc.width-2) + "> "
			rowPrompt := func(string) string { return marker }
			for n := range len(keys) + 1 {
				got := screenAfterKeysWith(t, 20, 0, "$ ", nil, strings.Join(keys[:n], ""), tc.noWrapMark, rowPrompt)
				want := tc.want[n]
				if !slices.Equal(got.rows, want.rows) || got.row != want.row || got.col != want.col {
					t.Errorf("after %d groups of keys the screen shows\n%q with the cursor at %d,%d\nwant\n%q with the cursor at %d,%d",
						n, got.rows, got.row, got.col, want.rows, want.row, want.col)
				}
			}
		})
	}
	// Enter on the first row finishes the line, and moves the cursor to the
	// end of the line, below the rows that the prompt of the second row
	// fills, as readline does (D89).
	ev, sink := feedEnv(t, "echo 'a"+kEnter+"b'"+strings.Repeat(kCtrlB, 10)+kEnter, feedOpts{
		Continue: func(s string) bool { return strings.Count(s, "'")%2 == 1 },
	})
	ev.term = newTerm(sink, termOptions{Sizer: fixedSize{cols: 20, rows: 24}})
	ev.bb = newBBCode(ev.term)
	ev.noWrapMark = true
	ev.promptMarker, ev.cpromptMarker = "", ""
	ev.rowPrompt = func(string) string { return strings.Repeat("Q", 23) + "> " }
	ev.editLine("$ ")
	ev.term.flush()
	rows, row, col := screenAt(sink.String(), 20)
	if want := []string{"$ echo 'a", strings.Repeat("Q", 20), "QQQ> b'"}; !slices.Equal(rows, want) || row != 2 || col != 7 {
		t.Errorf("the finished line shows %q with the cursor at %d,%d, want %q at 2,7", rows, row, col, want)
	}
}

// TestWriteShownFromKeepsTheColors checks that the rows of a prompt that are
// above the screen are left out of a draw without the sequences in them, so
// that the rows that are drawn keep the colors of the prompt (backlog item
// 105).
func TestWriteShownFromKeepsTheColors(t *testing.T) {
	t.Parallel()
	ev, _ := feedEnv(t, "", feedOpts{})
	// run gives what fn writes on a terminal of its own.
	run := func(fn func()) string {
		var sink bytes.Buffer
		ev.term = newTerm(&sink, termOptions{Color: true, Sizer: fixedSize{cols: 20, rows: 5}})
		fn()
		ev.term.flush()
		return sink.String()
	}
	for _, tc := range []struct {
		s    string
		skip int
		want string // what is left of s to write
		left int
	}{
		{"ab\x1b[31mcd", 3, "\x1b[31md", 0},
		{"\x01\x1b[1m\x02abc", 2, "\x01\x1b[1m\x02c", 0},
		{"ab", 5, "", 3},
		{"abc", 0, "abc", 0},
		{"\x01zz\x02abc", 2, "\x01zz\x02c", 0},
		{"日本語", 2, "本語", 0},
	} {
		want := run(func() { ev.writeShown(tc.want) })
		skip := tc.skip
		got := run(func() { ev.writeShownFrom(tc.s, &skip) })
		if got != want || skip != tc.left {
			t.Errorf("%q less %d columns wrote %q and left %d to skip, want %q and %d",
				tc.s, tc.skip, got, skip, want, tc.left)
		}
	}
}

// TestAPromptWiderThanTheTerminal checks that a prompt that the terminal
// wraps onto more rows than one, as the prompt of a search does in a narrow
// terminal, counts in the redraw, so that each draw starts on the row where
// the last one did and no row of an old draw stays on the screen. The
// maintainer saw the second row of reverse-i-search stay. The terminal is 20
// columns wide.
//
// In readline's layout each screen is what bash 5.3.20 showed for the same
// keys and the same PS1 on 2026-11-30, with TERM=xterm and no inputrc, each
// group of keys in one write. A prompt that ends at the edge has the cursor
// below it, as bash puts it there. In isocline's layout the text wraps one
// column early with the wrap mark, and the rows after the first line up
// under the first row of the text, at column 6 (item 84 of docs/BACKLOG.md).
func TestAPromptWiderThanTheTerminal(t *testing.T) {
	t.Parallel()
	const wide = "0123456789abcdefghijklmn$ "
	// with gives the rows of the screen: the first row of the prompt, which
	// it fills, and the rows after it.
	with := func(rows ...string) []string { return append([]string{"0123456789abcdefghij"}, rows...) }
	lines := func(rows ...string) []string { return append([]string{"first line"}, rows...) }
	search := []shownScreen{
		{[]string{"$"}, 0, 2},
		{[]string{"(reverse-i-search)`'", ":"}, 1, 2},
		{[]string{"(reverse-i-search)`e", "': select 1"}, 1, 6},
		{[]string{"(reverse-i-search)`e", "c': select 1"}, 1, 7},
		{[]string{"(reverse-i-search)`e", "ch': echo hello"}, 1, 5},
		{[]string{"(reverse-i-search)`e", "c': echo hello"}, 1, 4},
		{[]string{"(reverse-i-search)`e", "': echo hello"}, 1, 3},
		{[]string{"$"}, 0, 2},
	}
	exact := []shownScreen{
		{[]string{"0123456789abcdefghi$"}, 1, 0},
		{[]string{"0123456789abcdefghi$", "a"}, 1, 1},
		{[]string{"0123456789abcdefghi$", "ab"}, 1, 2},
		{[]string{"0123456789abcdefghi$", "a"}, 1, 1},
		{[]string{"0123456789abcdefghi$"}, 1, 0},
		{[]string{"0123456789abcdefghi$", "x"}, 1, 1},
	}
	long := []string{"abcdefghijklm", "n", "o", kBackspace, kBackspace, kCtrlA, "X"}
	for _, tc := range []struct {
		name, prompt string
		noWrapMark   bool
		history      []string
		keys         []string
		want         []shownScreen
	}{
		{"a search", "$ ", true, []string{"echo hello", "select 1"},
			[]string{"\x12", "e", "c", "h", kBackspace, kBackspace, "\x07"}, search},
		{"a search with the wrap mark", "$ ", false, []string{"echo hello", "select 1"},
			[]string{"\x12", "e", "c", "h", kBackspace, kBackspace, "\x07"}, search},
		{"a prompt that ends at the edge", "0123456789abcdefghi$", true, nil,
			[]string{"a", "b", kBackspace, kBackspace, "x"}, exact},
		{"a prompt that ends at the edge with the wrap mark", "0123456789abcdefghi$", false, nil,
			[]string{"a", "b", kBackspace, kBackspace, "x"}, exact},
		{"text after the prompt", wide, true, nil, long, []shownScreen{
			{with("klmn$"), 1, 6},
			{with("klmn$ abcdefghijklm"), 1, 19},
			{with("klmn$ abcdefghijklmn"), 2, 0},
			{with("klmn$ abcdefghijklmn", "o"), 2, 1},
			{with("klmn$ abcdefghijklmn"), 2, 0},
			{with("klmn$ abcdefghijklm"), 1, 19},
			{with("klmn$ abcdefghijklm"), 1, 6},
			{with("klmn$ Xabcdefghijklm"), 1, 7},
		}},
		{"text after the prompt with the wrap mark", wide, false, nil, long, []shownScreen{
			{with("klmn$"), 1, 6},
			{with("klmn$ abcdefghijkl←", "      m"), 2, 7},
			{with("klmn$ abcdefghijkl←", "      mn"), 2, 8},
			{with("klmn$ abcdefghijkl←", "      mno"), 2, 9},
			{with("klmn$ abcdefghijkl←", "      mn"), 2, 8},
			{with("klmn$ abcdefghijkl←", "      m"), 2, 7},
			{with("klmn$ abcdefghijkl←", "      m"), 1, 6},
			{with("klmn$ Xabcdefghijk←", "      lm"), 1, 7},
		}},
		{"a prompt of two lines", "first line\n" + wide, true, nil, long, []shownScreen{
			{lines(with("klmn$")...), 2, 6},
			{lines(with("klmn$ abcdefghijklm")...), 2, 19},
			{lines(with("klmn$ abcdefghijklmn")...), 3, 0},
			{lines(with("klmn$ abcdefghijklmn", "o")...), 3, 1},
			{lines(with("klmn$ abcdefghijklmn")...), 3, 0},
			{lines(with("klmn$ abcdefghijklm")...), 2, 19},
			{lines(with("klmn$ abcdefghijklm")...), 2, 6},
			{lines(with("klmn$ Xabcdefghijklm")...), 2, 7},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			for n := range len(tc.keys) + 1 {
				keys := strings.Join(tc.keys[:n], "")
				got := screenAfterKeys(t, 20, tc.prompt, tc.history, keys, tc.noWrapMark)
				want := tc.want[n]
				if !slices.Equal(got.rows, want.rows) || got.row != want.row || got.col != want.col {
					t.Errorf("after %q the screen shows\n%q with the cursor at %d,%d\nwant\n%q with the cursor at %d,%d",
						keys, got.rows, got.row, got.col, want.rows, want.row, want.col)
				}
			}
		})
	}
	// Enter with the cursor at the start of the line moves it to the end of
	// the line, below the row that the prompt fills, as readline does (D89).
	for _, end := range []struct {
		noWrapMark bool
		rows       []string
		col        int
	}{
		{true, with("klmn$ abcdefghijklmn", "o"), 1},
		{false, with("klmn$ abcdefghijkl←", "      mno"), 9},
	} {
		noWrapMark := end.noWrapMark
		ev, sink := feedEnv(t, "abcdefghijklmno"+kCtrlA+kEnter, feedOpts{})
		ev.term = newTerm(sink, termOptions{Sizer: fixedSize{cols: 20, rows: 24}})
		ev.bb = newBBCode(ev.term)
		ev.noWrapMark = noWrapMark
		ev.promptMarker, ev.cpromptMarker = "", ""
		ev.editLine(wide)
		ev.term.flush()
		rows, row, col := screenAt(sink.String(), 20)
		if !slices.Equal(rows, end.rows) || row != 2 || col != end.col {
			t.Errorf("without the wrap mark %t, the finished line shows %q with the cursor at %d,%d, want %q at 2,%d",
				noWrapMark, rows, row, col, end.rows, end.col)
		}
	}
}

// TestThePromptIsPlainText checks that a bracket in the prompt or its markers
// is drawn as it is, and is not read as a tag, as Password and the plain read
// already draw it (D67). usql found this with "[x]" in its prompt.
func TestThePromptIsPlainText(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, prompt, marker string
		want                 string
	}{
		{"a bracket in the prompt", "[x] db", "> ", "[x] db> x"},
		{"a tag of rline in the prompt", "[b]db[/b]", "> ", "[b]db[/b]> x"},
		{"a backslash in the prompt", `\[db\]`, "> ", `\[db\]> x`},
		{"a bracket in the marker", "db", "[ok]> ", "db[ok]> x"},
		{"a color in the prompt", "\x1b[32mdb\x1b[0m", "> ", "db> x"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ev, sink := feedEnv(t, "x"+kLeft+kEnter, feedOpts{})
			ev.promptMarker, ev.cpromptMarker = tc.marker, tc.marker
			ev.editLine(tc.prompt)
			ev.term.flush()
			got, row, col := screenAt(sink.String(), 80)
			if !slices.Equal(got, []string{tc.want}) {
				t.Errorf("the screen shows %q, want %q, from %q", got, tc.want, sink.String())
			}
			// The finished line leaves the cursor at its end, which is where
			// the prompt is measured to end.
			if want := len(tc.want); row != 0 || col != want {
				t.Errorf("the cursor is at row %d column %d, want row 0 column %d", row, col, want)
			}
		})
	}
}

// TestThePromptFollowsEveryWriteOfTheProgram checks the writes that move the
// column the next prompt starts in: the errors, which share the screen when
// they go to a terminal, and a password, whose line ends its row (D67).
func TestThePromptFollowsEveryWriteOfTheProgram(t *testing.T) {
	t.Parallel()
	t.Run("the errors", func(t *testing.T) {
		t.Parallel()
		ev, sink := feedEnv(t, "x"+kEnter, feedOpts{})
		// A writer that is not a file counts as a terminal, and this one is
		// the same screen as the output.
		s := &Session{env: ev, canEdit: true, stderr: sink}
		if _, err := io.WriteString(s.Stderr(), "foo"); err != nil {
			t.Fatal(err)
		}
		if _, err := s.ReadLine(""); err != nil {
			t.Fatal(err)
		}
		if got, want := screenOf(sink.String(), 80), []string{"foo> x"}; !slices.Equal(got, want) {
			t.Errorf("the screen shows %q, want %q", got, want)
		}
	})
	t.Run("a password", func(t *testing.T) {
		t.Parallel()
		ev, sink := feedEnv(t, "secret"+kEnter+"x"+kEnter, feedOpts{})
		s := &Session{env: ev, canEdit: true}
		if _, err := io.WriteString(s, "foo"); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Password("pw: "); err != nil {
			t.Fatal(err)
		}
		if _, err := s.ReadLine(""); err != nil {
			t.Fatal(err)
		}
		if got, want := screenOf(sink.String(), 80), []string{"foopw:", "> x"}; !slices.Equal(got, want) {
			t.Errorf("the screen shows %q, want %q", got, want)
		}
	})
}

// TestAPasteIsDrawnWhenTheKeysStop checks that the keys of a paste are drawn
// when the input stops, even when the last of them changed nothing, so that
// the line on the screen is never behind what was typed (D67).
func TestAPasteIsDrawnWhenTheKeysStop(t *testing.T) {
	t.Parallel()
	const paste = "abc" + kEnd
	var seen []string
	h := HighlighterFunc(func(l *LineStyle) { seen = append(seen, l.Text()) })
	ev, _ := feedEnv(t, paste+"x"+kEnter, feedOpts{
		Highlighter: h,
		Typeahead:   true,
		// The keys stop after the paste.
		Pauses: map[int]bool{len(paste): true},
	})
	if line, _, _ := ev.editLine(""); line != "abcx" {
		t.Fatalf("the line came back as %q, want %q", line, "abcx")
	}
	// One draw when the keys stopped, and the one that editLine makes of the
	// finished line. The keys after the pause came all at once.
	if want := []string{"abc", "abcx"}; !slices.Equal(seen, want) {
		t.Errorf("the highlighter saw %q, want %q", seen, want)
	}
}

// TestAWidePromptWithNoOutputStartsAtTheTop checks that a prompt wider than
// the row starts where it is when nothing was written in front of it, rather
// than a row lower, which is only for a prompt that follows output (D67).
func TestAWidePromptWithNoOutputStartsAtTheTop(t *testing.T) {
	t.Parallel()
	ev, _ := feedEnv(t, "x"+kEnter, feedOpts{})
	sink := &bytes.Buffer{}
	ev.term = newTerm(sink, termOptions{Sizer: fixedSize{cols: 20, rows: 24}})
	ev.bb = newBBCode(ev.term)
	ev.keys.isUTF8 = false
	prompt := strings.Repeat("p", 25)
	ev.editLine(prompt)
	ev.term.flush()
	if got := screenOf(sink.String(), 20); len(got) == 0 || !strings.HasPrefix(got[0], "pppp") {
		t.Errorf("the screen shows %q, want the prompt on the first row", got)
	}
}

// TestACommandThatCanDoNothingRingsTheBell checks that a command that has
// nothing to do rings the bell once, through the edit loop, and changes
// nothing, and that a command that moves rings nothing. bash 5.3.20 on
// Linux amd64 gave each line and each count of bells under a
// pseudo-terminal on 2026-11-30, with no inputrc, through read -e. The cases
// of unix-line-discard, backward-kill-line and kill-line came from bash
// --norc --noprofile -i on 2026-12-01.
func TestACommandThatCanDoNothingRingsTheBell(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, keys, line string
		bells            int
	}{
		{"backward-delete-char on an empty line", kBackspace + "x", "x", 1},
		{"backward-char at the start", "ab" + kCtrlA + kCtrlB, "ab", 1},
		{"Left at the start", "ab" + kCtrlA + kLeft, "ab", 1},
		{"forward-char at the end", "ab" + kCtrlF, "ab", 1},
		{"Right at the end", "ab" + kRight, "ab", 1},
		{"yank with nothing killed", "ab\x19", "ab", 1},
		{"Delete at the end", "ab" + kDel, "ab", 1},
		{"yank-pop after no yank", "ab\x1by", "ab", 1},
		{"unix-word-rubout at the start", "ab" + kCtrlA + kCtrlW, "ab", 1},
		{"unix-line-discard on an empty line", kCtrlU + "x", "x", 1},
		{"unix-line-discard at the start", "ab" + kCtrlA + kCtrlU, "ab", 1},
		{"backward-kill-line at the start", "ab" + kCtrlA + "\x18" + kBackspace, "ab", 1},
		{"unix-line-discard in the line", "ab" + kLeft + kCtrlU, "b", 0},
		{"kill-line at the end", "ab" + kCtrlK, "ab", 0},
		{"Left in the line", "ab" + kLeft, "ab", 0},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			ev, _ := feedEnv(t, test.keys+kEnter, feedOpts{})
			// The bell goes to the error stream of the terminal.
			bells := &bytes.Buffer{}
			ev.term.beep, ev.term.stderr = true, bells
			line, _, _ := ev.editLine("")
			ev.term.flush()
			if line != test.line {
				t.Errorf("the line is %q, want %q", line, test.line)
			}
			if got := strings.Count(bells.String(), "\a"); got != test.bells {
				t.Errorf("the bell rang %d times, want %d", got, test.bells)
			}
		})
	}
}

// TestAFocusNotificationRingsTheBell checks that the notifications a terminal
// sends when its window gets or loses the focus change nothing and ring the
// bell once each, as readline 8.3 does in bash 5.3, which binds neither
// sequence. The C read them as PageUp and F3 (D68), which usql issues 93, 122,
// 483 and 490 may be.
func TestAFocusNotificationRingsTheBell(t *testing.T) {
	t.Parallel()
	// No pause follows a notification, so the byte after it comes at once.
	// It is a key of its own all the same.
	ev, sink := feedEnv(t, "ab\x1b[Icd\x1b[Oef"+kEnter, feedOpts{})
	// The bell goes to the error stream of the terminal.
	bells := &bytes.Buffer{}
	ev.term.beep, ev.term.stderr = true, bells
	line, _, _ := ev.editLine("")
	ev.term.flush()
	if line != "abcdef" {
		t.Errorf("the line came back as %q, want %q, from %q", line, "abcdef", sink.String())
	}
	if got := bells.String(); got != "\a\a" {
		t.Errorf("the bell rang %q, want once for each notification", got)
	}
}

// TestAFocusNotificationCanBeBound checks that an inputrc file can bind the
// sequence of a focus notification, as it can in readline.
func TestAFocusNotificationCanBeBound(t *testing.T) {
	t.Parallel()
	for _, seq := range []string{"\x1b[I", "\x1b[O"} {
		keys, ok := decodeSeq(seq)
		want := keyFocusIn
		if seq == "\x1b[O" {
			want = keyFocusOut
		}
		if !ok || len(keys) != 1 || keys[0] != want {
			t.Errorf("%q in an inputrc file decodes to %v, %v, want %08x", seq, keys, ok, want)
		}
	}
}

// TestPushInputIsReadFirst checks that what PushInput gives is read before the
// terminal, in order, as keys, and by every way of reading a line (D70). usql
// found that the keys a user types while it waits for the terminal to answer
// a query were lost: "select 1;" ran as "elect 1;".
func TestPushInputIsReadFirst(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		input []string
		keys  string
		want  string
	}{
		{"before the keys", []string{"sel"}, "ect 1;" + kEnter, "select 1;"},
		{"two calls in order", []string{"sel", "ect "}, "1;" + kEnter, "select 1;"},
		{"an escape sequence", []string{"ab" + kLeft}, "X" + kEnter, "aXb"},
		{"a whole line", []string{"select 1;" + kEnter}, "", "select 1;"},
		{"a bracketed paste", []string{"\x1b[200~a\rb\x1b[201~"}, kEnter, "a\nb"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ev, _ := feedEnv(t, tc.keys, feedOpts{})
			s := &Session{env: ev, canEdit: true}
			for _, in := range tc.input {
				b := []byte(in)
				s.PushInput(b)
				// The Session keeps a copy, so the caller may reuse its slice.
				for i := range b {
					b[i] = 'z'
				}
			}
			line, err := s.ReadLine("")
			if err != nil || line != tc.want {
				t.Errorf("ReadLine gave %q, %v, want %q", line, err, tc.want)
			}
		})
	}
	t.Run("a password", func(t *testing.T) {
		t.Parallel()
		ev, _ := feedEnv(t, "et"+kEnter, feedOpts{})
		s := &Session{env: ev, canEdit: true}
		s.PushInput([]byte("secr"))
		if pw, err := s.Password("pw: "); err != nil || pw != "secret" {
			t.Errorf("Password gave %q, %v, want %q", pw, err, "secret")
		}
	})
	t.Run("a plain read", func(t *testing.T) {
		t.Parallel()
		s := &Session{plain: bufio.NewReader(strings.NewReader("ect 1;\nselect 2;\n"))}
		b := []byte("sel")
		s.PushInput(b)
		copy(b, "zzz")
		for _, want := range []string{"select 1;", "select 2;"} {
			if line, err := s.ReadLine(""); err != nil || line != want {
				t.Errorf("ReadLine gave %q, %v, want %q", line, err, want)
			}
		}
	})
	t.Run("drawn once", func(t *testing.T) {
		t.Parallel()
		// The keys that PushInput gave are all waiting, so the line is
		// drawn once they are read, as for a paste (D67).
		calls := 0
		ev, _ := feedEnv(t, kEnter, feedOpts{Highlighter: HighlighterFunc(func(*LineStyle) { calls++ })})
		s := &Session{env: ev, canEdit: true}
		s.PushInput([]byte("select 1;"))
		if _, err := s.ReadLine(""); err != nil {
			t.Fatal(err)
		}
		if calls > 3 {
			t.Errorf("the highlighter ran %d times for 9 keys that were all waiting", calls)
		}
	})
	t.Run("a closed session", func(t *testing.T) {
		t.Parallel()
		ev, _ := feedEnv(t, "", feedOpts{})
		s := &Session{env: ev, canEdit: true, closed: true}
		s.PushInput([]byte("x"))
		if len(ev.keys.input) != 0 {
			t.Errorf("a closed Session kept %q", ev.keys.input)
		}
	})
}

// TestASearchDrawsLaterRowsUnderTheProgramsPrompt checks that an entry of
// several rows that a search finds is drawn with its rows after the first
// where they are when the entry is recalled with Up: under the program's
// prompt, and not under the wider prompt of the search. usql found the second
// row moved right by the difference.
func TestASearchDrawsLaterRowsUnderTheProgramsPrompt(t *testing.T) {
	t.Parallel()
	draw := func(keys string) []string {
		ev, sink := feedEnv(t, keys, feedOpts{Continue: func(string) bool { return true }})
		ev.promptMarker, ev.cpromptMarker = "(nc)=> ", "-> "
		for _, h := range []string{"select 2\n;", "select * from blah;"} {
			ev.history.push(h)
		}
		// The edit loop alone, so that the screen holds what it drew last
		// rather than the line that Ctrl-C at the end of the keys erased.
		e := &editor.Editor{Opts: ev.opts, TermW: 80, CurRows: 1}
		ev.runEditLoop(e)
		ev.term.flush()
		return screenOf(sink.String(), 80)
	}
	// The continuation marker is padded to the width of "(nc)=> ".
	const second = "    -> ;"
	up := draw(kUp + kUp)
	if want := []string{"(nc)=> select 2", second}; !slices.Equal(up, want) {
		t.Fatalf("Up draws %q, want %q", up, want)
	}
	for _, tc := range []struct {
		keys  string
		first string
	}{
		{"\x12sele\x12", "(reverse-i-search)`sele': select 2"},
		// No older entry matches, so the search fails and keeps the last
		// match, as readline does.
		{"\x12sele\x12\x12", "(failed reverse-i-search)`sele': select 2"},
	} {
		if got, want := draw(tc.keys), []string{tc.first, second}; !slices.Equal(got, want) {
			t.Errorf("%q draws %q, want %q", tc.keys, got, want)
		}
	}
	if got, want := draw("\x12sele"), []string{"(reverse-i-search)`sele': select * from blah;"}; !slices.Equal(got, want) {
		t.Errorf("the first match draws %q, want %q", got, want)
	}
	// A match on the second row puts the cursor on it, after the padded
	// marker.
	ev, sink := feedEnv(t, "\x12;\x12", feedOpts{Continue: func(string) bool { return true }})
	ev.promptMarker, ev.cpromptMarker = "(nc)=> ", "-> "
	for _, h := range []string{"select 2\n;", "select * from blah;"} {
		ev.history.push(h)
	}
	ev.runEditLoop(&editor.Editor{Opts: ev.opts, TermW: 80, CurRows: 1})
	ev.term.flush()
	if _, row, col := screenAt(sink.String(), 80); row != 1 || col != len(second)-1 {
		t.Errorf("the cursor is at row %d column %d, want row 1 column %d", row, col, len(second)-1)
	}
}

// drawPrompt reads one line with the prompt text on a screen width columns
// wide, after the program wrote output, and returns the screen and where the
// cursor ends.
func drawPrompt(t *testing.T, width int, output, prompt, marker, keys string, opt feedOpts) ([]string, int, int) {
	t.Helper()
	return drawPromptVars(t, nil, width, output, prompt, marker, keys, opt)
}

// drawPromptVars is drawPrompt with the variables of an inputrc file set.
func drawPromptVars(t *testing.T, vars map[string]any, width int, output, prompt, marker, keys string, opt feedOpts) ([]string, int, int) {
	t.Helper()
	ev, _ := feedEnv(t, keys, opt)
	if vars != nil {
		ev.vars = vars
	}
	sink := &bytes.Buffer{}
	ev.term = newTerm(sink, termOptions{Sizer: fixedSize{cols: width, rows: 24}})
	ev.bb = newBBCode(ev.term)
	ev.promptMarker, ev.cpromptMarker = marker, marker
	// The wrap mark is not what this checks.
	ev.keys.isUTF8 = false
	for _, h := range []string{"select 1;"} {
		ev.history.push(h)
	}
	if output != "" {
		p := &Prompt{Session: &Session{env: ev}, markup: &MarkupWriter{env: ev}}
		if _, err := p.Write([]byte(output)); err != nil {
			t.Fatal(err)
		}
	}
	ev.editLine(prompt)
	ev.term.flush()
	return screenAt(sink.String(), width)
}

// TestThePromptMarksTextThatTakesNoWidth checks that what is between the
// bytes 1 and 2 in the prompt text or a marker takes no width, as readline
// counts what bash marks with \[ and \] (D71). hail asked for this, for a PS1
// that sets the title of the window.
func TestThePromptMarksTextThatTakesNoWidth(t *testing.T) {
	t.Parallel()
	// rline already measures an escape sequence that it knows as no width,
	// so these alone do not tell the markers from what it did before.
	const title = "\x01\x1b]0;user@host: ~\x07\x02"
	const green, reset = "\x01\x1b[32m\x02", "\x01\x1b[0m\x02"
	// tput sgr0 writes "\x1b(B\x1b[m", and rline counts the B of the first
	// sequence as a column. Between the markers it takes none.
	const sgr0 = "\x01\x1b(B\x1b[m\x02"
	// The line wraps, and the cursor goes back into the first row, so that
	// both widths decide where the rows break and where the cursor goes.
	keys := strings.Repeat("a", 30) + kEnter
	moved := strings.Repeat("a", 30) + kCtrlA + kRight + "b"
	for _, tc := range []struct {
		name, prompt, marker string
	}{
		{"a title in the prompt", title + "db", "> "},
		{"a title in the marker", "db", title + "> "},
		{"a color around the prompt", green + "db" + reset, "> "},
		{"a title and a color", title + green + "d" + reset + "b", "> "},
		{"a title at the end", "db", "> " + title},
		{"two markers together", "\x01\x02d\x01\x02b", "> "},
		{"tput sgr0 in the prompt", green + "db" + sgr0, "> "},
		{"tput sgr0 in the marker", "db", ">" + sgr0 + " "},
		// With no prompt text, the rows after the first line up under the
		// marker alone, so its width decides where they start.
		{"tput sgr0 in the marker alone", "", ">" + sgr0 + " "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			plain := strings.Map(func(r rune) rune {
				if r == 1 || r == 2 {
					return -1
				}
				return r
			}, tc.prompt)
			if plain != "" {
				plain = "db"
			}
			for _, k := range []string{keys, moved} {
				want, wantRow, wantCol := drawPrompt(t, 20, "", plain, "> ", k, feedOpts{})
				got, row, col := drawPrompt(t, 20, "", tc.prompt, tc.marker, k, feedOpts{})
				if !slices.Equal(got, want) || row != wantRow || col != wantCol {
					t.Errorf("%q: the screen shows\n%q\nwith the cursor at row %d column %d, want\n%q\nat row %d column %d",
						k, got, row, col, want, wantRow, wantCol)
				}
			}
		})
	}
}

// TestTheModeStringMarksTextThatTakesNoWidth checks that what is between the
// bytes 1 and 2 in the mode string takes no width (D53), as in the prompt.
func TestTheModeStringMarksTextThatTakesNoWidth(t *testing.T) {
	t.Parallel()
	keys := strings.Repeat("a", 30) + kEnter
	mode := func(s string) map[string]any {
		return map[string]any{"show-mode-in-prompt": true, "emacs-mode-string": s}
	}
	want, wantRow, wantCol := drawPromptVars(t, mode("@"), 20, "", "db", "> ", keys, feedOpts{})
	got, row, col := drawPromptVars(t, mode(`@\1\e(B\e[m\2`), 20, "", "db", "> ", keys, feedOpts{})
	if !slices.Equal(got, want) || row != wantRow || col != wantCol {
		t.Errorf("the screen shows\n%q\nwith the cursor at row %d column %d, want\n%q\nat row %d column %d",
			got, row, col, want, wantRow, wantCol)
	}
}

// TestThePromptWritesWhatTakesNoWidth checks that what is between the bytes 1
// and 2 reaches the terminal, and that the two bytes do not (D71).
func TestThePromptWritesWhatTakesNoWidth(t *testing.T) {
	t.Parallel()
	ev, _ := feedEnv(t, "x"+kEnter, feedOpts{})
	// With color on, so that the writer keeps the SGR sequences.
	sink := &bytes.Buffer{}
	ev.term = newTerm(sink, termOptions{Color: true, Sizer: fixedSize{cols: 80, rows: 24}})
	ev.bb = newBBCode(ev.term)
	ev.promptMarker, ev.cpromptMarker = "\x01\x1b(B\x1b[m\x02> ", "> "
	ev.editLine("\x01\x1b]0;title\x07\x02top\n\x01\x1b[1m\x02last")
	ev.term.flush()
	out := sink.String()
	for _, want := range []string{"\x1b]0;title\x07top\n", "\x1b[1mlast", "\x1b(B\x1b[m> "} {
		if !strings.Contains(out, want) {
			t.Errorf("the output does not hold %q:\n%q", want, out)
		}
	}
	if strings.ContainsAny(out, "\x01\x02") {
		t.Errorf("the output holds the byte 1 or 2:\n%q", out)
	}
}

// TestAPromptOfSeveralLines checks that only the last line of a prompt with
// newlines shares a row with the input and is redrawn, and that the lines
// before it are written once and again wherever readline draws the whole
// prompt again (D71). bash 5.3 with a PS1 of two lines draws these.
func TestAPromptOfSeveralLines(t *testing.T) {
	t.Parallel()
	complete := feedOpts{Completer: wordsCompleter([]string{"alpha", "alpine"})}
	words := make([]string, 12)
	for i := range words {
		words[i] = fmt.Sprintf("w%02d", i)
	}
	menu := feedOpts{Completer: wordsCompleter(words), CompletionMenu: true}
	for _, tc := range []struct {
		name, output, prompt, keys string
		opt                        feedOpts
		width                      int
		want                       []string
		row, col                   int
	}{
		{
			"two lines", "", "top\nlast", "ab" + kLeft + "x" + kEnter, feedOpts{}, 20,
			[]string{"top", "last$ axb"}, 1, 9,
		},
		{
			"three lines", "", "one\ntwo\nthree", "x" + kEnter, feedOpts{}, 20,
			[]string{"one", "two", "three$ x"}, 2, 8,
		},
		{
			"after output that did not end its row", "foo", "top\nlast", "x" + kEnter, feedOpts{}, 20,
			[]string{"footop", "last$ x"}, 1, 7,
		},
		{
			"a title in the first line", "", "\x01\x1b]0;t\x07\x02top\nlast", "x" + kEnter, feedOpts{}, 20,
			[]string{"top", "last$ x"}, 1, 7,
		},
		{
			// The rows after the first line up under "last$ ".
			"the last line wraps", "", "top\nlast", strings.Repeat("a", 20) + kEnter, feedOpts{}, 20,
			[]string{"top", "last$ " + strings.Repeat("a", 12), "    $ " + strings.Repeat("a", 8)}, 2, 14,
		},
		{
			"a list of completions", "", "top\nlast", "alp" + kTab + kTab + kEnter, complete, 20,
			[]string{"top", "last$ alp", "alpha   alpine", "top", "last$ alp"}, 4, 9,
		},
		{
			// Page Down in the menu lists every completion above the line.
			"the list of the completion menu", "", "top\nlast", "w" + kTab + kPageDown + kEnter, menu, 40,
			append(append([]string{"top", "last$"}, words...), "(12 possible completions)", "", "top", "last$ w"), 17, 7,
		},
		{
			// The search writes its prompt in place of the last line only, so
			// the first line stays where it was.
			"a search", "", "top\nlast", "\x12sel" + kEnter, feedOpts{}, 80,
			[]string{"top", "last$ select 1;"}, 1, 15,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, row, col := drawPrompt(t, tc.width, tc.output, tc.prompt, "$ ", tc.keys, tc.opt)
			if !slices.Equal(got, tc.want) || row != tc.row || col != tc.col {
				t.Errorf("the screen shows\n%q\nwith the cursor at row %d column %d, want\n%q\nat row %d column %d",
					got, row, col, tc.want, tc.row, tc.col)
			}
		})
	}
}

// TestTheCompletionListDrawsThePromptAgain checks that the line below the
// list of every completion, which Page Down in the completion menu prints,
// has its prompt, as the line above the list has, and that a prompt wider
// than the terminal starts on the first row of the line above the list and
// is drawn whole below it. Before, the line below the list had no prompt
// (D90), and the list started one row low (item 84 of docs/BACKLOG.md).
func TestTheCompletionListDrawsThePromptAgain(t *testing.T) {
	t.Parallel()
	words := make([]string, 12)
	for i := range words {
		words[i] = fmt.Sprintf("w%02d", i)
	}
	menu := feedOpts{Completer: wordsCompleter(words), CompletionMenu: true}
	const wide = "0123456789abcdefghijklmnopqrstuvwxyzABCD"
	for _, tc := range []struct {
		name, prompt string
		want         []string
		row, col     int
	}{
		{"a prompt of one row", "abc", slices.Concat([]string{"abc$"}, words,
			[]string{"(12 possible completions)", "", "abc$ w"}), 15, 6},
		{"a prompt wider than the terminal", wide, slices.Concat([]string{wide, "$"}, words,
			[]string{"(12 possible completions)", "", wide, "$ w"}), 17, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, row, col := drawPrompt(t, 40, "", tc.prompt, "$ ", "w"+kTab+kPageDown+kEnter, menu)
			if !slices.Equal(got, tc.want) || row != tc.row || col != tc.col {
				t.Errorf("the screen shows\n%q\nwith the cursor at row %d column %d, want\n%q\nat row %d column %d",
					got, row, col, tc.want, tc.row, tc.col)
			}
		})
	}
	// The prompt of the row after a newline is wider than the terminal, so
	// the line below the list has a row more for it (backlog item 106).
	t.Run("a prompt of a row wider than the terminal", func(t *testing.T) {
		t.Parallel()
		opt := menu
		opt.Continue = func(s string) bool { return s == "a" }
		ev, sink := feedEnv(t, "a"+kEnter+"w"+kTab+kPageDown+kEnter, opt)
		ev.term = newTerm(sink, termOptions{Sizer: fixedSize{cols: 40, rows: 24}})
		ev.bb = newBBCode(ev.term)
		ev.keys.isUTF8 = false
		ev.promptMarker, ev.cpromptMarker = "$ ", strings.Repeat("M", 43)+"> "
		ev.editLine("abc")
		ev.term.flush()
		got, row, col := screenAt(sink.String(), 40)
		want := slices.Concat([]string{"abc$"}, words,
			[]string{"(12 possible completions)", "", "abc$ a", strings.Repeat("M", 40), "MMM> w"})
		if !slices.Equal(got, want) || row != 17 || col != 6 {
			t.Errorf("the screen shows\n%q\nwith the cursor at row %d column %d, want\n%q\nat row 17 column 6",
				got, row, col, want)
		}
	})
}

// TestAPromptOfSeveralLinesAfterOutput checks that the whole prompt is drawn
// again below what a command such as dump-variables prints (D71).
func TestAPromptOfSeveralLinesAfterOutput(t *testing.T) {
	t.Parallel()
	got, row, col := drawPrompt(t, 40, "", "top\nlast", "$ ", "\x1bxdump-variables\r"+kEnter, feedOpts{})
	if len(got) < 4 || got[0] != "top" || !strings.Contains(got[2], " is set to ") {
		t.Fatalf("dump-variables did not print below the prompt:\n%q", got)
	}
	if tail := got[len(got)-2:]; !slices.Equal(tail, []string{"top", "last$"}) || row != len(got)-1 || col != 6 {
		t.Errorf("the screen ends with %q with the cursor at row %d column %d, want %q at row %d column 6",
			tail, row, col, []string{"top", "last$"}, len(got)-1)
	}
}

// TestAPromptOfSeveralLinesAfterAClear checks that a clear of the screen
// draws the whole prompt again at the top, as readline does (D71).
func TestAPromptOfSeveralLinesAfterAClear(t *testing.T) {
	t.Parallel()
	got, row, col := drawPrompt(t, 20, "", "top\nlast", "$ ", "x\x0cy"+kEnter, feedOpts{})
	// The screen here does not scroll, so the clear leaves the line where it
	// was, and the old rows above it stay. Only the rows from the line down
	// are what a terminal shows after the clear.
	want := []string{"top", "top", "last$ xy"}
	if !slices.Equal(got, want) || row != 2 || col != 8 {
		t.Errorf("the screen shows\n%q\nwith the cursor at row %d column %d, want\n%q\nat row 2 column 8", got, row, col, want)
	}
}

// TestSplitPrompt checks where a prompt text is split into the lines written
// once and the line that shares a row with the input (D71).
func TestSplitPrompt(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		prompt, lines, last string
	}{
		{"", "", ""},
		{"one", "", "one"},
		{"one\n", "one\n", ""},
		{"one\ntwo\nthree", "one\ntwo\n", "three"},
		{"one\x01\n\x02two", "", "one\x01\n\x02two"},
		{"\x01\x1b[1m\x02one\n\x01\x1b[0m\x02two", "\x01\x1b[1m\x02one\n", "\x01\x1b[0m\x02two"},
		// A 1 with no 2 hides the rest, newlines too.
		{"one\ntwo\x01\nthree", "one\n", "two\x01\nthree"},
	} {
		lines, last := splitPrompt(tc.prompt)
		if lines != tc.lines || last != tc.last {
			t.Errorf("splitPrompt(%q) = %q, %q, want %q, %q", tc.prompt, lines, last, tc.lines, tc.last)
		}
	}
}

// readLines reads one line for each Enter in keys, the way ReadLine reads
// them one after another, and returns what came back and what the terminal
// was sent.
func readLines(t *testing.T, ev *env, sink *bytes.Buffer, n int) ([]string, string) {
	t.Helper()
	var lines []string
	for range n {
		line, ok, err := ev.readLine("")
		if errors.Is(err, ErrInterrupted) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if ok {
			lines = append(lines, line)
		}
	}
	return lines, sink.String()
}

// TestReadLineKeepsHistoryAsAsked checks which lines ReadLine adds to the
// history: by default each line of two characters or more, with no copy of
// an earlier one, and with WithManualHistory none, as readline adds none
// (D72).
func TestReadLineKeepsHistoryAsAsked(t *testing.T) {
	t.Parallel()
	keys := "one" + kEnter + "x" + kEnter + "two" + kEnter + "one" + kEnter
	for _, tc := range []struct {
		name       string
		manual     bool
		duplicates bool
		want       []string
	}{
		// The second "one" moves to the end, and its first copy goes.
		{"by default", false, false, []string{"two", "one"}},
		{"with duplicates", false, true, []string{"one", "two", "one"}},
		{"by hand", true, false, nil},
		{"by hand with duplicates", true, true, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ev, sink := feedEnv(t, keys, feedOpts{})
			ev.manualHistory = tc.manual
			ev.history.allowDuplicates = tc.duplicates
			// A program that keeps its own history adds an entry before the
			// lines are read, and ReadLine must leave it alone.
			if tc.manual {
				ev.history.push("one")
				tc.want = []string{"one"}
			}
			lines, _ := readLines(t, ev, sink, 4)
			if want := []string{"one", "x", "two", "one"}; !slices.Equal(lines, want) {
				t.Fatalf("the lines are %q, want %q", lines, want)
			}
			got := ev.history.all()
			slices.Reverse(got)
			if !slices.Equal(got, tc.want) {
				t.Errorf("the history holds %q, oldest first, want %q", got, tc.want)
			}
		})
	}
}

// TestHistoryDuplicatesKeepEveryCopy checks that AddHistory keeps every copy
// of a line with WithHistoryDuplicates, and only the newest without it (D72).
func TestHistoryDuplicatesKeepEveryCopy(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		opts []Option
		want []string
	}{
		// The second "a" moves to the front, and its first copy goes.
		{nil, []string{"a", "b"}},
		{[]Option{WithHistoryDuplicates(true)}, []string{"a", "b", "a"}},
	} {
		p, err := New(append([]Option{WithStdin(strings.NewReader("")), WithStdout(io.Discard)}, tc.opts...)...)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range []string{"a", "b", "a"} {
			p.AddHistory(e)
		}
		if got := p.History(); !slices.Equal(got, tc.want) {
			t.Errorf("%d options: the history is %q, newest first, want %q", len(tc.opts), got, tc.want)
		}
		_ = p.Close()
	}
}

// TestManualHistoryReachesTheEditor checks that WithManualHistory reaches the
// editor that ReadLine uses (D72).
func TestManualHistoryReachesTheEditor(t *testing.T) {
	t.Parallel()
	for _, manual := range []bool{false, true} {
		p, err := New(WithStdin(strings.NewReader("")), WithStdout(io.Discard), WithManualHistory(manual))
		if err != nil {
			t.Fatal(err)
		}
		if p.env.manualHistory != manual {
			t.Errorf("WithManualHistory(%t) left the editor at %t", manual, p.env.manualHistory)
		}
		_ = p.Close()
	}
}

// newHistoryPrompt returns a Prompt that reads no keys, with opts.
func newHistoryPrompt(t *testing.T, opts ...Option) *Prompt {
	t.Helper()
	p, err := New(append([]Option{WithStdin(strings.NewReader("")), WithStdout(io.Discard)}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	return p
}

// oldestFirst returns the history of p, oldest first, as bash's history
// prints it.
func oldestFirst(p *Prompt) []string {
	h := p.History()
	slices.Reverse(h)
	return h
}

// TestHistoryControlFollowsBash checks that WithHistoryControl leaves out
// what HISTCONTROL leaves out in bash (D99). Each want is what bash 5.3
// printed with history after the same lines, run as bash --norc -i on
// 2026-11-30. bash applies HISTCONTROL to history -s as well, so AddHistory
// adds the lines here. Every case keeps every copy of a line, as bash does,
// except the last, which keeps D72.
func TestHistoryControlFollowsBash(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name       string
		control    HistoryControl
		duplicates bool
		lines      []string
		want       []string
	}{
		{"none", 0, true, []string{"echo a", "echo a", " echo b"}, []string{"echo a", "echo a", " echo b"}},
		{"ignorespace", HistoryIgnoreSpace, true,
			[]string{"echo a", " echo b", "\techo c"}, []string{"echo a", "\techo c"}},
		{"ignoredups", HistoryIgnoreDups, true,
			[]string{"echo a", "echo b", "echo b", "echo a"}, []string{"echo a", "echo b", "echo a"}},
		{"ignoredups with a space", HistoryIgnoreDups, true,
			[]string{"echo a", " echo a", "echo a"}, []string{"echo a", " echo a", "echo a"}},
		{"erasedups", HistoryEraseDups, true,
			[]string{"echo a", "echo b", "echo b", "echo a"}, []string{"echo b", "echo a"}},
		{"ignoreboth", HistoryIgnoreBoth, true,
			[]string{"echo a", " echo b", "echo a", "echo a"}, []string{"echo a"}},
		{"erasedups and ignorespace", HistoryEraseDups | HistoryIgnoreSpace, true,
			[]string{"echo a", " echo a"}, []string{"echo a"}},
		// D72 still moves a line that is there to the end.
		{"ignorespace without duplicates", HistoryIgnoreSpace, false,
			[]string{"echo a", "echo b", " echo c", "echo a"}, []string{"echo b", "echo a"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := newHistoryPrompt(t, WithHistoryControl(tc.control), WithHistoryDuplicates(tc.duplicates))
			for _, line := range tc.lines {
				p.AddHistory(line)
			}
			if got := oldestFirst(p); !slices.Equal(got, tc.want) {
				t.Errorf("the history is %q, oldest first, want %q", got, tc.want)
			}
		})
	}
}

// TestHistoryFilterComesAfterTheControl checks that WithHistoryFilter sees
// the newest entry as previous, and only the lines that the control kept,
// as bash tests HISTIGNORE after HISTCONTROL (D99). The filter stands for
// HISTIGNORE="&", which matches the previous line. With HISTCONTROL at
// ignorespace, bash 5.3 kept "echo a" and "echo b" of these lines.
func TestHistoryFilterComesAfterTheControl(t *testing.T) {
	t.Parallel()
	var asked [][2]string
	filter := func(line, previous string) bool {
		asked = append(asked, [2]string{line, previous})
		return line != previous
	}
	p := newHistoryPrompt(t, WithHistoryDuplicates(true),
		WithHistoryControl(HistoryIgnoreSpace), WithHistoryFilter(filter))
	for _, line := range []string{"echo a", "echo a", " echo b", "echo b"} {
		p.AddHistory(line)
	}
	if got, want := oldestFirst(p), []string{"echo a", "echo b"}; !slices.Equal(got, want) {
		t.Errorf("the history is %q, oldest first, want %q", got, want)
	}
	want := [][2]string{{"echo a", ""}, {"echo a", "echo a"}, {"echo b", "echo a"}}
	if !slices.Equal(asked, want) {
		t.Errorf("the filter was asked about %q, want %q", asked, want)
	}
}

// TestReadLineAppliesTheHistoryControl checks that the lines that ReadLine
// adds go through the control and the filter (D99), and that a line that
// is not kept leaves an earlier copy of itself in the history. Before D99, a
// line of one character and a line that Ctrl-C gave up took their earlier
// copies out.
func TestReadLineAppliesTheHistoryControl(t *testing.T) {
	t.Parallel()
	keys := " secret" + kEnter + "x" + kEnter + "select 1\x03" + "drop" + kEnter + "two" + kEnter
	for _, duplicates := range []bool{true, false} {
		ev, sink := feedEnv(t, keys, feedOpts{})
		ev.history.allowDuplicates = duplicates
		ev.history.control = HistoryIgnoreSpace
		ev.history.filter = func(line, _ string) bool { return line != "drop" }
		// Earlier copies, as a history file gives them.
		ev.history.push("x")
		ev.history.push("select 1")
		lines, _ := readLines(t, ev, sink, 5)
		if want := []string{" secret", "x", "drop", "two"}; !slices.Equal(lines, want) {
			t.Fatalf("duplicates %t: the lines are %q, want %q", duplicates, lines, want)
		}
		got := ev.history.all()
		slices.Reverse(got)
		if want := []string{"x", "select 1", "two"}; !slices.Equal(got, want) {
			t.Errorf("duplicates %t: the history holds %q, oldest first, want %q", duplicates, got, want)
		}
	}
}

// TestHistoryControlKeepsEveryLine checks that ReadLine adds every line
// that is not empty when the program gives WithHistoryControl, as bash does
// (D103), and that without it a line must hold two characters or more, as in
// isocline. Each want with a control is what bash 5.3 printed with history
// after the same lines, typed at bash --norc -i under a pseudo-terminal on
// 2026-11-30, with HISTCONTROL at the value that the control is named for.
// bash kept the line of one character and the lines of only spaces, left out
// the empty line, and left out the lines of spaces under ignorespace, since
// they start with a space. A line that Ctrl-C gives up never goes in.
func TestHistoryControlKeepsEveryLine(t *testing.T) {
	t.Parallel()
	keys := "Q" + kEnter + "   " + kEnter + " " + kEnter + kEnter + "abc\x03" + "Q" + kEnter
	for _, tc := range []struct {
		name    string
		given   bool
		control HistoryControl
		want    []string
	}{
		{"without a control", false, 0, []string{"   "}},
		{"none", true, 0, []string{"Q", "   ", " ", "Q"}},
		{"ignorespace", true, HistoryIgnoreSpace, []string{"Q", "Q"}},
		{"ignoredups", true, HistoryIgnoreDups, []string{"Q", "   ", " ", "Q"}},
		{"erasedups", true, HistoryEraseDups, []string{"   ", " ", "Q"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ev, sink := feedEnv(t, keys, feedOpts{})
			ev.history.allowDuplicates = true
			ev.history.control = tc.control
			ev.history.everyLine = tc.given
			lines, _ := readLines(t, ev, sink, 6)
			if want := []string{"Q", "   ", " ", "", "Q"}; !slices.Equal(lines, want) {
				t.Fatalf("the lines are %q, want %q", lines, want)
			}
			got := ev.history.all()
			slices.Reverse(got)
			if !slices.Equal(got, tc.want) {
				t.Errorf("the history holds %q, oldest first, want %q", got, tc.want)
			}
		})
	}
}

// TestHistoryControlReachesTheHistory checks that WithHistoryControl, at
// any value, tells the history to keep every line that is not empty, and
// that its absence leaves the rule of two characters (D103).
func TestHistoryControlReachesTheHistory(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		opts []Option
		want bool
	}{
		{"without the option", nil, false},
		{"at zero", []Option{WithHistoryControl(0)}, true},
		{"at ignoreboth", []Option{WithHistoryControl(HistoryIgnoreBoth)}, true},
	} {
		p := newHistoryPrompt(t, tc.opts...)
		if got := p.env.history.everyLine; got != tc.want {
			t.Errorf("%s: the history keeps every line: %t, want %t", tc.name, got, tc.want)
		}
	}
}

// TestHistoryFileLimitKeepsTheNewest checks that WithHistoryFileLimit writes
// the newest entries to the file, as bash truncates the file to
// HISTFILESIZE by removing the oldest, and that the history itself keeps
// every entry (D99). Zero writes an empty file, as HISTFILESIZE=0 truncates
// the file to zero size in bash.
func TestHistoryFileLimitKeepsTheNewest(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		opts []Option
		want string
	}{
		{"by default", nil, "one\ntwo\nthree\n"},
		{"with no limit", []Option{WithHistoryFileLimit(NoHistoryLimit)}, "one\ntwo\nthree\n"},
		{"at two", []Option{WithHistoryFileLimit(2)}, "two\nthree\n"},
		{"above the history", []Option{WithHistoryFileLimit(9)}, "one\ntwo\nthree\n"},
		{"at zero", []Option{WithHistoryFileLimit(0)}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			name := filepath.Join(t.TempDir(), "history")
			p := newHistoryPrompt(t, append([]Option{WithHistoryFile(name)}, tc.opts...)...)
			for _, line := range []string{"one", "two", "three"} {
				p.AddHistory(line)
			}
			if err := p.SaveHistory(); err != nil {
				t.Fatal(err)
			}
			b, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			if string(b) != tc.want {
				t.Errorf("the file holds %q, want %q", b, tc.want)
			}
			if got := oldestFirst(p); !slices.Equal(got, []string{"one", "two", "three"}) {
				t.Errorf("the history holds %q after the save, want every entry", got)
			}
		})
	}
}

// TestReadLineKeepsTheHistoryLimit checks that lines read with ReadLine fill
// the history to its limit, and that a read that gives no line takes no
// entry out, as bash keeps HISTSIZE lines. With HISTSIZE=3, bash 5.3 run as
// bash --norc -i on 2026-11-30 listed ":three", ":four" and "history" after
// the lines ":one", ":three", ":four" and "history". Before the fix each read
// with a full history took the oldest entry out for the line being read, and
// so the history held one entry fewer than its limit.
func TestReadLineKeepsTheHistoryLimit(t *testing.T) {
	t.Parallel()
	ev, sink := feedEnv(t, "one"+kEnter+"three"+kEnter+"four"+kEnter+"history"+kEnter, feedOpts{})
	ev.history.max = 3
	readLines(t, ev, sink, 4)
	// The input ends here, and the read that finds the end gives no line.
	_, _, _ = ev.readLine("")
	got := ev.history.all()
	slices.Reverse(got)
	if want := []string{"three", "four", "history"}; !slices.Equal(got, want) {
		t.Errorf("the history holds %q, oldest first, want %q", got, want)
	}
}

// TestNoHistoryLimitKeepsEveryEntry checks that WithHistoryLimit with
// NoHistoryLimit keeps every entry, as a negative HISTSIZE does in bash,
// where the default keeps DefaultHistoryEntries (D99).
func TestNoHistoryLimitKeepsEveryEntry(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		opts []Option
		want int
	}{
		{nil, DefaultHistoryEntries},
		{[]Option{WithHistoryLimit(NoHistoryLimit)}, DefaultHistoryEntries + 100},
	} {
		p := newHistoryPrompt(t, tc.opts...)
		for i := range DefaultHistoryEntries + 100 {
			p.AddHistory("line " + strconv.Itoa(i))
		}
		if got := len(p.History()); got != tc.want {
			t.Errorf("%d options: the history holds %d entries, want %d", len(tc.opts), got, tc.want)
		}
	}
}

// TestTheLineStartsWithText checks that a line can start with text, with the
// cursor at its end and an undo that takes it out, as bash's read -e -i
// starts it (D73).
func TestTheLineStartsWithText(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, keys, want string
	}{
		{"as it is", kEnter, "hello"},
		{"with the cursor at its end", "!" + kEnter, "hello!"},
		{"moved before", kCtrlA + "Q" + kEnter, "Qhello"},
		{"taken out by undo", "\x1f" + "Z" + kEnter, "Z"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ev, sink := feedEnv(t, tc.keys+"next"+kEnter, feedOpts{})
			ev.initial, ev.hasInitial = "hello", true
			lines, _ := readLines(t, ev, sink, 2)
			// The text is for one line only.
			if want := []string{tc.want, "next"}; !slices.Equal(lines, want) {
				t.Errorf("the lines are %q, want %q", lines, want)
			}
		})
	}
}

// TestReadLineWithWithoutATerminal checks that the text is not used when
// there is no terminal to edit on, as bash does not use it (D73).
func TestReadLineWithWithoutATerminal(t *testing.T) {
	t.Parallel()
	p, err := New(WithStdin(strings.NewReader("typed\n")), WithStdout(io.Discard))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()
	line, err := p.ReadLineWith("", "hello")
	if err != nil || line != "typed" {
		t.Errorf("ReadLineWith gave %q, %v, want %q", line, err, "typed")
	}
	if p.env.hasInitial {
		t.Error("the text stayed for the next line")
	}
}

// TestTheEndOfInputStaysOnTheLine checks that Ctrl-D on an empty line leaves
// the cursor on the line, as readline leaves it, so that bash can write
// "exit" after the prompt, and that a finished line still moves below it
// (D74).
func TestTheEndOfInputStaysOnTheLine(t *testing.T) {
	t.Parallel()
	// Ctrl-C gives a line up and moves below it, as the terminal does when
	// it turns Ctrl-C into a signal for readline.
	ev, sink := feedEnv(t, "ab"+kEnter+"cd"+"\x03"+kCtrlD, feedOpts{})
	ev.promptMarker = "$ "
	_, out := readLines(t, ev, sink, 3)
	screen, row, col := screenAt(out, 80)
	if want := []string{"$ ab", "$ cd^C", "$"}; !slices.Equal(screen, want) || row != 2 || col != 2 {
		t.Errorf("the screen shows %q with the cursor at row %d column %d, want %q at row 2 column 2",
			screen, row, col, want)
	}
}

// TestCompletionsCanKeepTheirOrder checks that a completer can keep the order
// it gives, as bash's complete -o nosort asks, in readline's list and in the
// completion menu, and that both sort it otherwise (D75).
func TestCompletionsCanKeepTheirOrder(t *testing.T) {
	t.Parallel()
	// Each starts with the q that is typed before Tab.
	words := []string{"qzeta", "qalpha", "qmu"}
	completer := func(keep bool) Completer {
		return CompleterFunc(func(c *Completion, prefix string) {
			if keep {
				c.KeepOrder()
			}
			for _, w := range words {
				c.AddCandidate(Candidate{Replacement: w, DeleteBefore: len(prefix)})
			}
		})
	}
	for _, tc := range []struct {
		name string
		keep bool
		menu bool
		want []string
	}{
		{"readline's list, sorted", false, false, []string{"qalpha", "qmu", "qzeta"}},
		{"readline's list, kept", true, false, words},
		// The menu sorts by length first.
		{"the menu, sorted", false, true, []string{"qmu", "qzeta", "qalpha"}},
		{"the menu, kept", true, true, words},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			opt := feedOpts{Completer: completer(tc.keep), CompletionMenu: tc.menu}
			if tc.menu {
				// The menu numbers its entries, and a digit picks one. A
				// word is typed first, because Tab on an empty line opens no
				// menu.
				for i, want := range tc.want {
					if got, _, _ := feedWith(t, "q"+kTab+strconv.Itoa(i+1)+kEnter, opt); got != want {
						t.Errorf("entry %d of the menu is %q, want %q", i+1, got, want)
					}
				}
				return
			}
			// readline lists them on the second Tab.
			_, _, _, out := feedSession(t, "q"+kTab+kTab+kEnter, opt)
			screen := strings.Join(screenOf(out, 80), "\n")
			var at []int
			for _, w := range tc.want {
				at = append(at, strings.Index(screen, w))
			}
			if slices.Contains(at, -1) || !slices.IsSorted(at) {
				t.Errorf("the completions are not shown in the order %q:\n%s", tc.want, screen)
			}
		})
	}
}

// runWith reads one line from the keys, after setup has changed the Session,
// and returns the line and where the cursor ended.
func runWith(t *testing.T, keys string, setup func(s *Session) error) (string, int) {
	t.Helper()
	ev, _ := feedEnv(t, keys, feedOpts{})
	if err := setup(&Session{env: ev}); err != nil {
		t.Fatal(err)
	}
	e := &editor.Editor{Opts: ev.opts, TermW: 80, CurRows: 1}
	ev.runEditLoop(e)
	return e.Input.String(), e.Pos
}

// TestBindChangesTheKeymaps checks that Bind and Unbind change what a key
// runs while the Session is in use, as bash's bind and bind -r do (D76).
func TestBindChangesTheKeymaps(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, keys string
		setup      func(s *Session) error
		want       string
	}{
		{"a command", "ab\x18aX" + kEnter, func(s *Session) error {
			return s.Bind("emacs", `\C-xa`, "beginning-of-line")
		}, "Xab"},
		{"a macro", "ab\x18m" + kEnter, func(s *Session) error {
			return s.Bind("emacs", `\C-xm`, `"\C-ahi "`)
		}, "hi ab"},
		{"over a default", "ab\x01X" + kEnter, func(s *Session) error {
			return s.Bind("emacs", `\C-a`, "end-of-line")
		}, "abX"},
		{"in emacs-meta, after Esc", "ab\x1bqX" + kEnter, func(s *Session) error {
			return s.Bind("emacs-meta", "q", "beginning-of-line")
		}, "Xab"},
		{"in emacs-ctlx, after Ctrl-X", "ab\x18qX" + kEnter, func(s *Session) error {
			return s.Bind("emacs-ctlx", "q", "beginning-of-line")
		}, "Xab"},
		{"the keymap of the editing mode", "ab\x18aX" + kEnter, func(s *Session) error {
			return s.Bind("", `\C-xa`, "beginning-of-line")
		}, "Xab"},
		{"the keymap of vi's insert mode", "ab\x18aX" + kEnter, func(s *Session) error {
			if err := s.SetVariable("editing-mode", "vi"); err != nil {
				return err
			}
			return s.Bind("", `\C-xa`, "beginning-of-line")
		}, "Xab"},
		{"taken away", "ab\x01X" + kEnter, func(s *Session) error {
			return s.Unbind("emacs", `\C-a`)
		}, "abX"},
		{"taken away and bound again", "ab\x01X" + kEnter, func(s *Session) error {
			if err := s.Unbind("emacs", `\C-a`); err != nil {
				return err
			}
			return s.Bind("emacs", `\C-a`, "beginning-of-line")
		}, "Xab"},
		{"a longer sequence taken away leaves the shorter", "ab\x18\x18X" + kEnter, func(s *Session) error {
			if err := s.Bind("emacs", `\C-x\C-xz`, "end-of-line"); err != nil {
				return err
			}
			return s.Unbind("emacs", `\C-x\C-xz`)
		}, "Xab"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got, _ := runWith(t, tc.keys, tc.setup); got != tc.want {
				t.Errorf("the line is %q, want %q", got, tc.want)
			}
		})
	}
}

// TestBindRefusesWhatItCannotBind checks the errors of Bind and Unbind (D76).
func TestBindRefusesWhatItCannotBind(t *testing.T) {
	t.Parallel()
	ev, _ := feedEnv(t, "", feedOpts{})
	s := &Session{env: ev}
	for _, tc := range []struct {
		name string
		err  error
		want error
	}{
		{"no such command", s.Bind("emacs", `\C-xa`, "no-such-command"), ErrUnknownCommand},
		{"no such keymap", s.Bind("emacs-fancy", `\C-xa`, "beginning-of-line"), ErrUnknownKeymap},
		{"no keys", s.Bind("emacs", "", "beginning-of-line"), ErrInvalidSequence},
		{"an empty macro", s.Bind("emacs", `\C-xa`, `""`), ErrInvalidSequence},
		{"unbind in no such keymap", s.Unbind("emacs-fancy", `\C-a`), ErrUnknownKeymap},
		{"unbind no keys", s.Unbind("emacs", ""), ErrInvalidSequence},
	} {
		if !errors.Is(tc.err, tc.want) {
			t.Errorf("%s: the error is %v, want %v", tc.name, tc.err, tc.want)
		}
	}
	closed := &Session{env: ev, closed: true}
	if err := closed.Bind("emacs", `\C-a`, "end-of-line"); !errors.Is(err, ErrClosed) {
		t.Errorf("a closed Session bound a key, with %v", err)
	}
}

// TestAddCommandIsBindX checks that a command added after New can be bound
// to a key and can read and replace the line and the cursor, as bash's bind
// -x does with READLINE_LINE and READLINE_POINT (D76).
func TestAddCommandIsBindX(t *testing.T) {
	t.Parallel()
	got, point := runWith(t, "hello\x02\x02\x18x"+kEnter, func(s *Session) error {
		err := s.AddCommand("test-wrap", CommandFunc(func(l *Line) {
			l.Replace("("+l.Text()+")", l.Cursor()+1)
		}))
		if err != nil {
			return err
		}
		return s.Bind("emacs", `\C-xx`, "test-wrap")
	})
	if got != "(hello)" || point != 4 {
		t.Errorf("the line is %q at %d, want %q at 4", got, point, "(hello)")
	}
	ev, _ := feedEnv(t, "", feedOpts{})
	s := &Session{env: ev}
	if err := s.AddCommand("beginning-of-line", CommandFunc(func(*Line) {})); !errors.Is(err, ErrCommandExists) {
		t.Errorf("AddCommand took readline's name, with %v", err)
	}
	for range 2 {
		if err := s.AddCommand("test-again", CommandFunc(func(*Line) {})); err != nil {
			t.Errorf("AddCommand did not replace a command of the program's: %v", err)
		}
	}
}

// TestBindingsListsTheKeymap checks what Bindings gives: each sequence as
// readline prints it, with the command or the macro text, sorted by its
// bytes, and under emacs-ctlx only the keys after Ctrl-X (D76).
func TestBindingsListsTheKeymap(t *testing.T) {
	t.Parallel()
	ev, _ := feedEnv(t, "", feedOpts{})
	s := &Session{env: ev}
	for _, b := range [][3]string{
		{"emacs", `\C-xm`, `"hi\t"`},
		{"emacs", `\C-xa`, "end-of-line"},
		{"emacs", `\C-a`, "end-of-line"},
	} {
		if err := s.Bind(b[0], b[1], b[2]); err != nil {
			t.Fatal(err)
		}
	}
	all, err := s.Bindings("emacs")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []Binding{
		{Keys: `\C-a`, Command: "end-of-line"},
		{Keys: `\C-xa`, Command: "end-of-line"},
		{Keys: `\C-xm`, Macro: `hi\C-i`},
		{Keys: `\e[A`, Command: "previous-history"},
	} {
		if !slices.Contains(all, want) {
			t.Errorf("Bindings(emacs) lacks %+v", want)
		}
	}
	if !slices.IsSortedFunc(all, func(a, b Binding) int {
		return strings.Compare(inputrc.Unescape(a.Keys), inputrc.Unescape(b.Keys))
	}) {
		t.Error("Bindings(emacs) is not sorted by the bytes of each sequence")
	}
	if slices.Contains(all, Binding{Keys: `\C-a`, Command: "beginning-of-line"}) {
		t.Error("Bindings(emacs) still lists the binding that Bind replaced")
	}
	ctlx, err := s.Bindings("emacs-ctlx")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(ctlx, Binding{Keys: "a", Command: "end-of-line"}) || slices.ContainsFunc(ctlx, func(b Binding) bool {
		return b.Keys == `\C-a`
	}) {
		t.Errorf("Bindings(emacs-ctlx) is %+v, want only the keys after Ctrl-X", ctlx)
	}
	if _, err := s.Bindings("emacs-fancy"); !errors.Is(err, ErrUnknownKeymap) {
		t.Errorf("Bindings(emacs-fancy) gave %v, want ErrUnknownKeymap", err)
	}
}

// TestSetVariableReadsAsReadlineDoes checks that SetVariable reads a value as
// a line of an inputrc file is read, that Variables gives it back as bash's
// bind -v prints it, and that editing-mode and bell-style take effect (D76).
func TestSetVariableReadsAsReadlineDoes(t *testing.T) {
	t.Parallel()
	ev, _ := feedEnv(t, "", feedOpts{})
	ev.beep, ev.term.beep = true, true
	s := &Session{env: ev}
	for _, v := range [][3]string{
		{"completion-query-items", "5", "5"},
		{"show-all-if-ambiguous", "on", "on"},
		{"mark-directories", "Off", "off"},
		{"comment-begin", "--", "--"},
		{"editing-mode", "vi", "vi"},
		{"bell-style", "none", "none"},
		// readline has no default for isearch-terminators, and bash's bind
		// sets it and bind -v then lists it.
		{"isearch-terminators", "ab", "ab"},
	} {
		if err := s.SetVariable(v[0], v[1]); err != nil {
			t.Fatalf("SetVariable(%q, %q): %v", v[0], v[1], err)
		}
		if got := s.Variables()[v[0]]; got != v[2] {
			t.Errorf("after SetVariable(%q, %q), Variables gives %q, want %q", v[0], v[1], got, v[2])
		}
	}
	// Each value is still there after the ones set after it.
	for name, want := range map[string]string{"completion-query-items": "5", "comment-begin": "--"} {
		if got := s.Variables()[name]; got != want {
			t.Errorf("%s reads %q after later variables were set, want %q", name, got, want)
		}
	}
	if !ev.viMode {
		t.Error("editing-mode vi did not switch to vi")
	}
	if ev.term.beep {
		t.Error("bell-style none did not turn the bell off")
	}
	if got := s.Variables()["blink-matching-paren"]; got != "off" {
		t.Errorf("a variable that was never set reads %q, want readline's default off", got)
	}
	if err := s.SetVariable("no-such-variable", "on"); !errors.Is(err, ErrUnknownVariable) {
		t.Errorf("an unknown variable gave %v, want ErrUnknownVariable", err)
	}
	if err := s.SetVariable("comment-begin", "a\n\"\\C-a\": end-of-line"); !errors.Is(err, ErrInvalidValue) {
		t.Errorf("a value with a line break gave %v, want ErrInvalidValue", err)
	}
	if err := s.SetVariable("editing-mode", "ed"); err == nil {
		t.Error("editing-mode took a mode that readline does not have")
	}
}

// TestSetVariableTakesEffectAtTheNextLine checks that a variable set between
// two lines reaches the editor, as comment-begin does for insert-comment, and
// that a value is read as the type of its variable, so that the text "1" is
// text (D76).
func TestSetVariableTakesEffectAtTheNextLine(t *testing.T) {
	t.Parallel()
	for _, begin := range []string{"--", "1"} {
		got, _ := runWith(t, "ab\x1b#", func(s *Session) error {
			return s.SetVariable("comment-begin", begin)
		})
		if want := begin + "ab"; got != want {
			t.Errorf("insert-comment after comment-begin %q gave %q, want %q", begin, got, want)
		}
	}
}

// TestVariablesReadAsReadlineDoes checks that a value of a variable is read
// as readline 8.3 reads it, whether it comes from an inputrc file, from the
// user's file, from WithInputrcLines, from ReadInputrc, from ParseAndBind or
// from SetVariable. A number is read up to the first character that is not
// part of it, and kept to the low 32 bits as a C int keeps it. Some number
// variables have a lowest value, and an empty number has a value of its own
// for some of them. An on or off variable with no value is on. A text
// variable takes the rest of the line without the spaces at its end, and a
// value that starts with a double quote ends at the closing quote. A single
// quote is part of the value, so a number in single quotes is 0.
// isearch-terminators takes one word, which single quotes join. The parser
// of inputrc reads each value, and rline takes what it gives (D109, D129).
// TestValuesThatReadlineRefusesAreFaults holds the values that are faults.
// Each want is what bash 5.3.20's bind -v printed after the lines, as the
// value of INPUTRC, on 2026-11-30, on 2026-12-02 for the text values, and on
// 2026-12-04 for the values in quotes (backlog item 134).
//
// inputrc v0.11.4 gave "ab cd" for the two cases of isearch-terminators
// that bash gives "ab" for, and v0.11.5 fixed them.
//
// It sets INPUTRC, so it does not run in parallel.
func TestVariablesReadAsReadlineDoes(t *testing.T) {
	for _, tc := range []struct {
		lines      []string
		name, want string
	}{
		{[]string{"set completion-query-items 12abc"}, "completion-query-items", "12"},
		{[]string{"set completion-display-width 7x"}, "completion-display-width", "7"},
		{[]string{"set completion-prefix-display-length 3z"}, "completion-prefix-display-length", "3"},
		{[]string{"set history-size 25q"}, "history-size", "25"},
		{[]string{"set keyseq-timeout 250x"}, "keyseq-timeout", "250"},
		{[]string{"set keyseq-timeout abc"}, "keyseq-timeout", "0"},
		{[]string{"set keyseq-timeout -1"}, "keyseq-timeout", "0"},
		{[]string{"set keyseq-timeout 2147483648"}, "keyseq-timeout", "0"},
		{[]string{"set history-size 99999999999999999999"}, "history-size", "-1"},
		{[]string{"set history-size 2147483648"}, "history-size", "-1"},
		{[]string{"set completion-query-items 4294967297"}, "completion-query-items", "1"},
		{[]string{"set completion-query-items -3"}, "completion-query-items", "0"},
		{[]string{"set completion-prefix-display-length -3"}, "completion-prefix-display-length", "0"},
		{[]string{"set completion-display-width -5"}, "completion-display-width", "-5"},
		{[]string{"set completion-display-width 2147483648"}, "completion-display-width", "-2147483648"},
		{[]string{"set completion-display-width -2147483649"}, "completion-display-width", "2147483647"},
		{[]string{"set mark-directories off", "set mark-directories"}, "mark-directories", "on"},
		{[]string{"set expand-tilde off", "set expand-tilde yes"}, "expand-tilde", "off"},
		{[]string{"set completion-query-items abc"}, "completion-query-items", "0"},
		{[]string{"set completion-display-width -3x"}, "completion-display-width", "-3"},
		{[]string{"set completion-prefix-display-length on"}, "completion-prefix-display-length", "0"},
		{[]string{"set completion-query-items +8"}, "completion-query-items", "8"},
		{[]string{"set completion-display-width 1.5"}, "completion-display-width", "1"},
		{[]string{"set history-size -1z"}, "history-size", "-1"},
		{[]string{"set completion-query-items 5", "set completion-query-items"}, "completion-query-items", "100"},
		{[]string{"set completion-display-width 5", "set completion-display-width"}, "completion-display-width", "-1"},
		{[]string{"set completion-prefix-display-length 3", "set completion-prefix-display-length"}, "completion-prefix-display-length", "0"},
		{[]string{"set history-size 5", "set history-size"}, "history-size", "500"},
		{[]string{"set keyseq-timeout 100", "set keyseq-timeout"}, "keyseq-timeout", "0"},
		{[]string{"set show-all-if-ambiguous 2"}, "show-all-if-ambiguous", "off"},
		{[]string{"set page-completions yes"}, "page-completions", "off"},
		{[]string{"set expand-tilde ON"}, "expand-tilde", "on"},
		{[]string{"set comment-begin 01"}, "comment-begin", "01"},
		{[]string{"set isearch-terminators 1"}, "isearch-terminators", "1"},
		{[]string{"set comment-begin a  b # c  "}, "comment-begin", "a  b # c"},
		{[]string{`set comment-begin "a b" c`}, "comment-begin", "a b"},
		{[]string{`set comment-begin "a b`}, "comment-begin", "a b"},
		{[]string{"set emacs-mode-string x\ty "}, "emacs-mode-string", "x\ty"},
		// Only a double quote ends a value. A single quote is part of a
		// text value, and isearch-terminators takes one word, which single
		// quotes join (backlog item 134).
		{[]string{"set comment-begin 'x'"}, "comment-begin", "'x'"},
		{[]string{`set comment-begin "x"`}, "comment-begin", "x"},
		{[]string{"set isearch-terminators ab cd"}, "isearch-terminators", "ab"},
		{[]string{"set isearch-terminators 'ab cd' ef"}, "isearch-terminators", "ab cd"},
		{[]string{`set isearch-terminators "ab cd"`}, "isearch-terminators", "ab"},
		{[]string{"set history-size '5'"}, "history-size", "0"},
		{[]string{`set history-size "5"`}, "history-size", "5"},
		{[]string{"set bell-style visible", `set bell-style "none"`}, "bell-style", "none"},
		// A bool whose value starts with a quote is off, as readline reads
		// only on or 1 as on. The first word counts, so on "x" is on (backlog
		// item 177, fixed in inputrc v0.11.6).
		{[]string{"set blink-matching-paren on", `set blink-matching-paren "on"`}, "blink-matching-paren", "off"},
		{[]string{"set blink-matching-paren on", "set blink-matching-paren 'on'"}, "blink-matching-paren", "off"},
		{[]string{`set blink-matching-paren on "x"`}, "blink-matching-paren", "on"},
	} {
		t.Run(strings.Join(tc.lines, "; "), func(t *testing.T) {
			checkVariableOnEveryPath(t, tc.lines, tc.name, tc.want, "")
		})
	}
}

// TestValuesThatReadlineRefusesAreFaults checks that a value that readline
// does not take for bell-style, editing-mode or keymap is a fault of the
// line, and that the variable stays as it was. A single quote is part of the
// value, so 'none' and 'vi' are not values that readline knows. Each want is
// what bash 5.3.20's bind -v printed after the lines, as the value of
// INPUTRC, on 2026-12-02 for the comment and on 2026-12-04 for the rest, and
// each fault is what it printed on standard error, after "readline: ", the
// file and the line (backlog item 134). The parser of inputrc finds each
// fault, and rline takes what it gives (D109, D129).
//
// It sets INPUTRC, so it does not run in parallel.
func TestValuesThatReadlineRefusesAreFaults(t *testing.T) {
	for _, tc := range []struct {
		lines             []string
		name, want, fault string
	}{
		{[]string{"set bell-style visible", "set bell-style none # c"}, "bell-style", "visible",
			"bell-style: could not set value to `none # c'"},
		{[]string{"set bell-style visible", "set bell-style 'none'"}, "bell-style", "visible",
			"bell-style: could not set value to `'none''"},
		{[]string{"set bell-style visible", "set bell-style foo"}, "bell-style", "visible",
			"bell-style: could not set value to `foo'"},
		{[]string{"set editing-mode 'vi'"}, "editing-mode", "emacs",
			"editing-mode: could not set value to `'vi''"},
		{[]string{"set keymap 'vi'"}, "keymap", "emacs",
			"keymap: could not set value to `'vi''"},
	} {
		t.Run(strings.Join(tc.lines, "; "), func(t *testing.T) {
			checkVariableOnEveryPath(t, tc.lines, tc.name, tc.want, tc.fault)
		})
	}
}

// TestABindingAfterAKeymapInQuotesStaysInTheKeymap checks that a binding
// after "set keymap 'vi'" goes to the keymap that was in use, because the
// quotes are part of the name and the line is a fault. bash 5.3.20 bound
// \C-xa in emacs and not in vi-command after these lines, as the value of
// INPUTRC, on 2026-12-04 (backlog item 134).
func TestABindingAfterAKeymapInQuotesStaysInTheKeymap(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "inputrc")
	if err := os.WriteFile(file, []byte("set keymap 'vi'\n\"\\C-xa\": end-of-line\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ev, _ := feedEnv(t, "", feedOpts{})
	s := &Session{env: ev}
	if err := s.ReadInputrc(file); err == nil {
		t.Error("ReadInputrc gave no error for set keymap 'vi'")
	}
	for _, km := range []struct {
		name  string
		bound bool
	}{{"emacs", true}, {"vi-command", false}} {
		binds, err := s.Bindings(km.name)
		if err != nil {
			t.Fatal(err)
		}
		bound := slices.Contains(binds, Binding{Keys: `\C-xa`, Command: "end-of-line"})
		if bound != km.bound {
			t.Errorf("\\C-xa runs end-of-line in %s: %v, want %v", km.name, bound, km.bound)
		}
	}
}

// TestASpaceBeforeTheColonBindsNothing checks that a key that a space ends,
// followed by a colon, binds nothing and is no fault. readline reads the
// name of the function as starting with the colon, and no function has such
// a name. bash 5.3.20 bound nothing for these lines on 2026-12-04, and
// printed no error (backlog item 177, fixed in inputrc v0.11.6).
func TestASpaceBeforeTheColonBindsNothing(t *testing.T) {
	t.Parallel()
	for _, line := range []string{
		`"\C-xa" : end-of-line`,
		`"\C-xa" : "abc"`,
	} {
		t.Run(line, func(t *testing.T) {
			t.Parallel()
			file := filepath.Join(t.TempDir(), "inputrc")
			if err := os.WriteFile(file, []byte(line+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			ev, _ := feedEnv(t, "", feedOpts{})
			s := &Session{env: ev}
			if err := s.ReadInputrc(file); err != nil {
				t.Errorf("ReadInputrc: %v, want no error, as bash prints none", err)
			}
			binds, err := s.Bindings("emacs")
			if err != nil {
				t.Fatal(err)
			}
			for _, b := range binds {
				if b.Keys == `\C-xa` {
					t.Errorf("\\C-xa is bound to %+v, want nothing bound", b)
				}
			}
		})
	}
}

// checkVariableOnEveryPath checks that lines set the variable called name to
// want on each of the six paths of TestVariablesReadAsReadlineDoes. When
// fault is not empty, the last line is a fault with that message, as
// readline words it. ReadInputrc, ParseAndBind and SetVariable then return an
// error, and the other three paths keep a notice that ends with the number of
// the line and the message. A notice of a variable that rline does not
// support can be there too.
func checkVariableOnEveryPath(t *testing.T, lines []string, name, want, fault string) {
	t.Helper()
	text := strings.Join(lines, "\n") + "\n"
	dir := t.TempDir()
	file := filepath.Join(dir, "inputrc")
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []struct {
		name string
		read func(ev *env, s *Session) error
	}{
		{"the inputrc file", func(ev *env, _ *Session) error {
			ev.readInputrc(&config{inputrcFile: file, appName: DefaultAppName})
			return nil
		}},
		{"the user's file", func(ev *env, _ *Session) error {
			t.Setenv("INPUTRC", file)
			ev.readInputrc(&config{userInputrc: true, appName: DefaultAppName})
			return nil
		}},
		{"WithInputrcLines", func(ev *env, _ *Session) error {
			ev.readInputrc(&config{inputrcLines: lines, appName: DefaultAppName})
			return nil
		}},
		{"ReadInputrc", func(_ *env, s *Session) error {
			return s.ReadInputrc(file)
		}},
		{"ParseAndBind", func(_ *env, s *Session) error {
			for _, line := range lines {
				if err := s.ParseAndBind(line); err != nil {
					return err
				}
			}
			return nil
		}},
		{"SetVariable", func(_ *env, s *Session) error {
			for _, line := range lines {
				_, value, _ := strings.Cut(strings.TrimPrefix(line, "set "+name), " ")
				if err := s.SetVariable(name, value); err != nil {
					return err
				}
			}
			return nil
		}},
	} {
		ev, _ := feedEnv(t, "", feedOpts{})
		s := &Session{env: ev}
		err := path.read(ev, s)
		notices := s.Notices()
		switch {
		case fault == "" && err != nil:
			t.Errorf("%q through %s: %v", lines, path.name, err)
			continue
		case fault != "" && path.name == "ReadInputrc", fault != "" && path.name == "ParseAndBind",
			fault != "" && path.name == "SetVariable":
			if err == nil {
				t.Errorf("%q through %s gave no error, want the fault %q", lines, path.name, fault)
			}
		case fault != "":
			end := fmt.Sprintf(": line %d: %s", len(lines), fault)
			if !slices.ContainsFunc(notices, func(n string) bool { return strings.HasSuffix(n, end) }) {
				t.Errorf("%q through %s: the notices are %q, want one that ends with %q", lines, path.name, notices, end)
			}
		}
		if got := s.Variables()[name]; got != want {
			t.Errorf("%q through %s: %s is %q, want %q as bash prints it", lines, path.name, name, got, want)
		}
	}
}

// TestIsearchTerminatorsFromAFileAreKeys checks that "set isearch-terminators
// 1" in an inputrc file makes the key 1 end an incremental search, as readline
// reads the value as a key sequence and not as a number. The search finds b
// in the line abc of the history, 1 ends it, and X goes in at the match.
func TestIsearchTerminatorsFromAFileAreKeys(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "inputrc")
	if err := os.WriteFile(file, []byte("set isearch-terminators 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ev, _ := feedEnv(t, "\x12b1X"+kEnter, feedOpts{})
	ev.readInputrc(&config{inputrcFile: file, appName: DefaultAppName})
	ev.history.push("abc")
	e := &editor.Editor{Opts: ev.opts, TermW: 80, CurRows: 1}
	ev.runEditLoop(e)
	if got := e.Input.String(); got != "aXbc" {
		t.Errorf("the line is %q, want %q", got, "aXbc")
	}
}

// TestReadInputrcGoesOverWhatIsThere checks that ReadInputrc reads a file
// over the bindings and variables in place, as bash's bind -f does, and
// that a missing file is an error (D76).
func TestReadInputrcGoesOverWhatIsThere(t *testing.T) {
	t.Parallel()
	rc := filepath.Join(t.TempDir(), "inputrc")
	if err := os.WriteFile(rc, []byte("set comment-begin --\n\"\\C-xb\": beginning-of-line\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, _ := runWith(t, "ab\x18b\x18aX"+kEnter, func(s *Session) error {
		if err := s.Bind("emacs", `\C-xa`, "end-of-line"); err != nil {
			return err
		}
		if err := s.ReadInputrc(rc); err != nil {
			return err
		}
		if v := s.Variables()["comment-begin"]; v != "--" {
			t.Errorf("comment-begin is %q after the file, want --", v)
		}
		return nil
	})
	// \C-xb from the file goes to the start, and \C-xa, bound before the
	// file, still goes to the end.
	if got != "abX" {
		t.Errorf("the line is %q, want %q", got, "abX")
	}
	ev, _ := feedEnv(t, "", feedOpts{})
	s := &Session{env: ev}
	if err := s.ReadInputrc(filepath.Join(t.TempDir(), "missing")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a missing file gave %v, want fs.ErrNotExist", err)
	}
	// A line that cannot be parsed is in the error, and the line after it
	// still counts.
	bad := filepath.Join(t.TempDir(), "inputrc")
	if err := os.WriteFile(bad, []byte("set editing-mode ed\nset comment-begin --\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var pe *inputrc.ParseError
	if err := s.ReadInputrc(bad); !errors.As(err, &pe) || pe.Name != bad || pe.Line != 1 {
		t.Errorf("a line that cannot be parsed gave %v, want the fault of line 1 of %s", err, bad)
	}
	if v := s.Variables()["comment-begin"]; v != "--" {
		t.Errorf("the line after the fault set comment-begin to %q, want --", v)
	}
}

// TestCommandsListsEveryCommand checks that Commands names readline's
// commands and rline's own, once each and sorted, as bash's bind -l lists
// them (D76).
func TestCommandsListsEveryCommand(t *testing.T) {
	t.Parallel()
	names := Commands()
	for _, want := range []string{"beginning-of-line", "yank-last-arg", "rline-menu-complete", "accept-line"} {
		if !slices.Contains(names, want) {
			t.Errorf("Commands lacks %s", want)
		}
	}
	if !slices.IsSorted(names) || len(slices.Compact(slices.Clone(names))) != len(names) {
		t.Error("Commands is not sorted, or names one twice")
	}
}

// TestParseAndBindReadsALineOfInputrc checks that ParseAndBind applies one
// line of an inputrc file, as readline's rl_parse_and_bind does for bash's
// bind (D77).
func TestParseAndBindReadsALineOfInputrc(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, keys string
		lines      []string
		want       string
	}{
		{"a command", "ab\x18aX" + kEnter, []string{`"\C-xa": beginning-of-line`}, "Xab"},
		{"a macro", "ab\x18m" + kEnter, []string{`"\C-xm": "\C-ahi "`}, "hi ab"},
		{"a key by its name", "ab\x01X" + kEnter, []string{`Control-a: end-of-line`}, "abX"},
		// bash 5.3.20's bind took a space for the colon in both forms on
		// 2026-11-30, and bind -p then listed these bindings.
		{"a space after the key", "ab\x18aX" + kEnter, []string{`"\C-xa" beginning-of-line`}, "Xab"},
		{"a space after the key name", "ab\x01X" + kEnter, []string{`Control-a end-of-line`}, "abX"},
		{"a variable", "ab\x1b#", []string{"set comment-begin --"}, "--ab"},
		{"the keymap of vi's insert mode", "ab\x18aX" + kEnter,
			[]string{"set editing-mode vi", `"\C-xa": beginning-of-line`}, "Xab"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, _ := runWith(t, tc.keys, func(s *Session) error {
				for _, line := range tc.lines {
					if err := s.ParseAndBind(line); err != nil {
						return err
					}
				}
				return nil
			})
			if got != tc.want {
				t.Errorf("the line is %q, want %q", got, tc.want)
			}
		})
	}
}

// TestParseAndBindRefusesALineAtFault checks the errors of ParseAndBind, and
// that a line at fault changes nothing (D77).
func TestParseAndBindRefusesALineAtFault(t *testing.T) {
	t.Parallel()
	ev, _ := feedEnv(t, "", feedOpts{})
	s := &Session{env: ev}
	for _, tc := range []struct {
		line string
		want error
	}{
		{`"\C-a": no-such-command`, ErrUnknownCommand},
		{"set no-such-variable on", ErrUnknownVariable},
		{`"\C-xm": ""`, ErrInvalidSequence},
		{"set comment-begin a\nset bell-style none", ErrInvalidValue},
	} {
		if err := s.ParseAndBind(tc.line); !errors.Is(err, tc.want) {
			t.Errorf("%q gave %v, want %v", tc.line, err, tc.want)
		}
	}
	// bash 5.3 refuses each of these lines. It binds `"\C-a" end-of-line`,
	// with a space and no colon, and refuses the line with neither.
	for _, line := range []string{"set keymap emacs-fancy", `"\C-a"end-of-line`, "set editing-mode ed", "$foo"} {
		if err := s.ParseAndBind(line); err == nil {
			t.Errorf("%q gave no error", line)
		}
	}
	if got := s.Variables()["comment-begin"]; got != "#" {
		t.Errorf("a line at fault set comment-begin to %q", got)
	}
	all, err := s.Bindings("emacs")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(all, Binding{Keys: `\C-a`, Command: "beginning-of-line"}) {
		t.Error("a line at fault changed the binding of \\C-a")
	}
}

// TestParseAndBindSetsOnlyTheLine checks that a line that sets one variable
// sets only that one, so that the variables it did not name keep no value of
// their own and raise no notice (D77).
func TestParseAndBindSetsOnlyTheLine(t *testing.T) {
	t.Parallel()
	ev, _ := feedEnv(t, "", feedOpts{})
	s := &Session{env: ev}
	if err := s.ParseAndBind("set comment-begin --"); err != nil {
		t.Fatal(err)
	}
	if n := s.Notices(); len(n) != 0 {
		t.Errorf("the notices are %q, want none", n)
	}
	if want := map[string]any{"comment-begin": "--"}; !maps.Equal(ev.vars, want) {
		t.Errorf("the variables set are %v, want %v", ev.vars, want)
	}
}

// pasteTerminal is a terminal with bracketed paste mode for the tests. It
// writes the sequences that turn the mode on and off, as tty_posix.go writes
// them, into the same buffer that the Session writes to, as a real terminal
// gets both. They are written out here because tty_posix.go builds only on
// Unix.
type pasteTerminal struct {
	*feedKeys

	out   *bytes.Buffer
	paste bool
}

func (p *pasteTerminal) startRaw() error {
	if p.paste {
		p.out.WriteString("\x1b[?2004h")
	}
	return nil
}

func (p *pasteTerminal) endRaw() {
	if p.paste {
		p.out.WriteString("\x1b[?2004l\r")
	}
}

func (p *pasteTerminal) setPaste(on bool)  { p.paste = on }
func (p *pasteTerminal) resizeEvent() bool { return false }
func (p *pasteTerminal) asyncStop() bool   { return false }
func (p *pasteTerminal) close() error      { return nil }

// TestTheEndOfInputWithBracketedPaste checks that at the end of the input
// the cursor moves below the line when bracketed paste mode was on, after
// the mode is turned off, as readline does, and stays on the line when it
// was off (D74, D78). bash 5.3 then writes "exit" on the next row, or on the
// prompt line.
func TestTheEndOfInputWithBracketedPaste(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		vars     map[string]any
		want     []string
		row, col int
	}{
		// The screen holds no row for the empty one the cursor moved to.
		{"with paste mode", nil, []string{"$ ab", "$"}, 2, 0},
		{"without paste mode", map[string]any{"enable-bracketed-paste": false}, []string{"$ ab", "$"}, 1, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ev, sink := feedEnv(t, "ab"+kEnter+kCtrlD, feedOpts{})
			ev.keys.ctrl = &pasteTerminal{feedKeys: ev.keys.src.(*feedKeys), out: sink}
			ev.vars = tc.vars
			ev.promptMarker = "$ "
			_, out := readLines(t, ev, sink, 2)
			screen, row, col := screenAt(out, 80)
			if !slices.Equal(screen, tc.want) || row != tc.row || col != tc.col {
				t.Errorf("the screen shows %q with the cursor at row %d column %d, want %q at row %d column %d\n%q",
					screen, row, col, tc.want, tc.row, tc.col, out)
			}
			// The bytes that bash 5.3 writes, recorded on a pseudo-terminal.
			if tc.vars == nil && !strings.HasSuffix(out, "\x1b[?2004l\r\n") {
				t.Errorf("the output ends %q, want the mode turned off, a carriage return and then a newline", out)
			}
		})
	}
}

// TestWhatTheLineWroteComesBeforePasteOff checks that what the line wrote
// reaches the terminal before raw mode ends, which turns bracketed paste off
// with a carriage return. Before, the "^C" after a line that Ctrl-C gave up
// came after it and landed at the start of the row. hail found it on a
// pseudo-terminal against bash 5.3, which writes "^C" and then the sequence
// (D78).
func TestWhatTheLineWroteComesBeforePasteOff(t *testing.T) {
	t.Parallel()
	ev, sink := feedEnv(t, "ab"+"\x03", feedOpts{})
	ev.keys.ctrl = &pasteTerminal{feedKeys: ev.keys.src.(*feedKeys), out: sink}
	ev.promptMarker = "$ "
	_, out := readLines(t, ev, sink, 1)
	if i, j := strings.LastIndex(out, "^C"), strings.LastIndex(out, "\x1b[?2004l\r"); i < 0 || j < i {
		t.Errorf("the output holds ^C at %d and the end of paste mode at %d, want ^C first:\n%q", i, j, out)
	}
	if screen := screenOf(out, 80); len(screen) == 0 || screen[0] != "$ ab^C" {
		t.Errorf("the screen shows %q, want the first row to be %q", screen, "$ ab^C")
	}
}

// TestTTYStatusRingsTheBell checks that tty-status rings the bell once and
// leaves the line and the screen as they were, on every system. bash 5.3 on
// Linux amd64 wrote only the bell for it under a pseudo-terminal on
// 2026-11-30, and drew nothing again (D110, D113).
func TestTTYStatusRingsTheBell(t *testing.T) {
	t.Parallel()
	// run reads keys with tty-status bound to Ctrl-X t, and returns the
	// line, what the terminal got and the bells.
	run := func(keys string) (string, string, string) {
		ev, sink := feedEnv(t, keys+kEnter, feedOpts{})
		// The bell goes to the error stream of the terminal.
		bells := &bytes.Buffer{}
		ev.term.beep, ev.term.stderr = true, bells
		s := &Session{env: ev}
		if err := s.Bind("emacs", `\C-xt`, "tty-status"); err != nil {
			t.Fatal(err)
		}
		e := &editor.Editor{Opts: ev.opts, TermW: 80, CurRows: 1}
		ev.runEditLoop(e)
		ev.term.flush()
		return e.Input.String(), sink.String(), bells.String()
	}
	line, out, bells := run("ab\x18tx")
	if line != "abx" {
		t.Errorf("the line is %q, want %q", line, "abx")
	}
	if bells != "\a" {
		t.Errorf("the bell rang %q, want once", bells)
	}
	// Nothing is drawn for tty-status, so the terminal gets what it gets
	// when the same line is typed without it.
	if _, want, _ := run("abx"); out != want {
		t.Errorf("the terminal got %q, want %q, as with no tty-status", out, want)
	}
}

// runCommandKeys reads one line from keys with cmd bound to Ctrl-X x, and
// returns the line and what the terminal got.
func runCommandKeys(t *testing.T, keys string, cmd CommandFunc, opt feedOpts) (string, string) {
	t.Helper()
	ev, sink := feedEnv(t, keys, opt)
	ev.promptMarker = "$ "
	s := &Session{env: ev}
	if err := s.AddCommand("test-command", cmd); err != nil {
		t.Fatal(err)
	}
	if err := s.Bind("emacs", `\C-xx`, "test-command"); err != nil {
		t.Fatal(err)
	}
	e := &editor.Editor{Opts: ev.opts, TermW: 80, CurRows: 1}
	ev.runEditLoop(e)
	ev.term.flush()
	return e.Input.String(), sink.String()
}

// TestACommandRunsAnother checks Line.Run: the command runs after the
// program's command returns, as a step of its own for undo (D80).
func TestACommandRunsAnother(t *testing.T) {
	t.Parallel()
	cmd := CommandFunc(func(l *Line) {
		l.Insert("!")
		l.Run("unix-line-discard")
	})
	for _, tc := range []struct {
		name, keys, want string
	}{
		{"it runs", "ab\x18x" + kEnter, ""},
		{"undo takes it back alone", "ab\x18x" + kUndo + kEnter, "ab!"},
		{"a second undo takes back the command", "ab\x18x" + kUndo + kUndo + kEnter, "ab"},
	} {
		if got, _ := runCommandKeys(t, tc.keys, cmd, feedOpts{}); got != tc.want {
			t.Errorf("%s: the line is %q, want %q", tc.name, got, tc.want)
		}
	}
	unknown := CommandFunc(func(l *Line) { l.Run("no-such-command") })
	if got, _ := runCommandKeys(t, "ab\x18x"+kEnter, unknown, feedOpts{}); got != "ab" {
		t.Errorf("a command that does not exist changed the line to %q", got)
	}
}

// TestACommandCompletesWithItsOwnCompleter checks Line.Complete: it
// completes with the completer it is given, as bash's complete-filename
// does, and the Session's completer is back afterwards (D80).
func TestACommandCompletesWithItsOwnCompleter(t *testing.T) {
	t.Parallel()
	cmd := CommandFunc(func(l *Line) {
		l.Complete("complete", wordsCompleter([]string{"zebra"}))
	})
	opt := feedOpts{Completer: wordsCompleter([]string{"select"})}
	if got, _ := runCommandKeys(t, "z\x18xs"+kTab+kEnter, cmd, opt); got != "zebra select " {
		t.Errorf("the line is %q, want %q", got, "zebra select ")
	}
	list := CommandFunc(func(l *Line) {
		l.Complete("possible-completions", wordsCompleter([]string{"zebra", "zulu"}))
	})
	_, out := runCommandKeys(t, "z\x18x"+kEnter, list, opt)
	if screen := strings.Join(screenOf(out, 80), "\n"); !strings.Contains(screen, "zebra") || !strings.Contains(screen, "zulu") {
		t.Errorf("possible-completions did not list the command's completions:\n%s", screen)
	}
}

// TestACommandSeesTheMarkAndTheCount checks Line.Mark, Line.SetMark and
// Line.CountGiven, which bash gives bind -x as READLINE_MARK and
// READLINE_ARGUMENT (D82).
func TestACommandSeesTheMarkAndTheCount(t *testing.T) {
	t.Parallel()
	type seen struct {
		mark, count int
		given       bool
	}
	var got []seen
	record := CommandFunc(func(l *Line) {
		got = append(got, seen{l.Mark(), l.Count(), l.CountGiven()})
	})
	// M-space sets the mark where the cursor is.
	runCommandKeys(t, "ab\x1b cd\x18x\x1b3\x18x"+kEnter, record, feedOpts{})
	if want := []seen{{2, 1, false}, {2, 3, true}}; !slices.Equal(got, want) {
		t.Errorf("the command saw %+v, want %+v", got, want)
	}
	set := CommandFunc(func(l *Line) { l.SetMark(1) })
	// Ctrl-X Ctrl-X goes to the mark that the command set.
	if line, _ := runCommandKeys(t, "abc\x18x\x18\x18X"+kEnter, set, feedOpts{}); line != "aXbc" {
		t.Errorf("the line is %q, want %q", line, "aXbc")
	}
}

// TestACommandKills checks Line.Kill: what it takes out goes on the kill
// ring, a kill right after another joins it, and yank brings it back
// (D83).
func TestACommandKills(t *testing.T) {
	t.Parallel()
	// The command kills the word before the cursor, as bash's
	// shell-backward-kill-word does.
	killWord := CommandFunc(func(l *Line) {
		text, cur := l.Text(), l.Cursor()
		start := strings.LastIndex(strings.TrimRight(text[:cur], " "), " ") + 1
		l.Kill(cur, start)
	})
	for _, tc := range []struct {
		name, keys, want string
	}{
		{"it takes the word out", "one two\x18x" + kEnter, "one "},
		{"yank brings it back", "one two\x18x" + kCtrlA + "\x19" + kEnter, "twoone "},
		{"two kills join", "one two three\x18x\x18x\x19" + kEnter, "one two three"},
		{"undo takes it back", "one two\x18x" + kUndo + kEnter, "one two"},
	} {
		if got, _ := runCommandKeys(t, tc.keys, killWord, feedOpts{}); got != tc.want {
			t.Errorf("%s: the line is %q, want %q", tc.name, got, tc.want)
		}
	}
}

// TestACommandHasTheTerminal checks Line.Release: the line goes off the
// screen, the command writes and reads the terminal, and the prompt and the
// line are drawn again below what it wrote, as bash does for bind -x (D81).
func TestACommandHasTheTerminal(t *testing.T) {
	t.Parallel()
	var read string
	cmd := CommandFunc(func(l *Line) {
		err := l.Release(func(rw io.ReadWriter) error {
			if _, err := io.WriteString(rw, "out\n"); err != nil {
				return fmt.Errorf("writing to the terminal: %w", err)
			}
			b := make([]byte, 3)
			if _, err := io.ReadFull(rw, b); err != nil {
				return fmt.Errorf("reading the terminal: %w", err)
			}
			read = string(b)
			return nil
		})
		if err != nil {
			t.Error(err)
		}
	})
	// The keys come all at once, so that one read takes all three bytes, and
	// the key after them goes to the line. A line with keys waiting is not
	// drawn, so the screen is checked below, with no keys after the command.
	line, _ := runCommandKeys(t, "ab\x18xyz\rc"+kEnter, cmd, feedOpts{Typeahead: true})
	if read != "yz\r" || line != "abc" {
		t.Errorf("the command read %q and the line is %q, want %q and %q", read, line, "yz\r", "abc")
	}
	// With no key after the command, the prompt and the line are drawn
	// again all the same.
	write := CommandFunc(func(l *Line) {
		_ = l.Release(func(rw io.ReadWriter) error {
			if _, err := io.WriteString(rw, "out\n"); err != nil {
				return fmt.Errorf("writing to the terminal: %w", err)
			}
			return nil
		})
	})
	if _, out := runCommandKeys(t, "ab\x18x", write, feedOpts{}); !slices.Equal(screenOf(out, 80), []string{"out", "$ ab"}) {
		t.Errorf("with no key after the command, the screen shows %q, want %q", screenOf(out, 80), []string{"out", "$ ab"})
	}
	failing := CommandFunc(func(l *Line) {
		if err := l.Release(func(io.ReadWriter) error { return io.ErrUnexpectedEOF }); !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Errorf("Release gave %v, want the error of the function", err)
		}
	})
	runCommandKeys(t, "\x18x"+kEnter, failing, feedOpts{})
}

// TestAQueuedCompletionSeesTheKeyBefore checks that a command run with
// Line.Complete sees the command that ran before the program's command, as
// bash's commands see rl_last_func: a second press lists, and menu-complete
// goes on to the next completion (D84).
func TestAQueuedCompletionSeesTheKeyBefore(t *testing.T) {
	t.Parallel()
	words := wordsCompleter([]string{"zebra", "zulu"})
	list := CommandFunc(func(l *Line) { l.Complete("complete", words) })
	_, out := runCommandKeys(t, "z\x18x\x18x"+kEnter, list, feedOpts{})
	if screen := strings.Join(screenOf(out, 80), "\n"); !strings.Contains(screen, "zebra") || !strings.Contains(screen, "zulu") {
		t.Errorf("the second press did not list the completions:\n%s", screen)
	}
	menu := CommandFunc(func(l *Line) { l.Complete("menu-complete", words) })
	// The completer adds a space after each completion.
	if got, _ := runCommandKeys(t, "z\x18x\x18x"+kEnter, menu, feedOpts{}); got != "zulu " {
		t.Errorf("two presses of menu-complete gave %q, want %q", got, "zulu ")
	}
}

// TestAListComesAfterTheTypedLine checks that the line is drawn before a
// list of completions, so that the line above the list is the one that was
// typed even when the keys came all at once (D84).
func TestAListComesAfterTheTypedLine(t *testing.T) {
	t.Parallel()
	_, _, _, out := feedSession(t, "s"+kTab+kTab+kEnter,
		feedOpts{Completer: wordsCompleter([]string{"select", "show"}), Typeahead: true})
	if screen := screenOf(out, 80); len(screen) < 2 || screen[0] != "> s" {
		t.Errorf("the screen shows %q, want the first row to be %q", screen, "> s")
	}
}

// TestACommandPrintsBelowTheLine checks Line.Print: the text goes below the
// line, which stays, and the prompt and the line are drawn again below the
// text, as bash's display-shell-version does (D85).
func TestACommandPrintsBelowTheLine(t *testing.T) {
	t.Parallel()
	cmd := CommandFunc(func(l *Line) { l.Print("version 1\n") })
	// With the keys all at once, the line is not drawn before the command,
	// and Print draws it first.
	for _, typeahead := range []bool{false, true} {
		_, out := runCommandKeys(t, "ab\x18x"+kEnter, cmd, feedOpts{Typeahead: typeahead})
		if screen := screenOf(out, 80); !slices.Equal(screen, []string{"$ ab", "version 1", "$ ab"}) {
			t.Errorf("typeahead %t: the screen shows %q, want %q", typeahead, screen, []string{"$ ab", "version 1", "$ ab"})
		}
	}
}

// TestACommandAcceptsAndReleases checks Line.AcceptAndRelease: the line stays
// as it stands, the command writes below it, ReadLine hands the line back
// with what the command made of it, and nothing more is drawn, as bash's
// edit-and-execute-command does (D85).
func TestACommandAcceptsAndReleases(t *testing.T) {
	t.Parallel()
	// The program's continue function says that no line is finished, and
	// the line is handed back all the same.
	ev, sink := feedEnv(t, "ab\x18x", feedOpts{Continue: func(string) bool { return true }})
	ev.promptMarker = "$ "
	s := &Session{env: ev}
	err := s.AddCommand("test-command", CommandFunc(func(l *Line) {
		l.Insert("!")
		if err := l.AcceptAndRelease(func(rw io.ReadWriter) error {
			if _, err := io.WriteString(rw, "editor\n"); err != nil {
				return fmt.Errorf("writing to the terminal: %w", err)
			}
			return nil
		}); err != nil {
			t.Error(err)
		}
	}))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Bind("emacs", `\C-xx`, "test-command"); err != nil {
		t.Fatal(err)
	}
	lines, out := readLines(t, ev, sink, 1)
	if !slices.Equal(lines, []string{"ab!"}) {
		t.Errorf("ReadLine gave %q, want %q", lines, []string{"ab!"})
	}
	screen, row, col := screenAt(out, 80)
	if !slices.Equal(screen, []string{"$ ab!", "editor"}) || row != 2 || col != 0 {
		t.Errorf("the screen shows %q with the cursor at row %d column %d, want %q at row 2 column 0",
			screen, row, col, []string{"$ ab!", "editor"})
	}
}

// TestTheWrapMarkCanBeLeftOut checks WithWrapMark(false): a row that fills
// the terminal ends with no mark (D86). With the mark, the mark is a left
// arrow on every system, macOS too (D114).
func TestTheWrapMarkCanBeLeftOut(t *testing.T) {
	t.Parallel()
	for _, mark := range []bool{true, false} {
		ev, _ := feedEnv(t, strings.Repeat("a", 30)+kEnter, feedOpts{})
		sink := &bytes.Buffer{}
		ev.term = newTerm(sink, termOptions{Sizer: fixedSize{cols: 20, rows: 24}})
		ev.bb = newBBCode(ev.term)
		ev.noWrapMark = !mark
		ev.editLine("")
		ev.term.flush()
		screen := strings.Join(screenOf(sink.String(), 20), "\n")
		if got := strings.Contains(screen, "←"); got != mark {
			t.Errorf("with the mark %t, the screen holds a mark %t:\n%s", mark, got, screen)
		}
	}
	p, err := New(WithWrapMark(false), WithStdin(strings.NewReader("")), WithStdout(io.Discard))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()
	if !p.env.noWrapMark {
		t.Error("WithWrapMark(false) did not reach the editor")
	}
}

// TestTheEndOfALineDrawsNothingMore checks that a finished line is not drawn
// again when the screen shows it as it stands: the cursor moves to its end,
// as readline moves it, and the newline follows (D89). It is drawn again
// when it is not drawn as it stands, or shows a highlighted brace.
func TestTheEndOfALineDrawsNothingMore(t *testing.T) {
	t.Parallel()
	draws := func(keys string, opt feedOpts, setup func(*env)) (string, []string, int, int) {
		ev, sink := feedEnv(t, keys, opt)
		ev.promptMarker, ev.cpromptMarker = "$ ", "> "
		if setup != nil {
			setup(ev)
		}
		readLines(t, ev, sink, 1)
		screen, row, col := screenAt(sink.String(), 80)
		return sink.String(), screen, row, col
	}
	// Each draw of the line writes its text and clears the rest of the row.
	out, screen, row, col := draws("ab"+kEnter, feedOpts{}, nil)
	if n := strings.Count(out, "ab\x1b[K"); n != 1 || !slices.Equal(screen, []string{"$ ab"}) || row != 1 || col != 0 {
		t.Errorf("a finished line was drawn %d times, with %q and the cursor at row %d column %d, want once, %q, row 1 column 0:\n%q",
			n, screen, row, col, []string{"$ ab"}, out)
	}
	// The cursor is on the first of two rows when Enter comes, and the
	// newline goes below the second.
	first := func(text string) bool { return !strings.Contains(text, "\n") }
	_, screen, row, col = draws("ab"+kEnter+"cd"+kLeft+kLeft+kLeft+kEnter, feedOpts{Continue: first}, nil)
	if !slices.Equal(screen, []string{"$ ab", "> cd"}) || row != 2 || col != 0 {
		t.Errorf("a line of two rows ended with %q and the cursor at row %d column %d, want %q at row 2 column 0",
			screen, row, col, []string{"$ ab", "> cd"})
	}
	// Keys that came all at once leave the line not drawn, so it is drawn.
	_, screen, _, _ = draws("ab"+kEnter, feedOpts{Typeahead: true}, nil)
	if !slices.Equal(screen, []string{"$ ab"}) {
		t.Errorf("a line typed ahead shows %q, want %q", screen, []string{"$ ab"})
	}
	// Ctrl-C leaves the line as the screen shows it, and ^C goes where the
	// cursor is, as bash writes it (D122).
	out, screen, _, _ = draws("ab\x03", feedOpts{}, nil)
	if n := strings.Count(out, "ab\x1b[K"); n != 1 || !slices.Equal(screen, []string{"$ ab^C"}) {
		t.Errorf("a line that Ctrl-C gave up was drawn %d times and shows %q, want once and %q:\n%q",
			n, screen, []string{"$ ab^C"}, out)
	}
	// Keys typed ahead of Ctrl-C are not drawn, as bash does not draw them,
	// because the terminal throws them away when it sends the signal.
	out, screen, _, _ = draws("ab\x03", feedOpts{Typeahead: true}, nil)
	if strings.Contains(out, "ab") || !slices.Equal(screen, []string{"$ ^C"}) {
		t.Errorf("a line typed ahead of Ctrl-C shows %q, want %q:\n%q", screen, []string{"$ ^C"}, out)
	}
	// A hint goes when Ctrl-C comes, so the line is drawn once more without
	// it.
	out, screen, _, _ = draws("ls f/b\x03", feedOpts{Hints: true, Completer: filesCompleter("alpha", "beta")}, nil)
	if !strings.Contains(out, "eta") || !slices.Equal(screen, []string{"$ ls f/b^C"}) {
		t.Errorf("a line with a hint that Ctrl-C gave up shows %q, want %q:\n%q", screen, []string{"$ ls f/b^C"}, out)
	}
	// A highlighted brace goes, so the line is drawn once more.
	// Brace insertion is off, so that ")" is typed and not stepped over, and
	// the styles are defined, as New defines them.
	out, _, _, _ = draws("(a)"+kEnter, feedOpts{}, func(ev *env) {
		ev.braceMatching, ev.opts.AutoPair = true, false
		for _, st := range defaultStyles {
			ev.bb.styleDef(st[0], st[1])
		}
	})
	if n := strings.Count(out, "(a)\x1b[K"); n != 2 {
		t.Errorf("a line with a highlighted brace was drawn %d times, want twice, the last without the highlight:\n%q", n, out)
	}
	// The same holds for a line that Ctrl-C gave up.
	out, screen, _, _ = draws("(a)\x03", feedOpts{}, func(ev *env) {
		ev.braceMatching, ev.opts.AutoPair = true, false
		for _, st := range defaultStyles {
			ev.bb.styleDef(st[0], st[1])
		}
	})
	if n := strings.Count(out, "(a)\x1b[K"); n != 2 || !slices.Equal(screen, []string{"$ (a)^C"}) {
		t.Errorf("a line with a highlighted brace that Ctrl-C gave up was drawn %d times and shows %q, want twice and %q:\n%q",
			n, screen, []string{"$ (a)^C"}, out)
	}
}

// TestThePromptIsWrittenOnce checks that the prompt is written once, and that
// each draw after that moves the cursor past it, as readline does, unless
// something took it off the screen or changed it (D90). hail's harness took
// a prompt written again for the next one.
func TestThePromptIsWrittenOnce(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, keys string
		opt        feedOpts
		writes     int
		last       string
	}{
		{"typing", "abc" + kEnter, feedOpts{}, 1, "$ abc"},
		{"moving", "abc" + kLeft + kLeft + "X" + kEnter, feedOpts{}, 1, "$ aXbc"},
		// A clear of the screen wipes it, so it is written again.
		{"after a clear", "ab\x0cc" + kEnter, feedOpts{}, 2, "$ abc"},
		// A list of completions goes below it, and it is written again below
		// the list.
		{"after a list", "s" + kTab + kTab + kEnter, feedOpts{Completer: wordsCompleter([]string{"select", "show"})}, 2, "$ s"},
		// A search writes its own prompt, and the program's is written
		// again when the search ends.
		{"after a search", "\x12x\x07" + kEnter, feedOpts{}, 2, "$"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ev, sink := feedEnv(t, tc.keys, tc.opt)
			ev.promptMarker = "$ "
			readLines(t, ev, sink, 1)
			out := sink.String()
			if n := strings.Count(out, "$ "); n != tc.writes {
				t.Errorf("the prompt was written %d times, want %d:\n%q", n, tc.writes, out)
			}
			if screen := screenOf(out, 80); len(screen) == 0 || screen[len(screen)-1] != tc.last {
				t.Errorf("the screen shows %q, want the last row to be %q", screen, tc.last)
			}
		})
	}
}

// TestAQueuedCompletionCountsOnlyItsOwnPresses checks that a completion that
// a program command queues counts as a second press only after the same
// program command, and that a Tab next to it does not, as bash's
// complete-filename and Tab do not list after each other (D92).
func TestAQueuedCompletionCountsOnlyItsOwnPresses(t *testing.T) {
	t.Parallel()
	words := wordsCompleter([]string{"zebra", "zulu"})
	cmd := CommandFunc(func(l *Line) { l.Complete("complete", words) })
	for _, tc := range []struct {
		name, keys string
		lists      bool
	}{
		{"the command twice", "z\x18x\x18x" + kEnter, true},
		{"Tab twice", "z" + kTab + kTab + kEnter, true},
		{"Tab and then the command", "z" + kTab + "\x18x" + kEnter, false},
		{"the command and then Tab", "z\x18x" + kTab + kEnter, false},
	} {
		_, out := runCommandKeys(t, tc.keys, cmd, feedOpts{Completer: words})
		screen := strings.Join(screenOf(out, 80), "\n")
		if lists := strings.Contains(screen, "zebra") && strings.Contains(screen, "zulu"); lists != tc.lists {
			t.Errorf("%s: the completions were listed %t, want %t:\n%s", tc.name, lists, tc.lists, screen)
		}
	}
}

// TestReadlineLayoutFillsTheRows checks the layout of WithWrapMark(false): a
// row fills the terminal to its edge, a row that only wraps starts at the
// left edge with no continuation prompt, a row after a newline starts after
// it, and a cursor at the edge goes to the next row, as readline and bash
// lay out a long line (D91).
func TestReadlineLayoutFillsTheRows(t *testing.T) {
	t.Parallel()
	draw := func(keys, cprompt string, opt feedOpts) ([]string, int, int) {
		ev, _ := feedEnv(t, keys, opt)
		sink := &bytes.Buffer{}
		ev.term = newTerm(sink, termOptions{Sizer: fixedSize{cols: 20, rows: 24}})
		ev.bb = newBBCode(ev.term)
		ev.promptMarker, ev.cpromptMarker = "$ ", cprompt
		ev.multilineIndent, ev.noWrapMark = false, true
		ev.editLine("")
		ev.term.flush()
		return screenAt(sink.String(), 20)
	}
	a := func(n int) string { return strings.Repeat("a", n) }
	// A full row is not cleared to its end: with the cursor waiting at the
	// last column, xterm clears that column, and the last character with it.
	// The screen here does not do that, so the bytes are checked.
	ev, _ := feedEnv(t, a(30)+kEnter, feedOpts{})
	sink := &bytes.Buffer{}
	ev.term = newTerm(sink, termOptions{Sizer: fixedSize{cols: 20, rows: 24}})
	ev.bb = newBBCode(ev.term)
	ev.promptMarker, ev.cpromptMarker = "$ ", ""
	ev.multilineIndent, ev.noWrapMark = false, true
	ev.editLine("")
	ev.term.flush()
	if strings.Contains(sink.String(), a(18)+"\x1b[K") {
		t.Errorf("a full row was cleared to its end:\n%q", sink.String())
	}
	for _, tc := range []struct {
		name, keys, cprompt string
		opt                 feedOpts
		want                []string
		row, col            int
	}{
		// Each line ends with Enter, which leaves the cursor at its end.
		{"a long line", a(30) + kEnter, "", feedOpts{}, []string{"$ " + a(18), a(12)}, 1, 12},
		{"a line that ends at the edge", a(18) + kEnter, "", feedOpts{}, []string{"$ " + a(18)}, 1, 0},
		{"an edit on the first row", a(30) + kCtrlA + kRight + "X" + kEnter, "", feedOpts{}, []string{"$ aX" + a(16), a(13)}, 1, 13},
		{
			"a newline and then a wrap", "ab" + kEnter + strings.Repeat("c", 25) + kEnter, "> ",
			feedOpts{Continue: func(s string) bool { return !strings.Contains(s, "\n") }},
			[]string{"$ ab", "> " + strings.Repeat("c", 18), strings.Repeat("c", 7)}, 2, 7,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			screen, row, col := draw(tc.keys, tc.cprompt, tc.opt)
			if !slices.Equal(screen, tc.want) || row != tc.row || col != tc.col {
				t.Errorf("the screen shows %q with the cursor at row %d column %d, want %q at row %d column %d",
					screen, row, col, tc.want, tc.row, tc.col)
			}
		})
	}
}

// psqlRowPrompt stands for usql's PROMPT2 of "%l%R> ": the number of the row,
// then "'" inside a string and "-" outside one.
func psqlRowPrompt(before string) string {
	state := "-"
	if strings.Count(before, "'")%2 == 1 {
		state = "'"
	}
	return strconv.Itoa(strings.Count(before, "\n")+1) + state + "> "
}

// TestRowPromptFollowsTheText checks that each row after a newline is drawn
// with the prompt that WithRowPrompt gives for the text before it, padded to
// the width of the rows after the first, and that an edit on an earlier row
// changes the prompts after it (D96). It is usql's case: psql shows "2'> "
// and "3'> " for "select 'a", "b" and "c".
func TestRowPromptFollowsTheText(t *testing.T) {
	t.Parallel()
	draw := func(keys string, indent bool, width int) ([]string, int, int, []string) {
		return drawRowPrompts(t, keys, indent, width, psqlRowPrompt)
	}

	screen, row, col, asked := draw("select 'a\rb\rc", true, 80)
	want := []string{"(nc)=> select 'a", "   2'> b", "   3'> c"}
	if !slices.Equal(screen, want) {
		t.Errorf("the rows are %q, want %q", screen, want)
	}
	if row != 2 || col != len(want[2]) {
		t.Errorf("the cursor is at row %d column %d, want row 2 column %d", row, col, len(want[2]))
	}
	if n := len(asked); n < 2 || asked[n-2] != "select 'a\n" || asked[n-1] != "select 'a\nb\n" {
		t.Errorf("the prompts were asked for %q, want the text before each row last", asked)
	}

	// A quote typed on the first row opens a string that the rows after it
	// are in.
	screen, _, _, _ = draw("select a\rb\rc"+kLeft+kLeft+kLeft+kLeft+"'", true, 80)
	if want := []string{"(nc)=> select a'", "   2'> b", "   3'> c"}; !slices.Equal(screen, want) {
		t.Errorf("after a quote on the first row the rows are %q, want %q", screen, want)
	}

	// Without the indent, every row after the first is as wide as the widest
	// prompt, so "2-> " is padded when "10-> " appears.
	screen, _, _, _ = draw(strings.Repeat("x\r", 9)+"x", false, 80)
	if len(screen) != 10 || screen[1] != " 2-> x" || screen[9] != "10-> x" {
		t.Errorf("ten rows are drawn as %q, want \" 2-> x\" second and \"10-> x\" last", screen)
	}

	// An earlier row with a wider prompt sets the width of the rows after it
	// too.
	wide := func(before string) string {
		if strings.Count(before, "\n") == 1 {
			return "wide> "
		}
		return "> "
	}
	screen, _, _, _ = drawRowPrompts(t, "x\ry\rz", false, 80, wide)
	if want := []string{"(nc)=> x", "wide> y", "    > z"}; !slices.Equal(screen, want) {
		t.Errorf("with a wider prompt first the rows are %q, want %q", screen, want)
	}

	// A row that only wraps keeps the continuation marker, padded the same
	// way, and the row after it gets the prompt of the third row.
	screen, _, _, _ = draw("a\r"+strings.Repeat("b", 20)+"\rc", true, 20)
	if len(screen) != 4 || !strings.HasPrefix(screen[1], "   2-> b") ||
		!strings.HasPrefix(screen[2], "    -> b") || screen[3] != "   3-> c" {
		t.Errorf("a wrapped row is drawn as %q, want \"   2-> b\", \"    -> b\" and \"   3-> c\"", screen)
	}
}

// drawRowPrompts runs the edit loop over keys with rowPrompt giving the
// prompt of each row, and returns the screen, where the cursor ends, and the
// texts that rowPrompt was given.
func drawRowPrompts(t *testing.T, keys string, indent bool, width int, rowPrompt func(string) string) ([]string, int, int, []string) {
	t.Helper()
	ev, sink := feedEnv(t, keys, feedOpts{Continue: func(string) bool { return true }})
	ev.term = newTerm(sink, termOptions{Sizer: fixedSize{cols: width, rows: 24}})
	ev.bb = newBBCode(ev.term)
	ev.promptMarker, ev.cpromptMarker = "(nc)=> ", "-> "
	ev.multilineIndent = indent
	var asked []string
	ev.rowPrompt = func(before string) string {
		asked = append(asked, before)
		return rowPrompt(before)
	}
	// The edit loop alone, so that the screen holds what it drew last rather
	// than the line that Ctrl-C at the end of the keys erased.
	ev.runEditLoop(&editor.Editor{Opts: ev.opts, TermW: width, CurRows: 1})
	ev.term.flush()
	screen, row, col := screenAt(sink.String(), width)
	return screen, row, col, asked
}

// pacedKey is keys that the user types after waiting for after.
type pacedKey struct {
	after time.Duration
	keys  string
}

// paced joins the keys, and returns where each wait falls, for feedOpts.Gaps.
func paced(ps ...pacedKey) (string, map[int]time.Duration) {
	var sb strings.Builder
	gaps := make(map[int]time.Duration)
	for _, p := range ps {
		if p.after > 0 {
			gaps[sb.Len()] = p.after
		}
		sb.WriteString(p.keys)
	}
	return sb.String(), gaps
}

// TestKeyseqTimeout checks that rline waits for the rest of a key sequence as
// readline waits (D98). Keys that are bound and could go on wait
// keyseq-timeout, and keys that only start a longer sequence wait for the
// next key. Each expected line is what bash 5.3 left with the same keys and
// the same waits, run under a pseudo-terminal on 2026-11-30.
func TestKeyseqTimeout(t *testing.T) {
	t.Parallel()
	const ms = time.Millisecond
	k := func(after time.Duration, keys string) pacedKey { return pacedKey{after, keys} }
	viEx := []string{`"\ex": "XX"`}
	ctrlT := []string{`"\C-t": "XX"`, `"\C-tq": "QQ"`}
	tests := []struct {
		name    string
		vi      bool
		rc      []string
		history []string
		keys    []pacedKey
		want    string
	}{
		// usql's case from backlog 81, which became "select abc DEf".
		{"Delete with its bytes 30 ms apart", false, nil, nil, []pacedKey{
			k(0, "select abc def"+kCtrlB+kCtrlB+kCtrlB+"\x1b"), k(30*ms, "["), k(30*ms, "3"), k(30*ms, "~"), k(0, kEnter),
		}, "select abc ef"},
		{"Delete waits longer than keyseq-timeout", false, nil, nil, []pacedKey{
			k(0, "select abc def"+kCtrlB+kCtrlB+kCtrlB+"\x1b["), k(700*ms, "3~"+kEnter),
		}, "select abc ef"},
		{"Delete with 700 ms after its escape", false, nil, nil, []pacedKey{
			k(0, "select abc def"+kCtrlB+kCtrlB+kCtrlB+"\x1b"), k(700*ms, "[3~"+kEnter),
		}, "select abc ef"},
		{"Esc in emacs waits for the next key", false, nil, nil, []pacedKey{
			k(0, "one two"+kCtrlA+kEsc), k(700*ms, "fX"+kEnter),
		}, "oneX two"},

		// Backlog 61: in a search, Esc and a key soon after are a sequence.
		{"M-f ends a search and moves a word", false, nil, []string{"echo one two"}, []pacedKey{
			k(0, "\x12on"+kEsc+"fX"+kEnter),
		}, "echo oneX two"},
		{"Esc and f later end a search and type f", false, nil, []string{"echo one two"}, []pacedKey{
			k(0, "\x12on"+kEsc), k(300*ms, "fX"+kEnter),
		}, "echo fXone two"},

		// Backlog 64: with \ex bound in vi insert mode, a lone Esc acts after
		// keyseq-timeout.
		{"vi Esc and x soon after run \\ex", true, viEx, nil, []pacedKey{
			k(0, "abc"+kEsc), k(300*ms, "x"+kEnter),
		}, "abcXX"},
		{"vi Esc acts after keyseq-timeout", true, append([]string{"set keyseq-timeout 100"}, viEx...), nil, []pacedKey{
			k(0, "abc"+kEsc), k(300*ms, "x"+kEnter),
		}, "ab"},
		// kPause is a wait for the rest of the sequence that ran out, after
		// which the Esc acts without a second wait.
		{"vi Esc that waited does not wait again", true, viEx, nil, []pacedKey{
			k(0, "abc"+kEsc+kPause+"x"+kEnter),
		}, "ab"},
		{"vi Esc acts at once at keyseq-timeout 0", true, append([]string{"set keyseq-timeout 0"}, viEx...), nil, []pacedKey{
			k(0, "abc"+kEsc), k(20*ms, "x"+kEnter),
		}, "ab"},

		// A sequence of the keymap that is bound and starts a longer one.
		{"C-t and q soon after run C-t q", false, ctrlT, nil, []pacedKey{
			k(0, "a\x14"), k(300*ms, "q"+kEnter),
		}, "aQQ"},
		{"C-t runs after keyseq-timeout", false, append([]string{"set keyseq-timeout 100"}, ctrlT...), nil, []pacedKey{
			k(0, "a\x14"), k(300*ms, "q"+kEnter),
		}, "aXXq"},
		{"C-t waits for a key at keyseq-timeout 0", false, append([]string{"set keyseq-timeout 0"}, ctrlT...), nil, []pacedKey{
			k(0, "a\x14"), k(300*ms, "b"+kEnter),
		}, "aXXb"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			keys, gaps := paced(test.keys...)
			ev, _ := feedEnv(t, keys, feedOpts{Gaps: gaps})
			ev.viMode = test.vi
			for _, line := range test.rc {
				if err := ev.parseAndBind(line); err != nil {
					t.Fatalf("%s: %v", line, err)
				}
			}
			for _, h := range test.history {
				ev.history.push(h)
			}
			e := &editor.Editor{Opts: ev.opts, TermW: 80, CurRows: 1}
			if c := ev.runEditLoop(e); c != key.Enter {
				t.Fatalf("the line ended with %v, want Enter, and holds %q", c, e.Input.String())
			}
			if got := e.Input.String(); got != test.want {
				t.Errorf("the line is %q, want %q, as bash 5.3 left it", got, test.want)
			}
		})
	}
}

// waitsCorpusPath holds what readline 8.3 did with the keys of waitCases,
// typed with their waits under a pseudo-terminal (backlog item 94).
const waitsCorpusPath = "testdata/readline-waits.txt"

// recordWaits types the keys of waitCases into the probe under a
// pseudo-terminal, and returns a line of the corpus for each case. It is
// nil on a system that cannot record.
var recordWaits func(t *testing.T) []string

// waitCase is keys typed with waits between them, in emacs mode or in vi
// insert mode, with lines of an inputrc file and a history.
type waitCase struct {
	name    string
	vi      bool
	rc      []string
	history []string
	keys    []pacedKey
}

// waitCases are the cases of the corpus of waits (D98). A wait in a case is
// well below the wait of readline that it is about, or well above it, so that
// the time that it takes the keys to get to the program does not change the
// result.
func waitCases() []waitCase {
	const ms = time.Millisecond
	k := func(after time.Duration, keys string) pacedKey { return pacedKey{after, keys} }
	ex := []string{`"\ex": "XX"`}
	ctrlT := []string{`"\C-t": "XX"`, `"\C-tq": "QQ"`}
	with := func(n string, rc []string) []string { return append([]string{"set keyseq-timeout " + n}, rc...) }
	text := "select abc def" + kCtrlB + kCtrlB + kCtrlB
	hist := []string{"echo one two"}
	return []waitCase{
		// The bytes of a key that only start a longer sequence wait for the
		// next byte, however long it takes.
		{"delete-30", false, nil, nil, []pacedKey{k(0, text+"\x1b"), k(30*ms, "["), k(30*ms, "3"), k(30*ms, "~"), k(0, kEnter)}},
		{"delete-1000-after-esc", false, nil, nil, []pacedKey{k(0, text+"\x1b"), k(1000*ms, "[3~"+kEnter)}},
		{"delete-1000-after-bracket", false, nil, nil, []pacedKey{k(0, text+"\x1b["), k(1000*ms, "3~"+kEnter)}},
		{"emacs-esc-1000", false, nil, nil, []pacedKey{k(0, "one two"+kCtrlA+kEsc), k(1000*ms, "fX"+kEnter)}},
		{"emacs-esc-1000-at-0", false, with("0", nil), nil, []pacedKey{k(0, "one two"+kCtrlA+kEsc), k(1000*ms, "fX"+kEnter)}},

		// In a search, Esc waits 100 ms for the next key, whatever
		// keyseq-timeout says.
		{"isearch-esc-0", false, nil, hist, []pacedKey{k(0, "\x12on"+kEsc+"fX"+kEnter)}},
		{"isearch-esc-30", false, nil, hist, []pacedKey{k(0, "\x12on"+kEsc), k(30*ms, "fX"+kEnter)}},
		{"isearch-esc-300", false, nil, hist, []pacedKey{k(0, "\x12on"+kEsc), k(300*ms, "fX"+kEnter)}},
		{"isearch-esc-30-at-2000", false, with("2000", nil), hist, []pacedKey{k(0, "\x12on"+kEsc), k(30*ms, "fX"+kEnter)}},
		{"isearch-esc-300-at-2000", false, with("2000", nil), hist, []pacedKey{k(0, "\x12on"+kEsc), k(300*ms, "fX"+kEnter)}},
		{"isearch-esc-300-at-0", false, with("0", nil), hist, []pacedKey{k(0, "\x12on"+kEsc), k(300*ms, "fX"+kEnter)}},

		// In vi insert mode Esc is bound, and with \ex bound too it waits
		// keyseq-timeout, 500 ms unless it is set.
		{"vi-esc-x-200", true, ex, nil, []pacedKey{k(0, "abc"+kEsc), k(200*ms, "x"+kEnter)}},
		{"vi-esc-x-900", true, ex, nil, []pacedKey{k(0, "abc"+kEsc), k(900*ms, "x"+kEnter)}},
		{"vi-esc-x-600-at-1000", true, with("1000", ex), nil, []pacedKey{k(0, "abc"+kEsc), k(600*ms, "x"+kEnter)}},
		{"vi-esc-x-1500-at-1000", true, with("1000", ex), nil, []pacedKey{k(0, "abc"+kEsc), k(1500*ms, "x"+kEnter)}},
		{"vi-esc-x-0-at-200", true, with("200", ex), nil, []pacedKey{k(0, "abc"+kEsc+"x"+kEnter)}},
		{"vi-esc-x-600-at-200", true, with("200", ex), nil, []pacedKey{k(0, "abc"+kEsc), k(600*ms, "x"+kEnter)}},
		{"vi-esc-x-300-at-0", true, with("0", ex), nil, []pacedKey{k(0, "abc"+kEsc), k(300*ms, "x"+kEnter)}},
		{"vi-esc-x-300-at-minus-1", true, with("-1", ex), nil, []pacedKey{k(0, "abc"+kEsc), k(300*ms, "x"+kEnter)}},
		{"vi-esc-x-300-at-abc", true, with("abc", ex), nil, []pacedKey{k(0, "abc"+kEsc), k(300*ms, "x"+kEnter)}},

		// A key sequence of the keymap that is bound and starts a longer one
		// waits keyseq-timeout, and at zero or less waits for the next key.
		{"ctrl-t-q-200", false, ctrlT, nil, []pacedKey{k(0, "a\x14"), k(200*ms, "q"+kEnter)}},
		{"ctrl-t-q-900", false, ctrlT, nil, []pacedKey{k(0, "a\x14"), k(900*ms, "q"+kEnter)}},
		{"ctrl-t-q-0-at-200", false, with("200", ctrlT), nil, []pacedKey{k(0, "a\x14q"+kEnter)}},
		{"ctrl-t-q-600-at-200", false, with("200", ctrlT), nil, []pacedKey{k(0, "a\x14"), k(600*ms, "q"+kEnter)}},
		{"ctrl-t-q-1000-at-0", false, with("0", ctrlT), nil, []pacedKey{k(0, "a\x14"), k(1000*ms, "q"+kEnter)}},
		{"ctrl-t-b-1000-at-0", false, with("0", ctrlT), nil, []pacedKey{k(0, "a\x14"), k(1000*ms, "b"+kEnter)}},
		{"ctrl-t-q-1000-at-minus-1", false, with("-1", ctrlT), nil, []pacedKey{k(0, "a\x14"), k(1000*ms, "q"+kEnter)}},
	}
}

// TestWaitsMatchReadline checks that rline waits for the rest of a key
// sequence as long as readline 8.3 waits (D98). It types the keys of each
// case with their waits, in real time, and compares the line with what
// readline gave back for the same keys and waits under a pseudo-terminal,
// which testdata/readline-waits.txt holds. Record it on Linux with
// tools/build-probe-waits.sh and go test . -run TestWaitsMatchReadline
// -update.
func TestWaitsMatchReadline(t *testing.T) {
	t.Parallel()
	if *update {
		if recordWaits == nil {
			t.Fatal("the waits are recorded under a pseudo-terminal, on Linux or macOS")
		}
		lines := recordWaits(t)
		if err := os.WriteFile(waitsCorpusPath, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	b, err := os.ReadFile(waitsCorpusPath)
	if err != nil {
		t.Fatalf("reading the corpus: %v (run tools/build-probe-waits.sh, then go test . -run TestWaitsMatchReadline -update)", err)
	}
	want := make(map[string]string)
	for _, line := range strings.Split(strings.TrimRight(string(b), "\n"), "\n") {
		f := strings.Fields(line)
		if len(f) != 2 {
			t.Fatalf("%s: a line has %d fields, want 2: %q", waitsCorpusPath, len(f), line)
		}
		want[f[0]] = string(mustHex(t, f[1]))
	}
	cases := waitCases()
	if len(want) != len(cases) {
		t.Errorf("the corpus holds %d cases and waitCases %d", len(want), len(cases))
	}
	for _, wc := range cases {
		t.Run(wc.name, func(t *testing.T) {
			t.Parallel()
			w, ok := want[wc.name]
			if !ok {
				t.Fatalf("%s holds no line for the case", waitsCorpusPath)
			}
			keys, gaps := paced(wc.keys...)
			ev, _ := feedEnv(t, keys, feedOpts{Gaps: gaps})
			ev.viMode = wc.vi
			for _, line := range wc.rc {
				if err := ev.parseAndBind(line); err != nil {
					t.Fatalf("%s: %v", line, err)
				}
			}
			for _, h := range wc.history {
				ev.history.push(h)
			}
			e := &editor.Editor{Opts: ev.opts, TermW: 80, CurRows: 1}
			if c := ev.runEditLoop(e); c != key.Enter {
				t.Fatalf("the line ended with %v, want Enter, and holds %q", c, e.Input.String())
			}
			if got := e.Input.String(); got != w {
				t.Errorf("the line is %q, want %q, as readline 8.3 gave it back", got, w)
			}
		})
	}
}

// stampWriter keeps the time at which each write came, after start.
type stampWriter struct {
	start time.Time
	mu    sync.Mutex
	text  strings.Builder
	at    []int // where each write starts in text
	when  []time.Duration
}

func (w *stampWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.at = append(w.at, w.text.Len())
	w.when = append(w.when, time.Since(w.start))
	w.text.Write(p)
	return len(p), nil
}

// first returns when s was first written whole, and false when it was not.
func (w *stampWriter) first(s string) (time.Duration, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	i := strings.Index(w.text.String(), s)
	if i < 0 {
		return 0, false
	}
	end := i + len(s)
	for j := len(w.at) - 1; j >= 0; j-- {
		if w.at[j] < end {
			return w.when[j], true
		}
	}
	return 0, false
}

// TestViEscActsAfterKeyseqTimeout checks that a lone Esc in vi insert mode, with
// readline's bindings, acts after keyseq-timeout and does not wait for the
// next key, and that it acts at once when keyseq-timeout is 0 (D98). bash 5.3
// under a pseudo-terminal drew its command mode string 500 ms after the Esc
// with the default, 50 ms after it at 50, and at once at 0.
func TestViEscActsAfterKeyseqTimeout(t *testing.T) {
	t.Parallel()
	const ms = time.Millisecond
	for _, test := range []struct {
		name     string
		rc       string
		earliest time.Duration
		latest   time.Duration
	}{
		{"the default of 500", "", 500 * ms, 800 * ms},
		{"set to 150", "set keyseq-timeout 150", 150 * ms, 450 * ms},
		{"set to 0", "set keyseq-timeout 0", 0, 300 * ms},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			// The next key comes long after the latest the Esc may act, so
			// a wait for it would show.
			keys, gaps := paced(pacedKey{0, "a" + kEsc}, pacedKey{1500 * ms, kEnter})
			w := &stampWriter{}
			ev, _ := feedEnv(t, keys, feedOpts{Gaps: gaps, Out: w})
			ev.viMode = true
			if err := ev.parseAndBind("set show-mode-in-prompt on"); err != nil {
				t.Fatal(err)
			}
			if err := ev.parseAndBind("set vi-cmd-mode-string CMD"); err != nil {
				t.Fatal(err)
			}
			if test.rc != "" {
				if err := ev.parseAndBind(test.rc); err != nil {
					t.Fatal(err)
				}
			}
			e := &editor.Editor{Opts: ev.opts, TermW: 80, CurRows: 1}
			w.start = time.Now()
			ev.runEditLoop(e)
			ev.term.flush()
			at, ok := w.first("CMD")
			switch {
			case !ok:
				t.Fatalf("command mode was never drawn: %q", w.text.String())
			case at < test.earliest || at > test.latest:
				t.Errorf("command mode was drawn %v after the Esc, want between %v and %v", at, test.earliest, test.latest)
			}
		})
	}
}

// regionScreen is screenOf, with each letter that was written between the
// two colors of the active region in upper case, so that a row shows which
// of its characters the screen draws as the region. A letter written again
// outside the colors is in lower case again, as a terminal draws it.
func regionScreen(out string, width int, startColor, endColor string) []string {
	var sb strings.Builder
	for {
		i := strings.Index(out, startColor)
		if i < 0 {
			break
		}
		sb.WriteString(out[:i])
		out = out[i+len(startColor):]
		j := strings.Index(out, endColor)
		if j < 0 {
			j = len(out)
		}
		sb.WriteString(strings.ToUpper(out[:j]))
		out = out[min(j+len(endColor), len(out)):]
	}
	sb.WriteString(out)
	return screenOf(sb.String(), width)
}

// TestTheActiveRegionIsDrawnAsReadline checks how the active region is
// drawn (D107). Each want is the screen after the keys, with the letters
// that bash 5.3 drew in standout in upper case, run as bash --norc -i under
// a pseudo-terminal with TERM=xterm on 2026-11-30. bash wrote ESC [7m before
// the region and ESC [27m after it, the standout sequences of xterm. The
// keys end with no key that ends the line, so the screen is the one after
// the last of them.
func TestTheActiveRegionIsDrawnAsReadline(t *testing.T) {
	t.Parallel()
	const (
		paste = "\x1b[200~"
		end   = "\x1b[201~"
		so    = "\x1b[7m"
		se    = "\x1b[27m"
	)
	red := HighlighterFunc(func(l *LineStyle) { l.Style(0, len(l.Text()), "ansi-red") })
	for _, tc := range []struct {
		name    string
		keys    string
		vars    map[string]any
		history []string
		hl      Highlighter
		want    []string
	}{
		{"a paste", paste + "abc" + end, nil, nil, nil, []string{"> ABC"}},
		{"a paste and a character", paste + "abc" + end + "x", nil, nil, nil, []string{"> abcx"}},
		{"a paste and abort", paste + "abc" + end + "\x07", nil, nil, nil, []string{"> abc"}},
		{"a paste inside the line", "12" + kLeft + paste + "ab" + end, nil, nil, nil, []string{"> 1AB2"}},
		{"a second paste", paste + "ab" + end + paste + "cd" + end, nil, nil, nil, []string{"> abCD"}},
		{"a paste of two rows", paste + "a\rb" + end, nil, nil, nil, []string{"> A", "> B"}},
		{"a paste of two rows and a character", paste + "a\rb" + end + "x", nil, nil, nil, []string{"> a", "> bx"}},
		// The region is the text between the mark and the cursor, so it can
		// start and end inside a row.
		{"a second paste on the second row", paste + "a\r" + end + paste + "bc" + end, nil, nil, nil, []string{"> a", "> BC"}},
		{"a region that ends inside the second row", paste + "a\rbcd" + end + "\x02\x02\x18\x18", nil, nil, nil, []string{"> A", "> Bcd"}},
		{"a paste and a numeric argument", paste + "abc" + end + "\x1b1", nil, nil, nil, []string{"(arg: 1) ABC"}},
		{"a paste with enable-active-region off", paste + "abc" + end, map[string]any{"enable-active-region": false}, nil, nil, []string{"> abc"}},
		{"exchange-point-and-mark", "abcd" + kCtrlA + "\x06\x00\x05\x18\x18", nil, nil, nil, []string{"> aBCD"}},
		{"an incremental search", "\x12l", nil, []string{"echo hello", "true"}, nil, []string{"(reverse-i-search)`l': echo helLo"}},
		{"an incremental search that ends", "\x12l\n", nil, []string{"echo hello", "true"}, nil, []string{"> echo hello"}},
		{"a non-incremental search", "\x1bpll\r", nil, []string{"echo hello", "true"}, nil, []string{"> echo heLLo"}},
		{"a paste with a highlighter", "x" + paste + "ab" + end, nil, nil, red, []string{"> xAB"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ev, sink := feedEnv(t, tc.keys, feedOpts{ZeroIsKey: true, Highlighter: tc.hl})
			// The highlighter needs color on, and the region is drawn with
			// color off as well.
			ev.term.color = tc.hl != nil
			ev.termVars = map[string]any{"active-region-start-color": so, "active-region-end-color": se}
			ev.vars = tc.vars
			for _, h := range tc.history {
				ev.history.add(h)
			}
			e := &editor.Editor{Opts: ev.opts, TermW: 80, CurRows: 1}
			ev.runEditLoop(e)
			ev.term.flush()
			out := sink.String()
			if got := regionScreen(out, 80, so, se); !slices.Equal(got, tc.want) {
				t.Errorf("the screen is %q, want %q\nout: %q", got, tc.want, out)
			}
			// The region is drawn without the colors of the highlighter,
			// which color the rest of the line.
			if tc.hl != nil && (!strings.Contains(out, so+"ab"+se) || !regexp.MustCompile(`\x1b\[[0-9;]+mx`).MatchString(out)) {
				t.Errorf("the region was not drawn plain between its colors, after a red x\nout: %q", out)
			}
		})
	}
}

// TestTheActiveRegionColors checks that the colors of an inputrc file draw
// the region, with their escapes read, as bash 5.3 drew a paste with
// active-region-start-color "\e[01;33m" and active-region-end-color "\e[0m"
// on 2026-11-30, and that a terminal with no colors, as a Windows console
// is, draws the line as it draws it with the region off (D107).
func TestTheActiveRegionColors(t *testing.T) {
	t.Parallel()
	// Abort ends the region and changes nothing else, so only the end of
	// the region draws the line again.
	keys := "\x1b[200~abc\x1b[201~\x07"
	ev, sink := feedEnv(t, keys, feedOpts{})
	ev.readInputrc(&config{inputrcLines: []string{
		`set active-region-start-color "\e[01;33m"`,
		`set active-region-end-color "\e[0m"`,
	}})
	if len(ev.notices) != 0 {
		t.Errorf("the colors gave the notices %q", ev.notices)
	}
	ev.runEditLoop(&editor.Editor{Opts: ev.opts, TermW: 80, CurRows: 1})
	ev.term.flush()
	if out := sink.String(); !strings.Contains(out, "\x1b[01;33mabc\x1b[0m") {
		t.Errorf("the paste was not drawn in the colors of the file\nout: %q", out)
	}

	draw := func(vars map[string]any) string {
		ev, sink := feedEnv(t, keys, feedOpts{})
		ev.vars = vars
		ev.runEditLoop(&editor.Editor{Opts: ev.opts, TermW: 80, CurRows: 1})
		ev.term.flush()
		return sink.String()
	}
	if got, want := draw(nil), draw(map[string]any{"enable-active-region": false}); got != want {
		t.Errorf("with no colors the line is drawn as %q, want %q, as with the region off", got, want)
	}

	// A line given up with Ctrl-C keeps its region on the screen, as bash
	// 5.3 left it, and the next line starts with none.
	ev, sink = feedEnv(t, "\x1b[200~abc\x1b[201~", feedOpts{})
	ev.termVars = map[string]any{"active-region-start-color": "<", "active-region-end-color": ">"}
	ev.runEditLoop(&editor.Editor{Opts: ev.opts, TermW: 80, CurRows: 1})
	ev.initial, ev.hasInitial = "xyz", true
	ev.keys = newDecoder(&feedKeys{})
	ev.runEditLoop(&editor.Editor{Opts: ev.opts, TermW: 80, CurRows: 1})
	ev.term.flush()
	if out := sink.String(); !strings.Contains(out, "<abc>") || strings.Contains(out, "<xyz>") {
		t.Errorf("the paste is not drawn as the region, or the next line starts with one\nout: %q", out)
	}
}
