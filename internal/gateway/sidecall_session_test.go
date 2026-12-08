package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// Searches made through each public entry belong to the asking session,
// whether a model, an API or a plan's MCP service does the search
func TestSearchCallsInTheirRequestsSession(t *testing.T) {
	for _, backend := range []string{"model", "api", "glm"} {
		entries := []string{"chat", "messages", "responses", "web.run", "mcp"}
		if backend == "glm" {
			entries = entries[:3] // a GLM plan searches for its own models
		}
		for _, entry := range entries {
			t.Run(backend+"/"+entry, func(t *testing.T) {
				fresh(t)
				model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					body, _ := io.ReadAll(r.Body)
					messages := gjson.GetBytes(body, "messages").Array()
					w.Header().Set("Content-Type", "text/event-stream")
					if len(messages) > 0 && messages[len(messages)-1].Get("role").String() == "tool" {
						io.WriteString(w, chatSSE("Found Go downloads", "", ""))
						return
					}
					io.WriteString(w, chatSSE("", "web_search", `{"query":"latest go"}`))
				}))
				t.Cleanup(model.Close)
				if err := provider.Save(provider.Provider{ID: "deep", Name: "Deep", Key: "k", Chat: model.URL, Models: []string{"m1"}}); err != nil {
					t.Fatal(err)
				}
				if err := catalog.SaveLive("deep", model.URL, []catalog.Model{{ID: "m1", Context: 64000}}); err != nil {
					t.Fatal(err)
				}
				switch backend {
				case "model":
					f := newStreamOnlySearcher(t)
					if err := provider.Save(provider.Provider{ID: "searcher", Name: "Searcher", Key: "k", Searches: true, Anthropic: f.URL, Models: []string{"m1"}}); err != nil {
						t.Fatal(err)
					}
					if err := catalog.SaveLive("searcher", f.URL, []catalog.Model{{ID: "m1", Context: 64000}}); err != nil {
						t.Fatal(err)
					}
					st := settings.Load()
					st.Searcher = "searcher/m1"
					if err := settings.Save(st); err != nil {
						t.Fatal(err)
					}
				case "api":
					apis := newSearchAPIs(t)
					if err := provider.SetSearchAPI(apis.api("tavily", "tvly-k")); err != nil {
						t.Fatal(err)
					}
				case "glm":
					g := newGLMSearchPlan(t)
					if err := provider.Save(provider.Provider{ID: "glm", Name: "GLM", Preset: "zhipu", Key: "sk-glm", Chat: g.URL + "/api/coding/paas/v4", Models: []string{"glm-4.6"}}); err != nil {
						t.Fatal(err)
					}
					if err := catalog.SaveLive("glm", g.URL+"/api/coding/paas/v4", []catalog.Model{{ID: "glm-4.6", Context: 64000}}); err != nil {
						t.Fatal(err)
					}
				}
				path, body := "/v1/chat/completions", `{"model":"deep/m1","messages":[{"role":"user","content":"Find Go downloads"}],"web_search_options":{}}`
				switch entry {
				case "messages":
					path, body = "/v1/messages", `{"model":"deep/m1","max_tokens":1000,"messages":[{"role":"user","content":"Find Go downloads"}],"tools":[{"type":"web_search_20250305","name":"web_search"}]}`
				case "responses":
					path, body = "/v1/responses", `{"model":"deep/m1","input":"Find Go downloads","tools":[{"type":"web_search"}]}`
				case "web.run":
					path, body = "/v1/alpha/search", `{"model":"deep/m1","commands":{"search_query":[{"q":"latest go"}]}}`
				case "mcp":
					path, body = SearchMCPPath, mcpSearchCall
				}
				if backend == "glm" {
					body = strings.ReplaceAll(body, "deep/m1", "glm/glm-4.6")
				}
				s := New()
				r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
				r.RemoteAddr = "127.0.0.1:50000"
				r.Header.Set("Authorization", "Bearer "+Token)
				r.Header.Set("Content-Type", "application/json")
				r.Header.Set("User-Agent", "claude-cli/2.1.327 (external, cli)")
				r.Header.Set(SessionHeader, "search-session")
				r.Header.Set("X-Claude-Code-Session-Id", "native-search-session")
				w := httptest.NewRecorder()
				lanGuard(s.Handler()).ServeHTTP(w, r)
				if w.Code != 200 || !strings.Contains(w.Body.String(), "Go") {
					t.Fatalf("%d %s", w.Code, w.Body)
				}
				searched := searchRoute(t, s)
				if searched.Session != "search-session" || searched.Kind != "web_search" || searched.turn {
					t.Errorf("search route session %q, kind %q, turn %t", searched.Session, searched.Kind, searched.turn)
				}
				rows, _ := loggedRows(t)
				n := 0
				for _, row := range rows {
					if row.RouteID != searched.ID {
						continue
					}
					n++
					if row.Session != "search-session" || row.NativeSession != "native-search-session" || row.Kind != "web_search" {
						t.Errorf("search row session %q, native %q, kind %q", row.Session, row.NativeSession, row.Kind)
					}
				}
				if n == 0 {
					t.Fatal("no usage row for the search route")
				}
			})
		}
	}
}

