// Reading one line: drawing it, the hint, resizing, the key dispatch, the
// loop, and the help screen it can open.
//
// Ported from isocline/src/editline.c and editline_help.c.

package rline

import (
	"errors"
	"fmt"
	"io"
	"iter"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/xo/inputrc"

	"github.com/xo/rline/internal/editor"
	"github.com/xo/rline/internal/readline"
	"github.com/xo/rline/internal/text"
	"github.com/xo/rline/key"

	"github.com/xo/rline/ansi"
)

// --------------------------------------------------------------------------
// editline.go

// Drawing the line being edited.
//
// The editor redraws the whole line after every change, rather than tracking
// what moved. Output is collected while it draws and written in one go, so the
// cursor does not flicker.
//
// Ported from isocline/src/editline.c.

// env holds everything the editor needs that is not the line itself.
//
// This is ic_env_t, minus the fields that belong to starting up and shutting
// down, which the public API owns.
type env struct {
	// Where input comes from and output goes.
	term *term
	keys *keyDecoder
	bb   *bbCode

	// output is the console that term writes to, which has to be told to
	// read escape sequences. It is nil when there is nothing to tell, which
	// is everywhere but on a Windows console.
	output *outputMode

	// What the editor draws from.
	history     *history
	completions *completions

	// line is the line being read, which walks the history, and nil
	// between lines. A change that a program makes to the history while a
	// line is read reaches it through historyChanged.
	line *readline.Line

	// The prompt, and the one used for the lines after the first.
	promptMarker  string
	cpromptMarker string

	// promptLines is what comes before the last line of a prompt text with
	// newlines in it. It is written once in front of the line and is not
	// part of what the editor redraws, as in readline (D71).
	promptLines string

	// outCol is the column that the program's own output left the cursor
	// in, and indent the column that the line being read starts in, so
	// that a prompt drawn after "\echo -n foo" does not draw over foo (D67).
	outCol int
	indent int

	// While a prompt of the line's own is shown, such as that of a search,
	// the rows after the first line up under the program's prompt, as they
	// do when the entry is recalled with Up, and not under the prompt of the
	// search. holdWidth says so, and heldWidth is the width of the
	// program's prompt.
	holdWidth bool
	heldWidth int

	// modeString is what show-mode-in-prompt puts in front of the prompt for
	// the editing mode, with readline's \1 and \2 around what the terminal
	// does not show (D53). It is empty when the variable is off.
	modeString string

	// highlighter marks up the line, and may be nil. highlighted is the
	// text that it was last handed, for LineStyle.Edit (D128).
	highlighter Highlighter
	highlighted highlighted

	// keymap turns keys into commands. A nil keymap is readline's default
	// emacs keymap.
	keymap *readline.Keymap

	// lastSearch is what the last incremental search looked for, which a
	// search that starts with nothing looks for again.
	lastSearch string

	// vars are the variables of readline that an inputrc file set, and
	// notices what in the file rline does not support. inputrc names the
	// file that was read, for re-read-init-file, and is nil when none was.
	vars    map[string]any
	notices []string
	inputrc *config

	// appName is the name of the program that $if tests in an inputrc file,
	// and beep says whether the program turned the bell on, which bell-style
	// can then turn off.
	appName string
	beep    bool

	// termVars are the variables that readline takes from the terminfo entry
	// of the terminal, which the variables of an inputrc file go over (D55).
	termVars map[string]any

	// next is the history line that the next line starts with when hasNext
	// is set, as operate-and-get-next asks.
	next    string
	hasNext bool

	// The keymaps of vi's insert and command modes, nil for readline's
	// defaults, and whether the next line is read in vi mode. A line that
	// switches mode leaves the next one in that mode, as readline does.
	viInsert, viCommand *readline.Keymap
	viMode              bool

	// cont reports whether a line is unfinished, so that Enter starts
	// another row rather than handing the line back. It may be nil, which
	// makes Enter always finish, as the C does.
	cont func(string) bool

	// rowPrompt gives the prompt of each row after a newline, or is nil
	// (D96). rowPrompts holds what it gave for the text rowPromptText, one
	// for each newline, rowPromptW is the widest of them, and hasRowPrompts
	// says whether they are for the line being read.
	rowPrompt     func(string) string
	rowPromptText string
	rowPrompts    []string
	rowPromptW    int
	hasRowPrompts bool

	// Editing settings, shared with the operations in editor.go.
	opts editor.EditOptions

	// Settings that turn parts of the editor off.
	multilineIndent bool
	braceMatching   bool
	hints           bool
	inlineHelp      bool
	multiline       bool

	// completeAutoTab keeps completing while there is only one answer.
	completeAutoTab bool

	// completionMenu binds Tab to rline-menu-complete, and menu is the menu
	// while it is open (D51). menuAutoTab says that the EventAutoTab pushed
	// back came from the menu's way of completing, which opens the menu again
	// when there are several answers.
	completionMenu bool
	menu           *completionMenu
	menuAutoTab    bool

	// manualInterruptNewline leaves the newline after a line that Ctrl-C
	// gave up to the program (D121).
	manualInterruptNewline bool

	// dumb says that the terminal is dumb, so that the line is drawn in one
	// row with only carriage returns, backspaces and spaces, as readline
	// draws it there (D119). oneRow says that the line is drawn in one row
	// that scrolls sideways: on a dumb terminal, or with
	// horizontal-scroll-mode on (D126). It is set when a line starts.
	// dumbShown is what that row shows.
	dumb      bool
	oneRow    bool
	dumbShown dumbState

	// rowFloor is where the row starts in the line, after the last newline
	// that Enter put in while the line is drawn in one row, because the
	// function of WithContinue said that the line goes on, or in place of a
	// line continuation character. The row then starts after the newline,
	// as bash reads the next line in a row of its own (D139). The readline
	// line holds only the text of the row, so that no key goes back before
	// the newline, as in bash (D143). It is 0 when Enter put in no newline.
	// rowBreakNew says that the screen does not show the newline yet.
	rowFloor    int
	rowBreakNew bool

	// ownPrompt says that the prompt is the line's own, such as that of a
	// search, which a row after a newline shows in place of its prompt, as
	// bash shows it in place of PS2 (D143).
	ownPrompt bool
	// promptAfter is the prompt of the line's own that goes after the
	// program's prompt, such as the : of a non-incremental search. A row
	// after a newline shows it after its prompt, as bash shows it after PS2
	// (backlog item 161).
	promptAfter string
	// searchHead is the text of the rows above the row of the cursor, while
	// a terminal that draws rows shows the prompt of a non-incremental
	// search after the prompt of that row, as bash shows it after PS2. The
	// editor then holds searchHead, the prompt and the text of the search
	// (D165). searching says that the search started, and searchHead is
	// set for it.
	searchHead string
	searching  bool

	// asking says that a question, such as whether to list many
	// completions, shows below the line.
	asking bool

	// askedRows is the number of rows that the line had when the question
	// was written below it, while the cursor is after the question. It is
	// zero when the cursor is in the line, also after a resize drew the
	// line again over the question (D136).
	askedRows int

	// manualHistory leaves every entry of the history to the program, as
	// readline does, so that ReadLine adds no line itself (D72).
	manualHistory bool

	// initial is the text that the next line starts with, and hasInitial
	// says that there is one (D73).
	initial    string
	hasInitial bool

	// commands are the program's own commands, by name (D58), and pending
	// the commands that one of them asked to run after it returns (D80).
	commands map[string]Command
	pending  []pendingRun

	// released says that a command handed the line off with
	// AcceptAndRelease, so that ReadLine draws nothing more of it (D85).
	released bool

	// noWrapMark leaves out the mark at the end of a row that filled the
	// terminal, as WithWrapMark(false) asks (D86).
	noWrapMark bool

	// noReflow says that the Terminal of WithTerminal keeps the row of the
	// cursor where it was when its width changes, and cuts it, as xterm.js
	// does (D155).
	noReflow bool

	// sumCodePoints says that the Terminal of WithTerminal gives a grapheme
	// cluster the sum of the widths of its code points, as xterm.js does
	// without its graphemes addon (D158).
	sumCodePoints bool

	// lineStale says that the edit loop ended with the line not drawn as it
	// stands (D89).
	lineStale bool

	// drawnText and drawnPos are the text and the cursor of the line as the
	// last draw showed them, without a hint. A line that Ctrl-C gives up
	// stays as the screen shows it, and keys typed after that draw are not
	// drawn, as in bash (D122).
	drawnText string
	drawnPos  int

	// moreInterrupted says that Ctrl-C came at --More--, below a list of
	// completions, and gave the line up there (D122).
	moreInterrupted bool

	// question is the question below the line, such as whether to list
	// many completions, when Ctrl-C gave the line up while it was asked
	// (D122).
	question string

	// region is the active region of the line, which a draw shows between
	// readline's two colors of it (D107).
	region activeRegion

	// drawnPrompt is the first row of the prompt as the screen shows it, or
	// empty when it is not known to be there. A draw then moves the cursor
	// past the prompt and does not write it again, as readline does (D90).
	// promptEachDraw writes it on every draw, as the C does, for the tests
	// that replay the bytes that the C wrote.
	drawnPrompt    string
	promptEachDraw bool

	// skipRows is how many rows of the prompt in front of the next row that
	// is drawn are above the screen, when a line taller than the terminal
	// shows only some of its rows. The draw leaves out what those rows show
	// (backlog items 105 and 106).
	skipRows int

	// atPrompt holds what RunAtPrompt asked to run, which another goroutine
	// can add to, so promptMu guards it (D87). promptErr is the error that
	// one of them returned, which ends the line (D94).
	promptMu  sync.Mutex
	atPrompt  []func(io.Writer) error
	promptErr error

	// completePreview shows in the line what picking the selected entry would
	// do, and takes it straight back out again. It is on by default. The C
	// names its flag for what it turns off; this does not, so that every
	// switch in this struct reads the same way.
	completePreview bool

	// hintDelay is how long to wait before showing a hint. Zero shows it at
	// once.
	hintDelay time.Duration

	// hinter gives the hint at the end of the line when no completion hint
	// shows, such as HistoryHint (D157, D163). It may be nil.
	hinter Hinter

	// suggested says that the hint in the editor came from hinter, and
	// hintDrawn that it is on the screen already, so that readKey does not
	// wait to draw it. suggestion is the hint of hinter that the keys take,
	// which stays while the keys of a sequence, such as the Esc of M-f, or
	// a numeric argument come in. keepHint is the rest of the hint after
	// forward-word took a word of it, which shows again after the command.
	suggested  bool
	hintDrawn  bool
	suggestion string
	keepHint   string
}

// promptWidth returns how wide the prompt is on the first row of the text,
// and on the rows after it.
//
// A prompt wider than the terminal wraps onto rows of its own, which
// promptRows counts, and the width on the first row of the text is what is
// left of the prompt on the last of them, as readline lays it out.
//
// The continuation prompt is padded out to line up under the first one, unless
// that is turned off or it is already wider. A continuation prompt as wide as
// the terminal or wider wraps onto rows of its own, which contRows counts, and
// the width on the row of the text is what is left of it on the last of them,
// as for the first prompt (backlog item 106).
func (ev *env) promptWidth(e *editor.Editor, inExtra bool) (int, int) {
	if inExtra {
		return 0, 0
	}
	promptw := ev.firstWidth(e)
	cpromptw := ev.contWidth(e)
	// The first row starts where the program's output left the cursor. The
	// rows after it start at the left edge, as psql's do.
	promptw += ev.indent
	if e.TermW > 0 {
		promptw %= e.TermW
		cpromptw %= e.TermW
	}
	return promptw, cpromptw
}

// contWidth returns how many columns the prompt in front of a row after the
// first takes, before the terminal wraps it: the widest marker, or the
// width of the first prompt that the rows line up under.
func (ev *env) contWidth(e *editor.Editor) int {
	cmarkerw := ev.shownWidth(ev.cpromptMarker)
	if ev.rowPrompt != nil && !ev.oneRow {
		// Every row after the first is as wide as the widest of their
		// prompts, so that the layout has one width for them (D96). A
		// line in one row shows one row at a time, with its prompt and no
		// padding (D126, D139).
		_, w := ev.rowPromptsFor(e.Input.String())
		cmarkerw = max(cmarkerw, w)
	}
	cpromptw := ev.alignWidth(e)
	if e.TermW > 0 {
		cpromptw %= e.TermW
	}
	if !ev.multilineIndent || cpromptw < cmarkerw {
		cpromptw = cmarkerw
	}
	return cpromptw
}

// contRows returns how many rows the prompt in front of a row after the
// first fills on its own, above the row that its text is on. It is zero
// unless that prompt is as wide as the terminal or wider (backlog item 106).
func (ev *env) contRows(e *editor.Editor) int {
	if e.TermW <= 0 {
		return 0
	}
	return ev.contWidth(e) / e.TermW
}

