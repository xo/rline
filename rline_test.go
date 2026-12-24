package rline

import (
	"bufio"
	"bytes"
	"context"
	"debug/elf"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode"

	"github.com/xo/rline/internal/capture"

	"github.com/xo/rline/ansi"
)

// --------------------------------------------------------------------------
// api_test.go

// TestReadLineWithoutTerminal checks the path taken when there is nothing to
// edit on, which is what a program reading a script or a pipe gets.
func TestReadLineWithoutTerminal(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	r := &Session{
		canEdit: false,
		plain:   bufio.NewReader(strings.NewReader("first\nsecond\r\nlast")),
	}
	for _, want := range []string{"first", "second", "last"} {
		got, err := r.ReadLine("> ")
		if err != nil {
			t.Fatalf("ReadLine: %v", err)
		}
		if got != want {
			t.Errorf("ReadLine gave %q, want %q", got, want)
		}
	}
	// The reader has run out, so the next read ends it.
	if _, err := r.ReadLine("> "); !errors.Is(err, io.EOF) {
		t.Errorf("ReadLine at the end gave %v, want %v", err, io.EOF)
	}
	if out.Len() != 0 {
		t.Errorf("a reader with no terminal wrote %q", out.String())
	}
}

// TestReadLineAfterClose checks that a closed reader says so rather than
// touching a terminal it has already put back.
func TestReadLineAfterClose(t *testing.T) {
	t.Parallel()
	r := &Session{canEdit: false, plain: bufio.NewReader(strings.NewReader("x\n"))}
	if err := r.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := r.Close(); err != nil {
		t.Errorf("closing twice: %v", err)
	}
	if _, err := r.ReadLine("> "); !errors.Is(err, ErrClosed) {
		t.Errorf("ReadLine after Close gave %v, want %v", err, ErrClosed)
	}
}

// TestOptions checks that each option reaches the setting it names.
func TestOptions(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		opt  Option
		want func(*config) bool
	}{
		{"prompt", WithPrompt("$ ", ""), func(c *config) bool {
			return c.promptMarker == "$ " && c.cpromptMarker == "$ "
		}},
		{"prompt with continuation", WithPrompt("$ ", "| "), func(c *config) bool {
			return c.promptMarker == "$ " && c.cpromptMarker == "| "
		}},
		{"history file", WithHistoryFile("h.txt"), func(c *config) bool {
			return c.historyFile == "h.txt"
		}},
		{"history limit", WithHistoryLimit(12), func(c *config) bool {
			return c.historyLimit == 12
		}},
		{"history off", WithHistory(false), func(c *config) bool { return c.historyLimit == 0 }},
		{"history on", WithHistory(true), func(c *config) bool {
			return c.historyLimit == DefaultHistoryEntries
		}},
		{"no color", WithColor(false), func(c *config) bool { return !c.color }},
		{"color", WithColor(true), func(c *config) bool { return c.color }},
		{"no beep", WithBeep(false), func(c *config) bool { return !c.beep }},
		{"single line", WithMultiline(false), func(c *config) bool { return !c.multiline }},
		{"no brace matching", WithBraceMatching(false), func(c *config) bool { return !c.braceMatching }},
		{"no brace insertion", WithBraceInsertion(false), func(c *config) bool { return !c.opts.AutoPair }},
		{"no hints", WithHints(false), func(c *config) bool { return !c.hints }},
		{"no inline help", WithInlineHelp(false), func(c *config) bool { return !c.inlineHelp }},
		{"no indent", WithMultilineIndent(false), func(c *config) bool { return !c.multilineIndent }},
		{"auto tab", WithAutoTab(true), func(c *config) bool { return c.autoTab }},
		{"hint delay", WithHintDelay(time.Second), func(c *config) bool { return c.hintDelay == time.Second }},
		{"match braces", WithMatchPairs("<>"), func(c *config) bool { return c.opts.MatchPairs == "<>" }},
		{"auto braces", WithAutoPairs("<>"), func(c *config) bool { return c.opts.AutoPairs == "<>" }},
		{"history duplicates", WithHistoryDuplicates(true), func(c *config) bool { return c.historyDuplicates }},
		{"manual history", WithManualHistory(true), func(c *config) bool { return c.manualHistory }},
		{"history file limit", WithHistoryFileLimit(7), func(c *config) bool { return c.historyFileLimit == 7 }},
		{"history file limit below zero", WithHistoryFileLimit(-1), func(c *config) bool { return c.historyFileLimit == 0 }},
		{"history control", WithHistoryControl(HistoryIgnoreBoth), func(c *config) bool {
			return c.historyControl == HistoryIgnoreSpace|HistoryIgnoreDups
		}},
		{"history filter", WithHistoryFilter(func(string, string) bool { return true }), func(c *config) bool {
			return c.historyFilter != nil
		}},
		{"inputrc lines", WithInputrcLines([]string{"set editing-mode vi"}), func(c *config) bool {
			return slices.Equal(c.inputrcLines, []string{"set editing-mode vi"})
		}},
		{"input reader", WithStdin(strings.NewReader("x")), func(c *config) bool {
			return c.stdin != nil
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			c := &config{}
			test.opt.apply(c)
			if !test.want(c) {
				t.Errorf("%s did not reach its setting", test.name)
			}
		})
	}
}

// TestDefaultsMatchTheC checks the settings a Session starts with against what
// isocline starts with, since a caller who passes no options should get what
// the C gives.
func TestDefaultsMatchTheC(t *testing.T) {
	t.Parallel()
	if DefaultPromptMarker != "> " {
		t.Errorf("the prompt marker is %q, want %q", DefaultPromptMarker, "> ")
	}
	if DefaultMatchPairs != "()[]{}" {
		t.Errorf("the matched braces are %q", DefaultMatchPairs)
	}
	if DefaultAutoPairs != `()[]{}""''` {
		t.Errorf("the inserted braces are %q", DefaultAutoPairs)
	}
	if DefaultHintDelay != 400*time.Millisecond {
		t.Errorf("the hint delay is %v, want 400ms", DefaultHintDelay)
	}
	if DefaultMultilineEOL != '\\' {
		t.Errorf("the line continuation is %q", DefaultMultilineEOL)
	}
}

// TestDefaultStylesAreDefined checks that every style the editor draws with is
// defined, so that nothing falls back to no attributes at all.
func TestDefaultStylesAreDefined(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	tm := newTerm(&out, termOptions{Color: true})
	bb := newBBCode(tm)
	for _, s := range defaultStyles {
		bb.styleDef(s[0], s[1])
	}
	for _, name := range []string{
		"rline-prompt", "rline-info", "rline-diminish", "rline-emphasis",
		"rline-hint", "rline-error", "rline-bracematch",
	} {
		if bb.style(name) == (ansi.Attr{}) {
			t.Errorf("the style %q sets nothing", name)
		}
	}
}

// TestWritesToTerminalLooksAtTheWriter checks that a plain file is not taken
// for a terminal, whatever is on the standard input.
//
// This is where colour is decided, so getting it wrong writes escape
// sequences into a redirected file. It was wrong on Windows, where the
// question was answered about the standard input rather than about the
// writer, and that answer is only wrong while a console is on the standard
// input at the same time.
//
// So read the log line before trusting this test on Windows. The go tool
// hands the test binary a null standard input whatever window it was started
// from, so an ordinary run takes the branch where there is no console, and
// there this would have passed against the bug it was written to catch. A
// false there means the run proved nothing, not that nothing was wrong.
// TestConsoleWritesToTerminalOnAConsole in console_windows_test.go is the
// same check where it can fail, with the recipe for running it. On Unix this
// one is a real check, because isTerminal there answers about the descriptor it
// is given.
func TestWritesToTerminalLooksAtTheWriter(t *testing.T) {
	t.Parallel()
	f, err := os.CreateTemp(t.TempDir(), "out")
	if err != nil {
		t.Fatalf("making a file: %v", err)
	}
	defer f.Close()
	t.Logf("the standard input is a terminal: %v", isTerminal(int(os.Stdin.Fd())))
	if writesToTerminal(f) {
		t.Errorf("a plain file is taken for a terminal, so colour would be written into it")
	}
	// A writer that is not a file is the caller's own, and is left alone.
	if !writesToTerminal(&bytes.Buffer{}) {
		t.Error("a writer that is not a file is not taken for a terminal")
	}
}

// --------------------------------------------------------------------------
// example_test.go

// TestExampleRunsUnderATerminal drives the example program through a
// pseudo-terminal and checks that it prompts, echoes what is typed, and
// leaves when told to.
//
// This is the only test that runs the package as a program rather than
// checking one part of it against a recording, so it is the first thing that
// would notice the pieces failing to fit together.
func TestExampleRunsUnderATerminal(t *testing.T) {
	if testing.Short() {
		t.Skip("building the example takes a moment")
	}
	bin := exampleBinary(t)
	build := exec.Command("go", "build", "-o", bin, "./_examples/sql")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building the example: %v\n%s", err, out)
	}
	if _, err := os.Stat(bin); err != nil {
		t.Fatalf("the example was not built: %v", err)
	}

	tr, err := capture.Record(context.Background(), bin, capture.Session{
		Name:  "example",
		About: "type a line, see it echoed, then leave",
		Steps: []capture.Step{
			{Send: "select 1;" + capture.KeyEnter},
			{Send: "exit" + capture.KeyEnter, Wait: 500 * time.Millisecond},
		},
	})
	if err != nil {
		t.Skipf("cannot record on this system: %v", err)
	}
	got := string(tr.Bytes())
	plain := stripEscapes(got)

	// The text is checked with the escape sequences taken out, because the
	// markup puts them in the middle of it: the banner really reads
	// "\e[1mrline\e[22m example", so searching the raw bytes for the words
	// next to each other would fail on correct output.
	for _, want := range []string{
		"rline SQL example.", // the banner, markup applied
		"sql> ",              // the prompt marker
		"select 1;",          // what was typed, drawn back as it was typed
		"ran 1 line(s)",      // the statement, echoed plainly
	} {
		if !strings.Contains(plain, want) {
			t.Errorf("the session never showed %q.\nWhat it wrote:\n%s",
				want, capture.Escape([]byte(got)))
		}
	}
	// The markup itself must not reach the terminal.
	for _, unwanted := range []string{"[b]", "[/b]", "[rline-emphasis]"} {
		if strings.Contains(got, unwanted) {
			t.Errorf("the markup %q reached the terminal", unwanted)
		}
	}
	// The banner is drawn bold, so the attributes must reach it.
	if !strings.Contains(got, "\x1b[1m") {
		t.Error("the banner was not drawn bold")
	}
}

// TestStaticBuildReadsAsTheNormalBuild builds the bash example three ways,
// as usql issue 546 builds usql: as go build makes it, statically with cgo
// off, and statically with cgo on through the external linker. It holds
// that each binary is static when it is meant to be, and that each one
// reads as the normal build reads:
//
//   - under a pseudo-terminal it draws the banner in bold, so isTerminal
//     answered yes for the output, it edits the line, so the terminal
//     settings were read from the input, and Ctrl-D on an empty line ends
//     it;
//   - with pipes it writes the banner plain, so isTerminal answered no, it
//     reads the bytes as they are, and when the input ends it ends, without
//     spinning while it waits.
//
// The report in issue 546 is that a static build stops blocking and spins on
// empty reads. A reader that spins while the pipe is held open for a second
// uses about a second of the processor, and this allows a quarter of one.
func TestStaticBuildReadsAsTheNormalBuild(t *testing.T) {
	if testing.Short() {
		t.Skip("the static builds of usql issue 546 were not checked, because -short was given")
	}
	if runtime.GOOS != "linux" {
		t.Skipf("the static builds of usql issue 546 were not checked: they are built on linux only, "+
			"and this is %s", runtime.GOOS)
	}
	t.Parallel()
	for _, tc := range []struct {
		name   string
		env    []string
		flags  []string
		static bool
	}{
		{"normal", nil, nil, false},
		{"static without cgo", []string{"CGO_ENABLED=0"}, []string{"-ldflags=-extldflags -static"}, true},
		{"static with cgo", []string{"CGO_ENABLED=1"}, []string{"-ldflags=-linkmode external -extldflags -static"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			bin := filepath.Join(t.TempDir(), "bash-example")
			build := exec.Command("go", append(append([]string{"build", "-o", bin}, tc.flags...), "./_examples/bash")...)
			build.Env = append(os.Environ(), tc.env...)
			if out, err := build.CombinedOutput(); err != nil {
				if tc.name == "static with cgo" {
					t.Skipf("the static build with cgo did not link, so it went unchecked. "+
						"It needs a C compiler and a static C library: %v\n%s", err, out)
				}
				t.Fatalf("building the example: %v\n%s", err, out)
			}
			f, err := elf.Open(bin)
			if err != nil {
				t.Fatal(err)
			}
			static := !slices.ContainsFunc(f.Progs, func(p *elf.Prog) bool { return p.Type == elf.PT_INTERP })
			_ = f.Close()
			if tc.static && !static {
				t.Fatalf("the build names a dynamic linker, so it is not static and checks nothing")
			}
			checkPipedExample(t, bin)
			checkExampleOnATerminal(t, bin)
		})
	}
}

// checkPipedExample runs the bash example at bin with a pipe for its input.
// It sends one line that holds a ctrl+b, holds the pipe open for a second,
// and then closes it.
func checkPipedExample(t *testing.T, bin string) {
	t.Helper()
	cmd := exec.Command(bin)
	cmd.Dir = t.TempDir()
	cmd.Env = []string{"HOME=" + cmd.Dir, "TERM=xterm-256color", "PATH=" + os.Getenv("PATH")}
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(in, "ab\x02X\n"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Second)
	if err := in.Close(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("the example ended with %v when its input ended:\n%s", err, out.String())
		}
	case <-time.After(10 * time.Second):
		_ = cmd.Process.Kill()
		err := <-done
		t.Fatalf("the example did not end within ten seconds of the end of its input, and was killed: %v\n%s", err, out.String())
	}
	// Without a terminal the line is read as it came, ctrl+b and all.
	if !strings.Contains(out.String(), "\nab\x02X\n") {
		t.Errorf("from a pipe, the example did not print the line back as it came, so it "+
			"took the input for a terminal:\n%q", out.String())
	}
	if strings.Contains(out.String(), "\x1b[") {
		t.Errorf("to a pipe, the example wrote escape sequences, so isTerminal did not answer no:\n%q", out.String())
	}
	if used := cmd.ProcessState.UserTime() + cmd.ProcessState.SystemTime(); used > time.Second/4 {
		t.Errorf("the example used %v of the processor while it waited for a pipe, which is a spin", used)
	}
}

