package capture

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// TestScreensRoundTrip checks that ParseScreens reads back what Encode
// wrote, with an empty row, a row of colors, a step that sends nothing, a
// step that sends a control byte, and a step that changes the size of the
// console, after which each screen has the new number of rows.
func TestScreensRoundTrip(t *testing.T) {
	t.Parallel()
	want := &Screens{
		Session: "round-trip",
		About:   "a recording made by hand",
		Cols:    10,
		Rows:    3,
		Default: 0x07,
		Steps: []ScreenStep{
			{Screen: Screen{Text: []string{"banner", "", "> "}, Colors: []string{"", "", "04*2 07*8"}, Row: 2, Col: 2}},
			{Send: []byte("ab\r"), Screen: Screen{Text: []string{"banner", "> ab", ""}, Colors: []string{"", "", ""}, Row: 2}},
			{Send: []byte("\x1b[A\x01"), Screen: Screen{Text: []string{"", "", ""}, Colors: []string{"70*10", "", ""}}},
			{Cols: 6, Rows: 2, Screen: Screen{Text: []string{"banner", "> "}, Colors: []string{"", "04*2 07*4"}, Row: 1, Col: 2}},
			{Send: []byte("c"), Screen: Screen{Text: []string{"> c", ""}, Colors: []string{"", ""}, Row: 0, Col: 3}},
		},
	}
	text := want.Encode()
	got, err := ParseScreens(text)
	if err != nil {
		t.Fatalf("reading back:\n%s\n%v", text, err)
	}
	if got.Encode() != text {
		t.Errorf("read back as\n%s\nwant\n%s", got.Encode(), text)
	}
	if got.Session != want.Session || got.About != want.About || got.Cols != 10 || got.Rows != 3 || got.Default != 7 {
		t.Errorf("the header read back as %+v", got)
	}
	for i := range want.Steps {
		if d := got.Steps[i].Screen.Diff(want.Steps[i].Screen); d != "" {
			t.Errorf("step %d: %s", i, d)
		}
		if string(got.Steps[i].Send) != string(want.Steps[i].Send) {
			t.Errorf("step %d sends %q, want %q", i, got.Steps[i].Send, want.Steps[i].Send)
		}
		if g, w := got.Steps[i], want.Steps[i]; g.Cols != w.Cols || g.Rows != w.Rows {
			t.Errorf("step %d changes the size to %dx%d, want %dx%d", i, g.Cols, g.Rows, w.Cols, w.Rows)
		}
	}
	if !strings.Contains(text, "## step 3\nsize: 6x2\nsend:") {
		t.Errorf("the step that changes the size has no size line after its heading:\n%s", text)
	}
}

// TestParseScreensRefusesBadText checks that a recording that is cut short,
// of another version, or with a row out of place is an error, and not a
// recording with less in it.
func TestParseScreensRefusesBadText(t *testing.T) {
	t.Parallel()
	good := (&Screens{
		Session: "s", Cols: 4, Rows: 2,
		Steps: []ScreenStep{{Screen: Screen{Text: []string{"ab", ""}, Colors: []string{"", ""}}}},
	}).Encode()
	for name, text := range map[string]string{
		"another version":                   strings.Replace(good, "screens v1", "screens v2", 1),
		"a transcript":                      "# rline capture transcript v1\nsession: s\n",
		"a row is missing":                  strings.Replace(good, "|\ncursor", "cursor", 1),
		"no cursor":                         strings.Replace(good, "cursor: 0,0\n", "", 1),
		"a bad size":                        strings.Replace(good, "size: 4x2", "size: four", 1),
		"a bad size of a step":              strings.Replace(good, "## step 0\n", "## step 0\nsize: four\n", 1),
		"more rows than the size of a step": strings.Replace(good, "## step 0\n", "## step 0\nsize: 4x1\n", 1),
		"colors of no row":                  strings.Replace(good, "colors:\n", "colors:\n9: 07*4\n", 1),
		"cut short":                         strings.SplitAfter(good, "send:\n\n")[0],
	} {
		if _, err := ParseScreens(text); !errors.Is(err, ErrBadRecording) {
			t.Errorf("%s: ParseScreens returned %v, want %v", name, err, ErrBadRecording)
		}
	}
}

