//go:build windows

package capture

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The console calls that golang.org/x/sys/windows does not carry.
var (
	kernel32                       = windows.NewLazySystemDLL("kernel32.dll")
	procAllocConsole               = kernel32.NewProc("AllocConsole")
	procFreeConsole                = kernel32.NewProc("FreeConsole")
	procReadConsoleOutputW         = kernel32.NewProc("ReadConsoleOutputW")
	procWriteConsoleInputW         = kernel32.NewProc("WriteConsoleInputW")
	procSetConsoleScreenBufferSize = kernel32.NewProc("SetConsoleScreenBufferSize")
	procSetConsoleWindowInfo       = kernel32.NewProc("SetConsoleWindowInfo")
)

// consoleMu lets one recording at a time own the console. A process has one
// console, so two recordings at once would type into the same one.
var consoleMu sync.Mutex

// pollEvery is how often the screen is read while the recorder waits for it
// to stop changing.
const pollEvery = 20 * time.Millisecond

// RecordScreens runs the program at path on a console of its own, types the
// keys of the session one step at a time, and returns the screen after each
// step (D135).
//
// It frees the console of this process, if there is one, and makes a new
// one with AllocConsole, of the size of the session. The program shares that
// console. So the standard output of this process must not be a console
// that a person reads: run it over SSH, or with its output sent to a file.
//
// After each step it waits until the screen changes, for up to Step.Answer
// or the quiet period, whichever is longer, and then until the screen stays
// the same for the quiet period. Before the first step it waits up to
// Session.Start for the program to draw anything. The bytes of each step
// are typed as the keys they stand for, as keyStrokes says.
//
// A step that changes the size changes the screen and the window of the
// console before its keys are typed, and the console then tells the program
// with a WINDOW_BUFFER_SIZE_EVENT, as it does when a person resizes the
// window. The program runs in an empty temporary directory, which is also
// its home, as with Record.
func RecordScreens(ctx context.Context, path string, s Session) (*Screens, error) {
	if len(s.Steps) == 0 {
		return nil, fmt.Errorf("recording the session %s: %w", s.Name, ErrNoSteps)
	}
	s = s.withDefaults()
	keys := make([][]keyStroke, len(s.Steps))
	for i, step := range s.Steps {
		k, err := keyStrokes(step.Send)
		if err != nil {
			return nil, fmt.Errorf("recording the session %s, step %d: %w", s.Name, i+1, err)
		}
		keys[i] = k
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolving %s: %w", path, err)
	}
	ctx, cancel := context.WithTimeout(ctx, s.Limit)
	defer cancel()
	home := s.Dir
	if home == "" {
		made, err := os.MkdirTemp("", "rline-capture-")
		if err != nil {
			return nil, fmt.Errorf("creating home directory: %w", err)
		}
		defer func() { _ = os.RemoveAll(made) }()
		home = made
	}
	consoleMu.Lock()
	defer consoleMu.Unlock()
	con, err := newConsole(s.Cols, s.Rows)
	if err != nil {
		return nil, err
	}
	defer con.close()
	cmd := exec.CommandContext(ctx, path, s.Args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = con.in, con.out, con.out
	cmd.Dir = home
	cmd.Env = []string{
		"TERM=" + s.Term,
		"HOME=" + home,
		"USERPROFILE=" + home,
		"TEMP=" + home,
		"TMP=" + home,
		"PATH=" + os.Getenv("PATH"),
		// Windows itself needs these to load a program's libraries.
		"SystemRoot=" + os.Getenv("SystemRoot"),
		"windir=" + os.Getenv("windir"),
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("starting %s: %w", path, err)
	}
	exited := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(exited)
	}()
	r := &Screens{
		Session: s.Name,
		About:   s.About,
		Cols:    s.Cols,
		Rows:    s.Rows,
		Default: con.attr,
	}
	recErr := runScreens(ctx, con, s, keys, r, exited)
	cancel()
	<-exited
	return r, recErr
}

// runScreens takes the screen after the program starts. Then, for every
// step, it changes the size of the console when the step does, types the
// keys of the step and takes the screen after it. A step that changes the
// size keeps the whole new size, as Record keeps it. It appends each step to the recording
// as it goes, so that a recording that fails still shows how far it reached.
func runScreens(ctx context.Context, con *console, s Session, keys [][]keyStroke, r *Screens, exited <-chan struct{}) error {
	blank, err := con.screen()
	if err != nil {
		return err
	}
	scr, done, err := con.settle(ctx, blank, s.Start, s.Quiet, exited)
	r.Steps = append(r.Steps, ScreenStep{Screen: scr})
	if err != nil || done {
		return err
	}
	for i, step := range s.Steps {
		var cols, rows int
		if step.resizes() {
			cols, rows = cmp.Or(step.Cols, con.cols), cmp.Or(step.Rows, con.rows)
			if err := con.resize(cols, rows); err != nil {
				return fmt.Errorf("resizing the console at step %d: %w", i+1, err)
			}
		}
		if err := con.typeKeys(keys[i]); err != nil {
			return fmt.Errorf("typing step %d: %w", i+1, err)
		}
		quiet := step.Wait
		if quiet == 0 {
			quiet = s.Quiet
		}
		scr, done, err = con.settle(ctx, scr, max(quiet, step.Answer), quiet, exited)
		r.Steps = append(r.Steps, ScreenStep{Cols: cols, Rows: rows, Send: []byte(step.Send), Screen: scr})
		if err != nil || done {
			return err
		}
	}
	return nil
}