// screenRows returns the row of the screen that each row of the text is on,
// counted from the first row of the prompt, in order: input holds the rows
// of the line, and extra those of what is shown below it. A row of the text
// comes after the rows that a wide prompt in front of it fills on its own
// (backlog items 84 and 106). The second result gives the first of those
// rows for each row of the text, which is the row itself when its prompt
// fits.
func (ev *env) screenRows(e *editor.Editor, input *text.Buffer, promptw, cpromptw, extraRows int) ([]int, []int) {
	contRows := ev.contRows(e)
	var start, block []int
	row := ev.promptRows(e)
	ev.eachRow(input, e.TermW, promptw, cpromptw, func(s []byte, r, rowStart, _, _ int, _ bool) bool {
		first := 0
		if r > 0 {
			row++
			first = row
			// In readline's layout a row that only wraps has no prompt
			// (D91).
			if !ev.noWrapMark || (rowStart > 0 && s[rowStart-1] == '\n') {
				row += contRows
			}
		}
		start, block = append(start, row), append(block, first)
		return false
	})
	for range extraRows {
		row++
		start, block = append(start, row), append(block, row)
	}
	return start, block
}

// windowTop returns the first row of the line that the screen shows, for a
// line of rows rows with the cursor on the row cur, on a terminal height rows
// high, when the screen showed the rows from top before. Rows are counted
// from the first row of the prompt. A line that fits shows every row. A line
// taller than the terminal shows the same rows while the cursor stays among
// them, also when the line gets shorter and leaves rows empty at the bottom.
// When the cursor leaves them, the screen shows the rows that end with
// the row of the cursor, or the first rows of the line. bash 5.3 showed
// these on 2026-11-30 (backlog item 105).
func windowTop(cur, rows, height, top int) int {
	switch {
	case rows <= height:
		return 0
	case cur >= top && cur < top+height:
		return top
	}
	return max(cur-height+1, 0)
}

// shownTop returns the first row of the line that the screen shows now, as
// the last draw left it. A line that something else drew, or that the
// terminal scrolled, has the cursor on the bottom row of the screen when it
// is taller than the terminal.
func shownTop(e *editor.Editor, height int) int {
	top := e.TopRow
	if e.CurRows <= height || e.CurRow < top || e.CurRow >= top+height {
		top = max(e.CurRow-height+1, 0)
		if e.CurRows <= height {
			top = 0
		}
	}
	return top
}

// promptRows returns how many rows the prompt fills on its own, above the
// row that the text starts on. It is zero unless the prompt is as wide as the
// terminal or wider, and then the terminal wraps it onto more rows. readline
// counts those rows when it moves over the line, and so does rline.
func (ev *env) promptRows(e *editor.Editor) int {
	if e.TermW <= 0 {
		return 0
	}
	return (ev.indent + ev.firstWidth(e)) / e.TermW
}

// rowPromptsFor returns the prompt of each row of s that starts after a
// newline, in order, and the width of the widest (D96). It calls rowPrompt
// only when s is not the text it was last asked about.
func (ev *env) rowPromptsFor(s string) ([]string, int) {
	if ev.hasRowPrompts && s == ev.rowPromptText {
		return ev.rowPrompts, ev.rowPromptW
	}
	ev.rowPrompts, ev.rowPromptW = ev.rowPrompts[:0], 0
	for i := range len(s) {
		if s[i] != '\n' {
			continue
		}
		p := ev.rowPrompt(s[:i+1])
		ev.rowPrompts = append(ev.rowPrompts, p)
		ev.rowPromptW = max(ev.rowPromptW, ev.shownWidth(p))
	}
	ev.rowPromptText, ev.hasRowPrompts = s, true
	return ev.rowPrompts, ev.rowPromptW
}

// firstWidth returns how many columns the prompt takes in front of the first
// row: the mode string, the prompt text and the marker.
func (ev *env) firstWidth(e *editor.Editor) int {
	return ev.shownWidth(ev.modeString) + ev.shownWidth(e.PromptText) + ev.shownWidth(ev.promptMarker)
}

// alignWidth returns the width that the rows after the first line up under:
// that of the first row's prompt, or that of the program's prompt while a
// prompt of the line's own is shown.
func (ev *env) alignWidth(e *editor.Editor) int {
	if ev.holdWidth {
		return ev.heldWidth
	}
	return ev.firstWidth(e)
}

// rowCol returns how many rows the line takes and where the cursor sits.
func (ev *env) rowCol(e *editor.Editor) (int, text.RowCol) {
	promptw, cpromptw := ev.promptWidth(e, false)
	return ev.rowColAt(&e.Input, e.TermW, promptw, cpromptw, e.Pos)
}

// eachRow calls fn for each screen row of b: in readline's layout when the
// wrap mark is off, where a row fills the terminal and a row that only wraps
// has no continuation prompt (D91), and in isocline's otherwise.
func (ev *env) eachRow(b *text.Buffer, termW, promptw, cpromptw int,
	fn func(s []byte, row, rowStart, rowLen, startWidth int, isWrap bool) bool,
) int {
	if ev.noWrapMark {
		return b.ForEachRowFull(termW, promptw, cpromptw, fn)
	}
	return b.ForEachRow(termW, promptw, cpromptw, fn)
}

// rowColAt returns how many rows b takes and where pos sits, in the layout
// of eachRow (D91).
func (ev *env) rowColAt(b *text.Buffer, termW, promptw, cpromptw, pos int) (int, text.RowCol) {
	if ev.noWrapMark {
		return b.RowColAtPosFull(termW, promptw, cpromptw, pos)
	}
	return b.RowColAtPos(termW, promptw, cpromptw, pos)
}

// rowStartWidth returns the width of what comes before the text on the row
// of rc: the prompt on the first row, the continuation prompt on the rows
// after, and nothing on a row that only wraps in readline's layout (D91).
func (ev *env) rowStartWidth(b *text.Buffer, rc text.RowCol, promptw, cpromptw int) int {
	switch {
	case rc.Row == 0:
		return promptw
	case !ev.noWrapMark:
		return cpromptw
	case rc.RowStart > 0 && b.String()[rc.RowStart-1] == '\n':
		return cpromptw
	}
	return 0
}

// posIsAtRowEnd reports whether the cursor is at the end of a screen row.
func (ev *env) posIsAtRowEnd(e *editor.Editor) bool {
	_, rc := ev.rowCol(e)
	return rc.LastOnRow
}

// writePrompt draws the prompt in front of one row. marker is the prompt of a
// row after the first, or empty for the continuation marker.
func (ev *env) writePrompt(e *editor.Editor, row int, marker string, inExtra bool) {
	if inExtra {
		return
	}
	if row == 0 {
		whole := ev.modeString + "\x00" + e.PromptText + "\x00" + ev.promptMarker
		// On a terminal that does not send UTF-8, a prompt that holds a
		// byte above 0x7f is written again, because the terminal decides
		// how many columns the byte takes (D138).
		if ev.drawnPrompt == whole && !ev.promptEachDraw && !ev.rawText(whole) {
			// The prompt is on the screen already (D90). A prompt wider
			// than the terminal ends on a row below this one, and the
			// rows of it above the screen are not there to move past.
			if rows := ev.promptRows(e); rows > 0 {
				promptw, _ := ev.promptWidth(e, inExtra)
				ev.term.down(rows - ev.skipRows)
				ev.term.startOfLine()
				ev.term.right(promptw)
				ev.skipRows = 0
				return
			}
			ev.term.right(ev.firstWidth(e))
			return
		}
		defer func() {
			ev.drawnPrompt = whole
			// A prompt that ends at the edge of the terminal leaves the
			// cursor on its last column, and the next character would go
			// to the next row. A space and a carriage return take the
			// cursor there now, so that the row it is on is the row that
			// the text starts on. bash 5.3 writes the same.
			if w, _ := ev.promptWidth(e, inExtra); w == 0 && ev.promptRows(e) > 0 {
				ev.term.write(" \r")
			}
		}()
	}
	// The rows of the prompt above the screen are left out, and the draw
	// starts at the top of the screen with the row after them. A prompt
	// that fills a row of its own starts at the left edge, below the
	// program's output (D67), so that a row of it is a row of the terminal.
	skip := ev.skipRows * e.TermW
	ev.skipRows = 0
	if row == 0 {
		// The mode string goes straight to the terminal and not through
		// the markup, because a bracket in an escape sequence is not a
		// tag. rline sends no sequence of its own, so a cursor shape set
		// here stays until the mode string changes it (D53).
		ev.writeShownFrom(ev.modeString, &skip)
	}
	// The prompt and its markers are plain text, as everything a Session
	// writes is, so a bracket in them is not a tag (D67). An escape sequence
	// in them goes to the terminal as it is.
	ev.bb.styleOpen("rline-prompt")
	if row == 0 {
		ev.writeShownFrom(e.PromptText, &skip)
		marker = ev.promptMarker
	} else {
		// Pad the marker out to the width of the rows after the first, so
		// the text lines up under the first row, or under the widest prompt
		// of a row (D96).
		if marker == "" {
			marker = ev.cpromptMarker
		}
		if pad := ev.contWidth(e) - ev.shownWidth(marker); pad > 0 {
			ev.writeShownFrom(strings.Repeat(" ", pad), &skip)
		}
	}
	ev.writeShownFrom(marker, &skip)
	ev.bb.styleClose("")
	// A prompt of a row after the first that ends at the edge of the
	// terminal leaves the cursor on its last column, and a space and a
	// carriage return take it to the row of the text, as for the first
	// prompt (backlog item 106).
	if row > 0 && e.TermW > 0 && ev.contRows(e) > 0 && ev.contWidth(e)%e.TermW == 0 {
		ev.term.write(" \r")
	}
}

// writeShownFrom writes s as writeShown does, and leaves out the first *skip
// columns of what the terminal shows, which it takes off *skip. What takes
// no columns is written, so that the colors of a prompt stay.
func (ev *env) writeShownFrom(s string, skip *int) {
	if *skip <= 0 {
		ev.writeShown(s)
		return
	}
	enc := ev.charset()
	promptParts(s, func(part string, shown bool) {
		if !shown || *skip <= 0 {
			ev.term.write(part)
			return
		}
		b := []byte(part)
		for i := 0; i < len(b); {
			next, w := enc.NextOfs(b, i)
			if next <= 0 {
				break
			}
			if w == 0 || *skip <= 0 {
				ev.term.write(part[i : i+next])
			} else {
				*skip -= w
			}
			i += next
		}
	})
}

// writePromptLines writes the lines of the prompt that come before its last
// line, when it has more than one. readline writes them again whenever it
// draws the whole prompt again, as after a list of completions or a clear of
// the screen, and so does rline (D71).
func (ev *env) writePromptLines() {
	// The prompt is drawn again after the lines (D90).
	ev.drawnPrompt = ""
	if ev.promptLines == "" || ev.oneRow && ev.dumbShown.start > 0 {
		// The row after a newline that Enter put in has the prompt of a
		// row after the first, which has no lines before it (D139).
		return
	}
	ev.bb.styleOpen("rline-prompt")
	ev.writeShown(ev.promptLines)
	ev.bb.styleClose("")
}

// splitPrompt splits a prompt text at its last newline that the terminal
// shows. It returns the lines before it, with the newline, and the last line.
// A newline between the bytes 1 and 2 is not shown, so it does not split.
func splitPrompt(s string) (string, string) {
	end, shown := 0, true
	for i := range len(s) {
		switch s[i] {
		case '\x01':
			shown = false
		case '\x02':
			shown = true
		case '\n':
			if shown {
				end = i + 1
			}
		}
	}
	return s[:end], s[end:]
}

// modeStringFor returns what show-mode-in-prompt puts in front of the prompt
// in mode, which is "emacs", "vi-insert" or "vi-command", as readline takes it
// from emacs-mode-string, vi-ins-mode-string and vi-cmd-mode-string (D53). It
// is empty when show-mode-in-prompt is off. An inputrc file writes a string as
// a key sequence is written, so \e is the escape byte and \1 and \2 are the
// bytes 1 and 2.
func (ev *env) modeStringFor(mode string) string {
	if on, _ := ev.vars["show-mode-in-prompt"].(bool); !on {
		return ""
	}
	name, def := "emacs-mode-string", "@"
	switch mode {
	case "vi-insert":
		name, def = "vi-ins-mode-string", "(ins)"
	case "vi-command":
		name, def = "vi-cmd-mode-string", "(cmd)"
	}
	s, ok := ev.vars[name].(string)
	if !ok {
		return def
	}
	return inputrc.Unescape(s)
}