// TestScreenDiff checks that Diff names the text, then the colors, then the
// cursor, and says nothing of two screens that are the same.
func TestScreenDiff(t *testing.T) {
	t.Parallel()
	base := Screen{Text: []string{"a", "b"}, Colors: []string{"", ""}, Row: 1, Col: 1}
	if d := base.Diff(base); d != "" {
		t.Errorf("a screen differs from itself: %s", d)
	}
	text, colors, cursor := base, base, base
	text.Text = []string{"a", "c"}
	colors.Colors = []string{"", "04*1"}
	cursor.Col = 0
	for _, tc := range []struct {
		name string
		got  Screen
		want string
	}{
		{"text", text, "row 1 shows"},
		{"colors", colors, "has the colors"},
		{"cursor", cursor, "the cursor is at row 1, column 0"},
	} {
		if d := tc.got.Diff(base); !strings.Contains(d, tc.want) {
			t.Errorf("%s: Diff said %q, want it to say %q", tc.name, d, tc.want)
		}
	}
}

// TestRowColors checks the runs that a row of attributes is written as.
func TestRowColors(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		attrs []uint16
		want  string
	}{
		{[]uint16{7, 7, 7}, ""},
		{[]uint16{4, 4, 7}, "04*2 07*1"},
		{[]uint16{0x8007, 7, 0x4f}, "8007*1 07*1 4f*1"},
	} {
		if got := rowColors(tc.attrs, 7); got != tc.want {
			t.Errorf("rowColors(%x) = %q, want %q", tc.attrs, got, tc.want)
		}
	}
}

// TestKeyStrokes checks the keys that the bytes of a session are typed as on
// a Windows console. The virtual key codes and the characters are the ones
// that a console delivers for each key, which TestWindowsKeyEventsBecomeSequences
// in the rline package turns back into these bytes.
func TestKeyStrokes(t *testing.T) {
	t.Parallel()
	ctrl := func(letter byte) keyStroke {
		return keyStroke{virt: uint16(letter), char: uint16(letter - 'A' + 1), state: leftCtrlPressed}
	}
	for _, tc := range []struct {
		send string
		want []keyStroke
	}{
		{"a1 ", []keyStroke{{virt: 'A', char: 'a'}, {virt: '1', char: '1'}, {virt: vkSpace, char: ' '}}},
		{KeyEnter + KeyTab, []keyStroke{{virt: vkReturn, char: '\r'}, {virt: vkTab, char: '\t'}}},
		{KeyShiftTab, []keyStroke{{virt: vkTab, char: '\t', state: shiftPressed}}},
		{KeyEscape, []keyStroke{{virt: vkEscape, char: 0x1b}}},
		{KeyEscape + "x", []keyStroke{{virt: vkEscape, char: 0x1b}, {virt: 'X', char: 'x'}}},
		{KeyBackspace, []keyStroke{{virt: vkBack, char: 0x08}}},
		{KeyUp + KeyDown + KeyRight + KeyLeft, []keyStroke{{virt: vkUp}, {virt: vkDown}, {virt: vkRight}, {virt: vkLeft}}},
		{KeyHome + KeyEnd + KeyF1, []keyStroke{{virt: vkHome}, {virt: vkEnd}, {virt: vkF1}}},
		{CtrlA + CtrlR + CtrlJ, []keyStroke{ctrl('A'), ctrl('R'), ctrl('J')}},
		{"α日", []keyStroke{{char: 0x03b1}, {char: 0x65e5}}},
		{"🍎", []keyStroke{{char: 0xd83c}, {char: 0xdf4e}}},
	} {
		got, err := keyStrokes(tc.send)
		if err != nil {
			t.Errorf("keyStrokes(%q): %v", tc.send, err)
			continue
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("keyStrokes(%q) = %+v, want %+v", tc.send, got, tc.want)
		}
	}
	for _, send := range []string{"\x1b[99~", "\x1bOQ", "a\xffb"} {
		if _, err := keyStrokes(send); !errors.Is(err, ErrUnknownKey) {
			t.Errorf("keyStrokes(%q) returned %v, want %v", send, err, ErrUnknownKey)
		}
	}
}

