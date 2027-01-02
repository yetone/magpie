package provider

import (
	"cmp"
	"slices"
	"strings"
)

// A preset is a vendor magpie already knows: adding one only asks for the key.

// Kind groups presets in the picker.
type Kind string

const (
	KindVendor Kind = "vendor" // the model's own maker
	KindRelay  Kind = "relay"  // an aggregator / API relay reselling many vendors
	KindLocal  Kind = "local"  // something running on this machine
	// KindRemote is another computer's magpie: not a relay, so the add
	// lists give it a heading of its own, after this machine's
	KindRemote Kind = "remote"
)

// PresetDef describes one preset.
type PresetDef struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Icon      string   `json:"icon"`
	Kind      Kind     `json:"kind"`
	Chat      string   `json:"chat,omitempty"`
	Responses string   `json:"responses,omitempty"`
	Anthropic string   `json:"anthropic,omitempty"`
	Decide    string   `json:"decide,omitempty"` // a decision API: the provider only routes (see decide.go)
	Catalog   string   `json:"catalog,omitempty"`
	Website   string   `json:"website,omitempty"`
	SiteHost  string   `json:"siteHost,omitempty"` // a partner's: the host its usemagpie.ai/go Website sends the browser to, which the editor's link reads
	KeysURL   string   `json:"keysUrl,omitempty"`
	NoKey     bool     `json:"noKey,omitempty"`     // local servers: a key is optional
	KeyHint   string   `json:"keyHint,omitempty"`   // the key field's placeholder, when it says more than NoKey's
	Sponsored bool     `json:"sponsored,omitempty"` // shown first, with a tag
	Note      string   `json:"note,omitempty"`      // one line under the name
	Short     string   `json:"short,omitempty"`     // the add sheet's name for it, when Name is long
	Regions   []Region `json:"regions,omitempty"`   // base-URL choices (a relay's regional endpoints, a vendor's plans)
	// RegionLabel names what the Regions choose between, "Region" if unset.
	RegionLabel string `json:"regionLabel,omitempty"`
	// SplitAccounts is set on a partner whose regions are China's and
	// Global's, whose accounts don't work at each other's endpoints (Kimi
	// Code): its region picker says to pick by the account.
	SplitAccounts bool `json:"splitAccounts,omitempty"`
	// KeyPlans: each key may be on a Region of its own (KeyAccount.Plan),
	// a vendor whose plans and pay as you go are sold on keys of their own
	// that only their own endpoints take (Volcengine's Coding and Agent
	// Plans beside its pay as you go, yckonnnn on X). Not a relay's
	// regions, where one key works at all of them.
	KeyPlans bool `json:"keyPlans,omitempty"`
	// HeaderHints name optional request headers the vendor documents, which
	// the editor offers to add; their values are the user's to fill in.
	HeaderHints []string `json:"headerHints,omitempty"`
	// Only, for a plan behind a key that also buys much else, is what its
	// models' ids start with: the rest of the vendor's list is left out.
	// Models are the plan's, for when the list has none of them.
	Only   string   `json:"only,omitempty"`
	Models []string `json:"models,omitempty"`
	// NoList: the vendor has no list of models to ask for (Bedrock's
	// runtime serves no /models), so Models are its list
	NoList bool `json:"noList,omitempty"`
	// Facts are what the vendor's own docs give of Models that no list
	// describes, by id: a model id models.dev doesn't list for the vendor,
	// or lists for others as another model. They stand where a vendor's
	// list would, so a window or Max output the user set still wins.
	Facts map[string]PlanFact `json:"-"`
	// Endpoint, for a vendor reached at the user's own resource (Azure
	// OpenAI), is an example of its address: the preset gives no URL, and
	// the editor asks for the one the user's resource is at, with
	// EndpointHint under it.
	Endpoint     string `json:"endpoint,omitempty"`
	EndpointHint string `json:"endpointHint,omitempty"`
	// EndpointNeeded is what the editor says when no endpoint was given.
	EndpointNeeded string `json:"endpointNeeded,omitempty"`
	// Hosts: a vendor serving other makers' models as well as its own
	// (Groq, Ollama Cloud, Azure), whose list is no maker's word on theirs
	Hosts bool `json:"-"`
	// Embeddings and Rerankers are the models of a vendor of retrieval
	// models alone (Voyage AI), which has no list to ask: served on
	// /v1/embeddings and /v1/rerank, kept out of agents' model pickers.
	// A Region's own lists stand over them.
	Embeddings []string `json:"embeddings,omitempty"`
	Rerankers  []string `json:"rerankers,omitempty"`
	// Drawers, Videos, Speakers and Transcribers are the image, video,
	// text-to-speech and speech-to-text models of a plan that names them
	// beside its text models (Alibaba's Token Plans), for a preset with no
	// regions: served on /v1/images, /v1/videos, /v1/audio/speech and
	// /v1/audio/transcriptions, kept out of agents' model pickers.
	Drawers      []string `json:"drawers,omitempty"`
	Videos       []string `json:"videos,omitempty"`
	Speakers     []string `json:"speakers,omitempty"`
	Transcribers []string `json:"transcribers,omitempty"`
	// Searches is the vendor's word that it answers a web search tool
	// offered on its Anthropic and Responses APIs by itself
	// (web_search_20250305, web_search), as Provider.Searches is the
	// user's: a partner that runs them (CoreCode). A provider added from
	// it searches so with nothing set (PresetSearches). Codex's web.run
	// is not covered: it asks alpha/search, which only the user's
	// Provider.Searches sends a relay.
	Searches bool `json:"searches,omitempty"`
}

// PlanFact is a model's context window, most reply tokens and whether it
// takes images, as its vendor documents them (PresetDef.Facts).
type PlanFact struct {
	Context, Output int
	Images          bool
}

// Region is one base-URL option of a preset that offers several. The first
// is the default; picking another in the editor swaps the endpoints.
type Region struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Chat      string `json:"chat,omitempty"`
	Responses string `json:"responses,omitempty"`
	Anthropic string `json:"anthropic,omitempty"`
	// Lists is set on a region that serves a model list although the
	// preset as a whole has none to ask for (NoList): a provider at its
	// endpoints is asked for it. KeysURL, when the region's keys are made
	// on another page than the preset's, is where its Get-a-key link goes.
	Lists   bool   `json:"lists,omitempty"`
	KeysURL string `json:"keysUrl,omitempty"`
	// Website, when the region's docs are another page than the preset's,
	// is where the editor's link goes.
	Website  string `json:"website,omitempty"`
	SiteHost string `json:"siteHost,omitempty"` // as PresetDef's
	// Catalog, for a region whose models another models.dev entry names
	// than the preset's (Tencent Cloud's pay as you go, beside its plan's
	// none), is that entry's id.
	Catalog string `json:"catalog,omitempty"`
	// Models are a plan's text models, for a region that is one beside
	// another plan or pay as you go (PresetDef.Models, for the region alone).
	// Embeddings, Rerankers, Drawers and Videos are its non-chat models, kept apart from
	// agents' model pickers.
	Models     []string `json:"models,omitempty"`
	Embeddings []string `json:"embeddings,omitempty"`
	Rerankers  []string `json:"rerankers,omitempty"`
	Drawers    []string `json:"drawers,omitempty"`
	Videos     []string `json:"videos,omitempty"`
	// Speakers and Transcribers are its text-to-speech and speech-to-text
	// models, as PresetDef's.
	Speakers     []string `json:"speakers,omitempty"`
	Transcribers []string `json:"transcribers,omitempty"`
	// Images says which of Models take images, as the vendor's own list
	// says, for a plan whose /models doesn't list its models: a model
	// it leaves out is judged as before (models.dev, the user's say).
	Images map[string]bool `json:"-"`
	// Decide is the region's decision API, for a preset that routes groups
	Decide string `json:"decide,omitempty"`
}

// WorkspaceID stands in a decision API's address for the user's Bailian
// workspace id (#647), which the editor and `workspace=` fill in.
const WorkspaceID = "{WorkspaceId}"

// bailianWorkspace is Bailian's System One root in a workspace of region.
func bailianWorkspace(region string) string {
	return "https://" + WorkspaceID + "." + region + ".maas.aliyuncs.com/compatible-mode/v1"
}

// arkPlanModels are the text models of Volcengine Ark's Coding Plan: the
// plan's /models doesn't give them, so they are its doc's (套餐概览
// docs/82379/1925114), in its order, ark-code-latest first.
// doubao-seed-2.1-turbo and kimi-k2.7-code went on 10-29 (xyenon). On
// 12-04 (XYenon) both plans' tables had glm-5.4 and no longer had
// minimax-m3, which had been marked 即将下线 since 11-02. glm-5.4 came in
// only once these pages named it: models.dev listed it on 11-29, and a
// catalog is not a vendor's documentation (#8169). On 12-18 (XYenon,
// both pages updated 12-18 14:15 +08:00) kimi-k3, marked 即将下线 until
// then, left both tables, and deepseek-v4.1-flash's row became
// deepseek-v4.1-flash-1214 ("deepseek-v4.1-flash 已更新至1214版本"), in
// both plans and every Agent Plan tier. The pages' notes still name
// deepseek-v4.1-flash, so a user's own pick of it is still asked as
// written. On 12-24 (XYenon, both pages updated 12-24 14:41 +08:00)
// doubao-seed-2.2-turbo, coze-2.2-turbo and kimi-k3.2-flash came to both
// plans and every Agent Plan tier. deepseek-v4-flash, glm-5.3 and
// kimi-k2.8-preview are marked 即将下线 and still in the tables, so they
// stay until they leave. Until 12-10 the Agent Plan listed the same
// models; see arkAgentPlanModels.
var arkPlanModels = []string{"ark-code-latest", "doubao-seed-2.2-turbo", "coze-2.2-turbo", "kimi-k3.2-flash",
	"doubao-seed-evolving", "doubao-seed-2.1-pro", "doubao-seed-2.1-lite",
	"doubao-seed-2.0-mini", "glm-5.4", "glm-5.3-flash", "glm-5.3", "deepseek-v4.1-flash-1214", "deepseek-v4.1-flash-economy", "deepseek-v4-flash", "deepseek-v4-pro",
	"kimi-k3.1-pro", "kimi-k2.8-preview"}

// arkAgentPlanModels are the Agent Plan's text models, as its 套餐概览
// (docs/82379/2366394) lists them, in its table's order, ark-code-latest
// first. Since 12-10 (XYenon, read 12-11) it has minimax-m4, which the
// Coding Plan's page doesn't name, so the plans' lists are apart; the
// rest are the Coding Plan's. deepseek-v4.1-flash-1214 came on 12-15 from
// the Agent Plan's model page in Ark's console (XYenon's screenshot,
// Large tier and up then); since 12-18 both 套餐概览 tables name it, in
// every tier, in place of deepseek-v4.1-flash (see arkPlanModels).
var arkAgentPlanModels = []string{"ark-code-latest", "doubao-seed-2.0-mini", "doubao-seed-2.1-lite", "deepseek-v4-flash", "glm-5.3-flash",
	"doubao-seed-2.2-turbo", "coze-2.2-turbo", "kimi-k3.2-flash",
	"doubao-seed-2.1-pro", "doubao-seed-evolving", "minimax-m4", "glm-5.4", "glm-5.3", "kimi-k2.8-preview", "deepseek-v4-pro",
	"kimi-k3.1-pro", "deepseek-v4.1-flash-1214", "deepseek-v4.1-flash-economy"}

// arkPlanImages are which of the plans' models (arkPlanModels and
// arkAgentPlanModels) take images, as Ark's plan docs say (Coding Plan
// 套餐概览 docs/82379/1925114, Agent Plan 2366394, read 12-24), never the
// plans' /models: its input_modalities aren't the plans' models (#1216),
// and 10c85e1fe took them from it and marked glm-5.3-flash and
// deepseek-v4.1-flash(-economy) text-only, so their images went to another
// model to be described (XYenon). Both tables give each model's 输入模态,
// and where both name a model they agree: 图片 for the Doubao Seed models,
// coze-2.2-turbo, glm-5.4, glm-5.3-flash, deepseek-v4.1-flash-1214 and
// -economy, kimi-k3.2-flash, kimi-k3.1-pro, kimi-k2.8-preview and the
// Agent Plan's minimax-m4
// (文本、图片); 文本 alone for glm-5.3, deepseek-v4-flash and
// deepseek-v4-pro. ark-code-latest's is "以实际调用模型为准", so it is
// left to models.dev, as are the models the tables no longer name.
var arkPlanImages = map[string]bool{
	"doubao-seed-2.2-turbo": true, "coze-2.2-turbo": true, "kimi-k3.2-flash": true,
	"doubao-seed-evolving": true, "doubao-seed-2.1-pro": true, "doubao-seed-2.1-lite": true, "doubao-seed-2.0-mini": true,
	"glm-5.4": true, "glm-5.3-flash": true, "deepseek-v4.1-flash-1214": true, "deepseek-v4.1-flash-economy": true,
	"kimi-k3.1-pro": true, "kimi-k2.8-preview": true, "minimax-m4": true,
	"glm-5.3": false, "deepseek-v4-flash": false, "deepseek-v4-pro": false,
}

