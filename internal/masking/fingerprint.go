package masking

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"

	"github.com/yetone/magpie/internal/pii"
	"github.com/yetone/magpie/internal/settings"
)

// Fingerprint names what st has a request masked by: every setting that
// changes what is masked (the kinds, the user's words and rules, what each
// kind does, what is let through, the local model and its threshold), as
// a hash, so two magpies can tell they mask alike without either telling
// the other its words. "" when st masks nothing.
//
// A magpie that passes a request on to another (a Remote magpie) after
// masking it says so with this; the other masks it again only when its
// own fingerprint differs: masked twice by the same settings, the second
// pass finds nothing the first left, and costs the request another run of
// the rules and of the local model (YeYaka88 on X). It starts no download.
func Fingerprint(st settings.Settings) string {
	if !Wanted(st) {
		return ""
	}
	st = Live(st)
	type modelPart struct {
		ID         string  `json:"id"`
		Score      float64 `json:"score"`
		Generation string  `json:"generation,omitempty"`
	}
	f := struct {
		Secrets   bool              `json:"secrets"`
		Personal  bool              `json:"personal"`
		Kinds     map[string]bool   `json:"kinds,omitempty"`
		Words     []string          `json:"words,omitempty"`
		AnyCase   bool              `json:"anyCase,omitempty"`
		Whole     bool              `json:"whole,omitempty"`
		Rules     any               `json:"rules,omitempty"`
		Actions   map[string]string `json:"actions,omitempty"`
		Allow     []string          `json:"allow,omitempty"`
		Shape     bool              `json:"shape,omitempty"`
		Model     *modelPart        `json:"model,omitempty"`
		RulePacks []string          `json:"rulePacks,omitempty"`
		// Images: "" sent as written, as a magpie from before images
		// were masked sends them, so a magpie that covers their text
		// never takes such a one's masking for its own
		Images string `json:"images,omitempty"`
		// ModelStrict: nothing goes the local model hasn't read in full,
		// its being absent included, so what a magpie without it masked
		// is masked again
		ModelStrict bool `json:"modelStrict,omitempty"`
	}{
		Secrets: st.Redact, Personal: st.RedactPersonal, Kinds: st.RedactKinds, Words: st.RedactWords,
		AnyCase: st.RedactWordsAnyCase, Whole: st.RedactWordsWhole, Rules: st.RedactRules,
		Actions: st.RedactActions, Allow: st.RedactAllow, Shape: st.RedactShape,
		Images: imagesPart(st),
	}
	if (st.Redact || st.RedactPersonal) && ModelWanted(st) {
		// the model optionsCtx asks, without picked's download: one not
		// on disk masks nothing yet, so it isn't part of it
		f.ModelStrict = st.RedactModelStrict
		if m := chosen(st); installed(m) {
			f.Model = &modelPart{ID: m.ID(), Score: pii.Threshold(st.RedactModelScore, m), Generation: m.Generation()}
		}
	}
	if st.RedactPersonal {
		var parts []string
		for _, p := range pii.RulePacks() {
			if p.Covers(st.RedactKinds) {
				parts = append(parts, p.ID+":"+p.Generation())
			}
		}
		slices.Sort(parts)
		f.RulePacks = parts
	}
	b, err := json.Marshal(f)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:16])
}

// imagesPart is what st does with the text in images, as Fingerprint
// names it.
func imagesPart(st settings.Settings) string {
	switch {
	case st.RedactImagesOff:
		return ""
	case st.RedactImagesStrict:
		return "strict"
	}
	return "covered"
}

// chosen is the model optionsCtx asks under st, without picked's download;
// a var for tests.
var chosen = func(st settings.Settings) pii.Model { return pii.Of(pii.Choose(st.RedactModelName, true)) }
