package readline

import (
	"bufio"
	"encoding/hex"
	"flag"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/xo/inputrc"
	rtext "github.com/xo/rline/internal/text"
	"github.com/xo/rline/key"
)

// update records the corpora again from GNU readline, through the probe that
// tools/build-probe-readline.sh builds. It needs readline 8.3 and its
// headers, so it runs only when asked.
var update = flag.Bool("update", false, "record the corpora again from GNU readline")

const (
	emacsPath = "../../testdata/readline-emacs.txt"
	bindsPath = "../../testdata/readline-binds.txt"
	probePath = "../../.build/probe-readline"
)

// TestMain records the corpora before the tests read them, when -update asks.
func TestMain(m *testing.M) {
	flag.Parse()
	if *update {
		for path, args := range map[string][]string{emacsPath: nil, bindsPath: {"binds"}} {
			out, err := exec.Command(probePath, args...).Output()
			if err != nil {
				panic("running " + probePath + ": " + err.Error() + " (run tools/build-probe-readline.sh)")
			}
			if err := os.WriteFile(path, out, 0o644); err != nil {
				panic(err)
			}
		}
	}
	os.Exit(m.Run())
}

// version is the readline that the corpora come from (D46).
const version = "readline 8.3"

// binding is one key sequence and the command it runs.
type binding struct {
	seq  string
	name string
}

// bindKeymap builds a keymap from bindings.
func bindKeymap(bindings []binding) *Keymap {
	km := NewKeymap()
	for _, b := range bindings {
		km.BindSeq(b.seq, textKeys(b.seq), b.name)
	}
	return km
}

// defaultBindings reads the bindings that the probe dumped for the keymap
// called name.
func defaultBindings(t *testing.T, name string) []binding {
	t.Helper()
	f, err := os.Open(filepath.FromSlash(bindsPath))
	if err != nil {
		t.Fatalf("reading %s: %v (run tools/build-probe-readline.sh, then go test -update)", bindsPath, err)
	}
	defer f.Close()
	var out []binding
	s := bufio.NewScanner(f)
	if !s.Scan() || s.Text() != version {
		t.Fatalf("%s comes from %q, and the tests expect %q", bindsPath, s.Text(), version)
	}
	for s.Scan() {
		if strings.HasPrefix(s.Text(), "command ") {
			continue
		}
		fields := strings.SplitN(s.Text(), " ", 3)
		if len(fields) != 3 {
			t.Fatalf("%s: a binding has three fields: %q", bindsPath, s.Text())
		}
		if fields[0] != name {
			continue
		}
		out = append(out, binding{seq: inputrc.Unescape(fields[2]), name: fields[1]})
	}
	if len(out) == 0 {
		t.Fatalf("%s binds nothing in the keymap %s", bindsPath, name)
	}
	return out
}

// step is one key of a recorded case, and the state readline was in after
// it.
type step struct {
	keys  []byte
	point int
	mark  int
	done  bool
	line  string
	list  []string // the completions readline listed for this key
	// prompt is the prompt that readline showed after the key in place of
	// the program's, as incremental search does.
	prompt string
	// out is what readline wrote to its output stream for the key, as the
	// commands that print write.
	out string
}

// recordedCase is one case of the corpus: its history, the bindings it
// makes, and its steps.
type recordedCase struct {
	name     string
	history  []string
	bindings []binding
	steps    []step
	words    []string // what completion offers, for a case that completes
	rc       []string // lines of an inputrc file that readline read first
}