// TestEverySessionCanBeTyped checks that every recorded session holds only
// keys that RecordScreens can type on a Windows console, so that the first
// news of a new key is not a failed recording on Windows.
func TestEverySessionCanBeTyped(t *testing.T) {
	t.Parallel()
	for _, s := range Sessions {
		for i, step := range s.Steps {
			if _, err := keyStrokes(step.Send); err != nil {
				t.Errorf("session %s, step %d: %v", s.Name, i+1, err)
			}
		}
	}
}

// TestDeparturesAreWellFormed checks that each departure of rline's example
// from the C names a session that exists and steps that the session has. The
// recording of a session has one step more than the session, for the screen
// at the start.
func TestDeparturesAreWellFormed(t *testing.T) {
	t.Parallel()
	steps := make(map[string]int, len(Sessions))
	for _, s := range Sessions {
		steps[s.Name] = len(s.Steps) + 1
	}
	seen := make(map[string]bool)
	for _, d := range exampleDepartures {
		n, ok := steps[d.session]
		switch {
		case !ok:
			t.Errorf("a departure names the session %q, which does not exist", d.session)
		case seen[d.session]:
			t.Errorf("the session %q has two departures: put the steps in one", d.session)
		case len(d.steps) == 0 || d.why == "":
			t.Errorf("the departure of %q needs steps and a reason", d.session)
		}
		seen[d.session] = true
		for _, goos := range d.systems {
			if !slices.Contains([]string{"linux", "darwin", "windows"}, goos) {
				t.Errorf("the departure of %q names the system %q, which records nothing", d.session, goos)
			}
		}
		for _, step := range d.steps {
			if step < 1 || step >= n {
				t.Errorf("the departure of %q names step %d, and the session has steps 1 to %d", d.session, step, n-1)
			}
		}
	}
}

// TestDeparturesKeepToTheirSystems checks that a departure that names its
// systems is left out on the others, and that a departure that names no
// system, such as that of hangul-jamo, holds on every system. rline draws
// the line at once after a change of size on Linux, macOS and Windows, and
// the C draws it at the next key, so the steps of resize depart on all
// three. Until 2026-12-05 rline drew at the next key on Windows, and resize
// named Linux and macOS only (backlog item 189).
func TestDeparturesKeepToTheirSystems(t *testing.T) {
	t.Parallel()
	only := []departure{{session: "s", steps: []int{1}, systems: []string{"linux"}, why: "a test"}}
	for _, tc := range []struct {
		goos    string
		list    []departure
		session string
		want    []int
	}{
		{"linux", exampleDepartures, "resize", []int{2, 4, 6}},
		{"darwin", exampleDepartures, "resize", []int{2, 4, 6}},
		{"windows", exampleDepartures, "resize", []int{2, 4, 6}},
		{"linux", exampleDepartures, "hangul-jamo", []int{1}},
		{"windows", exampleDepartures, "hangul-jamo", []int{1}},
		{"linux", only, "s", []int{1}},
		{"windows", only, "s", nil},
	} {
		var got []int
		for step := range departuresOn(tc.list, tc.goos)[tc.session] {
			got = append(got, step)
		}
		slices.Sort(got)
		if !slices.Equal(got, tc.want) {
			t.Errorf("on %s the session %s departs at the steps %v, want %v", tc.goos, tc.session, got, tc.want)
		}
	}
}

