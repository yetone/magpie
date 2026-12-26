package gateway

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

func resetAffinityMapsForTest(t *testing.T) {
	t.Helper()
	fresh(t)
	was := sticksFlushAfter
	sticksFlushAfter = time.Hour
	clearAll := func() {
		sticks.Lock()
		sticks.m = map[string]stick{}
		sticks.opening = map[string]stick{}
		sticks.forks = map[string]string{}
		sticks.from, sticks.mod = "", time.Time{}
		sticks.Unlock()
		refusedSeals.Lock()
		refusedSeals.m = map[string]sealsRefused{}
		refusedSeals.Unlock()
		overflowLearned.Lock()
		overflowLearned.m = map[string]map[string]refusedLong{}
		overflowLearned.Unlock()
		turnRules.Lock()
		turnRules.m = map[string]turnRule{}
		turnRules.Unlock()
	}
	clearAll()
	t.Cleanup(func() {
		flushSticks()
		sticksFlushAfter = was
		clearAll()
	})
}

// High-cardinality short conversations within stickKeep (30 days) must not
// grow sticks.m past 2*sticksKept or scan on every request past sticksKept:
// once past 2*sticksKept, the oldest entries go down to sticksKept while
// renewed and newer conversations stay (#10395).
func TestAnsweredBoundsSticksInMemory(t *testing.T) {
	resetAffinityMapsForTest(t)
	c := candidate{p: provider.Provider{ID: "a", Key: "k"}, model: "m", rest: "a"}
	base := time.Now().Add(-20 * time.Minute)

	sticks.Lock()
	sticks.m["a/m|expired"] = stick{rest: "a", who: c.who(), model: "m", turn: 1, at: base.Add(-stickKeep - time.Hour)}
	sticks.m["a/m|stale"] = stick{rest: "a", who: c.who(), model: "m", turn: 1, at: base}
	sticks.m["a/m|renewed"] = stick{rest: "a", who: c.who(), model: "m", turn: 1, at: base.Add(time.Second)}
	for i := range sticksKept*2 - 3 {
		sticks.m[fmt.Sprintf("a/m|old-%05d", i)] = stick{
			rest: "a", who: c.who(), model: "m", turn: 1,
			at: base.Add(time.Minute + time.Duration(i)*time.Millisecond),
		}
	}
	sticks.Unlock()

	// Renew the early conversation before crossing 2*sticksKept.
	answered("a/m|renewed", &c, 2, Usage{Input: 2048})
	sticks.Lock()
	atCap := len(sticks.m)
	sticks.Unlock()
	if atCap != sticksKept*2 {
		t.Fatalf("at high-water mark sticks.m has %d entries, want %d", atCap, sticksKept*2)
	}

	// One new conversation crosses 2*sticksKept: expired goes, and the oldest
	// fresh entries are evicted back to sticksKept.
	answered("a/m|newest", &c, 1, Usage{Input: 1024})

	sticks.Lock()
	got := len(sticks.m)
	_, hasExpired := sticks.m["a/m|expired"]
	_, hasStale := sticks.m["a/m|stale"]
	_, hasRenewed := sticks.m["a/m|renewed"]
	_, hasNewest := sticks.m["a/m|newest"]
	sticks.Unlock()

	if got != sticksKept {
		t.Fatalf("after crossing %d, sticks.m holds %d conversations, want %d", sticksKept*2, got, sticksKept)
	}
	if hasExpired || hasStale {
		t.Fatalf("eviction kept expired=%v or oldest fresh stale=%v", hasExpired, hasStale)
	}
	if !hasRenewed || !hasNewest {
		t.Fatalf("eviction dropped renewed=%v or newest=%v", hasRenewed, hasNewest)
	}
}

