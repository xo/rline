package text

import (
	"encoding/hex"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/xo/rline/internal/pin"
)

// --------------------------------------------------------------------------
// stringbuf_test.go

const (
	// sbufCorpusPath holds what the C functions in stringbuf.c returned.
	sbufCorpusPath = "testdata/stringbuf.txt"

	// sbufDeltaPath holds the recorded calls whose answer differs because the
	// port measures character width with go-runewidth, because it steps
	// over a grapheme cluster where the C steps over a code point (D158), or
	// because it takes a byte that is not UTF-8 alone (D156).
	sbufDeltaPath = "testdata/stringbuf-delta.txt"

	// sbufProbePath is where tools/build-probe-stringbuf.sh puts the probe.
	sbufProbePath = "../../.build/probe-stringbuf"
)

// tokenClasses is the order that the probe names a character class by.
var tokenClasses = []CharClass{
	charIsLetter, CharIsIDLetter, charIsNonWhite, CharIsNonSeparator, charIsDigit,
}

// TestStringbufPort replays every recorded call to a C function in
// stringbuf.c and checks that the Go port answers the same.
//
// A difference is a failure, with two exceptions. The port does not carry the
// width table of the C code, so anything that adds up column widths differs
// for a string that holds a character the two tables disagree about. And the
// port steps over a grapheme cluster of more than one code point as one
// character, where the C steps over each code point (D158), so any call on a
// string that holds such a cluster can differ. Those calls go to
// testdata/stringbuf-delta.txt instead, and the test checks that the file has
// not changed. So do the calls on a string that holds a byte that is not part
// of a code point of UTF-8, which the port takes as a character of one column
// (D156), where the C takes it with the continuation bytes after it. A call
// that differs for any other reason fails, and so does a width difference in
// a string that holds no such character.
func TestStringbufPort(t *testing.T) {
	if *update {
		regenerateStringbuf(t)
	}
	b, err := os.ReadFile(sbufCorpusPath)
	if err != nil {
		t.Fatalf("reading the corpus: %v (run tools/build-probe-stringbuf.sh, then go test -update)", err)
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	// A floor would let the corpus shrink. These tests are driven by the
	// corpus rather than replaying a script against it, so a line that goes
	// missing is one case fewer checked and nothing else: measured by
	// deleting a line from the middle and watching the suite stay green.
	// The exact count is the smallest thing that notices, and changing it is
	// a deliberate edit beside the corpus it describes.
	if len(lines) != 76164 {
		t.Fatalf("%s holds %d lines, want %d: a corpus that changed size "+
			"was either regenerated on purpose, in which case set this number, "+
			"or lost lines, in which case it now checks less than it says",
			sbufCorpusPath, len(lines), 76164)
	}
	ranges := readWidthRanges(t, widthPath)

	// A string is checked for width divergence once, not once per line.
	diverges := make(map[string]bool, 64)
	divergesIn := func(s []byte) bool {
		key := string(s)
		d, ok := diverges[key]
		if !ok {
			d = widthDiverges(ranges, s)
			diverges[key] = d
		}
		return d
	}

	counts := make(map[string]int, 32)
	var deltas []string
	bad := 0
	for i, line := range lines {
		kind, hard, soft := checkStringbufLine(t, line)
		counts[kind]++
		switch {
		case (hard != "" || soft != "") && kind != "class" && clusterIn(corpusOf(t, line)):
			// A departure from the C (D158): the port steps over the cluster
			// in one step.
			deltas = append(deltas, line)
		case (hard != "" || soft != "") && kind != "class" && !utf8.Valid(corpusOf(t, line)):
			// A departure from the C (D156): a byte that is not part of a
			// code point of UTF-8 is a character of one column, where the C
			// takes it with the continuation bytes after it.
			deltas = append(deltas, line)
		case soft != "" && kind == "rc" && insideRune(corpusOf(t, line), mustInt(t, strings.Fields(line)[5])):
			// The same departure (D156): the column of a position inside a
			// code point counts the bytes of the code point in front of it
			// one column each, as bytes that are not UTF-8. No edit puts the
			// cursor there.
			deltas = append(deltas, line)
		case hard != "":
			bad++
			if bad <= maxReported {
				t.Errorf("%s:%d: %s\n  %s", sbufCorpusPath, i+1, hard, line)
			}
		case soft != "":
			if !divergesIn(corpusOf(t, line)) {
				bad++
				if bad <= maxReported {
					t.Errorf("%s:%d: %s\n  (no character here has a disputed width, so this is a port bug)\n  %s",
						sbufCorpusPath, i+1, soft, line)
				}
				continue
			}
			deltas = append(deltas, line)
		}
	}
	if bad > maxReported {
		t.Errorf("%d differences in total, %d shown", bad, maxReported)
	}
	// Guard the corpus. A probe that stopped emitting a section would
	// otherwise make this test pass while checking nothing.
	for _, kind := range []string{
		"width", "fit", "next", "prev", "esc", "find", "rc", "posrc", "wrc",
		"ins", "del", "swap", "delbefore", "delat", "split", "bnext", "bprev",
		"charat", "fromutf8", "overlap", "istoken", "mtoken", "manytoken",
		"prevchar", "nextchar", "class", "atoz", "atoz2", "atou32",
	} {
		if counts[kind] == 0 {
			t.Errorf("the corpus holds no %s cases", kind)
		}
	}
	if bad > 0 {
		return
	}
	checkStringbufDelta(t, deltas)
	t.Logf("checked %d calls, %d of them differ by width or by cluster alone", len(lines), len(deltas))
}

// checkStringbufDelta compares the calls that differ by width or by cluster
// against the committed record of them.
func checkStringbufDelta(t *testing.T, deltas []string) {
	t.Helper()
	slices.Sort(deltas)
	got := strings.Join(deltas, "\n")
	if got != "" {
		got += "\n"
	}
	if *update {
		if err := os.WriteFile(sbufDeltaPath, []byte(got), 0o644); err != nil {
			t.Fatalf("writing %s: %v", sbufDeltaPath, err)
		}
		t.Logf("wrote %s: %d calls", sbufDeltaPath, len(deltas))
		return
	}
	want, err := os.ReadFile(sbufDeltaPath)
	if err != nil {
		t.Fatalf("reading %s: %v (run go test -update)", sbufDeltaPath, err)
	}
	if got == string(want) {
		return
	}
	a, b := strings.Split(got, "\n"), strings.Split(string(want), "\n")
	for i := range max(len(a), len(b)) {
		x, y := lineAt(a, i), lineAt(b, i)
		if x != y {
			t.Fatalf("the set of calls that differ by width or by cluster changed.\n"+
				"%s line %d\n  now:      %s\n  recorded: %s\n"+
				"If go-runewidth was upgraded, check what moved, then run go test -update.",
				sbufDeltaPath, i+1, x, y)
		}
	}
}

// corpusOf returns the string that a recorded line applies to, which is
// always its second field.
func corpusOf(t *testing.T, line string) []byte {
	t.Helper()
	f := strings.Fields(line)
	if len(f) < 2 {
		return nil
	}
	return mustHex(t, f[1])
}

// cRuneWidth returns the width that the C table gives r.
func cRuneWidth(ranges []widthRange, r rune) int {
	i := sort.Search(len(ranges), func(i int) bool { return ranges[i].Hi >= r })
	if i < len(ranges) && r >= ranges[i].Lo {
		return ranges[i].Width
	}
	return 1
}

// cCharWidth is charWidth, measured with the C table instead of runeWidth.
// It repeats the decoding of utf8CharWidth on purpose, so that the test can
// tell a width difference from a decoding difference.
func cCharWidth(ranges []widthRange, s []byte) int {
	if len(s) == 0 || s[0] < ' ' {
		return 0
	}
	b := s[0]
	switch {
	case b <= 0xC1:
		return 1
	case b <= 0xDF && len(s) >= 2:
		return cRuneWidth(ranges, rune(b&0x1F)<<6|rune(s[1]&0x3F))
	case b <= 0xEF && len(s) >= 3:
		return cRuneWidth(ranges, rune(b&0x0F)<<12|rune(s[1]&0x3F)<<6|rune(s[2]&0x3F))
	case b <= 0xF4 && len(s) >= 4:
		return cRuneWidth(ranges, rune(b&0x07)<<18|rune(s[1]&0x3F)<<12|
			rune(s[2]&0x3F)<<6|rune(s[3]&0x3F))
	}
	return 1
}

// widthDiverges reports whether any character of s is one that the C table
// and go-runewidth measure differently.
func widthDiverges(ranges []widthRange, s []byte) bool {
	for pos := 0; pos < len(s); {
		ofs, w := NextOfs(s, pos)
		if ofs <= 0 {
			return false
		}
		if cCharWidth(ranges, s[pos:pos+ofs]) != w {
			return true
		}
		pos += ofs
	}
	return false
}

// clusterIn reports whether s holds a grapheme cluster of more than one code
// point, which NextOfs steps over as one character and the C steps over one
// code point at a time (D158).
func clusterIn(s []byte) bool {
	for pos := 0; pos < len(s); {
		ofs, _ := NextOfs(s, pos)
		if ofs <= 0 {
			return false
		}
		unit := 1
		for pos+unit < len(s) && IsCont(s[pos+unit]) {
			unit++
		}
		if s[pos] != '\x1B' && ofs > unit {
			return true
		}
		pos += ofs
	}
	return false
}

// checkStringbufLine checks one recorded call. It returns the kind of call, a
// difference that is always a failure, and a difference that a disputed
// character width can explain.
func checkStringbufLine(t *testing.T, line string) (string, string, string) {
	t.Helper()
	f := strings.Fields(line)
	if len(f) == 0 {
		return "", "empty line", ""
	}
	// Every kind but class names its string in field 1.
	//
	// mustHex gives nil for an empty field. That is right for the kinds that
	// build a buffer, because an empty stringbuf holds a null pointer in C.
	// It is wrong for the kinds that call a function on the string itself,
	// because the corpus passes a string literal, which is never null even
	// when it is empty. Those kinds get a slice that is empty and not nil.
	var s []byte
	if f[0] != "class" && len(f) > 1 {
		s = mustHex(t, f[1])
		switch f[0] {
		case "ins", "del", "swap", "delbefore", "delat", "split",
			"bnext", "bprev", "charat", "fromutf8":
		default:
			if s == nil {
				s = []byte{}
			}
		}
	}
	switch f[0] {
	case "width":
		if got, want := StrWidth(s), mustInt(t, f[2]); got != want {
			return f[0], "", fmt.Sprintf("strWidth = %d, want %d", got, want)
		}
	case "fit":
		maxw, wantSkip, wantTake := mustInt(t, f[2]), mustInt(t, f[3]), mustInt(t, f[4])
		if got := SkipUntilFit(s, maxw); got != wantSkip {
			return f[0], "", fmt.Sprintf("skipUntilFit(%d) = %d, want %d", maxw, got, wantSkip)
		}
		if got := TakeWhileFit(s, maxw); got != wantTake {
			return f[0], "", fmt.Sprintf("takeWhileFit(%d) = %d, want %d", maxw, got, wantTake)
		}
	case "next", "prev":
		pos, wantOfs, wantWidth := mustInt(t, f[2]), mustInt(t, f[3]), mustInt(t, f[4])
		gotOfs, gotWidth := NextOfs(s, pos)
		if f[0] == "prev" {
			gotOfs, gotWidth = PrevOfs(s, pos)
		}
		if gotOfs != wantOfs {
			return f[0], fmt.Sprintf("%sOfs(%d) offset = %d, want %d", f[0], pos, gotOfs, wantOfs), ""
		}
		if gotWidth != wantWidth {
			return f[0], "", fmt.Sprintf("%sOfs(%d) width = %d, want %d", f[0], pos, gotWidth, wantWidth)
		}
	case "esc":
		pos, wantOK, wantLen := mustInt(t, f[2]), mustInt(t, f[3]) == 1, mustInt(t, f[4])
		// The C code is handed a negative length when pos runs past the end,
		// and answers no. An empty slice does the same here.
		gotLen, gotOK := skipEsc(s[min(pos, len(s)):])
		if gotOK != wantOK || gotLen != wantLen {
			return f[0], fmt.Sprintf("skipEsc at %d = (%d, %v), want (%d, %v)",
				pos, gotLen, gotOK, wantLen, wantOK), ""
		}
	case "find":
		pos := mustInt(t, f[2])
		for i, c := range []struct {
			name string
			fn   func([]byte, int) int
		}{
			{"findLineStart", FindLineStart}, {"findLineEnd", FindLineEnd},
			{"findWordStart", FindWordStart}, {"findWordEnd", FindWordEnd},
			{"findWSWordStart", FindWSWordStart}, {"findWSWordEnd", FindWSWordEnd},
		} {
			if got, want := c.fn(s, pos), mustInt(t, f[3+i]); got != want {
				return f[0], fmt.Sprintf("%s(%d) = %d, want %d", c.name, pos, got, want), ""
			}
		}
	case "rc":
		termw, promptw, cpromptw := mustInt(t, f[2]), mustInt(t, f[3]), mustInt(t, f[4])
		pos, wantRows := mustInt(t, f[5]), mustInt(t, f[6])
		gotRows, got := RowColAtPos(s, termw, promptw, cpromptw, pos)
		return f[0], "", diffRowCol(t, fmt.Sprintf("rowColAtPos(%d,%d,%d,%d)", termw, promptw, cpromptw, pos),
			gotRows, got, wantRows, f[7:])
	case "posrc":
		termw, promptw, cpromptw := mustInt(t, f[2]), mustInt(t, f[3]), mustInt(t, f[4])
		row, col, want := mustInt(t, f[5]), mustInt(t, f[6]), mustInt(t, f[7])
		if got := PosAtRowCol(s, termw, promptw, cpromptw, row, col); got != want {
			return f[0], "", fmt.Sprintf("posAtRowCol(%d,%d,%d,%d,%d) = %d, want %d",
				termw, promptw, cpromptw, row, col, got, want)
		}
	case "wrc":
		termw, newtermw := mustInt(t, f[2]), mustInt(t, f[3])
		promptw, cpromptw := mustInt(t, f[4]), mustInt(t, f[5])
		pos, wantRows := mustInt(t, f[6]), mustInt(t, f[7])
		gotRows, got := WrappedRowColAtPos(s, termw, newtermw, promptw, cpromptw, pos)
		return f[0], "", diffRowCol(t, fmt.Sprintf("wrappedRowColAtPos(%d,%d,%d,%d,%d)",
			termw, newtermw, promptw, cpromptw, pos), gotRows, got, wantRows, f[8:])
	case "ins":
		ins, pos := mustStr(t, f[2]), mustInt(t, f[3])
		wantPos, wantBuf := mustInt(t, f[4]), f[5]
		b := &Buffer{buf: append([]byte(nil), s...)}
		if got := b.InsertAt(ins, pos); got != wantPos {
			return f[0], fmt.Sprintf("insertAt(%q, %d) = %d, want %d", ins, pos, got, wantPos), ""
		}
		return f[0], diffBuf(b, wantBuf, fmt.Sprintf("insertAt(%q, %d)", ins, pos)), ""
	case "del":
		pos, count, wantBuf := mustInt(t, f[2]), mustInt(t, f[3]), f[4]
		b := &Buffer{buf: append([]byte(nil), s...)}
		b.DeleteAt(pos, count)
		return f[0], diffBuf(b, wantBuf, fmt.Sprintf("deleteAt(%d, %d)", pos, count)), ""
	case "swap", "delbefore":
		pos, wantPos, wantBuf := mustInt(t, f[2]), mustInt(t, f[3]), f[4]
		b := &Buffer{buf: append([]byte(nil), s...)}
		var got int
		if f[0] == "delbefore" {
			got = b.DeleteCharBefore(pos)
		} else {
			got = b.SwapChar(pos)
		}
		if got != wantPos {
			return f[0], fmt.Sprintf("%s(%d) = %d, want %d", f[0], pos, got, wantPos), ""
		}
		return f[0], diffBuf(b, wantBuf, fmt.Sprintf("%s(%d)", f[0], pos)), ""
	case "delat":
		pos, wantBuf := mustInt(t, f[2]), f[3]
		b := &Buffer{buf: append([]byte(nil), s...)}
		b.DeleteCharAt(pos)
		return f[0], diffBuf(b, wantBuf, fmt.Sprintf("deleteCharAt(%d)", pos)), ""
	case "split":
		pos, wantLeft, wantRight := mustInt(t, f[2]), f[3], f[4]
		b := &Buffer{buf: append([]byte(nil), s...)}
		rest := b.SplitAt(pos)
		if d := diffBuf(b, wantLeft, fmt.Sprintf("splitAt(%d) left", pos)); d != "" {
			return f[0], d, ""
		}
		if rest == nil {
			if wantRight != "!" {
				return f[0], fmt.Sprintf("splitAt(%d) right = nil, want %s", pos, wantRight), ""
			}
			return f[0], "", ""
		}
		return f[0], diffBuf(rest, wantRight, fmt.Sprintf("splitAt(%d) right", pos)), ""
	case "bnext", "bprev":
		pos, wantPos, wantWidth := mustInt(t, f[2]), mustInt(t, f[3]), mustInt(t, f[4])
		b := &Buffer{buf: s}
		gotPos, gotWidth := b.Next(pos)
		if f[0] == "bprev" {
			gotPos, gotWidth = b.Prev(pos)
		}
		if gotPos != wantPos {
			return f[0], fmt.Sprintf("%s(%d) = %d, want %d", f[0], pos, gotPos, wantPos), ""
		}
		// The C code leaves the width at zero when it returns -1, because it
		// never calls the width function on that path.
		if wantPos >= 0 && gotWidth != wantWidth {
			return f[0], "", fmt.Sprintf("%s(%d) width = %d, want %d", f[0], pos, gotWidth, wantWidth)
		}
	case "charat":
		pos := mustInt(t, f[2])
		b := &Buffer{buf: s}
		if got, want := b.CharAt(pos), mustHex(t, f[3])[0]; got != want {
			return f[0], fmt.Sprintf("charAt(%d) = %02x, want %02x", pos, got, want), ""
		}
	case "fromutf8":
		b := &Buffer{buf: s}
		got := b.DecodeFromLocale()
		want := f[2]
		if got == nil {
			if want != "!" {
				return f[0], fmt.Sprintf("decodeFromLocale = nil, want %s", want), ""
			}
			return f[0], "", ""
		}
		if h := hexOrDash(got); h != want {
			return f[0], fmt.Sprintf("decodeFromLocale = %s, want %s", h, want), ""
		}
	case "overlap":
		a, p, want := mustStr(t, f[1]), mustStr(t, f[2]), mustInt(t, f[3])
		if got := CountEndOverlap(a, p); got != want {
			return f[0], fmt.Sprintf("countEndOverlap(%q, %q) = %d, want %d", a, p, got, want), ""
		}
	case "istoken":
		pos, class, want := mustInt(t, f[2]), mustInt(t, f[3]), mustInt(t, f[4])
		if got := isToken(s, pos, tokenClasses[class]); got != want {
			return f[0], fmt.Sprintf("isToken(%d, class %d) = %d, want %d", pos, class, got, want), ""
		}
	case "mtoken":
		token, pos := mustStr(t, f[2]), mustInt(t, f[3])
		class, want := mustInt(t, f[4]), mustInt(t, f[5])
		if got := matchToken(s, pos, tokenClasses[class], token); got != want {
			return f[0], fmt.Sprintf("matchToken(%d, class %d, %q) = %d, want %d",
				pos, class, token, got, want), ""
		}
	case "manytoken":
		pos, class, want := mustInt(t, f[2]), mustInt(t, f[3]), mustInt(t, f[4])
		if got := matchAnyToken(s, pos, tokenClasses[class], probeTokens); got != want {
			return f[0], fmt.Sprintf("matchAnyToken(%d, class %d) = %d, want %d",
				pos, class, got, want), ""
		}
	case "prevchar", "nextchar":
		pos, want := mustInt(t, f[2]), mustInt(t, f[3])
		got := prevChar(s, pos)
		if f[0] == "nextchar" {
			got = nextChar(s, pos)
		}
		if got != want {
			return f[0], fmt.Sprintf("%s(%d) = %d, want %d", f[0], pos, got, want), ""
		}
	case "class":
		return f[0], checkClassLine(t, f), ""
	case "atoz":
		in, wantOK, wantVal := mustStr(t, f[1]), mustInt(t, f[2]) == 1, mustInt(t, f[3])
		got, ok := Atoz(in)
		if ok != wantOK || (ok && got != wantVal) {
			return f[0], fmt.Sprintf("atoz(%q) = (%d, %v), want (%d, %v)", in, got, ok, wantVal, wantOK), ""
		}
	case "atoz2":
		in, wantOK := mustStr(t, f[1]), mustInt(t, f[2]) == 1
		wantA, wantB := mustInt(t, f[3]), mustInt(t, f[4])
		a, b, n := atoz2(in)
		if (n == 2) != wantOK {
			return f[0], fmt.Sprintf("atoz2(%q) read %d numbers, want ok %v", in, n, wantOK), ""
		}
		if n >= 1 && a != wantA {
			return f[0], fmt.Sprintf("atoz2(%q) first = %d, want %d", in, a, wantA), ""
		}
		if n == 2 && b != wantB {
			return f[0], fmt.Sprintf("atoz2(%q) second = %d, want %d", in, b, wantB), ""
		}
	case "atou32":
		in, wantOK := mustStr(t, f[1]), mustInt(t, f[2]) == 1
		got, ok := atou32(in)
		if ok != wantOK {
			return f[0], fmt.Sprintf("atou32(%q) ok = %v, want %v", in, ok, wantOK), ""
		}
		if ok && fmt.Sprint(got) != f[3] {
			return f[0], fmt.Sprintf("atou32(%q) = %d, want %s", in, got, f[3]), ""
		}
	default:
		return f[0], "unknown kind of call", ""
	}
	return f[0], "", ""
}

// probeTokens is the token list that the probe passes to ic_match_any_token.
var probeTokens = []string{"fun", "function", "foo", "a", "12", "日"}

// checkClassLine checks one recorded call to the character class functions.
func checkClassLine(t *testing.T, f []string) string {
	t.Helper()
	c, n := mustHex(t, f[1])[0], mustInt(t, f[2])
	s := []byte{c, 'x'}[:n]
	for i, class := range []struct {
		name string
		fn   CharClass
	}{
		{"charIsWhite", charIsWhite}, {"charIsNonWhite", charIsNonWhite},
		{"charIsSeparator", charIsSeparator}, {"charIsNonSeparator", CharIsNonSeparator},
		{"charIsDigit", charIsDigit}, {"charIsHexDigit", charIsHexDigit},
		{"charIsLetter", charIsLetter}, {"charIsIDLetter", CharIsIDLetter},
		{"charIsFileNameLetter", CharIsFileNameLetter},
	} {
		if got, want := class.fn(s), mustInt(t, f[3+i]) == 1; got != want {
			return fmt.Sprintf("%s(%02x, len %d) = %v, want %v", class.name, c, n, got, want)
		}
	}
	return ""
}

// diffRowCol compares a row and column result against the recorded fields.
func diffRowCol(t *testing.T, call string, gotRows int, got RowCol, wantRows int, f []string) string {
	t.Helper()
	want := RowCol{
		Row:        mustInt(t, f[0]),
		Col:        mustInt(t, f[1]),
		RowStart:   mustInt(t, f[2]),
		RowLen:     mustInt(t, f[3]),
		FirstOnRow: mustInt(t, f[4]) == 1,
		LastOnRow:  mustInt(t, f[5]) == 1,
	}
	if gotRows != wantRows || got != want {
		return fmt.Sprintf("%s = %d rows %+v, want %d rows %+v", call, gotRows, got, wantRows, want)
	}
	return ""
}

// diffBuf compares a buffer against a recorded hex field.
func diffBuf(b *Buffer, want, call string) string {
	if got := hexOrDash(b.Bytes()); got != want {
		return fmt.Sprintf("%s left the buffer %s, want %s", call, got, want)
	}
	return ""
}

// hexOrDash renders bytes the way the probe does, with "-" for empty.
func hexOrDash(b []byte) string {
	if len(b) == 0 {
		return "-"
	}
	return hex.EncodeToString(b)
}

// regenerateStringbuf runs the C probe and writes the corpus.
func regenerateStringbuf(t *testing.T) {
	t.Helper()
	if _, err := os.Stat(sbufProbePath); err != nil {
		t.Fatalf("no probe at %s: run tools/build-probe-stringbuf.sh", sbufProbePath)
	}
	if err := pin.Check(sbufProbePath); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(sbufProbePath).Output()
	if err != nil {
		t.Fatalf("running the probe: %v", err)
	}
	if err := os.WriteFile(sbufCorpusPath, out, 0o644); err != nil {
		t.Fatalf("writing %s: %v", sbufCorpusPath, err)
	}
	t.Logf("wrote %s: %d bytes", sbufCorpusPath, len(out))
}

// --------------------------------------------------------------------------
// buffer_test.go

// TestBufferEdits checks the edit operations that the corpus does not reach,
// because the C probe builds every buffer the same way and then makes one
// call. These build a buffer up and take it apart again.
func TestBufferEdits(t *testing.T) {
	t.Parallel()
	var b Buffer
	if got := b.Length(); got != 0 {
		t.Fatalf("the zero value has length %d, want 0", got)
	}
	if got := b.AppendString("hello"); got != 5 {
		t.Errorf("appendString gave %d, want 5", got)
	}
	if got := b.AppendByte(' '); got != 6 {
		t.Errorf("appendByte gave %d, want 6", got)
	}
	if got := b.Appendf("%s %d", "world", 42); got != 14 {
		t.Errorf("appendf gave %d, want 14", got)
	}
	if got, want := b.String(), "hello world 42"; got != want {
		t.Fatalf("the buffer holds %q, want %q", got, want)
	}
	if got := b.InsertAt("big ", 6); got != 10 {
		t.Errorf("insertAt gave %d, want 10", got)
	}
	if got, want := b.String(), "hello big world 42"; got != want {
		t.Fatalf("after insertAt the buffer holds %q, want %q", got, want)
	}
	b.DeleteFromTo(6, 10)
	if got, want := b.String(), "hello world 42"; got != want {
		t.Fatalf("after deleteFromTo the buffer holds %q, want %q", got, want)
	}
	b.DeleteFrom(11)
	if got, want := b.String(), "hello world"; got != want {
		t.Fatalf("after deleteFrom the buffer holds %q, want %q", got, want)
	}
	rest := b.SplitAt(5)
	if got, want := b.String(), "hello"; got != want {
		t.Errorf("after splitAt the left side holds %q, want %q", got, want)
	}
	if got, want := rest.String(), " world"; got != want {
		t.Errorf("after splitAt the right side holds %q, want %q", got, want)
	}
	b.Replace("done")
	if got, want := b.String(), "done"; got != want {
		t.Fatalf("after replace the buffer holds %q, want %q", got, want)
	}
	if got, want := b.CharAt(0), byte('d'); got != want {
		t.Errorf("charAt(0) = %q, want %q", got, want)
	}
	if got, want := b.CharAt(4), byte(0); got != want {
		t.Errorf("charAt at the end = %d, want %d", got, want)
	}
	b.Clear()
	if got := b.Length(); got != 0 {
		t.Errorf("after clear the buffer has length %d, want 0", got)
	}
}

// TestBufferInsertStopsAtZero checks that an insert stops at a zero byte, the
// way the C code does when it measures the string it was handed. Everything
// else counts on a buffer never holding one.
func TestBufferInsertStopsAtZero(t *testing.T) {
	t.Parallel()
	var b Buffer
	if got := b.InsertAt("ab\x00cd", 0); got != 2 {
		t.Errorf("insertAt gave %d, want 2", got)
	}
	if got, want := b.String(), "ab"; got != want {
		t.Errorf("the buffer holds %q, want %q", got, want)
	}
	if got := b.InsertByteAt(0, 1); got != 1 {
		t.Errorf("insertByteAt of a zero byte gave %d, want 1", got)
	}
	if got, want := b.String(), "ab"; got != want {
		t.Errorf("a zero byte changed the buffer to %q, want %q", got, want)
	}
}

// TestBufferRunesAndCharacters checks the operations that move by character
// over text that is not ASCII.
func TestBufferRunesAndCharacters(t *testing.T) {
	t.Parallel()
	var b Buffer
	pos := b.InsertRuneAt('日', 0)
	if got, want := pos, 3; got != want {
		t.Errorf("insertRuneAt gave %d, want %d", got, want)
	}
	if got, want := b.InsertRuneAt('a', pos), 4; got != want {
		t.Errorf("insertRuneAt gave %d, want %d", got, want)
	}
	if got, want := b.String(), "日a"; got != want {
		t.Fatalf("the buffer holds %q, want %q", got, want)
	}
	if got, width := b.Next(0); got != 3 || width != 2 {
		t.Errorf("next(0) = (%d, %d), want (3, 2)", got, width)
	}
	if got, width := b.Prev(3); got != 0 || width != 2 {
		t.Errorf("prev(3) = (%d, %d), want (0, 2)", got, width)
	}
	if got, _ := b.Prev(0); got != -1 {
		t.Errorf("prev(0) = %d, want -1", got)
	}
	if got := b.SwapChar(3); got != 0 {
		t.Errorf("swapChar(3) = %d, want 0", got)
	}
	if got, want := b.String(), "a日"; got != want {
		t.Errorf("after swapChar the buffer holds %q, want %q", got, want)
	}
	b.DeleteCharAt(1)
	if got, want := b.String(), "a"; got != want {
		t.Errorf("after deleteCharAt the buffer holds %q, want %q", got, want)
	}
	if got := b.DeleteCharBefore(1); got != 0 {
		t.Errorf("deleteCharBefore(1) = %d, want 0", got)
	}
	if got := b.Length(); got != 0 {
		t.Errorf("the buffer has length %d, want 0", got)
	}
}

// TestBufferDecodeFromLocale checks what survives for a terminal that does not
// read UTF-8.
func TestBufferDecodeFromLocale(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"empty gives nothing at all", "", ""},
		{"ascii survives", "abc", "abc"},
		{"an escape sequence is dropped", "a\x1b[31mb", "ab"},
		{"a character outside ascii is dropped", "a日b", "ab"},
		{"a raw byte comes back", "a" + string(AppendRune(nil, RawRune(0xFF))) + "b", "a\xffb"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			b := Buffer{}
			b.AppendString(test.in)
			got := b.DecodeFromLocale()
			if test.in == "" {
				if got != nil {
					t.Errorf("decodeFromLocale = %q, want nothing at all", got)
				}
				return
			}
			if string(got) != test.want {
				t.Errorf("decodeFromLocale = %q, want %q", got, test.want)
			}
		})
	}
}

