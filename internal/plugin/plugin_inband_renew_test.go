package plugin

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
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

// begun counts the renewals the plugin began, in every host.
func begun(logf string) int {
	b, _ := os.ReadFile(logf)
	return strings.Count(string(b), "start ")
}

// TestInBandOtherHost is the second host of TestInBandRenewOnceAcrossHosts:
// it says "ready" once its host runs, and on "go" sends a request on the
// account and says "sent".
func TestInBandOtherHost(t *testing.T) {
	account := os.Getenv("MAGPIE_INBAND_OTHER")
	if account == "" {
		t.Skip("run by TestInBandRenewOnceAcrossHosts")
	}
	t.Cleanup(Settle)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if _, err := get(ctx); err != nil {
		t.Fatal(err)
	}
	fmt.Println("ready")
	if line, _ := bufio.NewReader(os.Stdin).ReadString('\n'); line != "go\n" {
		t.Fatalf("told %q", line)
	}
	if err := inbandSend(ctx, account); err != nil {
		t.Fatal(err)
	}
	fmt.Println("sent")
}

// plugins#332, yetone/magpie#8763, plugins#2156: a plugin that renews a
// sign-in inside a request (WorkBuddy's) did so outside magpie's renewal
// lock, so two hosts of one magpie (one restarted while the old one
// finishes its calls) each spent the refresh token, and the vendor revoked
// the whole sign-in. Two hosts, one store: the first host's exchange is
// held until the second has begun its renewal. The token is exchanged
// once, nothing is revoked, and both requests go with the new token.
func TestInBandRenewOnceAcrossHosts(t *testing.T) {
	sandbox(t)
	v := newFamilyVendor(t)
	v.hold = make(chan struct{})
	release := sync.OnceFunc(func() { close(v.hold) })
	t.Cleanup(release)
	logf := filepath.Join(t.TempDir(), "renewals")
	t.Setenv("INBAND_LOG", logf)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	key := inbandAccount(t, ctx)

	other := exec.Command(os.Args[0], "-test.run=^TestInBandOtherHost$", "-test.count=1", "-test.v")
	other.Env = append(os.Environ(), "MAGPIE_INBAND_OTHER="+key)
	stdin, _ := other.StdinPipe()
	stdout, _ := other.StdoutPipe()
	other.Stderr = os.Stderr
	if err := other.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { other.Process.Kill(); other.Wait() })
	lines := make(chan string, 64)
	go func() {
		sc := bufio.NewScanner(stdout)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()
	expect := func(want string) {
		t.Helper()
		for l := range lines {
			if l == want {
				return
			}
		}
		t.Fatalf("the other host ended before %q", want)
	}
	expect("ready")

	sent := make(chan error, 1)
	go func() { sent <- inbandSend(ctx, key) }()
	<-v.arrived // this host's exchange, held
	io.WriteString(stdin, "go\n")
	for begun(logf) < 2 {
		if ctx.Err() != nil {
			t.Fatal("the other host never began its renewal")
		}
		time.Sleep(10 * time.Millisecond)
	}
	release()
	if err := <-sent; err != nil {
		t.Fatal(err)
	}
	expect("sent")
	if err := other.Wait(); err != nil {
		t.Fatalf("the other host: %v", err)
	}

	exchanges, auths, revoked := v.state()
	if len(exchanges) != 1 || revoked {
		t.Errorf("exchanges = %v, revoked %v: want r1 once", exchanges, revoked)
	}
	if len(auths) != 2 || auths[0] != "Bearer a-r2" || auths[1] != "Bearer a-r2" {
		t.Errorf("requests went with %v, want the new token twice", auths)
	}
	if a := raceStored(key); a["refresh"] != "r2" || a["access"] != "a-r2" {
		t.Errorf("kept %v", a)
	}
}

