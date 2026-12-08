// The history: the lines the user typed before, and the file they are kept
// in. readline's commands walk and search them, in internal/readline.
//
// Ported from isocline/src/history.c.

package rline

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"iter"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/xo/rline/internal/text"
)

// --------------------------------------------------------------------------
// history.go

// The list of lines the user typed before, and the file it is kept in.
//
// The list is held oldest first. Callers count from the other end, because
// they walk back through what was typed, so index 0 is the most recent entry.
//
// Ported from isocline/src/history.c.

// history is the list of lines the user typed before.
type history struct {
	// entries holds the lines, oldest first.
	entries []string

	// mode is the permission a history file is created with. Zero means
	// DefaultHistoryFileMode.
	mode fs.FileMode

	// partial says the file was not read to the end, so what is held is
	// less than what is in it. Saving would then write the shorter list
	// over the longer file and destroy the rest. See save.
	partial bool

	// max is how many entries fit. Zero means the list is not usable yet,
	// because loadFrom has not been called, and every push is refused.
	max int

	// name is the file the list is kept in. An empty name means it is not
	// kept anywhere.
	name string

	// allowDuplicates says whether the same line may appear twice.
	allowDuplicates bool

	// control and filter decide which lines add leaves out, as HISTCONTROL
	// and HISTIGNORE do in bash (D99). A nil filter leaves out none.
	control HistoryControl
	filter  func(line, previous string) bool

	// everyLine says that ReadLine adds every line that is not empty, as
	// bash does, and not only a line of two characters or more, as isocline
	// does. WithHistoryControl turns it on (D103).
	everyLine bool

	// fileLimited says that the file holds at most the newest fileMax
	// entries, as HISTFILESIZE says in bash (D99). Without it the file
	// holds as many entries as the list can, as HISTFILESIZE is HISTSIZE by
	// default (D159).
	fileLimited bool
	fileMax     int

	// unsaved is how many of the newest entries are not in the file yet.
	// sync appends them, as history -a appends the lines of the session
	// (D159).
	unsaved int

	// fileCount is how many entries the file held at the last read or
	// write of this Session, and fileInfo what the file was then. A nil
	// fileInfo says that the count is not known. While the file is still
	// the same file of the same size and time, no other session wrote to
	// it, and cut takes the count in place of a read (backlog item 186).
	// fileReads counts the reads of the whole file that cut makes, for the
	// tests.
	fileCount int
	fileInfo  fs.FileInfo
	fileReads int

	// err is what went wrong the last time the file was read or written,
	// and nil when that worked.
	err error
}

// HistoryControl says which lines the history leaves out, as HISTCONTROL
// does in bash (D99). WithHistoryControl sets it. The zero value leaves out
// no line.
type HistoryControl uint8

// The values of HistoryControl, which combine with |. Each one has the
// meaning of the value of HISTCONTROL that it is named for.
const (
	// HistoryIgnoreSpace leaves out a line that starts with a space, as
	// ignorespace does. A line that starts with a tab goes in, as in bash.
	HistoryIgnoreSpace HistoryControl = 1 << iota
	// HistoryIgnoreDups leaves out a line that is the same as the newest
	// entry, as ignoredups does.
	HistoryIgnoreDups
	// HistoryEraseDups takes each earlier copy of a line out of the history
	// before the line goes in, as erasedups does.
	HistoryEraseDups

	// HistoryIgnoreBoth is HistoryIgnoreSpace and HistoryIgnoreDups, as
	// ignoreboth is.
	HistoryIgnoreBoth = HistoryIgnoreSpace | HistoryIgnoreDups
)

// configure takes from c what the history takes from the options, in New and
// in Set (D99, D103, D141). The limit of the list is not here, because New
// reads the file with it, and Set gives it to setLimit.
func (h *history) configure(c *config) {
	h.mode = c.historyFileMode
	h.allowDuplicates = c.historyDuplicates
	h.fileLimited, h.fileMax = c.historyFileLimit != fileLimitOfList, c.historyFileLimit
	h.control, h.filter = c.historyControl, c.historyFilter
	h.everyLine = c.historyControlGiven
}

