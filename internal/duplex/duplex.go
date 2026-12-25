// Package duplex passes a request on through a reverse proxy whose service
// may start to answer before the request has been read to its end.
package duplex

import (
	"net/http"
	"net/http/httputil"
)

// Serve is p.ServeHTTP(rw, r) for a reply that starts while r's body is
// still being read.
//
// net/http's HTTP/1 server reads what is left of a request's body and
// closes it when the reply's headers go out. p's transport may not be done
// with that body: once it has written the last byte to the service it
// reads the body once more, for its end. A service that answered in
// between got its connection closed under it, and the client lost the rest
// of the stream after the first event (#6370); one that answers before it
// has the whole body never got the rest of it. Full duplex leaves the body
// to the transport.
//
// A body nobody read to its end is closed here, while its request is still
// being served. Left to the server, with full duplex on, its end starts a
// second read of the connection beside the one for the next request, and
// that request is cancelled. Closing it reads no more than the server
// itself would have.
func Serve(p *httputil.ReverseProxy, rw http.ResponseWriter, r *http.Request) {
	// not supported: HTTP/2 (always full duplex), a test's recorder
	_ = http.NewResponseController(rw).EnableFullDuplex()
	p.ServeHTTP(rw, r)
	if r.Body != nil {
		r.Body.Close()
	}
}
