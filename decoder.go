// Reading keys: the byte stream from the terminal, and the escape sequences
// in it decoded into key codes.
//
// Ported from isocline/src/tty.c and tty_esc.c.

package rline

import (
	"bytes"
	"fmt"
	"os"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/xo/rline/internal/text"
	"github.com/xo/rline/key"
)

// --------------------------------------------------------------------------
// decoder.go

// --------------------------------------------------------------------------
// decoder.go

// Reading keys from a terminal.
//
// A keyDecoder turns a stream of bytes into key codes. It sits on a byteReader,
// which is the terminal on a real run and a fixed slice of bytes in a test.
//
// Two pushback buffers sit in front of that reader. The byte buffer holds
// input the escape decoder looked at and did not use, and the code buffer
// holds whole keys that the edit loop wants to read again.
//
// Ported from isocline/src/tty.c.

// ttyPushMax is how much either pushback buffer holds. Anything past that is
// dropped.
//
// The C code guards the byte buffer with the length of the code buffer rather
// than its own, so the byte buffer can overrun. Nothing reaches that, because
// the decoder never pushes back more than three bytes at once, but the port
// checks the buffer it is about to write to.
const ttyPushMax = 32

// defaultEscTimeout is how long the decoder waits for each byte of what a
// terminal sends whole: the rest of a character of UTF-8, the answer to a
// query, and the escape sequence that follows a second escape. The bytes of
// a key sequence wait as keyseq-timeout says (D98).
const defaultEscTimeout = 10 * time.Millisecond

// defaultKeyseqTimeout is readline's keyseq-timeout, which the decoder waits
// after an escape when no line says how long to wait.
const defaultKeyseqTimeout = 500 * time.Millisecond

// untilKey is a wait that lasts until the next byte arrives.
const untilKey time.Duration = -1

// defaultEscInitial is how long this system waits for a terminal to start an
// answer to a query, and for the byte after an escape while isocline's
// completion menu is open.
func defaultEscInitial() time.Duration {
	return escInitialFor(runtime.GOOS)
}

// escInitialFor is the wait for a named system.
//
// macOS waits twice as long, because it sends an escape and then the key when
// alt is held with a key, so a real sequence can arrive slowly. Nobody has
// measured whether a BSD does the same; the figure everywhere else is the
// Linux one. The figure comes from isocline and not from bash, and the
// maintainer chose to keep it as a difference that the terminals of macOS
// force, which D113 keeps (D114).
//
// This is a heuristic about terminal emulators rather than a system call, so
// the system is a parameter rather than a build tag. runtime.GOOS is a
// constant, so defaultEscInitial still costs nothing at run time, and taking
// the name as an argument is what lets any machine check any figure: a tagged
// file, or a branch on runtime.GOOS here, would leave each figure checkable
// only on the system that uses it. See TestEscInitialFigures.
func escInitialFor(goos string) time.Duration {
	if goos == "darwin" {
		return 200 * time.Millisecond
	}
	return 100 * time.Millisecond
}

// byteReader supplies the bytes that a keyDecoder decodes.
type byteReader interface {
	// readByte returns the next byte of input. It reports false when none
	// arrived before timeout, and then it has consumed nothing. A negative
	// timeout waits for as long as it takes.
	readByte(timeout time.Duration) (byte, bool)
}

// keyDecoder reads key codes from a terminal.
type keyDecoder struct {
	// src is where the bytes come from.
	src byteReader

	// isUTF8 says whether the input is UTF-8. When it is not, a byte above
	// 0x7f becomes a raw code point instead of being decoded, and each byte
	// is one character of the line (D111).
	isUTF8 bool

	// cLocale says that the locale is C or POSIX, whose characters are
	// ASCII. readline then reads a byte above 0x7f as a key with Meta, and
	// shows it in octal (D112). isUTF8 is false when it is true.
	cLocale bool

	// convertMeta is readline's convert-meta. When it is on, a byte above
	// 0x7f becomes a raw code point even when the input is UTF-8, so that
	// the line can read it as a key with Meta (D112). The edit loop sets it
	// while a line is read.
	convertMeta bool

	// baud is the output speed of the terminal in bits a second, or 0 when
	// the system does not say.
	baud int

	// escInitialTimeout is how long to wait for a terminal to start an
	// answer, and escTimeout how long for each byte of what a terminal sends
	// whole.
	escInitialTimeout time.Duration
	escTimeout        time.Duration

	// seqWait says how long to wait, after the keys that an escape starts,
	// for the next byte of a longer sequence. The edit loop sets it while a
	// line is read, from what the keys do there (D98). A negative wait lasts
	// until the next byte. When it is nil, a lone escape waits
	// defaultKeyseqTimeout.
	seqWait func(keys ...key.Code) time.Duration

	// waited says that the last key read was a lone escape that waited for
	// the next byte as seqWait said, and that none came.
	waited bool

	// woken runs what a wake or a change of size asked for, while the
	// decoder waits until the next byte of a key sequence comes, and
	// reports whether the wait goes on. The edit loop sets it while a line
	// is read. When it is nil, the wait ends, as a wait with a time does.
	woken func() bool

	// pushedBytes holds input read but not used, and pushedCodes whole keys
	// to be read again. Both are taken from the end.
	pushedBytes []byte
	pushedCodes []key.Code

	// input is what PushInput gave, to be read in order after the pushed
	// back bytes and before anything from src (D70).
	input []byte

	// ctrl is the terminal the bytes come from, when they come from one. It
	// is nil when they come from somewhere else, such as a test, and every
	// method that uses it checks for that.
	ctrl terminalController
}

