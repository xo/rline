// Markup and highlighting: how a line is marked with attributes.
//
// The file reads bottom up. An attribute is an ansi.Attr and a run of them is
// an ansi.AttrBuf, both from the ansi package, which also holds the color an
// attribute carries and the reduction to what the terminal can show. Markup,
// written like [red]text[/red], is the way a program names a set of attributes
// in text. A highlighter marks stretches of a line and writes no tags at all.
//
// What is here is therefore the naming rather than the thing named: which
// words mean which attributes, and where a marked line meets rline's own text
// buffer. That is one subject, which is why it is one file.
//
// Ported from isocline/src/bbcode.c and highlight.c.

package rline

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/xo/rline/ansi"
	"github.com/xo/rline/internal/text"
)

// --------------------------------------------------------------------------
// attrbuf.go

// appendMarked adds s to the text buffer and gives every byte of it the attribute
// a. It returns the length of the text buffer afterwards.
//
// This is the one place an attribute buffer meets rline's own text buffer, so
// it stays here rather than in ansi, which knows nothing about a line.
//
// The attribute buffer may be nil, which appends the text and records no
// attributes.
func appendMarked(ab *ansi.AttrBuf, b *text.Buffer, s string, a ansi.Attr) int {
	if s == "" {
		return b.Length()
	}
	ab.SetAt(ab.Length(), len(s), a)
	return b.AppendString(s)
}

// --------------------------------------------------------------------------
// --------------------------------------------------------------------------
// bbcode.go

// --------------------------------------------------------------------------
// bbcode.go

// Markup for styled output, written like [red]text[/red].
//
// A tag opens a style, and a closing tag puts back what was there before, so
// tags nest. A tag can also name a width, which pads or cuts what it wraps.
//
// Ported from isocline/src/bbcode.c.

// align says where text sits inside a fixed width.
type align int

// align values.
const (
	alignLeft align = iota
	alignCenter
	alignRight
)

// widthSpec is a width given by a tag, written as
// <width>;<left|center|right>;<fill>;<cut>.
type widthSpec struct {
	// w is the width in columns. Zero means no width was given.
	w int

	// align says where the text sits when it is padded.
	align align

	// dots says to end cut text with "...".
	dots bool

	// fill is the byte to pad with. Zero means do not pad.
	fill byte
}

// bbTag is one open tag.
type bbTag struct {
	// name is what the tag was called: the first name in it, in lower case.
	//
	// The C means to record the name here, but it guards the assignment with
	// a test on the field it is about to write rather than on the value it is
	// writing, and the field starts as a null pointer, so the name is never
	// stored. The port stores it (D68). See closeTag for what it is for.
	name string

	// attr is what was in force before this tag opened.
	attr ansi.Attr

	// width is the width the tag asks for.
	width widthSpec

	// pos is where the text this tag wraps starts in the output.
	pos int
}

// bbStyle is a named set of attributes.
type bbStyle struct {
	name string
	attr ansi.Attr
}

// bbCode turns markup into text and attributes.
type bbCode struct {
	// term is where print writes.
	term *term

	// charset is how the bytes of the text make characters on the terminal,
	// which columnWidth measures by: one byte each on a terminal that does
	// not send UTF-8 (D111). The edit loop sets it.
	charset text.Encoding

	// tags is the stack of open tags, and styles are the ones defined by name.
	tags   []bbTag
	styles []bbStyle

	// Working buffers, kept so that printing does not allocate each time.
	out      text.Buffer
	outAttrs ansi.AttrBuf
	vout     text.Buffer
}

// newBBCode returns a bbCode that prints to term.
func newBBCode(t *term) *bbCode {
	return &bbCode{term: t}
}

// builtinStyles are the styles that need no definition.
var builtinStyles = []bbStyle{
	{"b", ansi.Attr{Bold: ansi.FlagOn}},
	{"r", ansi.Attr{Reverse: ansi.FlagOn}},
	{"u", ansi.Attr{Underline: ansi.FlagOn}},
	{"i", ansi.Attr{Italic: ansi.FlagOn}},
	{"em", ansi.Attr{Bold: ansi.FlagOn}},
	{"url", ansi.Attr{Underline: ansi.FlagOn}},
}