// TestBufferForwardsToTheFunctions checks that each buffer method reaches the
// function it is named after. A method wired to the wrong one would still
// return a plausible number, and the corpus calls the functions rather than
// the methods, so nothing else catches it.
func TestBufferForwardsToTheFunctions(t *testing.T) {
	t.Parallel()
	const text = "one two\nthree four\nfive"
	var b Buffer
	b.AppendString(text)
	s := []byte(text)

	finders := []struct {
		name   string
		method func(int) int
		fn     func([]byte, int) int
	}{
		{"findLineStart", b.FindLineStart, FindLineStart},
		{"findLineEnd", b.FindLineEnd, FindLineEnd},
		{"findWordStart", b.FindWordStart, FindWordStart},
		{"findWordEnd", b.FindWordEnd, FindWordEnd},
		{"findWSWordStart", b.FindWSWordStart, FindWSWordStart},
		{"findWSWordEnd", b.FindWSWordEnd, FindWSWordEnd},
	}
	for _, f := range finders {
		for pos := range len(s) + 1 {
			if got, want := f.method(pos), f.fn(s, pos); got != want {
				t.Errorf("%s(%d) = %d, but the function gives %d", f.name, pos, got, want)
			}
		}
	}

	const termw, promptw, contw, newtermw = 10, 3, 2, 6
	for pos := range len(s) + 1 {
		gotRows, gotRC := b.RowColAtPos(termw, promptw, contw, pos)
		wantRows, wantRC := RowColAtPos(s, termw, promptw, contw, pos)
		if gotRows != wantRows || gotRC != wantRC {
			t.Errorf("rowColAtPos(%d) = %d %+v, but the function gives %d %+v",
				pos, gotRows, gotRC, wantRows, wantRC)
		}
		gotRows, gotRC = b.WrappedRowColAtPos(termw, newtermw, promptw, contw, pos)
		wantRows, wantRC = WrappedRowColAtPos(s, termw, newtermw, promptw, contw, pos)
		if gotRows != wantRows || gotRC != wantRC {
			t.Errorf("wrappedRowColAtPos(%d) = %d %+v, but the function gives %d %+v",
				pos, gotRows, gotRC, wantRows, wantRC)
		}
	}
	for row := range 4 {
		for col := range 8 {
			got := b.PosAtRowCol(termw, promptw, contw, row, col)
			want := PosAtRowCol(s, termw, promptw, contw, row, col)
			if got != want {
				t.Errorf("posAtRowCol(%d, %d) = %d, but the function gives %d", row, col, got, want)
			}
		}
	}

	var rows []string
	count := b.ForEachRow(termw, promptw, contw, func(s []byte, _, rowStart, rowLen, _ int, _ bool) bool {
		rows = append(rows, string(s[rowStart:rowStart+rowLen]))
		return false
	})
	if count != len(rows) {
		t.Errorf("forEachRow counted %d rows but called back %d times", count, len(rows))
	}
	// Every byte of the text, apart from the newlines that end a row, has to
	// appear in exactly one row.
	if got, want := strings.Join(rows, ""), strings.ReplaceAll(text, "\n", ""); got != want {
		t.Errorf("the rows join to %q, want %q", got, want)
	}
}

