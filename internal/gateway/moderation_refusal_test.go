package gateway

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// moderatedSaid is the vendor's message in #11111 (tianxia3111), word for
// word: a relay's 400 for its image content moderation, which ended an
// image group at its first member.
const moderatedSaid = "image content moderation rejected (policy violation 1/15)"

// moderated is that 400's body, its message the reporter's.
const moderated = `{"error":{"message":"` + moderatedSaid + `","type":"invalid_request_error"}}`

// openAIModerated is OpenAI's images API refusing a prompt to its
// moderation (gpt-image-1's moderation_blocked).
const openAIModerated = `{"error":{"code":"moderation_blocked","message":"Your request was rejected by the safety system. If you believe this is an error, contact us at help.openai.com and include the request ID req_0b9f.","param":null,"type":"image_generation_user_error"}}`

// A moderation refusal is told from a malformed request by what the
// vendor said of it: its error object's code (policyRefusal), or its
// message's words of moderation refusing the content (moderationSaid),
// never words it quotes or a ruling on the account. A 400 for a bad
// field names neither.
func TestModerationRefusalToldFromAMalformedRequest(t *testing.T) {
	for _, c := range []struct {
		name, msg string
		refused   bool
	}{
		{"#11111's relay", moderatedSaid, true},
		{"OpenAI's moderation_blocked", "Your request was rejected by the safety system. If you believe this is an error, contact us at help.openai.com and include the request ID req_0b9f.", true},
		{"DALL·E's content_policy_violation", "Your request was rejected as a result of our safety system. Your prompt may contain text that is not allowed by our safety system.", true},
		{"Azure's", "Your task failed as a result of our safety system.", true},
		{"content filters", "This request has been blocked by our content filters.", true},
		{"DashScope's DataInspectionFailed", "Input data may contain inappropriate content.", true},
		{"Ark's sensitive input", "The request failed because the input text may contain sensitive information. Request id: 0217", true},
		{"a Chinese relay's", "图片审核不通过，请修改提示词后重试", true},
		{"content review", "内容审核未通过", true},
		{"an invalid size", "Invalid size '13x13'. Supported sizes are 1024x1024, 1024x1536, 1536x1024, and auto.", false},
		{"OpenAI's moderation parameter", "Invalid value: 'strict'. Supported values are: 'low' and 'auto'.", false},
		{"an unknown parameter", "Unknown parameter: 'moderation_level'.", false},
		{"no prompt", "prompt is required", false},
		{"quoting the words", `Invalid parameter: stop must not contain "image content moderation rejected"`, false},
		{"quoting them in backticks", "Invalid parameter: `content moderation rejected` is not a style", false},
		{"the account suspended", "Your account has been suspended for repeated content policy violations.", false},
		{"real-name review", "实名认证审核未通过", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := moderationSaid(c.msg); got != c.refused {
				t.Fatalf("moderationSaid(%q) = %v, want %v", c.msg, got, c.refused)
			}
			err := fmt.Errorf("relay.example: 400 Bad Request: %s", c.msg)
			if got := mediaRefused(400, err); got != c.refused {
				t.Fatalf("mediaRefused = %v, want %v", got, c.refused)
			}
			body := `{"error":{"message":` + fmt.Sprintf("%q", c.msg) + `,"type":"invalid_request_error"}}`
			if _, got := policyRefusal([]byte(body)); got != c.refused {
				t.Fatalf("policyRefusal(%s) = %v, want %v", body, got, c.refused)
			}
			if c.refused && failure(400, []byte(c.msg)) == failQuota {
				t.Fatalf("read as out of quota, which rests a drawing's account (restDrawer)")
			}
		})
	}
	// a code that says it, with words that don't: the error the send keeps
	if _, ok := policyRefusal([]byte(openAIModerated)); !ok {
		t.Fatal("OpenAI's moderation_blocked isn't a refusal")
	}
	if !mediaRefused(400, mediaRefusal{errors.New("relay.example: 400 Bad Request: Request id: req_0b9f")}) {
		t.Fatal("a refusal its code told (mediaRefusal) isn't one")
	}
	if mediaRefused(200, nil) || mediaRefused(400, errors.New("relay.example: 400 Bad Request: prompt is required")) {
		t.Fatal("no refusal read as one")
	}
}

