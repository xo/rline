package capture

import (
	"fmt"
	"strconv"
	"strings"
)

// screensVersion marks the format of a recording of screens. Raise it when
// the format changes, so that an old recording fails loudly.
const screensVersion = 1

// Screens is a session recorded as the screen after each step, which is how
// Windows records one (D135).
//
// A Windows console keeps a grid of cells, and a program draws into it with
// escape sequences or with the console calls. A recording of the bytes that
// conhost passes on to a pseudo console holds conhost's own drawing of that
// grid, which changes with timing from one run to the next. The grid itself
// does not, so a recording on Windows holds the grid.
type Screens struct {
	// The settings that produced the recording.
	Session string
	About   string
	Cols    int
	Rows    int

	// Default is the attribute of a cell that nothing drew in: the colors
	// that the console starts with.
	Default uint16

	// Steps are the input chunks and the screen after each, in order. The
	// first step sends nothing and holds the screen after the program
	// started.
	Steps []ScreenStep
}

// ScreenStep is one chunk of input and the screen after it, once the screen
// stopped changing.
type ScreenStep struct {
	// Cols and Rows are the size that the step changed the console to, or
	// zero when the step did not change it. The console takes the new size
	// before the keys of Send are typed.
	Cols int
	Rows int

	// Send holds the bytes of the session for this step. The recorder types
	// them as the keys they stand for.
	Send []byte

	// Screen is what the console showed after the step.
	Screen Screen
}

// Screen is what a console shows: the text of each row, the colors of each
// row, and the cursor.
type Screen struct {
	// Text holds one string for each row, from the top, with the spaces at
	// its end taken off. A wide character takes two cells and appears once.
	Text []string

	// Colors holds one string for each row. It is empty when every cell of
	// the row has the default attribute. Otherwise it lists the runs of the
	// row, each as the attribute in hexadecimal, a star and the number of
	// cells, such as "0c*10 07*70".
	Colors []string

	// Row and Col are where the cursor is, counted from zero.
	Row int
	Col int
}

// Diff says where s differs from want, in words, or returns the empty string
// when the two are the same.
func (s Screen) Diff(want Screen) string {
	for i := range max(len(s.Text), len(want.Text)) {
		if g, w := rowAt(s.Text, i), rowAt(want.Text, i); g != w {
			return fmt.Sprintf("row %d shows\n  %q\nwant\n  %q", i, g, w)
		}
	}
	for i := range max(len(s.Colors), len(want.Colors)) {
		if g, w := rowAt(s.Colors, i), rowAt(want.Colors, i); g != w {
			return fmt.Sprintf("row %d, %q, has the colors\n  %q\nwant\n  %q", i, rowAt(s.Text, i), g, w)
		}
	}
	if s.Row != want.Row || s.Col != want.Col {
		return fmt.Sprintf("the cursor is at row %d, column %d, want row %d, column %d",
			s.Row, s.Col, want.Row, want.Col)
	}
	return ""
}

// String returns the rows of the screen and the cursor, for a message.
func (s Screen) String() string {
	var sb strings.Builder
	for _, row := range s.Text {
		sb.WriteString("|")
		sb.WriteString(row)
		sb.WriteByte('\n')
	}
	fmt.Fprintf(&sb, "cursor: %d,%d", s.Row, s.Col)
	return sb.String()
}

// rowAt returns the row at index i, or a marker when there is none.
func rowAt(rows []string, i int) string {
	if i >= len(rows) {
		return "<no row>"
	}
	return rows[i]
}