// checkExampleOnATerminal runs the bash example at bin under a
// pseudo-terminal. It types a line that ctrl+b edits, and then Ctrl-D on the
// empty line.
func checkExampleOnATerminal(t *testing.T, bin string) {
	t.Helper()
	start := time.Now()
	tr, err := capture.Record(context.Background(), bin, capture.Session{
		Name:  "static",
		About: "edit a line, then leave with Ctrl-D",
		Limit: 20 * time.Second,
		Steps: []capture.Step{
			{Send: "ab\x02X\r", Answer: 5 * time.Second},
			{Send: "\x04", Wait: 500 * time.Millisecond},
		},
	})
	if err != nil {
		t.Fatalf("recording the example under a pseudo-terminal: %v", err)
	}
	// ctrl+b moved back over the b, so the X went in before it. That needs
	// the editor, which runs only when isTerminal answers yes.
	if plain := stripEscapes(string(tr.Bytes())); !strings.Contains(plain, "aXb\r\n") {
		t.Errorf("under a terminal, the example did not edit the line, so it did not take the input "+
			"for a terminal:\n%s", capture.Escape(tr.Bytes()))
	}
	if !strings.Contains(string(tr.Bytes()), "\x1b[1mrline") {
		t.Errorf("under a terminal, the banner is not bold, so isTerminal did not answer yes:\n%s",
			capture.Escape(tr.Bytes()))
	}
	if took := time.Since(start); took > 15*time.Second {
		t.Errorf("Ctrl-D did not end the example: the recording took %v", took)
	}
}

// stripEscapes removes the escape sequences from s, leaving the text a person
// would see.
func stripEscapes(s string) string {
	var sb strings.Builder
	for i := 0; i < len(s); {
		if s[i] != 0x1b {
			sb.WriteByte(s[i])
			i++
			continue
		}
		// Step over the sequence. A CSI runs to a byte in the range 0x40 to
		// 0x7e, and anything shorter is skipped one byte at a time.
		i++
		if i < len(s) && s[i] == '[' {
			i++
			for i < len(s) && (s[i] < 0x40 || s[i] > 0x7e) {
				i++
			}
		}
		if i < len(s) {
			i++
		}
	}
	return sb.String()
}

// TestExampleWithPipedInput checks the path taken when the input is a pipe.
//
// There is no keyboard to edit on, so lines are read plainly, but there is
// still an output to write to and the program's own output must appear. It
// went missing once: the reader was built without a terminal at all when the
// keyboard could not be opened, so every print silently did nothing while the
// lines were read correctly.
func TestExampleWithPipedInput(t *testing.T) {
	if testing.Short() {
		t.Skip("building the example takes a moment")
	}
	bin := exampleBinary(t)
	build := exec.Command("go", "build", "-o", bin, "./_examples/sql")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building the example: %v\n%s", err, out)
	}
	cmd := exec.Command(bin)
	// The example keeps its history in the working directory, so it runs in
	// a temporary one. A pipe takes the path with no editing, which saves
	// no history today, but a test that would write into the repository if
	// that changed is a test waiting to make a mess.
	cmd.Dir = t.TempDir()
	cmd.Stdin = strings.NewReader("select 1;\nselect 2;\n")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("running the example: %v\n%s", err, out)
	}
	got := string(out)
	for _, want := range []string{
		"rline SQL example",        // the banner
		"ran 1 line(s): select 1;", // the first statement
		"ran 1 line(s): select 2;", // the second
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the run never showed %q.\nWhat it wrote:\n%s", want, got)
		}
	}
	// Both ends are pipes here, so nothing should be colored and no prompt
	// should be written: there is nobody to prompt, and a prompt would only
	// dirty the output.
	if strings.Contains(got, "\x1b") {
		t.Errorf("an escape sequence reached a pipe:\n%q", got)
	}
	if strings.Contains(got, "sql> ") {
		t.Errorf("a prompt was written to a pipe:\n%q", got)
	}
}

// exampleBinary returns where to build the example for this system.
//
// Windows needs the suffix. "go build -o" writes exactly the name it is given
// and adds nothing, and Windows decides what is runnable by the extension, so
// a name without one is refused however valid the bytes are.
func exampleBinary(t *testing.T) string {
	t.Helper()
	name := "example"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Join(t.TempDir(), name)
}

// TestExampleHighlightsAndSpansLines drives the example through a statement
// written over three lines and checks that the highlighter colored it.
//
// It covers the two things that are hard to see from any single piece of the
// package: input running over more than one line, and attributes changing as
// the line is typed.
func TestExampleHighlightsAndSpansLines(t *testing.T) {
	if testing.Short() {
		t.Skip("building the example takes a moment")
	}
	bin := exampleBinary(t)
	if out, err := exec.Command("go", "build", "-o", bin, "./_examples/sql").CombinedOutput(); err != nil {
		t.Fatalf("building the example: %v\n%s", err, out)
	}
	tr, err := capture.Record(context.Background(), bin, capture.Session{
		Name:  "sql",
		About: "one statement over three reads, then one over three rows",
		Steps: []capture.Step{
			// Three reads, joined by the caller at the semicolon.
			{Send: "select id" + capture.KeyEnter},
			{Send: "  from users -- note" + capture.KeyEnter},
			{Send: "  where name = 'bob';" + capture.KeyEnter},
			// One read holding three rows, joined by Ctrl-J.
			{Send: "select 1" + capture.CtrlJ},
			{Send: "  from dual" + capture.CtrlJ},
			{Send: "  where true;" + capture.KeyEnter},
			{Send: "exit" + capture.KeyEnter, Wait: 400 * time.Millisecond},
		},
	})
	if err != nil {
		t.Skipf("cannot record on this system: %v", err)
	}
	raw := string(tr.Bytes())
	plain := stripEscapes(raw)

	// Both statements reached the program whole, three lines each.
	for _, want := range []string{
		"ran 3 line(s): select id   from users -- note   where name = 'bob';",
		"ran 3 line(s): select 1   from dual   where true;",
	} {
		if !strings.Contains(plain, want) {
			t.Errorf("the run never showed %q.\nWhat it wrote:\n%s", want, plain)
		}
	}
	// The continuation prompt appeared, so the reader knew it was carrying on.
	if !strings.Contains(plain, "...> ") {
		t.Error("the continuation prompt was never drawn")
	}
	// The highlighter colored the keywords. A keyword is drawn inside a color
	// sequence, so the word appears with one in front of it.
	for _, word := range []string{"select", "from", "where"} {
		if !strings.Contains(raw, "m"+word) {
			t.Errorf("the keyword %q was never drawn with a color in front of it", word)
		}
	}
	// A comment and a string are colored differently from a keyword, so the
	// output holds more than one color.
	colors := map[string]bool{}
	for part := range strings.SplitSeq(raw, "\x1b[") {
		if i := strings.IndexByte(part, 'm'); i > 0 {
			colors[part[:i]] = true
		}
	}
	if len(colors) < 4 {
		t.Errorf("only %d distinct attributes were used, want several", len(colors))
	}
}

// TestExamplePromptFollowsTheStatement checks which marker is drawn as a
// statement is built up.
//
// A statement now lives in one buffer across as many rows as it takes, so the
// markers cannot be read as a sequence: every redraw draws every row, the
// first with one marker and the rest with the other. What holds is which
// markers appear at all.
func TestExamplePromptFollowsTheStatement(t *testing.T) {
	if testing.Short() {
		t.Skip("building the example takes a moment")
	}
	bin := exampleBinary(t)
	if out, err := exec.Command("go", "build", "-o", bin, "./_examples/sql").CombinedOutput(); err != nil {
		t.Fatalf("building the example: %v\n%s", err, out)
	}
	for _, test := range []struct {
		name          string
		steps         []capture.Step
		wantCont      bool
		wantStatement string
	}{
		{
			name:     "a statement finished on one row never continues",
			steps:    []capture.Step{{Send: "select 1;" + capture.KeyEnter}},
			wantCont: false, wantStatement: "ran 1 line(s): select 1;",
		},
		{
			name: "an unfinished statement carries on to another row",
			steps: []capture.Step{
				{Send: "select 1" + capture.KeyEnter},
				{Send: "from t;" + capture.KeyEnter},
			},
			wantCont: true, wantStatement: "ran 2 line(s): select 1 from t;",
		},
		{
			name:     "an empty line starts over rather than continuing",
			steps:    []capture.Step{{Send: capture.KeyEnter}, {Send: capture.KeyEnter}},
			wantCont: false,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			tr, err := capture.Record(context.Background(), bin, capture.Session{
				Name:  "prompts",
				About: test.name,
				Steps: append(test.steps, capture.Step{
					Send: `\q` + capture.KeyEnter, Wait: 400 * time.Millisecond,
				}),
			})
			if err != nil {
				t.Skipf("cannot record on this system: %v", err)
			}
			plain := stripEscapes(string(tr.Bytes()))
			if got := strings.Contains(plain, "...> "); got != test.wantCont {
				t.Errorf("the continuation marker appeared: %v, want %v", got, test.wantCont)
			}
			if !strings.Contains(plain, "sql> ") {
				t.Error("the first marker was never drawn")
			}
			if test.wantStatement != "" && !strings.Contains(plain, test.wantStatement) {
				t.Errorf("the run never showed %q.\nWhat it wrote:\n%s", test.wantStatement, plain)
			}
		})
	}
}

// TestExampleQuitsOnALine checks the three ways of leaving, each of which acts
// on the line just typed rather than on the statement being built, so that
// they work part way through an unfinished one.
func TestExampleQuitsOnALine(t *testing.T) {
	if testing.Short() {
		t.Skip("building the example takes a moment")
	}
	bin := exampleBinary(t)
	if out, err := exec.Command("go", "build", "-o", bin, "./_examples/sql").CombinedOutput(); err != nil {
		t.Fatalf("building the example: %v\n%s", err, out)
	}
	for _, test := range []struct {
		name  string
		input string
		want  []string
		gone  []string
	}{
		{
			name:  `\q at a fresh prompt`,
			input: "select 1;\n\\q\nselect 2;\n",
			want:  []string{"ran 1 line(s): select 1;"},
			gone:  []string{"select 2"},
		},
		{
			name:  `\q part way through a statement`,
			input: "select 1\n\\q\nfrom t;\n",
			want:  []string{},
			gone:  []string{"ran "},
		},
		{
			name:  "exit at a fresh prompt",
			input: "select 1;\nexit\nselect 2;\n",
			want:  []string{"ran 1 line(s): select 1;"},
			gone:  []string{"select 2"},
		},
		{
			name:  "exit part way through a statement",
			input: "select 1\nexit\nfrom t;\n",
			want:  []string{},
			gone:  []string{"ran "},
		},
		{
			name:  "quit part way through a statement",
			input: "select 1\nquit\nfrom t;\n",
			want:  []string{},
			gone:  []string{"ran "},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			cmd := exec.Command(bin)
			cmd.Stdin = strings.NewReader(test.input)
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("running the example: %v\n%s", err, out)
			}
			got := string(out)
			for _, want := range test.want {
				if !strings.Contains(got, want) {
					t.Errorf("the run never showed %q.\nWhat it wrote:\n%s", want, got)
				}
			}
			for _, gone := range test.gone {
				if strings.Contains(got, gone) {
					t.Errorf("the run showed %q after leaving.\nWhat it wrote:\n%s", gone, got)
				}
			}
		})
	}
}

// TestExampleUpBringsBackAStatement checks that Up in a statement of several
// rows puts an earlier statement in its place, as previous-history does in
// readline (D46). isocline moved the cursor between the rows instead, and that
// waits until rline has its own commands for it.
func TestExampleUpBringsBackAStatement(t *testing.T) {
	if testing.Short() {
		t.Skip("building the example takes a moment")
	}
	bin := exampleBinary(t)
	if out, err := exec.Command("go", "build", "-o", bin, "./_examples/sql").CombinedOutput(); err != nil {
		t.Fatalf("building the example: %v\n%s", err, out)
	}
	tr, err := capture.Record(context.Background(), bin, capture.Session{
		Name:  "arrows",
		About: "up in an unfinished statement brings back the one before",
		Steps: []capture.Step{
			{Send: "select 1;" + capture.KeyEnter},
			{Send: "select 2" + capture.KeyEnter},
			{Send: "from t" + capture.KeyUp},
			{Send: capture.KeyEnter, Wait: 500 * time.Millisecond},
			{Send: `\q` + capture.KeyEnter, Wait: 300 * time.Millisecond},
		},
	})
	if err != nil {
		t.Skipf("cannot record on this system: %v", err)
	}
	plain := stripEscapes(string(tr.Bytes()))
	if n := strings.Count(plain, "ran 1 line(s): select 1;"); n != 2 {
		t.Errorf("the first statement ran %d times, want twice.\nWhat it wrote:\n%s", n, plain)
	}
	if strings.Contains(plain, "ran 2 line(s)") {
		t.Errorf("the unfinished statement ran.\nWhat it wrote:\n%s", plain)
	}
}

// TestExamplePasswordIsHidden checks that Password shows nothing, records
// nothing, and still edits.
//
// The check that matters is the first: the typed text must not appear anywhere
// in what the terminal was sent, because a password that reaches the screen is
// worse than one that is not read at all.
func TestExamplePasswordIsHidden(t *testing.T) {
	if testing.Short() {
		t.Skip("building the example takes a moment")
	}
	bin := exampleBinary(t)
	if out, err := exec.Command("go", "build", "-o", bin, "./_examples/sql").CombinedOutput(); err != nil {
		t.Fatalf("building the example: %v\n%s", err, out)
	}
	tr, err := capture.Record(context.Background(), bin, capture.Session{
		Name:  "password",
		About: "a password is read without being shown",
		Steps: []capture.Step{
			{Send: `\pass` + capture.KeyEnter},
			{Send: "hunter2"},
			{Send: capture.KeyBackspace}, // proves editing works while hidden
			{Send: "3" + capture.KeyEnter, Wait: 500 * time.Millisecond},
			{Send: `\q` + capture.KeyEnter, Wait: 300 * time.Millisecond},
		},
	})
	if err != nil {
		t.Skipf("cannot record on this system: %v", err)
	}
	raw := string(tr.Bytes())
	plain := stripEscapes(raw)
	// The example echoes the password back on purpose, so that what Password
	// collected can be checked against what was typed. That echo is the only
	// place it may appear: while it was being typed the editor redraws the
	// line on every key, so a password that was not hidden would appear many
	// times over.
	if n := strings.Count(raw, "hunter3"); n != 1 {
		t.Errorf("the password appears %d times in what the terminal was sent, want 1", n)
	}
	for _, partial := range []string{"hunter2", "hunte\x1b", "unter2"} {
		if strings.Contains(raw, partial) {
			t.Errorf("the password text %q reached the terminal while it was typed", partial)
		}
	}
	if !strings.Contains(plain, "password: ") {
		t.Error("the password prompt was never drawn")
	}
	// "hunter2" with the 2 taken off and a 3 put on, so the backspace was
	// acted on rather than ignored or shown.
	if !strings.Contains(plain, `password was "hunter3" (7 bytes)`) {
		t.Errorf("the password did not come back as expected.\nWhat it wrote:\n%s", plain)
	}
}

