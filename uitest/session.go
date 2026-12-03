package main

import (
	"slices"
	"time"
)

// A Session is a scripted run: what to type, in order, and how long to let
// the program answer before typing the next thing.
//
// It is deliberately the same shape as internal/capture's Session, because
// the two are the same idea at different layers. That one sends bytes to a
// pseudo-terminal; this one types keys at a terminal emulator and lets the
// emulator decide which bytes those become.
type Session struct {
	// Name identifies the session and names its artifacts.
	Name string

	// About says what the session exercises, for whoever reads the
	// screenshot later and wonders what they are looking at.
	About string

	// Keys are typed in order. See Step.
	Keys []Step

	// Quiet is how long the program must be left alone after the last key
	// before the screen is photographed. Zero means DefaultQuiet.
	Quiet time.Duration

	// Watch says this session produces pictures to look at and no golden
	// log to compare.
	//
	// For a session whose behaviour this harness cannot pin down, or that a
	// person must judge, such as the checks that hold rline against bash. A
	// golden that is usually right is worse than none, because the failures
	// teach whoever sees them to rerun rather than to look.
	//
	// The screenshots are still taken and are still the point of the
	// session. What is given up is the mechanical check, and that is said
	// here rather than left for somebody to infer from a test that flakes.
	Watch bool

	// Program is the program that the session types into: progSQL, the
	// zero value, progBashExample or progBash. progBash is GNU bash itself,
	// so that a person can hold what rline draws against what bash draws in
	// the same terminal.
	Program string

	// Prompt is the prompt, for progBashExample and progBash. Empty means
	// "$ ".
	Prompt string

	// Env is set for the program, and not for the terminal, such as a
	// locale.
	Env []string

	// Setup, when set, runs before the terminal opens, with the home
	// directory of the run. It returns more of the program's environment.
	Setup func(home string) ([]string, error)

	// Inputrc holds the lines of the inputrc file that the program reads.
	// The file is written for every run, and INPUTRC names it, so that
	// bash and the bash example never read /etc/inputrc. The SQL example
	// reads it only when it holds a line.
	Inputrc []string

	// Cols and Rows are the size the terminal opens at. Zero means the
	// constants Cols and Rows.
	Cols, Rows int

	// Terminal, when set, runs the session only in the terminal of that
	// name.
	Terminal string
}

// The programs that a session can type into.
const (
	// progSQL is the SQL example, _examples/sql.
	progSQL = ""
	// progBashExample is the bash example, _examples/bash.
	progBashExample = "bash-example"
	// progBash is GNU bash, run with no startup files under script(1), which
	// writes what bash draws to the log.
	progBash = "bash"
)

// A Step is one thing to type.
//
// Text is typed literally. Key names a key that has no character: it is the
// name the platform's injector uses, with modifiers joined by a plus, such as
// "Return", "Up", "ctrl+a" or "alt+BackSpace". Exactly one of the two is set.
//
// The distinction matters more here than it looks. Typing the letter a and
// pressing ctrl+a reach the program as different bytes, and which bytes they
// are is the emulator's decision rather than ours. That decision is most of
// what these tests exist to record.
type Step struct {
	Text string
	Key  string

	// Cols and Rows, when both are set, resize the window instead of typing.
	//
	// A resize is the one thing a person does to a terminal that the program
	// has to answer without being asked: the width changes underneath it, a
	// line that fitted no longer does, and the editor has to work out where
	// the cursor now is and repaint from there. It is also where the corpus
	// can say least, because the recording was made at one size.
	Cols, Rows int

	// Wait overrides the session's quiet period after this step.
	Wait time.Duration
}

// Typing returns a Step that types text.
func Typing(text string) Step { return Step{Text: text} }

// Press returns a Step that presses a named key.
func Press(key string) Step { return Step{Key: key} }

// Resize returns a Step that resizes the window to cols by rows.
func Resize(cols, rows int) Step { return Step{Cols: cols, Rows: rows} }

