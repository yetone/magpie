package gateway

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// skydiveRecords gives what the record got since it was called.
func skydiveRecords() func() string {
	was := len(SkydiveRecord.Lines())
	return func() string {
		var b strings.Builder
		for _, l := range SkydiveRecord.Lines()[was:] {
			b.WriteString(l.Text + "\n")
		}
		return b.String()
	}
}

func skydiveRecordHas(t *testing.T, got func() string, want ...string) {
	t.Helper()
	for _, w := range want {
		for end := time.Now().Add(20 * time.Second); !strings.Contains(got(), w); time.Sleep(5 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("%q isn't in the record:\n%s", w, got())
			}
		}
	}
}

func skydiveRecordLacks(t *testing.T, got string, names ...string) {
	t.Helper()
	for _, n := range names {
		if strings.Contains(strings.ToLower(got), strings.ToLower(n)) {
			t.Errorf("the record gives away %q:\n%s", n, got)
		}
	}
}

// Which of the accounts gave a session is recorded by its place, and why
// another didn't by its code: its words may name it.
func TestSkydiveRecordNamesNoAccount(t *testing.T) {
	codexSignedIn(t, "spare@example.com")
	skydiveUp(t, func(acct string) (int, string) {
		if acct == "acct-1" {
			return http.StatusTooManyRequests, `{"detail":"Zq Works has no session left for spare@example.com"}`
		}
		return http.StatusCreated, skydiveSays
	})
	skydiveOn(t)
	got := skydiveRecords()
	if w := skydiveSend("/realtime/sd", skydiveAsk, ""); w.Code != http.StatusCreated {
		t.Fatal(w.Code, w.Body)
	}
	skydiveRecordHas(t, got, "gateway: account 1 of 2 gave no session after ", " ms, HTTP 429\n", "gateway: account 2 of 2 gave a session after ")
	skydiveRecordLacks(t, got(), "zq", "example.com", "spare", "acct", "me@")

	got = skydiveRecords()
	if w := skydiveSend("/realtime/sd", strings.Replace(skydiveAsk, "sd-fast", "zq-model", 1), ""); w.Code < 400 {
		t.Fatal(w.Code, w.Body)
	}
	skydiveRecordHas(t, got, "gateway: an offer is turned away, HTTP ")
	skydiveRecordLacks(t, got(), "zq")
}

// A session ChatGPT has is recorded by how long and how much, not by what
// was said in it.
func TestSkydiveRecordOfASession(t *testing.T) {
	s := skydiveServer(t)
	far, _ := skydiveChatGPT(t, nil)
	client, offer := skydiveOffered(t, "zq instructions")
	got := skydiveRecords()
	skydiveJoin(t, client, far, skydivePost(s, offer, nil))
	client.send(t, `{"type":"input.text.append","text":"zq asked"}`)
	skydiveGets(t, far.got, "zq asked")
	client.pc.Close()
	skydiveEnds(t, s, 0)
	skydiveRecordHas(t, got, "gateway: a session with ChatGPT ended after ", "; open after ", " KB out, ")
	skydiveRecordLacks(t, got(), "zq", "127.0.0.1", "example.com")
}

// With another model there is a line for each step, with neither the model's
// name, what it was asked nor what its vendor said.
func TestSkydiveRecordOfAModelsSession(t *testing.T) {
	s, _ := skydiveEyed(t, func(n int, _ string) ([]string, int, string) {
		if n == 1 {
			return nil, 400, "zq can't open the mail"
		}
		return []string{skydiveDone}, 0, ""
	})
	got := skydiveRecords()
	c, offer := skydiveAsksModel(t, "plan/m1", true)
	m := skydiveMacs(t, c, skydivePost(s, offer, nil))
	skydiveTypes(t, m, "open the mail")
	skydiveGets(t, m.said, "zq can't")
	skydiveRecordHas(t, got, "gateway: step 1, ", " ms to act: HTTP 400\n")
	skydiveTypes(t, m, "open the mail once more")
	skydiveGets(t, m.said, "It is open.")
	c.pc.Close()
	skydiveEnds(t, s, 0)
	skydiveRecordHas(t, got, " ms to act\n", "gateway: a session with another model ended after ", " s: the client left; ")
	skydiveRecordLacks(t, got(), "zq", "mail", "It is open", "m1", "plan")

	for _, c := range []struct {
		err  error
		want string
	}{
		{nil, ""},
		{fmt.Errorf("asked: %w", skydiveSaid{"HTTP 400", "zq can't"}), ": HTTP 400"},
		{errors.New("zq/our-own answered with an error: 502 Bad Gateway"), ": (the model answered with an error: 502 Bad Gateway)"},
	} {
		if why := skydiveWhy(c.err, "zq/our-own"); why != c.want {
			t.Errorf("%v is recorded as %q, want %q", c.err, why, c.want)
		}
	}
}
