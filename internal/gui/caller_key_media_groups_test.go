package gui

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// ati121 on GitHub (#10926, 7up6666 on X): a manual routing group,
// illustration, of two providers' image models only, is switched on and
// shown, yet a gateway key held to some models could find each member in
// its model picker and never group/illustration. With both members ticked
// the key was refused the group on /v1/images/generations (403); given
// group/illustration it drew (200). The catalog leaves out a group none of
// whose members chats, so the picker now lists the groups the images,
// videos, embeddings, rerank and audio routes serve by their ids. Ticking
// the members still doesn't give the group, and a group switched off, or
// one with no member served, is not offered.
func TestCallerKeyModelsOfferMediaOnlyGroups(t *testing.T) {
	sandboxHome(t)
	t.Setenv("MAGPIE_ADDR", "")
	t.Setenv("MAGPIE_PUBLIC_URL", "")
	png := base64.StdEncoding.EncodeToString([]byte("\x89PNG\r\n\x1a\n fake"))
	var drew atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		switch r.URL.Path {
		case "/v1/images/generations", "/v1/images/edits":
			drew.Add(1)
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"created":1,"data":[{"b64_json":"`+png+`"}]}`)
		case "/v1/embeddings":
			drew.Add(1)
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"object":"list","data":[{"object":"embedding","index":0,"embedding":[0.1,-0.2]}],"model":"emb-a","usage":{"prompt_tokens":1,"total_tokens":1}}`)
		case "/v1/rerank":
			drew.Add(1)
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"results":[{"index":0,"relevance_score":0.9}]}`)
		case "/v1/videos":
			drew.Add(1)
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"id":"video_1","object":"video","status":"queued","model":"vid-a"}`)
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(up.Close)
	// two vendors, each with a chat model and an image model (Draws), as
	// the reporter's; and the other APIs' models, one kind a group
	for _, p := range []struct {
		p    provider.Provider
		live []catalog.Model
	}{
		{provider.Provider{ID: "chat", Name: "Chat", Key: "key", Chat: up.URL + "/v1", Models: []string{"m"}}, []catalog.Model{{ID: "m"}}},
		{provider.Provider{ID: "pix", Name: "Pix", Key: "key", Chat: up.URL + "/v1", Models: []string{"gpt-5.5"}}, []catalog.Model{{ID: "gpt-5.5"}, {ID: "gpt-image-2", Draws: true}}},
		{provider.Provider{ID: "flux", Name: "Flux", Key: "key", Chat: up.URL + "/v1"}, []catalog.Model{{ID: "text"}, {ID: "flux-2-pro", Draws: true}}},
		{provider.Provider{ID: "apis", Name: "APIs", Key: "key", Chat: up.URL + "/v1", Models: []string{"text"}}, []catalog.Model{{ID: "text"},
			{ID: "vid-a", Films: true}, {ID: "emb-a", Serves: catalog.ServesEmbedding}, {ID: "rr-a", Serves: catalog.ServesRerank},
			{ID: "tts-a", Serves: catalog.ServesSpeech}, {ID: "stt-a", Serves: catalog.ServesTranscription}}},
	} {
		if err := provider.Save(p.p); err != nil {
			t.Fatal(err)
		}
		if err := catalog.SaveLive(p.p.ID, p.p.Chat, p.live); err != nil {
			t.Fatal(err)
		}
	}
	for _, g := range []provider.Group{
		{ID: "illustration", Name: "illustration", Members: []string{"pix/gpt-image-2", "flux/flux-2-pro"}, Routing: provider.Ordered},
		{ID: "reels", Name: "Reels", Members: []string{"apis/vid-a"}},
		{ID: "vectors", Name: "Vectors", Members: []string{"apis/emb-a"}},
		{ID: "ranks", Name: "Ranks", Members: []string{"apis/rr-a"}},
		{ID: "voices", Name: "Voices", Members: []string{"apis/tts-a"}},
		{ID: "ears", Name: "Ears", Members: []string{"apis/stt-a"}},
		{ID: "talk", Name: "Talk", Members: []string{"chat/m"}},
		{ID: "off-pics", Name: "Off pics", Members: []string{"pix/gpt-image-2"}},
		{ID: "gone", Name: "Gone", Members: []string{"apis/nothing-here"}},
	} {
		if err := provider.SaveGroup(g); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.SwitchGroup("off-pics", false); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	callerKeyRoutes(mux)
	request := func(method, path, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		return w
	}

	// step 2: the key's picker, searched for illustration, finds the group
	// beside its two members; each other kind's group too, one entry each,
	// with the groups before every model
	var l struct{ Models []keyModelJSON }
	if w := request("GET", "/api/caller-keys/models", ""); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &l) != nil {
		t.Fatal(w.Code, w.Body)
	}
	var ids, groups []string
	lastGroup, firstModel := -1, -1
	for i, m := range l.Models {
		ids = append(ids, m.ID)
		if m.Group {
			groups = append(groups, m.ID)
			lastGroup = i
			if m.Provider != "" || m.Decides {
				t.Errorf("group entry %+v", m)
			}
		} else if firstModel < 0 {
			firstModel = i
		}
	}
	for _, want := range []string{"group/illustration", "group/reels", "group/vectors", "group/ranks", "group/voices", "group/ears", "group/talk", "pix/gpt-image-2", "flux/flux-2-pro"} {
		if n := strings.Count(" "+strings.Join(ids, " ")+" ", " "+want+" "); n != 1 {
			t.Errorf("%s offered %d times: %v", want, n, ids)
		}
	}
	for _, not := range []string{"group/off-pics", "group/gone"} {
		if slices.Contains(ids, not) {
			t.Errorf("%s offered: %v", not, ids)
		}
	}
	if i := slices.IndexFunc(l.Models, func(m keyModelJSON) bool { return m.ID == "group/illustration" }); i >= 0 && l.Models[i].Name != "illustration" {
		t.Errorf("group/illustration named %q", l.Models[i].Name)
	}
	if firstModel >= 0 && lastGroup > firstModel {
		t.Errorf("a group after the models: %v", ids)
	}
	// the Model names editor's picker (?key=) offers it too
	if err := settings.Save(settings.Settings{LAN: true}); err != nil {
		t.Fatal(err)
	}
	var s struct {
		Keys   []access.Key
		Secret string
	}
	if w := request("POST", "/api/caller-keys/add-key", `{"name":"Illustrator"}`); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &s) != nil {
		t.Fatal(w.Code, w.Body)
	}
	id, secret := s.Keys[0].ID, s.Secret
	var named struct{ Models []keyModelJSON }
	if w := request("GET", "/api/caller-keys/models?key="+id, ""); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &named) != nil {
		t.Fatal(w.Code, w.Body)
	}
	if !slices.ContainsFunc(named.Models, func(m keyModelJSON) bool { return m.ID == "group/illustration" }) {
		t.Errorf("the Model names picker leaves group/illustration out: %+v", named.Models)
	}

	// steps 3 and 4: the key held to what it had, then its two members
	// too, then the group picked from the list instead
	h := gateway.New().Handler()
	draw := func(path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+secret)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	const generate = `{"model":"group/illustration","prompt":"test"}`
	const edit = `{"model":"group/illustration","prompt":"bluer","images":[{"image_url":"data:image/png;base64,iVBORw0KGgo="}]}`
	for _, c := range []struct {
		name   string
		models []string
		want   int
	}{
		{"what it had", []string{"chat/m"}, 403},
		{"what it had and both members", []string{"chat/m", "pix/gpt-image-2", "flux/flux-2-pro"}, 403},
		{"what it had and the group", []string{"chat/m", "group/illustration"}, 200},
	} {
		for _, m := range c.models {
			if !slices.Contains(ids, m) {
				t.Fatalf("%s: %s can't be picked: %v", c.name, m, ids)
			}
		}
		b, _ := json.Marshal(map[string]any{"key": id, "models": c.models})
		if w := request("POST", "/api/caller-keys/models-key", string(b)); w.Code != 200 {
			t.Fatal(c.name, w.Code, w.Body)
		}
		before := drew.Load()
		for _, path := range []string{"/v1/images/generations", "/v1/images/edits"} {
			body := generate
			if strings.HasSuffix(path, "edits") {
				body = edit
			}
			if w := draw(path, body); w.Code != c.want {
				t.Errorf("%s: %s: %d %s, want %d", c.name, path, w.Code, w.Body, c.want)
			}
		}
		if asked := drew.Load() - before; c.want == 403 && asked != 0 || c.want == 200 && asked != 2 {
			t.Errorf("%s: the vendor was asked %d times", c.name, asked)
		}
	}
	// the other kinds' groups the same way, on their own routes: the
	// member ticked is no group; the group picked serves
	for _, c := range []struct{ group, member, path, body string }{
		{"group/reels", "apis/vid-a", "/v1/videos", `{"model":"group/reels","prompt":"a cat","seconds":"4"}`},
		{"group/vectors", "apis/emb-a", "/v1/embeddings", `{"model":"group/vectors","input":"hi"}`},
		{"group/ranks", "apis/rr-a", "/v1/rerank", `{"model":"group/ranks","query":"q","documents":["a","b"]}`},
	} {
		for _, give := range []string{c.member, c.group} {
			b, _ := json.Marshal(map[string]any{"key": id, "models": []string{"chat/m", give}})
			if w := request("POST", "/api/caller-keys/models-key", string(b)); w.Code != 200 {
				t.Fatal(give, w.Code, w.Body)
			}
			before := drew.Load()
			w := draw(c.path, c.body)
			if asked := drew.Load() - before; give == c.member && (w.Code != 403 || asked != 0) || give == c.group && (w.Code != 200 || asked != 1) {
				t.Errorf("%s given %s: %d %s, the vendor asked %d times", c.path, give, w.Code, w.Body, asked)
			}
		}
	}
	// the members ticked never gave every model either
	who, ok := access.Authenticate(secret)
	if !ok || who.Allows("pix/gpt-5.5") || who.Allows("apis/emb-a") {
		t.Fatal("the key's models widened")
	}
}
