package usage

// The rows of the request log: packed records, the chunks that hold them and
// how a session's calls become them. requests-v1.bin keeps these chunks and is
// keyed by this file (rowSource, request_disk.go): an edit here has every
// user's next start read all their sessions again. What only asks the chunks,
// the pages, sums and pairings, is request_query.go, which can be edited freely.

import (
	"fmt"
	"math"
	"os"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/settings"
)

type packedRow struct {
	// at is the row's time in unix ns, and zone its zone in rowZones
	// (Time): a time.Time was 24 of a row's bytes (#2278)
	at int64
	// Varied are the strings of rowVaried, and Shape the chunk's Shapes
	// entry that holds the row's other strings
	Varied [len(rowVaried)]uint32
	Shape  uint32
	// in 32 bits: no call reads or writes 2^31 tokens, and they were
	// 48 of a row's bytes as int64s (#2278); one past it is kept as the
	// most an int32 holds (tokensOf)
	Tokens         [6]int32
	Order, RouteID int64
	Cost, Credits  float64
	// the times of the call, in ms as in Record, kept in 32 bits (msOf):
	// a page holds every row of its period, and they were 36 of a row's
	// 216 bytes as int64s (#2278)
	Millis, TTFT, FirstText    int32
	Sent, Flow, FirstReasoning int32
	Own, Retried, Queued       int32
	Masking                    int32 // ms (Record.Masking)
	// the bytes up and down (Record.UpBytes, DownBytes, ImageFilesSaved),
	// in 32 bits as Masking: 2GiB is past any request a vendor takes
	UpBytes, DownBytes, FilesSaved int32
	// Status and ImageFiles in 16 bits, and Tries in 8, so the row is no
	// larger than its 152 bytes before the counts and upMix were kept:
	// no status passes 32767, no request 32767 images or 255 tries
	// (smallOf, tinyOf)
	Status, ImageFiles int16
	Flags              uint16
	zone               uint16
	Tries              uint8
	// upMix is Record.UpParts, each part's share of UpBytes in 255ths
	// (upMixOf), where Flags has rowUpParts
	upMix [3]uint8
}

// rowZones are the zones rows' times are in, by a row's zone; 0 is the
// zero time. A row held its *time.Location, and that one pointer made
// every []packedRow a slice the collector scans: the pages' and the kept
// buffers' hundreds of thousands of rows, on every cycle, while calls
// came in (#4737). A zone is known by its name and offset, not its
// pointer: a time parsed with an offset, or a chunk read from disk, has
// a new FixedZone each.
var rowZones struct {
	sync.Mutex
	list atomic.Pointer[[]*time.Location]
	ids  map[rowZoneKey]uint16
	seen map[*time.Location]uint16
}

type rowZoneKey struct {
	name   string
	offset int
}

// zoneUTC is UTC's id. time.Local is a zone as any other: a test sets
// it, and a row keeps the zone it was written in.
const zoneUTC = 1

// zoneOf is loc's id in rowZones, added when it is new. Past the most a
// row's zone holds, a new zone's times are kept in UTC: the same
// instants, read in another zone.
func zoneOf(loc *time.Location) uint16 {
	if loc == time.UTC || loc == nil {
		return zoneUTC
	}
	rowZones.Lock()
	defer rowZones.Unlock()
	if id, ok := rowZones.seen[loc]; ok {
		return id
	}
	_, offset := time.Unix(0, 0).In(loc).Zone()
	key := rowZoneKey{loc.String(), offset}
	id, ok := rowZones.ids[key]
	if !ok {
		list := *rowZones.list.Load()
		if len(list) > math.MaxUint16 {
			return zoneUTC
		}
		id = uint16(len(list))
		next := append(list[:len(list):len(list)], loc)
		rowZones.list.Store(&next)
		rowZones.ids[key] = id
	}
	if len(rowZones.seen) >= 1024 { // a pointer each parse: kept bounded
		clear(rowZones.seen)
	}
	rowZones.seen[loc] = id
	return id
}

func init() {
	list := []*time.Location{nil, time.UTC}
	rowZones.list.Store(&list)
	rowZones.ids = map[rowZoneKey]uint16{}
	rowZones.seen = map[*time.Location]uint16{}
}

