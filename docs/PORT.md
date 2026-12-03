# The port against the C

This document compares rline with isocline, the C library it is a port of. It
records the order the C modules were ported in, how the port is checked
against the C, each place where the port does something different from the
C, and the faults that the port found in the C.

The decisions that these sections carry out are in [PLAN.md](PLAN.md). The
sections came from the old `PLAN.md` in the root, unchanged, when the
documents moved to `docs/` (D36).

## Port order

The C headers give an acyclic order. Port the modules from the leaves up:

1. `common.c` and `common.h`. Done. The allocator, the `memmove` wrappers and
   the `strlen` wrappers are gone, because Go collects garbage and carries the
   length of a slice. What survives is the QUTF-8 codec and the ASCII case
   rules, both in `internal/text`. Neither matches the standard library.
   `tools/build-probe.sh` builds a probe that prints what the C functions
   return, and `internal/text/testdata/common.txt` records 18576 of those calls.
2. `wcwidth.c`. Not ported. `internal/text/text.go` calls `github.com/mattn/go-runewidth`
   instead. `internal/text/testdata/wcwidth.txt` records the width that the C code gives
   every code point, and `internal/text/testdata/wcwidth-delta.txt` records the 144 ranges
   where go-runewidth answers differently. `TestWidthDelta` keeps that record
   current, so an upgrade of go-runewidth shows up as a change to a committed
   file.
3. `stringbuf.c`. Done. This is a growable buffer that moves the cursor by
   character, not by byte, together with the width, navigation and row and
   column code that the edit loop draws from. The allocator and the growth
   policy are gone, because a Go slice grows on demand. What survives is in
   `internal/text`, which is where all six of the C files it came from
   landed. `tools/build-probe-stringbuf.sh` builds a second probe, and
   `internal/text/testdata/stringbuf.txt` records 76164 of those calls.
4. `tty.c` and `tty_esc.c`. The decoding half is done. `tty_esc.c` is ported
   whole, in `decoder.go`. From `tty.c` what is ported is the key codes, now
   the exported `key` package, and the reader in `decoder.go`: the two pushback
   buffers, the UTF-8 assembly, the dispatch, and the rewriting of the keys
   that terminals disagree about. `tools/build-probe-tty.sh` builds a third
   probe, and `testdata/tty.txt` records 7157 decodes.

   The terminal itself is done too, in `tty_posix.go` with the per system
   requests in `tty_sysv.go` and `tty_bsd.go`: raw mode through
   `termios`, the UTF-8 test, the resize event, interrupting a read, and
   `tty_read_esc_response`. Windows is still `errUnsupported`.

   That half needs a real terminal, which a corpus cannot give, so
   `TestTTYOnARealTerminal` opens a pseudo-terminal through
   `capture.OpenPTY`, goes into raw mode, checks that echo and line mode and
   the signal keys are off, reads keys through the decoder, and checks the
   terminal is put back. `tty_read_esc_response` is in the corpus, because it
   reads from the same byte source as the decoder.
5. `attr.c`. Done, and split between the two packages. `ansi.Attr` is a Go
   struct of comparable fields, rather than the 64 bit union of bit fields the
   C packs them into, because Go compares a struct with `==` and nothing
   outside `attr.c` depends on the packed value. Reading an attribute out of an
   SGR escape sequence went with it, as `ansi.ParseSGR` and
   `ansi.ParseEscapeSGR`, because that is reading ANSI and needs nothing else.
   `ansi.AttrBuf`, the buffer of one attribute per byte, went with it. What
   stayed in `bbcode.go` is `appendMarked`, the one place that buffer meets
   rline's own text buffer, which is a join and so belongs where both are
   known. `tools/build-probe-attr.sh` builds a fourth probe. Its 1678 recorded
   calls are split the same way: 1669 in `ansi/testdata/attr.txt` and 9 in
   `testdata/attrbuf.txt`. Each package's `-update` runs the one probe and
   keeps the kinds it checks, and each fails if its corpus holds a kind
   belonging to the other. Measured rather than assumed: moving one line
   across the boundary fails both tests, and deleting one from either fails
   that one. What the guard does not catch is a line going missing from the
   middle of a kind that has a thousand of them, because it counts kinds
   rather than lines.
6. `term.c` and `term_color.c`. Done, apart from Windows. `ansi/ansi.go` holds
   the color reduction, which finds the nearest color a terminal can show when
   it understands fewer than a style asks for. `term.go` holds the terminal
   itself: the writer, the buffering, cursor movement, the attribute state, and
   working out the size and how much color the terminal supports.
   `tools/build-probe-termcolor.sh` and `tools/build-probe-term.sh` build the
   sixth and seventh probes. `ansi/testdata/termcolor.txt` records 5522 calls and
   `testdata/term.txt` records a script of 256 steps, driven through a real
   pseudo-terminal because the C asks the terminal for the cursor position when
   it cannot get the size any other way.

7. `bbcode.c` and `bbcode_colors.c`. Done. `bbcode.go` turns markup such as
   `[red]text[/red]` into text plus one attribute for every byte of it, and
   `ansi/names.go` holds the 172 HTML color names, extracted from the C source
   rather than typed out, because a color name is a color rather than markup. `tools/build-probe-bbcode.sh` builds the
   eighth probe, and `testdata/bbcode.txt` records 79 pieces of markup, each
   one parsed, measured and printed.
8. `history.c` and `undo.c`. Done. `history.go` holds the list of lines the
   user typed and the file it is kept in, and `internal/editor/editor.go` the stack of saved
   lines that stepping back through edits uses. The C keeps the list in a
   fixed array with its own count; a Go slice carries both.
   `tools/build-probe-history.sh` builds a fifth probe, and
   `testdata/history.txt` records 424 cases, including the escaping of every
   byte on its own.
9. `completions.c` and `completers.c`. `completions.c` is done, in
   `comp.go`: the list of what the user could type, how much of the
   line each one takes away on either side of the cursor, the order the menu
   shows them in, and filling in the longest start they all share. From
   `completers.c`, word and quoted word completion are done in
   `comp.go`, which is the part that works out which word the completer
   should see and puts the quoting back on what comes back.

   `tools/build-probe-completions.sh` builds a sixth probe, and
   `testdata/completions.txt` records 1635 cases, 302 of them word and quoted
   word completion over every combination of quote, escape and character
   class.

   Completing a file name was ported as well, with its colors from
   `LS_COLORS` and `LSCOLORS`, and `testdata/filenames.txt` recorded 540
   cases. No program could reach it, and D69 removed it with its corpus and
   its probe.
10. `highlight.c`. Done. `bbcode.go` holds the environment a highlighter
   marks a line through, and the brace matching that colors the brace under
   the cursor and its partner. `tools/build-probe-highlight.sh` builds the
   ninth probe, and `testdata/highlight.txt` records 2346 cases: every line in
   its corpus, against five sets of brace pairs, at every cursor position.
