//go:build aix

// The lock of the history file on AIX, which has no flock, with fcntl
// (D157). A lock of fcntl belongs to the process, so two Sessions of one
// process on one file do not lock each other out.

package rline

import (
	"errors"
	"fmt"
	"io"
	"os"

	"golang.org/x/sys/unix"
)

// canLock says that this system has a lock.
const canLock = true

// tryLock tries once to lock f for writing, and reports whether it did. It
// does not wait.
func tryLock(f *os.File) (bool, error) {
	lk := unix.Flock_t{Type: unix.F_WRLCK, Whence: io.SeekStart}
	err := unix.FcntlFlock(f.Fd(), unix.F_SETLK, &lk)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, unix.EAGAIN), errors.Is(err, unix.EACCES):
		return false, nil
	}
	return false, fmt.Errorf("fcntl: %w", err)
}

// unlockFile lets the lock of tryLock go.
func unlockFile(f *os.File) error {
	lk := unix.Flock_t{Type: unix.F_UNLCK, Whence: io.SeekStart}
	if err := unix.FcntlFlock(f.Fd(), unix.F_SETLK, &lk); err != nil {
		return fmt.Errorf("fcntl: %w", err)
	}
	return nil
}
