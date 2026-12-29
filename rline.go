// Package rline reads lines from a terminal, with editing, history,
// completion and syntax highlighting.
//
// [New] returns a [Prompt]. A Prompt embeds a [Session], which does the
// reading, and holds a [MarkupWriter], which writes styled output:
//
//	p, err := rline.New(rline.WithPrompt("> ", "| "))
//	if err != nil {
//		return err
//	}
//	defer p.Close()
//
//	for {
//		line, err := p.ReadLine("")
//		switch {
//		case errors.Is(err, io.EOF):
//			return nil // the input ended
//		case errors.Is(err, rline.ErrInterrupted):
//			continue // the line was given up
//		case err != nil:
//			return err
//		}
//		fmt.Fprintf(p, "read: %s\n", line)
//	}
//
// A Prompt is an [io.Writer] for plain text, which is what most of what a
// program prints is: a bracket in it is not a tag. Write through it rather
// than to os.Stdout, because the terminal it writes through is the one that
// knows where the prompt is. Markup such as "[red]text[/red]" goes through
// [Prompt.Markup].
//
// Every position and count this package takes is a byte offset, which is what
// indexes a Go string. The one exception is [LineStyle.StyleRunes], which
// says so in its name.
//
// # Its origin
//
// rline is a port of isocline, a readline replacement written in C by Daan
// Leijen. isocline carries the MIT license, and this copyright notice covers
// every part of this package that derives from it:
//
//	Copyright (c) 2021, Daan Leijen
//
// The port does not use cgo. Inside, it keeps the behavior of the C code even
// where that behavior is wrong, because recorded sessions from the C build
// are the test corpus, and each departure carries a comment where the code
// makes it. The interface above is deliberately not a translation of the C
// one: it is shaped for Go. [ReadLine] answering [ErrInterrupted] is the one
// place where a behavior rather than a name departs, because the C cannot
// tell an abandoned line from an empty one and a shell has to.
package rline

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"math"
	"os"
	"os/signal"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/xo/rline/ansi"
	"github.com/xo/rline/internal/editor"
	"github.com/xo/rline/internal/text"
	"github.com/xo/rline/key"
)

// --------------------------------------------------------------------------
// rline.go

// --------------------------------------------------------------------------
// rline.go

// Error is an error.
//
// The errors this package returns are constants of this type rather than
// package level variables, so that nothing can reassign one. A var holding an
// error is writable by any code that can see it, and an error value that
// changes underneath a caller comparing against it is a fault nobody looks
// for.
//
// The text of each one is its own name with the Err prefix taken off:
// ErrClosed reads "closed". So the message a caller prints and the identifier
// they looked it up by are the same words, and neither can drift from the
// other. Context belongs in the wrapping at the place the error is returned,
// not in the sentinel.
type Error string

// Error satisfies the error interface.
func (err Error) Error() string {
	return string(err)
}

// Error values.
const (
	// ErrClosed is returned by a Session that has been closed.
	ErrClosed Error = "closed"

	// ErrInterrupted is returned when the user abandoned what was being read
	// with Ctrl-C, which asks for the reading to be given up rather than for
	// the input to end. The line stays on the screen with ^C in it, as bash
	// leaves it (D122). Ctrl-G is readline's abort, and gives nothing up
	// (D45).
	//
	// The C has no way to say this. It clears the line and hands back an
	// empty string, so a caller cannot tell an abandoned line from Enter on
	// an empty one. A shell has to: usql resets its statement buffer on an
	// interrupt and carries on, and would otherwise run whatever Ctrl-C left
	// behind. This is the one place where the port departs from the C over a
	// behaviour rather than a fault.
	ErrInterrupted Error = "interrupted"

	// ErrCommandExists is returned by New when WithCommand names a command
	// that readline or rline already has (D58).
	ErrCommandExists Error = "command exists"

	// ErrNotAFile is returned by Release when the Session writes to
	// something that is not a file, such as a buffer, so there is no file to
	// give to another program.
	ErrNotAFile Error = "not a file"

	// ErrUnknownCommand is returned by Bind when it is given a name that no
	// command has (D76).
	ErrUnknownCommand Error = "unknown command"

	// ErrUnknownKeymap is returned when a keymap is named that readline does
	// not have (D76).
	ErrUnknownKeymap Error = "unknown keymap"

	// ErrUnknownVariable is returned by SetVariable when it is given a name
	// that readline has no variable for (D76).
	ErrUnknownVariable Error = "unknown variable"

	// ErrInvalidSequence is returned when a key sequence holds a byte that
	// stands for no key (D76).
	ErrInvalidSequence Error = "invalid sequence"

	// ErrInvalidValue is returned by SetVariable and ParseAndBind when the
	// value or the line holds a line break, which no line of an inputrc file
	// can hold (D76, D77).
	ErrInvalidValue Error = "invalid value"

	// ErrNotSettable is returned by Set when it is given an option that
	// cannot change after New, such as WithStdout (D141).
	ErrNotSettable Error = "not settable"

	// ErrHistoryLocked is what HistoryErr and SaveHistory wrap when another
	// session held the lock of the history file for longer than rline
	// waits, about a second (D157). A line that ReadLine read still went
	// into the file then, and a full write of the file waits for the next
	// save.
	ErrHistoryLocked Error = "history locked"

	// errNotATerminal is returned when the file descriptor a Session was
	// given is not a terminal, which is how a program reading a pipe or a
	// file ends up reading plain lines with no editing.
	errNotATerminal Error = "not a terminal"
)

// --------------------------------------------------------------------------
// api.go

// The public interface.
//
// This is the one part of the port that is not a translation. The C keeps a
// single environment in a process global and every public function reaches for
// it, so a program can only have one line reader and cannot say which terminal
// it is on. A Go package should not work that way, so the state lives in a
// Session that the caller makes, and the settings are options passed when it is
// made rather than global switches flipped afterwards.
//
// Ported in spirit, not in shape, from isocline/src/isocline.c.

// Default settings.
const (
	// DefaultPromptMarker is written after the prompt text.
	DefaultPromptMarker = "> "

	// DefaultMatchPairs are the pairs whose partner is highlighted.
	DefaultMatchPairs = "()[]{}"

	// DefaultAutoPairs are the pairs that close themselves when typed.
	DefaultAutoPairs = `()[]{}""''`

	// DefaultHintDelay is how long to wait before showing a hint.
	DefaultHintDelay = 400 * time.Millisecond

	// DefaultMultilineEOL ends a row of a line that carries on below, when
	// the program has no WithContinue. WithMultilineEOL sets another.
	DefaultMultilineEOL = '\\'

	// DefaultAppName is the name of the program that $if tests in an inputrc
	// file, unless WithAppName sets another.
	DefaultAppName = "rline"

	// DefaultHistoryEntries is how many lines are remembered: 500, which is
	// what psql keeps. The C keeps 200 and cannot keep more (D67).
	DefaultHistoryEntries = 500

	// NoHistoryLimit is the limit of WithHistoryLimit and
	// WithHistoryFileLimit that holds every entry, as a negative HISTSIZE
	// or HISTFILESIZE does in bash.
	NoHistoryLimit = math.MaxInt

	// DefaultHistoryFileMode is the permission a history file is created
	// with: readable and writable by its owner and by nobody else.
	//
	// A history file holds whatever was typed at the prompt, which for a
	// shell can include a connection string with a password in it. The C
	// takes the same view, calling chmod after fopen to force 0600, except
	// on Windows where it does not try. The port dropped that call and
	// created the file 0666, so the mode was whatever the umask left,
	// usually 0644 and readable by everyone on the machine. This is the
	// mode being chosen rather than inherited.
	//
	// A new file gets the mode, and so does a file that rline writes in
	// full, at SaveHistory or when it cuts the file to its limit, whatever
	// the umask, as bash 5.3 made its file 0600 under a umask of 000 and at
	// history -w. A line appended to a file that is there keeps the mode of
	// the file, as bash kept 0644 (D157). On Windows, where the mode sets
	// only the read-only attribute, a mode that gives nothing to the group
	// and to others, as this one, gets a protected access control list
	// that allows the user, SYSTEM and Administrators. Use
	// WithHistoryFileMode to widen or narrow it.
	DefaultHistoryFileMode fs.FileMode = 0o600
)

// fileLimitOfList is the limit of the history file in the config when the
// program gives none: the limit of the list, as HISTFILESIZE is HISTSIZE by
// default in bash (D159). WithHistoryFileLimit never gives it, because it
// holds a limit at zero or more.
const fileLimitOfList = -1

// defaultStyles are the styles that markup can use without defining them. The
// names starting with "ic-" are the editor's own.
var defaultStyles = [][2]string{
	{"rline-prompt", "ansi-green"},
	{"rline-info", "ansi-darkgray"},
	{"rline-diminish", "ansi-lightgray"},
	{"rline-emphasis", "#ffffd7"},
	{"rline-hint", "ansi-darkgray"},
	{"rline-error", "#d70000"},
	{"rline-bracematch", "ansi-white"},
	{"keyword", "#569cd6"},
	{"control", "#c586c0"},
	{"number", "#b5cea8"},
	{"string", "#ce9178"},
	{"comment", "#6A9955"},
	{"type", "darkcyan"},
	{"constant", "#569cd6"},
}

// Session reads lines from a terminal, with editing, history and completion.
//
// A Session is not safe for use from more than one goroutine at a time.
type Session struct {
	// env holds the terminal, the keyboard and everything the editor reads.
	env *env

	// plain reads lines when there is no terminal to edit on, which is what
	// happens when the input is a pipe or a file.
	plain *bufio.Reader

	// canEdit says there is a terminal to edit on. Without one the input is
	// read plainly, a line at a time.
	canEdit bool

	// closed stops a second Close from touching the terminal again.
	closed bool

	// logger records the session, and may be nil.
	logger *sessionLog

	// stderr is where the program's errors go, which need not be where its
	// output goes. It is never nil once New has built the Session.
	stderr io.Writer

	// out is the file the Session writes to, which Release gives to another
	// program. It is nil when the output is not a file.
	out *os.File
}

