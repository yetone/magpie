package coderun

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

// What a script returns is laid out to be read when that fits in what may
// go back, and its length is known before it is made: 400 KB of numbers
// under 3,000 lists come to 600 MB of mostly blanks laid out, and the
// script was ended for its memory, its answer lost.
func TestADeepAnswerIsMeasuredBeforeItIsLaidOut(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	lim := Limits{Calls: 1, AtOnce: 1, Max: 20_000, Heap: 256 << 20, Wait: 30 * time.Second}
	said := func(code string) string {
		b, _ := json.Marshal(Run(context.Background(), exe, Script{Code: code}, lim, nil))
		var r struct {
			Content []struct{ Text string } `json:"content"`
		}
		if json.Unmarshal(b, &r) != nil || len(r.Content) != 1 {
			t.Fatalf("got %.300s", b)
		}
		return r.Content[0].Text
	}
	got := said(`let a = Array(200000).fill(1); for (let i = 0; i < 3000; i++) a = [a]; return a`)
	if !strings.HasPrefix(got, "[[[[") || !strings.Contains(got, "more characters") {
		t.Errorf("a deep answer: %.300s", got)
	}
	if got, want := said(`return {a: [1, 2]}`), "{\n \"a\": [\n  1,\n  2\n ]\n}"; got != want {
		t.Errorf("a short answer: %q, want %q", got, want)
	}
}
