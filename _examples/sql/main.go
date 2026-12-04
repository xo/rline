// Command sql is a small SQL prompt built on rline.
//
// It shows the two things that are hard to see from the package on its own:
// input that runs over more than one line, and highlighting that changes as
// the line is typed.
//
// A statement ends at a semicolon. Until then Enter starts another line, so a
// statement can be written over as many lines as it takes.
//
// Run it from the root of the repository with:
//
//	go run ./_examples/sql
//
// The folder starts with an underscore, so "./..." leaves it out, and a
// command has to name the folder.
//
// Tab completes the word before the cursor. When several words fit, it opens
// a numbered menu of them below the line, which WithCompletionMenu turns on.
// The arrow keys and Tab move through the menu, a digit or Enter takes a word,
// and Esc closes it.
//
// Pass -vi to edit with vi's keys, -inputrc to read an inputrc file, and -log
// to record everything read and written, which is the way to see what was
// drawn without watching it happen. The log is a log/slog handler, and byteLog
// below writes it in the form that uitest compares.
//
// A hint is the rest of the only word that fits, drawn in grey after the
// cursor when the typing stops. Pass -hints=false to turn the hints off, and
// -hint-delay to set how long the typing must stop before a hint is drawn.
// uitest turns the hints off in each session that is not about hints, and
// sets a long delay in the sessions that are, so that a key that comes late
// does not draw a hint in the middle of a word.
//
// \color prints a row with a background color that the markup leaves open.
// The color must stop at the end of the text, and the rows below it must have
// no background. uitest types it, and a person looks at the screen.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"sort"
	"strings"
	"sync"

	"github.com/xo/rline"
)

// historyFile is where the example keeps its history between runs. It is a
// plain name in the working directory rather than a hidden file in the home
// directory: an example should not leave something behind where the person
// running it is not looking.
const historyFile = "rline_example_history"

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