// TestBufferBytesAlias records that bytes returns the buffer itself, not a
// copy, so a later edit is visible through it.
func TestBufferBytesAlias(t *testing.T) {
	t.Parallel()
	var b Buffer
	b.AppendString("abc")
	got := b.Bytes()
	got[0] = 'x'
	if b.String() != "xbc" {
		t.Errorf("the buffer holds %q, want it to share storage with bytes", b.String())
	}
}

// --------------------------------------------------------------------------
// width_test.go

// widthRange is one run of code points that share a column width.
type widthRange struct {
	// Lo and Hi are the first and last code point of the run.
	Lo rune
	Hi rune

	// Width is what the C code returns for every code point in the run. It is
	// -1 for a character that a terminal cannot print.
	Width int
}

// TestWidthDelta records where go-runewidth disagrees with the wcwidth table
// that isocline carries.
//
// The test does not demand agreement, because the port uses go-runewidth on
// purpose and go-runewidth follows a newer version of Unicode. It demands that
// the disagreement stay the one that is written down. An upgrade of
// go-runewidth then shows up as a change to a committed file, rather than as a
// silent shift in where the cursor lands.
func TestWidthDelta(t *testing.T) {
	cRanges := readWidthRanges(t, widthPath)
	// An exact count rather than a floor. The ranges cover every code point
	// between them, so one going missing from the middle leaves the table
	// still covering the whole space and still ending at 10ffff, with one
	// stretch answering whatever its neighbour answers: measured by deleting
	// a line and watching the suite stay green. Changing this number is a
	// deliberate edit beside the corpus it describes.
	if len(cRanges) != 805 {
		t.Fatalf("%s holds %d ranges, want 805: a corpus that changed size was "+
			"either regenerated on purpose, in which case set this number, or "+
			"lost lines, in which case it now checks less than it says",
			widthPath, len(cRanges))
	}
	if got := cRanges[len(cRanges)-1].Hi; got != 0x10FFFF {
		t.Fatalf("%s stops at %06x, want 10ffff", widthPath, got)
	}
	var (
		sb      strings.Builder
		open    bool
		lo      rune
		cw, gw  int
		differs int
	)
	flush := func(hi rune) {
		if open {
			fmt.Fprintf(&sb, "delta %06x %06x c=%d go=%d\n", lo, hi, cw, gw)
			open = false
		}
	}
	for _, r := range cRanges {
		for u := r.Lo; u <= r.Hi; u++ {
			g := runeWidth(u)
			if g == r.Width {
				flush(u - 1)
				continue
			}
			differs++
			if open && cw == r.Width && gw == g {
				continue
			}
			flush(u - 1)
			open, lo, cw, gw = true, u, r.Width, g
		}
	}
	flush(0x10FFFF)
	got := sb.String()

	if *update {
		if err := os.WriteFile(deltaPath, []byte(got), 0o644); err != nil {
			t.Fatalf("writing %s: %v", deltaPath, err)
		}
		t.Logf("wrote %s: %d code points differ", deltaPath, differs)
		return
	}
	want, err := os.ReadFile(deltaPath)
	if err != nil {
		t.Fatalf("reading %s: %v (run go test -update)", deltaPath, err)
	}
	if got == string(want) {
		t.Logf("%d code points differ, in %d ranges", differs, strings.Count(got, "\n"))
		return
	}
	a, b := strings.Split(got, "\n"), strings.Split(string(want), "\n")
	for i := range max(len(a), len(b)) {
		x, y := lineAt(a, i), lineAt(b, i)
		if x != y {
			t.Fatalf("the difference against go-runewidth changed.\n"+
				"%s line %d\n  now:      %s\n  recorded: %s\n"+
				"If go-runewidth was upgraded, check what moved, then run go test -update.",
				deltaPath, i+1, x, y)
		}
	}
}

