//go:build linux

package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// The compositor the tests run on.
//
// By default that is a private one, started headless with no graphics card
// and its own runtime directory, and thrown away afterwards. This is a safety
// property rather than a tidiness one. Synthesised keys go to a compositor,
// not to a window: wtype types wherever the keyboard focus is at the instant
// it runs, and no amount of checking beforehand closes the gap between the
// check and the keystroke. Two of the maintainer's windows received test input
// through exactly that gap — a window closed between the check and the type,
// focus moved, and "select alpha, beta, gamma" went into a chat message.
//
// A private compositor removes the question instead of guarding it. wtype
// pointed at this socket cannot reach the desktop at all, because the desktop
// is a different compositor and nothing connects the two.
//
// It also makes the runs reproducible, which the desktop never was: a fixed
// output size, nothing else on screen, no tiling, no focus-follows-mouse, and
// no fullscreen video on the other monitor.

// display is a compositor to run the tests on and the environment that
// reaches it.
type display struct {
	env      []string
	dir      string
	sway     *exec.Cmd
	recorder *exec.Cmd
	vnc      *exec.Cmd
	private  bool
}

// current is the display in use. Package level because the platform hooks are
// plain functions, which is what the other platforms need.
var current = &display{env: os.Environ()}

// startDisplay brings up the compositor the tests will run on.
func startDisplay(visible bool, video, vnc bool, outDir string) (*display, error) {
	if visible {
		// The person asked to watch on their own desktop. Nothing is
		// isolated, so say what that means rather than doing it quietly.
		fmt.Println("!! -visible: typing on your real desktop.")
		fmt.Println("!! Keys go wherever focus is. Do not use the machine while this runs.")
		current = &display{env: os.Environ()}
		return current, nil
	}
	dir, err := os.MkdirTemp("", "uitest-rt")
	if err != nil {
		return nil, fmt.Errorf("making a runtime directory for the private compositor: %w", err)
	}
	conf := filepath.Join(dir, "sway.conf")
	// No borders, no tiling surprises, and focus that does not follow a
	// pointer there is no pointer for.
	if err := os.WriteFile(conf, []byte(
		"output HEADLESS-1 resolution 1920x1080\n"+
			"default_border none\n"+
			"default_floating_border none\n"+
			"focus_follows_mouse no\n"+
			"for_window [app_id=\".*\"] floating enable\n"+
			"for_window [title=\".*\"] floating enable\n"), 0o644); err != nil {
		return nil, fmt.Errorf("writing the private compositor's config: %w", err)
	}

	cmd := exec.Command("sway", "-c", conf)
	cmd.Env = append(envWithout(os.Environ(), "WAYLAND_DISPLAY", "SWAYSOCK", "DISPLAY"),
		"XDG_RUNTIME_DIR="+dir,
		"WLR_BACKENDS=headless",
		"WLR_LIBINPUT_NO_DEVICES=1",
	)
	logFile, err := os.Create(filepath.Join(dir, "sway.log"))
	if err != nil {
		return nil, fmt.Errorf("creating the private compositor's log: %w", err)
	}
	cmd.Stdout, cmd.Stderr = logFile, logFile
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("starting a private compositor: %w", err)
	}

	d := &display{dir: dir, sway: cmd, private: true}
	sock, err := waitForSocket(dir, 10*time.Second)
	if err != nil {
		_ = cmd.Process.Kill()
		return nil, err
	}
	d.env = append(envWithout(os.Environ(), "WAYLAND_DISPLAY", "SWAYSOCK", "DISPLAY"),
		"XDG_RUNTIME_DIR="+dir,
		"WAYLAND_DISPLAY="+filepath.Base(sock),
	)
	if ipc, err := filepath.Glob(filepath.Join(dir, "sway-ipc.*.sock")); err == nil && len(ipc) > 0 {
		d.env = append(d.env, "SWAYSOCK="+ipc[0])
	}
	current = d

	if video {
		d.startRecording(outDir)
	}
	if vnc {
		d.startVNC()
	}
	return d, nil
}

