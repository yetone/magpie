package gateway

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/artifact"
)

// The viewer shares a page on the local network and stops it; the page's
// own script, which has a token too, has no part in that. In a container
// the choice says why it isn't one.
func TestArtifactShellLAN(t *testing.T) {
	h := artifacts(t)
	was := artifact.LANContained
	t.Cleanup(func() { artifact.LANContained = was })
	id := publishFor(t, h, nil)
	shell, _ := artifact.ShellToken(id)
	page, _ := artifact.PageToken(id)
	ask := func(token, op string) (int, artifact.LANState) {
		t.Helper()
		w := shellCall(h, id, token, op)
		var st artifact.LANState
		json.Unmarshal(w.Body.Bytes(), &st)
		return w.Code, st
	}
	for _, op := range []string{"lan", "lan-on", "lan-off"} {
		if n, _ := ask(page, op); n != http.StatusForbidden {
			t.Errorf("%s from the page: %d", op, n)
		}
	}
	if l, err := artifact.LANShared(id); l != nil || err != nil {
		t.Fatal(l, err)
	}

	artifact.LANContained = func() bool { return true }
	if n, st := ask(shell, "lan"); n != 200 || st.On || st.Cant != "container" {
		t.Errorf("in a container: %d %+v", n, st)
	}
	if n, _ := ask(shell, "lan-on"); n == 200 {
		t.Error("shared from a container")
	}
	artifact.LANContained = func() bool { return false }
	if artifact.LANCant() != "" {
		t.Skip("this computer has no address on a local network")
	}
	if n, _ := ask(shell, "lan-on"); n != 200 {
		t.Fatalf("shared: %d", n)
	}
	if l, err := artifact.LANShared(id); l == nil || err != nil {
		t.Fatal(l, err)
	} else {
		list, _ := artifactsCall(t, h, "list_artifacts", map[string]any{})
		one, _ := artifactsCall(t, h, "read_artifact", map[string]any{"id": id})
		if !strings.Contains(list, id) || strings.Contains(list+one, l.Token) {
			t.Error("an agent's tools tell the link, or not even the page")
		}
	}
	if n, st := ask(shell, "lan-off"); n != 200 || st.On {
		t.Errorf("stopped: %d %+v", n, st)
	}
	if l, err := artifact.LANShared(id); l != nil || err != nil {
		t.Error(l, err)
	}
}

// The gateway itself serves nothing of it: a shared page's link is none
// there, whoever asks.
func TestArtifactLANLinkIsNotTheGateways(t *testing.T) {
	h := artifacts(t)
	was := artifact.LANContained
	t.Cleanup(func() { artifact.LANContained = was })
	artifact.LANContained = func() bool { return false }
	if artifact.LANCant() != "" {
		t.Skip("this computer has no address on a local network")
	}
	id := publishFor(t, h, nil)
	if err := artifact.ShareLAN(id); err != nil {
		t.Fatal(err)
	}
	l, err := artifact.LANShared(id)
	if err != nil || l == nil {
		t.Fatal(l, err)
	}
	for _, from := range []string{"127.0.0.1:50001", "192.168.1.9:50001"} {
		for _, at := range []string{"/" + l.Token + "/", "/p/" + l.Token + "/1/", ArtifactPagePath + l.Token + "/"} {
			r := httptest.NewRequest(http.MethodGet, at, nil)
			r.RemoteAddr, r.Host = from, "127.0.0.1:3425"
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code == http.StatusOK && strings.Contains(w.Body.String(), "<title>") {
				t.Errorf("%s to %s: %d", at[:3], from, w.Code)
			}
		}
	}
}