11. `editline.c`. Started. `internal/editor/editor.go` holds the state of a line being
    edited and every operation that changes it: moving the cursor, the eleven
    kinds of delete, swapping, inserting with the brace that closes itself,
    and the undo and redo stacks. `tools/build-probe-editline.sh` builds the
    tenth probe, and `internal/editor/testdata/editline.txt` records 4177 operations, each one
    run against thirteen lines at every cursor position.

    Each operation here changes the text and the cursor and nothing else. The
    C redraws at the end of every one, and the port leaves that to the caller,
    which is what lets an operation be checked without a terminal.

    The redraw is done too, in `prompt.go`, together with the environment
    type that carries everything the editor needs besides the line itself.
    `tools/build-probe-refresh.sh` builds the eleventh probe, and
    `testdata/refresh.txt` records 1584 redraws across ten lines, two prompts,
    a hint or none, three kinds of content shown below the line, and both
    settings of the indent and brace matching.

    The key dispatch and the main loop are done as well, in
    `prompt.go`, together with the hint, the resize and the reading of
    one line from start to finish.

    `editline_help.c`, `editline_history.c` and `editline_completion.c`,
    which are textual includes of `editline.c` rather than separate units,
    are done as well. `history.go` holds walking through the history
    and the incremental search that Ctrl-R opens, which draws its own prompt
    below the line and reads its own keys. `comp.go` holds offering
    completions.

    isocline's completion menu was ported and checked against 3360
    recorded cases. It was removed when the completion display moved to
    readline's (D45), with its probe and its corpus. D51 brought all three
    back in `menu.go`, as the command `rline-menu-complete`, which
    `WithCompletionMenu` binds to Tab.

    That is the whole of `editline.c` and its includes.
12. `isocline.c`. Done in shape, and it is the one part that is not a
    translation. The C keeps a single environment in a process global and
    every public function reaches for it, so a program can have only one line
    reader and cannot say which terminal it is on. `rline.go` puts that state in
    a `Reader` that the caller makes, with the settings passed as options when
    it is made rather than as global switches flipped afterwards.

    `ReadLine` answers `io.EOF` where the C answers a null pointer, and reads
    a plain line with no editing when there is no terminal to edit on, which
    is what a program reading a pipe or a script gets.

    `_examples/sql/` is the smallest program that uses the package, and
    `TestExampleRunsUnderATerminal` drives it through a pseudo-terminal. That
    is the only test that runs the package as a program rather than checking
    one piece against a recording, and it is what caught the missing raw mode
    described below.

`wcwidth.c` is a textual include of `stringbuf.c`. Since it is not ported,
`stringbuf.c` ports on its own and calls `runeWidth`.

## Test method

The C code has no unit tests. The `test/` directory holds two demo programs.
The test corpus comes from recorded bytes instead.

`tools/build-demo.sh` builds the isocline demo into `.build/`. It never writes
inside `isocline/`, because `isocline/` is a separate git repository that this
project does not change. `isocline/src/isocline.c` includes every other source
file, so one `gcc` command builds the whole library.

`internal/capture` records a session. It opens a pseudo-terminal, starts the
demo on it, sends the input of the session, and returns every byte that the
demo wrote. It fixes the terminal size, the `TERM` variable, the home directory
and the working directory, so that the output does not change between runs.

The recordings live in `internal/capture/testdata` as golden files. A golden
file holds the expected output of a test. `go test ./internal/capture -update`
rewrites them. `go test ./internal/capture` compares against them.

The golden files are escaped text, not raw bytes, so that a difference is
readable. The escape byte becomes `\e`, other control bytes become `\xNN`, and
a real newline follows every `\r` and `\n`.

Two limits are known. The leader side of the pseudo-terminal must be opened
non-blocking, or the Go poller never sees it and a read deadline never fires.
The escape decoder uses a timeout to tell the Escape key from an escape
sequence, so a clock must be injected before the timing tests are written.

The escape decoder is fuzzed against the C one. A fuzz test feeds generated
input to find errors, and this one asks both decoders the same question and
fails on any difference, because unlike the width tables there is no reason
for these two to disagree.

`tools/build-probe-ttyfuzz.sh` builds the C side as a server that takes one
case per line, rather than a process per case, which would be too slow to be
worth running. The channels need care. `tty_readc_noblock` asks `FIONREAD`
about file descriptor 0 rather than about its own, so the terminal is a pipe
put on file descriptor 0, and the commands arrive on file descriptor 3, which
the Go side passes in. Commands on standard input would make the decoder
believe terminal input was waiting and then block on an empty pipe.

The seeds are every sequence in `testdata/tty.txt`, so the fuzzer starts from
input that already reaches the interesting parts and spends its time on what
nobody wrote down. Running `go test` without `-fuzz` replays the seeds, which
is what a normal run does.

It found a real difference within a second, which is in the `tty.c` list
below. Since that was fixed, 6.3 million runs have found nothing else.

The corpora and the recorded sessions leave a gap between them: a corpus
checks that a function answers correctly, and a session checks that the whole
program works, but neither checks which key reaches which operation. Three
faults were found only by running the program, which is what that gap looks
like from the other side.

`driven_test.go` covers it. It feeds a string of keystrokes to the editor and
asserts on the line and the cursor that come out, which is the shape
python-prompt-toolkit uses in `tests/test_cli.py`. It is the only comparable
project with a test suite worth copying: GNU readline ships example programs
rather than tests, and linenoise has none. jline3 has a large one, and its
list of what it tests is where the rest of that file comes from: how a line
ends, input that is not UTF-8, characters of more than one byte, and a
completion list too long to show.

It also reaches one layer up, calling `editLine` rather than
the key loop, because what the caller is told apart from the text — the line
ended, the input ended — is a mapping of its own and was not covered.

`FuzzMarkup` fuzzes the markup parser. It has no C to compare with, so it
holds what is true of any markup: no panic, no tag left open, one attribute
for each byte of text, and escaped text read back as the text. Its first run
found that a zero byte put every attribute after it one byte out. The C ends
its string at a zero byte, and the port now ends the markup there too.

Pin the Unicode version that the width tables use. The golden files change when
that version changes.

`internal/text/testdata/stringbuf-delta.txt` holds the recorded calls whose answer differs
because the port measures width with go-runewidth. There are 86 of them, all
for the two byte form of U+0080, which the C table calls width -1 and
go-runewidth calls width 0. `TestStringbufPort` fails a width difference in any
string that holds no disputed character, so the file cannot grow to cover a
port bug.

## Known departures from the C code

The port kept the behavior of the C code, even where that behavior was wrong,
because recorded output from the C build is the test corpus (D4). Since D68
the port of isocline is done, and rline no longer keeps a behavior because
the C has it. The corpora stay as tests, and this list records each place
where rline now does something else. Each departure carries a comment where
the code makes it.

A brace inside quotes does not count when braces are matched, as in
readline's blink-matching-paren (D116). The C counts it, so in
`select ')' from t where (a)` it drew the `)` in the string as an error.
The corpus of the C holds no quote, so it still matches.
`text.FindMatchingBrace` and `highlightMatchBraces` carry the comment.

A closing brace goes with the nearest open brace of its own kind when braces
are matched, and braces of other kinds do not count, as in readline's
blink-matching-paren (D117). The C matches the braces of every kind on one
stack. So in `( [ )` the C finds no match and draws the `[` as an error, and
rline matches the `)` with the `(`. In the corpus of the C, the lines `([)]`
and `{[(])}` depart, for the sets of braces that hold more than one kind.
`TestHighlightMatchesC` leaves those lines out and counts them.
`text.FindMatchingBrace` and `highlightMatchBraces` carry the comment.

