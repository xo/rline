package rline

import (
	"bytes"
	"fmt"
	"iter"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/xo/rline/ansi"
	"github.com/xo/rline/internal/editor"
	"github.com/xo/rline/internal/pin"
	"github.com/xo/rline/internal/readline"
)

// --------------------------------------------------------------------------
// editline_test.go

// refreshProbePath is where tools/build-probe-refresh.sh puts the probe.
const refreshProbePath = ".build/probe-refresh"

// refreshCorpusPath is where the redraws recorded from the C are kept.
//
// Every system replays the same recording, which is made on Linux. The C on
// macOS draws a return symbol at the end of a wrapped row, where it draws a
// left arrow everywhere else, and 336 of the 1584 redraws hold that mark.
// rline draws the left arrow on every system (D114), so on macOS it departs
// from what the C draws there. Before D114 macOS had a recording of its own in
// testdata/darwin/.
func refreshCorpusPath() string {
	return filepath.Join("testdata", "default", "refresh.txt")
}

// The settings the probe redraws under.
var (
	refreshTexts = []string{
		"", "a", "hello", "hello world",
		"0123456789012345678901234567890123456789012345",
		"line1\nline2", "a\nb\nc\nd\ne\nf\ng",
		"(unbalanced", "[matched]", "日本",
	}
	refreshPrompts = []string{"", "ps"}
	refreshHints   = []string{"", "hint"}
	refreshExtras  = []string{"", "menu line", "two\nlines"}
)

// cutCodePoint finds a redraw of the corpus with the cursor after two of
// the three bytes of a character of "日本", at 2 or at 5. It captures the
// last move right, which puts the cursor in its column, and the position.
var cutCodePoint = regexp.MustCompile(`\\e\[(\d+)C \d+ \d+ ([25]) \\xe6\\x97\\xa5\\xe6\\x9c\\xac$`)

// refreshDeparture returns what rline draws for a line of the corpus where
// it departs from the C, and reports whether the line is one.
//
// No edit puts the cursor inside a character, but the probe does. rline
// takes a byte that is not part of a code point of UTF-8 as a character of
// one column (D156, backlog item 178). Before the cursor, the two bytes of
// the cut character are such bytes, so the cursor is one column further
// right than the C puts it, which takes the two as one character of one
// column. A hint goes in at the cursor, between the second byte and the
// third. The C writes the first byte there and loses the second, and rline
// writes both.
func refreshDeparture(line string) (string, bool) {
	m := cutCodePoint.FindStringSubmatchIndex(line)
	if m == nil {
		return line, false
	}
	col, err := strconv.Atoi(line[m[2]:m[3]])
	if err != nil {
		return line, false
	}
	second := `\x97`
	if line[m[4]:m[5]] == "5" {
		second = `\x9c`
	}
	out := line[:m[2]] + strconv.Itoa(col+1) + line[m[3]:]
	return strings.Replace(out, `\xe6hint`, `\xe6`+second+`hint`, 1), true
}

// TestRefreshMatchesC replays the script that tools/probe-refresh.c runs and
// checks that the port draws the same bytes and leaves the same state.
//
// The recording is from the C on Linux. On macOS the C draws a return symbol
// at the end of a wrapped row, and rline departs from it there: it draws the
// left arrow that this recording holds on every system (D114). With the
// cursor inside a character, rline departs from the C as refreshDeparture
// says.
func TestRefreshMatchesC(t *testing.T) {
	if *update {
		refreshRegenerate(t)
	}
	path := refreshCorpusPath()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("no recordings of the redraw: %v\n"+
			"Record them on Linux with a C compiler:\n"+
			"  ./tools/build-probe-refresh.sh && go test . -run TestRefreshMatchesC -update",
			err)
	}
	want := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	got := refreshReplay(t)
	if len(got) != len(want) {
		t.Errorf("the replay produced %d lines and the corpus holds %d", len(got), len(want))
	}
	bad := 0
	departed := 0
	for i := range max(len(got), len(want)) {
		g, w := lineAt(got, i), lineAt(want, i)
		if d, ok := refreshDeparture(w); ok {
			w = d
			departed++
		}
		if g == w {
			continue
		}
		bad++
		if bad <= 20 {
			t.Errorf("%s:%d\n  got:  %s\n  want: %s", path, i+1, g, w)
		}
	}
	if bad > 20 {
		t.Errorf("%d differences in total, 20 shown", bad)
	}
	// Two positions, two prompts, two hints, three extras, and the switches
	// of indent and brace matching, which change nothing for this text.
	if departed != 96 {
		t.Errorf("%d redraws depart with the cursor inside a character, want 96", departed)
	}
	if bad == 0 {
		t.Logf("checked %d redraws", (len(want)+1)/2)
	}
}

