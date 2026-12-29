package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// A provider kept unlisted, unticked for an image model (HiddenDrawers), or
// disabled for that model must not hijack a bare image model name when an open
// provider serves it; explicit provider/model names still reach unlisted and
// unticked providers, and a lone disabled provider still reports 403.
func TestBareDrawingPrefersOpenProviderOverUnlistedHiddenAndDisabled(t *testing.T) {
	for _, mode := range []string{"unlisted", "hidden", "disabled"} {
		t.Run(mode, func(t *testing.T) {
			fresh(t)
			first := drawingRelay(t, "first", "gpt-image-2")
			second := drawingRelay(t, "second", "gpt-image-2")

			p, err := provider.Find("first")
			if err != nil {
				t.Fatal(err)
			}
			switch mode {
			case "unlisted":
				p.Unlisted = true
				if err := provider.Save(*p); err != nil {
					t.Fatal(err)
				}
			case "hidden":
				p.HiddenDrawers = []string{"gpt-image-2"}
				if err := provider.Save(*p); err != nil {
					t.Fatal(err)
				}
			case "disabled":
				if err := provider.DisableModels("first/gpt-image-2"); err != nil {
					t.Fatal(err)
				}
			}

			s := New()
			code, ans, raw := postImages(t, s, "/v1/images/generations", "application/json", `{"model":"gpt-image-2","prompt":"a magpie"}`)
			if code != 200 || ans.Model != "second/gpt-image-2" {
				t.Fatalf("bare model went to %s (%d): %s", ans.Model, code, raw)
			}
			if got := first.got("/v1/images/generations"); len(got) != 0 {
				t.Fatalf("%s provider was asked %d times", mode, len(got))
			}
			if got := second.got("/v1/images/generations"); len(got) != 1 {
				t.Fatalf("open provider was asked %d times, want 1", len(got))
			}

			// Explicit provider/model still reaches an unlisted or unticked
			// provider; a disabled model still refuses with 403.
			code, ans, raw = postImages(t, s, "/v1/images/generations", "application/json", `{"model":"first/gpt-image-2","prompt":"a magpie"}`)
			if mode == "disabled" {
				if code != 403 {
					t.Fatalf("explicit disabled model: got %d, want 403: %s", code, raw)
				}
				// Disabling every open provider still returns 403 on the bare name.
				if err := provider.DisableModels("first/gpt-image-2", "second/gpt-image-2"); err != nil {
					t.Fatal(err)
				}
				code, _, raw = postImages(t, s, "/v1/images/generations", "application/json", `{"model":"gpt-image-2","prompt":"a magpie"}`)
				if code != 403 {
					t.Fatalf("bare model with every provider disabled: got %d, want 403: %s", code, raw)
				}
				return
			}
			if code != 200 || ans.Model != "first/gpt-image-2" {
				t.Fatalf("explicit %s provider/model: %d %s", mode, code, raw)
			}
		})
	}
}

// A routing group matching a bare image model name takes precedence over an
// earlier standalone provider serving the same bare name.
func TestBareDrawingPrefersMatchingRoutingGroup(t *testing.T) {
	fresh(t)
	first := drawingRelay(t, "first", "gpt-image-2")
	second := drawingRelay(t, "second", "gpt-image-2")

	if err := provider.SaveGroup(provider.Group{
		ID:      "gpt-image-2",
		Name:    "gpt-image-2",
		Members: []string{"second/gpt-image-2"},
		Routing: provider.Ordered,
	}); err != nil {
		t.Fatal(err)
	}

	s := New()
	code, ans, raw := postImages(t, s, "/v1/images/generations", "application/json", `{"model":"gpt-image-2","prompt":"a magpie"}`)
	if code != 200 || ans.Model != "second/gpt-image-2" {
		t.Fatalf("bare model missed matching routing group: %d %s", code, raw)
	}
	if got := first.got("/v1/images/generations"); len(got) != 0 {
		t.Fatalf("non-group provider was asked %d times", len(got))
	}
	if got := second.got("/v1/images/generations"); len(got) != 1 {
		t.Fatalf("group member was asked %d times, want 1", len(got))
	}
}