// TestWidthIsSane checks the few widths that no Unicode version changes.
func TestWidthIsSane(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		r    rune
		want int
	}{
		{"space", ' ', 1},
		{"letter", 'A', 1},
		{"combining acute", 0x0301, 0},
		{"zero width space", 0x200B, 0},
		{"han", '日', 2},
		{"hangul", '한', 2},
		{"fullwidth A", 0xFF21, 2},
		{"halfwidth katakana", 0xFF66, 1},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			if got := runeWidth(test.r); got != test.want {
				t.Errorf("runeWidth(%#x) = %d, want %d", test.r, got, test.want)
			}
		})
	}
}

// readWidthRanges reads the ranges that the C probe printed.
func readWidthRanges(t *testing.T, path string) []widthRange {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v (run tools/build-probe.sh, then go test -update)", path, err)
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	out := make([]widthRange, 0, len(lines))
	for i, line := range lines {
		f := strings.Fields(line)
		if len(f) != 4 || f[0] != "width" {
			t.Fatalf("%s:%d: cannot read %q", path, i+1, line)
		}
		lo, err := strconv.ParseUint(f[1], 16, 32)
		if err != nil {
			t.Fatalf("%s:%d: %v", path, i+1, err)
		}
		hi, err := strconv.ParseUint(f[2], 16, 32)
		if err != nil {
			t.Fatalf("%s:%d: %v", path, i+1, err)
		}
		w, err := strconv.Atoi(f[3])
		if err != nil {
			t.Fatalf("%s:%d: %v", path, i+1, err)
		}
		out = append(out, widthRange{Lo: rune(lo), Hi: rune(hi), Width: w})
	}
	return out
}

