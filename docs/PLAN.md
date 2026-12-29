# Plan

rline is a readline package for Go. It is a pure Go port of isocline, a line
editor written in C by Daan Leijen. This document holds the plan: the
purpose, where the port stands and where it goes next. Then it holds every
decision that shapes rline, and at the end the questions that are open for
the maintainer.

## How to read the decisions

The decisions are in the order they were made. An entry is append only. A
decision is never edited to change its conclusion. When a later decision
changes an earlier one, the earlier entry keeps its text, and both headings
name each other: "Amends D10" in the new one, and "Amended by D21" in the old
one.

Each heading ends with a status. The status is `Decided` when a commit
message or the plan says that the maintainer decided it, chose it, asked for
it or set it, or when the maintainer's first commit states it. The status is
`Proposed` when the history does not show that the maintainer chose it, even
when the code has followed it since. A proposed decision holds until the
maintainer answers it. The open questions at the end ask about each one.

A bare number such as D3 is a decision in this document. A decision of
another repository names that repository, such as dbmeta D110.

D1 to D35 were written on 2026-09-27 from the history of the repository,
from `39330c6` (2026-09-19) to `5630135` (2026-09-23), and from the code at
`5630135`. Each entry names its commits. The reason comes from a commit
message, a code comment or the old `PLAN.md`. If no text gives a reason, the
entry says "Reason not recorded". Much of the reasoning is long, and it is
kept in the topic documents in this folder. An entry points at the section
that holds it.

| Decision | Title | Status |
| --- | --- | --- |
| [D1](#d1-the-port-is-one-go-package-named-rline-decided-amended-by-d8) | The port is one Go package named rline | Decided. Amended by D8 |
| [D2](#d2-the-port-does-not-use-cgo-at-any-stage-decided) | The port does not use cgo at any stage | Decided |
| [D3](#d3-a-c-module-is-the-unit-of-work-and-the-modules-are-ported-from-the-leaves-up-decided) | A C module is the unit of work, and the modules are ported from the leaves up | Decided |
| [D4](#d4-output-recorded-from-the-c-build-is-the-test-corpus-decided-amended-by-d68-and-d135) | Output recorded from the C build is the test corpus | Decided. Amended by D68 and D135 |
| [D5](#d5-each-file-derived-from-the-c-carries-isoclines-mit-notice-decided) | Each file derived from the C carries isocline's MIT notice | Decided |
| [D6](#d6-rline-runs-on-linux-macos-and-windows-and-on-windows-in-cmdexe-and-powershell-decided-amended-by-d62) | rline runs on Linux, macOS and Windows, and on Windows in cmd.exe and PowerShell | Decided. Amended by D62 |
| [D7](#d7-character-width-comes-from-go-runewidth-and-the-terminal-settings-from-xsysunix-decided-amended-by-d39-d55-d151-and-d158) | Character width comes from go-runewidth, and the terminal settings from x/sys/unix | Decided. Amended by D39, D55, D151 and D158 |
| [D8](#d8-the-key-codes-are-exported-from-their-own-package-key-decided-amends-d1) | The key codes are exported from their own package, key | Decided. Amends D1 |
| [D9](#d9-the-port-writes-escape-sequences-to-the-windows-console-and-carries-none-of-the-console-emulation-in-termc-decided-amended-by-d62) | The port writes escape sequences to the Windows console and carries none of the console emulation in term.c | Decided. Amended by D62 |
| [D10](#d10-the-history-file-mode-is-left-to-the-umask-decided-amended-by-d21) | The history file mode is left to the umask | Decided. Amended by D21 |
| [D11](#d11-a-program-makes-its-own-session-and-sets-it-up-with-options-decided) | A program makes its own Session, and sets it up with options | Decided |
| [D12](#d12-password-turns-echo-off-and-leaves-line-editing-to-the-terminal-decided-amended-by-d168) | Password turns echo off and leaves line editing to the terminal | Decided. Amended by D168 |
| [D13](#d13-ctrl-c-answers-errinterrupted-and-setcompleter-replaces-the-completer-decided-amended-by-d45) | Ctrl-C answers ErrInterrupted, and SetCompleter replaces the completer | Decided. Amended by D45 |
| [D14](#d14-a-session-reads-lines-a-markupwriter-writes-markup-and-a-prompt-holds-both-decided) | A Session reads lines, a MarkupWriter writes markup, and a Prompt holds both | Decided |
| [D15](#d15-files-are-grouped-by-what-a-reader-looks-for-and-there-are-fewer-of-them-decided) | Files are grouped by what a reader looks for, and there are fewer of them | Decided |
| [D16](#d16-rline-never-adapts-to-usql-decided) | rline never adapts to usql | Decided |
| [D17](#d17-an-error-is-a-constant-of-a-string-type-and-its-text-is-its-name-without-err-decided) | An error is a constant of a string type, and its text is its name without Err | Decided |
| [D18](#d18-the-terminal-code-builds-for-every-unix-system-but-aix-and-three-systems-are-tested-decided) | The terminal code builds for every Unix system but aix, and three systems are tested | Decided |
| [D19](#d19-the-library-needs-go-1250-and-the-linter-is-a-module-of-its-own-decided-amended-by-d40) | The library needs Go 1.25.0, and the linter is a module of its own | Decided. Amended by D40 |
| [D20](#d20-continuous-integration-runs-every-check-on-four-hosted-runners-with-the-go-that-gomod-names-decided-amended-by-d166) | Continuous integration runs every check on four hosted runners, with the Go that go.mod names | Decided. Amended by D166 |
| [D21](#d21-saving-the-history-never-makes-the-file-shorter-and-the-file-is-created-0600-decided-amends-d10) | Saving the history never makes the file shorter, and the file is created 0600 | Decided. Amends D10 |
| [D22](#d22-the-completion-file-is-named-compgo-decided) | The completion file is named comp.go | Decided |
| [D23](#d23-color-is-the-ansi-package-and-the-line-editor-and-the-text-under-it-are-internal-packages-decided) | Color is the ansi package, and the line editor and the text under it are internal packages | Decided |
| [D24](#d24-the-recorded-color-and-sgr-cases-of-10b07d6-are-discarded-decided) | The recorded color and SGR cases of 10b07d6 are discarded | Decided |
| [D25](#d25-ansicodergba-keeps-its-named-results-decided) | ansi.Code.RGBA keeps its named results | Decided |
| [D26](#d26-every-switch-is-named-for-what-it-turns-on-decided) | Every switch is named for what it turns on | Decided |
| [D27](#d27-each-options-parameter-names-the-field-it-sets-decided) | Each option's parameter names the field it sets | Decided |
| [D28](#d28-the-stream-options-are-withstdin-withstdout-and-withstderr-decided) | The stream options are WithStdin, WithStdout and WithStderr | Decided |
| [D29](#d29-a-deferred-close-of-a-file-opened-for-reading-is-not-checked-decided) | A deferred close of a file opened for reading is not checked | Decided |
| [D30](#d30-the-terminal-types-are-named-tty-keydecoder-and-term-decided) | The terminal types are named tty, keyDecoder and term | Decided |
| [D31](#d31-the-checks-cover-every-system-that-the-go-toolchain-lists-decided-amended-by-d60) | The checks cover every system that the Go toolchain lists | Decided. Amended by D60 |
| [D32](#d32-four-gaps-in-the-checks-are-left-on-purpose-decided) | Four gaps in the checks are left on purpose | Decided |
| [D33](#d33-real-terminals-are-tested-on-a-private-compositor-never-on-the-desktop-decided) | Real terminals are tested on a private compositor, never on the desktop | Decided |
| [D34](#d34-the-test-suite-is-designed-as-seven-layers-decided) | The test suite is designed as seven layers | Decided |
| [D35](#d35-usqls-readline-label-is-the-queue-that-rline-plans-against-decided-amended-by-d97) | usql's readline label is the queue that rline plans against | Decided. Amended by D97 |
| [D36](#d36-rline-is-set-up-for-coding-agents-as-every-xo-repository-is-decided) | rline is set up for coding agents as every xo repository is | Decided |
| [D37](#d37-each-example-program-is-a-folder-under-_examples-decided) | Each example program is a folder under _examples | Decided |
| [D38](#d38-the-first-release-is-v010-and-no-gomod-in-it-has-a-replace-directive-decided) | The first release is v0.1.0, and no go.mod in it has a replace directive | Decided |
| [D39](#d39-rline-reads-inputrc-files-with-githubcomxoinputrc-its-third-dependency-decided-amends-d7) | rline reads inputrc files with github.com/xo/inputrc, its third dependency | Decided. Amends D7 |
| [D40](#d40-go-1250-stays-the-minimum-until-rline-needs-a-feature-of-a-later-go-decided-amends-d19) | Go 1.25.0 stays the minimum until rline needs a feature of a later Go | Decided. Amends D19 |
| [D41](#d41-the-default-key-bindings-are-gnu-readlines-as-githubcomxoinputrc-gives-them-decided) | The default key bindings are GNU readline's, as github.com/xo/inputrc gives them | Decided |
| [D42](#d42-the-decoder-keeps-ctrl-h-and-the-backspace-key-apart-decided) | The decoder keeps Ctrl-H and the Backspace key apart | Decided |
| [D43](#d43-key-bindings-arrive-in-seven-phases-from-a-command-table-to-vi-modes-decided-amended-by-d44-and-d46) | Key bindings arrive in seven phases, from a command table to vi modes | Decided. Amended by D44 and D46 |
| [D44](#d44-key-handling-follows-gnu-readline-only-and-isoclines-key-behaviour-waits-decided-amends-d43-amended-by-d45) | Key handling follows GNU readline only, and isocline's key behaviour waits | Decided. Amends D43, amended by D45 |
| [D45](#d45-readlines-keys-commands-completion-and-search-are-checked-against-gnu-readline-and-rlines-renderer-and-features-stay-decided-amends-d13-and-d44-amended-by-d51) | readline's keys, commands, completion and search are checked against GNU readline, and rline's renderer and features stay | Decided. Amends D13 and D44, amended by D51 |
| [D46](#d46-the-readline-work-records-against-readline-83-treats-esc-as-a-prefix-and-starts-with-the-whole-emacs-command-set-decided-amends-d43-amended-by-d143-d159-and-d165) | The readline work records against readline 8.3, treats Esc as a prefix, and starts with the whole emacs command set | Decided. Amends D43, amended by D143, D159 and D165 |
| [D47](#d47-the-readline-commands-are-written-from-readlines-manual-and-recordings-never-from-its-c-decided) | The readline commands are written from readline's manual and recordings, never from its C | Decided |
| [D48](#d48-a-session-gives-the-terminal-to-another-program-with-release-and-watches-the-stop-signals-only-in-raw-mode-decided-amended-by-d170) | A Session gives the terminal to another program with Release, and watches the stop signals only in raw mode | Decided. Amended by D170 |
| [D49](#d49-the-style-names-start-with-rline--and-not-with-ic--decided) | The style names start with rline- and not with ic- | Decided |
| [D50](#d50-a-program-asks-for-the-users-inputrc-with-withuserinputrc-and-notices-lists-what-rline-does-not-support-decided-amended-by-d104) | A program asks for the user's inputrc with WithUserInputrc, and Notices lists what rline does not support | Decided. Amended by D104 |
| [D51](#d51-isoclines-completion-menu-comes-back-as-the-command-rline-menu-complete-and-withcompletionmenu-binds-tab-to-it-decided-amends-d45-amended-by-d130) | isocline's completion menu comes back as the command rline-menu-complete, and WithCompletionMenu binds Tab to it | Decided. Amends D45, amended by D130 |
| [D52](#d52-withkeepinterrupted-leaves-a-line-that-ctrl-c-gave-up-on-the-screen-decided-amended-by-d119-and-d122) | WithKeepInterrupted leaves a line that Ctrl-C gave up on the screen | Decided. Amended by D119 and D122 |
| [D53](#d53-the-prompt-marks-vis-modes-as-readline-does-from-the-variables-of-an-inputrc-file-decided) | The prompt marks vi's modes as readline does, from the variables of an inputrc file | Decided |
| [D54](#d54-the-session-log-is-a-logslog-handler-decided) | The session log is a log/slog handler | Decided |
| [D55](#d55-rline-adopts-githubcomxoterminfo-and-takes-the-terminals-sequences-from-it-where-it-makes-sense-decided-amends-d7) | rline adopts github.com/xo/terminfo, and takes the terminal's sequences from it where it makes sense | Decided. Amends D7 |
| [D56](#d56-completionadd-replaces-the-word-it-was-given-and-a-single-completion-gets-a-space-decided) | Completion.Add replaces the word it was given, and a single completion gets a space | Decided |
| [D57](#d57-a-session-passes-bytes-through-unchanged-when-its-output-is-not-a-terminal-decided) | A Session passes bytes through unchanged when its output is not a terminal | Decided |
| [D58](#d58-a-program-registers-commands-of-its-own-as-readlines-rl_add_defun-does-decided) | A program registers commands of its own, as readline's rl_add_defun does | Decided |
| [D59](#d59-the-decoder-reads-esc--and-esc-o-as-readline-does-with-no-eterm-form-decided) | The decoder reads ESC ? and ESC o as readline does, with no Eterm form | Decided |
| [D60](#d60-the-checks-cover-a-chosen-set-of-systems-and-terminals-not-every-pair-the-toolchain-lists-decided-amends-d31) | The checks cover a chosen set of systems and terminals, not every pair the toolchain lists | Decided. Amends D31 |
| [D61](#d61-a-session-has-no-getters-for-what-it-was-given-and-withcontinues-parameter-names-its-field-decided) | A Session has no getters for what it was given, and WithContinue's parameter names its field | Decided |
| [D62](#d62-rline-supports-windows-11-and-tests-nothing-older-on-windows-decided-amends-d6-and-d9) | rline supports Windows 11 and tests nothing older on Windows | Decided. Amends D6 and D9 |
| [D63](#d63-the-session-log-gives-a-handler-fixed-messages-bytes-at-debug-level-and-lines-at-info-level-decided) | The session log gives a handler fixed messages, bytes at debug level and lines at info level | Decided |
| [D64](#d64-a-programs-command-is-a-command-that-gets-a-line-and-its-name-cannot-be-one-that-readline-or-rline-has-decided) | A program's command is a Command that gets a Line, and its name cannot be one that readline or rline has | Decided |
| [D65](#d65-rline-takes-the-colors-of-the-active-region-from-terminfo-and-moves-none-of-isoclines-sequences-decided-amended-by-d66) | rline takes the colors of the active region from terminfo, and moves none of isocline's sequences | Decided. Amended by D66 |
| [D66](#d66-rline-keeps-what-is-typed-ahead-and-reads-a-paste-in-bracketed-paste-mode-as-readline-does-decided-amends-d65-amended-by-d107-and-d119) | rline keeps what is typed ahead, and reads a paste in bracketed paste mode, as readline does | Decided. Amends D65, amended by D107 and D119 |
| [D67](#d67-rline-reads-every-history-line-draws-nothing-while-keys-wait-and-draws-the-prompt-as-plain-text-after-the-programs-output-decided-amended-by-d125) | rline reads every history line, draws nothing while keys wait, and draws the prompt as plain text after the program's output | Decided. Amended by D125 |
| [D68](#d68-the-port-of-isocline-is-done-and-rline-no-longer-keeps-the-behavior-of-the-c-decided-amends-d4-amended-by-d113) | The port of isocline is done, and rline no longer keeps the behavior of the C | Decided. Amends D4, amended by D113 |
| [D69](#d69-rline-removes-isoclines-file-name-completer-decided) | rline removes isocline's file name completer | Decided |
| [D70](#d70-sessionpushinput-gives-the-session-input-that-something-else-read-from-the-terminal-decided) | Session.PushInput gives the Session input that something else read from the terminal | Decided |
| [D71](#d71-the-prompt-follows-readlines-markers-for-text-that-takes-no-width-and-its-rules-for-a-prompt-of-several-lines-decided) | The prompt follows readline's markers for text that takes no width, and its rules for a prompt of several lines | Decided |
| [D72](#d72-the-program-can-keep-every-copy-of-a-line-in-the-history-and-can-keep-the-history-itself-decided-amended-by-d99-and-d159) | The program can keep every copy of a line in the history, and can keep the history itself | Decided. Amended by D99 and D159 |
| [D73](#d73-readlinewith-starts-the-line-with-text-decided) | ReadLineWith starts the line with text | Decided |
| [D74](#d74-readline-leaves-the-cursor-on-the-line-at-the-end-of-the-input-decided-amended-by-d78) | ReadLine leaves the cursor on the line at the end of the input | Decided. Amended by D78 |
| [D75](#d75-a-completer-can-keep-the-order-of-its-completions-decided) | A completer can keep the order of its completions | Decided |
| [D76](#d76-a-program-can-change-the-bindings-and-the-variables-while-the-session-runs-decided) | A program can change the bindings and the variables while the Session runs | Decided |
| [D77](#d77-parseandbind-applies-one-line-of-an-inputrc-file-decided) | ParseAndBind applies one line of an inputrc file | Decided |
| [D78](#d78-with-bracketed-paste-on-the-end-of-the-input-moves-below-the-line-decided-amends-d74) | With bracketed paste on, the end of the input moves below the line | Decided. Amends D74 |
| [D79](#d79-withterminal-takes-the-terminal-from-the-program-decided-amended-by-d115-d155-and-d158) | WithTerminal takes the terminal from the program | Decided. Amended by D115, D155 and D158 |
| [D80](#d80-a-program-command-can-run-another-command-and-complete-with-a-completer-of-its-own-decided) | A program command can run another command, and complete with a completer of its own | Decided |
| [D81](#d81-a-program-command-can-have-the-terminal-while-it-runs-decided) | A program command can have the terminal while it runs | Decided |
| [D82](#d82-a-program-command-sees-the-mark-and-whether-a-count-was-typed-decided) | A program command sees the mark and whether a count was typed | Decided |
| [D83](#d83-a-program-command-can-kill-text-onto-the-kill-ring-decided) | A program command can kill text onto the kill ring | Decided |
| [D84](#d84-a-queued-command-sees-the-command-before-the-programs-and-a-list-comes-after-the-typed-line-decided-amended-by-d92) | A queued command sees the command before the program's, and a list comes after the typed line | Decided. Amended by D92 |
| [D85](#d85-a-program-command-can-print-below-the-line-and-can-finish-the-line-and-have-the-terminal-decided) | A program command can print below the line, and can finish the line and have the terminal | Decided |
| [D86](#d86-withwrapmark-turns-off-the-mark-at-the-end-of-a-row-that-wraps-decided-amended-by-d91) | WithWrapMark turns off the mark at the end of a row that wraps | Decided. Amended by D91 |
| [D87](#d87-runatprompt-runs-work-at-the-prompt-decided-amended-by-d93-and-d94) | RunAtPrompt runs work at the prompt | Decided. Amended by D93 and D94 |
| [D88](#d88-raw-mode-reads-the-terminals-settings-each-time-decided) | Raw mode reads the terminal's settings each time | Decided |
| [D89](#d89-the-end-of-a-line-draws-nothing-more-when-the-line-is-drawn-as-it-stands-decided-amended-by-d119) | The end of a line draws nothing more when the line is drawn as it stands | Decided. Amended by D119 |
| [D90](#d90-the-prompt-is-written-once-and-a-draw-moves-past-it-decided) | The prompt is written once, and a draw moves past it | Decided |
| [D91](#d91-without-the-wrap-mark-rows-follow-readlines-layout-decided-amends-d86) | Without the wrap mark, rows follow readline's layout | Decided. Amends D86 |
| [D92](#d92-a-queued-completion-counts-only-a-press-of-the-same-command-decided-amends-d84) | A queued completion counts only a press of the same command | Decided. Amends D84 |
| [D93](#d93-bash-runs-a-trap-at-the-prompt-only-for-the-signals-that-readline-catches-decided-amends-d87) | bash runs a trap at the prompt only for the signals that readline catches | Decided. Amends D87 |
| [D94](#d94-runatprompt-can-end-the-line-decided-amends-d87) | RunAtPrompt can end the line | Decided. Amends D87 |
| [D95](#d95-rline-compiles-for-wasi-preview-2-with-tinygo-decided-amended-by-d115) | rline compiles for WASI preview 2 with TinyGo | Decided. Amended by D115 |
| [D96](#d96-each-row-after-a-newline-can-have-its-own-prompt-decided) | Each row after a newline can have its own prompt | Decided |
| [D97](#d97-docsbacklogmd-is-the-queue-for-rline-fed-by-requests-from-usql-and-other-sessions-decided-amends-d35) | docs/BACKLOG.md is the queue for rline, fed by requests from usql and other sessions | Decided. Amends D35 |
| [D98](#d98-rline-waits-for-the-rest-of-a-key-sequence-as-readline-does-decided-amended-by-d109) | rline waits for the rest of a key sequence as readline does | Decided. Amended by D109 |
| [D99](#d99-the-history-leaves-lines-out-as-bashs-histcontrol-and-histignore-do-and-its-file-has-a-limit-of-its-own-decided-amends-d72-amended-by-d103-and-d159) | The history leaves lines out as bash's HISTCONTROL and HISTIGNORE do, and its file has a limit of its own | Decided. Amends D72, amended by D103 and D159 |
| [D100](#d100-withinputrclines-applies-lines-of-an-inputrc-file-after-the-users-file-decided-amended-by-d104) | WithInputrcLines applies lines of an inputrc file after the user's file | Decided. Amended by D104 |
| [D101](#d101-the-module-githubcomxorlineconfig-holds-the-history-and-editor-stanzas-that-usql-and-hail-share-decided-amended-by-d102-d106-and-d145) | The module github.com/xo/rline/config holds the history and editor stanzas that usql and hail share | Decided. Amended by D102, D106 and D145 |
| [D102](#d102-editorvi-gives-set-editing-mode-vi-before-editorbindings-and-after-them-decided-amends-d101) | editor.vi gives set editing-mode vi before editor.bindings and after them | Decided. Amends D101 |
| [D103](#d103-with-withhistorycontrol-readline-keeps-every-line-that-is-not-empty-decided-amends-d99) | With WithHistoryControl, ReadLine keeps every line that is not empty | Decided. Amends D99 |
| [D104](#d104-each-line-of-the-inputrc-file-that-cannot-be-parsed-is-a-notice-in-the-form-of-readline-decided-amends-d50-and-d100-amended-by-d108) | Each line of the inputrc file that cannot be parsed is a notice in the form of readline | Decided. Amends D50 and D100, amended by D108 |
| [D105](#d105-each-save-of-the-history-removes-the-temporary-files-that-rline-left-beside-it-decided) | Each save of the history removes the temporary files that rline left beside it | Decided |
| [D106](#d106-historyignore-applies-through-the-matcher-of-hail-at-a-pseudo-version-decided-amends-d101) | history.ignore applies, through the matcher of hail at a pseudo-version | Decided. Amends D101 |
| [D107](#d107-rline-draws-the-active-region-as-readline-83-does-decided-amends-d66) | rline draws the active region as readline 8.3 does | Decided. Amends D66 |
| [D108](#d108-rline-uses-inputrc-v0110-and-each-notice-of-a-line-at-fault-has-the-words-of-readline-decided-amends-d104-amended-by-d109) | rline uses inputrc v0.11.0, and each notice of a line at fault has the words of readline | Decided. Amends D104, amended by D109 |
| [D109](#d109-rline-uses-inputrc-v0112-and-takes-the-value-of-each-variable-from-it-decided-amends-d98-and-d108-amended-by-d129) | rline uses inputrc v0.11.2, and takes the value of each variable from it | Decided. Amends D98 and D108, amended by D129 |
| [D110](#d110-tty-status-rings-the-bell-on-every-unix-system-as-bash-does-on-linux-amd64-decided) | tty-status rings the bell on every Unix system, as bash does on Linux amd64 | Decided |
| [D111](#d111-each-byte-from-a-terminal-that-does-not-send-utf-8-is-one-character-decided) | Each byte from a terminal that does not send UTF-8 is one character | Decided |
| [D112](#d112-rline-follows-readline-in-the-c-and-posix-locales-and-with-convert-meta-and-output-meta-decided) | rline follows readline in the C and POSIX locales, and with convert-meta and output-meta | Decided |
| [D113](#d113-bash-53-on-linux-amd64-is-the-primary-oracle-and-rline-behaves-the-same-on-every-unix-system-decided-amends-d68-amended-by-d158) | bash 5.3 on Linux amd64 is the primary oracle, and rline behaves the same on every Unix system | Decided. Amends D68, amended by D158 |
| [D114](#d114-what-rline-keeps-and-changes-on-macos-under-d113-decided) | What rline keeps and changes on macOS under D113 | Decided |
| [D115](#d115-ci-builds-the-bash-example-with-tinygo-for-js-wasip1-and-wasip2-decided-amends-d79-and-d95) | CI builds the bash example with TinyGo for js, wasip1 and wasip2 | Decided. Amends D79 and D95 |
| [D116](#d116-a-brace-inside-quotes-does-not-count-when-braces-are-matched-as-in-readline-decided-amended-by-d117) | A brace inside quotes does not count when braces are matched, as in readline | Decided. Amended by D117 |
| [D117](#d117-a-closing-brace-goes-with-the-nearest-open-brace-of-its-own-kind-as-in-readline-decided-amends-d116) | A closing brace goes with the nearest open brace of its own kind, as in readline | Decided. Amends D116 |
| [D118](#d118-a-step-back-over-bytes-that-are-not-utf-8-goes-as-far-as-readline-goes-decided) | A step back over bytes that are not UTF-8 goes as far as readline goes | Decided |
| [D119](#d119-rline-edits-on-a-dumb-terminal-as-readline-does-decided-amends-d52-d66-and-d89-amended-by-d122-d123-d131-d139-and-d147) | rline edits on a dumb terminal as readline does | Decided. Amends D52, D66 and D89, amended by D122, D123, D131, D139 and D147 |
| [D120](#d120-a-session-that-does-not-edit-writes-nothing-of-its-own-decided) | A session that does not edit writes nothing of its own | Decided |
| [D121](#d121-withmanualinterruptnewline-leaves-the-newline-after-ctrl-c-to-the-program-decided-amended-by-d122) | WithManualInterruptNewline leaves the newline after Ctrl-C to the program | Decided. Amended by D122 |
| [D122](#d122-ctrl-c-leaves-the-line-on-the-screen-as-bash-does-decided-amends-d52-d119-and-d121-amended-by-d134) | Ctrl-C leaves the line on the screen as bash does | Decided. Amends D52, D119 and D121, amended by D134 |
| [D123](#d123-rline-edits-with-escape-sequences-when-terminfo-has-no-entry-for-term-decided-amends-d119-amended-by-d124) | rline edits with escape sequences when terminfo has no entry for TERM | Decided. Amends D119, amended by D124 |
| [D124](#d124-rline-edits-with-escape-sequences-when-the-terminfo-entry-cannot-move-the-cursor-up-decided-amends-d123) | rline edits with escape sequences when the terminfo entry cannot move the cursor up | Decided. Amends D123 |
| [D125](#d125-rline-draws-once-when-no-keys-wait-where-bash-draws-after-some-steps-decided-amends-d67-amended-by-d147-and-d164) | rline draws once when no keys wait, where bash draws after some steps | Decided. Amends D67, amended by D147 and D164 |
| [D126](#d126-horizontal-scroll-mode-draws-the-line-in-one-row-that-scrolls-sideways-with-escape-sequences-decided-amended-by-d131-d132-d138-and-d139) | horizontal-scroll-mode draws the line in one row that scrolls sideways, with escape sequences | Decided. Amended by D131, D132, D138 and D139 |
| [D127](#d127-a-completer-says-that-a-completion-names-a-directory-and-rline-marks-it-as-readline-does-decided-amended-by-d130) | A completer says that a completion names a directory, and rline marks it as readline does | Decided. Amended by D130 |
| [D128](#d128-a-highlighter-can-ask-how-the-line-changed-since-it-was-last-called-decided) | A highlighter can ask how the line changed since it was last called | Decided |
| [D129](#d129-rline-uses-inputrc-v0113-which-reads-an-empty-number-and-a-text-value-as-readline-does-decided-amends-d109) | rline uses inputrc v0.11.3, which reads an empty number and a text value as readline does | Decided. Amends D109 |
| [D130](#d130-isoclines-menu-shows-and-puts-in-the-mark-of-a-directory-decided-amends-d51-and-d127-amended-by-d133) | isocline's menu shows and puts in the mark of a directory | Decided. Amends D51 and D127, amended by D133 |
| [D131](#d131-a-tab-in-one-row-stops-where-bash-stops-it-and-the-margin-starts-again-after-a-list-decided-amends-d119-and-d126) | A tab in one row stops where bash stops it, and the margin starts again after a list | Decided. Amends D119 and D126 |
| [D132](#d132-the-row-of-horizontal-scroll-mode-stays-one-column-narrower-than-the-terminal-after-a-resize-decided-amends-d126) | The row of horizontal-scroll-mode stays one column narrower than the terminal after a resize | Decided. Amends D126 |
| [D133](#d133-isoclines-menu-puts-in-the-suffix-of-an-entry-as-menu-complete-does-decided-amends-d130) | isocline's menu puts in the suffix of an entry as menu-complete does | Decided. Amends D130 |
| [D134](#d134-the-question-before-a-list-goes-on-a-row-of-its-own-and-ctrl-c-goes-below-the-screen-as-bash-does-decided-amends-d122-amended-by-d136) | The question before a list goes on a row of its own, and Ctrl-C goes below the screen, as bash does | Decided. Amends D122, amended by D136 |
| [D135](#d135-a-session-recorded-on-windows-is-the-screen-of-the-console-after-each-step-decided-amends-d4) | A session recorded on Windows is the screen of the console after each step | Decided. Amends D4 |
| [D136](#d136-a-resize-while-the-question-before-a-list-waits-draws-the-line-over-the-question-as-bash-does-decided-amends-d134) | A resize while the question before a list waits draws the line over the question, as bash does | Decided. Amends D134 |
| [D137](#d137-after-a-raw-byte-above-0x7f-the-cursor-moves-right-by-writing-the-text-again-as-readline-does-decided) | After a raw byte above 0x7f, the cursor moves right by writing the text again, as readline does | Decided |
| [D138](#d138-in-a-locale-of-single-bytes-the-row-of-horizontal-scroll-mode-and-the-prompt-are-written-again-to-move-right-as-bash-does-decided-amends-d126) | In a locale of single bytes, the row of horizontal-scroll-mode and the prompt are written again to move right, as bash does | Decided. Amends D126 |
| [D139](#d139-in-one-row-a-line-that-goes-on-starts-a-row-of-its-own-as-bash-starts-ps2-decided-amends-d119-and-d126-amended-by-d143-d146-and-d162) | In one row, a line that goes on starts a row of its own, as bash starts PS2 | Decided. Amends D119 and D126, amended by D143, D146 and D162 |
| [D140](#d140-sessionpalette-gives-the-colors-that-rline-writes-and-ansipalettemono-when-color-is-off-decided-amended-by-d150) | Session.Palette gives the colors that rline writes, and ansi.PaletteMono when color is off | Decided. Amended by D150 |
| [D141](#d141-sessionset-changes-the-history-the-prompt-the-completer-and-the-highlighter-after-new-with-the-options-of-new-decided-amended-by-d145) | Session.Set changes the history, the prompt, the completer and the highlighter after New, with the options of New | Decided. Amended by D145 |
| [D142](#d142-without-horizontal-scroll-mode-rline-keeps-its-cursor-on-the-text-after-a-byte-above-0x7f-where-bash-does-not-decided) | Without horizontal-scroll-mode, rline keeps its cursor on the text after a byte above 0x7f, where bash does not | Decided |
| [D143](#d143-in-one-row-the-keys-stop-at-a-newline-that-enter-put-in-as-in-bash-decided-amends-d46-and-d139) | In one row, the keys stop at a newline that Enter put in, as in bash | Decided. Amends D46 and D139 |
| [D144](#d144-configstylesspeclanguage-gives-the-spec-of-a-capture-in-a-language-from-transitstyles-v080-decided) | config.Styles.SpecLanguage gives the spec of a capture in a language, from transit/styles v0.8.0 | Decided |
| [D145](#d145-confighistoryoptions-always-gives-the-options-of-historysize-historyfile_size-and-historyignore-decided-amends-d101-and-d141-amended-by-d159) | config.HistoryOptions always gives the options of history.size, history.file_size and history.ignore | Decided. Amends D101 and D141, amended by D159 |
| [D146](#d146-with-withcontinue-the-function-of-the-program-decides-whether-a-line-continuation-character-goes-on-and-withmultilineeol-sets-the-character-decided-amends-d139) | With WithContinue, the function of the program decides whether a line continuation character goes on, and WithMultilineEOL sets the character | Decided. Amends D139 |
| [D147](#d147-in-one-row-rline-draws-the-keys-that-came-at-once-before-each-key-that-does-not-type-a-character-as-bash-does-decided-amends-d119-and-d125-amended-by-d164) | In one row, rline draws the keys that came at once before each key that does not type a character, as bash does | Decided. Amends D119 and D125, amended by D164 |
| [D148](#d148-rline-keeps-only-finished-lines-in-its-history-where-bash-also-keeps-the-rows-of-a-line-that-goes-on-decided) | rline keeps only finished lines in its history, where bash also keeps the rows of a line that goes on | Decided |
| [D149](#d149-ansispecsgr-gives-the-escape-sequences-that-rline-writes-for-a-style-spec-and-the-words-of-a-spec-are-read-in-package-ansi-decided-amended-by-d150-and-d167) | ansi.SpecSGR gives the escape sequences that rline writes for a style spec, and the words of a spec are read in package ansi | Decided. Amended by D150 and D167 |
| [D150](#d150-on-palettemono-ansispecsgr-writes-bold-italic-underline-and-reverse-and-no-color-decided-amends-d140-and-d149) | On PaletteMono, ansi.SpecSGR writes bold, italic, underline and reverse, and no color | Decided. Amends D140 and D149 |
| [D151](#d151-the-module-githubcomxorlinetest-drives-rline-in-ghostty-web-in-headless-chrome-with-chromedp-decided-amends-d7-amended-by-d152-d153-and-d154) | The module github.com/xo/rline/test drives rline in ghostty-web, in headless Chrome with chromedp | Decided. Amends D7, amended by D152, D153 and D154 |
| [D152](#d152-rline-writes-a-carriage-return-in-front-of-each-newline-to-a-terminal-decided-amends-d151) | rline writes a carriage return in front of each newline to a Terminal | Decided. Amends D151 |
| [D153](#d153-the-bell-goes-to-the-writer-of-withstderr-decided-amends-d151) | The bell goes to the writer of WithStderr | Decided. Amends D151 |
| [D154](#d154-ci-runs-the-test-module-on-linux-amd64-and-a-missing-chrome-fails-it-there-decided-amends-d151) | CI runs the test module on linux-amd64, and a missing Chrome fails it there | Decided. Amends D151 |
| [D155](#d155-a-terminal-says-whether-it-reflows-and-one-that-does-not-gets-the-line-drawn-where-it-was-as-bash-draws-it-decided-amends-d79) | A Terminal says whether it reflows, and one that does not gets the line drawn where it was, as bash draws it | Decided. Amends D79 |
| [D156](#d156-rline-measures-each-grapheme-cluster-with-go-runewidth-as-tblfmt-does-decided) | rline measures each grapheme cluster with go-runewidth, as tblfmt does | Decided |
| [D157](#d157-rline-appends-to-the-history-file-under-a-lock-as-bash-appends-and-can-hint-from-the-history-as-fish-does-decided) | rline appends to the history file under a lock, as bash appends, and can hint from the history, as fish does | Decided |
| [D158](#d158-a-character-is-a-grapheme-cluster-and-a-terminal-can-say-that-it-adds-the-widths-of-the-code-points-decided-amends-d7-d79-and-d113) | A character is a grapheme cluster, and a Terminal can say that it adds the widths of the code points | Decided. Amends D7, D79 and D113 |
| [D159](#d159-rline-appends-each-line-to-the-history-file-under-a-lock-and-shows-a-hint-from-the-history-or-from-the-program-decided-amends-d46-d72-d99-and-d145-amended-by-d161-and-d163) | rline appends each line to the history file under a lock, and shows a hint from the history or from the program | Decided. Amends D46, D72, D99 and D145, amended by D161 and D163 |
| [D160](#d160-isocline-is-cloned-at-commit-8d6dc1e-and-a-corpus-of-the-c-is-recorded-only-with-a-program-built-from-that-commit-decided) | isocline is cloned at commit 8d6dc1e, and a corpus of the C is recorded only with a program built from that commit | Decided |
| [D161](#d161-a-write-waits-for-the-lock-of-the-history-file-in-the-queue-of-the-system-decided-amends-d159) | A write waits for the lock of the history file in the queue of the system | Decided. Amends D159 |
| [D162](#d162-in-vi-command-mode-enter-on-a-line-that-goes-on-puts-the-newline-at-the-end-of-the-line-decided-amends-d139) | In vi command mode, Enter on a line that goes on puts the newline at the end of the line | Decided. Amends D139 |
| [D163](#d163-the-hint-of-a-hinter-shows-after-any-key-that-leaves-the-cursor-at-the-end-of-the-line-as-fish-shows-its-suggestion-decided-amends-d159) | The hint of a hinter shows after any key that leaves the cursor at the end of the line, as fish shows its suggestion | Decided. Amends D159 |
| [D164](#d164-rline-draws-each-step-of-a-numeric-argument-as-bash-does-decided-amends-d125-and-d147) | rline draws each step of a numeric argument, as bash does | Decided. Amends D125 and D147 |
| [D165](#d165-on-a-terminal-that-draws-rows-the-prompt-of-a-non-incremental-search-goes-after-the-prompt-of-the-row-of-the-cursor-decided-amends-d46) | On a terminal that draws rows, the prompt of a non-incremental search goes after the prompt of the row of the cursor | Decided. Amends D46 |
| [D166](#d166-the-job-on-macos-cannot-fail-continuous-integration-decided-amends-d20-amended-by-d169) | The job on macOS cannot fail continuous integration | Decided. Amends D20, amended by D169 |
| [D167](#d167-on-eight-colors-bold-stays-on-while-the-text-color-is-bright-decided-amends-d149) | On eight colors, bold stays on while the text color is bright | Decided. Amends D149 |
| [D168](#d168-ctrl-c-at-a-password-gives-errinterrupted-decided-amends-d12-amended-by-d170) | Ctrl-C at a password gives ErrInterrupted | Decided. Amends D12, amended by D170 |
| [D169](#d169-the-workflow-for-macos-runs-on-an-intel-runner-decided-amends-d166) | The workflow for macOS runs on an Intel runner | Decided. Amends D166 |
| [D170](#d170-withhandledsignals-leaves-the-signals-that-a-program-handles-alone-decided-amends-d48-and-d168) | WithHandledSignals leaves the signals that a program handles alone | Decided. Amends D48 and D168 |

## Purpose

rline reads a line of text from a terminal, and gives the person who types
it editing, history, completion and colored output. It is written in Go,
with no cgo, and it links against no C library.

usql is the program that rline exists for, and usql reads its lines with
rline. D16 says that rline does not bend to fit usql's code. hail also uses
rline, on a terminal that a web page gives it (D79).

isocline was the reference for the port, and `isocline/` holds its C
source. The port is done, and readline 8.3 is now the reference for what
rline does (D68). `isocline/` is a separate git repository. This repository
ignores it and never writes inside it. It is a clone at commit `8d6dc1e`, from
which every corpus of the C was recorded (D160).

## Where it stands

Every module of isocline is ported or replaced on purpose. Nothing of
`isocline.c` is translated, because its global state became a `Session` that
a program makes (D11). [PORT.md](PORT.md) gives the state of each module,
and each place where the port does something different from the C.

The port is checked against the C. A probe program links the C code and
records what it answers for a fixed set of inputs, and the Go code must give
the same answers. About 130,000 recorded calls are in the corpora. Sessions
recorded from the C demo under a pseudo-terminal test the whole program on
Linux and macOS. [TESTING.md](TESTING.md) holds the design of the test
suite, and [LESSONS.md](LESSONS.md) holds what the tests taught.

Linux, macOS and Windows are tested, and a person drove the editor by hand
on each. FreeBSD, NetBSD and OmniOS pass the suite. OpenBSD, Dragonfly and
Solaris compile and are not tested. [PLATFORMS.md](PLATFORMS.md) gives the detail and the checks.

The API is shaped for Go and not translated from C. `New` returns a
`Prompt`, which holds a `Session` that reads lines and a `MarkupWriter` that
writes styled output (D14). `ReadLine` answers `ErrInterrupted` for Ctrl-C
(D13). [PORT.md](PORT.md) lists each place where rline departs from the C.

## Direction

The work comes from [BACKLOG.md](BACKLOG.md), which D97 makes the queue.
usql, hail and other programs send their requests there, and the maintainer
approves each one before it is built. A request that changes what rline does
gets a decision in this document.

usql requires rline v0.15.2. On 2026-11-30 the usql session said that
nothing in usql waits on rline. The needs that this section listed in
September are met:

1. The first row of a line starts where the program's output left the
   cursor (D67, usql issue 215).
2. `Release` gives the terminal to a child process, such as a pager, and
   takes it back (D48, usql issue 508). The usql session checked 508 again
   on 2026-11-30 and did not see the fault.
3. A focus notification from the terminal is no longer read as a key, and
   a password does not reach the session log on a system with no no-echo
   mode.

usql issue 478 asked a `Session` to say which completer and highlighter it
holds. rline has no such method, and usql has not asked for it again.
[USQL.md](USQL.md) holds the detail of each usql issue.

readline 8.3 is the reference for what rline does (D68), and the commands
are written from its manual and recordings (D47). bash 5.3 on Linux amd64
is the primary oracle, and rline behaves the same on every Unix system
(D113). On 2026-11-30 the maintainer decided
the choices that the backlog waited on, and asked for as much of the backlog
to be cleared as can be done. Some items still wait on the maintainer, on a
person who looks at a real terminal, or on a Windows host. The open questions
below hold what is still for the maintainer to decide.

## Decisions

### D1. The port is one Go package named rline. Decided. Amended by D8.

Commits: `39330c6` (2026-09-19).

The maintainer's first commit states this as a settled decision:

The port is one Go package named `rline`. Each C module becomes one or more
files in that package. The C headers contain a cycle, because `attr.c` includes
`term.h` and `term.h` includes `attr.h`. One Go package removes that cycle.

Reason: the cycle in the C headers.

### D2. The port does not use cgo at any stage. Decided.

Commits: `39330c6` (2026-09-19).

The maintainer's first commit states this as a settled decision:

The port does not use cgo at any stage. cgo is the Go facility that calls C
code. An earlier plan built a cgo binding layer first, to get a reference to
compare against. We dropped that step for two reasons. The binding code gets
discarded at the end. The completion and highlight callbacks cost real work to
pass across the boundary.

### D3. A C module is the unit of work, and the modules are ported from the leaves up. Decided.

Commits: `39330c6` (2026-09-19).

A module is the unit of work, not a function. isocline passes its own allocator
into most structures, as the type `alloc_t`. A module keeps that ownership in
one place, so a module ports cleanly and a single function does not.

The maintainer's first commit also sets the order: "The C headers give an
acyclic order. Port the modules from the leaves up." The order and the state
of each module are in "Port order" in [PORT.md](PORT.md).

### D4. Output recorded from the C build is the test corpus. Decided. Amended by D68 and D135.

Commits: `39330c6` (2026-09-19), `9aeab74` (2026-09-19), `2418caf`
(2026-09-19).

The maintainer's first commit sets the test method. The C code has no unit
tests, so the corpus comes from what the C code does: record its output, give
the Go port the same input, and compare the bytes. The same commit asks for
fuzz tests that compare the C and the Go on the same random input. `2418caf`
added that fuzz test for the escape decoder.

What was built differs in one way from the first plan. Most corpora come
from probe programs that call the C functions directly, rather than from
the demo alone. The demo still records whole sessions.

It follows that the port keeps the behavior of the C code even where that
behavior is wrong, because a fix fails the comparison. Each departure
carries a comment where the code makes it. "Test method" and "Known
departures from the C code" in [PORT.md](PORT.md) hold the method and the
list.

### D5. Each file derived from the C carries isocline's MIT notice. Decided.

Commits: `39330c6` (2026-09-19).

The maintainer's first commit states it:

isocline is MIT licensed, and the copyright belongs to Daan Leijen, 2021. Carry
that notice into the Go source files that derive from the C source.

What the code does is narrower. The package comments of `rline` and of `key`
carry the notice and say that it covers the package. `ansi`,
`internal/text` and `internal/editor` also derive from the C and carry no
notice, and the repository has no `LICENSE` file. [BACKLOG.md](BACKLOG.md)
holds this.

On 2026-11-30 the maintainer chose how to close the gap. The root holds a
`LICENSE` file with the MIT License for Kenneth Shaw, then isocline's notice
and a line that says it covers the code derived from isocline. The package
comments of `ansi`, `internal/text` and `internal/editor` carry isocline's
notice in the words that `key` uses.

### D6. rline runs on Linux, macOS and Windows, and on Windows in cmd.exe and PowerShell. Decided. Amended by D62.

Commits: `9aeab74` (2026-09-19), `231a976` (2026-09-19), `591b9d9`
(2026-09-19), `202866f` (2026-09-20).

`9aeab74` wrote the requirement into the plan: "rline must run on Linux,
macOS and Windows. On Windows it must work in both `cmd.exe` and
PowerShell." The maintainer then drove the editor by hand in `cmd.exe`, and
the sessions on a Mac and on a Windows machine ran the suite. No commit says
that the maintainer set the requirement, so it is proposed. "Which systems are
supported" and "Platforms" in [PLATFORMS.md](PLATFORMS.md) hold the detail.

Reason not recorded.

The maintainer accepted the decision on 2026-10-30.

### D7. Character width comes from go-runewidth, and the terminal settings from x/sys/unix. Decided. Amended by D39, D55, D151 and D158.

Commits: `51a1ffa` (2026-09-19), `52a9718` (2026-09-19), `b885bf8`
(2026-09-19).

The first plan asked the maintainer which package measures character width, as
its third open question. `52a9718` chose go-runewidth and did not port
`wcwidth.c`. The history does not record that the maintainer answered the
question. The old plan gave both dependencies in one paragraph:

The port takes two dependencies. `github.com/mattn/go-runewidth` measures
character width, in place of the table in `wcwidth.c`. `golang.org/x/sys/unix`
reads and writes the terminal settings, because the standard `syscall` package
does not name `TCSETSF` on Linux, so `termios` cannot be done there with the
standard library alone.

The two width tables disagreed for 3877 code points at `52a9718`, for 3870
with go-runewidth v0.0.31, and for 4870 with v0.0.34. `TestWidthDelta` holds
the disagreement in a committed file, so an upgrade of go-runewidth shows as
a changed file. Three parts of the disagreement are not settled. "The width
table" in [PORT.md](PORT.md) names them, and they are an open question below.

The maintainer accepted the decision on 2026-10-30.

### D8. The key codes are exported from their own package, key. Decided. Amends D1.

Commits: `b56d755` (2026-09-19).

The one exception is `key`, which holds the key codes from `tty.h`. A program
that binds keys or reads them names those codes, so they are exported from
their own package and read as `key.Up`, `key.CtrlA` and `key.F(5)`. `key`
imports nothing from `rline`, so it adds no cycle. Everything else stays
unexported in `rline` until `isocline.c` is ported and the public API is
decided.

No commit says that the maintainer chose it.

The maintainer accepted the decision on 2026-10-30.

### D9. The port writes escape sequences to the Windows console and carries none of the console emulation in term.c. Decided. Amended by D62.

Commits: `fd1c1e3` (2026-09-19), `b76e82a` (2026-09-19), `cc5a887`
(2026-09-19).

About 400 lines of `term.c` turn escape sequences into console calls, for a
console that cannot read escape sequences. The port writes escape sequences
on every system, and asks the console to read them when it enters raw mode.
`fd1c1e3` says that this was "a decision that had been arrived at rather
than taken". It drops consoles older than Windows 10, which the C still
supports, and the README now says that rline needs Windows 10 or later.
"Windows" in [PLATFORMS.md](PLATFORMS.md) holds the measurements.

Reason, from the old plan: two calls to `SetConsoleMode` replace the 400
lines, and a Windows 11 console measured with the flag off moved the cursor
correctly once the flag was on.

The maintainer accepted the decision on 2026-10-30.

### D10. The history file mode is left to the umask. Decided. Amended by D21.

Commits: `231ea07` (2026-09-19).

`231ea07` removed the owner only mode that the C code sets on the history
file. Its message says: "[The maintainer]'s call: the history is going to be
rewritten, so the general operation goes in now and the file mode gets figured
out then, rather than costing more time in a port." The file was then created
as `fopen` creates it, 0666 with the umask applied.

The finding stays whatever the mode is. The file holds every line the user
typed, which can include a password typed at the wrong prompt. On Windows the
protection comes from the access control list of the folder, and nothing in
this package sets it.

### D11. A program makes its own Session, and sets it up with options. Decided.

Commits: `73aaf21` (2026-09-19), `ea31d9d` (2026-09-19).

isocline keeps one environment in a process global, and every public
function reaches for it, so a program can have only one line reader and
cannot say which terminal it is on. `73aaf21` put that state in a value the
caller makes, with the settings passed as options when it is made rather
than switched afterwards. `ReadLine` answers `io.EOF` where the C answers a
null pointer, and reads a plain line when there is no terminal to edit on.
`ea31d9d` reshaped the API along a review by Gemini: "idiomatic Go over
isocline's shape". Item 12 of "Port order" in [PORT.md](PORT.md) holds the
detail.

Reason, from `73aaf21`: one global state means one reader per program, on a
terminal the program cannot choose.

The maintainer accepted the decision on 2026-10-30.

### D12. Password turns echo off and leaves line editing to the terminal. Decided. Amended by D168.

Commits: `1800cfb` (2026-09-19), `6158f9a` (2026-09-19).

isocline has no password read. `1800cfb` added `Password`, because usql
needs one and it cannot be built from outside the terminal layer. It first
read in raw mode. The maintainer noticed that the text was hidden but Ghostty
did not show its lock. `6158f9a` changed it to turn echo off and leave
canonical mode on, as `getpass` and `golang.org/x/term` do, after "the
reference [the maintainer] pointed at". A terminal guesses that a program
reads a password when echo is off and canonical mode is on.

The cost is that the terminal driver edits the line, and Ctrl-C raises an
interrupt as it does at every other password prompt. Where a terminal has no
such mode, `Password` reads in raw mode, and that path writes the password
into the session log. "A password reaches the session log on the systems
without no-echo" in [USQL.md](USQL.md) holds that fault.

### D13. Ctrl-C answers ErrInterrupted, and SetCompleter replaces the completer. Decided. Amended by D45.

Commits: `cfa18e7` (2026-09-19), `0af184b` (2026-09-19), `dc94e67`
(2026-09-20).

`0af184b` opens: "Two of the things usql needs, decided by [the maintainer]."
`ReadLine` answers `ErrInterrupted` for Ctrl-C and for Ctrl-G. The C clears
the line and hands back an empty string, which a caller cannot tell from Enter
on an empty line, and `editline.c:949` says so on purpose. Ctrl-D on an empty
line still answers `io.EOF`, and the two answers are kept apart: one says the
line was given up, the other that the input ended. `SetCompleter` replaces
the completer after the `Session` exists, because usql replaces it when a
connection opens.

This is the one place where the port departs from the C over a behavior
rather than a fault. "Ctrl-C now says so" in [USQL.md](USQL.md) holds the
detail.

### D14. A Session reads lines, a MarkupWriter writes markup, and a Prompt holds both. Decided.

Commits: `ed2fec9` (2026-09-19), `46b38c2` (2026-09-20), `bc51fd1`
(2026-09-20).

`ed2fec9` opens: "[The maintainer] asked for three types where there was one."
One type reads lines and writes plain text, one writes markup, and a `Prompt`
embeds the first and holds the second, so the reading methods are promoted.
`New` returns a `*Prompt`. `Prompt.Markup` never answers nil: a writer with
nowhere to write discards what it is given, so a caller never tests for
nil first.

Gemini asked twice to fold the `Session` into the `Prompt`. `bc51fd1` kept
the split, because "[The maintainer] chose the split explicitly". The first
reader type was named `Reader`, and `46b38c2` renamed it `Session`, because it
had `Write` and not `Read`. `bc51fd1` renamed `Writer` to `MarkupWriter`.

### D15. Files are grouped by what a reader looks for, and there are fewer of them. Decided.

Commits: `3de7496` (2026-09-19), `83f2d96` (2026-09-20), `cb29b19`
(2026-09-20).

`3de7496` opens: "[The maintainer] asked for fewer files and for Gemini's plan
on how." It took 79 files to 37. Several C files land in one Go file, and the
header of each file says which C files it came from. `83f2d96` made further
moves that the maintainer asked for, and wrote down the rule that Gemini gave
for where code goes. The fuzz test sits beside the unit tests in
`decoder_test.go` against Gemini's advice, "because [the maintainer] asked for
fewer files". "How files are organized" and "Where things live" in
[LAYOUT.md](LAYOUT.md) hold the rule and the list.

### D16. rline never adapts to usql. Decided.

Commits: `bfb70c8` (2026-09-20).

`bfb70c8` opens: "[The maintainer] set the direction: usql is meant to be a
blind consumer of a package that knows better, and it will adapt here once
this works." Where usql's current reader does something poorly, rline does it
well and usql comes to it. rline does not grow a second way to match what
usql has. So each method of usql's reader interface is read as something
usql has to do, not as a shape to fit. "What rline offers usql" in
[USQL.md](USQL.md) applies it.

### D17. An error is a constant of a string type, and its text is its name without Err. Decided.

Commits: `0d30caf` (2026-09-20), `8d60e21` (2026-09-20), `1747e62`
(2026-09-20).

`0d30caf` opens: "[The maintainer] prefers immutable error constants".
`8d60e21` opens: "[The maintainer]'s rule, applied to all six". The old plan
held the rule under "Error values are constants":

The errors this package returns are constants of a string type, following
`github.com/xo/tblfmt`, which the maintainer prefers and which this project
now shares:

    type Error string
    func (err Error) Error() string { return string(err) }
    const ErrClosed Error = "closed"

The text of each one is its own name with the `Err` prefix taken off, split
where a word starts and lowercased: `ErrClosed` reads "closed", `ErrNoSteps`
reads "no steps". So the words a caller prints and the identifier they looked
it up by are the same words, and neither can drift from the other. Context
belongs in the wrapping at the place the error is returned, which is where it
knows what was being attempted — `record_unix.go` names the session, and
`tty_other.go` says that it was reading keys.

That rule is a test rather than a convention. `TestErrorsAreConstants` derives
the text from the name rather than writing it out, so the check is the rule
and not a copy of the answer, and the capture package has the same check.

A `var` holding an error is writable by anything that can see it, including
another package. An error value that changes underneath a caller comparing
against it is a fault nobody looks for and nothing reports. A constant cannot
be reassigned, and the compiler says so rather than the program going wrong
at run time.

`errors.Is` still finds one through a wrap, because a string type is
comparable and `%w` keeps the chain. What a constant does not buy is safety
in comparing with `==`: a wrapped error is not equal to what it wraps
whatever its type, so `errors.Is` is still the way to ask, and
`TestErrorsAreConstants` says so where a reader will meet it.

Two things follow from the type comparing by value. Two errors with the same
text are the same error, so the test checks that none of them share text.
And a constant declared where the building platform does not read it is one
the linter reports, which is why `errUnsupported` lives in `tty_other.go`
under its own build tag rather than beside the rest.

The Windows terminal layer used to have its own `errNotATerminal` reading
"not a console". There is now one value for the one idea, and it reads "not a
terminal" everywhere. Nothing asserts the text.

### D18. The terminal code builds for every Unix system but aix, and three systems are tested. Decided.

Commits: `83f2d96` (2026-09-20), `1763b1c` (2026-09-20), `850107e`
(2026-09-20).

The maintainer asked whether "posix" is a synonym for "unix" here. `83f2d96`
measured it and widened the shared file to `unix && !aix`, with two small
files for the ioctl numbers of each family, and seven more systems compile.
The maintainer then ran FreeBSD, NetBSD and illumos as virtual machines, and
the suite passes on each. The plan says that compiling is not support, and it
names which systems are tested and which only compile. No commit says that the
maintainer chose to widen the tag. "Which systems are supported" in
[PLATFORMS.md](PLATFORMS.md) holds the measurements and DeepSeek's argument
against the change.

The maintainer accepted the decision on 2026-10-30.

### D19. The library needs Go 1.25.0, and the linter is a module of its own. Decided. Amended by D40.

Commits: `1763b1c` (2026-09-20).

The library asked for Go 1.27 only because golangci-lint did, and no
consumer builds the linter. go-runewidth asks for 1.23 and x/sys for 1.25.0.
`1763b1c` moved the linter to its own module under `tools/lint`, and
`tools/lint.sh` builds it and runs it from the root.

Reason, from `1763b1c`: FreeBSD ships Go 1.25, and the tree could not build
there before.

The maintainer confirmed this on 2026-10-11. `golang.org/x/sys` v0.48.0 and
later ask for Go 1.26, and the maintainer chose to stay on Go 1.25.0, so
`x/sys` stays at v0.47.0, the last release that asks for Go 1.25. The status
changed from Proposed to Decided then.

### D20. Continuous integration runs every check on four hosted runners, with the Go that go.mod names. Decided. Amended by D166.

Commits: `9cef5e4` (2026-09-20), `b9ab8ba` (2026-09-20).

The runners are Linux on amd64 and arm64, Windows on amd64 and macOS on
arm64. The job installs the Go that `go.mod` asks for, not the newest. On
Windows it skips `TestGoldenSetIsPresent` alone, not its package.
"Continuous integration" in [PLATFORMS.md](PLATFORMS.md) holds the detail.

Reason, from `9cef5e4`: "a library that builds only with the newest Go is
one its consumers cannot use".

The maintainer accepted the decision on 2026-10-30.

### D21. Saving the history never makes the file shorter, and the file is created 0600. Decided. Amends D10.

Commits: `e19767f` (2026-09-20).

The maintainer asked whether saving truncates the file and writes over it. It
did: a line that cannot be read stopped the load, and the next save wrote the
shorter list over the whole file. `e19767f` made two changes that answer
that. Saving is refused when the file was not read in full. Saving writes a
temporary file beside the history file and renames it over the old one.

The same commit also set the mode: `DefaultHistoryFileMode` is 0600, and
`WithHistoryFileMode` changes it. That reverses D10, and no commit says that
the maintainer chose to reverse it. The comment above `history.save` in
`history.go` and the departure in "Known departures from the C code" in
[PORT.md](PORT.md) still describe D10. The status of the mode is an open
question below.

The maintainer accepted the decision on 2026-10-30.

### D22. The completion file is named comp.go. Decided.

Commits: `a474a27` (2026-09-20).

`complete.go` can be read as the finished part rather than the part that
completes. Gemini and DeepSeek both preferred `completion.go`. `a474a27`
says: "the name is [the maintainer]'s call and this is the name [they] asked
for."

### D23. Color is the ansi package, and the line editor and the text under it are internal packages. Decided.

Commits: `0233416` (2026-09-20), `ec5f9c3` (2026-09-20), `d91288c`
(2026-09-20).

A color, and the reduction of a color to what a terminal can show, needs
nothing else from rline, so it is the public package `ansi`. The line being
edited is `internal/editor`, and the bytes under it are `internal/text`.
Both are internal on purpose. The editor exports 42 members, 14 of them
fields that other code writes directly. Under a public path they become an
API frozen by the first tagged release. "Where things live" in
[LAYOUT.md](LAYOUT.md) holds the reasoning.

Reason, from `d91288c`: a type that must export 42 members is a struct that
was moved, not a boundary that was drawn. If the fields become methods and
the count falls under about fifteen, the package can be made public.

The maintainer accepted the decision on 2026-10-30.

### D24. The recorded color and SGR cases of 10b07d6 are discarded. Decided.

Commits: `10b07d6` (2026-09-20), `779fca4` (2026-09-20).

`779fca4` reverts `10b07d6` "on [the maintainer]'s instruction to discard it".
Its message says the work was good, and that the instruction which produced it
reached the wrong session, so it is "a decision about where work is done
rather than about the work". One finding from it stays: the tag parser
changes a value before the decimal scan in `ansi` sees it, so a recording
cannot replace `names_test.go` for that half.

### D25. ansi.Code.RGBA keeps its named results. Decided.

Commits: `4311130` (2026-09-20).

`4311130` removed two named results that did no work. `ansi.Code.RGBA` keeps
`(r, g, b, a uint32)` "on [the maintainer]'s call", because
`image/color.Color` declares the method with those names, and four bare
`uint32` values do not say which is which. The reason is written above the
method.

### D26. Every switch is named for what it turns on. Decided.

Commits: `ea31d9d` (2026-09-19), `64d0004` (2026-09-20).

`ea31d9d` made the options positive, such as `WithColor(bool)` in place of a
name for turning color off, after a review by Gemini. `64d0004` did the same
for the fields and for three switches that are not options, and `New` sets
them all true in one block. It removed `WithHighlighting`, because a nil
highlighter already says that. A caller turns highlighting off with
`WithHighlighter(nil)`. "Tests that pass without checking anything" in
[LESSONS.md](LESSONS.md) records what the change broke in the tests.

Reason, from `64d0004`: a negative name makes every read a double negative,
and its zero value hides a default.

The maintainer accepted the decision on 2026-10-30.

### D27. Each option's parameter names the field it sets. Decided.

Commits: `64834d1` (2026-09-20).

`64834d1` says this "was [the maintainer]'s own example: `WithColor(color
bool)` setting `c.color = color`". Five fields took the names of their options
to allow it. Two parameters keep other names, and the commit says why.
`WithHistoryFile` takes `name`, as `os.Open` does. `WithContinue` takes `fn`,
because its field is `isIncomplete` and the two mean opposite things. The name
of `WithContinue` is an open question below.

### D28. The stream options are WithStdin, WithStdout and WithStderr. Decided.

Commits: `64834d1` (2026-09-20).

The options were `WithInput`, `WithOutput` and `WithStderr`, which match no
convention. `os/exec.Cmd`, `x/crypto/ssh.Session` and
`chzyer/readline.Config` use `Stdin`, `Stdout` and `Stderr` for any reader
or writer. Neither name promises a real standard stream or a file
descriptor. `WithStdin` looks for a descriptor, because editing needs a
terminal.

Reason, from `64834d1`: the third option was already `Stderr`, and nothing
was going to rename it.

The maintainer accepted the decision on 2026-10-30.

### D29. A deferred close of a file opened for reading is not checked. Decided.

Commits: `72a77ac` (2026-09-20).

`.golangci.yml` excludes `(*os.File).Close` from errcheck, and the reason is
written beside it. The read has already succeeded or failed, and the close
cannot change either. errcheck cannot limit the exclusion to deferred calls,
so an unchecked close of a file opened for writing passes too. `history.go`
checks its own write close for that reason.

The maintainer accepted the decision on 2026-10-30.

### D30. The terminal types are named tty, keyDecoder and term. Decided.

Commits: `d08ea9a` (2026-09-21).

The type that held the file descriptor and the terminal settings is `tty`.
The type that decodes escape sequences into keys, and runs with no device at
all, is `keyDecoder`. `term` writes to the terminal. The files follow the
types. "The terminal types are named for what they are" in
[LAYOUT.md](LAYOUT.md) holds the detail.

The maintainer accepted the decision on 2026-10-30.

### D31. The checks cover every system that the Go toolchain lists. Decided. Amended by D60.

Commits: `83f2d96` (2026-09-20), `b89a07f` (2026-09-23), `4121b01`
(2026-09-23).

`go vet` runs for every pair that `go tool dist list` gives, 47 pairs over
15 systems, and the loop reports a pair it cannot ask rather than skipping
it. The linter runs for linux, darwin and windows. "Checks", "Verifying with
a list" and "The linter only ever looked at this machine" in
[PLATFORMS.md](PLATFORMS.md) hold the reasons. The models asked about the
loop think it is too much, and [TESTING.md](TESTING.md) says that the choice
is the maintainer's. It is an open question below.

Reason, from `b89a07f`: a hand-written list missed five systems, and a loop
cannot report on what it was not given.

The maintainer accepted the decision on 2026-10-30.

### D32. Four gaps in the checks are left on purpose. Decided.

Commits: `b89a07f` (2026-09-23).

The flush on entering raw mode is tested on two systems of the seven that
compile it. `capture.OpenPTY` is not widened to all of Unix, because nobody
can test it there. `android/arm` is not vetted, because it needs an NDK.
The results of the matrix are not pooled. "Gaps left on purpose" in
[PLATFORMS.md](PLATFORMS.md) holds each one. The old plan says that
"somebody weighed them and said no", and names the session `ken-mba` as the
source of the section. It does not say that the maintainer weighed them.

The maintainer accepted the decision on 2026-10-30.

### D33. Real terminals are tested on a private compositor, never on the desktop. Decided.

Commits: `3e77b8b` (2026-09-23), `e8a1d71` (2026-09-23).

`uitest` opens real terminal emulators on a headless compositor of its own,
with its own message bus, and types into them with that compositor's virtual
keyboard. The first version typed test input into the maintainer's own windows
twice. Only the byte log is compared, and the screenshots are for a person.
"Tests against a real terminal" in [LESSONS.md](LESSONS.md) and
[uitest/README.md](../uitest/README.md) hold the detail.

Reason, from `3e77b8b`: a check before a synthetic keystroke and the
keystroke are different moments, so only isolation makes it safe.

The maintainer accepted the decision on 2026-10-30.

### D34. The test suite is designed as seven layers. Decided.

Commits: `fbe0a8d` (2026-09-23).

The old plan summed it up under "The shape of the test suite":

TESTING.md holds the design: seven layers, what each alone can answer, what it
must not be asked, what is missing today, and what usql needs that nothing
tests. It was written against Gemini and DeepSeek asked the same question
independently, and it records where both of them disagree with what this
repository currently does rather than settling it here.

The short version of the gaps: resize and bracketed paste are untested
anywhere, history search and undo are pinned to the C and untested as
properties, there is no layer holding rline to usql's contract at all, and the
layer that drives a Session over fixed input has no name and no directory,
which is why it is the one a new feature skips.

The maintainer accepted the decision on 2026-10-30.

### D35. usql's readline label is the queue that rline plans against. Decided. Amended by D97.

Commits: `1ee5929` (2026-09-23), `5630135` (2026-09-23).

usql fixes the issues it can on its side, and this repository finds out for
each one whether rline has to offer something first. `5630135` calls this
"the arrangement" and does not say who made it. It says that the maintainer
kept usql 215 as a numbered backlog item. "What usql needs, and who moves
first" in [USQL.md](USQL.md) sorts the issues.

The maintainer accepted the decision on 2026-10-30.

### D36. rline is set up for coding agents as every xo repository is. Decided.

The maintainer decided on 2026-09-27 that every repository in the `xo`
namespace is set up for coding agents the same way. dbmeta records the
standard as dbmeta D110, and records as dbmeta D111 that a small library keeps
its decisions in `docs/PLAN.md`. rline adopts both.

What changed here:

- `AGENTS.md` is new and opens with the three standing rules. `CLAUDE.md`
  holds one line, `@AGENTS.md`.
- `.claude/skills` held the two skills as symbolic links, from `28149af`. A
  Windows checkout writes a link as a small text file, and Claude Code then
  loads no skill. They are ordinary folders now, the same as those in
  `.agents/skills`, installed with `--copy`.
- `CONTRIBUTING.md` is new. `.gitignore` ignores
  `.claude/settings.local.json`. `.gitattributes` already held
  `* text=auto eol=lf`.
- `PLAN.md` and `TESTING.md` moved to `docs/`. The old `PLAN.md` was 3,237
  lines of plan, decisions and findings. This file keeps the plan, the
  decisions and the open questions. Its other sections moved unchanged to
  [PORT.md](PORT.md), [PLATFORMS.md](PLATFORMS.md), [LESSONS.md](LESSONS.md),
  [LAYOUT.md](LAYOUT.md) and [USQL.md](USQL.md).
- `docs/BACKLOG.md` is new.
- `agents_test.go` holds the rules: `TestSkillsAreCopies`,
  `TestClaudeImportsAgents`, `TestTheRootHoldsFourDocuments`,
  `TestTheDecisionIndexIsComplete` and `TestAnAmendmentPointsBothWays`.
  Two more hold the references that the move could break:
  `TestEveryDecisionReferenceExists` and
  `TestEveryDocumentReferenceResolves`.

### D37. Each example program is a folder under _examples. Decided.

The maintainer decided on 2026-10-01 that the example programs move into a
folder named `_examples`, one folder each, because that is the idiom in Go.
The SQL prompt moved from `example/` to `_examples/sql/`, and the transit
example moved from `example/transit/` to `_examples/transit/`.

The go command leaves out a folder whose name starts with an underscore when
it expands a pattern such as `./...`. So the root's build, `go vet`, the vet
loop over every system (D31) and the linter no longer reach the SQL example.
The tests still build it: 13 tests in `rline_test.go` and the harness in
`uitest` run `go build ./_examples/sql`, so a change that breaks its build
fails them. Nothing vets it or lints it.

### D38. The first release is v0.1.0, and no go.mod in it has a replace directive. Decided.

The maintainer decided on 2026-10-11 to tag the first release of rline as
v0.1.0, and to remove every replace directive before the tag. A version under
v1 says that the API can still change, which fits a plan where 18 decisions
are still Proposed.

The only replace directives were in the `go.mod` of `_examples/transit`,
which took rline and transit from the checkouts beside this one. It now
requires published versions: transit and its grammar packages at their tag,
and rline at the pseudo-version of a commit already on GitHub. The `go.mod`
of an example cannot require the tag of the commit that holds it, so a later
commit can move it to v0.1.0.

### D39. rline reads inputrc files with github.com/xo/inputrc, its third dependency. Decided. Amends D7.

The maintainer decided on 2026-10-14 that rline adds `github.com/xo/inputrc`
as a dependency, beside go-runewidth and `golang.org/x/sys`, so that a user
can set key bindings and settings in a GNU readline inputrc file. The package
parses inputrc files, including `$if`, `$include`, variables, key bindings and
macros, and it gives the default bindings of GNU readline for each keymap.

It needs nothing outside the standard library, and v0.5.1 asks for Go 1.23,
so rline still needs Go 1.25.0 (D19). It enters `go.mod` with the first code
that reads an inputrc file, because `go mod tidy` removes a requirement that
nothing imports.

The design of the bindings is not decided yet. Gemini Pro and DeepSeek Pro
reviewed a draft on 2026-10-14. The draft gives each key behaviour a GNU
readline name, keeps keymaps over decoded key codes, and lets an application
register its own commands.

### D40. Go 1.25.0 stays the minimum until rline needs a feature of a later Go. Decided. Amends D19.

The maintainer decided on 2026-10-14 that Go 1.25.0 stays the minimum for now,
and that rline does not hold itself to it. When rline needs a feature or a fix
that only a later Go has, such as one in Go 1.27, the minimum goes up. D19
kept Go 1.25.0 so that FreeBSD 15.1, which ships Go 1.25, can build rline.
That stays the reason to keep it, and it no longer outweighs a feature that
rline needs.

### D41. The default key bindings are GNU readline's, as github.com/xo/inputrc gives them. Decided.

The maintainer decided on 2026-10-14 that the base keymap is the default of
GNU readline, which `inputrc.DefaultBinds` gives for each keymap, and not the
bindings of isocline. rline builds its keymaps in the order that GNU readline
8.1 does in `readline_initialize_everything`:

1. The default keymaps: emacs, with its meta and Ctrl-X maps, and vi.
2. The bindings that the application makes before the first read, as
   `rl_add_defun` and `rl_bind_key` do.
3. The user's inputrc: the file that `$INPUTRC` names, or else
   `~/.inputrc`, or else `/etc/inputrc`, which `inputrc.UserDefault` reads.
4. The keymap that `editing-mode` names.
5. Keys bound only where nothing else bound them, as GNU readline binds its
   arrow keys and the bracketed paste prefix.

So the user's inputrc overrides the application, and the application
overrides the defaults.

The recorded corpora drive the editing operations directly and never go
through a key binding, so this changes none of them. The tests that type
keys change: `driven_test.go` and the tests of `_examples/sql` use the
isocline bindings, such as Ctrl-Z for undo, Ctrl-Y for redo and Esc to clear
the line, and they move to the bindings of GNU readline.

`inputrc.DefaultBinds` comes from `bind -pm` in bash. So it also binds 29
commands that only bash has, such as `shell-expand-line`, `glob-complete-word`
and `edit-and-execute-command`. Such a key does nothing unless the application
gives rline a command of that name.

### D42. The decoder keeps Ctrl-H and the Backspace key apart. Decided.

The maintainer decided on 2026-10-14 that Ctrl-H (0x08) and the Backspace key,
which most terminals send as DEL (0x7f), are two keys. isocline's `modifyCode`
turns 0x7f into Backspace, so today both give `key.Backspace`, and an inputrc
cannot bind `\C-h` and `\C-?` to different commands. GNU readline keeps them
apart, and binds both to `backward-delete-char` by default, so the default
behaviour does not change.

This departs from the C. `testdata/tty.txt` records 0x7f becoming Backspace
in about 26 lines. Those cases move to a delta file beside the corpus, as
`attr-delta.txt` does for the deletion fault in `attr.c`, and the test allows
a difference only on the lines that file lists. The departure is listed in
"Known departures from the C code" in [PORT.md](PORT.md) when the decoder
changes, and the comment on `key.Rubout`, which says that it always becomes
Backspace, changes with it.

### D43. Key bindings arrive in seven phases, from a command table to vi modes. Decided. Amended by D44 and D46.

The maintainer decided on 2026-10-14 that the work on key bindings and inputrc
comes in this order:

1. A command table. Each behaviour of the `switch` in `prompt.go` becomes a
   command with its GNU readline name, or an `rline-` name where readline has
   none. The behaviour of each command does not change.
2. Keymaps. A keymap maps a sequence of key codes to a command, with a prefix
   that waits `keyseq-timeout` when it is also bound. The defaults are
   GNU readline's (D41).
3. The completion menu. It stops reading its own keys, and takes a keymap of
   its own behind the same dispatch.
4. Incremental search, in the same way.
5. inputrc: reading the user's file, `$if`, the variables, macros, notices of
   what rline does not support, and the API for application commands.
6. Emacs parity: the kill ring, yank, numeric arguments, the word case
   commands, `quoted-insert`, bracketed paste, history search by prefix, and
   mark and region.
7. vi modes, after the rest.

Gemini Pro and DeepSeek Pro both put the menu and search before inputrc,
because an inputrc cannot bind keys in a state that reads its own keys.

### D44. Key handling follows GNU readline only, and isocline's key behaviour waits. Decided. Amends D43, amended by D45.

The maintainer decided on 2026-10-14 that rline adopts only the conventions of
GNU readline for keys and commands, so that it works with inputrc files and
behaves as standard Unix programs do. isocline's key behaviour is set aside,
and it can come back after a clean implementation of readline's emacs and vi
modes works.

So each command has readline's name and does what readline's command does.
`beginning-of-line` goes to the start of the whole buffer, the Up key runs
`previous-history`, and Ctrl-D ends the input by readline's rule. The
behaviours of isocline that readline does not have are gone until then:
Esc clearing the line, redo, the help screen on F1, Alt-m jumping to the
matching brace, Right accepting the hint, and moving between the rows of a
statement.

This changes the first phase of D43. It does not keep the behaviour of the
`switch` in `prompt.go`. It builds the command table from readline's commands.

### D45. readline's keys, commands, completion and search are checked against GNU readline, and rline's renderer and features stay. Decided. Amends D13 and D44, amended by D51.

The maintainer settled on 2026-10-14 how far D44 reaches:

1. Ctrl-C still answers `ErrInterrupted`, as D13 says. Ctrl-G is readline's
   `abort`, and no longer answers `ErrInterrupted`. That changes D13.
2. Completion is shown as readline shows it: `complete` fills in what the
   answers share, a second Tab lists them, a long list asks first, and
   `menu-complete` cycles through them. rline's numbered menu goes.
3. Incremental search is shown as readline shows it, with the prompt
   `(reverse-i-search)` in place of rline's search below the line.
4. `WithContinue` stays. Keeping a statement over several rows is a feature
   of the application, which readline does not have.
5. Syntax highlighting, hints, brace matching and rline's other features
   stay. That changes D44, which set isocline's behaviour aside. The goal is
   readline's inputrc, emacs and vi behaviour, not to remove what rline has.
6. The behaviour is checked against real GNU readline. Test harnesses record
   what readline does and the Go tests compare, as the isocline port was
   checked against the C. rline runs those tests in a readline configuration,
   with highlighting, brace matching, multiple rows and every other feature
   that readline does not have turned off, so that the recordings are clean.
7. readline's conventions cover keys, commands, completion and search. rline's
   renderer stays.

### D46. The readline work records against readline 8.3, treats Esc as a prefix, and starts with the whole emacs command set. Decided. Amends D43, amended by D143, D159 and D165.

The maintainer accepted these points on 2026-10-14, before the implementation
began:

1. Esc is a prefix in the keymap, as in readline. In emacs mode it waits for
   the next key for as long as it takes, and in vi insert mode a lone Esc
   acts after `keyseq-timeout`. The decoder still turns terminal sequences
   such as `\e[A` into keys, and no longer decides by itself that Esc and a
   key are Alt and that key. `testdata/tty.txt` records that rule from the
   C, so this is a departure like D42, with a delta file.
2. The harnesses record what each key does to the line, not the bytes on the
   terminal: the text, the cursor, the mark, and the text of a completion
   list or a search prompt. The renderers differ (D45), so the text is
   compared and not where it is drawn.
3. The recordings are made against GNU readline 8.3, the version installed
   here with bash 5.3, and each corpus file names it. They are made on Linux,
   because macOS ships libedit and not GNU readline. The tests replay the
   committed files on every system.
4. The default keymap is the one plain readline has, which the probe can
   dump. Where `inputrc.DefaultBinds`, which comes from bash, differs from it,
   the inputrc package changes. The maintainer maintains it, and its defaults
   are not fixed.
5. The first phase is the emacs commands in full: readline's kill ring, its
   undo list with groups, and numeric arguments, because a faithful
   `kill-line` needs all three. So the order of D43 becomes: the emacs
   commands, the keymaps and Esc, the completion display, incremental search,
   inputrc, and vi modes. isocline's editing functions stay as they are, and
   the corpus of the C keeps testing them.
6. A hint is accepted by `rline-accept-hint`, which Right runs only while a
   hint is shown. That is one isocline behaviour kept on purpose.
7. Brace insertion is off in the readline configuration and stays on by
   default.
8. In a statement over several rows, `beginning-of-line` goes to the start of
   the whole statement and Up replaces the statement from the history, as in
   readline. Moving between rows comes back with isocline's behaviour later.
9. The completion API gains a suffix that is added when only one candidate is
   left, as readline adds a space or a slash. That comes with the completion
   display.

### D47. The readline commands are written from readline's manual and recordings, never from its C. Decided.

GNU readline is under the GPL, and rline derives from isocline, which is
under the MIT license. A Go translation of readline's C would make rline a
derived work of GPL code. So `internal/readline` is written from readline's
manual and from what the probe records readline 8.3 doing, and treats
readline as a black box. readline's source is read only to understand a
recording, never copied or translated, and the probe uses only readline's
public API.

The rule came up while the first phase was written, on 2026-10-14, and the
maintainer confirmed it the same day: readline's code is only read, never
copied or translated here. The status changed from Proposed to Decided then.

### D48. A Session gives the terminal to another program with Release, and watches the stop signals only in raw mode. Decided. Amended by D170.

usql moves its pager into a package of its own, usql/pager. The pager holds
the output of a command until it is taller or wider than the terminal. Then
it starts the program that `PAGER` names, with the terminal as its output.
usql asked rline for three things on 2026-10-29, and the maintainer asked for
them to be done the same day.

1. `Session.Release(fn func(tty *os.File) error) error` gives the terminal
   to another program. It writes out what the Session holds, and calls fn
   with the file that the Session writes to. It returns `ErrNotAFile`
   without calling fn when the output is not a file, such as a buffer.
2. While fn runs, Ctrl-C and Ctrl-\ belong to the other program. The
   terminal sends their signals to every process in the foreground, so usql
   gets them as well as `less`. Release keeps them from ending the program.
   A handler of the program's own still gets them. Ctrl-Z still stops both
   programs, because the shell cannot take the terminal back otherwise.
3. `Session.Size() (cols, rows int)` gives the size of the terminal that the
   Session writes to, and zero for both when the output is not a terminal.

usql's request also brought a fault to light. rline caught `SIGTERM`,
`SIGINT`, `SIGQUIT`, `SIGHUP`, `SIGTSTP`, `SIGTTIN` and `SIGTTOU` for the
whole life of a Session, as isocline does. On each one, it put the terminal
back, called `signal.Reset` and sent the signal again. `signal.Reset` also
removes the handlers of the program itself. So a Ctrl-C between two reads
ended the program, even when it had a handler. usql has one, to cancel a
query. Measured on 2026-10-29 with usql on a pseudo-terminal: Ctrl-C during
a long query printed "context canceled", and then usql died of `SIGINT`.

Now rline catches these signals only while the terminal is in raw mode.
That is the only time it has to put the terminal back. It sends the signal
again without `signal.Reset`. So the signal reaches the handler of the
program, or takes the default action when there is none. A program with a
handler gets a signal twice when it comes in raw mode. In raw mode a key
cannot raise one, so it comes only from outside, such as from `kill`.

Windows has no watcher. The console goes back to its own mode at the end of
each read, so only the second point applies there, through `os.Interrupt`.

The status is Proposed, because the names and the rules for the signals are
not yet confirmed by the maintainer. Item 2 of [BACKLOG.md](BACKLOG.md) asked
for the first point.

The maintainer accepted the decision on 2026-10-30.

### D49. The style names start with rline- and not with ic-. Decided.

The maintainer decided on 2026-10-29 that the names of rline's own styles
start with `rline-`, because `ic` stands for isocline, which a user of rline
does not need to know about. `ic-prompt`, `ic-info`, `ic-diminish`,
`ic-emphasis`, `ic-hint`, `ic-error`, `ic-bracematch` and `ic-dim` are now
`rline-prompt`, `rline-info` and so on. The old names are gone and have no
alias, because the release is under v1.

A command that readline does not have also gets an `rline-` name, such as
`rline-accept-hint` (D46). Styles and commands are looked up in different
places, so the two cannot clash.

The C still writes `ic-` names, so the test of the help screen renames them
in what the C recorded before it compares. `_examples/transit` keeps the old
names until its `go.mod` requires a release of rline with the new ones (D38).

### D50. A program asks for the user's inputrc with WithUserInputrc, and Notices lists what rline does not support. Decided. Amended by D104.

D41 says that rline reads the user's inputrc, and D43 puts the reading in
its fifth phase. These are the options that the reading needs:

1. `WithUserInputrc(true)` reads the user's file as readline finds it: the
   file that `$INPUTRC` names, or else `~/.inputrc`, or else
   `/etc/inputrc`. It is off by default, because D26 names a switch for
   what it turns on, so a program asks for it.
2. `WithInputrcFile(name)` reads the named file in place of the user's.
3. `WithAppName(name)` sets the name that `$if` tests, as
   `rl_readline_name` does. It is `DefaultAppName`, "rline", unless the
   program sets it.
4. `Session.Notices()` lists what rline does not support in the file that
   it read: a variable, a command or a keymap. A file that cannot be read
   is one notice. rline goes on with what it could read, as readline does.
5. `WithViMode(true)` edits as vi does, as `set editing-mode vi` does, for
   a program that offers vi without an inputrc file. The user's inputrc
   can set the mode back. A line that switches the mode with Ctrl-E or
   M-C-j leaves the next line in that mode, as readline does.

The bindings of the file go over readline's defaults, and a macro runs its
keys as though they were typed. The commands of an application, which D43
also puts in this phase, are not here. Their shape needs a design, and
backlog 48 holds it.

The maintainer accepted the decision as proposed on 2026-10-29.

### D51. isocline's completion menu comes back as the command rline-menu-complete, and WithCompletionMenu binds Tab to it. Decided. Amends D45, amended by D130.

Point 2 of D45 removed isocline's numbered completion menu, so that Tab
completes as readline's Tab does. D44 said that isocline's behaviour can
come back once readline's emacs and vi modes work, and they do now. The
maintainer asked on 2026-10-30 for the menu to come back:

1. The menu is the command `rline-menu-complete`. It fills in what the
   completions share, as isocline's Tab did, and opens the menu when more
   than one is left. No key runs it by default, so Tab is still readline's
   `complete` and the recordings of readline 8.3 still hold.
2. `WithCompletionMenu(true)` binds Tab to `rline-menu-complete` in the
   emacs keymap and in vi insert mode. It is off by default (D26). The
   user's inputrc goes over it, so a user can bind Tab back to `complete`,
   or bind `rline-menu-complete` to a key of their own without the option.
3. The menu reads no keys of its own, as step 3 of D43 asks. The edit loop
   reads every key, and while the menu is open it hands each key to the
   menu, through a keymap of the menu's own: Tab and Down select the next
   entry, Shift-Tab and Up the one before, a digit picks an entry, Enter,
   Right and End take the selected entry, Esc closes the menu, Page-down
   and Ctrl-J list every completion, and F1 shows the help. A key that the
   menu does not take closes it, and the edit loop then runs that key.
4. The menu draws, previews and takes an entry as isocline does. The C
   probe of the menu and its 3360 recorded cases come back, and the test
   replays them through the edit loop's way of handing keys to the menu.
5. With `WithAutoTab`, a pick that leaves one completion completes again,
   and opens the menu again when there are several, as isocline does.

The maintainer accepted the decision as proposed on 2026-10-30.

### D52. WithKeepInterrupted leaves a line that Ctrl-C gave up on the screen. Decided. Amended by D119 and D122.

usql asked on 2026-10-30 that Ctrl-C leave the text of the line on the
screen, as GNU readline does under psql, and said that the maintainer wants
psql's behaviour in usql. The maintainer asked on the same day for the option
that usql asked for:

1. `WithKeepInterrupted(true)` keeps the line when Ctrl-C gives it up. The
   cursor goes to the end of the line, `^C` follows it, and the next prompt
   starts on the row below. A line over several rows stays whole.
2. `^C` is left out when an inputrc file turns `echo-control-characters`
   off, as readline does.
3. Without the option the line is erased, as isocline erases it (D4). It is
   off by default, because D26 names a switch for what it turns on.
4. Either way `ReadLine` returns `ErrInterrupted` with an empty string
   (D13), and the history does not keep the line.

The maintainer accepted the decision as proposed on 2026-10-30.

### D53. The prompt marks vi's modes as readline does, from the variables of an inputrc file. Decided.

The maintainer decided on 2026-10-30 that the mode indicator follows readline
(the fourth open question). readline does not set the shape of the cursor
itself. With `show-mode-in-prompt` on, it puts `emacs-mode-string`,
`vi-ins-mode-string` or `vi-cmd-mode-string` in front of the prompt, and a
user who wants a bar in insert mode and a block in command mode puts the
DECSCUSR sequence in those strings, between `\1` and `\2`. rline does the
same, reads the four variables from the inputrc file, and changes the
string when the mode changes. It sends no cursor sequence of its own, so it
has nothing to put back.

### D54. The session log is a log/slog handler. Decided.

The maintainer decided on 2026-10-30 that `WithLogger` takes a `log/slog`
handler in place of an `io.Writer` (the sixth and seventh open questions). A
record can then carry a level and fields, and the log can leave out what must
not be in it, such as a password on a system with no no-echo terminal (backlog
5). The shape of the records is designed with the change.

### D55. rline adopts github.com/xo/terminfo, and takes the terminal's sequences from it where it makes sense. Decided. Amends D7.

The maintainer decided on 2026-10-30 that rline adds `github.com/xo/terminfo`
as a dependency (the first open question). Where a sequence or a capability
comes from the terminal, rline reads it from terminfo, with the sequences that
isocline writes as the fallback when there is no entry. Which sequences move
is decided item by item, because isocline's recorded output is the corpus
(D4) and each move changes it. The terminal's values also fill the variables
that readline takes from terminfo, such as the colors of the active region
(backlog 68).

### D56. Completion.Add replaces the word it was given, and a single completion gets a space. Decided.

The maintainer decided on 2026-10-30 that `Completion.Add` does what its
comment says (backlog 31 and 58). The completion replaces the prefix that was
handed to the completer, and a single completion at the end of the line is
followed by a space, as readline adds one. A completer that already uses
`AddCandidate` with `DeleteBefore` is not changed. A completer that calls
`Add` now gets the word replaced, where it was appended to before.

### D57. A Session passes bytes through unchanged when its output is not a terminal. Decided.

The maintainer decided on 2026-10-30 that when the output of a `Session` is
not a terminal, the bytes that a program writes through it pass unchanged
(backlog 42). isocline drops the control bytes 0 to 6 and 14 to 26, and
drops every SGR sequence when color is off, which protects a terminal and
changes the data of a pipe or a file. On a terminal the filter stays.

### D58. A program registers commands of its own, as readline's rl_add_defun does. Decided.

The maintainer decided on 2026-10-30 that a program can register commands by
name, so that an inputrc file can bind them, as readline's `rl_add_defun` does
(backlog 48). The shape of the API is designed with the change.

### D59. The decoder reads ESC ? and ESC o as readline does, with no Eterm form. Decided.

The maintainer decided on 2026-10-30 that the decoder stops reading `ESC ?`
and `ESC o` as the start of Eterm's SS3 sequence, and reads them as readline
does (backlog 57). So M-? typed fast with the next key stays two keys.
`testdata/tty.txt` records isocline's rule, so this is a departure with a
delta, as D42 and D46 are.

### D60. The checks cover a chosen set of systems and terminals, not every pair the toolchain lists. Decided. Amends D31.

The maintainer decided on 2026-10-30 that vetting all 47 pairs that `go tool
dist list` gives is too much, and asked the models which systems and terminals
to keep. Gemini Pro, DeepSeek Pro and Kimi K3 answered.

The systems: one pair for each build tag. The three models also added a
32-bit pair where the code makes system calls, and the maintainer left those
out. The list is `linux/amd64`, `darwin/arm64`, `windows/amd64`,
`freebsd/amd64`, `netbsd/amd64`, `openbsd/amd64`, `dragonfly/amd64`,
`illumos/amd64`, `solaris/amd64`, `aix/ppc64`, `js/wasm`, `wasip1/wasm` and
`plan9/amd64`. A test holds that every file with a build tag compiles in at
least one of them.

The terminals: the maintainer's list is iTerm2, Ghostty, Terminal.app and
WezTerm on macOS, WezTerm, PowerShell and cmd.exe on Windows, and WezTerm,
Ghostty and kitty on Linux. All three models add Windows Terminal, which is
the default on Windows 11, and the VS Code terminal, which is xterm.js. All
three add GNOME Terminal (VTE), the largest Linux base. Two add tmux, which
rewrites escape sequences. All three leave out GNU screen, Alacritty and foot,
and two leave out Konsole. PowerShell and cmd.exe are shells, so they are
tested in conhost and in Windows Terminal.

The maintainer accepted these recommendations on 2026-10-30, without
`linux/386` and `windows/386`. The terminals are the maintainer's list with
Windows Terminal, the VS Code terminal, GNOME Terminal and tmux added. foot
stays in `uitest` only to record the README GIF.

### D61. A Session has no getters for what it was given, and WithContinue's parameter names its field. Decided.

The maintainer decided on 2026-10-30, on the recommendation for the eighth
open question, that a `Session` gets no getters for its completer, its
highlighter or its continuation function. usql no longer needs one (backlog
3), and a program knows what it set. The field that `WithContinue` sets is
renamed to match the option, so that the parameter names the field, as D27
asks.

### D62. rline supports Windows 11 and tests nothing older on Windows. Decided. Amends D6 and D9.

The maintainer decided on 2026-10-30 that rline is tested on Windows 11 and on
nothing older, and that consoles which cannot read escape sequences are not
supported (the twelfth open question). Go itself runs only on Windows 10 or
Server 2016 and later since Go 1.21, and rline needs Go 1.25, so Windows 7,
8 and 8.1 could not run rline anyway. What this gives up is Windows 10 before
version 1511, and a console with "Use legacy console" ticked in its
properties.

### D63. The session log gives a handler fixed messages, bytes at debug level and lines at info level. Decided.

D54 left the shape of the records open. This is the shape that was built on
2026-10-30, for the maintainer to accept or change.

`WithLogger` takes a `slog.Handler`. Each record has a message from a set of
exported constants, so that a handler can test it without a string literal:

- `LogWrite` and `LogRead` are at debug level. They hold what was written to
  the terminal and each byte read from the keyboard, in the attribute
  `LogBytes`, as a string with nothing escaped.
- `LogLine` is at info level, with the line in the attribute `LogText`.
- `LogInterrupted` and `LogEndOfInput` are at info level, with no
  attributes.
- `LogPassword` is at info level, with no attributes. It says that
  `Password` read a password.

While `Password` reads through the decoder, the log records no read, on
every system. That closes backlog 5. A handler at the default info level
gets the lines and none of the bytes.

The SQL example writes the old format of one record to a line, with `<`,
`>` and `=`, through a handler of its own, so the logs that `uitest`
compares keep their form. The bash example uses `slog.NewTextHandler`.

The maintainer accepted the decision on 2026-12-05.

### D64. A program's command is a Command that gets a Line, and its name cannot be one that readline or rline has. Decided.

D58 left the shape of the API open. This is the shape that was built on
2026-10-30, for the maintainer to accept or change.

`WithCommand(name, command)` adds a command. `Command` is an interface with
one method, `Run(l *Line)`, and `CommandFunc` adapts a function, as
`Completer` and `Highlighter` do. A `Line` gives the text, the cursor as a
byte offset, the numeric argument and the key. It changes the line with
`Replace` and `Insert`, rings the bell with `Bell`, and finishes the line
with `AcceptLine`. Undo takes a command back as one step.

An inputrc file binds a key to the command by its name, and M-x runs it.
`New` returns `ErrCommandExists` when the name is one that readline or rline
already has, so a program cannot replace a command of readline. readline's
`rl_add_defun` also takes a key to bind. rline takes none, and a program
that wants a default key has no way to give one yet.

The maintainer accepted the decision on 2026-12-05.

### D65. rline takes the colors of the active region from terminfo, and moves none of isocline's sequences. Decided. Amended by D66.

D55 adopted `github.com/xo/terminfo` and left each sequence to be
decided on its own. rline uses v1.3.0. Since v1.2.1 it reads `$HOME`
for `~/.terminfo` as ncurses does, and v1.3.0 adds `Puts`, which applies
padding. This is what was built on 2026-10-30, and a
recommendation for the rest.

When the output is a terminal, `New` reads the entry of `$TERM`. The
standout sequences, `smso` and `rmso`, become `active-region-start-color`
and `active-region-end-color`, as readline takes them, and an inputrc file
goes over them. A terminal with no entry, which every Windows console is,
keeps readline's empty defaults. No recorded corpus changed.

The recommendation is that no sequence that rline writes moves now:

1. The cursor moves, the erase and the SGR sequences stay isocline's.
   Every terminal in the matrix of D60 reads them, the corpus records them,
   and terminfo gives the same bytes for those terminals.
2. The color palette stays isocline's rule. The terminals of D60 set
   `COLORTERM` or are named in the rule, and terminfo understates them:
   `xterm` gives 8 colors where the rule gives 16.
3. The visible bell is terminfo's `flash`. The maintainer asked for it on
   2026-10-30, after terminfo v1.3.0 began to apply padding. `bell-style
   visible`, or `prefer-visible-bell on`, writes the sequence through
   terminfo's `Puts` at the output speed of the terminal, which rline reads
   from the termios settings. A terminal with no `flash` rings the bell, as
   readline does. The bytes match those of bash 5.3 under xterm, linux and
   vt100. When a file sets both variables, the later one wins, as in readline,
   because inputrc v0.8.0 makes them one setting.
4. Bracketed paste reads the extended capabilities `BE` and `BD` when it is
   built (backlog 7).

The maintainer accepted the decision as written on 2026-11-30.

### D66. rline keeps what is typed ahead, and reads a paste in bracketed paste mode, as readline does. Decided. Amends D65, amended by D107 and D119.

usql found on 2026-11-04 that a paste of several lines lost every line after
the first. The maintainer found it when they pasted a Cypher script into usql
on Neo4j. The usql session reproduced it on rline v0.4.3, and this session
reproduced it on v0.4.4 with `_examples/bash`. The maintainer accepted the fix
on 2026-11-04, and asked for keys to be kept as readline keeps them. They said
that rline no longer supports isocline, so the behavior of the C does not
matter here.

The cause was the ioctl that sets the terminal. rline set it with `TCSETSF`
on Linux and Solaris and with `TIOCSETAF` on the BSD systems and macOS. Both
throw away input that is not read yet, as isocline asks with `TCSAFLUSH`.
rline leaves raw mode when `ReadLine` returns and enters it again for the
next line, as isocline does. Each time, the rest of the paste in the queue
of the terminal was thrown away.

1. rline sets the terminal with `TCSETSW` and `TIOCSETAW`. These wait for
   the output to drain and keep the input, as readline does with
   `TCSADRAIN`. This holds for raw mode and for the mode that reads a
   password. What is typed or pasted while a program runs reaches the next
   prompt, as in bash.
2. rline reads a paste in bracketed paste mode. In this mode the terminal
   sends `ESC [ 200 ~` before a paste and `ESC [ 201 ~` after it. The mode
   is on unless an inputrc file sets `enable-bracketed-paste` off, as in
   readline 8.1 and later. rline turns it on with `ESC [ ? 2004 h` while a
   line is read, and off with `ESC [ ? 2004 l` on every path that takes the
   terminal out of raw mode, a signal among them. It stays off when the
   output is not a terminal. The Windows console gives keys as events, so
   rline turns no mode on there.
3. The decoder reads `ESC [ 200 ~` as the start of a paste. readline binds
   it to `bracketed-paste-begin` in emacs and in vi insert mode. That command
   reads the bytes up to `ESC [ 201 ~` and puts them into the line as text,
   so an escape sequence, Tab or Ctrl-C in the paste runs nothing. A carriage
   return becomes a line feed. The mark goes to the start of the paste and
   the cursor to its end, and undo takes the paste back in one step. This is
   recorded from readline 8.3 in `testdata/readline-emacs.txt`, and from bash
   5.3 for vi insert mode. vi command mode binds nothing to the sequence, so
   the keys of a paste there run as commands, as they do in readline.
4. This amends point 4 of D65. rline writes the two sequences that readline
   writes, and does not read `BE` and `BD` from terminfo, because bash 5.3
   writes those sequences under xterm.

readline also shows a paste as the active region, in standout, until the
next key. rline does not draw the active region yet (backlog 80).

### D67. rline reads every history line, draws nothing while keys wait, and draws the prompt as plain text after the program's output. Decided. Amended by D125.

On 2026-11-04 the usql session swept the open issues of usql and found five
faults in rline v0.5.0. It said that the maintainer asked for each one to be
fixed in rline. This decision holds how rline fixes four of them. The fifth is
not in rline. Each fix departs from the C, and [PORT.md](PORT.md) lists each
one. The maintainer accepted the fixes on 2026-11-04, released them as v0.6.0,
and accepted this decision on 2026-11-05.

1. The history reads a backslash that starts no escape as text, with the
   rest of the line after it (usql issue 414). A history file that another
   line editor wrote holds lines such as `\dt`. rline stopped reading the
   file at the first such line. It then refused to save the file, so that
   it would not destroy the lines that it did not read, and nothing told
   the user. The C stops at the same line and truncates the file when it
   saves. Only a failure to read the file now stops a load.
2. `Session.HistoryErr` returns the error of the last read or write of the
   history file, or nil when it worked. `New` and `ReadLine` both use the
   file and cannot return its error, because each still has a result to
   give. `LoadHistory` and `SaveHistory` return the same error.
3. `DefaultHistoryEntries` is 500, which psql keeps. The list holds as many
   entries as it is asked to hold. The C holds every limit at 200, the size
   of its fixed array.
4. rline draws the line only when no more keys wait, as readline skips its
   redisplay while typeahead is pending (usql issue 66). The highlighter
   runs in the draw, so it runs once for a paste and not once for each
   character. usql measured a paste of 26,583 bytes without bracketed paste
   at 128 seconds before this. The C draws after every key. This matters
   most on the Windows console, which has no bracketed paste.
5. The first row of a line starts in the column that the program's output
   left the cursor in (usql issue 215, backlog 1). rline counts the columns
   of what the program writes through the `Session`, its markup writer and
   its error writer, when the errors go to a terminal. A redraw goes back to
   that column, not to the left edge. readline leaves such text in place,
   because it moves the cursor from where it is. When the prompt does not
   fit on the row, the line starts on the next row.
   Output that does not go through the `Session` is not counted.
6. The prompt text and the two markers are plain text, as everything else
   that a `Session` writes is (D14). A bracket in them is not a tag, so
   `[x]` in the prompt of usql stays. `Password` and the plain read already
   wrote them as plain text. Only the line editor read them as markup, as
   the C does.

The fifth fault was the first line that the user types, lost when the
terminal answers no query at start. rline sends no query. usql sends
`ESC [ 0 c` through `github.com/kenshaw/rasterm`, which waits 1/16 of a
second, sends a query for the position of the cursor, and then blocks in a
read of standard input. When neither query is answered, that read takes the
keys that the user types next. The fix is in rasterm or in usql. The
rasterm session fixed it in rasterm on 2026-11-05.

### D68. The port of isocline is done, and rline no longer keeps the behavior of the C. Decided. Amends D4, amended by D113.

The maintainer said on 2026-11-05 that the port of isocline is done, that
rline ports no later change of isocline, and that rline has moved far from
what isocline does and supports. They said the same on 2026-11-04 for D66, and
this makes it hold everywhere.

1. rline ports nothing more from isocline, its open pull requests included.
   An item in [BACKLOG.md](BACKLOG.md) that came from isocline stays only
   as work on rline itself.
2. This amends D4. rline no longer keeps a behavior of the C because the C
   has it. readline 8.3 is the reference for what rline does (D44, D47), and
   a fault that rline took from the C is fixed as any other fault is.
3. The corpora recorded from the C stay, as tests of what rline does where
   it still does what the C does. A change that departs from one says so in
   the test that replays it, as the rentry cases of `testdata/history.txt`
   and `testdata/tty-delta.txt` do. A corpus is still never edited by hand.
4. A departure still carries a comment where the code makes it, and
   [PORT.md](PORT.md) still lists it, so that a reader can tell what rline
   took from isocline from what it changed.
5. D5 still holds. Each file that came from the C keeps isocline's MIT notice
   and names the C file in its header. `isocline/` stays, because `-update`
   needs it to record a corpus again.

### D69. rline removes isocline's file name completer. Decided.

The port held isocline's file name completer, `ic_complete_filename`, as
`completeFilename` in `comp.go`, with the colors that it took from
`LS_COLORS` and `LSCOLORS`. It was never exported, and once completion moved
to readline's commands nothing called it but its test. Two faults of the C sat
in it: it split a path only at `/`, so it was wrong on Windows (backlog 6),
and it sent the colors from the environment to the terminal unchecked. usql
completes file names with a completer of its own.

The maintainer decided on 2026-11-05 to remove it rather than to export it.
The completer, its colors, `testdata/filenames.txt`, `tools/probe-filenames.c`
and `tools/build-probe-filenames.sh` are gone. A program that wants file
names completes them in its own `Completer`, as readline leaves completion to
the program.

### D70. Session.PushInput gives the Session input that something else read from the terminal. Decided.

usql asked on 2026-11-05, for the maintainer, for a way to give rline the keys
that something else read first. At start, usql asks the terminal through
rasterm whether it draws images, and the keys that the user types before the
answer are read by rasterm. The rasterm session is to return them to usql, and
usql gives them to rline, so that `select 1;` typed at once no longer runs as
`elect 1;`. usql asks after `New`, so the way in is a method, not an option.

1. `PushInput(input []byte)` puts the bytes in front of the input. The next
   read takes them first, as though they came from the terminal, so that a
   key sequence or a bracketed paste in them is read as it would be.
   `ReadLine` and `Password` both read them.
2. A second call adds its bytes after those of the first. The bytes are
   copied, so the caller can reuse its slice.
3. When there is no terminal to edit on, `ReadLine` reads plain lines, and
   reads the bytes first there too.
4. The bytes count as input that waits, so a line in them is drawn once, as
   a paste is (D67). They do not reach the log of `WithLogger`, because the
   Session did not read them.
5. A closed Session ignores them.

The maintainer accepted the decision and the name on 2026-11-05.

### D71. The prompt follows readline's markers for text that takes no width, and its rules for a prompt of several lines. Decided.

hail asked on 2026-11-28, for its D15, for a prompt that it expands from
bash's PS1. bash marks the bytes of a prompt that take no width, such as an
escape sequence that sets a color or the window title, with `\[` and `\]`.
It gives them to readline as the bytes 1 and 2. readline writes what is
between them, drops the two bytes, and counts no width for that text. hail
gives rline the whole prompt with an empty marker, as `WithPrompt("", "")`
allows today.

Before this, rline dropped the bytes 1 and 2 and gave no width to an escape
sequence that it knows. It counted the rest. An OSC sequence, such as
`\e]0;title\a`, was counted as the width of most of its text. A prompt with
a newline was measured as one row, so the cursor was in the wrong place.

1. In the prompt text that `ReadLine` is given, and in the two markers, what
   is between the bytes 1 and 2 takes no width. rline writes it and drops
   the two bytes. The mode string already works this way (D53).
2. When the prompt text has a newline that is not between the bytes 1 and
   2, only the line after the last newline shares a row with the input.
   rline writes the lines before it once, before the input, and the editor
   redraws only the last line.
3. rline writes the whole prompt again where readline does: after a clear
   of the screen, after a list of completions, after the output of a
   command such as `dump-variables`, and after the list of the completion
   menu. Bash 5.3 with a PS1 of two lines does this.
4. A search writes its own prompt in place of the last line only, and the
   lines before it stay on the screen, as in bash.
5. When there is no terminal to edit on, the prompt is written as it was.
   The writer already drops the bytes 1 and 2.

isocline has neither rule, so this is a departure from the C, and
[PORT.md](PORT.md) lists it.

The maintainer accepted the decision on 2026-11-28.

### D72. The program can keep every copy of a line in the history, and can keep the history itself. Decided. Amended by D99 and D159.

hail asked on 2026-11-28 for a history that it keeps as bash keeps one.
`ReadLine` added each line of two characters or more, and took out an
earlier copy of the line, as isocline does. readline adds no line: the
program calls `add_history`, and bash decides what goes in from
`HISTCONTROL`, `HISTIGNORE` and `history -s`.

1. `WithHistoryDuplicates(true)` keeps every copy of a line, in `ReadLine`
   and in `AddHistory`. Without it, a line that is already there moves to
   the end, as before.
2. `WithManualHistory(true)` stops `ReadLine` from adding any line. The
   program adds what it keeps with `AddHistory`. The name says what it turns
   on, so its zero value is the old behavior (D26).
3. `ReadLine` still writes the history file after each line, with or without
   the option.

### D73. ReadLineWith starts the line with text. Decided.

hail asked on 2026-11-28 for bash's `read -e -i TEXT`.
`ReadLineWith(prompt, text string)` reads one line as `ReadLine` does, and
the line starts with the text, with the cursor at its end. The text goes in
as one change, so an undo takes it back out, as bash 5.3 does. When there is
no terminal to edit on, the text is not used, as bash does not use it.
`PushInput` is not the way, because it reads its bytes as keys, so a Tab in
the text would complete.

### D74. ReadLine leaves the cursor on the line at the end of the input. Decided. Amended by D78.

When Ctrl-D on an empty line, or the end of the input, ends a read, `ReadLine`
returns `io.EOF` and writes no newline. readline writes none either, and bash
then writes "exit" after the prompt. Before, rline moved the cursor to the
next row. A program that wants the cursor below the line writes the newline
itself. usql was told before the release.

### D75. A completer can keep the order of its completions. Decided.

hail asked on 2026-11-28 for bash's `complete -o nosort`. readline sorts the
completions by their text, and the completion menu of D51 sorts them by
length first. `Completion.KeepOrder()` keeps the order in which the completer
added them, in both. It holds for the one request for completions in which
the completer calls it, as `-o nosort` holds for the one compspec.

### D76. A program can change the bindings and the variables while the Session runs. Decided.

hail asked on 2026-11-28 for bash's `bind`, its `bind -x`, the bindings of
its own configuration file over the user's inputrc, and `set -o vi` after
the start. rline read the bindings and the variables once, in `New`. The
maintainer approved this set of methods on 2026-11-28, with plain strings in
the API rather than the types of inputrc.

1. `Session.Bind(keymap, seq, name string) error` binds a key sequence to a
   command, or to a macro when the name is in double quotes, as a line of an
   inputrc file does. The sequence is written as an inputrc file writes it.
   The keymap is one that an inputrc file names, and an empty keymap is the
   one of the editing mode. The binding takes effect at once.
2. `Session.Unbind(keymap, seq string) error` takes the binding away, as
   `bind -r` does, so that the keys ring the bell.
3. `Session.AddCommand(name string, cmd Command) error` adds a command of
   the program's after `New`, as `WithCommand` adds one before it. With
   `Bind`, this is `bind -x`. A command of the program's can be replaced.
4. `Session.SetVariable(name, value string) error` sets a variable as the
   line "set name value" of an inputrc file sets it. `editing-mode` switches
   between emacs and vi. `Session.Variables() map[string]string` gives every
   variable as `bind -v` prints it.
5. `Session.ReadInputrc(name string) error` reads a file over what is in
   place, as `bind -f` does.
6. `Session.Bindings(keymap string) ([]Binding, error)` lists what a keymap
   binds, with each sequence and macro as readline prints them, for
   `bind -p` and `bind -s`. The package function `Commands() []string`
   lists every command that a key can be bound to, for `bind -l`.
7. A fault is one of the new errors: `ErrUnknownCommand`,
   `ErrUnknownKeymap`, `ErrUnknownVariable`, `ErrInvalidSequence` and
   `ErrInvalidValue`.

`Unbind` returns an error, which the request did not have, so that a keymap
that readline does not have is not passed over without a word.

### D77. ParseAndBind applies one line of an inputrc file. Decided.

bash's `bind` takes a line of an inputrc file, such as `"\C-a": end-of-line`
or `set bell-style none`, and hands it to readline's `rl_parse_and_bind`.
`Session.ParseAndBind(line string) error` does the same, so that hail does
not split the line itself. The maintainer asked for it on 2026-11-28.

1. The line is read by inputrc's parser, as a line of a file is read. A
   variable takes the type that readline gives it, so the text "1" for
   `comment-begin` stays text.
2. A binding goes to the keymap of the editing mode, unless the line names
   one, as bash's `bind` uses it.
3. Nothing of the line applies when any of it is at fault. The errors are
   those of `Bind` and `SetVariable`, `ErrInvalidValue` for a line break,
   and the error of the parser for a line that is not one of an inputrc
   file.
4. `SetVariable` reads its line the same way.

### D78. With bracketed paste on, the end of the input moves below the line. Decided. Amends D74.

hail found on 2026-11-28 that D74 matches readline only when
`enable-bracketed-paste` is off. bash 5.3.20 with readline 8.3 was recorded
on a pseudo-terminal:

- With bracketed paste on, which is readline's default, Ctrl-D on an empty
  line writes `\e[?2004l\r` and then a newline, so bash writes "exit" on
  the next row. `read -e` ends the same way.
- With it off, Ctrl-D writes nothing, and bash writes "exit" on the prompt
  line, as D74 says.
- After Enter, readline writes the newline and then `\e[?2004l\r`.

rline wrote `\e[?2004l` with no carriage return, and no newline at the end
of the input.

1. The sequence that turns bracketed paste mode off is followed by a
   carriage return, as readline writes it.
2. At the end of the input, `ReadLine` moves the cursor below the line when
   bracketed paste mode was on for that read, and leaves it on the line when
   the mode was off or the terminal has none, as the Windows console has
   none.

A program that writes its own newline at the end of the input, as usql does
since v0.10.0, now gets a blank row when bracketed paste is on.

The maintainer accepted the decision on 2026-11-28.

### D79. WithTerminal takes the terminal from the program. Decided. Amended by D115, D155 and D158.

hail asked on 2026-11-28 for a terminal in a web page. hail runs there as
GOOS=js, in a Web Worker, built with Go or TinyGo, and xterm.js draws the
terminal. There is no file descriptor and no ioctl, so rline read plain
lines there. The maintainer accepted this shape on 2026-11-28.

1. `WithTerminal(terminal Terminal)` reads keys from the program's terminal
   and draws on it, in place of standard input and output.
2. `Terminal` is `io.Reader`, `io.Writer` and `Size() (cols, rows int)`.
   Read gives the raw bytes that the user types, and io.EOF ends the input.
3. A Terminal can have three more methods, which rline uses when they are
   there: `Resized() <-chan struct{}` for a change of size, which wakes a
   read that waits for a key, as SIGWINCH does; `SetRaw(on bool) error`,
   called where raw mode starts and stops; and `Palette() ansi.Palette` for
   the colors. Without `Resized`, rline asks `Size` after each key. Without
   `Palette`, rline writes 256 colors, which xterm.js shows.
4. A goroutine reads the Terminal, so that the decoder still waits a short
   time for the rest of an escape sequence. Bracketed paste mode is turned
   on and off on the Terminal's writer.
5. The Session edits lines whatever `$TERM` says, takes no terminfo entry,
   and reads the input as UTF-8.
6. The file `host.go` has no build tag. Go builds it for js and wasm, and so
   does TinyGo 0.44, which was checked by hand. CI has no TinyGo, and
   backlog 86 holds that check.

The same option lets a test drive a whole Session without a pseudo-terminal.

### D80. A program command can run another command, and complete with a completer of its own. Decided.

hail asked on 2026-11-28 for bash's own keys that complete, such as
`\e/` (complete-filename), and for its possible-*-completions keys. The
maintainer accepted the shape on 2026-11-28.

1. `Line.Run(name string)` runs a readline or rline command after the
   program's command returns, as though its key were pressed then, with no
   numeric argument. Undo takes it back as a step of its own.
2. `Line.Complete(name string, completer Completer)` runs a command that
   completes, such as `complete` or `possible-completions`, with that
   completer in place of the Session's, which is back in place afterwards.
3. Both wait until the command returns, because readline opens an undo
   group for each command it runs, and one inside the program's command
   would close the program's group early.

### D81. A program command can have the terminal while it runs. Decided.

bash runs a command of `bind -x` with the line taken off the screen, and
draws the prompt and the line again below what the command wrote. hail
found that the output of such a command landed in the middle of the line.
The maintainer accepted the shape on 2026-11-28.

`Line.Release(fn func(rw io.ReadWriter) error) error` takes the line off the
screen and leaves raw mode. It then calls fn, enters raw mode again, and
draws the prompt and the line below what fn wrote. fn reads what the user
types through rw, from the decoder, which owns the input, and writes
through rw as the Session writes. Only the last line of a prompt of several
lines is drawn again, as bash draws it. Release returns the error of fn.

### D82. A program command sees the mark and whether a count was typed. Decided.

bash gives a command of `bind -x` READLINE_MARK and READLINE_ARGUMENT, and
the command can move the mark. `Line.Count` returns only an int, and
changing it would break the API, so these are new methods.
`Line.CountGiven() bool` reports whether a numeric argument was typed,
`Line.Mark() int` gives the mark, and `Line.SetMark(pos int)` moves it. The
maintainer accepted the shape on 2026-11-28.

### D83. A program command can kill text onto the kill ring. Decided.

bash's shell-kill-word and its kin kill as readline's kill commands do.
`Line.Kill(start, end int)` takes the text out of the line and puts it on
the kill ring: a kill by the command that ran just before joins it, and
yank brings it back. The cursor and the mark go to where the text was. The
maintainer accepted this shape on 2026-11-28, and not a way to push any text,
which would not join kills as readline does.

The methods of `Line` that change the line, the mark or the kill ring now
act at once, inside the undo step of the command. `Replace` used to wait
until the command returned. Undo takes back the same changes as before.

### D84. A queued command sees the command before the program's, and a list comes after the typed line. Decided. Amended by D92.

hail found on 2026-11-28 that a second press of bash's `\e/` did not list,
and that menu-complete through `Line.Complete` never went on to the next
completion. readline's complete lists on a second press, and menu-complete
goes on, only when the command that ran last was the same command. The
command that ran last was the program's own. The maintainer accepted the fix
on 2026-11-28.

1. The first command that `Line.Run` or `Line.Complete` queued sees the
   command that ran before the program's command as the command that ran
   last, as bash's commands see rl_last_func.
2. The line is drawn before a list of completions or the output of a
   command, so that the line above the list is the one that was typed even
   when the keys came faster than the line was drawn.

### D85. A program command can print below the line, and can finish the line and have the terminal. Decided.

bash's display-shell-version writes below the line and keeps the line, and
its edit-and-execute-command finishes the line and runs the editor with no
new prompt. `Line.Release` takes the line off the screen and draws a prompt
again, which neither does. The maintainer accepted the shape on 2026-11-28.

1. `Line.Print(text string)` writes text below the line, keeps the line
   above it, and draws the prompt and the line again below the text, as
   rline does for `dump-variables`.
2. `Line.AcceptAndRelease(fn func(rw io.ReadWriter) error) error` draws the
   line as it stands, moves below it, leaves raw mode and calls fn.
   `ReadLine` then hands the line back with what the command made of it,
   whatever the continue function of the program says, and draws nothing
   more: no newline and no prompt follow what fn wrote.

### D86. WithWrapMark turns off the mark at the end of a row that wraps. Decided. Amended by D91.

isocline draws a mark at the end of a row that filled the terminal, and
bash draws none. The maintainer chose on 2026-11-28 an option over a new
default. `WithWrapMark(false)` leaves the mark out. With
`WithMultilineIndent(false)` and empty markers, the rows after the first then
start at the left edge. rline still ends such a row one column before the
edge, where readline fills it, and backlog 87 holds that.

### D87. RunAtPrompt runs work at the prompt. Decided. Amended by D93 and D94.

bash runs a trap, or writes a job notice under `set -b`, while readline
waits for a key, and draws the line again afterwards. hail could do such
work only after the next Enter. The maintainer accepted the shape on
2026-11-28.

1. `Session.RunAtPrompt(fn func(w io.Writer))` is safe to call from any
   goroutine.
2. While `ReadLine` waits for a key, the wait ends, the line goes off the
   screen, and fn runs on the goroutine of `ReadLine`, with w writing where
   the line was. The last line of the prompt and the line are drawn again
   below, with the text and the cursor as they were, as bash draws them with
   rl_redraw_prompt_last_line.
3. When no line is read, fn runs when `ReadLine` next starts, before the
   prompt.
4. The wait ends through a pipe that the read polls beside the terminal on
   Unix, an event that the wait watches beside the console on Windows, and
   a channel under `WithTerminal`. The stop that ends the input is not used,
   because that would end the line.

### D88. Raw mode reads the terminal's settings each time. Decided.

hail found on 2026-11-29, against bash 5.3 on a pseudo-terminal, that a
change that `stty` made at the prompt lasted only until the next prompt.
rline read the settings once, when it opened the terminal, built raw mode
from them, and put them back after every line. readline reads the settings
each time it takes the terminal. rline now reads them each time raw mode
starts on Unix, puts those back when it ends, and builds raw mode from
them. Windows read the console mode each time already.

The maintainer accepted the decision on 2026-11-29.

### D89. The end of a line draws nothing more when the line is drawn as it stands. Decided. Amended by D119.

rline drew the whole line once more at the end of each line, with the prompt
in front, even when nothing had changed. readline only moves the cursor to
the end of the line and writes the newline. hail found that a harness that
waits for the prompt matched the line drawn again, and sent its next key
while rline was out of raw mode.

1. When the line on the screen is the finished line, the cursor moves to its
   end, below the last row, and nothing is written again.
2. The line is drawn once more when it is not drawn as it stands, because
   keys came faster than it was drawn or Ctrl-C emptied it, and when it
   shows a brace that brace matching highlighted, which the last draw takes
   away.

The maintainer accepted the decision on 2026-11-29.

### D90. The prompt is written once, and a draw moves past it. Decided.

readline writes the prompt once and afterwards only moves the cursor past
it. rline wrote the prompt again on every draw, so that a program that
waits for the prompt, as hail's harness does on a pseudo-terminal, took the
copy for the next prompt and sent a key too soon. Under TinyGo, which is
slower, about five of hail's cases lost a key in most runs. hail sent a
prototype, and the maintainer accepted the change on 2026-11-29.

1. rline keeps the first row of the prompt as the screen shows it: the mode
   string, the prompt text and the marker. A draw that would write the same
   moves the cursor past it instead.
2. It forgets it where the screen may no longer show it: when the rows are
   cleared, before the lines of a prompt of several lines, when the width
   of the terminal changes, at the start of each line, and when a draw
   scrolls the first row off the screen. A change of the prompt, such as a
   search, writes it again because it is not the same.
3. The tests that replay the bytes that the C wrote turn this off, because
   the C writes the prompt on every draw, and the corpora hold those bytes.

### D91. Without the wrap mark, rows follow readline's layout. Decided. Amends D86.

hail found that a row ended two columns before the edge, not the one
column that D86 said, and that a row that only wraps started with the
continuation prompt, where bash starts it at the left edge. The maintainer
accepted the change on 2026-11-29.

With `WithWrapMark(false)`, rows follow readline's layout. A row fills the
terminal to its edge. A row that only wraps starts at the left edge with no
continuation prompt, and a row after a newline starts after it. Text that
ends at the edge has an empty row after it, where the cursor goes. A full
row is not cleared to its end, because xterm would clear its last character
too. The default layout stays isocline's, which usql uses. A resize still
measures the rows as isocline lays them out, so that a resize in readline's
layout can leave a row of the old draw on the screen.

### D92. A queued completion counts only a press of the same command. Decided. Amends D84.

hail found that Tab after bash's `\e/`, and `\e/` after Tab, listed at once,
where bash lists in neither case. D84 let a queued command see any command
that ran before. readline's rl_completion_mode compares rl_last_func with
the function that is running. The maintainer accepted the change on
2026-11-29.

1. The first command that `Line.Run` or `Line.Complete` queued sees itself
   as the command that ran last when the key before ran the same program
   command, and sees the program command otherwise.
2. The program command is the command that ran last afterwards, so that a
   Tab after it does not count as a second press.

### D93. bash runs a trap at the prompt only for the signals that readline catches. Decided. Amends D87.

hail checked D87's reason against bash 5.3.20, and it did not hold. bash
runs a trap at once, while readline waits for a key, only for the signals
that readline catches itself, such as WINCH and INT. trap.c tests
RL_STATE_SIGHANDLER. bash then writes the output after the typed line and
does not draw the prompt or the line again. A trap of any other signal,
such as USR1 or CHLD, runs after Enter and before the command. rline's
redraw stays, because hail wants it, and it is rline's own choice, not
bash's. The maintainer accepted the correction on 2026-11-29.

### D94. RunAtPrompt can end the line. Decided. Amends D87.

hail found that a trap that calls exit at the prompt left it to restore the
terminal and to end the program itself. The maintainer chose on 2026-11-29 to
change the signature of `RunAtPrompt` rather than to add a second method.
v0.14.0 had it for a day, before 1.0, and hail was its only user.

1. `RunAtPrompt(fn func(w io.Writer) error)`.
2. When fn returns an error, the line is given up, nothing is drawn again,
   the terminal leaves raw mode, and `ReadLine` returns the error. Before a
   line, the error ends it before its prompt. With no terminal, the plain
   read returns it.
3. What else `RunAtPrompt` asked for waits for the next line.

### D95. rline compiles for WASI preview 2 with TinyGo. Decided. Amended by D115.

hail builds for WASI preview 2 with TinyGo 0.44.0. TinyGo builds that target
as GOOS=linux and GOARCH=arm, with the build tag `wasip2`. So every file
tagged `unix` or `linux` compiled there, and `golang.org/x/sys/unix` does
not compile for it. The maintainer chose on 2026-11-29 to support the target.

1. Each file that imports `golang.org/x/sys/unix` leaves out `wasip2`:
   `tty_posix.go` and `sys_unix.go` are `unix && !aix && !wasip2`, and
   `tty_sysv.go` and `tty_sti.go` say `(linux && !wasip2)` where they said
   `linux`. The tests that go with them change the same way.
2. `tty_other.go` and `termsize_other.go` are
   `(!unix || aix || wasip2) && !windows`. wasip2 reads plain lines, as
   wasip1 and plan9 do, and a program can give a terminal with
   `WithTerminal` (D79).
3. Go has no GOOS for wasip2, so `tools/systems.txt` cannot hold it, and CI
   has no TinyGo. `TestNoSystemCallsUnderWASIP2` reads every build line
   with the tags that TinyGo 0.44.0 sets for the target. It fails when a
   file that the target takes imports `golang.org/x/sys/unix`, or when the
   two files of item 2 are left out.

`tinygo build -target=wasip2` of `_examples/bash` was checked by hand up to
the link step. The link needs wasm-tools, which was not on the host.

### D96. Each row after a newline can have its own prompt. Decided.

usql draws psql's PROMPT2 on each row of an entry. Its `%R` shows the state
of the text before the row, such as `'` inside a string, and its `%l` shows
the number of the row. rline had one continuation marker for every row
(backlog 33). readline has nothing like this, so this is rline's own API, for
usql (D16). The maintainer accepted the design on 2026-11-30.

1. `WithRowPrompt(rowPrompt func(before string) string)`. rline calls it for
   each row that starts after a newline, with all the text of the line
   before that row, the newline included. What it returns is the prompt of
   that row, in place of the continuation marker. The program reads its own
   settings inside the function, so the Session has no setter.
2. A row that only wraps keeps what it had: the continuation marker in
   isocline's layout, and nothing in readline's (D91).
3. rline calls the function again whenever the text changes, so an edit on
   an earlier row or a paste changes the prompts after it, and again for
   each line that is read. D90 writes only the prompt of the first row once,
   so the two do not meet.
4. Every row after the first is as wide as the widest of their prompts, and
   a narrower prompt is padded on the left, as the continuation marker is.
   With `multilineIndent` on, the rows still line up under the first
   prompt. So the layout in `internal/text`, which the corpus of the C
   tests, keeps one width for the rows after the first. The cost is that
   when a wider prompt appears, as when the row count gains a digit, the
   rows above it move to the right. psql does not do that. The maintainer
   chose this over a width for each row, which would change the layout.
5. The prompt is plain text, written in the style of the continuation
   marker, as the marker is.

### D97. docs/BACKLOG.md is the queue for rline, fed by requests from usql and other sessions. Decided. Amends D35.

D35 made the usql issues with the `readline` label the queue that rline
plans against. usql takes no issues since 2026-11-04, and issues are
switched off on `xo/usql`, so the label and its list are gone. Backlog item
25 found this on 2026-11-30. The maintainer chose on 2026-11-30 what takes the
place of the queue.

1. [BACKLOG.md](BACKLOG.md) is the queue for rline. Each item says where it
   came from.
2. The usql session and other peer sessions send their requests to this
   repository. A request that rline does not do at once becomes an item in
   [BACKLOG.md](BACKLOG.md), and the item names the session that asked.
3. The usql issues that D35 sorted stay in [USQL.md](USQL.md) as they were.
   They are a record, and no longer a queue.

### D98. rline waits for the rest of a key sequence as readline does. Decided. Amended by D109.

The decoder waited 100 ms for the byte after an escape, and 10 ms for each
byte after that. usql found on 2026-11-04 that the Delete key, `ESC [ 3 ~`,
with its bytes 30 ms apart, became other keys, so that `select abc def`
became `select abc DEf` (backlog 81). The maintainer decided on 2026-11-30
that rline waits as readline waits.

readline's manual says this of `keyseq-timeout`: when the keys read so far
form a complete sequence and can also start a longer one, readline waits
that many milliseconds for more, and then uses the shorter sequence. The
default is 500. A value of zero or less, or one that is not a number, waits
until another key comes. Where the keys only start a longer sequence,
readline waits for the next key however long it takes. bash 5.3, run under
a pseudo-terminal on 2026-11-30, showed the rest:

1. The bytes of the Delete key 30 ms apart and 1000 ms apart both deleted a
   character. Esc, then f two seconds later, was M-f in emacs mode.
2. In vi insert mode a lone Esc acted after 500 ms, after 1000 ms with
   `keyseq-timeout` at 1000, and after 50 ms at 50. At 0, at -1 and at
   `abc` it acted at once. An Esc then x 300 ms apart ran a binding of
   `\ex`, and 700 ms apart they were two keys.
3. In emacs mode, with `\C-t` and `\C-tq` both bound, `\C-t` ran after
   500 ms. At 0, -1 and `abc` it waited for the next key.
4. In an incremental search, Esc and f 100 ms apart were M-f, which ended
   the search and moved forward a word. 105 ms apart, the Esc ended the
   search and the f was typed. `keyseq-timeout` at 0, 50, 500 and 2000 did
   not change this.
5. bash's `bind -v` printed `keyseq-timeout` as 0 for `abc` and for -1, and
   as 250 for `250x`.

So rline does this:

1. A key sequence that is bound and could go on to a longer one waits
   `keyseq-timeout` for the next key, and then runs as it stands. A key
   sequence that only starts a longer one waits for the next key. This
   holds in the keymap of the line, and in the decoder after an escape,
   because the sequences of a terminal's keys start with Esc.
2. The decoder asks the line how long to wait after Esc, and after `ESC [`
   and `ESC O`. In emacs mode a lone Esc only starts a sequence, so it waits
   for the next byte, as readline waits. In vi insert mode Esc is bound, so
   it waits `keyseq-timeout`, or acts at once when that is zero or less.
   Each byte after `ESC [` or `ESC O` waits until it comes.
3. An incremental search waits 100 ms after Esc for the next key, whatever
   `keyseq-timeout` says. A command that reads the next key itself, such as
   `quoted-insert`, and a prompt of the line's own, such as that of
   `execute-named-command`, take a key as it comes and do not wait.
4. What a terminal sends whole still waits 10 ms for each byte: the rest of
   a character of UTF-8, the sequence after a second escape, and an
   operating system command. isocline's completion menu waits 100 ms after
   Esc, 200 ms on macOS, as before. readline has neither of these, so they
   do not change.
5. `keyseq-timeout` is a variable of the line. An inputrc file,
   `Session.SetVariable` and `ParseAndBind` set it, and it is read as bash
   reads it, so that `dump-variables` and `Session.Variables` show the wait
   that rline uses. A Session with `WithTerminal` waits in the same way.

A lone Esc in vi insert mode now acts after 500 ms, where it acted after
100 ms, because readline acts after 500 ms. A user who wants it sooner sets
`keyseq-timeout` lower. This closes backlog items 61, 64, 68 and 81.

### D99. The history leaves lines out as bash's HISTCONTROL and HISTIGNORE do, and its file has a limit of its own. Decided. Amends D72, amended by D103 and D159.

The usql session asked on 2026-11-30 for the history keys of hail's
`config.yaml`, and the maintainer approved the request on that day. rline
gives the parts that the config module of D101 needs for them. The manual of
bash is the reference for what they do (D47).

1. `WithHistoryControl` takes a `HistoryControl`. Its values are
   `HistoryIgnoreSpace`, `HistoryIgnoreDups` and `HistoryEraseDups`, and
   `HistoryIgnoreBoth` is the first two. Each one has the meaning of the
   value of `HISTCONTROL` that it is named for. The zero value leaves out no
   line. bash 5.3, run on 2026-11-30, showed that only a space counts for
   ignorespace. A line that starts with a tab goes in.
2. `WithHistoryFilter` takes a function of the line and of the newest
   entry. The line goes in when the function returns true. It runs after
   the control, as bash tests `HISTIGNORE` after `HISTCONTROL`, and the
   newest entry is what the `&` of `HISTIGNORE` matches. rline matches no
   pattern itself. The config module builds the function from the matcher
   of hail (D101).
3. The control and the filter apply to the lines that `ReadLine` adds and
   to the lines of `AddHistory`. bash 5.3 applies them to `history -s` too,
   which a run on 2026-11-30 showed. Under D72, `AddHistory` added every
   line that the rule for copies kept, so this amends D72.
4. The rest of D72 does not change. Without `WithHistoryDuplicates`, a line
   that is in the history already moves to the end. `HistoryEraseDups`
   takes the earlier copies out even with `WithHistoryDuplicates`. A
   program that wants the behavior of bash gives
   `WithHistoryDuplicates(true)` and the control.
5. `ReadLine` takes out the entry that stands for the line, and then adds
   the line if it keeps it. Before, it added the line and took it out
   again. Under the rule of D72 for copies, that took an earlier copy out of
   the history when Ctrl-C gave the line up or the line was one character.
   `ReadLine` still adds no line shorter than two characters.
6. `WithHistoryFileLimit` writes at most the newest n entries to the file,
   as `HISTFILESIZE` does. A limit of zero or less writes an empty file, as
   `WithHistoryLimit` holds nothing at zero or less. The default writes
   every entry. rline writes the file from the history, so the file never
   holds more entries than the history.
7. `NoHistoryLimit` is the limit of the two options that holds every entry,
   as a negative `HISTSIZE` or `HISTFILESIZE` does. It is `math.MaxInt`. A
   negative limit keeps its old meaning, so no program that calls
   `WithHistoryLimit` changes. The other form was a new switch, such as
   `WithUnlimitedHistory`. A constant keeps one option for one setting, and
   the parameter keeps the name of its field (D26, D27).

### D100. WithInputrcLines applies lines of an inputrc file after the user's file. Decided. Amended by D104.

The usql session asked on 2026-11-30 for a way to give rline the key
bindings of `config.yaml`, and the maintainer approved the request on that
day. The config module gives `editor.bindings` and `editor.vi` to rline this
way (D101).

1. `New` reads the inputrc file of `WithUserInputrc` or `WithInputrcFile`,
   and then applies the lines of `WithInputrcLines` as one more file. So
   the lines win over the file of the user, as hail D14 says of
   `config.yaml`. The lines apply when there is no file too.
2. D41 does not change. The lines come after its third step, the inputrc
   file of the user, and its fourth step takes the editing mode that the
   lines leave.
3. The lines start in the keymap of the editing mode that the file left, as
   readline reads a file in the keymap in use. The parser of inputrc starts
   in emacs, so rline puts a line that names the keymap in front of them.
4. A line that cannot be parsed gives a notice, with its number in the
   lines, counted from 1. The lines after it still apply. A command or a
   variable in the lines that rline does not support gives a notice, as it
   does in the file. A file that a line includes gives its own name and
   line numbers.
5. C-x C-r reads the file again, and then applies the lines again.

### D101. The module github.com/xo/rline/config holds the history and editor stanzas that usql and hail share. Decided. Amended by D102, D106 and D145.

The usql session asked on 2026-11-30 that usql and hail read the `history`
and `editor` stanzas of their `config.yaml` from one package, with the same
keys and the same behavior, so that the two programs cannot drift. The
maintainer approved the request on 2026-11-30. hail ships these keys today,
under hail D14, hail D27 and hail D33.

1. The package is in `config/`, which is a module of its own, so that the
   module of rline does not need transit (D7). The package requires
   `github.com/xo/transit/styles`, and so Go 1.27.1. The module is released
   with tags of the form `config/vX.Y.Z`. While it is developed, its
   `go.mod` requires rline and replaces it with `../`. A release has no
   replace directive (D38). "The config module" in [LAYOUT.md](LAYOUT.md)
   gives the steps of a release.
2. `History` and `Editor` are plain structs. They carry the `ox` tags that
   hail reads `config.yaml` with, in the form of hail's `env/config.go`, and
   the `yaml` tags that goccy/go-yaml reads, which usql uses. The package
   imports neither library. A program built against both libraries on
   2026-11-30 read the same file into the same values with each.
3. The keys are these. `history.file` is a string. `history.size` and
   `history.file_size` are counts, as a number or a string: a number below
   zero is no limit, zero keeps none, and empty leaves the default.
   `history.control` is a list of ignorespace, ignoredups, ignoreboth and
   erasedups. `history.ignore` is a list of the patterns of bash.
   `history.extglob` is a boolean that says whether `history.ignore` reads
   the forms of extglob. It is off by default, and it is new: the maintainer
   chose it on 2026-11-30. `editor.vi` and `editor.color` are booleans, and
   color is on by default. `editor.style` is the name of a bundled style or
   the path of a style file of transit. `editor.styles` maps a capture name to
   a style. `editor.bindings` is a list of the lines of an inputrc file.
4. With no `history.control`, every line goes into the history, as in bash
   with `HISTCONTROL` unset. The maintainer decided this on 2026-11-30, for
   usql too. So the options of the history always hold
   `WithHistoryDuplicates(true)`.
5. Each program keeps its default for `history.file` and its variable of
   the environment. usql has `$XDG_STATE_HOME/usql/history` and
   `USQL_HISTORY`, and hail leaves `HISTFILE` to bash. The program gives its
   file to the package.
6. `editor.vi` is the line `set editing-mode vi` in `WithInputrcLines`,
   after `editor.bindings`, so that `config.yaml` wins over the inputrc file
   of the user. D41 does not change. The package puts the same line in
   front of the bindings too, so that a binding goes to the keymap of vi
   mode, as hail D27 says and as hail does today. The maintainer did not
   decide that part. The fifteenth question below asks them.
7. A bad value gives a warning of the form `config.yaml: KEY: message`, and
   the default applies. A style that cannot be read gives a warning, and the
   colors come from onedark. The package prints nothing. The program prints
   the warnings.
8. The program gives a lookup for the names of bundled styles. usql gives
   `styles.Get`. hail gives its generated table, so that it links only the
   entries of its captures (hail D33). The package never calls `styles.Get`,
   and a test shows that a program that uses the package does not link the
   bundled styles.
9. `history.ignore` waits. hail is moving its matcher to the module
   `github.com/xo/hail/pattern`, as `MatchHistIgnore`, and the tag
   `pattern/v0.1.0` does not exist yet. The package reads
   `history.ignore`, and gives a warning that it does not apply yet. When
   the tag exists, `HistoryOptions` builds the filter of D99 from
   `MatchHistIgnore`, at the comment that marks the place.
10. `tools/lint/go.mod` asks for Go 1.27.1, so that the linter is built
    with a Go that can analyze the module. CI and `tools/lint.sh` run the
    checks inside `config/` as well.

### D102. editor.vi gives set editing-mode vi before editor.bindings and after them. Decided. Amends D101.

The maintainer answered the fifteenth question on 2026-11-30. The config
module keeps both of the lines that point 6 of D101 describes, and backlog
item 97 is done.

1. The line `set editing-mode vi` in front of `editor.bindings` puts a
   binding that names no keymap in the keymap of vi mode, as hail D27 says
   and as hail does today. Without it, such a binding goes to the keymap of
   the mode that the inputrc file of the user chose.
2. The same line after the bindings makes vi mode win over a
   `set editing-mode emacs` in the inputrc file of the user or in the
   bindings, so that `config.yaml` wins, as hail D14 says.
3. D101 left the first line to the maintainer, and they kept it. The case "vi
   with bindings" of `TestViWinsOverTheUserInputrc` in `config/config_test.go`
   holds both lines: `tools/mutate.sh` removed each line in turn, and the
   test failed each time.

### D103. With WithHistoryControl, ReadLine keeps every line that is not empty. Decided. Amends D99.

The maintainer answered the fourteenth question on 2026-11-30, and backlog
item 96 is done.

1. A program that gives `WithHistoryControl`, at any value and the zero
   value too, gets the rule of bash: `ReadLine` adds every line that is not
   empty. A line of one character goes in, and so does a line of only
   spaces. The control and the filter of D99 then decide about it, as they
   decide about every other line.
2. Without `WithHistoryControl`, `ReadLine` keeps the rule of isocline: a
   line of two characters or more. So no program that does not ask for the
   change sees it. Point 5 of D99 said that `ReadLine` adds no line shorter
   than two characters. That now holds only without the option.
3. bash 5.3 was run as `bash --norc -i` under a pseudo-terminal on
   2026-11-30, with each value of `HISTCONTROL`. With `HISTCONTROL` unset,
   empty, ignoredups or erasedups, it kept a line of one character, a line
   of one space, a line of three spaces and a line of one tab. It left out
   an empty line under every value. Under ignorespace and ignoreboth it
   left out the lines of spaces, because they start with a space, and kept
   the line of a tab. erasedups took out the earlier copy of a line of three
   spaces. rline does the same, because its control already treats a line
   of spaces as a line that starts with a space.
4. An empty line never goes in, nor a line that Ctrl-C gave up.
   `AddHistory` has no rule of length, and does not change.
5. The config module always gives `WithHistoryControl` (D101), so usql and
   hail keep a line of one character, as bash does.

### D104. Each line of the inputrc file that cannot be parsed is a notice in the form of readline. Decided. Amends D50 and D100, amended by D108.

The maintainer chose this on 2026-11-30 for backlog item 85, which is done in
part. Point 5 says what is left.

1. Each line of the file of `WithInputrcFile` that the parser of inputrc
   cannot parse is a notice. `New` still succeeds, and the lines after it
   still apply, as readline reads on past such a line. C-x C-r reads the
   file again and gives the notices again.
2. The form is that of readline. bash 5.3 was run on 2026-11-30 with
   `INPUTRC` naming a file with bad lines, and printed
   `readline: FILE: line N: MESSAGE` for each one. The notice of rline is
   `FILE: line N: TEXT: MESSAGE`, without `readline: `, because the program
   prints the notice under its own name. TEXT and MESSAGE are what the
   `ParseError` of inputrc holds, so the words that say what is wrong are
   those of inputrc, not those of readline.
3. The notices of `WithInputrcLines` take the same form, with "the inputrc
   lines of the program" in the place of the file, such as "the inputrc
   lines of the program: line 2: ed: invalid editing mode". Point 4 of D100
   had a comma after the name and no colon.
4. The faults of the parser come first, in the order of their lines. What
   rline does not support comes after them, sorted, as before. Before, all
   the notices were sorted together, and that put line 10 before line 2.
5. The file of `WithUserInputrc` gives no such notice yet. In inputrc
   v0.9.0, `UserDefault` and `ParseFile` keep the faults of the parser and
   return nil, and the faults of a file that `$include` reads are lost in
   every case. rline does not find the file of the user itself to get around
   this, because that copies the rules of `UserDefault`, and the maintainer
   wants such faults fixed in inputrc. Backlog item 100 holds the change to
   inputrc that the rest waits for.
6. D50 said that `Notices` lists what rline does not support. It now lists
   the lines that cannot be parsed as well.

### D105. Each save of the history removes the temporary files that rline left beside it. Decided.

The maintainer chose this on 2026-11-30 for backlog item 78, which is done.

1. A save writes a temporary file beside the history file and renames it
   over the file (D21). A program that is killed between the two steps
   leaves the temporary file. Two `uitest` runs left one each on
   2026-10-30.
2. Each save now removes such files before it makes its own. It removes a
   file only when all of these are true: the file is in the directory of
   the history file, it is a regular file, its name is one that
   `os.CreateTemp` makes from the pattern of the save, and it last changed
   more than an hour ago. The pattern is a dot, the name of the history
   file and a dot. `os.CreateTemp` puts a number of 32 bits after it, in
   decimal, with no sign and no leading zero.
3. The hour keeps the file of a save that another program makes at the
   same time, such as a second usql with the same history file.
4. rline sets no signal handler. A file that cannot be read or removed
   stays, and the save goes on.
5. The documentation of `os.CreateTemp` says that a random string goes in
   place of the last `*` of the pattern, or at its end. It does not say
   that the string is a decimal number. `TestTempNamesMatchCreateTemp`
   makes names with `os.CreateTemp` and makes sure that rline knows each
   one, so a change in Go fails a test and does not leave files behind.

### D106. history.ignore applies, through the matcher of hail at a pseudo-version. Decided. Amends D101.

hail moved its matcher of the patterns of bash to the module
`github.com/xo/hail/pattern`, at commit 908e67b on the main branch of
hail. The module has no tag. The maintainer chose on 2026-11-30 that the
config module requires it now, as the pseudo-version
`v0.0.0-20261129235947-908e67b186a6`. They decide before the release of
`config/v0.1.0` whether hail tags it first. This amends point 9 of D101,
and backlog item 98 is done.

1. `HistoryOptions` gives `rline.WithHistoryFilter` when `history.ignore`
   is not empty. The filter keeps a line that
   `pattern.MatchHistIgnore(h.IgnoreList(), line, previous, mode)` does not
   match. `mode` holds `pattern.ExtGlob` when `history.extglob` is on. The
   warning "not applied yet" is gone.
2. `mode` holds `pattern.UTF8` when the locale is UTF-8, as bash matches
   characters in a UTF-8 locale and bytes in any other. The locale comes
   from the first of `LC_ALL`, `LC_CTYPE` and `LANG` that is not empty, as
   the C library takes it. It is UTF-8 when its codeset, after the dot and
   before any `@`, is UTF-8 or utf8 in any case. macOS also takes the bare
   name UTF-8. The package does not ask the system whether the locale
   exists.
3. `Program.Getenv` gives the three variables, and nil is `os.Getenv`. It
   is the one new field. hail, a shell, gives the variables of its shell, so
   that `LC_ALL=C` typed at its prompt applies to the next line, as in
   bash. The locale is read again for each line for this reason. A switch
   of UTF-8 on or off was the other form. It would make each program decide
   the locale itself.
4. bash 5.3 was run as `bash --norc -i` under a pseudo-terminal on
   2026-11-30, with `HISTIGNORE` set to plain globs, `[[:space:]]*:true`,
   `&`, `&:ls`, `a\:b:c`, `'a:b':c`, `ls::x`, extglob forms with and without
   `-O extglob`, and `?` in several locales. `TestHistoryIgnoreMatchesAsBash`
   in `config/config_test.go` holds what `history` printed after each run.
   A colon inside a bracket expression or quotes does not split the list,
   and the quotes stay in the pattern, so `'a:b'` matches only the text
   with the quotes. `&` matches a line that is the same as the line before
   it. An empty pattern matches nothing.
5. One run disagrees with the matcher at 908e67b. With extglob off, bash
   splits `@(a:b|c)` at its colon, so it leaves out the lines `@(a` and
   `b|c)` and keeps `@(a:b|c)`. The matcher never splits inside the
   parentheses of an extglob form, whatever the mode. The case is in the
   test, and skips with a message that names backlog item 101 until hail
   fixes it. The other runs agree.
6. The pattern module asks for Go 1.27.4, so `config/go.mod` now asks for
   Go 1.27.4, where D101 said 1.27.1. `tools/lint/go.mod` asks for 1.27.4
   too, so that the linter can analyze the module, as point 10 of D101
   says. The module of rline still asks for Go 1.25.0.
7. hail fixed the disagreement of point 5 on 2026-11-30, at commit b5032a7
   of its main branch, still with no tag: its splitter skips an extglob
   form only with `pattern.ExtGlob`. The config module requires
   `v0.0.0-20261130010143-b5032a75d6dd`, the case no longer skips, and
   backlog item 101 is done.

### D107. rline draws the active region as readline 8.3 does. Decided. Amends D66.

The maintainer chose on 2026-11-30 that rline draws a paste in standout, from
`active-region-start-color` to `active-region-end-color`, until the next
key, while `enable-active-region` is on, and that an inputrc file can turn
it off. They asked for the other cases of readline to follow as far as bash
shows them. bash 5.3 was run as `bash --norc -i` under a pseudo-terminal
with `TERM=xterm` on 2026-11-30, and its output was read for each key.
D66 said that rline does not draw the region, and backlog item 80 is done.

1. A bracketed paste makes the pasted text the active region. So does a
   match of an incremental search while the search shows it, and the line
   that a non-incremental search finds, with the match as the region. The
   searches of `history-search-backward` and
   `history-substring-search-backward` show no region, nor do `set-mark`
   and a yank. `enable-active-region off` stops all of these.
2. `exchange-point-and-mark` makes the region active as well, and bash
   showed it so with `enable-active-region off` too. rline follows bash.
3. The next command that is complete ends the region, and the line is
   drawn again without it. A numeric argument, `universal-argument`,
   `clear-screen` and `redraw-current-line` keep it. A key that starts a
   longer sequence, and a command that reads a key of its own, such as
   `quoted-insert`, keep it until the command is complete. Accepting the
   line ends it. A search that fails, or that a key ends, shows none.
   `clear-display` draws the region, and the region then ends.
4. rline writes the start color, the text of the region and the end color,
   in each row that holds part of the region, as bash does. The text of the
   region has no color of the highlighter or of brace matching. The two
   colors go out with color off as well, because readline writes them
   whatever the colors of the program. The colors come from terminfo, as
   D65 says, and an inputrc file can set them, with escapes such as `\e`
   read. bash wrote ESC [01;33m for `"\e[01;33m"`.
5. A terminal with no standout and no colors in an inputrc file, as every
   Windows console is, shows no region, and the line is drawn as before.
   A line that has no region is drawn as before in every case.
6. A line given up with Ctrl-C keeps its region on the screen, as bash
   left it. The next line starts with none.
7. bash put the cursor at the start of the match of a non-incremental
   search, and the mark at its end. rline put the cursor at the start of
   the line and the mark at the length of the text, which agreed with the
   corpus only because each case matched at the start of a line. The
   probe has two new cases, `nisearch-middle` and
   `nisearch-middle-again`, which readline 8.3 recorded as bash showed it,
   and rline now matches them. vi mode does not change.
8. `TestActiveRegionAsBash` in `internal/readline` holds which commands
   start and end the region, and `TestTheActiveRegionIsDrawnAsReadline` and
   `TestTheActiveRegionColors` hold how it is drawn.

### D108. rline uses inputrc v0.11.0, and each notice of a line at fault has the words of readline. Decided. Amends D104, amended by D109.

The maintainer chose on 2026-11-30 to move rline from github.com/xo/inputrc
v0.9.0 to v0.11.0, and to skip v0.10.0, whose API they did not accept. v0.11.0
holds the changes to inputrc that backlog item 100 asked for, and that
item is done. bash 5.3.20 was run on 2026-11-30 with `bind -f`, and with
`INPUTRC` under a pseudo-terminal, on files with lines that readline
cannot parse.

1. `ParseFile`, `UserDefault`, `ParseBytes` and `Parser.Parse` return
   every fault of a parse as one error that holds a list of them, in the
   order of their lines. Each fault is a `*inputrc.ParseError`. The faults
   of a file that `$include` reads are in the list too, with the name of
   that file and its own line numbers. An error that is not a list means
   that the file could not be read.
2. The file of `WithUserInputrc` now gives a notice for each line that
   cannot be parsed, as the file of `WithInputrcFile` does. A file that
   either of them includes gives notices too, and so does a file that a
   line of `WithInputrcLines` includes. Point 5 of D104 is done. A file
   that cannot be read is one notice, as before, and `New` still succeeds.
3. The notice is `FILE: line N: MESSAGE`, where MESSAGE is what
   `ParseError.Message` returns. D104 chose `FILE: line N: TEXT: MESSAGE`
   because inputrc had only its own words. v0.11.0 gives the words of
   readline, so the notice is now what readline prints, without
   `readline: `. This follows the reason of D104: the form of readline.
   bash printed ``editing-mode: could not set value to `nothing'`` where
   rline printed `nothing: invalid editing mode`.
4. A variable that readline does not have is now a fault of its line, as
   bash reports it: `nosuch: unknown variable name`. rline gave
   `the variable nosuch is not supported` for it before. rline keeps no
   value for such a variable, so `Variables` does not list it, as
   `bind -v` does not. `isearch-terminators` is a variable of readline
   that has no default, and `SetVariable` and `ParseAndBind` now take it,
   as bash's `bind` does.
5. inputrc now refuses `set keymap` with a keymap that readline does not
   have, and the keymap stays as it was. bash binds the lines after it in
   the keymap in use, and so does rline. A directive such as `$foo` is a
   fault, and so are `set editing-mode` with no mode or a bad one, and
   `set comment-begin` with no value. A key name with a space and no colon,
   such as `\C-xd end-of-line`, is skipped without a word. bash showed
   each of these.
6. `ParseAndBind` still applies nothing when any of the line is at fault.
   The parser stops at the first fault. A variable that readline does not
   have still gives `ErrUnknownVariable`, as `SetVariable` gives it.
   `ReadInputrc` returns the list of faults in its error, after the rest of
   the file applies, and a file that cannot be read is the error alone.
   `errors.As` finds each `*inputrc.ParseError` in it.
7. inputrc does not yet match readline in four places, and
   [BACKLOG.md](BACKLOG.md) holds them. rline does not work around them.
   `TestInputrcFileNamesTheLineAtFault` and
   `TestUsersInputrcNamesTheLineAtFault` hold the notices.

### D109. rline uses inputrc v0.11.2, and takes the value of each variable from it. Decided. Amends D98 and D108, amended by D129.

The maintainer chose on 2026-11-30 to move rline, the config module and the
transit example from github.com/xo/inputrc v0.11.0 to v0.11.2, and to skip
v0.11.1, which v0.11.2 followed on the same day. They also chose that
rline gives the parser of inputrc each variable with its real type, and
takes the value that the parser gives. rline does not read the text of a
value itself, because their rule is that rline does not work around inputrc.
bash 5.3.20 was run on 2026-11-30 with `INPUTRC` and with `bind`.

1. rline gives the parser every variable of readline with its value now:
   on or off as a bool, a number as an int, and text as a string. This
   holds for all six paths: the file of `WithInputrcFile`, the file of
   `WithUserInputrc`, `WithInputrcLines`, `ReadInputrc`, `ParseAndBind`
   and `SetVariable`. Backlog item 104 had rline give each number variable
   as text and read the number itself, and that part is gone.
2. inputrc v0.11.2 reads a number as the C function atoi reads it on a
   64-bit system. Spaces at the start are skipped, a sign can come next,
   and the digits are read up to the first character that is not a digit.
   A number too large for 64 bits becomes the largest or the smallest one,
   and the low 32 bits are kept as a C int. So `12abc` is 12, `+8` is 8,
   `1.5` is 1, `abc` is 0, `4294967297` is 1 and `2147483648` is
   -2147483648, as bash printed them.
3. inputrc then gives each number variable the lowest value that readline
   gives it. `history-size` below zero is -1, so
   `set history-size 99999999999999999999` gives -1. `keyseq-timeout`,
   `completion-query-items` and `completion-prefix-display-length` below
   zero are 0. `completion-display-width` has no lowest value. bash printed
   each of these. An on or off variable with no value is on, as in bash.
4. `keyseq-timeout` is read in the same way, and the line takes the value
   that inputrc gives. rline no longer reads it itself, as point 5 of D98
   said it did. `Session.Variables` and `dump-variables` still show what
   bash's `bind -v` shows, such as 0 for `set keyseq-timeout -1`. A value
   of zero waits for the next key, as point 2 of D98 says.
5. An `$include` of a file that cannot be read gives no notice, and the
   lines after it apply. bash printed nothing for a missing file or for a
   directory. In v0.11.0 a file that existed and could not be read was a
   notice. A file of `WithInputrcFile` or `WithUserInputrc` that cannot be
   read is still one notice, as point 2 of D108 says.
6. An `$include` nested deeper than 16 files is a fault of its line, with
   the words of inputrc, `$include nesting too deep`, and the parse goes
   on. readline has no limit: bash ended with a segmentation fault on a
   file that includes itself. Before, inputrc called itself until the stack
   ran out. Backlog item 103 is done.
7. A colon or a space ends a key, in the quoted form and in the form with
   a name. `"\C-xa" end-of-line` binds `\C-xa`, and `Control-a end-of-line`
   binds `\C-a`, as bash's `bind` does. Point 5 of D108 said that readline
   skips `\C-xd end-of-line`. That was wrong: bash binds `\C-x`, the key
   before the space, and inputrc v0.11.2 does the same.
8. A macro with no closing quote now has the words of readline:
   `` `"abc': missing closing quote for macro ``.
9. inputrc still differs from readline in one place, and backlog item 102
   holds it: an empty number. bash printed 100 for
   `set completion-query-items`, -1 for `set completion-display-width` and
   500 for `set history-size`, and inputrc gives 0 for each.
   `TestVariablesReadAsReadlineDoes` holds the values of bash, and skips
   these three cases with the fault in the message. Backlog item 107, a
   number too large for an int, is done.

### D110. tty-status rings the bell on every Unix system, as bash does on Linux amd64. Decided.

`tty-status` is a command of readline 8.3, and readline's manual does not
describe it. On BSD and macOS the status character of the terminal, Ctrl-T,
makes the kernel write a status line on the terminal: the load, the command
in front and the time it used. Linux has no status line. Backlog item 69
asked rline to do what readline does with `tty-status`.

The maintainer decided on 2026-11-30, in their words: "let's make this
consistent across \*nix, not on individual OS/platforms. what is done on
Linux? follow bash on linux amd64 as the primary oracle". D113 states the
general rule.

1. `tty-status` rings the bell on every Unix system, and changes nothing in
   the line or on the screen. It draws nothing again. A terminal from
   `WithTerminal` gets the same.
2. bash 5.3.20 on this Linux amd64 host, under a pseudo-terminal, wrote
   only the bell byte, 0x07, for `"\C-xt": tty-status` after `ab` on
   2026-11-30. It drew nothing again, and the next key went on the end of
   the line. readline 8.3 changed nothing in the line in
   `testdata/readline-emacs.txt`.
3. bash on FreeBSD 14.5 and on macOS 15.8.1 asked the kernel for a status
   line on 2026-11-30. The row it lands on differs by kernel: FreeBSD
   starts a new row for it, and macOS runs it on after the typed text. So
   bash does not behave the same on two Unix systems, and rline follows
   Linux on all of them.
4. rline makes no system call for `tty-status`. An earlier form of this
   decision called the `TIOCSTAT` ioctl in `tty_bsd.go` on darwin and the
   four BSDs, and drew the line again below the status line. That code and
   its tests were never committed, and are gone.
5. `TestTTYStatusRingsTheBell` holds point 1 on every system: the bell
   rings once, the line is the same, and the terminal gets the same bytes as
   when the same line is typed without `tty-status`.

### D111. Each byte from a terminal that does not send UTF-8 is one character. Decided.

The maintainer chose option A on 2026-11-30. The rest of this decision is as
it was written before they chose, and the end of it says what was built.

Backlog item 83 found that on a terminal that does not send UTF-8, two
bytes that happen to form a UTF-8 character become one character in the
line. `ReadLine` then drops them. The maintainer chose on 2026-11-30 to fix
it. On such a terminal, bytes never merge into one character, and every byte
typed comes back out of `ReadLine` as it was typed. The maintainer also asked
that the work stop before it changes how the buffer holds such bytes. Every
fix does that, so this decision holds the options, and nothing is built.

bash 5.3.20, with readline 8.3, ran `read -e` under a pseudo-terminal on
this Linux host on 2026-11-30, with no inputrc. The locale
`en_US.ISO-8859-1` (Latin-1) was built with `localedef` for the test. These
are the results:

1. Each byte is one character. The bytes C3 A9, then Left, then X, gave
   the line C3 58 A9. Backspace after C3 A9 took off A9 and left C3.
2. readline writes each byte above 0x7f to the screen as the byte itself,
   and gives it one column. This is also true for 0x85, a control
   character in Latin-1. readline wrote the byte and moved back over it
   with one backspace.
3. The line holds exactly the bytes that were typed.
4. The bytes E9 and FC, which are é and ü in Latin-1, are letters. Alt-B
   stopped in front of them. In a UTF-8 locale the same bytes alone are
   not letters.
5. In the Big5 locale `zh_TW.big5`, the bytes A4 A4 were one character
   of two columns. readline reads the encoding of the locale, and rline
   has no tables for an encoding such as Big5.
6. In the C and POSIX locales, readline read a byte above 0x7f as a key
   with Meta. bash rang the bell and put nothing in the line. rline counts
   C as UTF-8, as isocline does, and POSIX as not UTF-8. Backlog item 110
   holds this.

The buffer holds a byte that is not UTF-8 as the byte itself. Every
function that walks the buffer, in `internal/text` and in
`internal/readline`, reads it as UTF-8. Two such bytes that form UTF-8
are therefore one character to all of them. A fix must change what the
buffer holds for such a byte, or how the walkers read it. Both are the
QUTF-8 format, so the maintainer's condition applies to each option.

Option A: bytes are characters. This is the recommendation.

1. The buffer holds the bytes as it does now. When the terminal does not
   send UTF-8, every function that walks the line reads each byte as one
   character. These are `NextOfs`, `PrevOfs` and the functions built on
   them in `internal/text`, the layout of rows, and the walkers in
   `internal/readline/line.go`, `vi.go` and `commands.go`.
2. An escape sequence stays one character. A byte below 0x20, and 0x7f,
   keep the width they have now. Every other byte takes one column.
3. Every byte above 0x7f is a letter. That is true of the letters of
   Latin-1 and of KOI8-R, but not of a few signs such as × and «. rline
   cannot read the character classes of the locale.
4. `ReadLine` returns the buffer as it is, and does not drop text through
   `DecodeFromLocale` any more. This is a departure from the C, which
   returns what its `fromutf8` gives.

Option A does what readline does in points 1 to 4. The decoder, the
codec, the history file and the text that a completer or a highlighter
gets do not change: they hold the bytes, as they do today. Every corpus of
the C replays the UTF-8 mode, so none of them changes. Option A is the
largest change. The mode must reach about 30 calls outside
`internal/text`. Text from the program, such as a completion in UTF-8, is
measured one column for each byte. A terminal that reads one byte as one
character shows it that way.

Option B: the bytes are read as Latin-1.

1. The decoder reads the byte b as the character U+00b, so the buffer
   holds UTF-8 only. The QUTF-8 codec does not change.
2. The terminal writer sends U+0080 to U+00FF back as one byte, and
   `ReadLine` and the history file turn them back into bytes.

Option B departs from the corpus `testdata/tty.txt`, which records the
key that each byte gives on a terminal that is not UTF-8. go-runewidth
gives U+0080 to U+009F a width of 0, and readline gives 0x80 to 0x9F one
column. To match it, the widths that `testdata/wcwidth-delta.txt` records
change too. A completer and a highlighter get the text as Latin-1, also
on a terminal that sends KOI8-R. A history file written before the change
reads back in a different way.

Option C: a byte is a character of four bytes.

1. `AppendRune` writes a code point of the raw plane, U+EE000 to U+EE0FF,
   as four bytes of UTF-8, and not as the one byte it stands for.
2. `DecodeFromLocale` and the terminal writer already turn such a code
   point back into its byte. go-runewidth gives it one column.

Option C departs from the `encode` cases of
`internal/text/testdata/common.txt`, which record the one byte. A
completer and a highlighter get characters of the private use area in
place of the bytes, and the history must turn them back. A byte that is
not UTF-8 from a UTF-8 terminal also takes four bytes, unless the decoder
tells the two cases apart.

What was built for option A:

1. `internal/text` has the type `Encoding`. `UTF8` is its zero value and
   reads the text as before. `SingleByte` makes each byte one character.
   The functions that walk text are methods of `Encoding`, and each
   function of the same name is the method of `UTF8`, so the corpora of
   the C replay as before. A `Buffer` holds an encoding, and its methods
   follow it.
2. The edit loop gives the line, the editor and the rows below the line
   the encoding of the terminal. `readline.Line` walks, deletes, counts
   and moves by word with it. The prompt, the program's output and the
   widths of the markup are measured one byte to a column on such a
   terminal.
3. On such a terminal every byte above 0x7f is a letter for the word
   commands, as point 3 of option A says. bash showed this for E9 and FC
   in Latin-1. In the C and POSIX locales no such byte is a letter (D112).
4. The case commands change only ASCII on such a terminal. bash 5.3 left
   E9 as it was for `upcase-word` in Latin-1 too.
5. `ReadLine` returns the line as it was typed. The C returns what
   `fromutf8` gives, and rline no longer calls `DecodeFromLocale`.
6. bash 5.3 stopped `forward-word` one byte short when a run of bytes
   above 0x7f ended the line in Latin-1: `x E9 FC`, Home and M-f twice put
   the cursor between E9 and FC. With a byte after the run it went to the
   end of the run. rline goes to the end of the run in both cases, as it
   does in ASCII, where bash goes to the end too.

`TestEachByteIsACharacterWithoutUTF8` replaced
`TestBytesThatLookLikeUTF8AreMergedIntoOne` and holds the fix.
`TestALineWithoutUTF8ComesBackAsTyped`, `TestEachByteTakesOneColumnWithoutUTF8`
and `TestSingleByteEncoding` hold the line that `ReadLine` returns, the
redraw and the walkers. rline still has no tables for an encoding of more
than one byte other than UTF-8, such as Big5. On such a terminal rline reads
each byte as one character, where readline reads the characters of the
locale.

### D112. rline follows readline in the C and POSIX locales, and with convert-meta and output-meta. Decided.

The maintainer decided on 2026-11-30 that rline follows readline in the C and
POSIX locales (backlog item 110). isocline counts C as UTF-8, and rline
counted C as UTF-8 and POSIX as not.

readline's manual says this of the four variables that follow the locale:

1. `convert-meta`: readline reads a character with the eighth bit set as
   ESC and the character without that bit, a key with Meta. The default is
   on, and off when the locale has characters whose bytes can have the
   eighth bit set.
2. `input-meta`, also called `meta-flag`: readline keeps the eighth bit of
   what it reads. The default is off, and on in such a locale.
3. `output-meta`: readline shows a character with the eighth bit set as it
   is, and not as an escape sequence. The default is off, and on in such a
   locale.
4. `force-meta-prefix` changes how a binding of `\M-` is read, and
   `enable-meta-key` turns on a Meta key that the terminal can turn on.
   rline does neither, and the notice for each says so.

bash 5.3.20 with readline 8.3 ran `read -e` and `bind -v` under a
pseudo-terminal on this Linux host on 2026-11-30. These are the results:

1. In C, in POSIX and with no locale set, `bind -v` printed
   `convert-meta on`, `input-meta off`, `meta-flag off` and
   `output-meta off`. In C.UTF-8, en_US.UTF-8 and en_US.ISO-8859-1 it
   printed the opposite values. An inputrc file changes each of them in
   every locale.
2. With `convert-meta` on, the byte E2 was M-b and moved back a word, as
   ESC b did. E9 was M-i and rang the bell. C3 A9 rang the bell and put
   nothing in the line. This was the same in UTF-8 and in Latin-1 with
   `set convert-meta on`.
3. A byte that came after Ctrl-V went into the line, and so did the
   bytes of a bracketed paste.
4. With `convert-meta` off, each byte went into the line, also when
   `input-meta` was off. `input-meta` changed nothing that the test
   saw, because the pseudo-terminal does not strip the eighth bit.
5. With `output-meta` off, readline wrote each byte above 0x7f as a
   backslash and three octal digits, such as `\351`, four columns wide.
   In UTF-8 it did so for a byte that is not part of a character. A
   character of UTF-8 was written as it is. The prompt was written as it
   is in every case.
6. In C, no byte above 0x7f was a letter for `backward-word`,
   `forward-word` and `backward-kill-word`.
7. In C, a byte above 0x7f that came in the same read as a character that
   was typed before it went into the line, with `convert-meta` on. A byte
   that came first, or alone, was a key with Meta. This depends on how the
   bytes arrive.
8. M-C is `do-lowercase-version`, which ran M-c, `capitalize-word`.

What rline does:

1. `localeOf` reads the locale. A name that holds UTF-8 is UTF-8, as
   before. The names C and POSIX, and no name at all, are the C locale,
   which is not UTF-8. Every other name is a locale of single bytes (D111).
2. The four variables have readline's values for the locale, under what
   terminfo and an inputrc file set. `dump-variables` shows them.
3. With `convert-meta` on, the decoder hands each byte above 0x7f over on
   its own, also on a terminal that sends UTF-8. `readline.Line` runs it
   as ESC and the byte without the eighth bit. A command that reads the
   next key itself, such as `quoted-insert`, gets the byte, and so does an
   incremental search. A bracketed paste keeps its bytes.
4. With `output-meta` off, the line, a hint and the rows below the line
   show a byte above 0x7f that is a character on its own in octal, four
   columns wide. The encoding flag `OctalMeta` measures it so. The prompt
   and the program's output are written as they are.
5. `input-meta` and `meta-flag` are accepted and change nothing. rline
   reads all eight bits in raw mode.
6. rline does not copy point 7. Each byte that is typed is a key with Meta
   while `convert-meta` is on, however the bytes arrive.
7. `do-lowercase-version` runs what the key in lower case is bound to
   after the same keys before it, so M-C runs M-c and Ctrl-X U runs
   Ctrl-X u. Before this it ran the key in lower case alone, and M-C typed
   a c. The case `do-lowercase-version` in `tools/probe-readline.c`
   recorded what readline does.

A program that runs with no locale set now gets the C locale. There, a
character of UTF-8 that is typed rings the bell, as in bash. A program
cannot see whether the locale it names exists. The C library falls back to
C for one that does not, and rline does not.
`TestTheCLocaleReadsMetaKeys`, `TestOutputMetaShowsBytesInOctal`,
`TestTheMetaVariablesFollowTheLocale` and `TestLocaleOf` hold this.

### D113. bash 5.3 on Linux amd64 is the primary oracle, and rline behaves the same on every Unix system. Decided. Amends D68, amended by D158.

The maintainer decided on 2026-11-30, in their words: "let's make this
consistent across \*nix, not on individual OS/platforms. what is done on
Linux? follow bash on linux amd64 as the primary oracle". They said it for
`tty-status` (D110), and it holds for every behavior of rline.

1. bash 5.3 on Linux amd64, with readline 8.3, is the primary oracle for
   what rline does. When bash on another Unix system does something else,
   rline does what bash does on Linux amd64.
2. rline behaves the same on every Unix system. It does not follow the bash
   of each system, and a run of bash on macOS or a BSD does not make rline
   do something else there.
3. This amends point 2 of D68. readline 8.3 is still the reference, and the
   reference is readline as bash 5.3 runs it on Linux amd64. readline's
   manual still comes first where it is clear (D47).
4. The corpora of readline, `testdata/readline-emacs.txt` and
   `testdata/readline-binds.txt`, are recorded on Linux, as are the runs of
   bash under a pseudo-terminal that the tests name. They already fit this
   decision, and nothing is recorded again.
5. A behavior that exists only through a system call on some systems
   follows Linux. If Linux has no such call, rline does what bash does on
   Linux, and makes no call on the other systems either.
6. A difference that the system forces stays. Examples are the ioctl
   numbers of each family in `tty_sysv.go` and `tty_bsd.go`, and a system
   with no `TIOCSTI`, where a read cannot be stopped from another
   goroutine. The aim is the same behavior on the screen, not the same code.
7. Windows is not Unix. This decision does not settle what rline does on
   Windows.

### D114. What rline keeps and changes on macOS under D113. Decided.

Four behaviors of rline differed on macOS. Each one came from a compile time
branch of isocline, and not from a run of bash. The maintainer decided each
one on 2026-11-30, under D113.

1. The help screen keeps the key names of macOS. Three rows name other keys
   there, in `sys_darwin.go` and `sys_nondarwin.go`. The maintainer did not
   choose to change them. The help is recorded once for each branch, so
   `testdata/darwin/help.txt` stays, and `TestHelpMatchesC` replays it on
   macOS.
2. The mark at the end of a wrapped row is a left arrow on every system.
   The C draws a return symbol on macOS, and before this decision rline did
   too. `wrapMark` is now in `prompt.go`, which has no build tag. Every
   system replays the redraws and the menus of `testdata/default/`, which
   are recorded on Linux. `testdata/darwin/refresh.txt` and
   `testdata/darwin/completion-menu.txt` were removed. They differed from
   the recordings of Linux only in the mark, so on macOS rline departs from
   the C in the mark alone. Only Linux records the redraws and the menus
   now.
3. The completion menu of isocline waits 200 ms for the byte after an
   escape on macOS, and 100 ms on every other system. The maintainer counts
   this as a difference that the terminal forces, which point 6 of D113 keeps.
   A terminal on macOS sends Option and a key as an escape and the key.
4. The bare locale name UTF-8, with no language before it, is the C locale
   on every system, macOS included. On Linux with glibc 2.44,
   `LANG=UTF-8 locale charmap` printed `ANSI_X3.4-1968`, as for `LANG=C`,
   because glibc has no locale of that name. bash 5.3 with `LANG=UTF-8` put nothing in the line
   when é was typed alone, as with `LANG=C`, and with `HISTIGNORE='?'` it
   kept é in the history, because `?` matched one byte. With
   `LANG=C.UTF-8` it did neither. macOS has a locale named UTF-8, and the
   maintainer chose the C locale there too. So a Mac with `LC_CTYPE=UTF-8` and
   no other locale variable gets the C locale in rline, by the maintainer's
   choice. `localeOf` in `decoder.go` and `isUTF8Locale` in
   `config/history.go` give the same answer on every system. The same holds
   for the name utf8.

`TestRefreshMatchesC`, `TestCompletionMenuMatchesC`,
`TestTheWrapMarkCanBeLeftOut`, `TestEscInitialFigures`, `TestLocaleOf`,
`TestOpenDecoderReadsTheBareLocaleNameAsC`,
`TestUTF8LocaleNames` and `TestHistoryIgnoreMatchesAsBash` hold this.

### D115. CI builds the bash example with TinyGo for js, wasip1 and wasip2. Decided. Amends D79 and D95.

D79 and D95 were checked by hand with TinyGo 0.44.0, and CI had no TinyGo.
So a change that TinyGo cannot build went unseen until hail built it
(backlog item 86). The maintainer chose on 2026-11-30 a job in CI that builds
`_examples/bash` with TinyGo 0.44.0.

1. The job `tinygo` in `.github/workflows/test.yml` runs on Linux on amd64
   only. It installs Go 1.27.4. TinyGo 0.44.0 takes Go 1.25 to Go 1.27, and
   1.27.4 is the newest Go of that range.
2. The job installs TinyGo 0.44.0 from the archive
   `tinygo0.44.0.linux-amd64.tar.gz` of its GitHub release. The link for
   wasip2 runs wasm-tools, which TinyGo does not ship. So the job installs
   wasm-tools 1.262.0 from the archive of its GitHub release. That was the
   newest release of wasm-tools when TinyGo 0.44.0 came out.
3. The workflow holds the SHA-256 checksum of each archive. The job makes
   sure that each archive matches its checksum before it unpacks it.
4. The job runs `tinygo build` of `_examples/bash` for the targets `wasm`,
   `wasip1` and `wasip2`. The target `wasm` is GOOS=js and GOARCH=wasm.
   TinyGo compiles every function of a package, also a function that
   nothing calls. So the build compiles `host.go`, though the example does
   not call `WithTerminal`.
5. D79 item 6 and D95 item 3 said that CI has no TinyGo. That is no longer
   true. `TestNoSystemCallsUnderWASIP2` stays. It runs in each job of
   `go test`, and it names the file at fault.

On 2026-11-30, on the Linux host with TinyGo 0.44.0 and Go 1.27.4, the
builds for `wasm` and `wasip1` passed. The build for `wasip2` stopped at the
link, because wasm-tools was not on the host. A file of the package, tagged
`tinygo`, with a function that nothing called and a `//go:wasmimport` that
TinyGo rejects, failed the build for `wasip1`. Only CI shows that the link
for `wasip2` passes with wasm-tools 1.262.0.

### D116. A brace inside quotes does not count when braces are matched, as in readline. Decided. Amended by D117.

Backlog item 119 asked whether a brace inside quotes counts when braces are
matched. In `select ')' from t where (a)`, rline drew the `)` in the string
as an error, as the C draws it. D113 settled it on 2026-11-30: bash 5.3 on
Linux amd64 is the oracle, and readline's blink-matching-paren does not
count such a brace.

bash 5.3.20 ran under a pseudo-terminal, with `set blink-matching-paren on`
in its inputrc. A line was typed, and then `)`. Its output showed whether
readline moved the cursor back to an open paren, and to which one:

1. A paren inside single quotes or inside double quotes did not count.
   After `(a ')' b`, `(a ")" b`, `(a '(' b` and `(a "(" b`, the cursor
   went to the first paren. After `'(' b` and `"(" b`, it did not move.
2. A backslash escaped nothing. After `(a \) b` the cursor did not move.
   After `\( b` it went to the paren after the backslash.
3. Inside a quoted part, the other quote started a quoted part of its own
   kind. After `(a "'" b`, `(a '"' b`, `(a "''" b` and `(a 'b"c"' d`, the
   cursor did not move.
4. Only a paren of the same kind counted. After `( [ ` and `( ] `, the
   cursor went to `(`.

The decision:

1. A brace inside quotes does not count. It is not drawn as a match or as an
   error, and the jump to the matching brace does not stop at it. It is
   drawn as the text around it.
2. rline finds the quotes by the rules of points 1 to 3, as readline does,
   looking back from the end of the line. readline looks back from the
   brace that was typed. The two differ only when a quote that is not
   closed comes after the brace.
3. A quote that is one of the pairs of braces is a brace, and not a quote.
   The pairs of `WithBraceInsertion` hold quotes, and they do not change.
4. Point 4 of the runs does not change rline here. rline still matches the
   braces of every kind on one stack, as the C does. Backlog item 120
   holds that question. D117 settled it: a brace of another kind does not
   count.

`TestBraceInQuotesDoesNotCount` holds the runs of bash, and
`TestBraceInQuotesIsNotMarked` holds the line of item 119. The corpus of
the C holds no quote, so it still matches.

### D117. A closing brace goes with the nearest open brace of its own kind, as in readline. Decided. Amends D116.

Backlog item 120 asked whether braces of other kinds count when braces are
matched. Point 4 of D116 left rline to match the braces of every kind on
one stack, as the C does. Then in `( [ )` rline found no match for the `)`,
and drew the `[` as an error. The maintainer decided on 2026-11-30 that rline
follows bash.

bash 5.3.20 ran under a pseudo-terminal, with `set blink-matching-paren on`
in its inputrc. A line was typed, and then its last brace. The cursor went
back to these braces:

1. After `([` and `)`, to the `(`. After `([)` and `]`, to the `[`.
2. After `[(]` and `)`, to the `(`. After `(]` and `)`, to the `(`.
3. After `{[(]` and `)`, to the `(`. After `{[(])` and `}`, to the `{`.
4. After `)(` and `)`, to the `(`. After `a(b[c` and `)`, to the `(`.
5. After `([)]` and `]`, the cursor did not move.

The decision:

1. A closing brace goes with the nearest open brace of its own kind that is
   still open. Braces of other kinds between them do not count. This holds
   for the jump to the matching brace, for what is drawn, and for the
   check of balance that brace insertion makes.
2. A line is balanced when the braces of each kind are balanced on their
   own. So `([)]` is balanced.
3. A closing brace with no open brace of its kind is drawn as an error. An
   opening brace is never drawn as an error. The C drew the `[` of `([)` as
   one, and stepped over it.

This departs from the corpus of the C in the lines `([)]` and `{[(])}`,
for the sets of braces with more than one kind. `TestHighlightMatchesC`
leaves those lines out and counts them, and [PORT.md](PORT.md) lists the
departure. `TestBraceMatchesOnlyItsKind` holds the runs of bash, and
`TestBraceOfAnotherKindIsNotMarked` holds what is drawn.

### D118. A step back over bytes that are not UTF-8 goes as far as readline goes. Decided.

Backlog item 121 found that readline 8.3 moves back over a byte that is not
part of a character of UTF-8 together with the bytes after it. In vi mode,
Esc at the end of the bytes `a E9 B C3` put the cursor at 1, where rline put
it at 3. The maintainer decided on 2026-11-30 that rline follows readline.

`tools/probe-readline.c` recorded the motions in a locale of UTF-8, in the
cases `invalid-*` and `vi-invalid-*` of `testdata/readline-emacs.txt`: C-b
and C-f over each byte of 24 lines, rubout and delete-char, M-b and M-f,
transpose-chars, and Esc, h, l, `$` and x in vi mode. They showed this:

1. A step forward takes a byte that is not part of a character alone.
   delete-char, forward-word and l step forward in the same way.
2. A step back from a position after an ASCII byte takes that byte.
   Otherwise it goes to the nearest lead byte before the last byte, and
   takes every byte after it. A lead byte is one from C0 to FF. With no
   lead byte before the last byte, the step takes the last byte alone.
3. For a line of UTF-8 that is the step back over one character. Where the
   line is not UTF-8, the step can go much further: in `E9 a b C3` a step
   back from the end goes to the start.
4. backward-char, rubout, backward-word, Esc in vi mode and `$` step back in
   the same way. backward-word reads the character where it stepped back to
   from there, so in `x C3 A9 b C3` the character before the end is é, a
   letter.

So rline does the same. A step forward is as before. A step back follows
point 2, and the character before a position is read from where the step
back goes. This holds only where a byte is not part of a character of
UTF-8, so a line of UTF-8 moves as before. A terminal that does not send
UTF-8 has one character in each byte, as before (D111).

### D119. rline edits on a dumb terminal as readline does. Decided. Amends D52, D66 and D89, amended by D122, D123, D131, D139 and D147.

hail ran the tests of bash-completion under hail, and found that rline did
not edit when TERM was dumb. readline does edit there, and the tests of
bash-completion run with TERM=dumb. hail asked on 2026-11-30 that rline
follow bash 5.3 on Linux amd64 (D113), and the maintainer approved the request
on that day. Every rule below was measured from bash 5.3.20 under a
pseudo-terminal on 2026-11-30. None was read from readline's C (D47).

1. bash decides whether to edit from TERM, INSIDE_EMACS and EMACS. It does
   not edit when TERM is emacs. It does not edit when TERM is dumb or not
   set, and INSIDE_EMACS is set or EMACS is t, because then it runs inside
   Emacs. It edits as on a dumb terminal when TERM is dumb, empty or not
   set. It edits with escape sequences for every other name, cons25
   included. rline does the same. Before this decision, rline did not edit
   for dumb, cons25, emacs or an empty TERM, as isocline did, and it edited
   with escape sequences when TERM was not set.
2. On Windows, a console has no TERM, and rline edits there with escape
   sequences, as before. D113 does not reach Windows.
3. bash also edits as on a dumb terminal for a name that terminfo has no
   entry for, such as DUMB or xterm-kitty on a system without that entry.
   rline does not look for the entry, and edits with escape sequences
   there. Backlog item 124 holds this for the maintainer.
4. On a dumb terminal the line is one row that scrolls sideways. rline
   writes only the text, carriage returns, backspaces, spaces and
   newlines. It writes no SGR sequence and no sequence of bracketed paste.
5. A draw writes only what changed. The cursor goes back to the first
   column that changed, the row is written from there, and spaces wipe
   what is left of the old row. A move to the left is a backspace for each
   column. When the column it goes to, plus one, is less than the number of
   columns it moves, the move is a carriage return and a move to the right
   from the left edge. A move to the right is a carriage return and the row
   up to the column again, because a dumb terminal cannot move right.
6. The row has one column less than the terminal. When the cursor would
   pass the column before the last, the row scrolls so that the cursor
   stands at two thirds of it. When the cursor is left of that column, the
   row starts at the left edge of the line again. When the cursor reaches
   the left edge of the row, the row scrolls back to a multiple of a third
   of its width. A < in the first column says that the line goes on to the
   left, and a > in the last column that it goes on to the right.
7. A control character shows as ^ and a letter, a newline as ^J, and a tab
   as spaces up to the next column that is a multiple of eight.
8. What the prompt marks with the bytes 1 and 2 is written with the prompt
   and takes no column, as readline writes it on a dumb terminal too.
9. enable-bracketed-paste is off on a dumb terminal, as readline sets it,
   and an inputrc file can turn it on. Hints, the inline help and
   isocline's completion menu are off, because each one needs the cursor
   to move up or right. Brace matching and the highlighter show nothing,
   because they show the text in color.
10. A question, a list of completions and clear-screen go on new rows, and
    the whole row of the line follows them. A list goes below the line as
    the screen shows it before the key, as bash writes it.
11. When a line ends, the cursor stays where it is, and the newline goes
    there. This amends point 1 of D89 for a dumb terminal. With
    WithKeepInterrupted, ^C goes where the cursor is. This amends point 1
    of D52 for a dumb terminal.
12. readline counts the row in bytes in this mode, and cuts a character of
    UTF-8 in two at the edge of the row. rline counts columns, and keeps
    each character whole. This is a departure from bash, and
    [PORT.md](PORT.md) lists it.
13. bash-completion sets show-all-if-ambiguous, completion-query-items -1,
    completion-display-width 0 and page-completions off. rline did not read
    the last two. The list of completions now follows readline on every
    terminal: completion-display-width is the width of the list when it is
    0 or more and less than the width of the terminal, so 0 gives one
    completion on each row. print-completions-horizontally runs the list
    across. page-completions off shows the whole list without --More--. A
    completion is padded to the width of its column unless it is in the
    last column, or, across, is the last completion.
14. Two changes reach every terminal. complete rings the bell when it puts
    in the start that several completions share, as bash rang it for
    `ls f/al`, which put in `p` from alpha and alps. Before, rline rang it
    only when nothing went in. The bell rings before the line is drawn
    again, as bash writes `\a` before `p`.
15. With WithKeepInterrupted, keys typed ahead of Ctrl-C are not drawn on a
    dumb terminal, as bash did not draw them.

This amends D66, where bracketed paste is on unless an inputrc file turns
it off. `TestDumbTerminalDrawsAsBash`, `TestDumbTerminalEndsLinesAsBash`,
`TestTermKindFollowsBash` and `TestDumbTerminalOnARealTerminal` hold this
decision against the bytes of bash.

### D120. A session that does not edit writes nothing of its own. Decided.

hail found that a program that rline does not edit for wrote ESC [m. The
terminal of rline wrote it when it was made, as isocline does, and Close
sent it. bash writes nothing of its own when it does not edit, under
TERM=emacs or inside Emacs. The maintainer approved the change on 2026-11-30,
at hail's request.

1. When rline does not edit, it writes nothing that the program did not
   write. The prompt that ReadLine writes is the program's.
2. On a dumb terminal rline writes no SGR sequence, so it does not write
   this one either (D119).
3. Where rline edits with escape sequences, it writes ESC [m first, as
   before.

`TestNothingIsWrittenWhereRlineDoesNotEdit` holds this, with TERM=emacs,
with Emacs named by INSIDE_EMACS and by EMACS, and with input from a pipe.

### D121. WithManualInterruptNewline leaves the newline after Ctrl-C to the program. Decided. Amended by D122.

On Ctrl-C, bash writes ^C, then the output of its SIGINT trap, then a
newline, then the output of PROMPT_COMMAND and the prompt. A shell built on
rline cannot do the same, because ReadLine writes the newline before it
returns ErrInterrupted. hail asked on 2026-11-30 for an option that leaves
the newline to the program, and the maintainer approved it on that day.

1. `WithManualInterruptNewline(true)` leaves out the newline that ReadLine
   writes after a line that Ctrl-C gave up. The program owns that newline,
   and must write it after ReadLine returns ErrInterrupted. The option is
   off by default (D26), so a program that does not give it, such as usql,
   sees no change.
2. Before it returns, ReadLine writes what bash writes before the trap
   runs. With WithKeepInterrupted on, that is ^C, unless an inputrc file
   turns echo-control-characters off. When bracketed paste mode was on, the
   sequence that turns it off follows, which ends with a carriage return,
   so the cursor is at the left edge of the row. On a terminal without
   bracketed paste, such as a dumb terminal, nothing follows ^C, and the
   cursor stays after it. bash 5.3 wrote `^CTRAP` there with TERM=dumb, and
   rline follows bash rather than writing a carriage return.
3. The default differs from bash, and stays as it is. Without
   WithKeepInterrupted, rline erases the line and writes no ^C, as isocline
   does (D52). bash keeps the line and writes ^C where the cursor is.
   With WithKeepInterrupted and escape sequences, rline moves the cursor to
   the end of the line before ^C (D52), and bash writes ^C where the cursor
   is. Backlog item 129 holds that difference.

`TestDumbTerminalEndsLinesAsBash`, `TestDumbTerminalOnARealTerminal` and
`TestManualInterruptNewlineWithBracketedPaste` hold this decision.

### D122. Ctrl-C leaves the line on the screen as bash does. Decided. Amends D52, D119 and D121, amended by D134.

Before this decision, ReadLine erased a line that Ctrl-C gave up, as
isocline erases it, unless the program gave WithKeepInterrupted (D52). With
the option, the cursor went to the end of the line before ^C. bash 5.3
keeps the line and writes ^C where the cursor is. The maintainer chose on
2026-11-30 that rline follows bash by default (backlog item 129). Every rule
below was measured from bash 5.3.20 under a pseudo-terminal on Linux amd64 on
2026-12-01 (D113). None was read from readline's C (D47).

1. The line stays on the screen as the last draw showed it. ^C goes where
   the cursor is, over the text after it. This holds in the middle of a
   line, in vi's command mode and under a prompt of several lines.
2. When the line goes on below the cursor, the cursor then goes down to the
   left edge of the last row of the line, with a newline for each row and a
   carriage return. Then bracketed paste mode goes off and the newline
   follows, so that the next prompt starts below the whole line.
3. bash counts those rows from where the cursor was before ^C. When the
   cursor was in the last column, the terminal takes the C to the next row,
   and so an empty row stays below the line. rline does the same.
4. Keys that came after the last draw are not drawn. The terminal throws
   them away when it sends bash the signal. Point 15 of D119 said this for
   a dumb terminal, and it now holds on every terminal.
5. A hint and a highlighted brace go, as D89 takes them off a finished
   line. The line is drawn once more for that, as the last draw showed it.
6. In an incremental search, bash draws its own prompt in place of the
   prompt of the search, with the entry that the search found and the
   cursor where the search found it. rline does the same, on a dumb
   terminal too.
7. At the question before a list of completions, ^C goes after the
   question. rline shows the question below the line, so the cursor goes to
   the end of the question first.
8. At --More--, ^C goes after --More--, and the line is given up there.
   Before, Ctrl-C at --More-- stopped the list, and the line went on.
9. With isocline's completion menu open, Ctrl-C closes the menu as any
   other key closes it, and then gives the line up (D51).
10. echo-control-characters off leaves out ^C, and the rest stays the same.
11. ReadLine returns ErrInterrupted with an empty string, and the history
    does not keep the line (D13).
12. WithKeepInterrupted changes nothing now, and is deprecated. usql and
    hail give WithKeepInterrupted(true), so the name stays. No option
    brings the erase back, because no program asked for it. D26 still
    holds: there is no switch whose zero value is on.
13. WithManualInterruptNewline (D121) still leaves the newline to the
    program. Before ReadLine returns, it writes ^C, the move of point 2 and
    the sequence that turns bracketed paste off. This amends point 2 of
    D121, where ^C came only with WithKeepInterrupted, and point 3, which
    described the old default. It amends points 11 and 15 of D119, which
    named WithKeepInterrupted, so that they hold for every program.

After ^C, bash turns bracketed paste mode on and off once more. That
changes nothing on the screen, and rline leaves it out.
`TestInterruptLeavesTheLineAsBash` holds this decision against the bytes of
bash, and `TestTheEndOfALineDrawsNothingMore` holds points 4 and 5.

### D123. rline edits with escape sequences when terminfo has no entry for TERM. Decided. Amends D119, amended by D124.

bash 5.3 edits as on a dumb terminal when terminfo has no entry for the
name in TERM, such as DUMB, CONS25, or xterm-kitty on a host without that
entry. The maintainer chose on 2026-11-30 that rline edits with escape
sequences there (backlog item 124). This is a departure from bash (D113), and
settles point 3 of D119.

1. ANSI escape sequences work in nearly every terminal that is in use. An
   entry that is missing is common over SSH, when the remote host has no
   entry for the terminal that the user runs. bash then edits in one row
   that scrolls sideways, and rline edits as it does on that terminal.
2. github.com/xo/terminfo does not read every database that ncurses reads,
   such as the termcap database of FreeBSD. If rline follows bash, a
   terminal whose entry is only in such a database edits as a dumb one.
3. rline edits as on a dumb terminal only for the names in point 1 of
   D119: dumb, an empty TERM, and no TERM.

[PORT.md](PORT.md) lists the departure.
`TestATerminalWithNoEntryEditsWithEscapeSequences` holds it with TERM set to
DUMB, CONS25 and rline-no-such-terminal, where bash 5.3.20 wrote no
sequence of bracketed paste on 2026-12-01.

### D124. rline edits with escape sequences when the terminfo entry cannot move the cursor up. Decided. Amends D123.

bash 5.3 edits as on a dumb terminal when the terminfo entry for TERM has
no sequence that moves the cursor up, such as `glasstty` or `lpr`. It still
turns bracketed paste mode on there. bash 5.3.20 did this under a
pseudo-terminal on Linux amd64 on 2026-12-01. On a row of 20 columns, it
wrote `\r<mnopqrstuvwij\b\b` when the line passed the edge, as on a dumb
terminal. The maintainer chose on 2026-11-30 that rline edits with escape
sequences there (backlog item 125). This is a departure from bash (D113).

1. rline does not look at what the terminfo entry can do. It edits as on a
   dumb terminal only for the names in point 1 of D119, as point 3 of D123
   says.
2. The reason is the reason of D123. ANSI escape sequences work in nearly
   every terminal that is in use. A name such as `glasstty` set on a
   terminal emulator still gives a line that edits as the user expects.
3. Point 3 of D123 already gave this result, but D123 named only an entry
   that is missing. This decision records that bash also differs for an
   entry that cannot move the cursor up, and that rline keeps its way.

[PORT.md](PORT.md) lists the departure.
`TestATerminalThatCannotMoveUpEditsWithEscapeSequences` holds it with TERM
set to `glasstty` and `lpr`.

### D125. rline draws once when no keys wait, where bash draws after some steps. Decided. Amends D67, amended by D147 and D164.

Point 4 of D67 says that rline draws the line only when no more keys wait,
as readline skips its redisplay while keys are typed ahead. bash 5.3 skips
it for keys that insert text, but it draws the steps of some commands even
when more keys wait. bash 5.3.20 did this under a pseudo-terminal on Linux
amd64 on 2026-12-01, with all the keys sent in one write:

1. Esc 1 5 x showed `(arg: 1)`, then `(arg: 15)`, then the prompt and 15
   copies of x.
2. C-r and `bet` showed the prompt of the search four times: empty, then
   with `b`, `be` and `bet`.
3. When the prompt of a numeric argument goes, bash draws the line before
   the command moves the cursor (D119 found this).

rline draws once, after the last key that waits, and the screen ends the
same. Only the bytes differ. The maintainer chose on 2026-11-30 to keep D67
(backlog item 128). This is a departure from bash (D113).

1. The reason is the reason of D67. The highlighter runs in the draw. A
   paste without bracketed paste, which the Windows console sends, ran it
   once for each key. A draw for each step brings that cost back for a
   count or a search that is typed ahead.
2. This amends the reason that point 4 of D67 gives. readline does not
   skip every draw while keys wait. rline does, by its own choice.

[PORT.md](PORT.md) lists the departure. `TestAPasteIsDrawnOnceItIsAllRead`
holds D67.

### D126. horizontal-scroll-mode draws the line in one row that scrolls sideways, with escape sequences. Decided. Amended by D131, D132, D138 and D139.

readline's variable `horizontal-scroll-mode` makes bash draw the line in one
row of the screen. The row scrolls sideways as the cursor moves, on any
terminal. rline reads the variable and does nothing with it (backlog item
126). The maintainer asked on 2026-11-30 for the design before anything is
built. Every rule below was measured from bash 5.3.20 under a pseudo-terminal
on Linux amd64 on 2026-12-01, with TERM=xterm, a terminal of 20 columns and
`set horizontal-scroll-mode on`. None was read from readline's C (D47).

What bash does:

1. The row is laid out as on a dumb terminal (points 6 to 8 of D119). The
   prompt and the text share one row, one column narrower than the
   terminal. When the cursor passes the column before the last, the row
   scrolls so that the cursor stands at two thirds of it. A `<` in the
   first column and a `>` in the last say that the line goes on. With the
   prompt `$ ` and 26 letters, the row showed `<pqrstuvwxyz` with the
   cursor at the end, and `$ abcdefghijklmnop>` after C-a.
2. The prompt scrolls with the text. A prompt of 28 columns showed as
   `<rstuvwxyz> ` before the first key. The lines of a prompt before its
   last line are written once, above the row.
3. What the prompt marks with `\[` and `\]` is written with the prompt, and
   goes off the row with the columns of the prompt. The prompt
   `\[\e[1;32m\]db=>\[\e[0m\] ` was written with its colors after C-a, and
   not at all while the row had scrolled past it.
4. A newline in the line shows as ^J, and a control character as a caret
   and a letter, as on a dumb terminal. `select a,`, C-v C-j and `b from t`
   showed `<,^Jb from t`.
5. Escape sequences move the cursor and clear the row. A move to the right
   is ESC [ C for each column. A move to the left is a backspace for each
   column. After bash writes the whole row again, it goes to the left edge
   with a carriage return and moves right to the cursor. ESC [ K clears
   what is left of the old row.
6. Color shows. An incremental search drew the match in reverse video in
   the row. A paste drew the active region in reverse video, and the `<`
   took the color of the column that it covers.
7. Bracketed paste mode stays on.
8. A list of completions, and the question before a long list, go below the
   row as on any terminal. The row is then drawn again below them, scrolled
   as it was. colored-completion-prefix colors the list.
9. Enter and Ctrl-C end the line where the cursor is, as on a dumb terminal
   (point 11 of D119, and D122).

What the mode can take from `dumb.go` (D119):

- `dumbMargin` and `dumbWindow` serve as they are. They hold the rules of
  points 1 and 2.
- `dumbCells` serves with one change: each column also carries its
  attributes, so that the highlighter, brace matching, the active region
  and a hint show.
- The compare in `refreshDumb` that finds the first column that changed
  serves as it is. The writes change: ESC [ C in place of the text written
  again, ESC [ K in place of spaces, and SGR sequences around the columns.
- The path for a list, a question and clear-screen (point 10 of D119)
  serves as it is.
- `setDumb` does not apply. Color, bracketed paste, hints and the menu stay
  as on any terminal with escape sequences.
- rline counts columns where readline counts bytes (point 12 of D119), and
  that departure holds here too.

About two thirds of the logic of `dumb.go` serves the mode. A line taller
than the terminal (backlog items 122, 123 and 132) cannot occur in the
mode, because the line is always one row.

The choices for the maintainer, each with a recommendation:

A. How the mode turns on. Recommended: only by the variable, as in bash,
   from an inputrc file, `WithInputrcLines`, `SetVariable` or
   `ParseAndBind`. A change takes effect at the next line. No option is
   added. The alternative is an option `WithHorizontalScroll`.
B. Hints. Recommended: a hint shows in the row after the cursor, in the
   style `rline-hint`, and the `>` covers what passes the edge. The
   alternative is no hints, as on a dumb terminal.
C. isocline's numbered menu (`WithCompletionMenu`, D51) and the inline
   help. Recommended: both stay, below the row, as they show below the
   rows of a line now. The terminal can move the cursor back up to the
   row. The alternative is both off, as on a dumb terminal.
D. Highlighting and brace matching. Recommended: both show, through the
   attributes that `dumbCells` carries. The alternative is both off, as on
   a dumb terminal.
E. The row prompts of `WithRowPrompt` (D96) and the rows that
   `WithContinue` starts. Recommended: a newline shows as ^J, as bash
   shows it, and rline does not call the function of `WithRowPrompt`. A
   statement of usql on three rows then shows as one row, such as
   `select a,^Jfrom t^Jwhere`. The alternative is the row prompt after
   each ^J inside the row, which bash does not do.
F. The wrap mark (D86, D91). Recommended: no row wraps in the mode, so no
   wrap mark shows, and `WithWrapMark` changes nothing. The `<` and `>` of
   bash show on every terminal. The alternative is isocline's mark in
   place of the `>`.
G. The color of `<` and `>`. Recommended: each takes the attributes of the
   column that it covers, as bash drew the `<` in the active region. The
   alternative is no attributes.
H. A resize. bash was not measured. Recommended: the row is written again
   from the left edge at the new width, and the margin is worked out
   again. Measure bash before this is built.

A tab is not a choice. bash expands a tab in the row in a way that changes
with where the row scrolled, and backlog item 133 holds it.

The maintainer decided on 2026-12-01 with every recommendation: only the
variable turns the mode on, a hint shows in the row, isocline's menu and the
inline help stay below the row, highlighting and brace matching show, a
newline shows as ^J and rline does not call the function of `WithRowPrompt`,
the marks of bash take the place of the wrap mark, each mark is shown as the
column that it covers, and a resize writes the row again at the new width.

bash 5.3.20 was run again on 2026-12-02, as above, and showed more rules:

1. A resize wipes the row with a carriage return and ESC [ K, and writes it
   again from the left edge. The margin is worked out again from the left
   edge of the line.
2. After the first resize, bash uses every column of the terminal for the
   row, and a third of the terminal as the third of the row. Before the
   first resize, the row is one column narrower. So after a resize to 30
   columns, bash showed `<ijklmnopqrstuvwxyzx` for a line that shows as
   `<klmnopqrstuvwxyzx` at 30 columns from the start. On a dumb terminal
   the row stays one column narrower after a resize.
3. When the old row and the new row are equally long, bash does not write
   again the columns at their end that did not change. After it writes the
   `>` at the end of the row, it goes back to the cursor with a carriage
   return and ESC [ C, also when backspaces would be shorter.
4. bash inserts and deletes characters in the row with ESC [ @ and
   ESC [ P. rline writes the row from the first column that changed, and
   the screen shows the same.
5. After a list of completions and after clear-screen, bash works the
   margin out again from the left edge of the line. clear-screen writes
   ESC [ H and ESC [ 2 J, and then the row at the top of the screen.
6. The question before a long list goes on a row of its own below the row,
   with the cursor after it, as on a dumb terminal. After the answer, the
   row is written again below the list.
7. bash counts the escape sequences of a prompt as columns of the old row
   when it decides whether to clear the row. rline counts only the columns,
   and the screen shows the same.

What rline does:

- `set horizontal-scroll-mode on`, from an inputrc file, `WithInputrcLines`,
  `SetVariable` or `ParseAndBind`, draws the next line in one row. rline
  gives no notice for the variable, and `Variables` and dump-variables show
  it. Off again, the next line is drawn in rows.
- `dumb.go` draws the row on a dumb terminal and in the mode. In the mode
  each column is written in its attributes, the active region between its
  two colors, and a hint after the cursor. isocline's menu and the inline
  help of a hint show on the rows below the row, and the cursor goes back
  up to the row.
- Enter and Ctrl-C end the line where the cursor is.
- After a resize, rline keeps the row one column narrower than the
  terminal, as before the resize and as bash keeps it on a dumb terminal.
  This departs from point 2, and [PORT.md](PORT.md) lists it. A row as wide
  as the terminal puts the `>` in the last column, and a terminal that
  wraps at once after the last column then moves the cursor to the next
  row. The twentieth open question asks the maintainer about it.

`TestHorizontalScrollModeDrawsAsBash`, `TestHorizontalScrollModeEndsLinesAsBash`,
`TestARowIsDrawnAgainOnAResize`, `TestHorizontalScrollModeShowsWhatRlineAdds`
and `TestHorizontalScrollModeCanBeSet` hold this decision.

### D127. A completer says that a completion names a directory, and rline marks it as readline does. Decided. Amended by D130.

bash's filename completion puts a `/` after a directory. readline treats
the `/` as a mark, not as text. rline cannot know that a completion is a
directory. A completer such as hail's gives the `/` in `Suffix` and in
`Display`, so rline measures the `/` in a list and inserts it as text
(backlog item 127). Every rule below was measured from bash 5.3.20 under a
pseudo-terminal on Linux amd64 on 2026-12-01. show-all-if-ambiguous was on.
The folder held the folders `alpha` and `alps`, the file `alpine.txt`, and
`link`, a symbolic link to `alpha`. None was read from readline's C (D47).

What bash does:

1. The only completion of a directory gets `/` and no space: `ls alph` and
   Tab gave `ls alpha/`. With mark-directories off it gave `ls alpha`, with
   no `/` and no space.
2. A symbolic link to a directory gets no `/` and no space while
   mark-symlinked-directories is off, which is its default: `ls lin` and
   Tab gave `ls link`. A second Tab put in the `/`. With the variable on,
   the first Tab gave `ls link/`. menu-complete does the same.
3. When the text after the cursor starts with `/`, no second `/` goes in,
   and the cursor stays before the `/` that is there. `ls alph/x` with the
   cursor after `alph` gave `ls alpha/x`, and a Z typed next went in
   before the `/`. When the text after the cursor does not start with `/`,
   the mark goes in: `ls alphx` with the cursor before `x` gave
   `ls alpha/x`, with the cursor before `x`.
4. A `/` that the user types after the mark is text, as any key is.
   `alpha/` and a typed `/` gave `alpha//`.
5. A list shows the mark after each directory, and measures each column
   without it. `alpha/`, `alps/` and `beta/` were seven columns wide: the
   width of `alpha` and two spaces. With mark-directories off, the list
   showed no mark.
6. menu-complete puts in each completion with its mark: `alpha/`, then
   `alpine.txt ` with a space, then `alps/`.
7. insert-completions (M-*) puts in the names with no mark:
   `alpha alpine.txt alps `.
8. The start that several completions share gets no mark: `al` and Tab gave
   `alp`.

The smallest API is one field on `Candidate`:

```go
// Mode is the mode of the file that Replacement names, as
// fs.FileInfo.Mode gives it after a symbolic link is followed, with
// fs.ModeSymlink also set when the name is a symbolic link. The zero Mode
// says that the completion gets no mark.
Mode fs.FileMode
```

What rline does with it:

- A Mode that `IsDir` makes the completion a directory. rline puts the `/`
  in as points 1 to 8 say, from mark-directories and
  mark-symlinked-directories. `Suffix` is not used for a directory.
  `Display` holds the name without the mark, and rline adds the mark.
- `Add` sets no Mode, so every completer of today sees no change.
- hail stops putting `/` in `Display` and `Suffix`, and sets `Mode` from
  the file that it found.

The choices for the maintainer, each with a recommendation:

A. The shape. Recommended: `Mode fs.FileMode` on `Candidate`. It is a type
   of the standard library. Later, visible-stats (`*`, `@`, `=` and `|`)
   and colored-stats can use the same field with no new API. The cost is
   that `os.Stat` never gives `ModeDir` and `ModeSymlink` together, so the
   program sets both for a link to a directory, and the comment says so.
   The first alternative is two fields, `Dir bool` and `Link bool`, which
   say only what this decision needs. The second alternative is
   `Mark bool`, which says that `Suffix` is a mark. rline then shows the
   suffix after the name in a list, measures without it, does not double
   it, and leaves it out of insert-completions. The program reads
   mark-directories and mark-symlinked-directories itself, with
   `Variables`.
B. The second Tab on a link to a directory (point 2). Recommended: follow
   bash. When the only completion is a link to a directory and the word is
   already that completion, the mark goes in. The alternative is that the
   link never gets a mark while the variable is off.
C. A `/` typed after the mark (point 4). Recommended: follow bash, and do
   nothing special. The alternative is rline's own rule, which drops the
   second `/`.

The maintainer decided on 2026-12-01 with every recommendation: the field
`Mode fs.FileMode` on `Candidate`, a link to a directory that sets
`ModeDir` and `ModeSymlink`, the mark from mark-directories and
mark-symlinked-directories, a second Tab that puts the mark after a link
to a directory, and a typed `/` after the mark that is plain text.

bash 5.3.20 was run again on 2026-12-02, in the same folder, and showed
four more rules that rline follows:

1. A list and export-completions show the mark after a link to a
   directory too, while mark-directories is on, whatever
   mark-symlinked-directories says. With mark-directories off, they show
   no mark, and a link never gets one.
2. A link gets its mark from the first Tab when its whole name is already
   in the line: `ls link` and Tab gave `ls link/`. The second Tab of point
   2 is this rule. `ls linx`, with the cursor before `x`, gave `ls linkx`
   and then `ls link/x`.
3. menu-complete over several completions puts in a link with no mark.
4. export-completions prints the mark after each directory, but not after
   the start that the completions share.

`TestCompletionMarksADirectory`, `TestTheListMarksADirectory` and
`TestExportCompletionsMarksADirectory` in `comp_test.go` hold what bash
did. isocline's numbered menu does not read `Mode`, and backlog item 135
holds it.

### D128. A highlighter can ask how the line changed since it was last called. Decided.

rline hands a `Highlighter` the whole line on each draw. A highlighter that
parses the line again from its last tree, as transit does, must say which
bytes changed. `editBetween` in `_examples/transit/main.go` finds them. It
compares the text with the text before, from the start and from the end.
Each such program must keep the old text and write the same compare
(backlog item 27). The maintainer decided on 2026-11-30 to add an API, and
asked for the design first.

Facts that shape the design:

1. rline calls the highlighter once for each draw, and draws only when no
   keys wait (D67, D125). So one call can follow many edits: a paste, keys
   typed ahead, an undo, a recall from the history or a completion. One
   call needs one range that covers them all.
2. Two editors change the line: `internal/readline` for readline's
   commands, and `internal/editor` for isocline's menu and hints. A
   program command changes it through `Line.Replace` and `Line.Insert`.
3. The edit of tree-sitter, which transit takes, has a start, an old end
   and a new end, in bytes and as rows and columns. The row and the column
   of the old end need the old text.
4. An edit found by a compare is always correct for an incremental parser,
   even when it is not where the key went. A typed `a` in `aa` gives a
   range at the end, and the tree is the same.
5. The transit example also parses in its completer and in its function
   for `WithContinue`. With keys typed ahead, the completer can parse a
   text that rline never drew. So the tree of a highlighter is not always
   the tree of the text that rline handed it last.

The design:

```go
// Edit is how the line changed: the bytes from Start to OldEnd of Before
// became the bytes from Start to NewEnd of the line.
type Edit struct {
	Start, OldEnd, NewEnd int
	Before                string
}

// Edit returns how the line changed since this Session last called the
// highlighter. It reports false on the first call after the highlighter
// was set.
func (l *LineStyle) Edit() (Edit, bool)
```

What rline passes for each kind of change:

- A typed key, a kill, a yank, a transpose, a completion or a program
  command: the range of bytes that differ between Before and the line, as
  `editBetween` finds it. No end is inside a character.
- A paste or keys typed ahead: one range that covers every change, because
  there is one call.
- An undo or a redo: the range that differs, as for any other change.
- A recall from the history or a search: the range that differs between
  the old line and the entry. It is often the whole line.
- A move of the cursor alone: an Edit with Start, OldEnd and NewEnd equal.
- The first draw of the next line: the range from the last text of the
  line before to the new text. The new text is empty unless
  `ReadLineWith` gave text.
- The first call after `SetHighlighter` or `WithHighlighter`: false,
  because rline handed nothing before.

A highlighter that also parses in other places, as the transit example
does, compares Before with its own old text. When they differ, it uses its
own compare.

The choices for the maintainer, each with a recommendation:

A. The shape. Recommended: the method `LineStyle.Edit` and the type
   `Edit`. Every highlighter keeps working. The alternative is an
   interface `EditHighlighter` with `HighlightEdit(l *LineStyle, e Edit)`,
   which rline calls in place of `Highlight` when a highlighter has it.
B. Where the range comes from. Recommended: rline compares the text that
   it handed last with the text now, as `editBetween` does. The two
   editors do not change, and point 4 makes the result correct. The cost
   is one pass over the line for each draw. The alternative is that rline
   records each change in both editors and in `Line`, and joins them into
   one range. The range is then where the keys went, at the cost of a hook
   in every place that changes the line.
C. Rows and columns. Recommended: the Edit carries `Before`, and the
   highlighter works out the rows and the columns, as `pointAt` in the
   example does. The alternative is that the Edit also carries the three
   rows and columns, as the edit of tree-sitter does, in a `Point` type of
   rline.
D. A new line. Recommended: the edit runs on from the line before, so that
   the old tree still serves. The alternative is that each line starts
   with false.

The maintainer decided on 2026-12-01 with every recommendation: the method
`LineStyle.Edit` and the type `Edit`, a range that rline finds by a
compare of the text that it handed last with the text now, `Before` in
place of rows and columns, and a first edit of a new line that runs on
from the line before.

`bbcode.go` builds it. The Session keeps the text that its highlighter was
handed last. `SetHighlighter` forgets it, so the next call reports false.
rline hands the highlighter no empty line, as before, so an Edit can span
a line that was emptied. `TestTheHighlighterSeesHowTheLineChanged` and
`TestSetHighlighterStartsWithNoEdit` in `bbcode_test.go` hold typing, a
delete, a paste, a kill and its undo, a recall from the history, a change
inside a character and a new line. The transit example takes the Edit when
its Before is the text of its last parse, and compares the texts with its
own `editBetween` otherwise, because its completer and its function for
`WithContinue` also parse. `TestTheEditOfRlineGivesTheTreeOfOneParse` in
the example types a line through rline, and holds that every parse took
the Edit and built the tree of one parse.

### D129. rline uses inputrc v0.11.3, which reads an empty number and a text value as readline does. Decided. Amends D109.

The maintainer chose on 2026-12-01 to move rline, the config module and the
transit example from github.com/xo/inputrc v0.11.2 to v0.11.3, which was
released on that day. rline still takes the value of each variable from
inputrc, as D109 says. bash 5.3.20 was run with `INPUTRC` and `bind -v` on
2026-12-02.

1. A number variable set with no value takes the value that readline gives
   it. bash printed 100 for `set completion-query-items`, -1 for
   `set completion-display-width`, 500 for `set history-size`, 0 for
   `set keyseq-timeout` and 0 for
   `set completion-prefix-display-length`, and inputrc now gives the same.
   Point 9 of D109 is no longer true, and backlog item 102 is done.
2. A text variable takes the rest of the line. The spaces at its end are
   dropped, the spaces inside it stay, and a `#` is part of it:
   `set comment-begin a  b # c` gives `a  b # c`. A value that starts with
   a double quote ends at the closing quote: `"a b" c` gives `a b`. A
   double quote that is not closed starts the value: `"a b` gives `a b`.
   Backlog item 108 is done.
3. bell-style is a text variable. `set bell-style none # c` is an error in
   bash, and the style stays as it was. inputrc does the same.
4. `TestVariablesReadAsReadlineDoes` and the case `rc-string-spaces` of
   `TestEmacsCommandsMatchReadline` no longer skip. Each case failed with
   v0.11.2 and passes with v0.11.3.
5. inputrc still differs from readline in two places, and backlog item 134
   holds them with what bash printed. bash takes one word for
   `isearch-terminators`, and inputrc takes the rest of the line. bash
   keeps the single quotes around a text value, and inputrc removes them.

### D130. isocline's menu shows and puts in the mark of a directory. Decided. Amends D51 and D127, amended by D133.

D127 gave `Candidate` the field `Mode`, and readline's commands mark a
directory from it. isocline's numbered menu of `WithCompletionMenu` (D51)
did not read `Mode`, and showed a directory with no slash (backlog item
135). bash has no such menu. The maintainer decided on 2026-12-01 that the
menu shows a directory as readline's list shows it, and that an entry taken
from the menu gets what readline puts in for that completion.

1. The menu shows a slash after a directory, and after a link to one, while
   mark-directories is on, as readline's list shows them (point 1 of the
   rules of 2026-12-02 in D127). The list that PageDown shows does the same.
   The columns of the menu are measured with the slash, so that no slash is
   cut off.
2. An entry taken from the menu gets the mark that readline's menu-complete
   puts after it: a slash after a directory while mark-directories is on,
   and after a link to a directory only while mark-symlinked-directories is
   on too (point 6 of D127, and point 3 of its rules of 2026-12-02).
3. The only completion, which Tab puts in with no menu, gets the mark that
   readline's complete puts after it. A link to a directory gets its mark
   once its whole name is in the line, so a second Tab puts it in (points 1
   and 2 of D127).
4. When the text after the cursor starts with a slash, no second slash goes
   in, and the cursor stays before it (point 3 of D127).
5. A file taken from the menu gets no `Suffix`, as before. readline's
   menu-complete puts a space after a file, but this decision is about a
   directory, and the corpus of the C holds the menu without it.

This amends D127, which said that the menu does not read `Mode`, and D51,
whose menu now shows the mark. `TestTheMenuMarksADirectory` in
`comp_test.go` holds this decision against the lines that bash left in
`TestCompletionMarksADirectory`.

### D131. A tab in one row stops where bash stops it, and the margin starts again after a list. Decided. Amends D119 and D126.

Backlog item 133 found that bash expands a tab in a row that scrolls
sideways in a way that changes with where the row scrolled. bash 5.3.20 was
run on 2026-12-02 under a pseudo-terminal on Linux amd64, with TERM=dumb,
and with TERM=xterm and horizontal-scroll-mode on. The terminal was 20 or 30
columns wide, and the prompt was `$ `, `test$ ` or 28 columns wide. A tab
was typed after 0 to 59 letters, and after other tabs. Both terminals showed
the same rules. None was read from readline's C (D47). The maintainer asked on
2026-12-01 that rline follow bash in both.

1. bash cuts the line, prompt included, into pieces as wide as the row,
   which is one column less than the terminal. A tab goes to the next
   column that is a multiple of eight, counted from the start of the piece
   that the tab starts in. A tab that goes past the end of a piece does not
   move the pieces after it. At 20 columns the pieces start at the columns
   0, 19 and 38 of the line. So a tab that starts at a column from 19 to 26
   ends at the column 27, and a tab at the column 38 ends at 46. Before,
   rline counted from the start of the line. This amends point 7 of D119,
   and the paragraph of D126 that left the tab to the backlog.
2. Where the row scrolled does not change a tab. The backlog saw a change
   because a tab in the second piece is on the screen only after the row
   has scrolled.
3. After a list of completions and after clear-screen, bash works the
   margin out again from the left edge of the line, as for a new line.
   rline kept the margin of the row before. This amends point 10 of D119.
4. When the terminal changes width, bash on a dumb terminal writes a
   carriage return, spaces as wide as the new row and a carriage return,
   and then the row from the left edge, with the margin worked out again.
   rline wrote only what changed before. D126 gives the same rule with
   ESC [ K for horizontal-scroll-mode.

`TestDumbTerminalDrawsAsBash`, `TestHorizontalScrollModeDrawsAsBash` and
`TestARowIsDrawnAgainOnAResize` hold this decision.

### D132. The row of horizontal-scroll-mode stays one column narrower than the terminal after a resize. Decided. Amends D126.

bash 5.3 with horizontal-scroll-mode uses one column less than the terminal
for the row until the first resize, and every column after it (point 2 of
the rules of 2026-12-02 in D126). rline keeps the row one column narrower
than the terminal after a resize too, as bash does on a dumb terminal. The
twentieth open question asked the maintainer whether rline follows bash there
(backlog item 138).

The maintainer chose on 2026-12-01 to keep the row one column narrower than
the terminal, before and after a resize. A row as wide as the terminal puts
the `>` in the last column. A terminal that wraps at once after its last
column then moves the cursor to the next row. A row one column narrower never
writes in the last column.

This departs from bash, not from the C. [PORT.md](PORT.md) lists it,
`resizeDumb` in `dumb.go` carries the comment, and
`TestARowIsDrawnAgainOnAResize` holds it.

### D133. isocline's menu puts in the suffix of an entry as menu-complete does. Decided. Amends D130.

Point 5 of D130 said that a file taken from isocline's numbered menu gets
no `Suffix`, where readline's menu-complete puts a space after it. The
maintainer chose on 2026-12-01 to measure menu-complete in bash and to follow
it, for a plain file, a directory, a link to a directory and a completion that
is not a file.

bash 5.3.20 was run as `bash --norc --noprofile -i` under a
pseudo-terminal on Linux amd64 on 2026-12-02, in the folder of D127, with
`complete -W "alpha alpine beta" foo` and
`complete -o nospace -W "alpha alpine beta" bar`. menu-complete did this:

1. A file at the end of the line gets a space: `ls al` gave
   `ls alpine.txt ` on its second press. The only completion gets the same
   space: `ls alpi` gave `ls alpine.txt `.
2. A file before other text gets no space. This holds when the text after
   it starts with a space, as in `ls alpine.txt x`, and when it does not,
   as in `ls alpine.txtx`.
3. A directory gets its mark and no space: `ls alpha/`, and
   `ls alpha/ x` before a space.
4. A link to a directory gets no mark and no space while
   mark-symlinked-directories is off: `ls link`.
5. A completion that is not a file follows the same rule as a file: a space
   at the end of the line, as in `foo alpha `, and none before other text,
   as in `foo alpha x` and `foo alphax`. With `-o nospace` no space goes
   in: `bar alpha`.

rline's `Candidate` has no kind of completion other than `Mode`. A file and
a word that is not a file both have the zero `Mode`, and the program gives
the space in `Suffix`, as `Completion.Add` does (D56). So the menu follows
one rule for both:

- An entry taken from the menu, and the only completion that Tab puts in
  with no menu, get their `Suffix` when the word reached the end of the
  line. A directory gets the mark of D130 and no `Suffix`.
- A preview of the selected entry shows the `Suffix` too, because the
  preview shows what taking the entry does.
- A hint is taken with no `Suffix`. The hint does not show one, and bash
  has no hint, so rline keeps what it did.
- With `WithAutoTab`, an entry that its `Suffix` ended is not completed
  again. Before, a file got no space, and the completion that came next
  found the same file and changed nothing. With the space, the completion
  that comes next would open the menu of the next word at once. A
  directory, which gets no space, is completed again as before.

The corpus of the C gives no `Suffix`, so it still matches.
`TestTheMenuPutsInTheSuffixAsMenuCompleteDoes` and
`TestTheMenuMarksADirectory` in `comp_test.go` hold what bash did, and
`TestAutoTabStopsAfterASuffix` holds the last point.

### D134. The question before a list goes on a row of its own, and Ctrl-C goes below the screen, as bash does. Decided. Amends D122, amended by D136.

D113 makes bash 5.3 on Linux amd64 the oracle for what rline does. bash
5.3.20 was run under a pseudo-terminal on Linux amd64 on 2026-12-02, with
TERM=xterm, `PS1='test$ '` and no inputrc but the lines named. None was
read from readline's C (D47).

The question before a long list of completions (backlog item 131), with
`set completion-query-items 2`:

1. bash goes to the last row of the line, and writes a newline and the
   question on a row of its own. The cursor stays after the question.
2. After y, bash writes a newline, the list, and the prompt and the line
   below the list, with the cursor where it was in the line.
3. After n, bash writes a newline, and the prompt and the line below the
   question.
4. Another key rings the bell, and bash waits for the answer.
5. Ctrl-C writes ^C after the question, as point 7 of D122 says.

Before, rline showed the question below the line in the style
`rline-info`, and the cursor stayed in the line. It now does as bash does,
and writes the question with no style. On a dumb terminal and with
horizontal-scroll-mode, rline did so already (D119, D126). This amends
point 7 of D122, which moved the cursor to the end of the question first.

Ctrl-C on a line taller than the terminal (backlog item 132), with a
terminal of 20 columns and 5 or 6 rows and a line of 6, 8 or 13 rows:

6. When the last row of the line is on the screen, bash goes down to it,
   as point 2 of D122 says.
7. When the line goes on below the screen, bash goes down to the row below
   the last row that the screen shows. The screen scrolls one row, and that
   row stays empty. Then the newline follows, and the next prompt starts
   below the empty row. After C-a on a line of 8 rows on a terminal of 5,
   bash went down 5 rows from the first.

Before, rline went down to the last row that the screen shows. It now goes
one row further, as bash does. This amends point 2 of D122.

`TestInterruptLeavesTheLineAsBash` holds this decision against the bytes
of bash.

### D135. A session recorded on Windows is the screen of the console after each step. Decided. Amends D4.

D4 compares the bytes that the C demo writes with the bytes that the port
writes. Linux and macOS record those bytes under a pseudo-terminal. Windows
has no pseudo-terminal. Its pseudo console, from `CreatePseudoConsole`, does
not pass on the bytes of the program. conhost, the program that keeps the
console, draws its own copy of the screen and writes its own escape
sequences for it when its renderer runs. So a recording of those bytes holds
conhost's drawing, which can change with timing from one run to the next.

The maintainer decided on 2026-12-01 that a recording on Windows compares the
screen of the console after each step: the text, and the colors when the
recorder can read them. It does not compare bytes. This amends D4 for Windows
only. Linux and macOS still record and compare bytes.

What was built on 2026-12-02 (backlog item 19):

1. `RecordScreens` in `internal/capture/record_windows.go` frees the
   console of the process, makes a new one with `AllocConsole` of the size
   of the session, and starts the program on it. It types the bytes of each
   step as the key events that a console delivers for those keys, with
   `WriteConsoleInputW`. It reads the screen every 20 milliseconds with
   `ReadConsoleOutputW`, and takes the screen when it has stayed the same for
   the quiet period of the step. It does not use a pseudo console: the
   console of its own is the one that `sys_windows_test.go` already runs on
   over SSH, and its screen can be read directly.
2. A recording is the type `Screens`, and its text format starts with
   `# rline capture screens v1`. Each step holds the keys that it sent, every
   row of the screen, the cursor, and the console attribute of each cell
   where it is not the default. The attribute is the 16 colors and the flags
   that `ReadConsoleOutputW` gives, so a color of 256 colors or of 24 bits
   is compared as the console approximates it.
3. The recordings of the C demo go in `internal/capture/testdata/windows/`,
   with the names of the sessions of Linux and macOS.
   `TestGoldenSetIsPresent` holds them as it holds those of the other two.
4. `_examples/isocline` is the sample program of isocline written with
   rline. `TestExampleMatchesTheC` records the same sessions from it and
   compares the screen after each step with the screen of the C. The steps
   where rline departs from the C on purpose are listed in
   `exampleDepartures`, each with its reason, and such a step must differ,
   so that a departure that is gone does not stay in the list.

`Record`, which records bytes, still returns `ErrUnsupported` on Windows,
and `RecordScreens` returns it on every other system.

The run on Windows 11, on 2026-12-02:

5. The recorder recorded the 13 sessions of the C demo, and two more
   recordings of each were the same, so the recordings are stable. They are
   in `internal/capture/testdata/windows/` as the recorder wrote them, and
   CI no longer skips `TestGoldenSetIsPresent` on Windows.
6. The first comparison found that rline wrote its escape sequences as text
   on a console that the program had not set up, because it turned them on
   only while a line was read. `outputMode` in `sys_windows.go` fixed it
   (backlog item 141), and `TestConsoleOutputReadsEscapeSequences` passed
   there, while three builds broken on purpose failed it.
7. After the fix every session matched the C, except the steps in
   `exampleDepartures`. The step of `hangul-jamo` came out of that list,
   because the Windows console shows the same screen for both demos.

### D136. A resize while the question before a list waits draws the line over the question, as bash does. Decided. Amends D134.

D134 put the question before a long list of completions on a row of its
own, and until the answer a draw wrote nothing. A resize then drew nothing
either, and the cursor stayed after the question (backlog item 139). D113
makes bash 5.3 the oracle. bash 5.3.20 was run under a pseudo-terminal on
Linux amd64 on 2026-12-02, with TERM=xterm, `PS1='test$ '`,
`set completion-query-items 2`, and a line of one row and of two rows. The
kernel sent bash SIGWINCH for each change of size. None of it was read from
readline's C (D47).

1. bash clears the row of the question, and the rows above it, as many as
   the line had below its first row. It draws the prompt and the line from
   the top one, with the cursor where it was in the line. So the question
   goes from the screen, and the line shows twice when it had one row.
2. It does so for a change of the width and for a change of the rows alone.
3. The question still waits. y writes a newline, the list and the line from
   the cursor in the line, not from below its last row. So when the cursor
   is not on the last row, the list goes over the rows of the line below
   it. n writes a newline and the line from the cursor in the same way.
4. A key that answers nothing rings the bell, as before.
5. Ctrl-C after the resize ends the line as it ends any line: ^C at the
   cursor, and the cursor goes down to the last row of the line (D122).
6. A second resize draws the line as a resize draws it at any time.

The maintainer decided on 2026-12-02 that rline does the same, except in one
place: after y, rline goes down to the last row of the line before it writes
the list, as it does before any other list, so that nothing of the line is
overwritten. This is a departure from bash, and [PORT.md](PORT.md) lists it.
n still writes from the cursor, as bash does.

`resizeAtQuestion` in `prompt.go` carries the comment, and `TestAResizeAtTheQuestionDrawsTheLineAsBash` holds it against
the bytes of bash, read as screens on xterm and on a terminal that reflows
its rows. Where the list starts after y, the test adds the move to the last
row of the line to the bytes of bash. On a terminal that reflows, a line of two rows that gets wider
still differs, because rline ends each full row with a line break where
bash lets the terminal wrap it (D91, backlog item 145).

### D137. After a raw byte above 0x7f, the cursor moves right by writing the text again, as readline does. Decided.

In a locale whose characters are one byte each, with output-meta on, rline
writes a byte above 0x7f as it is (D111, D112). It counts one column for
each byte, but the terminal decides how many columns the bytes take. A
terminal that reads UTF-8 shows the two bytes of é in one column.

uitest ran the session `c-locale-meta` on 2026-12-02 in kitty, ghostty,
wezterm, gnome-terminal, tmux and foot (backlog item 112). It runs the C
locale, the four meta variables of /etc/inputrc, and the keys c, a, f, é,
" ok", M-b, M-b and C-e. rline put the cursor at the column that it
counted, with a carriage return and ESC [ n C, so the cursor was one column
to the right of where it belonged after é. GNU bash 5.3.20 kept its cursor
on the text in every terminal. Its log shows that it moves left with
backspaces or a carriage return, and moves right by writing the text again.
The cursor then stays where the terminal put it. None of this was read from
readline's C (D47).

The maintainer decided on 2026-12-03 that this is a fault, and that rline
fixes it. When the text before the cursor on its row holds a byte above 0x7f
that goes out as it is, rline moves to the left edge of the row and the end of
the prompt, as before, and writes that text again in its colors, in place of
ESC [ n C. Everywhere else the move is unchanged, so no recording changes.

`cursorTo` in `prompt.go` carries the comment, and
`TestTheCursorFollowsTheTerminalAfterARawByte` holds it on a screen that
reads UTF-8. Two cases are not fixed, and backlog item 150 holds them: the
row of horizontal-scroll-mode (D126) still moves right with ESC [ C, and a
prompt is measured one column for each byte in such a locale too.

### D138. In a locale of single bytes, the row of horizontal-scroll-mode and the prompt are written again to move right, as bash does. Decided. Amends D126.

D137 left two places that count one column for each byte above 0x7f in a
locale of single bytes (backlog item 150). A terminal that reads UTF-8 shows
the two bytes of é in one column. The two places are the row of
horizontal-scroll-mode (D126), and a prompt that holds such bytes. The
maintainer decided on 2026-12-03 to measure bash and then fix. In their words:
"Measure bash, then fix".

bash 5.3.20 was run as `bash --norc --noprofile -i` under a pseudo-terminal
on Linux amd64 on 2026-12-03. The terminal was 20 columns wide, with
TERM=xterm and LC_ALL=C. The inputrc file held the four meta lines of
/etc/inputrc (`set meta-flag on`, `set input-meta on`,
`set convert-meta off`, `set output-meta on`), with and without
`set horizontal-scroll-mode on`. Some runs had no meta lines, and some ran
in POSIX, in C.UTF-8, and in en_US.ISO-8859-1, which `localedef` built for
the test. PS1 was `$ ` or `café> `, with é as the bytes C3 A9. Each step of
keys was sent in one write. None of it was read from readline's C (D47).

What bash did:

1. In C, in POSIX and in Latin-1, bash moved the cursor right by writing
   the text again. It did so in the row of horizontal-scroll-mode and
   without the mode, in ASCII too, and with output-meta on or off. In
   C.UTF-8 it wrote ESC [ C for each column, as D126 says.
2. The keys "caf", C3 A9, " ok", M-b, M-b and C-e, with the mode on, made
   bash write two backspaces, then a carriage return and `$ `, then
   `café ok`. On a screen that reads UTF-8, the cursor ended after "ok", in
   column 9.
3. bash moves past the prompt by writing a carriage return and the prompt
   again. With PS1 `café> ` and the keys 0123456789, C-a wrote a carriage
   return and `café> `. In a short line, bash moved with backspaces and by
   writing the text, and never with ESC [ C. So its cursor stayed on the
   text, and the text started right after the prompt.
4. bash counts one column for each byte of the prompt and of the line. In
   the row of horizontal-scroll-mode the row scrolled one key early, and
   the `>` was one column short of the end of the row.
5. bash moves left with one backspace for each byte. A backspace over é
   takes the cursor one column too far left on such a screen. After five
   C-b from the end of `café ok`, the cursor was on f. The next C-f wrote
   C3 alone over f, and the next A9. The screen then showed `caé  ok`.
6. ESC [ n @ counts bytes too. x, é and y typed in the middle of the line
   wrote ESC [ 4 @, and the screen kept one blank too many.
7. A line that reaches the column that bash counts as the last wraps with a
   space and a carriage return. On a screen that reads UTF-8 that row is
   not full, so the carriage return went to the start of the same row, and
   the next keys were written over the prompt.

What rline does:

1. In the row of horizontal-scroll-mode, on a terminal that does not send
   UTF-8, a move right writes the columns again from the cursor, in their
   colors. A move from the left edge writes the row up to the column. It
   does so in ASCII too, as bash does. This amends point 5 of D126, which
   said ESC [ C for each column. In UTF-8 nothing changes. rline writes
   the bytes that bash wrote for points 2 to 5, so it follows bash where
   bash's cursor goes too far left in point 5. isocline's menu and the
   inline help below the row bring the cursor back in the same way.
2. Without the mode, a prompt that holds a byte above 0x7f, on such a
   terminal, is written again on each draw. rline moves past it by writing
   it again, as bash does, and not with ESC [ n C. The same holds for the
   prompt of a row after the first (D96), and for the continuation marker,
   which bash does not have. A prompt that fills rows of its own is not
   written again to move the cursor, and backlog item 152 holds it. The
   program's output in front of the prompt (D67) is still passed with
   ESC [ n C.
3. rline still counts one column for each byte of the prompt and of the
   line, as bash does in point 4.

What stays different from bash:

1. rline writes no ESC [ @, as D126 says, so it leaves no blank in point 6.
2. rline ends a full row with a line break (D91), so at the wrap of point 7
   the prompt stays on the screen.
3. Without horizontal-scroll-mode, rline goes back with a carriage return
   and writes the text again (D137). So a move left over é leaves its
   cursor on the text, where bash's backspaces leave it one column too far
   left, as in point 5. This was so before D138. The maintainer has not
   decided whether rline copies bash here, and backlog item 151 holds it.

`rightByText` and `dumbMove` in `dumb.go`, and `cursorTo` and `rawText` in
`prompt.go`, carry the comments.
`TestHorizontalScrollModeWritesTheRowToMoveRight` holds the bytes of bash
for points 1 to 5 with the mode on. `TestThePromptIsWrittenAgainToMovePastIt`
holds the screens of bash for a prompt with é without the mode.
`TestOtherPromptsAreWrittenAgainToMovePastThem` and two cases of
`TestHorizontalScrollModeShowsWhatRlineAdds` hold what bash does not have.

### D139. In one row, a line that goes on starts a row of its own, as bash starts PS2. Decided. Amends D119 and D126, amended by D143, D146 and D162.

hail found on 2026-12-03 that rline v0.16.0 wrote no continuation prompt on
a dumb terminal (backlog item 156). hail reads with `WithContinue`,
`WithPrompt("", "")` and `SetPrompt("", "> ")`. Under a pseudo-terminal
with TERM=dumb, PS1='test$ ', PS2='> ' and INPUTRC=/dev/null, the keys
"if true" and Enter made bash 5.3.20 write `if true\r\n> `. They made rline
write `if true^J`. On TERM=xterm the rows were drawn as they must be. D113
makes bash 5.3 on Linux amd64 the oracle, and rline now does what bash does.

bash 5.3.20 was run as `bash --norc --noprofile -i` under a pseudo-terminal
on Linux amd64 on 2026-12-03, with LANG=C.UTF-8 and PS2='> '. The terminal
was 20 or 80 columns wide. TERM was dumb with INPUTRC=/dev/null, or xterm
with an inputrc file that held `set horizontal-scroll-mode on`. PS1 was
`test$ `, `$ `, or `top` and `test$ ` on two lines. Each key, or each step
of keys, was sent in one write. None of it was read from readline's C
(D47).

What bash did:

1. At Enter on a line that is not finished, bash finishes the line, writes
   a carriage return and a newline, and reads the next line after PS2. On a
   dumb terminal it wrote `\r\n> `. With horizontal-scroll-mode it wrote
   `\r\n`, then `ESC [?2004l`, a carriage return and `ESC [?2004h`, which
   turn bracketed paste off and on, and then `> `.
2. bash draws the new line in its own row, as any line in one row, with
   PS2 as its prompt. The row scrolls at the same columns, and its margin
   starts at the left edge of the new row. C-e, C-b, Left and Backspace
   wrote the same bytes as in the first row.
3. The row before stays on the screen as it was, and no key goes back to
   it. At the start of the new row, Backspace and Left rang the bell, and
   C-a wrote nothing.
4. A newline typed with C-v C-j in the new row shows as ^J, as point 7 of
   D119 says.
5. clear-screen writes the new row again with PS2 and nothing of PS1. On a
   dumb terminal it wrote `\r\n> a^Jb`. With horizontal-scroll-mode it wrote
   `ESC [H`, `ESC [2J` and `> a^Jb`. A PS1 of two lines wrote no line of
   PS1 again.
6. With show-mode-in-prompt on, the mode string goes in front of PS2 too.
   bash wrote `\r\n@> `.
7. Ctrl-C in the new row wrote ^C where the cursor was, and then the
   newline, as D122 says.
8. When Enter, a and b came in one write with Ctrl-C after them, bash wrote
   only ^C after `if true`, and then the newline. The terminal sent the
   signal at once, and bash did not read Enter.
9. The next line starts with PS1 and in a row of its own, and shows a
   newline typed with C-v C-j as ^J.

What rline does:

1. In one row, Enter can put in a newline because the function of
   `WithContinue` says that the line goes on, or because a line
   continuation character ends the row. At the next draw, rline draws the
   row as it ends, and writes a newline. The row starts after the newline.
   Its prompt is the mode string and the prompt of a row after the first.
   That prompt is what the function of `WithRowPrompt` gives (D96), or else
   the continuation marker. The margin of the row starts at its left edge.
   A hint goes in the new row, and a highlighted brace goes from the row
   that ends, as D89 takes it from a finished line.
2. `ReadLine` returns every row as one text, and the history keeps them as
   one entry, as on any terminal.
3. rline writes the bytes of bash for points 1 to 9. With
   horizontal-scroll-mode it does not turn bracketed paste off and on at the
   newline, because the line does not end. The screen is the same. For
   point 8, rline reads Enter, a and b, and draws none of them before ^C,
   as D122 says. That is why the newline waits for the next draw.
4. The rows are one line for readline's commands, as `WithContinue` says
   (D46). So C-a goes to the start of the first row, and Backspace at the
   start of a row deletes the newline. bash cannot do this, and D113 does
   not settle what the row shows then. Until the maintainer decides, the row
   holds the whole line from its start, with ^J for each newline, as before
   this decision. It does so while the cursor is before the newline, or when
   the text before the newline changed. When the cursor comes back after the
   newline and that text is as it was, the row starts after the newline
   again. The twenty-first open question asks the maintainer.
5. Enter in the middle of the row breaks the line at the cursor, as
   `WithContinue` says. The text after the cursor goes from the row that
   ends, and the new row starts with it. bash finishes the whole line, and
   leaves the text after the cursor on the screen.
6. rline puts the newline in place of a line continuation character, so the
   `\` goes from the screen. bash leaves it there.

This amends point 7 of D119, which showed every newline as ^J. It amends
choice E of D126, which showed the rows that `WithContinue` starts as ^J,
and did not call the function of `WithRowPrompt` in one row. A newline that
Enter did not put in, such as one typed with C-v C-j, still shows as ^J.

`breakRow`, `rowStart` and `endRow` in `dumb.go` carry the comments.
`TestDumbTerminalContinuesLinesAsBash`, `TestOneRowContinuesLinesAsBash` and
`TestALineThatGoesOnOnARealTerminal` hold the bytes and the screens of bash.
`TestARowAfterANewlineThatEnterPutIn`, `TestAHintGoesToTheRowAfterTheNewline`,
`TestABraceGoesFromTheRowThatEnterEnds` and two cases of
`TestHorizontalScrollModeShowsWhatRlineAdds` hold what bash does not have.

### D140. Session.Palette gives the colors that rline writes, and ansi.PaletteMono when color is off. Decided. Amended by D150.

The usql session asked on 2026-12-03 for a way to read the palette that
rline found for the terminal (backlog item 154). usql colors what `\p`,
`\sv` and `\sf` print with escape codes of its own, outside the line
editor. Its work item W90 takes the depth of color from the terminal as
rline finds it. The maintainer decided on 2026-12-03, in their words:
"Session.Palette(), Mono when color is off".

1. `Session.Palette() ansi.Palette` returns the palette in which rline
   writes color. `newTerm` and `detectPalette` in `term.go` find it from
   `COLORTERM`, `TERM` and the variables of some terminals. With
   `WithTerminal`, the Terminal gives it, and it is 256 colors when the
   Terminal does not say (D79).
2. It is `ansi.PaletteMono` when rline writes no color. That is so with
   `WithColor(false)`, with `NO_COLOR` set, on a dumb terminal (D119), and
   when the output is not a terminal, such as a pipe or a file. In each case
   the terminal of the Session has color off, and Palette reads that one
   switch. So a new cause of no color gives Mono too.
3. The answer is what rline itself writes. A Session that does not edit,
   because its input is not a terminal, still writes the colors of markup
   to an output that is a terminal. So it gives the palette that it found,
   and not Mono. A Session with `WithTerminal` gives the palette of the
   Terminal, or Mono when color is off.
4. A Session that `New` did not make, such as the zero Session, gives Mono,
   because it writes nothing.
5. The palette does not change after `New`, so Palette is safe to call from
   any goroutine.
6. D61 says that a Session has no getters for what the program gave it.
   Palette gives what rline found, and not what the program gave.

`term.colors` in `term.go` carries the comment. `TestPaletteIsWhatRlineWrites`
holds each case. For an output that is not a file, it also makes sure that
the markup that the Session writes holds a sequence of color exactly when
Palette is not Mono.
`tools/mutate.sh` broke `term.colors`, `Session.Palette` and the palette
of a Terminal in four ways on 2026-12-03, and the test failed each time.

### D141. Session.Set changes the history, the prompt, the completer and the highlighter after New, with the options of New. Decided. Amended by D145.

The usql session asked on 2026-12-03 for a way to change the history
options of a Session after `New` (backlog item 155). usql's `\config` sets
`history.size`, `history.file_size`, `history.control` and
`history.ignore` while it runs. Those are `WithHistoryLimit`,
`WithHistoryFileLimit`, `WithHistoryControl` and `WithHistoryFilter`. The
maintainer decided on 2026-12-03, in their words: "Session.Set(opts
...Option), using the `With*` options". They did not say what Set does with an
option that cannot change after `New`. They were told the rule of point 3, and
did not object.

1. `Session.Set(opts ...Option) error` applies options to a Session that
   exists. Each option has the effect that it has in `New`.
2. Set takes `WithHistoryFile`, `WithHistoryLimit`, `WithHistory`,
   `WithHistoryFileLimit`, `WithHistoryControl`, `WithHistoryFilter`,
   `WithHistoryDuplicates`, `WithManualHistory`, `WithHistoryFileMode`,
   `WithPrompt`, `WithCompleter` and `WithHighlighter`. rline reads each of
   these values when it uses it: when a line goes into the history, at a
   save, at a draw or at a completion. `SetPrompt`, `SetCompleter` and
   `SetHighlighter` already change the last three, and Set does what those
   methods do.
3. Set refuses every other option. It looks at every option before it
   applies one. When it finds one that it refuses, it applies none, and
   returns the new error `ErrNotSettable`, wrapped with the name of each
   such option, such as "changing WithColor, WithStdout after New: not
   settable". Many of the other options set up the terminal, the decoder or
   the keymaps in `New`: the streams, `WithTerminal`, color, the inputrc
   options, vi mode, the completion menu, the commands and the log. The
   rest change how a line is drawn or edited, and were not checked one by
   one for a change in the middle of a line. A later decision can add one
   when a program asks for it.
4. Set must know the name of an option and whether it takes it. So
   `Option` is now a struct and not a function type. It holds the name, the
   function that applies the option to the config of `New`, and the part
   of the Session that Set changes. A program makes an Option only with the
   With functions, because the config type is not exported, so no program
   changes. The zero Option changes nothing, in `New` and in Set.
5. The history follows bash where bash has the same variable. bash 5.3.20
   ran on Linux amd64 on 2026-12-03 as `bash --norc --noprofile -c`, with
   `set -o history` and an empty `HISTFILE`. When `HISTSIZE` went from 10
   to 2, the history kept the two newest entries. When it went back to 10,
   the entries did not come back. `HISTSIZE=0` emptied the history. Set
   does the same with `WithHistoryLimit`. `New` drops the oldest entries in
   the same way when the file holds more lines than the limit.
6. When the limit was zero, the history held nothing and `New` read no
   file. A limit above zero then reads the file, as `New` reads it. Without
   that read, the next save would write only the lines typed since, because
   rline writes the whole file from the history.
7. `WithHistoryFile` with the name in place changes nothing. With another
   name, the history drops what it holds and reads the new file with the
   limit, as `New` reads it. `SetHistoryFile` still changes the name and
   reads nothing. Set takes `WithHistoryFile` because `config.HistoryOptions`
   gives it whenever there is a file. So usql can give Set everything that
   `HistoryOptions` returns.
8. The file limit, the control, the filter and the file mode apply from the
   next line that goes in, or from the next save. `ReadLine` saves after
   each line, and `SaveHistory` saves at once. The control and the filter do
   not take out an entry that is in the history already, as `HISTCONTROL`
   and `HISTIGNORE` do not in bash. In bash, an assignment to
   `HISTFILESIZE` cuts the file at once: in the same run, with a file of
   four lines, `HISTFILESIZE=2` left the last two lines. rline cuts the file
   at the next save. "Known departures" in [PORT.md](PORT.md) lists this.
9. `WithHistoryControl` in Set turns on the rule of D103, as it does in
   `New`, so `ReadLine` then keeps every line that is not empty.
10. Set is not safe to call while `ReadLine` runs on another goroutine. No
    method of a Session is safe then except `RunAtPrompt` and `Palette`, and
    `SetHistoryFile`, `SetPrompt`, `SetCompleter` and `SetHighlighter` take
    no lock either. A program calls Set between two reads, or from the
    function of `RunAtPrompt`, which runs on the goroutine of `ReadLine`.
    There, a change to the history applies to the line that is read.
11. Set returns `ErrClosed` after `Close`, as `SetVariable` does.

An empty `history.size` leaves the default, so `config.HistoryOptions`
then gives no `WithHistoryLimit`. Through Set, an empty value therefore
keeps the value in place, and does not go back to the default. The same
holds for `history.file_size` and `history.ignore`. Backlog item 158 holds
this for the config module.

`Set` and `settings` in `rline.go`, and `configure` and `setLimit` in
`history.go`, carry the comments. `TestSetTakesTheOptionsOfD141` holds the
list of point 2, and `TestEveryOptionIsNamedForItsFunction` the names of
point 4. `TestSetChangesNothingWhenItRefuses` holds point 3,
`TestSetChangesTheHistoryAsNewDoes` point 1 for each history option,
`TestSetLowersTheLimitAsBash` point 5, `TestSetTurnsTheHistoryOnWithItsFile`
point 6, `TestSetReadsAnotherHistoryFile` point 7,
`TestSetChangesThePromptTheCompleterAndTheHighlighter` the last three
options, and `TestSetFromRunAtPrompt` point 10 under `go test -race`.
`TestSetKeepsWhatItIsNotGiven` holds that Set changes only the settings of
the options that it is given, and `TestSetChangesTheKeysWhileALineIsRead`
that a lower limit reaches the keys of the line that is read.
`tools/mutate.sh` broke `Set`, `settings`, `configure`, `setLimit` and the
names of the options in 37 ways on 2026-12-03, and a test failed each time.
The tests of D99 hold `configure`, which `New` uses too.

### D142. Without horizontal-scroll-mode, rline keeps its cursor on the text after a byte above 0x7f, where bash does not. Decided.

D138 measured bash 5.3 in a locale whose characters are one byte each. In
point 5 of what bash did, bash moves left with one backspace for each byte.
A terminal that reads UTF-8 shows the two bytes of é in one column, so a
backspace over é takes bash's cursor one column too far left. After five
C-b from the end of `café ok`, the cursor was on f. The next C-f wrote C3
alone over f, and the next wrote A9. The screen then showed `caé  ok`.
Without horizontal-scroll-mode, rline goes back with a carriage return and
writes the text again (D137), so its cursor stays on the text. D113 makes
bash the oracle, and point 3 of what stays different from bash in D138 left
the choice to the maintainer (backlog item 151).

The maintainer decided on 2026-12-03, in their words: "Keep rline's cursor
right".

1. rline keeps what D137 does, and the code does not change.
2. This departs from bash, not from the C. "Known departures" in
   [PORT.md](PORT.md) lists it with the bytes that bash writes. Backlog
   item 151 is done.
3. With horizontal-scroll-mode, rline still writes the bytes of bash, as
   point 1 of what rline does in D138 says. This decision does not change
   that row.

`cursorTo` in `prompt.go` carries the comment.
`TestTheCursorFollowsTheTerminalAfterARawByte` holds the cursor of rline,
as D137 says. `tools/mutate.sh` made `cursorTo` move with ESC [ n C after
such a byte on 2026-12-03, and the test failed.

### D143. In one row, the keys stop at a newline that Enter put in, as in bash. Decided. Amends D46 and D139.

D139 starts a row of its own in one row, on a dumb terminal or with
horizontal-scroll-mode, when Enter puts in a newline because the line goes
on. In rline the rows were still one line for readline's commands (D46), so
C-a, Left, Backspace and other keys went back before the newline. bash
finishes the line at Enter, and no key goes back to it. Point 4 of what
rline does in D139 asked the maintainer what the row shows then, in the
twenty-first open question (backlog item 157). The maintainer decided on
2026-12-03, in their words: "Keys stop at the newline, as bash".

bash 5.3.20 was run as for D139, as `bash --norc --noprofile -i` under a
pseudo-terminal on Linux amd64 on 2026-12-03. TERM was dumb with
INPUTRC=/dev/null, or xterm with an inputrc file that held
`set horizontal-scroll-mode on`. LANG was C.UTF-8, PS1 was `$ `, PS2 was
`> `, and the terminal was 20 or 40 columns wide. Each step of keys was sent
in one write, 400 ms after the step before. The keys came after `if true`
and Enter, which started the row. None of it was read from readline's C
(D47).

What bash did:

1. At the start of the row, C-b, Left, Backspace, C-h, C-w, C-u,
   C-x Backspace, C-t, M-t, undo and revert-line rang the bell. C-a, Home,
   M-b and M-Backspace wrote nothing. With `ab` in the row and the cursor at
   its start, the same keys did the same. Both ways of drawing wrote the
   same bytes.
2. The kill ring stayed. After C-w killed `foo` on the line before, C-y in
   the row put in `foo`. Undo took the yank back, and the next undo rang the
   bell. revert-line took back what was typed in the row, and the next one
   rang the bell.
3. The history keys and the searches changed the row only. M-< showed
   `> echo one`, and C-n `> echo two`. C-r showed
   `(reverse-i-search)` in place of PS2, and C-g brought back the row as it
   was. M-> brought back the row as it was typed.
4. bash put `if true` in its own history when it read that line. So C-p in
   the row showed `if true` before the lines that came before it, M-. took
   `true` from it, and C-r found it.
5. Completion saw the row only. After `echo "x` and Enter, `al` completed to
   `alp` as a word with no quote. After `echo al\` and Enter, `p` completed
   to `pine.txt`. A list of completions went below the row, and the row was
   written again after it with PS2. A command of `bind -x` saw only the row
   in READLINE_LINE and READLINE_POINT.
6. In vi mode, the row started in insert mode. In command mode at the
   start of the row, h, b, B and Backspace rang the bell. When overwrite
   mode was on at Enter, a character typed in the row went in before the
   text.
7. Ctrl-D on an empty row gave bash the end of the input. bash wrote its
   syntax error and exited. readline wrote nothing for it on a dumb terminal.
   With horizontal-scroll-mode it turned bracketed paste off and wrote a
   newline.
8. On the first line too, revert-line rang the bell when it had nothing to
   take back, and b and B rang the bell at the start of the line in vi
   command mode. vi-backward-word and vi-backward-bigword, bound to keys of
   their own, rang none.

What rline does:

1. In one row, when Enter puts in a newline because the line goes on, the
   readline line starts again with the text after the newline, as readline
   starts the next line. The cursor and the mark go to its start, the undo
   list is empty, the history walk starts again at the new line, overwrite
   mode is off, and vi mode is in insert mode. The kill ring and everything
   else stay. The text before the newline stays in the editor only, and no
   key reaches it. So each key does at the start of the row what it does at
   the start of a line, and rline writes the bytes of bash for points 1, 2,
   3, 5 and 6, and for point 7 on a dumb terminal.
2. The completer gets the row as its line, as bash's completion gets it.
   isocline's menu and a hint ask about the row too, and a completion that
   would take away text before the row is dropped. A Command sees the row in
   `Line.Text` and `Line.Cursor`, as `bind -x` sees READLINE_LINE.
3. Ctrl-D on an empty row ends the input: `ReadLine` returns io.EOF, as on
   an empty line. With horizontal-scroll-mode rline does there what it does
   at the end of the input on the first line.
4. `ReadLine` returns every row as one text, and the history keeps them as
   one entry, as D139 says. The function of `WithContinue`, the highlighter
   and the prompt of each row still see the whole line.
5. The history of rline holds only finished lines. So C-p in the row finds
   the newest finished line, and M-. takes its last word. bash finds the
   line before the newline first, as point 4 says. D113 does not settle
   whether rline puts in its history what bash, the shell, puts in its own
   while it reads a line that goes on. The twenty-second open question asks
   the maintainer, and backlog item 159 waits on the answer.
6. For point 8, revert-line rings the bell when it has nothing to take
   back, and b and B ring the bell at the start of the line in vi command
   mode, on every line and in every mode. Before, rline rang none.
7. A terminal that draws rows is unchanged. Its rows are one line for the
   keys, as point 8 of D46 says.
8. The row no longer shows the whole line from its start with ^J for each
   newline, as point 4 of what rline does in D139 had it until the maintainer
   decided. No case reaches that any more. The readline line holds only the
   row, and what rline changes in the editor itself, brace insertion, a hint
   and a completion from isocline's menu, is at the cursor or after it, in the
   row.

This amends point 8 of D46 in one row, and point 4 of what rline does in
D139.

`breakRow` in `dumb.go`, `Restart` in `internal/readline/line.go`, and
`showLine`, `handLine`, `rowInput` and `generateInRow` in `bind.go` carry
the comments. `TestKeysStopAtTheNewlineAsBash` holds the bytes and the
screens of bash for points 1 to 6 in both ways of drawing.
`TestTheRowIsTheLineAfterANewline` holds what the completer and a Command
see, the history keys, undo and Ctrl-D, and that a terminal that draws rows
does as before. `TestACompletionStopsAtTheNewline` holds isocline's menu and
a hint, and `TestRestartStartsTheNextLine` what `Restart` keeps and starts
again. `tools/mutate.sh` broke `breakRow`, `Restart`, `showLine`,
`rowInput`, `generateInRow`, each place that asks the completer, the region,
the prompt of a search, Ctrl-D, Ctrl-C, the list typed ahead, revert-line
and vi-prev-word in 26 ways on 2026-12-03, and a test failed each time.

### D144. config.Styles.SpecLanguage gives the spec of a capture in a language, from transit/styles v0.8.0. Decided.

The usql session asked on 2026-12-03, for its work item W90, for a lookup
in `config.Styles` that knows the language of a capture (backlog item 153).
transit/styles v0.8.0 added `Style.LookupLanguage(capture, language)`. A
style can then give one language its own colors. onedark has entries such
as `keyword.postgres`, and `Spec` calls `Lookup`, which never tries them.
The maintainer decided on 2026-12-03, in their words: "Accept as proposed".

1. `Styles.SpecLanguage(capture, language string) string` returns the spec
   of the style of rline that draws the capture in the language, or "" for
   one that has no color.
2. The entry of `editor.styles` wins, as `Spec` finds it: the entry for the
   whole capture name, and then the entry for its longest prefix by dots.
   The language plays no part in it. So a name such as `keyword.postgres` in
   `editor.styles` colors only the capture of that name, as with `Spec`.
3. Else the style gives the entry, from `LookupLanguage`, and it is written
   as `Spec` writes the entry of `Lookup`. `LookupLanguage` tries the
   capture name and each shorter form of it with the language first, and
   then without it: for `keyword.operator` in `postgres`, it tries
   `keyword.operator.postgres`, `keyword.postgres`, `keyword.operator` and
   `keyword`. With no language, it is `Lookup`, so `SpecLanguage` with no
   language is `Spec`.
4. `config/go.mod` requires `github.com/xo/transit/styles` v0.8.0, where it
   required v0.7.11. `go mod tidy` changed nothing else.

`Spec`, `SpecLanguage` and `override` in `config/style.go` carry the
comments. `TestSpecLanguageFindsTheEntryOfALanguage` holds each point with
the bundled onedark of v0.8.0. `tools/mutate.sh` broke `SpecLanguage` and
`override` in five ways on 2026-12-03, and the test failed each time.

### D145. config.HistoryOptions always gives the options of history.size, history.file_size and history.ignore. Decided. Amends D101 and D141, amended by D159.

Point 3 of D101 says that an empty `history.size` or `history.file_size`
leaves the default, and `HistoryOptions` gave no option for it, nor for an
empty `history.ignore`. `New` then kept its default. Through `Session.Set`
(D141), an empty value kept the value in place, and did not go back to the
default. usql's `\config` can empty such a key while usql runs (backlog
item 158). The maintainer decided on 2026-12-03, in their words: "Always give
the three options".

1. `HistoryOptions` always gives `rline.WithHistoryLimit`,
   `rline.WithHistoryFileLimit` and `rline.WithHistoryFilter`.
2. An empty `history.size` gives `WithHistoryLimit(rline.DefaultHistoryEntries)`.
   An empty `history.file_size` gives
   `WithHistoryFileLimit(rline.NoHistoryLimit)`. An empty `history.ignore`
   gives `WithHistoryFilter(nil)`, which is no filter. These are the
   defaults of `New` in rline v0.16.0, which exports both constants. So
   `New` does with an empty value what it did with no option, and `Set`
   goes back to the default.
3. A value that is not a number gives a warning, as point 7 of D101 says,
   and the default, as an empty value does.
4. The three options win over the same options that come before them, as
   `WithHistoryDuplicates` and `WithHistoryControl` already do, which
   `HistoryOptions` always gives. A program that gives its own
   `WithHistoryLimit` before the options of the module now gets the
   default of rline for an empty `history.size`, where it kept its own
   before. A program that turns the history off with `WithHistory(false)`
   before them turns it on again, because `WithHistoryLimit` sets the
   limit. [USQL.md](USQL.md) tells usql to put the options of the module
   after its own. A program that wants a value of its own for one of the
   three gives its option after those of the module, because the last
   option wins.
5. The module still requires the released rline v0.16.0, with no replace
   directive. It uses nothing that is only in the rline beside it.

`HistoryOptions` in `config/history.go` carries the comment.
`TestAnEmptyValueGivesTheDefault` holds points 1 to 3, over options that
come before the options of the module, as `Set` gets them after `New`.
`TestHistorySizeIsACount`, `TestHistoryFileSizeIsACount` and
`TestHistoryIgnoreMatchesAsBash` hold the values that are not empty.
`tools/mutate.sh` broke `HistoryOptions` in six ways on 2026-12-03, and a
test failed each time.

### D146. With WithContinue, the function of the program decides whether a line continuation character goes on, and WithMultilineEOL sets the character. Decided. Amends D139.

hail found on 2026-12-03 that accept-line took a line continuation
character off the end of the line, and put a newline in its place, before it
asked the function of `WithContinue` (backlog item 165). The character is
`DefaultMultilineEOL`, a backslash, as in isocline. No option turned the
rule off, and the rule did not see whether the backslash was escaped. hail
ran a pseudo-terminal with PS1='/@' and PS2='> ', on TERM=dumb and on
TERM=xterm. For `echo a\`, Enter, `b` and Enter, bash 5.3.20 ran one
command, `echo ab`, and hail on rline ran `echo a` and then `b`. For
`x=a\\` and Enter, bash ran `x='a\'`. rline took off one backslash and
showed PS2. bash-completion's test_umount.py test_linux_fstab_unescape
failed on the second. The maintainer decided on 2026-12-03, in their words:
"Both".

1. When the program gives `WithContinue`, accept-line does not apply the
   rule. The text keeps the character, the function sees it, and a newline
   goes in only when the function says that the line goes on. With a
   function that says that a line goes on when it ends with a backslash
   that nothing escapes, `echo a\`, Enter, `b` and Enter return
   "echo a\\\nb". The function gets `x=a\\` whole, and can say that the
   line is finished.
2. The new option `WithMultilineEOL(multilineEOL rune)` sets the character
   of the rule, for a program with no continue function. Zero turns the
   rule off. The default stays `DefaultMultilineEOL`. The character can be
   any rune, and the editor looks for its bytes just before the cursor. The
   name and the parameter follow D26 and D27, because the field is
   `MultilineEOL` of the editing options.
3. `Session.Set` refuses `WithMultilineEOL`, as it refuses `WithContinue`.
   Point 3 of D141 says that a later decision adds an option to Set when a
   program asks for it, and no program asked.
4. bash 5.3.20 was run as `bash --norc --noprofile -i` under a
   pseudo-terminal on Linux amd64 on 2026-12-03, as for D139, with PS1='$ '
   and PS2='> '. For `echo a\` and Enter, it wrote `echo a\` and then
   `\r\n> ` on a dumb terminal. With horizontal-scroll-mode it wrote the
   bytes of point 1 of what bash did in D139. The backslash stays on the
   screen. For `x=a\\` and Enter, it wrote the text and a newline. With a
   function that says that `echo a\` goes on, rline now writes the same
   bytes in one row.
5. Point 6 of what rline does in D139 said that rline puts the newline in
   place of a line continuation character, so that the `\` goes from the
   screen. That now holds only without `WithContinue`. Both ways still call
   `breakRow` in one row, so the row after the newline starts as D139 and
   D143 say.
6. The bash example reads a backslash at the end of a line itself, and now
   prints the line back with the backslash, exactly as it was typed. The
   sql example and the transit example give `WithContinue` too, and their
   functions now see the backslash. The isocline example gives no continue
   function, and keeps the rule.

This amends point 6 of what rline does in D139.

`command` in `bind.go`, and `AtMultilineEOL` and `MultilineEOL` in
`internal/editor/editor.go`, carry the comments.
`TestTheLineContinuationRule` holds points 1 and 2.
`TestDumbTerminalContinuesLinesAsBash` and `TestOneRowContinuesLinesAsBash`
hold the bytes of bash for point 4. `TestARowAfterANewlineThatEnterPutIn`
holds the rule without `WithContinue` in one row, and
`TestSetTakesTheOptionsOfD141` holds point 3. `TestMultilineEOLOfMoreThanOneByte` holds a character of two bytes in the
editor. `tools/mutate.sh` broke `command`, `AtMultilineEOL`,
`MultilineEOL`, `WithMultilineEOL` and `shIncomplete` in seven ways on
2026-12-03, and a test failed each time. An eighth break let
`AtMultilineEOL` look for a zero character, and no test failed, because the
buffer of the line never holds a zero byte.

### D147. In one row, rline draws the keys that came at once before each key that does not type a character, as bash does. Decided. Amends D119 and D125, amended by D164.

hail found on 2026-12-03 that rline did not draw the keys that came in the
same read as a later key on a dumb terminal (backlog item 164). hail ran a
pseudo-terminal with TERM=dumb, PS1='/@' and the inputrc file of
bash-completion's tests, and sent `f "a\b/` and Tab in one write. The one
completion was `ab/e`. bash 5.3.20 wrote `f "a\b/`, then three backspaces,
then `b/e" `. hail on rline v0.17.0 wrote `f "ab/e" `. With the Tab in a
second write, both wrote the same bytes. bash-completion's
test_unit_compgen_filedir.py test_25 sends one write, and failed in hail.
The maintainer decided on 2026-12-03, in their words: "One-row mode: draw
before non-insert keys".

bash 5.3.20 was run as `bash --norc --noprofile -i` under a pseudo-terminal
on Linux amd64 on 2026-12-03, with LANG=C.UTF-8 and PS1='$ ', on a terminal
20 columns wide. TERM was dumb with INPUTRC=/dev/null, or xterm with an
inputrc file that held `set horizontal-scroll-mode on`. The keys of each
case were sent in one write. None of it was read from readline's C (D47).

What bash did:

1. While keys wait, bash draws the row after each command. A run of typed
   characters goes on the screen at once. `abc` and C-b wrote `abc` and
   then a backspace. `abc`, C-a and `x` wrote `abc`, three backspaces, and
   then the row with `x` in front. `cat f/p` and Tab wrote `cat f/p` and
   then `ine.txt `. The same held for kill-line, unix-line-discard,
   unix-word-rubout, Backspace, delete-char, transpose-chars, undo, yank,
   previous-history, clear-screen, backward-word, a list of completions,
   and the keys of vi command mode.
2. A paste of text without bracketed paste is one run of typed characters,
   and bash drew it once. 36 letters and digits wrote the row as it ends.
3. A search draws its prompt after each key, and a numeric argument draws
   its prompt after each digit, as D125 says.
4. Before Enter, bash drew the row, and then wrote the newline.
5. When Ctrl-C came in the same write as the keys before it, bash wrote
   only `^C` and the newline. The tty sends the signal at once, and throws
   away what came before it in the input, so bash read none of it.
6. A move to the left edge of the row is a carriage return, also from the
   column after the edge. With an empty PS1, `ab`, C-b and C-b wrote a
   backspace and then a carriage return. From the third column to the
   first, M-b wrote two backspaces, as point 5 of D119 says.
7. bash also draws a numeric argument in two steps more than rline, when
   each key comes alone. M-3 wrote `(arg: 1)` and then `(arg: 3)`. When
   the argument ends, bash draws the row with its prompt before the command
   runs.

What rline does:

1. In one row, on a dumb terminal or with horizontal-scroll-mode, rline
   draws the line before it runs a key, when keys that came at once left
   the line undrawn. It does not draw when the last command typed a
   character and the key types a character too. The new method `Inserts`
   of the readline line says whether a key runs self-insert: no key of a
   sequence waits, no command, search, prompt or argument reads the key,
   vi's replace mode is off, and the keymap binds the key to self-insert.
   So rline writes the bytes of bash for points 1 to 4 and 6.
2. While a Ctrl-C waits among the bytes that came, rline draws nothing, as
   bash draws nothing for point 5 (D122). The decoder takes all the bytes
   that came already, keeps them to be read in order, and looks for Ctrl-C.
3. A move to the left edge of the row is a carriage return, as point 6
   says. This amends point 5 of D119, which made it a backspace from the
   column after the edge.
4. The draws of point 7 are not part of this decision. rline writes
   `(arg: 3)` at once, and draws the row with its prompt with the command.
   The screen ends the same. Backlog item 170 holds it.
5. A terminal that draws rows keeps D125. rline draws there once, when no
   key waits.
6. Before a list of completions in one row, rline drew the row as it stood
   before the key, when keys came faster than the line was drawn (point 10
   of D119). The row is now drawn before the key, so that step went.
7. A pause in the keys of a test now holds until the reader waits for more,
   as a tty gives nothing of the next write until then. A look at what
   waits finds nothing as often as it looks.

The highlighter runs in each draw, and that was the reason of D67 and D125.
In one row, a draw for each command that is typed ahead is what bash does,
and a paste of text is still one draw.

This amends D125 in one row, and point 5 of D119.

`drawsBefore` in `prompt.go`, `interruptWaits` in `decoder.go`, `Inserts`
in `internal/readline/dispatch.go` and `dumbMove` in `dumb.go` carry the
comments. `TestOneRowDrawsBeforeAKeyThatDoesNotInsert` holds the bytes of
bash for points 1 to 3 in both ways of drawing, and
`TestOneRowDrawsBeforeTheKeyThatEndsTheLine` points 4 and 5 and the case
that hail found. The steps of `TestOneRowContinuesLinesAsBash` and
`TestKeysStopAtTheNewlineAsBash` that bash drew after each key now compare
the bytes, and hold point 6. `TestInsertsTellsASelfInsert` holds
`Inserts`. A case of `TestAPasteIsDrawnOnceItIsAllRead` holds point 5. `tools/mutate.sh`
broke `drawsBefore`, `interruptWaits`, `Inserts`, `dumbMove` and the pause
of the test reader in 22 ways on 2026-12-03, and a test failed each time.
`Inserts` looked for a macro too, and that check went, because a key bound
to a macro has no command name.

### D148. rline keeps only finished lines in its history, where bash also keeps the rows of a line that goes on. Decided.

The twenty-second open question asked whether rline puts in its history
the rows of a line that goes on, while the line is read, as bash does
(backlog item 159). bash puts each line that it reads in its history at
once, also a line that is not finished. So in the row after PS2,
previous-history finds the line before the newline first, M-. takes its
last word, and C-r finds it (point 4 of what bash did in D143). The maintainer
decided on 2026-12-03, in their words: "Keep only finished lines".

1. rline puts a line in its history when `ReadLine` returns it, and the
   history keeps every row of the line as one entry, as D139 says. In the
   row after a newline, previous-history finds the newest finished line,
   M-. takes the last word of it, and C-r finds only finished lines.
2. This departs from bash, not from readline. readline's manual leaves it
   to the program that calls readline to put a line in the history, with
   add_history. bash does it for each line that it reads, and joins the
   lines of an entry by the grammar of the shell. [PORT.md](PORT.md) lists
   the departure with what bash does.
3. No code changes. `TestTheRowIsTheLineAfterANewline` holds point 1: its
   case for the history held previous-history, and its cases for M-. and
   for a search are new.

### D149. ansi.SpecSGR gives the escape sequences that rline writes for a style spec, and the words of a spec are read in package ansi. Decided. Amended by D150 and D167.

The usql session wrote on 2026-12-03 that usql writes the colors of `\p`
itself, and parses for that the words of the specs that the config module
writes: bold, italic, underline, color=, bgcolor=, ansi-color= and
ansi-bgcolor= (backlog item 163). rline parsed the same words for its own
styles. usql said that it was not a request. The maintainer decided on
2026-12-03, in their words: "Yes, in package ansi".

1. `ansi.SpecSGR(spec string, p Palette) string` returns the escape
   sequences that rline writes for the style spec on a terminal with
   palette p, after the attributes of the terminal are reset to the
   default. A program gives it the palette of `Session.Palette` (D140).
   The name follows `ParseSGR` and the spec words of `DefineStyle`.
2. The words of a spec, and the properties, styles and colors that they
   name, are read in package ansi now, and rline's markup and
   `DefineStyle` use the same code, so that the two cannot read a spec in
   different ways. `ScanSpec` reads the words, `SpecWord.Property` applies
   bold, italic, underline, reverse, color, bgcolor, ansi-color,
   ansi-bgcolor, ansi-sgr and a hex color, and `SpecWord.Style` applies the
   styles b, r, u, i, em and url and the names of colors, with "on" for the
   background. rline keeps the width of a tag and the styles that
   `DefineStyle` names, which ansi does not know. D23 holds: ansi needs
   nothing from rline.
3. `ansi.SGR(from, to Attr, p Palette) string` gives the escape sequences
   that change what a terminal shows from one Attr to another. rline's term
   writes its attributes with it, and `SpecSGR` uses it, so both write the
   same bytes. The order is the color, the background, bold, underline,
   reverse and italic, each in a sequence of its own, as rline wrote them.
   On eight colors a color can turn bold on or off, and the switch after
   it is compared with what the color left, as rline did.
4. `SpecSGR` gives an empty string for `PaletteMono`. rline writes no
   attributes when its color is off, and `Session.Palette` gives
   `PaletteMono` then. When TERM or COLORTERM says that the terminal has
   no color, color stays on, `Session.Palette` gives `PaletteMono` too, and
   rline writes bold, italic, underline and reverse there. `SpecSGR` gives
   nothing for them. Backlog item 171 holds this.
5. A style that `DefineStyle` names is not known to `SpecSGR`, and is
   skipped as a word that names nothing.

`SpecSGR`, `SGR`, `ScanSpec` and the methods of `SpecWord` in
`ansi/spec.go`, `updateWithStyles` and `parseTagValues` in `bbcode.go`, and
`setAttr` in `term.go` carry the comments. `TestSpecSGRWritesTheStyle`
holds the bytes of the SGR codes of ECMA-48 for points 1, 3 and 4, and
`TestScanSpecReadsTheWords` the words. `TestSpecSGRIsWhatTheTermWrites`
holds that `SpecSGR` gives what rline's term writes for a style that
`DefineStyle` names with the same spec, on each palette. The corpora of
the C in `testdata/term.txt` and `testdata/bbcode.txt` still match.
`TestAnApproximateColorGoesOutOnce` and `TestAWordThatNamesNothingIsSkipped`
hold what `setAttr` and `parseTagValues` keep. `tools/mutate.sh` broke
`ScanSpec`, `Property`, `Style`, `SGR`, `SpecSGR`, `setAttr`,
`updateWithStyles` and `parseTagValues` in 23 ways on 2026-12-03, and a
test failed each time.

### D150. On PaletteMono, ansi.SpecSGR writes bold, italic, underline and reverse, and no color. Decided. Amends D140 and D149.

Point 4 of D149 made `ansi.SpecSGR` give an empty string for
`PaletteMono`, because rline writes no attributes when its color is off,
and `Session.Palette` gives `PaletteMono` then. But when TERM or COLORTERM
says that the terminal has no color, such as xterm-mono or
COLORTERM=nocolor, color stays on. `detectPalette` in `term.go` finds
`PaletteMono` there, and rline writes bold, italic, underline and reverse,
and no color. `Session.Palette` gives `PaletteMono` in both cases, so a
program got nothing from `SpecSGR` where rline writes attributes (backlog
item 171). The maintainer decided on 2026-12-03, in their words: "SpecSGR
writes attributes on Mono".

1. On `PaletteMono`, `SpecSGR` and `SGR` write bold, italic, underline and
   reverse, and drop the colors. These are the bytes that rline's term
   writes on a terminal that says that it has no color while color stays
   on. `SpecSGR` no longer treats `PaletteMono` on its own: `Format` gives
   no color for it, as before, and the switches go out as on every other
   palette.
2. `Session.Palette` stays `PaletteMono` in both cases: when rline's color
   is off, and on a terminal that says that it has no color. A program that
   wants no escape sequences at all when color is off checks for that
   itself, as from `WithColor(false)` or `NO_COLOR`. This adds to point 2
   of D140, which named only the cases where color is off.
3. The doc comments of `SpecSGR`, `SGR` and `Session.Palette` say this, and
   [USQL.md](USQL.md) tells usql.

This amends point 4 of D149 and point 2 of D140, and answers backlog item
171.

`SpecSGR` and `SGR` in `ansi/spec.go`, and `Palette` in `rline.go`, carry
the comments. `TestSpecSGRWritesTheStyle` holds the bytes of point 1 from
the SGR codes, and `TestSpecSGRIsWhatTheTermWrites` holds that they are
what rline's term writes with its color on and `PaletteMono`.
`tools/mutate.sh` broke `SpecSGR` and `SGR` for `PaletteMono` in five
ways on 2026-12-03, and a test failed each time.

### D151. The module github.com/xo/rline/test drives rline in ghostty-web, in headless Chrome with chromedp. Decided. Amends D7, amended by D152, D153 and D154.

Backlog item 74 asked for a test of rline in a terminal that runs in a web
page. The VS Code terminal is in the matrix of D60, `uitest` cannot open it,
and its terminal is xterm.js. hail also draws rline in xterm.js (D79). The
maintainer decided on 2026-12-03, in their words: "let's use
github.com/chromedp/chromedp in the `test` package, with its own go.mod and
ghostty web bindings for testing the terminal. it's a drop in replacement
for xterm.js".

1. The folder `test/` holds the module `github.com/xo/rline/test`, with a
   `go.mod` of its own, as `config/` has one (D101). Its `go.mod` requires
   rline and replaces it with `../`, so that it tests the code beside it.
   Nothing imports the module, and it has no release.
2. The module requires `github.com/chromedp/chromedp` v0.24.3, which drives
   Chrome over the DevTools protocol, and with it `cdproto` and
   `go-json-experiment/json`. These are dependencies of the tests in
   `test/` only. The module of rline takes none of them, and its own
   dependencies stay those of D7, D39 and D55.
3. The terminal in the page is the npm package `ghostty-web` 0.4.0. It is
   pinned in `test/package.json` and `test/package-lock.json`, and
   `npm ci` in `test/` installs it. Git ignores `test/node_modules`. The
   package has no dependencies of its own, and it carries its WebAssembly
   in its JavaScript.
4. ghostty-web stands in for xterm.js because it has the API of xterm.js:
   `open`, `write`, `onData`, `resize` and `buffer.active`. Its parser is
   the one of Ghostty, a terminal in the matrix of D60, built to
   WebAssembly. Unlike `@xterm/headless`, it encodes a key from the key
   event of the browser, as xterm.js does, so a test types real keys. It
   is not xterm.js: the tests do not show what the parser of xterm.js
   draws.
5. The Go test serves the page and ghostty-web on 127.0.0.1, with
   `httptest`. Each test opens a tab of headless Chrome, and runs a Session
   with `WithTerminal` (D79) on a Terminal of the test, with no
   pseudo-terminal. What the terminal sends from its keyboard goes through
   `onData` to the binding `rlineSend`, which the test adds with
   `Runtime.addBinding`. What rline writes goes to `term.write` with
   `Runtime.evaluate`. The keys go in as key events of Chrome, which
   ghostty-web encodes, and the test reads the rows of the screen and the
   cursor from `term.buffer.active` after each step.
6. The Terminal of the test turns each newline into a carriage return and
   a newline, as a terminal of Unix does with its output, and as the
   Terminal of hail does. rline writes a bare newline where a row ends.
   Backlog item 173 asks whether the doc of `Terminal` says so.
7. A test that finds no Chrome skips, and says that nothing checked what
   rline draws in ghostty-web. `RLINE_CHROME` names a Chrome that is not
   on the path. A test that finds no `node_modules` fails, and says to run
   `npm ci`.
8. CI does not run the module, because it needs Chrome and npm. Backlog
   item 174 asks the maintainer whether it should. `tools/lint.sh` and
   `tools/lint.ps1` lint it, as they lint `config/`. `tools/mutate.sh`
   runs its tests against a broken rline with `MUTATE_MODULE=test`.

`test/doc.go` and `test/page_test.go` carry the comments. The six tests in
`test/ghostty_test.go` hold a line typed and Enter, a line that wraps at
the width, Left, Home and End, Ctrl-R, completion with Tab, and a resize.
Each expected screen comes from bash or from a decision, and not from a run.
`tools/mutate.sh` broke rline in 20 ways on 2026-12-03, and a test failed
each time.

ghostty-web 0.4.0 moves a cursor that is after the end of the text to
column 16 of the first row of the text when a resize reflows it. rline then
draws the line one row too high. The resize test puts the cursor on a
letter, and backlog item 172 holds the rest. The bell does not reach a
Terminal of `WithTerminal`, so no test sees it, and backlog item 175 holds
that.

### D152. rline writes a carriage return in front of each newline to a Terminal. Decided. Amends D151.

Backlog item 173 came from D151. rline wrote a bare newline to the
Terminal of `WithTerminal` (D79) where a row ends. A terminal of Unix
writes a carriage return in front of each newline of the output, with its
flag ONLCR, so the cursor goes to the start of the next row. xterm.js and
ghostty-web move down at a bare newline and keep the column, unless
`convertEol` is on, and it is off by default. So hail and the Terminal of
the test module each turned each newline into a carriage return and a
newline. The maintainer decided on 2026-12-04, in their words: "rline writes
CR LF".

1. With `WithTerminal`, rline writes `\r\n` where it writes `\n` to a
   real terminal. `crlfWriter` in `host.go` does it, and a Terminal needs
   no conversion of its own.
2. It holds for every byte that rline writes to the Terminal: the draw of
   the line, the newline of Enter, what the program writes through the
   Session, and the writer of `Line.Release`.
3. When `WithStderr` is given the Terminal itself, the errors of
   `Session.Stderr` get the carriage return too. Another writer of
   `WithStderr` gets the bytes as the program wrote them.
4. The session log records the bytes before the carriage returns, as it
   records them on a real terminal.
5. A `\r\n` that the program writes goes out as `\r\r\n`, as ONLCR
   makes it on a tty. The screen shows the same.
6. What rline writes to a real terminal, a file or a pipe does not change.
   On a tty, the tty itself does ONLCR.
7. The Terminal of the test module writes the bytes as it gets them, so
   its tests show that rline writes the carriage returns. Item 6 of D151 no
   longer holds.

`TestWithTerminalWritesACarriageReturnBeforeEachNewline` in `host_test.go`
holds it. A program that turns each newline into a carriage return and a
newline itself, as hail does, can keep that: the screen shows `\r\r\n` as
it shows `\r\n`. It still needs the conversion for its own output that
does not go through rline.

### D153. The bell goes to the writer of WithStderr. Decided. Amends D151.

Backlog item 175 came from D151. `term.bell` wrote the audible bell to
`os.Stderr`, which `newTerm` set, and no option changed it. On a tty that
is the terminal, as readline writes the bell to standard error. In a web
page it is the console of the program, so the xterm.js of hail never rang,
although hail gives `WithStderr` its Terminal. The maintainer decided on
2026-12-04, in their words: "To WithStderr".

1. The audible bell goes to the writer of `WithStderr`, and to `os.Stderr`
   when the program gives no `WithStderr`. `New` gives the term the same
   writer as `Session.Stderr`.
2. `term.bell` is the one place in rline that writes the bell. No other
   code of the module writes to `os.Stderr`, except as the default of
   `WithStderr`.
3. The visible bell of `bell-style visible` still goes to the terminal, as
   the flash sequence of terminfo. A Terminal has no terminfo entry (D79),
   so its bell is always the audible one.
4. A program that gives `WithStderr` its Terminal, as hail does, gets the
   bell in the Terminal. With a Terminal, the bell does not go to
   `os.Stderr` unless the program asks for it.
5. The bell does not wait for the draw that rline holds in its buffer, as
   before, because the C wrote it that way so that it rings at once.

`TestTheBellGoesToWithStderr` in `host_test.go` holds it, and
`TestTabCompletesAWordAndListsTheChoices` in `test/` gives `WithStderr` the
page and counts the bells that ghostty-web rings, against bash 5.3. The
last paragraph of D151 said that no test sees the bell. That no longer
holds.

### D154. CI runs the test module on linux-amd64, and a missing Chrome fails it there. Decided. Amends D151.

Backlog item 174 came from D151, which left the module `test/` out of CI,
because it needs Chrome and npm. The maintainer decided on 2026-12-04, in
their words: "Linux only, fail".

1. The job linux-amd64 of `.github/workflows/test.yml` runs `npm ci`,
   `go vet ./...` and `go test ./...` in `test/`. The other jobs do not
   run the module.
2. The step sets `RLINE_REQUIRE_CHROME=1`. When the variable is 1, the
   tests fail when they find no Chrome, and do not skip. Without it, a
   test that finds no Chrome skips, as item 7 of D151 says.
3. The runner `ubuntu-latest` has Google Chrome and Node.js installed, so
   the step uses no action of its own.
4. Item 8 of D151 no longer holds for CI. `tools/lint.sh` and
   `tools/lint.ps1` still lint the module.

### D155. A Terminal says whether it reflows, and one that does not gets the line drawn where it was, as bash draws it. Decided. Amends D79.

Backlog item 172 came from D151. Its measurements on 2026-12-04 showed
that xterm.js 6.0.0 does not reflow the row of the cursor when its width
changes. It cuts the row at the new width, and the cursor stays on its row,
at the last column or before it. rline counted the rows as a terminal that
reflows them shows them, so in xterm.js it went up one row too many and
drew over the row above the line. bash 5.3 was right there. hail and the
VS Code terminal draw in xterm.js. The maintainer decided on 2026-12-04, in
their words: "Host says if it reflows".

1. A Terminal of `WithTerminal` (D79) can have a fourth method that rline
   uses when it is there: `Reflows() bool`. It reports whether the
   terminal moves the text of the row of the cursor onto other rows when
   its width changes. rline asks it once, in `New`.
2. When `Reflows` returns false, rline finds the line after a change of
   width where the last draw left it. The rows and the row of the cursor
   are those of the old width. rline goes up to the first row of the line,
   draws the prompt and the line from there at the new width, and clears
   each row of the last draw that the new draw does not use.
3. That is what bash 5.3.20 does. Under a pseudo-terminal on 2026-12-04,
   bash moved down to the last row of the line as it drew it at the old
   width, cleared that row and each row above it up to the first row of
   the line, and drew the prompt and the line from there. It did so for a
   narrower and for a wider terminal, with the cursor on the first, a
   middle or the last row of the line.
4. A real terminal, and a Terminal without the method or whose method
   returns true, keep what rline did before: each row of the old draw
   spills over the rows of the new width on its own, as Ghostty shows it
   (D91 and backlog items 84, 89 and 122).
5. A change of the rows alone draws nothing, as before. bash draws the
   line again for it too, but nothing moves in a terminal that does not
   reflow.
6. The question before a list (D136) and the one row of a dumb terminal
   or of horizontal-scroll-mode (D119 and D126) already draw as bash does,
   and do not ask `Reflows`.

A program that draws rline in xterm.js gives its Terminal the method, and
returns false from it. ghostty-web reflows as Ghostty does, and has no
setting that stops it. So the page of the module `test/` acts as xterm.js
when its address has `reflow=0`: it reads the screen before the resize,
and writes each row again after it, cut at the new width, with the cursor
on its row. No npm package was added.

`TestAResizeFindsTheLineWhereTheTerminalLeftIt` in `host_test.go` holds
both paths, with a Terminal whose method returns false, one whose method
returns true, and one with no method. `TestAResizeWithoutReflowDrawsTheLineWhereItWas`
in `test/` holds the screen of the measurement of item 172, with the cursor
after the end of the text and on a letter. `tools/mutate.sh` broke each
path, and a test failed each time.

ghostty-web 0.4.0 still puts a cursor that is after the end of the text in
the wrong place when a resize reflows its row. The maintainer chose to file no
report, and backlog item 176 records it.

### D156. rline measures each grapheme cluster with go-runewidth, as tblfmt does. Decided.

Backlog item 73 and the eleventh open question ask how rline measures the
three kinds of code point on which go-runewidth and isocline's table
disagree. The maintainer asked on 2026-10-30 for a larger strategy before
rline changes. This decision gives the facts, three options and one
recommendation. The maintainer chose the recommendation on 2026-12-04, in
their words "B + Terminal method": B, with the method on Terminal from C. The
probe of C waits for a decision of its own.

rline gives each code point the width that `runewidth.RuneWidth` gives it,
and adds the widths. C-b and C-f step over one code point. bash and the
terminals measure some sequences of code points as one character. So rline
puts the cursor 4 columns after a Hangul syllable made of conjoining jamo,
where every terminal draws 2. It puts the cursor 8 columns after the flag of
England, where every terminal also draws 2. One C-b puts the cursor between
e and a combining U+0301, where bash steps over both.

The facts were measured on 2026-12-04. "Widths measured on 2026-12-04" in
[PORT.md](PORT.md) holds the tables and says how they were made.

1. go-runewidth v0.0.31 and isocline's table disagree on 3870 code points.
   2048 are the UTF-16 surrogate halves, 1089 are wide characters newer than
   the C table, and 326 are marks and format characters newer than it. 160
   are the Hangul medial vowels and final consonants, U+1160 to U+11FF, and
   96 are the tag characters. The other 151 are 64 controls, 83 points
   that the C table makes wide and most of which are not assigned, and four
   more. glibc 2.44 gives the jamo and the tags 0 columns, as isocline
   does.
2. bash 5.3.20, with readline 8.3 and glibc's `wcwidth`, puts the cursor 2
   columns after the jamo syllable and after the flag of England. Each byte
   of a surrogate half is 1 column. bash adds the code points of an emoji
   sequence: 6 columns for the family U+1F468 U+200D U+1F469 U+200D U+1F467,
   4 for U+1F44D U+1F3FD, and 1 for U+2764 U+FE0F. One C-b steps over a
   code point and the code points of width 0 after it.
3. foot 1.28.0, kitty 0.51.1, Ghostty 1.4.0, WezTerm, VTE 0.84.2 in
   gnome-terminal, tmux 3.8 and ghostty-web 0.4.0 draw the jamo syllable
   and the flag of England 2 columns wide. For the emoji sequences they
   split. All but VTE draw the family and U+1F44D U+1F3FD 2 columns wide.
   VTE draws them 6 and 4 columns wide, as bash counts them. U+2764 U+FE0F
   is 2 columns in foot, kitty, Ghostty, tmux and ghostty-web, and 1 in
   WezTerm and VTE. A surrogate half is 0, 1 or 3 columns, by terminal.
4. foot and Ghostty answer that mode 2027 is set, WezTerm that it is set
   for good, and VTE that it is reset for good. kitty and tmux do not know
   the mode, and measure by cluster anyway. So the answer to DECRQM does not
   tell how a terminal draws. ghostty-web has the mode on, and adds each
   code point when a program resets it.
5. xterm.js 6.0.0, read from its source, has no mode 2027. Its default table
   gives each emoji above U+FFFF 1 column. Its Unicode 11 addon adds the
   code points as glibc does, and its graphemes addon measures a cluster.
6. go-runewidth v0.0.31 is the version in `go.mod`. `StringWidth` splits
   text into grapheme clusters with `github.com/clipperhouse/uax29/v2`,
   which is already in rline's build. It gives the jamo syllable, the two
   flags, the family and U+1F44D U+1F3FD 2 columns each, and U+2764 U+FE0F
   1 column. Its options are `EastAsianWidth` and `StrictEmojiNeutral`.
   go-runewidth sets `EastAsianWidth` from the locale when it starts, so
   ja, ko and zh make an ambiguous character 2 columns wide. glibc does not
   do that. `StrictEmojiNeutral` is true by default.
7. Pull request 124 on go-runewidth moves its tables to Unicode
   18.0.0. It was merged on 2026-11-17 and is in no release yet. Pull
   request 123 is open. It counts an emoji presentation sequence, such as
   U+2764 U+FE0F, as 2 columns. Neither changes the width of a code point
   of the three kinds.
8. tblfmt measures each run of a value with `runewidth.StringWidth`
   (tblfmt D39). It adds 1 column to each emoji presentation sequence until
   go-runewidth does (tblfmt D41), and draws Unicode text as a terminal
   draws it (tblfmt D46). usql reads its lines with rline v0.18.0 and draws
   its tables with tblfmt v0.24.1, both on go-runewidth v0.0.31.
   [USQL.md](USQL.md) names no need about width.

In every option, a byte that is not UTF-8 is one character of one column,
as bash counts it. That settles the surrogate halves: rline never decodes
one, and the 3 bytes of a half are 3 columns. Backlog item 178 holds a
fault that rline has with those bytes today.

Option A follows glibc's `wcwidth`, as bash does.

- How: rline makes a table of its own from glibc, with a probe in
  `tools/`. Or it keeps go-runewidth, with an override for the 370 assigned
  code points where go-runewidth disagrees with glibc. A code point of
  width 0 joins the character in front of it, so one C-b steps over e and
  U+0301.
- The three kinds: a medial vowel, a final consonant and a tag take 0
  columns, so the syllable and the flag are 2 columns.
- What it breaks: the cursor is 4 columns off after the family and 2 after
  U+1F44D U+1F3FD in foot, kitty, Ghostty, WezTerm, tmux and ghostty-web.
  It is 1 column off after U+2764 U+FE0F in five of them. bash has the
  same fault there.
- usql and tblfmt: tblfmt does not change, and the line and the tables
  measure an emoji sequence in two ways. In most terminals the tables line
  up and the cursor is wrong. In VTE the cursor is right and the tables do
  not line up.
- Cost: a table to keep in step with glibc. `TestWidthDelta` compares with
  glibc. rline can drop go-runewidth, which changes D7.

Option B measures by grapheme cluster with go-runewidth, as tblfmt does.

- How: a grapheme cluster of Unicode UAX #29 is one character for the
  cursor, C-b, C-f, Backspace and the kill commands. Its width is what
  `runewidth.StringWidth` gives the cluster. rline imports
  `github.com/clipperhouse/uax29/v2` for the clusters. The module graph
  does not change, but D7 does. rline keeps the default of go-runewidth for
  `EastAsianWidth`, as tblfmt does.
- The three kinds: the syllable and the flag are one cluster each, of 2
  columns.
- What it breaks: it departs from bash for emoji sequences, which amends
  D113. The family is 2 columns where bash counts 6, and one C-b steps over
  it where bash takes three. In VTE and in xterm.js the cursor is 4 columns
  off after the family and 2 after U+1F44D U+1F3FD. U+2764 U+FE0F stays 1
  column until a release of go-runewidth has pull request 123, or until
  rline copies the workaround of tblfmt D41.
- usql and tblfmt: the line and the tables measure in the same way, with
  the same go-runewidth, because usql builds both with one version.
  tblfmt does not change.
- Cost: `NextOfs` and `PrevOfs` in `internal/text` step by code point. The
  change reaches the rows, the commands of `internal/readline` and
  completion.

Option C asks the terminal, and picks A or B.

- How: before the first prompt, rline writes the family and U+2764 U+FE0F
  at the first column, asks for the cursor position, and clears the row.
  The column says whether the terminal adds code points (A) or measures
  clusters (B), and how wide U+2764 U+FE0F is. DECRQM for mode 2027 is not
  enough, by fact 4. A Terminal of `WithTerminal` (D79) answers with a
  method, as `Reflows` does (D155), because a page knows which Unicode
  addon its xterm.js has. A terminal that does not answer in time gets B.
- The three kinds: as in A and B, which agree on them.
- What it breaks: nothing on the screen of the terminals that were
  measured. It is the first query that rline sends to a terminal, and bash
  sends none.
- usql and tblfmt: the tables line up with the line only when usql passes
  the choice of rline to tblfmt. tblfmt then needs an option that takes a
  width function.
- Cost: a round trip before the first prompt, and the full wait on a
  terminal that never answers. The reply comes in among the keys that the
  person typed, and `CSI r ; c R` is also F3 with a modifier. So rline asks
  with `CSI ? 6 n`, or reads the reply at a known time. The probe goes into
  every byte log of `uitest` and `internal/capture`, unless it is a switch
  that is off by default (D26).

The recommendation is B, with the method on Terminal from C. The probe of C
waits for a decision of its own, as a switch that is off by default.

1. The three kinds are no longer a choice. bash and every terminal that was
   measured draw the jamo syllable and the flag of England 2 columns wide.
   A and B both give that answer, and rline today does not. In every option
   a surrogate half is bytes that are not UTF-8.
2. The choice that is left is the emoji sequences. B agrees with five of
   the six native terminals and with ghostty-web. It also agrees with
   tblfmt, so the line and the tables of usql line up together. The maintainer
   chose that measure for tblfmt (tblfmt D39 and D46).
3. B adds no module to the build.
4. The method on Terminal sends no query. It fixes hail and the VS Code
   terminal, which draw in xterm.js. The probe fixes VTE. But it is the
   first query that rline sends, it waits on a terminal that never
   answers, and it changes every byte log.
5. A keeps to D113 and imports nothing new. But it leaves the cursor wrong
   after an emoji sequence in most of the terminals that were measured.

If the maintainer chooses B, the decision that builds it amends D7 for the
import of uax29, and D113 for the emoji sequences. If the maintainer chooses
A, it amends D7.

### D157. rline appends to the history file under a lock, as bash appends, and can hint from the history, as fish does. Decided.

Backlog item 11 asks for the rewrite of the history that D10 promised, and
item 56 asks for a hint from the history. This decision gives the facts,
three options for the file, a choice for Windows, the options for the hint,
and one recommendation. The maintainer chose every recommendation on
2026-12-04: option B for the file, the list of rline's own on Windows when the
mode is 0600, and the hint off by default, with fish's keys and WithHinter.

rline writes the whole history file from the list that it holds, after each
line. So the session that saves last writes its own list over the lines of
every other session on the file. Two usql at once keep the history of only
one of them. bash keeps the lines of both in the same case.

The facts were measured on 2026-12-04. "History measured on 2026-12-04" in
[PORT.md](PORT.md) holds the tables and says how they were made.

1. The file of rline holds one entry on each line, in the form of isocline:
   a newline, a tab, a backslash, `#` and every other byte that is not
   printable ASCII are escaped. A line that starts with `#` is skipped
   when the file is read. `New` reads the file, and `ReadLine` writes it
   after each line, to a
   temporary file that it renames over the old one (D21, D105). No lock is
   taken. A new file is 0600 (D21). The list holds `WithHistoryLimit`
   entries, 500 by default, and the file holds at most
   `WithHistoryFileLimit`, every entry of the list by default (D99).
   `Session.Set` changes these between two reads (D141).
2. Two Prompts on one file, each typing one line in turn, took away the
   line of the other at each save. Two processes that typed 300 lines each
   at the same time left a file of 300 lines, all from one process, in
   each of three runs. No file was torn, and no temporary file stayed.
3. bash 5.3.20 saves at exit. It appends the lines of the session when
   they all still fit in the list, also with histappend off, and writes the
   list over the file when they do not. histappend makes it append always.
   It then cuts the file to `HISTFILESIZE`, which is `HISTSIZE` by default.
   A cut and `history -w` write a new file and rename it. bash takes no
   lock. Two shells that ran `history -a` after each of 2000 commands lost
   no line with no file limit, and lost 2 or 3 lines in each of five runs
   with `HISTFILESIZE=1000`, where a cut raced an append.
4. With `HISTTIMEFORMAT` set, bash writes `#` and the time before each
   entry. An entry of several lines under lithist comes back from the file
   as one entry only when the times are there. psql appends the lines of
   the session at exit, after it cuts the file. PSReadLine saves after each
   command and shares the file between sessions. zsh locks the file.
5. usql keeps its file through the config module, and its README gives
   `history.file_size` the default "the size of the history", as
   `HISTFILESIZE` has. For `\prompt` and the rows of a copy, usql copies the
   history, reads the line, and puts the copy back with `ClearHistory`,
   `AddHistory` and `SaveHistory`. hail keeps its history as bash does,
   writes its own file, and copies its list into rline before each read
   (hail's `docs/DESIGN.md`), so the file of rline does not reach hail.
6. On Windows the mode sets only the read-only attribute, and who can read
   the file depends on the access control list of its folder. In
   golang.org/x/sys v0.47.0, `GetCurrentProcessToken().GetTokenUser()`
   gives the user, `SecurityDescriptorFromString` reads a list written in
   SDDL, and `SetNamedSecurityInfo` with
   `PROTECTED_DACL_SECURITY_INFORMATION` sets a list that the folder does
   not change. `LockFileEx` locks a file. `unix.Flock` is on every Unix
   system of `tools/systems.txt` except AIX, which has `FcntlFlock`. js,
   wasip1 and plan9 have no lock.

Option A writes the whole file under a lock, after a merge.

- How: each save takes the lock, reads the file again, adds the entries
  that the session added since its last save, cuts the result to the file
  limit, and renames a temporary file over the file. The format does not
  change.
- What it breaks: nothing in the API. A removal, such as
  `RemoveLastHistory`, needs a rule for which line of the file goes.
- Cost: each line reads and writes the whole file. A lock file stays
  beside the history.

Option B appends under a lock, as bash and psql do, and writes the whole
file only when it must.

- How: after each line, `ReadLine` appends the entries that the session
  added since its last write, under the lock, as `history -a` does. When
  the file passes its limit, a save cuts it under the lock to its newest
  lines, as bash cuts it, with a temporary file that it renames (D21).
  `SaveHistory` writes the list over the file under the lock, as
  `history -w` does. The format does not change, and a session does not
  read what other sessions append, as bash does not. `LoadHistory` reads
  it.
- What it breaks: the file can hold more entries than the list. So the
  default file limit must become the limit of the list, as `HISTFILESIZE`
  is `HISTSIZE` by default, or the file grows without end. That changes
  point 6 of D99, and point 2 of D145 for an empty `history.file_size`.
  `SaveHistory` takes away the lines that other sessions appended, as
  `history -w` does. usql then reads `\prompt` with
  `Set(WithManualHistory(true))`, and needs no copy of the history. A file
  that was not read in full still refuses a full write (D21), but takes an
  append, which destroys nothing.
- Cost: one append for each line, and a full write only at the limit. A
  lock file stays beside the history. The lock needs one file for Unix,
  with `flock` or with `fcntl` on AIX, and one for Windows.

Option C is the log that is compacted, as `e19767f` describes.

- How: each line of the file is a record, an entry or the removal of one.
  A session appends records under the lock. When the log holds twice the
  limit, a session compacts it into a file of entries, under the lock. A
  removal starts with `#`, so the rline of today skips it.
- What it breaks: the rline of today shows an entry that a removal took
  out, and no other program reads the records.
- Cost: the most code: a format, its parser and the compaction. It gives a
  removal without a full write, which only `RemoveLastHistory`,
  `ClearHistory` and the `\prompt` of usql need.

In each option the lock waits a short time, such as one second. Without it,
an append goes on, as every append of bash does, and a full write waits for
the next save. `HistoryErr` says so. The lock is the file `.NAME.lock`
beside the history file, because a rename replaces the file that a lock on
the history file holds. D105 does not remove it. In each option the
format can later take the times of bash, because the rline of today skips a
line that starts with `#`.

On Windows, rline can keep the list of the folder, as it does today, or set
a list of its own. The proposal is a list of its own when the mode of
`WithHistoryFileMode` gives nothing to the group and to others, as 0600
does. The list allows the user, SYSTEM and Administrators, which is the
list that a file under the profile got in the measurement that "Known
departures from the C code" in [PORT.md](PORT.md) records. It is protected
from the list of the folder. rline sets it on a new file and on
each temporary file before the first write, as it sets the mode today. A
wider mode keeps the list of the folder. It costs one file with the
`windows` build tag and a test on Windows that reads the list back.

The hint is a separate part. rline draws a hint today: the rest of the only
completion that fits, after a typed character and a wait of
`DefaultHintDelay`, in the style `rline-hint`. `WithHints` is on by
default. Right takes the hint wherever the cursor is, and moves the cursor
when no hint shows (point 6 of D46). fish 4.9.3 shows the rest of the
newest history entry that starts with the line. Right, C-f, End and C-e at
the end of the line take all of it, and Alt-f one word. bash has no hint.
At the end of the line, C-f and Right ring the bell in bash 5.3, and C-e,
End and M-f do nothing.

- When it shows: the history hint can be off by default, with
  `WithHistoryHint(true)` to turn it on, or on by default. On by default
  changes every program and every recording that has the hints on.
- What it shows: the rest of the newest entry that starts with the line
  and is longer, when the cursor is at the end of the line and no
  completion hint shows.
- Which keys take it: Right alone, as today, or the commands forward-char
  and end-of-line at the end of the line for all of it, and forward-word
  for one word, as in fish. The commands follow a binding of an inputrc
  file, and at the end of the line they take the place of a bell or of
  nothing, so no command of readline loses what it does (D44).
- The API: `WithHinter(hinter Hinter)`, where a `Hinter` returns the text
  to show after the cursor for the line, and the history newest first, as
  an `iter.Seq[string]`. It runs where the history hint runs. rline
  exports `HistoryHint`, a `Hinter`, so that `WithHistoryHint(true)` is
  `WithHinter(HistoryHint)`, and a program's own hinter can fall back on
  it. `Session.Set` takes both options (point 3 of D141).

The recommendation is option B, the list of its own on Windows, and the
history hint off by default, taken by forward-char, end-of-line and
forward-word at the end of the line, with `WithHinter`.

1. B does what bash and psql do, and adds only the lock that bash lacks.
   Two usql at once keep both histories. bash is the oracle (D113).
2. B keeps the format, so the files of today and the rline of today read
   it. C changes the format for a removal that is rare.
3. B costs one append for each line, where A writes the whole file.
4. B changes the default file limit and what `SaveHistory` does. usql
   changes how it reads `\prompt`. The maintainer decides these with B.
5. The list of its own makes the 0600 of D21 hold on Windows, where today
   it holds only when the folder is strict.
6. The hint off by default keeps every program and every recording as it
   is. The commands at the end of the line take the hint where bash only
   rings the bell or does nothing. hail gets the hint with no change,
   because it copies its history into rline.

If the maintainer chooses B, the decision that builds it amends D99 and D145
for the file limit, and D72 for the append after each line. If they choose the
keys of fish, it amends D46 for point 6.

### D158. A character is a grapheme cluster, and a Terminal can say that it adds the widths of the code points. Decided. Amends D7, D79 and D113.

This decision builds D156. The maintainer chose on 2026-12-04, in their words
"B + Terminal method": option B of D156, with the method on Terminal from
option C. D156 says that the decision that builds B amends D7 for the import
of uax29 and D113 for the emoji sequences. D156 cannot carry the amendments
itself, because a decision is append only. The method adds to the Terminal
of D79, as `Reflows` did (D155), so this decision amends D79 too.

1. A character of UTF-8 is a grapheme cluster of Unicode UAX #29: a code
   point and the code points that the cluster takes in after it, such as a
   combining mark, a joiner and what it joins, a variation selector, a skin
   tone or a tag. `text.ClusterEnd` and `text.ClusterStart` in
   `internal/text` find the clusters. `NextOfs` and `PrevOfs` there, and
   `nextChar` and `prevChar` in `internal/readline`, step over them.
2. rline imports `github.com/clipperhouse/uax29/v2/graphemes` for the
   clusters. go-runewidth v0.0.31 already requires uax29 v2.7.0, so the
   module graph does not change, and `go.mod` lists uax29 as a direct
   requirement. This amends D7.
3. A cluster of more than one code point takes the width that
   `runewidth.StringWidth` gives it, as tblfmt measures it (tblfmt D39). A
   cluster of one code point keeps the width that it had. So the syllable
   U+1100 U+1161 U+11A8, the flag of England, the flag of Japan, the family
   U+1F468 U+200D U+1F469 U+200D U+1F467 and U+1F44D U+1F3FD are 2 columns
   each. U+2764 U+FE0F is 1 column, as go-runewidth v0.0.31 gives it.
4. Three rules keep a character what it was before. A byte that is not
   UTF-8 is a character of one column, and a cluster neither starts with it
   nor takes it in. An ASCII byte ends a cluster, so a carriage return and
   a newline stay two characters, as readline counts them. An escape
   sequence stays one character of no column. The three bytes of a UTF-16
   surrogate half do not change, and backlog item 178 still holds them.
5. Each command that moves by a character steps over a whole cluster:
   C-b, C-f, Delete, Backspace, a kill of a count of characters,
   transpose-chars, overwrite mode and the commands of vi. readline 8.3
   steps over a code point and the code points of width 0 after it. The
   cases `cluster-*` of `testdata/readline-emacs.txt` record readline for
   e and U+0301, the syllable, the flag of England, U+2764 U+FE0F and a
   wide character. readline moved, deleted, killed with a count and
   transposed each of them in one step, as rline does. In overwrite mode,
   Backspace put one space for e and U+0301, and one for the wide
   character.
6. rline departs from bash for an emoji sequence of more than one wide code
   point, and this amends D113. One step takes the family, U+1F44D U+1F3FD
   or the flag of Japan, where readline 8.3 takes one step for each wide
   code point. The probe recorded readline with those cases on 2026-12-04:
   C-b from b went to 15, 8 and 1 over the family, and Backspace took
   U+1F467 alone. bash counts the family 6 columns and U+1F44D U+1F3FD 4,
   where rline counts 2 each, as five of the six native terminals and
   ghostty-web draw them. `TestAnEmojiSequenceIsOneCharacter` in
   `internal/readline` holds the steps.
7. In a locale of ja, ko or zh, a character of ambiguous width, such as
   U+25CB, is 2 columns, as go-runewidth gives it by default and as tblfmt
   draws it. rline did the same before this decision. glibc 2.44 and
   bash 5.3.20 gave U+25CB 1 column in `ja_JP.UTF-8` on 2026-12-04, so this
   is a departure from bash too. D156 keeps the default of go-runewidth.
8. A Terminal of `WithTerminal` can have a fifth method,
   `SumsCodePoints() bool`. It reports whether the terminal gives a cluster
   the sum of the widths of its code points, as xterm.js does without its
   graphemes addon. rline asks it once, in `New`. When it returns true,
   rline adds the widths of the code points of each character, as bash and
   glibc's `wcswidth` add them. A Hangul vowel or final consonant, U+1160
   to U+11FF, and a tag character, U+E0001 and U+E0020 to U+E007F, then
   take no column, as glibc and the Unicode 11 addon of xterm.js give them.
   So the syllable and the flag of England are still 2 columns, the family
   is 6 and U+1F44D U+1F3FD is 4. A Terminal without the method, or whose
   method returns false, gets the widths of point 3. The text flag is
   `text.SumCodePoints`.
9. On such a Terminal the cursor still steps over a whole cluster. The
   cluster takes the sum of the widths, so the cursor lands on the column
   where the terminal drew the start or the end of the cluster. A step by
   cluster keeps every command the same on every terminal: Delete on the
   family takes the whole family, and never leaves a joiner alone in the
   line. bash steps over each wide code point there, and that also lands
   on a column that the terminal drew. rline gives that up for one rule on
   every terminal.
10. The widths of point 8 are those of xterm.js with its Unicode 11 addon.
    The default table of xterm.js 6.0.0, Unicode 6, gives an emoji above
    U+FFFF 1 column, and no method of rline gives that. A page that draws
    rline in xterm.js loads the Unicode 11 addon and returns true, or loads
    the graphemes addon and returns false or has no method.

No corpus of the C and no recorded session changed. The corpus of
`internal/text` holds one string with a cluster, e and U+0301. The 163
calls on it that now differ from the C went into
`internal/text/testdata/stringbuf-delta.txt`, which `TestStringbufPort`
regenerates with `-update`. On Windows, the C demo puts the cursor 4
columns after the syllable in step 1 of the session `hangul-jamo`, because
it raises the width of each code point to 1 there, and rline puts it 2
columns after. `exampleDepartures` lists that step. It was not run on
Windows.

`TestAClusterIsOneCharacter` in `host_test.go` holds the cursor after C-a,
C-e, C-b and C-f, and the line after Backspace and Delete, for each sample
of D156 and a wide character. It runs with a Terminal whose
`SumsCodePoints` returns true, one whose method returns false, and one with
no method, against the columns of VTE and of WezTerm in "Widths measured on
2026-12-04" in [PORT.md](PORT.md). `TestAClusterIsOneCharacter`,
`TestAClusterKeepsTheOldCharacters` and
`TestAnAmbiguousCharacterIsWideInAJapaneseLocale` in `internal/text` hold
the widths and the steps. `TestTheCursorStepsOverAClusterAsGhosttyWebDrawsIt`
in `test/` holds the cursor in ghostty-web. `tools/mutate.sh` broke each
rule, and a test failed each time.

usql reads its lines with rline and draws its tables with tblfmt, and both
measure a cluster with the same go-runewidth. So the line and the tables
now agree on every emoji sequence, and usql changes nothing. usql keeps
rline and tblfmt on one version of go-runewidth, because each new version
can change a width. A page of hail that draws rline in xterm.js gives its
Terminal the method `SumsCodePoints`, and returns true from it when the
page loads the Unicode 11 addon of xterm.js and not the graphemes addon.

hail-win11 ran `TestExampleMatchesTheC` on 2026-12-05 (backlog item 179).
Step 1 of `hangul-jamo` departs as the list says: the C puts the cursor in
column 14, and rline puts it in column 12, 2 columns after the prompt.

### D159. rline appends each line to the history file under a lock, and shows a hint from the history or from the program. Decided. Amends D46, D72, D99 and D145, amended by D161 and D163.

This decision builds D157. The maintainer chose every recommendation of D157
on 2026-12-04: option B for the file, an access control list of rline's own on
Windows when the mode is 0600, and the hint from the history off by
default, with the keys of fish and `WithHinter`. D157 says that the
decision that builds B amends D99 and D145 for the file limit and D72 for
the append after each line, and that the keys of fish amend point 6 of
D46. D157 cannot carry the amendments itself, because a decision is append
only. So this decision carries them, with the status of D157.

The file:

1. After each line, `ReadLine` appends to the file the entries that went
   into the history since the last write, as `history -a` does in bash.
   `history.sync` in `history.go` does it. A new file gets the mode of
   `WithHistoryFileMode` before the first write. A file that is there keeps
   its mode, as bash kept 0644. This amends point 3 of D72, where
   `ReadLine` wrote the whole file after each line.
2. Each write takes the lock of the file `.NAME.lock` beside the history
   file, and waits up to one second for it, with a try every 10
   milliseconds. The lock is `flock` on Unix, in `sys_unix.go`, `fcntl` on
   AIX, in `lock_fcntl.go`, and `LockFileEx` on Windows, in
   `sys_windows.go`. A lock of `fcntl` belongs to the process, so on AIX
   two Sessions of one process do not lock each other out. js, wasip1,
   wasip2 and plan9 take no lock and make no lock file, in `lock_none.go`.
   The lock file stays, and D105 does not remove it, because its name has
   no number. When the lock does not come, the append still goes on, and
   `HistoryErr` wraps the new error `ErrHistoryLocked`.
3. When the file then holds more entries than its limit, `ReadLine` reads
   the file under the lock and writes its newest entries to a temporary
   file that it renames over the file (D21, D105). So the cut keeps the
   newest lines of every session, as bash keeps the newest lines of the
   file. Without the lock, the cut waits for the next write.
4. Without `WithHistoryFileLimit`, the file holds as many entries as the
   list can: the limit of `WithHistoryLimit`, as `HISTFILESIZE` is
   `HISTSIZE` by default. This limit follows the limit of the list when
   `Set` changes it. `NoHistoryLimit` lets the file grow without end, as a
   negative `HISTFILESIZE` does. This amends point 6 of D99, where the
   default wrote every entry of the list, and the file never held more
   entries than the list.
5. `SaveHistory` writes the list over the file under the lock, as
   `history -w` does, and takes away the lines that other sessions
   appended. When the lock does not come, it writes nothing and returns an
   error that wraps `ErrHistoryLocked`. A file that was not read in full
   still refuses it (D21), and still takes an append.
6. A full write gives the file the mode of `WithHistoryFileMode`, whatever
   the mode that the file had and whatever the umask. bash 5.3.20 gave a
   file of mode 0644 the mode 0600 at `history -w` and at a cut to
   `HISTFILESIZE` on 2026-12-04. "History measured on 2026-12-04" in
   [PORT.md](PORT.md) holds these cases. rline already wrote the full file
   with the mode, and its documentation said that the umask applies. The
   documentation of `DefaultHistoryFileMode` and `WithHistoryFileMode` now
   says what rline does.
7. A Session does not read what other sessions append, as bash does not.
   `LoadHistory` reads it. `RemoveLastHistory`, `ClearHistory` and the
   removal of an earlier copy change the list, and reach the file only at
   the next full write. An entry that goes out of the list before the next
   append is not appended.

On Windows:

8. When the mode gives nothing to the group and to others, `protectFile`
   in `sys_windows.go` sets the protected list
   `D:P(A;;FA;;;USER)(A;;FA;;;SY)(A;;FA;;;BA)` on a new file and on each
   temporary file, before the first write. USER is the SID of the user of
   the process. A wider mode keeps the list of the folder. `privateMode`
   and `privateSDDL` in `history.go` have no build tag, so every system
   tests them. `TestAPrivateHistoryFileGetsItsOwnList` in
   `sys_windows_test.go` reads the list back. It compiles for Windows, and
   it has not run there yet. Backlog item 183 holds that.

The config module:

9. An empty `history.file_size` gives `WithHistoryFileLimit` with the value
   of `history.size`, as `HISTFILESIZE` gets the value of `HISTSIZE` when
   bash starts. A value that is not a number gives the same. This amends
   point 2 of D145, where it gave `rline.NoHistoryLimit`, which now lets the
   file grow without end. The module still builds against rline v0.17.0,
   where the two values give the same file, because the file there never
   holds more entries than the list. The module needs no new release of
   rline for the change.

The hint:

10. A `Hinter` has one method, `Hint(line string, history iter.Seq[string])
    string`. It gets the line and the entries of the history, newest
    first, and returns the text to show after the cursor, or "" for none.
    `HinterFunc` makes one from a function, as `CompleterFunc` and
    `HighlighterFunc` do. `HistoryHint` is the Hinter that gives the rest
    of the newest entry that starts with the line and is longer. An empty
    line gets no hint. `HistoryHint` is a struct and not a `HinterFunc`, so
    that a program can compare a Hinter with it.
11. `WithHinter(hinter Hinter)` sets the hinter. `WithHistoryHint(true)` is
    `WithHinter(HistoryHint)`, and `WithHistoryHint(false)` is
    `WithHinter(nil)`. There is no hinter by default. `Set` takes both
    options, as point 3 of D141 allows, and `TestSetTakesTheOptionsOfD141`
    lists them.
12. rline asks the hinter where it asks the completer for its hint: after a
    typed character, and after the wait of `WithHintDelay`. It asks only
    when the cursor is at the end of the line and no completion hint
    shows. In one row, the line is the row after the newline (D143).
    `WithHints` turns only the completion hint on and off. So a program
    with `WithHints(false)`, as usql and hail have, gets the history hint
    with `WithHistoryHint(true)`.
13. At the end of the line, forward-char and end-of-line take all of the
    hint, and forward-word takes it up to the end of the next word of
    readline, and the rest shows again. Right, C-f, End, C-e and M-f run
    these commands, and so does a key that an inputrc file binds to them.
    The hint stays for the keys of a sequence, such as the Esc of M-f, for
    a numeric argument, and while no key comes. Elsewhere the keys do what
    they do. Right still
    takes a completion hint wherever the cursor is. This amends point 6 of
    D46, where only `rline-accept-hint` took a hint. `takeHint` in
    `prompt.go` and the case of the three commands in `command` in
    `bind.go` carry the comment, and `InSequence` in `internal/readline`
    says when the keys of a sequence come in.

The tests:

- `TestTwoSessionsKeepEachOthersLines` holds the table of two Prompts on
  one file in PORT.md: the file now holds the lines of both, in the order
  that they were read, as `history -a` appends them.
- `TestTwoProcessesKeepEveryLine` runs two processes that read 300 lines
  each at the same time. With no file limit the file holds all 600, and
  with a limit of 100 it holds the newest 100, with no line missing inside
  them, where bash lost 2 or 3 lines.
- `TestTheFileKeepsItsNewestLines` holds the cut, with a file limit and
  with the limit of the list, from the cases of bash in PORT.md.
- `TestSaveHistoryWritesTheListOverTheFile` holds `history -w`.
- `TestTheModeOfTheHistoryFile` holds the modes of bash: 0600 for a new
  file and after a full write, and 0644 kept after an append.
- `TestAWriteWaitsForTheLock`, `TestAFileReadInPartTakesAnAppend` and
  `TestOnlyNewEntriesAreAppended` hold points 2, 5 and 7.
- `TestTheCutKeepsTheLinesOfOtherSessions` holds the cut of point 3 with
  two Sessions.
- `TestAPrivateModeGetsAListOfItsOwn` holds point 8 on every system.
- `TestTheKeysTakeTheHistoryHint`, `TestTheHistoryHintIsDrawnAtTheEnd`,
  `TestTheHistoryHintWaitsForTheDelay`, `TestUniversalArgumentKeepsTheHint`,
  `TestAHintIsTakenOnlyAtTheEnd`,
  `TestACompletionHintComesBeforeTheHistoryHint`,
  `TestAProgramGivesItsOwnHint`, `TestTheHintOptions` and
  `TestHistoryHintIsTheNewestLongerEntry` hold points 10 to 13.
- `TestAnEmptyFileSizeIsTheSize` in `config/` holds point 9.

`tools/mutate.sh` broke the code in 38 ways on 2026-12-04, and a test
failed each time. For the file: no lock, a full write after each line, no
cut, a cut that keeps the oldest lines or reads the list, an unlimited
default, the mode set on a file that is there or not set on a new one, a
full write or a cut without the lock, no wait for the lock, a full write of
a file read in part, and five faults in the count of the entries that are
not in the file yet. For Windows: a list that is not protected, a group
that counts as private, and no Administrators. For the hint: the commands
that do not take it, forward-word that takes all of it, no rest after
forward-word, a hint taken before the end, a hint in the middle of the
line, a history hint over a completion hint, Right that takes it as a
completion, an entry that is the line, an empty line, Set, New and
`WithHistoryHint` that drop the hinter, no hint while a sequence or a
numeric argument waits, a pause that drops it, a wait for a hint that is
on the screen, and no hinter without `WithHints`. For the config module:
`rline.NoHistoryLimit` for an empty `history.file_size`. Four breaks were
not caught at first, and one did not compile and was written again. The
tests got the cases that catch them: `ClearHistory` before an append, an entry that is the
line, Esc and a numeric argument with a pause after them, and
universal-argument. A fifth break took out a clause of the loop with no
test failing, because the hint shown again after the Esc already kept the
hint. The clause went, and is not among the 38.

What the programs change:

- usql reads the answer to `\prompt` and the rows of a copy with
  `Set(WithManualHistory(true))`, and puts the option back after the read,
  where it now restores a copy with `ClearHistory`, `AddHistory` and
  `SaveHistory`. That `SaveHistory` would take away the lines of every other
  usql on the file. [USQL.md](USQL.md) gives the code. usql can give
  `WithHistoryHint(true)` if it wants the hint. usql needs a release of
  rline with this decision, and nothing in it breaks without the change.
- hail copies its history into rline before each read and gives no history
  file, so the file does not reach it. It gets the history hint with
  `WithHistoryHint(true)`, and a hint of its own with `WithHinter`.
- The config module gives an empty `history.file_size` the value of
  `history.size`. It needs a new release, with no change to its `go.mod`.

hail-win11 ran the tests of the history file as the user `user` on
2026-12-05. `TestAPrivateHistoryFileGetsItsOwnList` and
`TestAWriteWaitsForTheLock` passed. `TestTwoProcessesKeepEveryLine`
failed with a file limit, because a child that appends without a pause
kept the other child from the lock for more than `lockWait`. Backlog item
183 holds the choice that this needs.

### D160. isocline is cloned at commit 8d6dc1e, and a corpus of the C is recorded only with a program built from that commit. Decided.

This decision answers the third open question: how does `isocline/` reach
another host? The maintainer answered on 2026-12-05, in their words: "Clone,
pin 8d6dc1e". Every corpus of the C in this repository was recorded from
isocline at commit `8d6dc1e`, the merge of pull request 38 of
daanx/isocline. Until this decision, nothing named that commit. A host
that cloned isocline later got another commit, and a host that got a copy
of `isocline/` had no way to tell which commit it held.

1. A host that records a corpus of the C clones
   `https://github.com/daanx/isocline` into `isocline/` and checks out
   commit `8d6dc1ef95b1b46711e66eb23d39d4467a0fcdac`.
   [CONTRIBUTING.md](../CONTRIBUTING.md) gives the two commands. A copy of
   `isocline/` without its `.git` folder cannot record a corpus.
2. `internal/pin/isocline.commit` holds the full hash, and it is the only
   copy of it in the code. The new package `internal/pin` embeds the file,
   and `tools/pin.sh` reads it. Only tests import the package.
   `TestContributingChecksOutTheCommit` holds that CONTRIBUTING.md checks
   out the same commit.
3. Each script in `tools/` that builds from `isocline/` sources
   `tools/pin.sh`. After it builds a program, it writes the commit of
   `isocline/` into a file beside the program. The name of that file is the
   name of the program with `.commit` added, such as
   `.build/probe-attr.commit`. The scripts that build from GNU readline do
   not change.
4. When `isocline/` is at another commit, the script warns, writes that
   commit, and builds. When `isocline/` has no `.git`, or git is not
   installed, the commit is unknown. The script then warns, removes the
   file of an earlier build, and builds. A script with no `isocline/` fails,
   as it did before.
5. A test that records a corpus with `-update` calls `pin.Check` on the
   program before it runs it. `Check` fails when the file beside the
   program is missing or names another commit, and the test stops before it
   writes. Each error names the pinned commit and says what to do. This
   holds every probe of the root package, `ansi`, `internal/text` and
   `internal/editor`, and the demo that `internal/capture` records on Linux,
   macOS and Windows. The recordings of GNU readline do not change.
6. A test that only replays a corpus does not change. It needs no
   `isocline/`, no git and no file beside a program.

The file goes with the program, and not with `isocline/`, because the
program records the corpus. A test that read the commit of `isocline/` at
`-update` passes a program that was built before a checkout of another
commit. It also cannot read that commit on Windows, where the demo is
built on Linux and no `isocline/` is present. `Check` reads only a file, so
it needs no git on the host that records. The scripts warn and do not
refuse, because a program built from another commit does no harm until it
records.

`tools/pin.sh` gives git `--git-dir` and not `-C`. With `-C`, a copy of
`isocline/` with no `.git` gives the commit of rline, because git looks in
the folders above. Nothing looks for changes inside `isocline/` that are
not committed, because nothing must write there.

What changes for each host:

- On Linux, the programs in `.build/` that were built before this decision
  have no file beside them. Run their scripts again before `-update`.
- hail-macos had a copy of `isocline/` without `.git`. Its scripts now
  warn, and `-update` fails there until `isocline/` is a git clone at the
  commit, or a copy that keeps `.git`.
- On Windows, copy `example.exe.commit` beside `example.exe`.
  "Recording on Windows" in [PLATFORMS.md](PLATFORMS.md) says so.

Tests:

- `TestCheck` holds what `Check` gives for the pinned commit, another
  commit, an empty file and no file.
- `TestTheScriptsRecordTheCommit` runs every script that builds from
  `isocline/` against a fake `isocline/` in a temporary folder, with a fake
  compiler. The temporary root is a git repository, as rline is. It holds
  the file and the warning for the pinned commit, another commit, no
  `.git` and no git, and that an old file goes when the commit is unknown.
  It also holds that each script fails with no `isocline/`.
- `TestEveryRecordingChecksThePin` reads each test file, and holds that
  each function that runs a probe, or records the demo under `-update`,
  stops first when `pin.Check` fails on the same program.
- `TestCommitIsAFullHash` holds that the file names one commit by its full
  hash.

`tools/mutate.sh` broke the pin in 22 ways on 2026-12-05, and a test
failed each time. In `pin.go`: another commit accepted, a missing file
accepted, the hash or the file not trimmed. In `tools/pin.sh`: `-C` in
place of `--git-dir`, the old file kept, no warning at another commit or at
an unknown one, the pin written in place of the commit, and no pin read.
In the scripts: no file written by `build-probe-attr.sh`, `build-demo.sh`
or the first build of `build-probe-help.sh`, and no `tools/pin.sh` sourced
by `build-probe-term.sh`. In the tests: no call to `pin.Check` in six
places, and an error of `pin.Check` that is logged in two places and does
not stop the test.

### D161. A write waits for the lock of the history file in the queue of the system. Decided. Amends D159.

Backlog item 183 asked the maintainer to choose between children that pause as
a person does and a lock that waits in turn. The maintainer chose on
2026-12-05, in their words: "A lock that waits in turn". This amends point 2
of D159, where a write tried for the lock every 10 milliseconds.

On hail-win11, `TestTwoProcessesKeepEveryLine` failed with a file limit in
5 of 6 runs. Each child read its lines with no pause. The child that held
the lock took it again at once for its next line, and the other child
seldom tried while the lock was free. So it waited more than one second and
got `ErrHistoryLocked`. A lock that a waiter tries now and then is not fair.

1. A write still waits up to `lockWait`, one second, for the lock, and
   still gets `ErrHistoryLocked` when the time runs out. What happens then
   does not change: the append goes on, and the cut and `SaveHistory` wait
   for a write that gets the lock.
2. A write waits in the queue of the system. When the holder lets the lock
   go, the system gives it to a waiter at once. `lockFile` takes the lock on
   each system, and `lockHistory` in `history.go` calls it.
3. On Windows, `lockFile` in `sys_windows.go` opens the lock file with
   `FILE_FLAG_OVERLAPPED`, and calls `LockFileEx` without
   `LOCKFILE_FAIL_IMMEDIATELY`. The call puts the request in the queue and
   returns `ERROR_IO_PENDING`. `WaitForSingleObject` then waits up to
   `lockWait` for the event of the request. When the time runs out,
   `CancelIoEx` takes the request out of the queue, and
   `GetOverlappedResult` waits until the cancel is done. When the lock came
   just before the cancel, the write keeps it. So no lock comes after
   `lockFile` returns. A `runtime.Pinner` keeps the request on the heap
   until it is done, because the system writes into it.
4. On Unix, `flock` with `LOCK_EX` blocks, and nothing can stop it: a
   signal restarts it, and a close of the descriptor does not end it. So
   `lockInTurn` in `history.go` opens a descriptor of the lock file for
   each wait, and calls `flock` on it from a goroutine of its own, a
   waiter. When the lock comes in time, the waiter gives it to the write.
   When the time runs out, the write returns `ErrHistoryLocked`, and the
   waiter stays in the queue. When its `flock` returns, it lets the lock go
   at once and closes its descriptor. A mutex decides between the write
   that gives up and the waiter that gets the lock, so the lock goes to
   exactly one of them.
5. The next write of the process on the same lock file takes over a waiter
   whose write gave up, and keeps its place in the queue. So a lock that
   never comes costs one goroutine and one descriptor for each lock file,
   and not one for each line. When the holder lets the lock go, the waiter
   ends.
6. On AIX, `lockFile` in `lock_fcntl.go` does the same with `fcntl` and
   `F_SETLKW`. A lock of `fcntl` belongs to the process, and a close of any
   descriptor of the file lets it go. So a waiter that gets the lock late
   and closes its descriptor also lets go a lock that another Session of
   the same process holds on the file. Before this decision, two Sessions of
   one process on AIX already did not lock each other out.
7. js, wasip1, wasip2 and plan9 still take no lock.
8. `lockInTurn` takes the calls that lock and unlock as arguments, and has
   no build tag, so every system tests it with calls of its own.

On Linux, `flock` keeps no strict order. It wakes the waiter when the lock
goes, but a request that comes before the waiter runs still gets the lock.
The waiter got the lock about 30 microseconds after it went, on the median
of `TestTheWaiterGetsTheLockAtOnce`. A session reads its next line before
it asks for the lock again, so it comes after the waiter. With the polled
lock, the waiter got the lock 5 milliseconds after it went, on the median.

The tests:

- `TestTwoProcessesKeepEveryLine` runs the case with a file limit five
  times at once, and each child says so when the lock did not come. The
  children still read with no pause.
- `TestTheWaiterGetsTheLockAtOnce` lets the lock go 20 times while another
  call waits for it, and holds that the waiter gets it within 2
  milliseconds on the median.
- `TestALateLockIsLetGo` holds that a write that gave up leaves no lock
  taken, no waiter and no open descriptor once the holder lets the lock go.
- `TestAWaiterIsTakenOver` holds point 5, a late lock that goes to the
  write that waits for it, and an error of the call that locks.
- `TestAWriteWaitsForTheLock` also holds that no waiter is left after the
  lock came.

`tools/mutate.sh` broke the lock in 8 ways on 2026-12-05, on Linux. The
polled loop put back into `flockWait` failed
`TestTheWaiterGetsTheLockAtOnce`. It did not fail
`TestTwoProcessesKeepEveryLine` on Linux, where the children each read a
line in well under a millisecond. Only a run on Windows shows that test
with the new lock. The other seven breaks were in `lockInTurn`: a late lock
that is not let go, no waiter taken over, no waiter kept when a write gives
up, a waiter that gives its lock to no one, a lock that came as the time ran
out and is not taken, a waiter left in the list after it ended, and a lock
whose descriptor is not closed. A test failed for each of them, except the
fifth, which only a race of a few microseconds shows.

What is left: hail-win11 runs the tests of the history file again, as
backlog item 183 says. Nothing in the API changes, so usql and hail change
nothing.

The run on hail-win11, on 2026-12-05, as the user `user`, from the test
binary of the root package (backlog item 183):

1. `TestTwoProcessesKeepEveryLine` passed with `-test.count=5`: each of
   the 30 cases passed, and every case with a file limit kept every line.
2. `TestTheWaiterGetsTheLockAtOnce`, `TestALateLockIsLetGo`,
   `TestAWaiterIsTakenOver`, `TestAWriteWaitsForTheLock` and
   `TestAPrivateHistoryFileGetsItsOwnList` passed. The waiter got the lock
   0 seconds after it went, on the median, as the clock of Windows reads
   it.
3. `TestHistorySaveReportsAWriteFailure` and `TestSaveHistoryReportsAFailure`
   failed. `lockFile` in `sys_windows.go` gave the bare `Errno` of
   `CreateFile` when the folder of the lock file did not exist, where
   `os.OpenFile` gives an `*fs.PathError` on every other system. `lockFile`
   now wraps it in an `*fs.PathError`, and both tests passed. The other
   history tests passed, and four skipped, each saying that Windows keeps no
   mode of Unix or that the test runs only as a child.

### D162. In vi command mode, Enter on a line that goes on puts the newline at the end of the line. Decided. Amends D139.

Point 5 of what rline does in D139 says that Enter in the middle of a line
that goes on breaks the line at the cursor. In vi command mode the cursor
is on a character, so the newline went in before that character. `if true`,
Esc and Enter made the rows `if tru` and `e` (backlog item 160). bash
finishes the whole line at Enter, wherever the cursor is. The maintainer
decided on 2026-12-06, in their words: "Newline at the end".

bash 5.3.20 was run as `bash --norc --noprofile -i` under a pseudo-terminal
on Linux amd64 on 2026-12-06, with LANG=C.UTF-8, PS1='$ ', PS2='> ' and a
terminal of 20 columns. TERM was dumb, or xterm, or xterm with
horizontal-scroll-mode on, and the inputrc file held
`set editing-mode vi`. None of it was read from readline's C (D47).

1. After `if true`, Esc, b and Enter, bash wrote the newline and PS2 where
   the cursor was. The row above kept `if true`.
2. After `echo a\`, Esc and Enter, bash did the same, and the backslash
   stayed on the screen.
3. The next key, x, went into the next line on all three terminals, so
   bash read the next line in vi insert mode.

What rline does:

1. In vi command mode, when the function of `WithContinue` says that the
   line goes on, Enter puts the newline at the end of the line, wherever
   the cursor is. No word is split.
2. Without `WithContinue`, the rule of the line continuation character
   (D146) looks at the end of the line in vi command mode, where the cursor
   is on the last character and not after it. So `echo a\`, Esc and Enter
   put the newline in place of the backslash. Before, the line was
   finished there.
3. After the newline, the line goes on in vi insert mode, as bash read the
   next line in insert mode. In one row, D143 did so already. On a
   terminal that draws rows, the line stayed in command mode before. Vi
   command mode cannot keep the cursor after the last character, so text
   typed after i went in before the newline. The maintainer's words do not say
   which mode follows, and this point follows bash, as D113 says. The
   maintainer accepted this point on 2026-12-06.
4. In emacs mode and in vi insert mode, the newline still goes at the
   cursor, as point 5 of what rline does in D139 says.
5. In one row, rline moves the cursor to the end of the row before it
   writes the newline. bash wrote the newline where the cursor was. The
   screen is the same.

This amends point 5 of what rline does in D139, in vi command mode.

`command` and `breakAtEnd` in `bind.go` carry the comments.
`TestViCommandModePutsTheNewlineAtTheEnd` holds points 1 to 4 on a
terminal that draws rows and in one row, and the screens of bash in one
row. `tools/mutate.sh` broke `command` and `breakAtEnd` in six ways on
2026-12-06, and a test failed each time.

### D163. The hint of a hinter shows after any key that leaves the cursor at the end of the line, as fish shows its suggestion. Decided. Amends D159.

Point 12 of D159 asks the hinter only after a typed character and after
the wait of `WithHintDelay`. So Backspace, a walk of the history, or C-e
after the cursor went back took the hint away, and no key brought it back
until the next typed character (backlog item 184). The maintainer decided on
2026-12-06, in their words: "Build it now". They asked that the hint also show
after Backspace, after a walk of the history, and when the cursor comes
back to the end of the line, as fish shows its suggestion.

The manual of fish says when a suggestion shows only as "as you type".
The release notes of fish 4.0.0 say that a suggestion that did not show
after a line was recalled from the history was a bug, and that it was
fixed. fish 4.9.3 was run as `fish -N -i` under a pseudo-terminal on Linux
amd64 on 2026-12-06, with a history of three lines that start with `echo`:

1. After `ec`, fish drew the suggestion `ho ` after the cursor.
2. x took the suggestion away, because no entry starts with `ecx`.
   Backspace drew `ho ` again.
3. C-a moved the cursor to the start and left the suggestion on the
   screen. C-e moved the cursor back to the end. C-u erased the line and
   the suggestion.
4. The walk of the history with Up wrote nothing that the test could read,
   so the run does not show what fish draws after it.

What rline does:

1. rline asks the hinter after each key that changes the line or moves the
   cursor and leaves the cursor at the end of the line. That covers a typed
   character, Backspace, a kill, undo, a paste, a walk of the history, C-e
   and Right after the cursor went back, and a key that took a hint. This
   follows the maintainer's words, and the bug that fish fixed in 4.0.0.
2. rline still shows a hint only with the cursor at the end of the line,
   as point 12 of D159 says. fish left its suggestion on the screen when
   the cursor moved back, but Right and C-f before the end move the cursor
   in rline, and do not take the hint (point 13 of D159). A hint in the
   middle of the line would show text that the keys there do not take.
3. The completion hint still comes only after a typed character, as
   before. After any other key, only the hinter gives a hint. The maintainer's
   words name the hint of `WithHinter` and `WithHistoryHint`, and not the hint
   of the completer, which `WithHints` turns on.
4. rline does not ask the hinter while the prompt of a search or of a
   command name shows, while a question such as whether to list many
   completions waits, or while the keys of a sequence wait, such as the Esc
   of M-f. After forward-word took a word of the hint, the rest of the hint
   shows as before, and the hinter is not asked again.
5. The hinter gets an empty line too, such as after Backspace erased the
   last character. `HistoryHint` gives no hint for it, as point 10 of D159
   says, and a hinter of the program can give one.
6. The wait of `WithHintDelay` applies after these keys as it does after a
   typed character.
7. On a dumb terminal, rline asks no hinter. The row of a dumb terminal
   draws no hint (D119). Before, rline asked the hinter there and did not
   draw what it gave, but Right took it.

This amends point 12 of D159.

`refreshHint`, `programHint` and `runEditLoop` in `prompt.go`
carry the comments, and the comment of `Hinter` in `prompt.go` says when a
hinter is asked. `TestTheHinterHintsAfterEveryEdit` holds points 1, 2, 3,
4 and 6. `TestTheHistoryHintIsDrawnAtTheEnd`,
`TestTheKeysTakeTheHistoryHint` and `TestAProgramGivesItsOwnHint` now
expect the hint after keys that are not typed.
`TestAHistoryHintOfSeveralLinesIsDrawnInItsRows` holds point 7.
`tools/mutate.sh` broke the new case of the loop, the flag that says a
character was typed, and each guard of point 4, on 2026-12-06, and a test
failed each time.

usql and hail need no change. A program with `WithHistoryHint(true)` now
sees the hint after more keys.

The maintainer answered a question about point 2 of what rline does on
2026-12-06. They chose, in their words: "Keep it shown, as fish". The hint stays
at the end of the line while the cursor moves back into the line. fish 4.9.3
was run again in the same way on 2026-12-06, with a history of `select a, b
from t`, `echo one two` and `ls -l`, and each key was sent alone:

5. C-a, C-b, C-e, C-f and Right moved the cursor and left the suggestion on
   the screen. Before the end, C-f and Right moved the cursor one column
   and took nothing.
6. After `eo` and C-b, `ch` typed in the middle made the line `echo`, and
   fish drew a suggestion after the line.
7. After `ec` and C-a, x typed at the start made the line `xec`, and fish
   took the suggestion away, because no entry starts with `xec`.
8. A deletion in the middle drew no suggestion, also when an entry starts
   with the line that was left. `eecho`, C-a and C-d made the line `echo`,
   and so did `echxo`, C-b and Backspace. fish drew no suggestion after
   either.
9. M-d at the start of `ech` left the line empty, and took the suggestion
   away.

What rline does now, in place of point 2:

8. With the cursor before the end of the line, the hint of the hinter
   stays at the end of the line, and the cursor stays where it is. A key
   that moves the cursor and leaves the text as it was keeps the hint, and
   does not ask the hinter. This holds also when the key brings the cursor
   back to the end, because the line did not change.
9. The keys take the hint only with the cursor at the end of the line, as
   point 13 of D159 says. Before the end, Right and C-f move the cursor one
   character and take nothing, and End and C-e move it to the end. At the
   end, Right, C-f, End, C-e and M-f take the hint as before.
10. A character typed before the end asks the hinter, as fish drew a
    suggestion then. The hinter gets the whole line, and its hint goes at
    the end of the line.
11. Any other change that leaves the cursor before the end, such as a
    deletion in the middle, takes the hint away and does not ask the
    hinter, as fish did. C-e or End then asks the hinter, as point 1 says.
12. The completion hint of `WithHints` still shows at the cursor, where the
    completion goes.
13. Each step of a numeric argument (D164), a resize, and the row of
    horizontal-scroll-mode draw the hint at the end of the line in the same
    way. When the line ends, its last draw takes the hint away as before.

`hintAt`, `hintIn` and `hintOut` in `prompt.go` put the hint at the end of
the line, and the loop in `runEditLoop` keeps it after a move.
`TestTheHistoryHintIsDrawnAtTheEnd` holds points 8 and 9, and the steps of
a numeric argument of point 13. `TestTheHinterHintsAfterEveryEdit` holds
points 10 and 11, and counts the times that the hinter was asked.
`TestTheHintStaysAtTheEndInOneRow` and `TestAResizeKeepsTheHintAtTheEnd`
hold the rest of point 13. `tools/mutate.sh` broke the case of the loop that
keeps the hint, the flag that lets a typed character ask the hinter before
the end, where `hintAt` puts the hint, where `hintOut` takes it out, and the
flag that the steps of an argument set, on 2026-12-06, and a test failed
each time.

### D164. rline draws each step of a numeric argument, as bash does. Decided. Amends D125 and D147.

Point 7 of what bash did in D147 found that bash draws a numeric argument
in more steps than rline, also when each key comes alone. Point 4 of what
rline does in D147 left those steps out, and backlog item 170 held them.
The maintainer decided on 2026-12-06, in their words: "Do the larger change".
In one row, rline must write the bytes of bash for each step of the argument.

bash 5.3.20 was run as `bash --norc --noprofile -i` under a
pseudo-terminal on Linux amd64 on 2026-12-06, with LANG=C.UTF-8,
PS1='$ ', HISTFILE empty and a terminal of 20 and 40 columns. TERM was
dumb, or xterm with `set horizontal-scroll-mode on`, or xterm alone. The
inputrc file bound C-x u to universal-argument, and the vi cases set
`editing-mode vi`. Each key, or each step of keys, was sent in one write,
400 ms after the one before. None of it was read from readline's C (D47).

What bash did, the same on all three terminals:

1. An M-digit or M-- that starts an argument drew `(arg: 1)` first, and
   then the argument with the digit or the minus: M-3 drew `(arg: 1)` and
   `(arg: 3)`, and M-- drew `(arg: 1)` and `(arg: -1)`. A digit in vi
   command mode did the same.
2. A plain digit while the argument shows drew only the new argument.
3. Any other key ended the argument, and bash drew the line with PS1
   before the key ran. That held for C-b, x, C-g, C-r and Enter. It held
   for the first key of a key sequence too: an Esc or a C-x that came alone
   drew the line with PS1 before the rest of the sequence came.
4. So an M-digit while the argument shows drew the line with PS1 at the
   Esc, then the argument as it was, then the argument with the digit. M-2
   and M-4 drew `(arg: 2)`, the line, `(arg: 2)` and `(arg: 24)`.
5. M-- after a digit added nothing to the argument. It ended it and typed
   the minus with it: M-2 and M-- drew `(arg: 2)`, the line, `(arg: 2)`,
   the line, and then typed `--`. A plain minus after M-2 typed `--` too.
6. universal-argument drew `(arg: 4)` at once, and again drew the line
   with PS1 and then `(arg: 16)`.
7. With all the keys in one write, bash drew the same steps.

What rline does:

1. The readline line hands each step to the edit loop as it comes, through
   the new method `SetArgSteps` of the line. digit-argument and vi-arg-digit
   give the argument as it stands before they add to it, which is
   `(arg: 1)` for a new one. A key that does not add to the argument gives
   the program's prompt before the key runs. What the key leaves is drawn
   after it, as before.
2. An Esc that comes alone waits in the decoder for the rest of its key
   sequence (D98). The edit loop tells the line, with the new method
   `EndArgAt`, when the decoder starts that wait, so that the line with PS1
   is drawn then, as point 3 says.
3. In one row, on a dumb terminal and with horizontal-scroll-mode, rline
   draws each step, also while keys wait, as bash does. It draws none while
   a Ctrl-C waits, as D147 says. So rline writes the bytes of bash for
   points 1 to 7. This amends point 4 of what rline does in D147.
4. On a terminal that draws rows, rline first drew a step only when no
   key waited, and kept D125 while keys waited. bash drew each step there
   as well, with TERM=xterm, also with all the keys in one write. The
   maintainer decided on 2026-12-06, in their words: "Draw them too". So rline
   now draws each step of the argument on rows as it draws them in one row,
   also while keys wait, and none while a Ctrl-C waits. The line with PS1 that
   bash drew at the first byte of M-2 or C-x u is drawn when the rest of
   the key came with that byte too. This makes an exception to D125 on
   rows, for the steps of an argument only. The other keys that come at
   once are still drawn once, when no key waits. So rows do not show the
   keys typed before the argument, or the Esc of vi, on their own, where
   bash drew them. rline cannot write the bytes of bash on rows, because it
   draws a row in another way: it writes each row that changed again and
   moves from the left edge, where bash puts in and takes out characters.
   The test of rows compares the screen after each draw.
5. M-- after a digit ends the argument and types the minus with it, as
   point 5 says. Before, rline kept the argument and typed nothing. A new
   case of the readline probe, `arg-minus-after-digits`, records it.
6. universal-argument shows the argument at once, as point 6 says. Before,
   rline showed nothing until a digit or a minus came, as the corpus of
   readline recorded. The probe reads its keys through readline's callback
   interface, which recorded no prompt after universal-argument, and which
   kept `(arg: 2)` after M-- ended the argument. `callbackPrompt` in
   `internal/readline/readline_test.go` names both places where the replay
   of the corpus expects what bash drew. This is a departure from the
   corpus of readline, and not from the C.
7. A hint of the hinter stays on the screen in each step, as it stays while
   the argument is typed.
8. With all the keys in one write, rline did not write the bytes of bash
   in one row, as point 3 said. bash wrote the same bytes as with each key
   alone, on a dumb terminal and with horizontal-scroll-mode, in all 16
   cases of the test. rline drew the argument that a key left before the
   next key. An Esc after it drew the line with PS1 first, because the
   decoder asks how long to wait after an Esc before it hands the Esc over,
   also when the next byte came with it, and that ends the loop of the
   argument through `EndArgAt`. A character after universal-argument or
   M-- drew nothing, because the command before the argument typed a
   character too. So the edit loop now draws the line after each key that
   leaves the argument on the screen while keys wait, in one row and on
   rows. The new method `ShowsArg` of the line says when it does.

`SetArgSteps`, `EndArgAt`, `endArgLoop`, `ShowsArg` and `digitArgument` in
`internal/readline`, and `runEditLoop` and `drawsArgStep` in `prompt.go`,
carry the comments. `TestArgStepsAsBash` holds the steps that the line
gives for each key. `TestOneRowDrawsEachStepOfAnArgument` holds the bytes
of bash for 16 cases, with each key alone and with all the keys in one
write, on a dumb terminal and with horizontal-scroll-mode. The three cases
with an argument in `TestOneRowDrawsBeforeAKeyThatDoesNotInsert` now
compare the bytes, and `TestOneRowDrawsBeforeTheKeyThatEndsTheLine` holds
Enter and Ctrl-C after an argument. `TestAnArgumentDrawsItsStepsInRows`
holds point 4 with the same 16 cases, both ways: for each write of keys,
rline must show each screen of bash that is a step of the argument, in
order, and then the screen of bash at the end of the write.
`TestAnArgumentIsNotDrawnInRowsBeforeCtrlC` holds a Ctrl-C on rows.
`tools/mutate.sh` broke each step of the line, `EndArgAt`, the minus after
a digit, universal-argument, and each guard of the edit loop, in 9 ways on
2026-12-06, and a test failed each time. It broke the guards of the steps
on rows, `drawsArgStep` and `ShowsArg` in 11 more ways on the same day, and
a test failed each time but one. When `ShowsArg` says that an argument
shows while the loop of the argument has ended and the argument waits for
its command, the line is drawn once more after a prefix such as C-x, and
that draw changes nothing on the screen.

Backlog item 199 came from these runs. On a dumb terminal, bash 5.3.20
wrote the text of the region again when exchange-point-and-mark made it
active, with no standout, because the entry of dumb has none, and wrote it
again when the next key ended the region. rline wrote neither. The maintainer
decided on 2026-12-06 to follow bash. bash was run as above, with TERM=dumb
and an empty inputrc file, with TERM=xterm and `set horizontal-scroll-mode
on`, and with TERM=xterm alone. It wrote the columns of the region from its
first column to the end of the row on a dumb terminal, and the region
between ESC [7m and ESC [27m in the other two, also with
`set enable-active-region off`. rline did all of that already except on a
dumb terminal. There it now keeps the region when its colors are empty,
and the row writes the columns of the region again as the region starts
and ends. `regionOf` in `prompt.go` and `dumbCells` in `dumb.go` carry the
comments. `TestOneRowWritesTheRegionAgain` holds the bytes of bash for five
cases in both ways of drawing in one row, step 3 of the case "a prefix
after an argument" of `TestOneRowDrawsEachStepOfAnArgument` compares the
bytes again, and `TestTheActiveRegionIsDrawnAsReadline` already held the
region on rows. `tools/mutate.sh` broke `regionOf` and `dumbCells` in three
ways, and a test failed each time.

### D165. On a terminal that draws rows, the prompt of a non-incremental search goes after the prompt of the row of the cursor. Decided. Amends D46.

Backlog item 161 put the prompt of a non-incremental search, the `:` of
M-p and the `!` of M-x, after the program's prompt, as bash writes it after
PS1. On a terminal that draws rows, the rows of a line that goes on are one
line for the keys (point 8 of D46), and the search showed its text in place
of the whole line, after PS1. bash reads the line after PS2 on its own, and
wrote `> :` there (backlog item 197). The maintainer decided on 2026-12-06, in
their words: "Prompt after PS2".

bash 5.3.20 was run as `bash --norc --noprofile -i` under a
pseudo-terminal on Linux amd64 on 2026-12-06, with TERM=xterm,
LANG=C.UTF-8, INPUTRC=/dev/null, PS1='$ ', PS2='> ', a terminal of 20 and
40 columns, and a history file that held `echo one` and `echo two`. The
keys were `if true` and Enter, `ab`, and then the keys of each case, each
step in one write, 400 ms after the one before. None of it was read from
readline's C (D47).

1. M-p wrote `:` after the `> ` of PS2, in place of `ab`, and the row
   `$ if true` above stayed. The text typed went after the `:`.
2. C-g rang the bell and wrote `ab` after `> ` again. Rubout on no text did
   the same without the bell. M-x wrote `!` in the same place.
3. Ctrl-C wrote the text of the search after `> `, without the `:`, and
   then `^C`.
4. Enter found `echo one`, and put it in place of `ab` after `> `.

What rline does:

1. On a terminal that draws rows, when a non-incremental search or
   execute-named-command starts with the cursor on a row after the first,
   the editor holds the rows above that row, the prompt of the search and
   its text. So the `:` goes after the prompt of the row, as bash writes it
   after PS2, and the rows above stay where they were. The rows from the
   row of the cursor on do not show while the search reads its text, and
   come back when it ends. With the cursor on the first row, the prompt
   goes after PS1 as before.
2. The search still works on the whole line, as point 8 of D46 says. An
   entry that it finds takes the place of all the rows, where bash put it
   in place of the line after PS2 only. The maintainer's words keep that.
3. The prompt of the search is drawn in the style of the prompt, and the
   highlighter does not color it as text.
4. Ctrl-C draws the text of the search without its prompt, as point 3 says.
5. In one row, the row is the readline line already (D143), and nothing
   changes there.

This amends point 8 of D46 for the prompt of a non-incremental search on a
terminal that draws rows.

`searchRow` and `showLine` in `bind.go`, and `refresh` and `runEditLoop` in
`prompt.go`, carry the comments. Three cases of
`TestASearchPromptGoesAfterThePromptAsBash` hold the screens of bash for
points 1 to 3, and `TestASearchPromptAfterPS2IsDrawnAsAPrompt` holds point
3 of what rline does. `TestASearchPromptOnTheFirstRowGoesAfterPS1` holds a
search that starts on the first row. `tools/mutate.sh` broke `searchRow`
and the row that it finds, the prompt of the first row, the style of the
prompt and the draw at Ctrl-C in six ways on 2026-12-06, and a test failed
each time.

### D166. The job on macOS cannot fail continuous integration. Decided. Amends D20, amended by D169.

On 2026-12-25, the job macos-arm64 of commit `6f41074` ended after 15 minutes
without a start, because GitHub had no free runner. The other five jobs
passed, and the workflow failed. The maintainer decided on that day, in their
words: "let's change it so macos can't fail CI, as github has shortage issue
constantly. let's test on macos using the incus-t1 remote".

1. `continue-on-error` on the job did not do it. In the run of `45ed512` the
   job again ended without a start, the other five jobs passed, and the
   workflow failed.
2. So macOS has a workflow of its own, `.github/workflows/macos.yml`. It runs
   only when a person starts it on the Actions page. `test.yml` runs on every
   push, on Linux and Windows. Both call `checks.yml`, which holds the steps.
   A green run of `test.yml` says nothing about macOS.
3. hail-macos ran on the host that crashed about 2026-12-20. Since 2026-12-25
   a new virtual machine, `macos15` on the incus host t1, takes its place. It
   has macOS 15.8.3 on amd64, so only `macos.yml` tests arm64.

### D167. On eight colors, bold stays on while the text color is bright. Decided. Amends D149.

A terminal of eight colors has no codes for the bright ones. isocline and
rline write a bright color there as bold and the dim color, so bright red is
`ESC [1;31m`. A session of another project, hail, reported that a bright color
can come out dim. The maintainer asked for the fix on 2026-12-25.

`SpecSGR("ansi-color=9", PaletteANSI8)` gave `ESC [1;31m` and then
`ESC [22m`, which turns bold off and makes the color dim. The style does not
name bold, but it is laid over the default of the terminal, where bold is off,
and point 3 of D149 compares bold with what the color left. So each bright
color was dim on eight colors, unless its style was bold. A dim background
after a bright text color turned bold off too. `term_set_attr` of the C does
the same.

1. `ansi.SGR` on `PaletteANSI8` leaves bold on when the text color is bright,
   and turns it on again when the background turned it off.
2. `bold=off` in a style with a bright color makes no difference there. An
   Attr cannot say whether bold is off because the style says so or because
   the default does. The color is what the style names, so the color wins.
3. A bright color and the same color with bold look the same on eight colors,
   as before.
4. rline's term keeps the attributes that were asked for on eight colors, and
   not what it reads back from the bytes. So the bold of a bright color does
   not reach a dim color inside it.
5. `ansi.Format` gives the bytes of the C as before. Nothing changes on the
   other palettes.

`SGR` and `isBright8` in `ansi`, and `setAttr` in `term.go`, carry the
comments. `TestSpecSGRWritesTheStyle` and
`TestSGRKeepsABrightColorOnEightColors` in `ansi`, and
`TestABrightColorGoesOutOnceOnEightColors` and
`TestAColorInsideABrightOneIsNotBold` in `term_test.go`, hold the bytes.

### D168. Ctrl-C at a password gives ErrInterrupted. Decided. Amends D12, amended by D170.

D12 left Ctrl-C at a password to the terminal driver, which raises SIGINT.
The comment on `Password` said since then that Ctrl-C gives `ErrInterrupted`,
and on Unix it did not. The usql session wrote on 2026-12-25 that Ctrl-C at
a password prompt ended usql, and left the terminal with no echo, where
usql v0.21.6 and psql 18 go back to their prompt. The maintainer decided on
2026-12-25, in their words: "make Ctrl-C return ErrInterrupted".

1. While `Password` reads on Unix, ISIG is off and VEOL is Ctrl-C, so the
   driver gives the line to the reader at Ctrl-C. Echo stays off and
   canonical mode stays on, as D12 says. On a pseudo-terminal on Linux amd64
   and on macOS 15.8.3 amd64 on 2026-12-25, Ctrl-C reached the reader at once,
   with text before it and without, and Backspace, Ctrl-U, Ctrl-D and Enter
   worked as before. Nobody looked at the lock of a terminal for this.
2. `Password` then gives `ErrInterrupted` and no text, with the terminal put
   back, as `ReadLine` does (D13).
3. Ctrl-Z and Ctrl-\ raise no signal while a password is read. They go into
   the password, as any other character. A handler of the program for SIGINT
   does not see Ctrl-C there.
4. SIGTERM, SIGINT, SIGQUIT and SIGHUP from another program put the echo back
   before they end the program. When the program goes on, because it handles
   the signal, the echo goes off again after 100 ms. The program gets the
   signal twice, as it does in raw mode (D48).

`startNoEcho`, `pauseNoEcho` and `resumeNoEcho` in `sys_unix.go`, and
`readNoEcho` in `rline.go`, carry the comments.
`TestCtrlCAtAPasswordInterruptsIt` and two cases of
`TestSignalsReachTheProgram` hold them.

### D169. The workflow for macOS runs on an Intel runner. Decided. Amends D166.

GitHub is short of arm64 macOS runners all the time, and `macos-latest` is
one. The maintainer decided on 2026-12-26 that every workflow that uses an
arm64 macOS runner changes to `macos-15-intel`.

1. `macos.yml` runs on `macos-15-intel`, and its job is named macos-amd64. A
   person still starts it, and it still cannot fail CI (D166).
2. Nothing runs the tests on macOS on arm64 any more. The virtual machine
   `macos15` is amd64 too. `go vet` for `darwin/arm64` stays in
   `tools/systems.txt`, and it builds the code and runs nothing.

### D170. WithHandledSignals leaves the signals that a program handles alone. Decided. Amends D48 and D168.

By D48 and D168, a program with a handler of its own gets a signal twice when
the signal comes while rline reads. The hail session wrote on 2026-12-27 that
the traps of its shell ran twice for 80 of 100 SIGINT from another process,
where bash runs a trap once. Two more things went wrong in hail. The terminal
stayed out of raw mode until the end of the line, also after a SIGTERM that
hail ignores. And SIGTTIN and SIGTTOU were no longer ignored after the first
line, because rline had caught them. The maintainer agreed to the option on
2026-12-29.

1. `WithHandledSignals(handled func(sig os.Signal) bool)` names the signals
   that the program handles. rline does not catch a signal for which `handled`
   returns true, and nothing changes for the others. Without the option,
   nothing changes at all.
2. rline asks `handled` each time that raw mode or the read of a password
   starts, so the answer can change between two lines, as `trap` changes it.
3. The program gets such a signal once, and rline goes on with the read. A
   signal that the program ignores stays ignored.
4. rline does not put the terminal back for such a signal. A program that ends
   on one must call `Close` first.
5. The option does nothing on Windows and with `WithTerminal`, because rline
   catches no signal there.

`catch` in `tty_posix.go` holds the rule. It gives `signal.Notify` one signal
at a time, because `signal.Notify` with no signal catches every signal. Seven
cases of `TestSignalsReachTheProgram` hold the points.

## Open questions for the maintainer

The first eight came from the old plan, in its words. The rest were found
while this document was written.

The maintainer answered most of them on 2026-10-30:

- The first is answered by D55: rline adopts terminfo.
- The second is answered by D39, the fourth by D53, and the fifth by D41 to
  D50, where vi's modes arrived.
- The sixth and the seventh are answered by D54: the log is a `log/slog`
  handler.
- The ninth is answered: the maintainer accepted every decision that was
  Proposed.
- The thirteenth is answered by D60.
- The tenth is answered: D21 stands. readline 8.3 creates a new history
  file 0600 under any umask, as D21 does, and leaves the mode of a file
  that exists. The library and bash were both measured.
- The eighth is answered by D61, and the twelfth by D62.
- The eleventh is answered by D156: the maintainer chose on 2026-12-04 to
  measure each grapheme cluster with go-runewidth, as tblfmt does, with a
  method on Terminal for a host that sums the code points. D158 builds it.
- The third is answered by D160: the maintainer chose on 2026-12-05 to clone
  isocline and pin commit `8d6dc1e`.
- The fourteenth is answered by D103, and the fifteenth by D102. Both
  came from D99 and D101 on 2026-11-30, and the maintainer answered them on
  that day.
- The sixteenth is answered by D111: the maintainer chose option A on
  2026-11-30.
- The eighteenth is answered by D127, and the nineteenth by D128. The
  maintainer chose every recommendation of both on 2026-12-01.
- The seventeenth is answered by D126. The maintainer chose every
  recommendation of it on 2026-12-01.
- The twentieth is answered by D132. The maintainer chose on 2026-12-01 to
  keep the row of horizontal-scroll-mode one column narrower than the terminal
  after a resize.
- The twenty-first is answered by D143. The maintainer chose on 2026-12-03
  that the keys stop at the newline in one row, as in bash.
- The twenty-second is answered by D148. The maintainer chose on 2026-12-03
  that the history keeps only finished lines, where bash also keeps the rows
  of a line that goes on.
- The twenty-third is answered by D157: the maintainer chose every
  recommendation on 2026-12-04. D159 builds it.

First, does `rline` adopt `github.com/xo/terminfo`? isocline contains no
terminfo code. `term.c` reads the `TERM`, `COLORTERM`, `NO_COLOR`,
`WT_SESSION`, `ITERM_SESSION_ID` and `VSCODE_PID` variables to pick a color
palette. terminfo is therefore new work, not saved work.

Second, does `rline` adopt `github.com/xo/inputrc`? isocline never reads an
inputrc file, because it carries fixed key bindings. inputrc is a new feature.
D39 answers this one: yes.

Third, how does `isocline/` reach another host? It is a separate git
repository, so this repository ignores it for now.

Fourth, should the cursor be a bar rather than a box, and who decides? The
maintainer asked for an option, and the facts are gathered here so that the
answer does not have to start from nothing.

The sequence is DECSCUSR, `CSI Ps SP q`, with a literal space before the q.
Taken from terminfo rather than from memory: `Ss=\E[%p1%d q`. The values are
0 and 1 blinking block, 2 steady block, 3 blinking underline, 4 steady
underline, 5 blinking bar, 6 steady bar, the last two being xterm's
extension. xterm, tmux, kitty, foot, wezterm, vte and alacritty advertise the
capability; screen, the Linux console, vt100 and rxvt-unicode do not. A
terminal that does not know the sequence swallows it, so emitting it is safe,
but it cannot be relied on to work.

Restoring it is the part with a trap in it. The obvious answer is terminfo's
`Se`, and `Se` is wrong here: xterm, tmux, kitty and wezterm all give
`\E[2 q`, which is steady block rather than whatever the person had. A
library that set a bar and then restored with `Se` would leave a block behind
on the terminal of someone who had chosen a bar, which is the maintainer's own
setup. `foot` gives `\E[ q` instead, an empty parameter meaning the configured
default, and that is the behaviour wanted — but xterm's own ctlseqs
documents 0 as blinking block rather than as a reset, so there is no sequence
that reliably means "put it back". The honest design touches the cursor only
when a caller asks, and says in the option's documentation that it cannot be
perfectly undone.

The harder finding is that the behaviour the maintainer described is not a
setting at all, which is the fifth question below.

Fifth, does `rline` grow vi modes? This is the maintainer's, and it is what
the cursor question turned into rather than a separate idea.

A bar in insert mode and a box in normal mode is not a cursor setting. It is
two modes, and there are none here: isocline carries fixed emacs-style
bindings and this is a faithful port of them, so rline is always in what vi
would call insert. Nothing in the port refuses modes; nothing in it expects
them either. The key dispatch is one switch over a key code in
`handleKey`, with no notion of a mode to dispatch differently under.

It is a real feature rather than a rename, and it reaches into three things
at once: the dispatch, the cursor shape above, and the second question above
about inputrc, which is where a person would expect to configure `set
editing-mode vi` if that ever arrives. Worth deciding as one thing rather
than three.

Sixth, what type does the logger take? `WithLogger` takes an `io.Writer` and
writes a line per exchange, escaped so a person can read it. That is the
shape isocline's own recording had and it is enough to replay a session, but
it is not what a program embedding this would want: a Go program has
`log/slog`, and a writer cannot carry a level, a field or a handler. Changing
it is the maintainer's, and it is why the option was named for a logger rather
than for a log.

Seventh, how does a logger stop recording? [USQL.md](USQL.md) has a password
reaching the session log on every system without a no-echo terminal. The fix
is not in the password code, which is already careful; it is that nothing can
ask `sessionLog` to stop for a moment. Whatever answers the sixth question
should answer this one, because a handler with levels and fields has somewhere
to put "not this" and an `io.Writer` does not.

Eighth, can a caller ask what is attached? `SetCompleter` and
`SetHighlighter` are write-only, so a program cannot tell "no completer" from
"a completer that found nothing", and neither can a test. Inside, the two are
already distinct — `completer == nil` short-circuits before anything is
generated — so this is about what the API exposes rather than about what the
port knows.

It is not hypothetical. usql issue 478 was exactly this: three lines that
reinstall the completer after connecting were dropped, completion silently
returned nothing for about ten months across three databases and two
platforms, and no suite noticed because an empty candidate list is what "there
is nothing to complete here" also looks like. See TESTING.md.

`WithContinue` belongs to the same question, from the other side. Its
parameter is the only one that does not name the field it sets, because the
field is `isIncomplete` and the option is `WithContinue`, and the two are
opposites: the function answers true when the line is *not* finished. Both
names are held for the review of how a caller accumulates lines, where the
whole callback is likely to change shape anyway.

Ninth, which proposed decisions stand? Each decision marked `Proposed` above
was made without a record that the maintainer chose it: D6, D7, D8, D9, D11,
D18, D20, D21, D23, D26, D28, D29, D30, D31, D32, D33, D34 and D35. D19 was
confirmed on 2026-10-11. Each one that
the maintainer confirms changes to `Decided`. Each one that the maintainer
rejects gets a new decision that amends it.

Tenth, is the history file created 0600, or left to the umask? D10 is the
maintainer's call to leave the mode to the umask until the history is
rewritten. D21 set 0600 a day later, and the history does not say that the
maintainer changed the call. The code does D21. The comment above
`history.save` and the departure in [PORT.md](PORT.md) say D10. One of them is
wrong, and the answer decides which.

Eleventh, how does rline measure the three kinds of character on which
go-runewidth and the C table disagree? These are the Hangul Jamo vowels and
final consonants, the tag characters inside a flag emoji, and the UTF-16
surrogate halves. "The width table" in [PORT.md](PORT.md) says that none is
settled. The surrogate halves cannot reach the editor, so two of them
matter.

Twelfth, does rline support Windows consoles older than Windows 10? D9 drops
them, because they cannot read escape sequences. Keeping them means porting
the 400 lines of console emulation in `term.c`.

Thirteenth, does the cross-vet loop keep all 47 pairs on every push? Gemini
and DeepSeek think it is too much. The loop caught two real faults that a
check of three systems did not. [TESTING.md](TESTING.md) records both sides
and says that the choice is the maintainer's.

Fourteenth, does `ReadLine` keep a line of one character? It adds no line
shorter than two characters, as isocline does. bash keeps such a line, such
as `w`. D101 says that with no `history.control` every line goes into the
history, as in bash with `HISTCONTROL` unset, and D99 keeps the rule of two
characters, because nothing asked to change it. Backlog item 96 waits on
the answer.

Fifteenth, does `editor.vi` also come before `editor.bindings`? The request
of 2026-11-30 put the line `set editing-mode vi` after the bindings. A
binding with no keymap then goes to the keymap of the mode that the inputrc
file of the user chose, which is emacs unless the file says vi. hail D27
says that a binding goes to the keymap of vi mode when `editor.vi` is on,
and hail binds it there today. So the config module puts the line in front
of the bindings too, and after them, and both hold (D101). Backlog item 97
waits on the answer.

Sixteenth, how does the line hold a byte from a terminal that does not
send UTF-8? D111 gives three options for backlog item 83, and recommends
option A, where each byte is one character when the terminal does not
send UTF-8. Each option changes the QUTF-8 format, so nothing is built.

Seventeenth, how does rline draw with horizontal-scroll-mode? D126 holds
what bash 5.3 does and eight choices: how the mode turns on, hints, the
numbered menu, highlighting, the row prompts, the wrap mark, the color of
the marks and a resize. Each has a recommendation. Backlog item 126 waits
on the answer.

Eighteenth, how does a completer say that a completion names a directory?
D127 recommends a field `Mode fs.FileMode` on `Candidate`, and asks two
more choices about a link to a directory and a typed `/`. Backlog item
127 waits on the answer.

Nineteenth, what shape does the API take that tells a highlighter what
changed? D128 recommends the method `LineStyle.Edit`, a range that rline
finds by a compare, the old text in place of rows and columns, and an edit
that runs on from the line before. Backlog item 27 waits on the answer.

Twentieth, does the row of horizontal-scroll-mode take every column of the
terminal after a resize, as bash 5.3 does? bash uses one column less than
the terminal until the first resize, and every column after it, so the `>`
goes in the last column. rline keeps one column less, as bash does on a
dumb terminal, because a terminal that wraps at once after its last column
moves the cursor to the next row there. D126 holds what bash did, and
backlog item 138 waits on the answer.

Twenty-first, what does the row show in one row when the cursor goes back
before a newline that Enter put in because the line goes on? bash finishes
the line at Enter, and no key goes back to it: Backspace and Left ring the
bell at the start of the new row. In rline the rows are one line (D46), and
the screen cannot show the row above the cursor again. Until the maintainer
decides, the row holds the whole line from its start, with ^J for each
newline, as before D139. One choice is to keep this. Another is that the row
shows the row of the line that the cursor is in, with its own prompt. A third
is that the keys stop at the newline in one row, as in bash. D139 holds what
bash did, and backlog item 157 waits on the answer.

Twenty-second, does rline put in its history the rows of a line that goes
on, while the line is read, as bash does? bash puts each line that it reads
in its history at once, also a line that is not finished. So in the row
after PS2, previous-history finds the line before the newline first, M-.
takes its last word, and C-r finds it. rline puts a line in its history when
`ReadLine` returns it, so the history keys in the row find only finished
lines. D113 makes bash the oracle, but this is what bash, the shell, does
with its history, and not what readline does. readline's manual leaves it
to the program that calls readline to put a line in the history, with
add_history. bash also joins the lines of the entry in its own way, which depends on the
grammar of the shell. One choice is to keep the history as it is. Another
is that the history walk of a row finds the rows before it as one entry
first, as the text up to the newline. D143 holds what bash did, and backlog
item 159 waits on the answer.

Twenty-third, how does rline keep its history file when two sessions use
it, and does it hint from the history? Today the session that saves last
writes its own list over the lines of the other. D157 gives three options
for the file, a list of its own on Windows, and the options for a hint from
the history, and recommends option B: an append under a lock after each
line, as bash appends. Backlog items 11 and 56 wait on the answer.