// terminalController is a byteReader that is a terminal, so its settings can
// be changed and its signals watched.
//
// The read is load-bearing and an attempt to drop it was reverted. Inside
// this file the decoder only ever controls through this interface and reads
// through src, so the embedded byteReader looks unused; the password path in
// rline.go reads through it on purpose, because src may be wrapped by a
// logReader and the terminal underneath it never is. See readNoEcho.
type terminalController interface {
	byteReader

	// startRaw makes keys arrive one at a time, and endRaw puts the terminal
	// back the way it was.
	startRaw() error
	endRaw()

	// resizeEvent reports whether the window changed size since the last
	// call.
	resizeEvent() bool

	// asyncStop makes a waiting read return.
	asyncStop() bool

	// close puts the terminal back and stops watching its signals.
	close() error
}

// localeOf reports whether the locale that getenv names is UTF-8, and
// whether it is C or POSIX.
//
// The C code calls setlocale, which Go has no equivalent for, so this reads
// the same environment variables that setlocale reads, in the same order. A
// name that holds UTF-8 or utf8 is UTF-8, as the C code tests it. With none
// of the variables set, the locale is C. isocline counts C as UTF-8, and
// readline counts it and POSIX as locales of ASCII, where a byte above 0x7f
// is a key with Meta (D112). The system is not asked whether the locale
// exists, where the C library falls back to C for one that does not.
//
// One name that does not exist is known: the bare name UTF-8, with no
// language before it. glibc has no locale of that name, so glibc and bash
// 5.3 on Linux take it as C. rline takes it as C on every system, macOS too,
// where the system has a locale of that name (D114).
func localeOf(getenv func(string) string) (isUTF8, isC bool) {
	loc := "C"
	for _, name := range []string{"LC_ALL", "LC_CTYPE", "LANG"} {
		if v := getenv(name); v != "" {
			loc = v
			break
		}
	}
	if isBareUTF8(loc) {
		return false, true
	}
	if text.ContainsFold(loc, "UTF-8") || text.ContainsFold(loc, "utf8") {
		return true, false
	}
	return false, loc == "C" || loc == "POSIX"
}

// isBareUTF8 reports whether a locale name is the name of a codeset alone,
// UTF-8 or utf8 in any case, with no language before it.
func isBareUTF8(loc string) bool {
	return strings.EqualFold(loc, "UTF-8") || strings.EqualFold(loc, "utf8")
}

// newDecoder returns a keyDecoder that reads from src.
func newDecoder(src byteReader) *keyDecoder {
	return &keyDecoder{
		src:               src,
		isUTF8:            true,
		escInitialTimeout: defaultEscInitial(),
		escTimeout:        defaultEscTimeout,
	}
}

// pushByte puts a byte back, to be read before anything from src.
//
// The C cannot push a zero byte back. It builds a string of one character and
// hands it to a function that measures it with strlen, so a zero byte
// measures as nothing. The UTF-8 assembly pushes back whatever it did not use,
// so a zero byte in the middle of an invalid sequence was lost rather than
// read as Ctrl-Space. The differential fuzzer found this on the input f5 00
// 30. The port pushes the zero byte back (D68).
func (kd *keyDecoder) pushByte(b byte) {
	if len(kd.pushedBytes) >= ttyPushMax {
		return
	}
	kd.pushedBytes = append(kd.pushedBytes, b)
}

// readByte returns the next byte, from the pushback buffer first and from src
// after that. It reports false when nothing arrived before timeout.
func (kd *keyDecoder) readByte(timeout time.Duration) (byte, bool) {
	if n := len(kd.pushedBytes); n > 0 {
		b := kd.pushedBytes[n-1]
		kd.pushedBytes = kd.pushedBytes[:n-1]
		return b, true
	}
	if len(kd.input) > 0 {
		b := kd.input[0]
		kd.input = kd.input[1:]
		return b, true
	}
	if kd.src == nil {
		return 0, false
	}
	return kd.src.readByte(timeout)
}

// seqByte reads the next byte of a key sequence, as readByte does. A wait
// that lasts until the byte comes goes on after a wake or a change of size,
// once woken has run what they asked for. A wait with a time ends at a wake,
// as though it ran out. bash 5.3 does both: it ran a trap of SIGWINCH while
// readline waited for the rest of ESC [ D, or of Esc and f in emacs mode,
// and then read the whole sequence. A SIGWINCH during the wait of
// keyseq-timeout ended the wait.
func (kd *keyDecoder) seqByte(timeout time.Duration) (byte, bool) {
	for {
		b, ok := kd.readByte(timeout)
		if ok || timeout >= 0 || kd.woken == nil || kd.ended() || !kd.woken() {
			return b, ok
		}
	}
}

// pushCode puts a whole key back, to be returned by the next read.
func (kd *keyDecoder) pushCode(c key.Code) {
	if len(kd.pushedCodes) >= ttyPushMax {
		return
	}
	kd.pushedCodes = append(kd.pushedCodes, c)
}

// popCode takes a pushed back key, if there is one.
func (kd *keyDecoder) popCode() (key.Code, bool) {
	if n := len(kd.pushedCodes); n > 0 {
		c := kd.pushedCodes[n-1]
		kd.pushedCodes = kd.pushedCodes[:n-1]
		return c, true
	}
	return key.None, false
}

// readUTF8 reads the rest of a character that starts with c0 and returns its
// code point.
//
// It reads as many bytes as the first one allows, then decodes what it got.
// Bytes the decoder did not use are put back, so that an invalid sequence
// does not swallow the character after it.
func (kd *keyDecoder) readUTF8(c0 byte) key.Code {
	buf := make([]byte, 0, 4)
	buf = append(buf, c0)
	if c0 > 0x7F {
		if b, ok := kd.readByte(kd.escTimeout); ok {
			buf = append(buf, b)
			if c0 > 0xDF {
				if b, ok := kd.readByte(kd.escTimeout); ok {
					buf = append(buf, b)
					if c0 > 0xEF {
						if b, ok := kd.readByte(kd.escTimeout); ok {
							buf = append(buf, b)
						}
					}
				}
			}
		}
	}
	r, used := text.DecodeRune(buf)
	for i := len(buf); i > used; {
		i--
		kd.pushByte(buf[i])
	}
	return key.Code(r)
}

