package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// catpawImageRefusal is the CatPaw plugin's own 400 for a request carrying
// an image (catpaw 0.2.8, index.mjs): its conversation prompt is text, so
// it refuses rather than drop the picture.
const catpawImageRefusal = `{"error":{"message":"this provider cannot take images through the text-only conversation prompt (refused rather than silently dropped)"}}`

// blindUp is a member that takes text only, as CatPaw's: every request
// carrying an image is turned away with refusal (catpawImageRefusal unless
// set), anything else answered with its name. What it is sent is kept.
type blindUp struct {
	name    string
	refusal string
	sees    bool
	mu      sync.Mutex
	bodies  []string
}

func (u *blindUp) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	u.mu.Lock()
	u.bodies = append(u.bodies, string(body))
	u.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if !u.sees && strings.Contains(string(body), "data:image/") {
		w.WriteHeader(400)
		io.WriteString(w, cmpOr(u.refusal, catpawImageRefusal))
		return
	}
	if strings.Contains(string(body), `"stream":true`) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, `data: {"id":"x","choices":[{"index":0,"delta":{"role":"assistant","content":"from `+u.name+`"}}]}`+"\n\n")
		io.WriteString(w, `data: {"id":"x","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`+"\n\n")
		io.WriteString(w, "data: [DONE]\n\n")
		return
	}
	io.WriteString(w, `{"id":"x","choices":[{"index":0,"message":{"role":"assistant","content":"from `+u.name+`"},"finish_reason":"stop"}]}`)
}

func (u *blindUp) sent() []string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([]string(nil), u.bodies...)
}