// refreshReplay runs the same script as the C probe.
func refreshReplay(t *testing.T) []string {
	t.Helper()
	restore := saveEnv(t)
	defer restore()
	setTermEnv("", "xterm-256color", "")

	var sink bytes.Buffer
	tm := newTerm(&sink, termOptions{Color: true, Sizer: fixedSize{cols: 40, rows: 6}})
	ev := &env{
		// The C writes the prompt on every draw, and the corpus holds those
		// bytes. rline writes it once (D90), which only this replay turns off.
		promptEachDraw: true,
		term:           tm,
		bb:             newBBCode(tm),
		promptMarker:   "> ",
		cpromptMarker:  "| ",
		opts: editor.EditOptions{
			MatchPairs:   "()[]{}",
			AutoPairs:    "()[]{}",
			MultilineEOL: '\\',
			AutoPair:     true,
		},
		braceMatching:   true,
		hints:           true,
		inlineHelp:      true,
		multilineIndent: true,
		multiline:       true,
		completePreview: true,
	}
	e := &editor.Editor{}

	out := make([]string, 0, 3200)
	emit := func() string {
		s := escapeBB(sink.Bytes())
		sink.Reset()
		return s
	}
	caseno := 0
	for _, text := range refreshTexts {
		step := 1
		if len(text) > 8 {
			step = 7
		}
		for pos := 0; pos <= len(text); pos += step {
			for _, prompt := range refreshPrompts {
				for _, hint := range refreshHints {
					for _, extra := range refreshExtras {
						for _, noIndent := range []bool{false, true} {
							for _, noBrace := range []bool{false, true} {
								e.Input.Replace(text)
								e.Hint.Reset()
								e.Hint.WriteString(hint)
								e.Extra.Replace(extra)
								e.HintHelp.Reset()
								e.Pos = pos
								e.TermW = 40
								e.CurRows = 1
								e.CurRow = 0
								e.PromptText = prompt
								ev.multilineIndent = !noIndent
								ev.braceMatching = !noBrace
								tm.flush()
								out = append(out, emit())
								ev.refresh(e)
								tm.flush()
								out = append(out, fmt.Sprintf("refresh %d %s %d %d %d %s",
									caseno, emit(), e.CurRows, e.CurRow, e.Pos,
									escapeBB([]byte(e.Input.String()))))
								caseno++
							}
						}
					}
				}
			}
		}
	}
	return out
}

// refreshRegenerate runs the C probe and writes the corpus.
//
// It refuses to run anywhere but Linux. Every system compares against the
// one recording, so a recording made anywhere else would overwrite it. On
// macOS the C draws a different mark at the end of a wrapped row, so a
// recording from there would not match what rline draws (D114).
func refreshRegenerate(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Fatalf("refusing to record on %s: every system replays the one "+
			"recording of the redraw, and only linux may write it (D114)",
			runtime.GOOS)
	}
	if _, err := os.Stat(refreshProbePath); err != nil {
		t.Fatalf("no probe at %s: run tools/build-probe-refresh.sh", refreshProbePath)
	}
	if err := pin.Check(refreshProbePath); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(refreshProbePath).Output()
	if err != nil {
		t.Fatalf("running the probe: %v", err)
	}
	path := refreshCorpusPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("creating %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, out, 0o644); err != nil {
		t.Fatalf("writing %s: %v", path, err)
	}
	t.Logf("wrote %s: %d bytes", path, len(out))
}

// --------------------------------------------------------------------------
// editlinehelp_test.go

// helpProbePath is where tools/build-probe-help.sh puts the probe, and
// helpDefaultProbePath the second one it builds on macOS, which has the
// branch turned off so that the other variant can be recorded from here too.
const (
	helpProbePath        = ".build/probe-help"
	helpDefaultProbePath = ".build/probe-help-default"
)

// helpCorpusPath is where the lines the C help screen is built from are kept
// for this build.
//
// Three rows of the help name a different key on macOS, and one of them is
// two rows there rather than one, so the recording is per branch. The
// maintainer chose to keep the keys of macOS (D114). helpVariant comes from
// the same place as the keys, so the two cannot disagree about which branch
// this is.
func helpCorpusPath() string {
	return filepath.Join("testdata", helpVariant, "help.txt")
}

