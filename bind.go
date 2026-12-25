// Key bindings: the keymaps that turn the keys a terminal sends into the
// commands of GNU readline, and the commands that rline runs itself (D41,
// D44, D46).
//
// isocline binds its keys in a switch over key codes. These keymaps replace
// it, so this file is rline's own and is ported from no C.

package rline

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/user"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/xo/inputrc"

	"github.com/xo/rline/internal/editor"
	"github.com/xo/rline/internal/readline"
	"github.com/xo/rline/key"
)

// bytesReader is a byteReader over a fixed slice of bytes. Once the bytes run
// out it reports that nothing arrived.
type bytesReader struct {
	b   []byte
	pos int
}

func (r *bytesReader) readByte(time.Duration) (byte, bool) {
	if r.pos >= len(r.b) {
		return 0, false
	}
	r.pos++
	return r.b[r.pos-1], true
}

// decodeSeq returns the keys that seq decodes to. An inputrc file writes a key
// sequence as the bytes that a terminal sends, so the sequence is read as
// typing is read, and "\e[A" becomes the Up key. It reports false when a byte
// of seq decodes to no key.
func decodeSeq(seq string) ([]key.Code, bool) {
	d := newDecoder(&bytesReader{b: []byte(seq)})
	d.setEscDelay(0, 0)
	var keys []key.Code
	for {
		c, ok := d.readTimeout(0)
		if !ok {
			return keys, len(keys) > 0
		}
		if c == key.None {
			return nil, false
		}
		keys = append(keys, c)
	}
}

// newKeymap builds a keymap from bindings in the form that inputrc gives them:
// a key sequence and what it is bound to. A macro is bound to the keys that
// its text decodes to, which run as though they were typed.
func newKeymap(binds map[string]inputrc.Bind) *readline.Keymap {
	km := readline.NewKeymap()
	bindAll(km, binds)
	return km
}

// bindAll binds each of binds in km, over what km already binds.
func bindAll(km *readline.Keymap, binds map[string]inputrc.Bind) {
	for seq, b := range binds {
		keys, ok := decodeSeq(seq)
		if !ok {
			continue
		}
		if b.Macro {
			if text, ok := decodeSeq(b.Action); ok {
				km.BindMacroSeq(seq, keys, b.Action, text)
			}
			continue
		}
		km.BindSeq(seq, keys, b.Action)
	}
}

// emacsKeymap returns readline's default emacs keymap.
func emacsKeymap() *readline.Keymap {
	return newKeymap(inputrc.DefaultBinds()["emacs"])
}

// viKeymaps returns readline's default keymaps of vi's insert mode and
// command mode.
func viKeymaps() (*readline.Keymap, *readline.Keymap) {
	binds := inputrc.DefaultBinds()
	return newKeymap(binds["vi-insert"]), newKeymap(binds["vi-command"])
}

// defaultKeymaps returns readline's default keymaps of emacs, vi's insert
// mode and vi's command mode. With the completion menu on, Tab runs
// rline-menu-complete in emacs and in vi's insert mode (D51).
func (ev *env) defaultKeymaps() (emacs, viInsert, viCommand *readline.Keymap) {
	emacs = emacsKeymap()
	viInsert, viCommand = viKeymaps()
	if ev.completionMenu {
		emacs.BindSeq("\t", []key.Code{key.Tab}, "rline-menu-complete")
		viInsert.BindSeq("\t", []key.Code{key.Tab}, "rline-menu-complete")
	}
	return emacs, viInsert, viCommand
}

// readlineHistory returns the history for a line about to be read, oldest
// first. The line itself is not in the history while it is read, and goes
// in when it ends.
func (ev *env) readlineHistory() *readline.History {
	h := &readline.History{}
	for _, entry := range ev.history.entries {
		h.Add(entry)
	}
	return h
}

// historyChanged gives the history to the line being read, when there is
// one, after the program changed the history from RunAtPrompt. The walk
// then finds an entry that the program added, as bash's walk finds what
// history -s added from a trap at the prompt.
func (ev *env) historyChanged() {
	if ev.line != nil {
		ev.line.SetHistory(ev.history.entries)
	}
}

// showLine copies the line and the cursor from l into e, and reports whether
// either changed. In one row, after a newline that Enter put in, l holds only
// the row after the newline, and e holds the rows before it too (D143).
func (ev *env) showLine(e *editor.Editor, l *readline.Line) bool {
	changed := false
	s := e.Input.String()
	head := s[:min(ev.rowFloor, len(s))]
	if h, ok := ev.searchRow(e, l); ok {
		head = h
	}
	if text := head + l.Text(); text != s {
		e.Input.Replace(text)
		e.Modified = true
		changed = true
	}
	if pos := len(head) + l.Point(); e.Pos != pos {
		e.Pos = pos
		changed = true
	}
	return changed
}

// searchRow returns the text that goes before the text of a non-incremental
// search, while one reads its text on a terminal that draws rows, with the
// cursor on a row after the first. bash 5.3.20 wrote the : of M-p and the !
// of M-x after the PS2 of the line that it read, on 2026-12-06, and the
// lines above stayed. The maintainer decided to follow it (D165). So the
// editor holds the rows above the row of the cursor, the prompt of the search
// and its text, and the rows from the row of the cursor on do not show while
// the search reads. The search still finds a whole statement, as point 8 of
// D46 says. It reports false when no such search reads, and in one row, where
// the row of the line is the readline line already (D143).
func (ev *env) searchRow(e *editor.Editor, l *readline.Line) (string, bool) {
	if ev.oneRow || !l.PromptFollows() {
		ev.searchHead, ev.searching = "", false
		return "", false
	}
	if !ev.searching {
		// The search starts. The editor still holds the line and the
		// cursor from before the key.
		s := e.Input.String()
		ev.searchHead = s[:strings.LastIndexByte(s[:min(e.Pos, len(s))], '\n')+1]
		ev.searching = true
	}
	if ev.searchHead == "" {
		return "", false
	}
	return ev.searchHead + l.Prompt(), true
}

