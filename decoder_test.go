package rline

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/xo/rline/internal/pin"
	"github.com/xo/rline/internal/text"
	"github.com/xo/rline/key"
)

// --------------------------------------------------------------------------
// decoder_test.go

// --------------------------------------------------------------------------
// decoder_test.go

const (
	// ttyCorpusPath holds the key codes that the C code decoded.
	ttyCorpusPath = "testdata/tty.txt"

	// ttyProbePath is where tools/build-probe-tty.sh puts the probe.
	ttyProbePath = ".build/probe-tty"
)

// idleReader is a byteReader over a fixed slice of bytes. Once the bytes run
// out it always reports that nothing arrived, which is what a terminal with
// no one typing at it looks like to the decoder.
//
// The probe does the same on the C side, with an empty pipe. It must not use
// a source that is always at end of file, because the C code clears the byte
// it was asked for before it reads, so a read that happens and fails answers
// with a zero where a terminal that stayed quiet leaves the byte alone.
type idleReader struct {
	bytes []byte
	pos   int
}

func (r *idleReader) readByte(_ time.Duration) (byte, bool) {
	if r.pos >= len(r.bytes) {
		return 0, false
	}
	b := r.bytes[r.pos]
	r.pos++
	return b, true
}

// TestDecoderPort replays every recorded decode and checks that the Go port
// answers the same.
func TestDecoderPort(t *testing.T) {
	if *update {
		regenerateTTY(t)
	}
	b, err := os.ReadFile(ttyCorpusPath)
	if err != nil {
		t.Fatalf("reading the corpus: %v (run tools/build-probe-tty.sh, then go test -update)", err)
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	// A floor would let the corpus shrink. These tests are driven by the
	// corpus rather than replaying a script against it, so a line that goes
	// missing is one case fewer checked and nothing else: measured by
	// deleting a line from the middle and watching the suite stay green.
	// The exact count is the smallest thing that notices, and changing it is
	// a deliberate edit beside the corpus it describes.
	if len(lines) != 7175 {
		t.Fatalf("testdata/tty.txt holds %d lines, want %d: a corpus that changed size "+
			"was either regenerated on purpose, in which case set this number, "+
			"or lost lines, in which case it now checks less than it says",
			len(lines), 7175)
	}
	counts := make(map[string]int, 8)
	var delta strings.Builder
	for i, line := range lines {
		kind, diff := checkTTYLine(t, line)
		counts[kind]++
		if diff != "" {
			fmt.Fprintf(&delta, "%d: %s\n", i+1, diff)
		}
	}
	ttyCompareDelta(t, delta.String())
	for _, kind := range []string{"vt", "xterm", "ss3", "code", "keys", "escresp"} {
		if counts[kind] == 0 {
			t.Errorf("the corpus holds no %s cases", kind)
		}
	}
	t.Logf("checked %d decodes: %v", len(lines), counts)
}

// ttyDeltaPath holds the cases where the port decodes differently from the C
// on purpose: DEL stays a key of its own (D42), and an escape before a byte
// that starts no sequence is the Escape key, followed by that byte (D46).
// Each line is the line of the corpus and what differs.
const ttyDeltaPath = "testdata/tty-delta.txt"

// ttyCompareDelta checks that the decodes that differ from the C are the ones
// that ttyDeltaPath lists, no more and no fewer.
func ttyCompareDelta(t *testing.T, got string) {
	t.Helper()
	compareDelta(t, ttyDeltaPath, "TestDecoderPort", got)
}

// compareDelta checks that the lines where the port differs from a corpus of
// the C are the ones that the delta file at path lists, no more and no fewer.
// With -update it writes them, and the change to the file is then read before
// it is kept. test names the test that -update runs.
func compareDelta(t *testing.T, path, test, got string) {
	t.Helper()
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatalf("writing %s: %v", path, err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v (run go test -run %s -update)", path, err, test)
	}
	gotLines := strings.SplitAfter(got, "\n")
	wantLines := strings.SplitAfter(string(want), "\n")
	shown := 0
	for i := 0; i < max(len(gotLines), len(wantLines)) && shown < maxReported; i++ {
		var g, w string
		if i < len(gotLines) {
			g = gotLines[i]
		}
		if i < len(wantLines) {
			w = wantLines[i]
		}
		if g != w {
			t.Errorf("the lines that differ from the C changed. See %s.\n got %q\nwant %q", path, g, w)
			shown++
		}
	}
}

// checkTTYLine checks one recorded case. It returns the kind of case, and a
// description of the difference, or an empty string when the port agrees.
func checkTTYLine(t *testing.T, line string) (string, string) {
	t.Helper()
	f := strings.Fields(line)
	if len(f) == 0 {
		return "", "empty line"
	}
	switch f[0] {
	case "vt":
		num, want := mustInt(t, f[1]), mustCode(t, f[2])
		if got := decodeVT(uint32(num)); got != want {
			return f[0], fmt.Sprintf("decodeVT(%d) = %08x, want %08x", num, got, want)
		}
	case "xterm", "ss3":
		final, want := mustHex(t, f[1])[0], mustCode(t, f[2])
		got := decodeXterm(final)
		if f[0] == "ss3" {
			got = decodeSS3(final)
		}
		if got != want {
			return f[0], fmt.Sprintf("decode%s(%02x) = %08x, want %08x", f[0], final, got, want)
		}
	case "code":
		code := mustCode(t, f[1])
		wantASCII, wantChar := mustInt(t, f[2]) == 1, mustHex(t, f[3])[0]
		wantUni, wantRune := mustInt(t, f[4]) == 1, mustCode(t, f[5])
		wantVirt, wantMod := mustInt(t, f[6]) == 1, mustCode(t, f[7])
		if gotChar, gotOK := code.ASCIIChar(); gotOK != wantASCII || gotChar != wantChar {
			return f[0], fmt.Sprintf("ASCIIChar(%08x) = (%02x, %v), want (%02x, %v)",
				code, gotChar, gotOK, wantChar, wantASCII)
		}
		if gotRune, gotOK := code.Unicode(); gotOK != wantUni || key.Code(gotRune) != wantRune {
			return f[0], fmt.Sprintf("Unicode(%08x) = (%08x, %v), want (%08x, %v)",
				code, gotRune, gotOK, wantRune, wantUni)
		}
		if got := code.IsVirtKey(); got != wantVirt {
			return f[0], fmt.Sprintf("IsVirtKey(%08x) = %v, want %v", code, got, wantVirt)
		}
		if got := modifyCode(code); got != wantMod {
			return f[0], fmt.Sprintf("modifyCode(%08x) = %08x, want %08x", code, got, wantMod)
		}
	case "keys":
		in, utf8 := mustHex(t, f[1]), mustInt(t, f[2]) == 1
		want := make([]key.Code, 0, len(f)-3)
		for _, field := range f[3:] {
			want = append(want, mustCode(t, field))
		}
		got := decodeKeys(in, utf8)
		if len(got) != len(want) {
			return f[0], fmt.Sprintf("decoded %d keys %s, want %d keys %s",
				len(got), showCodes(got), len(want), showCodes(want))
		}
		for i := range got {
			if got[i] != want[i] {
				return f[0], fmt.Sprintf("key %d is %08x, want %08x (got %s, want %s)",
					i, got[i], want[i], showCodes(got), showCodes(want))
			}
		}
	case "escresp":
		in, start := mustHex(t, f[1]), mustHex(t, f[2])[0]
		finalST, max := mustInt(t, f[3]) == 1, mustInt(t, f[4])
		wantOK, wantBuf, wantRest := mustInt(t, f[5]) == 1, f[6], f[7]
		term := newDecoder(&idleReader{bytes: in})
		term.setEscDelay(0, 0)
		got, ok := term.readEscResponse(start, finalST, max)
		if ok != wantOK {
			return f[0], fmt.Sprintf("readEscResponse reported %v, want %v", ok, wantOK)
		}
		// The C code fills its buffer as it goes and only terminates it when
		// it succeeds, so what is in there after a failure is not a string at
		// all and no caller may read it. The port returns nothing instead, so
		// the answer is only compared when the call succeeded.
		if ok {
			if h := hexOrDash([]byte(got)); h != wantBuf {
				return f[0], fmt.Sprintf("readEscResponse gave %s, want %s", h, wantBuf)
			}
		} else if got != "" {
			return f[0], fmt.Sprintf("readEscResponse failed but gave %q, want nothing", got)
		}
		// Whatever is left unread, which records the bytes put back.
		var rest []byte
		for range ttyPushMax {
			b, more := term.readByte(0)
			if !more {
				break
			}
			rest = append(rest, b)
		}
		if h := hexOrDash(rest); h != wantRest {
			return f[0], fmt.Sprintf("readEscResponse left %s unread, want %s", h, wantRest)
		}
	default:
		return f[0], "unknown kind of case"
	}
	return f[0], ""
}

// decodeKeys reads every key that in decodes to. The probe stops after
// sixteen, so this does too.
func decodeKeys(in []byte, utf8 bool) []key.Code {
	term := newDecoder(&idleReader{bytes: in})
	term.isUTF8 = utf8
	// The probe sets both waits to zero, because its input is already there
	// and nothing ever has to be waited for.
	term.setEscDelay(0, 0)
	out := make([]key.Code, 0, 4)
	for range 16 {
		code, ok := term.readTimeout(0)
		if !ok {
			break
		}
		out = append(out, code)
	}
	return out
}

// showCodes renders a list of key codes for a failure message.
func showCodes(codes []key.Code) string {
	if len(codes) == 0 {
		return "(none)"
	}
	parts := make([]string, len(codes))
	for i, c := range codes {
		parts[i] = fmt.Sprintf("%08x", uint32(c))
	}
	return "[" + strings.Join(parts, " ") + "]"
}

// mustCode reads a key code field, which the probe prints as eight hex
// digits.
func mustCode(t *testing.T, s string) key.Code {
	t.Helper()
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		t.Fatalf("reading key code %q: %v", s, err)
	}
	return key.Code(v)
}

