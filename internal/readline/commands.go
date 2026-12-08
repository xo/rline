package readline

import (
	"bytes"
	"maps"
	"slices"
	"unicode"
	"unicode/utf8"

	rtext "github.com/xo/rline/internal/text"
	"github.com/xo/rline/key"
)

// Has reports whether this package has the command called name.
func Has(name string) bool { return commands[name] != nil }

// Names returns the names of every command of this package, sorted.
func Names() []string { return slices.Sorted(maps.Keys(commands)) }

// command is one of readline's commands, by what it does to the line.
type command func(l *Line, c call)

// commands are the commands this package has, by readline's names. A name
// that a keymap binds and that is missing here does nothing and rings the
// bell, as an unbound key does.
//
// The map is filled in init, because do-lowercase-version runs another
// command, and a map that refers to itself cannot be a package variable.
var commands map[string]command

func init() {
	commands = map[string]command{
		// Moving.
		"beginning-of-line": func(l *Line, _ call) { l.point = 0 },
		"end-of-line":       func(l *Line, _ call) { l.point = len(l.buf) },
		"forward-char":      func(l *Line, c call) { l.moveChars(c.count) },
		"backward-char":     func(l *Line, c call) { l.moveChars(-c.count) },
		"forward-word":      func(l *Line, c call) { l.moveWords(c.count) },
		"backward-word":     func(l *Line, c call) { l.moveWords(-c.count) },

		// Typing.
		"self-insert":   func(l *Line, c call) { l.insertKey(c.key, c.count) },
		"tab-insert":    func(l *Line, c call) { l.insertKey('\t', c.count) },
		"quoted-insert": quotedInsert,

		// Deleting and killing.
		"delete-char":             deleteChar,
		"backward-delete-char":    backwardDeleteChar,
		"kill-line":               killLine,
		"backward-kill-line":      killToStart,
		"unix-line-discard":       killToStart,
		"kill-whole-line":         func(l *Line, _ call) { l.point = 0; l.kill(0, len(l.buf)) },
		"kill-word":               killWord,
		"backward-kill-word":      func(l *Line, c call) { killWord(l, call{count: -c.count}) },
		"unix-word-rubout":        unixWordRubout,
		"delete-horizontal-space": deleteHorizontalSpace,

		// Yanking.
		"yank":          yank,
		"yank-pop":      yankPop,
		"yank-last-arg": yankLastArg,
		"yank-nth-arg":  yankNthArg,

		// Changing text.
		"transpose-chars": transposeChars,
		"transpose-words": transposeWords,
		"upcase-word":     func(l *Line, c call) { l.caseWords(c.count, (*Line).upcase) },
		"downcase-word":   func(l *Line, c call) { l.caseWords(c.count, (*Line).downcase) },
		"capitalize-word": func(l *Line, c call) { l.caseWords(c.count, (*Line).capitalize) },

		// The numeric argument.
		"digit-argument": digitArgument,

		// Undo.
		"undo": func(l *Line, c call) {
			for i := 0; i < max(c.count, 1); i++ {
				if !l.undoOne() {
					l.Ding()
					return
				}
			}
		},
		"revert-line": func(l *Line, _ call) {
			// With nothing to take back, bash 5.3.20 rang the bell on
			// 2026-12-03, on the first line and on the line after PS2
			// (D143).
			if !l.undoOne() {
				l.Ding()
				return
			}
			for l.undoOne() {
			}
			l.mark = 0
		},

		// The mark.
		"set-mark": func(l *Line, c call) {
			l.mark = l.point
			if c.explicit {
				l.mark = min(max(c.count, 0), len(l.buf))
			}
		},
		"exchange-point-and-mark": func(l *Line, _ call) {
			l.point, l.mark = min(l.mark, len(l.buf)), l.point
			l.activateRegion(true)
		},

		// History.
		"previous-history":     func(l *Line, c call) { l.walkHistory(-c.count) },
		"next-history":         func(l *Line, c call) { l.walkHistory(c.count) },
		"beginning-of-history": func(l *Line, _ call) { l.historyTo(0) },
		"end-of-history":       func(l *Line, _ call) { l.historyTo(len(l.history.entries)) },

		// Incremental search.
		"reverse-search-history": func(l *Line, _ call) { l.startSearch(true) },
		"forward-search-history": func(l *Line, _ call) { l.startSearch(false) },

		// Completion.
		"complete":               complete,
		"possible-completions":   possibleCompletions,
		"insert-completions":     insertCompletions,
		"menu-complete":          func(l *Line, c call) { menuComplete(l, c.count, false) },
		"menu-complete-backward": func(l *Line, c call) { menuComplete(l, -c.count, false) },

		// Ending the line.
		"accept-line": func(l *Line, _ call) { l.done = true },
		"insert-comment": func(l *Line, _ call) {
			l.insert(0, []byte(l.vars.commentBegin))
			l.done = true
		},

		// Commands that act on keys rather than text.
		"abort": func(l *Line, _ call) { l.Ding() },
		// readline runs what the key in lower case is bound to after the
		// same prefix, so M-C runs M-c (D112). The probe recorded it.
		"do-lowercase-version": func(l *Line, c call) {
			prefix := l.seqKeys[:max(len(l.seqKeys)-1, 0)]
			for _, k := range prefix {
				l.dispatch(k)
			}
			l.dispatch(key.Code(unicode.ToLower(rune(c.key))))
		},
		// Drawing is the renderer's, so these change nothing in the line.
		"clear-screen":          func(*Line, call) {},
		"redraw-current-line":   func(*Line, call) {},
		"bracketed-paste-begin": bracketedPasteBegin,
	}
}

