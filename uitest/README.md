# uitest

Tests that open a real terminal emulator, type into it like a person, and
record both what was sent and what was drawn.

These do not run in CI. They need a desktop, they are slow, and several of
them need software that is not on every machine. They are run by a person,
with one command, and they leave artifacts a person can look at.

    go run ./uitest -list
    go run ./uitest -terminal kitty -session basic
    go run ./uitest                       # every terminal found on this machine
    go run ./uitest -update               # bless the current output

    go run ./uitest -video                # record the run to out/session.mp4
    go run ./uitest -vnc                  # watch it live on 127.0.0.1:5900
    go run ./uitest -visible              # run on your own desktop instead

## Where the keys go, which is the important part

On Linux the tests run on a **private compositor**: a headless sway with no
graphics card, its own runtime directory and a fixed 1920x1080 output, started
when the run begins and thrown away when it ends.

That is a safety property rather than a tidiness one. A synthesised keystroke
goes to a compositor, not to a window. `wtype` types wherever the keyboard
focus is at the instant it runs, and checking focus first does not help,
because the check and the keystroke are not the same moment. Early versions of
this harness did check, and twice typed test input into the maintainer's own
windows anyway — once into a chat message, mid-sentence — because a terminal
window closed between the check and the type and focus moved on.

A private compositor removes the question instead of guarding it. Nothing
reaches the desktop, because the desktop is a different compositor.

It also made the runs reproducible, which they had not been. On a tiling
desktop a terminal opens at the size it asked for and is then resized to fit
the layout; measured here, foot asked for 80x24, got it, and was tiled to
47x174 a second later. Every resize is a redraw, so three runs of one session
produced 86, 66 and 42 lines of log. On the private compositor they are equal.

`-visible` runs on the real desktop instead, and says so loudly. It exists
because watching a run is sometimes what you want, and because macOS and
Windows have no equivalent isolation yet — there the harness shares the
desktop and falls back to the focus check, which is weaker, and the person
running it should leave the machine alone while it does.

## Watching a run

The sessions are a few seconds each and nothing is displayed, so there are
three ways to see what happened.

**Per-step screenshots**, always written, in `out/<terminal>/<session>/`. One
picture after every keystroke, numbered and named, so `03-ctrl-a.png` is what
the screen looked like after ctrl+a. This is usually what you want: a cursor
that lands in the wrong column for one step and is corrected by the next
leaves no trace in the final frame.

**A video**, with `-video`, needing `wf-recorder`. The whole run as one file,
which is where flicker and a redraw that repaints in two stages show up.

**Live**, with `-vnc`, needing `wayvnc`. The harness waits ten seconds after
starting it so there is time to connect a VNC client to 127.0.0.1:5900.

## Why this exists

`internal/capture` drives a pseudo-terminal and compares bytes. A
pseudo-terminal is not a terminal emulator: nothing renders the escape
sequences. The corpus records that the port emitted `\e[2K\e[1G` and that the
bytes match, and it cannot say what a person would have seen — where the
cursor ended up, whether a line wrapped, what the prompt looked like after a
repaint, whether a redraw left something behind.

It also cannot test the other direction. The corpus sends bytes that stand in
for keys. A real terminal turns a keystroke into those bytes itself, and which
bytes it chooses is the terminal's decision, not ours. Shift-Enter, Ctrl-Left
and Alt-Backspace do not exist in ASCII, and every emulator encodes them
differently. Typing into a real one is the only way to find out what the port
actually receives.

## Shape

Three things are recorded per run.

**The byte log**, which is uniform across every terminal and needs nothing
from the emulator. `rline.WithLogger` already records every byte read from
the keyboard, every byte written to the terminal, and each finished line, so
the program under test records itself. The log is a `log/slog` handler
(D54), and the SQL example's `byteLog` writes it one record to a line. This is the part that can be compared
mechanically, and it is where a key-encoding difference shows up.

**A screenshot**, which is the only thing that can show what was drawn. Per
platform, never compared across machines.