// msOf is a time in ms as a packedRow keeps it: one past 24 days, which
// no call takes, is kept as the longest it can be.
func msOf(ms int64) int32 { return int32(max(min(ms, math.MaxInt32), math.MinInt32)) }

// tokensOf is a token count as a packedRow keeps it.
func tokensOf(n int64) int32 { return int32(max(min(n, math.MaxInt32), math.MinInt32)) }

// Time is the row's time, in the zone it was written in.
func (p *packedRow) Time() time.Time {
	if p.zone == 0 {
		return time.Time{}
	}
	return time.Unix(0, p.at).In((*rowZones.list.Load())[p.zone])
}

// setTime keeps t as the row's time. The zero time stays zero.
func (p *packedRow) setTime(t time.Time) {
	if t.IsZero() {
		p.at, p.zone = 0, 0
		return
	}
	p.setTimeIn(t, zoneOf(t.Location()))
}

// setTimeIn is setTime of a time in zone, which zoneOf gave.
func (p *packedRow) setTimeIn(t time.Time, zone uint16) {
	if t.IsZero() {
		p.at, p.zone = 0, 0
		return
	}
	p.at, p.zone = t.UnixNano(), zone
}

// rowHandedOn is the Flags bit of Record.HandedOn, rowReasoningHidden
// Record.ReasoningHidden's: 64 is block_price.go's swapKnown, 256
// rowOwnCost
const (
	rowHandedOn        = 128
	rowReasoningHidden = 512
	rowCompactionKnown = 1024
	rowCompaction      = 2048
)

// rowOwnCost marks a call that has its own cost: a reported call that said
// what it cost (#1874), or a media call the gateway costed by what it made
// (tmr11235 on X). Cost is that, which the block pricer keeps, and reading
// the row back gives Record.OwnCost again.
const rowOwnCost = 256

// rowCredits marks a call whose reply said what it cost in its plan's
// credits (#2512): Credits is that, and reading the row back gives
// Record.Credits again.
const rowCredits = 4096

// rowCacheUnknown is the Flags bit of Record.CacheUnknown: its vendor
// counted no cache (#3464).
const rowCacheUnknown = 8192

// rowSocket is the Flags bit of Record.Socket.
const rowSocket = 16384

// rowUpParts marks a row that kept what its bytes up were made of
// (Record.UpParts, packedRow.upMix).
const rowUpParts = 32768

// upMixOf is u's parts as shares of up in 255ths, for a packed row: a
// part rounds to the nearest 255th of the request, so the sums of many
// rows stay within a fraction of a percent.
func upMixOf(u *UpParts, up int) (m [3]uint8) {
	for i, n := range [3]int{u.System, u.Tools, u.Images} {
		m[i] = uint8(min(max((n*255+up/2)/up, 0), 255))
	}
	return m
}

// upPartsOf is what upMixOf kept, as bytes of up.
func upPartsOf(m [3]uint8, up int) *UpParts {
	part := func(i int) int { return up * int(m[i]) / 255 }
	return &UpParts{System: part(0), Tools: part(1), Images: part(2)}
}

type rowChunk struct {
	Archive   []byte
	Locations []*time.Location
	Rows      []packedRow
	Strings   []string
	// Shapes are the rows' strings but rowVaried's, each set kept once:
	// in every row they were 140 of its 328 bytes, and the page holds every
	// row of the period at once. 364k calls had 7300 shapes.
	Shapes           [][rowTexts]uint32
	shapeIDs         map[[rowTexts]uint32]uint32
	codexActors      codexActors
	codexCompactions map[int]*bool
	codexIdentities  map[string]sessions.CodexIdentity
	dict             map[string]uint32
	Source           sessions.CallSource
	Bytes            int64
	// used is the tick of the latest read that used the chunk, for trim:
	// a counter of its own, so a read marks a published chunk used without
	// writing the chunk under another read's page (use)
	used   *atomic.Uint64
	Count  int
	Latest time.Time
	// Computer is the other computer whose day this is (#542), by id
	Computer string
	// serial names the chunk as made, for the cells a page keeps of it
	// (chunkSerial)
	serial uint64
	// mapped is the file Archive was read from, when it is of its pages
	mapped *diskMapping
	// raw is the gateway block a chunk is priced of. lazy is the pricer of
	// one not priced yet (priceStubs), which only its serial and raw stand
	// for: a page whose settled days are kept never reads them (#2278).
	raw  *rowChunk
	lazy *blockPricer
	// probes is a block of probes, and nothing else (probeBlocks)
	probes bool
}

