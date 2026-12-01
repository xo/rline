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
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/xo/inputrc"
	"github.com/xo/terminfo"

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
		delete(f.pauses, f.pos)
		return 0, false
	}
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
	tm := newTerm(sink, termOptions{Sizer: fixedSize{cols: 80, rows: 24}})
	h := &history{}
	_ = h.loadFrom("", DefaultHistoryEntries)
	ev := &env{
		term:          tm,
		keys:          newDecoder(&feedKeys{keys: keys, zeroIsKey: opt.ZeroIsKey, pauses: opt.Pauses, typeahead: opt.Typeahead}),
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
	if opt.NotUTF8 {
		ev.keys.isUTF8 = false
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

		// Ctrl-C throws the line away and stops, whatever is in it.
		{"ctrl-c abandons an empty line", "\x03", "", key.CtrlC},
		{"ctrl-c abandons a line with text", "abc\x03", "", key.CtrlC},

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

// TestBytesThatLookLikeUTF8AreMergedIntoOne records a limitation of the
// format rather than a rule to keep.
//
// The line holds raw bytes as themselves, so two bytes from a terminal that
// was not sending UTF-8 which happen to form a valid UTF-8 sequence become
// one character. Nothing afterwards can tell them apart from a character that
// was typed, and handing the line back to that terminal drops it. The C code
// has the same hole, and the port keeps it.
func TestBytesThatLookLikeUTF8AreMergedIntoOne(t *testing.T) {
	t.Parallel()
	// The bytes are Latin-1 "Ã©", and they are also UTF-8 for "é".
	got, cursor, _ := feedWith(t, "\xc3\xa9"+kEnter, feedOpts{NotUTF8: true})
	if got != "\xc3\xa9" {
		t.Fatalf("the line holds %q, want %q", got, "\xc3\xa9")
	}
	// Two bytes went in and the cursor is past one character, not two.
	if cursor != 2 {
		t.Errorf("the cursor is at %d, want 2", cursor)
	}
	var b text.Buffer
	b.Replace(got)
	if decoded := string(b.DecodeFromLocale()); decoded != "" {
		t.Errorf("the line came back as %q; the merge is supposed to lose it, "+
			"so if this now round trips the format has been fixed and this test "+
			"should say so", decoded)
	}
	// One backspace takes off both bytes, because they are one character now.
	got, _, _ = feedWith(t, "\xc3\xa9"+kBackspace+kEnter, feedOpts{NotUTF8: true})
	if got != "" {
		t.Errorf("after backspace the line holds %q, want it empty", got)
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
		{"a combining mark stays with its letter", "é" + kBackspace + kEnter, "e", 1},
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
		// The two keys the C treats alike, which both mean the line was
		// given up rather than finished.
		{"ctrl-c with something typed", "abc\x03", "", ErrInterrupted},
		{"ctrl-c on an empty line", "\x03", "", ErrInterrupted},
		{"ctrl-g", "abc\x07", "", ErrInterrupted},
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

// TestKeepInterrupted checks WithKeepInterrupted (D52): Ctrl-C leaves the
// line on the screen with ^C after it, as GNU readline does under psql, and
// the next prompt starts below it. echo-control-characters off leaves out
// the ^C. Without the option the line is erased, as isocline erases it.
// Either way ReadLine returns ErrInterrupted and the history keeps nothing.
func TestKeepInterrupted(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name string
		keep bool
		vars map[string]any
		want string
	}{
		{"kept with ^C", true, nil, "> abc^C"},
		{"kept without ^C", true, map[string]any{"echo-control-characters": false}, "> abc"},
		{"erased", false, nil, "> "},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			ev, sink := feedEnv(t, "abc\x03", feedOpts{})
			ev.keepInterrupted, ev.vars = test.keep, test.vars
			r := &Session{env: ev, canEdit: true}
			if _, err := r.ReadLine(""); !errors.Is(err, ErrInterrupted) {
				t.Fatalf("ReadLine gave %v, want ErrInterrupted", err)
			}
			ev.term.flush()
			// The last row is what the screen keeps, and the cursor moved
			// below it.
			out := sink.String()
			if !strings.HasSuffix(out, "\n") {
				t.Errorf("the cursor did not move below the line: %q", out)
			}
			if last := lastRow(out); last != test.want {
				t.Errorf("the last row on the screen is %q, want %q\ndrawn: %q", last, test.want, out)
			}
			if slices.Contains(ev.history.all(), "abc") {
				t.Errorf("the history keeps the line that Ctrl-C gave up: %q", ev.history.all())
			}
		})
	}
}

// TestKeepInterruptedKeepsEveryRow checks that a statement over two rows
// stays whole on the screen when Ctrl-C gives it up with
// WithKeepInterrupted: the cursor goes to its end, and ^C follows the last
// row.
func TestKeepInterruptedKeepsEveryRow(t *testing.T) {
	t.Parallel()
	ev, sink := feedEnv(t, "select"+kEnter+"from t"+kCtrlA+"\x03", feedOpts{Continue: func(string) bool { return true }})
	ev.keepInterrupted = true
	r := &Session{env: ev, canEdit: true}
	if _, err := r.ReadLine(""); !errors.Is(err, ErrInterrupted) {
		t.Fatalf("ReadLine gave %v, want ErrInterrupted", err)
	}
	ev.term.flush()
	out := sink.String()
	if last := lastRow(out); last != "> from t^C" {
		t.Errorf("the last row on the screen is %q, want %q\ndrawn: %q", last, "> from t^C", out)
	}
	if i := strings.LastIndex(out, "select"); i < 0 || i > strings.LastIndex(out, "from t") {
		t.Errorf("the first row was not drawn above the last one\ndrawn: %q", out)
	}
}

// lastRow returns what the screen shows on the row before the last line
// break of out. It follows a carriage return, a move to the right, an erase
// to the end of the row and the characters written, which is all that
// drawing one row uses, and skips any other escape sequence.
func lastRow(out string) string {
	out = strings.TrimSuffix(out, "\n")
	if i := strings.LastIndex(out, "\n"); i >= 0 {
		out = out[i+1:]
	}
	var row []rune
	col := 0
	rs := []rune(out)
	for i := 0; i < len(rs); i++ {
		switch r := rs[i]; {
		case r == '\r':
			col = 0
		case r == 0x1b && i+1 < len(rs) && rs[i+1] == '[':
			j := i + 2
			for j < len(rs) && (rs[j] < 0x40 || rs[j] > 0x7e) {
				j++
			}
			if j >= len(rs) {
				return string(row)
			}
			arg := string(rs[i+2 : j])
			switch rs[j] {
			case 'C':
				n, err := strconv.Atoi(arg)
				if err != nil {
					n = 1
				}
				col += n
			case 'K':
				row = row[:min(col, len(row))]
			}
			i = j
		default:
			for len(row) <= col {
				row = append(row, ' ')
			}
			row[col] = r
			col++
		}
	}
	return string(row)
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
// support is listed (D41, D43).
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

	want := []string{
		"the command no-such-command is not supported",
		"the variable no-such-variable is not supported",
	}
	if !slices.Equal(ev.notices, want) {
		t.Errorf("the notices are %q, want %q", ev.notices, want)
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
// bell-style and prefer-visible-bell, and with both in either order.
func TestBellStyleFollowsReadline(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		file string
		want bellStyle
	}{
		{"nothing set is audible", "", bellAudible},
		{"visible", "set bell-style visible\n", bellVisible},
		{"the case does not matter", "set bell-style VISIBLE\n", bellVisible},
		{"None is none", "set bell-style None\n", bellNone},
		{"audible", "set prefer-visible-bell on\nset bell-style audible\n", bellAudible},
		{"on is audible", "set prefer-visible-bell on\nset bell-style on\n", bellAudible},
		{"off is none", "set bell-style off\n", bellNone},
		{"an unknown value changes nothing", "set bell-style visible\nset bell-style foo\n", bellVisible},
		{"prefer-visible-bell on is visible", "set prefer-visible-bell on\n", bellVisible},
		{"prefer-visible-bell off is audible", "set bell-style visible\nset prefer-visible-bell off\n", bellAudible},
		{"the preference after bell-style wins", "set bell-style none\nset prefer-visible-bell on\n", bellVisible},
		{"bell-style after the preference wins", "set prefer-visible-bell on\nset bell-style none\n", bellNone},
	}
	for _, test := range tests {
		cfg := inputrc.NewConfig()
		if err := inputrc.ParseBytes([]byte(test.file), cfg); err != nil {
			t.Fatalf("%s: %v", test.name, err)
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
	for _, tc := range []struct {
		name      string
		typeahead bool
		most      int
		least     int
	}{
		{"typed one key at a time", false, len(paste) * 2, len(paste)},
		{"pasted", true, 3, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			calls := 0
			h := HighlighterFunc(func(*LineStyle) { calls++ })
			// editLine draws the line once more when it is finished, which
			// is the draw that shows a paste.
			ev, sink := feedEnv(t, paste+kEnter, feedOpts{
				Highlighter: h,
				Typeahead:   tc.typeahead,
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
// cursor and clear a row, and leaves out every other sequence, OSC included. A row wraps the way xterm wraps
// one: the character after the last column goes to the next row.
func screenOf(out string, width int) []string {
	rows, _, _ := screenAt(out, width)
	return rows
}

// screenAt is screenOf with the row and the column the cursor ends in.
func screenAt(out string, width int) ([]string, int, int) {
	var rows [][]rune
	row, col := 0, 0
	put := func(r rune) {
		if col >= width {
			row, col = row+1, 0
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
			row, col = row+1, 0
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
			case 'C':
				col = min(col+n, width-1)
			case 'D':
				col = max(col-n, 0)
			case 'K':
				if row < len(rows) && col < len(rows[row]) {
					rows[row] = rows[row][:min(col, width)]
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

// TestAFocusNotificationRingsTheBell checks that the notifications a terminal
// sends when its window gets or loses the focus change nothing and ring the
// bell once each, as readline 8.3 does in bash 5.3, which binds neither
// sequence. The C read them as PageUp and F3 (D68), which usql issues 93, 122,
// 483 and 490 may be.
func TestAFocusNotificationRingsTheBell(t *testing.T) {
	t.Parallel()
	// A notification comes when the window changes, long before the next
	// key, so a pause follows each. Without one, a byte straight after
	// ESC [ O is read as part of a sequence.
	ev, sink := feedEnv(t, "ab\x1b[I"+kPause+"cd\x1b[O"+kPause+"ef"+kEnter, feedOpts{})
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
	if want := []string{"$ ab", "$", "$"}; !slices.Equal(screen, want) || row != 2 || col != 2 {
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
	if err := s.ReadInputrc(bad); err == nil {
		t.Error("a line that cannot be parsed gave no error")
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
	for _, line := range []string{"set keymap emacs-fancy", `"\C-a"end-of-line`, "set editing-mode ed"} {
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
	ev.keepInterrupted = true
	ev.promptMarker = "$ "
	_, out := readLines(t, ev, sink, 1)
	if i, j := strings.LastIndex(out, "^C"), strings.LastIndex(out, "\x1b[?2004l\r"); i < 0 || j < i {
		t.Errorf("the output holds ^C at %d and the end of paste mode at %d, want ^C first:\n%q", i, j, out)
	}
	if screen := screenOf(out, 80); len(screen) == 0 || screen[0] != "$ ab^C" {
		t.Errorf("the screen shows %q, want the first row to be %q", screen, "$ ab^C")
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
// the terminal ends with no mark (D86).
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
		if got := strings.ContainsAny(screen, "←↵"); got != mark {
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
	// Ctrl-C empties the line, and the empty line is drawn.
	_, screen, _, _ = draws("ab\x03", feedOpts{}, nil)
	if !slices.Equal(screen, []string{"$"}) {
		t.Errorf("a line that Ctrl-C gave up shows %q, want %q", screen, []string{"$"})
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
