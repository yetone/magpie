package gateway

import (
	"net/http"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// With magpie quit, nothing the running gateway would have masked goes to
// OpenAI unmasked: codexBackend masks every POST on Codex's path, so the
// relay refuses every one of them while masking is on, a web search's
// queries, a picture's prompt and the threads a memory is made from as
// well as a turn. Masking is on for Codex as Settings › Privacy & Security
// says, or as Codex's own page does.
func TestCodexRelaySendsNothingUnmasked(t *testing.T) {
	// package agent lists the agents (usage.Agents), and isn't linked here
	was := usage.PluginAgents
	usage.PluginAgents = func() []usage.Known {
		return []usage.Known{{ID: "codex", Names: []string{"codex"}, UA: []string{"codex"}}}
	}
	t.Cleanup(func() { usage.PluginAgents = was })
	const secret = "DB_PASSWORD=hunter2"
	codex := map[string]string{
		"Authorization": "Bearer chatgpt-token",
		"Content-Type":  "application/json",
		"User-Agent":    "codex_cli_rs/0.162.1 (Mac OS 26.2.0; arm64)",
		"Originator":    "codex_cli_rs",
	}
	posts := []struct{ path, body string }{
		{"/responses", `{"model":"gpt-5.5","input":"` + secret + `"}`},
		{"/responses/compact", `{"model":"gpt-5.5","input":"` + secret + `"}`},
		{"/alpha/search", `{"commands":{"search_query":[{"q":"` + secret + `"}]}}`},
		{"/images/generations", `{"model":"gpt-image-2","prompt":"` + secret + `"}`},
		{"/images/edits", `{"model":"gpt-image-2","prompt":"` + secret + `"}`},
		{"/memories/trace_summarize", `{"model":"gpt-5.5","traces":[{"text":"` + secret + `"}]}`},
	}
	for _, c := range []struct {
		name    string
		general bool
		own     string // Codex's own page
		masks   bool
	}{
		{"off", false, "", false},
		{"on in Settings", true, "", true},
		{"on for Codex alone", false, access.RedactOn, true},
		{"on in Settings, off for Codex", true, access.RedactOff, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			fresh(t)
			up := newRelayUp(t)
			h := CodexRelay()
			if err := settings.Save(settings.Settings{Redact: c.general}); err != nil {
				t.Fatal(err)
			}
			if err := access.SetAgentRedact("codex", c.own); err != nil {
				t.Fatal(err)
			}
			here := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				r.RemoteAddr = "127.0.0.1:50123"
				h.ServeHTTP(w, r)
			})
			for _, p := range posts {
				before := len(up.sent())
				rec := relayDo(here, "POST", "127.0.0.1:3425", CodexPath+p.path, p.body, codex)
				got := up.sent()[before:]
				if !c.masks {
					if rec.Code != 200 || len(got) != 1 || got[0].path != "/backend-api/codex"+p.path {
						t.Errorf("%s: %d %s; OpenAI was sent %+v", p.path, rec.Code, rec.Body.String(), got)
					}
					continue
				}
				if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "not sent unmasked") {
					t.Errorf("%s: %d %s", p.path, rec.Code, rec.Body.String())
				}
				if len(got) != 0 {
					t.Errorf("%s: OpenAI was sent %+v", p.path, got)
				}
			}
			// what holds nothing to mask still goes on
			if rec := relayDo(here, "GET", "127.0.0.1:3425", CodexPath+"/models?client_version=0.162.1", "", codex); rec.Code != 200 {
				t.Errorf("models: %d %s", rec.Code, rec.Body.String())
			}
		})
	}
}
