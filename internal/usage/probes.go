package usage

import (
	"crypto/sha256"
	"maps"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/probelog"
	"github.com/yetone/magpie/internal/provider"
)

// SourceProbe is Record.Source for a request magpie sent a provider on its
// own, outside any agent's turn (probelog): the editor's Test, Detect
// APIs, a model list's refresh. Its Kind says which (probelog.KindTest,
// KindDetect, KindList). Such a row is listed on the request log, told
// apart there, and counted nowhere: no total, cost, chart, group, budget,
// window hold or observer reads it. The log's index keeps it apart from
// the calls (logSnapshot.probes) so a reader of those never meets it.
const SourceProbe = "probe"

// SourceMCP is Record.Source for an agent's call to a tool of one of
// magpie's own MCP servers: the gateway's (image, vision, web search,
// plugin tools, the MCP hub) and the Magpie Image server an agent runs
// (ferock on Discord). Its Kind is KindMCP, Requested the tool's name as
// it was called, Host the server's, Provider and Model what the tool used
// when it used a model, Millis how long the call took and Error what a
// failed one said. Its arguments are never kept. It rides the probes'
// lane: listed on the request log, told apart there, counted nowhere, as
// the model requests the tool made are rows of their own that are.
const SourceMCP = "mcp"

// SourceSearch is Record.Source for one ask of a search API (Tavily,
// Brave, …) by a web search magpie ran (cybercaius on Discord: which
// search API each search used couldn't be seen). Its Kind is
// "web_search", Agent the agent the search was for, Requested the API's
// name, Host where it was asked, ProviderKeyID and ProviderKeyName the key
// (by a hash and masked), Millis how long it took, Status the API's when
// it refused the key, and Error what a failed one said ("found nothing"
// for an answer with no page). The query is never kept. It rides the
// probes' lane as an MCP call does: listed on the request log and counted
// nowhere, since it has no tokens and is no model's.
const SourceSearch = "search"

// KindMCP is an MCP tool call's Kind, the purpose the request log picks
// them by.
const KindMCP = "mcp"

// IsProbe is a request magpie sent on its own (SourceProbe), an MCP tool
// call (SourceMCP) or a search API's (SourceSearch): a row listed and
// counted nowhere.
func (r Record) IsProbe() bool {
	return r.Source == SourceProbe || r.Source == SourceMCP || r.Source == SourceSearch
}

// IsProbe is a row of such a request. A packed row keeps the row's Source,
// not its record's, so the request log asks the row.
func (r Row) IsProbe() bool {
	return r.Source == SourceProbe || r.Source == SourceMCP || r.Source == SourceSearch || r.Record.IsProbe()
}

// probeRows are the probes' blocks as the gateway rows' are: logBlockRows
// rows a block, frozen when full, the last reopened to take the next.
// A probe was a whole Record in a slice (952 B each): a log of 25k MCP tool
// calls held ~25 MB of them, and every append copied the slice.
type probeRows struct {
	blocks []*rowChunk
	tail   *rowChunk
}

// add takes a probe's record and where its line ends in the log, as a
// gateway row's Order is.
func (p *probeRows) add(r Record, off int64) {
	if p.tail == nil {
		if n := len(p.blocks); n > 0 && p.blocks[n-1].Count < logBlockRows {
			p.tail = p.blocks[n-1].writable()
			p.blocks = p.blocks[:n-1]
		} else {
			p.tail = &rowChunk{}
		}
	}
	p.tail.add(Row{Record: r, Source: r.Source}, "", off, false)
	if len(p.tail.Rows) == logBlockRows {
		p.blocks = append(p.blocks, p.tail.freeze())
		p.tail = nil
	}
}

// done is the blocks with the tail frozen in.
func (p *probeRows) done() []*rowChunk {
	if p.tail != nil {
		p.blocks = append(p.blocks, p.tail.freeze())
		p.tail = nil
	}
	return p.blocks
}

// eachProbe calls f with each probe made since since (all for zero) and
// where its line ends in the log.
func eachProbe(blocks []*rowChunk, since time.Time, f func(r Record, off int64)) {
	rows := chunkRows{}
	defer rows.release()
	for _, b := range blocks {
		if !since.IsZero() && b.Latest.Before(since) {
			continue
		}
		c := rows.of(b)
		for i := range c.Rows {
			row := c.row(i)
			if !since.IsZero() && row.Time.Before(since) {
				continue
			}
			r := row.Record
			r.Source = row.Source
			f(r, c.Rows[i].Order)
		}
	}
}

