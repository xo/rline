package rline

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/xo/rline/internal/editor"
	"github.com/xo/rline/internal/pin"
	"github.com/xo/rline/internal/text"
)

// --------------------------------------------------------------------------
// completions_test.go

const (
	// completionsCorpusPath holds what the C completion code did.
	completionsCorpusPath = "testdata/completions.txt"

	// completionsProbePath is where tools/build-probe-completions.sh puts
	// the probe.
	completionsProbePath = ".build/probe-completions"
)

// completionClasses is the order the probe names a character class by.
var completionClasses = []text.CharClass{
	nil, text.CharIsNonSeparator, text.CharIsIDLetter, text.CharIsFileNameLetter,
}

// TestCompletionsPort replays every recorded call to the C completion code
// and checks that the Go port does the same. It departs from one recorded
// case: the C cuts the shared start of the completions inside a character,
// and the port ends it at the last whole character, as readline does.
// wholeCharacters turns the answer of the C into the answer of the port.
func TestCompletionsPort(t *testing.T) {
	if *update {
		regenerateCompletions(t)
	}
	b, err := os.ReadFile(completionsCorpusPath)
	if err != nil {
		t.Fatalf("reading the corpus: %v (run tools/build-probe-completions.sh, then go test -update)", err)
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	// A floor would let the corpus shrink. These tests are driven by the
	// corpus rather than replaying a script against it, so a line that goes
	// missing is one case fewer checked and nothing else: measured by
	// deleting a line from the middle and watching the suite stay green.
	// The exact count is the smallest thing that notices, and changing it is
	// a deliberate edit beside the corpus it describes.
	if len(lines) != 1647 {
		t.Fatalf("testdata/completions.txt holds %d lines, want %d: a corpus that changed size "+
			"was either regenerated on purpose, in which case set this number, "+
			"or lost lines, in which case it now checks less than it says",
			len(lines), 1647)
	}
	counts := make(map[string]int, 16)
	bad := 0
	for i, line := range lines {
		kind, diff := checkCompletionLine(t, line)
		counts[kind]++
		if diff == "" {
			continue
		}
		bad++
		if bad <= maxReported {
			t.Errorf("%s:%d: %s\n  %s", completionsCorpusPath, i+1, diff, line)
		}
	}
	if bad > maxReported {
		t.Errorf("%d differences in total, %d shown", bad, maxReported)
	}
	for _, kind := range []string{
		"add", "display", "hint", "apply", "applymissing", "sort", "prefix",
		"prefixmixed", "word", "qword",
	} {
		if counts[kind] == 0 {
			t.Errorf("the corpus holds no %s cases", kind)
		}
	}
	t.Logf("checked %d cases: %v", len(lines), counts)
}

// checkCompletionLine checks one recorded case.
func checkCompletionLine(t *testing.T, line string) (string, string) {
	t.Helper()
	f := strings.Fields(line)
	if len(f) == 0 {
		return "", "empty line"
	}
	p := &fieldReader{t: t, f: f, i: 1}
	switch f[0] {
	case "add":
		maxOffers := p.num()
		in := p.list()
		c := &completions{completerMax: maxOffers}
		for i, entry := range in {
			if got, want := c.add(Candidate{Replacement: entry}), p.flag(); got != want {
				return f[0], fmt.Sprintf("add %d of %q reported %v, want %v", i, entry, got, want)
			}
		}
		return f[0], diffCompletionViews(t, c, p)
	case "display":
		repl, display, help := p.nullableStr(), p.nullableStr(), p.nullableStr()
		wantShown, wantHelp := p.nullableStr(), p.nullableStr()
		c := &completions{completerMax: 10}
		c.add(Candidate{Replacement: repl, Display: display, Help: help})
		gotShown, gotHelp, ok := c.displayAt(0)
		if !ok {
			return f[0], "there is no completion to show"
		}
		// A Go caller cannot pass the absence of a string, so an empty
		// display means the same as none at all and shows the replacement.
		// The C code keeps them apart and shows the empty one. This is the
		// one place the two differ, and it is recorded in docs/PORT.md.
		if display == "" {
			wantShown = repl
		}
		if gotShown != wantShown || gotHelp != wantHelp {
			return f[0], fmt.Sprintf("displayAt gave %q and %q, want %q and %q",
				gotShown, gotHelp, wantShown, wantHelp)
		}
	case "hint":
		repl, before := p.str(), p.num()
		wantHint, wantHelp := p.next(), p.next()
		c := &completions{completerMax: 10}
		c.add(Candidate{Replacement: repl, Help: "help", DeleteBefore: before})
		hint, help, ok := c.hintAt(0)
		if !ok {
			if wantHint != "!" {
				return f[0], fmt.Sprintf("hintAt(%q, %d) found none, want %s", repl, before, wantHint)
			}
			return f[0], ""
		}
		if h := hexOrDash([]byte(hint)); h != wantHint {
			return f[0], fmt.Sprintf("hintAt(%q, %d) = %s, want %s", repl, before, h, wantHint)
		}
		if h := hexOrDash([]byte(help)); h != wantHelp {
			return f[0], fmt.Sprintf("hintAt(%q, %d) help = %s, want %s", repl, before, h, wantHelp)
		}
	case "apply":
		line, pos, repl := p.str(), p.num(), p.str()
		before, after, wantRes, wantBuf := p.num(), p.num(), p.num(), p.next()
		c := &completions{completerMax: 10}
		c.add(Candidate{Replacement: repl, DeleteBefore: before, DeleteAfter: after})
		buf := &text.Buffer{}
		buf.AppendString(line)
		if got := c.apply(0, buf, pos); got != wantRes {
			return f[0], fmt.Sprintf("apply gave %d, want %d (buffer %q)", got, wantRes, buf.String())
		}
		if got := hexOrDash(buf.Bytes()); got != wantBuf {
			return f[0], fmt.Sprintf("apply left the buffer %s, want %s", got, wantBuf)
		}
	case "applymissing":
		index, wantRes, wantBuf := p.num(), p.num(), p.next()
		c := &completions{}
		buf := &text.Buffer{}
		buf.AppendString("line")
		if got := c.apply(index, buf, 2); got != wantRes {
			return f[0], fmt.Sprintf("apply at %d gave %d, want %d", index, got, wantRes)
		}
		if got := hexOrDash(buf.Bytes()); got != wantBuf {
			return f[0], fmt.Sprintf("apply at %d left the buffer %s, want %s", index, got, wantBuf)
		}
	case "sort":
		in := p.list()
		c := &completions{completerMax: 100}
		for _, entry := range in {
			c.add(Candidate{Replacement: entry})
		}
		c.sort()
		want := p.list()
		if c.count() != len(want) {
			return f[0], fmt.Sprintf("sorting left %d, want %d", c.count(), len(want))
		}
		for i, w := range want {
			got, _, _ := c.displayAt(i)
			if got != w {
				return f[0], fmt.Sprintf("sorted entry %d is %q, want %q", i, got, w)
			}
		}
	case "prefix":
		line, pos, before := p.str(), p.num(), p.num()
		in := p.list()
		wantRes, wantBuf := p.num(), p.next()
		wantRes, wantBuf, cut := wholeCharacters(t, wantRes, wantBuf)
		c := &completions{completerMax: 100}
		for _, entry := range in {
			c.add(Candidate{Replacement: entry, DeleteBefore: before})
		}
		buf := &text.Buffer{}
		buf.AppendString(line)
		if got := c.applyLongestPrefix(buf, pos); got != wantRes {
			return f[0], fmt.Sprintf("applyLongestPrefix gave %d, want %d (buffer %q)",
				got, wantRes, buf.String())
		}
		if got := hexOrDash(buf.Bytes()); got != wantBuf {
			return f[0], fmt.Sprintf("applyLongestPrefix left the buffer %s, want %s", got, wantBuf)
		}
		wantBefores := p.num()
		if c.count() != wantBefores {
			return f[0], fmt.Sprintf("the list holds %d, want %d", c.count(), wantBefores)
		}
		for i := range wantBefores {
			if got, want := c.items[i].deleteBefore, p.num()-cut; got != want {
				return f[0], fmt.Sprintf("entry %d takes away %d before, want %d", i, got, want)
			}
		}
	case "prefixmixed":
		// The same as "prefix", except that each entry names how much of the
		// line it takes away. When they do not agree there is nothing safe
		// to fill in, which "prefix" cannot show, because it gives every
		// entry the same count.
		line, pos := p.str(), p.num()
		in := p.list()
		befores := make([]int, p.num())
		for i := range befores {
			befores[i] = p.num()
		}
		wantRes, wantBuf := p.num(), p.next()
		wantRes, wantBuf, cut := wholeCharacters(t, wantRes, wantBuf)
		c := &completions{completerMax: 100}
		for i, entry := range in {
			c.add(Candidate{Replacement: entry, DeleteBefore: befores[i]})
		}
		buf := &text.Buffer{}
		buf.AppendString(line)
		if got := c.applyLongestPrefix(buf, pos); got != wantRes {
			return f[0], fmt.Sprintf("applyLongestPrefix gave %d, want %d (buffer %q)",
				got, wantRes, buf.String())
		}
		if got := hexOrDash(buf.Bytes()); got != wantBuf {
			return f[0], fmt.Sprintf("applyLongestPrefix left the buffer %s, want %s", got, wantBuf)
		}
		wantCount := p.num()
		if c.count() != wantCount {
			return f[0], fmt.Sprintf("the list holds %d, want %d", c.count(), wantCount)
		}
		for i := range wantCount {
			if got, want := c.items[i].deleteBefore, p.num()-cut; got != want {
				return f[0], fmt.Sprintf("entry %d takes away %d before, want %d", i, got, want)
			}
		}
	case "word", "qword":
		return f[0], checkWordCase(t, f[0] == "qword", p)
	default:
		return f[0], "unknown kind of case"
	}
	return f[0], ""
}

// checkWordCase checks one recorded word or quoted word completion.
func checkWordCase(t *testing.T, quoted bool, p *fieldReader) string {
	t.Helper()
	input, cursor, class := p.str(), p.num(), p.num()
	var escape byte
	var quotes string
	if quoted {
		escape = mustHex(t, p.next())[0]
		// The probe writes a null pointer when the caller named no quotes,
		// which means the default pair.
		quotes = p.nullableStr()
	}
	adds := p.list()
	wantWord := p.str()

	// The completer writes down the word it was handed and offers a fixed
	// set, which is how the deletion counts become readable.
	captured := ""
	inner := CompleterFunc(func(cenv *Completion, prefix string) {
		captured = prefix
		for _, a := range adds {
			cenv.add(Candidate{Replacement: a})
		}
	})
	c := &completions{}
	isWordChar := completionClasses[class]
	c.setCompleter(CompleterFunc(func(cenv *Completion, prefix string) {
		if quoted {
			completeQWordEx(cenv, prefix, inner, isWordChar, escape, quotes)
		} else {
			completeWord(cenv, prefix, inner, isWordChar)
		}
	}), nil)
	c.generate(input, cursor, 100)

	if captured != wantWord {
		return fmt.Sprintf("the completer was handed %q, want %q", captured, wantWord)
	}
	want := p.rawList()
	if c.count() != len(want) {
		return fmt.Sprintf("offered %d completions %v, want %d %q", c.count(), c.items, len(want), want)
	}
	for i, w := range want {
		cm := c.items[i]
		got := fmt.Sprintf("%s:%d:%d", hexOrDash([]byte(cm.replacement)), cm.deleteBefore, cm.deleteAfter)
		if got != w {
			return fmt.Sprintf("completion %d is %s, want %s", i, got, w)
		}
	}
	return ""
}

// diffCompletionViews compares what the menu would show for each completion
// against the rest of a recorded line.
func diffCompletionViews(t *testing.T, c *completions, p *fieldReader) string {
	t.Helper()
	n := p.num()
	if c.count() != n {
		return fmt.Sprintf("the list holds %d, want %d", c.count(), n)
	}
	for i := range n {
		want := p.next()
		display, help, _ := c.displayAt(i)
		hint, hintHelp, hintOK := c.hintAt(i)
		got := fmt.Sprintf("%s:%s:%s", hexOrDash([]byte(display)), nullableHex(help, help != ""), nullableHex(hint, hintOK))
		_ = hintHelp
		if got != want {
			return fmt.Sprintf("completion %d shows %s, want %s", i, got, want)
		}
	}
	return ""
}

// nullableHex renders a value the probe writes as a null pointer when it is
// not there.
func nullableHex(s string, present bool) string {
	if !present {
		return "!"
	}
	return hexOrDash([]byte(s))
}

// regenerateCompletions runs the C probe and writes the corpus.
func regenerateCompletions(t *testing.T) {
	t.Helper()
	if _, err := os.Stat(completionsProbePath); err != nil {
		t.Fatalf("no probe at %s: run tools/build-probe-completions.sh", completionsProbePath)
	}
	if err := pin.Check(completionsProbePath); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(completionsProbePath).Output()
	if err != nil {
		t.Fatalf("running the probe: %v", err)
	}
	if err := os.WriteFile(completionsCorpusPath, out, 0o644); err != nil {
		t.Fatalf("writing %s: %v", completionsCorpusPath, err)
	}
	t.Logf("wrote %s: %d bytes", completionsCorpusPath, len(out))
}

// --------------------------------------------------------------------------
// completers_test.go

// collect runs a completer over a line and returns what it offered.
func collect(t *testing.T, c *completions, input string, cursor, maxOffers int) []completion {
	t.Helper()
	c.generate(input, cursor, maxOffers)
	return c.items
}

// TestCompleteQWordUsesTheUsualQuoting checks that the short form is the long
// form with a backslash and the two usual quotes.
func TestCompleteQWordUsesTheUsualQuoting(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name  string
		input string
	}{
		{"a plain word", "ls fi"},
		{"inside single quotes", "ls 'my fi"},
		{"inside double quotes", "ls \"my fi"},
		{"an escaped space", "ls my\\ fi"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			inner := CompleterFunc(func(cenv *Completion, _ string) {
				cenv.add(Candidate{Replacement: "my file.txt"})
			})
			short := &completions{}
			short.setCompleter(CompleterFunc(func(cenv *Completion, prefix string) {
				completeQWord(cenv, prefix, inner, nil)
			}), nil)
			long := &completions{}
			long.setCompleter(CompleterFunc(func(cenv *Completion, prefix string) {
				completeQWordEx(cenv, prefix, inner, nil, defaultEscapeChar, defaultQuoteChars)
			}), nil)

			cursor := len(test.input)
			got := collect(t, short, test.input, cursor, 10)
			want := collect(t, long, test.input, cursor, 10)
			if len(got) != len(want) {
				t.Fatalf("the short form offered %d, the long form %d", len(got), len(want))
			}
			for i := range got {
				if got[i] != want[i] {
					t.Errorf("completion %d differs: %+v against %+v", i, got[i], want[i])
				}
			}
		})
	}
}

