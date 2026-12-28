package usageapi

import (
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/usage"
)

// What the gateway's usage reads take in their query (#10921, jinpwng on
// X): a parameter they don't take, or a value of one they can't read, is
// answered 400 with the parameter's name, never read as the default. Before,
// ?period=1d and ?last=24h were both answered as 30 days (271,080 calls
// where a day's were asked for), and a dashboard summed them as a day's.
// The window's own /api/usage reads stay lenient: the GUI writes them.

// ParamError is a query parameter a usage read can't take: Param is its
// name, as the request wrote it.
type ParamError struct {
	Param   string
	Message string
}

func (e *ParamError) Error() string { return e.Message }

// periodHelp says the periods a read takes.
const periodHelp = "today, 7d, 30d, all, days picked as YYYY-MM-DD..YYYY-MM-DD (either end may name its minute, YYYY-MM-DDTHH:MM), or a rolling window ending now as last:<duration> (last:24h, last:90m)"

// Accepted query parameters of each gateway usage read.
var (
	// requestsParams are GET /v1/magpie/usage/requests': the page, the
	// feed and its stream, and the Requests log's filters
	requestsParams = []string{"period", "day", "offset", "limit", "cursor", "stream", "route", "model", "agent", "provider", "purpose", "account", "callerKey", "failed", "retried", "q", "via", "computer"}
	// summaryParams are GET /v1/magpie/usage's: the period, and the
	// filters a summary can be narrowed by, together (#10921)
	summaryParams = []string{"period", "agent", "callerKey", "model", "provider", "account", "purpose", "computer"}
)

// A usage read's query is at most queryMost long, and names at most
// picksMost agents, models or providers: every pick is compared with those
// before it and with every call of the period. A query of 100,000 of them,
// 789 KB, which a request's headers have room for, took 39 seconds of a
// processor to read alone.
const (
	queryMost = 32 << 10
	picksMost = 200
)

// checkPicks refuses more picks of one kind than picksMost.
func checkPicks(q url.Values) *ParamError {
	for _, name := range []string{"agent", "model", "provider"} {
		n := 0
		for _, v := range q[name] {
			n += 1 + strings.Count(v, usage.PickSep)
		}
		if n > picksMost {
			return &ParamError{Param: name, Message: fmt.Sprintf("%s names %d values: at most %d are read at once", name, n, picksMost)}
		}
	}
	return nil
}

// picksParam is a filter's picks: a name given more than once
// (agent=a&agent=b) keeps any of them, as one value PickSep apart does.
func picksParam(q url.Values, name string) string {
	var picks []string
	for _, v := range q[name] {
		for _, one := range strings.Split(v, usage.PickSep) {
			if one = strings.TrimSpace(one); one != "" && !slices.Contains(picks, one) {
				picks = append(picks, one)
			}
		}
	}
	return strings.Join(picks, usage.PickSep)
}

// AgentPicks is each of a filter's agents, PickSep apart, by the id the
// usage rows carry: an agent named as its app shows it (Infinitary, as
// its User-Agent says) is the row's infinitary, which a filter compares
// exactly.
func AgentPicks(s string) string {
	if s == "" {
		return ""
	}
	as := strings.Split(s, usage.PickSep)
	for i, a := range as {
		as[i] = usage.ReportedAs(a)
	}
	return strings.Join(slices.Compact(as), usage.PickSep)
}

// summaryFilter is the filter a summary's query names.
func summaryFilter(q url.Values) usage.Filter {
	return usage.Filter{Agent: AgentPicks(picksParam(q, "agent")), Model: canonicalPicks(picksParam(q, "model")), Provider: picksParam(q, "provider"),
		CallerKey: q.Get("callerKey"), Account: q.Get("account"), Purpose: q.Get("purpose"), Computer: q.Get("computer")}
}

