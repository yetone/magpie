package gui

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/library"
)

// The Library page switches a set of instructions on or off, and gives it
// to some agents, through the same handler as every other Library change
// (FremontDango on Discord). Its fields reach the library, and the
// servers' and the router's own "on" stays theirs: a sets' switch once
// named "on" took that key from servers/hub-tools.
func TestInstrSetsThroughTheHandler(t *testing.T) {
	sandboxHome(t)
	h := Handler(nil, nil)
	post := func(path, body string) {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("POST", path, strings.NewReader(body)))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s %s: %d %s", path, body, rec.Code, rec.Body)
		}
	}
	set := func(id string) library.SetView {
		t.Helper()
		v, err := library.ReadInstructions()
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range v.Sets {
			if s.ID == id {
				return s
			}
		}
		t.Fatalf("no set %q in %+v", id, v.Sets)
		return library.SetView{}
	}

	post("/api/library/instructions/save", `{"shared":"House rules."}`)
	post("/api/library/instructions/save", `{"agents":["claude","codex"]}`)
	post("/api/library/instructions/save", `{"create":{"id":"work","name":"Work"},"texts":{"work":"Use tabs."}}`)
	post("/api/library/instructions/save", `{"setsOn":{"work":true}}`)
	if !set("default").On || !set("work").On {
		t.Fatalf("both sets should be on: %+v %+v", set("default"), set("work"))
	}
	post("/api/library/instructions/save", `{"setAgents":{"work":["claude"]}}`)
	if got := set("work").Agents; !slices.Equal(got, []string{"claude"}) {
		t.Fatalf("work is for %v, want [claude]", got)
	}
	post("/api/library/instructions/save", `{"setsOn":{"default":false}}`)
	if set("default").On || !set("work").On {
		t.Fatalf("only work should be on: %+v %+v", set("default"), set("work"))
	}
	// the router's own switch, beside them
	post("/api/library/servers/hub-tools", `{"on":true}`)
}
