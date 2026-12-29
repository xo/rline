//go:build (linux && !wasip2) || darwin

package rline

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/xo/rline/internal/capture"
	"github.com/xo/rline/key"
	"golang.org/x/sys/unix"
)

// The one device test that needs a real terminal rather than a pipe.
//
// It is here rather than in tty_test.go because it needs capture.OpenPTY,
// which is written for Linux and macOS only. The other eleven device tests
// use pipes and environment variables, so they run on every Unix the package
// builds for. Splitting them is what gives FreeBSD and its relatives real
// coverage of the terminal layer without anyone writing pseudo-terminal code
// for a system they cannot run.

// TestTTYOnARealTerminal drives the whole terminal path against a
// pseudo-terminal: opening it, going into raw mode, reading keys through the
// decoder, and putting the terminal back.
//
// Nothing else covers raw mode. A pipe is not a terminal, so the unit tests
// above stop at the point where the settings are read.
func TestTTYOnARealTerminal(t *testing.T) {
	leader, follower, err := capture.OpenPTY()
	if err != nil {
		t.Skipf("no pseudo-terminal available: %v", err)
	}
	t.Cleanup(func() {
		_ = leader.Close()
		_ = follower.Close()
	})
	fd := int(follower.Fd())
	if !isTerminal(fd) {
		t.Fatal("the follower side of a pseudo-terminal is not a terminal")
	}

	term, err := openDecoder(fd)
	if err != nil {
		t.Fatalf("opening the terminal: %v", err)
	}
	t.Cleanup(func() { _ = term.close() })

	before, err := unix.IoctlGetTermios(fd, termiosGet)
	if err != nil {
		t.Fatalf("reading the terminal settings: %v", err)
	}
	if before.Lflag&unix.ECHO == 0 {
		t.Fatal("echo was already off before raw mode")
	}
	// The decoder keeps the output speed for the padding of the visible bell.
	if want := outputSpeed(before); want == 0 || term.baud != want {
		t.Errorf("the decoder has the speed %d, and the terminal has %d", term.baud, want)
	}
	if err := term.startRaw(); err != nil {
		t.Fatalf("starting raw mode: %v", err)
	}
	during, err := unix.IoctlGetTermios(fd, termiosGet)
	if err != nil {
		t.Fatalf("reading the terminal settings in raw mode: %v", err)
	}
	// These are tested one at a time rather than in a loop, because the width
	// of Lflag differs by system and an untyped constant fits either one
	// while a slice of them would have to pick a type.
	if during.Lflag&unix.ECHO != 0 {
		t.Error("raw mode left echo on")
	}
	if during.Lflag&unix.ICANON != 0 {
		t.Error("raw mode left the terminal reading a line at a time")
	}
	if during.Lflag&unix.ISIG != 0 {
		t.Error("raw mode left ctrl+c raising a signal rather than arriving as a key")
	}
	if during.Lflag&unix.IEXTEN != 0 {
		t.Error("raw mode left extended input handling on")
	}

	// A key typed at the leader side arrives at the follower side, and the
	// decoder turns the bytes into one key.
	if _, err := leader.WriteString("a\x1b[A"); err != nil {
		t.Fatalf("writing to the terminal: %v", err)
	}
	for _, want := range []key.Code{'a', key.Up} {
		got, ok := term.readTimeout(2 * time.Second)
		if !ok {
			t.Fatalf("no key arrived where %08x was sent", want)
		}
		if got != want {
			t.Errorf("read %08x, want %08x", got, want)
		}
	}

	term.endRaw()
	after, err := unix.IoctlGetTermios(fd, termiosGet)
	if err != nil {
		t.Fatalf("reading the terminal settings after raw mode: %v", err)
	}
	if after.Lflag != before.Lflag || after.Iflag != before.Iflag || after.Cflag != before.Cflag {
		t.Error("the terminal was not put back the way it was")
	}
}

// TestRawModeKeepsWhatWasTypedBeforeIt checks that entering and leaving raw
// mode keeps input that was already waiting, as readline keeps it, which is
// what termiosSetDrain is for: TCSETSW and TIOCSETAW set the attributes and
// leave the input queue alone, where TCSETSF and TIOCSETAF empty it (D66).
// Until D66, rline emptied it, as the C does, and lost every line of a paste
// after the first, because each line leaves raw mode and enters it again.
//
// Nothing else on this side of the terminal covers the difference. ken-mba
// found that the flushing constant could be swapped for the plain one with
// the whole suite still passing, and docs/LESSONS.md tells that story.
func TestRawModeKeepsWhatWasTypedBeforeIt(t *testing.T) {
	leader, follower, err := capture.OpenPTY()
	if err != nil {
		t.Skipf("no pseudo-terminal available: %v", err)
	}
	t.Cleanup(func() {
		_ = leader.Close()
		_ = follower.Close()
	})

	term, err := openDecoder(int(follower.Fd()))
	if err != nil {
		t.Fatalf("opening the terminal: %v", err)
	}
	t.Cleanup(func() { _ = term.close() })

	if _, err := leader.WriteString("abc\n"); err != nil {
		t.Fatalf("writing to the terminal: %v", err)
	}

	// Waiting for the echo rather than sleeping. The terminal is still in
	// canonical mode with echo on, so the line discipline sends back what it
	// accepted, and that arriving is what proves the bytes reached the input
	// queue before raw mode started.
	echoed := make(chan struct{})
	go func() {
		defer close(echoed)
		_, _ = leader.Read(make([]byte, 64))
	}()
	select {
	case <-echoed:
	case <-time.After(2 * time.Second):
		t.Fatal("the terminal never echoed what was typed, so nothing was waiting and this test checked nothing")
	}

	// The tty reads one byte at a time, so what is not read yet stays in the
	// terminal's queue, where leaving raw mode and entering it again could
	// empty it.
	for _, want := range "abc" {
		if err := term.startRaw(); err != nil {
			t.Fatalf("starting raw mode: %v", err)
		}
		got, ok := term.readTimeout(2 * time.Second)
		term.endRaw()
		if !ok {
			t.Fatalf("raw mode lost %q, which was typed before it started", want)
		}
		if got != key.Code(want) {
			t.Fatalf("raw mode read %08x, want %q", got, want)
		}
	}
}

