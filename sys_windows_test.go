//go:build windows

package rline

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
	"unsafe"

	"github.com/xo/rline/key"
	"golang.org/x/sys/windows"
)

// --------------------------------------------------------------------------
// console_windows_test.go

// Tests that need a real console.
//
// Written by the windows-vm session, which has the only machine that can run
// them, and kept here with small changes: the cursor is put back afterwards,
// and the way to make them run is written down rather than assumed.
//
// Every one of them needs a console on the standard input, and go test never
// gives the test binary one: it hands it a null input whatever window it was
// started from. So they have to be built and started by hand:
//
//	go test -c -o rline.test.exe .
//	rline.test.exe -test.run TestConsoleKeysRoundTrip -test.v > out.txt 2>&1
//
// TestConsoleKeysRoundTrip does not care where the standard output goes, so
// redirect it and read the file. TestConsoleWritesToTerminalOnAConsole says
// beside itself what it wants, and is worth running both ways.
//
// The tests further down, from openTestConsole on, need none of this. They
// make a console of their own with AllocConsole when the process has none,
// so they run over SSH with the output sent to a file.
//
// A skip here means nothing was checked against a real console. That is worth
// knowing rather than reading as a pass.

// TestConsoleKeysRoundTrip pushes key events into the real console input
// buffer and reads them back out through the device, so that
// ReadConsoleInput, the device, the sequence builder and the decoder all run
// against a console rather than a stub.
//
// The limitation worth stating: the events are written by this test rather
// than by the keyboard driver, so this covers everything from the console
// input buffer onwards and nothing about how the driver fills it. Somebody
// physically pressing F11 is still a different test.
func TestConsoleKeysRoundTrip(t *testing.T) {
	if !isTerminal(0) {
		t.Skip("no console on standard input: see the comment above for how to run this")
	}
	term, d := openConsoleForTest(t)
	if err := d.startRaw(); err != nil {
		t.Fatalf("starting raw mode: %v", err)
	}
	defer d.endRaw()

	// A key press is a key going down and then coming up.
	press := func(virt uint16, ch rune, state uint32) []inputRecord {
		return []inputRecord{
			keyRecord(true, virt, ch, state),
			keyRecord(false, virt, ch, state),
		}
	}

	for _, test := range []struct {
		name    string
		records []inputRecord
		want    key.Code
	}{
		{"up", press(vkUp, 0, 0), key.Up},
		{"down", press(vkDown, 0, 0), key.Down},
		{"left", press(vkLeft, 0, 0), key.Left},
		{"right", press(vkRight, 0, 0), key.Right},
		{"home", press(vkHome, 0, 0), key.Home},
		{"end", press(vkEnd, 0, 0), key.End},
		{"delete", press(vkDelete, 0, 0), key.Del},
		{"page up", press(vkPrior, 0, 0), key.PageUp},
		{"page down", press(vkNext, 0, 0), key.PageDown},
		// Both ends of all three runs of function keys. The last run is the
		// one the C numbers wrongly, so F11 and F12 are the point of this.
		{"f1", press(vkF1, 0, 0), key.F1},
		{"f5", press(vkF5, 0, 0), key.F5},
		{"f6", press(vkF6, 0, 0), key.F6},
		{"f10", press(vkF10, 0, 0), key.F10},
		{"f11", press(vkF11, 0, 0), key.F11},
		{"f12", press(vkF12, 0, 0), key.F12},
		{"ctrl and a letter", press(0, 'a', leftCtrlPressed), 'a' | key.ModCtrl},
		{"alt and a letter", press(0, 'a', leftAltPressed), 'a' | key.ModAlt},
		{"a plain letter", press(0, 'a', 0), 'a'},
		// A character above U+FFFF arrives as two events and is put back
		// together.
		{"a character above U+FFFF", []inputRecord{
			keyRecord(true, 0, 0xD83D, 0),
			keyRecord(true, 0, 0xDE00, 0),
		}, key.Code(0x1F600)},
	} {
		var written uint32
		if err := writeConsoleInput(d.handle, &test.records[0], uint32(len(test.records)), &written); err != nil {
			t.Errorf("%s: writing the events: %v", test.name, err)
			continue
		}
		got, ok := term.readTimeout(2 * time.Second)
		if !ok {
			t.Errorf("%s: nothing came back, want %08x", test.name, test.want)
			continue
		}
		if got != test.want {
			t.Errorf("%s: gave %08x, want %08x", test.name, got, test.want)
			continue
		}
		if extra, more := term.readTimeout(50 * time.Millisecond); more {
			t.Errorf("%s: gave a second key %08x as well", test.name, extra)
		}
	}
}

// openConsoleForTest opens the console and returns both the decoder and the
// device behind it. The tests need the device as well, because writing
// events into the console needs its handle, and the decoder only keeps it as an
// interface.
func openConsoleForTest(t *testing.T) (*keyDecoder, *tty) {
	t.Helper()
	d, err := openTTY(-1)
	if err != nil {
		t.Fatalf("opening the console: %v", err)
	}
	t.Cleanup(func() { _ = d.close() })
	term := newDecoder(d)
	term.ctrl = d
	term.isUTF8 = localeIsUTF8()
	return term, d
}