// promptParts calls fn with each part of s, in order, and says whether the
// terminal shows it. What is between the bytes 1 and 2 takes no columns, as
// readline marks the escape sequences of a prompt, and the two bytes
// themselves are dropped. This holds for the mode string (D53), the prompt
// text and the markers (D71).
func promptParts(s string, fn func(part string, shown bool)) {
	shown := true
	for s != "" {
		i := strings.IndexAny(s, "\x01\x02")
		if i < 0 {
			fn(s, shown)
			return
		}
		if i > 0 {
			fn(s[:i], shown)
		}
		shown = s[i] == 2
		s = s[i+1:]
	}
}

// shownWidth returns how many columns s takes on the screen, leaving out what
// is between the bytes 1 and 2.
func (ev *env) shownWidth(s string) int {
	w := 0
	enc := ev.charset()
	promptParts(s, func(part string, shown bool) {
		if shown {
			w += enc.StrWidth([]byte(part))
		}
	})
	return w
}

// writeShown writes s straight to the terminal, without the bytes 1 and 2.
func (ev *env) writeShown(s string) {
	promptParts(s, func(part string, _ bool) {
		ev.term.write(part)
	})
}

// activeRegion is the part of the line that readline shows as the active
// region, from start to end in bytes, and the two strings that are written
// before it and after it (D107). The zero value shows no region.
type activeRegion struct {
	start, end           int
	startColor, endColor string
}

// regionOf returns the active region of l, in the bytes of the line that the
// editor holds. A region that is empty, or whose two colors are both empty,
// shows nothing, so it is the zero value, and the line is drawn as it is
// without one. l holds only the text of the row after the floor (D143).
//
// A dumb terminal shows no color, and bash 5.3.20 still wrote the text of
// the region again when exchange-point-and-mark made it active, and again
// when it ended, with nothing around it (backlog item 199). So on a dumb
// terminal the region is kept with any colors, and the row writes its
// columns again as they change.
func (ev *env) regionOf(l *readline.Line) activeRegion {
	start, end, ok := l.Region()
	startColor, endColor := l.RegionColors()
	if !ok || start == end || startColor == "" && endColor == "" && !ev.dumb {
		return activeRegion{}
	}
	return activeRegion{
		start: ev.rowFloor + start, end: ev.rowFloor + end,
		startColor: startColor, endColor: endColor,
	}
}

// writeRow writes the text of a row that starts at the byte rowStart of the
// line, with the attributes all of the line, or plain when all is nil. The
// part of the row in the region r is written between the two colors of the
// region, without the attributes, as readline draws it. The colors go out as
// they are, with color off too, because readline writes them whatever the
// colors of the program.
func (ev *env) writeRow(enc text.Encoding, rowText string, all []ansi.Attr, rowStart int, r activeRegion) {
	write := func(from, to int) {
		if from >= to {
			return
		}
		if all == nil {
			ev.term.write(shownText(enc, rowText[from:to], nil))
			return
		}
		attrs := all[rowStart+from : rowStart+to]
		ev.term.writeFormatted(shownText(enc, rowText[from:to], &attrs), attrs)
	}
	from := min(max(r.start-rowStart, 0), len(rowText))
	to := min(max(r.end-rowStart, 0), len(rowText))
	if from >= to {
		write(0, len(rowText))
		return
	}
	write(0, from)
	ev.term.writeRaw(r.startColor)
	ev.term.write(shownText(enc, rowText[from:to], nil))
	ev.term.writeRaw(r.endColor)
	write(to, len(rowText))
}

// shownText returns s as enc shows it: each byte that enc shows in octal is
// a backslash and three octal digits, as readline writes it with
// output-meta off (D112). When attrs is not nil, it holds an attribute for
// each byte of s, and each of the four bytes gets the attribute of the byte
// it stands for.
func shownText(enc text.Encoding, s string, attrs *[]ansi.Attr) string {
	high := false
	for i := range len(s) {
		high = high || s[i] > 0x7F
	}
	if enc&text.OctalMeta == 0 || !high {
		return s
	}
	b := []byte(s)
	var out []byte
	var outAttrs []ansi.Attr
	for pos := 0; pos < len(b); {
		ofs, _ := enc.NextOfs(b, pos)
		if ofs <= 0 {
			break
		}
		for i := pos; i < pos+ofs; i++ {
			n := 1
			if enc.IsOctal(b[pos : pos+ofs]) {
				out = fmt.Appendf(out, "\\%03o", b[i])
				n = 4
			} else {
				out = append(out, b[i])
			}
			if attrs != nil {
				for range n {
					outAttrs = append(outAttrs, (*attrs)[i])
				}
			}
		}
		pos += ofs
	}
	if attrs != nil {
		*attrs = outAttrs
	}
	return string(out)
}

// wrapMark is drawn at the end of a row that filled the terminal rather than
// being ended by the user.
//
// The C picks the glyph at compile time: a return symbol on macOS and a left
// arrow everywhere else. rline draws the left arrow on every system (D114),
// so on macOS it departs from the C. The redraws in testdata/default/ were
// recorded on Linux, and every system replays them.
const wrapMark = "[rline-dim]←"

// refreshRows draws the rows of text between firstRow and lastRow, with the
// part of the text in the region r shown as the active region.
func (ev *env) refreshRows(e *editor.Editor, input *text.Buffer, attrs *ansi.AttrBuf,
	promptw, cpromptw int, inExtra bool, firstRow, lastRow int, r activeRegion,
) {
	afterWrap := false
	// lines counts the rows that start after a newline, to find each one's
	// prompt (D96).
	var rowPrompts []string
	if ev.rowPrompt != nil && !inExtra {
		rowPrompts, _ = ev.rowPromptsFor(input.String())
	}
	lines := 0
	ev.eachRow(input, e.TermW, promptw, cpromptw, func(s []byte, row, rowStart, rowLen, startWidth int, isWrap bool) bool {
		wrapped := afterWrap
		afterWrap = isWrap
		marker := ""
		if rowStart > 0 && s[rowStart-1] == '\n' {
			lines++
			if lines <= len(rowPrompts) {
				marker = rowPrompts[lines-1]
			}
		}
		if row < firstRow {
			return false
		}
		if row > lastRow {
			return true
		}
		// In readline's layout a row that only wraps has no prompt (D91).
		if !ev.noWrapMark || !wrapped {
			ev.writePrompt(e, row, marker, inExtra)
		}
		rowText := string(s[rowStart : rowStart+rowLen])
		// A row that fills the terminal is not cleared to its end, because
		// the cursor waits at its last column and the clear would take the
		// last character (D91).
		full := ev.noWrapMark && startWidth+input.Encoding().StrWidth([]byte(rowText)) >= e.TermW
		// The C reads the attributes only while highlighting or brace
		// matching is on, and draws the hint and the menu plain otherwise.
		// rline has no switch for highlighting, so a program with no
		// highlighter and brace matching off got a plain hint and menu.
		// The hint and what shows below the line keep their styles here
		// (backlog item 136).
		var all []ansi.Attr
		if attrs != nil && (inExtra || ev.highlighter != nil || ev.braceMatching || e.Hint.Len() > 0) {
			all = attrs.Extend(rowStart + rowLen)
		}
		ev.writeRow(input.Encoding(), rowText, all, rowStart, r)
		if row < lastRow {
			if isWrap && ev.ttyIsUTF8() && !ev.noWrapMark {
				// A row that ended because it filled the terminal is marked,
				// so that it reads differently from a row the user ended.
				ev.bb.print(wrapMark)
			}
			if !full {
				ev.term.clearToEndOfLine()
			}
			ev.term.writeln("")
		} else if !full {
			ev.term.clearToEndOfLine()
		}
		return row >= lastRow
	})
}

// ttyIsUTF8 reports whether the terminal reads UTF-8. No terminal at all
// counts as UTF-8, which is what the C answers for a null one.
func (ev *env) ttyIsUTF8() bool {
	return ev.keys == nil || ev.keys.isUTF8
}

// charset returns how the bytes that are written to the terminal make
// characters: one byte each when it does not send UTF-8 (D111). The prompt
// and the program's output are measured so. readline writes them as they
// are, and shows no byte of them in octal. A grapheme cluster takes the sum
// of the widths of its code points on a Terminal that says it does (D158).
func (ev *env) charset() text.Encoding {
	switch {
	case !ev.ttyIsUTF8():
		return text.SingleByte
	case ev.sumCodePoints:
		return text.UTF8 | text.SumCodePoints
	}
	return text.UTF8
}

// encoding returns how the bytes of the line make characters on this
// terminal, and how they are shown. On a terminal that does not send UTF-8
// each byte is one character (D111). In the C and POSIX locales a byte above
// 0x7f is no letter, and with output-meta off it is shown in octal (D112).
func (ev *env) encoding() text.Encoding {
	enc := ev.charset()
	if ev.keys != nil && ev.keys.cLocale {
		enc |= text.ASCII
	}
	if on, _ := ev.lineVars()["output-meta"].(bool); !on {
		enc |= text.OctalMeta
	}
	return enc
}

// localeVars returns the variables of readline that follow the locale, with
// the values that readline gives them in it. bash 5.3 printed convert-meta
// on and the other three off in the C and POSIX locales on 2026-11-30, and
// the other way around in a locale of UTF-8 or Latin-1 (D112). No terminal
// at all counts as UTF-8.
func (ev *env) localeVars() map[string]any {
	c := ev.keys != nil && ev.keys.cLocale
	return map[string]any{
		"convert-meta": c,
		"input-meta":   !c,
		"meta-flag":    !c,
		"output-meta":  !c,
	}
}

// hintAt returns where the hint goes into the line while the line is drawn.
// The hint of a hinter goes at the end of the line, also while the cursor is
// back in the line, as fish leaves its suggestion at the end (D163). A
// completion hint goes at the cursor, where the completion goes.
func (ev *env) hintAt(e *editor.Editor) int {
	if ev.suggested {
		return e.Input.Length()
	}
	return e.Pos
}

// hintIn puts the hint into the line, in the style rline-hint, where hintAt
// says, for a draw that measures it as part of the text.
func (ev *env) hintIn(e *editor.Editor) {
	if e.Hint.Len() == 0 {
		return
	}
	at := ev.hintAt(e)
	e.Attrs.InsertAt(at, e.Hint.Len(), ev.bb.style("rline-hint"))
	e.Input.InsertAt(e.Hint.String(), at)
}

// hintOut takes the hint that hintIn put in back out of the line.
func (ev *env) hintOut(e *editor.Editor) {
	at := e.Pos
	if ev.suggested {
		at = e.Input.Length() - e.Hint.Len()
	}
	e.Input.DeleteAt(at, e.Hint.Len())
}

