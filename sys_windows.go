//go:build windows

// The Windows console.
//
// Windows does not hand a program a stream of bytes from the terminal. It
// hands it key events, each naming a virtual key, a character and which
// modifiers were down, so this file reads those events and builds the escape
// sequences the rest of the port expects. It also turns on the console flag
// that makes escape sequences mean something on the way out, and asks the
// console how wide it is.

package rline

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/xo/rline/internal/text"
	"github.com/xo/rline/key"
	"golang.org/x/sys/windows"
)

// --------------------------------------------------------------------------
// ttydev_windows.go

// The Windows console.
//
// Windows does not hand a program a stream of bytes from the terminal. It
// hands it key events, each naming a virtual key, a character and which
// modifiers were held. So this turns every event back into the escape
// sequence a Unix terminal would have sent, and hands those bytes on. The
// decoder above it is the same one every system uses, which is how the C code
// keeps one decoder rather than two.
//
// The sequences themselves are built in winkey.go, which is not behind a
// build tag, because the functions that build them sit above the part of
// tty.c that is compiled per system. So they are checked against the C on
// every system rather than only on this one.
//
// Ported from isocline/src/tty.c.

// Console modes. Raw mode keeps the ability to select text with the mouse,
// and asks for the events that say the window changed size. It deliberately
// leaves out the modes that would have the console interpret keys itself.
const (
	enableWindowInput   = 0x0008
	enableQuickEditMode = 0x0040
	// enableExtendedFlags has to be on for enableQuickEditMode to mean
	// anything. The console turns it on by itself when quick edit is asked
	// for and hands it back on the next read, so asking for it makes what
	// comes back match what went in.
	enableExtendedFlags = 0x0080

	rawConsoleMode = enableExtendedFlags | enableQuickEditMode | enableWindowInput
)

// enableVirtualTerminalProcessing makes the console read the escape
// sequences that are written to it, rather than printing them.
const enableVirtualTerminalProcessing = 0x0004

// The virtual keys that have no character of their own.
const (
	vkTab    = 0x09
	vkReturn = 0x0D
	vkMenu   = 0x12 // the Alt key
	vkShift  = 0x10
	vkPrior  = 0x21 // Page Up
	vkNext   = 0x22 // Page Down
	vkEnd    = 0x23
	vkHome   = 0x24
	vkLeft   = 0x25
	vkUp     = 0x26
	vkRight  = 0x27
	vkDown   = 0x28
	vkDelete = 0x2E
	vkF1     = 0x70
	vkF5     = 0x74
	vkF6     = 0x75
	vkF10    = 0x79
	vkF11    = 0x7A
	vkF12    = 0x7B
)

// tty is the console that keys arrive on.
type tty struct {
	handle windows.Handle

	// mu guards the mode, because the mode is put back from elsewhere when
	// the program is stopping.
	mu         sync.Mutex
	origMode   uint32
	rawEnabled bool

	// pending holds the bytes of the sequence built from the last key event,
	// in the order they are to be read.
	pending []byte

	// surrogate holds the first half of a character that arrived in two
	// events, which is how Windows sends anything above U+FFFF.
	surrogate uint32

	// resized is set when the window changes size.
	resized atomic.Bool

	// woken is an event that a wait for a key watches beside the console,
	// so that wake can end the wait from another goroutine (D87). It is 0
	// when the event could not be made.
	woken windows.Handle
}

// isTerminal reports whether the standard input is a console.
//
// The argument is ignored on purpose: this answers "is there a keyboard",
// which is always about the standard input. Do not give it a second meaning.
// Two faults on this platform came from one function standing for two
// questions — writesToTerminal asked this one about the output, and
// openTTY took a descriptor and threw it away — so anything that wants
// to ask about a particular stream has its own function. fileIsTerminal asks
// about a file, and openTTY now honours the descriptor it is handed.
func isTerminal(_ int) bool {
	h, err := windows.GetStdHandle(windows.STD_INPUT_HANDLE)
	if err != nil {
		return false
	}
	var mode uint32
	return windows.GetConsoleMode(h, &mode) == nil
}

