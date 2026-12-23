package gateway

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/proc"
)

// showDesktopNotification delivers a real OS notification without shell
// interpolation. Tests may swap runDesktopNotifyCommand.
var runDesktopNotifyCommand = func(ctx context.Context, name string, args ...string) error {
	cmd := proc.CommandContext(ctx, name, args...)
	return cmd.Run()
}

// ShowDesktopOSNotification delivers a native OS notification without shell
// interpolation.
func ShowDesktopOSNotification(title, body string) error {
	return showOSNotification(title, body)
}

func showOSNotification(title, body string) error {
	title = strings.TrimSpace(title)
	body = strings.TrimSpace(body)
	if title == "" && body == "" {
		return errors.New("notification title or body is required")
	}
	if len(title) > 256 {
		title = title[:256]
	}
	if len(body) > 1024 {
		body = body[:1024]
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	switch runtime.GOOS {
	case "darwin":
		script := `on run argv
display notification (item 2 of argv) with title (item 1 of argv)
end run`
		return runDesktopNotifyCommand(ctx, "/usr/bin/osascript", "-e", script, "--", title, body)
	case "linux":
		bin, err := proc.LookPath("notify-send")
		if err != nil {
			return err
		}
		return runDesktopNotifyCommand(ctx, bin, "--", title, body)
	case "windows":
		ps := `Add-Type -AssemblyName System.Windows.Forms; $n = New-Object System.Windows.Forms.NotifyIcon; $n.Icon = [System.Drawing.SystemIcons]::Information; $n.BalloonTipTitle = $args[0]; $n.BalloonTipText = $args[1]; $n.Visible = $true; $n.ShowBalloonTip(4000); Start-Sleep -Milliseconds 4200; $n.Dispose()`
		return runDesktopNotifyCommand(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", ps, title, body)
	default:
		return errors.New("notifications unavailable on " + runtime.GOOS)
	}
}
