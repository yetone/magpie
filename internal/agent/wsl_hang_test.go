package agent

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// vsoullai on X, #6167: a WSL that hangs (a distro stopping, WSL's file
// share wedged) held wsl's lock while the GUI listed agents, so a
// request's stand-in and Copilot's sign-in (provider's accounts, on every
// request's path) waited on it, the gateway's unrouted watch sent 504s
// after 30s, and the Copilot sign-in's own lock queued every request
// behind the first. Whatever hangs, wsl.exe listing which run, a distro's
// probe or the open of its /, what a request asks of WSL answers within
// wslRunningWait, as running none when wsl.exe hasn't said.
func TestWSLHangHoldsNoRequest(t *testing.T) {
	for _, hang := range []string{"-l --running -q", "-d Ubuntu", "stat"} {
		t.Run(hang, func(t *testing.T) {
			root, home := codexDistroHome(t, "model_provider = \"magpie\"\nmodel = \"relay/main\"\n")
			os.MkdirAll(filepath.Join(home, ".copilot"), 0o755)
			fakeWSL(t, "Ubuntu\r\n", "Ubuntu\r\n", map[string]string{
				"Ubuntu": "home:/home/me\ndir:.codex\ndir:.copilot\nroute:default via 172.20.0.1 dev eth0\n",
			}, map[string]string{"Ubuntu": root})
			// a first look while WSL answered: Ubuntu is known, with Codex
			if ds := wslDistros(); len(ds) != 1 || !ds[0].Running {
				t.Fatalf("%+v", ds)
			}
			wait := wslRunningWait
			wslRunningWait = 200 * time.Millisecond
			t.Cleanup(func() { wslRunningWait = wait })

			release := make(chan struct{})
			var once sync.Once
			free := func() { once.Do(func() { close(release) }) }
			hung := make(chan struct{}, 8)
			run, root0 := wslRun, wslRoot
			wslRun = func(d time.Duration, args ...string) ([]byte, error) {
				if strings.HasPrefix(strings.Join(args, " "), hang) {
					hung <- struct{}{}
					<-release
				}
				return run(d, args...)
			}
			if hang == "stat" {
				// Windows' open of the distro's / over WSL's share hangs
				wslRoot = func(name string) string {
					hung <- struct{}{}
					<-release
					return root0(name)
				}
			}
			gui := make(chan struct{})
			t.Cleanup(func() {
				free()
				<-gui
				wslSettle()
				wslRun, wslRoot = run, root0
			})

			// the GUI looks again (a rescan): it waits on the hung wsl.exe
			wsl.Lock()
			wsl.runAt = time.Time{}
			wsl.probed, wsl.failed = map[string]bool{}, map[string]time.Time{}
			wsl.Unlock()
			go func() { defer close(gui); wslDistros() }()
			select {
			case <-hung:
			case <-time.After(10 * time.Second):
				t.Fatal("the hang was never reached")
			}

			bar := wslRunningWait + 2*time.Second
			within := func(name string, f func()) {
				t.Helper()
				done := make(chan struct{})
				start := time.Now()
				go func() { defer close(done); f() }()
				select {
				case <-done:
				case <-time.After(bar):
					t.Errorf("%s waited on a hung WSL past %v", name, bar)
					free()
					<-done
				}
				if d := time.Since(start); d > bar {
					t.Errorf("%s took %v", name, d)
				}
			}
			within("a Codex stand-in", func() { wslCodexStandIn() })
			within("a Claude classifier stand-in", func() { wslClaudeClassifier("claude-haiku-4-5") })
			within("whether Ubuntu runs", func() { wslUp("Ubuntu") })
			within("Copilot's folders", func() { copilotWSLDirs() })
			within("a path's distro", func() { distroAt(filepath.Join(root, "home", "me")) })
			within("a host a distro reached Windows at", func() { wslHost("http://172.20.0.1:3425") })
			within("what WSLKeep kept", func() { WSLKept("Ubuntu", "x") })
			select {
			case <-gui:
				t.Fatal("the GUI's look didn't wait on the hung WSL")
			default:
			}
			// many requests at once don't queue behind each other
			var wg sync.WaitGroup
			start := time.Now()
			for range 13 {
				wg.Add(1)
				go func() { defer wg.Done(); copilotWSLDirs(); wslCodexStandIn() }()
			}
			wg.Wait()
			if d := time.Since(start); d > bar {
				t.Errorf("13 requests at once took %v", d)
			}
		})
	}
}

