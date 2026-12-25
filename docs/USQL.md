# What usql needs from rline

usql is the program that rline exists for. This document says how the API of
rline answers each thing that usql does with its current line reader, which
open usql issues need something from rline, and three faults that reading
those issues found.

D16 in [PLAN.md](PLAN.md) sets the direction: rline never adapts to usql. The
sections came from the old `PLAN.md` in the root, unchanged, when the
documents moved to `docs/` (D36).

## What rline offers usql

The maintainer set the direction on 2026-09-20 and it decides every question
in this section: **rline never adapts to usql.** usql is the program this port
exists for, but it is meant to be a blind consumer of a package that knows
better, and it will adapt here once this is working. Where usql's current
reader does something poorly, the answer is to do it well and let usql come to
it, not to grow a second way of doing it that matches what usql has.

So the eleven methods of `usql/rline.IO` are read here as a list of things
usql will need to do, not as a list of shapes to fit.

That change of question is also why the section can stop drifting. "What usql
needs" is a question about a moving target, and it produced two wrong answers
from two people in opposite directions, both by asking what would fit. "What
rline offers" does not depend on what usql happens to do this month. The
error stream is the clean instance: usql's two streams interleave however the
operating system buffers them, so the thing worth building was never a second
destination — it was the ordering guarantee, and that only became visible
once the question changed. ken-mba's observation, and the best argument for
the principle that either of us has made.

Five need nothing. `Close`, `Interactive` and `Password` map straight across.
`Completer` maps to `SetCompleter`, which also lets usql replace the completer
when the connection changes, which is what it does today. `Stdout` maps to the
`*Prompt` itself, which is an `io.Writer`, and a better one than `os.Stdout`
because the terminal it writes through is the one that knows where the prompt
is.

Three are renames usql makes in its adapter, and each is the better shape.
`Next` returns runes where `ReadLine` returns a string and can also say that a
line was given up rather than ended. `Prompt(string)` sets a whole prompt
where `SetPrompt` takes a marker and a continuation marker, which is what a
statement spanning rows needs. `Save(string) error` does two things where
`AddHistory` and `SaveHistory` do one each. `WithRowPrompt` gives each row
after a newline its own prompt, which psql's `%R` and `%l` in PROMPT2 need
(D96).

`Cygwin` is a concept this package should not have. The Windows console is
handled natively, so there is nothing for usql to ask. It drops the method.

`Stderr` is built, and is better than what usql has. `WithStderr` says where a
program's errors go and `Session.Stderr` returns the writer. usql today
writes to `os.Stdout` and `os.Stderr` directly — `readline.Stdout` and
`readline.Stderr` in gohxs/readline are plain package variables holding those
two, `std.go:12` and `:13` — so its two streams interleave however the
operating system buffers them. Here they keep their order, because the
terminal is flushed before each error.

`SetOutput` is the one thing usql should stop doing rather than the one thing
this package should add. Its `outputHighlighter` at `handler/handler.go:134`
takes the accumulated statement buffer from previous reads, prepends the line
about to be drawn, re-parses the whole thing with the driver's SQL parser,
highlights all of it, and returns only the last line with a
colour-continuation prefix. All of that exists because gohxs/readline hands it
one line at a time while a SQL statement spans several.

It does not have to. `WithContinue` keeps a whole statement in one buffer
across as many rows as it takes, and hands it back at once, which is what the
example demonstrates. `h.buf` is reset after each statement and on interrupt
— `handler.go:262` among others — so it never holds more than the one
unfinished statement `WithContinue` already holds. A `Highlighter` therefore
sees the whole statement as it is typed, and marks it with named styles
rather than returning a decorated string with a colour left open.

That last detail is not incidental: the open colour is what made the newline
bleed in `MarkupWriter` a real fault, and the structured interface cannot
produce it.

This is the claim in the section most worth checking before it is relied on,
because it is the one nobody has built yet. The check is cheap: point a
`Highlighter` at a multi-row statement and see whether it is handed all of it.

### Ctrl-C now says so, which is the one behavioural departure

usql cannot work without telling Ctrl-C from an empty line. Its loop reads
`case err == rline.ErrInterrupt: h.buf.Reset(nil); continue`, which is how a
user abandons a half-typed statement, and `main.go` lets that error out of the
program without reporting a failure.

