package gateway

import "github.com/yetone/magpie/internal/textkeep"

// keepText is p's first callBodyLimit bytes as a call keeps them (Call.in),
// and whether that cut it. Nothing of p is held: a request's buffer goes
// with its request.
func keepText(p []byte) (*textkeep.Text, bool) {
	return textkeep.Keep(p[:min(len(p), callBodyLimit)]), len(p) > callBodyLimit
}

// requestBody is the call's request as Recent calls shows it.
func (c *Call) requestBody() string {
	if c.RequestBody != "" {
		return c.RequestBody
	}
	return c.in.String()
}

// packBodies is how the ring keeps c's bodies: in and out, compressed, and
// what the ring's other calls say too once. withBody gives them back.
func (c *Call) packBodies() {
	if c.RequestBody != "" {
		c.in = textkeep.KeepString(c.RequestBody)
	}
	if c.ResponseBody != "" {
		c.out = textkeep.KeepString(c.ResponseBody)
	}
	c.RequestBody, c.ResponseBody = "", ""
}

// withBody is c, out of the ring, with its bodies whole.
func (c Call) withBody() Call {
	c.RequestBody = c.requestBody()
	if c.ResponseBody == "" {
		c.ResponseBody = c.out.String()
	}
	c.in, c.out = nil, nil
	return c
}
