package memdistill

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/usage"
)

// recorded is a sandbox with the gateway's recording on, and talk, which
// records a WorkBuddy conversation of two turns, each from
// where its call was and under its key, and its calls in the log.
func recorded(t *testing.T) (*sandbox, func(id string, calls ...usage.Record)) {
	t.Helper()
	sb := newSandbox(t)
	list, read = listed, transcriptOf
	sb.at = time.Now()
	on(t, "")
	if err := sessions.SetGatewayRecording(true, false); err != nil {
		t.Fatal(err)
	}
	os.Remove(usage.Path())
	os.Remove(access.Path())
	t.Cleanup(func() {
		sessions.SetGatewayRecording(false, true)
		os.Remove(usage.Path())
		os.Remove(access.Path())
	})
	at := sb.at.Add(-2 * time.Hour)
	return sb, func(id string, calls ...usage.Record) {
		t.Helper()
		answer := sessions.Part{Role: "assistant", Kind: "text", Text: "Done."}
		in := []sessions.Part{{Role: "user", Kind: "text", Text: id + ": we release with make ship"}}
		for i, c := range calls {
			turn := sessions.GatewayTurn{Agent: "workbuddy", Session: id, Time: at.Add(time.Duration(i) * time.Minute), Status: 200,
				Input: in, Output: []sessions.Part{answer}}
			// Source says the turn's From here, and isn't the call's
			turn.From, turn.Key, c.Source = c.Source, c.CallerKeyID, ""
			if turn.From == "" {
				turn.Key = ""
			}
			if err := sessions.SaveGatewayTurn(turn); err != nil {
				t.Fatal(err)
			}
			in = append(slices.Clone(in), answer, sessions.Part{Role: "user", Kind: "text", Text: "never use npm here, pnpm only"})
			c.Time, c.Agent, c.Session, c.Provider, c.Model, c.Status = turn.Time, "workbuddy", id, "p", "m", 200
			usage.Append(c)
		}
	}
}

// learnt runs once and answers the conversations read, by id.
func (sb *sandbox) learnt(t *testing.T) []string {
	t.Helper()
	sb.asked = nil
	if _, err := Run(context.Background(), "auto/m", sb.complete); err != nil {
		t.Fatal(err)
	}
	ids := []string{}
	for _, a := range sb.asked {
		_, a, _ = strings.Cut(a, "User: ")
		a, _, _ = strings.Cut(a, ": ")
		ids = append(ids, a)
	}
	slices.Sort(ids)
	return ids
}

func addKey(t *testing.T, name string) string {
	t.Helper()
	if _, err := access.Update("add-key", access.Change{Name: name}); err != nil {
		t.Fatal(err)
	}
	keys, err := access.List()
	if err != nil {
		t.Fatal(err)
	}
	return keys[len(keys)-1].ID
}

func setMemory(t *testing.T, key string, may bool) {
	t.Helper()
	if _, err := access.Update("memory-key", access.Change{Key: key, Memory: may}); err != nil {
		t.Fatal(err)
	}
}

// A conversation another computer had through this gateway is learnt
// from only when its gateway key may use Magpie Memory (#12244,
// yuushabu_buyinn on X). One left out isn't marked read: the key's Memory
// switched on, the next run reads it. This computer's are read whatever
// key they used.
func TestAnotherComputersSessionsNeedTheirKeysMemory(t *testing.T) {
	sb, talk := recorded(t)
	plain, given := addKey(t, "Friend"), addKey(t, "Laptop")
	setMemory(t, given, true)
	here := func(key string) usage.Record {
		return usage.Record{Source: sessions.FromHere, ClientIP: "127.0.0.1", CallerKeyID: key}
	}
	there := func(key string) usage.Record {
		return usage.Record{Source: sessions.FromElsewhere, ClientIP: "192.0.2.7", CallerKeyID: key}
	}
	talk("here", here(""), here(""))
	talk("here-key", here(plain), here(plain))
	talk("there", there(plain), there(plain))
	talk("there-given", there(given), there(given))
	talk("there-no-key", there(""), there(""))
	talk("there-key-gone", there("0123"), there("0123"))
	talk("both", here(""), there(plain))
	talk("both-given", here(""), there(given))
	talk("two-keys", there(given), there(plain))
	// the page port leaves no trace in the log: the turn says it
	talk("page", usage.Record{Source: sessions.FromElsewhere, ClientIP: "127.0.0.1", CallerKeyID: plain}, here(""))

	if got, want := sb.learnt(t), []string{"both-given", "here", "here-key", "there-given"}; !slices.Equal(got, want) {
		t.Fatalf("read %q, want %q", got, want)
	}
	st, _ := Load()
	for _, id := range []string{"there", "there-no-key", "there-key-gone", "both", "two-keys", "page"} {
		if _, ok := st.Done["workbuddy/"+id]; ok {
			t.Errorf("%s was marked read", id)
		}
	}
	if got := sb.learnt(t); len(got) != 0 {
		t.Fatalf("again: read %q", got)
	}
	// the key's Memory on: what it had before is read
	setMemory(t, plain, true)
	if got, want := sb.learnt(t), []string{"both", "page", "there", "two-keys"}; !slices.Equal(got, want) {
		t.Fatalf("Memory on: read %q, want %q", got, want)
	}
}

