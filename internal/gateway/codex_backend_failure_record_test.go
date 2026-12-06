package gateway

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// #7547: Codex received the backend's compaction refusal, but neither
// Usage Requests nor Recent calls had a row explaining that failure.
func TestCodexBackendFailureOutsideResponsesIsRecorded(t *testing.T) {
	for _, endpoint := range []string{"/responses/compact", "/memories"} {
		for _, tc := range []struct {
			name, body, why, errType string
			status                   int
		}{
			{"vendor", `{"error":{"message":"cannot complete this request","type":"invalid_request_error"}}`, "cannot complete this request", "invalid_request_error", 400},
			{"empty", "", "502", "", 502},
			{"plain", "temporarily unavailable", "temporarily unavailable", "", 503},
		} {
			t.Run(endpoint+"/"+tc.name, func(t *testing.T) {
				setup(t, provider.Chat, &fake{t: t})
				chatgpt(t, func(w http.ResponseWriter, r *http.Request) {
					io.Copy(io.Discard, r.Body)
					w.Header().Set("Content-Type", "application/json")
					w.Header().Set("X-Request-Id", "backend-failure-request")
					w.WriteHeader(tc.status)
					io.WriteString(w, tc.body)
				})
				s := New()
				req := httptest.NewRequest(http.MethodPost, CodexPath+endpoint, strings.NewReader(`{"model":"gpt-6.1-sol","input":[]}`))
				req.Header.Set("Authorization", "Bearer chatgpt-token")
				req.Header.Set("Session_id", "backend-failure-session")
				req.Header.Set("User-Agent", "codex_cli_rs/0.160.0")
				rec := httptest.NewRecorder()
				s.Handler().ServeHTTP(rec, req)
				if rec.Code != tc.status {
					t.Fatalf("response %d %s", rec.Code, rec.Body)
				}
				if tc.body != "" && rec.Body.String() != tc.body {
					t.Errorf("vendor's response changed: %q, want %q", rec.Body, tc.body)
				}
				rows := usage.Load(time.Time{})
				if len(rows) != 1 {
					t.Errorf("Usage Requests has %d rows, want one failure: %+v", len(rows), rows)
				} else {
					u := rows[0]
					if u.Status != tc.status || !strings.Contains(u.Error, tc.why) || u.ErrType != tc.errType || u.Endpoint != CodexPath+endpoint || u.RequestID != "backend-failure-request" {
						t.Errorf("failure details missing from Usage Requests: %+v", u)
					}
					if u.Provider != "openai" || u.Model != "gpt-6.1-sol" || u.Agent != "codex_cli_rs" || u.NativeSession != "backend-failure-session" || u.Input != 0 || u.Output != 0 {
						t.Errorf("failure attribution or tokens: %+v", u)
					}
					if u.PlainBytes == 0 || u.UpBytes == 0 || u.DownBytes != len(tc.body) {
						t.Errorf("failure network bytes missing: %+v", u)
					}
				}
				calls := s.Recent()
				if len(calls) != 1 {
					t.Errorf("Recent calls has %d rows, want one failure: %+v", len(calls), calls)
				} else if c := calls[0]; c.Status != tc.status || !strings.Contains(c.Error, tc.why) || c.Agent != "codex_cli_rs" || c.Model != "gpt-6.1-sol" {
					t.Errorf("failure details missing from Recent calls: %+v", c)
				}
				if routes := s.Trace(t.Context(), 0, 0).Routes; len(routes) != 0 {
					t.Errorf("non-turn failure opened a live route: %+v", routes)
				}
			})
		}
	}
}

func TestCodexBackendNonResponseAPIKeyFailureKeepsVendorMessage(t *testing.T) {
	setup(t, provider.Chat, &fake{t: t})
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Request-Id", "backend-key-failure")
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, `{"error":{"message":"Incorrect API key provided: sk-synth***","type":"invalid_request_error","code":"invalid_api_key"}}`)
	}))
	t.Cleanup(up.Close)
	was := codexAPIBase
	codexAPIBase = up.URL + "/v1"
	t.Cleanup(func() { codexAPIBase = was })
	s := New()
	req := httptest.NewRequest(http.MethodPost, CodexPath+"/responses/compact", strings.NewReader(`{"model":"gpt-6.1-sol","input":[]}`))
	req.Header.Set("Authorization", "Bearer sk-synthetic")
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), "Incorrect API key provided") {
		t.Fatalf("response %d %s", rec.Code, rec.Body)
	}
	if rows := usage.Load(time.Time{}); len(rows) != 1 || !strings.Contains(rows[0].Error, "Incorrect API key provided") || rows[0].ErrType != "invalid_request_error" || rows[0].RequestID != "backend-key-failure" {
		t.Errorf("Usage Requests lost the vendor's refusal: %+v", rows)
	}
	if calls := s.Recent(); len(calls) != 1 || !strings.Contains(calls[0].Error, "Incorrect API key provided") {
		t.Errorf("Recent calls lost the vendor's refusal: %+v", calls)
	}
}

