package netguard

import "sync/atomic"

var hold atomic.Pointer[func(addr string) error]

// Hold keeps this process's own connections where refuse says: an address
// (a host:port, or a host about to be looked up) it answers an error for
// is not dialled and that error is what its caller gets. Nothing in magpie
// calls it. testenv.Offline does, so no test reaches a vendor: a
// transport's dialer can be swapped in http.DefaultTransport only for the
// transports cloned from it afterwards, and the gateway's to the vendors
// aren't, nor is one a package makes as it loads (#11244). It returns the
// function that puts back what was there.
func Hold(refuse func(addr string) error) (undo func()) {
	was := hold.Load()
	if refuse == nil {
		hold.Store(nil)
	} else {
		hold.Store(&refuse)
	}
	return func() { hold.Store(was) }
}

// Held is what Hold refuses addr with, nil for an address it lets by and
// whenever nothing is held.
func Held(addr string) error {
	if f := hold.Load(); f != nil {
		return (*f)(addr)
	}
	return nil
}
