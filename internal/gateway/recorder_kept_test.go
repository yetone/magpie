package gateway

import (
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// A title, a prediction and a summary are read once they came whole, and a
// Responses reply is handed to them as it comes, so what one of them kept of
// a vendor that never stops was the whole of the relay's bound, five times
// what a reply is held to anywhere else. Past that it is given up on: the
// vendor is asked no more, and Codex and the usage row are told why.
func TestEndlessSideReplyIsGivenUpOn(t *testing.T) {
	const most = 48 << 20 // where the vendor stops, should nobody stop it
	const start = "event: response.created\n" + `data: {"type":"response.created","response":{"id":"r1","object":"response","status":"in_progress","output":[]}}` + "\n\n"
	piece := func(i int) string {
		return "event: response.output_text.delta\n" + `data: {"type":"response.output_text.delta","item_id":"i","output_index":0,"content_index":0,"delta":"` + endlessWords(i) + `"}` + "\n\n"
	}
	for name, c := range map[string]struct {
		ask  func(*testing.T, *Server) (int, string)
		code int
		want string
	}{
		"title": {func(t *testing.T, s *Server) (int, string) {
			rec := codexProviderTitle(t, s, false)
			return rec.Code, rec.Body.String()
		}, 502, "more than magpie holds"},
		// Codex can't go on without a summary: magpie writes one itself
		"summary": {func(t *testing.T, s *Server) (int, string) {
			return codexPost(t, compact404Request)
		}, 200, magpieCompaction},
	} {
		t.Run(name, func(t *testing.T) {
			fresh(t)
			// a stream is handed on up to 40 MB, and a reply held up to 4
			keptLess(t, 32<<20, 4<<20, 32<<20)
			url, asked, sent := endlessStream(t, start, most, piece)
			if err := provider.Save(provider.Provider{ID: "fake", Name: "Fake", Key: "k", Models: []string{"m1"}, Responses: url + "/v1"}); err != nil {
				t.Fatal(err)
			}
			code, body := c.ask(t, New())
			if n := sent.Load(); n > 24<<20 {
				t.Errorf("the vendor was read %d MB of, for a reply held to 4", n>>20)
			}
			if n := asked.Load(); n != 1 {
				t.Errorf("asked %d times", n)
			}
			if code != c.code || !strings.Contains(body, c.want) {
				t.Errorf("answered %d %.300s", code, body)
			}
			rows := usage.Load(time.Time{})
			if len(rows) != 1 || !strings.Contains(rows[0].Error, "more than magpie holds") {
				t.Errorf("the usage rows: %+v", rows)
			}
		})
	}
}
