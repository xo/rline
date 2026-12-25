package rline

import (
	"bytes"
	"io"
	"os"
	"runtime"
	"strings"

	"github.com/xo/terminfo"

	"github.com/xo/rline/ansi"
	"github.com/xo/rline/internal/text"
)

// Writing to a terminal.
//
// Everything the editor draws goes through here. Output is collected in a
// buffer and written in one go, which stops the cursor from flickering while a
// line is redrawn.
//
// Ported from isocline/src/term.c.

// bufferMode says when collected output is written out.
type bufferMode int

// bufferMode values.
const (
	unbuffered   bufferMode = iota // write at once
	lineBuffered                   // write when a line ends
	buffered                       // write when asked, or when the buffer fills
)

// flushAt is how much output may collect before it is written out anyway.
const flushAt = 4000

// sizer reports the size of a terminal. A term with no sizer keeps the size it
// was given.
type sizer interface {
	// size returns the width and height in characters, and whether it could
	// find out at all.
	size() (int, int, bool)
}

// term writes to a terminal.
type term struct {
	// Where the bytes go, and what is waiting to go there. stderr is where
	// the audible bell goes: os.Stderr, or the writer of WithStderr (D153).
	out    io.Writer
	stderr io.Writer
	sz     sizer
	buf    text.Buffer
	mode   bufferMode

	// What the terminal can do.
	width   int
	height  int
	palette ansi.Palette
	color   bool
	beep    bool
	isUTF8  bool

	// visible makes the bell flash the screen with the terminal's flash
	// sequence, as readline's bell-style visible does. ti is the terminfo
	// entry of the terminal, or nil when it has none, and baud is the output
	// speed of the terminal in bits a second, which the padding in the flash
	// sequence is measured in.
	visible bool
	ti      *terminfo.Terminfo
	baud    int

	// passThrough says the output is not a terminal, so what a program
	// writes goes out unchanged (D57).
	passThrough bool

	// The attributes the terminal is showing now. This is kept up to date by
	// the write path rather than by setAttr, because setAttr sets attributes
	// by writing escape sequences, and appendEsc reads every sequence that
	// goes past. See setAttr.
	attr ansi.Attr

	// rawEnabled counts how many times raw mode was asked for. On a Unix
	// system the tty does the work and this only counts.
	rawEnabled int
}

// termOptions are the choices newTerm cannot work out for itself.
type termOptions struct {
	// Color writes color when the terminal supports it. It is on by default,
	// and a zero termOptions therefore turns it off.
	Color bool

	// Beep sounds the terminal bell on an error. It is on by default.
	Beep bool

	// IsUTF8 says whether the terminal reads UTF-8.
	IsUTF8 bool

	// Sizer reports the size of the terminal, and may be nil.
	Sizer sizer

	// PassThrough says the output is not a terminal, so writeOutput changes
	// nothing that a program writes (D57).
	PassThrough bool

	// Quiet leaves out the sequence that puts the attributes back to the
	// default, which the C writes when it starts. New sets it when rline
	// does not edit, or edits on a dumb terminal, so that the program
	// writes nothing that it did not write itself, as bash writes nothing
	// then (D120).
	Quiet bool
}

// newTerm returns a term that writes to out.
func newTerm(out io.Writer, opts termOptions) *term {
	t := &term{
		out:     out,
		stderr:  os.Stderr,
		sz:      opts.Sizer,
		mode:    lineBuffered,
		width:   80,
		height:  25,
		palette: ansi.PaletteANSI16, // near enough to universal
		color:   opts.Color,
		beep:    opts.Beep,
		isUTF8:  opts.IsUTF8,
		attr:    ansi.DefaultAttr(),

		passThrough: opts.PassThrough,
	}
	if os.Getenv("NO_COLOR") != "" {
		t.color = false
	}
	if t.color {
		t.palette = detectPalette()
	}
	// COLUMNS and LINES give a better first guess than the defaults.
	if v, ok := text.Atoz(os.Getenv("COLUMNS")); ok {
		t.width = v
	}
	if v, ok := text.Atoz(os.Getenv("LINES")); ok {
		t.height = v
	}
	t.updateDim()
	if !opts.Quiet {
		t.attrReset()
	}
	return t
}