// readCorpus reads the cases of a corpus, in order.
func readCorpus(t *testing.T, path string) []recordedCase {
	t.Helper()
	f, err := os.Open(filepath.FromSlash(path))
	if err != nil {
		t.Fatalf("reading %s: %v (run tools/build-probe-readline.sh, then go test -update)", path, err)
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	if !s.Scan() || s.Text() != version {
		t.Fatalf("%s comes from %q, and the tests expect %q", path, s.Text(), version)
	}
	var cases []recordedCase
	at := func(name string) *recordedCase {
		if len(cases) == 0 || cases[len(cases)-1].name != name {
			cases = append(cases, recordedCase{name: name})
		}
		return &cases[len(cases)-1]
	}
	var list []string
	for s.Scan() {
		f := strings.Fields(s.Text())
		if len(f) >= 2 && (f[0] == "words" || f[0] == "list") {
			texts := make([]string, 0, len(f)-2)
			for _, h := range f[2:] {
				texts = append(texts, mustText(t, h))
			}
			if f[0] == "words" {
				at(f[1]).words = texts
			} else {
				list = texts
			}
			continue
		}
		if len(f) == 3 && f[0] == "rc" {
			c := at(f[1])
			c.rc = append(c.rc, mustText(t, f[2]))
			continue
		}
		if len(f) == 3 && f[0] == "prompt" {
			c := at(f[1])
			c.steps[len(c.steps)-1].prompt = mustText(t, f[2])
			continue
		}
		if len(f) == 3 && f[0] == "out" {
			c := at(f[1])
			c.steps[len(c.steps)-1].out = mustText(t, f[2])
			continue
		}
		if len(f) == 3 && f[0] == "history" {
			c := at(f[1])
			c.history = append(c.history, mustText(t, f[2]))
			continue
		}
		if len(f) == 4 && f[0] == "bind" {
			c := at(f[1])
			seq := inputrc.Unescape(mustText(t, f[3]))
			c.bindings = append(c.bindings, binding{seq: seq, name: f[2]})
			continue
		}
		if len(f) != 6 {
			t.Fatalf("%s: a step has six fields: %q", path, s.Text())
		}
		c := at(f[0])
		var keys []byte
		if f[1] != "-" {
			keys = mustHex(t, f[1])
		}
		c.steps = append(c.steps, step{
			keys:  keys,
			point: mustInt(t, f[2]),
			mark:  mustInt(t, f[3]),
			done:  f[4] == "1",
			line:  mustText(t, f[5]),
			list:  list,
		})
		list = nil
	}
	if err := s.Err(); err != nil {
		t.Fatal(err)
	}
	return cases
}

// callbackPrompt reports whether the prompt p, which rline shows after the
// step st of the case name, is the prompt that bash 5.3.20 drew on a
// terminal on 2026-12-06, where the probe recorded another one. The probe
// reads its keys through readline's callback interface, which keeps another
// prompt in two places (D164). After universal-argument it recorded none,
// where bash drew (arg: 4) and (arg: 16). After M-2 M--, which ends the
// argument and types two minus signs with it, it kept recording (arg: 2),
// where bash drew its own prompt again. This is a departure from the corpus
// of readline, and TestOneRowDrawsBeforeAKeyThatDoesNotInsert holds the
// bytes of bash for both.
func callbackPrompt(name string, st step, p string) bool {
	switch {
	case string(st.keys) == "\x18u" && st.prompt == "" && strings.HasPrefix(name, "universal-argument"):
		return strings.HasPrefix(p, "(arg: ")
	case name == "arg-minus-after-digits" && st.prompt != "" && string(st.keys) != "\x1b2":
		return p == ""
	}
	return false
}

// TestEmacsCommandsMatchReadline replays every recorded case on a line with
// readline's default emacs keymap, and checks that each key leaves the line,
// the cursor, the mark and whether the line was handed back as readline
// left them.
func TestEmacsCommandsMatchReadline(t *testing.T) {
	t.Parallel()
	defaults := defaultBindings(t, "emacs")
	viInsert := defaultBindings(t, "vi-insert")
	viCommand := defaultBindings(t, "vi-command")
	cases := readCorpus(t, emacsPath)
	if len(cases) < 60 {
		t.Fatalf("%s holds %d cases, expected at least 60", emacsPath, len(cases))
	}
	for _, rc := range cases {
		t.Run(rc.name, func(t *testing.T) {
			t.Parallel()
			h := &History{}
			for _, e := range rc.history {
				h.Add(e)
			}
			km := bindKeymap(append(append([]binding(nil), defaults...), rc.bindings...))
			vi, vc := bindKeymap(viInsert), bindKeymap(viCommand)
			vars := readInputrc(t, map[string]*Keymap{"emacs": km, "vi-insert": vi, "vi-command": vc}, rc.rc)
			newLine := func() *Line {
				l := New(km, h)
				l.SetKeymaps(km, vi, vc)
				l.SetScreen(80, 0)
				// The probe sets keyseq-timeout to 0, and TERM to xterm, whose
				// standout sequences readline takes for the active region.
				l.Configure(map[string]any{
					"keyseq-timeout":            0,
					"active-region-start-color": "\x1b[7m",
					"active-region-end-color":   "\x1b[27m",
				})
				if unknown := l.Configure(vars); len(unknown) > 0 {
					t.Fatalf("the case sets %q, which Configure does not know", unknown)
				}
				// The probe sets HOME to /home/probe for tilde expansion.
				l.home = func(name string) (string, bool) { return "/home/probe", name == "" }
				if rc.words != nil {
					l.SetCompleter(wordCompleter(rc.words))
				}
				return l
			}
			l := newLine()
			for i, st := range rc.steps {
				// A case that goes on after the line was handed back edits the
				// next line, which operate-and-get-next can start with a
				// history line. In any other case readline reads no more.
				if l.Done() && !st.done {
					next, ok := l.NextLine()
					l = newLine()
					if text, found := h.Entry(next); ok && found {
						l.StartWith(text)
					}
				}
				keys := st.keys
				// The first step of most cases types the text the case
				// starts from, and the corpus gives the line it left.
				if keys == nil {
					keys = []byte(st.line)
				}
				// A byte that is not part of a character of UTF-8 is a key of
				// its own, as the decoder reads it.
				for _, k := range textKeys(string(keys)) {
					l.Key(k)
				}
				// The probe has nothing typed ahead after a key, so keys
				// that are bound and could go on to a longer sequence run as
				// they stand once the wait for more is over (D98).
				if _, ok := l.PendingWait(); ok {
					l.Timeout()
				}
				got := step{point: l.Point(), mark: l.Mark(), done: l.Done(), line: l.Text()}
				listing := l.Listing()
				listed := make([]string, 0, len(listing))
				for _, c := range listing {
					listed = append(listed, c.Text)
				}
				if p := l.Prompt(); p != st.prompt && !st.done && !callbackPrompt(rc.name, st, p) {
					t.Fatalf("step %d, key %x: the prompt is %q, and readline showed %q", i, st.keys, p, st.prompt)
				}
				if !slices.Equal(listed, st.list) {
					t.Fatalf("step %d, key %x: listed %q, and readline listed %q", i, st.keys, listed, st.list)
				}
				// readline writes line breaks around what it prints, which
				// rline draws in its own way, so only the text is compared.
				if out, want := strings.Trim(l.Output(), "\r\n"), strings.Trim(st.out, "\r\n"); out != want {
					t.Fatalf("step %d, key %x: printed %q, and readline printed %q", i, st.keys, out, want)
				}
				if st.done {
					// Once readline hands the line back, its buffer and cursor
					// are already reset for the next line, so the probe
					// prints no line and a cursor of 0. Only the hand back
					// itself is compared.
					got.line, got.point, got.mark = "", st.point, st.mark
				}
				if got.point != st.point || got.mark != st.mark || got.done != st.done || got.line != st.line {
					t.Fatalf("step %d, key %x: got cursor %d, mark %d, done %v, line %q\n"+
						"readline: cursor %d, mark %d, done %v, line %q",
						i, st.keys, got.point, got.mark, got.done, got.line,
						st.point, st.mark, st.done, st.line)
				}
			}
		})
	}
}

// inputrcHandler reads lines of an inputrc file for a case: it keeps the
// variables that the lines set, and binds their keys in a keymap.
type inputrcHandler struct {
	*inputrc.Config
	t    *testing.T
	km   map[string]*Keymap
	vars map[string]any
}

func (h *inputrcHandler) Set(name string, v any) error {
	h.vars[name] = v
	return nil
}

func (h *inputrcHandler) Bind(keymap, seq, action string, macro bool) error {
	// The meta and Ctrl-X keymaps are the keys after Esc and after Ctrl-X,
	// and vi and vi-move are other names of vi-command.
	switch keymap {
	case "emacs", "emacs-standard":
		keymap = "emacs"
	case "emacs-meta":
		keymap, seq = "emacs", "\x1b"+seq
	case "emacs-ctlx":
		keymap, seq = "emacs", "\x18"+seq
	case "vi", "vi-move":
		keymap = "vi-command"
	}
	km := h.km[keymap]
	if km == nil {
		h.t.Fatalf("the case binds in the keymap %s, which this test does not read", keymap)
	}
	if macro {
		km.BindMacroSeq(seq, textKeys(seq), action, textKeys(action))
		return nil
	}
	km.BindSeq(seq, textKeys(seq), action)
	return nil
}

// readInputrc reads the lines of an inputrc file that a case gave readline,
// binds their keys in km, and returns the variables that they set. The probe
// names itself rline-probe, which $if tests.
func readInputrc(t *testing.T, km map[string]*Keymap, lines []string) map[string]any {
	t.Helper()
	h := &inputrcHandler{Config: inputrc.NewDefaultConfig(), t: t, km: km, vars: map[string]any{}}
	if len(lines) == 0 {
		return h.vars
	}
	text := strings.Join(lines, "\n") + "\n"
	if err := inputrc.Parse(strings.NewReader(text), h, inputrc.WithApp("rline-probe")); err != nil {
		t.Fatalf("reading %q: %v", lines, err)
	}
	return h.vars
}

// wordCompleter completes the word before the cursor from words, as the
// probe's completion function does, and adds a space after a single one, as
// readline does by default.
func wordCompleter(words []string) Completer {
	return func(line string, point int) ([]Candidate, bool) {
		start := strings.LastIndexAny(line[:point], completerWordBreaks) + 1
		var out []Candidate
		for _, w := range words {
			if strings.HasPrefix(w, line[start:point]) {
				out = append(out, Candidate{Start: start, End: point, Text: w, Suffix: " "})
			}
		}
		return out, false
	}
}

func mustHex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatalf("reading hex %q: %v", s, err)
	}
	return b
}

func mustText(t *testing.T, s string) string {
	t.Helper()
	if s == "-" {
		return ""
	}
	return string(mustHex(t, s))
}

