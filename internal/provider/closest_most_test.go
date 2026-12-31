package provider

import (
	"strings"
	"testing"
)

// The names near one no model could have aren't looked for: each of its
// words was held against every model's.
func TestClosestOfALongName(t *testing.T) {
	const long = 1 << 10 // more than closestMost once repeated
	es := []Entry{{ID: "a/glm-5.3", Model: "glm-5.3", Name: "GLM 5.3", Provider: &Provider{ID: "a", Name: "A"}}}
	if got := ClosestIn(es, "glm-5.2", 3); len(got) != 1 {
		t.Errorf("near glm-5.2: %v", got)
	}
	if got := ClosestIn(es, strings.Repeat("glm-", long), 3); got != nil {
		t.Errorf("near a name of %d bytes: %v", 4*long, got)
	}
}
