package rline

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/xo/rline/ansi"
	"github.com/xo/rline/internal/pin"
	"github.com/xo/rline/internal/text"
)

const (
	// termCorpusPath holds what the C term.c wrote.
	termCorpusPath = "testdata/term.txt"

	// termProbePath is where tools/build-probe-term.sh puts the probe.
	termProbePath = ".build/probe-term"

	// termDeltaPath holds the lines of the corpus where the port does what
	// the C means rather than what it does (D68): a piece of the name of a
	// dumb terminal, such as "umb", is not taken for the whole name. It also
	// holds the names that rline edits for and the C does not, because bash
	// edits for them (D119): dumb, an empty TERM, cons25, and names that are
	// not emacs. Each entry is the line of the port and then the line of the
	// C.
	termDeltaPath = "testdata/term-delta.txt"
)

// termEnvVars are every variable that term_new and term_is_interactive read,
// and the two that termKindOf reads as well, as bash does (D119).
var termEnvVars = []string{
	"COLORTERM", "TERM", "NO_COLOR",
	"WT_SESSION", "ITERM_SESSION_ID", "VSCODE_PID",
	"COLUMNS", "LINES", "INSIDE_EMACS", "EMACS",
}

// fixedSize answers with the size of the pseudo-terminal the C probe uses.
type fixedSize struct {
	cols int
	rows int
}

func (f fixedSize) size() (int, int, bool) { return f.cols, f.rows, true }

// TestTermMatchesC replays the script that tools/probe-term.c runs and checks
// that the Go port writes the same bytes and keeps the same state.
func TestTermMatchesC(t *testing.T) {
	if *update {
		termRegenerate(t)
	}
	b, err := os.ReadFile(termCorpusPath)
	if err != nil {
		t.Fatalf("reading the corpus: %v (run tools/build-probe-term.sh, then go test -update)", err)
	}
	want := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	got := termReplay(t)
	if len(got) != len(want) {
		t.Errorf("the replay produced %d lines and the corpus holds %d", len(got), len(want))
	}
	var delta strings.Builder
	for i := range max(len(got), len(want)) {
		g, w := lineAt(got, i), lineAt(want, i)
		if g != w {
			fmt.Fprintf(&delta, "%d: %s\n  C: %s\n", i+1, g, w)
		}
	}
	compareDelta(t, termDeltaPath, "TestTermMatchesC", delta.String())
}