// run reads statements until the input ends.
func run() error {
	logPath := flag.String("log", "", "record the session to this file")
	vi := flag.Bool("vi", false, "edit with vi keys, as set -o vi does in bash")
	inputrcFile := flag.String("inputrc", "", "read this inputrc file")
	hints := flag.Bool("hints", true, "show the rest of the only word that fits, in grey after the cursor")
	hintDelay := flag.Duration("hint-delay", rline.DefaultHintDelay, "how long the typing must stop before a hint is drawn")
	flag.Parse()

	opts := []rline.Option{
		rline.WithPrompt("sql> ", "...> "),
		rline.WithHighlighter(rline.HighlighterFunc(highlight)),
		rline.WithCompleter(rline.CompleterFunc(complete)),
		rline.WithCompletionMenu(true),
		rline.WithViMode(*vi),
		rline.WithHints(*hints),
		rline.WithHintDelay(*hintDelay),
		rline.WithContinue(incomplete),
		// In the working directory rather than the home directory, so that
		// running the example leaves nothing outside the directory it was
		// run from. The name is in .gitignore for the same reason.
		rline.WithHistoryFile(historyFile),
		rline.WithHistoryLimit(rline.DefaultHistoryEntries),
	}
	if *inputrcFile != "" {
		opts = append(opts, rline.WithInputrcFile(*inputrcFile))
	}
	if *logPath != "" {
		f, err := os.Create(*logPath)
		if err != nil {
			return fmt.Errorf("opening the log: %w", err)
		}
		defer f.Close()
		opts = append(opts, rline.WithLogger(&byteLog{w: f}))
	}
	p, err := rline.New(opts...)
	if err != nil {
		return fmt.Errorf("starting the reader: %w", err)
	}
	defer func() { _ = p.Close() }()

	// The built in styles are the muted ones a code editor uses. This example
	// defines its own, in the bright ANSI colors, so that the highlighting is
	// obvious on any terminal and in any theme.
	out := p.Markup()
	p.DefineStyle("sql-keyword", "bold ansi-red")
	p.DefineStyle("sql-type", "bold ansi-yellow")
	p.DefineStyle("sql-const", "bold ansi-fuchsia")
	p.DefineStyle("sql-number", "bold ansi-aqua")
	p.DefineStyle("sql-string", "bold ansi-lime")
	p.DefineStyle("sql-comment", "ansi-gray")

	_, _ = fmt.Fprintln(out, "[b]rline[/b] SQL example.")
	_, _ = fmt.Fprintln(out, "[rline-info]A statement ends at a semicolon. \\q or exit leaves.[/]")
	_, _ = fmt.Fprintln(out, "[rline-info]Enter carries on until then, and the rows are one statement.[/]")
	_, _ = fmt.Fprintln(out, `[rline-info]\pass reads a password without showing it, then echoes it back.[/]`)

	// When there is no terminal to edit on, ReadLine hands back one line at a
	// time and WithContinue never runs, so the statement is joined here
	// instead. A tool wants the same answer either way.
	var pending strings.Builder
	for {
		line, err := p.ReadLine("")
		if errors.Is(err, io.EOF) {
			// The input ended rather than the user asking to leave, which is
			// what happens when the input is a file or a pipe that ran out.
			_, _ = fmt.Fprintln(out, "")
			return nil
		}
		if errors.Is(err, rline.ErrInterrupted) {
			// Ctrl-C gives up on the line rather than on the program. The
			// statement being built is thrown away and the prompt comes
			// back, which is what a shell does and what usql does with the
			// same error.
			//
			// This is the whole reason ReadLine answers ErrInterrupted
			// rather than an empty line: the C cannot tell the two apart,
			// so a program built on it cannot do this.
			pending.Reset()
			continue
		}
		if err != nil {
			return fmt.Errorf("reading a line: %w", err)
		}
		if !p.Interactive() {
			if pending.Len() > 0 {
				pending.WriteByte('\n')
			}
			pending.WriteString(line)
			line = pending.String()
			if incomplete(line) {
				continue
			}
			pending.Reset()
		}
		text := strings.TrimSpace(line)
		// A command is whatever is on the last row, so it works after a
		// statement has been started. The statement itself is still the whole
		// of what was typed.
		last := text
		if i := strings.LastIndexByte(last, '\n'); i >= 0 {
			last = strings.TrimSpace(last[i+1:])
		}
		if last == `\pass` {
			// Reading something that must not be shown, the way usql asks for
			// a database password.
			pw, err := p.Password("password: ")
			switch {
			case errors.Is(err, rline.ErrInterrupted):
				_, _ = fmt.Fprintln(out, "[rline-info]cancelled[/]")
				continue
			case errors.Is(err, io.EOF):
				return nil
			case err != nil:
				return fmt.Errorf("reading the password: %w", err)
			}
			// Echoed on purpose, so that what Password collected can be
			// checked against what was typed. A real program would not.
			_, _ = fmt.Fprintf(p, "password was %q (%d bytes)\n", pw, len(pw))
			continue
		}
		if last == `\color` {
			// The tag is not closed, so the background is still on when the
			// line ends. The markup writer must turn it off before the
			// newline, or a terminal fills the next row with it when the
			// screen scrolls (backlog item 20).
			_, _ = fmt.Fprintln(out, "[on ansi-blue]This background is left open, and stops here.")
			_, _ = fmt.Fprintln(out, "This row has no background.")
			continue
		}
		if text == "" || isQuit(last) {
			if isQuit(last) {
				// Leaving is not worth remembering. Without this, the
				// newest entry in every session is the command that ended
				// the one before it, and the up arrow brings that back
				// first.
				//
				// The save is needed as well: ReadLine has already written
				// the file by the time this runs, so forgetting the line in
				// memory alone would leave it on disk.
				p.RemoveLastHistory()
				if err := p.SaveHistory(); err != nil {
					return fmt.Errorf("saving the history: %w", err)
				}
				return nil
			}
			continue
		}
		// Plain, not markup: the statement came from the user and may hold a
		// bracket, which Print would read as a tag.
		_, _ = fmt.Fprintf(p, "ran %d line(s): %s\n",
			strings.Count(text, "\n")+1, strings.ReplaceAll(text, "\n", " "))
	}
}