// detectPalette works out how much color the terminal supports, from the
// environment. COLORTERM decides when it is set, then a few terminals that
// are known by their own variables, then TERM.
func detectPalette() ansi.Palette {
	colorterm := os.Getenv("COLORTERM")
	switch {
	case containsAny(colorterm, "24bit", "truecolor", "direct"):
		return ansi.PaletteTrueColor
	case containsAny(colorterm, "8bit", "256color"):
		return ansi.PaletteANSI256
	case containsAny(colorterm, "4bit", "16color"):
		return ansi.PaletteANSI16
	case containsAny(colorterm, "3bit", "8color"):
		return ansi.PaletteANSI8
	case containsAny(colorterm, "1bit", "nocolor", "monochrome"):
		return ansi.PaletteMono
	case os.Getenv("WT_SESSION") != "":
		return ansi.PaletteTrueColor // Windows Terminal
	case os.Getenv("ITERM_SESSION_ID") != "":
		return ansi.PaletteTrueColor // iTerm2
	case os.Getenv("VSCODE_PID") != "":
		return ansi.PaletteTrueColor // the terminal inside VS Code
	}
	eterm := os.Getenv("TERM")
	switch {
	// The C tests COLORTERM for "24bit" a second time here. It cannot be
	// reached, because the first test above already caught it.
	case containsAny(eterm, "truecolor", "direct"):
		return ansi.PaletteTrueColor
	case containsAny(eterm, "alacritty", "kitty"):
		return ansi.PaletteTrueColor
	case containsAny(eterm, "256color", "gnome"):
		return ansi.PaletteANSI256
	case containsAny(eterm, "16color"):
		return ansi.PaletteANSI16
	case containsAny(eterm, "8color"):
		return ansi.PaletteANSI8
	case containsAny(eterm, "monochrome", "nocolor", "dumb"):
		return ansi.PaletteMono
	}
	return ansi.PaletteANSI16
}

// loadTerminfo returns the terminfo entry of the terminal called name, or nil
// when there is none, which is so for every Windows console (D55). terminfo
// shares the entry it returns, so it is never changed.
func loadTerminfo(name string) *terminfo.Terminfo {
	if name == "" {
		return nil
	}
	ti, err := terminfo.Load(name)
	if err != nil {
		return nil
	}
	return ti
}

// terminfoVarsOf returns the variables of readline that readline takes from
// the terminfo entry ti, by readline's names (D55). A nil entry gives none, and
// the defaults stand.
//
// readline draws the active region between the standout sequences, smso and
// rmso, unless an inputrc file sets the two colors.
func terminfoVarsOf(ti *terminfo.Terminfo) map[string]any {
	if ti == nil {
		return nil
	}
	vars := make(map[string]any, 2)
	if s, ok := ti.Strings[terminfo.EnterStandoutMode]; ok {
		vars["active-region-start-color"] = string(s)
	}
	if s, ok := ti.Strings[terminfo.ExitStandoutMode]; ok {
		vars["active-region-end-color"] = string(s)
	}
	return vars
}

// containsAny reports whether s holds any of the given parts.
func containsAny(s string, parts ...string) bool {
	for _, p := range parts {
		if strings.Contains(s, p) {
			return true
		}
	}
	return false
}

// termKind says how rline edits on a terminal.
type termKind int

// termKind values.
const (
	// termEdit edits with escape sequences that move the cursor.
	termEdit termKind = iota
	// termDumb edits in one row that scrolls sideways, with only carriage
	// returns, backspaces and spaces, as readline edits on a dumb terminal
	// (D119).
	termDumb
	// termNoEdit does not edit, and reads the lines as the terminal sends
	// them.
	termNoEdit
)

// termKindOf says how rline edits on the terminal that TERM names, as bash
// 5.3 decides on Linux (D119). goos is the system, as runtime.GOOS names it.
//
// bash does not edit when TERM is emacs, nor inside Emacs, which sets
// INSIDE_EMACS or sets EMACS to t, when TERM is dumb or not set. readline
// edits on a dumb terminal, which is TERM=dumb, an empty TERM or no TERM at
// all. cons25 is a terminal like any other.
//
// bash also edits as on a dumb terminal when terminfo has no entry for the
// name. rline does not look for the entry, and edits with escape sequences
// there, because they work in nearly every terminal, and an entry is often
// missing over SSH. This departs from bash (D123). bash does the same for an
// entry that has no sequence to move the cursor up, such as glasstty or lpr,
// and rline edits with escape sequences there too (D124).
//
// A Windows console has no TERM, and rline edits on it with escape sequences
// as before, because D113 does not reach Windows.
//
// The C refuses to edit for dumb, cons25 and emacs in either case, and for
// an empty TERM. It also passes its two arguments to strstr the wrong way
// round, so any piece of a name answered no, such as "umb" or "25|CONS".
// The port compares whole names (D68).
func termKindOf(goos string) termKind {
	name, set := os.LookupEnv("TERM")
	if !set && goos == "windows" {
		return termEdit
	}
	_, insideEmacs := os.LookupEnv("INSIDE_EMACS")
	inEmacs := insideEmacs || os.Getenv("EMACS") == "t"
	switch {
	case name == "emacs":
		return termNoEdit
	case (!set || name == "dumb") && inEmacs:
		return termNoEdit
	case name == "" || name == "dumb":
		// TERM that is not set is empty here.
		return termDumb
	}
	return termEdit
}