// rowMsg is the Text of a row's Claude message id, after rowText's, and
// rowError its error's
const (
	rowMsg   = 38
	rowError = 9
	// rowClient is the Text of the client's own name, when the user counts
	// it as another agent (Row.Client, #1958)
	rowClient = 33
	// rowTexts is how many strings a row has: rowText's and the message id
	rowTexts = 39
)

// rowVaried are the strings that differ call by call: the error, the
// request and response ids, the archive and the message id. A row keeps
// them itself; every other string is the same for most of a chunk's rows.
var rowVaried = [...]int{rowError, 11, 22, 25, rowMsg}

// rowVariedAt is each Text slot's place in Varied, or -1
var rowVariedAt = func() (at [rowTexts]int8) {
	for i := range at {
		at[i] = -1
	}
	for k, slot := range rowVaried {
		at[slot] = int8(k)
	}
	return at
}()

// text is the string id of p's Text slot
func (c *rowChunk) text(p *packedRow, slot int) uint32 {
	if k := rowVariedAt[slot]; k >= 0 {
		return p.Varied[k]
	}
	return c.Shapes[p.Shape][slot]
}

// texts is every string id of p, by Text slot
func (c *rowChunk) texts(p *packedRow) [rowTexts]uint32 {
	t := c.Shapes[p.Shape]
	for k, slot := range rowVaried {
		t[slot] = p.Varied[k]
	}
	return t
}

// setTexts keeps t, every string id of p by Text slot, in p and Shapes
func (c *rowChunk) setTexts(p *packedRow, t [rowTexts]uint32) {
	for k, slot := range rowVaried {
		p.Varied[k], t[slot] = t[slot], 0
	}
	p.Shape = c.shape(t)
}

// shape is the Shapes entry of t, which is added when there is none
func (c *rowChunk) shape(t [rowTexts]uint32) uint32 {
	if c.shapeIDs == nil {
		c.shapeIDs = make(map[[rowTexts]uint32]uint32, len(c.Shapes))
		for i, s := range c.Shapes {
			c.shapeIDs[s] = uint32(i)
		}
	}
	id, ok := c.shapeIDs[t]
	if !ok {
		id = uint32(len(c.Shapes))
		c.Shapes = append(c.Shapes, t)
		c.shapeIDs[t] = id
		c.Bytes += int64(unsafe.Sizeof(t))
	}
	return id
}

func (c *rowChunk) intern(s string) uint32 {
	if s == "" {
		return 0
	}
	return c.internSlow(s)
}

func (c *rowChunk) internSlow(s string) uint32 {
	if id, ok := c.dict[s]; ok {
		return id
	}
	id := uint32(len(c.Strings))
	c.dict[s] = id
	c.Strings = append(c.Strings, s)
	c.Bytes += int64(len(s) + 48)
	return id
}

