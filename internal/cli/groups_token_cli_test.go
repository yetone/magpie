package cli

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/groupshare"
	"github.com/yetone/magpie/internal/provider"
)

// `magpie group token <id>` prints a share's management token, or writes
// it to a new file only its owner reads; `magpie group import -` on another
// computer takes it from stdin and never as an argument, picks the group
// it belongs to when there is no doubt, and says so when there is. Then an
// update that would go over the other computer's is refused until
// --replace, and `--auto on` takes the other's instead.
func TestGroupTokenCLI(t *testing.T) {
	const id = "abcdefghijkl"
	secretPart := strings.Repeat("cli-canary-", 4)[:43]
	tok := "mgs_" + id + "_" + secretPart
	version := 1
	var share map[string]any
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		send := func(code int, v map[string]any) {
			w.WriteHeader(code)
			_ = json.NewEncoder(w).Encode(v)
		}
		out := map[string]any{"id": id, "url": "http://" + r.Host + "/g/" + id}
		if r.Method == http.MethodGet && r.URL.Path == "/api/groups" { // versions
			send(200, map[string]any{"groups": []any{map[string]any{"id": id, "version": version}}})
			return
		}
		switch r.Method {
		case http.MethodPost:
			_ = json.NewDecoder(r.Body).Decode(&share)
			out["token"] = secretPart
			out["version"] = version
			send(201, out)
		case http.MethodPut:
			var in map[string]any
			_ = json.NewDecoder(r.Body).Decode(&in)
			if in["base"] != float64(version) {
				send(409, map[string]any{"error": "newer", "version": version})
				return
			}
			share = in
			version++
			out["version"] = version
			send(200, out)
		default:
			for _, k := range []string{"title", "description", "author", "public", "group"} {
				out[k] = share[k]
			}
			out["version"], out["yours"] = version, r.Header.Get("Authorization") == "Bearer "+secretPart
			send(200, out)
		}
	}))
	t.Cleanup(site.Close)
	t.Setenv("MAGPIE_SHARE_SITE", site.URL)
	run := func(args ...string) (string, error) {
		t.Helper()
		if f := strayFlag(append([]string{"group"}, args...)); f != "" {
			t.Fatalf("group %v: %s is refused as unknown", args, f)
		}
		out, err := stdoutOf(t, func() error { return groupCmd(append([]string{"group"}, args...)) })
		if args[0] != "token" && (strings.Contains(out, secretPart) || err != nil && strings.Contains(err.Error(), secretPart)) {
			t.Fatalf("%s repeats the token", args[0])
		}
		return out, err
	}
	typed := func(text string, args ...string) (string, error) {
		t.Helper()
		f := filepath.Join(t.TempDir(), "in")
		if err := os.WriteFile(f, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		in, err := os.Open(f)
		if err != nil {
			t.Fatal(err)
		}
		defer in.Close()
		old, buf := os.Stdin, stdinBuf
		os.Stdin, stdinBuf = in, nil
		defer func() { os.Stdin, stdinBuf = old, buf }()
		return run(args...)
	}
	fast := provider.Group{ID: "fast", Name: "Fast", Members: []string{"a/m", "b/gpt-5.5"}, Routing: provider.Ordered}

	groupsHome(t)
	if err := provider.SaveGroup(fast); err != nil {
		t.Fatal(err)
	}
	if _, err := run("token", "fast"); err == nil {
		t.Fatal("a group that isn't shared has a token")
	}
	if _, err := run("share", "fast"); err != nil {
		t.Fatal(err)
	}
	if out, err := run("token", "fast"); err != nil || out != tok+"\n" {
		t.Fatalf("the token alone on stdout: %v", err)
	}
	file := filepath.Join(t.TempDir(), "token")
	if out, err := run("token", "fast", "--out", file); err != nil || out != "" {
		t.Fatalf("--out: %v, %d bytes on stdout", err, len(out))
	}
	if b, _ := os.ReadFile(file); string(b) != tok+"\n" {
		t.Fatal("--out wrote something else")
	}
	if fi, _ := os.Stat(file); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("--out is %v, want 0600", fi.Mode())
	}
	if _, err := run("token", "fast", "--out", file); err == nil {
		t.Fatal("--out wrote over a file")
	}
	mac := map[string]string{}
	for _, k := range []string{"HOME", "USERPROFILE", "XDG_CONFIG_HOME", "XDG_CACHE_HOME"} {
		mac[k] = os.Getenv(k)
	}

	groupsHome(t)
	if err := provider.SaveGroup(provider.Group{ID: "fast", Name: "Other", Members: []string{"a/only-a"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	before := fmt.Sprintf("%+v", provider.Groups())
	if _, err := run("import", tok); err == nil || !strings.Contains(err.Error(), "history") {
		t.Fatalf("the token as an argument: %v", err)
	}
	if _, err := run("import", tok, "--to", "fast"); err == nil || !strings.Contains(err.Error(), "history") {
		t.Fatalf("the token as an argument: %v", err)
	}
	if _, err := typed(tok, "import", "-"); err == nil || !strings.Contains(err.Error(), "--to fast") || !strings.Contains(err.Error(), "--add") {
		t.Fatalf("a group with the share's id and another content: %v", err)
	}
	if _, err := typed(`{"magpie":"routing-group"}`, "import", "-", "--add"); err == nil || !strings.Contains(err.Error(), "management token") {
		t.Fatalf("--add with no token: %v", err)
	}
	if len(groupshare.Shared()) != 0 || fmt.Sprintf("%+v", provider.Groups()) != before {
		t.Fatal("a refused import changed something")
	}
	// that group's: the site's version isn't what it came from
	if out, err := typed(tok+"\n", "import", "--to", "fast"); err != nil || !strings.Contains(out, site.URL+"/g/"+id) {
		t.Fatalf("--to: %v %q", err, out)
	}
	if _, err := run("share", "fast"); err == nil || !strings.Contains(err.Error(), "--over fast") || !strings.Contains(err.Error(), "--replace") || version != 1 {
		t.Fatalf("an update of another content: %v, version %d", err, version)
	}
	if out, err := run("share", "fast", "--replace"); err != nil || version != 2 || !strings.Contains(out, "version 2") {
		t.Fatalf("--replace: %v %q", err, out)
	}

	// a computer with neither: added from the share, and updated from it
	groupsHome(t)
	if out, err := typed(tok, "import", "-"); err != nil || !strings.Contains(out, "added") || len(groupshare.Shared()) != 1 {
		t.Fatalf("import -: %v %q", err, out)
	}
	var added string
	for added = range groupshare.Shared() {
	}
	if _, err := run("share", added); err != nil || version != 3 {
		t.Fatalf("its update: %v, version %d", err, version)
	}

	for k, v := range mac {
		t.Setenv(k, v)
	}
	if _, err := run("share", "fast"); err == nil || !strings.Contains(err.Error(), "from another computer") || version != 3 {
		t.Fatalf("the first computer's update of version 1: %v, version %d", err, version)
	}

	// --auto on takes it, and says so; off leaves the next to be reviewed
	for _, bad := range [][]string{{"--auto"}, {"--auto", "yes"}, {"--auto", "--help"}} {
		if _, err := run(append([]string{"share", "fast"}, bad...)...); err == nil || groupshare.Shared()["fast"].Auto {
			t.Fatalf("%v: %v", bad, err)
		}
	}
	first := func() string {
		g, _, _ := provider.FindGroup(provider.GroupPrefix + "fast")
		return strings.Join(g.Members, " ")
	}
	if first() != "a/m b/gpt-5.5" {
		t.Fatalf("taken with nobody asked: %s", first())
	}
	if out, err := run("share", "fast", "--auto", "on"); err != nil || !strings.Contains(out, "took version 3") || first() != "a/only-a" || !groupshare.Shared()["fast"].Auto {
		t.Fatalf("--auto on: %v %q, %s", err, out, first())
	}
	if out, err := run("share", "fast", "--auto", "off"); err != nil || out == "" || groupshare.Shared()["fast"].Auto {
		t.Fatalf("--auto off: %v %q", err, out)
	}
}
