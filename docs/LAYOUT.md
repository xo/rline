# Where code goes

This document holds the rules that decide which file and which package new
code goes in, the list of what is where, and the names of the terminal
types.

The decisions behind these rules are D15, D23 and D30 in
[PLAN.md](PLAN.md). The sections came from the old `PLAN.md` in the root,
unchanged, when the documents moved to `docs/` (D36).

## How files are organized

The rule is Gemini's, written for this project after it reviewed the layout.
It decides where new code goes without anyone having to ask.

A type does not have to live in one file. The Go standard library splits one
type across files by what the methods do: `os` splits `File` across
`file.go`, `stat.go` and `dir.go`. Group by behavior.

A file past five hundred to a thousand lines is a reason to look, not a limit
to obey. `bbcode.go` is long and stays whole, because the attribute that
carries a color, the markup that names it and the highlighter that applies it
are one subject. A split there would cut between an attribute and the markup
for it. A file that long which covers three subjects is a different matter and
splits by behavior.

A color itself is not part of that subject, which is why it is not in that
file. What a color is, and how one is reduced to what a terminal can actually
show, is answerable without knowing anything about markup, a line, or a
terminal session, so it is the `ansi` package and a caller can use it alone.

Two constants, two axes, and files named for neither. The per-system termios
files looked like four copies of the same idea, and the note against them
said linux and solaris were identical so consolidate. Measuring first showed
why they were identical: the ioctl pair splits System V against BSD, and the
escape timeout splits macOS against everything else, so any file named for a
system has to duplicate one axis or the other. linux and solaris agreed on
both by coincidence of this particular pair, and reading that coincidence as
the structure would have produced a file that was right by accident.

The rule the project already had said it: name a file for the axis it splits
on rather than for one system on it. So `tty_sysv.go` is `linux ||
solaris` and `tty_bsd.go` is the five BSDs including darwin, each holding
the two ioctls and nothing else.

The timeout went the other way entirely, under the rule that comes first in
this document: logic specific to one system that makes no system call stays
untagged, so every system compiles it and every system's tests run over it.
It is a heuristic about how terminal emulators send alt with a key, not a
kernel fact. It is one untagged function now, with `runtime.GOOS == "darwin"`
inside — a constant, so the branch is resolved at build time — and the test
names both figures, which means every run checks the macOS one. Before this
the 200ms sat where only a Mac ever compiled it.

That removed a duplication nobody had noticed: the constructor, then `newTTY`
and now `newDecoder`, set the timeout from an untagged constant and the
Unix opener overwrote it one line later with the
per-system copy. Both were 100ms everywhere but macOS, so changing one and
not the other would have split the behaviour of a real terminal from the
behaviour of the test harness, silently.

The note's other suggestion, one `unix && !aix` file with a function or an
`init()` choosing the ioctls, does not compile. `unix.TCGETS` does not exist
in the darwin build of `golang.org/x/sys/unix` and `unix.TIOCGETA` does not
exist in the linux build, so a file naming both fails everywhere. The only
way to write it is raw hex, which trades the upstream definitions for a magic
number. Gemini and DeepSeek reached that independently and agreed on the
split; they differed on the timeout, where this document already had an
answer.

A name earns its place by saying something the place it is used does not.
`terminatingSignals` was a package-level slice of seven signals with one
reader, and `signal.Notify(d.stopCh, terminatingSignals...)` said exactly
what `signal.Notify(d.stopCh, unix.SIGTERM, ...)` says, so the name bought an
indirection and some mutable package state and nothing else. It is inline
now, with the paragraph explaining why those seven and not SIGSEGV.

Checked for others with go/ast rather than by eye, and there are none. The
seventeen composite literals with one reader are all data — the 172 colour
names, the recorded test cases — where the name is how
a reader finds a hundred lines of values. The twelve tiny functions with one
caller are almost all predicates, where `isHexDigit(c)` plainly says more
than the three comparisons it stands for, and several are named after the C
functions they were ported from, so inlining would cut the thread back to
the original. The test is not how many times a name is used.