// Default limits.
const (
	// DefaultQuiet is how long to leave the program alone before deciding it
	// has finished drawing.
	//
	// It has to be longer than the longest redraw the program delays on its
	// own, or quiescence is not quiescence. rline draws a hint after
	// DefaultHintDelay of no typing, which is 400ms, and this was 400ms as
	// well: the log went quiet and the hint landed at about the same moment,
	// so the next key raced it and any session that typed a word with a
	// completion behind it differed between runs. The history session caught
	// it — a hint in the blessed log, the next keystroke in its place on the
	// rerun.
	//
	// So this is comfortably past that delay rather than equal to it. It
	// also has to clear the emulator's own frame, because a screenshot taken
	// mid-frame is a flake nobody will reproduce. Anything that changes
	// DefaultHintDelay has to change this with it.
	DefaultQuiet = 900 * time.Millisecond

	// DefaultStart is how long to wait for the terminal to open and the
	// program inside it to draw its first prompt. Opening a window, creating
	// a GPU surface and loading fonts is slower than anything that happens
	// afterwards.
	DefaultStart = 5 * time.Second

	// Cols and Rows are the terminal size every session runs at. Fixed, so
	// that a screenshot from one run can be held against another.
	Cols = 80
	Rows = 24

	// hintSettle is the wait after a step in a session that is about hints
	// or completion.
	//
	// Those are the one thing here that quiescence cannot time. The hint is
	// drawn after rline's own delay of no typing — DefaultHintDelay, 400ms —
	// so the log goes quiet *before* the hint appears, and a step that waits
	// only for quiet sends its next key into the gap. That is not
	// theoretical: a completion session flaked once in three runs, Tab
	// arriving while the hint was still pending and completing nothing.
	//
	// So these steps wait a fixed time that comfortably clears the delay
	// rather than waiting for the log. Anything here that changes
	// DefaultHintDelay has to change this with it.
	hintSettle = 1500 * time.Millisecond
)

