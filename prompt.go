// Reading one line: drawing it, the hint, resizing, the key dispatch, the
// loop, and the help screen it can open.
//
// Ported from isocline/src/editline.c and editline_help.c.

package rline

import (
	"errors"
	"fmt"
	"io"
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

	// What the editor draws from.
	history     *history
	completions *completions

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

	// highlighter marks up the line, and may be nil.
	highlighter Highlighter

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

	// keepInterrupted leaves a line that Ctrl-C gave up on the screen, with
	// ^C after it (D52).
	keepInterrupted bool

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

	// lineStale says that the edit loop ended with the line not drawn as it
	// stands (D89).
	lineStale bool

	// drawnPrompt is the first row of the prompt as the screen shows it, or
	// empty when it is not known to be there. A draw then moves the cursor
	// past the prompt and does not write it again, as readline does (D90).
	// promptEachDraw writes it on every draw, as the C does, for the tests
	// that replay the bytes that the C wrote.
	drawnPrompt    string
	promptEachDraw bool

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
}

// promptWidth returns how wide the prompt is on the first row, and on the rows
// after it.
//
// The continuation prompt is padded out to line up under the first one, unless
// that is turned off or it is already wider.
func (ev *env) promptWidth(e *editor.Editor, inExtra bool) (int, int) {
	if inExtra {
		return 0, 0
	}
	promptw := ev.firstWidth(e)
	cmarkerw := shownWidth(ev.cpromptMarker)
	if ev.rowPrompt != nil {
		// Every row after the first is as wide as the widest of their
		// prompts, so that the layout has one width for them (D96).
		_, w := ev.rowPromptsFor(e.Input.String())
		cmarkerw = max(cmarkerw, w)
	}
	cpromptw := ev.alignWidth(e)
	if !ev.multilineIndent || cpromptw < cmarkerw {
		cpromptw = cmarkerw
	}
	// The first row starts where the program's output left the cursor. The
	// rows after it start at the left edge, as psql's do.
	return ev.indent + promptw, cpromptw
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
		ev.rowPromptW = max(ev.rowPromptW, shownWidth(p))
	}
	ev.rowPromptText, ev.hasRowPrompts = s, true
	return ev.rowPrompts, ev.rowPromptW
}

// firstWidth returns how many columns the prompt takes in front of the first
// row: the mode string, the prompt text and the marker.
func (ev *env) firstWidth(e *editor.Editor) int {
	return shownWidth(ev.modeString) + shownWidth(e.PromptText) + shownWidth(ev.promptMarker)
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
		if ev.drawnPrompt == whole && !ev.promptEachDraw {
			// The prompt is on the screen already (D90).
			ev.term.right(ev.firstWidth(e))
			return
		}
		defer func() { ev.drawnPrompt = whole }()
		ev.writeModeString()
	}
	// The prompt and its markers are plain text, as everything a Session
	// writes is, so a bracket in them is not a tag (D67). An escape sequence
	// in them goes to the terminal as it is.
	ev.bb.styleOpen("rline-prompt")
	if row == 0 {
		ev.writeShown(e.PromptText)
		marker = ev.promptMarker
	} else {
		// Pad the marker out to the width of the rows after the first, so
		// the text lines up under the first row, or under the widest prompt
		// of a row (D96).
		if marker == "" {
			marker = ev.cpromptMarker
		}
		_, cpromptw := ev.promptWidth(e, false)
		if w := shownWidth(marker); w < cpromptw {
			ev.term.writeRepeat(" ", cpromptw-w)
		}
	}
	ev.writeShown(marker)
	ev.bb.styleClose("")
}

