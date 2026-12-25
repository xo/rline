//go:build linux || darwin

package capture

import (
	"context"
	"errors"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/xo/rline/internal/pin"
)

// demoPath is where tools/build-demo.sh puts the compiled isocline demo.
const demoPath = "../../.build/example"

// exampleBin is rline's example of the C demo, built for this system. When
// it is empty, the test builds the example with go. A machine with no Go,
// such as the macOS VM, gets a binary built on Linux with
// GOOS=darwin go build -o .build/isocline ./_examples/isocline.
var exampleBin = flag.String("example", "", "rline's example of the C demo, built for this system")

// TestRecord records every session and compares it against its golden file.
func TestRecord(t *testing.T) {
	if _, err := os.Stat(demoPath); err != nil {
		t.Skipf("no demo at %s: run tools/build-demo.sh", demoPath)
	}
	if *update {
		if err := pin.Check(demoPath); err != nil {
			t.Fatal(err)
		}
	}
	for _, session := range Sessions {
		if !session.RecordedOn(runtime.GOOS) {
			continue
		}
		t.Run(session.Name, func(t *testing.T) {
			tr, err := Record(context.Background(), demoPath, session)
			if err != nil {
				t.Fatalf("recording: %v", err)
			}
			if len(tr.Bytes()) == 0 {
				t.Fatal("the program wrote nothing")
			}
			golden := filepath.Join(goldenDir(), session.Name+".txt")
			got := tr.Encode()
			if *update {
				if err := os.MkdirAll(goldenDir(), 0o755); err != nil {
					t.Fatalf("making %s: %v", goldenDir(), err)
				}
				if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
					t.Fatalf("writing %s: %v", golden, err)
				}
				t.Logf("wrote %s: %d exchanges, %d bytes", golden, len(tr.Exchanges), len(tr.Bytes()))
				return
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatalf("reading %s: %v\nThis system has no recording for this session. Record one with\n  go test ./internal/capture -update\nafter building the demo with tools/build-demo.sh.", golden, err)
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

// TestRecordIsStable records every session twice and checks that both runs
// agree. A recording that changes between runs cannot prove anything about
// the port, and a golden file made from one is worse than none.
//
// This used to record only the first session, which is why it did not catch
// the one session that was not stable: completion-menu sends Escape, and the
// demo waits as long to decide what that means as the harness waits for the
// program to go quiet. Recording all of them costs one more pass of about
// twelve seconds and would have caught it at once.
func TestRecordIsStable(t *testing.T) {
	if _, err := os.Stat(demoPath); err != nil {
		t.Skipf("no demo at %s: run tools/build-demo.sh", demoPath)
	}
	for _, session := range Sessions {
		if !session.RecordedOn(runtime.GOOS) {
			continue
		}
		t.Run(session.Name, func(t *testing.T) {
			first, err := Record(context.Background(), demoPath, session)
			if err != nil {
				t.Fatalf("first recording: %v", err)
			}
			second, err := Record(context.Background(), demoPath, session)
			if err != nil {
				t.Fatalf("second recording: %v", err)
			}
			if first.Encode() == second.Encode() {
				return
			}
			line, a, b := firstDiff(first.Encode(), second.Encode())
			t.Errorf("two recordings of %s differ on line %d\nfirst:  %s\nsecond: %s\n"+
				"A session that records differently twice cannot have a golden file. "+
				"Look for a wait in the session that is as long as something the demo waits for.",
				session.Name, line, a, b)
		})
	}
}

func TestRecordNoSteps(t *testing.T) {
	t.Parallel()
	_, err := Record(context.Background(), demoPath, Session{Name: "empty"})
	if !errors.Is(err, ErrNoSteps) {
		t.Errorf("Record with no steps returned %v, want %v", err, ErrNoSteps)
	}
}

// TestRecordWaitsForTheAnswer checks that a step with Answer waits for the
// program to start answering, longer than the quiet period of the step. The
// shell answers the first line one second after it reads it, and the quiet
// period is a tenth of that, so the answer belongs to the first step only if
// the step waited for it.
func TestRecordWaitsForTheAnswer(t *testing.T) {
	t.Parallel()
	tr, err := Record(context.Background(), "/bin/sh", Session{
		Name: "answer",
		Args: []string{"-c", "stty -echo; echo ready; read x; sleep 1; echo late; read y; echo done"},
		Steps: []Step{
			{Send: "a" + KeyEnter, Wait: 100 * time.Millisecond, Answer: 5 * time.Second},
			{Send: "b" + KeyEnter, Wait: 100 * time.Millisecond, Answer: 5 * time.Second},
		},
	})
	if err != nil {
		t.Fatalf("recording: %v", err)
	}
	if len(tr.Exchanges) < 2 || !strings.Contains(string(tr.Exchanges[1].Recv), "late") {
		t.Errorf("the first step did not wait for its answer, %q.\nExchanges: %q", "late", tr.Exchanges)
	}
}

// TestRecordWaitsOutAQuery checks that the startup of a recording goes on
// past a question to the terminal that nobody answers. The shell asks for a
// color of the palette, as the C demo does on macOS, and writes ready one
// second later. The quiet period is a tenth of that, so ready belongs to the
// startup only if the startup waited for it. Before this, the first step of
// every session on macOS went to a demo that was still waiting for its
// answer, and the demo lost it.
func TestRecordWaitsOutAQuery(t *testing.T) {
	t.Parallel()
	tr, err := Record(context.Background(), "/bin/sh", Session{
		Name:  "query",
		Args:  []string{"-c", `printf '\033]4;0;?\033\\'; sleep 1; stty -echo; echo ready; read x; echo "got $x"`},
		Quiet: 100 * time.Millisecond,
		Steps: []Step{
			{Send: "a" + KeyEnter, Answer: 5 * time.Second},
		},
	})
	if err != nil {
		t.Fatalf("recording: %v", err)
	}
	if len(tr.Exchanges) < 2 || !strings.Contains(string(tr.Exchanges[0].Recv), "ready") ||
		!strings.Contains(string(tr.Exchanges[1].Recv), "got a") {
		t.Errorf("the startup did not wait past the question, so %q is not in it, or %q is not in the step after it.\nExchanges: %q",
			"ready", "got a", tr.Exchanges)
	}
}

// TestRecordGivesUpOnAQuery checks that a program which asks the terminal a
// question and then writes nothing still gets its steps. The startup waits
// as long as Start for the program to write again, and then sends the
// first step.
func TestRecordGivesUpOnAQuery(t *testing.T) {
	t.Parallel()
	tr, err := Record(context.Background(), "/bin/sh", Session{
		Name:  "silent",
		Args:  []string{"-c", `stty -echo; printf '\033]4;0;?\033\\'; read x; echo "got $x"`},
		Quiet: 100 * time.Millisecond,
		Start: 500 * time.Millisecond,
		Limit: 3 * time.Second,
		Steps: []Step{
			{Send: "a" + KeyEnter, Answer: 2 * time.Second},
		},
	})
	if err != nil {
		t.Fatalf("recording: %v", err)
	}
	if len(tr.Exchanges) < 2 || !strings.Contains(string(tr.Exchanges[1].Recv), "got a") {
		t.Errorf("the first step was not sent after the question, so %q is not in its answer.\nExchanges: %q",
			"got a", tr.Exchanges)
	}
}

// TestEndsInQuery checks which endings of the output count as a question to
// the terminal.
func TestEndsInQuery(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		b    string
		want bool
	}{
		{"\x1b]4;0;?\x1b\\", true},
		{"text\x1b]11;?\a", true},
		{"\x1b[6n", true},
		{"", false},
		{"banner\r\n", false},
		{"\x1b]4;0;?\x1b\\banner", false},
		{"\x1b]4;0;rgb:00/00/00\x1b\\", false},
		{"\x1b]0;title?\x1b\\", false},
		{"\x1b]4;0;?", false},
		{"\x1b]0;title\atext;?\x1b\\", false},
		{"\x1b]0;title\x1b\\text;?\x1b\\", false},
	} {
		if got := endsInQuery([]byte(tc.b)); got != tc.want {
			t.Errorf("endsInQuery(%q) = %v, want %v", tc.b, got, tc.want)
		}
	}
}

// TestExampleFollowsTheCOnAResize records each session that resizes the
// terminal from rline's example of the C demo, and compares the screen after
// each step with the screen of the C demo in the golden file. Both are read
// on a terminal that reflows its rows, which is what the resize of both
// assumes. A step listed in exampleDepartures must differ, and every other
// step must be the same. On macOS the C ends a full row with a return
// symbol, and rline ends it with a left arrow (D114), so the test reads each
// return symbol of the C as a left arrow there.
//
// A system that records no session that resizes, as Session.Systems says,
// has nothing to compare, and the test skips there with a message that says
// so. TestGoldenSetIsPresent holds that a system has each recording that
// its sessions name. A table with no session that resizes is a failure on
// every system.
func TestExampleFollowsTheCOnAResize(t *testing.T) {
	var sessions []Session
	resizes := false
	for _, s := range Sessions {
		if !s.Resizes() {
			continue
		}
		resizes = true
		if s.RecordedOn(runtime.GOOS) {
			sessions = append(sessions, s)
		}
	}
	if !resizes {
		t.Fatal("no session resizes the terminal, so a resize of rline's example is compared with nothing")
	}
	if len(sessions) == 0 {
		t.Skipf("SKIPPED, NOT CHECKED: a resize of rline's example was not compared with the C, "+
			"because %s records no session that resizes the terminal", runtime.GOOS)
	}
	bin := *exampleBin
	if bin == "" {
		if testing.Short() {
			t.Skip("SKIPPED, NOT CHECKED: a resize of rline's example was not compared with the C, " +
				"because -short skips the build of the example. Pass -example to use a built one")
		}
		bin = filepath.Join(t.TempDir(), "isocline")
		build := exec.Command("go", "build", "-o", bin, "../../_examples/isocline")
		if out, err := build.CombinedOutput(); err != nil {
			t.Fatalf("building rline's example: %v\n%s", err, out)
		}
		// The first start of a new program is slow on macOS, as buildExample
		// in rline_test.go says, so it is not the one that is recorded. The
		// input is empty, and the example leaves at its end.
		first := exec.Command(bin)
		first.Dir = t.TempDir()
		if out, err := first.CombinedOutput(); err != nil {
			t.Fatalf("running rline's example for the first time: %v\n%s", err, out)
		}
	}
	departs := departuresBySession(runtime.GOOS)
	for _, session := range sessions {
		t.Run(session.Name, func(t *testing.T) {
			golden := filepath.Join(goldenDir(), session.Name+".txt")
			text, err := os.ReadFile(golden)
			if err != nil {
				t.Fatalf("reading %s: %v\n%s", golden, err, howToRecord())
			}
			want, err := ParseTranscript(string(text))
			if err != nil {
				t.Fatal(err)
			}
			got, err := Record(context.Background(), bin, session)
			if err != nil {
				t.Fatalf("recording rline's example: %v", err)
			}
			// The C on macOS ends a full row with a return symbol, and
			// rline ends it with a left arrow on every system (D114).
			gotScreens, wantScreens := screensOf(got), withTheMarkOfRline(screensOf(want), runtime.GOOS)
			compareWithTheC(t, gotScreens, wantScreens, departs[session.Name])
			// rline draws at once what the C draws at the next key, so the
			// screen after a change of size is the screen of the C after
			// the step that follows it. Step i of the recording is step i-1
			// of the session.
			for i, step := range session.Steps {
				if !step.resizes() || i+2 >= len(wantScreens.Steps) || i+1 >= len(gotScreens.Steps) {
					continue
				}
				if diff := gotScreens.Steps[i+1].Screen.Diff(wantScreens.Steps[i+2].Screen); diff != "" {
					t.Errorf("after the change of size at step %d, rline does not show what the C shows "+
						"after the next key: %s\nrline's example shows:\n%s\nthe C demo shows:\n%s",
						i+1, diff, screenAt(gotScreens, i+1), screenAt(wantScreens, i+2))
				}
			}
		})
	}
}

// TestTheResizeOfTheCIsReadTheSameOnMacOS reads the recordings of resize
// from Linux and from macOS as screens, and checks that they are the same
// after the return symbols of macOS are read as left arrows (D114). It
// holds the reading that TestExampleFollowsTheCOnAResize uses on macOS with
// what the C drew there, on every system that can build this file. The C
// demo draws the same screens on both systems in this session, so any other
// difference is a fault of the reading or of a recording.
func TestTheResizeOfTheCIsReadTheSameOnMacOS(t *testing.T) {
	t.Parallel()
	read := func(goos string) *Screens {
		path := filepath.Join("testdata", goos, "resize.txt")
		text, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("reading %s: %v", path, err)
		}
		tr, err := ParseTranscript(string(text))
		if err != nil {
			t.Fatalf("parsing %s: %v", path, err)
		}
		return screensOf(tr)
	}
	compareWithTheC(t, read("linux"), withTheMarkOfRline(read("darwin"), "darwin"), nil)
}

// screensOf reads a recording of bytes on a terminal that reflows its rows,
// and returns the screen after each step. A step that changed the size of
// the terminal changes it before the bytes of the step are read.
func screensOf(tr *Transcript) *Screens {
	r := &Screens{Session: tr.Session, About: tr.About, Cols: tr.Cols, Rows: tr.Rows}
	term := NewTerminal(tr.Cols, tr.Rows)
	for _, e := range tr.Exchanges {
		if e.Cols != 0 || e.Rows != 0 {
			term.Resize(e.Cols, e.Rows)
		}
		_, _ = term.Write(e.Recv)
		r.Steps = append(r.Steps, ScreenStep{Cols: e.Cols, Rows: e.Rows, Send: e.Send, Screen: term.Screen()})
	}
	return r
}
