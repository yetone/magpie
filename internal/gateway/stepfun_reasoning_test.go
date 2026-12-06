package gateway

import (
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/provider"
)

// StepFun's step-5 models read reasoning_content in common Chat
// Completions clients only when asked for reasoning_format deepseek-style
// (#8408). The official Chat endpoint gets it by default for those models
// alone, keeping any format the user set.
func TestStepFunReasoningFormat(t *testing.T) {
	t.Run("official chat models", func(t *testing.T) {
		for _, model := range []string{"step-5", "step-5-preview"} {
			t.Run(model, func(t *testing.T) {
				f := &fake{t: t, reply: chatReply}
				setupStepFun(t, provider.Chat, f)
				code, body := post(t, "/v1/chat/completions", `{"model":"`+model+`","messages":[{"role":"user","content":"hi"}]}`)
				if code != http.StatusOK {
					t.Fatalf("status %d: %s", code, body)
				}
				if got := gjson.GetBytes(f.got, "reasoning_format").String(); got != "deepseek-style" {
					t.Errorf("reasoning_format %q in %s", got, f.got)
				}
			})
		}
	})

	t.Run("explicit format", func(t *testing.T) {
		f := &fake{t: t, reply: chatReply}
		setupStepFun(t, provider.Chat, f)
		const messages = `[{"role":"assistant","content":"done"}]`
		code, body := post(t, "/v1/chat/completions", `{"model":"step-5","reasoning_format":"general","messages":`+messages+`}`)
		if code != http.StatusOK {
			t.Fatalf("status %d: %s", code, body)
		}
		if got := gjson.GetBytes(f.got, "reasoning_format").String(); got != "general" {
			t.Errorf("explicit reasoning_format %q in %s", got, f.got)
		}
		if got := gjson.GetBytes(f.got, "messages").Raw; got != messages {
			t.Errorf("messages changed to %s", got)
		}
	})

	t.Run("extra body format", func(t *testing.T) {
		f := &fake{t: t, reply: chatReply}
		setupStepFun(t, provider.Chat, f)
		withExtraBody(t, "fake", `{"reasoning_format":"general"}`)
		code, body := post(t, "/v1/chat/completions", `{"model":"step-5","messages":[{"role":"user","content":"hi"}]}`)
		if code != http.StatusOK {
			t.Fatalf("status %d: %s", code, body)
		}
		if got := gjson.GetBytes(f.got, "reasoning_format").String(); got != "general" {
			t.Errorf("extra body reasoning_format %q in %s", got, f.got)
		}
	})

	t.Run("other model", func(t *testing.T) {
		f := &fake{t: t, reply: chatReply}
		setupStepFun(t, provider.Chat, f)
		code, body := post(t, "/v1/chat/completions", `{"model":"step-4","messages":[{"role":"user","content":"hi"}]}`)
		if code != http.StatusOK {
			t.Fatalf("status %d: %s", code, body)
		}
		if gjson.GetBytes(f.got, "reasoning_format").Exists() {
			t.Errorf("another model got reasoning_format: %s", f.got)
		}
	})

	t.Run("other provider", func(t *testing.T) {
		f := &fake{t: t, reply: chatReply}
		setup(t, provider.Chat, f)
		p, err := provider.Find("fake")
		if err != nil {
			t.Fatal(err)
		}
		p.Models = append(p.Models, "step-5")
		if err := provider.Save(*p); err != nil {
			t.Fatal(err)
		}
		code, body := post(t, "/v1/chat/completions", `{"model":"step-5","messages":[{"role":"user","content":"hi"}]}`)
		if code != http.StatusOK {
			t.Fatalf("status %d: %s", code, body)
		}
		if gjson.GetBytes(f.got, "reasoning_format").Exists() {
			t.Errorf("another provider got reasoning_format: %s", f.got)
		}
	})

	t.Run("responses", func(t *testing.T) {
		f := &fake{t: t, reply: responsesReply, ctype: "application/json"}
		setupStepFun(t, provider.Responses, f)
		code, body := post(t, "/v1/responses", `{"model":"step-5","input":"hi"}`)
		if code != http.StatusOK {
			t.Fatalf("status %d: %s", code, body)
		}
		if gjson.GetBytes(f.got, "reasoning_format").Exists() {
			t.Errorf("Responses got reasoning_format: %s", f.got)
		}
	})

	t.Run("messages", func(t *testing.T) {
		f := &fake{t: t, reply: anthropicReply()}
		setupStepFun(t, provider.Anthropic, f)
		code, body := post(t, "/v1/messages", `{"model":"step-5","max_tokens":16,"messages":[{"role":"user","content":"hi"}]}`)
		if code != http.StatusOK {
			t.Fatalf("status %d: %s", code, body)
		}
		if gjson.GetBytes(f.got, "reasoning_format").Exists() {
			t.Errorf("Messages got reasoning_format: %s", f.got)
		}
	})
}

// setupStepFun saves a provider on StepFun's official host, connected to a
// local TLS server as the provider's Resolve setting allows. The request
// keeps the official Host and TLS name while the test stays offline.
func setupStepFun(t *testing.T, proto provider.Protocol, f *fake) {
	t.Helper()
	noRests()
	t.Cleanup(noRests)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	up := httptest.NewTLSServer(f)
	t.Cleanup(up.Close)
	u, err := url.Parse(up.URL)
	if err != nil {
		t.Fatal(err)
	}
	_, port, err := net.SplitHostPort(u.Host)
	if err != nil {
		t.Fatal(err)
	}
	p := provider.Provider{
		ID: "fake", Name: "StepFun", Key: "k",
		Models:      []string{"step-5", "step-5-preview", "step-4"},
		InsecureTLS: true,
		Resolve:     map[string][]string{"api.stepfun.com": {"127.0.0.1:" + port}},
	}
	switch proto {
	case provider.Chat:
		p.Chat = "https://api.stepfun.com/v1"
	case provider.Responses:
		p.Responses = "https://api.stepfun.com/v1"
	case provider.Anthropic:
		p.Anthropic = "https://api.stepfun.com"
	}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
}
