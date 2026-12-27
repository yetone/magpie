package library

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// A server's own headers are its user's: a check, or the hub's session,
// that is redirected to another origin stops there, whatever the header
// is called, and says where the server points. A server with none may
// have moved, and is followed.
func TestAServersHeadersStayAtItsOrigin(t *testing.T) {
	for _, own := range []string{"Authorization", "X-Api-Key", "Mcp-Api-Key"} {
		for _, code := range []int{307, 308} {
			t.Run(fmt.Sprintf("%s %d", own, code), func(t *testing.T) {
				other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					t.Errorf("%s %s reached the other host with %v", r.Method, r.URL, r.Header)
				}))
				defer other.Close()
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					http.Redirect(w, r, other.URL+"/mcp?t=QUERYSECRET", code)
				}))
				defer srv.Close()
				s := &Server{Name: "r", Transport: "http", URL: srv.URL + "/mcp", Headers: map[string]string{own: "k"}}
				h := CheckServer(context.Background(), s)
				if h.State != "error" || h.Code != code || !strings.Contains(h.Detail, "it redirects to "+other.URL+"/mcp, where its headers and sign-in aren't sent") || strings.Contains(h.Detail, "QUERYSECRET") {
					t.Errorf("got %+v", h)
				}
				ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
				defer cancel()
				if c, err := dialHub(ctx, s, func() {}); err == nil {
					c.close()
					t.Error("the hub took the other host for the server")
				}
			})
		}
	}
	t.Run("none", func(t *testing.T) {
		var seen http.Header
		other := httptest.NewServer(mcpHandler(t, false, &seen))
		defer other.Close()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
		}))
		defer srv.Close()
		if h := CheckServer(context.Background(), &Server{Name: "r", Transport: "http", URL: srv.URL}); h.State != "ok" || h.Tools != 2 {
			t.Errorf("a server that moved, with no headers of the user's: %+v", h)
		}
	})
}

// An SSE server's stream names where to post to: another origin than the
// server's is refused, with nothing sent there.
func TestAnSSEServerPostsToItself(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("%s %s reached the other host with %v", r.Method, r.URL, r.Header)
	}))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "event: endpoint\ndata: %s/messages?session=1\n\n", other.URL)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer srv.Close()
	defer srv.CloseClientConnections()
	s := &Server{Name: "r", Transport: "sse", URL: srv.URL + "/sse", Headers: map[string]string{"X-Api-Key": "k"}}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if h := CheckServer(ctx, s); h.State != "error" || !strings.Contains(h.Detail, errEndpoint.Error()+" ("+other.URL+")") {
		t.Errorf("got %+v", h)
	}
	if c, err := dialSSE(ctx, s, func() {}); err == nil {
		c.close()
		t.Error("the hub posts to the other host")
	} else if !strings.Contains(err.Error(), errEndpoint.Error()) {
		t.Errorf("%v", err)
	}
}

// Every header a check itself sends is one the protocol has, so that a
// server without headers of the user's is told apart from one with.
func TestOwnHeaders(t *testing.T) {
	for _, k := range []string{"accept", "Content-Type", "User-Agent", "Mcp-Session-Id", "MCP-Protocol-Version", "Mcp-Method", "Mcp-Name", "Mcp-Param-Region"} {
		h := http.Header{}
		h.Set(k, "v")
		if ownHeaders(h) {
			t.Errorf("%s is the user's own", k)
		}
	}
	for _, k := range []string{"Authorization", "Cookie", "X-Api-Key", "Mcp-Api-Key", "Mcp-Token", "Mcp-Session-Id-2"} {
		h := http.Header{}
		h.Set(k, "v")
		if !ownHeaders(h) {
			t.Errorf("%s is the protocol's", k)
		}
	}
}