// TestAddCompletionsFiltersByPrefix checks the helper that offers the members
// of a fixed list that start with what was typed. The comparison ignores
// case, as the C one does.
func TestAddCompletionsFiltersByPrefix(t *testing.T) {
	t.Parallel()
	words := []string{"print", "printf", "println", "parse", "Print3"}
	for _, test := range []struct {
		name   string
		prefix string
		want   []string
	}{
		// Print3 matches too, because the comparison folds case.
		{"a shared start", "pri", []string{"print", "printf", "println", "Print3"}},
		{"case does not matter", "PRI", []string{"print", "printf", "println", "Print3"}},
		{"a start that ignores case", "print3", []string{"Print3"}},
		{"a longer start", "printf", []string{"printf"}},
		{"everything", "", words},
		{"nothing matches", "zz", nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			c := &completions{}
			c.setCompleter(CompleterFunc(func(cenv *Completion, prefix string) {
				addCompletions(cenv, prefix, words)
			}), nil)
			c.generate(test.prefix, len(test.prefix), 100)
			if c.count() != len(test.want) {
				t.Fatalf("offered %d %v, want %d %q", c.count(), c.items, len(test.want), test.want)
			}
			for i, w := range test.want {
				if got := c.items[i].replacement; got != w {
					t.Errorf("completion %d is %q, want %q", i, got, w)
				}
			}
		})
	}
}

