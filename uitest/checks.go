package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// checkSessions are the sessions that check a decision in a real terminal,
// where before only a pseudo-terminal and the screen model of the tests
// checked it. Each is Watch: a person looks at the screenshots. Most come in
// pairs, one in rline and one in GNU bash, with the same keys in the same
// terminal, because bash 5.3 is the reference for what rline draws (D113).
func checkSessions() []Session {
	// tall is A 20 times, then B 20 times, and so on, so that each row of
	// a tall prompt on a terminal 20 columns wide shows which row it is.
	var tall strings.Builder
	for c := 'A'; c <= 'H'; c++ {
		tall.WriteString(strings.Repeat(string(c), 20))
	}
	letters := tall.String()
	slow := func(text string) Step { return Step{Text: text, Wait: hintSettle} }
	slowKey := func(name string) Step { return Step{Key: name, Wait: hintSettle} }
	cafe := []Step{Typing("caf"), Typing("é"), Typing(" ok"), Press("alt+b"), Press("alt+b"), Press("ctrl+e")}
	meta := []string{"set meta-flag on", "set input-meta on", "set convert-meta off", "set output-meta on"}
	hscroll := []Step{
		slow("select alpha, beta, gamma, delta from t where co"),
		slowKey("ctrl+a"), slowKey("alt+f"), slowKey("alt+f"), slowKey("alt+f"), slowKey("ctrl+e"),
		Resize(40, 10), Resize(24, 10), slowKey("ctrl+a"), slowKey("ctrl+e"),
	}
	question := func(text string) []Step {
		return []Step{
			slow(text),
			slowKey("Tab"), slowKey("Tab"), slow("y"),
			slowKey("Tab"), slowKey("Tab"), slow("n"),
			slowKey("Tab"), slowKey("Tab"), slowKey("ctrl+c"),
		}
	}
	return slices.Concat(
		pair(Session{
			Name:  "c-locale",
			About: "Backlog item 112, D112: the C locale with no inputrc. convert-meta is on, so each byte of é is a key with Meta and nothing goes into the line.",
			Env:   []string{"LC_ALL=C"},
			Keys:  cafe,
		}),
		pair(Session{
			Name:    "c-locale-meta",
			About:   "Backlog item 112, D112: the C locale with the four meta variables of /etc/inputrc. Each byte of é goes into the line as a character of its own, one column wide.",
			Env:     []string{"LC_ALL=C"},
			Inputrc: meta,
			Keys:    cafe,
		}),
		pair(Session{
			Name:     "latin1",
			About:    "Backlog item 112, D111: a terminal and a locale in Latin-1. é is the one byte E9, and a letter.",
			Setup:    latin1Locale,
			Keys:     cafe,
			Terminal: "gnome-terminal-latin1",
		}),
		pair(Session{
			Name:   "tall-text",
			About:  "Backlog item 123: text that pushes a prompt of three rows off a terminal of 5 rows, then C-a, X, C-e, Y and M-b, as in TestAPromptTallerThanTheTerminal.",
			Prompt: letters[:50],
			Cols:   20, Rows: 5,
			Keys: []Step{
				Typing(strings.Repeat("a", 40) + strings.Repeat("b", 40) + strings.Repeat("c", 30)),
				Press("ctrl+a"), Typing("X"), Press("ctrl+e"), Typing("Y"), Press("alt+b"),
			},
		}),
		pair(Session{
			Name:   "tall-prompt",
			About:  "Backlog item 123: a prompt of seven rows on a terminal of 5 rows, then C-a and X, as in TestAPromptTallerThanTheTerminal.",
			Prompt: letters[:130],
			Cols:   20, Rows: 5,
			Keys: []Step{
				Typing("abc"), Typing("defghijklmnopq"), Typing("rstuvwxyz"), Press("ctrl+a"), Typing("X"),
			},
		}),
		pair(Session{
			Name:  "tall-interrupt",
			About: "Backlog item 140, D134: Ctrl-C on a line of 8 rows on a terminal of 5, after C-a. The cursor goes to the row below the screen, which stays empty, and the next prompt starts below it.",
			Cols:  20, Rows: 5,
			Keys: []Step{
				Typing(strings.Repeat("abcdefghij", 16)[:158]), Press("ctrl+a"), Press("ctrl+c"), Typing("x"),
			},
		}),
		[]Session{
			Session{
				Name:    "question-rline",
				About:   "Backlog item 140, D134: the question before a list of completions, on a row of its own, answered y, then n, then Ctrl-C. The SQL example, with Tab bound to complete.",
				Watch:   true,
				Inputrc: []string{"set completion-query-items 2", `"\t": complete`},
				Keys:    question("select se"),
			},
			Session{
				Name:    "question-bash",
				About:   "Backlog item 140, D134: the same question in GNU bash, which completes the names of variables.",
				Watch:   true,
				Program: progBash,
				Inputrc: []string{"set completion-query-items 2"},
				Keys:    question("echo $BASH_"),
			},
			Session{
				Name:    "hscroll-rline",
				About:   "Backlog item 137, D126: horizontal-scroll-mode on a terminal of 30 columns. The row scrolls, isocline's menu opens below it, and the terminal is resized to 40 and then 24 columns.",
				Watch:   true,
				Inputrc: []string{"set horizontal-scroll-mode on"},
				Cols:    30, Rows: 10,
				Keys: slices.Concat(hscroll[:1], []Step{slowKey("Tab"), slowKey("Escape")}, hscroll[1:]),
			},
			Session{
				Name:    "hscroll-bash",
				About:   "Backlog item 137, D126: the same row in GNU bash, with no menu.",
				Watch:   true,
				Program: progBash,
				Prompt:  "sql> ",
				Inputrc: []string{"set horizontal-scroll-mode on"},
				Cols:    30, Rows: 10,
				Keys: hscroll,
			},
			Session{
				Name:  "background",
				About: "Backlog item 20: a row with a background color that the markup leaves open, on a screen that scrolls. The color must stop at the end of the text.",
				Watch: true,
				Rows:  8, Cols: Cols,
				Keys: []Step{
					Typing(`\color`), Press("Return"),
					Typing(`\color`), Press("Return"),
					Typing(`\color`), Press("Return"),
				},
			},
			Session{
				Name:  "completion-pick",
				About: "Backlog item 21: a pick from the completion menu by its number. The line that ran says whether the 2 picked the second word or went into the line.",
				Watch: true,
				Keys: []Step{
					slow("se"), slowKey("Tab"), slow("2"), slow(";"), Press("Return"),
				},
			},
		},
	)
}

// pair returns s twice: once in the bash example, named with "-rline", and
// once in GNU bash, named with "-bash".
func pair(s Session) []Session {
	r, b := s, s
	r.Name, r.Program, r.Watch = s.Name+"-rline", progBashExample, true
	b.Name, b.Program, b.Watch = s.Name+"-bash", progBash, true
	b.About = s.About + " This is GNU bash."
	return []Session{r, b}
}

// latin1Locale builds the locale en_US.ISO-8859-1 in home with localedef,
// and returns the environment that selects it. A locale that is not built
// does not exist for bash, which then reads the C locale. rline reads only
// the name.
func latin1Locale(home string) ([]string, error) {
	dir := filepath.Join(home, "locale")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("making the directory of the locale: %w", err)
	}
	cmd := exec.Command("localedef", "-i", "en_US", "-f", "ISO-8859-1", filepath.Join(dir, "en_US.ISO-8859-1"))
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("building the locale en_US.ISO-8859-1: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return []string{"LOCPATH=" + dir, "LANG=en_US.ISO-8859-1", "LC_ALL=en_US.ISO-8859-1"}, nil
}
