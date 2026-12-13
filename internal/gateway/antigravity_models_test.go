package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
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
// three levels, the first four get theirs and the other sixteen are
// listed once. AntigravityUnleveled names exactly the models the catalog
// lists once though they have levels, by the names the app shows; one
// dragged to the front gets its levels, and with models taken out every
// one has its levels and none is named.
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
	// over after one entry each goes two entries a model, in list order
	shown, _ := provider.CatalogFor("antigravity")
	n := len(shown)
	if n < 22 || n > 24 {
		t.Fatalf("%d models listed", n)
	}
	k := (AntigravityMenuMax - n) / 2
	check(fmt.Sprintf("%d models", n), names(k, 19))

	// dragged to the front, M19 takes the levels of the last one before
	if err := provider.SetModelOrder("antigravity", []string{"casa/gemini-4-m19"}); err != nil {
		t.Fatal(err)
	}
	check("M19 dragged first", names(k-1, 18))
	if err := provider.SetModelOrder("antigravity", nil); err != nil {
		t.Fatal(err)
	}

	// with models taken out, the room left over grows: with nine out, the
	// last of the eleven left are listed once; with twelve out, every one
	// has its levels
	for _, c := range []struct {
		out  int
		want []string
	}{{9, names((AntigravityMenuMax-n+9)/2, 10)}, {12, nil}} {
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