rline draws the line again as soon as the size of the terminal changes, as
bash 5.3 draws its line on SIGWINCH. The C only notes the change in its
handler of SIGWINCH. Its read starts again after the signal, because the
handler is installed with `SA_RESTART`, so the C draws at the next key. The
session `resize` of `internal/capture` records the C, and
`TestExampleFollowsTheCOnAResize` compares rline's example with it. The
screen after each change of size departs, and the screen after the next key
is the same as the C's. The edit loop in `prompt.go` carries the comment.

A resize while the question before a list waits draws the line again over
the question, as bash 5.3 does (D136). After y, bash writes the list from
the cursor in the line, so on a line of several rows the list goes over the
rows below the cursor. rline goes down to the last row of the line first,
as Ken chose on 2026-12-02, so the line stays whole. This is a departure
from bash, not from the C, which has no such question.
`TestAResizeAtTheQuestionDrawsTheLineAsBash` adds the move down to the
bytes of bash in the one case that shows it, and the answered case of the
edit loop in `prompt.go` carries the comment.

One departure is over a behaviour rather than a fault, and is the only one.
`ReadLine` answers `ErrInterrupted` when the user presses Ctrl-C or Ctrl-G,
where the C clears the line and hands back an empty string that no caller can
tell from Enter on an empty line. usql cannot work without that distinction.
Ken decided for the program over the C. See "What rline offers usql" in USQL.md.
rline departs further, and follows bash: the line stays on the screen with
`^C` where the cursor is, where the C erases it (D122).

The QUTF-8 decoder refuses the byte pair `0xED 0x80`, which encodes U+D000 to
U+D03F. Those are ordinary characters. The test that refuses UTF-16 surrogate
halves is one value too wide.

The QUTF-8 encoder does encode a surrogate code point, and the decoder will not
read one back. The encoder and the decoder disagree.

The port does not catch `SIGSEGV`, `SIGTRAP` or `SIGBUS`. isocline catches
them so that it can put the terminal back before the program dies. The Go
runtime owns those signals, needs them to print a stack trace, and taking them
over would break more than a tidy terminal is worth. The signals that a
program can be expected to survive, from `SIGTERM` to `SIGTTOU`, are caught,
and the terminal is restored before the signal is passed on.

isocline catches those signals for as long as it runs. The port catches them
only while the terminal is in raw mode, and passes them on without
`signal.Reset`, so that the handler of the program still gets them (D48).
Before that, a Ctrl-C between two reads ended usql while it cancelled a
query.

isocline sets the terminal with `TCSAFLUSH`, which throws away what is typed
ahead. The port keeps it, as readline does, because each line leaves raw mode
and enters it again, and the flush lost every line of a paste after the
first (D66). For the same reason the decoder reads `ESC [ 200 ~` as the start
of a paste, where the C reads no key, and `testdata/tty-delta.txt` holds the
two cases of the corpus that differ.

isocline draws the whole line after every key. The port draws it only when no
more keys wait, as readline skips its redisplay while typeahead is pending
(D67). The highlighter runs in the draw, so a paste without bracketed paste
calls it once, not once for each character. The recorded sessions send one
key at a time, so none of them changes.

bash 5.3 draws the steps of some commands even while keys wait. Esc 1 5
shows `(arg: 1)` before `(arg: 15)`, and a search typed ahead shows its
prompt after each character. On a terminal that draws rows, rline draws
once, when no more keys wait, because the highlighter runs in each draw
(D125). The screen ends the same, and only the bytes differ. This departs
from bash, and the C draws after every key. In one row, on a dumb terminal
or with horizontal-scroll-mode, rline draws before each key that does not
type a character, as bash draws after each command (D147).

In one row, bash draws a numeric argument in two steps that rline does not
draw, also when each key comes alone. M-3 writes `(arg: 1)` and then
`(arg: 3)`, and when the argument ends, bash draws the row with its prompt
before the command runs. rline writes `(arg: 3)` at once, and draws the row
with the command. The screen ends the same. This departs from bash, not
from the C, and backlog item 170 holds it.

isocline goes back to the left edge of the row for each draw, so a prompt
drawn after output that did not end its row draws over that output at the
first key. The port counts the columns of what the program writes through the
`Session`, and starts the first row of the line in the column where that
output stopped, as readline and psql leave it (D67).

isocline reads the prompt text and the two markers as markup, so `[x]` in a
prompt is a tag and is not shown. The port writes them as plain text, as
everything else that a `Session` writes is, and as `Password` and the plain
read already wrote them (D67).

isocline measures every byte of the prompt that is not part of an escape
sequence it knows, and measures a prompt with a newline as one row. The port
gives no width to what is between the bytes 1 and 2, as readline does with
the markers that bash makes from `\[` and `\]`. It writes the lines of the
prompt before the last one once, and redraws only the last line (D71).

The keys are GNU readline's, and isocline's `switch` over key codes is gone
(D41, D44). A key goes through a keymap built from readline's defaults to a
command that `internal/readline` runs. So isocline's key behaviours are gone
with it: Esc no longer clears the line, Ctrl-Z and Ctrl-Y no longer undo and
redo, F1 no longer shows the help screen, Alt-m no longer jumps to the
matching brace, Up and Down no longer move between rows, End no longer takes
a hint, and Ctrl-G no longer gives the line up. Ctrl-J ends the line, as
Enter does. Completion is shown as readline shows it, with the list below the
line in place of isocline's numbered menu, unless the program turns on
`WithCompletionMenu`, which binds Tab to isocline's menu again (D51). Ctrl-R is readline's incremental
search, with its prompt in place of the program's, in place of isocline's
search below the line (D45). The help screen is the command `rline-help`, which no key is
bound to.

The decoder departs from `tty.c` in seven places, and
`testdata/tty-delta.txt` lists each line of `testdata/tty.txt` that changes:

1. An escape before a byte that starts no sequence is the Escape key, and
   the byte is read again as a key of its own. isocline reads the two as alt
   and that byte. The keymap treats Esc as a prefix instead, as readline
   does (D46). A character of several bytes after an escape is now read
   whole, where the C took its first byte only.
2. DEL, 0x7f, stays a key of its own. isocline turns it into Backspace, which
   is Ctrl-H (D42).
3. The zero byte is ctrl+space. isocline decodes it as key code 0, which is
   also `key.None`, the code for no key, so a terminal could never reach
   `set-mark` on `\C-@`.
4. `ESC ?` and `ESC o` are the Escape key and then the byte, as readline
   reads them. isocline reads both as the start of an SS3 sequence, as Eterm
   sends it, and `ESC o` adds ctrl. So M-?, typed fast with the next key,
   joined the two into one sequence (D59).
5. `ESC [ I` and `ESC [ O` are keys of their own, which nothing binds, so
   each rings the bell, as readline rings it for both. A terminal sends them
   when its window gets and loses the focus, once a program asked for focus
   reports and did not turn them off. isocline reads them as PageUp and F3,
   so a switch of windows ran a command (D68). An inputrc file can bind them.
   `ESC [ O` ends at the O. isocline takes that O as a second start byte,
   as Linux sends `ESC [ [`, and waits for one more byte. That byte is the
   next key, which comes much later, so a focus out ate the key after it,
   and `ESC [ I` after it put `[I` into the line. bash 5.3 reads each
   notification and each key after it apart. The L5 test
   `TestConsumerReadsFocusAsNoKey` found it.
