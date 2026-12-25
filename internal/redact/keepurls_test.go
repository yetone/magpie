package redact

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// answerOf is what reaches the reader of an answer of body, of content
// type ct, its URLs kept or not (Writer.KeepURLs).
func answerOf(ct, body string, keep bool) string {
	rec := httptest.NewRecorder()
	rec.Header().Set("Content-Type", ct)
	w := NewWriter(rec)
	if keep {
		w.KeepURLs()
	}
	w.WriteHeader(200)
	w.Write([]byte(body))
	w.Finish()
	return rec.Body.String()
}

// A vendor that writes what it was sent into the URL of what it made is
// never sent the value: not by whoever opens the URL, and not by an agent
// that writes the URL into its next call, which is put back as well.
func TestKeepURLs(t *testing.T) {
	for _, shape := range []bool{false, true} {
		sent, n := Mask("OPENAI_API_KEY="+shapeKey, Options{Secrets: true, Shape: shape})
		if n == 0 {
			t.Fatal("not masked")
		}
		sent = strings.TrimPrefix(sent, "OPENAI_API_KEY=")
		if Restore(sent, false) != shapeKey {
			t.Fatalf("shape %v: %q isn't put back", shape, sent)
		}
		for _, c := range []struct{ name, url string }{
			{"as it is", "https://files.test/a_b/x.png?d=" + sent + "&n=1"},
			{"escaped", "https://files.test/x.png?d=" + url.QueryEscape(sent)},
			{"in the path", "HTTP://files.test/" + url.PathEscape(sent) + "/x_1.png"},
			{"in the host", "https://" + sent + ".files.test/x.png"},
			{"after a space", " https://files.test/x.png?d=" + sent},
			{"none", "https://files.test/a_b/x_1.png?sig=Qm9i_-%2Fw"},
		} {
			for _, key := range []string{"url", "video_url", "last_frame_url", "image"} {
				one, _ := json.Marshal(map[string]any{key: c.url, "revised_prompt": "https://a.test is " + sent, "note": "key " + sent})
				for _, ct := range []string{"application/json", "text/event-stream"} {
					body := string(one)
					if ct == "text/event-stream" {
						body = "event: image_generation.completed\ndata: " + body + "\n\n"
					}
					out := answerOf(ct, body, true)
					_, js, _ := strings.Cut(out, "{")
					var got map[string]string
					if err := json.Unmarshal([]byte("{"+strings.TrimSpace(js)), &got); err != nil {
						t.Fatalf("%s: %v: %s", c.name, err, out)
					}
					u := got[key]
					if again := Restore(u, false); again != u {
						t.Errorf("shape %v, %s, %s: %q read again is %q", shape, c.name, ct, u, again)
					}
					plain := func(s string) string { p, _ := url.PathUnescape(s); return p }
					if strings.Contains(plain(u), shapeKey) || plain(u) != plain(c.url) {
						t.Errorf("shape %v, %s, %s: %q, the vendor wrote %q", shape, c.name, ct, u, c.url)
					}
					if c.name == "none" && u != c.url {
						t.Errorf("a URL with no value in it is changed: %q", u)
					}
					// the words around it are put back, one that starts
					// with a URL as well
					if got["revised_prompt"] != "https://a.test is "+shapeKey || got["note"] != "key "+shapeKey {
						t.Errorf("shape %v, %s: words not put back: %s", shape, ct, out)
					}
				}
			}
		}
		// where it isn't asked for, a URL is put back as any text is: it
		// can be a tool call's argument
		if out := answerOf("application/json", `{"url":"https://files.test/`+sent+`"}`, false); !strings.Contains(out, shapeKey) {
			t.Errorf("shape %v: not put back: %s", shape, out)
		}
	}
}
