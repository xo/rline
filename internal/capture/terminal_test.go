package capture

import (
	"slices"
	"testing"
)

// TestTerminalReadsAndReflows checks the model of a terminal against what
// a terminal that reflows its rows does. Each case writes bytes, may change
// the size, and may write more.
func TestTerminalReadsAndReflows(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name           string
		cols, rows     int
		before         string
		toCols, toRows int
		truncate       bool
		after          string
		want           []string
		row, col       int
	}{
		{
			// The character after the last column goes to the next row,
			// and a character in the last column leaves the cursor there.
			name: "a row wraps after its last column", cols: 5, rows: 3,
			before: "abcdef", want: []string{"abcde", "f", ""}, row: 1, col: 1,
		},
		{
			name: "a carriage return after the last column stays on the row", cols: 5, rows: 3,
			before: "abcde\rX", want: []string{"Xbcde", "", ""}, row: 0, col: 1,
		},
		{
			name: "a line feed on the last row scrolls", cols: 5, rows: 2,
			before: "a\r\nb\r\nc", want: []string{"b", "c"}, row: 1, col: 1,
		},
		{
			name: "moves, erases and colors", cols: 10, rows: 3,
			before: "\x1b[31mabcdef\x1b[m\x1b]0;title\a\x1b[3D\x1b[K\r\nxyz\x1b[1A\x1b[2Cq\x1b[2;5Hw\x1b[1G\x1b[J",
			want:   []string{"abc  q", "", ""}, row: 1, col: 0,
		},
		{
			// ESC [ P deletes characters at the cursor, and ESC [ @
			// inserts blanks there. The rest of the row moves, and what
			// goes past the last column is lost.
			name: "a delete and an insert of characters", cols: 6, rows: 2,
			before: "abcdef\r\x1b[C\x1b[2Px\r\nabcde\r\x1b[C\x1b[2@",
			want:   []string{"axef", "a  bcd"}, row: 1, col: 1,
		},
		{
			name: "an erase below takes the rows below away", cols: 5, rows: 3,
			before: "a\r\nb\r\nc\x1b[2A\x1b[J", want: []string{"a", "", ""}, row: 0, col: 1,
		},
		{
			// The line goes over two rows of 4, and the cursor stays on
			// the character after the h.
			name: "a narrower terminal wraps a row", cols: 10, rows: 3,
			before: "abcdefgh", toCols: 4,
			want: []string{"abcd", "efgh", ""}, row: 2, col: 0,
		},
		{
			name: "a wider terminal joins rows that wrapped", cols: 4, rows: 3,
			before: "abcdefgh\r\nxy", toCols: 10,
			want: []string{"abcdefgh", "xy", ""}, row: 1, col: 2,
		},
		{
			name: "a wider terminal keeps rows that a line feed ended", cols: 10, rows: 3,
			before: "ab\r\ncd", toCols: 20,
			want: []string{"ab", "cd", ""}, row: 1, col: 2,
		},
		{
			name: "an erased row no longer wraps", cols: 4, rows: 3,
			before: "abcdef\x1b[1A\r\x1b[K", toCols: 10,
			want: []string{"", "ef", ""}, row: 0, col: 0,
		},
		{
			name: "rows that do not fit leave at the top", cols: 4, rows: 2,
			before: "abc\r\nxyz", toCols: 2,
			want: []string{"xy", "z"}, row: 1, col: 1,
		},
		{
			name: "fewer rows leave at the top", cols: 4, rows: 3,
			before: "a\r\nb\r\nc", toRows: 2,
			want: []string{"b", "c"}, row: 1, col: 1,
		},
		{
			name: "a narrower xterm cuts the rows", cols: 10, rows: 3, truncate: true,
			before: "abcdefgh\r\nxyz", toCols: 4,
			want: []string{"abcd", "xyz", ""}, row: 1, col: 3,
		},
		{
			name: "a wider xterm keeps rows that wrapped apart", cols: 4, rows: 3, truncate: true,
			before: "abcdef", toCols: 10, after: "g",
			want: []string{"abcd", "efg", ""}, row: 1, col: 3,
		},
		{
			name: "an xterm with fewer rows keeps the cursor on the screen", cols: 4, rows: 3, truncate: true,
			before: "a\r\nb\r\nc", toRows: 2,
			want: []string{"b", "c"}, row: 1, col: 1,
		},
		{
			name: "text after a resize wraps at the new width", cols: 10, rows: 3,
			before: "ab", toCols: 3, after: "cd",
			want: []string{"abc", "d", ""}, row: 1, col: 1,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			term := NewTerminal(tc.cols, tc.rows)
			term.Truncate = tc.truncate
			_, _ = term.Write([]byte(tc.before))
			if tc.toCols != 0 || tc.toRows != 0 {
				term.Resize(tc.toCols, tc.toRows)
			}
			_, _ = term.Write([]byte(tc.after))
			got := term.Screen()
			if !slices.Equal(got.Text, tc.want) || got.Row != tc.row || got.Col != tc.col {
				t.Errorf("the screen shows\n%s\nwant %q with the cursor at %d,%d", got, tc.want, tc.row, tc.col)
			}
		})
	}
}
