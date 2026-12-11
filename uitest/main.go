// Command uitest opens a real terminal emulator, types into it as a person
// would, and records what was sent and what was drawn.
//
// It does not run in CI and is not meant to. See README.md.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

func main() {
	var (
		list     = flag.Bool("list", false, "list the terminals this platform knows and whether each is installed")
		termName = flag.String("terminal", "", "run one terminal rather than every installed one")
		sessName = flag.String("session", "", "run one session rather than all of them")
		update   = flag.Bool("update", false, "write the current byte logs as the blessed ones")
		outDir   = flag.String("out", "uitest/out", "where to write this run's artifacts")
		keep     = flag.Bool("keep", false, "leave the terminal open after the last key, for watching a run")
		visible  = flag.Bool("visible", false, "run on your real desktop instead of a private compositor; types wherever focus is, so do not use the machine while it runs")
		video    = flag.Bool("video", false, "record the run to out/session.mp4")
		vnc      = flag.Bool("vnc", false, "serve the private compositor over VNC on 127.0.0.1:5900 and wait 10s for you to connect")
		font     = flag.Int("font-size", 0, "ask the terminal for this point size, for a capture with more pixels in it; zero means the terminal's own default")
		progDir  = flag.String("programs", "", "take rline-demo and rline-bash from this directory, built on another machine, and do not build them with go; on Windows their names end in .exe")
	)
	flag.Parse()
	setFontSize(*font)

	if *list {
		listTerminals()
		return
	}
	if err := run(*progDir, *termName, *sessName, *outDir, *update, *keep, *visible, *video, *vnc); err != nil {
		fmt.Fprintf(os.Stderr, "uitest: %v\n", err)
		os.Exit(1)
	}
}

// listTerminals prints the matrix for this platform. A terminal that is not
// installed is named anyway, because the useful question is usually "what am
// I not covering here" rather than "what can I run".
func listTerminals() {
	if err := platformReady(); err != nil {
		fmt.Printf("this platform cannot run uitest: %v\n\n", err)
	}
	ts := platformTerminals()
	sort.Slice(ts, func(i, j int) bool { return ts[i].Name < ts[j].Name })
	for _, t := range ts {
		state := "not installed"
		if t.found() {
			state = "installed"
		}
		grid := ""
		if t.GetText != nil {
			grid = "  (can dump its screen)"
		}
		if t.ByNameOnly {
			grid += "  (only with -terminal)"
		}
		fmt.Printf("%-18s %-14s %-14s%s\n", t.Name, t.Engine, state, grid)
	}
}

// run builds the demo, or takes it from progDir, and drives every selected
// terminal and session.
func run(progDir, termName, sessName, outDir string, update, keep, visible, video, vnc bool) error {
	if err := platformReady(); err != nil {
		return err
	}
	var bins programs
	var err error
	if progDir != "" {
		bins, err = takePrograms(progDir)
	} else {
		bins, err = buildDemo()
	}
	if bins.dir != "" {
		defer func() { _ = os.RemoveAll(bins.dir) }()
	}
	if err != nil {
		return err
	}
	d, err := startDisplay(visible, video, vnc, outDir)
	if err != nil {
		return err
	}
	defer d.stop()

	var chosen []Terminal
	switch {
	case termName != "":
		t, ok := lookup(termName)
		if !ok {
			return fmt.Errorf("no terminal named %q; try -list", termName)
		}
		if !t.found() {
			return fmt.Errorf("%s is not installed", t.Name)
		}
		chosen = []Terminal{t}
	default:
		for _, t := range platformTerminals() {
			if t.found() && !t.ByNameOnly {
				chosen = append(chosen, t)
			}
		}
		if len(chosen) == 0 {
			return errors.New("no terminal from the matrix is installed; try -list")
		}
	}

	var failed []string
	for _, t := range chosen {
		for _, s := range sessionsFor(t, sessName, sessions) {
			fmt.Printf("== %s / %s\n", t.Name, s.Name)
			// GNU bash runs under script(1), and Windows has none. The
			// session of rline in the pair still runs.
			if s.Program == progBash {
				if _, err := scriptArgs("", "bash"); err != nil {
					fmt.Printf("   skipped, so nothing was compared with GNU bash: %v\n", err)
					continue
				}
			}
			if n := s.narrowest(fitsOnOpen); n != 0 && n < t.MinResizeCols {
				fmt.Printf("   skipped, so nothing was checked at %d columns: a resize of the window of %s stops at %d columns\n", n, t.Engine, t.MinResizeCols)
				continue
			}
			res, err := runOne(bins, t, s, outDir, keep)
			if err != nil {
				fmt.Printf("   failed: %v\n", err)
				failed = append(failed, t.Name+"/"+s.Name)
				continue
			}
			if err := compare(t, s, res, update); err != nil {
				fmt.Printf("   %v\n", err)
				failed = append(failed, t.Name+"/"+s.Name)
				continue
			}
			fmt.Printf("   ok   log %s\n   ok   shot %s\n", res.logPath, res.shotPath)
			if msg := terminalSaid(res.errPath); msg != "" {
				fmt.Printf("   note %s also said: %s\n", t.Name, msg)
			}
		}
	}
	if len(failed) != 0 {
		return fmt.Errorf("%d run(s) failed: %s", len(failed), strings.Join(failed, ", "))
	}
	return nil
}

