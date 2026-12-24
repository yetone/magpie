package gateway

import (
	"bytes"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A turn that leaves Claude Code's interactive mode for claude -p with an
// image known by its URL is served like one whose image is its own bytes:
// the image is downloaded for it too. It was refused (400, "an image known
// by its URL"), since only an interactive run's images were downloaded.
func TestClaudeImageByURLRunsAsPrint(t *testing.T) {
	for _, c := range []struct {
		name  string
		model string
		extra string
		marks bool   // Claude Code's classifier, its long transcript marked
		why   string // what claude -p is for, "" with the interactive mode
		start func(t *testing.T) *resumeHarness
	}{
		{"refused there", oldModel, "", false, thirdPartyCode, func(t *testing.T) *resumeHarness {
			h, _ := tuiThirdPartyHarness(t, "", "")
			return h
		}},
		{"not taken there", oldModel, "", false, unpastedCode, func(t *testing.T) *resumeHarness {
			h, _ := unpastedHarness(t)
			return h
		}},
		{"the client's marks", oldModel, "", true, cacheMarksCode, func(t *testing.T) *resumeHarness {
			return tuiScriptHarness(t, "")
		}},
		{"a newer Claude Code", newModel, "", false, "", func(t *testing.T) *resumeHarness {
			return newTooOldHarness(t, tooOldResult(tooOldModelSaid, claudeTooOldCode), true).resumeHarness
		}},
		{"a newer Claude Code for the check", oldModel, guarded, false, guardPrintCode, func(t *testing.T) *resumeHarness {
			h := newTooOldHarness(t, tooOldResult(tooOldModelSaid, claudeTooOldCode), true)
			h.refuseGuard()
			return h.resumeHarness
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := c.start(t)
			srv, hits := secret(t, string(pngBytes))
			allowPrivate(t, "127.0.0.1")
			// the images kept by URL are every test's, and a port comes again
			urlImageBytes.Lock()
			clear(urlImageBytes.got)
			urlImageBytes.keys = nil
			urlImageBytes.Unlock()
			ask := func(url, words string) (int, string, string) {
				t.Helper()
				image := `{"type":"image","source":{"type":"url","url":"` + url + `"}}`
				body := []byte(`{"model":"` + c.model + `","max_tokens":100,` + c.extra + `"messages":[{"role":"user","content":[` + image + `,{"type":"text","text":"` + words + `"}]}]}`)
				if c.marks {
					last := []byte(`{"text":"Return <severity>N</severity> only.","type":"text"}`)
					if body = classifierBody(t, false); !bytes.Contains(body, last) {
						t.Fatal("fixture: the classifier's last block isn't where the test adds the image")
					}
					body = bytes.Replace(body, last, []byte(image+`,{"type":"text","text":"`+words+`"},`+string(last)), 1)
				}
				rec := httptest.NewRecorder()
				code, msg := h.s.serveClaudeSubscription(rec, httptest.NewRequest("POST", "/v1/messages", bytes.NewReader(body)), provider.Anthropic, h.p, c.model, body, &Usage{})
				return code, msg, rec.Body.String()
			}
			// the turn that is asked again, and one after it, which runs
			// there from its start
			for _, turn := range []string{"first", "next"} {
				before := h.runs()
				code, msg, body := ask(srv.URL+"/a.png", turn+": what is it?")
				if code != 200 || !strings.Contains(body, "ok") {
					t.Fatalf("%s: %d %.300s %.300s", turn, code, msg, body)
				}
				last := ClaudeModeNow().Last
				if last == nil || last.TUI != (c.why == "") || last.Why != c.why {
					t.Fatalf("%s: the last run: %+v, want %q", turn, last, c.why)
				}
				given := false
				for name, log := range h.runs() {
					if _, old := before[name]; !old && strings.Contains(log, `"data":"`+base64.StdEncoding.EncodeToString(pngBytes)+`"`) {
						given = true
					}
				}
				if !given {
					t.Fatalf("%s: no run was given the image's bytes", turn)
				}
			}
			if n := hits.Load(); n != 1 {
				t.Fatalf("the image was downloaded %d times, want once", n)
			}
			// one that can't be had is said to be the reason, and nothing runs
			gone := httptest.NewServer(http.NotFoundHandler())
			defer gone.Close()
			n := len(h.runs())
			if code, msg, _ := ask(gone.URL+"/b.png", "and this?"); code != 400 || !strings.Contains(msg, "404") || len(h.runs()) != n {
				t.Fatalf("a missing image: %d %.300s, %d runs more", code, msg, len(h.runs())-n)
			}
		})
	}
}
