package cli

// magpie route: why one request went where it did, from its route id
// (Arobotmaster, #10922: "why was this one slow, retried or downgraded" had
// meant reading logs by hand). The running magpie tells it, from its trace
// or the history it keeps (GET /v1/magpie/route?id=).

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/gateway"
	pr "github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/termsafe"
	fmt "github.com/yetone/magpie/internal/termsafe/termfmt"
)

const routeUsage = `usage: magpie route <route id> [--json] [--accounts]
  why a request went where it did: the model and effort asked for and sent, every
  account, key or provider it could go to in the order they were to be tried, those left
  out or resting and why, each try, and where the time went.
  The id is the route_id of magpie usage --csv, of GET /v1/magpie/usage/requests and of
  usage.jsonl. Requests are found as long as Routing's history keeps them.
  --accounts  name each account and key, and give a vendor's error as it came. Without it
              an account is told by its id, and emails, phone numbers, keys, public IP
              addresses and your name in a path are masked. Your providers', groups' and
              models' names are shown: look it over before you post it.
  --json      the same as one JSON object`

// olderGateway is why the magpie that serves can't answer a command it
// doesn't know yet: magpie was updated and the one running wasn't started
// again.
const olderGateway = "the running gateway is older than this command: restart magpie, or update it if it still says so"

func routeCmd(args []string) error {
	return routeTo(os.Stdout, args, time.Now())
}

