package test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"

	"github.com/xo/rline"
)

// TestTypingALineAndEnterGivesTheLine checks that the keys that ghostty-web
// sends for letters, a space and Enter reach rline. The line shows after the
// prompt with the cursor after it, ReadLine gives it at Enter, and the
// cursor goes to the start of the next row, as in bash.
func TestTypingALineAndEnterGivesTheLine(t *testing.T) {
	t.Parallel()
	p := newPage(t, 40, 10)
	r := newReader(t, p)
	r.start()
	p.press(t, "select 1")
	p.waitScreen(t, "after select 1", screen{Rows: []string{"$ select 1"}, X: 10, Y: 0})
	p.press(t, "\r")
	if got, want := r.next(t), "select 1"; got != want {
		t.Errorf("ReadLine gave %q, want %q", got, want)
	}
	p.waitScreen(t, "after Enter", screen{Rows: []string{"$ select 1"}, X: 0, Y: 1})
}

// TestALineWrapsAtTheWidth checks a line that is wider than the terminal. A
// row that the prompt and the text fill to the edge leaves the cursor at the
// start of the next row, as bash leaves it, and the text goes on there. Enter
// gives the whole line, with no break where the row wrapped.
func TestALineWrapsAtTheWidth(t *testing.T) {
	t.Parallel()
	p := newPage(t, 20, 10)
	r := newReader(t, p)
	r.start()
	// "$ " and 18 letters fill the 20 columns of the first row.
	p.press(t, "abcdefghijklmnopqr")
	p.waitScreen(t, "after a full row", screen{Rows: []string{"$ abcdefghijklmnopqr"}, X: 0, Y: 1})
	p.press(t, "stuvwxy")
	p.waitScreen(t, "after 7 more letters", screen{
		Rows: []string{"$ abcdefghijklmnopqr", "stuvwxy"}, X: 7, Y: 1,
	})
	p.press(t, "\r")
	if got, want := r.next(t), "abcdefghijklmnopqrstuvwxy"; got != want {
		t.Errorf("ReadLine gave %q, want %q", got, want)
	}
	p.waitScreen(t, "after Enter", screen{
		Rows: []string{"$ abcdefghijklmnopqr", "stuvwxy"}, X: 0, Y: 2,
	})
}

// TestLeftHomeAndEndMoveTheCursor checks the sequences that ghostty-web
// sends for Left, Home and End. Left moves back one character, Home to the
// start of the line and End to its end, and a letter typed there goes in at
// the cursor.
func TestLeftHomeAndEndMoveTheCursor(t *testing.T) {
	t.Parallel()
	p := newPage(t, 40, 10)
	r := newReader(t, p)
	r.start()
	p.press(t, "hello world")
	p.waitScreen(t, "after hello world", screen{Rows: []string{"$ hello world"}, X: 13, Y: 0})
	// One Left at a time, each drawn before the next, so that each one is
	// read on its own.
	for i := 1; i <= 5; i++ {
		p.press(t, kb.ArrowLeft)
		p.waitScreen(t, fmt.Sprintf("after Left %d", i), screen{Rows: []string{"$ hello world"}, X: 13 - i, Y: 0})
	}
	p.press(t, "big ")
	p.waitScreen(t, "after big at the cursor", screen{Rows: []string{"$ hello big world"}, X: 12, Y: 0})
	p.press(t, kb.Home)
	p.waitScreen(t, "after Home", screen{Rows: []string{"$ hello big world"}, X: 2, Y: 0})
	p.press(t, "X")
	p.waitScreen(t, "after X at the start", screen{Rows: []string{"$ Xhello big world"}, X: 3, Y: 0})
	p.press(t, kb.End)
	p.waitScreen(t, "after End", screen{Rows: []string{"$ Xhello big world"}, X: 18, Y: 0})
	p.press(t, "\r")
	if got, want := r.next(t), "Xhello big world"; got != want {
		t.Errorf("ReadLine gave %q, want %q", got, want)
	}
}

// TestCtrlRFindsALineInTheHistory checks reverse-i-search from the Ctrl-R
// that ghostty-web sends. The row shows readline's search prompt with the
// newest line that holds the text, and the cursor at the start of the match,
// as in bash. Enter takes that line, and the row shows it after the prompt.
func TestCtrlRFindsALineInTheHistory(t *testing.T) {
	t.Parallel()
	p := newPage(t, 60, 10)
	r := newReader(t, p)
	for _, line := range []string{
		"select * into u from t", "select 1 from t", "insert into t values (2)", "update t set a = 3",
	} {
		r.p.AddHistory(line)
	}
	r.start()
	p.press(t, "r", chromedp.KeyModifiers(chromedp.ModifierCtrl))
	p.waitScreen(t, "after Ctrl-R", screen{Rows: []string{"(reverse-i-search)`': "}, X: 22, Y: 0})
	p.press(t, "into")
	// "(reverse-i-search)`into': " is 26 columns, and "into" starts 7
	// columns into the line.
	p.waitScreen(t, "after into", screen{
		Rows: []string{"(reverse-i-search)`into': insert into t values (2)"}, X: 33, Y: 0,
	})
	p.press(t, "\r")
	if got, want := r.next(t), "insert into t values (2)"; got != want {
		t.Errorf("ReadLine gave %q, want %q", got, want)
	}
	p.waitScreen(t, "after Enter", screen{Rows: []string{"$ insert into t values (2)"}, X: 0, Y: 1})
}