// pasteEnd is the sequence that a terminal sends after a paste, in bracketed
// paste mode.
var pasteEnd = []key.Code{key.Esc, '[', '2', '0', '1', '~'}

// bracketedPasteBegin reads the keys of a paste, up to pasteEnd, and puts
// them into the line as text with Paste. A program that reads the paste from
// the terminal itself runs Paste in place of this command.
func bracketedPasteBegin(l *Line, _ call) {
	var keys []key.Code
	var next func(k key.Code)
	next = func(k key.Code) {
		keys = append(keys, k)
		n := len(keys) - len(pasteEnd)
		if n < 0 || !slices.Equal(keys[n:], pasteEnd) {
			l.readNext = next
			return
		}
		var text []byte
		for _, k := range keys[:n] {
			text = rtext.AppendRune(text, rune(k&^key.ModMask))
		}
		l.this, l.thisKill = "bracketed-paste-begin", false
		l.Paste(string(text))
		l.last, l.lastKill = l.this, l.thisKill
	}
	l.readNext = next
}

// Paste puts text into the line at the cursor, as readline puts a bracketed
// paste: as text, whatever the keys in it are bound to. A carriage return
// becomes a line feed. The mark goes to the start of the text and the cursor
// to its end, and undo takes the whole paste back in one step. The text is
// the active region until the next command (D107).
func (l *Line) Paste(text string) {
	if l.undo.open == nil {
		l.undo.begin()
		defer l.undo.end()
	}
	b := bytes.ReplaceAll([]byte(text), []byte{'\r'}, []byte{'\n'})
	start := l.point
	l.insert(start, b)
	l.mark, l.point = start, start+len(b)
	l.activateRegion(false)
}

// moveChars moves the cursor n characters, forward when n is positive. It
// rings the bell at either end of the line.
func (l *Line) moveChars(n int) {
	for ; n > 0; n-- {
		if l.point >= len(l.buf) {
			l.Ding()
			return
		}
		l.point = l.nextChar(l.point)
	}
	for ; n < 0; n++ {
		if l.point <= 0 {
			l.Ding()
			return
		}
		l.point = l.prevChar(l.point)
	}
}

// moveWords moves the cursor to the end of the next word, n times, or back to
// the start of the previous word when n is negative.
func (l *Line) moveWords(n int) {
	l.point = l.wordsFrom(l.point, n)
}

// wordsFrom returns where n words from pos end, or start when n is negative.
func (l *Line) wordsFrom(pos, n int) int {
	for ; n > 0; n-- {
		pos = l.wordEnd(pos)
	}
	for ; n < 0; n++ {
		pos = l.wordStart(pos)
	}
	return pos
}

