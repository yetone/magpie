package gateway

// What GET /v1/magpie/route tells of a route beside its tries, for someone
// asking why a request went where it did (#10922): every account, key or
// provider it was weighed on, in the order they were to be tried, those left
// out and why, who was resting, whether the conversation was kept where it
// was, and where the time went. All of it is in the trace already and was
// shown on the Routing page alone.

import (
	"encoding/json"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"time"

	"github.com/yetone/magpie/internal/redact"
)

// RouteSeat is one account, key or provider a request could have gone to,
// as routing weighed it before the first try.
type RouteSeat struct {
	Model string `json:"model"` // provider/model
	// Name, Who and Kind are a try's (RouteTry); Account its pin,
	// "<provider>/<id>", as GET /v1/magpie/accounts lists it: the same
	// from one request to the next and no one's name or email
	Name    string `json:"name,omitempty"`
	Who     string `json:"who,omitempty"`
	Kind    string `json:"kind,omitempty"`
	Account string `json:"account,omitempty"`
	// Used is the share of its allowance used, when the vendor said
	Used *float64 `json:"used,omitempty"`
	// Fallback: of its provider's fallbacks, for when the model asked
	// for can't be had
	Fallback bool       `json:"fallback,omitempty"`
	Rest     *RouteRest `json:"rest,omitempty"` // resting when the request came
	// Why it was left out (leftWhy); "" for one in the order
	Why string `json:"why,omitempty"`
}

// RouteRest is an account or key sitting out after a failure: Why and By
// are Rest's codes, Model the one model resting when it answers its others.
type RouteRest struct {
	Why      string    `json:"why"`
	By       string    `json:"by,omitempty"`
	Status   int       `json:"status,omitempty"`
	Until    time.Time `json:"until"`
	Failures int       `json:"failures,omitempty"`
	Model    string    `json:"model,omitempty"`
	Error    string    `json:"error,omitempty"`
}

// RouteKept is whether the conversation was kept on who answered it last,
// and why or why not: Affinity's own codes.
type RouteKept struct {
	Mode string `json:"mode,omitempty"`
	Kept bool   `json:"kept"`
	Why  string `json:"why"`
}

func routeRest(r *Rest) *RouteRest {
	if r == nil {
		return nil
	}
	return &RouteRest{Why: r.Why, By: r.By, Status: r.Status, Until: r.Until, Failures: r.Failures, Model: r.Model, Error: r.Error}
}

func routeSeat(w Weighed) RouteSeat {
	s := RouteSeat{Model: w.Provider + "/" + w.Model, Name: w.Name, Who: w.Who, Kind: w.Kind, Account: seatPin(w), Fallback: w.Fallback, Rest: routeRest(w.Rest)}
	if w.Known {
		used := w.Used
		s.Used = &used
	}
	return s
}

// seatPin is w's account or key as the user can pin it, "" when it has
// none (a provider with nothing to sign in with).
func seatPin(w Weighed) string {
	if w.Provider == "" || w.AccountID == "" {
		return ""
	}
	return w.Provider + "/" + w.AccountID
}

// leftWhy is why w was left out, as a code. More than one mark can stand on
// a row, set on the way through routing: the most telling one is first.
func leftWhy(w Weighed) string {
	switch {
	case w.NoCredits:
		return "no_credits" // used up, and set not to spend credits, extra usage or a wallet
	case w.Unread != "":
		return "usage_unread" // its provider is careful, and its usage can't be told
	case w.SpendUnread != "":
		return "spend_unread" // it has a budget or a spend cap, and what it spent can't be read
	case w.Budget:
		return "budget" // the provider's budget is spent
	case w.SpendCap > 0:
		return "spend_cap" // the key's
	case w.CapPace:
		return "usage_pace" // the user keeps a window of it to its pace, and it is ahead
	case w.Capped > 0:
		return "usage_cap" // the user's, on the account
	case w.Barred:
		return "model_off" // the user set it not to serve the model
	case w.Held:
		return "not_allowed" // not for the gateway key, the agent or the group that asked
	case w.StandIn:
		return "no_stand_in" // its provider never takes another model's request
	case w.Window > 0:
		return "context_window" // the request is longer than the model's
	case w.Unlisted:
		return "not_listed" // it doesn't list the model, or refused it lately
	}
	return "other"
}

