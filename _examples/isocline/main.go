// Command isocline is the sample program of isocline, isocline/test/example.c,
// written with rline.
//
// It exists so that a session recorded from the C program can be compared
// with the same session on rline, screen for screen. On Windows a recording
// is the screen of the console after each step, and the test that compares
// the two is TestExampleMatchesTheC in internal/capture (D135). So this
// program does what the C program does, in the same order, with the same
// words, and it is not a model of how to use rline: the SQL and bash examples
// are that.
//
// Run it from the root of the repository with:
//
//	go run ./_examples/isocline
//
// exit, an empty line or Ctrl-D leaves.
package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/xo/rline"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

// run reads lines until the input ends, or until exit or an empty line.
func run() error {
	// The C program calls setlocale(LC_ALL, "C.UTF-8") first. rline reads
	// the locale from the same variables that setlocale reads, so this sets
	// the variable instead. Without it, a terminal with no locale counts
	// the ε of the prompt as two characters of one byte each.
	if err := os.Setenv("LC_ALL", "C.UTF-8"); err != nil {
		return fmt.Errorf("setting the locale: %w", err)
	}
	p, err := rline.New(
		// The C program keeps 200 entries in history.txt, in the working
		// directory. The name does not show on the screen, so this one has a
		// name of its own, which .gitignore holds, as the other examples do.
		rline.WithHistoryFile("rline_example_isocline_history"),
		rline.WithHistoryLimit(200),
		rline.WithCompleter(rline.CompleterFunc(complete)),
		rline.WithHighlighter(rline.HighlighterFunc(highlight)),
		rline.WithAutoTab(true),
		// These are on in the C by default, and off in rline unless a
		// program turns them on.
		rline.WithColor(true),
		rline.WithMultiline(true),
		rline.WithMultilineIndent(true),
		rline.WithHints(true),
		rline.WithInlineHelp(true),
		rline.WithBraceMatching(true),
		rline.WithBraceInsertion(true),
		rline.WithCompletionMenu(true),
	)
	if err != nil {
		return fmt.Errorf("starting the reader: %w", err)
	}
	defer func() { _ = p.Close() }()
	// F1 shows the help screen in the C. No key runs it in rline unless a
	// program binds one. A terminal sends \eOP for F1, and rline makes
	// \e[11~ from F1 on a Windows console.
	for _, seq := range []string{`\eOP`, `\e[11~`} {
		if err := p.Bind("", seq, "rline-help"); err != nil {
			return fmt.Errorf("binding F1 to the help screen: %w", err)
		}
	}
	p.DefineStyle("kbd", "gray underline")
	p.DefineStyle("rline-prompt", "ansi-maroon")
	out := p.Markup()
	_, _ = io.WriteString(out, "[b]Isocline[/b] sample program:\n"+
		"- Type 'exit' to quit. (or use [kbd]ctrl-d[/]).\n"+
		"- Press [kbd]F1[/] for help on editing commands.\n"+
		"- Use [kbd]shift-tab[/] for multiline input. (or [kbd]ctrl-enter[/], or [kbd]ctrl-j[/])\n"+
		"- Type 'p' (or 'id', 'f', or 'h') followed by tab for completion.\n"+
		"- Type 'fun' or 'int' to see syntax highlighting\n"+
		"- Use [kbd]ctrl-r[/] to search the history.\n\n")
	for {
		line, err := p.ReadLine("isoclinε")
		switch {
		case errors.Is(err, io.EOF), errors.Is(err, rline.ErrInterrupted):
			// The C returns NULL for both, and leaves.
			_, _ = io.WriteString(out, "done\n")
			return nil
		case err != nil:
			return fmt.Errorf("reading a line: %w", err)
		}
		// The line goes through the markup, as ic_printf puts it there.
		_, _ = fmt.Fprintf(out, "[gray]-----[/]\n%s\n[gray]-----[/]\n", line)
		if line == "exit" || line == "" {
			_, _ = io.WriteString(out, "done\n")
			return nil
		}
	}
}

// complete offers the names of files, and then the words of the C program,
// for the last word before the cursor, as ic_complete_filename and
// ic_complete_word do there.
func complete(c *rline.Completion, prefix string) {
	word := prefix
	if i := strings.LastIndexAny(word, " \t\r\n"); i >= 0 {
		word = word[i+1:]
	}
	if !completeFilename(c, word) {
		return
	}
	// ic_complete_word cuts the word at a separator as well as at a space.
	if i := strings.LastIndexAny(word, ",.;:/\\(){}[]"); i >= 0 {
		word = word[i+1:]
	}
	completeWord(c, word)
}

