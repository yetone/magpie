package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

// bothAPIs is a vendor serving the Qwen presets' two APIs, compatible
// mode's chat completions and the Anthropic-compatible Messages API. It
// records each request's path and model and answers on the API asked.
type bothAPIs struct {
	sync.Mutex
	asked []string // path + " " + model
}

func (d *bothAPIs) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	d.Lock()
	d.asked = append(d.asked, r.URL.Path+" "+gjson.GetBytes(b, "model").String())
	d.Unlock()
	w.Header().Set("Content-Type", "text/event-stream")
	if strings.HasSuffix(r.URL.Path, "/messages") {
		io.WriteString(w, anthropicReply())
		return
	}
	io.WriteString(w, chatReply)
}

func (d *bothAPIs) took() []string {
	d.Lock()
	defer d.Unlock()
	out := d.asked
	d.asked = nil
	return out
}

// Claude Code asking the Qwen preset for a model Alibaba forwards to its
// own vendor (kimi/kimi-k3.1-pro) is answered on compatible mode's chat
// completions, under the name it was given, slash and case kept: Model
// Studio's Messages API serves only the models Alibaba deploys itself and
// said "The model `kimi/kimi-k3.1-pro` does not exist" (#10597,
// flyyang100). Alibaba's own models stay on Messages, and so does a
// slashed name at another vendor whose Messages API serves it (OpenRouter).
func TestDashScopeVendorModelsOnChat(t *testing.T) {
	noRests()
	t.Cleanup(noRests)
	t.Setenv("XDG_CONFIG_HOME", testenv.TempDir(t))
	t.Setenv("XDG_CACHE_HOME", testenv.TempDir(t))
	d := &bothAPIs{}
	up := httptest.NewServer(d)
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "qwen-cn", Name: "Qwen (China)", Preset: "qwen-cn", Key: "k",
		Models: []string{"kimi/kimi-k3.1-pro", "MiniMax/MiniMax-M4", "ZHIPU/GLM-5.4", "qwen3.8-max"},
		Chat:   up.URL + "/compatible-mode/v1", Anthropic: up.URL + "/apps/anthropic"}); err != nil {
		t.Fatal(err)
	}
	if err := provider.Save(provider.Provider{ID: "openrouter", Name: "OpenRouter", Preset: "openrouter", Key: "k",
		Models: []string{"moonshotai/kimi-k3"}, Chat: up.URL + "/api/v1", Anthropic: up.URL + "/api"}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ model, want string }{
		{"kimi/kimi-k3.1-pro", "/compatible-mode/v1/chat/completions kimi/kimi-k3.1-pro"},
		{"qwen-cn/kimi/kimi-k3.1-pro", "/compatible-mode/v1/chat/completions kimi/kimi-k3.1-pro"},
		{"MiniMax/MiniMax-M4", "/compatible-mode/v1/chat/completions MiniMax/MiniMax-M4"},
		{"qwen-cn/ZHIPU/GLM-5.4", "/compatible-mode/v1/chat/completions ZHIPU/GLM-5.4"},
		{"qwen3.8-max", "/apps/anthropic/v1/messages qwen3.8-max"},
		{"openrouter/moonshotai/kimi-k3", "/api/v1/messages moonshotai/kimi-k3"},
	} {
		code, body := postTo(t, New(), "/v1/messages", `{"model":"`+c.model+`","max_tokens":16,"stream":true,"messages":[{"role":"user","content":"hi"}]}`)
		got := d.took()
		if code != 200 || !strings.Contains(body, "OK") || !slices.Equal(got, []string{c.want}) {
			t.Errorf("%s: %d, asked %q, want %q: %.300s", c.model, code, got, c.want, body)
		}
	}
}
