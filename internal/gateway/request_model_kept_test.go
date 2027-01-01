package gateway

import (
	"bytes"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

// A request whose model id is put the way magpie knows it goes on with only
// its model changed: the fields in the agent's order, and <, > and & as it
// wrote them, short or long. It was decoded into a map and written again,
// so every such request was copied whole and sorted, and its text escaped,
// as a relay checking for a tampered body turns away (#179).
func TestRequestModelChangesOnlyTheModel(t *testing.T) {
	for _, n := range []int{1, 3000} {
		var msgs []string
		for i := range n {
			msgs = append(msgs, `{"role":"user","content":"read <file> & say \"ok\" `+strings.Repeat("x", i%7)+`"}`)
		}
		rest := `,"stream":true,"messages":[` + strings.Join(msgs, ",") + `],"max_tokens":100}`
		body := []byte(`{"system":"<rules> a & b","model":"  fake/m1  "` + rest)
		got, model, err := requestModel(body)
		if err != nil {
			t.Fatal(err)
		}
		if model != "fake/m1" {
			t.Fatalf("model %q", model)
		}
		want := `{"system":"<rules> a & b","model":"fake/m1"` + rest
		if string(got) != want {
			t.Fatalf("%d messages: the body changed beyond its model:\n%.300s", n, got)
		}
	}
	// a model already as magpie knows it leaves the body as it came
	body := []byte(`{"z":1,"model":"fake/m1","a":"<"}`)
	if got, _, _ := requestModel(body); &got[0] != &body[0] {
		t.Fatal("an unchanged model copied the body")
	}
}

// A long request whose model is put another way is copied once, not
// decoded member by member and written again.
func TestRequestModelCopiesOnce(t *testing.T) {
	body := claudeLike()
	allocs := testenv.AllocsPerRun(5, func() {
		if _, _, err := requestModel(body); err != nil {
			t.Fatal(err)
		}
	})
	if allocs > 20 {
		t.Fatalf("%.0f allocations to change a %d KB request's model", allocs, len(body)>>10)
	}
}

// claudeLike is a ~560 KB conversation with tags in its text, as Claude
// Code's system reminders put them, under a model id with spaces round it.
func claudeLike() []byte {
	body := largeConversation(provider.Anthropic, "  fake/m1  ", 75_000)
	return bytes.ReplaceAll(body, []byte("the file"), []byte("the <file> & its lines"))
}

// requestModel on a ~560 KB Claude Code request whose model is put another
// way than magpie's id.
func BenchmarkRequestModel(b *testing.B) {
	body := claudeLike()
	b.SetBytes(int64(len(body)))
	b.ReportAllocs()
	for b.Loop() {
		requestModel(body)
	}
}
