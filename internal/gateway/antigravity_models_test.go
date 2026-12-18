package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// Antigravity's app reads /v1/models by id alone and gives a model its
// catalog doesn't know a window of 200K tokens (YujunT46308 on X); its
// models.listSource catalog takes one per model. magpie's, at
// /v1/models?format=antigravity, is {"list": [...]} in the app's own
// fields, the models the key may use, each with its window and name.
func TestAntigravityCatalog(t *testing.T) {
	t.Cleanup(provider.AntigravityBuiltinForTest()) // the retired built-in route
	setup(t, provider.Anthropic, &fake{})
	if err := provider.Save(provider.Provider{ID: "ds", Name: "DS", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"big", "plain"}}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive("ds", "http://127.0.0.1:1/v1", []catalog.Model{{ID: "big", Context: 1048576, Output: 65536, Images: true, Efforts: []string{"low", "high"}}, {ID: "plain"}}); err != nil {
		t.Fatal(err)
	}
	get := func(path string) []byte {
		t.Helper()
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("Authorization", "Bearer "+TokenFor("antigravity"))
		rec := httptest.NewRecorder()
		New().Handler().ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
		}
		return rec.Body.Bytes()
	}
	var got struct {
		List []map[string]any `json:"list"`
	}
	body := get("/v1/models?format=" + AntigravityFormat)
	if err := json.Unmarshal(body, &got); err != nil || got.List == nil {
		t.Fatalf("not the app's catalog: %s", body)
	}
	by := map[string]map[string]any{}
	var ids []string
	for _, m := range got.List {
		id, _ := m["modelId"].(string)
		by[id] = m
		ids = append(ids, id)
	}
	// a model with levels is listed once a level, named as the app's
	// picker gathers into one row with an effort menu
	if by["ds/big"] != nil {
		t.Errorf("ds/big listed without a level: %s", body)
	}
	big := by["ds/big:high"]
	if big == nil || by["ds/big:low"] == nil {
		t.Fatalf("ds/big's levels not listed: %s", body)
	}
	low, _ := by["ds/big:low"]["displayName"].(string)
	high, _ := big["displayName"].(string)
	name, ok := strings.CutSuffix(high, " (High)")
	if !ok || low != name+" (Low)" {
		t.Errorf("ds/big's levels named %q and %q", low, high)
	}
	if big["maxTokens"] != float64(1048576) || big["maxOutputTokens"] != float64(65536) {
		t.Errorf("ds/big's window: %v", big)
	}
	if big["supportsImages"] != true || big["supportsThinking"] != true {
		t.Errorf("ds/big's abilities: %v", big)
	}
	if n, _ := big["displayName"].(string); n == "" {
		t.Errorf("ds/big has no name: %v", big)
	}
	// a window magpie doesn't know is left to the app's default
	if p := by["ds/plain"]; p == nil {
		t.Fatalf("ds/plain not listed: %s", body)
	} else if _, ok := p["maxTokens"]; ok {
		t.Errorf("ds/plain given a window: %v", p)
	}
	// the same models as the plain list asked with the key
	var plain struct {
		Data []struct{ ID string } `json:"data"`
	}
	json.Unmarshal(get("/v1/models"), &plain)
	var want []string
	for _, d := range plain.Data {
		if d.ID == "ds/big" {
			want = append(want, "ds/big:high", "ds/big:low")
			continue
		}
		want = append(want, d.ID)
	}
	slices.Sort(ids)
	slices.Sort(want)
	if !slices.Equal(ids, want) {
		t.Errorf("catalog %v, list %v", ids, want)
	}
}

// Antigravity's picker (2.29.0) gathers "<name> (Low)", "(Medium)",
// "(High)", "(XHigh)", "(Max)" into one row with an effort menu; a
// level it has no word for is left out, and a model with one level left
// is listed once, as a menu of one is no choice (YujunT46308 on X).
func TestAntigravityLevels(t *testing.T) {
	t.Cleanup(provider.AntigravityBuiltinForTest()) // the retired built-in route
	for _, c := range []struct {
		in, want []string
	}{
		{[]string{"high", "low"}, []string{"low", "high"}},
		{[]string{"none", "minimal", "low", "medium", "high", "xhigh", "max"}, []string{"low", "medium", "high", "xhigh", "max"}},
		{[]string{"minimal", "high"}, nil},
		{[]string{"high"}, nil},
		{nil, nil},
	} {
		if got := antigravityLevels(c.in); !slices.Equal(got, c.want) {
			t.Errorf("antigravityLevels(%v) = %v, want %v", c.in, got, c.want)
		}
	}
}