// alibabaPlanModels are the text models of Alibaba's Token Plan, the same
// on the Qwen AI platform's, on Bailian's, on Model Studio's and on Qwen
// Cloud's, as their overviews list them (read 11-18; glm-5.4, with image
// input, in all four personal overviews on 12-06, plugins#2085).
var alibabaPlanModels = []string{"auto", "qwen4-max", "qwen4-max-preview", "qwen3.8-max", "qwen3.8-flash", "qwen3.7-max", "qwen3.7-plus", "qwen3.6-flash",
	"deepseek-v4.1-flash", "deepseek-v4.1-flash-1017", "deepseek-v4-pro", "deepseek-v4-pro-0813", "deepseek-v4-flash-0731", "glm-5.4", "glm-5.3", "glm-5.2"}

// The Token Plan's other models, the same on its four hosts, each asked on
// DashScope's own API at the host's root (gateway: draw_dashscope.go,
// speech_dashscope.go, video_dashscope.go): image generation on
// multimodal-generation, video on video-synthesis polled at /api/v1/tasks,
// speech on audio/tts/SpeechSynthesizer and transcription on
// multimodal-generation. Its realtime model is on /api-ws/v1/realtime,
// which /v1/realtime reaches (realtime.go). Qwen Cloud's plan also draws
// with Qwen-Image 2.0. HappyWan (happywan, its all-reference video model:
// text, image, video and audio references) is on the same video-synthesis
// API in all four, per each plan's overview and video-generation guide
// (read 12-09; Hank on Discord). Its faster happywan-prime is
// pay-as-you-go only.
var (
	alibabaPlanDrawers      = []string{"qwen-image-3.0-pro", "wan2.7-image", "wan2.7-image-pro"}
	alibabaPlanVideos       = []string{"wan3.0-video", "happyhorse-1.1-t2v", "happyhorse-1.1-i2v", "happyhorse-1.1-r2v", "happywan"}
	alibabaPlanSpeakers     = []string{"qwen-audio-3.0-tts-plus"}
	alibabaPlanTranscribers = []string{"qwen-audio-3.0-asr-flash"}
)

// bailianTokenPlanBase is Bailian Token Plan's OpenAI-compatible base, shared
// by Chat Completions, Responses (#9203) and System One (Decide).
const bailianTokenPlanBase = "https://token-plan.cn-beijing.maas.aliyuncs.com/compatible-mode/v1"