// readTimeout reads one key. It reports false when nothing arrived before
// timeout. A negative timeout waits for as long as it takes.
func (kd *keyDecoder) readTimeout(timeout time.Duration) (key.Code, bool) {
	kd.waited = false
	// A key that was pushed back is returned as it was. It has been through
	// modifyCode already.
	if code, ok := kd.popCode(); ok {
		return code, true
	}
	c, ok := kd.readByte(timeout)
	if !ok {
		return key.None, false
	}
	var code key.Code
	switch {
	case key.Code(c) == key.Esc:
		code = kd.readEsc()
	case c == 0:
		// A terminal sends the zero byte for ctrl+space, which readline calls
		// \C-@. isocline decodes it as key.None, which also means that no
		// key came, so nothing could be bound to it.
		code = key.Space | key.ModCtrl
	case c <= 0x7F:
		code = key.Code(c)
	case kd.isUTF8 && !kd.convertMeta:
		code = kd.readUTF8(c)
	default:
		// The input is not UTF-8, so keep the byte as a raw code point and
		// let the encoder turn it back into that byte at the end.
		code = key.Code(text.RawRune(c))
	}
	return modifyCode(code), true
}

// pending reports whether input is already waiting to be read. It reads a byte
// if there is one and puts it back, so nothing is lost.
//
// The edit loop asks this before it draws the line, and draws nothing while
// more keys are waiting, as readline skips its redisplay while typeahead is
// pending. A paste without bracketed paste otherwise draws the whole entry
// again after each of its characters (D67).
func (kd *keyDecoder) pending() bool {
	if len(kd.pushedCodes) > 0 || len(kd.pushedBytes) > 0 || len(kd.input) > 0 {
		return true
	}
	if kd.src == nil {
		return false
	}
	b, ok := kd.src.readByte(0)
	if !ok {
		return false
	}
	kd.pushByte(b)
	return true
}

// interruptWaits reports whether a Ctrl-C came with the keys that wait to
// be read. It takes from src all that came already, and keeps it to be read
// in order after what was pushed back.
//
// On a tty, Ctrl-C is a signal that bash gets at once, and the tty throws
// away the keys that came with it, so bash draws none of them (D122). The
// edit loop asks this before it draws in one row while keys wait (D147).
func (kd *keyDecoder) interruptWaits() bool {
	for kd.src != nil {
		b, ok := kd.src.readByte(0)
		if !ok {
			break
		}
		kd.input = append(kd.input, b)
	}
	return slices.Contains(kd.pushedBytes, byte(key.CtrlC)) || slices.Contains(kd.input, byte(key.CtrlC))
}

// read waits for one key and returns it. It returns key.EventStop when the
// input ended, as it does when the terminal is closed, and key.None when
// nothing arrived for some other reason.
func (kd *keyDecoder) read() key.Code {
	code, ok := kd.readTimeout(-1)
	if !ok {
		if kd.ended() {
			return key.EventStop
		}
		return key.None
	}
	return code
}

// ender is a byteReader that can tell that its input ended from a wait that
// ran out, as a terminal can.
type ender interface {
	inputEnded() bool
}

// ended reports whether the input ended.
func (kd *keyDecoder) ended() bool {
	e, ok := kd.src.(ender)
	return ok && e.inputEnded()
}

// modifyCode rewrites the keys that terminals disagree about, so that the
// edit loop sees one code for each of them whatever sent it.
//
// isocline also turns DEL, 0x7f, into backspace. rline keeps the two apart,
// because readline does and an inputrc can bind \C-h and \C-? to different
// commands (D42).
func modifyCode(code key.Code) key.Code {
	k, mods := code.NoMods(), code.Mods()
	switch {
	case k == 0x1F && mods&key.ModAlt == 0:
		// Linux sends 0x1F for ctrl+'_'. Put it back together.
		//
		// The assignment to k is not dead. It stops the rule at the end of
		// this function from taking the ctrl bit off again, because 0x1F is
		// below space and '_' is not.
		k = '_'
		code = '_' | key.ModCtrl
	case k == key.Enter && (mods == key.ModShift || mods == key.ModAlt || mods == key.ModCtrl):
		// Any one modifier with enter means a new line rather than a return.
		code = key.Linefeed
	case code == key.Tab|key.ModCtrl:
		code = key.ShiftTab
	case code == key.Down|key.ModAlt, code == '>'|key.ModAlt, code == key.End|key.ModCtrl:
		code = key.PageDown
	case code == key.Up|key.ModAlt, code == '<'|key.ModAlt, code == key.Home|key.ModCtrl:
		code = key.PageUp
	}
	// Ctrl and a letter is the control character, as a terminal sends it
	// as a byte. A terminal that reports keys as CSI u, as kitty does, sends
	// ESC [ 97 ; 5 u for Ctrl-A, and the C read it as 'a' with the control
	// key, which nothing binds (D68). A control character has no case, so
	// Shift goes too, as it does from a terminal that sends the byte.
	if mods&key.ModCtrl != 0 && ((k >= 'a' && k <= 'z') || (k >= 'A' && k <= 'Z')) {
		k &= 0x1F
		code = k | mods&^key.ModShift
	}
	// A control character already carries the control key, so do not say so
	// twice.
	if k < key.Space && mods&key.ModCtrl != 0 {
		code &^= key.ModCtrl
	}
	return code
}

// startRaw makes keys arrive one at a time. It does nothing when the bytes do
// not come from a terminal.
func (kd *keyDecoder) startRaw() error {
	if kd.ctrl == nil {
		return nil
	}
	return kd.ctrl.startRaw()
}