A method lives with the behavior it serves, which is usually but not always
the file that declares its type. The two rules pull against each other and
the order matters: group by behavior first, and a type whose methods all do
one thing then ends up in one file without anyone arranging it.

Checked with go/ast rather than by eye, because a regex missed cases both
ways. What is left after the check is all deliberate. `env` is the session,
and its methods are in the file for the subject they serve: completion in
`comp.go`, the history file in `history.go`, the keymaps and the list of
completions in `bind.go`. Moving them to `prompt.go` because that is where
the struct is declared would empty the files they were split out to fill.
`capture.Transcript.Encode`
sits in `transcript.go` with `Escape` and `writeBlock`, which are the only
things it uses. And `tty` and `fileSizer` are each declared once per
platform under mutually exclusive build tags, so the methods beside each
declaration are already at home; a tool that keys on the type name alone
reports those as strays and is wrong.

Two were genuinely astray and moved. `showSearchMatch` was in `history.go`
and writes markup into the area below the line, which is drawing rather than
history. `fieldReader` walks the fields of a recorded line and is used by two
test files, so it belonged in `common_test.go` with the other shared
helpers rather than in whichever one happened to declare it.

Platform-specific code follows four patterns, in this order of preference.

Logic that is specific to one system but makes no system call stays untagged.
It then compiles and runs its tests everywhere, so it cannot rot on the one
machine nobody builds on. Turning Windows key events into escape sequences is
written this way, and it sits inside `decoder.go`, which carries no build tag
either, so every system compiles it and every system runs its tests.

Code that orchestrates a platform-specific step stays untagged and calls a
small interface. The tagged files implement the interface. The wait of a
Windows console for a key is written this way: `waitConsoleKey` in
`decoder.go` reads a `consoleInput`, which the tty of `sys_windows.go`
gives, and a test gives a fake one. `Password` does
this: the reading, the clearing and the echo back are one untagged function,
and only turning the echo off is per system.

Code shared by a group of systems takes the broad tag for that group.
`tty_posix.go` is `unix && !aix && !wasip2`, and holds everything the Unix
systems do the same way. TinyGo builds WASI preview 2 as linux with the tag
`wasip2`, which has no system calls (D95).

Values that differ per system take a narrow tag, and the file is named for
what it covers. `tty_sysv.go` and `tty_bsd.go` hold two ioctl numbers
each, and read the output speed of the terminal as their family keeps it.
A system nobody mapped gets no constants and falls to the stub in
`tty_other.go`, which reads plain lines and says the terminal is
unsupported.

Name a file for the axis it splits on rather than for one system on it.
`tty_sti.go` and `tty_nosti.go` split on whether the system has the
`TIOCSTI` ioctl, which is what actually differs: OpenBSD removed it and
Solaris does not offer it, while five other systems have it.

Gemini recommends a fuzz test in a file of its own, because the corpus and
the helpers crowd out the unit tests. This project puts them together anyway,
in `decoder_test.go`, because the maintainer asked for fewer files and the
fuzz test here is one function over a corpus that lives in `testdata`.

## Where things live

The module holds three public packages: `rline`, `key` and `ansi` (D8,
D23). It also holds five internal packages, `internal/text`,
`internal/editor`, `internal/readline`, `internal/capture` and
`internal/pin`, and the program `uitest`, which drives real terminals and
does not run in CI.
`config/`, `test/`, `_examples/transit` and `tools/lint` each hold a module
of their own, with a `go.mod` of their own.

`key` holds the key codes that rline reads from a terminal, so that a
program that binds keys or reads them can name them. It needs nothing else
from rline.

`ansi` holds what a terminal understands. `ansi.go` has colors, the palette,
and the reduction that finds the nearest color a terminal can show; `attr.go`
has the attribute that carries a color and reads one out of an SGR escape
sequence; `attrbuf.go` has a run of attributes, one per byte; `names.go` has
the 172 color names and reads a color out of written text. It depends on
nothing outside the standard library, and a caller can use it on its own.