// TestConsoleWritesToTerminalOnAConsole is the check that
// TestWritesToTerminalLooksAtTheWriter in api_test.go cannot make.
//
// Colour is turned off when the output is not a terminal, and the question
// was answered on Windows by looking at the standard input, so a program with
// its output redirected wrote escape sequences into the file. That answer is
// only wrong while a console is on the standard input at the same time, and
// go test never gives the test binary one, so the check in api_test.go passes
// against the bug it was written to catch. Here it fails against it.
//
// Run it both ways. With the output attached, the temporary file below is the
// case that matters. With the output redirected, os.Stdout is as well, and
// that is the one a user meets:
//
//	rline.test.exe -test.run TestConsoleWritesToTerminalOnAConsole -test.v
//	rline.test.exe -test.run TestConsoleWritesToTerminalOnAConsole -test.v > out.txt 2>&1
//
// The attached run gives an exit code and nothing a reader can capture: what
// it says appears on the console itself, for a human to read. So the log line below can only ever be
// captured saying false, because capturing it is what makes it false. That is
// the null standard input again in miniature — observing changes the thing
// observed — and it is why the assertion asks the console what the answer
// should be rather than leaving it to the reader of a log line.
//
// Found by the windows-vm session, which measured isTerminal answering true for a
// redirected standard output while a console was on the standard input.
func TestConsoleWritesToTerminalOnAConsole(t *testing.T) {
	if !isTerminal(0) {
		t.Skip("no console on standard input, which is the only state this can fail in: " +
			"see the comment at the top of this file")
	}
	f, err := os.CreateTemp(t.TempDir(), "out")
	if err != nil {
		t.Fatalf("making a file: %v", err)
	}
	defer f.Close()
	if writesToTerminal(f) {
		t.Error("a plain file is taken for a terminal while a console is on the standard input, " +
			"so colour would be written into a redirected output")
	}

	// And the writer a program actually passes. Whether this one is a console
	// depends on how the binary was started, so the answer is checked against
	// the console rather than fixed.
	var mode uint32
	isConsole := windows.GetConsoleMode(windows.Handle(os.Stdout.Fd()), &mode) == nil
	t.Logf("the standard output is a console: %v", isConsole)
	if got := writesToTerminal(os.Stdout); got != isConsole {
		t.Errorf("writesToTerminal(os.Stdout) is %v, want %v", got, isConsole)
	}
}

// --------------------------------------------------------------------------
// ttydev_windows_test.go

// Tests for the Windows console layer.
//
// Turning a console event into bytes needs no console: an event is a plain
// structure, so these build them and check what comes out. That covers the
// virtual key table, the modifier rules and the pair of events that carry a
// character above U+FFFF.
//
// What is left needing a real console is fetching an event, changing the
// mode, and waking a waiting read. Those are checked further down, and they
// say what they could not check when there is no console to hand.

// keyRecord builds a key event the way the console would deliver one.
func keyRecord(down bool, virt uint16, char rune, state uint32) inputRecord {
	ev := keyEventRecord{
		repeatCount:     1,
		virtualKeyCode:  virt,
		unicodeChar:     uint16(char),
		controlKeyState: state,
	}
	if down {
		ev.keyDown = 1
	}
	var record inputRecord
	record.eventType = keyEvent
	*(*keyEventRecord)(unsafe.Pointer(&record.data[0])) = ev
	return record
}

// pendingOf feeds events to a device and returns the bytes they produced.
func pendingOf(records ...inputRecord) string {
	d := &tty{}
	for i := range records {
		d.handleEvent(&records[i])
	}
	return string(d.pending)
}

// TestWindowsKeyEventsBecomeSequences checks the table that turns a console
// key event into the bytes a Unix terminal would have sent.
func TestWindowsKeyEventsBecomeSequences(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name  string
		event inputRecord
		want  string
	}{
		{"a plain letter", keyRecord(true, 0, 'a', 0), "a"},
		{"a letter with ctrl", keyRecord(true, 0, 'a', leftCtrlPressed), "\x1b[97;5u"},
		// Alt sends an escape and then the key, as a Unix terminal does, so
		// that readline reads it as Meta (backlog item 190). The C sends
		// ESC [ 97 ; 3 u, which nothing binds.
		{"a letter with alt", keyRecord(true, 0, 'a', leftAltPressed), "\x1ba"},
		{"a letter with the right alt", keyRecord(true, 0, 'a', rightAltPressed), "\x1ba"},
		{"enter with alt", keyRecord(true, vkReturn, '\r', leftAltPressed), "\x1b\r"},
		// A character that comes as Alt comes up was typed with Alt held
		// and a number on the keypad, so it gets no escape.
		{"a character as alt comes up", keyRecord(false, vkMenu, 0xe9, 0), "\x1b[233;1u"},
		{"an arrow", keyRecord(true, vkUp, 0, 0), "\x1b[1;1A"},
		{"an arrow with ctrl", keyRecord(true, vkUp, 0, rightCtrlPressed), "\x1b[1;5A"},
		{"the other arrows", keyRecord(true, vkLeft, 0, 0), "\x1b[1;1D"},
		{"home", keyRecord(true, vkHome, 0, 0), "\x1b[1;1H"},
		{"end", keyRecord(true, vkEnd, 0, 0), "\x1b[1;1F"},
		{"delete", keyRecord(true, vkDelete, 0, 0), "\x1b[3;1~"},
		{"page up", keyRecord(true, vkPrior, 0, 0), "\x1b[5;1~"},
		{"page down", keyRecord(true, vkNext, 0, 0), "\x1b[6;1~"},
		{"the first function key", keyRecord(true, vkF1, 0, 0), "\x1b[10;1~"},
		{"the sixth function key", keyRecord(true, vkF6, 0, 0), "\x1b[17;1~"},
		// The last two depart from the C on purpose, which sends 13 and 14
		// where its own decoder reads 23 and 24. These expectations used to
		// hold the C numbers, which made them agree with the encoder rather
		// than with the truth, so they stayed green while F11 arrived as F4.
		// Only the round trip below caught it, and only for F12, because
		// F11 had no case there. It has one now.
		{"the eleventh function key", keyRecord(true, vkF11, 0, 0), "\x1b[23;1~"},
		{"the twelfth function key", keyRecord(true, vkF12, 0, 0), "\x1b[24;1~"},
		{"a key coming up is ignored", keyRecord(false, vkUp, 0, 0), ""},
		{"a key with no rule is ignored", keyRecord(true, vkShift, 0, 0), ""},
		// AltGr arrives as left ctrl and right alt together and means
		// neither, so the character goes through plain.
		{"alt gr is not ctrl and alt", keyRecord(true, 0, 'a', leftCtrlPressed|rightAltPressed), "a"},
		{"tab", keyRecord(true, vkTab, 0, 0), "\t"},
		{"tab with shift", keyRecord(true, vkTab, 0, shiftPressed), "\x1b[9;2u"},
		{"enter", keyRecord(true, vkReturn, 0, 0), "\r"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			if got := pendingOf(test.event); got != test.want {
				t.Errorf("gave %q, want %q", got, test.want)
			}
		})
	}
}

