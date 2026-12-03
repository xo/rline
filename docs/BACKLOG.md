# Backlog

This is the work that is known and not done, and it is the queue for rline
(D97 in [PLAN.md](PLAN.md)). The usql session and other peer sessions send
their requests here, and each item says where it came from. An item that
waits on a choice names the open question in [PLAN.md](PLAN.md) that holds
the choice.

When you finish an item, delete it here, and say in the commit which item it
was.

## What usql needs first

D35 made the usql issues with the `readline` label the queue for this
repository. Issues are switched off on `xo/usql`, and D97 makes this file
the queue in their place. A request from the usql session goes in this
section and names the session. [USQL.md](USQL.md) sorts the old issues as
they were. None of them waits on rline on 2026-11-30.

usql started W90 on config/v0.1.0 on 2026-12-03, and asked for three
things. None of them blocks usql, which works around each one. D140 gave
`Session.Palette` for item 154, D141 gave `Session.Set` for item 155, and
D144 gave `Styles.SpecLanguage` for item 153. D145 did item 158, which came
from D141. rline v0.17.0 and config/v0.2.0 released them on 2026-12-03, and
usql moved to both. D149 gave `ansi.SpecSGR` for item 163, which usql asked
about on the same day.

## Faults of rline's own

134. inputrc v0.11.3 reads two kinds of value in another way than
    readline 8.3. bash 5.3.20 showed these with `bind -v` on 2026-12-02.
    First, bash takes one word for `isearch-terminators`, and single quotes
    join words into it: `ab cd` gave `ab`, `'ab cd' ef` gave `ab cd`, and
    `"ab cd"` gave `ab`. inputrc takes the rest of the line, so it gives
    `ab cd` for each of the three. Second, bash keeps the single quotes of
    a text variable: `set comment-begin 'x'` gave `'x'`, and
    `set bell-style 'none'` was an error that left the style as it was.
    inputrc removes the quotes, and gives `x` and `none`. Ken wants it
    fixed in inputrc, and rline does not work around it. From: D129.

## New features

11. Rewrite the history. D10 records that it is going to be rewritten. Three
    things wait for the rewrite. The file mode is settled: D21 stands, as
    readline does. One is an explicit access control list on Windows. One is
    whether the file becomes an append-only log that is compacted, as
    `e19767f` describes. From: D10, D21, and "Known departures from the C
    code" in [PORT.md](PORT.md).

## Tests that are missing

20. The example banner sets no background color, so a byte check of it
    cannot show a color that bleeds to the end of a row. It needs one line
    with a background left open, and a person to look. From: "What the
    banner does not watch" in [LESSONS.md](LESSONS.md).
    The SQL example now has the command `\color`, which prints a row with
    a background left open. The `uitest` session `background` types it
    three times on a terminal of 8 rows, so that the screen scrolls. It ran
    on 2026-12-02 in kitty, ghostty, wezterm, gnome-terminal, tmux and
    foot, and the blue stopped at the end of the text in each. The pictures
    and a README.txt are in /tmp/claude-1000/-home-ken-src-go-src-github-com-xo-rline/24c6c66d-619c-4aa6-b561-4fefea54517f/scratchpad/uitest/20/.
    The item waits for Ken to look at them.

## Found while completion moved to readline

65. Make the README GIF again with `contrib/make-demo-gif.sh`, and put it on
    the `assets` branch. The `readme` session now indents its rows alike and
    waits after the last Enter, so the result and the next prompt show. The
    script reads the window from the screenshot of that session, and foot
    keeps a solid cursor without focus. The result line still wraps onto two
    rows, and a shorter statement would fix it. Ken will make the GIF later.
    From: the release of v0.2.0, and Ken's recording on 2026-10-30.

## Decided on 2026-10-30

73. A strategy for character widths. go-runewidth and isocline's table
    disagree on 3870 code points. Three kinds are open: the Hangul medial
    vowels and final consonants, the tag characters in a flag, and the
    UTF-16 surrogate halves. tblfmt measures by grapheme cluster with
    go-runewidth's `StringWidth` (tblfmt D39), which gives isocline's answer
    inside a cluster. Ken's pull requests 123 and 124 on go-runewidth change
    none of the three. Ken wants a larger strategy before rline changes.
    From: the eleventh open question, and tblfmt on 2026-10-30.

## Found while the checks were cut to D60