// fileIsTerminal reports whether f is a console.
//
// This asks about f, unlike isTerminal, which asks about the standard input
// whatever it is handed. A handle is what Windows answers for, and f.Fd()
// returns one rather than a descriptor, so it can be asked about directly.
func fileIsTerminal(f *os.File) bool {
	var mode uint32
	return windows.GetConsoleMode(windows.Handle(f.Fd()), &mode) == nil
}

// childSignals are the signals that a key raises at the console. Go reads
// Ctrl-C and Ctrl-Break as os.Interrupt. The console sends them to every
// process attached to it, so a program that runs a pager gets them as well as
// the pager. Session.Release keeps them from ending the program while it has
// given the console away.
var childSignals = []os.Signal{os.Interrupt}

// openTTY prepares the console for reading keys. The file descriptor is
// ignored, for the reason isTerminal gives.
func openTTY(fd int) (*tty, error) {
	// A negative descriptor means the standard input, as it does on Unix.
	// Anything else is a handle the caller gave, because f.Fd() on Windows
	// returns a handle rather than a descriptor.
	//
	// This used to ignore its argument and always take the standard input,
	// which made WithStdin silently do nothing: the caller's
	// stream was accepted, discarded, and the console read instead, in
	// editing mode, so it looked as though it had worked. Found by the
	// windows-vm session, by passing a file that already held a line and
	// watching ReadLine wait for the keyboard.
	h := windows.Handle(uintptr(fd)) //nolint:gosec // a handle, not a size
	if fd < 0 {
		var err error
		if h, err = windows.GetStdHandle(windows.STD_INPUT_HANDLE); err != nil {
			return nil, fmt.Errorf("taking the console handle: %w", errNotATerminal)
		}
	}
	var mode uint32
	if err := windows.GetConsoleMode(h, &mode); err != nil {
		return nil, fmt.Errorf("reading the console mode: %w", errNotATerminal)
	}
	d := &tty{handle: h, origMode: mode}
	// An event that resets itself once a wait sees it.
	if ev, err := windows.CreateEvent(nil, 0, 0, nil); err == nil {
		d.woken = ev
	}
	return d, nil
}

// close puts the console back the way it was.
func (ty *tty) close() error {
	ty.endRaw()
	if ty.woken != 0 {
		_ = windows.CloseHandle(ty.woken)
		ty.woken = 0
	}
	return nil
}

// wake makes a wait for a key return with no key (D87).
func (ty *tty) wake() bool {
	return ty.woken != 0 && windows.SetEvent(ty.woken) == nil
}

// waitConsoleEvent waits up to timeout for a console event or a wake, and
// reports whether an event is there to read. A negative timeout waits for as
// long as it takes.
func (ty *tty) waitConsoleEvent(timeout time.Duration) bool {
	ms := uint32(windows.INFINITE)
	if timeout >= 0 {
		ms = uint32(timeout / time.Millisecond)
	}
	if ty.woken == 0 {
		res, err := windows.WaitForSingleObject(ty.handle, ms)
		return err == nil && res == windows.WAIT_OBJECT_0
	}
	res, err := windows.WaitForMultipleObjects([]windows.Handle{ty.handle, ty.woken}, false, ms)
	return err == nil && res == windows.WAIT_OBJECT_0
}

// startRaw puts the console into the mode that delivers keys one at a time.
func (ty *tty) startRaw() error {
	ty.mu.Lock()
	defer ty.mu.Unlock()
	if ty.rawEnabled {
		return nil
	}
	if err := windows.GetConsoleMode(ty.handle, &ty.origMode); err != nil {
		return fmt.Errorf("reading the console mode: %w", err)
	}
	if err := windows.SetConsoleMode(ty.handle, rawConsoleMode); err != nil {
		return fmt.Errorf("putting the console into raw mode: %w", err)
	}
	ty.rawEnabled = true
	return nil
}