// styleAdd gives a name to a set of attributes.
func (bb *bbCode) styleAdd(name string, a ansi.Attr) {
	bb.styles = append(bb.styles, bbStyle{name: name, attr: a})
}

// styleDef gives a name to the attributes that the markup spec describes.
func (bb *bbCode) styleDef(name, spec string) {
	bb.styleAdd(name, bb.parseTagContent(spec).attr)
}

// style returns the attributes that a style name stands for.
func (bb *bbCode) style(name string) ansi.Attr {
	var t bbTag
	bb.updateWithStyles(&t, name, "", false)
	return t.attr
}

// pushTag puts a tag on the stack and returns where it landed.
func (bb *bbCode) pushTag(t bbTag) int {
	bb.tags = append(bb.tags, t)
	return len(bb.tags) - 1
}

// popTag takes the innermost tag off the stack.
func (bb *bbCode) popTag() bbTag {
	if len(bb.tags) == 0 {
		return bbTag{}
	}
	t := bb.tags[len(bb.tags)-1]
	bb.tags = bb.tags[:len(bb.tags)-1]
	return t
}

// openTag pushes the current attributes and returns what is in force inside
// the tag.
func (bb *bbCode) openTag(outPos int, t bbTag, current ansi.Attr) ansi.Attr {
	bb.pushTag(bbTag{name: t.name, attr: current, width: t.width, pos: outPos})
	return current.Merge(t.attr)
}

// closeTag closes the tag called name, and every tag opened inside it, so long
// as it was opened after base. It returns the tag and whether there was one.
// An empty name, as "[/]" has, closes the innermost tag. A name that no open
// tag has closes nothing, and the closing tag is ignored.
//
// This is what the C means to do. Its tags lose their names (see bbTag), so
// the first tag it pops always matches, and a closing tag closed whatever was
// innermost: "[b][i]x[/b]y" left y bold, not italic. The port matches by name
// (D68).
func (bb *bbCode) closeTag(base int, name string) (bbTag, bool) {
	if len(bb.tags) <= base {
		return bbTag{}, false
	}
	if name != "" {
		open := slices.IndexFunc(bb.tags[base:], func(t bbTag) bool { return t.name == name })
		if open < 0 {
			return bbTag{}, false
		}
		for len(bb.tags) > base+open+1 {
			bb.popTag()
		}
	}
	return bb.popTag(), true
}

//-------------------------------------------------------------
// Reading the parts of a tag
//-------------------------------------------------------------

// updateWidth reads a width, written as
// <width>;<left|center|right>;<fill>;<cut>.
//
// A width that is not a number leaves everything at nothing, except the fill,
// which keeps the default it was given.
func updateWidth(out *widthSpec, defaultFill byte, value string) {
	w := widthSpec{fill: defaultFill}
	defer func() { *out = w }()
	n, ok := text.Atoz(value)
	if !ok {
		return
	}
	w.w = n
	i := 0
	for i < len(value) && value[i] != ';' {
		i++
	}
	if i >= len(value) {
		return
	}
	i++
	field := func() string {
		start := i
		for i < len(value) && value[i] != ';' {
			i++
		}
		return value[start:i]
	}
	switch f := field(); {
	case len(f) == 4 && text.HasPrefixFold(f, "left"):
		w.align = alignLeft
	case len(f) == 5 && text.HasPrefixFold(f, "right"):
		w.align = alignRight
	case len(f) == 6 && text.HasPrefixFold(f, "center"):
		w.align = alignCenter
	}
	if i >= len(value) {
		return
	}
	i++
	if f := field(); len(f) == 1 {
		w.fill = f[0]
	}
	if i >= len(value) {
		return
	}
	i++
	f := field()
	if (len(f) == 2 && text.HasPrefixFold(f, "on")) || f == "1" {
		w.dots = true
	}
}

