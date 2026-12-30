package gui

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/testenv"
	"github.com/yetone/magpie/internal/usage"
)

// sessionsJSON is /api/sessions' answer, as the page reads it.
type sessionsJSON struct {
	Sessions []sessionJSON `json:"sessions"`
	Terminal bool          `json:"terminal"`
	Dirs     []string      `json:"dirs"`
}

// fullRow is a row with something in every field its JSON has.
func fullRow() sessionJSON {
	at := time.Date(2026, 12, 23, 11, 0, 0, 5, time.FixedZone("", 8*3600))
	tok := sessions.Tokens{Input: 1, Output: 2, CacheRead: 3, CacheWrite: 4, CacheWrite1h: 5}
	return sessionJSON{Session: sessions.Session{
		ReadOnly: true, Gateway: true, Agent: "codex", ID: "id", Cwd: "/w", Title: "t", Nickname: "n", Start: at, Last: at.Add(time.Hour),
		Role: "main", ParentSession: "p", RootSession: "r",
		ModelEffort: []sessions.ModelEffort{{Model: "m", Effort: "high", Tokens: tok, Reasoning: 6, Cost: 0.5, Priced: true}},
		Models:      []sessions.Model{{Model: "m", Tokens: tok, Cost: 0.25, Priced: true}, {Model: "o"}},
		Tokens:      tok, Cost: 1.5, Unpriced: 1, Resume: "codex resume id", Path: "/w/id.jsonl", App: "orca",
		Carry: []sessions.Carry{{Agent: "claude", Command: "c", Convert: true}}, Transcript: true,
		Subagents: []sessions.Subagent{{ID: "s", Title: "st", Kind: "k", Parent: "sp", Start: at, Last: at, Path: "/p"}},
		Whole:     &sessions.Whole{Tokens: tok, Cost: 2.5, Unpriced: 2, Models: []sessions.Model{{Model: "m", Tokens: tok}}, Subagents: 1},
		WSL:       "Ubuntu",
	}, Name: "Codex", Icon: "codex", Via: []usage.Via{{Provider: "p", Model: "m", Effort: "low", Calls: 7, Tokens: 8, Last: at, Credits: 1.5, Credited: 3}},
		Labels: []string{"docs", "routing"}}
}

// TestRowSumSeesWhatJSONShows: a page is sent the rows whose sum changed,
// so a field JSON shows and rowSum doesn't read would stay on the page as
// it was. Every field of a row, of its lists' items and of what it points
// at is changed in turn, on a full row and on an empty one: wherever the
// JSON is another, the sum must be. A field added to Session, Via or any
// of theirs turns this red until rowSum.session reads it.
func TestRowSumSeesWhatJSONShows(t *testing.T) {
	sumSeesJSON(t, map[string]sessionJSON{"full": fullRow(), "bare": bareRow(), "none": {}},
		map[string]int{"full": 110, "bare": 108, "none": 38}, (*rowSum).listed)
}

// The Sessions page's rows too, with what they have beside the session.
func TestManagedSumSeesWhatJSONShows(t *testing.T) {
	full, bare := fullRow(), bareRow()
	sumSeesJSON(t, map[string]managedJSON{
		"full": {Managed: sessions.Managed{Session: full.Session, Size: 1, Messages: 2, Files: 3, Deletable: true, Forget: true, Permanent: true,
			Undeletable: "u", Pending: true, Provider: "p", UsesProvider: "o"}, Via: full.Via, Keys: []string{"k", "l"}, Labels: full.Labels},
		"bare": {Managed: sessions.Managed{Session: bare.Session}, Via: bare.Via, Keys: []string{""}, Labels: bare.Labels},
		"none": {},
	}, map[string]int{"full": 122, "bare": 120, "none": 47}, (*rowSum).managed)
}