// breakAtEnd starts the row after the newline that Enter put in. After a
// newline at the end of the line in vi command mode, the cursor is after the
// last character, where command mode cannot keep it, so the line goes on in
// vi insert mode, as bash 5.3.20 read the next line in insert mode on
// 2026-12-06 (D162). In one row, breakRow starts insert mode as it starts
// the row (D143).
func (ev *env) breakAtEnd(e *editor.Editor, l *readline.Line, atEnd bool) {
	if atEnd {
		l.SetEditingMode(true)
	}
	ev.breakRow(e, l)
}

// handLine hands the line and the cursor in e back to l, after a command of
// rline's changed them in e, so that undo sees the change. l gets only the
// row after the floor (D143).
func (ev *env) handLine(e *editor.Editor, l *readline.Line) {
	row, pos := ev.rowInput(e)
	l.Edit(row, pos)
}

// rowInput returns the text of the line that the keys edit, and the cursor in
// it. That is the whole line, except in one row after a newline that Enter
// put in, where it is the row after the newline, as bash reads the line after
// PS2 on its own (D143).
func (ev *env) rowInput(e *editor.Editor) (string, int) {
	s := e.Input.String()
	floor := min(ev.rowFloor, len(s))
	return s[floor:], max(e.Pos-floor, 0)
}

// generateInRow asks the completer what can follow the row up to the
// cursor, as rowInput gives them, and returns how many it offered. A
// completion that would take away text before the row is dropped, so that
// isocline's menu and a hint stop at the newline too, as readline's commands
// that complete stop there (D143).
func (ev *env) generateInRow(e *editor.Editor, maxOffers int) int {
	row, pos := ev.rowInput(e)
	n := ev.completions.generate(row, pos, maxOffers)
	if ev.rowFloor == 0 {
		return n
	}
	items := ev.completions.items
	ev.completions.items = slices.DeleteFunc(items, func(cm completion) bool { return cm.deleteBefore > pos })
	return n - (len(items) - len(ev.completions.items))
}

// command runs a command that belongs to rline rather than to the line: one
// that draws, completes, searches, or uses a setting of the Session. It
// reports false for a command that the line runs itself. A command that
// changes the line here hands the change back to l with Edit, so that undo
// sees it.
func (ev *env) command(e *editor.Editor, l *readline.Line, name string, c key.Code) bool {
	ev.showLine(e, l)
	switch name {
	case "accept-line":
		if !ev.multiline || ev.released {
			// A line that AcceptAndRelease handed off is finished, whatever
			// the program's continue function says (D85).
			return false
		}
		// Without a continue function, a line continuation character at
		// the end of a row turns into a real line break rather than
		// finishing the line. With one, the text keeps the character, and
		// only the function decides, because only the program knows
		// whether the character is escaped (D146).
		//
		// In vi command mode the cursor is on a character, and the newline
		// goes at the end of the line, so that no word is split, as the maintainer
		// decided (D162). bash finishes the whole line at Enter wherever
		// the cursor is. In emacs mode and in vi insert mode the newline
		// goes at the cursor (D139).
		atEnd := l.Mode() == "vi-command"
		if ev.cont == nil {
			pos := e.Pos
			if atEnd {
				e.Pos = e.Input.Length()
			}
			if e.AtMultilineEOL() && ev.posIsAtRowEnd(e) {
				e.MultilineEOL()
				ev.breakAtEnd(e, l, atEnd)
				return true
			}
			e.Pos = pos
			return false
		}
		// The caller may say the line is not finished, which starts another
		// row instead of handing it back.
		if ev.cont(e.Input.String()) {
			if atEnd {
				e.Pos = e.Input.Length()
			}
			e.InsertChar('\n')
			ev.breakAtEnd(e, l, atEnd)
			return true
		}
		return false
	case "self-insert":
		// Brace insertion is rline's, and readline has none (D46).
		chr, ok := c.ASCIIChar()
		if n, _ := l.Count(); !ok || n != 1 || !ev.opts.AutoPair {
			return false
		}
		l.Default()
		ev.showLine(e, l)
		e.AutoPair(chr)
		ev.handLine(e, l)
		return true
	case "rline-accept-hint":
		ev.acceptHint(e)
		ev.handLine(e, l)
		return true
	case "forward-char", "end-of-line", "forward-word":
		// At the end of the line these take the hint of the hinter, and
		// elsewhere they do what they do (D157).
		return ev.takeHint(l, name)
	case "clear-screen", "clear-display":
		ev.clearScreen(e)
		return true
	case "redraw-current-line":
		ev.refresh(e)
		return true
	case "rline-help":
		ev.showHelp(e)
		return true
	case "rline-menu-complete":
		ev.generateCompletions(e, false)
		ev.handLine(e, l)
		return true
	case "bracketed-paste-begin":
		// The decoder reads the paste as bytes, so that what is in it stays
		// text.
		l.Paste(ev.keys.readPaste())
		return true
	case "re-read-init-file":
		// The file is read again only when the program asked for one.
		if ev.inputrc == nil {
			return false
		}
		ev.readInputrc(ev.inputrc)
		l.SetKeymaps(ev.keymap, ev.viInsert, ev.viCommand)
		l.Configure(ev.lineVars())
		return true
	}
	if cmd := ev.commands[name]; cmd != nil {
		ev.runCommand(e, l, cmd, c)
		return true
	}
	return false
}