// TestWindowsSurrogatePair checks that a character above U+FFFF, which
// arrives as two events, is put back together.
func TestWindowsSurrogatePair(t *testing.T) {
	t.Parallel()
	// U+1F600 arrives as D83D then DE00.
	high := keyRecord(true, 0, 0xD83D, 0)
	low := keyRecord(true, 0, 0xDE00, 0)
	if got := pendingOf(high); got != "" {
		t.Errorf("the first half alone gave %q, want nothing yet", got)
	}
	want := "\x1b[128512;1u"
	if got := pendingOf(high, low); got != want {
		t.Errorf("the pair gave %q, want %q", got, want)
	}
}

// TestWindowsResizeEvent checks that a window size event is noticed and
// reported once.
func TestWindowsResizeEvent(t *testing.T) {
	t.Parallel()
	d := &tty{}
	if d.resizeEvent() {
		t.Error("a resize was reported before one happened")
	}
	record := inputRecord{eventType: windowBufferSizeEvent}
	d.handleEvent(&record)
	if len(d.pending) != 0 {
		t.Errorf("a resize event produced %q, want nothing to read", d.pending)
	}
	if !d.resizeEvent() {
		t.Error("the resize was not reported")
	}
	if d.resizeEvent() {
		t.Error("the same resize was reported twice")
	}
}

// TestWindowsSequencesDecodeBack checks the whole way round: a console event
// becomes bytes, and the decoder reads those bytes back as the key that was
// pressed. This is the path a key actually takes.
func TestWindowsSequencesDecodeBack(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name  string
		event inputRecord
		want  key.Code
	}{
		{"a letter", keyRecord(true, 0, 'a', 0), 'a'},
		{"an arrow", keyRecord(true, vkUp, 0, 0), key.Up},
		{"an arrow with ctrl", keyRecord(true, vkUp, 0, leftCtrlPressed), key.Up | key.ModCtrl},
		{"delete", keyRecord(true, vkDelete, 0, 0), key.Del},
		{"page up with shift", keyRecord(true, vkPrior, 0, shiftPressed), key.PageUp | key.ModShift},
		{"the first function key", keyRecord(true, vkF1, 0, 0), key.F1},
		{"the fifth function key", keyRecord(true, vkF5, 0, 0), key.F5},
		{"the sixth function key", keyRecord(true, vkF6, 0, 0), key.F6},
		{"the tenth function key", keyRecord(true, vkF10, 0, 0), key.F10},
		{"the eleventh function key", keyRecord(true, vkF11, 0, 0), key.F11},
		{"the twelfth function key", keyRecord(true, vkF12, 0, 0), key.F12},
		// A key with Alt decodes to two keys, Esc and the key, so
		// TestAConsoleAltKeySendsAnEscape in decoder_test.go checks it.
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			bytes := pendingOf(test.event)
			term := newDecoder(&idleReader{bytes: []byte(bytes)})
			term.setEscDelay(0, 0)
			got, ok := term.readTimeout(0)
			if !ok {
				t.Fatalf("the bytes %q decoded to nothing", bytes)
			}
			if got != test.want {
				t.Errorf("the bytes %q decoded to %08x, want %08x", bytes, got, test.want)
			}
			if _, more := term.readTimeout(0); more {
				t.Errorf("the bytes %q decoded to more than one key", bytes)
			}
		})
	}
}

// TestWindowsOpenTTYNeedsAConsole checks the way in. Under go test the
// standard input is usually a pipe rather than a console, and then opening
// it has to fail rather than half work.
//
// Both calls pass -1, which is what asks for the standard input. They passed
// 0 while openDecoder ignored its argument, and 0 is a handle now rather than a
// descriptor, so the first call opened handle 0 — not a console — and the
// test reported that a real console was not one. That failure only appeared
// from a console, because under go test isTerminal(0) is false and the else path
// runs. windows-vm found it by running the binary the way this file says to.
//
// The else path passed either way, and was changed too: asking about handle 0
// gets errNotATerminal because 0 is not a console, not because the standard
// input is not a terminal. The same answer to a different question is the
// shape this project keeps finding.
func TestWindowsOpenTTYNeedsAConsole(t *testing.T) {
	if isTerminal(0) {
		// Running with a real console attached, so opening it must work.
		term, err := openDecoder(-1)
		if err != nil {
			t.Fatalf("opening a real console: %v", err)
		}
		t.Cleanup(func() { _ = term.close() })
		if term.ctrl == nil {
			t.Error("the tty has no device")
		}
		return
	}
	if _, err := openDecoder(-1); !errors.Is(err, errNotATerminal) {
		t.Errorf("opening something that is not a console gave %v, want %v", err, errNotATerminal)
	}
}

