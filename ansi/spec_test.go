// Tests for reading a style spec and writing it as escape sequences.

package ansi

import (
	"slices"
	"strings"
	"testing"
)

// TestSpecSGRWritesTheStyle checks the escape sequences of SpecSGR (D149).
// Each want comes from the SGR codes that the ECMA-48 standard and xterm
// give: 1, 3, 4 and 7 turn bold, italic, underline and reverse on, 22 turns
// bold off, 30 to 37 and 90 to 97 set the color, 40 to 47 the background,
// and 38;5 and 38;2 a color of 256 and of 24 bits. A color that a palette
// does not have is made as Format makes it.
func TestSpecSGRWritesTheStyle(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		spec    string
		palette Palette
		want    string
	}{
		{"bold", PaletteANSI16, "\x1b[1m"},
		{"b i", PaletteANSI16, "\x1b[1m\x1b[3m"},
		// rline writes bold, underline, reverse and then italic.
		{"italic reverse underline bold", PaletteTrueColor, "\x1b[1m\x1b[4m\x1b[7m\x1b[3m"},
		{"u r em url", PaletteANSI256, "\x1b[1m\x1b[4m\x1b[7m"},
		// A switch that is off is the default, and goes out as nothing.
		{"bold=off", PaletteANSI16, ""},
		{"bold=on italic=1 underline=true", PaletteANSI16, "\x1b[1m\x1b[4m\x1b[3m"},
		{"ansi-color=1", PaletteANSI16, "\x1b[31m"},
		{"ansi-bgcolor=4", PaletteANSI16, "\x1b[44m"},
		{"ansi-color=200", PaletteANSI256, "\x1b[38;5;200m"},
		{"color=#ff8800", PaletteTrueColor, "\x1b[38;2;255;136;0m"},
		{"bgcolor=#ff8800", PaletteTrueColor, "\x1b[48;2;255;136;0m"},
		{"#ff8800", PaletteTrueColor, "\x1b[38;2;255;136;0m"},
		{"on #000080", PaletteTrueColor, "\x1b[48;2;0;0;128m"},
		{"ansi-navy on ansi-maroon", PaletteANSI16, "\x1b[34m\x1b[41m"},
		{"bold ansi-color=1", PaletteANSI16, "\x1b[31m\x1b[1m"},
		{`color="#FF8800" BOLD`, PaletteTrueColor, "\x1b[38;2;255;136;0m\x1b[1m"},
		// On eight colors bold is what makes a text color bright. So a dim
		// color turns bold off, a bright one turns it on, and bold stays on
		// with a bright one, also when the spec says that it is off (D167).
		{"ansi-color=1", PaletteANSI8, "\x1b[22;31m"},
		{"ansi-color=9", PaletteANSI8, "\x1b[1;31m"},
		{"ansi-color=9 bold", PaletteANSI8, "\x1b[1;31m"},
		{"ansi-color=9 bold=off", PaletteANSI8, "\x1b[1;31m"},
		{"color=#ff5555", PaletteANSI8, "\x1b[1;33m"},
		{"ansi-color=1 bold", PaletteANSI8, "\x1b[22;31m\x1b[1m"},
		// A dim background turns bold off after a bright text color, and a
		// bright background turns it on after a dim one.
		{"ansi-color=9 ansi-bgcolor=1", PaletteANSI8, "\x1b[1;31m\x1b[22;41m\x1b[1m"},
		{"ansi-color=1 ansi-bgcolor=9", PaletteANSI8, "\x1b[22;31m\x1b[1;41m\x1b[22m"},
		// On sixteen colors a bright color has a code of its own.
		{"ansi-color=9 bold=off", PaletteANSI16, "\x1b[91m"},
		// A word that names nothing is skipped.
		{"keyword", PaletteANSI16, ""},
		{"keyword bold", PaletteANSI16, "\x1b[1m"},
		{"", PaletteTrueColor, ""},
		// With no color, the switches go out and the colors do not, as
		// rline writes them on a terminal that says that it has no color
		// (D150).
		{"bold color=#ff8800", PaletteMono, "\x1b[1m"},
		{"italic on ansi-navy reverse", PaletteMono, "\x1b[7m\x1b[3m"},
		{"ansi-color=9 underline=off", PaletteMono, ""},
		{"color=#ff8800", PaletteMono, ""},
	} {
		if got := SpecSGR(tc.spec, tc.palette); got != tc.want {
			t.Errorf("SpecSGR(%q, %d) = %q, want %q", tc.spec, tc.palette, got, tc.want)
		}
	}
}

// TestSGRKeepsABrightColorOnEightColors checks each change between a default,
// a dim and a bright text color, with bold and without, on eight colors
// (D167). It follows what the bytes do to a terminal on which SGR 1 makes the
// color bright, and wants bold on for a bright color or for bold, and off for
// anything else.
func TestSGRKeepsABrightColorOnEightColors(t *testing.T) {
	t.Parallel()
	attrs := make([]Attr, 0, 24)
	for _, fg := range []Code{Default, Maroon, Red, RGB(255, 85, 85)} {
		for _, bg := range []Code{Default, Navy, Blue} {
			for _, bold := range []Flag{FlagOff, FlagOn} {
				a := DefaultAttr()
				a.Fg, a.Bg, a.Bold = fg, bg, bold
				attrs = append(attrs, a)
			}
		}
	}
	bold := func(a Attr) Flag {
		if a.Bold == FlagOn || a.Fg == Red || a.Fg.IsRGB() {
			return FlagOn
		}
		return FlagOff
	}
	for _, from := range attrs {
		for _, to := range attrs {
			seq := SGR(from, to, PaletteANSI8)
			got := bold(from)
			for part := range strings.SplitSeq(seq, CSI) {
				if b := ParseSGR(part).Bold; b != FlagUnset {
					got = b
				}
			}
			if want := bold(to); got != want {
				t.Errorf("SGR(%+v, %+v) = %q, which leaves bold %d, want %d", from, to, seq, got, want)
			}
			if from == to && seq != "" {
				t.Errorf("SGR(%+v, %+v) = %q, want nothing", from, to, seq)
			}
		}
	}
}

// TestScanSpecReadsTheWords checks the words of a spec and where ScanSpec
// stops, as the markup of rline reads the inside of a tag.
func TestScanSpecReadsTheWords(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		spec string
		want []SpecWord
		n    int
	}{
		{"bold color=red", []SpecWord{{Name: "bold"}, {Name: "color", Value: "red"}}, 14},
		{"  on  Navy ", []SpecWord{{Name: "navy", Bg: true}}, 11},
		{"on=x", []SpecWord{{Name: "on", Value: "x"}}, 4},
		{`width="1;]"]rest`, []SpecWord{{Name: "width", Value: "1;]"}}, 12},
		{"b]x", []SpecWord{{Name: "b"}}, 2},
		{"!x b", []SpecWord{{}, {Name: "b"}}, 4},
		{"on", []SpecWord{{}}, 2},
	} {
		got, n := ScanSpec(tc.spec)
		if !slices.Equal(got, tc.want) || n != tc.n {
			t.Errorf("ScanSpec(%q) = %+v, %d, want %+v, %d", tc.spec, got, n, tc.want, tc.n)
		}
	}
}
