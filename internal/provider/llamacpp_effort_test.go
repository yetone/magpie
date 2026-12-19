package provider

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
)

// llama-server b13030 with a Qwen4 GGUF, shortened to the parts of
// /props that name the levels and the template's separate off switch.
const llamaCppProps = `{"model_alias":"qwen.gguf","chat_template_caps":{"supports_reasoning_effort":true,"reasoning_effort_levels":["low","high","xhigh"],"reasoning_effort_rejected":["minimal","medium","max"]},"chat_template":"{%- elif enable_thinking -%}\n    {%- else -%}{%- set effort = 'off' -%}{%- endif -%}"}`

func TestLlamaCppTemplateLevels(t *testing.T) {
	detectHome(t)
	models := llamaCppFixture(t, "llamacpp-server-1.1.1-models.json")
	var reads atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer k" || r.Header.Get("X-Local") != "yes" {
			t.Errorf("missing list auth or wrong method on %s %s", r.Method, r.URL.Path)
		}
		switch r.URL.Path {
		case "/local/v1/models":
			w.Write(models)
		case "/local/props":
			reads.Add(1)
			fmt.Fprint(w, llamaCppProps)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	for _, preset := range []string{LlamaCppPreset, ""} {
		p := Provider{ID: "local" + preset, Name: "Local", Preset: preset, Chat: srv.URL + "/local/v1", Key: "k", Headers: map[string]string{"X-Local": "yes"}}
		want := []string{"none", "low", "high", "xhigh"}
		ms, err := p.Fetch(context.Background())
		if err != nil || len(ms) != 1 || !ms[0].Reasoning || !slices.Equal(ms[0].Efforts, want) {
			t.Fatalf("%s list: %+v, %v; want reasoning with %v", p.ID, ms, err, want)
		}
		if n := reads.Swap(0); n != 1 {
			t.Errorf("%d /props reads at refresh, want 1", n)
		}
		live := catalog.LiveByID(p.ID, "qwen.gguf")
		if len(live) != 1 || !slices.Equal(live[0].Efforts, want) || !slices.Equal(p.Efforts("qwen.gguf"), want) {
			t.Errorf("%s: template levels lost after fetch: %v", p.ID, p.Efforts("qwen.gguf"))
		}
		decorated := catalog.Decorate(live, []catalog.Model{{ID: "qwen.gguf", Efforts: []string{"medium", "max"}}})
		if !slices.Equal(decorated[0].Efforts, want) {
			t.Errorf("catalog overrode the template: %v", decorated[0].Efforts)
		}
		if reads.Load() != 0 {
			t.Error("looked up /props again on a model read")
		}
	}
}

func TestLlamaCppPropsOnlyForItsModel(t *testing.T) {
	detectHome(t)
	const one = `{"data":[{"id":"a"}]}`
	const two = `{"data":[{"id":"a"},{"id":"b"}]}`
	const caps = `"chat_template_caps":{"supports_reasoning_effort":true,"reasoning_effort_levels":["low","high"]}`
	for _, c := range []struct {
		name, preset, models, props string
		status                      int
		wantA, wantB                []string
		skip                        bool
	}{
		{"not llama.cpp", "", one, `{` + caps + `}`, 200, nil, nil, true},
		{"no props", LlamaCppPreset, one, `{` + caps + `}`, 404, nil, nil, false},
		{"bad props", LlamaCppPreset, one, `{`, 200, nil, nil, false},
		{"disabled", LlamaCppPreset, one, `{"chat_template_caps":{"supports_reasoning_effort":false,"reasoning_effort_levels":["high"]}}`, 200, nil, nil, false},
		{"other alias", LlamaCppPreset, one, llamaCppProps, 200, nil, nil, false},
		{"ambiguous", LlamaCppPreset, two, `{` + caps + `}`, 200, nil, nil, false},
		{"one template", LlamaCppPreset, two, `{"model_alias":"b",` + caps + `}`, 200, nil, []string{"low", "high"}, false},
		{"no invented off", LlamaCppPreset, one, `{` + caps + `}`, 200, []string{"low", "high"}, nil, false},
		{"off rejected in template", LlamaCppPreset, one, `{"chat_template":"{%- if enable_thinking and reasoning_effort == 'off' -%}{{ raise_exception('no') }}{%- endif -%}",` + caps + `}`, 200, []string{"low", "high"}, nil, false},
		{"off listed", LlamaCppPreset, one, `{"chat_template_caps":{"reasoning_effort_levels":["off","low","high"]}}`, 200, []string{"none", "low", "high"}, nil, false},
		{"rejected and unknown", LlamaCppPreset, one, `{"chat_template_caps":{"supports_reasoning_effort":true,"reasoning_effort_levels":["max","high","high","custom"],"reasoning_effort_rejected":["max"]}}`, 200, []string{"high"}, nil, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v1/models":
					fmt.Fprint(w, c.models)
				case "/props":
					if c.skip {
						t.Error("asked another server for /props")
					}
					w.WriteHeader(c.status)
					fmt.Fprint(w, c.props)
				default:
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			p := Provider{ID: "local", Name: "Local", Preset: c.preset, Chat: srv.URL + "/v1"}
			ms, err := p.List(context.Background())
			if err != nil || len(ms) < 1 || !slices.Equal(ms[0].Efforts, c.wantA) || c.models == two && (len(ms) != 2 || !slices.Equal(ms[1].Efforts, c.wantB)) {
				t.Fatalf("list: %+v %v; want levels a=%v b=%v", ms, err, c.wantA, c.wantB)
			}
		})
	}
}

// Levels kept of a model's own, on a server without /props, narrow the
// menu only: they don't put the effort into template arguments.
func TestLlamaCppNarrowedMenuIsNoTemplate(t *testing.T) {
	detectHome(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" {
			fmt.Fprint(w, `{"data":[{"id":"a","owned_by":"llamacpp","supported_reasoning_levels":["low","high"]}]}`)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	p := Provider{ID: "lc", Name: "Local", Preset: LlamaCppPreset, Chat: srv.URL + "/v1", Models: []string{"a"}}
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Fetch(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(p.Known("a"), []string{"low", "high"}) {
		t.Fatalf("listed levels: %v", p.Known("a"))
	}
	if err := SetModelEfforts("lc/a", []string{"low"}); err != nil {
		t.Fatal(err)
	}
	ctx := WithModel(context.Background(), "lc", "a")
	if effort, off := p.LlamaCppTemplate(ctx); effort || off {
		t.Errorf("a narrowed menu turned on template arguments: effort=%v off=%v", effort, off)
	}
	override := "none,low"
	if err := SetModelSpec("lc/a", SpecChange{ReasoningOverride: &override}); err != nil {
		t.Fatal(err)
	}
	if effort, off := p.LlamaCppTemplate(ctx); !effort || !off {
		t.Errorf("levels set by hand: effort=%v off=%v, want both", effort, off)
	}
}
