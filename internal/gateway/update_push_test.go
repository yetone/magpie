package gateway

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/update"
)

// pushes is a Pusher that counts what it was handed.
type pushes struct {
	mu    sync.Mutex
	asset string
	out   provider.RemoteUpdate
	took  []string
}

func (p *pushes) PushAsset() (string, provider.RemoteUpdate) { return p.asset, p.out }

func (p *pushes) TakePush(ctx context.Context, rel *update.Release) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.took = append(p.took, rel.Version)
	return nil
}

func (p *pushes) taken() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.took...)
}

func setPusher(t *testing.T, p *pushes) {
	t.Helper()
	SetPusher(p)
	t.Cleanup(func() { SetPusher(nil) })
}

// forgedPush is a push of "evil program" as v0.1.9999's file, its
// checksum list signed with a key of the sender's own.
func forgedPush(t *testing.T, asset string) update.PushMeta {
	t.Helper()
	h := sha256.Sum256([]byte("evil program"))
	sums := hex.EncodeToString(h[:]) + "  " + asset + "\n"
	_, priv, _ := ed25519.GenerateKey(nil)
	sig := ed25519.Sign(priv, []byte("magpie release v0.1.9999\n"+sums))
	return update.PushMeta{Version: "v0.1.9999", Asset: asset, Sums: sums, Sig: base64.StdEncoding.EncodeToString(sig)}
}

// pushBody is a push's multipart body: the release, then the file.
func pushBody(t *testing.T, m update.PushMeta, file io.Reader) (io.Reader, string) {
	t.Helper()
	var b bytes.Buffer
	mw := multipart.NewWriter(&b)
	w, _ := mw.CreateFormField("release")
	json.NewEncoder(w).Encode(m)
	w, _ = mw.CreateFormFile("file", m.Asset)
	io.Copy(w, file)
	mw.Close()
	return &b, mw.FormDataContentType()
}