// switchFlag reads the value of a switch such as bold. No value, "on", "true"
// and "1" turn it on, and "off", "false" and "0" turn it off. Any other value
// leaves was as it is.
//
// This is what the C means to do. It uses each strcmp as a truth value rather
// than testing it against zero, and strcmp answers zero when the two strings
// are equal, so every value turned the switch on, and [bold=off] turned bold
// on. The port reads the value (D68).
func switchFlag(value string, was ansi.Flag) ansi.Flag {
	switch value {
	case "", "on", "true", "1":
		return ansi.FlagOn
	case "off", "false", "0":
		return ansi.FlagOff
	}
	return was
}

// updateProperty sets one named property on a tag. It returns the name the
// property is known by, or an empty string when the name is not a property at
// all.
func updateProperty(t *bbTag, name, value string) string {
	// A color of ansi.None names no color, and leaves what is there alone.
	switch name {
	case "bold":
		t.attr.Bold = switchFlag(value, t.attr.Bold)
	case "italic":
		t.attr.Italic = switchFlag(value, t.attr.Italic)
	case "underline":
		t.attr.Underline = switchFlag(value, t.attr.Underline)
	case "reverse":
		t.attr.Reverse = switchFlag(value, t.attr.Reverse)
	case "color":
		if c := ansi.ParseColor(value); c != ansi.None {
			t.attr.Fg = c
		}
	case "bgcolor":
		if c := ansi.ParseColor(value); c != ansi.None {
			t.attr.Bg = c
		}
	case "ansi-sgr":
		t.attr = t.attr.Merge(ansi.ParseSGR(value))
	case "ansi-color":
		if c := ansi.ParseANSI256(value); c != ansi.None {
			t.attr.Fg = c
		}
	case "ansi-bgcolor":
		if c := ansi.ParseANSI256(value); c != ansi.None {
			t.attr.Bg = c
		}
	case "width":
		updateWidth(&t.width, ' ', value)
	case "max-width":
		updateWidth(&t.width, 0, value)
		return "width"
	default:
		// Not a property. The caller goes on to the styles and color names.
		return ""
	}
	return name
}

// updateWithStyles applies one name and value to a tag. The name may be a
// property, a style defined by the caller, a builtin style, or an HTML color.
func (bb *bbCode) updateWithStyles(t *bbTag, name, value string, useBgColor bool) {
	// A bare hex value names a color.
	if strings.HasPrefix(name, "#") && value == "" {
		value = name
		name = "color"
		if useBgColor {
			name = "bgcolor"
		}
	}
	if updateProperty(t, name, value) != "" {
		return
	}
	// The styles defined by the caller are searched from the newest back, so a
	// later definition of the same name wins.
	for _, v := range slices.Backward(bb.styles) {
		if v.name == name {
			t.attr = t.attr.Merge(v.attr)
			return
		}
	}
	for _, s := range builtinStyles {
		if s.name == name {
			t.attr = t.attr.Merge(s.attr)
			return
		}
	}
	if c, ok := ansi.ColorByName(name); ok {
		var ca ansi.Attr
		if useBgColor {
			ca.Bg = c
		} else {
			ca.Fg = c
		}
		t.attr = t.attr.Merge(ca)
	}
}

//-------------------------------------------------------------
// Parsing a tag
//-------------------------------------------------------------

// isTagSpace reports whether c separates the parts of a tag.
func isTagSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r'
}

// parseSkipWhite steps over the spaces at i, stopping at the end of the tag.
func parseSkipWhite(s string, i int) int {
	for i < len(s) && s[i] != ']' && isTagSpace(s[i]) {
		i++
	}
	return i
}

// parseSkipToWhite steps to the next space and then over it.
func parseSkipToWhite(s string, i int) int {
	for i < len(s) && s[i] != ']' && !isTagSpace(s[i]) {
		i++
	}
	return parseSkipWhite(s, i)
}

