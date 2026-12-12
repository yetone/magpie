package provider

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/update"
)

// pushPeer is a Remote magpie taking pushed updates: what it was asked,
// in order, and what it answers each.
type pushPeer struct {
	mu     sync.Mutex
	asked  []string
	meta   update.PushMeta
	file   string
	info   string // GET's answer
	infoN  int    // GET's status
	check  string // ?check=1's answer, after its status
	checkN int
	auth   []string
}

func (f *pushPeer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.URL.Path != update.PushPath {
		http.NotFound(w, r)
		return
	}
	f.auth = append(f.auth, r.Header.Get("Authorization")+r.Header.Get("x-api-key"))
	answer := func(code int, body string) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		io.WriteString(w, body)
	}
	switch {
	case r.Method == http.MethodGet:
		f.asked = append(f.asked, "look")
		answer(f.infoN, f.info)
	case r.URL.Query().Get("check") != "":
		f.asked = append(f.asked, "check")
		json.NewDecoder(r.Body).Decode(&f.meta)
		answer(f.checkN, f.check)
	default:
		f.asked = append(f.asked, "push")
		mr, err := r.MultipartReader()
		if err != nil {
			answer(400, `{"error":{"message":"not multipart"}}`)
			return
		}
		var parts []string
		for {
			p, err := mr.NextPart()
			if err != nil {
				break
			}
			b, _ := io.ReadAll(p)
			parts = append(parts, p.FormName())
			if p.FormName() == "file" {
				f.file = string(b)
			}
		}
		if strings.Join(parts, ",") != "release,file" {
			answer(400, `{"error":{"message":"parts `+strings.Join(parts, ",")+`"}}`)
			return
		}
		answer(200, `{"state":"updating","version":"`+f.meta.Version+`"}`)
	}
}

// KaCli on Discord: this magpie downloads the release for the remote's
// system and sends it there with the signed list as it came: first the
// release alone, checked there, then the file, and only after the check
// said ready. Its row then says it is updating. A remote that refuses the
// check, can't take an update or turns the key away is said so, and no
// file goes.
func TestPushRemoteUpdate(t *testing.T) {
	azureHome(t)
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	t.Setenv("LOCALAPPDATA", cache)
	ForgetRemoteUpdatesForTest()
	t.Cleanup(ForgetRemoteUpdatesForTest)
	const asset = "magpie-cli-linux-amd64"
	files := 0
	dl := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		files++
		io.WriteString(w, "new program")
	}))
	t.Cleanup(dl.Close)
	sum := sha256.Sum256([]byte("new program"))
	latest := func(version string) func(context.Context) (*update.Release, error) {
		return func(context.Context) (*update.Release, error) {
			return &update.Release{Version: version, Assets: map[string]update.Asset{asset: {URL: dl.URL + "/" + asset, SHA256: hex.EncodeToString(sum[:])}},
				Signed: &update.Signed{Sums: hex.EncodeToString(sum[:]) + "  " + asset + "\n", Sig: "c2lnbmF0dXJl"}}, nil
		}
	}
	peer := func(f *pushPeer) Provider {
		srv := httptest.NewServer(f)
		t.Cleanup(srv.Close)
		return Provider{ID: "office", Name: "Office", Preset: RemoteMagpiePreset, Key: "sk-magpie-office", Chat: srv.URL + "/v1", Anthropic: srv.URL}
	}
	ready := `{"state":"ready","version":"0.1.6200","asset":"` + asset + `"}`
	ctx := context.Background()

	// behind: looked at, then pushed, the check before the file
	f := &pushPeer{info: ready, infoN: 200, check: `{"state":"ready"}`, checkN: 200}
	p := peer(f)
	look, err := RemotePushLook(ctx, p, latest("0.1.6300"))
	if err != nil || look.State != "behind" || look.Have != "0.1.6200" || look.Latest != "0.1.6300" {
		t.Fatalf("look: %+v %v", look, err)
	}
	out, err := PushRemoteUpdate(ctx, p, latest("0.1.6300"))
	if err != nil || out.State != "updating" || out.Version != "0.1.6300" {
		t.Fatalf("push: %+v %v", out, err)
	}
	if got := strings.Join(f.asked, ","); got != "look,look,check,push" {
		t.Fatalf("asked %s", got)
	}
	rel, _ := latest("0.1.6300")(ctx)
	if f.file != "new program" || f.meta.Sums != rel.Signed.Sums || f.meta.Sig != rel.Signed.Sig || f.meta.Asset != asset || f.meta.Version != "0.1.6300" {
		t.Fatalf("sent %+v, file %q", f.meta, f.file)
	}
	for _, a := range f.auth {
		if !strings.Contains(a, "sk-magpie-office") {
			t.Fatalf("asked with %q", a)
		}
	}
	if u, ok := RemoteUpdateOf("office", time.Now()); !ok || u.State != "pushed" || u.Version != "0.1.6300" {
		t.Fatalf("row says %+v %v", u, ok)
	}
	// the file downloaded once is sent again from where it was kept
	if _, err := PushRemoteUpdate(ctx, peer(&pushPeer{info: ready, infoN: 200, check: `{"state":"ready"}`, checkN: 200}), latest("0.1.6300")); err != nil || files != 1 {
		t.Fatalf("again: %v, downloaded %d times", err, files)
	}

	// refused at the check: its reason, and no file sent
	f = &pushPeer{info: ready, infoN: 200, check: `{"error":{"message":"release 0.1.6300: the signature does not match; not installed"}}`, checkN: 422}
	if _, err := PushRemoteUpdate(ctx, peer(f), latest("0.1.6300")); err == nil || !strings.Contains(err.Error(), "signature does not match") {
		t.Fatalf("refused: %v", err)
	}
	if got := strings.Join(f.asked, ","); got != "look,check" {
		t.Fatalf("refused, asked %s", got)
	}

	// can't take one, current, old, the key turned away: said, nothing sent
	for _, c := range []struct {
		why, info string
		code      int
		state     string
		says      string
	}{
		{"a container", `{"state":"unsupported","why":"container","version":"0.1.6200"}`, 200, "unsupported", ""},
		{"current", ready, 200, "current", ""},
		{"too old to take one", `{"error":{"message":"not found"}}`, 404, "", "too old"},
		{"a read-only key", `{"error":{"message":"read only"}}`, 401, "", "full access"},
	} {
		f := &pushPeer{info: c.info, infoN: c.code, check: `{"state":"ready"}`, checkN: 200}
		version := "0.1.6300"
		if c.why == "current" {
			version = "0.1.6200"
		}
		out, err := PushRemoteUpdate(ctx, peer(f), latest(version))
		if c.says != "" {
			if err == nil || !strings.Contains(err.Error(), c.says) {
				t.Errorf("%s: %+v %v", c.why, out, err)
			}
		} else if err != nil || out.State != c.state {
			t.Errorf("%s: %+v %v", c.why, out, err)
		}
		if got := strings.Join(f.asked, ","); got != "look" {
			t.Errorf("%s: asked %s", c.why, got)
		}
	}
}