6. Ctrl and a letter is the control character, without Shift. A terminal
   that reports keys as CSI u sends `ESC [ 97 ; 5 u` for Ctrl-A, which
   isocline reads as `a` with ctrl, which nothing binds (D68).
7. Caps Lock and Num Lock, which add 64 and 128 to the modifiers of a
   sequence, take no other modifier away. isocline then reads no modifier at
   all (D68).

`FuzzEscapeDecoder` joins rline's keys back by isocline's rule before it
compares them with the C, and leaves out five shapes that the rule cannot
join back. The test says which.

isocline names its styles `ic-info`, `ic-hint` and so on. rline names them
`rline-info`, `rline-hint` and so on (D49). The help screen is compared with
the C after the names in the recording are changed in the same way.

`tty_read_esc_response` returns nothing when it fails. The C code fills its
buffer as it goes and writes the terminating zero only once it succeeds, so a
failure leaves bytes there that are not a string. No caller may read them, and
`term.c` does not.

There is no `setlocale` in Go, so `localeOf` reads `LC_ALL`, `LC_CTYPE`
and `LANG` in the order that `setlocale` reads them, and applies the same
test for UTF-8. An environment that sets none of them leaves the locale at
`C`. The C code counts `C` as UTF-8. rline counts `C` and `POSIX` as
locales of ASCII, as readline does, where a byte above 0x7f is a key with
Meta and is shown in octal (D112). `TestLocaleOf` holds this.

On a terminal that does not send UTF-8, each byte is one character of the
line: every walker of the line, the redraw and the word commands read it
so (D111). The C reads such bytes as UTF-8, so two of them that form a
character of UTF-8 are one character there. `ReadLine` returns the line as
it was typed. The C returns what `fromutf8` gives, which drops such a
character. No corpus of the C replays a terminal that does not send UTF-8
through the editor, so no corpus changed. The functions of `internal/text`
that the corpora call read UTF-8 as before.
`TestEachByteIsACharacterWithoutUTF8` and
`TestALineWithoutUTF8ComesBackAsTyped` hold this.

A completion with an empty display shows its replacement. The C code keeps an
absent display apart from an empty one, and shows the empty one, which draws a
blank line in the menu. A Go caller cannot pass the absence of a string, so
the two are the same here. This is the only recorded case where the port
answers differently on purpose, and the test says so where it checks it.

When the output is not a terminal, what a program writes through a
`Session` goes out unchanged (D57). isocline's `term_append_buf` drops the
control bytes 0 to 6 and 14 to 26, and drops every SGR sequence when color is
off, which it is on a pipe. That protects a terminal and changes the data of
a pipe or a file. On a terminal the filter stays, and what the editor draws
goes through it in both cases.

`Completion.Add` takes away the prefix that the completer was handed, and
puts a space after a single completion at the end of the line (D56).
isocline's `ic_add_completion` takes nothing away and adds nothing, and its
comment says that the completion replaces the prefix. A completer that word
completion wraps is handed the word, and the wrapper takes the word away, so
`Add` takes nothing more there. `AddCandidate` with no `DeleteBefore` and no
`Suffix` is `ic_add_completion`, and the tests that compare with the C use
it.

The decoder waits for the rest of a key sequence as readline waits (D98).
The C waits 100 ms, 200 ms on macOS, for the byte after an escape, and 10 ms
for each byte after that, so the Delete key with its bytes 30 ms apart
became other keys. rline asks the line how long to wait: in emacs mode a
lone escape waits for the next byte, in vi insert mode it waits
`keyseq-timeout`, and each byte after `ESC [` or `ESC O` waits until it
comes. No corpus records a wait, because the cases are fed with nothing
waiting, so every corpus still matches. A wake from `RunAtPrompt` or a
change of size ends a wait of `keyseq-timeout` as though it ran out, and a
wait until the next byte goes on after it, as bash 5.3 does with SIGWINCH.

`ReadLine` adds the line to the history if it keeps it (D99). The C
replaces the entry that stands for the line with the line, which takes out
every earlier copy of the line, and then removes the line when it is
shorter than two bytes or Ctrl-C gave it up. So a line of
one character that was in the history, from the file, went out of it when
it was typed again. A line keeps its text on Ctrl-C (D52, D122), and the
same took an earlier copy of it out. The history
corpus calls `update` and not `ReadLine`, so it still matches.

With `WithHistoryControl`, `ReadLine` adds a line of one character too, as
bash does, where the C adds only a line of two bytes or more (D103).
Without the option, the rule of the C holds. No corpus gives
`WithHistoryControl`, so every corpus still matches.

The Windows function keys F11 and F12 are sent as vt codes 23 and 24, where
the C sends 13 and 14. This is the one place the port cannot be faithful,
because the C contradicts itself: `tty_waitc_console` encodes F11 as 13, and
`esc_decode_vt` in the same program reads 13 as F4 and reads F11 from 23. So
pressing F11 on Windows under isocline gives F4, and F12 gives F5.
windows-vm confirmed that end to end against a real console before the port
was changed, by pushing key records into the console input buffer and reading
them back out through the decoder.

Being faithful to the encoder would mean being unfaithful to the decoder, so
there is no faithful answer to give. The decoder is the half with recorded
cases behind it on two systems, 23 and 24 are the numbers every other
terminal uses for those keys, and no recorded session anywhere carries the C
answer, because nothing records on Windows. The port therefore sends what the
decoder reads.

The history file is created 0600, as the C makes it owner only and as
readline 8.3 does under any umask (D21). The C creates the file with `fopen`
and then calls `chmod`. The port sets the mode on the temporary file before
anything is written into it, so the contents are never readable under a
wider mode, even for an instant. A file mode cannot appear in terminal
output, so no recorded session can tell the difference either way.

On Windows the mode is not enough. `os.Chmod` maps only the owner write bit
onto the read-only attribute and drops the rest. A file written under a user
profile came back with an access control list that holds only SYSTEM,
Administrators and the user, measured on a real host, but that list is
inherited from the directory rather than set by the code. Write the history
somewhere with a looser inherited list and the protection is gone with
nothing to show it. Making it a guarantee on Windows needs
`SetNamedSecurityInfo` with an explicit list (backlog 11).

Case-insensitive comparison compares C `char` values, and the result depends on
whether `char` is signed. Any byte above 0x7f sorts before every ASCII
character when it is signed, and after it when it is unsigned.

This is settled. `char` is signed on x86-64, and signed on Apple arm64, which
the macOS host confirmed by compiling and running a test program. The whole
corpus was regenerated on that host and matched all 18576 lines with no
difference. The port keeps the signed order.

The cause is the ABI, not the architecture. Apple's arm64 ABI specifies signed
`char`. The Linux AArch64 ABI makes it unsigned. So a Linux arm64 host would
produce a different corpus, and that case is untested.

A prompt that is as wide as the terminal or wider wraps onto rows of its own.
The C counts only the rows of the text, so each draw starts one row lower
than the last one and leaves its rows on the screen. rline counts the rows of
the prompt as readline does: in the draw, in the move to the end of a
finished line, in a resize and in the list of every completion. A prompt
that ends at the edge has a space and a carriage return after it, as bash 5.3
writes, so that the cursor goes to the row below it.
`TestAPromptWiderThanTheTerminal` holds the screens that bash showed. The
list of every completion also starts on the first row of the line, where the
C starts it on the row of the cursor, and the line below the list has its
prompt again (D90). No corpus has a prompt that wide, or that list from a
line of more than one row (item 84 of the backlog).