// regenerateTTY runs the C probe and writes the corpus.
func regenerateTTY(t *testing.T) {
	t.Helper()
	if _, err := os.Stat(ttyProbePath); err != nil {
		t.Fatalf("no probe at %s: run tools/build-probe-tty.sh", ttyProbePath)
	}
	if err := pin.Check(ttyProbePath); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(ttyProbePath).Output()
	if err != nil {
		t.Fatalf("running the probe: %v", err)
	}
	if err := os.WriteFile(ttyCorpusPath, out, 0o644); err != nil {
		t.Fatalf("writing %s: %v", ttyCorpusPath, err)
	}
	t.Logf("wrote %s: %d bytes", ttyCorpusPath, len(out))
}

// --------------------------------------------------------------------------
// ttyread_test.go

// TestDecoderPushedCodeComesBackUnchanged checks that a key pushed back is
// returned exactly as it was given.
//
// A key read from the terminal goes through modifyCode, which rewrites
// several of them. A key pushed back has been through that already, so
// running it through a second time would change it again. key.Rubout shows
// the difference, because modifyCode turns it into key.Backspace.
func TestDecoderPushedCodeComesBackUnchanged(t *testing.T) {
	t.Parallel()
	term := newDecoder(&idleReader{})
	term.pushCode(key.Rubout)
	got, ok := term.readTimeout(0)
	if !ok {
		t.Fatal("reading a pushed back key found nothing")
	}
	if got != key.Rubout {
		t.Errorf("a pushed back key came back as %08x, want %08x", got, key.Rubout)
	}
	if _, ok := term.readTimeout(0); ok {
		t.Error("a second read found a key where there should be none")
	}
}

// TestDecoderPushedCodesAreReadInReverse records that the code buffer is a stack,
// so the key pushed last is read first.
func TestDecoderPushedCodesAreReadInReverse(t *testing.T) {
	t.Parallel()
	term := newDecoder(&idleReader{})
	term.pushCode(key.Up)
	term.pushCode(key.Down)
	for i, want := range []key.Code{key.Down, key.Up} {
		got, ok := term.readTimeout(0)
		if !ok {
			t.Fatalf("read %d found nothing", i)
		}
		if got != want {
			t.Errorf("read %d gave %08x, want %08x", i, got, want)
		}
	}
}

// TestDecoderPushbackStopsAtTheLimit checks that neither buffer grows without
// bound. Anything past the limit is dropped, as in the C code.
func TestDecoderPushbackStopsAtTheLimit(t *testing.T) {
	t.Parallel()
	term := newDecoder(&idleReader{})
	for range ttyPushMax + 10 {
		term.pushByte('x')
		term.pushCode(key.Up)
	}
	if got := len(term.pushedBytes); got != ttyPushMax {
		t.Errorf("the byte buffer holds %d, want %d", got, ttyPushMax)
	}
	if got := len(term.pushedCodes); got != ttyPushMax {
		t.Errorf("the code buffer holds %d, want %d", got, ttyPushMax)
	}
}

// TestDecoderReadEndsAtKeyNone checks the blocking read, which returns key.None
// once the input is finished.
func TestDecoderReadEndsAtKeyNone(t *testing.T) {
	t.Parallel()
	term := newDecoder(&idleReader{bytes: []byte("hi")})
	for _, want := range []key.Code{'h', 'i', key.None} {
		if got := term.read(); got != want {
			t.Errorf("read gave %08x, want %08x", got, want)
		}
	}
}

// TestEscInitialFigures checks the wait that tells the Escape key from the
// start of a sequence.
//
// The figures are named here rather than recomputed, and the system is an
// argument rather than runtime.GOOS, so that every run checks every figure.
// The arrangement this replaced could not: it rebuilt the same branch to
// decide what to expect, so a Linux run compared 100ms against 100ms and
// never looked at the 200 — and it sat in a file tagged unix && !aix, so
// Windows ran neither figure at all. Both halves were measured: ken-mba
// changed the 200 to 300 and only a Mac failed, and windows-vm found the
// same mutation produced "no tests to run" on Windows.
//
// The rows are figures, not branches, and nothing else here holds that
// distinction: a case added for a system no row names passes every row and
// the bound below as well. Measured, by giving escInitialFor a netbsd case
// returning 150ms — this test passed, and so did the rest of the package. So
// a new branch needs a new row, and until it has one it is unchecked. Five
// rows means five figures are checked, not that every system is.
func TestEscInitialFigures(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		goos string
		want time.Duration
	}{
		{"darwin", 200 * time.Millisecond},
		{"linux", 100 * time.Millisecond},
		{"windows", 100 * time.Millisecond},
		{"freebsd", 100 * time.Millisecond},
		{"solaris", 100 * time.Millisecond},
	} {
		if got := escInitialFor(tt.goos); got != tt.want {
			t.Errorf("escInitialFor(%q) = %v, want %v", tt.goos, got, tt.want)
		}
	}
	// The figure this machine will actually use has to be one setEscDelay
	// would accept, which the table above does not say.
	if d := defaultEscInitial(); d < 50*time.Millisecond || d > escDelayMax {
		t.Errorf("the initial escape wait on %s is %v", runtime.GOOS, d)
	}
}