// refresh draws the whole line, the hint inside it and anything shown below
// it, and puts the cursor back where it belongs.
func (ev *env) refresh(e *editor.Editor) {
	if ev.oneRow {
		ev.drawnText, ev.drawnPos = e.Input.String(), e.Pos
		ev.refreshDumb(e)
		return
	}
	if ev.askedRows > 0 {
		// The cursor is after a question on a row of its own, and the
		// line is drawn again after the answer (D134).
		return
	}
	ev.drawnText, ev.drawnPos = e.Input.String(), e.Pos
	promptw, cpromptw := ev.promptWidth(e, false)

	runHighlight(ev.bb, e.Input.String(), &e.Attrs, ev.highlighter, &ev.highlighted)
	if ev.braceMatching {
		highlightMatchBraces(e.Input.String(), &e.Attrs, e.Pos, ev.opts.MatchPairs,
			ev.bb.style("rline-bracematch"), ev.bb.style("rline-error"))
	}
	if n := len(ev.searchHead); n > 0 && n+len(ev.promptAfter) <= e.Input.Length() {
		// The prompt of a search after the prompt of its row is drawn as
		// the prompt, and not as the text that the highlighter sees (D165).
		e.Attrs.SetAt(n, len(ev.promptAfter), ev.bb.style("rline-prompt"))
	}

	// The hint goes into the line itself while it is drawn, and comes back out
	// at the end, so that everything below measures it as part of the text.
	// The active region ends at the end of the line or before it, so the
	// region never takes in the hint.
	ev.hintIn(e)

	// Anything shown below the line, such as a completion menu.
	var extra *text.Buffer
	if e.Extra.Length() > 0 {
		extra = &text.Buffer{}
		extra.SetEncoding(e.Extra.Encoding())
		if e.HintHelp.Len() > 0 {
			ev.bb.appendTo(e.HintHelp.String(), extra, &e.AttrsExtra)
		}
		ev.bb.appendTo(e.Extra.String(), extra, &e.AttrsExtra)
	}

	rowsInput, rc := ev.rowColAt(&e.Input, e.TermW, promptw, cpromptw, e.Pos)
	rowsExtra := 0
	if extra != nil {
		rowsExtra, _ = ev.rowColAt(extra, e.TermW, 0, 0, 0)
	}
	// The row of the screen that each row of the text is on, counted from
	// the first row of the prompt, and where the prompt in front of it
	// starts. A prompt as wide as the terminal or wider fills rows of its
	// own above the row of the text, so CurRows and CurRow count rows of the
	// screen.
	start, block := ev.screenRows(e, &e.Input, promptw, cpromptw, rowsExtra)
	rows := rowsInput + rowsExtra
	total := start[rows-1] + 1
	cur := start[rc.Row]

	// Draw at most a screen full, keeping the cursor in view. top and bottom
	// are the first and the last row of the screen that the draw shows, and
	// firstRow and lastRow the rows of the text on them. A row whose prompt
	// starts above top is drawn without the rows of its prompt there. When
	// the line goes past the bottom of the screen, a row whose prompt does
	// not fit above bottom is not drawn.
	termh := ev.term.height
	oldTop := shownTop(e, termh)
	top := windowTop(cur, total, termh, oldTop)
	bottom := min(total, top+termh) - 1
	firstRow, lastRow := 0, 0
	for r := range rows {
		if start[r] < top {
			firstRow = r + 1
		}
		if start[r] <= bottom {
			lastRow = r
		}
	}
	// The draw starts where the last one did, which a line taller than the
	// terminal showed from the top of the screen.
	if top != oldTop || firstRow > 0 {
		// The prompt is not where the last draw left it, or not on the
		// screen at all, and another row takes its place (D90).
		ev.drawnPrompt = ""
	}
	ev.skipRows = max(top-block[firstRow], 0)

	was := ev.term.setBufferMode(buffered)

	// Go back to the first row of what was drawn last time, and to the
	// column it starts in.
	ev.term.startOfLine()
	ev.term.up(e.CurRow - oldTop)
	if top == 0 {
		ev.term.right(ev.indent)
	}

	ev.refreshRows(e, &e.Input, &e.Attrs, promptw, cpromptw, false, firstRow, lastRow, ev.region)
	if rowsExtra > 0 {
		ev.refreshRows(e, extra, &e.AttrsExtra, 0, 0, true,
			max(firstRow-rowsInput, 0), lastRow-rowsInput, activeRegion{})
	}
	ev.skipRows = 0

	// Wipe any rows that were used last time and are not needed now, and
	// the rows at the bottom of the screen that the prompt of a row that is
	// not drawn would fill.
	at := start[lastRow]
	for end := min(max(e.CurRows, total), top+termh) - 1; at < end; at++ {
		ev.term.writeln("")
		ev.term.clearLine()
	}

	// Put the cursor back where the text says it should be.
	ev.term.startOfLine()
	ev.term.up(at - cur)
	ev.cursorTo(e, rc, promptw, cpromptw)
	ev.term.flush()
	ev.term.setBufferMode(was)

	// Take the hint back out, so the line is what the user typed again.
	ev.hintOut(e)
	e.Extra.DeleteAt(0, e.HintHelp.Len())
	e.Attrs.Clear()
	e.AttrsExtra.Clear()

	e.CurRows = total
	e.CurRow = cur
	e.TopRow = top
}

// cursorTo moves the cursor from the left edge of its row to the column of
// the position rc, while the hint is still in the line.
//
// In a locale whose characters are one byte each, with output-meta on, a
// byte above 0x7f goes out as it is, and the terminal decides how many
// columns it takes (D112). rline counts one column for each byte, but a
// terminal that reads UTF-8 shows the two bytes of é in one column, so a move
// to the column that rline counted lands to the right of the cursor. readline
// moves right by writing the text again, which leaves the cursor where the
// terminal put it. rline does the same when the text before the cursor on
// its row holds such a byte (D137), and when the prompt in front of the row
// holds one (D138). A prompt is written as it is with output-meta off too.
//
// rline always comes here from the left edge of the row, so a move left
// keeps the cursor on the text too. bash 5.3 moves left with one backspace
// for each byte, which takes its cursor one column too far left over é on
// such a terminal. The maintainer chose to keep rline's cursor on the text
// (D142).
func (ev *env) cursorTo(e *editor.Editor, rc text.RowCol, promptw, cpromptw int) {
	startw := ev.rowStartWidth(&e.Input, rc, promptw, cpromptw)
	// A prompt that fills rows of its own has only its last row written
	// again, from the left edge, because its rows above the row of the
	// cursor would go on this row. bash 5.3.20 wrote a carriage return and
	// the bytes of the last row in the same way on 2026-12-06 (backlog item
	// 152). It counts a column for each byte to find the last row, as rline
	// does. Such a prompt starts at the left edge, after no output of the
	// program (D67).
	shown, marker := ev.rowPromptOf(e, rc)
	rows := ev.promptRows(e)
	if rc.Row > 0 {
		rows = ev.contRows(e)
	}
	if startw > 0 && ev.rawText(shown) {
		if rc.Row == 0 {
			ev.term.right(ev.indent)
		}
		ev.skipRows = rows
		ev.writePrompt(e, rc.Row, marker, false)
		startw = 0
	}
	enc := e.Input.Encoding()
	before := e.Input.String()[rc.RowStart:e.Pos]
	high := false
	for i := range len(before) {
		high = high || before[i] > 0x7F
	}
	if enc&text.SingleByte == 0 || enc&text.OctalMeta != 0 || !high {
		ev.term.right(startw + rc.Col)
		return
	}
	ev.term.right(startw)
	var all []ansi.Attr
	if ev.highlighter != nil || ev.braceMatching || e.Hint.Len() > 0 {
		all = e.Attrs.Extend(e.Input.Length())
	}
	ev.writeRow(enc, before, all, rc.RowStart, ev.region)
}

// rowPromptOf returns the prompt that the draw writes in front of the row of
// rc, as the terminal gets it, and the marker that writePrompt takes for that
// row. A row after the first has the prompt of its line (D96), or the
// continuation marker.
func (ev *env) rowPromptOf(e *editor.Editor, rc text.RowCol) (string, string) {
	if rc.Row == 0 {
		return ev.modeString + e.PromptText + ev.promptMarker, ""
	}
	s := e.Input.String()
	marker := ""
	if ev.rowPrompt != nil && rc.RowStart > 0 && s[rc.RowStart-1] == '\n' {
		prompts, _ := ev.rowPromptsFor(s)
		if n := strings.Count(s[:rc.RowStart], "\n"); n <= len(prompts) {
			marker = prompts[n-1]
		}
	}
	if marker == "" {
		return ev.cpromptMarker, marker
	}
	return marker, marker
}

// rawText reports whether s, a prompt that goes out as it is, holds a byte
// above 0x7f, on a terminal that does not send UTF-8. The terminal then
// decides how many columns the byte takes, and rline cannot move past it
// with ESC [ n C (D138).
func (ev *env) rawText(s string) bool {
	if ev.ttyIsUTF8() {
		return false
	}
	for i := range len(s) {
		if s[i] > 0x7F {
			return true
		}
	}
	return false
}

// clear wipes the rows the line is drawn on.
func (ev *env) clear(e *editor.Editor) {
	// The rows go, the prompt with them (D90).
	ev.drawnPrompt = ""
	if ev.oneRow {
		ev.clearDumb()
		return
	}
	ev.term.attrReset()
	ev.term.up(e.CurRow)
	for range e.CurRows {
		ev.term.clearLine()
		ev.term.writeln("")
	}
	ev.term.up(e.CurRows - e.CurRow)
}

// clearScreen wipes the screen and draws the line again.
func (ev *env) clearScreen(e *editor.Editor) {
	// The clear wipes what the program wrote in front of the prompt, so the
	// prompt moves to the left edge.
	ev.indent = 0
	switch {
	case ev.dumb:
		// A dumb terminal cannot be cleared. readline goes to a new row
		// and writes the whole line there (D119).
		ev.term.writeln("")
		ev.writePromptLines()
		ev.dumbFresh()
		ev.refresh(e)
		return
	case ev.oneRow:
		// bash clears the screen and writes the row at the top, with the
		// margin worked out again (D126).
		ev.term.write(ansi.CSI + "H" + ansi.CSI + "2J")
		ev.writePromptLines()
		ev.dumbFresh()
		ev.refresh(e)
		return
	}
	rows := e.CurRows
	e.CurRows = ev.term.height - 1
	ev.clear(e)
	e.CurRows = rows
	if ev.promptLines != "" {
		// readline draws the whole prompt again at the top (D71).
		ev.term.up(e.CurRow)
		ev.writePromptLines()
		e.CurRow = 0
	}
	ev.refresh(e)
}

// release takes the line off the screen and gives the terminal to fn, out of
// raw mode, and then draws the prompt and the line again below what fn
// wrote, as bash does around a command of bind -x (D81). Only the last line
// of a prompt of several lines is drawn again, as bash draws it.
func (ev *env) release(e *editor.Editor, rl *readline.Line, fn func(io.ReadWriter) error) error {
	ev.showLine(e, rl)
	ev.clear(e)
	ev.term.up(e.CurRow)
	ev.term.startOfLine()
	ev.term.flush()
	ev.outCol = 0
	ev.term.endRaw(false)
	ev.keys.endRaw()
	err := fn(releasedTerminal{ev: ev})
	ev.term.flush()
	// fn can run a program that turned escape sequences off.
	if rerr := ev.output.ensure(); rerr != nil {
		return errors.Join(err, rerr)
	}
	if rerr := ev.keys.startRaw(); rerr != nil {
		return errors.Join(err, fmt.Errorf("switching the terminal to raw mode: %w", rerr))
	}
	ev.term.startRaw()
	e.CurRows, e.CurRow = 1, 0
	ev.startAfterOutput(e)
	ev.refresh(e)
	return err
}

// acceptAndRelease draws the line, moves below it and gives the terminal to
// fn, out of raw mode, as AcceptAndRelease does (D85). The terminal stays
// out of raw mode, because the line is finished.
func (ev *env) acceptAndRelease(e *editor.Editor, rl *readline.Line, fn func(io.ReadWriter) error) error {
	ev.showLine(e, rl)
	e.CursorToEnd()
	ev.refresh(e)
	ev.term.writeln("")
	ev.term.flush()
	ev.outCol = 0
	ev.released = true
	ev.term.endRaw(false)
	ev.keys.endRaw()
	err := fn(releasedTerminal{ev: ev})
	ev.term.flush()
	return err
}

// bracesShown reports whether the line, drawn with the cursor at pos, shows a
// brace highlighted by brace matching, which the last draw of a line takes
// away (D89).
func (ev *env) bracesShown(e *editor.Editor, pos int) bool {
	if !ev.braceMatching {
		return false
	}
	s := e.Input.String()
	var attrs ansi.AttrBuf
	highlightMatchBraces(s, &attrs, pos, ev.opts.MatchPairs,
		ev.bb.style("rline-bracematch"), ev.bb.style("rline-error"))
	for _, a := range attrs.Extend(len(s)) {
		if !a.IsZero() {
			return true
		}
	}
	return false
}

// moveToEnd puts the cursor at the end of the line that is drawn, without
// drawing it again, as readline does when a line is finished (D89).
func (ev *env) moveToEnd(e *editor.Editor) {
	if ev.oneRow {
		// In one row readline leaves the cursor where it is, and the
		// newline goes there (D119, D126).
		return
	}
	promptw, cpromptw := ev.promptWidth(e, false)
	_, rc := ev.rowColAt(&e.Input, e.TermW, promptw, cpromptw, e.Pos)
	start, _ := ev.screenRows(e, &e.Input, promptw, cpromptw, 0)
	row := start[rc.Row]
	ev.term.down(row - e.CurRow)
	ev.term.startOfLine()
	ev.term.right(rc.Col + ev.rowStartWidth(&e.Input, rc, promptw, cpromptw))
	e.CurRow = row
	ev.term.flush()
}

// queueAtPrompt adds fn to what runs at the prompt, and wakes a read that
// waits for a key, as RunAtPrompt does (D87). It is safe to call from any
// goroutine.
func (ev *env) queueAtPrompt(fn func(io.Writer) error) {
	ev.promptMu.Lock()
	ev.atPrompt = append(ev.atPrompt, fn)
	ev.promptMu.Unlock()
	if ev.keys != nil {
		ev.keys.wake()
	}
}

// takeAtPrompt returns what RunAtPrompt asked for, and empties the queue.
func (ev *env) takeAtPrompt() []func(io.Writer) error {
	ev.promptMu.Lock()
	defer ev.promptMu.Unlock()
	fns := ev.atPrompt
	ev.atPrompt = nil
	return fns
}

// callAtPrompt calls each of fns, writing where the cursor is. When one
// returns an error, the rest go back to the front of the queue, for the next
// line, and the error is kept for ReadLine to return (D94).
func (ev *env) callAtPrompt(fns []func(io.Writer) error) error {
	for i, fn := range fns {
		if err := fn(releasedTerminal{ev: ev}); err != nil {
			ev.promptMu.Lock()
			ev.atPrompt = append(slices.Clone(fns[i+1:]), ev.atPrompt...)
			ev.promptMu.Unlock()
			ev.term.flush()
			ev.promptErr = err
			return err
		}
	}
	ev.term.flush()
	return nil
}