// presets are ordered as they appear in the picker.
var presets = []PresetDef{
	{ID: "anthropic", Name: "Anthropic", Icon: "claude-color", Kind: KindVendor, Catalog: "anthropic",
		Anthropic: "https://api.anthropic.com",
		Website:   "https://console.anthropic.com", KeysURL: "https://console.anthropic.com/settings/keys",
		// a key that reaches several workspaces names the one each request is for
		HeaderHints: []string{"anthropic-workspace-id"}},
	{ID: "openai", Name: "OpenAI", Icon: "openai", Kind: KindVendor, Catalog: "openai",
		Chat: "https://api.openai.com/v1", Responses: "https://api.openai.com/v1",
		Website: "https://platform.openai.com", KeysURL: "https://platform.openai.com/api-keys"},
	{ID: "google", Name: "Google Gemini", Icon: "gemini-color", Kind: KindVendor, Catalog: "google",
		Chat:    "https://generativelanguage.googleapis.com/v1beta/openai",
		Note:    "Gemini Developer API",
		Website: "https://aistudio.google.com", KeysURL: "https://aistudio.google.com/apikey"},
	// Google's Gemini models in the user's own Google Cloud project
	// (vertex.go): generateContent, signed with their Google credentials
	// rather than a key; and its partner models (publisher/model ids,
	// VertexPartner) on Google's OpenAI-compatible chat completions there,
	// the live ones Google's docs list at global on 2026-10-28 (Gemma 4,
	// Experimental, is left to be typed in); and Anthropic's Claude
	// (VertexClaude) on its Messages API there, the current ones under the
	// ids Claude Code asks Vertex AI for (an older one, claude-…@date, is
	// typed in; a newer one comes from the catalog, vertexNewClaude). It
	// has no list to ask that says which models a location
	// serves, so they are given: these, every one global serves;
	// vertexModels has the others'. Its Priority PayGo and Flex PayGo are
	// asked for with the two headers.
	{ID: VertexPreset, Name: "Google Vertex AI", Short: "Vertex AI", Icon: "vertexai-color", Kind: KindVendor,
		Note:    "your Google Cloud project, with gcloud's sign-in",
		Website: "https://docs.cloud.google.com/gemini-enterprise-agent-platform/models",
		NoList:  true,
		Models: []string{"gemini-3.8-flash", "gemini-3.7-flash", "gemini-3.6-flash", "gemini-3.5-flash", "gemini-3.5-flash-lite",
			"gemini-4-neon", "gemini-4-carbon", "gemini-4-hydrogen", "gemini-4-argon", "gemini-3.1-pro-preview", "gemini-3.1-pro-preview-customtools", "gemini-3.1-flash-lite", "gemini-3-flash-preview",
			"gemini-2.5-pro", "gemini-2.5-flash", "gemini-2.5-flash-lite",
			"deepseek-ai/deepseek-v4.1-flash-maas", "zai-org/glm-5.2-maas", "openai/gpt-oss-120b-maas",
			"claude-opus-5-5", "claude-sonnet-5-5", "claude-haiku-5-5", "claude-fable-5-2", "claude-fable-5-1"},
		HeaderHints: []string{"X-Vertex-AI-LLM-Request-Type", "X-Vertex-AI-LLM-Shared-Request-Type"}},
	{ID: "deepseek", Name: "DeepSeek", Icon: "deepseek-color", Kind: KindVendor, Catalog: "deepseek",
		Chat: "https://api.deepseek.com/v1", Responses: "https://api.deepseek.com/v1", Anthropic: "https://api.deepseek.com/anthropic",
		Website: "https://platform.deepseek.com", KeysURL: "https://platform.deepseek.com/api_keys"},
	{ID: "xai", Name: "xAI", Icon: "xai", Kind: KindVendor, Catalog: "xai",
		Chat: "https://api.x.ai/v1", Responses: "https://api.x.ai/v1", Anthropic: "https://api.x.ai",
		Website: "https://console.x.ai", KeysURL: "https://console.x.ai"},
	// Meta's Model API (dev.meta.ai/docs, read 12-06): the Muse models at
	// api.meta.ai/v1, a key from the dashboard (LLM_…) as a Bearer, its
	// /v1/models listing them, Responses and Chat Completions both served.
	// Its Messages API (/v1/messages at api.meta.ai) is left out: it turns
	// away with a 400 any top-level field it doesn't know, stop_sequences,
	// top_k, thinking disabled and a named tool_choice, and Claude Code's
	// requests carry fields of their own, so they are translated instead
	// of passed through. A Muse Code plan's credential is "for use with
	// Muse Code only" (docs/muse-code/subscriptions), so this is the
	// pay-as-you-go key alone. Its /v1/models lists the text models
	// alone, so Muse Image, drawn at /v1/images/generations
	// (dev.meta.ai/docs/api-reference/images/create-image), is named
	// here (#9153).
	{ID: "meta", Name: "Meta Model API", Short: "Meta", Icon: "meta-color", Kind: KindVendor, Catalog: "meta",
		Chat: "https://api.meta.ai/v1", Responses: "https://api.meta.ai/v1",
		Drawers: []string{"muse-image-1.0"},
		Website: "https://dev.meta.ai/docs", KeysURL: "https://dev.meta.ai"},
	// Kimi's key pages and sites carry its referral (aff=magpie), as its
	// partner card's do: Kimi sponsors magpie
	{ID: "moonshot", Name: "Kimi", Icon: "kimi", Kind: KindVendor, Catalog: "moonshotai",
		Chat: "https://api.moonshot.ai/v1", Anthropic: "https://api.moonshot.ai/anthropic",
		Website: "https://platform.kimi.ai?aff=magpie", KeysURL: "https://platform.kimi.ai/console/api-keys?aff=magpie"},
	{ID: "moonshot-cn", Name: "Kimi (China)", Icon: "kimi", Kind: KindVendor, Catalog: "moonshotai",
		Chat: "https://api.moonshot.cn/v1", Anthropic: "https://api.moonshot.cn/anthropic",
		Website: "https://platform.kimi.com?aff=magpie", KeysURL: "https://platform.kimi.com/console/api-keys?aff=magpie"},
	// a Kimi Code membership's own endpoints (k3, kimi-for-coding …): Kimi
	// lets members use them from third-party tools, keyed at its console
	{ID: "kimi-code", Name: "Kimi Code", Icon: "kimi", Kind: KindVendor, Catalog: "kimi-code-plan-global",
		Chat: "https://api.kimi.ai/coding/v1", Anthropic: "https://api.kimi.ai/coding",
		Note:    "Membership",
		Website: "https://www.kimi.ai/code?aff=magpie", KeysURL: "https://www.kimi.ai/code/console?aff=magpie"},
	{ID: "kimi-code-cn", Name: "Kimi Code (China)", Icon: "kimi", Kind: KindVendor, Catalog: "kimi-code-plan-cn",
		Chat: "https://api.kimi.com/coding/v1", Anthropic: "https://api.kimi.com/coding",
		Note:    "Membership",
		Website: "https://www.kimi.com/code?aff=magpie", KeysURL: "https://www.kimi.com/code/console?aff=magpie"},
	{ID: "zhipu", Name: "Zhipu GLM", Icon: "zhipu-color", Kind: KindVendor, Catalog: "zhipuai",
		Chat: "https://open.bigmodel.cn/api/paas/v4", Anthropic: "https://open.bigmodel.cn/api/anthropic",
		Website: "https://open.bigmodel.cn", KeysURL: "https://open.bigmodel.cn/usercenter/proj-mgmt/apikeys",
		// a GLM Coding Plan is served at its own OpenAI endpoint: a plan's key
		// sent to the pay-as-you-go one is told it has no balance. The plan
		// serves the Responses API at /api/v1 as well: its tool pages give
		// it for Codex, wire_api = "responses" (#306). The plan's models are
		// looked up in models.dev's catalog of the plan first: a model the
		// plan has before pay as you go does (GLM-5.4, which takes images;
		// ApocalypseYun on X) is listed there alone, and read as a text
		// model of no known window. membershipCatalogs keeps its $0 out of
		// prices.
		RegionLabel: "Plan", KeyPlans: true, Regions: []Region{
			{ID: "api", Name: "Pay as you go", Chat: "https://open.bigmodel.cn/api/paas/v4", Anthropic: "https://open.bigmodel.cn/api/anthropic", Catalog: "zhipuai"},
			{ID: "coding", Name: "Coding Plan", Chat: "https://open.bigmodel.cn/api/coding/paas/v4", Responses: "https://open.bigmodel.cn/api/v1", Anthropic: "https://open.bigmodel.cn/api/anthropic", Catalog: "zhipuai-coding-plan, zhipuai"},
		}},
	{ID: "zai", Name: "Z.ai", Icon: "zai", Kind: KindVendor, Catalog: "zai, zhipuai",
		Chat: "https://api.z.ai/api/paas/v4", Anthropic: "https://api.z.ai/api/anthropic",
		Website: "https://z.ai", KeysURL: "https://z.ai/manage-apikey/apikey-list",
		// the plan's models looked up in its own catalog first, as Zhipu's
		RegionLabel: "Plan", KeyPlans: true, Regions: []Region{
			{ID: "api", Name: "Pay as you go", Chat: "https://api.z.ai/api/paas/v4", Anthropic: "https://api.z.ai/api/anthropic", Catalog: "zai, zhipuai"},
			{ID: "coding", Name: "Coding Plan", Chat: "https://api.z.ai/api/coding/paas/v4", Responses: "https://api.z.ai/api/v1", Anthropic: "https://api.z.ai/api/anthropic", Catalog: "zai-coding-plan, zai, zhipuai"},
		}},
	{ID: "minimax", Name: "MiniMax", Icon: "minimax-color", Kind: KindVendor, Catalog: "minimax",
		Chat: "https://api.minimax.io/v1", Anthropic: "https://api.minimax.io/anthropic",
		Website: "https://platform.minimax.io", KeysURL: "https://platform.minimax.io/user-center/basic-information/interface-key"},
	{ID: "minimax-cn", Name: "MiniMax (China)", Icon: "minimax-color", Kind: KindVendor, Catalog: "minimax",
		Chat: "https://api.minimaxi.com/v1", Anthropic: "https://api.minimaxi.com/anthropic",
		Website: "https://platform.minimaxi.com", KeysURL: "https://platform.minimaxi.com/user-center/basic-information/interface-key"},
	// a Step Plan is served at its own endpoints (step_plan/…), its key
	// refused at the pay-as-you-go ones
	{ID: "stepfun", Name: "StepFun", Icon: "stepfun", Kind: KindVendor, Catalog: "stepfun-ai-step-plan, stepfun-ai",
		Chat: "https://api.stepfun.ai/step_plan/v1", Anthropic: "https://api.stepfun.ai/step_plan",
		Website: "https://platform.stepfun.ai", KeysURL: "https://platform.stepfun.ai/interface-key",
		RegionLabel: "Plan", KeyPlans: true, Regions: []Region{
			{ID: "plan", Name: "Step Plan", Chat: "https://api.stepfun.ai/step_plan/v1", Anthropic: "https://api.stepfun.ai/step_plan"},
			{ID: "api", Name: "Pay as you go", Chat: "https://api.stepfun.ai/v1", Anthropic: "https://api.stepfun.ai"},
		}},
	{ID: "stepfun-cn", Name: "StepFun (China)", Icon: "stepfun", Kind: KindVendor, Catalog: "stepfun-step-plan, stepfun",
		Chat: "https://api.stepfun.com/step_plan/v1", Anthropic: "https://api.stepfun.com/step_plan",
		Website: "https://platform.stepfun.com", KeysURL: "https://platform.stepfun.com/interface-key",
		RegionLabel: "Plan", KeyPlans: true, Regions: []Region{
			{ID: "plan", Name: "Step Plan", Chat: "https://api.stepfun.com/step_plan/v1", Anthropic: "https://api.stepfun.com/step_plan"},
			{ID: "api", Name: "Pay as you go", Chat: "https://api.stepfun.com/v1", Anthropic: "https://api.stepfun.com"},
		}},
	// Xiaomi MiMo (#174): a Token Plan's tp- key is spent at its region's
	// own host (China, Singapore, Europe), pay as you go at api.xiaomimimo.com;
	// each serves chat completions, Responses and Anthropic messages. Each
	// region names its own catalog: a plan's lists its models (at $0, which
	// membershipCatalogs keeps out of prices) before xiaomi's, pay as you go
	// xiaomi's alone (#1873). The preset's is plan-cn's, the region its
	// endpoints are at, which a provider saved before the regions had their
	// own still holds and so follows its region.
	{ID: "xiaomi", Name: "Xiaomi MiMo", Icon: "mimocode", Kind: KindVendor, Catalog: "xiaomi-token-plan-cn, xiaomi",
		Chat: "https://token-plan-cn.xiaomimimo.com/v1", Responses: "https://token-plan-cn.xiaomimimo.com/v1", Anthropic: "https://token-plan-cn.xiaomimimo.com/anthropic",
		Note:    "Token Plan · pay as you go",
		Website: "https://platform.xiaomimimo.com", KeysURL: "https://platform.xiaomimimo.com/token-plan",
		KeyPlans: true, Regions: []Region{
			{ID: "plan-cn", Name: "Plan · China", Chat: "https://token-plan-cn.xiaomimimo.com/v1", Responses: "https://token-plan-cn.xiaomimimo.com/v1", Anthropic: "https://token-plan-cn.xiaomimimo.com/anthropic", Catalog: "xiaomi-token-plan-cn, xiaomi"},
			{ID: "plan-sgp", Name: "Plan · Singapore", Chat: "https://token-plan-sgp.xiaomimimo.com/v1", Responses: "https://token-plan-sgp.xiaomimimo.com/v1", Anthropic: "https://token-plan-sgp.xiaomimimo.com/anthropic", Catalog: "xiaomi-token-plan-sgp, xiaomi"},
			{ID: "plan-ams", Name: "Plan · Europe", Chat: "https://token-plan-ams.xiaomimimo.com/v1", Responses: "https://token-plan-ams.xiaomimimo.com/v1", Anthropic: "https://token-plan-ams.xiaomimimo.com/anthropic", Catalog: "xiaomi-token-plan-ams, xiaomi"},
			{ID: "api", Name: "Pay as you go", Chat: "https://api.xiaomimimo.com/v1", Responses: "https://api.xiaomimimo.com/v1", Anthropic: "https://api.xiaomimimo.com/anthropic", Catalog: "xiaomi"},
		}},
	// Meituan's LongCat API platform (hoobnn on Discord): its own LongCat
	// models at api.longcat.chat, one host for longcat.chat's and
	// longcat.ai's accounts, chat completions and Responses under
	// /openai/v1 and Anthropic messages under /anthropic, a key as a
	// Bearer on both (x-api-key alone is "missing_api_key"); its list is
	// /openai/v1/models (API 文档 api-docs, api/models, cc-switch, read
	// 11-02).
	{ID: "longcat", Name: "LongCat", Icon: "longcat", Kind: KindVendor, Catalog: "longcat",
		Chat: "https://api.longcat.chat/openai/v1", Responses: "https://api.longcat.chat/openai/v1", Anthropic: "https://api.longcat.chat/anthropic",
		Website: "https://longcat.chat/platform/docs/zh/api-docs", KeysURL: "https://longcat.chat/platform/api_keys"},
	// China Telecom's 星辰MaaS on 天翼AI开放平台 (qtwaiter on X): its own
	// Xing and TeleChat models at api-maas.teleai.com.cn/v1, chat
	// completions, Responses and Anthropic messages at one address, a key
	// as a Bearer (首次调用 API, 标准模型接入文档, 兼容 Responses API, 接入
	// Agent 工具, read 12-05). No doc names a /models list, so the models
	// are the three its docs give, ids as written (they are case-sensitive).
	{ID: "teleai", Name: "TeleAI", Icon: "teleai-color", Kind: KindVendor,
		Chat: "https://api-maas.teleai.com.cn/v1", Responses: "https://api-maas.teleai.com.cn/v1", Anthropic: "https://api-maas.teleai.com.cn",
		Note:    "星辰MaaS · 中国电信",
		Website: "https://www.teleai.com.cn/docOverview", KeysURL: "https://console.teleai.com.cn/model-service-web/system-management/api-key",
		NoList: true,
		Models: []string{"Xing4.0-29B-A4B", "TeleChat3-438B-A24B", "Xing4.1-Preview"}},
	// Baidu Qianfan: a personal and an enterprise Token Plan, each at its
	// own endpoints under qianfan.baidubce.com on a key of its own; pay as
	// you go is the v2 API at the host's root, which serves its model list
	// at /v2/models — the plans serve none (their /models is 404), so the
	// models given are the plans' union as each documents them, with
	// deepseek-v4-flash, deepseek-v3.2 and glm-5 the enterprise plan's
	// alone; qianfan-code-latest is whichever the console has picked.
	{ID: "baidu-qianfan", Name: "Baidu Qianfan", Icon: "baiducloud-color", Kind: KindVendor,
		Chat: "https://qianfan.baidubce.com/v2/tokenplan/personal", Responses: "https://qianfan.baidubce.com/v2/tokenplan/personal", Anthropic: "https://qianfan.baidubce.com/anthropic/tokenplan/personal",
		Note:    "Token Plan · pay as you go",
		Website: "https://cloud.baidu.com/doc/qianfan/s/Dmrabu8b6", KeysURL: "https://console.bce.baidu.com/qianfan/resource/token-plan",
		RegionLabel: "Plan", KeyPlans: true, Regions: []Region{
			{ID: "personal", Name: "Token Plan Personal", Chat: "https://qianfan.baidubce.com/v2/tokenplan/personal", Responses: "https://qianfan.baidubce.com/v2/tokenplan/personal", Anthropic: "https://qianfan.baidubce.com/anthropic/tokenplan/personal"},
			{ID: "team", Name: "Token Plan Enterprise", Chat: "https://qianfan.baidubce.com/v2/tokenplan/team", Responses: "https://qianfan.baidubce.com/v2/tokenplan/team", Anthropic: "https://qianfan.baidubce.com/anthropic/tokenplan/team"},
			{ID: "api", Name: "Pay as you go", Chat: "https://qianfan.baidubce.com/v2", Responses: "https://qianfan.baidubce.com/v2", Anthropic: "https://qianfan.baidubce.com/anthropic",
				Lists: true, KeysURL: "https://console.bce.baidu.com/iam/#/iam/apikey/list"},
		},
		NoList: true,
		Models: []string{"qianfan-code-latest", "deepseek-v4.1-flash", "deepseek-v4-pro", "deepseek-v4-pro-0813",
			"deepseek-v4-flash", "deepseek-v4-flash-0731", "deepseek-v3.2", "glm-5.3", "glm-5.3-flash", "glm-5.2", "glm-5.1", "glm-5"}},
	// Tencent Cloud (Jorben on Discord: one Tencent Cloud, its plan and
	// pay as you go picked inside it, as Xiaomi MiMo's are), once three
	// presets, whose ids still name it, each at its region (presetAliases):
	//
	// Its Token Plan (TokenHub's subscription): 个人版, a general and a Hy
	// plan on one sk-tp- key, and 企业版 (#1574), a team's monthly plan, its
	// 专业套餐 counted in credits and its 轻享套餐 in tokens. Both are served
	// at the same endpoints on TokenHub's hosts under /plan: chat
	// completions and Responses at /plan/v3, Anthropic messages at
	// /plan/anthropic (个人版 product/1823/130060, 130119, its Codex page
	// 130071 with wire_api "responses"; 企业版 130659), the key telling the
	// plan. China's is one region for both, so its models are the two
	// plans' together; 企业版 alone is sold in Singapore too. models.dev's
	// tencent-token-plan is China's, so only that region reads it, before
	// tencent-tokenhub for the shared models it leaves out. magpie asks the
	// plan's /models first, and these are what an editor shows when it
	// lists none, as it did for big_yooooo on X (11-28). They are the
	// model tables of 130060 (通用 and Hy) and 130659 (广州, 新加坡), both
	// updated 2026-11-25, read on 11-28: each model's first id, without
	// the dashed aliases (glm-5-3, minimax-m-3-0) or the 原厂直供
	// deepseek/… ids, and without a model taken off or going within two
	// weeks (minimax-m2.7 off 11-17, hy4-preview 12-07,
	// deepseek-v4-flash-202605 12-10).
	// 个人版 was at api.lkeap.cloud.tencent.com
	// until Tencent moved it (ysm119 on Discord, 11-02): a provider saved
	// there is moved (movedEndpoints).
	//
	// TokenHub pay as you go: an API key of TokenHub's own (not the plan's
	// sk-tp-), at tokenhub.tencentmaas.com in Guangzhou and
	// tokenhub-intl.tencentmaas.com in Singapore. Each serves chat
	// completions and Responses under /v1 (Responses converted from chat
	// on its side for the models that speak chat alone) and Anthropic
	// messages at /v1/messages, with its list at /v1/models. It serves Hy
	// and other makers' models (DeepSeek, GLM, Kimi, MiniMax, Qwen …):
	// Hosts, and models.dev's tencent-tokenhub for their names and prices.
	{ID: "tencent-cloud", Name: "Tencent Cloud", Icon: "tencentcloud-color", Kind: KindVendor, Hosts: true,
		Chat: "https://tokenhub.tencentmaas.com/plan/v3", Responses: "https://tokenhub.tencentmaas.com/plan/v3", Anthropic: "https://tokenhub.tencentmaas.com/plan/anthropic",
		Note:    "Token Plan · pay as you go",
		Website: "https://cloud.tencent.com/document/product/1823/130060", KeysURL: "https://console.cloud.tencent.com/tokenhub/tokenplan",
		KeyPlans: true, Regions: []Region{
			{ID: "plan", Name: "Plan · China", Chat: "https://tokenhub.tencentmaas.com/plan/v3", Responses: "https://tokenhub.tencentmaas.com/plan/v3", Anthropic: "https://tokenhub.tencentmaas.com/plan/anthropic",
				Website: "https://cloud.tencent.com/document/product/1823/130060", KeysURL: "https://console.cloud.tencent.com/tokenhub/tokenplan",
				Catalog: "tencent-token-plan, tencent-tokenhub",
				Models: []string{"tc-code-latest", "auto", "hy4", "hy4-flash", "hy3",
					"glm-5.4", "glm-5.3", "glm-5.3-flash", "glm-5.3-flashx", "glm-5.2",
					"kimi-k3.1-pro", "kimi-k3.1-pro-highspeed", "kimi-k3", "kimi-k2.7-code", "kimi-k2.7-code-highspeed", "kimi-k2.6",
					"deepseek-v4.1-flash-1017", "deepseek-v4.1-flash", "deepseek-v4-pro", "deepseek-v4-pro-0813", "deepseek-v4-pro-202606",
					"minimax-m3.1-flash", "minimax-m3", "mimo-v2.6-pro", "mimo-v2.6-flash"}},
			{ID: "cn", Name: "Pay as you go · China", Chat: "https://tokenhub.tencentmaas.com/v1", Responses: "https://tokenhub.tencentmaas.com/v1", Anthropic: "https://tokenhub.tencentmaas.com",
				Website: "https://cloud.tencent.com/document/product/1823/130078", KeysURL: "https://console.cloud.tencent.com/tokenhub/apikey", Catalog: "tencent-tokenhub"},
			{ID: "intl", Name: "Pay as you go · Global", Chat: "https://tokenhub-intl.tencentmaas.com/v1", Responses: "https://tokenhub-intl.tencentmaas.com/v1", Anthropic: "https://tokenhub-intl.tencentmaas.com",
				Website: "https://www.tencentcloud.com/document/product/1300/78939", KeysURL: "https://console.tencentcloud.com/tokenhub/apikey", Catalog: "tencent-tokenhub"},
			{ID: "enterprise-intl", Name: "Enterprise plan · Global", Chat: "https://tokenhub-intl.tencentmaas.com/plan/v3", Responses: "https://tokenhub-intl.tencentmaas.com/plan/v3", Anthropic: "https://tokenhub-intl.tencentmaas.com/plan/anthropic",
				Website: "https://cloud.tencent.com/document/product/1823/130659", KeysURL: "https://console.tencentcloud.com/tokenhub/tokenplan",
				Models: []string{"auto", "hy4", "hy4-flash",
					"glm-5.3", "glm-5.3-flash", "glm-5.3-flashx", "glm-5.2",
					"kimi-k3.1-pro", "kimi-k3.1-pro-highspeed", "kimi-k3", "kimi-k2.7-code", "kimi-k2.7-code-highspeed",
					"deepseek-v4.1-flash-1017", "deepseek-v4.1-flash", "deepseek-v4-pro", "deepseek-v4-pro-0813", "deepseek-v4-pro-202606",
					"minimax-m3.1-flash", "minimax-m3", "mimo-v2.6-pro", "mimo-v2.6-flash"}},
		}},
	// Huawei Cloud MaaS's Token Plan: personal accounts in 西南-贵阳一, its
	// quota spent only at the plan's own endpoints under /plan (v2 for chat
	// completions, anthropic for messages; its Claude Code, OpenClaw, Cherry
	// Studio and CodeArts pages), a MaaS key to either. No Responses.
	{ID: "huaweicloud", Name: "Huawei Cloud MaaS", Short: "Huawei Cloud", Icon: "huaweicloud-color", Kind: KindVendor,
		Chat: "https://api.modelarts-maas.com/plan/v2", Anthropic: "https://api.modelarts-maas.com/plan/anthropic",
		Note:    "Token Plan · 西南-贵阳一",
		Website: "https://support.huaweicloud.com/Token-plan-maas/tokenplan-maas-0001.html", KeysURL: "https://console.huaweicloud.com/modelarts/?#/model-studio/authmanage",
		RegionLabel: "Plan", KeyPlans: true, Regions: []Region{
			{ID: "plan", Name: "Token Plan", Chat: "https://api.modelarts-maas.com/plan/v2", Anthropic: "https://api.modelarts-maas.com/plan/anthropic"},
			{ID: "api", Name: "Pay as you go", Chat: "https://api.modelarts-maas.com/openai/v1", Anthropic: "https://api.modelarts-maas.com/anthropic"},
		},
		Models: []string{"glm-5.3", "glm-5.1", "kimi-k2.6", "deepseek-v4.1-flash", "deepseek-v4-flash"}},
	// Volcengine Ark (火山方舟): a Coding Plan's quota is spent only at
	// /api/coding/v3 (chat completions and Responses; its Codex page sets
	// wire_api "responses") and /api/coding (messages), an Agent Plan's only
	// at /api/plan/v3 (chat completions and Responses, its Hermes page) and
	// /api/plan, with a key of its own; pay-as-you-go is /api/v3, which
	// both plans' pages warn bills apart. Their versioned paths are used as
	// written: no /v1 goes on them. Coding's /models lists Ark's general
	// catalog, not the plan's models; Agent's returns 404, or 401 to the
	// plan's key. Only pay-as-you-go's /models is asked.
	{ID: "volcengine", Name: "Volcengine Ark", Icon: "volcengine-color", Kind: KindVendor,
		Chat: "https://ark.cn-beijing.volces.com/api/coding/v3", Responses: "https://ark.cn-beijing.volces.com/api/coding/v3", Anthropic: "https://ark.cn-beijing.volces.com/api/coding",
		Note:    "火山方舟 · Coding / Agent Plan",
		Website: "https://www.volcengine.com/docs/82379/1925114", KeysURL: "https://ark.volcengine.com/region:cn-beijing/apikey",
		RegionLabel: "Plan", KeyPlans: true, Regions: []Region{
			{ID: "coding", Name: "Coding Plan", Chat: "https://ark.cn-beijing.volces.com/api/coding/v3", Responses: "https://ark.cn-beijing.volces.com/api/coding/v3", Anthropic: "https://ark.cn-beijing.volces.com/api/coding",
				Models: arkPlanModels, Images: arkPlanImages, Catalog: "volcengine-coding-plan, volcengine",
				Embeddings: []string{"doubao-embedding-vision"}},
			{ID: "agent", Name: "Agent Plan", Chat: "https://ark.cn-beijing.volces.com/api/plan/v3", Responses: "https://ark.cn-beijing.volces.com/api/plan/v3", Anthropic: "https://ark.cn-beijing.volces.com/api/plan",
				Models: arkAgentPlanModels, Images: arkPlanImages, Catalog: "volcengine-coding-plan, volcengine",
				Embeddings: []string{"doubao-embedding-vision"},
				Drawers:    []string{"doubao-seedream-5-0-pro", "doubao-seedream-5.0-flash", "doubao-seedream-5.5"},
				Videos:     []string{"doubao-seedance-2.0", "doubao-seedance-2.0-fast", "doubao-seedance-2.0-mini", "doubao-seedance-2.5", "doubao-seedance-2.5-flash"},
				// asked at openspeech.bytedance.com on the plan's key, not
				// at Ark (the gateway's speech_volcengine.go)
				Speakers: []string{"doubao-seed-tts-2.0"}, Transcribers: []string{"doubao-seed-asr-2.0"}},
			{ID: "api", Name: "Pay as you go", Chat: "https://ark.cn-beijing.volces.com/api/v3", Responses: "https://ark.cn-beijing.volces.com/api/v3", Lists: true, Catalog: "volcengine"},
		},
		// deepseek-v4.1-flash-1214, as both plans' 套餐概览 give it since
		// 12-18 (上下文窗口 1024K, 最大输出 384K, 文本、图片、视频; its card
		// in Ark's console said 1049K on 12-15, XYenon). Neither Ark
		// catalog of models.dev named it on 12-15, and the other vendors'
		// rows for it disagree (Venice's 1,000,000 and 262,144), so the
		// window is Ark's own; 384,000 is the plans' deepseek-v4.1-flash's.
		Facts:  map[string]PlanFact{"deepseek-v4.1-flash-1214": {Context: 1_048_576, Output: 384_000, Images: true}},
		NoList: true},
	{ID: "qwen", Name: "Qwen", Icon: "qwen-color", Kind: KindVendor, Catalog: "alibaba",
		Chat: "https://dashscope-intl.aliyuncs.com/compatible-mode/v1", Anthropic: "https://dashscope-intl.aliyuncs.com/apps/anthropic",
		Note:    "DashScope · intl",
		Website: "https://modelstudio.console.alibabacloud.com", KeysURL: "https://modelstudio.console.alibabacloud.com/?tab=playground#/api-key"},
	{ID: "qwen-cn", Name: "Qwen (China)", Icon: "qwen-color", Kind: KindVendor, Catalog: "alibaba",
		Chat: "https://dashscope.aliyuncs.com/compatible-mode/v1", Anthropic: "https://dashscope.aliyuncs.com/apps/anthropic",
		Note:    "DashScope · China",
		Website: "https://bailian.console.aliyun.com", KeysURL: "https://bailian.console.aliyun.com/?tab=model#/api-key"},
	// Alibaba's Token Plan is sold twice, each on a key of its own (sk-sp-)
	// that only its own host takes, serving chat completions and Anthropic
	// messages: on the Qwen AI platform (platform.qianwenai.com) at
	// token-plan.maas.qianwenaiapi.com, and on Alibaba Cloud Bailian
	// (bailian.console.aliyun.com) at token-plan.cn-beijing.maas.aliyuncs.com
	// (#1506). The models given are the plans' text models as their
	// overviews list them, for when the host gives no list. The two at
	// aliyuncs.com read the plan's credits with the account's AccessKey
	// (alibaba_usage.go); the Qwen AI platform's with a sign-in to the
	// platform, as its own QianWen CLI does (qianwen_plan.go).
	{ID: "qwen-token-plan", Name: "Qwen Token Plan", Short: "Qwen Plan", Icon: "qwen-color", Kind: KindVendor, Catalog: "alibaba-token-plan-cn, alibaba",
		Chat: "https://token-plan.maas.qianwenaiapi.com/compatible-mode/v1", Anthropic: "https://token-plan.maas.qianwenaiapi.com/apps/anthropic",
		Note:    "Qwen AI platform · subscription",
		Website: "https://platform.qianwenai.com/docs/token-plan/overview", KeysURL: "https://platform.qianwenai.com/home/analytics/token-plan/individual",
		Models:  alibabaPlanModels,
		Drawers: alibabaPlanDrawers, Videos: alibabaPlanVideos, Speakers: alibabaPlanSpeakers, Transcribers: alibabaPlanTranscribers},
	// Bailian's also serves the OpenAI Responses API at the same
	// /compatible-mode/v1 base (Codex guide sets wire_api = "responses",
	// #9203), and answers its decision model, decision-model, on
	// System One at /compatible-mode/v1/systemone with the same key
	// (token-plan-decision-model; the personal plan only), so a routing
	// group can be classified by it
	{ID: "bailian-token-plan", Name: "Bailian Token Plan", Short: "Bailian Plan", Icon: "bailian-color", Kind: KindVendor, Catalog: "alibaba-token-plan-cn, alibaba",
		Chat: bailianTokenPlanBase, Responses: bailianTokenPlanBase, Anthropic: "https://token-plan.cn-beijing.maas.aliyuncs.com/apps/anthropic",
		Decide:  bailianTokenPlanBase,
		Note:    "Alibaba Cloud Bailian · subscription",
		Website: "https://help.aliyun.com/zh/model-studio/token-plan-overview", KeysURL: "https://bailian.console.aliyun.com/cn-beijing/subscription/token-plan/personal",
		Models:  alibabaPlanModels,
		Drawers: alibabaPlanDrawers, Videos: alibabaPlanVideos, Speakers: alibabaPlanSpeakers, Transcribers: alibabaPlanTranscribers},
	// Alibaba Cloud's international Token Plan, the same plan at the
	// Singapore host (sk-sp- keys, #2940). Its quota is read like Bailian's,
	// with the account's AccessKey (alibaba_usage.go).
	{ID: "alibaba-token-plan", Name: "Alibaba Cloud Token Plan", Short: "Alibaba Plan", Icon: "bailian-color", Kind: KindVendor, Catalog: "alibaba-token-plan, alibaba",
		Chat: "https://token-plan.ap-southeast-1.maas.aliyuncs.com/compatible-mode/v1", Anthropic: "https://token-plan.ap-southeast-1.maas.aliyuncs.com/apps/anthropic",
		Note:    "Alibaba Cloud Model Studio · subscription",
		Website: "https://www.alibabacloud.com/help/en/model-studio/token-plan-personal-quick-start", KeysURL: "https://modelstudio.console.alibabacloud.com/ap-southeast-1/?tab=globalset#/efm/token_plan",
		Models:  alibabaPlanModels,
		Drawers: alibabaPlanDrawers, Videos: alibabaPlanVideos, Speakers: alibabaPlanSpeakers, Transcribers: alibabaPlanTranscribers},
	// Qwen Cloud (qwencloud.com) is Alibaba's international Qwen platform,
	// on keys of its own made at home.qwencloud.com, at
	// {region}.maas.qwencloudapi.com (docs.qwencloud.com, "Regions and
	// endpoints"): pay as you go (sk-ws- keys, each kept to its region) in
	// six regions, Singapore the default, and the Token Plan (sk-sp- keys)
	// at token-plan.maas.qwencloudapi.com, Singapore only. Each key gets 401
	// at the other's host, so the plan is a preset of its own as Alibaba's
	// other two are. The plan's models are its overview's text models.
	{ID: "qwencloud-token-plan", Name: "Qwen Cloud Token Plan", Short: "Qwen Cloud Plan", Icon: "qwen-color", Kind: KindVendor, Catalog: "alibaba-token-plan, alibaba",
		Chat: "https://token-plan.maas.qwencloudapi.com/compatible-mode/v1", Anthropic: "https://token-plan.maas.qwencloudapi.com/apps/anthropic",
		Note:    "Qwen Cloud · subscription",
		Website: "https://docs.qwencloud.com/token-plan/overview", KeysURL: "https://home.qwencloud.com/analytics/token-plan/individual",
		Models:  alibabaPlanModels,
		Drawers: append(slices.Clone(alibabaPlanDrawers), "qwen-image-2.0-pro", "qwen-image-2.0"), Videos: alibabaPlanVideos,
		Speakers: alibabaPlanSpeakers, Transcribers: alibabaPlanTranscribers},
	{ID: "qwencloud", Name: "Qwen Cloud", Icon: "qwen-color", Kind: KindVendor, Catalog: "alibaba",
		Chat: qwenCloudChat("ap-southeast-1"), Anthropic: qwenCloudAnthropic("ap-southeast-1"),
		Note:    "Qwen Cloud · pay as you go",
		Website: "https://docs.qwencloud.com/developer-guides/getting-started/regions", KeysURL: "https://home.qwencloud.com/api-keys",
		Regions: qwenCloudRegions("ap-southeast-1", "us-east-1", "eu-central-1", "ap-northeast-1", "cn-hongkong", "cn-beijing")},
	{ID: "mistral", Name: "Mistral", Icon: "mistral-color", Kind: KindVendor, Catalog: "mistral",
		// Responses for a Studio key alone (mistral_responses.go)
		Chat: mistralBase, Responses: mistralBase,
		// a Vibe plan's key too (Pro, Student, Team: jtbbtnt54249 on X), got
		// from the editor's sign-in (mistral_signin.go)
		Note:    "API key or Vibe plan",
		Website: "https://console.mistral.ai", KeysURL: "https://console.mistral.ai/api-keys"},
	// Voyage AI makes embedding and rerank models alone, at
	// api.voyageai.com/v1/embeddings and /v1/rerank with a Bearer key
	// (docs.voyageai.com/reference/embeddings-api, reranker-api, read
	// 11-06). It has no /models, so its models are the docs' (pricing,
	// embeddings, reranker): the current ones first, then the older ones
	// it still serves. Its contextualized and multimodal embeddings are on
	// APIs of their own, which magpie doesn't serve. heatonz on Discord.
	{ID: "voyage", Name: "Voyage AI", Icon: "voyage-color", Kind: KindVendor,
		Chat:    "https://api.voyageai.com/v1",
		Website: "https://docs.voyageai.com", KeysURL: "https://dashboard.voyageai.com/organization/api-keys",
		NoList: true,
		Embeddings: []string{"voyage-4-large", "voyage-4", "voyage-4-lite", "voyage-code-4", "voyage-finance-2", "voyage-law-2",
			"voyage-3-large", "voyage-3.5", "voyage-3.5-lite", "voyage-code-3", "voyage-code-2"},
		Rerankers: []string{"rerank-3", "rerank-3-lite", "rerank-2.5", "rerank-2.5-lite"}},
	{ID: "groq", Name: "Groq", Icon: "groq", Kind: KindVendor, Catalog: "groq", Hosts: true,
		Chat: "https://api.groq.com/openai/v1", Responses: "https://api.groq.com/openai/v1",
		Website: "https://console.groq.com", KeysURL: "https://console.groq.com/keys"},
	// Amazon Bedrock (#176), with a Bedrock API key (AWS_BEARER_TOKEN_BEDROCK),
	// or an AWS access key in its place that signs each request with SigV4
	// (#7687, SignsWithAccessKey): its runtime serves Claude on Anthropic's messages at
	// /anthropic/v1/messages and the other models on chat completions at
	// /openai/v1, and OpenAI's GPT models (not gpt-oss) on the Responses
	// API there too, each in the region picked. It has no list to ask, so the
	// models are given, and the ones AWS launched since are found beside them
	// (bedrock_new.go): Claude and GPT-6 as their global. inference
	// profiles, which every commercial region routes (GPT-6 has no in-region
	// id there), then the in-region ids of the others, which not every
	// region serves (gpt-oss isn't in ap-southeast-1); one kept in a
	// geography (us., eu., apac., jp., au.) is typed in by hand, and the
	// found ones are then of that geography. Each new id
	// is the Global inference ID its AWS model card gives (Opus 5.6, Sonnet
	// 5.6, Haiku 5.5, GPT-6.3 Astra and GPT-6.2 Sol, read 2026-12-24), at
	// every region below. Opus 5.5 stays first: an agent given no model of
	// its own takes the first, and AWS refuses Opus 5.6 until the account's
	// data retention mode is changed (NeedsAWSReview). No more than
	// manyModels are listed: with none picked that many are served, and one
	// past it would leave the agents.
	{ID: "bedrock", Name: "Amazon Bedrock", Icon: "bedrock-color", Kind: KindVendor,
		Chat: bedrockChat("us-east-1"), Responses: bedrockChat("us-east-1"), Anthropic: bedrockAnthropic("us-east-1"),
		Note:    "Bedrock API key",
		Website: "https://aws.amazon.com/bedrock/", KeysURL: "https://console.aws.amazon.com/bedrock/home#/api-keys",
		Regions: bedrockRegions("us-east-1", "us-east-2", "us-west-2", "eu-central-1", "eu-west-1", "eu-west-3",
			"ap-northeast-1", "ap-southeast-1", "ap-southeast-2", "ap-south-1"),
		NoList: true,
		Models: []string{"global.anthropic.claude-opus-5-5", "global.anthropic.claude-opus-5-6", "global.anthropic.claude-sonnet-5-6",
			"global.anthropic.claude-haiku-5-5", "global.anthropic.claude-sonnet-5-5", "global.anthropic.claude-sonnet-5", "global.anthropic.claude-opus-5",
			"global.anthropic.claude-fable-5-2", "global.anthropic.claude-fable-5-1", "global.anthropic.claude-opus-4-8", "global.anthropic.claude-opus-4-7",
			"global.anthropic.claude-haiku-4-5-20251001-v1:0",
			"global.openai.gpt-6.3-astra", "global.openai.gpt-6.2-sol", "global.openai.gpt-6-astra", "global.openai.gpt-6-sol", "global.openai.gpt-6-luna",
			"openai.gpt-oss-120b-1:0", "openai.gpt-oss-20b-1:0", "qwen.qwen3-coder-480b-a35b-v1:0", "deepseek.v3.2",
			"moonshotai.kimi-k2.5", "zai.glm-5", "minimax.minimax-m2.5"}},
	// Amazon Bedrock's Mantle endpoint (@marktoown on X), with the same
	// Bedrock API key or AWS access key (signed for "bedrock-mantle"): OpenAI's chat completions and Responses at /v1 (some
	// models at /openai/v1, which the gateway picks per model: MantleBase)
	// and Anthropic's Messages at /anthropic/v1/messages, in-region model
	// ids alone (anthropic.claude-sonnet-5, openai.gpt-oss-120b; no
	// global. or us. profiles). Unlike the runtime it lists its models at
	// /v1/models, so the list is the account's own, Mantle-only models
	// among them (Claude Mythos 5, GPT-5.5, Gemma 4, Grok 4.3). The regions
	// are the commercial ones whose bedrock-mantle host answered on
	// 2026-10-16; the runtime's eu-west-3 has none.
	{ID: "bedrock-mantle", Name: "Amazon Bedrock (Mantle)", Short: "Bedrock Mantle", Icon: "bedrock-color", Kind: KindVendor, Hosts: true,
		Chat: mantleOpenAIBase("us-east-1"), Responses: mantleOpenAIBase("us-east-1"), Anthropic: mantleAnthropic("us-east-1"),
		Note:    "Bedrock API key",
		Website: "https://docs.aws.amazon.com/bedrock/latest/userguide/endpoints.html", KeysURL: "https://console.aws.amazon.com/bedrock/home#/api-keys",
		Regions: mantleRegions("us-east-1", "us-east-2", "us-west-2", "eu-central-1", "eu-central-2", "eu-north-1", "eu-south-1",
			"eu-west-1", "eu-west-2", "ap-northeast-1", "ap-northeast-2", "ap-south-1", "ap-southeast-1", "ap-southeast-2",
			"ap-southeast-3", "ap-southeast-4", "sa-east-1")},
	// Azure OpenAI, at the user's own resource (azure.go): its v1 API under
	// /openai/v1 for chat completions and Responses, the key in api-key,
	// its deployments' names as the model ids. It hosts other makers'
	// models (Kimi, DeepSeek, Grok …), which models.dev lists under it
	// with no levels, so its list is no maker's word on theirs
	{ID: AzurePreset, Name: "Azure OpenAI", Icon: "azure-color", Kind: KindVendor, Catalog: "azure, openai", Hosts: true,
		Note:         "your resource's endpoint and key",
		Endpoint:     "https://<resource>.openai.azure.com",
		EndpointHint: "Your resource's endpoint, from Keys and Endpoint in the Azure portal. Once added, magpie asks the resource for its deployments with this key, over its v1 API; the deployments' names are the model ids.",
		Website:      "https://ai.azure.com", KeysURL: "https://portal.azure.com/#view/Microsoft_Azure_ProjectOxford/CognitiveServicesHub/~/OpenAI"},
	// Ollama's own hosted models: the local server's API, at ollama.com with
	// a key. Its decision models (Clef), served at /v1/systemone, are the
	// ones its /api/tags gives the "decision" capability (ollama_decide.go)
	{ID: "ollama-cloud", Name: "Ollama Cloud", Icon: "ollama", Kind: KindVendor, Catalog: "ollama-cloud", Hosts: true,
		Chat: "https://ollama.com/v1", Anthropic: "https://ollama.com",
		Decide:  "https://ollama.com/v1",
		Note:    "cloud models, with an API key",
		Website: "https://docs.ollama.com/cloud", KeysURL: "https://ollama.com/settings/keys"},
	// Nous Research's Nous Portal (#392): its own Hermes models and other
	// makers', at inference-api.nousresearch.com/v1, OpenAI's chat
	// completions with a Portal API key as a Bearer (Hermes Agent's
	// nous-api provider, NOUS_API_KEY). Its /v1/messages serves only the
	// anthropic/* models, so Claude Code's requests are translated to chat
	// completions for every model. Model ids are vendor/model, as its
	// /v1/models lists them.
	{ID: "nous", Name: "Nous Portal", Icon: "nousresearch", Kind: KindVendor, Hosts: true,
		Chat:    "https://inference-api.nousresearch.com/v1",
		Note:    "Nous Research · Hermes and other models",
		Website: "https://portal.nousresearch.com", KeysURL: "https://portal.nousresearch.com"},

	// Perplexity's Orchestrator API (burp on Discord): its own models and
	// other makers' (anthropic/…, openai/…, google/…, perplexity/…) on one
	// Perplexity API key, at api.perplexity.ai/orchestrator: chat
	// completions under /v1, Anthropic's Messages at the root (its SDK
	// base URL has no /v1), the list at /v1/models
	// (docs.perplexity.ai/docs/orchestrator/quickstart, read 12-20). Its
	// Responses endpoint is stateless and answers 400 to fields that need
	// server state, so Codex's Responses go through chat completions.
	{ID: "perplexity", Name: "Perplexity", Icon: "perplexity-color", Kind: KindVendor, Hosts: true,
		Chat: "https://api.perplexity.ai/orchestrator/v1", Anthropic: "https://api.perplexity.ai/orchestrator",
		Note:    "Orchestrator API · Perplexity and other models",
		Website: "https://docs.perplexity.ai/docs/orchestrator/quickstart", KeysURL: "https://console.perplexity.ai/project/keys"},

	{ID: "openrouter", Name: "OpenRouter", Icon: "openrouter", Kind: KindRelay, Catalog: "openrouter",
		Chat: "https://openrouter.ai/api/v1", Anthropic: "https://openrouter.ai/api",
		// its decision models (liquid/d1, cloudflare/clef, Jev …), listed
		// apart from its chat models, answer System One at /systemone, so
		// a routing group can be classified by one with the same key
		Decide:  "https://openrouter.ai/api/v1",
		Website: "https://openrouter.ai", KeysURL: "https://openrouter.ai/keys",
		// app attribution, for OpenRouter's rankings and analytics
		HeaderHints: []string{"HTTP-Referer", "X-OpenRouter-Title"}},
	// Vercel's AI Gateway (Archie627 on X): one key for every maker's
	// models, as provider/model ids, on OpenAI's chat completions and
	// Responses at /v1 and Anthropic's Messages at the root, each serving
	// every model (vercel.com/docs/ai-gateway/sdks-and-apis); its /v1/models
	// says each row's type (catalog.VercelGateway)
	{ID: "vercel", Name: "Vercel AI Gateway", Icon: "vercel", Kind: KindRelay, Catalog: "vercel",
		Chat: "https://ai-gateway.vercel.sh/v1", Responses: "https://ai-gateway.vercel.sh/v1", Anthropic: "https://ai-gateway.vercel.sh", Decide: "https://ai-gateway.vercel.sh/v1/decisions",
		Website: "https://vercel.com/docs/ai-gateway", KeysURL: "https://vercel.com/d?to=%2F%5Bteam%5D%2F%7E%2Fai-gateway%2Fapi-keys"},
	// GMI Cloud (aiandcloud on X): OpenAI-compatible chat completions at
	// api.gmi-serving.com/v1, its model list at /v1/models, the key as Bearer
	// (docs.gmicloud.ai quickstart and LLM API reference). Its docs name no
	// Responses or Messages endpoint, so only Chat is set
	{ID: "gmicloud", Name: "GMI Cloud", Icon: "gmicloud", Kind: KindRelay,
		Chat:    "https://api.gmi-serving.com/v1",
		Website: "https://www.gmicloud.ai", KeysURL: "https://console.gmicloud.ai"},
	// Nebius Token Factory (pinmmis on X), once Nebius AI Studio: open
	// models of every maker, as vendor/model ids, on OpenAI's chat
	// completions at api.tokenfactory.nebius.com/v1, the key as Bearer, its
	// list at /v1/models (docs.tokenfactory.nebius.com/api-reference). Its
	// OpenAPI also has /v1/responses, but no doc says which models it
	// serves, so only Chat is set. The regional hosts
	// (api.tokenfactory.<region>.nebius.com, public-serverless) take the
	// same key; this one serves every model and routes by itself.
	{ID: "nebius", Name: "Nebius Token Factory", Short: "Nebius", Icon: "nebius", Kind: KindRelay, Catalog: "nebius",
		Chat:    "https://api.tokenfactory.nebius.com/v1",
		Website: "https://docs.tokenfactory.nebius.com", KeysURL: "https://tokenfactory.nebius.com/project/api-keys"},
	// Synthetic (dev.synthetic.new/docs/api/overview): open-weights models
	// hosted on Synthetic's own infrastructure, OpenAI-compatible chat
	// completions and /models at /openai/v1 and Anthropic-compatible
	// Messages at /anthropic. No Responses endpoint (/openai/v1/responses
	// returns 404). Keys work for subscriptions and usage-based billing
	// alike on the same endpoints; subscription windows are read at
	// /v2/quotas (planquota.go).
	{ID: "synthetic", Name: "Synthetic", Icon: "synthetic", Kind: KindRelay, Catalog: "synthetic",
		Chat: "https://api.synthetic.new/openai/v1", Anthropic: "https://api.synthetic.new/anthropic",
		Website: "https://dev.synthetic.new/docs/api/overview", KeysURL: "https://synthetic.new/settings/api"},
	// ai& (jwu323 on X; docs.aiand.com): open models of every maker, as
	// vendor/model ids, on OpenAI's chat completions at api.aiand.com/v1
	// and Anthropic's Messages at api.aiand.com (/v1/messages, translated
	// to chat for the same models), the key as Bearer on both; the list
	// at /v1/models, with each model's window and prices. Its
	// /v1/responses keeps nothing (previous_response_id and item_reference
	// are refused) and routes no video or audio, so Responses is left
	// unset and a Responses client is translated to chat. Keys are made
	// in the console's API Keys, per organization.
	{ID: "aiand", Name: "ai&", Icon: "aiand", Kind: KindRelay, Catalog: "aiand",
		Chat: "https://api.aiand.com/v1", Anthropic: "https://api.aiand.com",
		Website: "https://docs.aiand.com", KeysURL: "https://console.aiand.com"},
	{ID: "opencode-go", Name: "OpenCode Go", Icon: "opencode", Kind: KindRelay, Catalog: "opencode-go",
		Chat: OpenCodeGoChat, Responses: OpenCodeGoChat, Anthropic: OpenCodeGoAnthropic,
		// Go's decision models (Jev 1.14, Gemini Decision 1 and GPT-6 Luna
		// Decision) are served on System One under the same key, while its
		// model list marks them "type": "decision"
		Decide:  "https://opencode.ai/inference/go/systemone/v1",
		Note:    "open coding models, $10/month, and Zen's free ones until you add OpenCode Zen",
		Website: "https://opencode.ai/docs/go", KeysURL: "https://opencode.ai/auth"},
	// Cline's plan for open models, at the Cline API with a Cline key: the
	// API lists only its paid models, not the plan's; the plan's and
	// Cline's free models come from the feed Cline's own clients list
	// them from (cline.go)
	{ID: "clinepass", Name: "ClinePass", Icon: "cline", Kind: KindRelay,
		Chat:    "https://api.cline.bot/api/v1",
		Note:    "open coding models, $9.99/month",
		Website: "https://docs.cline.bot/getting-started/clinepass", KeysURL: "https://app.cline.bot",
		Only: "cline-pass/",
		Models: []string{"cline-pass/glm-5.3", "cline-pass/glm-5.3-flash", "cline-pass/kimi-k3", "cline-pass/deepseek-v4-pro",
			"cline-pass/deepseek-v4.1-flash", "cline-pass/mimo-v2.5", "cline-pass/mimo-v2.5-pro", "cline-pass/minimax-m3",
			"cline-pass/muse-spark-1.3-contributor", "cline-pass/qwen3.8-max", "cline-pass/qwen3.7-max", "cline-pass/qwen3.7-plus"}},
	{ID: "opencode-zen", Name: "OpenCode Zen", Icon: "opencode", Kind: KindRelay, Catalog: "opencode", NoKey: true,
		KeyHint: "optional: free models need no key",
		Chat:    "https://opencode.ai/zen/v1", Responses: "https://opencode.ai/zen/v1", Anthropic: "https://opencode.ai/zen",
		// TypeSafe's Jev (jev-1.13, jev-1.13-free) is no chat model there:
		// Zen serves it on System One at /zen/v1/systemone alone, as its
		// docs' model table says (packages/web/src/content/docs/zen.mdx),
		// so it routes groups like TypeSafe's own (#609's mixed provider)
		Decide: "https://opencode.ai/zen/v1",
		// its free models (-free, big-pickle) are served to OpenCode
		// alone, which magpie asks them as (OpenCodeFree)
		Website: "https://opencode.ai/docs/zen", KeysURL: "https://opencode.ai/auth"},
	// Kilo Code's gateway, at the OpenRouter-style API its own clients use
	// (kilo.go): its free models (isFree, ":free") are served with no key,
	// as Kilo serves them signed out; a Kilo key reaches the rest
	{ID: "kilo", Name: "Kilo Gateway", Icon: "kilo", Kind: KindRelay, NoKey: true,
		Chat:    "https://api.kilo.ai/api/openrouter",
		Note:    "free models with no key",
		KeyHint: "optional: free models need no key",
		Website: "https://kilo.ai/docs/gateway", KeysURL: "https://app.kilo.ai"},
	// Command Code's Provider API: its Claude models on /messages alone, the
	// rest on chat and Responses, as its model list says (#93)
	{ID: "commandcode", Name: "Command Code", Icon: "commandcode", Kind: KindRelay,
		Chat: "https://api.commandcode.ai/provider/v1", Responses: "https://api.commandcode.ai/provider/v1", Anthropic: "https://api.commandcode.ai/provider",
		Website: "https://commandcode.ai/docs/provider", KeysURL: "https://commandcode.ai/settings/keys"},
	{ID: "together", Name: "Together AI", Icon: "together-color", Kind: KindRelay, Catalog: "togetherai",
		Chat:    "https://api.together.xyz/v1",
		Website: "https://api.together.ai", KeysURL: "https://api.together.ai/settings/api-keys"},
	{ID: "fireworks", Name: "Fireworks", Icon: "fireworks-color", Kind: KindRelay, Catalog: "fireworks-ai",
		Chat:    "https://api.fireworks.ai/inference/v1",
		Website: "https://fireworks.ai", KeysURL: "https://app.fireworks.ai/settings/users/api-keys"},
	// Fireworks Nexus (CNSA0422 on X): an account and plan of its own at
	// nexus.fireworks.ai, with keys made there, on the platform's
	// /inference endpoints, which speak chat completions, Responses and
	// messages alike (docs.fireworks.ai/nexus/apis-and-sdks). Pro and Team
	// take only `auto`, Nexus Auto, and refuse an open model named directly
	// with a 403 (nexus/open-models) unless the plan lets one be chosen, so
	// nexusModels lists what the key may use. Nexus Auto reaches Claude and
	// GPT with the user's own keys in the two headers, or with Provider Keys
	// set up on the account. `auto` holds 1,048,575 tokens, replies with
	// up to 131,072 and takes images, as the Nexus CLI writes it into
	// OpenCode, VS Code and DeepSeek Harness (docs.fireworks.ai/nexus/
	// harnesses/opencode, vscode, deepseek). models.dev gives no window
	// for a model named auto (catalog.routerIDs: other vendors' routers),
	// so agents fell back on their own defaults, Kimi Code's 128K
	// (CNSA0422 on X).
	{ID: "fireworks-nexus", Name: "Fireworks Nexus", Short: "Nexus", Icon: "fireworks-color", Kind: KindRelay,
		Chat: "https://api.fireworks.ai/inference/v1", Responses: "https://api.fireworks.ai/inference/v1", Anthropic: "https://api.fireworks.ai/inference",
		Note:    "Nexus Auto · Pro, Team, Enterprise",
		Website: "https://docs.fireworks.ai/nexus", KeysURL: "https://nexus.fireworks.ai/settings/api-keys",
		Models:      []string{"auto"},
		Facts:       map[string]PlanFact{"auto": {Context: 1_048_575, Output: 131_072, Images: true}},
		HeaderHints: []string{"x-anthropic-api-key", "x-openai-api-key"}},
	{ID: "siliconflow", Name: "SiliconFlow", Icon: "siliconcloud-color", Kind: KindRelay, Catalog: "siliconflow",
		Chat:    "https://api.siliconflow.cn/v1",
		Website: "https://cloud.siliconflow.cn", KeysURL: "https://cloud.siliconflow.cn/account/ak",
		// the international site is another account, keys and balance (in $)
		KeyPlans: true, Regions: []Region{
			{ID: "cn", Name: "China", Chat: "https://api.siliconflow.cn/v1"},
			{ID: "intl", Name: "Global", Chat: "https://api.siliconflow.com/v1",
				Website: "https://cloud.siliconflow.com", KeysURL: "https://cloud.siliconflow.com/account/ak"},
		}},
	// NVIDIA's hosted NIM endpoints (#197): chat completions only; its
	// /v1/responses answers for a few models alone, 404 for the rest
	{ID: "nvidia", Name: "NVIDIA NIM", Icon: "nvidia-color", Kind: KindRelay, Catalog: "nvidia",
		Chat:    "https://integrate.api.nvidia.com/v1",
		Website: "https://build.nvidia.com", KeysURL: "https://build.nvidia.com/settings/api-keys"},
	// 魔搭's API-Inference (#197), a ModelScope access token as the key; not
	// DashScope, the Qwen presets' API. Its international site, ModelScope
	// Global (modelscope.ai), is another account with tokens, models and
	// Magicubes of its own at api-inference.modelscope.ai (devjia on
	// Discord); the id stays, so a provider saved before is China's
	{ID: "modelscope", Name: "ModelScope", Icon: "modelscope-color", Kind: KindRelay, Catalog: "modelscope",
		Chat: "https://api-inference.modelscope.cn/v1", Responses: "https://api-inference.modelscope.cn/v1",
		Note:    "魔搭 · API-Inference",
		Website: "https://modelscope.cn/docs/model-service/API-Inference/intro", KeysURL: "https://modelscope.cn/my/myaccesstoken",
		KeyPlans: true, Regions: []Region{
			{ID: "cn", Name: "China", Chat: "https://api-inference.modelscope.cn/v1", Responses: "https://api-inference.modelscope.cn/v1"},
			{ID: "intl", Name: "Global", Chat: "https://api-inference.modelscope.ai/v1", Responses: "https://api-inference.modelscope.ai/v1",
				Website: "https://modelscope.ai/docs/model-service/API-Inference/intro", KeysURL: "https://modelscope.ai/my/myaccesstoken"},
		}},
	{ID: "aihubmix", Name: "AiHubMix", Icon: "aihubmix-color", Kind: KindRelay,
		Chat: "https://aihubmix.com/v1", Anthropic: "https://aihubmix.com",
		Website: "https://aihubmix.com", KeysURL: "https://console.aihubmix.com/token"},
	// one key for every vendor's models: Chat on its converter, which
	// takes any of them; GPT on its own Responses API and Claude on its
	// own Messages API, each of which serves its family alone (the
	// model list's type_target says which is which)
	{ID: "pipellm", Name: "PipeLLM", Icon: "pipellm-color", Kind: KindRelay,
		Chat: "https://api.pipellm.ai/openai/v1", Responses: "https://api.pipellm.ai/v1", Anthropic: "https://api.pipellm.ai",
		Website: "https://www.pipellm.ai", KeysURL: "https://console.pipellm.ai"},
	{ID: "302ai", Name: "302.AI", Icon: "ai302-color", Kind: KindRelay,
		Chat: "https://api.302.ai/v1", Anthropic: "https://api.302.ai",
		Website: "https://302.ai", KeysURL: "https://302.ai/api-keys/list"},
	{ID: "cherryin", Name: "CherryIN", Icon: "cherryin-color", Kind: KindRelay,
		Chat: "https://open.cherryin.ai/v1", Responses: "https://open.cherryin.ai/v1", Anthropic: "https://open.cherryin.ai",
		Website: "https://open.cherryin.ai", KeysURL: "https://open.cherryin.ai/console/token"},
	{ID: "yylx", Name: "鱼鱼连线", Icon: "yylx", Kind: KindRelay,
		Chat: "https://app.yylx.io/v1", Anthropic: "https://app.yylx.io",
		Website: "https://yylx.io", KeysURL: "https://app.yylx.io/keys",
		Regions: []Region{
			{ID: "auto", Name: "Auto", Chat: "https://app.yylx.io/v1", Anthropic: "https://app.yylx.io"},
			{ID: "global", Name: "Global", Chat: "https://global.yylx.io/v1", Anthropic: "https://global.yylx.io"},
			{ID: "cn", Name: "China Mainland", Chat: "https://cn.yylx.io/v1", Anthropic: "https://cn.yylx.io"},
		}},
	// a sub2api relay (MindfulReturn on X, 11-14): one root for every
	// protocol, as its docs/api page gives it, Chat and Responses at /v1
	// and Messages at the root; a key serves its group's models alone,
	// which /v1/models lists, and its balance is sub2api's /v1/usage
	// (balance_probe.go). Its site carries the invite AIGoCode sponsors
	// magpie with, as Kimi's do.
	{ID: "aigocode", Name: "AIGoCode", Icon: "aigocode", Kind: KindRelay,
		Chat: "https://api.aigocode.dev/v1", Responses: "https://api.aigocode.dev/v1", Anthropic: "https://api.aigocode.dev",
		Website: "https://www.aigocode.net/invite/MAGPIE?utm_source=magpie&utm_medium=app", KeysURL: "https://www.aigocode.net/dashboard/keys"},
	// a new-api relay, also called PackyCode (the owner's ask, 12-22): one
	// root for every protocol, docs.packyapi.ai's Global Endpoint, Chat
	// and Responses at /v1 (its Codex page sets wire_api responses) and
	// Messages at the root (its Claude Code page). The API host answers no
	// balance query; www.packyapi.ai, its console, does (relayPanels).
	// Keys are made under 令牌管理, each for one group.
	{ID: "packyapi", Name: "PackyAPI", Icon: "packyapi", Kind: KindRelay,
		Chat: "https://cf.api.fan/v1", Responses: "https://cf.api.fan/v1", Anthropic: "https://cf.api.fan",
		Website: "https://www.packyapi.net/register?aff=VU4a", KeysURL: "https://www.packyapi.ai/console/token"},

	// Jev answers no conversation: it decides which of a routing group's
	// models takes a turn, and how hard it thinks
	{ID: "typesafe", Name: "TypeSafe Jev", Icon: "typesafe", Kind: KindVendor,
		Decide:  "https://api.typesafe.ai/v1",
		Note:    "routes groups · picks model and effort",
		Website: "https://typesafe.ai", KeysURL: "https://console.typesafe.ai/keys"},
	// Jev as the gateways serve it, to a key made there
	{ID: "vercel-jev", Name: "Jev · Vercel AI Gateway", Icon: "vercel", Kind: KindRelay,
		Decide:  "https://ai-gateway.vercel.sh/typesafe",
		Note:    "routes groups · picks model and effort",
		Website: "https://vercel.com/ai-gateway/models/jev", KeysURL: "https://vercel.com/d?to=%2F%5Bteam%5D%2F%7E%2Fai-gateway%2Fapi-keys"},
	// Workers AI: the open models Cloudflare runs, chatted with at its
	// OpenAI-compatible address, and Jev and its own decision models, Clef
	// and Clef Flash, on the same key. Its list and the account in its
	// address are in cloudflare_ai.go
	{ID: CloudflarePreset, Name: "Cloudflare Workers AI", Icon: "cloudflare-color", Kind: KindRelay, Catalog: cloudflareCatalog,
		Chat:    cloudflareChat("https://api.cloudflare.com/client/v4"),
		Decide:  "https://api.cloudflare.com/client/v4",
		Website: "https://developers.cloudflare.com/workers-ai/", KeysURL: "https://dash.cloudflare.com/profile/api-tokens"},
	// Alibaba Cloud Bailian's decision model (#647), on Jev's System One
	// API: at the host of the key's workspace (Beijing or Singapore), or
	// the Token Plan's for its sk-sp- keys
	{ID: "bailian-decision", Name: "Bailian Decision Model", Short: "Bailian Decision", Icon: "bailian-color", Kind: KindVendor,
		Decide:      bailianWorkspace("cn-beijing"),
		Note:        "routes groups · picks model and effort",
		RegionLabel: "Plan", Regions: []Region{
			{ID: "cn-beijing", Name: "Workspace · Beijing", Decide: bailianWorkspace("cn-beijing")},
			{ID: "ap-southeast-1", Name: "Workspace · Singapore", Decide: bailianWorkspace("ap-southeast-1"),
				KeysURL: "https://modelstudio.console.alibabacloud.com/?tab=playground#/api-key"},
			// the rest of the decision model's regions, as its API doc
			// lists them (help.aliyun.com/zh/model-studio/decision-model-api):
			// 美国（弗吉尼亚）, 德国（法兰克福）, 日本（东京）, 中国香港
			{ID: "us-east-1", Name: "Workspace · Virginia", Decide: bailianWorkspace("us-east-1"),
				KeysURL: "https://modelstudio.console.alibabacloud.com/?tab=playground#/api-key"},
			{ID: "eu-central-1", Name: "Workspace · Frankfurt", Decide: bailianWorkspace("eu-central-1"),
				KeysURL: "https://modelstudio.console.alibabacloud.com/?tab=playground#/api-key"},
			{ID: "ap-northeast-1", Name: "Workspace · Tokyo", Decide: bailianWorkspace("ap-northeast-1"),
				KeysURL: "https://modelstudio.console.alibabacloud.com/?tab=playground#/api-key"},
			{ID: "cn-hongkong", Name: "Workspace · Hong Kong", Decide: bailianWorkspace("cn-hongkong")},
			{ID: "token-plan", Name: "Token Plan · Beijing", Decide: "https://token-plan.cn-beijing.maas.aliyuncs.com/compatible-mode/v1",
				KeysURL: "https://bailian.console.aliyun.com/cn-beijing/subscription/token-plan/personal"},
		},
		Website: "https://help.aliyun.com/zh/model-studio/decision-model-api", KeysURL: "https://bailian.console.aliyun.com/?tab=model#/api-key"},
	// the same decision model on the Qwen AI platform's pay as you go
	// (#1506), at maas.qianwenaiapi.com with a key of that platform's
	{ID: "qwen-decision", Name: "Qwen Decision Model", Short: "Qwen Decision", Icon: "qwen-color", Kind: KindVendor,
		Decide:  "https://maas.qianwenaiapi.com/compatible-mode/v1",
		Note:    "routes groups · picks model and effort",
		Website: "https://www.qianwenai.com/models/decision-model", KeysURL: "https://platform.qianwenai.com/home/api-keys"},
	// Volcengine Ark's System One API, in beta (axelburks on Discord): its
	// pay-as-you-go /api/v1/systemone, behind the ark-beta-systemone-api
	// header, answers with doubao-seed-2-1-lite-260915 (ArkDecision) on an
	// Ark API key. The Coding and Agent Plans' paths don't serve it.
	{ID: "volcengine-decision", Name: "Volcengine Ark Decision", Short: "Ark Decision", Icon: "volcengine-color", Kind: KindVendor,
		Decide:  "https://ark.cn-beijing.volces.com/api/v1",
		Note:    "routes groups · picks model and effort",
		Website: "https://www.volcengine.com/product/ark", KeysURL: "https://ark.volcengine.com/region:cn-beijing/apikey"},
	// Perplexity's deciders (leon38998 on Discord, #4157): Perplexity
	// Decider v1.3 and its Flash, at POST /v1/decisions with System One's
	// body, on a Perplexity API key (ViaPerplexity)
	{ID: "perplexity-decision", Name: "Perplexity Decider", Short: "Perplexity Decider", Icon: "perplexity-color", Kind: KindVendor,
		Decide:  "https://api.perplexity.ai/v1",
		Note:    "routes groups · picks model and effort",
		Website: "https://docs.perplexity.ai/docs/decisions/decisions", KeysURL: "https://console.perplexity.ai"},
	// its decision models (Nimble, Clef, Tev …), served at /v1/systemone
	// since 0.35.0, are the ones its /api/tags gives the "decision"
	// capability (ollama_decide.go)
	{ID: "ollama", Name: "Ollama", Icon: "ollama", Kind: KindLocal, NoKey: true,
		Chat: "http://localhost:11434/v1", Anthropic: "http://localhost:11434",
		Decide: "http://localhost:11434/v1",
		Note:   "your local models", Website: "https://ollama.com"},
	{ID: "lmstudio", Name: "LM Studio", Icon: "lmstudio", Kind: KindLocal, NoKey: true,
		Chat: "http://localhost:1234/v1",
		Note: "local server, port 1234 by default", Website: "https://lmstudio.ai"},
	// its decision models (Clef, OpenJev), served at /v1/systemone since
	// 0.7.1, are the ones its /v1/models/status says are (omlx_decide.go)
	{ID: OMLXPreset, Name: "oMLX", Icon: "omlx", Kind: KindLocal, NoKey: true,
		Chat: "http://localhost:8000/v1", Responses: "http://localhost:8000/v1", Anthropic: "http://localhost:8000",
		Decide: "http://localhost:8000/v1",
		Note:   "local server, port 8000 by default", Website: "https://omlx.ai"},
	// GPUStack (github.com/gpustack/gpustack), a self-hosted model server:
	// its OpenAI-compatible API is at <server>/v1 (/v1-openai is the legacy
	// path), a Bearer API key from its UI, and GET /v1/models lists the
	// ready models the key may use. The server is the user's own: port 80 by
	// default, on this machine or another.
	{ID: GPUStackPreset, Name: "GPUStack", Icon: "gpustack", Kind: KindLocal,
		Chat: "http://localhost/v1",
		Note: "your own server and API key", Website: "https://github.com/gpustack/gpustack"},
	// its decision models (Clef, Clef-Flash, Kev, Laya, D1), served at
	// /v1/systemone, are marked by capabilities in /v1/models (mlxserve_decide.go)
	{ID: MLXServePreset, Name: "MLX-Serve", Icon: "mlx-serve", Kind: KindLocal, NoKey: true,
		Chat: "http://localhost:11234/v1", Responses: "http://localhost:11234/v1", Anthropic: "http://localhost:11234",
		Decide: "http://localhost:11234/v1",
		Note:   "local server, port 11234 by default", Website: "https://github.com/ddalcu/mlx-serve"},
	// llama.cpp's llama-server (github.com/ggml-org/llama.cpp,
	// tools/server): Chat at /v1, Anthropic Messages at /v1/messages (the
	// root here), no key unless started with --api-key. Port 9931 since
	// v0.7.0 (ggml-org/llama.cpp#30159); its Docker image and older builds
	// listen on 8080, an address the user gives. Its /v1/responses is left
	// out: it drops every tool that isn't a function (Codex's custom
	// apply_patch and exec) with only a log line, so Codex goes through
	// magpie's Chat translation, which offers them as functions. Its
	// decision models, served at /v1/systemone, are marked by
	// architecture.output_modalities in /v1/models (llamacpp_decide.go).
	{ID: LlamaCppPreset, Name: "llama.cpp", Icon: "llamacpp", Kind: KindLocal, NoKey: true,
		Chat: "http://localhost:9931/v1", Anthropic: "http://localhost:9931",
		Decide: "http://localhost:9931/v1",
		Note:   "local server, port 9931 by default", Website: "https://github.com/ggml-org/llama.cpp"},
	// Strata (github.com/Niko1221/Strata, MIT): one local server that
	// speaks Chat at /v1/chat/completions, Responses at /v1/responses
	// (built for Codex, custom and namespace tools kept: serve/responses.py)
	// and Anthropic Messages at /v1/messages (serve/server.py's header and
	// its "dialects"), so the Anthropic base is the root. `strata launch`
	// listens on 127.0.0.1:8080 (strata_cli/launch/settings.py DEFAULT_PORT;
	// the bare serve.server's own default is 8095, an address the user
	// gives) and asks no key unless one is set for access beyond this
	// computer (--api-key / STRATA_API_KEY). Its /v1/models rows say
	// owned_by "strata" and the window as context_length.
	{ID: StrataPreset, Name: "Strata", Icon: "strata", Kind: KindLocal, NoKey: true,
		Chat: "http://localhost:8080/v1", Responses: "http://localhost:8080/v1", Anthropic: "http://localhost:8080",
		Note: "local server, port 8080 by default", Website: "https://github.com/Niko1221/Strata"},
	// Magnitude (github.com/magnitudedev/magnitude, Apache-2.0), a local
	// engine that tunes itself to the machine: the desktop app or
	// `magnitude serve` listens on port 10100 (docs/api/overview.mdx),
	// Chat at /inference/v1 and Anthropic Messages under
	// /inference/anthropic (/v1/messages and its count_tokens), no key on
	// this computer and the network key from another
	// (docs/api/network-access.mdx). Its /inference/v1/responses is left
	// out: a tool that isn't a function (Codex's custom apply_patch) is
	// kept for the reply's shape only and never offered to the model
	// (inference/engine/serving/src/responses.rs, ResponseTool::Other), so
	// Codex goes through magpie's Chat translation, as with llama.cpp.
	// /inference/v1/models gives each model's window as context_length
	// (inference/service/api/src/lib.rs, OpenAiModel).
	{ID: MagnitudePreset, Name: "Magnitude", Icon: "magnitude", Kind: KindLocal, NoKey: true,
		Chat: "http://localhost:10100/inference/v1", Anthropic: "http://localhost:10100/inference/anthropic",
		Note: "local server, port 10100 by default", Website: "https://github.com/magnitudedev/magnitude"},

	// another computer's magpie, shared on its network (remote_magpie.go):
	// its providers, routing groups and usage stay there, each request
	// goes on in the API the agent spoke
	{ID: RemoteMagpiePreset, Name: "Remote magpie", Icon: "magpie", Kind: KindRemote,
		Note:           "another computer's magpie, shared on its network",
		Endpoint:       "http://192.168.1.20:3425",
		EndpointHint:   "The address and API key the other computer's magpie shows in Settings › Network and sharing, under Share on local network. Its models and routing groups are listed here; each request goes on in the API the agent spoke.",
		EndpointNeeded: "The other magpie's address is needed"},
}