func init() {
	probelog.Sink = func(p probelog.Row) {
		r := Record{Time: p.Time, Agent: "magpie", Provider: p.Provider, ProviderAccount: p.Account,
			Host: p.Host, Model: p.Model, Requested: p.Model, Status: p.Status, Millis: p.Millis,
			Error: clipProbeError(p.Error), Endpoint: p.Endpoint, Kind: p.Kind, Source: SourceProbe}
		if quietProbe(r) {
			return
		}
		Append(r)
	}
}

// quietProbe is a request of magpie's own the request log leaves out: a
// model list that was answered. magpie asks for one by itself, at start-up,
// behind the panel and the Providers page, and on a schedule (a Remote
// magpie's every 10 minutes, RemoteMagpieEvery), so the Requests page
// filled with rows of 0 tokens that no agent sent (ferock on Discord). One
// that failed is listed, as is every Test and Detect APIs: a list that
// couldn't be fetched is why models are missing, and the row says why.
// Rows written before this are left out the same way as the log is read
// (logSnapshot.probes); the lines stay in the file, counted nowhere.
func quietProbe(r Record) bool {
	return r.Kind == probelog.KindList && r.Status >= 200 && r.Status < 400 && r.Error == ""
}

// clipProbeError keeps an error's first 500 bytes, as a vendor's answer can
// be a whole page.
func clipProbeError(s string) string {
	const most = 500
	if len(s) <= most {
		return s
	}
	cut := most
	for cut > 0 && s[cut]&0xC0 == 0x80 { // not inside a character
		cut--
	}
	return s[:cut] + "…"
}

// probeBlocks is the probes made since since as the request log's blocks,
// each row in the order its line has in the log as a gateway row's is. A
// block that has rows since then has its earlier ones too, as a gateway
// block does: a page leaves out what its period doesn't have.
// A provider renamed since is listed by the id it has now (Renames): the
// Requests page's provider list named a renamed one twice (cybercaius).
// One asked while a provider was being added, under its host, is listed
// by the id of the provider on that host (Renames.ProbeOf), and once no
// provider is on it, a deleted one's, by the id the log's calls to that
// host were made under (hosts, logSnapshot.hosts): cybercaius on Discord,
// a deleted provider's tests were listed under its host beside its id.
// A host no provider was on goes by its site (provider.SiteOf) the same
// way: CyberCaius again, Leee's model list asked at leee.baby before it
// was saved on another host of that site.
//
// The blocks stay packed, one is read at a time, and each has a serial, so
// what a page keeps of a block (its cells, its times, its matches) stands
// until the block changes. They were one chunk of unpacked rows: 210k MCP
// calls held 30 MB while the Requests page was open, and each call made it
// and everything read of it again (#2278).
func probeBlocks(probes []*rowChunk, since time.Time, renames provider.Renames, hosts map[string]string) []*rowChunk {
	m := &probeMemo
	m.Lock()
	defer m.Unlock()
	// with no providers.json each ask has renames of its own, all alike
	if m.by == nil || !m.renames.Equal(renames) || !maps.Equal(m.hosts, hosts) {
		m.by, m.hosts = nil, maps.Clone(hosts)
	}
	m.renames = renames
	sites := sync.OnceValue(func() map[string]string { return sitesOf(hosts) })
	rows := lentRows()
	defer rows.release()
	var out []*rowChunk
	made := false
	for _, b := range probes {
		if !since.IsZero() && b.Latest.Before(since) {
			continue
		}
		c := m.by[b]
		if c == nil {
			c = listedProbes(b, rows.of(b), renames, hosts, sites)
			if m.by == nil {
				m.by = map[*rowChunk]*rowChunk{}
			}
			m.by[b], made = c, true
		}
		out = append(out, c)
	}
	if made && len(m.by) > len(probes) {
		// the log's last block is another with each row it gets
		now := make(map[*rowChunk]bool, len(probes))
		for _, b := range probes {
			now[b] = true
		}
		maps.DeleteFunc(m.by, func(b, _ *rowChunk) bool { return !now[b] })
	}
	return out
}

