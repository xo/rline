package config

// This file turns the editor stanza into the options of rline, and a style
// of transit into the styles of rline that color the line. It follows
// repl/style.go of hail, where the keys came from (hail D33).

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/xo/rline"
	"github.com/xo/transit/styles"
)

// StylePrefix starts the name of each style that Styles defines in rline,
// so that it does not take the name of a style of rline, such as "type".
const StylePrefix = "config-"

// EditorOptions returns the options of rline that the editor stanza gives,
// the colors of the line, and a warning for each bad value. The colors are
// nil when editor.color is off.
//
// editor.bindings and editor.vi go to rline.WithInputrcLines, so that they
// apply after the inputrc file of the user. editor.vi is the line "set
// editing-mode vi" before the bindings, so that a binding goes to the keymap
// of vi mode, as hail D27 says, and again after them, so that vi mode wins
// over a line of the bindings.
func EditorOptions(e Editor, p Program) ([]rline.Option, *Styles, []string) {
	var opts []rline.Option
	var warnings []string
	if lines := inputrcLines(e); len(lines) > 0 {
		opts = append(opts, rline.WithInputrcLines(lines))
	}
	if !e.Color {
		// Only off goes to rline, so that a program that turns color off
		// for a pipe keeps it off.
		return append(opts, rline.WithColor(false)), nil, warnings
	}
	style, err := p.LoadStyle(e.Style)
	if err != nil {
		warnings = append(warnings, warning("editor.style", "%v: the style is %s", err, DefaultStyle))
		style, _ = p.LoadStyle(DefaultStyle)
	}
	s := newStyles(style, e.Styles, p.Captures)
	if p.Highlighter != nil {
		opts = append(opts, rline.WithHighlighter(p.Highlighter(s)))
	}
	return opts, s, warnings
}

// inputrcLines returns the lines of an inputrc file that editor.vi and
// editor.bindings give.
func inputrcLines(e Editor) []string {
	if !e.Vi {
		return e.Bindings
	}
	const vi = "set editing-mode vi"
	return append(append([]string{vi}, e.Bindings...), vi)
}