func bedrockChat(region string) string {
	return "https://bedrock-runtime." + region + ".amazonaws.com/openai/v1"
}

// bedrockAnthropic is the base the gateway's /v1/messages goes on:
// …/anthropic/v1/messages is where the runtime serves Anthropic's API.
func bedrockAnthropic(region string) string {
	return "https://bedrock-runtime." + region + ".amazonaws.com/anthropic"
}

// qwenCloudRegions are Qwen Cloud's pay-as-you-go regions, each at its own
// host and named by its id, as Alibaba's docs name them.
func qwenCloudRegions(ids ...string) []Region {
	out := make([]Region, len(ids))
	for i, id := range ids {
		out[i] = Region{ID: id, Name: id, Chat: qwenCloudChat(id), Anthropic: qwenCloudAnthropic(id)}
	}
	return out
}

func qwenCloudChat(region string) string {
	return "https://" + region + ".maas.qwencloudapi.com/compatible-mode/v1"
}

func qwenCloudAnthropic(region string) string {
	return "https://" + region + ".maas.qwencloudapi.com/apps/anthropic"
}

// bedrockRegions are the regions picked between, named by their codes, the
// ones the AWS console and a key's region are given in.
func bedrockRegions(ids ...string) []Region {
	out := make([]Region, len(ids))
	for i, id := range ids {
		out[i] = Region{ID: id, Name: id, Chat: bedrockChat(id), Responses: bedrockChat(id), Anthropic: bedrockAnthropic(id)}
	}
	return out
}