// probeMemo is the block probeBlocks lists for each of the log's, under
// the renames and hosts they were made with.
var probeMemo struct {
	sync.Mutex
	renames provider.Renames
	hosts   map[string]string
	by      map[*rowChunk]*rowChunk
	// sums are the blocks' digests, by serial (probeDigest)
	sums map[uint64][sha256.Size]byte
}

// releaseProbes lets the listed blocks go once the pages rest, with the
// rest of the reads' scratch. The next page read makes them again.
func releaseProbes() {
	m := &probeMemo
	m.Lock()
	m.renames, m.hosts, m.by, m.sums = provider.Renames{}, nil, nil, nil
	m.Unlock()
}

// listedProbes is b, a block of the log whose rows open has, with each
// row under the provider it is listed by: b's own pack when that is every
// row's already.
func listedProbes(b, open *rowChunk, renames provider.Renames, hosts map[string]string, sites func() map[string]string) *rowChunk {
	listed := func(r *Row) string {
		switch {
		case r.Source == SourceSearch: // a search API is no provider
			return r.Provider
		case r.Source == SourceMCP:
			// a tool call names the provider its gateway call went to, by id
			if r.Provider == "" {
				return ""
			}
			return renames.Of(r.Provider, r.Time)
		}
		return probeProvider(r.Record, renames, hosts, sites)
	}
	same := true
	for i := range open.Rows {
		if r := open.row(i); listed(&r) != r.Provider {
			same = false
			break
		}
	}
	if same {
		c := *b
		c.probes = true
		return &c
	}
	c := &rowChunk{Rows: make([]packedRow, 0, len(open.Rows))}
	for i := range open.Rows {
		r := open.row(i)
		r.Provider = listed(&r)
		c.add(r, "", open.Rows[i].Order, false)
	}
	c = c.freeze()
	c.probes = true
	return c
}

// probeDigest names a block of probes by its rows, which are read once: a
// block is never written again.
func probeDigest(c *rowChunk, rows *chunkRows) [sha256.Size]byte {
	m := &probeMemo
	m.Lock()
	sum, ok := m.sums[c.serial]
	m.Unlock()
	if ok {
		return sum
	}
	h := sha256.New()
	hashRows(h, rows.of(c))
	copy(sum[:], h.Sum(nil))
	m.Lock()
	defer m.Unlock()
	if m.sums == nil || len(m.sums) >= probeSumsKept {
		m.sums = map[uint64][sha256.Size]byte{}
	}
	m.sums[c.serial] = sum
	return sum
}

// probeSumsKept is how many digests are kept, more than the blocks of a
// long log: 2M probes.
const probeSumsKept = 1 << 12

// sitesOf is hosts by site (provider.SiteOf): the provider the log's
// calls to that site went to, "" for a site two providers' calls went to.
func sitesOf(hosts map[string]string) map[string]string {
	out := map[string]string{}
	for h, id := range hosts {
		site := provider.SiteOf(h)
		if site == "" {
			continue
		}
		if to, ok := out[site]; ok && to != id {
			id = ""
		}
		out[site] = id
	}
	return out
}

// probeProvider is the provider a probe row is listed under: its id as it
// is now, and for one recorded under its host before the provider had an
// id, the provider saved on that host, or, with none on it now, the one
// the log's calls to that host went to; with neither, the same by the
// host's site. A host or site two providers were on, or none, stays the
// host.
func probeProvider(r Record, renames provider.Renames, hosts map[string]string, sites func() map[string]string) string {
	id := renames.ProbeOf(r.Provider, r.Time)
	if id != r.Provider || !strings.EqualFold(r.Provider, r.Host) || renames.OnHost(r.Host) {
		return id
	}
	if to := hosts[strings.ToLower(r.Host)]; to != "" {
		return renames.Of(to, r.Time)
	}
	if to, on := renames.OnSite(r.Host); on {
		if to != "" {
			return to
		}
	} else if site := provider.SiteOf(r.Host); site != "" {
		if to := sites()[site]; to != "" {
			return renames.Of(to, r.Time)
		}
	}
	return strings.ToLower(id) // one host, however it was typed
}