// sessionsFor returns the sessions of all that a run of the terminal t runs.
// sessName is the session that -session names, or "" when it names none.
//
// A session that names a terminal runs only in that terminal. A terminal
// that a session names runs only the sessions that name it, unless -session
// names another. gnome-terminal-latin1 is such a terminal: the other
// sessions have no blessed log for it, so each of them failed there with
// "no blessed log yet" (backlog item 200).
func sessionsFor(t Terminal, sessName string, all []Session) []Session {
	named := slices.ContainsFunc(all, func(s Session) bool { return s.Terminal == t.Name })
	var out []Session
	for _, s := range all {
		if sessName != "" && s.Name != sessName {
			continue
		}
		if s.Terminal != "" && s.Terminal != t.Name {
			continue
		}
		if sessName == "" && named && s.Terminal != t.Name {
			continue
		}
		out = append(out, s)
	}
	return out
}

// result is what one run produced.
type result struct {
	logPath  string
	shotPath string
	gridPath string
	errPath  string

	// logSize is the size of the log after the answer to the last key,
	// before the harness closes the terminal. compare reads no further.
	logSize int64
}

// programs are the paths of the example programs that the sessions type
// into, and the directory that holds them when it was made for this run.
type programs struct {
	sql, bash string
	dir       string
}

// exampleProgram is an example program that the sessions type into: where
// programs keeps its path, the name of its file, and its package.
type exampleProgram struct {
	path *string
	name string
	pkg  string
}

// examples returns the example programs, with their paths in p.
func (p *programs) examples() []exampleProgram {
	return []exampleProgram{
		{&p.sql, "rline-demo", "./_examples/sql"},
		{&p.bash, "rline-bash", "./_examples/bash"},
	}
}

// programFile returns the path of the program called name in dir.
func programFile(dir, name string) string {
	bin := filepath.Join(dir, name)
	if isWindows {
		bin += ".exe"
	}
	return bin
}

// buildDemo builds the example programs, which are what gets driven. They
// are built rather than go run so that the terminal's child is the program
// itself and not a toolchain that compiles for a second and then execs.
func buildDemo() (programs, error) {
	var p programs
	dir, err := os.MkdirTemp("", "uitest-bin")
	if err != nil {
		return p, fmt.Errorf("making a directory for the demo: %w", err)
	}
	p.dir = dir
	for _, e := range p.examples() {
		bin := programFile(dir, e.name)
		cmd := exec.Command("go", "build", "-o", bin, e.pkg)
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			return p, fmt.Errorf("building %s: %w", e.pkg, err)
		}
		*e.path = bin
	}
	return p, nil
}

// takePrograms returns the example programs in dir, which were built on
// another machine. A Windows host with no Go gets them this way, built on
// Linux with GOOS=windows. The run leaves dir as it is.
func takePrograms(dir string) (programs, error) {
	var p programs
	for _, e := range p.examples() {
		bin, err := filepath.Abs(programFile(dir, e.name))
		if err != nil {
			return p, fmt.Errorf("finding the program built from %s: %w", e.pkg, err)
		}
		if _, err := os.Stat(bin); err != nil {
			return p, fmt.Errorf("finding the program built from %s: %w", e.pkg, err)
		}
		*e.path = bin
	}
	return p, nil
}

