//go:build !windows

// What every system but Windows does with the terminal that rline writes
// to: nothing, because a terminal there reads escape sequences without
// being told to.

package rline

import "os"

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