// TestHelpMatchesC checks the help screen against the C, line by line.
//
// It is a lot of literal text, and a mistyped key name or a missing space
// would never show up anywhere else, because nothing else reads it and no
// recorded session presses F1. The markup is compared as it is handed to the
// printer rather than as it comes out, since rendering it is bbcode's job
// and has its own corpus.
func TestHelpMatchesC(t *testing.T) {
	if *update {
		regenerateHelp(t)
	}
	b, err := os.ReadFile(helpCorpusPath())
	if err != nil {
		t.Fatalf("reading %s: %v\nThis build has no recording for its branch. Record one with\n  ./tools/build-probe-help.sh && go test . -run TestHelpMatchesC -update",
			helpCorpusPath(), err)
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")

	var wantBanner string
	want := make([]string, 0, len(lines))
	for i, line := range lines {
		kind, body, found := strings.Cut(line, " ")
		if !found {
			t.Fatalf("%s:%d: cannot read %q", helpCorpusPath(), i+1, line)
		}
		switch kind {
		case "banner":
			wantBanner = fromCStyles(string(mustHex(t, body)))
		case "row":
			want = append(want, fromCStyles(string(mustHex(t, body))))
		default:
			t.Fatalf("%s:%d: unknown kind %q", helpCorpusPath(), i+1, kind)
		}
	}
	if wantBanner == "" {
		t.Fatal("the corpus holds no banner")
	}
	if len(want) < 40 {
		t.Fatalf("the corpus holds %d rows, which is too few", len(want))
	}

	if got := helpBanner(); got != wantBanner {
		t.Errorf("the banner differs.\n got %q\nwant %q", got, wantBanner)
	}
	got := helpLines()
	if len(got) != len(want) {
		t.Fatalf("the help has %d rows, want %d", len(got), len(want))
	}
	for i := range got {
		if got[i] != want[i] {
			t.Errorf("row %d differs.\n got %q\nwant %q", i, got[i], want[i])
		}
	}
}

// cStyleName finds a style name of isocline, such as ic-info.
var cStyleName = regexp.MustCompile(`\bic-([a-z])`)

// fromCStyles renames the styles in markup that the C wrote to the names rline
// gives them: isocline's ic-info is rline-info (D49).
func fromCStyles(markup string) string {
	return cStyleName.ReplaceAllString(markup, "rline-$1")
}

// regenerateHelp runs the C probe and writes the corpus for this branch.
//
// On macOS it writes the other branch as well, from the second probe that is
// built with the branch turned off. The help table is the only thing that
// probe reads, and nothing else in the C reaches it, so turning the branch
// off gives exactly the table the other build has. That is why one machine
// can record both, unlike the redraw, where the recording comes from running
// the whole editor.
func regenerateHelp(t *testing.T) {
	t.Helper()
	record(t, helpProbePath, helpCorpusPath())
	if _, err := os.Stat(helpDefaultProbePath); err == nil {
		record(t, helpDefaultProbePath, filepath.Join("testdata", "default", "help.txt"))
	}
}

// record runs a probe and writes what it printed.
func record(t *testing.T, probe, path string) {
	t.Helper()
	if _, err := os.Stat(probe); err != nil {
		t.Fatalf("no probe at %s: run tools/build-probe-help.sh", probe)
	}
	if err := pin.Check(probe); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(probe).Output()
	if err != nil {
		t.Fatalf("running %s: %v", probe, err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("making %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, out, 0o644); err != nil {
		t.Fatalf("writing %s: %v", path, err)
	}
	t.Logf("wrote %s: %d bytes", path, len(out))
}

// --------------------------------------------------------------------------
// resize_test.go

// What happens when the window changes size.
//
// Nothing else covers this. The recorded corpora call functions at a fixed
// size, and the recorded sessions never resize the pseudo-terminal. The shape
// of these tests is taken from jline3, whose LineReaderResizeTest checks that
// a resize does not draw the line twice, which is the fault this code can have.

// resizableSize reports a size a test can change between calls.
type resizableSize struct {
	cols int
	rows int
}

// size returns the width and height.
func (s *resizableSize) size() (int, int, bool) { return s.cols, s.rows, true }

// newResizeEnv returns an editor drawing to a buffer, and the size it reads.
func newResizeEnv(t *testing.T) (*env, *editor.Editor, *bytes.Buffer, *resizableSize) {
	t.Helper()
	sink := &bytes.Buffer{}
	sz := &resizableSize{cols: 80, rows: 24}
	tm := newTerm(sink, termOptions{Sizer: sz})
	h := &history{}
	_ = h.loadFrom("", DefaultHistoryEntries)
	ev := &env{
		term:            tm,
		keys:            newDecoder(&feedKeys{}),
		bb:              newBBCode(tm),
		history:         h,
		completions:     &completions{},
		promptMarker:    "> ",
		cpromptMarker:   "> ",
		opts:            editor.EditOptions{MatchPairs: DefaultMatchPairs, AutoPairs: DefaultAutoPairs, MultilineEOL: DefaultMultilineEOL, AutoPair: true},
		braceMatching:   false,
		hints:           false,
		inlineHelp:      true,
		multilineIndent: true,
		multiline:       true,
		completePreview: true,
	}
	e := &editor.Editor{Opts: ev.opts, TermW: 80, CurRows: 1}
	return ev, e, sink, sz
}

// TestResizeReportsAChange checks that a resize is only acted on when the
// width or the rows actually moved, since the redraw it causes is what makes
// a line flicker. bash 5.3 draws the line again for a change of the rows
// alone (backlog item 146).
func TestResizeReportsAChange(t *testing.T) {
	t.Parallel()
	ev, e, sink, sz := newResizeEnv(t)
	e.Input.Replace("hello")
	e.Pos = 5
	ev.refresh(e)
	sink.Reset()

	if ev.resize(e) {
		t.Error("a resize to the same width reported a change")
	}
	if sink.Len() != 0 {
		t.Errorf("a resize to the same width wrote %q", sink.String())
	}
	sz.rows = 10
	if !ev.resize(e) {
		t.Error("a resize to new rows reported no change")
	}
	if sink.Len() == 0 {
		t.Error("a resize to new rows drew nothing")
	}
	sz.cols = 40
	if !ev.resize(e) {
		t.Error("a resize to a new width reported no change")
	}
	if e.TermW != 40 {
		t.Errorf("the editor kept a width of %d, want 40", e.TermW)
	}
	if sink.Len() == 0 {
		t.Error("a resize to a new width drew nothing")
	}
}

// TestResizeDrawsTheLineOnce checks that a line is not drawn twice when the
// window narrows enough to wrap it.
//
// This is the fault jline3 has a regression test for: a resize that redraws
// without accounting for the rows already on screen leaves the old copy above
// the new one.
func TestResizeDrawsTheLineOnce(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name string
		from int
		to   int
	}{
		{"narrower, so the line wraps", 80, 40},
		{"narrower again, so it wraps further", 40, 20},
		{"wider, so it unwraps", 40, 80},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			ev, e, sink, sz := newResizeEnv(t)
			sz.cols = test.from
			e.TermW = test.from
			// Long enough to wrap at every width being tested, and made of a
			// word that can be counted in the output.
			e.Input.Replace(strings.Repeat("abcde ", 12))
			e.Pos = e.Input.Length()
			ev.refresh(e)
			sink.Reset()

			sz.cols = test.to
			ev.resize(e)

			// Counting has to be done on the text with the escape sequences
			// and the row breaks taken out, because a wrap can fall in the
			// middle of the word and a naive count then misses it.
			if got, want := countWord(sink.String(), "abcde"), 12; got != want {
				t.Errorf("the line was drawn with %d copies of the word, want %d.\nWhat it wrote:\n%q",
					got, want, sink.String())
			}
		})
	}
}

