package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
)

// kun-qian #11158: a model AWS launched since the preset was written wasn't
// in a Bedrock provider's list till magpie's next release.

// bedrockDocs is models.dev's amazon-bedrock as these tests have it, by id
// with the day it came out: rows of the real one (2026-12-24), one of each
// kind there is.
var bedrockDocs = map[string]string{
	"global.anthropic.claude-opus-5-5": "2026-11-04", "us.anthropic.claude-opus-5-5": "2026-11-04", "eu.anthropic.claude-opus-5-5": "2026-11-04", "anthropic.claude-opus-5-5": "2026-11-04",
	"global.anthropic.claude-opus-5-6": "2026-12-21", "us.anthropic.claude-opus-5-6": "2026-12-21",
	"eu.anthropic.claude-haiku-5-5": "2026-11-18", "global.anthropic.claude-sonnet-4-6": "2026-02-17", "global.anthropic.claude-fable-5": "2026-06-09",
	"global.openai.gpt-6.2-astra": "2026-11-17", "us.openai.gpt-6.2-astra": "2026-11-17", "openai.gpt-6.2-astra": "2026-11-17",
	"global.openai.gpt-6.1-sol": "2026-09-29", "global.openai.gpt-6.1-terra": "2026-10-26", "openai.gpt-6.1-terra": "2026-10-26",
	"global.openai.gpt-5.6-sol": "2026-07-09", "global.openai.gpt-5.6-terra": "2026-07-09", "global.openai.gpt-5.6-luna": "2026-07-09", "in.openai.gpt-5.6-luna": "2026-07-09",
	"openai.gpt-5.5": "2026-04-23", "openai.gpt-5.4": "2026-03-05", "xai.grok-4.3": "2026-04-17",
	"global.xai.grok-4.7": "2026-09-21", "us.xai.grok-4.7": "2026-09-21", "global.xai.grok-4.6": "2026-08-12",
	"global.moonshotai.kimi-k3.1": "2026-10-23", "us.moonshotai.kimi-k3.1": "2026-10-23", "global.moonshotai.kimi-k3": "deprecated",
	"global.amazon.ergo-1.0": "2026-12-01", "us.amazon.ergo-1.0": "2026-12-01",
	"global.zai.glm-5.4": "2026-12-04", "us.amazon.nova-pro-v1:0": "2024-12-03", "us-gov.openai.gpt-oss-120b-1:0": "2025-08-05",
	"mistral.magistral-small-2509": "2025-12-02", "qwen.qwen3-next-80b-a3b": "2025-09-18",
}

// bedrockTen are the ten models AWS serves on bedrock-runtime that the
// preset doesn't name, the newest first.
var bedrockTen = []string{"global.amazon.ergo-1.0", "global.openai.gpt-6.2-astra", "global.openai.gpt-6.1-terra", "global.moonshotai.kimi-k3.1",
	"global.openai.gpt-6.1-sol", "global.xai.grok-4.7", "global.xai.grok-4.6",
	"global.openai.gpt-5.6-luna", "global.openai.gpt-5.6-sol", "global.openai.gpt-5.6-terra"}

func bedrockNewHome(t *testing.T) {
	t.Helper()
	azureHome(t)
	ms := map[string]any{}
	for id, day := range bedrockDocs {
		m := map[string]any{"id": id, "name": id, "release_date": day, "cost": map[string]any{"input": 1, "output": 2},
			"limit": map[string]any{"context": 400000, "output": 64000}, "modalities": map[string]any{"input": []string{"text"}, "output": []string{"text"}}}
		if day == "deprecated" {
			m["release_date"], m["status"] = "2026-07-20", "deprecated"
		}
		ms[id] = m
	}
	b, err := json.Marshal(map[string]any{"amazon-bedrock": map[string]any{"models": ms}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(catalog.CachePath(), b, 0o644); err != nil {
		t.Fatal(err)
	}
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	forgetBedrock("bedrock")
}

// fakeAWS stands in for every host a request goes to, and keeps each.
type fakeAWS struct {
	sync.Mutex
	asked []*http.Request
	// refuse is the status the control plane answers instead of its lists.
	refuse int
	// models and profiles are what it lists.
	models, profiles []map[string]any
}

func (f *fakeAWS) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Body != nil {
		io.Copy(io.Discard, r.Body)
		r.Body.Close()
	}
	f.Lock()
	defer f.Unlock()
	f.asked = append(f.asked, r)
	say := func(status int, v any) (*http.Response, error) {
		b, _ := json.Marshal(v)
		return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Request: r, Body: io.NopCloser(strings.NewReader(string(b)))}, nil
	}
	if !strings.HasPrefix(r.URL.Host, "bedrock.") && !strings.HasPrefix(r.URL.Host, "bedrock-fips.") {
		// the runtime, or whatever stands in front of it: a chat's answer
		// in the shape of each API
		return say(200, map[string]any{"id": "x", "type": "message", "role": "assistant", "content": []any{map[string]any{"type": "text", "text": "hi"}},
			"choices": []any{map[string]any{"index": 0, "finish_reason": "stop", "message": map[string]any{"role": "assistant", "content": "hi"}}},
			"status":  "completed", "output": []any{map[string]any{"type": "message", "content": []any{map[string]any{"type": "output_text", "text": "hi"}}}}})
	}
	switch {
	case f.refuse == http.StatusTemporaryRedirect:
		res, err := say(f.refuse, map[string]any{})
		res.Header.Set("Location", "https://elsewhere.example.com"+r.URL.Path)
		return res, err
	case f.refuse != 0:
		return say(f.refuse, map[string]any{"message": "User: arn:aws:iam::123456789012:user/kun is not authorized to perform: bedrock:ListFoundationModels"})
	case r.URL.Path == "/foundation-models":
		return say(200, map[string]any{"modelSummaries": f.models})
	case r.URL.Path == "/inference-profiles":
		// two pages of them
		half := len(f.profiles) / 2
		if r.URL.Query().Get("nextToken") == "" {
			return say(200, map[string]any{"inferenceProfileSummaries": f.profiles[:half], "nextToken": "the/rest="})
		}
		return say(200, map[string]any{"inferenceProfileSummaries": f.profiles[half:]})
	}
	return say(404, map[string]any{})
}