func (c *rowChunk) add(r Row, msg string, order int64, failed bool) {
	if c.dict == nil {
		c.dict = map[string]uint32{"": 0}
		c.Strings = []string{""}
	}
	p := packedRow{Tokens: [6]int32{tokensOf(int64(r.Input)), tokensOf(int64(r.Output)), tokensOf(int64(r.CacheRead)), tokensOf(int64(r.CacheWrite)), tokensOf(int64(r.Reasoning)), tokensOf(int64(r.CacheWrite1h))}, Millis: msOf(r.Millis), TTFT: msOf(r.TTFT), FirstText: msOf(r.FirstText), FirstReasoning: msOf(r.FirstReasoning), Sent: msOf(r.Sent), Flow: msOf(r.Flow), Own: msOf(r.Own), Masking: int32(min(r.Masking, math.MaxInt32)), Retried: msOf(r.Retried), Queued: msOf(r.Queued), Order: order, RouteID: r.RouteID, Cost: r.Cost, Status: smallOf(r.Status), Tries: tinyOf(r.Tries), ImageFiles: smallOf(r.ImageFiles), UpBytes: bytesOf(r.UpBytes), DownBytes: bytesOf(r.DownBytes), FilesSaved: bytesOf(r.ImageFilesSaved)}
	p.setTime(r.Time)
	var t [rowTexts]uint32
	t[0] = c.intern(r.Agent)
	t[1] = c.intern(r.Provider)
	t[2] = c.intern(r.Host)
	t[3] = c.intern(r.SessionProvider)
	t[4] = c.intern(r.SessionAccount)
	t[5] = c.intern(r.Model)
	t[6] = c.intern(r.Requested)
	t[7] = c.intern(r.Served)
	t[8] = c.intern(r.Effort)
	t[9] = c.intern(r.Error)
	t[10] = c.intern(r.ErrType)
	t[11] = c.intern(r.RequestID)
	t[12] = c.intern(r.Endpoint)
	t[13] = c.intern(r.Session)
	t[14] = c.intern(r.NativeSession)
	t[15] = c.intern(r.Kind)
	t[16] = c.intern(r.Source)
	t[17] = c.intern(r.Via)
	t[18] = c.intern(r.ProviderKeyID)
	t[19] = c.intern(r.ProviderKeyName)
	t[20] = c.intern(r.CallerKeyID)
	t[21] = c.intern(r.CallerKeyName)
	t[22] = c.intern(r.Archive)
	t[23] = c.intern(r.Operation)
	t[24] = c.intern(r.ProviderAccount)
	t[25] = c.intern(r.ResponseID)
	t[26] = c.intern(r.Upstream)
	t[27] = c.intern(r.Subagent)
	t[28] = c.intern(r.ParentAgent)
	t[29] = c.intern(r.Stop)
	t[30] = c.intern(r.TierAsked)
	t[31] = c.intern(r.TierSent)
	t[32] = c.intern(r.TierServed)
	t[33] = c.intern(r.Client)
	t[34] = c.intern(r.CallerIssuerID)
	t[35] = c.intern(r.ClientIP)
	t[36] = c.intern(r.Wire)
	t[37] = c.intern(r.ClientFwd)
	t[rowMsg] = c.intern(msg)
	c.setTexts(&p, t)
	if r.Priced {
		p.Flags |= 1
	}
	if r.Swapped {
		p.Flags |= 2
	}
	if r.Rejected {
		p.Flags |= 4
	}
	if r.SessionOfficialLogin {
		p.Flags |= 8
	}
	if r.ReasoningHidden {
		p.Flags |= rowReasoningHidden
	}
	if r.Routed {
		p.Flags |= 32
	}
	if r.CacheUnknown {
		p.Flags |= rowCacheUnknown
	}
	if r.Socket {
		p.Flags |= rowSocket
	}
	if r.UpParts != nil && p.UpBytes > 0 {
		p.Flags |= rowUpParts
		p.upMix = upMixOf(r.UpParts, int(p.UpBytes))
	}
	if failed {
		p.Flags |= 16
	}
	if r.HandedOn {
		p.Flags |= rowHandedOn
	}
	if r.OwnCost != nil {
		p.Flags |= rowOwnCost
		p.Cost = *r.OwnCost
	}
	if r.Credits != nil {
		p.Flags |= rowCredits
		p.Credits = *r.Credits
	}
	if r.Compaction != nil {
		p.Flags |= rowCompactionKnown
		if *r.Compaction {
			p.Flags |= rowCompaction
		}
	}
	c.Rows = append(c.Rows, p)
	if c.codexActors.ids != nil || r.codexActor != "" {
		before := c.codexActors.bytes()
		if c.codexActors.ids == nil {
			c.codexActors.ids = make([]uint32, len(c.Rows)-1)
		}
		c.codexActors.add(r.codexActor)
		c.Bytes += c.codexActors.bytes() - before
	}
	c.Count = len(c.Rows)
	if r.Time.After(c.Latest) {
		c.Latest = r.Time
	}
	c.Bytes += int64(unsafe.Sizeof(packedRow{}))
}

// bytesOf is n in a packed row's 32 bits, held at an int32's ends.
func bytesOf(n int) int32 {
	return int32(max(min(n, math.MaxInt32), math.MinInt32))
}

// smallOf is a count of tries or images in a packed row's 16 bits, one
// past them kept as the most they hold
func smallOf(n int) int16 {
	return int16(max(min(n, math.MaxInt16), 0))
}

