package gateway

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// cloudflareEasel is Workers AI's account "acc7" drawing at /ai/run, each
// model as its page in Cloudflare's docs has it: what it was asked, a
// form's fields by name with an image as its type and size.
type cloudflareEasel struct {
	mu   sync.Mutex
	path []string
	got  []map[string]any
	jpeg []byte
}

func (u *cloudflareEasel) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	switch r.URL.Path {
	case "/client/v4/accounts":
		io.WriteString(w, `{"success":true,"result":[{"id":"acc7","name":"me"}]}`)
		return
	case "/client/v4/accounts/acc7/ai/models/search":
		var rows []string
		for _, m := range []string{"@cf/zai-org/glm-5.3|Text Generation", "@cf/black-forest-labs/flux-1-schnell|Text-to-Image", "@cf/black-forest-labs/flux-2-dev|Text-to-Image",
			"@cf/black-forest-labs/flux-2-klein-4b|Text-to-Image", "@cf/leonardo/lucid-origin|Text-to-Image", "@cf/leonardo/phoenix-1.0|Text-to-Image", "@cf/maker/new-image-model|Text-to-Image"} {
			name, task, _ := strings.Cut(m, "|")
			rows = append(rows, fmt.Sprintf(`{"name":%q,"task":{"name":%q},"created_at":"2026-01-02 00:00:00.000","properties":[]}`, name, task))
		}
		io.WriteString(w, `{"success":true,"errors":[],"messages":[],"result":[`+strings.Join(rows, ",")+`]}`)
		return
	}
	q := map[string]any{}
	form := strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data")
	if form {
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			w.WriteHeader(400)
			return
		}
		for k, v := range r.MultipartForm.Value {
			q[k] = strings.Join(v, "|")
		}
		for k, fs := range r.MultipartForm.File {
			f, _ := fs[0].Open()
			cfg, format, _ := image.DecodeConfig(f)
			q[k] = fmt.Sprintf("%s %dx%d", format, cfg.Width, cfg.Height)
		}
	} else {
		json.NewDecoder(r.Body).Decode(&q)
	}
	u.mu.Lock()
	u.path, u.got = append(u.path, r.URL.Path), append(u.got, q)
	u.mu.Unlock()
	model, ok := strings.CutPrefix(r.URL.Path, "/client/v4/accounts/acc7/ai/run/")
	switch {
	case !ok || r.Header.Get("Authorization") != "Bearer k":
		w.WriteHeader(404)
	case strings.Contains(model, "flux-2") != form:
		w.WriteHeader(400)
		io.WriteString(w, `{"errors":[{"message":"AiError: Bad input: required properties missing","code":5006}],"success":false,"result":{},"messages":[]}`)
	case q["prompt"] == "too much":
		w.WriteHeader(429)
		io.WriteString(w, `{"errors":[{"message":"AiError: you have used up your daily free allocation of 10,000 neurons","code":4006}],"success":false,"result":{},"messages":[]}`)
	case q["prompt"] == "no such model" || strings.HasSuffix(model, "klein-9b"):
		w.WriteHeader(404)
		io.WriteString(w, `{"errors":[{"message":"No such model or task","code":5007}],"success":false,"result":null,"messages":[]}`)
	case strings.Contains(model, "phoenix"):
		w.Header().Set("Content-Type", "image/jpeg")
		w.Write(u.jpeg)
	default:
		fmt.Fprintf(w, `{"result":{"image":%q},"success":true,"errors":[],"messages":[]}`, base64.StdEncoding.EncodeToString(pngBytes))
	}
}

// asked is what Workers AI was asked since the last look, each "path json".
func (u *cloudflareEasel) asked() (out []string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	for i, p := range u.path {
		b, _ := json.Marshal(u.got[i])
		out = append(out, strings.TrimPrefix(p, "/client/v4/accounts/acc7/ai/run/")+" "+string(b))
	}
	u.path, u.got = nil, nil
	return out
}