`internal/text` is the bytes below everything: the buffer a line is edited in,
the widths, the grapheme clusters, the word and line boundaries, the rows and
columns, the QUTF-8 codec, and in `brace.go` the matching of one bracket to
its partner, which both the editor and the highlighter ask for. Outside the
standard library it calls only go-runewidth for the widths (D7) and uax29 for
the grapheme clusters (D158).

`internal/editor` is a line being edited and the operations that change it,
with the undo stack behind them. It depends on `internal/text` and on `ansi`
and on nothing else.

The buffer is in `internal/text` rather than in `internal/editor`, which is
where the refactor list asked for it, and the reason is what the five callers
in `rline` use it for. Only the editor edits with it. `term.go` buffers escape
sequences in one, `bbcode.go` renders markup into two, `comp.go` applies a
completion, `history.go` assembles an entry, and `prompt.go` holds the area
below the line. Putting it in the editor
would make the terminal writer and the highlighter import the editor to reach
a byte buffer, which is the cycle that sent `brace.go` down to the same place.

Both are `internal` on purpose. Moving the editor out of `rline` exports 42 of
its members, fourteen of them fields that the redraw path, history search and
completion write to directly. Under `internal` that is a layout; under
`rline/editor` it would be a public API frozen by the first tagged release,
for a library whose whole selling point is being a drop-in replacement. Gemini
and DeepSeek were asked separately and both said the same thing unprompted:
that a type which must export 42 members is a struct that has been moved
rather than a boundary that has been drawn, and that `internal` is where it
belongs until the fields become methods. If that refactor ever happens and the
count falls under about fifteen, the package can be promoted without moving a
line.

`internal/readline` holds GNU readline's commands over one line: the kill
ring, the undo list, the numeric argument, the history, the keymaps,
completion, incremental search and vi's modes. It is written from readline's
manual and from recordings of readline 8.3, never from readline's C (D47).

`internal/capture` records a program under a pseudo-terminal, and holds the
sessions recorded from the C demo in `testdata/<goos>/`. On Windows it
records the screen of a console after each step instead (D135):
`record_windows.go` holds the recorder, and `record_nowindows.go` the stub
of every other system. `screen.go`, the format of a recording of screens,
`keys.go`, the key events that the bytes of a step become, and
`terminal.go`, a model of a terminal that reads the bytes of a recording as
a screen, have no build tag, so every system tests them.

`internal/pin` holds the commit of isocline that every corpus of the C is
recorded from (D160). The hash is in `isocline.commit`, which the package
embeds and `tools/pin.sh` reads, so that the Go code and the scripts share
one copy. Only tests import the package. A test calls `pin.Check` on a
program built from `isocline/` before it records a corpus with it.

`rline` is everything else. The layout follows what a reader is looking for
rather than what the C file it came from was called, so several C files land
in one Go file and the header of each says which.

  rline.go       the public interface, the session log, and reading a
                 password with no echo
  prompt.go      reading one line: drawing, the hint, resize, the loop, help
  bind.go        the keymaps, rline's own commands, a program's commands,
                 the list of completions
  comp.go        completions and completers
  menu.go        isocline's numbered completion menu (D51)
  history.go     the history list and its file. readline's commands in
                 internal/readline walk and search it
  bbcode.go      markup and the highlighting built on it
  term.go        writing to a terminal, and how TERM decides to edit
  dumb.go        drawing the line in one row that scrolls sideways, as
                 readline does on a dumb terminal (D119) and with
                 horizontal-scroll-mode (D126)
  decoder.go     reading keys, decoding escape sequences into them,
                 turning Windows key events into sequences, and the wait of
                 a Windows console for a key: the Windows parts carry no
                 build tag on purpose, so they are compiled and tested on
                 every system rather than only on Windows
  host.go        a terminal that the program gives with WithTerminal, such
                 as xterm.js in a web page (D79). It has no build tag

