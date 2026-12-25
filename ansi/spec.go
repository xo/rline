// Style specs: the words that name a set of attributes, such as
// "bold color=red", and the escape sequences that set them.
//
// A spec is what rline's DefineStyle takes, what the config module of rline
// writes, and the inside of a tag of rline's markup. The words are read here,
// so that rline and a program that writes its own colors read a spec in the
// same way and write the same bytes for it (D149).
//
// Ported from isocline/src/bbcode.c.

package ansi

import "strings"

// SpecWord is one word of a style spec, such as "bold", "color=red" or
// "on blue".
type SpecWord struct {
	// Name is the name, in lower case. It is empty for text that names
	// nothing, which a spec skips.
	Name string

	// Value is the text after the "=", in lower case. It is empty when there
	// is no "=".
	Value string

	// Bg says that "on" came before the name, so that a color name sets the
	// background.
	Bg bool
}

// ScanSpec reads the words of a spec. It stops at the end of spec, or at a
// "]" that is not in a quoted value, which ends a tag of markup. It returns
// the words, and the number of bytes that it read, the "]" included.
//
// A name and a value are cut to 127 bytes and put in lower case by the ASCII
// rule. An unquoted value takes letters, digits, "-" and "_", and a quoted
// value takes everything up to the closing quote.
func ScanSpec(spec string) ([]SpecWord, int) {
	var words []SpecWord
	i := skipSpecSpace(spec, 0)
	for i < len(spec) && spec[i] != ']' {
		var w SpecWord
		w, i = scanSpecWord(spec, i)
		words = append(words, w)
	}
	if i < len(spec) && spec[i] == ']' {
		i++
	}
	return words, i
}

// scanSpecWord reads one name and value of a spec at i. It returns the word
// and where the next one starts.
func scanSpecWord(s string, i int) (SpecWord, int) {
	var w SpecWord
	idStart := i
	idEnd := scanSpecName(s, idStart)
	if idStart == idEnd {
		return w, skipToSpecSpace(s, idStart)
	}
	i = skipSpecSpace(s, idEnd)
	// "on" in front of a color name means the background, unless it is being
	// given a value of its own.
	if strings.EqualFold(s[idStart:idEnd], "on") && (i >= len(s) || s[i] != '=') {
		w.Bg = true
		idStart = i
		idEnd = scanSpecName(s, idStart)
		if idStart == idEnd {
			return SpecWord{}, skipToSpecSpace(s, idStart)
		}
		i = skipSpecSpace(s, idEnd)
	}
	valStart, valEnd := 0, 0
	if i < len(s) && s[i] == '=' {
		i = skipSpecSpace(s, i+1)
		valStart, valEnd, i = scanSpecValue(s, i)
		i = skipSpecSpace(s, i)
	}
	w.Name = lowerSpecText(s[idStart:idEnd])
	w.Value = lowerSpecText(s[valStart:valEnd])
	return w, i
}

// isSpecSpace reports whether c separates the words of a spec.
func isSpecSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r'
}

// skipSpecSpace steps over the spaces at i, stopping at a "]".
func skipSpecSpace(s string, i int) int {
	for i < len(s) && s[i] != ']' && isSpecSpace(s[i]) {
		i++
	}
	return i
}

// skipToSpecSpace steps to the next space and then over it.
func skipToSpecSpace(s string, i int) int {
	for i < len(s) && s[i] != ']' && !isSpecSpace(s[i]) {
		i++
	}
	return skipSpecSpace(s, i)
}

// scanSpecName steps over the name at i.
//
// A name that starts with "#" is a hex color, and there the upper case
// letters run all the way to Z rather than stopping at F, which is what
// scanSpecValue does. The two disagree, and the port keeps both.
func scanSpecName(s string, i int) int {
	if i < len(s) && s[i] == '#' {
		for i++; i < len(s) && s[i] != ']' && isHexNameByte(s[i]); i++ {
		}
		return i
	}
	for ; i < len(s) && s[i] != ']' && isNameByte(s[i]); i++ {
	}
	return i
}

