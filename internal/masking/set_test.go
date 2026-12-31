package masking

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/pii"
	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/internal/settings"
)

// asJSON is s as settings.json has it.
func asJSON(t *testing.T, s settings.Settings) string {
	t.Helper()
	b, err := json.MarshalIndent(s, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// What Copy writes on one magpie, imported on another, gives the other
// the same masking fingerprint (eachg0 on X: the middle magpie masks
// again unless it matches), and every setting outside masking stays the
// importing magpie's own.
func TestSetImportGivesTheSameFingerprint(t *testing.T) {
	m := fake{installed: true}
	was := chosen
	chosen = func(settings.Settings) pii.Model { return m }
	t.Cleanup(func() { chosen = was })

	from := settings.Defaults()
	from.Redact, from.RedactShape, from.RedactPersonal = true, true, true
	from.RedactKinds = map[string]bool{"ip": true, "home": false}
	from.RedactWords = []string{"Nightjar", "百度"}
	from.RedactWordsAnyCase, from.RedactWordsWhole = true, true
	from.RedactRules = []redact.Rule{{Kind: "OC_KEY", Prefix: "oc_sk_"}, {Kind: "TICKET", Regex: `TCK-\d{6}`}}
	from.RedactActions = map[string]string{"EMAIL": redact.Warn, "API_KEY": redact.Block}
	from.RedactAllow = []string{"ops@example.com"}
	from.RedactModel, from.RedactModelName = true, m.ID()
	from.RedactModelScore = map[string]float64{m.ID(): 0.8}
	if err := settings.Save(from); err != nil {
		t.Fatal(err)
	}
	from = settings.Load()
	text := ExportText(from)
	want := Fingerprint(from)
	if want == "" {
		t.Fatal("the settings exported mask nothing")
	}

	// the other magpie: its own words, and settings of its own beside them
	to := settings.Defaults()
	to.Redact, to.RedactWords, to.RedactWordsWhole = false, []string{"globex"}, false
	to.Name, to.Port, to.RedactModelDir, to.RedactRouteTo = "sub-2", 3490, "/data/models", "mine/model"
	to.RedactModelOff = true
	if err := settings.Save(to); err != nil {
		t.Fatal(err)
	}
	before := settings.Load()
	if Fingerprint(before) == want {
		t.Fatal("the two magpies masked alike before the import")
	}
	if err := Import([]byte(text)); err != nil {
		t.Fatal(err)
	}
	after := settings.Load()
	if got := Fingerprint(after); got != want {
		t.Fatalf("fingerprint after import %q, want the exporter's %q", got, want)
	}
	// nothing outside the set changed
	keep := before
	Export(after).Apply(&keep)
	if a, k := asJSON(t, after), asJSON(t, keep); a != k {
		t.Errorf("the import changed settings outside masking:\n got %s\nwant %s", a, k)
	}
	if after.Name != "sub-2" || after.Port != 3490 || after.RedactModelDir != "/data/models" || after.RedactRouteTo != "mine/model" {
		t.Errorf("this computer's own settings changed: %q %d %q %q", after.Name, after.Port, after.RedactModelDir, after.RedactRouteTo)
	}
	// copied back, the text is the same
	if ExportText(after) != text {
		t.Errorf("exported again:\n%s\nwant\n%s", ExportText(after), text)
	}
}

// Masking's one switch goes with the set (#11144, gaudimla): a set that
// masks, imported where masking is turned off as a whole, masks there, and
// one copied where it is turned off leaves nothing masked, every choice
// under the switch kept. Either way the two have one fingerprint.
func TestSetCarriesTheSwitch(t *testing.T) {
	masks := settings.Defaults()
	masks.Redact, masks.RedactWords, masks.RedactModelOff = true, []string{"Northwind"}, true
	off := masks
	off.MaskingOff = true
	other := settings.Defaults()
	other.Redact, other.RedactWords, other.RedactModelOff = true, []string{"globex"}, true
	otherOff := other
	otherOff.MaskingOff = true
	for _, c := range []struct {
		name     string
		from, to settings.Settings
		text     func(string) string
		masks    bool
	}{
		{"on, where it is off", masks, otherOff, nil, true},
		{"off, where it is on", off, other, nil, false},
		{"on, where it is on", masks, other, nil, true},
		{"off, where it is off", off, otherOff, nil, false},
		// a copy made with the switch off before a set told of it
		{"off untold, where it is off", off, otherOff, func(s string) string {
			return strings.Replace(s, `"off": true,`, "", 1)
		}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			if err := settings.Save(c.to); err != nil {
				t.Fatal(err)
			}
			text, want := ExportText(c.from), Fingerprint(c.from)
			if c.text != nil {
				whole := text
				if text, want = c.text(text), Fingerprint(masks); text == whole {
					t.Fatal("the case is the whole text")
				}
			}
			if (want != "") != c.masks {
				t.Fatalf("the exporter's fingerprint is %q", want)
			}
			if err := Import([]byte(text)); err != nil {
				t.Fatal(err)
			}
			after := settings.Load()
			if got := Fingerprint(after); got != want {
				t.Errorf("fingerprint %q after the import, want %q", got, want)
			}
			if Wanted(after) != c.masks {
				t.Errorf("masks: %v, want %v", Wanted(after), c.masks)
			}
			if !after.Redact || !reflect.DeepEqual(after.RedactWords, []string{"Northwind"}) {
				t.Errorf("the choices under the switch: redact %v, words %v", after.Redact, after.RedactWords)
			}
		})
	}
}

// Text that isn't a whole set, or a set with a value magpie refuses,
// imports nothing: the settings are as they were.
func TestSetImportAllOrNothing(t *testing.T) {
	st := settings.Defaults()
	st.Redact, st.RedactWords, st.Name = true, []string{"acme"}, "hq"
	if err := settings.Save(st); err != nil {
		t.Fatal(err)
	}
	before := settings.Load()
	good := Export(settings.Settings{Redact: true, RedactWords: []string{"globex"}})
	text := ExportText(settings.Settings{Redact: true, RedactWords: []string{"globex"}})
	cut := text[:len(text)/2]
	bad := map[string]string{
		"empty":         "",
		"cut short":     cut,
		"words alone":   "globex\ninitech",
		"a key missing": strings.Replace(text, `"allow": [],`, "", 1),
		"a key unknown": strings.Replace(text, `"kind":`, `"extra": 1, "kind":`, 1),
		"bad switch":    strings.Replace(text, `"redact": true`, `"off": "no", "redact": true`, 1),
		"another kind":  strings.Replace(text, SetKind, "magpie-backup", 1),
		"bad type":      strings.Replace(text, `"redact": true`, `"redact": "yes"`, 1),
		"model cut":     strings.Replace(text, `"scores": {}`, "", 1),
		"bad regex":     strings.Replace(text, `"rules": []`, `"rules": [{"kind": "X", "regex": "("}]`, 1),
		"bad action":    strings.Replace(text, `"actions": {}`, `"actions": {"EMAIL": "shout"}`, 1),
		"bad score":     strings.Replace(text, `"scores": {}`, `"scores": {"m": 7}`, 1),
		"trailing":      text + " {}",
	}
	if !good.Secrets {
		t.Fatal("the good set masks nothing")
	}
	for name, b := range bad {
		if b == text {
			t.Fatalf("%s: the case is the good text (the fixture's key moved)", name)
		}
		if err := Import([]byte(b)); err == nil {
			t.Errorf("%s: imported", name)
		}
		if got := settings.Load(); !reflect.DeepEqual(got, before) {
			t.Errorf("%s: the settings changed", name)
		}
	}
	if err := Import([]byte(text)); err != nil {
		t.Fatalf("the whole text: %v", err)
	}
	if got := settings.Load(); !reflect.DeepEqual(got.RedactWords, []string{"globex"}) || got.Name != "hq" {
		t.Errorf("after the good import: words %v, name %q", got.RedactWords, got.Name)
	}
}

// What is done with images goes in the set and comes back from it; a
// set copied on a magpie from before images were masked imports with
// them masked, as by default; an images part that isn't whole imports
// nothing.
func TestSetImages(t *testing.T) {
	m := fake{installed: true}
	was := chosen
	chosen = func(settings.Settings) pii.Model { return m }
	t.Cleanup(func() { chosen = was })
	for _, st := range []settings.Settings{
		{Redact: true, RedactImagesOff: true},
		{Redact: true, RedactImagesStrict: true},
		{Redact: true},
	} {
		text := ExportText(st)
		s, err := ParseSet([]byte(text))
		if err != nil {
			t.Fatal(err)
		}
		var got settings.Settings
		s.Apply(&got)
		if got.RedactImagesOff != st.RedactImagesOff || got.RedactImagesStrict != st.RedactImagesStrict {
			t.Errorf("%s: images off %v strict %v", text, got.RedactImagesOff, got.RedactImagesStrict)
		}
	}
	text := ExportText(settings.Settings{Redact: true, RedactImagesOff: true, RedactImagesStrict: true})
	at := strings.Index(text, `"images"`)
	end := strings.Index(text[at:], "}") + at + 1
	if at < 0 || !strings.Contains(text[at:end], `"strict": true`) {
		t.Fatalf("no images part in\n%s", text)
	}
	old := text[:at] + text[end:]
	old = strings.Replace(old, ",\n  \n}", "\n}", 1)
	s, err := ParseSet([]byte(old))
	if err != nil {
		t.Fatalf("a set from before images: %v\n%s", err, old)
	}
	got := settings.Settings{RedactImagesOff: true, RedactImagesStrict: true}
	s.Apply(&got)
	if got.RedactImagesOff || got.RedactImagesStrict {
		t.Errorf("a set from before images left them off %v, strict %v", got.RedactImagesOff, got.RedactImagesStrict)
	}
	for name, b := range map[string]string{
		"a key missing": strings.Replace(text, `"strict": true`, `"x": true`, 1),
		"a key more":    strings.Replace(text, `"strict": true`, `"strict": true, "blur": true`, 1),
		"bad type":      strings.Replace(text, `"strict": true`, `"strict": "yes"`, 1),
	} {
		if b == text {
			t.Fatalf("%s: the case is the good text", name)
		}
		if _, err := ParseSet([]byte(b)); err == nil {
			t.Errorf("%s: parsed", name)
		}
	}
}