// mantleOpenAIBase is Mantle's base for chat completions and Responses
// in region: /v1, where most of its models are served.
func mantleOpenAIBase(region string) string {
	return "https://bedrock-mantle." + region + ".api.aws/v1"
}

// mantleAnthropic is Mantle's base the gateway's /v1/messages goes on.
func mantleAnthropic(region string) string {
	return "https://bedrock-mantle." + region + ".api.aws/anthropic"
}

// mantleRegions are Mantle's regions, named by their codes as
// bedrockRegions' are.
func mantleRegions(ids ...string) []Region {
	out := make([]Region, len(ids))
	for i, id := range ids {
		out[i] = Region{ID: id, Name: id, Chat: mantleOpenAIBase(id), Responses: mantleOpenAIBase(id), Anthropic: mantleAnthropic(id)}
	}
	return out
}

// Presets lists every preset, sponsored ones first within their kind.
func Presets() []PresetDef {
	out := make([]PresetDef, 0, len(presets))
	for _, p := range presets {
		if p.Sponsored {
			out = append(out, p)
		}
	}
	for _, p := range presets {
		if !p.Sponsored {
			out = append(out, p)
		}
	}
	return out
}

// presetAliases are ids presets carried before, each the preset since and
// the region it is (none: the preset's default): qianfan's first day's
// (qianfan-token-plan, v0.1.394), and Tencent Cloud's three presets, its
// Token Plan and TokenHub's China and global pay as you go, made one.
var presetAliases = map[string]struct{ preset, region string }{
	"qianfan-token-plan":  {"baidu-qianfan", ""},
	"tencent-token-plan":  {"tencent-cloud", "plan"},
	"tencent-tokenhub-cn": {"tencent-cloud", "cn"},
	"tencent-tokenhub":    {"tencent-cloud", "intl"},
}

