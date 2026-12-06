package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// reloadHost stands in for the plugin host while it is started again: each
// listing Cached starts is told on asked, then waits for what answer says,
// a list the host gives (kept as a real listing is) or an error.
type reloadHost struct {
	asked  chan struct{}
	answer chan func(epoch uint64) error
}

func reloadSandbox(t *testing.T) *reloadHost {
	t.Helper()
	storeSandbox(t)
	// a Bun is at hand, as Cached's check needs to start a listing: the
	// replaced ask never runs it
	t.Setenv("MAGPIE_BUN", "bun-not-really")
	writeList(t, `{"plugins":[{"spec":"dumate-auth"}]}`)
	h := &reloadHost{asked: make(chan struct{}, 8), answer: make(chan func(uint64) error)}
	quit := make(chan struct{})
	orig, origTries, origBackoff := refreshProviders, refreshTries, refreshBackoff
	refreshProviders = func(ctx context.Context, epoch uint64) error {
		h.asked <- struct{}{}
		select {
		case f := <-h.answer:
			return f(epoch)
		case <-ctx.Done():
			return ctx.Err()
		case <-quit:
			return context.Canceled
		}
	}
	refreshTries, refreshBackoff = 1, time.Millisecond
	t.Cleanup(func() {
		close(quit) // a listing still waiting for the host ends with the test
		Settle()
		Told()
		refreshProviders, refreshTries, refreshBackoff = orig, origTries, origBackoff
	})
	UseCached(nil) // nothing another test kept
	checkList()    // the plugins as they are now are the ones seen
	// the host's first listing, kept and written as every listing is
	keepProviders([]Provider{dumate("glm-53", "qwen4-max", "kimi-k3")}, nil)
	provMu.Lock()
	provGood, provTried = true, true
	provMu.Unlock()
	return h
}

func dumate(models ...string) Provider {
	p := Provider{ID: "dumate", Spec: "dumate-auth", Name: "Dumate"}
	for _, m := range models {
		p.Models = append(p.Models, Model{ID: m, Name: m})
	}
	return p
}

// reloadModels is the ids Cached gives the dumate provider, nil when it
// gives no such provider.
func reloadModels() []string {
	for _, p := range Cached() {
		if p.ID == "dumate" {
			ids := []string{}
			for _, m := range p.Models {
				ids = append(ids, m.ID)
			}
			return ids
		}
	}
	return nil
}