// TestExampleWalksTheHistory checks that the arrow keys step through what has
// been entered, and that a line picked out of the history runs.
func TestExampleWalksTheHistory(t *testing.T) {
	if testing.Short() {
		t.Skip("building the example takes a moment")
	}
	bin := exampleBinary(t)
	if out, err := exec.Command("go", "build", "-o", bin, "./_examples/sql").CombinedOutput(); err != nil {
		t.Fatalf("building the example: %v\n%s", err, out)
	}
	tr, err := capture.Record(context.Background(), bin, capture.Session{
		Name:  "history",
		About: "walking back and forward through the history",
		Steps: []capture.Step{
			{Send: "select alpha;" + capture.KeyEnter},
			{Send: "select beta;" + capture.KeyEnter},
			{Send: capture.KeyUp, Wait: 400 * time.Millisecond},   // beta
			{Send: capture.KeyUp, Wait: 400 * time.Millisecond},   // alpha
			{Send: capture.KeyDown, Wait: 400 * time.Millisecond}, // beta again
			{Send: capture.KeyEnter, Wait: 400 * time.Millisecond},
			{Send: `\q` + capture.KeyEnter, Wait: 300 * time.Millisecond},
		},
	})
	if err != nil {
		t.Skipf("cannot record on this system: %v", err)
	}
	var ran []string
	for ln := range strings.SplitSeq(stripEscapes(string(tr.Bytes())), "\n") {
		if ln = strings.Trim(ln, "\r "); strings.HasPrefix(ln, "ran ") {
			ran = append(ran, ln)
		}
	}
	// Two statements were typed, and the third came back out of the history:
	// two steps back then one forward lands on the newer of the two.
	want := []string{
		"ran 1 line(s): select alpha;",
		"ran 1 line(s): select beta;",
		"ran 1 line(s): select beta;",
	}
	if strings.Join(ran, "|") != strings.Join(want, "|") {
		t.Errorf("the statements that ran were %v, want %v", ran, want)
	}
}

// TestExampleSearchesTheHistory checks the incremental search that Ctrl-R
// opens: it draws its own prompt, narrows as more is typed, and the entry it
// found becomes the line.
func TestExampleSearchesTheHistory(t *testing.T) {
	if testing.Short() {
		t.Skip("building the example takes a moment")
	}
	bin := exampleBinary(t)
	if out, err := exec.Command("go", "build", "-o", bin, "./_examples/sql").CombinedOutput(); err != nil {
		t.Fatalf("building the example: %v\n%s", err, out)
	}
	tr, err := capture.Record(context.Background(), bin, capture.Session{
		Name:  "history search",
		About: "finding an older entry by typing part of it",
		Steps: []capture.Step{
			{Send: "select alpha;" + capture.KeyEnter},
			{Send: "select beta;" + capture.KeyEnter},
			{Send: capture.CtrlR, Wait: 400 * time.Millisecond},
			// "alp" appears only in the older entry, so the search has to walk
			// past the newer one to find it.
			{Send: "alp", Wait: 400 * time.Millisecond},
			// Enter takes the line that was found and runs it, as in
			// readline.
			{Send: capture.KeyEnter, Wait: 400 * time.Millisecond},
			{Send: `\q` + capture.KeyEnter, Wait: 300 * time.Millisecond},
		},
	})
	if err != nil {
		t.Skipf("cannot record on this system: %v", err)
	}
	// readline draws its prompt in place of the program's, with the text
	// searched for and then the line it found (D45).
	plain := stripEscapes(string(tr.Bytes()))
	if want := "(reverse-i-search)`alp': select alpha;"; !strings.Contains(plain, want) {
		t.Errorf("the search never drew %q.\nWhat it wrote:\n%s", want, plain)
	}
	// The entry the search found is the one that ran, not the newer one.
	last := ""
	for ln := range strings.SplitSeq(plain, "\n") {
		if ln = strings.Trim(ln, "\r "); strings.HasPrefix(ln, "ran ") {
			last = ln
		}
	}
	if last != "ran 1 line(s): select alpha;" {
		t.Errorf("the search ran %q, want the entry it found", last)
	}
}

// TestExampleOpensTheCompletionMenu checks the menu that Tab opens in the
// example, which turns on WithCompletionMenu (D51), and that a digit picks a
// word from it.
func TestExampleOpensTheCompletionMenu(t *testing.T) {
	if testing.Short() {
		t.Skip("building the example takes a moment")
	}
	bin := exampleBinary(t)
	if out, err := exec.Command("go", "build", "-o", bin, "./_examples/sql").CombinedOutput(); err != nil {
		t.Fatalf("building the example: %v\n%s", err, out)
	}
	// The example answers every step, so each step waits for its answer
	// before the next is sent, however slow the machine is. A wait of a
	// fixed length can race on a slow runner: Escape followed too soon by 0
	// reads as one key, and only the answer to Escape says that it was read
	// alone. The failure on macOS in CI was another fault, a menu that
	// closed when a signal ended the wait for a key, which
	// TestCompletionMenu holds.
	const answer = 10 * time.Second
	tr, err := capture.Record(context.Background(), bin, capture.Session{
		Name:  "menu",
		About: "tab opens the menu of the words that start with c, and 4 picks count",
		Cols:  80,
		Rows:  24,
		Limit: 60 * time.Second,
		Steps: []capture.Step{
			{Send: "c", Answer: answer},
			{Send: capture.KeyTab, Wait: 600 * time.Millisecond, Answer: answer},
			{Send: "4", Wait: 300 * time.Millisecond, Answer: answer},
			{Send: capture.CtrlU, Answer: answer},
			{Send: `\q` + capture.KeyEnter, Wait: 300 * time.Millisecond, Answer: answer},
		},
	})
	if err != nil {
		t.Skipf("cannot record on this system: %v", err)
	}
	// Fifteen words start with c. The menu shows the shortest nine, in
	// three columns that run down: case, cast and check, then count, cross
	// and column. So 4 is count.
	plain := stripEscapes(string(tr.Bytes()))
	for _, want := range []string{
		" 1 case",
		" 4 count",
		"(press page-down (or ctrl-j) to see all 15 completions)",
	} {
		if !strings.Contains(plain, want) {
			t.Errorf("the session never drew %q.\nWhat it wrote:\n%s", want, plain)
		}
	}
	// The prompt is written once and the cursor moves past it after that
	// (D90), so the line is read off the screen as it stood after 4, not out
	// of the bytes.
	var upTo4 []byte
	for _, x := range tr.Exchanges {
		upTo4 = append(upTo4, x.Recv...)
		if string(x.Send) == "4" {
			break
		}
	}
	if screen := strings.Join(screenOf(string(upTo4), 80), "\n"); !strings.Contains(screen, "sql> count") {
		t.Errorf("after 4 the screen did not show %q:\n%s", "sql> count", screen)
	}

	// With -vi the line starts in vi's insert mode, where Tab opens the menu
	// as well. Esc goes to command mode, and 0 then x deletes the first
	// character, so "count" becomes "ount", which emacs keys would not do.
	tr, err = capture.Record(context.Background(), bin, capture.Session{
		Name:  "menu-vi",
		About: "with -vi, tab opens the menu in insert mode, and Esc then 0x edits in command mode",
		Cols:  80,
		Rows:  24,
		Args:  []string{"-vi"},
		Limit: 60 * time.Second,
		Steps: []capture.Step{
			{Send: "c", Answer: answer},
			{Send: capture.KeyTab, Wait: 600 * time.Millisecond, Answer: answer},
			{Send: "4", Wait: 300 * time.Millisecond, Answer: answer},
			{Send: capture.KeyEscape, Wait: 300 * time.Millisecond, Answer: answer},
			{Send: "0x", Wait: 300 * time.Millisecond, Answer: answer},
			{Send: "A;" + capture.KeyEnter, Wait: 300 * time.Millisecond, Answer: answer},
			{Send: `\q` + capture.KeyEnter, Wait: 300 * time.Millisecond, Answer: answer},
		},
	})
	if err != nil {
		t.Skipf("cannot record on this system, so -vi was not checked: %v", err)
	}
	plain = stripEscapes(string(tr.Bytes()))
	for _, want := range []string{"4 count", "ran 1 line(s): ount;"} {
		if !strings.Contains(plain, want) {
			t.Errorf("with -vi the session never drew %q.\nWhat it wrote:\n%s", want, plain)
		}
	}
}

// TestExampleNoHintInsideAWord checks that nothing is suggested while the
// cursor sits inside a word.
//
// A hint is only ever the rest of a single answer, and the answer is worked
// out from what is in front of the cursor. With the cursor after "wh" in
// "where", the answer is "where" and the hint is "re", which is drawn between
// the cursor and the "ere" already there: the line reads "whereere" with two
// letters in the hint color. Taking it would produce that text for real.
//
// The completer is what fixes this, not the editor. It is handed the whole
// line and the cursor, so it can see that a word follows and say nothing.
func TestExampleNoHintInsideAWord(t *testing.T) {
	if testing.Short() {
		t.Skip("building the example takes a moment")
	}
	bin := exampleBinary(t)
	if out, err := exec.Command("go", "build", "-o", bin, "./_examples/sql").CombinedOutput(); err != nil {
		t.Fatalf("building the example: %v\n%s", err, out)
	}
	tr, err := capture.Record(context.Background(), bin, capture.Session{
		Name:  "hint inside a word",
		About: "typing into the middle of a word suggests nothing",
		Steps: []capture.Step{
			{Send: "where", Wait: 600 * time.Millisecond},
			{Send: capture.KeyLeft},
			{Send: capture.KeyLeft},
			{Send: capture.KeyLeft, Wait: 600 * time.Millisecond},
			{Send: "e", Wait: 600 * time.Millisecond},
			{Send: "r", Wait: 800 * time.Millisecond},
			{Send: capture.CtrlU},
			{Send: `\q` + capture.KeyEnter, Wait: 300 * time.Millisecond},
		},
	})
	if err != nil {
		t.Skipf("cannot record on this system: %v", err)
	}
	// Only the redraws of the line itself, because the banner is written in
	// the same color a hint uses.
	var drawn []string
	for ln := range strings.SplitSeq(capture.Escape(tr.Bytes()), "\n") {
		if strings.Contains(ln, "wh") {
			drawn = append(drawn, ln)
		}
	}
	joined := strings.Join(drawn, "\n")
	if strings.Contains(joined, `\e[90m`) {
		t.Errorf("something was suggested inside a word.\nThe line was drawn as:\n%s", joined)
	}
	// What was typed is what is drawn, with nothing extra between.
	if !strings.Contains(joined, "wherere") {
		t.Errorf("the line was never drawn as typed.\nThe line was drawn as:\n%s", joined)
	}
}

// TestMarkupWriterKeepsANewlineOutOfTheColour checks that a newline written
// through the markup writer is not drawn inside whatever attributes the
// markup left open.
//
// The drawing writes each run of text with the attributes that run carries
// and resets only afterwards, so a newline inside the last run goes out while
// those attributes are still set. With a background colour left open that
// fills the rest of the row. Println used to write the newline separately,
// after the reset; fmt.Fprintln hands it over as part of the string, so it
// has to be taken off again.
//
// The expectations are the bytes written out, rather than a comparison with
// another code path, so that this still says what is wanted if that path
// changes.
func TestMarkupWriterKeepsANewlineOutOfTheColour(t *testing.T) {
	restore := saveEnv(t)
	defer restore()
	setTermEnv("", "xterm-256color", "")

	markupEnv := func() (*env, *bytes.Buffer) {
		var sink bytes.Buffer
		tm := newTerm(&sink, termOptions{Color: true, Sizer: fixedSize{cols: 40, rows: 6}})
		bb := newBBCode(tm)
		for _, s := range defaultStyles {
			bb.styleDef(s[0], s[1])
		}
		return &env{term: tm, bb: bb}, &sink
	}

	for _, test := range []struct {
		name string
		in   string
		want string
	}{
		{
			// Nothing open, so nothing to get out of.
			name: "plain text",
			in:   "plain",
			want: "\x1b[m" + "plain" + "\n",
		},
		{
			// Closed markup resets before the newline either way.
			name: "markup that closes itself",
			in:   "[rline-info]closed[/]",
			want: "\x1b[m" + "\x1b[90m" + "closed" + "\x1b[39m" + "\n",
		},
		{
			// The reset has to come first. With the newline inside the run
			// this reads "...open\n\x1b[39m".
			name: "a colour left open",
			in:   "[rline-info]left open",
			want: "\x1b[m" + "\x1b[90m" + "left open" + "\x1b[39m" + "\n",
		},
		{
			// The one that shows on screen rather than only in the bytes: a
			// background still set when the row ends fills the rest of it.
			name: "a background left open",
			in:   "[bgcolor=navy]background left open",
			want: "\x1b[m" + "\x1b[48;5;18m" + "background left open" + "\x1b[49m" + "\n",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			ev, sink := markupEnv()
			if _, err := fmt.Fprintln(&MarkupWriter{env: ev}, test.in); err != nil {
				t.Fatalf("Fprintln gave %v", err)
			}
			ev.term.flush()
			if got := sink.String(); got != test.want {
				t.Errorf("Write gave %q, want %q", got, test.want)
			}

			// WriteString is the same promise by a shorter route, and is
			// checked separately because it is a second copy of the rule:
			// reverting it alone went unnoticed until this was added.
			ev2, sink2 := markupEnv()
			if _, err := (&MarkupWriter{env: ev2}).WriteString(test.in + "\n"); err != nil {
				t.Fatalf("WriteString gave %v", err)
			}
			ev2.term.flush()
			if got := sink2.String(); got != test.want {
				t.Errorf("WriteString gave %q, want %q", got, test.want)
			}
		})
	}
}

// TestMarkupWriterWithNowhereToWrite checks the promise that a MarkupWriter with no
// terminal behind it throws away what it is given rather than failing, which
// is what lets a caller use Markup without asking whether there is one.
//
// A short write would make fmt report an error, so the count matters as much
// as the absence of a panic.
func TestMarkupWriterWithNowhereToWrite(t *testing.T) {
	t.Parallel()
	for _, w := range []*MarkupWriter{nil, {}, {env: nil}} {
		n, err := fmt.Fprintf(w, "[rline-error]%s[/]\n", "message")
		if err != nil {
			t.Errorf("writing to a writer with nowhere to write gave %v", err)
		}
		if want := len("[rline-error]message[/]\n"); n != want {
			t.Errorf("reported %d bytes written, want %d", n, want)
		}
		if _, err := w.WriteString("more\n"); err != nil {
			t.Errorf("WriteString gave %v", err)
		}
	}
}

// ----------------------------------------------------------------------------
// The history a program can read and write

