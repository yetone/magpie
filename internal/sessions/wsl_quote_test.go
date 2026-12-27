package sessions

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"unicode"
	"unicode/utf16"

	"github.com/yetone/magpie/internal/proc"
)

// With MAGPIE_SESSIONS_ARGS set, the test binary stands in for wsl.exe: it
// writes the arguments it was given to that file.
func init() {
	if f := os.Getenv("MAGPIE_SESSIONS_ARGS"); f != "" {
		b, _ := json.Marshal(os.Args[1:])
		if os.WriteFile(f, b, 0o600) != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
}

// Linux folders a session may have been in: each name is one PowerShell,
// wsl.exe or sh could take for more than a name.
var oddFolders = []string{
	`a" -e sh -c "touch RAN`,
	`a b\`,
	`a" 'b' $(touch RAN) * ;touch RAN;\0101 %s`,
	"a’;touch RAN;‘",
	"it's",
	"a\"\nb",
	`a\'; touch RAN #`,
	"a\x03touch RAN\rb",
}

// The folder of a WSL session's line is no argument of wsl.exe's where
// PowerShell would cut it up.
func TestWSLResumeFolder(t *testing.T) {
	for _, c := range []struct{ cwd, want string }{
		{"/work/a b", `wsl.exe -d 'U' --cd '/work/a b' -e sh -lc 'exec ${SHELL:-sh} -lic ''run'''`},
		{"/work/a’b", `wsl.exe -d 'U' --cd '/work/a’’b' -e sh -lc 'exec ${SHELL:-sh} -lic ''run'''`},
		{`/work/a"b`, `wsl.exe -d 'U' -e sh -lc 'IFS=; set -f; cd $(printf %b ''/work/a\0042b'') && exec ${SHELL:-sh} -lic ''run'''`},
		{`/work/a\`, `wsl.exe -d 'U' -e sh -lc 'IFS=; set -f; cd $(printf %b ''/work/a\0134'') && exec ${SHELL:-sh} -lic ''run'''`},
		{"/work/a\x03b", `wsl.exe -d 'U' -e sh -lc 'IFS=; set -f; cd $(printf %b ''/work/a\0003b'') && exec ${SHELL:-sh} -lic ''run'''`},
		{"", `wsl.exe -d 'U' -e sh -lc 'exec ${SHELL:-sh} -lic ''run'''`},
	} {
		if got := wslResume("U", c.cwd, "run"); got != c.want {
			t.Errorf("%q:\n got %s\nwant %s", c.cwd, got, c.want)
		}
	}
}

// The distro's sh goes into the folder and runs nothing of its name.
func TestWSLResumeGoesThere(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the distro's side of the line")
	}
	for _, name := range oddFolders {
		root, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		cwd := filepath.Join(root, "w", name)
		if err := os.MkdirAll(cwd, 0o755); err != nil {
			t.Fatal(err)
		}
		line := wslResume("U", cwd, "pwd > "+filepath.Join(root, "at"))
		_, script, _ := strings.Cut(line, " -e sh -lc '")
		script = strings.ReplaceAll(strings.TrimSuffix(script, "'"), "''", "'")
		cmd := proc.Command("/bin/sh", "-c", script)
		cmd.Dir, cmd.Env = root, append(os.Environ(), "SHELL=/bin/sh")
		if _, dir, ok := strings.Cut(line, " --cd "); ok && dir != "" {
			cmd.Dir = cwd // wsl.exe goes there itself
		}
		out, err := cmd.CombinedOutput()
		if b, _ := os.ReadFile(filepath.Join(root, "at")); err != nil || string(b) != cwd+"\n" {
			t.Errorf("%q: in %q (%v %s)", name, b, err, out)
		}
		for _, d := range []string{root, filepath.Dir(cwd), cwd} {
			if _, err := os.Stat(filepath.Join(d, "RAN")); err == nil {
				t.Errorf("%q: ran its name", name)
			}
		}
	}
}

// Windows PowerShell hands wsl.exe the arguments the line means, whatever
// the folder is called.
func TestWSLResumeInPowerShell(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("PowerShell's side of the line")
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ps := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	for _, name := range oddFolders {
		cwd := "/work/" + name
		line := wslResume("U", cwd, "claude --resume 1")
		f := filepath.Join(t.TempDir(), "args")
		u := utf16.Encode([]rune("& " + proc.PowerShellQuote(self) + strings.TrimPrefix(line, "wsl.exe")))
		b := make([]byte, 2*len(u))
		for i, c := range u {
			binary.LittleEndian.PutUint16(b[2*i:], c)
		}
		cmd := proc.Command(ps, "-NoLogo", "-NonInteractive", "-NoProfile", "-EncodedCommand", base64.StdEncoding.EncodeToString(b))
		cmd.Env = append(os.Environ(), "MAGPIE_SESSIONS_ARGS="+f)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%q: %v %s", name, err, out)
		}
		want := []string{"-d", "U", "--cd", cwd, "-e", "sh", "-lc", "exec ${SHELL:-sh} -lic 'claude --resume 1'"}
		if strings.Contains(cwd, `"`) || strings.HasSuffix(cwd, `\`) || strings.ContainsFunc(cwd, unicode.IsControl) {
			want = []string{"-d", "U", "-e", "sh", "-lc", "IFS=; set -f; cd $(printf %b '" + printfEscaped(cwd) + "') && exec ${SHELL:-sh} -lic 'claude --resume 1'"}
		}
		var got []string
		raw, _ := os.ReadFile(f)
		if json.Unmarshal(raw, &got); !slices.Equal(got, want) {
			t.Errorf("%q:\n got %q\nwant %q", name, got, want)
		}
	}
}