// TestAddCompletionsStopsWhenFull checks that the helper gives up once no
// more are accepted, rather than walking the whole list.
func TestAddCompletionsStopsWhenFull(t *testing.T) {
	t.Parallel()
	words := []string{"a1", "a2", "a3", "a4", "a5"}
	c := &completions{}
	finished := false
	c.setCompleter(CompleterFunc(func(cenv *Completion, prefix string) {
		finished = addCompletions(cenv, prefix, words)
	}), nil)
	c.generate("a", 1, 2)
	if finished {
		t.Error("the helper reported it got through the whole list")
	}
	if got := c.count(); got != 2 {
		t.Errorf("it offered %d, want 2", got)
	}
	if !c.stopCompleting() {
		t.Error("stopCompleting said no after the list filled up")
	}
}

// TestHasCompletionsAndStopCompleting checks the two questions a completer
// asks while it works: whether anything has been found yet, and whether to
// give up.
func TestHasCompletionsAndStopCompleting(t *testing.T) {
	t.Parallel()
	c := &completions{}
	if c.hasCompletions() {
		t.Error("an empty list said it has completions")
	}
	if !c.stopCompleting() {
		t.Error("a list that accepts nothing said to keep going")
	}
	c.completerMax = 2
	if c.stopCompleting() {
		t.Error("a list with room said to stop")
	}
	c.add(Candidate{Replacement: "one"})
	if !c.hasCompletions() {
		t.Error("a list with an entry said it has none")
	}
	c.add(Candidate{Replacement: "two"})
	if !c.stopCompleting() {
		t.Error("a full list said to keep going")
	}
}

// TestCompletionLimitsAreConsistent checks the two limits against each other.
// The menu shows at most one, and a completer is asked to stop at the other,
// which has to be the smaller of the two or the menu could never fill.
func TestCompletionLimitsAreConsistent(t *testing.T) {
	t.Parallel()
	if maxCompletionsToTry > maxCompletionsToShow {
		t.Errorf("the limit on trying, %d, is above the limit on showing, %d",
			maxCompletionsToTry, maxCompletionsToShow)
	}
	if maxCompletionsToTry <= 0 || maxCompletionsToShow <= 0 {
		t.Errorf("the limits are %d and %d, and both have to leave room for something",
			maxCompletionsToTry, maxCompletionsToShow)
	}
}

// TestGenerateRefusesACursorPastTheEnd checks that a cursor outside the line
// offers nothing rather than reading past it.
func TestGenerateRefusesACursorPastTheEnd(t *testing.T) {
	t.Parallel()
	called := false
	c := &completions{}
	c.setCompleter(CompleterFunc(func(cenv *Completion, prefix string) {
		called = true
		cenv.add(Candidate{Replacement: "x"})
	}), nil)
	for _, cursor := range []int{-1, 4, 100} {
		called = false
		if got := c.generate("abc", cursor, 10); got != 0 {
			t.Errorf("a cursor at %d offered %d completions, want 0", cursor, got)
		}
		if called {
			t.Errorf("a cursor at %d reached the completer", cursor)
		}
	}
	if got := c.generate("abc", 3, 10); got != 1 {
		t.Errorf("a cursor at the end offered %d, want 1", got)
	}
}

// TestGeneratePassesTheCompleterArg checks that whatever the program handed
// over when it set its completer reaches the completer again.
func TestGeneratePassesTheCompleterArg(t *testing.T) {
	t.Parallel()
	type marker struct{ n int }
	want := &marker{n: 42}
	var got any
	c := &completions{}
	c.setCompleter(CompleterFunc(func(cenv *Completion, _ string) {
		got = cenv.arg
	}), want)
	c.generate("x", 1, 10)
	if got != any(want) {
		t.Errorf("the completer was given %v, want %v", got, want)
	}
}

// ----------------------------------------------------------------------------
// What a completer can see