// reloadPlugins is the host started again as an auto-update does it: bun's
// package.json in Dir() is written anew.
func reloadPlugins(t *testing.T, version string) {
	t.Helper()
	if err := os.MkdirAll(Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(Dir(), "package.json")
	if err := os.WriteFile(p, []byte(`{"dependencies":{"dumate-auth":"`+version+`"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	// a stamp of its own, however coarse the file system's clock
	at := time.Now().Add(time.Duration(len(version)) * time.Minute)
	if err := os.Chtimes(p, at, at); err != nil {
		t.Fatal(err)
	}
}

// staleProviders leaves plugin-providers.json as an older listing that is
// short glm-53, with a time before this magpie's own list: what a write
// Windows refused leaves behind.
func staleProviders(t *testing.T) {
	t.Helper()
	b, err := json.Marshal([]Provider{dumate("qwen4-max", "kimi-k3")})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(providersPath(), b, 0o600); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-time.Hour)
	if err := os.Chtimes(providersPath(), at, at); err != nil {
		t.Fatal(err)
	}
}

func (h *reloadHost) waitAsked(t *testing.T) {
	t.Helper()
	select {
	case <-h.asked:
	case <-time.After(10 * time.Second):
		t.Fatal("the plugins changed, and no listing was started")
	}
}

func wantModels(t *testing.T, when string, want ...string) {
	t.Helper()
	got := reloadModels()
	if !slices.Equal(got, want) {
		t.Fatalf("%s: the plugin's models are %v, want %v", when, got, want)
	}
}

// TestReloadKeepsPluginModels (#7863): while the plugin host is started
// again (a plugin updated in the background, or magpie plugin update in a
// terminal), /v1/models, the agents' lists and the pickers kept only what
// plugin-providers.json said. Missing, or older than the list this magpie
// kept (a write Windows refused), two of a plugin's models left every list
// for minutes, though a request to one was still answered. The list kept
// stays until the host started again lists its own, and stays through a
// listing that fails.
func TestReloadKeepsPluginModels(t *testing.T) {
	for _, tc := range []struct {
		name string
		disk func(t *testing.T)
	}{
		{"file missing", func(t *testing.T) { _ = os.Remove(providersPath()) }},
		{"file older", staleProviders},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := reloadSandbox(t)
			wantModels(t, "listed", "glm-53", "qwen4-max", "kimi-k3")

			tc.disk(t)
			reloadPlugins(t, "0.2.0")
			wantModels(t, "as the host starts again", "glm-53", "qwen4-max", "kimi-k3")
			h.waitAsked(t)
			wantModels(t, "while the host lists them", "glm-53", "qwen4-max", "kimi-k3")

			// the host started again answers: its own list is the one
			h.answer <- func(epoch uint64) error {
				keepProviders([]Provider{dumate("glm-53", "qwen4-max", "kimi-k3", "glm-6")}, &epoch)
				return nil
			}
			Refreshed()
			wantModels(t, "once the host listed them", "glm-53", "qwen4-max", "kimi-k3", "glm-6")

			// a listing that fails keeps the last good list
			tc.disk(t)
			reloadPlugins(t, "0.2.1")
			wantModels(t, "as the host starts again", "glm-53", "qwen4-max", "kimi-k3", "glm-6")
			h.waitAsked(t)
			h.answer <- func(uint64) error { return errors.New("host exited") }
			Refreshed()
			wantModels(t, "after a listing failed", "glm-53", "qwen4-max", "kimi-k3", "glm-6")
		})
	}
}

// TestReloadDropsRemovedPlugin: what a reload keeps is a plugin still on.
// One removed or switched off leaves the lists at once, before any host
// has listed anything.
func TestReloadDropsRemovedPlugin(t *testing.T) {
	for _, tc := range []struct{ name, list string }{
		{"removed", `{"plugins":[]}`},
		{"switched off", `{"plugins":[{"spec":"dumate-auth","off":true}]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reloadSandbox(t)
			wantModels(t, "listed", "glm-53", "qwen4-max", "kimi-k3")
			writeList(t, tc.list)
			at := time.Now().Add(time.Minute)
			if err := os.Chtimes(listPath(), at, at); err != nil {
				t.Fatal(err)
			}
			if got := reloadModels(); got != nil {
				t.Fatalf("the plugin was %s, and its models %v are still listed", tc.name, got)
			}
		})
	}
}

// TestReloadTakesAnotherMagpiesList: the providers another magpie listed
// and wrote after this one's list (magpie plugin update in a terminal) are
// the ones known while this magpie's host lists them, as before.
func TestReloadTakesAnotherMagpiesList(t *testing.T) {
	h := reloadSandbox(t)
	b, err := json.Marshal([]Provider{dumate("glm-53", "qwen4-max", "kimi-k3", "glm-6")})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(providersPath(), b, 0o600); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(time.Hour)
	if err := os.Chtimes(providersPath(), at, at); err != nil {
		t.Fatal(err)
	}
	reloadPlugins(t, "0.2.0")
	wantModels(t, "after another magpie listed them", "glm-53", "qwen4-max", "kimi-k3", "glm-6")
	h.waitAsked(t)
	h.answer <- func(uint64) error { return errors.New("host exited") }
	Refreshed()
	wantModels(t, "after this host's listing failed", "glm-53", "qwen4-max", "kimi-k3", "glm-6")
}