// IsStylePath reports whether the value of editor.style names a file and
// not a bundled style: it holds a slash or a backslash, or ends in ".json".
// An absolute path holds a separator, so it is a path too. The name of a
// bundled style has none of these.
func IsStylePath(value string) bool {
	return strings.ContainsAny(value, `/\`) || strings.HasSuffix(value, ".json")
}

// LoadStyle returns the style that a value of editor.style names: the style
// file at a path, when IsStylePath says so, or else the bundled style of a
// name, from Lookup. A path that starts with "~/" is in the home directory,
// and a relative path is relative to Dir. Empty is DefaultStyle.
func (p Program) LoadStyle(value string) (*styles.Style, error) {
	if value == "" {
		value = DefaultStyle
	}
	if !IsStylePath(value) {
		if p.Lookup != nil {
			if s, ok := p.Lookup(value); ok {
				return s, nil
			}
		}
		return nil, fmt.Errorf("%q: %w", value, ErrUnknownStyle)
	}
	path, err := p.expandHome(value)
	if err != nil {
		return nil, err
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(p.Dir, path)
	}
	read := p.ReadFile
	if read == nil {
		read = os.ReadFile
	}
	data, err := read(path)
	if err != nil {
		return nil, fmt.Errorf("reading the style file %s: %w", path, err)
	}
	s, err := styles.Parse(data)
	if err != nil {
		return nil, fmt.Errorf("reading the style file %s: %w", path, err)
	}
	return s, nil
}

// Styles holds the colors of the line: the style of transit, the styles of
// editor.styles over it, and the name of a style of rline for each capture
// name of the program.
type Styles struct {
	// Style is the style of transit that gives the colors, or nil when the
	// program has no DefaultStyle either.
	Style *styles.Style

	overrides map[string]string
	// names holds the name of the rline style of each capture that has a
	// color.
	names map[string]string
}

// newStyles returns the colors of style, with overrides over it, and a name
// for each capture that has a color.
func newStyles(style *styles.Style, overrides map[string]string, captures []string) *Styles {
	s := &Styles{Style: style, overrides: overrides, names: make(map[string]string)}
	for _, capture := range captures {
		// A name that starts with an underscore belongs to a predicate of
		// the query, and draws nothing.
		if strings.HasPrefix(capture, "_") || s.Spec(capture) == "" {
			continue
		}
		s.names[capture] = StylePrefix + strings.ReplaceAll(capture, ".", "-")
	}
	return s
}

// Name returns the name of the style of rline that draws the capture, as
// Define defines it, or "" for a capture that has no color or that is not
// one of Program.Captures.
func (s *Styles) Name(capture string) string {
	return s.names[capture]
}

// Define gives d a style of rline for each capture of Program.Captures that
// has a color. A *rline.Prompt is one. Call it after rline.New.
func (s *Styles) Define(d interface{ DefineStyle(name, spec string) }) {
	for capture, name := range s.names {
		d.DefineStyle(name, s.Spec(capture))
	}
}

// Spec returns the spec of the style of rline that draws the capture, or
// "" for one that has no color. The entry of editor.styles for the whole
// name wins, and then the entry for its longest prefix by dots, and then
// the style, as Lookup of transit tries the names.
func (s *Styles) Spec(capture string) string {
	if spec, ok := s.override(capture); ok {
		return spec
	}
	if s.Style == nil {
		return ""
	}
	return entrySpec(s.Style.Lookup(capture))
}

// SpecLanguage returns the spec of the style of rline that draws the capture
// in a language, such as "keyword" in "postgres", or "" for one that has no
// color. The entry of editor.styles wins, as Spec finds it, without the
// language. Then the style gives the entry, as LookupLanguage of transit
// tries the names: an entry for the language, such as "keyword.postgres",
// wins over "keyword". With no language, it is Spec (rline D144).
func (s *Styles) SpecLanguage(capture, language string) string {
	if spec, ok := s.override(capture); ok {
		return spec
	}
	if s.Style == nil {
		return ""
	}
	return entrySpec(s.Style.LookupLanguage(capture, language))
}

// override returns the spec that editor.styles gives the capture, and
// reports whether it gives one: the entry for the whole name, or else the
// entry for its longest prefix by dots.
func (s *Styles) override(capture string) (string, bool) {
	name := capture
	for {
		if v, ok := s.overrides[name]; ok {
			if e, err := styles.ParseEntry(v); err == nil {
				return entrySpec(e), true
			}
			// Not a style string of transit, so the spec of a style of
			// rline.
			return v, true
		}
		i := strings.LastIndexByte(name, '.')
		if i < 0 {
			return "", false
		}
		name = name[:i]
	}
}

// entrySpec returns the spec of the style of rline that draws the entry e:
// the words bold, italic and underline, and the colors. An RGB color goes
// to rline as it is, and rline reduces it to the colors of the terminal.
// One of the 16 ANSI colors and one of the 256 colors keep their numbers.
func entrySpec(e styles.Entry) string {
	var words []string
	if e.Bold {
		words = append(words, "bold")
	}
	if e.Italic {
		words = append(words, "italic")
	}
	if e.Underline {
		words = append(words, "underline")
	}
	words = appendColor(words, "color", e.Fg)
	words = appendColor(words, "bgcolor", e.Bg)
	return strings.Join(words, " ")
}

// appendColor appends the property of rline that sets the color c, such as
// "color=#c678dd" or "ansi-color=5".
func appendColor(words []string, property string, c styles.Color) []string {
	switch c.Kind {
	case styles.ColorANSI, styles.Color256:
		return append(words, "ansi-"+property+"="+strconv.FormatUint(uint64(c.Value), 10))
	case styles.ColorRGB:
		return append(words, fmt.Sprintf("%s=#%06x", property, c.Value&0xffffff))
	}
	return words
}