// A host stopped (a plugin updated, magpie updating itself) once the
// request a plugin was renewing a sign-in in was given up on was killed
// two seconds in: the vendor had spent the old refresh token, the new one
// was never saved, and the next renewal sent the spent one again. A
// renewal under client.auth.lock is let finish and saved.
func TestStopLetsAnInBandRenewalEnd(t *testing.T) {
	sandbox(t)
	v := newFamilyVendor(t)
	v.hold = make(chan struct{})
	release := sync.OnceFunc(func() { close(v.hold) })
	t.Cleanup(release)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	key := inbandAccount(t, ctx)
	h, err := get(ctx)
	if err != nil {
		t.Fatal(err)
	}

	callCtx, giveUp := context.WithCancel(ctx)
	sent := make(chan error, 1)
	go func() { sent <- inbandSend(callCtx, key) }()
	<-v.arrived // the exchange, held: the vendor has spent r1
	giveUp()
	<-sent
	// the plugin's renewal under client.auth.lock is one magpie hears of
	// from the host's output, which a busy machine reads late; a renewal
	// outside it never is
	heard, stopHearing := context.WithTimeout(ctx, 30*time.Second)
	defer stopHearing()
	for h.renewing.Load() == 0 {
		if heard.Err() != nil {
			t.Fatal("magpie never heard the host is renewing in-band")
		}
		time.Sleep(10 * time.Millisecond)
	}
	// Restart stops the host, and waits for it, when no call holds it
	go Restart()
	// the vendor answers only after a host not renewing was killed
	time.Sleep(stopWait + time.Second)
	release()
	select {
	case <-h.dead:
	case <-ctx.Done():
		t.Fatal("the stopped host never ended")
	}
	if a := raceStored(key); a["refresh"] != "r2" || a["access"] != "a-r2" {
		t.Fatalf("kept %v: the renewed token was lost with the host", a)
	}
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

// plugins#2156: another host renewed a sign-in (r1 → r2) and was still
// writing plugin-auth.json when this one's request found the sign-in due.
// The lock handed the plugin the sign-in from plugin-auth.json.bak, the
// one before: r1, spent already, so the plugin spent it again and the
// vendor revoked the sign-in (WorkBuddy's 12153, five accounts at once).
// A sign-in that can't be read as saved now is renewed from nothing: the
// lock throws, nothing is spent, and once the file reads the renewed
// sign-in is taken.
func TestInBandRenewNeverFromAnOlderCopy(t *testing.T) {
	sandbox(t)
	t.Setenv("INBAND_NO_MEMO", "1")
	v := newFamilyVendor(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	key := inbandAccount(t, ctx)
	if _, err := get(ctx); err != nil {
		t.Fatal(err)
	}

	// the other host has spent r1, and its write of r2 is half done
	v.mu.Lock()
	v.spent["r1"] = true
	v.mu.Unlock()
	before, err := os.ReadFile(AuthPath())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(AuthPath()+".bak", before, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(AuthPath(), before[:len(before)/2], 0o600); err != nil {
		t.Fatal(err)
	}
	// the request may fail while the file doesn't read; what matters is
	// that r1 is not sent again
	inbandSend(ctx, key)
	if exchanges, _, revoked := v.state(); len(exchanges) != 0 || revoked {
		t.Fatalf("exchanges = %v, revoked %v: the spent r1 was sent again", exchanges, revoked)
	}

	// the other host's write lands
	var all map[string]map[string]any
	if err := json.Unmarshal(before, &all); err != nil {
		t.Fatal(err)
	}
	all[key]["refresh"] = "r2"
	all[key]["access"] = "a-r2"
	all[key]["expires"] = time.Now().Add(time.Hour).UnixMilli()
	b, _ := json.Marshal(all)
	if err := os.WriteFile(AuthPath(), b, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := inbandSend(ctx, key); err != nil {
		t.Fatal(err)
	}
	exchanges, auths, revoked := v.state()
	if len(exchanges) != 0 || revoked {
		t.Errorf("exchanges = %v, revoked %v: want none", exchanges, revoked)
	}
	if len(auths) == 0 || auths[len(auths)-1] != "Bearer a-r2" {
		t.Errorf("requests went with %v, want the other host's a-r2 last", auths)
	}
}