// The model the app starts on is listed as its catalog lists it: at the
// level asked, fitted to the model's, else at medium, as the app's own
// picker starts one, else its weakest; a model with no levels as it is.
func TestAntigravityModelStartsOnALevel(t *testing.T) {
	t.Cleanup(provider.AntigravityBuiltinForTest()) // the retired built-in route
	setup(t, provider.Anthropic, &fake{})
	if err := provider.Save(provider.Provider{ID: "ds", Name: "DS", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"three", "two", "plain"}}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive("ds", "http://127.0.0.1:1/v1", []catalog.Model{{ID: "three", Efforts: []string{"low", "medium", "high"}}, {ID: "two", Efforts: []string{"low", "high"}}, {ID: "plain"}}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ ref, want, got string }{
		{"ds/three", "", "ds/three:medium"},
		{"ds/three", "high", "ds/three:high"},
		{"ds/three", "xhigh", "ds/three:high"},
		{"ds/two", "", "ds/two:low"},
		{"ds/two", "medium", "ds/two:high"},
		{"ds/plain", "high", "ds/plain"},
		{"ds/gone", "high", "ds/gone"},
	} {
		if got := AntigravityModel(c.ref, c.want); got != c.got {
			t.Errorf("AntigravityModel(%q, %q) = %q, want %q", c.ref, c.want, got, c.got)
		}
	}
}

