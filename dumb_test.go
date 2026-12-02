package rline

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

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

// newStepKeys returns the keys of steps, ready to be read.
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
	k.feedKeys = &feedKeys{keys: keys.String(), typeahead: true, pauses: pauses}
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
	// width they give, with no keys.
	resizes map[int]int
	// dumb edits as on a dumb terminal, with no
	// set horizontal-scroll-mode on.
	dumb bool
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
	// bash shows the prompt as PS1 has it, and the active region between
	// the standout sequences of xterm's terminfo entry.
	ev.bb.styleDef("rline-prompt", "")
	if ev.termVars == nil {
		ev.termVars = map[string]any{}
	}
	ev.termVars["active-region-start-color"] = "\x1b[7m"
	ev.termVars["active-region-end-color"] = "\x1b[27m"
	keys := newStepKeys(tc.steps, func() int {
		ev.term.flush()
		return sink.Len()
	})
	keys.resize = func(step int) bool {
		w, ok := tc.resizes[step]
		if ok {
			size.cols = w
		}
		return ok
	}
	ev.keys = newDecoder(keys)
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
// After a resize, bash with horizontal-scroll-mode used every column of the
// terminal for the row, where it used one column less before. rline keeps
// the row one column narrower than the terminal, as bash does on a dumb
// terminal, as Ken chose on 2026-12-01 (D132). So from the second resize on, the wants of horizontal-scroll-mode
// are the rows that bash drew on the dumb terminal at the same widths,
// written with ESC [ K and ESC [ C, and not what bash wrote.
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
	ev.keys = newDecoder(src)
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

// TestHorizontalScrollModeShowsWhatRlineAdds checks what rline shows with
// horizontal-scroll-mode that bash does not have, as Ken chose on 2026-12-01
// (D126): a hint in the row, in its style, isocline's menu below the row,
// the colors of the highlighter and of brace matching in the row, and a
// newline as ^J, with no prompt of a row and no wrap mark.
func TestHorizontalScrollModeShowsWhatRlineAdds(t *testing.T) {
	t.Parallel()
	// The style rline-hint is ansi-darkgray, and rline-bracematch is
	// ansi-white.
	const hint, brace = "\x1b[90m", "\x1b[97m"
	for _, tc := range []struct {
		name  string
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
			name:  "brace matching",
			keys:  "f(x)",
			setup: func(ev *env) { ev.braceMatching = true },
			want:  shownScreen{[]string{"$ f(x)"}, 0, 6},
			has:   []string{brace + "("},
		},
		{
			name: "a newline as ^J, with no prompt of a row",
			keys: "select a," + kEnter + "from t",
			opts: feedOpts{Continue: func(string) bool { return true }},
			setup: func(ev *env) {
				ev.rowPrompt = func(string) string {
					panic("the prompt of a row was asked for")
				}
			},
			want: shownScreen{[]string{"<t a,^Jfrom t"}, 0, 13},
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
			got, out := rowScreen(t, 20, tc.keys, tc.opts, tc.setup)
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
