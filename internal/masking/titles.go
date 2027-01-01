package masking

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/yetone/magpie/internal/pii"
	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/internal/settings"
)

// ErrModelNotReady is Titles' where the local model the settings ask for
// isn't on this computer yet.
var ErrModelNotReady = errors.New("the masking model isn't ready")

// Titles is ts, sessions' titles, as they go to the user's other computers
// (davsync), each value found in one replaced by the placeholder a preview
// gives it. What is masked is stricter than in a request to a vendor:
// secrets and personal data both are, with masking turned off too, and a
// value of a kind that is only warned of is masked. A title with a value of
// a kind the user blocks comes back empty.
//
// It is all of them or none: where the settings can't be read, or the local
// model or a rule pack isn't ready, fails or doesn't finish, it is an error
// and no title is given, not one masked by the rules alone.
func Titles(ctx context.Context, ts []string) (out []string, err error) {
	defer func() {
		if p := recover(); p != nil {
			out, err = nil, fmt.Errorf("masking failed: %v", p)
		}
	}()
	o, err := titleOptions(ctx)
	if err != nil {
		return nil, err
	}
	whole := make([]string, len(ts))
	for i, t := range ts {
		whole[i] = wholeWords(t)
	}
	held := map[int]bool{}
	out = redact.PreviewEach(whole, o, func(i int, h redact.Hit) {
		if h.Action == redact.Block {
			held[i] = true
		}
	})
	for i := range held {
		out[i] = ""
	}
	return out, nil
}

// titleSettings is st as titles are masked by it.
func titleSettings(st settings.Settings) settings.Settings {
	off := !Wanted(st)
	st.MaskingOff = false
	st.Redact, st.RedactPersonal, st.RedactShape = true, true, false
	st.RedactModelStrict = false // a title always waits for the model (titleOptions)
	if off && !st.RedactModel && !chosen(st).Installed() {
		// masking is off, so its model was never asked for: the rules mask,
		// and none is downloaded for the titles
		st.RedactModelAuto, st.RedactModelOff = false, true
	}
	acts := make(map[string]string, len(st.RedactActions))
	for kind, act := range st.RedactActions {
		if act != redact.Warn {
			acts[kind] = act
		}
	}
	st.RedactActions = acts
	return st
}

// titleOptions is the masking Titles does.
func titleOptions(ctx context.Context) (redact.Options, error) {
	st, err := settings.SharedChecked()
	if err != nil {
		return redact.Options{}, fmt.Errorf("masking's settings can't be read: %w", err)
	}
	st = titleSettings(st)
	m, err := titleModel(st)
	if err != nil {
		return redact.Options{}, err
	}
	o := optionsOf(ctx, st)
	if m != nil {
		least := o.MinScore
		o.Model = wholeModel(ctx, m, "the local model", "", func() float64 { return least })
	}
	return o, nil
}

// titleModel is the local model titles are read by, nil for none. One not on
// this computer yet is ErrModelNotReady, its download started as optionsOf
// starts it for a request.
func titleModel(st settings.Settings) (pii.Model, error) {
	if !ModelWanted(st) {
		return nil, nil
	}
	m := picked(st)
	if m.Installed() {
		return m, nil
	}
	if m.ManagesWeights() {
		fetch(m, st.RedactModel)
	}
	return nil, ErrModelNotReady
}

// TitlesPrint names how Titles masks now, as Fingerprint names how a
// request is: what Titles made of a title holds while it is the same, and
// not where it is an error, as Titles' while the local model isn't here.
func TitlesPrint() (string, error) {
	st, err := settings.SharedChecked()
	if err != nil {
		return "", err
	}
	st = titleSettings(st)
	if _, err := titleModel(st); err != nil {
		return "", err
	}
	return Fingerprint(st), nil
}

// wholeWords is a title without what only the start of is in it, which the
// rules don't know for what it is: a private key with no end, and, where the
// title was cut short (sessions' end in … then), the word it was cut in, half
// a key or an address. Han and kana have no spaces between words and stay.
func wholeWords(t string) string {
	if i := strings.LastIndex(t, "-----BEGIN "); i >= 0 && !strings.Contains(t[i:], "-----END ") {
		return strings.TrimSpace(t[:i])
	}
	s, cut := strings.CutSuffix(strings.TrimSpace(t), "…")
	if !cut {
		return t
	}
	s = strings.TrimSpace(strings.TrimRightFunc(s, func(r rune) bool {
		return !unicode.IsSpace(r) && !unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana) && !strings.ContainsRune("，。、；：？！（）「」『』《》“”", r)
	}))
	if s == "" {
		return ""
	}
	return s + "…"
}