func routeTo(out io.Writer, args []string, now time.Time) error {
	asJSON, named, word := false, false, ""
	for _, a := range args {
		switch {
		case a == "--json":
			asJSON = true
		case a == "--accounts":
			named = true
		case strings.HasPrefix(a, "-"):
			return fmt.Errorf("unknown argument %s\n%s", a, routeUsage)
		case word != "":
			return fmt.Errorf("one route id at a time\n%s", routeUsage)
		default:
			word = a
		}
	}
	if word == "" {
		return errors.New(routeUsage)
	}
	id, err := strconv.ParseInt(word, 10, 64)
	if err != nil || id <= 0 {
		return fmt.Errorf("%q is not a route id: it is a number, the route_id of magpie usage --csv", word)
	}
	base := gateway.ClientURL()
	u := base + "/v1/magpie/route?id=" + strconv.FormatInt(id, 10)
	if !named {
		u += "&redact=1"
	}
	res, err := gateway.SelfClient(30 * time.Second).Get(u)
	if err != nil {
		return fmt.Errorf("no magpie answers on %s: open magpie, or run magpie serve", base)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		return err
	}
	if !gateway.RouteAnswered(res, id) {
		// a page of something else on the port is no answer, and what an
		// older magpie says masks nothing: neither is printed
		switch {
		case !gateway.ServedAt(base).Running:
			return fmt.Errorf("can't tell: what answers on %s doesn't answer as magpie does. Open magpie, or run magpie serve", base)
		case res.StatusCode == http.StatusOK || res.StatusCode == http.StatusNotFound:
			return errors.New(base + ": " + olderGateway)
		}
	}
	if res.StatusCode != http.StatusOK {
		return errors.New(termsafe.Text(pr.APIError(body, res.Status)))
	}
	var got struct {
		Route json.RawMessage `json:"route"`
	}
	var r gateway.SessionRoute
	if err := json.Unmarshal(body, &got); err != nil || json.Unmarshal(got.Route, &r) != nil || r.ID != id {
		return fmt.Errorf("the magpie on %s gave no route in its answer", base)
	}
	if asJSON {
		b, err := json.MarshalIndent(got.Route, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(out, string(b))
		return nil
	}
	fmt.Fprint(out, routeText(r, now))
	return nil
}

// routeText is r as magpie route prints it. What a vendor or an agent wrote
// goes through termsafe: none of it reaches the terminal as a control.
func routeText(r gateway.SessionRoute, now time.Time) string {
	var b strings.Builder
	clean := func(s string) string { return strings.Join(strings.Fields(termsafe.Text(s)), " ") }
	row := func(name, v string) {
		if v != "" {
			fmt.Fprintf(&b, "  %-9s %s\n", name, v)
		}
	}
	dots := func(parts ...string) string {
		var kept []string
		for _, p := range parts {
			if p != "" {
				kept = append(kept, p)
			}
		}
		return strings.Join(kept, " · ")
	}
	effort := func(e string) string {
		if e == "" {
			return ""
		}
		return "effort " + clean(e)
	}
	secs := func(ms int64) string {
		if ms < 1000 {
			return strconv.FormatInt(ms, 10) + "ms"
		}
		return strconv.FormatFloat(float64(ms)/1000, 'f', 1, 64) + "s"
	}
	status := func(done bool, code int) string {
		switch {
		case !done:
			return "under way"
		case code == 0:
			return "no answer"
		}
		return strconv.Itoa(code)
	}
	fmt.Fprintf(&b, "%s\n", dots("route "+strconv.FormatInt(r.ID, 10), r.Time.Local().Format(time.DateTime), status(r.Done, r.Status), clean(r.Kind)))
	row("asked", dots(clean(r.Asked), effort(r.AskedEffort), clean(r.AskedTier)))
	sent := dots(clean(r.Model), effort(r.Effort), clean(r.Tier))
	if n := len(r.Tries); n > 0 && r.Tries[n-1].Wire != "" {
		sent += " · as " + clean(r.Tries[n-1].Wire)
	}
	row("sent", sent)
	row("served", dots(clean(r.Served), clean(r.TierServed)))
	if r.Group != "" {
		row("group", dots(clean(r.GroupName), clean(r.Routing)))
	} else {
		row("order by", clean(r.Routing))
	}
	if a := r.Affinity; a != nil {
		kept := "not kept on who answered last"
		if a.Kept {
			kept = "kept on who answered last"
		}
		row("affinity", dots(kept, clean(a.Why)))
	}
	var spent []string
	for _, p := range []struct {
		ms   int64
		word string
	}{{r.Queued, "waiting for a slot"}, {r.Retried, "in tries that failed"}, {r.Own, "magpie's own"}, {r.Masking, "of it masking"}, {r.Sent, "until it was sent"}, {r.TTFT, "to the first token"}, {r.Millis, "in all"}} {
		if p.ms > 0 {
			spent = append(spent, secs(p.ms)+" "+p.word)
		}
	}
	row("time", strings.Join(spent, " · "))
	if r.Error != "" {
		row("error", clean(r.Error))
	}

	rest := func(x *gateway.RouteRest) string {
		if x == nil || x.Until.IsZero() {
			return ""
		}
		s := "resting until " + whenWords(x.Until, now) + ", " + gateway.FailWords(clean(x.Why))
		if x.Model != "" {
			s += " (" + clean(x.Model) + " alone)"
		}
		return s
	}
	who := func(model, name, who, pin string) string {
		if who == "" {
			who = pin
		}
		return dots(clean(model), clean(name), clean(who))
	}
	if len(r.Tries) > 0 {
		b.WriteString("\ntries\n")
	}
	for i, t := range r.Tries {
		why := ""
		if t.Fail != "" {
			why = gateway.FailWords(clean(t.Fail))
		}
		first := ""
		if t.TTFT > 0 {
			first = "first token " + secs(t.TTFT)
		}
		took := ""
		if t.Millis > 0 {
			took = secs(t.Millis)
		}
		fmt.Fprintf(&b, "  %d  %s\n     %s\n", i+1, dots(who(t.Model, t.Name, t.Who, t.Account), effort(t.Effort)), dots(status(t.Done, t.Status), why, took, first, rest(t.Rest)))
		if t.Error != "" {
			fmt.Fprintf(&b, "     %s\n", clean(t.Error))
		}
	}
	seats := func(title string, l []gateway.RouteSeat, numbered bool) {
		if len(l) == 0 {
			return
		}
		b.WriteString("\n" + title + "\n")
		for i, s := range l {
			n := " "
			if numbered {
				n = strconv.Itoa(i + 1)
			}
			used, fallback, why := "", "", ""
			if s.Used != nil {
				used = strconv.FormatFloat(*s.Used, 'f', 0, 64) + "% used"
			}
			if s.Fallback {
				fallback = "fallback"
			}
			if s.Why != "" {
				why = gateway.LeftWords(clean(s.Why))
			}
			fmt.Fprintf(&b, "  %-2s %s\n", n, dots(who(s.Model, s.Name, s.Who, s.Account), used, fallback, why, rest(s.Rest)))
		}
	}
	seats("order", r.Order, true)
	seats("left out", r.Left, false)
	return b.String()
}

// whenWords is t on this computer's clock, with its day unless that is
// today.
func whenWords(t, now time.Time) string {
	t = t.Local()
	if t.Format(time.DateOnly) == now.Local().Format(time.DateOnly) {
		return t.Format(time.TimeOnly)
	}
	return t.Format(time.DateTime)
}