// endRaw puts the terminal back the way it was.
func (kd *keyDecoder) endRaw() {
	if kd.ctrl != nil {
		kd.ctrl.endRaw()
	}
}

// close puts the terminal back and stops watching its signals.
func (kd *keyDecoder) close() error {
	if kd.ctrl == nil {
		return nil
	}
	return kd.ctrl.close()
}

// resizeEvent reports whether the window changed size since the last call. It
// answers yes when there is no terminal to ask, because then there is no way
// to tell and redrawing costs less than being wrong.
func (kd *keyDecoder) resizeEvent() bool {
	if kd.ctrl == nil {
		return true
	}
	return kd.ctrl.resizeEvent()
}

// waker is a terminal whose wait for a key can be ended from another
// goroutine without ending the input, so that the edit loop can run what
// RunAtPrompt asked for (D87).
type waker interface {
	wake() bool
}

// wake makes a read that waits for a key return with no key, so that the
// edit loop looks at what RunAtPrompt asked for. It reports false when the
// terminal cannot be woken, and is safe to call from any goroutine.
func (kd *keyDecoder) wake() bool {
	w, ok := kd.ctrl.(waker)
	return ok && w.wake()
}

// asyncStop makes a read that is waiting for a key return.
func (kd *keyDecoder) asyncStop() bool {
	if kd.ctrl == nil {
		return false
	}
	return kd.ctrl.asyncStop()
}

// escDelayMax is the longest wait that setEscDelay accepts. The C code clamps
// to the same value.
const escDelayMax = time.Second

// setEscDelay sets how long the decoder waits for the byte after an escape,
// and for each byte after that. Each is held between zero and one second.
func (kd *keyDecoder) setEscDelay(initial, follow time.Duration) {
	kd.escInitialTimeout = clampDelay(initial)
	kd.escTimeout = clampDelay(follow)
}

// clampDelay holds d between zero and escDelayMax.
func clampDelay(d time.Duration) time.Duration {
	switch {
	case d < 0:
		return 0
	case d > escDelayMax:
		return escDelayMax
	}
	return d
}

// readEscResponse reads back the answer to a query that was written to the
// terminal, such as where the cursor is or what a palette colour is.
//
// escStart is the byte that follows the escape, and finalST says the answer
// ends at a bell or at ESC backslash rather than at the first byte that is
// not part of a number. max is the most bytes to keep.
//
// The first wait is twice the initial escape wait, because the terminal has
// to be given time to answer at all.
//
// Nothing useful comes back when this fails. The C code fills its buffer as
// it goes and only writes the terminating zero once it succeeds, so a failure
// leaves bytes there that are not a string and that no caller may read. This
// returns an empty string instead.
func (kd *keyDecoder) readEscResponse(escStart byte, finalST bool, max int) (string, bool) {
	c, ok := kd.readByte(2 * kd.escInitialTimeout)
	if !ok || c != '\x1B' {
		return "", false
	}
	if c, ok = kd.readByte(kd.escTimeout); !ok || c != escStart {
		return "", false
	}
	buf := make([]byte, 0, max)
	for len(buf) < max {
		c, ok := kd.readByte(kd.escTimeout)
		if !ok {
			return "", false
		}
		if finalST {
			// An operating system command ends at a bell, at ESC backslash,
			// or at the start of text byte.
			if c == '\x07' || c == '\x02' {
				break
			}
			if c == '\x1B' {
				c1, ok := kd.readByte(kd.escTimeout)
				if !ok {
					return "", false
				}
				if c1 == '\\' {
					break
				}
				kd.pushByte(c1)
			}
		} else {
			if c == '\x02' {
				break
			}
			partOfNumber := (c >= '0' && c <= '9') || text.CharSetHas("<=>?;:", c)
			if !partOfNumber {
				// Keep the byte that ended it, which names what the answer
				// was about.
				buf = append(buf, c)
				break
			}
		}
		buf = append(buf, c)
	}
	return string(buf), true
}

// --------------------------------------------------------------------------
// ttyesc.go

// Decoding escape sequences into key codes.
//
// There is no one encoding for a key. A terminal sends an escape, then a
// start byte, then optional numbers, then a final byte, and every family of
// terminal fills that in differently. The grammar the decoder accepts is:
//
//	key ::= ESC                                          # the Escape key
//	     |  ESC char                                     # alt+char
//	     |  ESC '[' special? vtcode  ';' mods '~'        # vt100
//	     |  ESC '[' special? '1'     ';' mods [A-Z]      # xterm
//	     |  ESC 'O' special? '1'     ';' mods [A-Za-z]   # SS3
//	     |  ESC '[' special? unicode ';' mods 'u'        # a code point
//
// A missing number counts as 1. The modifiers are (number - 1) as a bit set,
// where 1 is shift, 2 is alt and 4 is ctrl.
//
// Telling the Escape key from the start of a sequence needs a clock. Nothing
// follows the Escape key, so the decoder waits, and a wait that expires means
// the user pressed Escape. That is why every read here carries a timeout.
//
// Ported from isocline/src/tty_esc.c.

// decodeVT returns the key that a vt100 code stands for.
func decodeVT(code uint32) key.Code {
	switch {
	case code == 1, code == 7:
		return key.Home
	case code == 2:
		return key.Ins
	case code == 3:
		return key.Del
	case code == 4, code == 8:
		return key.End
	case code == 5:
		return key.PageUp
	case code == 6:
		return key.PageDown
	case code >= 10 && code <= 15:
		return key.F(int(1 + code - 10))
	case code == 16:
		return key.F5 // minicom
	case code >= 17 && code <= 21:
		return key.F(int(6 + code - 17))
	case code >= 23 && code <= 26:
		return key.F(int(11 + code - 23))
	case code >= 28 && code <= 29:
		return key.F(int(15 + code - 28))
	case code >= 31 && code <= 34:
		return key.F(int(17 + code - 31))
	}
	return key.None
}

