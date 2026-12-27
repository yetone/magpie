package chatpush

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A push service that redirects to another origin gets no second request:
// the notice and the key it is sent with stay with the service the user set.
func TestAPushStaysAtItsService(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("%s %s reached the other host", r.Method, r.URL)
	}))
	defer other.Close()
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
	}))
	defer service.Close()
	res, err := client.Post(service.URL, "application/json", strings.NewReader(`{"device_key":"k"}`))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusTemporaryRedirect {
		t.Fatalf("%d", res.StatusCode)
	}
}