// tinyOf is a count of tries in a packed row's 8 bits, as smallOf.
func tinyOf(n int) uint8 {
	return uint8(max(min(n, math.MaxUint8), 0))
}

func (c *rowChunk) row(i int) Row {
	p := &c.Rows[i]
	r := Row{Record: Record{RouteID: p.RouteID, Time: p.Time(), Input: int(p.Tokens[0]), Output: int(p.Tokens[1]), CacheRead: int(p.Tokens[2]), CacheWrite: int(p.Tokens[3]), CacheWrite1h: int(p.Tokens[5]), Reasoning: int(p.Tokens[4]), Millis: int64(p.Millis), TTFT: int64(p.TTFT), FirstText: int64(p.FirstText), FirstReasoning: int64(p.FirstReasoning), ReasoningHidden: p.Flags&rowReasoningHidden != 0, CacheUnknown: p.Flags&rowCacheUnknown != 0, Socket: p.Flags&rowSocket != 0, Sent: int64(p.Sent), Flow: int64(p.Flow), Own: int64(p.Own), Masking: int64(p.Masking), Retried: int64(p.Retried), Queued: int64(p.Queued), Status: int(p.Status), Tries: int(p.Tries), UpBytes: int(p.UpBytes), DownBytes: int(p.DownBytes), ImageFilesSaved: int(p.FilesSaved), ImageFiles: int(p.ImageFiles), HandedOn: p.Flags&rowHandedOn != 0, Rejected: p.Flags&4 != 0, SessionOfficialLogin: p.Flags&8 != 0}, Cost: p.Cost, Priced: p.Flags&1 != 0, Swapped: p.Flags&2 != 0, Routed: p.Flags&32 != 0}
	if p.Flags&rowCredits != 0 {
		credits := p.Credits
		r.Credits = &credits
	}
	if p.Flags&rowUpParts != 0 && p.UpBytes > 0 {
		r.UpParts = upPartsOf(p.upMix, int(p.UpBytes))
	}
	if p.Flags&rowCompactionKnown != 0 {
		compacted := p.Flags&rowCompaction != 0
		r.Compaction = &compacted
	}
	if compacted, ok := c.codexCompactions[i]; ok {
		if compacted == nil {
			r.Compaction = nil
		} else {
			value := *compacted
			r.Compaction = &value
		}
	}
	t := c.texts(p)
	ss := c.Strings
	if id := t[0]; id != 0 {
		r.Agent = ss[id]
	}
	if id := t[1]; id != 0 {
		r.Provider = ss[id]
	}
	if id := t[2]; id != 0 {
		r.Host = ss[id]
	}
	if id := t[3]; id != 0 {
		r.SessionProvider = ss[id]
	}
	if id := t[4]; id != 0 {
		r.SessionAccount = ss[id]
	}
	if id := t[5]; id != 0 {
		r.Model = ss[id]
	}
	if id := t[6]; id != 0 {
		r.Requested = ss[id]
	}
	if id := t[7]; id != 0 {
		r.Served = ss[id]
	}
	if id := t[8]; id != 0 {
		r.Effort = ss[id]
	}
	if id := t[9]; id != 0 {
		r.Error = ss[id]
	}
	if id := t[10]; id != 0 {
		r.ErrType = ss[id]
	}
	if id := t[11]; id != 0 {
		r.RequestID = ss[id]
	}
	if id := t[12]; id != 0 {
		r.Endpoint = ss[id]
	}
	if id := t[13]; id != 0 {
		r.Session = ss[id]
	}
	if id := t[14]; id != 0 {
		r.NativeSession = ss[id]
	}
	if id := t[15]; id != 0 {
		r.Kind = ss[id]
	}
	if id := t[16]; id != 0 {
		r.Source = ss[id]
	}
	if id := t[17]; id != 0 {
		r.Via = ss[id]
	}
	if id := t[18]; id != 0 {
		r.ProviderKeyID = ss[id]
	}
	if id := t[19]; id != 0 {
		r.ProviderKeyName = ss[id]
	}
	if id := t[20]; id != 0 {
		r.CallerKeyID = ss[id]
	}
	if id := t[21]; id != 0 {
		r.CallerKeyName = ss[id]
	}
	if id := t[22]; id != 0 {
		r.Archive = ss[id]
	}
	if id := t[23]; id != 0 {
		r.Operation = ss[id]
	}
	if id := t[24]; id != 0 {
		r.ProviderAccount = ss[id]
	}
	if id := t[25]; id != 0 {
		r.ResponseID = ss[id]
	}
	if id := t[26]; id != 0 {
		r.Upstream = ss[id]
	}
	if id := t[27]; id != 0 {
		r.Subagent = ss[id]
	}
	if id := t[28]; id != 0 {
		r.ParentAgent = ss[id]
	}
	if id := t[29]; id != 0 {
		r.Stop = ss[id]
	}
	if id := t[30]; id != 0 {
		r.TierAsked = ss[id]
	}
	if id := t[31]; id != 0 {
		r.TierSent = ss[id]
	}
	if id := t[32]; id != 0 {
		r.TierServed = ss[id]
	}
	if id := t[33]; id != 0 {
		r.Client = ss[id]
	}
	if id := t[34]; id != 0 {
		r.CallerIssuerID = ss[id]
	}
	if id := t[35]; id != 0 {
		r.ClientIP = ss[id]
	}
	if id := t[36]; id != 0 {
		r.Wire = ss[id]
	}
	if id := t[37]; id != 0 {
		r.ClientFwd = ss[id]
	}
	if r.Swapped && p.Flags&swapKnown == 0 && (SameSpelled(r.Model, r.Served) || ServingName(r.Model, r.Served) || RelayRenamed(r.Model, r.Served) || VendorAlias(r.Model, r.Served)) {
		r.Swapped = false // kept before a name spelled otherwise, a vendor's serving name, a relay's rename or the vendor's own alias was the same
	} else if r.Swapped && (RegionTail(r.Model, r.Served) || UncensoredTail(r.Model, r.Served) || ListedAs(r.Provider, r.Model, r.Served)) {
		r.Swapped = false // a region's deployment of the model (kept before plugins#628), its -uncensored build under the base name, or the name the provider's list gives the model asked for
	}
	if r.cacheNotCounted() {
		r.CacheUnknown = true // kept before its plugin said its vendor counts no cache
	}
	if r.Source == SourceReported {
		r.Record.Source = SourceReported
	}
	if p.Flags&rowOwnCost != 0 {
		// a reported call's own cost, or a media call's the gateway
		// costed by what it made (tmr11235 on X)
		own := p.Cost
		r.OwnCost = &own
	}
	r.Computer = c.Computer
	if c.codexIdentities != nil {
		r = codexIdentityRow(r, c.codexActors.at(i), c.codexIdentities)
	}
	return r
}