// runOne opens the terminal, types the session into it, and photographs it.
func runOne(bins programs, t Terminal, s Session, outDir string, keep bool) (result, error) {
	var res result
	dir := filepath.Join(outDir, t.Name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return res, fmt.Errorf("making the artifact directory: %w", err)
	}
	res.logPath = filepath.Join(dir, s.Name+".log")
	res.shotPath = filepath.Join(dir, s.Name+".png")
	_ = os.Remove(res.logPath)

	// The path handed to the program has to be absolute. A terminal decides
	// for itself what working directory to give its child, and wezterm gives
	// it the home directory rather than ours: with a relative path the demo
	// wrote its log there, this harness watched a file that never appeared,
	// and the run failed saying the program had never started.
	absLog, err := filepath.Abs(res.logPath)
	if err != nil {
		return res, fmt.Errorf("making a temporary home: %w", err)
	}

	// A home of its own, so that a history file from an earlier run cannot
	// change what is drawn. internal/capture does the same and for the same
	// reason.
	home, err := os.MkdirTemp("", "uitest-home")
	if err != nil {
		return res, fmt.Errorf("creating the terminal's output file: %w", err)
	}
	defer func() { _ = os.RemoveAll(home) }()

	// The program sets the window title before it starts, and the harness
	// finds its window by that as well as by app id.
	//
	// Not every terminal takes an app id. GTK ignores one that is not
	// reverse-DNS, and gnome-terminal ignores it regardless because the
	// window belongs to a server process rather than to the command that was
	// run. A title set by the program itself works everywhere, because
	// setting one is a terminal feature rather than a launcher flag — and it
	// has to be unique, since matching a shared app id like
	// "org.gnome.Terminal" would find the person's own windows and type into
	// one of them.
	cols, rows := s.Cols, s.Rows
	if cols == 0 || rows == 0 {
		cols, rows = Cols, Rows
	}
	winCols, winRows = cols, rows
	env, prog, err := programArgs(bins, s, absLog, home)
	if err != nil {
		return res, err
	}
	// The program starts in the home of the run. A terminal picks the
	// working directory of its child itself. kitty gave the directory that
	// uitest ran in, so the SQL example kept its history file in the root
	// of the repository, and the next run read it back.
	var argv []string
	// gate is the file that the shell of the terminal waits for before it
	// starts the program, or "" when it waits for nothing. See fitOpened.
	gate := ""
	if t.Launch != nil {
		// The shell of the terminal sets the title, the directory and the
		// whole environment of the program, because Windows has no
		// /bin/sh, and Windows Terminal starts the program from a process
		// of its own and not from wt.exe.
		argv, err = t.Launch(cols, rows, Program{
			Dir:  home,
			Env:  append([]string{"HOME=" + home, "TERM=xterm-256color"}, env...),
			Argv: prog,
		})
		if err != nil {
			return res, fmt.Errorf("making the command line of %s: %w", t.Name, err)
		}
	} else {
		cmdline := append(append([]string{"env"}, env...), prog...)
		if fitsOnOpen {
			gate = filepath.Join(home, "start")
		}
		argv = t.Args(cols, rows, []string{"/bin/sh", "-c", innerScript(home, gate, cmdline)})
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	// Copied rather than appended to. current.env is shared by every run,
	// and append would write into its backing array when it has room, so the
	// second terminal could inherit the first one's HOME.
	cmd.Env = append(append([]string(nil), current.env...), "HOME="+home, "TERM=xterm-256color")
	if t.Setup != nil {
		env, err := t.Setup(home)
		if err != nil {
			return res, fmt.Errorf("preparing %s: %w", t.Name, err)
		}
		cmd.Env = append(cmd.Env, env...)
	}

	// Whatever the terminal itself says is kept. It goes to a window that
	// closes when the run ends, so without this a complaint from the
	// emulator — a bad line in its own config, a font it cannot find — is
	// visible for a moment and then gone, and the run looks unexplained.
	res.errPath = filepath.Join(dir, s.Name+".stderr")
	errFile, err := os.Create(res.errPath)
	if err != nil {
		return res, fmt.Errorf("waiting for the program's first byte: %w", err)
	}
	defer errFile.Close()
	cmd.Stdout, cmd.Stderr = errFile, errFile

	if t.Stop != nil {
		t.Stop()
	}
	end := isolate(cmd)
	if err := cmd.Start(); err != nil {
		return res, fmt.Errorf("starting %s: %w", t.Name, err)
	}
	defer func() {
		if cmd.Process != nil {
			// On Linux, end ends every process of the session. The kill
			// ends the terminal on the other systems.
			end()
			_ = cmd.Process.Kill()
			_, _ = cmd.Process.Wait()
		}
		if t.Stop != nil {
			t.Stop()
		}
	}()

	// The window gets the size of the session before the program starts,
	// so that the program draws at that size from its first byte.
	if gate != "" {
		if err := fitOpened(cols, rows); err != nil {
			return res, err
		}
		if err := os.WriteFile(gate, nil, 0o644); err != nil {
			return res, fmt.Errorf("starting the program: %w", err)
		}
	}

	// The log file is the readiness signal and the quiescence signal both.
	// The demo writes its prompt through rline, which logs every byte it
	// writes, so the file growing means the program is drawing and the file
	// going still means it has stopped. That needs nothing from the emulator,
	// which is what lets the same rule work for all of them.
	if err := waitForFirstByte(res.logPath, DefaultStart); err != nil {
		return res, err
	}
	// The first byte is not the whole first draw. script(1) writes a line
	// of its own before bash starts, and a key typed before bash reads the
	// terminal is echoed by the terminal driver.
	if err := waitForQuiet(res.logPath, 300*time.Millisecond); err != nil {
		return res, err
	}
	if err := focusWindow(t); err != nil {
		return res, err
	}

	quiet := s.Quiet
	if quiet == 0 {
		quiet = DefaultQuiet
	}
	// A picture after every step rather than only at the end.
	//
	// The end state is what a golden log pins, but it is not what a person
	// needs to see: a cursor that lands in the wrong column for one step and
	// is corrected by the next leaves no trace in the final frame. The steps
	// are numbered so they sort, and they are what -video is for as well.
	steps := filepath.Join(dir, s.Name)
	// The pictures of an earlier run go, so that none of them is taken for
	// a step of this one.
	if err := os.RemoveAll(steps); err != nil {
		return res, fmt.Errorf("removing the steps of an earlier run: %w", err)
	}
	if err := os.MkdirAll(steps, 0o755); err != nil {
		return res, fmt.Errorf("making the step directory: %w", err)
	}
	for i, step := range s.Keys {
		if err := sendStep(step); err != nil {
			return res, err
		}
		w := step.Wait
		if w == 0 {
			w = quiet
		}
		if err := waitForQuiet(res.logPath, w); err != nil {
			return res, err
		}
		_ = screenshot(t, filepath.Join(steps, fmt.Sprintf("%02d-%s.png", i+1, stepName(step))))
	}

	// The screen as text is an extra, and the run goes on without it. But a
	// run that wrote no .grid file must say why: on hail-win11 on
	// 2026-12-06, wezterm wrote none, and nothing said so (backlog item 204).
	if t.GetText != nil {
		text, err := t.GetText()
		if err == nil {
			res.gridPath = filepath.Join(dir, s.Name+".grid")
			err = os.WriteFile(res.gridPath, []byte(text), 0o644)
		}
		if err != nil {
			fmt.Printf("   no .grid file: %s\n", gridError(err))
		}
	}
	if err := screenshot(t, res.shotPath); err != nil {
		return res, fmt.Errorf("photographing the window: %w", err)
	}
	// What the program writes after this is its answer to the terminal
	// closing, and no key caused it. When the terminal closes, the program
	// gets SIGHUP, and rline moves the cursor to the end of the line and
	// ends it, and the SQL example logs the end of its input. The log is
	// read while the program does this, so a run kept none, some or all of
	// those lines, and the log differed between runs.
	fi, err := os.Stat(res.logPath)
	if err != nil {
		return res, fmt.Errorf("reading the size of the log: %w", err)
	}
	res.logSize = fi.Size()
	if keep {
		fmt.Printf("   (left open; press enter here to close)\n")
		_, _ = fmt.Scanln()
	}
	return res, nil
}

// sendStep types one step.
func sendStep(s Step) error {
	switch {
	case s.Cols != 0 && s.Rows != 0:
		if err := resizeWindow(s.Cols, s.Rows); err != nil {
			return err
		}
		winCols, winRows = s.Cols, s.Rows
		return nil
	case s.Key != "":
		return typeKey(s.Key)
	case s.Text != "":
		return typeText(s.Text)
	}
	return nil
}

// innerScript returns the script of /bin/sh that sets the title of the
// window, goes to home and runs cmdline there. When gate is not "", the
// script first waits until the file gate exists, so that the harness can
// give the window its size before the program starts (backlog item 211).
func innerScript(home, gate string, cmdline []string) string {
	wait := ""
	if gate != "" {
		wait = fmt.Sprintf("until [ -e %s ]; do sleep 0.05; done; ", shellJoinWords([]string{gate}))
	}
	return fmt.Sprintf("printf '\033]0;%s\007'; %scd %s && exec %s",
		appID, wait, shellJoinWords([]string{home}), shellJoinWords(cmdline))
}

// waitForFirstByte waits for the program to write anything at all.
//
// Reading until quiet cannot tell a program that has finished drawing from
// one that has not started, and a terminal emulator takes long enough to open
// a window that the difference is not theoretical. Keys typed before the
// program is reading go to the terminal, which echoes them, and then the
// program turns raw mode on and throws them away.
func waitForFirstByte(path string, limit time.Duration) error {
	deadline := time.Now().Add(limit)
	for time.Now().Before(deadline) {
		if fi, err := os.Stat(path); err == nil && fi.Size() > 0 {
			return nil
		}
		time.Sleep(20 * time.Millisecond)
	}
	return fmt.Errorf("the program wrote nothing within %v, so it never started", limit)
}

// waitForQuiet waits until the log has not grown for quiet.
func waitForQuiet(path string, quiet time.Duration) error {
	var last int64 = -1
	still := time.Now()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		fi, err := os.Stat(path)
		if err != nil {
			return fmt.Errorf("reading the log while waiting for it to settle: %w", err)
		}
		if fi.Size() != last {
			last, still = fi.Size(), time.Now()
		} else if time.Since(still) >= quiet {
			return nil
		}
		time.Sleep(20 * time.Millisecond)
	}
	return errors.New("the program never stopped writing")
}

