package readline

import (
	"strings"
	"unicode/utf8"

	rtext "github.com/xo/rline/internal/text"
	"github.com/xo/rline/key"
)

// isearch is the state of an incremental search: what is searched for, which
// way, where the last match is, and the line as it was before the search.
type isearch struct {
	query   string
	reverse bool
	failed  bool

	// The history line that holds the match, and where in it the search
	// stands. pos counts like History.pos: len(entries) is the line that
	// was being edited.
	pos, index int

	// The line, the cursor and the mark before the search, and where in the
	// history the line was.
	origText         string
	origPoint, origM int
	origPos          int

	// found is the text of the last match, which the search skips when it
	// moves on to other lines, so that the same text is not found twice, and
	// foundPos is its history line. foundPos is -1 before a match.
	found    string
	foundPos int
}

// Prompt returns the prompt that the line shows in place of the program's
// own, such as the prompt of an incremental search. It is empty when the
// program's prompt is shown.
//
// readline shows one while a numeric argument is typed as well, such as
// "(arg: 3) ". The prompt of a non-incremental search and of
// execute-named-command goes after the program's prompt, as PromptFollows
// says.
func (l *Line) Prompt() string {
	s := l.searching
	if s == nil {
		if r := l.reading; r != nil {
			return r.prompt
		}
		if l.arg.shown() {
			return l.arg.prompt()
		}
		return ""
	}
	var sb strings.Builder
	sb.WriteByte('(')
	if s.failed {
		sb.WriteString("failed ")
	}
	if s.reverse {
		sb.WriteString("reverse-")
	}
	sb.WriteString("i-search)`")
	sb.WriteString(s.query)
	sb.WriteString("': ")
	return sb.String()
}

// PromptFollows reports whether the prompt that Prompt gives goes after the
// program's prompt, and not in its place. bash 5.3.20 wrote the prompt of a
// non-incremental search, of vi's / and of execute-named-command after PS1
// or PS2, without the mode string of show-mode-in-prompt, on 2026-12-03 and
// 2026-12-06. vi's ? reads its text in the same way. The prompt of an
// incremental search and of a numeric argument took the place of PS1.
func (l *Line) PromptFollows() bool {
	return l.searching == nil && l.reading != nil
}

// SearchString returns the text that the last incremental search looked for,
// which a search that starts with nothing looks for again.
func (l *Line) SearchString() string { return l.lastSearch }

// SetSearchString sets the text that a search that starts with nothing looks
// for, so that a program can carry it from one line to the next.
func (l *Line) SetSearchString(s string) { l.lastSearch = s }

// startSearch starts an incremental search, backward when reverse is set.
func (l *Line) startSearch(reverse bool) {
	l.searching = &isearch{
		reverse:   reverse,
		pos:       l.history.pos,
		index:     l.point,
		origText:  string(l.buf),
		origPoint: l.point,
		origM:     l.mark,
		origPos:   l.history.pos,
		foundPos:  -1,
	}
}

// searchLine returns the text of the history line at pos as the search sees
// it. The line being edited is the text from before the search.
func (l *Line) searchLine(pos int) string {
	if pos == l.searching.origPos {
		return l.searching.origText
	}
	return l.history.line(pos)
}

// searchKey reads one key during an incremental search.
//
// Esc is a terminator and the start of the sequences after Esc, such as M-f,
// so it waits for the next key as any start of a sequence does, and the
// reader calls Timeout when none comes within isearchEscWait (D98).
func (l *Line) searchKey(c key.Code) {
	seq := append(append([]key.Code(nil), l.pending...), c)
	if _, prefix := l.keymap.find(seq); prefix {
		l.pending = seq
		return
	}
	l.pending = nil
	l.searchSeq(seq, false)
}