// TestDecoderSetEscDelay checks that the waits can be changed, which the timing
// tests will need once a clock can be injected.
func TestDecoderSetEscDelay(t *testing.T) {
	t.Parallel()
	term := newDecoder(&idleReader{})
	if term.escInitialTimeout != defaultEscInitial() || term.escTimeout != defaultEscTimeout {
		t.Fatalf("a new tty waits %v and %v, want %v and %v",
			term.escInitialTimeout, term.escTimeout,
			defaultEscInitial(), defaultEscTimeout)
	}
	term.setEscDelay(5*time.Millisecond, time.Millisecond)
	if term.escInitialTimeout != 5*time.Millisecond || term.escTimeout != time.Millisecond {
		t.Errorf("after setEscDelay the tty waits %v and %v, want 5ms and 1ms",
			term.escInitialTimeout, term.escTimeout)
	}
}

// TestDecoderDecodesAcrossReads checks that a sequence split over several reads
// still decodes as one key. The terminal delivers bytes as they arrive, so
// the decoder cannot assume a whole sequence is ready at once.
func TestDecoderDecodesAcrossReads(t *testing.T) {
	t.Parallel()
	term := newDecoder(&idleReader{bytes: []byte("\x1b[1;5A")})
	term.setEscDelay(0, 0)
	got, ok := term.readTimeout(0)
	if !ok {
		t.Fatal("no key decoded")
	}
	if want := key.Up | key.ModCtrl; got != want {
		t.Errorf("decoded %08x, want %08x", got, want)
	}
}

// TestAConsoleAltKeySendsAnEscape checks that a key of a Windows console
// typed with Alt becomes an escape and then the key without Alt, as a Unix
// terminal sends it, and that the decoder reads it back as Esc and the key.
// readline reads that as Meta. The C sent ESC [ 98 ; 3 u for Alt+b, which
// decodes to one key that no keymap binds (backlog item 190).
func TestAConsoleAltKeySendsAnEscape(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		mods  key.Code
		code  uint32
		bytes string
		keys  []key.Code
	}{
		{"Alt+b", key.ModAlt, 'b', "\x1bb", []key.Code{key.Esc, 'b'}},
		{"Alt+Shift+B", key.ModAlt | key.ModShift, 'B', "\x1bB", []key.Code{key.Esc, 'B'}},
		{"Ctrl+Alt+b", key.ModAlt | key.ModCtrl, 0x02, "\x1b\x02", []key.Code{key.Esc, key.CtrlB}},
		{"Alt+Enter", key.ModAlt, uint32(key.Enter), "\x1b\r", []key.Code{key.Esc, key.Enter}},
		{"Alt+é", key.ModAlt, 'é', "\x1bé", []key.Code{key.Esc, 'é'}},
		{"Alt+Shift+É", key.ModAlt | key.ModShift, 'É', "\x1bÉ", []key.Code{key.Esc, 'É'}},
		{"b with no Alt", 0, 'b', "b", []key.Code{'b'}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := consoleKeySequence(tc.mods, tc.code)
			if got != tc.bytes {
				t.Fatalf("consoleKeySequence gave %q, want %q", got, tc.bytes)
			}
			term := newDecoder(&idleReader{bytes: []byte(got)})
			term.setEscDelay(0, 0)
			var keys []key.Code
			for range 4 {
				code, ok := term.readTimeout(0)
				if !ok {
					break
				}
				keys = append(keys, code)
			}
			if !slices.Equal(keys, tc.keys) {
				t.Errorf("the bytes %q decoded to %s, want %s", got, showCodes(keys), showCodes(tc.keys))
			}
		})
	}
}

// TestAConsoleAltKeyRunsAMetaCommand checks the whole way from the bytes of
// a key of a Windows console typed with Alt to readline's command for it:
// M-b moves back a word and M-d kills a word.
func TestAConsoleAltKeyRunsAMetaCommand(t *testing.T) {
	t.Parallel()
	altB := consoleKeySequence(key.ModAlt, 'b')
	altD := consoleKeySequence(key.ModAlt, 'd')
	for _, tc := range []struct {
		name, keys, want string
		cursor           int
	}{
		{"M-b", "abc def" + altB + "X" + kEnter, "abc Xdef", 5},
		{"M-d", "abc def" + kCtrlA + altD + kEnter, " def", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, cursor := feed(t, tc.keys)
			if got != tc.want || cursor != tc.cursor {
				t.Errorf("the line is %q with the cursor at %d, want %q at %d", got, cursor, tc.want, tc.cursor)
			}
		})
	}
}

// --------------------------------------------------------------------------
// winkey_test.go

const (
	// winKeyCorpusPath holds the sequences the C code pushes for a Windows
	// key event, and the keys they decode back to.
	winKeyCorpusPath = "testdata/wintty.txt"

	// winKeyProbePath is where tools/build-probe-wintty.sh puts the probe.
	winKeyProbePath = ".build/probe-wintty"
)