// Successful non-turn backend calls remain outside the chat-call ledger.
func TestCodexBackendNonResponseSuccessIsNotAChatCall(t *testing.T) {
	setup(t, provider.Chat, &fake{t: t})
	const reply = `{"object":"response.compaction","output":[]}`
	chatgpt(t, func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, reply)
	})
	s := New()
	req := httptest.NewRequest(http.MethodPost, CodexPath+"/responses/compact", strings.NewReader(`{"model":"gpt-6.1-sol","input":[]}`))
	req.Header.Set("Authorization", "Bearer chatgpt-token")
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != 200 || rec.Body.String() != reply {
		t.Fatalf("response %d %s", rec.Code, rec.Body)
	}
	if rows := usage.Load(time.Time{}); len(rows) != 0 {
		t.Errorf("successful non-turn request became a chat call: %+v", rows)
	}
	if calls := s.Recent(); len(calls) != 0 {
		t.Errorf("successful non-turn request became a recent chat call: %+v", calls)
	}
}

func TestCodexBackendNonResponseTransportFailureIsRecorded(t *testing.T) {
	setup(t, provider.Chat, &fake{t: t})
	s := New()
	s.client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Body != nil {
			r.Body.Close()
		}
		return nil, errors.New("synthetic backend connection failure")
	})}
	req := httptest.NewRequest(http.MethodPost, CodexPath+"/responses/compact", strings.NewReader(`{"model":"gpt-6.1-sol","input":[]}`))
	req.Header.Set("Authorization", "Bearer chatgpt-token")
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != 502 || !strings.Contains(rec.Body.String(), "synthetic backend connection failure") {
		t.Fatalf("response %d %s", rec.Code, rec.Body)
	}
	if rows := usage.Load(time.Time{}); len(rows) != 1 || rows[0].Status != 502 || !strings.Contains(rows[0].Error, "synthetic backend connection failure") {
		t.Errorf("Usage Requests lost the connection failure: %+v", rows)
	}
	if calls := s.Recent(); len(calls) != 1 || calls[0].Status != 502 || !strings.Contains(calls[0].Error, "synthetic backend connection failure") {
		t.Errorf("Recent calls lost the connection failure: %+v", calls)
	}
}

func TestCodexBackendResponseFailureIsRecordedOnce(t *testing.T) {
	setup(t, provider.Chat, &fake{t: t})
	chatgpt(t, func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		io.WriteString(w, `{"error":{"message":"cannot complete this request","type":"invalid_request_error"}}`)
	})
	s := New()
	req := httptest.NewRequest(http.MethodPost, CodexPath+"/responses", strings.NewReader(`{"model":"gpt-6.1-sol","input":[]}`))
	req.Header.Set("Authorization", "Bearer chatgpt-token")
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("response %d %s", rec.Code, rec.Body)
	}
	if rows := usage.Load(time.Time{}); len(rows) != 1 || !strings.Contains(rows[0].Error, "cannot complete this request") {
		t.Errorf("turn failure must have exactly one ledger row: %+v", rows)
	}
	if calls := s.Recent(); len(calls) != 1 || !strings.Contains(calls[0].Error, "cannot complete this request") {
		t.Errorf("turn failure must have exactly one recent call: %+v", calls)
	}
	routeHasItsCall(t, s, http.StatusBadRequest)
}

func TestCodexBackendNonResponseFailureKeepsAccountAndKeyHolds(t *testing.T) {
	codexSignedIn(t, "spare@example.com")
	if err := provider.SetLoginOn("codex", "me@example.com", false); err != nil {
		t.Fatal(err)
	}
	var asks atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asks.Add(1)
		io.Copy(io.Discard, r.Body)
		if got := r.Header.Get("chatgpt-account-id"); got != "acct-2" {
			t.Errorf("compaction signed as %q, want the enabled account", got)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		io.WriteString(w, `{"error":{"message":"cannot compact this request","type":"invalid_request_error"}}`)
	}))
	t.Cleanup(up.Close)
	was := provider.CodexBase
	provider.CodexBase = up.URL + "/backend-api/codex"
	t.Cleanup(func() { provider.CodexBase = was })
	keys, secrets := newCaller(t, "Held")
	setAccount := func(account string) {
		t.Helper()
		if _, err := access.Update("accounts-key", access.Change{Key: keys[0].ID, Accounts: []string{account}}); err != nil {
			t.Fatal(err)
		}
	}
	s := New()
	post := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, CodexPath+"/responses/compact", strings.NewReader(`{"model":"gpt-5.5","input":[]}`))
		req.Header.Set("Authorization", "Bearer "+secrets[0])
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		return rec
	}
	setAccount("codex/spare@example.com")
	if rec := post(); rec.Code != http.StatusBadRequest || asks.Load() != 1 {
		t.Fatalf("allowed compaction: %d %s, asks %d", rec.Code, rec.Body, asks.Load())
	}
	if rows := usage.Load(time.Time{}); len(rows) != 1 || rows[0].Provider != "codex" || rows[0].ProviderAccount != "spare@example.com" || rows[0].CallerKeyID != keys[0].ID {
		t.Fatalf("failure lost the account or gateway key: %+v", rows)
	}
	setAccount("codex/me@example.com")
	if rec := post(); rec.Code != http.StatusForbidden || asks.Load() != 1 {
		t.Fatalf("held compaction reached the backend: %d %s, asks %d", rec.Code, rec.Body, asks.Load())
	}
	if calls := s.Recent(); len(calls) != 1 {
		t.Errorf("refused key added an upstream call: %+v", calls)
	}
}
