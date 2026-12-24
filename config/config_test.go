package config

import (
	"errors"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/xo/rline"
	"github.com/xo/transit/styles"
)

// newPrompt returns a Prompt that reads no keys, with opts.
func newPrompt(t *testing.T, opts ...rline.Option) *rline.Prompt {
	t.Helper()
	p, err := rline.New(append([]rline.Option{rline.WithStdin(strings.NewReader("")), rline.WithStdout(io.Discard)}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	return p
}

// oldestFirst returns the history of p, oldest first, as bash's history
// prints it.
func oldestFirst(p *rline.Prompt) []string {
	h := p.History()
	slices.Reverse(h)
	return h
}

// TestHistoryKeepsLinesAsBash checks that history.control gives bash's
// HISTCONTROL, and that with no history.control every line goes in, as in
// bash with HISTCONTROL unset (the maintainer, 2026-11-30). Each want is what
// bash 5.3 printed with history after the same lines, run as bash --norc -i on
// 2026-11-30.
func TestHistoryKeepsLinesAsBash(t *testing.T) {
	t.Parallel()
	lines := []string{"echo a", " echo b", "echo a", "echo a"}
	for _, tc := range []struct {
		name    string
		control []string
		want    []string
		warning string
	}{
		{"unset", nil, lines, ""},
		{"ignoreboth", []string{"ignoreboth"}, []string{"echo a"}, ""},
		{"ignorespace", []string{"ignorespace"}, []string{"echo a", "echo a", "echo a"}, ""},
		{"ignoredups", []string{"ignoredups"}, []string{"echo a", " echo b", "echo a"}, ""},
		{"erasedups", []string{"erasedups"}, []string{" echo b", "echo a"}, ""},
		{"joined with a colon", []string{"ignorespace:erasedups"}, []string{"echo a"}, ""},
		// bash ignores a value that it does not have.
		{"a value bash does not have", []string{"ignoredups", "ignorecase"}, []string{"echo a", " echo b", "echo a"},
			`config.yaml: history.control: "ignorecase" is not ignorespace, ignoredups, ignoreboth or erasedups`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			opts, warnings := HistoryOptions(History{Control: tc.control}, Program{})
			checkWarnings(t, warnings, tc.warning)
			p := newPrompt(t, opts...)
			for _, line := range lines {
				p.AddHistory(line)
			}
			if got := oldestFirst(p); !slices.Equal(got, tc.want) {
				t.Errorf("the history is %q, oldest first, want %q", got, tc.want)
			}
		})
	}
}

// checkWarnings fails t unless warnings is the one warning want, or none
// when want is empty.
func checkWarnings(t *testing.T, warnings []string, want ...string) {
	t.Helper()
	if want[0] == "" {
		want = nil
	}
	if !slices.Equal(warnings, want) {
		t.Errorf("the warnings are %q, want %q", warnings, want)
	}
}

// TestHistorySizeIsACount checks history.size as bash reads HISTSIZE: a
// number below zero holds every entry, zero holds none, and empty, or a
// value that is not a number, leaves the default of rline.
func TestHistorySizeIsACount(t *testing.T) {
	t.Parallel()
	const added = rline.DefaultHistoryEntries + 100
	for _, tc := range []struct {
		size    string
		want    int
		warning string
	}{
		{"", rline.DefaultHistoryEntries, ""},
		{"2", 2, ""},
		{" 3 ", 3, ""},
		{"-1", added, ""},
		{"0", 0, ""},
		{"many", rline.DefaultHistoryEntries, `config.yaml: history.size: "many": not a whole number`},
		{"1.5", rline.DefaultHistoryEntries, `config.yaml: history.size: "1.5": not a whole number`},
	} {
		opts, warnings := HistoryOptions(History{Size: tc.size}, Program{})
		checkWarnings(t, warnings, tc.warning)
		p := newPrompt(t, opts...)
		for i := range added {
			p.AddHistory("line " + strconv.Itoa(i))
		}
		if got := len(p.History()); got != tc.want {
			t.Errorf("history.size %q: the history holds %d entries, want %d", tc.size, got, tc.want)
		}
	}
}

// TestHistoryFileSizeIsACount checks history.file_size as bash reads
// HISTFILESIZE: the file keeps the newest entries, a number below zero
// keeps every one, and zero leaves the file empty.
func TestHistoryFileSizeIsACount(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		size, want, warning string
	}{
		{"", "one\ntwo\nthree\n", ""},
		{"2", "two\nthree\n", ""},
		{"-1", "one\ntwo\nthree\n", ""},
		{"0", "", ""},
		{"two", "one\ntwo\nthree\n", `config.yaml: history.file_size: "two": not a whole number`},
	} {
		name := filepath.Join(t.TempDir(), "history")
		opts, warnings := HistoryOptions(History{File: name, FileSize: tc.size}, Program{})
		checkWarnings(t, warnings, tc.warning)
		p := newPrompt(t, opts...)
		for _, line := range []string{"one", "two", "three"} {
			p.AddHistory(line)
		}
		if err := p.SaveHistory(); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if string(b) != tc.want {
			t.Errorf("history.file_size %q: the file holds %q, want %q", tc.size, b, tc.want)
		}
	}
}

