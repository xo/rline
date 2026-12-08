//go:build !windows

// What every system but Windows does with the terminal that rline writes
// to: nothing, because a terminal there reads escape sequences without
// being told to. The mode of a history file is all that guards it there, so
// no access control list is set either.

package rline

import (
	"io/fs"
	"os"
)

// outputMode is the mode of the terminal that rline writes to. Only a
// Windows console has a mode to set, so here it holds nothing, and
// newOutputMode always returns nil.
type outputMode struct{}

// newOutputMode returns nil, because there is no mode to set.
func newOutputMode(*os.File) *outputMode {
	return nil
}

// ensure does nothing, because the terminal reads escape sequences already.
func (*outputMode) ensure() error {
	return nil
}

// restore does nothing, because ensure changed nothing.
func (*outputMode) restore() {}

// protectFile does nothing, because the mode guards the file (D157).
func protectFile(string, fs.FileMode) error {
	return nil
}

// openHistoryFile opens the history file name to read it. A file that is
// open can be renamed over here, so os.Open is enough.
func openHistoryFile(name string) (*os.File, error) {
	return os.Open(name) //nolint:wrapcheck // the caller wraps it, as it wraps the error of openHistoryFile on Windows
}

// replaceFile renames the file from over the file to. A file that is open
// can be renamed over here, so os.Rename is enough.
func replaceFile(from, to string) error {
	return os.Rename(from, to) //nolint:wrapcheck // writeFile wraps it, as it wraps the error of replaceFile on Windows
}