// setLimit makes the list hold at most n entries from now on, for Set
// (D141). The oldest entries that do not fit go, as they go when New reads a
// file that holds more, and as bash drops them when HISTSIZE goes down. A
// higher limit does not bring them back. A limit of zero or less empties the
// list, as New holds nothing then. A list that held nothing reads its file
// with the new limit, as New reads it. Without that read, the next save
// would write the lines typed since over the file.
func (h *history) setLimit(n int) {
	switch {
	case n <= 0:
		h.max = 0
		h.clear()
	case h.max <= 0:
		_ = h.loadFrom(h.name, n)
	default:
		h.max = n
		if len(h.entries) > n {
			h.entries = slices.Delete(h.entries, 0, len(h.entries)-n)
			h.unsaved = min(h.unsaved, n)
		}
	}
}

// count returns how many entries the list holds.
func (h *history) count() int {
	return len(h.entries)
}

// enableDuplicates says whether the same line may appear twice, and returns
// what the setting was before.
func (h *history) enableDuplicates(enable bool) bool {
	prev := h.allowDuplicates
	h.allowDuplicates = enable
	return prev
}

// clear empties the list. It does not change how many entries fit, nor the
// file the list is kept in.
func (h *history) clear() {
	h.entries = nil
	h.unsaved = 0
}

// get returns the entry n back from the most recent one. get(0) is the last
// line the user typed. It reports false when n is outside the list.
func (h *history) get(n int) (string, bool) {
	if n < 0 || n >= len(h.entries) {
		return "", false
	}
	return h.entries[len(h.entries)-n-1], true
}

// all returns the entries, newest first, in a slice of their own so that a
// caller cannot change the list by holding on to it.
func (h *history) all() []string {
	if len(h.entries) == 0 {
		return nil
	}
	out := make([]string, len(h.entries))
	for i := range h.entries {
		out[i] = h.entries[len(h.entries)-i-1]
	}
	return out
}

// newest returns the entries of the history, newest first, for a Hinter.
func (h *history) newest() iter.Seq[string] {
	return func(yield func(string) bool) {
		for i := len(h.entries) - 1; i >= 0; i-- {
			if !yield(h.entries[i]) {
				return
			}
		}
	}
}

// deleteAt removes the entry at idx, counting from the oldest.
func (h *history) deleteAt(idx int) {
	if idx < 0 || idx >= len(h.entries) {
		return
	}
	if idx >= len(h.entries)-h.unsaved {
		h.unsaved--
	}
	h.entries = append(h.entries[:idx], h.entries[idx+1:]...)
}

// add adds entry as ReadLine and AddHistory add a line: after the control
// and the filter keep it, in the order in which bash tests HISTCONTROL and
// HISTIGNORE (D99). It reports whether the entry went in.
func (h *history) add(entry string) bool {
	if h.max <= 0 {
		return false
	}
	previous, _ := h.get(0)
	switch {
	case h.control&HistoryIgnoreSpace != 0 && strings.HasPrefix(entry, " "):
		return false
	case h.control&HistoryIgnoreDups != 0 && len(h.entries) > 0 && entry == previous:
		return false
	case h.filter != nil && !h.filter(entry, previous):
		return false
	}
	return h.insert(entry, h.control&HistoryEraseDups != 0 || !h.allowDuplicates)
}

// push adds entry as the most recent line. It reports false when the list
// cannot hold anything, which is the case until loadFrom has been called.
//
// The oldest entry goes when the list is full.
func (h *history) push(entry string) bool {
	return h.insert(entry, !h.allowDuplicates)
}

// insert does the work of push and add. erase takes every earlier copy of
// entry out first.
func (h *history) insert(entry string, erase bool) bool {
	if h.max <= 0 {
		return false
	}
	if erase {
		// Every earlier copy goes. The C walks on after it removes one without
		// looking again at the index, so when two neighbours both matched,
		// only the first went. The port removes them all (D68). Reaching it
		// needs duplicates already in the list, which only happens when they
		// were allowed earlier or came from the file.
		//
		// A copy that is in the file already stays in it until the file is
		// written in full, because an append only adds (D159).
		for i := len(h.entries) - 1; i >= 0; i-- {
			if h.entries[i] == entry {
				h.deleteAt(i)
			}
		}
	}
	if len(h.entries) == h.max {
		h.deleteAt(0)
	}
	h.entries = append(h.entries, entry)
	h.unsaved++
	return true
}

// update replaces the most recent entry with entry.
func (h *history) update(entry string) bool {
	h.removeLast()
	h.push(entry)
	return true
}

// removeLastN removes the n most recent entries.
func (h *history) removeLastN(n int) {
	if n <= 0 {
		return
	}
	n = min(n, len(h.entries))
	h.entries = h.entries[:len(h.entries)-n]
	h.unsaved = max(h.unsaved-n, 0)
}

