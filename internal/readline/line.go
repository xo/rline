// Package readline edits one line with the commands of GNU readline: the
// cursor and the mark, the kill ring, the undo list, the numeric argument and
// the history (D44, D45, D46).
//
// It is written from readline's manual and from recordings of what readline
// 8.3 does, which tools/probe-readline.c makes. It translates none of
// readline's C, which is under the GPL. Every position counts bytes of UTF-8,
// as readline counts them, and every move steps over whole characters.
package readline

import (
	"bytes"
	"unicode"
	"unicode/utf8"

	rtext "github.com/xo/rline/internal/text"
	"github.com/xo/rline/key"
)

// Line is one line being edited, and the state that readline's commands read
// and change while it is.
type Line struct {
	buf   []byte
	point int
	mark  int

	// enc says how the bytes of the line make characters: as UTF-8, or one
	// byte each on a terminal that does not send UTF-8 (D111).
	enc rtext.Encoding

	keymap  *Keymap
	history *History
	kills   killRing
	undo    undoList

	// The state of the dispatch between two keys.
	pending  []key.Code // the keys of a sequence that is not complete yet
	seqLen   int        // how many keys the sequence of the running command has
	seqKeys  []key.Code // the keys of that sequence
	arg      argument   // the numeric argument being typed
	readNext func(c key.Code)

	// The command that ran last and the one that is running, by name, and
	// whether each killed text. A kill right after a kill joins it.
	last, this         string
	lastKill, thisKill bool

	// The insertion of the last yank-last-arg, how far back it reached and
	// which way the next one walks, so that the next one can replace it.
	// lastArgWord is the word that the argument of the first one picked,
	// when lastArgPicked says that it had one.
	lastArgStart, lastArgEnd, lastArgBack, lastArgDir int
	lastArgWord                                       int
	lastArgPicked                                     bool

	// The text a history search looks for, kept while the searches follow
	// one another.
	search string

	// overwrite says typed characters replace the ones at the cursor.
	overwrite bool

	// The keyboard macro: the keys being recorded, and the last one.
	recording bool
	macro     []key.Code
	lastMacro []key.Code

	// home returns the home directory for tilde expansion: the user's own for
	// an empty name. It is a field so that a test can fix it.
	home func(name string) (string, bool)

	// Completion: what completes, the list to show and the question being
	// asked, the state of menu-complete, and whether the last complete
	// changed the line or found nothing.
	completer   Completer
	listing     []Candidate
	asking      string
	menu        *menu
	compChanged bool
	compFailed  bool

	// The variables of readline that an inputrc file can set, by what they
	// change.
	vars settings

	// vi mode: the keymap of each editing mode and the mode in use, the
	// operator waiting for a motion, the last f or t, and the state of the
	// redo command, which repeats the keys of the last change.
	keymaps      [3]*Keymap
	mode         editMode
	viOp         *viOperator
	viLastSearch viSearch
	viInitial    bool // the insert mode that the line started in
	viNoClamp    bool // the cursor may stay after the last character once
	viChange     bool // the command being recorded changed the line
	viRecording  bool
	viReplaying  bool
	viRec        []key.Code
	viRedo       []key.Code
	depth        int // how deep Key runs inside itself

	// searching is the incremental search under way, and lastSearch what the
	// last one looked for.
	searching  *isearch
	lastSearch string

	// reading is the text being read in a prompt of its own, as the
	// non-incremental searches and execute-named-command read it, and
	// readSearch what the last non-incremental search looked for.
	reading    *reader
	readSearch string

	// next is the history line that the next line starts with, which
	// operate-and-get-next sets.
	next int

	// output is what the commands that print, such as dump-variables, wrote
	// for the program to show.
	output []byte

	// The width of the screen and of the prompt in columns, which the
	// commands that move by screen rows need.
	screenWidth, promptWidth int

	// The marks of vi, a to z, the original characters that vi's replace
	// mode overwrote, so that Rubout can put them back, and how long the
	// last put was, for vi-yank-pop.
	viMarks    [26]int
	viReplaced []string
	viPutLen   int

	// allVars holds every variable of readline with its value, for
	// dump-variables, and extra names the commands of the program, for
	// dump-functions.
	allVars map[string]any
	extra   []string

	// handler runs the commands of the program, and may take over any
	// command of this package. cmd and call are the command that is running
	// and what it was given, so that the handler can run it with Default.
	handler Handler
	cmd     command
	call    call

	// argSteps gets each prompt that the loop of a numeric argument shows
	// before a key is done (D164).
	argSteps func(prompt string)

	// regionActive says the region between the mark and the cursor is
	// active, and drawn so (D107). regionKept says the command that runs
	// keeps it active, which every other command ends.
	regionActive bool
	regionKept   bool

	done bool
	eof  bool
	bell int
}