// decodeXterm returns the key that an xterm final byte stands for, after
// ESC [.
func decodeXterm(final byte) key.Code {
	switch final {
	case 'A':
		return key.Up
	case 'B':
		return key.Down
	case 'C':
		return key.Right
	case 'D':
		return key.Left
	case 'E':
		return '5' // the 5 in the middle of the number pad
	case 'F':
		return key.End
	case 'H':
		return key.Home
	case 'Z':
		return key.Tab | key.ModShift
	// FreeBSD.
	case 'I':
		return key.PageUp
	case 'L':
		return key.Ins
	case 'M':
		return key.F1
	case 'N':
		return key.F2
	case 'O':
		return key.F3
	case 'P':
		// This differs from the usual table, which calls it F1.
		return key.F4
	case 'Q':
		return key.F5
	case 'R':
		return key.F6
	case 'S':
		return key.F7
	case 'T':
		return key.F8
	// Mach.
	case 'U':
		return key.PageDown
	case 'V':
		return key.PageUp
	case 'W':
		return key.F11
	case 'X':
		return key.F12
	case 'Y':
		return key.End
	}
	return key.None
}

// decodeSS3 returns the key that an SS3 final byte stands for, after ESC O.
// The lower case finals are the number pad.
func decodeSS3(final byte) key.Code {
	switch final {
	case 'A':
		return key.Up
	case 'B':
		return key.Down
	case 'C':
		return key.Right
	case 'D':
		return key.Left
	case 'E':
		return '5'
	case 'F':
		return key.End
	case 'H':
		return key.Home
	case 'I':
		return key.Tab
	case 'Z':
		return key.Tab | key.ModShift
	case 'M':
		return key.Linefeed
	case 'P':
		return key.F1
	case 'Q':
		return key.F2
	case 'R':
		return key.F3
	case 'S':
		return key.F4
	// Mach.
	case 'T':
		return key.F5
	case 'U':
		return key.F6
	case 'V':
		return key.F7
	case 'W':
		return key.F8
	case 'X':
		return key.F9 // '=' on a vt220
	case 'Y':
		return key.F10
	// The number pad.
	case 'a':
		return key.Up
	case 'b':
		return key.Down
	case 'c':
		return key.Right
	case 'd':
		return key.Left
	case 'j':
		return '*'
	case 'k':
		return '+'
	case 'l':
		return ','
	case 'm':
		return '-'
	case 'n':
		return key.Del
	case 'o':
		return '/'
	case 'p':
		return key.Ins
	case 'q':
		return key.End
	case 'r':
		return key.Down
	case 's':
		return key.PageDown
	case 't':
		return key.Left
	case 'u':
		return '5'
	case 'v':
		return key.Right
	case 'w':
		return key.Home
	case 'x':
		return key.Up
	case 'y':
		return key.PageUp
	}
	return key.None
}

// readCSINum reads a decimal number. peek is the byte already in hand, and
// the result is the byte the number stopped on and the number itself. A
// number that is not there at all reads as 1.
//
// A digit only counts once the byte after it has arrived. So a sequence that
// ends on a digit loses that digit, and "ESC [ 1" reads its number as 1
// rather than as 1 from the digit.
func (kd *keyDecoder) readCSINum(peek byte, timeout time.Duration) (byte, uint32) {
	num := uint32(1)
	count, value := 0, uint32(0)
	for peek >= '0' && peek <= '9' && count < 16 {
		digit := uint32(peek - '0')
		next, ok := kd.seqByte(timeout)
		if !ok {
			break
		}
		peek = next
		count++
		value = 10*value + digit
	}
	if count > 0 {
		num = value
	}
	return peek, num
}

