package masking

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/pii"
	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/internal/settings"
)

// SetKind marks a Set's JSON as magpie's masking settings.
const SetKind = "magpie-masking"

// Set is every setting Fingerprint covers, and nothing else: what
// Settings › Privacy & Security's Copy writes and its Import takes (eachg0 on X:
// magpies on a LAN that forward through one magpie mask once only when
// their fingerprints match, and only the words could be copied over; a
// whole Sync & Backup import brought every other setting with it). Keys,
// accounts and the rest of the settings are never in it, nor the local
// models' folder or where masked requests are sent instead, which are
// this computer's.
type Set struct {
	Kind    string `json:"kind"`
	Version int    `json:"version"`
	// Off is masking turned off as a whole (settings.MaskingOff), the
	// rest what applies once it is on. Written only when it is: a copy
	// without it, one from a magpie before the switch too, turns the
	// switch on, so what it says to mask is masked (#11144)
	Off      bool              `json:"off,omitempty"`
	Secrets  bool              `json:"redact"`
	Shape    bool              `json:"shape"`
	Personal bool              `json:"personal"`
	Kinds    map[string]bool   `json:"kinds"`
	Words    []string          `json:"words"`
	AnyCase  bool              `json:"anyCase"`
	Whole    bool              `json:"whole"`
	Rules    []redact.Rule     `json:"rules"`
	Actions  map[string]string `json:"actions"`
	Allow    []string          `json:"allow"`
	Model    SetModel          `json:"model"`
	// Images is what is done with the text in images; nil in a copy
	// from a magpie before images were masked, whose import has them
	// masked as by default
	Images *SetImages `json:"images,omitempty"`
}

// SetImages is what a Set does with the text in images.
type SetImages struct {
	On     bool `json:"on"`
	Strict bool `json:"strict"`
}

// SetModel is the local model in a Set: whether masking asks it, which
// one, and the thresholds the user set.
type SetModel struct {
	On     bool               `json:"on"`
	Name   string             `json:"name"`
	Scores map[string]float64 `json:"scores"`
	// Strict holds back what the model hasn't read (RedactModelStrict);
	// not in a set from before there was this, which has it off
	Strict bool `json:"strict,omitempty"`
}

// Export is st's masking settings as a Set. The model is the one masking
// asks under st (on by default counts as on), named as Fingerprint names
// it, so the magpie importing it asks the same one.
func Export(st settings.Settings) Set {
	s := Set{
		Kind: SetKind, Version: 1, Off: st.MaskingOff,
		Secrets: st.Redact, Shape: st.RedactShape, Personal: st.RedactPersonal,
		Kinds: orEmpty(st.RedactKinds), Words: slices.Clone(st.RedactWords),
		AnyCase: st.RedactWordsAnyCase, Whole: st.RedactWordsWhole,
		Rules: slices.Clone(st.RedactRules), Actions: orEmpty(st.RedactActions), Allow: slices.Clone(st.RedactAllow),
		Model:  SetModel{On: ModelWanted(st), Name: st.RedactModelName, Scores: orEmpty(st.RedactModelScore), Strict: st.RedactModelStrict},
		Images: &SetImages{On: !st.RedactImagesOff, Strict: st.RedactImagesStrict},
	}
	if s.Model.On {
		s.Model.Name = chosen(st).ID()
	}
	if s.Words == nil {
		s.Words = []string{}
	}
	if s.Rules == nil {
		s.Rules = []redact.Rule{}
	}
	if s.Allow == nil {
		s.Allow = []string{}
	}
	return s
}

func orEmpty[V any](m map[string]V) map[string]V {
	if m == nil {
		return map[string]V{}
	}
	return maps.Clone(m)
}

// ErrNotASet is text that isn't a whole Set as Export writes it.
var ErrNotASet = errors.New("this isn't magpie's masking settings as Copy writes them, so nothing was imported")

// The GUI shows these through t(), so each is one fixed text.
var (
	errEmptyWord = errors.New("a masked word is empty, so nothing was imported")
	errBadScore  = errors.New("a local model's threshold is out of range, so nothing was imported")
)