func cloudflareDrawing(t *testing.T) (*Server, *cloudflareEasel, provider.Provider) {
	t.Helper()
	fresh(t)
	var j bytes.Buffer
	jpeg.Encode(&j, image.NewGray(image.Rect(0, 0, 8, 8)), nil)
	u := &cloudflareEasel{jpeg: j.Bytes()}
	up := httptest.NewServer(u)
	t.Cleanup(up.Close)
	p, err := provider.FromPreset(provider.CloudflarePreset)
	if err != nil {
		t.Fatal(err)
	}
	p.Key, p.Decide = "k", up.URL+"/client/v4"
	p.Chat = up.URL + "/client/v4/accounts/{account_id}/ai/v1"
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	saved, err := provider.Find(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := saved.Fetch(context.Background()); err != nil {
		t.Fatal(err)
	}
	return New(), u, *saved
}

// Workers AI's image models draw (rigentei on X, #6937): each is picked for
// images, not chatted with, and asked at /ai/run with the request its own
// page has: FLUX.1 JSON with no size, FLUX.2 a form, Leonardo's JSON with a
// width and a height. One whose request isn't known isn't offered.
func TestCloudflareDraws(t *testing.T) {
	s, u, p := cloudflareDrawing(t)
	var ids []string
	for _, m := range Drawers(p) {
		ids = append(ids, m.ID)
		if m.Images != strings.Contains(m.ID, "flux-2") {
			t.Errorf("%s takes images: %v", m.ID, m.Images)
		}
	}
	got := strings.Join(ids, " ")
	for _, want := range []string{"flux-1-schnell", "flux-2-dev", "flux-2-klein-4b", "lucid-origin", "phoenix-1.0"} {
		if !strings.Contains(got, want) {
			t.Errorf("%s isn't offered for images: %s", want, got)
		}
	}
	if strings.Contains(got, "new-image-model") || len(ids) != 5 {
		t.Errorf("offered for images: %s", got)
	}
	for _, m := range p.Available() {
		if strings.Contains(m.ID, "flux") || strings.Contains(m.ID, "leonardo") {
			t.Errorf("%s is a chat model", m.ID)
		}
	}
	const flux, leo = "@cf/black-forest-labs/", "@cf/leonardo/"
	for _, c := range []struct{ model, fields, want string }{
		{flux + "flux-1-schnell", `"size":"1536x1024","steps":6`, `{"prompt":"a cat","steps":6}`},
		{flux + "flux-2-dev", `"size":"1536x1024","steps":20,"seed":7`, `{"height":"1024","prompt":"a cat","seed":"7","steps":"20","width":"1536"}`},
		{flux + "flux-2-klein-4b", `"steps":20`, `{"prompt":"a cat"}`},
		{flux + "flux-2-dev", `"size":"4096x2048"`, `{"height":"960","prompt":"a cat","width":"1920"}`},
		{flux + "flux-2-dev", `"size":"16:9"`, `{"height":"576","prompt":"a cat","width":"1024"}`},
		{flux + "flux-2-dev", `"size":"16:9","resolution":"4K"`, `{"height":"1080","prompt":"a cat","width":"1920"}`},
		{leo + "lucid-origin", `"size":"1024x1536","guidance":4.5`, `{"guidance":4.5,"height":1536,"prompt":"a cat","width":1024}`},
		{leo + "lucid-origin", `"size":"auto"`, `{"prompt":"a cat"}`},
		{leo + "phoenix-1.0", `"size":"4096x4096","negative_prompt":"dogs"`, `{"height":2048,"negative_prompt":"dogs","prompt":"a cat","width":2048}`},
	} {
		code, a, raw := postImages(t, s, "/v1/images/generations", "application/json", `{"model":"`+p.ID+`/`+c.model+`","prompt":"a cat",`+c.fields+`}`)
		if asked := u.asked(); code != 200 || len(a.Data) != 1 || len(asked) != 1 || asked[0] != c.model+" "+c.want {
			t.Errorf("%s %s: %d %s\nasked %v\nwant  %s", c.model, c.fields, code, raw, asked, c.want)
			continue
		}
		want := pngBytes
		if strings.Contains(c.model, "phoenix") {
			want = u.jpeg
		}
		if b, _ := base64.StdEncoding.DecodeString(a.Data[0].B64); !bytes.Equal(b, want) {
			t.Errorf("%s drew %q", c.model, b)
		}
	}
	// one image an answer: asked once for each, and with no seed, which
	// would draw one image twice
	code, a, raw := postImages(t, s, "/v1/images/generations", "application/json", `{"model":"`+p.ID+`/`+flux+`flux-1-schnell","prompt":"a cat","n":2}`)
	if asked := u.asked(); code != 200 || len(a.Data) != 2 || len(asked) != 2 {
		t.Errorf("two: %d %s, asked %v", code, raw, asked)
	}
}

// FLUX.2 draws from images as input_image_0 and on, each under 512x512; what
// a model can't take is said before it is asked, and Cloudflare's refusal
// in its own words, with no second try on an API it doesn't have.
func TestCloudflareDrawingFromImages(t *testing.T) {
	s, u, p := cloudflareDrawing(t)
	big := (&picture{Mime: "image/png", Data: pngOf(1500, 1000)}).dataURL()
	small := (&picture{Mime: "image/png", Data: pngOf(300, 200)}).dataURL()
	ask := func(model, prompt string, images ...string) (int, string, []string) {
		b, _ := json.Marshal(map[string]any{"model": p.ID + "/@cf/black-forest-labs/" + model, "prompt": prompt, "images": func() (out []map[string]string) {
			for _, i := range images {
				out = append(out, map[string]string{"image_url": i})
			}
			return
		}()})
		code, _, raw := postImages(t, s, "/v1/images/edits", "application/json", string(b))
		return code, raw, u.asked()
	}
	code, raw, asked := ask("flux-2-klein-4b", "a hat", big, small)
	if want := `flux-2-klein-4b {"height":"688","input_image_0":"png 511x341","input_image_1":"png 300x200","prompt":"a hat","width":"1024"}`; code != 200 || len(asked) != 1 || strings.TrimPrefix(asked[0], "@cf/black-forest-labs/") != want {
		t.Errorf("%d %s\nasked %v\nwant  %s", code, raw, asked, want)
	}
	if code, raw, asked := ask("flux-1-schnell", "a hat", small); code != 400 || !strings.Contains(raw, "FLUX.2") || len(asked) != 0 {
		t.Errorf("flux-1 from an image: %d %s, asked %v", code, raw, asked)
	}
	if code, raw, asked := ask("flux-2-dev", "a hat", small, small, small, small, small); code != 400 || !strings.Contains(raw, "at most 4") || len(asked) != 0 {
		t.Errorf("five images: %d %s, asked %v", code, raw, asked)
	}
	code, _, raw = postImages(t, s, "/v1/images/generations", "application/json", `{"model":"`+p.ID+`/@cf/black-forest-labs/flux-2-dev","prompt":"too much"}`)
	if asked := u.asked(); code != 429 || !strings.Contains(raw, "daily free allocation") || strings.Contains(raw, `\"errors\"`) || len(asked) != 1 {
		t.Errorf("refused: %d %s, asked %v", code, raw, asked)
	}
	code, _, raw = postImages(t, s, "/v1/images/generations", "application/json", `{"model":"`+p.ID+`/@cf/black-forest-labs/flux-1-schnell","prompt":"no such model"}`)
	if asked := u.asked(); code != 404 || !strings.Contains(raw, "No such model or task") || len(asked) != 1 {
		t.Errorf("gone: %d %s, asked %v", code, raw, asked)
	}
	if r := p.TestModels(context.Background(), []string{"@cf/black-forest-labs/flux-2-klein-9b"})[0]; r.OK || !strings.Contains(r.Error, "No such model") || len(u.asked()) != 1 {
		t.Errorf("gone, tested: %+v", r)
	}
	// the editor's test of one asks what a drawing asks
	for _, m := range []string{"@cf/black-forest-labs/flux-2-dev", "@cf/black-forest-labs/flux-1-schnell", "@cf/leonardo/phoenix-1.0"} {
		r := p.TestModels(context.Background(), []string{m})[0]
		if asked := u.asked(); !r.OK || len(asked) != 1 || !strings.HasPrefix(asked[0], m+" ") {
			t.Errorf("%s tested: %+v, asked %v", m, r, asked)
		}
	}
}

// Another vendor's FLUX is asked on its images API, as it was.
func TestCloudflareDrawingIsItsOwn(t *testing.T) {
	const model = "@cf/black-forest-labs/flux-2-dev"
	other := provider.Provider{ID: "other", Chat: "https://relay.example/v1", Key: "k"}
	if takes, url := other.DrawsOnCloudflare(model); takes != "" || url != "" {
		t.Errorf("%s at %s", takes, url)
	}
	if viaFor(other, "black-forest-labs/flux-2-dev") != viaImages || !catalog.ImagesAPI("black-forest-labs/flux-2-dev") {
		t.Error("another vendor's FLUX isn't asked on its images API")
	}
	if m := (provider.Provider{ID: "other", Chat: "https://relay.example/v1", Models: []string{"flux-9-new"}}); len(drawersOf(m)) != 1 {
		t.Errorf("another vendor's image models: %v", drawersOf(m))
	}
}

// A model's name is part of the address Workers AI is asked at, and the
// caller types it: one that goes on past a FLUX.2 model's name, to another
// part of Cloudflare's API, is asked nowhere, whatever the key asking is
// held to.
func TestCloudflareDrawingStaysAtItsModel(t *testing.T) {
	s, u, p := cloudflareDrawing(t)
	const flux = "@cf/black-forest-labs/flux-2-"
	for _, model := range []string{
		flux + "x/../../../../../../../../zones",
		flux + "x/%2e%2e/%2e%2e/@cf/openai/gpt-oss-120b",
		flux + "x%2f..%2f..",
		flux + "dev?to=1",
		flux + "dev#part",
		flux + `dev\..\..`,
		flux + "dev/more",
		flux,
	} {
		b, _ := json.Marshal(map[string]any{"model": p.ID + "/" + model, "prompt": "a cat"})
		code, _, raw := postImages(t, s, "/v1/images/generations", "application/json", string(b))
		if asked := u.asked(); code < 400 || code >= 500 || len(asked) != 0 {
			t.Errorf("%s: %d %s, asked %v", model, code, raw, asked)
		}
		if takes, url := p.DrawsOnCloudflare(model); takes != "" || url != "" {
			t.Errorf("%s is asked as %s at %s", model, takes, url)
		}
	}
	// one newer than magpie knows is still asked
	b, _ := json.Marshal(map[string]any{"model": p.ID + "/" + flux + "pro_1.1", "prompt": "a cat"})
	code, _, raw := postImages(t, s, "/v1/images/generations", "application/json", string(b))
	if asked := u.asked(); code != 200 || len(asked) != 1 || !strings.HasPrefix(asked[0], flux+"pro_1.1 ") {
		t.Errorf("a newer FLUX.2: %d %s, asked %v", code, raw, asked)
	}
}
