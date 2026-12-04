package gateway

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// A magpie shared from a server, signed in to WorkBuddy there, draws for
// a magpie that has it as a Remote magpie with WorkBuddy's image models
// (hxy920830 on X): they are listed here once the server has read its
// plan's config, drawn and edited there, and the picture comes back as
// WorkBuddy gave it. Automatic never picks one of its image or video
// models, here either: each costs the plan's credits.
func TestRemoteMagpieDrawsWithWorkBuddy(t *testing.T) {
	const kept = "https://cos.example/img-1.png?sign=x"
	models := strings.TrimSuffix(wbHunyuanModels, "]") + `,
	{"id":"seedance-2.5","name":"Seedance-2.5","tags":["text-to-video","image-to-video"]}]`
	st := &wbStudio{models: models, answer: func(path string, body map[string]any) string {
		if path == "/v1/images/edits" {
			return `{"code":0,"msg":"OK","data":{"created":1,"data":[{"b64_json":"` + base64.StdEncoding.EncodeToString(pngBytes) + `"}]}}`
		}
		return `{"code":0,"msg":"OK","data":{"created":1,"data":[{"url":"` + kept + `"}]}}`
	}}
	wbSignedIn(t, "workbuddy", st)
	_, secrets := newCaller(t, "Laptop")
	h := lanGuard(New().Handler())
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.RemoteAddr = "192.168.1.9:5000" // another computer
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(host.Close)

	id, err := provider.Add(provider.Provider{ID: "office", Name: "Office", Key: secrets[0], Preset: provider.RemoteMagpiePreset, Chat: strings.TrimPrefix(host.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	// the server's first list is asked before it has read WorkBuddy's
	// config; the next one, as the follow asks it, has its models
	var draws []string
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		office, _ := provider.Find(id)
		if _, err := office.Fetch(context.Background()); err != nil {
			t.Fatal(err)
		}
		draws = draws[:0]
		for _, m := range Drawers(*office) {
			draws = append(draws, m.ID)
		}
		if slices.Contains(draws, "workbuddy/hunyuan-image-v3.0-art") {
			break
		}
	}
	if !slices.Contains(draws, "workbuddy/hunyuan-image-v3.0-art") || !slices.Contains(draws, "workbuddy/hunyuan-image-alpha") {
		t.Fatalf("the server's WorkBuddy image models aren't listed here: %v", draws)
	}
	if a := AutoDrawer(); strings.HasPrefix(a, "office/") {
		t.Errorf("Automatic draws with the server's WorkBuddy: %q", a)
	}
	office, _ := provider.Find(id)
	if films := Videomakers(*office); !slices.ContainsFunc(films, func(m catalog.Model) bool { return m.ID == "workbuddy/seedance-2.5" }) {
		t.Errorf("the server's WorkBuddy video models aren't listed here: %+v", films)
	}
	if v := AutoVideomaker(); strings.HasPrefix(v, "office/") {
		t.Errorf("Automatic films with the server's WorkBuddy: %q", v)
	}

	code, _, raw := postImages(t, New(), "/v1/images/generations", "application/json", `{"model":"office/workbuddy/hunyuan-image-v3.0-art","prompt":"a magpie"}`)
	if code != 200 || !strings.Contains(raw, kept) {
		t.Fatalf("through the server: %d %s", code, raw)
	}
	if body, _ := st.got("/v1/images/generations"); body["model"] != "hunyuan-image-v3.0-art" || body["prompt"] != "a magpie" {
		t.Fatalf("WorkBuddy was asked %v", body)
	}
	png := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes)
	code, a, raw := postImages(t, New(), "/v1/images/edits", "application/json", `{"model":"office/workbuddy/hunyuan-image-alpha","prompt":"make it blue","image":"`+png+`"}`)
	if code != 200 || len(a.Data) != 1 || a.Data[0].B64 == "" {
		t.Fatalf("edit through the server: %d %s", code, raw)
	}
	if body, _ := st.got("/v1/images/edits"); body["model"] != "hunyuan-image-alpha-edit" {
		t.Fatalf("WorkBuddy was asked to edit %v", body)
	}
}