// readCSI reads the rest of a sequence after its start byte. c1 is '[' for a
// CSI sequence and 'O' for an SS3 one, peek is the byte after that, and mods
// holds the modifiers found so far.
func (kd *keyDecoder) readCSI(c1, peek byte, mods key.Code, timeout time.Duration) key.Code {
	// Linux sometimes sends a second start byte, as in ESC [ [ 15 ~ for F5.
	// The C also takes 'O' as one. rline does not, because ESC [ O is focus
	// out, and the C then read the next key, which comes much later, as the
	// end of the sequence: ESC [ O and a, typed apart, lost the a, as bash
	// 5.3 does not. This is a departure, which docs/PORT.md lists.
	if c1 == '[' && text.CharSetHas("[o", peek) {
		start := peek
		if next, ok := kd.seqByte(timeout); ok {
			peek = next
			c1 = start
		}
	}
	// A private sequence starts with one of these. The byte is read and kept
	// only so that it can be put back, because nothing else uses it.
	if text.CharSetHas(":<=>?", peek) {
		special := peek
		next, ok := kd.seqByte(timeout)
		if !ok {
			kd.pushByte(special)
			return key.Code(c1) | key.ModAlt
		}
		peek = next
	}
	// Up to two numbers, both of which default to 1. readCSINum supplies the
	// default for the first one, and the second stays 1 unless a ';' brings
	// it.
	num2 := uint32(1)
	peek, num1 := kd.readCSINum(peek, timeout)
	if peek == ';' {
		next, ok := kd.seqByte(timeout)
		if !ok {
			return key.None
		}
		peek, num2 = kd.readCSINum(next, timeout)
	}
	final := peek
	modifiers := mods

	// Fold the shapes that only one family of terminal sends into the shape
	// that the tables below expect.
	switch {
	case (final == '@' || final == '9') && c1 == '[' && num1 == 1:
		// Delete and Insert on Mach.
		if final == '@' {
			num1 = 3
		} else {
			num1 = 2
		}
		final = '~'
	case final == '^' || final == '$' || final == '@':
		// Eterm, rxvt and urxvt put the modifier in the final byte.
		switch final {
		case '^':
			modifiers |= key.ModCtrl
		case '$':
			modifiers |= key.ModShift
		case '@':
			modifiers |= key.ModShift | key.ModCtrl
		}
		final = '~'
	case c1 == '[' && final >= 'a' && final <= 'd':
		// Eterm sends lower case for shift and an arrow. This does not catch
		// ESC [ .. u, which is a code point.
		modifiers |= key.ModShift
		final = 'A' + (final - 'a')
	}

	// Haiku puts the modifier in the first number rather than the second.
	if (c1 == 'O' || (c1 == '[' && final != '~' && final != 'u')) &&
		num2 == 1 && num1 > 1 && num1 <= 8 {
		num2, num1 = num1, 1
	}

	// The second number carries the modifiers, as a bit set of one less.
	// Caps Lock adds 64 to the set and Num Lock 128, as kitty sends them. The
	// C then read no modifier at all, so Ctrl-A with Caps Lock on was 'a'.
	// The port takes the two locks out of the set (D68).
	if num2 > 1 {
		num2 = (num2-1)&^(64|128) + 1
	}
	if num2 > 1 && num2 <= 9 {
		if num2 == 9 {
			num2 = 3 // iTerm2 in xterm mode
		}
		num2--
		if num2&0x1 != 0 {
			modifiers |= key.ModShift
		}
		if num2&0x2 != 0 {
			modifiers |= key.ModAlt
		}
		if num2&0x4 != 0 {
			modifiers |= key.ModCtrl
		}
	}

	code := key.None
	switch {
	case final == '~' && num1 == 200 && c1 == '[':
		// The start of a paste, in bracketed paste mode. The paste itself is
		// read by readPaste, when the command bound to this key asks for it.
		code = keyPaste
	case final == '~':
		code = decodeVT(num1)
	case c1 == '[' && final == 'u':
		code = key.Code(num1)
	case c1 == 'O' && ((final >= 'A' && final <= 'Z') || (final >= 'a' && final <= 'z')):
		code = decodeSS3(final)
	case num1 == 1 && final >= 'A' && final <= 'Z':
		code = decodeXterm(final)
	case c1 == '[' && final == 'R':
		// A report of where the cursor is, which term.c asks for and reads
		// back itself. It is not a key.
		code = key.None
	}
	if c1 == '[' && (final == 'I' || final == 'O') && num1 == 1 && num2 == 1 && modifiers == 0 {
		// A terminal sends ESC [ I when its window gets the focus and ESC [ O
		// when it loses it, once a program asks with ESC [ ? 1004 h and does
		// not turn it off again. The C read them as PageUp, as the FreeBSD
		// console sends it, and as F3, so that a switch of windows ran a
		// command. Each is a key of its own here, which nothing binds, so it
		// rings the bell, as readline rings it for the two sequences that it
		// binds to nothing (D68). An inputrc file can bind them. The FreeBSD
		// console is a dumb terminal for rline, which reads lines from it
		// without editing.
		code = keyFocusIn
		if final == 'O' {
			code = keyFocusOut
		}
	}
	if code == key.None {
		return key.None
	}
	return code | modifiers
}

// keyPaste is the key that ESC [ 200 ~ decodes to: the start of a paste, in
// bracketed paste mode. readline binds it to bracketed-paste-begin. It is
// rline's own, and the key package does not export it.
const keyPaste = key.Virt + 0x200

// keyFocusIn and keyFocusOut are the keys that ESC [ I and ESC [ O decode to:
// the notifications that a terminal sends when its window gets and loses the
// focus. Nothing binds them. They are rline's own, as keyPaste is.
const (
	keyFocusIn  = key.Virt + 0x201
	keyFocusOut = key.Virt + 0x202
)

// pasteEnd is what a terminal sends after a paste, in bracketed paste mode.
const pasteEnd = "\x1b[201~"

// pasteOn and pasteOff turn bracketed paste mode on and off. readline writes
// these, and not what terminfo gives, and so does rline (D66). readline
// writes a carriage return after the sequence that turns it off, and so does
// rline (D78). They go to the terminal that the keys come from, beside the
// settings that raw mode changes, so the log of WithLogger does not hold
// them.
const (
	pasteOn  = "\x1b[?2004h"
	pasteOff = "\x1b[?2004l\r"
)

// paster is a terminalController that can turn on bracketed paste mode while
// it is in raw mode.
type paster interface {
	setPaste(on bool)
}

// setPaste says whether startRaw turns on bracketed paste mode, and reports
// whether it will. It does nothing when the terminal has no such mode, as the
// Windows console has none.
func (kd *keyDecoder) setPaste(on bool) bool {
	p, ok := kd.ctrl.(paster)
	if !ok {
		return false
	}
	p.setPaste(on)
	return on
}

// signalCatcher is a terminalController that catches signals while a line is
// read.
type signalCatcher interface {
	setHandledSignals(handled func(sig os.Signal) bool)
}

// setHandledSignals says which signals the program handles, so that the
// terminal does not catch them (D170).
func (kd *keyDecoder) setHandledSignals(handled func(sig os.Signal) bool) {
	if c, ok := kd.ctrl.(signalCatcher); ok {
		c.setHandledSignals(handled)
	}
}

// readPaste reads the text of a paste, after keyPaste, up to pasteEnd. It
// reads bytes and not keys, so that an escape sequence in the paste stays
// text. It waits for as long as the paste takes, through a wake or a change of
// size as seqByte does, and returns what it has when the input ends.
func (kd *keyDecoder) readPaste() string {
	var buf []byte
	for !bytes.HasSuffix(buf, []byte(pasteEnd)) {
		b, ok := kd.seqByte(-1)
		if !ok {
			return string(buf)
		}
		buf = append(buf, b)
	}
	return string(buf[:len(buf)-len(pasteEnd)])
}

