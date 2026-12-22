package provider

import (
	"context"
	"encoding/json"
	"errors"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// A Remote magpie's plan is read once for everyone asking at once, kept
// remotePlanFor, and read again early only when asked fresh once the
// kept read is remotePlanFresh old (a member answered there that the
// plan didn't have). It is asked with the key named, else the first.
func TestRemotePlanKeptAndShared(t *testing.T) {
	remotePlansMu.Lock()
	remotePlans = map[string]*remotePlanRead{}
	remotePlansMu.Unlock()
	var asked atomic.Int32
	var with sync.Map
	gate := make(chan struct{})
	var open sync.Once
	t.Cleanup(func() { open.Do(func() { close(gate) }) })
	was := askRemotePlan
	askRemotePlan = func(ctx context.Context, p Provider, secret, model string) (json.RawMessage, error) {
		asked.Add(1)
		with.Store(secret, true)
		<-gate
		if model == "group/bad" {
			return nil, errors.New("no")
		}
		return json.RawMessage(`{"members":[]}`), nil
	}
	t.Cleanup(func() { askRemotePlan = was })
	p := Provider{ID: "office", Name: "Office", Preset: RemoteMagpiePreset, Anthropic: "http://office", Key: "k-one", Keys: []KeyAccount{{Key: "k-two"}}}

	// one asks and is held in the read; seven more ask while it is
	waiting := make(chan struct{}, 16)
	wasWaits := remotePlanWaits
	remotePlanWaits = func() { waiting <- struct{}{} }
	t.Cleanup(func() { remotePlanWaits = wasWaits })
	var wg sync.WaitGroup
	ask := func() {
		wg.Go(func() {
			if _, err := RemotePlan(context.Background(), p, "", "group/r", false); err != nil {
				t.Error(err)
			}
		})
	}
	ask()
	for asked.Load() == 0 {
		runtime.Gosched()
	}
	for range 7 {
		ask()
	}
	for i := range 7 {
		select {
		case <-waiting:
		case <-time.After(10 * time.Second):
			t.Fatalf("%d of 7 waited on the read under way", i)
		}
	}
	open.Do(func() { close(gate) })
	wg.Wait()
	if n := asked.Load(); n != 1 {
		t.Errorf("eight asking at once read it %d times, want once", n)
	}
	if _, ok := with.Load("k-one"); !ok {
		t.Error("not asked with the provider's first key")
	}
	RemotePlan(context.Background(), p, "", "group/r", true)
	if n := asked.Load(); n != 1 {
		t.Errorf("asked fresh at once: read %d times", n)
	}
	defer func(f time.Duration) { remotePlanFresh = f }(remotePlanFresh)
	remotePlanFresh = 0
	RemotePlan(context.Background(), p, "", "group/r", false)
	if n := asked.Load(); n != 1 {
		t.Errorf("not fresh, kept: read %d times", n)
	}
	RemotePlan(context.Background(), p, "", "group/r", true)
	if n := asked.Load(); n != 2 {
		t.Errorf("asked fresh once old enough: read %d times, want 2", n)
	}
	// the key the try went with
	RemotePlan(context.Background(), p, KeyID("k-two"), "group/r", false)
	if _, ok := with.Load("k-two"); !ok {
		t.Error("not asked with the key named")
	}
	// a failed read is kept too, as unknown
	for range 3 {
		if _, err := RemotePlan(context.Background(), p, "", "group/bad", false); err == nil {
			t.Error("a failed read gave a plan")
		}
	}
	if n := asked.Load(); n != 4 {
		t.Errorf("reads in all: %d, want 4", n)
	}
	if _, err := RemotePlan(context.Background(), Provider{ID: "x", Name: "X"}, "", "group/r", false); err == nil {
		t.Error("a provider that isn't a Remote magpie was asked")
	}
}