// config carries what New needs before it builds a Session.
type config struct {
	// Where the session reads and writes. A negative fd means standard input.
	inFd   int
	stdout io.Writer

	// stderr is where the program's errors go, which need not be where its
	// output goes.
	stderr io.Writer

	// The prompt, and the one used for the lines after the first.
	promptMarker  string
	cpromptMarker string

	// Where the history is kept, and how much of it.
	historyFile string

	// historyFileMode is the permission a history file is created with.
	// Zero means DefaultHistoryFileMode.
	historyFileMode fs.FileMode
	historyLimit    int

	// historyFileLimit is the most entries that the history file holds
	// (D99). NoHistoryLimit lets the file hold what the list holds.
	historyFileLimit int

	// historyDuplicates keeps every copy of a line, and manualHistory leaves
	// the history to the program (D72).
	historyDuplicates bool
	manualHistory     bool

	// historyControl and historyFilter decide which lines the history
	// leaves out, as HISTCONTROL and HISTIGNORE do in bash (D99).
	historyControl HistoryControl
	historyFilter  func(line, previous string) bool

	// historyControlGiven says that the program gave WithHistoryControl,
	// with any value, and so ReadLine keeps every line that is not empty,
	// as bash does (D103).
	historyControlGiven bool

	// What marks up a line, what completes a word, and what decides whether a
	// line is finished.
	highlighter Highlighter
	completer   Completer
	cont        func(string) bool

	// hinter gives a hint that shows at the end of the line (D157, D163).
	hinter Hinter

	// rowPrompt gives the prompt of each row after a newline (D96).
	rowPrompt func(string) string

	// Editing settings.
	opts editor.EditOptions

	// Settings that turn parts of the editor off.
	color           bool
	beep            bool
	multilineIndent bool
	braceMatching   bool
	hints           bool
	inlineHelp      bool
	multiline       bool
	autoTab         bool
	completionMenu  bool

	// manualInterruptNewline leaves the newline after a line that Ctrl-C
	// gave up to the program (D121).
	manualInterruptNewline bool
	// handledSignals says which signals the program handles, so that rline
	// does not catch them. nil is none.
	handledSignals func(sig os.Signal) bool

	hintDelay time.Duration

	// The inputrc file to read: the user's, or the one named, and the name
	// of the program that $if tests in it.
	userInputrc bool
	inputrcFile string
	appName     string
	viMode      bool

	// inputrcLines are lines of an inputrc file that apply after the
	// inputrc file (D100).
	inputrcLines []string

	// logger records everything read and written, and may be nil.
	logger slog.Handler

	// commands are the program's own commands, by name (D58).
	commands map[string]Command

	// stdin reads the keys when it is not a terminal, which is what a pipe or a
	// test gives.
	stdin io.Reader

	// terminal is a terminal that the program gives, in place of standard
	// input and output (D79).
	terminal Terminal

	// wrapMark draws a mark at the end of a row that filled the terminal
	// (D86).
	wrapMark bool
}

// Option changes a setting of a Session. New takes every Option. Set takes
// the options that can change after New, and its documentation lists them
// (D141). The zero Option changes nothing.
type Option struct {
	// name is the name of the function that made the Option, which an error
	// of Set names.
	name string

	// apply changes the setting in the config that New and Set read.
	apply func(*config)

	// part is the part of the Session that Set changes for the Option.
	// Zero says that the setting cannot change after New.
	part settable
}

// settable names a part of a Session that Set can change after New (D141).
// The values combine with |.
type settable uint8

// The parts of a Session that Set can change.
const (
	// setHistory is the history: its limits, which lines it leaves out,
	// the mode of a new file, and whether ReadLine adds lines.
	setHistory settable = 1 << iota
	// setPrompt is the marker after the prompt and the continuation marker.
	setPrompt
	// setCompleter is the completer.
	setCompleter
	// setHighlighter is the highlighter.
	setHighlighter
	// setHinter is the hinter of WithHinter and WithHistoryHint.
	setHinter
)

// option returns an Option called name that New takes and Set refuses.
func option(name string, apply func(*config)) Option {
	return Option{name: name, apply: apply}
}

// settableOption returns an Option called name that Set takes too, and that
// changes part of the Session there.
func settableOption(name string, part settable, apply func(*config)) Option {
	return Option{name: name, apply: apply, part: part}
}

// WithStdout writes to stdout rather than to os.Stdout.
//
// The name follows os/exec.Cmd, x/crypto/ssh.Session and chzyer/readline,
// where Stdout names the stream acting as standard output rather than the
// file descriptor: a bytes.Buffer or a pipe is a perfectly good one.
//
// When stdout is a Windows console, the console reads escape sequences from
// New to Close, as it must for what rline writes. Close puts back the mode
// that the console had.
func WithStdout(stdout io.Writer) Option {
	return option("WithStdout", func(c *config) { c.stdout = stdout })
}

// WithStderr sends the program's errors to stderr rather than to os.Stderr.
//
// The editor draws on the output, which WithStdout sets, and a program's own
// output goes there too, because the terminal the editor draws through is the
// one that knows where the prompt is. Errors are the one thing a program
// often wants somewhere else: a shell whose results are being written to a
// file still wants its errors on the screen.
//
// Whatever the destination, errors written through Session.Stderr keep their
// order with respect to the output, because the terminal is flushed before
// each one. Writing to os.Stderr directly does not, and the two streams then
// interleave however the operating system happens to buffer them.
//
// The audible bell goes to stderr too, as readline writes it to standard
// error (D153). A program that gives WithTerminal a Terminal can give it here
// as well, so that the bell reaches the Terminal. rline then writes a
// carriage return in front of each newline of the errors, as it does for the
// draw (D152).
func WithStderr(stderr io.Writer) Option {
	return option("WithStderr", func(c *config) { c.stderr = stderr })
}

// WithStdin reads keys from stdin rather than from os.Stdin.
//
// As with WithStdout, the name does not promise the real standard input, and
// it does not promise a file descriptor either.
//
// Editing needs a terminal, which is reached by file descriptor on Unix and
// by handle on Windows. So a reader that can say which descriptor it is — an
// *os.File, or anything else with an Fd method — is edited on, and anything
// else is read plainly with no editing, the same as a pipe.
//
// A *bufio.Reader cannot be edited on, whatever it wraps, because wrapping
// hides the descriptor and takes bytes out of the terminal that the editor
// then never sees. Pass the *os.File itself.
//
// A caller holding a bare descriptor can make one with os.NewFile.
func WithStdin(stdin io.Reader) Option {
	return option("WithStdin", func(c *config) {
		c.stdin = stdin
		// An anonymous interface rather than a check for *os.File, so that a
		// wrapper which keeps the descriptor works too.
		if f, ok := stdin.(interface{ Fd() uintptr }); ok {
			c.inFd = int(f.Fd())
		}
	})
}

// WithPrompt sets the marker written after the prompt text, and the one used
// on the lines after the first. An empty continuation marker repeats the
// first.
//
// The marker is not the prompt. ReadLine is handed the prompt text for that
// one line, and the marker is what is drawn after it, so a prompt text of
// "sql" and a marker of "> " are shown as "sql> ".
func WithPrompt(marker, continuation string) Option {
	return settableOption("WithPrompt", setPrompt, func(c *config) {
		c.promptMarker = marker
		c.cpromptMarker = continuation
		if continuation == "" {
			c.cpromptMarker = marker
		}
	})
}

// WithTerminal reads keys from terminal and draws on it, in place of standard
// input and output, where there is no file descriptor to read keys from:
// xterm.js in a web page under GOOS=js, or a test (D79). The Session edits
// lines on it whatever $TERM says, takes no terminfo entry, and reads it as
// UTF-8. WithStdin and WithStdout are not used when it is set.
//
// rline writes a carriage return in front of each newline that it writes to
// terminal, as a terminal of Unix does with the output of a program, so
// terminal writes what it gets as it is (D152). The bell goes to the writer
// of WithStderr, and not to terminal, unless WithStderr is given terminal
// too (D153).
func WithTerminal(terminal Terminal) Option {
	return option("WithTerminal", func(c *config) { c.terminal = terminal })
}

// WithWrapMark draws a mark at the end of a row that filled the terminal, so
// that it reads differently from a row that the line breaks itself. It is on
// by default, as isocline draws it, with each row ending two columns before
// the edge. WithWrapMark(false) lays the rows out as readline does: a row
// fills the terminal to its edge, and a row that only wraps starts at the
// left edge with no continuation marker. With WithMultilineIndent(false) and
// empty markers, a long line then looks as it does in bash (D86, D91).
func WithWrapMark(wrapMark bool) Option {
	return option("WithWrapMark", func(c *config) { c.wrapMark = wrapMark })
}

// WithHistoryFile keeps the history in the named file, so that it outlives
// the program. An empty name keeps it only while the program runs.
func WithHistoryFile(name string) Option {
	return settableOption("WithHistoryFile", setHistory, func(c *config) { c.historyFile = name })
}

// WithHistoryFileMode sets the permission a history file is created with,
// rather than DefaultHistoryFileMode.
//
// A new file gets the mode, and so does a file that rline writes in full,
// at SaveHistory or when it cuts the file to its limit, whatever the umask,
// as bash does. A line appended to a file that is there keeps the mode of
// the file (D157). On Windows, a mode that gives nothing to the group and
// to others, such as 0600, gets a protected access control list that allows
// the user, SYSTEM and Administrators, on a new file and on each file that
// rline writes in full. A wider mode keeps the list of the folder.
func WithHistoryFileMode(historyFileMode fs.FileMode) Option {
	return settableOption("WithHistoryFileMode", setHistory, func(c *config) { c.historyFileMode = historyFileMode })
}

// WithHistoryLimit holds at most n entries. A limit of zero or less turns the
// history off, so nothing is remembered between lines and the arrow keys have
// nothing to walk through. NoHistoryLimit holds every entry, as a negative
// HISTSIZE does in bash (D99).
func WithHistoryLimit(historyLimit int) Option {
	return settableOption("WithHistoryLimit", setHistory, func(c *config) { c.historyLimit = max(historyLimit, 0) })
}

// WithHistoryFileLimit keeps at most the newest n entries in the history
// file, as HISTFILESIZE does in bash. ReadLine appends each line to the
// file, and when the file then holds more than n entries, it writes the
// file again with its newest n, the lines of other sessions among them.
// SaveHistory writes at most the newest n entries of the history. A limit
// of zero or less keeps the file empty. NoHistoryLimit lets the file grow
// without end, as a negative HISTFILESIZE does (D99, D159).
//
// Without this option the file holds as many entries as the history can:
// the limit of WithHistoryLimit, as HISTFILESIZE is HISTSIZE by default in
// bash. The file can hold more entries than the history, because other
// sessions append to it too.
func WithHistoryFileLimit(historyFileLimit int) Option {
	return settableOption("WithHistoryFileLimit", setHistory, func(c *config) { c.historyFileLimit = max(historyFileLimit, 0) })
}

// WithHistoryControl leaves lines out of the history as HISTCONTROL does in
// bash (D99). The zero value leaves out none. It applies to the lines that
// ReadLine adds and to those of AddHistory, as bash applies HISTCONTROL to
// history -s.
//
// With this option, at any value, ReadLine adds every line that is not
// empty, as bash does: a line of one character, and a line of only spaces,
// unless the control leaves it out. Without it, ReadLine adds only a line of
// two characters or more, as isocline does (D103).
//
// HistoryEraseDups takes out each earlier copy of a line even with
// WithHistoryDuplicates. A program that wants bash's behavior gives
// WithHistoryDuplicates(true) too, so that a line that is already in the
// history stays there unless the control says otherwise.
func WithHistoryControl(historyControl HistoryControl) Option {
	return settableOption("WithHistoryControl", setHistory, func(c *config) { c.historyControl, c.historyControlGiven = historyControl, true })
}