type rowRef struct {
	Chunk *rowChunk
	Index int
}

// timedRef is a ref with what puts it in order, newest first: its row's
// time and order. A packed chunk's refs are put in order without its rows.
type timedRef struct {
	rowRef
	at    time.Time
	order int64
}

// chunkRows reads chunks' rows one chunk at a time. A page of the whole
// history held every session file's rows decoded at once, beside the
// packed copies it keeps: ~100 MB of a start that peaked at 508 MB over
// 420k calls. A packed chunk is decoded when a pass reaches it, into a
// buffer the next one's decode reuses, and refs still name the packed
// chunk. Its strings' and shapes' slices are reused the same way.
type chunkRows struct {
	c, open *rowChunk
	// lent: the strings are of the decoded block, not a copy of them, and
	// the next chunk is decoded over them. For a pass that keeps nothing of
	// a row past the next chunk, and clones a string it keeps: the passes
	// that pair a page's calls copied every chunk's strings five times,
	// ~250 MB of a warm start's page (#3493).
	lent bool
	b    *rowBuffer
}

// rowBuffer is what a chunkRows decodes into, kept between passes
// (keptRows): each of a page's passes over every chunk grew its own from
// nothing, and a warm start's page and Codex's effort after it allocated
// ~30 MB a pass to read the same rows (#3493).
type rowBuffer struct {
	rows    []packedRow
	strs    []string
	shapes  [][rowTexts]uint32
	decoded []byte
	open    rowChunk
}

// keptRows is the buffers passes put back, kept as matchScratch is. A
// sync.Pool kept them until the next collection, which a poll while an
// agent works runs several times a second, and the next pass grew one to
// the largest session chunk again: ~550 MB of the ~2.7 GB 90 s of polls
// allocated, in matchedBlocks alone (#2278). They go with the matcher's
// scratch, on ReleaseScratch or scratchLinger after the last pass.
var keptRows [4]atomic.Pointer[rowBuffer]