// isHexNameByte reports whether c may appear in a hex color used as a name.
// The upper case range runs to Z rather than to F, which is what the C does.
func isHexNameByte(c byte) bool {
	return (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}

// isNameByte reports whether c may appear in a name.
func isNameByte(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') ||
		(c >= '0' && c <= '9') || c == '_' || c == '-'
}

// isValueByte reports whether c may appear in an unquoted value.
//
// The C stops the upper case range at F, unlike every other class here, so
// "[color=RED]" read as an empty value. The port takes every letter.
func isValueByte(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') ||
		(c >= '0' && c <= '9') || c == '-' || c == '_'
}

// scanSpecValue steps over the value at i and returns where it starts and
// ends, and where to carry on from.
//
// A quoted value takes anything up to the closing quote.
func scanSpecValue(s string, i int) (int, int, int) {
	switch {
	case i < len(s) && s[i] == '"':
		i++
		start := i
		for i < len(s) && s[i] != '"' {
			i++
		}
		end := i
		if i < len(s) && s[i] == '"' {
			i++
		}
		return start, end, i
	case i < len(s) && s[i] == '#':
		start := i
		for i++; i < len(s) && isHexNameByte(s[i]); i++ {
		}
		return start, i, i
	}
	start := i
	for ; i < len(s) && isValueByte(s[i]); i++ {
	}
	return start, i, i
}

// specLimit is how long a name or a value may be. The C copies each into a
// buffer of this size and leaves the buffer alone when it does not fit, which
// means reading whatever was there before. The port cuts instead.
const specLimit = 127

// lowerSpecText cuts text to the length a name may be and lowers it by the
// ASCII rule, which is what the C does before it looks anything up.
func lowerSpecText(s string) string {
	if len(s) > specLimit {
		s = s[:specLimit]
	}
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c - 'A' + 'a'
		}
	}
	return string(b)
}

// switchFlag reads the value of a switch such as bold. No value, "on", "true"
// and "1" turn it on, and "off", "false" and "0" turn it off. Any other value
// leaves was as it is.
//
// This is what the C means to do. It uses each strcmp as a truth value rather
// than testing it against zero, and strcmp answers zero when the two strings
// are equal, so every value turned the switch on, and [bold=off] turned bold
// on. The port reads the value.
func switchFlag(value string, was Flag) Flag {
	switch value {
	case "", "on", "true", "1":
		return FlagOn
	case "off", "false", "0":
		return FlagOff
	}
	return was
}

// Property lays w over a when w names a property of an attribute: bold,
// italic, underline, reverse, color, bgcolor, ansi-color, ansi-bgcolor or
// ansi-sgr, or a hex color with no value, such as "#ff0000". It reports
// whether w names one. A property whose value names nothing leaves a as it
// is, and Property still reports true.
func (w SpecWord) Property(a Attr) (Attr, bool) {
	name, value := w.Name, w.Value
	// A bare hex value names a color.
	if strings.HasPrefix(name, "#") && value == "" {
		value = name
		name = "color"
		if w.Bg {
			name = "bgcolor"
		}
	}
	// A color of None names no color, and leaves what is there alone.
	switch name {
	case "bold":
		a.Bold = switchFlag(value, a.Bold)
	case "italic":
		a.Italic = switchFlag(value, a.Italic)
	case "underline":
		a.Underline = switchFlag(value, a.Underline)
	case "reverse":
		a.Reverse = switchFlag(value, a.Reverse)
	case "color":
		if c := ParseColor(value); c != None {
			a.Fg = c
		}
	case "bgcolor":
		if c := ParseColor(value); c != None {
			a.Bg = c
		}
	case "ansi-sgr":
		a = a.Merge(ParseSGR(value))
	case "ansi-color":
		if c := ParseANSI256(value); c != None {
			a.Fg = c
		}
	case "ansi-bgcolor":
		if c := ParseANSI256(value); c != None {
			a.Bg = c
		}
	default:
		return a, false
	}
	return a, true
}

// specStyles are the styles that need no definition.
var specStyles = []struct {
	name string
	attr Attr
}{
	{"b", Attr{Bold: FlagOn}},
	{"r", Attr{Reverse: FlagOn}},
	{"u", Attr{Underline: FlagOn}},
	{"i", Attr{Italic: FlagOn}},
	{"em", Attr{Bold: FlagOn}},
	{"url", Attr{Underline: FlagOn}},
}

