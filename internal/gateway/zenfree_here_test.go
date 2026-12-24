package gateway

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// zenPlaceSent is what one of Zen's free models, or a paid one of Go's, is
// sent for a caller at from: its system message and its headers.
type zenPlaceSent struct {
	sys  string
	h    http.Header
	body string
}

func zenPlaceGateway(t *testing.T) func(from, path, body string, header ...string) zenPlaceSent {
	t.Helper()
	for _, k := range []string{"XDG_CONFIG_HOME", "XDG_CACHE_HOME"} {
		t.Setenv(k, t.TempDir())
	}
	for _, p := range []provider.Provider{
		{ID: "zen", Name: "Zen", Key: "public", Chat: "https://opencode.ai/zen/v1", Responses: "https://opencode.ai/zen/v1",
			Anthropic: "https://opencode.ai/zen", Models: []string{"mimo-v2.6-flash-free"}},
		{ID: "go", Name: "Go", Key: "k", Chat: "https://opencode.ai/zen/go/v1", Models: []string{"glm-5.3"}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	var got []zenPlaceSent
	s := New()
	s.client = &http.Client{Transport: countTransport(func(r *http.Request) (*http.Response, error) {
		raw, _ := io.ReadAll(r.Body)
		r.Body.Close()
		var m map[string]any
		_ = json.Unmarshal(provider.OpenCodePlain(r.Header, raw), &m)
		got = append(got, zenPlaceSent{systemText(m), r.Header.Clone(), string(provider.OpenCodePlain(r.Header, raw))})
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}},
			Body: io.NopCloser(strings.NewReader(chatSSE("hi", "", "")))}, nil
	})}
	n := 0
	return func(from, path, body string, header ...string) zenPlaceSent {
		t.Helper()
		got = nil
		// each a conversation of its own, also from another test's: they are
		// told apart by their opening
		n++
		body = strings.Replace(body, `"hi"`, `"hi `+t.Name()+` `+strconv.Itoa(n)+`"`, 1)
		req := httptest.NewRequest("POST", path, strings.NewReader(body))
		req.RemoteAddr = from
		req.Header.Set("Content-Type", "application/json")
		for i := 0; i+1 < len(header); i += 2 {
			req.Header.Set(header[i], header[i+1])
		}
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != 200 || len(got) != 1 {
			t.Fatalf("%s from %s: %d %s (%d sent)", path, from, rec.Code, rec.Body, len(got))
		}
		return got[0]
	}
}