// textOnlyFirst is aaron0x10's group: a text-only member first, whose list
// says nothing of images (a plugin's model that gives no modalities, as
// CatPaw's) or, listedSees, says it sees (models.dev's word for its id),
// then a member that sees. Image recognition is off: nothing describes.
func textOnlyFirst(t *testing.T, listedSees bool) (s *Server, tp, vp *blindUp) {
	t.Helper()
	fresh(t)
	noVision(t)
	tp, vp = &blindUp{name: "tp"}, &blindUp{name: "vp", sees: true}
	st, sv := httptest.NewServer(tp), httptest.NewServer(vp)
	t.Cleanup(st.Close)
	t.Cleanup(sv.Close)
	save := func(p provider.Provider, ms []catalog.Model) {
		t.Helper()
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
		if err := catalog.SaveLive(p.ID, p.Chat, ms); err != nil {
			t.Fatal(err)
		}
	}
	save(provider.Provider{ID: "tp", Name: "TP", Chat: st.URL + "/v1", Key: "k", Models: []string{"tm"}},
		[]catalog.Model{{ID: "tm", Images: listedSees}})
	save(provider.Provider{ID: "vp", Name: "VP", Chat: sv.URL + "/v1", Key: "k", Models: []string{"vm"}},
		[]catalog.Model{{ID: "vm", Images: true, ImageInput: imageInputBool(true)}})
	if err := provider.SaveGroup(provider.Group{ID: "g", Name: "G", Members: []string{"tp/tm", "vp/vm"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	return New(), tp, vp
}

// codexScreenshot is a Codex turn on the Responses API whose last item is
// a tool's screenshot: the image is the tool's, not the user's.
func codexScreenshot(model string) string {
	return `{"model":"` + model + `","stream":true,"input":[` +
		`{"role":"user","content":[{"type":"input_text","text":"open the page and look"}]},` +
		`{"type":"function_call","call_id":"c1","name":"screenshot","arguments":"{}"},` +
		`{"type":"function_call_output","call_id":"c1","output":[{"type":"input_image","image_url":"data:image/png;base64,aGVsbG8="}]}],` +
		`"tools":[{"type":"function","name":"screenshot","parameters":{"type":"object","properties":{}}}]}`
}

// codexImage is a Codex turn with the user's own image.
func codexImage(model string) string {
	return `{"model":"` + model + `","stream":true,"input":[{"role":"user","content":[{"type":"input_text","text":"read"},{"type":"input_image","image_url":"data:image/png;base64,aGVsbG8="}]}]}`
}

func blindAsk(s *Server, path, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", path, strings.NewReader(body)))
	return rec
}

// A member magpie took for one that sees (its id's models.dev entry) and
// that turns the user's image away with nothing to describe it, as CatPaw
// does, is passed for the group's next member, which sees: the turn is not
// ended at its 400 (aaron0x10 on X). It doesn't rest: the next turn
// without an image is its own again. With the refusal known, a later
// image goes to the member that sees without asking it.
func TestGroupMemberThatRefusesAnImageGoesToTheNext(t *testing.T) {
	s, tp, vp := textOnlyFirst(t, true)
	rec := blindAsk(s, "/v1/responses", codexImage("group/g"))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "from vp") {
		t.Fatalf("an image the first member refused: %d %s (tp %d, vp %d)", rec.Code, rec.Body.String(), len(tp.sent()), len(vp.sent()))
	}
	if tries := lastRoute(s).Tries; len(tries) != 2 || tries[0].Rest != nil && tries[0].Rest.By != "off" {
		t.Fatalf("the member that refused the image rested: %+v", tries)
	}
	rec = blindAsk(s, "/v1/chat/completions", `{"model":"group/g","messages":[{"role":"user","content":"hi"}]}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "from tp") {
		t.Fatalf("a text turn after the refusal: %d %s", rec.Code, rec.Body.String())
	}
	n := len(tp.sent())
	rec = blindAsk(s, "/v1/responses", codexImage("group/g"))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "from vp") {
		t.Fatalf("a second image: %d %s", rec.Code, rec.Body.String())
	}
	if len(tp.sent()) != n {
		t.Fatalf("the member known to refuse images was sent one again: %s", tp.sent()[n])
	}
}

// A Codex session's screenshots are its tool's, which a text-only member
// is given omitted, as one whose list says so is (TestTextOnlyModelOmits
// ToolImages). A member whose list said nothing, and turned the screenshot
// away, is asked again at once with it omitted, keeping its place in the
// group; and from then on it is sent the turn without its images at once.
// Before, the 400 ended every turn of the session (aaron0x10 on X).
func TestTextOnlyMemberGivenScreenshotsOmitted(t *testing.T) {
	for _, asked := range []string{"group/g", "tp/tm"} {
		t.Run(asked, func(t *testing.T) {
			s, tp, vp := textOnlyFirst(t, false)
			for turn := range 2 {
				rec := blindAsk(s, "/v1/responses", codexScreenshot(asked))
				if rec.Code != 200 || !strings.Contains(rec.Body.String(), "from tp") {
					t.Fatalf("turn %d: %d %s", turn, rec.Code, rec.Body.String())
				}
			}
			if n := len(vp.sent()); n != 0 {
				t.Fatalf("the member that sees was asked %d times", n)
			}
			got := tp.sent()
			// the screenshot, refused; then omitted, on both turns
			if len(got) != 3 {
				t.Fatalf("the text-only member was asked %d times, want 3: %q", len(got), got)
			}
			for _, b := range got[1:] {
				if strings.Contains(b, "aGVsbG8=") || !strings.Contains(b, "Image omitted") {
					t.Fatalf("sent with the screenshot: %s", b)
				}
			}
		})
	}
}

// With no member known to see, a new image goes to one magpie knows
// nothing of (#756). When that one turns it away, it ends the turn with
// the vendor's words and doesn't rest: the text turns after are its own.
// It has said it can't see, so the next image is turned away by magpie,
// with what to do, without asking it again.
func TestLoneTextOnlyMemberRefusingAnImageDoesntRest(t *testing.T) {
	s, tp, _ := textOnlyFirst(t, false)
	if err := provider.SaveGroup(provider.Group{ID: "g", Name: "G", Members: []string{"tp/tm"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	rec := blindAsk(s, "/v1/responses", codexImage("group/g"))
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "cannot take images") || len(tp.sent()) != 1 {
		t.Fatalf("the image: %d %s (tp %d)", rec.Code, rec.Body.String(), len(tp.sent()))
	}
	if tries := lastRoute(s).Tries; len(tries) != 1 || tries[0].Rest != nil && tries[0].Rest.By != "off" {
		t.Fatalf("the member that refused the image rested: %+v", tries)
	}
	rec = blindAsk(s, "/v1/responses", codexImage("group/g"))
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "does not support image input") || len(tp.sent()) != 1 {
		t.Fatalf("a second image: %d %s (tp asked %d times)", rec.Code, rec.Body.String(), len(tp.sent()))
	}
}

// aaron0x10's case through a plugin, as CatPaw's: its model gives no
// modalities, so magpie knows nothing of it from the plugin, and
// models.dev says a model of its id sees. A user's image it turns away is
// sent to the group's member that sees; a screenshot in a tool's output is
// then sent to it omitted.
func TestPluginMemberThatCantSeeImages(t *testing.T) {
	tp := &blindUp{name: "plugin"}
	pid := besideFake(t, "catpawish", tp)
	noVision(t)
	if err := os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(catalog.CachePath(), []byte(`{"moonshotai":{"models":{"fake-1":{"id":"fake-1","modalities":{"input":["text","image"]}}}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	vp := &blindUp{name: "vp", sees: true}
	sv := httptest.NewServer(vp)
	t.Cleanup(sv.Close)
	if err := provider.Save(provider.Provider{ID: "vp", Name: "VP", Chat: sv.URL + "/v1", Key: "k", Models: []string{"vm"}}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive("vp", sv.URL+"/v1", []catalog.Model{{ID: "vm", Images: true, ImageInput: imageInputBool(true)}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{ID: "g", Name: "G", Members: []string{pid + "/fake-1", "vp/vm"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	s := New()
	if in := membersImageInput([]provider.Member{{Provider: mustFind(t, pid), Model: "fake-1"}}); in != nil || s.blindTo(pid, "fake-1", in) {
		t.Fatalf("the plugin's model is not one magpie takes to see: said %v, blind %v", in, s.blindTo(pid, "fake-1", in))
	}
	rec := blindAsk(s, "/v1/responses", codexImage("group/g"))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "from vp") || len(tp.sent()) != 1 {
		t.Fatalf("the user's image: %d %s (plugin %d, vp %d)", rec.Code, rec.Body.String(), len(tp.sent()), len(vp.sent()))
	}
	// the screenshot goes to it omitted, up front, its place kept
	rec = blindAsk(s, "/v1/responses", codexScreenshot("group/g"))
	if got := tp.sent(); rec.Code != 200 || !strings.Contains(rec.Body.String(), "from plugin") || len(vp.sent()) != 1 || len(got) != 2 || strings.Contains(got[1], "aGVsbG8=") {
		t.Fatalf("a screenshot: %d %s (plugin %d, vp %d)", rec.Code, rec.Body.String(), len(got), len(vp.sent()))
	}
}

// A 400 about the request itself still ends the group at the member that
// gave it, image or none: only a refusal of the image moves on, and only
// when the try carried one.
func TestImageRefusalMovesOnOnlyForAnImage(t *testing.T) {
	for _, tc := range []struct{ name, refusal, body string }{
		{"a bad request with an image", `{"error":{"message":"messages: field required"}}`, codexImage("group/g")},
		{"an image refusal's words with no image", catpawImageRefusal, `{"model":"group/g","messages":[{"role":"user","content":"data:image/ is how it starts"}]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, tp, vp := textOnlyFirst(t, true)
			tp.refusal = tc.refusal
			path := "/v1/responses"
			if strings.Contains(tc.body, `"messages"`) {
				path = "/v1/chat/completions"
			}
			rec := blindAsk(s, path, tc.body)
			if rec.Code != 400 || len(vp.sent()) != 0 || len(tp.sent()) != 1 {
				t.Fatalf("%d %s (tp %d, vp %d): want the 400, the next member not asked", rec.Code, rec.Body.String(), len(tp.sent()), len(vp.sent()))
			}
		})
	}
}

func TestCatPawRefusalIsAnImageRefused(t *testing.T) {
	if !imageRefused(400, []byte(catpawImageRefusal)) {
		t.Fatal("CatPaw's refusal is not read as an image refused")
	}
}