// endRaw puts the console back the way it was.
func (ty *tty) endRaw() {
	ty.mu.Lock()
	defer ty.mu.Unlock()
	if !ty.rawEnabled {
		return
	}
	if err := windows.SetConsoleMode(ty.handle, ty.origMode); err != nil {
		return
	}
	ty.rawEnabled = false
}

// readByte returns the next byte of the sequence built from a key event,
// reading another event when the last one has been used up.
func (ty *tty) readByte(timeout time.Duration) (byte, bool) {
	if b, ok := ty.takePending(); ok {
		return b, true
	}
	waitConsoleKey(ty, timeout)
	return ty.takePending()
}

// takePending returns the next byte already built, if there is one.
func (ty *tty) takePending() (byte, bool) {
	if len(ty.pending) == 0 {
		return 0, false
	}
	b := ty.pending[0]
	ty.pending = ty.pending[1:]
	return b, true
}

// push adds a sequence to what is waiting to be read.
//
// A zero byte ends it and everything from there is dropped, which is what the
// C code does by measuring the sequence with strlen.
func (ty *tty) push(s string) {
	if n := text.LimitToLength(s); n > 0 {
		ty.pending = append(ty.pending, s[:n]...)
	}
}

// hasBytes reports whether bytes built from an event wait to be read.
func (ty *tty) hasBytes() bool {
	return len(ty.pending) > 0
}

// consoleEvents returns how many events wait in the input of the console.
func (ty *tty) consoleEvents() (uint32, error) {
	return pendingConsoleEvents(ty.handle)
}

// readConsoleEvent reads one event of the console and turns it into bytes to
// read, if it is a key. It reports whether it read an event, and whether the
// event was a change of size.
func (ty *tty) readConsoleEvent() (ok, resized bool) {
	var record inputRecord
	var read uint32
	if err := readConsoleInput(ty.handle, &record, 1, &read); err != nil || read != 1 {
		return false, false
	}
	ty.handleEvent(&record)
	return true, record.eventType == windowBufferSizeEvent
}

// handleEvent turns one console event into bytes to be read, if it is a key
// press that means anything.
func (ty *tty) handleEvent(record *inputRecord) {
	if record.eventType == windowBufferSizeEvent {
		ty.resized.Store(true)
		return
	}
	if record.eventType != keyEvent {
		return
	}
	ev := record.asKeyEvent()

	state := ev.controlKeyState
	// A shift release has to be handled on its own, or letting go of shift
	// looks like shift being held.
	if ev.keyDown == 0 && ev.virtualKeyCode == vkShift {
		state &^= shiftPressed
	}
	// AltGr arrives as left ctrl and right alt together, and means neither.
	const altGr = leftCtrlPressed | rightAltPressed
	if state&altGr == altGr {
		state &^= altGr
	}

	var mods key.Code
	if state&(leftCtrlPressed|rightCtrlPressed) != 0 {
		mods |= key.ModCtrl
	}
	if state&(leftAltPressed|rightAltPressed) != 0 {
		mods |= key.ModAlt
	}
	if state&shiftPressed != 0 {
		mods |= key.ModShift
	}

	// Only a key going down counts, except for Alt coming up, which is how a
	// character pasted by holding Alt and typing its number arrives.
	if ev.keyDown == 0 && ev.virtualKeyCode != vkMenu {
		return
	}

	chr := uint32(ev.unicodeChar)
	if chr == 0 {
		ty.pushVirtualKey(mods, ev.virtualKeyCode)
		return
	}
	switch {
	case chr >= 0xD800 && chr <= 0xDBFF:
		// The first half of a character above U+FFFF. Keep it until the
		// second half arrives.
		ty.surrogate = chr - 0xD800
		return
	case chr >= 0xDC00 && chr <= 0xDFFF:
		chr = (ty.surrogate << 10) + (chr - 0xDC00) + 0x10000
		ty.surrogate = 0
	}
	if ev.keyDown == 0 {
		// The character of an Alt that comes up was typed with Alt held
		// and a number, so it is not a Meta key.
		ty.push(csiUnicodeSequence(mods, chr))
		return
	}
	ty.push(consoleKeySequence(mods, chr))
}

