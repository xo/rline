package readline

import (
	"fmt"
	"time"
	"unicode"

	rtext "github.com/xo/rline/internal/text"
	"github.com/xo/rline/key"
)

// argument is the numeric argument being typed: Esc and a digit start it,
// and plain digits then add to it. universal-argument starts it at four, and
// multiplies it by four each time it runs again.
type argument struct {
	active bool
	digits bool // a digit was given, so n holds the value
	neg    bool
	n      int
	times4 bool // universal-argument started it, so n holds a power of four

	// hidden says that a key that does not add to the argument came, while
	// the rest of its key sequence waits, as the Esc of M-f does. readline's
	// loop of the argument ended at that key, and the line shows the
	// program's prompt again (D164).
	hidden bool
}

// count returns the argument for a command, and whether one was given.
// Without digits it is 1, so that Esc - alone means -1, or the power of four
// that universal-argument gave.
func (a argument) count() (int, bool) {
	if !a.active {
		return 1, false
	}
	n := a.n
	if !a.digits && (!a.times4 || a.neg) {
		n = 1
	}
	if a.neg {
		n = -n
	}
	return n, true
}

// shown reports whether readline shows the argument in place of the prompt.
func (a argument) shown() bool {
	return a.active && !a.hidden
}

// prompt returns the prompt that readline shows for the argument.
func (a argument) prompt() string {
	n, _ := a.count()
	return fmt.Sprintf("(arg: %d) ", n)
}

// adds reports whether the key c, typed while the argument is shown, adds to
// it: a digit, or a minus after universal-argument and before any digit.
func (a argument) adds(c key.Code) bool {
	return c >= '0' && c <= '9' || c == '-' && a.times4 && !a.digits && !a.neg
}

// add puts the key c into the argument, and reports whether it was a digit
// or a leading minus that belongs to it. The first digit after
// universal-argument replaces the four.
func (a *argument) add(c key.Code) bool {
	switch {
	case c >= '0' && c <= '9':
		if !a.digits {
			a.n = 0
		}
		a.active, a.digits, a.hidden = true, true, false
		a.n = a.n*10 + int(c-'0')
	case c == '-' && !a.digits:
		a.active, a.neg, a.hidden = true, true, false
	default:
		return false
	}
	return true
}

// SetArgSteps sets fn to get each prompt that readline's loop of a numeric
// argument shows while a key runs, before the key is done. bash 5.3.20 drew
// each of them on 2026-12-06 (D164). An M-digit or M-- shows the argument as
// it stands before the digit or the minus goes in, which is "(arg: 1) " for
// a new argument. A key that does not add to the argument ends the loop,
// and fn gets "" for the program's prompt before that key runs. What the
// key leaves is shown after it, as Prompt gives it.
func (l *Line) SetArgSteps(fn func(prompt string)) { l.argSteps = fn }

// showArg hands the prompt of the argument as it stands to the function of
// SetArgSteps, as readline shows it when its loop of the argument starts.
func (l *Line) showArg() {
	a := l.arg
	if !a.active {
		a = argument{active: true}
	}
	if l.argSteps != nil {
		l.argSteps(a.prompt())
	}
}

// endArgLoop ends readline's loop of the argument at a key that does not add
// to it. The argument waits for the command of the key, and the line shows
// the program's prompt again before the key runs (D164).
func (l *Line) endArgLoop() {
	if !l.arg.shown() {
		return
	}
	l.arg.hidden = true
	if l.argSteps != nil {
		l.argSteps("")
	}
}

// EndArgAt ends readline's loop of a numeric argument at the key c, which
// came and waits for the rest of its key sequence in the reader, as the Esc
// of M-f waits for the f. readline reads the keys of a sequence one at a
// time, and its loop of the argument ends at the first key that does not
// add to the argument, before the rest of the sequence comes (D164). Key
// ends the loop itself at any other key.
func (l *Line) EndArgAt(c key.Code) {
	if l.done || l.readNext != nil || l.viOp != nil || l.searching != nil || l.reading != nil ||
		len(l.pending) > 0 || l.arg.adds(c) {
		return
	}
	l.endArgLoop()
}

