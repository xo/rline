// Package config reads the history and editor stanzas of config.yaml, as
// usql and hail both read them, and turns them into the options of rline
// (rline D101). The two programs read the same keys with the same meaning
// from this one package, so that the two cannot drift.
//
// The stanzas are plain structs. hail fills them through the ox tags and
// usql through the yaml tags of goccy/go-yaml. The package imports neither
// library. A stanza looks like this:
//
//	history:
//	  file: ~/.local/state/usql/history
//	  size: 10000
//	  file_size: -1
//	  control: [ignoreboth, erasedups]
//	  ignore: ['ls', 'exit']
//	  extglob: false
//	editor:
//	  vi: false
//	  color: true
//	  style: dracula
//	  styles:
//	    keyword: 'bold #ff79c6'
//	  bindings:
//	    - '"\C-o": "> output"'
//	    - 'set completion-ignore-case on'
//
// Each key is optional. A key that the file does not set keeps the default.
// A bad value gives a warning of the form "config.yaml: KEY: message", and
// the default applies. The package prints nothing: the program prints the
// warnings. A style that cannot be read gives a warning, and the colors come
// from onedark.
//
// The module has a go.mod of its own, so that the module of rline does not
// need transit (rline D7).
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/xo/rline"
	"github.com/xo/transit/styles"
)

// FileName is the name of the configuration file, which starts each
// warning.
const FileName = "config.yaml"

// DefaultStyle is the bundled style that colors the line when editor.style
// is empty, or names a style that cannot be read.
const DefaultStyle = "onedark"

// Error is an error of the package.
type Error string

// Error satisfies the error interface.
func (err Error) Error() string {
	return string(err)
}

// ErrUnknownStyle is the error of a style name that the program has no
// bundled style of.
const ErrUnknownStyle Error = "unknown style"

// ErrNotAWholeNumber is the error of a count of the history that is not a
// whole number.
const ErrNotAWholeNumber Error = "not a whole number"

// Config holds the two stanzas. Start from Default, so that a key that the
// file does not set keeps its default when goccy/go-yaml decodes the file
// into it. ox reads the default of a tag instead.
type Config struct {
	History History `ox:"history" yaml:"history"`
	Editor  Editor  `ox:"editor" yaml:"editor"`
}

// History is the history stanza. Its keys are those of bash's history
// variables, with bash's meanings (man bash).
type History struct {
	// File is the history file, as HISTFILE. A file that starts with "~/"
	// is in the home directory. Empty gives the default of the program,
	// which Program.HistoryFile holds.
	File string `ox:"the history file\\, HISTFILE,key:history.file" yaml:"file"`
	// Size is how many entries the history holds, as HISTSIZE. FileSize is
	// how many the history file holds, as HISTFILESIZE. Each is a count: a
	// number below zero holds every entry, zero holds none, and empty
	// leaves the default. The default of FileSize is Size, as HISTFILESIZE
	// is HISTSIZE by default. The YAML can give a number or a string.
	Size     string `ox:"the size of the history\\, HISTSIZE,key:history.size" yaml:"size"`
	FileSize string `ox:"the size of the history file\\, HISTFILESIZE,key:history.file_size" yaml:"file_size"`
	// Control holds the values of HISTCONTROL: ignorespace, ignoredups,
	// ignoreboth and erasedups. A value can also hold several, joined with
	// ":", as HISTCONTROL does. With no Control every line goes into the
	// history, as in bash with HISTCONTROL unset.
	Control []string `ox:"HISTCONTROL,key:history.control" yaml:"control"`
	// Ignore holds the patterns of HISTIGNORE. A line that one of them
	// matches stays out of the history, and "&" matches the line before it
	// in the history. A value can also hold several patterns, joined with
	// ":", as HISTIGNORE does.
	Ignore []string `ox:"HISTIGNORE,key:history.ignore" yaml:"ignore"`
	// ExtGlob reads the forms of extglob in Ignore, such as @(a|b), as bash
	// reads them with shopt -s extglob.
	ExtGlob bool `ox:"read the forms of extglob in history.ignore,key:history.extglob" yaml:"extglob"`
}

