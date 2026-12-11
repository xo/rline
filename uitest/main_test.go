package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestATerminalThatASessionNamesRunsOnlyThoseSessions holds backlog item
// 200: a run of gnome-terminal-latin1 runs only the sessions that name it,
// and the other terminals do not run them.
func TestATerminalThatASessionNamesRunsOnlyThoseSessions(t *testing.T) {
	all := []Session{
		{Name: "basic"},
		{Name: "wrap"},
		{Name: "latin1-rline", Terminal: "gnome-terminal-latin1"},
		{Name: "latin1-bash", Terminal: "gnome-terminal-latin1"},
	}
	latin1 := Terminal{Name: "gnome-terminal-latin1"}
	kitty := Terminal{Name: "kitty"}
	tests := []struct {
		name     string
		t        Terminal
		sessName string
		want     []string
	}{
		{"latin1 with no -session", latin1, "", []string{"latin1-rline", "latin1-bash"}},
		{"latin1 with -session latin1-bash", latin1, "latin1-bash", []string{"latin1-bash"}},
		{"latin1 with -session basic", latin1, "basic", []string{"basic"}},
		{"latin1 with -session of none", latin1, "none", nil},
		{"kitty with no -session", kitty, "", []string{"basic", "wrap"}},
		{"kitty with -session basic", kitty, "basic", []string{"basic"}},
		{"kitty with -session latin1-rline", kitty, "latin1-rline", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := names(sessionsFor(tt.t, tt.sessName, all))
			if !slices.Equal(got, tt.want) {
				t.Errorf("sessionsFor(%s, %q) = %q, want %q", tt.t.Name, tt.sessName, got, tt.want)
			}
		})
	}
}

// TestTheLatin1SessionsNameTheirTerminal holds the sessions that item 200
// is about: of the real sessions, gnome-terminal-latin1 runs latin1-rline
// and latin1-bash, and nothing else.
func TestTheLatin1SessionsNameTheirTerminal(t *testing.T) {
	got := names(sessionsFor(Terminal{Name: "gnome-terminal-latin1"}, "", sessions))
	if want := []string{"latin1-rline", "latin1-bash"}; !slices.Equal(got, want) {
		t.Errorf("gnome-terminal-latin1 runs %q, want %q", got, want)
	}
}

// names returns the names of ss.
func names(ss []Session) []string {
	out := make([]string, 0, len(ss))
	for _, s := range ss {
		out = append(out, s.Name)
	}
	return out
}

// TestNarrowestCountsTheOpeningWhereItIsResized holds backlog items 211 and
// 212: where the window is resized to the size of the session when it
// opens, as on Linux, the columns that the session opens at count for
// MinResizeCols. Elsewhere, only the resizes of its steps count, so Windows
// Terminal still runs a session that opens at 20 columns.
func TestNarrowestCountsTheOpeningWhereItIsResized(t *testing.T) {
	tests := []struct {
		name    string
		s       Session
		opening bool
		want    int
	}{
		{"no size, no resize", Session{}, true, 0},
		{"opens at 20, opening resized", Session{Cols: 20, Rows: 5}, true, 20},
		{"opens at 20, opening not resized", Session{Cols: 20, Rows: 5}, false, 0},
		{"opens at 30, resizes to 24", Session{Cols: 30, Rows: 10, Keys: []Step{Resize(40, 10), Resize(24, 10)}}, true, 24},
		{"opens at 30, resizes to 40", Session{Cols: 30, Rows: 10, Keys: []Step{Resize(40, 10)}}, true, 30},
		{"opens at 30, resizes to 40, opening not resized", Session{Cols: 30, Rows: 10, Keys: []Step{Resize(40, 10)}}, false, 40},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.s.narrowest(tt.opening); got != tt.want {
				t.Errorf("narrowest(%v) = %d, want %d", tt.opening, got, tt.want)
			}
		})
	}
}

// TestTheShellOfTheTerminalWaitsForTheGate holds backlog item 211: the
// script that a terminal runs starts the program only after the file gate
// exists, so that the harness can give the window its size first.
func TestTheShellOfTheTerminalWaitsForTheGate(t *testing.T) {
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skipf("there is no /bin/sh here, so the wait of the script for its gate is not checked: %v", err)
	}
	dir := t.TempDir()
	gate := filepath.Join(dir, "start")
	out := filepath.Join(dir, "out")
	script := innerScript(dir, gate, []string{"/bin/sh", "-c", "pwd > " + out})
	cmd := exec.Command("/bin/sh", "-c", script)
	if err := cmd.Start(); err != nil {
		t.Fatalf("starting the script: %v", err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	time.Sleep(300 * time.Millisecond)
	if _, err := os.Stat(out); err == nil {
		t.Fatal("the program started before the gate existed")
	}
	if err := os.WriteFile(gate, nil, 0o644); err != nil {
		t.Fatalf("making the gate: %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		b, err := os.ReadFile(out)
		if err == nil && len(b) > 0 {
			if got := strings.TrimSpace(string(b)); got != dir {
				t.Errorf("the program started in %q, and not in %q", got, dir)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the program did not start within 5s after the gate existed")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if script := innerScript(dir, "", []string{"true"}); strings.Contains(script, "until") {
		t.Errorf("the script waits with no gate: %s", script)
	}
}