func TestSiblingConversationMapsBoundedInMemory(t *testing.T) {
	t.Run("refusedSeals", func(t *testing.T) {
		resetAffinityMapsForTest(t)
		seal := sha256.Sum256([]byte("enc-foreign"))
		base := time.Now().Add(-20 * time.Minute)
		refusedSeals.Lock()
		refusedSeals.m["g|stale|acct-a"] = sealsRefused{at: base, seals: map[[sha256.Size]byte]bool{seal: true}}
		for i := range sticksKept*2 - 1 {
			refusedSeals.m[fmt.Sprintf("g|conv-%05d|acct-a", i)] = sealsRefused{
				at:    base.Add(time.Minute + time.Duration(i)*time.Millisecond),
				seals: map[[sha256.Size]byte]bool{seal: true},
			}
		}
		refusedSeals.Unlock()

		noteRefused("g|newest", "acct-a", [][sha256.Size]byte{seal})

		refusedSeals.Lock()
		got := len(refusedSeals.m)
		_, hasStale := refusedSeals.m["g|stale|acct-a"]
		refusedSeals.Unlock()
		if got != sticksKept {
			t.Fatalf("refusedSeals.m holds %d entries past %d, want %d", got, sticksKept*2, sticksKept)
		}
		if hasStale {
			t.Fatal("refusedSeals.m kept the oldest entry past capacity")
		}
		body := []byte(`{"input":[{"type":"reasoning","encrypted_content":"enc-foreign"},{"type":"message","role":"user","content":"hi"}]}`)
		if _, stripped := withoutRefused("g|newest", "acct-a", body); !stripped {
			t.Fatal("refusedSeals.m dropped the newest refused seal")
		}
	})

	t.Run("turnRules", func(t *testing.T) {
		resetAffinityMapsForTest(t)
		wasClock := ruleClock
		now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
		ruleClock = func() time.Time { return now }
		t.Cleanup(func() { ruleClock = wasClock })

		g := provider.Group{
			ID:    "g",
			Name:  "G",
			Rules: []provider.Rule{{Tokens: 1, Use: "a/big"}},
		}
		ms := []provider.Member{{ID: "a/big", Provider: provider.Provider{ID: "a"}, Model: "big"}}
		req := &Request{Messages: []Message{{Role: "user", Parts: []Part{{Kind: Text, Text: "hello world"}}}}}
		c := candidate{p: provider.Provider{ID: "a"}, model: "big", rest: "a"}

		ruleFor("group:g|stale|open", g, ms, req, "", nil, "")
		now = now.Add(time.Second)
		ruleFor("group:g|active|open", g, ms, req, "", nil, "")
		for i := range sticksKept*2 - 2 {
			now = now.Add(time.Millisecond)
			ruleFor(fmt.Sprintf("group:g|conv-%05d|open", i), g, ms, req, "", nil, "")
		}
		// Answering an earlier conversation renews its recency via tr.answered.
		now = now.Add(time.Second)
		ruleAnswered("group:g|active|open", Usage{Input: 2048}, cacheCold, &c)

		now = now.Add(time.Second)
		ruleFor("group:g|newest|open", g, ms, req, "", nil, "")

		turnRules.Lock()
		got := len(turnRules.m)
		_, hasStale := turnRules.m["group:g|stale|open"]
		_, hasActive := turnRules.m["group:g|active|open"]
		_, hasNewest := turnRules.m["group:g|newest|open"]
		turnRules.Unlock()
		if got != sticksKept {
			t.Fatalf("turnRules.m holds %d entries past %d, want %d", got, sticksKept*2, sticksKept)
		}
		if hasStale {
			t.Fatal("turnRules.m kept the oldest entry past capacity")
		}
		if !hasActive || !hasNewest {
			t.Fatalf("turnRules.m dropped active=%v or newest=%v", hasActive, hasNewest)
		}
	})

	t.Run("forks", func(t *testing.T) {
		resetAffinityMapsForTest(t)
		base := time.Now().Add(-20 * time.Minute)
		sticks.Lock()
		for i := range sticksKept * 2 {
			k := fmt.Sprintf("cc/m|ses-%05d", i)
			sticks.m[k] = stick{rest: "a", who: "a#k1", model: "m", at: base.Add(time.Duration(i) * time.Millisecond)}
			sticks.forks[fmt.Sprintf("cc/m|magpie-history-%05d", i)] = k
		}
		sticks.m["cc/m|ses-latest"] = stick{rest: "a", who: "a#k2", model: "m", at: time.Now()}
		sticks.Unlock()

		in := http.Header{}
		in.Set("X-Magpie-Session", "ses-latest")
		written := []byte(`{"messages":[{"role":"user","content":"open latest"},{"role":"assistant","content":"reply latest"},{"role":"user","content":"next"}]}`)
		if _, had, _ := strictStick("cc/m", in, "cc/m|ses-latest", written); !had {
			t.Fatal("strictStick didn't find ses-latest")
		}

		sticks.Lock()
		got := len(sticks.forks)
		_, hasOldest := sticks.forks["cc/m|magpie-history-00000"]
		sticks.Unlock()
		if got != sticksKept {
			t.Fatalf("sticks.forks holds %d entries past %d, want %d", got, sticksKept*2, sticksKept)
		}
		if hasOldest {
			t.Fatal("sticks.forks kept the oldest fork past capacity")
		}

		forkIn := http.Header{}
		forkIn.Set("X-Magpie-Session", "ses-forked")
		if pst, had, forked := strictStick("cc/m", forkIn, "cc/m|ses-forked", written); !had || !forked || pst.who != "a#k2" {
			t.Fatalf("fork of latest got had=%v forked=%v who=%q, want true true a#k2", had, forked, pst.who)
		}
	})

	t.Run("overflowLearned", func(t *testing.T) {
		resetAffinityMapsForTest(t)
		c1 := candidate{p: provider.Provider{ID: "a"}, model: "small", rest: "a"}
		c2 := candidate{p: provider.Provider{ID: "b"}, model: "big", rest: "b"}
		base := time.Now().Add(-20 * time.Minute)
		overflowLearned.Lock()
		overflowLearned.m["g|stale"] = map[string]refusedLong{"a\x00small": {at: base, bytes: 1000}}
		for i := range sticksKept*2 - 1 {
			overflowLearned.m[fmt.Sprintf("g|conv-%05d", i)] = map[string]refusedLong{
				"a\x00small": {at: base.Add(time.Minute + time.Duration(i)*time.Millisecond), bytes: 1000},
			}
		}
		overflowLearned.Unlock()

		noteOverflow("g|newest", &c1, 1000)

		overflowLearned.Lock()
		got := len(overflowLearned.m)
		_, hasStale := overflowLearned.m["g|stale"]
		overflowLearned.Unlock()
		if got != sticksKept {
			t.Fatalf("overflowLearned.m holds %d entries past %d, want %d", got, sticksKept*2, sticksKept)
		}
		if hasStale {
			t.Fatal("overflowLearned.m kept the oldest entry past capacity")
		}
		cs, _ := behindOverflow("g|newest", []candidate{c1, c2}, planned{order: []Weighed{{ID: "a"}, {ID: "b"}}}, 1200)
		if cs[0].p.ID != "b" {
			t.Fatalf("behindOverflow lost the newest refusal: %s leads", cs[0].p.ID)
		}
	})
}
