//go:build windows

package capture

import (
	"context"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/xo/rline/internal/pin"
)

// These tests make a console of their own with AllocConsole, and free the
// console of the process first, so the output of the test binary must go to
// a file or over SSH, not to a console that a person reads. The Windows 11
// machine that has run them has no Go, so the binary is built on Linux:
//
//	GOOS=windows go test -c -o capture.test.exe ./internal/capture
//	capture.test.exe '-test.run=^TestRecordScreens$' '-test.v' -update -demo example.exe > out.txt 2>&1
//
// In pwsh 7, a flag that holds a dot must be in quotes. The section "Recording on Windows" in docs/PLATFORMS.md has every command.

// The programs that the tests record. Both are built on Linux: the C demo
// with CC=x86_64-w64-mingw32-gcc tools/build-demo.sh, and rline's example
// with GOOS=windows go build -o .build/isocline.exe ./_examples/isocline.
var (
	demoExe    = flag.String("demo", filepath.Join("..", "..", ".build", "example.exe"), "the C demo, built for Windows")
	exampleExe = flag.String("example", filepath.Join("..", "..", ".build", "isocline.exe"), "rline's example of the C demo, built for Windows")
)

// TestRecordScreens records every session from the C demo and compares it
// with its golden file. With -update it writes the golden files instead.
func TestRecordScreens(t *testing.T) {
	if _, err := os.Stat(*demoExe); err != nil {
		t.Skipf("SKIPPED, NOT CHECKED: the sessions of the C demo were not recorded, "+
			"because there is no demo at %s: build it with "+
			"CC=x86_64-w64-mingw32-gcc tools/build-demo.sh, and pass -demo", *demoExe)
	}
	if *update {
		if err := pin.Check(*demoExe); err != nil {
			t.Fatal(err)
		}
	}
	for _, session := range Sessions {
		if !session.RecordedOn(runtime.GOOS) {
			continue
		}
		t.Run(session.Name, func(t *testing.T) {
			r, err := RecordScreens(context.Background(), *demoExe, session)
			if err != nil {
				t.Fatalf("recording: %v\nas far as it reached:\n%s", err, encodeOf(r))
			}
			golden := filepath.Join(goldenDir(), session.Name+".txt")
			got := r.Encode()
			if *update {
				if err := os.MkdirAll(goldenDir(), 0o755); err != nil {
					t.Fatalf("making %s: %v", goldenDir(), err)
				}
				if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
					t.Fatalf("writing %s: %v", golden, err)
				}
				t.Logf("wrote %s: %d steps", golden, len(r.Steps))
				return
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatalf("reading %s: %v\n%s", golden, err, howToRecord())
			}
			if got == string(want) {
				return
			}
			line, gotLine, wantLine := firstDiff(got, string(want))
			t.Errorf("recording does not match %s\nfirst difference on line %d\n got: %s\nwant: %s",
				golden, line, gotLine, wantLine)
		})
	}
}

// TestRecordScreensIsStable records every session from the C demo twice and
// checks that both runs agree. The maintainer chose screens over bytes on
// Windows because the bytes change with timing (D135), so this is the test of
// that choice: a screen that changes between runs cannot have a golden file
// either.
func TestRecordScreensIsStable(t *testing.T) {
	if _, err := os.Stat(*demoExe); err != nil {
		t.Skipf("SKIPPED, NOT CHECKED: the C demo was not recorded twice, because "+
			"there is no demo at %s", *demoExe)
	}
	for _, session := range Sessions {
		if !session.RecordedOn(runtime.GOOS) {
			continue
		}
		t.Run(session.Name, func(t *testing.T) {
			first, err := RecordScreens(context.Background(), *demoExe, session)
			if err != nil {
				t.Fatalf("first recording: %v", err)
			}
			second, err := RecordScreens(context.Background(), *demoExe, session)
			if err != nil {
				t.Fatalf("second recording: %v", err)
			}
			if first.Encode() == second.Encode() {
				return
			}
			line, a, b := firstDiff(first.Encode(), second.Encode())
			t.Errorf("two recordings of %s differ on line %d\nfirst:  %s\nsecond: %s",
				session.Name, line, a, b)
		})
	}
}

// TestExampleMatchesTheC records every session from rline's example of the
// C demo, and compares the screen after each step with the screen of the C
// demo in the golden file. A step listed in exampleDepartures must differ,
// and every other step must be the same.
func TestExampleMatchesTheC(t *testing.T) {
	if _, err := os.Stat(*exampleExe); err != nil {
		t.Skipf("SKIPPED, NOT CHECKED: rline's example was not compared with the C, "+
			"because there is no example at %s: build it with "+
			"GOOS=windows go build -o .build/isocline.exe ./_examples/isocline, and pass -example", *exampleExe)
	}
	departs := departuresBySession(runtime.GOOS)
	for _, session := range Sessions {
		if !session.RecordedOn(runtime.GOOS) {
			continue
		}
		t.Run(session.Name, func(t *testing.T) {
			golden := filepath.Join(goldenDir(), session.Name+".txt")
			text, err := os.ReadFile(golden)
			if err != nil {
				t.Fatalf("reading %s: %v\n%s", golden, err, howToRecord())
			}
			want, err := ParseScreens(string(text))
			if err != nil {
				t.Fatal(err)
			}
			got, err := RecordScreens(context.Background(), *exampleExe, session)
			if err != nil {
				t.Fatalf("recording rline's example: %v\nas far as it reached:\n%s", err, encodeOf(got))
			}
			compareWithTheC(t, got, want, departs[session.Name])
		})
	}
}