// TestNoEchoKeepsWhatWasTypedBeforeIt checks that the mode that reads a
// password keeps input that was already waiting, as raw mode keeps it (D66).
func TestNoEchoKeepsWhatWasTypedBeforeIt(t *testing.T) {
	leader, follower, err := capture.OpenPTY()
	if err != nil {
		t.Skipf("no pseudo-terminal available: %v", err)
	}
	t.Cleanup(func() {
		_ = leader.Close()
		_ = follower.Close()
	})
	d, err := openTTY(int(follower.Fd()))
	if err != nil {
		t.Fatalf("opening the terminal: %v", err)
	}
	t.Cleanup(func() { _ = d.close() })
	out := readPTY(leader)
	if _, err := leader.WriteString("ab\n"); err != nil {
		t.Fatalf("writing to the terminal: %v", err)
	}
	// The echo proves that the line reached the input queue.
	if !out.waitFor("ab", 2*time.Second) {
		t.Fatal("the terminal never echoed what was typed, so nothing was waiting and this test checked nothing")
	}
	for _, want := range "ab" {
		if err := d.startNoEcho(); err != nil {
			t.Fatalf("turning off echo: %v", err)
		}
		got, ok := d.readByte(2 * time.Second)
		d.endNoEcho()
		if !ok {
			t.Fatalf("turning off echo lost %q, which was typed before it", want)
		}
		if rune(got) != want {
			t.Fatalf("read %q with echo off, want %q", got, want)
		}
	}
}

// ptyOutput collects what a program writes to the leader of a
// pseudo-terminal, so that a test can wait for a sequence in it.
type ptyOutput struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

// readPTY copies what arrives on leader into a ptyOutput until the leader is
// closed.
func readPTY(leader *os.File) *ptyOutput {
	o := &ptyOutput{}
	go func() {
		b := make([]byte, 4096)
		for {
			n, err := leader.Read(b)
			o.mu.Lock()
			o.buf.Write(b[:n])
			o.mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	return o
}

// String returns everything that arrived so far.
func (o *ptyOutput) String() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.buf.String()
}

// waitFor waits for s to arrive, and reports whether it did within timeout.
func (o *ptyOutput) waitFor(s string, timeout time.Duration) bool {
	for end := time.Now().Add(timeout); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if strings.Contains(o.String(), s) {
			return true
		}
	}
	return strings.Contains(o.String(), s)
}

// TestRawModeTurnsOnBracketedPaste checks that raw mode turns on bracketed
// paste mode when it is asked to, and that leaving raw mode turns it off.
func TestRawModeTurnsOnBracketedPaste(t *testing.T) {
	leader, follower, err := capture.OpenPTY()
	if err != nil {
		t.Skipf("no pseudo-terminal available: %v", err)
	}
	t.Cleanup(func() {
		_ = leader.Close()
		_ = follower.Close()
	})
	term, err := openDecoder(int(follower.Fd()))
	if err != nil {
		t.Fatalf("opening the terminal: %v", err)
	}
	t.Cleanup(func() { _ = term.close() })
	out := readPTY(leader)

	// Off is first, so that the sequences that arrive later cannot be
	// mistaken for it.
	term.setPaste(false)
	if err := term.startRaw(); err != nil {
		t.Fatalf("starting raw mode: %v", err)
	}
	term.endRaw()
	term.setPaste(true)
	if err := term.startRaw(); err != nil {
		t.Fatalf("starting raw mode: %v", err)
	}
	if !out.waitFor(pasteOn, 2*time.Second) {
		t.Fatalf("raw mode wrote %q, and no %q", out.String(), pasteOn)
	}
	term.endRaw()
	// The bytes that bash 5.3 writes around a line, recorded on a
	// pseudo-terminal: readline writes a carriage return after it turns the
	// mode off (D78).
	const want = "\x1b[?2004h\x1b[?2004l\r"
	if !out.waitFor(want, 2*time.Second) {
		t.Fatalf("leaving raw mode wrote %q, want %q", out.String(), want)
	}
	if got := out.String(); got != want {
		t.Errorf("the terminal got %q, want %q", got, want)
	}
}

