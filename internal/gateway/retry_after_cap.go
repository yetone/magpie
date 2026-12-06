package gateway

import (
	"net/http"
	"strconv"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// retryCapped bounds the Retry-After an agent is told, when Settings'
// RetryAfterCap is set (#5371, tlerbao): a plan's quota running out rests
// its account inside magpie until the plan's reset, hours away, and that
// horizon went to the agent as its wait. An agent with its own fallback
// chain (OpenCode clamps one wait at 900s and asks the same model three
// times) then sat about 45 minutes before it moved on.
//
// It is the one place every answer leaves the gateway: magpie's own
// turn-aways, a vendor's Retry-After passed on (keepRetry) and the
// limits' 429s alike. What magpie reads to rest an account (the held
// try's header, restAfter) is read before here, so the account rests
// exactly as long either way. Unset, nothing changes.
//
// A 429 still told to wait past farWait after that is said again so the
// agent ends its turn instead (far_reset.go): its body is held until the
// handler returns and written then, in the client's protocol (the path's).
func retryCapped(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c := &retryCapWriter{ResponseWriter: w, proto: protoOfPath(r.URL.Path)}
		next.ServeHTTP(c, r)
		c.endFar()
	})
}

type retryCapWriter struct {
	http.ResponseWriter
	wrote bool
	proto provider.Protocol
	// a far 429 being held: its status, wait and body so far
	far     bool
	farCode int
	wait    time.Duration
	at      time.Time
	body    []byte
}

func (c *retryCapWriter) WriteHeader(code int) {
	if !c.wrote {
		c.wrote = true
		if code >= 400 {
			now := time.Now()
			h := c.ResponseWriter.Header()
			capRetryAfter(h, now)
			if wait, far := farReset(h, now); far && code == http.StatusTooManyRequests {
				c.far, c.farCode, c.wait, c.at = true, code, wait, now
				return
			}
		}
	}
	c.ResponseWriter.WriteHeader(code)
}

func (c *retryCapWriter) Write(b []byte) (int, error) {
	if !c.wrote {
		c.wrote = true // an implicit 200
	}
	if c.far {
		if len(c.body)+len(b) <= farBodyMost {
			c.body = append(c.body, b...)
			return len(b), nil
		}
		// too long to be an error object: as it was
		c.far = false
		c.ResponseWriter.Header().Set("X-Should-Retry", "false")
		c.ResponseWriter.WriteHeader(c.farCode)
		if _, err := c.ResponseWriter.Write(c.body); err != nil {
			return 0, err
		}
		c.body = nil
	}
	return c.ResponseWriter.Write(b)
}

// endFar writes a held far 429, said so the agent ends its turn.
func (c *retryCapWriter) endFar() {
	if !c.far {
		return
	}
	c.far = false
	h := c.ResponseWriter.Header()
	b := endTurnSaid(c.proto, h, c.body, c.wait, c.at)
	h.Del("Content-Length")
	c.ResponseWriter.WriteHeader(c.farCode)
	_, _ = c.ResponseWriter.Write(b)
}

func (c *retryCapWriter) Flush() {
	if c.far {
		return // written whole once the handler returns
	}
	_ = http.NewResponseController(c.ResponseWriter).Flush()
}

// Unwrap lets http.ResponseController and the websocket's Accept reach
// the connection's own writer (deadlines, Hijack).
func (c *retryCapWriter) Unwrap() http.ResponseWriter { return c.ResponseWriter }

// capRetryAfter writes h's Retry-After, in seconds or as a date, and its
// retry-after-ms down to RetryAfterCap when they say to wait longer. A
// shorter one, or none, is left as it is: the cap is never a floor.
// retry-after-ms is passed on with a vendor's refusal (keepRetry), and
// OpenCode and OpenAI's and Anthropic's SDKs read it before Retry-After.
func capRetryAfter(h http.Header, now time.Time) {
	v, ms := h.Get("Retry-After"), h.Get("Retry-After-Ms")
	if v == "" && ms == "" {
		return
	}
	most := settings.Shared().RetryAfterCap
	if most == nil || *most <= 0 {
		return
	}
	if n, err := strconv.ParseFloat(ms, 64); err == nil && n > float64(*most)*1000 {
		h.Set("Retry-After-Ms", strconv.Itoa(*most*1000))
	}
	var wait time.Duration
	if n, err := strconv.ParseFloat(v, 64); err == nil {
		wait = time.Duration(n * float64(time.Second))
	} else if t, err := http.ParseTime(v); err == nil {
		wait = t.Sub(now)
	} else {
		return
	}
	if wait > time.Duration(*most)*time.Second {
		h.Set("Retry-After", strconv.Itoa(*most))
	}
}