// removeLast removes the most recent entry.
func (h *history) removeLast() {
	h.removeLastN(1)
}

// search looks for needle in the entries, starting at from and counting from
// the most recent. Going backward walks towards older entries, which is
// towards a higher index. It returns the index of the entry and where in it
// the text was found.
//
// The C code hands the entry straight to strstr without checking that the
// index names one, so a starting index outside the list reads through a null
// pointer. This stops instead, and answers that it found nothing.
func (h *history) search(from int, needle string, backward bool) (int, int, bool) {
	step := -1
	if backward {
		step = 1
	}
	for i := from; i >= 0 && i < len(h.entries); i += step {
		entry, ok := h.get(i)
		if !ok {
			continue
		}
		if pos := strings.Index(entry, needle); pos >= 0 {
			return i, pos, true
		}
	}
	return 0, 0, false
}

// loadFrom points the list at name, makes room for maxEntries lines, and
// reads what is already in the file.
//
// A maxEntries of zero leaves the list unusable, and every push is refused. A
// negative number is held at DefaultHistoryEntries.
//
// The C holds every number at 200, the size of its fixed array. The port has
// no such array, and holds what it is asked to, so that the default can be the
// 500 lines that psql keeps (D67).
func (h *history) loadFrom(name string, maxEntries int) error {
	h.clear()
	h.name = name
	h.err = nil
	h.fileInfo = nil
	if maxEntries == 0 {
		h.max = 0
		return nil
	}
	if maxEntries < 0 {
		maxEntries = DefaultHistoryEntries
	}
	h.max = maxEntries
	h.err = h.load()
	// What came from the file is in it.
	h.unsaved = 0
	return h.err
}

// load reads the file into the list. A file that is not there, or that cannot
// be opened, leaves the list as it is.
func (h *history) load() error {
	h.partial = false
	if h.name == "" {
		return nil
	}
	f, err := openHistoryFile(h.name)
	if err != nil {
		// A history file that is not there yet is the ordinary state of a
		// program on its first run, and is not a failure. Anything else is.
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		h.partial = true
		return fmt.Errorf("opening the history file %s: %w", h.name, err)
	}
	defer f.Close()
	r := bufio.NewReader(f)
	var buf text.Buffer
	for {
		if _, err := r.Peek(1); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			// What was read before the failure is kept, and the rest is
			// still in the file, which is why saving is refused until it
			// is read or replaced.
			h.partial = true
			return fmt.Errorf("reading the history file %s: %w", h.name, err)
		}
		h.readEntry(r, &buf)
	}
}

// save writes the list over its file, oldest first, under the lock, as
// history -w does in bash (D159). It takes away the lines that other
// sessions appended to the file. The file holds the newest entries up to its
// limit.
//
// The file gets the mode that WithHistoryFileMode sets, 0600 by default, as
// the C and readline make it owner only (D21). bash 5.3 gave a file of mode
// 0644 the mode 0600 at history -w too. On Windows the mode sets only the
// read-only attribute, so rline sets an access control list of its own when
// the mode gives nothing to the group and to others (D157).
func (h *history) save() error {
	h.err = h.writeAll()
	return h.err
}

// writeAll does the work of save.
func (h *history) writeAll() error {
	if h.name == "" {
		return nil
	}
	if h.partial {
		// Saving rewrites the file from the list held in memory. When the
		// file was not read to the end, that list is shorter than the file,
		// and writing it would destroy the part that was never read.
		//
		// The C does exactly that. It truncates on open and writes what it
		// has, so one line it cannot parse costs a user every line after
		// it — measured at fifty bytes becoming nineteen. This refuses
		// instead, which is a departure and the reason for it. The port
		// reads every line now (D67), so only a failure to read the file
		// gets here. An append destroys nothing, and sync still makes one.
		return fmt.Errorf("not saving the history file %s: it was not read in full, "+
			"so saving would write over the part that was not read", h.name)
	}
	unlock, err := lockHistory(h.name, h.fileMode())
	if err != nil {
		// Without the lock, another session can append between the write
		// and the rename, and its lines would go. The write waits for the
		// next save (D157).
		return fmt.Errorf("writing the history file %s: %w", h.name, err)
	}
	defer unlock()
	entries := h.entries
	// The newest entries, as bash keeps the newest lines when it truncates
	// the file to HISTFILESIZE (D99).
	entries = entries[len(entries)-min(h.fileLimit(), len(entries)):]
	if err := h.writeFile(entries); err != nil {
		return err
	}
	h.unsaved = 0
	return nil
}