// TestResizeKeepsThePosition checks that the cursor stays on the same
// character when the window changes width, even though it moves to a
// different row and column on screen.
func TestResizeKeepsThePosition(t *testing.T) {
	t.Parallel()
	ev, e, _, sz := newResizeEnv(t)
	e.Input.Replace(strings.Repeat("x", 100))
	e.Pos = 50
	ev.refresh(e)

	_, before := ev.rowCol(e)
	sz.cols = 40
	ev.resize(e)
	_, after := ev.rowCol(e)

	if e.Pos != 50 {
		t.Errorf("the cursor moved to %d, want 50", e.Pos)
	}
	// A narrower window puts the same character further down the screen.
	if after.Row <= before.Row {
		t.Errorf("the cursor was on row %d at 80 columns and row %d at 40, want further down",
			before.Row, after.Row)
	}
}

// TestAResizeKeepsTheHintAtTheEnd checks a draw and a resize while the hint
// of a hinter shows at the end of the line and the cursor is at its start:
// the hint is drawn after the text and taken back out of the line after each
// draw, so that the line is what was typed (D163).
func TestAResizeKeepsTheHintAtTheEnd(t *testing.T) {
	t.Parallel()
	ev, e, sink, sz := newResizeEnv(t)
	e.Input.Replace("sel")
	e.Pos = 0
	e.Hint.WriteString("ect a, b from t")
	ev.suggested = true
	ev.refresh(e)
	if got := e.Input.String(); got != "sel" {
		t.Fatalf("after a draw the line is %q, want %q", got, "sel")
	}
	sink.Reset()
	sz.cols = 40
	ev.resize(e)
	if got := e.Input.String(); got != "sel" {
		t.Errorf("after a resize the line is %q, want %q", got, "sel")
	}
	rows, row, col := screenSized(sink.String(), 40, 0, false)
	if strings.TrimRight(rows[0], " ") != "> select a, b from t" || row != 0 || col != 2 {
		t.Errorf("after a resize the screen shows %q with the cursor at %d,%d, want the hint and the cursor at 0,2\n%q", rows, row, col, sink.String())
	}
}

// TestResizeWithContentBelowTheLine checks a resize while a completion menu or
// a search is showing, which is when the rows below the line have to be
// measured as well.
func TestResizeWithContentBelowTheLine(t *testing.T) {
	t.Parallel()
	ev, e, sink, sz := newResizeEnv(t)
	e.Input.Replace("select")
	e.Pos = 6
	e.Extra.Replace("[rline-info]1. one[/]\n[rline-info]2. two[/]\n")
	ev.refresh(e)
	sink.Reset()

	sz.cols = 40
	ev.resize(e)

	out := sink.String()
	for _, want := range []string{"select", "1. one", "2. two"} {
		if n := strings.Count(out, want); n != 1 {
			t.Errorf("%q appears %d times after the resize, want 1.\nWhat it wrote:\n%q",
				want, n, out)
		}
	}
}

// countWord counts a word in what was drawn.
//
// Everything that a row boundary puts in the middle of the text is taken out
// first: the escape sequences, the row breaks, the prompt drawn in front of
// every row, and the mark drawn at the end of a row that filled the terminal.
// Without that a word split across two rows is missed, and the count says the
// line was drawn less than once.
func countWord(out, word string) int {
	flat := stripEscapes(out)
	flat = strings.NewReplacer(
		"\r", "", "\n", "",
		"> ", "", "| ", "",
		"\u2190", "",
	).Replace(flat)
	return strings.Count(flat, word)
}

// hintHistory is the history of the tests of the hint at the end of the
// line, oldest first.
var hintHistory = []string{"select a, b from t", "echo one two", "ls -l"}

// feedHint runs the keys through an editor with hintHistory and the hinter,
// and with the completer when one is given, and with no wait for a hint. It
// returns the line, the cursor and what was drawn.
func feedHint(t *testing.T, keys string, hinter Hinter, completer Completer) (string, int, string) {
	t.Helper()
	return feedHintWith(t, keys, hinter, feedOpts{Completer: completer, Hints: completer != nil}, 0)
}

// feedHintAfter is feedHint with a wait of delay before a hint shows.
func feedHintAfter(t *testing.T, keys string, hinter Hinter, completer Completer, delay time.Duration) (string, int, string) {
	t.Helper()
	return feedHintWith(t, keys, hinter, feedOpts{Completer: completer, Hints: completer != nil}, delay)
}

// feedHintWith is feedHint with the options of opts and a wait of delay.
func feedHintWith(t *testing.T, keys string, hinter Hinter, opts feedOpts, delay time.Duration) (string, int, string) {
	t.Helper()
	ev, sink := feedEnv(t, keys, opts)
	ev.hinter, ev.hintDelay = hinter, delay
	for _, entry := range hintHistory {
		ev.history.push(entry)
	}
	e := &editor.Editor{Opts: ev.opts, TermW: 80, CurRows: 1}
	ev.runEditLoop(e)
	ev.term.flush()
	return e.Input.String(), e.Pos, sink.String()
}