// And an account's quota history, for the quota cards' curves.
func TestQuotaSumSeesWhatJSONShows(t *testing.T) {
	sumSeesJSON(t, map[string]provider.QuotaHistory{
		"full": fullQuota(), "none": {},
		"bare": {Lines: []provider.QuotaLine{{Points: make([]provider.QuotaPoint, 1)}}, Misses: make([]provider.QuotaMiss, 1)},
	}, map[string]int{"full": 36, "bare": 27, "none": 5}, (*rowSum).quotas)
}

// fullQuota is a history with something in every field its JSON has.
func fullQuota() provider.QuotaHistory {
	at := time.Date(2026, 12, 23, 11, 0, 0, 5, time.FixedZone("", 8*3600))
	start, end, held := at.Add(-time.Hour), at.Add(4*time.Hour), at.Add(5*time.Hour)
	return provider.QuotaHistory{Provider: "p", User: "u",
		Lines:  []provider.QuotaLine{{Name: "5 hours", Points: []provider.QuotaPoint{{At: at, Left: 40, Start: &start, ResetsAt: &end, Limit: 100}, {At: end}}}, {Name: "week"}},
		Misses: []provider.QuotaMiss{{From: start, To: at, Why: "off", Held: &held}}}
}

// bareRow is a row with one empty item in each list.
func bareRow() sessionJSON {
	return sessionJSON{Session: sessions.Session{ModelEffort: make([]sessions.ModelEffort, 1), Models: make([]sessions.Model, 1), Carry: make([]sessions.Carry, 1),
		Subagents: make([]sessions.Subagent, 1), Whole: &sessions.Whole{Models: make([]sessions.Model, 1)}}, Via: make([]usage.Via, 1), Labels: []string{""}}
}

// sumSeesJSON changes everything in each of rows in turn: a change its JSON
// shows gives it a sum of its own. least is how many each must have shown.
func sumSeesJSON[T any](t *testing.T, rows map[string]T, least map[string]int, read func(*rowSum, *T)) {
	t.Helper()
	for name, row := range rows {
		see := func() (string, uint64) {
			t.Helper()
			b, err := json.Marshal(&row)
			if err != nil {
				t.Fatal(err)
			}
			sum, err := sumRow(&row, &rowSum{}, read)
			if err != nil {
				t.Fatal(err)
			}
			return string(b), sum
		}
		was, wasSum := see()
		if _, again := see(); again != wasSum {
			t.Fatalf("%s: one row, two sums", name)
		}
		changed, seen := 0, map[uint64]string{wasSum: "the row itself"}
		eachChange(reflect.ValueOf(&row).Elem(), "row", func(what string) {
			now, sum := see()
			if now == was {
				return // JSON doesn't show it
			}
			changed++
			if of, ok := seen[sum]; ok {
				t.Errorf("%s: %s changed the row's JSON, and its sum is that of %s", name, what, of)
			}
			seen[sum] = what
		})
		if now, sum := see(); now != was || sum != wasSum {
			t.Fatalf("%s: the row wasn't put back as it was", name)
		}
		if changed < least[name] {
			t.Fatalf("%s: %d changes the JSON shows, want at least %d", name, changed, least[name])
		}
		t.Log(name, changed)
	}
}

// A list's sums make no JSON and nothing else, however long its rows are:
// each poll of the Sessions page encoded every row, ~4 MB, to hash it.
func TestReadRowsSumsAllocateNothing(t *testing.T) {
	if raceOn {
		t.Skip("allocations differ under -race")
	}
	full := fullRow()
	row := managedJSON{Managed: sessions.Managed{Session: full.Session}, Via: full.Via, Labels: full.Labels}
	row.Subagents = make([]sessions.Subagent, 3000)
	for i := range row.Subagents {
		row.Subagents[i] = full.Subagents[0]
	}
	quota := fullQuota()
	quota.Lines[0].Points = slices.Repeat(quota.Lines[0].Points, 3000)
	for name, rows := range map[string]jsonRows{
		"sessions": rowsOf([]managedJSON{row, row}, (*rowSum).managed),
		"quotas":   rowsOf([]provider.QuotaHistory{quota, quota}, (*rowSum).quotas),
	} {
		rows.Sum(0) // its room
		if n := testing.AllocsPerRun(5, func() { rows.Sum(0); rows.Sum(1) }); n > 0 {
			t.Errorf("%s: %v allocations for two rows' sums, want none", name, n)
		}
		if r := reflect.ValueOf(rows).Elem().FieldByName("sum").FieldByName("b"); r.Cap() > 16<<10 {
			t.Errorf("%s: a long row was gathered whole, in %d bytes", name, r.Cap())
		}
	}
}