// TestWinKeyPort replays the Windows key encoding and checks that the Go port
// pushes the same bytes and reads back the same keys.
//
// This runs on every system, not only on Windows. The functions being checked
// sit above the part of tty.c that is compiled per system, so the C side
// could be recorded here, and the Go side has no build tag either. Only
// fetching a key event from the console needs Windows, and that part is in
// ttydev_windows.go where no corpus can reach it.
func TestWinKeyPort(t *testing.T) {
	if *update {
		regenerateWinKey(t)
	}
	b, err := os.ReadFile(winKeyCorpusPath)
	if err != nil {
		t.Fatalf("reading the corpus: %v (run tools/build-probe-wintty.sh, then go test -update)", err)
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	// A floor would let the corpus shrink. This test is driven by the corpus
	// rather than replaying a script against it, so a line that goes missing
	// is one case fewer checked and nothing else. The exact count is the
	// smallest thing that notices, and changing it is a deliberate edit
	// beside the corpus it describes.
	if len(lines) != 552 {
		t.Fatalf("testdata/wintty.txt holds %d lines, want %d: a corpus that changed size was "+
			"either regenerated on purpose, in which case set this number, or "+
			"lost lines, in which case it now checks less than it says",
			len(lines), 552)
	}
	counts := make(map[string]int, 8)
	bad := 0
	for i, line := range lines {
		kind, diff := checkWinKeyLine(t, line)
		counts[kind]++
		if diff == "" {
			continue
		}
		bad++
		if bad <= maxReported {
			t.Errorf("%s:%d: %s\n  %s", winKeyCorpusPath, i+1, diff, line)
		}
	}
	if bad > maxReported {
		t.Errorf("%d differences in total, %d shown", bad, maxReported)
	}
	for _, kind := range []string{"csimods", "pushvt", "pushxterm", "pushuni"} {
		if counts[kind] == 0 {
			t.Errorf("the corpus holds no %s cases", kind)
		}
	}
	t.Logf("checked %d cases: %v", len(lines), counts)
}

// checkWinKeyLine checks one recorded case.
func checkWinKeyLine(t *testing.T, line string) (string, string) {
	t.Helper()
	f := strings.Fields(line)
	if len(f) == 0 {
		return "", "empty line"
	}
	if f[0] == "csimods" {
		mods, want := mustCode(t, f[1]), mustInt(t, f[2])
		if got := csiMods(mods); got != uint32(want) {
			return f[0], fmt.Sprintf("csiMods(%08x) = %d, want %d", mods, got, want)
		}
		return f[0], ""
	}

	mods := mustCode(t, f[1])
	term := newDecoder(&idleReader{})
	term.setEscDelay(0, 0)
	var what string
	switch f[0] {
	case "pushvt":
		vtcode := mustInt(t, f[2])
		what = fmt.Sprintf("pushCSIVT(%08x, %d)", mods, vtcode)
		term.pushCSIVT(mods, uint32(vtcode))
	case "pushxterm":
		xcode := mustHex(t, f[2])[0]
		what = fmt.Sprintf("pushCSIXterm(%08x, %q)", mods, xcode)
		term.pushCSIXterm(mods, xcode)
	case "pushuni":
		code, err := strconv.ParseUint(f[2], 16, 32)
		if err != nil {
			t.Fatalf("reading a code point %q: %v", f[2], err)
		}
		what = fmt.Sprintf("pushCSIUnicode(%08x, %x)", mods, code)
		term.pushCSIUnicode(mods, uint32(code))
	default:
		return f[0], "unknown kind of case"
	}

	// The bytes, in the order the decoder will read them.
	pushed := make([]byte, 0, len(term.pushedBytes))
	for _, v := range slices.Backward(term.pushedBytes) {
		pushed = append(pushed, v)
	}
	if got, want := hexOrDash(pushed), f[3]; got != want {
		return f[0], fmt.Sprintf("%s pushed %s, want %s", what, got, want)
	}

	// And what those bytes decode back to, which is what the edit loop sees.
	var got []key.Code
	for range 8 {
		code, ok := term.readTimeout(0)
		if !ok {
			break
		}
		got = append(got, code)
	}
	want := make([]key.Code, 0, len(f)-4)
	for _, field := range f[4:] {
		c := mustCode(t, field)
		// The C turns DEL into backspace, and rline keeps it DEL (D42).
		if f[0] == "pushuni" && f[2] == "7f" && c.NoMods() == key.Backspace {
			c = key.Rubout | c.Mods()
		}
		want = append(want, rlineKey(c))
	}
	// The probe pushes every letter, and Windows sends neither of these for
	// a key. ESC [ 1 ; 1 I and ESC [ 1 ; 1 O are the focus notifications for
	// rline (D68).
	if f[0] == "pushxterm" && mustCode(t, f[1]) == 0 {
		switch f[2] {
		case "49":
			want = []key.Code{keyFocusIn}
		case "4f":
			want = []key.Code{keyFocusOut}
		}
	}
	if len(got) != len(want) {
		return f[0], fmt.Sprintf("%s decoded to %s, want %s", what, showCodes(got), showCodes(want))
	}
	for i := range got {
		if got[i] != want[i] {
			return f[0], fmt.Sprintf("%s decoded to %s, want %s", what, showCodes(got), showCodes(want))
		}
	}
	return f[0], ""
}

// regenerateWinKey runs the C probe and writes the corpus.
func regenerateWinKey(t *testing.T) {
	t.Helper()
	if _, err := os.Stat(winKeyProbePath); err != nil {
		t.Fatalf("no probe at %s: run tools/build-probe-wintty.sh", winKeyProbePath)
	}
	if err := pin.Check(winKeyProbePath); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(winKeyProbePath).Output()
	if err != nil {
		t.Fatalf("running the probe: %v", err)
	}
	if err := os.WriteFile(winKeyCorpusPath, out, 0o644); err != nil {
		t.Fatalf("writing %s: %v", winKeyCorpusPath, err)
	}
	t.Logf("wrote %s: %d bytes", winKeyCorpusPath, len(out))
}

// --------------------------------------------------------------------------
// ttyfuzz_test.go

// Differential fuzzing of the escape decoder.
//
// The recorded corpus only holds sequences somebody thought to write down.
// This generates them instead, and asks the C decoder and the Go one the same
// question. A difference is a failure: unlike the width tables, where the two
// disagree on purpose, there is no reason for these two to answer differently.
//
// The C side runs as a server rather than once per input, because starting a
// process for every input would make this too slow to be worth running.

const (
	// fuzzProbePath is where tools/build-probe-ttyfuzz.sh puts the server.
	fuzzProbePath = ".build/probe-ttyfuzz"

	// fuzzMaxCase is the longest input the C side accepts. Anything longer is
	// left alone rather than half compared.
	fuzzMaxCase = 4096

	// fuzzMaxKeys is the most keys read from one input, which both sides cap
	// at the same number.
	fuzzMaxKeys = 4096
)

// cDecoder drives the C escape decoder in another process.
//
// Commands go out on the process's file descriptor 3 rather than its standard
// input, because the decoder asks FIONREAD about descriptor 0 to decide
// whether terminal input is waiting, and commands sitting there would make it
// believe there was.
type cDecoder struct {
	mu   sync.Mutex
	cmd  *exec.Cmd
	send *os.File
	recv *bufio.Reader
}

// startCDecoder starts the C decoder. It reports false when the probe has not
// been built, which is not a failure: the seed corpus still runs on the Go
// side alone in that case.
func startCDecoder(tb testing.TB) (*cDecoder, bool) {
	tb.Helper()
	if _, err := os.Stat(fuzzProbePath); err != nil {
		return nil, false
	}
	cmdRead, cmdWrite, err := os.Pipe()
	if err != nil {
		tb.Fatalf("making the command pipe: %v", err)
	}
	cmd := exec.Command(fuzzProbePath)
	// ExtraFiles starts at descriptor 3, which is where the probe looks.
	cmd.ExtraFiles = []*os.File{cmdRead}
	cmd.Stderr = os.Stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		tb.Fatalf("taking the output: %v", err)
	}
	if err := cmd.Start(); err != nil {
		tb.Fatalf("starting %s: %v", fuzzProbePath, err)
	}
	_ = cmdRead.Close()
	d := &cDecoder{cmd: cmd, send: cmdWrite, recv: bufio.NewReader(out)}
	tb.Cleanup(func() {
		_ = d.send.Close()
		_ = d.cmd.Wait()
	})
	return d, true
}