// movedEndpoints are base URLs a preset gave before its vendor moved
// them, each the one it is at now: Tencent Cloud's Token Plan 个人版 left
// api.lkeap.cloud.tencent.com for TokenHub's host (ysm119 on Discord,
// 11-02; product/1823/130060), where its 企业版 already was, and it serves
// Responses there too.
var movedEndpoints = map[string]struct{ chat, responses, anthropic string }{
	"https://api.lkeap.cloud.tencent.com/plan/v3":        {chat: "https://tokenhub.tencentmaas.com/plan/v3", responses: "https://tokenhub.tencentmaas.com/plan/v3"},
	"https://api.lkeap.cloud.tencent.com/plan/anthropic": {anthropic: "https://tokenhub.tencentmaas.com/plan/anthropic"},
}

// regionAliases are region ids a preset's keys may name from before its
// regions were made one: Tencent Cloud's 企业版 in China is its plan.
var regionAliases = map[string]map[string]string{
	"tencent-cloud": {"enterprise": "plan"},
}

// RegionID is the region a preset's region id names now: an id from
// before regions were made one (a key's plan, an import link, region= on
// the command line) is the region it became.
func RegionID(preset, id string) string {
	if a, ok := regionAliases[preset][strings.ToLower(id)]; ok {
		return a
	}
	return id
}

