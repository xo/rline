package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestTheSocketOfWeztermIsThatOfTheNewestWindow holds what weztermGetText
// names in WEZTERM_UNIX_SOCKET on Linux and on Windows (backlog item 204):
// the socket of the window that changed last, and not an older window's or
// the socket of a mux server.
func TestTheSocketOfWeztermIsThatOfTheNewestWindow(t *testing.T) {
	dir := t.TempDir()
	if got := weztermSocket(dir); got != "" {
		t.Errorf("weztermSocket of an empty folder = %q, want \"\"", got)
	}
	start := time.Now().Add(-time.Hour)
	files := []struct {
		name string
		age  time.Duration
	}{
		{"gui-sock-100", 3 * time.Minute},
		{"gui-sock-300", 2 * time.Minute},
		{"gui-sock-200", time.Minute},
		// A mux server keeps a socket of this name. It is newer than
		// every window, and it is not the socket of a window.
		{"sock", 0},
	}
	for _, f := range files {
		path := filepath.Join(dir, f.name)
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		at := start.Add(-f.age)
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	want := filepath.Join(dir, "gui-sock-200")
	if got := weztermSocket(dir); got != want {
		t.Errorf("weztermSocket = %q, want %q", got, want)
	}
}
