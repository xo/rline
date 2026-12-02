// Matching one bracket against its partner.
//
// This is pure text: it takes a line, a cursor and the pairs to consider, and
// answers where the partner is. Both the editor, which moves the cursor to it,
// and the highlighter, which marks it, ask for the same answer, so it lives
// below them rather than inside either.
//
// Ported from isocline/src/highlight.c.

package text

import "strings"

// MaxBraceNesting is how deep matching will go before it gives up.
const MaxBraceNesting = 64

// OpenBrace is a brace that has been opened and not yet closed.
type OpenBrace struct {
	// Closer is the brace that would close this one.
	Closer byte

	// Pos is where the opening brace is.
	Pos int

	// AtCursor says the cursor sits just after the opening brace.
	AtCursor bool
}

// BraceOpener returns the closing brace that c opens, and whether c opens one
// at all. The braces are given in pairs, as in "()[]{}".
func BraceOpener(braces string, c byte) (byte, bool) {
	for b := 0; b+1 < len(braces); b += 2 {
		if c == braces[b] {
			return braces[b+1], true
		}
	}
	return 0, false
}

// IsBraceCloser reports whether c closes a brace.
func IsBraceCloser(braces string, c byte) bool {
	for b := 1; b < len(braces); b += 2 {
		if c == braces[b] {
			return true
		}
	}
	return false
}

// Quoted reports, for each byte of s, whether it is inside quotes, so that a
// brace there does not count (D116). Quotes are found as readline's
// blink-matching-paren finds them, looking back from the end of the line:
// a single or a double quote starts a quoted part, and the same quote ends
// it. The other quote inside a quoted part starts a quoted part of its own
// kind, and a backslash escapes nothing, as in readline 8.3. A quote that is
// one of braces is a brace, and not a quote. Quoted returns nil when s has
// no quote.
func Quoted(s, braces string) []bool {
	if !strings.ContainsAny(s, `'"`) {
		return nil
	}
	q := make([]bool, len(s))
	var delim byte
	for i := len(s) - 1; i >= 0; i-- {
		c := s[i]
		switch {
		case delim != 0 && c == delim:
			delim = 0
		case (c == '\'' || c == '"') && strings.IndexByte(braces, c) < 0:
			delim = c
		default:
			q[i] = delim != 0
		}
	}
	return q
}

// FindMatchingBrace returns the position just after the brace that goes with
// the one at the cursor, or -1 when there is none, and whether the whole line
// is balanced. A brace inside quotes does not count (D116). A closing brace
// goes with the nearest opening brace of its own kind that is still open,
// and braces of other kinds between them do not count, as in readline's
// blink-matching-paren (D117). So in "( [ )" the ")" goes with the "(".
// The C matched the braces of every kind on one stack, and found no match
// there.
func FindMatchingBrace(s string, cursorPos int, braces string) (int, bool) {
	var open [MaxBraceNesting + 1]OpenBrace
	nesting := 0
	match := -1
	balanced := true
	quoted := Quoted(s, braces)
	for i := range len(s) {
		c := s[i]
		if quoted != nil && quoted[i] {
			continue
		}
		if Closer, ok := BraceOpener(braces, c); ok {
			if nesting >= MaxBraceNesting {
				return -1, false
			}
			open[nesting] = OpenBrace{Closer: Closer, Pos: i, AtCursor: i == cursorPos-1}
			nesting++
			continue
		}
		if !IsBraceCloser(braces, c) {
			continue
		}
		j := LastOpen(open[:nesting], c)
		if j < 0 {
			balanced = false
			continue
		}
		o := open[j]
		copy(open[j:], open[j+1:nesting])
		nesting--
		if i == cursorPos-1 {
			match = o.Pos + 1
		} else if o.AtCursor {
			match = i + 1
		}
	}
	if nesting != 0 {
		balanced = false
	}
	return match, balanced
}

// LastOpen returns the index in open of the last brace that closer closes,
// or -1 when none of them is of its kind (D117).
func LastOpen(open []OpenBrace, closer byte) int {
	for j := len(open) - 1; j >= 0; j-- {
		if open[j].Closer == closer {
			return j
		}
	}
	return -1
}