// repoHere is a folder of a git repository with a remote on this computer,
// below its root.
func repoHere(t *testing.T) (root, dir string) {
	t.Helper()
	root, _ = filepath.EvalSymlinks(t.TempDir())
	root = filepath.Join(root, "proj")
	dir = filepath.Join(root, "pkg")
	for _, d := range []string{filepath.Join(root, ".git"), dir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, ".git", "config"), []byte("[remote \"origin\"]\n\turl = https://example.test/a/b.git\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return root, dir
}

// zenPlaceBodies are an agent's request on each protocol, env said as the
// agents of that protocol say it.
var zenPlaceBodies = []struct {
	name, path string
	body       func(env string) string
}{
	{"chat", "/v1/chat/completions", func(env string) string {
		return `{"model":"zen/mimo-v2.6-flash-free","messages":[{"role":"system","content":` + quoted("You help."+env) + `},{"role":"user","content":"hi"}]}`
	}},
	{"messages", "/v1/messages", func(env string) string {
		return `{"model":"zen/mimo-v2.6-flash-free","max_tokens":10,"system":` + quoted("You help."+env) + `,"messages":[{"role":"user","content":"hi"}]}`
	}},
	{"messages, in a reminder", "/v1/messages", func(env string) string {
		return `{"model":"zen/mimo-v2.6-flash-free","max_tokens":10,"system":"You help.","messages":[{"role":"user","content":` + quoted("<system-reminder>\n# Environment"+env+"\n</system-reminder>") + `}]}`
	}},
	{"responses", "/v1/responses", func(env string) string {
		return `{"model":"zen/mimo-v2.6-flash-free","instructions":` + quoted("You help."+env) + `,"input":[{"role":"user","content":"hi"}]}`
	}},
}

// A caller on this computer is served as before: its folder's repository
// and remote are read here, one that names none is in the home folder, and
// the system is this computer's.
func TestZenFreeCallerHereAsBefore(t *testing.T) {
	ownAndWSL(t)
	send := zenPlaceGateway(t)
	root, dir := repoHere(t)
	home, _ := os.UserHomeDir()
	self, _ := usage.Computer()
	// the whole request, to hold against another build's of the same test
	log := func(name string, got zenPlaceSent) {
		body := strings.NewReplacer(root, "ROOT", home, "HOME").Replace(got.body)
		t.Logf("sent %s: project %s, body %x", name, got.h.Get("x-opencode-project"), sha1.Sum([]byte(body)))
	}
	remote := sha1.Sum([]byte("git-remote:example.test/a/b"))
	for _, c := range []struct {
		name, from string
		header     []string
	}{
		{"loopback", "127.0.0.1:51000", nil},
		{"IPv6 loopback", "[::1]:51000", nil},
		{"its own network address", "192.168.50.7:51000", nil},
		{"a WSL distro's address", "172.28.85.4:51000", nil},
		{"a magpie here", "127.0.0.1:51000", []string{"User-Agent", "magpie/1", AgentHeader, "opencode", ViaHeader, "here", ViaIDHeader, self}},
	} {
		for _, b := range zenPlaceBodies {
			// what it says of a repository and its system isn't taken: they
			// are looked up here
			got := send(c.from, b.path, b.body("\n - Primary working directory: "+dir+"\n - Is a git repository: false\n - Platform: freebsd"), c.header...)
			log(c.name+", "+b.name, got)
			block := provider.OpenCodeEnvironment(dir)
			if !strings.Contains(got.sys, block) || !strings.Contains(block, "  Workspace root folder: "+root+"\n  Is directory a git repo: yes\n") {
				t.Errorf("%s, %s: want\n%s\nin %q", c.name, b.name, block, got.sys[max(strings.Index(got.sys, "<env>"), 0):])
			}
			if p := got.h.Get("x-opencode-project"); p != hex.EncodeToString(remote[:]) {
				t.Errorf("%s, %s: project %q", c.name, b.name, p)
			}
			got = send(c.from, b.path, b.body("\n - Primary working directory: ~/proj"), c.header...)
			log(c.name+", "+b.name+", under ~", got)
			if !strings.Contains(got.sys, provider.OpenCodeEnvironment("~/proj")) || got.h.Get("x-opencode-project") != provider.OpenCodeProject("~/proj") {
				t.Errorf("%s, %s, under ~: project %q in %q", c.name, b.name, got.h.Get("x-opencode-project"), got.sys[max(strings.Index(got.sys, "<env>"), 0):])
			}
			got = send(c.from, b.path, b.body(""), c.header...)
			log(c.name+", "+b.name+", no folder named", got)
			if !strings.Contains(got.sys, provider.OpenCodeEnvironment("")) || got.h.Get("x-opencode-project") != provider.OpenCodeProject("") {
				t.Errorf("%s, %s, no folder named: project %q in %q", c.name, b.name, got.h.Get("x-opencode-project"), got.sys[max(strings.Index(got.sys, "<env>"), 0):])
			}
			got = send(c.from, b.path, b.body("\nYour working directory is "+dir+"."), c.header...)
			log(c.name+", "+b.name+", in words", got)
			if !strings.Contains(got.sys, provider.OpenCodeEnvironment("")) || got.h.Get("x-opencode-project") != provider.OpenCodeProject("") {
				t.Errorf("%s, %s, in words: project %q in %q", c.name, b.name, got.h.Get("x-opencode-project"), got.sys[max(strings.Index(got.sys, "<env>"), 0):])
			}
		}
	}
}
