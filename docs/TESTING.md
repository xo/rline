# How rline is tested, and how it should be

This is the design for the whole suite: the layers, what each one alone can
answer, what it must not be asked, and what is missing today. It was written
against Gemini and DeepSeek asked the same question independently, and where
they disagreed with each other or with what this repository already does, the
disagreement is recorded rather than resolved by whoever wrote this down.

LESSONS.md holds the record of what happened and what was learned, and PLAN.md
holds the decisions. This holds the shape.

## The layers

Seven, and the ordering is by what they can see rather than by how many there
are of them. Both models produced substantially this list without seeing each
other's.

**L0, the model.** Pure functions and small state machines, tested in memory
with no terminal anywhere: character widths, UTF-8 slicing, BBcode parsing,
palette reduction, the history ring, the undo stack, escape decoding. Answers
whether an algorithm is right, and edge cases are cheap here and expensive
everywhere else. **Not** escape sequences, redraw, or anything about a real
terminal.

**L1, conformance with the C.** The recorded corpora: probes that `#include`
isocline's own sources, replayed in Go and compared byte for byte. Answers one
question and only one — did the port change what the original did? **Not**
anything the C has no answer for, which means nothing about the Go-only API,
cancellation, `log/slog`, or usql. A corpus cannot record what the C has no
opinion about, and this document's worst failures have come from forgetting
that. Every corpus of the C is recorded from isocline at the commit in
`internal/pin/isocline.commit` (D160). With `-update`, a test calls
`pin.Check` on the probe first, and stops when the probe was built from
another commit or from a commit that nothing recorded.

**L2, session semantics.** The `Session` driven over fixed input with streams
in memory, asserting what a user would say happened: the line that came back,
the history that resulted, the completions offered, the undo state. Answers
behaviour without the noise of escape sequences. **Not** the bytes: asserting
`\e[2K` here produces tests nobody can read and that break when a redraw is
made more efficient without changing what is drawn.

**L3, the pseudo-terminal.** `internal/capture`: a real pty, input in chunks,
output recorded until the program goes quiet, compared against byte-exact
transcripts. Answers the redraw protocol — what is actually emitted to move a
cursor, repaint a wrapped line, clear a menu, turn echo off. This is where
resize, bracketed paste and password echo belong. **Not** rendering, and not
line-editing logic that L2 answers more legibly.
On Windows, L3 records the screen of a console after each step instead of
bytes (D135). `TestExampleMatchesTheC` there compares the screens of
`_examples/isocline` with those of the C demo, and lists each step where
rline departs from the C on purpose.

**L4, real terminals.** `uitest`: real emulators on a private compositor, a
virtual keyboard, screenshots. Answers the two things no other layer can — what
a terminal *renders*, and what a terminal *encodes a keystroke as*. Shift-enter
and ctrl-left do not exist in ASCII, and which bytes they become is the
terminal's decision. **Not** editing logic. Running six GPU-accelerated
emulators to find out whether history search found the right entry is a waste
of a machine and an hour. The sessions in `uitest/checks.go` type the same
keys into rline and into GNU bash in the same terminal, so that a person can
hold what rline draws against what bash draws.

**L5, the consumer contract.** usql's seam: a fake parser owning the read loop,
pulling lines through a callback, recomputing the prompt per line from its five
states. Answers whether rline holds up under inversion of control, which is the
thing usql actually does. **Not** rline's internals.

**L6, robustness.** Fuzzing, mutation testing, races, cross-compilation.
Answers whether it crashes or fails to build. Not a correctness oracle: a
mutation that survives is a question, not a defect.

## What exists today, honestly

L1 is the strongest layer by a distance: roughly 130,000 calls across 19
corpora. L3 exists and is real. L4 exists as of this week. L6 exists as
`tools/mutate.sh`, the cross-vet loop, and three fuzz tests:
`FuzzEscapeDecoder`, `FuzzEscapeRoundTrip` and `FuzzMarkup`. Without
`-fuzz`, each one runs its seeds and the inputs that once failed it, which
are kept in the `testdata/fuzz` folder of its package.

L0 exists but unevenly — `internal/text`, `ansi` and `key` have real unit
tests; other pure logic is covered only through L1, which means it is tested
against the C rather than against what is true.