// isQuit reports whether a line asks to leave.
//
// The last row is what counts, because the whole statement is one line now and
// a person types the word on the row they are on.
func isQuit(text string) bool {
	if i := strings.LastIndexByte(text, '\n'); i >= 0 {
		text = text[i+1:]
	}
	switch strings.TrimSpace(text) {
	case `\q`, "exit", "quit":
		return true
	}
	return false
}

// incomplete reports whether a statement is unfinished, so that Enter starts
// another row rather than running it.
//
// A statement is finished at a semicolon. A backslash command is finished at
// the end of its row, and so is a person asking to leave, or either would be
// swallowed into a statement that never ends.
func incomplete(line string) bool {
	text := strings.TrimSpace(line)
	if text == "" || isCommand(text) {
		return false
	}
	return !strings.HasSuffix(text, ";")
}

// isCommand reports whether the last row is a backslash command rather than
// part of a statement.
func isCommand(text string) bool {
	if i := strings.LastIndexByte(text, '\n'); i >= 0 {
		text = text[i+1:]
	}
	text = strings.TrimSpace(text)
	return strings.HasPrefix(text, `\`) || isQuit(text)
}

// sqlKeywords are the words the highlighter colors as keywords.
var sqlKeywords = map[string]bool{
	"select": true, "from": true, "where": true, "insert": true, "into": true,
	"values": true, "update": true, "set": true, "delete": true, "join": true,
	"left": true, "right": true, "inner": true, "outer": true, "on": true,
	"group": true, "order": true, "by": true, "having": true, "limit": true,
	"offset": true, "as": true, "distinct": true, "union": true, "create": true,
	"table": true, "drop": true, "alter": true, "index": true,
	// Enough words starting with the same letter that one keystroke fills the
	// completion menu, which is how the column layout can be seen at all.
	"case": true, "cast": true, "coalesce": true, "column": true,
	"constraint": true, "cross": true, "count": true, "check": true,
	"current_date": true, "current_time": true, "current_timestamp": true,
	"cascade": true, "collate": true, "commit": true,
}

// sqlTypes are colored as types.
var sqlTypes = map[string]bool{
	"int": true, "integer": true, "text": true, "varchar": true, "boolean": true,
	"timestamp": true, "date": true, "numeric": true, "serial": true,
}

// sqlConstants are colored as constants.
var sqlConstants = map[string]bool{
	"null": true, "true": true, "false": true, "and": true, "or": true, "not": true,
}

// highlight colors the parts of a SQL statement as it is typed.
//
// It walks the line once, marking each stretch it recognises. Everything it
// does not mark keeps the color of the terminal.
func highlight(h *rline.LineStyle) {
	input := h.Text()
	for i := 0; i < len(input); {
		switch {
		case strings.HasPrefix(input[i:], "--"):
			// A comment runs to the end of the line.
			n := strings.IndexByte(input[i:], '\n')
			if n < 0 {
				n = len(input) - i
			}
			h.Style(i, n, "sql-comment")
			i += n
		case input[i] == '\'':
			// A string runs to the closing quote, or to the end if there is
			// none yet, which is what a half typed string looks like.
			n := strings.IndexByte(input[i+1:], '\'')
			if n < 0 {
				n = len(input) - i
			} else {
				n += 2
			}
			h.Style(i, n, "sql-string")
			i += n
		case isDigit(input[i]):
			n := 0
			for i+n < len(input) && (isDigit(input[i+n]) || input[i+n] == '.') {
				n++
			}
			h.Style(i, n, "sql-number")
			i += n
		case isWordByte(input[i]):
			n := 0
			for i+n < len(input) && isWordByte(input[i+n]) {
				n++
			}
			word := strings.ToLower(input[i : i+n])
			switch {
			case sqlKeywords[word]:
				h.Style(i, n, "sql-keyword")
			case sqlTypes[word]:
				h.Style(i, n, "sql-type")
			case sqlConstants[word]:
				h.Style(i, n, "sql-const")
			}
			i += n
		default:
			i++
		}
	}
}

// isDigit reports whether c is a decimal digit.
func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// isWordByte reports whether c can appear in an identifier.
func isWordByte(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || isDigit(c)
}

// complete offers the SQL words that start with what has been typed.
//
// A completer is handed the prefix to complete and calls Add for each answer.
// This one walks its three word lists, which is enough to show how completion
// is wired up.
func complete(c *rline.Completion, prefix string) {
	// The prefix is only what is in front of the cursor, so completing while
	// the cursor sits inside a word would offer the rest of a word that is
	// already there: with the cursor after "wh" in "where", the answer is
	// "where" and taking it gives "whereere". The whole line says so.
	if line, at := c.Text(), c.Cursor(); at < len(line) && isWordByte(line[at]) {
		return
	}
	word := prefix
	// Complete the last word rather than the whole line.
	if i := strings.LastIndexAny(word, " \t\n(,"); i >= 0 {
		word = word[i+1:]
	}
	if word == "" {
		return
	}
	lower := strings.ToLower(word)
	var found []string
	for _, set := range []map[string]bool{sqlKeywords, sqlTypes, sqlConstants} {
		for w := range set {
			if strings.HasPrefix(w, lower) && w != lower {
				found = append(found, w)
			}
		}
	}
	sort.Strings(found)
	for _, w := range found {
		// The replacement takes the place of the word already typed, so the
		// part already there is deleted first.
		if !c.AddCandidate(rline.Candidate{Replacement: w, DeleteBefore: len(word)}) {
			return
		}
	}
}

// byteLog is a log/slog handler that writes a session one record to a line,
// in the form that uitest compares. A line starts with "<" for what was
// written to the terminal, ">" for a byte read from the keyboard, or "=" for
// a finished line or another event of the session. The bytes are escaped so
// that the log can be read by eye, with the escape byte written as "\e".
type byteLog struct {
	mu sync.Mutex
	w  io.Writer
}

// Enabled satisfies slog.Handler. The log takes every record, at every level.
func (h *byteLog) Enabled(context.Context, slog.Level) bool { return true }

// Handle satisfies slog.Handler.
func (h *byteLog) Handle(_ context.Context, r slog.Record) error {
	var text string
	r.Attrs(func(a slog.Attr) bool {
		if a.Key == rline.LogBytes || a.Key == rline.LogText {
			text = a.Value.String()
		}
		return true
	})
	mark := "="
	switch r.Message {
	case rline.LogWrite:
		mark = "<"
	case rline.LogRead:
		mark = ">"
	case rline.LogLine:
	default:
		text = "<" + r.Message + ">"
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, err := fmt.Fprintf(h.w, "%s %s\n", mark, escapeBytes(text)); err != nil {
		return fmt.Errorf("writing the log: %w", err)
	}
	return nil
}

// WithAttrs satisfies slog.Handler. rline adds no attributes to its logger.
func (h *byteLog) WithAttrs([]slog.Attr) slog.Handler { return h }

// WithGroup satisfies slog.Handler. rline opens no groups.
func (h *byteLog) WithGroup(string) slog.Handler { return h }

// escapeBytes renders bytes so that a person can read them. The escape byte
// becomes "\e" and the other control bytes become "\xNN". Bytes above 0x7f
// pass through, so that text outside ASCII stays legible.
func escapeBytes(s string) string {
	var sb strings.Builder
	for i := range len(s) {
		switch c := s[i]; c {
		case 0x1b:
			sb.WriteString(`\e`)
		case '\\':
			sb.WriteString(`\\`)
		case '\r':
			sb.WriteString(`\r`)
		case '\n':
			sb.WriteString(`\n`)
		case '\t':
			sb.WriteString(`\t`)
		default:
			if c < 0x20 || c == 0x7f {
				fmt.Fprintf(&sb, `\x%02x`, c)
				continue
			}
			sb.WriteByte(c)
		}
	}
	return sb.String()
}
