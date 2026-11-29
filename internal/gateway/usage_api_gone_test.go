package gateway

import (
	"context"
	"net/http/httptest"
	"testing"
)

// x_iucai on X (v0.1.5052): asks of the requests whose readers had gone
// went on to read the ledger and wait to pair it, thousands at once. One
// whose reader has gone reads nothing and is answered nothing.
func TestGoneUsageReaderReadsNothing(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	h := lanGuard(New().Handler())
	for _, path := range []string{
		"/v1/magpie/usage/requests?period=all",
		"/v1/magpie/usage/requests?cursor=start",
	} {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		r := httptest.NewRequest("GET", path, nil).WithContext(ctx)
		r.RemoteAddr = "127.0.0.1:5000"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Body.Len() != 0 {
			t.Errorf("%s for a reader gone: %d %s", path, w.Code, w.Body.String())
		}
	}
}
