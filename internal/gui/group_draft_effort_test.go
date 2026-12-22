package gui

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// The model that drafts a routing group is asked at the level picked for
// it (chen on Discord: Smart create took a model and no level), fitted to
// the model's own levels, and with none picked it drafts with thinking
// off as before. Settings names the model's levels and the one it is
// asked at, for Smart create's and Group drafting's pickers, and a save
// that doesn't send the level keeps it.
func TestGroupDraftAskedAtItsLevel(t *testing.T) {
	sandboxHome(t)
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	levels := []string{"none", "low", "medium", "high"}
	var mu sync.Mutex
	var sent []string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		effort := gjson.GetBytes(body, "reasoning_effort").String()
		mu.Lock()
		sent = append(sent, effort)
		mu.Unlock()
		if effort != "" && !slices.Contains(levels, effort) {
			w.WriteHeader(http.StatusBadRequest)
			io.WriteString(w, `{"error":{"message":"unsupported reasoning effort"}}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, chatReply(`{"name":"Mine","members":["dt/think"]}`, "stop"))
	}))
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "dt", Name: "DT", Chat: up.URL + "/v1", Models: []string{"think"}, Key: "k"}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive("dt", up.URL+"/v1", []catalog.Model{{ID: "think", Reasoning: true, Efforts: levels}}); err != nil {
		t.Fatal(err)
	}
	prev := served.Swap(gateway.New())
	t.Cleanup(func() { served.Store(prev) })
	save := func(body string) {
		t.Helper()
		w := httptest.NewRecorder()
		Handler(nil, nil).ServeHTTP(w, httptest.NewRequest("POST", "/api/settings", strings.NewReader(body)))
		if w.Code != http.StatusOK {
			t.Fatalf("save %s: %d %s", body, w.Code, w.Body)
		}
	}
	asked := func(what string) string {
		t.Helper()
		mu.Lock()
		sent = nil
		mu.Unlock()
		if _, err := draftAsk(context.Background(), "dt/think", "draft a group", "fast and cheap"); err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		mu.Lock()
		defer mu.Unlock()
		if len(sent) != 1 {
			t.Fatalf("%s: asked %d times: %q", what, len(sent), sent)
		}
		return sent[0]
	}
	read := func() (st struct {
		GroupDraftEffort, GroupDraftEffortNow string
		GroupDraftEfforts                     []string
	}) {
		t.Helper()
		w := httptest.NewRecorder()
		Handler(nil, nil).ServeHTTP(w, httptest.NewRequest("GET", "/api/settings", nil))
		if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil {
			t.Fatal(err)
		}
		return
	}

	save(`{"theme":"light","lang":"en","groupDraft":"dt/think"}`)
	if e := asked("nothing picked"); e != "none" {
		t.Fatalf("nothing picked: asked at %q, want thinking off (none)", e)
	}
	if st := read(); !slices.Equal(st.GroupDraftEfforts, levels) || st.GroupDraftEffortNow != "" || st.GroupDraftEffort != "" {
		t.Fatalf("nothing picked: %+v", st)
	}
	save(`{"theme":"light","lang":"en","groupDraft":"dt/think","groupDraftEffort":"high"}`)
	if e := asked("high"); e != "high" {
		t.Fatalf("high picked: asked at %q", e)
	}
	if st := read(); st.GroupDraftEffort != "high" || st.GroupDraftEffortNow != "high" {
		t.Fatalf("high picked: %+v", st)
	}
	// another page's save, which doesn't send it, keeps it
	save(`{"theme":"dark","lang":"en","groupDraft":"dt/think"}`)
	if v := settings.Load().GroupDraftEffort; v != "high" {
		t.Fatalf("another save dropped the level: %q", v)
	}
	// a level the model hasn't is fitted to the nearest it has
	save(`{"theme":"dark","lang":"en","groupDraft":"dt/think","groupDraftEffort":"xhigh"}`)
	if e := asked("xhigh"); e != "high" {
		t.Fatalf("xhigh picked: asked at %q, want the model's high", e)
	}
	if st := read(); st.GroupDraftEffort != "xhigh" || st.GroupDraftEffortNow != "high" {
		t.Fatalf("xhigh picked: %+v", st)
	}
	// not a level: refused, the one saved kept
	w := httptest.NewRecorder()
	Handler(nil, nil).ServeHTTP(w, httptest.NewRequest("POST", "/api/settings", strings.NewReader(`{"theme":"dark","lang":"en","groupDraftEffort":"turbo"}`)))
	if w.Code == http.StatusOK || settings.Load().GroupDraftEffort != "xhigh" {
		t.Fatalf("not a level: %d, saved %q", w.Code, settings.Load().GroupDraftEffort)
	}
	// Default again: thinking off again
	save(`{"theme":"dark","lang":"en","groupDraft":"dt/think","groupDraftEffort":""}`)
	if e := asked("Default"); e != "none" {
		t.Fatalf("Default: asked at %q", e)
	}
}