// Encode renders the recording as the text of a golden file.
//
// Each row of a screen is written after a bar, so that an empty row is not
// an empty line, and a blank line can end a block as in a transcript. The
// colors of a row are written only when they are not all the default. A
// step that changed the size of the console says so in a size line after
// its heading, as in a transcript, and its screen has the new number of
// rows.
func (r *Screens) Encode() string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "# rline capture screens v%d\n", screensVersion)
	fmt.Fprintf(&sb, "session: %s\n", r.Session)
	if r.About != "" {
		fmt.Fprintf(&sb, "about: %s\n", r.About)
	}
	fmt.Fprintf(&sb, "size: %dx%d\n", r.Cols, r.Rows)
	fmt.Fprintf(&sb, "default: %02x\n", r.Default)
	for i, step := range r.Steps {
		fmt.Fprintf(&sb, "\n## step %d\n", i)
		if step.Cols != 0 || step.Rows != 0 {
			fmt.Fprintf(&sb, "size: %dx%d\n", step.Cols, step.Rows)
		}
		writeBlock(&sb, "send", step.Send)
		sb.WriteString("screen:\n")
		for _, row := range step.Screen.Text {
			sb.WriteString("|")
			sb.WriteString(row)
			sb.WriteByte('\n')
		}
		fmt.Fprintf(&sb, "cursor: %d,%d\n", step.Screen.Row, step.Screen.Col)
		sb.WriteString("colors:\n")
		for j, colors := range step.Screen.Colors {
			if colors != "" {
				fmt.Fprintf(&sb, "%d: %s\n", j, colors)
			}
		}
	}
	return sb.String()
}

// ParseScreens reads the text that Encode wrote.
func ParseScreens(text string) (*Screens, error) {
	p := &screenParser{lines: strings.Split(text, "\n")}
	r, err := p.parse()
	if err != nil {
		return nil, fmt.Errorf("reading a recording of screens, line %d: %w", p.at, err)
	}
	return r, nil
}

// screenParser reads a recording of screens line by line.
type screenParser struct {
	lines []string

	// at is the number of the next line, counted from one.
	at int
}

// next returns the next line, and reports whether there was one.
func (p *screenParser) next() (string, bool) {
	if p.at >= len(p.lines) {
		return "", false
	}
	p.at++
	return p.lines[p.at-1], true
}

// field reads a line that starts with name and a colon, and returns the rest
// of it.
func (p *screenParser) field(name string) (string, error) {
	line, ok := p.next()
	if !ok {
		return "", fmt.Errorf("want %s: %w", name, ErrBadRecording)
	}
	rest, found := strings.CutPrefix(line, name+":")
	if !found {
		return "", fmt.Errorf("want %s, have %q: %w", name, line, ErrBadRecording)
	}
	return strings.TrimPrefix(rest, " "), nil
}

// peek reports whether the next line starts with prefix, and does not read
// it.
func (p *screenParser) peek(prefix string) bool {
	return p.at < len(p.lines) && strings.HasPrefix(p.lines[p.at], prefix)
}

// size reads a line that gives a size, such as "size: 80x24", and returns
// the columns and the rows.
func (p *screenParser) size() (int, int, error) {
	size, err := p.field("size")
	if err != nil {
		return 0, 0, err
	}
	var cols, rows int
	if _, err := fmt.Sscanf(size, "%dx%d", &cols, &rows); err != nil {
		return 0, 0, fmt.Errorf("reading the size %q: %w", size, ErrBadRecording)
	}
	return cols, rows, nil
}

// block reads a block of escaped bytes with the given name, which a blank
// line ends, and returns the bytes.
func (p *screenParser) block(name string) ([]byte, error) {
	if _, err := p.field(name); err != nil {
		return nil, err
	}
	var text strings.Builder
	for {
		line, ok := p.next()
		if !ok {
			return nil, fmt.Errorf("the %s block has no end: %w", name, ErrBadRecording)
		}
		if line == "" {
			break
		}
		text.WriteString(line)
		text.WriteByte('\n')
	}
	b, err := Unescape(text.String())
	if err != nil {
		return nil, fmt.Errorf("reading the %s block: %w", name, err)
	}
	return b, nil
}