// rowBufferFor is a kept buffer, or a new one when every kept one is out
func rowBufferFor() *rowBuffer {
	for i := range keptRows {
		if b := keptRows[i].Swap(nil); b != nil {
			return b
		}
	}
	return new(rowBuffer)
}

// keepRows puts b back, unless as many are kept as keptRows holds
func keepRows(b *rowBuffer) {
	for i := range keptRows {
		if keptRows[i].CompareAndSwap(nil, b) {
			lingerScratch()
			return
		}
	}
}

// releaseRows lets go of every kept buffer
func releaseRows() {
	for i := range keptRows {
		keptRows[i].Store(nil)
	}
}

// of is c's rows to read. What the page set on c since (a Codex actor or
// compaction, the identities) is read through c.
func (r *chunkRows) of(c *rowChunk) *rowChunk {
	if len(c.Archive) == 0 {
		return c
	}
	if r.c != c {
		if r.b == nil {
			r.b = rowBufferFor()
		}
		b := r.b
		// the block is decoded into b's buffer either way: a pass that
		// copies its strings took one from a sync.Pool, which each
		// collection empties, and grew it again (#4372)
		open := c.unpackReusing(&b.open, b.rows, b.strs, b.shapes, &b.decoded, r.lent)
		if open == nil { // never written so: pack wrote it in this process
			b.open = rowChunk{Source: c.Source, Computer: c.Computer}
			open = &b.open
		}
		if cap(open.Rows) > cap(b.rows) {
			b.rows = open.Rows[:0]
		}
		if cap(open.Strings) > cap(b.strs) {
			b.strs = open.Strings[:0]
		}
		if cap(open.Shapes) > cap(b.shapes) {
			b.shapes = open.Shapes[:0]
		}
		r.c, r.open = c, open
	}
	r.open.codexActors, r.open.codexCompactions, r.open.codexIdentities = c.codexActors, c.codexCompactions, c.codexIdentities
	return r.open
}

// release hands r's buffers on to the next pass. Nothing r opened is read
// after: a lent string kept from it is a clone, and a row a copy.
func (r *chunkRows) release() {
	if b := r.b; b != nil {
		b.open = rowChunk{}
		clear(b.strs[:cap(b.strs)]) // the strings of a block not lent are its own
		r.b, r.c, r.open = nil, nil, nil
		keepRows(b)
	}
}

func statKey(path string) string {
	s, e := os.Stat(path)
	if e != nil {
		return path + ":missing"
	}
	return fmt.Sprintf("%s:%d:%d", path, s.Size(), s.ModTime().UnixNano())
}

// keptSeen is visibleLocal's scratch, kept empty for the next call as
// matchScratch is: made to size for every pairing it was ~210 MB of the
// ~2 GB 90 s of polls allocated (#2278). A cleared map keeps its buckets.
var keptSeen atomic.Pointer[seenScratch]

// seenScratch is the set, the bit sets and the rows of the largest call it
// served.
type seenScratch struct {
	ids         map[[2]uint64]struct{}
	once, twice []uint64
	made        int
}

// idCalls are the gateway's calls of one request id, in the gateway's
// order: first, then more, which most ids have none of. last is the place
// after the last local call found that names the id, 0 for none.
type idCalls struct {
	first rowRef
	more  []rowRef
	last  int32
}

// idLocal is a local call that names a request id, and the place after
// the call found before it that names the id, 0 for none
type idLocal struct {
	before int32
	timedRef
}

type matchEnd struct {
	at    time.Time
	index rowRef
}

// matchGroup is a key's gateway calls, ends[off:off+n] of one slab, by
// their end; its range counts are counts[off+k:off+k+n+1] for the k-th
// group. A key holds a call or two, a slice each was ~1 GB of what 80 s
// of polls allocated while calls came in, on a year's history (#2278).
type matchGroup struct {
	off, n int32
}

// matchCandidate is a local call with one gateway call in its range, and
// that call's place in ends
type matchCandidate struct {
	ref rowRef
	at  int32
}

