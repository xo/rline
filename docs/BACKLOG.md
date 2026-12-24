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

## Found while the consumer contract layer was built


## Found while rline learned to edit on a dumb terminal

These came from hail's request of 2026-11-30, and from the runs of bash
5.3.20 under a pseudo-terminal that D119, D120 and D121 rest on.

## Found while a resize came into the recorded sessions

These came from backlog items 118, 139 and 142, on 2026-12-02.

145. In readline's layout rline ends each full row with a line break,
    where bash lets the terminal wrap the row. When a terminal that
    reflows its rows gets wider, it joins the rows of bash's line and not
    those of rline's, so the first row of rline's old draw stays on the
    screen, as D91 says. Two cases of
    `TestAResizeAtTheQuestionDrawsTheLineAsBash` show it, and that test
    lists them. The maintainer chose on 2026-12-06 to leave this item open, in
    their words: "Leave it". From: item 139.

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
    of the other terminals. The maintainer decided on 2026-12-03 to keep it
    blessed and leave this item open. From: item 75.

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
    the line one row too high there. The maintainer chose to file no report
    for ghostty-web, and rline does not work around it.
    `TestAResizeDrawsTheLineAtTheNewWidth` in `test/` puts the cursor on a
    letter for this reason. From: D155.

## Found while isocline was pinned

These come from D160 on 2026-12-05.

187. hail-macos still has a copy of `isocline/` without `.git`, so
     `-update` there refuses every program built from it. The steps that
     prevent this are in "What differs on macOS" in
     [PLATFORMS.md](PLATFORMS.md). The next recording on hail-macos fixes
     the copy when it follows those steps. Ask hail before you use the VM.
     From: D160.

## Found while uitest ran on Windows

These came from backlog item 75, on hail-win11, on 2026-12-05. uitest ran
there from a scheduled task in the desktop session of the user `user`, in
conhost and Windows Terminal, each with cmd.exe and with PowerShell. On
2026-12-06 the logs of all 16 sessions are blessed in each of the two
terminals of conhost. In each of the two of Windows Terminal, 14 are
blessed. `resize-narrow` and `resize-multiline` are skipped there, because
a resize of the window of Windows Terminal stops at 48 columns, as the
maintainer chose on 2026-12-06. wezterm ran there on 2026-12-06 as
`wezterm-cmd`, and the logs of all 16 sessions are blessed. Each of them is
the same, byte for byte, as the log of conhost-cmd.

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
     `resize-narrow` and `resize-multiline` could run there. The maintainer
     chose to skip them on 2026-12-06, and this is recorded in case they want
     to look again. From: item 193.

## Found while the uitest pictures were made again

These came from backlog items 20, 123, 137 and 140, on 2026-12-06 and
2026-12-09. The maintainer looked at the pictures of the four items on
2026-12-09, found no fault in them, and the four items were closed. Item 205
came from the run of 2026-12-09: in tmux, `hscroll-rline` kept the start of
its old row after a resize, and `hscroll-bash` did not. It was measured
that day. The banner of the SQL example puts rline's row 4 rows lower
than bash's, and tmux pushes another row into its history when it
splits the row. bash with 4 rows printed first leaves the same row, so
it is no fault. The maintainer closed it on 2026-12-09. The measurements are
in `uitest/out/review/205/`. Items 210 and 212 came from item 208 on
2026-12-09, when the resize of uitest on Linux learned to read the size
back. The runs and the diffs of that day are in `uitest/out/review/208/`.

210. On macOS, `resizeWindow` in `uitest/platform_darwin.go` resizes
     every terminal but Terminal.app and iTerm2 in pixels, from a guess of
     the size of a cell from the whole window. Nothing reads the size back,
     as on Linux and Windows. So a window with padding or a row of tabs,
     such as that of wezterm, can miss the size by a column, as on Linux
     before item 208 was fixed. From: item 208.

212. gnome-terminal gives no size in pixels with its cells. So each resize
     there takes two changes of the window, and the program draws once at
     the size between them, such as 39 columns on the way to 40. The log of
     `resize-narrow` in gnome-terminal has those draws since item 208, and
     it is not blessed again. Its blessed log was made at 39 columns, where
     the session asks for 40. The sessions under 34 columns are skipped in
     gnome-terminal since 2026-12-09, as the maintainer chose. From: item 208.

213. The log of `wide-characters` in foot depends on timing. Its blessed
     log has a draw of `👨‍`, the man and the joiner U+200D, before the
     rest of the family 👨‍👩‍👧 arrives. On 2026-12-09, one run of four
     had no such draw, because the program read the joiner together with
     the next character. foot opened at 80x24 in each run, so the size is
     not the cause. The runs are in `uitest/out/review/211/`. From: item
     211.

## Found while the probes were made to compile on macOS

209. `tools/probe-editline.c` and `tools/probe-term.c` did not compile on
     macOS with `-std=c99`, because `_XOPEN_SOURCE` hides `cfmakeraw`
     there. On 2026-12-09 each of them got `_DARWIN_C_SOURCE` on macOS, as
     `tools/probe-bbcode.c` has. They compile on Linux as before, and the
     programs are the same, byte for byte. Nobody compiled them on macOS
     yet. The next recording on hail-macos compiles them with
     `tools/build-probe-editline.sh` and `tools/build-probe-term.sh`, and
     makes sure that each script exits 0. Ask hail first. From: the fix of
     2026-12-09.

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