// TestCompletionSeesTheWholeLine checks Text and Cursor, which are what a
// completer reads when the prefix it was handed is not enough to decide.
//
// The example needs exactly this: with the cursor in the middle of a word it
// must offer nothing, or completing "wh" inside "where" would give
// "whereere". The prefix alone cannot say, because it stops at the cursor.
func TestCompletionSeesTheWholeLine(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		line   string
		cursor int
		want   string
	}{
		{"at the end", "select wh", 9, "select wh"},
		{"inside a word", "select where", 9, "select where"},
		{"at the start", "abc", 0, "abc"},
		{"an empty line", "", 0, ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			var gotText string
			var gotCursor, gotPrefixLen int
			c := &completions{}
			c.setCompleter(CompleterFunc(func(cenv *Completion, prefix string) {
				gotText, gotCursor, gotPrefixLen = cenv.Text(), cenv.Cursor(), len(prefix)
			}), nil)
			c.generate(test.line, test.cursor, 10)

			if gotText != test.want {
				t.Errorf("Text gave %q, want the whole line %q", gotText, test.want)
			}
			if gotCursor != test.cursor {
				t.Errorf("Cursor gave %d, want %d", gotCursor, test.cursor)
			}
			// The prefix stops at the cursor; the line does not. That
			// difference is the reason both exist.
			if gotPrefixLen != test.cursor {
				t.Errorf("the prefix is %d bytes, want %d", gotPrefixLen, test.cursor)
			}
		})
	}

	t.Run("nothing answers nothing", func(t *testing.T) {
		t.Parallel()
		var c *Completion
		if got := c.Text(); got != "" {
			t.Errorf("Text on nothing gave %q", got)
		}
		if got := c.Cursor(); got != 0 {
			t.Errorf("Cursor on nothing gave %d", got)
		}
	})
}

// TestCompleterFuncRunsTheFunction checks the adapter that makes an ordinary
// function into a Completer.
func TestCompleterFuncRunsTheFunction(t *testing.T) {
	t.Parallel()
	c := &completions{}
	c.setCompleter(CompleterFunc(func(cenv *Completion, prefix string) {
		cenv.AddCandidate(Candidate{Replacement: prefix + "x", DeleteBefore: len(prefix)})
	}), nil)
	if n := c.generate("ab", 2, 10); n != 1 {
		t.Fatalf("the completer offered %d, want 1", n)
	}
	cm, ok := c.get(0)
	if !ok {
		t.Fatal("nothing was kept")
	}
	if cm.replacement != "abx" || cm.deleteBefore != 2 {
		t.Errorf("the candidate is %q taking away %d, want %q taking away 2",
			cm.replacement, cm.deleteBefore, "abx")
	}
}

// TestAddReplacesThePrefix checks that Add takes away the prefix that the
// completer was handed and adds a space, as its comment says (D56). Before
// D56, typing "sel" and completing with Add("select") gave "selselect".
func TestAddReplacesThePrefix(t *testing.T) {
	t.Parallel()
	add := func(words ...string) Completer {
		return CompleterFunc(func(c *Completion, _ string) {
			for _, w := range words {
				c.Add(w)
			}
		})
	}
	for _, test := range []struct {
		name string
		keys string
		comp Completer
		want string
	}{
		{"one answer replaces the prefix and gets a space", "sel" + kTab + kEnter, add("select"), "select "},
		{"the whole prefix is replaced", "x sel" + kTab + kEnter, add("select"), "select "},
		{"several answers put in what they share and no space", "s" + kTab + kEnter, add("select", "set"), "se"},
		{"no space in the middle of the line", "sel x" + kCtrlA + kCtrlF + kCtrlF + kCtrlF + kTab + kEnter, add("select"), "select x"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			line, _, _, _ := feedSession(t, test.keys, feedOpts{Completer: test.comp})
			if line != test.want {
				t.Errorf("the line is %q, want %q", line, test.want)
			}
		})
	}
}

// TestAddInsideAWordTakesTheWordOnce checks that Add, called by a completer
// that word completion wraps, takes the word away once. The wrapper takes the
// word away itself, so Add must take nothing more.
func TestAddInsideAWordTakesTheWordOnce(t *testing.T) {
	t.Parallel()
	c := &completions{}
	c.setCompleter(CompleterFunc(func(cenv *Completion, prefix string) {
		completeWord(cenv, prefix, CompleterFunc(func(cenv *Completion, _ string) {
			cenv.Add("select")
		}), nil)
	}), nil)
	if n := c.generate("x sel", 5, 10); n != 1 {
		t.Fatalf("the completer offered %d, want 1", n)
	}
	cm, _ := c.get(0)
	if cm.replacement != "select" || cm.deleteBefore != 3 || cm.suffix != " " {
		t.Errorf("the candidate is %q taking away %d with suffix %q, want %q taking away 3 with suffix %q",
			cm.replacement, cm.deleteBefore, cm.suffix, "select", " ")
	}
}

// wholeCharacters turns what the C left after it put in the shared start of
// the completions into what the port leaves. The C can cut the shared start
// inside a character of UTF-8, and leave the first bytes of the character in
// the line. The port ends it at the last whole character, as readline does
// (docs/PORT.md). res is where the C left the cursor, at the end of what it
// put in, and buf is the line in hexadecimal. It returns the cursor and the
// line of the port, and how many bytes fewer the port put in.
func wholeCharacters(t *testing.T, res int, buf string) (int, string, int) {
	t.Helper()
	if res <= 0 || buf == "-" {
		return res, buf, 0
	}
	b, err := hex.DecodeString(buf)
	if err != nil || res > len(b) {
		t.Fatalf("cannot read the line %s with the cursor at %d", buf, res)
	}
	cut := 0
	for k := 1; k <= 3 && k <= res; k++ {
		c := b[res-k]
		if c < 0x80 {
			break
		}
		if c >= 0xC0 {
			need := 2
			if c >= 0xF0 {
				need = 4
			} else if c >= 0xE0 {
				need = 3
			}
			if need > k {
				cut = k
			}
			break
		}
	}
	if cut == 0 {
		return res, buf, 0
	}
	return res - cut, hexOrDash(append(b[:res-cut:res-cut], b[res:]...)), cut
}

// --------------------------------------------------------------------------
// The Tab of isocline, checked against the C.

// generateProbePath is where tools/build-probe-generate-completions.sh puts
// the probe.
const generateProbePath = ".build/probe-generate-completions"

// generateCorpusPath is where what the C did on Tab is kept. It is recorded
// on Linux and every system replays it, for the reason menuCorpusPath
// gives: it draws the menu, and so the mark at the end of a wrapped row.
func generateCorpusPath() string {
	return filepath.Join("testdata", "default", "generate-completions.txt")
}

// generateEntry is one completion the completer offers, and how many bytes
// before the cursor it takes away.
type generateEntry struct {
	replacement, display, help string
	deleteBefore               int
}

// generateSet is what the completer offers in a case. A set with a stem
// offers count completions, each the stem and three digits.
type generateSet struct {
	name  string
	items []generateEntry
	count int
	stem  string
}