// lineAt returns the line at index i, or a marker when the text ended.
func lineAt(lines []string, i int) string {
	if i >= len(lines) {
		return "<end of text>"
	}
	return lines[i]
}

// TestSingleByteEncoding checks that SingleByte reads each byte as one
// character, also two bytes that form a character of UTF-8, and that
// OctalMeta gives a byte above 0x7f four columns (D111, D112).
func TestSingleByteEncoding(t *testing.T) {
	t.Parallel()
	s := []byte("a\xc3\xa9x\xe9\x1b[31m\x01")
	for _, test := range []struct {
		name      string
		enc       Encoding
		next      []int // the length of each character from the start
		width     int
		prevOfLen int // the length of the character before the C3 A9 end
	}{
		// A lone E9 is one character of one column in
		// UTF-8, as the C measures it, and of four in octal.
		{"UTF-8", UTF8, []int{1, 2, 1, 1, 5, 1}, 4, 2},
		{"single byte", SingleByte, []int{1, 1, 1, 1, 1, 5, 1}, 5, 1},
		{"single byte in octal", SingleByte | OctalMeta, []int{1, 1, 1, 1, 1, 5, 1}, 14, 1},
		{"UTF-8 in octal", UTF8 | OctalMeta, []int{1, 2, 1, 1, 5, 1}, 7, 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			var got []int
			for pos := 0; pos < len(s); {
				n, _ := test.enc.NextOfs(s, pos)
				if n <= 0 {
					break
				}
				got = append(got, n)
				pos += n
			}
			if !slices.Equal(got, test.next) {
				t.Errorf("the characters are %v bytes long, want %v", got, test.next)
			}
			if w := test.enc.StrWidth(s); w != test.width {
				t.Errorf("the width is %d, want %d", w, test.width)
			}
			if n, _ := test.enc.PrevOfs(s, 3); n != test.prevOfLen {
				t.Errorf("the character before position 3 is %d bytes long, want %d", n, test.prevOfLen)
			}
			var b Buffer
			b.SetEncoding(test.enc)
			b.Replace(string(s[:3]))
			if pos := b.DeleteCharBefore(3); pos != 3-test.prevOfLen {
				t.Errorf("a backspace at the end leaves the cursor at %d, want %d", pos, 3-test.prevOfLen)
			}
		})
	}
}

