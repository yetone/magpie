package gateway

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

// unnamedAsked is the names the questions of a Decisions request go to
// System One under, in order.
func unnamedAsked(t *testing.T, questions string) []string {
	t.Helper()
	req := map[string]json.RawMessage{"model": json.RawMessage(`"m"`), "input": json.RawMessage(`"hi"`), "questions": json.RawMessage(questions)}
	_, qs, err := decisionsAsSystemOne(req, "m", nil)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, q := range qs {
		out = append(out, q.key)
	}
	return out
}

// An unnamed question is named by its place, or the next number no other
// question has.
func TestDecisionsUnnamedNumbered(t *testing.T) {
	const un = `{"type":"predicate","instructions":"So?"}`
	named := func(n int) string {
		return fmt.Sprintf(`{"type":"predicate","name":"question_%d","instructions":"So?"}`, n)
	}
	for _, c := range []struct{ questions, want string }{
		{un + "," + un, "question_1 question_2"},
		{un + "," + named(1) + "," + un, "question_2 question_1 question_3"},
		{un + "," + un + "," + named(1) + "," + named(2) + "," + un + "," + named(5), "question_3 question_4 question_1 question_2 question_6 question_5"},
		{named(9) + "," + un + "," + named(3) + "," + un, "question_9 question_2 question_3 question_4"},
	} {
		if got := strings.Join(unnamedAsked(t, "["+c.questions+"]"), " "); got != c.want {
			t.Errorf("[%s] asked as %s, want %s", c.questions, got, c.want)
		}
	}
}

// Many unnamed questions beside many named as they would be are named in
// one pass: 60,000 of each are a body of 6 MB.
func TestDecisionsUnnamedMany(t *testing.T) {
	const n = 60000
	var b strings.Builder
	b.WriteByte('[')
	for range n {
		b.WriteString(`{"type":"predicate","instructions":"x"},`)
	}
	for i := range n {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `{"type":"predicate","name":"question_%d","instructions":"x"}`, i+1)
	}
	b.WriteByte(']')
	done := make(chan []string, 1)
	at := time.Now()
	go func() { done <- unnamedAsked(t, b.String()) }()
	select {
	case got := <-done:
		t.Logf("%d questions, %d bytes: %v", 2*n, b.Len(), time.Since(at))
		if got[0] != fmt.Sprintf("question_%d", n+1) || got[n-1] != fmt.Sprintf("question_%d", 2*n) {
			t.Errorf("the first is asked as %s and the last as %s", got[0], got[n-1])
		}
	case <-time.After(20 * time.Second):
		t.Fatalf("%d questions, %d bytes, aren't named after 20s", 2*n, b.Len())
	}
}