// decode asks the C decoder what a stream of bytes turns into.
func (d *cDecoder) decode(tb testing.TB, utf8 bool, in []byte) []key.Code {
	tb.Helper()
	d.mu.Lock()
	defer d.mu.Unlock()

	flag := '0'
	if utf8 {
		flag = '1'
	}
	body := "-"
	if len(in) > 0 {
		body = hex.EncodeToString(in)
	}
	if _, err := fmt.Fprintf(d.send, "%c %s\n", flag, body); err != nil {
		tb.Fatalf("sending a case to the C decoder: %v", err)
	}
	line, err := d.recv.ReadString('\n')
	if err != nil {
		if err == io.EOF {
			tb.Fatalf("the C decoder stopped; it may have crashed on %x", in)
		}
		tb.Fatalf("reading the answer: %v", err)
	}
	line = strings.TrimRight(line, "\n")
	if line == "!write-failed" {
		tb.Fatalf("the C decoder could not take a case of %d bytes", len(in))
	}
	if line == "" {
		return nil
	}
	fields := strings.Fields(line)
	out := make([]key.Code, 0, len(fields))
	for _, f := range fields {
		v, err := strconv.ParseUint(f, 16, 32)
		if err != nil {
			tb.Fatalf("reading a key code %q: %v", f, err)
		}
		out = append(out, key.Code(v))
	}
	return out
}

// goDecode reads every key that in turns into, with the same cap the C side
// uses.
func goDecode(utf8 bool, in []byte) []key.Code {
	term := newDecoder(&idleReader{bytes: in})
	term.isUTF8 = utf8
	// Both waits are zero, so nothing is waited for and the answer depends
	// only on the bytes.
	term.setEscDelay(0, 0)
	var out []key.Code
	for range fuzzMaxKeys {
		code, ok := term.readTimeout(0)
		if !ok {
			break
		}
		out = append(out, code)
	}
	return out
}

// FuzzEscapeDecoder compares the Go escape decoder against the C one on
// generated input.
//
// Without -fuzz this runs the seed corpus, which is every sequence already in
// testdata/tty.txt. With -fuzz it generates more.
func FuzzEscapeDecoder(f *testing.F) {
	for _, seed := range escapeSeeds(f) {
		f.Add(seed.utf8, seed.bytes)
	}
	d, ok := startCDecoder(f)
	if !ok {
		f.Skip("no C decoder at " + fuzzProbePath + ": run tools/build-probe-ttyfuzz.sh")
	}
	f.Fuzz(func(t *testing.T, utf8 bool, in []byte) {
		if len(in) > fuzzMaxCase {
			// The C side takes no more than this, so there is nothing to
			// compare rather than something to disagree about.
			t.Skip()
		}
		if bytes.Contains(in, []byte("\x1b\x1b\x1b")) || escAndBroken(utf8, in) || etermStart(in) ||
			zeroAndBroken(utf8, in) || focusOrLock(in) || hangulED80(utf8, in) {
			// isoclineKeys cannot turn rline's answer into the C's for these.
			// Three escapes and a sequence are an Escape key and alt with
			// the sequence here, and alt with Escape and loose bytes in the
			// C. escAndBroken and etermStart say why for the others.
			t.Skip()
		}
		want := d.decode(t, utf8, in)
		if slices.Contains(want, key.Esc) || slices.Contains(want, key.None) {
			// The C answers the Escape key only for a lone escape at the end
			// or for a sequence that names it, such as ESC [ 27 u. rline
			// gives the same key for both, and isoclineKeys would join the
			// second with the key after it. The C answers 0 for the zero
			// byte, which is ctrl+space here, and also for a sequence that it
			// throws away, which is 0 here too, so the two cannot be told
			// apart.
			t.Skip()
		}
		for i, c := range want {
			want[i] = rlineKey(c)
		}
		got := isoclineKeys(goDecode(utf8, in))
		if bytes.IndexByte(in, 0) >= 0 {
			// The C cannot push a zero byte back, so it loses one that it
			// read ahead, as after ESC [. rline reads it as ctrl+space
			// (D68). The zero bytes that the C does not lose it answers as
			// 0, which is skipped above.
			ctrlSpace := func(c key.Code) bool { return c == key.Space|key.ModCtrl }
			got = slices.DeleteFunc(got, ctrlSpace)
			want = slices.DeleteFunc(want, ctrlSpace)
		}
		if len(got) != len(want) {
			t.Fatalf("input %x utf8=%v decoded to %d keys, want %d\n got  %s\n want %s",
				in, utf8, len(got), len(want), showCodes(got), showCodes(want))
		}
		for i := range got {
			if got[i] != want[i] {
				t.Fatalf("input %x utf8=%v: key %d is %08x, want %08x\n got  %s\n want %s",
					in, utf8, i, got[i], want[i], showCodes(got), showCodes(want))
			}
		}
	})
}

// escAndBroken reports whether UTF-8 input holds an escape and also a byte
// above 0x7f or a zero byte. The C takes one byte after an escape. rline
// decodes what follows an escape as a key of its own, so a character of
// several bytes, or a broken one, is read whole, and a broken one drops a zero
// byte. Bytes that a broken character put back can come between the escape
// and what follows it, so the input as a whole is left out. isoclineKeys
// cannot map these answers onto the C's.
func escAndBroken(isUTF8 bool, in []byte) bool {
	if !isUTF8 || !bytes.Contains(in, []byte{0x1b}) {
		return false
	}
	for _, b := range in {
		if b == 0 || b >= utf8.RuneSelf {
			return true
		}
	}
	return false
}

// zeroAndBroken reports whether UTF-8 input holds a zero byte and also a byte
// above 0x7f. A broken character puts back the bytes it did not use, and the C
// cannot push a zero byte back, so it loses it, and the bytes on either side
// of it can then join into a character that was never typed. rline keeps the
// zero byte, as ctrl+space (D68), so the two answers differ in kind and
// isoclineKeys cannot map one onto the other.
func zeroAndBroken(isUTF8 bool, in []byte) bool {
	if !isUTF8 || bytes.IndexByte(in, 0) < 0 {
		return false
	}
	return slices.ContainsFunc(in, func(b byte) bool { return b >= utf8.RuneSelf })
}

// hangulED80 reports whether UTF-8 input holds the bytes ED 80. With a
// continuation byte after them, they are a character from U+D000 to
// U+D03F. The C refuses ED 80 and gives a key for each byte. rline gives one
// key for the character, as bash 5.3 does (backlog item 182), and
// TestDecoderReadsUD000 holds it. The C also takes a byte after ED 80 that is
// not a continuation byte in its own way, so the input as a whole is left
// out.
func hangulED80(isUTF8 bool, in []byte) bool {
	return isUTF8 && bytes.Contains(in, []byte{0xED, 0x80})
}

// etermStart reports whether the input holds ESC ? or ESC o. The C reads
// either as the start of an SS3 sequence, as Eterm sends it, and takes the
// bytes after it as that sequence. rline reads the Escape key and then the
// byte, as readline does (D59), so the keys after it differ in number and
// in kind.
func etermStart(in []byte) bool {
	return bytes.Contains(in, []byte("\x1b?")) || bytes.Contains(in, []byte("\x1bo"))
}

// rlineKey moves a key that the C decodes onto rline's rule for it: Ctrl and
// a letter is the control character, without Shift (D68).
func rlineKey(c key.Code) key.Code {
	k, mods := c.NoMods(), c.Mods()
	if mods&key.ModCtrl != 0 && ((k >= 'a' && k <= 'z') || (k >= 'A' && k <= 'Z')) {
		return k&0x1F | mods&^(key.ModCtrl|key.ModShift)
	}
	return c
}