// TestAnEmptyFileSizeIsTheSize checks that an empty history.file_size takes
// the value of history.size, as HISTFILESIZE takes the value of HISTSIZE
// when bash starts, and keeps it when the history grows later, as bash keeps
// HISTFILESIZE when HISTSIZE changes (rline D159). bash 5.3.20 started with
// HISTSIZE=3 on 2026-12-04 and kept the newest 3 lines of the file. Before,
// the module gave rline.NoHistoryLimit, which lets the file of rline grow
// without end now that rline appends to it.
func TestAnEmptyFileSizeIsTheSize(t *testing.T) {
	t.Parallel()
	name := filepath.Join(t.TempDir(), "history")
	opts, warnings := HistoryOptions(History{File: name, Size: "3"}, Program{})
	checkWarnings(t, warnings, "")
	p := newPrompt(t, opts...)
	if err := p.Set(rline.WithHistoryLimit(10)); err != nil {
		t.Fatal(err)
	}
	for i := range 10 {
		p.AddHistory("line " + strconv.Itoa(i))
	}
	if err := p.SaveHistory(); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	if want := "line 7\nline 8\nline 9\n"; string(b) != want {
		t.Errorf("the file holds %q, want %q", b, want)
	}
}

// TestAnEmptyValueGivesTheDefault checks that history.size,
// history.file_size and history.ignore give the default of rline when they
// are empty, or not a number, also over an option that came before them, as
// Session.Set gets them after New (rline D145). The maintainer decided on
// 2026-12-03 that the three options are always given. The defaults are those
// that rline documents: rline.DefaultHistoryEntries entries, as many entries
// in the file as in the history, and no filter (rline D159).
func TestAnEmptyValueGivesTheDefault(t *testing.T) {
	t.Parallel()
	const added = rline.DefaultHistoryEntries + 100
	for _, tc := range []struct {
		name     string
		h        History
		warnings []string
	}{
		{"empty", History{}, []string{""}},
		{"not a number", History{Size: "many", FileSize: "two"}, []string{
			`config.yaml: history.size: "many": not a whole number`,
			`config.yaml: history.file_size: "two": not a whole number`,
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			name := filepath.Join(t.TempDir(), "history")
			tc.h.File = name
			opts, warnings := HistoryOptions(tc.h, Program{})
			if tc.warnings[0] == "" {
				checkWarnings(t, warnings, "")
			} else if !slices.Equal(warnings, tc.warnings) {
				t.Errorf("the warnings are %q, want %q", warnings, tc.warnings)
			}
			// The options of the module come after options that set
			// each of the three to something else.
			all := make([]rline.Option, 0, 3+len(opts))
			all = append(all,
				rline.WithHistoryLimit(2),
				rline.WithHistoryFileLimit(1),
				rline.WithHistoryFilter(func(line, _ string) bool { return !strings.HasPrefix(line, "x") }),
			)
			p := newPrompt(t, append(all, opts...)...)
			for i := range added {
				p.AddHistory("x" + strconv.Itoa(i))
			}
			if got := len(p.History()); got != rline.DefaultHistoryEntries {
				t.Errorf("the history holds %d entries, want %d", got, rline.DefaultHistoryEntries)
			}
			if err := p.SaveHistory(); err != nil {
				t.Fatal(err)
			}
			b, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Count(string(b), "\n"); got != rline.DefaultHistoryEntries {
				t.Errorf("the file holds %d lines, want %d", got, rline.DefaultHistoryEntries)
			}
		})
	}
}