// WithHistoryFilter asks historyFilter about each line before it goes into
// the history, after WithHistoryControl has kept it, as bash tests
// HISTIGNORE after HISTCONTROL (D99). previous is the newest entry, or ""
// when the history is empty, which is what the "&" of HISTIGNORE matches.
// The line goes in when historyFilter returns true. It applies where
// WithHistoryControl applies.
func WithHistoryFilter(historyFilter func(line, previous string) bool) Option {
	return settableOption("WithHistoryFilter", setHistory, func(c *config) { c.historyFilter = historyFilter })
}

// WithHistoryDuplicates keeps every copy of a line in the history, as
// readline does. By default, a line that is already in the history moves to
// the end, and its earlier copy goes, so that Up does not show it twice
// (D72).
func WithHistoryDuplicates(historyDuplicates bool) Option {
	return settableOption("WithHistoryDuplicates", setHistory, func(c *config) { c.historyDuplicates = historyDuplicates })
}

// WithManualHistory leaves the history to the program, as readline does.
// ReadLine then adds no line itself, and the program adds what it keeps with
// AddHistory, as a shell does for HISTCONTROL and HISTIGNORE. By default,
// ReadLine adds each line of two characters or more (D72), and with
// WithHistoryControl each line that is not empty (D103).
//
// ReadLine still appends to the history file after each line the entries
// that went in since the last write, so a line that the program adds is in
// the file after the next line is read, or after SaveHistory (D159).
func WithManualHistory(manualHistory bool) Option {
	return settableOption("WithManualHistory", setHistory, func(c *config) { c.manualHistory = manualHistory })
}

// WithHistory turns the history on or off, keeping whatever file and limit
// were set.
func WithHistory(enabled bool) Option {
	return settableOption("WithHistory", setHistory, func(c *config) {
		if enabled {
			if c.historyLimit <= 0 {
				c.historyLimit = DefaultHistoryEntries
			}
			return
		}
		c.historyLimit = 0
	})
}

// WithHighlighter marks up each line as it is typed.
func WithHighlighter(highlighter Highlighter) Option {
	return settableOption("WithHighlighter", setHighlighter, func(c *config) { c.highlighter = highlighter })
}

// WithCompleter offers completions for the word at the cursor.
func WithCompleter(completer Completer) Option {
	return settableOption("WithCompleter", setCompleter, func(c *config) { c.completer = completer })
}

// WithContinue decides whether Enter finishes the line or starts another row
// inside it.
//
// The function is handed everything typed so far, across every row, not the
// row that was just typed, and answers true when it is not finished. That is
// how a prompt keeps reading until a statement is closed, and it keeps the
// whole statement in one buffer, which is handed back at once. readline's
// commands treat the rows as one line: Ctrl-A goes to the start of the
// statement, and Up puts an earlier statement in its place (D46). In one row,
// on a dumb terminal or with horizontal-scroll-mode, the keys stop at the
// newline instead, as bash's keys stop at the start of the line after PS2: no
// key goes back before it, and the completer and a Command see only the row
// after it (D143).
//
// Enter and Ctrl-J both run readline's accept-line. When cont answers true,
// the line breaks at the cursor, wherever the cursor is.
//
// With this, the line continuation character of WithMultilineEOL is text
// like any other: it stays in the line, the function sees it, and the line
// goes on only when the function says so (D146). So a function that reads
// the line as a shell does can tell `a\` from `a\\`, where the second
// backslash is escaped. Without this, Enter finishes the line, unless the
// line continuation character is before the cursor at the end of a row.
func WithContinue(cont func(text string) bool) Option {
	return option("WithContinue", func(c *config) { c.cont = cont })
}

// WithMultilineEOL sets the line continuation character, which is
// DefaultMultilineEOL, a backslash, unless this sets another. Zero turns the
// rule off.
//
// The rule is for a program that has no WithContinue. When Enter is typed
// with the cursor after the character, at the end of a row, the character
// turns into a newline, and the line goes on in the next row. With
// WithContinue the rule does not apply, and the function decides (D146).
func WithMultilineEOL(multilineEOL rune) Option {
	return option("WithMultilineEOL", func(c *config) { c.opts.MultilineEOL = multilineEOL })
}

// WithRowPrompt gives each row that starts after a newline its own prompt,
// in place of the continuation marker (D96). rowPrompt is handed all the text
// of the line before that row, the newline included, and returns the prompt
// of the row, such as psql's PROMPT2 with "%l" and "%R" filled in. A row that
// only wraps keeps the continuation marker.
//
// rowPrompt is called again whenever the text changes, so an edit on an
// earlier row or a paste changes the prompts after it. It is called once for
// each row on each change, so it must be quick.
//
// The rows after the first are all as wide as the widest of their prompts, and
// a narrower prompt is padded on the left, as the continuation marker is. So
// when a longer prompt appears, the rows above it move to the right.
func WithRowPrompt(rowPrompt func(before string) string) Option {
	return option("WithRowPrompt", func(c *config) { c.rowPrompt = rowPrompt })
}

// WithColor writes color when the terminal supports it. Turning it off writes
// none, whatever the terminal supports.
func WithColor(color bool) Option {
	return option("WithColor", func(c *config) { c.color = color })
}

// WithBeep beeps where the editor would. Turning it off stays quiet.
func WithBeep(beep bool) Option {
	return option("WithBeep", func(c *config) { c.beep = beep })
}

// WithMultiline allows line breaks inside one line. Turning it off refuses
// them, so a line is always one row.
func WithMultiline(multiline bool) Option {
	return option("WithMultiline", func(c *config) { c.multiline = multiline })
}

// WithBraceMatching highlights the partner of the brace at the cursor.
func WithBraceMatching(braceMatching bool) Option {
	return option("WithBraceMatching", func(c *config) { c.braceMatching = braceMatching })
}

// WithBraceInsertion closes a brace automatically when one is typed.
func WithBraceInsertion(autoPair bool) Option {
	return option("WithBraceInsertion", func(c *config) { c.opts.AutoPair = autoPair })
}

// WithUserInputrc reads the user's inputrc file, as GNU readline does. When
// $INPUTRC is set, it reads that file and no other, and reads nothing when
// the file is missing. Otherwise it reads ~/.inputrc, or else /etc/inputrc
// when that is missing. On Windows the file is ~/_inputrc, and there is no
// /etc/inputrc. The key bindings, macros and variables of the file
// change how the keys edit the line, and they override the program's own
// (D41). Notices lists each line of the file, or of a file that it includes,
// that rline cannot parse, and what in the file rline does not support
// (D108).
func WithUserInputrc(userInputrc bool) Option {
	return option("WithUserInputrc", func(c *config) { c.userInputrc = userInputrc })
}

// WithInputrcFile reads the named inputrc file in place of the user's.
// Notices lists each line of it, or of a file that it includes, that rline
// cannot parse, with the name of the file and the number of the line, and
// what in it rline does not support (D104, D108).
func WithInputrcFile(inputrcFile string) Option {
	return option("WithInputrcFile", func(c *config) { c.inputrcFile = inputrcFile })
}

// WithInputrcLines applies the lines of an inputrc file after the inputrc
// file that WithUserInputrc or WithInputrcFile reads, as though they were
// one more file (D100). So they win over the user's file. They start in the
// keymap of the editing mode that the file left, as readline reads a file in
// the keymap in use. Notices lists a line that rline cannot parse, with its
// number in inputrcLines, counted from 1, in the form of a line of a file
// (D104), and what in the lines rline does not support. C-x C-r applies them
// again after the file.
func WithInputrcLines(inputrcLines []string) Option {
	return option("WithInputrcLines", func(c *config) { c.inputrcLines = slices.Clone(inputrcLines) })
}

// WithViMode edits as vi does, starting each line in insert mode, as
// "set editing-mode vi" does in an inputrc file. The user's inputrc, read
// with WithUserInputrc, can set the mode back (D41).
func WithViMode(viMode bool) Option {
	return option("WithViMode", func(c *config) { c.viMode = viMode })
}

// WithAppName sets the name of the program that $if tests in an inputrc
// file, as readline's rl_readline_name does. It is DefaultAppName unless the
// program sets it.
func WithAppName(appName string) Option {
	return option("WithAppName", func(c *config) { c.appName = appName })
}

// WithHints shows the rest of the only completion that fits, in grey after
// the cursor.
func WithHints(hints bool) Option {
	return option("WithHints", func(c *config) { c.hints = hints })
}

// WithInlineHelp shows the short reminder below the line while searching the
// history.
func WithInlineHelp(inlineHelp bool) Option {
	return option("WithInlineHelp", func(c *config) { c.inlineHelp = inlineHelp })
}

// WithMultilineIndent lines the rows after the first up under the prompt.
func WithMultilineIndent(multilineIndent bool) Option {
	return option("WithMultilineIndent", func(c *config) { c.multilineIndent = multilineIndent })
}

// WithKeepInterrupted changes nothing. A line that Ctrl-C gives up always
// stays on the screen, as bash 5.3 leaves it: ^C goes where the cursor is,
// unless an inputrc file turns echo-control-characters off, and the next
// prompt starts below the line. ReadLine returns ErrInterrupted, and the
// history does not keep the line (D122).
//
// Deprecated: rline keeps the line by default, and this option has no
// effect.
func WithKeepInterrupted(bool) Option {
	return option("WithKeepInterrupted", func(*config) {})
}

// WithManualInterruptNewline leaves the newline after a line that Ctrl-C
// gave up to the program. The program owns that newline: after ReadLine
// returns ErrInterrupted, the program must write it, or the next prompt
// goes on the same row. A shell can then write the output of its SIGINT
// trap before the newline, as bash does.
//
// ReadLine writes what bash writes before the trap runs. That is ^C, unless
// an inputrc file turns echo-control-characters off. When the line goes on
// below the cursor, the cursor then goes to the left edge of the last row
// of the line. Then, when bracketed paste mode was on, ReadLine writes the
// sequence that turns the mode off, which ends with a carriage return, so
// the cursor is at the left edge of the row. On a terminal without
// bracketed paste, such as a dumb terminal, nothing more follows, and the
// cursor stays after ^C when the line ends on its row, as in bash.
//
// Without this option, ReadLine writes the newline itself, as before
// (D121).
func WithManualInterruptNewline(manualInterruptNewline bool) Option {
	return option("WithManualInterruptNewline", func(c *config) { c.manualInterruptNewline = manualInterruptNewline })
}

// WithHandledSignals says which signals the program handles for itself, so
// that rline does not catch them (D170). A shell with traps is such a program.
//
// Without it, rline catches SIGHUP, SIGINT, SIGQUIT, SIGTERM, SIGTSTP, SIGTTIN
// and SIGTTOU while it reads a line, and the first four while Password reads.
// It puts the terminal back and sends the signal again, so a program with a
// handler of its own gets the signal twice.
//
// rline calls handled with each of those signals each time that a read
// starts, so the answer can change from one line to the next. rline leaves
// alone a signal for which handled returns true: the program gets it once, a
// signal that the program ignores stays ignored, and the read goes on. handled
// must not call a method of the Session.
//
// rline does not put the terminal back for such a signal. A program that ends
// or stops itself on one must call Close first, or the terminal stays in raw
// mode or without echo.
//
// It does nothing on Windows and with WithTerminal, where rline catches no
// signal.
func WithHandledSignals(handled func(sig os.Signal) bool) Option {
	return option("WithHandledSignals", func(c *config) { c.handledSignals = handled })
}

