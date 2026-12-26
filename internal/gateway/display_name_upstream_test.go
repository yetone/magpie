package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/codexcat"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

// shortName is a display name nothing else in a test says.
const shortName = "QzShort"

// nameCopilot gives the Copilot subscription shortName as its display name,
// and is the provider as the gateway then finds it.
func nameCopilot(t *testing.T) *provider.Provider {
	t.Helper()
	p, err := provider.Find("copilot")
	if err != nil {
		t.Fatal(err)
	}
	in := *p
	in.DisplayName = shortName
	if err := provider.Save(in); err != nil {
		t.Fatal(err)
	}
	if p, err = provider.Find("copilot"); err != nil || p.Shown() != shortName || p.Name == shortName {
		t.Fatalf("shown %q, its own %q: %v", p.Shown(), p.Name, err)
	}
	return p
}

// A subscription's display name (VIDDsys39 on X) is for the lists an agent
// shows its user. A model is told of the provider by its vendor's name, as
// before: in the models Codex's spawn_agent names, which magpie adds to
// and which go to the vendor with the conversation, in the descriptions
// Codex writes there itself, and in an error an agent may hand its model.
func TestDisplayNameNotInWhatAModelReads(t *testing.T) {
	c := copilotSol(t)
	p := nameCopilot(t)

	// Codex's own list: its picker shows the name, and nothing else of an
	// entry has it, its description (upstream in spawn_agent's) included
	var list struct {
		Models []map[string]any `json:"models"`
	}
	if err := json.Unmarshal(codexcat.Catalog(provider.CodexListed()), &list); err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, m := range list.Models {
		if slug, _ := m["slug"].(string); !strings.HasPrefix(slug, "copilot/") {
			continue
		}
		seen++
		if n, _ := m["display_name"].(string); !strings.Contains(n, shortName) {
			t.Errorf("Codex's picker shows %v", m["display_name"])
		}
		if d, _ := m["description"].(string); !strings.Contains(d, p.Name) {
			t.Errorf("%v is described %q, not by %q", m["slug"], d, p.Name)
		}
		delete(m, "display_name")
		if b := mustJSON(m); strings.Contains(string(b), shortName) {
			t.Errorf("more than the picker's name has it: %s", b)
		}
	}
	if seen < 2 {
		t.Fatalf("%d of Copilot's models in Codex's list", seen)
	}

	// what Codex sends: spawn_agent's models, in each shape Codex has
	if err := provider.SetCodexAgentsV1(true); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { provider.SetCodexAgentsV1(false) })
	for _, file := range []string{"codex-0.162.0.json", "codex-0.169.0-model-catalog.json", "codex-0.169.0-tool-search.json"} {
		b, err := os.ReadFile("testdata/workdir/" + file)
		if err != nil {
			t.Fatal(err)
		}
		for _, codexPath := range []bool{true, false} {
			path := "/v1/responses"
			if codexPath {
				path = CodexPath + "/responses"
			}
			r := httptest.NewRequest("POST", path, nil)
			r.Header.Set("User-Agent", "codex_exec/0.169.0 (Mac OS 27.2.0; arm64) unknown (codex_exec; 0.169.0)")
			out := string(spawnAgentModels(r, b, "copilot/gpt-6.1-sol", codexPath))
			if !strings.Contains(out, "- `copilot/gpt-6-luna`") || !strings.Contains(out, p.Name) {
				t.Fatalf("%s, CodexPath %v: Copilot's models aren't named by their vendor", file, codexPath)
			}
			if strings.Contains(out, shortName) {
				t.Errorf("%s, CodexPath %v: the display name goes to the vendor", file, codexPath)
			}
		}
	}

	// and whole requests, as Copilot gets them
	s := New()
	for path, body := range map[string]string{
		"/v1/responses":        codexSpawnRequest(t, "copilot/gpt-6.1-sol"),
		"/v1/chat/completions": `{"model":"copilot/gpt-6-luna","messages":[{"role":"system","content":"be brief"},{"role":"user","content":"hi"}]}`,
		"/v1/messages":         `{"model":"copilot/gpt-6-luna","max_tokens":100,"messages":[{"role":"user","content":"hi"}]}`,
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if path == "/v1/responses" {
			req.Header.Set("User-Agent", "codex_cli_rs/0.162.0")
		}
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
		}
		if b := mustJSON(c.last(t)); strings.Contains(string(b), shortName) {
			t.Errorf("%s: Copilot was sent the display name: %s", path, b)
		}
	}

	// an answer that isn't one says who by its vendor's name
	c.mu.Lock()
	c.reply = "data: {\"type\":\"response.created\",\"response\":{\"id\":\"r1\"}}\n\n"
	c.mu.Unlock()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"copilot/gpt-6-luna","messages":[{"role":"user","content":"hi"}]}`))
	req.Header.Set("Content-Type", "application/json")
	s.Handler().ServeHTTP(rec, req)
	if said := rec.Body.String(); !strings.Contains(said, p.Name) || strings.Contains(said, shortName) {
		t.Errorf("a reply cut short says %q", said)
	}
}

// The Claude Code a subscription's request runs on is told nothing of the
// display name: not on its command line, which has its settings and MCP
// servers, not in its environment, and not in what it is asked.
func TestDisplayNameNotToldClaudeCode(t *testing.T) {
	fakeClaude(t)
	dir := t.TempDir()
	was, told := strings.Split(os.Getenv("PATH"), string(os.PathListSeparator))[0], filepath.Join(dir, "told")
	testenv.Program(t, filepath.Join(dir, "claude"), `#!/bin/sh
{ printf '%s\n' "$@"; env; } > '`+told+`'
tee -a '`+told+`.in' | '`+filepath.Join(was, "claude")+`'
`)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	runsEndWithTest(t, dir)
	s := New()
	t.Cleanup(s.subscription.abortAll)
	p := provider.Provider{ID: "claude", Name: "Claude Code", DisplayName: shortName, ShownAs: shortName,
		Account: &provider.Account{Agent: "claude", User: "u"}}
	body := `{"model":"claude-sonnet-5","max_tokens":100,"system":"be brief","tools":[{"name":"read","input_schema":{"type":"object"}}],"messages":[{"role":"user","content":"what is here"}]}`
	rec := httptest.NewRecorder()
	var u Usage
	if code, msg := s.serveClaudeSubscription(rec, httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body)), provider.Anthropic, p, "claude-sonnet-5", []byte(body), &u); code != 200 {
		t.Fatalf("%d %s", code, msg)
	}
	for file, has := range map[string]string{told: "--settings", told + ".in": "what is here"} {
		// tee hands its input on before it writes the file, so the answer
		// can be here first
		var b []byte
		waitFor(t, filepath.Base(file)+" to hold "+has, func() bool {
			b, _ = os.ReadFile(file)
			return strings.Contains(string(b), has)
		})
		if strings.Contains(string(b), shortName) {
			t.Errorf("Claude Code is told the display name: %s", b)
		}
	}
}

// Another magpie is told both names of a subscription's model: the vendor's,
// which it writes where a model reads, and the one its lists show.
func TestDisplayNameToldAnotherMagpieApart(t *testing.T) {
	copilotSol(t)
	list := func(magpie bool) map[string]any {
		t.Helper()
		r := httptest.NewRequest("GET", "/v1/models", nil)
		if magpie {
			r.Header.Set("User-Agent", "magpie")
			r.Header.Set(provider.DrawersHeader, "1")
		}
		rec := httptest.NewRecorder()
		New().Handler().ServeHTTP(rec, r)
		var l struct {
			Data []map[string]any `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &l); err != nil {
			t.Fatal(err)
		}
		for _, m := range l.Data {
			if m["id"] == "copilot/gpt-6-luna" {
				return m
			}
		}
		t.Fatalf("copilot/gpt-6-luna isn't listed: %s", rec.Body)
		return nil
	}
	before := list(true)
	if before["magpie_label_shown"] != nil || before["magpie_by_shown"] != nil {
		t.Fatalf("unnamed: %v", before)
	}
	p := nameCopilot(t)
	m := list(true)
	if m["magpie_label"] != before["magpie_label"] || m["magpie_by"] != p.Name {
		t.Fatalf("the names it had: %v, %v; were %v, %v", m["magpie_label"], m["magpie_by"], before["magpie_label"], before["magpie_by"])
	}
	if l, _ := m["magpie_label_shown"].(string); !strings.Contains(l, shortName) || m["magpie_by_shown"] != shortName {
		t.Fatalf("the ones to show: %v, %v", m["magpie_label_shown"], m["magpie_by_shown"])
	}
	// an agent that names its models by magpie's label shows the name
	if l, _ := list(false)["magpie_label"].(string); !strings.Contains(l, shortName) {
		t.Fatalf("an agent's label: %q", l)
	}

	// as the other magpie reads them
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, string(mustJSON(map[string]any{"object": "list", "data": []any{m}})))
	}))
	t.Cleanup(up.Close)
	got, err := catalog.Fetch(t.Context(), up.URL+"/v1", "k", false, nil)
	if err != nil || len(got) != 1 {
		t.Fatalf("%v %v", got, err)
	}
	if g := got[0]; g.Name != m["magpie_label"] || g.Shown != m["magpie_label_shown"] || g.By != p.Name || g.ByShown != shortName {
		t.Fatalf("read as %q, shown %q, by %q, shown %q", g.Name, g.Shown, g.By, g.ByShown)
	}
}
