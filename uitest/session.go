package main

import (
	"slices"
	"time"
	"unicode/utf8"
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

	// Hints turns on the hints of the SQL example, for a session that is
	// about hints. The other sessions run with the hints off, because a key
	// of a word that comes more than DefaultHintDelay after the key before
	// it draws a hint in the middle of the word, and the harness cannot say
	// why a key comes late. A session with Hints waits hintSettle after each
	// step, and the example waits hintDelay before it draws a hint.
	Hints bool

	// Inputrc holds the lines of the inputrc file that the program reads.
	// The file is written for every run, and INPUTRC names it, so that
	// bash and the bash example never read /etc/inputrc. The SQL example
	// reads it only when it holds a line.
	Inputrc []string

	// Cols and Rows are the size the terminal opens at. Zero means the
	// constants Cols and Rows.
	Cols, Rows int

	// Terminal, when set, runs the session only in the terminal of that
	// name. That terminal then runs only the sessions that name it, unless
	// -session names another. See sessionsFor.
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

// oneByOne returns a Step for each character of text, which types the
// character and waits hintSettle. Between the keys of one step nothing
// waits, so a key that comes late can draw a hint that the log of another
// run does not have. A step of one character has no such gap.
func oneByOne(text string) []Step {
	steps := make([]Step, 0, utf8.RuneCountInString(text))
	for _, r := range text {
		steps = append(steps, Step{Text: string(r), Wait: hintSettle})
	}
	return steps
}

// narrowest returns the fewest columns that a step of s resizes the window
// to, or zero when no step of s resizes it. When opening is true, the
// window is also resized to the size of s after it opens, as on Linux
// (backlog item 211), so that size counts too.
func (s Session) narrowest(opening bool) int {
	n := 0
	if opening && s.Cols != 0 && s.Rows != 0 {
		n = s.Cols
	}
	for _, step := range s.Keys {
		if step.Cols != 0 && step.Rows != 0 && (n == 0 || step.Cols < n) {
			n = step.Cols
		}
	}
	return n
}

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
	// Now the hints are off in each session that is not about hints, and a
	// session about hints waits hintSettle after each step. This must still
	// clear the emulator's own frame, because a screenshot taken mid-frame
	// is a flake nobody will reproduce.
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

	// hintDelay is how long the SQL example waits before it draws a hint,
	// in a session about hints. It is set with the example's -hint-delay.
	//
	// It is well past DefaultHintDelay, which is 400ms. The keys of one step
	// are 12ms apart, but on 2026-12-03 about one log in fifty had a key
	// that came more than 400ms after the key before it, and the hint was
	// then drawn in the middle of the word.
	hintDelay = 1500 * time.Millisecond

	// hintSettle is the wait after each step of a session that is about
	// hints, and after the steps of the session about the completion menu.
	//
	// Those are the one thing here that quiescence cannot time. The hint is
	// drawn after hintDelay of no typing, so the log goes quiet *before* the
	// hint appears, and a step that waits only for that quiet sends its next
	// key into the gap. That is not theoretical: a completion session flaked
	// once in three runs, Tab arriving while the hint was still pending and
	// completing nothing.
	//
	// So these steps wait for a quiet that comfortably clears hintDelay. The
	// wait starts again when the hint is drawn. Anything that changes
	// hintDelay changes this with it.
	hintSettle = hintDelay + time.Second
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
		// The keys are readline's (D44). Up and Down walk the history, and
		// Home and End go to the start and the end of the whole statement,
		// so no key moves straight up or down a row. Left and Right cross
		// the newline at the end of a row, and so do the word keys, so
		// Ctrl-Left goes back up into the row above one word at a time.
		//
		// The hints are off, as in every session that is not about hints.
		// Tab fills in the only word that fits.
		Name:  "demo",
		About: "The README recording: completion, highlighting as each word lands, a statement continued over rows, and moving back up into one with Ctrl-Left.",
		Keys: []Step{
			Step{Text: "sel", Wait: 500 * time.Millisecond},
			Step{Key: "Tab", Wait: 900 * time.Millisecond},
			Step{Text: " name, email", Wait: 800 * time.Millisecond},
			Press("Return"),
			Step{Text: "from users", Wait: 800 * time.Millisecond},
			Press("Return"),
			Step{Text: "where active = true", Wait: 900 * time.Millisecond},
			// Back over true, active and where, and then up into the row
			// above, at the start of users.
			Step{Key: "ctrl+Left", Wait: 500 * time.Millisecond},
			Step{Key: "ctrl+Left", Wait: 500 * time.Millisecond},
			Step{Key: "ctrl+Left", Wait: 500 * time.Millisecond},
			Step{Key: "ctrl+Left", Wait: 600 * time.Millisecond},
			// Home goes to the start of the first row, and End to the end
			// of the last.
			Step{Key: "Home", Wait: 500 * time.Millisecond},
			Step{Key: "End", Wait: 500 * time.Millisecond},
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
			Step{Text: " tag, ", Wait: 600 * time.Millisecond},
			// Several answers: Tab opens the menu, which stays long enough to
			// read. Typing on closes it and narrows the word to one answer,
			// which the next Tab fills in. The session completion picks from
			// the menu by its number.
			Step{Text: "co", Wait: 500 * time.Millisecond},
			Step{Key: "Tab", Wait: 2200 * time.Millisecond},
			Step{Text: "u", Wait: 600 * time.Millisecond},
			Step{Key: "Tab", Wait: 900 * time.Millisecond},
			// The pair closes itself, so only the star is typed inside it,
			// and End moves past the closing parenthesis.
			Step{Text: "(*", Wait: 400 * time.Millisecond},
			Step{Key: "End", Wait: 800 * time.Millisecond},
			// Each row after the first is indented by the same two spaces.
			// The example prints the statement on one line, with its rows
			// joined by spaces, after "ran 4 line(s): ". The statement is
			// short, so that this line takes 79 columns and does not wrap
			// in the 80 columns of the terminal.
			Press("Return"),
			Step{Text: "  from posts", Wait: 800 * time.Millisecond},
			Press("Return"),
			Step{Text: "  where id > 9", Wait: 900 * time.Millisecond},
			Press("Return"),
			Step{Text: "  group by tag;", Wait: 900 * time.Millisecond},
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
		// The keys are readline's (D44). Up and Down walk the history, and
		// Home and End go to the start and the end of the whole statement.
		// Left crosses the newline at the start of a row to the end of the
		// row above, and Ctrl-Left and Ctrl-Right cross it a word at a time.
		Name:  "multiline-edit",
		About: "Going back up into an earlier row with Left and Ctrl-Left and changing it, and down again with Ctrl-Right and End. The editor has to repaint rows it had finished with, and put the cursor back on a row that is not the last one.",
		Keys: []Step{
			Typing("select"),
			Press("Return"),
			Typing("  alpha,"),
			Press("Return"),
			Typing("  beta"),
			// To the start of beta, back over the indent, and over the
			// newline to the end of the second row.
			Press("ctrl+Left"),
			Press("Left"), Press("Left"), Press("Left"),
			// The comma goes, and the second row becomes "  alphaA,".
			Press("BackSpace"),
			Typing("A,"),
			// Up to the start of select on the first row, a word at a
			// time.
			Press("ctrl+Left"),
			Press("ctrl+Left"),
			// Down to the end of select, then to the end of alphaA on the
			// second row, and End goes to the end of the third.
			Press("ctrl+Right"),
			Press("ctrl+Right"),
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
			// Two keys after the resizes. The keys are readline's (D44), so
			// Up walks the history and does not move to the row above. The
			// history of the run is empty, so Up changes nothing and draws
			// nothing. End goes to the end of the whole statement, where the
			// cursor already is.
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
		About: "The hint that appears on its own after a pause, without Tab. It is drawn after hintDelay of no typing, so this session waits longer than that and then types through it.",
		Hints: true,
		Quiet: hintSettle,
		Keys: slices.Concat(
			// Each step waits longer than hintDelay, so the hint has time to
			// be drawn. A shorter wait here would pass while testing nothing,
			// which is the failure this whole repository keeps finding, so
			// the wait is deliberate rather than inherited. The word is typed
			// one character to a step, as in hints-multiline, so w, wh and
			// whe each draw the hint of where (backlog item 206).
			oneByOne("whe"),
			[]Step{
				// Typing on leaves the hint behind and redraws from the
				// cursor: what is on screen has to be the typed text and not
				// the hint that was covering that column a moment ago.
				Step{Text: "n", Wait: hintSettle},
				// Backspacing back to the prefix does not bring the hint
				// again, because only a typed character brings a hint.
				Step{Key: "BackSpace", Wait: hintSettle},
				// And a space ends the word, so there is nothing left to
				// hint.
				Step{Text: " ", Wait: hintSettle},
			},
		),
	},
	{
		Name:  "hints-arrows",
		About: "A hint against left and right movement on one line. The hint has to go when the cursor moves, and it does not come back when the cursor steps out of the word again, because only a typed character brings a hint.",
		Hints: true,
		Quiet: hintSettle,
		// The text is typed one character to a step, as in hints-multiline,
		// so that a key that comes late cannot draw a hint in the middle of
		// a step (backlog item 206). sel and sele draw the hint of select,
		// and fr and fro the hint of from. s, se and f fit more than one
		// word, and draw none.
		Keys: slices.Concat(
			// A prefix with a hint waiting on it.
			oneByOne("sele"),
			[]Step{
				// Left puts the cursor inside the word. A key that moves
				// takes the hint away, so it must not stay in a column the
				// cursor no longer owns. The example's completer also offers
				// nothing while the cursor is on a word byte, because
				// completing there would give "seleect".
				Step{Key: "Left", Wait: hintSettle},
				Step{Key: "Left", Wait: hintSettle},
				// Back out to the end. Only a typed character brings a hint,
				// so none is drawn here, and Right moves, because no hint is
				// shown for it to take.
				Step{Key: "Right", Wait: hintSettle},
				Step{Key: "Right", Wait: hintSettle},
				// Home and End move in one step rather than two, and draw no
				// hint either.
				Step{Key: "Home", Wait: hintSettle},
				Step{Key: "End", Wait: hintSettle},
			},
			// A second word, so the line has one hinted word and one behind
			// it: what is drawn has to be about the word the cursor is in.
			oneByOne(" fro"),
			[]Step{
				// Home takes its hint away, and End does not bring it back.
				Step{Key: "Home", Wait: hintSettle},
				Step{Key: "End", Wait: hintSettle},
			},
		),
	},
	{
		Name:  "hints-multiline",
		About: "Hints on a statement spread over rows, and moving between those rows with Left, Right and the word keys. A hint typed on an earlier row has to be drawn on that row rather than the last one, and moving away has to take it with it.",
		Hints: true,
		Quiet: hintSettle,
		// The keys are readline's (D44). Up and Down walk the history, and
		// Home and End go to the start and the end of the whole statement.
		// Left crosses the newline at the start of a row to the end of the
		// row above, and Ctrl-Left and Ctrl-Right cross it a word at a time.
		// Right crosses it too, but while a hint is shown, Right takes the
		// hint instead.
		//
		// Only a typed character brings a hint. A key that moves the cursor
		// takes the hint away and brings none.
		//
		// The text is typed one character to a step, and each step waits
		// hintSettle. So a hint is drawn after each character that has one,
		// such as the l of sel, and not only after the last one of a word.
		// When a step typed a whole word, a key that came more than
		// hintDelay after the key before it drew the hint in the middle of
		// the word. On 2026-12-06 a run in ghostty drew the hint "ere" after
		// wh, and the blessed log had no such draw (backlog item 201).
		Keys: slices.Concat(
			// First row, ending on a word that has a hint.
			oneByOne("select name whe"),
			[]Step{
				// Enter continues rather than submits: no semicolon yet. It
				// does not take the hint, so this row ends as "whe".
				Press("Return"),
			},
			// Second row, also ending on a word that has a hint.
			oneByOne("fro"),
			[]Step{
				// To the start of fro, which takes the hint away, and over
				// the newline to the end of the first row.
				Step{Key: "ctrl+Left", Wait: hintSettle},
				Step{Key: "Left", Wait: hintSettle},
				// A character typed there brings a hint on the first row,
				// which is not the last one, and Right takes it: the row
				// becomes "select name where".
				Step{Text: "r", Wait: hintSettle},
				Step{Key: "Right", Wait: hintSettle},
				// End goes to the end of the statement, after fro.
				Step{Key: "End", Wait: hintSettle},
				// A third row, so there is one above and one below the
				// cursor when it moves again.
				Press("Return"),
			},
			oneByOne("whe"),
			[]Step{
				// Up to the end of the second row, and then of the first, a
				// word and a newline at a time. The hint goes with the first
				// key.
				Step{Key: "ctrl+Left", Wait: hintSettle},
				Step{Key: "Left", Wait: hintSettle},
				Step{Key: "ctrl+Left", Wait: hintSettle},
				Step{Key: "Left", Wait: hintSettle},
				// Down to the end of fro on the second row, and then of whe
				// on the third.
				Step{Key: "ctrl+Right", Wait: hintSettle},
				Step{Key: "ctrl+Right", Wait: hintSettle},
			},
		),
	},
	{
		Name:  "wide-characters",
		About: "Characters wider than one cell and a grapheme cluster, where the terminal's idea of width and the port's have to agree or the cursor lands in the wrong column.",
		// The text is typed in five parts, and the harness waits for the
		// program to go quiet after each one. On Windows, SendKeys types
		// the text as key events, and rline draws nothing while keys wait
		// (D67). So when the text was one step, the draws depended on how
		// the keys came: in 11 of 12 runs on hail-win11, rline drew the
		// line once more after 日本語, before the keys of the emoji came,
		// and in one run it did not (backlog item 191). A wait at the end
		// of each part makes a draw there in every run. On Linux each
		// character comes alone, so the log is the same as with one step.
		Keys: []Step{
			Typing("-- "),
			Typing("日本語"),
			Typing(" and "),
			Typing("👨‍👩‍👧"),
			Typing(" end"),
			Press("Home"),
			Press("End"),
			Press("BackSpace"),
		},
	},
}, checkSessions())