// WithCompletionMenu binds Tab to rline-menu-complete, which completes as
// isocline does: Tab fills in what the completions share, and then opens a
// numbered menu of them below the line. The arrow keys, Tab and Shift-Tab
// move through the menu, a digit or Enter takes an entry, and Esc closes it.
// An entry taken at the end of the line gets its Suffix, as readline's
// menu-complete puts a space after a word (D133). Without it, Tab completes
// as GNU readline's does. The user's inputrc, read with WithUserInputrc, can
// bind Tab to something else (D51).
func WithCompletionMenu(completionMenu bool) Option {
	return option("WithCompletionMenu", func(c *config) { c.completionMenu = completionMenu })
}

// WithAutoTab keeps completing while there is only one answer. A completion
// that its Suffix ended is not completed again (D133).
func WithAutoTab(autoTab bool) Option {
	return option("WithAutoTab", func(c *config) { c.autoTab = autoTab })
}

// WithHinter shows the hint that hinter gives at the end of the line, in the
// style rline-hint, when no completion hint shows. The hint stays at the end
// of the line while the cursor moves back into it, as fish leaves its
// suggestion (D163). At the end of the line, forward-char and end-of-line, which
// Right, C-f, End and C-e run, take all of the hint, and forward-word, which
// M-f runs, takes one word of it, as in fish. Elsewhere the keys do what
// they do. Hinter says when rline asks for a hint. A nil hinter shows none,
// which is the default. Set takes this option (D157).
//
// WithHints turns the completion hint on and off, and not this one.
func WithHinter(hinter Hinter) Option {
	return settableOption("WithHinter", setHinter, func(c *config) { c.hinter = hinter })
}

// WithHistoryHint shows the rest of the newest entry of the history that
// starts with the line, as fish suggests it. WithHistoryHint(true) is
// WithHinter(HistoryHint), and WithHistoryHint(false) is WithHinter(nil),
// so the last of the two options wins. It is off by default, so that a
// program and what it draws do not change. Set takes this option (D157).
func WithHistoryHint(historyHint bool) Option {
	return settableOption("WithHistoryHint", setHinter, func(c *config) {
		c.hinter = nil
		if historyHint {
			c.hinter = HistoryHint
		}
	})
}

// WithHintDelay waits d before showing a hint. Zero shows it at once.
func WithHintDelay(hintDelay time.Duration) Option {
	return option("WithHintDelay", func(c *config) { c.hintDelay = hintDelay })
}

// WithMatchPairs sets the pairs whose partner is highlighted, written one
// after another such as "()[]{}".
func WithMatchPairs(matchPairs string) Option {
	return option("WithMatchPairs", func(c *config) { c.opts.MatchPairs = matchPairs })
}

// WithAutoPairs sets the pairs that close themselves when typed, which may
// include quotes as the default set does.
func WithAutoPairs(autoPairs string) Option {
	return option("WithAutoPairs", func(c *config) { c.opts.AutoPairs = autoPairs })
}

// WithLogger records everything the session reads from the keyboard and writes to
// the terminal through logger, a log/slog handler, so that a session can be
// read back afterwards by someone who was not watching it (D54).
//
// What is written to the terminal is a record at debug level with the message
// LogWrite, and each byte read from the keyboard is one with the message
// LogRead. Both hold the bytes in the attribute LogBytes. A line that
// ReadLine hands back is a record at info level with the message LogLine and
// the line in the attribute LogText. A line given up is LogInterrupted, and
// the end of the input is LogEndOfInput, both at info level.
//
// What Password reads is never recorded. A record at info level with the
// message LogPassword says that a password was read, and holds nothing of it.
func WithLogger(logger slog.Handler) Option {
	return option("WithLogger", func(c *config) { c.logger = logger })
}

// WithCommand adds a command of the program's own, called name, which an
// inputrc file binds a key to by that name, as readline's rl_add_defun adds
// one (D58). execute-named-command (M-x) runs it by name too. New returns
// ErrCommandExists when readline or rline already has a command called name.
func WithCommand(name string, command Command) Option {
	return option("WithCommand", func(c *config) {
		if c.commands == nil {
			c.commands = make(map[string]Command)
		}
		c.commands[name] = command
	})
}

// New returns a Session.
//
// It returns a Session even when there is no terminal to edit on, such as when
// the input is a pipe. ReadLine then reads a plain line with no editing, which
// is what the C does and what a program reading a script expects.
func New(opts ...Option) (*Prompt, error) {
	// Everything a caller can turn off is on here, so that the options below
	// only ever say what was asked for. The zero value of a bool is false,
	// which would otherwise mean every feature arrives switched off.
	c := &config{
		inFd:             -1,
		stdout:           os.Stdout,
		stderr:           os.Stderr,
		promptMarker:     DefaultPromptMarker,
		cpromptMarker:    DefaultPromptMarker,
		historyLimit:     DefaultHistoryEntries,
		historyFileLimit: fileLimitOfList,
		hintDelay:        DefaultHintDelay,
		color:            true,
		beep:             true,
		multiline:        true,
		multilineIndent:  true,
		braceMatching:    true,
		hints:            true,
		inlineHelp:       true,
		wrapMark:         true,
		appName:          DefaultAppName,
		opts: editor.EditOptions{
			MatchPairs:   DefaultMatchPairs,
			AutoPairs:    DefaultAutoPairs,
			MultilineEOL: DefaultMultilineEOL,
			AutoPair:     true,
		},
	}
	for _, o := range opts {
		if o.apply != nil {
			o.apply(c)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(c.commands)) {
		if hasCommand(name) {
			return nil, fmt.Errorf("adding the command %s: %w", name, ErrCommandExists)
		}
	}

	if c.terminal != nil {
		c.stdout = c.terminal
	}
	in := io.Reader(os.Stdin)
	if c.stdin != nil {
		in = c.stdin
	}
	errOut := c.stderr
	if errOut == nil {
		errOut = os.Stderr
	}
	if c.terminal != nil && sameWriter(errOut, c.terminal) {
		// The errors go to the Terminal, so they get a carriage return in
		// front of each newline too (D152).
		errOut = crlfWriter{w: errOut}
	}
	r := &Session{plain: bufio.NewReader(in), stderr: errOut}
	if f, ok := c.stdout.(*os.File); ok {
		r.out = f
	}

	// A missing keyboard is a mode rather than a failure: a program whose
	// input is a pipe or a file still wants its lines, and gets them without
	// editing. The terminal is built either way, because the output is still
	// worth writing even when there is nothing to edit on. Losing it was the
	// bug this shape fixes.
	var t *keyDecoder
	var ttyErr error
	if c.terminal != nil {
		t = newHostDecoder(c.terminal)
	} else {
		t, ttyErr = openDecoder(c.inFd)
	}
	isUTF8 := true
	if ttyErr == nil {
		isUTF8 = t.isUTF8
		t.setHandledSignals(c.handledSignals)
	}
	// The log sits between the session and the terminal. The size and the
	// question of whether the output is a terminal are still asked of the real
	// output, not of the log.
	var sl *sessionLog
	out := c.stdout
	if c.terminal != nil {
		// A terminal of Unix writes a carriage return in front of each
		// newline of the output, and rline does that for a Terminal (D152).
		out = crlfWriter{w: c.terminal}
	}
	if c.logger != nil {
		// The log records what rline writes, as it does on a real
		// terminal, before the carriage returns of a Terminal.
		sl = &sessionLog{l: slog.New(c.logger)}
		out = logWriter{w: out, logger: sl}
		if ttyErr == nil {
			t.src = logReader{src: t.src, logger: sl}
		}
	}
	// How rline edits follows TERM, as in bash, unless the program gave
	// the terminal (D119).
	kind := termEdit
	if c.terminal == nil {
		kind = termKindOf(runtime.GOOS)
	}
	r.canEdit = ttyErr == nil && kind != termNoEdit
	sz := outputSizer(c.stdout)
	if c.terminal != nil {
		sz = hostSizer{t: c.terminal}
	}
	tm := newTerm(out, termOptions{
		// Color goes off when the output is not a terminal, so that a program
		// whose output is redirected writes plain text rather than escape
		// sequences into a file. The C makes the same check.
		Color:  c.color && writesToTerminal(c.stdout),
		Beep:   c.beep,
		IsUTF8: isUTF8,
		Sizer:  sz,
		// A pipe or a file gets the program's bytes unchanged (D57).
		PassThrough: !writesToTerminal(c.stdout),
		Quiet:       !r.canEdit || kind == termDumb,
	})
	// The bell goes where the program's errors go, as readline writes it to
	// standard error (D153).
	tm.stderr = errOut
	if c.terminal != nil && tm.color {
		// The host says which colors it shows, and not $COLORTERM (D79).
		tm.palette = hostPalette(c.terminal)
	}
	bb := newBBCode(tm)
	for _, s := range defaultStyles {
		bb.styleDef(s[0], s[1])
	}
	h := &history{}
	h.configure(c)
	// A history that cannot be read is not a reason to refuse to run: the
	// file may not exist yet, or may belong to someone else, and a program
	// that cannot prompt because of it is worse than one with no history.
	// HistoryErr is how a caller that wants to know asks (D67).
	_ = h.loadFrom(c.historyFile, c.historyLimit)
	cs := &completions{}
	if c.completer != nil {
		cs.setCompleter(c.completer, nil)
	}
	r.env = &env{
		term:            tm,
		keys:            t,
		bb:              bb,
		history:         h,
		completions:     cs,
		promptMarker:    c.promptMarker,
		cpromptMarker:   c.cpromptMarker,
		highlighter:     c.highlighter,
		cont:            c.cont,
		rowPrompt:       c.rowPrompt,
		opts:            c.opts,
		multilineIndent: c.multilineIndent,
		braceMatching:   c.braceMatching,
		hints:           c.hints,
		inlineHelp:      c.inlineHelp,
		multiline:       c.multiline,
		completeAutoTab: c.autoTab,
		completionMenu:  c.completionMenu,

		manualInterruptNewline: c.manualInterruptNewline,
		manualHistory:          c.manualHistory,
		noWrapMark:             !c.wrapMark,
		noReflow:               !hostReflows(c.terminal),
		sumCodePoints:          hostSumsCodePoints(c.terminal),
		commands:               c.commands,
		appName:                c.appName,
		beep:                   c.beep,
		completePreview:        true,
		hintDelay:              c.hintDelay,
		hinter:                 c.hinter,
	}
	r.env.viMode = c.viMode
	// A Windows console draws escape sequences as text until it is told to
	// read them. rline tells it here, and not only when it reads a line,
	// because a program writes markup before the first read and between
	// reads. A console that refuses is reported by the first read.
	if f, ok := c.stdout.(*os.File); ok && c.terminal == nil {
		r.env.output = newOutputMode(f)
		_ = r.env.output.ensure()
	}
	if writesToTerminal(c.stdout) && c.terminal == nil {
		tm.ti = loadTerminfo(os.Getenv("TERM"))
		r.env.termVars = terminfoVarsOf(tm.ti)
	}
	if ttyErr == nil {
		tm.baud = t.baud
	}
	if r.canEdit && kind == termDumb {
		// Before the inputrc file, so that the keymaps it builds are those
		// of a dumb terminal.
		r.env.setDumb()
	}
	if c.userInputrc || c.inputrcFile != "" || len(c.inputrcLines) > 0 {
		r.env.readInputrc(c)
	}
	r.logger = sl
	return &Prompt{Session: r, markup: &MarkupWriter{env: r.env}}, nil //nolint:nilerr // a missing keyboard is a mode, not a failure
}

// writesToTerminal reports whether w is a terminal. Anything that is not a
// file is taken to be one, since a caller that passes its own writer has said
// where the output goes and is not redirecting it by accident.
//
// This asks fileIsTerminal rather than isTerminal, because the two questions are
// not the same one. isTerminal asks whether there is a keyboard, and on Windows
// it answers about the standard input whatever it is handed, since a console
// is reached there by handle rather than by descriptor. Asking it about the
// output gave the right answer on Unix and the wrong one on Windows, where a
// program with its output redirected wrote escape sequences into the file.
func writesToTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return true
	}
	return fileIsTerminal(f)
}