// TestTabCompletesAWordAndListsTheChoices checks completion from the Tab that
// ghostty-web sends. A word with one completion is completed with a space
// after it. A word with two gets what they share and no space. A Tab that
// then puts in nothing changes nothing, and the Tab after it lists both
// below the line, in columns as wide as the longest and two more, and draws
// the line again below the list, as in bash.
//
// The bell goes to the page, because WithStderr is given the page (D153). In
// bash 5.3 under a pseudo-terminal on 2026-12-04, with complete -W and these
// four words, the Tab after "sh" rang no bell, the Tab after "sel" rang one,
// the second Tab one, and the Tab that listed none.
func TestTabCompletesAWordAndListsTheChoices(t *testing.T) {
	t.Parallel()
	words := []string{"select", "selection", "set", "show"}
	complete := rline.CompleterFunc(func(c *rline.Completion, prefix string) {
		word := prefix[strings.LastIndexByte(prefix, ' ')+1:]
		for _, w := range words {
			if word != "" && strings.HasPrefix(w, word) {
				c.AddCandidate(rline.Candidate{Replacement: w, DeleteBefore: len(word), Suffix: " "})
			}
		}
	})
	p := newPage(t, 40, 10)
	r := newReader(t, p, rline.WithCompleter(complete), rline.WithStderr(p))
	r.start()
	p.press(t, "sh\t")
	p.waitScreen(t, "after sh and Tab", screen{Rows: []string{"$ show "}, X: 7, Y: 0})
	p.waitBells(t, "after sh and Tab", 0)
	p.press(t, "sel\t")
	p.waitScreen(t, "after sel and Tab", screen{Rows: []string{"$ show select"}, X: 13, Y: 0})
	p.waitBells(t, "after sel and Tab", 1)
	// The Tab after that has nothing to put in, and changes nothing. The one
	// after it lists, as readline lists only when the Tab before it changed
	// nothing.
	p.press(t, "\t")
	p.waitScreen(t, "after a second Tab", screen{Rows: []string{"$ show select"}, X: 13, Y: 0})
	p.waitBells(t, "after a second Tab", 2)
	p.press(t, "\t")
	p.waitScreen(t, "after a third Tab", screen{
		Rows: []string{"$ show select", "select     selection", "$ show select"}, X: 13, Y: 2,
	})
	p.waitBells(t, "after a third Tab", 2)
	p.press(t, "\r")
	if got, want := r.next(t), "show select"; got != want {
		t.Errorf("ReadLine gave %q, want %q", got, want)
	}
}

// TestAResizeDrawsTheLineAtTheNewWidth checks a terminal that gets narrower
// under a line of one row, with two rows of output above it. ghostty reflows
// the row onto two rows of the new width, and the cursor moves with the
// letter that it is on. rline finds the start of the line where the reflow
// left it, so that it draws the line over the two rows and the rows above
// stay as they were (D91). It goes on at the new width: a letter typed after
// the resize goes in at the cursor, and a row that the letters fill to the
// new edge leaves the cursor at the start of the next row. Enter gives the
// whole line.
//
// The cursor is on a letter of the line, and not after its end, because
// ghostty-web 0.4.0 moves a cursor that is after the end of the text to the
// first row of the reflowed text (backlog item 176).
func TestAResizeDrawsTheLineAtTheNewWidth(t *testing.T) {
	t.Parallel()
	p := newPage(t, 40, 10)
	r := newReader(t, p)
	if _, err := r.p.WriteString("one\ntwo\n"); err != nil {
		t.Fatalf("writing the output above the line: %v", err)
	}
	r.start()
	p.press(t, "abcdefghijklmnopqrstuvwxyz0123")
	p.press(t, strings.Repeat(kb.ArrowLeft, 7))
	// The cursor is on the x, which is the 24th letter.
	p.waitScreen(t, "before the resize", screen{
		Rows: []string{"one", "two", "$ abcdefghijklmnopqrstuvwxyz0123"}, X: 25, Y: 2,
	})
	p.resize(t, 20, 10)
	p.press(t, "_")
	p.waitScreen(t, "after the resize and _", screen{
		Rows: []string{"one", "two", "$ abcdefghijklmnopqr", "stuvw_xyz0123"}, X: 6, Y: 3,
	})
	// Seven more letters at the end fill the second row to the new edge.
	p.press(t, kb.End+"456789A")
	p.waitScreen(t, "after End and seven more letters", screen{
		Rows: []string{"one", "two", "$ abcdefghijklmnopqr", "stuvw_xyz0123456789A"}, X: 0, Y: 4,
	})
	p.press(t, "\r")
	if got, want := r.next(t), "abcdefghijklmnopqrstuvw_xyz0123456789A"; got != want {
		t.Errorf("ReadLine gave %q, want %q", got, want)
	}
}