// TestTheMarkOfTheCOnMacOSIsRead checks that a screen of the C demo from
// macOS, where a full row ends in a return symbol, is the same as rline's
// screen with a left arrow there (D114), and that every other difference
// still shows. It runs on every system, because it feeds the screens itself.
func TestTheMarkOfTheCOnMacOSIsRead(t *testing.T) {
	t.Parallel()
	screens := func(rows ...string) *Screens {
		return &Screens{Steps: []ScreenStep{
			{Screen: Screen{Text: []string{"banner"}}},
			{Screen: Screen{Text: rows, Colors: []string{"", "dim"}, Row: 1, Col: 14}},
		}}
	}
	const (
		full = "isoclin\u03b5> abcdefghij klmnopqrst uvwxyz"
		next = "        > 0123"
	)
	rline := screens(full+rlineMark, next)
	for _, tc := range []struct {
		goos string
		c    *Screens
		same bool
	}{
		{"darwin", screens(full+cMacOSMark, next), true},
		{"darwin", screens(full+rlineMark, next), true},
		{"linux", screens(full+rlineMark, next), true},
		{"linux", screens(full+cMacOSMark, next), false},
		{"windows", screens(full+cMacOSMark, next), false},
		{"darwin", screens(full+"Z"+cMacOSMark, next), false},
		{"darwin", screens(full+cMacOSMark, next+"4"), false},
		{"darwin", screens(full, next), false},
		{"darwin", screens(full+cMacOSMark+cMacOSMark, next), false},
	} {
		c := withTheMarkOfRline(tc.c, tc.goos)
		var diffs []string
		for i := range rline.Steps {
			if diff := rline.Steps[i].Screen.Diff(c.Steps[i].Screen); diff != "" {
				diffs = append(diffs, diff)
			}
		}
		if same := len(diffs) == 0; same != tc.same {
			t.Errorf("on %s, rline's %q against the C's %q: the same is %t, want %t: %q",
				tc.goos, rline.Steps[1].Screen.Text, tc.c.Steps[1].Screen.Text, same, tc.same, diffs)
		}
	}
	c := screens(full+cMacOSMark, next)
	_ = withTheMarkOfRline(c, "darwin")
	if got := c.Steps[1].Screen.Text[0]; got != full+cMacOSMark {
		t.Errorf("withTheMarkOfRline changed the screens it was given: the row reads %q, want %q",
			got, full+cMacOSMark)
	}
}

// departure is a session where rline's example, _examples/isocline, shows
// another screen than the C demo on purpose, and the steps after which it
// does. A step is counted as in a recording: step 0 is the screen at the
// start, and step 1 is the screen after the first input. systems are the
// values of runtime.GOOS where the steps depart, and empty means every
// system that records the session.
type departure struct {
	session string
	steps   []int
	systems []string
	why     string
}

// exampleDepartures are the steps where rline's example departs from the C
// demo. Every other step must show the same screen. TestExampleMatchesTheC
// holds both halves: a step listed here must differ, so that the list does
// not keep a departure that is gone.
//
// The list was made on 2026-12-02 by the same comparison on Linux, which
// read the bytes of rline's example and of the C demo as screens. The first
// run on Windows, on 2026-12-02, added the sessions completion and ctrl-d.
// The session completion went later on 2026-12-02 with its departure: the
// menu marked a directory with a slash, as readline's list does with
// mark-directories (D127), and the C marks it with a backslash on Windows.
// completion-words, which took its place, completes no directory.
// TestExampleFollowsTheCOnAResize added the session resize on Linux. The
// first run of resize on Windows, on 2026-12-05, found that rline draws at
// the next key there, as the C does, so its departure named Linux and macOS
// only (backlog item 144). Later on 2026-12-05 rline came to draw at once on
// Windows too (backlog item 189), and the departure named Windows again.
// Each later departure gets a line here with its reason.
var exampleDepartures = []departure{
	{
		session: "ctrl-d",
		steps:   []int{2},
		why: "at the end of the input rline leaves the cursor on the line, as readline " +
			"does with bracketed paste off (D74, D78). The Windows console has no " +
			"bracketed paste, so \"done\" follows the prompt. The C moves below the line first",
	},
	{
		session: "completion-menu",
		steps:   []int{3},
		why: "the menu puts in the suffix of the entry it shows, a space, as " +
			"readline's menu-complete does, so the cursor is one column further (D133)",
	},
	{
		session: "multiline",
		steps:   []int{2, 3, 4, 5},
		why: "Shift-Tab starts a new row in the C. rline takes readline's keys, " +
			"and readline binds nothing to Shift-Tab, so the line stays one row (D45)",
	},
	{
		session: "resize",
		steps:   []int{2, 4, 6},
		systems: []string{"linux", "darwin", "windows"},
		why: "rline draws the line again as soon as the size changes, as bash 5.3 does " +
			"on SIGWINCH and as rline does when the Windows console reports a new size. " +
			"The C draws it at the next key, which the step after each change " +
			"of size sends, and the screens after that key are the same",
	},
	{
		session: "hangul-jamo",
		steps:   []int{1},
		why: "rline measures the syllable U+1100 U+1161 U+11A8 as one grapheme cluster " +
			"of 2 columns, as bash 5.3 and every terminal that was measured draw it (D158). " +
			"The C raises the width of each code point to 1 on Windows, so it puts the " +
			"cursor 4 columns after the prompt",
	},
	{
		session: "history-search",
		steps:   []int{3, 4, 5, 6, 7},
		why: "Ctrl-R searches as readline does, with the prompt (reverse-i-search) " +
			"in the line, and Enter takes the line at once. The C searches below the " +
			"line, and Enter puts the entry in the line to edit (D45). rline's example " +
			"ends a step early, at the empty line that step 6 sends",
	},
}