// eachChange changes everything v holds, one at a time, calls did with the
// change's name while it holds, and puts it back.
func eachChange(v reflect.Value, at string, did func(what string)) {
	set := func(what string, to reflect.Value) {
		old := reflect.New(v.Type()).Elem()
		old.Set(v)
		v.Set(to)
		did(at + " " + what)
		v.Set(old)
	}
	if v.Type() == reflect.TypeFor[time.Time]() {
		tm := v.Interface().(time.Time)
		set("a nanosecond on", reflect.ValueOf(tm.Add(1)))
		set("a second on", reflect.ValueOf(tm.Add(time.Second)))
		set("told in another zone", reflect.ValueOf(tm.In(time.FixedZone("", 3600))))
		return
	}
	switch v.Kind() {
	case reflect.Struct:
		for i := range v.NumField() {
			if f := v.Type().Field(i); f.IsExported() {
				eachChange(v.Field(i), at+"."+f.Name, did)
			}
		}
	case reflect.Slice:
		one := reflect.New(v.Type().Elem()).Elem()
		if !v.IsNil() {
			set("gone", reflect.Zero(v.Type()))
		}
		if v.IsNil() || v.Len() > 0 {
			set("empty", reflect.MakeSlice(v.Type(), 0, 0))
		}
		set("with one more", reflect.Append(v.Slice3(0, v.Len(), v.Len()), one))
		if v.Len() > 0 {
			eachChange(v.Index(0), at+"[0]", did)
		}
	case reflect.Pointer:
		if v.IsNil() {
			set("there", reflect.New(v.Type().Elem()))
			return
		}
		set("gone", reflect.Zero(v.Type()))
		eachChange(v.Elem(), at, did)
	case reflect.String:
		set("longer", reflect.ValueOf(v.String()+"x").Convert(v.Type()))
	case reflect.Bool:
		set("turned", reflect.ValueOf(!v.Bool()).Convert(v.Type()))
	case reflect.Int, reflect.Int64:
		set("one more", reflect.ValueOf(v.Int()+1).Convert(v.Type()))
	case reflect.Float64:
		set("a little more", reflect.ValueOf(v.Float()+0.125).Convert(v.Type()))
	default:
		panic(fmt.Sprintf("%s: a %s, which neither this nor rowSum reads", at, v.Type()))
	}
}

