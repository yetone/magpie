package gateway

// Show request content (llxth1 on X): the Routing page showed what the
// last requests said — the context window card's text and reply, and the
// Request and response of the last 40 calls, which the Gateway page's
// Recent calls show too. With Settings › Privacy & Security's Show request content
// off (settings' HideRequestText) magpie keeps none of it in memory: the
// trace keeps no request's body for its text (keepBody), the Recent-calls
// ring keeps a call's metadata and headers but not its bodies (record),
// and what was kept before the switch went off goes at the next request or
// read. The request archive is its own switch and does as it did.
//
// The disk had some of it all the same, in what a vendor said when it
// refused a request: those words are left out there too, of the usage
// ledger, the route history, the rests and notices, the image
// descriptions and app.log (kept_words.go, #12086).
//
// In gateway mode (magpie web serving other computers' agents) it is off
// unless the user turned it on themselves (settings' ShowRequestText;
// TuChuan9527 on X): the people sending requests through a shared gateway
// didn't agree to its admin reading their prompts, and the default left
// every one of them on the Gateway and Routing pages.

import (
	"sync/atomic"

	"github.com/yetone/magpie/internal/settings"
)

// InGatewayMode says whether this magpie's page is in gateway mode; set
// by the page's package (gui), which decides it. nil: never.
var InGatewayMode atomic.Pointer[func() bool]

// HidesRequestText reports whether Show request content is off: turned
// off, or in gateway mode and not turned on. A settings file that can't
// be read is unknown, and hides it: a privacy switch the user turned off
// isn't taken for on.
func HidesRequestText() bool {
	s, err := settings.RefChecked()
	if err != nil || s.HideRequestText {
		return true
	}
	if s.ShowRequestText {
		return false
	}
	f := InGatewayMode.Load()
	return f != nil && (*f)()
}

// dropBodies lets go of every request body the trace keeps for its text,
// and of the pictures they held.
func (t *trace) dropBodies() {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, b := range t.bodies {
		letGoImages(b.images)
	}
	clear(t.bodies)
	t.bodies = nil
}

// withoutText is c without what its request and reply said.
func withoutText(c Call) Call {
	c.RequestBody, c.ResponseBody, c.in, c.out = "", "", nil, nil
	c.RequestTruncated, c.ResponseTruncated = false, false
	c.maskIn = nil
	c.told.forget()
	c.told = nil
	return c
}

// forgetRingText takes the bodies out of every call in the Recent-calls
// ring; s.mu is held.
func (s *Server) forgetRingText() {
	for i := range s.recent {
		s.recent[i] = withoutText(s.recent[i])
	}
}

// forgetRequestText lets go of every request's content magpie keeps in
// memory: the trace's bodies and the ring's.
func (s *Server) forgetRequestText() {
	s.trace.dropBodies()
	s.mu.Lock()
	s.forgetRingText()
	s.mu.Unlock()
}
