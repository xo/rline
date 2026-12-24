package rline

import (
	"bytes"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/xo/inputrc"

	"github.com/xo/rline/ansi"
)

// bashDumbPrompt is the prompt of the runs of bash that the tests of a dumb
// terminal compare with, which set PS1 to it.
const bashDumbPrompt = "test$ "

// onlcr returns what a terminal shows for s when it turns each newline into a
// carriage return and a newline, as the terminal that bash wrote to did.
func onlcr(s string) string {
	return strings.ReplaceAll(s, "\n", "\r\n")
}

// filesCompleter completes the last word of the line from names, as bash
// completes the names of files in the folder f/: what the list shows is the
// name without the folder, and a space follows a name that is the only
// completion.
func filesCompleter(names ...string) Completer {
	return CompleterFunc(func(c *Completion, prefix string) {
		word := prefix[strings.LastIndexByte(prefix, ' ')+1:]
		for _, n := range names {
			if full := "f/" + n; strings.HasPrefix(full, word) {
				c.AddCandidate(Candidate{Replacement: full, Display: n, DeleteBefore: len(word), Suffix: " "})
			}
		}
	})
}

// dumbEnv returns an environment that edits on a dumb terminal width columns
// wide, with each key typed alone, and the buffer that gets what it writes,
// the bell too.
func dumbEnv(t *testing.T, keys string, width int, opt feedOpts) (*env, *bytes.Buffer) {
	t.Helper()
	ev, sink := feedEnv(t, keys, opt)
	ev.term.stderr = sink
	ev.term.beep = true
	ev.term.sz = fixedSize{cols: width, rows: 24}
	ev.term.updateDim()
	ev.promptMarker = bashDumbPrompt
	ev.setDumb()
	return ev, sink
}

// TestDumbTerminalDrawsAsBash checks every byte that rline writes on a dumb
// terminal (D119). Each want is what bash 5.3.20 wrote for the same keys, run
// as bash --norc --noprofile -i under a pseudo-terminal on Linux amd64 with
// TERM=dumb, PS1='test$ ', LANG=C.UTF-8 and an empty inputrc file, or the
// lines that a case names, on 2026-11-30. Each key was sent alone and bash
// wrote all it would before the next.
//
// The keys of each case end with Ctrl-C, and bash wrote ^C where the cursor
// was, which is where the want ends. rline does the same (D122).
func TestDumbTerminalDrawsAsBash(t *testing.T) {
	t.Parallel()
	const (
		bs  = "\b"
		cr  = "\r"
		bel = "\a"
	)
	bsn := func(n int) string { return strings.Repeat(bs, n) }
	sp := func(n int) string { return strings.Repeat(" ", n) }
	// The keys of the case "scrolling as the keys are typed", one at a
	// time, and what bash wrote for them.
	typed := "abcdefghijklmnopqrstuvwxyz0123"
	typedOut := "abcdefghijk" +
		cr + "<bcdefghijkl" + sp(5) + bsn(5) + "mnopq" +
		cr + cr + "<hijklmnopqr" + sp(5) + bsn(5) + "stuvw" +
		cr + cr + "<nopqrstuvwx" + sp(5) + bsn(5) + "yz012" +
		cr + cr + "<tuvwxyz0123" + sp(5) + bsn(5)
	// The files of the long lists. bash listed them from the folder e/,
	// and the keys here type f/ in place of e/.
	longList := []string{"a1", "bb22", "ccc333", "dddd4444", "eeeee55555",
		"f", "g", "h", "i", "j", "k", "l", "m", "n", "o", "p", "q", "r", "s",
		"t", "u", "v", "w", "x", "y"}
	bashCompletion := []string{
		"set show-all-if-ambiguous on",
		"set completion-query-items -1",
		"set completion-display-width 0",
		"set page-completions off",
	}
	for _, tc := range []struct {
		name    string
		width   int
		inputrc []string
		keys    string
		want    string
		// hints asks for hints, and menu for isocline's completion menu,
		// which a dumb terminal does not show.
		hints, menu bool
		// names are the files that complete, when they are not alpha, alps
		// and beta.
		names []string
		// marker is the prompt, when it is not bashDumbPrompt, and start
		// is what bash wrote for it.
		marker, start string
	}{
		{
			name:  "typing, rubout, kill, bell and a clear",
			width: 80,
			keys:  "ab" + kBackspace + kCtrlU + "xyz" + kCtrlD + "q" + kCtrlA + kCtrlE + kCtrlB + "\x0c",
			want: "ab" + bs + " " + bs + bs + " " + bs + "xyz" + bel + "q" + bsn(4) +
				cr + "test$ xyzq" + bs + "\r\ntest$ xyzq" + bs,
		},
		{
			name:  "moving, killing and yanking",
			width: 80,
			keys: "abcdefghij" + kCtrlA + kCtrlF + kCtrlF + kAltF + kCtrlB + kCtrlE + kAltB + kAltB +
				kCtrlB + kCtrlB + kCtrlB + "xy" + kCtrlK + "\x19" + kCtrlA + kCtrlK + "0123456789" + kCtrlU,
			want: "abcdefghij" + cr + cr + "test$ " + cr + "test$ a" + cr + "test$ ab" +
				cr + "test$ abcdefghij" + bs + cr + "test$ abcdefghij" + cr + cr + "test$ " +
				bel + bel + bel + "xabcdefghij" + cr + cr + "test$ x" + "yabcdefghij" + cr + cr + "test$ xy" +
				sp(10) + cr + cr + "test$ xy" + "abcdefghij" + cr + cr + "test$ " +
				sp(12) + cr + cr + "test$ " + "0123456789" + cr + cr + "test$ " + sp(10) + cr + cr + "test$ ",
		},
		{
			name:  "scrolling as the keys are typed",
			width: 20,
			keys:  typed + kCtrlB + kCtrlB + kCtrlA + kCtrlF + kCtrlE,
			want: typedOut + bs + bs + cr + "test$ abcdefghijkl>" + cr + cr + "test$ " +
				cr + "test$ a" + cr + "<tuvwxyz0123" + sp(7) + bsn(7),
		},
		{
			name:  "scrolling back",
			width: 20,
			keys:  typed + strings.Repeat(kCtrlB, 30),
			want: typedOut + bsn(11) + "nopqrstuvwxyz0123" + cr + cr + "<nopqr" + bsn(5) +
				"hijklmnopqrstuvwx>" + cr + cr + "<hijkl" + bs +
				cr + "test$ abcdefghijkl>" + bsn(3) + bsn(10),
		},
		{
			name:  "a line as wide as the row",
			width: 20,
			keys:  "abcdefghijklm" + kCtrlA + kCtrlE,
			want: "abcdefghijk" + cr + "<bcdefghijkl" + sp(5) + bsn(5) + "m" +
				cr + "test$ abcdefghijklm" + cr + cr + "test$ " + cr + "<cdefghijklm" + sp(7) + bsn(7),
		},
		{
			// Back seven columns to the column six is seven backspaces, and
			// a carriage return would be no shorter.
			name:  "backspaces as long as a carriage return",
			width: 80,
			keys:  "abcdefg" + kCtrlA + kCtrlE + kAltB,
			want:  "abcdefg" + bsn(7) + cr + "test$ abcdefg" + bsn(7),
		},
		{
			// With hints, Right would take the hint "eta ". A dumb
			// terminal shows no hint, so Right is forward-char, and it
			// rings the bell at the end of the line.
			name:  "no hint",
			width: 80,
			hints: true,
			keys:  "ls f/b" + kRight,
			want:  "ls f/b" + bel,
		},
		{
			name:  "a tab",
			width: 80,
			keys:  "ab\x16\tc",
			want:  "ab" + sp(8) + "c",
		},
		{
			name:  "control characters",
			width: 80,
			keys:  "a\x16\n" + "b\x16\x01" + "\x16\t" + "c" + kCtrlB + "\x7f" + kCtrlE + "\x7f",
			want: "a^Jb^A" + sp(4) + "c" + bs + bsn(4) + "c" + sp(4) + bsn(5) +
				cr + "test$ a^Jb^Ac" + bs + " " + bs,
		},
		{
			name:    "completion as bash-completion sets it",
			width:   80,
			inputrc: bashCompletion,
			keys:    "ls f/al\th\t" + kCtrlU + "ls f/\t" + kCtrlU + "ls f/b\t",
			want: "ls f/al" + "\r\nalpha\r\nalps\r\ntest$ ls f/alp" + "h" + "a " +
				cr + cr + "test$ " + sp(11) + cr + cr + "test$ " +
				"ls f/" + "\r\nalpha\r\nalps\r\nbeta\r\ntest$ ls f/" +
				bsn(5) + sp(5) + bsn(5) + "ls f/b" + "eta ",
		},
		{
			// PS1 was '\[\e[1m\]test$ \[\e[0m\]'. bash wrote what
			// \[ and \] mark, which takes no column, with the prompt.
			name:   "a prompt with an escape sequence",
			width:  80,
			marker: "\x01\x1b[1m\x02test$ \x01\x1b[0m\x02",
			start:  "\x1b[1mtest$ \x1b[0m",
			keys:   "abc" + kCtrlA + kCtrlE + kCtrlU,
			want:   "abc" + bsn(3) + cr + "\x1b[1mtest$ \x1b[0mabc" + bsn(3) + sp(3) + bsn(3),
		},
		{
			// WithCompletionMenu asks for isocline's menu, which a dumb
			// terminal cannot show, so Tab completes as readline does.
			name:  "no completion menu",
			width: 80,
			menu:  true,
			keys:  "ls f/al\t\t",
			want:  "ls f/al" + bel + "p" + bel,
		},
		{
			name:    "a list of one completion on each row, without --More--",
			width:   80,
			inputrc: bashCompletion,
			names:   longList,
			keys:    "ls f/\t",
			want:    "ls f/\r\n" + strings.Join(longList, "\r\n") + "\r\ntest$ ls f/",
		},
		{
			name:    "a list across",
			width:   80,
			inputrc: []string{"set print-completions-horizontally on"},
			names:   longList,
			keys:    "ls f/\t\t",
			want: "ls f/" + bel + "\r\n" +
				"a1          bb22        ccc333      dddd4444    eeeee55555  f\r\n" +
				"g           h           i           j           k           l\r\n" +
				"m           n           o           p           q           r\r\n" +
				"s           t           u           v           w           x\r\n" +
				"y\r\ntest$ ls f/",
		},
		{
			name:    "a list thirty columns wide",
			width:   80,
			inputrc: []string{"set completion-display-width 30"},
			names:   longList,
			keys:    "ls f/\t\t",
			want: "ls f/" + bel + "\r\n" +
				"a1          n\r\nbb22        o\r\nccc333      p\r\ndddd4444    q\r\n" +
				"eeeee55555  r\r\nf           s\r\ng           t\r\nh           u\r\n" +
				"i           v\r\nj           w\r\nk           x\r\nl           y\r\n" +
				"m           \r\ntest$ ls f/",
		},
		{
			// bash cuts the line into pieces as wide as the row, here 19
			// columns, and the tab after test$ and 17 letters starts in the
			// second piece, at the column 23. It goes to the column 27,
			// eight from the start of the piece, and not to 24 (D131).
			name:  "a tab after the row scrolled",
			width: 20,
			keys:  "abcdefghijklmnopq\x16\tx" + kCtrlA + kCtrlE,
			want: "abcdefghijk" + cr + "<bcdefghijkl" + sp(5) + bsn(5) + "mnopq" +
				cr + cr + "<klmnopq" + sp(4) + sp(5) + bsn(5) + "x" +
				cr + "test$ abcdefghijkl>" + cr + cr + "test$ " +
				cr + "<lmnopq" + sp(4) + "x" + sp(7) + bsn(7),
		},
		{
			// After a list bash works the margin out again from the left
			// edge of the line, as for a new line.
			name:    "a list after the row scrolled",
			width:   20,
			inputrc: []string{"set show-all-if-ambiguous on"},
			keys:    "ls xxxxxxxxxxx f/a\t",
			want: "ls xxxxxxxx" + cr + "<s xxxxxxxxx" + sp(5) + bsn(5) + "xx f/" +
				cr + cr + "<xxxxxxx f/a" + sp(5) + bsn(5) +
				"\r\nalpha  alps\r\n<xxxxx f/alp",
		},
		{
			name:    "the question before a list",
			width:   80,
			inputrc: []string{"set completion-query-items 2"},
			keys:    "ls f/\t\tn\t\ty",
			want: "ls f/" + bel + "\r\nDisplay all 3 possibilities? (y or n)" + "\r\ntest$ ls f/" +
				"\r\nDisplay all 3 possibilities? (y or n)" + bel +
				"\r\nalpha  alps   beta   \r\ntest$ ls f/",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			names := tc.names
			if names == nil {
				names = []string{"alpha", "alps", "beta"}
			}
			ev, sink := dumbEnv(t, tc.keys, tc.width, feedOpts{
				Inputrc:        tc.inputrc,
				Completer:      filesCompleter(names...),
				Hints:          tc.hints,
				CompletionMenu: tc.menu,
			})
			start := bashDumbPrompt
			if tc.marker != "" {
				ev.promptMarker, start = tc.marker, tc.start
			}
			_, _, _ = ev.editLine("")
			ev.term.flush()
			want := start + tc.want + "^C"
			if got := onlcr(sink.String()); got != want {
				t.Errorf("rline wrote\n%q\nbash wrote\n%q", got, want)
			}
		})
	}
}

// TestDumbTerminalEndsLinesAsBash checks what ReadLine writes on a dumb
// terminal when a line ends (D119), and where the newline after Ctrl-C goes
// with WithManualInterruptNewline (D121). The wants are what bash 5.3.20
// wrote on 2026-11-30, run as for TestDumbTerminalDrawsAsBash. Enter in the
// middle of the line wrote the newline where the cursor was. For the
// interrupts, bash ran trap 'echo TRAP' INT, and wrote ^C, then the output
// of the trap, then a newline. Here the test writes what the trap wrote,
// and the newline after it, as a program does with the option. Without the
// option, ReadLine writes the newline at once, and bash with no trap wrote
// ^C and the newline so.
func TestDumbTerminalEndsLinesAsBash(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		manual    bool
		typeahead bool
		keys      string
		lines     int
		want      string
	}{
		{
			name:  "Enter in the middle",
			keys:  "#abc" + kCtrlB + kEnter + "x\x03",
			lines: 2,
			want:  "test$ #abc\b\r\ntest$ x^C\r\n",
		},
		{
			// The keys of each line came at once. bash drew the line
			// before the newline, and did not draw x before ^C.
			name:      "keys typed ahead",
			typeahead: true,
			keys:      "#abc" + kCtrlB + kEnter + "x\x03",
			lines:     2,
			want:      "test$ #abc\b\r\ntest$ ^C\r\n",
		},
		{
			name:   "Ctrl-C with the newline left to the program",
			manual: true,
			keys:   "abc" + kCtrlB + kCtrlB + "\x03" + "x\x03",
			lines:  2,
			want:   "test$ abc\b\b^CTRAP\r\n\r\ntest$ x^CTRAP\r\n\r\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ev, sink := dumbEnv(t, tc.keys, 80, feedOpts{Typeahead: tc.typeahead})
			ev.manualInterruptNewline = tc.manual
			for range tc.lines {
				_, _, err := ev.readLine("")
				if tc.manual && err != nil {
					// The program writes what its trap wrote, and the
					// newline that ReadLine left to it.
					ev.term.write("TRAP\n\n")
					ev.term.flush()
				}
			}
			if got := onlcr(sink.String()); got != tc.want {
				t.Errorf("rline wrote\n%q\nbash wrote\n%q", got, tc.want)
			}
		})
	}
}

// shIncomplete answers as a shell does for the lines of the tests of a line
// that goes on: a line that starts an if is not finished until it ends with
// fi, and a line that ends with a backslash that nothing escapes goes on.
func shIncomplete(text string) bool {
	return strings.HasPrefix(text, "if ") && !strings.HasSuffix(text, "fi") || endsWithEscape(text)
}

