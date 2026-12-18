package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Ask is one value a member types into a window on this computer.
type Ask struct {
	Title string
	Text  string
	// Hidden shows dots instead of what is typed.
	Hidden bool
}

// windowWait is how long one window stays open with nobody answering it.
const windowWait = 5 * time.Minute

var (
	errWindowCancelled = errors.New("the window was cancelled, so nothing was stored")
	errWindowTimeout   = errors.New("nobody answered the window, so nothing was stored")
)

// noWindowError says this computer cannot show one, and what works instead.
type noWindowError struct{ why string }

func (e *noWindowError) Error() string {
	return "no password window can open here: " + e.why + ". The value has to be typed on the member's own computer with a desktop: offer to store it there, with this workspace open; until then check lists it as missing. Never take it in the chat"
}

// macWindow takes its texts as arguments, so nothing a workspace file says is
// ever read as AppleScript.
const macWindow = `on run argv
	activate
	set {theTitle, theText, isHidden, theWait} to {item 1 of argv, item 2 of argv, item 3 of argv, (item 4 of argv) as integer}
	if isHidden is "yes" then
		set r to display dialog theText default answer "" with title theTitle buttons {"Cancel", "Store"} default button "Store" cancel button "Cancel" giving up after theWait with hidden answer
	else
		set r to display dialog theText default answer "" with title theTitle buttons {"Cancel", "Store"} default button "Store" cancel button "Cancel" giving up after theWait
	end if
	if gave up of r then return "T"
	return "V" & text returned of r
end run`

// winWindow reads its texts from the environment for the same reason.
const winWindow = `$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = New-Object System.Text.UTF8Encoding $false
Add-Type -AssemblyName System.Windows.Forms
Add-Type -AssemblyName System.Drawing
$f = New-Object System.Windows.Forms.Form
$f.Text = $env:CC_WINDOW_TITLE
$f.ClientSize = New-Object System.Drawing.Size 420, 170
$f.FormBorderStyle = 'FixedDialog'
$f.StartPosition = 'CenterScreen'
$f.MaximizeBox = $false
$f.MinimizeBox = $false
$f.TopMost = $true
$l = New-Object System.Windows.Forms.Label
$l.Text = $env:CC_WINDOW_TEXT
$l.UseMnemonic = $false
$l.SetBounds(12, 12, 396, 76)
$t = New-Object System.Windows.Forms.TextBox
$t.SetBounds(12, 94, 396, 24)
$t.UseSystemPasswordChar = ($env:CC_WINDOW_HIDDEN -eq 'yes')
$ok = New-Object System.Windows.Forms.Button
$ok.Text = 'Store'
$ok.DialogResult = 'OK'
$ok.SetBounds(242, 130, 80, 28)
$no = New-Object System.Windows.Forms.Button
$no.Text = 'Cancel'
$no.DialogResult = 'Cancel'
$no.SetBounds(328, 130, 80, 28)
$f.Controls.AddRange(@($l, $t, $ok, $no))
$f.AcceptButton = $ok
$f.CancelButton = $no
$f.Add_Shown({ $f.Activate(); $t.Focus() })
if ($f.ShowDialog() -ne 'OK') { exit 1 }
[Console]::Out.Write('V' + $t.Text)`

// windowCommand is the command that shows the window on one system. It holds
// no secret: the value comes back on its output, which only this process reads.
func windowCommand(goos string, getenv func(string) string, look func(string) (string, error), a Ask) (bin string, args, env []string, err error) {
	hidden := "no"
	if a.Hidden {
		hidden = "yes"
	}
	if getenv("SSH_CONNECTION") != "" || getenv("SSH_TTY") != "" {
		return "", nil, nil, &noWindowError{"this is a remote session, and the window would open on the other computer"}
	}
	switch goos {
	case "darwin":
		return "/usr/bin/osascript", []string{"-e", macWindow, a.Title, a.Text, hidden, fmt.Sprint(int(windowWait.Seconds()))}, nil, nil
	case "windows":
		root := getenv("SystemRoot")
		if root == "" {
			root = `C:\Windows`
		}
		return filepath.Join(root, "System32", "WindowsPowerShell", "v1.0", "powershell.exe"),
			[]string{"-NoProfile", "-NonInteractive", "-STA", "-Command", winWindow},
			[]string{"CC_WINDOW_TITLE=" + a.Title, "CC_WINDOW_TEXT=" + a.Text, "CC_WINDOW_HIDDEN=" + hidden}, nil
	}
	if getenv("DISPLAY") == "" && getenv("WAYLAND_DISPLAY") == "" {
		return "", nil, nil, &noWindowError{"this session has no desktop"}
	}
	if p, err := look("zenity"); err == nil {
		args := []string{"--entry", "--title=" + a.Title, "--text=" + plainMarkup.Replace(a.Text), "--ok-label=Store"}
		if a.Hidden {
			args = append(args, "--hide-text")
		}
		return p, args, nil, nil
	}
	if p, err := look("kdialog"); err == nil {
		kind := "--inputbox"
		if a.Hidden {
			kind = "--password"
		}
		return p, []string{"--title", a.Title, kind, a.Text}, nil, nil
	}
	return "", nil, nil, &noWindowError{"it needs zenity or kdialog, and neither is installed"}
}

// plainMarkup keeps zenity from reading a text as markup.
var plainMarkup = strings.NewReplacer("&", "and", "<", "(", ">", ")")

// openWindow asks for one value in a window and returns what was typed. An
// error never repeats what the window printed.
func openWindow(ctx context.Context, getenv func(string) string, a Ask) (string, error) {
	bin, args, env, err := windowCommand(runtime.GOOS, getenv, exec.LookPath, a)
	if err != nil {
		return "", err
	}
	ctx, stop := context.WithTimeout(ctx, windowWait+5*time.Second)
	defer stop()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = append(cmd.Environ(), env...)
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	err = cmd.Run()
	return windowAnswer(runtime.GOOS, out.String(), errs.String(), ctx.Err() != nil, err)
}

// windowAnswer reads how the window ended.
func windowAnswer(goos, out, errs string, timedOut bool, err error) (string, error) {
	marked := goos == "darwin" || goos == "windows"
	out = strings.TrimRight(out, "\r\n")
	var exit *exec.ExitError
	switch {
	case timedOut || err == nil && goos == "darwin" && out == "T":
		return "", errWindowTimeout
	case err == nil && marked:
		v, ok := strings.CutPrefix(out, "V")
		if !ok {
			return "", &noWindowError{"it closed without an answer"}
		}
		return v, nil
	case err == nil:
		return out, nil
	case goos == "darwin" && strings.Contains(errs, "(-128)"):
		return "", errWindowCancelled
	case goos == "darwin" || !errors.As(err, &exit):
		return "", &noWindowError{"the system did not show it"}
	case exit.ExitCode() == 1 && strings.TrimSpace(errs) == "", exit.ExitCode() == 1 && goos != "windows" && !strings.Contains(errs, "display"):
		return "", errWindowCancelled
	}
	return "", &noWindowError{"the system did not show it"}
}
