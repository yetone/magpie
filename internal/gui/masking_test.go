package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/gwmw"
	"github.com/yetone/magpie/internal/masking"
	"github.com/yetone/magpie/internal/maskrec"
	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/internal/settings"
)

// Settings → Privacy & Security reads what masking swapped: the summary, the records
// newest first, one record, and a value only while the masker remembers
// it; a placeholder it never made says nothing.
func TestMaskingRecordsAPI(t *testing.T) {
	const key = "sk-proj-abcdEFGH1234ijklMNOP5678qrst"
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	if err := settings.Save(settings.Settings{Redact: true}); err != nil {
		t.Fatal(err)
	}
	defer gwmw.Mask(masking.Masker{})()
	m, _ := gwmw.Served()
	sent, hits := m.(gwmw.Teller).TextHits("my key is " + key)
	if len(hits) != 1 || strings.Contains(sent, key) {
		t.Fatalf("masked %q %+v", sent, hits)
	}
	p := hits[0].Placeholder
	rec := maskrec.Add(maskrec.Record{What: "chat", Agent: "claude", Provider: "anthropic", N: 1,
		Values: []maskrec.Value{{Placeholder: p, Kind: hits[0].Kind, By: hits[0].By, Head: hits[0].Head, Len: hits[0].Len}},
		Snips:  map[string]string{p: sent}})
	other := maskrec.Add(maskrec.Record{What: "search", N: 1, Values: []maskrec.Value{{Placeholder: "{{EMAIL_00000000}}", Kind: "EMAIL", By: redact.ByRule}}})

	srv := webPageHandler(t, webHost{func() {}}, nil)
	get := func(path string, into any) int {
		rw := httptest.NewRecorder()
		srv.ServeHTTP(rw, httptest.NewRequest("GET", path, nil))
		if into != nil && rw.Code == http.StatusOK {
			if err := json.Unmarshal(rw.Body.Bytes(), into); err != nil {
				t.Fatalf("%s: %v %s", path, err, rw.Body)
			}
		}
		return rw.Code
	}
	var sum maskrec.Summary
	if get("/api/masking/summary?days=7", &sum); sum.Requests < 2 || len(sum.Days) != 7 {
		t.Fatalf("summary %+v", sum)
	}
	var page struct {
		Records []maskedRecord `json:"records"`
		More    bool           `json:"more"`
	}
	page.Records, page.More = nil, false
	if get("/api/masking/records?limit=1", &page); len(page.Records) != 1 || !page.More || page.Records[0].Key != other.Key {
		t.Fatalf("first page %+v", page)
	}
	page.Records, page.More = nil, false
	if get("/api/masking/records?limit=5&before="+strconv.FormatInt(other.Key, 10), &page); len(page.Records) == 0 || page.Records[0].Key != rec.Key || !page.Records[0].Values[0].Known {
		t.Fatalf("next page %+v", page)
	}
	page.Records, page.More = nil, false
	if get("/api/masking/records?kind=EMAIL", &page); len(page.Records) == 0 || page.Records[0].Key != other.Key || page.Records[0].Values[0].Known {
		t.Fatalf("by kind %+v", page)
	}
	var one maskedRecord
	if get("/api/masking/record?key="+strconv.FormatInt(rec.Key, 10), &one); one.Snips[p] != sent || !one.Values[0].Known {
		t.Fatalf("record %+v", one)
	}
	// the key goes as a string: a JS number holds a nanosecond key only
	// to 256ns, and the rounded key found no record
	for _, path := range []string{"/api/masking/record?key=" + strconv.FormatInt(rec.Key, 10), "/api/masking/records?limit=1"} {
		rw := httptest.NewRecorder()
		srv.ServeHTTP(rw, httptest.NewRequest("GET", path, nil))
		if !strings.Contains(rw.Body.String(), `"key":"`) {
			t.Fatalf("%s: key not a string: %s", path, rw.Body)
		}
	}
	if code := get("/api/masking/record?key=1", nil); code != http.StatusNotFound {
		t.Fatalf("no such record: %d", code)
	}
	var v struct{ Value string }
	if get("/api/masking/value?p="+url.QueryEscape(p), &v); v.Value != key {
		t.Fatalf("value %q", v.Value)
	}
	if code := get("/api/masking/value?p="+url.QueryEscape("{{EMAIL_00000000}}"), nil); code != http.StatusNotFound {
		t.Fatalf("a placeholder it never made: %d", code)
	}

	// the request as it went, and the values to read it as it came
	body := `{"messages":[{"role":"user","content":"` + sent + `"}]}`
	whole := maskrec.Add(maskrec.Record{What: "chat", N: 1, Sent: body,
		Values: []maskrec.Value{{Placeholder: p, Kind: hits[0].Kind, By: hits[0].By, Len: hits[0].Len}}})
	var got struct{ Body string }
	if get("/api/masking/sent?key="+strconv.FormatInt(whole.Key, 10), &got); got.Body != body {
		t.Fatalf("sent %q", got.Body)
	}
	if code := get("/api/masking/sent?key="+strconv.FormatInt(rec.Key, 10), nil); code != http.StatusNotFound {
		t.Fatalf("a record kept without its body: %d", code)
	}
	rw := httptest.NewRecorder()
	srv.ServeHTTP(rw, httptest.NewRequest("POST", "/api/masking/values", strings.NewReader(`{"ps":["`+p+`","{{EMAIL_00000000}}"]}`)))
	var vs struct{ Values map[string]string }
	if err := json.Unmarshal(rw.Body.Bytes(), &vs); err != nil || len(vs.Values) != 1 || vs.Values[p] != key || rw.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("values %d %s %v", rw.Code, rw.Body, rw.Header())
	}

	// Clear takes every record and its text, by POST alone; what a
	// placeholder stood for stays with the masker for answers to come
	// (maxyou2090 on Discord)
	rw = httptest.NewRecorder()
	srv.ServeHTTP(rw, httptest.NewRequest("GET", "/api/masking/clear", nil))
	if rw.Code == http.StatusOK {
		t.Fatalf("GET clear: %d", rw.Code)
	}
	if get("/api/masking/records?limit=5", &page); len(page.Records) == 0 {
		t.Fatal("a GET cleared the records")
	}
	rw = httptest.NewRecorder()
	srv.ServeHTTP(rw, httptest.NewRequest("POST", "/api/masking/clear", nil))
	if rw.Code != http.StatusOK || !strings.Contains(rw.Body.String(), `"cleared":true`) {
		t.Fatalf("clear: %d %s", rw.Code, rw.Body)
	}
	page.Records, page.More = nil, false
	if get("/api/masking/records?limit=5", &page); len(page.Records) != 0 || page.More {
		t.Fatalf("records after clear %+v", page)
	}
	sum = maskrec.Summary{}
	if get("/api/masking/summary?days=30", &sum); sum.Requests != 0 {
		t.Fatalf("summary after clear %+v", sum)
	}
	for _, path := range []string{"/api/masking/record?key=" + strconv.FormatInt(rec.Key, 10), "/api/masking/sent?key=" + strconv.FormatInt(whole.Key, 10)} {
		if code := get(path, nil); code != http.StatusNotFound {
			t.Fatalf("%s after clear: %d", path, code)
		}
	}
	if get("/api/masking/value?p="+url.QueryEscape(p), &v); v.Value != key {
		t.Fatalf("value after clear %q", v.Value)
	}
}