// TestDumbTerminalContinuesLinesAsBash checks what rline writes on a dumb
// terminal when the function of WithContinue says that the line goes on
// (D139). Each want is what bash 5.3.20 wrote for the same keys on
// 2026-12-03, run as for TestDumbTerminalDrawsAsBash with PS2='> ', and each
// key sent alone. bash finishes the line at Enter, writes a newline, and
// reads the next line after PS2 in a row of its own. rline keeps the rows in
// one buffer, and draws the row after the newline as bash draws that line.
//
// The keys of each case end with Ctrl-C, and bash wrote ^C where the cursor
// was, as for TestDumbTerminalDrawsAsBash. A case with text ends with Enter,
// and text is what ReadLine returns.
func TestDumbTerminalContinuesLinesAsBash(t *testing.T) {
	t.Parallel()
	const (
		bs = "\b"
		cr = "\r"
	)
	bsn := func(n int) string { return strings.Repeat(bs, n) }
	sp := func(n int) string { return strings.Repeat(" ", n) }
	for _, tc := range []struct {
		name    string
		width   int
		inputrc []string
		keys    string
		want    string
		// prompt holds the lines of PS1 before its last line, and start is
		// what bash wrote for the prompt, when it is not bashDumbPrompt.
		prompt, start string
		// text is what ReadLine returns, for a case that ends with Enter.
		text string
		// lines is how many lines are read, when it is more than one.
		// Ctrl-C ends each line but the last that ends with Enter.
		lines int
		// typeahead sends the keys after the first pause at once, and
		// pause is where the keys pause, so that the line is drawn there.
		typeahead bool
		pause     int
	}{
		{
			name:  "the row after the newline",
			width: 20,
			keys:  "if true" + kEnter + "echo" + strings.Repeat(kCtrlB, 4) + kCtrlE + kLeft + kBackspace,
			want: "if true\r\n> " + "echo" + bsn(4) + cr + "> echo" + bs +
				bs + "o " + bsn(2) + "^C",
		},
		{
			name:  "scrolling in the row after the newline",
			width: 20,
			keys: "if true" + kEnter + "abcdefghijklmnopqrstuvwxyz" + strings.Repeat(kCtrlB, 26) +
				kCtrlE + kEnter,
			want: "if true\r\n> " + "abcdefghijklmno" +
				cr + "<fghijklmnop" + sp(5) + bsn(5) + "qrstu" +
				cr + cr + "<lmnopqrstuv" + sp(5) + bsn(5) + "wxyz" +
				bsn(11) + cr + "> abcdefghijklmnop>" + bsn(3) + bsn(14) +
				cr + "<pqrstuvwxyz" + sp(7) + bsn(7) +
				"\r\n> " + "^C",
		},
		{
			name:  "a quoted newline and a clear in the row after the newline",
			width: 80,
			keys:  "if true" + kEnter + "a\x16\nb\x0c",
			want:  "if true\r\n> " + "a^Jb" + "\r\n> a^Jb" + "^C",
		},
		{
			// PS2 has no lines before its last line, and bash wrote none
			// of PS1 after the clear.
			name:   "the lines of the prompt",
			width:  80,
			prompt: "top\n",
			start:  "top\r\n" + bashDumbPrompt,
			keys:   "if true" + kEnter + "a\x0c\x03",
			lines:  2,
			want:   "if true\r\n> " + "a" + "\r\n> a" + "^C\r\ntop\r\ntest$ " + "^C",
		},
		{
			// The tty sent SIGINT at once, and bash did not read Enter.
			// rline reads Enter and a and b, and draws none of them before
			// ^C (D122).
			name:      "Ctrl-C typed ahead with Enter",
			width:     80,
			typeahead: true,
			pause:     len("if true"),
			keys:      "if true" + kEnter + "ab",
			want:      "if true" + "^C",
		},
		{
			// The second line starts its row with the line, and shows a
			// quoted newline as ^J.
			name:  "a quoted newline on the next line",
			width: 80,
			lines: 2,
			keys:  "if true" + kEnter + "\x03" + "if true\x16\nab",
			want:  "if true\r\n> " + "^C\r\n" + bashDumbPrompt + "if true^Jab" + "^C",
		},
		{
			name:    "the mode string",
			width:   20,
			inputrc: []string{"set show-mode-in-prompt on"},
			start:   "@" + bashDumbPrompt,
			keys:    "if true" + kEnter + "a",
			want:    "if true\r\n@> " + "a" + "^C",
		},
		{
			name:  "the line ends after the newline",
			width: 20,
			keys:  "if true" + kEnter + "then echo yes; fi" + kEnter,
			want: "if true\r\n> " + "then echo yes; " +
				cr + "<echo yes; f" + sp(5) + bsn(5) + "i" + "\r\n",
			text: "if true\nthen echo yes; fi",
		},
		{
			// The backslash stays in the row that ends, and in the text
			// (D146).
			name:  "a line continuation character",
			width: 20,
			keys:  `echo a\` + kEnter + "b" + kEnter,
			want:  `echo a\` + "\r\n> " + "b" + "\r\n",
			text:  "echo a\\\nb",
		},
		{
			// The second backslash is escaped, so the line is finished.
			name:  "an escaped backslash",
			width: 20,
			keys:  `x=a\\` + kEnter,
			want:  `x=a\\` + "\r\n",
			text:  `x=a\\`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			keys := tc.keys
			if tc.text == "" {
				keys += "\x03"
			}
			opts := feedOpts{Inputrc: tc.inputrc, Typeahead: tc.typeahead}
			if tc.pause > 0 {
				opts.Pauses = map[int]bool{tc.pause: true}
			}
			ev, sink := dumbEnv(t, keys, tc.width, opts)
			ev.cont = shIncomplete
			ev.cpromptMarker = "> "
			start := bashDumbPrompt
			if tc.start != "" {
				start = tc.start
			}
			var text string
			var err error
			for range max(tc.lines, 1) {
				text, _, err = ev.readLine(tc.prompt)
			}
			if tc.text != "" && (err != nil || text != tc.text) {
				t.Errorf("ReadLine returned %q, %v, and bash read %q", text, err, tc.text)
			}
			want := start + tc.want
			if tc.text == "" {
				// ReadLine writes the newline after ^C.
				want += "\r\n"
			}
			if got := onlcr(sink.String()); got != want {
				t.Errorf("rline wrote\n%q\nbash wrote\n%q", got, want)
			}
		})
	}
}

// TestTermKindFollowsBash checks how rline decides to edit, from TERM,
// INSIDE_EMACS and EMACS (D119). Each want on Linux is what bash 5.3.20 did
// under a pseudo-terminal on 2026-11-30, with the variables of the case and
// no others: it edited with escape sequences, edited as on a dumb terminal,
// with backspaces and carriage returns only, or did not edit, so that the
// terminal echoed Ctrl-B as ^B. Windows edits with escape sequences when
// TERM is not set, as before D119.
//
// bash also edited as on a dumb terminal for a name that terminfo has no
// entry for, such as EMACS, DUMB or CONS25. rline does not look for the
// entry, and edits with escape sequences there (D123). The case of EMACS
// checks only that rline edits.
func TestTermKindFollowsBash(t *testing.T) {
	restore := saveEnv(t)
	t.Cleanup(restore)
	const unset = "\x00unset"
	for _, tc := range []struct {
		term, insideEmacs, emacs string
		want, windows            termKind
	}{
		{unset, unset, unset, termDumb, termEdit},
		{"", unset, unset, termDumb, termDumb},
		{"dumb", unset, unset, termDumb, termDumb},
		{"xterm", unset, unset, termEdit, termEdit},
		{"cons25", unset, unset, termEdit, termEdit},
		{"emacs", unset, unset, termNoEdit, termNoEdit},
		{"EMACS", unset, unset, termEdit, termEdit},
		{"dumb", "1", unset, termNoEdit, termNoEdit},
		{"dumb", "", unset, termNoEdit, termNoEdit},
		{unset, "1", unset, termNoEdit, termEdit},
		{"", "1", unset, termDumb, termDumb},
		{"xterm", "1", unset, termEdit, termEdit},
		{"dumb", unset, "t", termNoEdit, termNoEdit},
		{unset, unset, "t", termNoEdit, termEdit},
		{"dumb", unset, "x", termDumb, termDumb},
	} {
		for k, v := range map[string]string{"TERM": tc.term, "INSIDE_EMACS": tc.insideEmacs, "EMACS": tc.emacs} {
			if v == unset {
				_ = os.Unsetenv(k)
			} else {
				_ = os.Setenv(k, v) //nolint:usetesting // saveEnv restores it, and some cases unset it
			}
		}
		for goos, want := range map[string]termKind{"linux": tc.want, "windows": tc.windows} {
			if got := termKindOf(goos); got != want {
				t.Errorf("TERM=%q INSIDE_EMACS=%q EMACS=%q on %s: the kind is %d, want %d",
					tc.term, tc.insideEmacs, tc.emacs, goos, got, want)
			}
		}
	}
}

// insertOrDelete finds the escape sequences that insert and delete
// characters in a row, ESC [ @ and ESC [ P, which bash writes and rline does
// not.
var insertOrDelete = regexp.MustCompile(`\x1b\[[0-9]*[@P]`)

// rowStep is a step of keys that bash was sent in one write, and what bash
// wrote for it.
type rowStep struct {
	keys, wrote string
}

// stepKeys is feedKeys that notes how much the terminal got when the line
// waits for each step of the keys, and after the last one. The keys of a
// step come at once, and a pause comes between two steps, so that the line
// is drawn once for each step, as bash drew it.
type stepKeys struct {
	*feedKeys

	// starts are where each step starts in the keys, and the end of the
	// keys. marks are what snap gave as the line waited there.
	starts, marks []int
	snap          func() int

	// resize is called with the number of each step as the line waits for
	// it, and changes the size of the terminal when the step is a resize.
	// Then the wait ends with no key, and the line draws the row again.
	resize func(step int) bool
}

// newStepKeys returns the keys of steps, ready to be read. A zero byte is
// the key C-@, and a pause comes only between two steps.
func newStepKeys(steps []rowStep, snap func() int) *stepKeys {
	var keys strings.Builder
	k := &stepKeys{snap: snap}
	pauses := map[int]bool{}
	for _, s := range steps {
		k.starts = append(k.starts, keys.Len())
		pauses[keys.Len()] = true
		keys.WriteString(s.keys)
	}
	k.starts = append(k.starts, keys.Len())
	pauses[keys.Len()] = true
	k.feedKeys = &feedKeys{keys: keys.String(), typeahead: true, pauses: pauses, zeroIsKey: true}
	return k
}

// readByte satisfies byteReader. A wait for the first byte of a step is a
// wait for a key, after the line was drawn.
func (k *stepKeys) readByte(timeout time.Duration) (byte, bool) {
	if timeout != 0 && len(k.marks) < len(k.starts) && k.pos == k.starts[len(k.marks)] {
		k.marks = append(k.marks, k.snap())
		if k.resize != nil && k.resize(len(k.marks)-1) {
			return 0, false
		}
	}
	return k.feedKeys.readByte(timeout)
}

// rowCase is a run of bash with horizontal-scroll-mode on, which a test of
// the row compares with.
type rowCase struct {
	name string
	// width is the width of the terminal, 20 when it is 0.
	width int
	// prompt is the prompt, "$ " when it is empty. PS1 marked with \[ and
	// \] what the bytes 1 and 2 mark here.
	prompt string
	// inputrc holds the lines of the inputrc file after
	// set horizontal-scroll-mode on.
	inputrc []string
	// files are the names that complete in the folder f/.
	files []string
	// color turns color on, which shows the escape sequences of the prompt.
	color bool
	// screenOnly are the steps whose bytes are not compared, only the
	// screen, and why.
	screenOnly map[int]string
	// resizes are the steps that change the width of the terminal to the
	// width they give, with no keys, and heights those that change the
	// rows of the terminal to the rows they give.
	resizes, heights map[int]int
	// dumb edits as on a dumb terminal, with no
	// set horizontal-scroll-mode on.
	dumb bool
	// cLocale runs the C locale, and the screen still reads UTF-8.
	cLocale bool
	// cont reads the line with shIncomplete as the function of
	// WithContinue, and "> " as the continuation prompt, as bash ran with
	// PS2='> ' (D139).
	cont bool
	// history holds the entries of the history, oldest first, as bash read
	// them as lines before the case.
	history []string
	// start is what bash wrote before the first key, and steps the keys
	// and what bash wrote for them.
	start string
	steps []rowStep
}

// runRowCase reads a line as tc says, and checks that the screen shows what
// bash showed after each step. Where bash wrote no ESC [ @ or ESC [ P, which
// insert and delete a character and which rline does not write, the bytes
// that rline writes for a step must be the bytes that bash wrote.
func runRowCase(t *testing.T, tc rowCase) {
	t.Helper()
	width := tc.width
	if width == 0 {
		width = 20
	}
	prompt := tc.prompt
	if prompt == "" {
		prompt = "$ "
	}
	inputrc := tc.inputrc
	if !tc.dumb {
		inputrc = append([]string{"set horizontal-scroll-mode on"}, inputrc...)
	}
	ev, sink := feedEnv(t, "", feedOpts{
		Inputrc:   inputrc,
		Completer: filesCompleter(tc.files...),
		CLocale:   tc.cLocale,
	})
	ev.term.stderr = sink
	ev.term.beep = true
	ev.term.color = tc.color
	size := &resizableSize{cols: width, rows: 24}
	ev.term.sz = size
	ev.term.updateDim()
	if tc.dumb {
		ev.setDumb()
	}
	ev.promptMarker = ""
	if tc.cont {
		ev.cont = shIncomplete
		ev.cpromptMarker = "> "
	}
	for _, h := range tc.history {
		ev.history.add(h)
	}
	// bash shows the prompt as PS1 has it, and the active region between
	// the standout sequences of xterm's terminfo entry. The entry of dumb
	// has none, so the region has no colors there.
	ev.bb.styleDef("rline-prompt", "")
	if ev.termVars == nil {
		ev.termVars = map[string]any{}
	}
	if !tc.dumb {
		ev.termVars["active-region-start-color"] = "\x1b[7m"
		ev.termVars["active-region-end-color"] = "\x1b[27m"
	}
	keys := newStepKeys(tc.steps, func() int {
		ev.term.flush()
		return sink.Len()
	})
	keys.resize = func(step int) bool {
		w, ok := tc.resizes[step]
		if ok {
			size.cols = w
		}
		h, okH := tc.heights[step]
		if okH {
			size.rows = h
		}
		return ok || okH
	}
	isUTF8, cLocale := ev.keys.isUTF8, ev.keys.cLocale
	ev.keys = newDecoder(keys)
	ev.keys.isUTF8, ev.keys.cLocale = isUTF8, cLocale
	_, _, _ = ev.editLine(prompt)
	out := sink.String()
	if len(keys.marks) != len(tc.steps)+1 {
		t.Fatalf("the line waited %d times for keys, want %d\n%q", len(keys.marks), len(tc.steps)+1, out)
	}
	// Bracketed paste mode is not what this checks. bash wrote a newline as
	// a carriage return and a newline, which the terminal turned into two
	// carriage returns and a newline.
	noPaste := strings.NewReplacer("\x1b[?2004h", "", "\x1b[?2004l", "", "\r\r\n", "\r\n").Replace
	bash := noPaste(tc.start)
	got := onlcr(noPaste(out[:keys.marks[0]]))
	if got != bash {
		t.Errorf("before the first key rline wrote %q, bash wrote %q", got, bash)
	}
	for i, s := range tc.steps {
		if w, ok := tc.resizes[i]; ok {
			width = w
		}
		wrote := noPaste(s.wrote)
		bash += wrote
		step := onlcr(noPaste(out[keys.marks[i]:keys.marks[i+1]]))
		got += step
		rows, row, col := screenSized(got, width, 0, false)
		wantRows, wantRow, wantCol := screenSized(bash, width, 0, false)
		if !slices.Equal(rows, wantRows) || row != wantRow || col != wantCol {
			t.Errorf("after step %d, %q, the screen shows\n%q\nwith the cursor at %d,%d, bash showed\n%q\nat %d,%d\nrline wrote %q",
				i, s.keys, rows, row, col, wantRows, wantRow, wantCol, step)
			return
		}
		if _, ok := tc.screenOnly[i]; !ok && !insertOrDelete.MatchString(wrote) && step != wrote {
			t.Errorf("for step %d, %q, rline wrote\n%q\nbash wrote\n%q", i, s.keys, step, wrote)
		}
	}
}

// TestHorizontalScrollModeDrawsAsBash checks the row that rline draws with
// horizontal-scroll-mode on (D126). Each case is what bash 5.3.20 wrote, run
// as bash --norc --noprofile -i under a pseudo-terminal on Linux amd64 with
// TERM=xterm, LANG=C.UTF-8, an inputrc file that set the mode on, and the PS1
// of the case, on 2026-12-02. The keys of each step were sent in one write,
// and bash wrote all it would before the next step.
func TestHorizontalScrollModeDrawsAsBash(t *testing.T) {
	t.Parallel()
	for _, tc := range []rowCase{
		{
			name:  "typing scrolls the row",
			start: "\x1b[?2004h$ ",
			steps: []rowStep{
				{"a", "a"},
				{"b", "b"},
				{"c", "c"},
				{"d", "d"},
				{"e", "e"},
				{"f", "f"},
				{"g", "g"},
				{"h", "h"},
				{"i", "i"},
				{"j", "j"},
				{"k", "k"},
				{"l", "l"},
				{"m", "m"},
				{"n", "n"},
				{"o", "o"},
				{"p", "\r<fghijklmnop\x1b[K"},
				{"q", "q"},
				{"r", "r"},
				{"s", "s"},
				{"t", "t"},
				{"u", "u"},
				{"v", "\r\x1b[Clmnopqrstuv\x1b[K"},
				{"w", "w"},
				{"x", "x"},
				{"y", "y"},
				{"z", "z"},
				{"\x01", "\r$ abcdefghijklmnop>\r\x1b[C\x1b[C"},
				{"\x05", "\r<pqrstuvwxyz\x1b[K"},
			},
		},
		{
			name:  "moving in a short line",
			start: "\x1b[?2004h$ ",
			steps: []rowStep{
				{"abcdefghij", "abcdefghij"},
				{"\x01", "\r\x1b[C\x1b[C"},
				{"\x06", "\x1b[C"},
				{"\x06", "\x1b[C"},
				{"\x1bf", "\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C"},
				{"\x05", ""},
				{"\x02", "\b"},
				{"\x1bb", "\r\x1b[C\x1b[C"},
				{"\x1bb", ""},
				{"x", "\x1b[1@x"},
				{"\b", "\b\x1b[1P"},
				{"\x0b", "\x1b[K"},
				{"\x19", "abcdefghij"},
				{"\x15", "\r\x1b[C\x1b[C\x1b[K"},
			},
		},
		{
			name:  "scrolling back",
			start: "\x1b[?2004h$ ",
			steps: []rowStep{
				{"abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRS", "\r<IJKLMNOPQRS"},
				{"\x02", "\b"},
				{"\x02", "\b"},
				{"\x02", "\b"},
				{"\x02", "\b"},
				{"\x02", "\b"},
				{"\x02", "\b"},
				{"\x02", "\b"},
				{"\x02", "\b"},
				{"\x02", "\b"},
				{"\x02", "\b"},
				{"\x02", "\b"},
				{"\x02", "\x1b[5@DEFGH\b"},
				{"\x02", "\b"},
				{"\x02", "\b"},
				{"\x02", "\b"},
				{"\x02", "\b"},
				{"\x02", "xyzABCDEFGHIJKLMN>\r\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C"},
				{"\x02", "\b"},
				{"\x02", "\b"},
				{"\x02", "\b"},
				{"\x02", "\b"},
				{"\x02", "\b"},
				{"\x02", "rstuvwxyzABCDEFGH\r\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C"},
				{"\x02", "\b"},
				{"\x02", "\b"},
				{"\x02", "\b"},
				{"\x02", "\b"},
				{"\x02", "\b"},
				{"\x02", "lmnopqrstuvwxyzAB\r\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C"},
				{"\x02", "\b"},
				{"\x02", "\r$ abcdefghijklmnop\b\b"},
				{"\x02", "\b"},
				{"\x06", "\x1b[C"},
				{"\x06", "\x1b[C"},
				{"\x06", "\r<fghijklmnopqrstuv\b\b\b\b\b\b"},
				{"\x06", "\x1b[C"},
				{"\x06", "\x1b[C"},
				{"\x06", "\x1b[C"},
				{"\x06", "\x1b[C"},
			},
		},
		{
			name:  "thirds of a row of 29",
			width: 30,
			start: "\x1b[?2004h$ ",
			steps: []rowStep{
				{"abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRS", "\r<CDEFGHIJKLMNOPQRS"},
				{"\x02\x02\x02\x02\x02\x02\x02\x02\x02\x02\x02\x02\x02\x02\x02\x02\x02\x02", "\b\b\b\b\b\b\b\b\b\b\b\b\b\b\b\b\b\x1b[2@AB\b"},
				{"\x02", "\b"},
				{"\x02", "\x1b[9@rstuvwxyz\b"},
				{"\x02", "\r$ abcdefghijklmnopqrstuvwxyz>\r\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C"},
				{"\x02", "\b"},
				{"\x02", "\b"},
				{"\x02", "\b"},
				{"\x02", "\b"},
				{"\x02", "\b"},
				{"\x02", "\b"},
				{"\x02", "\b"},
				{"\x02", "\b"},
				{"\x01", "\r\x1b[C\x1b[C"},
				{"\x05", "\r<CDEFGHIJKLMNOPQRS\x1b[K"},
			},
		},
		{
			name:   "a prompt wider than the row",
			prompt: "abcdefghijklmnopqrstuvwxyz> ",
			start:  "\x1b[?2004h<rstuvwxyz> ",
			steps: []rowStep{
				{"x", "x"},
				{"y", "y"},
				{"\x01", "\b\b"},
				{"\x05", "\x1b[C\x1b[C"},
				{"\x02", "\b"},
				{"\x02", "\b"},
				{"\x02", "\a"},
				{"\x02", "\a"},
			},
		},
		{
			name:   "a prompt of two lines and clear-screen",
			prompt: "line1\nlong2> ",
			start:  "\x1b[?2004hline1\r\r\nlong2> ",
			steps: []rowStep{
				{"abcdefghijklmnopqrstu", "\r<klmnopqrstu"},
				{"\x01", "\rlong2> abcdefghijk>\r\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C"},
				{"\x0c", "\x1b[H\x1b[2Jline1\r\r\nlong2> abcdefghijk>\r\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C"},
				{"\x05", "\r<klmnopqrstu\x1b[K"},
				{"\x02\x02\x02\x02\x02\x02", "\b\b\b\b\b\b"},
				{"\x0c", "\x1b[H\x1b[2Jline1\r\r\n<efghijklmnopqrstu\b\b\b\b\b\b"},
			},
		},
		{
			name:  "a prompt with colors",
			color: true,
			screenOnly: map[int]string{
				0: "bash counts the escape sequences of the prompt as columns of the row before, and clears them",
			},
			prompt: "\x01\x1b[1;32m\x02db=>\x01\x1b[0m\x02 ",
			start:  "\x1b[?2004h\x1b[1;32mdb=>\x1b[0m ",
			steps: []rowStep{
				{"abcdefghijklmnopqrstuvwxyz", "\r<pqrstuvwxyz\x1b[K"},
				{"\x01", "\r\x1b[1;32mdb=>\x1b[0m abcdefghijklm>\r\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C"},
				{"\x05", "\r<pqrstuvwxyz\x1b[K"},
			},
		},
		{
			name:  "tabs",
			start: "\x1b[?2004h$ ",
			steps: []rowStep{
				{"abcdefghijklmnopq", "\r<ghijklmnopq"},
				{"\x16\t", "\r\x1b[Copq        "},
				{"x", "x"},
				{"\x01", "\r$ abcdefghijklmnop>\r\x1b[C\x1b[C"},
				{"\x05", "\r<pq        x\x1b[K"},
				{"\x15", "\r$ \x1b[K"},
				{"abcdefghijklmno", "abcdefghijklmno"},
				{"\x16\t", "\r<lmno       \x1b[K"},
				{"ab", "ab"},
				{"\x16\t", " "},
				{"Z", "Z"},
				{"\x01", "\r$ abcdefghijklmno >\r\x1b[C\x1b[C"},
				{"\x05", "\r<       ab Z\x1b[K"},
			},
		},
		{
			name: "a tab after a prompt wider than the row",
			screenOnly: map[int]string{
				0: "bash wrote the space at the end of the row again, where the prompt had a space",
			},
			prompt: "abcdefghijklmnopqrstuvwxyz> ",
			start:  "\x1b[?2004h<rstuvwxyz> ",
			steps: []rowStep{
				{"\x16\t", "\r\x1b[Cyz>        "},
				{"Z", "Z"},
				{"abcdefghijk", "\r\x1b[C\x1b[1Pabcdefghijk\x1b[K"},
				{"\x16\t", "\r\x1b[Chijk       "},
				{"Z", "Z"},
				{"\x01", "\r\x1b[Cz>        Zabcdef>\r\x1b[C\x1b[C\x1b[C\x1b[C"},
			},
		},
		{
			name:  "a newline and control characters",
			start: "\x1b[?2004h$ ",
			steps: []rowStep{
				{"select a,", "select a,"},
				{"\x16\n", "^J"},
				{"b from t", "\r<,^Jb from t\x1b[K"},
				{"\x01", "\r$ select a,^Jb fro>\r\x1b[C\x1b[C"},
				{"\x16\x01", "^Aselect a,^Jb f\r\x1b[C\x1b[C\x1b[C\x1b[C"},
				{"\x05", "\r<,^Jb from t\x1b[K"},
				{"\x7f", "\b\x1b[K"},
				{"\x7f", "\b\x1b[K"},
			},
		},
		{
			name:  "the mark at the right edge",
			start: "\x1b[?2004h$ ",
			steps: []rowStep{
				{"XYZ", "XYZ"},
				{"\x01\x0b", "\b\b\b\x1b[K"},
				{"abcdefghijklmno", "abcdefghijklmno"},
				{"\x02\x02\x02\x02", "\b\b\b\b"},
				{"\x19", "XYZlm>\r\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C"},
				{"\x15", "\r\x1b[C\x1b[Clmno\x1b[K\r\x1b[C\x1b[C"},
				{"abcdefghijklmno", "abcdefghijklmnol>\r\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C"},
				{"\x02\x02\x02\x02", "\b\b\b\b"},
				{"XYZ", "XYZlm\b\b"},
			},
		},
		{
			name:  "a paste in the active region",
			start: "\x1b[?2004h$ ",
			steps: []rowStep{
				{"xyz", "xyz"},
				{"\x1b[200~abcdefghijklmnopqrstuvwxyz\x1b[201~", "\r\x1b[7m<pqrstuvwxyz\x1b[27m"},
				{"Q", "\r<pqrstuvwxyzQ"},
				{"\x01", "\r$ xyzabcdefghijklm>\r\x1b[C\x1b[C"},
				{"\x05", "\r<qrstuvwxyzQ\x1b[K"},
				{"\x15", "\r$ \x1b[K"},
				{"xyz", "xyz"},
				{"\x1b[200~abcdef\x1b[201~", "\x1b[7mabcdef\x1b[27m"},
				{"\x01", "\b\b\b\b\b\babcdef\r\x1b[C\x1b[C"},
				{"\x05", "\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C"},
			},
		},
		{
			name:  "a list of completions",
			files: []string{"alpha", "alps", "alpine", "beta"},
			start: "\x1b[?2004h$ ",
			steps: []rowStep{
				{"echo xxxxxxxxxxxx f/al", "\r<xxxxxx f/al"},
				{"\t", "\ap"},
				{"\t", "\a"},
				{"\t", "\r\nalpha   alps\r\nalpine  \r\n<xxxxx f/alp"},
				{"\x02\x02\x02\x02", "\b\b\b\b"},
				{"\x0c", "\x1b[H\x1b[2J<xxxxxxxxx f/alp\b\b\b\b"},
			},
		},
		{
			name:    "the question before a list",
			inputrc: []string{"set completion-query-items 2"},
			files:   []string{"alpha", "alps", "alpine", "beta"},
			start:   "\x1b[?2004h$ ",
			steps: []rowStep{
				{"echo xxxxxxxxxxxx f/", "\r<xxxxxxxx f/"},
				{"\t", "\a"},
				{"\t", "\r\nDisplay all 4 possibilities? (y or n)"},
				{"y", "\r\nalpha   alps\r\nalpine  beta\r\n<xxxxxxxx f/"},
				{"\t", "\r\nDisplay all 4 possibilities? (y or n)"},
				{"\t", "\a"},
				{"n", "\r\n<xxxxxxxx f/"},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			runRowCase(t, tc)
		})
	}
}

// TestARowIsDrawnAgainOnAResize checks what rline writes when the terminal
// changes width, on a dumb terminal and with horizontal-scroll-mode (D126).
// bash 5.3.20 wiped the row, with spaces on a dumb terminal and with ESC [ K
// otherwise, and wrote it again from the left edge at the new width, with
// the margin worked out from the left edge of the line. The runs were as for
// TestDumbTerminalDrawsAsBash and TestHorizontalScrollModeDrawsAsBash, on
// 2026-12-02, and the kernel sent bash SIGWINCH for each resize.
//
// The cases with a change of the rows were run on 2026-12-06 in the same way,
// with a terminal of 20 columns and 24 rows. bash wrote the same bytes for a
// change of the rows alone as for a change of the width (backlog item 146).
//
// After a resize, bash with horizontal-scroll-mode used every column of the
// terminal for the row, where it used one column less before. rline keeps
// the row one column narrower than the terminal, as bash does on a dumb
// terminal, as the maintainer chose on 2026-12-01 (D132). So from the second
// resize on, the wants of horizontal-scroll-mode are the rows that bash drew
// on the dumb terminal at the same widths, written with ESC [ K and ESC [ C,
// and not what bash wrote.
func TestARowIsDrawnAgainOnAResize(t *testing.T) {
	t.Parallel()
	for _, tc := range []rowCase{
		{
			name:    "on a dumb terminal",
			width:   40,
			start:   "$ ",
			dumb:    true,
			resizes: map[int]int{1: 20, 3: 30, 5: 20, 7: 12},
			steps: []rowStep{
				{"abcdefghijklmnopqrstuvwxyz", "abcdefghijklmnopqrstuvwxyz"},
				{"", "\r                   \r<pqrstuvwxyz"},
				{"x", "x"},
				{"", "\r                             \r<klmnopqrstuvwxyzx"},
				{"\x01", "\r$ abcdefghijklmnopqrstuvwxyzx\r\r$ "},
				{"", "\r                   \r$ abcdefghijklmnop>\r\r$ "},
				{"\x05", "\r<qrstuvwxyzx       \b\b\b\b\b\b\b"},
				{"", "\r           \r<wxyzx"},
			},
		},
		{
			name:    "with horizontal-scroll-mode",
			width:   40,
			start:   "\x1b[?2004h$ ",
			resizes: map[int]int{1: 20, 3: 30, 5: 20, 7: 12},
			steps: []rowStep{
				{"abcdefghijklmnopqrstuvwxyz", "abcdefghijklmnopqrstuvwxyz"},
				{"", "\r\x1b[K\r<pqrstuvwxyz"},
				{"x", "x"},
				// bash wrote <ijklmnopqrstuvwxyzx here, in a row of 30.
				{"", "\r\x1b[K\r<klmnopqrstuvwxyzx"},
				{"\x01", "\r$ abcdefghijklmnopqrstuvwxyzx\r\x1b[C\x1b[C"},
				// bash wrote $ abcdefghijklmnopq> here, in a row of 20.
				{"", "\r\x1b[K\r$ abcdefghijklmnop>\r\x1b[C\x1b[C"},
				{"\x05", "\r<qrstuvwxyzx\x1b[K"},
				// bash wrote <uvwxyzx here, in a row of 12.
				{"", "\r\x1b[K\r<wxyzx"},
			},
		},
		{
			// A change of the rows alone draws the row again with the
			// bytes of a change of the width (backlog item 146).
			name:    "on a dumb terminal, a change of the rows",
			start:   "$ ",
			dumb:    true,
			heights: map[int]int{1: 10, 3: 5},
			steps: []rowStep{
				{"abcdefghijklmnopqrstuvwxyz", "\r<pqrstuvwxyz"},
				{"", "\r                   \r<pqrstuvwxyz"},
				{"\x01", "\r$ abcdefghijklmnop>\r\r$ "},
				{"", "\r                   \r$ abcdefghijklmnop>\r\r$ "},
			},
		},
		{
			name:    "with horizontal-scroll-mode, a change of the rows",
			start:   "\x1b[?2004h$ ",
			heights: map[int]int{1: 10, 3: 5},
			steps: []rowStep{
				{"abcdefghijklmnopqrstuvwxyz", "\r<pqrstuvwxyz"},
				{"", "\r\x1b[K\r<pqrstuvwxyz"},
				// bash wrote $ abcdefghijklmnopq> here, in a row of 20.
				{"\x01", "\r$ abcdefghijklmnop>\r\x1b[C\x1b[C"},
				// bash wrote $ abcdefghijklmnopq> here too.
				{"", "\r\x1b[K\r$ abcdefghijklmnop>\r\x1b[C\x1b[C"},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			runRowCase(t, tc)
		})
	}
}

// metaInputrc holds the lines of /etc/inputrc that set the four meta
// variables, so that a byte above 0x7f goes into the line and out to the
// terminal as it is in the C locale (D112).
var metaInputrc = []string{"set meta-flag on", "set input-meta on", "set convert-meta off", "set output-meta on"}

// TestHorizontalScrollModeWritesTheRowToMoveRight checks the row of
// horizontal-scroll-mode in a locale of single bytes, on a screen that reads
// UTF-8 (D138). Each case is what bash 5.3.20 wrote, run as
// bash --norc --noprofile -i under a pseudo-terminal on Linux amd64 on
// 2026-12-03, with TERM=xterm, LC_ALL=C, a terminal of 20 columns, an inputrc
// file with the lines of the case and horizontal-scroll-mode on, and the PS1
// of the case. bash moved right by writing the columns again, also in ASCII
// and with output-meta off. The screen shows the two bytes of é in one
// column, so the cursor stays on the text where rline counted two columns
// and moved right with ESC [ C.
//
// bash moves left with a backspace for each byte, and a backspace over é
// takes the cursor one column too far left on such a screen. The next move
// right writes the bytes from there, over the text. rline writes the same
// bytes, and the screen shows what bash's showed.
func TestHorizontalScrollModeWritesTheRowToMoveRight(t *testing.T) {
	t.Parallel()
	const cafe = "caf\xc3\xa9> "
	for _, tc := range []rowCase{
		{
			// The keys of backlog item 150 and of the uitest session
			// c-locale-meta.
			name:    "after é",
			cLocale: true,
			inputrc: metaInputrc,
			start:   "\x1b[?2004h$ ",
			steps: []rowStep{
				{"c", "c"},
				{"a", "a"},
				{"f", "f"},
				{"\xc3\xa9", "\xc3\xa9"},
				{" ok", " ok"},
				{"\x1bb", "\b\b"},
				{"\x1bb", "\r$ "},
				{"\x05", "caf\xc3\xa9 ok"},
				{"\x02", "\b"},
				{"\x02", "\b"},
				{"\x02", "\b"},
				{"\x02", "\b"},
				{"\x02", "\b"},
				{"\x06", "\xc3"},
				{"\x06", "\xa9"},
				{"\x06", " "},
				{"\x01", "\r$ "},
				{"\x06\x06\x06\x06", "caf\xc3"},
			},
		},
		{
			name:    "ASCII with output-meta off",
			cLocale: true,
			start:   "\x1b[?2004h$ ",
			steps: []rowStep{
				{"cafe ok", "cafe ok"},
				{"\x1bb", "\b\b"},
				{"\x1bb", "\r$ "},
				{"\x05", "cafe ok"},
				{"\x01", "\r$ "},
				{"\x06", "c"},
				{"\x06\x06\x06", "afe"},
			},
		},
		{
			name:    "a prompt with é",
			cLocale: true,
			inputrc: metaInputrc,
			prompt:  cafe,
			start:   "\x1b[?2004h" + cafe,
			steps: []rowStep{
				{"ab", "ab"},
				{"\x02", "\b"},
				{"\x02", "\b"},
				{"\x06", "a"},
				{"\x01", "\b"},
				{"\x05", "ab"},
				{"\x1bb", "\b\b"},
				{"cd", "\x1b[2@cd"},
				{"\x01", "\b\b"},
				{"\x06", "c"},
			},
		},
		{
			// A carriage return and the prompt written again take the
			// cursor to the start of the text.
			name:    "back past a prompt with é",
			cLocale: true,
			inputrc: metaInputrc,
			prompt:  cafe,
			start:   "\x1b[?2004h" + cafe,
			steps: []rowStep{
				{"0123456789", "0123456789"},
				{"\x01", "\r" + cafe},
				{"\x05", "0123456789"},
			},
		},
		{
			// bash counts a column for each byte of the prompt, so the row
			// scrolls one key sooner than the screen needs, and the > is
			// one column short of the end of the row.
			name:    "a prompt with é in a row that scrolls",
			cLocale: true,
			inputrc: metaInputrc,
			prompt:  cafe,
			start:   "\x1b[?2004h" + cafe,
			steps: []rowStep{
				{"abcdefghij", "abcdefghij"},
				{"k", "\r\x1b[5P<abcdefghijk\x1b[K"},
				{"lmnop", "lmnop"},
				{"q", "\r<ghijklmnopq\x1b[K"},
				{"rstuv", "rstuv"},
				{"w", "\r<mnopqrstuvw\x1b[K"},
				{"xyz", "xyz"},
				{"\x01", "\r" + cafe + "abcdefghijk>\r" + cafe},
				{"\x05", "\r<pqrstuvwxyz\x1b[K"},
				{"\x02", "\b"},
				{"\x1bb", "\r" + cafe + "abcdefghijk>\r" + cafe},
				{"\x01", ""},
				{"\x06", "a"},
				{"\x1bf", "\r<pqrstuvwxyz\x1b[K"},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			runRowCase(t, tc)
		})
	}
}

// TestHorizontalScrollModeEndsLinesAsBash checks where the cursor is when a
// line ends with horizontal-scroll-mode on (D126). bash 5.3.20 wrote the
// newline after Enter, and ^C after Ctrl-C, where the cursor was, and left
// the row as it was. The runs were as for TestHorizontalScrollModeDrawsAsBash.
// The wants are the screens that bash's bytes show, up to the newline.
func TestHorizontalScrollModeEndsLinesAsBash(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		steps []string
		bash  string
	}{
		{
			name:  "Enter in the middle of the row",
			steps: []string{"select a,", "\x16\n", "b from t", "\x01", strings.Repeat("\x06", 9), "\r"},
			bash: "$ select a,^J\r<,^Jb from t\x1b[K\r$ select a,^Jb fro>\r\x1b[C\x1b[C" +
				strings.Repeat("\x1b[C", 9) + "\r\n",
		},
		{
			name:  "Ctrl-C in the middle of the row",
			steps: []string{"abcdefghijklmnopqrstuvwxyz", "\x02\x02\x02", "\x03"},
			bash:  "$ \r<pqrstuvwxyz\b\b\b^C\r\r\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ev, sink := feedEnv(t, "", feedOpts{Inputrc: []string{"set horizontal-scroll-mode on"}})
			ev.term.sz = fixedSize{cols: 20, rows: 24}
			ev.term.updateDim()
			ev.promptMarker = ""
			steps := make([]rowStep, len(tc.steps))
			for i, s := range tc.steps {
				steps[i].keys = s
			}
			ev.keys = newDecoder(newStepKeys(steps, func() int { return 0 }))
			_, _, _ = ev.readLine("$ ")
			ev.term.flush()
			noPaste := strings.NewReplacer("\x1b[?2004h", "", "\x1b[?2004l", "").Replace
			rows, row, col := screenSized(onlcr(noPaste(sink.String())), 20, 0, false)
			wantRows, wantRow, wantCol := screenSized(tc.bash, 20, 0, false)
			if !slices.Equal(rows, wantRows) || row != wantRow || col != wantCol {
				t.Errorf("the screen shows\n%q\nwith the cursor at %d,%d, bash showed\n%q\nat %d,%d\nrline wrote %q",
					rows, row, col, wantRows, wantRow, wantCol, sink.String())
			}
		})
	}
}

// TestOneRowContinuesLinesAsBash checks the row after a newline that Enter
// put in because the function of WithContinue said that the line goes on,
// on a dumb terminal and with horizontal-scroll-mode on (D139). Each case is
// what bash 5.3.20 wrote on 2026-12-03, run as for
// TestHorizontalScrollModeDrawsAsBash with PS1='$ ' and PS2='> ', or with
// TERM=dumb and no inputrc file. bash finishes the line at Enter and reads
// the next one after PS2 in a row of its own.
func TestOneRowContinuesLinesAsBash(t *testing.T) {
	t.Parallel()
	const (
		// bash finished the line and started the next one, and turned
		// bracketed paste off and on between them, with a carriage return.
		// rline goes on with the same line, and writes the newline and the
		// prompt only.
		pasteSteps = "bash turned bracketed paste off and on between two lines"
	)
	for _, tc := range []rowCase{
		{
			name:       "with horizontal-scroll-mode",
			cont:       true,
			start:      "\x1b[?2004h$ ",
			screenOnly: map[int]string{1: pasteSteps, 8: pasteSteps},
			steps: []rowStep{
				{"if true", "if true"},
				{"\r", "\r\n\x1b[?2004l\r\x1b[?2004h> "},
				{"abcdefghijklmnopqrstuvwxyz", "\r<pqrstuvwxyz"},
				{strings.Repeat("\x02", 12), strings.Repeat("\b", 11) + "\r> abcdefghijklmnop>\r" +
					strings.Repeat("\x1b[C", 16)},
				{"\x05", "\r<pqrstuvwxyz\x1b[K"},
				{"\x02", "\b"},
				{"\x7f", "\b\x1b[1Pz\x1b[K\b"},
				{"\x05", "\x1b[C"},
				{"\r", "\r\n\x1b[?2004l\r\x1b[?2004h> "},
				{"a\x16\nb", "a^Jb"},
				{"\x0c", "\x1b[H\x1b[2J> a^Jb"},
			},
		},
		{
			name:  "on a dumb terminal",
			dumb:  true,
			cont:  true,
			start: "$ ",
			steps: []rowStep{
				{"if true", "if true"},
				{"\r", "\r\n> "},
				{"abcdefghijklmnopqrstuvwxyz", "\r<pqrstuvwxyz"},
				{strings.Repeat("\x02", 12), strings.Repeat("\b", 11) + "\r> abcdefghijklmnop>\b\b\b"},
				{"\x05", "\r<pqrstuvwxyz       " + strings.Repeat("\b", 7)},
				{"\x02", "\b"},
				{"\x7f", "\bz \b\b"},
				{"\x05", "\r<pqrstuvwxz"},
				{"\r", "\r\n> "},
				{"a\x16\nb", "a^Jb"},
				{"\x0c", "\r\n> a^Jb"},
			},
		},
		{
			// The backslash stays in the row that ends, as bash leaves it
			// there (D146).
			name:       "a line continuation character, with horizontal-scroll-mode",
			cont:       true,
			start:      "\x1b[?2004h$ ",
			screenOnly: map[int]string{1: pasteSteps},
			steps: []rowStep{
				{`echo a\`, `echo a\`},
				{"\r", "\r\n\x1b[?2004l\r\x1b[?2004h> "},
				{"b", "b"},
			},
		},
		{
			name:  "a line continuation character, on a dumb terminal",
			dumb:  true,
			cont:  true,
			start: "$ ",
			steps: []rowStep{
				{`echo a\`, `echo a\`},
				{"\r", "\r\n> "},
				{"b", "b"},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			runRowCase(t, tc)
		})
	}
}

// stepPair is a step of keys, and what bash wrote for it on a dumb terminal
// and with horizontal-scroll-mode.
type stepPair struct {
	keys, dumb, hscroll string
}

// same is a step for which bash wrote the same bytes in both ways.
func same(keys, wrote string) stepPair { return stepPair{keys, wrote, wrote} }

// TestKeysStopAtTheNewlineAsBash checks the keys in the row after a newline
// that Enter put in because the function of WithContinue said that the line
// goes on, on a dumb terminal and with horizontal-scroll-mode on (D143). Each
// case is what bash 5.3.20 wrote on 2026-12-03, run as for
// TestOneRowContinuesLinesAsBash, on a terminal 20 columns wide. bash
// finishes the line at Enter, and reads the next line after PS2. No key goes
// back before the newline: a key that moves or deletes back rings the bell
// at the start of the row, or does nothing, as at the start of a line. Undo
// and revert-line find nothing to take back, the kill ring stays, and the
// history keys and the search change the row only. In vi mode the row starts
// in insert mode, and overwrite mode is off in it.
//
// The history of the case with the history keys holds two lines, which bash
// read before the case. bash also put "if true" in its history when it read
// that line, so that previous-history in the row finds it first. rline keeps
// only finished lines in the history, so the case does not use
// previous-history, and the search looks for text that "if true" does not
// hold.
func TestKeysStopAtTheNewlineAsBash(t *testing.T) {
	t.Parallel()
	enter := stepPair{"\r", "\r\n> ", "\r\n\x1b[?2004l\r\x1b[?2004h> "}
	for _, tc := range []struct {
		name    string
		inputrc []string
		history []string
		files   []string
		steps   []stepPair
		// screenOnly are the steps whose bytes are not compared, only the
		// screen, and why.
		screenOnly map[int]string
	}{
		{
			name: "moves and kills at the start of the row",
			steps: []stepPair{
				same("if true", "if true"),
				enter,
				same(kCtrlB, "\a"),
				same(kLeft, "\a"),
				same(kBackspace, "\a"),
				same(kCtrlA, ""),
				same(kHome, ""),
				same("\x1bb", ""),
				same("\x17", "\a"),
				same("\x1b\x7f", ""),
				same("\x15", "\a"),
				same("\x18\x7f", "\a"),
				same("\x14", "\a"),
				same("\x1bt", "\a"),
				same("ab", "ab"),
				same(kCtrlA, "\b\b"),
				same(kCtrlB, "\a"),
				same(kBackspace, "\a"),
				same("\x1bb", ""),
				same("\x17", "\a"),
				same("\x15", "\a"),
				same("\x14", "\a"),
			},
		},
		{
			name: "undo and a yank",
			steps: []stepPair{
				same("if true foo", "if true foo"),
				{"\x17", "\b\b\b   \b\b\b", "\b\b\b\x1b[K"},
				enter,
				same("\x1f", "\a"),
				same("\x1br", "\a"),
				same("\x19", "foo"),
				{"\x1f", "\b\b\b   \b\b\b", "\b\b\b\x1b[K"},
				same("\x1f", "\a"),
				same("ab", "ab"),
				{"\x1br", "\b\b  \b\b", "\b\b\x1b[K"},
				same("\x1br", "\a"),
			},
		},
		{
			name:    "the history and a search",
			history: []string{"echo one", "echo two"},
			steps: []stepPair{
				same("if true", "if true"),
				enter,
				same("ab", "ab"),
				same("\x1b<", "\b\becho one"),
				same("\x0e", "\b\b\btwo"),
				{"\x12", "\r<': echo two", "\r\x1b[2@<':" + strings.Repeat("\x1b[C", 9)},
				{"o", "\r\r<o': echo two\b", "\r\x1b[Co': echo tw\x1b[7mo\x1b[27m\b"},
				{"n", "\r\r<on': echo one\b\b\b", "\r\x1b[C\x1b[Cn': echo \x1b[7mon\x1b[27me\b\b\b"},
				{"\x07", "\r> echo two    \b\b\b\b", "\r\x1b[4P> echo two\x1b[K"},
				{"\x1b>", "\r\r> ab      \r\r> ab", "\r\x1b[C\x1b[Cab\x1b[K"},
			},
		},
		{
			name:  "completion",
			files: []string{"alpha.txt", "alpine", "pine.txt"},
			steps: []stepPair{
				same("if true", "if true"),
				enter,
				same("cat f/al", "cat f/al"),
				same("\t", "\ap"),
				same("\t", "\a"),
				same("\t", "\r\nalpha.txt\r\nalpine\r\n> cat f/alp"),
				{"\x15", "\r\r>          \r\r> ", "\r\x1b[C\x1b[C\x1b[K"},
				same("cat f/p", "cat f/p"),
				same("\t", "ine.txt "),
			},
		},
		{
			// The keys of the last step came at once, and the row is drawn
			// before each Tab (D147).
			name:  "a list typed ahead",
			files: []string{"alpha.txt", "alpine", "pine.txt"},
			steps: []stepPair{
				same("if true", "if true"),
				enter,
				same("cat f/al\t\t\t", "cat f/al\ap\a\r\nalpha.txt\r\nalpine\r\n> cat f/alp"),
			},
		},
		{
			// After Esc, bash waits for the rest of a key sequence for
			// keyseq-timeout, 500 ms. The next step came 400 ms after
			// Esc, and bash wrote what Esc did with it. rline does the
			// same, because the pause ends its wait when it reads the
			// next step (D98).
			name:    "vi mode",
			inputrc: []string{"set editing-mode vi"},
			steps: []stepPair{
				same("if true", "if true"),
				enter,
				same("ab", "ab"),
				same("\x1b", ""),
				same("0", "\b\b"),
				same("h", "\a"),
				same("b", "\a"),
				same("B", "\a"),
				same(kBackspace, "\a"),
				{"x", "b \b\b", "\x1b[1Pb\x1b[K\b"},
			},
		},
		{
			name:    "overwrite mode",
			inputrc: []string{`"\C-o": overwrite-mode`},
			steps: []stepPair{
				same("if true", "if true"),
				same("\x0f", ""),
				enter,
				same("ab", "ab"),
				same(kCtrlA, "\b\b"),
				{"c", "cab\b\b", "\x1b[1@c"},
			},
		},
	} {
		runStepPairs(t, rowCase{name: tc.name, inputrc: tc.inputrc, files: tc.files, history: tc.history, screenOnly: tc.screenOnly}, tc.steps)
	}
}

// runStepPairs runs the steps on a dumb terminal and with
// horizontal-scroll-mode on, each as runRowCase runs a case, with the
// function of WithContinue and PS1='$ '. tc gives the name, the inputrc
// lines, the files, the history and the steps whose bytes are not compared.
// A step where bash turned bracketed paste off and on between two lines
// compares only the screen.
func runStepPairs(t *testing.T, tc rowCase, steps []stepPair) {
	t.Helper()
	// bash finished the line and started the next one, and turned
	// bracketed paste off and on between them, with a carriage return. rline
	// goes on with the same line, and writes the newline and the prompt only.
	const pasteSteps = "bash turned bracketed paste off and on between two lines"
	for _, dumb := range []bool{true, false} {
		rc := rowCase{
			name:    tc.name + ", with horizontal-scroll-mode",
			inputrc: tc.inputrc,
			files:   tc.files,
			dumb:    dumb,
			cont:    true,
			history: tc.history,
			start:   "\x1b[?2004h$ ",
		}
		if dumb {
			rc.name, rc.start = tc.name+", on a dumb terminal", "$ "
		}
		rc.screenOnly = maps.Clone(tc.screenOnly)
		for i, s := range steps {
			wrote := s.hscroll
			if dumb {
				wrote = s.dumb
			}
			rc.steps = append(rc.steps, rowStep{s.keys, wrote})
			if !dumb && strings.Contains(s.hscroll, "\x1b[?2004l") {
				if rc.screenOnly == nil {
					rc.screenOnly = map[int]string{}
				}
				rc.screenOnly[i] = pasteSteps
			}
		}
		t.Run(rc.name, func(t *testing.T) {
			t.Parallel()
			runRowCase(t, rc)
		})
	}
}

// TestASearchPromptGoesAfterThePromptInOneRow checks where the prompt of a
// non-incremental search goes in one row, on a dumb terminal and with
// horizontal-scroll-mode on (backlog item 161). Each case is what bash
// 5.3.20 wrote, run as bash --norc --noprofile -i under a pseudo-terminal on
// Linux amd64 on 2026-12-06, with LANG=C.UTF-8, PS1='$ ', PS2='> ' and a
// terminal of 20 columns. TERM was dumb with INPUTRC=/dev/null, or xterm with
// an inputrc file that held set horizontal-scroll-mode on. The history held
// echo one and echo two. The keys of each step were sent in one write.
//
// bash wrote the : of M-p after PS1 on the first line, and after PS2 on the
// line after a newline, in place of the text of the line. When the search
// ended, it drew the line again after the prompt.
//
// On a dumb terminal, bash put the cursor at the start of the line that the
// search found, where it put it at the start of the text found with
// horizontal-scroll-mode, which shows the active region. readline turns
// enable-active-region off on a dumb terminal, and rline does the same
// (backlog item 196). The X after Enter shows where the cursor was.
func TestASearchPromptGoesAfterThePromptInOneRow(t *testing.T) {
	t.Parallel()
	enter := stepPair{"\r", "\r\n> ", "\r\n\x1b[?2004l\r\x1b[?2004h> "}
	search := stepPair{"\x1bp", "\b\b: \b", "\b\b\x1b[1P:\x1b[K"}
	history := []string{"echo one", "echo two"}
	for _, tc := range []struct {
		name  string
		steps []stepPair
	}{
		{
			name: "the first line",
			steps: []stepPair{
				same("ab", "ab"),
				search,
				same("tw", "tw"),
				{"\x07", "\a\b\b\bab \b", "\a\b\b\b\x1b[1Pab\x1b[K"},
				search,
				same("t", "t"),
				{"\x7f", "\b \b", "\b\x1b[K"},
				same("\x7f", "\bab"),
			},
		},
		{
			name: "the line after a newline",
			steps: []stepPair{
				same("if true", "if true"),
				enter,
				same("ab", "ab"),
				search,
				same("tw", "tw"),
				{"\x07", "\a\b\b\bab \b", "\a\b\b\b\x1b[1Pab\x1b[K"},
				search,
				same("t", "t"),
				{"\x7f", "\b \b", "\b\x1b[K"},
				same("\x7f", "\bab"),
			},
		},
	} {
		runStepPairs(t, rowCase{name: tc.name, history: history}, tc.steps)
	}
	// With horizontal-scroll-mode, Enter ends the search with the cursor at
	// the start of the text found, which is the active region. On a dumb
	// terminal it ends the search with the cursor at the start of the line.
	found := "\b\b\becho \x1b[7mtw\x1b[27mo\b\b\b"
	for _, tc := range []rowCase{
		{
			name:    "Enter on the first line, on a dumb terminal",
			history: history,
			dumb:    true,
			start:   "$ ",
			steps: []rowStep{
				{"ab", "ab"}, {"\x1bp", search.dumb}, {"tw", "tw"},
				{"\r", "\b\b\becho two\r\r$ "}, {"X", "Xecho two\r\r$ X"},
			},
		},
		{
			name:    "Enter on the line after a newline, on a dumb terminal",
			history: history,
			dumb:    true,
			cont:    true,
			start:   "$ ",
			steps: []rowStep{
				{"if true", "if true"}, {"\r", enter.dumb}, {"ab", "ab"},
				{"\x1bp", search.dumb}, {"tw", "tw"},
				{"\r", "\b\b\becho two\r\r> "}, {"X", "Xecho two\r\r> X"},
			},
		},
		{
			name:    "Enter on the first line",
			history: history,
			start:   "\x1b[?2004h$ ",
			steps:   []rowStep{{"ab", "ab"}, {"\x1bp", search.hscroll}, {"tw", "tw"}, {"\r", found}},
		},
		{
			name:    "Enter on the line after a newline",
			history: history,
			cont:    true,
			start:   "\x1b[?2004h$ ",
			steps: []rowStep{
				{"if true", "if true"}, {"\r", enter.hscroll}, {"ab", "ab"},
				{"\x1bp", search.hscroll}, {"tw", "tw"}, {"\r", found},
			},
			screenOnly: map[int]string{1: "bash turned bracketed paste off and on between two lines"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			runRowCase(t, tc)
		})
	}
}

// TestTheRowIsTheLineAfterANewline checks what the program sees and gets
// back in one row after a newline that Enter put in because the line goes on
// (D143), and that a terminal that draws rows does as before.
//
// In one row, the keys edit the row after the newline only, as bash reads
// the line after PS2 on its own. bash 5.3.20 showed on 2026-12-03 that
// completion there sees that line only: after echo "x and Enter, al
// completed as a word with no quote, and that bind -x saw only that line in
// READLINE_LINE. So the completer and a Command see the row. The history
// keys change the row, and undo finds nothing before it. Ctrl-D on an empty
// row ends the input, as readline gave bash the end of the input there, and
// bash wrote nothing for it on a dumb terminal. ReadLine returns every row
// as one text, as D139 says.
//
// On a terminal that draws rows, the rows are one line for the keys (D46),
// and each want is what rline did before D143.
func TestTheRowIsTheLineAfterANewline(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		keys    string
		history []string
		// text and ok are what ReadLine returns in one row, and rows and
		// rowsOK on a terminal that draws rows.
		text, rows   string
		ok, rowsOK   bool
		seen, rowsAt string
	}{
		{
			name: "the completer",
			keys: "if true" + kEnter + "ab" + kTab + kEnter + "fi" + kEnter,
			text: "if true\nab\nfi", ok: true, seen: "ab|ab",
			rows: "if true\nab\nfi", rowsOK: true, rowsAt: "if true\nab|if true\nab",
		},
		{
			name: "a command of the program",
			keys: "if true" + kEnter + "ab\x18r" + kEnter + "fi" + kEnter,
			text: "if true\nab\nfi", ok: true, seen: "ab|2",
			rows: "if true\nab\nfi", rowsOK: true, rowsAt: "if true\nab|10",
		},
		{
			name:    "the history",
			keys:    "if true" + kEnter + "ab" + kUp + kEnter + "fi" + kEnter,
			history: []string{"echo one", "echo two"},
			text:    "if true\necho two\nfi", ok: true,
			rows: "echo two", rowsOK: true,
		},
		{
			// The history holds only finished lines, so M-. takes the last
			// word of the newest one, where bash takes true from the line
			// before the newline (D148).
			name:    "the last word of the history",
			keys:    "if true" + kEnter + "\x1b." + kEnter + "fi" + kEnter,
			history: []string{"echo one", "echo two"},
			text:    "if true\ntwo\nfi", ok: true,
			rows: "if true\ntwo\nfi", rowsOK: true,
		},
		{
			// A search finds the newest finished line, where bash finds the
			// line before the newline (D148). On a terminal that draws
			// rows, the search finds the t of true in the line first, as
			// readline searches the line before the history.
			name:    "a search of the history",
			keys:    "if true" + kEnter + "\x12t" + kCtrlE + kEnter + "fi" + kEnter,
			history: []string{"echo one", "echo two"},
			text:    "if true\necho two\nfi", ok: true,
			rows: "if true\n\nfi", rowsOK: true,
		},
		{
			name: "undo",
			keys: "if true" + kEnter + kUndo + "fi" + kEnter,
			text: "if true\nfi", ok: true,
			rows: "if truefi", rowsOK: true,
		},
		{
			name: "Ctrl-D on an empty row",
			keys: "if true" + kEnter + kCtrlD + "fi" + kEnter,
			text: "", ok: false,
			rows: "if true\nfi", rowsOK: true,
		},
	} {
		for _, oneRow := range []bool{true, false} {
			name := tc.name + ", on a dumb terminal"
			if !oneRow {
				name = tc.name + ", on a terminal that draws rows"
			}
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				var seen []string
				rec := CompleterFunc(func(c *Completion, prefix string) {
					seen = append(seen, prefix, c.Text())
				})
				opts := feedOpts{Continue: shIncomplete, Completer: rec}
				var ev *env
				var sink *bytes.Buffer
				if oneRow {
					ev, sink = dumbEnv(t, tc.keys, 80, opts)
				} else {
					ev, sink = feedEnv(t, tc.keys, opts)
				}
				ev.promptMarker = "$ "
				ev.cpromptMarker = "> "
				ev.commands = map[string]Command{
					"test-record": CommandFunc(func(l *Line) {
						seen = append(seen, l.Text(), strconv.Itoa(l.Cursor()))
					}),
				}
				ev.keymap = emacsKeymap()
				bindAll(ev.keymap, map[string]inputrc.Bind{"\x18r": {Action: "test-record"}})
				for _, h := range tc.history {
					ev.history.add(h)
				}
				text, ok, err := ev.readLine("")
				want, wantOK, wantSeen := tc.text, tc.ok, tc.seen
				if !oneRow {
					want, wantOK, wantSeen = tc.rows, tc.rowsOK, tc.rowsAt
				}
				if err != nil || text != want || ok != wantOK {
					t.Errorf("ReadLine returned %q, %v, %v, want %q, %v", text, ok, err, want, wantOK)
				}
				if got := strings.Join(seen, "|"); got != wantSeen {
					t.Errorf("the program saw %q, want %q", got, wantSeen)
				}
				if oneRow && !ok {
					// bash wrote nothing after the prompt of the row.
					if got, bash := onlcr(sink.String()), "$ if true\r\n> "; got != bash {
						t.Errorf("rline wrote %q, bash wrote %q", got, bash)
					}
				}
			})
		}
	}
}

// TestViCommandModePutsTheNewlineAtTheEnd checks where Enter puts the newline
// of a line that goes on (D162). In vi command mode the cursor is on a
// character, and the newline goes at the end of the line, so that no word is
// split, as the maintainer decided on 2026-12-06. In emacs mode and in vi
// insert mode it goes at the cursor, as D139 says. Each want is what the
// decision says, on a terminal that draws rows and in one row, with the
// function of WithContinue and with the line continuation character of the
// rule that applies without one (D146).
//
// After the newline the line is in vi insert mode, as bash 5.3.20 started
// the next line in insert mode, in one row as D143 says and on a terminal
// that draws rows too.
func TestViCommandModePutsTheNewlineAtTheEnd(t *testing.T) {
	t.Parallel()
	vi := []string{"set editing-mode vi", "set keyseq-timeout 0"}
	for _, tc := range []struct {
		name    string
		inputrc []string
		// cont gives shIncomplete as the function of WithContinue.
		cont       bool
		keys, want string
	}{
		{
			name: "vi command mode", inputrc: vi, cont: true,
			keys: "if true" + kEsc + "b" + kEnter + "fi" + kEnter,
			want: "if true\nfi",
		},
		{
			name: "vi command mode at the start of the line", inputrc: vi, cont: true,
			keys: "if true" + kEsc + "0" + kEnter + "fi" + kEnter,
			want: "if true\nfi",
		},
		{
			// The function sees the backslash, and the text keeps it.
			name: "vi command mode on a backslash", inputrc: vi, cont: true,
			keys: "echo a\\" + kEsc + kEnter + "b" + kEnter,
			want: "echo a\\\nb",
		},
		{
			// The cursor is on the backslash, and the rule still puts the
			// newline in its place, because the newline goes at the end.
			name: "vi command mode on a backslash with no continue function", inputrc: vi,
			keys: "echo a\\" + kEsc + kEnter + "b" + kEnter,
			want: "echo a\nb",
		},
		{
			// A line that does not go on is finished, and the cursor in
			// it does not move.
			name: "vi command mode on a line that is finished", inputrc: vi, cont: true,
			keys: "echo a" + kEsc + "0" + kEnter,
			want: "echo a",
		},
		{
			name: "vi insert mode", inputrc: []string{"set editing-mode vi"}, cont: true,
			keys: "if true" + kLeft + kEnter + kEnd + " fi" + kEnter,
			want: "if tru\ne fi",
		},
		{
			name: "emacs mode", cont: true,
			keys: "if true" + kCtrlB + kEnter + kCtrlE + " fi" + kEnter,
			want: "if tru\ne fi",
		},
	} {
		for _, oneRow := range []bool{true, false} {
			name := tc.name + ", in one row"
			if !oneRow {
				name = tc.name + ", in rows"
			}
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				opts := feedOpts{Inputrc: tc.inputrc}
				if tc.cont {
					opts.Continue = shIncomplete
				}
				var ev *env
				if oneRow {
					ev, _ = dumbEnv(t, tc.keys, 80, opts)
				} else {
					ev, _ = feedEnv(t, tc.keys, opts)
				}
				text, ok, err := ev.readLine("")
				if err != nil || text != tc.want || !ok {
					t.Errorf("ReadLine returned %q, %v, %v, want %q, true", text, ok, err, tc.want)
				}
			})
		}
	}
	// In one row the screen is what bash showed, because bash finished the
	// whole line at Enter, and read the next one in insert mode. bash
	// 5.3.20 wrote these bytes on 2026-12-06, run as for
	// TestKeysStopAtTheNewlineAsBash with set editing-mode vi.
	//
	// bash wrote the newline where the cursor was. rline takes the cursor
	// to the end of the row first, where the newline goes, so Enter
	// compares only the screen.
	const atEnd = "rline moves the cursor to the end of the row before the newline (D162)"
	enter := stepPair{"\r", "\r\n> ", "\r\n\x1b[?2004l\r\x1b[?2004h> "}
	vi = []string{"set editing-mode vi"}
	runStepPairs(t, rowCase{name: "the bytes of bash", inputrc: vi, screenOnly: map[int]string{3: atEnd}}, []stepPair{
		same("if true", "if true"),
		same(kEsc, ""),
		same("b", "\b\b\b\b"),
		enter,
		same("x", "x"),
	})
	runStepPairs(t, rowCase{name: "the bytes of bash on a backslash", inputrc: vi, screenOnly: map[int]string{2: atEnd}}, []stepPair{
		same("echo a\\", "echo a\\"),
		same(kEsc, ""),
		{"\r", "\b" + enter.dumb, "\b" + enter.hscroll},
		same("b", "b"),
	})
}

// TestACompletionStopsAtTheNewline checks isocline's menu and a hint in the
// row after a newline that Enter put in, with horizontal-scroll-mode (D143).
// They ask the completer about the row only, as readline's commands do, and
// a completion that would take away text before the row goes, so that no key
// reaches back before the newline, as in bash.
//
// The completer here offers the word with a c after it, while the word is
// shorter than three bytes, and a completion that takes away more than it
// was given. The second goes, the first is the hint, and Tab or Right puts
// it in. With WithAutoTab the hint and Right go on completing, and find
// nothing more. For w it offers 300 words, more than isocline's menu shows,
// and Page Down asks for all of them.
func TestACompletionStopsAtTheNewline(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		keys string
		opts feedOpts
		// want is the screen, or nil when the test looks only at what the
		// completer saw.
		want *shownScreen
	}{
		{
			name: "isocline's menu and a hint",
			keys: "if true" + kEnter + "ab" + kTab,
			opts: feedOpts{CompletionMenu: true, Hints: true},
			want: &shownScreen{[]string{"$ if true", "> abc"}, 1, 5},
		},
		{
			name: "Right takes the hint",
			keys: "if true" + kEnter + "ab" + kRight,
			opts: feedOpts{Hints: true, AutoTab: true},
			want: &shownScreen{[]string{"$ if true", "> abc"}, 1, 5},
		},
		{
			name: "all the completions of isocline's menu",
			keys: "if true" + kEnter + "w" + kTab + kPageDown,
			opts: feedOpts{CompletionMenu: true},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var seen []string
			tc.opts.Continue = shIncomplete
			tc.opts.Completer = CompleterFunc(func(c *Completion, prefix string) {
				seen = append(seen, prefix, c.Text())
				word := prefix[strings.LastIndexAny(prefix, " \n")+1:]
				switch {
				case word == "w":
					for i := range 300 {
						c.AddCandidate(Candidate{Replacement: fmt.Sprintf("w%03d", i), DeleteBefore: 1})
					}
				case len(word) < 3:
					c.AddCandidate(Candidate{Replacement: word + "c", DeleteBefore: len(word)})
				}
				c.AddCandidate(Candidate{Replacement: "zz", DeleteBefore: len(prefix) + 1})
			})
			got, out := rowScreen(t, 20, tc.keys, tc.opts, nil)
			if w := tc.want; w != nil && (!slices.Equal(got.rows, w.rows) || got.row != w.row || got.col != w.col) {
				t.Errorf("the screen shows\n%q\nwith the cursor at %d,%d, want\n%q\nat %d,%d\nrline wrote %q",
					got.rows, got.row, got.col, w.rows, w.row, w.col, out)
			}
			if len(seen) == 0 {
				t.Fatal("the completer was not asked")
			}
			for _, s := range seen {
				if strings.Contains(s, "\n") {
					t.Errorf("the completer saw %q, which reaches back before the newline", s)
				}
			}
		})
	}
}

// TestARowAfterANewlineThatEnterPutIn checks what bash does not do, for a
// line in one row that goes on (D139). Enter in the middle of the row breaks
// it at the cursor, as WithContinue says. Without WithContinue, a line
// continuation character turns into the newline (D146). Each case runs with
// horizontal-scroll-mode and on a dumb terminal, and the screens are the
// same.
func TestARowAfterANewlineThatEnterPutIn(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		keys string
		cont func(string) bool
		want shownScreen
	}{
		{
			name: "Enter in the middle of the row",
			keys: "if trux" + kCtrlB + kEnter,
			cont: shIncomplete,
			want: shownScreen{[]string{"$ if tru", "> x"}, 1, 2},
		},
		{
			// The line continuation character at the end of the row
			// turns into the newline, and goes from the screen. With
			// WithContinue, it stays, as bash leaves it, and
			// TestDumbTerminalContinuesLinesAsBash holds that.
			name: "a line continuation character",
			keys: "echo a \\" + kEnter + "b",
			want: shownScreen{[]string{"$ echo a", "> b"}, 1, 3},
		},
	} {
		for _, dumb := range []bool{false, true} {
			name := tc.name + ", with horizontal-scroll-mode"
			if dumb {
				name = tc.name + ", on a dumb terminal"
			}
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				got, out := rowScreen(t, 20, tc.keys, feedOpts{Continue: tc.cont}, func(ev *env) {
					if dumb {
						ev.setDumb()
					}
				})
				if !slices.Equal(got.rows, tc.want.rows) || got.row != tc.want.row || got.col != tc.want.col {
					t.Errorf("the screen shows\n%q\nwith the cursor at %d,%d, want\n%q\nat %d,%d\nrline wrote %q",
						got.rows, got.row, got.col, tc.want.rows, tc.want.row, tc.want.col, out)
				}
			})
		}
	}
}

// TestAHintGoesToTheRowAfterTheNewline checks that a hint for the row that
// Enter starts shows in that row, and not at the end of the row that Enter
// ends, with horizontal-scroll-mode (D139).
func TestAHintGoesToTheRowAfterTheNewline(t *testing.T) {
	t.Parallel()
	hintZZ := CompleterFunc(func(c *Completion, _ string) {
		c.AddCandidate(Candidate{Replacement: "zz"})
	})
	// The keys come at once, so that the row is drawn once, with the hint.
	got, out := rowScreen(t, 20, "if true"+kEnter+"x",
		feedOpts{Continue: shIncomplete, Hints: true, Completer: hintZZ, Typeahead: true}, nil)
	want := shownScreen{[]string{"$ if true", "> xzz"}, 1, 3}
	if !slices.Equal(got.rows, want.rows) || got.row != want.row || got.col != want.col {
		t.Errorf("the screen shows\n%q\nwith the cursor at %d,%d, want\n%q\nat %d,%d\nrline wrote %q",
			got.rows, got.row, got.col, want.rows, want.row, want.col, out)
	}
}

// TestABraceGoesFromTheRowThatEnterEnds checks that a brace that brace
// matching highlights is drawn plain when Enter ends its row because the
// line goes on, as D89 draws it plain when the line ends (D139).
func TestABraceGoesFromTheRowThatEnterEnds(t *testing.T) {
	t.Parallel()
	// The style rline-bracematch is ansi-white.
	const brace = "\x1b[97m("
	_, out := rowScreen(t, 20, "if (x)"+kEnter, feedOpts{Continue: shIncomplete},
		func(ev *env) { ev.braceMatching = true })
	at := strings.LastIndex(out, brace)
	nl := strings.LastIndex(out, "\n")
	if at < 0 || nl < at {
		t.Fatalf("rline highlighted no brace before the newline:\n%q", out)
	}
	if !strings.Contains(out[at+len(brace):nl], "(") {
		t.Errorf("the brace stays highlighted on the row that Enter ended:\n%q", out)
	}
}

// rowScreen reads a line with horizontal-scroll-mode on, on a terminal width
// columns wide with the 16 colors of ANSI and rline's styles, and returns
// what the screen shows when keys are read and the line waits for the next
// key, and what rline wrote. setup changes the environment before the line
// starts.
func rowScreen(t *testing.T, width int, keys string, opts feedOpts, setup func(ev *env)) (shownScreen, string) {
	t.Helper()
	ev, sink := feedEnv(t, "", opts)
	// The line of the inputrc file comes after the options, so that the
	// keymaps are built with isocline's menu.
	if err := ev.parseAndBind("set horizontal-scroll-mode on"); err != nil {
		t.Fatal(err)
	}
	ev.term.color = true
	ev.term.palette = ansi.PaletteANSI16
	for _, st := range defaultStyles {
		ev.bb.styleDef(st[0], st[1])
	}
	ev.term.sz = fixedSize{cols: width, rows: 24}
	ev.term.updateDim()
	ev.promptMarker = ""
	if setup != nil {
		setup(ev)
	}
	var out string
	// A pause after the keys lets keys that are typed ahead be drawn.
	src := &snapKeys{feedKeys: &feedKeys{keys: keys, typeahead: opts.Typeahead, pauses: map[int]bool{len(keys): true}}}
	src.snap = func() {
		ev.term.flush()
		out = sink.String()
	}
	isUTF8, cLocale := ev.keys.isUTF8, ev.keys.cLocale
	ev.keys = newDecoder(src)
	ev.keys.isUTF8, ev.keys.cLocale = isUTF8, cLocale
	_, _, _ = ev.editLine("$ ")
	if !src.snapped {
		t.Fatalf("the line ended before the keys %q ran out", keys)
	}
	rows, row, col := screenSized(out, width, 0, false)
	for len(rows) > 0 && rows[len(rows)-1] == "" {
		rows = rows[:len(rows)-1]
	}
	return shownScreen{rows, row, col}, out
}

// setMeta sets the four meta variables of /etc/inputrc, after the options
// built the keymaps.
func setMeta(ev *env) {
	for _, l := range metaInputrc {
		if err := ev.parseAndBind(l); err != nil {
			panic(err)
		}
	}
}

// TestHorizontalScrollModeShowsWhatRlineAdds checks what rline shows with
// horizontal-scroll-mode that bash does not have, as the maintainer chose on
// 2026-12-01 (D126): a hint in the row, in its style, isocline's menu below
// the row, the colors of the highlighter and of brace matching in the row, a
// quoted newline as ^J with no prompt of a row, and no wrap mark. A newline
// that Enter put in because the line goes on starts a row of its own, with the
// prompt of a row (D139).
func TestHorizontalScrollModeShowsWhatRlineAdds(t *testing.T) {
	t.Parallel()
	// The style rline-hint is ansi-darkgray, and rline-bracematch is
	// ansi-white.
	const hint, brace = "\x1b[90m", "\x1b[97m"
	for _, tc := range []struct {
		name string
		// width is the width of the terminal, 20 when it is 0.
		width int
		keys  string
		opts  feedOpts
		setup func(ev *env)
		want  shownScreen
		// has holds what the bytes must hold, and hasNot what they must not.
		has, hasNot []string
	}{
		{
			name: "a hint after the cursor",
			keys: "ls f/b",
			opts: feedOpts{Hints: true, Completer: filesCompleter("alpha", "alps", "beta")},
			want: shownScreen{[]string{"$ ls f/beta"}, 0, 8},
			has:  []string{hint + "eta"},
		},
		{
			name: "a hint that goes past the edge",
			keys: "echo abcdefgh f/b",
			opts: feedOpts{Hints: true, Completer: filesCompleter("betamaxbetamax")},
			want: shownScreen{[]string{"<abcdefgh f/betama>"}, 0, 13},
		},
		{
			name: "a hint taken with Right",
			keys: "ls f/b" + kRight,
			opts: feedOpts{Hints: true, Completer: filesCompleter("alpha", "alps", "beta")},
			want: shownScreen{[]string{"$ ls f/beta"}, 0, 11},
		},
		{
			name: "the menu below the row",
			keys: "echo abcdefghijkl f/alp\t",
			opts: feedOpts{CompletionMenu: true, Completer: filesCompleter("alpha", "alps")},
			want: shownScreen{[]string{"<ghijkl f/alp", " 1 alps", " 2 alpha"}, 0, 13},
		},
		{
			// The file that the menu put in gets its space (D133).
			name: "the menu taken away when it closes",
			keys: "echo abcdefghijkl f/alp\t\x1b[B\r",
			opts: feedOpts{CompletionMenu: true, Completer: filesCompleter("alpha", "alps")},
			want: shownScreen{[]string{"<ghijkl f/alps"}, 0, 15},
		},
		{
			// In the C locale the cursor goes back to the row by writing
			// the row again, so the two bytes of é that the screen shows
			// in one column leave it on the text (D138).
			name:  "the menu below a row with é",
			width: 30,
			keys:  "echo caf\xc3\xa9 f/alp\t",
			opts:  feedOpts{CLocale: true, CompletionMenu: true, Completer: filesCompleter("alpha", "alps")},
			setup: setMeta,
			want:  shownScreen{[]string{"$ echo café f/alp", " 1 alps", " 2 alpha"}, 0, 17},
		},
		{
			name:  "the menu taken away from a row with é",
			width: 30,
			keys:  "echo caf\xc3\xa9 f/alp\t\x1b[B\r",
			opts:  feedOpts{CLocale: true, CompletionMenu: true, Completer: filesCompleter("alpha", "alps")},
			setup: setMeta,
			want:  shownScreen{[]string{"$ echo café f/alps"}, 0, 19},
		},
		{
			name: "the colors of the highlighter",
			keys: "select 1",
			opts: feedOpts{
				Typeahead:   true,
				Highlighter: HighlighterFunc(func(l *LineStyle) { l.Style(0, 6, "ansi-red") }),
			},
			want: shownScreen{[]string{"$ select 1"}, 0, 10},
			// The prompt shows in the style rline-prompt, ansi-green.
			has: []string{"\x1b[32m$ ", "\x1b[91mselect\x1b[39m 1"},
		},
		{
			name: "the colors of the highlighter in a row after a newline",
			keys: "if true" + kEnter + "select 1",
			opts: feedOpts{
				Typeahead: true,
				Continue:  shIncomplete,
				Highlighter: HighlighterFunc(func(l *LineStyle) {
					if i := strings.Index(l.Text(), "select"); i >= 0 {
						l.Style(i, 6, "ansi-red")
					}
				}),
			},
			want: shownScreen{[]string{"$ if true", "> select 1"}, 1, 10},
			has:  []string{"\x1b[91mselect\x1b[39m 1"},
		},
		{
			name:  "brace matching",
			keys:  "f(x)",
			setup: func(ev *env) { ev.braceMatching = true },
			want:  shownScreen{[]string{"$ f(x)"}, 0, 6},
			has:   []string{brace + "("},
		},
		{
			name: "a quoted newline as ^J, with no prompt of a row",
			keys: "select a,\x16\nfrom t",
			opts: feedOpts{Continue: func(string) bool { return true }},
			setup: func(ev *env) {
				ev.rowPrompt = func(string) string {
					panic("the prompt of a row was asked for")
				}
			},
			want: shownScreen{[]string{"<t a,^Jfrom t"}, 0, 13},
		},
		{
			name: "a row that Enter starts, with the prompt of a row",
			keys: "select a," + kEnter + "from t",
			opts: feedOpts{Continue: func(string) bool { return true }},
			setup: func(ev *env) {
				ev.rowPrompt = func(string) string { return "-> " }
			},
			want: shownScreen{[]string{"$ select a,", "-> from t"}, 1, 9},
		},
		{
			name:   "no wrap mark",
			keys:   strings.Repeat("a", 30) + kCtrlA,
			want:   shownScreen{[]string{"$ aaaaaaaaaaaaaaaa>"}, 0, 2},
			hasNot: []string{"\u2190"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			width := tc.width
			if width == 0 {
				width = 20
			}
			got, out := rowScreen(t, width, tc.keys, tc.opts, tc.setup)
			if !slices.Equal(got.rows, tc.want.rows) || got.row != tc.want.row || got.col != tc.want.col {
				t.Errorf("the screen shows\n%q\nwith the cursor at %d,%d, want\n%q\nat %d,%d\nrline wrote %q",
					got.rows, got.row, got.col, tc.want.rows, tc.want.row, tc.want.col, out)
			}
			for _, s := range tc.has {
				if !strings.Contains(out, s) {
					t.Errorf("rline wrote no %q:\n%q", s, out)
				}
			}
			for _, s := range tc.hasNot {
				if strings.Contains(out, s) {
					t.Errorf("rline wrote %q:\n%q", s, out)
				}
			}
		})
	}
}

// TestHorizontalScrollModeCanBeSet checks that horizontal-scroll-mode can be
// set as any variable of readline is: from an inputrc file, from
// WithInputrcLines, with SetVariable and with ParseAndBind, with no notice
// that it is not supported. Variables and dump-variables show it, a line
// drawn with it on is one row, and a line after it is turned off is drawn
// in rows again (D126).
func TestHorizontalScrollModeCanBeSet(t *testing.T) {
	letters := "abcdefghijklmnopqrstuvwxyz"
	for _, tc := range []struct {
		name string
		opts func(rc string) []Option
		set  func(p *Prompt) error
	}{
		{"an inputrc file", func(rc string) []Option { return []Option{WithInputrcFile(rc)} }, nil},
		{"WithInputrcLines", func(string) []Option {
			return []Option{WithInputrcLines([]string{"set horizontal-scroll-mode on"})}
		}, nil},
		{"SetVariable", nil, func(p *Prompt) error { return p.SetVariable("horizontal-scroll-mode", "on") }},
		{"ParseAndBind", nil, func(p *Prompt) error { return p.ParseAndBind("set horizontal-scroll-mode on") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rc := filepath.Join(t.TempDir(), "inputrc")
			if err := os.WriteFile(rc, []byte("set horizontal-scroll-mode on\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			f := newFakeTerminal()
			f.cols = 20
			var opts []Option
			if tc.opts != nil {
				opts = tc.opts(rc)
			}
			p := newHostSession(t, f, opts...)
			if tc.set != nil {
				if err := tc.set(p); err != nil {
					t.Fatal(err)
				}
			}
			if err := p.ParseAndBind(`"\C-xv": dump-variables`); err != nil {
				t.Fatal(err)
			}
			for _, n := range p.Notices() {
				t.Errorf("a notice: %s", n)
			}
			if got := p.Variables()["horizontal-scroll-mode"]; got != "on" {
				t.Errorf("Variables gives horizontal-scroll-mode %q, want on", got)
			}
			line, err := readLineFrom(t, p, f, "\x18v", letters, "\x01", "\r")
			if err != nil || line != letters {
				t.Fatalf("the line is %q, %v, want %q", line, err, letters)
			}
			out := f.output()
			if want := "horizontal-scroll-mode is set to `on'"; !strings.Contains(out, want) {
				t.Errorf("dump-variables did not print %q:\n%q", want, out)
			}
			rows := screenOf(out, 20)
			if got, want := rows[len(rows)-1], "$ > abcdefghijklmn>"; got != want {
				t.Errorf("the row of the line shows %q, want %q\n%q", got, want, out)
			}

			// Off again, the line is drawn in two rows, the second after the
			// marker of a row.
			if err := p.SetVariable("horizontal-scroll-mode", "off"); err != nil {
				t.Fatal(err)
			}
			before := len(out)
			if line, err := readLineFrom(t, p, f, letters, "\r"); err != nil || line != letters {
				t.Fatalf("the line is %q, %v, want %q", line, err, letters)
			}
			out = f.output()[before:]
			rows = screenOf(out, 20)
			if len(rows) < 2 || !strings.HasPrefix(rows[0], "$ > abcdefghijklmn") || rows[1] != "  > opqrstuvwxyz" {
				t.Errorf("with the mode off, the screen shows %q, want the line in two rows\n%q", rows, out)
			}
		})
	}
}

