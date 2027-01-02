package gateway

import (
	"cmp"
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/usage"
)

// A recorded turn says whether an agent here had it or one on another
// computer, and with which gateway key: memory learns from another
// computer's only as its key allows (#12244). However the request came:
// over the network, passed on by another magpie or by a proxy on this
// computer, and through the page port.
func TestGatewayConversationSaysWhereItCameFrom(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	t.Setenv("MAGPIE_PUBLIC_URL", "")
	serveOn(t, "fake", "k", []string{"m1"}, archiveVendor{})
	keys, secrets := newCaller(t, "Remote box") // shares magpie
	if err := sessions.SetGatewayRecording(true, false); err != nil {
		t.Fatal(err)
	}
	h := lanGuard(New().Handler())
	own, _ := usage.Computer()
	key := []string{"Authorization", "Bearer " + secrets[0]}
	for _, c := range []struct {
		name, from string
		page       bool
		hdr        []string
		elsewhere  bool
		key        string
	}{
		{"here", "127.0.0.1:50000", false, nil, false, ""},
		{"here with a key", "127.0.0.1:50000", false, key, false, keys[0].ID},
		{"another magpie here", "127.0.0.1:50000", false, []string{"User-Agent", "magpie/0.1.1", AgentHeader, "claude", ViaHeader, "dev", ViaIDHeader, own}, false, ""},
		{"the network", "192.0.2.7:4000", false, key, true, keys[0].ID},
		{"another magpie, a forwarded port", "127.0.0.1:50000", false, append([]string{"User-Agent", "magpie/0.1.1", AgentHeader, "claude", ViaHeader, "laptop", ViaIDHeader, "c0ffee01c0ffee01"}, key...), true, keys[0].ID},
		{"another magpie, no agent named", "127.0.0.1:50000", false, append([]string{"User-Agent", "magpie/0.1.1", HopsHeader, "1"}, key...), true, keys[0].ID},
		{"a proxy here", "127.0.0.1:50000", false, append([]string{"X-Forwarded-For", "203.0.113.9"}, key...), true, keys[0].ID},
		{"the page port", "127.0.0.1:50000", true, key, true, keys[0].ID},
	} {
		id := strings.ReplaceAll(c.name, " ", "-")
		r := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"fake/m1","messages":[{"role":"user","content":"hello"}]}`))
		r.RemoteAddr, r.Host = c.from, "127.0.0.1:3425"
		r.Header.Set("User-Agent", "claude-cli/2.1.0")
		r.Header.Set("X-Magpie-Session", id)
		for i := 0; i+1 < len(c.hdr); i += 2 {
			r.Header.Set(c.hdr[i], c.hdr[i+1])
		}
		if c.page {
			r = r.WithContext(context.WithValue(r.Context(), pagePort{}, true))
		}
		agent := usage.AgentOf(cmp.Or(r.Header.Get(AgentHeader), r.UserAgent()))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Errorf("%s: %d %s", c.name, w.Code, w.Body)
			continue
		}
		tr, err := sessions.GatewayTranscript(agent, id)
		if err != nil || tr.Captured != 1 {
			t.Errorf("%s: not recorded: %+v %v", c.name, tr, err)
			continue
		}
		o, err := sessions.GatewayOriginOf(agent, id)
		var want []string
		if c.elsewhere {
			want = []string{c.key}
		}
		if err != nil || !o.Unsaid.IsZero() || !slices.Equal(o.Keys, want) {
			t.Errorf("%s: %+v %v, want keys %q", c.name, o, err, want)
		}
	}
}
