package library

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
)

// Qoder's two BYOK builds use the URL lane, without installing bili's
// subscription launcher or changing another provider (#7884).
func TestBiliQoderThroughPrefix(t *testing.T) {
	for _, build := range []struct{ id, dir string }{
		{"qoder", ".qoder"},
		{"qoder-cn", ".qoder-cn"},
	} {
		t.Run(build.id, func(t *testing.T) {
			h := sandbox(t)
			f := newFakeBili(t, h)
			if err := provider.Save(provider.Provider{ID: "deepseek", Name: "DeepSeek", Chat: "http://127.0.0.1:1/v1", Key: "k", Models: []string{"pro"}}); err != nil {
				t.Fatal(err)
			}
			cfg := filepath.Join(h, build.dir, "settings.json")
			write(t, filepath.Join(h, build.dir, ".qoder-app-status.json"), `{"logged_in":true}`)
			gw := gateway.URL() + "/v1"
			write(t, cfg, `{"theme":"dark","model":{"name":"magpie/deepseek/pro"},"providers":{"magpie":{"baseUrl":"`+gw+`","apiKey":"`+gateway.TokenFor(build.id)+`","models":[]},"mine":{"baseUrl":"https://mine.example/v1"}}}`)
			serving, served, stopped := false, 0, 0
			serve, stop, health := biliServe, biliStop, biliServing
			biliServe = func(string) error { served++; serving = true; return nil }
			biliStop = func() { stopped++; serving = false }
			biliServing = func() bool { return serving }
			t.Cleanup(func() { biliServe, biliStop, biliServing = serve, stop, health })
			if on, ok := biliOnFor(t)[build.id]; !ok || on {
				t.Fatalf("%s offered %v, on %v", build.id, ok, on)
			}
			v, err := SetBili(build.id, true)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(v.Restart, []string{build.id}) || v.Backup == "" {
				t.Fatalf("restart %v, backup %q", v.Restart, v.Backup)
			}
			check := func(when, want string, on bool) {
				t.Helper()
				if u, _ := edit.GetJSON(cfg, "providers.magpie.baseUrl"); u != want || biliOnFor(t)[build.id] != on {
					t.Fatalf("%s: baseUrl %q, want %q, on %v", when, u, want, on)
				}
				if u, _ := edit.GetJSON(cfg, "providers.mine.baseUrl"); u != "https://mine.example/v1" {
					t.Fatalf("%s: own provider = %q", when, u)
				}
			}
			check("on", biliPrefix+gw, true)
			serving = false
			keepBiliServe(context.Background())
			if served != 2 {
				t.Fatalf("bili started %d times, want 2", served)
			}
			if _, err := SetBili(build.id, false); err != nil {
				t.Fatal(err)
			}
			check("off", gw, false)
			if stopped != 1 || len(filter(f.runs, "plugin install", "plugin remove")) != 0 {
				t.Fatalf("stopped %d, bili ran %v", stopped, f.runs)
			}
		})
	}
}