// console is a console that this process made, and the program shares.
type console struct {
	// in is the input of the console, and out its screen.
	in  *os.File
	out *os.File

	// cols and rows are the size of the screen.
	cols int
	rows int

	// attr is the attribute of a cell that nothing drew in.
	attr uint16
}

// newConsole frees the console of this process, if it has one, and makes a
// new one of cols columns and rows rows, with no rows to scroll back to.
func newConsole(cols, rows int) (*console, error) {
	std := []uint32{windows.STD_INPUT_HANDLE, windows.STD_OUTPUT_HANDLE, windows.STD_ERROR_HANDLE}
	saved := make([]windows.Handle, len(std))
	for i, n := range std {
		saved[i], _ = windows.GetStdHandle(n)
	}
	// FreeConsole fails when there is no console to free, which is the
	// usual case over SSH.
	_, _, _ = procFreeConsole.Call()
	if r, _, err := procAllocConsole.Call(); r == 0 {
		return nil, fmt.Errorf("making a console: %w", err)
	}
	// AllocConsole points the standard handles at the new console. They are
	// put back, so that the output of this process goes where it went.
	for i, n := range std {
		_ = windows.SetStdHandle(n, saved[i])
	}
	con := &console{cols: cols, rows: rows}
	var err error
	if con.in, err = openConsoleFile("CONIN$"); err != nil {
		con.close()
		return nil, err
	}
	if con.out, err = openConsoleFile("CONOUT$"); err != nil {
		con.close()
		return nil, err
	}
	if err := con.setSize(); err != nil {
		con.close()
		return nil, err
	}
	var info windows.ConsoleScreenBufferInfo
	if err := windows.GetConsoleScreenBufferInfo(con.handle(), &info); err != nil {
		con.close()
		return nil, fmt.Errorf("reading the screen of the console: %w", err)
	}
	con.attr = info.Attributes &^ (commonLVBLeadingByte | commonLVBTrailingByte)
	return con, nil
}

// close closes the console and frees it.
func (c *console) close() {
	if c.in != nil {
		_ = c.in.Close()
	}
	if c.out != nil {
		_ = c.out.Close()
	}
	_, _, _ = procFreeConsole.Call()
}