func mustInt(t *testing.T, s string) int {
	t.Helper()
	n, err := strconv.Atoi(s)
	if err != nil {
		t.Fatalf("reading a number %q: %v", s, err)
	}
	return n
}

// TestEveryCommandIsReadlines checks that every command this package has is
// one that readline 8.3 has, by the same name, so that an inputrc file can
// bind it (D44). A name readline does not know is one no inputrc can reach.
func TestEveryCommandIsReadlines(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile(filepath.FromSlash(bindsPath))
	if err != nil {
		t.Fatal(err)
	}
	known := make(map[string]bool)
	for _, line := range strings.Split(string(b), "\n") {
		if name, ok := strings.CutPrefix(line, "command "); ok {
			known[name] = true
		}
	}
	if len(known) < 100 {
		t.Fatalf("%s names %d commands, expected readline's full list", bindsPath, len(known))
	}
	for name := range commands {
		if !known[name] {
			t.Errorf("%q is not a command of %s", name, version)
		}
	}
}

// TestInputrcDefaultsAreReadlines checks that the default keymaps and the
// command list of the inputrc package are readline 8.3's, as the probe
// dumped them (D41, D46). The package once took its defaults from bash, which
// binds commands that only bash has. A difference here is one to fix in
// inputrc, not here.
func TestInputrcDefaultsAreReadlines(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile(filepath.FromSlash(bindsPath))
	if err != nil {
		t.Fatal(err)
	}
	want := make(map[string]map[string]string)
	commandNames := make(map[string]bool)
	for _, line := range strings.Split(string(b), "\n")[1:] {
		if name, ok := strings.CutPrefix(line, "command "); ok {
			commandNames[name] = true
			continue
		}
		f := strings.SplitN(line, " ", 3)
		if len(f) != 3 {
			continue
		}
		if want[f[0]] == nil {
			want[f[0]] = make(map[string]string)
		}
		want[f[0]][inputrc.Unescape(f[2])] = f[1]
	}
	got := inputrc.DefaultBinds()
	for _, km := range []string{"emacs", "vi-insert", "vi-command"} {
		if len(want[km]) == 0 {
			t.Fatalf("%s holds no binding for %s", bindsPath, km)
		}
		for seq, name := range want[km] {
			if g := got[km][seq]; g.Action != name || g.Macro {
				t.Errorf("%s: readline binds %q to %s, and inputrc to %q", km, seq, name, g.Action)
			}
		}
		for seq, g := range got[km] {
			if _, ok := want[km][seq]; !ok {
				t.Errorf("%s: inputrc binds %q to %s, and readline binds nothing there", km, seq, g.Action)
			}
		}
	}
	cmds := inputrc.Commands()
	if len(cmds) != len(commandNames) {
		t.Errorf("inputrc names %d commands, and readline has %d", len(cmds), len(commandNames))
	}
	for _, name := range cmds {
		if !commandNames[name] {
			t.Errorf("inputrc names %q, which is not a command of %s", name, version)
		}
	}
}

// TestUnbindLeavesNoPrefix checks that Unbind takes a binding away, that the
// keys before it are no longer the start of a sequence when nothing else
// follows them, and that they stay the start of one that is still bound
// (D76).
func TestUnbindLeavesNoPrefix(t *testing.T) {
	t.Parallel()
	a, b, c := key.Code('a'), key.Code('b'), key.Code('c')
	km := NewKeymap()
	km.Bind([]key.Code{a}, "first")
	km.Bind([]key.Code{a, b}, "second")
	km.Unbind([]key.Code{a, b})
	if name, prefix := km.lookup([]key.Code{a}); name != "first" || prefix {
		t.Errorf("a looks up as %q, prefix %t, want first and no prefix", name, prefix)
	}
	if name, prefix := km.lookup([]key.Code{a, b}); name != "" || prefix {
		t.Errorf("a b looks up as %q, prefix %t, want nothing", name, prefix)
	}
	km.Bind([]key.Code{a, b, c}, "third")
	km.Unbind([]key.Code{a, b})
	if name, prefix := km.lookup([]key.Code{a, b}); name != "" || !prefix {
		t.Errorf("a b looks up as %q, prefix %t, want the start of a b c", name, prefix)
	}
	if name, _ := km.lookup([]key.Code{a, b, c}); name != "third" {
		t.Errorf("a b c looks up as %q, want third", name)
	}
	km.Unbind([]key.Code{c})
}

// TestSeqWait checks how long the reader waits for more of a sequence after
// Esc in each state of the line, as D98 gives it from readline's manual and
// from bash 5.3, and that dump-variables shows the wait in use.
func TestSeqWait(t *testing.T) {
	t.Parallel()
	const ms = time.Millisecond
	emacs, viIns, viCmd := NewKeymap(), NewKeymap(), NewKeymap()
	emacs.Bind([]key.Code{key.Esc, 'f'}, "forward-word")
	emacs.Bind([]key.Code{key.CtrlR}, "reverse-search-history")
	emacs.Bind([]key.Code{key.CtrlV}, "quoted-insert")
	emacs.Bind([]key.Code{'\x14'}, "transpose-chars")
	emacs.Bind([]key.Code{'\x14', 'q'}, "upcase-word")
	viIns.Bind([]key.Code{key.Esc}, "vi-movement-mode")
	newLine := func(vars map[string]any) *Line {
		l := New(emacs, &History{})
		l.SetKeymaps(emacs, viIns, viCmd)
		l.Configure(vars)
		return l
	}

	l := newLine(nil)
	if got := l.SeqWait(key.Esc); got >= 0 {
		t.Errorf("a lone Esc in emacs mode waits %v, want until the next key", got)
	}
	l.Key('\x14')
	if d, ok := l.PendingWait(); !ok || d != 500*ms {
		t.Errorf("C-t, bound and the start of C-t q, waits %v, %v, want 500ms", d, ok)
	}
	l.Timeout()
	l.Key(key.CtrlR)
	if got := l.SeqWait(key.Esc); got != 100*ms {
		t.Errorf("Esc in a search waits %v, want 100ms", got)
	}
	l.Key(key.Esc)
	if d, ok := l.PendingWait(); !ok || d != 100*ms {
		t.Errorf("Esc pending in a search waits %v, %v, want 100ms", d, ok)
	}
	l.Timeout()
	if p := l.Prompt(); p != "" {
		t.Errorf("Esc did not end the search after the wait: the prompt is %q", p)
	}
	// C-t in a search ends it after the wait, and runs at once, without a
	// second wait.
	l.Key(key.CtrlR)
	l.Key('\x14')
	l.Timeout()
	if d, ok := l.PendingWait(); ok || l.Prompt() != "" {
		t.Errorf("C-t in a search still waits %v after its wait, or the search goes on: %q", d, l.Prompt())
	}
	l.Key(key.CtrlV)
	if got := l.SeqWait(key.Esc); got != 0 {
		t.Errorf("Esc after quoted-insert waits %v, want 0", got)
	}

	l = newLine(map[string]any{"editing-mode": "vi"})
	if got := l.SeqWait(key.Esc); got != 500*ms {
		t.Errorf("a lone Esc in vi insert mode waits %v, want 500ms", got)
	}
	// At 0 and at -1, bash acted at once on a lone Esc in vi insert mode,
	// and C-t in emacs mode waited for the next key (D98).
	for _, n := range []int{0, -1} {
		l = newLine(map[string]any{"editing-mode": "vi", "keyseq-timeout": n})
		if got := l.SeqWait(key.Esc); got != 0 {
			t.Errorf("a lone Esc in vi insert mode at keyseq-timeout %d waits %v, want 0", n, got)
		}
		l = newLine(map[string]any{"keyseq-timeout": n})
		l.Key('\x14')
		if d, ok := l.PendingWait(); ok {
			t.Errorf("C-t at keyseq-timeout %d waits %v, want until the next key", n, d)
		}
	}

	l = newLine(map[string]any{"editing-mode": "vi", "keyseq-timeout": 250})
	if got := l.SeqWait(key.Esc); got != 250*ms {
		t.Errorf("a lone Esc in vi insert mode at keyseq-timeout 250 waits %v, want 250ms", got)
	}
	l.Run("dump-variables", 0)
	if out := l.Output(); !strings.Contains(out, "keyseq-timeout is set to `250'") {
		t.Errorf("dump-variables does not show the wait of 250:\n%s", out)
	}
}

