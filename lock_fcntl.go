//go:build aix

// The lock of the history file on AIX, which has no flock, with fcntl
// (D157). A lock of fcntl belongs to the process, so two Sessions of one
// process on one file do not lock each other out.

package rline

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"time"

	"golang.org/x/sys/unix"
)

// canLock says that this system has a lock.
const canLock = true

// sameFile reports whether a and b describe the same file, as os.SameFile
// does. It is beside the lock and not in history.go because TinyGo has no
// os.SameFile for js, which takes no lock (lock_none.go).
func sameFile(a, b fs.FileInfo) bool { return os.SameFile(a, b) }

// lockFile takes the lock of fcntl on the file path, and waits up to wait
// for it, in turn with the other waiters (D161). lockInTurn says how. The
// lock belongs to the process, and a close of any descriptor of the file
// lets it go. So when a waiter whose caller gave up gets the lock late, and
// closes its descriptor, it also lets go a lock that another Session of
// the process holds on the file.
func lockFile(path string, mode fs.FileMode, wait time.Duration) (func(), error) {
	return lockInTurn(path, mode, wait, fcntlWait, fcntlUnlock)
}

// fcntlWait blocks until it has the lock of fcntl on all of f, for writing.
func fcntlWait(f *os.File) error {
	lk := unix.Flock_t{Type: unix.F_WRLCK, Whence: io.SeekStart}
	for {
		err := unix.FcntlFlock(f.Fd(), unix.F_SETLKW, &lk)
		if !errors.Is(err, unix.EINTR) {
			if err != nil {
				return fmt.Errorf("fcntl: %w", err)
			}
			return nil
		}
	}
}

// fcntlUnlock lets the lock of fcntlWait go.
func fcntlUnlock(f *os.File) error {
	lk := unix.Flock_t{Type: unix.F_UNLCK, Whence: io.SeekStart}
	if err := unix.FcntlFlock(f.Fd(), unix.F_SETLK, &lk); err != nil {
		return fmt.Errorf("fcntl: %w", err)
	}
	return nil
}