// Insights › Masking's search (r3inbowari on X): was this word masked?
// The records are searched on the server, past the page the window has,
// by what each value stood for as the masker remembers it, whatever its
// case, or by a placeholder as written; a record whose value the masker
// no longer knows is said to be unknown, never a miss.
func TestMaskingRecordsSearch(t *testing.T) {
	const key1, key2 = "sk-proj-abcdEFGH1234ijklMNOP5678qrst", "ghp_ZYXWvuts9876RQPOnmlk5432JIHGfedcBA"
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	if err := settings.Save(settings.Settings{Redact: true}); err != nil {
		t.Fatal(err)
	}
	maskrec.Clear() // records other tests left are counted below too
	defer gwmw.Mask(masking.Masker{})()
	m, _ := gwmw.Served()
	tl := m.(gwmw.Teller)
	add := func(key, agent string) (maskrec.Record, string) {
		_, hits := tl.TextHits("my key is " + key)
		if len(hits) != 1 {
			t.Fatalf("masked %q: %+v", key, hits)
		}
		x := hits[0]
		return maskrec.Add(maskrec.Record{What: "chat", Agent: agent, N: 1,
			Values: []maskrec.Value{{Placeholder: x.Placeholder, Kind: x.Kind, By: x.By, Head: x.Head, Len: x.Len}}}), x.Placeholder
	}
	r1, p1 := add(key1, "claude")
	// a record from before magpie last started: its value is gone
	gone := maskrec.Add(maskrec.Record{What: "chat", N: 1, Values: []maskrec.Value{{Placeholder: "{{SECRET_0000dead}}", Kind: "SECRET", By: redact.ByRule}}})
	r2, p2 := add(key2, "codex")
	// newer than every match, so the first page of one is a miss
	maskrec.Add(maskrec.Record{What: "chat", N: 1, Values: []maskrec.Value{{Placeholder: "{{SECRET_0000beef}}", Kind: "SECRET", By: redact.ByRule}}})

	srv := webPageHandler(t, webHost{func() {}}, nil)
	type page struct {
		Records []maskedRecord `json:"records"`
		More    bool           `json:"more"`
		Unknown *bool          `json:"unknown"`
	}
	get := func(q url.Values) page {
		t.Helper()
		if !q.Has("limit") {
			q.Set("limit", "10")
		}
		rw := httptest.NewRecorder()
		srv.ServeHTTP(rw, httptest.NewRequest("GET", "/api/masking/records?"+q.Encode(), nil))
		var out page
		if rw.Code != http.StatusOK || json.Unmarshal(rw.Body.Bytes(), &out) != nil {
			t.Fatalf("%v: %d %s", q, rw.Code, rw.Body)
		}
		return out
	}
	keys := func(p page) []int64 {
		var ks []int64
		for _, r := range p.Records {
			ks = append(ks, r.Key)
		}
		return ks
	}
	// part of the value, in another case, past a newer record that
	// doesn't have it, on a page of one
	got := get(url.Values{"q": {"  ABCDefgh1234  "}, "limit": {"1"}})
	if len(got.Records) != 1 || got.Records[0].Key != r1.Key || strings.Join(got.Records[0].Hits, ",") != p1 || got.More {
		t.Fatalf("search by part: %v %+v", keys(got), got)
	}
	if got.Unknown == nil || !*got.Unknown {
		t.Fatalf("a value the masker no longer knows went unsaid: %+v", got)
	}
	// every record with it, newest first; other filters still hold
	got = get(url.Values{"q": {"sk-proj"}})
	if len(got.Records) != 1 || got.Records[0].Key != r1.Key {
		t.Fatalf("one match: %v", keys(got))
	}
	if got = get(url.Values{"q": {"key"}}); len(got.Records) != 0 {
		t.Fatalf("the text around a value is not the value: %v", keys(got))
	}
	if got = get(url.Values{"q": {"ZYXW"}, "agent": {"claude"}}); len(got.Records) != 0 {
		t.Fatalf("another agent's: %v", keys(got))
	}
	if got = get(url.Values{"q": {"zyxw"}, "agent": {"codex"}}); len(got.Records) != 1 || got.Records[0].Key != r2.Key {
		t.Fatalf("by agent: %v", keys(got))
	}
	// a placeholder as a vendor's reply had it
	if got = get(url.Values{"q": {p2}}); len(got.Records) != 1 || got.Records[0].Key != r2.Key {
		t.Fatalf("by placeholder: %v", keys(got))
	}
	if got = get(url.Values{"q": {"{{SECRET_0000dead}}"}}); len(got.Records) != 1 || got.Records[0].Key != gone.Key {
		t.Fatalf("an unknown value's placeholder: %v", keys(got))
	}
	if got = get(url.Values{"q": {"not-masked-anywhere"}}); len(got.Records) != 0 || got.More {
		t.Fatalf("a word never masked: %v", keys(got))
	}
	// cut to searchMax characters: a search longer than any value finds
	// nothing, and one that is all spaces is no search
	if got = get(url.Values{"q": {key1 + strings.Repeat("x", 300)}}); len(got.Records) != 0 {
		t.Fatalf("long search: %v", keys(got))
	}
	if got = get(url.Values{"q": {"   "}}); len(got.Records) != 4 || got.Unknown != nil {
		t.Fatalf("blank search: %v %+v", keys(got), got)
	}
}

