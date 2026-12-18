package redact

import (
	"strings"
	"testing"
)

// A rule plugin's span is masked only while its category is on, and its
// label is the placeholder kind the plugin declared.
func TestPluginCategorySwitch(t *testing.T) {
	Forget()
	t.Cleanup(Forget)
	cat := "plugin:test:uscc"
	o := Options{
		Personal:    true,
		Kinds:       map[string]bool{cat: true},
		PluginKinds: []PluginKind{{Kind: "USCC", Cat: cat}},
		ExtraModels: []PluginModel{{
			Kinds: map[string]PluginKind{"uscc": {Kind: "USCC", Cat: cat}},
			Model: func([]string) [][]Found {
				return [][]Found{{{Start: 3, End: 8, Label: "uscc", Score: 1}}}
			},
		}},
	}
	out, _ := Mask("hi Alice", o)
	if !strings.Contains(out, "{{USCC_") {
		t.Fatalf("masked %q, want a USCC placeholder", out)
	}
	o.Kinds[cat] = false
	out, _ = Mask("hi Alice", o)
	if out != "hi Alice" {
		t.Fatalf("the category off masked %q", out)
	}
}

// A pack's span is read under its own labels: a label two packs share
// takes the switch of the pack that wrote it, not the other's; the local
// model's own label is never a pack's to write.
func TestPluginSpansKeepTheirLabels(t *testing.T) {
	Forget()
	t.Cleanup(Forget)
	pack := func(cat, label string, f Found) PluginModel {
		return PluginModel{
			Kinds: map[string]PluginKind{label: {Kind: label, Cat: cat}},
			Model: func([]string) [][]Found {
				return [][]Found{{f}}
			},
		}
	}
	o := Options{
		Personal: true,
		Kinds:    map[string]bool{"plugin:one:uscc": false, "plugin:two:uscc": true},
		PluginKinds: []PluginKind{
			{Kind: "USCC", Cat: "plugin:one:uscc"},
			{Kind: "USCC", Cat: "plugin:two:uscc"},
		},
		ExtraModels: []PluginModel{
			pack("plugin:one:uscc", "USCC", Found{Start: 3, End: 8, Label: "USCC", Score: 1}),
			pack("plugin:two:uscc", "USCC", Found{Start: 10, End: 13, Label: "USCC", Score: 1}),
		},
	}
	// the first pack's switch is off, the second's on: only its own span
	if out, _ := Mask("hi Alice, Bob", o); !strings.Contains(out, "Alice") || strings.Contains(out, "Bob") || !strings.Contains(out, "{{USCC_") {
		t.Fatalf("masked %q, want only the on pack's span", out)
	}
	// a pack that writes the local model's label finds nothing under it
	o.ExtraModels = []PluginModel{{
		Kinds: map[string]PluginKind{"USCC": {Kind: "USCC", Cat: "plugin:two:uscc"}},
		Model: func([]string) [][]Found {
			return [][]Found{{{Start: 3, End: 8, Label: "private_person", Score: 1}}}
		},
	}}
	if out, _ := Mask("hi Alice", o); out != "hi Alice" {
		t.Fatalf("the local model's label masked %q", out)
	}
}

// A built-in kind's own categories still apply when a plugin shares its
// label and is off: known values of it are masked as before.
func TestPluginLabelDoesNotTakeABuiltinKind(t *testing.T) {
	o := Options{
		Personal:    true,
		Kinds:       map[string]bool{"plugin:test:email": false},
		PluginKinds: []PluginKind{{Kind: "EMAIL", Cat: "plugin:test:email"}},
	}
	if !o.coversKind("EMAIL") {
		t.Fatal("a plugin's off label turned off the built-in kind")
	}
}

