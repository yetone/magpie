package catalog

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// A list that pages as Anthropic's does but takes no page over cap ids,
// refusing a bigger limit as Ant Digital's MaaS refuses one
// (maas-api.antdigital.com/v1/models?limit=1000, asked 2026-12-18 with no
// key: 400 {"type":"error","error":{"type":"invalid_request_error",
// "message":"limit must be between 1 and 100"}}). Its first page, asked
// with no limit, is 20 ids. Every limit asked is kept ("" for none).
type cappedList struct {
	mu     sync.Mutex
	l      pagedList
	cap    int
	status int    // the refusal's status, 400 when 0
	body   string // the refusal's body, Ant Digital's when ""
	limits []string
}

func (c *cappedList) serve(rw http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	lim := r.URL.Query().Get("limit")
	c.limits = append(c.limits, lim)
	c.mu.Unlock()
	if lim != "" {
		if n, err := strconv.Atoi(lim); err != nil || n < 1 || n > c.cap {
			status, body := c.status, c.body
			if status == 0 {
				status = http.StatusBadRequest
			}
			if body == "" {
				body = fmt.Sprintf(`{"type":"error","error":{"type":"invalid_request_error","message":"limit must be between 1 and %d"}}`, c.cap)
			}
			rw.Header().Set("Content-Type", "application/json")
			rw.WriteHeader(status)
			rw.Write([]byte(body))
			return
		}
	}
	c.l.serve(rw, r)
}

// Ledun on X: a custom provider at Ant Digital's MaaS listed no models,
// "no model list: …/v1/models?after_id=…&limit=1000: 400 Bad Request
// (limit must be between 1 and 100)". The page after the first was asked
// for 1000 ids, which the vendor refuses. It is asked again at the size
// the refusal names, and the pages after it at that size, so the whole
// list is read.
func TestFetchPagesAtTheSizeAVendorTakes(t *testing.T) {
	for _, tc := range []struct {
		cap    int
		limits []string
	}{
		// the first page as the list stands, the second refused at 1000
		// and asked again at 100, and the rest at 100 with no 1000 asked
		// again
		{100, []string{"", "1000", "100", "100", "100"}},
		// a size under 100 is taken from the vendor's words, not guessed
		{50, []string{"", "1000", "50", "50", "50", "50", "50"}},
	} {
		t.Run(strconv.Itoa(tc.cap), func(t *testing.T) {
			c := &cappedList{cap: tc.cap}
			c.l.n, c.l.size = 250, 20
			srv := httptest.NewServer(http.HandlerFunc(c.serve))
			defer srv.Close()

			ms, _, err := FetchAt(context.Background(), srv.URL+"/v1", "k", false, nil)
			if err != nil {
				t.Fatalf("a list capped at %d a page was not read: %v", tc.cap, err)
			}
			if got, want := ids(ms), claudeIDs(250); !slices.Equal(got, want) {
				t.Fatalf("listed %d models, want all %d: %v", len(got), len(want), got)
			}
			if !slices.Equal(c.limits, tc.limits) {
				t.Errorf("limits asked %q, want %q", c.limits, tc.limits)
			}
		})
	}
}

// A vendor whose refusal names no size of its own is asked at 100, and
// one that takes no limit at all is asked with none, its own page size.
func TestFetchPagesWithNoSizeWhenNoneIsTaken(t *testing.T) {
	// a validator's 422 with a body magpie reads no message from
	c := &cappedList{cap: 0, status: http.StatusUnprocessableEntity, body: `{"detail":[{"loc":["query","limit"],"msg":"extra fields not permitted"}]}`}
	c.l.n, c.l.size = 45, 20
	srv := httptest.NewServer(http.HandlerFunc(c.serve))
	defer srv.Close()

	ms, _, err := FetchAt(context.Background(), srv.URL+"/v1", "k", true, nil)
	if err != nil {
		t.Fatalf("a list that takes no limit was not read: %v", err)
	}
	if got, want := ids(ms), claudeIDs(45); !slices.Equal(got, want) {
		t.Fatalf("listed %v, want %v", got, want)
	}
	if want := []string{"", "1000", "100", "", ""}; !slices.Equal(c.limits, want) {
		t.Errorf("limits asked %q, want %q", c.limits, want)
	}
}

// A page refused for something other than its size is not asked again
// at another: a 400 about the id it carries on from, or any other status,
// ends the list as it did.
func TestFetchAsksNoSmallerPageForAnotherRefusal(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
	}{
		{"bad id", http.StatusBadRequest, `{"error":{"message":"no such model id: claude-20"}}`},
		{"server error", http.StatusInternalServerError, `{"error":{"message":"limit must be between 1 and 100"}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var limits []string
			var mu sync.Mutex
			l := &pagedList{n: 45, size: 20}
			srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
				mu.Lock()
				limits = append(limits, r.URL.Query().Get("limit"))
				mu.Unlock()
				if r.URL.Query().Get("after_id") != "" {
					rw.WriteHeader(tc.status)
					rw.Write([]byte(tc.body))
					return
				}
				l.serve(rw, r)
			}))
			defer srv.Close()

			// FetchURL asks the one list, so the questions are its own
			if _, err := FetchURL(context.Background(), srv.URL+"/v1/models", "k", true, nil); err == nil {
				t.Fatal("a list whose second page failed was read")
			}
			if want := []string{"", "1000"}; !slices.Equal(limits, want) {
				t.Errorf("limits asked %q, want %q: a refusal of something else was asked again", limits, want)
			}
		})
	}
}

// A relay's Gemini API that takes fewer than Google's 1000 a page is
// asked again at what it takes, the pages after at that size too.
func TestFetchGeminiPagesAtTheSizeARelayTakes(t *testing.T) {
	var mu sync.Mutex
	var asked []string
	const n = 150
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		mu.Lock()
		asked = append(asked, q.Get("pageSize"))
		mu.Unlock()
		size, err := strconv.Atoi(q.Get("pageSize"))
		if err != nil || size < 1 || size > 100 {
			rw.WriteHeader(http.StatusBadRequest)
			rw.Write([]byte(`{"error":{"code":400,"message":"pageSize must be between 1 and 100","status":"INVALID_ARGUMENT"}}`))
			return
		}
		start, _ := strconv.Atoi(q.Get("pageToken"))
		end := min(start+size, n)
		var b strings.Builder
		b.WriteString(`{"models":[`)
		for i := start + 1; i <= end; i++ {
			if i > start+1 {
				b.WriteByte(',')
			}
			fmt.Fprintf(&b, `{"name":"models/gemini-%d","supportedGenerationMethods":["generateContent"]}`, i)
		}
		b.WriteString(`]`)
		if end < n {
			fmt.Fprintf(&b, `,"nextPageToken":"%d"`, end)
		}
		b.WriteString(`}`)
		rw.Write([]byte(b.String()))
	}))
	defer srv.Close()

	ms, _, err := FetchGemini(context.Background(), srv.URL+"/v1beta", "k", nil)
	if err != nil {
		t.Fatalf("a Gemini list capped at 100 a page was not read: %v", err)
	}
	if len(ms) != n {
		t.Fatalf("listed %d models, want %d", len(ms), n)
	}
	if want := []string{"1000", "100", "100"}; !slices.Equal(asked, want) {
		t.Errorf("page sizes asked %q, want %q", asked, want)
	}
}