The prompt of a row after the first, the continuation marker or a prompt of
`WithRowPrompt`, wraps in the same way when it is as wide as the terminal
or wider, and rline counts its rows too, where the C does not (item 106 of
the backlog). A line taller than the terminal shows the same rows while the
cursor stays among them, as bash 5.3 shows them. The C shows the rows that
end with the row of the cursor after each key, and rline does that only
when the cursor leaves the rows on the screen. A prompt with more rows than
the terminal is drawn without the rows of it above the screen (item 105 of
the backlog). The corpus of the C still matches.

isocline does not edit when `TERM` is `dumb`, `cons25`, `emacs` or empty,
and its corpus says so. rline decides as bash 5.3 does (D119). It edits
with escape sequences for `cons25`, edits in one row that scrolls sideways
for `dumb` and for an empty `TERM`, and does not edit for `emacs` or inside
Emacs. `testdata/term-delta.txt` lists the lines of `testdata/term.txt` that
change, and `termKindOf` in `term.go` carries the comment.

isocline writes `ESC [m` when it starts. rline writes it only when it edits
with escape sequences, so that a program that rline does not edit for, or
that runs on a dumb terminal, writes nothing that it did not write itself
(D120). The `Quiet` field of `termOptions` carries the comment, and the
corpora of the C, which make a terminal without it, still match.

On a dumb terminal, readline counts the row in bytes, and cuts a character
of UTF-8 in two at the edge of the row. bash 5.3 wrote `\xe4>` for the first
byte of 中 and the mark. rline counts columns there and keeps each character
whole (D119). This departs from bash, not from the C, and `dumbWindow` in
`dumb.go` carries the comment.

With horizontal-scroll-mode, bash 5.3 uses every column of the terminal for
the row after the first resize, and one column less before it. rline keeps
the row one column narrower than the terminal after a resize too, as bash
keeps it on a dumb terminal (D126). Ken chose this on 2026-12-01 (D132).
This departs from bash, not from the C.
`resizeDumb` in `dumb.go` carries the comment, and
`TestARowIsDrawnAgainOnAResize` holds it.

In one row, bash finishes a line that is not complete at Enter, and reads
the next line after PS2 in a row of its own. With horizontal-scroll-mode it
turns bracketed paste off and on between the two lines. rline writes the
newline and the prompt of the new row, as bash does, but keeps the rows in
one line, as `WithContinue` says (D139). So rline does not turn bracketed
paste off and on there. Enter in the middle of the row breaks the line at
the cursor. No key goes back before the newline, as in bash (D143). This
departs from bash, not from the C, which has no dumb terminal. `breakRow`
and `endRow` in `dumb.go` carry the comments.

bash puts each line that it reads in its history at once, also a line that
is not finished. So in the row after PS2, previous-history finds the line
before the newline first, M-. takes its last word, and C-r finds it. rline
puts a line in its history when `ReadLine` returns it, so the history keys
in the row find only finished lines. Ken chose this on 2026-12-03 (D148).
readline leaves it to the program to put a line in the history, so this
departs from bash, the shell, and not from readline or the C.
`TestTheRowIsTheLineAfterANewline` holds it.

Without horizontal-scroll-mode, in a locale whose characters are one byte
each, bash 5.3 moves the cursor left with one backspace (0x08) for each byte
(D138). A terminal that reads UTF-8 shows the two bytes of é, C3 A9, in one
column, so a backspace over é takes the cursor of bash one column too far
left. Five C-b from the end of `café ok` wrote five backspaces, one for each
byte of ` ok` and of é, and left the cursor on f. The next C-f wrote C3 alone
over f, and the next wrote A9, and the screen showed `caé  ok`. rline goes
back with a carriage return and writes the text again (D137), so its cursor
stays on the text. Ken chose this on 2026-12-03 (D142). This departs from
bash, not from the C, and `cursorTo` in `prompt.go` carries the comment.

In bash, an assignment to `HISTFILESIZE` cuts the history file at once.
bash 5.3.20 read a file of four lines with `history -r` on 2026-12-03, and
`HISTFILESIZE=2` then left the last two lines in the file. `Session.Set`
with `WithHistoryFileLimit` changes the limit, and rline cuts the file at
the next save (D141). `ReadLine` saves after each line, and `SaveHistory`
saves at once. A save writes the whole file from the history, so it holds
the newest entries of the history and not the last lines of the old file.
This departs from bash, not from the C, which has no such limit. `Set` in
`rline.go` carries the comment.

bash edits as on a dumb terminal when terminfo has no entry for the name in
`TERM`, such as `DUMB` or `xterm-kitty` on a host without that entry. rline
edits with escape sequences there, because they work in nearly every
terminal, and an entry is often missing over SSH (D123). This departs from
bash, not from the C. `termKindOf` in `term.go` carries the comment, and
`TestATerminalWithNoEntryEditsWithEscapeSequences` holds it.

bash also edits as on a dumb terminal when the terminfo entry for `TERM`
has no sequence that moves the cursor up, such as `glasstty` or `lpr`.
rline edits with escape sequences there too, for the reason of D123
(D124). This departs from bash, not from the C. `termKindOf` in `term.go`
carries the comment, and
`TestATerminalThatCannotMoveUpEditsWithEscapeSequences` holds it.

The C draws the hint and the completion menu without their styles when
highlighting and brace matching are both off. rline has no switch for
highlighting. Before, it read "no highlighter" as "highlighting off", so a
program with no highlighter and brace matching off showed a plain hint and
a plain menu. rline now draws the hint and the menu in their styles in
every case. The corpus of the C draws with no style for the hint and the
menu, so it still matches. `refreshRows` in `prompt.go` carries the
comment, and `TestTheHintAndTheMenuKeepTheirStyles` holds it.

The mark at the end of a wrapped row is a left arrow on every system (D114).
The C draws a return symbol on macOS. The redraws and the menus that every
system replays, in `testdata/default/`, are recorded on Linux. The recordings
that macOS had of its own differed from them only in the mark, and were
removed. So on macOS rline departs from the C in the mark alone.
`TestRefreshMatchesC` and `TestCompletionMenuMatchesC` say so, and
`wrapMark` in `prompt.go` carries the comment.