74. The VS Code terminal is in the matrix of D60, and `uitest` cannot open
    it. VS Code has no command line that opens a terminal at a given size
    and runs a program in it. The terminal is xterm.js, so a harness could
    drive xterm.js itself in a browser or in `@xterm/headless` under Node.
    From: D60.
    On 2026-12-02 this host had Node v22.23.5 and npm 12.2.3, and no copy
    of `@xterm/headless`, `@xterm/xterm` or VS Code. So nothing ran. A
    harness needs these four things:
    1. The npm package `@xterm/headless`, pinned in a `package.json` and a
       lock file in a folder of `uitest`, and installed with `npm ci`. It is
       a dependency of the tests, and it needs a decision (D7).
    2. A Node script that makes a `Terminal` of the size of the session,
       writes each byte that the program draws to it with `write`, and
       prints the rows of `buffer.active` and the place of the cursor after
       each step. `@xterm/addon-serialize` can print the attributes too.
    3. A pseudo-terminal for the program. `internal/capture` already runs a
       program under one, so Go can run the program and send what it draws
       to the script. `node-pty` would do it in Node, but it is a native
       module that needs a C++ compiler.
    4. Keys as xterm.js encodes them. `@xterm/headless` has no keyboard,
       because the encoding of a key is in the DOM code of `@xterm/xterm`.
       So the headless harness checks only what xterm.js draws. To check the
       bytes of a key, `@xterm/xterm` must run in a browser, such as Chromium
       driven by Playwright, which is a much larger dependency.
75. The four Windows entries of the matrix, conhost and Windows Terminal
    with cmd.exe and with PowerShell, have no blessed logs. They were
    written without a Windows host and have never run. A Linux host cannot
    run them. From: D60.

## Found while the screen model learned to scroll

123. bash 5.3 leaves rows of a line taller than the terminal wrong on the
    screen when the cursor moves off the rows that the screen shows: after
    C-a or M-b, rows that hold text stayed empty, and a row of the prompt
    showed one row too high. rline draws those rows as the line is.
    `TestAPromptTallerThanTheTerminal` marks each such screen. Check them
    in real terminal emulators with `uitest`. From: item 105.
    The sessions `tall-text-*` and `tall-prompt-*` of `uitest` ran on
    2026-12-02 in kitty, ghostty, wezterm, gnome-terminal, tmux and foot,
    with the keys of two cases of that test, typed one at a time. bash
    drew every row in each terminal, and rline's screens were the same as
    bash's at every step. ghostty opened 16 columns wide and gnome-terminal
    about 30, not 20. The pictures and a README.txt are in
    /tmp/claude-1000/-home-ken-src-go-src-github-com-xo-rline/24c6c66d-619c-4aa6-b561-4fefea54517f/scratchpad/uitest/123/.
    The item waits for Ken to look at them.

## Found while the consumer contract layer was built


## Found in isocline's open pull requests

These come from a review on 2026-10-29 of the pull requests that are open on
isocline. Its `main` has no commit after the one that rline was ported from.

56. The history could give a hint, as fish does: the rest of the newest
    entry that starts with what is typed, drawn as rline draws a completion
    hint. It goes with item 11, and a hint of the program's own would
    need an API. From: isocline pull requests 22 and 42.

## Found while rline learned to edit on a dumb terminal

These came from hail's request of 2026-11-30, and from the runs of bash
5.3.20 under a pseudo-terminal that D119, D120 and D121 rest on.

## Found while horizontal-scroll-mode was built

137. Check D126 in real terminal emulators with `uitest`: the row as it
    scrolls, isocline's menu below the row, and a resize. Only a
    pseudo-terminal and the screen model of the tests checked it. From:
    D126.
    The sessions `hscroll-rline` and `hscroll-bash` of `uitest` ran on
    2026-12-02 in kitty, ghostty, wezterm, gnome-terminal, tmux and foot.
    The row scrolled as bash's did, and isocline's menu opened below the
    row and went away with Esc. After the resize to 24 columns the row
    starts at another column than bash's, as D132 says. gnome-terminal does
    not get narrower than about 34 columns. The pictures and a README.txt
    are in /tmp/claude-1000/-home-ken-src-go-src-github-com-xo-rline/24c6c66d-619c-4aa6-b561-4fefea54517f/scratchpad/uitest/137/.
    The item waits for Ken to look at them.

## Found while the question and Ctrl-C came to follow bash

These came from the runs of bash 5.3.20 that D134 rests on.