// outputSizer returns something that can report the size of the terminal
// being written to, or nil when the output is not a file at all.
func outputSizer(w io.Writer) sizer {
	f, ok := w.(*os.File)
	if !ok {
		return nil
	}
	return fileSizer{f: f}
}

// ReadLine reads one line.
//
// The prompt is drawn in front of the line, followed by the marker of
// WithPrompt. In the prompt and the markers, what is between the bytes 1 and 2
// is written but takes no width, as readline counts what bash marks with \[
// and \] in PS1, and the two bytes are not written. When the prompt has
// newlines, the lines before the last one are written once, and only the last
// line shares a row with the input. See D71 in docs/PLAN.md.
//
// The line holds the bytes that were typed. When the locale is not UTF-8,
// as in Latin-1 or C, each byte is one character, and the line can hold
// bytes that are not UTF-8 (D111). In the C and POSIX locales, and in no
// locale at all, a byte above 0x7f that is typed is a key with Meta, as in
// readline, unless an inputrc file turns convert-meta off (D112).
//
// It returns io.EOF when the user ended the input, which is Ctrl-D on an empty
// line, and which is what the C answers with a null pointer. Where readline
// leaves the cursor then, so does rline: below the line when bracketed paste
// mode was on, and on the line when it was off, so that a shell can write
// "exit" after the prompt (D74, D78).
//
// It returns ErrInterrupted when the user abandoned the line with Ctrl-C.
// This is a deliberate departure: the C clears the line and hands back an
// empty string, so a caller cannot tell an abandoned line from Enter on an
// empty one, and a shell has to. See D13 in docs/PLAN.md. Ctrl-G is
// readline's abort: it rings the bell, and the line goes on (D45).
func (s *Session) ReadLine(prompt string) (string, error) {
	if s.closed {
		return "", ErrClosed
	}
	if !s.canEdit {
		return s.readPlain(prompt)
	}
	line, ok, err := s.env.readLine(prompt)
	if err != nil {
		if errors.Is(err, ErrInterrupted) {
			s.logger.note(LogInterrupted)
		}
		return "", err
	}
	if !ok {
		s.logger.note(LogEndOfInput)
		return "", io.EOF
	}
	s.logger.note(LogLine, slog.String(LogText, line))
	return line, nil
}

// A Binding is a key sequence of a keymap and what it runs, as bash's bind -p
// and bind -s print them (D76).
type Binding struct {
	// Keys is the key sequence as readline prints it, which is how an inputrc
	// file writes it, such as \C-a or \e[A.
	Keys string

	// Command is the command that the keys run. It is empty for a macro.
	Command string

	// Macro is the text of a macro, as readline prints it. It is empty for a
	// command.
	Macro string
}

// Bind binds the key sequence seq in keymap to the command called name, as a
// line of an inputrc file or bash's bind does (D76).
//
// seq is written as an inputrc file writes it between double quotes, such as
// \C-a or \e[A. A name in double quotes is a macro, whose text runs as
// though it were typed, such as "\C-e;". keymap is one that an inputrc file
// names, such as emacs, emacs-meta, vi-insert or vi-command, and an empty
// keymap is the one of the editing mode. The binding takes effect at once.
//
// It returns ErrUnknownCommand for a name that no command has,
// ErrUnknownKeymap for a keymap that readline does not have, and
// ErrInvalidSequence for a sequence or a macro with a byte that stands for no
// key.
func (s *Session) Bind(keymap, seq, name string) error {
	if s.closed || s.env == nil {
		return ErrClosed
	}
	return s.env.bind(keymap, seq, name)
}

// Unbind takes away what the key sequence seq in keymap runs, as bash's bind
// -r does, so that the keys ring the bell as an unbound key does. seq and
// keymap are written as Bind takes them (D76).
func (s *Session) Unbind(keymap, seq string) error {
	if s.closed || s.env == nil {
		return ErrClosed
	}
	return s.env.unbind(keymap, seq)
}

// Bindings returns every key sequence that keymap binds and what it runs,
// sorted as readline sorts them. keymap is written as Bind takes it. Under
// emacs-meta and emacs-ctlx, the sequences are those after Esc and after
// Ctrl-X (D76).
func (s *Session) Bindings(keymap string) ([]Binding, error) {
	if s.closed || s.env == nil {
		return nil, ErrClosed
	}
	return s.env.bindings(keymap)
}

// AddCommand adds a command of the program's own after New, as WithCommand
// adds one before it, so that Bind can bind a key to it. This is bash's bind
// -x: the command reads and changes the line through the Line it is given.
// Adding a command of the program's under a name it already used replaces
// it. It returns ErrCommandExists when readline or rline has a command
// called name (D76).
func (s *Session) AddCommand(name string, command Command) error {
	if s.closed || s.env == nil {
		return ErrClosed
	}
	if hasCommand(name) {
		return fmt.Errorf("adding the command %s: %w", name, ErrCommandExists)
	}
	if s.env.commands == nil {
		s.env.commands = make(map[string]Command)
	}
	s.env.commands[name] = command
	return nil
}

// SetVariable sets a variable of readline, as the line "set name value" of an
// inputrc file sets it, so that on and off, and numbers, are read as readline
// reads them. editing-mode switches between emacs and vi, as bash's set -o
// vi does. A variable takes effect from the next ReadLine.
//
// It returns ErrUnknownVariable for a name that readline has no variable for,
// and ErrInvalidValue for a value with a line break (D76).
func (s *Session) SetVariable(name, value string) error {
	if s.closed || s.env == nil {
		return ErrClosed
	}
	return s.env.setVariable(name, value)
}

// ParseAndBind reads one line of an inputrc file and applies it, as
// readline's rl_parse_and_bind does and as bash's bind does with a line such
// as `"\C-a": end-of-line` or "set bell-style none" (D77). A binding goes to
// the keymap of the editing mode, unless the line names one.
//
// Nothing of the line applies when any of it is at fault. It returns
// ErrUnknownCommand, ErrUnknownVariable or ErrInvalidSequence as Bind and
// SetVariable do, ErrInvalidValue for a line with a line break, and the
// error of the parser for a line that is not one of an inputrc file, such as
// one that names a keymap readline does not have.
func (s *Session) ParseAndBind(line string) error {
	if s.closed || s.env == nil {
		return ErrClosed
	}
	return s.env.parseAndBind(line)
}

// Variables returns every variable of readline with its value now, as bash's
// bind -v prints them: on or off, a number, or the text (D76).
func (s *Session) Variables() map[string]string {
	if s.env == nil {
		return nil
	}
	vars := s.env.allVars()
	out := make(map[string]string, len(vars))
	for name, v := range vars {
		out[name] = varString(v)
	}
	return out
}

// ReadInputrc reads the inputrc file called name over the bindings and the
// variables in place, as bash's bind -f does. What the file holds that rline
// does not support goes into Notices. A file that cannot be read is the
// error. A line that cannot be parsed is in the error too, and the rest of the
// file still counts, as readline reads on past it (D76).
func (s *Session) ReadInputrc(name string) error {
	if s.closed || s.env == nil {
		return ErrClosed
	}
	return s.env.readInputrcFile(name)
}

// RunAtPrompt runs fn at the prompt, as bash runs a trap while readline
// waits for a key (D87, D93). It is safe to call from any goroutine, as from
// a signal handler.
//
// While ReadLine waits for a key, it wakes, takes the line off the screen,
// and calls fn on its own goroutine, with w writing where the line was. It
// then draws the last line of the prompt and the line again below what fn
// wrote, with the text and the cursor as they were. When no line is being
// read, fn runs when ReadLine next starts, before the prompt is drawn. A
// terminal that cannot be woken, which is none of those rline knows, runs fn
// after the next key.
//
// When fn returns an error, the line is given up and ReadLine returns that
// error, with the terminal put back, as a trap that calls exit ends bash's
// line. What else RunAtPrompt asked for waits for the next line (D94).
func (s *Session) RunAtPrompt(fn func(w io.Writer) error) {
	if fn == nil || s.env == nil {
		return
	}
	s.env.queueAtPrompt(fn)
}

// ReadLineWith reads one line, as ReadLine does, and starts the line with
// text, with the cursor at its end, as bash's read -e -i does. The text goes
// in as one change, so an undo takes it back out. When there is no terminal
// to edit on, the text is not used, as bash leaves it unused (D73).
func (s *Session) ReadLineWith(prompt, text string) (string, error) {
	if s.env != nil && s.canEdit && text != "" {
		s.env.initial, s.env.hasInitial = text, true
		defer func() { s.env.initial, s.env.hasInitial = "", false }()
	}
	return s.ReadLine(prompt)
}

// readPlain reads a line with no editing, for when there is no terminal to
// edit on.
//
// The prompt is written only when there is a keyboard, which means the user is
// typing at a terminal that cannot be edited on. When the input is a pipe
// there is nobody to prompt and the prompt would only dirty the output, so it
// is left out. That is what the C does as well.
func (s *Session) readPlain(prompt string) (string, error) {
	if s.env != nil {
		if err := s.env.runQueued(); err != nil {
			s.env.promptErr = nil
			return "", err
		}
	}
	if s.env != nil && s.env.keys != nil {
		s.env.term.write(prompt)
		s.env.term.write(s.env.promptMarker)
		s.env.term.flush()
	}
	line, err := s.plain.ReadString('\n')
	if err != nil && (!errors.Is(err, io.EOF) || line == "") {
		if errors.Is(err, io.EOF) {
			return "", io.EOF
		}
		return "", fmt.Errorf("reading a line: %w", err)
	}
	return trimNewline(line), nil
}

