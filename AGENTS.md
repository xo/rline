# rline

rline is a readline package for Go: it reads a line of text from a terminal,
with editing, history, completion and colored output. It is a pure Go port
of isocline, a line editor written in C by Daan Leijen under the MIT
license. It uses no cgo. usql is the program it exists for.

The module is `github.com/xo/rline`, and `go.mod` asks for Go 1.25.0. It
depends on `github.com/mattn/go-runewidth` and `golang.org/x/sys` (D7), and
D39 adds `github.com/xo/inputrc` for reading inputrc files. D55 adds
`github.com/xo/terminfo` for the capabilities of the terminal. D158 imports
`github.com/clipperhouse/uax29/v2` for grapheme clusters, which go-runewidth
already requires. Add no other dependency without a decision. The config
module in `config/` is a module of its own, and it also needs
`github.com/xo/transit/styles` (D101). The test module in `test/` is a
module of its own too, and it needs `github.com/chromedp/chromedp` and the
npm package `ghostty-web` (D151).

## Standing rules

These hold in every `xo` repository, for every coding agent (dbmeta D110,
and D36 here).

1. Stage changes for review. Commit and push only when the maintainer says so.
2. Load the simple-english skill before you write any text that a person
   reads: project documentation, a code comment, an error message or a
   commit message.
3. In a Go project, load the go-pedantry skill before you write or review Go
   code. A rule in this file wins where the two conflict.
4. Never put a `Claude-Session:` line, or any other claude.ai session link or ID,
   in a commit message, a pull request, an issue, a release note or a comment.

`CLAUDE.md` holds one line that imports this file, so that Claude Code and
every other agent read the same rules. Edit this file, not that one.

## Which document to read

Read [docs/PLAN.md](docs/PLAN.md) first. It holds the plan, every decision
with its status, and the questions that are open for the maintainer. A
decision marked `Proposed` is not settled. Do not decide an open question on
your own. Ask the maintainer.

| If you are | Read |
| --- | --- |
| starting any work | [docs/PLAN.md](docs/PLAN.md), then [docs/BACKLOG.md](docs/BACKLOG.md) |
| asking why something is the way it is | the decision index at the top of [docs/PLAN.md](docs/PLAN.md) |
| changing what the port does compared with the C | "Known departures" and "Bugs found in the C code" in [docs/PORT.md](docs/PORT.md) |
| writing a test, a corpus or a check | [docs/TESTING.md](docs/TESTING.md), then [docs/LESSONS.md](docs/LESSONS.md) |
| adding a file, a package or a build tag | [docs/LAYOUT.md](docs/LAYOUT.md) |
| working on Windows, a Unix system or CI | [docs/PLATFORMS.md](docs/PLATFORMS.md) |
| adding something that usql needs | [docs/USQL.md](docs/USQL.md), then D16 in [docs/PLAN.md](docs/PLAN.md) |
| testing in a real terminal emulator | [uitest/README.md](uitest/README.md) |
| setting up a machine to work here | [CONTRIBUTING.md](CONTRIBUTING.md) |

A bare decision number, such as D3, means a decision in this repository's
[docs/PLAN.md](docs/PLAN.md). A reference to a decision of another
repository names that repository, such as dbmeta D110.

## Layout

The root holds the package `rline`. Its files follow what a reader looks
for, not the C file they came from, and the header of each file names the C
files (D15):

- `rline.go`: the public API, the session log, and reading a password.
- `prompt.go`: reading one line, the redraw, hints, resize and the loop
  that hands each key to the line.
- `bind.go`: the keymaps, built from readline's defaults, the commands that
  rline runs itself, the commands that a program adds (D58), and the list of
  completions that readline shows.
- `comp.go`: completion, and the words and quoting that a completer sees.
- `menu.go`: isocline's numbered completion menu, which
  `WithCompletionMenu` binds to Tab (D51).
- `history.go`: the history list and its file. Walking and searching it are
  readline's commands, in `internal/readline`.
- `bbcode.go`: markup and the highlighting built on it.
- `term.go`: writing to a terminal, and how `TERM` decides to edit.
- `dumb.go`: drawing the line in one row that scrolls sideways, as readline
  does on a dumb terminal (D119) and with horizontal-scroll-mode (D126). It
  has no build tag.