// A known value of a kind whose plugin is off is not a secret's: turning
// the plugin off stops re-masking it, as turning a built-in kind off does.
func TestPluginOffKindIsNotASecret(t *testing.T) {
	o := Options{
		Secrets:     true,
		Personal:    true,
		PluginKinds: []PluginKind{{Kind: "USCC", Cat: "plugin:test:uscc", Off: true}},
	}
	if o.coversKind("USCC") {
		t.Fatal("a known value of a plugin that is off is still masked")
	}
	// nor while personal data is off, with the plugin on
	o.Personal = false
	o.PluginKinds = []PluginKind{{Kind: "USCC", Cat: "plugin:test:uscc"}}
	if o.coversKind("USCC") {
		t.Fatal("a known value of a plugin is masked while personal data is off")
	}
	// a plugin that shares a secret's label can't turn secrets off
	o.Personal = true
	o.PluginKinds = []PluginKind{{Kind: "SECRET", Cat: "plugin:test:secret", Off: true}}
	if !o.coversKind("SECRET") {
		t.Fatal("a plugin's off label turned off the built-in secrets")
	}
}

// pluginFinds is a rule pack launcher finding value under label as kind.
func pluginFinds(label, kind, cat, value string, score float64, calls *int) PluginModel {
	return PluginModel{
		Kinds: map[string]PluginKind{label: {Kind: kind, Cat: cat}},
		Model: func(texts []string) [][]Found {
			if calls != nil {
				*calls++
			}
			out := make([][]Found, len(texts))
			for i, text := range texts {
				if at := strings.Index(text, value); at >= 0 {
					out[i] = append(out[i], Found{Start: at, End: at + len(value), Label: label, Score: score})
				}
			}
			return out
		},
	}
}

// A rule pack's find is known independent of the local model's slider: a
// lower local MinScore does not make it go as written on the next turn.
func TestPluginKnownValueIgnoresLocalMinScore(t *testing.T) {
	Forget()
	t.Cleanup(Forget)
	const value = "USCC1234567890AB"
	cat := "plugin:test:uscc"
	pk := PluginKind{Kind: "USCC", Cat: cat}
	first := Options{
		Personal: true, Kinds: map[string]bool{cat: true}, PluginKinds: []PluginKind{pk},
		MinScore:    0.95,
		ExtraModels: []PluginModel{pluginFinds("USCC", "USCC", cat, value, 0.6, nil)},
	}
	if out, _ := Mask("id "+value, first); !strings.Contains(out, "{{USCC_") {
		t.Fatalf("plugin find not masked: %q", out)
	}
	again := Options{
		Personal: true, Kinds: map[string]bool{cat: true}, PluginKinds: []PluginKind{pk},
		MinScore: 0.95,
	}
	if out, _ := Mask("again "+value, again); !strings.Contains(out, "{{USCC_") {
		t.Fatalf("a plugin's known value was dropped by the local model's MinScore: %q", out)
	}
}

// The built-in EMAIL rule keeps its own switch when a rule pack declares
// the same label and is off; its known values stay masked.
func TestBuiltinKnownValueIgnoresOffPluginLabel(t *testing.T) {
	Forget()
	t.Cleanup(Forget)
	const email = "{{EMAIL_wrqfxcgm}}@acme-corp.cn"
	cat := "plugin:test:email"
	off := Options{
		Personal: true, PluginKinds: []PluginKind{{Kind: "EMAIL", Cat: cat, Off: true}},
	}
	if out, _ := Mask("mail "+email, off); !strings.Contains(out, "{{EMAIL_") {
		t.Fatalf("built-in EMAIL not masked: %q", out)
	}
	if out, _ := Mask("again "+email, off); !strings.Contains(out, "{{EMAIL_") {
		t.Fatalf("a plugin's off EMAIL label disabled the built-in known value: %q", out)
	}
}

// A value only a rule pack found stays off when that pack is off, even
// with secrets on: its custom label is not mistaken for a secret's.
func TestPluginOnlyKnownValueStaysOff(t *testing.T) {
	Forget()
	t.Cleanup(Forget)
	const value = "USCC1234567890AB"
	cat := "plugin:test:uscc"
	on := Options{
		Personal: true, Kinds: map[string]bool{cat: true},
		PluginKinds: []PluginKind{{Kind: "USCC", Cat: cat}},
		ExtraModels: []PluginModel{pluginFinds("USCC", "USCC", cat, value, 0.9, nil)},
	}
	if out, _ := Mask("id "+value, on); !strings.Contains(out, "{{USCC_") {
		t.Fatalf("plugin find not masked: %q", out)
	}
	off := Options{
		Secrets: true, Personal: true,
		PluginKinds: []PluginKind{{Kind: "USCC", Cat: cat, Off: true}},
	}
	if out, _ := Mask("again "+value, off); out != "again "+value {
		t.Fatalf("a plugin-only known value was masked as a secret while off: %q", out)
	}
}