// Two fields' text doesn't run together, and a value JSON can't write is
// the error it was: an answer that says why, not half a list.
func TestRowSumOfOddRows(t *testing.T) {
	sum := func(change func(*sessionJSON)) (uint64, error) {
		j := fullRow()
		change(&j)
		n, err := sumRow(&j, &rowSum{}, (*rowSum).listed)
		return n, err
	}
	a, _ := sum(func(j *sessionJSON) { j.Title, j.Nickname = "ab", "c" })
	b, _ := sum(func(j *sessionJSON) { j.Title, j.Nickname = "a", "bc" })
	if a == b {
		t.Fatal("a letter moved from one field to the next, and the sum is the same")
	}
	for name, bad := range map[string]func(*sessionJSON){
		"NaN":             func(j *sessionJSON) { j.Cost = math.NaN() },
		"an infinity":     func(j *sessionJSON) { j.Whole.Cost = math.Inf(-1) },
		"the year 10000":  func(j *sessionJSON) { j.Last = time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC) },
		"the year before": func(j *sessionJSON) { j.Via[0].Last = time.Date(-1, 1, 1, 0, 0, 0, 0, time.UTC) },
	} {
		j := fullRow()
		bad(&j)
		_, want := json.Marshal(&j)
		if _, err := sum(bad); want == nil || err == nil || err.Error() != want.Error() {
			t.Errorf("%s: %v, want Marshal's %v", name, err, want)
		}
	}
	for name, fine := range map[string]func(*sessionJSON){
		"no time":       func(j *sessionJSON) { j.Start = time.Time{} },
		"the year 9999": func(j *sessionJSON) { j.Last = time.Date(9999, 6, 1, 0, 0, 0, 0, time.UTC) },
	} {
		if _, err := sum(fine); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// TestRowsFoundAsAMapFindsThem: rowFinder looks at the next row, then on
// through the list, then in a map: each finds a row wherever it went.
func TestRowsFoundAsAMapFindsThem(t *testing.T) {
	was := make([]uint64, 500)
	for i := range was {
		was[i] = uint64(i) * 7
	}
	find := rowFinder(was)
	for round := range 3 {
		for _, i := range []int{0, 1, 2, 300, 299, 499, 3, 498} {
			for _, next := range []int{0, i, i + 1, len(was)} {
				if j := find(uint64(i)*7, next); j != i {
					t.Fatalf("round %d: row %d looked for at %d was found at %d", round, i, next, j)
				}
			}
			if j := find(uint64(i)*7+1, i); j != -1 {
				t.Fatalf("round %d: a row that isn't there was found at %d", round, j)
			}
		}
	}
	if j := rowFinder(nil)(1, 0); j != -1 {
		t.Fatalf("a row was found at %d of none", j)
	}
}

// pageOf is the list a page has after an answer: the whole of one, or a
// delta's rows put into was, as app.js does.
func pageOf(t *testing.T, w *httptest.ResponseRecorder, was []json.RawMessage) []json.RawMessage {
	t.Helper()
	if w.Header().Get("X-Magpie-Same") != "" {
		return was
	}
	var out struct{ Sessions []json.RawMessage }
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("%v in %q", err, w.Body)
	}
	if w.Header().Get("X-Magpie-Delta") == "" {
		return out.Sessions
	}
	var list []json.RawMessage
	for _, r := range out.Sessions {
		if r[0] != '[' {
			list = append(list, r)
			continue
		}
		var run [2]int
		if err := json.Unmarshal(r, &run); err != nil {
			t.Fatal(err)
		}
		list = append(list, was[run[0]:run[0]+run[1]]...)
	}
	return list
}

