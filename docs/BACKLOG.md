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

## New features

## Tests that are missing

20. The example banner sets no background color, so a byte check of it
    cannot show a color that bleeds to the end of a row. It needs one line
    with a background left open, and a person to look. From: "What the
    banner does not watch" in [LESSONS.md](LESSONS.md).
    The SQL example now has the command `\color`, which prints a row with
    a background left open. The `uitest` session `background` types it
    three times on a terminal of 8 rows, so that the screen scrolls. It ran
    again on 2026-12-06 in kitty, ghostty, wezterm, gnome-terminal, tmux and
    foot, and the blue stopped at the end of the text in each. The pictures
    and a README.txt are in
    /tmp/claude-1000/s/827775984247/scratchpad/uitest/20/.
    The item waits for Ken to look at them.

## Found while completion moved to readline

65. Put the README GIF on the `assets` branch. The GIF was made again with
    `contrib/make-demo-gif.sh` on 2026-12-06. The `readme` session now types
    a shorter statement, so the line that the example prints when the
    statement runs takes 79 columns and does not wrap. The GIF is at
    /tmp/claude-1000/s/827775984247/scratchpad/rline.gif,
    and three frames of it are beside it: rline-start.png, rline-menu.png
    and rline-end.png. The same GIF is at `uitest/out/rline.gif`, which
    is the file that the steps in the header of the script copy. The item
    waits for Ken to look at the GIF and put it on the `assets` branch, as
    the header of the script says.
    From: the release of v0.2.0, and Ken's recording on 2026-10-30.

## Found while the screen model learned to scroll

123. bash 5.3 leaves rows of a line taller than the terminal wrong on the
    screen when the cursor moves off the rows that the screen shows: after
    C-a or M-b, rows that hold text stayed empty, and a row of the prompt
    showed one row too high. rline draws those rows as the line is.
    `TestAPromptTallerThanTheTerminal` marks each such screen. Check them
    in real terminal emulators with `uitest`. From: item 105.
    The sessions `tall-text-*` and `tall-prompt-*` of `uitest` ran again on
    2026-12-06 in kitty, ghostty, wezterm, gnome-terminal, tmux and foot,
    with the keys of two cases of that test, typed one at a time. bash
    drew every row in each terminal, and rline's screens were the same as
    bash's at every step. ghostty opened 16 columns wide and gnome-terminal
    about 32, not 20. The pictures and a README.txt are in
    /tmp/claude-1000/s/827775984247/scratchpad/uitest/123/.
    The item waits for Ken to look at them.

## Found while the consumer contract layer was built


## Found while rline learned to edit on a dumb terminal

These came from hail's request of 2026-11-30, and from the runs of bash
5.3.20 under a pseudo-terminal that D119, D120 and D121 rest on.

## Found while horizontal-scroll-mode was built

137. Check D126 in real terminal emulators with `uitest`: the row as it
    scrolls, isocline's menu below the row, and a resize. Only a
    pseudo-terminal and the screen model of the tests checked it. From:
    D126.
    The sessions `hscroll-rline` and `hscroll-bash` of `uitest` ran again
    on 2026-12-06 in kitty, ghostty, wezterm, gnome-terminal, tmux and foot.
    The row scrolled as bash's did, and isocline's menu opened below the
    row and went away with Esc. After the resize to 24 columns the row
    starts at another column than bash's, as D132 says. gnome-terminal does
    not get narrower than about 34 columns. ghostty opened at 29 columns
    and 7 rows and changed its size after the programs started, so there
    the rows of rline and bash show other parts of the line. The pictures
    and a README.txt are in
    /tmp/claude-1000/s/827775984247/scratchpad/uitest/137/.
    `hscroll-rline` ran in wezterm on hail-win11 on 2026-12-06, where
    GNU bash cannot run. wezterm there reflows the row of 26 characters
    when the window goes to 24 columns, and its last 2 characters, " co",
    stay on the row below the line that rline draws. wezterm on Linux
    keeps the start of the old row above it instead. The pictures are in
    /tmp/claude-1000/s/827775984247/scratchpad/win60/.
    The item waits for Ken to look at them.

## Found while the question and Ctrl-C came to follow bash

These came from the runs of bash 5.3.20 that D134 rests on.

140. Check D134 in real terminal emulators with `uitest`: the question on a
    row of its own, and Ctrl-C on a line taller than the terminal, which
    leaves an empty row below the screen as bash does. Only a
    pseudo-terminal and the screen model of the tests checked it. From:
    D134.
    The sessions `tall-interrupt-*` and `question-*` of `uitest` ran again
    on 2026-12-06 in kitty, ghostty, wezterm, gnome-terminal, tmux and foot,
    against GNU bash 5.3.20 in the same terminal. In each, the question
    was on a row of its own with the cursor after it, y, n and Ctrl-C drew
    as in bash, and Ctrl-C on a line of 8 rows left one empty row before
    the next prompt, as in bash. The pictures and a README.txt are in
    /tmp/claude-1000/s/827775984247/scratchpad/uitest/140/.
    The item waits for Ken to look at them.

## Found while a resize came into the recorded sessions

These came from backlog items 118, 139 and 142, on 2026-12-02.

