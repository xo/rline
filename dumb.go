package rline

import (
	"strings"

	"github.com/xo/rline/ansi"
	"github.com/xo/rline/internal/editor"
	"github.com/xo/rline/internal/readline"
	"github.com/xo/rline/internal/text"
)

// Editing in one row that scrolls sideways: on a dumb terminal (D119), and
// with readline's variable horizontal-scroll-mode on (D126).
//
// A dumb terminal, such as TERM=dumb, has no sequence that moves the cursor
// up or right, and none that clears a row. readline still edits on it, in
// one row of the screen that scrolls sideways, and writes only carriage
// returns, backspaces, spaces and the text. With horizontal-scroll-mode on,
// readline draws the line in the same row on any terminal, and moves the
// cursor right and clears the row with escape sequences. This file draws the
// line in both ways. Every rule here was measured from bash 5.3 on Linux
// amd64, under a pseudo-terminal with TERM=dumb or TERM=xterm, and none is
// ported from readline's C (D47).
//
// Nothing here is from isocline, which does not edit on a dumb terminal and
// has no such mode.

// dumbCell is one column of the row.
type dumbCell struct {
	// text is what is written in the column. The second column of a wide
	// character is empty. What the prompt marks as not shown goes with a
	// column, and takes none.
	text string

	// attr is how the column is shown, and region says that it is in the
	// active region (D107). attr is zero on a dumb terminal, which shows no
	// color. region is set there too, so that the columns of the region are
	// written again when it starts and ends, as bash writes them (backlog
	// item 199).
	attr   ansi.Attr
	region bool
}

// dumbState is what the row shows, which the next draw changes.
type dumbState struct {
	// row holds the columns of the row that the screen shows, from the left
	// edge.
	row []dumbCell

	// col is the column of the cursor.
	col int

	// margin is the column of the row, prompt included, that the left edge
	// of the screen shows.
	margin int

	// start is where the row starts in the text of the line: 0, or after
	// the newline that Enter put in last when the line goes on (D139).
	start int

	// extra says that the screen shows text below the line, such as a
	// question, and that the cursor is at the end of it.
	extra bool

	// below is how many rows below the row show isocline's menu or the
	// inline help of a hint, with horizontal-scroll-mode on (D126).
	below int
}

// dumbFresh says that the cursor is at the left edge of an empty row, as
// after a newline, so that the next draw writes the whole row. The margin
// is worked out again from the left edge of the line, as bash works it out
// after a list of completions and after clear-screen.
func (ev *env) dumbFresh() {
	ev.dumbShown = dumbState{}
}

// breakRow hands to l the newline that Enter put in before the cursor,
// because the function of WithContinue said that the line goes on, or in
// place of a line continuation character. On a terminal that draws rows, l
// gets the whole line, and the rows are one line for its commands (D46). In
// one row, bash 5.3 finishes the line at Enter, writes a newline, and reads
// the next line after PS2 in a row of its own (D139). No key goes back before
// the newline there: Backspace and C-b ring the bell at the start of the row,
// and C-a stays there. So l starts again with the text after the newline, as
// readline starts the next line, and the text before it stays in e only
// (D143). The next draw ends the row and starts a new one after the newline.
// It does not happen at once, because Ctrl-C typed ahead with Enter gives the
// line up as the screen shows it, and bash then wrote no newline (D122).
func (ev *env) breakRow(e *editor.Editor, l *readline.Line) {
	if !ev.oneRow {
		ev.handLine(e, l)
		return
	}
	ev.rowFloor, ev.rowBreakNew = e.Pos, true
	l.Restart(e.Input.String()[e.Pos:])
}

