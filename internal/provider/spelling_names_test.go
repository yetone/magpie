package provider

import (
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
)

// lists saves the provider id, of preset, with the models its list names.
func lists(t *testing.T, id, preset string, models ...string) Provider {
	t.Helper()
	var ms []catalog.Model
	for _, m := range models {
		ms = append(ms, catalog.Model{ID: m, Context: 128000})
	}
	base := "https://" + id + ".example/v1"
	if err := catalog.SaveLive(id, base, ms); err != nil {
		t.Fatal(err)
	}
	if err := Save(Provider{ID: id, Name: "P " + id, Preset: preset, Key: "k", Chat: base}); err != nil {
		t.Fatal(err)
	}
	return found(t, id)
}

func found(t *testing.T, id string) Provider {
	t.Helper()
	p, err := Find(id)
	if err != nil {
		t.Fatal(err)
	}
	return *p
}

// A request names a model by the id it is listed by, however it writes it:
// a proxy or a price set for relay/foo was missed by relay/models/foo.
func TestResolveNamesTheListedSpelling(t *testing.T) {
	isolate(t)
	lists(t, "relay", "", "foo", "bar:latest", "two", "two:latest", "models/gem")
	if err := SetModelProxy("relay/foo", "http://127.0.0.1:9"); err != nil {
		t.Fatal(err)
	}
	for asked, want := range map[string]string{
		"foo": "foo", "models/foo": "foo", "foo:latest": "foo", "FOO": "foo", "/foo/": "foo", "models//Foo:LATEST": "foo",
		"bar": "bar:latest", "models/bar": "bar:latest", "bar:latest": "bar:latest",
		"two": "two", "two:latest": "two:latest", "gem": "models/gem",
		"new": "new", "new:latest": "new:latest", "foo:free": "foo:free", "foo-high": "foo-high", "models/foo-high": "models/foo-high",
	} {
		p, m, ok := Resolve("relay/" + asked)
		if !ok || m != want {
			t.Errorf("relay/%s: %q %v, want %q", asked, m, ok, want)
		}
		if got := p.ProxyChoiceFor(m) != ""; got != (want == "foo") {
			t.Errorf("relay/%s goes through foo's proxy: %v", asked, got)
		}
	}
}

func TestCountedAs(t *testing.T) {
	isolate(t)
	lists(t, "relay", "", "foo", "bar:latest", "two", "two:latest", "big-1")
	or := lists(t, "or", "openrouter", "lab/x", "lab/x:free")
	if _, _, err := SetModelID("relay/big-1", "cheap"); err != nil {
		t.Fatal(err)
	}
	relay := found(t, "relay")
	for _, c := range []struct {
		p            Provider
		model        string
		ids, spelled []string // those it must have
		none         []string // and those it must not, in either
	}{
		{relay, "foo", []string{"relay/foo"}, []string{"relay/models/foo", "relay/foo:latest"}, nil},
		{relay, "models/foo", []string{"relay/foo", "relay/models/foo"}, nil, nil},
		{relay, "bar:latest", []string{"relay/bar:latest"}, []string{"relay/bar"}, nil},
		{relay, "two", []string{"relay/two"}, []string{"relay/models/two"}, []string{"relay/two:latest"}},
		{relay, "two:latest", []string{"relay/two:latest"}, nil, []string{"relay/two"}},
		{relay, "models/two:latest", []string{"relay/two:latest"}, nil, []string{"relay/two"}},
		{relay, "models/two", []string{"relay/two"}, nil, []string{"relay/two:latest"}},
		{relay, "FOO", []string{"relay/foo", "relay/FOO"}, nil, nil},
		{relay, "cheap", []string{"relay/cheap", "relay/big-1"}, nil, nil},
		{relay, "big-1", []string{"relay/cheap", "relay/big-1"}, nil, nil},
		{relay, "models/big-1", []string{"relay/cheap", "relay/big-1"}, nil, nil},
		{relay, "foo:nitro", []string{"relay/foo:nitro"}, nil, []string{"relay/foo"}},
		{or, "lab/x:nitro", []string{"or/lab/x"}, nil, []string{"or/lab/x:free"}},
		{or, "lab/x:nitro:free", []string{"or/lab/x:free"}, nil, []string{"or/lab/x"}},
	} {
		n := c.p.CountedAs(c.model)
		for _, id := range c.ids {
			if !slices.Contains(n.IDs, id) {
				t.Errorf("%s: %q isn't one of its ids %q", c.model, id, n.IDs)
			}
		}
		for _, id := range c.spelled {
			if !slices.Contains(n.Spelled, id) {
				t.Errorf("%s: %q isn't a spelling of it: %q", c.model, id, n.Spelled)
			}
		}
		for _, id := range c.none {
			if slices.Contains(n.IDs, id) || slices.Contains(n.Spelled, id) {
				t.Errorf("%s goes by %q: %q %q", c.model, id, n.IDs, n.Spelled)
			}
		}
		if got := CountedAs(c.p.ID, c.model); !slices.Equal(got.IDs, n.IDs) || !slices.Equal(got.Spelled, n.Spelled) {
			t.Errorf("%s by its provider's id: %q, want %q", c.model, got, n)
		}
	}
	if n := CountedAs("gone", "x"); !slices.Equal(n.IDs, []string{"gone/x"}) || n.Spelled != nil {
		t.Errorf("a provider that is gone: %q", n)
	}
}