// TestStepsAgreeWithTheWidth holds that the columns of a line add up the
// same way whichever way the cursor walks it, over text with combining
// marks, joiners and wide characters. The redraw puts the cursor at the
// width of the text before it, and a move by one character changes that by
// the width of the character, so the three have to agree, or the cursor and
// the text are drawn in different columns:
//
//   - stepping forward with NextOfs and back with PrevOfs stops at the same
//     places;
//   - the widths of the steps, either way, add up to StrWidth;
//   - StrWidth of the text up to each stop is the sum of the steps to it.
func TestStepsAgreeWithTheWidth(t *testing.T) {
	t.Parallel()
	// The pieces are written as code points, so that a joiner or a mark,
	// which shows as nothing, can be read.
	cp := func(cs ...rune) string { return string(cs) }
	pieces := []string{
		"a", " ", cp(0xe9), cp('e', 0x301), cp(0x301), cp(0x200d), cp(0x200b), cp(0x65e5), cp(0xd55c),
		cp(0x1f468, 0x200d, 0x1f469, 0x200d, 0x1f467), cp(0x1f1ef, 0x1f1f5), cp(0x2764, 0xfe0f),
		"\t", "\x01", cp(0xff71), cp(0xff21), "\xe9",
	}
	for seed := range uint64(500) {
		r := rand.New(rand.NewPCG(seed, 14))
		var sb strings.Builder
		for range r.IntN(12) {
			sb.WriteString(pieces[r.IntN(len(pieces))])
		}
		s := []byte(sb.String())
		for _, enc := range []Encoding{UTF8, UTF8 | SumCodePoints, SingleByte} {
			var forward []int
			width := 0
			for pos := 0; pos < len(s); {
				ofs, w := enc.NextOfs(s, pos)
				if ofs <= 0 {
					t.Fatalf("%q in %v: NextOfs stopped at %d", s, enc, pos)
				}
				width += w
				pos += ofs
				forward = append(forward, pos)
				if got := enc.StrWidth(s[:pos]); got != width {
					t.Errorf("%q in %v: the steps to %d are %d columns, and StrWidth says %d", s, enc, pos, width, got)
				}
			}
			if got := enc.StrWidth(s); got != width {
				t.Errorf("%q in %v: the steps forward are %d columns, and StrWidth says %d", s, enc, width, got)
			}
			var backward []int
			width = 0
			for pos := len(s); pos > 0; {
				backward = append(backward, pos)
				ofs, w := enc.PrevOfs(s, pos)
				if ofs <= 0 {
					t.Fatalf("%q in %v: PrevOfs stopped at %d", s, enc, pos)
				}
				width += w
				pos -= ofs
			}
			slices.Reverse(backward)
			if !slices.Equal(forward, backward) {
				t.Errorf("%q in %v: forward stops at %v, and back at %v", s, enc, forward, backward)
			}
			if got := enc.StrWidth(s); got != width {
				t.Errorf("%q in %v: the steps back are %d columns, and StrWidth says %d", s, enc, width, got)
			}
		}
	}
}

// TestAClusterIsOneCharacter checks that NextOfs and PrevOfs step over a
// grapheme cluster as one character, with the width of a terminal that
// measures clusters, or with the width that bash 5.3 counts when the code
// points are summed (D158). The widths are those of WezTerm and of bash in
// "Widths measured on 2026-12-04" in docs/PORT.md, which agree with
// go-runewidth's StringWidth and with glibc's wcswidth. The jamo VT sample
// is 2 columns in StringWidth and 0 in glibc. Each sample is put between a
// and b.
func TestAClusterIsOneCharacter(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name              string
		text              string
		byCluster, summed int
	}{
		{"jamo LVT", "\u1100\u1161\u11a8", 2, 2},
		{"jamo VT", "\u1161\u11a8", 2, 0},
		{"tag flag", "\U0001f3f4\U000e0067\U000e0062\U000e0065\U000e006e\U000e0067\U000e007f", 2, 2},
		{"RI flag", "\U0001f1ef\U0001f1f5", 2, 2},
		{"ZWJ family", "\U0001f468\u200d\U0001f469\u200d\U0001f467", 2, 6},
		{"skin tone", "\U0001f44d\U0001f3fd", 2, 4},
		{"VS16", "\u2764\ufe0f", 1, 1},
		{"combining", "e\u0301", 1, 1},
		{"wide", "\u6f22", 2, 2},
	} {
		s := []byte("a" + tc.text + "b")
		n := len(tc.text)
		for _, enc := range []Encoding{UTF8, UTF8 | SumCodePoints} {
			want := tc.byCluster
			if enc&SumCodePoints != 0 {
				want = tc.summed
			}
			if got := enc.StrWidth(s); got != 2+want {
				t.Errorf("%s in %v: StrWidth = %d, want %d", tc.name, enc, got, 2+want)
			}
			if ofs, w := enc.NextOfs(s, 1); ofs != n || w != want {
				t.Errorf("%s in %v: NextOfs after a = %d bytes of width %d, want %d of width %d", tc.name, enc, ofs, w, n, want)
			}
			if ofs, w := enc.PrevOfs(s, 1+n); ofs != n || w != want {
				t.Errorf("%s in %v: PrevOfs before b = %d bytes of width %d, want %d of width %d", tc.name, enc, ofs, w, n, want)
			}
		}
	}
}

// TestAClusterKeepsTheOldCharacters checks the three rules that keep a
// character what it was before clusters (D158). A byte that is not UTF-8 is
// a character of one column, and a mark after it is a character of its
// own. An ASCII byte ends a cluster, so a carriage return and a newline are
// two characters, as readline counts them. An escape sequence is one
// character of no column, and a mark after it is one of its own.
func TestAClusterKeepsTheOldCharacters(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		s    string
		// steps is the length and the width of each character from the
		// start. A width below 0 is not checked.
		steps [][2]int
	}{
		{"a byte that is not UTF-8", "a\xe9\u0301b", [][2]int{{1, 1}, {1, 1}, {2, 0}, {1, 1}}},
		{"a byte that is not UTF-8 after a letter", "e\xe9b", [][2]int{{1, 1}, {1, 1}, {1, 1}}},
		{"a byte that is not UTF-8 after a mark", "e\u0301\xe9b", [][2]int{{3, 1}, {1, 1}, {1, 1}}},
		{"two bytes that are not UTF-8 after a letter", "\u00e9\xe9\xe9", [][2]int{{2, 1}, {1, 1}, {1, 1}}},
		// UAX #29 puts the digit in the cluster of U+0600, a prepended
		// mark. An ASCII byte ends a cluster in rline.
		{"an ASCII byte after a prepended mark", "\u0600\u06001", [][2]int{{4, -1}, {1, 1}}},
		{"a carriage return and a newline", "a\r\nb", [][2]int{{1, 1}, {1, 0}, {1, 0}, {1, 1}}},
		{"an escape sequence", "\x1b[31m\u0301x", [][2]int{{5, 0}, {2, 0}, {1, 1}}},
	} {
		s := []byte(tc.s)
		for _, enc := range []Encoding{UTF8, UTF8 | SumCodePoints} {
			pos := 0
			for i, want := range tc.steps {
				ofs, w := enc.NextOfs(s, pos)
				if want[1] < 0 {
					// The width of the character is not what this checks.
					w = want[1]
				}
				if ofs != want[0] || w != want[1] {
					t.Errorf("%s in %v: character %d at %d is %d bytes of width %d, want %d of width %d",
						tc.name, enc, i, pos, ofs, w, want[0], want[1])
					break
				}
				pos += ofs
			}
		}
	}
}