// The sets, scripts and lines, in the order the C probe walks them. They
// must stay in step with tools/probe-generate-completions.c, and each line of
// the corpus names its set and script, so a set added on one side only shows
// up as a mismatch.
var (
	generateSets = []generateSet{
		{name: "none"},
		{name: "one", items: []generateEntry{{"select", "", "", 2}}},
		// The one completion is what the line already reads, so applying it
		// changes nothing and no autotab event is pushed.
		{name: "same", items: []generateEntry{{"se", "", "", 2}}},
		{name: "onehelp", items: []generateEntry{{"select", "SELECT", "a statement", 2}}},
		// They share "select", which goes in before the menu opens.
		{name: "shared", items: []generateEntry{
			{"selective", "", "", 2}, {"select", "", "", 2}, {"selection", "", "", 2},
		}},
		// They share nothing, and the menu sorts them.
		{name: "unshared", items: []generateEntry{
			{"zeta", "", "", 2}, {"alpha", "", "", 2}, {"mid", "", "", 2},
		}},
		// They take away different amounts, and each reads "select" once
		// applied.
		{name: "mixed", items: []generateEntry{
			{"select", "", "", 2}, {"lection", "", "", 0}, {"elector", "", "", 1},
		}},
		// Outside ASCII. They share two whole characters. Two that share
		// the first byte of a character as well are not here: the C puts
		// that byte in, and the port departs from it there
		// (TestTabEndsAtAWholeCharacter).
		{name: "utf8", items: []generateEntry{{"日本語", "", "", 2}, {"日本", "", "", 2}}},
		// One fewer than maxCompletionsToTry, so every completion is known
		// and the shared "select" goes in.
		{name: "n249", count: 249, stem: "select"},
		// Exactly maxCompletionsToTry, so the completer probably has more,
		// and nothing goes in before the menu, which offers the rest.
		{name: "n250", count: 250, stem: "select"},
		// More than the completer may give on the first call.
		{name: "n300", count: 300, stem: "select"},
	}

	generateScripts = []menuScript{
		{"esc", "\x1b"},
		{"enter", "\r"},
		{"down-enter", "\x1b[B\r"},
		{"tab-enter", "\t\r"},
		{"pagedown", "\x1b[6~"},
		{"letter", "x"},
	}

	generateLines = []string{"se", "se rest"}
)

// TestTabMatchesC replays the script that
// tools/probe-generate-completions.c runs against edit_generate_completions,
// and checks that generateCompletions draws the same bytes and leaves the
// same line, cursor, completions and pushed keys. It holds which of the
// three branches runs, whether the shared start goes in before the menu
// opens, and the autotab event that one completion pushes.
//
// The recording is from the C on Linux. On macOS the C draws a different
// mark at the end of a wrapped row, and rline draws this one on every system
// (D114).
func TestTabMatchesC(t *testing.T) {
	if *update {
		generateRegenerate(t)
	}
	path := generateCorpusPath()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("no recordings of Tab: %v\n"+
			"Record them on Linux with a C compiler:\n"+
			"  ./tools/build-probe-generate-completions.sh && "+
			"go test . -run TestTabMatchesC -update",
			err)
	}
	want := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	got := generateReplay(t)
	if len(got) != len(want) {
		t.Errorf("the replay produced %d lines and the corpus holds %d", len(got), len(want))
	}
	cases := len(generateSets) * len(generateScripts) * len(generateLines) * 2 * 2
	if n := strings.Count(string(b), "\ntab "); n != cases {
		t.Errorf("the corpus holds %d cases, and the script runs %d", n, cases)
	}
	bad := 0
	for i := range max(len(got), len(want)) {
		g, w := lineAt(got, i), lineAt(want, i)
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
}

// generateReplay runs the same script as the C probe.
func generateReplay(t *testing.T) []string {
	t.Helper()
	restore := saveEnv(t)
	defer restore()
	setTermEnv("", "xterm-256color", "")

	var sink bytes.Buffer
	tm := newTerm(&sink, termOptions{Color: true, Sizer: fixedSize{cols: 41, rows: 6}})
	// The beep of no completion goes to the standard error, in the C too,
	// and the recording does not hold it.
	tm.stderr = io.Discard
	ev := &env{
		// The C writes the prompt on every draw, and the corpus holds those
		// bytes. rline writes it once (D90), which only a replay turns off.
		promptEachDraw: true,
		term:           tm,
		bb:             newBBCode(tm),
		completions:    &completions{},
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
	for _, s := range defaultStyles {
		ev.bb.styleDef(s[0], s[1])
	}
	var current generateSet
	ev.completions.setCompleter(CompleterFunc(func(c *Completion, _ string) {
		// AddCandidate, as ic_add_completion_prim in the probe adds exactly
		// what it is given (D56).
		if current.stem != "" {
			for i := range current.count {
				if !c.AddCandidate(Candidate{Replacement: fmt.Sprintf("%s%03d", current.stem, i), DeleteBefore: 2}) {
					return
				}
			}
			return
		}
		for _, it := range current.items {
			if !c.AddCandidate(Candidate{
				Replacement:  it.replacement,
				Display:      it.display,
				Help:         it.help,
				DeleteBefore: it.deleteBefore,
			}) {
				return
			}
		}
	}), nil)
	e := &editor.Editor{}

	emit := func() string {
		s := escapeBB(sink.Bytes())
		sink.Reset()
		return s
	}
	out := make([]string, 0, 1200)
	caseno := 0
	for _, set := range generateSets {
		for _, script := range generateScripts {
			for l, line := range generateLines {
				for _, noPreview := range []bool{false, true} {
					for _, autoTab := range []bool{false, true} {
						current = set
						ev.completions.clear()
						e.Input.Replace(line)
						e.Extra.Clear()
						e.Hint.Reset()
						e.HintHelp.Reset()
						e.Pos = 2
						e.TermW = 41
						e.CurRows = 1
						e.CurRow = 0
						e.PromptText = "p"
						e.Modified = false
						e.DisableUndo = false
						e.Undo = editor.EditStack{}
						e.Redo = editor.EditStack{}
						ev.completePreview = !noPreview
						ev.completeAutoTab = autoTab
						ev.menuAutoTab = false

						ev.keys = newDecoder(&idleReader{bytes: []byte(script.keys)})
						ev.keys.isUTF8 = true
						ev.keys.setEscDelay(0, 0)

						tm.flush()
						out = append(out, emit())

						// The menu reads its keys in the C. Here the edit
						// loop hands them over one at a time, until a key
						// closes it, as menuReplay does.
						ev.generateCompletions(e, false)
						for ev.menu != nil {
							ev.menuKey(e, ev.keys.read())
						}
						tm.flush()

						out = append(out, fmt.Sprintf(
							"tab %d %s %s line=%d nopreview=%d autotab=%d %s pos=%d input=%s left=%d pushed=%s",
							caseno, set.name, script.name, l, boolInt(noPreview), boolInt(autoTab),
							emit(), e.Pos, escapeBB([]byte(e.Input.String())),
							ev.completions.count(), pushedCodes(ev.keys)))
						caseno++
					}
				}
			}
		}
	}
	return out
}

// generateRegenerate runs the C probe and writes the corpus. It refuses to
// run anywhere but Linux, for the reason menuRegenerate gives.
func generateRegenerate(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Fatalf("refusing to record on %s: every system replays the one "+
			"recording of Tab, and only linux may write it (D114)",
			runtime.GOOS)
	}
	if _, err := os.Stat(generateProbePath); err != nil {
		t.Fatalf("no probe at %s: run tools/build-probe-generate-completions.sh", generateProbePath)
	}
	if err := pin.Check(generateProbePath); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(generateProbePath).Output()
	if err != nil {
		t.Fatalf("running the probe: %v", err)
	}
	path := generateCorpusPath()
	if err := os.WriteFile(path, out, 0o644); err != nil {
		t.Fatalf("writing %s: %v", path, err)
	}
	t.Logf("wrote %s: %d bytes", path, len(out))
}