// sync appends to the file the entries that went into the list since the
// last write, under the lock, as history -a does in bash. ReadLine calls it
// after each line (D159). When the file then holds more entries than its
// limit, sync cuts it to its newest entries, as bash cuts the file to
// HISTFILESIZE. A session does not read what other sessions append, as bash
// does not; LoadHistory reads it.
//
// When the lock does not come within lockWait, the append still goes on, as
// every append of bash does, and the cut waits for the next write. The error
// says so (D157). An append that fails keeps the entries, and the next sync
// tries them again. With nothing to append, sync does nothing and keeps the
// error of the last read or write.
func (h *history) sync() error {
	if h.name == "" || h.unsaved == 0 {
		return nil
	}
	h.err = h.appendNew()
	return h.err
}

// appendNew does the work of sync.
//
// The count of the entries in the file goes on from the last read or write
// when the file is the one that this Session left: the same file, of the
// same size, with the same time. Another session that appends makes the
// file longer, and one that writes it again renames a new file over it. The
// count can only be too high, never too low, because an entry that reads
// back as no entry still counts. So a cut that the count calls for reads
// the file first, and a cut is never left out.
func (h *history) appendNew() error {
	mode := h.fileMode()
	unlock, lockErr := lockHistory(h.name, mode)
	if lockErr == nil {
		defer unlock()
	}
	known := lockErr == nil && h.fileUnchanged()
	added := h.entries[len(h.entries)-h.unsaved:]
	if err := appendEntries(h.name, mode, added); err != nil {
		h.fileInfo = nil
		return err
	}
	h.unsaved = 0
	if lockErr != nil {
		// Without the lock another session can write at the same time, so
		// the count is not known.
		h.fileInfo = nil
		return fmt.Errorf("appending to the history file %s: %w", h.name, lockErr)
	}
	if known {
		h.noteFile(h.fileCount + len(added))
	} else {
		h.fileInfo = nil
	}
	return h.cut()
}

// fileUnchanged reports whether the file is the file of the same size and
// time that this Session last read or wrote, so that fileCount holds.
func (h *history) fileUnchanged() bool {
	if h.fileInfo == nil {
		return false
	}
	fi, err := os.Stat(h.name)
	return err == nil && os.SameFile(fi, h.fileInfo) && fi.Size() == h.fileInfo.Size() &&
		fi.ModTime().Equal(h.fileInfo.ModTime())
}

// noteFile keeps count as the number of entries in the file, with what the
// file is now. When the file cannot be read, the count is not known.
func (h *history) noteFile(count int) {
	fi, err := os.Stat(h.name)
	if err != nil {
		h.fileInfo = nil
		return
	}
	// On Windows, os.Stat leaves out which file it read, and SameFile
	// opens the file by its name to find out at the first compare. So the
	// compare is made now, while the name is still this file. Otherwise a
	// later compare would read the file that is there then.
	_ = os.SameFile(fi, fi)
	h.fileCount, h.fileInfo = count, fi
}

// appendEntries appends entries to the file name, and makes the file with
// mode when it is not there, as writeFile makes a new file. A file that is
// there keeps its mode, as bash 5.3 kept the mode 0644 of a file that it
// appended to.
func appendEntries(name string, mode fs.FileMode, entries []string) error {
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_APPEND|os.O_CREATE|os.O_EXCL, mode.Perm())
	switch {
	case err == nil:
		// A new file gets the mode before it holds anything.
		if err := prepareFile(f, mode); err != nil {
			_ = f.Close()
			return fmt.Errorf("setting the mode of the history file %s: %w", name, err)
		}
	case errors.Is(err, fs.ErrExist):
		f, err = os.OpenFile(name, os.O_WRONLY|os.O_APPEND, 0)
		if err != nil {
			return fmt.Errorf("opening the history file %s: %w", name, err)
		}
	default:
		return fmt.Errorf("making the history file %s: %w", name, err)
	}
	if err := writeEntries(f, entries); err != nil {
		_ = f.Close()
		return fmt.Errorf("appending to the history file %s: %w", name, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("closing the history file %s: %w", name, err)
	}
	return nil
}