// lists are the requests made to anything but the runtime.
func (f *fakeAWS) lists() []*http.Request {
	f.Lock()
	defer f.Unlock()
	var out []*http.Request
	for _, r := range f.asked {
		if strings.Contains(r.URL.Path, "foundation-models") || strings.Contains(r.URL.Path, "inference-profiles") {
			out = append(out, r)
		}
	}
	return out
}

func awsModel(id, name string, how string, more ...string) map[string]any {
	m := map[string]any{"modelId": id, "modelName": name, "inputModalities": append([]string{"TEXT"}, more...), "outputModalities": []string{"TEXT"},
		"inferenceTypesSupported": []string{how}, "modelLifecycle": map[string]any{"status": "ACTIVE"}}
	return m
}

func awsProfile(id string) map[string]any {
	return map[string]any{"inferenceProfileId": id, "status": "ACTIVE", "type": "SYSTEM_DEFINED"}
}

// awsLists answers as the control plane of us-west-2 would, with a model
// launched after models.dev was read (GPT-6.4 Sol) and one of each kind
// that is to be left out.
func awsLists(t *testing.T) *fakeAWS {
	t.Helper()
	legacy := awsModel("xai.grok-4.6", "Grok 4.6", "INFERENCE_PROFILE")
	legacy["modelLifecycle"] = map[string]any{"status": "LEGACY"}
	embed := awsModel("amazon.titan-embed-text-v2:0", "Titan Text Embeddings V2", "ON_DEMAND")
	embed["outputModalities"] = []string{"EMBEDDING"}
	idle := awsProfile("global.anthropic.claude-opus-5-7")
	idle["status"] = "INACTIVE"
	f := &fakeAWS{
		models: []map[string]any{
			awsModel("anthropic.claude-opus-5-5", "Claude Opus 5.5", "INFERENCE_PROFILE", "IMAGE"), awsModel("anthropic.claude-opus-5-7", "Claude Opus 5.7", "INFERENCE_PROFILE", "IMAGE"),
			awsModel("openai.gpt-6.4-sol", "GPT-6.4 Sol", "INFERENCE_PROFILE", "IMAGE"), awsModel("amazon.ergo-1.0", "Amazon Ergo 1.0", "INFERENCE_PROFILE"),
			awsModel("moonshotai.kimi-k3.1", "Kimi K3.1 Pro Highspeed", "INFERENCE_PROFILE", "IMAGE"), awsModel("mistral.magistral-small-2509", "Magistral Small 2509", "ON_DEMAND"),
			awsModel("qwen.qwen3-next-80b-a3b", "Qwen3 Next 80B A3B", "ON_DEMAND"), awsModel("amazon.nova-pro-v1:0", "Nova Pro", "ON_DEMAND"),
			awsModel("openai.gpt-oss-120b-1:0", "gpt-oss-120b", "ON_DEMAND"), awsModel("acme.new-thing-1", "New Thing", "ON_DEMAND"), legacy, embed,
		},
		profiles: []map[string]any{
			awsProfile("global.anthropic.claude-opus-5-5"), awsProfile("us.anthropic.claude-opus-5-5"), awsProfile("eu.anthropic.claude-opus-5-5"), idle, awsProfile("us.openai.gpt-6.4-sol"), awsProfile("global.openai.gpt-6.4-sol"),
			awsProfile("us.amazon.ergo-1.0"), awsProfile("global.amazon.ergo-1.0"), awsProfile("us.moonshotai.kimi-k3.1"), awsProfile("us.amazon.nova-pro-v1:0"),
			awsProfile("global.xai.grok-4.6"), awsProfile("global.acme.unlisted-1"),
		},
	}
	old := http.DefaultClient.Transport
	http.DefaultClient.Transport = f
	t.Cleanup(func() { http.DefaultClient.Transport = old })
	return f
}

