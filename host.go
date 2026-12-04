// A terminal that the program gives, such as xterm.js in a web page, where
// there is no file descriptor to read keys from (D79).
//
// This file has no counterpart in isocline. It has no build tag, so that
// every system, js and wasm among them, compiles it and tests it.

package rline

import (
	"bytes"
	"io"
	"sync"
	"time"

	"github.com/xo/rline/ansi"
)

// A Terminal is a terminal that the program gives to WithTerminal, where
// there is no file descriptor to read keys from: xterm.js in a web page, or a
// test (D79).
//
// Read gives the bytes that the user types, as a terminal in raw mode sends
// them: escape sequences and bracketed paste included. It returns io.EOF when
// the input ends. Write takes what rline draws, with the same escape
// sequences that rline writes to a real terminal. Size gives the width and the
// height in characters.
//
// rline writes a carriage return and a newline where it writes a newline to a
// real terminal, as a terminal of Unix does with the output of a program
// (D152). So the Terminal writes the bytes as they are, and xterm.js and
// ghostty-web need no convertEol. This holds for the draw of the line, for
// what the program writes through the Session, and for what it writes
// through Session.Stderr when WithStderr is given the Terminal itself. Other
// output of the program, which does not go through rline, is not changed.
//
// A Terminal can have five more methods, which rline uses when they are
// there:
//
//   - Resized() <-chan struct{} sends when the size changes, as SIGWINCH does
//     on a real terminal. Without it, rline asks Size after each key.
//   - SetRaw(on bool) error is called when rline starts and stops reading
//     keys, where a real terminal goes into raw mode and out of it.
//   - Palette() ansi.Palette gives the colors that the terminal can show.
//     Without it, rline writes 256 colors.
//   - Reflows() bool reports whether the terminal moves the text of the row
//     of the cursor onto other rows when its width changes, as Ghostty and
//     most real terminals do. xterm.js 6.0.0 does not: it cuts the row at
//     the new width, and the cursor stays on its row. When Reflows returns
//     false, rline finds the line after a change of width where it drew it,
//     and draws it again from its first row, as bash 5.3 does. Without the
//     method, rline counts the rows as a terminal that reflows them shows
//     them. rline asks it once, in New (D155).
//   - SumsCodePoints() bool reports whether the terminal gives a grapheme
//     cluster, such as an emoji joined with U+200D or a letter with a skin
//     tone, the sum of the widths of its code points, as xterm.js does
//     without its graphemes addon. Most terminals give the cluster one
//     width, as Ghostty does. When SumsCodePoints returns true, rline adds
//     the widths of the code points, as bash 5.3 adds them, and gives a
//     Hangul vowel or final consonant and a tag character no column, as
//     the Unicode 11 addon of xterm.js gives them. So the family U+1F468
//     U+200D U+1F469 U+200D U+1F467 is 6 columns, where it is 2 without
//     the method. The cursor still steps over a whole cluster. rline asks
//     it once, in New (D158).
type Terminal interface {
	io.Reader
	io.Writer
	Size() (cols, rows int)
}

// resizer is a Terminal that says when its size changes.
type resizer interface {
	Resized() <-chan struct{}
}

// rawSetter is a Terminal that wants to know when raw mode starts and stops.
type rawSetter interface {
	SetRaw(on bool) error
}

// paletteGiver is a Terminal that says which colors it can show.
type paletteGiver interface {
	Palette() ansi.Palette
}

// reflower is a Terminal that says whether it reflows the row of the cursor
// when its width changes.
type reflower interface {
	Reflows() bool
}

// codePointSummer is a Terminal that says whether it gives a grapheme
// cluster the sum of the widths of its code points.
type codePointSummer interface {
	SumsCodePoints() bool
}

// hostTerminal reads keys from a Terminal for the decoder. A goroutine reads
// the Terminal, because an io.Reader cannot wait for a while and give up,
// and the decoder waits that way for the rest of an escape sequence.
type hostTerminal struct {
	t Terminal

	// chunks carries what the goroutine read. It is closed when the input
	// ends. buf is what is left of the last chunk.
	chunks chan []byte
	buf    []byte
	once   sync.Once
	ended  bool

	// resized is the Terminal's signal for a change of size, or nil, and
	// cols and rows are the size seen last.
	resized    <-chan struct{}
	cols, rows int

	// stop makes a waiting read return, and so does woken, which RunAtPrompt
	// uses (D87).
	stop  chan struct{}
	woken chan struct{}

	// paste says whether startRaw turns on bracketed paste mode, and
	// pasting whether it is on.
	paste   bool
	pasting bool
}

// newHostTerminal returns a hostTerminal that reads t.
func newHostTerminal(t Terminal) *hostTerminal {
	h := &hostTerminal{t: t, stop: make(chan struct{}, 1), woken: make(chan struct{}, 1)}
	if r, ok := t.(resizer); ok {
		h.resized = r.Resized()
	}
	h.cols, h.rows = t.Size()
	return h
}

// newHostDecoder returns a decoder that reads keys from t.
func newHostDecoder(t Terminal) *keyDecoder {
	h := newHostTerminal(t)
	d := newDecoder(h)
	d.ctrl = h
	return d
}

// start begins reading the Terminal, the first time a key is wanted, so that
// a Session that reads nothing takes nothing from it.
func (h *hostTerminal) start() {
	h.once.Do(func() {
		h.chunks = make(chan []byte, 16)
		go func() {
			defer close(h.chunks)
			for {
				b := make([]byte, 256)
				n, err := h.t.Read(b)
				if n > 0 {
					h.chunks <- b[:n]
				}
				if err != nil {
					return
				}
			}
		}()
	})
}

