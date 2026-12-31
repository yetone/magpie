package gateway

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// Mahiro on Discord: a provider kept for routing groups alone (Only
// through routing groups) had its chat models kept out of the list another
// magpie asks for, and its decision models in it still.
func TestAnotherMagpieIsNotListedAGroupsOnlyDecider(t *testing.T) {
	s, _, _, _ := jevved(t, "", provider.Rule{Use: "b/big", Intent: "debugging"})
	h := s.Handler()
	list := func() string {
		r := httptest.NewRequest("GET", "/v1/models", nil)
		r.Header.Set(provider.DecidersHeader, "1")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Body.String()
	}
	const jev = `"ts/jev-latest"`
	if got := list(); !strings.Contains(got, jev) {
		t.Fatalf("the decision model isn't listed to another magpie: %.400s", got)
	}
	p, err := provider.Find("ts")
	if err != nil {
		t.Fatal(err)
	}
	p.Unlisted = true
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	if got := list(); strings.Contains(got, jev) {
		t.Fatalf("kept for routing groups, and listed to another magpie: %.400s", got)
	}
}