// Key reads one key and runs what it is bound to.
func (l *Line) Key(c key.Code) {
	if l.done {
		return
	}
	if l.recording {
		l.macro = append(l.macro, c)
	}
	top := l.depth == 0
	l.depth++
	defer func() {
		l.depth--
		if top {
			l.viKeyDone()
		}
	}()
	// vi's redo repeats the keys of the last change, so the keys of each
	// command in command mode are kept, and the keys of an insert that a
	// command started.
	if top && !l.viReplaying && (l.mode == modeViCommand || l.viRecording) {
		if !l.viRecording {
			l.viRec, l.viChange, l.viRecording = l.viRec[:0], false, true
		}
		l.viRec = append(l.viRec, c)
	}
	// A command that reads the next key itself, such as quoted-insert, takes
	// this one.
	if fn := l.readNext; fn != nil {
		l.readNext = nil
		fn(c)
		l.endCommand("")
		l.viClamp()
		return
	}
	if l.viOp != nil {
		l.viOpKey(c)
		return
	}
	if l.searching != nil {
		l.searchKey(c)
		return
	}
	if l.reading != nil {
		l.readKey(c)
		return
	}
	// While a numeric argument is being typed, plain digits add to it, and
	// after universal-argument a minus does too. Any other key ends
	// readline's loop of the argument, and the line shows the program's
	// prompt before the key runs (D164).
	if l.arg.active && len(l.pending) == 0 {
		if l.arg.adds(c) {
			l.arg.add(c)
			return
		}
		l.endArgLoop()
	}
	// The end of the input is Ctrl-D on an empty line. readline checks for it
	// before the keymap, as the terminal's end of file character.
	if len(l.pending) == 0 && c == key.CtrlD && len(l.buf) == 0 {
		l.done, l.eof = true, true
		return
	}
	// vi's replace mode reads its keys from a keymap of its own, which an
	// inputrc file cannot change: a character replaces the one at the
	// cursor, and Rubout puts it back.
	if l.mode == modeViInsert && l.overwrite && len(l.pending) == 0 {
		switch {
		case c == key.Rubout || c == key.Backspace:
			l.run("vi-overstrike-delete", c)
			return
		case c >= ' ' && c <= key.UnicodeMax && c != key.Rubout && !unicode.IsControl(rune(c)):
			l.run("vi-overstrike", c)
			return
		}
	}
	// With convert-meta on, a byte above 0x7f is Esc and the byte without
	// its eighth bit, as readline converts it. A command that reads the next
	// key itself, such as quoted-insert, took the byte whole above, as bash
	// 5.3 inserts it after Ctrl-V (D112).
	if b, ok := rtext.RawByte(rune(c)); ok && b > 0x7F && l.vars.convertMeta {
		l.dispatch(key.Esc)
		l.dispatch(key.Code(b & 0x7F))
		return
	}
	l.dispatch(c)
}

// Inserts reports whether the key c, typed now, runs self-insert: no key of
// a sequence waits, no command, search, prompt or numeric argument reads the
// key, vi's replace mode is off, and the keymap binds c alone to self-insert,
// or binds nothing to a character outside ASCII, which Key then types into
// the line. rline asks this to draw the line in one row before a key that
// does not insert, as bash draws it (D147).
func (l *Line) Inserts(c key.Code) bool {
	switch {
	case l.done || l.readNext != nil || l.viOp != nil || l.searching != nil || l.reading != nil:
		return false
	case len(l.pending) > 0:
		return false
	case l.arg.active && (c >= '0' && c <= '9' || c == '-'):
		return false
	case l.mode == modeViInsert && l.overwrite:
		return false
	}
	if b, ok := rtext.RawByte(rune(c)); ok && b > 0x7F && l.vars.convertMeta {
		return false
	}
	n, prefix := l.keymap.find([]key.Code{c})
	switch {
	case prefix:
		return false
	case n == nil:
		return c >= 0x80 && c <= key.UnicodeMax && !unicode.IsControl(rune(c))
	}
	return n.name == "self-insert"
}