// A Command is a command of the program's own, which an inputrc file binds a
// key to by its name, as readline's rl_add_defun adds one (D58). WithCommand
// adds it.
//
// This is an interface rather than a function type so that a command can
// grow a second method without breaking everyone who has one. Wrap a plain
// function in CommandFunc.
type Command interface {
	Run(l *Line)
}

// CommandFunc makes a Command out of an ordinary function.
type CommandFunc func(l *Line)

// Run satisfies Command.
func (f CommandFunc) Run(l *Line) { f(l) }

// Line is the line being edited, as a Command sees it and changes it. Every
// position is a byte offset, as everywhere in this package. In one row, on a
// dumb terminal or with horizontal-scroll-mode, after Enter put in a newline
// because the line goes on, the line is the row after that newline, as bash
// gives bind -x only the line after PS2 (D143).
//
// A change to the line, the mark or the kill ring happens at once, and undo
// takes back everything that the command changed as one step. Run and
// Complete wait until the command returns.
type Line struct {
	rl    *readline.Line
	ev    *env
	e     *editor.Editor
	count int
	given bool
	key   key.Code

	// What the command asked for, which runCommand does after it returns.
	bell   bool
	accept bool
}

// pendingRun is a command that a Command asked to run after it returns, and
// the completer to run it with, when it is a completion of its own.
type pendingRun struct {
	name      string
	completer Completer
	complete  bool
}

// Text returns the line.
func (l *Line) Text() string { return l.rl.Text() }

// Cursor returns where the cursor is in Text.
func (l *Line) Cursor() int { return l.rl.Point() }

// Count returns the numeric argument typed before the key, as readline
// passes it to a command. It is 1 when none was typed, and can be negative.
func (l *Line) Count() int { return l.count }

// CountGiven reports whether a numeric argument was typed before the key, as
// bash's READLINE_ARGUMENT is set only then (D82).
func (l *Line) CountGiven() bool { return l.given }

// Key returns the key that ran the command.
func (l *Line) Key() key.Code { return l.key }

// Mark returns the mark, as bash's READLINE_MARK gives it (D82).
func (l *Line) Mark() int { return l.rl.Mark() }

// SetMark puts the mark at pos, within the line (D82).
func (l *Line) SetMark(pos int) { l.rl.SetMark(pos) }

// Replace makes the line text, with the cursor at cursor. Undo takes the
// change back as one step, with the rest of the command.
func (l *Line) Replace(text string, cursor int) {
	l.rl.Edit(text, min(max(cursor, 0), len(text)))
}

// Insert puts s in at the cursor and leaves the cursor after it.
func (l *Line) Insert(s string) {
	text, cursor := l.Text(), l.Cursor()
	l.Replace(text[:cursor]+s+text[cursor:], cursor+len(s))
}

// Kill takes the text from start to end out of the line and puts it on the
// kill ring, as readline's kill commands do, so that yank brings it back. A
// kill by the command that ran just before joins it, as a second kill-word
// does. The cursor and the mark go to where the text was, and the two ends
// can come in either order (D83).
func (l *Line) Kill(start, end int) { l.rl.Kill(start, end) }

// Bell rings the bell, as a readline command does when it can do nothing.
func (l *Line) Bell() { l.bell = true }

// AcceptLine finishes the line after the command returns, as accept-line
// does, so that ReadLine hands it back.
func (l *Line) AcceptLine() { l.accept = true }

// Run runs the readline or rline command called name after this command
// returns, as though its key were pressed then, with no numeric argument.
// Undo takes it back as a step of its own. A name that no command has rings
// the bell (D80).
func (l *Line) Run(name string) {
	l.ev.pending = append(l.ev.pending, pendingRun{name: name})
}

// Complete runs a command that completes, such as complete,
// possible-completions or insert-completions, after this command returns,
// with completer in place of the Session's, as bash's complete-filename
// completes file names whatever the program's completer offers. The
// Session's completer is back in place afterwards (D80).
func (l *Line) Complete(name string, completer Completer) {
	l.ev.pending = append(l.ev.pending, pendingRun{name: name, completer: completer, complete: true})
}

// Release gives the terminal to fn while the command runs, as bash does for
// bind -x: the line is taken off the screen, the terminal leaves raw mode,
// fn reads and writes the terminal through rw, and then the prompt and the
// line are drawn again below what fn wrote. It returns the error of fn, or
// the error of putting the terminal back into raw mode (D81).
func (l *Line) Release(fn func(rw io.ReadWriter) error) error {
	return l.ev.release(l.e, l.rl, fn)
}

// Print writes text below the line and keeps the line on the screen above
// it, and draws the prompt and the line again below the text, as bash's
// display-shell-version does (D85).
func (l *Line) Print(text string) {
	l.ev.showLine(l.e, l.rl)
	l.ev.refresh(l.e)
	l.ev.showOutput(l.e, text)
}

// AcceptAndRelease finishes the line as it stands, with the cursor moved
// below it and the line kept on the screen, and gives the terminal to fn, as
// bash's edit-and-execute-command does before it runs the editor. ReadLine
// then hands the line back, with what the command made of it, and draws no
// more of it: no prompt follows what fn wrote. It returns the error of fn
// (D85).
func (l *Line) AcceptAndRelease(fn func(rw io.ReadWriter) error) error {
	err := l.ev.acceptAndRelease(l.e, l.rl, fn)
	l.accept = true
	return err
}

// runCommand runs a command of the program's own, and does what it asked for
// once it returns.
func (ev *env) runCommand(e *editor.Editor, rl *readline.Line, cmd Command, c key.Code) {
	n, given := rl.Count()
	l := &Line{rl: rl, ev: ev, e: e, count: n, given: given, key: c}
	cmd.Run(l)
	if l.bell {
		rl.Ding()
	}
	if l.accept {
		rl.Run("accept-line", c)
	}
}