// Try it under Settings › Privacy & Security shows what a request would send: with
// Keep a key's form on, a made-up key of the same form, not a
// placeholder.
func TestMaskingPreviewKeepsKeyForm(t *testing.T) {
	const key = "sk_w3axCByTQgK1PxqPhfKTrJOLBqz6sbZv"
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	srv := webPageHandler(t, webHost{func() {}}, nil)
	preview := func() string {
		rw := httptest.NewRecorder()
		srv.ServeHTTP(rw, httptest.NewRequest("POST", "/api/masking/preview", strings.NewReader(`{"text":"用密钥 `+key+` 部署可以吗，或用密钥 OPENAI_API_KEY=`+key+`"}`)))
		var out struct{ Text string }
		if err := json.Unmarshal(rw.Body.Bytes(), &out); err != nil {
			t.Fatalf("%v %s", err, rw.Body)
		}
		return out.Text
	}
	for _, shape := range []bool{false, true} {
		if err := settings.Save(settings.Settings{Redact: true, RedactShape: shape}); err != nil {
			t.Fatal(err)
		}
		got := preview()
		if strings.Contains(got, key) || strings.Contains(got, "{{") == shape || shape && (!strings.Contains(got, "=sk_") || !strings.Contains(got, "用密钥 sk_")) {
			t.Errorf("keep form %v: %q", shape, got)
		}
	}
}