// insertKey types the character of c n times at the cursor. In overwrite
// mode each one replaces the character at the cursor, until the end of the
// line.
func (l *Line) insertKey(c key.Code, n int) {
	if n <= 0 {
		return
	}
	// A byte that was not UTF-8 arrives as a code point of the raw plane, and
	// goes back into the line as that byte, as rline's editor stores it.
	text := bytes.Repeat(rtext.AppendRune(nil, rune(c&^key.ModMask)), n)
	if l.overwrite {
		end := l.point
		for i := 0; i < n && end < len(l.buf); i++ {
			end = l.nextChar(end)
		}
		l.replace(l.point, end, text)
		l.point += len(text)
		return
	}
	l.insert(l.point, text)
	l.point += len(text)
}

// quotedInsert types the next key into the line as it is, whatever it is
// bound to, as many times as the argument says.
func quotedInsert(l *Line, c call) {
	l.readNext = func(k key.Code) {
		l.this, l.thisKill = "quoted-insert", false
		l.undo.begin()
		l.insertKey(k, c.count)
		l.undo.end()
		l.last, l.lastKill = l.this, l.thisKill
	}
}

// deleteChar deletes the character at the cursor. With a numeric argument it
// kills that many characters, which puts them on the kill ring and leaves the
// mark where it was.
func deleteChar(l *Line, c call) {
	if c.count < 0 {
		backwardDeleteChar(l, call{count: -c.count, explicit: c.explicit})
		return
	}
	if l.point >= len(l.buf) {
		l.Ding()
		return
	}
	end := l.point
	for i := 0; i < c.count && end < len(l.buf); i++ {
		end = l.nextChar(end)
	}
	if c.explicit {
		l.killText(l.point, end)
		return
	}
	l.remove(l.point, end)
}

// backwardDeleteChar deletes the character before the cursor. With a numeric
// argument it kills that many characters.
func backwardDeleteChar(l *Line, c call) {
	if c.count < 0 {
		deleteChar(l, call{count: -c.count, explicit: c.explicit})
		return
	}
	if l.point <= 0 {
		l.Ding()
		return
	}
	start := l.point
	for i := 0; i < c.count && start > 0; i++ {
		start = l.prevChar(start)
	}
	if c.explicit {
		l.killText(start, l.point)
		return
	}
	// In overwrite mode the characters become spaces, and the cursor moves
	// back over them.
	if l.overwrite {
		l.replace(start, l.point, bytes.Repeat([]byte(" "), l.charCount(start, l.point)))
		l.point = start
		return
	}
	l.remove(start, l.point)
	l.point = start
}

// killLine kills from the cursor to the end of the line, or to its start when
// the argument is negative.
func killLine(l *Line, c call) {
	if c.count < 0 {
		l.kill(0, l.point)
		return
	}
	l.kill(l.point, len(l.buf))
}

// killWord kills to the end of the next word, or back to the start of the
// previous word when the argument is negative.
func killWord(l *Line, c call) {
	pos := l.wordsFrom(l.point, c.count)
	if pos < l.point {
		l.kill(pos, l.point)
		return
	}
	l.kill(l.point, pos)
}

// unixWordRubout kills the word before the cursor, where only spaces and tabs
// separate words.
func unixWordRubout(l *Line, c call) {
	start := l.point
	for i := 0; i < max(c.count, 1); i++ {
		start = l.blankWordStart(start)
	}
	if start == l.point {
		l.Ding()
		return
	}
	l.kill(start, l.point)
}

// killToStart kills from the start of the line to the cursor, as
// backward-kill-line and unix-line-discard do. At the start of the line it
// rings the bell, as bash 5.3 rang it.
func killToStart(l *Line, _ call) {
	if l.point == 0 {
		l.Ding()
		return
	}
	l.kill(0, l.point)
}

// deleteHorizontalSpace deletes the spaces and tabs around the cursor.
func deleteHorizontalSpace(l *Line, _ call) {
	start, end := l.point, l.point
	for start > 0 && isBlank(l.runeBefore(start)) {
		start = l.prevChar(start)
	}
	for end < len(l.buf) && isBlank(l.runeAt(end)) {
		end = l.nextChar(end)
	}
	l.remove(start, end)
	l.point = start
}

// yank inserts the kill at the top of the ring. The mark goes to the start of
// what was inserted and the cursor to its end, so that yank-pop can find it.
func yank(l *Line, _ call) {
	text, ok := l.kills.current()
	if !ok {
		l.Ding()
		return
	}
	l.mark = l.point
	l.insert(l.point, text)
	l.point += len(text)
}