// termReplay runs the same script as the C probe and returns the lines it
// would print.
func termReplay(t *testing.T) []string {
	t.Helper()
	restore := saveEnv(t)
	defer restore()

	var out []string
	var sink bytes.Buffer
	emit := func(tag string) {
		out = append(out, "out "+tag+" "+escapeTerm(sink.Bytes()))
		sink.Reset()
	}
	newT := func() *term {
		return newTerm(&sink, termOptions{Color: true, Sizer: fixedSize{cols: 80, rows: 24}})
	}

	// Palette detection.
	for i, e := range termEnvCases {
		setTermEnv(e[0], e[1], e[2])
		tm := newT()
		out = append(out, fmt.Sprintf("palette %d %d %d %d", i, tm.palette, boolInt(!tm.color), tm.colorBits()))
		tm.restore()
		emit("discard")
	}

	// term_is_interactive.
	for _, name := range termInteractiveCases {
		// The probe always sets TERM here, including to the empty string,
		// which is a case of its own.
		for _, k := range termEnvVars {
			_ = os.Unsetenv(k)
		}
		_ = os.Setenv("TERM", name) //nolint:usetesting // must unset the others too
		tm := newT()
		out = append(out, "interactive "+escapeTerm([]byte(name))+" "+fmt.Sprint(boolInt(isInteractive())))
		tm.restore()
		emit("discard")
	}

	// Writing.
	setTermEnv("", "xterm-256color", "")
	for i, s := range termWriteCases {
		tm := newT()
		tm.setBufferMode(unbuffered)
		emit("discard")
		tm.write(s)
		tm.flush()
		emit("write")
		out = append(out, fmt.Sprintf("attrafter %d %s", i, attrString(tm.attr)))
		tm.restore()
		emit("discard")
	}

	// Cursor movement, line clearing and the plain attribute setters.
	{
		tm := newT()
		tm.setBufferMode(unbuffered)
		emit("discard")
		step := func(tag string, fn func()) {
			fn()
			tm.flush()
			emit(tag)
		}
		for _, n := range []int{-1, 0, 1, 2, 10, 999} {
			step("left", func() { tm.left(n) })
			step("right", func() { tm.right(n) })
			step("up", func() { tm.up(n) })
			step("down", func() { tm.down(n) })
		}
		step("clearline", tm.clearLine)
		step("cleareol", tm.clearToEndOfLine)
		step("startline", tm.startOfLine)
		step("attrreset", tm.attrReset)
		step("ul1", func() { tm.underline(true) })
		step("ul0", func() { tm.underline(false) })
		step("rev1", func() { tm.reverse(true) })
		step("rev0", func() { tm.reverse(false) })
		step("bold1", func() { tm.bold(true) })
		step("bold0", func() { tm.bold(false) })
		step("it1", func() { tm.italic(true) })
		step("it0", func() { tm.italic(false) })
		step("writeln", func() { tm.writeln("ln") })
		step("writechar", func() { tm.writeChar('x') })
		step("writecharnl", func() { tm.writeChar('\n') })
		step("repeat3", func() { tm.writeRepeat("ab", 3) })
		step("repeat0", func() { tm.writeRepeat("ab", 0) })
		step("repeatneg", func() { tm.writeRepeat("ab", -1) })
		out = append(out, fmt.Sprintf("dim %d %d", tm.width, tm.height))
		tm.restore()
		emit("discard")
	}

	// Setting attributes.
	{
		tm := newT()
		tm.setBufferMode(unbuffered)
		emit("discard")
		for i, s := range []string{"1", "1", "31", "31", "0", "4", "38;5;33", "38;2;1;2;3", "22", ""} {
			tm.setAttr(ansi.ParseSGR(s))
			tm.flush()
			emit("setattr")
			out = append(out, fmt.Sprintf("attrstate %d %s", i, attrString(tm.attr)))
		}
		tm.restore()
		emit("discard")
	}

	// Formatted output.
	{
		tm := newT()
		tm.setBufferMode(unbuffered)
		emit("discard")
		ab := &ansi.AttrBuf{}
		sb := &text.Buffer{}
		appendMarked(ab, sb, "red", ansi.ParseSGR("31"))
		appendMarked(ab, sb, "plain", ansi.Attr{})
		appendMarked(ab, sb, "bold", ansi.ParseSGR("1"))
		s := sb.String()
		tm.writeFormatted(s, ab.Extend(sb.Length()))
		tm.flush()
		emit("formatted")
		tm.writeFormatted(s, nil)
		tm.flush()
		emit("formattednull")
		tm.restore()
		emit("discard")
	}

	// Buffer modes.
	{
		tm := newT()
		emit("discard")
		out = append(out, fmt.Sprintf("bufmode %d", tm.setBufferMode(buffered)))
		tm.write("buffered")
		emit("buffered_nothing")
		tm.flush()
		emit("buffered_flushed")
		out = append(out, fmt.Sprintf("bufmode %d", tm.setBufferMode(lineBuffered)))
		tm.write("no newline")
		emit("line_nothing")
		tm.write(" and\n")
		emit("line_flushed")
		out = append(out, fmt.Sprintf("bufmode %d", tm.setBufferMode(unbuffered)))
		emit("unbuffered_switch")
		tm.write("direct")
		emit("unbuffered")
		tm.restore()
		emit("discard")
	}
	return out
}

// termEnvCases are the environments the probe tests palette detection with.
var termEnvCases = [][3]string{
	{"", "", ""},
	{"truecolor", "", ""}, {"24bit", "", ""}, {"direct", "", ""},
	{"8bit", "", ""}, {"256color", "", ""}, {"4bit", "", ""},
	{"16color", "", ""}, {"3bit", "", ""}, {"8color", "", ""},
	{"1bit", "", ""}, {"nocolor", "", ""}, {"monochrome", "", ""},
	{"", "xterm", ""}, {"", "xterm-256color", ""}, {"", "xterm-truecolor", ""},
	{"", "alacritty", ""}, {"", "kitty", ""}, {"", "gnome", ""},
	{"", "screen-16color", ""}, {"", "vt100-8color", ""}, {"", "dumb", ""},
	{"", "monochrome", ""}, {"", "linux", ""},
	{"truecolor", "dumb", ""},
	{"", "", "1"}, {"truecolor", "", "1"},
	{"\x00", "\x00", ""}, // both set but empty, which the probe writes as ""
}