The C cannot say it. Ctrl-C deletes the line and ends the loop, and the C
hands back an empty string, byte for byte what Enter on an empty line gives.
That is deliberate rather than a fault: `editline.c:949` says "ctrl+G or
ctrl+c cancels (and returns empty input)". So this was the one place where
fidelity to the C and the needs of the program this port exists for pointed in
opposite directions.

The maintainer decided for the program. `ReadLine` answers `ErrInterrupted`
for Ctrl-C. The C treats Ctrl-G alike, but in rline Ctrl-G is readline's
abort, which rings the bell and leaves the line (D45). Ctrl-D on an empty line
still answers `io.EOF`, and the two are deliberately not folded together: one
says the line was given up, the other says there is no more input.

This is the only place where the port departs from the C over a behaviour
rather than a fault, and it is listed under the departures in PORT.md as well.

usql users now see the text of an entry that Ctrl-C gave up stay on the
screen, as in bash and psql (D122). `^C` goes where the cursor is, over the
text after it, and no longer at the end of the entry. Ctrl-C at `--More--`
gives the entry up too. usql gives `WithKeepInterrupted(true)` in `run.go`.
That option changes nothing now and is deprecated, so usql can drop it.

### What the count is now

Five need nothing, three are renames usql makes, `Cygwin` is dropped,
`Stderr` is built, and `SetOutput` is a thing usql stops doing. That is the
eleven, and nothing on the list is waiting on this package.

This section is checked against a usql checkout rather than remembered, and
it has drifted once already: `Stderr` was recorded as fitting because a
`*Prompt` is an `io.Writer`, which is true and is not the question. Anything
written here about what usql does should be re-read against the source before
it is relied on, with the file and line beside it as above.

The drift went in while this section was being rewritten against the new
names, not while it was being researched: the first audit said outright that
`Stderr` had no answer, and the rewrite upgraded it to fitting on a true
statement that answered a different question. That is the ordinary way a
document goes wrong, and it is why the file and line matter more than the
sentence — ken-mba found it by opening `usql/rline/rline.go` rather than by
re-reading this.

## The history and editor stanzas of config.yaml

The usql session asked on 2026-11-30 that usql read the `history` and
`editor` stanzas of its `config.yaml` as hail reads them, from one package,
and the maintainer approved the request on that day. The module
`github.com/xo/rline/config` is that package (D101). It is in `config/`,
with a `go.mod` of its own, and it is tagged `config/vX.Y.Z`.

usql does these things to use it:

1. Decode the two stanzas with goccy/go-yaml into a value that starts as
   `config.Default()`, so that `editor.color` stays on when the file does
   not set it.
2. Give `config.Program` the directory of `config.yaml`, `styles.Get` as
   `Lookup`, the capture names of its highlight queries as `Captures`, and
   its history file as `HistoryFile`: `$XDG_STATE_HOME/usql/history`, or
   `USQL_HISTORY` when it is set. If `USQL_HISTORY` wins over
   `history.file`, set `History.File` to it before the call.
3. Put `Result.Options` after its own options, and print
   `Result.Warnings`. When `Result.Styles` is not nil, call its `Define` on
   the Prompt after `rline.New`, or read `Styles.Spec` of each capture in
   the highlighter of usql, which defines its styles as it goes.
   `Styles.SpecLanguage` gives the spec of a capture in the language of the
   database, such as `keyword` in `postgres`, from an entry of the style for
   that language when it has one (D144).

With no `history.control`, usql keeps every line from now on, as bash does
with `HISTCONTROL` unset, and no longer moves a repeated line to the end
(D72). The maintainer decided this on 2026-11-30. A line of one character goes
in too, because the config module always gives `WithHistoryControl` (D103).
`history.ignore` leaves out the lines that its patterns match, as
`HISTIGNORE` does in bash, with the matcher of hail (D106).

When `\config` changes a key of the `history` stanza while usql runs, usql
gives the options of `config.HistoryOptions` to `Session.Set` (D141). Set
takes every option that `HistoryOptions` returns, and each option does what
it does in `New`. A lower `history.size` drops the oldest entries, as a
lower `HISTSIZE` does in bash, and `history.file_size` applies at the next
write of the file. An empty `history.size` or `history.ignore` gives the
default of rline, and an empty `history.file_size` gives the value of
`history.size`, as `HISTFILESIZE` is `HISTSIZE` by default, so through Set
each goes back to the default (D145, D159). Call Set between two reads, or
from the function of `RunAtPrompt`.

## The history file since D159

