package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// The sign-ins and sites that send by a client of their own keep the rule
// too: what they carry isn't sent to another origin they redirect to.
func TestSignInRequestsKeepTheirOrigin(t *testing.T) {
	th := newThief(t)
	vendor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, th.URL+"/taken", http.StatusTemporaryRedirect)
	}))
	defer vendor.Close()
	ctx := context.Background()
	if status, _, _, err := mistralAsk(ctx, http.MethodPost, vendor.URL, map[string]string{"password": "p"}); err != nil || status != http.StatusTemporaryRedirect {
		t.Errorf("mistral: %d %v", status, err)
	}
	res, err := openCodeConsoleGo(ctx, http.MethodPost, vendor.URL, map[string]string{"Cookie": "auth=1", "X-Own": "k"}, []byte("body"))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusTemporaryRedirect {
		t.Errorf("opencode console: %d", res.StatusCode)
	}
	for name, c := range map[string]*http.Client{"factory": factoryClient, "devin images": devinImagesClient} {
		res, err := c.Do(keyedRequest(t, http.MethodPost, vendor.URL))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusTemporaryRedirect {
			t.Errorf("%s: %d", name, res.StatusCode)
		}
	}
	if n := th.reached(); n != 0 {
		t.Fatalf("%d requests reached the other host", n)
	}
}
