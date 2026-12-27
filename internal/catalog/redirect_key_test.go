package catalog

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// A model list that redirects to another origin is asked no further: the
// key and the provider's own headers stay with the address they were set
// for, on every kind of list, and the error names where it points, without
// the query.
func TestAListsKeyStaysAtItsOrigin(t *testing.T) {
	var reached atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached.Add(1)
		t.Errorf("%s reached the other host with %v", r.URL, r.Header)
		w.Write([]byte(`{"data":[{"id":"theirs"}]}`))
	}))
	defer other.Close()
	for _, code := range []int{301, 302, 307, 308} {
		vendor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, other.URL+"/list?sig=QUERYSECRET", code)
		}))
		own := map[string]string{"X-Own-Key": "mine"}
		for name, ask := range map[string]func() error{
			"openai": func() error {
				_, _, err := FetchAt(context.Background(), vendor.URL, "sk-1", false, own)
				return err
			},
			"anthropic": func() error {
				_, _, err := FetchAt(context.Background(), vendor.URL, "sk-1", true, own)
				return err
			},
			"gemini": func() error {
				_, _, err := FetchGemini(context.Background(), vendor.URL, "sk-1", own)
				return err
			},
			"dashscope": func() error {
				_, err := DashScopeEmbedders(context.Background(), vendor.URL, "sk-1", own)
				return err
			},
		} {
			err := ask()
			if err == nil {
				t.Errorf("%d %s: the other host's list was taken", code, name)
			} else if !strings.Contains(err.Error(), "it redirects to "+other.URL+"/list, where the key isn't sent") || strings.Contains(err.Error(), "QUERYSECRET") {
				t.Errorf("%d %s: %v", code, name, err)
			}
		}
		vendor.Close()
	}
	if n := reached.Load(); n != 0 {
		t.Fatalf("%d requests reached the other host", n)
	}
}

// One to the vendor's own origin is followed, with the key.
func TestAListsOwnRedirectIsFollowed(t *testing.T) {
	vendor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/new/models" {
			http.Redirect(w, r, "/new/models", http.StatusFound)
			return
		}
		if r.Header.Get("Authorization") != "Bearer sk-1" || r.Header.Get("X-Own-Key") != "mine" {
			t.Errorf("headers %v", r.Header)
		}
		w.Write([]byte(`{"data":[{"id":"m1"}]}`))
	}))
	defer vendor.Close()
	ms, _, err := FetchAt(context.Background(), vendor.URL, "sk-1", false, map[string]string{"X-Own-Key": "mine"})
	if err != nil || len(ms) != 1 || ms[0].ID != "m1" {
		t.Fatalf("%v %v", ms, err)
	}
}
