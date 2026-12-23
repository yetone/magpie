package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/provider"
)

// turnMeta is Codex 0.177's metadata of a turn on model, with what a JSON
// writer could put another way.
func turnMeta(model string) string {
	return `{"installation_id":"11111111-2222-3333-4444-555555555555","session_id":"s-1","agent_name":"/root","turn_id":"t-1",` +
		`"window_number":0,"request_kind":"turn","workspaces":{"/w/\u5de5 <a>&b":{"model":"kept"}}, "turn_started_at_unix_ms":1798017181829,` +
		`"model":"` + model + `","reasoning_effort":"medium"}`
}

// turnMetaBody is a turn's body as Codex writes it, its metadata a string
// in client_metadata.
func turnMetaBody(model, meta string) string {
	return `{"model":"` + model + `","input":[` + userPing + `],"stream":true, "store":false,"client_metadata":{"x-codex-installation-id":"11111111-2222-3333-4444-555555555555",` +
		`"x-codex-turn-metadata":"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(meta) + `","z":"<&>"}}`
}

func turnMetaAsk(t *testing.T, s *Server, path, model, header, body string, also ...string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest("POST", path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer chatgpt-token")
	req.Header.Set("chatgpt-account-id", "acct-1")
	req.Header.Set("User-Agent", "codex_cli_rs/0.177.4 (Mac OS 26.2.0; arm64) Apple_Terminal/455")
	req.Header.Set("originator", "codex_cli_rs")
	req.Header.Set("x-codex-turn-metadata", header)
	for i := 0; i+1 < len(also); i += 2 {
		req.Header.Set(also[i], also[i+1])
	}
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("%s, %s: %d %s", path, model, rec.Code, rec.Body)
	}
	return rec
}

const turnMetaKey = "client_metadata.x-codex-turn-metadata"

// Codex names its turn's model in the turn's metadata too, and asked for a
// routing group it named the group there: text the user typed, sent on to
// ChatGPT with every turn. Each try names the model it asks for now, the
// header and the body alike, and nothing else of the metadata changes.
func TestTurnMetadataNamesTheModelAsked(t *testing.T) {
	for _, path := range []string{CodexPath + "/responses", "/v1/responses"} {
		t.Run(path, func(t *testing.T) {
			codexSignedIn(t, "spare@example.com")
			os.WriteFile(filepath.Join(os.Getenv("HOME"), ".codex", "models_cache.json"), []byte(`{"models":[{"slug":"gpt-5.6-sol"},{"slug":"gpt-6.2-sol"}]}`), 0o600)
			heard := heardBackend(t, nil)
			heard.refuses = "gpt-5.6-sol"
			if err := provider.SaveGroup(provider.Group{ID: "mine", Name: "mine", Members: []string{"codex/gpt-5.6-sol", "codex/gpt-6.2-sol"}, Routing: provider.Ordered}); err != nil {
				t.Fatal(err)
			}
			s := New()
			for _, on := range []struct {
				model string
				want  []string
			}{{"group/mine", []string{"gpt-5.6-sol", "gpt-6.2-sol"}}, {"codex/gpt-6.2-sol", []string{"gpt-6.2-sol"}}} {
				heard.forget()
				turnMetaAsk(t, s, path, on.model, turnMeta(on.model), turnMetaBody(on.model, turnMeta(on.model)))
				var asked []string
				for i, b := range heard.body {
					to := modelOf(b)
					if len(asked) == 0 || asked[len(asked)-1] != to {
						asked = append(asked, to)
					}
					if got := heard.header[i].Values("X-Codex-Turn-Metadata"); len(got) != 1 || got[0] != turnMeta(to) {
						t.Errorf("%s, on %s: the header\n%q, want\n%s", on.model, to, got, turnMeta(to))
					}
					if got := gjson.GetBytes(b, turnMetaKey).Str; got != turnMeta(to) {
						t.Errorf("%s, on %s: client_metadata\n%s, want\n%s", on.model, to, got, turnMeta(to))
					}
				}
				if !slices.Equal(asked, on.want) {
					t.Errorf("%s: ChatGPT was asked for %q, want %q", on.model, asked, on.want)
				}
			}
		})
	}
}