// startRecording records the whole run to one video.
//
// Worth more than it sounds for a harness whose point is visual checking: the
// screenshots show where each step ended up, and the video shows the redraw
// on the way there, which is where flicker and a cursor landing in the wrong
// column for one frame actually live.
func (d *display) startRecording(outDir string) {
	if _, err := exec.LookPath("wf-recorder"); err != nil {
		fmt.Println("   (no wf-recorder, so no video; pacman -S wf-recorder)")
		return
	}
	path := filepath.Join(outDir, "session.mp4")
	_ = os.MkdirAll(outDir, 0o755)
	cmd := exec.Command("wf-recorder", "-o", "HEADLESS-1", "-f", path, "-y")
	cmd.Env = d.env
	if err := cmd.Start(); err != nil {
		fmt.Printf("   (recording failed to start: %v)\n", err)
		return
	}
	d.recorder = cmd
	fmt.Printf("   recording to %s\n", path)
}

// startVNC serves the private compositor so a person can watch it live.
func (d *display) startVNC() {
	if _, err := exec.LookPath("wayvnc"); err != nil {
		fmt.Println("   (no wayvnc, so nothing to connect to; pacman -S wayvnc)")
		return
	}
	cmd := exec.Command("wayvnc", "127.0.0.1", "5900")
	cmd.Env = d.env
	if err := cmd.Start(); err != nil {
		fmt.Printf("   (wayvnc failed to start: %v)\n", err)
		return
	}
	d.vnc = cmd
	fmt.Println("   watch it live: connect a VNC client to 127.0.0.1:5900")
	fmt.Println("   waiting 10s so you can connect before the first session")
	time.Sleep(10 * time.Second)
}

// stop shuts the compositor and anything watching it down.
func (d *display) stop() {
	if d.recorder != nil && d.recorder.Process != nil {
		// Interrupt rather than kill: wf-recorder writes the file's index on
		// the way out, and a killed recording is a file nothing will play.
		_ = d.recorder.Process.Signal(os.Interrupt)
		d.waitForRecorder()
	}
	if d.vnc != nil && d.vnc.Process != nil {
		_ = d.vnc.Process.Kill()
		_, _ = d.vnc.Process.Wait()
	}
	if d.sway != nil && d.sway.Process != nil {
		_ = d.sway.Process.Kill()
		_, _ = d.sway.Process.Wait()
	}
	if d.dir != "" {
		// Every process of the run has the runtime directory of the
		// compositor in its environment, also one that a session left.
		if n := endProcesses("XDG_RUNTIME_DIR="+d.dir, 0); n != 0 {
			fmt.Printf("   note: %d process(es) of the run did not end\n", n)
		}
		if n := unmountUnder(d.dir); n != 0 {
			fmt.Printf("   note: %d mount(s) under %s stay\n", n, d.dir)
		}
		_ = os.RemoveAll(d.dir)
	}
}

// waitForRecorder waits for wf-recorder to end after the interrupt.
//
// wf-recorder 0.6.0 writes the whole file when it is interrupted, and then
// waits for one more frame from the compositor before it ends. After the
// last session nothing on the private compositor changes, so no frame comes.
// On 2026-12-04 the run waited for ever there. So if wf-recorder does not end
// in two seconds, the compositor gets a new background color, which makes it
// draw a frame. If wf-recorder still does not end, it is killed. By then the
// file is written.
func (d *display) waitForRecorder() {
	done := make(chan struct{})
	go func() {
		_, _ = d.recorder.Process.Wait()
		close(done)
	}()
	select {
	case <-done:
		return
	case <-time.After(2 * time.Second):
	}
	nudge := exec.Command("swaymsg", "output", "HEADLESS-1", "background", "#000000", "solid_color")
	nudge.Env = d.env
	_ = nudge.Run()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		fmt.Println("   note: wf-recorder did not end, so it was killed")
		_ = d.recorder.Process.Kill()
		<-done
	}
}

// sessionMark is the variable that marks the environment of each process of
// one session.
const sessionMark = "RLINE_UITEST_SESSION"