isocline's menu marks a directory with a slash on every system, as
readline's list does (D127). The C puts the separator of the system after
the name, which is a backslash on Windows. The recording of the session
completion on Windows shows `PackageManagement\`, and rline's example shows
`PackageManagement/`. `exampleDepartures` in
`internal/capture/screen_test.go` lists the step, and `menuMark` in
`comp.go` carries the comment.

At the end of the input, `ReadLine` leaves the cursor on the line when
bracketed paste is off, as readline does (D74, D78). The Windows console has
no bracketed paste. The C moves below the line first, so on Windows the
recording of the session ctrl-d shows "done" on the row after the prompt,
and rline's example shows it after the prompt. `exampleDepartures` lists
the step, and `readLine` in `prompt.go` carries the comment.

## The width table

go-runewidth is newer than the table in `wcwidth.c`, and the two disagree for
3870 code points out of 1114112. Most of the disagreement is go-runewidth
being right about characters that Unicode added after the C table was written.
They disagreed for 3877 until go-runewidth v0.0.31, which gives width 0 to
more format characters, as the C table does.
Three parts need a decision, and none is settled.

U+1160 to U+11FF are Hangul Jamo vowels and final consonants. The C table
gives them width 0, because they combine with the syllable in front of them.
go-runewidth gives them width 1. Korean text composed from Jamo will therefore
place the cursor differently.

U+E0020 to U+E007F are the tag characters, which carry the region letters
inside a flag emoji. The C table gives them width 0 and go-runewidth gives
them width 1.

U+D800 to U+DFFF are the UTF-16 surrogate halves, and they account for 2048 of
the 3870. They cannot appear in text that the decoder accepts, so this part
does not matter in practice.

## Bugs found in the C code

These came out of writing the probes. The port does what each function means
to do, and says so in a comment. Until D68 the port kept the faults that
reach output, so that it matched the corpus. Since D68 it fixes them as well,
and each section below says so. All but one of the rest are unreachable or
invisible, so they change no recorded session. The exception is the deletion fault in
`attr.c`, which has a live caller, and `testdata/attr-delta.txt` records what
the C does there.

### stringbuf.c

Three faults.

`sbuf_split_at` sets the new length of the left buffer and never writes the
terminating zero. The left buffer then stops being a valid C string, and
`sbuf_string` asserts on it in a build that keeps assertions. Nothing in
isocline calls the function.

`sbuf_strdup_from_utf8` allocates one byte for each byte of the buffer, and
then writes a terminating zero at the index it stopped at. A buffer that holds
only single byte characters stops at the length, so the write lands one byte
past the end of the allocation. The Go port has no terminator to write.

`skip_esc` says yes to every byte that follows an escape, because the branch
for the sequences that run to a terminator falls through when it never reaches
one, and the two branches below it do the same thing as each other. The test
on the set `" #%()*+"` therefore changes nothing, and an unterminated `ESC [`
counts as two bytes.

Two more are quirks rather than faults, and the port keeps both. A zero byte
passed to `strchr` finds the terminating zero of the set, so a zero byte is a
separator and enters the escape branch. `str_prev_ofs` tests its pointer
against null, so an empty buffer, which holds a null pointer, answers
differently from an empty string, which does not.

### attr.c

Two faults, and the first one is live.

`attrbuf_delete_at` hands `ic_memmove` a count of attributes where every other
call in the file hands it a count of bytes. An attribute is eight bytes, so the
deletion shifts one eighth of what it should and leaves stale attributes behind
everything it moved. `bbcode.c` calls it twice, at lines 670 and 682, so this
reaches real output.

The port does not reproduce it, and the reason is not only that it is wrong.
`attr_t` is a union of C bit fields, so which bytes the fault leaves behind
depends on how a compiler packs those fields. The wrong answer is therefore not
portable, which makes it useless as a reference. `testdata/attr-delta.txt`
records what the C build on this host returns, and `TestAttrPortMatchesC`
allows a difference only in those cases. A difference anywhere else fails.

`attrbuf_attr_at` tests `pos > count` where it means `pos >= count`, so at the
position just past the end it reads a slot it never wrote. That is undefined
behavior rather than a wrong answer, so there is nothing to reproduce at all.
The port returns the empty attribute there.

That one does fire in practice. `ic_highlight_formatted` walks the whole input
and reads an attribute for each byte of it, so markup that spells out less text
than the input reaches past the end. With an empty format it reads the slot
straight away and the answer is a heap pointer that changes between runs, which
is why `tools/probe-highlight.c` leaves that case out and
`TestHighlightFormattedEmpty` covers it on the Go side instead.

### bbcode.c

Three faults, and the first two both reach real output.

`attr_update_bool` uses each `strcmp` as a truth value instead of testing it
against zero, and `strcmp` answers zero when the two strings are equal. The
first branch is therefore taken for every value, so `[bold=off]` turns bold on,
and so does `[bold=false]` and `[bold=0]`. The port kept this until D68. It
now reads the value: no value, `on`, `true` and `1` turn the switch on,
`off`, `false` and `0` turn it off, and any other value leaves it alone.
`testdata/bbcode-delta.txt` lists the lines of `testdata/bbcode.txt` that
change, and no recorded session holds such a value.

Every tag name is thrown away. `attr_update_with_styles` means to record the
name on the tag, but it guards the assignment with a test on the field it is
about to write rather than on the value it is writing, and the field starts as
a null pointer. So the name is never stored, `bbcode_close` matches the first
tag it pops whatever it is called, and the whole unbalanced-tag branch below it
is unreachable. `[b][i]x[/b][/i]` therefore behaves the same as
`[b][i]x[/i][/b]`. Since D68 the port stores the name. A closing tag closes
the tag of its name and every tag opened inside it, `[/]` closes the
innermost, and a closing tag that names no open tag is ignored, as the
unbalanced branch of the C means.

The character classes for a name and for a value disagree about upper case. A
name takes A to Z, and an unquoted value stops at F, so `[color=RED]` reads as
an empty value while `[RED]` reads as the color. Since D68 an unquoted value
takes every letter.

### term.c

Two faults and one thing that only looks like one.

`term_is_interactive` passes its two arguments to `strstr` the wrong way round,
so it asks whether `TERM` is part of the list rather than whether the list
holds `TERM`. The names it means to catch do answer yes, but so does any piece
of one, such as `umb` or `25|CONS`, and so does an empty `TERM`, because an
empty string is part of every string. The port kept this until D68. It now
compares whole names, so a piece of a name is not taken for a dumb terminal.
Since D119 rline edits on a dumb terminal, as readline does, so the list is
gone from rline. `testdata/term-delta.txt` lists the lines of
`testdata/term.txt` that change.

`term_update_ansi16` reads the sixteen palette colors from the Linux console
with `GIO_CMAP` and then writes them to `ansi256[i]` where `i` steps by three,
so it scatters them across indices 0, 3, 6 and so on up to 45, which overwrites
part of the color cube and fills in only six of the sixteen it meant to. It
fires only on a Linux virtual console, because the request fails on a
pseudo-terminal, so no recorded session reaches it.

`term_set_attr` looks as though it forgets to store what it just set, and it
does not. The state is kept by the write path: setting an attribute means
writing an escape sequence, and `term_append_esc` reads every such sequence
that goes past and folds it into the stored attributes. The two assignments
inside `term_set_attr` cover the one case that defeats this, which is a color
the palette cannot show, where the sequence names the nearest color instead and
reading it back would record the approximation.

### editline.c

`edit_refresh` asserts that the first row of the content shown below the line
is at or after zero. It is not, whenever the line is long enough to be clipped
to the height of the terminal while there is something to show below it, which
a completion menu on a short terminal reaches. A release build, which is what
people run, compiles the assertion out and then draws no rows of that content
at all, which is defined and harmless. `tools/build-probe-refresh.sh` therefore
builds with `-DNDEBUG`, so that the corpus records what a release build does,
and the port draws nothing there for the same reason.

The mark at the end of a wrapped row is chosen at compile time: a return symbol
on macOS and a left arrow everywhere else. That is a guess about which glyph a
terminal is likely to have rather than anything about the system. The port
kept the branch until D114, and now draws the left arrow on every system. See
"Known departures from the C code".

### editline_completion.c

`edit_completion_menu` reads its own keys until the menu closes, so no key
binding reaches them. The port reads no keys in the menu (D51). The edit loop
reads each key and hands it to `menuKey` while the menu is open. A key that
the menu does not take is pushed back, as the C pushes it back, and the edit
loop reads it next. What the menu draws and does is the same, and the 3360
recorded cases hold that.

`edit_completion_menu` tests the selected entry with
`selected <= count_displayed`, one past the last entry it drew. Every path
that moves the selection keeps it below that count, so the extra entry is
unreachable within one drawing of the menu; the only way to reach it is a
resize between two reads that makes the menu narrower than the selection it
already holds, and then the menu previews an entry it is not showing. Since
D68 the port previews only an entry that the menu shows.

`edit_completion_menu` closes the menu when a read returns no key. A signal
ends the wait with no key, and a resize sends one. The port waits with
`poll`, and Go's runtime sends a signal to preempt a goroutine, so the wait
can end with no resize and no key. The menu then closed, and the digit typed
next went into the line instead of picking an entry. A test of the SQL
example failed on macOS in CI that way. Now `menuKey` keeps the menu open
and draws it again when no key came, which also fits it to a new width
after a resize.

The same function clears the completions in the Escape branch and again at
the end, and nothing between the two reads them, so the first call does
nothing. The port keeps it, because removing it would be a change rather
than a port, and the recording shows it makes no difference.

The six `IC_DISPLAY2_*` and `IC_DISPLAY3_*` constants, which name how wide a
column may be in a two or three column menu, are read by nothing. The layout
measures the entries with `edit_completions_max_width` instead, so the widths
those constants describe are not the widths the menu uses. They are left out
of the port.

`count_displayed` is set to `count` when the menu starts and then set again
by whichever layout branch runs, before anything reads it. That initial value
is what the unreachable `selected <= count_displayed` above would have read
if it were reachable, so the two are the same oversight seen from two sides.
The port declares the count without a starting value, so that a branch which
forgot to set it would not quietly read a plausible one.

`edit_completions_max_width` measures a help of "" as two columns wider than
no help at all, because C can tell an absent string from an empty one. Go
cannot, so both read as no help, the same conflation `completions_get_display`
already forced on the display. It is only reachable by a completer that offers
an empty help on purpose.

`completions_apply_longest_prefix` compares the completions byte by byte,
and cuts the shared start at 256 bytes. Either can end it inside a character
of UTF-8. From "日本" and "日曜" the C puts in "日" and the first byte of the
next character, and the line then holds half a character. readline ends the
shared start at a whole character, and bash 5.3 puts in "日". The port ends
it at the last whole character too. `TestTabEndsAtAWholeCharacter` holds what
bash put in. `TestCompletionsPort` reads the one recorded case that the C
cuts so, at 256 bytes, as the port answers it, and says why. The cases of
`testdata/default/generate-completions.txt` hold no such pair. The first
recording of it did, and that is how the fault was found.

### Found by running it

`ic_editline` wraps the edit loop in raw mode on both the terminal and the
keyboard, and writes a closing newline afterwards. The port had the loop and
not the wrapper, which no corpus could catch, because every corpus drives a
function rather than a program. The first end to end run found it in one
reading: without raw mode the line discipline rewrites the Enter key into a
line feed on its way in, so the editor saw the key that inserts a line break
rather than the key that ends a line, and no line could ever be finished.

### Also found by running it

Two faults in the public API, both found by running the example program with
its input coming from a pipe, and both of them mine rather than the C's.

A program whose input is a pipe lost all of its own output. The keyboard
cannot be opened when standard input is not a terminal, and the reader was
built with no terminal at all in that case, so every print silently did
nothing while the lines were read correctly. The C builds its terminal either
way and only marks itself as unable to edit. The port now does the same, and
the prompt is the one thing left out, because with a pipe there is nobody to
prompt and a prompt would only dirty the output.

Color was written into a redirected output. The C turns color off when the
output is not a terminal, and the port did not check, so a program whose
output went to a file wrote escape sequences into it.

Neither could be caught by a corpus, for the same reason the missing raw mode
could not: a corpus drives a function, and these are about how the program is
started and what it is attached to.

### And found by running it on Windows

The colour fix above was only half a fix. `writesToTerminal` asked
`isTerminal`, which this passage called `isATTY` until it was renamed,
which on Windows answers about the standard input whatever descriptor it is
handed, because a console there is reached by handle rather than by
descriptor. So a Windows program with its output redirected still wrote
escape sequences into the file. The Unix `isTerminal` does honour its
argument,
so the fault was there only on Windows, and only while a console was on the
standard input at the same time to make the wrong answer a plausible one.
`fileIsTerminal` now asks about the file it is given, and `isTerminal` keeps
the standard input it was written for. Found by windows-vm, by measuring both
answers with the output redirected rather than by reading the code.

This is the wrap mark again in a different costume: one function standing for
two questions that are the same on one system and not on another, so the
system where they differ is the one that finds out.

And a third instance of the same shape, found by windows-vm while regression
testing the API reshape. What was then `openTTYDevice` on Windows and is
now `openTTY` took a descriptor and
ignored it, always opening the standard input, so `WithStdin` and the
`WithInputFd` that then existed silently did nothing there: the caller's stream was accepted and
discarded, the console was read instead, and because opening it succeeded the
reader stayed in editing mode, so it looked as though it had worked. On Unix
the same call fails to open a plain file as a terminal, falls back to reading
plainly, and returns the line. Measured rather than read: a file already
holding a whole line, and `ReadLine` waiting three seconds for the keyboard.

It is fixed rather than documented, because the option meaning different
things on different systems is worse than either meaning. A negative
descriptor means the standard input, as on Unix, and anything else is a handle
the caller gave. `TestConsoleOpenTTYDeviceHonoursItsArgument` pins it, and
needs a real console for the reason the others do: a plain file being refused
only proves something while a console is there to be taken by mistake.

Three instances is enough to name the rule rather than the incidents. A
function that takes an argument it ignores is a trap on this platform, because
the value that would have been wrong is the one the caller believes was used.
`isTerminal` is the one remaining, and its comment now says outright not to
give it a second meaning.

### completers.c

`ls_valid_esc` is defined and never called. It looks like it was meant to
check that a colour setting holds only the escape codes that are safe to send
on, which nothing does, so a setting from the environment reaches the terminal
unchecked. The port removed the file name completer that used the setting
(D69), so this no longer applies.

### editline_history.c

The search ends by pushing a key back for the edit loop to read, and it cannot
happen. Every path out of the loop sets the key to zero first, and every other
path goes round again, so `tty_code_pushback` is unreachable. The port leaves
it out rather than writing a line that cannot run.

### history.c

`history_save` truncates the file and writes the list it holds. `history_load`
stops at a line it cannot read and keeps what it read before it. Together
those destroy history: one malformed line, and every line after it is gone on
the next save. Measured before it was believed — a file of fifty bytes became
nineteen, and it happens on the next line the user types, because the edit
loop saves after every read.

The port did the same until Ken asked whether the file was being truncated.
Two departures now, both stated here because they are behaviour and not a
fault of the C's own logic.

Saving is refused when the file was not read in full, because the list held
is then shorter than the file and writing it would destroy the rest. The
caller is told, which is what `SaveHistory` returning an error is for.

Since D67, the port also reads every line. A backslash that starts no escape
of the four, or a hexadecimal escape without two digits, is kept as text, and
the rest of the line is read after it. A history file that another line
editor wrote holds lines such as `\dt`, and the refusal to save then stopped
the history of usql without a word (usql issue 414). So the refusal is now
reached only when the file itself cannot be read. The rentry cases of
`testdata/history.txt` that the C refuses are checked against this departure,
and `Session.HistoryErr` gives the error of the last read or write to the
program.

The C holds every limit on the list at 200 entries, the size of its fixed
array. The port holds as many as it is asked to, and keeps 500 by default,
which psql keeps (D67).

Saving writes a temporary file beside the history file and renames it over.
A rename is atomic on every system this builds for, so the file is either the
old one or the new one and never a half-written one. Truncating first means a
failure part way through leaves the file shorter than it was, with nothing to
say so.

A program that is killed between the write and the rename leaves the
temporary file. Each save removes such files when they are more than an
hour old, and only those whose names `os.CreateTemp` makes from the pattern
of the save (D105). The C writes no temporary file, so it leaves none.

`O_APPEND` instead of `O_TRUNC` was the first thing suggested, and it does
not work with a save that writes the whole list each time: measured, three
saves of one, two and three entries left a file of six lines rather than
three. Appending would need the save to write only what is new, which is a
different design — a log that is compacted, as a shell does, rather than a
file that mirrors the list.

The C also calls `chmod` after `fopen` to force 0600, except on Windows. The
port dropped that call and created the file 0666, so the mode was whatever
the umask left. `DefaultHistoryFileMode` is 0600 now, set on the temporary
file before anything is written into it, so the contents are never readable
under a wider mode even for an instant. `WithHistoryFileMode` changes it.

The C pushes an empty entry for the line being read, as any other entry,
so a full list loses its oldest entry each time a line is read, and a list
with a limit of three keeps two. bash keeps HISTSIZE lines. The port keeps
no entry for the line in the list, because the walk of `internal/readline`
holds the place of the line. So the list keeps as many entries as its
limit, and `TestReadLineKeepsTheHistoryLimit` holds what bash 5.3 kept. A
test of the config module that typed lines into a Prompt found it.

An entry that `AddHistory` adds from `RunAtPrompt` while a line is read
goes in before the line, as bash adds what `history -s` gives from a trap
at its prompt. Up then finds it. While the port still kept the empty entry,
the entry went in after it and came out in its place when the line ended,
and the empty entry stayed in the history. `TestAddHistoryAtThePrompt` and
`TestSetHistoryAsBash` hold what bash 5.3 did.

### What the C exposes and the port does not

Found by Ken using the example and noticing that the up arrow brought back
`\q` rather than the statement before it. Leaving is a line the user typed,
so it is remembered like any other, and the newest entry in every session was
the command that ended the one before it.

The C has an answer: `ic_history_remove_last`, public, documented as removing
the line `ic_readline` just added. The port had `removeLast` inside and never
exposed it. `RemoveLastHistory` does now, and the example calls it before
leaving, which is what the C's own demo does.

One thing about it is worth stating because it caught this test twice.
Removing changes the list and not the file, since `ReadLine` writes the file
after every line it returns. By the time a caller decides a line was not
worth keeping, the file already holds it, so `SaveHistory` has to follow.

Four more of the C's public functions have no option behind them here, each
with the state it would set already in place: `ic_enable_history_duplicates`,
`ic_enable_completion_preview`, `ic_set_tty_esc_delay`, and the two prompt
marker getters. None has been asked for, so none is built. They are listed
so that the next person does not have to find out the same way Ken did.

### common.c

A byte the terminal sends that UTF-8 cannot read is read as a code point in
the raw plane, and the encoder turns that code point back into the one byte,
so the line holds the byte itself. Two such bytes that happen to form a valid
UTF-8 sequence therefore become one character in the line: nothing afterwards
can tell them from a character that was typed, and `decodeFromLocale` drops
them on the way back to a terminal that does not read UTF-8. Latin-1 "Ã©" is
an example, being the UTF-8 for "é". Ken chose on 2026-11-30 to fix it,
with option A of D111 in [PLAN.md](PLAN.md): on such a terminal each byte
is one character, and the buffer keeps the bytes as they are.
`TestEachByteIsACharacterWithoutUTF8` holds the fix.

### tty.c

`tty_cpush` guards the byte pushback buffer with the length of the *code*
pushback buffer rather than its own, so the byte buffer can overrun. Nothing
reaches it, because the decoder never pushes back more than three bytes at
once. The port checks the buffer it is about to write to.

`tty_readc_noblock` asks `FIONREAD` about file descriptor 0 rather than about
its own. That is right only because isocline reads from standard input.

`tty_cpush_char` cannot push a zero byte. It builds a string of one character
and hands it to `tty_cpush`, which measures it with `strlen`, so a zero byte
measures as nothing and no byte is pushed at all. This is reachable: the UTF-8
assembly pushes back whatever it did not use, so a zero byte in the middle of
an invalid sequence is dropped rather than read as a key. The port dropped it
too until D68, and now pushes it back, so that it is read as ctrl+space, as a
zero byte alone is. The differential fuzzer found it on the input `f5 00 30`,
which is kept as a seed in `testdata/fuzz`. The fuzz test now leaves out
UTF-8 input with a zero byte and a byte above 0x7f, and leaves ctrl+space out
of both answers for other input with a zero byte.

`tty_read_timeout` returns its `code_t*` argument where its result type is
`bool`. The pointer is never null, so it always means true, which is the
answer it wants. The port returns a second value instead.

`tty_readc` treats a read that fails the same as a read that found nothing,
so the edit loop reads again at once. When the terminal closes and the
program ignores `SIGHUP`, as one under `nohup` does, the loop spins on a full
core and never returns. isocline's pull request 47 found it. The port records
that the input ended, and the read then answers `io.EOF`. Measured with
`_examples/sql` under a pseudo-terminal: before the fix, 218 ticks of CPU in
two seconds after the terminal closed. After it, the program exits at once.

### history.c

`history_search` hands the entry at each index straight to `strstr` without
checking that the index names one. `history_get` answers with a null pointer
outside the list, so a starting index at or past the count reads through it
when the search runs forwards. The port stops at the end of the list and
answers that it found nothing.

The walk that removes an older duplicate does not step back after it removes
one, so when two neighbours both match the new entry only the first goes. The
port kept the same walk until D68, and now removes every copy. Reaching it needs duplicates
already in the list, which happens only when they were allowed earlier or came
from the file.

Two things about the file format are worth knowing rather than fixing. An
entry that escapes to nothing writes no line at all, so an empty entry is not
kept. And `\x00` reads as nothing, because the buffer it is appended to stops
at a zero byte, so a line holding only that counts as empty and is skipped.

`tty_readc_noblock` promises not to change the byte when nothing arrives, and
usually does not, because a quiet terminal is not readable and the read never
runs. But `tty_readc_blocking` clears the byte before it reads, so if the read
does run and fails, the byte comes back as zero. That decides what `ESC [`
alone decodes to: alt and `[` on a terminal, alt and NUL through a source that
is always readable. `tools/probe-tty.c` uses an idle pipe rather than
`/dev/null` for that reason, and the comment there explains it.
