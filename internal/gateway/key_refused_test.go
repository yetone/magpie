package gateway

import (
	"encoding/base64"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// googleBadKey is the Gemini API's answer to a key it doesn't know, sent
// as HTTP 400.
const googleBadKey = `{
  "error": {
    "code": 400,
    "message": "API key not valid. Please pass a valid API key.",
    "status": "INVALID_ARGUMENT",
    "details": [
      {
        "@type": "type.googleapis.com/google.rpc.ErrorInfo",
        "reason": "API_KEY_INVALID",
        "domain": "googleapis.com",
        "metadata": {
          "service": "generativelanguage.googleapis.com"
        }
      }
    ]
  }
}`

// googleBadKeyList is the same from Google's OpenAI-compatible endpoint,
// which wraps its errors in a list.
const googleBadKeyList = "[" + googleBadKey + "\n]"

// refusesKeys answers the keys in says with that status and body, and any
// other as keyed does, drawings included.
type refusesKeys struct {
	mu     sync.Mutex
	status int
	says   map[string]string
	tried  []string
}

func (v *refusesKeys) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	io.ReadAll(r.Body)
	key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	v.mu.Lock()
	v.tried = append(v.tried, key)
	said, refused := v.says[key]
	v.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	switch {
	case refused:
		w.WriteHeader(v.status)
		io.WriteString(w, said)
	case strings.HasSuffix(r.URL.Path, "/images/generations"):
		io.WriteString(w, `{"created":1,"data":[{"b64_json":"`+base64.StdEncoding.EncodeToString(pngBytes)+`"}]}`)
	default:
		io.WriteString(w, `{"id":"x","choices":[{"index":0,"message":{"role":"assistant","content":"from `+key+`"},"finish_reason":"stop"}]}`)
	}
}

func (v *refusesKeys) asked() []string {
	v.mu.Lock()
	defer v.mu.Unlock()
	return slices.Clone(v.tried)
}

const sayHi = `{"model":"group/chain","messages":[{"role":"user","content":"hi"}]}`

// TestKeyRefusedAs400FallsOver is st's chain on Discord: the first member's
// monthly allowance is used up, the second is a Gemini provider whose key
// is dead, which Google says with a 400, and the third answers. The group
// stopped at the 400.
func TestKeyRefusedAs400FallsOver(t *testing.T) {
	for name, body := range map[string]string{
		"google":                googleBadKey,
		"google's list":         googleBadKeyList,
		"google, a key run out": `{"error":{"code":400,"message":"API key expired. Please renew the API key.","status":"INVALID_ARGUMENT"}}`,
		"xai":                   `{"code":"Client specified an invalid argument","error":"Incorrect API key provided: xa***zz. You can obtain an API key from https://console.x.ai."}`,
		"by code alone":         `{"error":{"message":"Unauthorized","code":"invalid_api_key"}}`,
	} {
		t.Run(name, func(t *testing.T) {
			fresh(t)
			spent := &refusesKeys{status: 429, says: map[string]string{"ka": `{"error":{"message":"You have reached your monthly usage limit","type":"insufficient_quota"}}`}}
			dead := &refusesKeys{status: 400, says: map[string]string{"kb": body}}
			good := &refusesKeys{}
			serveOn(t, "a", "ka", []string{"m"}, spent)
			serveOn(t, "b", "kb", []string{"m"}, dead)
			serveOn(t, "c", "kc", []string{"m"}, good)
			if err := provider.SaveGroup(provider.Group{Name: "Chain", Members: []string{"a/m", "b/m", "c/m"}, Routing: provider.Ordered}); err != nil {
				t.Fatal(err)
			}
			s := New()
			if code, got := postAs(t, s, "", sayHi); code != http.StatusOK || !strings.Contains(got, "from kc") {
				t.Fatalf("the member after the dead key wasn't asked: %d %s", code, got)
			}
			// the dead key rests, as one refused 401 does
			if code, got := postAs(t, s, "", sayHi); code != http.StatusOK || !strings.Contains(got, "from kc") {
				t.Fatalf("again: %d %s", code, got)
			}
			if got := dead.asked(); !slices.Equal(got, []string{"kb"}) {
				t.Fatalf("the dead key was asked %v, want once", got)
			}
		})
	}
}