// awsFound are the models found of awsLists' answer: GPT-6.4 Sol models.dev
// doesn't have, Kimi K3.1 by the us. profile as its answer has no global.
var awsFound = []string{"global.openai.gpt-6.4-sol", "global.amazon.ergo-1.0", "us.moonshotai.kimi-k3.1", "mistral.magistral-small-2509", "qwen.qwen3-next-80b-a3b"}

func savedBedrock(t *testing.T, change func(*Provider)) Provider {
	t.Helper()
	p, err := FromPreset("bedrock")
	if err != nil {
		t.Fatal(err)
	}
	p.Key = "ABSK-secret"
	if change != nil {
		change(&p)
	}
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	return bedrockAgain(t, p.ID)
}

// bedrockAgain is the provider as it is saved now.
func bedrockAgain(t *testing.T, id string) Provider {
	t.Helper()
	q, err := Find(id)
	if err != nil {
		t.Fatal(err)
	}
	return *q
}

// forgetBedrock is a provider AWS hasn't answered yet, asked by nobody.
func forgetBedrock(id string) {
	os.RemoveAll(bedrockPath(id))
	catalog.Touched()
	bedrockTried.Lock()
	bedrockTried.m = map[string]time.Time{}
	bedrockTried.Unlock()
}

// foundOf is what p lists after the preset's own, which are to come first
// and whole.
func foundOf(t *testing.T, p Provider) []string {
	t.Helper()
	ids, preset := idsNamed(p.Available()), Preset("bedrock").Models
	if len(ids) < len(preset) || !slices.Equal(ids[:len(preset)], preset) {
		t.Fatalf("the preset's models aren't first in %v", ids)
	}
	return ids[len(preset):]
}

// Each model AWS documents on an API of bedrock-runtime is known by the one
// magpie asks it on, and none of the others: a row that only answers with
// an error is worse than a missing one.
func TestBedrockAPIOf(t *testing.T) {
	runtime, err := FromPreset("bedrock")
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]Protocol{
		// the ten
		"openai.gpt-6.2-astra": Responses, "openai.gpt-6.1-sol": Responses, "openai.gpt-6.1-terra": Responses, "openai.gpt-5.6-sol": Responses, "openai.gpt-5.6-terra": Responses, "openai.gpt-5.6-luna": Responses,
		"xai.grok-4.7": Chat, "xai.grok-4.6": Chat, "moonshotai.kimi-k3.1": Chat, "amazon.ergo-1.0": Chat,
		// of the same families, after them
		"openai.gpt-6.4-sol": Responses, "openai.gpt-7-astra": Responses, "anthropic.claude-opus-5-7": Anthropic, "anthropic.claude-opus-6": Anthropic, "anthropic.claude-sonnet-6-20270101-v1:0": Anthropic, "xai.grok-5": Chat,
		"anthropic.claude-haiku-4-5-20251001-v1:0": Anthropic, "anthropic.claude-opus-4-7": Anthropic, "anthropic.claude-fable-5-1": Anthropic,
		"mistral.mistral-large-3-675b-instruct": Chat, "mistral.magistral-small-2509": Chat, "nvidia.nemotron-super-3-120b": Chat, "qwen.qwen3-32b-v1:0": Chat, "deepseek.v3.2": Chat, "zai.glm-4.7-flash": Chat, "minimax.minimax-m2.1": Chat,
		// Mantle's alone, for some customers, or needing an account's setting
		"openai.gpt-5.5": "", "openai.gpt-5.4": "", "xai.grok-4.3": "", "zai.glm-5.4": "", "zai.glm-5.3": "", "anthropic.claude-fable-5": "", "google.gemma-4-31b": "", "openai.gpt-oss-120b": "",
		// on none of the three
		"anthropic.claude-sonnet-4-6": "", "anthropic.claude-opus-4-6-v1": "", "anthropic.claude-opus-4-20250514-v1:0": "", "anthropic.claude-sonnet-4-5-20250929-v1:0": "", "anthropic.claude-3-haiku-20240307-v1:0": "",
		"amazon.nova-pro-v1:0": "", "meta.llama4-scout-17b-instruct-v1:0": "", "deepseek.r1-v1:0": "", "mistral.pixtral-large-2502-v1:0": "", "moonshot.kimi-k2-thinking": "", "writer.palmyra-x5-v1:0": "", "cohere.command-r-v1:0": "",
		// nobody's yet
		"acme.new-thing-1": "", "openai.gpt-7-image": "", "xai.grok-5-image": "", "amazon.ergo-2.0-video": "", "anthropic.claude-mythos-5-2": "",
	} {
		got, _ := bedrockAPIOf(id)
		if got != want {
			t.Errorf("%s is known by %q, want %q", id, got, want)
		}
		if want == "" {
			continue
		}
		// the API magpie then asks it on is that one
		if asks := runtime.APIs("global." + id); len(asks) == 0 || asks[0] != want {
			t.Errorf("%s is asked on %v, want %s first", id, asks, want)
		}
	}
	for _, id := range Preset("bedrock").Models {
		_, bare := splitBedrock(id)
		if api, _ := bedrockAPIOf(bare); api == "" {
			t.Errorf("the preset's %s is of no family known", id)
		}
	}
}