// --------------------------------------------------------------------------
// The mark after a directory (D127).

// dirModes returns the files of the folder that D127 was measured in, with
// their modes: the folders alpha and alps, the file alpine.txt, and link, a
// symbolic link to alpha. extra adds more names with their modes.
func dirModes(extra map[string]fs.FileMode) map[string]fs.FileMode {
	modes := map[string]fs.FileMode{
		"alpha":      fs.ModeDir,
		"alps":       fs.ModeDir,
		"alpine.txt": 0,
		"link":       fs.ModeDir | fs.ModeSymlink,
	}
	maps.Copy(modes, extra)
	return modes
}

// modesCompleter completes the last word of the line from the names of
// modes, and gives each one its mode. A name that is not a directory gets a
// space after it, as bash's filename completion gives a file.
func modesCompleter(modes map[string]fs.FileMode) Completer {
	return CompleterFunc(func(c *Completion, prefix string) {
		word := prefix[strings.LastIndexByte(prefix, ' ')+1:]
		for _, name := range slices.Sorted(maps.Keys(modes)) {
			if !strings.HasPrefix(name, word) {
				continue
			}
			cand := Candidate{Replacement: name, DeleteBefore: len(word), Mode: modes[name]}
			if !modes[name].IsDir() {
				cand.Suffix = " "
			}
			c.AddCandidate(cand)
		}
	})
}

// TestCompletionMarksADirectory checks the line and the cursor that the
// completion of a directory leaves, with the variables mark-directories and
// mark-symlinked-directories. Each want is what bash 5.3.20 left, run as
// bash --norc --noprofile -i under a pseudo-terminal on Linux amd64, in a
// folder with the folders alpha and alps, the file alpine.txt and link, a
// symbolic link to alpha, on 2026-12-02. Each key was sent alone, and a
// binding of bind -x printed READLINE_LINE and READLINE_POINT. Ctrl-X m was
// bound to menu-complete.
func TestCompletionMarksADirectory(t *testing.T) {
	t.Parallel()
	const (
		noMarks = "set mark-directories off"
		links   = "set mark-symlinked-directories on"
		menu    = `"\C-xm": menu-complete`
		kMenu   = "\x18m"
	)
	for _, tc := range []struct {
		name    string
		inputrc []string
		extra   map[string]fs.FileMode
		keys    string
		want    string
		point   int
	}{
		{"the only completion is a directory", nil, nil, "ls alph" + kTab, "ls alpha/", 9},
		{"a second Tab adds nothing", nil, nil, "ls alph" + kTab + kTab, "ls alpha/", 9},
		{"no mark with mark-directories off", []string{noMarks}, nil, "ls alph" + kTab + kTab, "ls alpha", 8},
		{"a link to a directory gets no mark", nil, nil, "ls lin" + kTab, "ls link", 7},
		{"a second Tab marks a link", nil, nil, "ls lin" + kTab + kTab, "ls link/", 8},
		{"a link already typed gets its mark", nil, nil, "ls link" + kTab, "ls link/", 8},
		{"a link with mark-directories off", []string{noMarks}, nil, "ls lin" + kTab + kTab, "ls link", 7},
		{"a link with mark-symlinked-directories on", []string{links}, nil, "ls lin" + kTab, "ls link/", 8},
		{"a mark that is there already", nil, nil, "ls alph/x" + kLeft + kLeft + kTab + "Z", "ls alphaZ/x", 9},
		{"a mark before other text", nil, nil, "ls alphx" + kLeft + kTab, "ls alpha/x", 9},
		{"a link before a slash", nil, nil, "ls lin/x" + kLeft + kLeft + kTab + kTab, "ls link/x", 7},
		{"a link before other text", nil, nil, "ls linx" + kLeft + kTab, "ls linkx", 7},
		{"a link before other text, twice", nil, nil, "ls linx" + kLeft + kTab + kTab, "ls link/x", 8},
		{"a typed slash after the mark", nil, nil, "ls alph" + kTab + "/", "ls alpha//", 10},
		{"the shared start gets no mark", nil, nil, "ls al" + kTab, "ls alp", 6},
		{"insert-completions puts in no mark", nil, nil, "ls al\x1b*", "ls alpha alpine.txt alps ", 25},
		{"menu-complete marks a directory", []string{menu}, nil, "ls al" + kMenu, "ls alpha/", 9},
		{"menu-complete gives a file its space", []string{menu}, nil, "ls al" + kMenu + kMenu, "ls alpine.txt ", 14},
		{"menu-complete marks the next directory", []string{menu}, nil, "ls al" + kMenu + kMenu + kMenu, "ls alps/", 8},
		{"menu-complete with mark-directories off", []string{menu, noMarks}, nil, "ls al" + kMenu, "ls alpha", 8},
		{"menu-complete on a link", []string{menu}, nil, "ls lin" + kMenu, "ls link", 7},
		{"menu-complete on a link, twice", []string{menu}, nil, "ls lin" + kMenu + kMenu, "ls link/", 8},
		{"menu-complete before other text", []string{menu}, nil, "ls alx" + kLeft + kMenu, "ls alpha/x", 9},
		{"menu-complete steps on before other text", []string{menu}, nil, "ls alx" + kLeft + kMenu + kMenu, "ls alpine.txtx", 13},
		// These ran in a folder with link and the file linx.txt.
		{"menu-complete steps onto a link", []string{menu}, map[string]fs.FileMode{"linx.txt": 0}, "ls lin" + kMenu, "ls link", 7},
		{"menu-complete steps past a link", []string{menu}, map[string]fs.FileMode{"linx.txt": 0}, "ls lin" + kMenu + kMenu, "ls linx.txt ", 12},
		{"menu-complete steps back to the word", []string{menu}, map[string]fs.FileMode{"linx.txt": 0}, "ls lin" + kMenu + kMenu + kMenu, "ls lin", 6},
		{"menu-complete steps round to a link", []string{menu}, map[string]fs.FileMode{"linx.txt": 0}, "ls lin" + kMenu + kMenu + kMenu + kMenu, "ls link", 7},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, point := runWith(t, tc.keys, func(s *Session) error {
				s.SetCompleter(modesCompleter(dirModes(tc.extra)))
				for _, line := range tc.inputrc {
					if err := s.ParseAndBind(line); err != nil {
						return err
					}
				}
				return nil
			})
			if got != tc.want || point != tc.point {
				t.Errorf("%q gave %q with the cursor at %d, want %q at %d as bash left it", tc.keys, got, point, tc.want, tc.point)
			}
		})
	}
}

