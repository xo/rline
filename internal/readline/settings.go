package readline

import (
	"github.com/xo/inputrc"

	"github.com/xo/rline/key"
)

// settings are the variables of readline that the commands of this package
// read, set from an inputrc file with Configure.
type settings struct {
	// disableCompletion makes the completion commands type their key, as
	// readline's disable-completion does.
	disableCompletion bool

	// showAllIfAmbiguous lists the completions at the first complete when
	// there are several, and showAllIfUnmodified when there are several and
	// nothing could be filled in.
	showAllIfAmbiguous  bool
	showAllIfUnmodified bool

	// markDirectories puts a slash after a completion that is a directory,
	// and markSymlinkedDirectories after one that is a link to a directory
	// too, as readline's mark-directories and mark-symlinked-directories do
	// (D127).
	markDirectories          bool
	markSymlinkedDirectories bool

	// queryItems is completion-query-items: how many completions are listed
	// without asking first.
	queryItems int

	// isearchTerminators end an incremental search and are not run.
	isearchTerminators []key.Code

	// commentBegin is what insert-comment puts at the start of the line.
	commentBegin string

	// keyseqTimeout is keyseq-timeout in milliseconds: how long the reader
	// waits for more of a key sequence that is already whole (D98). Zero
	// or less waits for the next key.
	keyseqTimeout int

	// activeRegion is enable-active-region: a paste and a history search
	// make the region active (D107). regionStart and regionEnd are
	// active-region-start-color and active-region-end-color, with their
	// escapes read, which the program writes before and after the region.
	activeRegion           bool
	regionStart, regionEnd string

	// convertMeta is convert-meta: a key that is a byte above 0x7f is read
	// as Esc and the byte without its eighth bit, as a key with Meta
	// (D112). Its default follows the locale, which the program knows.
	convertMeta bool
}

// defaultSettings are readline's defaults.
func defaultSettings() settings {
	return settings{
		queryItems:         queryItems,
		markDirectories:    true,
		isearchTerminators: []key.Code{key.Esc, key.Linefeed},
		commentBegin:       "#",
		keyseqTimeout:      defaultKeyseqTimeout,
		activeRegion:       true,
	}
}

// Configure sets the variables of readline that this package reads from vars,
// which holds them by readline's names, as an inputrc file sets them. It
// returns the names that it does not know, so that the program can say that
// they do nothing.
//
// Every variable of readline keeps its value for dump-variables, whether this
// package reads it or not.
func (l *Line) Configure(vars map[string]any) []string {
	var unknown []string
	for name, v := range vars {
		if _, ok := l.variables()[name]; ok {
			l.allVars[name] = v
		}
		switch name {
		case "disable-completion":
			l.vars.disableCompletion, _ = v.(bool)
		case "show-all-if-ambiguous":
			l.vars.showAllIfAmbiguous, _ = v.(bool)
		case "show-all-if-unmodified":
			l.vars.showAllIfUnmodified, _ = v.(bool)
		case "mark-directories":
			l.vars.markDirectories, _ = v.(bool)
		case "mark-symlinked-directories":
			l.vars.markSymlinkedDirectories, _ = v.(bool)
		case "completion-query-items":
			if n, ok := v.(int); ok {
				l.vars.queryItems = n
			}
		case "isearch-terminators":
			// The value is a key sequence as an inputrc file writes one, such
			// as \C-a, and readline reads it as one. It has no default, and
			// dump-variables prints it once it is set.
			if s, ok := v.(string); ok && s != "" {
				l.vars.isearchTerminators = textKeys(inputrc.Unescape(s))
				l.allVars[name] = s
			}
		case "emacs-mode-string", "vi-ins-mode-string", "vi-cmd-mode-string":
			// The program draws the mode strings in front of the prompt, and
			// this package keeps them only for dump-variables.
		case "editing-mode":
			l.SetEditingMode(v == "vi")
		case "comment-begin":
			if s, ok := v.(string); ok {
				l.vars.commentBegin = s
			}
		case "enable-active-region":
			l.vars.activeRegion, _ = v.(bool)
		case "active-region-start-color", "active-region-end-color":
			// An inputrc file writes the escape sequence as a key sequence
			// is written, so \e is the escape byte, and readline reads it
			// so: bash 5.3 wrote ESC [01;33m for "\e[01;33m" on
			// 2026-11-30. A value from terminfo has no backslash.
			str, _ := v.(string)
			if name == "active-region-start-color" {
				l.vars.regionStart = inputrc.Unescape(str)
			} else {
				l.vars.regionEnd = inputrc.Unescape(str)
			}
		case "convert-meta":
			l.vars.convertMeta, _ = v.(bool)
		case "input-meta", "meta-flag":
			// readline keeps the eighth bit of what it reads when this is
			// on. Under a pseudo-terminal of Linux it changed nothing in
			// bash 5.3: a byte above 0x7f arrived whole either way, and
			// convert-meta decided what it did (D112). rline always reads
			// all eight bits.
		case "keyseq-timeout":
			// The parser of inputrc reads the number. A value of zero or
			// less waits for the next key (D98, D109).
			if n, ok := v.(int); ok {
				l.vars.keyseqTimeout = n
			}
		default:
			unknown = append(unknown, name)
		}
	}
	return unknown
}

// variables returns every variable of readline with its value, which starts
// as readline's default.
func (l *Line) variables() map[string]any {
	if l.allVars == nil {
		l.allVars = inputrc.DefaultVars()
	}
	return l.allVars
}

// defaultKeyseqTimeout is readline's keyseq-timeout, in milliseconds.
const defaultKeyseqTimeout = 500