// cut writes the file again with its newest entries when it holds more than
// its limit. It reads the file, and not the list, so that the lines of
// every session stay, as bash keeps the newest lines of the file. The lock
// must be held, so that no append comes between the read and the rename.
// bash takes no lock, and lost lines there (docs/PORT.md).
//
// When appendNew kept the count of the entries in the file, and the file
// holds no more than its limit, cut does not read it.
func (h *history) cut() error {
	limit := h.fileLimit()
	if limit == NoHistoryLimit {
		return nil
	}
	if h.fileInfo != nil && h.fileCount <= limit {
		return nil
	}
	// The file is closed before the rename, because Windows does not
	// rename a file over one that is open.
	h.fileReads++
	entries, err := readEntries(h.name)
	if err != nil {
		h.fileInfo = nil
		return fmt.Errorf("cutting the history file %s: %w", h.name, err)
	}
	if len(entries) <= limit {
		h.noteFile(len(entries))
		return nil
	}
	return h.writeFile(entries[len(entries)-limit:])
}

// readEntries returns every entry of the file name, oldest first, with
// every copy of a line.
func readEntries(name string) ([]string, error) {
	f, err := openHistoryFile(name)
	if err != nil {
		return nil, fmt.Errorf("opening the file: %w", err)
	}
	defer f.Close()
	var entries []string
	r := bufio.NewReader(f)
	var buf text.Buffer
	for {
		if _, err := r.Peek(1); err != nil {
			if errors.Is(err, io.EOF) {
				return entries, nil
			}
			return nil, fmt.Errorf("reading the file: %w", err)
		}
		if entry, ok := readEntryText(r, &buf); ok {
			entries = append(entries, entry)
		}
	}
}

// fileLimit returns the most entries that the file holds. Without
// WithHistoryFileLimit that is the limit of the list, as HISTFILESIZE is
// HISTSIZE by default in bash (D159).
func (h *history) fileLimit() int {
	if !h.fileLimited {
		return max(h.max, 0)
	}
	return max(h.fileMax, 0)
}

// fileMode returns the mode that a new history file gets.
func (h *history) fileMode() fs.FileMode {
	if h.mode == 0 {
		return DefaultHistoryFileMode
	}
	return h.mode
}

// prepareFile gives a new file the mode before anything is written to it, so
// that what it holds is never readable under a wider mode than was asked
// for, even for an instant. On Windows it sets the access control list of
// rline when the mode is private (D157).
func prepareFile(f *os.File, mode fs.FileMode) error {
	// os.CreateTemp makes a file 0600 whatever was asked for, and the umask
	// narrows the mode of os.OpenFile, so the mode is set here. bash made
	// its new file 0600 under a umask of 000 too.
	if err := f.Chmod(mode); err != nil {
		return fmt.Errorf("setting the mode: %w", err)
	}
	return protectFile(f.Name(), mode)
}

// writeEntries writes entries to w, one line each, in the form of the file.
func writeEntries(w io.Writer, entries []string) error {
	// bufio keeps the first write error and hands it back from Flush, so
	// the writes below are not checked one at a time. That is the ordinary
	// way to use it, and checking each one would add a branch per line that
	// can only repeat what Flush is about to say.
	bw := bufio.NewWriter(w)
	for _, entry := range entries {
		line := escapeEntry(entry)
		if line == "" {
			// An entry with nothing left after escaping writes no line at
			// all, not even an empty one.
			continue
		}
		_, _ = bw.WriteString(line)
		_ = bw.WriteByte('\n')
	}
	if err := bw.Flush(); err != nil {
		return fmt.Errorf("writing the entries: %w", err)
	}
	return nil
}

