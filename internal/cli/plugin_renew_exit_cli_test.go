package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/testenv"
)

// A signal gives the hosts longer than a renewal is given, or it would cut
// off what it waits for.
func TestSignalOutlastsARenewal(t *testing.T) {
	if hostsOnSignal <= plugin.StopRenewing {
		t.Fatalf("a signal waits %v for the hosts, a renewal is given %v", hostsOnSignal, plugin.StopRenewing)
	}
}

// renewThenWait, in the test binary TestQuitWhileASignInIsRenewed started,
// sends a request on an account whose sign-in is due and waits to be told
// to end.
func renewThenWait() {
	go func() {
		_, _ = plugin.Fetch(context.Background(), plugin.FetchRequest{Provider: "inbandco", Account: os.Getenv("INBAND_ACCOUNT"), Model: "inband-1",
			NPM: "@ai-sdk/openai-compatible", URL: os.Getenv("FAKE_BASE") + "/chat/completions", Method: "POST", Body: []byte(`{}`)})
	}()
	select {}
}

// syncBuffer is a bytes.Buffer a command writes while the test reads.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// magpie told to quit while a plugin renews a sign-in says so and waits for
// the new token to be saved; told again meanwhile, it quits at once.
func TestQuitWhileASignInIsRenewed(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no SIGTERM to send on Windows")
	}
	bun := testenv.Bun(t)
	for _, again := range []bool{false, true} {
		name := "waits"
		if again {
			name = "told again"
		}
		t.Run(name, func(t *testing.T) {
			cliHome(t)
			t.Setenv("MAGPIE_BUN", bun)
			t.Cleanup(plugin.Settle)
			hold := make(chan struct{})
			release := sync.OnceFunc(func() { close(hold) })
			arrived := make(chan struct{}, 8)
			tokens := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.ReadAll(r.Body)
				arrived <- struct{}{}
				<-hold
				_, _ = io.WriteString(w, `{"access":"a-r2","refresh":"r2"}`)
			}))
			t.Cleanup(tokens.Close)
			t.Cleanup(release)
			t.Setenv("RACE_TOKEN_URL", tokens.URL)
			testenv.FakeVendor(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok") }))
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			abs, _ := filepath.Abs("../plugin/testdata/inbandrace/index.js")
			if _, err := plugin.Add(ctx, abs); err != nil {
				t.Fatal(err)
			}
			key, err := plugin.Import(ctx, "inbandco", map[string]any{"type": "oauth", "refresh": "r1", "access": "a-old",
				"expires": time.Now().Add(time.Minute).UnixMilli(), "accountId": "me@inband"})
			if err != nil {
				t.Fatal(err)
			}
			plugin.Settle()

			cmd := exec.Command(os.Args[0], "-test.run=^$")
			cmd.Env = append(os.Environ(), hostExitEnv+"=renewing", "INBAND_ACCOUNT="+key)
			var out syncBuffer
			cmd.Stdout, cmd.Stderr = &out, &out
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			exited := make(chan struct{})
			go func() { _ = cmd.Wait(); close(exited) }()
			defer func() { _ = cmd.Process.Kill(); <-exited }()
			select {
			case <-arrived: // the vendor has spent r1
			case <-exited:
				t.Fatalf("magpie ended before the renewal\n%s", out.String())
			case <-ctx.Done():
				t.Fatalf("the renewal never began\n%s", out.String())
			}
			if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
				t.Fatal(err)
			}
			for !strings.Contains(out.String(), "a sign-in is being renewed") {
				select {
				case <-exited:
					t.Fatalf("magpie ended in the middle of the renewal\n%s", out.String())
				case <-ctx.Done():
					t.Fatalf("magpie never said what it waits for\n%s", out.String())
				case <-time.After(20 * time.Millisecond):
				}
			}
			start := time.Now()
			if again {
				_ = cmd.Process.Signal(syscall.SIGTERM)
			} else {
				release()
			}
			select {
			case <-exited:
			case <-ctx.Done():
				t.Fatalf("magpie never ended\n%s", out.String())
			}
			if d := time.Since(start); again && d > 15*time.Second {
				t.Errorf("told to quit again, magpie took %v", d)
			}
			want := "r2"
			if again {
				want = "r1" // the vendor never answered
			}
			var all map[string]map[string]any
			_ = json.Unmarshal([]byte(readString(plugin.AuthPath())), &all)
			if all[key]["refresh"] != want {
				t.Errorf("kept %v, want %s\n%s", all[key]["refresh"], want, out.String())
			}
		})
	}
}