// Style lays w over a when w names one of the styles that need no
// definition, which are b, r, u, i, em and url, or a color that
// [ColorByName] knows. The color sets the background when "on" came before
// it. Style reports whether w names one of them.
func (w SpecWord) Style(a Attr) (Attr, bool) {
	for _, s := range specStyles {
		if s.name == w.Name {
			return a.Merge(s.attr), true
		}
	}
	c, ok := ColorByName(w.Name)
	if !ok {
		return a, false
	}
	var ca Attr
	if w.Bg {
		ca.Bg = c
	} else {
		ca.Fg = c
	}
	return a.Merge(ca), true
}

// SGR returns the escape sequences that change what a terminal shows from
// the attributes from to the attributes to, on a terminal with palette p.
// It writes only what changes, and nothing for a part of to that says
// nothing. A color goes out as [Format] gives it. So on PaletteMono no
// color goes out, and bold, italic, underline and reverse still do, as
// rline writes them on a terminal that says that it has no color (D150).
//
// The order is the color, the background, bold, underline, reverse and
// italic, each in a sequence of its own, as rline writes them.
//
// On PaletteANSI8 bold is what makes a text color bright, so [Format] turns
// bold on for a bright color and off for a dim one. There bold stays on while
// the text color is bright, also when to.Bold is FlagOff, because turning it
// off makes the color dim. from.Bold and to.Bold say what was asked for, and
// not what a bright color did to bold (D167).
func SGR(from, to Attr, p Palette) string {
	var b strings.Builder
	cur, bold := from, to.Bold
	if p == PaletteANSI8 {
		if isBright8(from.Fg) {
			cur.Bold = FlagOn
		}
		// A color that goes out changes bold, so bold that to says nothing
		// about has to be what it was.
		if bold == FlagUnset {
			bold = from.Bold
		}
		if isBright8(to.Fg) || to.Fg == None && isBright8(from.Fg) {
			bold = FlagOn
		}
	}
	write := func(seq string) {
		b.WriteString(seq)
		cur = cur.Merge(ParseEscapeSGR(seq))
	}
	if to.Fg != cur.Fg {
		write(Format(p, to.Fg, false))
	}
	if to.Bg != cur.Bg {
		write(Format(p, to.Bg, true))
	}
	flag := func(to, cur Flag, on, off string) {
		switch to {
		case cur, FlagUnset:
		case FlagOn:
			write(CSI + on)
		default:
			write(CSI + off)
		}
	}
	flag(bold, cur.Bold, "1m", "22m")
	flag(to.Underline, cur.Underline, "4m", "24m")
	flag(to.Reverse, cur.Reverse, "7m", "27m")
	flag(to.Italic, cur.Italic, "3m", "23m")
	return b.String()
}

// SpecSGR returns the escape sequences that rline writes for the style spec
// on a terminal with palette p, after the attributes of the terminal are
// reset to its default. A program that writes its own text in the colors
// that rline uses can give it the palette of rline's Session.Palette.
//
// The spec takes the properties that [SpecWord.Property] reads, the styles
// and colors that [SpecWord.Style] reads, and "on" before a color for the
// background, such as "bold color=#ff8800 on navy". A style that rline's
// DefineStyle names is not known here, and is skipped as a word that names
// nothing.
//
// On PaletteMono, SpecSGR gives bold, italic, underline and reverse, and
// no color. Those are the bytes that rline writes on a terminal that says
// that it has no color, while its color is on. Session.Palette gives
// PaletteMono there, and also when rline's color is off and rline writes
// nothing. A program that wants no escape sequences at all when color is
// off checks for that itself (D150).
func SpecSGR(spec string, p Palette) string {
	words, _ := ScanSpec(spec)
	a := Attr{}
	for _, w := range words {
		if next, ok := w.Property(a); ok {
			a = next
			continue
		}
		a, _ = w.Style(a)
	}
	return SGR(DefaultAttr(), DefaultAttr().Merge(a), p)
}