- `decoder.go`: decoding bytes and escape sequences into keys, turning
  Windows key events into sequences, and the wait of a Windows console for
  a key. It has no build tag, so every system tests it.
- `host.go`: a terminal that the program gives with `WithTerminal`, such as
  xterm.js in a web page (D79). It has no build tag.
- `tty_*.go`: the terminal device. `tty_posix.go` is
  `unix && !aix && !wasip2` (D95).
  `tty_sysv.go` and `tty_bsd.go` hold the ioctl numbers of each family,
  and read the output speed as that family keeps it.
  `tty_sti.go` and `tty_nosti.go` split on the `TIOCSTI` ioctl.
  `tty_other.go` is the fallback that reads plain lines.
- `sys_*.go`: everything that shares one build tag.
- `lock_*.go`: the lock of the history file where `sys_*.go` does not hold
  it (D157, D159). `lock_fcntl.go` is AIX, which has no flock, and
  `lock_none.go` is js, wasip1, wasip2 and plan9, which take no lock.

The other folders:

- `key/`: the key codes, exported (D8).
- `ansi/`: colors, the palette, attributes and the color names. It is public
  and needs nothing else from rline (D23).
- `internal/text/`: the buffer a line is edited in, widths, grapheme
  clusters, the QUTF-8 codec and brace matching.
- `internal/editor/`: the line being edited, the operations on it and the
  undo stack. These are isocline's, and the corpus of the C tests them.
- `internal/readline/`: all of GNU readline's commands over one line, with
  the kill ring, the undo list, the numeric argument, the history, the
  keymaps, completion, incremental search, the prompt that reads a search or
  a command name, the commands that print, the variables of an inputrc file
  and vi's modes (D44 to D46). It is written from readline's manual and recordings of
  readline 8.3, and never from readline's C, which is under the GPL (D47).
- `internal/capture/`: records a program under a pseudo-terminal, and holds
  the sessions recorded from the C demo in `testdata/<goos>/`. On Windows
  it records the screen of a console after each step (D135).
- `internal/pin/`: the commit of isocline that every corpus of the C is
  recorded from, in `isocline.commit`, and `Check`, which a test calls
  before it records a corpus with `-update` (D160).
- `testdata/`: the corpora recorded from the C. Every system replays the
  redraws and the menus in `testdata/default/`, which are recorded on Linux.
  The help screen names other keys on macOS, so `testdata/darwin/` holds
  the help of macOS and `testdata/default/` the help of the others (D114).
  `testdata/readline-emacs.txt` and `testdata/readline-binds.txt` are
  recorded from GNU readline 8.3.
- `tools/`: the C probes (`probe-*.c`), the scripts that build them
  (`build-*.sh`), `pin.sh`, which each script that builds from `isocline/`
  sources (D160), the linter module (`tools/lint`), `lint.sh`, `lint.ps1`,
  `mutate.sh`, and `systems.txt`, the systems that the checks vet (D60).
- `_examples/`: one folder for each example program (D37). The underscore
  keeps them out of `./...`, so a command names the folder.
  - `_examples/sql/`: a small SQL prompt that uses the package. The tests
    in `rline_test.go` and `uitest` build it with
    `go build ./_examples/sql`.
  - `_examples/bash/`: a prompt that highlights bash, prints each line
    back and keeps it in the history, and runs nothing. Its tests run
    through `TestBashExampleTests` in `rline_test.go`.
  - `_examples/isocline/`: isocline's sample program, written with rline.
    `TestExampleMatchesTheC` in `internal/capture` compares its screens
    with those of the C demo on Windows (D135).
  - `_examples/transit/`: a prompt that highlights and completes code with
    transit. It is a module of its own, so that rline gets no new dependency
    (D7). Its `go.mod` requires a published transit, and replaces rline
    with this checkout, so that the example always builds against the code
    beside it. The maintainer chose to keep the replace on 2026-10-30. D38
    removed it for v0.1.0 only. Run `go test ./...` inside it.
- `config/`: the module `github.com/xo/rline/config`, with a `go.mod` of
  its own (D101). It reads the `history` and `editor` stanzas of
  `config.yaml`, which usql and hail share, and turns them into options of
  rline. Its `go.mod` replaces rline with `../` while it is developed, and
  it is tagged `config/vX.Y.Z`. "The config module" in
  [docs/LAYOUT.md](docs/LAYOUT.md) gives the steps of a release.