// A value masked by mistake is let go from its request's record
// (yew_fence on Discord): what the placeholder stood for joins Never
// mask, beside the values already there, once whatever its case, and the
// next request sends it as written. A placeholder the masker doesn't know
// adds nothing, and a GET changes nothing.
func TestMaskingAllowFromRecord(t *testing.T) {
	const key = "sk-proj-abcdEFGH1234ijklMNOP5678qrst"
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	if err := settings.Save(settings.Settings{Redact: true, RedactAllow: []string{"build-01"}}); err != nil {
		t.Fatal(err)
	}
	defer gwmw.Mask(masking.Masker{})()
	m, _ := gwmw.Served()
	tl := m.(gwmw.Teller)
	sent, hits := tl.TextHits("my key is " + key)
	if len(hits) != 1 || strings.Contains(sent, key) {
		t.Fatalf("masked %q %+v", sent, hits)
	}
	p := hits[0].Placeholder
	srv := webPageHandler(t, webHost{func() {}}, nil)
	call := func(method, body string) *httptest.ResponseRecorder {
		rw := httptest.NewRecorder()
		srv.ServeHTTP(rw, httptest.NewRequest(method, "/api/masking/allow", strings.NewReader(body)))
		return rw
	}
	if rw := call("GET", ""); rw.Code == http.StatusOK {
		t.Fatalf("GET allow: %d", rw.Code)
	}
	if rw := call("POST", `{"p":"{{EMAIL_00000000}}"}`); rw.Code != http.StatusNotFound {
		t.Fatalf("a placeholder it never made: %d %s", rw.Code, rw.Body)
	}
	if got := settings.Load().RedactAllow; len(got) != 1 {
		t.Fatalf("allow after the unknown one %q", got)
	}
	rw := call("POST", `{"p":"`+p+`"}`)
	var st struct {
		RedactAllow []string `json:"redactAllow"`
	}
	if err := json.Unmarshal(rw.Body.Bytes(), &st); rw.Code != http.StatusOK || err != nil {
		t.Fatalf("allow: %d %v %s", rw.Code, err, rw.Body)
	}
	want := []string{"build-01", key}
	if strings.Join(st.RedactAllow, "\n") != strings.Join(want, "\n") || strings.Join(settings.Load().RedactAllow, "\n") != strings.Join(want, "\n") {
		t.Fatalf("allow %q, saved %q", st.RedactAllow, settings.Load().RedactAllow)
	}
	// once: again, it is in the list already
	call("POST", `{"p":"`+p+`"}`)
	if got := settings.Load().RedactAllow; strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("allow twice %q", got)
	}
	// the next request sends it as written
	if again, hits := tl.TextHits("my key is " + key); len(hits) != 0 || !strings.Contains(again, key) {
		t.Fatalf("after allow: %q %+v", again, hits)
	}
}