// TestHistoryFileFallsBackToTheProgram checks that an empty history.file
// takes the file of the program, and that "~/" is the home directory.
func TestHistoryFileFallsBackToTheProgram(t *testing.T) {
	t.Parallel()
	home, dir := t.TempDir(), t.TempDir()
	for _, tc := range []struct {
		file, def, want string
	}{
		{"", filepath.Join(dir, "default"), filepath.Join(dir, "default")},
		{filepath.Join(dir, "set"), filepath.Join(dir, "default"), filepath.Join(dir, "set")},
		{"~/history", "", filepath.Join(home, "history")},
	} {
		opts, warnings := HistoryOptions(History{File: tc.file}, Program{Home: home, HistoryFile: tc.def})
		checkWarnings(t, warnings, "")
		p := newPrompt(t, opts...)
		p.AddHistory("saved")
		if err := p.SaveHistory(); err != nil {
			t.Fatal(err)
		}
		if b, err := os.ReadFile(tc.want); err != nil || string(b) != "saved\n" {
			t.Errorf("history.file %q: %s holds %q, %v, want the line", tc.file, tc.want, b, err)
		}
	}
	// With neither, the history stays in memory.
	opts, _ := HistoryOptions(History{}, Program{Home: home})
	p := newPrompt(t, opts...)
	p.AddHistory("kept")
	if err := p.SaveHistory(); err != nil {
		t.Fatal(err)
	}
	// rline leaves the lock file .history.lock beside the history file of
	// the case above (rline D159), so it does not count.
	entries, _ := os.ReadDir(home)
	var names []string
	for _, e := range entries {
		if e.Name() != ".history.lock" {
			names = append(names, e.Name())
		}
	}
	if len(names) != 1 || names[0] != "history" {
		t.Errorf("the home directory holds %q, want only the history file of the case above", names)
	}
}