// A key whose Memory is taken away, or that is turned off or removed, has
// nothing of its read from then on, what was recorded before too.
func TestAKeysMemoryIsAskedAtTheRun(t *testing.T) {
	sb, talk := recorded(t)
	there := func(key string) usage.Record {
		return usage.Record{Source: sessions.FromElsewhere, ClientIP: "192.0.2.7", CallerKeyID: key}
	}
	for _, name := range []string{"taken", "off", "removed", "kept"} {
		k := addKey(t, name)
		setMemory(t, k, true)
		talk(name, there(k), there(k))
		var err error
		switch name {
		case "taken":
			setMemory(t, k, false)
		case "off":
			_, err = access.Update("off-key", access.Change{Key: k})
		case "removed":
			_, err = access.Update("remove-key", access.Change{Key: k})
		}
		if err != nil {
			t.Fatal(name, err)
		}
	}
	if got := sb.learnt(t); !slices.Equal(got, []string{"kept"}) {
		t.Fatalf("read %q, want only kept", got)
	}
}

// Turns recorded before they said where they came from are judged by the
// usage log's calls, and wait while it can't be read.
func TestOldTurnsAreJudgedByTheLog(t *testing.T) {
	sb, talk := recorded(t)
	plain, given := addKey(t, "Friend"), addKey(t, "Laptop")
	setMemory(t, given, true)
	talk("here", usage.Record{ClientIP: "127.0.0.1"}, usage.Record{ClientIP: "127.0.0.1", CallerKeyID: plain})
	talk("there", usage.Record{ClientIP: "192.0.2.7", CallerKeyID: plain}, usage.Record{ClientIP: "192.0.2.7", CallerKeyID: plain})
	talk("there-given", usage.Record{ClientIP: "192.0.2.7", CallerKeyID: given}, usage.Record{ClientIP: "192.0.2.7", CallerKeyID: given})
	talk("passed-on", usage.Record{ClientIP: "127.0.0.1", Via: "laptop", CallerKeyID: plain}, usage.Record{ClientIP: "127.0.0.1", Via: "laptop", CallerKeyID: plain})
	talk("proxied", usage.Record{ClientIP: "127.0.0.1"}, usage.Record{ClientIP: "127.0.0.1", ClientFwd: "203.0.113.9", CallerKeyID: plain})
	// gone on since: its new turns say, its old ones don't
	talk("gone-on", usage.Record{ClientIP: "192.0.2.7", CallerKeyID: plain}, usage.Record{Source: sessions.FromHere, ClientIP: "127.0.0.1"})

	// listed before the log went: what is listed is not what is read
	was := listed()
	list = func() []sessions.Session { return was }
	away := usage.Path() + ".away"
	if err := errors.Join(os.Rename(usage.Path(), away), os.Mkdir(usage.Path(), 0o700)); err != nil {
		t.Fatal(err)
	}
	if got := sb.learnt(t); len(got) != 0 {
		t.Errorf("no log to judge by: read %q", got)
	}
	if err := errors.Join(os.Remove(usage.Path()), os.Rename(away, usage.Path())); err != nil {
		t.Fatal(err)
	}
	list = listed
	if got, want := sb.learnt(t), []string{"here", "there-given"}; !slices.Equal(got, want) {
		t.Fatalf("read %q, want %q", got, want)
	}
	setMemory(t, plain, true)
	if got, want := sb.learnt(t), []string{"gone-on", "passed-on", "proxied", "there"}; !slices.Equal(got, want) {
		t.Fatalf("Memory on: read %q, want %q", got, want)
	}
}