// Editor is the editor stanza.
type Editor struct {
	// Vi starts the editor in vi mode, as set -o vi does. It wins over the
	// inputrc file of the user.
	Vi bool `ox:"edit in vi mode,key:editor.vi" yaml:"vi"`
	// Color colors the line as the user types it. It is true by default.
	Color bool `ox:"color the line,key:editor.color,default:true" yaml:"color"`
	// Style names the style of transit that gives the colors: a style that
	// the program bundles, by its name, or a style file, by its path. A
	// value that holds a slash or a backslash, ends in ".json", or is an
	// absolute path is a path. A relative path is relative to the directory
	// of config.yaml. Empty is DefaultStyle.
	Style string `ox:"the style of the colors\\, a name or the path of a file,key:editor.style" yaml:"style"`
	// Styles maps a capture name of the grammar, such as "keyword", to the
	// style that draws it, over Style: a style string of transit, such as
	// "bold #c678dd", or the spec of a style of rline, such as
	// "bold ansi-fuchsia". A name also applies to each capture name that it
	// starts before a dot, as Lookup of transit tries the names. An empty
	// value takes the color off. A name that the grammar never gives does
	// nothing.
	Styles map[string]string `ox:"the styles of the colors,key:editor.styles" yaml:"styles"`
	// Bindings holds key bindings, as the lines of an inputrc file. They
	// apply after the inputrc file of the user, as one more file.
	Bindings []string `ox:"the key bindings\\, as lines of an inputrc file,key:editor.bindings" yaml:"bindings"`
}

// Default returns the stanzas with their defaults: every key is empty or
// off, except editor.color, which is on.
func Default() Config {
	return Config{Editor: DefaultEditor()}
}

// DefaultEditor returns the editor stanza with its defaults.
func DefaultEditor() Editor {
	return Editor{Color: true}
}

// Program holds what only the program knows.
type Program struct {
	// Dir is the directory of config.yaml. A relative path of editor.style
	// is relative to it.
	Dir string
	// Home is the home directory, for a path that starts with "~/". Empty
	// asks os.UserHomeDir.
	Home string
	// HistoryFile is the history file when history.file is empty: the
	// default of the program, after its own variable of the environment.
	// Empty keeps the history in memory only. A program whose variable wins
	// over config.yaml sets History.File to it before it calls the package.
	HistoryFile string
	// Lookup returns the style that the program bundles under a name, and
	// false when it has none. usql gives styles.Get. hail gives its own
	// table, so that it links only the entries of its captures. The package
	// never calls styles.Get itself.
	Lookup func(name string) (*styles.Style, bool)
	// ReadFile reads a style file. Nil is os.ReadFile.
	ReadFile func(name string) ([]byte, error)
	// Captures are the capture names that the highlight query of the
	// program gives. Styles.Define gives each of them a style of rline.
	Captures []string
	// Getenv returns a variable of the environment. The package asks it
	// for LC_ALL, LC_CTYPE and LANG, which decide whether history.ignore
	// matches characters of UTF-8 or bytes, as bash decides from the
	// locale. Nil is os.Getenv. A shell such as hail gives its own
	// variables, so that a change of LC_ALL in the shell applies.
	Getenv func(key string) string
	// Highlighter returns the highlighter of the line, which draws a
	// capture in the style that Styles.Name names. Nil adds no
	// highlighter.
	Highlighter func(s *Styles) rline.Highlighter
}

// Result is what Options returns.
type Result struct {
	// Options are the options of rline that the stanzas give. A program
	// puts them after its own, so that they win.
	Options []rline.Option
	// Styles holds the colors of the line, or nil when editor.color is
	// off. Call its Define after rline.New.
	Styles *Styles
	// Warnings holds a line for each bad value, for the program to print.
	Warnings []string
}

// Options returns the options of rline that the two stanzas give, with the
// colors of the line and the warnings. It is HistoryOptions and
// EditorOptions together.
func Options(c Config, p Program) Result {
	hopts, hwarn := HistoryOptions(c.History, p)
	eopts, s, ewarn := EditorOptions(c.Editor, p)
	return Result{
		Options:  append(hopts, eopts...),
		Styles:   s,
		Warnings: append(hwarn, ewarn...),
	}
}

// warning returns the text of a warning about the key.
func warning(key, format string, args ...any) string {
	return FileName + ": " + key + ": " + fmt.Sprintf(format, args...)
}

// expandHome returns path with a leading "~/" replaced by the home
// directory. A path that does not start with "~/" comes back as it is.
func (p Program) expandHome(path string) (string, error) {
	rest, ok := strings.CutPrefix(path, "~/")
	if !ok {
		return path, nil
	}
	home := p.Home
	if home == "" {
		var err error
		if home, err = os.UserHomeDir(); err != nil {
			return "", fmt.Errorf("finding the home directory for %s: %w", path, err)
		}
	}
	return filepath.Join(home, rest), nil
}
