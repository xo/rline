//go:build (!unix || wasip2) && !windows

// The lock of the history file on a system that has none: js, wasip1,
// wasip2 and plan9 (D157). A write of the history file there takes no lock,
// and makes no lock file.

package rline

import "os"

// canLock says that this system has no lock, so lockHistory takes none.
const canLock = false

// tryLock takes nothing, and reports that it took the lock.
func tryLock(*os.File) (bool, error) {
	return true, nil
}

// unlockFile does nothing, because tryLock took nothing.
func unlockFile(*os.File) error {
	return nil
}