// TestOneRowDrawsBeforeAKeyThatDoesNotInsert checks what rline writes in one
// row for keys that come at once, on a dumb terminal and with
// horizontal-scroll-mode (D147). Each case is what bash 5.3.20 wrote on
// 2026-12-03, run as bash --norc --noprofile -i under a pseudo-terminal on
// Linux amd64, with LANG=C.UTF-8 and PS1='$ ', on a terminal 20 columns
// wide. TERM was dumb with INPUTRC=/dev/null, or xterm with an inputrc file
// that held set horizontal-scroll-mode on. The keys of each step were sent
// in one write. The history held echo one, and the folder f held alpha.txt,
// alpine and pine.txt. None of it was read from readline's C (D47).
//
// bash draws the row after each command while keys wait, and a run of typed
// characters goes on the screen at once. So the text typed before a key that
// does not insert is on the screen before the key runs. The three cases with
// a numeric argument draw each step of it as well (D164).
func TestOneRowDrawsBeforeAKeyThatDoesNotInsert(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		steps []stepPair
	}{
		{name: "a move", steps: []stepPair{{"abc\x02", "abc\x08", "abc\x08"}}},
		{name: "beginning-of-line", steps: []stepPair{{"abc\x01", "abc\x08\x08\x08", "abc\x08\x08\x08"}}},
		{name: "beginning-of-line and a character", steps: []stepPair{{"abc\x01x", "abc\x08\x08\x08xabc\x08\x08\x08", "abc\x08\x08\x08\x1b[1@x"}}},
		{name: "two moves", steps: []stepPair{{"abc\x02\x02", "abc\x08\x08", "abc\x08\x08"}}},
		{name: "beginning-of-line and kill-line", steps: []stepPair{{"abc\x01\x0b", "abc\x08\x08\x08   \x08\x08\x08", "abc\x08\x08\x08\x1b[K"}}},
		{name: "unix-line-discard", steps: []stepPair{{"abc\x15", "abc\x08\x08\x08   \x08\x08\x08", "abc\x08\x08\x08\x1b[K"}}},
		{name: "unix-word-rubout and a character", steps: []stepPair{{"abc d\x17x", "abc d\x08 \x08x", "abc d\x08\x1b[Kx"}}},
		{name: "unix-word-rubout", steps: []stepPair{{"abc d\x17", "abc d\x08 \x08", "abc d\x08\x1b[K"}}},
		{name: "Backspace", steps: []stepPair{{"abc\x7f", "abc\x08 \x08", "abc\x08\x1b[K"}}},
		{name: "previous-history", steps: []stepPair{{"abc\x10", "abc\x08\x08\x08echo one", "abc\x08\x08\x08echo one"}}},
		{name: "a search", steps: []stepPair{{"abc\x12e", "abc\x0d<rch)`': abc\x08\x08\x08\x08\x08\x08e': echo one\x08", "abc\x0d\x1b[7@<rch)`':\x1b[C\x1b[C\x1b[C\x1b[C\x08\x08\x08\x08\x08\x08e': echo on\x1b[7me\x1b[27m\x08"}}},
		{name: "an argument and a move", steps: []stepPair{{"abc\x1b2\x02", "abc\x0d(arg: 1) abc\x08\x08\x08\x08\x08\x082) abc\x0d$ abc       \x0d\x0d$ abc\x08\x08", "abc\x0d\x1b[7@(arg: 1)\x1b[C\x1b[C\x1b[C\x1b[C\x08\x08\x08\x08\x08\x082\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x0d\x1b[7P$\x1b[C\x1b[C\x1b[C\x1b[C\x1b[K\x08\x08"}}},
		{name: "text", steps: []stepPair{{"hello world", "hello world", "hello world"}}},
		{name: "transpose-chars", steps: []stepPair{{"ab\x14", "ab\x08\x08ba", "ab\x08\x08ba"}}},
		{name: "clear-screen", steps: []stepPair{{"abc\x0c", "abc\x0d\x0a$ abc", "abc\x1b[H\x1b[2J$ abc"}}},
		{name: "backward-word", steps: []stepPair{{"abc\x1bb", "abc\x08\x08\x08", "abc\x08\x08\x08"}}},
		{name: "a move and two characters", steps: []stepPair{{"abc\x02xy", "abc\x08xyc\x08", "abc\x08xyc\x08"}}},
		{name: "completion of a part", steps: []stepPair{{"cat f/al\x09", "cat f/al\x07p", "cat f/al\x07p"}}},
		{name: "completion", steps: []stepPair{{"cat f/p\x09", "cat f/pine.txt ", "cat f/pine.txt "}}},
		{name: "scrolling and beginning-of-line", steps: []stepPair{{"abcdefghijklmnopqrstuvwxyz\x01", "\x0d<pqrstuvwxyz\x0d$ abcdefghijklmnop>\x0d\x0d$ ", "\x0d<pqrstuvwxyz\x0d$ abcdefghijklmnop>\x0d\x1b[C\x1b[C"}}},
		{name: "undo", steps: []stepPair{{"abc\x18\x15", "abc\x08\x08\x08   \x08\x08\x08", "abc\x08\x08\x08\x1b[K"}}},
		{name: "unix-word-rubout and yank", steps: []stepPair{{"abc d\x17\x19", "abc d\x08 \x08d", "abc d\x08\x1b[Kd"}}},
		{name: "an argument and a character", steps: []stepPair{{"\x1b3x", "\x0d(arg: 1) \x08\x08\x083) \x0d$        \x0d\x0d$ xxx", "\x0d(arg: 1) \x08\x08\x083\x1b[C\x1b[C\x0d$ \x1b[Kxxx"}}},
		{name: "a character after a step", steps: []stepPair{{"ab", "ab", "ab"}, {"c\x02d", "c\x08dc\x08", "c\x08dc\x08"}}},
		{name: "a list", steps: []stepPair{{"cat f/al\x09\x09\x09", "cat f/al\x07p\x07\x0d\x0aalpha.txt\x0d\x0aalpine\x0d\x0a$ cat f/alp", "cat f/al\x07p\x07\x0d\x0aalpha.txt\x0d\x0aalpine\x0d\x0a$ cat f/alp"}}},
		{name: "Esc 1 5 x", steps: []stepPair{{"\x1b15x", "\x0d(arg: 1) \x08\x085) \x0d$         \x0d\x0d$ xxxxxxxxxxxxxxx", "\x0d(arg: 1) \x08\x085) \x0d$ \x1b[Kxxxxxxxxxxxxxxx"}}},
		{name: "a search of two characters", steps: []stepPair{{"abc\x12ab", "abc\x0d<rch)`': abc\x08\x08\x08\x08\x08\x08a': abc\x08\x08\x08\x08\x08\x08b': abc\x08\x08\x08", "abc\x0d\x1b[7@<rch)`':\x1b[C\x1b[C\x1b[C\x1b[C\x08\x08\x08\x08\x08\x08\x1b[1@a': \x1b[7ma\x1b[27m\x08\x08\x08\x08\x1b[1@b': \x1b[7mab\x1b[27m\x08\x08"}}},
		{name: "a search given up", steps: []stepPair{{"abc\x12a\x07", "abc\x0d<rch)`': abc\x08\x08\x08\x08\x08\x08a': abc\x08\x08\x08\x0d$ abc        \x0d\x0d$ abc", "abc\x0d\x1b[7@<rch)`':\x1b[C\x1b[C\x1b[C\x1b[C\x08\x08\x08\x08\x08\x08\x1b[1@a': \x1b[7ma\x1b[27m\x08\x0d\x1b[8P$ a\x1b[C\x1b[C\x1b[K"}}},
		{name: "a long paste", steps: []stepPair{{"abcdefghijklmnopqrstuvwxyz0123456789", "\x0d<z0123456789", "\x0d<z0123456789"}}},
		{name: "backward-kill-word", steps: []stepPair{{"abc\x1b\x7f", "abc\x08\x08\x08   \x08\x08\x08", "abc\x08\x08\x08\x1b[K"}}},
		{name: "a prefix with no binding", steps: []stepPair{{"ab\x18(", "ab", "ab"}}},
		{name: "delete-char", steps: []stepPair{{"abc\x02\x02\x04", "abc\x08\x08c \x08\x08", "abc\x08\x08\x1b[1Pc\x1b[K\x08"}}},
	} {
		for _, dumb := range []bool{false, true} {
			rc := rowCase{
				name:    tc.name + ", with horizontal-scroll-mode",
				dumb:    dumb,
				start:   "\x1b[?2004h$ ",
				history: []string{"echo one"},
				files:   []string{"alpha.txt", "alpine", "pine.txt"},
			}
			if dumb {
				rc.name, rc.start = tc.name+", on a dumb terminal", "$ "
			}
			for _, s := range tc.steps {
				wrote := s.hscroll
				if dumb {
					wrote = s.dumb
				}
				rc.steps = append(rc.steps, rowStep{s.keys, wrote})
			}
			t.Run(rc.name, func(t *testing.T) {
				t.Parallel()
				runRowCase(t, rc)
			})
		}
	}
}

