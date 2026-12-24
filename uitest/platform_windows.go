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
// the program through SendKeys. wezterm ran there on 2026-12-06, installed
// for that run only (backlog item 194).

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
			Name: "wt-cmd", Bin: "wt.exe", Engine: "Windows Terminal", MinResizeCols: wtMinResizeCols,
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
			Name: "wt-powershell", Bin: "wt.exe", Engine: "Windows Terminal", Needs: []string{"powershell.exe"}, MinResizeCols: wtMinResizeCols,
			Launch: func(c, r int, p Program) ([]string, error) {
				return []string{"wt.exe", "--window", "new",
					"--size", fmt.Sprintf("%d,%d", c, r),
					"--title", appID, "--", "powershell.exe", "-NoProfile", "-Command", wtEscape(psLine(p))}, nil
			},
			Stop: closeWindows,
		},
		{
			// wezterm starts cmd.exe, so the name says so, as the names of
			// the hosts above do. The name also keeps its logs apart from
			// those of wezterm on Linux and macOS, in testdata/wezterm.
			//
			// The harness starts wezterm-gui.exe, and not wezterm.exe.
			// wezterm.exe starts wezterm-gui.exe and ends, so a kill of it
			// left the window open on hail-win11, and the window kept the
			// console of the scheduled task, so the task did not end.
			Name: "wezterm-cmd", Bin: "wezterm-gui.exe", Engine: "wezterm", Needs: []string{"wezterm.exe"},
			Launch: func(c, r int, p Program) ([]string, error) {
				line, err := cmdLine(p)
				if err != nil {
					return nil, err
				}
				inner := fmt.Sprintf("title %s & %s", appID, line)
				return []string{"wezterm-gui.exe",
					"--config", fmt.Sprintf("initial_cols=%d", c),
					"--config", fmt.Sprintf("initial_rows=%d", r),
					"--config", "cursor_blink_rate=0",
					"start", "--class", appID, "--", "cmd.exe", "/s", "/c", inner}, nil
			},
			Setup:   weztermSetup,
			GetText: weztermGetText,
			Stop:    closeWindows,
		},
	}
}