// encodeOf returns the text of a recording that may be nil, for a message.
func encodeOf(r *Screens) string {
	if r == nil {
		return "<nothing>"
	}
	return r.Encode()
}

// TestRecordScreensNoSteps checks that a session with no input is refused
// before a console is made.
func TestRecordScreensNoSteps(t *testing.T) {
	_, err := RecordScreens(context.Background(), "unused", Session{Name: "empty"})
	if !errors.Is(err, ErrNoSteps) {
		t.Errorf("RecordScreens with no steps returned %v, want %v", err, ErrNoSteps)
	}
}

// TestRecordScreensTypesIntoCmd checks the recorder without either demo, on
// cmd.exe, which every Windows has. It checks the size of the screen, that
// typed keys reach the program, that the screen after a step shows the
// answer, and that the recording stops when the program ends.
func TestRecordScreensTypesIntoCmd(t *testing.T) {
	cmd := filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe")
	r, err := RecordScreens(context.Background(), cmd, Session{
		Name: "cmd",
		Cols: 50,
		Rows: 8,
		// /d skips AutoRun, and /k keeps cmd reading after it sets the
		// prompt to ">".
		Args: []string{"/d", "/k", "prompt $G"},
		Steps: []Step{
			{Send: "echo hello" + KeyEnter, Answer: 5 * time.Second},
			{Send: "exit" + KeyEnter},
			{Send: "never typed"},
		},
	})
	if err != nil {
		t.Fatalf("recording: %v\nas far as it reached:\n%s", err, encodeOf(r))
	}
	if r.Cols != 50 || r.Rows != 8 {
		t.Errorf("the recording is %dx%d, want 50x8", r.Cols, r.Rows)
	}
	if len(r.Steps) != 3 {
		t.Fatalf("the recording has %d steps, want 3: the start, echo and exit. "+
			"The third step of the session comes after cmd ended.\n%s", len(r.Steps), r.Encode())
	}
	for i, step := range r.Steps {
		if len(step.Screen.Text) != 8 || len(step.Screen.Colors) != 8 {
			t.Errorf("step %d has %d rows of text and %d of colors, want 8",
				i, len(step.Screen.Text), len(step.Screen.Colors))
		}
	}
	echo := strings.Join(r.Steps[1].Screen.Text, "\n")
	if !strings.Contains(echo, ">echo hello\nhello\n") {
		t.Errorf("after echo hello the screen shows\n%s\nwant the command and its answer", echo)
	}
}

// TestRecordScreensResizesTheConsole checks the change of size of a console
// on cmd.exe (backlog item 144). The console goes from 50x8 to 30x6, which
// shrinks the window before the screen, and then to 50 columns, which grows
// the screen before the window. The recording keeps the size of each step
// that changed it, and each screen has the rows of the size at that step. A
// line of 40 characters that cmd writes after the first change wraps after
// 30 columns.
func TestRecordScreensResizesTheConsole(t *testing.T) {
	cmd := filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe")
	long := strings.Repeat("x", 40)
	r, err := RecordScreens(context.Background(), cmd, Session{
		Name: "cmd-resize",
		Cols: 50,
		Rows: 8,
		Args: []string{"/d", "/k", "prompt $G"},
		Steps: []Step{
			{Cols: 30, Rows: 6},
			{Send: "echo " + long + KeyEnter, Answer: 5 * time.Second},
			{Cols: 50},
			{Send: "exit" + KeyEnter},
		},
	})
	if err != nil {
		t.Fatalf("recording: %v\nas far as it reached:\n%s", err, encodeOf(r))
	}
	if len(r.Steps) != 5 {
		t.Fatalf("the recording has %d steps, want 5: the start and four steps\n%s", len(r.Steps), r.Encode())
	}
	for i, want := range []struct{ cols, rows, shown int }{
		{0, 0, 8}, {30, 6, 6}, {0, 0, 6}, {50, 6, 6},
	} {
		step := r.Steps[i]
		if step.Cols != want.cols || step.Rows != want.rows {
			t.Errorf("step %d changed the size to %dx%d, want %dx%d", i, step.Cols, step.Rows, want.cols, want.rows)
		}
		if len(step.Screen.Text) != want.shown || len(step.Screen.Colors) != want.shown {
			t.Errorf("step %d has %d rows of text and %d of colors, want %d",
				i, len(step.Screen.Text), len(step.Screen.Colors), want.shown)
		}
	}
	for _, row := range r.Steps[2].Screen.Text {
		if n := len([]rune(row)); n > 30 {
			t.Errorf("after the change to 30 columns, the row %q has %d columns", row, n)
		}
	}
	echo := strings.Join(r.Steps[2].Screen.Text, "\n")
	if !strings.Contains(echo, "\n"+long[:30]+"\n"+long[30:]+"\n") {
		t.Errorf("after echo at 30 columns the screen shows\n%s\nwant the answer of 40 characters wrapped after 30", echo)
	}
}
