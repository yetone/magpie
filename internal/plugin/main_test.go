package plugin

import (
	"net/http"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// The tests run in a home of their own, never the user's real files, and
// off the network (testenv.Offline): each sandbox is a new home with no
// models.dev catalog, so every host start fetched the real models.dev for
// up to 30s, and on a runner where it didn't answer two starts spent a
// test's whole minute (#1922).
func TestMain(m *testing.M) {
	testenv.Main(m)
}

// A host start's models.dev fetch is refused at once, never sent: the
// tests don't wait on a vendor's server (#1922).
func TestStaysOffTheNetwork(t *testing.T) {
	resp, err := http.Get("https://models.dev/api.json")
	if err == nil {
		resp.Body.Close()
		t.Fatalf("models.dev answered %s: the package's tests reach the network", resp.Status)
	}
	if !strings.Contains(err.Error(), "tests stay off the network") {
		t.Fatalf("models.dev: %v, not testenv's refusal", err)
	}
}
