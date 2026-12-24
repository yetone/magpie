package artifact

import (
	"errors"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/netguard"
)

// An endpoint's fetch asks netguard.Hold about the name before it is
// looked up, and about each address the name has before it is dialled.
func TestEndpointFetchHeld(t *testing.T) {
	c, _ := newEndpointFetchClient([]string{"http://vendor.invalid", "http://198.18.0.9"})
	no := errors.New("held here")
	var asked []string
	let := map[string]bool{}
	t.Cleanup(netguard.Hold(func(addr string) error {
		asked = append(asked, addr)
		if let[addr] {
			delete(let, addr)
			return nil
		}
		return no
	}))
	get := func(u string) {
		t.Helper()
		if resp, err := c.Get(u); !errors.Is(err, no) {
			if err == nil {
				resp.Body.Close()
			}
			t.Errorf("%s: %v", u, err)
		}
	}
	get("http://vendor.invalid/")
	if !slices.Equal(asked, []string{"vendor.invalid:80"}) {
		t.Errorf("a name: asked about %q", asked)
	}
	// let by as it is named, and refused as it is dialled
	asked, let["198.18.0.9:80"] = nil, true
	get("http://198.18.0.9/")
	if !slices.Equal(asked, []string{"198.18.0.9:80", "198.18.0.9:80"}) {
		t.Errorf("an address: asked about %q", asked)
	}
}