140. Check D134 in real terminal emulators with `uitest`: the question on a
    row of its own, and Ctrl-C on a line taller than the terminal, which
    leaves an empty row below the screen as bash does. Only a
    pseudo-terminal and the screen model of the tests checked it. From:
    D134.
    The sessions `tall-interrupt-*` and `question-*` of `uitest` ran on
    2026-12-02 in kitty, ghostty, wezterm, gnome-terminal, tmux and foot,
    against GNU bash 5.3.20 in the same terminal. In each, the question
    was on a row of its own with the cursor after it, y, n and Ctrl-C drew
    as in bash, and Ctrl-C on a line of 8 rows left one empty row before
    the next prompt, as in bash. The pictures and a README.txt are in
    /tmp/claude-1000/-home-ken-src-go-src-github-com-xo-rline/24c6c66d-619c-4aa6-b561-4fefea54517f/scratchpad/uitest/140/.
    The item waits for Ken to look at them.

## Found while a resize came into the recorded sessions

These came from backlog items 118, 139 and 142, on 2026-12-02.

144. `RecordScreens` cannot change the size of a console, and returns
    `ErrUnsupported` for a step that does. So Windows does not record the
    session `resize`. It needs `SetConsoleScreenBufferSize` and
    `SetConsoleWindowInfo` in the order that makes the window fit the
    buffer, and a run on Windows. Then add `windows` to the systems of
    `resize`. From: item 118.
145. In readline's layout rline ends each full row with a line break,
    where bash lets the terminal wrap the row. When a terminal that
    reflows its rows gets wider, it joins the rows of bash's line and not
    those of rline's, so the first row of rline's old draw stays on the
    screen, as D91 says. Two cases of
    `TestAResizeAtTheQuestionDrawsTheLineAsBash` show it, and that test
    lists them. From: item 139.
146. A change of the rows alone draws nothing in rline, where bash 5.3
    draws the line again, with the same bytes as for a change of the
    width. The screen is the same. While the question before a list
    waits, rline draws as bash does (D136). From: item 139.
147. No test reaches the check in `refresh` that draws nothing while the
    cursor is after the question before a list (D134). A build with the
    check taken out passed every test of the package. From: item 139.

## Found while macOS recorded the darwin set again

These came from backlog item 148, on 2026-12-02. hail-macos (macOS 15.8.1,
Intel) recorded the whole set of `internal/capture/testdata/darwin/` again
with the recorder that waits out the query of the demo.

149. The session `completion-menu` depends on the machine that records it,
    as the old session `completion` did (item 142). It completes from the
    file system and from the word list of the demo. On hail-macos the
    recording lists `Frameworks/`, a folder in `/usr/local` that Homebrew
    makes on an Intel Mac. On Linux no folder matched. Give the session an
    input that completes from the word list of the demo alone, as
    `completion-words` does with `/dev/null/`. Then record it again on
    Linux, macOS and Windows, in one change, so that the three recordings
    stay in step with the session. CI builds no demo, so it does not
    replay these recordings. Nothing fails until a Mac with other folders
    records the set again. From: item 148.

## Found while the row and the prompt learned to follow the terminal

These came from backlog item 150 and D138, on 2026-12-03.