- `test/`: the module `github.com/xo/rline/test`, with a `go.mod` of its
  own (D151). Its tests run a Session on ghostty-web, a terminal in a web
  page with the API of xterm.js, in headless Chrome driven by chromedp.
  `package.json` and `package-lock.json` pin ghostty-web, and git ignores
  `node_modules`. Its `go.mod` replaces rline with `../`. It does not run
  in CI.
- `uitest/`: drives real terminal emulators. It does not run in CI.
- `contrib/`: installers for what `uitest` drives, and the script that makes
  the demonstration GIF.
- `isocline/`: the C source. It is a separate git repository, and git
  ignores it here. Never write inside it. It is a git clone at the commit in
  `internal/pin/isocline.commit`, and not a copy without `.git` (D160).
- `docs/`: every document except the four in the root.

## Commands

Run these from the repository root. CI runs all of them on Linux and Windows
(D20), and on macOS when a person starts the workflow `macos` (D166).

```sh
gofmt -l .                  # must print nothing
go build ./...
go vet ./... ./_examples/sql ./_examples/bash ./_examples/isocline
go test ./...
go test -race . ./key       # on Windows this needs a C compiler
tools/lint.sh               # on Windows: pwsh -File tools/lint.ps1
```

`./...` leaves out the config module, which has a `go.mod` of its own. Run
`go vet ./...` and `go test ./...` inside `config/` too. `tools/lint.sh`
lints it.

`./...` also leaves out the test module in `test/` (D151). Its tests need
Chrome or Chromium, and npm to install ghostty-web. Run them after a change
to what rline draws or to how it reads keys:

```sh
cd test && npm ci && go vet ./... && go test ./...
```

A test that finds no Chrome skips, and says what went unchecked.
`RLINE_CHROME` names a Chrome that is not on the path. If
`RLINE_REQUIRE_CHROME` is 1, a missing Chrome fails the tests and does not
skip them. CI sets it in the job linux-amd64, which is the one job that runs
the module (D154). `tools/lint.sh` lints the module.

`tools/lint.sh` builds the pinned golangci-lint from `tools/lint` and runs
it for linux, darwin and windows, with the settings in `.golangci.yml`. It
then runs actionlint v1.7.12 over the workflows in `.github/workflows`,
with the settings in `.github/actionlint.yaml`.

The pattern `./...` leaves out a folder whose name starts with an
underscore. So `go vet` and both lint scripts name `_examples/sql`,
`_examples/bash` and `_examples/isocline`, which are in this module (D37).

`go vet` also runs for each GOOS/GOARCH pair in `tools/systems.txt`,
because a file tagged for another system is invisible to a build on this
one. The list holds one pair for each build tag (D60), and
`TestEveryFileBuildsSomewhere` makes sure that every file compiles in one of
them. The loop is in `.github/workflows/checks.yml`. Run it after any change
that touches more than one file, and always after a rename (D31):

```sh
(for pair in $(grep -v '^#' tools/systems.txt); do GOOS=${pair%/*} GOARCH=${pair#*/} go vet ./... ./_examples/sql ./_examples/bash ./_examples/isocline || exit 1; done)
```

The loop stops at the first system that fails, and exits with status 1. The
parentheses run it in a subshell, so that `exit 1` does not close your shell.

A corpus is regenerated from its C probe with `go test -update` in its
package. That needs a C compiler and `isocline/` at the pinned commit.
`go test ./internal/capture -update` records the sessions, on Linux or
macOS only. Each build script writes the commit it built from beside the
program, and `-update` refuses a program that was built from another commit,
or from a commit that nothing recorded (D160).

The readline corpora come from `tools/probe-readline.c`, which links the GNU
readline 8.3 of the system. Record them on Linux, with readline's headers
installed:

```sh
tools/build-probe-readline.sh
go test ./internal/readline -args -update
```

The probe runs each case in a process of its own, with no inputrc, and
records what each key does to the line, the cursor and the mark. A new
behaviour of readline gets a case in the probe first, and the Go code is
written to match the recording.