// TestOneRowDrawsEachStepOfAnArgument checks the bytes that rline writes in
// one row for a numeric argument, on a dumb terminal and with
// horizontal-scroll-mode (D164). Each case is what bash 5.3.20 wrote on
// 2026-12-06, run as bash --norc --noprofile -i under a pseudo-terminal on
// Linux amd64, with LANG=C.UTF-8, PS1='$ ', HISTFILE empty and a terminal 20
// columns wide. TERM was dumb, or xterm with set horizontal-scroll-mode on.
// The inputrc file bound C-x u to universal-argument, and in the case of vi
// set editing-mode vi and keyseq-timeout 100. Each step was sent in one
// write, 400 ms after the step before. With all the keys of a case in one
// write, bash wrote the same bytes, which runArgPairs checks too. None of
// it was read from readline's C (D47).
//
// An M-digit or M-- that starts an argument draws (arg: 1) first. An M-digit
// while an argument shows draws the row with PS1, the argument as it was and
// then the argument with the digit. A plain digit draws only the new
// argument. Any other key, Esc and C-x too, draws the row with PS1 before it
// runs. universal-argument draws (arg: 4) at once.
func TestOneRowDrawsEachStepOfAnArgument(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		steps []stepPair
	}{
		{name: "M-2 and a move", steps: []stepPair{
			{"abc", "abc", "abc"},
			{"\x1b2", "\x0d(arg: 1) abc\x08\x08\x08\x08\x08\x082) abc", "\x0d\x1b[7@(arg: 1)\x1b[C\x1b[C\x1b[C\x1b[C\x08\x08\x08\x08\x08\x082\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C"},
			{"\x02", "\x0d$ abc       \x0d\x0d$ abc\x08\x08", "\x0d\x1b[7P$\x1b[C\x1b[C\x1b[C\x1b[C\x1b[K\x08\x08"},
		}},
		{name: "M-3 and a character", steps: []stepPair{
			{"\x1b3", "\x0d(arg: 1) \x08\x08\x083) ", "\x0d(arg: 1) \x08\x08\x083\x1b[C\x1b[C"},
			{"x", "\x0d$        \x0d\x0d$ xxx", "\x0d$ \x1b[Kxxx"},
		}},
		{name: "M-- and a character", steps: []stepPair{
			{"abc", "abc", "abc"},
			{"\x1b-", "\x0d(arg: 1) abc\x08\x08\x08\x08\x08\x08-1) abc", "\x0d\x1b[7@(arg: 1)\x1b[C\x1b[C\x1b[C\x1b[C\x08\x08\x08\x08\x08\x08\x1b[1@-\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C"},
			{"x", "\x0d$ abc        \x0d\x0d$ abc", "\x0d\x1b[8P$\x1b[C\x1b[C\x1b[C\x1b[C\x1b[K"},
		}},
		{name: "an M-digit while an argument shows", steps: []stepPair{
			{"\x1b1", "\x0d(arg: 1) ", "\x0d(arg: 1) "},
			{"\x1b2", "\x0d$        \x0d\x0d$ \x0d(arg: 1) \x08\x082) ", "\x0d$ \x1b[K\x0d(arg: 1) \x08\x082) "},
			{"x", "\x0d$         \x0d\x0d$ xxxxxxxxxxxx", "\x0d$ \x1b[Kxxxxxxxxxxxx"},
		}},
		{name: "a plain digit", steps: []stepPair{
			{"\x1b1", "\x0d(arg: 1) ", "\x0d(arg: 1) "},
			{"2", "\x08\x082) ", "\x08\x082) "},
			{"x", "\x0d$         \x0d\x0d$ xxxxxxxxxxxx", "\x0d$ \x1b[Kxxxxxxxxxxxx"},
		}},
		{name: "M-- and a digit", steps: []stepPair{
			{"abc", "abc", "abc"},
			{"\x1b-", "\x0d(arg: 1) abc\x08\x08\x08\x08\x08\x08-1) abc", "\x0d\x1b[7@(arg: 1)\x1b[C\x1b[C\x1b[C\x1b[C\x08\x08\x08\x08\x08\x08\x1b[1@-\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C"},
			{"3", "\x08\x08\x08\x08\x08\x083) abc", "\x08\x08\x08\x08\x08\x083\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C"},
			{"\x06", "\x0d$ abc        \x0d\x0d$ abc\x08\x08\x08", "\x0d\x1b[8P$\x1b[C\x1b[C\x1b[C\x1b[C\x1b[K\x08\x08\x08"},
		}},
		{name: "Esc after an argument", steps: []stepPair{
			{"ab", "ab", "ab"},
			{"\x1b2", "\x0d(arg: 1) ab\x08\x08\x08\x08\x082) ab", "\x0d\x1b[7@(arg: 1)\x1b[C\x1b[C\x1b[C\x08\x08\x08\x08\x082\x1b[C\x1b[C\x1b[C\x1b[C"},
			{"\x1b", "\x0d$ ab       \x0d\x0d$ ab", "\x0d\x1b[7P$\x1b[C\x1b[C\x1b[C\x1b[K"},
			{"b", "\x08\x08", "\x08\x08"},
		}},
		{name: "Esc and a digit after an argument", steps: []stepPair{
			{"abc", "abc", "abc"},
			{"\x1b2", "\x0d(arg: 1) abc\x08\x08\x08\x08\x08\x082) abc", "\x0d\x1b[7@(arg: 1)\x1b[C\x1b[C\x1b[C\x1b[C\x08\x08\x08\x08\x08\x082\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C"},
			{"\x1b", "\x0d$ abc       \x0d\x0d$ abc", "\x0d\x1b[7P$\x1b[C\x1b[C\x1b[C\x1b[C\x1b[K"},
			{"4", "\x0d(arg: 2) abc\x08\x08\x08\x08\x084) abc", "\x0d\x1b[7@(arg: 2)\x1b[C\x1b[C\x1b[C\x1b[C\x08\x08\x08\x08\x08\x1b[1@4\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C"},
			{"\x05", "\x0d$ abc        \x0d\x0d$ abc", "\x0d\x1b[8P$\x1b[C\x1b[C\x1b[C\x1b[C\x1b[K"},
		}},
		{name: "M-- after a digit", steps: []stepPair{
			{"\x1b2", "\x0d(arg: 1) \x08\x08\x082) ", "\x0d(arg: 1) \x08\x08\x082\x1b[C\x1b[C"},
			{"\x1b-", "\x0d$        \x0d\x0d$ \x0d(arg: 2) \x0d$        \x0d\x0d$ --", "\x0d$ \x1b[K\x0d(arg: 2) \x0d$ \x1b[K--"},
			{"x", "x", "x"},
		}},
		{name: "C-g", steps: []stepPair{
			{"ab", "ab", "ab"},
			{"\x1b2", "\x0d(arg: 1) ab\x08\x08\x08\x08\x082) ab", "\x0d\x1b[7@(arg: 1)\x1b[C\x1b[C\x1b[C\x08\x08\x08\x08\x082\x1b[C\x1b[C\x1b[C\x1b[C"},
			{"\x07", "\x0d$ ab       \x0d\x0d$ ab\x07", "\x0d\x1b[7P$\x1b[C\x1b[C\x1b[C\x1b[K\x07"},
		}},
		{name: "an incremental search", steps: []stepPair{
			{"abc", "abc", "abc"},
			{"\x1b3", "\x0d(arg: 1) abc\x08\x08\x08\x08\x08\x083) abc", "\x0d\x1b[7@(arg: 1)\x1b[C\x1b[C\x1b[C\x1b[C\x08\x08\x08\x08\x08\x083\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C"},
			{"\x12", "\x0d$ abc       \x0d\x0d$ abc\x0d<rch)`': abc", "\x0d\x1b[7P$\x1b[C\x1b[C\x1b[C\x1b[C\x1b[K\x0d\x1b[7@<rch)`':\x1b[C\x1b[C\x1b[C\x1b[C"},
			{"\x07", "\x0d$ abc       \x0d\x0d$ abc", "\x0d\x1b[7P$\x1b[C\x1b[C\x1b[C\x1b[C\x1b[K"},
		}},
		{name: "universal-argument twice", steps: []stepPair{
			{"ab", "ab", "ab"},
			{"\x18u", "\x0d(arg: 4) ab", "\x0d\x1b[7@(arg: 4)\x1b[C\x1b[C\x1b[C"},
			{"\x18u", "\x0d$ ab       \x0d\x0d$ ab\x0d(arg: 16) ab", "\x0d\x1b[7P$\x1b[C\x1b[C\x1b[C\x1b[K\x0d\x1b[8@(arg: 16)\x1b[C\x1b[C\x1b[C"},
			{"x", "\x0d$ ab        \x0d\x0d$ ab\x0d<xxxxxxxxxxx", "\x0d\x1b[8P$\x1b[C\x1b[C\x1b[C\x1b[K\x0d<xxxxxxxxxxx"},
		}},
		{name: "universal-argument and a minus", steps: []stepPair{
			{"ab", "ab", "ab"},
			{"\x18u", "\x0d(arg: 4) ab", "\x0d\x1b[7@(arg: 4)\x1b[C\x1b[C\x1b[C"},
			{"-", "\x08\x08\x08\x08\x08-1) ab", "\x08\x08\x08\x08\x08\x1b[1@-1\x1b[C\x1b[C\x1b[C\x1b[C"},
			{"2", "\x08\x08\x08\x08\x082) ab", "\x08\x08\x08\x08\x082\x1b[C\x1b[C\x1b[C\x1b[C"},
			{"\x06", "\x0d$ ab        \x0d\x0d$ ab\x08\x08", "\x0d\x1b[8P$\x1b[C\x1b[C\x1b[C\x1b[K\x08\x08"},
		}},
		{name: "universal-argument and a digit", steps: []stepPair{
			{"\x18u", "\x0d(arg: 4) ", "\x0d(arg: 4) "},
			{"3", "\x08\x08\x083) ", "\x08\x08\x083\x1b[C\x1b[C"},
			{"x", "\x0d$        \x0d\x0d$ xxx", "\x0d$ \x1b[Kxxx"},
		}},
		{name: "a prefix after an argument", steps: []stepPair{
			{"ab", "ab", "ab"},
			{"\x1b2", "\x0d(arg: 1) ab\x08\x08\x08\x08\x082) ab", "\x0d\x1b[7@(arg: 1)\x1b[C\x1b[C\x1b[C\x08\x08\x08\x08\x082\x1b[C\x1b[C\x1b[C\x1b[C"},
			{"\x18", "\x0d$ ab       \x0d\x0d$ ab", "\x0d\x1b[7P$\x1b[C\x1b[C\x1b[C\x1b[K"},
			{"\x18", "\x08\x08ab\x08\x08", "\x08\x08\x1b[7mab\x1b[27m\x08\x08"},
		}},
		{name: "vi command mode", steps: []stepPair{
			{"abcdef", "abcdef", "abcdef"},
			{"\x1b2", "\x08\x0d(arg: 1) abcdef\x08\x0d\x0d(arg: 2) abcdef\x08", "\x08\x0d\x1b[7@(arg: 1)\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x0d\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C2\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C"},
			{"h", "\x0d$ abcdef       \x08\x08\x08\x08\x08\x08\x08\x08\x08\x08", "\x0d\x1b[7P$\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[K\x08\x08\x08"},
			{"1", "\x0d(arg: 1) abcdef\x08\x08\x08", "\x0d\x1b[7@(arg: 1)\x1b[C\x1b[C\x1b[C\x1b[C"},
			{"2", "\x08\x08\x08\x08\x082) abcdef\x08\x08\x08", "\x08\x08\x08\x08\x08\x1b[1@2\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C"},
			{"h", "\x0d$ abcdef        \x0d\x0d$ abc\x07\x08\x08\x08", "\x0d\x1b[8P$\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[K\x08\x08\x08\x07\x08\x08\x08"},
		}},
	} {
		inputrc := []string{`"\C-xu": universal-argument`}
		if tc.name == "vi command mode" {
			inputrc = []string{"set editing-mode vi", "set keyseq-timeout 100"}
		}
		runArgPairs(t, tc.name, inputrc, tc.steps)
	}
}

