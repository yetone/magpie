package provider

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/settings"
)

// OpenAI's Daybreak, as Codex turns it on and off (IcyLiqu1d on X: an
// account with Daybreak listed its models in magpie, with nowhere to turn
// it on). It is not a model: the ChatGPT backend lists, for each model and
// the account asking, the Cyber access programs it may ask the model under
// (available_access_programs.cyber, catalog.Model's Cyber), and a request
// names one in access_programs ({"cyber":"daybreak_blue"}). Codex's
// /daybreak keeps the choice, and each turn sends what the model's list
// offers for it (codex-rs ModelAccessPrograms.select_saved): on, the first
// of daybreak_blue and daybreak_red; off, standard; unset, nothing, the
// backend deciding. A choice the model's list doesn't offer sends nothing
// either. The backend still says whether the account may
// (access_program_not_enabled, which reaches the client as it came).

// cyberPrograms are the Cyber programs Codex knows; another in a list is
// left out, as Codex leaves it (deserialize_known_cyber_access_programs).
var cyberPrograms = []string{"standard", "daybreak_blue", "daybreak_red"}

// CodexDaybreak is settings.CodexDaybreak: "" as each request asks, "on"
// or "off". A value this magpie doesn't know is read as "".
func CodexDaybreak() string {
	v := strings.TrimSpace(heldSettings().CodexDaybreak)
	if !slices.Contains(settings.CodexDaybreaks, v) {
		return ""
	}
	return v
}

// SetCodexDaybreak sets settings.CodexDaybreak.
func SetCodexDaybreak(v string) error {
	v = strings.TrimSpace(v)
	if !slices.Contains(settings.CodexDaybreaks, v) {
		return fmt.Errorf("Daybreak must be one of %q, not %q", settings.CodexDaybreaks[1:], v)
	}
	s := settings.Load()
	if s.CodexDaybreak == v {
		return nil
	}
	s.CodexDaybreak = v
	return settings.Save(s)
}

// CodexOffersDaybreak says a ChatGPT account in magpie lists a model it may
// ask under Daybreak: the editor offers the switch then, or when it is set.
func CodexOffersDaybreak() bool {
	for _, l := range Logins("codex") {
		live, _, ok := catalog.LiveShared(accountModels("codex", l.User))
		if !ok {
			continue
		}
		if slices.ContainsFunc(live, func(m catalog.Model) bool { return daybreakOf(m.Cyber) != "" }) {
			return true
		}
	}
	return false
}

// CodexDaybreakShown is what the ChatGPT subscription's editor shows for
// Daybreak: "" (no row) when no account's list offers it and nothing is
// set, else the choice, "auto" for Automatic.
func CodexDaybreakShown() string {
	if v := CodexDaybreak(); v != "" {
		return v
	}
	if CodexOffersDaybreak() {
		return "auto"
	}
	return ""
}

// daybreakOf is the Daybreak program of those offered Codex picks:
// daybreak_blue before daybreak_red (ModelAccessPrograms::daybreak).
func daybreakOf(offered []string) string {
	for _, p := range []string{"daybreak_blue", "daybreak_red"} {
		if slices.Contains(offered, p) {
			return p
		}
	}
	return ""
}

// cyberProgram is the program to ask model under on the account, Daybreak
// on or off, of those its own list offers the model; "" when it offers
// none for that choice, or its list wasn't fetched or lacks the model.
func (a *Account) cyberProgram(model string, on bool) string {
	if a == nil || model == "" {
		return ""
	}
	live, _, ok := catalog.LiveShared(accountModels(a.Agent, a.User))
	if !ok {
		return ""
	}
	for _, m := range live {
		if m.ID != model {
			continue
		}
		if on {
			return daybreakOf(m.Cyber)
		}
		if slices.Contains(m.Cyber, "standard") {
			return "standard"
		}
		return ""
	}
	return ""
}

// withDaybreak is body, a request to a ChatGPT account, asked under the
// Daybreak program the user chose (CodexDaybreak) of those the account's
// list offers its model, in place of the one the client named; as it came
// when the choice is "" or the model offers nothing for it. The rest of
// the body goes byte for byte: a Codex turn is tens of megabytes.
func (a *Account) withDaybreak(body []byte) []byte {
	want := CodexDaybreak()
	if want == "" {
		return body
	}
	program := a.cyberProgram(gjson.GetBytes(body, "model").String(), want == "on")
	if program == "" {
		return body
	}
	ap := gjson.GetBytes(body, "access_programs")
	if ap.Get("cyber").Str == program {
		return body
	}
	// the client's other programs, if it named any, stay
	obj := map[string]json.RawMessage{}
	if ap.IsObject() {
		json.Unmarshal([]byte(ap.Raw), &obj)
	}
	obj["cyber"], _ = json.Marshal(program)
	val, err := json.Marshal(obj)
	if err != nil {
		return body
	}
	if ap.Exists() && ap.Index > 0 {
		out := make([]byte, 0, len(body)+len(val))
		out = append(out, body[:ap.Index]...)
		out = append(out, val...)
		return append(out, body[ap.Index+len(ap.Raw):]...)
	}
	if !ap.Exists() {
		// first among the members, after the object's opening brace
		i := 0
		for i < len(body) && strings.ContainsRune(" \t\r\n", rune(body[i])) {
			i++
		}
		if i < len(body) && body[i] == '{' {
			sep := ","
			if rest := strings.TrimLeft(string(body[i+1:min(len(body), i+64)]), " \t\r\n"); strings.HasPrefix(rest, "}") {
				sep = ""
			}
			out := make([]byte, 0, len(body)+len(val)+20)
			out = append(out, body[:i+1]...)
			out = append(out, `"access_programs":`...)
			out = append(out, val...)
			out = append(out, sep...)
			return append(out, body[i+1:]...)
		}
	}
	return body
}