// New returns an empty line that reads its keys through km and walks h.
func New(km *Keymap, h *History) *Line {
	if h == nil {
		h = &History{}
	}
	h.start()
	return &Line{keymap: km, history: h, home: homeDir, vars: defaultSettings(), next: -1, screenWidth: 80}
}

// A Handler runs a command for the program that reads the line. It is given
// every command before this package runs it, by name, with the key that ran
// it, and reports whether it ran it. A command that it does not run is run by
// this package, or rings the bell when this package does not have it.
//
// Completion, drawing and searching belong to the program, and a handler is
// how they reach the line: it changes the line with Edit, and can run the
// command of this package as well with Default.
type Handler func(name string, c key.Code) bool

// SetHandler sets the handler for the commands of the program.
func (l *Line) SetHandler(h Handler) { l.handler = h }

// Default runs the command of this package that is running, as it would have
// run without the handler. It is for a handler that adds to a command rather
// than replacing it. It does nothing when this package has no such command.
func (l *Line) Default() {
	if l.cmd != nil {
		l.cmd(l, l.call)
	}
}

// Count returns the numeric argument of the command that is running, and
// whether one was typed.
func (l *Line) Count() (int, bool) { return l.call.count, l.call.explicit }

// Last returns the name of the command that ran last.
func (l *Line) Last() string { return l.last }

// SetLast makes name the command that ran last, so that the next command
// acts as though name ran just before it: a second complete lists, and
// menu-complete goes on to the next completion.
func (l *Line) SetLast(name string) { l.last = name }

// Edit makes the line text and puts the cursor at point. It records the
// change for undo, as part of the command that is running, or as a change of
// its own outside a command. Only the part of the line that differs is
// recorded.
func (l *Line) Edit(text string, point int) {
	if l.undo.open == nil {
		l.undo.begin()
		defer l.undo.end()
	}
	old := l.buf
	start := 0
	for start < len(old) && start < len(text) && old[start] == text[start] {
		start++
	}
	oldEnd, newEnd := len(old), len(text)
	for oldEnd > start && newEnd > start && old[oldEnd-1] == text[newEnd-1] {
		oldEnd--
		newEnd--
	}
	if oldEnd > start || newEnd > start {
		l.replace(start, oldEnd, []byte(text[start:newEnd]))
	}
	l.point = min(max(point, 0), len(l.buf))
	l.mark = min(l.mark, len(l.buf))
}

// Run runs the command called name, as a key bound to it would, with c as
// the key that ran it.
func (l *Line) Run(name string, c key.Code) {
	if l.done {
		return
	}
	l.run(name, c)
}

// Text returns the line.
func (l *Line) Text() string { return string(l.buf) }

// Point returns the cursor, in bytes.
func (l *Line) Point() int { return l.point }

// Mark returns the mark, in bytes.
func (l *Line) Mark() int { return l.mark }

// Region returns the active region, from start to end in bytes, and false
// when no region is active (D107). A paste makes the region active, and so
// do a history search that finds a line and exchange-point-and-mark. The
// next command that is complete ends it, except a numeric argument,
// clear-screen, redraw-current-line and exchange-point-and-mark.
func (l *Line) Region() (start, end int, ok bool) {
	if !l.regionActive {
		return 0, 0, false
	}
	start, end = min(l.point, l.mark), max(l.point, l.mark)
	return min(start, len(l.buf)), min(end, len(l.buf)), true
}

