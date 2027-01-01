package gateway

import (
	"hash/maphash"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/yetone/magpie/internal/provider"
)

// bodyFacts is what the readers of a request's conversation that only
// read it take from it: the turn count (turnOf), the folder its agent
// works in and whether that is a git repository, as the text says
// (dirOf, tellWorkPlace), and whether it is the agent compacting its
// conversation (compacting), naming it (titling), or going on from the
// summary of one it compacted (compactedAt), and what the user said last
// (gatewayQuery, for the gateway hooks). A body that doesn't parse says
// none of them.
type bodyFacts struct {
	turn     int
	within   bool
	dir, git string
	compact  bool
	title    bool
	summary  bool
	summed   uint64 // which one (summedOf)
	asked    string // what the user said last
	wordy    bool   // more than is kept: asked is left empty
}

// factsAsked is how long a user's words kept as asked may be. The facts
// are kept, a conversation's and a body's; the words are the agent's to
// send, a pasted log as well.
const factsAsked = 16 << 10

// askedKept is q, what the user said last, as the facts keep it: their
// own copy, or that there was more of it than they keep.
func askedKept(q string) (asked string, wordy bool) {
	if len(q) > factsAsked {
		return "", true
	}
	return strings.Clone(q), false
}

// factsOf is bodyFacts of body, read in protocol proto. Each of its
// readers parsed the whole conversation, every message and tool output
// decoded into strings of its own, one just after the other: a 2 MB
// conversation was decoded twice over on every request for a number and
// a folder (yg6888 on X: ~1 GB).
//
// For a body being served (holdBody), the facts are kept while the body
// is held, so it is parsed for them once: they are a few words, kept
// whole, where keeping the parse itself would keep a copy of the
// conversation for the request's life.
func factsOf(proto provider.Protocol, body []byte) bodyFacts {
	if len(body) < validMemoMin {
		return shortFactsOf(proto, body)
	}
	key := unsafe.SliceData(body)
	heldBodies.Lock()
	e, ok := heldBodies.facts[key]
	heldBodies.Unlock()
	if ok && e.n == len(body) && e.proto == proto {
		return e.facts
	}
	f := readFacts(proto, body)
	heldBodies.Lock()
	defer heldBodies.Unlock()
	// only while body is held, whole: one released may be freed, and its
	// memory given to another body that would read as this one. A body
	// read in two protocols keeps the last.
	if l := heldBodies.list.Load(); l != nil {
		for _, b := range *l {
			if unsafe.SliceData(b) == key && len(b) == len(body) {
				if heldBodies.facts == nil {
					heldBodies.facts = map[*byte]heldFacts{}
				}
				heldBodies.facts[key] = heldFacts{n: len(body), proto: proto, facts: f}
				break
			}
		}
	}
	return f
}

// shortFacts is the last short bodies' bodyFacts, each body known by its
// length and a hash under parsedSeed. A body under validMemoMin is never
// held, so it was parsed again for each reader: three times for every
// request a short conversation makes (a 25 KB one: ~51 KB and two parses
// a request more than one).
var shortFacts struct {
	sync.Mutex
	ring [16]shortFactsEntry
	next int
}

type shortFactsEntry struct {
	n     int
	sum   uint64
	proto provider.Protocol
	f     bodyFacts
}

// shortFactsOf is factsOf for a body too short to be held: one under
// parsedMemoMin is parsed again sooner than it is summed.
func shortFactsOf(proto provider.Protocol, body []byte) bodyFacts {
	if len(body) < parsedMemoMin {
		return readFacts(proto, body)
	}
	n, sum := len(body), maphash.Bytes(parsedSeed, body)
	same := func(e shortFactsEntry) bool { return e.n == n && e.sum == sum && e.proto == proto }
	shortFacts.Lock()
	if i := slices.IndexFunc(shortFacts.ring[:], same); i >= 0 {
		f := shortFacts.ring[i].f
		shortFacts.Unlock()
		return f
	}
	shortFacts.Unlock()
	f := readFacts(proto, body)
	shortFacts.Lock()
	if !slices.ContainsFunc(shortFacts.ring[:], same) {
		shortFacts.ring[shortFacts.next] = shortFactsEntry{n: n, sum: sum, proto: proto, f: f}
		shortFacts.next = (shortFacts.next + 1) % len(shortFacts.ring)
	}
	shortFacts.Unlock()
	return f
}

// readFacts parses body for its bodyFacts.
func readFacts(proto provider.Protocol, body []byte) bodyFacts {
	if f := factsParsed.Load(); f != nil {
		(*f)(body)
	}
	if f, ok := factsSoFar(proto, body); ok {
		return f
	}
	return wholeFacts(proto, body)
}

// wholeFacts is readFacts of every message of body.
func wholeFacts(proto provider.Protocol, body []byte) bodyFacts {
	req, err := parseIn(proto, body, true)
	if err != nil {
		return bodyFacts{}
	}
	var f bodyFacts
	f.turn, f.within = turnIn(req)
	f.dir, f.git = workPlace(req)
	f.dir = strings.Clone(f.dir)
	f.git = strings.Clone(f.git)
	f.compact = compacting(req)
	f.title = titling(req)
	f.summed = summedOf(req)
	f.summary = f.summed != 0
	f.asked, f.wordy = askedKept(gatewayQuery(req))
	return f
}