// wslSettle waits for a look and an ask of wsl.exe started in the
// background to end.
func wslSettle() {
	for _, m := range []func() chan struct{}{
		func() chan struct{} { wslBg.Lock(); defer wslBg.Unlock(); return wslBg.done },
		func() chan struct{} { wslRunAsk.Lock(); defer wslRunAsk.Unlock(); return wslRunAsk.done },
	} {
		if ch := m(); ch != nil {
			<-ch
		}
	}
}

// A distro's / that Windows can't open in wslRootWait (a stat of WSL's
// share can't be cancelled) fails its probe, tried again in wslRetryAge,
// instead of holding the look for ever.
func TestWSLRootHangFailsProbe(t *testing.T) {
	stat, w := wslStat, wslRootWait
	release := make(chan struct{})
	t.Cleanup(func() { close(release); wslStat, wslRootWait = stat, w })
	wslRootWait = 100 * time.Millisecond
	wslStat = func(string) (os.FileInfo, error) { <-release; return nil, os.ErrNotExist }
	start := time.Now()
	if r := wslRoot("Ubuntu"); r != "" {
		t.Fatalf("root %q", r)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("waited %v", d)
	}
	wslStat = func(string) (os.FileInfo, error) { return nil, nil }
	if r := wslRoot("Ubuntu"); r != `\\wsl.localhost\Ubuntu` {
		t.Fatalf("root %q", r)
	}
}

// shangyuan0818 on X: Usage → Sessions took a fixed ~20s to open on
// Windows. Its handlers name each row's agent through Looks(), which built
// Clients() from All(), and All() waited for WSL's distros to be listed:
// a hung wsl.exe held the first open for its timeouts. WSL's agents are
// never clients, so neither Clients() nor Looks() asks wsl.exe at all.
func TestClientsAskNoWSL(t *testing.T) {
	syncHome(t)
	t.Cleanup(FakeWSL(map[string]string{"Ubuntu": "home:/home/me\ndir:.codex\n"}, map[string]string{"Ubuntu": t.TempDir()}))
	release := make(chan struct{})
	var mu sync.Mutex
	var asked []string
	run := wslRun
	wslRun = func(d time.Duration, args ...string) ([]byte, error) {
		mu.Lock()
		asked = append(asked, strings.Join(args, " "))
		mu.Unlock()
		<-release // wsl.exe hangs
		return run(d, args...)
	}
	// the refresh AllKnown left in the background reads wslRun: it is
	// let go and waited for before wslRun is put back (two cleanups ran
	// the other way round, a data race under -race)
	t.Cleanup(func() { close(release); wslSettle(); wslRun = run })
	forgetLooks()
	done := make(chan struct{})
	go func() {
		defer close(done)
		Clients()
		Looks()
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Clients() waited on a hung wsl.exe")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(asked) != 0 {
		t.Fatalf("Clients() asked wsl.exe %q", asked)
	}
	mu.Unlock()
	// whether this computer has agents (the Sessions page's own-sessions
	// gate) has WSL's agents as last listed, without waiting
	done = make(chan struct{})
	go func() { defer close(done); AllKnown() }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("AllKnown() waited on a hung wsl.exe")
	}
	mu.Lock()
}

// An install or a switch the user clicked waits for a slow wsl.exe: on
// xiaomi-gpu at 100% CPU wsl -l --running took longer than
// wslRunningWait, and billion-context's install said a running distro
// wasn't running (Oxidane1 on X). What runs on its own still gives up.
func TestWSLRunsAskedWaitsForWSL(t *testing.T) {
	fakeWSL(t, "Ubuntu\r\n", "Ubuntu\r\n", map[string]string{"Ubuntu": "home:/home/me\n"}, nil)
	wait := wslRunningWait
	wslRunningWait = 50 * time.Millisecond
	run := wslRun
	slow := 300 * time.Millisecond
	wslRun = func(d time.Duration, args ...string) ([]byte, error) {
		if strings.Join(args, " ") == "-l --running -q" {
			time.Sleep(slow)
		}
		return run(d, args...)
	}
	t.Cleanup(func() { wslRunningWait, wslRun = wait, run; wslSettle() })
	stale := func() {
		wslSettle()
		wsl.Lock()
		wsl.runAt = time.Time{}
		wsl.Unlock()
	}
	stale()
	if WSLRunning("Ubuntu") {
		t.Fatalf("WSLRunning waited %v for wsl.exe, past its %v", slow, wslRunningWait)
	}
	stale()
	if !WSLRunsAsked("Ubuntu") {
		t.Fatal("a running distro was called stopped while wsl.exe was slow to say")
	}
	if WSLRunsAsked("Debian") {
		t.Fatal("a distro wsl.exe doesn't list runs")
	}
}