// runArgPairs runs the steps of a case of bash in one row, on a dumb
// terminal and with horizontal-scroll-mode, first with the keys of each step
// in one write, and then with all the keys in one write. bash wrote the same
// bytes both ways in each case that it runs.
func runArgPairs(t *testing.T, name string, inputrc []string, steps []stepPair) {
	t.Helper()
	for _, dumb := range []bool{false, true} {
		for _, atOnce := range []bool{false, true} {
			rc := rowCase{name: name + ", with horizontal-scroll-mode", dumb: dumb, start: "$ ", inputrc: inputrc}
			if dumb {
				rc.name = name + ", on a dumb terminal"
			}
			var keys, all strings.Builder
			for _, s := range steps {
				wrote := s.hscroll
				if dumb {
					wrote = s.dumb
				}
				rc.steps = append(rc.steps, rowStep{s.keys, wrote})
				keys.WriteString(s.keys)
				all.WriteString(wrote)
			}
			if atOnce {
				rc.name += ", in one write"
				rc.steps = []rowStep{{keys.String(), all.String()}}
			}
			t.Run(rc.name, func(t *testing.T) {
				t.Parallel()
				runRowCase(t, rc)
			})
		}
	}
}

// TestOneRowWritesTheRegionAgain checks the bytes that rline writes in one
// row when exchange-point-and-mark makes the region active, and when the
// region ends (backlog item 199). Each case is what bash 5.3.20 wrote on
// 2026-12-06, run as bash --norc --noprofile -i under a pseudo-terminal on
// Linux amd64, with LANG=C.UTF-8, PS1='$ ', HISTFILE in a folder of its own
// and a terminal 20 columns wide. TERM was dumb with an empty inputrc file,
// or xterm with set horizontal-scroll-mode on. Each step was sent in one
// write, 400 ms after the step before, and the same bytes came with all the
// keys of a case in one write. None of it was read from readline's C (D47).
//
// A dumb terminal shows no standout, and bash still wrote the columns of
// the region again when C-x C-x made it active, from its first column to the
// end of the row, and again when the next key ended it. With
// horizontal-scroll-mode, bash wrote the region between ESC [7m and ESC
// [27m. A second C-x C-x keeps the region and only moves the cursor.
func TestOneRowWritesTheRegionAgain(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		steps []stepPair
	}{
		{name: "exchange-point-and-mark", steps: []stepPair{
			{"ab", "ab", "ab"},
			{"\x18\x18", "\b\bab\b\b", "\b\b\x1b[7mab\x1b[27m\b\b"},
			{"\x06", "ab\b", "ab\b"},
		}},
		{name: "exchange-point-and-mark twice", steps: []stepPair{
			{"ab", "ab", "ab"},
			{"\x18\x18", "\b\bab\b\b", "\b\b\x1b[7mab\x1b[27m\b\b"},
			{"\x18\x18", "\r$ ab", "\x1b[C\x1b[C"},
			{"z", "\b\babz", "\b\babz"},
		}},
		{name: "a region inside the line", steps: []stepPair{
			{"abcdef", "abcdef", "abcdef"},
			{"\x02\x02\x02\x02", "\b\b\b\b", "\b\b\b\b"},
			{"\x00", "", ""},
			{"\x06\x06", "\r$ abc\r$ abcd", "\x1b[C\x1b[C"},
			{"\x18\x18", "\b\bcdef\b\b\b\b", "\b\b\x1b[7mcd\x1b[27m\b\b"},
			{"\x06", "cdef\b\b\b", "cd\b"},
		}},
		{name: "a region past the right edge", steps: []stepPair{
			{"abcdefghijklmnopqrstuvwxyz", "\r<pqrstuvwxyz", "\r<pqrstuvwxyz"},
			{"\x01", "\r$ abcdefghijklmnop>\r\r$ ", "\r$ abcdefghijklmnop>\r\x1b[C\x1b[C"},
			{"\x00", "", ""},
			{"\x06\x06", "\r$ a\r$ ab", "\x1b[C\x1b[C"},
			{"\x18\x18", "\b\babcdefghijklmnop>\r\r$ ", "\b\b\x1b[7mab\x1b[27m\b\b"},
			{"\x06", "abcdefghijklmnop>\r\r$ a", "ab\b"},
		}},
		{name: "a region after an argument", steps: []stepPair{
			{"abcdef", "abcdef", "abcdef"},
			{"\x02\x02\x02\x02", "\b\b\b\b", "\b\b\b\b"},
			{"\x00", "", ""},
			{"\x06\x06", "\r$ abc\r$ abcd", "\x1b[C\x1b[C"},
			{"\x1b2", "\r(arg: 1) abcdef\b\b\b\b\b\b\b\b\b2) abcdef\b\b", "\r\x1b[7@(arg: 1)\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\b\b\b\b\b\b\b2\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C"},
			{"\x18\x18", "\r$ abcdef       \r\r$ abcd\b\bcdef\b\b\b\b", "\r\x1b[7P$\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[C\x1b[K\b\b\b\b\x1b[7mcd\x1b[27m\b\b"},
			{"\x06", "cdef\b\b\b", "cd\b"},
		}},
	} {
		runArgPairs(t, tc.name, nil, tc.steps)
	}
}

