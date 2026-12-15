package gateway

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Every program of magpie's own that reads the gateway's address and calls
// it carries the key while one is asked of this computer's apps too
// (mrchi110108 on X, #10253: OwnerReconnect sent none and was refused). A
// Go file that takes the address (URL, ownerURL, Addr) and sends with a
// client of its own makes the call through SelfClient, SelfTransport or
// selfAsks, or puts a key on it (OwnKey, OwnKeyFor, ClientKeyAt). One that
// needs no key says why here. Plugins get the key at the one place they
// get the address, the host's env and opens.js
// (TestPluginCallsToTheGatewayCarryTheKeyHere).
func TestEveryCallerOfTheGatewayCarriesTheKey(t *testing.T) {
	keyless := map[string]string{
		// probes: any answer, a 401 too, says the gateway is up
		"internal/agent/reach.go": "probe",
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	address := []string{"gateway.URL()", "gateway.Addr()", "ownerURL()", "URL() + \"", "Addr() + \""}
	client := []string{"http.DefaultClient", "http.Get(", "http.Post(", "http.Head(", "http.PostForm(", "http.Client{"}
	keyed := []string{"SelfClient(", "SelfTransport(", "selfAsks", "OwnKey()", "OwnKeyFor(", "ClientKeyAt("}
	has := func(s string, words []string) bool {
		for _, w := range words {
			if strings.Contains(s, w) {
				return true
			}
		}
		return false
	}
	seen := 0
	for _, dir := range []string{"internal", "cmd"} {
		filepath.WalkDir(filepath.Join(root, dir), func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
				return nil
			}
			b, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			s := string(b)
			if !has(s, address) || !has(s, client) {
				return nil
			}
			seen++
			rel, _ := filepath.Rel(root, p)
			rel = filepath.ToSlash(rel)
			if !has(s, keyed) && keyless[rel] == "" {
				t.Errorf("%s reads the gateway's address and calls with a client of its own, with no key: send through gateway.SelfClient, or say here why it needs none", rel)
			}
			return nil
		})
	}
	if seen < 3 {
		t.Fatalf("only %d callers found: the guard reads nothing", seen)
	}
}