// TestActiveRegionAsBash checks which commands make the region active and
// which end it (D107). Each want is what bash 5.3 drew in standout, run as
// bash --norc -i under a pseudo-terminal with TERM=xterm on 2026-11-30, after
// the keys of the step: the region from start to end, or none. The keys of
// each case follow one another, as bash read them in one session.
func TestActiveRegionAsBash(t *testing.T) {
	t.Parallel()
	const (
		paste = "\x1b[200~"
		end   = "\x1b[201~"
		left  = "\x1b[D"
	)
	type step struct {
		keys       string
		start, end int // the region, or -1 for none
	}
	none := func(keys string) step { return step{keys, -1, -1} }
	emacs := defaultBindings(t, "emacs")
	for _, tc := range []struct {
		name    string
		history []string
		rc      []string
		steps   []step
	}{
		{"a paste until a character", nil, nil, []step{{paste + "abc" + end, 0, 3}, none("x")}},
		{"a paste until a move", nil, nil, []step{{paste + "abc" + end, 0, 3}, none(left)}},
		{"a paste inside the line", nil, nil, []step{none("12" + left), {paste + "ab" + end, 1, 3}, none("\x01")}},
		{"a second paste", nil, nil, []step{{paste + "ab" + end, 0, 2}, {paste + "cd" + end, 2, 4}, none("x")}},
		{"a paste with enable-active-region off", nil, []string{"set enable-active-region off"},
			[]step{none(paste + "abc" + end)}},
		{"a numeric argument keeps it", nil, nil, []step{{paste + "abc" + end, 0, 3}, {"\x1b1", 0, 3}, none("x")}},
		{"a negative argument keeps it", nil, nil, []step{{"x" + paste + "ab" + end, 1, 3}, {"\x1b-", 1, 3}, none("\x02")}},
		{"clear-screen keeps it", nil, nil, []step{{paste + "abc" + end, 0, 3}, {"\x0c", 0, 3}, none("x")}},
		{"universal-argument keeps it", nil, []string{`"\C-o": universal-argument`}, []step{{paste + "abc" + end, 0, 3}, {"\x0f", 0, 3}, none("x")}},
		{"redraw-current-line keeps it", nil, []string{`"\C-o": redraw-current-line`}, []step{{paste + "abc" + end, 0, 3}, {"\x0f", 0, 3}, none("x")}},
		{"clear-display ends it", nil, nil, []step{{"x" + paste + "ab" + end, 1, 3}, none("\x1b\x0c")}},
		{"a key sequence keeps it until it is whole", nil, nil, []step{{"x" + paste + "ab" + end, 1, 3}, {"\x18", 1, 3}, {"\x18", 1, 3}}},
		{"quoted-insert keeps it until its key", nil, nil, []step{{"x" + paste + "ab" + end, 1, 3}, {"\x16", 1, 3}, none("\x02")}},
		{"abort ends it", nil, nil, []step{{paste + "abc" + end, 0, 3}, none("\x07")}},
		{"accept-line ends it", nil, nil, []step{{paste + "abc" + end, 0, 3}, none("\r")}},
		{"a yank is no region", nil, nil, []step{none("ab cd\x1b\x7f"), none("\x19")}},
		{"set-mark is no region", nil, nil, []step{none("abcd\x01\x00"), none("\x06"), none("\x06")}},
		{"exchange-point-and-mark", nil, nil, []step{none("abcd\x01\x00\x05"), {"\x18\x18", 0, 4}, {"\x18\x18", 0, 4}, none("\x06")}},
		{"exchange-point-and-mark with the mark unset", nil, nil, []step{none("abcd"), {"\x18\x18", 0, 4}, none("x")}},
		{"exchange-point-and-mark with an argument", nil, nil, []step{none("abcd\x01\x06\x00\x05"), {"\x1b2\x18\x18", 1, 4}}},
		// enable-active-region off does not stop exchange-point-and-mark.
		{"exchange-point-and-mark with enable-active-region off", nil, []string{"set enable-active-region off"},
			[]step{none("abcd\x01\x00\x05"), {"\x18\x18", 0, 4}, none("\x06")}},
		{"an incremental search", []string{"echo hello", "true"}, nil,
			[]step{none("\x12"), {"l", 8, 9}, {"l", 7, 9}, none("\n"), none("x")}},
		{"an incremental search that fails", []string{"echo hello", "true"}, nil,
			[]step{none("\x12"), {"l", 8, 9}, none("z")}},
		{"an incremental search that a key ends", []string{"echo hello", "true"}, nil,
			[]step{none("\x12"), {"ll", 7, 9}, none("\x06")}},
		{"an incremental search that abort ends", []string{"echo hello", "true"}, nil,
			[]step{none("ab\x12"), {"l", 8, 9}, none("\x07")}},
		{"an incremental search with enable-active-region off", []string{"echo hello", "true"}, []string{"set enable-active-region off"},
			[]step{none("\x12"), none("l")}},
		{"a non-incremental search", []string{"echo hello", "true"}, nil,
			[]step{none("\x1bp"), none("ll"), {"\r", 7, 9}, none("x")}},
		{"a non-incremental search again", []string{"echo hello", "yellow", "true"}, []string{`"\C-xa": non-incremental-reverse-search-history-again`},
			[]step{none("\x1bpll"), {"\r", 2, 4}, {"\x18a", 7, 9}}},
		{"a non-incremental search that fails", []string{"echo hello", "true"}, nil,
			[]step{none("ab\x1bpzz"), none("\r")}},
		{"a non-incremental search with enable-active-region off", []string{"echo hello", "true"}, []string{"set enable-active-region off"},
			[]step{none("\x1bpll"), none("\r")}},
		{"history-search-backward is no region", []string{"echo hello", "true"}, []string{`"\C-o": history-search-backward`},
			[]step{none("ec"), none("\x0f")}},
		{"history-substring-search-backward is no region", []string{"echo hello", "true"}, []string{`"\C-o": history-substring-search-backward`},
			[]step{none("ll"), none("\x0f")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := &History{}
			for _, e := range tc.history {
				h.Add(e)
			}
			km := bindKeymap(emacs)
			vars := readInputrc(t, map[string]*Keymap{"emacs": km, "vi-insert": NewKeymap(), "vi-command": NewKeymap()}, tc.rc)
			l := New(km, h)
			l.Configure(vars)
			typed := ""
			for _, st := range tc.steps {
				for _, k := range textKeys(st.keys) {
					l.Key(k)
				}
				if _, ok := l.PendingWait(); ok {
					l.Timeout()
				}
				typed += st.keys
				start, end, ok := l.Region()
				if !ok {
					start, end = -1, -1
				}
				if start != st.start || end != st.end {
					t.Errorf("after %q the region is %d to %d, want %d to %d (-1 is none), in %q", typed, start, end, st.start, st.end, l.Text())
				}
			}
		})
	}
}