// runPending runs the commands that a Command asked for with Run and
// Complete, each as though its key were pressed after the key that ran the
// Command (D80). The first of them sees itself as the command that ran last
// when the key before ran the same Command, and sees the Command otherwise,
// as readline's rl_completion_mode compares rl_last_func with the function
// that is running: a second press of the same key lists, or goes on to the
// next completion, and a Tab next to it does not count as one. The Command
// stays the command that ran last afterwards (D84, D92).
func (ev *env) runPending(l *readline.Line, c key.Code, last string) {
	if len(ev.pending) == 0 {
		return
	}
	cmd := l.Last()
	for i := 0; len(ev.pending) > 0; i++ {
		p := ev.pending[0]
		ev.pending = ev.pending[1:]
		if i == 0 {
			if last == cmd {
				l.SetLast(p.name)
			} else {
				l.SetLast(cmd)
			}
		}
		if !p.complete {
			l.Run(p.name, c)
			continue
		}
		prev, arg := ev.completions.completer, ev.completions.completerArg
		ev.completions.setCompleter(p.completer, nil)
		l.Run(p.name, c)
		ev.completions.setCompleter(prev, arg)
	}
	l.SetLast(cmd)
}

// acceptHint puts in the only completion, which is what a hint shows. With
// WithAutoTab it asks for the next one as well.
func (ev *env) acceptHint(e *editor.Editor) {
	if ev.generateInRow(e, 2) != 1 {
		return
	}
	if changed, _ := ev.complete(e, 0, false); changed && ev.completeAutoTab {
		ev.keys.pushCode(key.EventAutoTab)
	}
}

// candidates returns the completions of the program's completer for the
// readline commands that complete.
func (ev *env) candidates(line string, point int) ([]readline.Candidate, bool) {
	n := ev.completions.generate(line, point, maxCompletionsToShow)
	out := make([]readline.Candidate, 0, n)
	for i := range n {
		cm, ok := ev.completions.get(i)
		if !ok || cm.deleteBefore < 0 || cm.deleteAfter < 0 {
			continue
		}
		start, end := point-cm.deleteBefore, point+cm.deleteAfter
		if start < 0 || end > len(line) {
			continue
		}
		out = append(out, readline.Candidate{
			Start:   start,
			End:     end,
			Text:    cm.replacement,
			Display: cm.display,
			Suffix:  cm.suffix,
			Mode:    cm.mode,
		})
	}
	return out, ev.completions.keepOrder
}

// showListing prints completions below the line, in columns that run down and
// then across, as readline lists them, and draws the line again below them.
// A list taller than the screen stops at each screenful with --More--, as
// readline's page-completions does.
//
// Four variables of readline shape the list, as bash 5.3 showed (D119).
// completion-display-width is how many columns the list may use, when it is
// 0 or more and less than the width of the terminal, so 0 lists one
// completion on each row. print-completions-horizontally runs the list
// across and then down. page-completions off shows the whole list without
// --More--. Each column is as wide as the widest completion and two more,
// and a completion is padded to that width unless it is in the last column
// of the list, or, across, the last completion. The mark after a directory
// is shown and is not measured, so it takes one of the two columns (D127).
func (ev *env) showListing(e *editor.Editor, l *readline.Line, cands []readline.Candidate) {
	items := make([]string, len(cands))
	widths := make([]int, len(cands))
	width := 0
	for i, c := range cands {
		items[i] = c.Display
		if items[i] == "" {
			// The text is the program's and not markup, so a bracket in it
			// is shown as it is.
			items[i] = "[!pre]" + c.Text + "[/pre]"
		}
		widths[i] = ev.bb.columnWidth(items[i])
		width = max(width, widths[i])
		if mark := l.ListMark(c); mark != "" {
			items[i] += "[!pre]" + mark + "[/pre]"
			widths[i] += len(mark)
		}
	}
	width += 2
	vars := ev.lineVars()
	room := e.TermW - 1
	if n, ok := vars["completion-display-width"].(int); ok && n >= 0 && n < e.TermW {
		room = n
	}
	across, _ := vars["print-completions-horizontally"].(bool)
	paged, ok := vars["page-completions"].(bool)
	paged = paged || !ok
	cols := max(1, room/width)
	rows := (len(items) + cols - 1) / cols

	// Below the last row of the line.
	ev.term.down(e.CurRows - 1 - e.CurRow)
	ev.term.writeln("")
	page := max(ev.term.height-1, 1)
	shown := 0
	for r := range rows {
		if paged && shown == page && !ev.more(&page) {
			break
		}
		var sb strings.Builder
		for c := range cols {
			i := r + c*rows
			if across {
				i = r*cols + c
			}
			if i >= len(items) {
				break
			}
			sb.WriteString(items[i])
			if c < cols-1 && (!across || i < len(items)-1) {
				sb.WriteString(strings.Repeat(" ", width-widths[i]))
			}
		}
		ev.bb.println(sb.String())
		shown++
	}
	if ev.moreInterrupted {
		// Ctrl-C at --More-- gives the line up, and the prompt is not
		// drawn again (D122).
		return
	}
	ev.writePromptLines()
	e.CurRows, e.CurRow = 1, 0
	ev.dumbFresh()
	ev.refresh(e)
}

// showOutput prints what a command such as dump-variables wrote below the
// line, and draws the line again below it.
func (ev *env) showOutput(e *editor.Editor, out string) {
	ev.term.down(e.CurRows - 1 - e.CurRow)
	ev.term.writeln("")
	for line := range strings.SplitSeq(strings.TrimSuffix(out, "\n"), "\n") {
		ev.term.write(line)
		ev.term.writeln("")
	}
	ev.writePromptLines()
	e.CurRows, e.CurRow = 1, 0
	ev.dumbFresh()
	ev.refresh(e)
}