// writePromptLines writes the lines of the prompt that come before its last
// line, when it has more than one. readline writes them again whenever it
// draws the whole prompt again, as after a list of completions or a clear of
// the screen, and so does rline (D71).
func (ev *env) writePromptLines() {
	// The prompt is drawn again after the lines (D90).
	ev.drawnPrompt = ""
	if ev.promptLines == "" {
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
func shownWidth(s string) int {
	w := 0
	promptParts(s, func(part string, shown bool) {
		if shown {
			w += text.StrWidth([]byte(part))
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

// writeModeString writes the mode string in front of the prompt. It goes
// straight to the terminal and not through the markup, because a bracket in
// an escape sequence is not a tag. rline sends no sequence of its own, so a
// cursor shape set here stays until the mode string changes it (D53).
func (ev *env) writeModeString() {
	ev.writeShown(ev.modeString)
}

// refreshRows draws the rows of text between firstRow and lastRow.
func (ev *env) refreshRows(e *editor.Editor, input *text.Buffer, attrs *ansi.AttrBuf,
	promptw, cpromptw int, inExtra bool, firstRow, lastRow int,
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
		full := ev.noWrapMark && startWidth+text.StrWidth([]byte(rowText)) >= e.TermW
		if attrs == nil || (ev.highlighter == nil && !ev.braceMatching) {
			ev.term.write(rowText)
		} else {
			all := attrs.Extend(rowStart + rowLen)
			ev.term.writeFormatted(rowText, all[rowStart:rowStart+rowLen])
		}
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

// refresh draws the whole line, the hint inside it and anything shown below
// it, and puts the cursor back where it belongs.
func (ev *env) refresh(e *editor.Editor) {
	promptw, cpromptw := ev.promptWidth(e, false)

	runHighlight(ev.bb, e.Input.String(), &e.Attrs, ev.highlighter)
	if ev.braceMatching {
		highlightMatchBraces(e.Input.String(), &e.Attrs, e.Pos, ev.opts.MatchPairs,
			ev.bb.style("rline-bracematch"), ev.bb.style("rline-error"))
	}

	// The hint goes into the line itself while it is drawn, and comes back out
	// at the end, so that everything below measures it as part of the text.
	if e.Hint.Len() > 0 {
		e.Attrs.InsertAt(e.Pos, e.Hint.Len(), ev.bb.style("rline-hint"))
		e.Input.InsertAt(e.Hint.String(), e.Pos)
	}

	// Anything shown below the line, such as a completion menu.
	var extra *text.Buffer
	if e.Extra.Length() > 0 {
		extra = &text.Buffer{}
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
	rows := rowsInput + rowsExtra

	// Draw at most a screen full, keeping the cursor in view.
	termh := ev.term.height
	firstRow, lastRow := 0, rows-1
	if rows > termh {
		firstRow = max(rc.Row-termh+1, 0)
		lastRow = firstRow + termh - 1
	}
	if firstRow > 0 {
		// The first row, and the prompt in it, are not drawn, and another
		// row takes their place on the screen (D90).
		ev.drawnPrompt = ""
	}

	was := ev.term.setBufferMode(buffered)

	// Go back to the first row of what was drawn last time, and to the
	// column it starts in.
	ev.term.startOfLine()
	ev.term.up(min(e.CurRow, termh-1))
	if firstRow == 0 {
		ev.term.right(ev.indent)
	}

	ev.refreshRows(e, &e.Input, &e.Attrs, promptw, cpromptw, false, firstRow, lastRow)
	if rowsExtra > 0 {
		ev.refreshRows(e, extra, &e.AttrsExtra, 0, 0, true,
			max(firstRow-rowsInput, 0), lastRow-rowsInput)
	}

	// Wipe any rows that were used last time and are not needed now.
	drawn := lastRow - firstRow + 1
	if drawn < termh && rows < e.CurRows {
		for clear := e.CurRows - rows; drawn < termh && clear > 0; clear-- {
			drawn++
			ev.term.writeln("")
			ev.term.clearLine()
		}
	}

	// Put the cursor back where the text says it should be.
	ev.term.startOfLine()
	ev.term.up(firstRow + drawn - 1 - rc.Row)
	ev.term.right(rc.Col + ev.rowStartWidth(&e.Input, rc, promptw, cpromptw))
	ev.term.flush()
	ev.term.setBufferMode(was)

	// Take the hint back out, so the line is what the user typed again.
	e.Input.DeleteAt(e.Pos, e.Hint.Len())
	e.Extra.DeleteAt(0, e.HintHelp.Len())
	e.Attrs.Clear()
	e.AttrsExtra.Clear()

	e.CurRows = rows
	e.CurRow = rc.Row
}

// clear wipes the rows the line is drawn on.
func (ev *env) clear(e *editor.Editor) {
	// The rows go, the prompt with them (D90).
	ev.drawnPrompt = ""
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
	showLine(e, rl)
	ev.clear(e)
	ev.term.up(e.CurRow)
	ev.term.startOfLine()
	ev.term.flush()
	ev.outCol = 0
	ev.term.endRaw(false)
	ev.keys.endRaw()
	err := fn(releasedTerminal{ev: ev})
	ev.term.flush()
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
	showLine(e, rl)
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
	promptw, cpromptw := ev.promptWidth(e, false)
	_, rc := ev.rowColAt(&e.Input, e.TermW, promptw, cpromptw, e.Pos)
	ev.term.down(rc.Row - e.CurRow)
	ev.term.startOfLine()
	ev.term.right(rc.Col + ev.rowStartWidth(&e.Input, rc, promptw, cpromptw))
	e.CurRow = rc.Row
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
	showLine(e, rl)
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
//
// A hint is the rest of the only completion that fits. When more than one
// fits there is nothing to hint at.
func (ev *env) refreshHint(e *editor.Editor) {
	if !ev.hints || ev.hintDelay > 0 {
		// Draw without the hint first, so the line appears at once and the
		// hint follows when it is ready.
		ev.refresh(e)
		if !ev.hints {
			return
		}
	}
	// Asking for two answers is enough: one means there is a hint, and more
	// than one means there is not.
	if ev.completions.generate(e.Input.String(), e.Pos, 2) != 1 {
		if ev.hintDelay <= 0 {
			ev.refresh(e)
		}
		return
	}
	hint, help, ok := ev.completions.hintAt(0)
	if ok {
		e.Hint.Reset()
		e.Hint.WriteString(hint)
		appendHintHelp(e, help)
		if ev.completeAutoTab {
			ev.extendHint(e, hint)
		}
	}
	if ev.hintDelay <= 0 {
		ev.refresh(e)
	}
}

// extendHint keeps completing past the hint while each step has exactly one
// answer, so that a chain of forced completions shows as one hint.
func (ev *env) extendHint(e *editor.Editor, hint string) {
	var sb text.Buffer
	sb.Replace(e.Input.String())
	pos := e.Pos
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
// reports whether it did change.
func (ev *env) resize(e *editor.Editor) bool {
	ev.term.updateDim()
	newW := ev.term.width
	if e.TermW == newW {
		return false
	}
	// The terminal may have moved the rows, the prompt with them (D90).
	ev.drawnPrompt = ""
	promptw, cpromptw := ev.promptWidth(e, false)
	// The hint counts as part of the line while the rows are measured.
	e.Input.InsertAt(e.Hint.String(), e.Pos)
	var extra *text.Buffer
	if e.Extra.Length() > 0 {
		extra = &text.Buffer{}
		if e.HintHelp.Len() > 0 {
			ev.bb.appendTo(e.HintHelp.String(), extra, nil)
		}
		ev.bb.appendTo(e.Extra.String(), extra, nil)
	}
	rowsInput, rc := e.Input.WrappedRowColAtPos(e.TermW, newW, promptw, cpromptw, e.Pos)
	rowsExtra := 0
	if extra != nil {
		rowsExtra, _ = extra.WrappedRowColAtPos(e.TermW, newW, 0, 0, 0)
	}
	rows := rowsInput + rowsExtra
	e.CurRow = rc.Row
	if rows > e.CurRows {
		e.CurRows = rows
	}
	e.TermW = newW
	ev.refresh(e)
	e.Input.DeleteAt(e.Pos, e.Hint.Len())
	return true
}

// readKey waits for the next key, showing the hint if one is pending and the
// user pauses long enough.
func (ev *env) readKey(e *editor.Editor) key.Code {
	if ev.hintDelay <= 0 || e.Hint.Len() == 0 {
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
	}
	return ev.keys.read()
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
	// off, and so does rline (D78).
	if (ok || paste) && !ev.released && ev.promptErr == nil {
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
	hist := ev.readlineHistory()
	l := readline.New(ev.keymap, hist)
	l.SetKeymaps(ev.keymap, ev.viInsert, ev.viCommand)
	l.SetHandler(func(name string, c key.Code) bool { return ev.command(e, l, name, c) })
	l.SetCommandNames(append(rlineOnly(), slices.Sorted(maps.Keys(ev.commands))...))
	l.SetCompleter(ev.candidates)
	l.Configure(ev.lineVars())
	l.SetEditingMode(ev.viMode)
	l.SetSearchString(ev.lastSearch)
	if ev.hasNext {
		// operate-and-get-next asked for this line to start with a history
		// line.
		l.StartWith(ev.next)
		showLine(e, l)
		ev.refresh(e)
	}
	if ev.hasInitial {
		// The program asked for the line to start with text, as bash's
		// read -e -i does. It goes in as though it were typed, so that an
		// undo takes it back out (D73).
		l.Insert(ev.initial)
		ev.initial, ev.hasInitial = "", false
		showLine(e, l)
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
		ev.holdWidth = false
	}()
	for {
		if err := ev.runAtPrompt(e, l); err != nil {
			// What ran at the prompt ended the line (D94).
			return key.EventStop
		}
		ev.term.flush()
		c := ev.readKey(e)
		if ev.keys.resizeEvent() {
			ev.resize(e)
		}
		// The hint is dropped after a possible resize, so that the resize
		// measures the rows the hint was drawn on.
		hadHint := e.Hint.Len() > 0
		e.Hint.Reset()
		e.HintHelp.Reset()
		// A command of rline's copies the line into the editor itself, so
		// what changed is measured against the line before the key.
		before, beforePoint := l.Text(), l.Point()
		lastBefore := l.Last()
		promptw, _ := ev.promptWidth(e, false)
		l.SetScreen(e.TermW, promptw)
		switch {
		case ev.menu != nil:
			// The open menu takes every key, as the C's menu reads every key
			// itself, and pushes back a key that closes it without being
			// used, so that it is read again here (D51).
			ev.menuKey(e, c)
			l.Edit(e.Input.String(), e.Pos)
			continue
		case c == key.CtrlC:
			// Ctrl-C gives the line up (D13). In readline the terminal turns
			// it into a signal, and it is no key. The line is emptied, as
			// isocline empties it, unless the program asked for it to stay
			// on the screen (D52).
			if !ev.keepInterrupted {
				e.Input.Clear()
				e.Pos = 0
			}
			return c
		case c == key.EventStop:
			return c
		case c == key.None:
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
			l.Edit(e.Input.String(), e.Pos)
			continue
		case c == key.Right && hadHint:
			// Right takes a hint that is shown, and moves the cursor when
			// none is (D46).
			l.Run("rline-accept-hint", c)
		default:
			l.Key(c)
		}
		ev.runPending(l, c, lastBefore)
		showLine(e, l)
		changed := l.Text() != before || l.Point() != beforePoint
		// A question, such as whether to list many completions, is shown
		// below the line while the line waits for the answer.
		if q := l.Asking(); q != "" || asked {
			e.Extra.Clear()
			if q != "" {
				e.Extra.AppendString("[rline-info][!pre]" + q + "[/pre][/]")
			}
			asked = q != ""
			changed = true
		}
		list, out := l.Listing(), l.Output()
		if len(list) > 0 || out != "" {
			// The line is drawn first, so that the line above the list is
			// the one that was typed, even when keys came faster than the
			// line was drawn.
			ev.refresh(e)
		}
		if len(list) > 0 {
			ev.showListing(e, list)
		}
		if out != "" {
			ev.showOutput(e, out)
		}
		if p := l.Prompt(); p != shownPrompt {
			shownPrompt = p
			e.PromptText, ev.promptMarker = promptText, marker
			ev.holdWidth = false
			if p != "" {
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
		// Nothing is drawn while more keys are waiting, and the line is drawn
		// once they are all read (D67). This is a departure, because the C
		// draws after every key.
		stale = stale || changed || hadHint
		switch {
		case ev.released:
			// The line was handed off with AcceptAndRelease, and what the
			// command wrote is below it (D85).
		case !stale || ev.keys.pending():
		case l.Last() == "self-insert" && changed:
			ev.refreshHint(e)
			stale = false
		default:
			ev.refresh(e)
			stale = false
		}
		if n := l.Bells(); n > bells {
			bells = n
			ev.term.bell()
		}
		if l.Done() {
			if l.EOF() {
				return key.CtrlD
			}
			return key.Enter
		}
	}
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
	promptw, _ := ev.promptWidth(e, false)
	if col%e.TermW+promptw >= e.TermW {
		ev.term.writeln("")
		return
	}
	ev.indent = col % e.TermW
}

// noteOutput follows the column that the program's own output leaves the
// cursor in, so that the next line can start there (D67). An escape sequence
// takes no column. A tab goes to the next stop of eight.
func (ev *env) noteOutput(b []byte) {
	for pos := 0; pos < len(b); {
		ofs, w := text.NextOfs(b, pos)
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
	ev.writePrompt(e, 0, "", false)

	// The line being typed is always the newest history entry, so that walking
	// back and returning lands on it again.
	ev.history.push("")

	c := ev.runEditLoop(e)

	drawnPos := e.Pos
	e.CursorToEnd()
	switch {
	case ev.released || ev.promptErr != nil:
		// A line that a command handed off with AcceptAndRelease is drawn
		// already, above what the command wrote (D85). A line that what ran
		// at the prompt ended is off the screen (D94).
	case ev.lineStale || c == key.CtrlC || ev.bracesShown(e, drawnPos):
		// One last draw, without brace matching, so no brace is left
		// highlighted on the finished line. A line that is not drawn as it
		// stands, because keys came faster or Ctrl-C emptied it, is drawn
		// too.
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
	if c == key.CtrlC && ev.keepInterrupted && ev.echoControlCharacters() {
		// readline echoes the key that gave the line up after it.
		ev.term.write("^C")
	}

	line, ok := e.Input.String(), true
	if (c == key.CtrlD && e.Input.Length() == 0) || c == key.EventStop {
		line, ok = "", false
	} else if !ev.ttyIsUTF8() {
		line = string(e.Input.DecodeFromLocale())
	}

	switch {
	case ev.manualHistory:
		// Only the entry that stood for the line goes. Replacing it first,
		// as below, would take out an earlier copy of the line (D72).
		ev.history.removeLast()
	default:
		ev.history.update(e.Input.String())
		if !ok || c == key.CtrlC || e.Input.Length() <= 1 {
			// Neither an empty line nor a single character is worth
			// keeping, nor a line that Ctrl-C gave up.
			ev.history.removeLast()
		}
	}
	_ = ev.history.save()
	return line, ok, c
}

// lineVars returns the variables of readline for the line: those from the
// terminfo entry of the terminal, with those of the inputrc file over them
// (D55).
func (ev *env) lineVars() map[string]any {
	if len(ev.termVars) == 0 {
		return ev.vars
	}
	vars := maps.Clone(ev.termVars)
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
// or the output is not a terminal (D66).
func (ev *env) bracketedPaste() bool {
	on, ok := ev.vars["enable-bracketed-paste"].(bool)
	return (on || !ok) && !ev.term.passThrough
}

// --------------------------------------------------------------------------
// editlinehelp.go

// The help screen: the list of keys the editor understands, drawn below the
// line when F1 is pressed.
//
// Three of the rows name a different key on macOS, and those live in
// helpkeys_darwin.go and helpkeys_other.go, because the C chooses them at
// compile time.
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