// TestHistoryIsReadableAndSymmetric checks the four ways a program touches the
// history: adding, reading back, saving and loading.
//
// Reading it back was missing entirely — a program could add, save and clear
// but never look — and saving took no file name while loading took one, so
// which file the history lived in was two settings that could disagree.
func TestHistoryIsReadableAndSymmetric(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	name := filepath.Join(dir, "history.txt")

	h := &history{}
	_ = h.loadFrom(name, DefaultHistoryEntries)
	r := &Session{env: &env{history: h}}

	for _, line := range []string{"first", "second", "third"} {
		r.AddHistory(line)
	}
	// Newest first, which is the order the up arrow walks.
	if got, want := r.History(), []string{"third", "second", "first"}; !slices.Equal(got, want) {
		t.Errorf("History gave %q, want %q", got, want)
	}

	if err := r.SaveHistory(); err != nil {
		t.Fatalf("SaveHistory: %v", err)
	}
	r.ClearHistory()
	if got := r.History(); len(got) != 0 {
		t.Errorf("after ClearHistory the history holds %q", got)
	}

	// Loading takes no file name either, so it reads the one that was saved.
	if err := r.LoadHistory(); err != nil {
		t.Fatalf("LoadHistory: %v", err)
	}
	if got, want := r.History(), []string{"third", "second", "first"}; !slices.Equal(got, want) {
		t.Errorf("after LoadHistory the history holds %q, want %q", got, want)
	}

	// And the file can be changed, which is the reason LoadHistory exists
	// rather than the reason it takes an argument.
	other := filepath.Join(dir, "other.txt")
	if err := os.WriteFile(other, []byte("elsewhere\n"), 0o600); err != nil {
		t.Fatalf("writing the other file: %v", err)
	}
	r.SetHistoryFile(other)
	if err := r.LoadHistory(); err != nil {
		t.Fatalf("LoadHistory after SetHistoryFile: %v", err)
	}
	if got, want := r.History(), []string{"elsewhere"}; !slices.Equal(got, want) {
		t.Errorf("after changing the file the history holds %q, want %q", got, want)
	}
}

// TestSaveHistoryReportsAFailure checks the one error SaveHistory can
// return, which is the file refusing to be written.
//
// The round trip above only ever saves successfully, so nothing exercised
// the failing half: dropping the error and returning nil went unnoticed.
// The C gives up silently here and the port deliberately does not, so the
// error reaching the caller is the promise being made.
func TestSaveHistoryReportsAFailure(t *testing.T) {
	t.Parallel()
	h := &history{}
	// A file inside a directory that does not exist. The load finds nothing
	// and reports nothing, which is the ordinary state of a first run, so
	// the save below fails for the reason this test is about.
	//
	// It used to name a directory as the history file, which failed on
	// every system for a reason that held. It stopped holding when saving
	// began refusing to write over a file it had not read in full: loading
	// a directory fails, so the refusal came first and carried no reason
	// underneath. The construct changed rather than the assertions.
	_ = h.loadFrom(filepath.Join(t.TempDir(), "no-such-directory", "h.txt"), DefaultHistoryEntries)
	r := &Session{env: &env{history: h}}
	r.AddHistory("something to save")

	err := r.SaveHistory()
	if err == nil {
		t.Fatal("saving into a directory reported success")
	}
	// The wrapping has to keep the reason, or the caller learns nothing
	// beyond that something went wrong.
	var pathErr *os.PathError
	if !errors.As(err, &pathErr) {
		t.Errorf("the error is %v, which does not carry the reason underneath", err)
	}
	if !strings.Contains(err.Error(), "saving the history") {
		t.Errorf("the error is %v, which does not say what was being done", err)
	}
}

// TestHistoryIsACopy checks that changing what History returned does not
// change the history.
func TestHistoryIsACopy(t *testing.T) {
	t.Parallel()
	h := &history{}
	_ = h.loadFrom("", DefaultHistoryEntries)
	r := &Session{env: &env{history: h}}
	r.AddHistory("one")
	r.AddHistory("two")

	got := r.History()
	got[0] = "changed"
	if again := r.History(); again[0] != "two" {
		t.Errorf("changing what History returned changed the history: %q", again)
	}
}

// TestWriteStringMatchesWrite checks that the two ways of writing plain text
// put out the same bytes, on the Session and on the markup MarkupWriter alike.
func TestWriteStringMatchesWrite(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name string
		text string
	}{
		{"plain", "hello\n"},
		{"a bracket is not a tag", "a[b]c\n"},
		{"no line ending", "no ending"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			var a, b bytes.Buffer
			ra := &Session{env: &env{term: newTerm(&a, termOptions{})}}
			rb := &Session{env: &env{term: newTerm(&b, termOptions{})}}
			if _, err := ra.Write([]byte(test.text)); err != nil {
				t.Fatalf("Write: %v", err)
			}
			if _, err := rb.WriteString(test.text); err != nil {
				t.Fatalf("WriteString: %v", err)
			}
			if a.String() != b.String() {
				t.Errorf("Write gave %q and WriteString gave %q", a.String(), b.String())
			}
		})
	}
}

// TestLoadHistoryReportsWhatItCannotRead checks that the error LoadHistory
// returns can actually happen.
//
// It could not. history.load swallowed a missing file, an unreadable one and
// a line it could not parse alike, and loadFrom returned nothing, so the
// error was structurally unreachable and a caller checking it had written
// dead code. ken-mba found that while attacking the history API. A method
// that promises an error it cannot deliver is the same species of lie as a
// Reader that does not Read, which is what this whole pass has been about.
func TestLoadHistoryReportsWhatItCannotRead(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()

	t.Run("a file that cannot be read is a failure too", func(t *testing.T) {
		t.Parallel()
		// The reading half rather than the opening half. A directory is the
		// only portable way near it: Linux and macOS open one and fail on
		// the first read.
		//
		// NetBSD does not. It opens a directory and reads raw directory data
		// out of it, so both halves succeed and LoadHistory correctly
		// answers nil. That is the second time this test rested on an
		// unchecked claim about a filesystem, after a path through a file
		// read as a missing path on Windows. So the behavior is measured
		// here rather than assumed, and when it is not available the test
		// says what went unchecked instead of passing quietly.
		dir := t.TempDir()
		if f, err := os.Open(dir); err != nil {
			t.Skipf("this system refuses to open a directory (%v), so the reading half "+
				"of history.load is not reached here. It is reached on Linux and macOS.", err)
		} else {
			_, readErr := f.Read(make([]byte, 64))
			_ = f.Close()
			if readErr == nil {
				t.Skipf("this system reads a directory as data, so opening and reading " +
					"one both succeed and the reading half of history.load is not " +
					"reached here. It is reached on Linux and macOS.")
			}
		}

		h := &history{}
		s := &Session{env: &env{history: h}}
		_ = h.loadFrom(dir, DefaultHistoryEntries)
		if err := s.LoadHistory(); err == nil {
			t.Error("LoadHistory on a directory gave no error")
		}
	})

	t.Run("a file that is not there is not a failure", func(t *testing.T) {
		t.Parallel()
		h := &history{}
		s := &Session{env: &env{history: h}}
		_ = h.loadFrom(filepath.Join(dir, "never-written.txt"), DefaultHistoryEntries)
		if err := s.LoadHistory(); err != nil {
			t.Errorf("LoadHistory on a file that does not exist gave %v, want nil", err)
		}
		if got := s.History(); len(got) != 0 {
			t.Errorf("the history holds %q", got)
		}
	})

	t.Run("a path that cannot be opened is", func(t *testing.T) {
		t.Parallel()
		h := &history{}
		s := &Session{env: &env{history: h}}
		// A zero byte cannot appear in a path on any system, and the failure
		// it causes is not a missing file, which is what this needs: the
		// subtest below establishes that a missing file is deliberately not
		// an error, so reaching the opening half needs a path that fails for
		// some other reason.
		//
		// The first version of this used a path through a file, which is
		// ENOTDIR on Unix and reads as a missing path on Windows, so the
		// whole subtest passed a nil error there. windows-vm found it. The
		// comment claimed "every system this builds for" without anyone
		// having asked two of them, which is the same shape as the rest of
		// the list in docs/LESSONS.md.
		_ = h.loadFrom(filepath.Join(dir, "a\x00b.txt"), DefaultHistoryEntries)
		err := s.LoadHistory()
		if err == nil {
			t.Fatal("LoadHistory on an unopenable path gave no error")
		}
		// Not a missing file, or this would be testing the case above.
		if errors.Is(err, fs.ErrNotExist) {
			t.Errorf("the error is %v, which reads as a missing file", err)
		}
		// The reason has to survive, so that a caller can tell one failure
		// from another.
		var pathErr *fs.PathError
		if !errors.As(err, &pathErr) {
			t.Errorf("the error is %v, which does not carry an *fs.PathError", err)
		}
		if !strings.Contains(err.Error(), "history file") {
			t.Errorf("the error is %q, which does not say what was being done", err)
		}
	})
}

// ----------------------------------------------------------------------------
// The error stream

// TestStderrGoesWhereItIsToldAndKeepsItsOrder checks the stream a program
// uses for its errors.
//
// The point of it is not that errors can go somewhere else — that is easy —
// but that they keep their order with respect to the output when they do.
// A program writing results to a file and errors to the screen has two
// destinations and one sequence of events, and the sequence has to survive.
func TestStderrGoesWhereItIsToldAndKeepsItsOrder(t *testing.T) {
	t.Parallel()

	t.Run("errors go to their own destination", func(t *testing.T) {
		t.Parallel()
		var out, errs bytes.Buffer
		s := &Session{
			env:    &env{term: newTerm(&out, termOptions{})},
			stderr: &errs,
		}
		if _, err := s.WriteString("result\n"); err != nil {
			t.Fatalf("WriteString: %v", err)
		}
		if _, err := fmt.Fprint(s.Stderr(), "trouble\n"); err != nil {
			t.Fatalf("writing an error: %v", err)
		}
		if got := out.String(); got != "result\n" {
			t.Errorf("the output holds %q, want only the result", got)
		}
		if got := errs.String(); got != "trouble\n" {
			t.Errorf("the error stream holds %q, want only the error", got)
		}
	})

	t.Run("the order survives two destinations", func(t *testing.T) {
		t.Parallel()
		// Both ends write into one buffer, which is the only way to see
		// whether the sequence held. Without the flush the terminal's own
		// buffering would let the second line out first.
		var both bytes.Buffer
		s := &Session{
			env:    &env{term: newTerm(&both, termOptions{})},
			stderr: &both,
		}
		for i := range 3 {
			if _, err := fmt.Fprintf(s, "out %d\n", i); err != nil {
				t.Fatalf("writing output: %v", err)
			}
			if _, err := fmt.Fprintf(s.Stderr(), "err %d\n", i); err != nil {
				t.Fatalf("writing an error: %v", err)
			}
		}
		want := "out 0\nerr 0\nout 1\nerr 1\nout 2\nerr 2\n"
		if got := both.String(); got != want {
			t.Errorf("the two streams came out as\n%q\nwant\n%q", got, want)
		}
	})

	t.Run("the order survives the terminal holding text back", func(t *testing.T) {
		t.Parallel()
		// The case the flush is for. Every public write through a Session
		// flushes already, so ordering holds there whatever this does; what
		// it protects is text the terminal is still holding, which is the
		// state the editor is in while it draws. Reaching that state needs
		// the terminal directly, so this test does.
		var both bytes.Buffer
		tm := newTerm(&both, termOptions{})
		tm.setBufferMode(buffered)
		s := &Session{env: &env{term: tm}, stderr: &both}

		tm.write("drawn but not flushed")
		if both.Len() != 0 {
			t.Fatalf("the terminal wrote %q already, so this test is not in the state it needs",
				both.String())
		}
		if _, err := fmt.Fprint(s.Stderr(), "|trouble"); err != nil {
			t.Fatalf("writing an error: %v", err)
		}
		if want := "drawn but not flushed|trouble"; both.String() != want {
			t.Errorf("the two came out as %q, want %q", both.String(), want)
		}
	})

	t.Run("a session with nowhere to write throws it away", func(t *testing.T) {
		t.Parallel()
		s := &Session{}
		if _, err := fmt.Fprint(s.Stderr(), "trouble"); err != nil {
			t.Errorf("writing to a session with no destination gave %v", err)
		}
	})
}

// TestWithStderrReachesTheSession checks the option, since every other one is
// checked and this is the newest.
// TestStderrKeepsItsWriterContract checks the two things Stderr promises as
// an io.Writer, neither of which was held.
//
// A writer that reports fewer bytes than it was given makes fmt report an
// error, and a writer that loses the failure underneath it tells the caller
// nothing they can act on. Both matter more here than for most writers,
// because this is where a program says what went wrong: a shell whose error
// stream fails silently is a shell that stops reporting errors and does not
// say so.
//
// New defaults the destination to os.Stderr, so the nil case is reached by
// asking for it, which WithStderr(nil) does.
func TestStderrKeepsItsWriterContract(t *testing.T) {
	t.Parallel()

	t.Run("nowhere to write is not a short write", func(t *testing.T) {
		t.Parallel()
		s := &Session{}
		n, err := fmt.Fprintf(s.Stderr(), "error: %s\n", "something")
		if err != nil {
			t.Errorf("writing to a session with nowhere to write gave %v", err)
		}
		if want := len("error: something\n"); n != want {
			t.Errorf("reported %d bytes written, want %d", n, want)
		}
	})

	t.Run("a destination that fails says so", func(t *testing.T) {
		t.Parallel()
		boom := errors.New("the pipe went away")
		s := &Session{stderr: failingWriter{err: boom}}
		n, err := s.Stderr().Write([]byte("error: something\n"))
		if err == nil {
			t.Fatal("a destination that refused the write reported success")
		}
		// The reason has to survive, or the caller cannot tell a closed pipe
		// from a full disk.
		if !errors.Is(err, boom) {
			t.Errorf("the error is %v, which does not carry the reason underneath", err)
		}
		// And it has to say what was being done, the way SaveHistory does.
		if !strings.Contains(err.Error(), "error stream") {
			t.Errorf("the error is %v, which does not say what was being done", err)
		}
		if n != 0 {
			t.Errorf("reported %d bytes written after a failure, want 0", n)
		}
	})
}

// failingWriter refuses every write, which is what a closed pipe or a full
// disk looks like from here.
type failingWriter struct{ err error }

func (w failingWriter) Write([]byte) (int, error) { return 0, w.err }

func TestWithStderrReachesTheSession(t *testing.T) {
	t.Parallel()
	var errs bytes.Buffer
	c := &config{}
	WithStderr(&errs).apply(c)
	if c.stderr != &errs {
		t.Error("WithStderr did not reach the setting")
	}
	// And with no option, errors go to standard error rather than nowhere.
	fresh := &config{}
	if fresh.stderr != nil {
		t.Error("a config starts with an error destination, so New cannot tell it was not set")
	}
}

// ----------------------------------------------------------------------------
// The error values