// runQueued runs what RunAtPrompt asked for while no line was read, writing
// where the cursor is, and returns the error that ends the line.
func (ev *env) runQueued() error {
	return ev.callAtPrompt(ev.takeAtPrompt())
}

// runAtPrompt runs what RunAtPrompt asked for while the line waits for a key:
// the line goes off the screen, each function writes where it was, and the
// last line of the prompt and the line are drawn again below, as rline chose
// to draw them (D87, D93). An error from one of them ends the line with
// nothing drawn again (D94).
func (ev *env) runAtPrompt(e *editor.Editor, rl *readline.Line) error {
	fns := ev.takeAtPrompt()
	if len(fns) == 0 {
		return nil
	}
	ev.showLine(e, rl)
	ev.clear(e)
	ev.term.up(e.CurRow)
	ev.term.startOfLine()
	ev.term.flush()
	ev.outCol = 0
	if err := ev.callAtPrompt(fns); err != nil {
		return err
	}
	e.CurRows, e.CurRow = 1, 0
	ev.startAfterOutput(e)
	ev.refresh(e)
	return nil
}

// wokenInSequence runs what a wake or a change of size asked for, while the
// decoder waits until the next byte of a key sequence comes, and reports
// whether the wait goes on. It goes on, as readline goes on waiting after a
// trap at its prompt, unless what ran ended the line or there is no
// terminal that can wake.
func (ev *env) wokenInSequence(e *editor.Editor, rl *readline.Line) bool {
	if ev.keys.ctrl == nil {
		return false
	}
	if ev.keys.resizeEvent() {
		ev.resize(e)
	}
	return ev.runAtPrompt(e, rl) == nil
}

// releasedTerminal is the terminal while a command has it: it reads what the
// user types, through the decoder, which owns the input, and writes as the
// Session writes.
type releasedTerminal struct {
	ev *env
}

// Read waits for what the user types, and returns io.EOF when the input
// ends.
func (r releasedTerminal) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	keys := r.ev.keys
	for {
		b, ok := keys.readByte(-1)
		if !ok {
			if keys.ended() {
				return 0, io.EOF
			}
			continue
		}
		p[0] = b
		n := 1
		for n < len(p) {
			if b, ok = keys.readByte(0); !ok {
				break
			}
			p[n] = b
			n++
		}
		return n, nil
	}
}

// Write writes p to the terminal, as Session.Write does.
func (r releasedTerminal) Write(p []byte) (int, error) {
	r.ev.noteOutput(p)
	r.ev.term.writeOutput(p)
	r.ev.term.flush()
	return len(p), nil
}

// --------------------------------------------------------------------------
// editlineloop.go

// Reading a line: the hint, resizing, the key dispatch and the loop.
//
// Ported from isocline/src/editline.c.

// appendHintHelp puts the help text that goes with a hint below the line, or
// clears it when there is none.
//
// It is a function rather than a method on the editor because the markup it
// writes is rline's vocabulary, which the editor does not share.
func appendHintHelp(e *editor.Editor, help string) {
	e.HintHelp.Reset()
	if help == "" {
		return
	}
	e.HintHelp.WriteString("[rline-info]")
	e.HintHelp.WriteString(help)
	e.HintHelp.WriteString("[/rline-info]\n")
}

// refreshHint draws the line and works out the hint to show inside it.
// typed says that the key typed a character.
//
// After a typed character, a hint is the rest of the only completion that
// fits. When more than one fits there is nothing to hint at. Then the hint
// is what the program's hinter gives, such as the rest of an entry of the
// history (D157), when the cursor is at the end of the line or the key typed
// a character (D163). After any other key, only the hinter gives a hint.
func (ev *env) refreshHint(e *editor.Editor, typed bool) {
	ev.suggested, ev.hintDrawn = false, false
	if !ev.hints && ev.hinter == nil {
		ev.refresh(e)
		return
	}
	if ev.hintDelay > 0 {
		// Draw without the hint first, so the line appears at once and the
		// hint follows when it is ready.
		ev.refresh(e)
	}
	if !typed || !ev.completionHint(e) {
		ev.programHint(e, typed)
	}
	if ev.hintDelay <= 0 {
		ev.refresh(e)
		ev.hintDrawn = true
	}
}

// completionHint puts the rest of the only completion that fits in the
// hint, and reports whether there is one.
func (ev *env) completionHint(e *editor.Editor) bool {
	if !ev.hints {
		return false
	}
	// Asking for two answers is enough: one means there is a hint, and more
	// than one means there is not.
	if ev.generateInRow(e, 2) != 1 {
		return false
	}
	hint, help, ok := ev.completions.hintAt(0)
	if !ok || hint == "" {
		return false
	}
	e.Hint.Reset()
	e.Hint.WriteString(hint)
	appendHintHelp(e, help)
	if ev.completeAutoTab {
		ev.extendHint(e, hint)
	}
	return true
}

// programHint puts in the hint what the hinter gives for the line, when the
// cursor is at its end (D157), or after a typed character anywhere in the
// line, as fish shows its suggestion after a character typed in the middle
// (D163). In one row, after a newline that Enter put in, the line is the
// row, as a completion sees it (D143). A dumb terminal shows no hint (D119),
// so it gets none, and no key can take a hint that does not show.
func (ev *env) programHint(e *editor.Editor, typed bool) {
	if ev.hinter == nil || ev.dumb {
		return
	}
	row, pos := ev.rowInput(e)
	if pos != len(row) && !typed {
		return
	}
	hint := ev.hinter.Hint(row, ev.history.newest())
	if hint == "" {
		return
	}
	e.Hint.Reset()
	e.Hint.WriteString(hint)
	e.HintHelp.Reset()
	ev.suggested = true
}

// takeHint takes the hint of the hinter at the end of the line, as fish
// takes its suggestion (D157). forward-char and end-of-line take all of it,
// and forward-word takes the words of readline up to the end of the next
// one. The rest of the hint shows again after forward-word. It reports
// false when no such hint shows or the cursor is not at the end of the
// line, and the command then does what it does: there bash rings the bell
// for forward-char, and does nothing for the other two.
func (ev *env) takeHint(l *readline.Line, name string) bool {
	hint, text := ev.suggestion, l.Text()
	if hint == "" || l.Point() != len(text) {
		return false
	}
	ev.suggestion = ""
	if name != "forward-word" {
		l.Edit(text+hint, len(text)+len(hint))
		return true
	}
	// readline's forward-word finds the end of the word in the line with
	// the hint, and the line keeps the hint up to there. The two edits are
	// one command, so one undo takes the word back out.
	l.Edit(text+hint, len(text))
	l.Default()
	end := l.Point()
	l.Edit(text+hint[:end-len(text)], end)
	ev.keepHint = hint[end-len(text):]
	return true
}

// A Hinter gives the hint that rline shows at the end of the line, in the
// style rline-hint, when no completion hint shows (D157). WithHinter sets
// it, and HistoryHint is the one of WithHistoryHint.
//
// Hint gets the line, and the entries of the history, newest first. It
// returns the text to show after the line, or "" for none. rline asks it
// after each key that changes the line or moves the cursor and leaves the
// cursor at the end of the line, such as a typed character, Backspace, a
// walk of the history or C-e, as fish shows its suggestion (D163). It asks
// too after a character typed before the end of the line. A key that only
// moves the cursor leaves the hint at the end of the line and does not ask,
// and any other change before the end takes the hint away, as in fish. It
// does not ask while the prompt of a search shows. The hint shows after
// WithHintDelay. At the end of the line, forward-char and end-of-line, which
// Right, C-f, End and C-e run, take all of the hint, and forward-word, which
// M-f runs, takes one word of it, as in fish. Elsewhere the keys do what
// they do. In one row, after a newline that Enter put in, the line is the
// row after the newline (D143).
//
// This is an interface rather than a function type so that a hinter can
// grow a second method without breaking everyone who has one. Wrap a plain
// function in HinterFunc.
type Hinter interface {
	Hint(line string, history iter.Seq[string]) string
}

// HinterFunc makes a Hinter out of an ordinary function.
type HinterFunc func(line string, history iter.Seq[string]) string

// Hint satisfies Hinter.
func (f HinterFunc) Hint(line string, history iter.Seq[string]) string { return f(line, history) }

// HistoryHint is the Hinter of WithHistoryHint: the rest of the newest entry
// of the history that starts with the line and is longer, as fish suggests
// it (D157). An empty line gets no hint. A program's own Hinter can fall
// back on it.
var HistoryHint Hinter = historyHinter{}

// historyHinter is the type of HistoryHint. It is a struct, and not a
// HinterFunc, so that a program can compare a Hinter with HistoryHint.
type historyHinter struct{}

// Hint satisfies Hinter.
func (historyHinter) Hint(line string, history iter.Seq[string]) string {
	if line == "" {
		return ""
	}
	for entry := range history {
		if rest, ok := strings.CutPrefix(entry, line); ok && rest != "" {
			return rest
		}
	}
	return ""
}

// extendHint keeps completing past the hint while each step has exactly one
// answer, so that a chain of forced completions shows as one hint.
func (ev *env) extendHint(e *editor.Editor, hint string) {
	var sb text.Buffer
	row, pos := ev.rowInput(e)
	sb.Replace(row)
	for {
		next := sb.InsertAt(hint, pos)
		if next <= pos {
			return
		}
		pos = next
		if ev.completions.generate(sb.String(), pos, 2) != 1 {
			return
		}
		extra, help, ok := ev.completions.hintAt(0)
		if !ok {
			return
		}
		appendHintHelp(e, help)
		e.Hint.WriteString(extra)
		hint = extra
	}
}

// resize works out the new layout after the terminal changed size, and
// reports whether it did change. A change of the width or of the rows draws
// the line again.
func (ev *env) resize(e *editor.Editor) bool {
	oldH := ev.term.height
	ev.term.updateDim()
	if ev.askedRows > 0 && !ev.oneRow {
		// bash draws the line again for a change of the rows too. With no
		// terminal to ask, every key looks like a change, and only a real
		// one counts.
		if e.TermW == ev.term.width && oldH == ev.term.height {
			return false
		}
		ev.resizeAtQuestion(e)
		return true
	}
	newW := ev.term.width
	if e.TermW == newW && oldH == ev.term.height {
		return false
	}
	// bash 5.3 draws the line again for a change of the rows alone, with
	// the same bytes as for a change of the width, in rows and in one row.
	// rline does the same (backlog item 146).
	if ev.oneRow {
		// The line is one row, which is written again at the new width.
		e.TermW = newW
		ev.resizeDumb(e)
		return true
	}
	// The terminal may have moved the rows, the prompt with them (D90), or
	// cut them at the new width.
	ev.drawnPrompt = ""
	if ev.noReflow {
		// The terminal kept each row where the last draw left it, cut at the
		// new width, with the cursor on its row. bash 5.3 counts the rows as
		// it drew them at the old width, and draws the line again from the
		// first of them, after it clears each one. refresh starts from the
		// row of the cursor as it was drawn and clears each row of the last
		// draw, so the rows and the cursor stay as they are (D155).
		e.TermW = newW
		ev.refresh(e)
		return true
	}
	promptw, cpromptw := ev.promptWidth(e, false)
	// The hint counts as part of the line while the rows are measured.
	e.Input.InsertAt(e.Hint.String(), ev.hintAt(e))
	var extra *text.Buffer
	if e.Extra.Length() > 0 {
		extra = &text.Buffer{}
		extra.SetEncoding(e.Extra.Encoding())
		if e.HintHelp.Len() > 0 {
			ev.bb.appendTo(e.HintHelp.String(), extra, nil)
		}
		ev.bb.appendTo(e.Extra.String(), extra, nil)
	}
	// The rows are measured as they were drawn: in the layout in use, below
	// the rows that a wide prompt filled on its own (D91).
	// The prompt of each row after the first spills over them in the same
	// way (backlog item 122).
	rowsInput, rc := e.Input.ResizedRowColAtPos(ev.noWrapMark, e.TermW, newW, ev.promptRows(e), ev.contRows(e), promptw, cpromptw, e.Pos)
	rowsExtra := 0
	if extra != nil {
		rowsExtra, _ = extra.ResizedRowColAtPos(ev.noWrapMark, e.TermW, newW, 0, 0, 0, 0, 0)
	}
	rows := rowsInput + rowsExtra
	e.CurRow = rc.Row
	if rows > e.CurRows {
		e.CurRows = rows
	}
	e.TermW = newW
	ev.hintOut(e)
	ev.refresh(e)
	return true
}

// readKey waits for the next key, showing the hint if one is pending and the
// user pauses long enough.
func (ev *env) readKey(e *editor.Editor) key.Code {
	if ev.hintDelay <= 0 || e.Hint.Len() == 0 || ev.hintDrawn {
		return ev.keys.read()
	}
	c, ok := ev.keys.readTimeout(ev.hintDelay)
	if ok {
		// Something was typed before the delay ran out, so the hint is stale.
		e.Hint.Reset()
		e.HintHelp.Reset()
		return c
	}
	if e.Hint.Len() > 0 {
		ev.refresh(e)
		ev.hintDrawn = true
	}
	return ev.keys.read()
}