// focusOrLock reports whether the input holds ESC [ and then I or O, which
// may be a focus notification that rline reads as a key of its own and the C
// as PageUp or F3, or as the start of a sequence that takes the byte after the
// O, or an escape and then a number of 65 or more, which may carry Caps
// Lock or Num Lock in the modifiers of a sequence (D68). isoclineKeys cannot
// map either answer onto the C's.
func focusOrLock(in []byte) bool {
	if i := bytes.Index(in, []byte("\x1b[")); i >= 0 && bytes.ContainsAny(in[i:], "IO") {
		return true
	}
	i := bytes.IndexByte(in, 0x1b)
	if i < 0 {
		return false
	}
	rest := in[i:]
	n := 0
	for _, b := range rest {
		if b >= '0' && b <= '9' {
			n = n*10 + int(b-'0')
			if n >= 65 {
				return true
			}
			continue
		}
		n = 0
	}
	return false
}

// isoclineKeys joins keys back together as the C decodes them, so that the
// two can be compared. The C reads an escape before a byte that starts no
// sequence as alt and that byte, where rline reads the Escape key and then
// the byte (D46). The C turns DEL into backspace, where rline keeps DEL
// (D42).
func isoclineKeys(keys []key.Code) []key.Code {
	var out []key.Code
	for i := 0; i < len(keys); i++ {
		c := keys[i]
		switch {
		case c == key.Esc && i+2 < len(keys) && keys[i+1] == key.Esc:
			// Two escapes and a key are alt and that key in the C.
			out = append(out, isoclineAlt(keys[i+2])...)
			i += 2
		case c == key.Esc && i+1 < len(keys) && keys[i+1] == key.Esc:
			out = append(out, key.Esc|key.ModAlt)
			i++
		case c == key.Esc && i+1 < len(keys):
			out = append(out, isoclineAlt(keys[i+1])...)
			i++
		case c.NoMods() == key.Rubout:
			out = append(out, key.Backspace|c.Mods())
		default:
			out = append(out, c)
		}
	}
	return out
}

// isoclineAlt returns what the C decodes for an escape and the bytes that k
// came from. The C takes one byte after the escape, so the rest of a
// character of several bytes comes out as raw bytes.
func isoclineAlt(k key.Code) []key.Code {
	raw, isRaw := text.RawByte(rune(k))
	switch r := rune(k); {
	case k == key.Space|key.ModCtrl:
		// The zero byte is ctrl+space alone, and stays 0 after an escape.
		k = 0
	case k == '_'|key.ModCtrl:
		// 0x1f becomes ctrl+_ alone, and stays 0x1f after an escape.
		k = 0x1f
	case isRaw:
		k = key.Code(raw)
	case k.Mods() == 0 && r >= utf8.RuneSelf:
		b := utf8.AppendRune(nil, r)
		out := make([]key.Code, 0, len(b))
		out = append(out, modifyCode(key.Code(b[0])|key.ModAlt))
		for _, c := range b[1:] {
			out = append(out, key.Code(text.RawRune(c)))
		}
		return out
	}
	if k.NoMods() == key.Rubout {
		k = key.Backspace | k.Mods()
	}
	return []key.Code{modifyCode(k | key.ModAlt)}
}

// escapeSeed is one starting point for the fuzzer.
type escapeSeed struct {
	utf8  bool
	bytes []byte
}

// escapeSeeds returns every sequence the recorded corpus holds, plus a few
// shapes worth starting from that it does not.
//
// Starting from the corpus rather than from nothing means the fuzzer begins
// with input that already reaches the interesting parts of the decoder, and
// spends its time on what nobody thought to write down.
func escapeSeeds(tb testing.TB) []escapeSeed {
	tb.Helper()
	seeds := []escapeSeed{
		{true, nil},
		{false, nil},
		{true, []byte("\x1b")},
		{true, []byte("\x1b\x1b")},
		{true, []byte("\x1b[")},
		{true, []byte("\x1bO")},
		{true, []byte("\x1b]")},
		{true, []byte("\x1b[999999999999999999999;1A")},
		{true, []byte("\x1b[;;;;;;;;A")},
		{true, []byte("\x1b[1;2;3;4;5A")},
		{true, []byte("\x1b[\x00A")},
		{true, []byte{0x1b, '[', 0, 0, 0}},
		{true, []byte("\xff\xfe\xfd")},
		{true, []byte("\xf4\x8f\xbf\xbf")},
		{true, []byte("\x1b[1;5A\x1b[1;5B\x1b[1;5C")},
	}
	b, err := os.ReadFile(ttyCorpusPath)
	if err != nil {
		tb.Fatalf("reading the corpus for seeds: %v", err)
	}
	for line := range strings.SplitSeq(strings.TrimRight(string(b), "\n"), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 || fields[0] != "keys" {
			continue
		}
		in := mustHexTB(tb, fields[1])
		seeds = append(seeds, escapeSeed{utf8: fields[2] == "1", bytes: in})
	}
	return seeds
}

// mustHexTB reads a hex field. The corpus writes "-" for an empty one.
func mustHexTB(tb testing.TB, s string) []byte {
	tb.Helper()
	if s == "-" {
		return nil
	}
	b, err := hex.DecodeString(s)
	if err != nil {
		tb.Fatalf("reading hex %q: %v", s, err)
	}
	return b
}

// TestEscapeIsAKeyOfItsOwn checks the two places where the decoder departs
// from the C. An escape before a byte that starts no sequence is the Escape
// key, and the byte is read again as a key, so that the keymap can treat Esc
// as a prefix, as readline does (D46). DEL and Ctrl-H stay two keys (D42).
func TestEscapeIsAKeyOfItsOwn(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		in   string
		want []key.Code
	}{
		{"\x1b", []key.Code{key.Esc}},
		{"\x1bf", []key.Code{key.Esc, 'f'}},
		{"\x1bF", []key.Code{key.Esc, 'F'}},
		{"\x1b\x1b", []key.Code{key.Esc, key.Esc}},
		{"\x1b\x1bf", []key.Code{key.Esc, key.Esc, 'f'}},
		{"\x1b\x7f", []key.Code{key.Esc, key.Rubout}},
		{"\x1b\x02", []key.Code{key.Esc, key.CtrlB}},
		{"\x1bé", []key.Code{key.Esc, 'é'}},
		{"\x1b[", []key.Code{key.Esc, '['}},
		{"\x1bO", []key.Code{key.Esc, 'O'}},
		{"\x1b[A", []key.Code{key.Up}},
		{"\x1bOA", []key.Code{key.Up}},
		{"\x1b\x1b[C", []key.Code{key.Right | key.ModAlt}},
		{"\x1b[1;3C", []key.Code{key.Right | key.ModAlt}},
		{"\x7f", []key.Code{key.Rubout}},
		{"\x08", []key.Code{key.Backspace}},
		{"a\x1bb", []key.Code{'a', key.Esc, 'b'}},
	} {
		if got := decodeKeys([]byte(tc.in), true); !slices.Equal(got, tc.want) {
			t.Errorf("%q decodes to %s, want %s", tc.in, showCodes(got), showCodes(tc.want))
		}
	}
}

