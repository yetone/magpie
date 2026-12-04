package catalog

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// Two magpies that are each other's remote (cdredfox on Discord) list
// each other's models back: a model that left this magpie through the
// other, and comes back, is not taken again, so neither list grows a
// level on every fetch. One only through others is kept, with the magpies
// it passes, and so is one through this magpie alone, once: a remote that
// is this magpie itself (hanslin1666 on Discord) has its own models once,
// not again one level deeper on each fetch.
func TestFetchLeavesOutWhatCameFromHere(t *testing.T) {
	self := Self()
	long := make([]string, MaxVia+1)
	for i := range long {
		long[i] = fmt.Sprintf("p%d", i)
	}
	q := func(via []string) string {
		s := make([]string, len(via))
		for i, v := range via {
			s[i] = `"` + v + `"`
		}
		return "[" + strings.Join(s, ",") + "]"
	}
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(rw, `{"object":"list","data":[
		  {"id":"up/m1","magpie_via":["peer"]},
		  {"id":"back/own/m1","magpie_via":%s},
		  {"id":"own/m2","magpie_via":%s},
		  {"id":"rem/own/m2","magpie_via":%s},
		  {"id":"far/m3","magpie_via":%s},
		  {"id":"old/m4"}]}`, q([]string{self, "peer"}), q([]string{self}), q([]string{self, self}), q(long))
	}))
	defer srv.Close()
	ms, _, err := FetchAt(context.Background(), srv.URL+"/v1", "k", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string][]string{}
	for _, m := range ms {
		got[m.ID] = m.Via
	}
	if _, ok := got["back/own/m1"]; ok {
		t.Errorf("a model that went out of this magpie and came back was taken: %v", got)
	}
	if _, ok := got["rem/own/m2"]; ok {
		t.Errorf("a model through this magpie twice (a remote that is this magpie) was taken: %v", got)
	}
	if _, ok := got["far/m3"]; ok {
		t.Errorf("a model through more than %d magpies was taken: %v", MaxVia, got)
	}
	if v, ok := got["up/m1"]; !ok || !slices.Equal(v, []string{"peer"}) {
		t.Errorf("up/m1 = %v, %v; want kept through [peer]", v, ok)
	}
	if v, ok := got["own/m2"]; !ok || !slices.Equal(v, []string{self}) {
		t.Errorf("own/m2 = %v, %v; want kept through this magpie", v, ok)
	}
	if v, ok := got["old/m4"]; !ok || v != nil {
		t.Errorf("an older magpie's model = %v, %v; want kept, through nothing said", v, ok)
	}
}

// A way that names one magpie twice came round, even through magpies this
// one doesn't know by name: this magpie restarted since, and its old
// name is not Self.
func TestLoopsOnARepeatedMagpie(t *testing.T) {
	defer SetSelfForTest("me")()
	for via, want := range map[string]bool{
		"a":            false,
		"a,b,c":        false,
		"me":           false,
		"a,me":         true,
		"c,b,a,b":      true,
		"a,b,c,a2,b,c": true,
		"a,a":          true,
	} {
		if got := Loops(strings.Split(via, ",")); got != want {
			t.Errorf("Loops(%s) = %v, want %v", via, got, want)
		}
	}
}

// A routing group of another magpie's list says its members' providers
// (magpie_cards): kept as told, less what can't be a provider path and
// past maxCards; told empty is told, and a magpie before the field tells
// nothing (huige545 on X).
func TestFetchKeepsGroupCards(t *testing.T) {
	many := make([]string, maxCards+5)
	for i := range many {
		many[i] = fmt.Sprintf(`"p%d"`, i)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(rw, `{"object":"list","data":[
		  {"id":"group/a","magpie_by":"routing group","magpie_cards":["codex"," home/claude ","","a//b","/x","codex"]},
		  {"id":"group/none","magpie_by":"routing group","magpie_cards":[]},
		  {"id":"group/many","magpie_by":"routing group","magpie_cards":[%s]},
		  {"id":"group/old","magpie_by":"routing group"},
		  {"id":"zhipu/glm-5"}]}`, strings.Join(many, ","))
	}))
	defer srv.Close()
	ms, _, err := FetchAt(context.Background(), srv.URL+"/v1", "k", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Model{}
	for _, m := range ms {
		got[m.ID] = m
	}
	if m := got["group/a"]; !m.CardsTold || !slices.Equal(m.Cards, []string{"codex", "home/claude"}) {
		t.Errorf("group/a: %q, told %v", m.Cards, m.CardsTold)
	}
	if m := got["group/none"]; !m.CardsTold || len(m.Cards) != 0 {
		t.Errorf("told empty: %q, told %v", m.Cards, m.CardsTold)
	}
	if m := got["group/many"]; len(m.Cards) != maxCards {
		t.Errorf("%d cards kept of %d", len(m.Cards), len(many))
	}
	for _, id := range []string{"group/old", "zhipu/glm-5"} {
		if m := got[id]; m.CardsTold || m.Cards != nil {
			t.Errorf("%s, told nothing: %q, told %v", id, m.Cards, m.CardsTold)
		}
	}
}

// Another magpie's list names the logo of the server that runs a model
// there (magpie_local): kept as a logo's name, "generic" for a value no
// logo is named like, and an odd value loses neither the model nor the
// list (maohy915 on X).
func TestFetchKeepsLocalServer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		io.WriteString(rw, `{"object":"list","data":[
		  {"id":"ollama/qwen3:8b","magpie_by":"Ollama","magpie_local":"ollama"},
		  {"id":"mlx/m","magpie_by":"MLX-Serve","magpie_local":" mlx-serve "},
		  {"id":"odd/a","magpie_local":"file:../../x.png"},
		  {"id":"odd/b","magpie_local":7},
		  {"id":"zhipu/glm-5","magpie_by":"Zhipu"}]}`)
	}))
	defer srv.Close()
	ms, _, err := FetchAt(context.Background(), srv.URL+"/v1", "k", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, m := range ms {
		got[m.ID] = m.Local
	}
	want := map[string]string{"ollama/qwen3:8b": "ollama", "mlx/m": "mlx-serve", "odd/a": "generic", "odd/b": "", "zhipu/glm-5": ""}
	if len(got) != len(want) {
		t.Errorf("listed %v", got)
	}
	for id, w := range want {
		if l, ok := got[id]; !ok || l != w {
			t.Errorf("%s: local %q (listed %v), want %q", id, l, ok, w)
		}
	}
}