Since D159, `ReadLine` appends each line to the history file under a lock,
as bash's `history -a` does, so two usql at once keep the lines of both.
`SaveHistory` writes the whole history over the file, as `history -w` does,
and takes away the lines that other usql appended since this one read the
file. So usql calls `SaveHistory` only when it means to replace the file.

usql reads the answer to `\prompt` and the rows of a copy with
`readUnrecorded` in `handler/handler.go`. It copies the history, reads the
line, and puts the copy back with `ClearHistory`, `AddHistory` and
`SaveHistory`. The `SaveHistory` there now takes away the lines of every
other usql on the file. usql reads such a line with
`Set(WithManualHistory(true))` instead, and turns it off with
`Set(WithManualHistory(false))` after the read. `ReadLine` then puts no
line in the history and appends none to the file, and the history after
the read is the history before it, with no copy:

```go
func (h *Handler) readUnrecorded(prompt string) (string, error) {
	if err := h.l.Set(rline.WithManualHistory(true)); err != nil {
		return "", err
	}
	defer func() { _ = h.l.Set(rline.WithManualHistory(false)) }()
	h.reading = true
	defer func() { h.reading = false }()
	return h.l.ReadLine(prompt)
}
```

`config.HistoryOptions` never gives `WithManualHistory`, so the `Set`
after the read puts back what usql had. When usql gives
`WithManualHistory(true)` itself, it puts back that value instead.

`WithHistoryHint(true)` shows the rest of the newest history entry that
starts with the line, as fish does. usql gives `WithHints(false)`, which
turns off only the completion hint, so the history hint can be on with it.
It is off by default, and usql decides whether to give it.

usql colors what `\p`, `\sv` and `\sf` print with escape codes of its own.
`Session.Palette` gives the colors that rline writes to the terminal, and
`ansi.PaletteMono` when rline writes no color (D140). `ansi.Format` formats
a color for that palette. `ansi.SpecSGR` turns a style spec, such as one
that `Styles.Spec` gives, into the escape sequences that rline writes for
it on that palette (D149). usql need not read the words of a spec itself.
On `ansi.PaletteMono` it gives bold, italic, underline and reverse and no
color, as rline writes them on a terminal that says that it has no color.
`Session.Palette` gives `PaletteMono` also when color is off, so usql
checks for color off itself when it wants no escape sequences at all
(D150).

## What usql needs, and who moves first

usql carries a `readline` label, and what wears it is the queue this package
plans against:

    https://github.com/xo/usql/issues?q=is%3Aissue+is%3Aopen+label%3Areadline

The arrangement is that usql attacks them as they come in and this package
plans for them. So the job here is to know, for each one, whether rline has to
offer something before usql can do anything at all — and to have measured that
rather than assumed it. Thirteen were open when this section was written, and
they sort into six kinds.

On 2026-11-30 none is open, and the list cannot be counted again. usql takes
no issues since 2026-11-04, and issues are switched off on `xo/usql`, so the
link above shows nothing. Before that, the sweep of 2026-11-04 (W4k in the
`docs/BACKLOG.md` of usql) closed 72, 93, 122, 236, 320, 472, 508, 528 and
552, and usql dropped 546 on 2026-11-29. The state of the others cannot be
read. Reports now go to the Discussions of usql, and the `docs/BACKLOG.md` of
usql is its roadmap. D97 makes [BACKLOG.md](BACKLOG.md) the queue for rline
in place of the label, and the usql session sends its requests there. The
sections below keep each issue as it was.

### rline must offer something new, or the issue cannot be fixed at all

**215, drawing a prompt after output that was left mid-line.** `\echo -n`
suppresses its newline correctly and the editor then erases the row before
drawing the next prompt. The redraw opens with `term.startOfLine()`, an
unconditional carriage return, so whatever a caller deliberately left on that
row is written over. Nothing in the API expresses "the cursor is where I meant
to leave it". This is the one the maintainer kept as a numbered backlog item,
and it is the clearest case of the shape: usql cannot fix it from its side.
D67 fixes it: rline counts the columns of what usql writes through the
`Prompt`, its markup writer and its error writer, and starts the line where
that output stopped. Output that usql writes to `os.Stdout` directly is not
counted.

**508, a child process reading the same terminal.** Measured here with a
control: ten keys, no child, the editor reads ten; with a child holding the
same pseudo-terminal, it reads none. The split belongs to the other reader —
`cat` reads greedily and takes everything, `less` reads one key and waits,
which is why the report describes alternation. What is missing is a contract
for handing the terminal over for the length of a child and taking it back.
The reporter's asymmetry, that the first pager after startup behaves,
constrains any answer. The check of 2026-11-30, at the end of "Two programs
reading one terminal" below, did not see it.