// keyTimeout is what nextKey returns when no key came within the wait for
// more of a sequence. It is rline's own, as keyPaste is.
const keyTimeout = key.Virt + 0x203

// nextKey waits for the next key. When the keys that the line holds are bound
// and could also go on to a longer sequence, it waits only as long as the
// line says, and returns keyTimeout when no key came, as readline waits
// keyseq-timeout (D98). A lone Esc already waited in the decoder, so it does
// not wait again.
func (ev *env) nextKey(e *editor.Editor, l *readline.Line) key.Code {
	d, ok := l.PendingWait()
	if !ok || ev.menu != nil {
		return ev.readKey(e)
	}
	if ev.keys.waited {
		ev.keys.waited = false
		return keyTimeout
	}
	c, ok := ev.keys.readTimeout(d)
	switch {
	case ok:
		return c
	case ev.keys.ended():
		return key.EventStop
	}
	return keyTimeout
}

// readLine puts the terminal into raw mode, reads one line, and puts the
// terminal back.
//
// Raw mode is what stops the line discipline doing the editing itself. Without
// it the Enter key arrives as a line feed rather than a carriage return,
// because the terminal rewrites it on the way in, and the editor never sees
// the key that ends a line.
func (ev *env) readLine(promptText string) (string, bool, error) {
	paste := ev.keys.setPaste(ev.bracketedPaste())
	if err := ev.output.ensure(); err != nil {
		return "", false, err
	}
	if err := ev.keys.startRaw(); err != nil {
		return "", false, fmt.Errorf("switching the terminal to raw mode: %w", err)
	}
	ev.term.startRaw()
	line, ok, c := ev.editLine(promptText)
	ev.term.endRaw(false)
	// What the line wrote goes out before the terminal leaves raw mode, which
	// turns bracketed paste off with a carriage return. Otherwise the "^C"
	// after a line that Ctrl-C gave up lands at the start of the row (D78).
	ev.term.flush()
	ev.keys.endRaw()
	// The finished line stays on screen and the cursor moves below it, and
	// a line that Ctrl-C gave up counts as finished here. At the end of the
	// input the cursor stays on the line, as readline leaves it, so that
	// bash writes "exit" after the prompt (D74). With bracketed paste on,
	// readline moves below the line there too, after it turns paste mode
	// off, and so does rline (D78). The C always moves below the line, so
	// on the Windows console, which has no bracketed paste, rline departs
	// from it, as docs/PORT.md lists.
	// With WithManualInterruptNewline the program writes the newline after
	// a line that Ctrl-C gave up, as bash writes it after the SIGINT trap
	// (D121).
	manual := c == key.CtrlC && ev.manualInterruptNewline
	if (ok || paste) && !ev.released && ev.promptErr == nil && !manual {
		ev.term.writeln("")
	}
	ev.released = false
	if err := ev.promptErr; err != nil {
		ev.promptErr = nil
		return "", false, err
	}
	ev.term.flush()
	if c == key.CtrlC {
		// The user abandoned the line rather than finishing it. See
		// ErrInterrupted for why this is not what the C answers. Ctrl-G is
		// readline's abort, and no longer gives the line up (D45).
		return "", false, ErrInterrupted
	}
	return line, ok, nil
}

// runEditLoop reads keys until the line is finished, and returns the key that
// finished it: Enter for a line, Ctrl-D for the end of the input, Ctrl-C for
// a line given up, and EventStop for a read that was stopped.
//
// Each key goes through the keymap to a command of GNU readline, which a
// readline.Line runs (D44). The commands that draw, complete or search are
// rline's, and ev.command runs them. The line is copied into the editor after
// each key, and the editor draws it.
//
// This is the loop itself, apart from the terminal being put into raw mode and
// the history being kept, so that a test can drive it over a fixed set of keys
// and look at the line afterwards.
func (ev *env) runEditLoop(e *editor.Editor) key.Code {
	ev.ensureKeymaps()
	ev.menu, ev.menuAutoTab = nil, false
	ev.suggested, ev.hintDrawn, ev.suggestion, ev.keepHint = false, false, "", ""
	ev.region = activeRegion{}
	ev.asking, ev.askedRows = false, 0
	hist := ev.readlineHistory()
	l := readline.New(ev.keymap, hist)
	ev.line = l
	defer func() { ev.line = nil }()
	l.SetKeymaps(ev.keymap, ev.viInsert, ev.viCommand)
	l.SetHandler(func(name string, c key.Code) bool { return ev.command(e, l, name, c) })
	l.SetCommandNames(append(rlineOnly(), slices.Sorted(maps.Keys(ev.commands))...))
	l.SetCompleter(ev.candidates)
	vars := ev.lineVars()
	l.Configure(vars)
	enc := ev.encoding()
	e.Input.SetEncoding(enc)
	e.Extra.SetEncoding(enc)
	l.SetEncoding(enc)
	ev.bb.charset = ev.charset()
	l.SetEditingMode(ev.viMode)
	// With convert-meta on, the decoder hands over each byte above 0x7f on
	// its own, and the line reads it as a key with Meta (D112).
	ev.keys.convertMeta, _ = vars["convert-meta"].(bool)
	defer func() { ev.keys.convertMeta = false }()
	l.SetSearchString(ev.lastSearch)
	// The decoder waits for the rest of a sequence after an escape as the
	// line says (D98). isocline's menu takes Esc on its own, and waits for
	// the byte after it as long as the decoder waited before D98.
	ev.keys.seqWait = func(keys ...key.Code) time.Duration {
		if ev.menu != nil && len(keys) == 1 {
			return ev.keys.escInitialTimeout
		}
		if len(keys) == 1 {
			// The Esc ends a numeric argument as it comes, before the
			// rest of its sequence, as readline's loop of the argument
			// reads it alone (D164).
			l.EndArgAt(keys[0])
		}
		return l.SeqWait(keys...)
	}
	defer func() { ev.keys.seqWait = nil }()
	ev.keys.woken = func() bool { return ev.wokenInSequence(e, l) }
	defer func() { ev.keys.woken = nil }()
	if ev.hasNext {
		// operate-and-get-next asked for this line to start with a history
		// line.
		l.StartWith(ev.next)
		ev.showLine(e, l)
		ev.refresh(e)
	}
	if ev.hasInitial {
		// The program asked for the line to start with text, as bash's
		// read -e -i does. It goes in as though it were typed, so that an
		// undo takes it back out (D73).
		l.Insert(ev.initial)
		ev.initial, ev.hasInitial = "", false
		ev.showLine(e, l)
		ev.refresh(e)
	}
	defer func() {
		ev.lastSearch = l.SearchString()
		ev.viMode = l.Mode() != "emacs"
		ev.next, ev.hasNext = "", false
		if pos, ok := l.NextLine(); ok {
			ev.next, ev.hasNext = hist.Entry(pos)
		}
	}()
	bells := 0
	asked := false
	stale := false
	defer func() { ev.lineStale = stale }()
	// A prompt of the line's own, such as that of incremental search, is
	// drawn in place of the program's (D45).
	promptText, marker, shownPrompt := e.PromptText, ev.promptMarker, ""
	defer func() {
		e.PromptText, ev.promptMarker = promptText, marker
		ev.holdWidth, ev.ownPrompt, ev.promptAfter = false, false, ""
		ev.searchHead, ev.searching = "", false
	}()
	// showPrompt makes p the prompt that the line is drawn with, in place of
	// the program's or after it, and the program's own when p is empty. It
	// reports whether that changed the prompt or the mode string.
	showPrompt := func(p string) bool {
		changed := false
		if p != shownPrompt {
			shownPrompt = p
			e.PromptText, ev.promptMarker = promptText, marker
			ev.holdWidth, ev.ownPrompt, ev.promptAfter = false, p != "", ""
			switch {
			case p != "" && l.PromptFollows():
				// The prompt of a non-incremental search, such as the :
				// of M-p, goes after the program's prompt, or after the
				// prompt of the row, as bash 5.3 writes it after PS1 or
				// PS2 (backlog item 161). On a terminal that draws rows,
				// the prompt of a row after the first is in the text that
				// showLine gives the editor (D165).
				ev.heldWidth, ev.holdWidth = ev.firstWidth(e), true
				ev.ownPrompt, ev.promptAfter = false, p
				if ev.searchHead == "" {
					ev.promptMarker = marker + p
				}
			case p != "":
				// The rows after the first stay where they were, under the
				// program's prompt. Before, they lined up under the prompt
				// of the search, which is wider, so that a row moved right
				// as the search found an entry of several rows.
				ev.heldWidth, ev.holdWidth = ev.firstWidth(e), true
				e.PromptText, ev.promptMarker = p, ""
			}
			changed = true
		}
		// The mode string follows the editing mode. A prompt of the line's
		// own, such as that of a search, is drawn without it.
		m := ev.modeStringFor(l.Mode())
		if shownPrompt != "" {
			m = ""
		}
		if m != ev.modeString {
			ev.modeString, changed = m, true
		}
		return changed
	}
	// bash draws each step of a numeric argument as its loop shows it, also
	// while the key that ends the argument has yet to run (D164). rline
	// draws each step, as bash does, also while keys wait, in one row and
	// on a terminal that draws rows. The maintainer chose rows too on 2026-12-06.
	// No step is drawn while a Ctrl-C waits (D122). A hint of the hinter stays
	// on the screen in each step, as it stays while the argument is typed.
	l.SetArgSteps(func(p string) {
		switch {
		case ev.released || ev.menu != nil:
			return
		case ev.keys.interruptWaits():
			return
		}
		showPrompt(p)
		suggested := ev.suggested
		e.Hint.Reset()
		e.Hint.WriteString(ev.suggestion)
		ev.suggested = ev.suggestion != ""
		ev.refresh(e)
		e.Hint.Reset()
		ev.suggested = suggested
		stale = false
	})
	for {
		if err := ev.runAtPrompt(e, l); err != nil {
			// What ran at the prompt ended the line (D94).
			return key.EventStop
		}
		ev.term.flush()
		c := ev.nextKey(e, l)
		if ev.promptErr != nil {
			// What ran at the prompt, while the decoder waited for the rest
			// of a key sequence, ended the line (D94).
			return key.EventStop
		}
		// A change of size ends the wait for a key with no key, and the line
		// is drawn again at once, as bash 5.3 draws it on SIGWINCH. On
		// Windows the event of the console for a new size ends the wait. The
		// C only notes the change, because its read starts again after the
		// signal, and draws at the next key (docs/PORT.md).
		if ev.keys.resizeEvent() {
			ev.resize(e)
		}
		// The hint is dropped after a possible resize, so that the resize
		// measures the rows the hint was drawn on. A hint of the hinter is
		// kept for the command of the key to take (D157).
		hadHint := e.Hint.Len() > 0
		hint, hintHelp, hintDrawn := e.Hint.String(), e.HintHelp.String(), ev.hintDrawn
		suggested := hadHint && ev.suggested
		ev.suggestion = ""
		if suggested {
			ev.suggestion = e.Hint.String()
		}
		e.Hint.Reset()
		e.HintHelp.Reset()
		ev.suggested, ev.hintDrawn = false, false
		// A command of rline's copies the line into the editor itself, so
		// what changed is measured against the line before the key.
		before, beforePoint := l.Text(), l.Point()
		lastBefore := l.Last()
		promptw, _ := ev.promptWidth(e, false)
		l.SetScreen(e.TermW, promptw)
		if stale && ev.drawsBefore(l, c) {
			ev.refresh(e)
			stale = false
		}
		switch {
		case ev.menu != nil:
			// The open menu takes every key, as the C's menu reads every key
			// itself, and pushes back a key that closes it without being
			// used, so that it is read again here (D51).
			ev.menuKey(e, c)
			ev.handLine(e, l)
			continue
		case c == key.CtrlC:
			// Ctrl-C gives the line up (D13). In readline the terminal turns
			// it into a signal, and it is no key. The line stays on the
			// screen as it was last drawn (D122). A hint or the prompt of a
			// search on the screen says that it must be drawn once more.
			stale = stale || hadHint || shownPrompt != ""
			if h := ev.searchHead + ev.promptAfter; ev.searchHead != "" && strings.HasPrefix(ev.drawnText, h) {
				// bash draws the text of a search after PS2 without the
				// prompt of the search, as it draws its own prompt in place
				// of the prompt of a search after PS1 (D165).
				ev.drawnText = ev.searchHead + ev.drawnText[len(h):]
				ev.drawnPos = max(ev.drawnPos-len(ev.promptAfter), len(ev.searchHead))
			}
			if ev.askedRows > 0 {
				// The cursor is after the question. After a resize drew
				// the line again over it, the cursor is in the line, and
				// Ctrl-C ends the line as it ends any line, as bash 5.3
				// does (D136).
				ev.question = l.Asking()
			}
			return c
		case c == key.EventStop:
			return c
		case c == key.None:
			// No key came, as at a signal or a change of size, and the hint
			// stays on the screen for the next one, with its help. The hint
			// may be the hinter's (D157) or a completion.
			e.Hint.WriteString(hint)
			e.HintHelp.WriteString(hintHelp)
			ev.suggested, ev.hintDrawn = suggested, hintDrawn
			continue
		case c == key.EventResize:
			ev.resize(e)
			continue
		case c == key.EventAutoTab:
			if ev.menuAutoTab {
				ev.menuAutoTab = false
				ev.generateCompletions(e, true)
			} else {
				ev.acceptHint(e)
			}
			ev.handLine(e, l)
			continue
		case c == keyTimeout:
			// No key came after keys that are bound and could go on, so
			// they run as they stand (D98).
			c = l.Timeout()
		case c == key.Right && hadHint && !suggested:
			// Right takes a completion hint that is shown, and moves the
			// cursor when none is (D46). The hint of the hinter is taken by
			// forward-char, which Right runs (D157).
			l.Run("rline-accept-hint", c)
		default:
			l.Key(c)
		}
		ev.runPending(l, c, lastBefore)
		ev.showLine(e, l)
		changed := l.Text() != before || l.Point() != beforePoint
		// edited says that the key changed the line or moved the cursor,
		// and kept that forward-word left the rest of a hint to show.
		edited, kept := changed, false
		switch {
		case ev.keepHint != "":
			// forward-word took a word of the hint, and the rest shows at
			// once, with the line that the word changed.
			e.Hint.WriteString(ev.keepHint)
			ev.suggested, ev.hintDrawn, ev.keepHint = true, true, ""
			kept = true
		case ev.suggestion != "" && l.InSequence() && !changed:
			// The Esc of M-f, or a numeric argument, leaves the hint on the
			// screen as it is.
			e.Hint.WriteString(ev.suggestion)
			ev.suggested, ev.hintDrawn, hadHint = true, true, false
		case ev.suggestion != "" && l.Text() == before && !l.Done() && l.Prompt() == "" && l.Asking() == "":
			// A key that moves the cursor and leaves the text as it was
			// leaves the hint of the hinter on the screen, at the end of
			// the line, as fish leaves its suggestion when the cursor
			// moves back into the line. The maintainer chose it (D163). Only at the
			// end does a key take the hint.
			e.Hint.WriteString(ev.suggestion)
			ev.suggested, ev.hintDrawn, hadHint = true, true, false
			kept = true
		}
		// The active region shows until the next command, and its end draws
		// the line again (D107).
		if r := ev.regionOf(l); r != ev.region {
			ev.region, changed = r, true
		}
		// A question, such as whether to list many completions, goes on a
		// row of its own below the line, with the cursor after it, while
		// the line waits for the answer. After the answer the list, or the
		// prompt and the line, go below the question, as bash writes them
		// (D134). In one row, the row shows the question as extra text
		// (D119, D126).
		answered := false
		if q := l.Asking(); q != "" || asked {
			switch {
			case ev.oneRow:
				e.Extra.Clear()
				if q != "" {
					e.Extra.AppendString("[rline-info][!pre]" + q + "[/pre][/]")
				}
				changed = true
			case q != "" && !asked:
				ev.askBelow(e, q)
			case q == "":
				answered = true
				ev.askedRows = 0
			}
			asked = q != ""
			ev.asking = asked
		}
		list, out := l.Listing(), l.Output()
		switch {
		case answered && len(list) == 0:
			// n: the prompt and the line go below the question, or below
			// the cursor when a resize drew the line again over the
			// question (D136).
			ev.term.writeln("")
			ev.writePromptLines()
			e.CurRows, e.CurRow = 1, 0
			ev.dumbFresh()
			changed = true
		case len(list) == 0 && out == "":
		case answered:
			// y: the list goes below the question, and the line below the
			// list. After a resize drew the line again over the question,
			// the cursor is in the line, and the list goes below the last
			// row of the line, as the maintainer chose. bash 5.3 writes the list from
			// the cursor, over the rows of the line below it (D136).
		case ev.oneRow:
			// In one row the list goes below the line as the screen shows
			// it before the key, as bash writes it (D119, D126). Keys that
			// came at once were drawn before the key (D147).
		default:
			// The line is drawn first, so that the line above the list is
			// the one that was typed, even when keys came faster than the
			// line was drawn.
			ev.refresh(e)
		}
		if len(list) > 0 {
			ev.showListing(e, l, list)
			if ev.moreInterrupted {
				return key.CtrlC
			}
		}
		if out != "" {
			ev.showOutput(e, out)
		}
		if showPrompt(l.Prompt()) {
			changed = true
		}
		// Nothing is drawn while more keys are waiting, and the line is drawn
		// once they are all read (D67). This is a departure, because the C
		// draws after every key. On a terminal that draws rows, it also
		// departs from bash 5.3, which draws the steps of a search while
		// keys wait (D125). A key that leaves a numeric argument on the
		// screen is drawn at once, as bash draws it, in one row and on rows
		// (D164). In one row, drawsBefore draws before the next key as bash
		// does (D147).
		stale = stale || changed || hadHint
		// The bell rings before the line is drawn, as bash rings it before
		// it draws what the command changed (D119).
		if n := l.Bells(); n > bells {
			bells = n
			ev.term.bell()
		}
		switch {
		case ev.released:
			// The line was handed off with AcceptAndRelease, and what the
			// command wrote is below it (D85).
		case !stale:
		case ev.keys.pending() && !ev.drawsArgStep(l):
		case l.Last() == "self-insert" && changed:
			ev.refreshHint(e, true)
			stale = false
		case edited && !kept && ev.hinter != nil && shownPrompt == "" && !asked && !l.InSequence():
			// The hinter gives its hint after any key that changes the line
			// or moves the cursor, such as Backspace, a walk of the history
			// or C-e, as fish shows its suggestion whenever the cursor is at
			// the end of the line (D163). programHint asks it only there,
			// because fish showed no suggestion after a deletion in the
			// middle. A character typed in the middle asks it in the case
			// above.
			ev.refreshHint(e, false)
			stale = false
		default:
			ev.refresh(e)
			stale = false
		}
		if l.Done() {
			if l.EOF() {
				return key.CtrlD
			}
			return key.Enter
		}
	}
}