145. In readline's layout rline ends each full row with a line break,
    where bash lets the terminal wrap the row. When a terminal that
    reflows its rows gets wider, it joins the rows of bash's line and not
    those of rline's, so the first row of rline's old draw stays on the
    screen, as D91 says. Two cases of
    `TestAResizeAtTheQuestionDrawsTheLineAsBash` show it, and that test
    lists them. Ken chose on 2026-12-06 to leave this item open, in his
    words: "Leave it". From: item 139.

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

## Found while rline was tested in ghostty-web

These came from backlog item 74 and D151, on 2026-12-03, and from D155, on
2026-12-04.

176. ghostty-web 0.4.0 moves a cursor that is after the end of the text to
    the wrong place when a resize reflows its row. Native Ghostty 1.4.0
    does not. Backlog item 172 measured it on 2026-12-04, with "one" and
    "two" above the prompt `$ ` and 30 letters at 40 columns and 10 rows,
    and a resize to 20 columns. Rows and columns count from 0. Both reflow
    the row onto rows 2 and 3, and a cursor on a letter moves with the
    letter. A cursor after the end goes to row 3, column 12, after the text,
    in Ghostty, and to row 2, column 16, in ghostty-web. rline then draws
    the line one row too high there. Ken chose to file no report for
    ghostty-web, and rline does not work around it.
    `TestAResizeDrawsTheLineAtTheNewWidth` in `test/` puts the cursor on a
    letter for this reason. From: D155.

## Found while isocline was pinned

These come from D160 on 2026-12-05.

187. hail-macos has a copy of `isocline/` without `.git`, so `-update`
     there now refuses every program built from it. Before the next
     recording on macOS, clone isocline there with git and check out the
     pinned commit, as [CONTRIBUTING.md](../CONTRIBUTING.md) says, or copy
     `isocline/` with its `.git`. Ask hail first. From: D160.

## Found while uitest ran on Windows

These came from backlog item 75, on hail-win11, on 2026-12-05. uitest ran
there from a scheduled task in the desktop session of the user `user`, in
conhost and Windows Terminal, each with cmd.exe and with PowerShell. On
2026-12-06 the logs of all 16 sessions are blessed in each of the two
terminals of conhost. In each of the two of Windows Terminal, 14 are
blessed. `resize-narrow` and `resize-multiline` are skipped there, because
a resize of the window of Windows Terminal stops at 48 columns, as Ken
chose on 2026-12-06. wezterm ran there on 2026-12-06 as `wezterm-cmd`, and
the logs of all 16 sessions are blessed. Each of them is the same, byte for
byte, as the log of conhost-cmd.

192. conhost draws the family 👨‍👩‍👧, a cluster joined with U+200D, as
     three glyphs side by side, wider than the 2 columns that rline gives
     the cluster (D158). So the text after it is drawn further right than
     rline thinks, and the cursor is not after it. Windows Terminal draws
     one glyph of 2 columns, as rline counts. This is a fault of conhost,
     and it is recorded in case usql users on conhost report it. From:
     item 75.

## Found while wezterm ran on Windows

These came from backlog item 194, on hail-win11, on 2026-12-06. winget
installed wez.wezterm 20240203-110809-5046fc22 for the machine, uitest ran
every session of `wezterm-cmd`, and winget uninstalled it.

203. Windows Terminal opens a window at 20 columns with `wt.exe --size`:
     the pictures of `tall-text-rline` in wt-cmd on 2026-12-06 have 20
     columns. Only a resize by `resizeWindow` stops at 48 columns. So
     another way to resize the window could reach 40 and 45 columns, and
     `resize-narrow` and `resize-multiline` could run there. Ken chose to
     skip them on 2026-12-06, and this is recorded in case he wants to
     look again. From: item 193.
204. `weztermGetText` on Windows writes no `.grid` file. On hail-win11 the
     client of `wezterm.exe cli --no-auto-start get-text` tried to connect
     to the socket of a mux server, `.local\share\wezterm\sock` in the
     profile of the user, and found none, because nothing told it the
     socket of the window. wezterm keeps that socket as `gui-sock-<pid>`
     in the same folder. On Linux, `weztermGetText` names the newest such
     socket in `WEZTERM_UNIX_SOCKET`, and Windows could do the same.
     From: item 194.

## Found while the uitest pictures were made again

These came from backlog items 20, 123, 137 and 140, on 2026-12-06.

200. `go run ./uitest -terminal gnome-terminal-latin1` runs every session,
     and not only `latin1-rline` and `latin1-bash`. No log is blessed for
     that terminal, so on 2026-12-06 each of the 16 sessions that are not
     `Watch` failed with "no blessed log yet". Only `-session` keeps a run
     to the two sessions, as the command in `uitest/README.md` does. The
     terminal could run only the sessions that name it.
     From: items 20, 123, 137 and 140.

## Found while rows came to draw each step of an argument

These came from D164, on 2026-12-06.

201. The log of `hints-multiline` in ghostty depends on timing. On
     2026-12-06 one run of every Linux session wrote a draw of `wh` with
     the hint `ere` before the key `e` of the step that types `whe`, and
     the blessed log has no such draw. The hint shows when no key comes
     for the hint delay of 400 ms, so a gap that long between two keys of
     one step draws it. The picture of the step was right, and two runs of
     the session alone matched the blessed log. The session could type the
     keys of such a step so that a gap cannot draw the hint, or the
     harness could allow the extra draw. From: D164.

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
