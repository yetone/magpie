package gateway

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/settings"
)

// #7898 (zefu-hh): Codex's image tool names no response_format and reads
// b64_json alone, so an image its vendor answered by URL was a failed
// drawing to it ("missing field `b64_json`"). It is told by the header it
// names its turn in, whatever app runs the Codex; everyone else who names
// no format, magpie's own image tool among them, gets the URL as before.
func TestCodexImageToolGetsTheImageItself(t *testing.T) {
	s, px := relayed(t, func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		io.WriteString(w, `{"created":1,"data":[{"url":"http://files.test/a.png"}]}`)
	})
	px.files["/a.png"] = pngBytes
	st := settings.Load()
	st.ImageGen = "relay/gpt-image-2.5-sunburst"
	if err := settings.Save(st); err != nil {
		t.Fatal(err)
	}
	const bare, named = "gpt-image-2.5-sunburst", "relay/gpt-image-2.5-sunburst"
	// as codex exec 0.180.0 sends it
	const cli = "codex_exec/0.180.0 (Mac OS 27.2.0; arm64) unknown (codex_exec; 0.180.0)"
	for _, c := range []struct {
		name, ua, turn, token, model, format string
		b64                                  bool
	}{
		{"Codex CLI", cli, "01a2acab-a01a-75f2-8a7b-0ff4b1f81a62", "magpie", bare, "", true},
		{"Codex under its host's name", "Lody/1.0", "turn", "magpie", bare, "", true},
		{"Codex on a relay's own model", cli, "turn", "magpie", named, "", true},
		{"Codex from before the header", "codex", "", "magpie-codex", bare, "", true},
		{"Codex asks for a URL", cli, "turn", "magpie-codex", bare, "url", false},
		{"a model Codex's tool never names", "codex", "", "magpie-codex", named, "", false},
		{"another client", "other-app/1.0", "", "magpie", bare, "", false},
	} {
		for _, kind := range []string{"generation", "edit", "multipart edit"} {
			t.Run(c.name+"/"+kind, func(t *testing.T) {
				fields := map[string]string{"prompt": "a cat", "background": "opaque", "model": c.model, "quality": "auto", "size": "auto"}
				if c.format != "" {
					fields["response_format"] = c.format
				}
				path, ct := "/v1/images/generations", "application/json"
				var body bytes.Buffer
				switch kind {
				case "edit":
					path = "/v1/images/edits"
					fields["image"] = "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes)
				case "multipart edit":
					path = "/v1/images/edits"
					form := multipart.NewWriter(&body)
					for k, v := range fields {
						form.WriteField(k, v)
					}
					part, err := form.CreateFormFile("image", "in.png")
					if err != nil {
						t.Fatal(err)
					}
					part.Write(pngBytes)
					form.Close()
					ct = form.FormDataContentType()
				}
				if body.Len() == 0 {
					json.NewEncoder(&body).Encode(fields)
				}
				r := httptest.NewRequest(http.MethodPost, path, &body)
				r.Header.Set("Content-Type", ct)
				r.Header.Set("User-Agent", c.ua)
				r.Header.Set("Authorization", "Bearer "+c.token)
				if c.turn != "" {
					r.Header.Set("x-codex-image-turn-id", c.turn)
				}
				w := httptest.NewRecorder()
				s.Handler().ServeHTTP(w, r)
				var a fetchedAnswer
				if err := json.Unmarshal(w.Body.Bytes(), &a); err != nil || w.Code != 200 || len(a.Data) != 1 {
					t.Fatalf("%d %.300s", w.Code, w.Body.String())
				}
				b, _ := base64.StdEncoding.DecodeString(a.Data[0].B64)
				if c.b64 && (!bytes.Equal(b, pngBytes) || a.Data[0].URL != "") {
					t.Fatalf("want the image itself, got %.300s", w.Body.String())
				}
				if !c.b64 && (a.Data[0].URL != "http://files.test/a.png" || len(b) != 0) {
					t.Fatalf("want the URL as the vendor gave it, got %.300s", w.Body.String())
				}
			})
		}
	}

	// generate_image asks in process, for the agent that called it, and
	// fetches a URL itself
	r := httptest.NewRequest(http.MethodPost, "/v1/images/generations", strings.NewReader(`{"model":"`+bare+`","prompt":"a cat"}`))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", "Bearer magpie-codex")
	w := httptest.NewRecorder()
	s.images(false)(w, r)
	if !strings.Contains(w.Body.String(), `"url":"http://files.test/a.png"`) {
		t.Fatalf("magpie's own image tool: %d %.300s", w.Code, w.Body.String())
	}
}