func TestUnrouted(t *testing.T) {
	or := Provider{ID: "or", Preset: "openrouter"}
	byAddress := Provider{ID: "mine", Chat: "https://openrouter.ai/api/v1"}
	relay := Provider{ID: "relay", Chat: "https://relay.example/v1"}
	for _, c := range []struct {
		p           Provider
		model, want string
	}{
		{or, "lab/x:nitro", "lab/x"}, {or, "lab/x:Floor", "lab/x"}, {or, "lab/x:exacto:online", "lab/x"},
		{or, "lab/x:free:nitro", "lab/x:free"}, {or, "lab/x:nitro:free", "lab/x:free"}, {or, "models/lab/x:nitro", "lab/x"},
		{or, "lab/x", ""}, {or, "lab/x:free", ""}, {or, "lab/x:thinking", ""}, {or, "lab/:nitro", ""}, {or, "lab/nitro", ""}, {or, "", ""},
		{byAddress, "lab/x:nitro", "lab/x"}, {relay, "lab/x:nitro", ""},
	} {
		if got := c.p.unrouted(c.model); got != c.want {
			t.Errorf("%s at %s: %q, want %q", c.model, c.p.ID, got, c.want)
		}
	}
}

// An id typed in full turns off the model it is another way to write; the
// list shows it off too. A glob says nothing of ways to write a model that
// no list has.
func TestDisabledByATypedSpelling(t *testing.T) {
	isolate(t)
	p := lists(t, "relay", "", "foo", "bar:latest", "two", "two:latest")
	for _, c := range []struct {
		pattern string
		off     []string
	}{
		{"relay/bar", []string{"bar", "bar:latest"}},
		{"relay/models/foo", []string{"foo", "models/foo"}},
		{"bar", []string{"bar", "bar:latest"}},
		{"relay/two", []string{"two"}},
		{"relay/two:latest", []string{"two:latest"}},
		{"*:latest", []string{"bar", "bar:latest", "two:latest"}},
		{"relay/models/*", nil},
	} {
		if err := SetDisabledModels([]string{c.pattern}); err != nil {
			t.Fatal(err)
		}
		shown := DisabledPattern()
		for _, m := range []string{"foo", "models/foo", "bar", "bar:latest", "two", "two:latest"} {
			want := slices.Contains(c.off, m)
			_, as, ok := Resolve("relay/" + m)
			if !ok {
				t.Fatal("relay/" + m)
			}
			if _, off := ModelDisabled(&p, as); off != want {
				t.Errorf("%s: a request for %s is off %v, want %v", c.pattern, m, off, want)
			}
			if p.listsItself(m) && shown("relay", m) != "" != want {
				t.Errorf("%s: %s is shown off %v, want %v", c.pattern, m, !want, want)
			}
		}
	}
}