// endRow ends the row that the screen shows at the newline before start, and
// starts the row after it, as bash ends a line at Enter and reads the next
// line in a row of its own (D139). The row is drawn first as it ends,
// without the text after the newline, without a hint and without a
// highlighted brace, as D89 ends a line. Then the newline is written. bash
// also turns bracketed paste off and on between the two lines, and rline
// does not, because the line goes on.
func (ev *env) endRow(e *editor.Editor, start int) {
	ev.rowBreakNew = false
	now, nowPos := e.Input.String(), e.Pos
	hint := e.Hint.String()
	e.Hint.Reset()
	e.Input.Replace(now[:start-1])
	e.Pos = start - 1
	was := ev.braceMatching
	ev.braceMatching = false
	ev.drawRow(e, ev.dumbShown.start)
	ev.braceMatching = was
	e.Input.Replace(now)
	e.Pos = nowPos
	e.Hint.WriteString(hint)
	ev.term.writeln("")
	ev.dumbFresh()
}

// horizontalScroll reports whether readline's variable horizontal-scroll-mode
// is on (D126).
func (ev *env) horizontalScroll() bool {
	on, _ := ev.lineVars()["horizontal-scroll-mode"].(bool)
	return on
}

// dumbCells returns the columns of the prompt and the line together, as the
// row shows them, and the column of the cursor among them. width is how many
// columns the row has. attrs holds the attribute of each byte of the line,
// or is nil when the line is shown plain. start is where the row starts in
// the line. A row that starts after a newline has the mode string and the
// prompt of a row after the first in front of it, as bash wrote the mode
// string and PS2 (D139).
//
// A control character is shown as a caret and a letter, as ^A, and a newline
// as ^J, as readline shows them in one row. bash cuts the line, prompt
// included, into pieces as wide as the row, and a tab goes to the next
// column that is a multiple of eight from the start of the piece that the tab
// starts in. So a tab that starts in the second piece of a row of 19 columns
// ends at the column 27 of the line, and not at 24 (D131).
func (ev *env) dumbCells(e *editor.Editor, width int, attrs []ansi.Attr, start int) ([]dumbCell, int) {
	var cells []dumbCell
	add := func(enc text.Encoding, s []byte, look func(i int) dumbCell) {
		for pos := 0; pos < len(s); {
			c := s[pos]
			cell := look(pos)
			switch {
			case c == '\t':
				for n := 8 - len(cells)%max(width, 1)%8; n > 0; n-- {
					cell.text = " "
					cells = append(cells, cell)
				}
				pos++
				continue
			case c < ' ' || c == 0x7F:
				cell.text = "^"
				cells = append(cells, cell)
				cell.text = string(rune(c ^ 0x40))
				cells = append(cells, cell)
				pos++
				continue
			}
			next, w := enc.NextOfs(s, pos)
			if next <= 0 {
				return
			}
			ch := shownText(enc, string(s[pos:pos+next]), nil)
			switch {
			case w <= 0 && len(cells) > 0:
				// A character of no width, such as a combining mark, goes
				// with the one before it.
				cells[len(cells)-1].text += ch
			case enc.IsOctal(s[pos : pos+next]):
				for i := range len(ch) {
					cell.text = ch[i : i+1]
					cells = append(cells, cell)
				}
			default:
				cell.text = ch
				cells = append(cells, cell)
				cell.text = ""
				for range w - 1 {
					cells = append(cells, cell)
				}
			}
			pos += next
		}
	}
	// What the prompt marks as not shown, between the bytes 1 and 2, such
	// as an escape sequence, takes no column. It goes out with the column
	// before it, or with the first column when nothing is before it, as
	// readline writes it in one row too.
	charset := ev.charset()
	var prompt dumbCell
	if !ev.dumb {
		prompt.attr = ev.bb.style("rline-prompt")
	}
	hidden := ""
	promptText := e.PromptText + ev.promptMarker
	if start > 0 && !ev.ownPrompt {
		promptText, _ = ev.rowPromptOf(e, text.RowCol{Row: 1, RowStart: start})
		promptText += ev.promptAfter
	}
	promptParts(ev.modeString+promptText, func(part string, shown bool) {
		switch {
		case !shown && len(cells) > 0:
			cells[len(cells)-1].text += part
		case !shown:
			hidden += part
		default:
			n := len(cells)
			add(charset, []byte(part), func(int) dumbCell { return prompt })
			if hidden != "" && len(cells) > n {
				cells[n].text = hidden + cells[n].text
				hidden = ""
			}
		}
	})
	b := e.Input.Bytes()
	pos := min(max(e.Pos, 0), len(b))
	look := func(from int) func(int) dumbCell {
		return func(i int) dumbCell {
			var cell dumbCell
			at := from + i
			if at < len(attrs) {
				cell.attr = attrs[at]
			}
			cell.region = at >= ev.region.start && at < ev.region.end
			return cell
		}
	}
	add(e.Input.Encoding(), b[start:pos], look(start))
	cursor := len(cells)
	add(e.Input.Encoding(), b[pos:], look(pos))
	return cells, cursor
}