// completeFilename offers the files whose names start with word, in the
// working directory and in the other roots of the C program. It reports
// whether more completions are wanted.
func completeFilename(c *rline.Completion, word string) bool {
	dir, base := "", word
	if i := strings.LastIndexAny(word, `/\`); i >= 0 {
		dir, base = word[:i+1], word[i+1:]
	}
	// The C program searches all three roots on every system. A root that
	// is not there gives nothing.
	roots := []string{".", "/usr/local", `c:\Program Files`}
	if filepath.IsAbs(word) {
		roots = []string{""}
	}
	for _, root := range roots {
		entries, err := os.ReadDir(filepath.Join(root, dir))
		if err != nil {
			continue
		}
		for _, entry := range entries {
			name := entry.Name()
			if len(name) < len(base) || !strings.EqualFold(name[:len(base)], base) {
				continue
			}
			cand := rline.Candidate{Replacement: dir + name, DeleteBefore: len(word), Suffix: " "}
			if entry.IsDir() {
				cand.Mode, cand.Suffix = fs.ModeDir, ""
			}
			if !c.AddCandidate(cand) {
				return false
			}
		}
	}
	return true
}

// completeWord offers the words of the C program that start with word.
func completeWord(c *rline.Completion, word string) {
	add := func(replacement, display, help string) bool {
		return c.AddCandidate(rline.Candidate{
			Replacement: replacement, Display: display, Help: help,
			DeleteBefore: len(word), Suffix: " ",
		})
	}
	for _, w := range []string{"print", "println", "printer", "printsln", "prompt"} {
		if hasPrefixFold(w, word) && !add(w, "", "") {
			return
		}
	}
	switch {
	case word == "f":
		// Unicode, and a word that replaces "f" with something else.
		for _, w := range []string{"banana 🍌 etc.", "〈pear〉with brackets", "猕猴桃 wide", "apples 🍎", "zero\u200dwidth-joiner"} {
			if !add(w, "", "") {
				return
			}
		}
	case word == "id":
		for _, w := range [][3]string{
			{"(x) => x", "D — (x) => x", "identity function in D"},
			{`\x -> x`, `Haskell — \x -> x`, "identity_bot function in Haskell"},
			{`\x => x`, `Idris — \x => x`, "dependent identity function in Idris"},
			{"fn(x){ x }", "Koka — fn(x){ x }", "total identity function in Koka"},
			{"fun x -> x", "Ocaml — fun x -> x", "identity lambda in OCaml"},
		} {
			if !add(w[0], w[1], w[2]) {
				return
			}
		}
	case word != "" && hasPrefixFold("hello isocline ", word):
		for i := range 100000 {
			if !add(fmt.Sprintf("hello isocline %03d", i+1), "", "") {
				return
			}
		}
	}
}

// hasPrefixFold reports whether s starts with prefix, with case ignored, as
// ic_istarts_with does.
func hasPrefixFold(s, prefix string) bool {
	return len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix)
}

// Words that the highlighter marks.
var (
	keywords = []string{"fun", "static", "const", "struct"}
	controls = []string{"return", "if", "then", "else"}
	types    = []string{"int", "double", "char", "void"}
)

// highlight marks keywords, control words, types, numbers and line comments,
// as the highlighter of the C program does.
func highlight(l *rline.LineStyle) {
	input := l.Text()
	for i := 0; i < len(input); {
		if n := matchToken(input, i, keywords); n > 0 {
			l.Style(i, n, "keyword")
			i += n
			continue
		}
		if n := matchToken(input, i, controls); n > 0 {
			l.Style(i, n, "plum")
			i += n
			continue
		}
		if n := matchToken(input, i, types); n > 0 {
			l.Style(i, n, "type")
			i += n
			continue
		}
		if n := digits(input, i); n > 0 {
			l.Style(i, n, "number")
			i += n
			continue
		}
		if strings.HasPrefix(input[i:], "//") {
			n := strings.IndexByte(input[i:], '\n')
			if n < 0 {
				n = len(input) - i
			}
			l.Style(i, n, "comment")
			i += n
			continue
		}
		i++
	}
}

// matchToken returns the length of the word in words that starts at i, when
// it stands alone: no letter, digit or underscore sits on either side, as
// ic_match_any_token with ic_char_is_idletter decides.
func matchToken(input string, i int, words []string) int {
	if i > 0 && isIDLetter(input[i-1]) {
		return 0
	}
	for _, w := range words {
		end := i + len(w)
		if strings.HasPrefix(input[i:], w) && (end == len(input) || !isIDLetter(input[end])) {
			return len(w)
		}
	}
	return 0
}

// digits returns the length of the run of digits at i, when it is a token
// of its own, as ic_is_token with ic_char_is_digit decides.
func digits(input string, i int) int {
	if i > 0 && isDigit(input[i-1]) {
		return 0
	}
	n := 0
	for i+n < len(input) && isDigit(input[i+n]) {
		n++
	}
	return n
}

// isIDLetter reports whether c can be part of an identifier, as
// ic_char_is_idletter decides: a letter, a digit, an underscore, a dash, or
// any byte of a character outside ASCII.
func isIDLetter(c byte) bool {
	return c == '_' || c == '-' || isDigit(c) || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

// isDigit reports whether c is an ASCII digit.
func isDigit(c byte) bool {
	return c >= '0' && c <= '9'
}