// writeFile writes entries to a temporary file beside the history file, and
// renames it over the file. The lock must be held.
func (h *history) writeFile(entries []string) error {
	// Written beside the file and renamed over it, rather than truncating
	// the file and writing into it.
	//
	// Truncating first is what the C does, and it means a failure part way
	// through leaves a file shorter than it was: the history is gone and
	// nothing says so. A rename is atomic on every system this builds for,
	// so the file is either the old one or the new one and never a
	// half-written one. The temporary file is in the same directory
	// because a rename across filesystems is not allowed. bash 5.3 also
	// renames a new file over the old one at history -w and at a cut.
	dir, base := filepath.Split(h.name)
	if dir == "" {
		dir = "."
	}
	pattern := tempPattern(base)
	removeLeftovers(dir, pattern, time.Now())
	f, err := os.CreateTemp(dir, pattern)
	if err != nil {
		// The C gives up without saying anything when it cannot open the
		// file. The caller decides what to do here instead.
		return fmt.Errorf("making a temporary file beside the history file %s: %w", h.name, err)
	}
	tmp := f.Name()
	defer func() {
		// Whatever happens, the temporary file does not outlive this call.
		// A successful rename has already taken it away, and the remove
		// then does nothing.
		_ = os.Remove(tmp)
	}()
	if err := prepareFile(f, h.fileMode()); err != nil {
		_ = f.Close()
		return fmt.Errorf("setting the mode of the history file %s: %w", h.name, err)
	}
	if err := writeEntries(f, entries); err != nil {
		// A write error can appear at Close rather than before it, because
		// some filesystems only report a failure once the file is closed.
		// This close only runs when something went wrong first, and its
		// error is dropped because the first error is the one to report.
		_ = f.Close()
		return fmt.Errorf("writing the history file %s: %w", h.name, err)
	}
	// The close has to happen before the rename, because Windows will not
	// rename a file that is still open. Another Session can have the
	// history file open to read it, and replaceFile renames over it on
	// Windows too.
	if err := f.Close(); err != nil {
		return fmt.Errorf("closing the history file %s: %w", h.name, err)
	}
	if err := replaceFile(tmp, h.name); err != nil {
		h.fileInfo = nil
		return fmt.Errorf("replacing the history file %s: %w", h.name, err)
	}
	h.noteFile(len(entries))
	return nil
}

// privateMode reports whether mode gives nothing to the group and to
// others, as 0600 does. On Windows, where the mode sets only the read-only
// attribute, rline then sets an access control list of its own on the file
// (D157).
func privateMode(mode fs.FileMode) bool {
	return mode.Perm()&0o077 == 0
}

// privateSDDL returns, in the form of SDDL, the access control list that a
// private history file gets on Windows (D157). It gives full access to the
// user whose SID is user, to SYSTEM (SY) and to the Administrators (BA), the
// list that a file under the profile got when it was measured, and nobody
// else. P protects it from the list of the folder, so that the folder
// passes on nothing.
func privateSDDL(user string) string {
	return "D:P(A;;FA;;;" + user + ")(A;;FA;;;SY)(A;;FA;;;BA)"
}

// lockWait is how long a write waits for the lock of the history file
// (D157).
const lockWait = time.Second

// lockName returns the name of the lock file of the history file name:
// .NAME.lock beside it (D157). The lock is not on the history file itself,
// because a full write renames a new file over it, and a lock on the old
// file then holds nothing. The lock file stays, and removeLeftovers does
// not take it, because its name has no number.
func lockName(name string) string {
	dir, base := filepath.Split(name)
	return filepath.Join(dir, "."+base+".lock")
}

// lockHistory takes the lock of the history file name, and waits up to
// lockWait for it. It returns the function that lets the lock go. The lock
// file is made with the mode of the history file when it is not there. On a
// system with no lock, such as js, wasip1 and plan9, it takes nothing, and
// makes no lock file (D157).
//
// The lock is that of flock on Unix, of fcntl on AIX, and of LockFileEx on
// Windows. Each waits in the queue of the system, so that a waiter gets the
// lock when the holder lets it go, and a session that writes without a
// pause cannot keep another one out (D161). Two Sessions of one process on
// one file each open the lock file, and so lock each other out, except on
// AIX, where a lock of fcntl belongs to the process.
func lockHistory(name string, mode fs.FileMode) (func(), error) {
	if !canLock {
		return func() {}, nil
	}
	return lockFile(lockName(name), mode, lockWait)
}

// A lockWaiter waits for the lock of a lock file on Unix and AIX, in the
// call of the system that blocks, on a descriptor and a goroutine of its own
// (D161). Nothing can stop that call: a signal restarts it, and a close of
// the descriptor does not end it. So when its caller gives up, the waiter
// stays in the queue of the system until the call returns. It then lets the
// lock go at once, unless a later call of this process on the same file took
// it over.
type lockWaiter struct {
	path string
	f    *os.File

	// got gets the result of the call, when a caller wants it.
	got chan error

	// wanted says that a caller waits on got. lockWaiters guards it.
	wanted bool

	// done is closed when the goroutine ends, after it let the lock go
	// and closed f. Only tests wait on it.
	done chan struct{}
}