// TestErrorsAreConstants checks what the Error type is for.
//
// The errors this package returns are constants rather than package level
// variables. A var holding an error is writable by anything that can see it,
// and an error that changes underneath a caller comparing against it is a
// fault nobody looks for. A constant cannot be reassigned, and the compiler
// says so rather than the code going wrong at run time.
//
// Nothing here can test that a reassignment fails, because a package that
// reassigned one would not build. What this holds instead is everything that
// has to keep working once they are constants.
//
// There is no case for comparing one with ==. Being a constant does not make
// that safe: a wrapped error is not equal to what it wraps, whatever the
// type, so errors.Is is still the way to ask. The first version of this test
// had such a case, presented as something the constant form buys, and it
// does not.
func TestErrorsAreConstants(t *testing.T) {
	t.Parallel()

	// Every error in the package, by the name a caller looks it up under.
	// The text is not written out here: it is derived from the name, so the
	// check is the rule rather than a copy of the answer.
	all := map[string]Error{
		"ErrClosed":       ErrClosed,
		"ErrInterrupted":  ErrInterrupted,
		"ErrNotAFile":     ErrNotAFile,
		"errNotATerminal": errNotATerminal,
		"errFileFound":    errFileFound,

		"ErrCommandExists":   ErrCommandExists,
		"ErrUnknownCommand":  ErrUnknownCommand,
		"ErrUnknownKeymap":   ErrUnknownKeymap,
		"ErrUnknownVariable": ErrUnknownVariable,
		"ErrInvalidSequence": ErrInvalidSequence,
		"ErrInvalidValue":    ErrInvalidValue,
		"ErrNotSettable":     ErrNotSettable,
	}

	t.Run("the text is the name without the Err prefix", func(t *testing.T) {
		t.Parallel()
		// So the words a caller prints and the identifier they looked it up
		// by are the same words, and neither can drift from the other.
		// Context belongs in the wrapping where the error is returned.
		for name, err := range all {
			if want := sentinelText(name); string(err) != want {
				t.Errorf("%s reads %q, want %q", name, string(err), want)
			}
		}
	})

	t.Run("they satisfy error", func(t *testing.T) {
		t.Parallel()
		for name, err := range all {
			if got := error(err).Error(); got != string(err) {
				t.Errorf("%s gave the message %q, want %q", name, got, string(err))
			}
		}
	})

	t.Run("errors.Is finds them through a wrap", func(t *testing.T) {
		t.Parallel()
		// This is the property a caller depends on, and the one that would
		// break if the type stopped being comparable.
		wrapped := fmt.Errorf("reading a line: %w", ErrInterrupted)
		if !errors.Is(wrapped, ErrInterrupted) {
			t.Error("errors.Is cannot find ErrInterrupted through a wrap")
		}
		if errors.Is(wrapped, ErrClosed) {
			t.Error("errors.Is found ErrClosed in an interrupt")
		}
	})

	t.Run("two of them are not equal", func(t *testing.T) {
		t.Parallel()
		// A string type compares by value, so two errors with the same text
		// would be one error. These do not share text, and a future one must
		// not either.
		seen := map[Error]string{}
		for name, err := range all {
			if other, ok := seen[err]; ok {
				t.Errorf("%s and %s have the same text %q, so they are the same error",
					name, other, string(err))
			}
			seen[err] = name
		}
	})

}

// sentinelText returns the text an error named name must carry: the name with
// its Err or err prefix taken off, split where a word starts, and lowercased.
// ErrNoSteps reads "no steps".
func sentinelText(name string) string {
	name = strings.TrimPrefix(strings.TrimPrefix(name, "Err"), "err")
	var words []string
	start := 0
	for i, r := range name {
		if i > 0 && unicode.IsUpper(r) {
			words = append(words, name[start:i])
			start = i
		}
	}
	return strings.ToLower(strings.Join(append(words, name[start:]), " "))
}

// TestHistoryFileMode checks the permission a history file is created with.
//
// A history file holds whatever was typed at the prompt, which for a shell
// can include a connection string with a password in it. The C forces 0600
// with a chmod after fopen; the port dropped that call and created the file
// 0666, so the mode was whatever the umask left. This holds the mode being
// chosen rather than inherited.
func TestHistoryFileMode(t *testing.T) {
	t.Parallel()

	// The umask narrows a mode and cannot widen it, so a test asserting an
	// exact mode is asserting the umask as much as the code. It is measured
	// rather than asked for: syscall.Umask does not exist on Windows or
	// plan9, and creating a file with every bit set shows which bits the
	// system took away. That is the same answer without a build tag.
	//
	// A system that does not keep the permission bits at all is skipped,
	// with what went unchecked named rather than passed over.
	probe := filepath.Join(t.TempDir(), "umask-probe")
	if err := os.WriteFile(probe, nil, 0o777); err != nil {
		t.Fatalf("making the probe file: %v", err)
	}
	probeInfo, err := os.Stat(probe)
	if err != nil {
		t.Fatalf("reading the probe file: %v", err)
	}
	allowed := probeInfo.Mode().Perm()
	if allowed&0o077 == 0o077 && allowed&0o700 != 0o700 {
		t.Skipf("this system reports %04o for a file asked to be 0777, so it does not "+
			"keep the permission bits and no mode was checked", allowed)
	}
	if runtime.GOOS == "windows" {
		t.Skip("this system does not keep the permission bits, so no mode was checked")
	}

	for _, test := range []struct {
		name string
		opt  fs.FileMode
		want fs.FileMode
	}{
		{"the default is owner only", 0, DefaultHistoryFileMode},
		{"a caller can widen it", 0o644, 0o644},
		{"a caller can narrow it", 0o400, 0o400},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			name := filepath.Join(t.TempDir(), "history.txt")
			h := &history{mode: test.opt}
			if err := h.loadFrom(name, DefaultHistoryEntries); err != nil {
				t.Fatalf("loadFrom: %v", err)
			}
			h.push("select 1")
			if err := h.save(); err != nil {
				t.Fatalf("save: %v", err)
			}
			info, err := os.Stat(name)
			if err != nil {
				t.Fatalf("stat: %v", err)
			}
			// Whatever the umask took from the probe, it takes from this.
			want := test.want & allowed
			if got := info.Mode().Perm(); got != want {
				t.Errorf("the history file is %04o, want %04o (a file asked for 0777 became %04o)",
					got, want, allowed)
			}
		})
	}
}

// TestHistorySaveReportsAWriteFailure checks that a failure to write is
// reported rather than swallowed, which is what the C does.
func TestHistorySaveReportsAWriteFailure(t *testing.T) {
	t.Parallel()
	// A directory that does not exist, so the temporary file beside the
	// history file cannot be made. The history itself loaded cleanly from
	// nothing, so the refusal below is about writing rather than about the
	// file having been read in part.
	h := &history{}
	missing := filepath.Join(t.TempDir(), "no-such-directory", "h.txt")
	if err := h.loadFrom(missing, DefaultHistoryEntries); err != nil {
		t.Fatalf("loadFrom on a missing file should be no error: %v", err)
	}
	h.push("select 1")
	err := h.save()
	if err == nil {
		t.Fatal("save into a directory that does not exist gave no error")
	}
	if !strings.Contains(err.Error(), "history file") {
		t.Errorf("the error is %q, which does not say what was being done", err)
	}
	var pathErr *fs.PathError
	if !errors.As(err, &pathErr) {
		t.Errorf("the error is %v, which does not carry an *fs.PathError", err)
	}
}

// TestHistoryIsNotTruncatedWhenItWasNotFullyRead is the fault the maintainer
// spotted.
//
// save rewrites the file from the list held in memory, and load used to stop
// at a line it could not read. So one malformed line used to cost every line
// after it: measured at fifty bytes becoming nineteen, on the next line the
// user typed, because editLine saves after every read.
//
// Every line reads now (D67), and only a failure of the read itself leaves
// the file read in part. A test cannot make a read of an ordinary file fail
// part way through, so this sets what such a failure leaves behind.
func TestHistoryIsNotTruncatedWhenItWasNotFullyRead(t *testing.T) {
	t.Parallel()
	name := filepath.Join(t.TempDir(), "h.txt")
	body := "one\ntwo\nthree\nfour\nfive\nsix\nseven\neight\nnine\nten\n"
	if err := os.WriteFile(name, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	h := &history{}
	if err := h.loadFrom(name, DefaultHistoryEntries); err != nil {
		t.Fatal(err)
	}
	h.partial = true

	h.push("eleven")
	if err := h.save(); err == nil {
		t.Error("saving over a file that was not read in full gave no error")
	}
	after, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != body {
		t.Errorf("the file changed:\n got %q\nwant %q", string(after), body)
	}
}

// TestHistorySaveIsAtomic checks that the file is replaced rather than
// truncated and rewritten, so that a failure part way through cannot leave it
// shorter than it was.
func TestHistorySaveIsAtomic(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	name := filepath.Join(dir, "h.txt")

	h := &history{}
	if err := h.loadFrom(name, DefaultHistoryEntries); err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"one", "two", "three"} {
		h.push(line)
		if err := h.save(); err != nil {
			t.Fatalf("save: %v", err)
		}
	}
	// Saving repeatedly writes the list, not the list again and again: the
	// file mirrors what is held rather than growing.
	got, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	if want := "one\ntwo\nthree\n"; string(got) != want {
		t.Errorf("the file holds %q, want %q", string(got), want)
	}
	// And nothing is left beside it but the lock file, which stays
	// (D157). A system with no lock makes none.
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, len(entries))
	for i, e := range entries {
		names[i] = e.Name()
	}
	want := []string{".h.txt.lock", "h.txt"}
	if !canLock {
		want = want[1:]
	}
	if !slices.Equal(names, want) {
		t.Errorf("the directory holds %q, want %q", names, want)
	}
}

// TestExampleRemembersBetweenRuns checks that the example's history outlives
// the program, which is what a history file is for.
//
// The example kept its history in memory only, because the option that named
// the file was split in two and the name was dropped rather than carried
// across. Every other feature it demonstrates is the real thing; this one was
// a hollow version of it, and it is the feature whose file handling has the
// most careful code behind it.
//
// Two runs in one directory. The first types a statement and leaves. The
// second walks back to it with the up arrow and has to see it.
//
// It takes two presses, not one: leaving is itself a line the user typed, so
// the newest entry from the first run is the quit command and the statement
// is behind it. Expecting one press was this test's own first mistake.
func TestExampleRemembersBetweenRuns(t *testing.T) {
	t.Parallel()
	bin := exampleBinary(t)
	if out, err := exec.Command("go", "build", "-o", bin, "./_examples/sql").CombinedOutput(); err != nil {
		t.Fatalf("building the example: %v\n%s", err, out)
	}
	dir := t.TempDir()

	first, err := capture.Record(context.Background(), bin, capture.Session{
		Name: "writes-history",
		Term: "xterm-256color",
		Dir:  dir,
		Steps: []capture.Step{
			{Send: "select remembered;" + capture.KeyEnter},
			{Send: `\q` + capture.KeyEnter},
		},
	})
	if err != nil {
		// Recording needs a pseudo-terminal, which is written for Linux and
		// macOS. Windows would need a pseudo console. So this checks
		// nothing there, and says so rather than passing.
		t.Skipf("cannot record on this system, so nothing was checked about the "+
			"example keeping its history between runs: %v", err)
	}
	if !strings.Contains(stripEscapes(string(first.Bytes())), "select remembered;") {
		t.Fatal("the first run did not echo the statement, so it never got that far")
	}

	// The file itself, before anything reads it back.
	saved, err := os.ReadFile(filepath.Join(dir, "rline_example_history"))
	if err != nil {
		t.Fatalf("the first run wrote no history file: %v", err)
	}
	if !strings.Contains(string(saved), "select remembered;") {
		t.Errorf("the history file holds %q, want the statement that was typed", string(saved))
	}
	// And not the command that ended the session, which nobody wants back.
	if strings.Contains(string(saved), `\q`) {
		t.Errorf("the history file holds %q, which includes the quit command", string(saved))
	}
	// Owner only, because a history file holds whatever was typed.
	info, err := os.Stat(filepath.Join(dir, "rline_example_history"))
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got&0o077 != 0 {
		t.Errorf("the history file is %04o, which others can read", got)
	}

	second, err := capture.Record(context.Background(), bin, capture.Session{
		Name: "reads-history",
		Term: "xterm-256color",
		Dir:  dir,
		Steps: []capture.Step{
			{Send: capture.KeyUp},
			// Escape clears the line, so the quit command is typed into an
			// empty one rather than onto the end of what history brought
			// back.
			{Send: capture.KeyEscape},
			{Send: `\q` + capture.KeyEnter},
		},
	})
	if err != nil {
		t.Fatalf("the second run: %v", err)
	}
	if drawn := stripEscapes(string(second.Bytes())); !strings.Contains(drawn, "select remembered;") {
		t.Errorf("the up arrow in a new run did not bring back the statement\ndrawn: %q\nfile: %q", drawn, string(saved))
	}
}

// TestExampleCarriesOnAfterAnInterrupt checks that ctrl-C gives up on the
// line rather than on the program.
//
// The example used to return the error, so ctrl-C on an empty line printed
// "error: reading a line: interrupted" and quit. The maintainer found it by
// pressing it. That is the opposite of why ReadLine answers ErrInterrupted at
// all: the C cannot tell an abandoned line from an empty one, so a program
// built on it cannot throw away a half-typed statement and carry on. This one
// can, and now does.
func TestExampleCarriesOnAfterAnInterrupt(t *testing.T) {
	t.Parallel()
	bin := exampleBinary(t)
	if out, err := exec.Command("go", "build", "-o", bin, "./_examples/sql").CombinedOutput(); err != nil {
		t.Fatalf("building the example: %v\n%s", err, out)
	}
	tr, err := capture.Record(context.Background(), bin, capture.Session{
		Name: "interrupt",
		Term: "xterm-256color",
		Dir:  t.TempDir(),
		Steps: []capture.Step{
			// A statement begun and then given up on.
			{Send: "select half_typed"},
			{Send: "\x03"},
			// The prompt has to come back and still work.
			{Send: "select after;" + capture.KeyEnter},
			{Send: `\q` + capture.KeyEnter},
		},
	})
	if err != nil {
		// As above: no pseudo-terminal here, so nothing was checked about
		// what ctrl-C does.
		t.Skipf("cannot record on this system, so nothing was checked about ctrl-C "+
			"giving up on the line rather than the program: %v", err)
	}
	drawn := stripEscapes(string(tr.Bytes()))

	if strings.Contains(drawn, "error:") {
		t.Errorf("the example reported an error after ctrl-C\ndrawn: %s", drawn)
	}
	// The statement typed after the interrupt has to have run, which is the
	// proof that the prompt came back rather than the program ending.
	if !strings.Contains(drawn, "ran 1 line(s): select after;") {
		t.Errorf("the statement after the interrupt did not run\ndrawn: %s", drawn)
	}
	// And the abandoned half must not be carried into it.
	if strings.Contains(drawn, "half_typed select after;") {
		t.Errorf("the abandoned statement was kept\ndrawn: %s", drawn)
	}
}

// TestReleaseNeedsAFile checks the two cases where Release does not call fn:
// an output that is not a file, which leaves nothing to give to another
// program, and a closed Session.
func TestReleaseNeedsAFile(t *testing.T) {
	t.Parallel()
	called := false
	fn := func(*os.File) error {
		called = true
		return nil
	}

	s, err := New(WithStdin(strings.NewReader("")), WithStdout(&bytes.Buffer{}), WithStderr(io.Discard))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Release(fn); !errors.Is(err, ErrNotAFile) {
		t.Errorf("Release with a buffer for the output returned %v, want ErrNotAFile", err)
	}

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = r.Close()
		_ = w.Close()
	})
	s, err = New(WithStdin(strings.NewReader("")), WithStdout(w), WithStderr(io.Discard))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := s.Release(fn); !errors.Is(err, ErrClosed) {
		t.Errorf("Release on a closed Session returned %v, want ErrClosed", err)
	}
	if called {
		t.Error("Release called fn when it had no terminal to give")
	}
}

