package probelog

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"testing"
	"time"
)

func catch(t *testing.T) *[]Row {
	t.Helper()
	var rows []Row
	old := Sink
	Sink = func(r Row) { rows = append(rows, r) }
	t.Cleanup(func() { Sink = old })
	return &rows
}

// A row keeps a URL's host and path, never its query (Gemini's ?key=) or
// its user:password; a GET says so; a provider not yet saved goes by its
// host; a context with no mark writes nothing.
func TestNoteKeepsNoSecret(t *testing.T) {
	rows := catch(t)
	ctx := WithModel(With(context.Background(), KindList, "", ""), "m")
	Note(ctx, "https://user:pw@api.example/v1beta/models?key=sk-1#x", http.MethodGet, time.Now(), 200, nil)
	Note(context.Background(), "https://api.example/v1", http.MethodPost, time.Now(), 200, nil)
	Note(With(context.Background(), KindTest, "relay", "me"), "https://api.example", http.MethodPost, time.Now(), 0, errors.New("dial: refused"))
	if len(*rows) != 2 {
		t.Fatalf("%+v", *rows)
	}
	a, b := (*rows)[0], (*rows)[1]
	if a.Host != "api.example" || a.Endpoint != "GET /v1beta/models" || a.Provider != "api.example" || a.Kind != KindList || a.Model != "m" {
		t.Errorf("%+v", a)
	}
	if b.Endpoint != "/" || b.Provider != "relay" || b.Account != "me" || b.Error != "dial: refused" || b.Model != "" {
		t.Errorf("%+v", b)
	}
}

// The transport writes a marked request down once, and none that a caller
// took or that has no mark; a kind set inside another replaces it and
// keeps the model.
func TestTransportOnce(t *testing.T) {
	rows := catch(t)
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) { rw.WriteHeader(http.StatusTeapot) }))
	defer srv.Close()
	c := &http.Client{Transport: Transport(http.DefaultTransport)}
	marked := WithModel(With(context.Background(), KindTest, "p", ""), "m")
	inner := With(marked, KindList, "p", "")
	for _, ctx := range []context.Context{marked, Taken(marked), context.Background(), inner} {
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL+"/x", nil)
		res, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
	}
	if len(*rows) != 2 || (*rows)[0].Status != http.StatusTeapot || (*rows)[0].Kind != KindTest || (*rows)[1].Kind != KindList || (*rows)[1].Model != "m" {
		t.Fatalf("%+v", *rows)
	}
	if Pending(Taken(marked)) || !Pending(inner) || Kind(inner) != KindList {
		t.Fatal("marks")
	}
}

// A model list that fails as the one before it did, at the same place, is
// written once an hour, not on each try (#8752: Ollama not running, its
// /api/tags asked every minute, a row a minute in usage.jsonl for good).
// Another outcome, another place, or a list that answered in between is
// written at once.
func TestFailedListWrittenOnceAnHour(t *testing.T) {
	rows := catch(t)
	refused := errors.New("dial tcp [::1]:11434: connect: connection refused")
	at := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	ollama := With(context.Background(), KindList, "ollama-repeat", "")
	tags := "http://localhost:11434/api/tags"
	for i := range 60 {
		Note(ollama, tags, http.MethodGet, at.Add(time.Duration(i)*time.Minute), 0, refused)
	}
	if len(*rows) != 1 {
		t.Fatalf("an hour of the same failure wrote %d rows, want 1", len(*rows))
	}
	Note(ollama, tags, http.MethodGet, at.Add(time.Hour), 0, refused) // an hour on
	Note(ollama, tags, http.MethodGet, at.Add(time.Hour+time.Minute), 500, nil)
	Note(With(context.Background(), KindList, "other-repeat", ""), tags, http.MethodGet, at.Add(time.Hour+time.Minute), 500, nil)
	Note(ollama, tags, http.MethodGet, at.Add(time.Hour+2*time.Minute), 200, nil) // it answered
	Note(ollama, tags, http.MethodGet, at.Add(time.Hour+3*time.Minute), 500, nil)
	// a Test that fails the same way is written each time it is asked for
	test := With(context.Background(), KindTest, "ollama-repeat", "")
	Note(test, tags, http.MethodGet, at, 0, refused)
	Note(test, tags, http.MethodGet, at, 0, refused)
	var got []string
	for _, r := range *rows {
		got = append(got, r.Kind+" "+r.Provider+" "+strconv.Itoa(r.Status))
	}
	want := []string{"model_list ollama-repeat 0", "model_list ollama-repeat 0", "model_list ollama-repeat 500", "model_list other-repeat 500",
		"model_list ollama-repeat 200", "model_list ollama-repeat 500", "provider_test ollama-repeat 0", "provider_test ollama-repeat 0"}
	if !slices.Equal(got, want) {
		t.Fatalf("rows %q\nwant %q", got, want)
	}
}