// lockWaiters holds, for each lock file, a waiter whose caller gave up and
// whose call still waits. The next call on that file takes the waiter over
// and keeps its place in the queue. So a lock that never comes costs one
// goroutine and one descriptor for each lock file, and not one for each
// line.
var lockWaiters = struct {
	sync.Mutex
	idle map[string]*lockWaiter
}{idle: map[string]*lockWaiter{}}

// lockInTurn takes the lock of the file path, made with mode when it is not
// there, and waits up to wait for it. lock blocks until it has the lock of
// a file, and unlock lets it go. It returns the function that lets the lock
// go. lockFile calls it on Unix and AIX. It has no build tag, so that every
// system tests it (D161).
func lockInTurn(path string, mode fs.FileMode, wait time.Duration, lock, unlock func(*os.File) error) (func(), error) {
	lockWaiters.Lock()
	w := lockWaiters.idle[path]
	if w != nil {
		delete(lockWaiters.idle, path)
	} else {
		f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, mode.Perm())
		if err != nil {
			lockWaiters.Unlock()
			return nil, fmt.Errorf("opening the lock file %s: %w", path, err)
		}
		w = &lockWaiter{path: path, f: f, got: make(chan error, 1), done: make(chan struct{})}
		go w.wait(lock, unlock)
	}
	w.wanted = true
	lockWaiters.Unlock()
	timer := time.NewTimer(wait)
	defer timer.Stop()
	var err error
	select {
	case err = <-w.got:
	case <-timer.C:
		lockWaiters.Lock()
		select {
		case err = <-w.got:
			// The lock came as the time ran out.
		default:
			w.wanted = false
			if lockWaiters.idle[path] == nil {
				lockWaiters.idle[path] = w
			}
			lockWaiters.Unlock()
			return nil, fmt.Errorf("waiting %v for the lock file %s: %w", wait, path, ErrHistoryLocked)
		}
		lockWaiters.Unlock()
	}
	if err != nil {
		_ = w.f.Close()
		close(w.done)
		return nil, fmt.Errorf("locking the lock file %s: %w", path, err)
	}
	return func() {
		_ = unlock(w.f)
		_ = w.f.Close()
		close(w.done)
	}, nil
}

// wait runs lock on the file of w, and gives the result to the caller that
// wants it. When no caller wants it, wait lets the lock go and closes the
// file.
func (w *lockWaiter) wait(lock, unlock func(*os.File) error) {
	err := lock(w.f)
	lockWaiters.Lock()
	if w.wanted {
		w.got <- err
		lockWaiters.Unlock()
		return
	}
	if lockWaiters.idle[w.path] == w {
		delete(lockWaiters.idle, w.path)
	}
	lockWaiters.Unlock()
	if err == nil {
		_ = unlock(w.f)
	}
	_ = w.f.Close()
	close(w.done)
}

// leftoverAge is how old a temporary file of write must be before
// removeLeftovers takes it away (D105).
const leftoverAge = time.Hour

// tempPattern returns the pattern that write gives os.CreateTemp for the
// temporary file beside the history file called base.
func tempPattern(base string) string {
	return "." + base + "."
}

// removeLeftovers removes the temporary files that an earlier write left in
// dir, as a program that was killed between making the file and renaming it
// leaves one. It removes only a regular file whose name os.CreateTemp makes
// from pattern, and only when the file last changed more than leftoverAge
// before now, so that the file of a save that runs at the same time stays.
// It works as well as it can: what it cannot read or remove stays. rline
// sets no signal handler to remove the file when it is killed, so the next
// save does it (D105).
func removeLeftovers(dir, pattern string, now time.Time) {
	d, err := os.Open(dir)
	if err != nil {
		return
	}
	// The names alone, so that only a name that matches costs a stat.
	names, _ := d.Readdirnames(-1)
	_ = d.Close()
	for _, name := range names {
		if !isTempName(name, pattern) {
			continue
		}
		path := filepath.Join(dir, name)
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || now.Sub(info.ModTime()) <= leftoverAge {
			continue
		}
		_ = os.Remove(path)
	}
}

// isTempName reports whether os.CreateTemp can make the name from pattern.
// It puts a random number of 32 bits, in decimal, in place of the last "*"
// of pattern, or at its end when pattern has no "*". FormatUint writes the
// number with no sign and no leading zero, so a name with either is not one
// of its names.
func isTempName(name, pattern string) bool {
	prefix, suffix := pattern, ""
	if i := strings.LastIndexByte(pattern, '*'); i >= 0 {
		prefix, suffix = pattern[:i], pattern[i+1:]
	}
	digits, ok := strings.CutPrefix(name, prefix)
	if !ok {
		return false
	}
	if digits, ok = strings.CutSuffix(digits, suffix); !ok {
		return false
	}
	n, err := strconv.ParseUint(digits, 10, 32)
	return err == nil && strconv.FormatUint(n, 10) == digits
}