L2 is `driven_test.go` and its `feedEnv` helper. `screenAt` reads what a
draw wrote as a screen of a given width. `screenSized` gives that screen a
number of rows, and then a line feed or a wrap on the bottom row scrolls it,
as a terminal scrolls. `TestAPromptTallerThanTheTerminal` holds what bash 5.3
showed on a terminal of five rows with it (backlog item 105). `feedEnv` builds the
environment of a `Session` that reads fixed keys and writes to a buffer, on
a terminal 80 columns wide and 24 rows high. A test then asserts the line,
the cursor or the completions that came back. L2 has no folder, because a
test stays in the package that it tests. So a test for the behavior of a new
feature goes in `driven_test.go`, or calls `feedEnv` from the test file of
the feature.

L5 is `consumer_test.go`. It holds a fake of usql, the type `consumer`,
which works as usql's handler worked on 2026-11-30. The fake owns the read
loop and pulls each entry through `ReadLine`. It works out the prompt of
each entry from its own state, and sets the marker of a wrapped row with
`SetPrompt`. `WithContinue` and `WithRowPrompt` ask it whether an entry
goes on and what each row shows. It also uses `PushInput`, `SetCompleter`,
`Release`, `RunAtPrompt`, the history methods, and the options that the
config module gives. The package cannot import the config module, because
that module requires this one, so the fake gives the same options by hand.
`config/prompt_test.go` does the other half: it builds a Prompt from
`Result.Options` on a terminal of its own, types lines into it, and holds
that each key of the history stanza and the editor stanza reaches them. It
found that a history of n entries kept n-1 once lines were typed, which
[PORT.md](PORT.md) lists.
It runs on a `Terminal` of the test (D79). A test drives the fake through
the public API only, and asserts the entry, the history, the file and the
screen. One test needs a real terminal, and it is in
`consumer_pty_test.go`. Its twin on a Windows console,
`TestConsoleReleasesTheConsole`, is in `sys_windows_test.go`, with
`TestConsoleRunAtPromptWakesTheRead` for the wake of D87. Both open the
console of the process, or make one with `AllocConsole` when the process has
none, as over SSH. So they run as a test binary over SSH, and the comment
above them gives the command. Both passed twice on Windows 11 on
2026-12-02, on the console of an SSH session, and four builds broken on
purpose failed them: a wake that sets no event, a wait that does not watch
the event, a Release that reads a key while the child runs, and raw mode
that stays on for the child. PowerShell splits `-test.run` at the dot, so
the flags go in quotes in the form `"-test.run=PATTERN"`.

The tests hold these, and each one was broken with `tools/mutate.sh`:

- `TestConsumerPromptFollowsItsState`: the prompts of each entry and row,
  from psql's states, after a connection and after Up.
- `TestConsumerKeepsOutputLeftMidLine`: usql issue 215.
- `TestConsumerHistory` and `TestConsumerReadsAnOldHistory`: usql issue
  414, the options of the config module, a read that usql does not record,
  and a history file of the old line editor.
- `TestConsumerCompletesFromTheConnection`: usql issue 478, by the names
  that Tab completes, because rline cannot say which completer it holds.
- `TestConsumerReadsFocusAsNoKey`: the focus fault behind usql issues 93,
  122, 483 and 490, against runs of bash 5.3. It found that a focus out ate
  the key after it, which [PORT.md](PORT.md) lists.
- `TestConsumerHighlighterSeesEveryRow`: the highlighter gets every row.
- `TestConsumerRunsWorkAtThePrompt`, `TestConsumerInterrupt`, and
  `TestConsumerReleasesNoFile` and `TestConsumerReleasesTheTerminal`, which
  hold usql issue 508.

When usql starts to use something more of rline, add it to the fake and
give it a case here.

L4 has a second part in the module `test/` (D151). It runs a Session with
`WithTerminal` on ghostty-web, a terminal in a web page with the API of
xterm.js and the parser of Ghostty, in headless Chrome driven by chromedp.
The keys go in as key events of Chrome, so ghostty-web encodes them as the
VS Code terminal and hail's page would. Each test reads the rows of the
screen and the cursor from the buffer of the terminal, and waits until they
are what bash or a decision says. A failure prints the screen and every
byte that rline wrote. Run it with `cd test && npm ci && go test ./...`.
CI runs it in the job linux-amd64 only, with `RLINE_REQUIRE_CHROME=1`, so
that a missing Chrome fails the job there and does not skip the tests
(D154).