// TestWindowsRawModeRoundTrip checks that raw mode is entered and left, and
// that the console is put back the way it was.
//
// It needs a real console on the standard input, and go test never gives the
// test binary one: it hands it a null input whatever window it was started
// from, so this skips even from a console. To make it run, build the binary
// and start it yourself with only the output redirected:
//
//	go test -c -o rline.test.exe .
//	rline.test.exe -test.run TestWindows -test.v > out.txt 2>&1
//
// A skip here means raw mode was not checked at all, which is worth knowing
// rather than reading as a pass.
func TestWindowsRawModeRoundTrip(t *testing.T) {
	if !isTerminal(0) {
		t.Skip("no console on standard input: see the comment above for how to run this so it checks raw mode")
	}
	d, err := openTTY(-1)
	if err != nil {
		t.Fatalf("opening the console: %v", err)
	}
	t.Cleanup(func() { _ = d.close() })

	before := consoleMode(t, d)
	if err := d.startRaw(); err != nil {
		t.Fatalf("starting raw mode: %v", err)
	}
	during := consoleMode(t, d)
	if during != rawConsoleMode {
		t.Errorf("raw mode is %#x, want %#x", during, uint32(rawConsoleMode))
	}
	if during&enableWindowInput == 0 {
		t.Error("raw mode does not ask for window size events, so a resize cannot be noticed")
	}
	if during&enableQuickEditMode == 0 {
		t.Error("raw mode does not allow selecting text with the mouse")
	}
	d.endRaw()
	if after := consoleMode(t, d); after != before {
		t.Errorf("the console mode is %#x afterwards, want %#x", after, before)
	}
}

// consoleMode reads the current mode of the console.
func consoleMode(t *testing.T, d *tty) uint32 {
	t.Helper()
	var mode uint32
	if err := windows.GetConsoleMode(d.handle, &mode); err != nil {
		t.Fatalf("reading the console mode: %v", err)
	}
	return mode
}

// TestWindowsReadByteTimesOut checks that a wait with nothing typed ends
// rather than hanging. It needs a real console, because that is the only
// thing the wait can be made against, and it is reached the same way
// TestWindowsRawModeRoundTrip is.
func TestWindowsReadByteTimesOut(t *testing.T) {
	if !isTerminal(0) {
		t.Skip("no console on standard input: see TestWindowsRawModeRoundTrip for how to run this")
	}
	d, err := openTTY(-1)
	if err != nil {
		t.Fatalf("opening the console: %v", err)
	}
	t.Cleanup(func() { _ = d.close() })
	start := time.Now()
	if _, ok := d.readByte(50 * time.Millisecond); ok {
		t.Skip("something was typed while the test was running")
	}
	if waited := time.Since(start); waited > 2*time.Second {
		t.Errorf("a wait of 50ms took %v", waited)
	}
}

// TestConsoleOpenTTYDeviceHonoursItsArgument checks that a descriptor handed
// to openTTY is used rather than thrown away.
//
// It ignored its argument and always took the standard input, which made
// WithStdin silently does nothing on Windows: the caller's
// stream was accepted and discarded, the console was read instead, and
// because opening it succeeded the reader stayed in editing mode, so it
// looked as though it had worked. Found by windows-vm, by passing a file that
// already held a whole line and watching ReadLine wait for the keyboard
// instead of returning it.
//
// This needs a console on the standard input, because the point of it is that
// a plain file is refused while a console is there to be taken by mistake.
// See the comment at the top of this file for how to run it.
func TestConsoleOpenTTYDeviceHonoursItsArgument(t *testing.T) {
	if !isTerminal(0) {
		t.Skip("no console on standard input, which is the only state this can fail in: " +
			"see the comment at the top of this file")
	}
	f, err := os.CreateTemp(t.TempDir(), "in")
	if err != nil {
		t.Fatalf("making a file: %v", err)
	}
	defer f.Close()

	// A plain file is not a console, so opening it as one has to fail. If the
	// argument were ignored this would take the console and succeed.
	if d, err := openTTY(int(f.Fd())); err == nil {
		_ = d.close()
		t.Error("a plain file opened as a console, so the descriptor was thrown away " +
			"and the console taken instead")
	}

	// And a negative descriptor still means the standard input, which is what
	// every caller that has not been given one passes.
	d, err := openTTY(-1)
	if err != nil {
		t.Fatalf("opening the standard input as a console: %v", err)
	}
	_ = d.close()
}

// TestConsoleDoesNotOfferNoEcho pins the Windows half of the password
// finding, which is otherwise only written down.
//
// Password asks whether the terminal is a noEchoDevice and takes the
// unlogged path when it is. The console is not one — startNoEcho exists only
// in sys_unix.go — so Windows takes readHidden, which reads through the
// logger. The Unix side of that claim became a compile error when
// tty_test.go gained its noEchoDevice assertion. This side was a paragraph,
// and a paragraph is what has gone stale three times in this document.
//
// A failure here is not a defect and does not mean anything broke. It means
// the console gained a no-echo mode, so Windows became safe and the entry in
// docs/USQL.md now says the opposite of what the code does. Fix the document,
// then delete this test.
//
// Go cannot assert at compile time that a type does not satisfy an
// interface, so this is a runtime check. It needs no console and runs
// wherever the package is tested on Windows.
func TestConsoleDoesNotOfferNoEcho(t *testing.T) {
	t.Parallel()
	if _, ok := any((*tty)(nil)).(noEchoDevice); ok {
		t.Error("the console now offers no-echo, so Password no longer takes the " +
			"logged path: the Windows part of the password entry in docs/USQL.md " +
			"is stale")
	}
}

// --------------------------------------------------------------------------
// The wake of D87 and Release, on a console that the test opens or makes.

// These tests do not need the standard input to be a console, unlike the
// tests above. They open the console of the process by name, and when the
// process has none, which is how a program started over SSH runs, they make
// one with AllocConsole. So they run from a pwsh window and over SSH alike,
// with the output redirected to a file:
//
//	rline.test.exe -test.run "TestConsoleRunAtPrompt|TestConsoleRelease" -test.v > out.txt 2>&1
//
// Each test logs which console it ran on. A test skips only when the process
// has no console and cannot make one, and its message then says what went
// unchecked.

// The console calls that golang.org/x/sys/windows does not carry.
var (
	procAllocConsole                = kernel32.NewProc("AllocConsole")
	procFreeConsole                 = kernel32.NewProc("FreeConsole")
	procReadConsoleOutputCharacterW = kernel32.NewProc("ReadConsoleOutputCharacterW")
)

