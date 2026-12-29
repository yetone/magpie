package provider

import (
	"os"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/settings"
)

// A plugin's search API that takes no key (key: false in its search hook,
// as one whose keys are typed on the plugin's own page) is added with none
// and ready to be asked, though its plugin doesn't say keyOptional too. A
// key it was given before the plugin said so is kept and handed to it.
func TestSearchAPITakesNoKey(t *testing.T) {
	claudeHome(t)
	write := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(settings.Dir(), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(plugin.ListPath(), `{"plugins":[{"spec":"mix-plugin"}]}`)
	noted := settings.Dir() + "/plugin-searches.json"
	write(noted, `{"mix-plugin":[{"id":"mix","name":"mix-plugin"}]}`)
	const id = "mix-plugin:mix"
	if err := SetSearchAPI(SearchAPI{Vendor: id}); err == nil {
		t.Fatal("one that needs its key was added with none")
	}
	if err := SetSearchAPI(SearchAPI{Vendor: id, Key: "typed-before"}); err != nil {
		t.Fatal(err)
	}

	write(noted, `{"mix-plugin":[{"id":"mix","name":"mix-plugin","noKey":true}]}`)
	v, ok := SearchVendorOf(id)
	if !ok || !v.NoKey || !v.KeyOptional {
		t.Fatalf("%+v %v", v, ok)
	}
	if as := SearchAPIs(); len(as) != 1 || as[0].Key != "typed-before" {
		t.Fatalf("the key it had: %+v", as)
	}
	if err := RemoveSearchAPI(id); err != nil {
		t.Fatal(err)
	}
	if err := SetSearchAPI(SearchAPI{Vendor: id}); err != nil {
		t.Fatal(err)
	}
	if as := SearchAPIs(); len(as) != 1 || as[0].Vendor != id || as[0].Key != "" {
		t.Fatalf("added with no key: %+v", as)
	}
}
