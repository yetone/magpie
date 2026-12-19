package gui

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/gwmw"
	"github.com/yetone/magpie/internal/masking"
	"github.com/yetone/magpie/internal/maskrec"
	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/internal/settings"
)

// previewMax is how much text the preview masks.
const previewMax = 64 << 10

// valuesMax is how many placeholders one /api/masking/values asks for.
const valuesMax = 2000

// maskedRecord is a record as the page shows it: each value says whether
// the masker still knows what it stood for, so the page offers to show it
// only where it can.
type maskedRecord struct {
	maskrec.Record
	// Key is a string, as gateway.Masked's: a JS number rounds it
	Key    int64         `json:"key,string"`
	Values []maskedValue `json:"values,omitempty"`
	// Held: memory has the record (maskrec.Held), so what its answer put
	// back is known, nothing put back included, whatever text is kept
	Held bool `json:"held,omitempty"`
	// Hidden: Show request content is off (hidesMaskedText), which is
	// why no text or value of it is shown, not a restart
	Hidden bool `json:"hidden,omitempty"`
	// Restarted: made before this magpie started (maskrec.Before), at
	// Started, so its text and values went with the magpie before. A
	// record made since whose text or values memory lacks had them let go
	// for newer requests, magpie still running (sppp on Discord: the page
	// said it had restarted when it hadn't)
	Restarted bool      `json:"restarted,omitempty"`
	Started   time.Time `json:"started,omitzero"`
	// Hits are the placeholders whose values the search found, for the
	// row to say which of its values it was listed for
	Hits []string `json:"hits,omitempty"`
}

type maskedValue struct {
	maskrec.Value
	Known bool `json:"known,omitempty"`
}

// teller is the served masker, where it can say what a placeholder stood
// for. With Show request content off (gateway.HidesRequestText) there is
// none: what a request's value was is what the request said, and in
// gateway mode it is another person's (TuChuan9527 on X). The value
// routes, the search by value and Never mask then do as after a restart.
func teller() (gwmw.Teller, bool) {
	if gateway.HidesRequestText() {
		return nil, false
	}
	m, ok := gwmw.Served()
	if !ok {
		return nil, false
	}
	t, ok := m.(gwmw.Teller)
	return t, ok
}

// shownRecord is r as the page shows it; hide (Show request content
// off) leaves out the text around its values.
func shownRecord(r maskrec.Record, t gwmw.Teller, hide bool) maskedRecord {
	if hide {
		r.Snips = nil
	}
	out := maskedRecord{Record: r, Key: r.Key, Held: maskrec.Held(r.Key), Hidden: hide}
	if !out.Held && maskrec.Before(r) {
		out.Restarted, out.Started = true, maskrec.Started()
	}
	for _, v := range r.Values {
		mv := maskedValue{Value: v}
		if t != nil {
			_, mv.Known = t.Value(v.Placeholder)
		}
		out.Values = append(out.Values, mv)
	}
	return out
}

// hidesMaskedText says whether Show request content is off
// (gateway.HidesRequestText), letting go of the records' text kept
// before it went off.
func hidesMaskedText() bool {
	if !gateway.HidesRequestText() {
		return false
	}
	maskrec.ForgetText()
	return true
}

// searchMax is the longest search the records take, in characters.
const searchMax = 200

// maskSearcher is a search of the records for a word: what each value
// it looks at stood for comes from the masker's memory, in this process,
// and goes nowhere else.
type maskSearcher struct {
	q, p    string // q lower-cased, and as typed for a placeholder
	t       gwmw.Teller
	hit     map[string]bool
	unknown bool
}

// maskSearch is the search for q, trimmed and cut to searchMax
// characters; nil when there is nothing to search for.
func maskSearch(q string, t gwmw.Teller) *maskSearcher {
	q = strings.TrimSpace(q)
	if r := []rune(q); len(r) > searchMax {
		q = string(r[:searchMax])
	}
	if q == "" {
		return nil
	}
	return &maskSearcher{q: strings.ToLower(q), p: q, t: t, hit: map[string]bool{}}
}