// dumbMargin returns the column of the line that the left edge of the screen
// shows, so that the cursor at the column cursor is on the screen. width is
// how many columns the row may use, and old is the margin of the last draw.
//
// bash showed these rules. The cursor goes to two thirds of the row when it
// would pass the last column but one. The row starts at the left edge again
// when the cursor is left of that column. When the cursor goes to the left
// edge of the screen or past it, the margin moves back to a multiple of a
// third of the row, left of the cursor.
func dumbMargin(cursor, width, old int) int {
	third := max(width/3, 1)
	phys := cursor - old
	switch {
	case phys > width-2:
		return max(cursor-2*third, 0)
	case cursor < width-2:
		return 0
	case phys < 1:
		return max((cursor-1)/third*third, 0)
	}
	return old
}

// dumbWindow returns the columns of cells that the screen shows from margin,
// in a row of width columns. A < in the first column says that the line goes
// on to the left, and a > in the last that it goes on to the right. Each
// mark is shown as the column that it covers is, as bash showed the < in the
// active region (D126).
//
// readline counts bytes here, and cuts a character of UTF-8 in two at the
// edge of the row. rline counts columns, and keeps each character whole,
// which departs from bash (D119).
func dumbWindow(cells []dumbCell, margin, width int) []dumbCell {
	end := min(len(cells), margin+width)
	row := append([]dumbCell(nil), cells[min(margin, end):end]...)
	if margin > 0 && len(row) > 0 {
		row[0].text = "<"
		// The second column of a wide character whose first column the
		// mark took is a space now.
		if len(row) > 1 && row[1].text == "" {
			row[1].text = " "
		}
	}
	if len(cells) > margin+width && len(row) > 0 {
		last := len(row) - 1
		if row[last].text == "" && last > 0 {
			// The mark takes the second column of a wide character, so the
			// first column is a space.
			row[last-1].text = " "
		}
		row[last].text = ">"
	}
	return row
}

// refreshDumb draws the line in one row. It writes only what changed since
// the last draw, as readline does: the cursor goes back to the first column
// that changed, the row is written from there, what is left of the old row
// is wiped, and the cursor goes to where it belongs. On a dumb terminal
// spaces wipe the old row. With horizontal-scroll-mode, ESC [ K wipes it, and
// the row shows the colors of the line, the active region and a hint, with
// isocline's menu and the inline help below it (D126).
func (ev *env) refreshDumb(e *editor.Editor) {
	was := ev.term.setBufferMode(buffered)
	defer ev.term.setBufferMode(was)
	defer ev.term.flush()

	e.CurRows, e.CurRow, e.TopRow = 1, 0, 0

	// A question goes on the row below the line, and the line is written
	// again on a row of its own after it. On a dumb terminal nothing else
	// shows below the line.
	if e.Extra.Length() > 0 && (ev.dumb || ev.asking) {
		if ev.dumbShown.extra {
			return
		}
		ev.clearBelow()
		extra := &text.Buffer{}
		extra.SetEncoding(e.Extra.Encoding())
		ev.bb.appendTo(e.Extra.String(), extra, nil)
		ev.term.writeln("")
		ev.term.write(strings.TrimRight(extra.String(), "\n"))
		ev.dumbShown.extra = true
		return
	}
	if ev.dumbShown.extra {
		ev.term.writeln("")
		ev.dumbFresh()
	}

	start := ev.rowFloor
	if start > 0 && ev.rowBreakNew {
		ev.endRow(e, start)
	}
	ev.drawRow(e, start)
}

