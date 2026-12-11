package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// winCols and winRows are the size of the terminal of the run in progress,
// in characters. A resize on macOS measures the size of one cell from them,
// so they follow each resize, and not only the size that the terminal
// opened at. On Linux and Windows a resize reads the size in cells from the
// terminal of the program instead, so nothing there reads them.
var winCols, winRows int //nolint:unused // read only on macOS

// programArgs returns the environment and the command line of the program of
// s, and writes the inputrc file of s into home.
func programArgs(bins programs, s Session, log, home string) (env, argv []string, err error) {
	inputrc := filepath.Join(home, "inputrc")
	var text string
	if len(s.Inputrc) != 0 {
		text = strings.Join(s.Inputrc, "\n") + "\n"
	}
	if err := os.WriteFile(inputrc, []byte(text), 0o644); err != nil {
		return nil, nil, fmt.Errorf("writing the inputrc file: %w", err)
	}
	env = append([]string{"INPUTRC=" + inputrc}, s.Env...)
	if s.Setup != nil {
		more, err := s.Setup(home)
		if err != nil {
			return nil, nil, fmt.Errorf("preparing the session %s: %w", s.Name, err)
		}
		env = append(env, more...)
	}
	prompt := s.Prompt
	if prompt == "" {
		prompt = "$ "
	}
	switch s.Program {
	case progSQL:
		argv = []string{bins.sql, "-log", log}
		// A session that is not about hints turns them off, so that a key
		// that comes late cannot draw one in the middle of a word. A session
		// about hints waits longer than DefaultHintDelay before one is drawn,
		// for the same reason.
		if s.Hints {
			argv = append(argv, "-hint-delay", hintDelay.String())
		} else {
			argv = append(argv, "-hints=false")
		}
		if len(s.Inputrc) != 0 {
			argv = append(argv, "-inputrc", inputrc)
		}
	case progBashExample:
		argv = []string{bins.bash, "-log", log, "-prompt", prompt, "-bash-layout"}
	case progBash:
		// The prompt goes in a startup file, and not in the environment,
		// because script(1) starts bash through the shell of $SHELL, and
		// bash unsets PS1 when it runs a command with -c. A PROMPT_COMMAND
		// from the environment could set the title of the window, by which
		// the harness finds it.
		rc := filepath.Join(home, "bashrc")
		if err := os.WriteFile(rc, []byte("unset PROMPT_COMMAND PS0\nPS1="+shellJoinWords([]string{prompt})+"\n"), 0o644); err != nil {
			return nil, nil, fmt.Errorf("writing the startup file of bash: %w", err)
		}
		if argv, err = scriptArgs(log, "bash", "--rcfile", rc, "--noprofile", "-i"); err != nil {
			return nil, nil, err
		}
	default:
		return nil, nil, fmt.Errorf("the session %s names the program %q, which uitest does not know", s.Name, s.Program)
	}
	return env, argv, nil
}

// scriptArgs returns the command line that runs cmd under script(1), which
// writes everything that cmd draws to log as it is drawn. The log is then
// the signal that the program started and that it stopped drawing, as the
// log of an example is.
func scriptArgs(log string, cmd ...string) ([]string, error) {
	switch runtime.GOOS {
	case "linux":
		// util-linux: -f writes each output at once, -e exits with the
		// status of cmd, and -q leaves out the notes on the terminal.
		return []string{"script", "-qfec", shellJoinWords(cmd), log}, nil
	case "darwin", "freebsd", "netbsd", "openbsd", "dragonfly":
		// BSD: -F writes each output at once.
		return append([]string{"script", "-q", "-F", log}, cmd...), nil
	}
	return nil, errors.New("this system has no script(1), so uitest cannot record GNU bash here")
}

// shellJoinWords joins words into one command line for sh, with each word in
// single quotes.
func shellJoinWords(words []string) string {
	quoted := make([]string, len(words))
	for i, w := range words {
		quoted[i] = "'" + strings.ReplaceAll(w, "'", `'\''`) + "'"
	}
	return strings.Join(quoted, " ")
}
