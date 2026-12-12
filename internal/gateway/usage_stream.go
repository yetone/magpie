package gateway

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/internal/usageapi"
)

// The usage stream (#6060, LoneFireBlossom's dashboard): GET
// /v1/magpie/usage/requests?cursor= with Accept: text/event-stream (or
// stream=1) is the request feed (usageFeed) as server-sent events, so a
// reader is told each row once it is in the ledger rather than polling for
// it. A row the route events never tell, a request magpie turned away
// itself (a 404 for a model it doesn't know), arrives as soon as it is
// written, not at the next heartbeat.
//
// Each event "rows" is one read of the feed, the same JSON as a ?cursor=
// read (rows to upsert, ids deleted, next_cursor, has_more), with its
// next_cursor as the event's id: a reader that reconnects with
// Last-Event-ID goes on from there. An idle stream is sent "heartbeat"
// each routeEventsBeat, and the feed is read again then too, for the rows
// agents' session files bring, which no write wakes. A cursor the feed
// refuses is answered as a ?cursor= read is, before the stream starts, and
// as an event "reset" with the same error after.
//
// It is told as the feed is (usageRequests' rules, then usageFeed's: a
// held key its own calls alone), and it ends as the route events do: when
// the reader goes, when the gateway stops serving, when the key it came
// with is turned off and when magpie stops being shared with a reader on
// another machine.

// usageStreamGap is the least time between two reads of the feed a
// stream makes when woken: a burst of calls is read together, not one
// read for each. A var for the tests.
var usageStreamGap = 200 * time.Millisecond

// wantsUsageStream: r asks for the requests as a stream of events.
func wantsUsageStream(r *http.Request) bool {
	switch r.URL.Query().Get("stream") {
	case "1", "true":
		return true
	}
	for _, a := range strings.Split(r.Header.Get("Accept"), ",") {
		if mt, _, _ := strings.Cut(strings.TrimSpace(a), ";"); strings.EqualFold(strings.TrimSpace(mt), "text/event-stream") {
			return true
		}
	}
	return false
}

func (s *Server) usageStream(w http.ResponseWriter, r *http.Request, cursor string, f usage.Filter, limit int, who access.Identity) {
	if id := r.Header.Get("Last-Event-ID"); id != "" {
		cursor = id
	}
	if cursor == "" {
		cursor = usage.FeedNow // a stream of what comes from now on
	}
	key := ""
	if heldKey(who) {
		key = who.KeyID
		f.CallerKey = key
	}
	still := newStreamCheck(r)
	beat := time.NewTicker(routeEventsBeat)
	defer beat.Stop()
	out := newEventsOut(w)
	defer out.end()
	var read time.Time
	for {
		// taken before the read: a row written while it reads wakes the
		// wait after it
		wake := usage.Appended()
		read = time.Now()
		page, err := usageapi.FeedContext(r.Context(), cursor, f, limit, key)
		if r.Context().Err() != nil {
			return
		}
		var fe *usage.FeedError
		switch {
		case errors.As(err, &fe) && out.started:
			out.event("reset", "", map[string]any{"error": map[string]any{"message": fe.Message, "type": "invalid_request_error", "code": fe.Code}})
			out.flush()
			return
		case err != nil && !out.started:
			s.usageFeedRefused(w, r, err)
			return
		case err != nil:
			// busy, or the journal not kept this once: read again at the
			// next wake or heartbeat
		default:
			if !out.start() {
				return
			}
			if len(page.Rows) > 0 || len(page.Deleted) > 0 {
				if !still.ok() {
					return
				}
				for i := range page.Rows {
					page.Rows[i].ClientIP, page.Rows[i].ClientFwd = "", ""
				}
				if !out.event("rows", page.NextCursor, page) || !out.flush() {
					return
				}
			}
			cursor = page.NextCursor
			if page.HasMore {
				continue
			}
		}
		select {
		case <-r.Context().Done():
			return
		case <-s.streamsEnding():
			return
		case <-wake:
			if gap := usageStreamGap - time.Since(read); gap > 0 {
				select {
				case <-r.Context().Done():
					return
				case <-s.streamsEnding():
					return
				case <-time.After(gap):
				}
			}
		case <-beat.C:
			if !still.now() || out.started && (!out.event("heartbeat", "", struct{}{}) || !out.flush()) {
				return
			}
		}
	}
}