// TestHistoryIgnoreMatchesAsBash checks that history.ignore leaves lines out
// of the history as HISTIGNORE does in bash. Each want is what bash 5.3
// printed with history after the same lines, run as bash --norc -i under a
// pseudo-terminal on 2026-11-30, with HISTIGNORE set to the patterns joined
// with ":". The lines of the first and the "&" cases were typed. The others
// were given to history -s, which tests HISTIGNORE as a typed line does
// (rline D99), so that bash ran none of them. history.extglob stands for
// bash -O extglob, and env for the locale that bash started in. With no env,
// bash started with none of LC_ALL, LC_CTYPE and LANG, in the locale C.
func TestHistoryIgnoreMatchesAsBash(t *testing.T) {
	t.Parallel()
	const e = "\xc3\xa9"
	for _, tc := range []struct {
		name    string
		ignore  []string
		extglob bool
		env     map[string]string
		lines   []string
		want    []string
		// fault names the backlog item of a fault of the matcher of hail
		// that the case finds. The case is skipped until it is fixed.
		fault string
	}{
		{"globs", []string{"ls", "echo *"}, false, nil,
			[]string{"ls", "ls -l", "echo a", "echo", "true"}, []string{"ls -l", "echo", "true"}, ""},
		{"one character", []string{"l?:t*e"}, false, nil,
			[]string{"ls", "l", "lsx", "true", "tee", "tree x"}, []string{"l", "lsx", "tree x"}, ""},
		{"a class with a colon", []string{"[[:space:]]*:true"}, false, nil,
			[]string{" echo a", "true", "false", "space", "[[", "]]x"}, []string{"false", "space", "[[", "]]x"}, ""},
		{"the line before", []string{"&"}, false, nil,
			[]string{"echo a", "echo a", "echo b", "echo a", "echo a"}, []string{"echo a", "echo b", "echo a"}, ""},
		{"the line before and a glob", []string{"&", "ls"}, false, nil,
			[]string{"echo a", "ls", "echo a", "echo a"}, []string{"echo a"}, ""},
		{"an escaped colon", []string{`a\:b:c`}, false, nil,
			[]string{"a:b", "a", "b", "c", `a\:b`}, []string{"a", "b", `a\:b`}, ""},
		{"a quoted colon", []string{"'a:b':c"}, false, nil,
			[]string{"a:b", "'a:b'", "a", "c"}, []string{"a:b", "a"}, ""},
		{"an empty pattern", []string{"ls::x"}, false, nil,
			[]string{"ls", "x", "y"}, []string{"y"}, ""},
		{"extglob off", []string{"@(echo|true) x:y"}, false, nil,
			[]string{"echo x", "true x", "@(echo|true) x", "y"}, []string{"echo x", "true x"}, ""},
		{"extglob on", []string{"@(echo|true) x:y"}, true, nil,
			[]string{"echo x", "true x", "@(echo|true) x", "y", "false x"}, []string{"@(echo|true) x", "false x"}, ""},
		{"a colon in extglob, on", []string{"@(a:b|c)"}, true, nil,
			[]string{"a:b", "c", "@(a:b|c)", "@(a", "b|c)"}, []string{"@(a:b|c)", "@(a", "b|c)"}, ""},
		// With extglob off, bash splits the patterns at the colon in the
		// parentheses.
		{"a colon in extglob, off", []string{"@(a:b|c)"}, false, nil,
			[]string{"a:b", "c", "@(a:b|c)", "@(a", "b|c)"}, []string{"a:b", "c", "@(a:b|c)"}, ""},
		{"UTF-8", []string{"?"}, false, map[string]string{"LANG": "en_US.UTF-8"},
			[]string{e, "a", "ab"}, []string{"ab"}, ""},
		{"C", []string{"?"}, false, map[string]string{"LANG": "C"},
			[]string{e, "a", "ab"}, []string{e, "ab"}, ""},
		{"no locale", []string{"?"}, false, nil,
			[]string{e, "a"}, []string{e}, ""},
		{"utf8", []string{"?"}, false, map[string]string{"LANG": "en_US.utf8"},
			[]string{e}, nil, ""},
		{"LC_ALL wins", []string{"?"}, false, map[string]string{"LC_ALL": "C", "LC_CTYPE": "en_US.UTF-8", "LANG": "en_US.UTF-8"},
			[]string{e}, []string{e}, ""},
		{"LC_CTYPE wins over LANG", []string{"?"}, false, map[string]string{"LC_CTYPE": "en_US.UTF-8", "LANG": "C"},
			[]string{e}, nil, ""},
		{"LC_CTYPE C wins over LANG", []string{"?"}, false, map[string]string{"LC_CTYPE": "C", "LANG": "en_US.UTF-8"},
			[]string{e}, []string{e}, ""},
		{"an empty LC_ALL", []string{"?"}, false, map[string]string{"LC_ALL": "", "LANG": "en_US.UTF-8"},
			[]string{e}, nil, ""},
		{"a bracket in UTF-8", []string{"[\u00e9]"}, false, map[string]string{"LANG": "en_US.UTF-8"},
			[]string{e}, nil, ""},
		// glibc has no locale named UTF-8, and bash takes it as C. rline
		// does so on macOS too (rline D114).
		{"the bare name UTF-8", []string{"?"}, false, map[string]string{"LANG": "UTF-8"},
			[]string{e, "a", "ab"}, []string{e, "ab"}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if tc.fault != "" {
				t.Skipf("unchecked: the history after %q with HISTIGNORE %q, which waits for backlog item %s", tc.lines, tc.ignore, tc.fault)
			}
			env := tc.env
			opts, warnings := HistoryOptions(History{Ignore: tc.ignore, ExtGlob: tc.extglob}, Program{
				Getenv: func(key string) string { return env[key] },
			})
			checkWarnings(t, warnings, "")
			p := newPrompt(t, opts...)
			for _, line := range tc.lines {
				p.AddHistory(line)
			}
			if got := oldestFirst(p); !slices.Equal(got, tc.want) {
				t.Errorf("the history is %q, oldest first, want %q", got, tc.want)
			}
		})
	}
	// With no history.ignore, every line goes in, as in bash with
	// HISTIGNORE unset.
	opts, warnings := HistoryOptions(History{}, Program{})
	checkWarnings(t, warnings, "")
	p := newPrompt(t, opts...)
	p.AddHistory("ls")
	p.AddHistory("ls")
	if got, want := oldestFirst(p), []string{"ls", "ls"}; !slices.Equal(got, want) {
		t.Errorf("the history is %q, oldest first, want %q", got, want)
	}
	h := History{Ignore: []string{"ls", "exit", "&"}}
	if got, want := h.IgnoreList(), "ls:exit:&"; got != want {
		t.Errorf("the HISTIGNORE of %q is %q, want %q", h.Ignore, got, want)
	}
}

// TestUTF8LocaleNames checks the names of locales that the C library takes
// as UTF-8: glibc writes the codeset as UTF-8 or utf8, and a modifier can
// follow it after "@". The bare name UTF-8 is not UTF-8 on any system. On
// Linux with glibc 2.44, "LANG=UTF-8 locale charmap" printed ANSI_X3.4-1968
// on 2026-11-30, as for LANG=C (rline D114).
func TestUTF8LocaleNames(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]bool{
		"en_US.UTF-8":      true,
		"en_US.utf8":       true,
		"C.UTF-8":          true,
		"de_DE.UTF-8@euro": true,
		"UTF-8":            false,
		"utf8":             false,
		"":                 false,
		"C":                false,
		"POSIX":            false,
		"en_US":            false,
		"en_US.ISO-8859-1": false,
		"de_DE@euro":       false,
		"ja_JP.eucJP":      false,
	} {
		if got := isUTF8Locale(func(string) string { return name }); got != want {
			t.Errorf("the locale %q is UTF-8: %v, want %v", name, got, want)
		}
	}
}

