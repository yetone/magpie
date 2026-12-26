package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
)

// cloudflareUp is Workers AI as Cloudflare documents it: the account's
// model list a page at a time (testdata/cloudflare_models.json is what its
// docs repository keeps of it, after filler models of a task magpie has no
// request for that fill the first page), the accounts a token sees, and a
// chat reply.
type cloudflareUp struct {
	mu    sync.Mutex
	asked []string // path?query of each request
	rows  []json.RawMessage
	fail  string // a page answered with Cloudflare's error
}

func cloudflareServer(t *testing.T) (*cloudflareUp, string) {
	t.Helper()
	u := &cloudflareUp{}
	for i := range 100 {
		u.rows = append(u.rows, json.RawMessage(fmt.Sprintf(`{"id":"f%d","name":"@cf/filler/m%d","task":{"id":"x","name":"Translation"},"properties":[]}`, i, i)))
	}
	b, err := os.ReadFile(filepath.Join("testdata", "cloudflare_models.json"))
	if err != nil {
		t.Fatal(err)
	}
	var real []json.RawMessage
	if err := json.Unmarshal(b, &real); err != nil {
		t.Fatal(err)
	}
	u.rows = append(u.rows, real...)
	srv := httptest.NewServer(u)
	t.Cleanup(srv.Close)
	return u, srv.URL + "/client/v4"
}

func (u *cloudflareUp) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.asked = append(u.asked, r.URL.RequestURI())
	w.Header().Set("Content-Type", "application/json")
	refuse := func(code int, msg string) {
		w.WriteHeader(code)
		fmt.Fprintf(w, `{"success":false,"errors":[{"code":10000,"message":%q}],"messages":[],"result":null}`, msg)
	}
	if r.Header.Get("Authorization") != "Bearer k" {
		refuse(403, "Authentication error")
		return
	}
	switch path := strings.TrimPrefix(r.URL.Path, "/client/v4"); path {
	case "/accounts":
		io.WriteString(w, `{"success":true,"errors":[],"messages":[],"result":[{"id":"acc7","name":"me"}]}`)
	case "/accounts/acc7/ai/models/search":
		size, _ := strconv.Atoi(r.FormValue("per_page"))
		page, _ := strconv.Atoi(r.FormValue("page"))
		page = max(page, 1)
		if u.fail != "" && strconv.Itoa(page) == u.fail {
			refuse(500, "Internal error")
			return
		}
		from := min((page-1)*size, len(u.rows))
		rows, _ := json.Marshal(u.rows[from:min(from+size, len(u.rows))])
		fmt.Fprintf(w, `{"success":true,"errors":[],"messages":[],"result":%s}`, rows)
	case "/accounts/acc7/ai/v1/chat/completions":
		io.WriteString(w, `{"id":"c","object":"chat.completion","model":"m","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`)
	default:
		w.WriteHeader(404)
		io.WriteString(w, `{"success":false,"errors":[{"code":7003,"message":"Could not route to `+path+`"}]}`)
	}
}

func (u *cloudflareUp) take() []string {
	u.mu.Lock()
	defer u.mu.Unlock()
	got := u.asked
	u.asked = nil
	return got
}

// cloudflareNew is Workers AI added now, from its preset, at api.
func cloudflareNew(t *testing.T, api string) Provider {
	t.Helper()
	p, err := FromPreset(CloudflarePreset)
	if err != nil {
		t.Fatal(err)
	}
	p.Key, p.Chat, p.Decide = "k", cloudflareChat(api), api
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	return cloudflareSavedNow(t)
}

func cloudflareSavedNow(t *testing.T) Provider {
	t.Helper()
	p, err := Find(CloudflarePreset)
	if err != nil {
		t.Fatal(err)
	}
	return *p
}

func idLine(ms []catalog.Model) string { return strings.Join(modelIDs(ms), " ") }

const cloudflareThree = "typesafe/jev @cf/cloudflare/clef @cf/cloudflare/clef-flash"