// TestAResizeWithoutReflowDrawsTheLineWhereItWas checks a terminal that gets
// narrower under a line of one row, with two rows of output above it, and
// does not reflow the row, as xterm.js 6.0.0 does not. The page cuts the row
// at the new width and keeps the cursor on it, and its Terminal says that it
// does not reflow (D155). rline draws the line again from the row where it
// was, as bash 5.3 does there, and the rows above stay as they were. bash
// was right in both cases in xterm.js, where rline went up one row and drew
// over "two", as D155 records. The cursor is after the end of the text in
// one case, and on the x in the other.
func TestAResizeWithoutReflowDrawsTheLineWhereItWas(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		keys string
		// before and after are the column of the cursor before the resize
		// and after it, and typed is the second row after "_" is typed.
		before, after int
		typed         string
	}{
		{"the cursor after the end", "", 32, 12, "stuvwxyz0123_"},
		// The x is the 24th letter.
		{"the cursor on the x", strings.Repeat(kb.ArrowLeft, 7), 25, 5, "stuvw_xyz0123"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := newCutPage(t, 40, 10)
			r := newReader(t, p)
			if _, err := r.p.WriteString("one\ntwo\n"); err != nil {
				t.Fatalf("writing the output above the line: %v", err)
			}
			r.start()
			p.press(t, "abcdefghijklmnopqrstuvwxyz0123")
			if tc.keys != "" {
				p.press(t, tc.keys)
			}
			p.waitScreen(t, "before the resize", screen{
				Rows: []string{"one", "two", "$ abcdefghijklmnopqrstuvwxyz0123"}, X: tc.before, Y: 2,
			})
			p.resize(t, 20, 10)
			p.waitScreen(t, "after the resize", screen{
				Rows: []string{"one", "two", "$ abcdefghijklmnopqr", "stuvwxyz0123"}, X: tc.after, Y: 3,
			})
			p.press(t, "_")
			p.waitScreen(t, "after the resize and _", screen{
				Rows: []string{"one", "two", "$ abcdefghijklmnopqr", tc.typed}, X: tc.after + 1, Y: 3,
			})
			p.press(t, "\r")
			want := "abcdefghijklmnopqrstuvwxyz0123_"
			if tc.keys != "" {
				want = "abcdefghijklmnopqrstuvw_xyz0123"
			}
			if got := r.next(t); got != want {
				t.Errorf("ReadLine gave %q, want %q", got, want)
			}
		})
	}
}

// TestTheCursorStepsOverAClusterAsGhosttyWebDrawsIt checks the cursor in a
// terminal that measures a grapheme cluster as one character (D158).
// ghostty-web 0.4.0 drew the ZWJ family and the Hangul syllable U+1100
// U+1161 U+11A8 2 columns wide on 2026-12-04, as "Widths measured on
// 2026-12-04" in docs/PORT.md records. Each is typed between a and b. Left
// steps over the cluster in one step, Right too, and Backspace takes it.
// The cell of the cluster reads as its first code point, U+1F468 or U+1100,
// which is all that getChars of ghostty-web gives.
func TestTheCursorStepsOverAClusterAsGhosttyWebDrawsIt(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, text, cell string }{
		{"ZWJ family", "\U0001f468\u200d\U0001f469\u200d\U0001f467", "\U0001f468"},
		{"jamo LVT", "\u1100\u1161\u11a8", "\u1100"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := newPage(t, 40, 10)
			r := newReader(t, p)
			r.start()
			row := "$ a" + tc.cell + "b"
			p.typeText(t, "a"+tc.text+"b")
			p.waitScreen(t, "after typing", screen{Rows: []string{row}, X: 6, Y: 0})
			p.press(t, kb.ArrowLeft)
			p.waitScreen(t, "after Left", screen{Rows: []string{row}, X: 5, Y: 0})
			p.press(t, kb.ArrowLeft)
			p.waitScreen(t, "after Left over the cluster", screen{Rows: []string{row}, X: 3, Y: 0})
			p.press(t, kb.ArrowRight)
			p.waitScreen(t, "after Right over the cluster", screen{Rows: []string{row}, X: 5, Y: 0})
			p.press(t, kb.Backspace)
			p.waitScreen(t, "after Backspace", screen{Rows: []string{"$ ab"}, X: 3, Y: 0})
			p.press(t, "\r")
			if got, want := r.next(t), "ab"; got != want {
				t.Errorf("ReadLine gave %q, want %q", got, want)
			}
		})
	}
}
