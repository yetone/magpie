//go:build linux && cgo && gtk3 && !nogui

package gui

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestPagesFollowDesktopScheme builds testdata/desktopscheme_probe.c with
// the code the app runs (desktopscheme_gtk3.h) and opens a real WebKitGTK
// page while the settings portal's color-scheme changes, as GNOME's dark
// style switch does (HandyWote1 on X). The page's prefers-color-scheme
// goes dark and light with it, as it changes too, and with no preference
// GTK's own setting (the user's settings.ini) decides again. It needs a
// display (Xvfb, or a Wayland compositor, will do).
func TestPagesFollowDesktopScheme(t *testing.T) {
	if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		t.Skip("needs a display")
	}
	flags, err := exec.Command("pkg-config", "--cflags", "--libs", "gtk+-3.0", "webkit2gtk-4.1").Output()
	if err != nil {
		t.Skip("no GTK 3 / WebKitGTK 4.1 headers:", err)
	}
	here, _ := filepath.Abs(".")
	bin := filepath.Join(t.TempDir(), "probe")
	args := append([]string{"testdata/desktopscheme_probe.c", "-DMAGPIE_PREFER_DARK", "-I" + here, "-o", bin}, strings.Fields(string(flags))...)
	if out, err := exec.Command("cc", args...).CombinedOutput(); err != nil {
		t.Fatalf("build probe: %v\n%s", err, out)
	}
	for _, c := range []struct {
		name    string
		ownDark bool // settings.ini's gtk-application-prefer-dark-theme
		steps   []string
	}{
		{"dark, then light", false, []string{"1:dark", "2:light", "1:dark"}},
		{"no preference keeps GTK's light", false, []string{"0:light", "1:dark", "0:light"}},
		{"no preference keeps the user's dark", true, []string{"0:dark", "2:light", "0:dark"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			home := t.TempDir()
			conf := filepath.Join(home, ".config")
			if c.ownDark {
				if err := os.MkdirAll(filepath.Join(conf, "gtk-3.0"), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(conf, "gtk-3.0", "settings.ini"), []byte("[Settings]\ngtk-application-prefer-dark-theme=1\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, bin, c.steps...)
			env := []string{"HOME=" + home, "XDG_CONFIG_HOME=" + conf,
				"XDG_CACHE_HOME=" + filepath.Join(home, ".cache"), "XDG_DATA_HOME=" + filepath.Join(home, ".local/share"),
				"GSETTINGS_BACKEND=memory", "WEBKIT_DISABLE_COMPOSITING_MODE=1", "GTK_THEME="}
			// the display and how to reach it; GTK's own settings stay
			// the sandbox's
			passed := []string{"DISPLAY", "XAUTHORITY", "WAYLAND_DISPLAY", "XDG_RUNTIME_DIR", "PATH", "DBUS_SESSION_BUS_ADDRESS", "GDK_BACKEND"}
			for _, kv := range os.Environ() {
				if k, _, _ := strings.Cut(kv, "="); slices.Contains(passed, k) {
					env = append(env, kv)
				}
			}
			cmd.Env = env
			out, err := cmd.CombinedOutput()
			t.Logf("%s", out)
			if err != nil {
				t.Fatalf("probe: %v", err)
			}
			for _, s := range c.steps {
				want := strings.SplitN(s, ":", 2)[1]
				if !strings.Contains(string(out), "step "+s+" read "+want+"\n") {
					t.Errorf("step %s: the page didn't read %s", s, want)
				}
			}
		})
	}
}