// Workers AI served three decision models it had been told of and none of
// the models on the account (rigentei on X). Its own list is read, every
// page, the account found from the key: a Text Generation model is
// chatted with, the newest first; an embedding one is served on
// /v1/embeddings; every Clef, listed as a chat model too, decides; and one
// magpie has no request for (an image, a reranker, Clairic) isn't offered.
func TestCloudflareModels(t *testing.T) {
	azureHome(t)
	up, api := cloudflareServer(t)
	p := cloudflareNew(t, api)
	if p.Chat != api+"/accounts/{account_id}/ai/v1" || !p.IsCloudflareAI() || p.DecideOnly() {
		t.Fatalf("saved: %+v", p)
	}
	// before its list was read: what it always has, and nothing to chat with
	if got := idLine(p.Available()); got != cloudflareThree {
		t.Fatalf("no list yet: %s", got)
	}
	up.take()
	if _, err := p.Fetch(context.Background()); err != nil {
		t.Fatal(err)
	}
	asked := up.take()
	for _, want := range []string{"/client/v4/accounts/acc7/ai/models/search?per_page=100&page=1", "/client/v4/accounts/acc7/ai/models/search?per_page=100&page=2"} {
		if !slices.Contains(asked, want) {
			t.Errorf("not asked %s: %v", want, asked)
		}
	}
	ms := ptrTo(cloudflareSavedNow(t)).Available()
	want := "@cf/deepseek-ai/deepseek-v4.1-flash-1214 "
	if got := idLine(ms); !strings.HasPrefix(got, want) || !strings.HasSuffix(got, " "+cloudflareThree+" @cf/cloudflare/clef-2 @cf/cloudflare/clef-omni") {
		t.Fatalf("listed: %s", got)
	}
	by := map[string]catalog.Model{}
	for i, m := range ms {
		by[m.ID] = m
		if i > 0 && !m.Decides && m.Released > ms[i-1].Released {
			t.Errorf("%s (%s) after %s (%s)", m.ID, m.Released, ms[i-1].ID, ms[i-1].Released)
		}
	}
	if len(ms) != 7+5 {
		t.Errorf("%d models: %s", len(ms), idLine(ms))
	}
	for _, id := range []string{"@cf/cloudflare/clairic", "@cf/baai/bge-reranker-base", "@cf/openai/whisper-large-v3-turbo", "@cf/black-forest-labs/flux-1-schnell", "@cf/black-forest-labs/flux-2-dev", "@cf/leonardo/lucid-origin", "@cf/filler/m1"} {
		if _, ok := by[id]; ok {
			t.Errorf("%s is offered", id)
		}
	}
	ds := by["@cf/deepseek-ai/deepseek-v4.1-flash-1214"]
	if ds.Context != 1048576 || ds.ImageInput == nil || !*ds.ImageInput || strings.Join(ds.Efforts, " ") != "none low high max" || ds.DefaultEffort != "high" || ds.AlwaysThinks || ds.Released != "2026-12-14" {
		t.Errorf("deepseek: %+v", ds)
	}
	glm := by["@cf/zai-org/glm-5.3"]
	if strings.Join(glm.Efforts, " ") != "low high max" || !glm.AlwaysThinks {
		t.Errorf("glm: %+v", glm)
	}
	if pr, ok := ptrTo(cloudflareSavedNow(t)).cloudflareListPrice("@cf/zai-org/glm-5.3"); !ok || pr.Input != 1.4 || pr.Output != 4.4 || pr.CacheRead != 0.26 {
		t.Errorf("glm's price: %+v %v", pr, ok)
	}
	if m := by["@cf/utter-project/eurollm-9b-it"]; m.Price != nil || m.Context != 32000 {
		t.Errorf("eurollm: %+v", m)
	}
	for _, id := range append(strings.Fields(cloudflareThree), "@cf/cloudflare/clef-2", CloudflareClefOmni) {
		if !by[id].Decides {
			t.Errorf("%s doesn't decide", id)
		}
	}
	if a, b := by["@cf/cloudflare/clef-2"].Name, by[CloudflareClefOmni].Name; a != "Clef 2" || b != "Clef Omni" {
		t.Errorf("the Clefs are called %q and %q", a, b)
	}
	// the embedding models are served on their own API, not chatted with
	embeds := catalog.LiveServing(CloudflarePreset, catalog.ServesEmbedding)
	if len(embeds) != 2 {
		t.Errorf("embeds: %s", idLine(embeds))
	}
	for id, price := range map[string]float64{"@cf/baai/bge-m3": 0.0118, "@cf/google/embeddinggemma-2": 0.0017} {
		var m catalog.Model
		if i := slices.IndexFunc(embeds, func(m catalog.Model) bool { return m.ID == id }); i >= 0 {
			m = embeds[i]
		}
		if _, ok := by[id]; ok {
			t.Errorf("%s is a chat model", id)
		}
		if m.Serves != catalog.ServesEmbedding || m.Decides {
			t.Errorf("%s: %+v", id, m)
		}
		if pr, ok := ptrTo(cloudflareSavedNow(t)).cloudflareListPrice(id); !ok || pr.Input != price {
			t.Errorf("%s's price: %+v %v", id, pr, ok)
		}
	}
	// the image models are picked for images, FLUX.2 with images to draw from
	var draws []string
	for _, m := range catalog.LiveDrawersShared(CloudflarePreset) {
		draws = append(draws, fmt.Sprintf("%s %v", m.ID, m.Images))
	}
	slices.Sort(draws)
	if got := strings.Join(draws, ", "); got != "@cf/black-forest-labs/flux-1-schnell false, @cf/black-forest-labs/flux-2-dev true, @cf/leonardo/lucid-origin false, @cf/leonardo/phoenix-1.0 false" {
		t.Errorf("drawn with: %s", got)
	}
	// agents are given the chat models, not the decision ones
	var served []string
	for _, e := range Served() {
		if e.Provider.ID == CloudflarePreset {
			served = append(served, e.Model)
		}
	}
	if len(served) != 7 {
		t.Errorf("agents are given %v", served)
	}
}