**A text grid**, where the terminal can be asked for one. `wezterm cli
get-text --escapes` and `kitty @ get-text` return the screen as cells. Most
terminals cannot do this, so it is a bonus rather than the mechanism.

The keys go in at the OS level rather than into the pseudo-terminal, because
the emulator's own encoding is the thing being tested. Writing to the pty
would bypass exactly what we came to measure.

## The matrix

Distinct engines rather than brands. Several of the popular terminals share
an engine and testing both adds nothing.

The matrix is the one that D60 chose.

| Platform | Terminals |
| --- | --- |
| Linux, X11 and Wayland | wezterm, ghostty, kitty, gnome-terminal (VTE), tmux |
| macOS | wezterm, ghostty, iTerm2, Terminal.app, tmux |
| Windows | conhost and Windows Terminal, each with cmd.exe and PowerShell, and wezterm with cmd.exe |

`tmux` is in the matrix as a layer rather than a terminal: it sits between
the emulator and the program, rewrites `TERM`, and intercepts keys. The
harness runs it inside wezterm, on a tmux server of its own with no
configuration.

foot is outside the matrix. It runs only when `-terminal foot` names it,
because `contrib/make-demo-gif.sh` records the README GIF in it. The VS Code
terminal is in the matrix of D60, and the harness cannot open it. Its
terminal is xterm.js. The module in `test/` drives ghostty-web, which has
the API of xterm.js, in headless Chrome (D151). It covers how a terminal in
a web page encodes the keys and draws what rline writes, with the parser of
Ghostty. It does not cover the parser of xterm.js, VS Code itself, or the
pixels that a person sees.

`gnome-terminal-latin1` is also outside the matrix, and runs only when it is
named. It is VTE with its profile set to ISO-8859-1, so that it sends é as
the one byte E9. The setting is in a key file in the home directory of the
run, and the run never reads or writes the person's dconf. The sessions
`latin1-rline` and `latin1-bash` run only in it, and it runs only these
two, unless `-session` names another. A terminal that a session names
runs only the sessions that name it in this way.

## Sessions that check a decision against bash

The sessions in `checks.go` check a decision of `docs/PLAN.md` in a real
terminal. Most of them come in pairs with the same keys. The session that
ends in `-rline` types into `_examples/bash` with `-bash-layout`. The
session that ends in `-bash` types into GNU bash, started with no startup
files of the person's and with the same prompt. `script(1)` runs bash and
writes what bash draws to the log, so the log tells the harness when bash is
ready and when it stops drawing. Hold each picture of one session against
the picture of the same step in the other.

A session can give the program a locale, an inputrc file and the size that
the terminal opens at. The harness writes an inputrc file for every run and
sets `INPUTRC` to it, so that bash and the bash example never read
`/etc/inputrc`. Every one of these sessions is `Watch`, and no log of them is
blessed. A person looks at the pictures.

```sh
go run ./uitest -terminal kitty -session tall-text-rline
go run ./uitest -terminal kitty -session tall-text-bash
go run ./uitest -terminal gnome-terminal-latin1
```

### The Windows row is about hosts, not shells

`cmd.exe`, `pwsh` and `powershell` are shells. The terminal is `conhost.exe`
or Windows Terminal, depending on how the shell was launched. A readline
library owns raw mode and reads the console handle itself, so the shell that
started it does not change key encoding or rendering. What changes is the
host, and conhost and Windows Terminal differ in ways that matter: VT input,
truecolor, synchronized output.

The shells are worth a small cross-product only because they set the initial
console modes that the library then finds.

### Running on Windows

Windows has no `/bin/sh`. So on Windows each terminal starts cmd.exe or
PowerShell, and that shell sets the title of the window, goes to the home
of the run, sets the environment of the program and runs it. Windows
Terminal starts the program from a process of its own, and not from
`wt.exe`, so the environment of the harness does not reach the program
there.

A Windows host with no Go takes the programs with `-programs`, which names
a folder with `rline-demo.exe` and `rline-bash.exe` in it. Build them, and
uitest itself, on Linux:

