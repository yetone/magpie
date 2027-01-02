package gui

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/agentenv"
	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/internal/settings"
)

func TestSettingsSaveKeepsCorruptFile(t *testing.T) {
	for _, tc := range []struct{ path, body string }{
		{"/api/settings", `{"theme":"light"}`},
		{"/api/settings/quota-left", `{"on":true}`},
		{"/api/settings/panel-art", `{"hidden":true}`},
		{"/api/settings/savings", `{"on":false}`},
		{"/api/settings/claude-code-download", `{"on":false}`},
		{"/api/plugin-pages/fold", `{"folded":true}`},
		{"/api/nav/fold", `{"group":"models","folded":true}`},
		{"/api/providers/groups", `{"groups":[{"id":"g1","name":"Relays","members":["relay"]}]}`},
		{"/api/providers/groups/fold", `{"id":"g1","folded":true}`},
		{"/api/settings/gateway-key-usage", `{"hidden":true}`},
	} {
		t.Run(tc.path, func(t *testing.T) {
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
			if err := os.MkdirAll(settings.Dir(), 0o755); err != nil {
				t.Fatal(err)
			}
			const token = "SYNTHETIC_PRIVATE_TOKEN"
			original := []byte(`{"theme":"dark","githubToken":"` + token + `"`)
			if err := os.WriteFile(settings.Path(), original, 0o600); err != nil {
				t.Fatal(err)
			}
			rec := httptest.NewRecorder()
			Handler(nil, nil).ServeHTTP(rec, httptest.NewRequest("POST", tc.path, strings.NewReader(tc.body)))
			if rec.Code != http.StatusBadRequest {
				t.Errorf("save returned %d, want a settings error", rec.Code)
			}
			if strings.Contains(rec.Body.String(), token) {
				t.Error("the error response exposed the settings contents")
			}
			if after, err := os.ReadFile(settings.Path()); err != nil || !bytes.Equal(after, original) {
				t.Errorf("the request overwrote the corrupt settings: %v", err)
			}
		})
	}
}