// sessionCount counts the sessions of the run, for the value of sessionMark.
var sessionCount int

// currentMark is the mark of the session in progress, such as
// "RLINE_UITEST_SESSION=1234-5". resizeWindow finds the program of the
// session by it.
var currentMark string

// isolate makes cmd start in a process group of its own, and marks its
// environment with sessionMark. It returns the function that ends every
// process of the session, after cmd has started.
//
// Killing the terminal alone is not enough. gnome-terminal runs under
// dbus-run-session, and its bus starts gnome-terminal-server, gvfsd and
// gvfsd-fuse, which mounts a file system in the runtime directory. When the
// harness killed dbus-run-session with SIGKILL, it could not end its bus.
// So the bus, the server and its window stayed until the run ended, and the
// bus, gvfsd-fuse and its mounts stayed after it. A window that stays is in
// the pictures of each later session.
//
// A process that the bus starts is not in the process group of cmd, but it
// has the environment of the bus, and so the mark. The function sends
// SIGTERM to the group and to each marked process, then SIGKILL to what is
// left, and then unmounts what the session left in the runtime directory.
func isolate(cmd *exec.Cmd) func() {
	sessionCount++
	mark := fmt.Sprintf("%s=%d-%d", sessionMark, os.Getpid(), sessionCount)
	currentMark = mark
	cmd.Env = append(cmd.Env, mark)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return func() {
		pgid := 0
		if cmd.Process != nil {
			pgid = cmd.Process.Pid
		}
		if n := endProcesses(mark, pgid); n != 0 {
			fmt.Printf("   note: %d process(es) of the session did not end\n", n)
		}
		if current.dir == "" {
			return
		}
		if n := unmountUnder(current.dir); n != 0 {
			fmt.Printf("   note: %d mount(s) under %s stay\n", n, current.dir)
		}
	}
}

// endProcesses ends each process that has env, such as "NAME=value", in its
// environment, or that is in the process group pgid when pgid is not zero,
// and each process that one of those started. It sends SIGTERM and waits,
// then SIGKILL and waits. It returns how many of them are still running.
//
// A process that a sandbox such as bwrap starts can have an environment of
// its own, without env. So the processes are found before the first signal,
// while each one still has its parent, and each one found is followed until
// it ends, also after its parent ended.
func endProcesses(env string, pgid int) int {
	found := map[int]uint64{}
	running := func() []int {
		all := runningProcesses()
		for pid, p := range all {
			if (pgid > 0 && p.pgrp == pgid) || hasEnv(pid, env) {
				found[pid] = p.start
			}
		}
		// The children of a process found, and theirs.
		for more := true; more; {
			more = false
			for pid, p := range all {
				if _, ok := found[pid]; ok {
					continue
				}
				if start, ok := found[p.ppid]; ok && all[p.ppid].start == start {
					found[pid] = p.start
					more = true
				}
			}
		}
		var pids []int
		for pid, start := range found {
			// The start time tells a process found before from a new one
			// that was given the same number.
			if p, ok := all[pid]; ok && p.start == start {
				pids = append(pids, pid)
			}
		}
		return pids
	}
	running()
	if pgid > 0 {
		_ = syscall.Kill(-pgid, syscall.SIGTERM)
	}
	for _, step := range []struct {
		sig  syscall.Signal
		wait time.Duration
	}{
		{syscall.SIGTERM, 3 * time.Second},
		{syscall.SIGKILL, 2 * time.Second},
	} {
		deadline := time.Now().Add(step.wait)
		for {
			pids := running()
			if len(pids) == 0 {
				return 0
			}
			if time.Now().After(deadline) {
				break
			}
			// Sent again on each pass, to reach a process that started
			// after the pass before.
			for _, pid := range pids {
				_ = syscall.Kill(pid, step.sig)
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	return len(running())
}

// process is what endProcesses reads of a process from /proc.
type process struct {
	ppid, pgrp int
	// start is when the process started, in clock ticks after the boot.
	start uint64
}

// runningProcesses returns each running process other than this one. A
// zombie is not running: it ended, and waits for its parent to read its
// status.
func runningProcesses() map[int]process {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	self := os.Getpid()
	all := map[int]process{}
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid == self {
			continue
		}
		stat, err := os.ReadFile(filepath.Join("/proc", e.Name(), "stat"))
		if err != nil {
			continue
		}
		// The name of the command is in parentheses and can hold spaces, so
		// the fields are counted from the last parenthesis. They are the
		// state, the parent, the process group, and at index 19 the start.
		i := bytes.LastIndexByte(stat, ')')
		if i < 0 {
			continue
		}
		f := strings.Fields(string(stat[i+1:]))
		if len(f) < 20 || f[0] == "Z" || f[0] == "X" {
			continue
		}
		ppid, err1 := strconv.Atoi(f[1])
		pgrp, err2 := strconv.Atoi(f[2])
		start, err3 := strconv.ParseUint(f[19], 10, 64)
		if err1 != nil || err2 != nil || err3 != nil {
			continue
		}
		all[pid] = process{ppid: ppid, pgrp: pgrp, start: start}
	}
	return all
}

// hasEnv reports whether the process pid has env in its environment.
func hasEnv(pid int, env string) bool {
	environ, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "environ"))
	if err != nil {
		return false
	}
	want := []byte(env)
	return slices.ContainsFunc(bytes.Split(environ, []byte{0}), func(v []byte) bool { return bytes.Equal(v, want) })
}