// RegionColors returns what the program writes before the active region and
// after it: active-region-start-color and active-region-end-color.
func (l *Line) RegionColors() (start, end string) {
	return l.vars.regionStart, l.vars.regionEnd
}

// activateRegion makes the region active, as a paste and a history search
// do while enable-active-region is on. always makes it active when the
// variable is off as well, as exchange-point-and-mark does in bash 5.3. The
// command that runs keeps it active.
func (l *Line) activateRegion(always bool) {
	if always || l.vars.activeRegion {
		l.regionActive, l.regionKept = true, true
	}
}

// keepsRegion names the commands after which an active region stays active.
// bash 5.3 showed under a pseudo-terminal on 2026-11-30 that a numeric
// argument, clear-screen and redraw-current-line keep it.
// exchange-point-and-mark makes it active itself. Every other command that
// bash ran ended it.
var keepsRegion = map[string]bool{
	"digit-argument":      true,
	"universal-argument":  true,
	"clear-screen":        true,
	"redraw-current-line": true,
}

// endCommand ends the active region after the command name, unless the
// command keeps it, or waits for a key of its own, as quoted-insert does.
func (l *Line) endCommand(name string) {
	if !l.regionKept && !keepsRegion[name] && l.readNext == nil {
		l.regionActive = false
	}
}

// SetMark puts the mark at pos, in bytes, within the line.
func (l *Line) SetMark(pos int) { l.mark = min(max(pos, 0), len(l.buf)) }

// Kill takes the bytes from start to end out of the line and puts them on the
// kill ring, as readline's kill commands do: a kill right after another kill
// joins it, and the cursor and the mark go to where the text was. The two
// ends can come in either order. It is part of the command that is running
// for undo, or a change of its own outside a command.
func (l *Line) Kill(start, end int) {
	start, end = min(max(start, 0), len(l.buf)), min(max(end, 0), len(l.buf))
	if start > end {
		start, end = end, start
	}
	if l.undo.open == nil {
		l.undo.begin()
		defer l.undo.end()
	}
	l.kill(start, end)
}

// Done reports whether the line was handed back, by accept-line or by the
// end of the input.
func (l *Line) Done() bool { return l.done }

// EOF reports whether the input ended: Ctrl-D on an empty line.
func (l *Line) EOF() bool { return l.eof }

// Bells returns how many times a command rang the bell because it could not
// do what it was asked.
func (l *Line) Bells() int { return l.bell }

// Ding records that a command could do nothing, as readline rings the bell.
func (l *Line) Ding() { l.bell++ }

// Insert puts text into the line at the cursor and moves the cursor to its
// end. It is one change that undo takes back out, as the text that bash's
// read -e -i puts in.
func (l *Line) Insert(text string) {
	if l.undo.open == nil {
		l.undo.begin()
		defer l.undo.end()
	}
	l.insert(l.point, []byte(text))
	l.point += len(text)
}

// insert puts text into the line at pos, and records it for undo.
func (l *Line) insert(pos int, text []byte) {
	if len(text) == 0 {
		return
	}
	l.buf = append(l.buf[:pos], append(append([]byte(nil), text...), l.buf[pos:]...)...)
	l.undo.recordInsert(pos, len(text), l.this == "self-insert")
}

// remove takes the bytes from start to end out of the line, records them for
// undo, and returns them.
func (l *Line) remove(start, end int) []byte {
	if start >= end {
		return nil
	}
	text := append([]byte(nil), l.buf[start:end]...)
	l.buf = append(l.buf[:start], l.buf[end:]...)
	l.undo.recordDelete(start, text)
	return text
}

// replace swaps the bytes from start to end for text, as one change to undo.
func (l *Line) replace(start, end int, text []byte) {
	l.remove(start, end)
	l.insert(start, text)
}