// testConsole is a console that a test types into and reads the screen of.
type testConsole struct {
	// in is the input of the console, and out its screen.
	in  *os.File
	out *os.File
}

// openTestConsole returns the console of this process. When the process has
// none, it makes one with AllocConsole, and frees it when the test ends. what
// names the check, for the log and for the message of a skip.
//
// The modes of the input and of the screen are put back when the test ends.
// The test does not turn on escape sequences for the screen: a Session that
// writes to it does that, and TestConsoleOutputReadsEscapeSequences holds it.
func openTestConsole(t *testing.T, what string) *testConsole {
	t.Helper()
	how := "the console of this process"
	in, err := openConsoleFile("CONIN$")
	if err != nil {
		allocConsole(t, what, err)
		how = "a console that the test made with AllocConsole"
		if in, err = openConsoleFile("CONIN$"); err != nil {
			t.Fatalf("opening the input of the console that AllocConsole made: %v", err)
		}
	}
	t.Cleanup(func() { _ = in.Close() })
	// A test that fails leaves the input as rline left it, so it is put
	// back here, for whoever reads the console next.
	var inMode uint32
	if err := windows.GetConsoleMode(windows.Handle(in.Fd()), &inMode); err != nil {
		t.Fatalf("reading the mode of the input: %v", err)
	}
	t.Cleanup(func() { _ = windows.SetConsoleMode(windows.Handle(in.Fd()), inMode) })
	out, err := openConsoleFile("CONOUT$")
	if err != nil {
		t.Fatalf("opening the screen of the console: %v", err)
	}
	t.Cleanup(func() { _ = out.Close() })
	h := windows.Handle(out.Fd())
	var mode uint32
	if err := windows.GetConsoleMode(h, &mode); err != nil {
		t.Fatalf("reading the mode of the screen: %v", err)
	}
	t.Cleanup(func() { _ = windows.SetConsoleMode(h, mode) })
	t.Logf("%s runs on %s", what, how)
	return &testConsole{in: in, out: out}
}

// allocConsole makes a console for a process that has none, and skips the
// test when it cannot. It puts the standard handles back as they were, so
// that the rest of the run sees no change, and frees the console when the
// test ends. why is the error that said the process has no console.
func allocConsole(t *testing.T, what string, why error) {
	t.Helper()
	std := []uint32{windows.STD_INPUT_HANDLE, windows.STD_OUTPUT_HANDLE, windows.STD_ERROR_HANDLE}
	saved := make([]windows.Handle, len(std))
	for i, n := range std {
		saved[i], _ = windows.GetStdHandle(n)
	}
	if r, _, err := procAllocConsole.Call(); r == 0 {
		t.Skipf("SKIPPED, NOT CHECKED: %s was not checked on a Windows console. "+
			"This process has no console (%v), and AllocConsole failed: %v", what, why, err)
	}
	for i, n := range std {
		_ = windows.SetStdHandle(n, saved[i])
	}
	t.Cleanup(func() { _, _, _ = procFreeConsole.Call() })
}

// openConsoleFile opens CONIN$ or CONOUT$, the input or the screen of the
// console of this process, whatever the standard handles are.
func openConsoleFile(name string) (*os.File, error) {
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, fmt.Errorf("naming %s: %w", name, err)
	}
	h, err := windows.CreateFile(p, windows.GENERIC_READ|windows.GENERIC_WRITE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		return nil, fmt.Errorf("opening %s: %w", name, err)
	}
	return os.NewFile(uintptr(h), name), nil
}

// typeKeys puts keys into the input of the console as a keyboard does: each
// key goes down and comes up. A carriage return is the Enter key, and a
// control character is its letter with Ctrl held.
func (c *testConsole) typeKeys(t *testing.T, keys string) {
	t.Helper()
	records := make([]inputRecord, 0, 2*len(keys))
	for _, r := range keys {
		var virt uint16
		var state uint32
		switch {
		case r == '\r':
			virt = vkReturn
		case r < ' ':
			virt, state = uint16('A'+r-1), leftCtrlPressed
		}
		records = append(records, keyRecord(true, virt, r, state), keyRecord(false, virt, r, state))
	}
	var written uint32
	if err := writeConsoleInput(c.handle(), &records[0], uint32(len(records)), &written); err != nil {
		t.Fatalf("typing %q: %v", keys, err)
	}
	if int(written) != len(records) {
		t.Fatalf("typing %q put %d of %d events into the console", keys, written, len(records))
	}
}

// handle returns the handle of the input of the console.
func (c *testConsole) handle() windows.Handle {
	return windows.Handle(c.in.Fd())
}

// pending returns how many events wait in the input of the console.
func (c *testConsole) pending(t *testing.T) uint32 {
	t.Helper()
	n, err := pendingConsoleEvents(c.handle())
	if err != nil {
		t.Fatalf("counting the events in the console: %v", err)
	}
	return n
}

// screen returns the rows of the screen of the console, from the top to the
// row of the cursor, with the spaces at their ends taken off.
func (c *testConsole) screen(t *testing.T) []string {
	t.Helper()
	h := windows.Handle(c.out.Fd())
	var info windows.ConsoleScreenBufferInfo
	if err := windows.GetConsoleScreenBufferInfo(h, &info); err != nil {
		t.Fatalf("reading the size of the screen: %v", err)
	}
	width, rows := int(info.Size.X), int(info.CursorPosition.Y)+1
	buf := make([]uint16, width*rows)
	var read uint32
	// The fourth argument is a COORD passed by value. The screen is read
	// from its first cell, X=0 and Y=0, which packs to 0.
	r, _, err := procReadConsoleOutputCharacterW.Call(uintptr(h),
		uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0, uintptr(unsafe.Pointer(&read)))
	if r == 0 {
		t.Fatalf("reading the screen: %v", err)
	}
	screen := make([]string, rows)
	for i := range screen {
		row := string(utf16.Decode(buf[i*width : (i+1)*width]))
		screen[i] = strings.TrimRight(row, " ")
	}
	return screen
}