// searchSeq runs the keys seq, a whole sequence, during an incremental
// search. timedOut says that seq also starts a longer sequence, and that no
// more keys came.
func (l *Line) searchSeq(seq []key.Code, timedOut bool) {
	var name string
	if n := l.keymap.bound(seq); n != nil {
		name = n.name
	}
	c := seq[len(seq)-1]
	s := l.searching
	switch {
	case len(seq) == 1 && containsKey(l.vars.isearchTerminators, c):
		l.endSearch()
	case name == "reverse-search-history" || name == "forward-search-history":
		reverse := name == "reverse-search-history"
		if reverse != s.reverse {
			// A change of direction searches again from the match, the
			// other way, so it can stay on the same match.
			s.reverse = reverse
			l.runSearch()
			return
		}
		if s.query == "" {
			if l.lastSearch != "" {
				s.query = l.lastSearch
				l.runSearch()
			}
			return
		}
		switch {
		case s.reverse && s.index >= 0:
			s.index--
		case !s.reverse && s.index != len(l.searchLine(s.pos)):
			s.index++
		default:
			l.Ding()
		}
		l.runSearch()
	case name == "backward-delete-char":
		if s.query == "" {
			l.Ding()
		} else {
			// Backspace takes the last character of the text, which is a
			// grapheme cluster, as backward-delete-char takes it in the
			// line (D158, backlog item 180). bash 5.3.20 took e and
			// U+0301 in one step on 2026-12-06, and took the ZWJ family
			// one wide code point at a time, as D158 says it steps over
			// the family in the line.
			n := 1
			if !l.singleByte() {
				_, n = utf8.DecodeLastRuneInString(s.query)
				q := []byte(s.query)
				n = len(q) - rtext.ClusterStart(q, len(q)-n, len(q))
			}
			s.query = s.query[:len(s.query)-n]
		}
		if s.query == "" {
			l.Ding()
		}
		l.runSearch()
	case len(seq) == 1 && c == key.CtrlW || name == "unix-word-rubout":
		// C-w adds the rest of the word after the match to the text searched
		// for, and C-y the rest of the line. Each key does so even when it
		// is bound to another command, and so does a key bound to
		// unix-word-rubout or to yank, as readline 8.3 does.
		l.searchYank(true)
	case len(seq) == 1 && c == key.CtrlY || name == "yank":
		l.searchYank(false)
	case name == "abort" || c == key.Bell:
		l.buf = []byte(s.origText)
		l.point, l.mark = s.origPoint, s.origM
		l.searching = nil
		l.regionActive = false
	case name == "self-insert" || name == "" && len(seq) == 1 && c >= 0x80 && c <= key.UnicodeMax:
		s.query += string(rtextRune(c))
		l.runSearch()
	default:
		// Any other key ends the search where it stands, and then runs as
		// it would have. Keys that waited already run as they stand.
		l.endSearch()
		if timedOut {
			l.runBound(seq)
			return
		}
		for _, k := range seq {
			l.Key(k)
		}
	}
}

// searchYank adds text of the line that the search shows to the text
// searched for, and searches again. The text starts after the match, which
// is as long as the text searched for, and runs to the end of the word, or
// to the end of the line when word is false. A search with nothing to search
// for fails, so this fails at the end of the line when nothing was typed.
func (l *Line) searchYank(word bool) {
	s := l.searching
	start := min(l.point+len(s.query), len(l.buf))
	end := len(l.buf)
	if word {
		end = start
		for end < len(l.buf) && l.isWord(l.runeAt(end)) {
			end = l.nextChar(end)
		}
	}
	s.query += string(l.buf[start:end])
	l.runSearch()
}

// rtextRune returns the character that typing c gives.
func rtextRune(c key.Code) rune { return rune(c &^ key.ModMask) }

// containsKey reports whether keys holds c.
func containsKey(keys []key.Code, c key.Code) bool {
	for _, k := range keys {
		if k == c {
			return true
		}
	}
	return false
}

// runSearch looks for the query from where the search stands, through the
// history in the direction of the search, and shows what it finds. A search
// that finds nothing rings the bell and leaves the last match in the line.
func (l *Line) runSearch() {
	s := l.searching
	s.failed = false
	// The match is the active region while the search shows it, and a
	// search that fails shows none, as in bash 5.3 (D107).
	l.regionActive = false
	if s.query == "" {
		s.failed = true
		return
	}
	line := l.searchLine(s.pos)
	for {
		if i, ok := s.match(line); ok {
			s.index = i
			s.found, s.foundPos = line, s.pos
			l.buf = []byte(line)
			l.point = i
			l.mark = i + len(s.query)
			l.activateRegion(false)
			return
		}
		// The next line, past lines too short to hold the query and past
		// the line of the last match.
		for {
			if s.reverse {
				s.pos--
			} else {
				s.pos++
			}
			if s.pos < 0 || s.pos > len(l.history.entries) {
				s.failed = true
				s.pos = s.foundPos
				if s.pos < 0 {
					s.pos = s.origPos
				}
				l.Ding()
				return
			}
			line = l.searchLine(s.pos)
			if (s.foundPos < 0 || line != s.found) && len(line) >= len(s.query) {
				break
			}
		}
		if s.reverse {
			s.index = len(line) - len(s.query)
		} else {
			s.index = 0
		}
	}
}

// match looks for the query in line, from the index of the search, in its
// direction.
func (s *isearch) match(line string) (int, bool) {
	if s.reverse {
		for i := min(s.index, len(line)); i >= 0; i-- {
			if strings.HasPrefix(line[i:], s.query) {
				return i, true
			}
		}
		return 0, false
	}
	for i := max(s.index, 0); i+len(s.query) <= len(line); i++ {
		if strings.HasPrefix(line[i:], s.query) {
			return i, true
		}
	}
	return 0, false
}

// endSearch ends the search and leaves the line at the last match, as the
// line of the history it came from, with the cursor where the match starts.
// The match is no longer the active region.
// A search that found nothing leaves the line as it was.
func (l *Line) endSearch() {
	s := l.searching
	l.searching = nil
	l.regionActive = false
	if s.query != "" {
		l.lastSearch = s.query
	}
	if s.foundPos < 0 {
		return
	}
	point := l.point
	// Moving to the history line keeps what was typed into the line being
	// edited, which is the text from before the search.
	l.buf = []byte(s.origText)
	if s.foundPos != l.history.pos {
		l.moveTo(s.foundPos)
	} else {
		l.set(s.found)
	}
	l.point = min(point, len(l.buf))
}