// dispatch runs what the key c, after the keys that are pending, is bound to
// in the keymap.
func (l *Line) dispatch(c key.Code) {
	seq := append(append([]key.Code(nil), l.pending...), c)
	n, prefix := l.keymap.find(seq)
	if prefix {
		// A sequence that is bound and starts a longer one waits as well:
		// the reader waits keyseq-timeout for the next key, as PendingWait
		// says, and Timeout runs it when none comes (D98).
		l.pending = seq
		return
	}
	l.pending = nil
	var name string
	if n == nil && len(seq) > 1 {
		// The keys bound no sequence, but a start of them is bound: readline
		// runs that, and reads the rest again, in the keymap that it leaves.
		// So in vi insert mode Esc and h run vi-movement-mode, then h.
		if k, b := l.keymap.boundPrefix(seq); k > 0 {
			l.runNode(b, seq[k-1])
			for _, r := range seq[k:] {
				l.Key(r)
			}
			return
		}
	}
	if n != nil {
		if n.macro != nil {
			l.runMacro(n)
			return
		}
		name = n.name
	}
	if name == "" {
		// A character the keymap does not name, such as one outside ASCII,
		// is typed into the line. That includes a code point of the raw
		// plane, which stands for a byte that was not UTF-8. Any other key
		// does nothing.
		if len(seq) == 1 && c >= 0x80 && c <= key.UnicodeMax && !unicode.IsControl(rune(c)) {
			name = "self-insert"
		} else {
			l.arg = argument{}
			l.Ding()
			return
		}
	}
	l.seqLen, l.seqKeys = len(seq), seq
	l.run(name, seq[len(seq)-1])
}

// runMacro runs the keys of the macro that n is bound to as though they were
// typed, as many times as the argument says.
func (l *Line) runMacro(n *node) {
	count, _ := l.arg.count()
	l.arg = argument{}
	for range max(count, 1) {
		for _, k := range n.macro {
			l.Key(k)
		}
	}
}

// isearchEscWait is how long an incremental search waits after Esc for the
// next key. A key within it makes a sequence with the Esc, so that M-f ends
// the search and moves forward a word, and without one the Esc ends the
// search. It does not follow keyseq-timeout. bash 5.3, run under a
// pseudo-terminal, read Esc and f 100 ms apart as M-f, and 105 ms apart as
// the two keys, with keyseq-timeout at 0, 50, 500 and 2000.
const isearchEscWait = 100 * time.Millisecond

// SeqWait returns how long a reader that has read keys, after the keys that
// are pending, waits for the next key of a longer sequence before it hands
// keys over as they are (D98). A negative wait lasts until the next key
// arrives. The decoder asks this after an Esc, which starts the sequences
// that the keys of a terminal send.
//
// Keys that do something on their own wait keyseq-timeout, and keys that
// only start a longer sequence wait for the next key, as readline's manual
// says. With keyseq-timeout at zero, the wait lasts until the next key as
// well, except for a lone Esc in vi insert mode, which then acts at once, as
// bash 5.3 showed under a pseudo-terminal. A command that reads the next key
// itself, as quoted-insert does, and a prompt of the line's own take the
// key as it comes, and do not wait. An incremental search waits
// isearchEscWait after Esc.
func (l *Line) SeqWait(keys ...key.Code) time.Duration {
	switch {
	case l.readNext != nil, l.viOp != nil, l.reading != nil:
		return 0
	case l.searching != nil && len(l.pending) == 0 && len(keys) == 1 &&
		containsKey(l.vars.isearchTerminators, keys[0]):
		return isearchEscWait
	}
	return l.waitFor(append(append([]key.Code(nil), l.pending...), keys...))
}

// InSequence reports whether the next key goes on with what the keys before
// it began: a key sequence that is not complete, such as the Esc of M-f, or
// a numeric argument.
func (l *Line) InSequence() bool {
	return len(l.pending) > 0 || l.arg.active
}

// ShowsArg reports whether the line shows the prompt of a numeric argument,
// as Prompt gives it, which is a step of the argument that bash draws also
// while more keys wait (D164). A search or a prompt that reads text starts
// only at a key that ends the loop of the argument, so neither shows then.
func (l *Line) ShowsArg() bool {
	return l.arg.shown()
}