// TestTheListMarksADirectory checks that a list of completions shows the
// mark after a directory and after a link to one, and measures each column
// without it. Each want is the row that bash 5.3.20 printed with
// show-all-if-ambiguous on, in the folders of TestCompletionMarksADirectory,
// on 2026-12-01 for the first and on 2026-12-02 for the rest.
func TestTheListMarksADirectory(t *testing.T) {
	t.Parallel()
	const noMarks = "set mark-directories off"
	for _, tc := range []struct {
		name    string
		inputrc []string
		modes   map[string]fs.FileMode
		keys    string
		want    string
	}{
		{"three directories", nil, map[string]fs.FileMode{"alpha": fs.ModeDir, "alps": fs.ModeDir, "beta": fs.ModeDir},
			"ls ", "alpha/ alps/  beta/"},
		{"directories and a file", nil, nil, "ls al", "alpha/      alpine.txt  alps/"},
		{"no mark with mark-directories off", []string{noMarks}, nil, "ls al", "alpha       alpine.txt  alps"},
		{"a link to a directory", nil, map[string]fs.FileMode{"link": fs.ModeDir | fs.ModeSymlink, "linx.txt": 0},
			"ls lin", "link/     linx.txt"},
		{"a link with mark-directories off", []string{noMarks}, map[string]fs.FileMode{"link": fs.ModeDir | fs.ModeSymlink, "linx.txt": 0},
			"ls lin", "link      linx.txt"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			modes := tc.modes
			if modes == nil {
				modes = dirModes(nil)
			}
			opt := feedOpts{Completer: modesCompleter(modes), Inputrc: append([]string{"set show-all-if-ambiguous on"}, tc.inputrc...)}
			rows, _, _ := drawPrompt(t, 80, "", "", "$ ", tc.keys+kTab+kEnter, opt)
			if len(rows) < 2 || rows[1] != tc.want {
				t.Errorf("the screen shows %q, want the list %q as bash printed it", rows, tc.want)
			}
		})
	}
}

// TestExportCompletionsMarksADirectory checks that export-completions prints
// the mark after a directory and after a link to one, while
// mark-directories is on, and not after the start that the completions
// share. Each want is what bash 5.3.20 printed below the line with
// "\C-xe": export-completions, in the folder of
// TestCompletionMarksADirectory, on 2026-12-02.
func TestExportCompletionsMarksADirectory(t *testing.T) {
	t.Parallel()
	const export = `"\C-xe": export-completions`
	for _, tc := range []struct {
		name    string
		inputrc []string
		keys    string
		want    []string
	}{
		{"directories and a file", nil, "ls al", []string{"4", "al", "3:5", "alp", "alpha/", "alpine.txt", "alps/"}},
		{"mark-directories off", []string{"set mark-directories off"}, "ls al",
			[]string{"4", "al", "3:5", "alp", "alpha", "alpine.txt", "alps"}},
		{"a link to a directory", nil, "ls lin", []string{"1", "lin", "3:6", "link/"}},
		{"a link with mark-directories off", []string{"set mark-directories off"}, "ls lin", []string{"1", "lin", "3:6", "link"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			opt := feedOpts{Completer: modesCompleter(dirModes(nil)), Inputrc: append([]string{export}, tc.inputrc...)}
			rows, _, _ := drawPrompt(t, 80, "", "", "$ ", tc.keys+"\x18e"+kEnter, opt)
			if len(rows) < len(tc.want)+1 || !slices.Equal(rows[1:len(tc.want)+1], tc.want) {
				t.Errorf("the screen shows %q, want %q below the line as bash printed it", rows, tc.want)
			}
		})
	}
}

// tenDirs returns the modes of ten folders, d0 to d9.
func tenDirs() map[string]fs.FileMode {
	modes := map[string]fs.FileMode{}
	for i := range 10 {
		modes[fmt.Sprintf("d%d", i)] = fs.ModeDir
	}
	return modes
}

// TestTheMenuMarksADirectory checks that isocline's numbered menu of
// WithCompletionMenu shows a directory, and a link to one, with the slash
// that readline's list shows, and puts in what readline puts in for it
// (D130). The lines are what bash 5.3.20 left in
// TestCompletionMarksADirectory: menu-complete for an entry that the menu
// picks, and complete for the only completion. A file at the end of the line
// gets its space, as menu-complete put it in (D133).
func TestTheMenuMarksADirectory(t *testing.T) {
	t.Parallel()
	const (
		noMarks = "set mark-directories off"
		links   = "set mark-symlinked-directories on"
	)
	linx := map[string]fs.FileMode{"linx.txt": 0}
	for _, tc := range []struct {
		name    string
		inputrc []string
		extra   map[string]fs.FileMode
		keys    string
		want    string
		point   int
		// shows is what the menu shows, and hides what it must not show.
		shows, hides []string
	}{
		{
			name: "the menu shows the mark", keys: "ls al" + kTab,
			want: "ls alp", point: 6,
			shows: []string{"1 alps/", "2 alpha/", "3 alpine.txt"}, hides: []string{"alpine.txt/"},
		},
		{
			name: "the menu shows the mark of a link", keys: "ls lin" + kTab, extra: linx,
			want: "ls lin", point: 6, shows: []string{"1 link/", "2 linx.txt"},
		},
		{
			name: "no mark with mark-directories off", inputrc: []string{noMarks}, keys: "ls al" + kTab,
			want: "ls alp", point: 6, hides: []string{"alps/", "alpha/"},
		},
		{
			// The columns are measured with the mark, so that it is not
			// cut off.
			name: "three columns with the mark", keys: "ls ab" + kTab,
			extra: map[string]fs.FileMode{"ab1": fs.ModeDir, "ab2": fs.ModeDir, "ab3": fs.ModeDir, "ab4": fs.ModeDir},
			want:  "ls ab", point: 5, shows: []string{"1 ab1/", "4 ab4/"},
		},
		{
			// PageDown shows every completion above the line, and d9 is
			// not among the nine that the menu shows.
			name: "the whole list with the mark", keys: "ls d" + kTab + kPageDown,
			extra: tenDirs(), want: "ls d", point: 4, shows: []string{"d9/"},
		},
		{name: "a directory picked from the menu", keys: "ls al" + kTab + "2", want: "ls alpha/", point: 9},
		{name: "a file picked from the menu", keys: "ls al" + kTab + "3", want: "ls alpine.txt ", point: 14},
		{name: "a picked directory with mark-directories off", inputrc: []string{noMarks}, keys: "ls al" + kTab + "2", want: "ls alpha", point: 8},
		{name: "a link picked from the menu", keys: "ls lin" + kTab + "1", extra: linx, want: "ls link", point: 7},
		{
			name: "a link picked with mark-symlinked-directories on", inputrc: []string{links},
			keys: "ls lin" + kTab + "1", extra: linx, want: "ls link/", point: 8,
		},
		{name: "a directory picked before other text", keys: "ls alx" + kLeft + kTab + "2", want: "ls alpha/x", point: 9},
		{name: "a directory picked before a slash", keys: "ls al/x" + kLeft + kLeft + kTab + "2", want: "ls alpha/x", point: 8},
		{name: "the only completion is a directory", keys: "ls alph" + kTab, want: "ls alpha/", point: 9},
		{name: "the only completion is a link", keys: "ls lin" + kTab, want: "ls link", point: 7},
		{name: "a second Tab marks a link", keys: "ls lin" + kTab + kTab, want: "ls link/", point: 8},
		{name: "a link already typed gets its mark", keys: "ls link" + kTab, want: "ls link/", point: 8},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ev, sink := feedEnv(t, tc.keys, feedOpts{CompletionMenu: true, Completer: modesCompleter(dirModes(tc.extra))})
			for _, line := range tc.inputrc {
				if err := ev.parseAndBind(line); err != nil {
					t.Fatal(err)
				}
			}
			e := &editor.Editor{Opts: ev.opts, TermW: 80, CurRows: 1}
			ev.runEditLoop(e)
			if got, point := e.Input.String(), e.Pos; got != tc.want || point != tc.point {
				t.Errorf("%q gave %q with the cursor at %d, want %q at %d", tc.keys, got, point, tc.want, tc.point)
			}
			out := stripEscapes(sink.String())
			for _, s := range tc.shows {
				if !strings.Contains(out, s) {
					t.Errorf("the menu does not show %q:\n%q", s, out)
				}
			}
			for _, s := range tc.hides {
				if strings.Contains(out, s) {
					t.Errorf("the menu shows %q:\n%q", s, out)
				}
			}
		})
	}
}