// A user rule's known values follow Secrets whatever label they use, and
// never borrow a plugin's switch for the same label.
func TestUserRuleKnownValueKeepsItsOwnSource(t *testing.T) {
	Forget()
	t.Cleanup(Forget)
	const value = "USCC_A1B2C3D4"
	cat := "plugin:test:uscc"
	off := Options{
		Secrets:     true,
		PluginKinds: []PluginKind{{Kind: "USCC", Cat: cat, Off: true}},
	}
	if out, _ := Mask("id "+value, Options{
		Secrets: true, Rules: []Rule{{Kind: "USCC", Regex: `USCC_[A-Z0-9]{8}`}},
	}); !strings.Contains(out, "{{USCC_") {
		t.Fatalf("user rule not masked: %q", out)
	}
	if out, _ := Mask("again "+value, off); !strings.Contains(out, "{{USCC_") {
		t.Fatalf("a user rule's known value borrowed the plugin's off switch: %q", out)
	}

	const mail = "MAIL_A1B2C3D4"
	if out, _ := Mask("mail "+mail, Options{
		Secrets: true, Rules: []Rule{{Kind: "EMAIL", Regex: `MAIL_[A-Z0-9]{8}`}},
	}); !strings.Contains(out, "{{EMAIL_") {
		t.Fatalf("user EMAIL rule not masked: %q", out)
	}
	if out, _ := Mask("again "+mail, Options{
		Secrets:     true,
		PluginKinds: []PluginKind{{Kind: "EMAIL", Cat: "plugin:test:email", Off: true}},
	}); !strings.Contains(out, "{{EMAIL_") {
		t.Fatalf("a user EMAIL rule's known value borrowed the plugin's personal switch: %q", out)
	}
}

// When the local model and a rule pack find the same value under different
// labels, the pack's switch still keeps it masked after the local model's
// threshold is raised.
func TestKnownValueRemembersEachFindersKind(t *testing.T) {
	Forget()
	t.Cleanup(Forget)
	const value = "USCC1234567890AB"
	cat := "plugin:test:uscc"
	first := Options{
		Personal: true, Kinds: map[string]bool{cat: true},
		PluginKinds: []PluginKind{{Kind: "USCC", Cat: cat}},
		Model: func(texts []string) [][]Found {
			out := make([][]Found, len(texts))
			for i, text := range texts {
				if at := strings.Index(text, value); at >= 0 {
					out[i] = append(out[i], Found{Start: at, End: at + len(value), Label: "private_person", Score: 0.6})
				}
			}
			return out
		},
		ExtraModels: []PluginModel{pluginFinds("USCC", "USCC", cat, value, 0.9, nil)},
	}
	if out, _ := Mask("id "+value, first); !strings.Contains(out, "{{") {
		t.Fatalf("value not masked: %q", out)
	}
	again := Options{
		Personal: true, Kinds: map[string]bool{cat: true},
		PluginKinds: []PluginKind{{Kind: "USCC", Cat: cat}},
		MinScore:    0.95,
	}
	if out, _ := Mask("again "+value, again); !strings.Contains(out, "{{USCC_") || strings.Contains(out, "{{PERSON_") {
		t.Fatalf("the active rule pack source did not choose its own kind: %q", out)
	}
}