// parseAttrName steps over the name at i.
//
// A name that starts with "#" is a hex color, and there the upper case letters
// run all the way to Z rather than stopping at F, which is what parseValue
// does. The two disagree, and the port keeps both.
func parseAttrName(s string, i int) int {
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

// isNameByte reports whether c may appear in a tag name.
func isNameByte(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') ||
		(c >= '0' && c <= '9') || c == '_' || c == '-'
}

// isValueByte reports whether c may appear in an unquoted value.
//
// The C stops the upper case range at F, unlike every other class here, so
// "[color=RED]" read as an empty value. The port takes every letter (D68).
func isValueByte(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') ||
		(c >= '0' && c <= '9') || c == '-' || c == '_'
}

// parseValue steps over the value at i and returns where it starts and ends,
// and where to carry on from.
//
// A quoted value takes anything up to the closing quote.
func parseValue(s string, i int) (int, int, int) {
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

// nameLimit is how long a tag name or value may be. The C copies each into a
// buffer of this size and leaves the buffer alone when it does not fit, which
// means reading whatever was there before. The port cuts instead.
const nameLimit = 127

// lowerTagText cuts text to the length a tag name may be and lowers it by the
// ASCII rule, which is what the C does before it looks anything up.
func lowerTagText(s string) string {
	if len(s) > nameLimit {
		s = s[:nameLimit]
	}
	b := []byte(s)
	for i := range b {
		b[i] = text.ASCIILower(b[i])
	}
	return string(b)
}

// parseTagValue reads one name and value from a tag and applies it. It returns
// the name it read and where to carry on from.
func (bb *bbCode) parseTagValue(t *bbTag, s string, i int) (string, int) {
	useBgColor := false
	idStart := i
	idEnd := parseAttrName(s, idStart)
	if idStart == idEnd {
		return "", parseSkipToWhite(s, idStart)
	}
	i = parseSkipWhite(s, idEnd)
	// "on" in front of a color name means the background, unless it is being
	// given a value of its own.
	if idEnd-idStart == 2 && text.CompareFoldN(s[idStart:], "on", 2) == 0 &&
		(i >= len(s) || s[i] != '=') {
		useBgColor = true
		idStart = i
		idEnd = parseAttrName(s, idStart)
		if idStart == idEnd {
			return "", parseSkipToWhite(s, idStart)
		}
		i = parseSkipWhite(s, idEnd)
	}
	valStart, valEnd := 0, 0
	if i < len(s) && s[i] == '=' {
		i = parseSkipWhite(s, i+1)
		valStart, valEnd, i = parseValue(s, i)
		i = parseSkipWhite(s, i)
	}
	name := lowerTagText(s[idStart:idEnd])
	bb.updateWithStyles(t, name, lowerTagText(s[valStart:valEnd]), useBgColor)
	return name, i
}

// parseTagValues reads every name and value in a tag. It returns the first
// name, which is what a "[!pre]" tag is closed by.
func (bb *bbCode) parseTagValues(t *bbTag, s string, i int) (string, int) {
	i = parseSkipWhite(s, i)
	first := ""
	count := 0
	for i < len(s) && s[i] != ']' {
		name, next := bb.parseTagValue(t, s, i)
		if count == 0 {
			first = name
		}
		i = next
		count++
	}
	if i < len(s) && s[i] == ']' {
		i++
	}
	return first, i
}

// parseTag reads a whole tag. It returns the first name in it, whether the tag
// opens or closes, whether it holds its content unread, and where to carry on.
func (bb *bbCode) parseTag(t *bbTag, s string, i int) (string, bool, bool, int) {
	open, pre := true, false
	if i >= len(s) || s[i] != '[' {
		return "", open, pre, i
	}
	i = parseSkipWhite(s, i+1)
	switch {
	case i < len(s) && s[i] == '!':
		pre = true
		i = parseSkipWhite(s, i+1)
	case i < len(s) && s[i] == '/':
		open = false
		i = parseSkipWhite(s, i+1)
	}
	name, i := bb.parseTagValues(t, s, i)
	return name, open, pre, i
}

// parseTagContent reads the inside of a tag, without the brackets.
func (bb *bbCode) parseTagContent(s string) bbTag {
	var t bbTag
	bb.parseTagValues(&t, s, 0)
	return t
}

// styleOpen opens a style on the terminal.
func (bb *bbCode) styleOpen(spec string) {
	t := bb.parseTagContent(spec)
	t.name, _ = bb.parseTagValues(&bbTag{}, spec, 0)
	bb.term.setAttr(bb.openTag(0, t, bb.term.attr))
}

// styleClose closes the innermost style on the terminal.
func (bb *bbCode) styleClose(spec string) {
	base := len(bb.tags) - 1
	name, _ := bb.parseTagValues(&bbTag{}, spec, 0)
	if prev, ok := bb.closeTag(base, name); ok {
		bb.term.setAttr(prev.attr)
	}
}

//-------------------------------------------------------------
// Fitting text to a width
//-------------------------------------------------------------

// restrictWidth pads or cuts the output from start so that it takes exactly
// the width the tag asked for.
func restrictWidth(start int, width widthSpec, out *text.Buffer, outAttrs *ansi.AttrBuf) {
	if width.w <= 0 {
		return
	}
	s := out.Bytes()[start:]
	length := len(s)
	// The text is measured as the buffer reads it, which is one byte for
	// each character on a terminal that does not send UTF-8 (D111).
	enc := out.Encoding()
	w := enc.StrWidth(s)
	switch {
	case w == width.w:
		return
	case w > width.w:
		// Too wide. Cut it, leaving room for the dots when they are wanted.
		inner := width.w
		if width.dots && width.w > 3 {
			inner = width.w - 3
		}
		if width.align == alignRight {
			ndel := enc.SkipUntilFit(s, inner)
			out.DeleteAt(start, ndel)
			outAttrs.DeleteAt(start, ndel)
			if inner < width.w {
				out.InsertAt("...", start)
				outAttrs.InsertAt(start, 3, outAttrs.At(start))
			}
			return
		}
		count := enc.TakeWhileFit(s, inner)
		out.DeleteAt(start+count, length-count)
		outAttrs.DeleteAt(start+count, length-count)
		if inner < width.w {
			appendMarked(outAttrs, out, "...", outAttrs.At(start))
		}
	default:
		// Too narrow. Pad it.
		diff := width.w - w
		padLeft, padRight := 0, 0
		switch width.align {
		case alignRight:
			padLeft = diff
		case alignLeft:
			padRight = diff
		default:
			padLeft = diff / 2
			padRight = diff - padLeft
		}
		if width.fill == 0 {
			return
		}
		if padLeft > 0 {
			a := outAttrs.At(start)
			for range padLeft {
				out.InsertByteAt(width.fill, start)
			}
			outAttrs.InsertAt(start, padLeft, a)
		}
		if padRight > 0 {
			a := outAttrs.At(out.Length() - 1)
			for range padRight {
				appendMarked(outAttrs, out, string(width.fill), a)
			}
		}
	}
}

//-------------------------------------------------------------
// Turning markup into text and attributes
//-------------------------------------------------------------

// processTag handles one tag at i and returns how many bytes it used.
func (bb *bbCode) processTag(s string, i, nestingBase int, out *text.Buffer, outAttrs *ansi.AttrBuf, cur *ansi.Attr) int {
	var t bbTag
	name, open, isPre, end := bb.parseTag(&t, s, i)
	switch {
	case open && !isPre:
		t.name = name
		*cur = bb.openTag(out.Length(), t, *cur)
	case open:
		// A "[!name]" tag holds everything up to its closing tag unread, so
		// markup inside it is text.
		a := cur.Merge(t.attr)
		closing := "[/" + name + "]"
		if at := strings.Index(s[end:], closing); at < 0 {
			appendMarked(outAttrs, out, s[end:], a)
			end = len(s)
		} else {
			appendMarked(outAttrs, out, s[end:end+at], a)
			end += at + len(closing)
		}
	default:
		if prev, ok := bb.closeTag(nestingBase, name); ok {
			*cur = prev.attr
			if prev.width.w > 0 {
				restrictWidth(prev.pos, prev.width, out, outAttrs)
			}
		}
	}
	return end - i
}

// appendTo turns markup into text in out and one attribute per byte in
// outAttrs, which may be nil when only the text is wanted.
func (bb *bbCode) appendTo(s string, out *text.Buffer, outAttrs *ansi.AttrBuf) {
	// The markup ends at a zero byte, as the string of the C ends there. The
	// text buffer stops at one too, and the attributes of the bytes after it
	// went in without their text, so that every later attribute was one byte
	// out. FuzzMarkup found it.
	if end := strings.IndexByte(s, 0); end >= 0 {
		s = s[:end]
	}
	var a ansi.Attr
	base := len(bb.tags)
	i := 0
	for i < len(s) {
		// Text with no markup in it goes across in one piece.
		n := 0
		for i+n < len(s) {
			c := s[i+n]
			if c == '[' || c == '\\' {
				break
			}
			// An escape sequence may hold a bracket, which is not a tag.
			if c == 0x1B && i+n+1 < len(s) && s[i+n+1] == '[' {
				n++
			}
			n++
		}
		if n > 0 {
			appendMarked(outAttrs, out, s[i:i+n], a)
			i += n
		}
		if i >= len(s) {
			break
		}
		switch s[i] {
		case '[':
			i += bb.processTag(s, i, base, out, outAttrs, &a)
		case '\\':
			if i+1 < len(s) && (s[i+1] == '\\' || s[i+1] == '[') {
				appendMarked(outAttrs, out, s[i+1:i+2], a)
				i += 2
				continue
			}
			appendMarked(outAttrs, out, s[i:i+1], a)
			i++
		}
	}
	// Anything still open is dropped.
	for len(bb.tags) > base {
		bb.popTag()
	}
}

// print writes markup to the terminal.
func (bb *bbCode) print(s string) {
	bb.appendTo(s, &bb.out, &bb.outAttrs)
	bb.term.writeFormatted(bb.out.String(), bb.outAttrs.Extend(bb.out.Length()))
	bb.outAttrs.Clear()
	bb.out.Clear()
}

// println writes markup to the terminal and ends the line.
func (bb *bbCode) println(s string) {
	bb.print(s)
	bb.term.writeln("")
}

// columnWidth returns how many columns the markup takes once the tags are
// taken out.
func (bb *bbCode) columnWidth(s string) int {
	if s == "" {
		return 0
	}
	bb.appendTo(s, &bb.vout, nil)
	w := bb.charset.StrWidth(bb.vout.Bytes())
	bb.vout.Clear()
	return w
}

// --------------------------------------------------------------------------
// bbcodecolors.go

// The HTML color names that bbcode markup accepts, such as [red]text[/red].
//
// The C keeps these in a sorted array and finds one with a binary search over
// strcmp. A map answers the same question, because the search is only ever for
// an exact match.
//
// Ported from isocline/src/bbcode_colors.c.

// --------------------------------------------------------------------------
// highlight.go

// Syntax highlighting.
//
// A highlighter is handed the line and marks stretches of it with a style. The
// marks land in an attribute buffer, one attribute per byte, which the edit
// loop then draws.
//
// Ported from isocline/src/highlight.c.

// Highlighter marks up a line. It is given the line and an environment to
// mark it through.
type Highlighter interface {
	Highlight(l *LineStyle)
}

// HighlighterFunc makes a Highlighter out of an ordinary function.
type HighlighterFunc func(l *LineStyle)

// Highlight satisfies Highlighter.
func (f HighlighterFunc) Highlight(l *LineStyle) { f(l) }

// LineStyle is a line and the attributes drawn over it.
//
// A highlighter is handed one of these, reads the line with Text, and calls
// Style or StyleRunes on the stretches it recognises. Anything it does
// not touch keeps the attributes of the terminal.
type LineStyle struct {
	// What is being marked, and where the marks go.
	input string
	attrs *ansi.AttrBuf

	// bb resolves a style name to attributes.
	bb *bbCode

	// The last character position that was turned into a byte position.
	// Highlighters walk a line from the front, so remembering one place stops
	// the walk being repeated from the start every time.
	cachedUPos int
	cachedCPos int

	// edit is how the line changed since the highlighter was last called,
	// and hasEdit says whether it was called before (D128).
	edit    Edit
	hasEdit bool
}

// Edit is how the line changed: the bytes from Start to OldEnd of Before
// became the bytes from Start to NewEnd of the line (D128).
//
// It has what the edit of an incremental parser, such as tree-sitter, asks
// for. The rows and the columns of the three places are not in it, and
// Before is, so that a highlighter can count them in the text that it needs.
type Edit struct {
	Start, OldEnd, NewEnd int
	Before                string
}

// highlighted is the text that a highlighter was last handed, so that the
// next call can say how the line changed (D128). ok says that a highlighter
// was handed a text since it was set.
type highlighted struct {
	text string
	ok   bool
}

// runHighlight fills attrs with one attribute per byte of s and then lets the
// highlighter mark it up. A nil highlighter leaves the line unmarked. last is
// what the highlighter was handed before, and runHighlight keeps s there. It
// can be nil.
func runHighlight(bb *bbCode, s string, attrs *ansi.AttrBuf, fn Highlighter, last *highlighted) {
	if len(s) == 0 {
		return
	}
	attrs.SetAt(0, len(s), ansi.Attr{})
	if fn == nil {
		return
	}
	ls := &LineStyle{input: s, attrs: attrs, bb: bb}
	if last != nil {
		if last.ok {
			ls.edit, ls.hasEdit = editBetween(last.text, s), true
		}
		last.text, last.ok = s, true
	}
	fn.Highlight(ls)
}

// editBetween returns the edit that makes before into after: the bytes that
// differ, between the start and the end that the two texts share. No end is
// inside a character of UTF-8. A typed a in aa gives a range at the end,
// which is not where the key went and is as good for a parser (D128).
func editBetween(before, after string) Edit {
	start := 0
	for start < len(before) && start < len(after) && before[start] == after[start] {
		start++
	}
	for start > 0 && ((start < len(before) && !utf8.RuneStart(before[start])) ||
		(start < len(after) && !utf8.RuneStart(after[start]))) {
		start--
	}
	end := 0
	for end < len(before)-start && end < len(after)-start &&
		before[len(before)-1-end] == after[len(after)-1-end] {
		end++
	}
	// The bytes of the shared end are the same in both texts, so one of
	// them says where a character starts.
	for end > 0 && !utf8.RuneStart(before[len(before)-end]) {
		end--
	}
	return Edit{Start: start, OldEnd: len(before) - end, NewEnd: len(after) - end, Before: before}
}

// Edit returns how the line changed since the highlighter was last called
// in this Session: in the same line, or in the line before for the first
// call of a line. One call can follow many changes, such as a paste or keys
// typed ahead, and the Edit covers them all. A move of the cursor alone
// gives an Edit whose three places are the same. Edit reports false on the
// first call after WithHighlighter or SetHighlighter, when nothing was
// handed before (D128).
func (l *LineStyle) Edit() (Edit, bool) {
	if l == nil {
		return Edit{}, false
	}
	return l.edit, l.hasEdit
}

// Text returns the line being marked up.
//
// A highlighter reads the line from here rather than being handed it
// separately, so that there is one copy of it and no way for the two to
// disagree.
func (l *LineStyle) Text() string {
	if l == nil {
		return ""
	}
	return l.input
}

// posAdjust turns a position and a count given in characters into one given in
// bytes. A negative value means characters, which is how a caller that counts
// in characters rather than bytes says so.
//
// Nothing reaches the negative position case, because the one public entry
// point refuses a negative position before it gets here. Only a negative count
// can arrive.
func (l *LineStyle) posAdjust(pos, count int) (int, int) {
	if pos >= len(l.input) {
		return pos, count
	}
	if pos >= 0 && count >= 0 {
		return pos, count
	}
	if pos < 0 {
		upos := -pos
		cpos, ucount := 0, 0
		if l.cachedUPos <= upos {
			ucount, cpos = l.cachedUPos, l.cachedCPos
		}
		for ucount < upos {
			next, _ := text.NextOfs([]byte(l.input), cpos)
			if next <= 0 {
				return pos, count
			}
			ucount++
			cpos += next
		}
		pos = cpos
		l.cachedUPos, l.cachedCPos = upos, cpos
	}
	if count < 0 {
		want := -count
		ucount, clen := 0, 0
		for ucount < want {
			next, _ := text.NextOfs([]byte(l.input), pos+clen)
			if next <= 0 {
				return pos, count
			}
			ucount++
			clen += next
		}
		count = clen
		if l.cachedCPos == pos {
			l.cachedUPos += ucount
			l.cachedCPos += clen
		}
	}
	return pos, count
}

// mark lays a over count bytes from pos.
func (l *LineStyle) mark(pos, count int, a ansi.Attr) {
	pos, count = l.posAdjust(pos, count)
	if pos < 0 || count <= 0 {
		return
	}
	l.attrs.UpdateAt(pos, count, a)
}

// Style marks count bytes from pos with a named style, such as "keyword" or
// a color name such as "red".
//
// A negative count means a number of characters rather than bytes, which is
// what a caller counting characters wants. A negative pos is refused, which is
// what the C does.
func (l *LineStyle) Style(pos, count int, style string) {
	if style == "" || pos < 0 {
		return
	}
	l.mark(pos, count, l.bb.style(style))
}

// StyleRunes marks count characters from pos with a named style.
//
// pos is still counted in bytes, because that is where the caller found the
// word; only the length is counted in characters. The name carries the unit
// because characters are the exception here: everywhere else in this package
// a count or an offset is in bytes, which is what indexes a Go string, and
// goes unnamed for the same reason strings.Index does not name it.
func (l *LineStyle) StyleRunes(pos, count int, style string) {
	if style == "" || pos < 0 {
		return
	}
	l.mark(pos, -count, l.bb.style(style))
}

// StyleMarkup styles the stretch of line that s covers, taking the styles
// from markup that spells out the same text.
//
// It is for a caller that would rather describe a whole line at once than a
// stretch at a time: pass the text and the same text with tags around it, and
// the tags decide the attributes.
//
// Only the attributes are taken. The text the markup produces is thrown away,
// and when the two disagree in length the marks simply run out and the rest of
// the line keeps what it had. The C writes a debug line about that, which the
// port drops because nothing reads it.
func (l *LineStyle) StyleMarkup(s, markup string) {
	if s == "" {
		return
	}
	var out text.Buffer
	var attrs ansi.AttrBuf
	l.bb.appendTo(markup, &out, &attrs)
	for i := range len(s) {
		l.attrs.UpdateAt(i, 1, attrs.At(i))
	}
}

// highlightMatchBraces marks the brace under the cursor and the one that goes
// with it, and marks a closing brace that has no partner as an error.
//
// An opening brace left unclosed at the end of the line is not marked, because
// the line is probably still being typed. A brace inside quotes is not
// marked and does not count, as in readline (D116). A closing brace goes with
// the nearest open brace of its own kind, as in readline (D117), so an
// opening brace is never marked as an error. The C matched every kind on one
// stack, and there it marked the "[" of "([)" and stepped over it.
func highlightMatchBraces(s string, attrs *ansi.AttrBuf, cursorPos int, braces string, matchAttr, errorAttr ansi.Attr) {
	var open [text.MaxBraceNesting + 1]text.OpenBrace
	nesting := 0
	quoted := text.Quoted(s, braces)
	for i := range len(s) {
		c := s[i]
		if quoted != nil && quoted[i] {
			continue
		}
		if closer, ok := text.BraceOpener(braces, c); ok {
			if nesting >= text.MaxBraceNesting {
				return // too deep to be worth following
			}
			open[nesting] = text.OpenBrace{Closer: closer, Pos: i, AtCursor: i == cursorPos-1}
			nesting++
			continue
		}
		if !text.IsBraceCloser(braces, c) {
			continue
		}
		j := text.LastOpen(open[:nesting], c)
		if j < 0 {
			attrs.UpdateAt(i, 1, errorAttr)
			continue
		}
		o := open[j]
		copy(open[j:], open[j+1:nesting])
		nesting--
		if i == cursorPos-1 || (o.AtCursor && o.Pos != i-1) {
			attrs.UpdateAt(o.Pos, 1, matchAttr)
			attrs.UpdateAt(i, 1, matchAttr)
		}
	}
}