// moderatingDrawer is an images API that answers every request with the
// status and body set, counting them.
type moderatingDrawer struct {
	mu     sync.Mutex
	status int
	said   string
	asked  int
}

func (m *moderatingDrawer) set(status int, said string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.status, m.said = status, said
}

func (m *moderatingDrawer) n() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.asked
}

func (m *moderatingDrawer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	io.Copy(io.Discard, r.Body)
	m.mu.Lock()
	m.asked++
	code, body := m.status, m.said
	m.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	io.WriteString(w, body)
}

// #11111 (tianxia3111; 7up6666 on X): an image group's first member's
// relay refusing the prompt to its moderation with a 400 goes to the
// next member, which draws it, for generations and edits alike; the
// first is asked once, its try is told as refused, and it rests for
// nothing: the next drawing it would take goes to it first again. Every
// member refusing answers the last one's refusal, naming the first's.
func TestImageGroupModerationRefusalGoesOn(t *testing.T) {
	for _, body := range []string{moderated, openAIModerated} {
		t.Run(body[:40], func(t *testing.T) {
			s, e := easeled(t)
			mod := &moderatingDrawer{status: 400, said: body}
			up := httptest.NewServer(mod)
			t.Cleanup(up.Close)
			if err := provider.Save(provider.Provider{ID: "provider-a", Name: "Provider A", Chat: up.URL + "/v1", Key: "ka", Models: []string{"gpt-image-1"}}); err != nil {
				t.Fatal(err)
			}
			if err := provider.SaveGroup(provider.Group{ID: "image-group", Name: "image-group", Members: []string{"provider-a/gpt-image-1", "art/gpt-image-1"}}); err != nil {
				t.Fatal(err)
			}
			for i, ask := range []struct{ path, body string }{
				{"/v1/images/generations", `{"model":"group/image-group","prompt":"a magpie","size":"1024x1024"}`},
				{"/v1/images/edits", `{"model":"group/image-group","prompt":"bluer","images":[{"image_url":"data:image/png;base64,iVBORw0KGgo="}]}`},
			} {
				code, a, raw := postImages(t, s, ask.path, "application/json", ask.body)
				if code != 200 || len(a.Data) != 1 || a.Model != "art/gpt-image-1" {
					t.Fatalf("%s: the group's second member didn't draw: %d %s", ask.path, code, raw)
				}
				if n := len(e.got(ask.path)); n != 1 {
					t.Fatalf("%s: the second member was asked %d times", ask.path, n)
				}
				if n := mod.n(); n != i+1 {
					t.Fatalf("%s: the first member was asked %d times in all, want %d", ask.path, n, i+1)
				}
				if c := s.Recent()[0]; c.Provider != "art" || c.Status != 200 || !strings.Contains(c.Fallback, "provider-a/gpt-image-1") || !strings.Contains(c.Fallback, "400") {
					t.Fatalf("%s: call recorded as %+v", ask.path, c)
				}
				r := lastRoute(s)
				if len(r.Tries) != 2 || r.Tries[0].ID != "provider-a" || r.Tries[0].Status != 400 || r.Tries[0].Fail != failRefused || r.Tries[0].Rest != nil || r.Tries[1].Fail != "" {
					t.Fatalf("%s: tries %+v", ask.path, r.Tries)
				}
			}
			if s.resting("provider-a") {
				t.Fatal("the moderation refusal set the first member aside")
			}
			// it rests for nothing: the next drawing goes to it first
			mod.set(200, `{"created":1,"data":[{"b64_json":"`+base64.StdEncoding.EncodeToString(pngBytes)+`"}]}`)
			if code, a, raw := postImages(t, s, "/v1/images/generations", "application/json", `{"model":"group/image-group","prompt":"a cat"}`); code != 200 || a.Model != "provider-a/gpt-image-1" {
				t.Fatalf("after its refusal the first member isn't asked first: %d %s", code, raw)
			}

			// every member refusing: the last one's refusal, the first's named
			mod.set(400, body)
			if err := provider.Save(provider.Provider{ID: "provider-b", Name: "Provider B", Chat: up.URL + "/v1", Key: "kb", Models: []string{"image-2.6"}}); err != nil {
				t.Fatal(err)
			}
			if err := provider.SaveGroup(provider.Group{ID: "strict", Name: "strict", Members: []string{"provider-a/gpt-image-1", "provider-b/image-2.6"}}); err != nil {
				t.Fatal(err)
			}
			before := mod.n()
			code, _, raw := postImages(t, s, "/v1/images/generations", "application/json", `{"model":"group/strict","prompt":"a magpie"}`)
			if code != 400 || mod.n()-before != 2 || !strings.Contains(raw, "tried first: provider-a/gpt-image-1") {
				t.Fatalf("every member refusing: %d after %d asks: %s", code, mod.n()-before, raw)
			}
			if strings.Contains(body, moderatedSaid) && strings.Count(raw, moderatedSaid) < 2 || !strings.Contains(body, moderatedSaid) && !strings.Contains(raw, "safety system") {
				t.Fatalf("the refusal isn't told: %s", raw)
			}
		})
	}
}

