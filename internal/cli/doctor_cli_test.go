package cli

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
)

// doctorHome is groupsHome with a gateway served and its two providers at
// an address of this computer that takes connections, and answers nothing
// that counts as asked.
func doctorHome(t *testing.T) (asked *int) {
	t.Helper()
	groupsHome(t)
	asked = new(int)
	up := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { *asked++ }))
	t.Cleanup(up.Close)
	for _, id := range []string{"a", "b"} {
		p, err := provider.Find(id)
		if err != nil {
			t.Fatal(err)
		}
		p.Chat = up.URL + "/v1"
		if err := provider.Save(*p); err != nil {
			t.Fatal(err)
		}
	}
	was, models := gateway.DoctorAgents, gateway.DoctorAgentModels
	gateway.DoctorAgents, gateway.DoctorAgentModels = agent.Doctor, agent.DoctorModels
	t.Cleanup(func() { gateway.DoctorAgents, gateway.DoctorAgentModels = was, models })
	gw := httptest.NewServer(gateway.New().Handler())
	t.Cleanup(gw.Close)
	t.Setenv("MAGPIE_ADDR", strings.TrimPrefix(gw.URL, "http://"))
	return asked
}

func everyFile(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, root := range []string{os.Getenv("HOME"), os.Getenv("XDG_CONFIG_HOME"), os.Getenv("XDG_CACHE_HOME")} {
		err := filepath.Walk(root, func(path string, i os.FileInfo, err error) error {
			if err != nil || i.IsDir() {
				return err
			}
			b, err := os.ReadFile(path)
			if n := filepath.Base(path); n == "cli-identity.json" || n == "logins.json.lock" && len(b) == 0 {
				return err // a look in the background, any command's (homeFiles)
			}
			out = append(out, path+" "+i.ModTime().Format(time.RFC3339Nano)+" "+string(b))
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return out
}

func exitOf(err error) int {
	if err == nil {
		return 0
	}
	var e exitError
	if errors.As(err, &e) {
		return e.code
	}
	return 1
}

// magpie doctor asks the running magpie, prints a line a check and ends 0
// with nothing wrong, "unknown" included. It asks no provider anything and
// leaves every file as it was, bytes and time (#10922).
func TestDoctorCmd(t *testing.T) {
	asked := doctorHome(t)
	before := everyFile(t)
	out, err := runOut(t, "doctor")
	if exitOf(err) != 0 {
		t.Errorf("exit %d (%v), want 0\n%s", exitOf(err), err, out)
	}
	for _, want := range []string{"gateway    ok       127.0.0.1:", "\naddresses  ok       2 checked\n", "\naccounts   ok       2 checked · by what magpie last read\n",
		"\nmodels     ok       ", "\nagents     ok       no agent here is set to magpie\n", "\nreasoning  ok       ", "\nusage log  unknown  nothing has been written to it yet; ", "\nsetup      ok       sha256:"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	js, err := runOut(t, "doctor", "--json")
	if exitOf(err) != 0 {
		t.Errorf("--json: exit %d (%v)", exitOf(err), err)
	}
	var r doctorReport
	if err := json.Unmarshal([]byte(js), &r); err != nil {
		t.Fatal(err, js)
	}
	if r.State != gateway.DoctorUnknown || r.Version != gateway.Version || len(r.Findings) < 8 {
		t.Errorf("--json: state %q, version %q, %d findings", r.State, r.Version, len(r.Findings))
	}
	if after := everyFile(t); !slices.Equal(before, after) {
		t.Errorf("files before:\n%s\nafter:\n%s", strings.Join(before, "\n"), strings.Join(after, "\n"))
	}
	if *asked != 0 {
		t.Errorf("a provider was asked %d times", *asked)
	}
}

// Something wrong ends 1 and is told under its check.
func TestDoctorCmdProblem(t *testing.T) {
	doctorHome(t)
	p, err := provider.Find("b")
	if err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	gone := l.Addr().String() // a port nothing holds once l closed
	l.Close()
	p.Chat = "http://" + gone + "/v1"
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	out, err := runOut(t, "doctor")
	if exitOf(err) != 1 || err.Error() != "" {
		t.Errorf("exit %d (%v), want 1 and nothing said twice", exitOf(err), err)
	}
	for _, want := range []string{"\naddresses  problem  1 problem\n  problem  B (b): http://" + gone + " can't be reached directly: "} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
}

// A server's magpie may be on its public address: that is told only when
// asked for by --accounts, as in a provider's address.
func TestDoctorCmdPublicAddress(t *testing.T) {
	doctorHome(t)
	const ip = "93.184.216.34" // nothing goes there: testenv.Offline refuses it
	for _, args := range [][]string{{"doctor"}, {"doctor", "--json"}, {"doctor", "--accounts"}} {
		out, err := runOut(t, append(args, "--addr", ip+":3425")...)
		if exitOf(err) != 1 {
			t.Errorf("%v: exit %d (%v), want 1", args, exitOf(err), err)
		}
		if told, named := strings.Contains(out, ip), args[len(args)-1] == "--accounts"; told != named {
			t.Errorf("%v: the address told is %v, want %v\n%s", args, told, named, out)
		}
	}
}

// With no magpie running that is the problem, and what only a running one
// knows is unknown, never read as no account resting. One too old to be
// asked, or that doesn't answer in full, is no problem of the setup: it
// couldn't be checked, 2.
func TestDoctorCmdUnasked(t *testing.T) {
	doctorHome(t)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	out, err := runOut(t, "doctor", "--addr", addr)
	if exitOf(err) != 1 {
		t.Errorf("none running: exit %d (%v), want 1", exitOf(err), err)
	}
	for _, want := range []string{"gateway    problem  " + addr + ": no magpie answers there", "\naccounts   unknown  no magpie is running\n", "\naddresses  unknown  no magpie is running\n", "\nsetup      unknown  no magpie is running\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("none running: no %q in\n%s", want, out)
		}
	}
	const (
		magpie = `{"name":"magpie","version":"0.1.1","pid":7,"serves":"serve"}`
		older  = "the running gateway is older than this command: restart magpie"
		fine   = `{"object":"list","data":[{"check":"accounts","about":"kelvarn","state":"ok","why":"kelvarn"},{"check":"addresses","about":"kelvarn","state":"ok"}]}`
	)
	for name, x := range map[string]struct {
		root   string
		marked bool // as doctor's own answer
		status int
		body   string
		says   string
	}{
		"an older magpie":            {magpie, false, 404, "404 page not found", older},
		"another program's list":     {magpie, false, 200, fine, older},
		"another program's 404":      {magpie, false, 404, `{"error":{"message":"kelvarn"}}`, older},
		"another program's error":    {magpie, false, 502, `{"error":{"message":"kelvarn"}}`, "the running gateway answered 502 Bad Gateway, and not with its checks: restart magpie"},
		"one that says no version":   {`{"title":"magpie"}`, false, 200, fine, older},
		"doctor's own, cut off":      {magpie, true, 200, `{"object":"list","data":[{"check":"acc`, "the running magpie's answer can't be read"},
		"doctor's own, of a refusal": {magpie, true, 403, `{"error":{"message":"this key is held"}}`, "the running magpie wouldn't say: this key is held"},
	} {
		there := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != gateway.DoctorPath {
				w.Write([]byte(x.root))
				return
			}
			if x.marked {
				w.Header().Set("X-Magpie-Doctor", "1")
			}
			w.WriteHeader(x.status)
			w.Write([]byte(x.body))
		}))
		addr := strings.TrimPrefix(there.URL, "http://")
		for _, args := range [][]string{{"doctor", "--addr", addr}, {"doctor", "--addr", addr, "--json"}, {"doctor", "--addr", addr, "--accounts"}} {
			out, err := runOut(t, args...)
			if exitOf(err) != 2 {
				t.Errorf("%s, %v: exit %d (%v), want 2", name, args[3:], exitOf(err), err)
			}
			if strings.Contains(out, "kelvarn") || !strings.Contains(out, x.says) {
				t.Errorf("%s, %v: want %q and nothing it said in\n%s", name, args[3:], x.says, out)
			}
			if args[len(args)-1] == "--json" {
				continue
			}
			gw := "gateway    ok       " + addr + ": magpie 0.1.1, started as serve, pid 7"
			if x.root != magpie {
				gw = "gateway    unknown  " + addr + ": what answers there says no version of magpie's"
			}
			for _, want := range []string{gw, "\naccounts   unknown  " + x.says, "\naddresses  unknown  " + x.says, "\nsetup      unknown  " + x.says} {
				if !strings.Contains(out, want) {
					t.Errorf("%s: no %q in\n%s", name, want, out)
				}
			}
		}
		there.Close()
	}
	if _, err := runOut(t, "doctor", "p1"); exitOf(err) != 2 {
		t.Errorf("a word it doesn't know: %v, want exit 2", err)
	}
}