// pushVirtualKey turns a key with no character of its own into a sequence.
// A key with no rule here is ignored, which is what happens to shift and the
// other keys that only modify.
func (ty *tty) pushVirtualKey(mods key.Code, virt uint16) {
	switch virt {
	case vkUp:
		ty.push(csiXtermSequence(mods, 'A'))
	case vkDown:
		ty.push(csiXtermSequence(mods, 'B'))
	case vkRight:
		ty.push(csiXtermSequence(mods, 'C'))
	case vkLeft:
		ty.push(csiXtermSequence(mods, 'D'))
	case vkEnd:
		ty.push(csiXtermSequence(mods, 'F'))
	case vkHome:
		ty.push(csiXtermSequence(mods, 'H'))
	case vkDelete:
		ty.push(csiVTSequence(mods, 3))
	case vkPrior:
		ty.push(csiVTSequence(mods, 5))
	case vkNext:
		ty.push(csiVTSequence(mods, 6))
	case vkTab:
		ty.push(consoleKeySequence(mods, uint32(key.Tab)))
	case vkReturn:
		ty.push(consoleKeySequence(mods, uint32(key.Enter)))
	default:
		// The function keys are numbered in three runs.
		//
		// The third run departs from the C, which numbers it 13 and 14. Its
		// own decoder reads 13 and 14 as F4 and F5, and reads F11 and F12
		// from 23 and 24, so the two halves of the C disagree and pressing
		// F11 on Windows gives F4. windows-vm confirmed that end to end
		// against a real console before this was changed.
		//
		// There is no faithful answer here, because being faithful to the
		// encoder means being unfaithful to the decoder. The decoder is the
		// half with recorded cases behind it on two systems, 23 and 24 are
		// the numbers every other terminal uses, and no recorded session
		// carries the C's answer, because nothing records on Windows. So
		// this sends what the decoder reads. docs/PORT.md has the whole of it.
		var vtcode uint32
		switch {
		case virt >= vkF1 && virt <= vkF5:
			vtcode = 10 + uint32(virt-vkF1)
		case virt >= vkF6 && virt <= vkF10:
			vtcode = 17 + uint32(virt-vkF6)
		case virt >= vkF11 && virt <= vkF12:
			vtcode = 23 + uint32(virt-vkF11)
		}
		if vtcode > 0 {
			ty.push(csiVTSequence(mods, vtcode))
		}
	}
}

// resizeEvent reports whether the window changed size since the last call.
// The console always reports these once raw mode is on, so unlike the Unix
// side there is no case where it has to guess.
func (ty *tty) resizeEvent() bool {
	return ty.resized.Swap(false)
}

// asyncStop makes a waiting read return, by putting a ctrl+c into the input
// of the console as a key going down and then coming up.
func (ty *tty) asyncStop() bool {
	var events [2]inputRecord
	events[0] = makeKeyEventRecord(byte(key.CtrlC), true)
	events[1] = makeKeyEventRecord(byte(key.CtrlC), false)
	var written uint32
	if err := writeConsoleInput(ty.handle, &events[0], 2, &written); err != nil {
		return false
	}
	return written == 2
}

// localeIsUTF8 reports whether the input is UTF-8. The console gives
// characters rather than bytes, so it always is.
func localeIsUTF8() bool {
	return true
}