// readEntry reads one line and adds it to the list.
//
// An empty line, and a line that starts with '#', are skipped without being
// added.
func (h *history) readEntry(r *bufio.Reader, buf *text.Buffer) {
	if entry, ok := readEntryText(r, buf); ok {
		h.push(entry)
	}
}

// readEntryText reads one line and returns the entry that it holds. It
// reports false for an empty line and a line that starts with '#', which
// hold no entry.
func readEntryText(r *bufio.Reader, buf *text.Buffer) (string, bool) {
	buf.Clear()
	for {
		c, err := r.ReadByte()
		if err != nil || c == '\n' {
			break
		}
		switch c {
		case '\\':
			readEscape(r, buf)
		case '\r':
			// Dropped, so that a file written on Windows still reads.
		default:
			buf.AppendByte(c)
		}
	}
	if buf.Length() == 0 || buf.CharAt(0) == '#' {
		return "", false
	}
	return buf.String(), true
}

// readEscape reads what follows a backslash. A backslash that does not start
// one of the four escapes, or a hexadecimal escape without two digits, is kept
// as text, and what follows it is read as the rest of the line.
//
// The C stops reading the file at such a line, and the port then refused to
// save the file, so that nothing more was saved. A history file that another
// line editor wrote holds lines such as "\dt", which a psql user types all
// day, and the history of usql stopped being saved without a word. The port
// reads these lines as they were typed, which is a departure (D67).
func readEscape(r *bufio.Reader, buf *text.Buffer) {
	// Peek returns what there is when there is less than it asked for.
	b, _ := r.Peek(3)
	if len(b) == 0 {
		buf.AppendByte('\\')
		return
	}
	switch b[0] {
	case 'n':
		buf.AppendString("\n")
	case 'r':
		// Dropped. Nothing writes this, because a carriage return is dropped
		// on the way out as well.
	case 't':
		buf.AppendString("\t")
	case '\\':
		buf.AppendString("\\")
	case 'x':
		if len(b) < 3 || !isHexDigit(b[1]) || !isHexDigit(b[2]) {
			buf.AppendByte('\\')
			return
		}
		// A zero byte appends nothing, because a buffer cannot hold one, so
		// "\x00" on a line by itself reads as an empty line.
		buf.AppendByte(fromHexDigit(b[1])*16 + fromHexDigit(b[2]))
		_, _ = r.Discard(3)
		return
	default:
		buf.AppendByte('\\')
		return
	}
	_, _ = r.Discard(1)
}

// escapeEntry returns entry in the form the file holds it in.
//
// A newline, a tab and a backslash have their own escape. A carriage return
// is dropped. Everything a terminal cannot show goes out as two hexadecimal
// digits, and so does '#', because a line that starts with one is a comment.
func escapeEntry(entry string) string {
	var b strings.Builder
	b.Grow(len(entry))
	for i := range len(entry) {
		c := entry[i]
		switch {
		case c == '\\':
			b.WriteString(`\\`)
		case c == '\n':
			b.WriteString(`\n`)
		case c == '\r':
			// Dropped.
		case c == '\t':
			b.WriteString(`\t`)
		case c < ' ' || c > '~' || c == '#':
			b.WriteString(`\x`)
			b.WriteByte(toHexDigit(c / 16))
			b.WriteByte(toHexDigit(c % 16))
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// isHexDigit reports whether c is a hexadecimal digit.
func isHexDigit(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

// fromHexDigit returns the value of one hexadecimal digit, and zero for a byte
// that is not one.
func fromHexDigit(c byte) byte {
	switch {
	case c >= '0' && c <= '9':
		return c - '0'
	case c >= 'A' && c <= 'F':
		return 10 + (c - 'A')
	case c >= 'a' && c <= 'f':
		return 10 + (c - 'a')
	}
	return 0
}

// toHexDigit returns the hexadecimal digit for a value from 0 to 15, in upper
// case, and '0' for anything else.
func toHexDigit(c byte) byte {
	switch {
	case c <= 9:
		return c + '0'
	case c <= 15:
		return c - 10 + 'A'
	}
	return '0'
}
