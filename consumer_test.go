package rline

import (
	"bufio"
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
)

// The consumer contract layer, L5 in docs/TESTING.md.
//
// A fake of usql owns the read loop, as usql does. It pulls each entry from
// rline through a callback, works out its prompt from its own state before
// each entry and for each row, and answers rline's questions from that
// state. The tests hold what usql depends on, issue by issue, through the
// public API only. A failure here means that rline broke usql, whatever the
// tests of rline's own parts say.
//
// The fake follows usql's handler as it was on 2026-11-30: run.go builds the
// Prompt, handler.go answers WithContinue and WithRowPrompt and sets the
// prompts, and feed/source.go pulls the lines. It is written again from what
// that code does, and is not a copy of it. The options of the config module
// cannot be imported here, because that module requires this one, so the
// fake gives the options that config.HistoryOptions and
// config.EditorOptions give, after its own, as docs/USQL.md says usql does.

// lineReader is what the read loop pulls entries through. A *Prompt is one,
// as usql's feed.LineReader is.
type lineReader interface {
	ReadLine(prompt string) (string, error)
}

// consumerEvent is what the fake's read loop did with one read: the entry or
// the error that came back, and the history after it was handled.
type consumerEvent struct {
	entry   string
	err     error
	history []string
}

// consumer is a fake of usql. Its fields are changed by the read loop only,
// and a test reads them only after an event says that the loop handled a
// read.
type consumer struct {
	p *Prompt
	r lineReader

	// db is the database that the fake is connected to, or "" before it
	// connects. tables gives the names that a connection to each database
	// completes.
	db     string
	tables map[string][]string

	// reading says that a line is read that is not an entry, as usql reads
	// the answer to \prompt. Then no row continues and no row has a prompt
	// of its own.
	reading bool

	// ran holds each statement that ran. answers holds each answer to
	// \prompt.
	ran     []string
	answers []string

	// child is what \! runs while the terminal is released to it. children
	// counts the runs, and released counts those that Release made.
	child    func(tty *os.File) error
	children int
	released int

	// events gets one event for each read that the loop handled, and done
	// is closed when the loop ends.
	events chan consumerEvent
	done   chan struct{}

	// highlighted holds each text that the highlighter was given. The
	// highlighter runs on the goroutine that reads the line, so mu guards
	// it.
	mu          sync.Mutex
	highlighted []string
}

// newConsumer returns the fake of usql on the Session that opts give, with
// the history kept in history, and starts its read loop. term holds the
// options that say which terminal to use.
func newConsumer(t *testing.T, history string, term []Option) *consumer {
	t.Helper()
	c := &consumer{
		tables: map[string][]string{
			"shop":  {"users", "orders"},
			"stock": {"customers", "items"},
		},
		events: make(chan consumerEvent, 16),
		done:   make(chan struct{}),
	}
	// usql's own options, as run.go gives them. The prompt text is the
	// whole prompt, so the marker is empty.
	opts := append(slices.Clone(term),
		WithHistoryFile(history),
		WithContinue(c.continues),
		WithRowPrompt(c.rowPrompt),
		WithHints(false),
		WithPrompt("", ""),
		WithColor(true),
		WithCompletionMenu(true),
		WithAppName("usql"),
		WithKeepInterrupted(true),
	)
	// The options that the config module gives for a history stanza and an
	// editor stanza that set nothing, after usql's own.
	opts = append(opts,
		WithHistoryDuplicates(true),
		WithHistoryControl(0),
		WithHighlighter(HighlighterFunc(c.highlight)),
	)
	p, err := New(opts...)
	if err != nil {
		t.Fatal(err)
	}
	// What the config module's Styles.Define does after New.
	p.DefineStyle("sql-keyword", "bold")
	c.p, c.r = p, p
	// usql sets its completer after New, and sets it again when it connects.
	p.SetCompleter(c.completer())
	return c
}

// start runs the read loop until the input ends.
func (c *consumer) start() {
	go func() {
		defer close(c.done)
		c.loop()
	}()
}

// loop is usql's read loop: read an entry with the prompt worked out now,
// and handle it. Ctrl-C gives up the entry and the loop goes on, and the end
// of the input ends the loop.
func (c *consumer) loop() {
	for {
		entry, err := c.r.ReadLine(c.prompt())
		if err == nil {
			err = c.handle(entry)
		}
		c.events <- consumerEvent{entry: entry, err: err, history: c.p.History()}
		switch {
		case err == nil, errors.Is(err, ErrInterrupted):
		default:
			return
		}
	}
}