// sessions are the scripted runs. Keep each one small and about one thing:
// the artifact is a picture, and a picture of twelve different features tells
// nobody which of them regressed.
var sessions = slices.Concat([]Session{
	{
		// The one that becomes the recording in the top-level README, which
		// is why it is paced rather than terse: it has to be watchable at
		// normal speed by somebody who has never seen the library.
		//
		// Tab offers the rest of a word as dimmed text ahead of the cursor
		// rather than opening a menu, and End takes it. Typing over the
		// offer instead leaves the hint showing, and a Return while one is
		// showing is taken as accepting it rather than as ending the row,
		// which is how the first version of this session ended up on one
		// line with no continuation rows at all.
		Name:  "demo",
		About: "The README recording: completion, highlighting as each word lands, a statement continued over rows, and moving back up into one.",
		Keys: []Step{
			Step{Text: "sel", Wait: 500 * time.Millisecond},
			Step{Key: "Tab", Wait: 900 * time.Millisecond},
			Step{Key: "End", Wait: 600 * time.Millisecond},
			Step{Text: " name, email", Wait: 800 * time.Millisecond},
			Press("Return"),
			Step{Text: "from users", Wait: 800 * time.Millisecond},
			Press("Return"),
			Step{Text: "where active = true", Wait: 900 * time.Millisecond},
			Step{Key: "Up", Wait: 600 * time.Millisecond},
			Step{Key: "Home", Wait: 500 * time.Millisecond},
			Step{Key: "End", Wait: 500 * time.Millisecond},
			Step{Key: "Down", Wait: 500 * time.Millisecond},
			Step{Key: "End", Wait: 400 * time.Millisecond},
			Step{Text: ";", Wait: 800 * time.Millisecond},
			Press("Return"),
		},
		Quiet: 600 * time.Millisecond,
	},
	{
		Name:  "readme",
		About: "The README recording, which contrib/make-demo-gif.sh turns into a GIF: a word completed, the completion menu, highlighting as each word lands, and a statement continued over rows.",
		Keys: []Step{
			// One answer: Tab fills in the word.
			Step{Text: "sel", Wait: 500 * time.Millisecond},
			Step{Key: "Tab", Wait: 900 * time.Millisecond},
			Step{Text: " name, ", Wait: 600 * time.Millisecond},
			// Several answers: Tab opens the menu, which stays long enough to
			// read. Typing on closes it and narrows the word to one answer,
			// which the next Tab fills in. The session completion picks from
			// the menu by its number.
			Step{Text: "co", Wait: 500 * time.Millisecond},
			Step{Key: "Tab", Wait: 2200 * time.Millisecond},
			Step{Text: "u", Wait: 600 * time.Millisecond},
			Step{Key: "Tab", Wait: 900 * time.Millisecond},
			// The pair closes itself, so only the star is typed inside it.
			Step{Text: "(*", Wait: 400 * time.Millisecond},
			Step{Key: "End", Wait: 400 * time.Millisecond},
			Step{Text: " as total", Wait: 800 * time.Millisecond},
			// Each row after the first is indented by the same two spaces.
			Press("Return"),
			Step{Text: "  from users", Wait: 800 * time.Millisecond},
			Press("Return"),
			Step{Text: "  where active = true and age > 21 -- adults", Wait: 900 * time.Millisecond},
			Press("Return"),
			Step{Text: "  group by name;", Wait: 900 * time.Millisecond},
			// The statement runs, and the recording stays long enough to show
			// what the example prints and the next prompt.
			Step{Key: "Return", Wait: 2500 * time.Millisecond},
		},
		Quiet: 600 * time.Millisecond,
		// The recording is for a person to look at. The other sessions hold
		// the byte logs that are compared, and this one would only repeat
		// them.
		Watch: true,
	},
	{
		Name:  "basic",
		About: "A line is typed and submitted, and the prompt returns.",
		Keys: []Step{
			Typing("select 1;"),
			Press("Return"),
		},
	},
	{
		Name:  "arrows",
		About: "Every movement key, one at a time. The cursor column after each is the whole point, so this is the session to watch rather than read.",
		Keys: []Step{
			Typing("select alpha, beta from gamma;"),
			Press("Home"),
			Press("Right"), Press("Right"), Press("Right"),
			Press("End"),
			Press("Left"), Press("Left"), Press("Left"),
			Press("ctrl+Left"),
			Press("ctrl+Left"),
			Press("ctrl+Right"),
			Press("Home"),
			Press("End"),
		},
	},
	{
		Name:  "editing",
		About: "An edit in the middle of a line, which is where a redraw has to repaint the tail rather than append to it.",
		Keys: []Step{
			Typing("select frm x;"),
			Press("Home"),
			Press("Right"), Press("Right"), Press("Right"), Press("Right"),
			Press("Right"), Press("Right"), Press("Right"),
			Typing("o"),
			Press("End"),
			Press("BackSpace"),
			Typing(" where y = 1;"),
		},
	},
	{
		Name:  "multiline",
		About: "A statement over several rows, which is what usql does. The continuation prompt and the repaint of the rows above it are what to look at.",
		Keys: []Step{
			Typing("select"),
			Press("Return"),
			Typing("  alpha,"),
			Press("Return"),
			Typing("  beta"),
			Press("Return"),
			Typing("from gamma;"),
			Press("Return"),
		},
	},
	{
		Name:  "multiline-edit",
		About: "Going back up into an earlier row and changing it. The editor has to repaint rows it had finished with, and put the cursor back on a row that is not the last one.",
		Keys: []Step{
			Typing("select"),
			Press("Return"),
			Typing("  alpha,"),
			Press("Return"),
			Typing("  beta"),
			Press("Up"),
			Press("End"),
			Press("BackSpace"),
			Typing("A,"),
			Press("Up"),
			Press("Home"),
			Press("Down"),
			Press("Down"),
			Press("End"),
		},
	},
	{
		Name:  "history",
		About: "Walking back into earlier lines and returning. Each step replaces the whole line, so a redraw that leaves any of the old one behind shows here.",
		Keys: []Step{
			Typing("select 1;"), Press("Return"),
			Typing("select 22222;"), Press("Return"),
			Typing("select 3;"), Press("Return"),
			Press("Up"), Press("Up"), Press("Up"),
			Press("Down"),
			Press("Down"),
		},
	},
	{
		Name:  "wrap",
		About: "A line longer than the window, to see where the terminal wraps and whether the port agrees with it about the last column.",
		Keys: []Step{
			Typing("select 'aaaaaaaaaabbbbbbbbbbccccccccccddddddddddeeeeeeeeeeffffffffffgggggggggghhhhhhhhhh';"),
			Press("Home"),
			Press("End"),
		},
	},
	{
		Name:  "resize-narrow",
		About: "A line that fits, then a window too narrow for it. The text has to rewrap and the cursor has to land where the text now is rather than where it was.",
		Keys: []Step{
			Typing("select alpha, beta, gamma, delta from a_table_with_a_long_name;"),
			Resize(40, 24),
			Resize(100, 24),
			Press("Home"),
			Press("End"),
		},
	},
	{
		Name:  "resize-multiline",
		About: "The same, with a statement already spread over rows. The editor has to work out how many rows it used to occupy and how many it does now.",
		Keys: []Step{
			Typing("select"), Press("Return"),
			Typing("  alpha, beta, gamma, delta, epsilon,"), Press("Return"),
			Typing("  zeta"),
			Resize(45, 24),
			Resize(80, 18),
			Press("Up"),
			Press("End"),
		},
	},
	{
		Name:  "modified-keys",
		About: "The keys that have no character, which every emulator encodes differently. The byte log matters more than the picture here.",
		Keys: []Step{
			Typing("one two three"),
			Press("ctrl+a"),
			Press("ctrl+e"),
			Press("alt+b"),
			Press("ctrl+Left"),
			Press("ctrl+Right"),
			Press("ctrl+w"),
			Press("ctrl+u"),
		},
	},
	{
		Name:  "completion",
		About: "Tab completion: a menu for an ambiguous prefix, Escape to close it, a pick from it by number, and a prefix that matches nothing. The line that runs says whether the 2 picked the second word.",
		// This session picks from the menu by its number, and its log is
		// compared. It was Watch until 2026-12-03, because the 2 went into
		// the line as text about one run in three. That was most likely
		// wtype, which dropped keys before the key path had -s 60: a dropped
		// Tab opened no menu. On the private compositor, the pick ran 48
		// times in six terminals on 2026-12-02, and this session ran 19
		// times in them on 2026-12-03. The 2 picked the word in each run.
		//
		// macOS and Windows have no private compositor. There this session
		// types on the shared desktop with a focus check, as every session
		// does, and no pick was timed there.
		Keys: []Step{
			// Three words begin with this, so Tab draws a numbered menu
			// under the line rather than completing anything. The menu is
			// extra rows the editor has to take back when it closes, which
			// is the part worth watching.
			Step{Text: "se", Wait: hintSettle},
			Step{Key: "Tab", Wait: hintSettle},
			// Escape closes it again, which is the part that has to put the
			// rows back.
			Step{Key: "Escape", Wait: hintSettle},
			// The menu again, and 2 picks its second word: 1 is set, 2 is
			// select and 3 is serial. If the menu was not listening, the 2
			// goes into the line and the line that runs starts with se2.
			Step{Key: "Tab", Wait: hintSettle},
			Step{Text: "2", Wait: hintSettle},
			// Nothing begins with this, so Tab has nothing to offer and the
			// line has to be left exactly as it was.
			Step{Text: " zzz", Wait: hintSettle},
			Step{Key: "Tab", Wait: hintSettle},
			// The line runs, and the example prints it: "select zzz;".
			Step{Text: ";", Wait: hintSettle},
			Press("Return"),
		},
	},
	{
		Name:  "hints",
		About: "The hint that appears on its own after a pause, without Tab. It is drawn after DefaultHintDelay of no typing, so this session waits longer than that and then types through it.",
		Keys: []Step{
			// Longer than DefaultHintDelay, which is 400ms, so the hint has
			// time to be drawn. A shorter wait here would pass while testing
			// nothing, which is the failure this whole repository keeps
			// finding, so the wait is deliberate rather than inherited.
			Step{Text: "whe", Wait: hintSettle},
			// Typing on leaves the hint behind and redraws from the cursor:
			// what is on screen has to be the typed text and not the hint
			// that was covering that column a moment ago.
			Step{Text: "n", Wait: hintSettle},
			// Backspacing back to the prefix brings the hint again.
			Step{Key: "BackSpace", Wait: hintSettle},
			// And a space ends the word, so there is nothing left to hint.
			Step{Text: " ", Wait: hintSettle},
		},
	},
	{
		Name:  "hints-arrows",
		About: "A hint against left and right movement on one line. The completer refuses while the cursor is inside a word, so the hint has to go when the cursor steps back into one and return when it steps out.",
		Keys: []Step{
			// A prefix with a hint waiting on it.
			Step{Text: "sele", Wait: hintSettle},
			// Left puts the cursor inside the word. example's completer
			// returns nothing when the byte under the cursor is a word byte,
			// because completing there would give "seleect", so the hint has
			// to disappear rather than sit in a column the cursor no longer
			// owns.
			Step{Key: "Left", Wait: hintSettle},
			Step{Key: "Left", Wait: hintSettle},
			// Back out to the end, where it is offered again.
			Step{Key: "Right", Wait: hintSettle},
			Step{Key: "Right", Wait: hintSettle},
			// Home and End are the same question asked in one step rather
			// than two, and Home has the cursor on a word byte as well.
			Step{Key: "Home", Wait: hintSettle},
			Step{Key: "End", Wait: hintSettle},
			// A second word, so the line has one hinted word and one behind
			// it: what is drawn has to be about the word the cursor is in.
			Step{Text: " fro", Wait: hintSettle},
			Step{Key: "Home", Wait: hintSettle},
			Step{Key: "End", Wait: hintSettle},
		},
	},
	{
		Name:  "hints-multiline",
		About: "Hints on a statement spread over rows, and moving between those rows with up and down. The hint has to be drawn on the row the cursor is on rather than the last one, and moving away has to take it with it.",
		Keys: []Step{
			// First row, ending on a word that has a hint.
			Step{Text: "select name whe", Wait: hintSettle},
			// Enter continues rather than submits: no semicolon yet. A hint
			// is showing, and accepting it is what Return does while one is,
			// so this row ends as "where" rather than "whe".
			Press("Return"),
			// Second row, also ending mid-word.
			Step{Text: "fro", Wait: hintSettle},
			// Up moves to the first row. The hint belonged to the second,
			// and what is drawn now has to be about where the cursor is.
			Step{Key: "Up", Wait: hintSettle},
			Step{Key: "End", Wait: hintSettle},
			// Back down to the row that was being typed.
			Step{Key: "Down", Wait: hintSettle},
			Step{Key: "End", Wait: hintSettle},
			// A third row, so there is one above and one below the cursor
			// when it moves again.
			Press("Return"),
			Step{Text: "whe", Wait: hintSettle},
			Step{Key: "Up", Wait: hintSettle},
			Step{Key: "Up", Wait: hintSettle},
			Step{Key: "Down", Wait: hintSettle},
			Step{Key: "Down", Wait: hintSettle},
			Step{Key: "End", Wait: hintSettle},
		},
	},
	{
		Name:  "wide-characters",
		About: "Characters wider than one cell and a grapheme cluster, where the terminal's idea of width and the port's have to agree or the cursor lands in the wrong column.",
		Keys: []Step{
			Typing("-- 日本語 and 👨‍👩‍👧 end"),
			Press("Home"),
			Press("End"),
			Press("BackSpace"),
		},
	},
}, checkSessions())