// termInteractiveCases are the TERM values the probe tests.
var termInteractiveCases = []string{
	"dumb", "DUMB", "cons25", "emacs", "EMACS", "xterm", "", "b|DUMB",
	"umb", "25|CONS", "|", "dum", "screen",
}

// termWriteCases are the strings the probe writes.
var termWriteCases = []string{
	"", "a", "hello", "line\nnext", "tab\there", "cr\rhere",
	"\x01\x02", "\x07bell", "\x08back", "\x0b\x0c", "\x1b", "\x1b[",
	"\x1b[m", "\x1b[31m", "\x1b[1;4mbold", "\x1b[0m", "\x1b]0;title\x07",
	"\xc3\xa9", "\xe6\x97\xa5\xe6\x9c\xac", "\xff", "a\xffb",
	"\xf0\x9f\x98\x80", "mixed \x1b[32mgreen\x1b[39m end",
}

// setTermEnv clears every variable term reads and sets the ones given. An
// empty value means the variable stays unset, and "\x00" means it is set to
// the empty string.
func setTermEnv(colorterm, termName, nocolor string) {
	for _, k := range termEnvVars {
		_ = os.Unsetenv(k)
	}
	// t.Setenv cannot help here: the replay has to unset variables as well as
	// set them, and the testing package offers no way to unset one.
	set := func(k, v string) {
		switch v {
		case "":
			return
		case "\x00":
			_ = os.Setenv(k, "") //nolint:usetesting // paired with Unsetenv above
		default:
			_ = os.Setenv(k, v) //nolint:usetesting // paired with Unsetenv above
		}
	}
	set("COLORTERM", colorterm)
	set("TERM", termName)
	set("NO_COLOR", nocolor)
}

// saveEnv records every variable term reads, and returns a function that puts
// them back.
func saveEnv(t *testing.T) func() {
	t.Helper()
	saved := make(map[string]*string, len(termEnvVars))
	for _, k := range termEnvVars {
		if v, ok := os.LookupEnv(k); ok {
			saved[k] = &v
		} else {
			saved[k] = nil
		}
	}
	return func() {
		for k, v := range saved {
			if v == nil {
				_ = os.Unsetenv(k)
				continue
			}
			_ = os.Setenv(k, *v) //nolint:usetesting // restoring what was saved
		}
	}
}

// escapeTerm renders bytes the way the C probe prints them.
func escapeTerm(b []byte) string {
	if len(b) == 0 {
		return "-"
	}
	var sb strings.Builder
	for _, c := range b {
		switch {
		case c == 0x1b:
			sb.WriteString(`\e`)
		case c == '\\':
			sb.WriteString(`\\`)
		case c == '\r':
			sb.WriteString(`\r`)
		case c == '\n':
			sb.WriteString(`\n`)
		case c == '\t':
			sb.WriteString(`\t`)
		case c < 0x20 || c >= 0x7f:
			fmt.Fprintf(&sb, `\x%02x`, c)
		default:
			sb.WriteByte(c)
		}
	}
	return sb.String()
}

// termRegenerate runs the C probe and writes the corpus.
func termRegenerate(t *testing.T) {
	t.Helper()
	if _, err := os.Stat(termProbePath); err != nil {
		t.Fatalf("no probe at %s: run tools/build-probe-term.sh", termProbePath)
	}
	if err := pin.Check(termProbePath); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(termProbePath).Output()
	if err != nil {
		t.Fatalf("running the probe: %v", err)
	}
	if err := os.WriteFile(termCorpusPath, out, 0o644); err != nil {
		t.Fatalf("writing %s: %v", termCorpusPath, err)
	}
	t.Logf("wrote %s: %d bytes", termCorpusPath, len(out))
}