// name is what the prompt shows for the connection, as psql's %/ does.
func (c *consumer) name() string {
	if c.db == "" {
		return "(nc)"
	}
	return c.db
}

// prompt returns the prompt of the next entry, and sets the marker of a row
// that only wraps, as usql's handler does before each read. A wrapped row
// has no state of its own, so it shows -.
func (c *consumer) prompt() string {
	c.p.SetPrompt("", c.name()+"-> ")
	return c.name() + "=> "
}

// rowPrompt is the prompt of a row after a line end, with psql's %R for the
// text before it. While a line is read that is not an entry, it gives
// nothing, and rline draws the marker that prompt set.
func (c *consumer) rowPrompt(before string) string {
	if c.reading {
		return ""
	}
	return c.name() + string(sqlState(before)) + "> "
}

// continues reports whether an entry needs more input: a statement goes on
// until a ';' that is not in a string. A meta command, help, quit, exit and
// an empty entry end with their line. While a line is read that is not an
// entry, it always ends.
func (c *consumer) continues(text string) bool {
	if c.reading {
		return false
	}
	trimmed := strings.TrimSpace(text)
	switch {
	case trimmed == "", strings.HasPrefix(trimmed, `\`):
		return false
	case trimmed == "help", trimmed == "quit", trimmed == "exit":
		return false
	}
	return !sqlEnded(text)
}

// handle runs an entry: a meta command or a statement.
func (c *consumer) handle(entry string) error {
	cmd, arg, _ := strings.Cut(strings.TrimSpace(entry), " ")
	switch cmd {
	case `\c`:
		// usql makes a new completer for the connection, with the names of
		// the database, and sets it on the Prompt (usql issue 478).
		c.db = arg
		c.p.SetCompleter(c.completer())
	case `\echo`:
		if text, ok := strings.CutPrefix(arg, "-n "); ok {
			// The cursor stays after the text, and the next prompt is drawn
			// after it, as psql does (usql issue 215).
			_, err := fmt.Fprint(c.p, text)
			return err //nolint:wrapcheck // the fake hands on what the Prompt said
		}
		_, err := fmt.Fprintln(c.p, arg)
		return err //nolint:wrapcheck // the fake hands on what the Prompt said
	case `\prompt`:
		answer, err := c.readUnrecorded(arg + " ")
		if err != nil {
			return err
		}
		c.answers = append(c.answers, answer)
	case `\!`:
		// The child gets the terminal, and runs on its own when the Prompt
		// writes to no file, as usql's onTerminal does (usql issue 508).
		c.children++
		err := c.p.Release(func(tty *os.File) error {
			c.released++
			return c.child(tty)
		})
		if errors.Is(err, ErrNotAFile) {
			return c.child(nil)
		}
		return err //nolint:wrapcheck // the fake hands on what the child said
	default:
		c.ran = append(c.ran, entry)
	}
	return nil
}

// readUnrecorded reads a line that is not an entry, as the answer to
// \prompt, and puts the history back as it was before the read. rline adds
// the line to the history, so the history is cleared and added again, newest
// last, and saved, as usql's handler does.
func (c *consumer) readUnrecorded(prompt string) (string, error) {
	hist := c.p.History()
	c.reading = true
	defer func() { c.reading = false }()
	line, err := c.r.ReadLine(prompt)
	if !slices.Equal(hist, c.p.History()) {
		c.p.ClearHistory()
		for _, entry := range slices.Backward(hist) {
			c.p.AddHistory(entry)
		}
		if err := c.p.SaveHistory(); err != nil {
			return "", err //nolint:wrapcheck // the fake hands on what the Prompt said
		}
	}
	return line, err //nolint:wrapcheck // the fake hands on what the Prompt said
}

// completer returns the completer of the connection: the keywords, and the
// names of the tables of the database once there is one.
func (c *consumer) completer() Completer {
	words := slices.Concat([]string{"select", "from", "table", "where"}, c.tables[c.db])
	return CompleterFunc(func(comp *Completion, prefix string) {
		word := prefix[strings.LastIndexAny(prefix, " \n(")+1:]
		if word == "" {
			return
		}
		for _, w := range words {
			if strings.HasPrefix(w, word) {
				comp.AddCandidate(Candidate{Replacement: w, DeleteBefore: len(word)})
			}
		}
	})
}

// stop ends the input and waits for the loop and the Session to end.
func (c *consumer) stop(t *testing.T, f *fakeTerminal) {
	t.Helper()
	_ = f.keys.Close()
	select {
	case <-c.done:
	case <-time.After(5 * time.Second):
		t.Error("the read loop did not end with the input")
	}
	if err := c.p.Close(); err != nil {
		t.Error(err)
	}
}

// next returns the next event of the loop.
func (c *consumer) next(t *testing.T, f *fakeTerminal) consumerEvent {
	t.Helper()
	select {
	case ev := <-c.events:
		return ev
	case <-time.After(5 * time.Second):
		t.Fatalf("no entry came back, and the terminal got %q", f.output())
	}
	return consumerEvent{}
}

// entry types the keys and returns the entry that the loop handled.
func (c *consumer) entry(t *testing.T, f *fakeTerminal, keys ...string) string {
	t.Helper()
	f.typed(t, keys...)
	ev := c.next(t, f)
	if ev.err != nil {
		t.Fatalf("the entry %q gave %v", ev.entry, ev.err)
	}
	return ev.entry
}

// sqlState returns psql's %R for the text before a row: ' in a string, ( in
// a parenthesis, and - otherwise.
func sqlState(text string) byte {
	quoted, depth := false, 0
	for _, r := range text {
		switch {
		case r == '\'':
			quoted = !quoted
		case quoted:
		case r == '(':
			depth++
		case r == ')' && depth > 0:
			depth--
		}
	}
	switch {
	case quoted:
		return '\''
	case depth > 0:
		return '('
	}
	return '-'
}

// sqlEnded reports whether text ends with a ';' that is not in a string.
func sqlEnded(text string) bool {
	trimmed := strings.TrimRight(text, " \t\n")
	if !strings.HasSuffix(trimmed, ";") {
		return false
	}
	return sqlState(trimmed[:len(trimmed)-1]) != '\''
}

// highlight is the fake's highlighter. It marks select and from in the
// style that the config module defines, and keeps each text it was given.
func (c *consumer) highlight(l *LineStyle) {
	text := l.Text()
	c.mu.Lock()
	c.highlighted = append(c.highlighted, text)
	c.mu.Unlock()
	for _, word := range []string{"select", "from"} {
		for at := 0; ; {
			i := strings.Index(text[at:], word)
			if i < 0 {
				break
			}
			l.Style(at+i, len(word), "sql-keyword")
			at += i + len(word)
		}
	}
}

// hasRows reports whether the rows of want are on the screen, one after the
// other.
func hasRows(screen, want []string) bool {
	for i := 0; i+len(want) <= len(screen); i++ {
		if slices.Equal(screen[i:i+len(want)], want) {
			return true
		}
	}
	return false
}

// startConsumer returns the fake of usql on a fake terminal, with its
// history in a new folder, and its read loop running. pushed is given to
// PushInput before the loop starts, as usql gives the keys that were typed
// while it asked the terminal a question.
func startConsumer(t *testing.T, pushed string) (*consumer, *fakeTerminal, string) {
	t.Helper()
	f := newFakeTerminal()
	history := filepath.Join(t.TempDir(), "history")
	c := newConsumer(t, history, []Option{WithTerminal(f)})
	if pushed != "" {
		c.p.PushInput([]byte(pushed))
	}
	c.start()
	t.Cleanup(func() { c.stop(t, f) })
	return c, f, history
}

// TestConsumerPromptFollowsItsState holds that usql can work out its prompt
// for each entry and for each row from its own state: the prompt of
// ReadLine, the marker of a wrapped row from SetPrompt, and the prompt of a
// row after a line end from WithRowPrompt, which follows psql's %R. The
// keys that usql read before rline did come first, through PushInput.
func TestConsumerPromptFollowsItsState(t *testing.T) {
	c, f, _ := startConsumer(t, "sel")
	if got := c.entry(t, f, "ect 1;\r"); got != "select 1;" {
		t.Errorf("the entry after the pushed keys is %q, want %q", got, "select 1;")
	}

	// A string and a parenthesis that go over rows. Each row has the state
	// of the text before it.
	got := c.entry(t, f, "select 'a\r", "b', (1,\r", "2);\r")
	if want := "select 'a\nb', (1,\n2);"; got != want {
		t.Errorf("the entry is %q, want %q", got, want)
	}
	want := []string{"(nc)=> select 'a", "(nc)'> b', (1,", "(nc)(> 2);"}
	if screen := screenOf(f.output(), 80); !hasRows(screen, want) {
		t.Errorf("the screen is %q, want the rows %q", screen, want)
	}

	// A connection changes every prompt from the next entry on.
	c.entry(t, f, `\c shop`+"\r")
	c.entry(t, f, "select\r", "1;\r")
	want = []string{"shop=> select", "shop-> 1;"}
	if screen := screenOf(f.output(), 80); !hasRows(screen, want) {
		t.Errorf("after \\c the screen is %q, want the rows %q", screen, want)
	}

	// A row that only wraps shows the marker that SetPrompt set before the
	// read.
	long := "select " + strings.Repeat("x", 80) + ";"
	if got := c.entry(t, f, long+"\r"); got != long {
		t.Errorf("the long entry is %q, want %q", got, long)
	}
	screen := screenOf(f.output(), 80)
	i := slices.IndexFunc(screen, func(row string) bool { return strings.HasPrefix(row, "shop=> select x") })
	if i < 0 || i+1 >= len(screen) || !strings.HasPrefix(screen[i+1], "shop-> x") {
		t.Errorf("the screen is %q, want a row that wraps onto one that starts with %q", screen, "shop-> x")
	}

	// Up brings back the entry of three rows, four entries back, and each
	// row has its prompt again, with the connection of now.
	f.typed(t, kUp, kUp, kUp, kUp)
	want = []string{"shop=> select 'a", "shop'> b', (1,", "shop(> 2);"}
	if screen := screenOf(f.output(), 80); !hasRows(screen, want) {
		t.Errorf("the entry from the history shows %q, want the rows %q", screen, want)
	}
}

// TestConsumerKeepsOutputLeftMidLine holds usql issue 215: output that
// usql leaves without a line end stays on the screen, and the next prompt is
// drawn after it, as psql draws it after \echo -n.
func TestConsumerKeepsOutputLeftMidLine(t *testing.T) {
	c, f, _ := startConsumer(t, "")
	c.entry(t, f, `\echo -n abc`+"\r")
	f.typed(t, "x")
	want := []string{`(nc)=> \echo -n abc`, "abc(nc)=> x"}
	if screen := screenOf(f.output(), 80); !slices.Equal(screen, want) {
		t.Errorf("after \\echo -n the screen is %q, want %q", screen, want)
	}
}

// TestConsumerHistory holds usql issue 414 and what usql does with the
// history. The config module's options keep every line, a repeat and a line
// of one character included. An entry of several rows is one line of the
// file, so no entry runs into the next, and a new Session reads back every
// entry whole. A line that usql reads and does not record leaves the history
// and the file as they were.
func TestConsumerHistory(t *testing.T) {
	c, f, history := startConsumer(t, "")
	entries := []string{"select 1;", "select 1;", ";", "select 'a\nb';"}
	f.typed(t, "select 1;\r", "select 1;\r", ";\r", "select 'a\r", "b';\r")
	var ev consumerEvent
	for range entries {
		if ev = c.next(t, f); ev.err != nil {
			t.Fatal(ev.err)
		}
	}
	newest := slices.Clone(entries)
	slices.Reverse(newest)
	if !slices.Equal(ev.history, newest) {
		t.Errorf("the history is %q, want %q, newest first", ev.history, newest)
	}
	lines := readHistoryLines(t, history)
	if len(lines) != len(entries) {
		t.Errorf("the file holds %d lines, want one for each of the %d entries:\n%q", len(lines), len(entries), lines)
	}

	// The answer to \prompt goes in and is taken out again.
	f.typed(t, `\prompt name`+"\r", "joe\r")
	if ev = c.next(t, f); ev.err != nil {
		t.Fatal(ev.err)
	}
	newest = append([]string{`\prompt name`}, newest...)
	if !slices.Equal(c.answers, []string{"joe"}) || !slices.Equal(ev.history, newest) {
		t.Errorf("after \\prompt the answers are %q and the history is %q, want %q and %q",
			c.answers, ev.history, []string{"joe"}, newest)
	}
	if got := readHistoryLines(t, history); len(got) != len(newest) {
		t.Errorf("after \\prompt the file holds %q, want %d lines", got, len(newest))
	}

	// usql starts again on the same file.
	g := newFakeTerminal()
	again := newConsumer(t, history, []Option{WithTerminal(g)})
	t.Cleanup(func() { _ = again.p.Close() })
	if got := again.p.History(); !slices.Equal(got, newest) {
		t.Errorf("a new Session reads %q, want %q", got, newest)
	}
}

// TestConsumerReadsAnOldHistory holds what usql found on 2026-11-04: a
// history file that usql's old line editor wrote holds lines such as \dt.
// They read as they were typed, HistoryErr says nothing, and the next entry
// is saved beside them.
func TestConsumerReadsAnOldHistory(t *testing.T) {
	f := newFakeTerminal()
	history := filepath.Join(t.TempDir(), "history")
	if err := os.WriteFile(history, []byte("\\dt\nselect 1;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := newConsumer(t, history, []Option{WithTerminal(f)})
	if err := c.p.HistoryErr(); err != nil {
		t.Errorf("reading the old file gave %v", err)
	}
	if got, want := c.p.History(), []string{"select 1;", `\dt`}; !slices.Equal(got, want) {
		t.Errorf("the old file reads as %q, want %q", got, want)
	}
	c.start()
	t.Cleanup(func() { c.stop(t, f) })
	c.entry(t, f, "select 2;\r")
	if err := c.p.HistoryErr(); err != nil {
		t.Errorf("saving after the old file gave %v", err)
	}
	g := newFakeTerminal()
	again := newConsumer(t, history, []Option{WithTerminal(g)})
	t.Cleanup(func() { _ = again.p.Close() })
	if got, want := again.p.History(), []string{"select 2;", "select 1;", `\dt`}; !slices.Equal(got, want) {
		t.Errorf("after an entry the file reads as %q, want %q", got, want)
	}
}

// readHistoryLines returns the lines of a history file.
func readHistoryLines(t *testing.T, name string) []string {
	t.Helper()
	f, err := os.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var lines []string
	s := bufio.NewScanner(f)
	for s.Scan() {
		lines = append(lines, s.Text())
	}
	if err := s.Err(); err != nil {
		t.Fatal(err)
	}
	return lines
}

// TestConsumerCompletesFromTheConnection holds the invariant that usql
// issue 478 broke: the completer in effect after a connection is the one
// that usql set for it, and not the one it set before. rline cannot say
// which completer it holds, so the test holds what can be seen: the names
// that Tab completes.
func TestConsumerCompletesFromTheConnection(t *testing.T) {
	c, f, _ := startConsumer(t, "")
	// complete types a word and Tab, and returns the entry. A space that
	// the completion adds after the word is not what is held here, so it is
	// taken out.
	complete := func() string {
		t.Helper()
		return strings.Replace(c.entry(t, f, "table us\t", ";\r"), " ;", ";", 1)
	}
	if got, want := complete(), "table us;"; got != want {
		t.Errorf("before a connection Tab gave %q, want %q", got, want)
	}
	c.entry(t, f, `\c shop`+"\r")
	if got, want := complete(), "table users;"; got != want {
		t.Errorf("after \\c shop Tab gave %q, want %q", got, want)
	}
	c.entry(t, f, `\c stock`+"\r")
	if got, want := complete(), "table us;"; got != want {
		t.Errorf("after \\c stock Tab gave %q, want %q", got, want)
	}
}

// TestConsumerReadsFocusAsNoKey holds the focus fault behind usql issues 93,
// 122, 483 and 490. A terminal that reports focus sends ESC [ I and ESC [ O
// when the window gains and loses the keyboard, as on alt-tab. Neither is a
// key: with usql's completion menu on, one read as Tab would complete "sel",
// and the keys after one must go in as typed. bash 5.3.20 on Linux amd64
// gave each entry below under a pseudo-terminal on 2026-11-30, with no
// inputrc, the parts 300 ms apart.
func TestConsumerReadsFocusAsNoKey(t *testing.T) {
	c, f, _ := startConsumer(t, "")
	// A notification comes long before the next key, so each part arrives
	// as a read of its own.
	tests := []struct {
		name  string
		parts []string
		want  string
	}{
		{"focus in and out in a word", []string{"sel", "\x1b[I", "ect", "\x1b[O", " 1;\r"}, "select 1;"},
		{"away and back", []string{"select 1", "\x1b[O", "\x1b[I", ";\r"}, "select 1;"},
		{"a capital after focus out", []string{"select 'a", "\x1b[O", "A';\r"}, "select 'aA';"},
	}
	for _, test := range tests {
		if got := c.entry(t, f, test.parts...); got != test.want {
			t.Errorf("%s: the entry is %q, want %q", test.name, got, test.want)
		}
	}
}

// TestConsumerHighlighterSeesEveryRow holds what usql's highlighting rests
// on: the highlighter is given the whole entry, every row of it, and not
// only the row that is typed, so that a statement over rows is parsed as
// one. The style it gives on a later row reaches the screen.
func TestConsumerHighlighterSeesEveryRow(t *testing.T) {
	c, f, _ := startConsumer(t, "")
	got := c.entry(t, f, "select 1\r", "from t", ";\r")
	if want := "select 1\nfrom t;"; got != want {
		t.Fatalf("the entry is %q, want %q", got, want)
	}
	c.mu.Lock()
	texts := slices.Clone(c.highlighted)
	c.mu.Unlock()
	if !slices.Contains(texts, "select 1\nfrom t") {
		t.Errorf("the highlighter was never given both rows, only %q", texts)
	}
	// Bold is SGR 1 in ECMA-48.
	out := f.output()
	if i := strings.LastIndex(out, "from"); i < 0 || !strings.HasSuffix(out[:i], "\x1b[1m") {
		t.Errorf("from on the second row is not drawn bold:\n%q", out)
	}
}

// TestConsumerRunsWorkAtThePrompt holds what usql needs to write a notice
// that arrives while an entry is typed, such as a NOTIFY of PostgreSQL:
// RunAtPrompt writes it above the entry, and the entry comes back with every
// row and its prompt, to be typed on.
func TestConsumerRunsWorkAtThePrompt(t *testing.T) {
	c, f, _ := startConsumer(t, "")
	f.typed(t, "select 'a\r", "b")
	c.p.RunAtPrompt(func(w io.Writer) error {
		_, err := io.WriteString(w, "notice\n")
		return err //nolint:wrapcheck // the test hands on what the writer said
	})
	if got := c.entry(t, f, "';\r"); got != "select 'a\nb';" {
		t.Errorf("the entry is %q, want %q", got, "select 'a\nb';")
	}
	want := []string{"notice", "(nc)=> select 'a", "(nc)'> b';"}
	if screen := screenOf(f.output(), 80); len(screen) < 3 || !slices.Equal(screen[:3], want) {
		t.Errorf("the screen is %q, want %q", screen, want)
	}
}

// TestConsumerReleasesNoFile holds what usql does with a child on a terminal
// that is no file, such as a web page: Release says ErrNotAFile without
// calling the child, usql runs it on its own, and the next entry is read
// (usql issue 508). The test on a real terminal is in
// consumer_pty_test.go, and the test on a Windows console is
// TestConsoleReleasesTheConsole in sys_windows_test.go.
func TestConsumerReleasesNoFile(t *testing.T) {
	c, f, _ := startConsumer(t, "")
	c.child = func(*os.File) error { return nil }
	c.entry(t, f, `\!`+"\r")
	if c.children != 1 || c.released != 0 {
		t.Errorf("the child ran %d times, %d of them through Release, want once and never", c.children, c.released)
	}
	if got := c.entry(t, f, "select 1;\r"); got != "select 1;" {
		t.Errorf("after the child the entry is %q, want %q", got, "select 1;")
	}
}

// TestConsumerInterrupt holds usql's use of Ctrl-C: the entry is given up
// with ErrInterrupted, which is not the end of the input. It stays on the
// screen with ^C after it, as psql leaves it, and the next entry starts
// with a fresh prompt. b and Ctrl-C come apart, because a key typed ahead
// of Ctrl-C is not drawn, as in bash (D122).
func TestConsumerInterrupt(t *testing.T) {
	c, f, _ := startConsumer(t, "")
	f.typed(t, "select 'a\r", "b", "\x03")
	if ev := c.next(t, f); !errors.Is(ev.err, ErrInterrupted) {
		t.Fatalf("Ctrl-C gave %q, %v, want ErrInterrupted", ev.entry, ev.err)
	}
	if got := c.entry(t, f, "select 1;\r"); got != "select 1;" {
		t.Errorf("after Ctrl-C the entry is %q, want %q", got, "select 1;")
	}
	want := []string{"(nc)=> select 'a", "(nc)'> b^C", "(nc)=> select 1;"}
	if screen := screenOf(f.output(), 80); len(screen) < 3 || !slices.Equal(screen[:3], want) {
		t.Errorf("after Ctrl-C the screen is %q, want %q", screen, want)
	}
}