// trimNewline drops the line ending that ReadString keeps.
func trimNewline(s string) string {
	s = trimSuffix(s, "\n")
	return trimSuffix(s, "\r")
}

// trimSuffix drops suffix from s when it is there.
func trimSuffix(s, suffix string) string {
	if len(s) >= len(suffix) && s[len(s)-len(suffix):] == suffix {
		return s[:len(s)-len(suffix)]
	}
	return s
}

// Close puts the terminal back as it was. A Session cannot be used afterwards.
func (s *Session) Close() error {
	if s.closed {
		return nil
	}
	s.closed = true
	if s.env == nil {
		return nil
	}
	s.env.term.restore()
	// After the last write, so that the console reads what restore wrote.
	s.env.output.restore()
	if s.env.keys == nil {
		return nil
	}
	if err := s.env.keys.close(); err != nil {
		return fmt.Errorf("closing the terminal: %w", err)
	}
	return nil
}

// SetCompleter changes the function that offers completions.
//
// A program whose completions depend on something that changes while it runs
// sets a new completer rather than building a new reader: usql replaces its
// completer when the connection changes, so that the words offered come from
// the database that is actually open. A nil completer offers nothing.
func (s *Session) SetCompleter(completer Completer) {
	if s.env == nil || s.env.completions == nil {
		return
	}
	s.env.completions.setCompleter(completer, nil)
}

// SetPrompt changes the marker written after the prompt text, and the one used
// for the lines after the first.
//
// A program that reads a statement over several calls changes the marker
// between them, so that the first line is asked for differently from the ones
// that carry on. An empty continuation repeats the first.
func (s *Session) SetPrompt(marker, continuation string) {
	if s.env == nil {
		return
	}
	if continuation == "" {
		continuation = marker
	}
	s.env.promptMarker = marker
	s.env.cpromptMarker = continuation
}

// Write writes plain text to the terminal, with no markup in it.
//
// This is what to use for anything that came from the user or from a file,
// because Print would read a bracket in it as a tag: "a[b]c" printed as markup
// comes out as "ac". A Session is therefore an io.Writer, so fmt.Fprintf works
// on it.
//
// A program with its own output to write should write it here rather than to
// os.Stdout, because the terminal this goes through is the one that knows
// where the prompt is. An adapter that has to offer an io.Writer can return
// the Session itself.
//
// On a terminal, the control bytes that a terminal has no use for are
// dropped, and so is every color sequence when color is off. When the output
// is a pipe or a file, the bytes go out unchanged (D57).
func (s *Session) Write(p []byte) (int, error) {
	if s.env == nil {
		return len(p), nil
	}
	s.env.noteOutput(p)
	s.env.term.writeOutput(p)
	s.env.term.flush()
	return len(p), nil
}

// Stderr returns where the program's errors go.
//
// This is the one stream a program usually wants apart from its output: a
// shell writing its results to a file still wants its errors on the screen.
// WithStderr says where, and standard error is the default.
//
// What is written here keeps its order with respect to what is written
// through the Session, because the terminal is flushed first. Writing to
// os.Stderr directly does not, and the two then interleave however the
// operating system happens to buffer them.
//
// Every public write through a Session flushes already, so today that order
// would hold without the flush. What the flush protects is text the terminal
// is still holding, which is the state the editor is in while it draws, so
// the guarantee holds by construction rather than by coincidence.
//
// There is no matching Stdout, because the Session is the output: hand it
// straight to anything that wants an io.Writer.
func (s *Session) Stderr() io.Writer {
	return errWriter{s: s}
}

// errWriter writes to the error destination, flushing the terminal first so
// that the two streams keep their order.
type errWriter struct{ s *Session }

// Write satisfies io.Writer.
func (w errWriter) Write(p []byte) (int, error) {
	if w.s == nil || w.s.stderr == nil {
		return len(p), nil
	}
	if w.s.env != nil && w.s.env.term != nil {
		w.s.env.term.flush()
		// The errors share the screen with the prompt when they go to a
		// terminal, as "\warn -n" in usql does.
		if writesToTerminal(w.s.stderr) {
			w.s.env.noteOutput(p)
		}
	}
	n, err := w.s.stderr.Write(p)
	if err != nil {
		return n, fmt.Errorf("writing to the error stream: %w", err)
	}
	return n, nil
}

// WriteString writes plain text without making a byte slice of it first,
// which is what io.StringWriter asks for and what the markup writer beside
// this one already does.
func (s *Session) WriteString(text string) (int, error) {
	if s.env == nil {
		return len(text), nil
	}
	s.env.noteOutput([]byte(text))
	s.env.term.writeOutput([]byte(text))
	s.env.term.flush()
	return len(text), nil
}

// MarkupWriter writes markup to a terminal, such as "[red]text[/red]".
//
// A Session writes plain text, because most of what a program writes came from
// a user or a file and a bracket in it is not a tag. This is the other half:
// everything written here is read as markup.
//
// A MarkupWriter with nowhere to write throws away what it is given rather than
// failing, which is what a program with no terminal gets. So a MarkupWriter is
// never nil and never has to be checked before it is used.
type MarkupWriter struct {
	// env holds the terminal and the styles. It is nil when there is
	// nowhere to write.
	env *env
}

// Write satisfies io.Writer, reading what is written as markup.
//
// Use fmt to do the formatting:
//
//	fmt.Fprintf(p.Markup(), "[rline-error]%s[/]\n", msg)
func (w *MarkupWriter) Write(p []byte) (int, error) {
	if w == nil || w.env == nil {
		return len(p), nil
	}
	w.writeMarkup(string(p))
	return len(p), nil
}

// WriteString writes markup without making a byte slice of it first.
func (w *MarkupWriter) WriteString(s string) (int, error) {
	if w == nil || w.env == nil {
		return len(s), nil
	}
	w.writeMarkup(s)
	return len(s), nil
}

// writeMarkup draws s, keeping a newline at the end of it out of whatever
// attributes the markup left open.
//
// The split is not tidiness. The drawing writes each run of text with the
// attributes that run carries and resets only once the text is done, so a
// newline inside the last run goes out while those attributes are still set.
// With a background colour left open that fills the rest of the row, which
// is the colour bleed a terminal shows at the end of a line. Println used to
// hand the text and the newline over separately, so the reset came first;
// fmt.Fprintln cannot, because it appends the newline to the string. So it
// is taken off again here.
//
// Only a newline at the end is moved. One in the middle of the string was
// written inside the run before this as well, and matching what was there is
// the point.
func (w *MarkupWriter) writeMarkup(s string) {
	var shown text.Buffer
	w.env.bb.appendTo(s, &shown, nil)
	w.env.noteOutput(shown.Bytes())
	if after, ok := strings.CutSuffix(s, "\n"); ok {
		w.env.bb.println(after)
	} else {
		w.env.bb.print(s)
	}
	w.env.term.flush()
}

// Prompt is a Session and the markup writer that goes with it.
//
// The reading methods are promoted, so a Prompt is used like a Session:
// ReadLine, Password and Close all work on it directly. Markup is reached
// through Markup, and a program that wants none simply never calls it.
//
// A Prompt is an io.Writer as well, through the Session it holds, and writes
// plain text that way. That is deliberate: fmt.Fprintln(p, s) writes what a
// program has to say through the terminal that knows where the prompt is,
// without reading a bracket in it as a tag.
//
// While a program reads lines with a Prompt, it must write all its output
// through the Prompt or its Session, and not straight to os.Stdout. rline
// counts the columns of the output that goes through it, so that the next
// prompt starts where that output stopped. Output written straight to
// os.Stdout is not counted, because neither rline nor GNU readline can see
// it, and the next draw of the prompt can write over it.
type Prompt struct {
	*Session

	// markup writes styled output, and is never nil.
	markup *MarkupWriter
}

// Markup returns the writer that reads what is written to it as markup.
//
// It is never nil. When there is no terminal, or when colour is off, what is
// written to it is thrown away or written plainly, so a caller never has to
// ask whether markup is on before using it.
func (p *Prompt) Markup() *MarkupWriter {
	if p == nil || p.markup == nil {
		return &MarkupWriter{}
	}
	return p.markup
}

// DefineStyle gives a name to a set of attributes, so that markup can use it.
// The spec is written the way the inside of a tag is, such as "bold color=red".
func (s *Session) DefineStyle(name, spec string) {
	if s.env == nil {
		return
	}
	s.env.bb.styleDef(name, spec)
}

// SetHighlighter changes the function that marks up the line. The first
// call of the new highlighter gets no Edit from LineStyle.Edit (D128).
//
// A nil highlighter draws the line plainly.
func (s *Session) SetHighlighter(h Highlighter) {
	if s.env == nil {
		return
	}
	s.env.highlighter = h
	s.env.highlighted = highlighted{}
}

// Set changes settings of the Session after New, with the options that New
// takes (D141). Each option has the effect that it has in New. Set takes
// these options:
//
//   - WithHistoryFile, WithHistoryLimit, WithHistory, WithHistoryFileLimit,
//     WithHistoryControl, WithHistoryFilter, WithHistoryDuplicates,
//     WithManualHistory and WithHistoryFileMode, which change the history.
//   - WithPrompt, which does what SetPrompt does.
//   - WithCompleter, which does what SetCompleter does.
//   - WithHighlighter, which does what SetHighlighter does.
//   - WithHinter and WithHistoryHint, which change the hint at the end of
//     the line from the next key that is typed (D157).
//
// A lower history limit drops the oldest entries that do not fit, as New
// drops them from a file that holds more, and as bash drops them when
// HISTSIZE goes down. A higher limit does not bring them back. When the
// limit was zero, the history reads its file with the new limit, as New
// reads it. WithHistoryFile with the name of the file in place changes
// nothing. With another name, the history drops what it holds and reads
// the new file, as New reads it. SetHistoryFile changes the file and reads
// nothing. HistoryErr says whether a read worked.
//
// The file limit, the control, the filter and the file mode apply from the
// next line that goes in, or from the next write of the file. ReadLine
// appends to the file after each line, and cuts it when it passed its limit,
// and SaveHistory writes it at once. bash cuts the file at once when
// HISTFILESIZE changes, and docs/PORT.md lists this departure. The control
// and the filter do not take out an entry that is in the history already.
//
// Every other option cannot change after New. Set then changes nothing,
// and returns ErrNotSettable, wrapped with the name of each such option.
// Set returns ErrClosed after Close.
//
// Set is not safe to call while ReadLine runs on another goroutine, as no
// method of a Session but RunAtPrompt and Palette is. Call it between two
// reads, or from the function of RunAtPrompt, which runs on the goroutine
// of ReadLine. There, a change to the history applies to the line that is
// read.
func (s *Session) Set(opts ...Option) error {
	if s.closed || s.env == nil {
		return ErrClosed
	}
	// Every option is checked before any applies, so that Set changes all
	// that it is given, or nothing.
	var parts settable
	var refused []string
	for _, o := range opts {
		switch {
		case o.apply == nil:
		case o.part == 0:
			refused = append(refused, o.name)
		default:
			parts |= o.part
		}
	}
	if len(refused) > 0 {
		return fmt.Errorf("changing %s after New: %w", strings.Join(refused, ", "), ErrNotSettable)
	}
	ev := s.env
	c := ev.settings()
	for _, o := range opts {
		if o.apply != nil {
			o.apply(c)
		}
	}
	if parts&setHistory != 0 {
		h := ev.history
		h.configure(c)
		if c.historyFile != h.name {
			_ = h.loadFrom(c.historyFile, c.historyLimit)
		} else {
			h.setLimit(c.historyLimit)
		}
		ev.manualHistory = c.manualHistory
		ev.historyChanged()
	}
	if parts&setPrompt != 0 {
		ev.promptMarker, ev.cpromptMarker = c.promptMarker, c.cpromptMarker
	}
	if parts&setCompleter != 0 {
		ev.completions.setCompleter(c.completer, nil)
	}
	if parts&setHighlighter != 0 {
		ev.highlighter = c.highlighter
		ev.highlighted = highlighted{}
	}
	if parts&setHinter != 0 {
		ev.hinter = c.hinter
	}
	return nil
}

