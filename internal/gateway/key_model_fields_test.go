package gateway

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
)

// heldPlan is a provider plan with the models m1, m3 and evil, on every
// API the gateway speaks, and three gateway keys: one held to m1 and m3,
// one to all of plan's, one to nothing.
func heldPlan(t *testing.T, reply string) (*fake, []string) {
	t.Helper()
	fresh(t)
	f := &fake{t: t, ctype: "application/json", reply: reply}
	up := httptest.NewServer(f)
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "plan", Name: "Plan", Key: "k", Models: []string{"m1", "m3", "evil"},
		Chat: up.URL + "/v1", Responses: up.URL + "/v1", Anthropic: up.URL}); err != nil {
		t.Fatal(err)
	}
	keys, secrets := newCaller(t, "Held", "Plan", "Free")
	for i, models := range [][]string{{"plan/m1", "plan/m3"}, {"plan/*"}} {
		if _, err := access.Update("models-key", access.Change{Key: keys[i].ID, Models: models}); err != nil {
			t.Fatal(err)
		}
	}
	return f, secrets
}

func askWith(h http.Handler, secret, path, ctype, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", path, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+secret)
	r.Header.Set("Content-Type", ctype)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

const heldReply = `{"id":"x","object":"response","status":"completed","type":"message","role":"assistant","content":[{"type":"text","text":"ok"}],"output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}],"choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{}}`

// A key held to some models names no other to the vendor, in whatever
// field: the vendor would run it on the user's account.
func TestHeldKeyNamesNoOtherModel(t *testing.T) {
	const (
		chat = "/v1/chat/completions"
		msgs = "/v1/messages"
		resp = "/v1/responses"
	)
	fn := `{"type":"function","function":{"name":"pick","parameters":{"type":"object","properties":{"model":{"type":"string","enum":["evil-word"]}}}}}`
	for _, c := range []struct {
		name, path, fields string
		kept               []string // in the vendor's body, as written
		gone               []string // besides "evil"
	}{
		{"models", chat, `"models":["plan-x","evil","m3"]`, []string{`"models":["m3"]`}, []string{"plan-x"}},
		{"models alone", chat, `"models":["evil"]`, nil, []string{`"models"`}},
		{"models, another case", chat, `"Models":["evil"]`, nil, nil},
		{"models, escaped", chat, `"model\u0073":["evi\u006c"]`, nil, []string{"model\\u0073"}},
		{"models, a long s", chat, `"modelſ":["evil"]`, nil, nil},
		{"fallbacks", msgs, `"fallbacks":[{"model":"evil"},{"model":"m3","max_tokens":5}]`, []string{`"fallbacks":[{"model":"m3","max_tokens":5}]`}, nil},
		{"the vendor's own fallback", msgs, `"fallbacks":"default"`, nil, []string{`"default"`}},
		{"litellm", chat, `"fallbacks":[{"m1":["evil"]}],"context_window_fallbacks":[{"m1":["evil"]}]`, nil, nil},
		{"preset", chat, `"preset":"evil"`, nil, []string{"preset"}},
		{"vercel", chat, `"providerOptions":{"gateway":{"order":["azure"],"models":["evil"]}}`, []string{`"providerOptions":{"gateway":{"order":["azure"]}}`}, nil},
		{"extra_body", chat, `"extra_body":{"model":"evil","top_k":3,"models":["evil"]}`, []string{`"extra_body":{"top_k":3}`}, nil},
		{"a field nobody knows", chat, `"router":{"judge-model":"evil","panelModels":["evil","m1"],"on":true}`, []string{`"router":{"panelModels":["m1"],"on":true}`}, nil},
		{"an allow list", chat, `"plugins":[{"id":"auto-router","allowed_models":["m*"]},{"id":"web"}]`, []string{`"plugins":[{"id":"auto-router","allowed_models":["m*"]},{"id":"web"}]`}, nil},
		{"fusion plugin", chat, `"plugins":[{"id":"fusion"},{"id":"web"}]`, []string{`"plugins":[{"id":"web"}]`}, []string{"fusion"}},
		{"fusion's panel", chat, `"plugins":[{"id":"fusion","analysis_models":["m1","evil"]}]`, nil, []string{"fusion"}},
		{"a panel of the key's", chat, `"plugins":[{"id":"fusion","analysis_models":["m1","m3"]}]`, []string{`{"id":"fusion","analysis_models":["m1","m3"]}`}, nil},
		{"advisor tool", chat, `"tools":[` + fn + `,{"type":"openrouter:advisor","parameters":{"model":"evil"}}],"tool_choice":{"type":"openrouter:advisor"}`, []string{fn}, []string{"openrouter", "tool_choice"}},
		{"an advisor of any model", chat, `"tools":[{"type":"openrouter:advisor"}]`, []string{`{"type":"openrouter:advisor","parameters":{"model":"m1"}}`}, nil},
		{"a type twice", chat, `"tools":[{"type":"function","type":"openrouter:advisor","parameters":{"model":"evil"}}],"tool_choice":"required"`, nil, []string{"openrouter", "tool_choice", `"tools"`}},
		{"a subagent's own tools", chat, `"tools":[{"type":"openrouter:subagent","parameters":{"model":"m3","tools":[{"type":"openrouter:image_generation"},{"type":"openrouter:web_search"}]}}]`,
			[]string{`{"type":"openrouter:subagent","parameters":{"model":"m3","tools":[{"type":"openrouter:web_search"}]}}`}, nil},
		{"fusion tool", resp, `"tools":[{"type":"openrouter:fusion","parameters":{"model":"m1"}},{"type":"function","name":"look","parameters":{}}]`, []string{`"name":"look"`}, []string{"fusion"}},
		{"image tool", resp, `"tools":[{"type":"image_generation","model":"evil","size":"auto"}]`, []string{`"type":"image_generation"`, `"size":"auto"`}, nil},
		{"tools given on the way", resp, `"input":[{"type":"message","role":"user","content":"hi"},{"type":"additional_tools","tools":[{"type":"openrouter:advisor","parameters":{"model":"evil"}}]}]`, nil, []string{"openrouter"}},
		{"advisor on messages", msgs, `"tools":[{"type":"advi\u0073or_20260301","name":"advisor","Model":"m1","model":"evil"}]`, nil, []string{"or_20260301"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, secrets := heldPlan(t, heldReply)
			body := `{"model":"plan/m1","max_tokens":10,"messages":[{"role":"user","content":"hi, models"}],` + c.fields + `}`
			if c.path == resp {
				body = `{"model":"plan/m1","store":false,` + c.fields + `}`
				if !strings.Contains(c.fields, `"input"`) {
					body = `{"model":"plan/m1","store":false,"input":"hi",` + c.fields + `}`
				}
			}
			w := askWith(New().Handler(), secrets[0], c.path, "application/json", body)
			if w.Code != 200 || f.calls == 0 {
				t.Fatalf("%d %s, asked %d times", w.Code, w.Body, f.calls)
			}
			if !json.Valid(f.got) || bytes.Count(f.got, []byte(`"model":"m1"`)) == 0 {
				t.Fatalf("sent %s", f.got)
			}
			left := strings.ReplaceAll(string(f.got), "evil-word", "")
			for _, no := range append([]string{"evi"}, c.gone...) {
				if strings.Contains(left, no) {
					t.Errorf("the vendor was told %s: %s", no, f.got)
				}
			}
			for _, yes := range c.kept {
				if !strings.Contains(string(f.got), yes) {
					t.Errorf("the vendor wasn't sent %s: %s", yes, f.got)
				}
			}
		})
	}
}

// What names no other model, and what a key that isn't held to some of a
// provider's models sends, goes as it came.
func TestUnheldFieldsGoAsTheyCame(t *testing.T) {
	const other = `"models":["evil", "m3"],"provider":{"order":["a"], "allow_fallbacks":true},"preset":"p"`
	const own = `"models":["m1", "m3"],"provider":{"order":["a"], "allow_fallbacks":true},"response_format":{"type":"json_schema","json_schema":{"name":"n","schema":{"type":"object","properties":{"model":{"const":"evil"}}}}}`
	for _, c := range []struct {
		name, fields string
		key          int
	}{{"held, its own", own, 0}, {"held to the provider", other, 1}, {"free", other, 2}} {
		f, secrets := heldPlan(t, heldReply)
		body := `{"model":"plan/m1","messages":[{"role":"user","content":"hi"}],` + c.fields + `}`
		if w := askWith(New().Handler(), secrets[c.key], "/v1/chat/completions", "application/json", body); w.Code != 200 {
			t.Fatalf("%s: %d %s", c.name, w.Code, w.Body)
		}
		if !strings.Contains(string(f.got), c.fields) {
			t.Errorf("%s: sent %s", c.name, f.got)
		}
	}
}

// A model named twice, or as "Model", is one model to the vendor: the one
// the key was asked about. A long body too, which is read another way.
func TestOneModelIsSent(t *testing.T) {
	long := strings.Repeat("a long word ", validMemoMin/8)
	for _, text := range []string{"hi", long} {
		msgs := `"messages":[{"role":"user","content":"` + text + `"}]`
		for _, c := range []struct{ name, body string }{
			{"twice", `{"model":"evil",` + msgs + `,"model":"plan/m1"}`},
			{"another case first", `{"Model":"evil",` + msgs + `,"model":"plan/m1"}`},
			{"another case last", `{"model":"evil",` + msgs + `,"MODEL":"plan/m1"}`},
			{"escaped", `{"mod\u0065l":"evil",` + msgs + `,"model":"plan/m1"}`},
		} {
			f, secrets := heldPlan(t, heldReply)
			h := New().Handler()
			for i := range secrets {
				if w := askWith(h, secrets[i], "/v1/chat/completions", "application/json", c.body); w.Code != 200 {
					t.Fatalf("%s: %d %s", c.name, w.Code, w.Body)
				}
				var n int
				eachMember(trimJSON(f.got), func(key, val []byte) bool {
					if jsonFieldIs(key, "MODEL") {
						n++
						if string(key) != `"model"` || string(val) != `"m1"` {
							t.Errorf("%s: the vendor was sent %s: %s", c.name, key, val)
						}
					}
					return true
				})
				if n != 1 {
					t.Errorf("%s: the vendor was sent %d models", c.name, n)
				}
			}
		}
	}
	// the other fields as well, each byte of what is left as it came
	for in, want := range map[string]string{
		`{"a": 1, "b":[ 2 ],"a":{"x":1,"x":2}}`: `{"b":[ 2 ],"a":{"x":1,"x":2}}`,
		`{"a": 1, "A":2}`:                       `{"a": 1, "A":2}`,
		` {"model" : "m"} `:                     ` {"model" : "m"} `,
		`{"a":1,"a":2`:                          `{"a":1,"a":2`,
		`[{"a":1,"a":2}]`:                       `[{"a":1,"a":2}]`,
	} {
		if got := string(onceNamed([]byte(in))); got != want {
			t.Errorf("%s: %s, not %s", in, got, want)
		}
	}
	var many, once strings.Builder
	for i := range 80 {
		k, _ := json.Marshal(i % 40)
		many.WriteString(`,"k` + string(k) + `":` + string(k))
		if i >= 40 {
			once.WriteString(`,"k` + string(k) + `":` + string(k))
		}
	}
	if got := string(onceNamed([]byte("{" + many.String()[1:] + "}"))); got != "{"+once.String()[1:]+"}" {
		t.Errorf("many names: %s", got)
	}
}

// The routes beside a chat are held the same: a token count, embeddings, a
// transcription's form.
func TestHeldKeyNamesNoOtherModelBesideAChat(t *testing.T) {
	t.Run("count_tokens", func(t *testing.T) {
		f, secrets := heldPlan(t, `{"input_tokens":3}`)
		askWith(New().Handler(), secrets[0], "/v1/messages/count_tokens", "application/json", `{"model":"plan/m1","messages":[{"role":"user","content":"hi"}],"fallbacks":[{"model":"evil"}]}`)
		if f.calls == 0 || strings.Contains(string(f.got), "evil") {
			t.Fatalf("asked %d times, sent %s", f.calls, f.got)
		}
	})
	t.Run("embeddings", func(t *testing.T) {
		f, secrets := heldPlan(t, `{"data":[{"embedding":[0.5]}],"usage":{}}`)
		w := askWith(New().Handler(), secrets[0], "/v1/embeddings", "application/json", `{"model":"plan/m1","input":"hi","fallbacks":["evil"],"models":["evil","m3"]}`)
		if w.Code != 200 || strings.Contains(string(f.got), "evil") || !strings.Contains(string(f.got), `"models":["m3"]`) {
			t.Fatalf("%d %s, sent %s", w.Code, w.Body, f.got)
		}
	})
	for name, parts := range map[string][][2]string{
		"two models":           {{`form-data; name="model"`, "evil"}, {`form-data; name="model"`, "m1"}},
		"a file named model":   {{`form-data; name="model"; filename="m"`, "evil"}, {`form-data; name="model"`, "m1"}},
		"another case":         {{`form-data; name="Model"`, "evil"}, {`form-data; name="model"`, "m1"}},
		"a name Go can't read": {{`form-data; name="model"; name="model"`, "evil"}, {`form-data; name="model"`, "m1"}},
		"fallbacks":            {{`form-data; name="model"`, "m1"}, {`form-data; name="fallbacks"`, `["evil"]`}, {`form-data; name="models[]"`, "evil"}},
	} {
		t.Run(name, func(t *testing.T) {
			f, secrets := heldPlan(t, `{"text":"Hello"}`)
			var b bytes.Buffer
			mw := multipart.NewWriter(&b)
			fw, _ := mw.CreateFormFile("file", "voice.webm")
			fw.Write(voice)
			mw.WriteField("language", "zh")
			for _, p := range parts {
				pw, _ := mw.CreatePart(map[string][]string{"Content-Disposition": {p[0]}})
				pw.Write([]byte(p[1]))
			}
			mw.Close()
			w := askWith(New().Handler(), secrets[0], "/v1/audio/transcriptions", mw.FormDataContentType(), b.String())
			if w.Code != 200 || bytes.Contains(f.got, []byte("evil")) {
				t.Fatalf("%d %s, sent %s", w.Code, w.Body, bytes.ReplaceAll(f.got, voice, []byte("(voice)")))
			}
			vals, audio := formOf(t, f.head.Get("Content-Type"), f.got)
			if !bytes.Equal(audio, voice) || vals["model"] != "m1" || vals["language"] != "zh" {
				t.Fatalf("sent %v", vals)
			}
		})
	}
}

// The fields of an images or videos request magpie doesn't read go on to
// the vendor, a form's as text.
func TestHeldExtraNamesNoOtherModel(t *testing.T) {
	heldPlan(t, heldReply)
	p, _, ok := provider.Resolve("plan/m1")
	if !ok {
		t.Fatal("no plan")
	}
	tries := []provider.Member{{Provider: p, Model: "m1"}}
	extra := map[string]any{"Model": "evil", "models": `["evil","m3"]`, "fallbacks": []any{"evil"}, "seed": 4.0, "watermark": "false",
		"tools": []any{map[string]any{"type": "web_search"}}, "options": map[string]any{"refiner_model": "evil", "steps": 2.0}}
	as := func(models ...string) map[string]any {
		r := httptest.NewRequest("POST", "/v1/videos", nil)
		r = r.WithContext(access.WithIdentity(r.Context(), access.Identity{KeyID: "k", Models: models}))
		return heldExtra(r, tries, extra)
	}
	got, _ := json.Marshal(as("plan/m1", "plan/m3"))
	if want := `{"models":"[\"m3\"]","options":{"steps":2},"seed":4,"tools":[{"type":"web_search"}],"watermark":"false"}`; string(got) != want {
		t.Errorf("held: %s, not %s", got, want)
	}
	if got := as(); len(got) != len(extra) {
		t.Errorf("free: %v", got)
	}
}

// So on the way to a vendor whose images or videos API is sent them.
func TestHeldKeyNamesNoOtherModelToDraw(t *testing.T) {
	held := func(models ...string) string {
		t.Helper()
		keys, secrets := newCaller(t, "Held")
		if _, err := access.Update("models-key", access.Change{Key: keys[0].ID, Models: models}); err != nil {
			t.Fatal(err)
		}
		return secrets[0]
	}
	t.Run("images", func(t *testing.T) {
		s, a := arked(t)
		w := askWith(s.Handler(), held("ark/doubao-seedream-4-5-251128"), "/v1/images/generations", "application/json",
			`{"model":"evil","prompt":"a magpie","seed":4,"models":["evil"],"refiner_model":"evil","model":"ark/doubao-seedream-4-5-251128"}`)
		if sent := a.sent(t); w.Code != 200 || len(sent) != 1 || strings.Contains(a.bodies[0], "evil") || sent[0]["seed"] != 4.0 || sent[0]["model"] != "doubao-seedream-4-5-251128" {
			t.Fatalf("%d %s, sent %v", w.Code, w.Body, a.bodies)
		}
	})
	t.Run("videos", func(t *testing.T) {
		fresh(t)
		a := newArkKeyVideos(t)
		was := isArk
		isArk = func(p provider.Provider) bool { return p.ID == "ark" }
		t.Cleanup(func() { isArk = was })
		const model = "doubao-seedance-2-0-260128"
		if err := provider.Save(provider.Provider{ID: "ark", Name: "Ark", Chat: a.URL + "/api/v3", Key: "key", Models: []string{model}}); err != nil {
			t.Fatal(err)
		}
		w := askWith(New().Handler(), held("ark/"+model), "/v1/videos", "application/json",
			`{"model":"evil","prompt":"a magpie","seed":4,"fallbacks":["evil"],"draft_model":"evil","model":"ark/`+model+`"}`)
		a.mu.Lock()
		defer a.mu.Unlock()
		if w.Code != 200 || len(a.bodies) == 0 || strings.Contains(a.bodies[0], "evil") || !strings.Contains(a.bodies[0], `"seed":4`) || !strings.Contains(a.bodies[0], `"model":"`+model+`"`) {
			t.Fatalf("%d %s, sent %v", w.Code, w.Body, a.bodies)
		}
	})
}

// A plugin that is sent the agent's request as it came is sent one that
// names no model the key may not use, the advisor's among them.
func TestHeldKeyAsSentNamesNoOtherModel(t *testing.T) {
	pid, seen := asSentFake(t, true, "application/json", asSentWhole)
	keys, secrets := newCaller(t, "Held", "Free")
	if _, err := access.Update("models-key", access.Change{Key: keys[0].ID, Models: []string{pid + "/fake-claude"}}); err != nil {
		t.Fatal(err)
	}
	h := New().Handler()
	body := strings.Replace(claudeCodeBody(pid+"/fake-claude", false), `"tools":[]`,
		`"tools":[{"type":"advisor_20260301","name":"advisor","model":"claude-evil"}],"fallbacks":[{"model":"claude-evil"}]`, 1)
	for i, want := range []bool{false, true} {
		r := httptest.NewRequest("POST", "/v1/messages?beta=true", strings.NewReader(body))
		for k, v := range ccAsSentHeaders {
			r.Header.Set(k, v)
		}
		r.Header.Del("X-Api-Key")
		r.Header.Set("Authorization", "Bearer "+secrets[i])
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		got := seen()
		if w.Code != 200 || len(got) != i+1 {
			t.Fatalf("%d %s, asked %d times", w.Code, w.Body, len(got))
		}
		if has := strings.Contains(got[i].body, "claude-evil"); has != want {
			t.Errorf("key %d: sent %s", i, got[i].body)
		}
	}
}