**478's invariant, which is about what can be observed.** `SetCompleter` and
`SetHighlighter` are write-only, so nothing can ask a Session what it holds
and no test can assert that connecting replaced the completer. Inside, the two
states already differ.

### rline has a defect of its own

**The focus mis-decode**, behind 93, 122, 483 and 490 as a hypothesis and a
defect on its own terms regardless. `CSI I` and `CSI O` are decoded as Tab and
F3 when they are focus notifications. Two of those four reporters named
alt-tab; none named a pager.

### New features, never in isocline either

**472**, which wants both halves: bracketed paste so a paste does not trigger
completion, and a quoted-insert binding so a tab can be typed. Neither was
in isocline, so nobody dropped them in the port. rline has both now. Ctrl-V
runs readline's `quoted-insert`, and D66 added bracketed paste.

**236 and 552**, vi bindings, filed five years apart. Worth knowing before a
mode abstraction is designed rather than after. rline has readline's vi
modes, and D53 gives the cursor shape as readline gives it: an inputrc file
puts the cursor sequence in `vi-ins-mode-string` and `vi-cmd-mode-string`,
with `show-mode-in-prompt` on.

### Already answered here

**414**, a history file with entries concatenated and no newlines. Every entry
is escaped before writing, so an embedded newline becomes two characters, and
each entry is followed by a real one. The file is renamed over rather than
truncated, and one that was not read in full is refused.
`TestConsumerHistory` holds it as a regression test.

The refusal made a fault of its own, which usql found on 2026-11-04. A
history file that the old line editor of usql wrote holds lines such as
`\dt`, which rline read as an escape that it did not know. It stopped at the
line, refused every save after it, and said nothing. D67 reads such a line as
text, and `Session.HistoryErr` gives usql the error of the last read or write
of the file. psql's `\t` and `\r` in an old file are escapes for rline, so
they still read as a tab and as nothing.

**66**, a paste without bracketed paste that took 128 seconds. rline drew the
line, and ran the highlighter on the whole entry, after each character. D67
draws only when no more keys wait.

### Probably not this package, stated narrowly

**546**, a busy loop on static builds. At end of input the first `ReadLine`
returns `io.EOF` in about a microsecond and so does every later one, so a
caller that checks the error cannot spin. That covers the EOF path and not the
static-link case: if a static build changes what `isTerminal` answers, a
different path is taken before EOF handling is reached. The mechanism as the
reporter described it is not here; that is narrower than "not ours".

**528** is evidence rather than a proposal — it predates the decision to use
this package.

### Answered by readline's commands

**72**, prefix filtering on up-arrow, and **320**, walking history by query
rather than by line. Both read as requirements rather than defects. rline
answers both with readline's commands, which are in `internal/readline`:
`history-search-backward` finds an earlier line that starts with the text
before the cursor, and `history-substring-search-backward` finds one that
holds that text anywhere. A program binds Up to one of them with
`Session.Bind`, and an inputrc file can do the same.

### What is not guarded

None of the above had a test until 2026-11-30. 508 and the focus mis-decode
were measured by probes that were then removed, and 414 was answered by
design rather than by anything that would fail if the design changed.

The consumer contract layer, L5 in [TESTING.md](TESTING.md), now holds 215,
414, 478, 508 and the focus mis-decode. A fake of usql in
`consumer_test.go` uses rline as usql's handler does, and each issue is a
test that fails when rline breaks what usql depends on. 478 is held by the
names that Tab completes, because `SetCompleter` is still write-only. The
focus test found that a focus out ate the key after it, and that was fixed
on the same day.

## A focus notification is read as a keystroke

Measured while reading usql's open issues. The escape decoder maps `CSI I` to
Tab or PageUp and `CSI O` to F3. Those are focus in and focus out, which a
terminal sends when a window gains or loses the keyboard — on alt-tab, for
instance.

Neither this port nor isocline ever enables focus reporting, so in a clean
terminal they never arrive. They arrive when something else turned it on and
did not turn it off, which a program run from the same shell can do.

Four usql issues over five years describe what that would look like from the
outside — 93, 122, 483 and 490, two of them naming alt-tab. See TESTING.md.
The mis-decode is measured; that it is what those four reporters saw is a
hypothesis.