// takes says whether v's value has the search in it, whatever its case,
// or its placeholder is the search; a value the masker doesn't know is
// counted as unknown.
func (s *maskSearcher) takes(v maskrec.Value) bool { return s.takesPlaceholder(v.Placeholder) }

func (s *maskSearcher) takesSeen(v maskrec.Seen) bool { return s.takesPlaceholder(v.Placeholder) }

func (s *maskSearcher) takesPlaceholder(p string) bool {
	if hit, seen := s.hit[p]; seen {
		return hit
	}
	hit := p == s.p
	if !hit {
		val, ok := "", false
		if s.t != nil {
			val, ok = s.t.Value(p)
		}
		if !ok {
			s.unknown = true
			return false
		}
		hit = strings.Contains(strings.ToLower(val), s.q)
	}
	s.hit[p] = hit
	return hit
}

// markAllowed marks each seen value whose text in memory is on Never mask
// now (settings.RedactAllow), so By value can show which values are already
// let go without disclosing the values themselves.
func markAllowed(vs []maskrec.Seen, t gwmw.Teller, allow []string) {
	if t == nil || len(allow) == 0 {
		return
	}
	o := redact.Options{Allow: allow}
	for i := range vs {
		if raw, ok := t.Value(vs[i].Placeholder); ok && o.Allows(vs[i].Kind, vs[i].By, raw) {
			vs[i].Allowed = true
		}
	}
}

func splitKinds(raw string) map[string]bool {
	if raw == "" {
		return nil
	}
	out := map[string]bool{}
	for k := range strings.SplitSeq(raw, ",") {
		if k != "" {
			out[k] = true
		}
	}
	return out
}

