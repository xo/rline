package readline

import (
	"slices"
	"strings"
)

// History is the list of earlier lines that the history commands walk.
//
// An edit to an earlier line is kept while the line is being read, so that
// moving away and back finds the edit, as readline does.
type History struct {
	entries []string

	pos   int            // the line being edited: len(entries) is the new one
	edits map[int]string // what each line was changed to while walking

	// detached says that the line shows an earlier line, kept in edits,
	// while pos is the new line. SetHistory leaves the walk so when the
	// history changes under a line that the walk shows.
	detached bool
}

// Add appends a line to the history.
func (h *History) Add(line string) {
	h.entries = append(h.entries, line)
}

// Entry returns the history line at pos, counted from the oldest, and reports
// false when there is none.
func (h *History) Entry(pos int) (string, bool) {
	if pos < 0 || pos >= len(h.entries) {
		return "", false
	}
	return h.entries[pos], true
}

// start puts the history at the new line, before a line is read.
func (h *History) start() {
	h.pos = len(h.entries)
	h.edits = make(map[int]string)
	h.detached = false
}

// line returns the text of the history line at pos, with its edits.
func (h *History) line(pos int) string {
	if text, ok := h.edits[pos]; ok {
		return text
	}
	if pos < len(h.entries) {
		return h.entries[pos]
	}
	return ""
}

// moveTo leaves the line being edited for the one at pos, keeping what was
// typed into the line it leaves. It reports false when pos is outside the
// history.
func (l *Line) moveTo(pos int) bool {
	h := l.history
	if pos < 0 || pos > len(h.entries) || (pos == h.pos && !h.detached) {
		return false
	}
	if !h.detached {
		h.edits[h.pos] = string(l.buf)
	}
	h.detached = false
	h.pos = pos
	l.set(h.line(pos))
	return true
}

// SetHistory makes entries, oldest first, the history that the line walks,
// while the line is read. A program changes the history so when it adds an
// entry from RunAtPrompt, as a trap at bash's prompt runs history -s.
//
// The new line stays after the newest entry, so that previous-history finds
// an entry that went in, as it does in bash 5.3. An entry that stays keeps
// its edit. When the line shows an earlier line, the line keeps its text,
// and the walk goes on from the new line, as in bash: previous-history
// finds the newest entry, and next-history the new line as it was typed.
// What was typed into the earlier line since the walk came to it is then
// lost when the walk leaves it, as bash loses it.
func (l *Line) SetHistory(entries []string) {
	h := l.history
	// The entries that stay are in the same order in both lists, so a walk
	// over both finds where each one is now. The new line is after the last
	// entry in both.
	at := make(map[int]int, len(h.entries)+1)
	j := 0
	for i, e := range h.entries {
		if j < len(entries) && entries[j] == e {
			at[i] = j
			j++
		}
	}
	at[len(h.entries)] = len(entries)
	if h.pos != len(h.entries) {
		h.detached = true
	}
	edits := make(map[int]string, len(h.edits))
	for i, text := range h.edits {
		if n, ok := at[i]; ok {
			edits[n] = text
		}
	}
	h.entries = slices.Clone(entries)
	h.edits = edits
	h.pos = len(entries)
}

// words splits an earlier line into its words, as readline's history
// library splits it for yank-nth-arg and yank-last-arg. Its manual says the
// words are split "much as the shell might", and the recordings of readline
// 8.3 in testdata/readline-emacs.txt give the rules:
//
//   - Spaces, tabs and newlines end a word.
//   - A quoted part, a part after a backslash, a part in backquotes, and a
//     group in parentheses that starts with $( <( >( @( !( +( *( or ?( stay
//     in the word. Each runs to the end of the line when it is not closed.
//   - The characters ( ) < > ; & | end a word, and are words of their own:
//     each one alone, or one of the operators that redirectionWord gives.
func words(line string) []string {
	var out []string
	for i := 0; ; {
		for i < len(line) && isHistorySpace(line[i]) {
			i++
		}
		if i >= len(line) {
			return out
		}
		end := historyWordEnd(line, i)
		out = append(out, line[i:end])
		i = end
	}
}

