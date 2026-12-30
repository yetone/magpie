package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

// GitHub's part of Discover's skill search is a list of its own: a letter,
// an address and a folder's path get an empty one, no failure, and are
// searched for nowhere (the test may not reach the network).
func TestSkillReposRoute(t *testing.T) {
	sandboxHome(t)
	for _, q := range []string{"", "a", "acme/skills", "https://github.com/acme/skills", `C:\work\skills`} {
		rec := httptest.NewRecorder()
		Handler(nil, nil).ServeHTTP(rec, httptest.NewRequest("GET", "/api/library/market/skill-repos?q="+url.QueryEscape(q), nil))
		var out struct {
			Items         []any
			Error, Failed string
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("%q: %d %v %s", q, rec.Code, err, rec.Body)
		}
		if len(out.Items) != 0 || out.Error != "" || out.Failed != "" {
			t.Errorf("%q: %s", q, rec.Body)
		}
	}
}