How long readline waits for the rest of a key sequence comes from
`tools/probe-waits.c`, which reads one line with readline from a
pseudo-terminal. The test types the keys of each case with pauses between
them, in real time, and records the line in `testdata/readline-waits.txt`.
Record it on Linux:

```sh
tools/build-probe-waits.sh
go test . -run TestWaitsMatchReadline -update
```

`tools/mutate.sh <file> <find> <replace> [test pattern]` breaks the code on
purpose and says whether a test caught it. It tells "caught", "NOT CAUGHT"
and "DID NOT COMPILE" apart. It runs the tests of the module that holds the
file, so a file in `config/` is tested by the tests of `config/`.
`MUTATE_MODULE=test` runs the tests of `test/` instead, against the broken
rline.

## Go conventions the code follows

Errors:

- A sentinel error is a constant of type `Error`, a string type. Its text is
  its name without `Err`, split into words: `ErrClosed` reads "closed".
  Context goes in the wrapping where the error is returned (D17).
  `TestErrorsAreConstants` holds this.
- An error is wrapped with `%w` and a phrase that says what was being done:
  `fmt.Errorf("switching the terminal to raw mode: %w", err)`. A caller
  compares with `errors.Is`, never with `==`.
- A deferred close of a file opened for reading is not checked. A close of a
  file opened for writing is checked (D29).

The API:

- `New` takes options. Each option is `With` and the name of what it sets.
  A switch is named for what it turns on, and its zero value is off (D26).
  The parameter of an option has the name of the field it sets (D27).
- The public API is shaped for Go and is not a translation of the C
  (D11, D14).

The code:

- The header comment of a file says what it holds, and which isocline file
  it was ported from: "Ported from isocline/src/completions.c".
- The port of isocline is done, and nothing more is ported from it (D68).
  rline does not keep a behavior of the C because the C has it, and readline
  is the reference for what rline does. A departure from a corpus of the C
  says so in the test that replays the corpus, carries a comment where the
  code makes it, and is listed in [docs/PORT.md](docs/PORT.md).
- bash 5.3 on Linux amd64 is the primary oracle, and rline behaves the same
  on every Unix system (D113). When bash on macOS or a BSD does something
  else, rline still does what bash does on Linux. D113 does not settle
  Windows.
- A receiver is one or two letters from its type name, the same on every
  method. Use two letters when one letter is already the receiver of another
  type in the package: `term` takes `t`, so `tty` takes `ty`.
- A file is named for the axis it splits on, not for one system. Logic that
  is specific to a system and makes no system call has no build tag, so that
  every system compiles and tests it. [docs/LAYOUT.md](docs/LAYOUT.md) gives
  the four patterns in order of preference.

Tests:

- Tests are in the package they test, not in a `_test` package, except in
  `key`.
- A corpus is never edited by hand. Each one has a probe in `tools/` that
  made it, and `-update` makes it again.
- A missing corpus or recorded session is a failure, never a skip. When a
  test does skip, its message says what went unchecked.
- An expected value comes from the C, from a specification or from the
  intent. It never comes from running the code and copying what came out.
- Before you trust a new test or corpus, break the code it covers with
  `tools/mutate.sh`, once for each thing it is meant to hold, and make sure
  that each break fails it.
- Read the exit status of a command, not the tail of its output. A pipe
  reports the status of its last command. [docs/LESSONS.md](docs/LESSONS.md)
  records each time this went wrong.

## The documents

Only `README.md`, `AGENTS.md`, `CLAUDE.md` and `CONTRIBUTING.md` are in the
root. Every other document goes in `docs/`, and
`TestTheRootHoldsFourDocuments` holds that.

A decision is append only. A new one takes the next number, a heading such
as "### Dn. Title. Proposed." at the end of the decisions in
[docs/PLAN.md](docs/PLAN.md), and a row in the index at the top. When it
changes an earlier decision, its heading says "Amends" and the number of the
earlier one, and the heading of the earlier one says "Amended by" and the
number of the new one. `TestTheDecisionIndexIsComplete` and `TestAnAmendmentPointsBothWays`
hold both rules. Write `Decided` only when the maintainer decided.

When you finish an item from [docs/BACKLOG.md](docs/BACKLOG.md), delete it
there. When you find work that you do not do, add it there and say where it
came from.
