package live

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/skydive"
	"github.com/yetone/magpie/internal/testenv"
)

// The test binary is the engine too: it says what it can see of magpie's
// environment as its first note.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == skydive.EngineCommand {
		fmt.Printf("{\"note\":\"state\",\"state\":\"connecting\",\"label\":%q}\n", strings.Join(os.Environ(), " "))
		var b [1]byte
		for {
			if _, err := os.Stdin.Read(b[:]); err != nil {
				os.Exit(0)
			}
		}
	}
	testenv.Main(m)
}

func TestSpawnKeepsKeysOut(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "sk-secret")
	t.Setenv("HOME", t.TempDir())
	c := New()
	defer c.Close()
	if err := c.Do(skydive.Order{Do: "status"}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	v := c.View()
	for v.Label == "" && ctx.Err() == nil {
		v = c.Wait(ctx, v.Seq)
	}
	if !strings.Contains(v.Label, "HOME=") || strings.Contains(v.Label, "sk-secret") {
		t.Errorf("the engine was given %q", v.Label)
	}
}

func TestOffer(t *testing.T) {
	var path, auth, body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b := make([]byte, 100)
		n, _ := r.Body.Read(b)
		path, auth, body = r.URL.Path, r.Header.Get("Authorization"), string(b[:n])
		w.Header().Set(gateway.AccountHeader, "codex/7")
		w.WriteHeader(http.StatusCreated)
		fmt.Fprint(w, "answer")
	}))
	defer srv.Close()
	t.Setenv("MAGPIE_ADDR", strings.TrimPrefix(srv.URL, "http://"))
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	if r := offer(t.Context(), `{"o":1}`); r != (skydive.Reply{Status: 201, Body: "answer", Account: "codex/7"}) {
		t.Errorf("answered %+v", r)
	}
	if path != "/realtime/sd" || auth != "Bearer "+gateway.OwnKeyFor("skydive") || body != `{"o":1}` {
		t.Errorf("asked %s with %q and %q", path, auth, body)
	}
	srv.Close()
	if r := offer(t.Context(), "{}"); r.Status != http.StatusBadGateway || !strings.Contains(r.Body, "refused") {
		t.Errorf("with no gateway: %+v", r)
	}
}

func TestUsed(t *testing.T) {
	reads := map[string]provider.SubscriptionQuota{
		"a@example.com": {Windows: []provider.QuotaWindow{{Name: "5 hours", Used: 12}, {Name: "Weekly", Used: 47},
			{Name: "Text", Used: 100, Text: true}, {Name: "Spark", Used: 90, Lane: "spark"}}},
		"b@example.com": {},
	}
	provider.LoginUsageVia(func(context.Context, string) map[string]provider.SubscriptionQuota { return reads })
	defer provider.LoginUsageVia(nil)
	if u, ok := used(t.Context(), "codex/"+provider.LoginID("codex", "a@example.com")); !ok || u != 47 {
		t.Errorf("a's is %v %v", u, ok)
	}
	for _, id := range []string{"codex/" + provider.LoginID("codex", "b@example.com"), "codex/none", "", "codex"} {
		if u, ok := used(t.Context(), id); ok {
			t.Errorf("%q has a reading of %v", id, u)
		}
	}
}