// drawRow draws the row as refreshDumb says. The row starts at the byte
// start of the line.
func (ev *env) drawRow(e *editor.Editor, start int) {
	width := max(e.TermW-1, 1)
	var attrs []ansi.Attr
	var extra *text.Buffer
	if !ev.dumb {
		attrs, extra = ev.rowAttrs(e)
		defer func() {
			ev.hintOut(e)
			e.Attrs.Clear()
			e.AttrsExtra.Clear()
		}()
	}
	cells, cursor := ev.dumbCells(e, width, attrs, start)
	// A row that starts elsewhere in the line has its margin worked out
	// again from its left edge.
	margin := ev.dumbShown.margin
	if start != ev.dumbShown.start {
		margin = 0
	}
	margin = dumbMargin(cursor, width, margin)
	row := dumbWindow(cells, margin, width)
	col := cursor - margin

	old := ev.dumbShown.row
	same := 0
	for same < len(old) && same < len(row) && old[same] == row[same] {
		same++
	}
	// With horizontal-scroll-mode, when the new row is as long as the old
	// one, bash does not write again the columns at its end that did not
	// change.
	end := len(row)
	if !ev.dumb && len(old) == len(row) {
		for end > same && old[end-1] == row[end-1] {
			end--
		}
	}
	at := ev.dumbShown.col
	if same < end || len(old) > len(row) {
		ev.dumbMove(row, at, same)
		at = same
	}
	if same < end {
		ev.writeCells(row[same:end])
		at = end
		if !ev.dumb && end == len(row) && len(cells) > margin+width {
			// After it writes the > at the end of the row, bash goes back
			// to the cursor from the left edge of the row.
			ev.term.write("\r")
			at = 0
		}
	}
	if len(old) > len(row) {
		if ev.dumb {
			ev.term.write(strings.Repeat(" ", len(old)-len(row)))
			at = len(old)
		} else {
			ev.term.clearToEndOfLine()
		}
	}
	ev.dumbMove(row, at, col)
	below := ev.dumbShown.below
	ev.dumbShown = dumbState{row: row, col: col, margin: margin, start: start}
	if !ev.dumb {
		ev.dumbShown.below = ev.drawBelow(e, extra, row, col, below)
	}
}

// rowAttrs returns the attribute of each byte of the line as the row shows
// it with horizontal-scroll-mode, and what shows below the row, or nil. It
// puts the hint into the line, in the style rline-hint, as refresh does, and
// the caller takes it out again (D126).
func (ev *env) rowAttrs(e *editor.Editor) ([]ansi.Attr, *text.Buffer) {
	runHighlight(ev.bb, e.Input.String(), &e.Attrs, ev.highlighter, &ev.highlighted)
	if ev.braceMatching {
		highlightMatchBraces(e.Input.String(), &e.Attrs, e.Pos, ev.opts.MatchPairs,
			ev.bb.style("rline-bracematch"), ev.bb.style("rline-error"))
	}
	ev.hintIn(e)
	var extra *text.Buffer
	if e.Extra.Length() > 0 {
		extra = &text.Buffer{}
		extra.SetEncoding(e.Extra.Encoding())
		if e.HintHelp.Len() > 0 {
			ev.bb.appendTo(e.HintHelp.String(), extra, &e.AttrsExtra)
		}
		ev.bb.appendTo(e.Extra.String(), extra, &e.AttrsExtra)
	}
	var attrs []ansi.Attr
	if ev.highlighter != nil || ev.braceMatching || e.Hint.Len() > 0 {
		attrs = e.Attrs.Extend(e.Input.Length())
	}
	return attrs, extra
}