// With nothing picked the same models are served, and in the same order,
// before AWS answered, after it did and after it refused; the ones found
// are listed after them, to be picked.
func TestBedrockFoundAreListedNotServed(t *testing.T) {
	bedrockNewHome(t)
	aws := awsLists(t)
	p := savedBedrock(t, nil)
	preset := Preset("bedrock").Models
	served := func(when string) {
		t.Helper()
		if got := idsNamed(ptrTo(bedrockAgain(t, p.ID)).Exposed()); !slices.Equal(got, preset) {
			t.Errorf("%s: exposed %v, want the preset's", when, got)
		}
		var ids []string
		for _, e := range Served() {
			if e.Provider.ID == p.ID {
				ids = append(ids, e.Model)
			}
		}
		if !slices.Equal(ids, preset) {
			t.Errorf("%s: served %v, want the preset's", when, ids)
		}
	}
	served("before")
	if got := foundOf(t, p); !slices.Equal(got, bedrockTen) {
		t.Errorf("found with no answer: %v\nwant %v", got, bedrockTen)
	}
	// nor in the place of the preset's it has no address for
	q := p
	q.Anthropic = ""
	noClaude := slices.DeleteFunc(slices.Clone(preset), func(id string) bool { return strings.Contains(id, "anthropic.") })
	if got := idsNamed(q.Exposed()); len(noClaude) == len(preset) || !slices.Equal(got, noClaude) {
		t.Errorf("with no Messages address: exposed %v, want %v", got, noClaude)
	}

	aws.refuse = http.StatusForbidden
	ms, dropped, err := p.Refetch(t.Context())
	if err != nil || len(dropped) != 0 || len(ms) != len(preset)+len(bedrockTen) {
		t.Fatalf("a refused list: %d models, dropped %v, %v", len(ms), dropped, err)
	}
	if got := foundOf(t, p); !slices.Equal(got, bedrockTen) {
		t.Errorf("found after a 403: %v", got)
	}
	served("after a 403")

	aws.refuse = 0
	if ms, _, err = p.Refetch(t.Context()); err != nil || len(ms) != len(preset)+len(awsFound) {
		t.Fatalf("an answer: %d models, %v", len(ms), err)
	}
	if got := foundOf(t, p); !slices.Equal(got, awsFound) {
		t.Errorf("found of the answer: %v\nwant %v", got, awsFound)
	}
	served("after an answer")
	sol := p.Available()[len(preset)]
	if sol.Name != "GPT-6.4 Sol (Global)" || sol.ImageInput == nil || !*sol.ImageInput {
		t.Errorf("one models.dev doesn't have: %+v", sol)
	}

	// refused again, the last answer stands
	aws.refuse = http.StatusForbidden
	if _, _, err = p.Refetch(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := foundOf(t, p); !slices.Equal(got, awsFound) {
		t.Errorf("found after an answer and a 403: %v", got)
	}
	// and another Region has its own, not this one's
	q = p
	q.Chat, q.Responses, q.Anthropic = strings.ReplaceAll(q.Chat, "us-east-1", "eu-west-1"), strings.ReplaceAll(q.Responses, "us-east-1", "eu-west-1"), strings.ReplaceAll(q.Anthropic, "us-east-1", "eu-west-1")
	if got := foundOf(t, q); q.Chat == p.Chat || !slices.Equal(got, bedrockTen) {
		t.Errorf("another Region (%s) lists %v", q.Chat, got)
	}
}

// The key is AWS's alone: only a provider whose every address is AWS's own
// runtime has its Region's control plane asked, and nothing it answers
// sends the key on.
func TestBedrockListKeyGoesToAWSAlone(t *testing.T) {
	bedrockNewHome(t)
	aws := awsLists(t)
	bases := func(host string) func(*Provider) {
		return func(p *Provider) {
			p.Chat, p.Responses, p.Anthropic = host+"/openai/v1", host+"/openai/v1", host+"/anthropic"
		}
	}
	const west = "https://bedrock-runtime.us-west-2.amazonaws.com"
	and := func(fs ...func(*Provider)) func(*Provider) {
		return func(p *Provider) {
			for _, f := range fs {
				f(p)
			}
		}
	}
	for _, c := range []struct {
		name   string
		change func(*Provider)
		want   string
	}{
		{"a Region's own", bases(west), "bedrock.us-west-2.amazonaws.com"},
		{"FIPS", bases("https://bedrock-runtime-fips.us-east-1.amazonaws.com"), "bedrock-fips.us-east-1.amazonaws.com"},
		{"China", bases("https://bedrock-runtime.cn-north-1.amazonaws.com.cn"), "bedrock.cn-north-1.amazonaws.com.cn"},
		{"a relay", bases("https://relay.example.com"), ""},
		{"one that has AWS's name in its own", bases("https://bedrock-runtime.us-west-2.amazonaws.com.example.com"), ""},
		{"AWS's name for who signs in", bases("https://bedrock-runtime.us-west-2.amazonaws.com@example.com"), ""},
		{"a VPC endpoint", bases("https://vpce-0a1b2c3d-x.bedrock-runtime.us-west-2.vpce.amazonaws.com"), ""},
		{"a proxy on this computer", bases("http://127.0.0.1:8080"), ""},
		{"over http", bases("http://bedrock-runtime.us-west-2.amazonaws.com"), ""},
		{"a port of its own", bases(west + ":8443"), ""},
		{"one address elsewhere", and(bases(west), func(p *Provider) { p.Anthropic = "https://relay.example.com/anthropic" }), ""},
		{"two Regions", and(bases(west), func(p *Provider) { p.Anthropic = "https://bedrock-runtime.eu-west-1.amazonaws.com/anthropic" }), ""},
		{"an address the user resolves", and(bases(west), func(p *Provider) {
			p.Resolve = map[string][]string{"bedrock-runtime.us-west-2.amazonaws.com": {"10.0.0.7"}}
		}), ""},
		{"unchecked TLS", and(bases(west), func(p *Provider) { p.InsecureTLS = true }), ""},
		{"addresses beside it", and(bases(west), func(p *Provider) { p.Addresses = []string{"https://relay.example.com"} }), ""},
		{"a list address of the user's", and(bases(west), func(p *Provider) { p.ModelsURL = "https://relay.example.com/v1/models" }), ""},
		{"no key", and(bases(west), func(p *Provider) { p.Key = "" }), ""},
	} {
		p, err := FromPreset("bedrock")
		if err != nil {
			t.Fatal(err)
		}
		p.Key = "ABSK-secret"
		p.Headers = map[string]string{"X-Mine": "for the runtime"}
		c.change(&p)
		aws.asked = nil
		p.askBedrock(t.Context())
		if c.want == "" {
			if len(aws.asked) != 0 {
				t.Errorf("%s: asked %s", c.name, aws.asked[0].URL)
			}
			continue
		}
		var got []string
		for _, r := range aws.asked {
			got = append(got, r.URL.Host+r.URL.Path)
			if r.URL.Scheme != "https" || r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer ABSK-secret" || r.Header.Get("X-Mine") != "" {
				t.Errorf("%s: %s %s with %v", c.name, r.Method, r.URL, r.Header)
			}
		}
		if want := []string{c.want + "/foundation-models", c.want + "/inference-profiles", c.want + "/inference-profiles"}; !slices.Equal(got, want) {
			t.Errorf("%s: asked %v, want %v", c.name, got, want)
		}
	}

	// sent on, it goes nowhere
	p := savedBedrock(t, bases(west))
	aws.asked, aws.refuse = nil, http.StatusTemporaryRedirect
	if k := p.askBedrock(t.Context()); k == nil || !k.Failed || len(aws.asked) != 1 {
		t.Errorf("a redirect: %+v after %d requests", k, len(aws.asked))
	}

	// an access key signs for the control plane's host, in the Region's name
	aws.asked, aws.refuse = nil, 0
	signed := awsProvider(t, "bedrock")
	bases("https://bedrock-runtime.eu-west-1.amazonaws.com")(&signed)
	if k := signed.askBedrock(t.Context()); k == nil || k.Failed || len(aws.asked) != 3 {
		t.Fatalf("with an access key: %+v after %d requests", k, len(aws.asked))
	}
	for _, r := range aws.asked {
		if a := r.Header.Get("Authorization"); !strings.HasPrefix(a, "AWS4-HMAC-SHA256 Credential=AKIDEXAMPLE/") || !strings.Contains(a, "/eu-west-1/bedrock/aws4_request") || strings.Contains(a+r.URL.String(), signed.SecretAccessKey) {
			t.Errorf("%s signed %q", r.URL, a)
		}
	}
}