// An unlisted or unticked provider listing an exact image id must not beat an
// open provider that serves the same family under a namespaced list entry.
func TestBareDrawingPrefersOpenFamilyMatchOverUnlistedExact(t *testing.T) {
	fresh(t)
	unlisted := drawingRelay(t, "unlisted-exact", "gpt-image-2")
	p, err := provider.Find("unlisted-exact")
	if err != nil {
		t.Fatal(err)
	}
	p.Unlisted = true
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}

	// Open Responses-capable relay whose live list uses a namespaced GPT Image id.
	var openHits atomic.Int32
	openSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		openHits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"created":1,"data":[{"b64_json":"iVBORw0KGgo="}]}`)
	}))
	t.Cleanup(openSrv.Close)
	if err := provider.Save(provider.Provider{
		ID:        "open-family",
		Name:      "Open Family",
		Responses: openSrv.URL + "/v1",
		Key:       "k",
	}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive("open-family", openSrv.URL+"/v1", []catalog.Model{
		{ID: "openai/gpt-image-2", Draws: true},
	}); err != nil {
		t.Fatal(err)
	}

	s := New()
	code, ans, raw := postImages(t, s, "/v1/images/generations", "application/json", `{"model":"gpt-image-2","prompt":"a magpie"}`)
	if code != 200 || ans.Model != "open-family/openai/gpt-image-2" {
		t.Fatalf("bare family model went to %s (%d): %s", ans.Model, code, raw)
	}
	if got := unlisted.got("/v1/images/generations"); len(got) != 0 {
		t.Fatalf("unlisted provider was asked %d times", len(got))
	}
	if openHits.Load() != 1 {
		t.Fatalf("open family provider hits = %d, want 1", openHits.Load())
	}
}

// Bare video requests skip unlisted and unticked (HiddenVideomakers) providers
// in favor of an open provider, and honor a matching user routing group first.
func TestBareVideoPrefersOpenProviderAndMatchingGroup(t *testing.T) {
	fresh(t)
	var unlistedHits, hiddenHits atomic.Int32
	makeStub := func(counter *atomic.Int32) *httptest.Server {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.Method == http.MethodGet && r.URL.Path == "/v1/models" {
				io.WriteString(w, `{"object":"list","data":[{"id":"vid-1","object":"model","kind":"video"}]}`)
				return
			}
			counter.Add(1)
			io.WriteString(w, `{"id":"job-1","object":"video","model":"vid-1","status":"in_progress"}`)
		}))
		t.Cleanup(srv.Close)
		return srv
	}
	unlistedSrv := makeStub(&unlistedHits)
	hiddenSrv := makeStub(&hiddenHits)
	openSrv := newOpenAIVideos(t)

	saveFetched(t, provider.Provider{ID: "reel-unlisted", Name: "Reel Unlisted", Chat: unlistedSrv.URL + "/v1", Key: "k1", Unlisted: true})
	saveFetched(t, provider.Provider{ID: "reel-hidden", Name: "Reel Hidden", Chat: hiddenSrv.URL + "/v1", Key: "k2", HiddenVideomakers: []string{"vid-1"}})
	saveFetched(t, provider.Provider{ID: "studio", Name: "Studio", Chat: openSrv.URL + "/v1", Key: "k3"})

	h := New().Handler()
	code, obj, raw := asKey(t, h, "", http.MethodPost, "/v1/videos", `{"model":"vid-1","prompt":"a cat","seconds":4}`)
	if code != 200 || obj["model"] != "studio/vid-1" {
		t.Fatalf("bare video went to %v (%d): %s", obj["model"], code, raw)
	}
	if unlistedHits.Load() != 0 || hiddenHits.Load() != 0 {
		t.Fatalf("unlisted=%d hidden=%d, want 0", unlistedHits.Load(), hiddenHits.Load())
	}

	// Explicit routing group matching the bare name wins over standalone providers.
	if err := provider.SaveGroup(provider.Group{
		ID:      "vid-1",
		Name:    "vid-1",
		Members: []string{"reel-hidden/vid-1"},
		Routing: provider.Ordered,
	}); err != nil {
		t.Fatal(err)
	}
	code, obj, raw = asKey(t, h, "", http.MethodPost, "/v1/videos", `{"model":"vid-1","prompt":"a cat","seconds":4}`)
	if code != 200 || obj["model"] != "reel-hidden/vid-1" {
		t.Fatalf("bare video missed matching routing group: %d %s", code, raw)
	}
	if hiddenHits.Load() != 1 {
		t.Fatalf("group member hits = %d, want 1", hiddenHits.Load())
	}
}

// Bare retrieval/embedding requests skip unlisted and unticked (HiddenAPIModels)
// providers in favor of an open provider, keep explicit provider/model working,
// and honor a matching user routing group first.
func TestBareRetrievalPrefersOpenProviderAndMatchingGroup(t *testing.T) {
	fresh(t)
	var unlistedHits, hiddenHits, openHits atomic.Int32
	makeEmbed := func(tag string, counter *atomic.Int32) *httptest.Server {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if strings.HasSuffix(r.URL.Path, "/embeddings") {
				counter.Add(1)
				io.WriteString(w, `{"object":"list","data":[{"object":"embedding","index":0,"embedding":[0.1]}],"model":"`+tag+`","usage":{"prompt_tokens":1,"total_tokens":1}}`)
				return
			}
			io.WriteString(w, `{"object":"list","data":[{"id":"chat-x","object":"model"},{"id":"embed-1","object":"model"}]}`)
		}))
		t.Cleanup(srv.Close)
		return srv
	}
	unlistedSrv := makeEmbed("from-unlisted", &unlistedHits)
	hiddenSrv := makeEmbed("from-hidden", &hiddenHits)
	openSrv := makeEmbed("from-open", &openHits)

	saveFetched(t, provider.Provider{ID: "emb-unlisted", Name: "Unlisted", Chat: unlistedSrv.URL + "/v1", Key: "k1", Models: []string{"chat-x"}, Unlisted: true})
	saveFetched(t, provider.Provider{ID: "emb-hidden", Name: "Hidden", Chat: hiddenSrv.URL + "/v1", Key: "k2", Models: []string{"chat-x"}, HiddenAPIModels: []string{"embed-1"}})
	saveFetched(t, provider.Provider{ID: "emb-open", Name: "Open", Chat: openSrv.URL + "/v1", Key: "k3", Models: []string{"chat-x"}})

	s := New()
	code, raw := postRetrieval(t, s, "/v1/embeddings", `{"model":"embed-1","input":"hi"}`)
	if code != 200 || !strings.Contains(raw, `"from-open"`) {
		t.Fatalf("bare embedding went elsewhere: %d %s", code, raw)
	}
	if unlistedHits.Load() != 0 || hiddenHits.Load() != 0 || openHits.Load() != 1 {
		t.Fatalf("hits unlisted=%d hidden=%d open=%d", unlistedHits.Load(), hiddenHits.Load(), openHits.Load())
	}

	// Explicit provider/model still reaches the unticked provider.
	code, raw = postRetrieval(t, s, "/v1/embeddings", `{"model":"emb-hidden/embed-1","input":"hi"}`)
	if code != 200 || !strings.Contains(raw, `"from-hidden"`) {
		t.Fatalf("explicit hidden embedding: %d %s", code, raw)
	}

	// Matching user routing group wins for the bare name, and skips leading
	// chat members in a mixed group.
	chatSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		io.WriteString(w, `{"error":"chat member should not be asked for embeddings"}`)
	}))
	t.Cleanup(chatSrv.Close)
	if err := provider.Save(provider.Provider{ID: "talk", Name: "Talk", Chat: chatSrv.URL + "/v1", Key: "k4", Models: []string{"chat-only"}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{
		ID:      "embed-1",
		Name:    "embed-1",
		Members: []string{"talk/chat-only", "emb-unlisted/embed-1"},
		Routing: provider.Ordered,
	}); err != nil {
		t.Fatal(err)
	}
	code, raw = postRetrieval(t, s, "/v1/embeddings", `{"model":"embed-1","input":"hi"}`)
	if code != 200 || !strings.Contains(raw, `"from-unlisted"`) {
		t.Fatalf("bare embedding missed matching group: %d %s", code, raw)
	}
	if unlistedHits.Load() != 1 {
		t.Fatalf("group member hits = %d, want 1", unlistedHits.Load())
	}
}

// An auto-discovered chat group (g.Auto == true) must not bypass Unlisted or
// HiddenDrawers filtering for a bare image request.
func TestBareDrawingIgnoresAutoChatGroupWithUnlistedMember(t *testing.T) {
	fresh(t)
	first := drawingRelay(t, "first", "gpt-image-2")
	second := drawingRelay(t, "second", "gpt-image-2")

	// Put the image id in both providers' chat Models so autoGroups creates
	// auto-gpt-image-2, while marking first Unlisted.
	p1, err := provider.Find("first")
	if err != nil {
		t.Fatal(err)
	}
	p1.Models = append(p1.Models, "gpt-image-2")
	p1.Unlisted = true
	if err := provider.Save(*p1); err != nil {
		t.Fatal(err)
	}
	p2, err := provider.Find("second")
	if err != nil {
		t.Fatal(err)
	}
	p2.Models = append(p2.Models, "gpt-image-2")
	if err := provider.Save(*p2); err != nil {
		t.Fatal(err)
	}

	s := New()
	code, ans, raw := postImages(t, s, "/v1/images/generations", "application/json", `{"model":"gpt-image-2","prompt":"a magpie"}`)
	if code != 200 || ans.Model != "second/gpt-image-2" {
		t.Fatalf("auto chat group hijacked bare image: %d %s", code, raw)
	}
	if got := first.got("/v1/images/generations"); len(got) != 0 {
		t.Fatalf("unlisted provider in auto group was asked %d times", len(got))
	}
	if got := second.got("/v1/images/generations"); len(got) != 1 {
		t.Fatalf("open provider was asked %d times, want 1", len(got))
	}
}

// Covers Select none (ServesNone) open retrieval providers competing against an
// unlisted provider that lists the id in Models, and the disabled + unlisted +
// open combination where idOff must not block the remaining open provider.
func TestBareRetrievalSelectNoneAndDisabledInteraction(t *testing.T) {
	t.Run("select-none-beats-unlisted-chat-entry", func(t *testing.T) {
		fresh(t)
		var unlistedHits, selectNoneHits atomic.Int32
		makeEmbed := func(tag string, counter *atomic.Int32) *httptest.Server {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if strings.HasSuffix(r.URL.Path, "/embeddings") {
					counter.Add(1)
					io.WriteString(w, `{"object":"list","data":[{"object":"embedding","index":0,"embedding":[0.2]}],"model":"`+tag+`","usage":{"prompt_tokens":1,"total_tokens":1}}`)
					return
				}
				io.WriteString(w, `{"object":"list","data":[{"id":"embed-1","object":"model"}]}`)
			}))
			t.Cleanup(srv.Close)
			return srv
		}
		unlistedSrv := makeEmbed("from-unlisted", &unlistedHits)
		selectNoneSrv := makeEmbed("from-select-none", &selectNoneHits)

		saveFetched(t, provider.Provider{ID: "emb-unlisted", Name: "Unlisted", Chat: unlistedSrv.URL + "/v1", Key: "k1", Models: []string{"embed-1"}, Unlisted: true})
		saveFetched(t, provider.Provider{ID: "emb-none", Name: "Select None", Chat: selectNoneSrv.URL + "/v1", Key: "k2", NoModels: true})

		s := New()
		code, raw := postRetrieval(t, s, "/v1/embeddings", `{"model":"embed-1","input":"hi"}`)
		if code != 200 || !strings.Contains(raw, `"from-select-none"`) {
			t.Fatalf("bare embedding hijacked by unlisted provider: %d %s", code, raw)
		}
		if unlistedHits.Load() != 0 || selectNoneHits.Load() != 1 {
			t.Fatalf("hits unlisted=%d selectNone=%d", unlistedHits.Load(), selectNoneHits.Load())
		}
	})

	t.Run("disabled-plus-unlisted-still-reaches-open", func(t *testing.T) {
		fresh(t)
		var disabledHits, unlistedHits, openHits atomic.Int32
		makeEmbed := func(tag string, counter *atomic.Int32) *httptest.Server {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if strings.HasSuffix(r.URL.Path, "/embeddings") {
					counter.Add(1)
					io.WriteString(w, `{"object":"list","data":[{"object":"embedding","index":0,"embedding":[0.3]}],"model":"`+tag+`","usage":{"prompt_tokens":1,"total_tokens":1}}`)
					return
				}
				io.WriteString(w, `{"object":"list","data":[{"id":"chat-x","object":"model"},{"id":"embed-1","object":"model"}]}`)
			}))
			t.Cleanup(srv.Close)
			return srv
		}
		disabledSrv := makeEmbed("from-disabled", &disabledHits)
		unlistedSrv := makeEmbed("from-unlisted", &unlistedHits)
		openSrv := makeEmbed("from-open", &openHits)

		saveFetched(t, provider.Provider{ID: "emb-disabled", Name: "Disabled", Chat: disabledSrv.URL + "/v1", Key: "k1", Models: []string{"chat-x", "embed-1"}})
		saveFetched(t, provider.Provider{ID: "emb-unlisted", Name: "Unlisted", Chat: unlistedSrv.URL + "/v1", Key: "k2", Models: []string{"chat-x"}, Unlisted: true})
		saveFetched(t, provider.Provider{ID: "emb-open", Name: "Open", Chat: openSrv.URL + "/v1", Key: "k3", Models: []string{"chat-x"}})

		if err := provider.DisableModels("emb-disabled/embed-1"); err != nil {
			t.Fatal(err)
		}
		s := New()
		code, raw := postRetrieval(t, s, "/v1/embeddings", `{"model":"embed-1","input":"hi"}`)
		if code != 200 || !strings.Contains(raw, `"from-open"`) {
			t.Fatalf("disabled + unlisted blocked open provider: %d %s", code, raw)
		}
		if disabledHits.Load() != 0 || unlistedHits.Load() != 0 || openHits.Load() != 1 {
			t.Fatalf("hits disabled=%d unlisted=%d open=%d", disabledHits.Load(), unlistedHits.Load(), openHits.Load())
		}
	})
}

// The name an auto group goes by still fails over inside it: those as open
// as the first take the call after it, an unlisted one doesn't.
func TestBareDrawingFailsOverToOpenMembersOnly(t *testing.T) {
	fresh(t)
	var asked atomic.Int32
	broke := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(502)
		io.WriteString(w, `{"error":{"message":"upstream error: bad gateway","type":"upstream_error"}}`)
	}))
	t.Cleanup(broke.Close)
	const id = "gpt-image-2.5-flare"
	if err := provider.Save(provider.Provider{ID: "broke", Name: "broke", Chat: broke.URL + "/v1", Key: "k", Models: []string{id}}); err != nil {
		t.Fatal(err)
	}
	relay := func(name string, unlisted bool) *easel {
		e := drawingRelay(t, name, id)
		p, err := provider.Find(name)
		if err != nil {
			t.Fatal(err)
		}
		p.Models, p.Unlisted = append(p.Models, id), unlisted
		if err := provider.Save(*p); err != nil {
			t.Fatal(err)
		}
		return e
	}
	kept := relay("kept", true)
	ask := func() (int, string, string) {
		code, ans, raw := postImages(t, New(), "/v1/images/generations", "application/json", `{"model":"`+id+`","prompt":"a magpie"}`)
		return code, ans.Model, raw
	}
	if code, model, raw := ask(); code == 200 || asked.Load() == 0 {
		t.Fatalf("with only an unlisted one beside it: %d %s, the open one asked %d times: %s", code, model, asked.Load(), raw)
	}
	if n := len(kept.got("/v1/images/generations")); n != 0 {
		t.Fatalf("the unlisted provider was asked %d times", n)
	}
	relay("open", false)
	if code, model, raw := ask(); code != 200 || model != "open/"+id {
		t.Fatalf("the open member after the failed one didn't draw: %d %s %s", code, model, raw)
	}
	if n := len(kept.got("/v1/images/generations")); n != 0 {
		t.Fatalf("the unlisted provider was asked %d times", n)
	}
}

// An embedding or speech model typed in by hand on an open provider, whose own list
// doesn't name it, is still that provider's: an unlisted one whose list does
// name it doesn't take the bare name. A video model by hand is none magpie
// can film with, so the unlisted one that can keeps it.
func TestBareMediaTypedOnOpenProviderBeforeUnlisted(t *testing.T) {
	for _, tc := range []struct {
		name, model, listed, path, body, reply string
		open, kept                             int32
	}{
		{"video", "vid-h", `{"id":"vid-h","object":"model","kind":"video"}`, "/v1/videos",
			`{"model":"vid-h","prompt":"a cat","seconds":4}`, `{"id":"job-1","object":"video","model":"vid-h","status":"in_progress"}`, 0, 1},
		{"embedding", "embed-h", `{"id":"embed-h","object":"model"}`, "/v1/embeddings",
			`{"model":"embed-h","input":"hi"}`, `{"object":"list","data":[{"object":"embedding","index":0,"embedding":[0.1]}],"model":"embed-h","usage":{"prompt_tokens":1,"total_tokens":1}}`, 1, 0},
		{"speech", "tts-1-h", `{"id":"tts-1-h","object":"model"}`, "/v1/audio/speech",
			`{"model":"tts-1-h","input":"hi","voice":"alloy"}`, `{"audio":"x"}`, 1, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fresh(t)
			relay := func(models string) (string, *atomic.Int32) {
				hits := new(atomic.Int32)
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					if r.Method == http.MethodGet {
						io.WriteString(w, `{"object":"list","data":[`+models+`]}`)
						return
					}
					hits.Add(1)
					io.WriteString(w, tc.reply)
				}))
				t.Cleanup(srv.Close)
				return srv.URL + "/v1", hits
			}
			chat := `{"id":"chat-x","object":"model"}`
			kept, keptHits := relay(chat + "," + tc.listed)
			open, openHits := relay(chat)
			saveFetched(t, provider.Provider{ID: "kept", Name: "Kept", Chat: kept, Key: "k1", Models: []string{"chat-x"}, Unlisted: true})
			saveFetched(t, provider.Provider{ID: "open", Name: "Open", Chat: open, Key: "k2", Models: []string{"chat-x", tc.model}})
			code, _, raw := asKey(t, New().Handler(), "", http.MethodPost, tc.path, tc.body)
			if code != 200 || openHits.Load() != tc.open || keptHits.Load() != tc.kept {
				t.Fatalf("%d, the open provider asked %d times, the unlisted one %d: %s", code, openHits.Load(), keptHits.Load(), raw)
			}
		})
	}
}