// drawBelow draws extra on the rows below the row, wipes the rows that the
// last draw used below it and this one does not, and puts the cursor back in
// the row at the column col. row holds the columns of the row. before is how
// many rows the last draw used below the row. It returns how many rows extra
// takes (D126).
func (ev *env) drawBelow(e *editor.Editor, extra *text.Buffer, row []dumbCell, col, before int) int {
	rows := 0
	if extra != nil {
		rows, _ = ev.rowColAt(extra, e.TermW, 0, 0, 0)
	}
	if rows == 0 && before == 0 {
		return 0
	}
	ev.term.writeln("")
	if rows > 0 {
		ev.refreshRows(e, extra, &e.AttrsExtra, 0, 0, true, 0, rows-1, activeRegion{})
	} else {
		ev.term.clearToEndOfLine()
	}
	for at := max(rows, 1); at < before; at++ {
		ev.term.writeln("")
		ev.term.clearToEndOfLine()
	}
	ev.term.up(max(rows, before))
	ev.term.startOfLine()
	ev.dumbFromEdge(row, col)
	return rows
}

// clearBelow wipes the rows below the row that isocline's menu or the inline
// help used, and leaves the cursor where it was.
func (ev *env) clearBelow() {
	if ev.dumbShown.below == 0 {
		return
	}
	for range ev.dumbShown.below {
		ev.term.writeln("")
		ev.term.clearToEndOfLine()
	}
	ev.term.up(ev.dumbShown.below)
	ev.term.startOfLine()
	// Each caller next ends the row, clears it or draws it again from the
	// left edge, so this column is not seen, and ESC [ C serves in every
	// locale (D138).
	ev.dumbRight(ev.dumbShown.col)
	ev.dumbShown.below = 0
}

// writeCells writes the columns of the row. On a dumb terminal they go out
// as they are, with what the prompt marks as not shown. With
// horizontal-scroll-mode each column is written in its attribute, and the
// active region between its two colors, as writeRow writes them.
func (ev *env) writeCells(cells []dumbCell) {
	if ev.dumb {
		var sb strings.Builder
		for _, c := range cells {
			sb.WriteString(c.text)
		}
		ev.term.writeRaw(sb.String())
		return
	}
	for i := 0; i < len(cells); {
		j := i + 1
		for j < len(cells) && cells[j].region == cells[i].region {
			j++
		}
		var sb strings.Builder
		var attrs []ansi.Attr
		for _, c := range cells[i:j] {
			sb.WriteString(c.text)
			for range len(c.text) {
				attrs = append(attrs, c.attr)
			}
		}
		if cells[i].region {
			ev.term.writeRaw(ev.region.startColor)
			ev.term.write(sb.String())
			ev.term.writeRaw(ev.region.endColor)
		} else {
			ev.term.writeFormatted(sb.String(), attrs)
		}
		i = j
	}
}

// dumbMove moves the cursor on the row from the column from to the column to.
// A move right is ESC [ C for each column with horizontal-scroll-mode, or
// the columns written again on a terminal that does not send UTF-8 (D138).
//
// A move left is a backspace for each column, or a carriage return and a
// move right from the left edge when that is shorter, as bash chose: when
// the column it goes to, and one more, is less than the number of columns it
// moves. A move to the left edge is a carriage return, also from the column
// after it, as bash 5.3.20 wrote it (D147).
func (ev *env) dumbMove(row []dumbCell, from, to int) {
	switch {
	case to == from:
	case to > from && ev.dumb:
		ev.term.write("\r")
		ev.writeCells(row[:min(to, len(row))])
	case to > from && ev.rightByText():
		ev.writeCells(row[min(from, len(row)):min(to, len(row))])
	case to > from:
		ev.dumbRight(to - from)
	case to == 0 || to+1 < from-to:
		ev.term.write("\r")
		if ev.dumb && to > 0 {
			// A dumb terminal has no way to move right but to write what
			// is there again, so a move right is a carriage return and the
			// row up to the column.
			ev.term.write("\r")
			ev.writeCells(row[:min(to, len(row))])
		} else {
			ev.dumbFromEdge(row, to)
		}
	default:
		ev.term.write(strings.Repeat("\b", from-to))
	}
}