// A user who ticked or typed ids of one geography is offered what is found
// in that one alone, and one who took ids without any, in the Region's own:
// global. isn't the same.
func TestBedrockFoundStayWhereTheUserIs(t *testing.T) {
	for _, c := range []struct {
		name          string
		change        func(*Provider)
		without, with []string // with AWS's answer and without
	}{
		{"nothing picked", nil, bedrockTen, awsFound},
		{"a global. one", func(p *Provider) {
			p.Models = []string{"us.anthropic.claude-opus-5-5", "global.anthropic.claude-opus-5-5"}
		}, bedrockTen, awsFound},
		{"eu.", func(p *Provider) { p.Models = []string{"eu.anthropic.claude-opus-5-5"} },
			[]string{"eu.anthropic.claude-haiku-5-5", "eu.anthropic.claude-opus-5-5"}, []string{"eu.anthropic.claude-opus-5-5"}},
		{"us. by its ARN", func(p *Provider) {
			p.Models = []string{"arn:aws:bedrock:us-west-2:123456789012:inference-profile/us.anthropic.claude-opus-5-5"}
		}, []string{"us.anthropic.claude-opus-5-6", "us.amazon.ergo-1.0", "us.openai.gpt-6.2-astra", "us.anthropic.claude-opus-5-5", "us.moonshotai.kimi-k3.1", "us.xai.grok-4.7"},
			[]string{"us.openai.gpt-6.4-sol", "us.amazon.ergo-1.0", "us.anthropic.claude-opus-5-5", "us.moonshotai.kimi-k3.1"}},
		{"a rule for jp.", func(p *Provider) { p.Match = []string{"jp.*"} }, nil, nil},
		{"a regexp for eu.", func(p *Provider) { p.AutoInclude = []string{`re:^eu\.anthropic\.`} },
			[]string{"eu.anthropic.claude-haiku-5-5", "eu.anthropic.claude-opus-5-5"}, []string{"eu.anthropic.claude-opus-5-5"}},
		{"in the Region", func(p *Provider) { p.Models = []string{"anthropic.claude-opus-5-5"} },
			nil, []string{"mistral.magistral-small-2509", "qwen.qwen3-next-80b-a3b"}},
		{"one that has no profile", func(p *Provider) { p.Models = []string{"openai.gpt-oss-120b-1:0"} }, bedrockTen, awsFound},
		{"GovCloud", func(p *Provider) {
			p.Chat, p.Responses, p.Anthropic = "https://bedrock-runtime.us-gov-west-1.amazonaws.com/openai/v1", "", ""
		}, nil, awsFound},
		{"China", func(p *Provider) {
			p.Chat, p.Responses, p.Anthropic = "https://bedrock-runtime.cn-north-1.amazonaws.com.cn/openai/v1", "", ""
		}, nil, awsFound},
	} {
		t.Run(c.name, func(t *testing.T) {
			bedrockNewHome(t)
			awsLists(t)
			p := savedBedrock(t, c.change)
			found := func() []string { return idsNamed(p.newBedrock(nil)) }
			if got := found(); !slices.Equal(got, c.without) {
				t.Errorf("with no answer: %v\nwant %v", got, c.without)
			}
			if _, err := p.Fetch(t.Context()); err != nil {
				t.Fatal(err)
			}
			if got := found(); !slices.Equal(got, c.with) {
				t.Errorf("with AWS's: %v\nwant %v", got, c.with)
			}
		})
	}
}

