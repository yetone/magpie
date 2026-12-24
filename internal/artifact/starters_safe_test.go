package artifact

import (
	"regexp"
	"testing"
)

// What a starter shows comes from db, which everyone its page is shared with
// writes: none puts a value into HTML it has parsed.
func TestStartersWriteNoValueAsHTML(t *testing.T) {
	names, err := typeTemplatesFS.ReadDir("templates")
	if err != nil || len(names) < 8 {
		t.Fatalf("templates: %d %v", len(names), err)
	}
	writes := regexp.MustCompile(`(?:\.(?:inner|outer)HTML\s*\+?=|insertAdjacentHTML\s*\(|document\.write(?:ln)?\s*\(|createContextualFragment\s*\(|srcdoc\s*=)[^\n]*`)
	known := map[string]string{
		"docs.html":       ".innerHTML = html;", // sanitizeHTML's own, into a <template>, where nothing runs
		"whiteboard.html": ".innerHTML = svg;",  // Mermaid's, with securityLevel strict
	}
	for _, n := range names {
		b, err := typeTemplatesFS.ReadFile("templates/" + n.Name())
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range writes.FindAllString(string(b), -1) {
			if w != known[n.Name()] {
				t.Errorf("%s writes HTML: %s", n.Name(), w)
			}
		}
	}
}
