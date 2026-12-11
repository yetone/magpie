package provider

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// A ChatGPT account's requests name the system as Codex CLI on it would.
// On Linux, every magpie in Docker among them, magpie said "Linux
// <kernel release>; arm64", which no Codex says: Codex names the
// distribution and its version from /etc/os-release and the machine as
// uname -m does (os_info), so a Codex in magpie's Debian 13 image says
// "Debian 13.0.0; aarch64" (visamzh on X).
func TestCodexSystemAsCodexNamesIt(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "etc"), 0o755)
	release := func(s string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, "etc", "os-release"), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	oldRoot, oldRun := codexRoot, codexRun
	t.Cleanup(func() { codexRoot, codexRun = oldRoot, oldRun })
	codexRoot = root
	machine := ""
	codexRun = func(name string, args ...string) string {
		switch name + " " + strings.Join(args, " ") {
		case "uname -m":
			return machine
		case "uname -r":
			return "6.12.48+deb13-arm64"
		case "sw_vers -productVersion":
			return "26.6"
		case "cmd /c ver":
			return "Microsoft Windows [Version 10.0.26100.4652]"
		}
		return ""
	}
	// magpie's image, Debian 13 (debian:13-slim's os-release)
	debian := `PRETTY_NAME="Debian GNU/Linux 13 (trixie)"
NAME="Debian GNU/Linux"
VERSION_ID="13"
VERSION="13 (trixie)"
VERSION_CODENAME=trixie
DEBIAN_VERSION_FULL=13.1
ID=debian
`
	for _, c := range []struct {
		name, release, machine, goarch, system, arch string
	}{
		{"Docker on arm64", debian, "aarch64", "arm64", "Debian 13.0.0", "aarch64"},
		{"Docker on amd64", debian, "x86_64", "amd64", "Debian 13.0.0", "x86_64"},
		{"uname missing", debian, "", "arm64", "Debian 13.0.0", "aarch64"},
		{"Ubuntu", "NAME=\"Ubuntu\"\nVERSION_ID=\"24.04\"\nID=ubuntu\nID_LIKE=debian\n", "x86_64", "amd64", "Ubuntu 24.4.0", "x86_64"},
		{"Alpine", "NAME=\"Alpine Linux\"\nID=alpine\nVERSION_ID=3.22.1\n", "x86_64", "amd64", "Alpine Linux 3.22.1", "x86_64"},
		{"no version", "NAME=\"Arch Linux\"\nID=arch\nBUILD_ID=rolling\n", "x86_64", "amd64", "Arch Linux Unknown", "x86_64"},
		{"unknown distribution", "NAME=\"Synology DSM\"\nID=dsm\nVERSION_ID=7.2\n", "x86_64", "amd64", "Linux Unknown", "x86_64"},
		{"no os-release", "", "x86_64", "amd64", "Linux Unknown", "x86_64"},
	} {
		release(c.release)
		machine = c.machine
		system, arch := codexSystem("linux", c.goarch)
		if system != c.system || arch != c.arch {
			t.Errorf("%s: (%s; %s), Codex says (%s; %s)", c.name, system, arch, c.system, c.arch)
		}
	}

	// a Raspberry Pi's Debian is Raspberry Pi OS to os_info
	release(debian)
	os.WriteFile(filepath.Join(root, "etc", "rpi-issue"), []byte("Raspberry Pi reference\n"), 0o644)
	if system, _ := codexSystem("linux", "arm64"); system != "Raspberry Pi OS 13.0.0" {
		t.Errorf("Raspberry Pi: %s", system)
	}

	// macOS and Windows as before
	if system, arch := codexSystem("darwin", "arm64"); system != "Mac OS 26.6.0" || arch != "arm64" {
		t.Errorf("macOS: (%s; %s)", system, arch)
	}
	if system, arch := codexSystem("windows", "amd64"); system != "Windows 10.0.26100" || arch != "x86_64" {
		t.Errorf("Windows: (%s; %s)", system, arch)
	}
}

// On a Linux machine the User-Agent names the distribution, never the
// kernel's release, and the machine uname names, as Codex CLI there does.
func TestCodexUserAgentOnThisLinux(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux only")
	}
	ua := codexUserAgent("0.170.0")
	if kernel := codexRun("uname", "-r"); kernel != "" && strings.Contains(ua, versionRE.FindString(kernel)+";") {
		t.Errorf("%q names the kernel %s", ua, kernel)
	}
	if m := codexRun("uname", "-m"); m != "" && !strings.Contains(ua, "; "+m+") ") {
		t.Errorf("%q doesn't name the machine %s", ua, m)
	}
	if want := codexLinuxOS("/"); !strings.HasPrefix(ua, "codex_cli_rs/0.170.0 ("+want+"; ") {
		t.Errorf("%q, want the system %q", ua, want)
	}
}