// drawsBefore reports whether the line, which keys that came at once left
// undrawn, is drawn before the key c runs. In one row, on a dumb terminal or
// with horizontal-scroll-mode, bash draws the line after each command while
// keys wait, and only a run of typed characters goes on the screen at once.
// So rline draws before every key, except a character typed after a
// character (D147). A paste of text without bracketed paste is one draw, as
// in bash. Nothing is drawn while a Ctrl-C waits, because the terminal sends
// bash the signal at once, and throws away the keys that came with it
// (D122). On a terminal that draws rows, rline draws once when no key waits
// (D125), except for the steps of a numeric argument (D164).
func (ev *env) drawsBefore(l *readline.Line, c key.Code) bool {
	switch {
	case !ev.oneRow || ev.menu != nil || ev.released:
		return false
	case c == key.CtrlC || c == key.EventStop || c == key.None || c == key.EventResize || c == key.EventAutoTab:
		return false
	case l.Last() == "self-insert" && l.Inserts(c):
		return false
	}
	return !ev.keys.interruptWaits()
}

// drawsArgStep reports whether the line is drawn after a key while more
// keys wait, because the key left a numeric argument on the screen, such as
// the 2 of M-2. bash 5.3.20 drew each step of an argument with all the keys
// in one write, in one row and on a terminal that draws rows, and the
// maintainer chose on 2026-12-06 that rows draw them too (D164). Nothing is
// drawn while a Ctrl-C waits (D122).
//
// The draw comes after the key, and not before the next key as drawsBefore
// draws in one row. The decoder asks how long to wait after an Esc before
// it hands the Esc over, also when the next byte came with it, and then
// EndArgAt draws the line with PS1. The argument must be on the screen
// before that.
func (ev *env) drawsArgStep(l *readline.Line) bool {
	return l.ShowsArg() && !ev.keys.interruptWaits()
}

// startAfterOutput sets the column that the line starts in to the one that
// the program's output left the cursor in (D67). readline leaves such text in
// place, because it moves the cursor from where it is, and psql shows it in
// front of its prompt. The C goes back to the left edge to draw, and the
// prompt drew over the text at the first key. When the prompt would not fit
// on the row, the line starts on the next row. A row that is full needs
// nothing, because the terminal takes the next character to the next row.
func (ev *env) startAfterOutput(e *editor.Editor) {
	// A new line has no prompt on the screen yet (D90).
	ev.drawnPrompt = ""
	col := ev.outCol
	ev.outCol, ev.indent = 0, 0
	if col == 0 || e.TermW <= 0 {
		return
	}
	if col%e.TermW+ev.firstWidth(e) >= e.TermW {
		ev.term.writeln("")
		return
	}
	ev.indent = col % e.TermW
}

// noteOutput follows the column that the program's own output leaves the
// cursor in, so that the next line can start there (D67). An escape sequence
// takes no column. A tab goes to the next stop of eight.
func (ev *env) noteOutput(b []byte) {
	enc := ev.charset()
	for pos := 0; pos < len(b); {
		ofs, w := enc.NextOfs(b, pos)
		if ofs <= 0 {
			break
		}
		switch b[pos] {
		case '\n', '\r':
			ev.outCol = 0
		case '\t':
			ev.outCol += 8 - ev.outCol%8
		case '\b':
			ev.outCol = max(ev.outCol-1, 0)
		default:
			ev.outCol += w
		}
		pos += ofs
	}
}

// editLine reads one line from the terminal. It returns the line, false when
// the user ended the input rather than finishing a line, and the key that
// finished it, which is how the caller tells an abandoned line from an empty
// one.
func (ev *env) editLine(promptText string) (string, bool, key.Code) {
	// Only the last line of the prompt shares a row with the line, and only
	// it is redrawn. The lines before it are written once, here (D71).
	lines, last := splitPrompt(promptText)
	e := &editor.Editor{
		Opts:       ev.opts,
		TermW:      ev.term.width,
		CurRows:    1,
		PromptText: last,
	}
	mode := "emacs"
	if ev.viMode {
		mode = "vi-insert"
	}
	ev.modeString = ev.modeStringFor(mode)
	ev.promptLines = lines
	// horizontal-scroll-mode takes effect when a line starts (D126).
	ev.oneRow = ev.dumb || ev.horizontalScroll()
	// The row of a new line starts with the line (D139).
	ev.rowFloor, ev.rowBreakNew, ev.dumbShown = 0, false, dumbState{}
	// rowPrompt can answer differently for the next line, as when the
	// program changed its PROMPT2 (D96).
	ev.hasRowPrompts = false
	// What RunAtPrompt asked for while no line was read runs before the
	// prompt is drawn (D87), and an error from it ends the line before the
	// prompt (D94).
	if ev.runQueued() != nil {
		return "", false, key.EventStop
	}
	if lines != "" {
		// The prompt starts where the program's output left the cursor, as
		// readline's does, and its last line starts at the left edge.
		ev.writePromptLines()
		ev.outCol = 0
	}
	ev.startAfterOutput(e)
	if ev.oneRow {
		// The prompt shows in the row that the line scrolls in (D119,
		// D126).
		ev.dumbShown = dumbState{}
		ev.refresh(e)
	} else {
		ev.writePrompt(e, 0, "", false)
		// A prompt wider than the terminal leaves the cursor rows below
		// where it started.
		e.CurRow = ev.promptRows(e)
		e.CurRows = e.CurRow + 1
	}

	ev.drawnText, ev.drawnPos = e.Input.String(), e.Pos
	c := ev.runEditLoop(e)

	drawnPos := e.Pos
	if !ev.oneRow {
		e.CursorToEnd()
	}
	switch {
	case ev.released || ev.promptErr != nil:
		// A line that a command handed off with AcceptAndRelease is drawn
		// already, above what the command wrote (D85). A line that what ran
		// at the prompt ended is off the screen (D94).
	case c == key.CtrlC:
		ev.interrupt(e)
	case ev.oneRow:
		// In one row the cursor stays where it is, and the newline goes
		// there, as bash writes it (D119, D126). A line that is not drawn
		// as it stands is drawn first, and a draw of a line that is changes
		// nothing. A highlighted brace goes, as D89 takes it away.
		was := ev.braceMatching
		ev.braceMatching = false
		ev.refresh(e)
		ev.braceMatching = was
	case ev.lineStale || ev.bracesShown(e, drawnPos):
		// One last draw, without brace matching, so no brace is left
		// highlighted on the finished line. A line that is not drawn as it
		// stands, because keys came faster, is drawn too.
		was := ev.braceMatching
		ev.braceMatching = false
		ev.refresh(e)
		ev.braceMatching = was
	default:
		// The line on the screen is the finished line, so the cursor only
		// moves to its end, as readline moves it, and nothing is written
		// again (D89).
		ev.moveToEnd(e)
	}

	line, ok := e.Input.String(), true
	switch {
	case (c == key.CtrlD && e.Input.Length() == ev.rowFloor) || c == key.EventStop:
		// Ctrl-D on an empty row after a newline that Enter put in ends the
		// input, as readline gave bash the end of the input on an empty
		// line after PS2 (D143).
		line, ok = "", false
	case c == key.CtrlC:
		// The line stays on the screen, and no text comes back from it.
		line = ""
	}
	// The line comes back as it was typed, also from a terminal that does
	// not send UTF-8, as readline gives it back. isocline drops from it
	// what such a terminal cannot show (D111).

	// The line goes in after the entries that the program added while it
	// was read, as bash adds a line after what history -s added from a trap
	// at its prompt. With WithManualHistory nothing goes in (D72). An empty
	// line never goes in, nor a line that Ctrl-C gave up. A line of one
	// character goes in only with WithHistoryControl, as bash keeps every
	// line that is not empty, a line of spaces too (D103). The control and
	// the filter decide about the rest (D99). Before D99 the line went in
	// and came out again, and so a line given up with Ctrl-C took an
	// earlier copy of itself out of the history.
	shortest := 2
	if ev.history.everyLine {
		shortest = 1
	}
	if !ev.manualHistory && ok && c != key.CtrlC && e.Input.Length() >= shortest {
		ev.history.add(e.Input.String())
	}
	// What went into the history since the last write is appended to the
	// file under its lock, as history -a appends it in bash (D159).
	_ = ev.history.sync()
	return line, ok, c
}