// waitFor reports whether text shows on the screen within timeout.
func (c *testConsole) waitFor(t *testing.T, text string, timeout time.Duration) bool {
	t.Helper()
	for end := time.Now().Add(timeout); ; time.Sleep(20 * time.Millisecond) {
		if strings.Contains(strings.Join(c.screen(t), "\n"), text) {
			return true
		}
		if time.Now().After(end) {
			return false
		}
	}
}

// TestConsoleOutputReadsEscapeSequences holds that the console that a Session
// writes to reads escape sequences from New to Close, and that Close puts
// back the mode that the console had (backlog item 141). The console is the
// file given to WithStdout. The standard output of the test is another file,
// so a Session that turns on escape sequences only for the standard output
// fails here. The screen starts with escape sequences off, as the console of
// _examples/isocline did when the recorder of D135 ran it.
//
// Markup goes to the screen three times: before the first read, as the
// banner of _examples/isocline does, after a read, and after Release. Each
// time, a row of the screen must hold the text of the markup and nothing
// else. A console that does not read escape sequences shows them as text in
// that row, such as "←[1m".
func TestConsoleOutputReadsEscapeSequences(t *testing.T) {
	t.Setenv("TERM", "")
	if err := os.Unsetenv("TERM"); err != nil {
		t.Fatal(err)
	}
	c := openTestConsole(t, "escape sequences on the output of WithStdout")
	h := windows.Handle(c.out.Fd())
	mode := func() uint32 {
		t.Helper()
		var m uint32
		if err := windows.GetConsoleMode(h, &m); err != nil {
			t.Fatalf("reading the mode of the screen: %v", err)
		}
		return m
	}
	off := mode() &^ enableVirtualTerminalProcessing
	if err := windows.SetConsoleMode(h, off); err != nil {
		t.Fatalf("turning escape sequences off for the screen: %v", err)
	}
	if mode()&enableVirtualTerminalProcessing != 0 {
		t.Fatal("the screen still reads escape sequences after the test turned them off, " +
			"so the test cannot tell whether rline turns them on")
	}
	p, err := New(WithStdin(c.in), WithStdout(c.out))
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan string, 1)
	reading, closed := false, false
	t.Cleanup(func() {
		// End a read that a failure left waiting, before the Session closes.
		if reading {
			c.typeKeys(t, "\r")
			select {
			case <-done:
			case <-time.After(2 * time.Second):
			}
		}
		if !closed {
			_ = p.Close()
		}
	})
	if !p.Interactive() {
		t.Fatal("rline does not edit on the console, so this checks nothing")
	}
	// shows writes text in bold, and holds that a row of the screen shows the
	// text alone.
	shows := func(when, text string) {
		t.Helper()
		if mode()&enableVirtualTerminalProcessing == 0 {
			t.Errorf("%s, the screen does not read escape sequences: its mode is %#x", when, mode())
		}
		if _, err := io.WriteString(p.Markup(), "[b]"+text+"[/b]\n"); err != nil {
			t.Fatalf("%s, writing markup: %v", when, err)
		}
		if !c.waitFor(t, text, 2*time.Second) {
			t.Fatalf("%s, the markup did not show, and the screen is %q", when, c.screen(t))
		}
		if screen := c.screen(t); !slices.Contains(screen, text) {
			t.Errorf("%s, no row shows %q alone, so the escape sequences show as text: the screen is %q",
				when, text, screen)
		}
	}
	shows("after New", "before-the-read")

	reading = true
	go func() {
		line, err := p.ReadLine("$ ")
		if err != nil {
			line = "error: " + err.Error()
		}
		done <- line
	}()
	// The prompt is the text "$ " and the default marker "> ".
	if !c.waitFor(t, "$ >", 2*time.Second) {
		t.Fatalf("no prompt was drawn, and the screen is %q", c.screen(t))
	}
	c.typeKeys(t, "x\r")
	select {
	case line := <-done:
		reading = false
		if line != "x" {
			t.Errorf("the line is %q, want %q", line, "x")
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("the line never came back, and the screen is %q", c.screen(t))
	}
	shows("after a read", "after-the-read")

	var during uint32
	if err := p.Release(func(*os.File) error {
		during = mode()
		return nil
	}); err != nil {
		t.Fatalf("releasing the console: %v", err)
	}
	if during != off {
		t.Errorf("Release gave the screen in mode %#x, want the mode from before rline, %#x", during, off)
	}
	shows("after Release", "after-release")

	closed = true
	if err := p.Close(); err != nil {
		t.Fatalf("closing: %v", err)
	}
	if got := mode(); got != off {
		t.Errorf("after Close the mode of the screen is %#x, want the mode from before rline, %#x", got, off)
	}
}