```sh
GOOS=windows GOARCH=amd64 go build -o .build/uitest/uitest.exe ./uitest
GOOS=windows GOARCH=amd64 go build -o .build/uitest/rline-demo.exe ./_examples/sql
GOOS=windows GOARCH=amd64 go build -o .build/uitest/rline-bash.exe ./_examples/bash
```

uitest must run on the desktop of the user who is logged on. An SSH
session runs in session 0, which has no desktop, so a window that it opens
cannot be seen, typed into or photographed. A scheduled task that runs only
when the user is logged on runs in the session of that user.
`run-task.ps1` is the script for such a task:

1. Copy `uitest.exe`, `rline-demo.exe`, `rline-bash.exe` and `run-task.ps1`
   to one folder, such as `C:\rline-uitest`.
2. Write the arguments of uitest, one to a line, to `uitest.args` in that
   folder. Give `-programs` and the folder.
3. Register a scheduled task for the user. It must run only when the user
   is logged on, with the rights of the user, and with no trigger. Its
   action is the command below, which is the one that ran on hail-win11.
   The path of pwsh there is where the package from the Microsoft Store
   keeps it. conhost.exe makes the console of the script a window of
   conhost, which `-WindowStyle Hidden` hides. A console that Windows
   Terminal hosts stays on the screen.

   ```
   C:\Windows\System32\conhost.exe C:\Users\user\AppData\Local\Microsoft\WindowsApps\pwsh.exe -NoProfile -NonInteractive -WindowStyle Hidden -File C:\rline-uitest\run-task.ps1
   ```
4. Start the task with `schtasks /run`. Nobody must use the desktop while
   it runs. A run of every session in the five terminals took about 70
   minutes on hail-win11 on 2026-12-06.
5. When `uitest.status` appears in the folder, it holds the exit status,
   and `uitest.out` holds what uitest printed. The logs and the pictures
   are in `uitest\out` in the folder, and a log blessed with `-update` is in
   `uitest\testdata`.

cmd.exe gets a word of the command line in double quotes when it holds a
space or a character that cmd.exe reads, such as `&`. uitest refuses a
word that holds a double quote or a `%`.

The terminals are found by the title of their window, which holds
`rline-uitest`. conhost.exe is started by PowerShell's `Start-Process`,
because conhost.exe runs as a pseudo console, with no window, when its
standard handles are a file. After each session the harness asks each
window with that title to close.

GNU bash runs under `script(1)`, and Windows has none. So uitest skips each
session of GNU bash there and says so. The session of rline in each pair
still runs.

The names of the terminals on Windows say the host and the shell:
`conhost-cmd`, `conhost-powershell`, `wt-cmd`, `wt-powershell` and
`wezterm-cmd`. wezterm on Windows is not named `wezterm`, so that a
`-update` there does not write over the logs of wezterm on Linux and macOS.

uitest starts `wezterm-gui.exe`, with a configuration file that it writes
in the home of the run. The file gives the window the title
`rline-uitest`, because wezterm otherwise names the window after the
program in it. It makes wezterm draw with WebGpu, because the OpenGL of
hail-win11 is too old for wezterm. It also removes the row of tabs and the
padding, so that a resize reaches its size in one change. wezterm keeps a
socket and a log in `.local\share\wezterm` in the profile of the user, and
not in the home of the run. To ask wezterm for its screen, uitest names the
newest socket of a window in that folder, as it does on Linux. On
hail-win11 on 2026-12-09, each of the 25 sessions of `wezterm-cmd` wrote
its `.grid` file in this way. When wezterm gives no screen, uitest prints
"no .grid file" and the reason, and the run goes on. wezterm leaves the
socket of its last window in that folder. If the folder was not there
before the run, remove `.local` after the run.

wezterm is not installed on hail-win11. winget installs it only for the
whole machine, and its uninstaller leaves a semicolon at the end of the
`Path` of the machine. The run on 2026-12-06 left that semicolon, and the
maintainer chose to keep it.

SendKeys types the text of a step one character at a time, with a pause of
40 ms after each. When it typed the whole text at once, wezterm sometimes
gave two keys to the program together, and rline drew once for the two.

