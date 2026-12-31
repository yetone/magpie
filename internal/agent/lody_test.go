package agent

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/settings"
)

func TestLodyLink(t *testing.T) {
	for _, base := range []string{"http://127.0.0.1:3425", "http://localhost:4567", "http://[::1]:4567"} {
		t.Run(base, func(t *testing.T) {
			u, err := url.Parse(LodyLink(base))
			if err != nil {
				t.Fatal(err)
			}
			if u.Scheme != "lody" || u.Host != "provider" || u.Path != "/import" || u.Query().Get("v") != "1" || len(u.Query()) != 2 {
				t.Fatalf("invalid import URL: %s", u)
			}
			data, err := base64.RawURLEncoding.DecodeString(u.Query().Get("data"))
			if err != nil {
				t.Fatal(err)
			}
			var got map[string]any
			if err := json.Unmarshal(data, &got); err != nil {
				t.Fatal(err)
			}
			want := map[string]any{
				"kind": "custom", "id": "magpie", "name": "Magpie",
				"auth": map[string]any{"method": "apiKey", "apiKey": "magpie-lody"},
				"endpoints": []any{
					map[string]any{"protocol": "anthropic-messages", "baseUrl": base, "targets": []any{"claude-code"}, "modelsUrl": base + "/v1/models"},
					map[string]any{"protocol": "openai-responses", "baseUrl": base + "/v1", "targets": []any{"codex"}, "modelsUrl": base + "/v1/models"},
					map[string]any{"protocol": "openai-chat", "baseUrl": base + "/v1", "targets": []any{"pi", "dsh", "kimi-code", "grok", "bub"}, "modelsUrl": base + "/v1/models"},
				},
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("wrong Lody envelope: %s", data)
			}
			if LodyLink(base+"/") != LodyLink(base) {
				t.Fatal("trailing slash changed the endpoint")
			}
		})
	}
	for raw, canonical := range map[string]string{"http://localhost:80": "http://localhost", "http://127.0.0.1:03425": "http://127.0.0.1:3425"} {
		if LodyLink(raw) != LodyLink(canonical) {
			t.Errorf("%s must use canonical origin %s", raw, canonical)
		}
	}
	for _, base := range []string{"", "https://127.0.0.1:3425", "http://192.168.1.2:3425", "http://example.com", "http://127.0.0.1.evil.test", "http://user:secret@127.0.0.1", "http://127.0.0.1/v1", "http://localhost?token=secret", "http://localhost#fragment", "http://localhost?", "http://localhost:0", "http://localhost:65536", "http://localhost:", "http://::1"} {
		if got := LodyLink(base); got != "" {
			t.Errorf("unsupported gateway %q generated %s", base, got)
		}
	}
}