// readOSC reads an operating system command to its end and throws it away.
//
// These arrive when a query that term.c sent is answered later than expected,
// so the answer turns up in the middle of typing. It ends at a bell, at
// ESC backslash, or at any byte below the bell, which is put back.
func (kd *keyDecoder) readOSC(peek byte, timeout time.Duration) key.Code {
	for {
		c := peek
		if c <= '\x07' {
			if c != '\x07' {
				kd.pushByte(c)
			}
			break
		}
		if c == '\x1B' {
			c1, ok := kd.readByte(timeout)
			if !ok {
				break
			}
			if c1 == '\\' {
				break
			}
			kd.pushByte(c1)
		}
		next, ok := kd.readByte(timeout)
		if !ok {
			break
		}
		peek = next
	}
	return key.None
}

// wait returns how long to wait for the next byte after the keys that an
// escape started, as seqWait says.
func (kd *keyDecoder) wait(keys ...key.Code) time.Duration {
	if kd.seqWait == nil {
		if len(keys) == 1 {
			return defaultKeyseqTimeout
		}
		return untilKey
	}
	return kd.seqWait(keys...)
}

// readEsc reads a key that starts with an escape.
//
// It waits for each byte as readline waits for the next key of a sequence
// (D98). Where the keys so far do something on their own, as Esc does in vi
// insert mode, it waits keyseq-timeout, and where they only start a longer
// sequence, as ESC [ 3 starts Delete, it waits until the next byte comes.
// Nothing arriving in time means the user pressed the Escape key. This is a
// departure from the C, which waits 100 ms for the byte after the escape and
// 10 ms for each byte after that, so that the Delete key with its bytes 30 ms
// apart became other keys.
//
// An escape before a byte that starts no sequence the decoder knows is the
// Escape key as well, and the bytes after it are read again as keys of their
// own. isocline reads ESC and a byte as alt and that byte. rline leaves that
// choice to the keymap, where Esc is a prefix, as it is in readline (D46).
func (kd *keyDecoder) readEsc() key.Code {
	var mods key.Code
	peek, ok := kd.seqByte(kd.wait(key.Esc))
	if !ok {
		kd.waited = true
		return key.Esc
	}
	// macOS sends ESC ESC [ A for alt and an arrow, so a second escape before
	// a sequence is an alt modifier. Before anything else it is a second
	// Escape key, which the switch below puts back. readline binds no such
	// sequence, and the terminal sends it whole, so the wait is short.
	if key.Code(peek) == key.Esc {
		next, ok := kd.readByte(kd.escTimeout)
		if !ok {
			return kd.escThen(peek)
		}
		peek = next
		mods |= key.ModAlt
	}
	// The bytes read after the escape, for when they turn out to start no
	// sequence.
	read := []byte{peek}
	if mods&key.ModAlt != 0 {
		read = []byte{'\x1B', peek}
	}
	switch peek {
	case '[', 'O':
		// isocline also starts SS3 at 'o' and '?', as Eterm sends them. rline
		// reads both as readline does, as Escape and then the byte, so that
		// M-? typed fast with the next key stays two keys (D59).
		next, ok := kd.seqByte(kd.wait(key.Esc, key.Code(peek)))
		if !ok {
			return kd.escThen(read...)
		}
		// The bytes after these only start a sequence, so each waits until
		// it comes, as readline waits for the rest of \e[3~.
		return kd.readCSI(peek, next, mods, untilKey)
	case ']':
		// An operating system command is the answer to a query, which the
		// terminal sends whole. readline binds no sequence that starts so.
		next, ok := kd.readByte(kd.escTimeout)
		if !ok {
			return kd.escThen(read...)
		}
		return kd.readOSC(next, kd.escTimeout)
	}
	return kd.escThen(read...)
}

// escThen puts back the bytes that were read after an escape, in order, and
// returns the Escape key. A zero byte is put back too, because here it is
// the key ctrl+@ and not a byte of a broken character, which is what
// pushByte drops.
func (kd *keyDecoder) escThen(read ...byte) key.Code {
	for i := len(read) - 1; i >= 0; i-- {
		if len(kd.pushedBytes) < ttyPushMax {
			kd.pushedBytes = append(kd.pushedBytes, read[i])
		}
	}
	return key.Esc
}

// --------------------------------------------------------------------------
// winkey.go

// Turning a key press into the escape sequence a terminal would have sent.
//
// Windows does not hand a program a stream of bytes. It hands it key events,
// each naming a virtual key, a character and which modifiers were held. So
// the Windows side turns every event back into the sequence a Unix terminal
// would have sent, pushes that into the same buffer the decoder reads from,
// and lets the decoder do the rest. Everything below this point is then
// shared between the systems.
//
// These sit above the part of tty.c that is compiled per system, so they are
// not behind a build tag here either, and the recorded cases for them come
// from a probe built on any system rather than only on Windows.
//
// Ported from isocline/src/tty.c.

// csiMods returns the number a CSI sequence uses to name which modifier keys
// were held. It counts from one, and each modifier adds a bit.
func csiMods(mods key.Code) uint32 {
	m := uint32(1)
	if mods&key.ModShift != 0 {
		m++
	}
	if mods&key.ModAlt != 0 {
		m += 2
	}
	if mods&key.ModCtrl != 0 {
		m += 4
	}
	return m
}

// pushBytes puts a whole sequence back, so that its first byte is read first.
//
// The buffer is a stack, so the bytes go in backwards. A zero byte ends the
// sequence and everything from it is dropped, because the C code measures
// what it is given with strlen.
func (kd *keyDecoder) pushBytes(s string) {
	n := text.LimitToLength(s)
	if n <= 0 || len(kd.pushedBytes)+n > ttyPushMax {
		return
	}
	for i := n - 1; i >= 0; i-- {
		kd.pushedBytes = append(kd.pushedBytes, s[i])
	}
}