// testStyle is a style file whose entries give each kind of color.
const testStyle = `{
  "name": "test",
  "default": "#111111 bg:#000000",
  "captures": {
    "keyword": "bold #c678dd",
    "string": "#ansi208",
    "comment": "italic underline bg:#ansidarkred",
    "function.builtin": "#00ff00"
  }
}`

// onedark stands for the bundled onedark: one entry, that no other style
// has.
var onedark = &styles.Style{Name: "onedark", Captures: map[string]styles.Entry{
	"keyword": {Fg: styles.Color{Kind: styles.ColorRGB, Value: 0xabcdef}},
}}

// testProgram returns a program with the captures of a grammar, the
// bundled styles test and onedark, and the style file test.json in dir.
func testProgram(t *testing.T) Program {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "test.json"), []byte(testStyle), 0o600); err != nil {
		t.Fatal(err)
	}
	return Program{
		Dir:      dir,
		Home:     dir,
		Captures: []string{"keyword", "string", "comment", "function", "function.builtin", "variable", "_predicate"},
		Lookup: func(name string) (*styles.Style, bool) {
			switch name {
			case "test":
				s, err := styles.Parse([]byte(testStyle))
				if err != nil {
					t.Fatal(err)
				}
				return s, true
			case "onedark":
				return onedark, true
			}
			return nil, false
		},
	}
}