Per system, one file each where the tags allow it. `sys_darwin.go`,
`sys_nondarwin.go`, `sys_unix.go` and `sys_windows.go` each hold everything
that shares their tag. `sys_darwin.go` and `sys_nondarwin.go` hold only
the key names of the help screen and the name of its recording.
`sys_nowindows.go` is `!windows`, and holds the empty half of `outputMode`,
which turns on escape sequences for a Windows console. The wrap
mark is the same on every system and is in `prompt.go` (D114). Other files keep their own tags. `tty_posix.go` is
`unix && !aix && !wasip2`, the same tag as `sys_unix.go`, and holds the
terminal device. `tty_sysv.go` is `(linux && !wasip2) || solaris`, and
`tty_bsd.go` is the five BSDs including darwin. `tty_sti.go` holds the
systems that have the `TIOCSTI` ioctl, and `tty_nosti.go` is
`openbsd || solaris`, where rline has no such ioctl. `tty_other.go` and
`termsize_other.go` are both `(!unix || aix || wasip2) && !windows`, which is
the fallback.

The lock of the history file splits on the call that takes it (D159).
`sys_unix.go` takes it with `flock`, and `sys_windows.go` with `LockFileEx`.
`lock_fcntl.go` is `aix`, which has no `flock`, and takes it with `fcntl`.
`lock_none.go` is `(!unix || wasip2) && !windows`, and takes none.
Each of them gives `lockFile`. On Unix and AIX, `lockFile` calls
`lockInTurn` in `history.go`, which waits for the lock on a goroutine of
its own, with no build tag, so that every system tests it (D161).
`sys_windows.go` also sets the access control list of a private history
file, and `sys_nowindows.go` holds the half of it that does nothing. The
choice of the list, and its text in SDDL, are in `history.go`, with no build
tag, so that every system tests them.

Test files follow the source files rather than the old one-to-one pairing,
with one exception: `driven_test.go` holds the keystroke harness and the tests
built on it, because those are one thing and neither half is useful alone.

## The config module

`config/` holds the module `github.com/xo/rline/config` (D101). It reads
the `history` and `editor` stanzas of `config.yaml`, as usql and hail both
read them, and turns them into the options of rline. It has a `go.mod` of
its own, because it needs `github.com/xo/transit/styles`, and the module of
rline takes no new dependency (D7).

- `config.go` holds the stanzas, `Program`, `Options` and the warnings.
- `history.go` turns the history stanza into options, with the meanings of
  the history variables of bash.
- `style.go` turns the editor stanza into options, and a style of transit
  into the styles of rline.

`./...` from the root leaves the module out. Run its checks inside it:

```sh
cd config
go vet ./...
go test ./...
```

While the module is developed, its `go.mod` requires rline and replaces it
with `../`, so that it builds against the code beside it. A release has no
replace directive (D38). Release the two modules in this order:

1. Tag the release of rline that has what the config module uses, such as
   `v0.16.0`, and push the tag. The module also requires a tagged release
   of `github.com/xo/hail/pattern`, such as `v0.1.0`. config/v0.1.0 was
   the first release, on 2026-12-03.
2. In `config/go.mod`, require that version of rline, and remove the line
   `replace github.com/xo/rline => ../`. Run `go mod tidy` in `config/`.
3. Run the checks in `config/`, and commit the change.
4. Tag that commit `config/v0.1.0`, and push the tag. The tag of a module
   in a folder starts with the name of the folder.
5. If the work after the tag needs the rline beside it, put the replace
   directive back in `config/go.mod`.

## Publishing a release

`.github/workflows/release.yml` publishes a GitHub release when a tag `v*` or
`config/v*` is pushed. The message of the tag is the notes of the release.

1. Make sure that the commit to tag passed CI. The workflow must be in that
   commit.
2. Write the notes to a file, such as `notes.md`, outside the repository.
3. Make an annotated tag. Without `--cleanup=whitespace`, git removes each
   line that starts with `#`, and so the headings of the notes.

   ```sh
   git tag -a --cleanup=whitespace -F notes.md v0.19.1
   ```

4. Push the tag, and read the result of the workflow.

