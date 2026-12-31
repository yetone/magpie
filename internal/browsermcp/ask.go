package browsermcp

import (
	"bytes"
	"context"
	"crypto/rand"
	"net/http"
	"time"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/mcprelay"
)

// with is how magpie itself relays to base: over net/http, with the key
// base may be sent (agent.ClientKeyAt).
func with(base string) mcprelay.With {
	return mcprelay.With{
		Base: base, Key: agent.ClientKeyAt,
		Ask:    func(timeout time.Duration) mcprelay.Ask { return askWith(&http.Client{Timeout: timeout}) },
		Random: func(b []byte) error { _, err := rand.Read(b); return err },
	}
}

// askWith sends a relay's messages with c.
func askWith(c *http.Client) mcprelay.Ask {
	return func(ctx context.Context, url string, header map[string]string, body []byte) (*mcprelay.Reply, error) {
		r, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		for k, v := range header {
			r.Header.Set(k, v)
		}
		resp, err := c.Do(r)
		if err != nil {
			return nil, err
		}
		return &mcprelay.Reply{Status: resp.StatusCode, Length: resp.ContentLength, Type: resp.Header.Get("Content-Type"),
			Session: resp.Header.Get(mcprelay.SessionHeader), Body: resp.Body}, nil
	}
}