// What the models' page keeps in settings — names, levels, whether a model
// takes images — outlives a save of the Settings page, which never sends it.
func TestSettingsSaveKeepsModelChoices(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	if err := settings.Save(settings.Settings{
		ModelNames:   map[string]string{"p/m": "Mine"},
		ModelEfforts: map[string][]string{"p/m": {"low"}},
		ModelImages:  map[string]bool{"p/m": true},
	}); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	Handler(nil, nil).ServeHTTP(rec, httptest.NewRequest("POST", "/api/settings", strings.NewReader(`{"theme":"dark","lang":"en"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	s := settings.Load()
	if s.Theme != "dark" || s.ModelNames["p/m"] != "Mine" || len(s.ModelEfforts["p/m"]) != 1 || !s.ModelImages["p/m"] {
		t.Fatalf("theme %q names %v efforts %v images %v", s.Theme, s.ModelNames, s.ModelEfforts, s.ModelImages)
	}
}

// Settings offers the languages settings.Save takes, in its order: one
// the window offers and the save refuses can't be picked.
func TestLocalesAreLangs(t *testing.T) {
	js, err := os.ReadFile("assets/app.js")
	if err != nil {
		t.Fatal(err)
	}
	_, list, _ := strings.Cut(string(js), "\nconst LOCALES = [")
	list, _, _ = strings.Cut(list, "];\n")
	var got []string
	for _, m := range regexp.MustCompile(`\["([\w-]+)", "[^"]+"\]`).FindAllStringSubmatch(list, -1) {
		got = append(got, m[1])
	}
	if !reflect.DeepEqual(got, settings.Langs) {
		t.Fatalf("app.js LOCALES: %v\nsettings.Langs: %v", got, settings.Langs)
	}
}

// Everything in settings the Settings page doesn't send — the models hidden
// from an agent one by one among it — outlives a save of that page: each
// field prefsKeep leaves out is set here, and must be as it was after a
// save of the theme alone. A field added to settings is either sent by the
// page or has to be set here, and kept by the handler.
func TestSettingsSaveKeepsWhatItDoesNotSend(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	js, err := os.ReadFile("assets/app.js")
	if err != nil {
		t.Fatal(err)
	}
	_, fn, _ := strings.Cut(string(js), "\nfunction prefsKeep(s) {")
	fn, _, _ = strings.Cut(fn, "\n}\n")
	sent := map[string]bool{}
	for _, m := range regexp.MustCompile(`(\w+):`).FindAllStringSubmatch(fn, -1) {
		sent[m[1]] = true
	}
	if !sent["theme"] || !sent["proxy"] {
		t.Fatalf("prefsKeep not read from app.js: %v", sent)
	}
	one, two := 1.0, 2.0
	was := settings.Settings{
		AgentOrder:              []string{"codex"},
		AgentsHidden:            []string{"goose"},
		AgentsShown:             []string{"pi"},
		AgentsHere:              []string{"codex"},
		Visible:                 map[string][]string{"claude": {"anthropic"}},
		HiddenModels:            map[string][]string{"claude": {"p/m"}, "codex": {"p/n", "group/g"}},
		DisabledModels:          []string{"*fable*", "p/m"},
		PickedModels:            map[string][]string{"opencode": {"p/m"}},
		OwnModelsHidden:         []string{"dsh"},
		OwnModelsShown:          []string{"codex"},
		PickerTiersHidden:       []string{"claude"},
		PicksJoin:               []string{"opencode"},
		OrderedModels:           map[string][]string{"codex": {"group/g", "p/n"}},
		FastPicks:               map[string][]string{"codex": {"p/n"}},
		UltraPicks:              map[string][]string{"codex": {"p/n"}},
		AgentEfforts:            map[string]string{"cursor-local": "high"},
		PluginCheckins:          map[string]bool{"fakeco": true},
		RelayCheckins:           map[string]bool{"relay": true},
		CheckinAtOf:             map[string]string{"relay:relay": "07:30"},
		PluginOptions:           map[string]map[string]bool{"fakeco": {"auto": true}},
		CheckinOff:              []string{"workbuddy|u1"},
		CheckinAllOff:           []string{"trae|u2"},
		CheckinAllOffBy:         []string{"plugin:fakeco"},
		ModelNames:              map[string]string{"p/m": "Mine"},
		ModelEfforts:            map[string][]string{"p/m": {"low"}},
		ModelReasonless:         map[string]bool{"p/n": true},
		ModelImages:             map[string]bool{"p/m": true},
		ModelOutputs:            map[string]int{"p/m": 131072},
		ModelCompacts:           map[string]int{"p/*": 500000},
		CompactAt:               400000,
		AgentCompacts:           map[string]settings.AgentCompact{"claude": {At: 600000}},
		AgentCompactPcts:        map[string]int{"claude": 65},
		AgentContexts:           map[string]map[string]int{"dsh": {"p/m": 400000}},
		ModelPrices:             map[string]settings.ModelPrice{"p/m": {Input: &one, Output: &two}},
		ModelWires:              map[string]string{"p/m": "vendor-c/m"},
		ModelAPIs:               map[string]string{"p/m": "anthropic"},
		ModelSameAs:             map[string]string{"p/m": "deepseek-v4.1-flash"},
		ModelIDs:                map[string]string{"p/flash": "deepseek-v4.1-flash-1017"},
		UsageAliases:            map[string]string{"deepseek-v4.1-flash": "deepseek-flash"},
		UsageCleared:            []settings.UsageClear{{Provider: "p", Model: "m", At: 1761600000000}},
		ModelKinds:              map[string]string{"p/m": "video"},
		ModelHeaders:            map[string]map[string]string{"p/m": {"X-Endpoint": "ep-1"}},
		ModelSystemPrompts:      map[string]string{"p/m": "Answer in Chinese."},
		ModelNotes:              map[string]string{"p/m": "For long refactors"},
		ModelTiers:              map[string]string{"p/m": "ultrafast"},
		ModelUpstreams:          map[string]string{"p/m": "deepinfra/fp4"},
		ModelProxies:            map[string]string{"p/m": "direct"},
		ModelEffortOverrides:    map[string][]string{"p/m": {"low", "high"}},
		ModelEffortDeciders:     map[string]string{"p/m": "ts/jev-latest"},
		ModelFastOffered:        map[string]bool{"p/m": true},
		RedactRules:             []redact.Rule{{Kind: "prefix", Prefix: "oc_sk_"}},
		RedactActions:           map[string]string{"API_KEY": "block", "EMAIL": "warn"},
		RedactAllow:             []string{"team@kelvarn.io"},
		LAN:                     true,
		LANKey:                  "sk-lan",
		LANKeyID:                "lan-key-id",
		Port:                    3591,
		CORSOrigins:             []string{"http://localhost:3000"},
		AllowIPs:                []string{"203.0.113.7"},
		FetchPrivate:            []string{"nas.lan"},
		GitHubToken:             "ghp_kept",
		HideRequestText:         true,
		ShowRequestText:         true,
		RequestArchive:          true,
		RequestArchiveMaxMB:     64,
		RequestArchiveMB:        2048,
		GatewayConversations:    true,
		QuotaLeft:               true,
		NoSavings:               true,
		UsageOrder:              []string{"kimi", "codex"},
		PluginPageOrder:         []string{"plugin-b", "plugin-a"},
		PluginPagesFolded:       true,
		NavFolded:               []string{"insights", "work"},
		ProviderGroups:          []settings.ProviderGroup{{ID: "g1", Name: "Relays", Members: []string{"relay"}, Folded: true}},
		ProviderUngroupedAt:     new(0),
		ProviderUngroupedFolded: true,
		PanelUsageHidden:        []string{"deepseek"},
		UsageAgentsHidden:       []string{"curl"},
		UsageCardsHidden:        []string{"stepfun|balance"},
		UsageWindowsHidden:      []string{"antigravity|Claude & GPT"},
		ClientAgents:            map[string]string{"hermes-codex-thread-bridge": "codex"},
		ClientLooks:             map[string]settings.ClientLook{"extension-bpoadfkc": {Name: "Translator"}},
		UsageBound:              map[string]string{"relay-quota": "relay"},
		PlainNames:              true,
		PlainOwnNames:           true,
		IDNames:                 true,
		ProviderFirst:           true,
		AgentSuffix:             map[string]string{"pi": "off"},
		AgentRedact:             map[string]string{"pi": "on"},
		RedactNewGroups:         true,
		BareModelIDs:            true,
		CodexAgentsV1:           true,
		CodexTitles:             "off",
		CodexDescriptions:       "fake/m1",
		CodexPredictions:        "off",
		CodexSuggestions:        "fake/m1",
		CodexSmallModel:         "fake/m1",
		CodexAutoReview:         "fake/m1",
		CodexImages:             "session",
		CodexSubagentModel:      "codex/gpt-6-astra",
		CodexServiceTier:        "priority",
		CodexClient:             "desktop",
		CodexDaybreak:           "on",
		CodexOpen:               "terminal",
		DesktopSubagentModel:    "fake/m2",
		AgySubagentModel:        "fake/m2",
		DesktopGateway:          "https://192.168.1.20:3425",
		DshCompactModel:         "fake/m1",
		CodexCompactModel:       "fake/m1",
		ChinaMirror:             true,
		NPMRegistry:             "https://npm.corp.example",
		CodexAutoReset:          []string{"me@example.com"},
		CodexAutoResetOnly:      map[string]string{"me@example.com": "expiring"},
		CodexResetLead:          180,
		CodexResetDaysLeast:     1,
		CodexResetDaysMost:      7,
		CodexResetWait:          24,
		CodexNoCredits:          []string{"me@example.com"},
		CodexCreditsLast:        []string{"two@example.com"},
		CodexCreditsFirst:       []string{"three@example.com"},
		PluginSpendsWallet:      []string{"opendesign:me@example.com"},
		CodexWarmAtOf:           map[string]string{"me@example.com": "09:00"},
		ClaudeWarmAtOf:          map[string]string{"me@example.com": "11:00"},
		CodexWarmQuiet:          "01:00-06:00",
		ClaudeWarmQuiet:         "23:00-07:00",
		TextSize:                125,
		UpdateSkip:              "0.1.500",
		UpdateMirror:            "https://mirror.example/",
		Window:                  []int{900, 700},
		WindowMaximised:         true,
		WindowAt:                []int{-1440, 120},
		FullContext:             true,
		DefaultWindow:           true, // Long conversations' Default window, settings/full-context
		DesktopLongest:          true,
		DesktopSessions:         true,
		DesktopIsolated:         true,
		GuideHidden:             true,
		PanelArtHidden:          true,
		UseFor:                  []string{"own", "route"},
		UseForChosen:            true,
		UseForShown:             []string{"usage"},
		UseForLeft:              []string{"masking"},
		UseForHintOff:           true,
		GatewayMode:             "off",
		QuotaReads:              "asked",
		SearchAll:               true,
		SearchFetch:             true,
		SearchCount:             9,
		PageReader:              "crawl-search:crawl",
		NoAccountDiscovery:      true,
		EmptyMemberLimit:        2, // written in settings.json by hand (#11019)
		AgentTelemetryOff:       true,
		RedactModel:             true,
		RedactModelName:         "astrlink-guard",
		RedactModelScore:        map[string]float64{"astrlink-guard": 0.9},
		RedactRouteTo:           "fake/m1",
	}
	was.RedactModelOff, was.RedactModelAuto = true, true
	was.DesktopSubagentEffort = "high"
	was.DesktopIsolatedClaude, was.DesktopIsolatedClaudeChosen = true, true
	was.ReplyModel = settings.ReplyMember // memberModel, its mirror, is kept with it
	was.CodexAsyncCompact, was.CodexAsyncCompactPercent = true, 70
	was.OrcaCodexAsTUI = true // Orca's Advanced › Send Codex requests as Codex TUI, set by its own row alone
	was.ClaudeRunsMost = 3
	was.RequestArchiveLocal, was.RequestArchiveLocalMB = true, 256
	was.ProxyCustom = "http://me:secret@proxy.example:8080"
	was.PluginProxyCustom = "http://me:secret@plugins.example:8080"
	was.UpdateProxyCustom = "http://me:secret@updates.example:8080"
	was.SyncProxyCustom = "http://me:secret@sync.example:8080"
	was.SyncProxy = "direct" // Sync and backup's own row sends it alone
	was.PanelShortcut = "Ctrl+Alt+K"
	was.Proxies = []settings.NamedProxy{{ID: "p1", Name: "Office", URL: "http://proxy.example:8080"}} // their own routes, /api/proxies/*
	was.ProxyNames = map[string]string{"p1": "Office"}
	was.ContextCap = 200000                           // its own route, POST /api/settings/context-cap
	was.ContextCapAll = true                          // its own route, POST /api/settings/context-cap-mode
	was.BareModelIDsOnly = true                       // its own route, POST /api/settings/bare-ids
	was.SearcherThen = []string{"fake/m1", "fake/m2"} // set in its own row
	was.Fallback = []string{"fake/m2", "group/g"}     // Settings › Models › Routing's Fallback models, sent by that row alone
	was.RouterNote = "Los Angeles"                    // the Library's servers/hub-note
	was.RouterAllTools = true                         // the Library's servers/hub-tools
	was.RouterNoCode = true                           // the Library's servers/hub-code
	was.MCPTelemetry = true                           // the Library's servers/no-track
	was.BusyLoad = 150                                // the Routing page's busy-load
	was.MTLS = true                                   // Network and sharing's settings/mtls
	was.Wallpaper = 1700000000000                     // Settings > General's Background image, appearance/wallpaper
	was.WallpaperShow = 28                            // and how much of it shows, the same route
	was.WallpaperDir = "/tmp/wallpapers"              // local folder for random wallpaper, the same route
	was.WallpaperFile = "pic.png"                     // last picked file in that folder, the same route
	was.WallpaperOrder = settings.WallpaperByName     // and the order its pictures come in, appearance/folder
	was.WallpaperOff = true                           // muted wallpaper toggle, the same route
	was.Contrast = settings.ContrastMore              // Settings > General's Increase contrast, sent by its own row alone
	was.HTTPS = true                                  // Network and sharing's settings/https
	was.OnTop = true                                  // the title bar's pin, window/ontop
	was.Skydive = true                                // the Skydive page's own switch
	was.SkydivePrefs.Speed = "fast"                   // and its choices, skydive/prefs
	was.ImageResolution = "4K"                        // Settings > Images' Resolution row, sent by that row alone
	was.Translate = "p/m"                             // Settings > Models' Advanced › Translation, sent by that row alone
	was.GroupDraft = "p/d"                            // Settings > Models' Advanced › Group drafting and Smart create's "Drafted by", sent by those alone
	was.GroupDraftEffort = "high"                     // the Thinking beside Group drafting's model and Smart create's drafter, sent by those alone
	was.MaskingOff = true                             // masking's one switch, saved by its own control (hgk0x on X)
	was.RedactModelDir = "/Volumes/models"            // Privacy's Advanced › models folder, moved by its own route
	was.UnmaskedProjects = []string{"/work/site"}     // Privacy's Projects not masked, settings/unmasked-projects
	was.RedactModelDevice = "1"                       // Privacy's Advanced › the GPU the model runs on, set by its own route
	was.ImageReaderSystem = true                      // Privacy's Advanced › Read images with a local model turned off, image-reader
	was.Name = "Tokyo box"                            // Network and sharing's Advanced › Name, sent by its own row alone
	was.Tunnels = true                                // Network and sharing's Advanced › Answer tunnels on this computer, settings/tunnels
	was.LocalKey = true                               // Network and sharing's Advanced › Require a key on this computer, settings/localkey
	was.TimeZone = "Asia/Tokyo"                       // Settings > Usage's Advanced › Time zone, sent by its own row alone
	was.ClaudeReads = "asked"                         // Settings > Usage's Advanced › Claude allowance, settings/quota-reads
	was.QuotaEvery = 15                               // Settings > Usage's Advanced › Background refresh, settings/quota-every
	// Privacy's Advanced › how long and how much recorded gateway
	// conversations are kept, each sent by its own row alone (wangdepan on X)
	was.GatewayKeepDays, was.GatewayKeepMB = 45, 2048
	gpuOn := true
	was.GPURendering = &gpuOn // Settings > General's Advanced › GPU rendering, sent by that row alone
	// Settings > Usage's Bark row has its own route (settings/bark)
	was.BarkServer, was.BarkKey, was.BarkDaily = "https://bark.example.com", "kept", "21:30"
	// the zones Bark's and an account's own time were set in, by their own
	// routes (plugins#1346); a theme save sends the browser's zone and
	// changes neither time
	was.ClockZones = map[string]string{settings.ClockBarkDaily: "Asia/Tokyo", settings.ClockCodexWarmOf("me@example.com"): "America/New_York"}
	// and Telegram, Discord, Pushover, DingTalk, ServerChan and ntfy theirs
	// (settings/alert-channels)
	was.TelegramToken, was.TelegramChat, was.DiscordWebhook = "1:kept", "12345", "https://discord.com/api/webhooks/1/kept"
	was.PushoverToken, was.PushoverUser = "aKeptPushoverTokenForTests0001", "uKeptPushoverUserKeyForTest001"
	was.DingTalkWebhook, was.DingTalkSecret, was.ServerChanKey = "https://oapi.dingtalk.com/robot/send?access_token=kept", "SECkept", "SCT1TkeptSendKey"
	was.NtfyServer, was.NtfyTopic, was.NtfyToken = "https://ntfy.example.com", "keptNtfyTopic", "tk_keptNtfyToken"
	was.TelegramAPI = "https://tg.example.com/bot-api"
	// and the update webhook a container calls, its own (settings/update-hook)
	was.UpdateHook, was.UpdateHookToken = "http://watchtower:8080/v1/update?key=kept", "kept-watchtower-token"
	// the Routing groups page's defaults for every group (groups/defaults)
	was.GroupSink, was.GroupFirstToken, was.GroupPatience = true, 30, 120
	was.ConciseOutput = true  // Settings › Models › Replies' Concise output, drawn by the gateway settings plugin, sent by its own row alone
	was.NoSavingsCard = true  // a small savings card's ×, settings/savings
	was.NoSavingsPanel = true // the Routing groups page's panel's Hide, settings/savings
	was.NoGroupSavings = true // a group's saving line's Hide this line, settings/savings
	was.NoGroupTokens = true  // a group's Tokens row's Hide this line, settings/group-tokens
	was.OpenInTray = true     // General's Advanced Show window when magpie opens, settings/open-window
	was.NoNameLinks = true    // General's Advanced Names open their settings, settings/name-links
	was.TranslateOK = true    // the listings' Translate, and Translation's Automatic, each sent alone (freefcw on X)
	// the installed skills' question, sent alone (GoldenLoaf12h on X)
	was.TranslateSkills = map[string]string{"relay": settings.SkillsTranslated}
	// the Gateway page's Hide usage, settings/gateway-key-usage
	was.GatewayKeysUsageHidden = true
	// the Claude subscription's Advanced › Download Claude Code automatically, settings/claude-code-download
	was.ClaudeCodeNoDownload = true
	if err := settings.Save(was); err != nil {
		t.Fatal(err)
	}
	if err := settings.SetGatewayConversations(true); err != nil {
		t.Fatal(err)
	}
	// only SetSessionReads writes the agents whose sessions are read
	if err := settings.SetSessionReads(func(*settings.SessionReads) *settings.SessionReads {
		return &settings.SessionReads{Asked: true, Agents: map[string]bool{"claude": true, "codex": false}}
	}); err != nil {
		t.Fatal(err)
	}
	was = settings.Load()
	rec := httptest.NewRecorder()
	Handler(nil, nil).ServeHTTP(rec, httptest.NewRequest("POST", "/api/settings", strings.NewReader(`{"theme":"dark"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	now := settings.Load()
	if now.Theme != "dark" {
		t.Fatalf("theme %q", now.Theme)
	}
	wv, nv, typ := reflect.ValueOf(was), reflect.ValueOf(now), reflect.TypeOf(was)
	for i := range typ.NumField() {
		if !typ.Field(i).IsExported() {
			continue // what the Load it came from had, no setting
		}
		name, _, _ := strings.Cut(typ.Field(i).Tag.Get("json"), ",")
		if sent[name] {
			continue
		}
		if wv.Field(i).IsZero() {
			t.Errorf("%s: not sent by the Settings page; set it in this test and keep it in POST /api/settings", typ.Field(i).Name)
			continue
		}
		if !reflect.DeepEqual(wv.Field(i).Interface(), nv.Field(i).Interface()) {
			t.Errorf("%s: %v after a save of the Settings page, was %v", typ.Field(i).Name, nv.Field(i).Interface(), wv.Field(i).Interface())
		}
	}
}

// The Update pill hidden for one version stays hidden for it through a save
// of the Settings page, which doesn't send it, and comes back once cleared.
func TestUpdateSkip(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	post := func(path, body string) {
		t.Helper()
		rec := httptest.NewRecorder()
		Handler(nil, nil).ServeHTTP(rec, httptest.NewRequest("POST", path, strings.NewReader(body)))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
		}
	}
	post("/api/settings/update-skip", `{"version":"0.1.501"}`)
	if s := settings.Load(); s.UpdateSkip != "0.1.501" {
		t.Fatalf("skip %q", s.UpdateSkip)
	}
	post("/api/settings", `{"theme":"dark","noUpdatePill":true}`)
	if s := settings.Load(); s.UpdateSkip != "0.1.501" || !s.NoUpdatePill || s.Theme != "dark" {
		t.Fatalf("after a save: skip %q pill off %v theme %q", s.UpdateSkip, s.NoUpdatePill, s.Theme)
	}
	post("/api/settings/update-skip", `{"version":""}`)
	if s := settings.Load(); s.UpdateSkip != "" || !s.NoUpdatePill {
		t.Fatalf("cleared: skip %q pill off %v", s.UpdateSkip, s.NoUpdatePill)
	}
}

// The tray panel's newest artifacts hidden from the section's menu stay
// hidden through a save of the Settings page, which never sends it, and
// Settings › General's Show brings them back (Phoen1xCode on Discord).
// The answer is the settings, so the page that asked draws from it.
func TestPanelArtHidden(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	post := func(path, body string) string {
		t.Helper()
		rec := httptest.NewRecorder()
		Handler(nil, nil).ServeHTTP(rec, httptest.NewRequest("POST", path, strings.NewReader(body)))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
		}
		return rec.Body.String()
	}
	if settings.Load().PanelArtHidden {
		t.Fatal("hidden before anyone hid it")
	}
	if body := post("/api/settings/panel-art", `{"hidden":true}`); !strings.Contains(body, `"panelArtHidden":true`) {
		t.Fatalf("the answer doesn't say it is hidden: %s", body)
	}
	if !settings.Load().PanelArtHidden {
		t.Fatal("not kept hidden")
	}
	post("/api/settings", `{"theme":"dark"}`)
	if s := settings.Load(); !s.PanelArtHidden || s.Theme != "dark" {
		t.Fatalf("after a save of the Settings page: hidden %v theme %q", s.PanelArtHidden, s.Theme)
	}
	if body := post("/api/settings/panel-art", `{"hidden":false}`); strings.Contains(body, `"panelArtHidden"`) {
		t.Fatalf("still said hidden: %s", body)
	}
	if s := settings.Load(); s.PanelArtHidden || s.Theme != "dark" {
		t.Fatalf("shown again: hidden %v theme %q", s.PanelArtHidden, s.Theme)
	}
}

// The Gateway page's Hide usage is kept in settings.json, so it holds over
// an update and a Docker image pulled again on the same /config, and in
// every browser (chen on Discord): the keys' list says it, a save of the
// Settings page leaves it, and Show usage takes it off.
func TestGatewayKeysUsageHidden(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	call := func(method, path, body string) string {
		t.Helper()
		rec := httptest.NewRecorder()
		Handler(nil, nil).ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body)
		}
		return rec.Body.String()
	}
	if body := call("GET", "/api/caller-keys", ""); !strings.Contains(body, `"usageHidden":false`) {
		t.Fatalf("hidden before anyone hid it: %s", body)
	}
	if body := call("POST", "/api/settings/gateway-key-usage", `{"hidden":true}`); !strings.Contains(body, `"usageHidden":true`) {
		t.Fatalf("the answer doesn't say it is hidden: %s", body)
	}
	call("POST", "/api/settings", `{"theme":"dark"}`)
	if s := settings.Load(); !s.GatewayKeysUsageHidden || s.Theme != "dark" {
		t.Fatalf("after a save of the Settings page: hidden %v theme %q", s.GatewayKeysUsageHidden, s.Theme)
	}
	if body := call("GET", "/api/caller-keys", ""); !strings.Contains(body, `"usageHidden":true`) {
		t.Fatalf("the keys' list doesn't say it: %s", body)
	}
	call("POST", "/api/settings/gateway-key-usage", `{"hidden":false}`)
	if settings.Load().GatewayKeysUsageHidden {
		t.Fatal("still hidden after Show usage")
	}
	rec := httptest.NewRecorder()
	Handler(nil, nil).ServeHTTP(rec, httptest.NewRequest("POST", "/api/settings/gateway-key-usage", strings.NewReader(`{}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("no hidden: %d %s", rec.Code, rec.Body)
	}
}
