package gateway

import (
	"net/http"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/artifact"
)

// TestArtifactEditsDoNotMultiply: an edit with replace_all puts its new_str
// in every place its old_str stands. How large that makes a file is told
// before it is made, for the publish tool and for a page that publishes
// itself: 27 edits of 3 bytes made a file of one letter 128 MB.
func TestArtifactEditsDoNotMultiply(t *testing.T) {
	edit := func(old, new string) map[string]any {
		return map[string]any{"path": "app.js", "old_str": old, "new_str": new, "replace_all": true}
	}
	doubled := make([]any, 27)
	for i := range doubled {
		doubled[i] = edit("q", "qq")
	}
	for _, c := range []struct {
		name, file string
		edits      []any
	}{
		{"one letter doubled again and again", "q", doubled},
		{"a long text for each letter", strings.Repeat("q", 1500), []any{edit("q", strings.Repeat("w", 100<<10))}},
	} {
		h := artifacts(t)
		a := selfPage(t, `{"artifact": {}}`, map[string][]byte{"app.js": []byte(c.file)})
		tok := pageToken(t, h, ArtifactPagePath+a.ID+"/")
		for _, by := range []struct {
			who string
			ask func() (said string, refused bool)
		}{
			{"the publish tool", func() (string, bool) {
				return artifactsCall(t, h, artifactPublishTool, map[string]any{"id": a.ID, "edits": c.edits})
			}},
			{"the page itself", func() (string, bool) {
				w := postLocalJSON(t, h, ArtifactPagePath+a.ID+"/_api/publish", map[string]any{"t": tok, "base": 1, "edits": c.edits})
				return w.Body.String(), w.Code != http.StatusOK
			}},
		} {
			var said string
			var refused bool
			took := takenBy(func() { said, refused = by.ask() })
			if !refused || !strings.Contains(said, "would be over 16") {
				t.Errorf("%s, %s: refused %v, %.200s", c.name, by.who, refused, said)
			}
			if most := uint64(80 << 20); took > most {
				t.Errorf("%s, %s: took %d MB", c.name, by.who, took>>20)
			}
			if now, err := artifact.Get(a.ID); err != nil || now.Latest().N != 1 {
				t.Errorf("%s, %s: a version was made of it (%v)", c.name, by.who, err)
			}
		}
	}
}

// TestArtifactEditsOfManyFiles: the files one call edits are held at once,
// so together they stay under 64 MB; fewer of them are edited as before.
func TestArtifactEditsOfManyFiles(t *testing.T) {
	h := artifacts(t)
	files := map[string][]byte{}
	var edits []any
	for _, name := range []string{"a.txt", "b.txt", "c.txt", "d.txt", "e.txt", "f.txt"} {
		files[name] = []byte("first " + strings.Repeat("x", 13<<20))
		edits = append(edits, map[string]any{"path": name, "old_str": "first", "new_str": "second"})
	}
	a := selfPage(t, "", files)
	if said, refused := artifactsCall(t, h, artifactPublishTool, map[string]any{"id": a.ID, "edits": edits}); !refused || !strings.Contains(said, "together") {
		t.Errorf("six files of 13 MB: refused %v, %.200s", refused, said)
	}
	if said, refused := artifactsCall(t, h, artifactPublishTool, map[string]any{"id": a.ID, "edits": edits[:3]}); refused {
		t.Errorf("three files of 13 MB: %.200s", said)
	}
}