// TestABrokenCharacterIsOneColumnEachByte checks that a byte that is not
// part of a code point of UTF-8 is a character of one column, in both
// directions (D156, backlog item 178). bash 5.3.20 gave each such byte one
// column on 2026-12-04, and C-f stepped over one byte: the surrogate half
// ED A0 80, the lone continuation byte 80, the lead byte E2 before ASCII,
// and E6 97, a character cut short. readline's step back over such bytes
// is in internal/readline (D118). ED 80 80 is U+D000, a character of UTF-8
// of 2 columns, as bash counted it.
func TestABrokenCharacterIsOneColumnEachByte(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		s    string
		// steps is the length and the width of each character from the
		// start.
		steps [][2]int
	}{
		{"a surrogate half", "x\xed\xa0\x80y", [][2]int{{1, 1}, {1, 1}, {1, 1}, {1, 1}, {1, 1}}},
		{"a surrogate half at the end", "x\xed\xa0\x80", [][2]int{{1, 1}, {1, 1}, {1, 1}, {1, 1}}},
		{"a lone continuation byte", "x\x80y", [][2]int{{1, 1}, {1, 1}, {1, 1}}},
		{"a lead byte before ASCII", "x\xe2Ay", [][2]int{{1, 1}, {1, 1}, {1, 1}, {1, 1}}},
		{"a character cut short", "x\xe6\x97", [][2]int{{1, 1}, {1, 1}, {1, 1}}},
		{"U+D000", "x\xed\x80\x80y", [][2]int{{1, 1}, {3, 2}, {1, 1}}},
	} {
		s := []byte(tc.s)
		for _, enc := range []Encoding{UTF8, UTF8 | SumCodePoints} {
			width := 0
			pos := 0
			for i, want := range tc.steps {
				ofs, w := enc.NextOfs(s, pos)
				if ofs != want[0] || w != want[1] {
					t.Errorf("%s in %v: character %d at %d is %d bytes of width %d, want %d of width %d",
						tc.name, enc, i, pos, ofs, w, want[0], want[1])
					break
				}
				pos += ofs
				width += w
			}
			if got := enc.StrWidth(s); got != width {
				t.Errorf("%s in %v is %d columns, want %d", tc.name, enc, got, width)
			}
			pos = len(s)
			for i := len(tc.steps) - 1; i >= 0; i-- {
				want := tc.steps[i]
				ofs, w := enc.PrevOfs(s, pos)
				if ofs != want[0] || w != want[1] {
					t.Errorf("%s in %v: back from %d is %d bytes of width %d, want %d of width %d",
						tc.name, enc, pos, ofs, w, want[0], want[1])
					break
				}
				pos -= ofs
			}
		}
	}
}

// clusterStartFromTheRun is ClusterStart as it was before backlog item 181.
// It went back to an ASCII byte, a byte that is not UTF-8 or the start of
// s, and stepped forward from there, so it read a run of characters outside
// ASCII from its start. TestClusterStartGivesWhatTheWholeRunGives compares
// ClusterStart with it.
func clusterStartFromTheRun(s []byte, start, pos int) int {
	if pos-start < 2 || !oneRune(s[start:pos]) {
		return start
	}
	from := start
	for from > 0 {
		r, n := utf8.DecodeLastRune(s[:from])
		if r == utf8.RuneError && n <= 1 {
			break
		}
		from -= n
		if r < utf8.RuneSelf {
			break
		}
	}
	for {
		_, n := utf8.DecodeRune(s[from:pos])
		end := ClusterEnd(s[:pos], from, from+n)
		if end >= pos {
			return from
		}
		from = end
	}
}

// clusterPieces are the pieces that TestClusterStartGivesWhatTheWholeRunGives
// builds its lines from: a piece of each kind of code point that UAX #29
// treats in its own way, and text outside ASCII where the walk back stops
// early. The pieces are written as code points, so that a joiner or a mark,
// which shows as nothing, can be read.
var clusterPieces = []string{
	"a", " ", "\r\n", "\xe9", "\x80", "\xed\xa0\x80",
	// Letters, and letters with marks.
	"é", "é", "́", "а́", "α", "אָ",
	// CJK, with its kana marks, and Hangul as syllables and as jamo.
	"日", "本語", "が", "カ", "한", "ᄀ", "ᅡ", "ᆨ",
	// Emoji: a joined family, a skin tone, a variation selector, a lone
	// joiner and a tag flag.
	"\U0001f468\u200d\U0001f469\u200d\U0001f467", "\U0001f44d\U0001f3fd", "❤\ufe0f",
	"\u200d", "\U0001f600", "\U0001f3f4\U000e0067\U000e0062\U000e007f",
	// Regional indicators, alone and in pairs.
	"\U0001f1ef", "\U0001f1f5", "\U0001f1ef\U0001f1f5",
	// Devanagari consonants, a virama, a nukta and a vowel sign, which
	// make the conjuncts of GB9c.
	"क", "ष", "्", "़", "ि",
	// A spacing mark of Thai, a prepended mark of Arabic, the control
	// U+0085 and a zero width space.
	"กำ", "\u0600", "\u0085", "\u200b",
}

// TestClusterStartGivesWhatTheWholeRunGives checks that ClusterStart, which
// stops its walk back where clusterBreak says that no cluster crosses, gives
// the start that it gave when it read the whole run of characters outside
// ASCII (backlog item 181). It compares the two at each position of 20000
// random lines, and steps back over each line with PrevOfs. A code point
// from the whole of Unicode goes into some of the lines.
func TestClusterStartGivesWhatTheWholeRunGives(t *testing.T) {
	t.Parallel()
	for seed := range uint64(20000) {
		r := rand.New(rand.NewPCG(seed, 181))
		var sb strings.Builder
		for range 1 + r.IntN(16) {
			if r.IntN(8) == 0 {
				sb.WriteRune(rune(0x80 + r.IntN(0x10ff80)))
				continue
			}
			sb.WriteString(clusterPieces[r.IntN(len(clusterPieces))])
		}
		s := []byte(sb.String())
		for pos := 1; pos <= len(s); pos++ {
			_, n := utf8.DecodeLastRune(s[:pos])
			start := pos - n
			if got, want := ClusterStart(s, start, pos), clusterStartFromTheRun(s, start, pos); got != want {
				t.Fatalf("%+q: ClusterStart before %d = %d, and the whole run gives %d", s, pos, got, want)
			}
		}
	}
}

// TestClusterBreakFindsTheRulesThatLookBack checks that clusterBreak finds
// the code points that start a rule of UAX #29 that looks back further than
// the code point before a boundary. A boundary before each of them depends
// on what comes before, so the walk back of ClusterStart must not stop
// there. A code point of CJK text, a letter of Cyrillic and a Hangul
// syllable start none of the rules, so the walk back stops in front of
// each of them.
func TestClusterBreakFindsTheRulesThatLookBack(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		a, b string
		want bool
	}{
		{"CJK after CJK", "日", "本", true},
		{"Cyrillic after Cyrillic", "а", "б", true},
		{"a syllable after a syllable", "한", "글", true},
		{"CJK after an emoji", "\U0001f600", "日", true},
		{"a mark", "日", "́", false},
		{"a joiner", "日", "\u200d", false},
		{"an emoji, which GB11 joins after an emoji and a joiner", "日", "\U0001f600", false},
		{"a regional indicator, which GB12 and GB13 pair", "日", "\U0001f1ef", false},
		{"a consonant, which GB9c joins after a virama", "日", "क", false},
		{"a vowel after a leading jamo, which GB6 joins", "ᄀ", "ᅡ", false},
		{"anything after a prepended mark, which GB9b joins", "؀", "日", false},
	} {
		if got := clusterBreak([]byte(tc.a+tc.b), len(tc.a)); got != tc.want {
			t.Errorf("%s: clusterBreak(%+q, %+q) = %v, want %v", tc.name, tc.a, tc.b, got, tc.want)
		}
	}
}