The tests hold these, and `tools/mutate.sh` with `MUTATE_MODULE=test` broke
each of them:

- `TestTypingALineAndEnterGivesTheLine`: letters, a space and Enter, and
  the cursor at the start of the next row after Enter.
- `TestALineWrapsAtTheWidth`: a row that the line fills to the edge, the
  cursor at the start of the next row, and the whole line at Enter.
- `TestLeftHomeAndEndMoveTheCursor`: the sequences ESC [ D, ESC [ H and
  ESC [ F that ghostty-web sends, and the commands they run.
- `TestCtrlRFindsALineInTheHistory`: the prompt of reverse-i-search, the
  newest match, and the cursor at the start of the match.
- `TestTabCompletesAWordAndListsTheChoices`: one completion with its
  space, the shared prefix, the Tab that lists only after a Tab that
  changed nothing, the columns of the list, and the bells that ghostty-web
  rings, which `WithStderr` sends to the page (D153).
- `TestAResizeDrawsTheLineAtTheNewWidth`: a line that a narrower terminal
  reflows, with rows above it that must stay, and the new width after it.
- `TestAResizeWithoutReflowDrawsTheLineWhereItWas`: the same line in a
  terminal that cuts the row and does not reflow it, as xterm.js 6.0.0
  does. The page acts as xterm.js when its address has `reflow=0`, and
  its Terminal says that it does not reflow (D155).

The module does not show what the parser of xterm.js draws, and it does not
run rline as WebAssembly in the page: rline runs in Go on the host. It
found that a Terminal needed a carriage return in front of each newline,
which rline now writes itself (D152). Its Terminal writes the bytes as it
gets them, so every test holds that. It also found that ghostty-web 0.4.0
puts a cursor after the end of the text in the wrong place when a resize
reflows it (backlog item 176), and that the bell did not reach the
Terminal, which D153 changed. The measurements of that fault showed that
rline drew a line one row too high in xterm.js after a resize, which D155
changed.

## The gaps, by feature

Both models were asked to name these specifically rather than in general, and
they agreed closely. What tests each one now is below, and what is still
open is in [BACKLOG.md](BACKLOG.md).

**Resize.** `TestResizeReportsAChange`, `TestResizeDrawsTheLineOnce`,
`TestResizeKeepsThePosition` and `TestResizeWithContentBelowTheLine` in
`prompt_test.go` hold the arithmetic: the cursor stays on its character, and
the line is drawn once. `TestAResizeMeasuresTheRowsAsTheyWereDrawn` in
`host_test.go` reads the screen after a terminal narrows under a line of
several rows. `uitest` has two sessions for it. A step of a session in
`internal/capture` can change the size of the pseudo-terminal, and the
system then sends the program SIGWINCH. The session `resize` records the C
demo as the terminal narrows twice under a line and gets wider again, on
Linux. `TestExampleFollowsTheCOnAResize` records `_examples/isocline` in
the same session, and reads both on `capture.Terminal`, a model of a
terminal that reflows its rows. rline draws at once what the C draws at the
next key, and after that key the two screens are the same. On Windows a
step changes the size of the console, and the console tells the program
with an event. `TestExampleMatchesTheC` compares the screens there. rline
draws at once there too, and the C at the next key. hail-win11 ran
`TestExampleMatchesTheC` on 2026-12-05, and the session `resize` departed
at steps 2, 4 and 6, the steps that change the size, and matched the C at
every other step.
`TestAConsoleResizeEndsTheWait` in `decoder_test.go` holds, on every
system, that the event ends the wait for a key, with a console of its own.
`TestConsoleResizeEndsTheWait` holds it on a real console, on Windows only.
It passed on hail-win11 on 2026-12-05, five runs in five, and failed when
`waitConsoleKey` was broken so that the event did not end the wait. The
pseudo console of sshd starts with a `FOCUS_EVENT` in its input, so the
test empties the input before it begins.
`TestAResizeAtTheQuestionDrawsTheLineAsBash` in `driven_test.go` holds a
resize while the question before a list waits, against the bytes of bash
5.3 (D136).

**Bracketed paste.** Tested since D66. The corpus records what readline 8.3
does with a paste, and `TestSessionMatchesReadline` replays it through the
decoder. `TestReadLineKeepsAPaste` pastes into a pseudo-terminal, with and
without the mode. A paste must arrive as text and not as decisions to
execute something.

**History search.** The readline corpus holds about 70 cases of it:
incremental search with Ctrl-R and Ctrl-S, a query typed and rubbed out,
the next match, a failed search, Ctrl-G and Escape, the keys that end a
search, the search that does not search as you type, and the searches of vi
mode. `TestEmacsCommandsMatchReadline` and `TestSessionMatchesReadline`
replay them.

**Undo.** The readline corpus holds the undo cases of readline 8.3.
`TestUndoTakesBackEveryEdit` in `internal/readline` holds undo as a
property, over 400 random sequences of the editing commands of emacs mode:
undo until the bell brings back the empty line, each line it shows on the
way back is one the sequence showed, in reverse order, and revert-line
brings back the empty line at once. Five breaks of the undo list failed it.
It does not hold where undo leaves the cursor, which the corpus holds.

**The help screen.** `TestHelpMatchesC` holds the text against the C.
`TestHelpLeavesTheLineAsItWas` draws the help over a line of one row and a
line of three, and holds that the line is drawn again under the help, with
the cursor where it was, and that the keys after it edit the same line.
`TestCompletionMenu` holds F1 in the completion menu.

**Password.** `TestPasswordStaysOutOfTheLog` holds that no byte of a
password reaches the session log on the path that reads through the
decoder, which Windows takes (D54). See USQL.md.

**Markup, palette reduction and width.** Each has a test at L0 now:

- `FuzzMarkup` feeds the markup parser any text. It holds that the parser
  does not panic, leaves no tag open, gives one attribute for each byte of
  text, measures the text that it gives, and reads escaped text back as the
  text. Its first run found that a zero byte put every attribute after it
  one byte out. It then ran for ten minutes, 56 million inputs, and found
  nothing more.
- `TestReductionFindsAnExactColor` holds that a color of the palette
  reduces to that color, and `TestGraysReduceInOrder` that a lighter gray
  never reduces to a darker one, in 256 colors and in 16.
- `TestStepsAgreeWithTheWidth` holds, over text with combining marks,
  joiners and wide characters, that the cursor stops at the same places
  forward and back, and that the widths of its steps add up to the width
  that the redraw measures.

**Brace matching.** `TestBraceMatchingIgnoresQuotes` holds that a quote is
not a brace, so an apostrophe in a string of SQL or in a word does not stop
a brace after it from matching. A brace inside quotes does not count, as in
readline (D116). `TestBraceInQuotesDoesNotCount` holds that against runs of
bash 5.3, and `TestBraceInQuotesIsNotMarked` holds it for what is drawn.
A closing brace goes with the nearest open brace of its own kind (D117).
`TestBraceMatchesOnlyItsKind` holds that against runs of bash 5.3, and
`TestBraceOfAnotherKindIsNotMarked` holds it for what is drawn.

**Tab with the completion menu.** `TestTabMatchesC` replays
`testdata/default/generate-completions.txt`, which
`tools/probe-generate-completions.c` records from the C. It holds which of
the three branches of `generateCompletions` runs, whether the shared start
goes in before the menu opens, at the limit of 250 completions and either
side of it, and the autotab key that one completion pushes back. Eight
breaks of `generateCompletions` failed it. Its first recording found that
the shared start could end inside a character, which
`TestTabEndsAtAWholeCharacter` now holds against bash.

**A static build.** `TestStaticBuildReadsAsTheNormalBuild` builds the bash
example as go build makes it, statically without cgo, and statically with
cgo, as usql issue 546 builds usql. It holds that each build answers
isTerminal as the normal build does, under a pseudo-terminal and with pipes,
and that it does not spin while its input waits or when the input ends.

## What usql needs and nothing tests

A `context.Context` on `ReadLine`, cancelled while a read is blocked, returning
`context.Canceled` with the terminal put back and no goroutine left spinning on
a descriptor. The machinery for this exists and is orphaned: `asyncStop` makes
a blocked read return and `key.EventStop` unwinds the edit loop, and the only
caller outside the interface is a test.

The prompt recomputed between lines of one statement, which is what usql does
on every line, crossed with history navigation that has to keep the prompt's
width right.

A logger that is a `log/slog` handler rather than an `io.Writer`, which is also
what would let a password read say "not this" — see the open question in
PLAN.md.

Cursor shape, vi modes, terminfo and inputrc, each of which is a decision
before it is a test.

And the seam itself: an API under which usql stops owning the read loop.

## A regression test waiting for the consumer layer

From the usql session, and the clearest argument yet for building L5.

usql issue 478: table name completion stopped working between 0.18.x and
0.19.x. Three lines had been dropped from `handler.go` — the reinstalling of
the completer after a successful connect — so usql kept the default completer
it had installed at startup, which knows connection strings and has no
database connection and therefore no table names. Reported by five people
against three databases on two platforms, live for about ten months, and
eventually found to have been fixed months earlier with nobody closing the
issue.

What makes it worth a test here rather than only there is the shape of the
failure. Completion did not error and did not crash. It returned an empty
candidate list, which is indistinguishable from "there is nothing to complete
at this point". Nothing in any suite noticed.

The test is not that completion returns the right names, which needs a
database. It is that the completer in effect after connecting is not the one
installed before it — the invariant that actually broke — and it belongs at
L5. `TestConsumerCompletesFromTheConnection` now holds it, through the names
that Tab completes.

### What it asks of rline's API

`SetCompleter` is write-only: there is no way to ask a Session which completer
it holds. Inside, the two states are already distinct, because `completer ==
nil` short-circuits before anything is generated. From outside they are not,
and a caller cannot write the assertion that would have caught this.

Whether to expose that is a design question rather than a test one, so it is
in PLAN.md's open questions rather than settled here. The general form is
worth stating either way: an API that lets a caller reach a state where a
feature silently yields nothing, with no way to ask whether the feature is
attached at all, will grow this bug again in some other shape.

## What usql's open issues ask for

From the usql session, as requirements for the migration rather than as bugs.
Eight issues are held open against the switch to this package.

**A five-year family: #93, #122, #483, #490.** The same symptom in four
reports across five years — the editor silently starts treating ordinary keys
as though a meta prefix were pending, so `b` goes back a word, `f` forward,
`d` deletes to end of line. Two name alt-tab or window switching as the
trigger, on Windows; two name no trigger and no platform.

Measured here, which is a mechanism and not yet a demonstration: the escape
decoder turns `CSI I` into Tab or PageUp and `CSI O` into F3. Those two
sequences are what a terminal sends on focus in and focus out, and alt-tab is
what produces them. So a focus notification arrives as a keystroke, and a
spurious Tab opens the completion menu, after which ordinary keys do something
other than insert themselves.

Neither rline nor isocline ever asks for focus reporting, so those sequences
should not arrive at all — unless something else enabled it and did not turn
it off. Which is the next issue.

Stated as separable claims, because the middle one is the only one measured:
a program can leave modes set that rline did not set; rline mis-decodes two of
them into keystrokes; and that is what the four reports describe. The third is
a hypothesis. The second is a defect either way — a notification is not a key,
and decoding one as the other is the same species as an empty candidate list
being indistinguishable from nothing to complete.

**#508 is a second seam, not the other end of this one.** It was recorded here
as probably the same fault, and the usql session corrected that with the
reporter's measurement: `less` opens the terminal directly and reads every
other keypress, so nothing is left in a bad state and two processes are simply
both reading. The correction is worth keeping because the tidy story — one
root cause behind five issues — was mine and was wrong, and the thing that
broke it was somebody going to the thread rather than reasoning further.

It is testable here today, which the same correction established: the
reporter's reproduction is twenty lines, imports a line editor directly and
needs no database and no pager configuration. Run against this port with a
control:

    no child holding the terminal   the editor read 10 of 10
    with a child                    the editor read 0 of 10

The child was `cat`, which reads greedily; `less` reads one key and waits,
which is why the report describes alternation rather than starvation. The
split belongs to the other reader rather than to the bug.

What it asks of this API is a way to stop reading and give the terminal back
for the length of a child, and to take it back afterwards. And the reporter's
asymmetry — the first pager after startup behaves, later ones do not — is
unexplained, so a fix that stops the double-read without accounting for it is
probably incomplete.

**#472, which needs two things neither implementation has.** Tab is bound to
completion, so a literal tab cannot be typed or pasted: `select 'a<TAB>b'` is
impossible. `key.CtrlV` exists as a code and nothing implements literal-next,
and bracketed paste is absent from isocline. Paste wants bracketed paste,
because pasted text should not trigger completion at all; typing wants a
quoted-insert binding. rline has both now: Ctrl-V runs `quoted-insert`, and
D66 added bracketed paste.

**#236 and #552, vi bindings**, filed five years apart, with chzyer/readline's
vi mode named as prior art. Not urgent, and worth knowing before a mode
abstraction is designed rather than after.

### The five that arrived later, three of them measured

usql now carries a `readline` label and thirteen open issues wear it. Five
were not in the first list, and three of those were checkable here without
usql.

**#215, the one with priority, is this package's and cannot be fixed without
it.** `\echo -n` suppresses its trailing newline correctly and the editor then
erases the line before drawing the next prompt, so the output is never seen.
psql leaves it and draws the prompt after it. Measured: the redraw begins with
`term.startOfLine()`, an unconditional carriage return, and then draws over
whatever was on that row. There is no way for a caller to say "I have left the
cursor mid-line on purpose, draw after it". So a consumer cannot fix this
alone, which is what makes it the priority of the thirteen.

**#414 is already answered by the port's design.** The report is a history
file corrupted on exit with entries concatenated and no newlines between them.
Here every entry is escaped before it is written — an embedded newline becomes
the two characters `\n` — and each is followed by a real newline, so a
multi-line query cannot run into the next entry. The file is also written
beside the old one and renamed over it rather than truncated, and a file that
was not read in full is refused rather than saved over. Three separate
departures from the C, and the first of them is the one 414 describes.

**#546's described mechanism is not in this port.** The reporter's diagnosis,
which they flagged as coming from an AI and unverified, is that in a static
build the reader stops blocking and returns empty results, spinning the
caller's loop. Measured: with input already at its end, the first `ReadLine`
returns `io.EOF` in about a microsecond and every later one does too. A caller
that checks the error cannot spin. That does not clear the static-link case,
which is a different question from EOF handling; it does say that the
mechanism as described is not here. `TestStaticBuildReadsAsTheNormalBuild`
now holds the static-link case: two static builds of the bash example answer
isTerminal as the normal build does, and none spins.

**#72 and #320 are history behaviour and are not yet examined**: prefix
filtering on up-arrow, and walking history by query rather than by line. Both
are plausible requirements rather than defects, and both want the model layer.

### The shape they share

Every one of these produces plausible output rather than an error. Nobody
reported a crash; they reported that `b` went backwards. That is why the
family survived five years and four reporters: each report reads as user
confusion. It is the same shape as the completer that silently returned
nothing, and the same shape this repository keeps finding in its own tests.

The test that would catch the family is one that drives a session, injects a
focus sequence mid-line, and asserts what the next ordinary key does. That is
L3, and it does not need a database, a terminal emulator, or usql.

## The readline corpora

The commands of GNU readline are checked the way the port of isocline was:
against recordings of the real thing (D45, D46). `tools/probe-readline.c`
drives readline 8.3 through its callback interface, one key at a time, and
records the line, the cursor, the mark, and whether the line was handed back.
`testdata/readline-emacs.txt` holds the cases, and
`testdata/readline-binds.txt` holds readline's default keymaps and the names
of all of its commands. `internal/readline` replays them.

Three fields of a case cover what that leaves out:

- `out` records what readline writes to its output stream, as the dump
  commands and `export-completions` write. The test compares the text,
  without the line breaks around it, which rline draws in its own way.
- `again` goes on after readline hands a line back, so that the keys after
  it edit the next line. `operate-and-get-next` needs it.
- `blocking` runs `readline()` in place of the callback interface, as bash
  does. Three commands read keys of their own and do nothing through the
  callback interface: `execute-named-command`, `operate-and-get-next` and
  `arrow-key-prefix`.

Every command that readline 8.3 has is in `internal/readline`.
`TestEveryCommandIsReadlines` holds that the package has no name that
readline does not, and the cases of `dump-functions` list every name that
readline has, so a missing command fails them.

How long readline waits for the rest of a key sequence (D98) cannot be
recorded through the callback interface, because the probe feeds every key
at once. `tools/probe-waits.c` reads one line with `readline()` from a
pseudo-terminal, with an inputrc file and a history, and prints the line it
got. `waits_pty_test.go` types the keys of each case of `waitCases` into it
with pauses between them, in real time, and `testdata/readline-waits.txt`
holds the lines. `TestWaitsMatchReadline` types the same keys with the same
pauses into rline. A pause in a case is well below the wait of readline
that it is about, or well above it, never at the edge: 30 ms and 300 ms for
the wait of 100 ms in a search, 200 ms and 900 ms for the default
keyseq-timeout of 500 ms. Eight breaks of the waits failed it.

`TestSessionMatchesReadline` in `driven_test.go` replays the same cases
through the whole edit loop: the decoder, the keymap that rline builds from
the inputrc defaults, the line and the editor. It runs in the readline
configuration of D45, with no rows, hints, brace insertion or highlighting,
and compares the line and the cursor at the end of each case. It found that
the zero byte, which a terminal sends for ctrl+space and which readline binds
to `set-mark`, decoded as no key at all.

Three limits of the recordings, stated so that nobody reads more into them:

- The kill ring is not exported by the shared library, so the probe cannot
  print it. A case yanks to show what the ring holds.
- The bell is not recorded. A command that rings it and changes nothing
  cannot be told from one that does nothing.
- Once readline hands a line back, its cursor is already reset for the next
  line, so only the hand back is compared on that step.

Every rule that the recordings hold was broken on purpose with
`tools/mutate.sh`, and each break failed the replay, apart from one that
only rings the bell.


Assertions for anything that can be stated: a cursor column, a history entry,
an error being `context.Canceled`. Goldens only for byte protocols and for
pictures, which is to say L1, L3 and L4. A golden that could have been an
assertion is a golden nobody will read.

Every golden needs a generator, and the generator is checked in. A recording
whose origin is a person's afternoon cannot be regenerated when the thing it
records legitimately changes.

A new feature arrives with, in order: a note saying what it is for; a C probe
**only** if parity with isocline matters, and never for something Go-only,
because the corpora are a record of the original and widening them to cover new
work destroys what they are for; unit tests at L0; a transcript at L3 if it
emits anything; a `uitest` session if it can be seen; and an L5 case if usql
touches it.

## What is deliberately not tested

**Pixels across machines.** Font rendering varies by hinting, subpixel geometry
and graphics driver. Screenshots are artifacts for a person; the mechanical
comparison is the byte log. Both models said this unprompted.

**The C library itself.** The corpora encode its behaviour; testing isocline is
not this project's job.

**Terminals nobody has.** vt52 and adm3a are not targets. `TERM=dumb` falling
back to a plain reader is, and that is a different test.

**Performance as correctness.** Benchmarks are a regression gate, not an
oracle.

## Where both models disagree with what this repository does

Recorded because it is a live question and not a settled one.

The cross-vet loop runs over all 47 `GOOS/GOARCH` pairs on every push, and both
models think that is too much. Gemini's argument is that terminal behaviour is
decided by three OS families, and that `linux/riscv64` against `linux/amd64`
tests the Go compiler rather than this package. DeepSeek's is milder: keep the
sweep, run it nightly rather than per-commit.

The counter-argument, which is this repository's own history, is that the loop
has caught real faults twice — a test file whose build tag stopped matching its
source, and a function implemented for two of three tag groups — and that both
were invisible to a three-platform check. The cost is minutes on a hosted
runner.

What is not in dispute is that the *architectures* add nothing: the value is in
the 15 systems, not the 47 pairs. Whether to keep sweeping pairs, and whether
per-commit or nightly, is the maintainer's.

The maintainer decided it in D60. The loop vets the 13 pairs in
`tools/systems.txt`, one for each build tag, on every push.
`TestEveryFileBuildsSomewhere` makes sure that every file of the module
compiles in at least one of them, which is the fault that the hand-written
list of ten systems hid.
