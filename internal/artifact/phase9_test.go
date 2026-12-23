package artifact

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPhase9DecideShareRequestAndRevokeInviteLink(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("MAGPIE_SHARE_SITE", "")

	var decidedPath, decidedDecision, decidedRole string
	var revokedLinkID string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/shares":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "abcdefghijklmnop", "url": "http://" + r.Host + "/a/abcdefghijklmnop", "token": "tok_secret_9", "version": 1,
			})
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/api/shares/abcdefghijklmnop/requests/"):
			decidedPath = r.URL.Path
			var body struct {
				Decision string `json:"decision"`
				Role     string `json:"role"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			decidedDecision, decidedRole = body.Decision, body.Role
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "req123", "status": decidedDecision})
		case r.Method == http.MethodDelete && r.URL.Path == "/api/shares/abcdefghijklmnop/links":
			var body struct {
				ID string `json:"id"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			revokedLinkID = body.ID
			_ = json.NewEncoder(w).Encode(map[string]any{"deleted": true})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	t.Setenv("MAGPIE_SHARE_SITE", srv.URL)
	a, err := PublishPage(Publish{Page: []byte("<!doctype html><title>Share9</title><p>ok</p>")})
	if err != nil {
		t.Fatalf("PublishPage: %v", err)
	}
	if _, err := ShareLatest(context.Background(), a.ID); err != nil {
		t.Fatalf("ShareLatest: %v", err)
	}

	// Input validation guards.
	if err := DecideShareRequest(context.Background(), a.ID, "", "approve", "interact"); err == nil {
		t.Fatal("expected empty requestID error")
	}
	if err := DecideShareRequest(context.Background(), a.ID, "../bad", "approve", "interact"); err == nil {
		t.Fatal("expected traversal requestID error")
	}
	if err := DecideShareRequest(context.Background(), a.ID, "req123", "maybe", "interact"); err == nil {
		t.Fatal("expected invalid decision error")
	}
	if err := RevokeShareInviteLink(context.Background(), a.ID, "   "); err == nil {
		t.Fatal("expected empty linkID error")
	}

	// Valid approve + deny + revoke round-trips.
	if err := DecideShareRequest(context.Background(), a.ID, "req123", "approve", "comment"); err != nil {
		t.Fatalf("DecideShareRequest approve: %v", err)
	}
	if decidedPath != "/api/shares/abcdefghijklmnop/requests/req123" || decidedDecision != "approve" || decidedRole != "comment" {
		t.Fatalf("unexpected decide payload: path=%q decision=%q role=%q", decidedPath, decidedDecision, decidedRole)
	}
	if err := DecideShareRequest(context.Background(), a.ID, "req456", "deny", ""); err != nil {
		t.Fatalf("DecideShareRequest deny: %v", err)
	}
	if decidedPath != "/api/shares/abcdefghijklmnop/requests/req456" || decidedDecision != "deny" {
		t.Fatalf("unexpected deny payload: path=%q decision=%q", decidedPath, decidedDecision)
	}
	if err := RevokeShareInviteLink(context.Background(), a.ID, "lnk999"); err != nil {
		t.Fatalf("RevokeShareInviteLink: %v", err)
	}
	if revokedLinkID != "lnk999" {
		t.Fatalf("revokedLinkID=%q want lnk999", revokedLinkID)
	}
}
