package plugin

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// A moved list that is there but doesn't read is never taken for an empty
// one (#9744): an edit reads its copy, and with neither readable fails
// rather than writing over every earlier move.
func TestMovedListUnreadableIsNotEmpty(t *testing.T) {
	sandbox(t)
	a := "tok-a-0123456789abcdefghij"
	b := "tok-b-0123456789abcdefghij"
	c := "tok-c-0123456789abcdefghij"
	if err := addMoved([]string{a}); err != nil {
		t.Fatal(err)
	}
	has := func(toks ...string) {
		t.Helper()
		f, err := readMoved()
		if err != nil {
			t.Fatal(err)
		}
		for _, tok := range toks {
			sha := movedOf(tok).Sha
			if !slices.ContainsFunc(f.Tokens, func(o movedToken) bool { return o.Sha == sha }) {
				t.Fatalf("%s left the moved list: %+v", tok, f.Tokens)
			}
		}
	}

	// the list damaged: its copy is read, and the next edit heals it
	for _, bad := range []string{"{", "null", `{"tokens":"x"}`, `{"tokens":[{"head":"","len":3,"sha":"x"}]}`} {
		if err := os.WriteFile(MovedPath(), []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := addMoved([]string{b}); err != nil {
			t.Fatalf("%q: %v", bad, err)
		}
		has(a, b)
	}

	// both damaged: nothing is written over them, and the edit says so
	for _, p := range []string{MovedPath(), movedCopyPath()} {
		if err := os.WriteFile(p, []byte("{"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := addMoved([]string{c}); err == nil {
		t.Fatal("a move was added over a list that doesn't read")
	}
	if err := Unmoved(map[string]json.RawMessage{"k": json.RawMessage(`{"refresh":"` + a + `"}`)}); err == nil {
		t.Fatal("a sign-in was taken off a list that doesn't read")
	}
	if got, _ := os.ReadFile(MovedPath()); string(got) != "{" {
		t.Fatalf("the unreadable list was written over: %q", got)
	}

	// the last token off: both files go, and nothing moved reads as such
	if err := os.Remove(MovedPath()); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(movedCopyPath()); err != nil {
		t.Fatal(err)
	}
	if err := addMoved([]string{a}); err != nil {
		t.Fatal(err)
	}
	if err := Unmoved(map[string]json.RawMessage{"k": json.RawMessage(`{"refresh":"` + a + `"}`)}); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{MovedPath(), movedCopyPath()} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("%s outlived its last token: %v", p, err)
		}
	}
}

// A sign-in moved while a request held it stays turned away when the moved
// list is damaged afterwards: from its copy, or, with neither readable,
// by refusing every request (#9744).
func TestMovedSignInTurnedAwayWhenListUnreadable(t *testing.T) {
	for _, tc := range []struct {
		name string
		bad  func() []string
		want string
	}{
		{"list", func() []string { return []string{MovedPath()} }, "moved to another computer"},
		{"list and copy", func() []string { return []string{MovedPath(), movedCopyPath()} }, "can't be read"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sandbox(t)
			v := newMovedVendor(t)
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			k := movedAccount(t, ctx)

			v.mu.Lock()
			v.hold = make(chan struct{})
			v.mu.Unlock()
			sent := make(chan error, 1)
			go func() { sent <- movedSend(ctx, k) }()
			select {
			case <-v.held:
			case <-ctx.Done():
				t.Fatal("the request never came")
			}
			m, err := StartMove([]string{k})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := m.Finish(true); err != nil {
				t.Fatal(err)
			}
			for _, p := range tc.bad() {
				if err := os.WriteFile(p, []byte(`{"tokens": [`), 0o600); err != nil {
					t.Fatal(err)
				}
			}

			v.release()
			err = <-sent
			if err == nil {
				t.Fatal("the request under way went through with the moved sign-in")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
			if ex, _ := v.seen(); len(ex) > 0 {
				t.Fatalf("the moved refresh token was spent here: %q", ex)
			}
		})
	}
}