// What is found joins the picks of a user who ticked every model there was,
// after them; one who left some out is given none, a rule takes what it
// matches once, and a pick AWS's list doesn't have stays and is served.
func TestBedrockFoundJoinWhoTookThemAll(t *testing.T) {
	bedrockNewHome(t)
	awsLists(t)
	all := append(slices.Clone(Preset("bedrock").Models), bedrockTen...)
	p := savedBedrock(t, func(p *Provider) { p.Models, p.PickedFrom = all, all })
	if got := idsNamed(p.Exposed()); !slices.Equal(got, all) {
		t.Fatalf("every model ticked serves %v", got)
	}
	_, dropped, err := p.Refetch(t.Context())
	if err != nil || len(dropped) != 0 {
		t.Fatalf("dropped %v, %v", dropped, err)
	}
	p = bedrockAgain(t, p.ID)
	want := append(slices.Clone(all), "global.openai.gpt-6.4-sol", "us.moonshotai.kimi-k3.1", "mistral.magistral-small-2509", "qwen.qwen3-next-80b-a3b")
	if got := idsNamed(p.Exposed()); !slices.Equal(got, want) {
		t.Errorf("after AWS's answer it serves %v\nwant %v", got, want)
	}

	one := []string{"global.anthropic.claude-opus-5-5", "global.xai.grok-4.6"}
	forgetBedrock(p.ID)
	p = savedBedrock(t, func(p *Provider) { p.Models, p.PickedFrom = one, all })
	if _, dropped, err = p.Refetch(t.Context()); err != nil || len(dropped) != 0 {
		t.Fatalf("dropped %v, %v", dropped, err)
	}
	p = bedrockAgain(t, p.ID)
	if got := idsNamed(p.Exposed()); !slices.Equal(got, one) {
		t.Errorf("two ticked serve %v, want %v: AWS lists Grok 4.6 as legacy, and the user picked it", got, one)
	}

	forgetBedrock(p.ID)
	p = savedBedrock(t, func(p *Provider) {
		p.Models, p.PickedFrom, p.AutoInclude = one, all, []string{"global.openai.*"}
	})
	_, _, taken, err := p.RefetchTaking(t.Context())
	if err != nil || !slices.Equal(taken, []string{"global.openai.gpt-6.4-sol"}) {
		t.Fatalf("a rule took %v, %v", taken, err)
	}
	p = bedrockAgain(t, p.ID)
	// unticked, the next day's ask doesn't take it back
	p.Models = one
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	if _, _, taken, err = p.RefetchTaking(t.Context()); err != nil || len(taken) != 0 {
		t.Errorf("the rule took %v again, %v", taken, err)
	}
}

