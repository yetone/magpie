package gateway

import (
	"net/http/httptest"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// #10832 (IceCodeNew; new_niu_ma on X): a smart group's classifiers may
// be a decision model, asked on System One, and chat models, asked in
// words, and the trace didn't say which one decided a turn. It says
// how By was asked (Classified.Via), and when the System One one is
// down the chat one is asked next, as the editor says.
func TestClassifierViaInTheTrace(t *testing.T) {
	resetClassified(t)
	s, _, _, j := jevved(t, "", provider.Rule{Use: "b/big", Intent: "debugging"})
	j.choice, j.sure = "debugging", 0.8
	_, r := postOK(t, s, "v1", chat("why does this crash?", nil, 0, ""))
	if cl := r.Rule.Classified; r.Rule.N != 1 || cl.By != "ts/jev-latest" || cl.Via != classifySystemOne {
		t.Fatalf("Jev deciding: %+v %+v", r.Rule, cl)
	}

	// a chat model after it in the list
	d := &clsUp{answer: "1"}
	srv := httptest.NewServer(d)
	t.Cleanup(srv.Close)
	if err := provider.Save(provider.Provider{ID: "d", Name: "D", Key: "kd", Models: []string{"cls2"}, Chat: srv.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive("d", srv.URL+"/v1", []catalog.Model{{ID: "cls2", Context: 32000}}); err != nil {
		t.Fatal(err)
	}
	g, _, _ := provider.FindGroup("group/r")
	g.SetClassifiers([]string{"ts/jev-latest", "d/cls2"})
	if err := provider.SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	// System One down: its address answers nothing
	dead := httptest.NewServer(nil)
	deadURL := dead.URL
	dead.Close()
	if err := provider.Save(provider.Provider{ID: "ts", Name: "TypeSafe", Key: "kts", Decide: deadURL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	_, r = postOK(t, s, "v2", chat("why does this hang?", nil, 0, ""))
	cl := r.Rule.Classified
	if r.Rule.N != 1 || cl.By != "d/cls2" || cl.Via != classifyChat || cl.Intent != "debugging" || cl.Error != "" {
		t.Fatalf("System One down, the chat model next: %+v %+v", r.Rule, cl)
	}
	if len(cl.Tried) != 1 || cl.Tried[0].By != "ts/jev-latest" {
		t.Fatalf("tried: %+v", cl.Tried)
	}

	// neither can say: the turn keeps the intent the turn before had
	d.set("", 503)
	_, r = postOK(t, s, "v2", chat("why does this hang?", []string{"and now?"}, 0, ""))
	if cl := r.Rule.Classified; cl.Fallback != "previous" || cl.Intent != "debugging" || cl.Via != classifyChat || r.Rule.N != 1 {
		t.Fatalf("both down, an intent before: %+v %+v", r.Rule, cl)
	}
	// and with none before, no rule with an intent matches
	_, r = postOK(t, s, "v3", chat("why does it all hang?", nil, 0, ""))
	if cl := r.Rule.Classified; cl.Fallback != "" || cl.Error == "" || r.Rule.N != 0 {
		t.Fatalf("both down, none before: %+v %+v", r.Rule, cl)
	}
}
