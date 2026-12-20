package redact

import (
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
)

// #10912: non-hex base64 pagination and continuation cursors (Gemini Long
// Decode continuationToken, Google/AWS/Slack/Kubernetes nextPageToken /
// NextContinuationToken / page_token / cursor_token / syncToken / resumeToken)
// must not be falsely masked as SECRET across text, structured tool args, or
// top-level Gemini protocol fields, while real credential tokens remain masked.
func TestCursorTokensAreNotSecrets(t *testing.T) {
	a := sha512.Sum512([]byte("ct-seed-a"))
	b := sha512.Sum512([]byte("ct-seed-b"))
	fakeCT := "AVjV" + base64.StdEncoding.EncodeToString(append(a[:], b[:]...))[:100]
	p := sha512.Sum512([]byte("page-seed"))
	fakePage := "CAoQ" + base64.URLEncoding.EncodeToString(p[:])[:40]

	// Path A: text / SSE / escaped JSON / query strings
	o := Options{Secrets: true}
	for _, in := range []string{
		`chunk: {"continuationToken":"` + fakeCT + `"} — Reply OK`,
		`{"continuation_token": "` + fakeCT + `"}`,
		`{"NextContinuationToken": "` + fakeCT + `"}`,
		`{"nextPageToken": "` + fakePage + `"}`,
		`{"next_page_token": "` + fakePage + `"}`,
		`{"pageToken": "` + fakePage + `"}`,
		`{"page_token": "` + fakePage + `"}`,
		`{"prevPageToken": "` + fakePage + `"}`,
		`{"previous_page_token": "` + fakePage + `"}`,
		`{"cursorToken": "` + fakePage + `"}`,
		`{"cursor_token": "` + fakePage + `"}`,
		`{"syncToken": "` + fakePage + `"}`,
		`{"sync_token": "` + fakePage + `"}`,
		`{"resumeToken": "` + fakePage + `"}`,
		`{"resume_token": "` + fakePage + `"}`,
		`{"nextToken": "` + fakePage + `"}`,
		`\"continuationToken\":\"` + fakeCT + `\"`,
		`GET /v1/items?nextPageToken=` + fakePage + `&limit=50`,
	} {
		out, n := Mask(in, o)
		if n != 0 || out != in {
			t.Errorf("Path A Mask(%q) masked %d values: %q", in, n, out)
		}
	}

	// Path B: structured tool args / functionResponse.response (MaskJSON & ScrubJSON)
	respBody, err := json.Marshal(map[string]any{
		"contents": []any{
			map[string]any{
				"role": "user",
				"parts": []any{
					map[string]any{
						"functionResponse": map[string]any{
							"name": "list_files",
							"response": map[string]any{
								"items":                 []string{"a.txt"},
								"nextPageToken":         fakePage,
								"continuationToken":     fakeCT,
								"continuation_token":    fakeCT,
								"NextContinuationToken": fakeCT,
								"page_token":            fakePage,
								"cursor_token":          fakePage,
								"syncToken":             fakePage,
								"resume_token":          fakePage,
							},
						},
					},
				},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	masked, n := MaskJSON(respBody, Options{Secrets: true})
	if n != 0 || !strings.Contains(string(masked), fakePage) || !strings.Contains(string(masked), fakeCT) {
		t.Errorf("Path B MaskJSON masked %d values: %s", n, masked)
	}
	scrubbed := string(ScrubJSON(respBody))
	if !strings.Contains(scrubbed, fakePage) || !strings.Contains(scrubbed, fakeCT) {
		t.Errorf("Path B ScrubJSON redacted cursor tokens: %s", scrubbed)
	}

	// Path C: top-level Gemini protocol field continuationToken / continuation_token
	// stays untouched in MaskJSON even if the same value was previously placed in known.
	Forget()
	t.Cleanup(Forget)
	// Seed known directly via a real secret field carrying fakeCT.
	if _, n := Mask(`access_token="`+fakeCT+`"`, Options{Secrets: true}); n != 1 {
		t.Fatalf("expected access_token seed to mask once, got %d", n)
	}
	protoBody, err := json.Marshal(map[string]any{
		"contents": []any{
			map[string]any{"role": "user", "parts": []any{map[string]any{"text": "Reply OK"}}},
		},
		"continuationToken":  fakeCT,
		"continuation_token": fakeCT,
	})
	if err != nil {
		t.Fatal(err)
	}
	protoOut, pn := MaskJSON(protoBody, Options{Secrets: true})
	if pn != 0 || strings.Contains(string(protoOut), "{{SECRET_") || !strings.Contains(string(protoOut), fakeCT) {
		t.Errorf("Path C top-level continuationToken was masked (%d): %s", pn, protoOut)
	}
}

// Security guard: credential tokens and hybrid names with a credential qualifier
// must still be masked across Mask, SecretName, MaskJSON tool args, and ScrubJSON.
func TestCredentialTokensRemainSecrets(t *testing.T) {
	Forget()
	t.Cleanup(Forget)
	opaque := "Zx9qW7mP2kR4vN8bL1cY6tH3jF5sD0gA"
	for _, field := range []string{
		"access_token", "refresh_token", "session_token", "auth_token", "id_token", "api_token",
		"csrf_token", "xsrf_token",
		"page_access_token", "sync_auth_token", "session_resume_token",
		"oauth_continuation_token", "secret_page_token", "mysecret_next_token",
		"password_page_token", "api_next_token", "reset_token",
	} {
		if !SecretName(field) {
			t.Errorf("SecretName(%q) = false, want true", field)
		}
		line := `{"` + field + `": "` + opaque + `"}`
		if out, n := Mask(line, Options{Secrets: true}); n == 0 || strings.Contains(out, opaque) {
			t.Errorf("Mask(%q) did not mask credential: n=%d out=%q", field, n, out)
		}
		if out := string(ScrubJSON([]byte(line))); strings.Contains(out, opaque) {
			t.Errorf("ScrubJSON(%q) leaked credential: %s", field, out)
		}
	}
	// SecretHeader must still treat X-Csrf-Token and X-Auth-Token as secrets.
	for _, hdr := range []string{"X-Csrf-Token", "X-Xsrf-Token", "X-Auth-Token", "X-Session-Token"} {
		if !SecretHeader(hdr) {
			t.Errorf("SecretHeader(%q) = false, want true", hdr)
		}
	}
	// A real prefixed secret placed inside a cursor field must still be masked by shape.
	jwt := "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.SflKxwRJSMeKKF2QT4fwpMeJf36POk6yJV_adQssw5c"
	body := `{"contents":[{"role":"user","parts":[{"functionResponse":{"name":"f","response":{"nextPageToken":"` + jwt + `"}}}]}]}`
	if out, n := MaskJSON([]byte(body), Options{Secrets: true}); n == 0 || strings.Contains(string(out), jwt) {
		t.Errorf("prefixed JWT inside nextPageToken was not masked: n=%d out=%s", n, out)
	}
}