// Under Best in family what is found is served beside the preset's own and
// takes nobody's place, in what agents are offered and in what the editor
// marks: AWS's list says what a Region has, not what an account may use.
func TestBedrockBestInFamilyKeepsThePresetsBesideTheFound(t *testing.T) {
	bedrockNewHome(t)
	awsLists(t)
	p := savedBedrock(t, func(p *Provider) { p.BestInFamily = true })
	before := idsNamed(p.bestReady(catalog.BestInFamily(modelsNamed(Preset("bedrock").Models...)), modelsNamed(Preset("bedrock").Models...)))
	check := func(when string, added ...string) {
		t.Helper()
		got := idsNamed(p.Exposed())
		if best := idsNamed(p.NewestInFamily(p.Available())); !slices.Equal(best, got) {
			t.Errorf("%s: the editor marks %v, served are %v", when, best, got)
		}
		var extra []string
		kept := slices.DeleteFunc(slices.Clone(got), func(id string) bool {
			if slices.Contains(before, id) {
				return false
			}
			extra = append(extra, id)
			return true
		})
		if !slices.Equal(kept, before) {
			t.Errorf("%s: of the models served before %v are left of\n%v", when, kept, before)
		}
		slices.Sort(added)
		slices.Sort(extra)
		if !slices.Equal(extra, added) {
			t.Errorf("%s: added %v, want %v", when, extra, added)
		}
	}
	check("with no answer", "global.amazon.ergo-1.0", "global.openai.gpt-6.1-terra", "global.moonshotai.kimi-k3.1", "global.xai.grok-4.7")
	if _, err := p.Fetch(t.Context()); err != nil {
		t.Fatal(err)
	}
	check("with AWS's", "global.openai.gpt-6.4-sol", "global.amazon.ergo-1.0", "us.moonshotai.kimi-k3.1", "mistral.magistral-small-2509", "qwen.qwen3-next-80b-a3b")
	got := idsNamed(p.Exposed())
	if i := slices.Index(got, "global.openai.gpt-6.2-sol"); i < 0 || got[i+1] != "global.openai.gpt-6.4-sol" {
		t.Errorf("GPT-6.4 Sol isn't after the one it is newer than: %v", got)
	}
	// what magpie picks by itself passes them by, unless the user picked it
	if !p.AWSMayRefuse("global.openai.gpt-6.4-sol") || p.AWSMayRefuse("global.openai.gpt-6.2-sol") || !p.AWSMayRefuse("global.anthropic.claude-opus-5-6") {
		t.Error("which models AWS may refuse is wrong")
	}
	p.Models = []string{"global.openai.gpt-6.4-sol"}
	if p.AWSMayRefuse("global.openai.gpt-6.4-sol") {
		t.Error("one the user picked is passed by")
	}
}