// When more than one active source remembers a value, the replayed kind
// follows the strongest action: one finder's Warn cannot let another
// finder's mask or block through.
func TestKnownValueChoosesStrongestActiveSource(t *testing.T) {
	Forget()
	t.Cleanup(Forget)
	const value = "Alice Wonderland"
	const cat = "plugin:test:uscc"
	first := Options{
		Personal: true, Kinds: map[string]bool{cat: true},
		PluginKinds: []PluginKind{{Kind: "USCC", Cat: cat}},
		Model: func(texts []string) [][]Found {
			out := make([][]Found, len(texts))
			for i, text := range texts {
				if at := strings.Index(text, value); at >= 0 {
					out[i] = append(out[i], Found{Start: at, End: at + len(value), Label: "private_person", Score: 0.9})
				}
			}
			return out
		},
		ExtraModels: []PluginModel{pluginFinds("USCC", "USCC", cat, value, 0.9, nil)},
	}
	if out, _ := Mask("id "+value, first); !strings.Contains(out, "{{PERSON_") {
		t.Fatalf("initial mask: %q", out)
	}

	var hits []Hit
	warnModel := Options{
		Personal: true, Kinds: map[string]bool{cat: true},
		PluginKinds: []PluginKind{{Kind: "USCC", Cat: cat}},
		Actions:     map[string]string{"PERSON": Warn},
		Seen:        func(h Hit) { hits = append(hits, h) },
	}
	out, _ := Mask("again "+value, warnModel)
	if !strings.Contains(out, "{{USCC_") || strings.Contains(out, value) {
		t.Fatalf("model Warn bypassed the active rule pack: %q", out)
	}
	if len(hits) != 1 || hits[0].Kind != "USCC" || hits[0].By != ByKnown || hits[0].Action != "" {
		t.Fatalf("replayed hit %+v, want a masked USCC from known", hits)
	}

	hits = nil
	blockModel := warnModel
	blockModel.Actions = map[string]string{"USCC": Block}
	out, _ = Mask("paid "+value, blockModel)
	if !strings.Contains(out, "{{USCC_") || len(hits) != 1 || hits[0].Action != Block {
		t.Fatalf("Block did not win over the model's mask: %q, hits %+v", out, hits)
	}
}

// Two packs may use the same placeholder label with different category
// switches. A known value found by one pack follows that pack's switch,
// never another enabled pack's.
func TestKnownValueKeepsPluginCategory(t *testing.T) {
	Forget()
	t.Cleanup(Forget)
	const value = "USCC1234567890AB"
	const catA, catB = "plugin:a:uscc", "plugin:b:uscc"
	first := Options{
		Personal: true, Kinds: map[string]bool{catA: true, catB: true},
		PluginKinds: []PluginKind{{Kind: "USCC", Cat: catA}, {Kind: "USCC", Cat: catB}},
		ExtraModels: []PluginModel{pluginFinds("USCC", "USCC", catA, value, 0.9, nil)},
	}
	if out, _ := Mask("id "+value, first); !strings.Contains(out, "{{USCC_") {
		t.Fatalf("initial mask: %q", out)
	}
	onlyB := Options{
		Personal: true, Kinds: map[string]bool{catA: false, catB: true},
		PluginKinds: []PluginKind{{Kind: "USCC", Cat: catA, Off: true}, {Kind: "USCC", Cat: catB}},
	}
	if out, _ := Mask("again "+value, onlyB); out != "again "+value {
		t.Fatalf("pack A's known value borrowed pack B's switch: %q", out)
	}
	Forget()
	placeholder("USCC", value)
	if out, _ := Mask("legacy "+value, onlyB); strings.Contains(out, value) {
		t.Fatal("an old value with no source was exposed while personal masking was on")
	}
	onlyB.Personal, onlyB.Secrets = false, true
	if out, _ := Mask("legacy "+value, onlyB); out != "legacy "+value {
		t.Fatal("an unsourced plugin value was classified as a secret")
	}
}

func TestPluginKnownFromSentKeepsFinder(t *testing.T) {
	Forget()
	t.Cleanup(Forget)
	const category = "plugin:pack:code"
	for _, fixture := range []struct {
		kind, value, text string
	}{
		{"PHONE", "12345678901", `{"phone":12345678901}`},
		{"CODE", "s0000002a:14", "click s0000002a:14"},
		{"CODE", "drizzle-orm", `import "drizzle-orm"`},
	} {
		options := Options{Personal: true, Kinds: map[string]bool{category: true}, PluginKinds: []PluginKind{{Kind: fixture.kind, Cat: category}}}
		placeholder(fixture.kind, fixture.value)
		start := strings.Index(fixture.text, fixture.value)
		original := span{start: start, end: start + len(fixture.value), kind: fixture.kind, by: ByKnown, origin: knownByPlugin, cat: category, score: 0.75}
		stored := sentKnownStored([]span{original})[0]
		restored := restoreSentKnown(fixture.text, options, []span{stored})
		if len(restored) != 1 || restored[0].by != ByKnown || restored[0].origin != knownByPlugin || sentKnownStored(restored)[0] != stored {
			t.Fatalf("lost plugin provenance after replay: %+v", restored)
		}
		found := noIDs(fixture.text, noNumbers(fixture.text, knownSpans(fixture.text, options)))
		if len(found) != 1 || found[0] != restored[0] {
			t.Fatalf("replayed value in %q: %+v, want %+v", fixture.text, found, restored)
		}
		options.Kinds[category] = false
		if found := knownSpans(fixture.text, options); len(found) != 0 {
			t.Fatalf("switched-off category still matched %+v", found)
		}
	}
}