// isInteractive reports whether rline edits on the terminal that TERM names,
// with escape sequences or as on a dumb terminal.
func isInteractive() bool {
	return termKindOf(runtime.GOOS) != termNoEdit
}

// updateDim works out the size of the terminal and reports whether it changed.
func (t *term) updateDim() bool {
	var cols, rows int
	if t.sz != nil {
		if c, r, ok := t.sz.size(); ok {
			cols, rows = c, r
		}
	}
	changed := t.width != cols || t.height != rows
	// A width of zero means the answer was no use, which is what a debugger
	// reports, so the old size stands.
	if cols > 0 {
		t.width, t.height = cols, rows
	}
	return changed
}

// colors returns the palette that t writes color in. It is ansi.PaletteMono
// when color is off, because t then writes no color (D140).
func (t *term) colors() ansi.Palette {
	if !t.color {
		return ansi.PaletteMono
	}
	return t.palette
}

// colorBits returns how many bits of color the terminal takes.
func (t *term) colorBits() int { return t.palette.Bits() }

// startRaw notes that raw mode is wanted. On a Unix system the tty does the
// work, so this only counts.
func (t *term) startRaw() { t.rawEnabled++ }

// endRaw gives up one claim on raw mode, or all of them when force is set.
func (t *term) endRaw(force bool) {
	if t.rawEnabled <= 0 {
		return
	}
	if force {
		t.rawEnabled = 0
		return
	}
	t.rawEnabled--
}

//-------------------------------------------------------------
// Writing
//-------------------------------------------------------------

// write adds s to the terminal.
func (t *term) write(s string) {
	if s == "" {
		return
	}
	t.writeBytes([]byte(s))
}

// writeBytes adds b to the terminal. Every write ends up here, except writef,
// which goes straight to the buffer.
func (t *term) writeBytes(b []byte) {
	if len(b) == 0 {
		return
	}
	t.appendBuf(b)
}

// writeOutput adds what a program writes. When the output is a terminal it
// goes through appendBuf, which drops the control bytes a terminal cannot use
// and, with color off, every SGR sequence, as isocline does. When the output
// is not a terminal it goes out unchanged, so that a pipe or a file gets the
// program's bytes (D57).
func (t *term) writeOutput(b []byte) {
	if !t.passThrough {
		t.writeBytes(b)
		return
	}
	t.buf.AppendString(string(b))
	t.checkFlush(bytes.IndexByte(b, '\n') >= 0)
}

// writeRaw adds s as it is: no escape sequence in it is read and none is
// dropped, with color off too. The colors of the active region go out so, as
// readline writes them (D107).
func (t *term) writeRaw(s string) {
	t.buf.AppendString(s)
	t.checkFlush(false)
}

// writeln adds s and then a line break.
func (t *term) writeln(s string) {
	t.write(s)
	t.write("\n")
}

// writeChar adds one byte.
func (t *term) writeChar(c byte) {
	t.writeBytes([]byte{c})
}

// writeRepeat adds s count times.
func (t *term) writeRepeat(s string, count int) {
	for ; count > 0; count-- {
		t.write(s)
	}
}

// writef adds formatted text.
//
// This goes straight into the buffer, so unlike write it does not look at
// escape sequences, does not drop control characters, and does not flush. The
// cursor movements below all use it, and they only ever produce escape
// sequences that carry no attributes.
func (t *term) writef(format string, args ...any) {
	t.buf.Appendf(format, args...)
}

