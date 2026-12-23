package provider

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
)

// listHost answers the model lists of any host, by "host/path": a body, or
// a status alone when it starts with "!". Everything else is 404, and
// what was asked is kept in order.
type listHost struct {
	mu    sync.Mutex
	at    map[string]string
	asked []string
}

func newListHost(t *testing.T, at map[string]string) *listHost {
	t.Helper()
	l := &listHost{at: at}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		k := r.Header.Get("X-Host") + r.URL.Path
		if r.URL.Query().Has("client_version") {
			http.NotFound(w, r) // Codex's own ask (codexEntries)
			return
		}
		l.mu.Lock()
		l.asked = append(l.asked, k)
		l.mu.Unlock()
		body, ok := l.at[k]
		switch {
		case !ok:
			http.NotFound(w, r)
		case body == "!401":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			io.WriteString(w, `{"type":"error","error":{"type":"authentication_error","message":"invalid x-api-key"}}`)
		case strings.HasPrefix(body, "<"):
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, body)
		default:
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, body)
		}
	}))
	t.Cleanup(srv.Close)
	old := http.DefaultClient.Transport
	http.DefaultClient.Transport = rewrite{srv}
	t.Cleanup(func() { http.DefaultClient.Transport = old })
	return l
}

func (l *listHost) took() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.asked)
}

func modelList(ids ...string) string {
	var b strings.Builder
	for i, id := range ids {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(`{"id":"` + id + `","object":"model"}`)
	}
	return `{"object":"list","data":[` + b.String() + `]}`
}

func fetchedIDs(ms []catalog.Model) []string {
	var ids []string
	for _, m := range ms {
		ids = append(ids, m.ID)
	}
	slices.Sort(ids)
	return ids
}

// OpenCode Go's Messages list is at …/anthropic/v1/models. Each fetch,
// every six hours, asked …/anthropic/models first and was answered 404
// (jinpwng on X, #11236). No request is refused now, and a model the
// Messages side alone lists is still one of the provider's.
func TestOpenCodeGoMessagesListAskedWhereItIs(t *testing.T) {
	isolateFetchHome(t)
	l := newListHost(t, map[string]string{
		"opencode.ai/inference/go/openai/v1/models":    modelList("deepseek-v4.1-flash", "glm-5.3"),
		"opencode.ai/inference/go/anthropic/v1/models": modelList("deepseek-v4.1-flash", "messages-only"),
	})
	if err := Save(Provider{ID: "go", Name: "OpenCode Go", Preset: "opencode-go", Key: "sk-go",
		Chat: OpenCodeGoChat, Responses: OpenCodeGoChat, Anthropic: OpenCodeGoAnthropic}); err != nil {
		t.Fatal(err)
	}
	p, err := Find("go")
	if err != nil {
		t.Fatal(err)
	}
	ms, err := p.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got, want := fetchedIDs(ms), []string{"deepseek-v4.1-flash", "glm-5.3", "messages-only"}; !slices.Equal(got, want) {
		t.Errorf("listed %v, want %v", got, want)
	}
	for _, at := range l.took() {
		if _, ok := l.at[at]; !ok {
			t.Errorf("asked %s, which Go answers 404", at)
		}
	}
}