// TestSessionsRowsAreWhatEachWasMadeOf: the page's rows are read from the
// list, the gateway's sessions and what it sent, one at a time and into
// one row, and each is the row made whole before: a Codex thread's models
// and role, claude's side, a session under its copy's id, a gateway
// session's models after one with more of them, in every order polls see.
// And a page that takes the deltas has, after each, the list a page that
// asks for the first time is given.
func TestSessionsRowsAreWhatEachWasMadeOf(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a session file is changed under its reader")
	}
	h := sandboxHome(t)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(h, ".claude"))
	t.Setenv("CODEX_HOME", filepath.Join(h, ".codex"))
	proj := filepath.Join(h, ".claude", "projects", "-work")
	rolls := filepath.Join(h, ".codex", "sessions", "2026", "12", "01")
	for _, d := range []string{proj, rolls, filepath.Dir(usage.Path())} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().Add(-2 * time.Hour).Truncate(time.Second)
	write := func(p, text string, at time.Time) {
		t.Helper()
		f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		f.WriteString(text)
		f.Close()
		os.Chtimes(p, at, at)
	}
	claude := func(id, text string, at time.Time) {
		ts := at.UTC().Format("2006-01-02T15:04:05.000Z")
		write(filepath.Join(proj, id+".jsonl"), `{"parentUuid":null,"isSidechain":false,"type":"user","message":{"role":"user","content":"`+text+`"},"uuid":"u`+text+`","timestamp":"`+ts+`","cwd":"/work","sessionId":"`+id+`"}`+"\n"+
			`{"parentUuid":"u`+text+`","isSidechain":false,"message":{"model":"claude-sonnet-5","id":"msg_`+id+text+`","type":"message","role":"assistant","content":[{"type":"text","text":"done"}],"usage":{"input_tokens":10,"output_tokens":2}},"requestId":"req_`+text+`","type":"assistant","uuid":"a`+text+`","timestamp":"`+ts+`","cwd":"/work","sessionId":"`+id+`"}`+"\n", at)
	}
	cid := func(i int) string { return fmt.Sprintf("%08d-1111-2222-3333-444444444444", i) }
	for i := range 6 {
		claude(cid(i), "hi", now.Add(-time.Duration(i*7)*time.Minute))
	}
	thread := "019b0000-1111-7222-8333-444444444444"
	at := now.Add(-3 * time.Minute)
	ts := at.UTC().Format("2006-01-02T15:04:05.000Z")
	write(filepath.Join(rolls, "rollout-2026-12-01T10-00-00-"+thread+".jsonl"),
		`{"timestamp":"`+ts+`","type":"session_meta","payload":{"id":"`+thread+`","timestamp":"`+ts+`","cwd":"/work","originator":"codex_cli_rs","cli_version":"0.80.0"}}`+"\n"+
			`{"timestamp":"`+ts+`","type":"turn_context","payload":{"cwd":"/work","model":"gpt-5.2-codex","effort":"high"}}`+"\n"+
			`{"timestamp":"`+ts+`","type":"event_msg","payload":{"type":"user_message","message":"hello"}}`+"\n"+
			`{"timestamp":"`+ts+`","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":100,"cached_input_tokens":10,"output_tokens":20,"total_tokens":120},"last_token_usage":{"input_tokens":100,"cached_input_tokens":10,"output_tokens":20,"total_tokens":120}}}}`+"\n", at)
	lf, err := os.OpenFile(usage.Path(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer lf.Close()
	log := json.NewEncoder(lf)
	sent := func(agent, id, model string, at time.Time) {
		log.Encode(usage.Record{Time: at, Agent: agent, Provider: "fake", Model: model, Session: id, Input: 10, Status: 200})
	}
	for i := range 40 {
		for m := range 1 + (i*3)%4 {
			sent("opencode", fmt.Sprint("g", i), fmt.Sprint("m", m), now.Add(-time.Duration(i)*time.Minute))
		}
	}
	// two of claude's went through the gateway, one of them last there
	sent("claude", cid(1), "m0", now.Add(-7*time.Minute))
	sent("claude", cid(2), "m1", now.Add(-14*time.Minute))
	// and one before every session listed: no row of it says so
	sent("claude", cid(3), "m1", now.Add(-24*time.Hour))
	sent("codex", thread, "m2", at)
	sessions.Reset()
	t.Cleanup(sessions.Reset)

	mux := http.NewServeMux()
	sessionRoutes(mux, folderOnly{})
	ask := func(had string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest("GET", "/api/sessions", nil)
		if had != "" {
			r.Header.Set("X-Magpie-Had", had)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		return w
	}
	// each row made whole, with nothing of another's
	made := func() []json.RawMessage {
		list := sessions.ForgottenOut(sessions.List(sessions.All))
		all := sessions.MergeExternal(list, usage.GatewayBeside(list, sessions.All).All())
		since := time.Now()
		for _, s := range all {
			if !s.Start.IsZero() && s.Start.Before(since) {
				since = s.Start
			}
		}
		effort, vias := codexEffortNow(usage.All), usage.Vias(since.Add(-time.Minute))
		var out []json.RawMessage
		for _, s := range all {
			addCodexModelEffort(&s, effort)
			j := sessionJSON{Session: s, Name: s.Agent, Icon: "generic", Via: vias.OfSession(s)}
			sessions.ClaudeSide(&j.Session, usage.LastVia(j.Via))
			for _, a := range looksAll() {
				if a.ID == cmp.Or(s.App, s.Agent) {
					j.Name, j.Icon = a.Shared, a.Icon
				}
			}
			j.Path = tilde(j.Path)
			b, err := json.Marshal(j)
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, b)
		}
		return out
	}
	same := func(what string, got, want []json.RawMessage) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("%s: %d rows, want %d", what, len(got), len(want))
		}
		for i := range want {
			if !bytes.Equal(got[i], want[i]) {
				t.Fatalf("%s: row %d\n got %s\nwant %s", what, i, got[i], want[i])
			}
		}
	}
	w := ask("")
	page, tag := pageOf(t, w, nil), w.Header().Get("X-Magpie-Tag")
	same("the first answer", page, made())
	if len(page) != 47 {
		t.Fatalf("%d rows, want 6 of claude's, codex's and the gateway's 40", len(page))
	}
	whole := w.Body.String()
	for _, want := range []string{`"model_effort":[`, `"role":"unknown"`, `"gateway":true`, `"via":[`} {
		if !strings.Contains(whole, want) {
			t.Fatalf("no row has %s: this test holds less than it says", want)
		}
	}
	grow := time.Now().Add(-time.Minute).Truncate(time.Second)
	for step, change := range []func(){
		func() { claude(cid(4), "more", grow) },
		func() { claude(cid(4), "again", grow.Add(time.Second)) },
		func() { sent("opencode", "g30", "m9", grow.Add(2*time.Second)) },
		func() { sent("claude", cid(4), "m1", grow.Add(2*time.Second)) },
		func() { sent("opencode", "g-new", "m0", grow.Add(-time.Hour)) },
		func() {
			claude(cid(9), "new", grow.Add(-90*time.Minute))
			claude(cid(0), "last", grow.Add(3*time.Second))
		},
	} {
		change()
		sessions.Reset()
		w := ask(tag)
		if w.Header().Get("X-Magpie-Delta") == "" {
			t.Fatalf("step %d: no delta: same %q, %d bytes", step, w.Header().Get("X-Magpie-Same"), w.Body.Len())
		}
		if w.Body.Len() > len(whole)/3 {
			t.Fatalf("step %d: a delta of %d bytes for a list of %d", step, w.Body.Len(), len(whole))
		}
		page, tag = pageOf(t, w, page), w.Header().Get("X-Magpie-Tag")
		same(fmt.Sprint("step ", step, "'s delta"), page, made())
		same(fmt.Sprint("step ", step, ", asked for the first time"), pageOf(t, ask(""), nil), page)
	}
}

