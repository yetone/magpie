package plugin

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv"
)

// The moved sign-in's tokens: long enough to be listed (minMovedToken).
const (
	movedRefresh = "rt-moved-0123456789abcdefghijklmnop"
	movedAccess  = "at-moved-0123456789abcdefghijklmnop"
)

// movedVendor is a vendor of testdata/movedmem: it spends a refresh token
// once, and holds each request's /hold while hold is open.
type movedVendor struct {
	mu        sync.Mutex
	exchanges []string // the refresh tokens sent
	auths     []string // each request's Authorization
	hold      chan struct{}
	held      chan struct{}
}

func newMovedVendor(t *testing.T) *movedVendor {
	t.Helper()
	v := &movedVendor{held: make(chan struct{}, 8)}
	tokens := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rt := r.Header.Get("X-Refresh-Token")
		v.mu.Lock()
		v.exchanges = append(v.exchanges, rt)
		v.mu.Unlock()
		if rt != movedRefresh {
			w.WriteHeader(400)
			io.WriteString(w, `{"error":"invalid_grant"}`)
			return
		}
		io.WriteString(w, `{"access":"at-new-0123456789abcdefghijklmnop","refresh":"rt-new-0123456789abcdefghijklmnop"}`)
	}))
	t.Cleanup(tokens.Close)
	api := testenv.FakeVendor(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/hold") {
			v.mu.Lock()
			hold := v.hold
			v.mu.Unlock()
			v.held <- struct{}{}
			if hold != nil {
				<-hold
			}
			return
		}
		v.mu.Lock()
		v.auths = append(v.auths, r.Header.Get("Authorization"))
		v.mu.Unlock()
		io.WriteString(w, "ok")
	}))
	t.Cleanup(api.Close)
	// a test that fails while a request is held lets it go first, or the
	// vendor's Close waits for it (cleanups run last added first)
	t.Cleanup(v.release)
	t.Setenv("MOVED_TOKEN_URL", tokens.URL)
	return v
}

// release lets a held request go on.
func (v *movedVendor) release() {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.hold != nil {
		close(v.hold)
		v.hold = nil
	}
}

func (v *movedVendor) seen() (exchanges, auths []string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	return append([]string(nil), v.exchanges...), append([]string(nil), v.auths...)
}