// interrupt leaves a line that Ctrl-C gave up on the screen as bash 5.3
// leaves it (D122). The line stays as the last draw showed it, and keys
// typed after that draw are not drawn, because the terminal throws them
// away when it sends bash the signal. ^C goes where the cursor is, over the
// text after it, unless an inputrc file turns echo-control-characters off.
// Then the cursor goes to the left edge of the last row of the line, so that
// the newline goes below the whole line.
func (ev *env) interrupt(e *editor.Editor) {
	if ev.moreInterrupted {
		// The cursor is after --More--, below the list, and bash writes ^C
		// there.
		ev.moreInterrupted = false
		if ev.echoControlCharacters() {
			ev.term.write("^C")
		}
		return
	}
	question := ev.question
	ev.question = ""
	if question != "" && !ev.oneRow {
		// The question is on a row of its own, with the cursor after it,
		// and ^C goes after it, as bash writes it (D134). In one row the
		// cursor is after the question too (D119, D126).
		if ev.echoControlCharacters() {
			ev.term.write("^C")
		}
		return
	}
	e.Input.Replace(ev.drawnText)
	e.Pos = ev.drawnPos
	if ev.oneRow {
		// A newline that Enter put in after the last draw is not on the
		// screen, and the row stays where the screen shows it (D139).
		ev.rowFloor, ev.rowBreakNew = ev.dumbShown.start, false
	}
	if ev.oneRow || ev.lineStale || ev.bracesShown(e, e.Pos) {
		// A hint, a highlighted brace or the prompt of a search goes, as
		// D89 takes them away from a finished line, and bash draws its own
		// prompt in place of the prompt of the search. In one row
		// this draws nothing unless the screen shows something else.
		was := ev.braceMatching
		ev.braceMatching = false
		ev.refresh(e)
		ev.braceMatching = was
	}
	if ev.echoControlCharacters() {
		ev.term.write("^C")
	}
	if ev.oneRow {
		// The line is in one row (D119, D126).
		return
	}
	// bash counts the rows from where the cursor was before ^C, and so does
	// rline. When the cursor was in the last column, the terminal took the
	// C to the next row, and so bash leaves an empty row below the line.
	// rline does the same. When the line goes on below the screen, bash
	// goes down to the row below the last row that the screen shows, and
	// the screen scrolls one row, which stays empty. bash 5.3.20 did so on
	// 2026-12-02, and rline does the same (D134).
	last := min(e.CurRows-1, shownTop(e, ev.term.height)+ev.term.height)
	if n := last - e.CurRow; n > 0 {
		ev.term.write(strings.Repeat("\n", n) + "\r")
		e.CurRow = last
	}
}

// askBelow writes the question q on a row of its own below the line, with the
// cursor after it, as bash writes it. The line is drawn first, so that the
// line above the question is the one that was typed. Until the answer, a
// draw writes nothing, and the cursor stays after the question (D134).
func (ev *env) askBelow(e *editor.Editor, q string) {
	ev.refresh(e)
	ev.term.down(e.CurRows - 1 - e.CurRow)
	ev.term.writeln("")
	ev.term.write(q)
	ev.term.flush()
	ev.askedRows = e.CurRows
	e.CurRows, e.CurRow, e.TopRow = 1, 0, 0
}

// resizeAtQuestion draws the line again over the question after a change of
// size, as bash 5.3 does while the question waits for its answer. bash clears
// the row of the question, and the rows above it, as many as the line had
// below its first row. It draws the prompt and the line from the top one,
// with the cursor where it was in the line. The question still waits, and
// the answer goes on from the cursor in the line. bash 5.3.20 did so on
// 2026-12-02 for a change of the width or of the rows (D136).
func (ev *env) resizeAtQuestion(e *editor.Editor) {
	e.TermW = ev.term.width
	ev.term.write("\r\x1b[K" + strings.Repeat("\r\x1b[A\x1b[K", ev.askedRows-1) + "\r")
	ev.askedRows = 0
	e.CurRows, e.CurRow, e.TopRow = 1, 0, 0
	ev.drawnPrompt = ""
	ev.refresh(e)
}

// lineVars returns the variables of readline for the line: those from the
// terminfo entry of the terminal, with those of the inputrc file over them
// (D55).
func (ev *env) lineVars() map[string]any {
	vars := ev.localeVars()
	maps.Copy(vars, ev.termVars)
	maps.Copy(vars, ev.vars)
	return vars
}

// echoControlCharacters reports whether readline's echo-control-characters
// is on, which it is unless an inputrc file turns it off.
func (ev *env) echoControlCharacters() bool {
	on, ok := ev.vars["echo-control-characters"].(bool)
	return on || !ok
}

// bracketedPaste reports whether a line is read in bracketed paste mode. It
// is, as in readline, unless an inputrc file turns enable-bracketed-paste off
// or the output is not a terminal (D66). On a dumb terminal it is off unless
// an inputrc file turns it on (D119).
func (ev *env) bracketedPaste() bool {
	on, ok := ev.lineVars()["enable-bracketed-paste"].(bool)
	return (on || !ok) && !ev.term.passThrough
}

// --------------------------------------------------------------------------
// editlinehelp.go

// The help screen: the list of keys the editor understands, drawn below the
// line when F1 is pressed.
//
// Three of the rows name a different key on macOS, and those live in
// sys_darwin.go and sys_nondarwin.go, because the C chooses them at compile
// time (D114).
//
// Ported from isocline/src/editline_help.c.

// helpRow is one line of the help. An empty keys field makes the text a
// heading rather than a description.
type helpRow struct {
	keys string
	text string
}

// helpKeyWidth is how wide the key column is. Anything longer pushes its
// description along rather than being cut.
const helpKeyWidth = 13

// helpRows is the whole table, in the order it is drawn.
func helpRows() []helpRow {
	rows := []helpRow{
		{"", "Navigation:"},
		{"left,^b", "go one character to the left"},
		{"right,^f", "go one character to the right"},
		{"up", "go one row up, or back in the history"},
		{"down", "go one row down, or forward in the history"},
		{helpPrevWord, "go to the start of the previous word"},
		// The missing "of" is in the C.
		{helpNextWord, "go to the end the current word"},
		{"home,^a", "go to the start of the current line"},
		{"end,^e", "go to the end of the current line"},
		{"pgup,^home", "go to the start of the current input"},
		{"pgdn,^end", "go to the end of the current input"},
		{"alt-m", "jump to matching brace"},
		{"^p", "go back in the history"},
		{"^n", "go forward in the history"},
		{"^r,^s", "search the history starting with the current word"},
		{"", ""},

		{"", "Deletion:"},
		{"del,^d", "delete the current character"},
		{"backsp,^h", "delete the previous character"},
		{"^w", "delete to preceding white space"},
		{"alt-backsp", "delete to the start of the current word"},
		{"alt-d", "delete to the end of the current word"},
		{"^u", "delete to the start of the current line"},
		{"^k", "delete to the end of the current line"},
		{"esc", "delete the current input, or done with empty input"},
		{"", ""},

		{"", "Editing:"},
		{"enter", "accept current input"},
	}
	rows = append(rows, helpNewlineRows...)
	return append(rows,
		helpRow{"^l", "clear screen"},
		helpRow{"^t", "swap with previous character (move character backward)"},
		helpRow{"^z,^_", "undo"},
		helpRow{"^y", "redo"},
		helpRow{"tab", "try to complete the current input"},
		helpRow{"", ""},

		helpRow{"", "In the completion menu:"},
		helpRow{"enter,left", "use the currently selected completion"},
		helpRow{"1 - 9", "use completion N from the menu"},
		helpRow{"tab,down", "select the next completion"},
		helpRow{"shift-tab,up", "select the previous completion"},
		helpRow{"esc", "exit menu without completing"},
		helpRow{"pgdn,^j", "show all further possible completions"},
		helpRow{"", ""},

		helpRow{"", "In incremental history search:"},
		helpRow{"enter", "use the currently found history entry"},
		helpRow{"backsp,^z", "go back to the previous match (undo)"},
		helpRow{"tab,^r", "find the next match"},
		helpRow{"shift-tab,^s", "find an earlier match"},
		helpRow{"esc", "exit search"},
		// A space rather than nothing, so this draws a key row with no
		// description rather than a heading. That is what the C has.
		helpRow{" ", ""},
	)
}

// helpBanner is what is printed above the table: what this is, and a drawing
// of which key reaches which part of the line.
func helpBanner() string {
	return "[rline-info]" +
		"Isocline v1.1, copyright (c) 2021-2026 Daan Leijen.\n" +
		"This is free software; you can redistribute it and/or\n" +
		"modify it under the terms of the MIT License.\n" +
		"See <[url]https://github.com/daanx/isocline[/url]> for further information.\n" +
		"We use ^<key> as a shorthand for ctrl-<key>.\n" +
		"\n" +
		"Overview:\n" +
		"\n[ansi-lightgray]" +
		"       home,ctrl-a      cursor     end,ctrl-e\n" +
		"         ┌────────────────┼───────────────┐    (navigate)\n" +
		helpOverviewArrows +
		"         │        ┌───────┼──────┐        │    ctrl-r   : search history\n" +
		"         ▼        ▼       ▼      ▼        ▼    tab      : complete word\n" +
		"  prompt> [ansi-darkgray]it's the quintessential language[/]     shift-tab: insert new line\n" +
		"         ▲        ▲              ▲        ▲    esc      : delete input, done\n" +
		"         │        └──────────────┘        │    ctrl-z   : undo\n" +
		"         │   alt-backsp        alt-d      │\n" +
		"         └────────────────────────────────┘    (delete)\n" +
		"       ctrl-u                          ctrl-k\n" +
		"[/ansi-lightgray][/rline-info]\n"
}

// helpLines returns the table as the lines it is printed as, with the markup
// still in. Keeping this apart from the printing is what lets the whole
// table be checked against the C without a terminal.
func helpLines() []string {
	rows := helpRows()
	lines := make([]string, 0, len(rows))
	for _, row := range rows {
		if row.keys == "" {
			lines = append(lines, fmt.Sprintf("[rline-info]%s[/]\n", row.text))
			continue
		}
		separator := ": "
		if row.text == "" {
			separator = ""
		}
		lines = append(lines, fmt.Sprintf("  [rline-emphasis]%-*s[/][ansi-lightgray]%s%s[/]\n",
			helpKeyWidth, row.keys, separator, row.text))
	}
	return lines
}

// showHelp draws the list of keys below the line.
//
// The line is taken down first and drawn again afterwards, because the help
// is printed where the line was and the editor has to be told the screen
// moved under it.
func (ev *env) showHelp(e *editor.Editor) {
	ev.clear(e)
	ev.bb.println(helpBanner())
	for _, line := range helpLines() {
		ev.bb.print(line)
	}
	// The help has scrolled the line off where the editor thought it was, so
	// the next redraw has to start afresh rather than move a cursor that is
	// no longer there.
	e.CurRows = 0
	e.CurRow = 0
	ev.refresh(e)
}
