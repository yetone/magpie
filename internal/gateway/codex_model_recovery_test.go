package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/codexcat"
	"github.com/yetone/magpie/internal/provider"
)

// A namespaced turn must let an embedded Codex recover its model metadata
// after discovery failed, without asking the ChatGPT backend on every turn.
func TestCodexThirdPartyReplyAdvertisesCatalog(t *testing.T) {
	for _, name := range []string{"cold", "cached", "other account", "other version", "missing version", "token identity", "other token", "managed identity", "managed token identity", "gateway key only"} {
		t.Run(name, func(t *testing.T) {
			fresh(t)
			var lists atomic.Int32
			chatgpt(t, func(w http.ResponseWriter, r *http.Request) {
				lists.Add(1)
				if name == "cold" {
					http.Error(w, "discovery temporarily unavailable", http.StatusServiceUnavailable)
					return
				}
				w.Header().Set("ETag", `W/"upstream"`)
				io.WriteString(w, `{"models":[]}`)
			})
			u := &respUp{reply: func(w http.ResponseWriter, r *http.Request, n int) {
				w.Header().Set("X-Models-Etag", `W/"unrelated-provider"`)
				w.Header().Set("X-Provider-Trace", "kept")
				(&respUp{}).ServeHTTP(w, r)
			}}
			sockUp(t, u)
			p, err := provider.Find("fake")
			if err != nil {
				t.Fatal(err)
			}
			p.ReplyHeaders = []string{"X-Models-Etag", "X-Provider-Trace"}
			if err := provider.Save(*p); err != nil {
				t.Fatal(err)
			}
			s, ts := sockServer(t)
			h := http.Header{"Authorization": {"Bearer chatgpt-token"}, "Chatgpt-Account-Id": {"acct-1"},
				"Version": {"0.169.1"}, "Originator": {"orca_desktop"}, "User-Agent": {"orca_desktop/1.0"}}
			if strings.Contains(name, "token") {
				h.Del("Chatgpt-Account-Id")
			}
			if strings.HasPrefix(name, "managed") || name == "gateway key only" {
				_, secrets := newCaller(t, "Metadata client")
				h.Set("X-Api-Key", secrets[0])
			}
			prime := httptest.NewRequest("GET", "http://127.0.0.1"+CodexPath+"/models?client_version=0.169.1", nil)
			prime.RemoteAddr = "127.0.0.1:1234"
			prime.Header = h.Clone()
			if name == "other account" {
				prime.Header.Set("Chatgpt-Account-Id", "acct-2")
			}
			if name == "other version" {
				prime.URL.RawQuery = "client_version=0.168.0"
			}
			if name == "other token" {
				prime.Header.Set("Authorization", "Bearer other-chatgpt-token")
			}
			if name == "missing version" {
				h.Del("Version")
			}
			catalog := httptest.NewRecorder()
			s.Front().ServeHTTP(catalog, prime)
			if catalog.Code != http.StatusOK || lists.Load() != 1 {
				t.Fatalf("catalog %d, backend asks %d: %s", catalog.Code, lists.Load(), catalog.Body.String())
			}
			want := catalog.Header().Get("ETag")
			if name == "other account" || name == "other version" || name == "missing version" || name == "other token" || name == "gateway key only" {
				want = codexcat.WithTag("", codexListTag())
			}
			if name == "cold" && strings.Contains(want, "upstream") {
				t.Fatal("a failed discovery acquired the upstream's tag")
			}
			if name == "cached" {
				h.Set("Authorization", "Bearer renewed-chatgpt-token")
			}
			if name == "gateway key only" {
				h.Set("Authorization", "Bearer "+h.Get("X-Api-Key"))
			}
			req := httptest.NewRequest("POST", "http://127.0.0.1"+CodexPath+"/responses", strings.NewReader(`{"model":"fake/m1","stream":true,"input":"hi"}`))
			req.RemoteAddr = "127.0.0.1:1234"
			req.Header = h.Clone()
			if fromCodex(req.Header) || agentOf(req) == "codex" {
				t.Fatal("the embedded client is already detected as a native Codex")
			}
			rec := httptest.NewRecorder()
			s.Front().ServeHTTP(rec, req)
			if rec.Code != http.StatusOK || rec.Header().Get("X-Models-Etag") != want {
				t.Errorf("HTTP status %d, model tag %q, want catalog %q", rec.Code, rec.Header().Get("X-Models-Etag"), want)
			}
			if rec.Header().Get("X-Provider-Trace") != "kept" {
				t.Error("the Codex catalog tag displaced another passed provider header")
			}
			c, _, err := dialSock(t, ts, CodexPath+"/responses", h)
			if err != nil {
				t.Fatal(err)
			}
			frames := c.turn(create("", userHi))
			if last(frames).Get("type").String() != "response.completed" {
				t.Fatalf("turn did not complete: %v", frames)
			}
			var tags []string
			for _, frame := range frames {
				if frame.Get("type").String() == "codex.response.metadata" {
					tags = append(tags, frame.Get("headers.x-models-etag").String())
				}
			}
			if len(tags) != 1 || tags[0] != want {
				t.Errorf("socket model tags %v, want catalog %q", tags, want)
			}
			if lists.Load() != 1 {
				t.Errorf("third-party turns made %d extra backend catalog requests", lists.Load()-1)
			}
			if u.calls() != 2 {
				t.Errorf("third-party provider served %d turns, want 2", u.calls())
			}
			req = httptest.NewRequest("POST", "http://127.0.0.1/v1/responses", strings.NewReader(`{"model":"fake/m1","stream":true,"input":"hi"}`))
			req.RemoteAddr = "127.0.0.1:1234"
			req.Header = h.Clone()
			rec = httptest.NewRecorder()
			s.Front().ServeHTTP(rec, req)
			if rec.Code != http.StatusOK || rec.Header().Get("X-Models-Etag") != `W/"unrelated-provider"` {
				t.Errorf("general Responses changed its passed header: %d, %q", rec.Code, rec.Header().Get("X-Models-Etag"))
			}
		})
	}
}