// Antigravity's app takes no more than 32 of a gateway's catalog entries
// and skips the rest. Listed once a level, 25 models were some 50, and
// the Gemini ones last in the list never reached its menu (0xBCD18E on
// X). Every model now gets one entry while they fit, levels only in the
// room left, and the model the app starts on is the entry it lists.
func TestAntigravityCatalogFitsTheApp(t *testing.T) {
	t.Cleanup(provider.AntigravityBuiltinForTest()) // the retired built-in route
	for _, n := range []int{25, 40} {
		t.Run(strconv.Itoa(n), func(t *testing.T) {
			setup(t, provider.Anthropic, &fake{})
			var ids []string
			var models []catalog.Model
			for i := range n {
				id := fmt.Sprintf("m%02d", i)
				if i >= n-6 {
					id = fmt.Sprintf("gemini-4-%02d", i)
				}
				ids = append(ids, id)
				models = append(models, catalog.Model{ID: id, Efforts: []string{"low", "medium", "high"}})
			}
			if err := provider.Save(provider.Provider{ID: "ds", Name: "DS", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: ids}); err != nil {
				t.Fatal(err)
			}
			if err := catalog.SaveLive("ds", "http://127.0.0.1:1/v1", models); err != nil {
				t.Fatal(err)
			}
			shown, _ := provider.CatalogFor("antigravity")
			req := httptest.NewRequest("GET", "/v1/models?format="+AntigravityFormat, nil)
			req.Header.Set("Authorization", "Bearer "+TokenFor("antigravity"))
			rec := httptest.NewRecorder()
			New().Handler().ServeHTTP(rec, req)
			var got struct {
				List []struct{ ModelID string } `json:"list"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatalf("%d %s", rec.Code, rec.Body)
			}
			if len(got.List) > AntigravityMenuMax {
				t.Fatalf("%d entries for %d models; the app takes %d", len(got.List), len(shown), AntigravityMenuMax)
			}
			// each of the first 32 models once, in order, at its levels or by its id
			var bases []string
			levels := map[string]int{}
			for _, m := range got.List {
				b, _, _ := strings.Cut(m.ModelID, ":")
				if len(bases) == 0 || bases[len(bases)-1] != b {
					bases = append(bases, b)
				}
				levels[b]++
			}
			var want []string
			for _, e := range shown[:min(len(shown), AntigravityMenuMax)] {
				want = append(want, e.ID)
			}
			if !slices.Equal(bases, want) {
				t.Fatalf("listed %v\nwant %v", bases, want)
			}
			if n == 25 && !slices.Contains(bases, "ds/gemini-4-24") {
				t.Errorf("the last model is missing: %v", bases)
			}
			// the room left goes to levels, and the app starts on the entry listed
			if len(shown) < AntigravityMenuMax && len(got.List) < AntigravityMenuMax-1 {
				t.Errorf("%d entries for %d models: levels left out with room for them", len(got.List), len(shown))
			}
			// the app started on b lists the entry it starts on
			for _, b := range bases {
				listed := map[string]bool{}
				for _, id := range antigravityListed(t, b) {
					listed[id] = true
				}
				start := AntigravityModel(b, "high")
				if !listed[start] {
					t.Errorf("AntigravityModel(%q) = %q, not in the catalog", b, start)
				}
				if (levels[b] > 1) && !strings.Contains(start, ":") {
					t.Errorf("AntigravityModel(%q) = %q with %d entries", b, start, levels[b])
				}
			}
		})
	}
}

// antigravityListed is the ids of the app's catalog, the app set to start
// on start.
func antigravityListed(t *testing.T, start string) []string {
	t.Helper()
	was := AntigravityStart
	AntigravityStart = func() string { return start }
	defer func() { AntigravityStart = was }()
	req := httptest.NewRequest("GET", "/v1/models?format="+AntigravityFormat, nil)
	req.Header.Set("Authorization", "Bearer "+TokenFor("antigravity"))
	rec := httptest.NewRecorder()
	New().Handler().ServeHTTP(rec, req)
	var got struct {
		List []struct{ ModelID string } `json:"list"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var ids []string
	for _, m := range got.List {
		ids = append(ids, m.ModelID)
	}
	return ids
}

// leslie_luo on Discord: Antigravity's picker had Gemini 4 Neon at Low and
// Medium only. Listed once a level in list order, the catalog ran past the
// 32 entries the app takes in the middle of Neon's levels; fitted to the
// 32 since, a model late in the list got no levels at all. The model the
// app starts on now has every level it has, wherever it is in the list,
// and the app starts on one of them.
func TestAntigravityStartModelKeepsItsLevels(t *testing.T) {
	t.Cleanup(provider.AntigravityBuiltinForTest()) // the retired built-in route
	neon := []string{"low", "medium", "high", "xhigh"}
	for _, c := range []struct {
		name  string
		n, at int
	}{
		{"room taken before it", 20, 15},
		{"past the 32nd", 40, 36},
	} {
		t.Run(c.name, func(t *testing.T) {
			setup(t, provider.Anthropic, &fake{})
			var ids []string
			var models []catalog.Model
			for i := range c.n {
				id, efforts := fmt.Sprintf("m%02d", i), []string{"low", "medium", "high"}
				if i == c.at {
					id, efforts = "gemini-4-neon", neon
				}
				ids = append(ids, id)
				models = append(models, catalog.Model{ID: id, Efforts: efforts})
			}
			if err := provider.Save(provider.Provider{ID: "cpa", Name: "cpa", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: ids}); err != nil {
				t.Fatal(err)
			}
			if err := catalog.SaveLive("cpa", "http://127.0.0.1:1/v1", models); err != nil {
				t.Fatal(err)
			}
			const ref = "cpa/gemini-4-neon"
			got := antigravityListed(t, ref)
			if len(got) > AntigravityMenuMax {
				t.Fatalf("%d entries; the app takes %d", len(got), AntigravityMenuMax)
			}
			for _, l := range neon {
				if !slices.Contains(got, ref+":"+l) {
					t.Errorf("%s:%s not listed: %v", ref, l, got)
				}
			}
			if slices.Contains(got, ref) {
				t.Errorf("%s listed bare beside its levels: %v", ref, got)
			}
			if start := AntigravityModel(ref, ""); start != ref+":medium" {
				t.Errorf("AntigravityModel(%q) = %q, want %s:medium", ref, start, ref)
			}
			// the other models are listed once each, in order, as many as
			// the entries left over hold
			shown, _ := provider.CatalogFor("antigravity")
			var bases []string
			for _, id := range got {
				b, _, _ := strings.Cut(id, ":")
				if !slices.Contains(bases, b) {
					bases = append(bases, b)
				}
			}
			want := []string{}
			for _, e := range shown[:min(len(shown), AntigravityMenuMax-len(neon)+1)] {
				want = append(want, e.ID)
			}
			if !slices.Contains(want, ref) {
				want[len(want)-1] = ref
			}
			if !slices.Equal(bases, want) {
				t.Errorf("models listed %v, want %v", bases, want)
			}
			// and the agent's row counts the models the menu takes
			was := AntigravityStart
			AntigravityStart = func() string { return ref }
			n := AntigravityMenuModels()
			AntigravityStart = was
			if n != AntigravityMenuMax-len(neon)+1 || len(bases) != min(len(shown), n) {
				t.Errorf("AntigravityMenuModels() = %d with %d models listed", n, len(bases))
			}
		})
	}
}

// CyberCaius on Discord: in the app's WSL mode most models had no level
// to pick. Its language server there reads the distro's config.json, so
// the model it starts on is read there too (AntigravityStartWSL): for a
// catalog asked from WSL first, and for one asked from this computer (a
// mirrored distro's) when no file of this computer's is wired. Read from
// Windows' files alone, it got its levels only when it came early.
func TestAntigravityStartInWSLKeepsItsLevels(t *testing.T) {
	t.Cleanup(provider.AntigravityBuiltinForTest())
	setup(t, provider.Anthropic, &fake{})
	t.Setenv("MAGPIE_ADDR", "")
	fakeWSLNet(t, "172.17.32.1/20")
	var ids []string
	var models []catalog.Model
	for i := range 40 {
		id, efforts := fmt.Sprintf("m%02d", i), []string{"low", "medium", "high"}
		if i == 36 {
			id = "gemini-4-neon"
		}
		ids = append(ids, id)
		models = append(models, catalog.Model{ID: id, Efforts: efforts})
	}
	if err := provider.Save(provider.Provider{ID: "cpa", Name: "cpa", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: ids}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive("cpa", "http://127.0.0.1:1/v1", models); err != nil {
		t.Fatal(err)
	}
	const ref = "cpa/gemini-4-neon"
	wasHere, wasWSL := AntigravityStart, AntigravityStartWSL
	t.Cleanup(func() { AntigravityStart, AntigravityStartWSL = wasHere, wasWSL })
	listed := func(here, wsl string, fromWSL bool) []string {
		t.Helper()
		AntigravityStart = func() string { return here }
		AntigravityStartWSL = func() string { return wsl }
		req := httptest.NewRequest("GET", "/v1/models?format="+AntigravityFormat, nil)
		req.Header.Set("Authorization", "Bearer "+TokenFor("antigravity"))
		if fromWSL {
			req = httptest.NewRequest("GET", "http://172.17.32.1:3425/v1/models?format="+AntigravityFormat, nil)
			req.RemoteAddr = "172.17.40.2:50000"
			req = req.WithContext(context.WithValue(req.Context(), http.LocalAddrContextKey, &net.TCPAddr{IP: net.ParseIP("172.17.32.1"), Port: 3425}))
			req.Header.Set("Authorization", "Bearer "+WSLKey()+"-antigravity")
		}
		rec := httptest.NewRecorder()
		New().Handler().ServeHTTP(rec, req)
		var got struct {
			List []struct{ ModelID string } `json:"list"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || len(got.List) == 0 {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		var ids []string
		for _, m := range got.List {
			ids = append(ids, m.ModelID)
		}
		return ids
	}
	for _, c := range []struct {
		name, here, wsl string
		fromWSL         bool
		want            string
	}{
		{"asked from WSL", "cpa/m00", ref, true, ref},
		{"asked from WSL, no distro wired", "cpa/m00", "", true, "cpa/m00"},
		{"asked here, nothing here wired", "", ref, false, ref},
		{"asked here", "cpa/m00", ref, false, "cpa/m00"},
	} {
		got := listed(c.here, c.wsl, c.fromWSL)
		for _, l := range []string{"low", "medium", "high"} {
			if !slices.Contains(got, c.want+":"+l) {
				t.Errorf("%s: %s:%s not listed: %v", c.name, c.want, l, got)
			}
		}
	}
}

// Neo on Discord: in Antigravity's picker some models had an effort menu
// and later ones, with the same efforts on in magpie, had none. Each
// effort is an entry of the app's 32, so with 23 models, 20 of them at
// three levels, the nine entries left give the first nine a pair each
// and the other eleven are listed once. AntigravityUnleveled names
// exactly the models the catalog lists once though they have levels, by
// the names the app shows; one dragged to the front gets its levels, and
// with models taken out every one has its levels and none is named.
func TestAntigravityUnleveledAreTheModelsListedOnce(t *testing.T) {
	t.Cleanup(provider.AntigravityBuiltinForTest()) // the retired built-in route
	setup(t, provider.Anthropic, &fake{})
	t.Cleanup(func() { AntigravityStart = nil })
	AntigravityStart = func() string { return "" }
	three := []string{"low", "medium", "high"}
	var ids []string
	var models []catalog.Model
	for i := range 20 {
		id := fmt.Sprintf("gemini-4-m%02d", i)
		ids = append(ids, id)
		models = append(models, catalog.Model{ID: id, Name: fmt.Sprintf("Gemini 4 M%02d", i), Efforts: three})
	}
	// one with a single effort, and one with none: no levels to give
	ids = append(ids, "one", "none")
	models = append(models, catalog.Model{ID: "one", Efforts: []string{"high"}}, catalog.Model{ID: "none"})
	if err := provider.Save(provider.Provider{ID: "casa", Name: "casa", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: ids}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive("casa", "http://127.0.0.1:1/v1", models); err != nil {
		t.Fatal(err)
	}
	// the models the catalog lists once though they have levels, by name
	once := func() []string {
		t.Helper()
		req := httptest.NewRequest("GET", "/v1/models?format="+AntigravityFormat, nil)
		req.Header.Set("Authorization", "Bearer "+TokenFor("antigravity"))
		rec := httptest.NewRecorder()
		New().Handler().ServeHTTP(rec, req)
		var got struct {
			List []struct{ ModelID, DisplayName string } `json:"list"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		if len(got.List) > AntigravityMenuMax {
			t.Fatalf("%d entries; the app takes %d", len(got.List), AntigravityMenuMax)
		}
		var out []string
		for _, m := range got.List {
			if !strings.Contains(m.ModelID, ":") && strings.HasPrefix(m.ModelID, "casa/gemini-4-") {
				out = append(out, m.DisplayName)
			}
		}
		return out
	}
	names := func(from, to int) (out []string) {
		for i := from; i <= to; i++ {
			out = append(out, fmt.Sprintf("Gemini 4 M%02d", i))
		}
		return out
	}
	// by the names the app shows, the provider after them or not
	plain := func(ns []string) (out []string) {
		for _, n := range ns {
			n, _, _ = strings.Cut(n, " · ")
			out = append(out, n)
		}
		return out
	}
	check := func(when string, want []string) {
		t.Helper()
		if got, u := plain(once()), plain(AntigravityUnleveled()); !slices.Equal(got, want) || !slices.Equal(u, want) {
			t.Errorf("%s: listed once %v\nAntigravityUnleveled() %v\nwant %v", when, got, u, want)
		}
	}
	// the setup's own model is listed too: n models, and the room left
	// over after one entry each goes one entry a model, a pair each, in
	// list order
	shown, _ := provider.CatalogFor("antigravity")
	n := len(shown)
	if n < 22 || n > 24 {
		t.Fatalf("%d models listed", n)
	}
	k := AntigravityMenuMax - n
	check(fmt.Sprintf("%d models", n), names(k, 19))

	// dragged to the front, M19 takes the levels of the last one before
	if err := provider.SetModelOrder("antigravity", []string{"casa/gemini-4-m19"}); err != nil {
		t.Fatal(err)
	}
	check("M19 dragged first", names(k-1, 18))
	if err := provider.SetModelOrder("antigravity", nil); err != nil {
		t.Fatal(err)
	}

	// with models taken out, the room left over grows: with three out, the
	// last of the seventeen left are listed once; with nine out, every one
	// has its levels
	for _, c := range []struct {
		out  int
		want []string
	}{{3, names(AntigravityMenuMax-n+3, 16)}, {9, nil}} {
		var hide []string
		for i := range c.out {
			hide = append(hide, fmt.Sprintf("casa/gemini-4-m%02d", 19-i))
		}
		if err := provider.SetHiddenModels("antigravity", hide); err != nil {
			t.Fatal(err)
		}
		check(fmt.Sprintf("%d taken out", c.out), c.want)
	}
}

// memory on Discord: in Antigravity's picker the models of a Chat
// Completions provider had an effort menu, and those of a Responses one
// (GPT-6.1 Sol · lulu) and of Claude Code (Anthropic) had none, with as
// many levels in magpie. The protocol had no part in it: the room the
// app's 32 entries leave went to the first models in the list, every
// level of each, so a provider after a long one had none. Now each model
// gets a pair before any gets a third, and the level picked reaches the
// upstream as it takes it: reasoning.effort on Responses, Anthropic's
// effort on Messages.
func TestAntigravityLevelsReachEveryProtocol(t *testing.T) {
	t.Cleanup(provider.AntigravityBuiltinForTest()) // the retired built-in route
	setup(t, provider.Chat, &fake{})
	t.Cleanup(func() { AntigravityStart = nil })
	AntigravityStart = func() string { return "" }
	all := []string{"low", "medium", "high", "xhigh", "max"}
	var ids []string
	var models []catalog.Model
	for i := range 8 {
		id := fmt.Sprintf("gpt-6-%02d", i)
		ids = append(ids, id)
		models = append(models, catalog.Model{ID: id, Efforts: all})
	}
	if err := provider.Save(provider.Provider{ID: "cc", Name: "cc", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: ids}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive("cc", "http://127.0.0.1:1/v1", models); err != nil {
		t.Fatal(err)
	}
	lu := &fake{t: t, ctype: "application/json", reply: `{"id":"r1","object":"response","status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}]}`}
	luUp := httptest.NewServer(lu)
	t.Cleanup(luUp.Close)
	an := &fake{t: t, ctype: "application/json", reply: `{"id":"msg","type":"message","role":"assistant","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn"}`}
	anUp := httptest.NewServer(an)
	t.Cleanup(anUp.Close)
	for _, p := range []struct {
		pr provider.Provider
		id string
	}{
		{provider.Provider{ID: "lulu", Name: "lulu", Key: "k", Responses: luUp.URL + "/v1", Models: []string{"gpt-6.1-sol"}}, "gpt-6.1-sol"},
		{provider.Provider{ID: "an", Name: "an", Key: "k", Anthropic: anUp.URL, Models: []string{"claude-opus-5-5"}}, "claude-opus-5-5"},
	} {
		if err := provider.Save(p.pr); err != nil {
			t.Fatal(err)
		}
		if err := catalog.SaveLive(p.pr.ID, p.pr.Responses+p.pr.Anthropic, []catalog.Model{{ID: p.id, Efforts: all}}); err != nil {
			t.Fatal(err)
		}
	}

	req := httptest.NewRequest("GET", "/v1/models?format="+AntigravityFormat, nil)
	req.Header.Set("Authorization", "Bearer "+TokenFor("antigravity"))
	rec := httptest.NewRecorder()
	New().Handler().ServeHTTP(rec, req)
	var got struct {
		List []struct{ ModelID, DisplayName string } `json:"list"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if len(got.List) > AntigravityMenuMax {
		t.Fatalf("%d entries; the app takes %d", len(got.List), AntigravityMenuMax)
	}
	names := map[string]string{}
	for _, m := range got.List {
		names[m.ModelID] = m.DisplayName
	}
	// every model with levels has an effort menu: the medium and high
	// the app's picker starts on, under one name
	for _, ref := range []string{"cc/gpt-6-00", "cc/gpt-6-07", "lulu/gpt-6.1-sol", "an/claude-opus-5-5"} {
		for _, l := range []string{"medium", "high"} {
			n, ok := names[ref+":"+l]
			if !ok || !strings.HasSuffix(n, " ("+antigravityLevelNames[l]+")") {
				t.Errorf("%s:%s listed as %q (%v): no effort menu\n%v", ref, l, n, ok, names)
			}
		}
		if _, ok := names[ref]; ok {
			t.Errorf("%s listed once, by its id", ref)
		}
	}
	if u := AntigravityUnleveled(); len(u) != 0 {
		t.Errorf("AntigravityUnleveled() = %v with room for a pair each", u)
	}
	// a flash tier naming one of them names an entry the catalog lists
	// (models.tiers, AntigravityListed): the model at a level, not its
	// bare id, which the list no longer has
	for _, c := range []struct{ ref, level, want string }{
		{"lulu/gpt-6.1-sol", "high", "lulu/gpt-6.1-sol:high"},
		{"an/claude-opus-5-5", "", "an/claude-opus-5-5:medium"},
	} {
		if got := AntigravityListed(c.ref, "cc/gpt-6-00", c.level); got != c.want {
			t.Errorf("AntigravityListed(%s, %q) = %s, want %s", c.ref, c.level, got, c.want)
		}
	}

	// the entry picked reaches each upstream at its level, asked as the
	// app asks every model: Chat Completions, with its own effort beside
	ask := func(model string) {
		t.Helper()
		body := `{"model":"` + model + `","stream":false,"reasoning_effort":"low","messages":[{"role":"user","content":"hi"}]}`
		req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+TokenFor("antigravity"))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		New().Handler().ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Errorf("%s: %d %s", model, rec.Code, rec.Body)
		}
	}
	ask("lulu/gpt-6.1-sol:high")
	var rb struct {
		Model     string
		Reasoning struct{ Effort string }
	}
	if err := json.Unmarshal(lu.got, &rb); err != nil || lu.path != "/v1/responses" || rb.Model != "gpt-6.1-sol" || rb.Reasoning.Effort != "high" {
		t.Errorf("Responses upstream got %s %s (%v)", lu.path, lu.got, err)
	}
	ask("an/claude-opus-5-5:high")
	var ab struct {
		Model        string
		OutputConfig struct{ Effort string } `json:"output_config"`
		Thinking     struct{ Type string }
	}
	if err := json.Unmarshal(an.got, &ab); err != nil || an.path != "/v1/messages" || ab.Model != "claude-opus-5-5" || ab.OutputConfig.Effort != "high" {
		t.Errorf("Anthropic upstream got %s %s (%v)", an.path, an.got, err)
	}
}

// relayCatalog is models.dev's openai, deepseek and anthropic entries for
// the models memo's relays serve, as the shipped copy
// (bundled/api.json.gz, 2026-12-02) has them, cut to the fields magpie
// reads. gpt-6.3-astra and deepseek-v4.1-flash are newer than it.
const relayCatalog = `{"openai": {"id": "openai", "models": {"gpt-6.2-astra": {"id": "gpt-6.2-astra", "name": "GPT-6.2 Astra", "family": "gpt-astra", "reasoning": true, "reasoning_options": [{"type": "effort", "values": ["low", "medium", "high", "xhigh", "max"]}], "release_date": "2026-11-17", "limit": {"context": 1050000, "input": 922000, "output": 128000}, "modalities": {"input": ["text", "image", "pdf"], "output": ["text"]}}, "gpt-6-astra": {"id": "gpt-6-astra", "name": "GPT-6 Astra", "family": "gpt-astra", "reasoning": true, "reasoning_options": [{"type": "effort", "values": ["low", "medium", "high", "xhigh", "max"]}], "release_date": "2026-09-04", "limit": {"context": 1050000, "input": 922000, "output": 128000}, "modalities": {"input": ["text", "image", "pdf"], "output": ["text"]}}, "gpt-6.1-sol": {"id": "gpt-6.1-sol", "name": "GPT-6.1 Sol", "family": "gpt-sol", "reasoning": true, "reasoning_options": [{"type": "effort", "values": ["low", "medium", "high", "xhigh", "max"]}], "release_date": "2026-09-29", "limit": {"context": 1050000, "input": 922000, "output": 128000}, "modalities": {"input": ["text", "image", "pdf"], "output": ["text"]}}, "gpt-6-sol": {"id": "gpt-6-sol", "name": "GPT-6 Sol", "family": "gpt-sol", "reasoning": true, "reasoning_options": [{"type": "effort", "values": ["none", "low", "medium", "high", "xhigh", "max"]}], "release_date": "2026-09-22", "limit": {"context": 1050000, "input": 922000, "output": 128000}, "modalities": {"input": ["text", "image", "pdf"], "output": ["text"]}}, "gpt-5.6-sol": {"id": "gpt-5.6-sol", "name": "GPT-5.6 Sol", "family": "gpt-sol", "reasoning": true, "reasoning_options": [{"type": "effort", "values": ["none", "low", "medium", "high", "xhigh", "max"]}], "release_date": "2026-07-09", "limit": {"context": 1050000, "input": 922000, "output": 128000}, "modalities": {"input": ["text", "image", "pdf"], "output": ["text"]}}, "gpt-5.6-terra": {"id": "gpt-5.6-terra", "name": "GPT-5.6 Terra", "family": "gpt-terra", "reasoning": true, "reasoning_options": [{"type": "effort", "values": ["none", "low", "medium", "high", "xhigh", "max"]}], "release_date": "2026-07-09", "limit": {"context": 1050000, "input": 922000, "output": 128000}, "modalities": {"input": ["text", "image", "pdf"], "output": ["text"]}}}}, "deepseek": {"id": "deepseek", "models": {"deepseek-v4-flash": {"id": "deepseek-v4-flash", "name": "DeepSeek V4 Flash", "family": "deepseek-flash", "reasoning": true, "reasoning_options": [{"type": "toggle"}, {"type": "effort", "values": ["low", "high", "max"]}], "release_date": "2026-10-17", "limit": {"context": 1048576, "output": 393216}, "modalities": {"input": ["text", "image"], "output": ["text"]}}}}, "anthropic": {"id": "anthropic", "models": {"claude-opus-5-5": {"id": "claude-opus-5-5", "name": "Claude Opus 5.5", "family": "claude-opus", "reasoning": true, "reasoning_options": [{"type": "effort", "values": ["low", "medium", "high", "xhigh", "max"]}], "release_date": "2026-09-22", "limit": {"context": 1000000, "output": 128000}, "modalities": {"input": ["text", "image", "pdf"], "output": ["text"]}}, "claude-sonnet-5": {"id": "claude-sonnet-5", "name": "Claude Sonnet 5", "family": "claude-sonnet", "reasoning": true, "reasoning_options": [{"type": "toggle"}, {"type": "effort", "values": ["low", "medium", "high", "xhigh", "max"]}], "release_date": "2026-06-29", "limit": {"context": 1000000, "output": 128000}, "modalities": {"input": ["text", "image", "pdf"], "output": ["text"]}}}}}`

// antigravityMenus is the effort menus the app's picker makes of list, as
// its main.js (2.30) gathers entries: by a label ending in a level in
// brackets, a menu for a base name with two or more; by base name.
func antigravityMenus(list []struct{ ModelID, DisplayName string }) map[string][]string {
	level := regexp.MustCompile(`(?i)^(.*?)\s*\((low|medium|high|xhigh|max)(?:\s+thinking)?\)\s*$`)
	by := map[string][]string{}
	for _, m := range list {
		if g := level.FindStringSubmatch(m.DisplayName); g != nil {
			by[g[1]] = append(by[g[1]], strings.ToLower(g[2]))
		}
	}
	for base, ls := range by {
		if len(ls) < 2 {
			delete(by, base)
		}
	}
	return by
}

// memory on Discord (v0.1.6666): with relays added by hand, 流畅 and
// kt猫, Antigravity's picker had an effort menu (思考强度) on the Chat
// Completions models and none on the Responses and Anthropic ones
// ("依旧还是chat有思考 res和anth没有思考"), or none at all. The models
// all had levels (borrowed from models.dev's makers, the newer ones from
// their line), but the app takes 32 entries, one a level: the models
// came first, once each, and the room left went round in list order, so
// it ran out on the first (Chat) provider's, or there was none. The
// models the app asked for lately, and the ones its tiers name, now get
// a pair (Medium and High under one name) before the last models of the
// list get a place.
func TestAntigravityUsedModelsHaveEffortMenus(t *testing.T) {
	for _, filler := range []int{14, 30} { // 27 models, a few entries left over; 43, none
		t.Run(fmt.Sprint(filler), func(t *testing.T) { antigravityUsedHaveMenus(t, filler) })
	}
}

func antigravityUsedHaveMenus(t *testing.T, filler int) {
	t.Cleanup(provider.AntigravityBuiltinForTest()) // the retired built-in route
	setup(t, provider.Chat, &fake{})
	writeCatalog(t, relayCatalog)
	t.Cleanup(func() { AntigravityStart, AntigravityTiers = nil, nil })
	AntigravityStart = func() string { return "" }
	var tiers []string
	AntigravityTiers = func() []string { return tiers }
	chat := httptest.NewServer(&fake{t: t, ctype: "application/json", reply: chatOK})
	t.Cleanup(chat.Close)
	resp := httptest.NewServer(&fake{t: t, ctype: "application/json", reply: `{"id":"r1","object":"response","status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}]}`})
	t.Cleanup(resp.Close)
	anth := httptest.NewServer(&fake{t: t, ctype: "application/json", reply: `{"id":"msg","type":"message","role":"assistant","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn"}`})
	t.Cleanup(anth.Close)
	liu := []string{"gpt-6.3-astra", "deepseek-v4.1-flash"}
	for i := range filler {
		liu = append(liu, fmt.Sprintf("liu-m%02d", i))
	}
	// the reporter's providers: a Chat one first, then a Responses and an
	// Anthropic one, each typed in by hand with its /v1/models' bare ids
	for _, p := range []provider.Provider{
		{ID: "liu", Name: "流畅", Key: "k", Chat: chat.URL + "/v1", Models: liu},
		{ID: "kt", Name: "kt猫", Key: "k", Responses: resp.URL + "/v1", Models: []string{"gpt-6.3-astra", "gpt-6.2-astra", "gpt-5.6-terra", "gpt-6-sol", "gpt-5.6-sol", "gpt-6.1-sol", "gpt-6-astra"}},
		{ID: "ka", Name: "kt猫 Claude", Key: "k", Anthropic: anth.URL, Models: []string{"claude-opus-5-5", "claude-sonnet-5"}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
		var ms []catalog.Model
		for _, id := range p.Models {
			ms = append(ms, catalog.Model{ID: id})
		}
		if err := catalog.SaveLive(p.ID, p.Chat+p.Responses+p.Anthropic, ms); err != nil {
			t.Fatal(err)
		}
	}
	shown, _ := provider.CatalogFor("antigravity")
	for _, e := range shown {
		if (strings.HasPrefix(e.ID, "kt/") || strings.HasPrefix(e.ID, "ka/")) && len(antigravityLevels(e.Efforts)) < 2 {
			t.Fatalf("%s has levels %v: not the reporter's case", e.ID, e.Efforts)
		}
	}
	type entry = struct{ ModelID, DisplayName string }
	list := func() []entry {
		t.Helper()
		req := httptest.NewRequest("GET", "/v1/models?format="+AntigravityFormat, nil)
		req.Header.Set("Authorization", "Bearer "+TokenFor("antigravity"))
		rec := httptest.NewRecorder()
		New().Handler().ServeHTTP(rec, req)
		var got struct{ List []entry }
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		if len(got.List) > AntigravityMenuMax {
			t.Fatalf("%d entries; the app takes %d", len(got.List), AntigravityMenuMax)
		}
		return got.List
	}
	ask := func(model string) {
		t.Helper()
		body := `{"model":"` + model + `","stream":false,"messages":[{"role":"user","content":"hi"}]}`
		req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+TokenFor("antigravity"))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		New().Handler().ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("%s: %d %s", model, rec.Code, rec.Body)
		}
	}
	last := fmt.Sprintf("liu/liu-m%02d", filler-1)
	// picked in the app: a Responses model by its id as listed, an
	// Anthropic one from a menu at its level, another Responses one, and
	// the last of the Chat provider's, with no levels
	ask("kt/gpt-6.1-sol")
	ask("ka/claude-opus-5-5:high")
	ask("kt/gpt-6-sol:high")
	ask(last)
	tiers = []string{"kt/gpt-5.6-terra"}
	got := list()
	menus := antigravityMenus(got)
	ids := map[string]bool{}
	for _, m := range got {
		ids[m.ModelID] = true
	}
	for _, c := range []struct{ ref, name string }{
		{"kt/gpt-6.1-sol", "GPT-6.1 Sol · kt猫"},
		{"ka/claude-opus-5-5", "Claude Opus 5.5 · kt猫 Claude"},
		{"kt/gpt-6-sol", "GPT-6 Sol · kt猫"},
		{"kt/gpt-5.6-terra", "GPT-5.6 Terra · kt猫"}, // a tier's
	} {
		if ls := menus[c.name]; !slices.Contains(ls, "medium") || !slices.Contains(ls, "high") {
			t.Errorf("%s (%s): menu %v, want Medium and High\n%v", c.name, c.ref, ls, got)
		}
		if ids[c.ref] {
			t.Errorf("%s listed once as well, by its id", c.ref)
		}
	}
	if !ids[last] {
		t.Errorf("the used %s isn't listed\n%v", last, got)
	}
	// the tier names an entry the list has, at a level
	if l := AntigravityListed("kt/gpt-5.6-terra", "", "high"); !ids[l] || l != "kt/gpt-5.6-terra:high" {
		t.Errorf("the tier is written as %s, which the list has: %v", l, ids[l])
	}
	// the Agents row counts the models the menu takes as the list has them
	models := map[string]bool{}
	for _, m := range got {
		models[antigravityUnleveled(m.ModelID)] = true
	}
	if n, all := AntigravityMenuModels(), len(models); n != all && (all < len(shown) || n < all) {
		t.Errorf("AntigravityMenuModels() = %d; the list has %d models of %d", n, all, len(shown))
	}
}
