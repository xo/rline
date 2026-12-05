//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Windows.
//
// The matrix here is hosts first. cmd.exe, pwsh and powershell are shells:
// what draws the screen and encodes the keys is conhost.exe or Windows
// Terminal, and which of those a shell gets depends on how it was launched
// rather than on which shell it is. A readline library owns raw mode and reads
// the console handle itself. What the shell changes is the console modes that
// the library finds when it starts, so each host runs the program from
// cmd.exe and from PowerShell (D60).
//
// Everything is driven through PowerShell, because the pieces needed — bring
// a window to the front, send keys to it, photograph it — are in the .NET
// assemblies that ship with the system, and reaching them from Go directly
// would mean a pile of syscall wrappers for no gain.
//
// It ran on hail-win11 on 2026-12-05, from a scheduled task in the desktop
// session of the user (backlog item 75), in conhost and Windows Terminal,
// each with cmd.exe and with PowerShell. Every key of the sessions reached
// the program through SendKeys. wezterm was not installed there, so its
// entry has never run.

const isWindows = true

// appID is the window title this harness gives its terminals, because a
// window on Windows is found by title rather than by class.
const appID = "rline-uitest"

// platformReady reports whether this machine can run the harness.
func platformReady() error {
	if _, err := exec.LookPath("powershell.exe"); err != nil {
		if _, err := exec.LookPath("pwsh.exe"); err != nil {
			return fmt.Errorf("neither powershell.exe nor pwsh.exe is on the path: %w", err)
		}
	}
	return nil
}

// platformTerminals is the Windows matrix of D60. The hosts are conhost and
// Windows Terminal, and each runs the program from cmd.exe and from
// PowerShell, because the shell sets the console modes that rline then finds.
// The VS Code terminal is in the matrix of D60 and is not here. The module in
// test/ drives ghostty-web, which has the API of xterm.js, the terminal of VS
// Code, in headless Chrome (D151).
func platformTerminals() []Terminal {
	return []Terminal{
		{
			Name: "conhost-cmd", Bin: "conhost.exe", Engine: "conhost",
			Launch: func(c, r int, p Program) ([]string, error) {
				// The legacy host. It is still what a program gets when it is
				// started without Windows Terminal, and it is the one that
				// has historically mishandled DECSCUSR and lacked
				// synchronized output, so it is the interesting half of this
				// row rather than the obsolete half.
				line, err := cmdLine(p)
				if err != nil {
					return nil, err
				}
				inner := fmt.Sprintf("mode con: cols=%d lines=%d & title %s & %s", c, r, appID, line)
				// conhost.exe gives the rest of its command line to cmd.exe as
				// it is, so the line of cmd.exe goes in with no quotes of
				// Go's around it. With them, the program got "$ as one word
				// on hail-win11.
				return startProcess("conhost.exe", "cmd.exe /s /c "+inner), nil
			},
			Stop: closeWindows,
		},
		{
			Name: "conhost-powershell", Bin: "conhost.exe", Engine: "conhost", Needs: []string{"powershell.exe"},
			Launch: func(c, r int, p Program) ([]string, error) {
				inner := fmt.Sprintf("mode con: cols=%d lines=%d; %s", c, r, psLine(p))
				return startProcess("conhost.exe", "powershell.exe -NoProfile -Command "+syscall.EscapeArg(inner)), nil
			},
			Stop: closeWindows,
		},
		{
			Name: "wt-cmd", Bin: "wt.exe", Engine: "Windows Terminal",
			Launch: func(c, r int, p Program) ([]string, error) {
				line, err := cmdLine(p)
				if err != nil {
					return nil, err
				}
				inner := fmt.Sprintf("title %s & %s", appID, line)
				return []string{"wt.exe", "--window", "new",
					"--size", fmt.Sprintf("%d,%d", c, r),
					"--title", appID, "--", "cmd.exe", "/s", "/c", wtEscape(inner)}, nil
			},
			Stop: closeWindows,
		},
		{
			Name: "wt-powershell", Bin: "wt.exe", Engine: "Windows Terminal", Needs: []string{"powershell.exe"},
			Launch: func(c, r int, p Program) ([]string, error) {
				return []string{"wt.exe", "--window", "new",
					"--size", fmt.Sprintf("%d,%d", c, r),
					"--title", appID, "--", "powershell.exe", "-NoProfile", "-Command", wtEscape(psLine(p))}, nil
			},
			Stop: closeWindows,
		},
		{
			// Not run yet: wezterm is not installed on hail-win11.
			Name: "wezterm", Bin: "wezterm.exe", Engine: "wezterm",
			Launch: func(c, r int, p Program) ([]string, error) {
				line, err := cmdLine(p)
				if err != nil {
					return nil, err
				}
				inner := fmt.Sprintf("title %s & %s", appID, line)
				return []string{"wezterm.exe",
					"--config", fmt.Sprintf("initial_cols=%d", c),
					"--config", fmt.Sprintf("initial_rows=%d", r),
					"--config", "cursor_blink_rate=0",
					"start", "--class", appID, "--", "cmd.exe", "/s", "/c", inner}, nil
			},
			GetText: weztermGetText,
		},
	}
}

