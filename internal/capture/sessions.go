package capture

import "time"

// Sessions are the recorded sessions. Each one names a golden file in the
// testdata directory of this package.
//
// Every session must end the program, or the recording runs until its limit.
// Typing "exit" ends the isocline demo, and so does Ctrl-D.
var Sessions = []Session{
	{
		Name:  "basic",
		About: "type a line, send it, then leave",
		Steps: []Step{
			{Send: "hello" + KeyEnter},
			{Send: "exit" + KeyEnter},
		},
	},
	{
		// The C demo completes the last word from the names of files in
		// three folders, and from its own list of words. A word that
		// starts with a slash names its folder, and /dev/null is no folder
		// on any Unix system, so no file completes there. The list of the
		// demo starts its word after the last slash, so p completes from
		// the list alone, whatever folders the machine holds. On Windows
		// the path is not absolute, and names no folder below the three
		// roots of the demo on a machine as it is installed.
		Name:    "completion-words",
		About:   "complete a word from the list of the demo with the Tab key",
		Systems: []string{"linux", "darwin", "windows"},
		Steps: []Step{
			{Send: "/dev/null/p"},
			{Send: KeyTab},
			{Send: KeyEnter},
			{Send: "exit" + KeyEnter},
		},
	},
	{
		// The word f alone also completes the names of files in the three
		// folders of the demo, so the menu showed the folders of the
		// machine that recorded it. /dev/null/ names no folder, as in
		// completion-words, and the demo then completes f from its list
		// alone. The list gives f five words that share no prefix, so the
		// first Tab lists them and the second opens the menu.
		Name:  "completion-menu",
		About: "press Tab twice to open the completion menu",
		Steps: []Step{
			{Send: "/dev/null/f"},
			{Send: KeyTab},
			{Send: KeyTab},
			// The demo cannot tell the Escape key from the start of an
			// escape sequence without waiting, and it waits 200ms on macOS
			// against 100ms on Linux. The quiet period has to be longer than
			// that or the wait ends in the middle of what the demo is
			// writing, and the output lands in two exchanges on one run and
			// one on the next. This waits well past both.
			{Send: KeyEscape, Wait: 600 * time.Millisecond},
			{Send: CtrlU},
			{Send: "exit" + KeyEnter},
		},
	},
	{
		Name:  "highlight",
		About: "type a word that the highlighter colors",
		Steps: []Step{
			{Send: "fun"},
			{Send: " int"},
			{Send: KeyEnter},
			{Send: "exit" + KeyEnter},
		},
	},
	{
		Name:  "editing",
		About: "move the cursor and delete text",
		Steps: []Step{
			{Send: "one two three"},
			{Send: CtrlA},
			{Send: KeyRight + KeyRight + KeyRight},
			{Send: KeyBackspace},
			{Send: CtrlE},
			{Send: CtrlW},
			{Send: CtrlK},
			{Send: KeyEnter},
			{Send: "exit" + KeyEnter},
		},
	},
	{
		Name:  "multiline",
		About: "start a second line with Shift-Tab, then send both",
		Steps: []Step{
			{Send: "first"},
			{Send: KeyShiftTab},
			{Send: "second"},
			{Send: KeyEnter},
			{Send: "exit" + KeyEnter},
		},
	},
	{
		Name:  "history",
		About: "walk back through the history with the Up key",
		Steps: []Step{
			{Send: "alpha" + KeyEnter},
			{Send: "beta" + KeyEnter},
			{Send: KeyUp},
			{Send: KeyUp},
			{Send: KeyDown},
			{Send: KeyEnter},
			{Send: "exit" + KeyEnter},
		},
	},
	{
		Name:  "history-search",
		About: "search the history with Ctrl-R",
		Steps: []Step{
			{Send: "alpha" + KeyEnter},
			{Send: "beta" + KeyEnter},
			{Send: CtrlR},
			{Send: "al"},
			{Send: KeyEnter},
			{Send: KeyEnter},
			{Send: "exit" + KeyEnter},
		},
	},
	{
		Name:  "help",
		About: "open the help screen with F1",
		Steps: []Step{
			{Send: KeyF1},
			{Send: CtrlU},
			{Send: "exit" + KeyEnter},
		},
	},
	{
		Name:  "utf8",
		About: "type text outside ASCII, including a wide character",
		Steps: []Step{
			{Send: "αβγ"},
			{Send: " 日本語"},
			{Send: KeyBackspace},
			{Send: KeyEnter},
			{Send: "exit" + KeyEnter},
		},
	},
	{
		Name:  "hangul-jamo",
		About: "type Hangul Jamo, where the C width table and go-runewidth disagree",
		// U+1100 to U+115F are width 2 in both tables. U+1160 to U+11FF are
		// width 0 in the C table and width 1 in go-runewidth, and isocline
		// computes cursor movement from that width. This session types one
		// decomposed syllable. Without this session no recording touches a
		// divergent code point at all. rline measures the syllable as one
		// grapheme cluster of 2 columns (D158), as the C table does on
		// Linux. On Windows the C raises each code point to 1 column, and
		// exampleDepartures lists the step.
		Steps: []Step{
			{Send: "\u1100\u1161\u11a8"},
			{Send: KeyEnter},
			{Send: "exit" + KeyEnter},
		},
	},
	{
		Name:  "ctrl-d",
		About: "leave with Ctrl-D instead of typing exit",
		Steps: []Step{
			{Send: "kept" + KeyEnter},
			{Send: CtrlD},
		},
	},
	{
		// Windows does not record this session, because RecordScreens
		// cannot change the size of a console (backlog item 144).
		Name:    "resize",
		About:   "narrow the terminal under a line, widen it again, then send the line",
		Systems: []string{"linux", "darwin"},
		Steps: []Step{
			{Send: "abcdefghij klmnopqrst uvwxyz0123 456789ABCD EFGHIJ"},
			{Cols: 40},
			{Send: CtrlE},
			{Cols: 30},
			{Send: CtrlE},
			{Cols: 80},
			{Send: CtrlE},
			{Send: KeyEnter},
			{Send: "exit" + KeyEnter},
		},
	},
	{
		Name:  "narrow",
		About: "wrap a long line in a narrow terminal",
		Cols:  40,
		Rows:  10,
		Steps: []Step{
			{Send: "0123456789012345678901234567890123456789012345"},
			{Send: KeyEnter},
			{Send: "exit" + KeyEnter},
		},
	},
}