// TestAFocusNotificationEndsAtItsLastByte checks that ESC [ O, focus out,
// ends at the O, and does not take the key after it as the end of a longer
// sequence. bash 5.3.20 on Linux amd64 read "ab", ESC [ O and "Acd" as
// "abAcd" on 2026-11-30, and "ab", ESC [ O, ESC [ I and "cd" as "abcd". The
// corpus of the C holds the second start byte of Linux, ESC [ [.
func TestAFocusNotificationEndsAtItsLastByte(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		in   string
		want []key.Code
	}{
		{"\x1b[OA", []key.Code{keyFocusOut, 'A'}},
		{"\x1b[Oa", []key.Code{keyFocusOut, 'a'}},
		{"\x1b[O\x1b[I", []key.Code{keyFocusOut, keyFocusIn}},
		{"\x1b[IA", []key.Code{keyFocusIn, 'A'}},
	} {
		if got := decodeKeys([]byte(tc.in), true); !slices.Equal(got, tc.want) {
			t.Errorf("%q decodes to %s, want %s", tc.in, showCodes(got), showCodes(tc.want))
		}
	}
}

// endedReader is a byteReader whose input ended, as a terminal that was
// closed reports it.
type endedReader struct{}

func (endedReader) readByte(time.Duration) (byte, bool) { return 0, false }
func (endedReader) inputEnded() bool                    { return true }

// TestReadsStopWhenTheInputEnds checks that a read of a key gives
// key.EventStop when the input ended, and key.None when nothing arrived for
// another reason, so that a loop that reads keys stops on the first and not
// on the second. The hidden password reader is one such loop: it appended a
// zero byte for each read that found nothing.
func TestReadsStopWhenTheInputEnds(t *testing.T) {
	t.Parallel()
	if c := newDecoder(endedReader{}).read(); c != key.EventStop {
		t.Errorf("a read of ended input gave %08x, want key.EventStop", c)
	}
	if c := newDecoder(&idleReader{}).read(); c != key.None {
		t.Errorf("a read that found nothing gave %08x, want key.None", c)
	}
	// The session log wraps the reader, and must not hide that it ended.
	logged := newDecoder(logReader{src: endedReader{}, logger: &sessionLog{l: slog.New(slog.DiscardHandler)}})
	if c := logged.read(); c != key.EventStop {
		t.Errorf("a read of ended input through the log gave %08x, want key.EventStop", c)
	}

	s := &Session{env: &env{keys: newDecoder(endedReader{})}}
	done := make(chan error, 1)
	go func() {
		_, err := s.readHidden()
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, io.EOF) {
			t.Errorf("readHidden of ended input answered %v, want io.EOF", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("readHidden did not return when the input ended")
	}
}

// TestDecoderReadsAPaste checks that ESC [ 200 ~ is the start of a paste,
// and that readPaste reads the paste as bytes up to ESC [ 201 ~, so that an
// escape sequence and a control character in it stay text, and the key after
// it is read as a key again. A paste that the input cuts off gives what
// arrived.
func TestDecoderReadsAPaste(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		in    string
		paste string
		after []key.Code
	}{
		{"\x1b[200~ab\x1b[201~", "ab", nil},
		{"\x1b[200~a\x1b[Ab\x03\r\x1b[201~z", "a\x1b[Ab\x03\r", []key.Code{'z'}},
		{"\x1b[200~\x1b[201~\x1b[A", "", []key.Code{key.Up}},
		{"\x1b[200~a\x1b[201", "a\x1b[201", nil},
	} {
		d := newDecoder(&bytesReader{b: []byte(tc.in)})
		d.setEscDelay(0, 0)
		if c, ok := d.readTimeout(0); !ok || c != keyPaste {
			t.Errorf("%q starts with %s, want the start of a paste", tc.in, showCodes([]key.Code{c}))
			continue
		}
		if got := d.readPaste(); got != tc.paste {
			t.Errorf("%q pastes %q, want %q", tc.in, got, tc.paste)
		}
		var after []key.Code
		for {
			c, ok := d.readTimeout(0)
			if !ok {
				break
			}
			after = append(after, c)
		}
		if !slices.Equal(after, tc.after) {
			t.Errorf("%q gives %s after the paste, want %s", tc.in, showCodes(after), showCodes(tc.after))
		}
	}
}

// TestDecoderPendingKeepsWhatItReads checks that asking whether input is
// waiting loses nothing, a zero byte included, and that the answer is no once
// the input is all read (D67).
func TestDecoderPendingKeepsWhatItReads(t *testing.T) {
	t.Parallel()
	d := newDecoder(&bytesReader{b: []byte("a\x00b")})
	var got []key.Code
	for d.pending() {
		// Asking twice reads nothing more.
		if !d.pending() {
			t.Fatal("a second question lost what the first one read")
		}
		c, ok := d.readTimeout(0)
		if !ok {
			t.Fatal("pending said yes and nothing could be read")
		}
		got = append(got, c)
	}
	want := []key.Code{'a', key.Space | key.ModCtrl, 'b'}
	if !slices.Equal(got, want) {
		t.Errorf("read %v, want %v", got, want)
	}
}

// TestDecoderKeepsAZeroByteAfterABrokenCharacter checks that a zero byte that
// a broken UTF-8 character put back is read as ctrl+space, as a zero byte
// alone is. The C loses it, which the differential fuzzer found on this input
// (D68).
func TestDecoderKeepsAZeroByteAfterABrokenCharacter(t *testing.T) {
	t.Parallel()
	got := goDecode(true, []byte("\xf5\x000"))
	if len(got) != 3 || got[1] != key.Space|key.ModCtrl || got[2] != '0' {
		t.Errorf("f5 00 30 decoded to %s, want a key for f5, ctrl+space and 0", showCodes(got))
	}
}

// TestDecoderReadsUD000 checks that the decoder of keys reads each
// character from U+D000 to U+D03F as one key, as it reads any other
// character of UTF-8 (backlog item 182). The C refuses the bytes ED 80 that
// start them, and gave a key for each of the three bytes. bash 5.3.20 took
// U+D000 as one character under a pseudo-terminal on this Linux host on
// 2026-12-04 and 2026-12-06, so M-3 and U+D000 put in U+D000 three times.
// The surrogate half ED A0 80 is still three keys, one for each byte, as
// UTF-8 does not allow it.
func TestDecoderReadsUD000(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		in   string
		want []key.Code
	}{
		{"\xed\x80\x80", []key.Code{0xD000}},
		{"\xed\x80\xbfa", []key.Code{0xD03F, 'a'}},
		{"\xed\x81\x80", []key.Code{0xD040}},
		{"\xed\x80a", []key.Code{key.Code(text.RawRune(0xED)), key.Code(text.RawRune(0x80)), 'a'}},
		{"\xed\xa0\x80", []key.Code{key.Code(text.RawRune(0xED)), key.Code(text.RawRune(0xA0)), key.Code(text.RawRune(0x80))}},
	} {
		if got := goDecode(true, []byte(tc.in)); !slices.Equal(got, tc.want) {
			t.Errorf("%+q decoded to %s, want %s", tc.in, showCodes(got), showCodes(tc.want))
		}
	}
}

