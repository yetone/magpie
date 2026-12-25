package provider

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// kepner_53726: a provider the user added on a company gateway whose
// HTTP/2 connections broke mid-reply is spoken HTTP/1.1 once asked
// (HTTP1), through every request Via makes: its models list lists the
// protocol it was asked over. A vendor preset's takes it as well (cxzlw on
// Discord: "magpie也不支持对内置provider preset和订阅切换http版本"); a signed-in
// subscription, a plugin's provider and Vertex AI don't, and one set by hand
// is spoken HTTP/2 as before.
func TestHTTP1OwnProviderOnly(t *testing.T) {
	azureHome(t)
	dialsOut(t)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"data":[{"id":"`+r.Proto+`"}]}`)
	}))
	srv.EnableHTTP2 = true
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	srv.StartTLS()
	t.Cleanup(srv.Close)
	ctx := context.Background()
	proto := func(p Provider) string {
		t.Helper()
		ms, err := p.List(ctx)
		if err != nil || len(ms) != 1 {
			t.Fatalf("%s: %v %v", p.ID, ms, err)
		}
		return ms[0].ID
	}

	if err := Save(Provider{ID: "gw", Name: "Gateway", Anthropic: srv.URL + "/v1", InsecureTLS: true, Models: []string{"m"}}); err != nil {
		t.Fatal(err)
	}
	p, _ := Find("gw")
	if got := proto(*p); got != "HTTP/2.0" {
		t.Fatalf("not asked, spoken %s", got)
	}
	p.HTTP1 = true
	if err := Save(*p); err != nil {
		t.Fatal(err)
	}
	p, _ = Find("gw")
	if !p.HTTP1 {
		t.Fatal("HTTP1 not kept")
	}
	if got := proto(*p); got != "HTTP/1.1" {
		t.Fatalf("asked HTTP/1.1, spoken %s", got)
	}

	pin := sha256.Sum256(srv.Certificate().Raw)
	for _, h1 := range []bool{false, true} {
		if err := Save(Provider{ID: "deepseek", Name: "DeepSeek", Preset: "deepseek", Key: "sk-d", Chat: srv.URL + "/v1", ServerPin: hex.EncodeToString(pin[:]), HTTP1: h1}); err != nil {
			t.Fatalf("a preset's provider, HTTP1 %v: %v", h1, err)
		}
		p, _ = Find("deepseek")
		want := "HTTP/2.0"
		if h1 {
			want = "HTTP/1.1"
		}
		if got := proto(*p); p.HTTP1 != h1 || got != want {
			t.Fatalf("a preset's provider kept HTTP1 %v, spoken %s; want %v, %s", p.HTTP1, got, h1, want)
		}
	}

	if hand := (Provider{ID: "codex", Chat: srv.URL + "/v1", HTTP1: true}); hand.TakesHTTP1() {
		t.Fatal("a subscription's id takes HTTP1")
	}
	vertex := Provider{ID: "vertex", Name: "Vertex", Preset: "google-vertex", Key: "k", HTTP1: true}
	if vertex.TakesHTTP1() {
		t.Fatal("Vertex AI takes HTTP1")
	}
	if err := Save(vertex); err == nil || !strings.Contains(err.Error(), "can't be held to HTTP/1.1") {
		t.Fatalf("Vertex AI saved with HTTP1: %v", err)
	}
}