// routeSeats is r's order and those it left out.
func routeSeats(r Route) (order, left []RouteSeat) {
	for _, w := range r.Order {
		order = append(order, routeSeat(w))
	}
	for _, w := range r.Left {
		s := routeSeat(w)
		s.Why = leftWhy(w)
		left = append(left, s)
	}
	return order, left
}

// forReport is s as others may read it, for pasting somewhere else: every
// kind of secret and personal data the masking knows is a placeholder,
// whatever the user's settings are. The user's name in a path (a log that
// can't be read is told by its own) and an address, which the masking
// leaves in a request unless asked, are among them.
func forReport(s string) string {
	if s == "" {
		return s
	}
	every := map[string]bool{}
	for _, c := range redact.Categories {
		every[c.ID] = true
	}
	return redact.Preview(s, redact.Options{Secrets: true, Personal: true, Kinds: every})
}

// ForReport is v with every text in it so (forReport), in a copy: what v
// points to, a rule in the live trace, stays as it is. Every one, as a name
// or an id may be the user's own words or a plugin's too: a provider named
// by its account's email, a model id with a key in it.
func ForReport[T any](v T) T {
	maskTexts(reflect.ValueOf(&v).Elem())
	return v
}

func maskTexts(v reflect.Value) {
	switch v.Kind() {
	case reflect.String:
		v.SetString(forReport(v.String()))
	case reflect.Pointer:
		if v.IsNil() {
			return
		}
		c := reflect.New(v.Type().Elem())
		c.Elem().Set(v.Elem())
		v.Set(c)
		maskTexts(c.Elem())
	case reflect.Slice:
		if v.IsNil() {
			return
		}
		c := reflect.MakeSlice(v.Type(), v.Len(), v.Len())
		reflect.Copy(c, v)
		v.Set(c)
		for i := range c.Len() {
			maskTexts(c.Index(i))
		}
	case reflect.Struct:
		for i := range v.NumField() {
			if f := v.Field(i); f.CanSet() { // none of a time.Time's
				maskTexts(f)
			}
		}
	}
}

// redacted is r without what names a person or could let one in: who each
// account or key is (its pin stays, which tells two apart), and what of it
// any text may hold (ForReport).
func (r SessionRoute) redacted() SessionRoute {
	r = ForReport(r)
	for i := range r.Tries {
		r.Tries[i].Who = ""
	}
	for _, l := range [][]RouteSeat{r.Order, r.Left} {
		for i := range l {
			l[i].Who = ""
		}
	}
	return r
}

// askedRedacted: the caller wants names and secrets out (?redact=1).
func askedRedacted(r *http.Request) bool {
	on, _ := strconv.ParseBool(r.URL.Query().Get("redact"))
	return on
}

// routeDays are the days, of those kept, a route's id says to look in when
// the caller doesn't know when it was. Ids go up from one request to the
// next and on from one run to the next (trace.begin), so the last day whose
// first route is not past id has it, or, written as it ended, one beside it.
func routeDays(id int64) []string {
	files := historyFiles(HistoryDir())
	at := -1
	for i := len(files) - 1; i >= 0 && at < 0; i-- {
		if first, ok := firstRoute(files[i].path); ok && first <= id {
			at = i
		}
	}
	if at < 0 {
		return nil
	}
	var days []string
	add := func(d string) {
		if !slices.Contains(days, d) {
			days = append(days, d)
		}
	}
	add(files[at].day)
	for i := at + 1; i < len(files); i++ {
		if files[i].day != files[at].day {
			add(files[i].day)
			break
		}
	}
	for i := at - 1; i >= 0; i-- {
		if files[i].day != files[at].day {
			add(files[i].day)
			break
		}
	}
	return days
}

// firstRoute is the id of the first route a day's file has.
func firstRoute(path string) (id int64, ok bool) {
	readDay(path, func(line []byte) bool {
		var r struct {
			ID int64 `json:"id"`
		}
		if json.Unmarshal(line, &r) != nil || r.ID == 0 {
			return true
		}
		id, ok = r.ID, true
		return false
	})
	return id, ok
}
