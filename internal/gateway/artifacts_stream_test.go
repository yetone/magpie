package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/yetone/magpie/internal/artifact"
)

// pageStreamOn dials one of an artifact's streams as a page does, and
// has each event told.
func pageStreamOn(t *testing.T, srv *httptest.Server, at, origin string) (<-chan string, *http.Response, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ws, res, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+at, &websocket.DialOptions{HTTPHeader: http.Header{"Origin": {origin}}})
	if err != nil {
		return nil, res, err
	}
	in := make(chan string, 64)
	go func() {
		defer close(in)
		for {
			_, b, err := ws.Read(context.Background())
			if err != nil {
				return
			}
			in <- string(b)
		}
	}()
	t.Cleanup(func() { ws.CloseNow() })
	return in, res, nil
}

// toldOn waits for an event with want in it; those before it are skipped.
func toldOn(t *testing.T, in <-chan string, want string) {
	t.Helper()
	timeout := time.After(10 * time.Second)
	for {
		select {
		case m, ok := <-in:
			if !ok {
				t.Fatalf("closed waiting for %s", want)
			}
			if !json.Valid([]byte(m)) {
				t.Fatalf("not JSON: %s", m)
			}
			if strings.Contains(m, want) {
				return
			}
		case <-timeout:
			t.Fatalf("not told %s", want)
		}
	}
}

// Each stream an artifact's page or its viewer holds is answered as a
// WebSocket, which isn't one of the six connections a browser keeps to a
// host (chiyan171, #9043): told each change, refused without its token or
// from another site, and ended with the gateway.
func TestArtifactStreamsAreWebSockets(t *testing.T) {
	artifacts(t)
	s := New()
	srv := httptest.NewServer(lanGuard(s.Handler()))
	t.Cleanup(srv.Close)
	source, err := artifact.PublishPage(artifact.Publish{Page: []byte("<title>Source</title>"), Capabilities: artifact.Capabilities{"db": json.RawMessage(`{}`)}})
	if err != nil {
		t.Fatal(err)
	}
	caps := artifact.Capabilities{
		"db": json.RawMessage(`{}`), "artifact": json.RawMessage(`{}`), "session": json.RawMessage(`{}`), "server": json.RawMessage(`{}`),
		"desktop": json.RawMessage(`{}`), "reads": json.RawMessage(`{"sources":{"src":"` + source.ID + `"}}`),
	}
	a, err := artifact.PublishPage(artifact.Publish{Page: []byte("<title>Streams</title>"), Capabilities: caps})
	if err != nil {
		t.Fatal(err)
	}
	page, err := artifact.PageToken(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	shell, err := artifact.ShellToken(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	who, err := artifact.LocalViewer()
	if err != nil {
		t.Fatal(err)
	}
	set := func(id string) func() error {
		return func() error {
			db, err := artifact.OpenDB(id, 0, who)
			if err != nil {
				return err
			}
			return db.Set("notes/n1", map[string]any{"text": "hi"})
		}
	}
	api := ArtifactPagePath + a.ID + "/_api"
	streams := []struct {
		at, token string
		change    func() error
		want      string
	}{
		{"/events?v=1", page, set(a.ID), `{"paths":["notes/n1"]}`},
		{"/reads/events?alias=src", page, set(source.ID), `"paths":["notes/n1"]`},
		{"/session/events?", page, func() error {
			_, err := artifact.SessionAppend(a.ID, artifact.SessionMessage{Role: "user", Text: "hello there"})
			return err
		}, `"text":"hello there"`},
		{"/server/events?", page, func() error {
			_, err := artifact.SyncServerOps(context.Background(), a.ID, 0, 0, []artifact.ServerOp{{ID: "op1", Kind: "set", Key: "k", Value: 1}}, who)
			return err
		}, `{"seq":1}`},
		{"/desktop/events?", shell, func() error {
			desktopStateOf(a.ID, nil).emit(desktopEvent{ID: "p1", Event: "exit", Payload: 0})
			return nil
		}, `"event":"exit"`},
		{"/shell?", shell, func() error {
			_, err := artifact.PublishPage(artifact.Publish{ID: a.ID, Page: []byte("<title>Streams</title>second")})
			return err
		}, `{"version":2}`},
	}
	var open []<-chan string
	for _, st := range streams {
		origin, foreign := "null", "https://evil.example"
		if st.token == shell {
			origin = srv.URL
			// the page in the viewer's frame isn't the viewer
			if _, res, err := pageStreamOn(t, srv, api+st.at+"&t="+shell, "null"); err == nil || res == nil || res.StatusCode != http.StatusForbidden {
				t.Errorf("%s from a page's own origin: %v", st.at, err)
			}
		}
		if _, res, err := pageStreamOn(t, srv, api+st.at+"&t="+st.token, foreign); err == nil || res == nil || res.StatusCode != http.StatusForbidden {
			t.Errorf("%s from another site: %v", st.at, err)
		}
		if _, res, err := pageStreamOn(t, srv, api+st.at+"&t=x"+st.token[1:], origin); err == nil || res == nil || res.StatusCode != http.StatusForbidden {
			t.Errorf("%s without its token: %v", st.at, err)
		}
		in, _, err := pageStreamOn(t, srv, api+st.at+"&t="+st.token, origin)
		if err != nil {
			t.Fatalf("%s: %v", st.at, err)
		}
		if err := st.change(); err != nil {
			t.Fatalf("%s: %v", st.at, err)
		}
		toldOn(t, in, st.want)
		open = append(open, in)
	}
	// the page that publishes itself hears the version too
	toldOn(t, open[0], `{"version":2}`)
	// opened after all that, as by a page that lost its stream, these three
	// say where things are: the newest version, every message, the
	// server's seq. For the others the page reads again itself.
	for _, st := range []struct{ at, want string }{
		{"/events?v=1", `{"version":2}`}, {"/session/events?", `"text":"hello there"`}, {"/server/events?", `{"seq":1}`},
	} {
		in, _, err := pageStreamOn(t, srv, api+st.at+"&t="+page, "null")
		if err != nil {
			t.Fatalf("%s: %v", st.at, err)
		}
		toldOn(t, in, st.want)
		open = append(open, in)
	}

	s.endStreams()
	timeout := time.After(10 * time.Second)
	for i, in := range open {
		for ended := false; !ended; {
			select {
			case _, ok := <-in:
				ended = !ok
			case <-timeout:
				t.Fatalf("stream %d outlived the gateway's end", i)
			}
		}
	}
}