// settings returns a config that holds the settings of the history in ev,
// so that an option that reads a setting, such as WithHistory, reads the one
// in place, and so that Set gives the history back what no option changed
// (D141). The prompt, the completer, the highlighter and the hinter are not
// here, because the one option that changes each sets all of it.
func (ev *env) settings() *config {
	h := ev.history
	c := &config{
		historyFile:         h.name,
		historyFileMode:     h.mode,
		historyLimit:        h.max,
		historyFileLimit:    fileLimitOfList,
		historyDuplicates:   h.allowDuplicates,
		manualHistory:       ev.manualHistory,
		historyControl:      h.control,
		historyFilter:       h.filter,
		historyControlGiven: h.everyLine,
	}
	if h.fileLimited {
		c.historyFileLimit = h.fileMax
	}
	return c
}

// Palette returns the colors that rline writes to the terminal (D140). It
// is what rline found for the terminal in New: from COLORTERM, TERM and the
// variables of some terminals, or from the Terminal of WithTerminal, which
// gives 256 colors when it does not say.
//
// It is ansi.PaletteMono when rline writes no color: with WithColor(false),
// with NO_COLOR set, on a dumb terminal, and when the output is not a
// terminal, such as a pipe or a file. A Session that does not edit, because
// its input is not a terminal, still writes color to a terminal, and so
// gives the palette that it found.
//
// It is ansi.PaletteMono too when TERM or COLORTERM says that the terminal
// has no color, such as xterm-mono or COLORTERM=nocolor. Color stays on
// there, and rline writes bold, italic, underline and reverse, and no
// color. So PaletteMono does not tell the two apart, and a program that
// wants no escape sequences at all when color is off checks for that
// itself, as from WithColor(false) or NO_COLOR (D150).
//
// A program that writes colors of its own, outside the line, can format them
// for the palette with ansi.Format, or a style spec with ansi.SpecSGR, so
// that it writes what rline writes. The palette does not change after New,
// so Palette is safe to call from any goroutine.
func (s *Session) Palette() ansi.Palette {
	if s.env == nil || s.env.term == nil {
		return ansi.PaletteMono
	}
	return s.env.term.colors()
}

// LoadHistory reads the history back from its file, throwing away what is
// held, as history -c and history -r do in bash. An entry that went into the
// history and is not in the file yet goes too.
//
// New does this already. This is for a program that wants what another
// process has appended since, or that has changed the file with
// SetHistoryFile. A Session does not read what other sessions append, as
// bash does not (D159).
//
// It takes no file name, and SaveHistory takes none either: which file the
// history lives in is one setting, not two arguments that could disagree.
//
// A file that is not there yet is not a failure — that is the ordinary state
// of a program on its first run — but a file that cannot be opened or read
// is, and the reason comes back wrapped. The C ignores all of it and reads
// nothing, silently.
func (s *Session) LoadHistory() error {
	if s.env == nil || s.env.history == nil {
		return nil
	}
	defer s.env.historyChanged()
	return s.env.history.loadFrom(s.env.history.name, s.env.history.max)
}

// SetHistoryFile changes the file the history is kept in. It does not read
// the new file; call LoadHistory for that.
func (s *Session) SetHistoryFile(name string) {
	if s.env == nil || s.env.history == nil {
		return
	}
	s.env.history.name = name
	// What the history knew of the old file says nothing of the new one.
	s.env.history.fileInfo = nil
}

// History returns the entries, newest first.
//
// The slice is a fresh one each time and is the caller's to keep or change;
// changing it does not change the history.
//
// A program that wants to show the history, search it its own way, or write
// it somewhere else needs to be able to read it, and adding, saving and
// clearing were the only ways to touch it.
func (s *Session) History() []string {
	if s.env == nil || s.env.history == nil {
		return nil
	}
	return s.env.history.all()
}

// AddHistory adds an entry to the history. WithHistoryControl and
// WithHistoryFilter can leave it out, as bash leaves out a line of
// history -s (D99).
//
// Called from the function of RunAtPrompt while a line is read, it adds the
// entry before that line, as bash adds what history -s gives from a trap at
// its prompt. Up then finds the entry, and the line goes in after it.
func (s *Session) AddHistory(entry string) {
	if s.env == nil {
		return
	}
	if s.env.history.add(entry) {
		s.env.historyChanged()
	}
}

// RemoveLastHistory forgets the most recent entry.
//
// ReadLine adds every line it returns, unless WithManualHistory is on, so this
// is how a caller says that one should not have been kept: a command that leaves the program, or a line
// that turned out to hold a secret. The C offers the same thing as
// ic_history_remove_last, and the port had it inside and never exposed it,
// which the example noticed by remembering every \q anyone ever typed.
//
// It removes whatever is newest, so call it before reading another line.
//
// It changes the list rather than the file. ReadLine appends to the file
// after every line it returns, so by the time a caller decides a line was
// not worth keeping, the file already holds it. Call SaveHistory afterwards
// to write the shorter list over the file, which is what the example does
// before it leaves. That also takes away what other sessions appended since
// the file was read, as history -w does in bash. A program that does not
// want a line in the history reads it with WithManualHistory, and adds
// nothing (D159).
func (s *Session) RemoveLastHistory() {
	if s.env == nil || s.env.history == nil {
		return
	}
	s.env.history.removeLast()
	s.env.historyChanged()
}

// ClearHistory empties the history. It leaves the file as it is, as
// history -c does in bash. SaveHistory then writes an empty file.
func (s *Session) ClearHistory() {
	if s.env == nil {
		return
	}
	s.env.history.clear()
	s.env.historyChanged()
}

// SaveHistory writes the history over the file it was given, if it was given
// one, as history -w does in bash: the newest entries, up to the limit of
// WithHistoryFileLimit. It takes away the lines that other sessions
// appended to the file. It takes the lock of the file first, and when
// another session holds it for longer than about a second, it writes
// nothing and returns an error that wraps ErrHistoryLocked (D159).
//
// ReadLine does not call it: it appends each line to the file, as
// history -a does.
func (s *Session) SaveHistory() error {
	if s.env == nil {
		return nil
	}
	if err := s.env.history.save(); err != nil {
		return fmt.Errorf("saving the history: %w", err)
	}
	return nil
}

// HistoryErr returns what went wrong the last time the history file was read
// or written, or nil when that worked (D67).
//
// New reads the file, and ReadLine appends to it after every line, and
// neither can return an error for it: New still returns a Session that can read lines,
// and ReadLine still has a line to return. A program asks here, after New and
// after each line, and tells the user that the history is not being saved.
// LoadHistory and SaveHistory return the same error.
func (s *Session) HistoryErr() error {
	if s.env == nil || s.env.history == nil {
		return nil
	}
	return s.env.history.err
}

// Notices returns what rline does not support in the inputrc file that the
// Session read: a variable of readline that it does not support, or a command
// it does not have. Each one says which.
//
// Each line of the inputrc file, of a file that it includes, or of
// WithInputrcLines, that cannot be parsed is a notice too, in the order of
// the lines. It has the form and the words in which readline reports such a
// line, without the "readline: " in front: the file, "line" and the number,
// and what is wrong, such as "/home/me/.inputrc: line 3: editing-mode: could
// not set value to `nothing'" (D104, D108). A variable that readline does not
// have is such a line. A fault in the lines of WithInputrcLines names them in
// the place of the file. A file that cannot be read is one notice. An
// $include of a file that cannot be read gives none, as in readline (D109).
func (s *Session) Notices() []string {
	if s.env == nil {
		return nil
	}
	return slices.Clone(s.env.notices)
}

// Interactive reports whether there is a terminal to edit on. When there is
// not, ReadLine reads a plain line.
func (s *Session) Interactive() bool {
	return s.canEdit
}

// PushInput gives the Session input that something else read from the
// terminal before the Session could, such as the keys that a user typed while
// a program waited for the terminal to answer a query (D70). The next read,
// by ReadLine or by Password, takes the bytes before anything from the
// terminal, as though they came from it, so that an escape sequence or a
// bracketed paste in them is read as it would be. A second call adds its
// bytes after those of the first. The bytes are copied.
//
// When there is no terminal to edit on, ReadLine reads plain lines, and reads
// the bytes first there too. What PushInput gives does not reach the log of
// WithLogger, because the Session did not read it.
func (s *Session) PushInput(input []byte) {
	if s.closed || len(input) == 0 {
		return
	}
	if s.canEdit && s.env != nil && s.env.keys != nil {
		s.env.keys.input = append(s.env.keys.input, input...)
		return
	}
	if s.plain != nil {
		s.plain = bufio.NewReader(io.MultiReader(bytes.NewReader(slices.Clone(input)), s.plain))
	}
}

// Release gives the terminal to fn, and takes it back when fn returns. It is
// for a program that runs another program on the terminal between two
// reads, such as a pager, an editor or a shell.
//
// Release writes out what the Session still holds, and then calls fn with the
// file that the Session writes to: os.Stdout, or the file given to
// WithStdout. fn hands that file to the other program as its output. The
// terminal is in its own mode between reads, so the other program gets it as
// the shell would give it. On a Windows console, fn also gets the output in
// the mode that it had before the Session turned on escape sequences. A file that is not a terminal is handed over all
// the same, and the program that called Release decides what to do with it.
// What the other program writes does not reach the log of WithLogger.
//
// While fn runs, the keys that raise a signal belong to the other program.
// The terminal sends Ctrl-C to every process in the foreground, the program
// that called Release among them, and Release keeps the signal from ending
// that program. A handler that the program set up for the signal still gets
// it. Ctrl-Z still stops both programs, so that the shell can take the
// terminal back.
//
// After fn returns, the Session reads the size of the terminal again, because
// the other program can have changed the screen.
//
// Release returns what fn returns. It returns ErrNotAFile without calling fn
// when the Session writes to something that is not a file, and ErrClosed when
// the Session is closed. Do not call it while a line is being read, such as
// from a Completer.
func (s *Session) Release(fn func(tty *os.File) error) error {
	switch {
	case s.closed:
		return ErrClosed
	case s.out == nil:
		return ErrNotAFile
	}
	// Every public write flushes already, so between reads nothing is
	// waiting. The flush makes that hold here by construction, as it does
	// for Stderr.
	s.env.term.flush()
	// A channel that nothing reads, so that a signal sent to it is dropped.
	// Being notified at all is what keeps the default action, which ends
	// the program, from happening.
	ignore := make(chan os.Signal, 1)
	signal.Notify(ignore, childSignals...)
	defer signal.Stop(ignore)
	// The child gets the console with the mode that it had before rline,
	// as it gets the keyboard.
	s.env.output.restore()
	err := fn(s.out)
	// A console that refuses the flag now is reported by the next read.
	_ = s.env.output.ensure()
	s.env.term.updateDim()
	return err
}

