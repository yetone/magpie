package gateway

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/draw"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/imgmask"
	"github.com/yetone/magpie/internal/masking"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// An email covered in a picture stays covered when the picture is
// described for a model that can't see: the describer reads the
// placeholder drawn over it, its value is put back in what it says, and
// that went on to the text-only model's vendor as it was.
func TestDescribedImageStaysMasked(t *testing.T) {
	const mail = "li.wei@northwind-labs.io"
	fresh(t)
	m := image.NewRGBA(image.Rect(0, 0, 240, 40))
	draw.Draw(m, m.Rect, image.White, image.Point{}, draw.Src)
	var pb bytes.Buffer
	if err := png.Encode(&pb, m); err != nil {
		t.Fatal(err)
	}
	shot := base64.StdEncoding.EncodeToString(pb.Bytes())
	if err := settings.Save(settings.Settings{Redact: true, RedactPersonal: true, RedactModelOff: true}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(imgmask.SetEngine(mailReader{}))
	// what is drawn over the email: a value has one placeholder
	said, _, err := maskJSONHits(t.Context(), masking.Masker{}, []byte(`{"messages":[{"role":"user","content":"write to `+mail+`"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	drawn := regexp.MustCompile(`\{\{EMAIL_\w+\}\}`).FindString(string(said))
	if drawn == "" {
		t.Fatalf("the email isn't masked: %s", said)
	}

	var mu sync.Mutex
	sent := map[string][]string{}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		model := modelOf(b)
		mu.Lock()
		sent[model] = append(sent[model], string(b))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"id":"x","choices":[{"index":0,"message":{"role":"assistant","content":"A mail to `+drawn+`."},"finish_reason":"stop"}]}`)
	}))
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "probe", Name: "Probe", Chat: up.URL + "/v1", Key: "key", Models: []string{"text", "eye"}}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive("probe", up.URL+"/v1", []catalog.Model{
		{ID: "text", ImageInput: imageInputBool(false)},
		{ID: "eye", Images: true, ImageInput: imageInputBool(true)},
	}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{Name: "Mixed", Members: []string{"probe/text", "probe/eye"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	s := New()
	for _, model := range []string{"probe/text", "group/mixed"} {
		code, body := postAs(t, s, "", `{"model":"`+model+`","messages":[{"role":"user","content":[{"type":"text","text":"read"},{"type":"image_url","image_url":{"url":"data:image/png;base64,`+shot+`"}}]}]}`)
		if code != 200 {
			t.Fatalf("%s: %d %s", model, code, body)
		}
		mu.Lock()
		eye, text := sent["eye"], sent["text"]
		sent["text"] = nil
		mu.Unlock()
		if len(eye) != 1 || strings.Contains(eye[0], shot) {
			t.Fatalf("%s: the describer was sent %d requests, the picture uncovered: %v", model, len(eye), len(eye) > 0 && strings.Contains(eye[0], shot))
		}
		if len(text) != 1 || !strings.Contains(text[0], "describes it for this model") {
			t.Fatalf("%s: the text model was sent %q", model, text)
		}
		if strings.Contains(text[0], mail) || !strings.Contains(text[0], drawn) {
			t.Errorf("%s: the text model was sent the email covered in the picture: %s", model, text[0])
		}
		if !strings.Contains(body, mail) || strings.Contains(body, drawn) {
			t.Errorf("%s: the answer doesn't have the email back: %s", model, body)
		}
	}
}

// A description with a value the user holds requests back for ends the
// request as one in its own words does, for a model and for a group of
// models that can't see: the text-only model's vendor is asked nothing. A
// group with a member that sees the picture itself is answered by it.
func TestDescribedImageHeldBack(t *testing.T) {
	const mail = "li.wei@northwind-labs.io"
	fresh(t)
	m := image.NewRGBA(image.Rect(0, 0, 240, 40))
	var pb bytes.Buffer
	if err := png.Encode(&pb, m); err != nil {
		t.Fatal(err)
	}
	shot := base64.StdEncoding.EncodeToString(pb.Bytes())
	if err := settings.Save(settings.Settings{Redact: true, RedactPersonal: true, RedactModelOff: true, RedactImagesOff: true, RedactActions: map[string]string{"EMAIL": "block"}}); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	sent := map[string]int{}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		sent[modelOf(b)]++
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if bytes.Contains(b, []byte(`"answer me"`)) {
			// group/late's own request, not the ask to describe
			w.WriteHeader(500)
			io.WriteString(w, `{"error":{"message":"down"}}`)
			return
		}
		io.WriteString(w, `{"id":"x","choices":[{"index":0,"message":{"role":"assistant","content":"A mail to `+mail+`."},"finish_reason":"stop"}]}`)
	}))
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "probe", Name: "Probe", Chat: up.URL + "/v1", Key: "key", Models: []string{"text", "text2", "eye"}}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive("probe", up.URL+"/v1", []catalog.Model{
		{ID: "text", ImageInput: imageInputBool(false)},
		{ID: "text2", ImageInput: imageInputBool(false)},
		{ID: "eye", Images: true, ImageInput: imageInputBool(true)},
	}); err != nil {
		t.Fatal(err)
	}
	for name, members := range map[string][]string{
		"Blind": {"probe/text", "probe/text2"},
		"Mixed": {"probe/text", "probe/eye"},
		"Late":  {"probe/eye", "probe/text"}, // the one that sees fails first
	} {
		if err := provider.SaveGroup(provider.Group{Name: name, Members: members, Routing: provider.Ordered}); err != nil {
			t.Fatal(err)
		}
	}
	s := New()
	for model, want := range map[string]int{"probe/text": 400, "group/blind": 400, "group/mixed": 200, "group/late": 400} {
		say := "read"
		if model == "group/late" {
			say = "answer me"
		}
		code, body := postAs(t, s, "", `{"model":"`+model+`","messages":[{"role":"user","content":[{"type":"text","text":"`+say+`"},{"type":"image_url","image_url":{"url":"data:image/png;base64,`+shot+`"}}]}]}`)
		if code != want || want == 400 && (!strings.Contains(body, "EMAIL") || strings.Contains(body, mail)) {
			t.Errorf("%s: %d %s", model, code, body)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if sent["text"]+sent["text2"] != 0 || sent["eye"] == 0 {
		t.Errorf("the vendor was asked %v", sent)
	}
}
