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
from D141. usql gets the last two with the next release of the config
module, and `Set` with the next release of rline.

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
21. `uitest` cannot time the completion menu, so that session compares
    nothing. On macOS and Windows it types on the shared desktop with a focus
    check, and has no private compositor. From: "Tests against a real
    terminal" in [LESSONS.md](LESSONS.md).
    The session `completion-pick` types se, Tab and 2, and the line that
    runs says whether the 2 picked the second word. On 2026-12-02 it ran 8
    times in each of kitty, ghostty, wezterm, gnome-terminal, tmux and
    foot, and the 2 picked the word in all 48 runs. The old flake was most
    likely the dropped keys of wtype, which the key path had then. Ken must
    say whether the session `completion` picks by number again and stops
    being `Watch`. The pictures, the logs and a README.txt are in
    /tmp/claude-1000/-home-ken-src-go-src-github-com-xo-rline/24c6c66d-619c-4aa6-b561-4fefea54517f/scratchpad/uitest/21/.
    macOS and Windows still have no private compositor.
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
75. No tmux or Windows session is blessed yet, and the blessed logs of the
    other terminals are stale, because the banner of `_examples/sql` changed
    after they were blessed. The format of the log did not change with D54.
    `go run ./uitest -terminal tmux` runs, and its screenshots looked right
    on 2026-10-30. A person looks at the logs and the screenshots, and then
    runs it again with `-update`. The four Windows entries were written
    without a Windows host, and have not run. From: D60.
    Every session ran on 2026-12-02 in kitty, ghostty, wezterm,
    gnome-terminal, tmux and foot, and nothing was blessed. Each of the 75
    blessed logs differs from the new one. The first lines that differ are
    the banner, and then each draw of the line without the prompt, which
    rline has written once since D90. A diff of the files also shows the
    repaints at the end that the harness drops before it compares, so the
    output of a run names the lines that count. The new logs, a diff for
    each and the pictures are in /tmp/claude-1000/-home-ken-src-go-src-github-com-xo-rline/24c6c66d-619c-4aa6-b561-4fefea54517f/scratchpad/uitest/75/,
    with a README.txt. The first tmux runs found that the harness left
    the tmux server running after each run, and the harness now ends it.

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

159. In the row after PS2, bash finds in its history the line before the
    newline first, because bash puts each line that it reads in its history
    at once. rline puts a line in its history when `ReadLine` returns it,
    so previous-history, M-. and C-r in the row find only finished lines.
    The twenty-second open question in [PLAN.md](PLAN.md) asks Ken. From:
    D143.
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