// readByte returns the next byte that the user typed. It reports false when
// none arrived before timeout, when the size changed, when a stop was asked
// for, or when the input ended. A negative timeout waits for as long as it
// takes, and a zero one only looks.
func (h *hostTerminal) readByte(timeout time.Duration) (byte, bool) {
	if len(h.buf) > 0 {
		b := h.buf[0]
		h.buf = h.buf[1:]
		return b, true
	}
	if h.ended {
		return 0, false
	}
	h.start()
	var expire <-chan time.Time
	switch {
	case timeout == 0:
		select {
		case chunk, ok := <-h.chunks:
			return h.take(chunk, ok)
		default:
			return 0, false
		}
	case timeout > 0:
		timer := time.NewTimer(timeout)
		defer timer.Stop()
		expire = timer.C
	}
	select {
	case chunk, ok := <-h.chunks:
		return h.take(chunk, ok)
	case <-h.resized:
		// The edit loop asks resizeEvent after the read, which finds the
		// new size.
	case <-h.stop:
	case <-h.woken:
	case <-expire:
	}
	return 0, false
}

// take keeps a chunk that the goroutine read, and returns its first byte.
// A closed channel means that the input ended.
func (h *hostTerminal) take(chunk []byte, ok bool) (byte, bool) {
	if !ok {
		h.ended = true
		return 0, false
	}
	h.buf = chunk[1:]
	return chunk[0], true
}

// inputEnded reports whether the Terminal's input ended.
func (h *hostTerminal) inputEnded() bool {
	return h.ended
}

// setPaste says whether startRaw turns on bracketed paste mode.
func (h *hostTerminal) setPaste(on bool) {
	h.paste = on
}

// startRaw tells the Terminal that keys are read now, and turns on bracketed
// paste mode when it is asked for, as raw mode does on a real terminal.
func (h *hostTerminal) startRaw() error {
	if r, ok := h.t.(rawSetter); ok {
		if err := r.SetRaw(true); err != nil {
			return err //nolint:wrapcheck // readLine wraps it, as it wraps the error of a real terminal
		}
	}
	if h.paste {
		_, _ = io.WriteString(h.t, pasteOn)
		h.pasting = true
	}
	return nil
}

// endRaw turns bracketed paste mode off again, and tells the Terminal that
// keys are no longer read.
func (h *hostTerminal) endRaw() {
	if h.pasting {
		_, _ = io.WriteString(h.t, pasteOff)
		h.pasting = false
	}
	if r, ok := h.t.(rawSetter); ok {
		_ = r.SetRaw(false)
	}
}

// resizeEvent reports whether the size changed since it last asked.
func (h *hostTerminal) resizeEvent() bool {
	cols, rows := h.t.Size()
	changed := cols != h.cols || rows != h.rows
	h.cols, h.rows = cols, rows
	return changed
}

// wake makes a read that is waiting for a key return with no key (D87).
func (h *hostTerminal) wake() bool {
	select {
	case h.woken <- struct{}{}:
	default:
	}
	return true
}

// asyncStop makes a read that is waiting for a key return.
func (h *hostTerminal) asyncStop() bool {
	select {
	case h.stop <- struct{}{}:
	default:
	}
	return true
}

// close turns bracketed paste mode off, if it is on. The goroutine that reads
// the Terminal ends when its Read returns, which no one can make it do.
func (h *hostTerminal) close() error {
	if h.pasting {
		h.endRaw()
	}
	return nil
}

// crlfWriter writes to a Terminal, and writes a carriage return in front of
// each newline, as the flag ONLCR of a terminal of Unix does (D152). A
// terminal in a web page moves down at a bare newline and keeps the column.
type crlfWriter struct {
	w io.Writer
}

// Write satisfies io.Writer. It writes p in one Write, so that a Terminal
// gets a draw in one piece.
func (c crlfWriter) Write(p []byte) (int, error) {
	if bytes.IndexByte(p, '\n') < 0 {
		return c.w.Write(p) //nolint:wrapcheck // the error of the Terminal, as the program gave it
	}
	if _, err := c.w.Write(bytes.ReplaceAll(p, []byte("\n"), []byte("\r\n"))); err != nil {
		return 0, err //nolint:wrapcheck // the error of the Terminal, as the program gave it
	}
	return len(p), nil
}

// sameWriter reports whether a and b are the same writer. A writer whose
// type cannot be compared is never the same, and comparing it does not panic.
func sameWriter(a, b io.Writer) (same bool) {
	defer func() {
		if recover() != nil {
			same = false
		}
	}()
	return a == b
}

// hostSizer gives the size of a Terminal to the term.
type hostSizer struct {
	t Terminal
}

// size satisfies sizer.
func (s hostSizer) size() (int, int, bool) {
	cols, rows := s.t.Size()
	return cols, rows, cols > 0 && rows > 0
}

// hostPalette returns the colors that t can show: what it says, or 256
// colors, which xterm.js draws.
func hostPalette(t Terminal) ansi.Palette {
	if p, ok := t.(paletteGiver); ok {
		return p.Palette()
	}
	return ansi.PaletteANSI256
}

// hostReflows reports whether t moves the text of the row of the cursor onto
// other rows when its width changes: what it says, or true, as a real
// terminal does (D155). A nil t is a real terminal.
func hostReflows(t Terminal) bool {
	if r, ok := t.(reflower); ok {
		return r.Reflows()
	}
	return true
}

// hostSumsCodePoints reports whether t gives a grapheme cluster the sum of
// the widths of its code points: what it says, or false, as most real
// terminals measure a cluster as one character (D158). A nil t is a real
// terminal.
func hostSumsCodePoints(t Terminal) bool {
	if s, ok := t.(codePointSummer); ok {
		return s.SumsCodePoints()
	}
	return false
}