// PendingWait reports whether the keys that are pending are bound on their
// own and also start a longer sequence, and how long the reader waits for
// the next key before it calls Timeout (D98).
func (l *Line) PendingWait() (time.Duration, bool) {
	switch {
	case len(l.pending) == 0:
		return 0, false
	case l.searching != nil && len(l.pending) == 1 &&
		containsKey(l.vars.isearchTerminators, l.pending[0]):
		return isearchEscWait, true
	}
	d := l.waitFor(l.pending)
	return d, d >= 0
}

// waitFor returns how long the reader waits after the keys seq for the next
// key of a longer sequence.
func (l *Line) waitFor(seq []key.Code) time.Duration {
	if l.keymap.bound(seq) == nil {
		return -1
	}
	switch {
	case l.vars.keyseqTimeout > 0:
		return time.Duration(l.vars.keyseqTimeout) * time.Millisecond
	case l.mode == modeViInsert && len(seq) == 1 && seq[0] == key.Esc:
		return 0
	}
	return -1
}

// Timeout runs the keys that are pending as the sequence they are, because
// no key came within the wait that PendingWait gave, as readline uses the
// shorter sequence after keyseq-timeout (D98). It returns the last of the
// keys, and key.None when none was pending.
func (l *Line) Timeout() key.Code {
	seq := l.pending
	if len(seq) == 0 {
		return key.None
	}
	top := l.depth == 0
	l.depth++
	defer func() {
		l.depth--
		if top {
			l.viKeyDone()
		}
	}()
	l.pending = nil
	c := seq[len(seq)-1]
	if l.searching != nil {
		l.searchSeq(seq, true)
		return c
	}
	l.runBound(seq)
	return c
}

// runBound runs what the keys seq are bound to, as a whole sequence.
func (l *Line) runBound(seq []key.Code) {
	n := l.keymap.bound(seq)
	switch {
	case n == nil:
		l.arg = argument{}
		l.Ding()
	case n.macro != nil:
		l.runMacro(n)
	default:
		l.seqLen, l.seqKeys = len(seq), seq
		l.run(n.name, seq[len(seq)-1])
	}
}

// runNode runs what the keymap node b is bound to, for the key c.
func (l *Line) runNode(b *node, c key.Code) {
	if b.macro != nil {
		for _, k := range b.macro {
			l.Key(k)
		}
		return
	}
	l.seqLen, l.seqKeys = 1, []key.Code{c}
	l.run(b.name, c)
}

// viKeyDone ends the keys of a command in vi command mode once the command
// is complete, and keeps them for redo when it changed the line.
func (l *Line) viKeyDone() {
	if !l.viRecording || l.mode != modeViCommand || l.viOp != nil || l.readNext != nil ||
		len(l.pending) > 0 || l.arg.active || l.searching != nil || l.reading != nil {
		return
	}
	if l.viChange {
		l.viRedo = append(l.viRedo[:0:0], l.viRec...)
	}
	l.viRecording = false
}

// run runs the command called name for the key c, with the numeric argument
// typed before it.
func (l *Line) run(name string, c key.Code) {
	cmd := commands[name]
	if cmd == nil && l.handler == nil {
		// A command that this package does not have, and no program to ask.
		l.arg = argument{}
		l.Ding()
		return
	}
	arg := l.arg
	l.arg = argument{}
	count, explicit := arg.count()
	l.this, l.thisKill = name, false
	// A command can run another one, as call-last-kbd-macro does, so the
	// running command is put back afterwards.
	prevCmd, prevCall := l.cmd, l.call
	l.cmd, l.call = cmd, call{count: count, explicit: explicit, key: c, arg: arg}
	l.undo.begin()
	l.regionKept = false
	switch {
	case l.handler != nil && l.handler(name, c):
	case cmd != nil:
		cmd(l, l.call)
	default:
		l.Ding()
	}
	l.endCommand(name)
	l.undo.end()
	l.cmd, l.call = prevCmd, prevCall
	l.last, l.lastKill = l.this, l.thisKill
	if l.mode == modeViCommand && (name == "previous-history" || name == "next-history") {
		// vi puts the cursor at the start of the line it brings back, and
		// the mark at its end.
		l.point, l.mark = 0, len(l.buf)
	}
	l.viClamp()
}

// call is what a command is given: the numeric argument, whether one was
// typed, and the key that ran it.
type call struct {
	count    int
	explicit bool
	key      key.Code
	arg      argument // the argument as it was typed, for digit-argument
}
