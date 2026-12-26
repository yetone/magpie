package usage

import (
	"maps"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/probelog"
	"github.com/yetone/magpie/internal/provider"
)

// ledgerSpy is an Observer that only counts the rows Append hands it.
type ledgerSpy struct{ rows []Record }

func (*ledgerSpy) Serve() (stop func()) { return func() {} }
func (*ledgerSpy) Bodies() Bodies       { var b Bodies; return b }
func (*ledgerSpy) Begin(Request) Watch  { return nil }
func (s *ledgerSpy) Ledger(r Record)    { s.rows = append(s.rows, r) }

// A request magpie sends a provider on its own (the editor's Test, Detect
// APIs, a model list) is a row of the request log, marked as magpie's own
// with what it was for, and counts in nothing: no total, source, group,
// summary, Load, LastSeen, shared day or observer (neiko, gys619).
func TestProbeRowsListedNotCounted(t *testing.T) {
	reportedHome(t)
	spy := &ledgerSpy{}
	t.Cleanup(Observe(spy))
	now := time.Now().Add(-time.Hour)
	Append(Record{Time: now, Agent: "claude", Provider: "anthropic", Model: "claude-opus-5-5", Input: 1000, Output: 100, Status: 200})
	probelog.Sink(probelog.Row{Time: now.Add(time.Second), Kind: probelog.KindTest, Provider: "relay", Account: "me", Model: "gpt-9",
		Host: "relay.example", Endpoint: "/v1/chat/completions", Status: 401, Millis: 120, Error: strings.Repeat("页", 400)})
	probelog.Sink(probelog.Row{Time: now.Add(2 * time.Second), Kind: probelog.KindList, Provider: "relay", Host: "relay.example", Endpoint: "GET /v1/models", Status: 502, Millis: 30, Error: "bad gateway"})

	page := QueryPage(All, Filter{}, 0, 50)
	if page.Total != 3 || len(page.Rows) != 3 {
		t.Fatalf("total %d, %d rows: %+v", page.Total, len(page.Rows), page.Rows)
	}
	var probes []Row
	for _, r := range page.Rows {
		if r.Source == SourceProbe {
			probes = append(probes, r)
		}
	}
	if len(probes) != 2 {
		t.Fatalf("probe rows %+v", page.Rows)
	}
	test := probes[1] // newest first
	if probes[0].Kind != probelog.KindList || test.Kind != probelog.KindTest || test.Agent != "magpie" || test.Provider != "relay" ||
		test.ProviderAccount != "me" || test.Model != "gpt-9" || test.Status != 401 || test.Endpoint != "/v1/chat/completions" {
		t.Fatalf("probe rows %+v", probes)
	}
	if len(test.Error) > 504 || !strings.HasSuffix(test.Error, "…") || !strings.HasPrefix(test.Error, "页") {
		t.Fatalf("error not clipped at a character: %d bytes", len(test.Error))
	}
	if page.Sum.Calls != 1 || page.Sum.Errors != 0 || page.Through.Calls != 1 || page.Direct.Calls != 0 || page.Reported.Calls != 0 {
		t.Fatalf("sum %+v through %+v direct %+v", page.Sum, page.Through, page.Direct)
	}
	for dim, shares := range page.By {
		for _, s := range shares {
			if s.ID == "relay" || s.ID == "magpie" || s.ID == "gpt-9" {
				t.Fatalf("%s counts a probe: %+v", dim, shares)
			}
		}
	}
	if s := Summarize(All); s.Calls != 1 || s.Errors != 0 {
		t.Fatalf("summary %+v", s.Totals)
	}
	if rs := Load(time.Time{}); len(rs) != 1 {
		t.Fatalf("Load %+v", rs)
	}
	if !LastSeen("magpie").IsZero() {
		t.Fatal("a probe is a request from agent magpie")
	}
	n := 0
	days, _ := OwnDays(now.Add(-time.Hour))
	for _, calls := range days {
		n += len(calls)
	}
	if n != 1 {
		t.Fatalf("%d shared calls", n)
	}
	if len(spy.rows) != 1 || spy.rows[0].IsProbe() {
		t.Fatalf("observer saw %+v", spy.rows)
	}
	// a filter on the probe's provider lists it and still counts nothing
	if p := QueryPage(All, Filter{Provider: "relay"}, 0, 50); p.Total != 2 || p.Sum.Calls != 0 {
		t.Fatalf("provider filter: total %d sum %+v", p.Total, p.Sum)
	}
}