// historyOperators are the characters that end a word of a history line,
// and that start an operator of their own. ( and ) end a word too, and are
// always a word of one character.
const historyOperators = "<>;&|"

// isHistorySpace reports whether c parts the words of a history line.
func isHistorySpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n'
}

// historyWordEnd returns the end of the word of a history line that starts
// at i.
func historyWordEnd(s string, i int) int {
	// Digits before < or > are the file descriptor of a redirection, as in
	// 2>&1, and are part of that word.
	j := i
	for j < len(s) && '0' <= s[j] && s[j] <= '9' {
		j++
	}
	if j > i && (byteAt(s, j) != '<' && byteAt(s, j) != '>') {
		return quotedWordEnd(s, j)
	}
	i = j
	switch {
	case i < len(s) && strings.IndexByte(historyOperators, s[i]) >= 0:
		return redirectionWord(s, i)
	case s[i] == '(' || s[i] == ')':
		return i + 1
	}
	return quotedWordEnd(s, i)
}

// redirectionWord returns the end of the operator that starts at i, where
// s[i] is one of historyOperators. The operators of more than one character
// are a character doubled, <<< and <<-, >& and <& with the digits and the -
// after them, &>, and >|. Every other one is the one character, and <( and
// >( start a word with a group in it.
func redirectionWord(s string, i int) int {
	c, next := s[i], byteAt(s, i+1)
	switch {
	case next == c:
		if c == '<' && (byteAt(s, i+2) == '<' || byteAt(s, i+2) == '-') {
			return i + 3
		}
		return i + 2
	case next == '&' && (c == '<' || c == '>'):
		j := i + 2
		for j < len(s) && '0' <= s[j] && s[j] <= '9' {
			j++
		}
		if byteAt(s, j) == '-' {
			j++
		}
		return j
	case c == '&' && next == '>', c == '>' && next == '|':
		return i + 2
	case next == '(' && (c == '<' || c == '>'):
		return quotedWordEnd(s, i)
	}
	return i + 1
}

// quotedWordEnd returns the end of the word of a history line that goes on
// from i, past its quotes, escapes and groups.
func quotedWordEnd(s string, i int) int {
	for i < len(s) {
		c := s[i]
		switch {
		case c == '\\':
			i += 2
		case c == '\'':
			// Nothing is special between single quotes.
			end := strings.IndexByte(s[i+1:], '\'')
			if end < 0 {
				return len(s)
			}
			i += end + 2
		case c == '"' || c == '`':
			// A backslash escapes the next character, and nothing else is
			// special, so $( in double quotes starts no group.
			i = closeQuote(s, i+1, c)
		case strings.IndexByte("$<>@!+*?", c) >= 0 && byteAt(s, i+1) == '(':
			i = closeGroup(s, i+2)
		case isHistorySpace(c) || c == '(' || c == ')' || strings.IndexByte(historyOperators, c) >= 0:
			return i
		default:
			i++
		}
	}
	return len(s)
}

// closeQuote returns the end of a quoted part of a history line that starts
// at i, after its opening quote, or the end of the line when it is not
// closed.
func closeQuote(s string, i int, quote byte) int {
	for i < len(s) {
		switch s[i] {
		case '\\':
			i += 2
			continue
		case quote:
			return i + 1
		}
		i++
	}
	return len(s)
}

// closeGroup returns the end of a group in parentheses of a history line
// that starts at i, after its opening parenthesis, or the end of the line
// when it is not closed. Parentheses nest, a backslash escapes the next
// character, and quotes are not special: readline 8.3 ends $(a ")" b) at
// the first ).
func closeGroup(s string, i int) int {
	depth := 1
	for i < len(s) {
		switch s[i] {
		case '\\':
			i += 2
			continue
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i + 1
			}
		}
		i++
	}
	return len(s)
}

// byteAt returns the byte of s at i, or 0 past its end.
func byteAt(s string, i int) byte {
	if i < len(s) {
		return s[i]
	}
	return 0
}

// previousWords returns the words of the history line back lines before the
// line being edited.
func (l *Line) previousWords(back int) ([]string, bool) {
	pos := l.history.pos - back
	if pos < 0 || pos >= len(l.history.entries) {
		return nil, false
	}
	return words(l.history.entries[pos]), true
}