// The gateway asks once a day, or as often as the user set, and one that
// may not read the list isn't asked again for a day; a provider that is
// off, or whose lists the user keeps still, never is.
func TestBedrockAskedOnceADay(t *testing.T) {
	bedrockNewHome(t)
	aws := awsLists(t)
	asks := func(when time.Time) bool {
		t.Helper()
		aws.Lock()
		aws.asked = nil
		aws.Unlock()
		got := refreshDueBedrock(t.Context(), when)
		if n := len(aws.lists()); (n > 0) != (len(got) > 0) {
			t.Fatalf("asked %v with %d requests", got, n)
		}
		return len(got) > 0
	}
	p := savedBedrock(t, nil)
	now := time.Now()
	if !asks(now) || asks(now.Add(time.Hour)) || asks(now.Add(23*time.Hour)) || !asks(now.Add(25*time.Hour)) {
		t.Error("not once a day")
	}
	if got := foundOf(t, p); !slices.Equal(got, awsFound) {
		t.Errorf("the gateway's own ask kept %v", got)
	}

	set := func(every string, off bool) {
		p = savedBedrock(t, func(p *Provider) { p.RefreshEvery, p.Off = every, off })
		forgetBedrock(p.ID)
	}
	set("1h", false)
	if !asks(now) || asks(now.Add(30*time.Minute)) {
		t.Error("every hour isn't")
	}
	set("1h", false)
	aws.refuse = http.StatusForbidden
	if !asks(now) || asks(now.Add(2*time.Hour)) || asks(now.Add(23*time.Hour)) || !asks(now.Add(25*time.Hour)) {
		t.Error("a refused one is asked again within a day")
	}
	aws.refuse = 0
	set("off", false)
	if asks(now) {
		t.Error("asked though the user set it off")
	}
	set("", true)
	if asks(now) {
		t.Error("asked though the provider is off")
	}
	// a file that can't be kept isn't asked for each minute
	set("", false)
	if err := os.MkdirAll(filepath.Join(bedrockPath(p.ID), "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if !asks(now) || asks(now.Add(time.Minute)) {
		t.Error("asked each minute with nowhere to keep the answer")
	}
}

// A key that may only ask models passes the connection test with nothing
// said, and its refused list is no row of the Requests page and no account
// of AWS's in the log.
func TestBedrockListRefusedIsQuiet(t *testing.T) {
	bedrockNewHome(t)
	aws := awsLists(t)
	rows := probeRows(t)
	aws.refuse = http.StatusForbidden
	p := savedBedrock(t, nil)
	rs := p.Test(t.Context())
	if len(rs) == 0 || len(aws.lists()) == 0 {
		t.Fatalf("%d results, %d lists asked", len(rs), len(aws.lists()))
	}
	for _, r := range rs {
		if !r.OK || r.Error != "" {
			t.Errorf("%s: %+v", r.Protocol, r)
		}
	}
	for _, r := range rows() {
		if strings.Contains(r.Endpoint, "foundation-models") {
			t.Errorf("a row of it: %+v", r)
		}
	}
	err := p.bedrockGet(t.Context(), "https://bedrock.us-east-1.amazonaws.com/foundation-models", &struct{}{})
	if err == nil || fmt.Sprint(err) != "HTTP 403" {
		t.Errorf("the error says %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if k := p.askBedrock(ctx); k != nil && k.Failed && ctx.Err() == nil {
		t.Errorf("a canceled ask is kept as refused: %+v", k)
	}
}

// The add form lists with the key typed, before anything is saved, and
// keeps nothing.
func TestBedrockListedBeforeItIsSaved(t *testing.T) {
	bedrockNewHome(t)
	awsLists(t)
	p, err := FromPreset("bedrock")
	if err != nil {
		t.Fatal(err)
	}
	p.Key = "ABSK-secret"
	ms, err := p.ListAll(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	want := append(slices.Clone(Preset("bedrock").Models), awsFound...)
	if got := idsNamed(ms); !slices.Equal(got, want) {
		t.Errorf("listed %v\nwant %v", got, want)
	}
	if fs, _ := filepath.Glob(filepath.Join(filepath.Dir(catalog.LivePath("x")), "*.bedrock*")); len(fs) != 0 {
		t.Errorf("kept %v", fs)
	}
}

// The answer goes with the provider when its id is changed.
func TestBedrockFoundFollowARename(t *testing.T) {
	bedrockNewHome(t)
	awsLists(t)
	p := savedBedrock(t, nil)
	if _, err := p.Fetch(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := Rename(p.ID, "work-aws"); err != nil {
		t.Fatal(err)
	}
	if got := foundOf(t, bedrockAgain(t, "work-aws")); !slices.Equal(got, awsFound) {
		t.Errorf("renamed it lists %v", got)
	}
	if _, err := os.Stat(bedrockPath(p.ID)); !os.IsNotExist(err) {
		t.Errorf("the old id's is left: %v", err)
	}
}

// A copy folded into another leaves no answer behind for a provider added
// under its id later.
func TestBedrockFoundGoWithAFoldedCopy(t *testing.T) {
	bedrockNewHome(t)
	awsLists(t)
	copyOf := func(id, name, key string) {
		p := savedBedrock(t, func(p *Provider) { p.ID, p.Name, p.Key = id, name, key })
		if _, err := p.Fetch(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	copyOf("bedrock", "Amazon Bedrock #001", "ABSK-1")
	copyOf("bedrock-2", "Amazon Bedrock #002", "ABSK-2")
	if n, err := FoldCopies(); err != nil || n != 1 {
		t.Fatalf("folded %d: %v", n, err)
	}
	if _, err := os.Stat(bedrockPath("bedrock-2")); !os.IsNotExist(err) {
		t.Errorf("the folded copy's is left: %v", err)
	}
	if got := foundOf(t, bedrockAgain(t, "bedrock")); !slices.Equal(got, awsFound) {
		t.Errorf("the one it went into lists %v", got)
	}
}

// Two geographies of one model launched since are told apart by name, and a
// group's template takes neither for its strong model while the preset's
// own can be asked.
func TestBedrockFoundByNameAndInTemplates(t *testing.T) {
	bedrockNewHome(t)
	aws := awsLists(t)
	aws.models = append(aws.models, awsModel("anthropic.claude-opus-5-8", "Claude Opus 5.8", "INFERENCE_PROFILE"))
	aws.profiles = append(aws.profiles, awsProfile("global.anthropic.claude-opus-5-8"), awsProfile("eu.anthropic.claude-opus-5-8"), awsProfile("us.anthropic.claude-opus-5-8"))
	p := savedBedrock(t, func(p *Provider) { p.Models = []string{"eu.anthropic.claude-opus-5-5", "us.anthropic.claude-opus-5-5"} })
	if _, err := p.Fetch(t.Context()); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, m := range p.Available() {
		if strings.HasSuffix(m.ID, "opus-5-8") {
			names = append(names, m.Name)
		}
	}
	slices.Sort(names)
	if want := []string{"Claude Opus 5.8 (EU)", "Claude Opus 5.8 (US)"}; !slices.Equal(names, want) {
		t.Errorf("names %q, want %q", names, want)
	}

	p = savedBedrock(t, func(p *Provider) { p.BestInFamily = true })
	var entries []Entry
	for _, id := range []string{"global.anthropic.claude-opus-5-8", "global.anthropic.claude-opus-5-5"} {
		if !slices.Contains(idsNamed(p.Exposed()), id) {
			t.Fatalf("%s isn't served: %v", id, idsNamed(p.Exposed()))
		}
		entries = append(entries, Entry{ID: p.ID + "/" + id, Model: id, Provider: &p})
	}
	for _, r := range ratedIn(entries) {
		if want := strings.HasSuffix(r.e.Model, "opus-5-8"); r.review != want {
			t.Errorf("%s: put after the others %v, want %v", r.e.Model, r.review, want)
		}
	}
}
