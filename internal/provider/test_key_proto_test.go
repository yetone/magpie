package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/agentenv"
	"github.com/yetone/magpie/internal/settings"
)

// #10474: when a multi-protocol provider's only enabled key is pinned to
// Anthropic, Test falls back from the default Chat protocol to Anthropic
// instead of failing with "no key that's on sees this model".
func TestModelsUsesPinnedAnthropicKey(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	t.Setenv("APPDATA", filepath.Join(h, "AppData", "Roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(h, "AppData", "Local"))
	for _, v := range agentenv.Vars {
		t.Setenv(v, "")
	}
	s := settings.Load()
	s.ModelAPIs = map[string]string{"multi/resp-only": string(Responses)}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	var paths []string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"id":"msg_1","type":"message","role":"assistant","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn"}`))
	}))
	defer up.Close()

	p := Provider{
		ID:          "multi",
		Name:        "Multi",
		Chat:        up.URL + "/v1",
		Responses:   up.URL + "/v1",
		Anthropic:   up.URL,
		Key:         "sk-ant-only",
		KeyProtocol: Anthropic,
		Models:      []string{"glm-5.3", "resp-only"},
	}

	got := p.testOne(context.Background(), "glm-5.3")
	if !got.OK || got.Protocol != Anthropic {
		t.Fatalf("glm-5.3 = %+v (paths %v), want OK on anthropic", got, paths)
	}
	if len(paths) == 0 || !strings.HasSuffix(paths[0], "/messages") {
		t.Fatalf("expected /messages probe, got %v", paths)
	}

	// A model explicitly pinned to Responses is not probed with an Anthropic-only key.
	pinned := p.testOne(context.Background(), "resp-only")
	if pinned.OK || pinned.Protocol != Responses || !strings.Contains(pinned.Error, "no key that's on sees this model") {
		t.Fatalf("resp-only = %+v, want error on responses", pinned)
	}
}