// csiVTSequence returns the sequence for a key that a terminal names by
// number, such as Delete or Page Up.
func csiVTSequence(mods key.Code, vtcode uint32) string {
	return fmt.Sprintf("\x1B[%d;%d~", vtcode, csiMods(mods))
}

// csiXtermSequence returns the sequence for a key that a terminal names by a
// letter, such as an arrow or Home.
func csiXtermSequence(mods key.Code, xcode byte) string {
	return fmt.Sprintf("\x1B[1;%d%c", csiMods(mods), xcode)
}

// csiUnicodeSequence returns what to send for a character.
//
// A character that a terminal would have sent as itself is sent as itself,
// which keeps the common case cheap and keeps the bytes a program sees the
// same as on any other system. That covers plain ASCII with no modifier, a
// control character with ctrl held, and a printable character with shift
// held. Everything else needs the sequence that names the character and the
// modifiers.
func csiUnicodeSequence(mods key.Code, code uint32) string {
	plain := code < 0x80 && mods == 0
	control := mods == key.ModCtrl && code < uint32(key.Space) &&
		code != uint32(key.Tab) && code != uint32(key.Enter) &&
		code != uint32(key.Linefeed) && code != uint32(key.Backspace)
	shifted := mods == key.ModShift && code >= uint32(key.Space) && code <= uint32(key.Rubout)
	if plain || control || shifted {
		return string([]byte{byte(code)})
	}
	return fmt.Sprintf("\x1B[%d;%du", code, csiMods(mods))
}

// consoleKeySequence returns what to send for a character that a key of a
// Windows console typed. With Alt held, it is an escape and then what the
// key sends without Alt, as a Unix terminal sends it. readline reads the
// escape as Meta, so Alt+b is M-b, Alt+Enter is M-C-m, and Ctrl+Alt+b is
// M-C-b.
//
// This departs from the C, which sends ESC [ 98 ; 3 u for Alt+b. The
// decoder reads that as b with Alt, which no keymap of readline binds, so
// on hail-win11 on 2026-12-05 no Meta key did anything (backlog item 190).
// docs/PORT.md lists the departure.
//
// A character above ASCII goes after the escape as UTF-8, as a Unix
// terminal sends it. As a sequence, it would follow the escape with another
// escape, which the decoder reads as Alt again, as macOS sends Alt and an
// arrow.
func consoleKeySequence(mods key.Code, code uint32) string {
	if mods&key.ModAlt == 0 {
		return csiUnicodeSequence(mods, code)
	}
	mods &^= key.ModAlt
	if code >= 0x80 && mods&^key.ModShift == 0 && utf8.ValidRune(rune(code)) {
		return "\x1B" + string(rune(code))
	}
	return "\x1B" + csiUnicodeSequence(mods, code)
}

// pushCSIVT pushes the sequence for a key named by number.
func (kd *keyDecoder) pushCSIVT(mods key.Code, vtcode uint32) {
	kd.pushBytes(csiVTSequence(mods, vtcode))
}

// pushCSIXterm pushes the sequence for a key named by a letter.
func (kd *keyDecoder) pushCSIXterm(mods key.Code, xcode byte) {
	kd.pushBytes(csiXtermSequence(mods, xcode))
}

// pushCSIUnicode pushes a character.
func (kd *keyDecoder) pushCSIUnicode(mods key.Code, code uint32) {
	kd.pushBytes(csiUnicodeSequence(mods, code))
}

// --------------------------------------------------------------------------
// The wait of a Windows console for a key.

// consoleInput is the input of a Windows console, as waitConsoleKey reads
// it. The tty of sys_windows.go is one. waitConsoleKey has no build tag, so
// that every system tests it with a console of its own.
type consoleInput interface {
	// hasBytes reports whether bytes built from an event wait to be read.
	hasBytes() bool

	// consoleEvents returns how many events wait in the input.
	consoleEvents() (uint32, error)

	// waitConsoleEvent waits up to timeout for an event or a wake, and
	// reports whether an event is there to read. A negative timeout waits
	// for as long as it takes.
	waitConsoleEvent(timeout time.Duration) bool

	// readConsoleEvent reads one event and turns it into bytes to read, if
	// it is a key. It reports whether it read an event, and whether the
	// event was a change of size.
	readConsoleEvent() (ok, resized bool)
}

// waitConsoleKey reads the events of c until one turns into bytes to read, a
// change of size comes, or the wait runs out. A negative timeout waits for
// as long as it takes.
//
// A change of size ends the wait with no key, as SIGWINCH ends it on Unix.
// The edit loop then finds the change with resizeEvent and draws the line
// again at once, as bash 5.3 draws it on SIGWINCH. The C notes the event and
// waits on for a key, so it draws at the next key. docs/PORT.md lists this.
func waitConsoleKey(c consoleInput, timeout time.Duration) {
	for !c.hasBytes() {
		if timeout >= 0 && !consoleWaiting(c, &timeout) {
			return
		}
		if timeout < 0 {
			// The wait watches for a wake too, which returns with no key
			// (D87).
			if count, err := c.consoleEvents(); err == nil && count == 0 && !c.waitConsoleEvent(-1) {
				return
			}
		}
		if ok, resized := c.readConsoleEvent(); !ok || resized {
			return
		}
	}
}

// consoleWaiting reports whether an event of c is there to read, waiting up
// to timeout for one and taking what it waited off the timeout.
func consoleWaiting(c consoleInput, timeout *time.Duration) bool {
	count, err := c.consoleEvents()
	if err != nil {
		return false
	}
	if count > 0 {
		return true
	}
	if *timeout == 0 {
		return false
	}
	start := time.Now()
	if !c.waitConsoleEvent(*timeout) {
		return false
	}
	*timeout -= time.Since(start)
	if *timeout < 0 {
		*timeout = 0
	}
	return true
}