// TestTheKeysTakeTheHistoryHint checks which keys take the hint of the
// history, as fish takes its suggestion (D157). At the end of the line,
// forward-char and end-of-line take all of it: Right, C-f, End and C-e.
// forward-word takes one word of it, and the rest stays as a hint: M-f.
// Elsewhere the keys do what they do. Enter takes none. Undo takes back
// what a key took, as one change. A key that brings the cursor back to the
// end of the line shows the hint again, so the next key takes it (D163).
func TestTheKeysTakeTheHistoryHint(t *testing.T) {
	t.Parallel()
	const all = "select a, b from t"
	for _, tc := range []struct {
		name, keys, want string
		cursor           int
	}{
		{"Right takes all of it", "sel" + kRight + kEnter, all, len(all)},
		{"C-f takes all of it", "sel" + kCtrlF + kEnter, all, len(all)},
		{"End takes all of it", "sel" + kEnd + kEnter, all, len(all)},
		{"C-e takes all of it", "sel" + kCtrlE + kEnter, all, len(all)},
		{"M-f takes a word", "sel" + kAltF + kEnter, "select", 6},
		{"M-f takes the next word", "sel" + kAltF + kAltF + kEnter, "select a", 8},
		{"the rest stays after M-f", "sel" + kAltF + kCtrlE + kEnter, all, len(all)},
		{"the keys of M-f come one at a time", "sel" + kEsc + kPause + "f" + kEnter, "select", 6},
		{"a numeric argument keeps it", "sel" + "\x1b2" + kCtrlF + kEnter, all, len(all)},
		{"a slow numeric argument keeps it", "sel" + kEsc + kPause + "2" + kPause + kCtrlF + kEnter, all, len(all)},
		{"Enter takes none", "sel" + kEnter, "sel", 3},
		{"a pause keeps it", "sel" + kPause + kEnd + kEnter, all, len(all)},
		{"undo takes it back", "sel" + kEnd + kUndo + kEnter, "sel", 3},
		{"undo takes back the word", "sel" + kAltF + kUndo + kEnter, "sel", 3},
		{"Right before the end moves", "sel" + kLeft + kRight + kEnter, "sel", 3},
		{"End before the end moves", "sel" + kLeft + kEnd + kEnter, "sel", 3},
		{"C-f after the cursor came back to the end takes it", "sel" + kLeft + kRight + kCtrlF + kEnter, all, len(all)},
		{"another key ends it", "sel" + kCtrlA + kCtrlE + kEnter, "sel", 3},
		{"the newest entry that starts with the line", "e" + kEnd + kEnter, "echo one two", 12},
		{"no entry starts with the line", "x" + kEnd + kEnter, "x", 1},
		{"the whole entry gives none", "ls -l" + kCtrlF + kEnter, "ls -l", 5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, cursor, _ := feedHint(t, tc.keys, HistoryHint, nil)
			if got != tc.want || cursor != tc.cursor {
				t.Errorf("the line is %q with the cursor at %d, want %q at %d", got, cursor, tc.want, tc.cursor)
			}
		})
	}
}

// TestUniversalArgumentKeepsTheHint checks that the hint stays while a
// numeric argument of universal-argument comes in, with no key sequence
// that waits, so that C-f after it takes the hint (D157).
func TestUniversalArgumentKeepsTheHint(t *testing.T) {
	t.Parallel()
	opts := feedOpts{Inputrc: []string{`"\C-u": universal-argument`}}
	if got, _, _ := feedHintWith(t, "sel"+kCtrlU+kCtrlF+kEnter, HistoryHint, opts, 0); got != "select a, b from t" {
		t.Errorf("the line is %q, want %q", got, "select a, b from t")
	}
}

// TestTheHistoryHintIsDrawnAtTheEnd checks when the hint of the history is
// drawn: after a typed character, at the end of the line (D157). A key that
// is not typed and brings the cursor back to the end draws it too, a key
// that moves the cursor back into the line leaves it on the screen, and so
// does a character typed in the middle (D163). Each case looks at the screen
// when the keys ran out, before any Enter.
func TestTheHistoryHintIsDrawnAtTheEnd(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, keys string
		hinter     Hinter
		want       string
	}{
		{"at the end", "sel", HistoryHint, "> select a, b from t"},
		{"after an edit in the middle", "sl" + kLeft + "e", HistoryHint, "> select a, b from t"},
		{"after a key that is not typed", "sel" + kCtrlA + kCtrlE, HistoryHint, "> select a, b from t"},
		{"after a key that leaves the cursor before the end", "sel" + kCtrlA, HistoryHint, "> select a, b from t"},
		{"while the Esc of M-f waits", "sel" + kEsc + kPause, HistoryHint, "> select a, b from t"},
		{"while a numeric argument waits", "sel" + kEsc + kPause + "2", HistoryHint, "(arg: 2) select a, b from t"},
		{"while a numeric argument waits before the end", "sel" + kCtrlA + kEsc + kPause + "2", HistoryHint, "(arg: 2) select a, b from t"},
		{"the rest after M-f", "sel" + kAltF, HistoryHint, "> select a, b from t"},
		{"with no hinter", "sel", nil, "> sel"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, _, out := feedHint(t, tc.keys, tc.hinter, nil)
			if got := strings.TrimRight(screenOf(out, 80)[0], " "); got != tc.want {
				t.Errorf("the screen shows %q, want %q", got, tc.want)
			}
		})
	}
	// Each step of a numeric argument draws the hint at the end of the line
	// too, while the cursor is at its start (D164).
	if _, _, out := feedHint(t, "sel"+kCtrlA+kEsc+kPause+"2", HistoryHint, nil); !strings.Contains(out, "\r(arg: 1) select a, b from t") {
		t.Errorf("the step (arg: 1) did not draw the hint at the end of the line\n%q", out)
	}
	// After an edit in the middle, End moves the cursor and takes nothing.
	if got, cursor, _ := feedHint(t, "sl"+kLeft+"e"+kEnd+kEnter, HistoryHint, nil); got != "sel" || cursor != 3 {
		t.Errorf("after an edit in the middle End gave %q at %d, want %q at 3", got, cursor, "sel")
	}
	// The cursor stays where it is while the hint shows at the end of the
	// line. Right and C-f before the end move the cursor and take nothing,
	// and at the end C-f takes the hint (D163).
	_, _, out := feedHint(t, "sel"+kCtrlA+kRight, HistoryHint, nil)
	if rows, row, col := screenSized(out, 80, 0, false); strings.TrimRight(rows[0], " ") != "> select a, b from t" || row != 0 || col != 3 {
		t.Errorf("after C-a and Right the screen shows %q with the cursor at %d,%d, want the hint and the cursor at 0,3", rows, row, col)
	}
	for _, tc := range []struct{ keys, want string }{
		{"sel" + kCtrlA + kRight + kEnter, "sel"},
		{"sel" + kCtrlA + kCtrlF + kCtrlF + kEnter, "sel"},
		{"sel" + kCtrlA + kCtrlF + kCtrlF + kCtrlF + kCtrlF + kEnter, "select a, b from t"},
	} {
		if got, _, _ := feedHint(t, tc.keys, HistoryHint, nil); got != tc.want {
			t.Errorf("%q gave %q, want %q", tc.keys, got, tc.want)
		}
	}
}