// TestReleaseGivesTheOutputFile checks that fn gets the file the Session
// writes to, that it gets it after what the Session wrote, and that Release
// returns what fn returned.
func TestReleaseGivesTheOutputFile(t *testing.T) {
	t.Parallel()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	s, err := New(WithStdin(strings.NewReader("")), WithStdout(w), WithStderr(io.Discard))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(s, "before|"); err != nil {
		t.Fatal(err)
	}
	failed := errors.New("the pager failed")
	var got *os.File
	err = s.Release(func(tty *os.File) error {
		got = tty
		_, _ = tty.WriteString("child|")
		return fmt.Errorf("running the pager: %w", failed)
	})
	if !errors.Is(err, failed) {
		t.Errorf("Release returned %v, want the error fn returned", err)
	}
	if got != w {
		t.Errorf("fn was given %v, want the file given to WithStdout", got)
	}
	if _, err := io.WriteString(s, "after"); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	if want := "before|child|after"; string(out) != want {
		t.Errorf("the output was %q, want %q", out, want)
	}
}

// TestSizeWithoutATerminal checks that Size gives zero when the output is not
// a terminal, rather than the 80 by 25 that the editor assumes for itself.
func TestSizeWithoutATerminal(t *testing.T) {
	t.Parallel()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = r.Close()
		_ = w.Close()
	})
	for name, out := range map[string]io.Writer{"a buffer": &bytes.Buffer{}, "a pipe": w} {
		s, err := New(WithStdin(strings.NewReader("")), WithStdout(out), WithStderr(io.Discard))
		if err != nil {
			t.Fatal(err)
		}
		if cols, rows := s.Size(); cols != 0 || rows != 0 {
			t.Errorf("Size with %s for the output gave %d by %d, want 0 by 0", name, cols, rows)
		}
	}
}

// TestBashExampleEchoesAndRemembers drives the bash example under a terminal.
// Each line comes back as it was typed and goes into the history file. A
// quote left open carries the line on to a second row, as in bash. The words
// are drawn in color.
func TestBashExampleEchoesAndRemembers(t *testing.T) {
	t.Parallel()
	bin := exampleBinary(t)
	if out, err := exec.Command("go", "build", "-o", bin, "./_examples/bash").CombinedOutput(); err != nil {
		t.Fatalf("building the example: %v\n%s", err, out)
	}
	dir := t.TempDir()
	// An empty inputrc in the home of the recording, so that the user's file
	// search stops there and never reaches /etc/inputrc.
	if err := os.WriteFile(filepath.Join(dir, ".inputrc"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	tr, err := capture.Record(context.Background(), bin, capture.Session{
		Name: "bash",
		Term: "xterm-256color",
		Dir:  dir,
		Steps: []capture.Step{
			{Send: "ls -l | grep go" + capture.KeyEnter},
			{Send: `echo "two` + capture.KeyEnter},
			{Send: `rows"` + capture.KeyEnter},
			{Send: "exit" + capture.KeyEnter, Wait: 400 * time.Millisecond},
			// Nothing reads this once the example has left.
			{Send: "not reached" + capture.KeyEnter, Wait: 200 * time.Millisecond},
		},
	})
	if err != nil {
		t.Skipf("cannot record on this system, so nothing was checked about the "+
			"bash example: %v", err)
	}
	raw := string(tr.Bytes())
	plain := strings.ReplaceAll(stripEscapes(raw), "\r\n", "\n")

	// Once as it was typed, and once as the example printed it back.
	if n := strings.Count(plain, "ls -l | grep go"); n < 2 {
		t.Errorf("the line shows %d times, want it typed and printed back.\nWhat it wrote:\n%s", n, plain)
	}
	// The terminal can echo a line that nobody reads, so it can show once.
	// The example would have drawn it and printed it back.
	if n := strings.Count(plain, "not reached"); n > 1 {
		t.Errorf("the example read a line after exit.\nWhat it wrote:\n%s", plain)
	}
	// The second row was drawn after the continuation marker, and printed
	// back without it.
	if !strings.Contains(plain, `> rows"`) {
		t.Errorf("the second row was never drawn after the continuation marker.\nWhat it wrote:\n%s", plain)
	}
	if !strings.Contains(plain, "\necho \"two\nrows\"\n") {
		t.Errorf("the two rows were never printed back as one line.\nWhat it wrote:\n%s", plain)
	}
	// A word drawn in color has a color sequence just in front of it.
	for _, word := range []string{"ls", "grep", "echo", `"two`} {
		if !strings.Contains(raw, "m"+word) {
			t.Errorf("%q was never drawn with a color in front of it", word)
		}
	}

	saved, err := os.ReadFile(filepath.Join(dir, "rline_example_bash_history"))
	if err != nil {
		t.Fatalf("the example wrote no history file: %v", err)
	}
	for _, want := range []string{"ls -l | grep go", `echo "two`, `rows"`, "exit"} {
		if !strings.Contains(string(saved), want) {
			t.Errorf("the history file holds %q, want %q in it", string(saved), want)
		}
	}
}

// TestBashExampleKeys drives the bash example with readline's keys: emacs
// keys by default, vi keys when the user's inputrc sets editing-mode vi, and
// a macro from the inputrc in a $if Bash section, as bash would read it. A
// line of the inputrc that cannot be parsed is printed (D50, D108).
func TestBashExampleKeys(t *testing.T) {
	t.Parallel()
	bin := exampleBinary(t)
	if out, err := exec.Command("go", "build", "-o", bin, "./_examples/bash").CombinedOutput(); err != nil {
		t.Fatalf("building the example: %v\n%s", err, out)
	}
	for _, test := range []struct {
		name, inputrc, keys, want, notice string
	}{
		{"emacs", "", "bc" + capture.CtrlA + "a", "abc", ""},
		{"vi", "set editing-mode vi\n", "one two" + capture.KeyEscape + "0dw", "two", ""},
		{
			"inputrc",
			"$if Bash\n\"\\C-xa\": \"echo from inputrc\"\n$endif\nset no-such-thing on\n",
			"\x18a", "echo from inputrc",
			// The user's file is ~/.inputrc, and the line names a variable
			// that readline does not have, which bash 5.3 reports in these
			// words (D108).
			"/.inputrc: line 4: no-such-thing: unknown variable name",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, ".inputrc"), []byte(test.inputrc), 0o600); err != nil {
				t.Fatal(err)
			}
			tr, err := capture.Record(context.Background(), bin, capture.Session{
				Name: "bash-" + test.name,
				Term: "xterm-256color",
				Dir:  dir,
				Steps: []capture.Step{
					{Send: test.keys},
					{Send: capture.KeyEnter, Wait: 300 * time.Millisecond},
					{Send: "exit" + capture.KeyEnter, Wait: 300 * time.Millisecond},
				},
			})
			if err != nil {
				t.Skipf("cannot record on this system, so the keys of the bash "+
					"example were not checked: %v", err)
			}
			plain := strings.ReplaceAll(stripEscapes(string(tr.Bytes())), "\r\n", "\n")
			if !strings.Contains(plain, "\n"+test.want+"\n") {
				t.Errorf("the example never printed back %q.\nWhat it wrote:\n%s", test.want, plain)
			}
			if test.notice != "" && !strings.Contains(plain, test.notice) {
				t.Errorf("the example never said %q.\nWhat it wrote:\n%s", test.notice, plain)
			}
			if test.notice == "" && strings.Contains(plain, "inputrc:") {
				t.Errorf("the example printed a notice for an inputrc with nothing to say.\nWhat it wrote:\n%s", plain)
			}
		})
	}
}

// TestBashExampleTests runs the tests of the bash example's highlighter.
// "./..." leaves out the folders under _examples, so this is what runs them
// in CI.
func TestBashExampleTests(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("the tests of the bash example were not run, because -short was given")
	}
	if out, err := exec.Command("go", "test", "-count=1", "./_examples/bash").CombinedOutput(); err != nil {
		t.Fatalf("the tests of the bash example failed: %v\n%s", err, out)
	}
}

// TestWriteToAPipeChangesNothing checks that what a program writes through a
// Session reaches a pipe unchanged, with its control bytes and its color
// sequences (D57). Before D57, "a\x1b[31mred\x1b[0mb" came out as "aredb".
func TestWriteToAPipeChangesNothing(t *testing.T) {
	t.Parallel()
	const text = "a\x1b[31mred\x1b[0mb\x01\x02\x0e\x1ac\n"
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	s, err := New(WithStdin(strings.NewReader("")), WithStdout(w), WithStderr(io.Discard))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Write([]byte(text)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.WriteString(text); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	if want := text + text; string(out) != want {
		t.Errorf("the pipe got %q, want %q", out, want)
	}
}

// TestWriteToATerminalKeepsTheFilter checks that a terminal still gets
// isocline's filter (D57): the control bytes that a terminal cannot use are
// dropped, and so are the color sequences when color is off. A writer that is
// not a file counts as a terminal.
func TestWriteToATerminalKeepsTheFilter(t *testing.T) {
	t.Parallel()
	const text = "a\x1b[31mred\x1b[0mb\x01\x02\x0e\x1ac\n"
	for _, test := range []struct {
		name  string
		color bool
		want  string
	}{
		{"with color", true, "a\x1b[31mred\x1b[0mbc\n"},
		{"without color", false, "aredbc\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer
			s, err := New(WithStdin(strings.NewReader("")), WithStdout(&out), WithStderr(io.Discard), WithColor(test.color))
			if err != nil {
				t.Fatal(err)
			}
			// The reset that a new terminal starts with goes out first.
			if _, err := s.WriteString(""); err != nil {
				t.Fatal(err)
			}
			before := out.Len()
			if _, err := s.Write([]byte(text)); err != nil {
				t.Fatal(err)
			}
			if got := out.String()[before:]; got != test.want {
				t.Errorf("the terminal got %q, want %q", got, test.want)
			}
		})
	}
}

// recordHandler is a log/slog handler that keeps every record it is given.
type recordHandler struct {
	mu      sync.Mutex
	records []slog.Record
}

// Enabled satisfies slog.Handler.
func (h *recordHandler) Enabled(context.Context, slog.Level) bool { return true }

// Handle satisfies slog.Handler.
func (h *recordHandler) Handle(_ context.Context, r slog.Record) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.records = append(h.records, r.Clone())
	return nil
}

// WithAttrs satisfies slog.Handler.
func (h *recordHandler) WithAttrs([]slog.Attr) slog.Handler { return h }

// WithGroup satisfies slog.Handler.
func (h *recordHandler) WithGroup(string) slog.Handler { return h }

// find returns the records with the message msg, and the attribute key of
// each as a string.
func (h *recordHandler) find(msg, key string) ([]slog.Record, []string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	var recs []slog.Record
	var values []string
	for _, r := range h.records {
		if r.Message != msg {
			continue
		}
		v := ""
		r.Attrs(func(a slog.Attr) bool {
			if a.Key == key {
				v = a.Value.String()
			}
			return true
		})
		recs, values = append(recs, r), append(values, v)
	}
	return recs, values
}

// loggedSession returns a Session that reads keys and logs to a
// recordHandler, as WithLogger sets it up. It has no terminal controller, so
// Password reads through the decoder, as it does on Windows.
func loggedSession(t *testing.T, keys string) (*Session, *recordHandler) {
	t.Helper()
	ev, _ := feedEnv(t, keys, feedOpts{})
	h := &recordHandler{}
	sl := &sessionLog{l: slog.New(h)}
	ev.keys.src = logReader{src: ev.keys.src, logger: sl}
	ev.term.out = logWriter{w: ev.term.out, logger: sl}
	return &Session{env: ev, canEdit: true, logger: sl}, h
}

// TestLogRecordsTheSession checks the records that WithLogger gives its
// handler (D54): each byte read and each write at debug level, and the line
// at info level.
func TestLogRecordsTheSession(t *testing.T) {
	t.Parallel()
	s, h := loggedSession(t, "ab"+kEnter)
	line, err := s.ReadLine("> ")
	if err != nil || line != "ab" {
		t.Fatalf("ReadLine gave %q, %v, want %q", line, err, "ab")
	}
	reads, bytes := h.find(LogRead, LogBytes)
	if got, want := strings.Join(bytes, ""), "ab"+kEnter; got != want {
		t.Errorf("the reads recorded %q, want %q", got, want)
	}
	for _, r := range reads {
		if r.Level != slog.LevelDebug {
			t.Errorf("a read is at level %v, want debug", r.Level)
		}
	}
	writes, written := h.find(LogWrite, LogBytes)
	if !strings.Contains(strings.Join(written, ""), "> ") {
		t.Errorf("the writes recorded %q, which holds no prompt", written)
	}
	for _, r := range writes {
		if r.Level != slog.LevelDebug {
			t.Errorf("a write is at level %v, want debug", r.Level)
		}
	}
	lines, texts := h.find(LogLine, LogText)
	if len(lines) != 1 || texts[0] != "ab" || lines[0].Level != slog.LevelInfo {
		t.Errorf("the lines recorded are %q, want one line %q at info level", texts, "ab")
	}
}

// TestLogRecordsTheEndOfTheInput checks the record of an interrupted line and
// of the end of the input (D54).
func TestLogRecordsTheEndOfTheInput(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		keys string
		msg  string
	}{
		{"ab\x03", LogInterrupted},
		{kCtrlD, LogEndOfInput},
	} {
		s, h := loggedSession(t, test.keys)
		if _, err := s.ReadLine("> "); err == nil {
			t.Fatalf("ReadLine of %q gave no error", test.keys)
		}
		if recs, _ := h.find(test.msg, ""); len(recs) != 1 || recs[0].Level != slog.LevelInfo {
			t.Errorf("%q recorded %d records %q, want one at info level", test.keys, len(recs), test.msg)
		}
		if recs, _ := h.find(LogLine, ""); len(recs) != 0 {
			t.Errorf("%q recorded a line", test.keys)
		}
	}
}

// TestPasswordStaysOutOfTheLog checks that what Password reads reaches no
// record, on the path that reads through the decoder and so through the log,
// which is the one that Windows takes (backlog 5). A record says that a
// password was read.
func TestPasswordStaysOutOfTheLog(t *testing.T) {
	t.Parallel()
	s, h := loggedSession(t, "secret"+kEnter+"x"+kEnter)
	pw, err := s.Password("password: ")
	if err != nil || pw != "secret" {
		t.Fatalf("Password gave %q, %v, want %q", pw, err, "secret")
	}
	if recs, _ := h.find(LogRead, ""); len(recs) != 0 {
		t.Errorf("Password recorded %d reads", len(recs))
	}
	recs, _ := h.find(LogPassword, "")
	if len(recs) != 1 || recs[0].NumAttrs() != 0 {
		t.Errorf("there are %d password records, want one with no attributes", len(recs))
	}
	for _, r := range h.records {
		r.Attrs(func(a slog.Attr) bool {
			if strings.Contains(a.Value.String(), "secret") {
				t.Errorf("the record %q holds the password: %q", r.Message, a.Value.String())
			}
			return true
		})
	}
	// The log records what is read again after the password.
	if line, err := s.ReadLine("> "); err != nil || line != "x" {
		t.Fatalf("ReadLine after the password gave %q, %v", line, err)
	}
	if _, bytes := h.find(LogRead, LogBytes); strings.Join(bytes, "") != "x"+kEnter {
		t.Errorf("the reads after the password recorded %q, want %q", bytes, "x"+kEnter)
	}
}