D68 fixed it on 2026-11-05. rline reads `CSI I` and `CSI O` as keys of their
own, which nothing binds, so each rings the bell, as readline rings it in bash
5.3. `TestAFocusNotificationRingsTheBell` holds it.

A fifth issue, 508, was first recorded here as the other end of this and is
not. It is a second seam and the two are unrelated: see the section below.

## Two programs reading one terminal, and no way to say whose turn it is

usql issue 508: input meant for a pager is read by the prompt instead. It was
recorded here as probably the same fault as the focus-reporting mis-decode
above, on the reasoning that a pager could leave a mode set. That was wrong
and the usql session corrected it with the reporter's own measurement: strace
shows `less` opening the terminal directly and reading every other keypress.
Nothing is left in a bad state. Two processes have the terminal open and the
kernel gives each keystroke to whoever reads first.

This port inherits it, measured with a control rather than assumed. A child
started on the same pseudo-terminal, then ten keys sent:

    no child      the editor read 10 of 10
    with a child  the editor read 0 of 10

The child there was `cat`, which reads greedily in a loop and took everything.
`less` reads one key and waits, which is why the reporter saw a clean
alternation rather than starvation. So the split is not a property of the bug,
it is a property of the other reader, and a fix that tunes the sharing rather
than ending it would behave differently against every pager.

What it asks for is a contract this API does not have: a way to stop reading
and give the terminal back for the length of a child process, and to take it
back afterwards. Whether that is a Suspend and Resume pair or handing the
caller the descriptor with a documented obligation is a design question. What
is not in question is that "whoever reads first wins" is what happens when
nothing says whose turn it is.

One thing the reporter found constrains any answer: the first pager after
startup behaves and later ones do not. Nothing here explains that asymmetry
yet, and a fix that stops the double-read without explaining it is probably
incomplete.

D48 gives usql the contract: `Session.Release` hands the terminal to a child
and takes it back, and `Session.Size` gives the size of the terminal. rline
reads keys only inside `ReadLine` and `Password`, so it does not read while
the child runs. usql/pager uses Release.

The usql session checked 508 again on 2026-11-30, with rline v0.15.2, under
a Linux pseudo-terminal. It ran four pagers with the keys 150 ms apart, and
ten pagers with no pause between the keys. The first pager behaved as the
later ones did, so the asymmetry did not show. The limit of the check is
that it did not run in the terminal of the reporter.

## A password reaches the session log on the systems without no-echo

Found while narrowing `terminalController`, and not fixed here because the
fix is a decision about what a logger is for.

`Password` has two paths. Where the terminal can turn echo off and leave its
own line editing on, it calls `readNoEcho`, which reads through `ctrl` and so
never touches the `logReader`. Where it cannot, it goes to raw mode and calls
`readHidden`, which reads through the decoder — `keys.read()`, then `src`,
which `WithLogger` has wrapped. Every byte of the password is recorded.

`startNoEcho` is declared in `sys_unix.go` alone, tagged `unix && !aix`. The
split was taken from `go tool dist list` rather than from a list anyone typed,
which took three attempts to get right and is the method note in LESSONS.md. Ten
targets compile that file and take the unlogged path — android, darwin,
dragonfly, freebsd, illumos, ios, linux, netbsd, openbsd and solaris — and
five do not: aix, js, plan9, wasip1 and windows. Of those five only Windows
and aix have a terminal to speak of, so Windows is where it matters.

The branch is a runtime type assertion rather than a build tag, which matters
for how it was checked. ken-mba measured it on a real pseudo-terminal on
darwin — `ctrl.(noEchoDevice)` is true there, so `Password` calls
`readNoEcho` — and windows-vm measured the other side on a real console,
where the assertion is false and `Password` takes `readHidden`. Both went
through the public API rather than calling the inner function, which is what
makes them statements about what a caller gets.

Demonstrated rather than reasoned: driving `readHidden` with a logger over a
fed `hunter2` leaves the log holding

    "> h\n> u\n> n\n> t\n> e\n> r\n> 2\n> \\r\n"

which is the password, one byte to a line. Worth keeping the shape of that
string, because the obvious test for this bug does not find it: a
`strings.Contains(log, "hunter2")` returns false. A check written the natural
way would have passed while the password sat there in full.