// heldFacts is a held body's bodyFacts (factsOf).
type heldFacts struct {
	n     int
	proto provider.Protocol
	facts bodyFacts
}

// factsParsed, when set (tests), is told of each body readFacts parses.
var factsParsed atomic.Pointer[func(body []byte)]

// parsedFacts is what the readers that parse a client's whole request for
// one answer each take from it: whether its last user message holds a
// video (hasCurrentVideo), whether it offers web search (searchAsked), its
// size in tokens as estimated (roomy) and, for the gateway hooks
// (gatewayHooks), its work folder and the user's last words. ok is
// whether the body parsed at all.
//
// Only the size needs the whole conversation read (estimate counts the
// assistant's words and the tools' outputs). The rest is read from a
// parse for facts (parseIn), which leaves those out and decodes no string
// it can share: the video, search and hooks readers each parsed it all,
// and as a hook gives back a body of its own they seldom found the
// last one's, 6.7 of the 118.7 GB a user's gateway allocated in 12.7
// hours.
type parsedFacts struct {
	ok, video, search bool
	scoped            bool // the search is held to some sites
	tokens            int
	sized             bool // tokens were read
	hooked            bool // cwd and query were read
	cwd, query        string
}

// parsedEntry is a body's parsedFacts in parsedMemo, the body known by its
// length and a hash under a seed of this process's own.
type parsedEntry struct {
	n     int
	sum   uint64
	proto provider.Protocol
	f     parsedFacts
}

// parsedMemo is the last bodies' parsedFacts. Each of those readers
// parsed the whole conversation again, every message and tool output
// decoded into strings of its own, one after the other on the same body:
// a third of the memory a user's gateway allocated parsing requests, 9.5
// of 110 GB in 10 hours, went to them. A few words are kept of each, not
// the parse.
var parsedMemo struct {
	sync.Mutex
	ring [16]parsedEntry
	next int
}

// parsedMemoMin is the shortest body parsedMemo keeps: one shorter is
// parsed again sooner than it is summed.
const parsedMemoMin = 4 << 10

var parsedSeed = maphash.MakeSeed()

func isFile(p Part) bool { return p.Kind == File }

// parsedRead, when set (tests), is told of each body parsedOf parses, and
// whether it was parsed whole (sized).
var parsedRead atomic.Pointer[func(body []byte, sized bool)]

// parsedOf is body's parsedFacts in protocol proto, parsed once for all
// of their readers; hooked asks for cwd and query too, sized for tokens.
func parsedOf(proto provider.Protocol, body []byte, hooked, sized bool) parsedFacts {
	if len(body) < parsedMemoMin {
		return readParsed(proto, body, hooked, sized)
	}
	n, sum := len(body), maphash.Bytes(parsedSeed, body)
	same := func(e parsedEntry) bool { return e.n == n && e.sum == sum && e.proto == proto }
	parsedMemo.Lock()
	if i := slices.IndexFunc(parsedMemo.ring[:], same); i >= 0 && (parsedMemo.ring[i].f.hooked || !hooked) && (parsedMemo.ring[i].f.sized || !sized) {
		f := parsedMemo.ring[i].f
		parsedMemo.Unlock()
		return f
	}
	parsedMemo.Unlock()
	f := readParsed(proto, body, hooked, sized)
	parsedMemo.Lock()
	if i := slices.IndexFunc(parsedMemo.ring[:], same); i >= 0 {
		// what an earlier read had and this one didn't ask for stays
		if had := parsedMemo.ring[i].f; had.ok && f.ok {
			if had.sized && !f.sized {
				f.tokens, f.sized = had.tokens, true
			}
			if had.hooked && !f.hooked {
				f.cwd, f.query, f.hooked = had.cwd, had.query, true
			}
		}
		parsedMemo.ring[i].f = f
	} else {
		parsedMemo.ring[parsedMemo.next] = parsedEntry{n: n, sum: sum, proto: proto, f: f}
		parsedMemo.next = (parsedMemo.next + 1) % len(parsedMemo.ring)
	}
	parsedMemo.Unlock()
	return f
}

// readParsed parses body for its parsedFacts.
func readParsed(proto provider.Protocol, body []byte, hooked, sized bool) parsedFacts {
	if f := parsedRead.Load(); f != nil {
		(*f)(body, sized)
	}
	req, err := parseIn(proto, body, !sized)
	if err != nil {
		return parsedFacts{}
	}
	if !sized && slices.ContainsFunc(req.Messages, func(m Message) bool { return slices.ContainsFunc(m.Parts, isFile) }) {
		// a parse for facts keeps a file but not its media type, which
		// says whether it is a video: one with a file is parsed whole
		if f := parsedRead.Load(); f != nil {
			(*f)(body, true)
		}
		if req, err = parse(proto, body); err != nil {
			return parsedFacts{}
		}
		sized = true
	}
	f := parsedFacts{ok: true, video: currentVideo(req), search: req.WebSearch, scoped: req.WebSearchScoped, sized: sized, hooked: hooked}
	if sized {
		f.tokens = estimate(req)
	}
	if hooked {
		// kept past the parse: their own, not a view of the body
		f.cwd = strings.Clone(workDir(req))
		f.query = strings.Clone(gatewayQuery(req))
	}
	return f
}