// TestTheHistoryHintWaitsForTheDelay checks the history hint with a wait
// of WithHintDelay, as the completion hint waits (D157). A key that comes
// before the wait is over finds no hint, and a key after it finds one. The
// rest of the hint after M-f is on the screen at once, so the next key takes
// it without a wait.
func TestTheHistoryHintWaitsForTheDelay(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, keys, want string }{
		{"before the wait", "sel" + kEnd + kEnter, "sel"},
		{"after the wait", "sel" + kPause + kEnd + kEnter, "select a, b from t"},
		{"the rest after M-f", "sel" + kPause + kAltF + kCtrlE + kEnter, "select a, b from t"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got, _, _ := feedHintAfter(t, tc.keys, HistoryHint, nil, time.Hour); got != tc.want {
				t.Errorf("the line is %q, want %q", got, tc.want)
			}
		})
	}
}

// TestAHintIsTakenOnlyAtTheEnd checks takeHint itself: with the cursor
// before the end of the line, a key does what it does, even with a hint
// held (D157).
func TestAHintIsTakenOnlyAtTheEnd(t *testing.T) {
	t.Parallel()
	ev, _ := feedEnv(t, "", feedOpts{})
	ev.ensureKeymaps()
	l := readline.New(ev.keymap, &readline.History{})
	l.Edit("sel", 1)
	ev.suggestion = "ect"
	if ev.takeHint(l, "forward-char") || l.Text() != "sel" || l.Point() != 1 {
		t.Errorf("forward-char before the end took the hint: %q at %d", l.Text(), l.Point())
	}
	l.Edit("sel", 3)
	if !ev.takeHint(l, "forward-char") || l.Text() != "select" {
		t.Errorf("forward-char at the end gave %q, want %q", l.Text(), "select")
	}
}

// TestACompletionHintComesBeforeTheHistoryHint checks that the history hint
// shows only when no completion hint shows, and that a completion hint is
// taken as before: by Right, and not by End (D46, D157).
func TestACompletionHintComesBeforeTheHistoryHint(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, keys string
		completer  Completer
		want       string
	}{
		{"Right takes the completion", "sel" + kRight + kEnter, manyWords("selection"), "selection"},
		{"End leaves the completion", "sel" + kEnd + kEnter, manyWords("selection"), "sel"},
		{"two completions leave the history hint", "sel" + kEnd + kEnter,
			manyWords("selection", "selfish"), "select a, b from t"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, _, out := feedHint(t, tc.keys, HistoryHint, tc.completer)
			drawn := stripEscapes(out)
			if got != tc.want {
				t.Errorf("the line is %q, want %q", got, tc.want)
			}
			if tc.want != "select a, b from t" && strings.Contains(drawn, "ect a, b") {
				t.Errorf("the history hint was drawn with a completion hint\ndrawn: %s", drawn)
			}
		})
	}
}

// TestAProgramGivesItsOwnHint checks WithHinter: the hinter of the program
// gets the line and the history newest first, and can fall back on
// HistoryHint (D157). After End took the hint, the cursor is at the end of
// the new line, and the hinter is asked about it (D163).
func TestAProgramGivesItsOwnHint(t *testing.T) {
	t.Parallel()
	var lines []string
	var seen []string
	hinter := HinterFunc(func(line string, history iter.Seq[string]) string {
		lines = append(lines, line)
		if line == "q" {
			seen = slices.Collect(history)
			return "uit"
		}
		return HistoryHint.Hint(line, history)
	})
	if got, _, _ := feedHint(t, "q"+kEnd+kEnter, hinter, nil); got != "quit" {
		t.Errorf("the hint of the program gave %q, want %q", got, "quit")
	}
	if want := []string{"ls -l", "echo one two", "select a, b from t"}; !slices.Equal(seen, want) {
		t.Errorf("the hinter saw the history %q, want %q, newest first", seen, want)
	}
	if want := []string{"q", "quit"}; !slices.Equal(lines, want) {
		t.Errorf("the hinter was asked for %q, want %q", lines, want)
	}
	if got, _, _ := feedHint(t, "ec"+kEnd+kEnter, hinter, nil); got != "echo one two" {
		t.Errorf("the hinter that falls back on HistoryHint gave %q, want %q", got, "echo one two")
	}
}

// TestTheHintStaysAtTheEndInOneRow checks the hint of the history in the row
// of horizontal-scroll-mode, after C-a takes the cursor back to the start
// of the line: the hint stays at the end of the line, and the cursor is at
// the start of the text (D163).
func TestTheHintStaysAtTheEndInOneRow(t *testing.T) {
	t.Parallel()
	ev, sink := feedEnv(t, "sel"+kCtrlA, feedOpts{Inputrc: []string{"set horizontal-scroll-mode on"}})
	ev.term.sz = fixedSize{cols: 40, rows: 24}
	ev.term.updateDim()
	ev.promptMarker = "$ "
	ev.hinter = HistoryHint
	for _, entry := range hintHistory {
		ev.history.push(entry)
	}
	e := &editor.Editor{Opts: ev.opts, TermW: 40, CurRows: 1}
	ev.runEditLoop(e)
	ev.term.flush()
	out := sink.String()
	rows, row, col := screenSized(out, 40, 0, false)
	if strings.TrimRight(rows[0], " ") != "$ select a, b from t" || row != 0 || col != 2 {
		t.Errorf("the row shows %q with the cursor at %d,%d, want the hint and the cursor at 0,2\n%q", rows, row, col, out)
	}
}