// A moderation refusal answered 403 is the content's too: the member's
// other key, at the same vendor, isn't asked it, the next member is, and
// neither key rests.
func TestModerationRefusalAsksNoOtherKeyOfTheVendor(t *testing.T) {
	s, e := easeled(t)
	mod := &moderatingDrawer{status: 403, said: moderated}
	up := httptest.NewServer(mod)
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "provider-a", Name: "Provider A", Chat: up.URL + "/v1", Key: "ka1", Keys: []provider.KeyAccount{{Key: "ka2"}}, Models: []string{"gpt-image-1"}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{ID: "image-group", Name: "image-group", Members: []string{"provider-a/gpt-image-1", "art/gpt-image-1"}}); err != nil {
		t.Fatal(err)
	}
	code, a, raw := postImages(t, s, "/v1/images/generations", "application/json", `{"model":"group/image-group","prompt":"a magpie"}`)
	if code != 200 || a.Model != "art/gpt-image-1" || mod.n() != 1 || len(e.got("/v1/images/generations")) != 1 {
		t.Fatalf("%d, the vendor asked %d times: %s", code, mod.n(), raw)
	}
	if s.resting("provider-a") || s.resting("provider-a#"+provider.KeyID("ka1")) {
		t.Fatal("a key rested for the content's refusal")
	}
}

// A malformed drawing still ends the group at its first member: a 400 for
// a bad field, one quoting moderation words, and OpenAI's own moderation
// parameter given a bad value.
func TestImageGroupMalformedRequestStillStops(t *testing.T) {
	for _, body := range []string{
		`{"error":{"message":"Invalid value: 'strict'. Supported values are: 'low' and 'auto'.","type":"invalid_request_error","param":"moderation","code":"invalid_value"}}`,
		`{"error":{"message":"Invalid parameter: style must not be \"image content moderation rejected\"","type":"invalid_request_error","param":"style"}}`,
	} {
		s, e := easeled(t)
		mod := &moderatingDrawer{status: 400, said: body}
		up := httptest.NewServer(mod)
		t.Cleanup(up.Close)
		if err := provider.Save(provider.Provider{ID: "provider-a", Name: "Provider A", Chat: up.URL + "/v1", Key: "ka", Models: []string{"gpt-image-1"}}); err != nil {
			t.Fatal(err)
		}
		if err := provider.SaveGroup(provider.Group{ID: "image-group", Name: "image-group", Members: []string{"provider-a/gpt-image-1", "art/gpt-image-1"}}); err != nil {
			t.Fatal(err)
		}
		code, _, raw := postImages(t, s, "/v1/images/generations", "application/json", `{"model":"group/image-group","prompt":"a magpie"}`)
		if code != 400 || mod.n() != 1 || len(e.got("/v1/images/generations")) != 0 {
			t.Fatalf("%s: %d, first asked %d, second %d: %s", body, code, mod.n(), len(e.got("/v1/images/generations")), raw)
		}
		if r := lastRoute(s); len(r.Tries) != 1 || r.Tries[0].Fail == failRefused {
			t.Fatalf("tries %+v", r.Tries)
		}
	}
}

