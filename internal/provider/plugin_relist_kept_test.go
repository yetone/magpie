package provider

import (
	"context"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
)

func TestQuickRelistAfterKeptOrFellBackList(t *testing.T) {
	normal := zenFree(false, "good")[0]
	var quick quickRelistState

	kept := normal
	kept.ListKept = true
	if !quick.needs([]plugin.Provider{kept}) {
		t.Fatal("a list newly kept after fallback isn't retried soon")
	}
	if quick.needs([]plugin.Provider{kept}) {
		t.Fatal("a list kept twice starts a quick-relist loop")
	}
	if quick.needs([]plugin.Provider{normal}) {
		t.Fatal("a recovered list asked soon")
	}

	fellBack := zenFree(true, "fallback")[0]
	if !quick.needs([]plugin.Provider{fellBack}) {
		t.Fatal("a provider with no earlier list to keep isn't retried soon")
	}
	if quick.needs([]plugin.Provider{fellBack}) {
		t.Fatal("a provider that keeps falling back starts a quick-relist loop")
	}

	normal.Accounts = []plugin.Account{{Key: "main", Models: []string{"good"}}}
	quick.needs([]plugin.Provider{normal})
	accountKept := normal
	accountKept.Accounts = []plugin.Account{{
		Key:      "main",
		Models:   []string{"good"},
		ListKept: true,
	}}
	if !quick.needs([]plugin.Provider{accountKept}) {
		t.Fatal("an account list newly kept after fallback isn't retried soon")
	}
	if quick.needs([]plugin.Provider{accountKept}) {
		t.Fatal("an account list kept twice starts a quick-relist loop")
	}
}

func TestKeptPluginListRelistsSoon(t *testing.T) {
	claudeHome(t)
	before := zenFree(false, "good")
	plugin.UseCached(before)
	t.Cleanup(func() { plugin.UseCached(nil) })

	kept := zenFree(false, "good")
	kept[0].ListKept = true
	asked := make(chan struct{}, 4)
	oldList, oldFirst, oldEvery, oldSoon := relistPlugins, relistFirst, relistEvery, relistSoon
	relistPlugins = func(context.Context) ([]plugin.Provider, error) {
		asked <- struct{}{}
		return kept, nil
	}
	relistFirst, relistSoon, relistEvery = time.Millisecond, 20*time.Millisecond, time.Hour
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	t.Cleanup(func() {
		cancel()
		<-done
		relistPlugins, relistFirst, relistEvery, relistSoon = oldList, oldFirst, oldEvery, oldSoon
	})
	go func() {
		defer close(done)
		KeepPluginsListed(ctx)
	}()
	for i := 1; i <= 2; i++ {
		select {
		case <-asked:
		case <-time.After(10 * time.Second):
			t.Fatalf("the kept list wasn't relisted %d time(s)", i)
		}
	}
}
