// Package capture records terminal sessions from a program that runs under a
// pseudo-terminal. A pseudo-terminal is a pair of file descriptors that acts
// as a terminal for another program.
//
// A recording is a Transcript, which pairs each chunk of input with everything
// the program wrote in answer. Transcripts are stored as golden files. A
// golden file holds the expected output of a test. The C implementation of
// isocline produces the first transcripts, and the Go port must reproduce them
// byte for byte.
//
// Linux and macOS record the bytes of a session with Record. Windows records
// the screen of a console after each step with RecordScreens, because the
// bytes that a Windows console passes on change with timing (D135). On every
// other platform both return ErrUnsupported.
package capture

import (
	"slices"
	"time"
)

// Error is an error.
//
// These are constants rather than variables so that nothing can reassign
// one, as in the rline package itself, and the text of each is its own name
// with the Err prefix taken off. Context belongs in the wrapping where the
// error is returned.
type Error string

// Error satisfies the error interface.
func (err Error) Error() string {
	return string(err)
}

// Error values.
const (
	// ErrNoSteps is returned when a session carries no input.
	ErrNoSteps Error = "no steps"

	// ErrBadRecording is returned for a recording of screens that
	// ParseScreens cannot read.
	ErrBadRecording Error = "bad recording"

	// ErrUnknownKey is returned when the bytes of a step hold a sequence
	// that RecordScreens cannot type as a key.
	ErrUnknownKey Error = "unknown key"

	// ErrUnsupported is returned by Record or RecordScreens on a platform
	// that cannot record that way.
	ErrUnsupported Error = "unsupported"
)

// Key sequences that a terminal sends. These name the bytes that the sessions
// send, so that a session reads as a description of what a person types.
const (
	KeyEnter     = "\r"
	KeyTab       = "\t"
	KeyShiftTab  = "\x1b[Z"
	KeyEscape    = "\x1b"
	KeyBackspace = "\x7f"
	KeyUp        = "\x1b[A"
	KeyDown      = "\x1b[B"
	KeyRight     = "\x1b[C"
	KeyLeft      = "\x1b[D"
	KeyHome      = "\x1b[H"
	KeyEnd       = "\x1b[F"
	KeyF1        = "\x1bOP"

	CtrlA = "\x01" // start of line
	CtrlD = "\x04" // end of input
	CtrlE = "\x05" // end of line
	CtrlJ = "\n"   // insert a line break
	CtrlK = "\x0b" // delete to end of line
	CtrlR = "\x12" // search the history
	CtrlU = "\x15" // delete to start of line
	CtrlW = "\x17" // delete the word before the cursor
)

// Default limits, used when a Session leaves them at zero.
const (
	DefaultQuiet = 200 * time.Millisecond
	DefaultLimit = 10 * time.Second

	// DefaultStart is the longest to wait for a program to write its first
	// byte. It is far longer than DefaultQuiet, because starting is slower
	// than answering: a program built moments earlier has to be loaded and
	// linked before it says anything.
	DefaultStart = 5 * time.Second
	DefaultTerm  = "xterm-256color"
	DefaultCols  = 80
	DefaultRows  = 24
)

// Session describes one terminal session to record.
type Session struct {
	// Name identifies the session and names its golden file.
	Name string

	// About says what the session exercises. It is written into the
	// transcript, so that a reader knows why the recording exists.
	About string

	// Terminal settings. These stay fixed so that the output does not change
	// between runs.
	Term string
	Cols int
	Rows int

	// Dir is the directory the program runs in, and the home directory it
	// is given. Empty means a fresh temporary one, which is what every
	// recorded session uses so that a history file from an earlier run
	// cannot change the output.
	//
	// A test that needs two runs to see each other's files sets it to the
	// same directory for both.
	Dir string

	// Args are the arguments the program is started with.
	Args []string

	// Steps are the input chunks, sent in order. Record always collects the
	// output of the program before the first step, so a session does not need
	// an empty step to wait for a banner.
	Steps []Step

	// Quiet is how long the program must write nothing before the next step.
	// Limit is the longest a recording can run.
	Quiet time.Duration
	Limit time.Duration

	// Systems are the values of runtime.GOOS that hold a recording of the
	// session. Empty means every system that records. A new session names
	// the systems that recorded it, until a person records it on the others.
	Systems []string

	// Start is the longest to wait for the program's first byte, before the
	// quiet rule takes over.
	//
	// Reading until a program goes quiet cannot tell one that has finished
	// writing from one that has not started, and a program built moments
	// earlier is usually still starting when the quiet period runs out. The
	// recording would then be taken to have begun, and the first input sent
	// into a terminal nobody is reading: the terminal echoes it, and the
	// program discards it when it turns raw mode on. Waiting for the first
	// byte closes that.
	Start time.Duration
}