// more asks whether to show more of a long list, and reads the answer as
// readline does: Space or y shows another screenful, Enter one more row, and
// q or n stops. It sets page to how many more rows to show. Ctrl-C stops the
// list and gives the line up, as in bash, and --More-- stays on the screen
// (D122).
func (ev *env) more(page *int) bool {
	const prompt = "--More--"
	ev.term.write(prompt)
	ev.term.flush()
	defer func() {
		if ev.moreInterrupted {
			return
		}
		if ev.dumb {
			// A dumb terminal has no sequence that clears a row, so spaces
			// wipe the prompt (D119).
			ev.term.write("\r" + strings.Repeat(" ", len(prompt)) + "\r")
			return
		}
		ev.term.clearLine()
	}()
	for {
		switch ev.keys.read() {
		case ' ', 'y', 'Y':
			*page += max(ev.term.height-1, 1)
			return true
		case key.Enter, key.Linefeed:
			*page++
			return true
		case key.CtrlC:
			ev.moreInterrupted = true
			return false
		case 'q', 'Q', 'n', 'N', key.Rubout, key.Bell, key.EventStop:
			return false
		case key.None:
			// A wake or a change of size ended the wait, and no key came.
			continue
		}
		ev.term.bell()
	}
}

// rlineCommands are the commands that rline runs itself, in ev.command.
var rlineCommands = map[string]bool{
	"accept-line": true, "self-insert": true, "rline-accept-hint": true,
	"clear-screen": true, "clear-display": true, "redraw-current-line": true,
	"rline-help": true, "rline-menu-complete": true,
}

// Commands returns the name of every command that a key can be bound to,
// readline's and rline's, sorted, as bash's bind -l lists them. A command of
// the program's own is not among them (D76).
func Commands() []string {
	names := append(readline.Names(), rlineOnly()...)
	slices.Sort(names)
	return slices.Compact(names)
}

// hasCommand reports whether readline or rline has a command called name.
func hasCommand(name string) bool {
	return readline.Has(name) || rlineCommands[name]
}