// ferock on Discord: Usage > Requests filled with "Model list" rows, 0
// tokens and 200, one every 10 minutes for a Remote magpie, that no agent
// sent. A model list that was answered is no row, neither written nor
// read back from a log that has it from before; one that failed is still
// listed (it is why models are missing), and so is every Test.
func TestAnsweredModelListIsNoRow(t *testing.T) {
	reportedHome(t)
	now := time.Now().Add(-time.Hour)
	list := func(at time.Duration, status int, err string) probelog.Row {
		return probelog.Row{Time: now.Add(at), Kind: probelog.KindList, Provider: "remote", Host: "10.0.0.2:3425",
			Endpoint: "GET /v1/models", Status: status, Millis: 757, Error: err}
	}
	probelog.Sink(list(time.Second, 200, ""))
	probelog.Sink(list(2*time.Second, 304, ""))
	probelog.Sink(list(3*time.Second, 503, "upstream down"))
	probelog.Sink(list(4*time.Second, 0, "dial tcp 10.0.0.2:3425: connection refused"))
	probelog.Sink(probelog.Row{Time: now.Add(5 * time.Second), Kind: probelog.KindTest, Provider: "remote", Host: "10.0.0.2:3425",
		Endpoint: "/v1/chat/completions", Model: "m", Status: 200, Millis: 900})
	// a log written before: its answered lists are left out as it is read
	Append(Record{Time: now.Add(6 * time.Second), Agent: "magpie", Provider: "remote", Host: "10.0.0.2:3425",
		Endpoint: "GET /v1/models", Kind: probelog.KindList, Status: 200, Millis: 700, Source: SourceProbe})

	b, err := os.ReadFile(Path())
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(b), `"kind":"model_list"`); n != 3 {
		t.Fatalf("%d model list lines written, want the 2 that failed and the old one:\n%s", n, b)
	}
	page := QueryPage(All, Filter{}, 0, 50)
	var got []string
	for _, r := range page.Rows {
		got = append(got, r.Kind+" "+strconv.Itoa(r.Status))
	}
	want := []string{"provider_test 200", "model_list 0", "model_list 503"}
	if page.Total != 3 || !slices.Equal(got, want) {
		t.Fatalf("total %d, rows %v, want %v", page.Total, got, want)
	}
	if p := QueryPage(All, Filter{Failed: true}, 0, 50); p.Total != 2 {
		t.Fatalf("failed filter: total %d", p.Total)
	}
}

// probeCalls is n MCP calls a second apart from at, each naming the
// provider p, as the log's blocks.
func probeCalls(at time.Time, n int) []*rowChunk {
	rows := probeRows{}
	for i := range n {
		rows.add(Record{Time: at.Add(time.Duration(i) * time.Second), Agent: "claude", Provider: "p", Host: "hub", Kind: KindMCP,
			Requested: "tool" + strconv.Itoa(i/97), Millis: int64(i), Status: 200, Source: SourceMCP}, int64(i)*100)
	}
	return rows.done()
}