// yankPop replaces what the last yank inserted with the next older kill. It
// does nothing unless the command before it was a yank.
func yankPop(l *Line, _ call) {
	if l.last != "yank" && l.last != "yank-pop" {
		l.Ding()
		return
	}
	start := min(l.mark, l.point)
	l.remove(start, max(l.mark, l.point))
	l.kills.rotate()
	text, _ := l.kills.current()
	l.insert(start, text)
	l.mark, l.point = start, start+len(text)
}

// yankLastArg inserts the last word of the previous history line, or the
// word that an argument picks, as yank-nth-arg picks it. Run again at once,
// it replaces that word with the same word of the line before. A negative
// argument to a run that follows turns the walk around, toward newer lines,
// and the walk stops at the newest line. These follow the recordings of
// readline 8.3.
func yankLastArg(l *Line, c call) {
	if l.last != "yank-last-arg" {
		l.lastArgBack, l.lastArgDir = 0, 1
		l.lastArgWord, l.lastArgPicked = c.count, c.explicit
		l.lastArgStart, l.lastArgEnd = l.point, l.point
	} else if c.explicit && c.count < 0 {
		l.lastArgDir = -l.lastArgDir
	}
	l.remove(l.lastArgStart, l.lastArgEnd)
	l.point = l.lastArgStart
	l.lastArgEnd = l.lastArgStart
	l.lastArgBack = max(1, l.lastArgBack+l.lastArgDir)
	ws, ok := l.previousWords(l.lastArgBack)
	n := len(ws) - 1
	if l.lastArgPicked {
		n = wordIndex(l.lastArgWord, len(ws))
	}
	if !ok || n < 0 || n >= len(ws) {
		l.Ding()
		return
	}
	start := l.point
	l.insert(start, []byte(ws[n]))
	l.point = start + len(ws[n])
	l.mark = start
	l.lastArgEnd = l.point
}

// yankNthArg inserts word n of the previous history line, counting from 0,
// where n is the argument and 1 without one. A negative n counts back from
// the last word, so that -1 is the word before it, as readline 8.3 does.
func yankNthArg(l *Line, c call) {
	ws, ok := l.previousWords(1)
	n := wordIndex(c.count, len(ws))
	if !ok || n < 0 || n >= len(ws) {
		l.Ding()
		return
	}
	start := l.point
	l.insert(start, []byte(ws[n]))
	l.point = start + len(ws[n])
	l.mark = start
}

// digitArgument puts the digit, or the leading minus, of the key into the
// numeric argument. readline's loop of the argument shows the argument as it
// stands first, which is "(arg: 1) " for a new one (D164). A minus after
// digits adds nothing: it ends the loop, and runs as a key of its own with
// the argument. bash 5.3.20 typed two minus signs for M-2 M-- on 2026-12-06,
// as for M-2 and a plain minus.
func digitArgument(l *Line, c call) {
	l.arg = c.arg
	l.arg.hidden = false
	l.this, l.thisKill = l.last, l.lastKill
	l.showArg()
	if !l.arg.add(c.key) {
		l.endArgLoop()
		l.dispatch(c.key)
	}
}

// wordIndex turns the argument of yank-nth-arg into the index of a word of
// a line of count words.
func wordIndex(arg, count int) int {
	if arg < 0 {
		return count - 1 + arg
	}
	return arg
}

// transposeChars drags the character before the cursor forward over the
// next count characters, or to the end of the line when fewer are left, and
// moves the cursor past it. At the end of the line it swaps the two
// characters before the cursor, whatever the count but zero. Away from the
// end, a count of zero or less changes nothing, as readline's manual says
// and readline 8.3 does.
func transposeChars(l *Line, c call) {
	n := c.count
	if n == 0 {
		return
	}
	if l.point >= len(l.buf) {
		if l.point == 0 || l.prevChar(l.point) == 0 {
			l.Ding()
			return
		}
		l.point = l.prevChar(l.point)
		n = 1
	}
	if l.point == 0 {
		l.Ding()
		return
	}
	// A negative count takes the character out and puts it back where it
	// was, so the line does not change, and undo has a step for it, as in
	// readline 8.3.
	start := l.prevChar(l.point)
	ch := l.remove(start, l.point)
	pos := start
	for ; n > 0 && pos < len(l.buf); n-- {
		pos = l.nextChar(pos)
	}
	l.insert(pos, ch)
	l.point = pos + len(ch)
}

