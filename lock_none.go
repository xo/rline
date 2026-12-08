//go:build (!unix || wasip2) && !windows

// The lock of the history file on a system that has none: js, wasip1,
// wasip2 and plan9 (D157). A write of the history file there takes no lock,
// and makes no lock file.

package rline

import (
	"io/fs"
	"time"
)

// canLock says that this system has no lock, so lockHistory takes none.
const canLock = false

// sameFile reports false, so that a Session keeps no count of the history
// file and reads the file again for each cut. With no lock, another writer
// can change the file at any time. TinyGo also has no os.SameFile for js.
func sameFile(fs.FileInfo, fs.FileInfo) bool { return false }

// lockFile takes nothing, and makes no file. lockHistory does not call it,
// because canLock is false.
func lockFile(string, fs.FileMode, time.Duration) (func(), error) {
	return func() {}, nil
}