// On Codex's own sign-in a turn goes as Codex wrote it, whatever its
// metadata names; one magpie put on another model (a subagent on its
// lead's) names that one, every other byte of its metadata as it was.
func TestTurnMetadataOnCodexSignIn(t *testing.T) {
	codexSignedIn(t)
	heard := heardBackend(t, nil)
	if err := provider.SetCodexSubagentModel(provider.CodexSubagentLead); err != nil {
		t.Fatal(err)
	}
	s := New()
	path := CodexPath + "/responses"
	for _, named := range []string{"gpt-5.5", "gpt-5.5-other"} {
		meta := turnMeta(named)
		sent := turnMetaBody("gpt-5.5", meta)
		turnMetaAsk(t, s, path, "gpt-5.5", meta, sent, "session_id", "lead-1")
		h, b := heard.last(t)
		if string(b) != sent || h.Get("x-codex-turn-metadata") != meta {
			t.Errorf("a turn Codex asked directly was changed:\n%s\n%s, want\n%s\n%s", h.Get("x-codex-turn-metadata"), b, meta, sent)
		}
	}
	for _, asked := range []string{"gpt-5.6-luna", "group/mine"} {
		sent := turnMetaBody(asked, turnMeta(asked))
		turnMetaAsk(t, s, path, asked, turnMeta(asked), sent, "session_id", "worker-2", "x-openai-subagent", "collab_spawn", "x-codex-parent-thread-id", "lead-1")
		h, b := heard.last(t)
		// the body's members are written in another order when its model is
		// changed (withModel), and say the same
		var got, want any
		json.Unmarshal(b, &got)
		json.Unmarshal([]byte(turnMetaBody("gpt-5.5", turnMeta("gpt-5.5"))), &want)
		if !reflect.DeepEqual(got, want) || h.Get("x-codex-turn-metadata") != turnMeta("gpt-5.5") {
			t.Errorf("a subagent asked on %s, put on its lead's model:\n%s\n%s, want\n%s", asked, h.Get("x-codex-turn-metadata"), b, want)
		}
	}
}

// Codex's web.run on a group is searched on a ChatGPT account of it, its
// metadata naming the model searched on.
func TestSearchMetadataNamesTheModelAsked(t *testing.T) {
	codexSignedIn(t, "spare@example.com")
	var heads []http.Header
	var models []string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		heads, models = append(heads, r.Header.Clone()), append(models, modelOf(b))
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"output":"news"}`)
	}))
	t.Cleanup(up.Close)
	was := provider.CodexBase
	provider.CodexBase = up.URL + "/backend-api/codex"
	t.Cleanup(func() { provider.CodexBase = was })
	if err := provider.SaveGroup(provider.Group{ID: "mine", Name: "mine", Members: []string{"codex/gpt-5.5"}}); err != nil {
		t.Fatal(err)
	}
	turnMetaAsk(t, New(), CodexPath+"/alpha/search", "group/mine", turnMeta("group/mine"), codexSearchBody("group/mine"))
	if len(heads) != 1 || models[0] != "gpt-5.5" || heads[0].Get("x-codex-turn-metadata") != turnMeta("gpt-5.5") {
		t.Fatalf("searched on %q with %v", models, heads)
	}
}

// An image call names the chat's model in its metadata beside the drawing
// model in its body, as Codex sends it, and goes so on Codex's own sign-in;
// a chat on one of magpie's names tells the drawing model instead. Drawn
// over the pool's accounts the call is magpie's own, with no metadata.
func TestImageMetadataNamesNoGroup(t *testing.T) {
	for _, c := range []struct {
		on     string
		spares []string
		want   map[string]string // by the chat's model
	}{
		{"the sign-in alone", nil, map[string]string{
			"gpt-6.2-sol": turnMeta("gpt-6.2-sol"), "group/mine": turnMeta("gpt-image-2"), "codex/gpt-6.2-sol": turnMeta("gpt-image-2")}},
		{"two accounts", []string{"spare@example.com"}, map[string]string{"gpt-6.2-sol": "", "group/mine": "", "codex/gpt-6.2-sol": ""}},
	} {
		t.Run(c.on, func(t *testing.T) {
			codexSignedIn(t, c.spares...)
			var drawn []http.Header
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				io.ReadAll(r.Body)
				drawn = append(drawn, r.Header.Clone())
				w.Header().Set("Content-Type", "application/json")
				io.WriteString(w, `{"created":1,"data":[{"b64_json":"aGk="}]}`)
			}))
			t.Cleanup(up.Close)
			was := provider.CodexBase
			provider.CodexBase = up.URL + "/backend-api/codex"
			t.Cleanup(func() { provider.CodexBase = was })
			s := New()
			for _, path := range []string{"/images/generations", "/images/edits"} {
				for chat, want := range c.want {
					drawn = nil
					turnMetaAsk(t, s, CodexPath+path, chat, turnMeta(chat), codexImageAsk, "Content-Type", "application/json")
					if len(drawn) != 1 {
						t.Fatalf("%s, a chat on %s: drawn %d times", path, chat, len(drawn))
					}
					if got := drawn[0].Get("x-codex-turn-metadata"); got != want {
						t.Errorf("%s, a chat on %s:\n%s, want\n%s", path, chat, got, want)
					}
				}
			}
		})
	}
}
