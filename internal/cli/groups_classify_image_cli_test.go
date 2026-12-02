package cli

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// classify-image=yes shows a group's classifier the message's image, no
// (or empty) tells it the count again, and anything else is refused.
func TestGroupClassifyImagePairs(t *testing.T) {
	none := func(string) (string, error) { return "", nil }
	g := provider.Group{}
	for _, c := range []struct {
		v    string
		want bool
	}{{"yes", true}, {"no", false}, {" ON ", true}, {"", false}} {
		if err := applyGroupPairs(&g, []string{"classify-image=" + c.v}, none, false); err != nil || g.ClassifyImage != c.want {
			t.Fatalf("%q: %v %v", c.v, err, g.ClassifyImage)
		}
	}
	g.ClassifyImage = true
	if err := applyGroupPairs(&g, []string{"classify-image=maybe"}, none, false); err == nil || !strings.Contains(err.Error(), "classify-image=yes") || !g.ClassifyImage {
		t.Fatalf("maybe: %v %v", err, g.ClassifyImage)
	}
}