// TestStyleIsANameOrAPath checks how editor.style finds its style: a name
// from the program, a path relative to the directory of config.yaml, a path
// in the home directory, or an absolute path. A style that cannot be read
// gives a warning and onedark (hail D33).
func TestStyleIsANameOrAPath(t *testing.T) {
	t.Parallel()
	p := testProgram(t)
	bad := filepath.Join(p.Dir, "bad.json")
	if err := os.WriteFile(bad, []byte(`{"name": ""}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		style, want, warning string
	}{
		{"", "onedark", ""},
		{"test", "test", ""},
		{"test.json", "test", ""},
		{"./test.json", "test", ""},
		{"~/test.json", "test", ""},
		{filepath.Join(p.Dir, "test.json"), "test", ""},
		{"dracula", "onedark", `config.yaml: editor.style: "dracula": unknown style: the style is onedark`},
		{"missing.json", "onedark", "config.yaml: editor.style: reading the style file " + filepath.Join(p.Dir, "missing.json")},
		{"bad.json", "onedark", "config.yaml: editor.style: reading the style file " + bad},
	} {
		_, s, warnings := EditorOptions(Editor{Color: true, Style: tc.style}, p)
		switch {
		case tc.warning == "" && len(warnings) != 0:
			t.Errorf("editor.style %q: the warnings are %q, want none", tc.style, warnings)
		case tc.warning != "" && (len(warnings) != 1 || !strings.HasPrefix(warnings[0], tc.warning) ||
			!strings.HasSuffix(warnings[0], ": the style is onedark")):
			t.Errorf("editor.style %q: the warnings are %q, want one that starts %q and ends with onedark", tc.style, warnings, tc.warning)
		}
		if s == nil || s.Style == nil || s.Style.Name != tc.want {
			t.Errorf("editor.style %q: the style is %v, want %s", tc.style, s, tc.want)
		}
	}
}

// TestIsStylePath checks which values of editor.style are paths: those
// with a slash or a backslash, those that end in ".json", and absolute
// ones (hail D33).
func TestIsStylePath(t *testing.T) {
	t.Parallel()
	for value, want := range map[string]bool{
		"onedark": false, "github-dark": false, "a/b": true, `a\b`: true,
		"x.json": true, "~/x": true, filepath.Join(string(filepath.Separator), "x"): true,
	} {
		if got := IsStylePath(value); got != want {
			t.Errorf("IsStylePath(%q) is %t, want %t", value, got, want)
		}
	}
}

// TestStylesGiveEachCaptureASpec checks the spec of the style of rline for
// each capture: from the entry of the style, with the fonts and each kind of
// color, from the default for a capture that the style does not name, and
// from editor.styles over the style. The specs are those that rline reads
// (README.md of rline), written from the entries of testStyle.
func TestStylesGiveEachCaptureASpec(t *testing.T) {
	t.Parallel()
	p := testProgram(t)
	overrides := map[string]string{
		"string":      "bold #ff0000",
		"function":    "underline ansi-teal",
		"variable":    "",
		"never.given": "#123456",
	}
	_, s, warnings := EditorOptions(Editor{Color: true, Style: "test", Styles: overrides}, p)
	checkWarnings(t, warnings, "")
	for capture, want := range map[string]string{
		"keyword": "bold color=#c678dd",
		// The style says #ansi208, and editor.styles wins.
		"string":  "bold color=#ff0000",
		"comment": "italic underline ansi-bgcolor=1",
		// The default has no background, as Lookup of transit gives it.
		"number": "color=#111111",
		// An rline spec stays as it is, and a dotted name takes the entry
		// of its longest prefix in editor.styles before the style.
		"function":         "underline ansi-teal",
		"function.builtin": "underline ansi-teal",
		"keyword.function": "bold color=#c678dd",
		// Empty takes the color off.
		"variable": "",
	} {
		if got := s.Spec(capture); got != want {
			t.Errorf("the spec of %s is %q, want %q", capture, got, want)
		}
	}
	// The string #ansi208 of the style keeps its number.
	_, s, _ = EditorOptions(Editor{Color: true, Style: "test"}, p)
	if got, want := s.Spec("string"), "ansi-color=208"; got != want {
		t.Errorf("the spec of string is %q, want %q", got, want)
	}
}

// TestSpecLanguageFindsTheEntryOfALanguage checks SpecLanguage with the
// bundled onedark of transit/styles v0.8.0 (rline D144). Each want is
// written from the entries of themes/onedark.json there: "keyword" is
// #c678dd, "keyword.postgres" and "keyword.sqlite3" are #61afef,
// "keyword.function" is #c678dd, "type" is #e5c07b, and "type.postgres" and
// "function.postgres" are #abb2bf. It has no entry for python. The default
// is #abb2bf with a background, which Lookup leaves out. editor.styles wins
// over the style, as Spec finds its entry, by the capture name and its
// prefixes, without the language.
func TestSpecLanguageFindsTheEntryOfALanguage(t *testing.T) {
	t.Parallel()
	onedark, ok := styles.Get("onedark")
	if !ok {
		t.Fatal("transit/styles has no onedark")
	}
	plain := newStyles(onedark, nil, nil)
	for _, tc := range []struct {
		capture, language, want string
	}{
		{"keyword", "postgres", "color=#61afef"},
		{"keyword", "sqlite3", "color=#61afef"},
		// No entry for the language, so the entry of the capture.
		{"keyword", "python", "color=#c678dd"},
		{"keyword", "", "color=#c678dd"},
		// keyword.operator.postgres is not there, and keyword.postgres
		// wins over keyword.operator.
		{"keyword.operator", "postgres", "color=#61afef"},
		{"type", "postgres", "color=#abb2bf"},
		{"type", "python", "color=#e5c07b"},
		// Nothing for the name, so the default, without its background.
		{"nothing.here", "postgres", "color=#abb2bf"},
	} {
		if got := plain.SpecLanguage(tc.capture, tc.language); got != tc.want {
			t.Errorf("the spec of %s in %q is %q, want %q", tc.capture, tc.language, got, tc.want)
		}
	}
	// With no language, it is Spec.
	if got, want := plain.SpecLanguage("keyword.function", ""), plain.Spec("keyword.function"); got != want || got != "color=#c678dd" {
		t.Errorf("the spec of keyword.function with no language is %q, and Spec gives %q, want color=#c678dd", got, want)
	}
	overrides := map[string]string{
		"keyword":           "bold #ff0000",
		"type":              "underline ansi-teal",
		"function.postgres": "#000001",
	}
	over := newStyles(onedark, overrides, nil)
	for _, tc := range []struct {
		capture, language, want string
	}{
		// editor.styles wins over keyword.postgres of the style.
		{"keyword", "postgres", "bold color=#ff0000"},
		{"keyword.operator", "postgres", "bold color=#ff0000"},
		{"type", "postgres", "underline ansi-teal"},
		// A name of editor.styles with the language is a capture name
		// like any other, and the capture function is not it. So the
		// style gives function.postgres.
		{"function", "postgres", "color=#abb2bf"},
	} {
		if got := over.SpecLanguage(tc.capture, tc.language); got != tc.want {
			t.Errorf("with editor.styles, the spec of %s in %q is %q, want %q", tc.capture, tc.language, got, tc.want)
		}
	}
	if got := newStyles(nil, nil, nil).SpecLanguage("keyword", "postgres"); got != "" {
		t.Errorf("with no style, the spec of keyword in postgres is %q, want none", got)
	}
}

// recorder keeps the styles that Define gives it.
type recorder map[string]string

// DefineStyle satisfies the interface of Define.
func (r recorder) DefineStyle(name, spec string) { r[name] = spec }

// TestDefineNamesTheCaptures checks that Define gives a style of rline to
// each capture of the program that has a color, and to nothing else: not to
// a capture that editor.styles took the color off, not to a predicate, and
// not to a name of editor.styles that the grammar never gives.
func TestDefineNamesTheCaptures(t *testing.T) {
	t.Parallel()
	p := testProgram(t)
	_, s, _ := EditorOptions(Editor{Color: true, Style: "test", Styles: map[string]string{
		"variable": "", "never.given": "#123456",
	}}, p)
	got := recorder{}
	s.Define(got)
	want := recorder{
		"config-keyword":          "bold color=#c678dd",
		"config-string":           "ansi-color=208",
		"config-comment":          "italic underline ansi-bgcolor=1",
		"config-function":         "color=#111111",
		"config-function-builtin": "color=#00ff00",
	}
	if !maps.Equal(got, want) {
		t.Errorf("Define gave %q, want %q", got, want)
	}
	for capture, name := range map[string]string{"keyword": "config-keyword", "variable": "", "never.given": "", "_predicate": ""} {
		if got := s.Name(capture); got != name {
			t.Errorf("the name of %s is %q, want %q", capture, got, name)
		}
	}
}

// TestColorOffDrawsNoColor checks that editor.color off gives no colors and
// no highlighter, and turns the color of rline off, and that on leaves the
// color of rline to the program.
func TestColorOffDrawsNoColor(t *testing.T) {
	t.Parallel()
	p := testProgram(t)
	var asked int
	p.Highlighter = func(*Styles) rline.Highlighter {
		asked++
		return rline.HighlighterFunc(func(*rline.LineStyle) {})
	}
	opts, s, _ := EditorOptions(Editor{Color: false}, p)
	if s != nil || asked != 0 || len(opts) != 1 {
		t.Errorf("color off gave styles %v, asked for the highlighter %d times, and gave %d options, want nil, 0 and 1", s, asked, len(opts))
	}
	opts, s, _ = EditorOptions(DefaultEditor(), p)
	if s == nil || asked != 1 || len(opts) != 1 {
		t.Errorf("color on gave styles %v, asked for the highlighter %d times, and gave %d options, want styles, 1 and 1", s, asked, len(opts))
	}
	if !Default().Editor.Color {
		t.Error("editor.color is off by default")
	}
}

// TestViWinsOverTheUserInputrc checks that editor.vi gives vi mode over an
// inputrc file that sets emacs, and that editor.bindings go to the keymap of
// vi mode, as hail D27 says, after the file of the user (hail D14). The case
// "vi with bindings" holds both halves of D102: the line "set editing-mode
// vi" in front of the bindings puts the binding in vi-insert, and the line
// after them wins over the "set editing-mode emacs" of the bindings.
func TestViWinsOverTheUserInputrc(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "inputrc")
	if err := os.WriteFile(file, []byte("set editing-mode emacs\n\"\\C-xa\": end-of-line\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name     string
		editor   Editor
		mode     string
		bindings []rline.Binding
		keymap   string
	}{
		{"vi", Editor{Vi: true}, "vi", nil, "vi-insert"},
		{"vi with bindings", Editor{Vi: true, Bindings: []string{`"\C-xa": beginning-of-line`, "set editing-mode emacs"}},
			"vi", []rline.Binding{{Keys: `\C-xa`, Command: "beginning-of-line"}}, "vi-insert"},
		{"bindings", Editor{Bindings: []string{`"\C-xa": beginning-of-line`}},
			"emacs", []rline.Binding{{Keys: `\C-xa`, Command: "beginning-of-line"}}, "emacs"},
		{"neither", Editor{}, "emacs", []rline.Binding{{Keys: `\C-xa`, Command: "end-of-line"}}, "emacs"},
	} {
		opts, _, _ := EditorOptions(tc.editor, Program{})
		p := newPrompt(t, append([]rline.Option{rline.WithInputrcFile(file)}, opts...)...)
		if n := p.Notices(); len(n) != 0 {
			t.Errorf("%s: notices: %q", tc.name, n)
		}
		if got := p.Variables()["editing-mode"]; got != tc.mode {
			t.Errorf("%s: editing-mode is %q, want %q", tc.name, got, tc.mode)
		}
		all, err := p.Bindings(tc.keymap)
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range tc.bindings {
			if !slices.Contains(all, b) {
				t.Errorf("%s: %s does not bind %s to %s", tc.name, tc.keymap, b.Keys, b.Command)
			}
		}
	}
}

// TestOptionsJoinsTheStanzas checks that Options gives the options, the
// colors and the warnings of both stanzas.
func TestOptionsJoinsTheStanzas(t *testing.T) {
	t.Parallel()
	p := testProgram(t)
	p.Highlighter = func(*Styles) rline.Highlighter { return rline.HighlighterFunc(func(*rline.LineStyle) {}) }
	c := Default()
	c.History.Size = "x"
	c.Editor.Style = "nothing"
	r := Options(c, p)
	if len(r.Warnings) != 2 || !strings.HasPrefix(r.Warnings[0], "config.yaml: history.size:") ||
		!strings.HasPrefix(r.Warnings[1], "config.yaml: editor.style:") {
		t.Errorf("the warnings are %q, want history.size and then editor.style", r.Warnings)
	}
	hopts, _ := HistoryOptions(c.History, p)
	eopts, _, _ := EditorOptions(c.Editor, p)
	if len(eopts) == 0 || len(r.Options) != len(hopts)+len(eopts) || r.Styles == nil {
		t.Errorf("Options gave %d options and styles %v, want %d and styles", len(r.Options), r.Styles, len(hopts)+len(eopts))
	}
}

// TestErrorsAreConstants checks that each sentinel error is a constant of
// type Error whose text is its name without Err, split into words (rline
// D17).
func TestErrorsAreConstants(t *testing.T) {
	t.Parallel()
	for name, err := range map[string]Error{"ErrUnknownStyle": ErrUnknownStyle, "ErrNotAWholeNumber": ErrNotAWholeNumber} {
		var words []string
		for i, r := range strings.TrimPrefix(name, "Err") {
			if r >= 'A' && r <= 'Z' && i > 0 {
				words = append(words, " ")
			}
			words = append(words, strings.ToLower(string(r)))
		}
		if want := strings.Join(words, ""); err.Error() != want {
			t.Errorf("%s reads %q, want %q", name, err.Error(), want)
		}
	}
	if _, err := testProgram(t).LoadStyle("none"); !errors.Is(err, ErrUnknownStyle) {
		t.Errorf("an unknown name gave %v, want ErrUnknownStyle", err)
	}
	if _, err := testProgram(t).LoadStyle("none.json"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a missing file gave %v, want fs.ErrNotExist", err)
	}
}

// TestTheBundledStylesAreNotLinked checks that a program that uses the
// package does not link the bundled styles of transit, which hold 600 KB of
// JSON, unless it calls styles.Get itself (hail D33). The second program
// calls it, which shows that the symbol is there to be found.
func TestTheBundledStylesAreNotLinked(t *testing.T) {
	if testing.Short() {
		t.Skip("-short: the bundled styles were not looked for in a build")
	}
	t.Parallel()
	for _, tc := range []struct {
		name, lookup string
		linked       bool
	}{
		{"its own table", "func(string) (*styles.Style, bool) { return nil, false }", false},
		{"styles.Get", "styles.Get", true},
	} {
		dir := t.TempDir()
		src := "package main\n\nimport (\n\t\"github.com/xo/rline/config\"\n\t\"github.com/xo/transit/styles\"\n)\n\n" +
			"func main() {\n\tr := config.Options(config.Default(), config.Program{Lookup: " + tc.lookup + "})\n\tprintln(len(r.Options))\n}\n"
		main := filepath.Join(dir, "main.go")
		if err := os.WriteFile(main, []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
		bin := filepath.Join(dir, "prog")
		if out, err := exec.Command("go", "build", "-o", bin, main).CombinedOutput(); err != nil {
			t.Fatalf("%s: building: %v\n%s", tc.name, err, out)
		}
		out, err := exec.Command("go", "tool", "nm", bin).Output()
		if err != nil {
			t.Fatalf("%s: go tool nm: %v", tc.name, err)
		}
		if got := strings.Contains(string(out), "github.com/xo/transit/styles.files"); got != tc.linked {
			t.Errorf("%s: the bundled styles are linked: %t, want %t", tc.name, got, tc.linked)
		}
	}
}