// Size returns the width and the height of the terminal that the Session
// writes to, in characters. It reads them again on each call, so it gives the
// size after the window was last changed.
//
// Size returns zero for both when the output is not a terminal, such as when
// it goes to a pipe, a file or a buffer.
func (s *Session) Size() (cols, rows int) {
	if s.closed || s.env == nil || s.env.term.sz == nil {
		return 0, 0
	}
	cols, rows, ok := s.env.term.sz.size()
	if !ok || cols <= 0 || rows <= 0 {
		return 0, 0
	}
	return cols, rows
}

// --------------------------------------------------------------------------
// logging.go

// Recording a session.
//
// A log holds every byte the reader wrote to the terminal and every byte it
// read from the keyboard, in a form that can be read by eye and turned back
// into the original bytes. It is what lets a session be reconstructed
// afterwards by someone who was not watching it.

// The messages and the attributes of the records that WithLogger gives its
// handler (D54).
const (
	// LogWrite is the message of a record of what was written to the
	// terminal, at debug level.
	LogWrite = "write"

	// LogRead is the message of a record of a byte read from the keyboard,
	// at debug level.
	LogRead = "read"

	// LogLine is the message of a record of a line that ReadLine handed
	// back, at info level.
	LogLine = "line"

	// LogInterrupted is the message of a record of a line given up with
	// Ctrl-C, at info level.
	LogInterrupted = "interrupted"

	// LogEndOfInput is the message of a record of the end of the input, at
	// info level.
	LogEndOfInput = "end of input"

	// LogPassword is the message of a record that says Password read a
	// password, at info level. It holds nothing of the password.
	LogPassword = "password"

	// LogBytes is the attribute that holds the bytes of a LogWrite or a
	// LogRead record, as a string.
	LogBytes = "bytes"

	// LogText is the attribute that holds the line of a LogLine record.
	LogText = "text"
)

// sessionLog records what a reader read and wrote.
//
// A slog handler is safe for use from more than one goroutine, so the reading
// and the writing can record at the same time.
type sessionLog struct {
	l *slog.Logger

	// hidden stops the records of what is read while Password reads, so that
	// a password does not reach the log on a terminal that has no no-echo
	// mode, which is Windows (backlog 5).
	hidden atomic.Bool
}

// record logs bytes that were written or read, at debug level.
func (l *sessionLog) record(msg string, b []byte) {
	if l == nil || len(b) == 0 {
		return
	}
	if msg == LogRead && l.hidden.Load() {
		return
	}
	l.l.LogAttrs(context.Background(), slog.LevelDebug, msg, slog.String(LogBytes, string(b)))
}

// note logs an event of the session, such as a finished line, at info level.
func (l *sessionLog) note(msg string, attrs ...slog.Attr) {
	if l == nil {
		return
	}
	l.l.LogAttrs(context.Background(), slog.LevelInfo, msg, attrs...)
}

// hide stops or starts again the records of what is read.
func (l *sessionLog) hide(hidden bool) {
	if l == nil {
		return
	}
	l.hidden.Store(hidden)
}

// logWriter writes to a terminal and records what it wrote.
type logWriter struct {
	w      io.Writer
	logger *sessionLog
}

// Write satisfies io.Writer.
func (t logWriter) Write(p []byte) (int, error) {
	t.logger.record(LogWrite, p)
	n, err := t.w.Write(p)
	if err != nil {
		return n, fmt.Errorf("writing to the terminal: %w", err)
	}
	return n, nil
}

// logReader reads keys from a terminal and records what it read.
type logReader struct {
	src    byteReader
	logger *sessionLog
}

// inputEnded satisfies ender, for the reader that the log wraps.
func (t logReader) inputEnded() bool {
	e, ok := t.src.(ender)
	return ok && e.inputEnded()
}

// readByte satisfies byteReader.
func (t logReader) readByte(timeout time.Duration) (byte, bool) {
	c, ok := t.src.readByte(timeout)
	if ok {
		t.logger.record(LogRead, []byte{c})
	}
	return c, ok
}

// --------------------------------------------------------------------------
// password.go

// Reading something that must not be shown.
//
// isocline has nothing of this kind, so this is not a port. It is here because
// a program that asks for a password needs the terminal turned down in a way
// only the terminal layer can arrange.

// Password reads a line without showing it and without recording it.
//
// Nothing is echoed, nothing is added to the history, and no completion,
// hinting or highlighting runs. Backspace deletes the last character and
// Ctrl-U clears what has been typed. Enter finishes.
//
// It answers io.EOF when the user ends the input with Ctrl-D on an empty line,
// and ErrInterrupted when the user presses Ctrl-C, which a caller usually
// treats as "do not ask again" rather than as a failure. The terminal is as it
// was before in each case. While the password is read, no key raises a signal,
// so Ctrl-Z does not stop the program (D168).
//
// When there is no terminal to read from, the line is read plainly from the
// input, which is what a program driven by a script needs. Nothing is hidden
// in that case, because there is no terminal to hide it from, and a caller
// that must not read a password from a pipe should check Interactive first.
func (s *Session) Password(prompt string) (string, error) {
	line, err := s.password(prompt)
	if err == nil {
		s.logger.note(LogPassword)
	}
	return line, err
}

// password is Password, without the record in the log.
func (s *Session) password(prompt string) (string, error) {
	switch {
	case s.closed:
		return "", ErrClosed
	case !s.canEdit:
		return s.readPlainPassword(prompt)
	}
	s.env.term.write(prompt)
	s.env.term.flush()
	// Echo off with canonical mode left on, where the terminal can see it.
	// Where that is not available the line is still hidden, by reading it in
	// raw mode, but the terminal has no way to know it is a password.
	if dev, ok := s.env.keys.ctrl.(noEchoDevice); ok {
		return s.readNoEcho(dev)
	}
	if err := s.env.keys.startRaw(); err != nil {
		return "", fmt.Errorf("switching the terminal to raw mode: %w", err)
	}
	// The keys go through the decoder, and so through the log, so the log
	// stops recording what is read until the password is in.
	s.logger.hide(true)
	line, err := s.readHidden()
	s.logger.hide(false)
	// What was written goes out before the terminal leaves raw mode, as in
	// readLine.
	s.env.term.flush()
	s.env.keys.endRaw()
	// The line the user typed is invisible, so the cursor has to be moved on
	// by hand or the next thing written lands beside the prompt.
	s.env.term.writeln("")
	s.env.term.flush()
	s.env.outCol = 0
	return line, err
}

// noEchoDevice is a terminal that can turn off echo without turning off the
// editing the terminal driver does, which is what a password prompt looks like
// from outside.
type noEchoDevice interface {
	ender
	startNoEcho() error
	endNoEcho()
}

// readNoEcho reads one line with echo off and the terminal driver still doing
// the editing.
func (s *Session) readNoEcho(dev noEchoDevice) (string, error) {
	if err := dev.startNoEcho(); err != nil {
		return "", err
	}
	defer dev.endNoEcho()
	var sb strings.Builder
	for {
		// Through ctrl rather than through the decoder's src, and that is
		// the whole point: WithLogger wraps src in a logReader that records
		// every byte it reads, while ctrl is the terminal underneath. Reading
		// a password through src would write it into the session log.
		// TestPasswordStaysOutOfTheLog covers this.
		c, ok := s.env.keys.ctrl.readByte(-1)
		switch {
		case !ok && !dev.inputEnded():
			// A wake or a change of size ended the wait, and the password is
			// still to come. What RunAtPrompt asked for runs at the next
			// ReadLine.
		case !ok:
			// The input ended, which is Ctrl-D on an empty line.
			if sb.Len() == 0 {
				s.env.term.writeln("")
				s.env.term.flush()
				return "", io.EOF
			}
			return sb.String(), nil
		case c == byte(key.CtrlC):
			// The driver ends the line at Ctrl-C (D168), and what was typed
			// is given up, as in ReadLine.
			s.env.term.writeln("")
			s.env.term.flush()
			return "", ErrInterrupted
		case c == '\n' || c == '\r':
			// The newline was not echoed either, so the cursor has to be moved
			// on by hand.
			s.env.term.writeln("")
			s.env.term.flush()
			return sb.String(), nil
		default:
			sb.WriteByte(c)
		}
	}
}

// readHidden reads keys until the line ends, showing nothing.
func (s *Session) readHidden() (string, error) {
	var sb strings.Builder
	for {
		switch c := s.env.keys.read(); c {
		case key.Enter, key.Linefeed:
			return sb.String(), nil
		case key.CtrlC:
			return "", ErrInterrupted
		case key.CtrlD:
			if sb.Len() == 0 {
				return "", io.EOF
			}
		case key.CtrlU:
			sb.Reset()
		case key.Backspace, key.Rubout:
			// Take off the last character rather than the last byte, so that
			// deleting works on text outside ASCII.
			if sb.Len() > 0 {
				b := []byte(sb.String())
				n, _ := s.env.encoding().PrevOfs(b, len(b))
				sb.Reset()
				sb.Write(b[:len(b)-n])
			}
		case key.EventStop:
			return "", io.EOF
		case key.None:
			// A wake or a change of size ended the wait, and no key came.
		default:
			if chr, ok := c.ASCIIChar(); ok {
				sb.WriteByte(chr)
				continue
			}
			if ru, ok := c.Unicode(); ok {
				// A byte that is not UTF-8 goes in as the byte (D111).
				sb.Write(text.AppendRune(nil, ru))
			}
			// Anything else is a key that has no place in a password.
		}
	}
}

// readPlainPassword reads a line when there is no terminal to hide it on.
func (s *Session) readPlainPassword(prompt string) (string, error) {
	if s.env != nil && s.env.keys != nil {
		s.env.term.write(prompt)
		s.env.term.flush()
	}
	line, err := s.plain.ReadString('\n')
	if err != nil && (!errors.Is(err, io.EOF) || line == "") {
		if errors.Is(err, io.EOF) {
			return "", io.EOF
		}
		return "", fmt.Errorf("reading a line: %w", err)
	}
	return trimNewline(line), nil
}