// movedAccount adds testdata/movedmem and an account of it due for
// renewal.
func movedAccount(t *testing.T, ctx context.Context) string {
	t.Helper()
	abs, _ := filepath.Abs("testdata/movedmem/index.js")
	if _, err := Add(ctx, abs); err != nil {
		t.Fatal(err)
	}
	soon := time.Now().Add(time.Minute).UnixMilli()
	k, err := Import(ctx, "movedco", map[string]any{"type": "oauth", "refresh": movedRefresh, "access": movedAccess, "expires": soon})
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func movedSend(ctx context.Context, account string) error {
	res, err := Fetch(ctx, FetchRequest{Provider: "movedco", Account: account, Model: "moved-1", NPM: "@ai-sdk/openai-compatible",
		URL: os.Getenv("FAKE_BASE") + "/chat/completions", Method: "POST", Body: []byte(`{}`)})
	if err != nil {
		return err
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("%d %s", res.StatusCode, b)
	}
	return nil
}

// TestMovedSignInNeverRenewedHere is the guard of a move: once the
// sign-in is moved off this computer, nothing here spends its refresh
// token or sends its access token, not even a request that was under way
// with the sign-in in the plugin's memory, which renews it in the request
// (as WorkBuddy does) and, the sign-in gone, spends the one it holds.
func TestMovedSignInNeverRenewedHere(t *testing.T) {
	sandbox(t)
	v := newMovedVendor(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	k := movedAccount(t, ctx)

	// a request under way: its plugin has read the sign-in, and waits
	v.mu.Lock()
	v.hold = make(chan struct{})
	v.mu.Unlock()
	sent := make(chan error, 1)
	go func() { sent <- movedSend(ctx, k) }()
	select {
	case <-v.held:
	case <-ctx.Done():
		t.Fatal("the request never came")
	}

	m, err := StartMove([]string{k})
	if err != nil {
		t.Fatal(err)
	}
	if got := m.Entries(); len(got) != 1 || !strings.Contains(string(got[k]), movedRefresh) {
		t.Fatalf("moved %v", got)
	}
	removed, err := m.Finish(true)
	if err != nil || len(removed) != 1 || removed[0] != k {
		t.Fatalf("Finish = %v, %v", removed, err)
	}
	if raceStored(k) != nil {
		t.Fatalf("the sign-in is still here: %v", raceStored(k))
	}

	v.release()
	if err := <-sent; err == nil {
		t.Fatal("the request under way went through with the moved sign-in")
	}
	// and a request after it finds no sign-in
	if err := movedSend(ctx, k); err == nil {
		t.Fatal("a request after the move went through")
	}
	ex, auths := v.seen()
	if len(ex) > 0 {
		t.Fatalf("the moved refresh token was spent here: %q", ex)
	}
	for _, a := range auths {
		if strings.Contains(a, movedAccess) {
			t.Fatalf("the moved access token was sent here: %q", auths)
		}
	}

	// the file imported here again: the sign-in is used here again
	back := m.Entries()
	if err := EditAuth(func(all map[string]json.RawMessage) (bool, error) {
		for k, raw := range back {
			all[k] = raw
		}
		return true, nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := Unmoved(back); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(MovedPath()); !os.IsNotExist(err) {
		t.Fatalf("the moved list outlived its last token: %v", err)
	}
	if err := movedSend(ctx, k); err != nil {
		t.Fatalf("the sign-in put back isn't used: %v", err)
	}
	if ex, _ := v.seen(); len(ex) != 1 || ex[0] != movedRefresh {
		t.Fatalf("exchanges after putting it back: %q", ex)
	}
}

// TestMoveNotWritten: an export that fails leaves the sign-in here, and
// used.
func TestMoveNotWritten(t *testing.T) {
	sandbox(t)
	v := newMovedVendor(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	k := movedAccount(t, ctx)
	before, _ := os.ReadFile(AuthPath())
	m, err := StartMove([]string{k})
	if err != nil {
		t.Fatal(err)
	}
	if removed, err := m.Finish(false); err != nil || len(removed) != 0 {
		t.Fatalf("Finish(false) = %v, %v", removed, err)
	}
	if after, _ := os.ReadFile(AuthPath()); string(after) != string(before) {
		t.Fatalf("plugin-auth.json changed:\n%s\n%s", before, after)
	}
	if _, err := os.Stat(MovedPath()); !os.IsNotExist(err) {
		t.Fatalf("a moved list was written: %v", err)
	}
	if _, err := os.Stat(renewLockPath(k)); !os.IsNotExist(err) {
		t.Fatalf("the renewal lock was left: %v", err)
	}
	if err := movedSend(ctx, k); err != nil {
		t.Fatal(err)
	}
	if ex, _ := v.seen(); len(ex) != 1 {
		t.Fatalf("exchanges: %q", ex)
	}
}

// TestMoveWaitsForRenewal: a move holds host.js's renewal lock, and waits
// for a renewal under way in it, both ways.
func TestMoveWaitsForRenewal(t *testing.T) {
	sandbox(t)
	v := newMovedVendor(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	k := movedAccount(t, ctx)

	// the host waits for a move's lock: no renewal while it is held
	m, err := StartMove([]string{k})
	if err != nil {
		t.Fatal(err)
	}
	sent := make(chan error, 1)
	go func() { sent <- movedSend(ctx, k) }()
	<-v.held
	time.Sleep(500 * time.Millisecond)
	if ex, _ := v.seen(); len(ex) != 0 {
		t.Fatalf("renewed while the move held the lock: %q", ex)
	}
	m.Finish(false)
	if err := <-sent; err != nil {
		t.Fatal(err)
	}
	if ex, _ := v.seen(); len(ex) != 1 {
		t.Fatalf("exchanges: %q", ex)
	}

	// a move waits for a lock this host holds, and takes one whose holder
	// is gone
	lock := renewLockPath(k)
	held, _ := json.Marshal(renewLockBody{Pid: os.Getpid(), Host: renewHost(), At: time.Now().UnixMilli(), N: "x"})
	if err := os.WriteFile(lock, held, 0o600); err != nil {
		t.Fatal(err)
	}
	started := make(chan *Move, 1)
	go func() {
		m, err := StartMove([]string{k})
		if err != nil {
			t.Error(err)
		}
		started <- m
	}()
	select {
	case <-started:
		t.Fatal("the move didn't wait for a held lock")
	case <-time.After(300 * time.Millisecond):
	}
	os.Remove(lock)
	(<-started).Finish(false)

	dead := exec.Command(os.Args[0], "-test.run=^$")
	dead.Run()
	gone, _ := json.Marshal(renewLockBody{Pid: dead.Process.Pid, Host: renewHost(), At: time.Now().UnixMilli(), N: "y"})
	if err := os.WriteFile(lock, gone, 0o600); err != nil {
		t.Fatal(err)
	}
	took := time.Now()
	m, err = StartMove([]string{k})
	if err != nil {
		t.Fatal(err)
	}
	m.Finish(false)
	if d := time.Since(took); d > 10*time.Second {
		t.Fatalf("a lock whose holder is gone held the move %v", d)
	}
}

// TestMovedTokenSharedStays: a value another sign-in here holds too isn't
// turned away with the moved one.
func TestMovedTokenSharedStays(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	shared := "client-secret-0123456789abcdefgh"
	if err := EditAuth(func(all map[string]json.RawMessage) (bool, error) {
		all["movedco"] = json.RawMessage(fmt.Sprintf(`{"type":"oauth","refresh":%q,"access":%q,"clientSecret":%q}`, movedRefresh, movedAccess, shared))
		all["other"] = json.RawMessage(fmt.Sprintf(`{"type":"oauth","refresh":"rt-other-0123456789abcdefghijk","clientSecret":%q}`, shared))
		return true, nil
	}); err != nil {
		t.Fatal(err)
	}
	m, err := StartMove([]string{"movedco"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Finish(true); err != nil {
		t.Fatal(err)
	}
	mf, err := readMoved()
	if err != nil {
		t.Fatal(err)
	}
	listed := map[string]bool{}
	for _, tk := range mf.Tokens {
		listed[tk.Sha] = true
	}
	if !listed[movedOf(movedRefresh).Sha] || !listed[movedOf(movedAccess).Sha] {
		t.Fatalf("the moved tokens aren't listed: %+v", mf.Tokens)
	}
	if listed[movedOf(shared).Sha] {
		t.Fatal("a value another sign-in holds is turned away")
	}
	all, _ := AuthEntries()
	if _, ok := all["other"]; !ok || len(all) != 1 {
		t.Fatalf("left here: %v", all)
	}
}
