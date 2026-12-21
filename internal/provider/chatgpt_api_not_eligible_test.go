package provider

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// siwcNotEligibleSaid is OpenAI's words for a ChatGPT account it won't let
// share its plan through the API, as zyh6036's model test showed them on
// X (a ChatGPT Pro account, signed in fine): "403 · The ChatGPT user is
// not eligible for subscription sharing.". OpenAI's docs name its code,
// subscription_sharing_user_not_eligible; a refusal before the stream may
// come as a detail string alone.
const siwcNotEligibleSaid = "The ChatGPT user is not eligible for subscription sharing."

// siwcNotEligibleBodies are the shapes that refusal can come in: the
// message as an error's, with and without its code, and as a detail.
var siwcNotEligibleBodies = map[string]string{
	"error":         `{"error":{"message":"` + siwcNotEligibleSaid + `","type":"invalid_request_error","param":null,"code":"subscription_sharing_user_not_eligible"}}`,
	"error no code": `{"error":{"message":"` + siwcNotEligibleSaid + `","type":"invalid_request_error","param":null,"code":null}}`,
	"detail":        `{"detail":"` + siwcNotEligibleSaid + `"}`,
	"detail code":   `{"detail":{"code":"subscription_sharing_user_not_eligible"}}`,
}

// A ChatGPT API account's refusal as not eligible says what it means and
// what works instead, whatever shape OpenAI sent it in; other refusals
// and other words aren't read so.
func TestChatGPTAPINotEligibleExplained(t *testing.T) {
	for name, body := range siwcNotEligibleBodies {
		if got := siwcExplain(403, []byte(body)); got != SIWCNotEligibleHint {
			t.Errorf("%s: explained %q", name, got)
		}
		if !SIWCNotEligible(403, []byte(body)) {
			t.Errorf("%s: not read as not eligible", name)
		}
	}
	for _, c := range []struct {
		status int
		body   string
	}{
		{200, siwcNotEligibleBodies["error"]},
		{500, siwcNotEligibleBodies["detail"]},
		{403, `{"error":{"message":"You are not allowed to sample from this model","type":"invalid_request_error","code":null}}`},
		{403, `{"detail":"subscription_sharing_user_unavailable"}`},
		// OpenAI's 400 quotes a bad value back: the caller's words, not a
		// ruling on the account
		{400, `{"error":{"message":"Invalid value: 'The ChatGPT user is not eligible for subscription sharing.'.","type":"invalid_request_error","param":"include","code":"invalid_value"}}`},
		{400, `{"detail":"Invalid value 'subscription_sharing_user_not_eligible' for include"}`},
		{422, siwcNotEligibleBodies["detail"]},
		{400, siwcNotEligibleBodies["error no code"]},
	} {
		if SIWCNotEligible(c.status, []byte(c.body)) {
			t.Errorf("%d %s read as not eligible", c.status, c.body)
		}
		if siwcExplain(c.status, []byte(c.body)) == SIWCNotEligibleHint {
			t.Errorf("%d %s explained as not eligible", c.status, c.body)
		}
	}
	for _, w := range []string{"ChatGPT subscription", "signing in again won't change it"} {
		if !strings.Contains(SIWCNotEligibleHint, w) {
			t.Errorf("the hint doesn't say %q: %s", w, SIWCNotEligibleHint)
		}
	}
	// the GUI translates what follows the last " — " (tHint): the hint is
	// one piece
	if strings.Contains(SIWCNotEligibleHint, " — ") {
		t.Errorf("the hint has a dash the GUI splits at: %s", SIWCNotEligibleHint)
	}
}

// The model test of a ChatGPT API account OpenAI won't let share its plan
// says why and what works instead after OpenAI's words, on every model
// (zyh6036 on X: "4 of 4 models didn't answer; gpt-6.3-astra: 403 · The
// ChatGPT user is not eligible for subscription sharing." and no more).
func TestChatGPTAPINotEligibleModelTest(t *testing.T) {
	f := newFakeOpenAI(t)
	signInVia(t, f, "oaiapp_1", same)
	for name, body := range siwcNotEligibleBodies {
		t.Run(name, func(t *testing.T) {
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				io.Copy(io.Discard, r.Body)
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusForbidden)
				io.WriteString(w, body)
			}))
			defer api.Close()
			defer SIWCForTest(f.auth.URL, api.URL+"/v1")()
			p, ok := siwcAccount()
			if !ok {
				t.Fatal("no ChatGPT API account")
			}
			rs := p.TestModels(context.Background(), []string{"gpt-6.3-astra", "gpt-5.5"})
			for _, r := range rs {
				if r.OK || r.Status != 403 {
					t.Fatalf("%s: %+v", r.Model, r)
				}
				if !strings.HasSuffix(r.Error, " — "+SIWCNotEligibleHint) {
					t.Errorf("%s: %q doesn't say what it means", r.Model, r.Error)
				}
				if name != "detail code" && !strings.Contains(r.Error, siwcNotEligibleSaid) {
					t.Errorf("%s: OpenAI's words left out: %q", r.Model, r.Error)
				}
			}
		})
	}
}