// ParseSet reads b as a Set, all of it or nothing: every key Export
// writes must be there and no other, each of its own type, else
// ErrNotASet. A value magpie refuses (a rule that doesn't compile) is
// refused when it is saved.
func ParseSet(b []byte) (Set, error) {
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(b, &keys); err != nil {
		return Set{}, ErrNotASet
	}
	want, _ := json.Marshal(Export(settings.Settings{}))
	var wantKeys map[string]json.RawMessage
	_ = json.Unmarshal(want, &wantKeys)
	// a copy from before images were masked has no images
	if _, ok := keys["images"]; !ok {
		delete(wantKeys, "images")
	}
	// nor off, unless masking is
	if raw, ok := keys["off"]; ok {
		wantKeys["off"] = raw
	}
	if len(keys) != len(wantKeys) {
		return Set{}, ErrNotASet
	}
	for k := range wantKeys {
		if _, ok := keys[k]; !ok {
			return Set{}, ErrNotASet
		}
	}
	if raw, ok := keys["images"]; ok {
		var m map[string]json.RawMessage
		if json.Unmarshal(raw, &m) != nil || len(m) != 2 || m["on"] == nil || m["strict"] == nil {
			return Set{}, ErrNotASet
		}
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(keys["model"], &m) != nil {
		return Set{}, ErrNotASet
	}
	delete(m, "strict") // there only where it is on
	if len(m) != 3 || m["on"] == nil || m["name"] == nil || m["scores"] == nil {
		return Set{}, ErrNotASet
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	var s Set
	if err := dec.Decode(&s); err != nil || dec.More() {
		return Set{}, ErrNotASet
	}
	if s.Kind != SetKind || s.Version != 1 {
		return Set{}, ErrNotASet
	}
	for _, w := range s.Words {
		if strings.TrimSpace(w) == "" {
			return Set{}, errEmptyWord
		}
	}
	for _, v := range s.Model.Scores {
		if math.IsNaN(v) || !(v >= pii.Floor && v < 1) {
			return Set{}, errBadScore
		}
	}
	return s, nil
}

// Apply puts s in place of st's masking settings and leaves every other
// setting as it was. The model on is the user's choice, as turning it on
// in Settings › Privacy & Security is; one not downloaded here yet is downloaded
// when masking first asks it, as then.
func (s Set) Apply(st *settings.Settings) {
	st.MaskingOff = s.Off
	st.Redact, st.RedactShape, st.RedactPersonal = s.Secrets, s.Shape, s.Personal
	st.RedactKinds = nilIfEmpty(s.Kinds)
	st.RedactWords = slices.Clone(s.Words)
	if len(st.RedactWords) == 0 {
		st.RedactWords = nil
	}
	st.RedactWordsAnyCase, st.RedactWordsWhole = s.AnyCase, s.Whole
	st.RedactRules = slices.Clone(s.Rules)
	if len(st.RedactRules) == 0 {
		st.RedactRules = nil
	}
	st.RedactActions = nilIfEmpty(s.Actions)
	st.RedactAllow = slices.Clone(s.Allow)
	if len(st.RedactAllow) == 0 {
		st.RedactAllow = nil
	}
	st.RedactModel, st.RedactModelOff, st.RedactModelAuto = s.Model.On, !s.Model.On, false
	st.RedactModelName = s.Model.Name
	st.RedactModelScore = nilIfEmpty(s.Model.Scores)
	st.RedactModelStrict = s.Model.Strict
	st.RedactImagesOff, st.RedactImagesStrict = false, false
	if s.Images != nil {
		st.RedactImagesOff, st.RedactImagesStrict = !s.Images.On, s.Images.Strict
	}
}

func nilIfEmpty[V any](m map[string]V) map[string]V {
	if len(m) == 0 {
		return nil
	}
	return maps.Clone(m)
}

// Import saves the masking settings text holds (ParseSet) in place of
// this magpie's, the rest of the settings kept, or nothing at all.
func Import(text []byte) error {
	s, err := ParseSet(text)
	if err != nil {
		return err
	}
	return settings.Edit(func(st *settings.Settings) error {
		s.Apply(st)
		return nil
	})
}

// ExportText is st's Set as Copy puts it on the clipboard.
func ExportText(st settings.Settings) string {
	b, err := json.MarshalIndent(Export(st), "", "  ")
	if err != nil {
		return ""
	}
	return string(b)
}