// openDecoder opens the console and returns a keyDecoder that reads it.
func openDecoder(fd int) (*keyDecoder, error) {
	d, err := openTTY(fd)
	if err != nil {
		return nil, err
	}
	t := newDecoder(d)
	t.ctrl = d
	t.isUTF8 = localeIsUTF8()
	return t, nil
}

// --------------------------------------------------------------------------
// winconsole_windows.go

// The parts of the console input interface that golang.org/x/sys/windows
// does not carry: the shape of an input record, and the two calls that read
// and write them.
//
// The layouts here are the ones the Win32 headers give. A record is a tag and
// a union, and the union is four bytes into the record because its largest
// member has to start on a four byte boundary.

// The kinds of console event. Only these two matter here: a key going down
// or coming up, and the window changing size.
const (
	keyEvent              = 0x0001
	windowBufferSizeEvent = 0x0004
)

// The bits that say which modifier keys were held.
const (
	rightAltPressed  = 0x0001
	leftAltPressed   = 0x0002
	rightCtrlPressed = 0x0004
	leftCtrlPressed  = 0x0008
	shiftPressed     = 0x0010
)

// inputRecord is one console event. The union is kept as bytes and read
// through asKeyEvent, because Go has no unions.
type inputRecord struct {
	eventType uint16
	_         uint16 // the union starts on a four byte boundary
	data      [16]byte
}

// keyEventRecord is the union member for a key going down or coming up.
type keyEventRecord struct {
	// keyDown is a Win32 BOOL, which is four bytes rather than one.
	keyDown         int32
	repeatCount     uint16
	virtualKeyCode  uint16
	virtualScanCode uint16
	// unicodeChar is zero for a key that has no character of its own, such
	// as an arrow.
	unicodeChar     uint16
	controlKeyState uint32
}

// asKeyEvent reads the union as a key event. The caller has to have checked
// the kind first.
func (r *inputRecord) asKeyEvent() *keyEventRecord {
	return (*keyEventRecord)(unsafe.Pointer(&r.data[0]))
}

// makeKeyEventRecord builds a record for a character going down or coming
// up, which is what asyncStop writes into the console to wake a read.
func makeKeyEventRecord(ch byte, down bool) inputRecord {
	ev := keyEventRecord{repeatCount: 1, unicodeChar: uint16(ch)}
	if down {
		ev.keyDown = 1
	}
	var record inputRecord
	record.eventType = keyEvent
	*(*keyEventRecord)(unsafe.Pointer(&record.data[0])) = ev
	return record
}

var (
	kernel32               = windows.NewLazySystemDLL("kernel32.dll")
	procReadConsoleInputW  = kernel32.NewProc("ReadConsoleInputW")
	procWriteConsoleInputW = kernel32.NewProc("WriteConsoleInputW")
)

// readConsoleInput reads events from the console, waiting for one if none has
// arrived. The wide version is used so that a character above ASCII arrives
// whole.
func readConsoleInput(console windows.Handle, records *inputRecord, count uint32, read *uint32) error {
	r, _, err := procReadConsoleInputW.Call(
		uintptr(console),
		uintptr(unsafe.Pointer(records)),
		uintptr(count),
		uintptr(unsafe.Pointer(read)),
	)
	if r == 0 {
		return fmt.Errorf("reading console input: %w", err)
	}
	return nil
}

// writeConsoleInput puts events into the console input, as though they had
// been typed.
func writeConsoleInput(console windows.Handle, records *inputRecord, count uint32, written *uint32) error {
	r, _, err := procWriteConsoleInputW.Call(
		uintptr(console),
		uintptr(unsafe.Pointer(records)),
		uintptr(count),
		uintptr(unsafe.Pointer(written)),
	)
	if r == 0 {
		return fmt.Errorf("writing console input: %w", err)
	}
	return nil
}