// bell sounds the terminal bell, unless beeping is off.
//
// The C writes to standard error rather than to the terminal, so the bell
// still sounds while output is being collected. The port does the same, and
// standard error is the writer of WithStderr when the program gives one
// (D153).
//
// When readline's bell-style is visible, the bell is the terminal's flash
// sequence instead. It goes to the terminal after what is waiting there, and
// Puts applies its padding, which waits between turning the flash on and off.
// A terminal with no flash sequence gets the audible bell, as readline gives
// it.
func (t *term) bell() {
	if !t.beep {
		return
	}
	// terminfo gives a capability that an entry lacks as empty, as vt100's
	// flash is.
	if t.visible && t.ti != nil {
		if len(t.ti.Strings[terminfo.FlashScreen]) != 0 {
			t.flush()
			_, _ = t.ti.Puts(t.out, t.ti.Printf(terminfo.FlashScreen), 1, t.baud)
			return
		}
	}
	_, _ = io.WriteString(t.stderr, "\a")
}

// appendEsc adds a whole escape sequence.
//
// A sequence that sets attributes is read as it goes past, which is how the
// terminal keeps track of what it is showing. When color is off the sequence
// is dropped rather than written.
func (t *term) appendEsc(s []byte) {
	if len(s) >= 2 && s[1] == '[' && s[len(s)-1] == 'm' {
		if !t.color {
			return
		}
		t.attr = t.attr.Merge(ansi.ParseEscapeSGR(string(s)))
	}
	t.buf.AppendString(string(s))
}

// appendUTF8 adds one character.
//
// A byte that is not part of valid UTF-8 was decoded into the raw plane, and
// goes out as the single byte it came from. That is what carries text in some
// other encoding through unchanged.
//
// A character that DecodeRune reads only in part goes out whole. The C
// wrote only the first byte of U+D000 to U+D03F, which its decoder refused
// (backlog item 182).
func (t *term) appendUTF8(s []byte) {
	r, n := text.DecodeRune(s)
	if c, ok := text.RawByte(r); ok && n == len(s) {
		t.buf.AppendByte(c)
		return
	}
	// The C has two branches here, one for a terminal that reads UTF-8 and one
	// for a terminal that does not, and they do the same thing. It sends UTF-8
	// either way and hopes.
	t.buf.AppendString(string(s))
}

// appendBuf adds text to the buffer, reading escape sequences as they go past
// and dropping the control characters a terminal cannot use.
func (t *term) appendBuf(s []byte) {
	pos := 0
	newline := false
	for pos < len(s) {
		// Plain ASCII goes in as one lump. The escape byte ends the run,
		// because an escape sequence has to be looked at.
		ascii, next := 0, 0
		for {
			n, _ := text.NextOfs(s, pos+ascii)
			next = n
			if next <= 0 {
				break
			}
			if c := s[pos+ascii]; c <= 0x1B || c > 0x7F {
				break
			}
			ascii += next
		}
		if ascii > 0 {
			t.buf.AppendString(string(s[pos : pos+ascii]))
			pos += ascii
		}
		if next <= 0 {
			break
		}
		c := s[pos]
		switch {
		case c >= 0x80:
			t.appendUTF8(s[pos : pos+next])
		case next > 1 && c == 0x1B:
			t.appendEsc(s[pos : pos+next])
		case c < ' ' && c != 0 && (c < 0x07 || c > 0x0D):
			// Dropped. A terminal has no use for these, and the ones that are
			// kept are the bell, backspace, tab, the line breaks, the form
			// feed and the vertical tab.
		default:
			if c == '\n' {
				newline = true
			}
			t.buf.AppendString(string(s[pos : pos+next]))
		}
		pos += next
	}
	t.checkFlush(newline)
}

//-------------------------------------------------------------
// Buffering
//-------------------------------------------------------------

// flush writes out everything that has collected.
func (t *term) flush() {
	if t.buf.Length() == 0 {
		return
	}
	_, _ = t.out.Write(t.buf.Bytes())
	t.buf.Clear()
}

// setBufferMode changes when output is written out, and returns the mode it
// replaced.
func (t *term) setBufferMode(mode bufferMode) bufferMode {
	was := t.mode
	if was == mode {
		return was
	}
	if mode == unbuffered {
		t.flush()
	}
	t.mode = mode
	return was
}

// checkFlush writes out the buffer when the mode calls for it, or when enough
// has collected that waiting is no longer worth it.
func (t *term) checkFlush(containsNewline bool) {
	if t.mode == unbuffered ||
		t.buf.Length() > flushAt ||
		(t.mode == lineBuffered && containsNewline) {
		t.flush()
	}
}

//-------------------------------------------------------------
// Moving the cursor
//-------------------------------------------------------------