// TestASearchWithoutTheRegionGoesToTheStart checks where a non-incremental
// search of the history puts the cursor and the mark in emacs mode (backlog
// item 196). bash 5.3.20 ran as bash --norc --noprofile -i under a
// pseudo-terminal on 2026-12-06, with LANG=C.UTF-8 and TERM=xterm, and its
// history held echo hello, echo yellow and true. An inputrc file bound C-x a
// to non-incremental-reverse-search-history-again, and some runs also held
// set enable-active-region off. After M-p, ll and Enter, the X that came
// next went where the cursor was, and C-x C-x then Y put Y where the mark
// was. With the variable on, X went in front of ll, and Y after it. With
// the variable off, X went at the start of the line and Y at its end, and
// the search again also put the cursor at the start. TERM=dumb did the same
// as the variable off, with no inputrc file too.
func TestASearchWithoutTheRegionGoesToTheStart(t *testing.T) {
	t.Parallel()
	emacs := defaultBindings(t, "emacs")
	again := `"\C-xa": non-incremental-reverse-search-history-again`
	for _, tc := range []struct {
		name        string
		rc          []string
		keys        string
		point, mark int
	}{
		{"with the region", []string{again}, "\x1bpll\r", 7, 9},
		{"with the region, again", []string{again}, "\x1bpll\r\x18a", 7, 9},
		{"without the region", []string{again, "set enable-active-region off"}, "\x1bpll\r", 0, 11},
		{"without the region, again", []string{again, "set enable-active-region off"}, "\x1bpll\r\x18a", 0, 10},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := &History{}
			for _, e := range []string{"echo hello", "echo yellow", "true"} {
				h.Add(e)
			}
			km := bindKeymap(emacs)
			vars := readInputrc(t, map[string]*Keymap{"emacs": km, "vi-insert": NewKeymap(), "vi-command": NewKeymap()}, tc.rc)
			l := New(km, h)
			l.Configure(vars)
			for _, k := range textKeys(tc.keys) {
				l.Key(k)
			}
			if _, ok := l.PendingWait(); ok {
				l.Timeout()
			}
			if l.Point() != tc.point || l.Mark() != tc.mark {
				t.Errorf("after %q the cursor is at %d and the mark at %d in %q, want %d and %d",
					tc.keys, l.Point(), l.Mark(), l.Text(), tc.point, tc.mark)
			}
		})
	}
}

// TestBackspaceInASearchTakesACluster checks that Backspace in an
// incremental search takes the last grapheme cluster of the text searched
// for (D158, backlog item 180). bash 5.3.20 ran as bash --norc --noprofile -i
// under a pseudo-terminal on 2026-12-06, with LANG=C.UTF-8, TERM=xterm and
// no inputrc file. Its history held echo e1, echo cafe and U+0301 2, a line
// with the ZWJ family and true. After C-r, cafe and U+0301, Backspace left
// caf, and the cursor at the start of caf. After C-r, e and U+0301, Backspace
// left no text, rang the bell and showed the failed search, as it does after
// C-r, e and Backspace. The cursor stayed where the match was. bash took the
// family one wide code point at a time, and its first Backspace left the man,
// a joiner, the woman and a joiner. rline takes the whole family, as D158
// says it steps over the family in the line.
func TestBackspaceInASearchTakesACluster(t *testing.T) {
	t.Parallel()
	const family = "\U0001f468\u200d\U0001f469\u200d\U0001f467"
	emacs := defaultBindings(t, "emacs")
	for _, tc := range []struct {
		name   string
		keys   string
		prompt string
		line   string
		point  int
	}{
		{"a letter and a mark after a letter", "\x12cafe\u0301\x7f", "(reverse-i-search)`caf': ", "echo cafe\u0301 2", 5},
		{"a letter and a mark alone", "\x12e\u0301\x7f", "(failed reverse-i-search)`': ", "echo cafe\u0301 2", 8},
		{"a letter alone", "\x12e\x7f", "(failed reverse-i-search)`': ", "true", 3},
		{"the ZWJ family", "\x12" + family + "\x7f", "(failed reverse-i-search)`': ", "echo " + family + " 3", 5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := &History{}
			for _, e := range []string{"echo e1", "echo cafe\u0301 2", "echo " + family + " 3", "true"} {
				h.Add(e)
			}
			l := New(bindKeymap(emacs), h)
			for _, k := range textKeys(tc.keys) {
				l.Key(k)
			}
			if got := l.Prompt(); got != tc.prompt {
				t.Errorf("after %+q the prompt is %+q, want %+q", tc.keys, got, tc.prompt)
			}
			if l.Text() != tc.line || l.Point() != tc.point {
				t.Errorf("after %+q the line is %+q with the cursor at %d, want %+q at %d",
					tc.keys, l.Text(), l.Point(), tc.line, tc.point)
			}
		})
	}
}

// TestSetHistoryAsBash checks the walk after the history changes while a
// line is read, against bash 5.3.20 run under a pseudo-terminal on
// 2026-11-30, with trap 'history -s fromtrap' WINCH and SIGWINCH sent while
// readline waited for a key. Up found the entry that the trap added, the
// line went in after it, and an edit of an earlier line stayed. After Up Up
// and the trap, Up found the trap's entry, and Down brought back the new
// line as it was typed and then rang the bell twice. What was typed into the
// line of the walk before the trap was gone when the walk came back to it.
// With HISTSIZE=3 the trap's entry took the oldest out, and an edit of the
// entry before it stayed.
func TestSetHistoryAsBash(t *testing.T) {
	t.Parallel()
	const (
		up   = "\x1b[A"
		down = "\x1b[B"
	)
	earlier := []string{"echo one", "echo two", "echo three"}
	added := append(slices.Clone(earlier), "fromtrap")
	full := append(slices.Clone(earlier[1:]), "fromtrap")
	km := bindKeymap(defaultBindings(t, "emacs"))
	for _, tc := range []struct {
		name          string
		entries       []string // the history after the trap, or nil for added
		before, after string
		want          string
		bells         int
	}{
		{"up finds the entry", nil, "", up, "fromtrap", 0},
		{"up twice finds the entry before it", nil, "", up + up, "echo three", 0},
		{"what was typed stays", nil, "ab", "c", "abc", 0},
		{"an edit of an earlier line stays", nil, up + "X" + down, up + up, "echo threeX", 0},
		{"up from a line of the walk finds the entry", nil, up + up, up, "fromtrap", 0},
		{"down from a line of the walk finds the new line", nil, up + up, down, "", 0},
		{"down past the new line rings the bell", nil, up + up, down + down + down, "", 2},
		{"the new line keeps its text", nil, "ab" + up + up, down, "ab", 0},
		{"the new line keeps its text after up", nil, "ab" + up + up + "X", up + down, "ab", 0},
		{"an edit of the line of the walk is lost", nil, up + up + "X", up + up + up, "echo two", 0},
		{"an edit stays when the oldest entry goes", full, up + "X" + down, up + up, "echo threeX", 0},
		{"the oldest entry is gone", full, up + "X" + down, up + up + up + up, "echo two", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := &History{}
			for _, e := range earlier {
				h.Add(e)
			}
			l := New(km, h)
			for _, k := range textKeys(tc.before) {
				l.Key(k)
			}
			entries := tc.entries
			if entries == nil {
				entries = added
			}
			l.SetHistory(entries)
			for _, k := range textKeys(tc.after) {
				l.Key(k)
			}
			if got := l.Text(); got != tc.want || l.bell != tc.bells {
				t.Errorf("the line is %q with %d bells, want %q with %d", got, l.bell, tc.want, tc.bells)
			}
		})
	}
}