// wtMinResizeCols is the fewest columns that a resize of a window of
// Windows Terminal reaches. On hail-win11 on 2026-12-06, a resize did not
// make the window narrower than 480 pixels, which is 48 columns with its
// font there. So resize-narrow, which asks for 40 columns, and
// resize-multiline, which asks for 45, are skipped in Windows Terminal, as
// the maintainer chose on 2026-12-06. The window opens at fewer columns: the
// sessions that open at 20 columns had 20 there.
const wtMinResizeCols = 48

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
// Titles returns the titles of the windows on the screen, for a message,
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
    public static string Titles() {
        StringBuilder all = new StringBuilder();
        EnumWindows(delegate (IntPtr h, IntPtr l) {
            if (IsWindowVisible(h)) {
                StringBuilder sb = new StringBuilder(512);
                GetWindowText(h, sb, 512);
                if (sb.Length > 0) { all.Append("\"" + sb.ToString() + "\" "); }
            }
            return true;
        }, IntPtr.Zero);
        return all.ToString();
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
if ($h -eq [IntPtr]::Zero) { Write-Error ("no window titled ` + appID + `; the titles of the windows are: " + [RlineWindows]::Titles()); exit 1 }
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

// keyPause is the pause after each character that typeText types.
//
// rline draws nothing while keys wait (D67). SendKeys typed the whole text
// at once, and wezterm on hail-win11 sometimes gave two of the keys to the
// program together, so rline drew once for the two. On 2026-12-06 the log
// of a second run of wezterm-cmd differed in this way from that of the
// first in 4 of 16 sessions, each time at another key. So typeText types
// one character at a time, as wtype does on Linux with its -d.
const keyPause = 40 * time.Millisecond

// typeText types literal text, one character at a time, with keyPause
// after each. A character outside the BMP goes to SendKeys whole, as its
// two halves in UTF-16.
func typeText(s string) error {
	if err := ensureFocused(); err != nil {
		return err
	}
	var sb strings.Builder
	sb.WriteString(`[void][System.Reflection.Assembly]::LoadWithPartialName("System.Windows.Forms")` + "\n")
	for _, r := range s {
		fmt.Fprintf(&sb, "[System.Windows.Forms.SendKeys]::SendWait(%s)\nStart-Sleep -Milliseconds %d\n",
			psQuote(escapeSendKeys(string(r))), keyPause.Milliseconds())
	}
	return pwsh(sb.String())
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
// A window takes a size in pixels, and the session asks for a size in
// cells. The window of Windows Terminal holds a row of tabs, a title bar
// and borders, which are no cells. So a resize that scaled the pixels of
// the whole window made 40 columns into about 45 on hail-win11.
//
// So the script reads the size of the console in cells, from the program
// that the session types into, and changes the size of the window until
// the console has the size that the session asks for. The first guess of
// the size of a cell is the client area of the window divided by its
// cells. The window of conhost holds only cells in its client area, so the
// guess is exact there and the first change reaches the size. A guess from
// the whole window was too large by the frame, so the first change went
// past the size and the second came back: 39 columns and then 40 on
// hail-win11 on 2026-12-06. rline drew the line at each size, and the log
// no longer matched the blessed one. In Windows Terminal the client area
// holds the row of tabs too, so the guess is close. After each change, the
// size of a cell is the change in pixels divided by the change in cells.
// The script tries up to eight times, and fails when the console does not
// reach the size. Windows Terminal does not reach fewer than
// wtMinResizeCols columns, so the sessions that ask for fewer are skipped
// there.
//
// The script reads the console of the program with AttachConsole, so it
// lets its own console go first. It writes its answer to its standard
// output, which is a pipe and not the console. An empty answer means that
// the console reached the size.
func resizeWindow(cols, rows int) error {
	out, err := pwshOut(resizeHelper + fmt.Sprintf(`
$p = Get-Process -Name %s -ErrorAction SilentlyContinue | Select-Object -First 1
if (-not $p) { Write-Output 'no program of the session is running, so the size of its console cannot be read'; exit 0 }
Write-Output ([RlineResize]::Resize([uint32]$p.Id, %d, %d))
`, programNames(), cols, rows))
	if err != nil {
		return fmt.Errorf("resizing the window to %dx%d cells: %w", cols, rows, err)
	}
	if msg := strings.TrimSpace(out); msg != "" {
		return fmt.Errorf("resizing the window to %dx%d cells: %s", cols, rows, msg)
	}
	return nil
}

// programNames returns the names of the processes of the example programs,
// as a list of PowerShell.
func programNames() string {
	var p programs
	examples := p.examples()
	names := make([]string, 0, len(examples))
	for _, e := range examples {
		names = append(names, psQuote(e.name))
	}
	return strings.Join(names, ", ")
}

// resizeHelper is a script of PowerShell that adds the class RlineResize.
// Resize changes the size of the window in front until the console of the
// process pid has cols by rows cells. It returns an empty string when the
// console reached that size, and says what went wrong when it did not.
const resizeHelper = `
Add-Type @"
using System;
using System.Runtime.InteropServices;
using System.Threading;
public static class RlineResize {
    // The structs are public, because Add-Type takes a warning of the
    // compiler as an error, and C# warns of a field that is not public
    // and never set.
    [StructLayout(LayoutKind.Sequential)] public struct Rect { public int Left, Top, Right, Bottom; }
    [StructLayout(LayoutKind.Sequential)] public struct Coord { public short X, Y; }
    [StructLayout(LayoutKind.Sequential)] public struct SmallRect { public short Left, Top, Right, Bottom; }
    [StructLayout(LayoutKind.Sequential)] public struct BufferInfo {
        public Coord Size; public Coord Cursor; public ushort Attributes;
        public SmallRect Window; public Coord MaxSize;
    }
    [DllImport("user32.dll")] static extern IntPtr GetForegroundWindow();
    [DllImport("user32.dll")] static extern bool GetWindowRect(IntPtr h, out Rect r);
    [DllImport("user32.dll")] static extern bool GetClientRect(IntPtr h, out Rect r);
    [DllImport("user32.dll")] static extern bool MoveWindow(IntPtr h, int x, int y, int w, int hh, bool repaint);
    [DllImport("kernel32.dll")] static extern bool FreeConsole();
    [DllImport("kernel32.dll")] static extern bool AttachConsole(uint pid);
    [DllImport("kernel32.dll", CharSet = CharSet.Unicode)] static extern IntPtr CreateFile(string name, uint access, uint share, IntPtr security, uint disposition, uint flags, IntPtr template);
    [DllImport("kernel32.dll")] static extern bool GetConsoleScreenBufferInfo(IntPtr h, out BufferInfo info);
    [DllImport("kernel32.dll")] static extern bool CloseHandle(IntPtr h);

    // Cells reads the size in cells of the console of the process pid. It
    // lets the console go after, and goes back to the console of its
    // parent, the harness.
    static bool Cells(uint pid, out int cols, out int rows) {
        cols = 0; rows = 0;
        FreeConsole();
        bool ok = false;
        if (AttachConsole(pid)) {
            // GENERIC_READ | GENERIC_WRITE, FILE_SHARE_READ | FILE_SHARE_WRITE, OPEN_EXISTING.
            IntPtr h = CreateFile("CONOUT$", 0xC0000000, 3, IntPtr.Zero, 3, 0, IntPtr.Zero);
            if (h != new IntPtr(-1)) {
                BufferInfo bi;
                if (GetConsoleScreenBufferInfo(h, out bi)) {
                    cols = bi.Window.Right - bi.Window.Left + 1;
                    rows = bi.Window.Bottom - bi.Window.Top + 1;
                    ok = true;
                }
                CloseHandle(h);
            }
            FreeConsole();
        }
        AttachConsole(0xFFFFFFFF);
        return ok;
    }

    public static string Resize(uint pid, int cols, int rows) {
        IntPtr h = GetForegroundWindow();
        Rect r;
        int c, n;
        if (!GetWindowRect(h, out r)) { return "the window in front has no size"; }
        if (!Cells(pid, out c, out n)) { return "the console of process " + pid + " cannot be read"; }
        Rect cr;
        if (!GetClientRect(h, out cr)) { return "the window in front has no client area"; }
        double cw = (double)(cr.Right - cr.Left) / c;
        double ch = (double)(cr.Bottom - cr.Top) / n;
        for (int i = 0; i < 8 && (c != cols || n != rows); i++) {
            int w = r.Right - r.Left, hh = r.Bottom - r.Top;
            int nw = w + (int)Math.Round((cols - c) * cw);
            int nh = hh + (int)Math.Round((rows - n) * ch);
            MoveWindow(h, r.Left, r.Top, nw, nh, true);
            Thread.Sleep(300);
            Rect r2;
            int c2, n2;
            if (!GetWindowRect(h, out r2)) { return "the window in front has no size"; }
            if (!Cells(pid, out c2, out n2)) { return "the console of process " + pid + " cannot be read"; }
            int w2 = r2.Right - r2.Left, h2 = r2.Bottom - r2.Top;
            if (c2 != c && w2 != w) { cw = Math.Abs((double)(w2 - w) / (c2 - c)); }
            if (n2 != n && h2 != hh) { ch = Math.Abs((double)(h2 - hh) / (n2 - n)); }
            r = r2; c = c2; n = n2;
        }
        if (c != cols || n != rows) {
            return "the console has " + c + "x" + n + " cells after eight tries";
        }
        return "";
    }
}
"@
`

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

// weztermConfig is the configuration file of wezterm for a run.
//
// wezterm on Windows gives its window the name of the program that runs in
// it, such as rline-demo.exe, and not the title that cmd.exe sets. So the
// harness found no window titled appID on hail-win11, and the file gives
// the window that title.
//
// The OpenGL of hail-win11 is too old for wezterm, which then opened no
// window, and front_end='Software' failed in the same way. So wezterm
// draws with WebGpu. It does not look for a new release, so that no
// notice of one comes to the front, and it closes its window when the
// harness asks, with no question.
//
// The window has no row of tabs and no padding, so that its client area
// holds only cells, as that of conhost does. resizeWindow then guesses the
// size of a cell right, and reaches the size in one change. With the row
// of tabs and the padding, the guess was too large: a resize to 40
// columns went to a narrower width first, and rline drew the line there
// too, at a width that the session did not ask for.
const weztermConfig = `local wezterm = require 'wezterm'
wezterm.on('format-window-title', function() return '` + appID + `' end)
return {
  front_end = 'WebGpu',
  check_for_updates = false,
  window_close_confirmation = 'NeverPrompt',
  enable_tab_bar = false,
  window_padding = { left = 0, right = 0, top = 0, bottom = 0 },
}
`

// weztermSetup writes weztermConfig in the home of the run, and names it
// in the environment of wezterm.
func weztermSetup(home string) ([]string, error) {
	path := filepath.Join(home, "wezterm.lua")
	if err := os.WriteFile(path, []byte(weztermConfig), 0o644); err != nil {
		return nil, fmt.Errorf("writing the configuration of wezterm: %w", err)
	}
	return []string{"WEZTERM_CONFIG_FILE=" + path}, nil
}

// weztermGetText asks wezterm for its screen.
//
// --no-auto-start keeps the client from starting a mux server of its own
// when it finds no window. On Linux such a server ran the login shell of
// the person and stayed until the run ended.
//
// The client finds the window by its socket, which wezterm keeps in
// .local\share\wezterm in the profile of the user, and not in the home of
// the run. On hail-win11 on 2026-12-06, the client looked for the socket of
// a mux server in that folder, found none, and wrote no screen, because
// nothing named the socket of the window (backlog item 204). So the newest
// socket of a window is named, as on Linux.
func weztermGetText() (string, error) {
	cmd := exec.Command("wezterm.exe", "cli", "--no-auto-start", "get-text", "--escapes")
	if profile, err := os.UserHomeDir(); err == nil {
		if sock := weztermSocket(filepath.Join(profile, ".local", "share", "wezterm")); sock != "" {
			cmd.Env = append(os.Environ(), "WEZTERM_UNIX_SOCKET="+sock)
		}
	}
	out, err := cmd.Output()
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

// fitsOnOpen is false: runOne does not resize the window after it opens
// here, and the program starts at once. Only Linux does (backlog item 211).
const fitsOnOpen = false

// fitOpened is never called here, because fitsOnOpen is false.
func fitOpened(int, int) error { return nil }