// An embedded client on the backend route needs the catalog signal alone.
// Other Responses routes keep their existing client detection.
func TestCodexEmbeddedSocketCatalogMetadataOnly(t *testing.T) {
	for _, path := range []string{CodexPath + "/responses", "/v1/responses", "/responses"} {
		t.Run(path, func(t *testing.T) {
			fresh(t)
			reply := func(w http.ResponseWriter, r *http.Request, n int) {
				w.Header().Set("X-Models-Etag", `W/"upstream"`)
				w.Header().Set("X-Codex-Turn-State", "state")
				w.Header().Set("X-Codex-Primary-Used-Percent", "12")
				(&respUp{}).ServeHTTP(w, r)
			}
			chatgpt(t, func(w http.ResponseWriter, r *http.Request) { reply(w, r, 1) })
			sockUp(t, &respUp{reply: reply})
			p, err := provider.Find("fake")
			if err != nil {
				t.Fatal(err)
			}
			p.ReplyHeaders = []string{"X-Models-Etag", "X-Codex-Turn-State", "X-Codex-Primary-Used-Percent"}
			if err := provider.Save(*p); err != nil {
				t.Fatal(err)
			}
			_, ts := sockServer(t)
			h := http.Header{"Authorization": {"Bearer chatgpt-token"}, "Originator": {"orca_desktop"}, "User-Agent": {"orca_desktop/1.0"}}
			c, _, err := dialSock(t, ts, path, h)
			if err != nil {
				t.Fatal(err)
			}
			frame := create("", userHi)
			if path == CodexPath+"/responses" {
				frame = strings.ReplaceAll(frame, "fake/m1", "gpt-5.5")
			}
			frames := c.turn(frame)
			metadata := 0
			for _, f := range frames {
				switch f.Get("type").String() {
				case "response.metadata", "codex.rate_limits":
					t.Errorf("embedded client received an unrelated header frame: %s", f.Raw)
				case "codex.response.metadata":
					metadata++
				}
			}
			want := 0
			if path == CodexPath+"/responses" {
				want = 1
			}
			if metadata != want || last(frames).Get("type").String() != "response.completed" {
				t.Errorf("metadata count %d, want %d, frames %v", metadata, want, frames)
			}
		})
	}
}