// TestUndoTakesBackEveryEdit holds undo as a property, over random sequences
// of the editing commands of emacs mode, from the intent of readline's
// manual: undo is an "incremental undo, separately remembered for each
// line", and revert-line will "undo all changes made to this line".
//
//   - undo, run until it rings the bell, brings back the empty line that
//     the sequence started from;
//   - each line that undo shows on the way back is one that the sequence
//     showed, in the reverse order;
//   - revert-line brings back the empty line at once, from the same point.
//
// A sequence can hold undo itself, which takes groups off the list part way
// through, as a user does.
func TestUndoTakesBackEveryEdit(t *testing.T) {
	t.Parallel()
	km := bindKeymap(defaultBindings(t, "emacs"))
	names := []string{
		"backward-char", "forward-char", "beginning-of-line", "end-of-line",
		"backward-word", "forward-word",
		"backward-delete-char", "delete-char", "kill-word", "backward-kill-word",
		"unix-word-rubout", "kill-line", "backward-kill-line", "unix-line-discard",
		"kill-whole-line", "yank", "yank-pop", "transpose-chars", "transpose-words",
		"upcase-word", "downcase-word", "capitalize-word", "set-mark",
		"exchange-point-and-mark", "kill-region", "copy-region-as-kill",
		"tab-insert", "delete-horizontal-space", "undo",
	}
	for _, name := range names {
		if commands[name] == nil {
			t.Fatalf("%q is not a command of this package", name)
		}
	}
	letters := []rune("ab cé日-")
	for seed := range uint64(400) {
		r := rand.New(rand.NewPCG(seed, 546))
		newLine := func() *Line {
			l := New(km, nil)
			l.SetScreen(80, 0)
			return l
		}
		l := newLine()
		seen := []string{""}
		var steps []string
		for range 40 {
			if r.IntN(3) == 0 {
				name := names[r.IntN(len(names))]
				steps = append(steps, name)
				l.Run(name, 0)
			} else {
				c := letters[r.IntN(len(letters))]
				steps = append(steps, strconv.QuoteRune(c))
				l.Key(key.Code(c))
			}
			if text := l.Text(); text != seen[len(seen)-1] {
				seen = append(seen, text)
			}
		}
		// revert-line, on a copy made by running the same steps again.
		again := newLine()
		for _, s := range steps {
			if c, err := strconv.Unquote(s); err == nil {
				again.Key(key.Code([]rune(c)[0]))
			} else {
				again.Run(s, 0)
			}
		}
		if again.Text() != l.Text() {
			t.Fatalf("seed %d: the same steps gave %q and %q", seed, l.Text(), again.Text())
		}
		again.Run("revert-line", 0)
		if again.Text() != "" {
			t.Errorf("seed %d: revert-line left %q after %v", seed, again.Text(), steps)
		}

		at := len(seen) - 1
		for range 1000 {
			before := l.Bells()
			l.Run("undo", 0)
			if l.Bells() != before {
				break
			}
			text := l.Text()
			for at >= 0 && seen[at] != text {
				at--
			}
			if at < 0 {
				t.Errorf("seed %d: undo showed %q, which the steps did not show in that order: %v",
					seed, text, steps)
				break
			}
		}
		if l.Text() != "" {
			t.Errorf("seed %d: undo until the bell left %q, want the empty line, after %v", seed, l.Text(), steps)
		}
	}
}

// TestRestartStartsTheNextLine checks what Restart keeps and what it starts
// again (D143). Each want is what bash 5.3.20 did on 2026-12-03 in the line
// that it read after PS2, under a pseudo-terminal: a yank brought back what
// C-w killed in the line before, undo and revert-line rang the bell, Up found
// the newest entry, a character typed at the start of the line went in
// before the text after overwrite-mode was turned on in the line before, and
// in vi mode the line started in insert mode. The cursor and the mark start
// at the start of the line, as they do in a line that New makes.
func TestRestartStartsTheNextLine(t *testing.T) {
	t.Parallel()
	const up = "\x1b[A"
	emacs := bindKeymap(defaultBindings(t, "emacs"))
	viIns := bindKeymap(defaultBindings(t, "vi-insert"))
	viCmd := bindKeymap(defaultBindings(t, "vi-command"))
	for _, tc := range []struct {
		name         string
		vi           bool
		before       string
		overwrite    bool
		text         string
		after        string
		want         string
		point, bells int
		mode         string
		mark         bool
	}{
		{name: "the cursor and the mark", before: "abc\x00\x01", text: "xy", want: "xy", mode: "emacs", mark: true},
		{name: "the kill ring stays", before: "if true foo\x17", after: "\x19", want: "foo", point: 3, mode: "emacs"},
		{name: "undo finds nothing", before: "abc", after: "\x1f", want: "", bells: 1, mode: "emacs"},
		{name: "revert-line finds nothing", before: "abc", text: "xy", after: "\x1br", want: "xy", bells: 1, mode: "emacs"},
		{name: "the history walk starts again", before: up + up, after: up, want: "echo two", point: 8, mode: "emacs"},
		{name: "overwrite mode is off", before: "ab", overwrite: true, text: "ab", after: "c", want: "cab", point: 1, mode: "emacs"},
		{name: "vi starts in insert mode", vi: true, before: "ab\x1b", text: "xy", after: "c", want: "cxy", point: 1, mode: "vi-insert"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := &History{}
			h.Add("echo one")
			h.Add("echo two")
			l := New(emacs, h)
			l.SetKeymaps(emacs, viIns, viCmd)
			l.Configure(map[string]any{"keyseq-timeout": 0})
			l.SetEditingMode(tc.vi)
			for _, k := range textKeys(tc.before) {
				l.Key(k)
			}
			if tc.vi {
				// Esc waits for the rest of a sequence until a key
				// that does not go on with it, or a timeout.
				l.Timeout()
			}
			if tc.overwrite {
				l.Run("overwrite-mode", 0)
			}
			bells := l.Bells()
			l.Restart(tc.text)
			if tc.mark && (l.Point() != 0 || l.Mark() != 0) {
				t.Errorf("the cursor is at %d and the mark at %d, want both at 0", l.Point(), l.Mark())
			}
			for _, k := range textKeys(tc.after) {
				l.Key(k)
			}
			if got := l.Text(); got != tc.want || l.Point() != tc.point || l.Bells()-bells != tc.bells || l.Mode() != tc.mode {
				t.Errorf("the line is %q at %d with %d bells in %s, want %q at %d with %d in %s",
					got, l.Point(), l.Bells()-bells, l.Mode(), tc.want, tc.point, tc.bells, tc.mode)
			}
		})
	}
}

