//go:build unix && !aix && !wasip2

// What Linux and macOS do: reading a password with the echo turned off,
// asking the terminal how wide it is, and locking the history file with
// flock.

package rline

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/signal"
	"time"

	"golang.org/x/sys/unix"

	"github.com/xo/rline/key"
)

// --------------------------------------------------------------------------
// password_unix.go

// Turning off echo the way a password prompt does.
//
// A terminal cannot see what a program is reading, so it guesses. Ghostty and
// iTerm2 show a lock when tcsetattr turns echo off, and turning canonical mode
// off as well is the documented way to avoid that guess, which is what an
// image viewer wants and what a line editor does every time it reads a line.
//
// So reading a password in raw mode hides the text and loses the indicator,
// which is the wrong way round. This leaves canonical mode on, which is what
// getpass has always done and what golang.org/x/term does.
//
// The cost is that the terminal driver does the editing rather than this
// package: backspace and kill-line work because the driver honors them. In
// canonical mode the driver holds the line until its end, so Ctrl-C is made a
// second end of the line, and the reader gets it at once (D168). No key
// raises a signal meanwhile.

// passwordSignals are the signals of stopSignals that end a program. While a
// password is read, the echo goes back on before one of them does. The ones
// that stop a program are left out, because the shell sets the terminal for
// itself then.
var passwordSignals = []os.Signal{unix.SIGTERM, unix.SIGINT, unix.SIGQUIT, unix.SIGHUP}

// signalPause is how long a program has to end after a signal that came while
// a password was read, before the echo goes off again.
const signalPause = 100 * time.Millisecond

// startNoEcho turns off echo while leaving canonical mode on.
func (ty *tty) startNoEcho() error {
	ty.mu.Lock()
	defer ty.mu.Unlock()
	if err := ty.setNoEcho(); err != nil {
		return err
	}
	ty.noEcho = true
	return nil
}

// setNoEcho turns off echo, and watches for the signals that end the program.
// The caller holds mu.
func (ty *tty) setNoEcho() error {
	mode := ty.origMode
	mode.Lflag &^= unix.ECHO | unix.ISIG
	mode.Lflag |= unix.ICANON
	mode.Iflag |= unix.ICRNL
	mode.Cc[unix.VEOL] = byte(key.CtrlC)
	if err := unix.IoctlSetTermios(ty.fd, termiosSetDrain, &mode); err != nil {
		return fmt.Errorf("turning off echo: %w", err)
	}
	if ty.watching.Load() {
		signal.Notify(ty.stopCh, passwordSignals...)
	}
	return nil
}

// pauseNoEcho puts the terminal back while a password is read, and gives the
// signals back to the program. It reports whether a password is read.
func (ty *tty) pauseNoEcho() bool {
	ty.mu.Lock()
	defer ty.mu.Unlock()
	if !ty.noEcho {
		return false
	}
	signal.Stop(ty.stopCh)
	mode := ty.origMode
	_ = unix.IoctlSetTermios(ty.fd, termiosSetDrain, &mode)
	return true
}

// resumeNoEcho turns the echo off again after pauseNoEcho, unless the
// password was finished meanwhile.
func (ty *tty) resumeNoEcho() {
	ty.mu.Lock()
	defer ty.mu.Unlock()
	if ty.noEcho {
		_ = ty.setNoEcho()
	}
}

// endNoEcho puts the terminal back the way it was found.
//
// Ctrl-D on an empty line ends a read in canonical mode as a closed terminal
// ends it, with no bytes. The end was that of the password alone, so it is
// forgotten here. On a terminal that is closed, the next read finds the end
// again.
func (ty *tty) endNoEcho() {
	ty.ended.Store(false)
	ty.mu.Lock()
	defer ty.mu.Unlock()
	if ty.noEcho && ty.watching.Load() {
		signal.Stop(ty.stopCh)
	}
	ty.noEcho = false
	mode := ty.origMode
	_ = unix.IoctlSetTermios(ty.fd, termiosSetDrain, &mode)
}

// --------------------------------------------------------------------------
// termsize_unix.go

// fileSizer reports the size of the terminal a file is connected to.
//
// The size comes from the file that is written to rather than the one that is
// read from, which is what the C asks as well. A terminal that answers nothing
// leaves the size as it was.
type fileSizer struct {
	f *os.File
}

// size returns the width and height in characters.
func (s fileSizer) size() (int, int, bool) {
	if s.f == nil {
		return 0, 0, false
	}
	ws, err := unix.IoctlGetWinsize(int(s.f.Fd()), unix.TIOCGWINSZ)
	if err != nil {
		return 0, 0, false
	}
	return int(ws.Col), int(ws.Row), true
}

// --------------------------------------------------------------------------
// The lock of the history file (D157).

// canLock says that this system has a lock.
const canLock = true

// sameFile reports whether a and b describe the same file, as os.SameFile
// does. It is beside the lock and not in history.go because TinyGo has no
// os.SameFile for js, which takes no lock (lock_none.go).
func sameFile(a, b fs.FileInfo) bool { return os.SameFile(a, b) }

// lockFile takes the lock of flock on the file path, and waits up to wait
// for it, in turn with the other waiters (D161). lockInTurn says how. A lock
// of flock belongs to the open file, so two Sessions of one process lock
// each other out.
func lockFile(path string, mode fs.FileMode, wait time.Duration) (func(), error) {
	return lockInTurn(path, mode, wait, flockWait, flockUnlock)
}

// flockWait blocks until it has the lock of flock on f.
func flockWait(f *os.File) error {
	for {
		err := unix.Flock(int(f.Fd()), unix.LOCK_EX)
		if !errors.Is(err, unix.EINTR) {
			if err != nil {
				return fmt.Errorf("flock: %w", err)
			}
			return nil
		}
	}
}

// flockUnlock lets the lock of flockWait go.
func flockUnlock(f *os.File) error {
	if err := unix.Flock(int(f.Fd()), unix.LOCK_UN); err != nil {
		return fmt.Errorf("flock: %w", err)
	}
	return nil
}
