package gateway

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// mediaVendors serves the providers x and y, each with one chat model and
// one model of every media kind on keys of its own, and says which of them
// was asked, one letter a request. With oneProvider the two are the keys of
// one provider, x.
func mediaVendors(t *testing.T, oneProvider bool) (*Server, func() string) {
	t.Helper()
	fresh(t)
	forgetSpeeds()
	var mu sync.Mutex
	var asked strings.Builder
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "application/json")
		path := r.URL.Path
		if r.Method != http.MethodPost {
			w.WriteHeader(404)
			return
		}
		mu.Lock()
		asked.WriteString(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer key-"))
		mu.Unlock()
		switch path {
		case "/v1/embeddings":
			io.WriteString(w, `{"object":"list","data":[{"object":"embedding","index":0,"embedding":[0.1,-0.2]}],"usage":{"prompt_tokens":5,"total_tokens":5}}`)
		case "/v1/rerank":
			io.WriteString(w, `{"results":[{"index":0,"relevance_score":0.9}]}`)
		case "/v1/audio/speech":
			w.Header().Set("Content-Type", "audio/mpeg")
			w.Write([]byte("ID3\x04\x00 fake mp3"))
		case "/v1/audio/transcriptions":
			io.WriteString(w, `{"text":"Hello","usage":{"type":"duration","seconds":90}}`)
		case "/v1/videos":
			io.WriteString(w, `{"id":"v1","object":"video","status":"queued","progress":0,"model":"vid-1","seconds":"4"}`)
		case "/v1/images/generations":
			io.WriteString(w, `{"created":1,"data":[{"b64_json":"iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=="}]}`)
		case "/v1/chat/completions":
			io.WriteString(w, `{"id":"c","object":"chat.completion","model":"chat","choices":[{"index":0,"message":{"role":"assistant","content":"hi"},"finish_reason":"stop"}],"usage":{"prompt_tokens":4000,"completion_tokens":10,"total_tokens":4010}}`)
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(up.Close)
	ps := []provider.Provider{
		{ID: "x", Name: "X", Chat: up.URL + "/v1", Key: "key-x", Models: []string{"chat"}},
		{ID: "y", Name: "Y", Chat: up.URL + "/v1", Key: "key-y", Models: []string{"chat"}},
	}
	if oneProvider {
		ps = ps[:1]
		ps[0].Keys = []provider.KeyAccount{{Key: "key-y"}}
	}
	for _, p := range ps {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
		if err := catalog.SaveLive(p.ID, up.URL+"/v1", []catalog.Model{{ID: "chat"},
			{ID: "embed-1", Serves: catalog.ServesEmbedding}, {ID: "rerank-1", Serves: catalog.ServesRerank},
			{ID: "tts-1", Serves: catalog.ServesSpeech}, {ID: "whisper-1", Serves: catalog.ServesTranscription},
			{ID: "vid-1", Films: true}, {ID: "gpt-image-1", Draws: true}}); err != nil {
			t.Fatal(err)
		}
	}
	return New(), func() string {
		mu.Lock()
		defer mu.Unlock()
		s := asked.String()
		asked.Reset()
		return s
	}
}

var mediaKindModels = []string{"embed-1", "rerank-1", "tts-1", "whisper-1", "vid-1", "gpt-image-1"}

// mediaChats numbers the chats askMedia sends.
var mediaChats atomic.Int64

// askMedia asks at for one answer of the API model is of.
func askMedia(t *testing.T, s *Server, model, at string) {
	t.Helper()
	code, raw := 0, ""
	switch model {
	case "embed-1":
		code, raw = postRetrieval(t, s, "/v1/embeddings", `{"model":"`+at+`","input":"hi"}`)
	case "rerank-1":
		code, raw = postRetrieval(t, s, "/v1/rerank", `{"model":"`+at+`","query":"q","documents":["a"]}`)
	case "tts-1":
		var b []byte
		code, _, b = postSpeech(t, s, "/v1/audio/speech", `{"model":"`+at+`","input":"hello","voice":"alloy"}`)
		raw = string(b)
	case "whisper-1":
		body, ctype := audioFormBody(t, "model", at)
		code, _, raw = postAudio(t, s, "/v1/audio/transcriptions", ctype, body)
	case "vid-1":
		var b []byte
		code, _, b = asKey(t, s.Handler(), "", "POST", "/v1/videos", `{"model":"`+at+`","prompt":"a cat"}`)
		raw = string(b)
	case "gpt-image-1":
		code, _, raw = postImages(t, s, "/v1/images/generations", "application/json", `{"model":"`+at+`","prompt":"a cat"}`)
	case "chat":
		// words of its own each time: the same again are the same
		// conversation, which stays where its prompt is cached (affine)
		code, raw = postAs(t, s, "", fmt.Sprintf(`{"model":%q,"messages":[{"role":"user","content":"hi %d"}]}`, at, mediaChats.Add(1)))
	}
	if code != 200 {
		t.Fatalf("%s: %d %s", model, code, raw)
	}
}

// Least used first spreads images, videos, speech, transcriptions,
// embeddings and rerank over a group's members, and over a provider's keys,
// by the requests each answered lately: they tell no tokens, so the first
// took every one. Speed first keeps the list's order for them: nothing
// times them, and one in five went to another to be measured, which it
// never was (cheez_ai on X).
func TestMediaRequestsAreSpreadByCount(t *testing.T) {
	for _, m := range mediaKindModels {
		for _, c := range []struct{ routing, want string }{
			{provider.LeastUsed, "xyxyxyxyxy"},
			{provider.Fastest, "xxxxxxxxxx"},
			{provider.Ordered, "xxxxxxxxxx"},
		} {
			t.Run(m+"/group/"+c.routing, func(t *testing.T) {
				s, asked := mediaVendors(t, false)
				if err := provider.SaveGroup(provider.Group{ID: "g", Name: "g", Members: []string{"x/" + m, "y/" + m}, Routing: c.routing}); err != nil {
					t.Fatal(err)
				}
				for range 10 {
					askMedia(t, s, m, "group/g")
				}
				if got := asked(); got != c.want {
					t.Errorf("asked %s, want %s", got, c.want)
				}
			})
			t.Run(m+"/keys/"+c.routing, func(t *testing.T) {
				s, asked := mediaVendors(t, true)
				if err := provider.SetRouting("x", c.routing); err != nil {
					t.Fatal(err)
				}
				for range 10 {
					askMedia(t, s, m, "x/"+m)
				}
				if got := asked(); got != c.want {
					t.Errorf("asked %s, want %s", got, c.want)
				}
			})
		}
	}
}

// The count is of media requests alone, and a chat's tokens are of chats:
// neither moves the other's order. The editor's preview shows a media
// group's count, and never moves it.
func TestMediaRequestsAreCountedApartFromChats(t *testing.T) {
	s, asked := mediaVendors(t, false)
	for _, g := range []provider.Group{
		{ID: "talk", Name: "talk", Members: []string{"x/chat", "y/chat"}, Routing: provider.LeastUsed},
		{ID: "say", Name: "say", Members: []string{"x/tts-1", "y/tts-1"}, Routing: provider.LeastUsed},
		{ID: "mixed", Name: "mixed", Members: []string{"x/tts-1", "y/chat"}, Routing: provider.LeastUsed},
		{ID: "fastsay", Name: "fastsay", Members: []string{"x/tts-1", "y/tts-1"}, Routing: provider.Fastest},
	} {
		if err := provider.SaveGroup(g); err != nil {
			t.Fatal(err)
		}
	}
	calls := func(w Weighed) float64 {
		if w.Calls == nil {
			return -1 // not told
		}
		return *w.Calls
	}
	preview := func(id string) GroupPlan {
		g, _, ok := provider.FindGroup("group/" + id)
		if !ok {
			t.Fatal("no group " + id)
		}
		return PlanGroup(g)
	}
	askMedia(t, s, "tts-1", "x/tts-1")
	askMedia(t, s, "tts-1", "x/tts-1")
	asked()
	// none is a count too: it is why y goes first
	if got := preview("say"); len(got.Rows) != 2 || got.Rows[0].Provider != "y" || calls(got.Rows[0].Weighed) != 0 || calls(got.Rows[1].Weighed) < 1.9 {
		t.Errorf("the preview is %+v, want y with no request lately, then x with two", got)
	}
	askMedia(t, s, "chat", "group/talk")
	if got := asked(); got != "x" {
		t.Errorf("two clips of speech moved a chat to %s, want x, the first listed", got)
	}
	// 4010 tokens are x's now
	askMedia(t, s, "tts-1", "y/tts-1")
	asked()
	if got := preview("say"); !got.Media || len(got.Rows) != 2 || got.Rows[0].Provider != "y" || calls(got.Rows[0].Weighed) < 0.9 || calls(got.Rows[1].Weighed) < 1.9 || got.Rows[0].Tokens != 0 || got.Rows[1].Tokens != 0 {
		t.Errorf("the preview is %+v, want y with one request lately, then x with two", got)
	}
	if got := preview("say"); calls(got.Rows[0].Weighed) > 1 || calls(got.Rows[1].Weighed) > 2 {
		t.Errorf("a preview was counted: %+v", got)
	}
	if got := preview("talk"); got.Media || len(got.Rows) != 2 || got.Rows[0].Provider != "y" || got.Rows[1].Tokens < 4000 || got.Rows[0].Calls != nil || got.Rows[1].Calls != nil {
		t.Errorf("a chat group's preview is %+v, want y, then x with its tokens", got)
	}
	// one member that chats makes it a group chats go to
	if got := preview("mixed"); got.Media || len(got.Rows) == 0 || got.Rows[0].Calls != nil {
		t.Errorf("a preview of a group with a chat model is %+v, want a chat's", got)
	}
	// a preview of Speed first is in the list's order every time
	var rows []string
	for range 6 {
		rows = append(rows, preview("fastsay").Rows[0].Provider)
	}
	if slices.Contains(rows, "y") {
		t.Errorf("the previews start with %v, want x each", rows)
	}
	askMedia(t, s, "tts-1", "group/say")
	if got := asked(); got != "y" {
		t.Errorf("the next clip went to %s, want y, with fewer", got)
	}
	askMedia(t, s, "chat", "group/talk")
	if got := asked(); got != "y" {
		t.Errorf("the next chat went to %s, want y, with fewer tokens", got)
	}
}

// An account whose allowance is known and has room goes before those told
// apart by their count alone, and one running low after them, as the
// editor's words over the preview say.
func TestMediaLeastUsedPutsAKnownAllowanceFirst(t *testing.T) {
	fresh(t)
	old := allowances
	t.Cleanup(func() { allowances = old })
	soon := time.Now().Add(time.Hour)
	allowances = func(string) map[string]provider.Allowance {
		return map[string]provider.Allowance{"roomy": {{Used: 40, Resets: soon}}, "low": {{Used: 95, Resets: soon}}}
	}
	acct := func(user string) candidate {
		return candidate{p: provider.Provider{ID: user, Account: &provider.Account{Agent: "plugin:relay", User: user}}, model: "draw-1", rest: user + "#" + user, media: true}
	}
	key := func(id string) candidate {
		return candidate{p: provider.Provider{ID: id, Key: "key-" + id}, model: "draw-1", rest: id, media: true}
	}
	cs := []candidate{acct("low"), key("a"), key("b"), acct("roomy")}
	for _, n := range []int{1, 1, 1, 3, 3} { // a three requests, roomy two
		servedMedia(&cs[n])
	}
	got, _ := weigh(provider.Provider{ID: "group/draw", Routing: provider.LeastUsed}, cs, "draw-1", provider.Chat)
	var ids []string
	for _, c := range got {
		ids = append(ids, c.p.ID)
	}
	if want := []string{"roomy", "b", "a", "low"}; !slices.Equal(ids, want) {
		t.Errorf("went %v, want %v", ids, want)
	}
}