// windowHints point a window written another way at the period that says
// it: the CLI's flags, and names other APIs give a window.
var windowHints = map[string]string{
	"last":   "use period=last:<duration> (period=last:24h)",
	"days":   "use period=last:<duration> (period=last:72h for 3 days), or a preset: today, 7d, 30d, all",
	"hours":  "use period=last:<duration> (period=last:6h)",
	"window": "use period=",
	"range":  "use period=YYYY-MM-DD..YYYY-MM-DD",
	"since":  "use period=YYYY-MM-DD..YYYY-MM-DD, or period=last:<duration>",
	"until":  "use period=YYYY-MM-DD..YYYY-MM-DD",
	"from":   "use period=YYYY-MM-DD..YYYY-MM-DD",
	"to":     "use period=YYYY-MM-DD..YYYY-MM-DD",
	"start":  "use period=YYYY-MM-DD..YYYY-MM-DD",
	"end":    "use period=YYYY-MM-DD..YYYY-MM-DD",
	"tz":     "the days are read in this magpie's own time zone",
	"key":    "use callerKey=<gateway key id>, or callerKey=none",
	"agents": "use agent=",
	"models": "use model=",
	"keys":   "use callerKey=",
}

// checkNames refuses a parameter not in allowed, naming the first one in
// the query's own order, and a query too long to go through (queryMost).
func checkNames(raw string, q url.Values, allowed []string) *ParamError {
	if len(raw) > queryMost {
		return &ParamError{Message: fmt.Sprintf("the query is %d bytes long: at most %d are read", len(raw), queryMost)}
	}
	for _, name := range queryOrder(raw, q) {
		if slices.Contains(allowed, name) {
			continue
		}
		msg := fmt.Sprintf("unknown query parameter %q: this endpoint takes %s", name, strings.Join(allowed, ", "))
		if h := windowHints[name]; h != "" {
			msg = fmt.Sprintf("unknown query parameter %q: %s", name, h)
		}
		// last=24h and days=3 are a window ending now: say it as one
		v := q.Get(name)
		if name == "days" && v != "" && !strings.HasSuffix(v, "d") {
			v += "d"
		}
		if d, ok := looseWindow(v); ok && (name == "last" || name == "days" || name == "hours" && strings.HasSuffix(v, "h")) {
			msg = fmt.Sprintf("unknown query parameter %q: a rolling window ending now is written period=last:%s", name, d)
		}
		return &ParamError{Param: name, Message: msg}
	}
	return checkPicks(q)
}

// queryOrder is q's names in the order raw wrote them, so the first
// unknown one is named the same on every read.
func queryOrder(raw string, q url.Values) []string {
	var names []string
	for _, part := range strings.Split(raw, "&") {
		k, _, _ := strings.Cut(part, "=")
		if k, err := url.QueryUnescape(k); err == nil && k != "" && !slices.Contains(names, k) {
			names = append(names, k)
		}
	}
	for k := range q { // one raw couldn't spell back
		if !slices.Contains(names, k) {
			names = append(names, k)
		}
	}
	return names
}

// PeriodParam is the period ?period= names: 30 days when it names none,
// and an error naming period for a value that is no period.
func PeriodParam(q url.Values) (usage.Period, *ParamError) {
	s := q.Get("period")
	if s == "" {
		return usage.Month, nil
	}
	if p := usage.Period(s); p.Known() {
		return p, nil
	}
	msg := fmt.Sprintf("period %q is not a period magpie reads: it takes %s", s, periodHelp)
	if d, ok := looseWindow(s); ok {
		msg = fmt.Sprintf("period %q is not a period magpie reads: a rolling window is written period=last:%s; it also takes today, 7d, 30d, all and YYYY-MM-DD..YYYY-MM-DD", s, d)
	}
	return "", &ParamError{Param: "period", Message: msg}
}

// looseWindow reads a window written without last: ("24h", "1d", "90m")
// as the duration last: takes, for the error to say how to write it.
func looseWindow(s string) (string, bool) {
	s = strings.TrimSpace(strings.ToLower(s))
	if n, ok := strings.CutSuffix(s, "d"); ok {
		if f, err := strconv.ParseFloat(n, 64); err == nil && f > 0 && f <= 100*365 {
			return shortDuration(time.Duration(f * 24 * float64(time.Hour))), true
		}
		return "", false
	}
	if d, err := time.ParseDuration(s); err == nil && d > 0 {
		return shortDuration(d), true
	}
	return "", false
}