// TestTheHinterHintsAfterEveryEdit checks that the hinter gives its hint
// after any key that changes the line or moves the cursor and leaves the
// cursor at the end of the line, as fish shows its suggestion (D163):
// Backspace, a kill, a walk of the history, C-e and Right. A key that moves
// the cursor back into the line leaves the hint on the screen, and asks
// nothing, and so do C-e and Right after it. A typed character in the middle
// asks the hinter, and a deletion in the middle takes the hint away, as fish
// 4.9.3 did on 2026-12-06. It gives none while the prompt of a search
// shows. The completion hint
// still comes only after a typed character (D46). Each case looks at the
// screen when the keys ran out, before any Enter, and counts the times that
// the hinter was asked.
func TestTheHinterHintsAfterEveryEdit(t *testing.T) {
	t.Parallel()
	// mark gives the hint " #" for any line that is not empty, so that a
	// line of the history gets a hint too.
	mark := func(asked *int) Hinter {
		return HinterFunc(func(line string, _ iter.Seq[string]) string {
			*asked++
			if line == "" {
				return ""
			}
			return " #"
		})
	}
	for _, tc := range []struct {
		name, keys string
		// history uses HistoryHint, and the hinter mark when false.
		history bool
		want    string
		asked   int
	}{
		{"Backspace", "selx" + kBackspace, true, "> select a, b from t", 5},
		{"a kill", "select a, b" + kCtrlW, true, "> select a, b from t", 12},
		{"a walk of the history", kUp, false, "> ls -l #", 1},
		{"a walk of the history and back", kUp + kUp + kDown, false, "> ls -l #", 3},
		{"Backspace to an empty line", "s" + kBackspace, false, ">", 2},
		{"C-e", "ab" + kCtrlA + kCtrlE, false, "> ab #", 2},
		{"Right to the end", "ab" + kLeft + kRight, false, "> ab #", 2},
		{"a move that ends before the end", "ab" + kLeft, false, "> ab #", 2},
		{"a character typed in the middle", "ab" + kLeft + "x", false, "> axb #", 3},
		{"a deletion in the middle", "abc" + kLeft + kBackspace, false, "> ac", 3},
		{"C-e after a deletion in the middle", "abc" + kLeft + kBackspace + kCtrlE, false, "> ac #", 4},
		{"an incremental search", "ab" + "\x12" + "ls", false, "(reverse-i-search)`ls': ls -l", 2},
		{"Backspace in a non-incremental search", "ab" + "\x1bp" + "lx" + kBackspace, false, "> :l", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			asked := 0
			hinter := mark(&asked)
			if tc.history {
				hinter = HinterFunc(func(line string, history iter.Seq[string]) string {
					asked++
					return HistoryHint.Hint(line, history)
				})
			}
			_, _, out := feedHint(t, tc.keys, hinter, nil)
			if got := strings.TrimRight(screenOf(out, 80)[0], " "); got != tc.want {
				t.Errorf("the screen shows %q, want %q", got, tc.want)
			}
			if asked != tc.asked {
				t.Errorf("the hinter was asked %d times, want %d", asked, tc.asked)
			}
		})
	}
	// After Backspace, Right takes the hint of the history and not a
	// completion hint, which comes only after a typed character. A wait of
	// WithHintDelay holds back the hint after Backspace, as it holds it back
	// after a typed character.
	for _, tc := range []struct {
		name, keys string
		delay      time.Duration
		want       string
	}{
		{"Right after Backspace", "selx" + kBackspace + kRight + kEnter, 0, "select a, b from t"},
		{"End before the wait", "selx" + kBackspace + kEnd + kEnter, time.Hour, "sel"},
		{"End after the wait", "selx" + kBackspace + kPause + kEnd + kEnter, time.Hour, "select a, b from t"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			opts := feedOpts{Completer: manyWords("selection"), Hints: true}
			if got, _, _ := feedHintWith(t, tc.keys, HistoryHint, opts, tc.delay); got != tc.want {
				t.Errorf("the line is %q, want %q", got, tc.want)
			}
		})
	}
}

