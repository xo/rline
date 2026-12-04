package config

// This file turns the history stanza into the options of rline, with the
// meanings of bash's history variables (man bash).

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/xo/hail/pattern"
	"github.com/xo/rline"
)

// HistoryOptions returns the options of rline that the history stanza
// gives, and a warning for each bad value. Every line goes into the history
// unless history.control or history.ignore says otherwise, as in bash with
// HISTCONTROL and HISTIGNORE unset, so the options always hold
// rline.WithHistoryDuplicates(true). They always hold
// rline.WithHistoryControl too, so that a line of one character goes in as
// it does in bash (rline D103).
//
// The options always hold rline.WithHistoryLimit, rline.WithHistoryFileLimit
// and rline.WithHistoryFilter, for history.size, history.file_size and
// history.ignore. An empty value, or a value that is not a number, gives
// the default: rline.DefaultHistoryEntries for history.size, the value of
// history.size for history.file_size, as HISTFILESIZE gets the value of
// HISTSIZE when bash starts, and no filter. So New does with an empty value
// what it does with no option, and Session.Set goes back to the default
// (rline D145, rline D159). These options win over the same options that
// come before them.
//
// A non-empty history.ignore gives a filter that leaves out a line that a
// pattern of HISTIGNORE matches, as bash does (rline D106). The patterns
// match characters of UTF-8 when the locale is UTF-8, and bytes when it is
// not, as in bash. The locale is decided again for each line, from LC_ALL,
// LC_CTYPE and LANG, which Program.Getenv gives.
func HistoryOptions(h History, p Program) ([]rline.Option, []string) {
	var warnings []string
	opts := []rline.Option{rline.WithHistoryDuplicates(true)}
	file := h.File
	if file == "" {
		file = p.HistoryFile
	}
	if file != "" {
		// A path that cannot be expanded keeps the history in memory, and
		// does not make a folder named "~".
		if f, err := p.expandHome(file); err != nil {
			warnings = append(warnings, warning("history.file", "%v", err))
		} else {
			opts = append(opts, rline.WithHistoryFile(f))
		}
	}
	size := rline.DefaultHistoryEntries
	if n, ok, err := parseCount(h.Size); err != nil {
		warnings = append(warnings, warning("history.size", "%v", err))
	} else if ok {
		size = n
	}
	// rline appends to the file, so the file can hold more entries than
	// the history, and rline.NoHistoryLimit lets it grow without end.
	fileSize := size
	if n, ok, err := parseCount(h.FileSize); err != nil {
		warnings = append(warnings, warning("history.file_size", "%v", err))
	} else if ok {
		fileSize = n
	}
	opts = append(opts, rline.WithHistoryLimit(size), rline.WithHistoryFileLimit(fileSize))
	control, bad := parseControl(h.Control)
	for _, v := range bad {
		warnings = append(warnings, warning("history.control", "%q is not ignorespace, ignoredups, ignoreboth or erasedups", v))
	}
	opts = append(opts, rline.WithHistoryControl(control))
	var filter func(line, previous string) bool
	if ignore := h.IgnoreList(); ignore != "" {
		var mode pattern.Mode
		if h.ExtGlob {
			mode = pattern.ExtGlob
		}
		getenv := p.Getenv
		if getenv == nil {
			getenv = os.Getenv
		}
		filter = func(line, previous string) bool {
			m := mode
			if isUTF8Locale(getenv) {
				m |= pattern.UTF8
			}
			return !pattern.MatchHistIgnore(ignore, line, previous, m)
		}
	}
	return append(opts, rline.WithHistoryFilter(filter)), warnings
}

// IgnoreList returns the patterns of history.ignore as the value of
// HISTIGNORE: joined with ":", which separates them. A value that holds a
// ":" is two patterns, as it is in HISTIGNORE, unless the colon is escaped
// with a backslash, or is inside quotes, a bracket expression such as
// [[:space:]], or a form of extglob while history.extglob is on.
func (h History) IgnoreList() string {
	return strings.Join(h.Ignore, ":")
}

// parseCount reads a count of history.size or history.file_size, as bash
// reads HISTSIZE and HISTFILESIZE. A number below zero is no limit, and
// zero holds nothing. ok is false for an empty value, which gives the
// default.
func parseCount(value string) (int, bool, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, false, nil
	}
	n, err := strconv.Atoi(value)
	switch {
	case err != nil:
		return 0, false, fmt.Errorf("%q: %w", value, ErrNotAWholeNumber)
	case n < 0:
		return rline.NoHistoryLimit, true, nil
	}
	return n, true, nil
}

// controls are the values of HISTCONTROL.
var controls = map[string]rline.HistoryControl{
	"ignorespace": rline.HistoryIgnoreSpace,
	"ignoredups":  rline.HistoryIgnoreDups,
	"ignoreboth":  rline.HistoryIgnoreBoth,
	"erasedups":   rline.HistoryEraseDups,
}

// parseControl reads the values of history.control. Each value can hold
// several, joined with ":", as HISTCONTROL does. bad holds each value that
// HISTCONTROL does not have, which bash ignores.
func parseControl(values []string) (rline.HistoryControl, []string) {
	var control rline.HistoryControl
	var bad []string
	for _, value := range values {
		for v := range strings.SplitSeq(value, ":") {
			v = strings.TrimSpace(v)
			c, ok := controls[v]
			switch {
			case v == "":
				// An empty value between two colons is nothing.
				continue
			case !ok:
				bad = append(bad, v)
				continue
			}
			control |= c
		}
	}
	return control, bad
}

// isUTF8Locale reports whether the locale of the characters is UTF-8, as the
// C library decides it: from the first of LC_ALL, LC_CTYPE and LANG that is
// not empty. A locale is UTF-8 when its codeset, after the dot and before
// any "@", is UTF-8 in any case, with or without the hyphen. With none of the three set, the locale is C, which is
// not UTF-8. The package does not ask the system whether the locale exists,
// where the C library falls back to C for one that does not.
//
// A name with no dot names no codeset, and is not UTF-8. glibc has no
// locale named UTF-8, so bash 5.3 on Linux takes LANG=UTF-8 as C and
// matches bytes. rline does the same on every system, macOS too, where the
// system has a locale of that name (rline D114).
func isUTF8Locale(getenv func(string) string) bool {
	var name string
	for _, key := range []string{"LC_ALL", "LC_CTYPE", "LANG"} {
		if name = getenv(key); name != "" {
			break
		}
	}
	if i := strings.IndexByte(name, '@'); i >= 0 {
		name = name[:i]
	}
	i := strings.LastIndexByte(name, '.')
	if i < 0 {
		return false
	}
	name = name[i+1:]
	switch strings.ToLower(name) {
	case "utf-8", "utf8":
		return true
	}
	return false
}