// TestSpecSGRIsWhatTheTermWrites checks that ansi.SpecSGR gives the bytes
// that rline writes for a style that DefineStyle names with the same spec,
// on each palette, after the attributes are reset (D149). On PaletteMono
// the term has its color on, as on a terminal whose TERM says that it has
// no color, and writes the switches and no color (D150).
func TestSpecSGRIsWhatTheTermWrites(t *testing.T) {
	t.Parallel()
	specs := []string{
		"bold",
		"italic underline reverse",
		"bold color=#ff8800 bgcolor=#000080",
		"ansi-color=9 bold=off",
		"ansi-color=200 ansi-bgcolor=3",
		"on ansi-navy u",
		"color=teal italic=off",
		"#123456 on #abcdef",
		"keyword",
	}
	for _, palette := range []ansi.Palette{ansi.PaletteMono, ansi.PaletteANSI8, ansi.PaletteANSI16, ansi.PaletteANSI256, ansi.PaletteTrueColor} {
		for _, spec := range specs {
			var sink bytes.Buffer
			tm := newTerm(&sink, termOptions{Color: true, Quiet: true, Sizer: fixedSize{cols: 80, rows: 24}})
			tm.color, tm.palette = true, palette
			bb := newBBCode(tm)
			bb.styleDef("style", spec)
			tm.writeFormatted("x", []ansi.Attr{bb.style("style")})
			tm.flush()
			got, _, _ := strings.Cut(sink.String(), "x")
			if want := ansi.SpecSGR(spec, palette); got != want {
				t.Errorf("on palette %d, rline wrote %q for %q, and SpecSGR gives %q", palette, got, spec, want)
			}
		}
	}
}

// TestAnApproximateColorGoesOutOnce checks that setAttr writes a color that
// the palette has to match to a near one only once, when the same
// attributes are set again. Reading back the sequence that went out would
// record the near color, and the next call would send it again.
func TestAnApproximateColorGoesOutOnce(t *testing.T) {
	t.Parallel()
	for _, a := range []ansi.Attr{{Fg: ansi.RGB(250, 100, 7)}, {Bg: ansi.RGB(250, 100, 7)}} {
		var sink bytes.Buffer
		tm := newTerm(&sink, termOptions{Color: true, Quiet: true, Sizer: fixedSize{cols: 80, rows: 24}})
		tm.color, tm.palette = true, ansi.PaletteANSI256
		tm.setAttr(a)
		tm.flush()
		if sink.Len() == 0 {
			t.Fatalf("setAttr(%+v) wrote nothing", a)
		}
		sink.Reset()
		tm.setAttr(a)
		tm.flush()
		if sink.Len() != 0 {
			t.Errorf("setAttr(%+v) wrote %q the second time, want nothing", a, sink.String())
		}
	}
}

// TestABrightColorGoesOutOnceOnEightColors checks that setAttr writes a
// bright color on eight colors only once when the same attributes are set
// again, and that bold goes off when the color does (D167).
func TestABrightColorGoesOutOnceOnEightColors(t *testing.T) {
	t.Parallel()
	var sink bytes.Buffer
	tm := newTerm(&sink, termOptions{Color: true, Quiet: true, Sizer: fixedSize{cols: 80, rows: 24}})
	tm.color, tm.palette = true, ansi.PaletteANSI8
	bright := ansi.DefaultAttr()
	bright.Fg = ansi.Red
	for i, step := range []struct {
		attr ansi.Attr
		want string
	}{
		{ansi.DefaultAttr(), ""},
		{bright, "\x1b[1;31m"},
		{bright, ""},
		{ansi.DefaultAttr(), "\x1b[22;39m"},
	} {
		if i == 0 {
			tm.attrReset()
			tm.flush()
			sink.Reset()
		}
		tm.setAttr(step.attr)
		tm.flush()
		if got := sink.String(); got != step.want {
			t.Errorf("step %d wrote %q, want %q", i, got, step.want)
		}
		sink.Reset()
	}
}

// TestAColorInsideABrightOneIsNotBold checks nested markup on eight colors.
// The bold that makes the outer color bright must not reach the dim color
// inside it, and bold that the markup asks for must (D167).
func TestAColorInsideABrightOneIsNotBold(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ markup, want string }{
		{
			"[ansi-red]a[ansi-maroon]b[/]c[/]d",
			"\x1b[1;31ma\x1b[22;31mb\x1b[1;31mc\x1b[22;39md",
		},
		{
			"[b][ansi-red]a[/][ansi-maroon]b[/]c[/]d",
			"\x1b[1;31ma\x1b[22;31m\x1b[1mb\x1b[22;39m\x1b[1mc\x1b[22md",
		},
	} {
		var sink bytes.Buffer
		tm := newTerm(&sink, termOptions{Color: true, Quiet: true, Sizer: fixedSize{cols: 80, rows: 24}})
		tm.color, tm.palette = true, ansi.PaletteANSI8
		tm.attr = ansi.DefaultAttr()
		newBBCode(tm).print(tc.markup)
		tm.flush()
		if got := sink.String(); got != tc.want {
			t.Errorf("%q wrote %q, want %q", tc.markup, got, tc.want)
		}
	}
}
