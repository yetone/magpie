package plugin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// geminiRisk is magpie-gemini-app 0.6.2's own note, as npm has its
// package.json (2026-12-24).
const geminiRisk = "Google 可能封禁在 Gemini 之外使用的 Gemini App 账号。本插件通过 Gemini App 的非公开接口转发请求，可能被 Google 视为第三方使用并停用账号，请使用丢了也不心疼的账号。"

// A plugin that isn't installed carries the ban risk its package.json
// declares wherever Discover finds it, so its card is marked before
// Install (qtwaiter on X): npm's latest (a listing's), a search's hit, and
// a repository tagged on GitHub.
func TestListedPluginsCarryRisk(t *testing.T) {
	gemini := `"magpie":{"providers":{"gemini-app":{"risk":"` + geminiRisk + `"}}}`
	declared := BanRisk{Risk: true, RiskNote: geminiRisk, RiskOf: "gemini-app"}

	var l npmLatest
	if err := json.Unmarshal([]byte(`{"version":"0.6.2",`+gemini+`}`), &l); err != nil {
		t.Fatal(err)
	}
	if got := npmOf(l).BanRisk; got != declared {
		t.Errorf("npm's latest: %+v", got)
	}

	n := &kindNPM{pkgs: map[string][]byte{
		"magpie-gemini-app@0.6.2": []byte(`{"name":"magpie-gemini-app","version":"0.6.2","main":"index.js",` + gemini + `}`),
		"magpie-plain@1.0.0":      []byte(`{"name":"magpie-plain","version":"1.0.0","magpie":{"providers":{"plain":{"risk":true}}}}`),
		"magpie-none@1.0.0":       []byte(`{"name":"magpie-none","version":"1.0.0","magpie":{"providers":{"none":{"risk":false}}}}`),
		// a field of another shape is no risk, and the hit is read all the same
		"magpie-odd@1.0.0": []byte(`{"name":"magpie-odd","version":"1.0.0","magpie":{"middleware":"mw.js","providers":["odd"]}}`),
	}, asked: map[string]int{}}
	n.serve(t)
	// the second time from what was kept
	for range 2 {
		hits := []Hit{}
		for _, nv := range []string{"magpie-gemini-app@0.6.2", "magpie-plain@1.0.0", "magpie-none@1.0.0", "magpie-odd@1.0.0"} {
			name, v, _ := strings.Cut(nv, "@")
			hits = append(hits, Hit{Package: name, NPM: NPM{Version: v}})
		}
		npmKinds(context.Background(), hits)
		for i, want := range []BanRisk{declared, {Risk: true, RiskOf: "plain"}, {}, {}} {
			if hits[i].BanRisk != want || hits[i].KindUnknown {
				t.Errorf("%s: %+v (unknown %v), want %+v", hits[i].Package, hits[i].BanRisk, hits[i].KindUnknown, want)
			}
		}
		if hits[3].Kind != "middleware" {
			t.Errorf("magpie-odd's kind = %q", hits[3].Kind)
		}
		// as the page gets it
		b, _ := json.Marshal(hits[1])
		if !strings.Contains(string(b), `"risk":true,"riskOf":"plain"`) {
			t.Errorf("JSON = %s", b)
		}
		if b, _ = json.Marshal(hits[2]); strings.Contains(string(b), "risk") {
			t.Errorf("JSON = %s", b)
		}
	}

	tagged := func(pkg, npm string) BanRisk {
		t.Helper()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case strings.HasSuffix(r.URL.Path, "/"+PluginFile), npm == "" && strings.HasPrefix(r.URL.Path, "/npm/"):
				http.Error(w, `"Not Found"`, 404)
			case strings.HasSuffix(r.URL.Path, "/package.json"):
				w.Write([]byte(`{"name":"magpie-gemini-app","version":"0.6.2","main":"index.js",` + pkg + `}`))
			case strings.HasPrefix(r.URL.Path, "/npm/"):
				w.Write([]byte(`{"version":"0.6.1","main":"index.js","repository":"github:someone/magpie-gemini-app",` + npm + `}`))
			default:
				w.Write([]byte("module.exports = {}"))
			}
		}))
		defer srv.Close()
		raw, reg := githubRaw, npmRegistry
		githubRaw, npmRegistry = srv.URL+"/raw", srv.URL+"/npm"
		defer func() { githubRaw, npmRegistry = raw, reg }()
		got, keep, _, err := readTagged(context.Background(), Tagged{Spec: "github:someone/magpie-gemini-app", Repo: "someone/magpie-gemini-app"}, "main")
		if err != nil || !keep {
			t.Fatalf("%s: %v kept %v", pkg, err, keep)
		}
		return got.BanRisk
	}
	plain := `"magpie":{"providers":{"gemini-app":{"risk":true}}}`
	none := `"magpie":{"name":"Gemini App"}`
	for _, c := range []struct {
		pkg, npm string
		want     BanRisk
	}{
		{gemini, "", declared},
		{none, "", BanRisk{}},
		// npm's copy is the one installed, and it can't take a warning away
		{plain, gemini, declared},
		{gemini, none, declared},
		{`"magpie":{"providers":"gemini-app"}`, "", BanRisk{}},
	} {
		if got := tagged(c.pkg, c.npm); got != c.want {
			t.Errorf("tagged %s, npm %s: %+v, want %+v", c.pkg, c.npm, got, c.want)
		}
	}
}
