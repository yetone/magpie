package usageapi

import (
	"encoding/json"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
	"github.com/yetone/magpie/internal/usage"
)

// A provider added by its address alone goes by it, as the Providers page
// names it then: another computer is told it as a custom one, by an id
// that isn't the address either (#6211). Any other keeps its id and name.
func TestRemoteDaysTellNoAddress(t *testing.T) {
	testenv.SetHome(t, t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, p := range []provider.Provider{
		{ID: "10-0-0-5", Name: "10.0.0.5", Key: "k", Chat: "http://10.0.0.5:8000/v1", Models: []string{"m"}},
		{ID: "llm-example-com", Name: "Work", Key: "k", Chat: "https://llm.example.com/v1", Models: []string{"m"}},
		{ID: "site", Name: "zoe-llm.org", Key: "k", Chat: "https://api.zoe-llm.org/v1", Models: []string{"m"}},
		{ID: "zoe-llm-net", Name: "zoe-llm.net", Key: "k", Chat: "https://zoe-llm.net/v1", Models: []string{"m"}},
		{ID: "relay", Name: "My relay", Key: "k", Chat: "https://api.relay.example/v1", Models: []string{"m"}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	for i, id := range []string{"10-0-0-5", "llm-example-com", "site", "zoe-llm-net", "relay", "gone-10-0-0-9", "deepseek"} {
		usage.Append(saying("zoe@10.0.0.5 ", i, usage.Record{Time: now, Agent: "claude", Provider: id, Model: "m", Requested: id + "/m", Served: id + "/m", Wire: "m", Input: 1, Status: 200}))
	}
	// asked of one, answered by another
	usage.Append(saying("zoe@10.0.0.5 ", 9, usage.Record{Time: now, Agent: "claude", Provider: "relay", Model: "m2", Requested: "zoe-llm-net/m", Served: "10.0.0.5:8000/m2", Wire: "10-0-0-5/m2", Input: 1, Status: 200}))
	a, fault := RemoteDays(now, now, 100)
	if fault != nil {
		t.Fatal(fault)
	}
	b, _ := json.Marshal(a)
	testenv.EachString(t, b, func(at, s string) {
		for _, no := range []string{"10.0.0", "10-0-0", "llm.example", "llm-example", "zoe", "relay.example"} {
			if strings.Contains(strings.ToLower(s), no) {
				t.Errorf("the answer says %q at %s: %s", no, at, s)
			}
		}
	})
	hidden := 0
	for _, c := range a.Days[0].Calls {
		if c.Model == "m" && c.Requested != c.Provider+"/m" || a.Providers[c.Provider].Name == "" {
			t.Errorf("told as %+v of %+v", c, a.Providers)
		}
		if strings.HasPrefix(c.Provider, "custom-") {
			hidden++
			if n := a.Providers[c.Provider].Name; n != "Custom provider" {
				t.Errorf("%s is named %q", c.Provider, n)
			}
		}
	}
	if hidden != 5 || len(a.Providers) != 7 || a.Providers["relay"].Name != "My relay" || a.Providers["deepseek"].Name != "DeepSeek" {
		t.Errorf("%d are told as custom ones: %+v", hidden, a.Providers)
	}
}

// saying is r, the i'th of a log, with word in each string of it that is
// empty: a field told later is asked for it too. Not Via, which is of a
// call another computer counts, nor those that hold magpie's words and the
// vendor's alone.
func saying(word string, i int, r usage.Record) usage.Record {
	v := reflect.ValueOf(&r).Elem()
	for n := range v.NumField() {
		f, name := v.Field(n), v.Type().Field(n).Name
		if f.CanSet() && f.Kind() == reflect.String && f.String() == "" && !slices.Contains([]string{"Via", "Operation", "Kind", "Effort", "TierSent", "TierServed"}, name) {
			f.SetString(word + strconv.Itoa(i))
		}
	}
	return r
}

// No vendor magpie knows is taken for an address by its name or id.
func TestVendorsAreNoAddress(t *testing.T) {
	for _, p := range provider.Presets() {
		if usage.SaysAddress(p.Name) || usage.SaysAddress(p.ID) {
			t.Errorf("%s (%s) reads as an address", p.Name, p.ID)
		}
		for _, id := range []string{p.ID, p.ID + "-2"} {
			told := toldProviders([]provider.Provider{{ID: id, Name: p.Name, Preset: p.ID, Chat: p.Chat, Responses: p.Responses, Anthropic: p.Anthropic}})
			if as, face := told(id); as != id || face.Name != p.Name {
				t.Errorf("%s (%s) is told as %s, %+v", p.Name, id, as, face)
			}
		}
	}
}
