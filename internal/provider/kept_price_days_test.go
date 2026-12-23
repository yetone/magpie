package provider_test

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
)

// The catalog of the machine's home while DeepSeek's V4.1 Flash is
// snapModel, and once DeepSeek has moved on to another at another price;
// Mistral sells snapModel at $0.30/$1.20 all along.
func snapListed(t *testing.T) (listed, movedOn []byte) {
	t.Helper()
	b, err := os.ReadFile("testdata/models_dev_opendesign.json")
	if err != nil {
		t.Fatal(err)
	}
	const mistral = `"mistral":{"id":"mistral","models":{"deepseek-v4-1-flash-1214":{"id":"deepseek-v4-1-flash-1214","cost":{"input":0.3,"output":1.2},"canonical_model_id":"deepseek/deepseek-v4.1-flash-1214"}}},`
	i := bytes.IndexByte(b, '{') + 1
	b = append(append(bytes.Clone(b[:i]), mistral...), b[i:]...)
	const was = "deepseek/deepseek-v4.1-flash-1017"
	if bytes.Count(b, []byte(was)) == 0 {
		t.Fatal("testdata names V4.1 Flash's snapshot otherwise")
	}
	listed = bytes.ReplaceAll(b, []byte(was), []byte("deepseek/"+snapModel))
	movedOn = bytes.ReplaceAll(b, []byte(was), []byte("deepseek/deepseek-v4.1-flash-1224"))
	movedOn = bytes.ReplaceAll(movedOn, []byte(`0.15`), []byte(`0.2`))
	return listed, movedOn
}

// A lab moving on from a release changes no finished day: its calls stay at
// the lab's price, and the fetch that finds it counts nothing again.
func TestFinishedDaysKeepADroppedModelsPrice(t *testing.T) {
	m := newMachine(t, 0)
	listed, movedOn := snapListed(t)
	m.write(catalog.CachePath(), listed)
	m.want("while DeepSeek lists it", m.start("v0.1.1", "now", false), "now")
	base, sums := m.base(), m.sums()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api.json" {
			http.NotFound(w, r)
			return
		}
		io.Copy(w, bytes.NewReader(movedOn))
	}))
	defer srv.Close()
	restore := catalog.KeepFreshForTest(srv.URL + "/api.json")
	err := catalog.Sync(context.Background())
	restore()
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(catalog.CachePath()); !bytes.Equal(b, movedOn) {
		t.Fatal("the new catalog wasn't fetched")
	}
	m.want("once DeepSeek has moved on", m.start("v0.1.1", "now", false), "now")
	if m.base() != base || !reflect.DeepEqual(m.sums(), sums) {
		t.Fatalf("the finished days were counted again: %v, were %v", m.sums(), sums)
	}
}

// Days counted at a reseller's price, as every magpie before the record
// did, are counted once more at the lab's, behind the page.
func TestFinishedDaysPricedAtTheMakersOnceKnown(t *testing.T) {
	m := newMachine(t, 7)
	_, movedOn := snapListed(t)
	m.write(catalog.CachePath(), movedOn)
	const mistral = 0.3 + 1.2
	m.flash = mistral
	m.want("at Mistral's price", m.start("v0.1.1", "now", false), "now")

	m.write(catalog.KeptPath(), []byte(`{"through":"2026-12-23","models":{"`+snapModel+`":{"deepseek":{"cost":{"input":0.15,"output":0.6,"cache_read":0.003}}}}}`))
	got := m.start("v0.1.1", "now", false)
	m.wantAll("DeepSeek's known, at first", got.First, "now")
	m.flash = flashCost
	m.wantAll("DeepSeek's known, asked", got.Then, "now")

	base, sums := m.base(), m.sums()
	m.want("started again", m.start("v0.1.1", "now", false), "now")
	if m.base() != base || !reflect.DeepEqual(m.sums(), sums) {
		t.Fatalf("counted again at the next start: %v, were %v", m.sums(), sums)
	}
}