// TestAHistoryHintOfSeveralLinesIsDrawnInItsRows checks how the hint of an
// entry of several lines is drawn (backlog item 185). The hint goes into
// the line after the cursor while the line is drawn, in the style
// rline-hint, and comes back out after it (D157). So on a terminal that
// draws rows, each line of the entry after the first goes on a row of its
// own below the line, after the prompt of a row after the first, as a
// newline of the line does (D96). In one row, with horizontal-scroll-mode,
// the hint goes in the row after the cursor, and its newline shows as ^J, as
// readline shows a newline in one row (D126). The cursor stays after the
// typed text in both, and C-e takes the whole entry. A dumb terminal shows
// no hint, so C-e takes nothing there.
func TestAHistoryHintOfSeveralLinesIsDrawnInItsRows(t *testing.T) {
	t.Parallel()
	const entry = "select a,\nb from t"
	// sgr matches an escape sequence of color. The style rline-hint is
	// ansi-darkgray, which is ESC [ 90 m in 16 colors.
	const (
		sgr      = `\x1b\[[0-9;]*m`
		darkgray = "\x1b[90m"
	)
	for _, tc := range []struct {
		name     string
		inputrc  []string
		want     []string
		row, col int
		// styled are the parts of the hint that are written in its style
		// when sel is typed.
		styled []string
	}{
		{"on a terminal that draws rows", nil, []string{"> select a,", "| b from t"}, 0, 5, []string{"ect a,", "b from t"}},
		// The row is written as it changes, so a column of the hint that
		// a typed character did not change is not written again. The
		// columns of the row are checked in place of the bytes.
		{"in one row", []string{"set horizontal-scroll-mode on"}, []string{"> select a,^Jb from t"}, 0, 5, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ev, sink := feedEnv(t, "", feedOpts{Inputrc: tc.inputrc})
			ev.term.color = true
			ev.term.palette = ansi.PaletteANSI16
			for _, st := range defaultStyles {
				ev.bb.styleDef(st[0], st[1])
			}
			ev.hinter = HistoryHint
			ev.history.push(entry)
			ev.promptMarker, ev.cpromptMarker = "> ", "| "
			var out string
			var oneRow bool
			var cells []dumbCell
			src := &snapKeys{feedKeys: &feedKeys{keys: "sel"}}
			src.snap = func() {
				ev.term.flush()
				out = sink.String()
				oneRow, cells = ev.oneRow, slices.Clone(ev.dumbShown.row)
			}
			isUTF8, cLocale := ev.keys.isUTF8, ev.keys.cLocale
			ev.keys = newDecoder(src)
			ev.keys.isUTF8, ev.keys.cLocale = isUTF8, cLocale
			ev.editLine("")
			if !src.snapped {
				t.Fatal("the line ended before the keys ran out")
			}
			rows, row, col := screenSized(regexp.MustCompile(sgr).ReplaceAllString(out, ""), 80, 0, false)
			for i := range rows {
				rows[i] = strings.TrimRight(rows[i], " ")
			}
			if !slices.Equal(rows, tc.want) || row != tc.row || col != tc.col {
				t.Errorf("the screen shows %q with the cursor at %d,%d, want %q at %d,%d\nrline wrote %q",
					rows, row, col, tc.want, tc.row, tc.col, out)
			}
			for _, part := range tc.styled {
				if !strings.Contains(out, darkgray+part) {
					t.Errorf("%q is not written in the style of the hint in %q", part, out)
				}
			}
			if oneRow != (tc.inputrc != nil) {
				t.Fatalf("the line is drawn in one row: %v, want %v", oneRow, tc.inputrc != nil)
			}
			hint := ev.bb.style("rline-hint")
			for i, cell := range cells {
				// The prompt and sel take the first 5 columns.
				if styled := cell.attr == hint; styled != (i >= 5) {
					t.Errorf("column %d, %q, is in the style of the hint: %v, want %v", i, cell.text, styled, i >= 5)
				}
			}
		})
	}
	// A dumb terminal shows no hint (D119), so C-e takes none there.
	for _, tc := range []struct {
		name    string
		inputrc []string
		dumb    bool
		want    string
	}{
		{"on a terminal that draws rows", nil, false, entry},
		{"in one row", []string{"set horizontal-scroll-mode on"}, false, entry},
		{"on a dumb terminal", nil, true, "sel"},
	} {
		ev, _ := feedEnv(t, "sel"+kCtrlE+kEnter, feedOpts{Inputrc: tc.inputrc})
		if tc.dumb {
			ev.setDumb()
		}
		ev.hinter = HistoryHint
		ev.history.push(entry)
		if got, _, _ := ev.editLine("> "); got != tc.want {
			t.Errorf("%s, C-e gave the line %q, want %q", tc.name, got, tc.want)
		}
	}
}

// TestTheHintOptions checks that WithHistoryHint is off by default, that it
// is WithHinter(HistoryHint), and that Set takes both options (D157).
func TestTheHintOptions(t *testing.T) {
	t.Parallel()
	p := newHistoryPrompt(t)
	if p.env.hinter != nil {
		t.Errorf("by default the hinter is %v, want none", p.env.hinter)
	}
	p = newHistoryPrompt(t, WithHistoryHint(true))
	if p.env.hinter != HistoryHint {
		t.Errorf("WithHistoryHint(true) gave the hinter %v, want HistoryHint", p.env.hinter)
	}
	mine := HinterFunc(func(string, iter.Seq[string]) string { return "mine" })
	if err := p.Set(WithHinter(mine)); err != nil {
		t.Fatal(err)
	}
	if got := p.env.hinter.Hint("", nil); got != "mine" {
		t.Errorf("after Set(WithHinter) the hinter gave %q, want %q", got, "mine")
	}
	if err := p.Set(WithHistoryHint(false)); err != nil {
		t.Fatal(err)
	}
	if p.env.hinter != nil {
		t.Errorf("after Set(WithHistoryHint(false)) the hinter is %v, want none", p.env.hinter)
	}
}

// TestHistoryHintIsTheNewestLongerEntry checks HistoryHint itself: the
// rest of the newest entry that starts with the line and is longer (D157).
// The history is newest first. An entry that is the line itself is no
// hint, and an older entry that is longer is.
func TestHistoryHintIsTheNewestLongerEntry(t *testing.T) {
	t.Parallel()
	history := slices.Values([]string{"select", "select 2", "select 1", "x"})
	for _, tc := range []struct{ line, want string }{
		{"sel", "ect"},
		{"select", " 2"},
		{"select 2", ""},
		{"select 1", ""},
		{"", ""},
		{"y", ""},
	} {
		if got := HistoryHint.Hint(tc.line, history); got != tc.want {
			t.Errorf("HistoryHint.Hint(%q) is %q, want %q", tc.line, got, tc.want)
		}
	}
}