// Both an answer's review and a stall check have their own purpose, so they
// appear beside the request without adding a turn or replacing its context
func TestGroupReviewCallsInTheirRequestsSession(t *testing.T) {
	for _, verdict := range []string{"APPROVE", "REDO: check again"} {
		t.Run(verdict, func(t *testing.T) {
			s, _, reviewer := reviewGroup(t)
			reviewer.verdict = verdict
			r := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(chat("what is 2+2", nil, reviewLeast, "")))
			r.RemoteAddr = "127.0.0.1:50000"
			r.Header.Set("Authorization", "Bearer "+Token)
			r.Header.Set(SessionHeader, "review-session")
			r.Header.Set("X-Claude-Code-Session-Id", "native-review-session")
			w := httptest.NewRecorder()
			lanGuard(s.Handler()).ServeHTTP(w, r)
			if w.Code != 200 {
				t.Fatalf("%d %s", w.Code, w.Body)
			}
			routes := s.Trace(t.Context(), 0, 0).Routes
			n := 0
			for _, route := range routes {
				if route.Model != "b/big" {
					continue
				}
				n++
				if route.Session != "review-session" || route.Kind != "group_review" || route.turn {
					t.Errorf("review route session %q, kind %q, turn %t", route.Session, route.Kind, route.turn)
				}
				rows, _ := loggedRows(t)
				found := false
				for _, row := range rows {
					if row.RouteID == route.ID {
						found = true
						if row.Session != "review-session" || row.NativeSession != "native-review-session" || row.Kind != "group_review" {
							t.Errorf("review row session %q, native %q, kind %q", row.Session, row.NativeSession, row.Kind)
						}
					}
				}
				if !found {
					t.Fatal("no usage row for the review route")
				}
			}
			if n != 1 {
				t.Fatalf("got %d review routes, want 1", n)
			}
		})
	}
}

// Only magpie's internal asks may read the attribution context, and an ask
// that names its own session keeps it
func TestSideCallSessionContextIsScoped(t *testing.T) {
	fresh(t)
	h := http.Header{}
	h.Set(SessionHeader, "parent-session")
	h.Set("X-Claude-Code-Session-Id", "parent-native")
	ctx := withAdviseFor(t.Context(), h)
	// a search made inside an advisor call, whose own request carries no
	// session, is still the asking request's
	if f, _ := withAdviseFor(ctx, http.Header{}).Value(adviseForKey{}).(adviseFor); f.session != "parent-session" || f.native != "parent-native" {
		t.Errorf("a nested side call's session = %+v, want the asking request's", f)
	}
	for _, agent := range []string{AdvisorAgent, SearchAgent, ReviewAgent, "ordinary-client", SearchAgent + " extra"} {
		t.Run(agent, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "/v1/messages", nil).WithContext(ctx)
			r.Header.Set("User-Agent", agent)
			want := "parent-session"
			if agent == "ordinary-client" || agent == SearchAgent+" extra" {
				want = ""
			}
			if got, _ := advisedFor(r); got != want {
				t.Errorf("attributed session %q, want %q", got, want)
			}
			if sessionOf(r.Header) != "" || stickKey("group/r", r.Header, nil) != stickKey("group/r", http.Header{}, nil) {
				t.Fatal("attribution changed session headers or affinity")
			}
			r.Header.Set(SessionHeader, "own-session")
			s := New()
			route := s.trace.beginFor(r, Route{Session: "own-session"})
			if route.Session != "own-session" {
				t.Errorf("explicit route session %q", route.Session)
			}
			appendUsage(r, usage.Record{Time: time.Now(), RouteID: route.ID, Session: "own-session", NativeSession: "own-native"})
			rows, _ := loggedRows(t)
			for _, row := range rows {
				if row.RouteID == route.ID && (row.Session != "own-session" || row.NativeSession != "own-native") {
					t.Errorf("explicit usage session %q, native %q", row.Session, row.NativeSession)
				}
			}
		})
	}
}
