package agent

import (
	"compress/gzip"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// Every maker a model's logo is known by is named in the provider
// editor's groups (modelorder.js, WJaunita45604 on X): one added to
// byFamily without a name there would put its models under Other.
func TestEveryModelMakerIsNamedInTheEditor(t *testing.T) {
	b, err := os.ReadFile("../gui/assets/modelorder.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	start := strings.Index(src, "const MAKERS = {")
	end := strings.Index(src[start:], "};")
	if start < 0 || end < 0 {
		t.Fatal("modelorder.js has no MAKERS")
	}
	makers := src[start : start+end]
	for _, f := range byFamily {
		if !strings.Contains(makers, `"`+f.icon+`":`) && !strings.Contains(makers, " "+f.icon+":") {
			t.Errorf("%s's maker (%s) has no name in modelorder.js's MAKERS", f.prefix, f.icon)
		}
	}
	for vendor, icon := range byVendor {
		if !strings.Contains(makers, `"`+icon+`":`) && !strings.Contains(makers, " "+icon+":") {
			t.Errorf("Bedrock's %s (%s) has no name in modelorder.js's MAKERS", vendor, icon)
		}
	}
}

// A Bedrock id says its maker before the model, an inference profile's its
// geography before that: Claude Fable 5.2 of the built-in list,
// global.anthropic.claude-fable-5-2, stood under Other, beside an Opus 5.6
// added by hand under Anthropic (#11164, hohopat1 on X). A model whose own
// name has a "." is known by that name, whole.
func TestModelIconOfBedrockIDs(t *testing.T) {
	for id, want := range map[string]string{
		"global.anthropic.claude-fable-5-2":            "claude-color",
		"us.anthropic.claude-sonnet-4-5-20250929-v1:0": "claude-color",
		"eu.anthropic.claude-opus-5-5":                 "claude-color",
		"apac.anthropic.claude-sonnet-4-20250514-v1:0": "claude-color",
		"jp.anthropic.claude-sonnet-5":                 "claude-color",
		"au.anthropic.claude-sonnet-5":                 "claude-color",
		"ca.anthropic.claude-sonnet-5":                 "claude-color",
		"in.anthropic.claude-sonnet-5-6":               "claude-color",
		"us-gov.anthropic.claude-sonnet-4-5":           "claude-color",
		"anthropic.claude-haiku-4-5-20251001-v1:0":     "claude-color",
		"Global.Anthropic.Claude-Opus-5-6":             "claude-color",
		"global.openai.gpt-6-astra":                    "openai",
		"openai.gpt-oss-120b-1:0":                      "openai",
		"google.gemma-3-27b-it":                        "gemini-color",
		"qwen.qwen3-coder-480b-a35b-v1:0":              "qwen-color",
		"deepseek.v3.2":                                "deepseek-color",
		"us.deepseek.r1-v1:0":                          "deepseek-color",
		"moonshot.kimi-k2-thinking":                    "kimi",
		"moonshotai.kimi-k2.5":                         "kimi",
		"zai.glm-5":                                    "zhipu-color",
		"global.zai.glm-5.4":                           "zhipu-color",
		"minimax.minimax-m2.5":                         "minimax-color",
		"mistral.voxtral-mini-3b-2507":                 "mistral-color",
		"global.xai.grok-4.7":                          "xai",
		// another provider's prefix, and an inference profile's ARN
		"bedrock/global.anthropic.claude-fable-5-2":                                                  "claude-color",
		"arn:aws:bedrock:us-west-2:123456789012:inference-profile/us.anthropic.claude-opus-4-8-v1:0": "claude-color",
		// a "." of the model's own
		"gpt-6.3": "openai", "gpt-6.3-astra": "openai", "claude-5.5": "claude-color", "qwen3.5": "qwen-color", "qwen/qwen3.5-397b": "qwen-color",
		"deepseek-v4.1": "deepseek-color", "glm-5.4": "zhipu-color", "kimi-k3.1": "kimi", "grok-4.6": "xai", "minimax-m2.5": "minimax-color",
		// a maker magpie has no logo of, with a "." or a geography or not
		"llama-4-maverick": "", "llama3.3": "", "us.meta.llama3-3-70b-instruct-v1:0": "", "amazon.nova-pro-v1:0": "", "acme.v1": "", "openaix.v1": "", "global.v1": "", "": "",
	} {
		if got := ModelIcon(id); got != want {
			t.Errorf("%s: %q, want %q", id, got, want)
		}
	}
	for _, id := range provider.Preset("bedrock").Models {
		if ModelIcon(id) == "" {
			t.Errorf("the Bedrock preset's %s has no maker", id)
		}
	}
}

// Every Amazon Bedrock model of the catalog magpie ships is under its
// maker, but the four makers' magpie has no group of on any provider.
func TestCatalogBedrockModelsHaveAMaker(t *testing.T) {
	f, err := os.Open("../catalog/bundled/api.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	r, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	var cat map[string]struct {
		Models map[string]json.RawMessage `json:"models"`
	}
	if err := json.NewDecoder(r).Decode(&cat); err != nil {
		t.Fatal(err)
	}
	ids := cat["amazon-bedrock"].Models
	if len(ids) < 100 {
		t.Fatalf("the catalog has %d Bedrock models", len(ids))
	}
	noGroup := []string{"amazon", "meta", "nvidia", "writer"}
	var other []string
	for id := range ids {
		if ModelIcon(id) != "" {
			continue
		}
		other = append(other, id)
		if !slices.ContainsFunc(strings.Split(id, "."), func(s string) bool { return slices.Contains(noGroup, s) }) {
			t.Errorf("%s has no maker", id)
		}
	}
	slices.Sort(other)
	t.Logf("%d of %d are under Other: %s", len(other), len(ids), strings.Join(other, " "))
}
