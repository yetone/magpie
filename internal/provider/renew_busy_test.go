package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// A renewal the vendor answers 429 (its rate limit), 5xx or not at all
// says nothing of the sign-in, which stays signed in: only the vendor
// turning the token away signs it out (AGI_on_the_way on X: a used-up
// account read as signed out). The words the GUI takes for a sign-in gone
// (signInGone, app.js's SIGN_IN_GONE) and "signed out" are kept for a
// refusal, which still says so.
func TestBusyRenewalIsNoSignOut(t *testing.T) {
	said := func(err error) bool {
		return err != nil && (strings.Contains(err.Error(), "signed out") || signInGone.MatchString(err.Error()) ||
			strings.Contains(err.Error(), "sign in to Copilot again") || strings.Contains(err.Error(), "sign in to it again"))
	}

	t.Run("Copilot's session trade", func(t *testing.T) {
		status := lapsedCopilot(t)
		for _, code := range []int{http.StatusTooManyRequests, http.StatusInternalServerError, http.StatusServiceUnavailable} {
			status.Store(int32(code))
			err := copilotTrade(t, "hubot")
			if err == nil || said(err) {
				t.Fatalf("%d: %v", code, err)
			}
			if l := copilotLapsedOf(t, "hubot"); l != "" {
				t.Fatalf("%d: the account reads %q", code, l)
			}
		}
		status.Store(http.StatusUnauthorized)
		if err := copilotTrade(t, "hubot"); !said(err) {
			t.Fatalf("401: %v", err)
		}
		if l := copilotLapsedOf(t, "hubot"); l != copilotLapsedText {
			t.Fatalf("401: the account reads %q", l)
		}
	})

	google := func(t *testing.T, code int) string {
		t.Helper()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(code)
			if code == http.StatusBadRequest {
				w.Write([]byte(`{"error":"invalid_grant","error_description":"Token has been expired or revoked."}`))
				return
			}
			w.Write([]byte(`{"error":"rate_limit_exceeded","error_description":"Quota exceeded for quota metric 'Token requests'"}`))
		}))
		t.Cleanup(srv.Close)
		old := googleTokenURL
		googleTokenURL = srv.URL
		t.Cleanup(func() { googleTokenURL = old })
		return srv.URL
	}
	busy := []int{http.StatusTooManyRequests, http.StatusRequestTimeout, http.StatusInternalServerError, http.StatusServiceUnavailable}

	t.Run("Gemini's token", func(t *testing.T) {
		g := googleAccount{app: geminiApp, user: "me@example.com", own: true,
			auth: googleAuth{AccessToken: "old", RefreshToken: "r-gemini", Expiry: time.Now().Add(-time.Minute).UnixMilli()}}
		for _, code := range busy {
			google(t, code)
			if _, err := g.token(context.Background()); err == nil || said(err) {
				t.Fatalf("%d: %v", code, err)
			}
		}
		// Google not reached at all
		dead := httptest.NewServer(http.NotFoundHandler())
		dead.Close()
		old := googleTokenURL
		googleTokenURL = dead.URL
		_, err := g.token(context.Background())
		googleTokenURL = old
		if err == nil || said(err) {
			t.Fatalf("unreached: %v", err)
		}
		google(t, http.StatusBadRequest)
		if _, err := g.token(context.Background()); !said(err) {
			t.Fatalf("400 invalid_grant: %v", err)
		}
	})

	t.Run("Antigravity's renewal", func(t *testing.T) {
		raw := agyValue("b@x.com", "rb", "acc-b", time.Now().Add(-time.Minute))
		for _, code := range busy {
			google(t, code)
			if _, err := agyRenew(context.Background(), raw); err == nil || said(err) {
				t.Fatalf("%d: %v", code, err)
			}
		}
		google(t, http.StatusBadRequest)
		if _, err := agyRenew(context.Background(), raw); !said(err) {
			t.Fatalf("400 invalid_grant: %v", err)
		}
	})
}