A resize of the window of Windows Terminal stops at 48 columns. On
hail-win11 on 2026-12-06, a resize did not make the window narrower than
480 pixels, though a window opened at 20 columns. So `resize-narrow`, which
resizes to 40 columns, and `resize-multiline`, which resizes to 45, cannot
reach their size in `wt-cmd` and `wt-powershell`. uitest skips each
session that resizes to fewer columns than a resize of its terminal
reaches, and says what went unchecked. `hscroll-rline` is skipped there
for the same reason. The maintainer chose this on 2026-12-06. The sessions
still run in conhost and wezterm, so nothing checks a resize under 48 columns
in Windows Terminal.

On Linux, gnome-terminal does not get narrower than 34 columns. On
2026-12-09 it opened at 34x10 when it was asked for 30x10, and a resize to
24 columns stopped at 34. On Linux uitest also resizes the window to the
size of the session when it opens, as "What is deliberately not built"
says. So uitest
skips each session that opens at fewer than 34 columns, or resizes to
fewer, in `gnome-terminal` and `gnome-terminal-latin1`, and says what went
unchecked. These are `hscroll-rline`, `hscroll-bash` and the sessions
`tall-*`, which open at 20 columns. The maintainer chose this on 2026-12-09.
The sessions still run in the other terminals, so nothing checks a terminal
under 34 columns in VTE.

## What differs between terminals, and is worth catching

Gathered from Gemini and DeepSeek, both asked independently.

- **Key encoding for modified keys.** The Kitty keyboard protocol in kitty,
  ghostty, foot and wezterm against legacy `modifyOtherKeys` in iTerm2 and
  Terminal.app. Also the Ctrl-H, `0x7f` and `\e[3~` disagreement over what
  backspace and delete send.
- **Deferred wrap at the right margin.** Whether writing to the last column
  wraps at once or waits for the next character. This decides how a prompt
  redraws and what backspacing over a margin does.
- **`DECSCUSR` cursor shape.** Terminal.app largely ignores it and conhost
  has mishandled it. This is an open question in docs/PLAN.md and the matrix is
  how it gets answered.
- **Character width.** Terminal.app uses older `wcwidth` tables and breaks on
  ZWJ emoji and flags; the modern engines do grapheme clustering.
- **Bracketed paste**, and whether control characters inside a paste survive.
- **Focus events**, which some terminals drop when a tab changes.
- **Synchronized output**, mode 2026, supported by the modern four and absent
  from Terminal.app and conhost.

## What is deliberately not built

**No pixel comparison across machines.** Font rendering varies by hinting,
subpixel geometry, GPU and OS. Screenshots are artifacts for a person, and
the mechanical comparison is the byte log. Both models said this unprompted
and they are right.

**No terminal emulator of our own.** Writing a parser that turns escape
sequences into a grid means reimplementing VT100, ECMA-48, grapheme
clustering and East Asian width, and then the tests measure that parser.

**No mouse or window-drag testing.** Resize is exercised by asking the
terminal to resize, not by driving a pointer at a window corner.

On Linux and Windows, uitest reads the size in cells back after it changes
the size of the window, and changes the window again until the terminal
has the size that the session asks for. On Linux it reads the size from the
terminal of the program, with TIOCGWINSZ, in every terminal. In tmux that
is the size of the pane. A run prints the size that each resize reached,
and the sizes on the way when it took more than one change. A resize that
does not reach its size fails the run, and the run says the size that the
terminal has. On macOS nothing reads the size back yet
(backlog item 210).

On Linux, the window also gets the size of the session before the program
starts. A terminal does not always open at the size that it is asked for:
ghostty opened at 64x19 when it was asked for 80x24. So the shell of the
terminal waits for a file in the home of the run before it starts the
program. uitest waits until the size of the terminal of that shell stays
the same, and resizes the window in the same way. Then it makes the file.
The program then draws at the size of the session from its first byte.
When the window opened at another size, the run prints "opened at", the
size, and the size that the resize reached.
