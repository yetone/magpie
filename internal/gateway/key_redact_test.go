package gateway

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// y0ngb1n on X: each gateway key says whether Settings › Privacy & Security's masking
// applies to its requests. Off sends them as written, on masks them even
// where the settings mask nothing, and follow, like a request with no
// key, does what the settings say.
func TestKeyRedactSetting(t *testing.T) {
	_, seen, _ := maskOnceSetup(t) // masking on, the word "acmecorp"
	keys, secrets := newCaller(t, "Trusted", "External", "Plain")
	for i, mode := range []string{"off", "on", "follow"} {
		if _, err := access.Update("redact-key", access.Change{Key: keys[i].ID, Redact: mode}); err != nil {
			t.Fatal(err)
		}
	}
	gw := lanServer(t, New())
	send := func(secret, model string) string {
		t.Helper()
		body := `{"model":"` + model + `","messages":[{"role":"user","content":"a note about acmecorp"}]}`
		req, _ := http.NewRequest("POST", gw.URL+"/v1/chat/completions", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if secret != "" {
			req.Header.Set("Authorization", "Bearer "+secret)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		if res.StatusCode != 200 {
			t.Fatalf("%d %s", res.StatusCode, b)
		}
		got, _ := seen()
		return got
	}
	for i, c := range []struct {
		name   string
		masked bool
	}{{"off", false}, {"on", true}, {"follow", true}} {
		if got := send(secrets[i], "fake/m1"); strings.Contains(got, "acmecorp") == c.masked {
			t.Errorf("key %s: the vendor was sent %s", c.name, got)
		}
	}

	// off through a Remote magpie: this one masks nothing and says nothing
	// was masked, so the remote masks by its own settings
	if got := send(secrets[0], "office/fake/m1"); strings.Contains(got, "acmecorp") {
		t.Errorf("an off key's request told the remote it was masked: %s", got)
	}

	// the settings mask nothing: off and follow send as written, on masks
	// secrets and personal data by the defaults
	if err := settings.Save(settings.Settings{LAN: true}); err != nil {
		t.Fatal(err)
	}
	const mail = "write to jo@quill.dev"
	for i, c := range []struct {
		name   string
		masked bool
	}{{"off", false}, {"on", true}, {"follow", false}} {
		body := `{"model":"fake/m1","messages":[{"role":"user","content":"` + mail + `"}]}`
		req, _ := http.NewRequest("POST", gw.URL+"/v1/chat/completions", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+secrets[i])
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, res.Body)
		res.Body.Close()
		got, _ := seen()
		if strings.Contains(got, "jo@quill.dev") == c.masked {
			t.Errorf("settings off, key %s: the vendor was sent %s", c.name, got)
		}
	}
}

// A key's setting holds on every route that masks what goes to a vendor,
// not only chat: a web search's query is masked through maskedQuery, and
// a native call through maskTextHits.
func TestKeyRedactEveryRoute(t *testing.T) {
	fresh(t)
	if err := settings.Save(settings.Settings{Redact: true, RedactWords: []string{"acmecorp"}}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { settings.Save(settings.Settings{}) })
	scanCount(t)
	for _, c := range []struct {
		mode   string
		masked bool
	}{{"", true}, {"on", true}, {"off", false}} {
		ctx := access.WithIdentity(context.Background(), access.Identity{KeyID: "k", Redact: c.mode})
		q, err := maskedQuery(ctx, "news about acmecorp", nil)
		if err != nil || strings.Contains(q, "acmecorp") != !c.masked {
			t.Errorf("search, key %q: %q %v", c.mode, q, err)
		}
		if _, got, _, err := maskTextHits(ctx, "news about acmecorp"); err != nil || strings.Contains(got, "acmecorp") != !c.masked {
			t.Errorf("text, key %q: %q %v", c.mode, got, err)
		}
	}
	// no key: the settings
	q, _ := maskedQuery(context.Background(), "news about acmecorp", nil)
	if strings.Contains(q, "acmecorp") {
		t.Errorf("a request with no key went unmasked: %q", q)
	}
}

// A key's masking holds for what a routing group's decision model is told
// of its message too, a chat model asked through the gateway (askChat) and
// a decision provider asked on its own API (askDecideTries) alike: before,
// the classifier's question was masked by the settings alone, so an "on"
// key's message went to the classifier as written while the settings
// masked nothing.
func TestKeyRedactReachesTheDecisionModel(t *testing.T) {
	s, a, _, j := jevved(t, "", provider.Rule{Use: "b/big", Intent: "debugging"})
	const mail = "jo@quill.dev"
	text := "write to " + mail + " about acmecorp"
	ask := func(mode, model string) {
		t.Helper()
		ctx := access.WithIdentity(context.Background(), access.Identity{KeyID: "k", Redact: mode})
		s.askWaited(ctx)(access.Identity{}, model, []string{"debugging", "chat"}, before{}, false, text)
	}
	told := map[string]func() string{
		"jev": func() string {
			turns := j.turns()
			if len(turns) == 0 {
				return ""
			}
			st, _ := turns[len(turns)-1]["state"].(map[string]any)
			m, _ := st["message"].(string)
			return m
		},
		"chat": func() string { a.mu.Lock(); defer a.mu.Unlock(); return a.last },
	}
	model := map[string]string{"jev": "ts/jev-latest", "chat": "a/small"}
	for _, how := range []string{"jev", "chat"} {
		// the settings mask nothing: on masks personal data by the defaults
		if err := settings.Save(settings.Settings{}); err != nil {
			t.Fatal(err)
		}
		for _, c := range []struct {
			mode   string
			masked bool
		}{{"", false}, {"off", false}, {"on", true}} {
			ask(c.mode, model[how])
			if got := told[how](); !strings.Contains(got, "write to") || strings.Contains(got, mail) == c.masked {
				t.Errorf("%s, settings off, key %q: told %q", how, c.mode, got)
			}
		}
		// the settings mask the word: off sends it as written
		if err := settings.Save(settings.Settings{Redact: true, RedactWords: []string{"acmecorp"}}); err != nil {
			t.Fatal(err)
		}
		for _, c := range []struct {
			mode   string
			masked bool
		}{{"", true}, {"on", true}, {"off", false}} {
			ask(c.mode, model[how])
			if got := told[how](); !strings.Contains(got, "write to") || strings.Contains(got, "acmecorp") == c.masked {
				t.Errorf("%s, settings on, key %q: told %q", how, c.mode, got)
			}
		}
	}
}