// set replaces the whole line, outside the undo list, as moving through the
// history does. The cursor goes to the end and the mark to the start.
func (l *Line) set(text string) {
	l.buf = []byte(text)
	l.point = len(l.buf)
	l.mark = 0
	l.undo = undoList{}
}

// Restart makes text the line, with the cursor and the mark at its start, as
// readline starts the next line that it reads. bash 5.3 reads the line after
// PS2 so, and the program asks for it when the line goes on in a row of its
// own (D143). The undo list is empty, the history walk starts again at the
// new line, and overwrite mode is off. In vi mode the line is in insert mode,
// as a line starts. Everything else stays as it is, such as the kill ring.
// bash 5.3.20 showed each of these on 2026-12-03.
func (l *Line) Restart(text string) {
	l.buf = []byte(text)
	l.point, l.mark = 0, 0
	l.undo = undoList{}
	l.overwrite = false
	l.history.start()
	if l.mode != modeEmacs {
		l.SetEditingMode(true)
	}
}

// SetEncoding says how the bytes of the line make characters (D111). Every
// command that moves by character, word or column follows it.
func (l *Line) SetEncoding(enc rtext.Encoding) { l.enc = enc }

// singleByte reports whether each byte of the line is one character.
func (l *Line) singleByte() bool { return l.enc&rtext.SingleByte != 0 }

// nextChar returns where the character at pos ends. A character of UTF-8
// is a grapheme cluster (D158): readline 8.3 steps over a code point and
// the code points of width 0 after it, and the cases cluster-* of
// testdata/readline-emacs.txt record that for each command that moves by a
// character. rline also steps over an emoji sequence of more than one wide
// code point in one step, where readline takes one for each (D156).
func (l *Line) nextChar(pos int) int {
	if pos >= len(l.buf) {
		return len(l.buf)
	}
	if l.singleByte() {
		return pos + 1
	}
	_, n := utf8.DecodeRune(l.buf[pos:])
	return rtext.ClusterEnd(l.buf, pos, pos+n)
}

// prevChar returns where the character before pos starts, as nextChar
// finds it.
func (l *Line) prevChar(pos int) int {
	if pos <= 0 {
		return 0
	}
	if l.singleByte() {
		return pos - 1
	}
	return rtext.ClusterStart(l.buf, prevUTF8(l.buf, pos), pos)
}

// prevUTF8 returns where the character of UTF-8 before pos starts, as
// readline 8.3 finds it (D118). The probe recorded the rule in
// the cases invalid-back-* of testdata/readline-emacs.txt. An ASCII byte
// before pos is a character of its own. Otherwise the character starts at
// the nearest lead byte before the last byte, and takes every byte after
// that lead byte with it. With no lead byte there, the last byte is a
// character of its own.
//
// For a line of UTF-8 this is the step back that utf8.DecodeLastRune makes.
// Where the line is not UTF-8, readline steps back further: in the bytes
// a E9 B C3, the character before the end starts at E9, and a step back
// goes from 4 to 1. A step forward takes an invalid byte alone, as
// utf8.DecodeRune does, so the two directions do not agree there.
func prevUTF8(buf []byte, pos int) int {
	p := pos - 1
	if buf[p] < utf8.RuneSelf {
		return p
	}
	for i := p - 1; i >= 0; i-- {
		if isLead(buf[i]) {
			return i
		}
	}
	return p
}

// isLead reports whether b has the two high bits of a byte that starts a
// character of UTF-8 of more than one byte. Every byte from C0 to FF does,
// as readline counts them: F8 starts nothing in UTF-8, and the probe
// recorded that readline steps back to it all the same.
func isLead(b byte) bool { return b&0xC0 == 0xC0 }

// charCount returns how many characters the bytes from start to end hold.
func (l *Line) charCount(start, end int) int {
	if l.singleByte() {
		return end - start
	}
	n := 0
	for pos := start; pos < end; pos = l.nextChar(pos) {
		n++
	}
	return n
}