// TestKeyRefusedAs400AsksTheNextKey: a provider's other key is asked, in a
// chat and for a drawing; with none left the agent gets the vendor's answer
// as it came.
func TestKeyRefusedAs400AsksTheNextKey(t *testing.T) {
	fresh(t)
	v := &refusesKeys{status: 400, says: map[string]string{"k1": googleBadKey}}
	serveOn(t, "g", "k1", []string{"m", "gpt-image-2"}, v, "k2")
	s := New()
	if code, got := postAs(t, s, "", `{"model":"g/m","messages":[{"role":"user","content":"hi"}]}`); code != http.StatusOK || !strings.Contains(got, "from k2") {
		t.Fatalf("chat: %d %s, asked %v", code, got, v.asked())
	}

	fresh(t)
	v = &refusesKeys{status: 400, says: map[string]string{"k1": googleBadKey}}
	serveOn(t, "g", "k1", []string{"m", "gpt-image-2"}, v, "k2")
	s = New()
	if code, got := postJSON(t, s, "/v1/images/generations", `{"model":"g/gpt-image-2","prompt":"a cat","size":"1024x1024","n":1}`); code != http.StatusOK {
		t.Fatalf("drawing: %d %s, asked %v", code, got, v.asked())
	}
	if got := v.asked(); got[0] != "k1" || got[len(got)-1] != "k2" {
		t.Fatalf("drawing: asked %v, want k1, then k2", got)
	}

	fresh(t)
	v = &refusesKeys{status: 400, says: map[string]string{"k1": googleBadKey}}
	serveOn(t, "g", "k1", []string{"m"}, v)
	if code, got := postAs(t, New(), "", `{"model":"g/m","messages":[{"role":"user","content":"hi"}]}`); code != http.StatusBadRequest || !strings.Contains(got, "API key not valid") {
		t.Fatalf("alone: %d %s, want the vendor's own answer", code, got)
	}
}

// TestBadRequestStaysTheRequests: a 400 about anything else ends the group
// as before, and nothing rests for it.
func TestBadRequestStaysTheRequests(t *testing.T) {
	fresh(t)
	bad := &refusesKeys{status: 400, says: map[string]string{"ka": `{"error":{"code":400,"message":"Request contains an invalid argument.","status":"INVALID_ARGUMENT"}}`}}
	next := &refusesKeys{}
	serveOn(t, "a", "ka", []string{"m"}, bad)
	serveOn(t, "b", "kb", []string{"m"}, next)
	if err := provider.SaveGroup(provider.Group{Name: "Chain", Members: []string{"a/m", "b/m"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	s := New()
	for range 2 {
		if code, got := postAs(t, s, "", sayHi); code != http.StatusBadRequest {
			t.Fatalf("%d %s, want the 400", code, got)
		}
	}
	if len(bad.asked()) != 2 || len(next.asked()) != 0 {
		t.Fatalf("asked %v and %v, want the first alone, twice", bad.asked(), next.asked())
	}
}

func TestKeyRefused(t *testing.T) {
	for _, c := range []struct {
		status int
		body   string
		want   bool
	}{
		{400, googleBadKey, true},
		{400, googleBadKeyList, true},
		{400, `[{"error":{"code":400,"message":"API key expired. Please renew the API key.","status":"INVALID_ARGUMENT"}}]`, true},
		{422, `{"error":{"message":"Invalid API key"}}`, true},
		{400, `{"error":{"message":"Provider returned error: API key not valid. Please pass a valid API key."}}`, true},
		{400, `{"error":"API Key not found. Please pass a valid API key."}`, true},
		// a 401 and a 403 are read as they were
		{401, googleBadKey, false},
		{403, googleBadKey, false},
		{500, googleBadKey, false},
		// about something in the request
		{400, `{"error":{"message":"Invalid value for tools[0].server_url: the MCP server at https://mcp.example.com answered 401: invalid api key"}}`, false},
		{400, `{"error":{"message":"Invalid 'messages[3].content': expected a string"}}`, false},
		// an echoed request that has the words in it
		{400, `{"error":{"message":"bad request"},"request":{"messages":[{"role":"user","content":"why does Google say API_KEY_INVALID, \"API key not valid\"?"}]}}`, false},
	} {
		if got := keyRefused(c.status, []byte(c.body)); got != c.want {
			t.Errorf("%d %s: %v, want %v", c.status, c.body, got, c.want)
		}
		if c.want && userMayRetry(c.status, []byte(c.body)) {
			t.Errorf("%d %s: asked again at the user's word", c.status, c.body)
		}
	}
	// what the request got wrong is still asked again at the user's word
	if !userMayRetry(400, []byte(`{"error":{"message":"Invalid 'messages[3].content': expected a string"}}`)) {
		t.Error("an ordinary 400 is no longer asked again at the user's word")
	}
}