// compareWithTheC compares the screens of rline's example with the screens
// of the C demo, step by step. departs holds the steps where the two differ
// on purpose, with the reason.
func compareWithTheC(t *testing.T, got, want *Screens, departs map[int]string) {
	t.Helper()
	for i := range max(len(got.Steps), len(want.Steps)) {
		diff := "rline's example ended before this step"
		switch {
		case i >= len(want.Steps):
			diff = "the C demo ended before this step"
		case i < len(got.Steps):
			diff = got.Steps[i].Screen.Diff(want.Steps[i].Screen)
		}
		why, departed := departs[i]
		switch {
		case diff == "" && departed:
			t.Errorf("step %d shows the same screen as the C now, and exampleDepartures "+
				"says it departs because %s. Take the step out of the list.", i, why)
		case diff != "" && departed:
			t.Logf("step %d departs from the C as it must: %s", i, why)
		case diff != "":
			t.Errorf("step %d: %s\nrline's example shows:\n%s\nthe C demo shows:\n%s",
				i, diff, screenAt(got, i), screenAt(want, i))
		}
	}
}

// The marks at the end of a row that filled the terminal. The C demo draws
// cMacOSMark on macOS and rlineMark on every other system. rline draws
// rlineMark on every system (D114).
const (
	rlineMark  = "\u2190"
	cMacOSMark = "\u21b5"
)

// withTheMarkOfRline returns the screens of the C demo, recorded on goos,
// with the mark that rline draws at the end of a full row. On macOS each
// return symbol becomes a left arrow, because rline draws the left arrow on
// every system (D114). The C draws the return symbol for nothing else, so no
// other text changes. The screens of every other system come back as they
// are. want is not changed.
func withTheMarkOfRline(want *Screens, goos string) *Screens {
	if goos != "darwin" {
		return want
	}
	r := *want
	r.Steps = make([]ScreenStep, len(want.Steps))
	for i, step := range want.Steps {
		text := make([]string, len(step.Screen.Text))
		for j, row := range step.Screen.Text {
			text[j] = strings.ReplaceAll(row, cMacOSMark, rlineMark)
		}
		step.Screen.Text = text
		r.Steps[i] = step
	}
	return &r
}

// screenAt returns the screen of step i of r, for a message.
func screenAt(r *Screens, i int) string {
	if i >= len(r.Steps) {
		return "<no screen>"
	}
	return r.Steps[i].Screen.String()
}

// departuresBySession returns the departures of exampleDepartures on the
// system goos, as a map from the name of a session to its steps, each with
// the reason why it departs.
func departuresBySession(goos string) map[string]map[int]string {
	return departuresOn(exampleDepartures, goos)
}

// departuresOn returns the departures of list on the system goos, as
// departuresBySession does.
func departuresOn(list []departure, goos string) map[string]map[int]string {
	departs := make(map[string]map[int]string)
	for _, d := range list {
		if len(d.systems) != 0 && !slices.Contains(d.systems, goos) {
			continue
		}
		departs[d.session] = make(map[int]string)
		for _, step := range d.steps {
			departs[d.session][step] = d.why
		}
	}
	return departs
}
