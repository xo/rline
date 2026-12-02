//go:build (linux && !wasip2) || darwin

package rline

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/xo/rline/internal/capture"
	"golang.org/x/sys/unix"
)

// The recording of the waits of readline needs a pseudo-terminal, which
// capture.OpenPTY opens on Linux and macOS only (backlog item 94).

func init() { recordWaits = recordWaitsUnderPTY }

// waitsProbePath is where tools/build-probe-waits.sh puts the probe.
const waitsProbePath = ".build/probe-waits"

// recordWaitsUnderPTY runs the probe that tools/build-probe-waits.sh builds
// once for each case of waitCases, under a pseudo-terminal, and types the
// keys of the case with its waits. It returns a line for each case: the
// name of the case and the line that readline gave back, in hex.
func recordWaitsUnderPTY(t *testing.T) []string {
	t.Helper()
	probe, err := filepath.Abs(waitsProbePath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(probe); err != nil {
		t.Fatalf("no probe: %v (run tools/build-probe-waits.sh)", err)
	}
	cases := waitCases()
	lines := make([]string, 0, len(cases))
	for _, wc := range cases {
		line, err := recordWait(t, probe, wc)
		if err != nil {
			t.Fatalf("%s: %v", wc.name, err)
		}
		lines = append(lines, wc.name+" "+line)
	}
	return lines
}

// recordWait runs the probe for one case and returns the line that it
// printed, in hex.
func recordWait(t *testing.T, probe string, wc waitCase) (string, error) {
	t.Helper()
	dir := t.TempDir()
	rc := wc.rc
	if wc.vi {
		rc = append([]string{"set editing-mode vi"}, rc...)
	}
	inputrc := filepath.Join(dir, "inputrc")
	if err := os.WriteFile(inputrc, []byte(strings.Join(rc, "\n")+"\n"), 0o600); err != nil {
		return "", fmt.Errorf("writing the inputrc file: %w", err)
	}
	leader, follower, err := capture.OpenPTY()
	if err != nil {
		return "", fmt.Errorf("opening a pseudo-terminal: %w", err)
	}
	defer leader.Close()
	if err := unix.IoctlSetWinsize(int(leader.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: 24, Col: 80}); err != nil {
		_ = follower.Close()
		return "", fmt.Errorf("setting the size of the terminal: %w", err)
	}
	cmd := exec.Command(probe, wc.history...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = follower, follower, follower
	cmd.Dir = dir
	cmd.Env = []string{"TERM=xterm", "HOME=" + dir, "INPUTRC=" + inputrc, "PATH=" + os.Getenv("PATH")}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := cmd.Start(); err != nil {
		_ = follower.Close()
		return "", fmt.Errorf("starting the probe: %w", err)
	}
	_ = follower.Close()
	defer func() { _ = cmd.Wait() }()

	// Everything the probe writes, read as it comes.
	var mu sync.Mutex
	var out bytes.Buffer
	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 4096)
		for {
			n, err := leader.Read(buf)
			mu.Lock()
			out.Write(buf[:n])
			mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	// waitFor waits until the output holds s, and returns what follows it.
	waitFor := func(s string, limit time.Duration) (string, bool) {
		for end := time.Now().Add(limit); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
			mu.Lock()
			text := out.String()
			mu.Unlock()
			if i := strings.Index(text, s); i >= 0 {
				return text[i+len(s):], true
			}
		}
		return "", false
	}
	// The keys go after the prompt, once readline reads from the terminal
	// in its own mode.
	if _, ok := waitFor("> ", 5*time.Second); !ok {
		return "", fmt.Errorf("the probe wrote no prompt: %w", errNoAnswer)
	}
	for _, p := range wc.keys {
		time.Sleep(p.after)
		if _, err := leader.WriteString(p.keys); err != nil {
			return "", fmt.Errorf("typing %q: %w", p.keys, err)
		}
	}
	rest, ok := waitFor("result ", 5*time.Second)
	if ok {
		_, ok = waitFor("result "+strings.SplitN(rest, "\r", 2)[0]+"\r", time.Second)
	}
	if !ok {
		_ = cmd.Process.Kill()
		<-done
		return "", fmt.Errorf("the probe gave no line back, and wrote %q: %w", out.String(), errNoAnswer)
	}
	line := strings.SplitN(rest, "\r", 2)[0]
	if line != "-" {
		if _, err := hex.DecodeString(line); err != nil {
			return "", fmt.Errorf("reading the line %q: %w", line, err)
		}
	}
	return line, nil
}

// errNoAnswer is the probe saying nothing in time.
const errNoAnswer Error = "no answer"