// Export › Save as a file (JenrySun on X) writes the saved Masked words
// or Never mask a word a line, as Import… reads them back, and never over
// an earlier file. An unreadable settings file or an unknown list writes
// nothing.
func TestMaskWordsSavedAsFile(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	words, allow := []string{"Project Falcon", "build-01", "张三"}, []string{"ops@company.com"}
	if err := settings.Save(settings.Settings{Redact: true, RedactWords: words, RedactAllow: allow}); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	read := func(p string) string {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	p, n, err := saveMaskWords("words", dir)
	if err != nil || n != 3 || filepath.Base(p) != "magpie-masked-words.txt" {
		t.Fatalf("words: %q %d %v", p, n, err)
	}
	if got := read(p); got != "Project Falcon\nbuild-01\n张三\n" {
		t.Fatalf("words file %q", got)
	}
	again, _, err := saveMaskWords("words", dir)
	if err != nil || filepath.Base(again) != "magpie-masked-words-2.txt" || read(p) != "Project Falcon\nbuild-01\n张三\n" {
		t.Fatalf("again: %q %v, first now %q", again, err, read(p))
	}
	p, n, err = saveMaskWords("allow", dir)
	if err != nil || n != 1 || filepath.Base(p) != "magpie-never-mask.txt" || read(p) != "ops@company.com\n" {
		t.Fatalf("allow: %q %d %v", p, n, err)
	}
	before, _ := os.ReadDir(dir)
	if _, _, err := saveMaskWords("rules", dir); err == nil {
		t.Fatal("an unknown list was saved")
	}
	if err := os.WriteFile(settings.Path(), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := saveMaskWords("words", dir); err == nil {
		t.Fatal("an unreadable settings file was saved as a list")
	}
	if after, _ := os.ReadDir(dir); len(after) != len(before) {
		t.Fatalf("files %d, then %d", len(before), len(after))
	}
	// the route says the file and how many, and refuses a GET
	srv := webPageHandler(t, webHost{func() {}}, nil)
	rw := httptest.NewRecorder()
	srv.ServeHTTP(rw, httptest.NewRequest("GET", "/api/masking/words/export", nil))
	if rw.Code == http.StatusOK {
		t.Fatalf("GET export: %d", rw.Code)
	}
	rw = httptest.NewRecorder()
	srv.ServeHTTP(rw, httptest.NewRequest("POST", "/api/masking/words/export", strings.NewReader(`{"list":"nope"}`)))
	if rw.Code == http.StatusOK {
		t.Fatalf("POST an unknown list: %d %s", rw.Code, rw.Body)
	}
	// and with a readable list, writes it to Downloads and says where
	if err := os.Remove(settings.Path()); err != nil {
		t.Fatal(err)
	}
	if err := settings.Save(settings.Settings{Redact: true, RedactWords: words, RedactAllow: allow}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(h, "Downloads"), 0o755); err != nil {
		t.Fatal(err)
	}
	if d := downloads(); !strings.HasPrefix(d, h) {
		t.Fatalf("Downloads is %s, outside the test's HOME", d)
	}
	rw = httptest.NewRecorder()
	srv.ServeHTTP(rw, httptest.NewRequest("POST", "/api/masking/words/export", strings.NewReader(`{"list":"allow"}`)))
	var got struct {
		Path string `json:"path"`
		N    int    `json:"n"`
	}
	if rw.Code != http.StatusOK || json.Unmarshal(rw.Body.Bytes(), &got) != nil || got.N != 1 || filepath.Base(got.Path) != "magpie-never-mask.txt" {
		t.Fatalf("POST allow: %d %s", rw.Code, rw.Body)
	}
	if read(filepath.Join(downloads(), "magpie-never-mask.txt")) != "ops@company.com\n" {
		t.Fatal("the route's file isn't the list")
	}
}

// A record memory no longer holds is said restarted, with when this
// magpie started, only when it was made before that; one made since was
// let go for newer requests, magpie still running (sppp on Discord).
func TestMaskedRecordRestartedOnlyWhenItWas(t *testing.T) {
	v := []maskrec.Value{{Placeholder: "{{EMAIL_00000000}}", Kind: "EMAIL", By: redact.ByRule}}
	old := shownRecord(maskrec.Record{Key: 1, Time: maskrec.Started().Add(-time.Minute), Values: v}, nil, false)
	if !old.Restarted || !old.Started.Equal(maskrec.Started()) {
		t.Fatalf("a record from before this magpie: %+v", old)
	}
	let := shownRecord(maskrec.Record{Key: 2, Time: time.Now(), Values: v}, nil, false)
	if let.Held || let.Restarted || !let.Started.IsZero() {
		t.Fatalf("a record made since, memory without it: %+v", let)
	}
	b, err := json.Marshal(let)
	if err != nil || strings.Contains(string(b), "restarted") || strings.Contains(string(b), "started") {
		t.Fatalf("a record made since says restarted: %s %v", b, err)
	}
	if b, _ := json.Marshal(old); !strings.Contains(string(b), `"restarted":true`) || !strings.Contains(string(b), `"started":"`) {
		t.Fatalf("a record from before says nothing of it: %s", b)
	}
}

// Insights › Masking › By value (cxzlw on Discord): summary and /api/masking/seen
// mark values already on Never mask (exact or wildcard, never Masked words),
// /api/masking/seen searches by value text or placeholder and hides Never mask
// entries, and HideRequestText withholds allowed flags and value search.
func TestMaskingSeenAndAllowed(t *testing.T) {
	const (
		keyExact = "sk-proj-ExactAllow1234567890"
		keyKeep  = "sk-proj-StillMasked987654321"
		secWild  = "prod-singapore-token99"
		wordVal  = "NightjarSecretWord"
	)
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	if err := settings.Save(settings.Settings{Redact: true, RedactWords: []string{wordVal}}); err != nil {
		t.Fatal(err)
	}
	defer gwmw.Mask(masking.Masker{})()
	m, _ := gwmw.Served()
	tl := m.(gwmw.Teller)

	record := func(text string, n int) string {
		t.Helper()
		_, hits := tl.TextHits(text)
		if len(hits) != 1 {
			t.Fatalf("expected 1 hit for %q, got %+v", text, hits)
		}
		x := hits[0]
		maskrec.Add(maskrec.Record{
			What: "chat", Agent: "claude", Provider: "anthropic", N: n,
			Values: []maskrec.Value{{Placeholder: x.Placeholder, Kind: x.Kind, By: x.By, Head: x.Head, Len: x.Len, N: n}},
		})
		return x.Placeholder
	}
	pExact := record("my key is "+keyExact, 5)
	pKeep := record("my key is "+keyKeep, 4)
	pWild := record("token="+secWild, 3)
	pWord := record("project "+wordVal, 2)
	// pre-restart placeholder: masker has no value for it
	const pGone = "{{SECRET_0000cafe}}"
	maskrec.Add(maskrec.Record{What: "chat", N: 1, Values: []maskrec.Value{{Placeholder: pGone, Kind: "SECRET", By: redact.ByRule}}})

	// Put keyExact (exact), *-singapore-* (wildcard on SECRET), and wordVal (Masked word, must stay not-allowed) on Never mask
	if err := settings.Save(settings.Settings{
		Redact:      true,
		RedactWords: []string{wordVal},
		RedactAllow: []string{strings.ToUpper(keyExact), "*-singapore-*", wordVal},
	}); err != nil {
		t.Fatal(err)
	}

	srv := webPageHandler(t, webHost{func() {}}, nil)
	getSummary := func() maskrec.Summary {
		t.Helper()
		rw := httptest.NewRecorder()
		srv.ServeHTTP(rw, httptest.NewRequest("GET", "/api/masking/summary?days=7", nil))
		var out maskrec.Summary
		if rw.Code != http.StatusOK || json.Unmarshal(rw.Body.Bytes(), &out) != nil {
			t.Fatalf("summary: %d %s", rw.Code, rw.Body)
		}
		return out
	}
	type seenResp struct {
		Values  []maskrec.Seen `json:"values"`
		Unknown *bool          `json:"unknown"`
	}
	getSeen := func(q url.Values) seenResp {
		t.Helper()
		rw := httptest.NewRecorder()
		srv.ServeHTTP(rw, httptest.NewRequest("GET", "/api/masking/seen?"+q.Encode(), nil))
		var out seenResp
		if rw.Code != http.StatusOK || json.Unmarshal(rw.Body.Bytes(), &out) != nil {
			t.Fatalf("seen %v: %d %s", q, rw.Code, rw.Body)
		}
		return out
	}

	// summary marks exact + wildcard allowed, leaves still-masked & Masked word unmarked
	sum := getSummary()
	byP := map[string]maskrec.Seen{}
	for _, v := range sum.Values {
		byP[v.Placeholder] = v
	}
	if !byP[pExact].Allowed || !byP[pWild].Allowed {
		t.Fatalf("expected exact & wildcard values marked allowed: exact=%+v wild=%+v", byP[pExact], byP[pWild])
	}
	if byP[pKeep].Allowed || byP[pWord].Allowed || byP[pGone].Allowed {
		t.Fatalf("unexpected allowed mark: keep=%+v word=%+v gone=%+v", byP[pKeep], byP[pWord], byP[pGone])
	}

	// hide=allowed drops exact and wildcard entries, keeps still-masked, word, and unknown
	hidden := getSeen(url.Values{"days": {"7"}, "hide": {"allowed"}})
	gotPs := map[string]bool{}
	for _, v := range hidden.Values {
		gotPs[v.Placeholder] = true
		if v.Allowed {
			t.Fatalf("hide=allowed returned allowed value: %+v", v)
		}
	}
	if gotPs[pExact] || gotPs[pWild] || !gotPs[pKeep] || !gotPs[pWord] || !gotPs[pGone] {
		t.Fatalf("hide=allowed mismatch: %v", gotPs)
	}

	// search by value text (case-insensitive) + unknown flag for pre-restart value
	searched := getSeen(url.Values{"days": {"7"}, "q": {"exactallow"}})
	if len(searched.Values) != 1 || searched.Values[0].Placeholder != pExact || !searched.Values[0].Allowed {
		t.Fatalf("search by value: %+v", searched)
	}
	if searched.Unknown == nil || !*searched.Unknown {
		t.Fatalf("expected unknown=true when pre-restart value exists: %+v", searched)
	}

	// search combined with hide=allowed excludes the allowed match
	searchedHidden := getSeen(url.Values{"days": {"7"}, "q": {"exactallow"}, "hide": {"allowed"}})
	if len(searchedHidden.Values) != 0 {
		t.Fatalf("search + hide=allowed should be empty: %+v", searchedHidden)
	}

	// search by exact placeholder finds even an unknown pre-restart value
	byPlaceholder := getSeen(url.Values{"days": {"7"}, "q": {pGone}})
	if len(byPlaceholder.Values) != 1 || byPlaceholder.Values[0].Placeholder != pGone {
		t.Fatalf("search by placeholder: %+v", byPlaceholder)
	}

	// HideRequestText on: neither summary nor seen discloses Never-mask state or searches values
	if err := settings.Save(settings.Settings{
		Redact:          true,
		RedactWords:     []string{wordVal},
		RedactAllow:     []string{keyExact, "*-singapore-*"},
		HideRequestText: true,
	}); err != nil {
		t.Fatal(err)
	}
	sumHidden := getSummary()
	for _, v := range sumHidden.Values {
		if v.Allowed {
			t.Fatalf("HideRequestText leaked allowed=true: %+v", v)
		}
	}
	if s := getSeen(url.Values{"days": {"7"}, "q": {"exactallow"}}); len(s.Values) != 0 || s.Unknown == nil || !*s.Unknown {
		t.Fatalf("HideRequestText searched values: %+v", s)
	}
}
