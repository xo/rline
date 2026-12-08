package capture

import (
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Terminal is a model of a terminal that reflows its rows when its width
// changes, as VTE, kitty, foot and Windows Terminal do. xterm does not. A
// test reads the bytes of a recording with it as a screen, so that two
// programs can be compared where their bytes differ: the C demo and rline's
// example, or bash and rline.
//
// isocline's resize assumes such a terminal: it works out where the rows of
// its last draw went at the new width, and rline does the same.
//
// It reads printable text, a carriage return, a line feed, a backspace, and
// the CSI sequences that move the cursor, erase, and delete and insert
// characters in a row. It leaves out colors and every other sequence. Each character takes one column, so the bytes that
// it reads must hold no wide character.
type Terminal struct {
	// Truncate makes a change of size cut the rows at the new width, as
	// xterm does, where a terminal that reflows wraps them again.
	Truncate bool

	// cols and rows are the size of the screen.
	cols, rows int

	// lines holds the rows of the screen from the top, with no row below
	// the last one that was written to or that the cursor reached.
	lines []reflowRow

	// row and col are where the cursor is, counted from zero.
	row, col int

	// wrapNext is set when a character went into the last column. The next
	// character goes to the start of the next row, as in xterm.
	wrapNext bool
}

// reflowRow is one row of the screen.
type reflowRow struct {
	cells []rune

	// wrapped reports that the text of the row goes on in the next row,
	// because it reached the last column, and not because of a line feed.
	wrapped bool
}

// NewTerminal returns a terminal of the given size with an empty screen.
func NewTerminal(cols, rows int) *Terminal {
	return &Terminal{cols: cols, rows: rows}
}

// Screen returns what the terminal shows, with no colors.
func (t *Terminal) Screen() Screen {
	s := Screen{Text: make([]string, t.rows), Row: t.row, Col: t.col}
	for i, l := range t.lines {
		s.Text[i] = strings.TrimRight(string(l.cells), " ")
	}
	return s
}

// line returns the row at the cursor, adding empty rows down to it.
func (t *Terminal) line() *reflowRow {
	for len(t.lines) <= t.row {
		t.lines = append(t.lines, reflowRow{})
	}
	return &t.lines[t.row]
}

// down moves the cursor to the next row, and scrolls the screen up by a row
// when it is on the last one.
func (t *Terminal) down() {
	if t.row < t.rows-1 {
		t.row++
		return
	}
	t.line()
	t.lines = append(t.lines[1:], reflowRow{})
}

// put writes one character at the cursor.
func (t *Terminal) put(r rune) {
	if t.wrapNext {
		t.line().wrapped = true
		t.down()
		t.col = 0
		t.wrapNext = false
	}
	l := t.line()
	for len(l.cells) <= t.col {
		l.cells = append(l.cells, ' ')
	}
	l.cells[t.col] = r
	if t.col == t.cols-1 {
		t.wrapNext = true
		return
	}
	t.col++
}

// eraseRight erases the row from the cursor to its end. The text of the row
// no longer goes on in the next row.
func (t *Terminal) eraseRight() {
	if t.row >= len(t.lines) {
		return
	}
	l := &t.lines[t.row]
	l.cells = l.cells[:min(t.col, len(l.cells))]
	l.wrapped = false
}

// Write reads the bytes that a program wrote. It satisfies io.Writer, and
// never fails.
func (t *Terminal) Write(b []byte) (int, error) {
	t.read(string(b))
	return len(b), nil
}

// read reads the bytes that a program wrote.
func (t *Terminal) read(s string) {
	for i := 0; i < len(s); {
		switch c := s[i]; {
		case c == '\r':
			t.col, t.wrapNext = 0, false
			i++
		case c == '\n':
			t.down()
			t.wrapNext = false
			i++
		case c == '\b':
			t.col, t.wrapNext = max(t.col-1, 0), false
			i++
		case c == 0x1b && i+1 < len(s) && s[i+1] == '[':
			j := i + 2
			for j < len(s) && (s[j] < 0x40 || s[j] > 0x7e) {
				j++
			}
			if j >= len(s) {
				return
			}
			t.csi(s[i+2:j], s[j])
			i = j + 1
		case c == 0x1b && i+1 < len(s) && s[i+1] == ']':
			// An OSC sequence ends at a bell or at ESC backslash.
			j := i + 2
			for j < len(s) && s[j] != '\a' && !strings.HasPrefix(s[j:], "\x1b\\") {
				j++
			}
			i = min(j+1, len(s))
			if strings.HasPrefix(s[j:], "\x1b\\") {
				i = j + 2
			}
		case c == 0x1b:
			// ESC, the bytes from 0x20 to 0x2F, and one final byte.
			j := i + 1
			for j < len(s) && s[j] >= 0x20 && s[j] <= 0x2f {
				j++
			}
			i = j + 1
		case c < ' ' || c == 0x7f:
			i++
		default:
			r, size := utf8.DecodeRuneInString(s[i:])
			t.put(r)
			i += size
		}
	}
}

// csi runs one CSI sequence, with its parameters and its final byte.
func (t *Terminal) csi(params string, final byte) {
	if strings.HasPrefix(params, "?") || strings.HasPrefix(params, ">") {
		// A private mode, such as bracketed paste, shows nothing.
		return
	}
	args := strings.Split(params, ";")
	arg := func(i, def int) int {
		if i >= len(args) {
			return def
		}
		n, err := strconv.Atoi(args[i])
		if err != nil || n == 0 {
			return def
		}
		return n
	}
	t.wrapNext = false
	switch final {
	case 'A':
		t.row = max(t.row-arg(0, 1), 0)
	case 'B':
		t.row = min(t.row+arg(0, 1), t.rows-1)
	case 'C':
		t.col = min(t.col+arg(0, 1), t.cols-1)
	case 'D':
		t.col = max(t.col-arg(0, 1), 0)
	case 'G':
		t.col = min(arg(0, 1), t.cols) - 1
	case 'H', 'f':
		t.row = min(arg(0, 1), t.rows) - 1
		t.col = min(arg(1, 1), t.cols) - 1
	case 'K':
		switch arg(0, 0) {
		case 0:
			t.eraseRight()
		case 2:
			if t.row < len(t.lines) {
				t.lines[t.row] = reflowRow{}
			}
		}
	case 'P':
		// The characters after the ones deleted move left, as in xterm.
		l := t.line()
		if t.col < len(l.cells) {
			l.cells = append(l.cells[:t.col], l.cells[min(t.col+arg(0, 1), len(l.cells)):]...)
		}
	case '@':
		// Blanks go in at the cursor, and what goes past the last column
		// is lost, as in xterm.
		l := t.line()
		if t.col < len(l.cells) {
			n := min(arg(0, 1), t.cols-t.col)
			l.cells = append(l.cells[:t.col], append(slices.Repeat([]rune{' '}, n), l.cells[t.col:]...)...)
			l.cells = l.cells[:min(len(l.cells), t.cols)]
		}
	case 'J':
		if arg(0, 0) == 0 {
			t.eraseRight()
			if t.row+1 < len(t.lines) {
				t.lines = t.lines[:t.row+1]
			}
		}
	}
}

// Resize changes the size of the screen. A size of zero keeps the size that
// it had. Each run of rows that wrapped into each other is one line of text,
// which is wrapped again at the new width. The cursor stays on the character
// it was on. When the lines take more rows than the screen has, the top rows
// go. With Truncate, each row is cut at the new width instead, and the
// cursor stays in its row.
func (t *Terminal) Resize(cols, rows int) {
	if cols == 0 {
		cols = t.cols
	}
	if rows == 0 {
		rows = t.rows
	}
	t.line()
	if t.Truncate {
		t.truncate(cols, rows)
		return
	}
	var out []reflowRow
	row, col := 0, 0
	for i := 0; i < len(t.lines); {
		// The line runs from row i to row j.
		j := i
		for j < len(t.lines)-1 && t.lines[j].wrapped {
			j++
		}
		// A row that wrapped is full, because a character went into its
		// last column, and an erase in it ends the wrap.
		var text []rune
		for k := i; k <= j; k++ {
			text = append(text, t.lines[k].cells...)
		}
		text = []rune(strings.TrimRight(string(text), " "))
		start := len(out)
		for len(text) > cols {
			out = append(out, reflowRow{cells: text[:cols], wrapped: true})
			text = text[cols:]
		}
		out = append(out, reflowRow{cells: text})
		if t.row >= i && t.row <= j {
			at := (t.row-i)*t.cols + t.col
			row, col = start+at/cols, at%cols
			for len(out) <= row {
				out[len(out)-1].wrapped = true
				out = append(out, reflowRow{})
			}
		}
		i = j + 1
	}
	if over := len(out) - rows; over > 0 {
		out = out[over:]
		row -= over
	}
	t.lines, t.row, t.col, t.cols, t.rows, t.wrapNext = out, row, col, cols, rows, false
}

// truncate changes the size of the screen as xterm does: each row is cut at
// the new width and wraps no more, and the cursor stays in its row, in the
// last column at most. When the cursor is below the new last row, the top
// rows go.
func (t *Terminal) truncate(cols, rows int) {
	for i := range t.lines {
		l := &t.lines[i]
		l.cells = l.cells[:min(len(l.cells), cols)]
		l.wrapped = false
	}
	if over := t.row + 1 - rows; over > 0 {
		t.lines = t.lines[over:]
		t.row -= over
	}
	t.lines = t.lines[:min(len(t.lines), rows)]
	t.col = min(t.col, cols-1)
	t.cols, t.rows, t.wrapNext = cols, rows, false
}