// unmountUnder unmounts each file system mounted in dir or below it, with
// fusermount, the deepest first. gvfsd-fuse mounts one in the gvfs folder
// of the runtime directory. It returns how many mounts stay.
func unmountUnder(dir string) int {
	bin := ""
	for _, name := range []string{"fusermount3", "fusermount"} {
		if path, err := exec.LookPath(name); err == nil {
			bin = path
			break
		}
	}
	// One mount can lie over another at the same place, so each pass
	// unmounts the top one at each place.
	for range 20 {
		points := mountsUnder(dir)
		if len(points) == 0 || bin == "" {
			return len(points)
		}
		for _, p := range points {
			// -z detaches a mount that is still busy.
			if exec.Command(bin, "-u", p).Run() != nil {
				_ = exec.Command(bin, "-u", "-z", p).Run()
			}
		}
	}
	return len(mountsUnder(dir))
}

// mountsUnder returns the mount points in dir or below it, the deepest
// first, from /proc/self/mountinfo.
func mountsUnder(dir string) []string {
	b, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return nil
	}
	var points []string
	for line := range strings.SplitSeq(string(b), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 5 {
			continue
		}
		p := unescapeMount(fields[4])
		if p == dir || strings.HasPrefix(p, dir+"/") {
			points = append(points, p)
		}
	}
	slices.SortFunc(points, func(a, b string) int { return len(b) - len(a) })
	return points
}

// unescapeMount reads the octal escapes, such as \040 for a space, that
// mountinfo writes in a path.
func unescapeMount(s string) string {
	var sb strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) {
			if n, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				sb.WriteByte(byte(n))
				i += 3
				continue
			}
		}
		sb.WriteByte(s[i])
	}
	return sb.String()
}

// waitForSocket waits for the compositor to be listening.
func waitForSocket(dir string, limit time.Duration) (string, error) {
	deadline := time.Now().Add(limit)
	for time.Now().Before(deadline) {
		socks, _ := filepath.Glob(filepath.Join(dir, "wayland-*"))
		for _, s := range socks {
			if !strings.HasSuffix(s, ".lock") {
				// The socket file appears before the compositor is ready to
				// serve on it.
				time.Sleep(500 * time.Millisecond)
				return s, nil
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	return "", errors.New("the private compositor never started listening; see its log in the temporary runtime directory")
}

// envWithout returns env with the named variables removed.
func envWithout(env []string, names ...string) []string {
	out := make([]string, 0, len(env))
	for _, e := range env {
		drop := false
		for _, n := range names {
			if strings.HasPrefix(e, n+"=") {
				drop = true
				break
			}
		}
		if !drop {
			out = append(out, e)
		}
	}
	return out
}