// TestViNextWordRingsAtTheEnd checks w and W in vi command mode at the end of
// the line (backlog item 162). Each want is what bash 5.3.20 did on
// 2026-12-06, run as bash --norc --noprofile -i under a pseudo-terminal on
// Linux amd64, with LANG=C.UTF-8, TERM=xterm and an inputrc file that held
// set editing-mode vi. w and W rang the bell when the cursor was on the last
// character of the line, with a count or without one, and on an empty line.
// Before the last character they moved to it at most, and rang none. dw on
// the last character deleted it, and rang none.
func TestViNextWordRingsAtTheEnd(t *testing.T) {
	t.Parallel()
	emacs := bindKeymap(defaultBindings(t, "emacs"))
	viIns := bindKeymap(defaultBindings(t, "vi-insert"))
	viCmd := bindKeymap(defaultBindings(t, "vi-command"))
	for _, tc := range []struct {
		name string
		// text is typed in insert mode, and Esc and keys follow it.
		text, keys   string
		want         string
		point, bells int
	}{
		{name: "w from the last word", text: "echo foo bar", keys: "bw", want: "echo foo bar", point: 11},
		{name: "w on the last character", text: "echo foo bar", keys: "bww", want: "echo foo bar", point: 11, bells: 1},
		{name: "w and W after Esc", text: "echo foo bar", keys: "wW", want: "echo foo bar", point: 11, bells: 2},
		{name: "W to the last character", text: "echo foo bar", keys: "0WWW", want: "echo foo bar", point: 11},
		{name: "W on the last character", text: "echo foo bar", keys: "0WWWW", want: "echo foo bar", point: 11, bells: 1},
		{name: "w to a blank at the end", text: "echo foo bar  ", keys: "bw", want: "echo foo bar  ", point: 13},
		{name: "W on a blank at the end", text: "echo foo bar  ", keys: "bwW", want: "echo foo bar  ", point: 13, bells: 1},
		{name: "a line of one character", text: "a", keys: "wW", want: "a", bells: 2},
		{name: "an empty line", keys: "wW", bells: 2},
		{name: "a count from the last word", text: "echo foo bar", keys: "b5w", want: "echo foo bar", point: 11},
		{name: "a count on the last character", text: "echo foo bar", keys: "b5w2w", want: "echo foo bar", point: 11, bells: 1},
		{name: "a count from the start", text: "echo foo bar", keys: "09w", want: "echo foo bar", point: 11},
		{name: "dw on the last character", text: "echo foo bar", keys: "dw", want: "echo foo ba", point: 10},
		{name: "w past punctuation", text: "echo a.b", keys: "0www", want: "echo a.b", point: 7},
		{name: "W after punctuation", text: "echo a.b", keys: "0wwwW", want: "echo a.b", point: 7, bells: 1},
		{name: "w from a word to blanks at the end", text: "x  ", keys: "0w", want: "x  ", point: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			l := New(emacs, &History{})
			l.SetKeymaps(emacs, viIns, viCmd)
			l.Configure(map[string]any{"keyseq-timeout": 0})
			l.SetEditingMode(true)
			for _, k := range textKeys(tc.text + "\x1b") {
				l.Key(k)
			}
			// Esc waits for the rest of a sequence until a key that does
			// not go on with it, or a timeout.
			l.Timeout()
			for _, k := range textKeys(tc.keys) {
				l.Key(k)
			}
			if got := l.Text(); got != tc.want || l.Point() != tc.point || l.Bells() != tc.bells {
				t.Errorf("the line is %q at %d with %d bells, want %q at %d with %d",
					got, l.Point(), l.Bells(), tc.want, tc.point, tc.bells)
			}
		})
	}
}

// TestInsertsTellsASelfInsert checks that Inserts reports the keys that run
// self-insert when they are typed next, as readline's keymaps bind them, and
// no key that a command, a search, a sequence or an argument reads (D147).
func TestInsertsTellsASelfInsert(t *testing.T) {
	t.Parallel()
	emacs := bindKeymap(defaultBindings(t, "emacs"))
	viIns := bindKeymap(defaultBindings(t, "vi-insert"))
	viCmd := bindKeymap(defaultBindings(t, "vi-command"))
	for _, tc := range []struct {
		name   string
		vi     bool
		before string
		// overwrite turns overwrite mode on before the key.
		overwrite bool
		// macro binds q to a macro that types ab, and é x to
		// beginning-of-line, so that é starts a sequence.
		macro bool
		// convertMeta turns convert-meta on.
		convertMeta bool
		key         key.Code
		want        bool
	}{
		{name: "a key bound to a macro", macro: true, key: 'q'},
		{name: "a character that starts a sequence", macro: true, key: 'é'},
		{name: "a byte above 0x7f with convert-meta", convertMeta: true, key: key.Code(rtext.RawRune(0xe9))},
		{name: "a byte above 0x7f without convert-meta", key: key.Code(rtext.RawRune(0xe9)), want: true},
		{name: "a key after the line ends", before: "\r", key: 'a'},
		{name: "a key after a vi operator", vi: true, before: "\x1bd", key: 'é'},
		{name: "a letter", key: 'a', want: true},
		{name: "a character outside ASCII", key: 'é', want: true},
		{name: "a control key", key: key.CtrlB},
		{name: "Enter", key: key.Enter},
		{name: "Tab", key: key.Tab},
		{name: "a key after a prefix", before: "\x18", key: 'a'},
		{name: "a key after quoted-insert", before: "\x16", key: 'a'},
		{name: "a key in a search", before: "\x12", key: 'a'},
		{name: "a key in a prompt of its own", before: "\x1bp", key: 'a'},
		{name: "a digit of an argument", before: "\x1b1", key: '2'},
		{name: "a letter after an argument", before: "\x1b1", key: 'a', want: true},
		{name: "a letter in overwrite mode", overwrite: true, key: 'a', want: true},
		{name: "a letter in vi insert mode", vi: true, key: 'a', want: true},
		{name: "a letter in vi command mode", vi: true, before: "\x1b", key: 'x'},
		{name: "a letter in vi replace mode", vi: true, before: "\x1bR", key: 'x'},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			km := emacs
			if tc.macro {
				km = bindKeymap(defaultBindings(t, "emacs"))
				km.BindMacro([]key.Code{'q'}, textKeys("ab"))
				km.Bind([]key.Code{'é', 'x'}, "beginning-of-line")
			}
			l := New(km, &History{})
			l.SetKeymaps(km, viIns, viCmd)
			l.Configure(map[string]any{"keyseq-timeout": 0, "convert-meta": tc.convertMeta})
			l.SetEditingMode(tc.vi)
			for _, k := range textKeys(tc.before) {
				l.Key(k)
				if k == key.Esc && tc.vi {
					// Esc waits for the rest of a sequence until a timeout.
					l.Timeout()
				}
			}
			if tc.overwrite {
				l.Run("overwrite-mode", 0)
			}
			if got := l.Inserts(tc.key); got != tc.want {
				t.Errorf("Inserts(%q) = %v, want %v", rune(tc.key), got, tc.want)
			}
		})
	}
}