// settableOptions are the options that Set takes, as D141 lists them, and
// the two of D157.
var settableOptions = []string{
	"WithCompleter", "WithHighlighter", "WithHinter", "WithHistory",
	"WithHistoryControl", "WithHistoryDuplicates", "WithHistoryFile",
	"WithHistoryFileLimit", "WithHistoryFileMode", "WithHistoryFilter",
	"WithHistoryHint", "WithHistoryLimit", "WithManualHistory", "WithPrompt",
}

// everyOption returns an Option made by each option function of the
// package, by the name of the function.
func everyOption() map[string]Option {
	return map[string]Option{
		"WithStdout":                 WithStdout(io.Discard),
		"WithStderr":                 WithStderr(io.Discard),
		"WithStdin":                  WithStdin(strings.NewReader("")),
		"WithPrompt":                 WithPrompt("$ ", ""),
		"WithTerminal":               WithTerminal(newFakeTerminal()),
		"WithWrapMark":               WithWrapMark(false),
		"WithHistoryFile":            WithHistoryFile("history"),
		"WithHistoryFileMode":        WithHistoryFileMode(0o640),
		"WithHistoryLimit":           WithHistoryLimit(3),
		"WithHistoryFileLimit":       WithHistoryFileLimit(2),
		"WithHistoryControl":         WithHistoryControl(HistoryIgnoreBoth),
		"WithHistoryFilter":          WithHistoryFilter(func(string, string) bool { return true }),
		"WithHistoryDuplicates":      WithHistoryDuplicates(true),
		"WithManualHistory":          WithManualHistory(true),
		"WithHistory":                WithHistory(false),
		"WithHighlighter":            WithHighlighter(HighlighterFunc(func(*LineStyle) {})),
		"WithCompleter":              WithCompleter(CompleterFunc(func(*Completion, string) {})),
		"WithContinue":               WithContinue(func(string) bool { return false }),
		"WithRowPrompt":              WithRowPrompt(func(string) string { return "" }),
		"WithColor":                  WithColor(false),
		"WithBeep":                   WithBeep(false),
		"WithMultiline":              WithMultiline(false),
		"WithMultilineEOL":           WithMultilineEOL(0),
		"WithBraceMatching":          WithBraceMatching(false),
		"WithBraceInsertion":         WithBraceInsertion(false),
		"WithUserInputrc":            WithUserInputrc(true),
		"WithInputrcFile":            WithInputrcFile("inputrc"),
		"WithInputrcLines":           WithInputrcLines([]string{"set bell-style none"}),
		"WithViMode":                 WithViMode(true),
		"WithAppName":                WithAppName("app"),
		"WithHints":                  WithHints(false),
		"WithInlineHelp":             WithInlineHelp(false),
		"WithMultilineIndent":        WithMultilineIndent(false),
		"WithKeepInterrupted":        WithKeepInterrupted(true),
		"WithManualInterruptNewline": WithManualInterruptNewline(true),
		"WithCompletionMenu":         WithCompletionMenu(true),
		"WithAutoTab":                WithAutoTab(true),
		"WithHintDelay":              WithHintDelay(time.Second),
		"WithHinter":                 WithHinter(HistoryHint),
		"WithHistoryHint":            WithHistoryHint(true),
		"WithMatchPairs":             WithMatchPairs("()"),
		"WithAutoPairs":              WithAutoPairs("()"),
		"WithLogger":                 WithLogger(slog.DiscardHandler),
		"WithCommand":                WithCommand("my-command", CommandFunc(func(*Line) {})),
	}
}

// TestEveryOptionIsNamedForItsFunction checks that each function of
// rline.go that returns an Option gives the Option its own name, which an
// error of Set names (D141), and that everyOption holds every such
// function.
func TestEveryOptionIsNamedForItsFunction(t *testing.T) {
	t.Parallel()
	f, err := parser.ParseFile(token.NewFileSet(), "rline.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var funcs []string
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || fn.Type.Results == nil || len(fn.Type.Results.List) != 1 {
			continue
		}
		if id, ok := fn.Type.Results.List[0].Type.(*ast.Ident); !ok || id.Name != "Option" || !ast.IsExported(fn.Name.Name) {
			continue
		}
		funcs = append(funcs, fn.Name.Name)
		ret, ok := fn.Body.List[len(fn.Body.List)-1].(*ast.ReturnStmt)
		if !ok || len(ret.Results) != 1 {
			t.Errorf("%s does not end with one return", fn.Name.Name)
			continue
		}
		call, ok := ret.Results[0].(*ast.CallExpr)
		if !ok || len(call.Args) == 0 {
			t.Errorf("%s does not return a call of option or settableOption", fn.Name.Name)
			continue
		}
		lit, ok := call.Args[0].(*ast.BasicLit)
		switch {
		case !ok:
			t.Errorf("%s names its Option with something that is not a string literal", fn.Name.Name)
		case lit.Value != `"`+fn.Name.Name+`"`:
			t.Errorf("%s names its Option %s", fn.Name.Name, lit.Value)
		}
	}
	all := everyOption()
	if got := slices.Sorted(maps.Keys(all)); !slices.Equal(got, slices.Sorted(slices.Values(funcs))) {
		t.Errorf("everyOption holds %q, and rline.go has %q", got, slices.Sorted(slices.Values(funcs)))
	}
	for name, o := range all {
		if o.name != name {
			t.Errorf("%s makes an Option called %q", name, o.name)
		}
	}
}

// TestSetTakesTheOptionsOfD141 checks that Set takes each option that D141
// lists, and refuses every other option with ErrNotSettable and its name.
func TestSetTakesTheOptionsOfD141(t *testing.T) {
	t.Parallel()
	for name, o := range everyOption() {
		p := newHistoryPrompt(t)
		err := p.Set(o)
		if slices.Contains(settableOptions, name) {
			if err != nil {
				t.Errorf("Set(%s) = %v, want nil", name, err)
			}
			continue
		}
		if !errors.Is(err, ErrNotSettable) || !strings.Contains(err.Error(), name) {
			t.Errorf("Set(%s) = %v, want %v that names the option", name, err, ErrNotSettable)
		}
	}
}

// TestSetChangesNothingWhenItRefuses checks that Set looks at every option
// before it applies one, so that an option it refuses leaves the options
// before it unapplied, and that the error names each option it refuses
// (D141).
func TestSetChangesNothingWhenItRefuses(t *testing.T) {
	t.Parallel()
	p := newHistoryPrompt(t, WithHistoryLimit(5))
	for _, line := range []string{"one", "two", "three", "four", "five"} {
		p.AddHistory(line)
	}
	err := p.Set(WithHistoryLimit(2), WithColor(false), WithPrompt("$ ", ""), WithStdout(io.Discard))
	if !errors.Is(err, ErrNotSettable) {
		t.Fatalf("Set = %v, want %v", err, ErrNotSettable)
	}
	if want := "changing WithColor, WithStdout after New: not settable"; err.Error() != want {
		t.Errorf("Set = %q, want %q", err, want)
	}
	if got := len(p.History()); got != 5 {
		t.Errorf("the history holds %d entries after the refusal, want 5", got)
	}
	if p.env.promptMarker != DefaultPromptMarker {
		t.Errorf("the marker is %q after the refusal, want %q", p.env.promptMarker, DefaultPromptMarker)
	}
	// The zero Option changes nothing, in Set and in New.
	if err := p.Set(Option{}); err != nil {
		t.Errorf("Set of the zero Option = %v, want nil", err)
	}
	if _, err := New(WithStdin(strings.NewReader("")), WithStdout(io.Discard), Option{}); err != nil {
		t.Errorf("New with the zero Option: %v", err)
	}
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	if err := p.Set(WithHistoryLimit(2)); !errors.Is(err, ErrClosed) {
		t.Errorf("Set after Close = %v, want %v", err, ErrClosed)
	}
}

// TestSetChangesTheHistoryAsNewDoes checks that each option that changes
// the history has the same effect through Set as through New (D141). One
// Session gets the options in New, and the other in Set, and then both take
// the same lines. Both histories, both files and the settings of both must
// be the same.
func TestSetChangesTheHistoryAsNewDoes(t *testing.T) {
	t.Parallel()
	drop := WithHistoryFilter(func(line, _ string) bool { return line != "drop" })
	for _, tc := range []struct {
		name string
		opts []Option
	}{
		{"a limit", []Option{WithHistoryLimit(3)}},
		{"a limit of zero", []Option{WithHistoryLimit(0)}},
		{"no limit", []Option{WithHistoryLimit(NoHistoryLimit)}},
		{"the history off", []Option{WithHistory(false)}},
		{"a file limit", []Option{WithHistoryFileLimit(2)}},
		{"a file limit of zero", []Option{WithHistoryFileLimit(0)}},
		{"ignoreboth", []Option{WithHistoryControl(HistoryIgnoreBoth)}},
		{"erasedups", []Option{WithHistoryControl(HistoryEraseDups)}},
		{"a filter", []Option{drop}},
		{"duplicates", []Option{WithHistoryDuplicates(true)}},
		{"manual", []Option{WithManualHistory(true)}},
		{"a file mode", []Option{WithHistoryFileMode(0o640)}},
		{"the four of usql", []Option{
			WithHistoryLimit(4), WithHistoryFileLimit(2), WithHistoryControl(HistoryIgnoreDups), drop,
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			byNew := newHistoryPrompt(t, append([]Option{WithHistoryFile(filepath.Join(dir, "new"))}, tc.opts...)...)
			bySet := newHistoryPrompt(t, WithHistoryFile(filepath.Join(dir, "set")))
			if err := bySet.Set(tc.opts...); err != nil {
				t.Fatal(err)
			}
			for _, p := range []*Prompt{byNew, bySet} {
				for _, line := range []string{"one", " secret", "two", "two", "drop", "one", "three"} {
					p.AddHistory(line)
				}
				if err := p.SaveHistory(); err != nil {
					t.Fatal(err)
				}
			}
			if a, b := oldestFirst(byNew), oldestFirst(bySet); !slices.Equal(a, b) {
				t.Errorf("the history is %q through New and %q through Set", a, b)
			}
			a, b := byNew.env.history, bySet.env.history
			if a.max != b.max || a.mode != b.mode || a.allowDuplicates != b.allowDuplicates ||
				a.fileLimited != b.fileLimited || (a.fileLimited && a.fileMax != b.fileMax) ||
				a.control != b.control || a.everyLine != b.everyLine || (a.filter == nil) != (b.filter == nil) ||
				byNew.env.manualHistory != bySet.env.manualHistory {
				t.Errorf("the settings differ: through New %+v, manual %t, and through Set %+v, manual %t",
					*a, byNew.env.manualHistory, *b, bySet.env.manualHistory)
			}
			fa, errA := os.ReadFile(filepath.Join(dir, "new"))
			fb, errB := os.ReadFile(filepath.Join(dir, "set"))
			if errA != nil || errB != nil {
				t.Fatal(errA, errB)
			}
			if !bytes.Equal(fa, fb) {
				t.Errorf("the file holds %q through New and %q through Set", fa, fb)
			}
			ia, errA := os.Stat(filepath.Join(dir, "new"))
			ib, errB := os.Stat(filepath.Join(dir, "set"))
			if errA != nil || errB != nil {
				t.Fatal(errA, errB)
			}
			if ia.Mode() != ib.Mode() {
				t.Errorf("the file has the mode %v through New and %v through Set", ia.Mode(), ib.Mode())
			}
		})
	}
}

// TestSetLowersTheLimitAsBash checks that a lower limit drops the oldest
// entries, and that a higher limit does not bring them back, as bash does
// when HISTSIZE changes (D141). bash 5.3.20 on Linux amd64 ran on
// 2026-12-03 as bash --norc --noprofile -c, with set -o history, an empty
// HISTFILE and HISTSIZE=10. After history -s with l1 to l5, HISTSIZE=2 left
// l4 and l5, and HISTSIZE=10 with history -s l6 then gave l4, l5 and l6.
// After history -s with l1 to l3, HISTSIZE=0 left none, and HISTSIZE=10
// with history -s l4 gave l4.
func TestSetLowersTheLimitAsBash(t *testing.T) {
	t.Parallel()
	set := func(t *testing.T, p *Prompt, limit int) {
		t.Helper()
		if err := p.Set(WithHistoryLimit(limit)); err != nil {
			t.Fatal(err)
		}
	}
	p := newHistoryPrompt(t, WithHistoryLimit(10), WithHistoryDuplicates(true))
	for _, line := range []string{"l1", "l2", "l3", "l4", "l5"} {
		p.AddHistory(line)
	}
	set(t, p, 2)
	if got, want := oldestFirst(p), []string{"l4", "l5"}; !slices.Equal(got, want) {
		t.Errorf("at a limit of 2 the history holds %q, want %q", got, want)
	}
	set(t, p, 10)
	p.AddHistory("l6")
	if got, want := oldestFirst(p), []string{"l4", "l5", "l6"}; !slices.Equal(got, want) {
		t.Errorf("back at 10 the history holds %q, want %q", got, want)
	}

	p = newHistoryPrompt(t, WithHistoryLimit(10), WithHistoryDuplicates(true))
	for _, line := range []string{"l1", "l2", "l3"} {
		p.AddHistory(line)
	}
	set(t, p, 0)
	if got := oldestFirst(p); len(got) != 0 {
		t.Errorf("at a limit of 0 the history holds %q, want none", got)
	}
	set(t, p, 10)
	p.AddHistory("l4")
	if got, want := oldestFirst(p), []string{"l4"}; !slices.Equal(got, want) {
		t.Errorf("back at 10 the history holds %q, want %q", got, want)
	}
}