// A video started on a group goes on the same way when its first member's
// vendor refuses the prompt to its moderation, by its words or by its
// code alone.
func TestVideoGroupModerationRefusalGoesOn(t *testing.T) {
	for _, said := range []string{
		moderated,
		`{"error":{"code":"InputTextSensitiveContentDetected","message":"Request id: 021733","param":"","type":"BadRequest"}}`,
	} {
		t.Run(said[:30], func(t *testing.T) {
			fresh(t)
			var started atomic.Int32
			strict := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.Method == "GET" && r.URL.Path == "/v1/models" {
					io.WriteString(w, `{"object":"list","data":[{"id":"vid-1","object":"model","kind":"video"}]}`)
					return
				}
				started.Add(1)
				w.WriteHeader(400)
				io.WriteString(w, said)
			}))
			t.Cleanup(strict.Close)
			saveFetched(t, provider.Provider{ID: "reel-a", Name: "Reel A", Chat: strict.URL + "/v1", Key: "sk-a"})
			up := newOpenAIVideos(t)
			saveFetched(t, provider.Provider{ID: "studio", Name: "Studio", Chat: up.URL + "/v1", Key: "sk-studio"})
			if err := provider.SaveGroup(provider.Group{ID: "reels", Name: "reels", Members: []string{"reel-a/vid-1", "studio/vid-1"}, Routing: "order"}); err != nil {
				t.Fatal(err)
			}
			h := New().Handler()
			code, obj, raw := asKey(t, h, "", "POST", "/v1/videos", `{"model":"group/reels","prompt":"a cat on a fence","seconds":4}`)
			if id, _ := obj["id"].(string); code != 200 || !strings.HasPrefix(id, "video_studio.") || obj["model"] != "studio/vid-1" {
				t.Fatalf("the group's second member didn't start it: %d %s", code, raw)
			}
			if n := started.Load(); n != 1 {
				t.Fatalf("the first member was asked %d times", n)
			}
		})
	}
}

// A chat to a group goes on past the first member's moderation refusal on
// every client protocol, whole and streamed, as a coded refusal does
// (#248): the first is asked once, its try refused, resting nobody.
func TestModerationRefusalFailsOverEveryRoute(t *testing.T) {
	for _, body := range []string{moderated, openAIModerated} {
		for _, ask := range senseTimeAsks {
			t.Run(body[:30]+"/"+ask.name, func(t *testing.T) {
				s, first, other := senseTimeGroup(t, http.StatusBadRequest, "application/json", body)
				code, got := sendTo(s, ask.path, ask.body)
				if code != http.StatusOK || !strings.Contains(got, "hello") || first.Load() != 1 || other.Load() != 1 {
					t.Fatalf("status %d (first %d, other %d): %s", code, first.Load(), other.Load(), got)
				}
				route := lastRoute(s)
				if len(route.Tries) != 2 || route.Tries[0].Fail != failRefused || route.Tries[0].Rest != nil {
					t.Fatalf("tries: %+v", route.Tries)
				}
				if s.resting("raccoon") {
					t.Fatal("the moderation refusal set the first member aside")
				}
			})
		}
	}
}

// A System One decision group goes on past a member's moderation refusal
// too, and it rests for nothing.
func TestDecisionGroupModerationRefusalGoesOn(t *testing.T) {
	fresh(t)
	var refused atomic.Int32
	strict := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		refused.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(400)
		io.WriteString(w, moderated)
	}))
	defer strict.Close()
	f := &decideFleet{status: map[string]int{}}
	b := f.serve()
	defer b.Close()
	for _, p := range []provider.Provider{
		{ID: "ja", Name: "JA", Key: "ka", Decide: strict.URL + "/v1"},
		{ID: "jb", Name: "JB", Key: "kb", Decide: b.URL + "/v1"},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.SaveGroup(provider.Group{ID: "jevs", Name: "Jevs", Members: []string{"ja/jev-latest", "jb/jev-latest"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	s := New()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/v1/systemone", strings.NewReader(`{"model":"group/jevs","state":{"message":"hi"},"questions":{"intent":{"type":"choice"}}}`))
	req.Header.Set("Authorization", "Bearer magpie")
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"choice":"bug"`) || refused.Load() != 1 {
		t.Fatalf("%d (first asked %d): %s", rec.Code, refused.Load(), rec.Body)
	}
	if got := strings.Join(f.took(), ","); got != "kb" {
		t.Fatalf("asked %s, want kb", got)
	}
	r := lastRoute(s)
	if len(r.Tries) != 2 || r.Tries[0].Rest != nil {
		t.Fatalf("tries %+v", r.Tries)
	}
}