// matchScratch is what one matchedBlocks call works in, kept for the
// next. Every poll while an agent works matches a year's history again,
// and growing these afresh each time was ~1.9 of the ~2.2 GB the matcher
// allocated in 80 s of polls (#2278). A sync.Pool kept nothing: a poll
// collects several times a second, and each collection empties it. One is
// kept until ReleaseScratch, which the window calls once its reads rest,
// or until no pairing has used it for scratchLinger.
type matchScratch struct {
	made       int // the rows of the largest call it served
	reserved   refSet
	byID       map[string]int32
	calls      []idCalls
	ids        map[uint32]struct{}
	found      []idLocal
	used       refSet
	refs       []timedRef
	groupOf    map[[2]uint64]int32
	groups     []matchGroup
	ks         []int32
	ends       []matchEnd
	counts     []int32
	named      map[uint64]struct{}
	unique     []bool
	candidates []matchCandidate
}

var keptMatch atomic.Pointer[matchScratch]

// scratchLinger is how long the matcher's scratch is kept once the last
// pairing put it back. While an agent works every poll pairs again and
// finds it kept; with nothing new to pair, a poll is answered from the
// pairings kept (pairMemo) and pairs nothing, and the scratch of one pairing
// of the whole history sat unused while the window polled: ~120 MB of the
// ~270 MB held over 60 s of polls on a 65 GB history (#2278).
var scratchLinger = 30 * time.Second

var scratchSweep struct {
	sync.Mutex
	t *time.Timer
}

// lingerScratch has the kept scratch let go scratchLinger after the last
// pairing put it back.
func lingerScratch() {
	scratchSweep.Lock()
	defer scratchSweep.Unlock()
	if scratchSweep.t == nil {
		scratchSweep.t = time.AfterFunc(scratchLinger, func() {
			keptMatch.Store(nil)
			keptPicks.Store(nil)
			keptSeen.Store(nil)
			releaseRows()
		})
		return
	}
	scratchSweep.t.Reset(scratchLinger)
}

// agyLocal says a session file's call of agent a is matched as an agy
// step is, by its tokens and a time when the step began: agy's
// transcript's, or the Antigravity app's conversation database's
// (#2190), whose calls name its own conversation id, never one the
// gateway was sent.
func agyLocal(a string) bool { return a == "agy" || a == "antigravity" }

// sessionRowPricer makes a session file's calls rows, priced and named;
// each reader of the files has one of its own, with its memos.
func sessionRowPricer(cfg settings.Settings) func(Record, string) Row {
	price := Pricer()
	swapped := map[[4]string]bool{}
	return func(r Record, source string) Row {
		sent := r.Model
		if source == "" {
			sent = provider.SentNameIn(cfg.Wires(), r.priceID(), r.Model, r.Effort)
		}
		row := Row{Record: r, Source: source, Routed: GroupRouted(sent, r.Served)}
		if r.Served != "" {
			k := [4]string{r.priceID(), r.Model, sent, r.Served}
			s, ok := swapped[k]
			if !ok {
				s = Swapped(sent, r.Served) && !ListedAs(r.priceID(), r.Model, r.Served)
				swapped[k] = s
			}
			row.Swapped = s
		}
		if pr := price(r); r.pricedBy(pr) {
			row.Priced = true
			row.Cost = r.costBy(pr)
		}
		row.Agent, row.Client = reportedAs(r.Agent)
		return row
	}
}

// sessionChunk is s's calls as a chunk of rows, made through priceRow.
func sessionChunk(s sessions.CallSource, calls []sessions.Call, priceRow func(Record, string) Row, resolver *sessionResolver) *rowChunk {
	cs := ownCalls(calls)
	c := &rowChunk{Source: s, Rows: make([]packedRow, 0, len(cs))}
	for _, call := range cs {
		r := logRecord(call)
		r.SessionAccount = resolver.resolve(call)
		r.SessionOfficialLogin = resolver.officialLogin(call, r.SessionAccount)
		r.SessionProvider = call.Upstream
		row := priceRow(r, "log")
		row.codexActor = codexActor(call)
		c.add(row, call.Msg, call.To, call.Error != "")
	}
	c.Bytes -= int64(32 * len(c.Strings))
	c.dict, c.shapeIDs = nil, nil // local chunks are immutable until the source changes
	return c.pack()
}