// TestSetTurnsTheHistoryOnWithItsFile checks that a limit above zero, given
// to a history that held nothing, reads the history file as New reads it,
// so that the next save keeps what the file held (D141).
func TestSetTurnsTheHistoryOnWithItsFile(t *testing.T) {
	t.Parallel()
	name := filepath.Join(t.TempDir(), "history")
	if err := os.WriteFile(name, []byte("a\nb\nc\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	p := newHistoryPrompt(t, WithHistoryFile(name), WithHistoryLimit(0))
	if got := oldestFirst(p); len(got) != 0 {
		t.Fatalf("with a limit of 0 the history holds %q", got)
	}
	if err := p.Set(WithHistoryLimit(2)); err != nil {
		t.Fatal(err)
	}
	if got, want := oldestFirst(p), []string{"b", "c"}; !slices.Equal(got, want) {
		t.Errorf("at a limit of 2 the history holds %q, want %q, as New reads the file", got, want)
	}
	if err := p.HistoryErr(); err != nil {
		t.Errorf("HistoryErr = %v", err)
	}
	p.AddHistory("d")
	if err := p.SaveHistory(); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(name); err != nil || string(b) != "c\nd\n" {
		t.Errorf("the file holds %q, %v, want %q", b, err, "c\nd\n")
	}
}

// TestSetReadsAnotherHistoryFile checks that WithHistoryFile in Set reads
// the file as New reads it when the name is another, with the limit that Set
// is given, and that the name in place changes nothing (D141).
func TestSetReadsAnotherHistoryFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	if err := os.WriteFile(a, []byte("a1\na2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(b, []byte("b1\nb2\nb3\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	p := newHistoryPrompt(t, WithHistoryFile(a))
	p.AddHistory("x")
	if err := p.Set(WithHistoryFile(a), WithHistoryControl(0)); err != nil {
		t.Fatal(err)
	}
	if got, want := oldestFirst(p), []string{"a1", "a2", "x"}; !slices.Equal(got, want) {
		t.Errorf("with the same file the history holds %q, want %q", got, want)
	}
	if err := p.Set(WithHistoryFile(b), WithHistoryLimit(2)); err != nil {
		t.Fatal(err)
	}
	byNew := newHistoryPrompt(t, WithHistoryFile(b), WithHistoryLimit(2))
	if got, want := oldestFirst(p), oldestFirst(byNew); !slices.Equal(got, want) || !slices.Equal(got, []string{"b2", "b3"}) {
		t.Errorf("with another file the history holds %q, and New gives %q, want %q", got, want, []string{"b2", "b3"})
	}
	p.AddHistory("y")
	if err := p.SaveHistory(); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(b); err != nil || string(got) != "b3\ny\n" {
		t.Errorf("the new file holds %q, %v, want %q", got, err, "b3\ny\n")
	}
	if got, err := os.ReadFile(a); err != nil || string(got) != "a1\na2\n" {
		t.Errorf("the old file holds %q, %v, want it as it was", got, err)
	}
}

// TestSetChangesThePromptTheCompleterAndTheHighlighter checks that WithPrompt,
// WithCompleter and WithHighlighter do in Set what SetPrompt, SetCompleter
// and SetHighlighter do, and that Set leaves each of them alone when it is
// not given (D141).
func TestSetChangesThePromptTheCompleterAndTheHighlighter(t *testing.T) {
	t.Parallel()
	completeRan, highlightRan := false, false
	p := newHistoryPrompt(t)
	p.env.highlighted = highlighted{text: "old", ok: true}
	if err := p.Set(WithHistoryLimit(3)); err != nil {
		t.Fatal(err)
	}
	if p.env.completions.completer != nil || p.env.highlighter != nil || !p.env.highlighted.ok {
		t.Error("Set of the history changed the completer or the highlighter")
	}
	if p.env.promptMarker != DefaultPromptMarker || p.env.cpromptMarker != DefaultPromptMarker {
		t.Errorf("Set of the history changed the markers to %q and %q", p.env.promptMarker, p.env.cpromptMarker)
	}
	err := p.Set(
		WithPrompt("$ ", ""),
		WithCompleter(CompleterFunc(func(*Completion, string) { completeRan = true })),
		WithHighlighter(HighlighterFunc(func(*LineStyle) { highlightRan = true })),
	)
	if err != nil {
		t.Fatal(err)
	}
	if p.env.promptMarker != "$ " || p.env.cpromptMarker != "$ " {
		t.Errorf("the markers are %q and %q, want %q for both", p.env.promptMarker, p.env.cpromptMarker, "$ ")
	}
	if p.env.highlighted.ok {
		t.Error("the new highlighter is told what the old one was handed")
	}
	if p.env.completions.completer == nil || p.env.highlighter == nil {
		t.Fatal("Set did not give the completer or the highlighter")
	}
	p.env.completions.completer.Complete(&Completion{}, "")
	p.env.highlighter.Highlight(&LineStyle{})
	if !completeRan || !highlightRan {
		t.Errorf("the completer ran: %t, the highlighter ran: %t, want both", completeRan, highlightRan)
	}
	if err := p.Set(WithPrompt("a", "b")); err != nil {
		t.Fatal(err)
	}
	if p.env.promptMarker != "a" || p.env.cpromptMarker != "b" {
		t.Errorf("WithPrompt gave %q and %q, want %q and %q", p.env.promptMarker, p.env.cpromptMarker, "a", "b")
	}
	if p.env.highlighter == nil || p.env.completions.completer == nil {
		t.Error("WithPrompt took away the completer or the highlighter")
	}
}

// TestSetFromRunAtPrompt checks that Set, called from the function of
// RunAtPrompt while ReadLine waits for a key on another goroutine, changes
// the history for the line that is read (D141). go test -race holds that
// this is safe.
func TestSetFromRunAtPrompt(t *testing.T) {
	f := newFakeTerminal()
	p := newHostSession(t, f)
	done := make(chan string, 1)
	go func() {
		line, _ := p.ReadLine("$ ")
		done <- line
	}()
	f.typed(t, "ab")
	ran := make(chan error, 1)
	p.RunAtPrompt(func(io.Writer) error {
		ran <- p.Set(WithManualHistory(true), WithHistoryControl(HistoryIgnoreSpace))
		return nil
	})
	select {
	case err := <-ran:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("what RunAtPrompt asked for did not run")
	}
	f.typed(t, "\r")
	if line := <-done; line != "ab" {
		t.Fatalf("ReadLine gave %q, want %q", line, "ab")
	}
	if got := p.History(); len(got) != 0 {
		t.Errorf("the history holds %q, want nothing with WithManualHistory", got)
	}
}

// TestSetChangesTheKeysWhileALineIsRead checks that a lower limit, given
// to Set from the function of RunAtPrompt, reaches the history that the
// keys walk in the line that is read (D141). Up then finds only the newest
// entry.
func TestSetChangesTheKeysWhileALineIsRead(t *testing.T) {
	f := newFakeTerminal()
	p := newHostSession(t, f)
	p.AddHistory("one")
	p.AddHistory("two")
	done := make(chan string, 1)
	go func() {
		line, _ := p.ReadLine("$ ")
		done <- line
	}()
	f.typed(t, "a")
	ran := make(chan error, 1)
	p.RunAtPrompt(func(io.Writer) error {
		ran <- p.Set(WithHistoryLimit(1))
		return nil
	})
	select {
	case err := <-ran:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("what RunAtPrompt asked for did not run")
	}
	f.typed(t, "\x1b[A", "\x1b[A", "\r")
	if line := <-done; line != "two" {
		t.Errorf("Up twice gave %q, want %q, the one entry that the limit keeps", line, "two")
	}
}

// TestSetKeepsWhatItIsNotGiven checks that Set changes only the settings
// of the options that it is given, and keeps every other one as New set it
// (D141).
func TestSetKeepsWhatItIsNotGiven(t *testing.T) {
	t.Parallel()
	name := filepath.Join(t.TempDir(), "history")
	p := newHistoryPrompt(t,
		WithHistoryFile(name), WithHistoryLimit(3), WithHistoryFileLimit(2),
		WithHistoryControl(HistoryIgnoreDups), WithHistoryFilter(func(string, string) bool { return true }),
		WithHistoryDuplicates(true), WithManualHistory(true), WithHistoryFileMode(0o640),
	)
	for _, line := range []string{"one", "two", "three"} {
		p.AddHistory(line)
	}
	before := *p.env.history
	if err := p.Set(WithPrompt("$ ", "")); err != nil {
		t.Fatal(err)
	}
	if err := p.Set(WithHistory(true)); err != nil {
		t.Fatal(err)
	}
	h := p.env.history
	if h.name != before.name || h.max != before.max || h.mode != before.mode ||
		h.allowDuplicates != before.allowDuplicates || h.fileLimited != before.fileLimited ||
		h.fileMax != before.fileMax || h.control != before.control || h.everyLine != before.everyLine ||
		h.filter == nil || !p.env.manualHistory {
		t.Errorf("the history was %+v and is %+v, manual %t", before, *h, p.env.manualHistory)
	}
	if got, want := oldestFirst(p), []string{"one", "two", "three"}; !slices.Equal(got, want) {
		t.Errorf("the history holds %q, want %q", got, want)
	}
}

// TestPaletteIsWhatRlineWrites checks that Palette gives the colors that
// rline writes: those it found for the terminal, and ansi.PaletteMono when it
// writes no color (D140). For a writer that is not a file, the markup that
// the Session writes must hold a sequence of color exactly when the palette
// is not ansi.PaletteMono.
func TestPaletteIsWhatRlineWrites(t *testing.T) {
	file, err := os.Create(filepath.Join(t.TempDir(), "out"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = file.Close() })
	for _, tc := range []struct {
		name      string
		colorterm string
		noColor   string
		opts      []Option
		want      ansi.Palette
	}{
		{"truecolor", "truecolor", "", nil, ansi.PaletteTrueColor},
		{"256 colors", "256color", "", nil, ansi.PaletteANSI256},
		{"color off", "truecolor", "", []Option{WithColor(false)}, ansi.PaletteMono},
		{"NO_COLOR", "truecolor", "1", nil, ansi.PaletteMono},
		{"a file", "truecolor", "", []Option{WithStdout(file)}, ansi.PaletteMono},
		{"a host", "truecolor", "", []Option{WithTerminal(newFakeTerminal())}, ansi.PaletteANSI256},
		{"a host that says", "truecolor", "", []Option{WithTerminal(paletteTerminal{newFakeTerminal(), ansi.PaletteANSI16})}, ansi.PaletteANSI16},
		{"a host with color off", "truecolor", "", []Option{WithTerminal(newFakeTerminal()), WithColor(false)}, ansi.PaletteMono},
		{"a host and NO_COLOR", "truecolor", "1", []Option{WithTerminal(newFakeTerminal())}, ansi.PaletteMono},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("COLORTERM", tc.colorterm)
			t.Setenv("NO_COLOR", tc.noColor)
			var out bytes.Buffer
			// The input is not a terminal, so the Session does not edit, and
			// still writes to the output.
			p, err := New(append([]Option{WithStdin(strings.NewReader("")), WithStdout(&out)}, tc.opts...)...)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = p.Close() })
			if got := p.Palette(); got != tc.want {
				t.Errorf("Palette = %v, want %v", got, tc.want)
			}
			if p.env.term.out != &out {
				return
			}
			out.Reset()
			if _, err := p.Markup().WriteString("[#d70000]x[/]"); err != nil {
				t.Fatal(err)
			}
			if colored := strings.Contains(out.String(), "\x1b[3"); colored != (tc.want != ansi.PaletteMono) {
				t.Errorf("the markup wrote %q with the palette %v", out.String(), tc.want)
			}
		})
	}
	// A dumb terminal shows no color (D119).
	t.Setenv("COLORTERM", "truecolor")
	t.Setenv("NO_COLOR", "")
	p := newHistoryPrompt(t)
	p.env.setDumb()
	if got := p.Palette(); got != ansi.PaletteMono {
		t.Errorf("on a dumb terminal Palette = %v, want %v", got, ansi.PaletteMono)
	}
	if got := (&Session{}).Palette(); got != ansi.PaletteMono {
		t.Errorf("a Session that New did not make gives %v, want %v", got, ansi.PaletteMono)
	}
}

// endsWithEscape answers as a shell answers for a line that ends with
// backslashes: the line goes on when the last backslash is not escaped by
// the one before it, so when there is an odd number of them.
func endsWithEscape(text string) bool {
	n := len(text) - len(strings.TrimRight(text, `\`))
	return n%2 == 1
}

// TestTheLineContinuationRule checks the rule of D146. Without WithContinue,
// a line continuation character before the cursor at the end of the line
// turns into a newline at Enter, and WithMultilineEOL sets the character or
// turns the rule off. With WithContinue, the text keeps the character, the
// function sees it, and only the function says that the line goes on. hail
// found that bash 5.3.20 ran `echo a\`, Enter, `b` and Enter as one command,
// and read `x=a\\` and Enter as a finished line, where the second backslash
// is escaped.
func TestTheLineContinuationRule(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		opts []Option
		keys []string
		want string
		// seen is what the function of WithContinue is handed, in order.
		seen []string
	}{
		{
			name: "the default character",
			keys: []string{`a\` + "\r", "b\r"},
			want: "a\nb",
		},
		{
			name: "the rule off",
			opts: []Option{WithMultilineEOL(0)},
			keys: []string{`a\` + "\r"},
			want: `a\`,
		},
		{
			name: "a character of two bytes",
			opts: []Option{WithMultilineEOL('¬')},
			keys: []string{"a¬\r", "b\r"},
			want: "a\nb",
		},
		{
			name: "a backslash after another character is set",
			opts: []Option{WithMultilineEOL('¬')},
			keys: []string{`a\` + "\r"},
			want: `a\`,
		},
		{
			name: "a continue function that says the line goes on",
			opts: []Option{WithContinue(endsWithEscape)},
			keys: []string{`echo a\` + "\r", "b\r"},
			want: "echo a\\\nb",
			seen: []string{`echo a\`, "echo a\\\nb"},
		},
		{
			name: "an escaped backslash",
			opts: []Option{WithContinue(endsWithEscape)},
			keys: []string{`x=a\\` + "\r"},
			want: `x=a\\`,
			seen: []string{`x=a\\`},
		},
		{
			// The function says that the line is finished, and the rule
			// does not take its place.
			name: "a continue function that says the line is finished",
			opts: []Option{WithContinue(func(string) bool { return false })},
			keys: []string{`a\` + "\r"},
			want: `a\`,
			seen: []string{`a\`},
		},
		{
			name: "another character with a continue function",
			opts: []Option{WithMultilineEOL('¬'), WithContinue(func(string) bool { return false })},
			keys: []string{"a¬\r"},
			want: "a¬",
			seen: []string{"a¬"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var mu sync.Mutex
			var seen []string
			opts := slices.Clone(tc.opts)
			for i, o := range opts {
				if o.name != "WithContinue" {
					continue
				}
				// The function of the case is wrapped, so that what it is
				// handed is kept.
				cont := tc.opts[i]
				opts[i] = WithContinue(func(text string) bool {
					mu.Lock()
					seen = append(seen, text)
					mu.Unlock()
					c := &config{}
					cont.apply(c)
					return c.cont(text)
				})
			}
			f := newFakeTerminal()
			p := newHostSession(t, f, opts...)
			line, err := readLineFrom(t, p, f, tc.keys...)
			if err != nil || line != tc.want {
				t.Errorf("ReadLine = %q, %v, want %q", line, err, tc.want)
			}
			mu.Lock()
			defer mu.Unlock()
			if !slices.Equal(seen, tc.seen) {
				t.Errorf("the continue function saw %q, want %q", seen, tc.seen)
			}
		})
	}
}
