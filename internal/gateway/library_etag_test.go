package gateway

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/access"
)

// A magpie using this one's Library reads it every minute (frankittee
// on Discord, library.keepBorrowed): it is tagged, and the tag it has
// read gets a 304 with no body until the Library changes.
func TestSharedLibraryTagged(t *testing.T) {
	fresh(t)
	lib := `{"texts":{"default":"one"}}`
	was := SharedLibrary
	SharedLibrary = func() ([]byte, error) { return []byte(lib), nil }
	t.Cleanup(func() { SharedLibrary = was })
	h := New().Handler()
	get := func(tag string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/v1/magpie/library", nil)
		r.RemoteAddr = "127.0.0.1:5000"
		r.Host = "127.0.0.1:3425"
		if tag != "" {
			r.Header.Set("If-None-Match", tag)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	w := get("")
	tag := w.Header().Get("ETag")
	if w.Code != 200 || w.Body.String() != lib || tag == "" {
		t.Fatalf("%d %q, ETag %q", w.Code, w.Body.String(), tag)
	}
	for _, sent := range []string{tag, "W/" + tag, `"other", ` + tag} {
		if w := get(sent); w.Code != http.StatusNotModified || w.Body.Len() != 0 {
			t.Fatalf("If-None-Match %s: %d %q", sent, w.Code, w.Body.String())
		}
	}
	if w := get(`"other"`); w.Code != 200 || w.Body.String() != lib {
		t.Fatalf("another tag: %d", w.Code)
	}
	lib = `{"texts":{"default":"two"}}`
	if w := get(tag); w.Code != 200 || w.Body.String() != lib || w.Header().Get("ETag") == tag {
		t.Fatalf("changed: %d %q, ETag %q", w.Code, w.Body.String(), w.Header().Get("ETag"))
	}
}

// The Library's skills and prompts are the user's own words and scripts:
// a key held to models or to some MCP servers is told none of them, as
// get_skill gives it none.
func TestSharedLibraryNotToAHeldKey(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	was := SharedLibrary
	SharedLibrary = func() ([]byte, error) { return []byte(`{"texts":{"default":"my words"}}`), nil }
	t.Cleanup(func() { SharedLibrary = was })
	keys, secrets := newCaller(t, "Laptop", "Models", "Servers")
	if _, err := access.Update("models-key", access.Change{Key: keys[1].ID, Models: []string{"openai/gpt-5"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := access.Update("mcp-key", access.Change{Key: keys[2].ID, MCP: []string{"github"}}); err != nil {
		t.Fatal(err)
	}
	h := lanGuard(New().Handler())
	for i, want := range []int{http.StatusOK, http.StatusForbidden, http.StatusForbidden} {
		r := httptest.NewRequest("GET", "/v1/magpie/library", nil)
		r.RemoteAddr, r.Host = "192.0.2.7:4000", "127.0.0.1:3425"
		r.Header.Set("Authorization", "Bearer "+secrets[i])
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want || strings.Contains(w.Body.String(), "my words") != (want == http.StatusOK) {
			t.Errorf("%s: %d %s, want %d", keys[i].Name, w.Code, w.Body, want)
		}
	}
}