// TestAnEmojiSequenceIsOneCharacter checks that each command that moves by a
// character steps over an emoji sequence of more than one wide code point as
// one character, where readline 8.3 takes one step for each wide code point
// (D156, D158). The corpus leaves these out for that reason. Each sequence
// is put between a and b.
//
// readline was recorded with the probe on 2026-12-04, with these cases
// added to it. For the family, C-b from b went to 15, 8 and 1. Delete after
// a took U+1F468 alone, Backspace before b took U+1F467 alone, and C-t
// before b moved U+1F467 alone after b. For the skin tone and the flag of
// Japan, each step took one of the two code points.
func TestAnEmojiSequenceIsOneCharacter(t *testing.T) {
	t.Parallel()
	emacs := bindKeymap(defaultBindings(t, "emacs"))
	for _, s := range []struct{ name, text string }{
		{"ZWJ family", "\U0001f468\u200d\U0001f469\u200d\U0001f467"},
		{"skin tone", "\U0001f44d\U0001f3fd"},
		{"RI flag", "\U0001f1ef\U0001f1f5"},
	} {
		line := "a" + s.text + "b"
		n := len(s.text)
		for _, tc := range []struct {
			name  string
			keys  string
			want  string
			point int
		}{
			{"C-b", "\x02\x02", line, 1},
			{"C-f", "\x01\x06\x06", line, 1 + n},
			{"Delete", "\x01\x06\x04", "ab", 1},
			{"Backspace", "\x02\x7f", "ab", 1},
			{"C-t", "\x02\x14", "ab" + s.text, 2 + n},
			{"C-t at the end", "\x7f\x14", s.text + "a", 1 + n},
		} {
			t.Run(s.name+", "+tc.name, func(t *testing.T) {
				t.Parallel()
				l := New(emacs, &History{})
				l.Configure(map[string]any{"keyseq-timeout": 0})
				for _, k := range textKeys(line + tc.keys) {
					l.Key(k)
				}
				if got := l.Text(); got != tc.want || l.Point() != tc.point {
					t.Errorf("the line is %q at %d, want %q at %d", got, l.Point(), tc.want, tc.point)
				}
			})
		}
	}
}

// TestArgStepsAsBash checks the prompts that the loop of a numeric argument
// hands to the function of SetArgSteps for each key, and the prompt after
// the key (D164). They are the steps that bash 5.3.20 drew under a
// pseudo-terminal on Linux amd64 on 2026-12-06, on a dumb terminal, with
// horizontal-scroll-mode and on xterm, with each key in a write of its own.
// An empty step is the program's prompt. A key of esc is an Esc that came
// alone, while the reader waits for the rest of its sequence, as EndArgAt
// gets it.
func TestArgStepsAsBash(t *testing.T) {
	t.Parallel()
	const esc = "esc"
	type press struct {
		keys   string
		steps  []string
		prompt string
	}
	emacs := append(defaultBindings(t, "emacs"), binding{seq: "\x18u", name: "universal-argument"})
	for _, tc := range []struct {
		name    string
		vi      bool
		presses []press
		line    string
	}{
		{"M-digit and a move", false, []press{
			{"abc", nil, ""},
			{"\x1b2", []string{"(arg: 1) "}, "(arg: 2) "},
			{"\x02", []string{""}, ""},
		}, "abc"},
		{"M-- and a digit", false, []press{
			{"\x1b-", []string{"(arg: 1) "}, "(arg: -1) "},
			{"3", nil, "(arg: -3) "},
		}, ""},
		{"an M-digit while an argument shows", false, []press{
			{"\x1b1", []string{"(arg: 1) "}, "(arg: 1) "},
			{"\x1b2", []string{"", "(arg: 1) "}, "(arg: 12) "},
			{"x", []string{""}, ""},
		}, "xxxxxxxxxxxx"},
		{"a plain digit", false, []press{
			{"\x1b1", []string{"(arg: 1) "}, "(arg: 1) "},
			{"2", nil, "(arg: 12) "},
		}, ""},
		{"an Esc that waits", false, []press{
			{"ab", nil, ""},
			{"\x1b2", []string{"(arg: 1) "}, "(arg: 2) "},
			{esc, []string{""}, ""},
			{"\x1bb", nil, ""},
		}, "ab"},
		{"an Esc that waits, and a digit", false, []press{
			{"\x1b2", []string{"(arg: 1) "}, "(arg: 2) "},
			{esc, []string{""}, ""},
			{"\x1b4", []string{"(arg: 2) "}, "(arg: 24) "},
		}, ""},
		{"M-- after a digit", false, []press{
			{"\x1b2", []string{"(arg: 1) "}, "(arg: 2) "},
			{"\x1b-", []string{"", "(arg: 2) ", ""}, ""},
		}, "--"},
		{"a plain minus after a digit", false, []press{
			{"\x1b2", []string{"(arg: 1) "}, "(arg: 2) "},
			{"-", []string{""}, ""},
		}, "--"},
		{"universal-argument", false, []press{
			{"\x18u", nil, "(arg: 4) "},
			{"\x18u", []string{""}, "(arg: 16) "},
			{"x", []string{""}, ""},
		}, "xxxxxxxxxxxxxxxx"},
		{"universal-argument and a minus", false, []press{
			{"\x18u", nil, "(arg: 4) "},
			{"-", nil, "(arg: -1) "},
			{"2", nil, "(arg: -2) "},
		}, ""},
		{"a prefix", false, []press{
			{"\x1b2", []string{"(arg: 1) "}, "(arg: 2) "},
			{"\x18", []string{""}, ""},
		}, ""},
		{"vi command mode", true, []press{
			{"abcdef\x1b", nil, ""},
			{"2", []string{"(arg: 1) "}, "(arg: 2) "},
			{"h", []string{""}, ""},
		}, "abcdef"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			km := bindKeymap(emacs)
			l := New(km, &History{})
			l.SetKeymaps(km, bindKeymap(defaultBindings(t, "vi-insert")), bindKeymap(defaultBindings(t, "vi-command")))
			l.SetEditingMode(tc.vi)
			var steps []string
			l.SetArgSteps(func(p string) { steps = append(steps, p) })
			for _, p := range tc.presses {
				steps = nil
				if p.keys == esc {
					l.EndArgAt(key.Esc)
				} else {
					for _, k := range textKeys(p.keys) {
						l.Key(k)
					}
					if _, ok := l.PendingWait(); ok {
						l.Timeout()
					}
				}
				if !slices.Equal(steps, p.steps) {
					t.Fatalf("%+q showed the steps %+q, want %+q", p.keys, steps, p.steps)
				}
				if got := l.Prompt(); got != p.prompt {
					t.Fatalf("after %+q the prompt is %+q, want %+q", p.keys, got, p.prompt)
				}
			}
			if l.Text() != tc.line {
				t.Errorf("the line is %+q, want %+q", l.Text(), tc.line)
			}
		})
	}
}
