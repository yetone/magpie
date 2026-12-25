package netproxy

import (
	"net/http"
	"net/http/httptrace"
	"slices"
	"sync"
)

// A transport puts every request to a host on its one HTTP/2 connection
// until the vendor's limit of streams, a hundred or more. What the vendor
// lets a connection send before it says more may come (RFC 9113 5.2) is
// for the whole connection, often 64KB a round trip, so the bodies going
// up at once share it: dozens of agents at it, each with a conversation of
// 500KB, took 38s at the median to send what a connection of its own took
// under a second for, and a third of the tries ended "no first token"
// before their vendor had them whole (cxzlw on Discord, OpenRouter and
// DeepSeek). HTTP/1.1 has none of it: a request there has a connection to
// itself.
//
// So a large body goes on a connection no other large one is going up on:
// the first lane free of them, each lane a transport with connections of
// its own, dialled when first needed and dropped once idle as any other.
// Replies share a connection as before, and so does one request after
// another.

const (
	// laneBody is the least body that counts as an upload: a connection's
	// first window, which a vendor gives before it has said anything
	laneBody = 64 << 10
	// laneMost is how many lanes a host has at most; past it uploads
	// share, the least taken lane first
	laneMost = 64
)

// laneKey is what lanes are counted for: a host by a route.
type laneKey struct {
	route route
	host  string
}

// lane is r with the lane req goes on (route.lane), 0 for the transport
// r had without any. sent, when not nil, is called once req's body is
// up, or will not be.
func (d *dispatch) lane(r route, req *http.Request) (_ route, sent func()) {
	if r.h1 || req.URL == nil || req.URL.Scheme != "https" || req.Body == nil || req.Body == http.NoBody {
		return r, nil
	}
	k := laneKey{r, req.URL.Host}
	d.mu.Lock()
	defer d.mu.Unlock()
	up := d.up[k]
	free := slices.Index(up, 0)
	if req.ContentLength >= 0 && req.ContentLength < laneBody {
		// a small one goes beside no upload where there is such a lane,
		// and is no reason to dial one
		r.lane = max(free, 0)
		return r, nil
	}
	switch {
	case free >= 0:
		r.lane = free
	case len(up) < laneMost:
		r.lane = len(up)
		up = append(up, 0)
	default:
		r.lane = slices.Index(up, slices.Min(up))
	}
	up[r.lane]++
	if d.up == nil {
		d.up = map[laneKey][]int{}
	}
	d.up[k] = up
	n := r.lane
	return r, sync.OnceFunc(func() {
		d.mu.Lock()
		defer d.mu.Unlock()
		up := d.up[k]
		up[n]--
		if slices.Max(up) == 0 {
			delete(d.up, k) // none going up: the next is on the first
		}
	})
}

// tellSent has req call sent once its body is written. One that failed to
// be is the transport's to send again, and ends with the round trip.
func tellSent(req *http.Request, sent func()) *http.Request {
	return req.WithContext(httptrace.WithClientTrace(req.Context(), &httptrace.ClientTrace{
		WroteRequest: func(i httptrace.WroteRequestInfo) {
			if i.Err == nil {
				sent()
			}
		},
	}))
}