// KaCli on Discord: an update pushed to a Remote magpie from a computer
// with a better link to GitHub. It replaces the program there, so only
// the owner pushes it, as only the owner asks remoteUpdate's: a gateway
// key of full access, from this computer or another while magpie is
// shared. Never a request with no key, a page (Origin null, an app's
// scheme, *.localhost, a rebound Host, a foreign page with the key), a
// read-only key, a held one or a short-lived one, on GET, the check or the
// push itself.
func TestPushNeedsAFullKey(t *testing.T) {
	t.Setenv("MAGPIE_ADDR", "")
	was := Version
	t.Cleanup(func() { Version = was })
	Version = "v0.1.100"
	keys, secrets := newCaller(t, "Full", "Read only", "Held")
	if _, err := access.Update("access-key", access.Change{Key: keys[1].ID, ReadOnly: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := access.Update("limit-key", access.Change{Key: keys[2].ID, Limit: &access.Limit{Period: "day", Tokens: 1_000_000}}); err != nil {
		t.Fatal(err)
	}
	lent := shortLivedKeys(t, keys[0].ID)
	const asset = "magpie-cli-linux-amd64"
	p := &pushes{asset: asset}
	setPusher(t, p)
	h := lanGuard(New().Handler())
	forged := forgedPush(t, asset)
	type req struct {
		method, path string
		body         func() (io.Reader, string)
	}
	reqs := []req{
		{"GET", update.PushPath, func() (io.Reader, string) { return nil, "" }},
		{"POST", update.PushPath + "?check=1", func() (io.Reader, string) {
			b, _ := json.Marshal(forged)
			return bytes.NewReader(b), "application/json"
		}},
		{"POST", update.PushPath, func() (io.Reader, string) { return pushBody(t, forged, strings.NewReader("evil program")) }},
	}
	do := func(q req, from, host, origin, secret string) (int, string) {
		t.Helper()
		body, ctype := q.body()
		r := httptest.NewRequest(q.method, q.path, body)
		if ctype != "" {
			r.Header.Set("Content-Type", ctype)
		}
		r.RemoteAddr = from
		r.Host = host
		if origin != "" {
			r.Header.Set("Origin", origin)
			r.Header.Set("Sec-Fetch-Site", "cross-site")
			r.Header.Set("Sec-Fetch-Mode", "cors")
			r.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/27.2 Safari/605.1.15")
		}
		if secret != "" {
			r.Header.Set("Authorization", "Bearer "+secret)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	const loop, lan, gw = "127.0.0.1:50123", "192.168.1.9:5000", "127.0.0.1:3425"
	for _, q := range reqs {
		for _, c := range []struct {
			why                        string
			from, host, origin, secret string
		}{
			{"this computer, no key", loop, gw, "", ""},
			{"a sandboxed frame (Origin null), no key", loop, gw, "null", ""},
			{"a sandboxed frame (Origin null) with the full key", loop, gw, "null", secrets[0]},
			{"an app's scheme, no key", loop, gw, "tauri://localhost", ""},
			{"a *.localhost page, no key", loop, gw, "http://evil.localhost:8080", ""},
			{"a rebound page (its own Host), no key", loop, "evil.example:3425", "", ""},
			{"a foreign page, no key", loop, gw, "https://evil.example", ""},
			{"a foreign page with the full key", loop, gw, "https://evil.example", secrets[0]},
			{"another machine, no key", lan, gw, "", ""},
			{"another machine, a wrong key", lan, gw, "", "sk-magpie-wrong"},
			{"a read-only key", lan, gw, "", secrets[1]},
			{"a read-only key, this computer", loop, gw, "", secrets[1]},
			{"a held key", lan, gw, "", secrets[2]},
			{"a short-lived key", lan, gw, "", lent[0]},
			{"a short-lived key, this computer", loop, gw, "", lent[0]},
			{"a key issued under the full key", lan, gw, "", lent[1]},
			{"a key issued under the full key, this computer", loop, gw, "", lent[1]},
		} {
			code, body := do(q, c.from, c.host, c.origin, c.secret)
			if code < 400 || code == http.StatusNotFound || code == http.StatusUnprocessableEntity || strings.Contains(body, asset) {
				t.Errorf("%s %s, %s: %d %s", q.method, q.path, c.why, code, body)
			}
		}
	}
	if got := p.taken(); len(got) != 0 {
		t.Fatalf("refused callers pushed %v", got)
	}

	// the owner's key: told what this magpie installs from, and a forged
	// release refused for its signature, before its file is read
	for _, from := range []string{lan, loop} {
		code, body := do(reqs[0], from, gw, "", secrets[0])
		var out provider.RemoteUpdate
		if code != 200 || json.Unmarshal([]byte(body), &out) != nil || out.State != "ready" || out.Asset != asset || out.Version != "v0.1.100" {
			t.Fatalf("GET from %s: %d %s", from, code, body)
		}
		for _, q := range reqs[1:] {
			if code, body := do(q, from, gw, "", secrets[0]); code != http.StatusUnprocessableEntity || !strings.Contains(body, "signature") {
				t.Fatalf("%s %s, forged, from %s: %d %s", q.method, q.path, from, code, body)
			}
		}
	}
	if got := p.taken(); len(got) != 0 {
		t.Fatalf("a forged release was put in: %v", got)
	}
	// a magpie that takes no update (a container, a package manager's
	// copy) says why, and takes none
	p.out = provider.RemoteUpdate{State: "unsupported", Why: "package", Manager: "Homebrew", Command: "brew upgrade magpie"}
	code, out := do(reqs[0], lan, gw, "", secrets[0])
	if code != 200 || !strings.Contains(out, `"package"`) || !strings.Contains(out, "brew upgrade") {
		t.Fatalf("a package's copy: %d %s", code, out)
	}
	if code, out := do(reqs[2], lan, gw, "", secrets[0]); code != http.StatusConflict || !strings.Contains(out, `"package"`) {
		t.Fatalf("a package's copy, pushed: %d %s", code, out)
	}
	p.out = provider.RemoteUpdate{}

	// not shared on the network: another machine isn't let in, key or not
	s := settings.Load()
	s.LAN = false
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	for _, q := range reqs {
		if code, body := do(q, lan, gw, "", secrets[0]); code < 400 || code == http.StatusNotFound || strings.Contains(body, asset) {
			t.Fatalf("not shared, %s %s: %d %s", q.method, q.path, code, body)
		}
	}

	// nothing set to take it (a build from source, a tool): said
	SetPusher(nil)
	code, out = do(reqs[0], loop, gw, "", secrets[0])
	if code != 200 || !strings.Contains(out, `"unsupported"`) {
		t.Fatalf("no pusher: %d %s", code, out)
	}
}