// The request page asks for the probes on every poll, and an agent's MCP
// call adds one: the blocks that didn't change are the ones listed last
// time, by pointer, so what was read of them stands. All of them were one
// chunk, made again and read again for each call (#2278).
func TestProbeBlocksMadeOncePerChange(t *testing.T) {
	t.Cleanup(releaseProbes)
	releaseProbes()
	at := time.Date(2026, 8, 1, 9, 0, 0, 0, time.UTC)
	blocks := probeCalls(at, 3*logBlockRows+5)
	hosts := map[string]string{"api.example.com": "p"}
	first := probeBlocks(blocks, time.Time{}, provider.Renames{}, hosts)
	if len(first) != 4 {
		t.Fatalf("%d blocks listed, want 4", len(first))
	}
	for i, c := range first {
		if c.serial == 0 || !c.probes || len(c.Rows) != 0 {
			t.Fatalf("block %d: serial %d, probes %v, %d rows unpacked", i, c.serial, c.probes, len(c.Rows))
		}
	}
	if again := probeBlocks(slices.Clone(blocks), time.Time{}, provider.Renames{}, map[string]string{"api.example.com": "p"}); !slices.Equal(again, first) {
		t.Fatal("the same probes, renames and hosts listed other blocks")
	}
	if late := probeBlocks(blocks, blocks[1].Latest.Add(time.Second), provider.Renames{}, hosts); !slices.Equal(late, first[2:]) {
		t.Fatalf("since the third block: %d blocks, want the last two", len(late))
	}
	more := probeRows{blocks: slices.Clone(blocks)}
	more.add(Record{Time: at.Add(time.Hour), Agent: "claude", Provider: "p", Host: "hub", Kind: KindMCP, Requested: "tool", Source: SourceMCP}, 1<<20)
	grown := probeBlocks(more.done(), time.Time{}, provider.Renames{}, hosts)
	if len(grown) != 4 || !slices.Equal(grown[:3], first[:3]) || grown[3] == first[3] || grown[3].Count != 6 {
		t.Fatalf("a call more: %d blocks, the full ones kept: %v", len(grown), slices.Equal(grown[:3], first[:3]))
	}
	probeMemo.Lock()
	kept := len(probeMemo.by)
	probeMemo.Unlock()
	if kept != 4 {
		t.Fatalf("%d blocks kept for a log of 4: the old last one too", kept)
	}
	if other := probeBlocks(blocks, time.Time{}, provider.Renames{}, map[string]string{"api.example.com": "q"}); other[0] == first[0] {
		t.Fatal("a changed host kept the blocks listed")
	}
}

// With no providers.json each ask has renames of its own, never the Same
// as the last's: the blocks were listed anew each time, and all that was
// read of them with it. Renames that name an id otherwise do list them
// anew, a provider put on a host too, which Renames.Key leaves out.
func TestProbeBlocksKeptByWhatRenamesSay(t *testing.T) {
	reportedHome(t)
	t.Cleanup(releaseProbes)
	releaseProbes()
	at := time.Date(2026, 8, 1, 9, 0, 0, 0, time.UTC)
	rows := probeRows{}
	rows.add(Record{Time: at, Agent: "magpie", Provider: "api.example.com", Host: "api.example.com", Status: 500, Source: SourceProbe}, 0)
	blocks := rows.done()
	none := func() provider.Renames { return provider.RenamesOf(map[string]string{}) }
	if none().Same(none()) {
		t.Fatal("two reads' renames are the Same: the test tells nothing")
	}
	first := probeBlocks(blocks, time.Time{}, none(), nil)
	if again := probeBlocks(blocks, time.Time{}, none(), nil); again[0] != first[0] {
		t.Fatal("equal renames listed the blocks anew")
	}
	if err := provider.Save(provider.Provider{ID: "mine", Name: "Mine", Key: "k", Chat: "https://api.example.com/v1"}); err != nil {
		t.Fatal(err)
	}
	renames := provider.UsageRenames()
	if renames.Key() != none().Key() {
		t.Fatalf("a provider added changed the key %s: the test tells nothing", renames.Key())
	}
	c := probeBlocks(blocks, time.Time{}, renames, nil)[0]
	open := lentRows()
	defer open.release()
	if r := open.of(c).row(0); r.Provider != "mine" {
		t.Fatalf("a probe of a host a provider is on now is listed under %q, want mine", r.Provider)
	}
}

