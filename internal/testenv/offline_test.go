package testenv

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/yetone/magpie/internal/netguard"
	"github.com/yetone/magpie/internal/settings"
)

func TestLocal(t *testing.T) {
	for addr, want := range map[string]bool{
		"127.0.0.1:80": true, "[::1]:443": true, "localhost:3425": true, "LOCALHOST.:1": true,
		"magpie.localhost:80": true, "0.0.0.0:80": true, "[::]:80": true, "127.8.0.1:9": true,
		"models.dev:443": false, "api.kimi.com:443": false, "198.51.100.7:22": false,
		"192.0.2.2:80": false, "localhost.example.com:80": false, "decide.test:443": false,
	} {
		if got := local(addr); got != want {
			t.Errorf("local(%q) = %v, want %v", addr, got, want)
		}
	}
}

// An address of this computer's own interfaces is this computer: a test of
// a LAN or a peer serves there. Its neighbours, its network's own address
// and broadcast, and a link-local one with a zone are not.
func TestLocalOwnAddress(t *testing.T) {
	was := interfaceAddrs
	t.Cleanup(func() { interfaceAddrs = was })
	interfaceAddrs = func() ([]net.Addr, error) {
		return []net.Addr{
			&net.IPNet{IP: net.ParseIP("10.0.0.111"), Mask: net.CIDRMask(24, 32)},
			&net.IPNet{IP: net.ParseIP("fd0f:4c0d:342::fbc6"), Mask: net.CIDRMask(64, 128)},
			&net.IPNet{IP: net.ParseIP("fe80::1"), Mask: net.CIDRMask(64, 128)},
			&net.IPNet{IP: net.ParseIP("198.18.0.1"), Mask: net.CIDRMask(15, 32)}, // a VPN's TUN
		}, nil
	}
	for addr, want := range map[string]bool{
		"10.0.0.111:49766": true, "10.0.0.111": true, "[fd0f:4c0d:342::fbc6]:51199": true, "[::ffff:10.0.0.111]:80": true,
		"10.0.0.1:8080": false, "10.0.0.110:80": false, "10.0.0.112:80": false, "10.0.0.0:80": false, "10.0.0.255:80": false,
		"[fd0f:4c0d:342::fbc7]:51199": false, "[fe80::1%en0]:80": false, "198.18.0.5:443": false,
		"192.168.1.2:80": false, "8.8.8.8:443": false, "models.dev:443": false,
	} {
		if got := local(addr); got != want {
			t.Errorf("local(%q) = %v, want %v", addr, got, want)
		}
	}
	interfaceAddrs = func() ([]net.Addr, error) { return nil, errors.New("not told") }
	if local("10.0.0.111:80") {
		t.Error("an address of no known interface passed")
	}
}

// underRunEnv has the test binary run its tests under Run, as another
// package's does.
const underRunEnv = "TESTENV_UNDER_RUN"

// Every package whose TestMain is testenv's is held off the network before
// its first test, with no word of its own, and so is its binary when a
// test starts it again (#11299).
func TestRunHoldsTheNetwork(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for name, marker := range map[string]string{"a package's run": "", "started again by a test": t.TempDir()} {
		cmd := exec.Command(exe, "-test.run=^TestHeldUnderRun$", "-test.v")
		home := t.TempDir()
		for _, k := range []string{"PATH", "PATHEXT", "SystemRoot", "ComSpec", "TMPDIR", "TMP", "TEMP"} {
			if v, ok := os.LookupEnv(k); ok {
				cmd.Env = append(cmd.Env, k+"="+v)
			}
		}
		// goCacheVars too, so that no go is asked for them (KeepGoCaches): it
		// counts its use in this home, and may while that is being removed.
		for _, k := range slices.Concat(folderVars, goCacheVars) {
			cmd.Env = append(cmd.Env, k+"="+home)
		}
		cmd.Env = append(cmd.Env, underRunEnv+"=1", Marker+"="+marker)
		if out, _ := cmd.CombinedOutput(); !strings.Contains(string(out), "--- PASS: TestHeldUnderRun") {
			t.Errorf("%s:\n%s", name, out)
		}
	}
}

