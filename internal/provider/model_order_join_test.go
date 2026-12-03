package provider

import (
	"slices"
	"testing"
)

// A model the user's order doesn't name, shown or added since they dragged
// it, goes right after the last of its provider's that the order names, not
// after every other provider's (Discord, 12-03: GPT-5.6-Luna ticked in
// ChatGPT's list went after the WorkBuddy models in Codex's /model and the
// Order view). Several of one provider keep the order they come in; one
// whose provider has none in the order still goes last, and for Codex a
// ChatGPT account's own still lead magpie's there. The saved order is left
// as it was.
func TestInOrderPutsANewModelWithItsProvider(t *testing.T) {
	releasedHome(t)
	a, b, c := &Provider{ID: "a", Name: "A"}, &Provider{ID: "b", Name: "B"}, &Provider{ID: "c", Name: "C"}
	chatgpt := &Provider{ID: "codex", Name: "ChatGPT", Account: &Account{Agent: "codex"}}
	e := func(id string, p *Provider) Entry { return Entry{ID: id, Model: id, Provider: p} }
	group := func(id string) Entry { return Entry{ID: id, Model: id, Group: id, Provider: a} }
	in := func(agent string, order []string, es ...Entry) []string {
		t.Helper()
		if err := SetModelOrder(agent, order); err != nil {
			t.Fatal(err)
		}
		got := entryIDs(InOrder(agent, es))
		if saved := ModelOrder(agent); !slices.Equal(saved, order) {
			t.Errorf("the saved order became %v, want %v as saved", saved, order)
		}
		return got
	}

	// the report's: a new A3 stands after A2, before B1
	if got, want := in("claude", []string{"a/1", "a/2", "b/1"}, e("a/1", a), e("a/2", a), e("a/3", a), e("b/1", b)),
		[]string{"a/1", "a/2", "a/3", "b/1"}; !slices.Equal(got, want) {
		t.Errorf("a new A model: %v, want %v", got, want)
	}

	// after the last of its provider's the order names, wherever its
	// provider's others stand in the catalog; two new of one provider as
	// they come; one of a provider with none named goes last
	if got, want := in("claude", []string{"b/1", "a/1", "a/2"},
		e("a/1", a), e("a/4", a), e("a/2", a), e("a/3", a), e("b/1", b), e("b/2", b), e("c/1", c)),
		[]string{"b/1", "b/2", "a/1", "a/2", "a/4", "a/3", "c/1"}; !slices.Equal(got, want) {
		t.Errorf("new models of named providers: %v, want %v", got, want)
	}

	// the routing groups go together, as the model list groups them
	if got, want := in("claude", []string{"group/x", "a/1"}, group("group/x"), e("a/1", a), group("group/y")),
		[]string{"group/x", "group/y", "a/1"}; !slices.Equal(got, want) {
		t.Errorf("a new routing group: %v, want it after group/x: %v", got, want)
	}

	// Codex: the ChatGPT model ticked joins ChatGPT's, ahead of WorkBuddy's
	gpt := []Entry{e("codex/gpt-6.2-sol", chatgpt), e("codex/gpt-6.1-sol", chatgpt), e("codex/gpt-6-sol", chatgpt), e("codex/gpt-5.6-luna", chatgpt),
		e("wb/deepseek-v4.1-flash", b), e("wb/deepseek-v4.1-flash-sg", b), e("wbai/glm-5.3-flash", c)}
	if got, want := in("codex", []string{"codex/gpt-6.2-sol", "codex/gpt-6.1-sol", "codex/gpt-6-sol", "wb/deepseek-v4.1-flash", "wb/deepseek-v4.1-flash-sg", "wbai/glm-5.3-flash"}, gpt...),
		[]string{"codex/gpt-6.2-sol", "codex/gpt-6.1-sol", "codex/gpt-6-sol", "codex/gpt-5.6-luna", "wb/deepseek-v4.1-flash", "wb/deepseek-v4.1-flash-sg", "wbai/glm-5.3-flash"}; !slices.Equal(got, want) {
		t.Errorf("Codex's list: %v\nwant %v", got, want)
	}

	// none of a provider's named: last, a ChatGPT account's own ahead of
	// magpie's for Codex, as they come for another agent
	es := []Entry{e("a/1", a), e("c/1", c), e("codex/gpt-6-sol", chatgpt)}
	if got, want := in("codex", []string{"a/1"}, es...), []string{"a/1", "codex/gpt-6-sol", "c/1"}; !slices.Equal(got, want) {
		t.Errorf("Codex, nothing of theirs named: %v, want %v", got, want)
	}
	if got, want := in("claude", []string{"a/1"}, es...), []string{"a/1", "c/1", "codex/gpt-6-sol"}; !slices.Equal(got, want) {
		t.Errorf("Claude Code, nothing of theirs named: %v, want %v", got, want)
	}
}