// TestOneRowDrawsBeforeTheKeyThatEndsTheLine checks Enter and Ctrl-C after
// keys that came at once, in one row (D147). bash 5.3.20 was run as for
// TestOneRowDrawsBeforeAKeyThatDoesNotInsert. Before Enter it drew the row,
// and then wrote the newline. With horizontal-scroll-mode it turned
// bracketed paste off after the newline, which is not what this checks. A
// Ctrl-C in the same write went to bash as a signal at once, and the tty
// threw away the keys before it, so bash drew none of them, and wrote ^C and
// the newline (D122). The hail session found that bash wrote f "a\b/, three
// backspaces and b/e" , for f "a\b/ and Tab in one write, on a dumb terminal
// with PS1='/@', where the one completion was "ab/e". Its Ctrl-C comes in a
// write of its own.
func TestOneRowDrawsBeforeTheKeyThatEndsTheLine(t *testing.T) {
	t.Parallel()
	hail := CompleterFunc(func(c *Completion, prefix string) {
		if strings.HasSuffix(prefix, `"a\b/`) {
			c.AddCandidate(Candidate{Replacement: `"ab/e"`, DeleteBefore: len(`"a\b/`), Suffix: " "})
		}
	})
	for _, tc := range []struct {
		name   string
		prompt string
		keys   string
		// completer, when it is not nil, completes the line.
		completer Completer
		want      string
		// text is what ReadLine returns, when the line ends with Enter.
		text string
		// pause is where the keys stop until the line waits for more. A
		// pause after a Ctrl-C keeps the test reader from giving the
		// Ctrl-C that ends its keys in the same read.
		pause int
		// onlyDumb runs the case on a dumb terminal only. With
		// horizontal-scroll-mode, bash wrote ESC [ @, which rline does not.
		onlyDumb bool
	}{
		{
			name: "Enter",
			keys: "abcdefghijklmnopqrstuvwxyz\r",
			want: "\r<pqrstuvwxyz\r\n",
			text: "abcdefghijklmnopqrstuvwxyz",
		},
		{
			// bash drew each step of the argument, and the row with PS1
			// before the newline (D164).
			name:     "Enter after an argument",
			keys:     "abc\x1b2\r",
			want:     "abc\r(arg: 1) abc\b\b\b\b\b\b2) abc\r$ abc       \r\r$ abc\r\n",
			text:     "abc",
			pause:    len("abc\x1b2\r"),
			onlyDumb: true,
		},
		{
			// The steps of the argument are not drawn either (D164).
			name:  "Ctrl-C after an argument",
			keys:  "abc\x1b2\x02\x03",
			pause: len("abc\x1b2\x02\x03"),
			want:  "^C\r\n",
		},
		{
			name:  "Ctrl-C",
			keys:  "abcdefghijklmnopqrstuvwxyz\x02\x01\x03",
			pause: len("abcdefghijklmnopqrstuvwxyz\x02\x01\x03"),
			want:  "^C\r\n",
		},
		{
			// The decoder reads the Ctrl-C after Esc, and puts it back.
			name:  "Ctrl-C after Esc",
			keys:  "abc\x1b\x03",
			pause: len("abc\x1b\x03"),
			want:  "^C\r\n",
		},
		{
			name:      "the completion that hail found",
			prompt:    "/@",
			keys:      `f "a\b/` + "\t\x03",
			pause:     len(`f "a\b/` + "\t"),
			completer: hail,
			want:      `f "a\b/` + "\b\b\b" + `b/e" ` + "^C\r\n",
		},
	} {
		for _, dumb := range []bool{false, true} {
			name := tc.name + ", with horizontal-scroll-mode"
			if dumb {
				name = tc.name + ", on a dumb terminal"
			}
			if tc.onlyDumb && !dumb {
				continue
			}
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				prompt := tc.prompt
				if prompt == "" {
					prompt = "$ "
				}
				opts := feedOpts{Typeahead: true, Completer: tc.completer}
				if tc.pause > 0 {
					opts.Pauses = map[int]bool{tc.pause: true}
				}
				if !dumb {
					opts.Inputrc = []string{"set horizontal-scroll-mode on"}
				}
				ev, sink := feedEnv(t, tc.keys, opts)
				ev.term.stderr = sink
				ev.term.sz = fixedSize{cols: 20, rows: 24}
				if tc.prompt != "" {
					ev.term.sz = fixedSize{cols: 80, rows: 24}
				}
				ev.term.updateDim()
				ev.promptMarker = ""
				if dumb {
					ev.setDumb()
				}
				text, _, err := ev.readLine(prompt)
				if tc.text != "" && (err != nil || text != tc.text) {
					t.Errorf("ReadLine returned %q, %v, and bash read %q", text, err, tc.text)
				}
				noPaste := strings.NewReplacer("\x1b[?2004h", "", "\x1b[?2004l", "").Replace
				if got, want := onlcr(noPaste(sink.String())), prompt+tc.want; got != want {
					t.Errorf("rline wrote\n%q\nbash wrote\n%q", got, want)
				}
			})
		}
	}
}
