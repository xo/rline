package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// A Terminal is one emulator this harness knows how to open.
//
// The registry is per platform, in the platform_*.go files, because the way a
// terminal is launched and the way it is asked for its size are both things
// that differ by system rather than by terminal.
type Terminal struct {
	// Name is what the person types after -terminal, and what names the
	// artifacts.
	Name string

	// Bin is the executable to look for. A terminal whose binary is missing
	// is skipped rather than failed: the matrix is what is installed here,
	// and no machine has all of them.
	Bin string

	// Engine names what the terminal actually is, where that differs from
	// the brand. Several terminals share one, and a matrix that lists both
	// gnome-terminal and xfce4-terminal is testing VTE twice.
	Engine string

	// Args returns the command line that opens this terminal at cols by rows
	// running cmd. The terminal is expected to exit when cmd does. cmd runs
	// the program through /bin/sh.
	Args func(cols, rows int, cmd []string) []string

	// Launch, when set, is used in place of Args. It returns the command
	// line that opens this terminal at cols by rows, with a shell that sets
	// the title of the window, the directory and the environment of p, and
	// then runs p. It is for Windows, which has no /bin/sh.
	Launch func(cols, rows int, p Program) ([]string, error)

	// GetText, when set, returns the visible screen as text. Only a few
	// terminals can answer this. It is a bonus rather than the mechanism:
	// the byte log is what every terminal gives us.
	GetText func() (string, error)

	// Needs names the other executables that must be installed, such as the
	// terminal that tmux runs in.
	Needs []string

	// Setup, when set, runs before the terminal opens, with the home
	// directory of the run. It returns more of the terminal's environment.
	Setup func(home string) ([]string, error)

	// Stop, when set, runs after each run and before the first, and ends
	// what the terminal leaves running when its window is killed.
	Stop func()

	// ByNameOnly leaves the terminal out of a run that names no terminal.
	// It is outside the matrix of D60 and is kept for one job, such as foot
	// for the README GIF.
	ByNameOnly bool

	// MinResizeCols is the fewest columns that a resize of the window
	// reaches, or zero when the harness knows of no such limit. A session
	// that resizes the window to fewer columns cannot reach its size, so
	// it is skipped, and the run says so. On Linux the window is also
	// resized to the size of the session when it opens (fitOpened), so a
	// session that opens at fewer columns is skipped there too.
	MinResizeCols int
}

// A Program is the program that a terminal runs for a session.
type Program struct {
	// Dir is the directory that the program starts in.
	Dir string

	// Env holds the variables of the environment of the program, each as
	// NAME=value.
	Env []string

	// Argv is the command line of the program.
	Argv []string
}

// found reports whether this terminal is installed.
func (t Terminal) found() bool {
	for _, bin := range append([]string{t.Bin}, t.Needs...) {
		if _, err := exec.LookPath(bin); err != nil {
			return false
		}
	}
	return true
}

// lookup returns the named terminal.
func lookup(name string) (Terminal, bool) {
	for _, t := range platformTerminals() {
		if t.Name == name {
			return t, true
		}
	}
	return Terminal{}, false
}

// weztermSocket returns the socket of the newest window of wezterm in dir,
// or "" when dir holds none. wezterm names the socket of a window gui-sock-
// and the id of its process. On Linux dir is in the runtime directory of the
// run, and on Windows it is .local\share\wezterm in the profile of the user.
// The client of wezterm cli finds the window when WEZTERM_UNIX_SOCKET names
// its socket.
func weztermSocket(dir string) string {
	return newestFile(filepath.Join(dir, "gui-sock-*"))
}

// newestFile returns the file that pattern matches and that changed last,
// or "" when it matches none. A window of an earlier session can leave its
// socket behind.
func newestFile(pattern string) string {
	paths, _ := filepath.Glob(pattern)
	newest, at := "", time.Time{}
	for _, p := range paths {
		if fi, err := os.Stat(p); err == nil && fi.ModTime().After(at) {
			newest, at = p, fi.ModTime()
		}
	}
	return newest
}