// TestReadLineKeepsAPaste checks the whole path that usql found broken: a
// paste of several lines into a terminal. Without bracketed paste each line
// is a line of its own, and none is lost between them. With it, the paste is
// one line of several rows, which Enter hands back. An inputrc file can turn
// bracketed paste off, as in readline.
func TestReadLineKeepsAPaste(t *testing.T) {
	t.Setenv("TERM", "xterm")
	off := filepath.Join(t.TempDir(), "inputrc")
	if err := os.WriteFile(off, []byte("set enable-bracketed-paste off\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name  string
		opts  []Option
		paste string
		want  []string
		mode  bool
	}{
		{"plain", nil, "one\rtwo\rthree\r", []string{"one", "two", "three"}, true},
		{"bracketed", nil, "\x1b[200~one\rtwo\x1b[Athree\x03\x1b[201~\r", []string{"one\ntwo\x1b[Athree\x03"}, true},
		{"turned off", []Option{WithInputrcFile(off)}, "one\rtwo\r", []string{"one", "two"}, false},
	}
	for _, test := range tests {
		leader, follower, err := capture.OpenPTY()
		if err != nil {
			t.Skipf("no pseudo-terminal available, so a paste was not checked: %v", err)
		}
		s, err := New(append([]Option{WithStdin(follower), WithStdout(follower)}, test.opts...)...)
		if err != nil {
			t.Fatal(err)
		}
		out := readPTY(leader)
		lines := make(chan string, len(test.want))
		go func() {
			for range test.want {
				line, err := s.ReadLine("")
				if err != nil {
					t.Errorf("%s: ReadLine: %v", test.name, err)
				}
				lines <- line
			}
		}()
		// The prompt is drawn when the first line is read, and the paste
		// comes after it.
		if !out.waitFor("\x1b[", 2*time.Second) {
			t.Fatalf("%s: nothing was drawn", test.name)
		}
		if _, err := leader.WriteString(test.paste); err != nil {
			t.Fatal(err)
		}
		for i, want := range test.want {
			select {
			case got := <-lines:
				if got != want {
					t.Errorf("%s: line %d is %q, want %q", test.name, i, got, want)
				}
			case <-time.After(5 * time.Second):
				t.Fatalf("%s: line %d never came back, and the terminal got %q", test.name, i, out.String())
			}
		}
		// The last line turns the mode off after it comes back, so the
		// output is waited for.
		if test.mode && !out.waitFor(pasteOff, 2*time.Second) {
			t.Errorf("%s: bracketed paste mode was not turned off after the last line", test.name)
		}
		if on := strings.Contains(out.String(), pasteOn); on != test.mode {
			t.Errorf("%s: bracketed paste mode was turned on %t, want %t", test.name, on, test.mode)
		}
		_ = s.Close()
		_ = leader.Close()
		_ = follower.Close()
	}
}

// TestSizeReadsTheTerminal checks that Size gives the size of the terminal
// that the Session writes to, and gives the new size after a change.
func TestSizeReadsTheTerminal(t *testing.T) {
	leader, follower, err := capture.OpenPTY()
	if err != nil {
		t.Skipf("no pseudo-terminal available: %v", err)
	}
	t.Cleanup(func() {
		_ = leader.Close()
		_ = follower.Close()
	})
	s, err := New(WithStdin(follower), WithStdout(follower))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	for _, want := range []unix.Winsize{{Col: 100, Row: 30}, {Col: 123, Row: 41}} {
		if err := unix.IoctlSetWinsize(int(leader.Fd()), unix.TIOCSWINSZ, &want); err != nil {
			t.Fatalf("setting the size of the terminal: %v", err)
		}
		if cols, rows := s.Size(); cols != int(want.Col) || rows != int(want.Row) {
			t.Errorf("Size gave %d by %d, want %d by %d", cols, rows, want.Col, want.Row)
		}
	}
}

// TestNewKeepsTheOutputSpeed checks that New gives the terminal the output
// speed of the terminal it reads, which the visible bell pads with.
func TestNewKeepsTheOutputSpeed(t *testing.T) {
	leader, follower, err := capture.OpenPTY()
	if err != nil {
		t.Skipf("no pseudo-terminal available: %v", err)
	}
	t.Cleanup(func() {
		_ = leader.Close()
		_ = follower.Close()
	})
	mode, err := unix.IoctlGetTermios(int(follower.Fd()), termiosGet)
	if err != nil {
		t.Fatalf("reading the terminal settings: %v", err)
	}
	s, err := New(WithStdin(follower), WithStdout(follower))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	if want := outputSpeed(mode); want == 0 || s.env.term.baud != want {
		t.Errorf("the terminal has the speed %d, and the device has %d", s.env.term.baud, want)
	}
}

// TestOpenDecoderReadsTheBareLocaleNameAsC checks that openDecoder reads the
// bare locale name UTF-8 as the C locale. glibc 2.44 has no locale of that
// name and bash 5.3 read it as C. rline reads it so on macOS too, which has
// one, by the maintainer's choice (D114).
func TestOpenDecoderReadsTheBareLocaleNameAsC(t *testing.T) {
	leader, follower, err := capture.OpenPTY()
	if err != nil {
		t.Skipf("no pseudo-terminal available: %v", err)
	}
	t.Cleanup(func() {
		_ = leader.Close()
		_ = follower.Close()
	})
	t.Setenv("LC_ALL", "")
	t.Setenv("LC_CTYPE", "UTF-8")
	t.Setenv("LANG", "")
	term, err := openDecoder(int(follower.Fd()))
	if err != nil {
		t.Fatalf("opening the terminal: %v", err)
	}
	t.Cleanup(func() { _ = term.close() })
	if term.isUTF8 || !term.cLocale {
		t.Errorf("with LC_CTYPE=UTF-8, the input is UTF-8 %t and the locale is C %t, want false and true",
			term.isUTF8, term.cLocale)
	}
}

// signalChildEnv names the case that TestSignalChild runs, in a process of
// its own. A signal that ends the program would end the tests too, so each
// case runs in a child process and the parent reads how it ended.
const signalChildEnv = "RLINE_SIGNAL_CHILD"

// TestSignalsReachTheProgram checks what happens to a program that holds a
// Session when it gets a signal. Each case runs in a child process that has a
// pseudo-terminal for its keyboard and its output. The parent reads how the
// child ended, and how the child left the terminal.
func TestSignalsReachTheProgram(t *testing.T) {
	for _, tc := range []struct {
		name string
		// sig is the signal that is to end the child, or 0 when the child is
		// to exit by itself.
		sig syscall.Signal
	}{
		// Between reads a signal is the program's. Its own handler gets the
		// signal, and the program goes on. Until D48, rline sent the signal
		// again with the program's handler taken away, so the program died.
		{name: "between reads with a handler"},
		// With no handler, the signal does what it always does.
		{name: "between reads without a handler", sig: unix.SIGINT},
		// In raw mode rline puts the terminal back, and then the signal
		// ends the program.
		{name: "in raw mode", sig: unix.SIGTERM},
		// Or reaches the program's handler, when it has one.
		{name: "in raw mode with a handler"},
		// While a password is read, rline puts the echo back first, and
		// takes it away again when the program goes on (D168).
		{name: "in a password", sig: unix.SIGTERM},
		{name: "in a password with a handler"},
		// A signal that WithHandledSignals names comes once, and the read
		// goes on (D170). One that it does not name still ends the program
		// with the terminal put back.
		{name: "handled in raw mode"},
		{name: "handled in a password"},
		{name: "not handled in raw mode", sig: unix.SIGTERM},
		{name: "not handled in a password", sig: unix.SIGTERM},
		{name: "every signal handled"},
		{name: "handled in the first line alone"},
		{name: "ignored by the program"},
		// While another program has the terminal, the keys that raise a
		// signal are that program's.
		{name: "during release"},
		// After Release, the signal is the program's again.
		{name: "after release", sig: unix.SIGINT},
	} {
		t.Run(tc.name, func(t *testing.T) {
			leader, follower, err := capture.OpenPTY()
			if err != nil {
				t.Skipf("no pseudo-terminal available: %v", err)
			}
			t.Cleanup(func() {
				_ = leader.Close()
				_ = follower.Close()
			})
			before, err := unix.IoctlGetTermios(int(follower.Fd()), termiosGet)
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(os.Args[0], "-test.run=^TestSignalChild$")
			cmd.Env = append(os.Environ(), signalChildEnv+"="+tc.name)
			cmd.ExtraFiles = []*os.File{follower}
			var out bytes.Buffer
			cmd.Stdout, cmd.Stderr = &out, &out
			err = cmd.Run()
			var exit *exec.ExitError
			switch {
			case err == nil && tc.sig != 0:
				t.Errorf("the child exited by itself, want it ended by %v\n%s", tc.sig, out.String())
			case err == nil:
			case !errors.As(err, &exit):
				t.Fatalf("running the child: %v", err)
			default:
				ws, ok := exit.Sys().(syscall.WaitStatus)
				switch {
				case !ok:
					t.Fatalf("no wait status for the child: %v", err)
				case !ws.Signaled():
					t.Errorf("the child exited with status %d, want it ended by %v\n%s", ws.ExitStatus(), tc.sig, out.String())
				case ws.Signal() != tc.sig:
					t.Errorf("the child was ended by %v, want %v\n%s", ws.Signal(), tc.sig, out.String())
				}
			}
			after, err := unix.IoctlGetTermios(int(follower.Fd()), termiosGet)
			if err != nil {
				t.Fatal(err)
			}
			if after.Lflag != before.Lflag || after.Iflag != before.Iflag {
				t.Error("the child left the terminal changed")
			}
		})
	}
}

// TestSignalChild is the child process of TestSignalsReachTheProgram. It
// does nothing unless that test started it.
func TestSignalChild(t *testing.T) {
	name := os.Getenv(signalChildEnv)
	if name == "" {
		t.Skip("run only as the child process of TestSignalsReachTheProgram")
	}
	tty := os.NewFile(3, "terminal")
	opts := []Option{WithStdin(tty), WithStdout(tty)}
	// programHandles is the answer of WithHandledSignals in the cases that
	// give the option.
	var programHandles func(os.Signal) bool
	switch name {
	case "handled in raw mode", "handled in a password", "not handled in raw mode",
		"not handled in a password", "handled in the first line alone":
		programHandles = func(sig os.Signal) bool { return sig == unix.SIGINT }
	case "every signal handled", "ignored by the program":
		programHandles = func(os.Signal) bool { return true }
	}
	if programHandles != nil {
		opts = append(opts, WithHandledSignals(func(sig os.Signal) bool { return programHandles(sig) }))
	}
	s, err := New(opts...)
	if err != nil {
		t.Fatal(err)
	}
	if !s.Interactive() {
		t.Fatal("the Session did not open the terminal, so no signal was watched")
	}
	// The cases between reads start with a read that ended, because the end
	// of a read is where rline gives the signals back.
	read := func() {
		if err := s.env.keys.startRaw(); err != nil {
			t.Fatal(err)
		}
		s.env.keys.endRaw()
	}
	handle := func() chan os.Signal {
		ch := make(chan os.Signal, 2)
		signal.Notify(ch, unix.SIGINT)
		return ch
	}
	handled := func(ch chan os.Signal) {
		select {
		case <-ch:
		default:
			t.Fatal("the program's handler did not get the signal")
		}
	}
	raise := func(sig syscall.Signal) {
		if err := unix.Kill(unix.Getpid(), sig); err != nil {
			t.Fatal(err)
		}
		// Long enough for rline's watcher to act, if it is going to.
		time.Sleep(300 * time.Millisecond)
	}
	startRaw := func() {
		if err := s.env.keys.startRaw(); err != nil {
			t.Fatal(err)
		}
	}
	// count is how many times the program got a signal since the last count.
	count := func(ch chan os.Signal) int {
		n := 0
		for {
			select {
			case <-ch:
				n++
			default:
				return n
			}
		}
	}
	settings := func() *unix.Termios {
		mode, err := unix.IoctlGetTermios(int(tty.Fd()), termiosGet)
		if err != nil {
			t.Fatal(err)
		}
		return mode
	}
	switch name {
	case "handled in raw mode", "every signal handled":
		// SIGUSR1 is no signal of rline. It would come twice too, if rline
		// caught every signal.
		ch := make(chan os.Signal, 4)
		signal.Notify(ch, unix.SIGINT, unix.SIGUSR1)
		startRaw()
		for _, sig := range []syscall.Signal{unix.SIGINT, unix.SIGUSR1, unix.SIGINT} {
			raise(sig)
			if n := count(ch); n != 1 {
				t.Fatalf("the program got %v %d times, want once", sig, n)
			}
			if settings().Lflag&unix.ICANON != 0 {
				t.Fatalf("the terminal left raw mode at %v", sig)
			}
		}
		s.env.keys.endRaw()
	case "handled in the first line alone":
		ch := handle()
		startRaw()
		raise(unix.SIGINT)
		if n := count(ch); n != 1 {
			t.Fatalf("the program got the signal %d times, want once", n)
		}
		s.env.keys.endRaw()
		programHandles = func(os.Signal) bool { return false }
		startRaw()
		raise(unix.SIGINT)
		if n := count(ch); n != 2 {
			t.Fatalf("the program got the signal %d times in the second line, want twice", n)
		}
	case "ignored by the program":
		signal.Ignore(unix.SIGTTIN, unix.SIGTTOU)
		read()
		for _, sig := range []syscall.Signal{unix.SIGTTIN, unix.SIGTTOU} {
			if !signal.Ignored(sig) {
				t.Fatalf("%v is not ignored after a read", sig)
			}
		}
	case "not handled in raw mode":
		startRaw()
		raise(unix.SIGTERM)
	case "handled in a password":
		ch := handle()
		go func() { _, _ = s.Password("") }()
		time.Sleep(200 * time.Millisecond)
		raise(unix.SIGINT)
		if n := count(ch); n != 1 {
			t.Fatalf("the program got the signal %d times, want once", n)
		}
		if settings().Lflag&unix.ECHO != 0 {
			t.Fatal("the echo is on while the password is still read")
		}
		dev, ok := s.env.keys.ctrl.(noEchoDevice)
		if !ok {
			t.Fatal("the terminal cannot turn off echo")
		}
		dev.endNoEcho()
	case "not handled in a password":
		go func() { _, _ = s.Password("") }()
		time.Sleep(200 * time.Millisecond)
		raise(unix.SIGTERM)
	case "between reads with a handler":
		read()
		ch := handle()
		raise(unix.SIGINT)
		handled(ch)
	case "between reads without a handler":
		read()
		raise(unix.SIGINT)
	case "after release":
		if err := s.Release(func(*os.File) error { return nil }); err != nil {
			t.Fatal(err)
		}
		raise(unix.SIGINT)
	case "in raw mode":
		if err := s.env.keys.startRaw(); err != nil {
			t.Fatal(err)
		}
		raise(unix.SIGTERM)
	case "in raw mode with a handler":
		ch := handle()
		if err := s.env.keys.startRaw(); err != nil {
			t.Fatal(err)
		}
		raise(unix.SIGINT)
		handled(ch)
		// The terminal is checked by the parent, after the exit.
	case "in a password":
		go func() { _, _ = s.Password("") }()
		time.Sleep(200 * time.Millisecond)
		raise(unix.SIGTERM)
	case "in a password with a handler":
		ch := handle()
		go func() { _, _ = s.Password("") }()
		time.Sleep(200 * time.Millisecond)
		raise(unix.SIGINT)
		handled(ch)
		// The password is still read, so nothing that is typed may show.
		mode, err := unix.IoctlGetTermios(int(tty.Fd()), termiosGet)
		if err != nil {
			t.Fatal(err)
		}
		if mode.Lflag&unix.ECHO != 0 {
			t.Fatal("the echo is on while the password is still read")
		}
		// A second signal takes the same way.
		raise(unix.SIGINT)
		handled(ch)
		dev, ok := s.env.keys.ctrl.(noEchoDevice)
		if !ok {
			t.Fatal("the terminal cannot turn off echo")
		}
		dev.endNoEcho()
	case "during release":
		err := s.Release(func(*os.File) error {
			raise(unix.SIGINT)
			raise(unix.SIGQUIT)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	default:
		t.Fatalf("no case called %q", name)
	}
	os.Exit(0)
}

// TestReleaseReadsTheSizeAgain checks that a Session knows the size of the
// terminal after Release, without a resize signal, because the program that
// had the terminal can have changed it.
func TestReleaseReadsTheSizeAgain(t *testing.T) {
	leader, follower, err := capture.OpenPTY()
	if err != nil {
		t.Skipf("no pseudo-terminal available: %v", err)
	}
	t.Cleanup(func() {
		_ = leader.Close()
		_ = follower.Close()
	})
	resize := func(cols, rows uint16) error {
		return unix.IoctlSetWinsize(int(leader.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Col: cols, Row: rows})
	}
	if err := resize(100, 30); err != nil {
		t.Fatal(err)
	}
	s, err := New(WithStdin(follower), WithStdout(follower))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	if err := s.Release(func(*os.File) error { return resize(90, 20) }); err != nil {
		t.Fatal(err)
	}
	if got := s.env.term.width; got != 90 {
		t.Errorf("after Release the editor takes the terminal to be %d wide, want 90", got)
	}
}

// TestReadLineEndsWhenTheTerminalCloses checks that a read ends with io.EOF
// when the other side of the terminal closes, as it does when the window is
// closed. A program that ignores SIGHUP, as one under nohup does, then still
// stops. The read used to report nothing and the edit loop read again at once,
// on a full core, for ever. Backlog 54, from isocline's pull request 47.
func TestReadLineEndsWhenTheTerminalCloses(t *testing.T) {
	leader, follower, err := capture.OpenPTY()
	if err != nil {
		t.Skipf("no pseudo-terminal available, so a closed terminal was not checked: %v", err)
	}
	t.Cleanup(func() { _ = follower.Close() })
	s, err := New(WithStdin(follower), WithStdout(follower))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	// Take what the read draws, so that writing to the terminal never waits.
	go func() { _, _ = io.Copy(io.Discard, leader) }()

	done := make(chan error, 1)
	go func() {
		_, err := s.ReadLine("")
		done <- err
	}()
	time.Sleep(200 * time.Millisecond)
	if err := leader.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if !errors.Is(err, io.EOF) {
			t.Errorf("ReadLine on a closed terminal answered %v, want io.EOF", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("ReadLine did not return after the terminal closed")
	}
}

// TestReadLineWithStartsTheLine checks that ReadLineWith starts the line with
// its text on a real terminal, and that the next ReadLine starts empty (D73).
func TestReadLineWithStartsTheLine(t *testing.T) {
	t.Setenv("TERM", "xterm")
	leader, follower, err := capture.OpenPTY()
	if err != nil {
		t.Skipf("no pseudo-terminal available, so ReadLineWith was not checked: %v", err)
	}
	defer leader.Close()
	defer follower.Close()
	s, err := New(WithStdin(follower), WithStdout(follower))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	out := readPTY(leader)
	lines := make(chan string, 2)
	go func() {
		for _, text := range []string{"hello", ""} {
			line, err := s.ReadLineWith("$ ", text)
			if err != nil {
				t.Errorf("ReadLineWith: %v", err)
			}
			lines <- line
		}
	}()
	for i, want := range []string{"hello!", "x"} {
		// The prompt of this line is the (i+1)th that the terminal got.
		for end := time.Now().Add(2 * time.Second); strings.Count(out.String(), "$ ") <= i; time.Sleep(10 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("line %d: no prompt was drawn, and the terminal got %q", i, out.String())
			}
		}
		if _, err := leader.WriteString(want[len(want)-1:] + "\r"); err != nil {
			t.Fatal(err)
		}
		select {
		case got := <-lines:
			if got != want {
				t.Errorf("line %d is %q, want %q", i, got, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("line %d never came back, and the terminal got %q", i, out.String())
		}
	}
}

// TestRunAtPromptWakesTheTerminal checks that RunAtPrompt wakes a ReadLine
// that waits for a key on a real terminal, through the pipe that the read
// waits on beside it (D87).
func TestRunAtPromptWakesTheTerminal(t *testing.T) {
	t.Setenv("TERM", "xterm")
	leader, follower, err := capture.OpenPTY()
	if err != nil {
		t.Skipf("no pseudo-terminal available, so the wake was not checked: %v", err)
	}
	defer leader.Close()
	defer follower.Close()
	s, err := New(WithStdin(follower), WithStdout(follower))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	out := readPTY(leader)
	done := make(chan string, 1)
	go func() {
		line, _ := s.ReadLine("$ ")
		done <- line
	}()
	if !out.waitFor("$ ", 2*time.Second) {
		t.Fatal("no prompt was drawn")
	}
	s.RunAtPrompt(writeAtPrompt("woken\n", nil))
	if !out.waitFor("woken", 2*time.Second) {
		t.Fatalf("RunAtPrompt did not wake the read, and the terminal got %q", out.String())
	}
	if _, err := leader.WriteString("x\r"); err != nil {
		t.Fatal(err)
	}
	select {
	case line := <-done:
		if line != "x" {
			t.Errorf("the line is %q, want %q", line, "x")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the line never came back")
	}
}

// TestResizeWhileTheLineWaits checks, on a real terminal, that a change of
// size draws the line again while the line waits for a key, as bash 5.3
// draws its line at once on SIGWINCH, and that a change of size while the
// rest of a key sequence is awaited does not split the sequence (D98). The
// terminal sends SIGWINCH to its foreground process group, which the test
// is not in, so the test sends the signal itself, after the change.
func TestResizeWhileTheLineWaits(t *testing.T) {
	t.Setenv("TERM", "xterm")
	leader, follower, err := capture.OpenPTY()
	if err != nil {
		t.Skipf("no pseudo-terminal available, so a resize was not checked: %v", err)
	}
	defer leader.Close()
	defer follower.Close()
	resize := func(cols uint16) {
		t.Helper()
		if err := unix.IoctlSetWinsize(int(leader.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Col: cols, Row: 24}); err != nil {
			t.Fatalf("setting the size of the terminal: %v", err)
		}
		if err := unix.Kill(unix.Getpid(), unix.SIGWINCH); err != nil {
			t.Fatal(err)
		}
	}
	if err := unix.IoctlSetWinsize(int(leader.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Col: 80, Row: 24}); err != nil {
		t.Fatal(err)
	}
	s, err := New(WithStdin(follower), WithStdout(follower))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	out := readPTY(leader)
	done := make(chan string, 1)
	go func() {
		line, _ := s.ReadLine("$ ")
		done <- line
	}()
	if _, err := leader.WriteString("abc"); err != nil {
		t.Fatal(err)
	}
	if !out.waitFor("abc", 2*time.Second) {
		t.Fatalf("the line was not drawn, and the terminal got %q", out.String())
	}
	// A change of size while the line waits for a key draws the line again
	// at once.
	drawn := len(out.String())
	resize(40)
	if !waitForMore(out, drawn, 2*time.Second) {
		t.Fatalf("nothing was drawn after the size changed, and the terminal got %q", out.String())
	}
	// A change of size between ESC [ and D is drawn, and the bytes are
	// still one key, Left.
	if _, err := leader.WriteString("\x1b["); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	drawn = len(out.String())
	resize(60)
	if !waitForMore(out, drawn, 2*time.Second) {
		t.Fatalf("nothing was drawn after the size changed within a key sequence, and the terminal got %q", out.String())
	}
	if _, err := leader.WriteString("DX\r"); err != nil {
		t.Fatal(err)
	}
	select {
	case line := <-done:
		if line != "abXc" {
			t.Errorf("the line is %q, want %q", line, "abXc")
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("the line never came back, and the terminal got %q", out.String())
	}
}

// waitForMore waits for more than n bytes to arrive on o, and reports
// whether they did within timeout.
func waitForMore(o *ptyOutput, n int, timeout time.Duration) bool {
	for end := time.Now().Add(timeout); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if len(o.String()) > n {
			return true
		}
	}
	return len(o.String()) > n
}

// TestRawModeKeepsAChangeOfSettings checks that a change to the terminal's
// settings made between two lines, as stty makes one at the prompt, is what
// the terminal goes back to after the next line, as readline reads the
// settings each time it takes the terminal (D88). bash's case "A background
// program stops on writing to the terminal, with tostop set" needs it.
func TestRawModeKeepsAChangeOfSettings(t *testing.T) {
	t.Setenv("TERM", "xterm")
	leader, follower, err := capture.OpenPTY()
	if err != nil {
		t.Skipf("no pseudo-terminal available, so the settings were not checked: %v", err)
	}
	defer leader.Close()
	defer follower.Close()
	s, err := New(WithStdin(follower), WithStdout(follower))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	_ = readPTY(leader)
	fd := int(follower.Fd())
	for i, keys := range []string{"x\r", "y\r"} {
		if i == 1 {
			mode, err := unix.IoctlGetTermios(fd, termiosGet)
			if err != nil {
				t.Fatal(err)
			}
			mode.Lflag |= unix.TOSTOP
			if err := unix.IoctlSetTermios(fd, termiosSetDrain, mode); err != nil {
				t.Fatal(err)
			}
		}
		done := make(chan string, 1)
		go func() {
			line, _ := s.ReadLine("$ ")
			done <- line
		}()
		time.Sleep(50 * time.Millisecond)
		if _, err := leader.WriteString(keys); err != nil {
			t.Fatal(err)
		}
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatalf("line %d never came back", i)
		}
	}
	mode, err := unix.IoctlGetTermios(fd, termiosGet)
	if err != nil {
		t.Fatal(err)
	}
	if mode.Lflag&unix.TOSTOP == 0 {
		t.Error("tostop, set between the lines, was taken away after the next line")
	}
}

// passwordOnAPTY starts a Prompt on a pseudo-terminal for the tests of
// Password, and returns the leader, what the terminal got, and the Prompt.
func passwordOnAPTY(t *testing.T) (*os.File, *ptyOutput, *Prompt) {
	t.Helper()
	leader, follower, err := capture.OpenPTY()
	if err != nil {
		t.Skipf("no pseudo-terminal available, so a password was not checked: %v", err)
	}
	s, err := New(WithStdin(follower), WithStdout(follower))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = s.Close()
		_ = leader.Close()
		_ = follower.Close()
	})
	return leader, readPTY(leader), s
}

// answer is what a read of a line or a password gave.
type answer struct {
	text string
	err  error
}

// waitAnswer returns the answer that comes on c.
func waitAnswer(t *testing.T, c <-chan answer) answer {
	t.Helper()
	select {
	case a := <-c:
		return a
	case <-time.After(5 * time.Second):
		t.Fatal("the read did not return")
		return answer{}
	}
}

// TestPasswordWaitsAfterAWake checks that Password goes on waiting when the
// wait for a byte ends with no byte, as it does at a change of size and at
// RunAtPrompt. Password took that for the end of the input, and the password
// that the user then typed went to the next prompt, on the screen and into
// the history.
func TestPasswordWaitsAfterAWake(t *testing.T) {
	leader, out, s := passwordOnAPTY(t)
	done := make(chan answer, 1)
	go func() {
		pw, err := s.Password("password: ")
		done <- answer{pw, err}
	}()
	if !out.waitFor("password: ", 2*time.Second) {
		t.Fatal("no prompt was drawn")
	}
	for i := range 5 {
		if i%2 == 0 {
			if err := unix.IoctlSetWinsize(int(leader.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Col: uint16(60 + i), Row: 24}); err != nil {
				t.Fatal(err)
			}
			if err := unix.Kill(unix.Getpid(), unix.SIGWINCH); err != nil {
				t.Fatal(err)
			}
		} else {
			s.RunAtPrompt(writeAtPrompt("ran\n", nil))
		}
		time.Sleep(50 * time.Millisecond)
		select {
		case a := <-done:
			t.Fatalf("Password gave %q, %v before anything was typed", a.text, a.err)
		default:
		}
	}
	if _, err := leader.WriteString("secret\n"); err != nil {
		t.Fatal(err)
	}
	if a := waitAnswer(t, done); a.err != nil || a.text != "secret" {
		t.Errorf("Password gave %q, %v, want secret", a.text, a.err)
	}
	if strings.Contains(out.String(), "secret") {
		t.Errorf("the password is on the screen: %q", out.String())
	}
}

// TestTheEndOfAPasswordDoesNotEndTheNextRead checks that Ctrl-D at a password
// gives io.EOF for that password alone. The terminal is open still, so a line
// and a password that are read after it go on waiting after a wake.
func TestTheEndOfAPasswordDoesNotEndTheNextRead(t *testing.T) {
	leader, out, s := passwordOnAPTY(t)
	password := func(c chan<- answer) {
		pw, err := s.Password("password: ")
		c <- answer{pw, err}
	}
	done := make(chan answer, 1)
	go password(done)
	if !out.waitFor("password: ", 2*time.Second) {
		t.Fatal("no prompt was drawn")
	}
	if _, err := leader.WriteString("\x04"); err != nil {
		t.Fatal(err)
	}
	if a := waitAnswer(t, done); !errors.Is(a.err, io.EOF) {
		t.Fatalf("Password gave %q, %v at Ctrl-D, want io.EOF", a.text, a.err)
	}
	go func() {
		line, err := s.ReadLine("$ ")
		done <- answer{line, err}
	}()
	if !out.waitFor("$ ", 2*time.Second) {
		t.Fatal("no prompt was drawn after the password")
	}
	time.Sleep(50 * time.Millisecond)
	s.RunAtPrompt(writeAtPrompt("woken\n", nil))
	if !out.waitFor("woken", 2*time.Second) {
		t.Errorf("RunAtPrompt did not run, and the terminal got %q", out.String())
	}
	if _, err := leader.WriteString("x\r"); err != nil {
		t.Fatal(err)
	}
	if a := waitAnswer(t, done); a.err != nil || a.text != "x" {
		t.Errorf("ReadLine after the password gave %q, %v, want x", a.text, a.err)
	}
}

// TestPasswordEndsWhenTheTerminalCloses checks that Password gives io.EOF
// when the other side of the terminal closes, and does not wait for ever.
func TestPasswordEndsWhenTheTerminalCloses(t *testing.T) {
	leader, out, s := passwordOnAPTY(t)
	done := make(chan answer, 1)
	go func() {
		pw, err := s.Password("password: ")
		done <- answer{pw, err}
	}()
	if !out.waitFor("password: ", 2*time.Second) {
		t.Fatal("no prompt was drawn")
	}
	if err := leader.Close(); err != nil {
		t.Fatal(err)
	}
	if a := waitAnswer(t, done); !errors.Is(a.err, io.EOF) {
		t.Errorf("Password gave %q, %v on a closed terminal, want io.EOF", a.text, a.err)
	}
}

// TestCtrlCAtAPasswordInterruptsIt checks that Ctrl-C at a password gives
// ErrInterrupted, as in ReadLine, with the terminal put back, and that the
// next read is not changed by it (D168). A signal ended the program there,
// and left the terminal with no echo.
func TestCtrlCAtAPasswordInterruptsIt(t *testing.T) {
	leader, out, s := passwordOnAPTY(t)
	dev, ok := s.env.keys.ctrl.(*tty)
	if !ok {
		t.Fatal("the Prompt did not open the terminal")
	}
	mode := func() unix.Termios {
		t.Helper()
		m, err := unix.IoctlGetTermios(dev.fd, termiosGet)
		if err != nil {
			t.Fatal(err)
		}
		return *m
	}
	before := mode()
	for _, tc := range []struct {
		name, keys, want string
		err              error
	}{
		{"on an empty line", "\x03", "", ErrInterrupted},
		{"after some text", "sec\x03", "", ErrInterrupted},
		{"a password after it", "secret\r", "secret", nil},
		// The driver still edits the line.
		{"Backspace and Ctrl-U", "bad\x15secretx\x7f\r", "secret", nil},
		{"Ctrl-D on an empty line", "\x04", "", io.EOF},
	} {
		n := len(out.String())
		done := make(chan answer, 1)
		go func() {
			pw, err := s.Password("password: ")
			done <- answer{pw, err}
		}()
		if !waitForMore(out, n, 2*time.Second) {
			t.Fatalf("%s: no prompt was drawn", tc.name)
		}
		// The prompt goes out before the echo is turned off.
		for end := time.Now().Add(2 * time.Second); mode().Lflag&unix.ECHO != 0; time.Sleep(time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("%s: the echo was not turned off", tc.name)
			}
		}
		if mode().Lflag&unix.ICANON == 0 {
			t.Errorf("%s: canonical mode is off, so a terminal shows no lock", tc.name)
		}
		if _, err := leader.WriteString(tc.keys); err != nil {
			t.Fatal(err)
		}
		if a := waitAnswer(t, done); a.text != tc.want || !errors.Is(a.err, tc.err) {
			t.Errorf("%s: Password gave %q, %v, want %q, %v", tc.name, a.text, a.err, tc.want, tc.err)
		}
		if after := mode(); after.Lflag != before.Lflag || after.Iflag != before.Iflag || after.Cc != before.Cc {
			t.Errorf("%s: Password left the terminal changed", tc.name)
		}
	}
	if strings.Contains(out.String(), "sec") {
		t.Errorf("a password is on the screen: %q", out.String())
	}
}