// moveEndpoints puts a preset's provider saved at endpoints its vendor
// has since moved (movedEndpoints) at where they are now, with the APIs
// served beside them there that it has none of. Only an endpoint the
// preset gave is moved: one a provider of no preset was given (the
// user's own, a relay's) is left as it is, and so is the rest of the
// provider. A key's plan named by an old region id is its region since.
func (p *Provider) moveEndpoints() {
	if p.Preset == "" || builtinPreset(p.Preset) == nil {
		return
	}
	var to struct{ chat, responses, anthropic string }
	for _, u := range []*string{&p.Chat, &p.Responses, &p.Anthropic} {
		m, ok := movedEndpoints[strings.ToLower(*u)]
		if !ok {
			continue
		}
		*u = cmp.Or(m.chat, m.responses, m.anthropic)
		to.chat, to.responses, to.anthropic = cmp.Or(to.chat, m.chat), cmp.Or(to.responses, m.responses), cmp.Or(to.anthropic, m.anthropic)
	}
	for _, f := range []struct {
		have *string
		to   string
	}{{&p.Chat, to.chat}, {&p.Responses, to.responses}, {&p.Anthropic, to.anthropic}} {
		if *f.have == "" && f.to != "" {
			*f.have = f.to
		}
	}
	if as := regionAliases[p.Preset]; as != nil {
		if r, ok := as[p.KeyPlan]; ok {
			p.KeyPlan = r
		}
		for i := range p.Keys {
			if r, ok := as[p.Keys[i].Plan]; ok {
				p.Keys[i].Plan = r
			}
		}
	}
}