// left moves the cursor n columns to the left.
func (t *term) left(n int) { t.move(n, 'D') }

// right moves the cursor n columns to the right.
func (t *term) right(n int) { t.move(n, 'C') }

// up moves the cursor n rows up.
func (t *term) up(n int) { t.move(n, 'A') }

// down moves the cursor n rows down.
func (t *term) down(n int) { t.move(n, 'B') }

// move moves the cursor n steps in the direction that cmd names. Moving
// nowhere writes nothing.
func (t *term) move(n int, cmd byte) {
	if n <= 0 {
		return
	}
	t.writef("%s%d%c", ansi.CSI, n, cmd)
}

// clearLine goes to the start of the line and clears it.
func (t *term) clearLine() { t.write("\r" + ansi.CSI + "K") }

// clearToEndOfLine clears from the cursor to the end of the line.
func (t *term) clearToEndOfLine() { t.write(ansi.CSI + "K") }

// startOfLine puts the cursor at the start of the line.
func (t *term) startOfLine() { t.write("\r") }

//-------------------------------------------------------------
// Attributes
//-------------------------------------------------------------

// attrReset puts every attribute back to the default of the terminal.
func (t *term) attrReset() { t.write(ansi.CSI + "m") }

// underline turns underlining on or off.
func (t *term) underline(on bool) { t.write(escapeFor(on, "4m", "24m")) }

// reverse swaps the text and background colors, or stops doing so.
func (t *term) reverse(on bool) { t.write(escapeFor(on, "7m", "27m")) }

// bold turns bold on or off.
func (t *term) bold(on bool) { t.write(escapeFor(on, "1m", "22m")) }

// italic turns italics on or off.
func (t *term) italic(on bool) { t.write(escapeFor(on, "3m", "23m")) }

// escapeFor returns the escape sequence for whichever of the two applies.
func escapeFor(on bool, yes, no string) string {
	if on {
		return ansi.CSI + yes
	}
	return ansi.CSI + no
}

// setAttr makes the terminal show a, writing only what has to change. The
// bytes come from ansi.SGR, which ansi.SpecSGR uses too, so that a program
// writes for a style what rline writes (D149).
//
// Nothing here assigns to t.attr from the bytes. appendEsc reads every
// sequence that goes past and updates t.attr from it. The two assignments
// below cover for that: when the terminal cannot show the exact color, the
// sequence that goes out names the nearest color it can show, so reading it
// back would record the approximation. Storing the color that was asked for
// instead stops the next call sending the same sequence again.
//
// On eight colors a bright color goes out as bold and the dim color, so
// reading that back would record bold that nobody asked for, and a dim color
// inside the bright one would be bold too. There t.attr takes what was asked
// for, which is what ansi.SGR expects (D167).
func (t *term) setAttr(a ansi.Attr) {
	if !t.color {
		return
	}
	was := t.attr
	t.write(ansi.SGR(was, a, t.palette))
	if t.palette == ansi.PaletteANSI8 {
		t.attr = was.Merge(a)
		return
	}
	if t.palette < ansi.PaletteTrueColor {
		if a.Fg != ansi.None && a.Fg.IsRGB() {
			t.attr.Fg = a.Fg
		}
		if a.Bg != ansi.None && a.Bg.IsRGB() {
			t.attr.Bg = a.Bg
		}
	}
}

// writeFormatted adds s, giving each byte the attribute beside it in attrs.
//
// A nil attrs writes the text plain. Otherwise the text is written in runs,
// one per stretch that shares an attribute, and the attributes are put back
// to what they were at the end.
func (t *term) writeFormatted(s string, attrs []ansi.Attr) {
	if attrs == nil {
		t.write(s)
		return
	}
	// From here on the terminal has to be in raw mode, or the runs will not
	// land where they are meant to.
	if t.rawEnabled <= 0 {
		t.startRaw()
	}
	base := t.attr
	var current ansi.Attr
	i, n := 0, 0
	for i+n < len(s) && s[i+n] != 0 {
		if current != attrs[i+n] {
			if n > 0 {
				t.write(s[i : i+n])
				i += n
				n = 0
			}
			current = attrs[i]
			t.setAttr(base.Merge(current))
		}
		n++
	}
	if n > 0 {
		t.write(s[i : i+n])
	}
	t.setAttr(base)
}

// free writes out anything still waiting and gives up raw mode. The C frees
// the buffer here too, which Go does not need.
func (t *term) restore() {
	t.flush()
	t.endRaw(true)
}