// pendingConsoleEvents says how many events are waiting.
//
// The Win32 call returns its answer through a pointer. Go returns values, so
// the out parameter stops here rather than spreading into the caller.
func pendingConsoleEvents(console windows.Handle) (uint32, error) {
	var count uint32
	if err := windows.GetNumberOfConsoleInputEvents(console, &count); err != nil {
		return 0, err //nolint:wrapcheck // nothing to add
	}
	return count, nil
}

// --------------------------------------------------------------------------
// The console that rline writes to.

// outputMode is the console that rline writes to, and the mode that it had
// before rline turned on escape sequences for it.
//
// rline writes escape sequences on every system, and a console has to be
// told to read them. Without the flag it draws them as text. The flag is
// off by default on a Windows 11 console that a program writes to, and that
// was measured, not assumed. The C does not need this, because it can turn
// each sequence into console calls itself, in several hundred lines of
// term.c. rline has no such lines, so it turns the flag on.
//
// The flag is for the handle that rline writes to, which is the file that
// WithStdout gives, and not always the standard output. It is on from New to
// Close, so that markup that a program writes before the first read and
// between reads is read too. The C does the same: it turns the flag on at
// the first output in color, and turns it off only when it ends.
type outputMode struct {
	// mu guards the mode, because Close can run while a read goes on.
	mu sync.Mutex

	// handle is the console.
	handle windows.Handle

	// orig is the mode that the console had before rline changed it. It is
	// kept only while changed is set, and changed says that there is a mode
	// to put back.
	orig    uint32
	changed bool
}

// newOutputMode returns the console that f is, or nil when f is not a
// console, such as a file or a pipe. Escape sequences that go to a file go
// as they are, as on any other system, so there is nothing to turn on.
func newOutputMode(f *os.File) *outputMode {
	if f == nil {
		return nil
	}
	h := windows.Handle(f.Fd())
	var mode uint32
	if windows.GetConsoleMode(h, &mode) != nil {
		return nil
	}
	return &outputMode{handle: h}
}

// ensure makes sure that the console reads the escape sequences that are
// written to it. A nil outputMode has nothing to do.
//
// The flag belongs to the console and not to the process, so another
// handle, or another program on the same console, can turn it off. So each
// read asks again, and not only New.
//
// A console that refuses the flag is an error, and not a console that gets
// the escape sequences as text. No such console was found: the console
// that was measured takes the flag even when it starts with it off.
func (om *outputMode) ensure() error {
	if om == nil {
		return nil
	}
	om.mu.Lock()
	defer om.mu.Unlock()
	var mode uint32
	if err := windows.GetConsoleMode(om.handle, &mode); err != nil {
		return fmt.Errorf("reading the mode of the console output: %w", err)
	}
	if mode&enableVirtualTerminalProcessing != 0 {
		return nil
	}
	if err := windows.SetConsoleMode(om.handle, mode|enableVirtualTerminalProcessing); err != nil {
		return fmt.Errorf("this console will not read escape sequences, and rline writes them: %w", err)
	}
	if !om.changed {
		om.orig, om.changed = mode, true
	}
	return nil
}

// restore puts back the mode that the console had before ensure changed
// it. A nil outputMode has nothing to do.
func (om *outputMode) restore() {
	if om == nil {
		return
	}
	om.mu.Lock()
	defer om.mu.Unlock()
	if !om.changed {
		return
	}
	_ = windows.SetConsoleMode(om.handle, om.orig)
	om.changed = false
}

// --------------------------------------------------------------------------
// termsize_windows.go

// fileSizer reports the size of the console a file is connected to.
type fileSizer struct {
	f *os.File
}

// size returns the width and height in characters.
//
// The window is measured rather than the buffer. A console buffer is often
// taller than the window showing it, and what matters is what can be seen.
func (s fileSizer) size() (int, int, bool) {
	if s.f == nil {
		return 0, 0, false
	}
	var info windows.ConsoleScreenBufferInfo
	if err := windows.GetConsoleScreenBufferInfo(windows.Handle(s.f.Fd()), &info); err != nil {
		return 0, 0, false
	}
	cols := int(info.Window.Right) - int(info.Window.Left) + 1
	rows := int(info.Window.Bottom) - int(info.Window.Top) + 1
	if cols <= 0 || rows <= 0 {
		return 0, 0, false
	}
	return cols, rows, true
}

