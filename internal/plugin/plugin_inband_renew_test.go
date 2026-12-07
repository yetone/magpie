package plugin

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv"
)

// familyVendor spends a refresh token once, as WorkBuddy's does: the
// first exchange of r1 gives r2, and a token sent again revokes the whole
// sign-in, the tokens it gave since included (12153 "refresh token
// revoked"). hold, when set, keeps the first exchange from answering
// until it is closed; arrived says an exchange came.
type familyVendor struct {
	mu        sync.Mutex
	next      map[string]string // refresh token → the one it gives
	spent     map[string]bool
	revoked   bool
	exchanges []string
	auths     []string // each request's Authorization
	refused   int      // requests answered 401
	hold      chan struct{}
	arrived   chan struct{}
}

func newFamilyVendor(t *testing.T) *familyVendor {
	t.Helper()
	v := &familyVendor{next: map[string]string{"r1": "r2", "r2": "r3"}, spent: map[string]bool{}, arrived: make(chan struct{}, 8)}
	tokens := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		tok := string(b)
		v.mu.Lock()
		v.exchanges = append(v.exchanges, tok)
		first := len(v.exchanges) == 1
		if v.spent[tok] {
			v.revoked = true
		}
		v.spent[tok] = true
		v.mu.Unlock()
		v.arrived <- struct{}{}
		if first && v.hold != nil {
			<-v.hold
		}
		v.mu.Lock()
		next, ok := v.next[tok]
		revoked := v.revoked
		v.mu.Unlock()
		if !ok || revoked {
			w.WriteHeader(401)
			io.WriteString(w, `{"error":"invalid_grant: refresh token revoked"}`)
			return
		}
		fmt.Fprintf(w, `{"access":"a-%s","refresh":%q}`, next, next)
	}))
	t.Cleanup(tokens.Close)
	api := testenv.FakeVendor(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v.mu.Lock()
		got := r.Header.Get("Authorization")
		v.auths = append(v.auths, got)
		bad := v.revoked || got == "Bearer a-old"
		if bad {
			v.refused++
		}
		v.mu.Unlock()
		if bad {
			w.WriteHeader(401)
			return
		}
		io.WriteString(w, "ok")
	}))
	t.Cleanup(api.Close)
	t.Setenv("RACE_TOKEN_URL", tokens.URL)
	return v
}

func (v *familyVendor) state() (exchanges, auths []string, revoked bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	return append([]string(nil), v.exchanges...), append([]string(nil), v.auths...), v.revoked
}

// inbandAccount adds the in-band plugin and an account whose token is due.
func inbandAccount(t *testing.T, ctx context.Context) string {
	t.Helper()
	abs, _ := filepath.Abs("testdata/inbandrace/index.js")
	if _, err := Add(ctx, abs); err != nil {
		t.Fatal(err)
	}
	soon := time.Now().Add(time.Minute).UnixMilli()
	k, err := Import(ctx, "inbandco", map[string]any{"type": "oauth", "refresh": "r1", "access": "a-old", "expires": soon, "accountId": "me@inband"})
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func inbandSend(ctx context.Context, account string) error {
	res, err := Fetch(ctx, FetchRequest{Provider: "inbandco", Account: account, Model: "inband-1", NPM: "@ai-sdk/openai-compatible",
		URL: os.Getenv("FAKE_BASE") + "/chat/completions", Method: "POST", Body: []byte(`{}`)})
	if err != nil {
		return err
	}
	io.ReadAll(res.Body)
	return res.Body.Close()
}

// A host that saved a renewed sign-in and then had plugin-auth.json
// refused for a moment (a scanner holding it on Windows) read back the
// sign-ins from before its own write: the plugin was handed the spent
// refresh token and spent it again, and the vendor revoked the sign-in.
// What the host wrote is what it reads while the file is refused.
func TestRefusedReadAfterOwnWriteIsNotTheSpentToken(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a file mode that refuses reads")
	}
	sandbox(t)
	t.Setenv("INBAND_NO_MEMO", "1")
	v := newFamilyVendor(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	key := inbandAccount(t, ctx)
	if err := inbandSend(ctx, key); err != nil {
		t.Fatal(err)
	}
	if a := raceStored(key); a["refresh"] != "r2" {
		t.Fatalf("the first request's renewal kept %v", a)
	}
	if err := os.Chmod(AuthPath(), 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(AuthPath(), 0o600) })
	// the second request may fail while the file is refused; what
	// matters is that r1 is not sent again
	inbandSend(ctx, key)
	os.Chmod(AuthPath(), 0o600)

	exchanges, auths, revoked := v.state()
	if len(exchanges) != 1 || revoked {
		t.Errorf("exchanges = %v, revoked %v: want r1 once", exchanges, revoked)
	}
	for _, a := range auths {
		if a != "Bearer a-r2" {
			t.Errorf("requests went with %v, want the renewed token", auths)
			break
		}
	}
}