// A block is listed as the log packed it when each row is by its provider
// already, sharing its bytes, and packed anew when one isn't. Either way
// its rows are the ones a reading of each by itself gives.
func TestProbeBlocksRowsAsLogged(t *testing.T) {
	t.Cleanup(releaseProbes)
	releaseProbes()
	at := time.Date(2026, 8, 1, 9, 0, 0, 0, time.UTC)
	rows := probeRows{}
	for i := range 2 * logBlockRows {
		r := Record{Time: at.Add(time.Duration(i) * time.Second), Agent: "claude", Provider: "p", Host: "hub", Kind: KindMCP,
			Requested: "tool", Millis: int64(i), Status: 200, Source: SourceMCP}
		if i >= logBlockRows {
			r.Provider = []string{"", "p", "old"}[i%3]
			r.Source = []string{SourceMCP, SourceProbe, SourceSearch}[i/3%3]
		}
		rows.add(r, int64(i)*100)
	}
	blocks := rows.done()
	renames := provider.RenamesOf(map[string]string{"old": "new"})
	listed := probeBlocks(blocks, time.Time{}, renames, nil)
	if &listed[0].Archive[0] != &blocks[0].Archive[0] || listed[0].serial != blocks[0].serial {
		t.Fatal("a block with nothing renamed was packed again")
	}
	if blocks[0].probes {
		t.Fatal("the log's own block was marked")
	}
	if listed[1].serial == blocks[1].serial {
		t.Fatal("a block with a row renamed has the serial of the one without")
	}
	a, b := lentRows(), lentRows()
	defer a.release()
	defer b.release()
	renamed := 0
	for i := range blocks {
		was, now := a.of(blocks[i]), b.of(listed[i])
		if len(was.Rows) != len(now.Rows) || blocks[i].Count != listed[i].Count || !blocks[i].Latest.Equal(listed[i].Latest) {
			t.Fatalf("block %d: %d rows of %d", i, len(now.Rows), len(was.Rows))
		}
		for j := range was.Rows {
			w, n := was.row(j), now.row(j)
			switch {
			case w.Source == SourceMCP && w.Provider != "":
				w.Provider = renames.Of(w.Provider, w.Time)
			case w.Source == SourceProbe:
				w.Provider = probeProvider(w.Record, renames, nil, func() map[string]string { return nil })
			}
			if w.Provider == "new" {
				renamed++
			}
			if !reflect.DeepEqual(w, n) || was.Rows[j].Order != now.Rows[j].Order {
				t.Fatalf("block %d row %d:\n got %+v\nwant %+v", i, j, n, w)
			}
		}
	}
	if renamed == 0 {
		t.Fatal("no row was renamed: the test tells nothing")
	}
}

// What the listing keeps is let go when the pages rest and after the
// warm-up, the digests too.
func TestProbeBlocksLetGoAtRest(t *testing.T) {
	blocks := probeCalls(time.Date(2026, 8, 1, 9, 0, 0, 0, time.UTC), 9)
	for name, release := range map[string]func(){"ReleaseScratch": ReleaseScratch, "ReleaseMatchScratch": ReleaseMatchScratch} {
		rows := lentRows()
		probeDigest(probeBlocks(blocks, time.Time{}, provider.Renames{}, map[string]string{"h": "p"})[0], &rows)
		rows.release()
		held := func() (int, int, int) {
			probeMemo.Lock()
			defer probeMemo.Unlock()
			return len(probeMemo.by), len(probeMemo.hosts), len(probeMemo.sums)
		}
		if by, hosts, sums := held(); by != 1 || hosts != 1 || sums != 1 {
			t.Fatalf("held %d blocks, %d hosts, %d digests: the test tells nothing", by, hosts, sums)
		}
		release()
		if by, hosts, sums := held(); by+hosts+sums != 0 {
			t.Fatalf("%s kept %d blocks, %d hosts, %d digests", name, by, hosts, sums)
		}
	}
}

// The tools' calls are counted from the probes' blocks, a block with rows
// on both sides of the period's start by its rows since, and a gateway or
// session block is never opened for them.
func TestMCPToolsOfProbeBlocks(t *testing.T) {
	t.Cleanup(releaseProbes)
	releaseProbes()
	at := time.Date(2026, 8, 1, 9, 0, 0, 0, time.UTC)
	n := 2*logBlockRows + 7
	since := at.Add(time.Duration(logBlockRows+3) * time.Second)
	other := probeCalls(at, n)[1] // not a block of the probes', so not read
	set := append([]*rowChunk{other}, probeBlocks(probeCalls(at, n), since, provider.Renames{}, nil)...)
	calls := map[string]int{}
	for _, c := range mcpTools(Filter{Purpose: PurposeOf(KindMCP)}, since, time.Time{}, at.Add(time.Hour), set) {
		calls[c.Tool] = c.Calls
	}
	want := map[string]int{}
	for i := logBlockRows + 3; i < n; i++ {
		want["tool"+strconv.Itoa(i/97)]++
	}
	if !maps.Equal(calls, want) {
		t.Fatalf("calls %v, want %v", calls, want)
	}
}