// parse reads the whole recording.
func (p *screenParser) parse() (*Screens, error) {
	if line, _ := p.next(); line != fmt.Sprintf("# rline capture screens v%d", screensVersion) {
		return nil, fmt.Errorf("the first line is %q, not the mark of version %d: %w", line, screensVersion, ErrBadRecording)
	}
	r := &Screens{}
	var err error
	if r.Session, err = p.field("session"); err != nil {
		return nil, err
	}
	if p.peek("about:") {
		if r.About, err = p.field("about"); err != nil {
			return nil, err
		}
	}
	if r.Cols, r.Rows, err = p.size(); err != nil {
		return nil, err
	}
	def, err := p.field("default")
	if err != nil {
		return nil, err
	}
	n, err := strconv.ParseUint(def, 16, 16)
	if err != nil {
		return nil, fmt.Errorf("reading the default attribute %q: %w", def, ErrBadRecording)
	}
	r.Default = uint16(n)
	rows := r.Rows
	for {
		line, ok := p.next()
		if !ok || line == "" && p.at == len(p.lines) {
			return r, nil
		}
		if line != "" {
			return nil, fmt.Errorf("want a blank line before a step, have %q: %w", line, ErrBadRecording)
		}
		step, err := p.step(len(r.Steps), rows)
		if err != nil {
			return nil, err
		}
		if step.Rows != 0 {
			rows = step.Rows
		}
		r.Steps = append(r.Steps, step)
	}
}

// step reads one step, which has the number i, on a screen of rows rows.
// A step that changed the size of the console has the rows of its size line.
func (p *screenParser) step(i, rows int) (ScreenStep, error) {
	var step ScreenStep
	if line, _ := p.next(); line != fmt.Sprintf("## step %d", i) {
		return step, fmt.Errorf("want step %d, have %q: %w", i, line, ErrBadRecording)
	}
	if p.peek("size:") {
		var err error
		if step.Cols, step.Rows, err = p.size(); err != nil {
			return step, err
		}
		if step.Rows != 0 {
			rows = step.Rows
		}
	}
	b, err := p.block("send")
	if err != nil {
		return step, fmt.Errorf("reading step %d: %w", i, err)
	}
	step.Send = b
	if _, err := p.field("screen"); err != nil {
		return step, err
	}
	for range rows {
		line, _ := p.next()
		row, ok := strings.CutPrefix(line, "|")
		if !ok {
			return step, fmt.Errorf("want a row of the screen, have %q: %w", line, ErrBadRecording)
		}
		step.Screen.Text = append(step.Screen.Text, row)
	}
	cursor, err := p.field("cursor")
	if err != nil {
		return step, err
	}
	if _, err := fmt.Sscanf(cursor, "%d,%d", &step.Screen.Row, &step.Screen.Col); err != nil {
		return step, fmt.Errorf("reading the cursor %q: %w", cursor, ErrBadRecording)
	}
	if _, err := p.field("colors"); err != nil {
		return step, err
	}
	step.Screen.Colors = make([]string, rows)
	for p.at < len(p.lines) && p.lines[p.at] != "" {
		line, _ := p.next()
		num, colors, ok := strings.Cut(line, ": ")
		j, err := strconv.Atoi(num)
		if !ok || err != nil || j < 0 || j >= rows {
			return step, fmt.Errorf("want the colors of a row, have %q: %w", line, ErrBadRecording)
		}
		step.Screen.Colors[j] = colors
	}
	return step, nil
}

// rowColors writes the attributes of one row as runs, such as "0c*10 07*70",
// or returns the empty string when every cell has the default attribute.
func rowColors(attrs []uint16, def uint16) string {
	plain := true
	for _, a := range attrs {
		if a != def {
			plain = false
			break
		}
	}
	if plain {
		return ""
	}
	var runs []string
	for i := 0; i < len(attrs); {
		j := i
		for j < len(attrs) && attrs[j] == attrs[i] {
			j++
		}
		runs = append(runs, fmt.Sprintf("%02x*%d", attrs[i], j-i))
		i = j
	}
	return strings.Join(runs, " ")
}