// A list that can't be read is not known, never empty: the one read before
// stays, a page of it that fails included, and one never read leaves the
// three decision models. Cloudflare's own words are the error's.
func TestCloudflareModelsUnread(t *testing.T) {
	azureHome(t)
	up, api := cloudflareServer(t)
	p := cloudflareNew(t, api)
	for _, page := range []string{"1", "2"} {
		up.fail = page
		_, err := p.Fetch(context.Background())
		if err == nil || !strings.Contains(err.Error(), "Internal error") {
			t.Fatalf("page %s: %v", page, err)
		}
		if got := idLine(ptrTo(cloudflareSavedNow(t)).Available()); got != cloudflareThree {
			t.Fatalf("page %s: %s", page, got)
		}
	}
	up.fail = ""
	if _, err := p.Fetch(context.Background()); err != nil {
		t.Fatal(err)
	}
	before := idLine(ptrTo(cloudflareSavedNow(t)).Available())
	up.fail = "2"
	if _, err := p.Fetch(context.Background()); err == nil {
		t.Fatal("half a list passed")
	}
	if got := idLine(ptrTo(cloudflareSavedNow(t)).Available()); got != before || !strings.Contains(got, "glm-5.3") {
		t.Fatalf("after a failed read: %s", got)
	}
}

// Whoever had Workers AI for its decision models keeps what they had: no
// agent is given a model they never ticked, their picks stay, and its test
// is the free look at the key it was. The chat models are there to tick.
func TestCloudflareSavedBefore(t *testing.T) {
	for name, picks := range map[string]string{"nothing picked": "", "Clef picked": `,"models":["@cf/cloudflare/clef"]`} {
		t.Run(name, func(t *testing.T) {
			azureHome(t)
			up, api := cloudflareServer(t)
			if err := os.MkdirAll(filepath.Dir(Path()), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := Save(Provider{ID: "other", Name: "Other", Key: "k", Chat: "http://other.example.com/v1", Models: []string{"m"}}); err != nil {
				t.Fatal(err)
			}
			b, err := os.ReadFile(Path())
			if err != nil {
				t.Fatal(err)
			}
			var f map[string]json.RawMessage
			if err := json.Unmarshal(b, &f); err != nil {
				t.Fatal(err)
			}
			var ps []json.RawMessage
			if err := json.Unmarshal(f["providers"], &ps); err != nil {
				t.Fatalf("%v\n%s", err, b)
			}
			ps = append(ps, json.RawMessage(`{"id":"cloudflare-jev","name":"Cloudflare Workers AI · Jev, Clef","preset":"cloudflare-jev","key":"k","decide":"`+api+`"`+picks+`}`))
			f["providers"], _ = json.Marshal(ps)
			b, _ = json.Marshal(f)
			if err := os.WriteFile(Path(), b, 0o600); err != nil {
				t.Fatal(err)
			}
			want := cloudflareThree
			if picks != "" {
				want = "@cf/cloudflare/clef"
			}
			check := func(when string) {
				t.Helper()
				p := cloudflareSavedNow(t)
				if p.Chat != api+"/accounts/{account_id}/ai/v1" || strings.Join(p.Models, " ") != want || idLine(p.Exposed()) != want {
					t.Fatalf("%s: %q %v, offers %s", when, p.Chat, p.Models, idLine(p.Exposed()))
				}
				for _, e := range Served() {
					if e.Provider.ID == CloudflarePreset {
						t.Errorf("%s: agents are given %s", when, e.ID)
					}
				}
				up.take()
				rs := p.Test(context.Background())
				if len(rs) != 1 || !rs[0].OK {
					t.Fatalf("%s: tested %+v", when, rs)
				}
				for _, a := range up.take() {
					if strings.Contains(a, "/ai/run") || strings.Contains(a, "/ai/v1") {
						t.Errorf("%s: the test spent a request: %s", when, a)
					}
				}
			}
			check("as saved")
			if _, err := cloudflareSavedNow(t).Fetch(context.Background()); err != nil {
				t.Fatal(err)
			}
			check("its list read")
			if got := idLine(ptrTo(cloudflareSavedNow(t)).Available()); !strings.Contains(got, "@cf/zai-org/glm-5.3") {
				t.Errorf("nothing to tick: %s", got)
			}
			// one ticked is chatted with, and tested so
			p := cloudflareSavedNow(t)
			p.Models = append(p.Models, "@cf/zai-org/glm-5.3")
			if err := Save(p); err != nil {
				t.Fatal(err)
			}
			up.take()
			if rs := cloudflareSavedNow(t).Test(context.Background()); len(rs) < 1 || !rs[0].OK || !slices.Contains(up.take(), "/client/v4/accounts/acc7/ai/v1/chat/completions") {
				t.Errorf("tested with a chat model: %+v", rs)
			}
		})
	}
}

// A request goes to the account the endpoints name, else to the key's own;
// another provider's address is never touched, one at Cloudflare's too.
func TestCloudflareAccountInAddress(t *testing.T) {
	azureHome(t)
	up, api := cloudflareServer(t)
	at := func(p Provider, u string) string {
		t.Helper()
		req, err := http.NewRequest("POST", u, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := p.Sign(context.Background(), req, Chat, nil); err != nil {
			t.Fatal(err)
		}
		return req.URL.String()
	}
	p := cloudflareNew(t, api)
	chat := p.Chat + "/chat/completions"
	if got := at(p, chat); got != api+"/accounts/acc7/ai/v1/chat/completions" {
		t.Errorf("found from the key: %s", got)
	}
	up.take()
	p.Decide = api + "/accounts/mine/ai/run"
	if got := at(p, chat); got != api+"/accounts/mine/ai/v1/chat/completions" || len(up.take()) != 0 {
		t.Errorf("named in the Jev endpoint: %s", got)
	}
	p.Decide, p.Chat = api, api+"/accounts/own/ai/v1"
	if got := at(p, p.Chat+"/chat/completions"); got != api+"/accounts/own/ai/v1/chat/completions" {
		t.Errorf("named in the chat address: %s", got)
	}
	if u, err := p.DecideModelURL(context.Background(), CloudflareClefModel); err != nil || u != api+"/accounts/own/ai/run/@cf/cloudflare/clef" {
		t.Errorf("Clef's address: %s %v", u, err)
	}
	other := Provider{ID: "mine", Name: "Mine", Key: "k", Chat: chat}
	if got := at(other, chat); !strings.Contains(got, "account_id") || len(up.take()) != 0 {
		t.Errorf("another provider's address: %s", got)
	}
	// a key Cloudflare turns away: its words
	p = cloudflareNew(t, api)
	p.Key = "bad"
	req, _ := http.NewRequest("POST", chat, nil)
	if err := p.Sign(context.Background(), req, Chat, nil); err == nil || !strings.Contains(err.Error(), "Authentication error") {
		t.Errorf("a bad key: %v", err)
	}
}