// Which list a provider's Messages base is read at. A vendor seen to
// answer 404 at /models is asked at /v1/models first and goes on to
// /models when that lists nothing. Any other base, a relay's say, is
// asked at /models first as it always was: where both answer, the models
// it saved are the ones /models lists, and /v1/models may list fewer.
func TestMessagesListOrder(t *testing.T) {
	const page = "<!doctype html><title>console</title>"
	for _, c := range []struct {
		name, base string
		at         map[string]string
		want, ask  []string
	}{
		{"a relay answering both keeps its /models", "https://relay.example",
			map[string]string{"relay.example/models": modelList("a", "b", "c"), "relay.example/v1/models": modelList("a")},
			[]string{"a", "b", "c"}, []string{"relay.example/models"}},
		{"a relay whose /v1/models is a web page", "https://relay.example",
			map[string]string{"relay.example/models": modelList("a", "b"), "relay.example/v1/models": page},
			[]string{"a", "b"}, []string{"relay.example/models"}},
		{"a relay whose /v1/models is empty", "https://relay.example",
			map[string]string{"relay.example/models": modelList("a", "b"), "relay.example/v1/models": modelList()},
			[]string{"a", "b"}, []string{"relay.example/models"}},
		{"a relay whose /models is a web page", "https://relay.example/anthropic",
			map[string]string{"relay.example/anthropic/models": page, "relay.example/anthropic/v1/models": modelList("a")},
			[]string{"a"}, []string{"relay.example/anthropic/models", "relay.example/anthropic/v1/models"}},
		{"a base with its version", "https://relay.example/v1",
			map[string]string{"relay.example/v1/models": modelList("a", "b"), "relay.example/v1/v1/models": modelList("a")},
			[]string{"a", "b"}, []string{"relay.example/v1/models"}},
		{"a vendor's /v1/models a web page", "https://opencode.ai/inference/go/anthropic",
			map[string]string{"opencode.ai/inference/go/anthropic/models": modelList("a", "b"), "opencode.ai/inference/go/anthropic/v1/models": page},
			[]string{"a", "b"}, []string{"opencode.ai/inference/go/anthropic/v1/models", "opencode.ai/inference/go/anthropic/models"}},
		{"a vendor's /v1/models empty", "https://opencode.ai/inference/go/anthropic",
			map[string]string{"opencode.ai/inference/go/anthropic/models": modelList("a", "b"), "opencode.ai/inference/go/anthropic/v1/models": modelList()},
			[]string{"a", "b"}, []string{"opencode.ai/inference/go/anthropic/v1/models", "opencode.ai/inference/go/anthropic/models"}},
		{"a vendor's /v1/models refusing the key", "https://api.anthropic.com",
			map[string]string{"api.anthropic.com/models": modelList("a"), "api.anthropic.com/v1/models": "!401"},
			[]string{"a"}, []string{"api.anthropic.com/v1/models", "api.anthropic.com/models"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			l := newListHost(t, c.at)
			ms, _, err := catalog.FetchAt(context.Background(), c.base, "sk-x", true, nil)
			if err != nil {
				t.Fatal(err)
			}
			if got := fetchedIDs(ms); !slices.Equal(got, c.want) {
				t.Errorf("listed %v, want %v", got, c.want)
			}
			if got := l.took(); !slices.Equal(got, c.ask) {
				t.Errorf("asked %v, want %v", got, c.ask)
			}
		})
	}
}

// A key the Messages list refuses is told as that: the list's own 401 was
// behind the 404 of the /models asked before it, and the 404 was what the
// fetch said its status was (MoveToKeyPlace and the key test read it).
func TestMessagesListRefusedKeyIsA401(t *testing.T) {
	isolateFetchHome(t)
	newListHost(t, map[string]string{"api.anthropic.com/v1/models": "!401"})
	_, _, err := catalog.FetchAt(context.Background(), "https://api.anthropic.com", "sk-x", true, nil)
	var le *catalog.ListError
	if !errors.As(err, &le) || le.Status != http.StatusUnauthorized {
		t.Fatalf("status %+v of %v, want 401", le, err)
	}
	if !strings.Contains(err.Error(), "invalid x-api-key") {
		t.Errorf("the refusal isn't said: %v", err)
	}
}

// The Messages bases with no list at all aren't asked for one beside a
// base that has it: four 404s every fetch for not one model (#11236). The
// models are the other base's, whole, and a provider with that base alone
// still asks it, so it is told what the vendor answers. Every base named
// is a preset's, which has another to ask.
func TestMessagesListlessNotAsked(t *testing.T) {
	preset := map[string]string{} // a Messages base's Chat base
	for _, d := range presets {
		preset[d.Anthropic] = d.Chat
		for _, r := range d.Regions {
			preset[r.Anthropic] = r.Chat
		}
	}
	for base := range messagesListless {
		t.Run(HostOf(base), func(t *testing.T) {
			isolateFetchHome(t)
			chat := preset[base]
			if chat == "" {
				t.Fatalf("%s is no preset's, or its preset has no Chat base", base)
			}
			at := strings.TrimPrefix(chat, "https://") + "/models"
			l := newListHost(t, map[string]string{at: modelList("m1", "m2")})
			ms, err := Provider{ID: "p", Name: "P", Key: "sk-x", Chat: chat, Anthropic: base + "/"}.Fetch(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if got, want := fetchedIDs(ms), []string{"m1", "m2"}; !slices.Equal(got, want) {
				t.Errorf("listed %v, want %v", got, want)
			}
			// Bailian's own list (catalog's dashscope.go) is asked too
			got := l.took()
			if !slices.Contains(got, at) || slices.ContainsFunc(got, func(u string) bool {
				return strings.HasPrefix(u, strings.TrimPrefix(base, "https://")+"/")
			}) {
				t.Errorf("asked %v, want %s and nothing under %s", got, at, base)
			}

			l = newListHost(t, nil)
			if _, err := (Provider{ID: "q", Name: "Q", Key: "sk-x", Anthropic: base}).Fetch(context.Background()); err == nil {
				t.Error("no list answered, and no error said so")
			}
			if len(l.took()) == 0 {
				t.Error("the only base there is wasn't asked")
			}
		})
	}
	// a base of another vendor beside a Chat base is still asked
	if (Provider{Chat: "https://relay.example/v1"}).skipMessagesListless("https://relay.example/apps/anthropic") {
		t.Error("another vendor's Messages base isn't asked")
	}
}