// Preset finds a preset by id, or by an id it carried before
// (presetAliases), or a partner listed now or before (partners.go).
func Preset(id string) *PresetDef {
	if pr := builtinPreset(id); pr != nil {
		return pr
	}
	return partnerPreset(id)
}

// PresetSearches is whether p, a key+URL provider, searches the web by
// itself because its preset says so (PresetDef.Searches), at an address
// of that preset's: one moved to another host by hand is the user's to
// say. A partner's word holds while it is listed and after, as the
// provider's other settings from it do (partnerPreset).
func PresetSearches(p Provider) bool {
	if p.Account != nil || p.IsPlugin() || p.Preset == "" {
		return false
	}
	pr := Preset(p.Preset)
	if pr == nil || !pr.Searches {
		return false
	}
	hosts := []string{HostOf(pr.Anthropic), HostOf(pr.Responses)}
	for _, r := range pr.Regions {
		hosts = append(hosts, HostOf(r.Anthropic), HostOf(r.Responses))
	}
	for _, u := range []string{p.Anthropic, p.Responses} {
		if h := HostOf(u); h != "" && slices.Contains(hosts, h) {
			return true
		}
	}
	return false
}

// builtinPreset is the preset of that id built into magpie, partners'
// aside.
func builtinPreset(id string) *PresetDef {
	if a, ok := presetAliases[id]; ok {
		id = a.preset
	}
	for i := range presets {
		if presets[i].ID == id {
			return &presets[i]
		}
	}
	return nil
}

// FromPreset builds a provider from a preset; the caller adds the key. An
// id the preset carried before builds it at the region that id was.
func FromPreset(id string) (Provider, error) {
	pr := Preset(id)
	if pr == nil {
		return Provider{}, errorf("no preset %q — magpie presets lists them", id)
	}
	p := Provider{
		ID: pr.ID, Name: pr.Name, Icon: pr.Icon, Preset: pr.ID,
		Chat: pr.Chat, Responses: pr.Responses, Anthropic: pr.Anthropic, Decide: pr.Decide,
		Catalog: pr.Catalog, Website: pr.Website, KeysURL: pr.KeysURL,
	}
	if a, ok := presetAliases[id]; ok && a.region != "" {
		for _, r := range pr.Regions {
			if r.ID == a.region {
				p.atRegionOf(pr, r)
			}
		}
	}
	return p, nil
}

// atRegionOf puts the provider at a region of its preset pr: its
// endpoints, and its key page, docs and catalog where it has its own.
func (p *Provider) atRegionOf(pr *PresetDef, r Region) {
	p.Chat, p.Responses, p.Anthropic, p.Decide = r.Chat, r.Responses, r.Anthropic, cmp.Or(r.Decide, pr.Decide)
	p.KeysURL = cmp.Or(r.KeysURL, p.KeysURL)
	p.Website = cmp.Or(r.Website, p.Website)
	p.Catalog = cmp.Or(r.Catalog, pr.Catalog)
}

// IconForCatalog names the logo of the vendor behind a models.dev
// provider id, or "" when no preset covers it. A preset names several
// catalogs ("stepfun-ai-step-plan, stepfun-ai"), so an id is also found in
// that list; a preset whose catalog is exactly the id comes first, so
// Azure's "azure, openai" never gives OpenAI's models Azure's logo.
func IconForCatalog(catalogID string) string {
	if catalogID == "" {
		return ""
	}
	for _, p := range presets {
		if p.Catalog == catalogID || slices.ContainsFunc(p.Regions, func(r Region) bool { return r.Catalog == catalogID }) {
			return p.Icon
		}
	}
	for _, p := range presets {
		if slices.Contains((&Provider{Catalog: p.Catalog}).Catalogs(), catalogID) ||
			slices.ContainsFunc(p.Regions, func(r Region) bool { return slices.Contains((&Provider{Catalog: r.Catalog}).Catalogs(), catalogID) }) {
			return p.Icon
		}
	}
	return ""
}
