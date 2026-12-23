package gui

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
)

// #5749 (shin4; IceCodeNew's reference test): the editor's Decisions URL
// is saved as a base, kept by a save that leaves it out, and cleared by an
// empty one; a new OpenAI provider has none, so its decisions go where its
// chat does until the user says otherwise.
func TestProviderDecisionsURL(t *testing.T) {
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	post := func(body string) {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/provider/save", strings.NewReader(body)))
		if w.Code != 200 {
			t.Fatalf("save %s: %d %s", body, w.Code, w.Body)
		}
	}
	check := func(id, want string, takes bool) {
		t.Helper()
		p, err := provider.Find(id)
		if err != nil {
			t.Fatal(err)
		}
		if p.Decisions != want {
			t.Fatalf("saved Decisions URL %q, want %q", p.Decisions, want)
		}
		b, err := json.Marshal(providerInfo(*p, nil))
		if err != nil {
			t.Fatal(err)
		}
		var row struct {
			Decisions      string `json:"decisions"`
			TakesDecisions bool   `json:"takesDecisions"`
		}
		if err := json.Unmarshal(b, &row); err != nil {
			t.Fatal(err)
		}
		if row.Decisions != want || row.TakesDecisions != takes {
			t.Fatalf("editor's row %+v, want %q shown %v", row, want, takes)
		}
	}
	post(`{"id":"openai","preset":"openai","key":"test-key","new":true}`)
	check("openai", "", true)
	post(`{"id":"openai","preset":"openai","decisions":" https://api.openai.com/separate/v1/decisions/ "}`)
	check("openai", "https://api.openai.com/separate/v1", true)
	post(`{"id":"openai","preset":"openai","name":"Renamed"}`)
	check("openai", "https://api.openai.com/separate/v1", true)
	post(`{"id":"openai","preset":"openai","decisions":""}`)
	check("openai", "", true)

	// a relay's key for chat, OpenAI's Decisions API beside it
	post(`{"id":"relay","name":"Relay","key":"relay-key","chat":"https://relay.example/v1","new":true}`)
	check("relay", "", false)
	post(`{"id":"relay","name":"Relay","chat":"https://relay.example/v1","decisions":"https://api.openai.com/v1"}`)
	check("relay", "https://api.openai.com/v1", true)
	post(`{"id":"relay","name":"Relay","chat":"https://relay.example/v2"}`)
	check("relay", "https://api.openai.com/v1", true)
}

// new_niu_ma on X: the address is changed on Endpoints' Decisions row,
// right beside its Test, which asks the form before a Save. However it is
// typed (its base, the endpoint pasted whole, a slash after it), Test asks
// the URL a request to /v1/decisions asks once it is saved, never
// /decisions/decisions; and one emptied isn't tested at the one saved.
func TestDecisionsTestAsksWhereRequestsGo(t *testing.T) {
	sandboxHome(t)
	for _, k := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "ALL_PROXY", "all_proxy", "NO_PROXY", "no_proxy"} {
		t.Setenv(k, "")
	}
	var mu sync.Mutex
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/decisions") {
			mu.Lock()
			asked = append(asked, r.URL.Path)
			mu.Unlock()
		}
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/openai/v1/decisions" {
			w.WriteHeader(404)
			io.WriteString(w, `{"error":{"message":"Invalid URL","type":"invalid_request_error"}}`)
			return
		}
		io.WriteString(w, `{"model":"gpt-6-luna","answers":[{"type":"predicate","name":"ok","probability":0.9}],"usage":{"input_tokens":3,"output_tokens":0}}`)
	}))
	t.Cleanup(srv.Close)
	took := func() []string {
		mu.Lock()
		defer mu.Unlock()
		out := asked
		asked = nil
		return out
	}
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	post := func(action, body string) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/provider/"+action, strings.NewReader(body)))
		if w.Code != 200 {
			t.Fatalf("%s %s: %d %s", action, body, w.Code, w.Body)
		}
		return w
	}
	chat := `"chat":"` + srv.URL + `/chat/v1"`
	post("save", `{"id":"oai","name":"OpenAI Decisions API","key":"sk-o",`+chat+`,"models":["gpt-6-sol"],"new":true}`)
	h := gateway.New().Handler()
	want := []string{"/openai/v1/decisions"}
	for _, u := range []string{srv.URL + "/openai/v1", srv.URL + "/openai/v1/decisions", srv.URL + "/openai/v1/Decisions/ ", " " + srv.URL + "/openai/v1/"} {
		in, _ := json.Marshal(u)
		w := post("test", `{"id":"oai","typed":true,`+chat+`,"decisions":`+string(in)+`}`)
		var got struct{ Results []provider.Result }
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if i := slices.IndexFunc(got.Results, func(r provider.Result) bool { return r.Protocol == "decisions" }); i < 0 || !got.Results[i].OK {
			t.Errorf("%q: Test's Decisions result %+v", u, got.Results)
		}
		if at := took(); !slices.Equal(at, want) {
			t.Errorf("%q: Test asked %v, want %v", u, at, want)
		}
		post("save", `{"id":"oai","name":"OpenAI Decisions API",`+chat+`,"decisions":`+string(in)+`}`)
		took()
		r := httptest.NewRequest("POST", "/v1/decisions", strings.NewReader(`{"model":"oai/gpt-6-luna","input":"hi","questions":[{"type":"predicate","name":"ok","question":"Is it a greeting?"}]}`))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		if at := took(); rec.Code != 200 || !slices.Equal(at, want) {
			t.Errorf("%q: a request asked %v, want %v: %d %s", u, at, want, rec.Code, rec.Body)
		}
	}
	// emptied: a relay's key has no Decisions API left to test
	post("test", `{"id":"oai","typed":true,`+chat+`,"decisions":""}`)
	if at := took(); len(at) != 0 {
		t.Errorf("an emptied Decisions URL was tested at the saved one: %v", at)
	}
	// left out, the saved one stands
	post("test", `{"id":"oai","typed":true,`+chat+`}`)
	if at := took(); !slices.Equal(at, want) {
		t.Errorf("a Test that says nothing of it asked %v, want %v", at, want)
	}
	// and at OpenAI an emptied one is asked where chat is
	none := ""
	p := typed(provider.Provider{ID: "o", Key: "k", Chat: "https://api.openai.com/v1", Decisions: "https://dec.example/v1"}, provider.Provider{}, &none, nil, nil, nil)
	if d, ok := p.OpenAIDecider(provider.OpenAIDecision); !ok || p.DecisionsBase() != "https://api.openai.com/v1" || d.Decide != p.DecisionsBase() {
		t.Errorf("an emptied Decisions URL is asked under %q, %v %q", p.DecisionsBase(), ok, d.Decide)
	}
}
