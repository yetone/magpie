package provider

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/lazyre"
)

// A decision API names a request's questions and a choice's options by
// keys, and some take only short or plain ones. Google's Decisions API
// takes a question key of 1 to 64 of [A-Za-z0-9_-], and an option id of 1
// to 128 characters (up to 512 UTF-8 bytes) with no leading or trailing
// space, control character or non-ASCII space; a longer one is turned
// away, failing the whole call ("CreateDecisionRequest.questions[level]
// .choice.criteria[…]: must have an id of at most 128 characters": a
// routing group's intents written as whole paragraphs, jwaitq on
// Discord). A Clef on Workers AI takes a question id of up to 100 of
// [A-Za-z0-9_.-]. OpenAI, Vercel and Jev document no such limits, so
// their keys go as they are.
//
// DecideAskNamed renames, before the request goes in the vendor's own
// shape (DecideAsk), each key the vendor would turn away: an option to
// a short id of its own text with the whole text in its description,
// which the model reads, and a question to a plain key. The answer is
// read back under the names the caller asked by (DecideNames.Answer).

// DecideNames is what DecideAskNamed renamed in a request, to be put
// back in its answer.
type DecideNames struct {
	questions map[string]string            // the key sent: the key asked
	options   map[string]map[string]string // the question's key sent: the id sent: the option asked
}

// decideKeyRules is what a vendor takes as a key: a question key it
// takes matches question, at most maxQ long and of ASCII letters, digits
// and keyMarks; an option id passes option (nil: any).
type decideKeyRules struct {
	question *lazyre.RE
	maxQ     int
	keyMarks string
	option   func(string) bool
}

var (
	googleQuestionKey = lazyre.New(`^[A-Za-z0-9_-]{1,64}$`)
	clefQuestionKey   = lazyre.New(`^[A-Za-z0-9_.-]{1,100}$`)
)

// googleOptionMax is the most of an option id Google takes, in characters
// and in UTF-8 bytes.
const (
	googleOptionRunes = 128
	googleOptionBytes = 512
)

// googleOptionOK is whether Google takes id as a choice's option id.
func googleOptionOK(id string) bool {
	n := utf8.RuneCountInString(id)
	if n == 0 || n > googleOptionRunes || len(id) > googleOptionBytes || !utf8.ValidString(id) {
		return false
	}
	for i, r := range id {
		switch {
		case unicode.IsControl(r), unicode.IsSpace(r) && r != ' ':
			return false
		case r == ' ' && (i == 0 || i == len(id)-1):
			return false
		}
	}
	return true
}

// decideRules is what via (and model, a Clef) takes as keys, and
// whether it has rules at all.
func decideRules(via, model string) (decideKeyRules, bool) {
	switch {
	case via == ViaGoogle:
		return decideKeyRules{question: googleQuestionKey, maxQ: 64, keyMarks: "_-", option: googleOptionOK}, true
	case via == ViaCloudflare && CloudflareClef(model):
		return decideKeyRules{question: clefQuestionKey, maxQ: 100, keyMarks: "_.-"}, true
	}
	return decideKeyRules{}, false
}

// DecideAskNamed is DecideAsk of body after renaming what via would turn
// away as a key, and what it renamed.
func DecideAskNamed(via, model string, body []byte) ([]byte, DecideNames) {
	var names DecideNames
	rules, ok := decideRules(via, model)
	if !ok {
		return DecideAsk(via, model, body), names
	}
	var q map[string]any
	if json.Unmarshal(body, &q) != nil {
		return DecideAsk(via, model, body), names
	}
	qs, ok := q["questions"].(map[string]any)
	if !ok {
		return DecideAsk(via, model, body), names
	}
	renamed := false
	sent := map[string]any{}
	keys := slices.Sorted(maps.Keys(qs))
	// a key the vendor takes keeps its name; one it doesn't is given a
	// name no other question has
	taken := newKeysTaken()
	for _, k := range keys {
		if rules.question.MatchString(k) {
			taken.keys[k] = true
		}
	}
	for _, k := range keys {
		key := k
		if !rules.question.MatchString(k) {
			key = plainKey(k, rules, taken)
			if names.questions == nil {
				names.questions = map[string]string{}
			}
			names.questions[key] = k
			renamed = true
		}
		v := qs[k]
		if x, ok := v.(map[string]any); ok && x["type"] == "choice" && rules.option != nil {
			if c, ok := x["criteria"].(map[string]any); ok {
				if out, back := shortOptions(c, rules.option); back != nil {
					x["criteria"] = out
					if names.options == nil {
						names.options = map[string]map[string]string{}
					}
					names.options[key] = back
					renamed = true
				}
			}
		}
		sent[key] = v
	}
	if !renamed {
		return DecideAsk(via, model, body), names
	}
	q["questions"] = sent
	b, err := json.Marshal(q)
	if err != nil {
		return DecideAsk(via, model, body), DecideNames{}
	}
	return DecideAsk(via, model, b), names
}

// keysTaken are the keys a request's questions, or a choice's options,
// have so far, and for each key renamed ones begin with, the number the
// next of them is tried with. Tried from 2 again for each, some tens of
// thousands of questions named with no letter or digit, which a request
// has room for, took minutes to be named.
type keysTaken struct {
	keys map[string]bool
	next map[string]int
}