// handle returns the handle of the screen.
func (c *console) handle() windows.Handle {
	return windows.Handle(c.out.Fd())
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

// coord packs a COORD into the one argument that the console calls take it
// by value as: X in the low half and Y in the high half.
func coord(x, y int) uintptr {
	return uintptr(uint32(uint16(x)) | uint32(uint16(y))<<16)
}

// resize makes the screen and its window cols columns and rows rows, and
// reads the screen at that size from then on.
func (c *console) resize(cols, rows int) error {
	c.cols, c.rows = cols, rows
	return c.setSize()
}

// setSize makes the screen and its window the size in cols and rows.
//
// The window can never be larger than the screen, so the window shrinks
// first to fit both sizes, then the screen takes its size, and then the
// window grows to fill it.
func (c *console) setSize() error {
	var info windows.ConsoleScreenBufferInfo
	if err := windows.GetConsoleScreenBufferInfo(c.handle(), &info); err != nil {
		return fmt.Errorf("reading the size of the console: %w", err)
	}
	w := min(int(info.Window.Right-info.Window.Left)+1, c.cols)
	h := min(int(info.Window.Bottom-info.Window.Top)+1, c.rows)
	if err := c.setWindow(w, h); err != nil {
		return err
	}
	if r, _, err := procSetConsoleScreenBufferSize.Call(uintptr(c.handle()), coord(c.cols, c.rows)); r == 0 {
		return fmt.Errorf("making the screen %dx%d: %w", c.cols, c.rows, err)
	}
	if err := c.setWindow(c.cols, c.rows); err != nil {
		return err
	}
	if err := windows.GetConsoleScreenBufferInfo(c.handle(), &info); err != nil {
		return fmt.Errorf("reading the size of the console: %w", err)
	}
	if int(info.Size.X) != c.cols || int(info.Size.Y) != c.rows {
		return fmt.Errorf("the screen is %dx%d after it was made %dx%d: %w",
			info.Size.X, info.Size.Y, c.cols, c.rows, ErrUnsupported)
	}
	return nil
}

// setWindow puts the window at the top left of the screen, w columns wide
// and h rows high.
func (c *console) setWindow(w, h int) error {
	rect := windows.SmallRect{Left: 0, Top: 0, Right: int16(w - 1), Bottom: int16(h - 1)}
	if r, _, err := procSetConsoleWindowInfo.Call(uintptr(c.handle()), 1, uintptr(unsafe.Pointer(&rect))); r == 0 {
		return fmt.Errorf("making the window %dx%d: %w", w, h, err)
	}
	return nil
}

// The flags of a cell that say it holds one half of a wide character.
const (
	commonLVBLeadingByte  = 0x0100
	commonLVBTrailingByte = 0x0200
)

// charInfo is one cell of the screen, as CHAR_INFO holds it.
type charInfo struct {
	char uint16
	attr uint16
}

// screen reads the whole screen and the cursor.
//
// The text of a row skips the second cell of a wide character, so that the
// character appears once. The attributes of a row keep every cell, without
// the flags that mark the halves of a wide character.
func (c *console) screen() (Screen, error) {
	cells := make([]charInfo, c.cols*c.rows)
	region := windows.SmallRect{Left: 0, Top: 0, Right: int16(c.cols - 1), Bottom: int16(c.rows - 1)}
	r, _, err := procReadConsoleOutputW.Call(uintptr(c.handle()), uintptr(unsafe.Pointer(&cells[0])),
		coord(c.cols, c.rows), coord(0, 0), uintptr(unsafe.Pointer(&region)))
	if r == 0 {
		return Screen{}, fmt.Errorf("reading the screen: %w", err)
	}
	var info windows.ConsoleScreenBufferInfo
	if err := windows.GetConsoleScreenBufferInfo(c.handle(), &info); err != nil {
		return Screen{}, fmt.Errorf("reading the cursor: %w", err)
	}
	scr := Screen{Row: int(info.CursorPosition.Y), Col: int(info.CursorPosition.X)}
	for y := range c.rows {
		row := cells[y*c.cols : (y+1)*c.cols]
		units := make([]uint16, 0, c.cols)
		attrs := make([]uint16, c.cols)
		for x, cell := range row {
			attrs[x] = cell.attr &^ (commonLVBLeadingByte | commonLVBTrailingByte)
			if cell.attr&commonLVBTrailingByte == 0 {
				units = append(units, cell.char)
			}
		}
		scr.Text = append(scr.Text, strings.TrimRight(string(utf16.Decode(units)), " "))
		scr.Colors = append(scr.Colors, rowColors(attrs, c.attr))
	}
	return scr, nil
}

// settle waits for the screen to change from before, for up to first, and
// then for it to stay the same for quiet. It returns the screen, and reports
// whether the program ended. A screen that does not change within first is
// returned as it is.
func (c *console) settle(ctx context.Context, before Screen, first, quiet time.Duration, exited <-chan struct{}) (Screen, bool, error) {
	cur := before
	start := time.Now()
	changed := time.Time{}
	tick := time.NewTicker(pollEvery)
	defer tick.Stop()
	for {
		select {
		case <-exited:
			// The program has written everything, because a write to a
			// console returns once the screen holds it.
			scr, err := c.screen()
			return scr, true, err
		case <-ctx.Done():
			return cur, false, fmt.Errorf("waiting for the screen to settle: %w", ctx.Err())
		case <-tick.C:
		}
		scr, err := c.screen()
		if err != nil {
			return cur, false, err
		}
		now := time.Now()
		if scr.Diff(cur) != "" {
			cur, changed = scr, now
			continue
		}
		if changed.IsZero() && now.Sub(start) >= first {
			return cur, false, nil
		}
		if !changed.IsZero() && now.Sub(changed) >= quiet {
			return cur, false, nil
		}
	}
}

// inputRecord is one console event, as INPUT_RECORD holds a key event. The
// key event is the largest member of the union, so the size is right.
type inputRecord struct {
	eventType       uint16
	_               uint16
	keyDown         int32
	repeatCount     uint16
	virtualKeyCode  uint16
	virtualScanCode uint16
	unicodeChar     uint16
	controlKeyState uint32
}

// keyEvent is the event type of a key event.
const keyEvent = 0x0001

// typeKeys puts keys into the input of the console as a keyboard does: each
// key goes down and comes up.
func (c *console) typeKeys(keys []keyStroke) error {
	if len(keys) == 0 {
		return nil
	}
	records := make([]inputRecord, 0, 2*len(keys))
	for _, k := range keys {
		for _, down := range []int32{1, 0} {
			records = append(records, inputRecord{
				eventType:       keyEvent,
				keyDown:         down,
				repeatCount:     1,
				virtualKeyCode:  k.virt,
				unicodeChar:     k.char,
				controlKeyState: k.state,
			})
		}
	}
	var written uint32
	r, _, err := procWriteConsoleInputW.Call(uintptr(windows.Handle(c.in.Fd())),
		uintptr(unsafe.Pointer(&records[0])), uintptr(len(records)), uintptr(unsafe.Pointer(&written)))
	if r == 0 {
		return fmt.Errorf("writing key events: %w", err)
	}
	if int(written) != len(records) {
		return fmt.Errorf("the console took %d of %d key events: %w", written, len(records), ErrUnsupported)
	}
	return nil
}