// transposeWords swaps the word before the cursor with the word after it,
// and moves the cursor past both. At the end of the line it swaps the last
// two words.
func transposeWords(l *Line, _ call) {
	w2End := l.wordEnd(l.point)
	w2Start := l.wordStart(w2End)
	w1Start := l.wordStart(w2Start)
	w1End := l.wordEnd(w1Start)
	if w1Start == w2Start || w2Start == w2End || w1End > w2Start {
		l.Ding()
		return
	}
	w1 := append([]byte(nil), l.buf[w1Start:w1End]...)
	w2 := append([]byte(nil), l.buf[w2Start:w2End]...)
	between := append([]byte(nil), l.buf[w1End:w2Start]...)
	text := append(append(w2, between...), w1...)
	l.replace(w1Start, w2End, text)
	l.point = w2End
}

// caseWords rewrites the next n words with fn and moves past them. With a
// negative count it rewrites the words before the cursor and leaves the
// cursor where it is.
func (l *Line) caseWords(n int, fn func(*Line, []byte) []byte) {
	if n < 0 {
		start := l.wordsFrom(l.point, n)
		l.changeCase(start, l.point, fn)
		return
	}
	pos := l.point
	for i := 0; i < n; i++ {
		end := l.wordEnd(pos)
		l.changeCase(pos, end, fn)
		pos = l.wordEnd(pos)
	}
	l.point = pos
}

// upcase returns text in upper case.
func (l *Line) upcase(text []byte) []byte {
	if l.singleByte() {
		return asciiCase(text, unicode.ToUpper)
	}
	return utf8Case(text, unicode.ToUpper)
}

// downcase returns text in lower case.
func (l *Line) downcase(text []byte) []byte {
	if l.singleByte() {
		return asciiCase(text, unicode.ToLower)
	}
	return utf8Case(text, unicode.ToLower)
}

// utf8Case maps each character of UTF-8 in text with fn. A byte that is not
// part of a character stays as it is, as readline 8.3 keeps it. Go's
// bytes.ToUpper reads such a byte as U+FFFD and writes the three bytes of
// U+FFFD in its place.
func utf8Case(text []byte, fn func(rune) rune) []byte {
	out := make([]byte, 0, len(text))
	for i := 0; i < len(text); {
		r, n := utf8.DecodeRune(text[i:])
		if r == utf8.RuneError && n == 1 {
			out = append(out, text[i])
		} else {
			out = utf8.AppendRune(out, fn(r))
		}
		i += n
	}
	return out
}

// asciiCase maps each ASCII byte of text with fn, and keeps every other byte
// as it is. When each byte is one character, rline cannot read the case of a
// byte above 0x7f, which belongs to the locale (D111).
func asciiCase(text []byte, fn func(rune) rune) []byte {
	out := make([]byte, len(text))
	for i, b := range text {
		if b < utf8.RuneSelf {
			b = byte(fn(rune(b)))
		}
		out[i] = b
	}
	return out
}

// capitalize returns text with the first letter or digit of its word in
// upper case and the rest of the word in lower case.
func (l *Line) capitalize(text []byte) []byte {
	var out []byte
	first := true
	for i := 0; i < len(text); {
		r, n := utf8.DecodeRune(text[i:])
		if l.singleByte() {
			r, n = byteRune(text[i]), 1
		}
		switch {
		case !l.isWord(r):
		case first:
			r = unicode.ToUpper(r)
			first = false
		default:
			r = unicode.ToLower(r)
		}
		// A byte that is not part of a character of UTF-8 stays, as
		// readline keeps it.
		if (r > unicode.MaxASCII && l.singleByte()) || (r == utf8.RuneError && n == 1) {
			out = append(out, text[i])
		} else {
			out = utf8.AppendRune(out, r)
		}
		i += n
	}
	return out
}

// walkHistory moves n lines through the history, back when n is negative.
func (l *Line) walkHistory(n int) {
	if !l.moveTo(l.history.pos + n) {
		target := min(max(l.history.pos+n, 0), len(l.history.entries))
		if !l.moveTo(target) {
			l.Ding()
		}
	}
}

// historyTo moves to the history line at pos.
func (l *Line) historyTo(pos int) {
	if !l.moveTo(pos) {
		l.Ding()
	}
}
