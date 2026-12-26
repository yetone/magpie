package cli

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// #4938: the service's magpie serve, started by launchd beside the app
// serving the gateway, ran the start-up moves, the plugin host and every
// account's model fetch, failed to bind, exited 1 and was started again
// 5s later, thousands of times. It now waits for the port before any of
// that, and serves once the app has let it go.
func TestServeWaitsForTheGatewayBeforeStartingUp(t *testing.T) {
	var asked atomic.Int32
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			asked.Add(1)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"name":"magpie","version":"0.1.2770","pid":4242,"serves":"app","window":true}`))
	}))
	defer app.Close()
	t.Setenv("MAGPIE_ADDR", strings.TrimPrefix(app.URL, "http://"))

	wasEvery, wasStartUp := gatewayFreeEvery, startUp
	gatewayFreeEvery = 20 * time.Millisecond
	started := make(chan struct{})
	// the moves would be followed by serving: the test ends the run there
	startUp = func() {
		close(started)
		runtime.Goexit()
	}
	t.Cleanup(func() { gatewayFreeEvery, startUp = wasEvery, wasStartUp })

	ended := make(chan struct{})
	go func() {
		defer close(ended)
		_ = run([]string{"serve"})
	}()
	// the run ends before the Cleanup takes startUp back, a failed test's
	// too (#8611): with the port free it goes on to the stub, which ends
	// it, instead of serving for real under the tests after this one
	defer func() {
		app.Close()
		select {
		case <-ended:
		case <-time.After(runHung):
			endHung("magpie serve")
		}
	}()

	// the app is asked who serves, and asked again: magpie serve waits
	deadline := time.After(runHung)
	for asked.Load() < 3 {
		select {
		case <-started:
			t.Fatal("magpie serve ran the start-up moves while another magpie served the gateway")
		case <-deadline:
			t.Fatalf("the magpie serving was asked %d times in %s", asked.Load(), runHung)
		case <-time.After(5 * time.Millisecond):
		}
	}
	select {
	case <-started:
		t.Fatal("magpie serve ran the start-up moves while another magpie served the gateway")
	default:
	}

	// the app quits: the port is free, and magpie serve goes on to serve
	app.Close()
	select {
	case <-started:
	case <-time.After(runHung):
		t.Fatal("magpie serve didn't start up once the port was free")
	}
}

// An update put in while magpie serve waited for the port (the app updating
// itself, day after day) is what serves once the port is free: serve looked
// at its program only as it began to serve, took the new one for the one it
// ran, and served on as the old version. One that can't be run leaves this
// one serving.
func TestServeUpdatedWhileItWaited(t *testing.T) {
	for _, c := range []struct {
		name    string
		fails   error
		updated bool
	}{
		{"updated", nil, true},
		{"can't be run", errors.New("exec format error"), true},
		{"not updated", nil, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			var asked atomic.Int32
			app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/" {
					asked.Add(1)
				}
				w.Header().Set("Content-Type", "application/json")
				w.Write([]byte(`{"name":"magpie","version":"0.1.2770","pid":4242,"serves":"app","window":true}`))
			}))
			defer app.Close()
			t.Setenv("MAGPIE_ADDR", strings.TrimPrefix(app.URL, "http://"))
			exe := filepath.Join(t.TempDir(), "magpie")
			if err := os.WriteFile(exe, []byte("old"), 0o755); err != nil {
				t.Fatal(err)
			}

			wasVersion, wasEvery, wasStartUp := version, gatewayFreeEvery, startUp
			wasProgram, wasRestart := serveProgram, serveRestart
			t.Cleanup(func() {
				version, gatewayFreeEvery, startUp = wasVersion, wasEvery, wasStartUp
				serveProgram, serveRestart = wasProgram, wasRestart
			})
			version, gatewayFreeEvery = "0.1.2769", 20*time.Millisecond
			serveProgram = func() *program {
				st, err := os.Stat(exe)
				if err != nil {
					t.Error(err)
				}
				return &program{exe, st}
			}
			var did []string // read once the run has ended
			serveRestart = func(into string, _, _ []string, _ func()) error {
				did = append(did, "restarted into "+into)
				return c.fails
			}
			startUp = func() {
				did = append(did, "served")
				runtime.Goexit()
			}
			ended := make(chan struct{})
			go func() {
				defer close(ended)
				_ = run([]string{"serve"})
			}()
			defer func() {
				app.Close()
				select {
				case <-ended:
				case <-time.After(runHung):
					endHung("magpie serve")
				}
			}()
			for deadline := time.Now().Add(runHung); asked.Load() < 2; time.Sleep(5 * time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatalf("the magpie serving was asked %d times in %s", asked.Load(), runHung)
				}
			}
			if c.updated {
				if err := os.WriteFile(exe, []byte("the new version"), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			app.Close()
			select {
			case <-ended:
			case <-time.After(runHung):
				t.Fatal("magpie serve waited on with the port free")
			}
			var want []string
			if c.updated {
				want = append(want, "restarted into "+exe)
			}
			if !c.updated || c.fails != nil {
				want = append(want, "served")
			}
			if !slices.Equal(did, want) {
				t.Fatalf("it %q, want %q", did, want)
			}
		})
	}
}

// Only magpie serve for the gateway waits: --web shows the gateway another
// magpie serves, and a mistyped flag is refused at once, not after the
// app has quit.
func TestPlainServe(t *testing.T) {
	for _, c := range []struct {
		args []string
		want bool
	}{
		{nil, true},
		{[]string{"--tls-cert", "c.pem", "--tls-key", "k.pem"}, true},
		{[]string{"--tls-cert=c.pem", "--tls-key=k.pem"}, true},
		{[]string{"--web"}, false},
		{[]string{"--web=127.0.0.1:3430"}, false},
		{[]string{"--tls-cert=c.pem", "--web"}, false},
		{[]string{"--lan"}, false},
		{[]string{"web"}, false},
	} {
		if got := plainServe(c.args); got != c.want {
			t.Errorf("plainServe(%q) = %v, want %v", c.args, got, c.want)
		}
	}
}