// startProcess returns a command line of PowerShell that starts file with
// Start-Process, with the command line args after it, and waits until it
// ends.
//
// conhost.exe opens no window when its standard handles are a file: it
// then runs as a pseudo console and writes escape sequences to them. On
// hail-win11 on 2026-12-05 it wrote its title and modes to the .stderr file
// of the run, and the program never started. exec gives every child a
// handle for each of the three, so conhost.exe is started by Start-Process,
// which gives it none.
func startProcess(file, args string) []string {
	script := "Start-Process -Wait -FilePath " + psQuote(file) + " -ArgumentList " + psQuote(args)
	return []string{"powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script}
}

// cmdLine returns a command line of cmd.exe that goes to the directory of p,
// sets its environment, and runs it.
//
// A word that holds a space or a character that cmd.exe reads, such as &,
// goes in double quotes. A word that holds a double quote or a % is
// refused, because cmd.exe has no way to quote either of them that holds
// through the command line of conhost.exe or wt.exe. The paths of a run on
// hail-win11 hold neither. A set command has no space before its &&, because
// cmd.exe keeps such a space as the end of the value.
func cmdLine(p Program) (string, error) {
	var sb strings.Builder
	dir, err := cmdWord(p.Dir)
	if err != nil {
		return "", err
	}
	sb.WriteString("cd /d " + dir + " && ")
	for _, kv := range p.Env {
		w, err := cmdWord(kv)
		if err != nil {
			return "", err
		}
		sb.WriteString("set " + w + "&& ")
	}
	for i, a := range p.Argv {
		w, err := cmdWord(a)
		if err != nil {
			return "", err
		}
		if i > 0 {
			sb.WriteByte(' ')
		}
		sb.WriteString(w)
	}
	return sb.String(), nil
}

// cmdWord returns w as one word of a command line of cmd.exe.
func cmdWord(w string) (string, error) {
	if strings.ContainsAny(w, `"%`) {
		return "", fmt.Errorf("cmd.exe cannot be given %q as one word, because it holds a double quote or a %%", w)
	}
	if w == "" || strings.ContainsAny(w, " \t&|<>^()") {
		return `"` + w + `"`, nil
	}
	return w, nil
}

// psLine returns a command of PowerShell that sets the title of the window,
// goes to the directory of p, sets its environment, and runs it.
func psLine(p Program) string {
	parts := []string{
		"$host.UI.RawUI.WindowTitle = " + psQuote(appID),
		"Set-Location -LiteralPath " + psQuote(p.Dir),
	}
	for _, kv := range p.Env {
		k, v, _ := strings.Cut(kv, "=")
		parts = append(parts, "${env:"+k+"} = "+psQuote(v))
	}
	return strings.Join(append(parts, psCommand(p.Argv)), "; ")
}

// wtEscape escapes each semicolon of a command line for wt.exe. wt.exe reads
// a bare semicolon as the end of one of its own commands, such as new-tab.
func wtEscape(s string) string { return strings.ReplaceAll(s, ";", `\;`) }

// closeWindows asks each window whose title holds appID to close, and
// waits up to five seconds for them to go. The process that the harness
// started is not the one that owns the window: wt.exe gives the window to
// WindowsTerminal.exe and ends, and powershell.exe starts conhost.exe. So
// killing that process leaves the window open.
func closeWindows() {
	_ = pwsh(windowsHelper + `
for ($i = 0; $i -lt 50; $i++) {
    if ([RlineWindows]::Close(` + psQuote(appID) + `) -eq 0) { break }
    Start-Sleep -Milliseconds 100
}
`)
}

// windowsHelper is a script of PowerShell that adds the class RlineWindows.
// Find returns the first window on the screen whose title holds a string,
// and Close asks each such window to close and returns how many there were.
// They read every window, because Get-Process gives one title for each
// process, and WindowsTerminal.exe keeps all of its windows in one process.
const windowsHelper = `
Add-Type @"
using System;
using System.Text;
using System.Runtime.InteropServices;
public static class RlineWindows {
    delegate bool EnumProc(IntPtr h, IntPtr l);
    [DllImport("user32.dll")] static extern bool EnumWindows(EnumProc f, IntPtr l);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)] static extern int GetWindowText(IntPtr h, StringBuilder s, int n);
    [DllImport("user32.dll")] static extern bool IsWindowVisible(IntPtr h);
    [DllImport("user32.dll")] static extern bool PostMessage(IntPtr h, uint m, IntPtr w, IntPtr l);
    static bool Holds(IntPtr h, string part) {
        if (!IsWindowVisible(h)) { return false; }
        StringBuilder sb = new StringBuilder(512);
        GetWindowText(h, sb, 512);
        return sb.ToString().Contains(part);
    }
    public static IntPtr Find(string part) {
        IntPtr found = IntPtr.Zero;
        EnumWindows(delegate (IntPtr h, IntPtr l) {
            if (Holds(h, part)) { found = h; return false; }
            return true;
        }, IntPtr.Zero);
        return found;
    }
    public static int Close(string part) {
        int n = 0;
        EnumWindows(delegate (IntPtr h, IntPtr l) {
            if (Holds(h, part)) {
                PostMessage(h, 0x10, IntPtr.Zero, IntPtr.Zero);
                n++;
            }
            return true;
        }, IntPtr.Zero);
        return n;
    }
}
"@
`

// psCommand returns a PowerShell command that runs cmd, with each word in
// single quotes so that a path with a space in it stays one word.
func psCommand(cmd []string) string {
	words := make([]string, len(cmd))
	for i, w := range cmd {
		words[i] = "'" + strings.ReplaceAll(w, "'", "''") + "'"
	}
	return "& " + strings.Join(words, " ")
}

// focusWindow brings the terminal to the front.
//
// Windows lets a process take the foreground only in some cases, such as
// when it had the last input. The harness runs from a scheduled task, so it
// has none of them, and SetForegroundWindow alone did nothing on
// hail-win11: a toast of the system, "New notification", stayed in front.
// So the script joins the input of the thread of the window in front first,
// and if that is not enough, it presses Alt, so that the last input is its
// own, and lets Alt go after the window came to the front. It tries for up
// to five seconds, because once the desktop came to the front after it.
func focusWindow(t Terminal) error {
	script := windowsHelper + `
$sig = @"
[DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr hWnd);
[DllImport("user32.dll")] public static extern bool BringWindowToTop(IntPtr hWnd);
[DllImport("user32.dll")] public static extern bool ShowWindow(IntPtr hWnd, int nCmdShow);
[DllImport("user32.dll")] public static extern IntPtr GetForegroundWindow();
[DllImport("user32.dll")] public static extern uint GetWindowThreadProcessId(IntPtr hWnd, IntPtr pid);
[DllImport("kernel32.dll")] public static extern uint GetCurrentThreadId();
[DllImport("user32.dll")] public static extern bool AttachThreadInput(uint idAttach, uint idAttachTo, bool fAttach);
[DllImport("user32.dll")] public static extern void keybd_event(byte bVk, byte bScan, uint dwFlags, UIntPtr dwExtraInfo);
"@
$w = Add-Type -MemberDefinition $sig -Name Win -Namespace Native -PassThru
$h = [RlineWindows]::Find(` + psQuote(appID) + `)
if ($h -eq [IntPtr]::Zero) { Write-Error "no window titled ` + appID + `"; exit 1 }
$w::ShowWindow($h, 9) | Out-Null
for ($i = 0; $i -lt 25; $i++) {
    $fg = $w::GetWindowThreadProcessId($w::GetForegroundWindow(), [IntPtr]::Zero)
    $me = $w::GetCurrentThreadId()
    $w::AttachThreadInput($me, $fg, $true) | Out-Null
    $w::BringWindowToTop($h) | Out-Null
    $w::SetForegroundWindow($h) | Out-Null
    $w::AttachThreadInput($me, $fg, $false) | Out-Null
    if ($w::GetForegroundWindow() -ne $h) {
        $w::keybd_event(0x12, 0, 0, [UIntPtr]::Zero)
        $w::SetForegroundWindow($h) | Out-Null
        $w::keybd_event(0x12, 0, 2, [UIntPtr]::Zero)
    }
    Start-Sleep -Milliseconds 200
    if ($w::GetForegroundWindow() -eq $h) { exit 0 }
}
Write-Error "the window titled ` + appID + ` did not come to the front"
exit 1
`
	if err := pwsh(script); err != nil {
		return fmt.Errorf("%s opened but its window could not be brought to the front: %w", t.Name, err)
	}
	time.Sleep(500 * time.Millisecond)
	return nil
}

// ensureFocused refuses to type unless the harness's own window is in front.
//
// The same rule as every other platform. Synthetic keys go to whatever has
// focus, so a harness that does not check will type into whatever the person
// is using, and on this platform that is as easy to do as on the others.
func ensureFocused() error {
	out, err := pwshOut(`
$sig = @"
[DllImport("user32.dll")] public static extern IntPtr GetForegroundWindow();
[DllImport("user32.dll")] public static extern int GetWindowText(IntPtr hWnd, System.Text.StringBuilder t, int n);
"@
$w = Add-Type -MemberDefinition $sig -Name Win2 -Namespace Native -PassThru
$sb = New-Object System.Text.StringBuilder 512
$w::GetWindowText($w::GetForegroundWindow(), $sb, 512) | Out-Null
$sb.ToString()
`)
	if err != nil {
		return fmt.Errorf("cannot tell which window is in front, so refusing to type: %w", err)
	}
	title := strings.TrimSpace(out)
	if !strings.Contains(title, appID) {
		return fmt.Errorf("the window in front is %q rather than the harness's own %q, so refusing to type into it", title, appID)
	}
	return nil
}

// typeText types literal text.
func typeText(s string) error {
	if err := ensureFocused(); err != nil {
		return err
	}
	return sendKeys(escapeSendKeys(s))
}

// typeKey presses a named key.
//
// The sessions name keys the X11 way, so they are translated here. SendKeys
// writes modifiers as prefixes: ^ for control, % for alt, + for shift.
func typeKey(name string) error {
	if err := ensureFocused(); err != nil {
		return err
	}
	parts := strings.Split(name, "+")
	key := parts[len(parts)-1]
	prefix := ""
	for _, m := range parts[:len(parts)-1] {
		switch m {
		case "ctrl":
			prefix += "^"
		case "alt":
			prefix += "%"
		case "shift":
			prefix += "+"
		default:
			return fmt.Errorf("unknown modifier %q", m)
		}
	}
	names := map[string]string{
		"Return": "{ENTER}", "Tab": "{TAB}", "Escape": "{ESC}",
		"BackSpace": "{BACKSPACE}", "Delete": "{DELETE}",
		"Left": "{LEFT}", "Right": "{RIGHT}", "Up": "{UP}", "Down": "{DOWN}",
		"Home": "{HOME}", "End": "{END}", "Prior": "{PGUP}", "Next": "{PGDN}",
	}
	if n, ok := names[key]; ok {
		return sendKeys(prefix + n)
	}
	if len([]rune(key)) == 1 {
		return sendKeys(prefix + escapeSendKeys(key))
	}
	return fmt.Errorf("no SendKeys name for %q", key)
}

// escapeSendKeys quotes the characters SendKeys reads as instructions.
func escapeSendKeys(s string) string {
	r := strings.NewReplacer(
		"{", "{{}", "}", "{}}", "+", "{+}", "^", "{^}", "%", "{%}",
		"~", "{~}", "(", "{(}", ")", "{)}", "[", "{[}", "]", "{]}")
	return r.Replace(s)
}

// sendKeys sends one SendKeys string to the focused window.
func sendKeys(s string) error {
	return pwsh(`[void][System.Reflection.Assembly]::LoadWithPartialName("System.Windows.Forms")
[System.Windows.Forms.SendKeys]::SendWait(` + psQuote(s) + `)`)
}

// resizeWindow resizes the terminal to cols by rows.
//
// In pixels, scaled from the window's current size, because only conhost
// takes a size in characters and it takes it through mode con rather than
// through the window.
func resizeWindow(cols, rows int) error {
	return pwsh(fmt.Sprintf(`
$sig = @"
[DllImport("user32.dll")] public static extern IntPtr GetForegroundWindow();
[DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr hWnd, out System.Drawing.Rectangle r);
[DllImport("user32.dll")] public static extern bool MoveWindow(IntPtr hWnd, int x, int y, int w, int h, bool repaint);
"@
[void][System.Reflection.Assembly]::LoadWithPartialName("System.Drawing")
$w = Add-Type -MemberDefinition $sig -Name Win3 -Namespace Native -PassThru -ReferencedAssemblies System.Drawing
$h = $w::GetForegroundWindow()
$r = New-Object System.Drawing.Rectangle
$w::GetWindowRect($h, [ref]$r) | Out-Null
$width  = ($r.Width  - $r.X) * %d / %d
$height = ($r.Height - $r.Y) * %d / %d
$w::MoveWindow($h, $r.X, $r.Y, [int]$width, [int]$height, $true) | Out-Null
`, cols, winCols, rows, winRows))
}

// screenshot photographs the window in front.
func screenshot(_ Terminal, path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("resolving the screenshot path: %w", err)
	}
	return pwsh(fmt.Sprintf(`
$sig = @"
[DllImport("user32.dll")] public static extern IntPtr GetForegroundWindow();
[DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr hWnd, out System.Drawing.Rectangle r);
"@
[void][System.Reflection.Assembly]::LoadWithPartialName("System.Drawing")
$w = Add-Type -MemberDefinition $sig -Name Win4 -Namespace Native -PassThru -ReferencedAssemblies System.Drawing
$r = New-Object System.Drawing.Rectangle
$w::GetWindowRect($w::GetForegroundWindow(), [ref]$r) | Out-Null
$bmp = New-Object System.Drawing.Bitmap (($r.Width - $r.X), ($r.Height - $r.Y))
$g = [System.Drawing.Graphics]::FromImage($bmp)
$g.CopyFromScreen($r.X, $r.Y, 0, 0, $bmp.Size)
$bmp.Save(%s, [System.Drawing.Imaging.ImageFormat]::Png)
`, psQuote(abs)))
}

// weztermGetText asks wezterm for its screen.
func weztermGetText() (string, error) {
	out, err := exec.Command("wezterm.exe", "cli", "get-text", "--escapes").Output()
	return string(out), err
}

// psQuote returns a PowerShell single-quoted string.
func psQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// pwsh runs a script and discards its output.
func pwsh(script string) error {
	_, err := pwshOut(script)
	return err
}

// pwshOut runs a script and returns what it printed.
func pwshOut(script string) (string, error) {
	shell := "powershell.exe"
	if _, err := exec.LookPath(shell); err != nil {
		shell = "pwsh.exe"
	}
	cmd := exec.Command(shell, "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("%s: %w", shell, err)
	}
	return string(out), nil
}

// setFontSize is accepted and ignored: the terminals here take their font
// from their own settings rather than from a command line.
func setFontSize(int) {}
