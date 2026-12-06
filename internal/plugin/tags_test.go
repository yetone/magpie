package plugin

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A plugin changes a model's tag while it runs through input.magpie.tag
// (Axel Burks on Discord: as magpie.load does, by provider and model id):
// each call gives the whole tag, cleaned as m.tag is (one line of plain
// text, at most 16 characters), "" for none, and null gives the listed
// tag back. A model it doesn't name keeps its tag; what isn't a string or
// null is dropped, and a call that isn't a provider and a map throws. A
// tag sent for a model not listed is kept for when it is.
func TestPluginReportsModelTag(t *testing.T) {
	sandbox(t)
	ForgetTags()
	t.Cleanup(ForgetTags)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	dir := filepath.Join(t.TempDir(), "tagco")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	src := `export default async (input) => {
  let threw = 0
  for (const bad of [[5, {}], ["tagco", null], ["tagco", [1]], ["", {}], ["tagco", "fast"]]) {
    try { input.magpie.tag(...bad) } catch (e) { if (e instanceof TypeError) threw++ }
  }
  const n = input.magpie.tag("tagco", { Big: "  1M\tcontext\n", long: "a tag far past sixteen", odd: "a‮b​c", none: "", gone: "was", num: 3, obj: {}, later: "soon" })
  input.magpie.tag("tagco", { threw: String(threw), taken: String(n) })
  setTimeout(() => input.magpie.tag("tagco", { gone: null, later: "fast now", last: "in" }), 50)
  return {}
}
`
	if err := os.WriteFile(filepath.Join(dir, "index.js"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Add(ctx, filepath.Join(dir, "index.js")); err != nil {
		t.Fatal(err)
	}
	if ls, err := Plugins(ctx); err != nil || len(ls) != 1 || ls[0].Error != "" {
		t.Fatalf("Plugins = %+v, %v", ls, err)
	}
	// the timer's call comes last: once it is in, so is everything before it
	for {
		if _, ok := ModelTag("tagco", "last"); ok {
			break
		}
		if ctx.Err() != nil {
			t.Fatal("the plugin's tags never arrived")
		}
		time.Sleep(10 * time.Millisecond)
	}
	for model, want := range map[string]string{"big": "1M context", "BIG": "1M context", "long": "a tag far past s", "odd": "abc", "none": "", "later": "fast now", "threw": "5", "taken": "6", "big@1m": "1M context"} {
		if got, ok := ModelTag("tagco", model); !ok || got != want {
			t.Errorf("%s: %q, %v; want %q", model, got, ok, want)
		}
	}
	for _, model := range []string{"gone", "num", "obj", "never"} {
		if got, ok := ModelTag("tagco", model); ok {
			t.Errorf("%s: %q; want none sent", model, got)
		}
	}
	if _, ok := ModelTag("other", "big"); ok {
		t.Error("another provider's model has tagco's tag")
	}
}

// The store holds what it is sent as host.js sends it, within its caps:
// a provider past tagProviders and a model past tagModels are refused,
// while a model it has already changes; a provider whose tags are all
// taken back is gone; a host that starts again starts with none.
func TestModelTagsCapped(t *testing.T) {
	ForgetTags()
	t.Cleanup(ForgetTags)
	s := func(v string) *string { return &v }
	for i := range tagProviders {
		noteTags("p"+string(rune('a'+i%26))+string(rune('a'+i/26)), map[string]*string{"m": s("x")})
	}
	noteTags("over", map[string]*string{"m": s("x")})
	if _, ok := ModelTag("over", "m"); ok {
		t.Fatal("a provider past the cap was kept")
	}
	ForgetTags()
	many := map[string]*string{}
	for i := range tagModels {
		many["m"+string(rune('a'+i%26))+string(rune('a'+i/26%26))+string(rune('a'+i/676))] = s("x")
	}
	noteTags("acme", many)
	noteTags("acme", map[string]*string{"new": s("y"), "maaa": s("z")})
	if _, ok := ModelTag("acme", "new"); ok {
		t.Fatal("a model past the cap was kept")
	}
	if got, _ := ModelTag("acme", "maaa"); got != "z" {
		t.Fatalf("a model kept took %q; want its new tag z", got)
	}
	off := map[string]*string{}
	for id := range many {
		off[id] = nil
	}
	noteTags("acme", off)
	if all := ModelTags(); all != nil {
		t.Fatalf("all taken back, still %v", all)
	}
	noteTags("acme", map[string]*string{"m": s("x")})
	forgetTags()
	if all := ModelTags(); all != nil {
		t.Fatalf("a host started again keeps %v", all)
	}
}
