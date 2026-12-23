package gateway

import (
	"encoding/json"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// codexHiding is codexPool's one Plus account with a list as ChatGPT's was
// on 2026-12-23: gpt-5.6-sol and gpt-5.6-terra hidden, being retired and
// answered still, and codex-auto-review hidden for Codex's own jobs.
func codexHiding(t *testing.T) *chatgptPool {
	t.Helper()
	forgetCodexLists(t)
	f := codexPool(t, "one plus")
	f.set(func() {
		f.hides = []string{"gpt-5.6-sol", "gpt-5.6-terra", "codex-auto-review"}
		f.serves["one"]["gpt-5.6-sol"] = true
	})
	codexFetchAgain(t)
	return f
}

func codexFetchAgain(t *testing.T) {
	t.Helper()
	p, err := provider.Find("codex")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Fetch(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// codexHanded is the list a Codex signed in to ChatGPT is handed, by slug,
// and its ETag.
func codexHanded(t *testing.T, s *Server) (map[string]map[string]any, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", CodexPath+"/models?client_version=0.177.4", nil)
	req.Header.Set("Authorization", "Bearer chatgpt-token")
	req.Header.Set("chatgpt-account-id", "one")
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	return codexBySlug(t, rec.Body.Bytes()), rec.Header().Get("ETag")
}

func codexBySlug(t *testing.T, body []byte) map[string]map[string]any {
	t.Helper()
	var list struct {
		Models []map[string]any `json:"models"`
	}
	if err := json.Unmarshal(body, &list); err != nil {
		t.Fatalf("%v: %s", err, body)
	}
	out := map[string]map[string]any{}
	for _, m := range list.Models {
		slug, _ := m["slug"].(string)
		if out[slug] != nil {
			t.Errorf("%s is listed twice", slug)
		}
		out[slug] = m
	}
	return out
}

// seen is the slugs of list its picker shows.
func seenIn(list map[string]map[string]any) string {
	var out []string
	for slug, m := range list {
		if m["visibility"] == "list" {
			out = append(out, slug)
		}
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

// sleepy_bin_cat on X, on v0.1.7153: gpt-5.6-sol typed in the ChatGPT
// subscription still wasn't in Codex CLI's /model. ChatGPT's list has it,
// hidden, and Codex shows no hidden model; magpie took the list for one that
// offers it and added nothing. Its own entry is handed to Codex shown, all
// of it as ChatGPT sent it (a turn by magpie's id beside it, without the
// entry's tool search, carried every tool inline), and no other hidden one.
func TestCodexTypedHiddenModelShownAsItsOwn(t *testing.T) {
	f := codexHiding(t)
	s := New()
	before, tag := codexHanded(t, s)
	if got := seenIn(before); got != "gpt-6-luna gpt-6-sol" || before["gpt-5.6-sol"]["visibility"] != "hide" {
		t.Fatalf("before it is typed Codex shows %q", got)
	}

	typeCodexModels(t, "gpt-5.6-sol")
	list, typed := codexHanded(t, s)
	if got := seenIn(list); got != "gpt-5.6-sol gpt-6-luna gpt-6-sol" {
		t.Errorf("Codex's picker shows %q, want gpt-5.6-sol beside the two listed", got)
	}
	for slug := range list {
		if strings.Contains(slug, "/") {
			t.Errorf("%s stands beside Codex's own", slug)
		}
	}
	for _, slug := range []string{"gpt-5.6-terra", "codex-auto-review"} {
		if list[slug]["visibility"] != "hide" {
			t.Errorf("%s: visibility %v, want it hidden", slug, list[slug]["visibility"])
		}
	}
	var want map[string]any
	json.Unmarshal(mustJSON(codexHiddenEntry("gpt-5.6-sol", 3)), &want)
	want["visibility"] = "list"
	if !reflect.DeepEqual(list["gpt-5.6-sol"], want) {
		t.Errorf("its entry is\n%s\nwant ChatGPT's, shown\n%s", mustJSON(list["gpt-5.6-sol"]), mustJSON(want))
	}
	// Codex keeps its list until a turn's X-Models-Etag says otherwise
	if typed == tag || typed == "" {
		t.Errorf("the list's ETag is %q before and after the model was typed", typed)
	}

	// the bare slug, which Codex now sends, goes on as it came
	f.tried()
	req := httptest.NewRequest("POST", CodexPath+"/responses", strings.NewReader(`{"model":"gpt-5.6-sol","stream":true,"input":"reply ok"}`))
	req.Header.Set("Authorization", "Bearer chatgpt-token")
	req.Header.Set("chatgpt-account-id", "one")
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if got := f.tried(); rec.Code != 200 || got != "one:gpt-5.6-sol" || !strings.Contains(rec.Body.String(), "pong") {
		t.Errorf("status %d, asked %q: %s", rec.Code, got, rec.Body)
	}
	if got := rec.Header().Get("X-Models-Etag"); got != "" && got != typed {
		t.Errorf("a turn's X-Models-Etag is %q, the list's ETag %q", got, typed)
	}

	// taken out again, it is hidden again
	typeCodexModels(t)
	list, gone := codexHanded(t, s)
	if got := seenIn(list); got != "gpt-6-luna gpt-6-sol" {
		t.Errorf("taken out, Codex's picker shows %q", got)
	}
	if gone == typed {
		t.Errorf("the ETag stayed %q as the model was taken out", gone)
	}
}

// One picked before v0.1.7153, when no save said what was typed: the list
// has it hidden, so it could only have been typed, or picked while it was
// listed. It is shown without being typed again.
func TestCodexHiddenPickFromBeforeShown(t *testing.T) {
	codexHiding(t)
	p, err := provider.Find("codex")
	if err != nil {
		t.Fatal(err)
	}
	p.Models = []string{"gpt-6-sol", "gpt-5.6-sol", "gpt-5.5"}
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	if p, _ = provider.Find("codex"); len(p.ByHand) > 0 {
		t.Fatalf("saved as typed: %q", p.ByHand)
	}
	list, _ := codexHanded(t, New())
	// gpt-5.5, which the list hasn't at all, stays out (#4772)
	if got := seenIn(list); got != "gpt-5.6-sol gpt-6-sol" {
		t.Errorf("Codex's picker shows %q, want gpt-5.6-sol gpt-6-sol", got)
	}
}

// What the user turned off stays off: a typed model taken out of Codex's
// list, one disabled, and the subscription switched off.
func TestCodexTypedHiddenModelTurnedOff(t *testing.T) {
	for name, off := range map[string]func() error{
		"taken out of Codex's list": func() error { return provider.SetHiddenModels("codex", []string{"codex/gpt-5.6-sol"}) },
		"disabled":                  func() error { return provider.SetDisabledModels([]string{"codex/gpt-5.6-sol"}) },
		"the subscription off": func() error {
			p, err := provider.Find("codex")
			if err != nil {
				return err
			}
			p.Off = true
			return provider.Save(*p)
		},
	} {
		t.Run(name, func(t *testing.T) {
			codexHiding(t)
			typeCodexModels(t, "gpt-5.6-sol")
			s := New()
			if list, _ := codexHanded(t, s); !strings.Contains(seenIn(list), "gpt-5.6-sol") {
				t.Fatalf("not shown to begin with: %q", seenIn(list))
			}
			if err := off(); err != nil {
				t.Fatal(err)
			}
			if list, _ := codexHanded(t, s); strings.Contains(seenIn(list), "gpt-5.6") {
				t.Errorf("Codex's picker shows %q", seenIn(list))
			}
		})
	}
}

// Show Codex's own models off leaves the ones magpie serves on the ChatGPT
// account, a typed one among them as a listed one.
func TestCodexTypedHiddenModelWithOwnModelsOff(t *testing.T) {
	codexHiding(t)
	typeCodexModels(t, "gpt-5.6-sol")
	if err := provider.SetOwnModelsHidden("codex", true); err != nil {
		t.Fatal(err)
	}
	list, _ := codexHanded(t, New())
	if got := seenIn(list); got != "gpt-5.6-sol gpt-6-luna gpt-6-sol" {
		t.Errorf("Codex's picker shows %q", got)
	}
}

// The backend not answering, Codex's last list stands in, in which a typed
// model was handed shown: it stays so while it is typed, and is hidden
// again once it isn't, as the account's own list has it.
func TestCodexTypedHiddenModelInCodexsCache(t *testing.T) {
	codexHiding(t)
	sol := codexHiddenEntry("gpt-5.6-sol", 2)
	sol["visibility"] = "list"
	os.WriteFile(filepath.Join(os.Getenv("HOME"), ".codex", "models_cache.json"), mustJSON(map[string]any{
		"etag": `"v1"`, "client_version": "0.177.4", "models": []any{
			map[string]any{"slug": "gpt-6-sol", "display_name": "GPT-6-SOL", "visibility": "list", "priority": 1, "context_window": 272000},
			map[string]any{"slug": "gpt-6-luna", "display_name": "GPT-6-LUNA", "visibility": "list", "priority": 4, "context_window": 272000},
			sol, codexHiddenEntry("codex-auto-review", 3)}}), 0o600)
	provider.CodexBase = "http://127.0.0.1:1/backend-api/codex" // codexPool puts it back
	forgetCodexLists(t)
	s := New()
	if list, _ := codexHanded(t, s); list["gpt-5.6-sol"] == nil || seenIn(list) != "gpt-6-luna gpt-6-sol" {
		t.Errorf("not typed, Codex's picker shows %q", seenIn(list))
	}
	typeCodexModels(t, "gpt-5.6-sol")
	if list, _ := codexHanded(t, s); seenIn(list) != "gpt-5.6-sol gpt-6-luna gpt-6-sol" {
		t.Errorf("typed, Codex's picker shows %q", seenIn(list))
	}
}

// The Codex app's file (model_catalog_json) has the typed model as the
// CLI's list does, and a Codex with magpie as its provider has it by
// magpie's id.
func TestCodexTypedHiddenModelInEveryList(t *testing.T) {
	codexHiding(t)
	codexDeskReset(t)
	typeCodexModels(t, "gpt-5.6-sol")
	if _, ok := CodexDesktopCatalog(); !ok {
		codexDeskAsked(t)
	}
	b, ok := CodexDesktopCatalog()
	if !ok {
		t.Fatal("no list for the Codex app")
	}
	app := codexBySlug(t, b)
	if got := seenIn(app); got != "gpt-5.6-sol gpt-6-luna gpt-6-sol" {
		t.Errorf("the Codex app's file shows %q", got)
	}
	if app["gpt-5.6-sol"]["supports_search_tool"] != true || app["codex-auto-review"]["visibility"] != "hide" {
		t.Errorf("the app's entries: %s", mustJSON(app))
	}

	rec := httptest.NewRecorder()
	New().Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/v1/codex/models?client_version=0.177.4", nil))
	body, _ := io.ReadAll(rec.Body)
	got := codexBySlug(t, body)
	e := got["codex/gpt-5.6-sol"]
	if e["visibility"] != "list" {
		t.Fatalf("with magpie as its provider Codex is handed %q", seenIn(got))
	}
}

// Codex names the models a subagent may take in spawn_agent: a typed one
// ChatGPT hides is among them by its own slug.
func TestCodexTypedHiddenModelForSubagents(t *testing.T) {
	codexHiding(t)
	os.WriteFile(filepath.Join(os.Getenv("HOME"), ".codex", "models_cache.json"), mustJSON(map[string]any{
		"etag": `"v1"`, "client_version": "0.177.4", "models": []any{
			map[string]any{"slug": "gpt-6-sol", "display_name": "GPT-6-SOL", "visibility": "list", "priority": 1},
			codexHiddenEntry("gpt-5.6-sol", 2), codexHiddenEntry("gpt-5.6-terra", 3), codexHiddenEntry("codex-auto-review", 4)}}), 0o600)
	names := func() string {
		var out []string
		for _, c := range spawnChoices(httptest.NewRequest("POST", CodexPath+"/responses", nil), "gpt-6-sol", true) {
			out = append(out, c.slug)
		}
		return strings.Join(out, " ")
	}
	if got := names(); strings.Contains(got, "gpt-5.6") {
		t.Errorf("not typed, a subagent is offered %q", got)
	}
	typeCodexModels(t, "gpt-5.6-sol")
	if got := names(); !slices.Contains(strings.Fields(got), "gpt-5.6-sol") || strings.Contains(got, "terra") || strings.Contains(got, "codex/") || strings.Contains(got, "auto-review") {
		t.Errorf("typed, a subagent is offered %q", got)
	}
}