// byteRune returns the character that the byte b is when each byte is one
// character: itself in ASCII, and the code point of the raw plane that stands
// for it above ASCII.
func byteRune(b byte) rune {
	if b < utf8.RuneSelf {
		return rune(b)
	}
	return rtext.RawRune(b)
}

// isWord says whether r is part of a word, which for readline is a letter or
// a digit. An underscore and a hyphen are not.
//
// When each byte is one character, readline asks the locale, which Go
// cannot read. bash 5.3 counted the bytes E9 and FC as letters in Latin-1,
// and no byte above 0x7f as one in C. So every byte above 0x7f is a letter,
// except in C and POSIX (D111, D112). A few signs of Latin-1, such as × and
// «, are letters here and not in readline.
func (l *Line) isWord(r rune) bool {
	if b, ok := rtext.RawByte(r); ok && l.singleByte() {
		return b > 0x7F && l.enc&rtext.ASCII == 0
	}
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

// isBlank says whether r is a space or a tab, which is what separates words
// for unix-word-rubout.
func isBlank(r rune) bool { return r == ' ' || r == '\t' }

// runeAt returns the character at pos.
func (l *Line) runeAt(pos int) rune {
	if l.singleByte() {
		return byteRune(l.buf[pos])
	}
	r, _ := utf8.DecodeRune(l.buf[pos:])
	return r
}

// runeBefore returns the character before pos. It is the character that
// starts where prevChar steps back to, read forward from there, as readline
// reads it: in the bytes x C3 A9 b C3, the character before the end is é,
// a letter (D118).
func (l *Line) runeBefore(pos int) rune {
	if l.singleByte() {
		return byteRune(l.buf[pos-1])
	}
	r, _ := utf8.DecodeRune(l.buf[l.prevChar(pos):pos])
	return r
}

// wordEnd returns where the next word ends after pos: past anything that is
// not a word, then past the word.
func (l *Line) wordEnd(pos int) int {
	for pos < len(l.buf) && !l.isWord(l.runeAt(pos)) {
		pos = l.nextChar(pos)
	}
	for pos < len(l.buf) && l.isWord(l.runeAt(pos)) {
		pos = l.nextChar(pos)
	}
	return pos
}

// wordStart returns where the word before pos starts: back past anything
// that is not a word, then back past the word.
func (l *Line) wordStart(pos int) int {
	for pos > 0 && !l.isWord(l.runeBefore(pos)) {
		pos = l.prevChar(pos)
	}
	for pos > 0 && l.isWord(l.runeBefore(pos)) {
		pos = l.prevChar(pos)
	}
	return pos
}

// blankWordStart returns where the word before pos starts when only spaces
// and tabs separate words.
func (l *Line) blankWordStart(pos int) int {
	for pos > 0 && isBlank(l.runeBefore(pos)) {
		pos = l.prevChar(pos)
	}
	for pos > 0 && !isBlank(l.runeBefore(pos)) {
		pos = l.prevChar(pos)
	}
	return pos
}

// kill removes the bytes from start to end, puts them on the kill ring, and
// leaves the cursor where they were. The kill commands move the mark there
// too, even when there was nothing to kill, as readline does. A kill right
// after another kill joins it: text killed after the cursor goes after it,
// and text killed before the cursor goes in front.
func (l *Line) kill(start, end int) {
	l.killText(start, end)
	l.mark = start
}

// killText kills the bytes from start to end and leaves the mark alone, as
// deleting characters with a numeric argument does.
func (l *Line) killText(start, end int) {
	if start >= end {
		return
	}
	before := end <= l.point
	text := l.remove(start, end)
	l.kills.add(text, l.lastKill, before)
	l.point = start
	l.thisKill = true
}

// changeCase rewrites the text from start to end with fn, which maps one
// word to its new form.
func (l *Line) changeCase(start, end int, fn func(*Line, []byte) []byte) {
	if start >= end {
		return
	}
	text := fn(l, l.buf[start:end])
	if bytes.Equal(text, l.buf[start:end]) {
		return
	}
	l.replace(start, end, text)
}
