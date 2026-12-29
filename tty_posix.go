//go:build unix && !aix && !wasip2

package rline

import (
	"errors"
	"fmt"
	"os"
	"os/signal"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// The terminal itself: the file descriptor that keys arrive on, the raw mode
// that lets them arrive one at a time, and the signals that say the window
// changed size or that the program is going away.
//
// Ported from isocline/src/tty.c.

// tty is a terminal opened on a file descriptor. It supplies the bytes
// that a keyDecoder decodes, and it owns the terminal settings.
type tty struct {
	// fd is the file descriptor that input arrives on.
	fd int

	// origMode is how the terminal was set up before this program touched
	// it, and rawMode is how it is set up while reading keys.
	origMode unix.Termios
	rawMode  unix.Termios

	// mu guards rawEnabled and the changes to the terminal settings, because
	// the signal watcher restores them from its own goroutine.
	mu         sync.Mutex
	rawEnabled bool
	// noEcho says that a password is read, with the echo off.
	noEcho bool
	// paste turns on bracketed paste mode while the terminal is in raw
	// mode, and pasting says that it is on.
	paste, pasting bool
	// handled says which signals the program handles, so that they are not
	// caught. nil is none.
	handled func(sig os.Signal) bool

	// resized is set when the window changes size, and read and cleared by
	// resizeEvent.
	resized atomic.Bool

	// watching says whether the signal watchers are installed. Until they
	// are, a resize cannot be detected and every check has to assume one
	// happened.
	watching atomic.Bool

	// ended is set when a read finds that the input ended, as it does when
	// the terminal is closed. A wait that runs out does not set it.
	ended atomic.Bool

	resizeCh chan os.Signal
	stopCh   chan os.Signal
	done     chan struct{}
	stopOnce sync.Once

	// wakeR and wakeW are a pipe that a read waits on beside the terminal,
	// so that wake can end the wait from another goroutine (D87). hasWake
	// says that the pipe was made, and is false in a tty made by hand.
	// wakeClosed says that close closed the pipe, and wakeMu guards it, so
	// that a wake from another goroutine, as the watch of SIGWINCH makes,
	// never writes to a file descriptor that close gave back.
	wakeR, wakeW int
	hasWake      bool
	wakeMu       sync.Mutex
	wakeClosed   bool
}

// isTerminal reports whether fd is a terminal. Reading the terminal settings
// succeeds only for one.
func isTerminal(fd int) bool {
	_, err := unix.IoctlGetTermios(fd, termiosGet)
	return err == nil
}

// fileIsTerminal reports whether f is a terminal. On Unix this is the same
// question as isTerminal, because a terminal is reached by file descriptor
// whichever way it is being used.
func fileIsTerminal(f *os.File) bool {
	return isTerminal(int(f.Fd()))
}

// openTTY prepares fd for reading keys. A negative fd means standard
// input, as it does in the C code.
//
// This works out the raw settings but does not apply them. startRaw does
// that, so that the terminal is only in raw mode while a line is being read.
func openTTY(fd int) (*tty, error) {
	if fd < 0 {
		fd = int(os.Stdin.Fd())
	}
	mode, err := unix.IoctlGetTermios(fd, termiosGet)
	if err != nil {
		return nil, fmt.Errorf("reading the settings of file descriptor %d: %w", fd, errNotATerminal)
	}
	d := &tty{fd: fd, origMode: *mode, rawMode: rawModeOf(*mode), done: make(chan struct{})}
	d.openWake()

	d.watchSignals()
	return d, nil
}

// rawModeOf returns raw mode built from mode, following the termios manual
// page.
func rawModeOf(mode unix.Termios) unix.Termios {
	raw := mode
	// Input: no break signal, no carriage return to newline, no parity
	// check, no stripping to seven bits, no flow control.
	raw.Iflag &^= unix.BRKINT | unix.ICRNL | unix.INPCK | unix.ISTRIP | unix.IXON
	// Control: allow all eight bits.
	raw.Cflag |= unix.CS8
	// Local: no echo, no line at a time, no extended input handling, and no
	// signals for ctrl+c and ctrl+z, which are keys here.
	raw.Lflag &^= unix.ECHO | unix.ICANON | unix.IEXTEN | unix.ISIG
	// One byte at a time, with no delay.
	raw.Cc[unix.VTIME] = 0
	raw.Cc[unix.VMIN] = 1
	return raw
}

// stopSignals are the signals that mean the program is stopping. While the
// terminal is in raw mode, the terminal has to go back to how it was before
// the program stops, or the shell that started it is left with no echo and no
// line editing.
//
// isocline also catches SIGSEGV, SIGTRAP and SIGBUS. This port does not. The
// Go runtime owns those, it needs them to print a stack trace and to run its
// own checks, and taking them over would break more than a tidy terminal is
// worth.
//
// isocline catches these signals for as long as it runs, and the port did the
// same until D48. That ended the program on a Ctrl-C between two reads, even
// when the program had a handler of its own for it. usql has one to cancel a
// query, and died of the signal after the query was cancelled.
var stopSignals = []os.Signal{
	unix.SIGTERM, unix.SIGINT, unix.SIGQUIT, unix.SIGHUP,
	unix.SIGTSTP, unix.SIGTTIN, unix.SIGTTOU,
}

// childSignals are the signals that a key raises at the terminal: Ctrl-C and
// Ctrl-\. The terminal sends them to every process in the foreground, so a
// program that runs a pager gets them as well as the pager. Session.Release
// keeps them from ending the program while it has given the terminal away.
//
// Ctrl-Z is left out on purpose. It has to stop the program as well as the
// child, or the shell cannot take the terminal back.
var childSignals = []os.Signal{unix.SIGINT, unix.SIGQUIT}

// watchSignals starts listening for a window resize, and gets ready to listen
// for the signals that end the program.
func (ty *tty) watchSignals() {
	ty.resizeCh = make(chan os.Signal, 1)
	signal.Notify(ty.resizeCh, unix.SIGWINCH)
	go func() {
		for {
			select {
			case <-ty.resizeCh:
				ty.resized.Store(true)
				// The signal reaches some thread of the program, and not
				// always the one that waits for a key, so the wait is woken
				// as RunAtPrompt wakes it. The line is then drawn at once,
				// as bash 5.3 draws it on SIGWINCH, and not at the next key.
				ty.wake()
			case <-ty.done:
				return
			}
		}
	}()

	// The signals that mean the program is stopping are watched only while
	// the terminal is in raw mode, which is the only time it has to be put
	// back before the program goes. startRaw starts the watch and endRaw
	// stops it. See stopSignals.
	ty.stopCh = make(chan os.Signal, 1)
	go func() {
		for {
			var sig os.Signal
			select {
			case sig = <-ty.stopCh:
			case <-ty.done:
				return
			}
			// Put the terminal back, then send the signal again. endRaw
			// stops the watch first, so the second signal does what it would
			// have done without rline: it reaches the handler the program
			// set up for it, or takes the default action when there is none.
			// A program with a handler gets the signal twice, unless
			// WithHandledSignals names the signal, and then it does not come
			// here.
			ty.endRaw()
			password := ty.pauseNoEcho()
			if s, ok := sig.(syscall.Signal); ok {
				_ = unix.Kill(unix.Getpid(), s)
			}
			if password {
				// A program that goes on still reads the password, so the
				// echo goes off again once the signal has gone by.
				time.Sleep(signalPause)
				ty.resumeNoEcho()
			}
		}
	}()

	ty.watching.Store(true)
}

// setHandledSignals says which signals the program handles.
func (ty *tty) setHandledSignals(handled func(sig os.Signal) bool) {
	ty.mu.Lock()
	defer ty.mu.Unlock()
	ty.handled = handled
}

// catch catches each signal of sigs that the program does not handle. The
// caller holds mu.
func (ty *tty) catch(sigs []os.Signal) {
	for _, sig := range sigs {
		// Notify adds one signal at a time, because with no signal at all it
		// catches every one.
		if ty.handled == nil || !ty.handled(sig) {
			signal.Notify(ty.stopCh, sig)
		}
	}
}

// close puts the terminal back and stops watching for signals.
func (ty *tty) close() error {
	ty.endRaw()
	ty.stopOnce.Do(func() {
		signal.Stop(ty.resizeCh)
		signal.Stop(ty.stopCh)
		close(ty.done)
		ty.watching.Store(false)
		ty.wakeMu.Lock()
		defer ty.wakeMu.Unlock()
		if ty.hasWake {
			_ = unix.Close(ty.wakeR)
			_ = unix.Close(ty.wakeW)
		}
		ty.wakeClosed = true
	})
	return nil
}

// openWake makes the pipe that wake writes to. Without it, a read cannot be
// woken, and what RunAtPrompt asked for waits for the next key.
func (ty *tty) openWake() {
	var p [2]int
	if err := unix.Pipe(p[:]); err != nil {
		return
	}
	for _, fd := range p {
		unix.CloseOnExec(fd)
		_ = unix.SetNonblock(fd, true)
	}
	ty.wakeR, ty.wakeW, ty.hasWake = p[0], p[1], true
}

// wake makes a read that waits for a key return with no key (D87).
func (ty *tty) wake() bool {
	ty.wakeMu.Lock()
	defer ty.wakeMu.Unlock()
	if !ty.hasWake || ty.wakeClosed {
		return false
	}
	_, err := unix.Write(ty.wakeW, []byte{0})
	// A full pipe holds a wake already.
	return err == nil || errors.Is(err, unix.EAGAIN)
}

// startRaw puts the terminal into raw mode, so that a key arrives as soon as
// it is pressed rather than at the end of a line. Calling it twice is safe.
func (ty *tty) startRaw() error {
	ty.mu.Lock()
	defer ty.mu.Unlock()
	if ty.rawEnabled {
		return nil
	}
	// The settings are read again each time, as readline reads them, so that
	// a change that stty made since the last line is what endRaw puts back,
	// and what raw mode is built from (D88).
	if mode, err := unix.IoctlGetTermios(ty.fd, termiosGet); err == nil {
		ty.origMode, ty.rawMode = *mode, rawModeOf(*mode)
	}
	if err := unix.IoctlSetTermios(ty.fd, termiosSetDrain, &ty.rawMode); err != nil {
		return fmt.Errorf("putting the terminal into raw mode: %w", err)
	}
	ty.rawEnabled = true
	if ty.paste {
		_, _ = unix.Write(ty.fd, []byte(pasteOn))
		ty.pasting = true
	}
	if ty.watching.Load() {
		ty.catch(stopSignals)
	}
	return nil
}

// setPaste says whether startRaw turns on bracketed paste mode. endRaw turns
// it off again, on every path that puts the terminal back, a signal among
// them.
func (ty *tty) setPaste(on bool) {
	ty.mu.Lock()
	defer ty.mu.Unlock()
	ty.paste = on
}

// endRaw puts the terminal back the way it was.
func (ty *tty) endRaw() {
	ty.mu.Lock()
	defer ty.mu.Unlock()
	if !ty.rawEnabled {
		return
	}
	// The watch stops even when the terminal cannot be put back, because
	// the signals belong to the program again once raw mode is given up.
	signal.Stop(ty.stopCh)
	if ty.pasting {
		_, _ = unix.Write(ty.fd, []byte(pasteOff))
		ty.pasting = false
	}
	if err := unix.IoctlSetTermios(ty.fd, termiosSetDrain, &ty.origMode); err != nil {
		return
	}
	ty.rawEnabled = false
}

// readByte returns the next byte from the terminal. It reports false when
// none arrived before timeout. A negative timeout waits for as long as it
// takes.
//
// A byte that does not arrive leaves nothing behind, which is what the escape
// decoder needs: it keeps the byte it already had and reads that as alt and
// that character.
func (ty *tty) readByte(timeout time.Duration) (byte, bool) {
	start := time.Now()
	fds := []unix.PollFd{{Fd: int32(ty.fd), Events: unix.POLLIN}}
	if ty.hasWake {
		fds = append(fds, unix.PollFd{Fd: int32(ty.wakeR), Events: unix.POLLIN})
	}
	for {
		ms := -1
		if timeout >= 0 {
			// Rounded up, so that a wait is never shorter than it was asked
			// to be.
			left := timeout - time.Since(start) + time.Millisecond - 1
			ms = max(int(left/time.Millisecond), 0)
		}
		n, err := unix.Poll(fds, ms)
		if errors.Is(err, unix.EINTR) && ty.hasWake {
			// A signal reached this thread, and the wait goes on for the
			// rest of its time. The Go runtime sends SIGURG to its own
			// threads whenever it wants a goroutine to stop for a moment,
			// and that is no reason to end a wait. What has to end it, a
			// change of size among them, writes to the wake pipe.
			continue
		}
		if err != nil || n < 1 {
			return 0, false
		}
		break
	}
	if len(fds) > 1 && fds[1].Revents != 0 {
		if fds[1].Revents&unix.POLLNVAL != 0 {
			// The Session was closed during the wait, and the pipe with it.
			ty.ended.Store(true)
			return 0, false
		}
		// A wake: what is in the pipe goes, and the read returns with no
		// key unless one is there too (D87).
		var buf [64]byte
		for {
			if n, err := unix.Read(ty.wakeR, buf[:]); n <= 0 || err != nil {
				break
			}
		}
		if fds[0].Revents == 0 {
			return 0, false
		}
	}
	return ty.readNow()
}

// readNow reads one byte, waiting for it if the terminal is set to wait.
//
// A read that returns nothing, or fails with anything but an interruption,
// means that the input ended: a terminal whose other side was closed answers
// EIO, or end of file. That is recorded, so that the edit loop can stop
// rather than read again at once, which spun on a full core when a program
// that ignores SIGHUP lost its terminal. isocline has the same fault, and its
// pull request 47 is where it was found.
func (ty *tty) readNow() (byte, bool) {
	var buf [1]byte
	n, err := unix.Read(ty.fd, buf[:])
	if err == nil && n == 1 {
		return buf[0], true
	}
	if !errors.Is(err, unix.EINTR) && !errors.Is(err, unix.EAGAIN) {
		ty.ended.Store(true)
	}
	return 0, false
}

// inputEnded reports whether a read found that the input ended.
func (ty *tty) inputEnded() bool { return ty.ended.Load() }

// resizeEvent reports whether the window changed size since the last call.
//
// It answers yes when nothing is watching for the signal, because then there
// is no way to tell, and redrawing a line that did not need it costs less
// than leaving a line drawn at the wrong width.
func (ty *tty) resizeEvent() bool {
	if !ty.watching.Load() {
		return true
	}
	return ty.resized.Swap(false)
}

// openDecoder opens the terminal on fd and returns a keyDecoder reading it.
// A negative fd means standard input.
func openDecoder(fd int) (*keyDecoder, error) {
	d, err := openTTY(fd)
	if err != nil {
		return nil, err
	}
	t := newDecoder(d)
	t.ctrl = d
	t.isUTF8, t.cLocale = localeOf(os.Getenv)
	t.baud = outputSpeed(&d.origMode)
	return t, nil
}