// dumbFromEdge moves the cursor from the left edge of the row to the column
// col with horizontal-scroll-mode. row holds the columns of the row.
func (ev *env) dumbFromEdge(row []dumbCell, col int) {
	if ev.rightByText() {
		ev.writeCells(row[:min(col, len(row))])
		return
	}
	ev.dumbRight(col)
}

// rightByText reports whether a move right in the row writes the columns
// again, and not ESC [ C. bash 5.3 wrote the columns again in the C locale,
// in POSIX and in Latin-1, with or without a byte above 0x7f in the row, and
// ESC [ C in UTF-8. In a locale of single bytes, the terminal decides how
// many columns a byte above 0x7f takes, and a terminal that reads UTF-8 shows
// the two bytes of é in one column. The cursor then stays where the terminal
// put it (D138).
func (ev *env) rightByText() bool {
	return !ev.ttyIsUTF8()
}

// dumbRight moves the cursor n columns right with horizontal-scroll-mode,
// with ESC [ C for each column, as bash moves it in UTF-8.
func (ev *env) dumbRight(n int) {
	if n > 0 {
		ev.term.write(strings.Repeat(ansi.CSI+"C", n))
	}
}

// clearDumb wipes the row that the line is on, and the rows below it, and
// leaves the cursor at its left edge.
func (ev *env) clearDumb() {
	if ev.dumb {
		n := len(ev.dumbShown.row)
		ev.term.write("\r" + strings.Repeat(" ", n) + "\r")
	} else {
		ev.clearBelow()
		ev.term.clearLine()
	}
	ev.dumbFresh()
}

// resizeDumb draws the row again at the new width, as bash does after the
// terminal changes size: it wipes the row and writes it again from the left
// edge, with the margin worked out from the left edge of the line. On a dumb
// terminal, spaces as wide as the new row wipe it.
//
// With horizontal-scroll-mode, bash 5.3 uses every column of the terminal
// for the row after a resize, and one less before the first resize. rline
// keeps the row one column narrower than the terminal, as before the resize,
// which departs from bash. The maintainer chose this on 2026-12-01 (D126,
// D132).
func (ev *env) resizeDumb(e *editor.Editor) {
	ev.term.write("\r")
	if ev.dumb {
		ev.term.write(strings.Repeat(" ", max(e.TermW-1, 0)))
	} else {
		ev.clearBelow()
		ev.term.clearToEndOfLine()
	}
	ev.term.write("\r")
	ev.dumbFresh()
	ev.refresh(e)
}

// setDumb readies the session for a dumb terminal (D119). It shows no color,
// so no escape sequence is written. Bracketed paste mode and the active
// region are off, as readline turns enable-bracketed-paste and
// enable-active-region off there, and an inputrc file can still turn them
// on. bash 5.3.20 showed both off in bind -v with TERM=dumb on 2026-12-06,
// and a search of the history then put the cursor at the start of the line
// that it found (backlog item 196). What rline draws below the line or in it, which needs the cursor to
// move up or right, is off: hints, the inline help and isocline's
// completion menu. Brace matching and the highlighter show nothing, because
// the draw shows no color.
func (ev *env) setDumb() {
	ev.dumb = true
	ev.term.color = false
	if ev.termVars == nil {
		ev.termVars = map[string]any{}
	}
	ev.termVars["enable-bracketed-paste"] = false
	ev.termVars["enable-active-region"] = false
	ev.hints = false
	ev.inlineHelp = false
	ev.completionMenu = false
}