// A claude session whose last turn went through the gateway is drawn on
// claude-magpie's side, and the listing its row is read from isn't.
func TestSessionsRowTurnsToClaudeMagpie(t *testing.T) {
	sandboxHome(t)
	at := time.Now().Add(-time.Hour).Truncate(time.Second)
	usage.Append(usage.Record{Time: at, Agent: "claude", Provider: "fake", Model: "m", Session: "through", Input: 10, Status: 200})
	var list []sessions.Session
	for _, id := range []string{"through", "plain"} {
		list = append(list, sessions.Session{Agent: "claude", ID: id, Start: at, Last: at, Resume: "claude --resume " + id,
			Carry: []sessions.Carry{{Agent: sessions.ClaudeMagpie, Command: "claude-magpie --resume " + id}}})
	}
	rows := newListRows(list, sessions.All, nil, true)
	if rows.Len() != 2 {
		t.Fatalf("%d rows, want 2", rows.Len())
	}
	for i, want := range []string{"claude-magpie --resume through", "claude --resume plain"} {
		other := "claude --resume through"
		if i == 1 {
			other = "claude-magpie --resume plain"
		}
		if j := rows.Row(i).(*sessionJSON); j.Resume != want || len(j.Carry) != 1 || j.Carry[0].Command != other {
			t.Errorf("row %d: resume %q, carry %+v", i, j.Resume, j.Carry)
		}
	}
	if s := list[0]; s.Resume != "claude --resume through" || s.Carry[0].Agent != sessions.ClaudeMagpie {
		t.Errorf("the listing's own session was written: %+v", s)
	}
}