And "recoverable" undersells it, which is windows-vm's correction after
seeing the real artefact. The bytes are in order, one per line, in a column,
with nothing between them: a person who opens the log reads the password at a
glance, more easily than if it had been written as one string, because it is
the only column in the file. So the two facts point opposite ways. A human
sees it immediately; a grep, a secret scanner looking for a known value, and
a test asserting the password is absent all answer no. The only thing that
fails to find it is a program looking for the obvious, which is every cheap
way of asking.

What defeats the check is the framing interleaved with the content, not the
escaping. A scanner that strips the direction prefixes and joins the read
lines finds the password at once. So the rule for a log format that has to
survive a secret scanner is that framing must not be able to split a value
across records — or, from the other side, any check on this log has to
reassemble before it searches, and the obvious check does not.

The safe path is safe by accident, and now says so. `Password` reaches
`readNoEcho` through a type assertion, so if `*tty` stopped satisfying
`noEchoDevice` — the method moved, renamed, or given a narrower tag — the
assertion would just be false and every Unix would fall through to the logged
path. Nothing would fail, and the only signal would be passwords in logs
where the natural check does not find them. `tty_test.go` now carries
`var _ noEchoDevice = (*tty)(nil)`, in a file whose build tag is the one on
`sys_unix.go`, so the breakage is a compile error. Checked by renaming
`startNoEcho`: vet reports `*tty does not implement noEchoDevice`, and
ken-mba confirmed the property that actually matters by running the same
rename from illumos, android, linux and dragonfly — targets that machine
never takes — and getting the error from each, while windows and aix exit 0
because the tag excludes them, which is right.

What the guard cannot guard is its own tag, measured rather than worried
about. Narrowing `tty_test.go` to `//go:build linux` and changing nothing
else leaves vet at 0 on darwin, illumos, dragonfly and linux, and the suite
green: the guard has silently stopped covering nine of the ten platforms it
was written for and nothing anywhere says so. No guard is proposed for it —
the regress has to stop somewhere and one tag is a far smaller surface than
what it protects — but the pairing with `sys_unix.go` is hand-maintained
rather than derived, and that is now written beside it so the next person
knows which fact to keep true.

The guard is sufficient only because three separate facts hold, and it is
worth having them in one place rather than scattered across a comment, a
commit message and a peer's message. The assertion covers the *type*.
`ctrl` having exactly one concrete type on those systems — `openDecoder` is
the only assignment outside the Windows file — is what makes a claim about
the type a claim about the *value* at the branch. And a nil `ctrl` would make
the assertion false with no panic, dropping a safe platform to the logged
path silently; that is unreachable through `New`, because `canEdit` is
`ttyErr == nil && isInteractive()` at `rline.go:591` and `ctrl` is set by
`openDecoder` on exactly the path where `ttyErr` is nil, so `canEdit` implies
`ctrl` set. A `Session` built by hand in a test can have neither, but that is
the test's doing rather than something the package can reach. Take away any
one of the three and the guard stops meaning what it is read as meaning.

Here the build tag is the claim rather than a limitation, which is worth
saying after a week of treating tags as the thing that hides checks. The
assertion is only true where `sys_unix.go` is built; in an untagged file it
would fail on Windows for exactly the reason the finding exists. Matching the
tag states the claim precisely. That is windows-vm's distinction and it is
the first time in the old PLAN.md a tag has been the right answer rather than
the problem.

And the two sides were not symmetrical. Unix had a compile error if the safe
path was lost; Windows had a paragraph, and paragraphs in the old PLAN.md have
gone stale three times. The direction that would rot it is the harmless one —
someone adding `startNoEcho` to `sys_windows.go` would make Windows safe and
this entry false, with nothing to notice. So `sys_windows_test.go` carries
`TestConsoleDoesNotOfferNoEcho`, a runtime check, because Go cannot assert at
compile time that a type does *not* satisfy an interface. It is a test whose
failure means the document is wrong rather than the code, and it says so in
its own message.

What it needs is a way to stop recording for the length of a password read,
which is a change to what `sessionLog` promises rather than to the password
code, and the logger's type is already an open question in PLAN.md. Fixing one
without the other would settle the second by accident.

D54 settled both on 2026-10-30. The log is a `log/slog` handler, and
`Password` stops the records of what is read while `readHidden` runs, on
every system. A record with the message `LogPassword` says that a password
was read, and holds nothing of it. `TestPasswordStaysOutOfTheLog` drives the
`readHidden` path and fails when any byte is read into the log while the
password is typed, which is the check that reassembles, because it counts
the reads rather than searching for the text.
