//go:build linux

package main

import (
	"slices"
	"testing"
)

// TestGnomeTerminalSkipsSessionsUnder34Columns holds backlog item 212, as
// the maintainer chose on 2026-12-09: gnome-terminal skips each session that
// opens at, or resizes to, fewer than 34 columns, and runs the others.
func TestGnomeTerminalSkipsSessionsUnder34Columns(t *testing.T) {
	for _, name := range []string{"gnome-terminal", "gnome-terminal-latin1"} {
		term, ok := lookup(name)
		if !ok {
			t.Fatalf("no terminal named %s", name)
		}
		var skipped []string
		for _, s := range sessions {
			if n := s.narrowest(fitsOnOpen); n != 0 && n < term.MinResizeCols {
				skipped = append(skipped, s.Name)
			}
		}
		want := []string{"tall-text-rline", "tall-text-bash", "tall-prompt-rline", "tall-prompt-bash",
			"tall-interrupt-rline", "tall-interrupt-bash", "hscroll-rline", "hscroll-bash"}
		slices.Sort(skipped)
		slices.Sort(want)
		if !slices.Equal(skipped, want) {
			t.Errorf("%s skips %q, want %q", name, skipped, want)
		}
	}
}