// TestDecoderReadsCtrlAndALetterAsCSIu checks the keys that a terminal which
// reports keys as CSI u sends, as kitty does: Ctrl and a letter is the control
// character, and Caps Lock and Num Lock take no modifier away (D68).
func TestDecoderReadsCtrlAndALetterAsCSIu(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		in   string
		want key.Code
	}{
		{"\x1b[97;5u", key.CtrlA},
		{"\x1b[65;5u", key.CtrlA},
		{"\x1b[97;6u", key.CtrlA},
		{"\x1b[97;7u", key.CtrlA | key.ModAlt},
		{"\x1b[97;69u", key.CtrlA},
		{"\x1b[97;133u", key.CtrlA},
		{"\x1b[97;197u", key.CtrlA},
		{"\x1b[97;65u", 'a'},
		{"\x1b[1;65A", key.Up},
		{"\x1b[1;66A", key.Up | key.ModShift},
		{"\x1b[49;5u", '1' | key.ModCtrl},
	} {
		got := goDecode(true, []byte(tc.in))
		if len(got) != 1 || got[0] != tc.want {
			t.Errorf("%q decoded to %s, want %08x", tc.in, showCodes(got), tc.want)
		}
	}
}

// TestLocaleOf checks how the locale decides whether the input is UTF-8, and
// whether it is the C locale. setlocale reads these variables in this order.
// bash 5.3 read C, POSIX and no locale at all as locales of ASCII on
// 2026-11-30, with convert-meta on (D112).
//
// The bare name UTF-8 is C on every system, macOS too (D114). On this Linux host
// with glibc 2.44 on 2026-11-30, "LANG=UTF-8 locale charmap" printed
// ANSI_X3.4-1968, as it does for LANG=C. Under a pseudo-terminal, bash 5.3
// with LANG=UTF-8 put nothing in the line when é was typed alone, as with
// LANG=C, because convert-meta made its two bytes keys with Meta. With
// LANG=C.UTF-8 it put é in the line.
func TestLocaleOf(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name      string
		env       map[string]string
		utf8, isC bool
	}{
		{"nothing set means the C locale", map[string]string{}, false, true},
		{"a UTF-8 locale", map[string]string{"LC_ALL": "en_US.UTF-8"}, true, false},
		{"spelled without the hyphen", map[string]string{"LC_ALL": "en_US.utf8"}, true, false},
		{"case does not matter", map[string]string{"LC_ALL": "en_US.Utf-8"}, true, false},
		{"C with UTF-8 is UTF-8", map[string]string{"LC_ALL": "C.UTF-8"}, true, false},
		{"the C locale", map[string]string{"LC_ALL": "C"}, false, true},
		{"POSIX is the C locale", map[string]string{"LC_ALL": "POSIX"}, false, true},
		{"a single byte locale", map[string]string{"LC_ALL": "en_US.ISO-8859-1"}, false, false},
		{"LC_ALL wins over LC_CTYPE", map[string]string{
			"LC_ALL": "en_US.ISO-8859-1", "LC_CTYPE": "en_US.UTF-8"}, false, false},
		{"LC_CTYPE wins over LANG", map[string]string{
			"LC_CTYPE": "en_US.UTF-8", "LANG": "C"}, true, false},
		{"LANG is used last", map[string]string{"LANG": "POSIX"}, false, true},
		{"the bare name UTF-8 is C", map[string]string{"LANG": "UTF-8"}, false, true},
		{"the bare name utf8 is C", map[string]string{"LC_ALL": "utf8"}, false, true},
		{"the bare name in LC_CTYPE is C", map[string]string{"LC_CTYPE": "UTF-8"}, false, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			utf8, isC := localeOf(func(name string) string { return test.env[name] })
			if utf8 != test.utf8 || isC != test.isC {
				t.Errorf("localeOf = %v, %v, want %v, %v", utf8, isC, test.utf8, test.isC)
			}
		})
	}
}

// fakeConsole is the input of a Windows console for waitConsoleKey, with
// events that the test gives. A key event gives its byte, a size event
// notes the change, and any other event, such as a change of focus, gives
// nothing. A wait with no event returns at once, as a wake does.
type fakeConsole struct {
	events  []fakeConsoleEvent
	pending []byte
	resized bool
}

// fakeConsoleEvent is one event of a fakeConsole: a key with its byte, a
// change of size, or neither.
type fakeConsoleEvent struct {
	key    byte
	resize bool
}

func (fc *fakeConsole) hasBytes() bool { return len(fc.pending) > 0 }

func (fc *fakeConsole) consoleEvents() (uint32, error) { return uint32(len(fc.events)), nil }

func (fc *fakeConsole) waitConsoleEvent(time.Duration) bool { return len(fc.events) > 0 }

func (fc *fakeConsole) readConsoleEvent() (ok, resized bool) {
	if len(fc.events) == 0 {
		return false, false
	}
	ev := fc.events[0]
	fc.events = fc.events[1:]
	switch {
	case ev.resize:
		fc.resized = true
	case ev.key != 0:
		fc.pending = append(fc.pending, ev.key)
	}
	return true, ev.resize
}

// readByte reads as the tty of sys_windows.go reads.
func (fc *fakeConsole) readByte(timeout time.Duration) (byte, bool) {
	if len(fc.pending) == 0 {
		waitConsoleKey(fc, timeout)
	}
	if len(fc.pending) == 0 {
		return 0, false
	}
	b := fc.pending[0]
	fc.pending = fc.pending[1:]
	return b, true
}

// TestAConsoleResizeEndsTheWait checks that a change of size ends the wait
// for a key on a Windows console with no key, as SIGWINCH ends it on Unix, so
// that the edit loop draws the line again at once, as bash 5.3 draws it. The
// C notes the change and waits on for a key (docs/PORT.md). The maintainer
// chose to draw at once on 2026-12-05. The key after the change stays in the
// input for the next read. Another event, such as a change of focus, does not
// end the wait.
func TestAConsoleResizeEndsTheWait(t *testing.T) {
	t.Parallel()
	resize, other := fakeConsoleEvent{resize: true}, fakeConsoleEvent{}
	press := func(b byte) fakeConsoleEvent { return fakeConsoleEvent{key: b} }
	for _, tc := range []struct {
		name    string
		events  []fakeConsoleEvent
		timeout time.Duration
		want    string // the bytes to read after the wait
		resized bool
		left    int // the events left in the input
	}{
		{"a change of size, in a wait with no end", []fakeConsoleEvent{resize, press('a')}, -1, "", true, 1},
		{"a change of size, in a wait with a time", []fakeConsoleEvent{resize, press('a')}, time.Second, "", true, 1},
		{"a key before a change of size", []fakeConsoleEvent{press('a'), resize}, -1, "a", false, 1},
		{"another event", []fakeConsoleEvent{other, press('a')}, -1, "a", false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fc := &fakeConsole{events: tc.events}
			waitConsoleKey(fc, tc.timeout)
			if got := string(fc.pending); got != tc.want {
				t.Errorf("after the wait %q waits to be read, want %q", got, tc.want)
			}
			if fc.resized != tc.resized {
				t.Errorf("the change of size was noted: %t, want %t", fc.resized, tc.resized)
			}
			if len(fc.events) != tc.left {
				t.Errorf("%d events are left in the input, want %d", len(fc.events), tc.left)
			}
		})
	}

	// Through the decoder: the read after the change of size gives no key,
	// and the next read gives the key.
	fc := &fakeConsole{events: []fakeConsoleEvent{resize, press('a')}}
	kd := newDecoder(fc)
	if c := kd.read(); c != key.None {
		t.Errorf("the read after a change of size gave %v, want no key", c)
	}
	if c := kd.read(); c != key.Code('a') {
		t.Errorf("the read after that gave %v, want a", c)
	}
}