// --------------------------------------------------------------------------
// The history file: its lock, and who can read it (D157).

// canLock says that this system has a lock.
const canLock = true

// sameFile reports whether a and b describe the same file, as os.SameFile
// does. It is beside the lock and not in history.go because TinyGo has no
// os.SameFile for js, which takes no lock (lock_none.go).
func sameFile(a, b fs.FileInfo) bool { return os.SameFile(a, b) }

// lockFile takes the lock of LockFileEx on the first byte of the file path,
// made with mode when it is not there, and waits up to wait for it (D161).
// It returns the function that lets the lock go. The lock belongs to the
// handle, so two Sessions of one process lock each other out.
//
// The handle is opened for overlapped I/O. So LockFileEx without
// LOCKFILE_FAIL_IMMEDIATELY does not block: it puts the request in the queue
// of the system and returns ERROR_IO_PENDING. The system grants the lock to
// the request when the holder lets it go, and sets the event of the request.
// When wait runs out first, CancelIoEx takes the request out of the queue,
// and lockFile waits until the cancel is done, so that no lock comes after
// it returns.
func lockFile(path string, mode fs.FileMode, wait time.Duration) (func(), error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, fmt.Errorf("opening the lock file %s: %w", path, err)
	}
	// The attributes that os.OpenFile gives a new file of mode.
	attrs := uint32(windows.FILE_ATTRIBUTE_NORMAL)
	if mode&0o200 == 0 {
		attrs = windows.FILE_ATTRIBUTE_READONLY
	}
	h, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil,
		windows.OPEN_ALWAYS, attrs|windows.FILE_FLAG_OVERLAPPED, 0)
	if err != nil {
		// CreateFile gives a bare Errno. The error is an *fs.PathError,
		// as os.OpenFile gives on every system, so that a caller can read
		// the path and the reason.
		return nil, fmt.Errorf("opening the lock file: %w", &fs.PathError{Op: "open", Path: path, Err: err})
	}
	if err := lockHandle(h, wait); err != nil {
		_ = windows.CloseHandle(h)
		if errors.Is(err, ErrHistoryLocked) {
			return nil, fmt.Errorf("waiting %v for the lock file %s: %w", wait, path, err)
		}
		return nil, fmt.Errorf("locking the lock file %s: %w", path, err)
	}
	return func() {
		// The close of the handle lets the lock go too, when UnlockFileEx
		// fails.
		var ol windows.Overlapped
		_ = windows.UnlockFileEx(h, 0, 1, 0, &ol)
		_ = windows.CloseHandle(h)
	}, nil
}