// shortDuration is d as a person writes it: 24h, 1h30m, not 24h0m0s.
func shortDuration(d time.Duration) string {
	s := d.String()
	if strings.HasSuffix(s, "m0s") {
		s = strings.TrimSuffix(s, "0s")
	}
	if strings.HasSuffix(s, "h0m") {
		s = strings.TrimSuffix(s, "0m")
	}
	return s
}

// flagParam reads a yes/no filter: 1 or true, 0 or false; "" is no.
func flagParam(q url.Values, name string) (bool, *ParamError) {
	switch v := q.Get(name); v {
	case "", "0", "false":
		return false, nil
	case "1", "true":
		return true, nil
	default:
		return false, &ParamError{Param: name, Message: fmt.Sprintf("%s %q is not 1, true, 0 or false", name, v)}
	}
}

// countParam reads a whole number at least 0; "" is 0.
func countParam(q url.Values, name string) (int, *ParamError) {
	v := q.Get(name)
	if v == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return 0, &ParamError{Param: name, Message: fmt.Sprintf("%s %q is not a whole number of 0 or more", name, v)}
	}
	return n, nil
}

// SummaryQuery reads GET /v1/magpie/usage's query: the period it asks for
// and the calls it keeps, or the parameter it can't take.
func SummaryQuery(u *url.URL) (usage.Period, usage.Filter, *ParamError) {
	q := u.Query()
	if err := checkNames(u.RawQuery, q, summaryParams); err != nil {
		return "", usage.Filter{}, err
	}
	p, err := PeriodParam(q)
	if err != nil {
		return "", usage.Filter{}, err
	}
	return p, summaryFilter(q), nil
}

// RequestsQuery is what GET /v1/magpie/usage/requests asks for: the
// period, the Requests log's filter, and a page's offset and limit.
type RequestsQuery struct {
	Period        usage.Period
	Filter        usage.Filter
	Offset, Limit int
}

// ReadRequestsQuery reads GET /v1/magpie/usage/requests' query, or names
// the parameter it can't take.
func ReadRequestsQuery(u *url.URL) (RequestsQuery, *ParamError) {
	q := u.Query()
	var out RequestsQuery
	if err := checkNames(u.RawQuery, q, requestsParams); err != nil {
		return out, err
	}
	var err *ParamError
	if out.Period, err = PeriodParam(q); err != nil {
		return out, err
	}
	if out.Offset, err = countParam(q, "offset"); err != nil {
		return out, err
	}
	if out.Limit, err = countParam(q, "limit"); err != nil {
		return out, err
	}
	if d := q.Get("day"); d != "" {
		if _, e := time.Parse(time.DateOnly, d); e != nil {
			return out, &ParamError{Param: "day", Message: fmt.Sprintf("day %q is not a date written YYYY-MM-DD", d)}
		}
	}
	if r := q.Get("route"); r != "" {
		if n, e := strconv.ParseInt(r, 10, 64); e != nil || n <= 0 {
			return out, &ParamError{Param: "route", Message: fmt.Sprintf("route %q is not a route id", r)}
		}
	}
	if v := q.Get("via"); v != "" && viaOf(v) == "" {
		return out, &ParamError{Param: "via", Message: fmt.Sprintf("via %q is not %s, %s or %s", v, usage.SourceGateway, usage.SourceSession, usage.SourceReported)}
	}
	for _, name := range []string{"failed", "retried", "stream"} {
		if _, err := flagParam(q, name); err != nil {
			return out, err
		}
	}
	out.Filter = FilterOf(q)
	// agent=a&agent=b keeps either, with a key or a model beside them
	f := summaryFilter(q)
	out.Filter.Agent, out.Filter.Model, out.Filter.Provider = f.Agent, f.Model, f.Provider
	return out, nil
}
