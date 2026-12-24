package provider

import (
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
)

func modelsNamed(ids ...string) []catalog.Model {
	var out []catalog.Model
	for _, id := range ids {
		out = append(out, catalog.Model{ID: id})
	}
	return out
}

func idsNamed(ms []catalog.Model) []string {
	var out []string
	for _, m := range ms {
		out = append(out, m.ID)
	}
	return out
}

// #11158 (hohopat1 on X): with Opus 5.6 in Bedrock's built-in list, Best in
// family gave a user it in place of Opus 5.5, and AWS refuses it until the
// account's data retention mode is changed. Both are served, Opus 5.5
// first, and the editor marks both; Fable, whose every model needs the
// mode, has its newest alone.
func TestBedrockBestInFamilyKeepsTheModelThatAnswers(t *testing.T) {
	azureHome(t)
	p, err := FromPreset("bedrock")
	if err != nil {
		t.Fatal(err)
	}
	p.Key, p.BestInFamily = "k", true
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	q, err := Find(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	got := idsNamed(q.Exposed())
	want := []string{"global.anthropic.claude-opus-5-5", "global.anthropic.claude-opus-5-6", "global.anthropic.claude-sonnet-5-6",
		"global.anthropic.claude-haiku-5-5", "global.anthropic.claude-fable-5-2"}
	if len(got) < len(want) || !slices.Equal(got[:len(want)], want) {
		t.Errorf("served %v, want %v first", got, want)
	}
	if slices.Contains(got, "global.anthropic.claude-fable-5-1") {
		t.Errorf("Fable 5.1 is served beside 5.2: %v", got)
	}
	if best := idsNamed(q.NewestInFamily(q.Available())); !slices.Equal(best, got) {
		t.Errorf("the editor marks %v, served are %v", best, got)
	}
}

// Every form of the rule: which models it keeps, and that it is Amazon
// Bedrock's alone, Mantle among it.
func TestBestOfKeepsOneOnlyOnBedrock(t *testing.T) {
	const runtime = "https://bedrock-runtime.us-west-2.amazonaws.com/openai/v1"
	bedrock := Provider{ID: "b", Chat: runtime}
	for _, c := range []struct {
		name       string
		p          Provider
		list, want []string
	}{
		{"by its address", bedrock,
			[]string{"us.anthropic.claude-opus-5-6", "us.anthropic.claude-opus-5-5", "us.anthropic.claude-opus-5"},
			[]string{"us.anthropic.claude-opus-5-5", "us.anthropic.claude-opus-5-6"}},
		{"each geography apart", bedrock,
			[]string{"global.anthropic.claude-opus-5-6", "us.anthropic.claude-opus-5-5"},
			[]string{"global.anthropic.claude-opus-5-6", "us.anthropic.claude-opus-5-5"}},
		{"in-region and dated", bedrock,
			[]string{"anthropic.claude-opus-5-6-20261221-v1:0", "anthropic.claude-opus-5-5"},
			[]string{"anthropic.claude-opus-5-5", "anthropic.claude-opus-5-6-20261221-v1:0"}},
		{"a newer one that needs none", bedrock,
			[]string{"global.anthropic.claude-opus-5-7", "global.anthropic.claude-opus-5-6", "global.anthropic.claude-opus-5-5"},
			[]string{"global.anthropic.claude-opus-5-7"}},
		{"none that needs none", bedrock,
			[]string{"global.anthropic.claude-fable-5-2", "global.anthropic.claude-fable-5-1", "global.anthropic.claude-fable-5"},
			[]string{"global.anthropic.claude-fable-5-2"}},
		{"Mantle", Provider{ID: "m", Preset: "bedrock-mantle", Chat: "https://bedrock-mantle.us-west-2.api.aws/v1"},
			[]string{"anthropic.claude-opus-5-6", "anthropic.claude-opus-5-5", "anthropic.claude-fable-5-2", "anthropic.claude-fable-5-1"},
			[]string{"anthropic.claude-opus-5-5", "anthropic.claude-opus-5-6", "anthropic.claude-fable-5-2"}},
		{"Mantle by its address", Provider{ID: "m", Chat: "https://bedrock-mantle.eu-west-1.api.aws/v1"},
			[]string{"anthropic.claude-opus-5-6", "anthropic.claude-opus-5-5"},
			[]string{"anthropic.claude-opus-5-5", "anthropic.claude-opus-5-6"}},
		{"a relay with Bedrock's ids", Provider{ID: "r", Chat: "https://relay.example.invalid/v1"},
			[]string{"global.anthropic.claude-opus-5-6", "global.anthropic.claude-opus-5-5"},
			[]string{"global.anthropic.claude-opus-5-6"}},
		{"Anthropic", Provider{ID: "anthropic", Preset: "anthropic", Anthropic: "https://api.anthropic.com"},
			[]string{"claude-opus-5-6", "claude-opus-5-5", "claude-fable-5-2", "claude-fable-5-1"},
			[]string{"claude-opus-5-6", "claude-fable-5-2"}},
	} {
		if got := idsNamed(c.p.BestOf(modelsNamed(c.list...))); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// Picks that held every model of the list are served with those listed
// since beside them, and an agent given no model takes the first: on
// Bedrock the new ones go after the picks, before them at any other vendor.
func TestBedrockPicksKeepTheirFirst(t *testing.T) {
	azureHome(t)
	p, err := FromPreset("bedrock")
	if err != nil {
		t.Fatal(err)
	}
	p.Key = "k"
	before := []string{"global.anthropic.claude-opus-5-5", "global.anthropic.claude-sonnet-5-5"}
	list := modelsNamed("global.anthropic.claude-opus-5-5", "global.anthropic.claude-opus-5-6", "global.anthropic.claude-sonnet-5-6", "global.anthropic.claude-sonnet-5-5")
	p.Models, p.PickedFrom = before, before
	want := []string{"global.anthropic.claude-opus-5-5", "global.anthropic.claude-sonnet-5-5", "global.anthropic.claude-opus-5-6", "global.anthropic.claude-sonnet-5-6"}
	if got := p.PicksOf(list); !slices.Equal(got, want) {
		t.Errorf("Bedrock: %v, want %v", got, want)
	}
	// Mantle's list is AWS's own: only what the account may be refused goes after
	mantle := Provider{ID: "m", Chat: "https://bedrock-mantle.us-west-2.api.aws/v1",
		Models: []string{"anthropic.claude-opus-5-5", "anthropic.claude-haiku-5-5"}, PickedFrom: []string{"anthropic.claude-opus-5-5", "anthropic.claude-haiku-5-5"}}
	want = []string{"anthropic.claude-sonnet-5-6", "anthropic.claude-opus-5-5", "anthropic.claude-haiku-5-5", "anthropic.claude-opus-5-6"}
	if got := mantle.PicksOf(modelsNamed("anthropic.claude-opus-5-6", "anthropic.claude-sonnet-5-6", "anthropic.claude-opus-5-5", "anthropic.claude-haiku-5-5")); !slices.Equal(got, want) {
		t.Errorf("Mantle: %v, want %v", got, want)
	}
	relay := Provider{ID: "r", Chat: "https://relay.example.invalid/v1", Models: before, PickedFrom: before}
	want = []string{"global.anthropic.claude-opus-5-6", "global.anthropic.claude-sonnet-5-6", "global.anthropic.claude-opus-5-5", "global.anthropic.claude-sonnet-5-5"}
	if got := relay.PicksOf(list); !slices.Equal(got, want) {
		t.Errorf("a relay: %v, want %v", got, want)
	}
}

// A group following a template is made again as models are listed: its
// strong model is one Bedrock answers, not the newer Opus 5.6 that needs
// the account's setting changed. Anthropic's own Opus 5.6 is the strongest
// as ever.
func TestTemplateStrongModelAnswersOnBedrock(t *testing.T) {
	on := func(p Provider, model, released string) rated {
		r := rated{e: Entry{ID: p.ID + "/" + model, Model: model, Provider: &p, Released: released}, out: 25, maker: true}
		r.review = p.NeedsAWSReview(model)
		return r
	}
	bedrock := Provider{ID: "bedrock", Preset: "bedrock", Name: "Amazon Bedrock"}
	own := Provider{ID: "anthropic", Preset: "anthropic", Name: "Anthropic"}
	names := func(ms []rated) (out []string) {
		for _, m := range ms {
			out = append(out, m.e.ID)
		}
		return
	}
	b56, b55 := on(bedrock, "global.anthropic.claude-opus-5-6", "2026-12-21"), on(bedrock, "global.anthropic.claude-opus-5-5", "2026-08-01")
	a56, a55 := on(own, "claude-opus-5-6", "2026-12-21"), on(own, "claude-opus-5-5", "2026-08-01")
	if got, want := names(strongest([]rated{b56, b55})), []string{b55.e.ID, b56.e.ID}; !slices.Equal(got, want) {
		t.Errorf("Bedrock: %v, want %v", got, want)
	}
	if got, want := names(strongest([]rated{b56, b55, a55, a56})), []string{a56.e.ID, b55.e.ID, a55.e.ID, b56.e.ID}; !slices.Equal(got, want) {
		t.Errorf("both: %v, want %v", got, want)
	}

	// and as the catalog is rated
	t.Setenv("HOME", t.TempDir())
	rs := ratedIn([]Entry{b56.e, a56.e})
	if len(rs) != 2 || !rs[0].review || rs[1].review {
		t.Errorf("rated: %+v", rs)
	}
}