// What it prints: only what isn't as it should be or has something to say,
// each account under its provider when there is more than one, and a
// vendor's control characters never.
func TestDoctorText(t *testing.T) {
	now := time.Now()
	at := now.Add(-time.Hour).AddDate(0, 0, 3)
	out := doctorText(doctorReport{Findings: []gateway.Finding{
		{Check: "gateway", About: "127.0.0.1:3425", State: "ok", Why: "magpie v1, pid 7"},
		{Check: "accounts", About: "codex", Name: "ChatGPT", State: "ok", Why: "1 of its 2 accounts can serve now", Accounts: []gateway.FindingAccount{
			{Account: "codex/ab12", Can: "no", Why: "resting,\x1b[2J rate\nlimited", Until: &at}, {Account: "codex/cd34", Can: "yes"}}},
		{Check: "accounts", About: "rk", Name: "RK", State: "problem", Why: "signed out", Accounts: []gateway.FindingAccount{{Account: "rk/k1", Can: "no", Why: "signed out"}}},
		{Check: "accounts", About: "fine", Name: "Fine", State: "ok"},
	}}, now)
	want := "gateway    ok       127.0.0.1:3425: magpie v1, pid 7\n" +
		"accounts   problem  1 problem · by what magpie last read\n" +
		"  note     ChatGPT (codex): 1 of its 2 accounts can serve now\n" +
		"           codex/ab12: resting,[2J rate limited · until " + at.Format(time.DateTime) + "\n" +
		"  problem  RK (rk): signed out\n"
	if out != want {
		t.Errorf("got\n%s\nwant\n%s", out, want)
	}
}