// lockHandle takes the lock of LockFileEx on the first byte of h, which is
// open for overlapped I/O, and waits up to wait for it. When the lock does
// not come, it returns ErrHistoryLocked.
func lockHandle(h windows.Handle, wait time.Duration) error {
	ev, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return fmt.Errorf("CreateEvent: %w", err)
	}
	defer func() { _ = windows.CloseHandle(ev) }()
	// The system writes into the request until it is done. The Pinner
	// puts it on the heap, where it does not move, and keeps it alive
	// until lockHandle returns, after the request is done.
	ol := &windows.Overlapped{HEvent: ev}
	var pin runtime.Pinner
	pin.Pin(ol)
	defer pin.Unpin()
	err = windows.LockFileEx(h, windows.LOCKFILE_EXCLUSIVE_LOCK, 0, 1, 0, ol)
	switch {
	case err == nil:
		return nil
	case !errors.Is(err, windows.ERROR_IO_PENDING):
		return fmt.Errorf("LockFileEx: %w", err)
	}
	var n uint32
	ms := uint32(min(wait.Milliseconds(), int64(windows.INFINITE-1)))
	switch r, err := windows.WaitForSingleObject(ol.HEvent, ms); {
	case err != nil:
		// The request must not outlive ol. The close of h cancels it too.
		_ = windows.CancelIoEx(h, ol)
		_ = windows.GetOverlappedResult(h, ol, &n, true)
		return fmt.Errorf("WaitForSingleObject: %w", err)
	case r == windows.WAIT_OBJECT_0:
		if err := windows.GetOverlappedResult(h, ol, &n, false); err != nil {
			return fmt.Errorf("LockFileEx: %w", err)
		}
		return nil
	}
	// The time ran out. CancelIoEx fails when the lock came meanwhile, and
	// GetOverlappedResult then gives the lock, which lockFile keeps.
	_ = windows.CancelIoEx(h, ol)
	switch err := windows.GetOverlappedResult(h, ol, &n, true); {
	case err == nil:
		return nil
	case errors.Is(err, windows.ERROR_OPERATION_ABORTED):
		return ErrHistoryLocked
	default:
		return fmt.Errorf("LockFileEx: %w", err)
	}
}

// protectFile gives the file name the access control list of privateSDDL
// when mode is private, before anything is written to it (D157). The mode
// sets only the read-only attribute on Windows, and the file would
// otherwise get the list of its folder, which can let other users read it.
// A wider mode keeps the list of the folder.
func protectFile(name string, mode fs.FileMode) error {
	if !privateMode(mode) {
		return nil
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return fmt.Errorf("finding the user of the process: %w", err)
	}
	sd, err := windows.SecurityDescriptorFromString(privateSDDL(user.User.Sid.String()))
	if err != nil {
		return fmt.Errorf("reading the access control list: %w", err)
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return fmt.Errorf("reading the access control list: %w", err)
	}
	err = windows.SetNamedSecurityInfo(name, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, dacl, nil)
	if err != nil {
		return fmt.Errorf("setting the access control list of %s: %w", name, err)
	}
	return nil
}

// openHistoryFile opens the history file name to read it, with
// FILE_SHARE_DELETE, which os.Open does not give. Without it, another
// Session cannot rename its new file over the file while this one reads
// it, and its write fails with "Access is denied" (backlog item 198). The
// reader keeps the file that it opened, as on Unix. replaceFile is the
// other half.
func openHistoryFile(name string) (*os.File, error) {
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, &fs.PathError{Op: "open", Path: name, Err: err}
	}
	h, err := windows.CreateFile(p, windows.GENERIC_READ,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil,
		windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		// CreateFile gives a bare Errno. The error is an *fs.PathError, as
		// os.Open gives, so that errors.Is finds fs.ErrNotExist in it.
		return nil, &fs.PathError{Op: "open", Path: name, Err: err}
	}
	return os.NewFile(uintptr(h), name), nil
}

// replaceFile renames the file from over the file to, in the same folder,
// with the POSIX semantics of Windows. os.Rename calls MoveFileEx, which
// fails with "Access is denied" when to is open, even when it was opened
// with FILE_SHARE_DELETE. The Rename of os.Root asks for POSIX semantics,
// and calls the plain rename when the file system has none, such as FAT.
// With them, a file that openHistoryFile opened can be renamed over, as on
// Unix (backlog item 198).
func replaceFile(from, to string) error {
	dir := filepath.Dir(to)
	root, err := os.OpenRoot(dir)
	if err != nil {
		return fmt.Errorf("opening the folder: %w", err)
	}
	// The folder was only read, so its close can say nothing that matters.
	defer func() { _ = root.Close() }()
	if err := root.Rename(filepath.Base(from), filepath.Base(to)); err != nil {
		return fmt.Errorf("renaming in %s: %w", dir, err)
	}
	return nil
}