// Step is one chunk of input, and the quiet period that follows it.
type Step struct {
	// Cols and Rows change the size of the terminal before Send is written,
	// when either is not zero. A zero one keeps the size that it had. The
	// system tells the program when the size changes, as it does when a
	// person resizes the window of a terminal: with SIGWINCH under a
	// pseudo-terminal, and with a WINDOW_BUFFER_SIZE_EVENT on a Windows
	// console.
	Cols int
	Rows int

	// Send holds the bytes to write to the terminal.
	Send string

	// Wait overrides the quiet period of the session for this step.
	Wait time.Duration

	// Answer is the longest to wait for the first byte that the program
	// writes after this step, before the quiet period takes over. Zero
	// means the quiet period.
	//
	// The quiet period alone cannot tell a program that has finished from
	// one that has not started to answer. On a slow machine the next step
	// is then sent too early, and a key that the program reads by time,
	// such as Escape, joins the key after it. A step that the program
	// always answers sets Answer long, so that the next step waits for
	// the answer.
	Answer time.Duration
}

// Transcript is a recorded session.
type Transcript struct {
	// The settings that produced the recording.
	Session string
	About   string
	Term    string
	Cols    int
	Rows    int

	// Exchanges are the input chunks and their answers, in order. The first
	// exchange sends nothing and holds whatever the program wrote at startup.
	Exchanges []Exchange
}

// Exchange is one chunk of input and everything the program wrote in answer.
type Exchange struct {
	// Cols and Rows are the size that the step changed the terminal to, or
	// zero when the step did not change it.
	Cols int
	Rows int

	// Send holds the bytes that went to the program.
	Send []byte

	// Recv holds the bytes that the program wrote before it went quiet.
	Recv []byte
}

// Bytes returns every byte that the program wrote, in order.
func (t *Transcript) Bytes() []byte {
	var out []byte
	for _, e := range t.Exchanges {
		out = append(out, e.Recv...)
	}
	return out
}

// RecordedOn reports whether the system goos holds a recording of the
// session.
func (s Session) RecordedOn(goos string) bool {
	return len(s.Systems) == 0 || slices.Contains(s.Systems, goos)
}

// Resizes reports whether a step of the session changes the size of the
// terminal.
func (s Session) Resizes() bool {
	return slices.ContainsFunc(s.Steps, Step.resizes)
}

// resizes reports whether the step changes the size of the terminal.
func (st Step) resizes() bool {
	return st.Cols != 0 || st.Rows != 0
}

// withDefaults returns a copy of s with every zero limit filled in.
//
// Record calls this on Linux and macOS, and RecordScreens on Windows, so a
// build for any other system has no caller for it. The unused linter is told
// so here rather than moving the method.
//
//nolint:unused // used by Record and RecordScreens on the systems that record
func (s Session) withDefaults() Session {
	if s.Term == "" {
		s.Term = DefaultTerm
	}
	if s.Cols == 0 {
		s.Cols = DefaultCols
	}
	if s.Rows == 0 {
		s.Rows = DefaultRows
	}
	if s.Quiet == 0 {
		s.Quiet = DefaultQuiet
	}
	if s.Limit == 0 {
		s.Limit = DefaultLimit
	}
	if s.Start == 0 {
		s.Start = DefaultStart
	}
	return s
}