// terminalSaid returns the first line the terminal wrote, if it wrote any.
//
// Reported even on a run that passed, because a terminal that is complaining
// about its own configuration is drawing something other than what a clean
// one would, and the screenshot is then a picture of that.
func terminalSaid(path string) string {
	b, err := os.ReadFile(path)
	if err != nil || len(b) == 0 {
		return ""
	}
	first, _, _ := strings.Cut(strings.TrimSpace(string(b)), "\n")
	return first
}

// gridError says why a terminal gave no screen as text. When the command
// that asks for it fails, its exit status alone does not say why, so the
// first line that the command wrote to its standard error is added.
func gridError(err error) string {
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		if first, _, _ := strings.Cut(strings.TrimSpace(string(ee.Stderr)), "\n"); first != "" {
			return fmt.Sprintf("%v: %s", err, first)
		}
	}
	return err.Error()
}

// stepName is a short label for a step, for a file name a person can read.
func stepName(s Step) string {
	switch {
	case s.Cols != 0:
		return fmt.Sprintf("resize-%dx%d", s.Cols, s.Rows)
	case s.Key != "":
		return strings.ReplaceAll(s.Key, "+", "-")
	default:
		// The name keeps at most 12 bytes of the text, and is cut where a
		// character starts, so that it does not end in part of one.
		t := s.Text
		if len(t) > 12 {
			n := 12
			for n > 0 && !utf8.RuneStart(t[n]) {
				n--
			}
			t = t[:n]
		}
		return "type-" + strings.Map(func(r rune) rune {
			if r == ' ' || r == '/' || r == '\\' {
				return '_'
			}
			// Windows allows none of these in the name of a file. The
			// pictures of the steps that typed "(*" and "> 9" were not
			// saved on hail-win11.
			if isWindows && strings.ContainsRune(`*?"<>|:`, r) {
				return '_'
			}
			return r
		}, t)
	}
}
