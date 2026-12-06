package provider

import (
	"bytes"
	"testing"

	"github.com/tidwall/gjson"
)

func TestWithStepFunReasoningFormat(t *testing.T) {
	p := Provider{Chat: "https://api.stepfun.com/v1"}
	body := []byte(" \n{\"model\":\"step-5\",\"messages\":[{\"role\":\"user\",\"content\":\"a<b>&c\"}]}")
	out := p.WithStepFunReasoningFormat(body, Chat)
	if got := gjson.GetBytes(out, "reasoning_format").String(); got != "deepseek-style" {
		t.Errorf("reasoning_format %q in %s", got, out)
	}
	if !bytes.Contains(out, []byte(`"messages":[{"role":"user","content":"a<b>&c"}]`)) {
		t.Errorf("messages changed in %s", out)
	}
	for _, c := range []struct {
		name string
		body string
	}{
		{"preview", `{"model":"step-5-preview"}`},
		{"empty object", `{}`},
		{"explicit", `{"model":"step-5","reasoning_format":null}`},
		{"another model", `{"model":"step-4"}`},
		{"invalid", `{`},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := p.WithStepFunReasoningFormat([]byte(c.body), Chat)
			if c.name == "preview" {
				if gjson.GetBytes(got, "reasoning_format").String() != "deepseek-style" {
					t.Errorf("preview got %s", got)
				}
				return
			}
			if !bytes.Equal(got, []byte(c.body)) {
				t.Errorf("got %s, want unchanged", got)
			}
		})
	}
}