// BenchmarkStepBackOverCJK steps back over a word of CJK text of 10, 100
// and 1000 characters, as M-b does, with ClusterStart and with the walk
// that read the whole run (backlog item 181). The time of the walk that
// read the whole run grows with the square of the length of the word, and
// the time of ClusterStart with the length.
func BenchmarkStepBackOverCJK(b *testing.B) {
	for _, n := range []int{10, 100, 1000} {
		s := []byte(strings.Repeat("日本語", n/3+1)[:3*n])
		for _, fn := range []struct {
			name  string
			start func(s []byte, start, pos int) int
		}{
			{"ClusterStart", ClusterStart},
			{"WholeRun", clusterStartFromTheRun},
		} {
			b.Run(fmt.Sprintf("%s/%d", fn.name, n), func(b *testing.B) {
				for b.Loop() {
					for pos := len(s); pos > 0; {
						_, m := utf8.DecodeLastRune(s[:pos])
						pos = fn.start(s, pos-m, pos)
					}
				}
			})
		}
	}
}

// TestAnAmbiguousCharacterIsWideInAJapaneseLocale checks that U+25CB, a
// character whose width Unicode leaves to the locale, is 2 columns in the
// locale ja_JP.UTF-8, as go-runewidth gives it and as tblfmt draws it
// (D156). bash 5.3.20 with glibc 2.44 counted it 1 column there on
// 2026-12-04, as it counts every ambiguous character. go-runewidth reads the
// locale when the program starts, so a second process of this test checks
// it.
func TestAnAmbiguousCharacterIsWideInAJapaneseLocale(t *testing.T) {
	const child = "RLINE_TEXT_TEST_JA"
	if os.Getenv(child) == "1" {
		for _, enc := range []Encoding{UTF8, UTF8 | SumCodePoints} {
			if got := enc.StrWidth([]byte("a\u25cbb")); got != 4 {
				t.Errorf("in %v, a U+25CB b is %d columns, want 4", enc, got)
			}
		}
		return
	}
	t.Parallel()
	if runtime.GOOS == "js" || runtime.GOOS == "wasip1" || runtime.GOOS == "wasip2" {
		t.Skipf("SKIPPED, NOT CHECKED: the width in a Japanese locale, because %s cannot start a process", runtime.GOOS)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestAnAmbiguousCharacterIsWideInAJapaneseLocale$", "-test.count=1")
	env := []string{child + "=1", "LC_ALL=ja_JP.UTF-8"}
	if runtime.GOOS == "windows" {
		// go-runewidth asks the code page of the console on Windows, and
		// not the locale.
		env = append(env, "RUNEWIDTH_EASTASIAN=1")
	}
	for _, kv := range os.Environ() {
		switch name, _, _ := strings.Cut(kv, "="); name {
		case "LC_ALL", "LC_CTYPE", "LANG", "RUNEWIDTH_EASTASIAN", child:
		default:
			env = append(env, kv)
		}
	}
	cmd.Env = env
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("the test in the locale ja_JP.UTF-8 failed: %v\n%s", err, out)
	}
}

// TestBraceMatchesOnlyItsKind checks that a closing brace goes with the
// nearest open brace of its own kind, and that braces of other kinds do not
// count, as readline's blink-matching-paren does (D117). bash 5.3.20 ran under
// a pseudo-terminal on 2026-11-30 with "set blink-matching-paren on" in its
// inputrc. Each line here, less its last byte, was typed, and then the last
// byte. Where bash moved the cursor back to an open brace, the match is just
// after that brace. Where it did not move the cursor, there is no match.
// bash says nothing of balance, so balanced is from the intent: each kind is
// balanced on its own.
func TestBraceMatchesOnlyItsKind(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		s        string
		match    int
		balanced bool
	}{
		{"([)", 1, false},
		{"([)]", 2, true},
		{"[(])", 2, true},
		{"(])", 1, false},
		{"{[(])", 3, false},
		{"{[(])}", 1, true},
		{")()", 2, false},
		{"([)]]", -1, false},
		{"a(b[c)", 2, false},
	} {
		match, balanced := FindMatchingBrace(tc.s, len(tc.s), "()[]{}")
		if match != tc.match || balanced != tc.balanced {
			t.Errorf("%q with the cursor at the end matches at %d, balanced %v, want %d and %v",
				tc.s, match, balanced, tc.match, tc.balanced)
		}
	}
	// The jump goes the other way from an open brace: from the "(" of
	// "([)]" to the ")".
	if match, _ := FindMatchingBrace("([)]", 1, "()[]{}"); match != 3 {
		t.Errorf(`from the "(" of "([)]" the match is at %d, want 3`, match)
	}
}

// TestBraceInQuotesDoesNotCount checks that a brace inside quotes does not
// count, as readline's blink-matching-paren does not count it (D116). bash
// 5.3.20 ran under a pseudo-terminal on 2026-11-30 with
// "set blink-matching-paren on" in its inputrc. Each line here, less its last
// ")", was typed, and then ")". Where bash moved the cursor back to an open
// paren, the match is just after that paren. Where it did not move the
// cursor, there is no match.
func TestBraceInQuotesDoesNotCount(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		s         string
		match     int
		balanced  bool
		describes string
	}{
		{"(a b)", 1, true, "no quotes"},
		{"(a ')' b)", 1, true, "a close paren in single quotes"},
		{`(a ")" b)`, 1, true, "a close paren in double quotes"},
		{"(a '(' b)", 1, true, "an open paren in single quotes"},
		{`(a "(" b)`, 1, true, "an open paren in double quotes"},
		{"x(a 'b' c)", 2, true, "a string between the parens"},
		{"'(' b)", -1, false, "the only open paren in single quotes"},
		{`"(" b)`, -1, false, "the only open paren in double quotes"},
		{`(a ")")`, 1, true, "a string next to the paren"},
		{`(a \) b)`, -1, false, "a backslash before a close paren"},
		{`\( b)`, 2, true, "a backslash before an open paren"},
		{`(a\')')`, 1, true, "a backslash before a quote"},
		{`(a 'b\'c' d)`, -1, false, "a backslash in single quotes"},
		{`(a "b\"c" d)`, -1, false, "a backslash in double quotes"},
		{`(a "'" b)`, -1, false, "a single quote in double quotes"},
		{`(a '"' b)`, -1, false, "a double quote in single quotes"},
		{`(a "''" b)`, -1, false, "two single quotes in double quotes"},
		{`(a 'b"c"' d)`, -1, false, "two double quotes in single quotes"},
	} {
		match, balanced := FindMatchingBrace(tc.s, len(tc.s), "()[]{}")
		if match != tc.match || balanced != tc.balanced {
			t.Errorf("%s: %q with the cursor at the end matches at %d, balanced %v, want %d and %v",
				tc.describes, tc.s, match, balanced, tc.match, tc.balanced)
		}
	}
	// A quote that is one of the braces is a brace and not a quote, as in
	// the pairs of brace insertion.
	if got, want := Quoted(`('`, "()"), []bool{true, false}; !slices.Equal(got, want) {
		t.Errorf("%q is quoted at %v, want %v", `('`, got, want)
	}
	if got := Quoted(`('`, `()''`); slices.Contains(got, true) {
		t.Errorf("with the quote among the braces, %q is quoted at %v, want nowhere", `('`, got)
	}
}

// TestBraceMatchingIgnoresQuotes holds that a quote is not a brace, so that
// an apostrophe in a string of SQL, or one in a word, does not stop the brace
// after it from matching (docs/TESTING.md). A brace inside the quotes does
// not count, which TestBraceInQuotesDoesNotCount holds.
func TestBraceMatchingIgnoresQuotes(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		s         string
		cursor    int
		match     int
		balanced  bool
		describes string
	}{
		{"select 'it''s' from t where (a)", 31, 29, true, "a closing paren after a string"},
		{"select (a) from t where b = 'it''s'", 8, 10, true, "an opening paren before a string"},
		{"it's (x)", 8, 6, true, "an apostrophe in a word"},
		{`say "don't" [1]`, 15, 13, true, "an apostrophe inside double quotes"},
		{"'(", 2, -1, false, "an open paren that nothing closes"},
	} {
		match, balanced := FindMatchingBrace(tc.s, tc.cursor, "()[]{}")
		if match != tc.match || balanced != tc.balanced {
			t.Errorf("%s: %q with the cursor at %d matches at %d, balanced %v, want %d and %v",
				tc.describes, tc.s, tc.cursor, match, balanced, tc.match, tc.balanced)
		}
	}
}