If a tag has no release, start the workflow on the Actions page and give it
the name of the tag. The workflow refuses a tag that is not annotated, and a
tag whose message is only its name.

## The test module

`test/` holds the module `github.com/xo/rline/test` (D151). Its tests run a
Session with `WithTerminal` on ghostty-web, a terminal in a web page with
the API of xterm.js, in headless Chrome driven by chromedp. It has a
`go.mod` of its own, so that the module of rline takes no dependency from
it (D7).

- `doc.go` holds the comment of the package, and nothing else.
- `page_test.go` holds the harness: the server, Chrome, the page as a
  Terminal of rline, and the screen read from the terminal.
- `ghostty_test.go` holds the tests.
- `testdata/index.html` is the page.
- `package.json` and `package-lock.json` pin the npm package ghostty-web.
  `npm ci` installs it into `node_modules`, which git ignores.

`./...` from the root leaves the module out. Run its checks inside it:

```sh
cd test
npm ci
go vet ./...
go test ./...
```

Its `go.mod` requires rline and replaces it with `../`, so that it tests the
code beside it. Nothing imports the module, and it has no release.

## The terminal types are named for what they are

Three types shared the terminal between them and only one was named for what
it does. `ttyDevice` held the file descriptor, the saved and raw termios pair
and the signal watchers, which is what a tty is. `tty` held two pushback
buffers and sixteen escape-decoding methods, plus five that forward to the
device — and it runs with no device at all, which every test that feeds it an
`idleReader` proves. `term` is the output half and was already right.

So the device is `tty`, the decoder is `keyDecoder`, and the constructors
follow: `openTTYDevice` is `openTTY`, the old `openTTY` is `openDecoder`, and
`newTTY` is `newDecoder`. The field on `env` that paired with `term *term` is
`keys *keyDecoder`. Files follow the types: `tty.go` is `decoder.go` and the
`ttydev_*.go` family is `tty_*.go`, which crosses — the old `tty_test.go`
tested the decoder and is `decoder_test.go`, while `ttydev_test.go` takes the
name `tty_test.go`. Tests named for the wrong half were renamed with them,
including three whose names had become inverted: `TestOpenTTYDeviceRejectsAPipe`
called `openTTY` and `TestOpenTTYRejectsAPipe` called `openDecoder`.

`gopls rename` did the work for the systems it can see, which on Linux is
every file except the Windows pair, `tty_other*.go` and `tty_nosti.go`. Those
were patched by hand in an order that word boundaries make safe: `openTTY`
before `openTTYDevice`, since `\b` does not match inside the longer name, and
`*tty` before `ttyDevice`, since renaming the device first would have created
`*tty` occurrences that must not move. Fifteen `GOOS/GOARCH` pairs vet clean,
including plan9, js and aix, which is the check that covers what gopls could
not see.

The one thing the rename must not break is that `TestEscInitialFigures` stays
untagged. It was in `tty_test.go`, which is now `decoder_test.go`; the file
that inherits the name `tty_test.go` is tagged `unix && !aix`. Checked rather
than assumed: the test is still in the windows test binary.

### The interface keeps a method the decoder never calls

`terminalDevice` is `terminalController`, and narrowing it to match its name
was tried and reverted. Inside `decoder.go` the interface is used only to
control — `ctrl` appears ten times and all ten are in the five forwarding
methods, while reads go through `src` — so the embedded `byteReader` looks
like a dependency nothing uses. It is not. `readNoEcho` in `rline.go` reads a
password through `ctrl` on purpose, because `WithLogger` wraps `src` in a
`logReader` that records every byte and the terminal underneath is never
wrapped. Reading the password through `src` would write it into the session
log.

Two models were asked and both endorsed the narrowing, because the fact they
were given — that the interface is only ever used for control — was measured
in one file and stated as though it held for the package. It holds for
`decoder.go` and is false for `rline.go`. The compiler caught it, which is
luck: had the password path used the decoder's own `readByte`, the narrowing
would have compiled and quietly started logging passwords.
