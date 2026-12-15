package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// RainsFlyToDead on X: a test of every key says which models each key
// was turned away from, so the editor can narrow each key's own models.
// Only a refusal of the key for that model counts: a 401, 403 or 404
// that isn't a quota's, or a 400 saying the model isn't served. A rate
// limit, a balance spent, an outage, a malformed request or a dropped
// connection is no refusal; and a key refused every model is refused
// itself (a dead key), not its models.
func TestEveryKeyTellsTheModelsAKeyIsRefused(t *testing.T) {
	probeHome(t)
	answers := map[string]func(w http.ResponseWriter){
		"ok": func(w http.ResponseWriter) {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"choices":[{"message":{"content":"hi"}}]}`)
		},
		// DashScope's for a model the key's workspace isn't given
		"denied": func(w http.ResponseWriter) {
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprint(w, `{"error":{"message":"Model access denied.","type":"invalid_request_error","code":"Model.AccessDenied"}}`)
		},
		"gone": func(w http.ResponseWriter) {
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, `{"error":{"message":"The model does not exist or you do not have access to it.","code":"model_not_found"}}`)
		},
		"unknown": func(w http.ResponseWriter) {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error":{"message":"Model not exist.","type":"invalid_request_error"}}`)
		},
		"noauth": func(w http.ResponseWriter) {
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprint(w, `{"error":{"message":"this key has no permission for the model"}}`)
		},
		"rate": func(w http.ResponseWriter) {
			w.WriteHeader(http.StatusTooManyRequests)
			fmt.Fprint(w, `{"error":{"message":"Model access denied: rate limit"}}`)
		},
		"broke": func(w http.ResponseWriter) {
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprint(w, `{"error":{"message":"Access denied, insufficient balance","code":"Arrearage"}}`)
		},
		"down": func(w http.ResponseWriter) {
			w.WriteHeader(http.StatusServiceUnavailable)
			fmt.Fprint(w, `{"error":{"message":"model not available now"}}`)
		},
		"shape": func(w http.ResponseWriter) {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error":{"message":"max_tokens must be at least 16"}}`)
		},
		"cut": func(w http.ResponseWriter) {
			c, _, err := w.(http.Hijacker).Hijack()
			if err == nil {
				c.Close()
			}
		},
	}
	// what each key is answered for each model
	byKey := map[string]map[string]string{
		"sk-a":  {"m1": "ok", "m2": "denied", "m3": "gone", "m4": "unknown", "m5": "noauth", "m6": "rate", "m7": "broke", "m8": "down", "m9": "shape", "m10": "cut"},
		"sk-b":  {"m1": "ok", "m2": "ok", "m3": "ok", "m4": "ok", "m5": "ok", "m6": "ok", "m7": "ok", "m8": "ok", "m9": "ok", "m10": "ok"},
		"sk-ws": {}, // refused every model, 403
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Model string }
		_ = json.NewDecoder(r.Body).Decode(&in)
		key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		a := byKey[key][in.Model]
		if a == "" {
			a = "denied"
		}
		answers[a](w)
	}))
	t.Cleanup(srv.Close)
	models := []string{"m1", "m2", "m3", "m4", "m5", "m6", "m7", "m8", "m9", "m10"}
	p := Provider{ID: "relay", Name: "Relay", Chat: srv.URL + "/v1", Key: "sk-a",
		Keys: []KeyAccount{{Key: "sk-b"}, {Key: "sk-ws"}}, Models: models}
	ks := p.TestEveryKey(context.Background(), models)
	if len(ks) != 3 {
		t.Fatalf("keys: %+v", ks)
	}
	refused := func(k KeyTest) (out []string) {
		for _, r := range k.Results {
			if r.Refused {
				out = append(out, r.Model)
			}
			if r.Refused && r.OK {
				t.Errorf("%s answered and refused: %+v", r.Model, r)
			}
		}
		return out
	}
	if got := strings.Join(refused(ks[0]), " "); got != "m2 m3 m4 m5" {
		t.Errorf("sk-a refused %q, want m2 m3 m4 m5 (not the rate limit, the balance, the outage, the bad request or the dropped connection); results %+v", got, ks[0].Results)
	}
	if got := refused(ks[1]); len(got) != 0 {
		t.Errorf("sk-b answered everything, refused %v", got)
	}
	if got := refused(ks[2]); len(got) != 0 {
		t.Errorf("sk-ws answered nothing: refused itself, not its models; got %v", got)
	}
}