func newKeysTaken() keysTaken {
	return keysTaken{keys: map[string]bool{}, next: map[string]int{}}
}

// free takes base, or the first of numbered(2), numbered(3)… that none
// has.
func (t keysTaken) free(base string, numbered func(n int) string) string {
	key := base
	if t.keys[base] {
		n := max(t.next[base], 2)
		for key = numbered(n); t.keys[key]; key = numbered(n) {
			n++
		}
		t.next[base] = n + 1
	}
	t.keys[key] = true
	return key
}

// plainKey is a question key rules takes for k, none of taken: k's
// letters, digits and the marks rules allows, the rest as "_", or
// "question" when none are left, with a number after it where that is
// taken.
func plainKey(k string, rules decideKeyRules, taken keysTaken) string {
	var b strings.Builder
	for _, r := range k {
		switch {
		case r < utf8.RuneSelf && (unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune(rules.keyMarks, r)):
			b.WriteRune(r)
		case !strings.HasSuffix(b.String(), "_"):
			b.WriteByte('_')
		}
	}
	base := strings.Trim(b.String(), "_")
	if base == "" {
		base = "question"
	}
	if len(base) > rules.maxQ-8 { // room for a number after it
		base = base[:rules.maxQ-8]
	}
	return taken.free(base, func(n int) string { return fmt.Sprintf("%s_%d", base, n) })
}

// shortOptions is a choice's criteria with each option ok turns away
// renamed (optionID), its text kept in its description, and each
// renamed id's option; nil when none was.
func shortOptions(c map[string]any, ok func(string) bool) (map[string]any, map[string]string) {
	var long []string
	taken := newKeysTaken()
	for k := range c {
		if ok(k) {
			taken.keys[k] = true
		} else {
			long = append(long, k)
		}
	}
	if len(long) == 0 {
		return nil, nil
	}
	slices.Sort(long)
	out := make(map[string]any, len(c))
	for k, d := range c {
		if taken.keys[k] {
			out[k] = d
		}
	}
	back := map[string]string{}
	for _, k := range long {
		id := optionID(k, taken)
		back[id] = k
		// the model reads the option whole in its description, and what
		// the caller said of it after
		desc := k
		if s, _ := c[k].(string); strings.TrimSpace(s) != "" {
			desc = k + "\n" + s
		}
		out[id] = desc
	}
	return out, back
}

// optionShown is how much of an option's text its id keeps: well under
// Google's 128 characters, with room for a number after it.
const (
	optionShownRunes = 100
	optionShownBytes = 120
)

// optionID is a short id for the option k, none of taken: its text with
// control characters and other spaces as one ASCII space, cut to its
// first optionShownRunes characters with "…" after, and a number after
// that where the id is taken.
func optionID(k string, taken keysTaken) string {
	var b strings.Builder
	space := false
	for _, r := range k {
		if r == utf8.RuneError || unicode.IsControl(r) || unicode.IsSpace(r) {
			space = true
			continue
		}
		if space && b.Len() > 0 {
			b.WriteByte(' ')
		}
		space = false
		b.WriteRune(r)
	}
	cut := b.String()
	if utf8.RuneCountInString(cut) > optionShownRunes || len(cut) > optionShownBytes {
		n, end := 0, 0
		for i, r := range cut {
			if n == optionShownRunes || i+utf8.RuneLen(r) > optionShownBytes {
				break
			}
			n, end = n+1, i+utf8.RuneLen(r)
		}
		cut = strings.TrimRight(cut[:end], " ") + "…"
	}
	if cut == "" {
		cut = "option"
	}
	return taken.free(cut, func(n int) string { return fmt.Sprintf("%s (%d)", cut, n) })
}

// Answer is a System One answer (b, as DecideResult gives it) under the
// names its request asked by: each renamed question's answer under its
// own key, and a renamed option, chosen or given a probability, as its
// own text. An answer that is no System One answer is as it is.
func (n DecideNames) Answer(b []byte) []byte {
	if n.questions == nil && n.options == nil {
		return b
	}
	var out map[string]json.RawMessage
	if json.Unmarshal(b, &out) != nil {
		return b
	}
	var answers map[string]map[string]any
	if json.Unmarshal(out["answers"], &answers) != nil || answers == nil {
		return b
	}
	back := make(map[string]map[string]any, len(answers))
	for k, a := range answers {
		if opts := n.options[k]; opts != nil && a != nil {
			if c, ok := a["choice"].(string); ok {
				if was, ok := opts[c]; ok {
					a["choice"] = was
				}
			}
			if ps, ok := a["probabilities"].(map[string]any); ok {
				named := make(map[string]any, len(ps))
				for o, p := range ps {
					if was, ok := opts[o]; ok {
						o = was
					}
					named[o] = p
				}
				a["probabilities"] = named
			}
		}
		if was, ok := n.questions[k]; ok {
			k = was
		}
		back[k] = a
	}
	raw, err := json.Marshal(back)
	if err != nil {
		return b
	}
	out["answers"] = raw
	if b, err := json.Marshal(out); err == nil {
		return b
	}
	return b
}