// Explicit rule-pack spans are not removed by heuristics intended only
// for the local model's false positives.
func TestPluginSpansSurviveModelHeuristics(t *testing.T) {
	Forget()
	t.Cleanup(Forget)
	for _, c := range []struct {
		name, value, kind string
	}{
		{"uuid", "550e8400-e29b-41d4-a716-446655440000", "USCC"},
		{"hex", "0123456789abcdef0123456789abcdef", "USCC"},
		{"element", "s0000002a:14", "USCC"},
	} {
		t.Run(c.name, func(t *testing.T) {
			cat := "plugin:test:" + c.name
			o := Options{
				Personal: true, Kinds: map[string]bool{cat: true},
				PluginKinds: []PluginKind{{Kind: c.kind, Cat: cat}},
				ExtraModels: []PluginModel{pluginFinds(c.kind, c.kind, cat, c.value, 0.9, nil)},
			}
			out, _ := Mask("id "+c.value, o)
			if !strings.Contains(out, "{{"+c.kind+"_") || strings.Contains(out, c.value) {
				t.Fatalf("explicit plugin span was dropped: %q", out)
			}
		})
	}
	text := `{"phone":13800138000}`
	value := "13800138000"
	at := strings.Index(text, value)
	found := []span{{start: at, end: at + len(value), kind: "PHONE", by: ByPlugin, cat: "plugin:test:phone"}}
	if got := noNumbers(text, found); len(got) != 1 {
		t.Fatalf("noNumbers dropped a plugin's explicit bare-number span: %+v", got)
	}
}

// A text remembered as sent is keyed by the rule packs' switches and
// launchers: turning a category off asks the pack again instead of reusing
// the earlier places.
func TestPluginSentCacheKeysOnRuleSwitch(t *testing.T) {
	Forget()
	resetSent()
	t.Cleanup(func() { Forget(); resetSent() })
	const value = "USCC1234567890AB"
	cat := "plugin:test:uscc"
	calls := 0
	m := PluginModel{
		Kinds: map[string]PluginKind{"USCC": {Kind: "USCC", Cat: cat}},
		Model: func(texts []string) [][]Found {
			calls++
			if calls > 1 {
				return make([][]Found, len(texts))
			}
			out := make([][]Found, len(texts))
			for i, text := range texts {
				if at := strings.Index(text, value); at >= 0 {
					out[i] = append(out[i], Found{Start: at, End: at + len(value), Label: "USCC", Score: 0.9})
				}
			}
			return out
		},
	}
	o := Options{
		Route: "anthropic/claude", Personal: true,
		Kinds: map[string]bool{cat: true}, PluginKinds: []PluginKind{{Kind: "USCC", Cat: cat}},
		ExtraModels: []PluginModel{m},
	}
	if out, _ := Mask("id "+value, o); !strings.Contains(out, "{{USCC_") {
		t.Fatalf("first mask: %q", out)
	}
	if out, _ := Mask("id "+value, o); !strings.Contains(out, "{{USCC_") {
		t.Fatalf("same settings: %q, calls %d", out, calls)
	}
	o.PluginKinds = []PluginKind{{Kind: "USCC", Cat: cat, Off: true}}
	if out, _ := Mask("id "+value, o); out != "id "+value {
		t.Fatalf("switch off: %q, calls %d; want unmasked and the pack asked again", out, calls)
	}
}
