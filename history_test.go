package rline

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xo/rline/internal/editor"
	"github.com/xo/rline/internal/pin"
	"github.com/xo/rline/internal/text"
)

const (
	// historyCorpusPath holds what the C history and undo code did.
	historyCorpusPath = "testdata/history.txt"

	// historyProbePath is where tools/build-probe-history.sh puts the probe.
	historyProbePath = ".build/probe-history"
)

// TestHistoryPort replays every recorded call to the C history and undo code
// and checks that the Go port does the same.
func TestHistoryPort(t *testing.T) {
	if *update {
		regenerateHistory(t)
	}
	b, err := os.ReadFile(historyCorpusPath)
	if err != nil {
		t.Fatalf("reading the corpus: %v (run tools/build-probe-history.sh, then go test -update)", err)
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	// A floor would let the corpus shrink. These tests are driven by the
	// corpus rather than replaying a script against it, so a line that goes
	// missing is one case fewer checked and nothing else: measured by
	// deleting a line from the middle and watching the suite stay green.
	// The exact count is the smallest thing that notices, and changing it is
	// a deliberate edit beside the corpus it describes.
	if len(lines) != 424 {
		t.Fatalf("testdata/history.txt holds %d lines, want %d: a corpus that changed size "+
			"was either regenerated on purpose, in which case set this number, "+
			"or lost lines, in which case it now checks less than it says",
			len(lines), 424)
	}
	counts := make(map[string]int, 16)
	bad := 0
	for i, line := range lines {
		kind, diff := checkHistoryLine(t, line)
		counts[kind]++
		if diff == "" {
			continue
		}
		bad++
		if bad <= maxReported {
			t.Errorf("%s:%d: %s\n  %s", historyCorpusPath, i+1, diff, line)
		}
	}
	if bad > maxReported {
		t.Errorf("%d differences in total, %d shown", bad, maxReported)
	}
	for _, kind := range []string{
		"wentry", "rentry", "push", "update", "get", "remove", "search", "file", "undo",
	} {
		if counts[kind] == 0 {
			t.Errorf("the corpus holds no %s cases", kind)
		}
	}
	t.Logf("checked %d cases: %v", len(lines), counts)
}

// checkHistoryLine checks one recorded case.
func checkHistoryLine(t *testing.T, line string) (string, string) {
	t.Helper()
	f := strings.Fields(line)
	if len(f) == 0 {
		return "", "empty line"
	}
	p := &fieldReader{t: t, f: f, i: 1}
	switch f[0] {
	case "wentry":
		entry, want := p.str(), p.next()
		// The C writes the escaped entry and a newline, and writes nothing at
		// all when there is nothing left after escaping.
		got := escapeEntry(entry)
		if got != "" {
			got += "\n"
		}
		if h := hexOrDash([]byte(got)); h != want {
			return f[0], fmt.Sprintf("escapeEntry(%q) wrote %s, want %s", entry, h, want)
		}
	case "rentry":
		line, wantOK := p.str(), p.flag()
		h := newTestHistory(8, true)
		var buf text.Buffer
		r := bufio.NewReader(strings.NewReader(line + "\n"))
		h.readEntry(r, &buf)
		if !wantOK {
			// The C refuses a line with a backslash that starts no escape it
			// knows, and stops the file there. The port keeps the line as it
			// is, backslash and all (D67). No line the C refused also holds
			// an escape that it reads, so the whole line comes back.
			if got, ok := h.get(0); h.count() != 1 || !ok || got != line {
				return f[0], fmt.Sprintf("readEntry(%q) read %q, want the line as it is", line, h.entries)
			}
			return f[0], ""
		}
		return f[0], diffEntries(h, p)
	case "push":
		maxEntries, dups := p.num(), p.flag()
		in := p.list()
		h := newTestHistory(maxEntries, dups)
		for i, entry := range in {
			if got, want := h.push(entry), p.flag(); got != want {
				return f[0], fmt.Sprintf("push %d of %q reported %v, want %v", i, entry, got, want)
			}
		}
		return f[0], diffEntries(h, p)
	case "update":
		maxEntries, dups := p.num(), p.flag()
		in := p.list()
		h := newTestHistory(maxEntries, dups)
		for _, entry := range in {
			h.push(entry)
		}
		with := p.str()
		if got, want := h.update(with), p.flag(); got != want {
			return f[0], fmt.Sprintf("update(%q) reported %v, want %v", with, got, want)
		}
		return f[0], diffEntries(h, p)
	case "get":
		maxEntries := p.num()
		in := p.list()
		h := newTestHistory(maxEntries, true)
		for _, entry := range in {
			h.push(entry)
		}
		// The probe asks for one past each end, so the answers run from -1 to
		// the count plus one.
		for i, want := range p.rest() {
			n := i - 1
			got, ok := h.get(n)
			// A index outside the list answers with nothing, which the probe
			// writes as an exclamation mark for the C null pointer.
			if !ok {
				if want != "!" {
					return f[0], fmt.Sprintf("get(%d) found nothing, want %s", n, want)
				}
				continue
			}
			if h := hexOrDash([]byte(got)); h != want {
				return f[0], fmt.Sprintf("get(%d) = %s, want %s", n, h, want)
			}
		}
	case "remove":
		maxEntries, times := p.num(), p.num()
		in := p.list()
		h := newTestHistory(maxEntries, true)
		for _, entry := range in {
			h.push(entry)
		}
		for range times {
			h.removeLast()
		}
		return f[0], diffEntries(h, p)
	case "search":
		in := p.list()
		from, needle, backward := p.num(), p.str(), p.flag()
		wantOK, wantIdx, wantPos := p.flag(), p.num(), p.num()
		h := newTestHistory(16, true)
		for _, entry := range in {
			h.push(entry)
		}
		idx, pos, ok := h.search(from, needle, backward)
		if ok != wantOK {
			return f[0], fmt.Sprintf("search(%d, %q, %v) reported %v, want %v",
				from, needle, backward, ok, wantOK)
		}
		// The probe leaves its own markers in place when the search fails,
		// because the C code does not touch them then.
		if ok && (idx != wantIdx || pos != wantPos) {
			return f[0], fmt.Sprintf("search(%d, %q, %v) found %d at %d, want %d at %d",
				from, needle, backward, idx, pos, wantIdx, wantPos)
		}
	case "file":
		return f[0], checkHistoryFile(t, p)
	case "undo":
		in := p.list()
		restores := p.num()
		var s editor.EditStack
		for i, input := range in {
			s.Capture(input, i)
		}
		for i := range restores {
			want := p.next()
			input, pos, ok := s.Restore()
			got := fmt.Sprintf("%d:%s:%d", boolInt(ok), hexOrDash([]byte(input)), pos)
			if !ok {
				// The probe writes the C null pointer as an exclamation mark
				// and leaves the position it started with.
				got = fmt.Sprintf("0:!:%d", -1)
			}
			if got != want {
				return f[0], fmt.Sprintf("restore %d gave %s, want %s", i, got, want)
			}
		}
	default:
		return f[0], "unknown kind of case"
	}
	return f[0], ""
}

// checkHistoryFile checks one recorded save and load. It writes the entries
// to a file, compares the bytes, then reads the file back.
func checkHistoryFile(t *testing.T, p *fieldReader) string {
	t.Helper()
	maxEntries, dups := p.num(), p.flag()
	in := p.list()
	wantFile := p.next()

	name := filepath.Join(t.TempDir(), "history.txt")
	h := &history{}
	h.enableDuplicates(dups)
	_ = h.loadFrom(name, maxEntries)
	for _, entry := range in {
		h.push(entry)
	}
	if err := h.save(); err != nil {
		return fmt.Sprintf("saving: %v", err)
	}
	b, err := os.ReadFile(name)
	if err != nil {
		// The C writes no file when there is nothing to write, and reading a
		// file that is not there is the same as reading an empty one.
		if !os.IsNotExist(err) {
			return fmt.Sprintf("reading the file back: %v", err)
		}
		b = nil
	}
	if got := hexOrDash(b); got != wantFile {
		return fmt.Sprintf("saved %s, want %s", got, wantFile)
	}

	reloaded := &history{}
	reloaded.enableDuplicates(dups)
	_ = reloaded.loadFrom(name, maxEntries)
	return diffEntries(reloaded, p)
}

// diffEntries compares the entries of h against the rest of a recorded line,
// which is the count and then each entry from the most recent.
func diffEntries(h *history, p *fieldReader) string {
	want := p.list()
	if got := h.count(); got != len(want) {
		return fmt.Sprintf("the list holds %d entries %v, want %d %q", got, h.entries, len(want), want)
	}
	for i, w := range want {
		got, ok := h.get(i)
		if !ok || got != w {
			return fmt.Sprintf("entry %d is %q, want %q (whole list %q)", i, got, w, h.entries)
		}
	}
	return ""
}

// newTestHistory returns a history with room for max entries, set up the way
// the probe sets one up: pointed at a file that is not there, so that nothing
// is read and only the room is allocated.
func newTestHistory(maxEntries int, dups bool) *history {
	h := &history{}
	h.enableDuplicates(dups)
	_ = h.loadFrom("/nonexistent/rline-probe-history", maxEntries)
	return h
}

// regenerateHistory runs the C probe and writes the corpus.
func regenerateHistory(t *testing.T) {
	t.Helper()
	if _, err := os.Stat(historyProbePath); err != nil {
		t.Fatalf("no probe at %s: run tools/build-probe-history.sh", historyProbePath)
	}
	if err := pin.Check(historyProbePath); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(historyProbePath).Output()
	if err != nil {
		t.Fatalf("running the probe: %v", err)
	}
	if err := os.WriteFile(historyCorpusPath, out, 0o644); err != nil {
		t.Fatalf("writing %s: %v", historyCorpusPath, err)
	}
	t.Logf("wrote %s: %d bytes", historyCorpusPath, len(out))
}

// TestHistorySaveWithoutAFileDoesNothing checks that a history with nowhere
// to save is not an error.
func TestHistorySaveWithoutAFileDoesNothing(t *testing.T) {
	t.Parallel()
	h := &history{max: 8}
	h.push("a")
	if err := h.save(); err != nil {
		t.Errorf("saving with no file gave %v, want no error", err)
	}
}

// TestHistorySaveRemovesLeftovers checks that a save of the history file
// removes the temporary files that an earlier save left beside it, when
// they are more than an hour old, and nothing else (D105). The names that
// stay only look like the names of os.CreateTemp: one has no number, one
// has a letter in it, a leading zero, a sign, a number above 32 bits, more
// after the number, no dot in front, or the name of another file. A file
// that is too new stays, as it can belong to a save that runs now, and so
// does a folder with the name of a leftover. The lock file stays too
// (D157).
func TestHistorySaveRemovesLeftovers(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	old := time.Now().Add(-2 * time.Hour)
	removed := []string{".hist.0", ".hist.123", ".hist.4294967295"}
	kept := []string{
		".hist.", ".hist.12a", ".hist.0012", ".hist.-1", ".hist.+1",
		".hist.4294967296", ".hist.123.tmp", "hist.123", ".hist2.123",
		".other.123", ".hist..123",
	}
	for _, name := range append(slices.Clone(removed), kept...) {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
	}
	// Too new by a minute.
	recent := ".hist.456"
	newer := time.Now().Add(-leftoverAge + time.Minute)
	if err := os.WriteFile(filepath.Join(dir, recent), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(filepath.Join(dir, recent), newer, newer); err != nil {
		t.Fatal(err)
	}
	folder := ".hist.789"
	if err := os.Mkdir(filepath.Join(dir, folder), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(filepath.Join(dir, folder), old, old); err != nil {
		t.Fatal(err)
	}
	want := slices.Concat(kept, []string{recent, folder, "hist"})
	if canLock {
		want = append(want, ".hist.lock")
	}
	if runtime.GOOS == "windows" {
		// Windows takes the dot off the end of a file name, so ".hist."
		// is made as ".hist". That name is kept too.
		want[slices.Index(want, ".hist.")] = ".hist"
	}

	h := &history{max: 8, name: filepath.Join(dir, "hist")}
	h.push("a line")
	if err := h.save(); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := make([]string, 0, len(entries))
	for _, e := range entries {
		got = append(got, e.Name())
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("the folder holds %q after the save, want %q", got, want)
	}
}

// TestTempNamesMatchCreateTemp checks that isTempName knows each name that
// os.CreateTemp makes from the pattern of the history file, so that a
// change to the names of Go does not leave leftovers unseen, and that it
// puts the number in place of the last "*", as the documentation of
// os.CreateTemp says (D105).
func TestTempNamesMatchCreateTemp(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	pattern := tempPattern("hist")
	for range 50 {
		f, err := os.CreateTemp(dir, pattern)
		if err != nil {
			t.Fatal(err)
		}
		_ = f.Close()
		if name := filepath.Base(f.Name()); !isTempName(name, pattern) {
			t.Errorf("os.CreateTemp made %q from %q, and isTempName does not know it", name, pattern)
		}
	}
	for _, tc := range []struct {
		name, pattern string
		want          bool
	}{
		{".a*b.123", ".a*b.", false},
		{".a123b.", ".a*b.", true},
		{".a*b.", ".a*b.", false},
		{".ab.123", ".a*b.", false},
	} {
		if got := isTempName(tc.name, tc.pattern); got != tc.want {
			t.Errorf("isTempName(%q, %q) is %t, want %t", tc.name, tc.pattern, got, tc.want)
		}
	}
}

// TestHistoryLoadKeepsALineItCannotDecode checks that a backslash that
// starts no escape is kept as text, and that the lines after it are read, so
// that a history file that another line editor wrote still loads and saves
// (D67). usql found this with a psql command in an old file.
func TestHistoryLoadKeepsALineItCannotDecode(t *testing.T) {
	t.Parallel()
	name := filepath.Join(t.TempDir(), "history.txt")
	// The last line has no newline, so its backslash ends the file.
	content := "select 1;\n\\dt\nselect 2;\n\\x\n\\x 1\n\\x4g\na\\\nb\\"
	if err := os.WriteFile(name, []byte(content), 0o600); err != nil {
		t.Fatalf("writing the file: %v", err)
	}
	h := &history{}
	if err := h.loadFrom(name, 16); err != nil {
		t.Fatalf("loading gave %v, want no error", err)
	}
	want := []string{"select 1;", `\dt`, "select 2;", `\x`, `\x 1`, `\x4g`, `a\`, `b\`}
	if !equalStrings(h.entries, want) {
		t.Errorf("loaded %q, want %q", h.entries, want)
	}
	h.push("select 3;")
	if err := h.save(); err != nil {
		t.Fatalf("saving gave %v, want no error", err)
	}
	back := &history{}
	if err := back.loadFrom(name, 16); err != nil {
		t.Fatalf("loading again gave %v, want no error", err)
	}
	if want := slices.Concat(want, []string{"select 3;"}); !equalStrings(back.entries, want) {
		t.Errorf("after a save the file holds %q, want %q", back.entries, want)
	}
}

// TestHistoryReadsAnEscapeCutShortByTheEnd checks that an escape that the end
// of the file cuts short is kept as text, as one that a newline cuts short is
// (D67).
func TestHistoryReadsAnEscapeCutShortByTheEnd(t *testing.T) {
	t.Parallel()
	for _, line := range []string{`a\`, `a\x`, `a\x4`} {
		h := newTestHistory(8, true)
		var buf text.Buffer
		h.readEntry(bufio.NewReader(strings.NewReader(line)), &buf)
		if got, ok := h.get(0); !ok || h.count() != 1 || got != line {
			t.Errorf("reading %q with no newline after it gave %q, want the line as it is", line, h.entries)
		}
	}
}

// TestHistoryErrReportsTheLastReadOrWrite checks that HistoryErr holds the
// error of the last load or save, and goes back to nil when one works (D67).
func TestHistoryErrReportsTheLastReadOrWrite(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	h := &history{}
	s := &Session{env: &env{history: h}}
	if err := s.HistoryErr(); err != nil {
		t.Fatalf("a history that was never read reports %v", err)
	}
	_ = h.loadFrom(filepath.Join(dir, "no-such-directory", "h.txt"), 8)
	if err := s.HistoryErr(); err != nil {
		t.Fatalf("a file that is not there yet reports %v, want nil", err)
	}
	h.push("select 1;")
	saveErr := h.save()
	if saveErr == nil {
		t.Fatal("saving into a directory that is not there gave no error")
	}
	if err := s.HistoryErr(); !errors.Is(err, saveErr) {
		t.Errorf("after a failed save HistoryErr is %v, want %v", err, saveErr)
	}
	_ = h.loadFrom(filepath.Join(dir, "h.txt"), 8)
	h.push("select 1;")
	if err := h.save(); err != nil {
		t.Fatalf("saving: %v", err)
	}
	if err := s.HistoryErr(); err != nil {
		t.Errorf("after a save that worked HistoryErr is %v, want nil", err)
	}
	_ = h.loadFrom(filepath.Join(dir, "a\x00b.txt"), 8)
	if err := s.HistoryErr(); err == nil {
		t.Error("after a load that failed HistoryErr is nil")
	}
	// A history that is turned off reads nothing, so nothing went wrong.
	_ = h.loadFrom(filepath.Join(dir, "a\x00b.txt"), 0)
	if err := s.HistoryErr(); err != nil {
		t.Errorf("after the history was turned off HistoryErr is %v, want nil", err)
	}
}

// TestHistoryKeepsMoreThanTheC checks that the list holds what it is asked to,
// and is not held at the 200 lines of the C, and that the default is the 500
// lines that psql keeps (D67).
func TestHistoryKeepsMoreThanTheC(t *testing.T) {
	t.Parallel()
	if DefaultHistoryEntries != 500 {
		t.Errorf("DefaultHistoryEntries is %d, want 500, which psql keeps", DefaultHistoryEntries)
	}
	for _, limit := range []int{-1, 1000} {
		h := &history{}
		_ = h.loadFrom("", limit)
		for i := range 2000 {
			h.push(fmt.Sprintf("select %d;", i))
		}
		want := limit
		if limit < 0 {
			want = DefaultHistoryEntries
		}
		if h.count() != want {
			t.Errorf("with a limit of %d the list holds %d entries, want %d", limit, h.count(), want)
		}
	}
}

// TestHistoryRoundTripsEveryByte checks that an entry made of every byte
// survives being written and read back, apart from the two that cannot.
func TestHistoryRoundTripsEveryByte(t *testing.T) {
	t.Parallel()
	var raw bytes.Buffer
	for b := range 256 {
		// A zero byte cannot be held, and a carriage return is dropped on the
		// way out on purpose, so neither can come back.
		if b == 0 || b == '\r' {
			continue
		}
		raw.WriteByte(byte(b))
	}
	entry := raw.String()

	name := filepath.Join(t.TempDir(), "history.txt")
	h := &history{}
	_ = h.loadFrom(name, 8)
	h.push(entry)
	if err := h.save(); err != nil {
		t.Fatalf("saving: %v", err)
	}
	back := &history{}
	_ = back.loadFrom(name, 8)
	got, ok := back.get(0)
	if !ok {
		t.Fatal("nothing came back")
	}
	if got != entry {
		t.Errorf("the entry came back as %q, want %q", got, entry)
	}
}

// equalStrings reports whether two lists hold the same strings.
func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// TestHistoryPushRemovesEveryCopy checks that adding an entry takes out every
// earlier copy of it, two side by side included, where the C took out only
// the first of two neighbours (D68).
func TestHistoryPushRemovesEveryCopy(t *testing.T) {
	t.Parallel()
	h := newTestHistory(8, true)
	for _, e := range []string{"a", "a", "b", "a", "a"} {
		h.push(e)
	}
	h.enableDuplicates(false)
	h.push("a")
	if want := []string{"b", "a"}; !equalStrings(h.entries, want) {
		t.Errorf("the list holds %q, want %q", h.entries, want)
	}
}

// typist is a Session on a history file whose keys a test types, a line at
// a time, as a person at the prompt types them.
type typist struct {
	s  *Prompt
	ft *fakeTerminal
}

// newTypist returns a typist on the history file name, which keeps every
// line as bash does, with opts after its own options.
func newTypist(t *testing.T, name string, opts ...Option) *typist {
	t.Helper()
	ft := newFakeTerminal()
	s, err := New(append([]Option{
		WithTerminal(ft), WithHistoryFile(name),
		WithHistoryDuplicates(true), WithHistoryControl(0),
	}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = ft.keys.Close()
		_ = s.Close()
	})
	return &typist{s: s, ft: ft}
}

// line types line and Enter, and reads it. ReadLine puts it in the history
// and appends it to the file.
func (ty *typist) line(t *testing.T, line string) {
	t.Helper()
	go func() { _, _ = io.WriteString(ty.ft.keys, line+"\r") }()
	got, err := ty.s.ReadLine("")
	if err != nil {
		t.Fatalf("reading %q: %v", line, err)
	}
	if got != line {
		t.Fatalf("read %q, want %q", got, line)
	}
}

// fileLines returns the lines of the file name.
func fileLines(t *testing.T, name string) []string {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
}

// writeLines makes the file name with the lines, and the mode.
func writeLines(t *testing.T, name string, mode fs.FileMode, lines ...string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(strings.Join(lines, "\n")+"\n"), mode); err != nil {
		t.Fatal(err)
	}
	// WriteFile leaves the mode to the umask.
	if err := os.Chmod(name, mode); err != nil {
		t.Fatal(err)
	}
}

// TestTwoSessionsKeepEachOthersLines checks that two Sessions on one file,
// which each read a line in turn, keep the lines of both, as two bash
// shells do when each runs history -a after each line (D157). In "History
// measured on 2026-12-04" in docs/PORT.md, history -a appended the lines of
// the shell to the file, and the other shell did not read them. Before
// D159, the Session that saved last wrote its own list over the file, and
// the file held a, b, x1 and x2 at the end.
func TestTwoSessionsKeepEachOthersLines(t *testing.T) {
	t.Parallel()
	name := filepath.Join(t.TempDir(), "history")
	writeLines(t, name, 0o600, "a", "b")
	one, two := newTypist(t, name), newTypist(t, name)
	for _, step := range []struct {
		ty   *typist
		line string
		want []string
	}{
		{one, "x1", []string{"a", "b", "x1"}},
		{two, "y1", []string{"a", "b", "x1", "y1"}},
		{one, "x2", []string{"a", "b", "x1", "y1", "x2"}},
	} {
		step.ty.line(t, step.line)
		if got := fileLines(t, name); !slices.Equal(got, step.want) {
			t.Errorf("after %s the file holds %q, want %q", step.line, got, step.want)
		}
	}
	// A Session does not read what the other appended, as bash does not.
	if got, want := two.s.History(), []string{"y1", "b", "a"}; !slices.Equal(got, want) {
		t.Errorf("the second Session walks %q, want %q", got, want)
	}
	if err := two.s.LoadHistory(); err != nil {
		t.Fatal(err)
	}
	if got, want := two.s.History(), []string{"x2", "y1", "x1", "b", "a"}; !slices.Equal(got, want) {
		t.Errorf("after LoadHistory the second Session walks %q, want %q", got, want)
	}
}

// TestTheCutKeepsTheLinesOfOtherSessions checks that the cut of the file
// keeps its newest lines, the lines of the other Session among them, as
// bash keeps the newest lines of the file and not of its own list (D159).
func TestTheCutKeepsTheLinesOfOtherSessions(t *testing.T) {
	t.Parallel()
	name := filepath.Join(t.TempDir(), "history")
	writeLines(t, name, 0o600, "a", "b")
	one, two := newTypist(t, name, WithHistoryFileLimit(3)), newTypist(t, name, WithHistoryFileLimit(3))
	for _, step := range []struct {
		ty   *typist
		line string
		want []string
	}{
		{one, "x1", []string{"a", "b", "x1"}},
		{two, "y1", []string{"b", "x1", "y1"}},
		{one, "x2", []string{"x1", "y1", "x2"}},
	} {
		step.ty.line(t, step.line)
		if got := fileLines(t, name); !slices.Equal(got, step.want) {
			t.Errorf("after %s the file holds %q, want %q", step.line, got, step.want)
		}
	}
}

// TestTheCountOfTheFileSkipsTheRead checks that an append with a file limit
// reads the file only when the count of its entries is not known or is over
// the limit (backlog item 186). The count goes on from the last read or
// write while the file is the same file, of the same size and time. When
// another session appended to the file, or wrote a new file over it, the
// next append reads the file and cuts it to its newest entries, as before.
func TestTheCountOfTheFileSkipsTheRead(t *testing.T) {
	t.Parallel()
	t.Run("one session", func(t *testing.T) {
		t.Parallel()
		name := filepath.Join(t.TempDir(), "history")
		ty := newTypist(t, name, WithHistoryFileLimit(5))
		for i, want := range []int{1, 1, 1, 1, 1, 2, 3} {
			ty.line(t, fmt.Sprintf("x%d", i+1))
			// The first append reads the file, which no read or write of
			// the Session counted yet. An append over the limit reads it
			// to cut it.
			if got := ty.s.env.history.fileReads; got != want {
				t.Errorf("after line %d the file was read %d times, want %d", i+1, got, want)
			}
		}
		if got, want := fileLines(t, name), []string{"x3", "x4", "x5", "x6", "x7"}; !slices.Equal(got, want) {
			t.Errorf("the file holds %q, want %q", got, want)
		}
	})
	t.Run("another session appends", func(t *testing.T) {
		t.Parallel()
		name := filepath.Join(t.TempDir(), "history")
		one := newTypist(t, name, WithHistoryFileLimit(5))
		one.line(t, "a1")
		one.line(t, "a2")
		two := newTypist(t, name, WithHistoryFileLimit(5))
		for _, line := range []string{"b1", "b2", "b3"} {
			two.line(t, line)
		}
		one.line(t, "a3")
		if got, want := fileLines(t, name), []string{"a2", "b1", "b2", "b3", "a3"}; !slices.Equal(got, want) {
			t.Errorf("the file holds %q, want %q", got, want)
		}
		if got := one.s.env.history.fileReads; got != 2 {
			t.Errorf("the first session read the file %d times, want 2", got)
		}
	})
	t.Run("another session writes a new file of the same size and time", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		name := filepath.Join(dir, "history")
		writeLines(t, name, 0o600, "abcde")
		ty := newTypist(t, name, WithHistoryFileLimit(3))
		ty.line(t, "x")
		// The file is abcde and x, 8 bytes. A new file of 8 bytes with 4
		// entries goes over it, as SaveHistory of another session renames
		// its file over this one, with the time of the old file.
		old, err := os.Stat(name)
		if err != nil {
			t.Fatal(err)
		}
		other := filepath.Join(dir, "other")
		writeLines(t, other, 0o600, "a", "b", "c", "d")
		if err := os.Chtimes(other, old.ModTime(), old.ModTime()); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(other, name); err != nil {
			t.Fatal(err)
		}
		if now, err := os.Stat(name); err != nil || now.Size() != old.Size() || !now.ModTime().Equal(old.ModTime()) {
			t.Fatalf("the new file is not of the same size and time: %v, %v", now, err)
		}
		ty.line(t, "y")
		if got, want := fileLines(t, name), []string{"c", "d", "y"}; !slices.Equal(got, want) {
			t.Errorf("the file holds %q, want %q", got, want)
		}
	})
	// Each of the size and the time says on its own that the file changed.
	// A program that appends and puts the old time back changes the size.
	// One that writes the file again in place, with as many bytes,
	// changes the time.
	t.Run("an append with the old time", func(t *testing.T) {
		t.Parallel()
		name := filepath.Join(t.TempDir(), "history")
		ty := newTypist(t, name, WithHistoryFileLimit(3))
		ty.line(t, "x")
		old, err := os.Stat(name)
		if err != nil {
			t.Fatal(err)
		}
		f, err := os.OpenFile(name, os.O_WRONLY|os.O_APPEND, 0)
		if err != nil {
			t.Fatal(err)
		}
		_, err = f.WriteString("a\nb\n")
		if cerr := f.Close(); err != nil || cerr != nil {
			t.Fatalf("appending: %v, %v", err, cerr)
		}
		if err := os.Chtimes(name, old.ModTime(), old.ModTime()); err != nil {
			t.Fatal(err)
		}
		ty.line(t, "y")
		if got, want := fileLines(t, name), []string{"a", "b", "y"}; !slices.Equal(got, want) {
			t.Errorf("the file holds %q, want %q", got, want)
		}
	})
	t.Run("a write in place of the same size", func(t *testing.T) {
		t.Parallel()
		name := filepath.Join(t.TempDir(), "history")
		writeLines(t, name, 0o600, "abcde")
		ty := newTypist(t, name, WithHistoryFileLimit(3))
		ty.line(t, "x")
		old, err := os.Stat(name)
		if err != nil {
			t.Fatal(err)
		}
		// os.WriteFile writes the file that is there, and keeps it the
		// same file.
		if err := os.WriteFile(name, []byte("a\nb\nc\nd\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		later := old.ModTime().Add(time.Second)
		if err := os.Chtimes(name, later, later); err != nil {
			t.Fatal(err)
		}
		ty.line(t, "y")
		if got, want := fileLines(t, name), []string{"c", "d", "y"}; !slices.Equal(got, want) {
			t.Errorf("the file holds %q, want %q", got, want)
		}
	})
}

// writerChildEnv names the file, the tag, the number of lines and the file
// limit of TestHistoryWriterChild, which runs in a process of its own.
const writerChildEnv = "RLINE_HISTORY_WRITER"

// TestTwoProcessesKeepEveryLine checks that two processes that read 300
// lines each at the same time leave every line in the file, in the order in
// which each process read them (D157). Two bash shells with history -a after
// each of 2000 commands left every command with no file limit. With
// HISTFILESIZE=1000 they lost 2 or 3 lines inside the range that the file
// kept, because a cut raced an append. rline cuts under the lock, so with a
// file limit of 100 the file holds the newest 100 lines, and the lines of
// each process in it are the last ones that it read, with none missing.
// Before D159, the file held the 300 lines of one process only.
//
// The children read their lines with no pause, so each one takes the lock
// again as soon as it let it go. A child fails when the lock does not come
// within lockWait. With the lock of D159, which a waiter tried every 10
// milliseconds, hail-win11 failed the case with a file limit in 5 of 6 runs,
// because one child kept the other out (backlog item 183). The lock of D161
// waits in turn, and the case with a file limit runs five times at once.
func TestTwoProcessesKeepEveryLine(t *testing.T) {
	t.Parallel()
	const n = 300
	type testCase struct {
		name  string
		limit int
		want  int
	}
	const runs = 5
	cases := make([]testCase, 0, 1+runs)
	cases = append(cases, testCase{"with no file limit", NoHistoryLimit, 2 * n})
	for i := range runs {
		cases = append(cases, testCase{fmt.Sprintf("with a file limit, run %d", i+1), 100, 100})
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			name, start := filepath.Join(dir, "history"), filepath.Join(dir, "start")
			cmds := make([]*exec.Cmd, 2)
			outs := make([]bytes.Buffer, 2)
			for i, tag := range []string{"A", "B"} {
				cmd := exec.Command(os.Args[0], "-test.run=^TestHistoryWriterChild$", "-test.count=1")
				cmd.Env = append(os.Environ(), writerChildEnv+"="+strings.Join(
					[]string{name, start, tag, strconv.Itoa(n), strconv.Itoa(tc.limit)}, "\t"))
				cmd.Stdout, cmd.Stderr = &outs[i], &outs[i]
				if err := cmd.Start(); err != nil {
					t.Fatal(err)
				}
				cmds[i] = cmd
			}
			// Both start to type once both are running.
			if err := os.WriteFile(start, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			for i, cmd := range cmds {
				if err := cmd.Wait(); err != nil {
					t.Fatalf("the child failed: %v\n%s", err, outs[i].String())
				}
			}
			lines := fileLines(t, name)
			if len(lines) != tc.want {
				t.Errorf("the file holds %d lines, want %d", len(lines), tc.want)
			}
			kept := map[byte][]int{}
			for _, l := range lines {
				i, err := strconv.Atoi(l[1:])
				if err != nil || (l[0] != 'A' && l[0] != 'B') {
					t.Fatalf("the file holds the line %q, which no child read", l)
				}
				kept[l[0]] = append(kept[l[0]], i)
			}
			for _, tag := range []byte("AB") {
				got := kept[tag]
				// The last lines of the child, in order: k+1 to n.
				for j, i := range got {
					if want := n - len(got) + 1 + j; i != want {
						t.Errorf("the lines of %c in the file are %v, want %d to %d in order", tag, got, n-len(got)+1, n)
						break
					}
				}
			}
		})
	}
}

// TestHistoryWriterChild reads lines into a history file, as one of the two
// processes of TestTwoProcessesKeepEveryLine.
func TestHistoryWriterChild(t *testing.T) {
	env := os.Getenv(writerChildEnv)
	if env == "" {
		t.Skip("run only as a child process of TestTwoProcessesKeepEveryLine")
	}
	f := strings.Split(env, "\t")
	name, start, tag := f[0], f[1], f[2]
	n, _ := strconv.Atoi(f[3])
	limit, _ := strconv.Atoi(f[4])
	ty := newTypist(t, name, WithHistoryLimit(NoHistoryLimit), WithHistoryFileLimit(limit))
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
		if _, err := os.Stat(start); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the parent did not say to start")
		}
	}
	for i := 1; i <= n; i++ {
		ty.line(t, tag+strconv.Itoa(i))
		switch err := ty.s.HistoryErr(); {
		case errors.Is(err, ErrHistoryLocked):
			t.Fatalf("after line %d the other child kept the lock for longer than %v: %v", i, lockWait, err)
		case err != nil:
			t.Fatalf("after line %d: %v", i, err)
		}
	}
}

// TestTheFileKeepsItsNewestLines checks the cut of the file after a line is
// appended. bash 5.3.20 ran on 2026-12-04 with a file of a, b, c and d, and
// HISTFILESIZE=2, read echo x1 and exited. The file held d and echo x1: the
// newest lines of the file, after the append. With HISTSIZE=3 and no
// HISTFILESIZE, and a file of a to e, bash kept the newest 3 lines of the
// file, because HISTFILESIZE is HISTSIZE by default. rline cuts the file in
// the same way, with WithHistoryFileLimit and without it (D159).
func TestTheFileKeepsItsNewestLines(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		file  []string
		opts  []Option
		lines []string
		want  []string
	}{
		{"with a file limit", []string{"a", "b", "c", "d"},
			[]Option{WithHistoryFileLimit(2)}, []string{"x1"}, []string{"d", "x1"}},
		{"with the limit of the history", []string{"a", "b", "c", "d", "e"},
			[]Option{WithHistoryLimit(3)}, []string{"x1"}, []string{"d", "e", "x1"}},
		{"with no file limit", []string{"a", "b", "c", "d"},
			[]Option{WithHistoryLimit(2), WithHistoryFileLimit(NoHistoryLimit)},
			[]string{"x1", "x2"}, []string{"a", "b", "c", "d", "x1", "x2"}},
		{"under the limit", []string{"a"}, nil, []string{"x1"}, []string{"a", "x1"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			name := filepath.Join(t.TempDir(), "history")
			writeLines(t, name, 0o600, tc.file...)
			ty := newTypist(t, name, tc.opts...)
			for _, l := range tc.lines {
				ty.line(t, l)
			}
			if got := fileLines(t, name); !slices.Equal(got, tc.want) {
				t.Errorf("the file holds %q, want %q", got, tc.want)
			}
			if err := ty.s.HistoryErr(); err != nil {
				t.Errorf("HistoryErr is %v", err)
			}
		})
	}
}

// TestSaveHistoryWritesTheListOverTheFile checks that SaveHistory does what
// history -w does in bash: in "History measured on 2026-12-04" in
// docs/PORT.md, history -w in the second shell wrote its list over the
// file, and the line that the first shell had appended went (D159).
func TestSaveHistoryWritesTheListOverTheFile(t *testing.T) {
	t.Parallel()
	name := filepath.Join(t.TempDir(), "history")
	writeLines(t, name, 0o600, "a", "b")
	one, two := newTypist(t, name), newTypist(t, name, WithHistoryFileLimit(2))
	one.line(t, "x1")
	two.line(t, "y1")
	two.line(t, "y2")
	// The cut after y2 kept the newest two lines of the file.
	if got, want := fileLines(t, name), []string{"y1", "y2"}; !slices.Equal(got, want) {
		t.Errorf("before SaveHistory the file holds %q, want %q", got, want)
	}
	two.s.RemoveLastHistory()
	if err := two.s.SaveHistory(); err != nil {
		t.Fatal(err)
	}
	// The newest two entries of the list of the second Session: b and y1.
	if got, want := fileLines(t, name), []string{"b", "y1"}; !slices.Equal(got, want) {
		t.Errorf("after SaveHistory the file holds %q, want %q", got, want)
	}
}

// TestAWriteReplacesAFileThatIsRead checks that a full write of the file
// renames its new file over the file while another Session reads it. A
// Session reads the file when it starts, without the lock. On Windows a
// file that is open cannot be renamed over unless it was opened with
// FILE_SHARE_DELETE, and os.Open does not give that. So on hail-win11 on
// 2026-12-06, the first cut of TestTwoProcessesKeepEveryLine failed with
// "Access is denied" in 2 of 6 runs, while the other process read the file
// as it started (backlog item 198). The reader keeps the file that it
// opened, as on Unix. os.Rename failed there too, with the file opened
// with FILE_SHARE_DELETE, so the rename asks for the POSIX semantics of
// Windows.
func TestAWriteReplacesAFileThatIsRead(t *testing.T) {
	t.Parallel()
	name := filepath.Join(t.TempDir(), "history")
	writeLines(t, name, 0o600, "a", "b")
	// The file is open as a Session that starts opens it to read it.
	f, err := openHistoryFile(name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	ty := newTypist(t, name, WithHistoryFileLimit(2))
	ty.line(t, "x1")
	if err := ty.s.HistoryErr(); err != nil {
		t.Fatalf("the cut after x1, while another Session reads the file: %v", err)
	}
	if got, want := fileLines(t, name), []string{"b", "x1"}; !slices.Equal(got, want) {
		t.Errorf("the file holds %q, want %q", got, want)
	}
	b, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	// The append of x1 went to the file that the reader opened, and the
	// cut then renamed a new file over it.
	if got, want := string(b), "a\nb\nx1\n"; got != want {
		t.Errorf("the reader read %q, want the file that it opened, %q", got, want)
	}
}

// TestTheModeOfTheHistoryFile checks the mode of the file after each kind of
// write. bash 5.3.20 made a new file 0600 under a umask of 022 and of 000.
// It kept the mode 0644 of a file that it appended to, and gave a file of
// mode 0644 the mode 0600 when it cut it to HISTFILESIZE and at history -w,
// because those write a new file (docs/PORT.md).
func TestTheModeOfTheHistoryFile(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" || runtime.GOOS == "plan9" || runtime.GOOS == "js" || runtime.GOOS == "wasip1" {
		t.Skipf("%s keeps no permission bits of Unix, so no mode was checked", runtime.GOOS)
	}
	for _, tc := range []struct {
		name string
		file []string // nil makes no file
		opts []Option
		save bool
		want fs.FileMode
	}{
		{"a new file", nil, nil, false, 0o600},
		{"an append to a file of 0644", []string{"a"}, nil, false, 0o644},
		{"a cut of a file of 0644", []string{"a", "b"}, []Option{WithHistoryFileLimit(2)}, false, 0o600},
		{"SaveHistory over a file of 0644", []string{"a"}, nil, true, 0o600},
		// The umask of a test is 022 or narrower, and does not narrow
		// the mode, as it does not in bash.
		{"a new file with a mode of the program", nil, []Option{WithHistoryFileMode(0o666)}, false, 0o666},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			name := filepath.Join(t.TempDir(), "history")
			if tc.file != nil {
				writeLines(t, name, 0o644, tc.file...)
			}
			ty := newTypist(t, name, tc.opts...)
			ty.line(t, "x1")
			if tc.save {
				if err := ty.s.SaveHistory(); err != nil {
					t.Fatal(err)
				}
			}
			info, err := os.Stat(name)
			if err != nil {
				t.Fatal(err)
			}
			if got := info.Mode().Perm(); got != tc.want {
				t.Errorf("the file is %04o, want %04o", got, tc.want)
			}
		})
	}
}

// TestAWriteWaitsForTheLock checks what a write does while another session
// holds the lock for longer than lockWait (D157). The line still goes into
// the file, as every append of bash goes in, and HistoryErr says that the
// lock did not come. SaveHistory writes nothing and says so. The cut waits
// for a write that gets the lock.
func TestAWriteWaitsForTheLock(t *testing.T) {
	t.Parallel()
	if !canLock {
		t.Skipf("%s has no lock, so no wait for one was checked", runtime.GOOS)
	}
	name := filepath.Join(t.TempDir(), "history")
	writeLines(t, name, 0o600, "a", "b", "c")
	unlock, err := lockHistory(name, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	ty := newTypist(t, name, WithHistoryFileLimit(2))
	began := time.Now()
	ty.line(t, "x1")
	if waited := time.Since(began); waited < lockWait {
		t.Errorf("the line was read after %v, want a wait of %v for the lock", waited, lockWait)
	}
	if err := ty.s.HistoryErr(); !errors.Is(err, ErrHistoryLocked) {
		t.Errorf("HistoryErr is %v, want %v", err, ErrHistoryLocked)
	}
	if got, want := fileLines(t, name), []string{"a", "b", "c", "x1"}; !slices.Equal(got, want) {
		t.Errorf("without the lock the file holds %q, want %q, appended and not cut", got, want)
	}
	if err := ty.s.SaveHistory(); !errors.Is(err, ErrHistoryLocked) {
		t.Errorf("SaveHistory without the lock gave %v, want %v", err, ErrHistoryLocked)
	}
	if got, want := fileLines(t, name), []string{"a", "b", "c", "x1"}; !slices.Equal(got, want) {
		t.Errorf("after SaveHistory without the lock the file holds %q, want %q", got, want)
	}
	unlock()
	ty.line(t, "x2")
	if err := ty.s.HistoryErr(); err != nil {
		t.Errorf("with the lock HistoryErr is %v", err)
	}
	if got, want := fileLines(t, name), []string{"x1", "x2"}; !slices.Equal(got, want) {
		t.Errorf("with the lock the file holds %q, want %q", got, want)
	}
	if _, err := os.Stat(lockName(name)); err != nil {
		t.Errorf("the lock file is gone: %v", err)
	}
	if w := idleWaiter(lockName(name)); w != nil {
		t.Errorf("a waiter for the lock is left after the lock came")
	}
}

// idleWaiter returns the waiter whose caller gave up on the lock file path,
// or nil.
func idleWaiter(path string) *lockWaiter {
	lockWaiters.Lock()
	defer lockWaiters.Unlock()
	return lockWaiters.idle[path]
}

// TestTheWaiterGetsTheLockAtOnce checks that a write that waits for the lock
// gets it as soon as the holder lets it go, in the queue of the system
// (D161). Before D161 a waiter tried every 10 milliseconds, so it got the
// lock 5 milliseconds after it was let go on the median, and a holder that
// took the lock again within that time kept it. The holder lets the lock go
// after a time that is not a multiple of 10 milliseconds and changes from
// round to round, so that a waiter that tries at times of its own seldom
// tries just then.
func TestTheWaiterGetsTheLockAtOnce(t *testing.T) {
	if !canLock {
		t.Skipf("%s has no lock, so no wait for one was checked", runtime.GOOS)
	}
	path := filepath.Join(t.TempDir(), ".history.lock")
	const rounds = 20
	waits := make([]time.Duration, 0, rounds)
	for i := range rounds {
		unlock, err := lockFile(path, 0o600, time.Second)
		if err != nil {
			t.Fatal(err)
		}
		got, errc, done := make(chan time.Time, 1), make(chan error, 1), make(chan struct{})
		go func() {
			defer close(done)
			unlock, err := lockFile(path, 0o600, 5*time.Second)
			if err != nil {
				errc <- err
				return
			}
			got <- time.Now()
			unlock()
		}()
		time.Sleep(21*time.Millisecond + time.Duration(i)*time.Millisecond/2)
		let := time.Now()
		unlock()
		select {
		case at := <-got:
			waits = append(waits, at.Sub(let))
		case err := <-errc:
			t.Fatalf("round %d: the waiter did not get the lock: %v", i, err)
		}
		<-done
	}
	slices.Sort(waits)
	median := waits[rounds/2]
	t.Logf("the waiter got the lock %v after it was let go on the median", median)
	if median > 2*time.Millisecond {
		t.Errorf("the waiter got the lock %v after it was let go on the median, want 2ms or less; the waits are %v", median, waits)
	}
}

// TestALateLockIsLetGo checks that a write that gave up on the lock leaves
// no lock taken when the holder lets it go later (D161). On Unix and AIX the
// call of the system that waits cannot be stopped, so its waiter gets the
// lock late, lets it go and closes its file. On Windows the request is
// cancelled before lockFile returns.
func TestALateLockIsLetGo(t *testing.T) {
	t.Parallel()
	if !canLock {
		t.Skipf("%s has no lock, so no late lock was checked", runtime.GOOS)
	}
	path := filepath.Join(t.TempDir(), ".history.lock")
	unlock, err := lockFile(path, 0o600, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lockFile(path, 0o600, 50*time.Millisecond); !errors.Is(err, ErrHistoryLocked) {
		t.Fatalf("while the lock is held lockFile gave %v, want %v", err, ErrHistoryLocked)
	}
	w := idleWaiter(path)
	unlock()
	if w != nil {
		select {
		case <-w.done:
		case <-time.After(5 * time.Second):
			t.Fatal("the waiter whose caller gave up did not end after the lock was let go")
		}
		if err := w.f.Close(); !errors.Is(err, os.ErrClosed) {
			t.Errorf("the waiter left its file open: a second close gave %v", err)
		}
		if idleWaiter(path) != nil {
			t.Error("the waiter is still in the list of idle waiters")
		}
	}
	began := time.Now()
	unlock, err = lockFile(path, 0o600, time.Second)
	if err != nil {
		t.Fatalf("after the late lock lockFile gave %v, want the lock", err)
	}
	unlock()
	if waited := time.Since(began); waited > 500*time.Millisecond {
		t.Errorf("the lock came %v after it was asked for, want it at once", waited)
	}
}

// TestAWaiterIsTakenOver checks lockInTurn with a lock of its own that comes
// when the test says (D161). A caller that gives up leaves its waiter in the
// queue, and the next caller on the same file takes it over, so that a lock
// that never comes costs one goroutine and one file. A late lock that no
// caller wants is let go, and one that a caller waits for goes to it.
func TestAWaiterIsTakenOver(t *testing.T) {
	t.Parallel()
	type fake struct {
		release        chan struct{}
		locks, unlocks atomic.Int32
		err            error
	}
	newFake := func(err error) *fake {
		return &fake{release: make(chan struct{}), err: err}
	}
	lockOf := func(fk *fake) (func(*os.File) error, func(*os.File) error) {
		lock := func(*os.File) error {
			fk.locks.Add(1)
			<-fk.release
			return fk.err
		}
		unlock := func(*os.File) error {
			fk.unlocks.Add(1)
			return nil
		}
		return lock, unlock
	}
	const short = 20 * time.Millisecond
	waitDone := func(t *testing.T, w *lockWaiter) {
		t.Helper()
		select {
		case <-w.done:
		case <-time.After(5 * time.Second):
			t.Fatal("the waiter did not end")
		}
		if err := w.f.Close(); !errors.Is(err, os.ErrClosed) {
			t.Errorf("the waiter left its file open: a second close gave %v", err)
		}
	}

	t.Run("a late lock that no caller wants is let go", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), ".history.lock")
		fk := newFake(nil)
		lock, unlock := lockOf(fk)
		for i := range 2 {
			if _, err := lockInTurn(path, 0o600, short, lock, unlock); !errors.Is(err, ErrHistoryLocked) {
				t.Fatalf("call %d gave %v, want %v", i+1, err, ErrHistoryLocked)
			}
		}
		if n := fk.locks.Load(); n != 1 {
			t.Errorf("the two calls asked for the lock %d times, want once: the second takes over the waiter of the first", n)
		}
		w := idleWaiter(path)
		if w == nil {
			t.Fatal("no waiter waits after the calls gave up")
		}
		close(fk.release)
		waitDone(t, w)
		if n := fk.unlocks.Load(); n != 1 {
			t.Errorf("the late lock was let go %d times, want once", n)
		}
		if idleWaiter(path) != nil {
			t.Error("the waiter is still in the list of idle waiters")
		}
		unlockFn, err := lockInTurn(path, 0o600, time.Second, lock, unlock)
		if err != nil {
			t.Fatalf("after the late lock went, lockInTurn gave %v", err)
		}
		unlockFn()
		if n, m := fk.locks.Load(), fk.unlocks.Load(); n != 2 || m != 2 {
			t.Errorf("the lock was asked for %d times and let go %d times, want 2 and 2", n, m)
		}
	})

	t.Run("a late lock goes to the caller that waits", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), ".history.lock")
		fk := newFake(nil)
		lock, unlock := lockOf(fk)
		if _, err := lockInTurn(path, 0o600, short, lock, unlock); !errors.Is(err, ErrHistoryLocked) {
			t.Fatalf("the first call gave %v, want %v", err, ErrHistoryLocked)
		}
		w := idleWaiter(path)
		if w == nil {
			t.Fatal("no waiter waits after the first call gave up")
		}
		time.AfterFunc(short, func() { close(fk.release) })
		unlockFn, err := lockInTurn(path, 0o600, 5*time.Second, lock, unlock)
		if err != nil {
			t.Fatalf("the second call gave %v, want the lock", err)
		}
		if n := fk.unlocks.Load(); n != 0 {
			t.Errorf("the lock was let go %d times before the caller had it", n)
		}
		unlockFn()
		waitDone(t, w)
		if n, m := fk.locks.Load(), fk.unlocks.Load(); n != 1 || m != 1 {
			t.Errorf("the lock was asked for %d times and let go %d times, want 1 and 1", n, m)
		}
	})

	t.Run("an error of the lock is returned", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), ".history.lock")
		fk := newFake(errors.New("no lock here"))
		close(fk.release)
		lock, unlock := lockOf(fk)
		_, err := lockInTurn(path, 0o600, 5*time.Second, lock, unlock)
		if err == nil || errors.Is(err, ErrHistoryLocked) || !strings.Contains(err.Error(), "no lock here") {
			t.Errorf("lockInTurn gave %v, want the error of the lock", err)
		}
		if idleWaiter(path) != nil {
			t.Error("a waiter is left after an error")
		}
	})
}

// TestAFileReadInPartTakesAnAppend checks that a file that could not be read
// in full still takes an append, which destroys nothing, and refuses a full
// write, which would write the shorter list over it (D21, D157).
func TestAFileReadInPartTakesAnAppend(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" || runtime.GOOS == "plan9" || runtime.GOOS == "js" || runtime.GOOS == "wasip1" {
		t.Skipf("%s has no mode that lets a file be written and not read, so nothing was checked", runtime.GOOS)
	}
	name := filepath.Join(t.TempDir(), "history")
	writeLines(t, name, 0o200, "a", "b")
	ty := newTypist(t, name, WithHistoryFileLimit(1))
	if ty.s.HistoryErr() == nil {
		t.Skip("the file of mode 0200 could be read, as it can by root, so nothing was checked")
	}
	ty.line(t, "x1")
	if err := ty.s.SaveHistory(); err == nil || !strings.Contains(err.Error(), "not read in full") {
		t.Errorf("SaveHistory gave %v, want a refusal", err)
	}
	if err := os.Chmod(name, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, want := fileLines(t, name), []string{"a", "b", "x1"}; !slices.Equal(got, want) {
		t.Errorf("the file holds %q, want %q", got, want)
	}
}

// TestOnlyNewEntriesAreAppended checks which entries an append writes: those
// that went into the history since the last write, and none that went out
// again before it (D159).
func TestOnlyNewEntriesAreAppended(t *testing.T) {
	t.Parallel()
	name := filepath.Join(t.TempDir(), "history")
	writeLines(t, name, 0o600, "a")
	ty := newTypist(t, name)
	ty.s.AddHistory("added")
	ty.s.AddHistory("removed")
	ty.s.RemoveLastHistory()
	ty.line(t, "x1")
	ty.line(t, "x2")
	if got, want := fileLines(t, name), []string{"a", "added", "x1", "x2"}; !slices.Equal(got, want) {
		t.Errorf("the file holds %q, want %q", got, want)
	}
	ty.s.AddHistory("cleared")
	ty.s.ClearHistory()
	ty.s.AddHistory("y1")
	ty.line(t, "y2")
	if got, want := fileLines(t, name), []string{"a", "added", "x1", "x2", "y1", "y2"}; !slices.Equal(got, want) {
		t.Errorf("after ClearHistory the file holds %q, want %q", got, want)
	}
	// Without WithHistoryDuplicates, a line that is in the history moves
	// to the end, and its earlier copy goes. A copy that was not appended
	// yet is not appended, and one in the file stays there.
	ty.s.AddHistory("z")
	if err := ty.s.Set(WithHistoryDuplicates(false)); err != nil {
		t.Fatal(err)
	}
	ty.s.AddHistory("z")
	ty.s.AddHistory("y2")
	ty.line(t, "z2")
	if got, want := fileLines(t, name), []string{"a", "added", "x1", "x2", "y1", "y2", "z", "y2", "z2"}; !slices.Equal(got, want) {
		t.Errorf("without duplicates the file holds %q, want %q", got, want)
	}
}

// TestAPrivateModeGetsAListOfItsOwn checks the access control list that a
// history file gets on Windows (D157). A mode that gives nothing to the
// group and to others is private, and gets a list, in SDDL, that allows the
// user, SYSTEM and Administrators, as a file under the profile got in the
// measurement of "Known departures from the C code" in docs/PORT.md, and
// that the list of the folder does not reach. Every system runs this,
// because it makes no system call. sys_windows_test.go reads the list back
// from a file on Windows.
func TestAPrivateModeGetsAListOfItsOwn(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		mode fs.FileMode
		want bool
	}{
		{0o600, true}, {0o400, true}, {0o700, true},
		{0o640, false}, {0o604, false}, {0o644, false}, {0o666, false}, {0o610, false}, {0o601, false},
	} {
		if got := privateMode(tc.mode); got != tc.want {
			t.Errorf("privateMode(%04o) is %t, want %t", tc.mode, got, tc.want)
		}
	}
	const user = "S-1-5-21-1004336348-1177238915-682003330-1001"
	want := "D:P(A;;FA;;;" + user + ")(A;;FA;;;SY)(A;;FA;;;BA)"
	if got := privateSDDL(user); got != want {
		t.Errorf("privateSDDL(%q) is %q, want %q", user, got, want)
	}
}