func TestLodyDetectionAndRegistration(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	t.Setenv("APPDATA", filepath.Join(home, "config"))
	a := lody(home)
	if a.Detected() {
		t.Fatal("detected Lody in an empty home")
	}
	for _, name := range []string{".lody", ".lody-oss"} {
		dir := filepath.Join(home, name)
		// a bare folder of that name another tool made isn't Lody
		if err := os.MkdirAll(filepath.Join(dir, "bin"), 0700); err != nil {
			t.Fatal(err)
		}
		if a.Detected() {
			t.Fatalf("a %s without Lody's own entries counted as Lody", name)
		}
		for _, m := range lodyMarks {
			if err := os.WriteFile(filepath.Join(dir, m), nil, 0600); err != nil {
				t.Fatal(err)
			}
			if !a.Detected() {
				t.Fatalf("missed %s with %s", name, m)
			}
			if err := os.Remove(filepath.Join(dir, m)); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.RemoveAll(dir); err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range lodyNames {
		dir := filepath.Join(cfg, name)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if !a.Detected() {
			t.Fatalf("missed Lody's data folder %s", dir)
		}
		if err := os.Remove(dir); err != nil {
			t.Fatal(err)
		}
	}
	if a.Detected() {
		t.Fatal("still detected after its folders went")
	}
	if a.Added != nil || len(a.Fields) != 0 || a.Sync != nil || a.Unwire != nil {
		t.Fatal("import adapter must not infer status or edit Lody settings")
	}
	for _, a := range All() {
		if a.ID == "lody" {
			if a.Import == nil || a.Name != "Lody" || a.Icon != "lody" {
				t.Fatalf("bad registered adapter: %+v", a)
			}
			return
		}
	}
	t.Fatal("Lody missing from Agents")
}

// A Lody.app is Lody's only with its bundle id (ai.lody.desktop on the
// real app) or a plist that says nothing; another vendor's Lody.app isn't.
func TestLodyBundle(t *testing.T) {
	plist := func(id string) string {
		return `<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>CFBundleIdentifier</key><string>` + id + `</string></dict></plist>`
	}
	for _, c := range []struct {
		name, plist string
		want        bool
	}{
		{"Lody", plist("ai.lody.desktop"), true},
		{"Lody Nightly", plist("ai.lody.desktop.nightly"), true},
		{"Lody", "bplist00", true},
		{"Lody", plist("com.example.lody"), false},
		{"Lody", plist("ai.lodyx.desktop"), false},
		{"Lodyssey", plist("ai.lody.desktop"), false},
	} {
		dir := t.TempDir()
		contents := filepath.Join(dir, c.name+".app", "Contents")
		if err := os.MkdirAll(contents, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(contents, "Info.plist"), []byte(c.plist), 0600); err != nil {
			t.Fatal(err)
		}
		if got := lodyBundle([]string{dir}); got != c.want {
			t.Errorf("%s.app with %q: %v, want %v", c.name, c.plist, got, c.want)
		}
	}
	if lodyBundle([]string{t.TempDir()}) {
		t.Error("no bundle counted as Lody")
	}
}

// Lody's link carries only the public magpie-lody token and a loopback
// gateway, with LAN sharing on too; with MAGPIE_ADDR pinned beyond
// loopback, where that token is turned away, there is no link at all
// rather than one carrying the LAN key.
func TestLodyLinkCarriesNoSecret(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("MAGPIE_ADDR", "")
	if err := access.ConfigureLAN(true, false); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { access.ConfigureLAN(false, false) })
	lan := access.LANSecret()
	if !strings.HasPrefix(lan, access.Prefix) {
		t.Fatalf("LAN key %q", lan)
	}
	link := LodyLink(gateway.URL())
	if link == "" {
		t.Fatalf("no link for the loopback gateway %s", gateway.URL())
	}
	u, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	data, err := base64.RawURLEncoding.DecodeString(u.Query().Get("data"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(link, lan) || strings.Contains(string(data), lan) {
		t.Fatalf("the LAN key went into Lody's link: %s", data)
	}
	var got struct {
		Auth struct {
			APIKey string `json:"apiKey"`
		} `json:"auth"`
		Endpoints []struct {
			BaseURL   string `json:"baseUrl"`
			ModelsURL string `json:"modelsUrl"`
		} `json:"endpoints"`
	}
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got.Auth.APIKey != gateway.TokenFor("lody") || got.Auth.APIKey != "magpie-lody" {
		t.Fatalf("key %q, want magpie-lody", got.Auth.APIKey)
	}
	if len(got.Endpoints) == 0 {
		t.Fatal("no endpoints")
	}
	for _, e := range got.Endpoints {
		for _, s := range []string{e.BaseURL, e.ModelsURL} {
			p, err := url.Parse(s)
			if err != nil || p.Scheme != "http" || !loopbackHost(p.Hostname()) {
				t.Fatalf("endpoint %q is not loopback", s)
			}
		}
	}
	for addr, want := range map[string]bool{"172.23.80.1:3425": false, "192.168.1.2:3425": false, "0.0.0.0:3425": true, "127.0.0.1:4567": true, "[::1]:4567": true} {
		t.Setenv("MAGPIE_ADDR", addr)
		gw := gateway.URL()
		if got := LodyLink(gw) != ""; got != want {
			t.Errorf("MAGPIE_ADDR %s (%s): link %v, want %v", addr, gw, got, want)
		}
	}
}

func loopbackHost(h string) bool {
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

// Lody on Linux is run with its import link as its desktop entry says.
// Its AppImage makes itself the default only for ai.lody.stable://, so
// lody:// reaches it only through a desktop database that nothing builds
// without update-desktop-database, and xdg-open turned the link away
// while Lody ran (Atlas, 10-25: "failed to open uri"). The entries are
// the ones Lody 0.108.1 writes: its AppImage's, with the path quoted and
// --no-sandbox kept, and its .deb's.
func TestOpenLodyRunsItsDesktopEntry(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	data := filepath.Join(home, "data")
	sys := filepath.Join(home, "sys")
	t.Setenv("XDG_DATA_HOME", data)
	t.Setenv("XDG_DATA_DIRS", sys)
	oldOS, oldStart, oldBin := lodyGOOS, startLody, lodyBin
	t.Cleanup(func() { lodyGOOS, startLody, lodyBin = oldOS, oldStart, oldBin })
	lodyGOOS = "linux"
	lodyBin = func() string { return "" }
	var ran []string
	startErr := error(nil)
	startLody = func(cmd *exec.Cmd) error {
		if startErr == nil {
			ran = cmd.Args
		}
		return startErr
	}
	var opened string
	open := func(u string) error { opened = u; return nil }
	link := LodyLink("http://127.0.0.1:3425")

	program := func(path string) string {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0755); err != nil {
			t.Fatal(err)
		}
		return path
	}
	entry := func(dir, name, execLine string) string {
		p := filepath.Join(dir, "applications", name)
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
		body := "[Desktop Entry]\nName=Lody\nExec=" + execLine + "\nTerminal=false\nType=Application\nMimeType=x-scheme-handler/ai.lody.stable;x-scheme-handler/lody;\n"
		if err := os.WriteFile(p, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	try := func(want []string) {
		t.Helper()
		ran, opened = nil, ""
		if added, err := OpenLody(link, open); err != nil || added {
			t.Fatalf("added %v, %v: the app was handed the link, and asks there", added, err)
		}
		if want == nil {
			if ran != nil || opened != link {
				t.Fatalf("ran %q and opened %q, want the link opened", ran, opened)
			}
			return
		}
		if !reflect.DeepEqual(ran, want) || opened != "" {
			t.Fatalf("ran %q and opened %q, want %q run", ran, opened, want)
		}
	}

	try(nil) // no Lody entry: opened as before

	appImage := program(filepath.Join(home, "Apps $1", `Lody "x".AppImage`))
	stable := entry(data, "ai.lody.desktop.desktop", `"`+strings.NewReplacer(`\`, `\\`, `"`, `\"`, `$`, `\$`, "`", "\\`", "%", "%%").Replace(appImage)+`" "--no-sandbox" %U`)
	try([]string{appImage, "--no-sandbox", link})

	// the .deb's entry, under XDG_DATA_DIRS, counts only after the user's own
	deb := program(filepath.Join(home, "opt", "Lody", "lodyDesktop"))
	entry(sys, "ai.lody.desktop.desktop", deb+" %U")
	try([]string{appImage, "--no-sandbox", link})
	// an AppImage deleted since Lody wrote its entry runs nothing, and the
	// system's entry of that name doesn't stand in for it
	if err := os.Remove(appImage); err != nil {
		t.Fatal(err)
	}
	try(nil)
	if err := os.Remove(stable); err != nil {
		t.Fatal(err)
	}
	try([]string{deb, link})

	// Nightly's, with an Exec that takes no URL: it goes last
	if err := os.RemoveAll(filepath.Join(sys, "applications")); err != nil {
		t.Fatal(err)
	}
	nightly := program(filepath.Join(home, "nightly", "lody"))
	entry(data, "ai.lody.desktop.nightly.desktop", nightly+" --no-sandbox")
	try([]string{nightly, "--no-sandbox", link})

	// a Lody that won't start: the link is opened as before
	startErr = os.ErrPermission
	try(nil)
	startErr = nil

	// macOS and Windows claim lody:// from Lody's bundle and installer
	for _, goos := range []string{"darwin", "windows"} {
		lodyGOOS = goos
		try(nil)
	}
}

func TestDesktopExec(t *testing.T) {
	sh := "/bin/sh"
	for _, c := range []struct {
		entry string
		want  []string
	}{
		{"[Desktop Entry]\nExec=/bin/sh -c 'x' %U\n", []string{sh, "-c", "'x'", "L"}},
		{"[Desktop Entry]\nExec=\"/bin/sh\" \"100%%\" %u %f %i\n", []string{sh, "100%", "L"}},
		{"[Desktop Action new]\nExec=/bin/false\n[Desktop Entry]\nExec=sh %U\n", []string{sh, "L"}},
		{"[Desktop Entry]\nName=Lody\n", nil},
		{"[Desktop Entry]\nExec=/no/such/lody %U\n", nil},
		{"[Desktop Entry]\nExec=no-such-lody-program %U\n", nil},
	} {
		got := desktopExec(c.entry, "L")
		if len(got) > 0 && got[0] != sh && filepath.Base(got[0]) == "sh" {
			got[0] = sh // sh found on PATH
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%q: %q, want %q", c.entry, got, c.want)
		}
	}
}

// netube99 (X, 12-31): on a server, with Lody's command alone, Add magpie
// said nothing here opens Lody's links. Lody's own agent-config
// import-magpie adds it there, asked for this gateway on its loopback;
// only its own ok counts, and its reason is what is said.
func TestOpenLodyRunsLodysOwnImport(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "data"))
	t.Setenv("XDG_DATA_DIRS", filepath.Join(home, "sys"))
	oldOS, oldStart, oldBin, oldRun := lodyGOOS, startLody, lodyBin, runLody
	t.Cleanup(func() { lodyGOOS, startLody, lodyBin, runLody = oldOS, oldStart, oldBin, oldRun })
	startLody = func(cmd *exec.Cmd) error { t.Errorf("started %q", cmd.Args); return nil }
	link := LodyLink("http://127.0.0.1:3425")
	want := []string{"/srv/lody", "agent-config", "import-magpie", "--gateway", strings.TrimRight(gateway.URL(), "/"), "--json"}
	line := "lody agent-config import-magpie --gateway " + strings.TrimRight(gateway.URL(), "/")
	nothing := &NoLinkHandlerError{App: "Lody", Scheme: "lody"}
	gone := &NoLinkHandlerError{App: "Lody", Scheme: "lody", Exe: "/gone/Lody"}
	noXDGOpen := fmt.Errorf("opening it: %w", &exec.Error{Name: "xdg-open", Err: exec.ErrNotFound})
	const ok = `{"ok":true,"workspaceId":"w","machineId":"m","gatewayUrl":"http://127.0.0.1:3425","providers":[{"target":"codex","status":"added"}],"synced":true}`
	for _, c := range []struct {
		name, goos, bin string
		open            error
		stdout, stderr  string
		exit            error
		ran, opened     bool
		added           bool
		said            string // of a LodyImportError, "-" for none
		err             error  // as open gave it
	}{
		{name: "a server's lody adds it, no link opened", goos: "linux", bin: "/srv/lody", stdout: ok, ran: true, added: true, said: "-"},
		{name: "words before its JSON", goos: "linux", bin: "/srv/lody", stdout: "Checking the daemon…\n" + ok + "\n", ran: true, added: true, said: "-"},
		{name: "its reason is said", goos: "linux", bin: "/srv/lody", stdout: `{"ok":false,"error":"Current machine is offline. Run lody start first."}`, exit: errors.New("exit status 1"), ran: true, said: "Current machine is offline. Run lody start first"},
		{name: "an older lody prints its help and ends well", goos: "linux", bin: "/srv/lody", stdout: "Usage: lody <command>\n", ran: true, said: "this lody has no import-magpie, update it"},
		{name: "an older lody says so on stderr", goos: "linux", bin: "/srv/lody", stderr: "error: unknown command 'import-magpie'\n\n", exit: errors.New("exit status 1"), ran: true, said: "error: unknown command 'import-magpie'"},
		{name: "it can't be run", goos: "linux", bin: "/srv/lody", exit: errors.New("permission denied"), ran: true, said: "permission denied"},
		{name: "a server with no lody found", goos: "linux", open: nothing, opened: true, said: ""},
		{name: "a server with no xdg-open either", goos: "linux", open: noXDGOpen, opened: true, said: ""},
		{name: "macOS opens the link first", goos: "darwin", bin: "/srv/lody", opened: true, said: "-"},
		{name: "macOS with lody's command alone", goos: "darwin", bin: "/srv/lody", open: nothing, stdout: ok, opened: true, ran: true, added: true, said: "-"},
		{name: "Windows with lody's command alone", goos: "windows", bin: "/srv/lody", open: nothing, stdout: ok, opened: true, ran: true, added: true, said: "-"},
		{name: "a Lody that is gone is still named", goos: "darwin", bin: "/srv/lody", open: gone, opened: true, said: "-", err: gone},
	} {
		lodyGOOS = c.goos
		lodyBin = func() string { return c.bin }
		var ran []string
		runLody = func(bin string, args ...string) ([]byte, []byte, error) {
			ran = append([]string{bin}, args...)
			return []byte(c.stdout), []byte(c.stderr), c.exit
		}
		opened := false
		added, err := OpenLody(link, func(string) error { opened = true; return c.open })
		if added != c.added || opened != c.opened || (ran != nil) != c.ran || c.ran && !reflect.DeepEqual(ran, want) {
			t.Errorf("%s: added %v, opened %v, ran %q", c.name, added, opened, ran)
		}
		var why *LodyImportError
		if errors.As(err, &why) != (c.said != "-") {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if why == nil {
			if !errors.Is(err, c.err) {
				t.Errorf("%s: %v, want %v", c.name, err, c.err)
			}
			continue
		}
		if why.Said != c.said || why.Key || why.Command != line || !strings.Contains(why.Error(), line) || !strings.Contains(why.Error(), c.said) {
			t.Errorf("%s: %+v: %v", c.name, why, why)
		}
	}
}

// Lody's import takes no key but the public magpie-lody, so with a key asked
// of this computer's agents its command isn't run, and no key of the user's
// is ever on a command line.
func TestLodyImportNotRunWhereAKeyIsAsked(t *testing.T) {
	syncHome(t)
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("XDG_DATA_DIRS", t.TempDir())
	oldOS, oldBin, oldRun := lodyGOOS, lodyBin, runLody
	t.Cleanup(func() { lodyGOOS, lodyBin, runLody = oldOS, oldBin, oldRun })
	lodyGOOS = "linux"
	lodyBin = func() string { return "/srv/lody" }
	runLody = func(bin string, args ...string) ([]byte, []byte, error) {
		t.Errorf("ran %s %q", bin, args)
		return []byte(`{"ok":true}`), nil, nil
	}
	if err := settings.Save(settings.Settings{LocalKey: true}); err != nil {
		t.Fatal(err)
	}
	if !gateway.KeyHere() {
		t.Fatal("no key is asked here")
	}
	added, err := OpenLody(LodyLink("http://127.0.0.1:3425"), func(string) error { t.Error("opened"); return nil })
	var why *LodyImportError
	if added || !errors.As(err, &why) || !why.Key || !strings.Contains(err.Error(), "key") {
		t.Fatalf("added %v, %v", added, err)
	}
}

// The real command: its answer is read from what it prints, and Lody's own
// install folder is looked in, which a magpie started before the install
// hasn't on its PATH.
func TestLodyImportRunsTheLodyItsInstallerPut(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a shell script stands in for lody")
	}
	home := syncHome(t)
	t.Setenv("PATH", "/usr/bin:/bin")
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "data"))
	t.Setenv("XDG_DATA_DIRS", filepath.Join(home, "sys"))
	bin := filepath.Join(home, ".lody", "rust", "bin", "lody")
	if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
		t.Fatal(err)
	}
	got := filepath.Join(home, "got")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > '"+got+"'\necho '{\"ok\":true,\"providers\":[]}'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	oldOS := lodyGOOS
	t.Cleanup(func() { lodyGOOS = oldOS })
	lodyGOOS = "linux"
	added, err := OpenLody(LodyLink("http://127.0.0.1:3425"), func(string) error { t.Error("opened"); return nil })
	if err != nil || !added {
		t.Fatalf("added %v, %v", added, err)
	}
	b, _ := os.ReadFile(got)
	if want := "agent-config\nimport-magpie\n--gateway\n" + strings.TrimRight(gateway.URL(), "/") + "\n--json\n"; string(b) != want {
		t.Fatalf("lody was run with %q, want %q", b, want)
	}
}