152. A prompt with a byte above 0x7f that fills rows of its own, wider than
    the terminal, is not written again to move the cursor (D138). rline
    still moves past its last row with ESC [ n C, and counts a column for
    each byte, so on a terminal that reads UTF-8 the cursor can be one
    column right of the text there. bash counts the bytes of such a prompt
    too, and was not measured with one. From: D138.

## Found while the keys came to stop at the newline

These came from backlog item 157 and D143, on 2026-12-03.

160. In vi command mode the cursor is on a character, and Enter on a line
    that goes on puts the newline before that character, as Enter puts it
    at the cursor (D139). So `if true`, Esc and Enter make the rows `if tru`
    and `e`. bash finishes the whole line at Enter wherever the cursor is.
    This holds on every terminal. From: D143.
161. The prompt of a non-incremental search, such as the `:` of M-p, takes
    the place of the prompt in rline. bash 5.3.20 wrote it after the
    prompt, as `$ :` on the first line and `> :` after PS2, on a dumb
    terminal and with horizontal-scroll-mode on 2026-12-03. A terminal that
    draws rows was not measured. From: D143.
162. In vi command mode, bash 5.3.20 rang the bell for w and W on the last
    word of the line on 2026-12-03, and rline rings none. From: D143.

## Found while the uitest logs were blessed

These came from backlog item 75, on 2026-12-03.

166. In tmux, the session `resize-narrow` loses the last row of the banner.
    The line fits in one row at 80 columns. At 40 columns, tmux wraps that
    row into two, and rline draws the line again over them with a line
    break and the wrap mark. tmux still takes the first of the two rows as
    wrapped, so at 100 columns it joins them again. rline then moves up
    one row too many, and draws the line over the row
    `\pass reads a password ...`. kitty, ghostty, wezterm, gnome-terminal
    and foot keep the row. bash 5.3 in tmux leaves a row of its old draw on
    the screen at 40 columns instead. Item 145 and D91 describe the same
    kind of fault. The log of tmux is blessed, because its bytes are those
    of the other terminals. Ken decided on 2026-12-03 to keep it blessed and
    leave this item open. From: item 75.
167. The sessions `demo`, `multiline-edit`, `resize-multiline` and
    `hints-multiline` press Up and Down to move between the rows of a
    statement, and their comments and `About` say so. Since D44, Up and
    Down walk the history, and Home and End go to the ends of the whole
    statement. So in `multiline-edit`, Backspace and `A,` change the last
    row, and Up and Down draw nothing in the others. The blessed logs hold
    what rline does now. Ken chose both on 2026-12-03: a session that is
    about moving between rows gets keys that move between rows now, and a
    session that is not keeps its keys, with comments and `About` that say
    what the keys do now. Bless the changed logs again. From: item 75.
168. A hint can come in the middle of a word that a session types in one
    step. The keys of one step are 12 ms apart, but a key sometimes comes
    more than 400 ms after the key before it, and rline then draws the
    hint (DefaultHintDelay). In the runs of 2026-12-03, this put a hint in
    kitty/arrows, kitty/resize-multiline (twice), wezterm/basic,
    wezterm/demo and ghostty/wrap, mostly after `sel`. The harness does not
    know why the key is late. The blessed logs hold runs without such a
    hint, but a run fails when one comes. Ken chose both fixes on
    2026-12-03: the harness turns hints off for each session that is not
    about hints, and the SQL example takes a flag for the hint delay, which
    the harness sets well past 400 ms for the sessions about hints. From:
    item 75.
169. The harness ends gnome-terminal with SIGKILL to `dbus-run-session`,
    which then cannot end its bus. So the bus, gnome-terminal-server and
    its window stay until the run ends, and the bus, `gvfsd-fuse` and its
    mounts in `/tmp/uitest-rt*` stay after it. Each session in
    gnome-terminal on 2026-12-03 left one `dbus-daemon`. The windows that stay change the
    pictures: after the session `resize-multiline` makes its window 80 by
    18, each later session of the run photographs the place of that old
    window, with the new window over part of it. The logs are not changed.
    A fix could end the whole process group of the run. On 2026-12-03 the
    leftovers of all earlier runs were cleaned up, with Ken's approval: 96
    mounts, and 793 processes whose XDG_RUNTIME_DIR was /tmp/uitest-rt*.
    From: item 75.

## Found while one row came to draw the keys typed ahead

These came from backlog item 164 and D147, on 2026-12-03.

170. In one row, bash 5.3.20 draws a numeric argument in two more steps,
    also when each key comes alone. M-3 wrote `(arg: 1)` and then
    `(arg: 3)`, and when the argument ended, bash drew the row with its
    prompt before the command ran. rline writes `(arg: 3)` at once, and
    draws the row with the command. The screen ends the same.
    `TestOneRowDrawsBeforeAKeyThatDoesNotInsert` compares only the screen
    for its three cases with an argument. From: D147.

## Known and not asked for

- An encoding of more than one byte other than UTF-8, such as Big5,
  EUC-JP or GB18030. readline reads the characters of such a locale, and
  bash 5.3 read A4 A4 as one character of two columns in zh_TW.big5. rline
  reads each byte as one character there (D111), because Go has no tables
  for these encodings without a new dependency. From: D111.

These are C functions with no option behind them in rline. The state that
each one sets is already in place. None is built, because nobody asked.

- `ic_enable_completion_preview`, `ic_set_tty_esc_delay` and the two
  prompt marker getters. From: "What the C exposes and the port does not"
  in [PORT.md](PORT.md).
- `ic_enable_color` and `ic_enable_beep`. The options set both when a
  `Session` is made, and nothing changes them afterwards. From: `159465c`.