// suffixCompleter completes the last word of the line from words, and gives
// each one the suffix and no mode, as a completer of words that are not
// files does: a space, or none for bash's complete -o nospace.
func suffixCompleter(suffix string, words ...string) Completer {
	return CompleterFunc(func(c *Completion, prefix string) {
		word := prefix[strings.LastIndexByte(prefix, ' ')+1:]
		for _, w := range words {
			if strings.HasPrefix(w, word) {
				c.AddCandidate(Candidate{Replacement: w, DeleteBefore: len(word), Suffix: suffix})
			}
		}
	})
}

// TestTheMenuPutsInTheSuffixAsMenuCompleteDoes checks that isocline's
// numbered menu puts the Suffix after an entry as readline's menu-complete
// puts in a space, as the maintainer chose on 2026-12-01 (D133). Each want is
// what bash 5.3.20 left with menu-complete, run as bash --norc --noprofile -i
// under a pseudo-terminal on Linux amd64 on 2026-12-02, in the folder of
// TestCompletionMarksADirectory, with complete -W "alpha alpine beta" foo
// and complete -o nospace -W "alpha alpine beta" bar. A binding of bind -x
// printed READLINE_LINE and READLINE_POINT. A space follows a file and a
// word that is not a file at the end of the line, and nothing follows them
// before other text. A directory gets its mark and no space, and a link to
// a directory gets neither while mark-symlinked-directories is off.
func TestTheMenuPutsInTheSuffixAsMenuCompleteDoes(t *testing.T) {
	t.Parallel()
	files := modesCompleter(dirModes(nil))
	words := suffixCompleter(" ", "alpha", "alpine", "beta")
	noSpace := suffixCompleter("", "alpha", "alpine", "beta")
	for _, tc := range []struct {
		name      string
		completer Completer
		keys      string
		want      string
		point     int
	}{
		{"a file", files, "ls al" + kTab + "3", "ls alpine.txt ", 14},
		{"the only completion is a file", files, "ls alpi" + kTab, "ls alpine.txt ", 14},
		{"a file before a space", files, "ls al x" + kLeft + kLeft + kTab + "3", "ls alpine.txt x", 13},
		{"a file before other text", files, "ls alx" + kLeft + kTab + "3", "ls alpine.txtx", 13},
		{"a directory", files, "ls al" + kTab + "2", "ls alpha/", 9},
		{"a directory before a space", files, "ls al x" + kLeft + kLeft + kTab + "2", "ls alpha/ x", 9},
		{"a link to a directory", modesCompleter(dirModes(map[string]fs.FileMode{"linx.txt": 0})), "ls lin" + kTab + "1", "ls link", 7},
		{"a word", words, "foo al" + kTab + "1", "foo alpha ", 10},
		{"the next word", words, "foo al" + kTab + "2", "foo alpine ", 11},
		{"the only completion is a word", words, "foo alph" + kTab, "foo alpha ", 10},
		{"a word before a space", words, "foo al x" + kLeft + kLeft + kTab + "1", "foo alpha x", 9},
		{"a word before other text", words, "foo alx" + kLeft + kTab + "1", "foo alphax", 9},
		{"a word with no space", noSpace, "bar al" + kTab + "1", "bar alpha", 9},
		{"the only completion with no space", noSpace, "bar alph" + kTab, "bar alpha", 9},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, point, _ := feedWith(t, tc.keys+kEnter, feedOpts{CompletionMenu: true, Completer: tc.completer})
			if got != tc.want || point != tc.point {
				t.Errorf("%q gave %q with the cursor at %d, want %q at %d as bash left it", tc.keys, got, point, tc.want, tc.point)
			}
		})
	}
}

// TestAutoTabStopsAfterASuffix checks that with WithAutoTab, an entry that
// its Suffix ended is not completed again, so that the menu of the next word
// does not open at once (D133). A directory, which gets no suffix, is
// completed again, and the menu opens for the names inside it.
func TestAutoTabStopsAfterASuffix(t *testing.T) {
	t.Parallel()
	modes := dirModes(map[string]fs.FileMode{"alpha/x1": 0, "alpha/x2": 0})
	completer := CompleterFunc(func(c *Completion, prefix string) {
		word := prefix[strings.LastIndexByte(prefix, ' ')+1:]
		for _, name := range slices.Sorted(maps.Keys(modes)) {
			// A name inside a folder shows when the word is in that folder.
			if !strings.HasPrefix(name, word) || strings.Count(name, "/") != strings.Count(word, "/") {
				continue
			}
			cand := Candidate{Replacement: name, DeleteBefore: len(word), Mode: modes[name]}
			if !modes[name].IsDir() {
				cand.Suffix = " "
			}
			c.AddCandidate(cand)
		}
	})
	opts := feedOpts{CompletionMenu: true, AutoTab: true, Completer: completer}
	got, _, _, out := feedSession(t, "ls al"+kTab+"3"+kEnter, opts)
	if want := "ls alpine.txt "; got != want || strings.Contains(stripEscapes(out), "link") {
		t.Errorf("a file picked with auto-tab gave %q, want %q with no menu of the next word:\n%q", got, want, stripEscapes(out))
	}
	got, _, _, out = feedSession(t, "ls al"+kTab+"2"+kEnter, opts)
	if want := "ls alpha/x"; got != want || !strings.Contains(stripEscapes(out), "alpha/x2") {
		t.Errorf("a directory picked with auto-tab gave %q, want %q and the menu of its names:\n%q", got, want, stripEscapes(out))
	}
}
