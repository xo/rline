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
    on 2026-12-02 in kitty, ghostty, wezterm, gnome-terminal, tmux and
    foot, and the blue stopped at the end of the text in each. The pictures
    and a README.txt are in /tmp/claude-1000/-home-ken-src-go-src-github-com-xo-rline/24c6c66d-619c-4aa6-b561-4fefea54517f/scratchpad/uitest/20/.
    The item waits for Ken to look at them.

## Found while completion moved to readline

65. Put the README GIF on the `assets` branch. The GIF was made again with
    `contrib/make-demo-gif.sh` on 2026-12-04. The `readme` session now types
    a shorter statement, so the line that the example prints when the
    statement runs takes 79 columns and does not wrap. The GIF is at
    /tmp/claude-1000/-home-ken-src-go-src-github-com-xo-rline/24c6c66d-619c-4aa6-b561-4fefea54517f/scratchpad/rline.gif,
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
    The sessions `tall-text-*` and `tall-prompt-*` of `uitest` ran on
    2026-12-02 in kitty, ghostty, wezterm, gnome-terminal, tmux and foot,
    with the keys of two cases of that test, typed one at a time. bash
    drew every row in each terminal, and rline's screens were the same as
    bash's at every step. ghostty opened 16 columns wide and gnome-terminal
    about 30, not 20. The pictures and a README.txt are in
    /tmp/claude-1000/-home-ken-src-go-src-github-com-xo-rline/24c6c66d-619c-4aa6-b561-4fefea54517f/scratchpad/uitest/123/.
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

## Found while one row came to draw the keys typed ahead

These came from backlog item 164 and D147, on 2026-12-03.

170. In one row, bash 5.3.20 draws a numeric argument in two more steps,
    also when each key comes alone. M-3 wrote `(arg: 1)` and then
    `(arg: 3)`, and when the argument ended, bash drew the row with its
    prompt before the command ran. rline writes `(arg: 3)` at once, and
    draws the row with the command. The screen ends the same.
    `TestOneRowDrawsBeforeAKeyThatDoesNotInsert` compares only the screen
    for its three cases with an argument. From: D147.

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

## Found while grapheme clusters were built

These came from D158, on 2026-12-04.

180. Backspace in an incremental search takes the last code point of the
    search text, and not the last grapheme cluster. bash 5.3 was not
    measured with a cluster there. From: D158.
181. A step back over a run of characters outside ASCII reads the run from
    its start, because a grapheme cluster cannot be read backwards. So M-b
    over a long word of CJK text takes time that grows with the square of
    its length. No line of usql was measured to be slow. From: D158.

## Found while the bytes that are not UTF-8 got a column each

These came from backlog item 178, on 2026-12-04.

182. The decoder of keys reads U+D000 to U+D03F as three bytes, because
    `DecodeRune` in `internal/text` refuses the pair ED 80, as the C does.
    The line holds the same three bytes, and draws them as one character of
    2 columns. But a numeric argument goes to the first byte alone: M-3 and
    U+D000 give ED, ED and U+D000 in rline, and U+D000 three times in bash
    5.3.20, measured under a pseudo-terminal on 2026-12-04. `DecodeRune`
    keeps the C's rule because the corpora of the C replay it. From:
    backlog item 178.

## Found while the history came to append under a lock

These come from D159 on 2026-12-04.

184. The hint of a hinter comes only after a typed character, as the
     completion hint does. fish also shows its suggestion after Backspace,
     after a walk of the history and when the cursor comes back to the end
     of the line. No program asked for it yet. From: D159.
185. A history hint from an entry of several lines puts each row of the
     entry below the line, in the style `rline-hint`. No test holds how
     it is drawn, on a terminal that draws rows or in one row. From: D159.
186. With a file limit, each append reads the whole file under the lock to
     count its entries. A file of 500 entries is read after each line. A
     count kept from the last read, with the size of the file, could skip
     the read when no other session appended. From: D159.

## Found while isocline was pinned

These come from D160 on 2026-12-05.

187. hail-macos has a copy of `isocline/` without `.git`, so `-update`
     there now refuses every program built from it. Before the next
     recording on macOS, clone isocline there with git and check out the
     pinned commit, as [CONTRIBUTING.md](../CONTRIBUTING.md) says, or copy
     `isocline/` with its `.git`. Ask hail first. From: D160.
188. The programs in `.build/` on the Linux host were built before D160,
     and only `probe-termcolor` has a file of its commit beside it. Run
     each `tools/build-*.sh` that builds from `isocline/` again before the
     next `-update`. From: D160.

## Found while uitest ran on Windows

These came from backlog item 75, on hail-win11, on 2026-12-05. uitest ran
there from a scheduled task in the desktop session of the user `user`, in
conhost and Windows Terminal, each with cmd.exe and with PowerShell. The
logs of 14 sessions are blessed in each of the four. `modified-keys` and
`wide-characters` are not, for items 190 and 191.

190. Alt with a letter does nothing on a Windows console. SendKeys sent
     Alt+b, and in all four terminals it reached rline as a key event that
     `csiUnicodeSequence` in `decoder.go` turns into `ESC [ 98 ; 3 u`.
     readline binds no such sequence, so M-b did not move the cursor. The
     blessed log of kitty moves it back a word, from the `ESC b` that a
     Unix terminal sends. So M-b, M-f, M-d and every other Meta key of
     readline fail on Windows. `csiUnicodeSequence` comes from isocline's
     `tty.c`, so a fix departs from the C and goes in
     [PORT.md](PORT.md). [PLATFORMS.md](PLATFORMS.md) says that a person
     did everything the editor does on Windows, and no Alt key was among
     those. `modified-keys` is not blessed on Windows, so that no log holds
     the fault. From: item 75.
191. The log of `wide-characters` on Windows depends on timing. SendKeys
     types the text of the first step as key events. In 11 of 12 runs,
     three in each of the four terminals, rline drew the line once more
     after 日本語, before the keys of the emoji came. In one run of
     conhost-cmd it did not. The log is not blessed. The
     session could be `Watch` on Windows, or type the text in parts that
     each end with a wait. From: item 75.
192. conhost draws the family 👨‍👩‍👧, a cluster joined with U+200D, as
     three glyphs side by side, wider than the 2 columns that rline gives
     the cluster (D158). So the text after it is drawn further right than
     rline thinks, and the cursor is not after it. Windows Terminal draws
     one glyph of 2 columns, as rline counts. This is a fault of conhost,
     and it is recorded in case usql users on conhost report it. From:
     item 75.
193. A resize in Windows Terminal does not reach the size that the session
     asks for. `resizeWindow` in `uitest/platform_windows.go` scales the
     pixels of the whole window, with its row of tabs, so 40 columns came
     out at about 45. conhost came out at 40. The logs of
     `resize-narrow` in wt-cmd and wt-powershell hold that width. A resize
     that measures the cells could make the two terminals agree. From:
     item 75.
194. wezterm is not installed on hail-win11, so its entry in
     `uitest/platform_windows.go` has never run. Installing it needs Ken
     and hail. From: item 75.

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