// TestSessionsPollMakesNoRows: a poll after one session changed made every
// row, and encoded each for its hash. What it allocates for a row is
// nothing now: twice the rows are not twice the poll.
func TestSessionsPollMakesNoRows(t *testing.T) {
	if raceOn {
		t.Skip("-race: allocations are not what a build allocates")
	}
	sandboxHome(t)
	testenv.CompactEnv(t)
	at := time.Now().Add(-time.Hour)
	rows := func(n int) *listRows {
		list := make([]sessions.Session, n)
		for i := range list {
			list[i] = fullRow().Session
			list[i].ID, list[i].Agent, list[i].Last = fmt.Sprint("s", i), "claude", at.Add(-time.Duration(i)*time.Second)
			list[i].WSL = "" // " · WSL Ubuntu" is put after the name of the few that have one
		}
		// one that ran thousands of subagents, as a long workflow does
		for i := range 5000 {
			list[7].Subagents = append(list[7].Subagents, sessions.Subagent{ID: fmt.Sprint("agent-", i), Title: "read every file under internal and say what it does", Kind: "Explore", Start: at, Last: at})
		}
		order := make([]int32, n)
		for i := range order {
			order[i] = int32(i)
		}
		return &listRows{list: list, order: order, vias: usage.Vias(time.Time{})}
	}
	l := rows(4000)
	w := httptest.NewRecorder()
	writeJSONRows(w, httptest.NewRequest("GET", "/x", nil), "sessions", l, struct{}{})
	r := httptest.NewRequest("GET", "/x", nil)
	r.Header.Set("X-Magpie-Had", w.Header().Get("X-Magpie-Tag"))
	l.list[1700].Tokens.Output++
	var got *httptest.ResponseRecorder
	size := leastAlloc(func() {
		got = httptest.NewRecorder()
		// each poll's rows are its own (newListRows), their room too
		l = &listRows{list: l.list, order: l.order, vias: l.vias, sum: rowSum{b: make([]byte, 0, 6<<10)}}
	}, func() {
		writeJSONRows(got, r, "sessions", l, struct{}{})
	})
	var runs struct{ Sessions []json.RawMessage }
	if err := json.Unmarshal(got.Body.Bytes(), &runs); err != nil {
		t.Fatal(err)
	}
	if len(runs.Sessions) != 3 || string(runs.Sessions[0]) != "[0,1700]" || string(runs.Sessions[2]) != "[1701,2299]" || got.Header().Get("X-Magpie-Delta") == "" {
		t.Fatalf("a changed row's delta: %.300s", got.Body)
	}
	// a sum is 8 bytes a row; every row encoded was ~700
	if most := uint64(len(l.list)*8 + 64<<10); size > most {
		t.Fatalf("a poll of %d rows with one changed allocated %d bytes, want at most %d", len(l.list), size, most)
	}
	if n := testing.AllocsPerRun(5, func() { l.Sum(3); l.Sum(7) }); n > 0 {
		t.Fatalf("two rows' sums took %v allocations", n)
	}
	// and each of the thousands is in its row's sum
	was, _ := l.Sum(7)
	for _, i := range []int{0, 60, 2500, 4999} {
		a := &l.list[7].Subagents[i]
		a.Title += "."
		now, _ := l.Sum(7)
		if a.Title = a.Title[:len(a.Title)-1]; now == was {
			t.Fatalf("subagent %d's new title isn't in its session's sum", i)
		}
	}
	if again, _ := l.Sum(7); again != was {
		t.Fatal("one row, two sums")
	}
}