// TestConsoleRunAtPromptWakesTheRead checks on a Windows console what
// TestRunAtPromptWakesTheTerminal checks on a pseudo-terminal: RunAtPrompt
// wakes a ReadLine that waits for a key, through the event that the read
// waits on beside the console (D87), and a key typed after the wake still
// arrives. Nothing is typed before the wake, so the function runs only if the
// wait ends with no key. A terminal that cannot be woken runs the function
// after the next key, and then it does not run here at all.
func TestConsoleRunAtPromptWakesTheRead(t *testing.T) {
	// A console has no TERM, and rline edits on it with escape sequences.
	t.Setenv("TERM", "")
	if err := os.Unsetenv("TERM"); err != nil {
		t.Fatal(err)
	}
	c := openTestConsole(t, "the wake of D87")
	s, err := New(WithStdin(c.in), WithStdout(c.out))
	if err != nil {
		t.Fatal(err)
	}
	if !s.Interactive() {
		t.Fatal("rline does not edit on the console, so there is no wait to wake")
	}
	done := make(chan string, 1)
	go func() {
		line, err := s.ReadLine("$ ")
		if err != nil {
			line = "error: " + err.Error()
		}
		done <- line
	}()
	finished := false
	t.Cleanup(func() {
		// End a read that a failure left waiting, before the Session closes.
		if !finished {
			c.typeKeys(t, "\r")
			select {
			case <-done:
			case <-time.After(2 * time.Second):
			}
		}
		_ = s.Close()
	})
	if !c.waitFor(t, "$ ", 2*time.Second) {
		t.Fatalf("no prompt was drawn, and the screen is %q", c.screen(t))
	}
	// Give the read time to reach its wait for a key.
	time.Sleep(200 * time.Millisecond)
	if n := c.pending(t); n != 0 {
		t.Fatalf("the console holds %d events that the test did not type, so a wake cannot be told from a key", n)
	}
	ran := make(chan uint32, 1)
	s.RunAtPrompt(func(w io.Writer) error {
		// The events in the console when the function runs. A key that
		// woke the read would have been read already, so this cannot show
		// one: the check that no key was typed is the one above.
		n, _ := pendingConsoleEvents(c.handle())
		ran <- n
		return writeAtPrompt("woken\n", nil)(w)
	})
	select {
	case n := <-ran:
		if n != 0 {
			t.Errorf("the function ran with %d events in the console, want none", n)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("RunAtPrompt did not wake the read, so the wait does not watch the event of D87; the screen is %q",
			c.screen(t))
	}
	if !c.waitFor(t, "woken", 2*time.Second) {
		t.Fatalf("the function ran, and what it wrote did not show; the screen is %q", c.screen(t))
	}
	c.typeKeys(t, "x\r")
	select {
	case line := <-done:
		finished = true
		if line != "x" {
			t.Errorf("the line is %q, want %q, so the key after the wake did not arrive", line, "x")
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("the line never came back after the wake, and the screen is %q", c.screen(t))
	}
	// The line is drawn again below what the function wrote, with the key
	// typed after the wake on it. The prompt is the text "$ " and the
	// default marker "> ".
	screen := c.screen(t)
	at := slices.Index(screen, "woken")
	if at < 0 || at+1 >= len(screen) || screen[at+1] != "$ > x" {
		t.Errorf("the screen is %q, want a row %q with %q below it", screen, "woken", "$ > x")
	}
}

// TestConsoleResizeEndsTheWait checks that a change of size ends a wait for
// a key on a real console with no key, so that the edit loop draws the line
// again at once, as SIGWINCH ends the wait on Unix. The maintainer chose on
// 2026-12-05 to draw at once on Windows too, where the C draws at the next key
// (docs/PORT.md). The test puts the event that the console makes for a
// change of size into its input, and a key typed after it still arrives.
// TestAConsoleResizeEndsTheWait holds the same wait with a console of its
// own on every system.
func TestConsoleResizeEndsTheWait(t *testing.T) {
	c := openTestConsole(t, "the end of a wait at a change of size")
	d, err := openTTY(int(c.in.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.close() })
	if err := d.startRaw(); err != nil {
		t.Fatal(err)
	}
	// The pseudo console of sshd on Windows 11 starts with a FOCUS_EVENT in
	// its input. hail-win11 showed it on 2026-12-05. The input is emptied,
	// so that the check below finds only an event that came later.
	if err := windows.FlushConsoleInputBuffer(c.handle()); err != nil {
		t.Fatalf("emptying the input of the console: %v", err)
	}
	if n := c.pending(t); n != 0 {
		t.Fatalf("the console holds %d events that the test did not put there", n)
	}
	type read struct {
		b  byte
		ok bool
	}
	got := make(chan read, 1)
	go func() {
		b, ok := d.readByte(-1)
		got <- read{b, ok}
	}()
	// Give the read time to reach its wait.
	time.Sleep(200 * time.Millisecond)
	record := inputRecord{eventType: windowBufferSizeEvent}
	// The new size, 80 columns and 25 rows, as a COORD.
	record.data[0], record.data[2] = 80, 25
	var written uint32
	if err := writeConsoleInput(c.handle(), &record, 1, &written); err != nil || written != 1 {
		t.Fatalf("putting a change of size into the console: %d events, %v", written, err)
	}
	select {
	case r := <-got:
		if r.ok {
			t.Errorf("the read gave %q, want no key", r.b)
		}
	case <-time.After(2 * time.Second):
		c.typeKeys(t, "a")
		<-got
		t.Fatal("the change of size did not end the wait: the read waited on for a key, as the C does")
	}
	if !d.resizeEvent() {
		t.Error("the change of size was not noted")
	}
	c.typeKeys(t, "a")
	if b, ok := d.readByte(2 * time.Second); !ok || b != 'a' {
		t.Errorf("the key after the change of size gave %q, %t, want %q", b, ok, 'a')
	}
}

// TestConsoleReleasesTheConsole holds usql issue 508 on a Windows console,
// as TestConsumerReleasesTheTerminal holds it on a pseudo-terminal. While
// usql runs a pager through Release, rline reads no key, so the pager gets
// every key that is typed, and it gets the console in the mode that the
// console had before rline, not in raw mode. The child runs three times,
// because the reporter saw the first pager behave and the later ones not.
// After each, the next entry is read as typed.
//
// The child reads key events from the console, as a pager does on Windows.
// It reads the input of the console, not the file that Release gives it,
// because on Windows a program reads keys from the console input and writes
// to the screen. So the test also holds that Release gives the file that the
// Session writes to.
func TestConsoleReleasesTheConsole(t *testing.T) {
	t.Setenv("TERM", "")
	if err := os.Unsetenv("TERM"); err != nil {
		t.Fatal(err)
	}
	c := openTestConsole(t, "Release for usql issue 508")
	var before uint32
	if err := windows.GetConsoleMode(c.handle(), &before); err != nil {
		t.Fatalf("reading the mode of the console: %v", err)
	}
	history := filepath.Join(t.TempDir(), "history")
	cons := newConsumer(t, history, []Option{WithStdin(c.in), WithStdout(c.out)})
	if !cons.p.Interactive() {
		t.Fatal("rline does not edit on the console, so it takes no key that a child could miss")
	}
	type childStart struct {
		mode uint32
		same bool
	}
	started, got := make(chan childStart, 1), make(chan string, 1)
	cons.child = func(tty *os.File) error {
		var mode uint32
		err := windows.GetConsoleMode(c.handle(), &mode)
		started <- childStart{mode: mode, same: tty == c.out}
		if err != nil {
			got <- ""
			return fmt.Errorf("reading the mode of the console: %w", err)
		}
		var line []rune
		for {
			var record inputRecord
			var n uint32
			if err := readConsoleInput(c.handle(), &record, 1, &n); err != nil {
				got <- string(line)
				return err
			}
			if record.eventType != keyEvent {
				continue
			}
			// A key that comes up is not read, as a pager does not read it.
			// The Enter that ran \! comes up after rline has read it.
			ev := record.asKeyEvent()
			if ev.keyDown == 0 || ev.unicodeChar == 0 {
				continue
			}
			line = append(line, rune(ev.unicodeChar))
			if ev.virtualKeyCode == vkReturn {
				break
			}
		}
		got <- string(line)
		return nil
	}
	cons.start()
	t.Cleanup(func() {
		// Ctrl-D on an empty line ends the input, and with it the loop.
		c.typeKeys(t, "\x04")
		select {
		case <-cons.done:
		case <-time.After(5 * time.Second):
			t.Error("the read loop did not end at Ctrl-D")
		}
		_ = cons.p.Close()
	})
	next := func() consumerEvent {
		t.Helper()
		select {
		case ev := <-cons.events:
			return ev
		case <-time.After(5 * time.Second):
			t.Fatalf("no entry came back, and the screen is %q", c.screen(t))
		}
		return consumerEvent{}
	}
	// The rows of the screen are read without their trailing spaces, so
	// the prompt "(nc)=> " is looked for without its space.
	if !c.waitFor(t, "=>", 2*time.Second) {
		t.Fatalf("no prompt was drawn, and the screen is %q", c.screen(t))
	}
	const keys = "0123456789\r"
	for run := 1; run <= 3; run++ {
		c.typeKeys(t, `\!`+"\r")
		select {
		case st := <-started:
			if st.mode != before {
				t.Errorf("run %d: the child got the console in mode %#x, want the mode from before rline, %#x",
					run, st.mode, before)
			}
			if !st.same {
				t.Errorf("run %d: Release gave the child another file than the one the Session writes to", run)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("run %d: the child did not start, and the screen is %q", run, c.screen(t))
		}
		c.typeKeys(t, keys)
		select {
		case line := <-got:
			if line != keys {
				t.Errorf("run %d: the child read %q, want every key, %q", run, line, keys)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("run %d: the child read none of %q, so something else took the keys", run, keys)
		}
		if ev := next(); ev.err != nil {
			t.Fatalf(`run %d: \! gave %v`, run, ev.err)
		}
		c.typeKeys(t, "select 1;\r")
		if ev := next(); ev.err != nil || ev.entry != "select 1;" {
			t.Errorf("run %d: after the child the entry is %q, %v, want %q", run, ev.entry, ev.err, "select 1;")
		}
	}
	if cons.released != 3 {
		t.Errorf("Release ran the child %d times, want 3", cons.released)
	}
}

// TestAPrivateHistoryFileGetsItsOwnList reads back the access control list
// of a history file on Windows (D157). With the default mode, 0600, the new
// file and the file that SaveHistory renames over it hold a protected list
// that allows the user, SYSTEM and Administrators, and nothing else. With
// 0644 the file keeps the list that its folder passes on.
func TestAPrivateHistoryFileGetsItsOwnList(t *testing.T) {
	t.Parallel()
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	// Windows writes some SIDs back with a short name: the built-in
	// Administrator, whose SID ends in 500 and who runs the tests on
	// GitHub's runner, comes back as LA. So the entry of the user is written
	// as Windows writes it, from a descriptor that holds the SID.
	own, err := windows.SecurityDescriptorFromString("D:(A;;FA;;;" + user.User.Sid.String() + ")")
	if err != nil {
		t.Fatal(err)
	}
	userACE := strings.TrimPrefix(own.String(), "D:")
	// list returns the list of name in SDDL, and whether it is protected.
	list := func(name string) (string, bool) {
		t.Helper()
		sd, err := windows.GetNamedSecurityInfo(name, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
		if err != nil {
			t.Fatal(err)
		}
		control, _, err := sd.Control()
		if err != nil {
			t.Fatal(err)
		}
		return sd.String(), control&windows.SE_DACL_PROTECTED != 0
	}
	for _, tc := range []struct {
		name    string
		mode    fs.FileMode
		private bool
	}{
		{"0600", 0, true},
		{"0644", 0o644, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			name := filepath.Join(t.TempDir(), "history")
			ty := newTypist(t, name, WithHistoryFileMode(tc.mode))
			ty.line(t, "x1")
			for _, step := range []string{"the new file", "the file of SaveHistory"} {
				if step == "the file of SaveHistory" {
					if err := ty.s.SaveHistory(); err != nil {
						t.Fatal(err)
					}
				}
				sddl, protected := list(name)
				if protected != tc.private {
					t.Errorf("%s: the list %s is protected %t, want %t", step, sddl, protected, tc.private)
				}
				if !tc.private {
					continue
				}
				for _, ace := range []string{userACE, "(A;;FA;;;SY)", "(A;;FA;;;BA)"} {
					if !strings.Contains(sddl, ace) {
						t.Errorf("%s: the list %s does not hold %s", step, sddl, ace)
					}
				}
				if n := strings.Count(sddl, "("); n != 3 {
					t.Errorf("%s: the list %s holds %d entries, want 3", step, sddl, n)
				}
			}
		})
	}
}