// rlineOnly returns the names of the commands that rline has and readline
// does not, for dump-functions and execute-named-command.
func rlineOnly() []string {
	var names []string
	for name := range rlineCommands {
		if !readline.Has(name) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// rlineVars are the variables of readline that rline reads itself, rather
// than the line. The mode strings are drawn in front of the prompt (D53). The
// two bell variables are the terminal's, and so is bracketed paste mode
// (D66). keyseq-timeout is the line's, which tells the decoder how long to
// wait (D98). output-meta says how rline draws a byte above 0x7f (D112).
// horizontal-scroll-mode draws the line in one row (D126).
var rlineVars = map[string]bool{
	"bell-style":             true,
	"enable-bracketed-paste": true,
	"horizontal-scroll-mode": true,
	"output-meta":            true,
	"prefer-visible-bell":    true,
	"show-mode-in-prompt":    true,
	"emacs-mode-string":      true,
	"vi-ins-mode-string":     true,
	"vi-cmd-mode-string":     true,
}

// readInputrc reads the inputrc file that c names, or the user's, and builds
// the keymap and the variables from it, over readline's defaults. Each line
// of the file, or of a file that it includes, that cannot be parsed is a
// notice, and so is what in the file rline does not support. A file that
// cannot be read is one notice (D104).
func (ev *env) readInputrc(c *config) {
	ev.inputrc = c
	ev.notices = nil
	ev.appName, ev.beep = c.appName, c.beep
	ev.vars = nil
	rec := ev.newSetRecorder()
	switch {
	case c.inputrcFile != "":
		ev.noteParse(inputrc.ParseFile(c.inputrcFile, rec, ev.parseOptions()...), c.inputrcFile, 0)
	case c.userInputrc:
		name, buf, err := userInputrc()
		if err == nil && name != "" {
			err = inputrc.ParseBytes(buf, rec, append(ev.parseOptions(), inputrc.WithName(name))...)
		}
		ev.noteParse(err, userInputrcName, 0)
	}
	ev.keymap, ev.viInsert, ev.viCommand = ev.defaultKeymaps()
	ev.apply(rec.result())
	if len(c.inputrcLines) > 0 {
		ev.readInputrcLines(c.inputrcLines)
	}
}

// readInputrcLines applies the lines of WithInputrcLines over what the
// inputrc file set, as one more file (D100). A line that cannot be parsed is
// a notice, with its number in lines, and the lines after it still apply, as
// readline reads on past a line of a file that it cannot parse.
func (ev *env) readInputrcLines(lines []string) {
	rec := ev.newSetRecorder()
	// The parser starts in the emacs keymap. The lines start in the keymap
	// of the editing mode, as readline reads a file in the keymap in use, so
	// a first line names it, and each number below is one less than the
	// parser counts.
	keymap := "emacs"
	if ev.viMode {
		keymap = "vi-insert"
	}
	text := "set keymap " + keymap + "\n" + strings.Join(lines, "\n") + "\n"
	ev.noteParse(inputrc.ParseBytes([]byte(text), rec, ev.parseOptions()...), inputrcLinesName, 1)
	ev.apply(rec.result())
}

// userInputrc returns the name and the text of the inputrc file of the user,
// the one that inputrc's UserDefault reads: the file that $INPUTRC names, or
// else ~/.inputrc or /etc/inputrc, as readline looks for it. The name is
// empty when there is no such file. UserDefault parses into an
// inputrc.Config, and not into the setRecorder that keeps what the file set,
// so it is stopped when it has found the file, and rline parses the text.
func userInputrc() (string, []byte, error) {
	var name string
	var buf []byte
	probe := inputrc.NewConfig()
	probe.ReadFileFunc = func(path string) ([]byte, error) {
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, err //nolint:wrapcheck // UserDefault reads the error as os.ReadFile gives it
		}
		name, buf = path, b
		return nil, errFileFound
	}
	err := inputrc.UserDefault(homeUser(), probe)
	switch {
	case errors.Is(err, errFileFound):
		return name, buf, nil
	case err != nil:
		return "", nil, err //nolint:wrapcheck // the error of reading the file, which noteParse words
	}
	return "", nil, nil
}

// errFileFound stops inputrc's UserDefault at the file that it reads.
const errFileFound Error = "file found"

// inputrcLinesName names the lines of WithInputrcLines in a notice, in the
// place of the name of a file.
const inputrcLinesName = "the inputrc lines of the program"

// userInputrcName names the file of WithUserInputrc in a notice when a fault
// does not name it. inputrc's UserDefault finds the file, and only the faults
// of its lines carry its name.
const userInputrcName = "the inputrc file of the user"

// noteParse adds the notices for err, which the parse of the inputrc text
// called source returned. The faults of the lines come in one error that
// holds the list of them, in the order of their lines, and each is a notice
// (D104). Any other error means that the text could not be read, and is one
// notice. offset is the number of lines that rline put in front of the text.
func (ev *env) noteParse(err error, source string, offset int) {
	if err == nil {
		return
	}
	var list interface{ Unwrap() []error }
	if !errors.As(err, &list) {
		ev.notices = append(ev.notices, fmt.Sprintf("reading the inputrc file: %v", err))
		return
	}
	for _, e := range list.Unwrap() {
		ev.notices = append(ev.notices, inputrcNotice(source, offset, e))
	}
}

// inputrcNotice returns the notice for a fault that the parser found in the
// inputrc text called source, in the form and the words in which readline
// reports a line of a file that it cannot parse: the file, "line" and the
// number, and what is wrong (D104, D108). readline puts "readline: " in front,
// and rline leaves the name of the program to the program. offset is the
// number of lines that rline put in front of the text. A file that the text
// includes names itself, with its own numbers. A fault that is not of a line,
// such as an error in reading the text, names source and gives the error.
func inputrcNotice(source string, offset int, err error) string {
	var pe *inputrc.ParseError
	if !errors.As(err, &pe) {
		return fmt.Sprintf("%s: %v", source, err)
	}
	name, line := source, pe.Line-offset
	if pe.Name != "" && pe.Name != source {
		name, line = pe.Name, pe.Line
	}
	return fmt.Sprintf("%s: line %d: %s", name, line, pe.Message())
}

// parseOptions are what the parser of an inputrc file is told: the name of
// the program and of the terminal, which $if tests, and the editing mode.
func (ev *env) parseOptions() []inputrc.Option {
	mode := "emacs"
	if ev.viMode {
		mode = "vi"
	}
	return []inputrc.Option{
		inputrc.WithApp(ev.appName),
		inputrc.WithTerm(os.Getenv("TERM")),
		inputrc.WithMode(mode),
	}
}

// apply puts what cfg holds over the keymaps and the variables that are in
// place. What rline does not support goes into the notices, sorted after
// those that are there, which keep their order: the faults of the parser
// are in the order of their lines (D104).
func (ev *env) apply(cfg *inputrc.Config) {
	ev.ensureKeymaps()
	first := len(ev.notices)
	// The file's bindings go over what is there, after it, because two
	// sequences can decode to one key: \e[A and \eOA are both Up.
	binds := map[string]map[string]inputrc.Bind{
		"emacs":      {},
		"vi-insert":  {},
		"vi-command": {},
	}
	for _, km := range slices.Sorted(maps.Keys(cfg.Binds)) {
		// The meta and Ctrl-X keymaps are the keys after Esc and after
		// Ctrl-X, and vi and vi-move are other names of vi-command.
		name, prefix := keymapAlias(km)
		if binds[name] == nil {
			ev.notices = append(ev.notices, fmt.Sprintf("the keymap %s is not supported", km))
			continue
		}
		for seq, b := range cfg.Binds[km] {
			if !b.Macro && !ev.hasCommand(b.Action) {
				ev.notices = append(ev.notices, fmt.Sprintf("the command %s is not supported", b.Action))
			}
			binds[name][prefix+seq] = b
		}
	}
	bindAll(ev.keymap, binds["emacs"])
	bindAll(ev.viInsert, binds["vi-insert"])
	bindAll(ev.viCommand, binds["vi-command"])

	// A variable that readline does not have is a fault of its line, which
	// the parser gave as a notice, and readline keeps no value for it. The
	// parser still hands its value over, for a program with variables of
	// its own.
	known := make(map[string]any, len(cfg.Vars))
	vars := make(map[string]any, len(cfg.Vars))
	for name, v := range cfg.Vars {
		if !readlineVar(name) {
			continue
		}
		known[name] = v
		if !rlineVars[name] {
			vars[name] = v
		}
	}
	for _, name := range readline.New(nil, nil).Configure(vars) {
		ev.notices = append(ev.notices, fmt.Sprintf("the variable %s is not supported", name))
	}
	ev.setVars(known)
	slices.Sort(ev.notices[first:])
	ev.notices = slices.Compact(ev.notices)
}

// readlineVar reports whether readline has a variable called name.
// isearch-terminators is one, though it has no default value.
func readlineVar(name string) bool {
	_, ok := inputrc.DefaultVars()[name]
	return ok || name == "isearch-terminators"
}

// setVars puts vars over the variables that are set, and does what each of
// them asks of the terminal and of the editing mode.
func (ev *env) setVars(vars map[string]any) {
	if len(vars) == 0 {
		return
	}
	if ev.vars == nil {
		ev.vars = make(map[string]any, len(vars))
	}
	maps.Copy(ev.vars, vars)
	style := bellStyleOf(ev.vars)
	ev.term.beep = ev.beep && style != bellNone
	ev.term.visible = style == bellVisible
	// Only a variable that was set now changes the mode, because
	// vi-editing-mode and emacs-editing-mode change it too, and leave the
	// variable as it was.
	if s, ok := vars["editing-mode"].(string); ok {
		ev.viMode = s == "vi"
	}
}

// keymapAlias returns the keymap that rline keeps for the keymap that an
// inputrc file calls name, and the keys in front of each of its sequences:
// Esc for emacs-meta and Ctrl-X for emacs-ctlx. vi and vi-move are other
// names of vi-command. A name that readline does not have comes back as it
// is.
func keymapAlias(name string) (string, string) {
	switch name {
	case "emacs-standard":
		return "emacs", ""
	case "emacs-meta":
		return "emacs", "\x1b"
	case "emacs-ctlx":
		return "emacs", "\x18"
	case "vi", "vi-move":
		return "vi-command", ""
	}
	return name, ""
}

// keymapNamed returns the keymap that an inputrc file calls name, and the
// keys in front of each of its sequences. An empty name is the keymap of the
// editing mode, as bash's bind uses when it is given none.
func (ev *env) keymapNamed(name string) (*readline.Keymap, string, error) {
	ev.ensureKeymaps()
	if name == "" {
		name = "emacs"
		if ev.viMode {
			name = "vi-insert"
		}
	}
	alias, prefix := keymapAlias(name)
	switch alias {
	case "emacs":
		return ev.keymap, prefix, nil
	case "vi-insert":
		return ev.viInsert, prefix, nil
	case "vi-command":
		return ev.viCommand, prefix, nil
	}
	return nil, "", fmt.Errorf("finding the keymap %s: %w", name, ErrUnknownKeymap)
}

// ensureKeymaps makes readline's default keymaps where there are none yet.
func (ev *env) ensureKeymaps() {
	if ev.keymap != nil && ev.viInsert != nil {
		return
	}
	km, vi, vc := ev.defaultKeymaps()
	if ev.keymap == nil {
		ev.keymap = km
	}
	if ev.viInsert == nil {
		ev.viInsert, ev.viCommand = vi, vc
	}
}

// hasCommand reports whether readline, rline or the program has a command
// called name.
func (ev *env) hasCommand(name string) bool {
	return hasCommand(name) || ev.commands[name] != nil
}

// bellStyle is what readline's bell-style asks the bell to do.
type bellStyle int

// bellStyle values. The zero value is readline's default.
const (
	bellAudible bellStyle = iota
	bellNone
	bellVisible
)

// bellStyleOf returns the bell style that the variables of an inputrc file
// set. inputrc reads bell-style and prefer-visible-bell as readline 8.3
// does, and gives the style in bell-style as audible, visible or none.
func bellStyleOf(vars map[string]any) bellStyle {
	switch vars["bell-style"] {
	case "none":
		return bellNone
	case "visible":
		return bellVisible
	}
	return bellAudible
}

// homeUser returns the user whose home directory holds ~/.inputrc. readline
// takes the home directory from $HOME, and only a missing $HOME falls back
// to the password database.
func homeUser() *user.User {
	if home := os.Getenv("HOME"); home != "" {
		return &user.User{HomeDir: home}
	}
	u, err := user.Current()
	if err != nil {
		return nil
	}
	return u
}

// bind binds seq in keymap to the command called name, or to a macro when
// name is in double quotes, as Session.Bind does (D76).
func (ev *env) bind(keymap, seq, name string) error {
	km, prefix, err := ev.keymapNamed(keymap)
	if err != nil {
		return fmt.Errorf("binding %s: %w", seq, err)
	}
	b := inputrc.Bind{Action: name}
	switch {
	case len(name) >= 2 && name[0] == '"' && name[len(name)-1] == '"':
		b = inputrc.Bind{Action: inputrc.Unescape(name[1 : len(name)-1]), Macro: true}
		if _, ok := decodeSeq(b.Action); !ok {
			return fmt.Errorf("binding %s to the macro %s: %w", seq, name, ErrInvalidSequence)
		}
	case !ev.hasCommand(name):
		return fmt.Errorf("binding %s to %s: %w", seq, name, ErrUnknownCommand)
	}
	keys := prefix + inputrc.Unescape(seq)
	if _, ok := decodeSeq(keys); !ok {
		return fmt.Errorf("binding %s: %w", seq, ErrInvalidSequence)
	}
	bindAll(km, map[string]inputrc.Bind{keys: b})
	return nil
}

// unbind takes away what seq is bound to in keymap, as Session.Unbind does
// (D76).
func (ev *env) unbind(keymap, seq string) error {
	km, prefix, err := ev.keymapNamed(keymap)
	if err != nil {
		return fmt.Errorf("unbinding %s: %w", seq, err)
	}
	keys, ok := decodeSeq(prefix + inputrc.Unescape(seq))
	if !ok {
		return fmt.Errorf("unbinding %s: %w", seq, ErrInvalidSequence)
	}
	km.Unbind(keys)
	return nil
}

// bindings returns what keymap binds, as Session.Bindings does (D76).
func (ev *env) bindings(keymap string) ([]Binding, error) {
	km, prefix, err := ev.keymapNamed(keymap)
	if err != nil {
		return nil, fmt.Errorf("listing the bindings: %w", err)
	}
	var out []Binding
	for _, b := range km.Bindings() {
		seq, ok := strings.CutPrefix(b.Seq, prefix)
		if !ok || seq == "" {
			continue
		}
		binding := Binding{Keys: readline.EscapeSeq(seq), Command: b.Name}
		if b.Name == "" {
			binding.Macro = readline.EscapeMacro(b.Macro)
		}
		out = append(out, binding)
	}
	return out, nil
}

// allVars returns every variable of readline with the value it has now:
// readline's default, under what the locale sets (D112), under what the
// terminal's terminfo entry sets, under
// what an inputrc file or SetVariable set. The editing mode is the one in
// use.
func (ev *env) allVars() map[string]any {
	vars := inputrc.DefaultVars()
	maps.Copy(vars, ev.localeVars())
	maps.Copy(vars, ev.termVars)
	maps.Copy(vars, ev.vars)
	vars["editing-mode"] = "emacs"
	if ev.viMode {
		vars["editing-mode"] = "vi"
	}
	return vars
}

// setVariable sets one variable, as a line of an inputrc file sets it, as
// Session.SetVariable does (D76).
func (ev *env) setVariable(name, value string) error {
	if !readlineVar(name) {
		return fmt.Errorf("setting %s: %w", name, ErrUnknownVariable)
	}
	if strings.ContainsAny(value, "\r\n") {
		return fmt.Errorf("setting %s: %w", name, ErrInvalidValue)
	}
	if err := ev.parseAndBind("set " + name + " " + value); err != nil {
		return fmt.Errorf("setting %s: %w", name, err)
	}
	return nil
}

// parseAndBind reads one line of an inputrc file and applies it, as
// Session.ParseAndBind does (D77). Nothing of the line applies when any of
// it is at fault.
func (ev *env) parseAndBind(line string) error {
	if strings.ContainsAny(line, "\r\n") {
		return ErrInvalidValue
	}
	rec := ev.newSetRecorder()
	// A binding goes to the keymap of the editing mode unless the line names
	// one, as bash's bind uses it.
	text := line + "\n"
	if ev.viMode {
		text = "set keymap vi-insert\n" + text
	}
	opts := append(ev.parseOptions(), inputrc.WithHaltOnErr(true))
	if err := inputrc.ParseBytes([]byte(text), rec, opts...); err != nil {
		// The parser knows the variables of readline. A name that it does
		// not know is the error that SetVariable gives for it.
		var pe *inputrc.ParseError
		if errors.As(err, &pe) && errors.Is(pe.Err, inputrc.ErrUnknownVariable) {
			return fmt.Errorf("setting %s: %w", pe.Text, ErrUnknownVariable)
		}
		return fmt.Errorf("parsing %q: %w", line, err)
	}
	for km, binds := range rec.Binds {
		_, prefix := keymapAlias(km)
		for seq, b := range binds {
			if !b.Macro && !ev.hasCommand(b.Action) {
				return fmt.Errorf("binding %s to %s: %w", readline.EscapeSeq(seq), b.Action, ErrUnknownCommand)
			}
			if _, ok := decodeSeq(prefix + seq); !ok {
				return fmt.Errorf("binding %s: %w", readline.EscapeSeq(seq), ErrInvalidSequence)
			}
			if _, ok := decodeSeq(b.Action); b.Macro && !ok {
				return fmt.Errorf("binding %s to a macro: %w", readline.EscapeSeq(seq), ErrInvalidSequence)
			}
		}
	}
	ev.apply(rec.result())
	return nil
}

// setRecorder is the inputrc configuration that the parser of inputrc text
// sets variables and bindings in. It also keeps what the text set, so that
// only that goes over the variables in place, and not the values that were
// handed to the parser for their types (D108).
type setRecorder struct {
	*inputrc.Config

	set map[string]any
}

// newSetRecorder returns a setRecorder that holds every variable of readline
// with its value now. The parser reads the value of a variable that it holds
// as the type of the variable: on or off, a number, or text. An $if compares
// with the value now, as readline's does. rline takes the value that the
// parser gives, and does not read the text of a value itself (D109).
func (ev *env) newSetRecorder() *setRecorder {
	cfg := inputrc.NewConfig()
	cfg.ReadFileFunc = os.ReadFile
	cfg.Vars = ev.allVars()
	// readline has no default for isearch-terminators, and its value is a
	// key sequence, so "1" is the key 1 and not a number.
	if _, ok := cfg.Vars["isearch-terminators"]; !ok {
		cfg.Vars["isearch-terminators"] = ""
	}
	return &setRecorder{Config: cfg, set: make(map[string]any)}
}

// Set satisfies inputrc.Handler.
func (r *setRecorder) Set(name string, value any) error {
	r.set[name] = value
	if err := r.Config.Set(name, value); err != nil {
		return fmt.Errorf("setting %s: %w", name, err)
	}
	return nil
}

// result returns what the text set: its bindings, and the variables that it
// set.
func (r *setRecorder) result() *inputrc.Config {
	return &inputrc.Config{Vars: r.set, Binds: r.Binds}
}

// readInputrcFile reads the inputrc file called name over the bindings and
// the variables in place, as Session.ReadInputrc does (D76). The parser reads
// on past a line that it cannot parse, as readline does, and the faults of
// the lines come back in the error, after the rest of the file applies.
func (ev *env) readInputrcFile(name string) error {
	rec := ev.newSetRecorder()
	err := inputrc.ParseFile(name, rec, ev.parseOptions()...)
	var list interface{ Unwrap() []error }
	if err != nil && !errors.As(err, &list) {
		return fmt.Errorf("reading the inputrc file: %w", err)
	}
	ev.apply(rec.result())
	if err != nil {
		return fmt.Errorf("reading the inputrc file %s: %w", name, err)
	}
	return nil
}

// varString writes the value of a variable as readline prints it: on or off,
// a number, or the text.
func varString(v any) string {
	switch v := v.(type) {
	case bool:
		if v {
			return "on"
		}
		return "off"
	case int:
		return strconv.Itoa(v)
	case string:
		return v
	}
	return fmt.Sprint(v)
}