// maskingRoutes are Settings → Privacy & Security's record of what masking swapped:
//   - GET /api/masking/summary?days= is maskrec.Sum;
//   - GET /api/masking/seen?days=&kind=&by=&q=&hide= distinct values ranked
//     most-masked first over days, filtered across every value before the top
//     cap, with each value's Never-mask state marked from memory;
//   - GET /api/masking/records?before=&limit=&kind=&by=&agent=&provider=&blocked=&q=
//     a page of records, newest first (kind may list several, split by
//     commas; blocked=1 keeps the requests held back; q keeps those with a
//     value that has q in it, whatever its case, or whose placeholder is
//     q, as maskSearch reads them: r3inbowari on X asked to find whether
//     a word was masked);
//   - GET /api/masking/record?key= one record;
//   - GET /api/masking/value?p= what a placeholder stood for, while this
//     magpie's masker remembers it (404 after a restart: it is never on
//     disk);
//   - GET /api/masking/sent?key= the body a record's request went to its
//     vendor with, masked, while this magpie keeps it (the latest
//     maskrec keeps; 404 after a restart);
//   - POST /api/masking/values {ps} what each placeholder stood for, of
//     those the masker still remembers, for the page to show the request
//     as the agent sent it;
//   - POST /api/masking/clear deletes every record kept (maskrec.Clear),
//     at once rather than after 30 days (maxyou2090 on Discord);
//   - POST /api/masking/preview {text} the text as a vendor would get it
//     under the settings now, and what was found, each told by its kind
//     and hint, never its value; nothing of it is remembered (#1977);
//   - POST /api/masking/allow {p} adds what a placeholder stood for to
//     Never mask (settings' RedactAllow, which redact-allow sets whole),
//     so a value masked by mistake goes as written from the next request
//     on (yew_fence on Discord). The masker is asked for the value, so
//     only one it masked is added; 404 once it no longer knows it.
//
// With Show request content off (gateway.HidesRequestText) none of them
// tells what a request said: no value, no snip and no request as sent
// (teller, hidesMaskedText), as after a restart.
func maskingRoutes(mux *http.ServeMux) {
	// Settings › Privacy & Security's Import of every masking setting (masking.Set),
	// as another magpie's Copy wrote it: in place of this one's, the rest
	// of the settings kept, all of it or none (eachg0 on X)
	mux.HandleFunc("POST /api/masking/import", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			Text string `json:"text"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 8<<20)).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		if err := masking.Import([]byte(in.Text)); err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, settingsState())
	})
	// Settings › Privacy & Security's Export › Save as a file (JenrySun on X): Masked
	// words or Never mask as saved, a word a line, as Import… takes them
	// back, written to Downloads beside any earlier one
	mux.HandleFunc("POST /api/masking/words/export", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			List string `json:"list"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<10)).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		path, n, err := saveMaskWords(in.List, downloads())
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, map[string]any{"path": tilde(path), "n": n})
	})
	mux.HandleFunc("POST /api/masking/allow", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			P string `json:"p"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		t, ok := teller()
		if !ok {
			http.NotFound(rw, r)
			return
		}
		v, ok := t.Value(in.P)
		if !ok {
			http.NotFound(rw, r)
			return
		}
		// a settings file that can't be read is unknown, not empty: the
		// list it holds is never written over with this one value
		s, err := settings.LoadChecked()
		if err != nil {
			fail(rw, err)
			return
		}
		// Save trims the list and keeps each value once, whatever its case
		s.RedactAllow = append(s.RedactAllow, v)
		if err := settings.Save(s); err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, settingsState())
	})
	mux.HandleFunc("POST /api/masking/preview", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			Text string `json:"text"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 4*previewMax)).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		if len(in.Text) > previewMax {
			in.Text = strings.ToValidUTF8(in.Text[:previewMax], "")
		}
		var hits []gwmw.Hit
		var off bool
		text, err := gwmw.Safely(func() string {
			masked, found, disabled := masking.Preview(in.Text)
			hits, off = found, disabled
			return masked
		})
		if err != nil {
			fail(rw, err)
			return
		}
		type hit struct {
			Kind        string `json:"kind"`
			By          string `json:"by"`
			Action      string `json:"action,omitempty"`
			Placeholder string `json:"placeholder"`
			Head        string `json:"head,omitempty"`
			Len         int    `json:"len"`
		}
		out := []hit{}
		for _, h := range hits {
			out = append(out, hit{h.Kind, h.By, h.Action, h.Placeholder, h.Head, h.Len})
		}
		writeJSON(rw, map[string]any{"text": text, "hits": out, "off": off})
	})
	mux.HandleFunc("POST /api/masking/clear", func(rw http.ResponseWriter, r *http.Request) {
		if err := maskrec.Clear(); err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, map[string]bool{"cleared": true})
	})
	mux.HandleFunc("GET /api/masking/summary", func(rw http.ResponseWriter, r *http.Request) {
		days, _ := strconv.Atoi(r.URL.Query().Get("days"))
		sum := maskrec.Sum(min(max(days, 1), 30))
		if t, ok := teller(); ok {
			markAllowed(sum.Values, t, settings.Shared().RedactAllow)
		}
		writeJSON(rw, sum)
	})
	mux.HandleFunc("GET /api/masking/seen", func(rw http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		days, _ := strconv.Atoi(q.Get("days"))
		days = min(max(days, 1), 30)
		kinds := splitKinds(q.Get("kind"))
		by := q.Get("by")
		hideAllowed := q.Get("hide") == "allowed"
		t, _ := teller()
		s := maskSearch(q.Get("q"), t)
		var allowOpt redact.Options
		var hasAllow bool
		if t != nil {
			if allow := settings.Shared().RedactAllow; len(allow) > 0 {
				allowOpt = redact.Options{Allow: allow}
				hasAllow = true
			}
		}
		vs := maskrec.SeenValues(days, func(v maskrec.Seen) bool {
			if len(kinds) > 0 && !kinds[v.Kind] {
				return false
			}
			if by != "" && v.By != by {
				return false
			}
			if hideAllowed && hasAllow {
				if raw, ok := t.Value(v.Placeholder); ok && allowOpt.Allows(v.Kind, v.By, raw) {
					return false
				}
			}
			if s != nil && !s.takesSeen(v) {
				return false
			}
			return true
		})
		if hasAllow && !hideAllowed {
			for i := range vs {
				if raw, ok := t.Value(vs[i].Placeholder); ok && allowOpt.Allows(vs[i].Kind, vs[i].By, raw) {
					vs[i].Allowed = true
				}
			}
		}
		res := map[string]any{"values": vs}
		if s != nil {
			res["unknown"] = s.unknown
		}
		writeJSON(rw, res)
	})
	mux.HandleFunc("GET /api/masking/records", func(rw http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		before, _ := strconv.ParseInt(q.Get("before"), 10, 64)
		limit, _ := strconv.Atoi(q.Get("limit"))
		f := maskrec.Filter{Kind: q.Get("kind"), By: q.Get("by"), Agent: q.Get("agent"), Provider: q.Get("provider"), Blocked: q.Get("blocked") == "1"}
		t, _ := teller()
		s := maskSearch(q.Get("q"), t)
		if s != nil {
			f.Value = s.takes
		}
		hide := hidesMaskedText()
		rs, more := maskrec.List(before, min(max(limit, 1), 200), f)
		out := []maskedRecord{}
		for _, rec := range rs {
			mr := shownRecord(rec, t, hide)
			if s != nil {
				for _, v := range rec.Values {
					if s.takes(v) {
						mr.Hits = append(mr.Hits, v.Placeholder)
					}
				}
			}
			out = append(out, mr)
		}
		res := map[string]any{"records": out, "more": more}
		if s != nil {
			// some value looked at that the masker no longer knows: masked
			// before magpie last started, so the search can't tell it
			res["unknown"] = s.unknown
		}
		writeJSON(rw, res)
	})
	mux.HandleFunc("GET /api/masking/record", func(rw http.ResponseWriter, r *http.Request) {
		key, _ := strconv.ParseInt(r.URL.Query().Get("key"), 10, 64)
		rec, ok := maskrec.Get(key)
		if !ok {
			http.NotFound(rw, r)
			return
		}
		t, _ := teller()
		writeJSON(rw, shownRecord(rec, t, hidesMaskedText()))
	})
	mux.HandleFunc("GET /api/masking/value", func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Cache-Control", "no-store")
		t, ok := teller()
		if !ok {
			http.NotFound(rw, r)
			return
		}
		v, ok := t.Value(r.URL.Query().Get("p"))
		if !ok {
			http.NotFound(rw, r)
			return
		}
		writeJSON(rw, map[string]string{"value": v})
	})
	mux.HandleFunc("GET /api/masking/sent", func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Cache-Control", "no-store")
		key, _ := strconv.ParseInt(r.URL.Query().Get("key"), 10, 64)
		if hidesMaskedText() {
			http.NotFound(rw, r)
			return
		}
		body, ok := maskrec.SentOf(key)
		if !ok {
			http.NotFound(rw, r)
			return
		}
		writeJSON(rw, map[string]string{"body": body})
	})
	mux.HandleFunc("POST /api/masking/values", func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Cache-Control", "no-store")
		var in struct {
			Ps []string `json:"ps"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		out := map[string]string{}
		if t, ok := teller(); ok {
			for _, p := range in.Ps[:min(len(in.Ps), valuesMax)] {
				if v, ok := t.Value(p); ok {
					out[p] = v
				}
			}
		}
		writeJSON(rw, map[string]any{"values": out})
	})
}

// maskWordFiles names the word lists Export saves, by the page's key.
var maskWordFiles = map[string]string{"words": "magpie-masked-words", "allow": "magpie-never-mask"}

// saveMaskWords writes the saved list (Masked words or Never mask) into
// dir, a word a line, and says where and how many. A settings file that
// can't be read is an error, never an empty file.
func saveMaskWords(list, dir string) (string, int, error) {
	stem, ok := maskWordFiles[list]
	if !ok {
		return "", 0, fmt.Errorf("no word list %q", list)
	}
	s, err := settings.LoadChecked()
	if err != nil {
		return "", 0, err
	}
	words := s.RedactWords
	if list == "allow" {
		words = s.RedactAllow
	}
	if len(words) == 0 {
		return "", 0, errors.New("the list has no words")
	}
	var b strings.Builder
	for _, w := range words {
		b.WriteString(w)
		b.WriteByte('\n')
	}
	path, err := saveDownload(dir, stem, ".txt", strings.NewReader(b.String()))
	return path, len(words), err
}