// TestRunHoldsTheNetwork's binary: asked for a documentation address
// (TEST-NET-1) with a context already ended, so that no packet goes out
// without the hold either.
func TestHeldUnderRun(t *testing.T) {
	if os.Getenv(underRunEnv) == "" {
		t.Skip("run by TestRunHoldsTheNetwork")
	}
	const addr = "192.0.2.1:443"
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	dial := http.DefaultTransport.(*http.Transport).DialContext
	if _, err := dial(ctx, "tcp", addr); err == nil || !strings.Contains(err.Error(), "tests stay off the network") {
		t.Errorf("http.DefaultTransport: %v", err)
	}
	if err := netguard.Held(addr); err == nil || !strings.Contains(err.Error(), "tests stay off the network") {
		t.Errorf("magpie's own connections: %v", err)
	}
}

// Offline lets a loopback server answer through http.DefaultClient and
// refuses a vendor's host without dialing it.
func TestOffline(t *testing.T) {
	tr := http.DefaultTransport.(*http.Transport)
	was := tr.DialContext
	t.Cleanup(func() { tr.DialContext = was })
	t.Cleanup(netguard.Hold(nil))
	Offline()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("here")) }))
	defer srv.Close()
	resp, err := http.Get(srv.URL)
	if err != nil {
		t.Fatalf("loopback refused: %v", err)
	}
	resp.Body.Close()
	clone := tr.Clone() // a transport made from it after the call
	for _, c := range []*http.Client{http.DefaultClient, {Transport: clone}} {
		_, err := c.Get("https://models.dev/api.json")
		if err == nil || !strings.Contains(err.Error(), "tests stay off the network") {
			t.Errorf("models.dev: %v", err)
		}
	}
	// and the connections magpie opens without it (#11244)
	if err := netguard.Held("api.openai.com:443"); err == nil || !strings.Contains(err.Error(), "tests stay off the network") {
		t.Errorf("api.openai.com: %v", err)
	}
	if err := netguard.Held(srv.Listener.Addr().String()); err != nil {
		t.Errorf("loopback held: %v", err)
	}
}

// The magpie this computer runs is answered as a port nobody listens on, by
// every name it has here, through each client a test can ask with: one that
// reached it drew a picture with the developer's own account (#12153).
func TestOfflineKeepsOffTheLiveMagpie(t *testing.T) {
	tr := http.DefaultTransport.(*http.Transport)
	was, wasPort := tr.DialContext, livePort
	t.Cleanup(func() { tr.DialContext, livePort = was, wasPort })
	t.Cleanup(netguard.Hold(nil))
	if want := strconv.Itoa(settings.DefaultPort); livePort != want {
		t.Errorf("livePort is %s, the gateway's default %s", livePort, want)
	}
	asked := make(chan string, 99)
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { asked <- r.Host })
	live, other := httptest.NewServer(h), httptest.NewServer(h)
	defer live.Close()
	defer other.Close()
	_, livePort, _ = net.SplitHostPort(live.Listener.Addr().String())
	// what a port nobody listens on says here
	shut, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	shut.Close()
	_, real := net.Dial("tcp", shut.Addr().String())
	var errno syscall.Errno
	if !errors.As(real, &errno) {
		t.Skipf("a shut port says %v here", real)
	}
	Offline()
	for name, c := range map[string]*http.Client{
		"the default client": {}, "a transport cloned from it": {Transport: tr.Clone()},
		"magpie's own": {Transport: &http.Transport{DialContext: netguard.Dial(nil)}},
	} {
		for _, host := range []string{"127.0.0.1", "localhost", "a.localhost"} {
			_, err := c.Get("http://" + net.JoinHostPort(host, livePort))
			if err == nil {
				t.Errorf("%s reached the live magpie at %s", name, host)
			} else if !errors.Is(err, errno) {
				t.Errorf("%s at %s: %v, a shut port says %v", name, host, err, real)
			}
		}
		res, err := c.Get(other.URL)
		if err != nil {
			t.Errorf("%s: a test's own server: %v", name, err)
			continue
		}
		res.Body.Close()
		<-asked
	}
	if n := len(asked); n > 0 {
		t.Errorf("the live magpie was asked %d times", n)
	}
}
