package cli

// magpie doctor: what of this computer's magpie doesn't work, and why,
// without sending a request or changing a file (Arobotmaster, #10922: is it
// the gateway, a provider, an account or the agent's config had meant
// trying each). The running magpie tells it (gateway.DoctorPath): only it
// knows who is resting, and the agents it hears from.

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/proc"
	pr "github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/termsafe"
	fmt "github.com/yetone/magpie/internal/termsafe/termfmt"
)

const doctorUsage = `usage: magpie doctor [--json] [--accounts] [--addr host:port]
  checks this computer's magpie, changing no file and asking no model: whether the
  gateway runs, each provider's address takes a connection, its accounts and keys can
  serve and until when those that can't rest, every listed model and group has someone to
  serve it, agents are still on what magpie set, reasoning levels are sent as listed, and
  the usage log can be written. Accounts and models are judged by what magpie last read;
  no usage or list is read again.
  At the end is a fingerprint of the setup, the same until the setup changes.
  --accounts  name each account and key. Without it they are told by their id, and emails,
              phone numbers, keys, public IP addresses and your name in a path are masked. Your
              providers' names and addresses are shown: look it over before you post it.
  --json      the same as one JSON object
  exit code: 0 nothing is wrong, 1 something is, 2 it couldn't be checked. What can't be
  told is "unknown", and is no reason for 1.`

// doctorChecks are the checks as they are printed, by Finding.Check.
var doctorChecks = []struct{ check, label string }{
	{"gateway", "gateway"}, {"reach", "addresses"}, {"accounts", "accounts"}, {"models", "models"},
	{"agents", "agents"}, {"effort", "reasoning"}, {"usage", "usage log"}, {"config", "setup"},
}

// doctorReport is what magpie doctor --json prints.
type doctorReport struct {
	Version  string            `json:"version"` // the magpie that serves; this command's own when none does
	State    string            `json:"state"`   // the worst of the findings
	Findings []gateway.Finding `json:"findings"`
}

func doctorCmd(args []string) error { return doctorTo(os.Stdout, args, time.Now()) }

func doctorTo(out io.Writer, args []string, now time.Time) error {
	asJSON, named := false, false
	var rest []string
	for _, a := range args {
		switch a {
		case "--json":
			asJSON = true
		case "--accounts":
			named = true
		default:
			rest = append(rest, a)
		}
	}
	base, err := clientBase("doctor", rest)
	if err != nil {
		return exitError{2, err}
	}
	gw, served := doctorGateway(base)
	if !named {
		gw = gateway.ForReport(gw) // a server's magpie may be on its public address
	}
	r := doctorReport{Version: served.Version, Findings: []gateway.Finding{gw}}
	if r.Version == "" {
		r.Version = gateway.Version
	}
	asked := false
	if gw.State == gateway.DoctorProblem {
		r.Findings = append(r.Findings, unasked("no magpie is running")...)
	} else if fs, err := askDoctor(base, named); err != nil {
		if served.Version == "" {
			// ServedAt takes any page that names magpie for one
			r.Findings[0].State, r.Findings[0].Why = gateway.DoctorUnknown, "what answers there says no version of magpie's: an old one, or another program"
		}
		r.Findings = append(r.Findings, unasked(err.Error())...)
	} else {
		asked, r.Findings = true, append(r.Findings, fs...)
	}
	r.State = worstOf(r.Findings)
	if asJSON {
		b, err := json.MarshalIndent(r, "", "  ")
		if err != nil {
			return exitError{2, err}
		}
		fmt.Fprintln(out, string(b))
	} else {
		fmt.Fprint(out, doctorText(r, now))
	}
	switch {
	case r.State == gateway.DoctorProblem:
		return exitError{code: 1}
	case !asked:
		return exitError{code: 2}
	}
	return nil
}

// unasked are the checks only a running magpie can make, unknown for why,
// and the usage log's, which any can.
func unasked(why string) []gateway.Finding {
	var out []gateway.Finding
	for _, c := range doctorChecks[1:] {
		f := gateway.Finding{Check: c.check, State: gateway.DoctorUnknown, Why: why}
		if c.check == "usage" {
			f = gateway.DoctorUsage()
		}
		out = append(out, f)
	}
	return out
}

func worstOf(fs []gateway.Finding) string {
	worst := gateway.DoctorOK
	for _, f := range fs {
		if f.State == gateway.DoctorProblem {
			return f.State
		}
		if f.State == gateway.DoctorUnknown {
			worst = f.State
		}
	}
	return worst
}

// doctorGateway is whether magpie answers at base, and who holds the port
// when it doesn't.
func doctorGateway(base string) (gateway.Finding, gateway.Served) {
	f := gateway.Finding{Check: "gateway", About: strings.TrimPrefix(base, "http://"), State: gateway.DoctorOK}
	s := gateway.ServedAt(base)
	if s.Running {
		words := []string{"magpie"}
		if s.Version != "" {
			words[0] += " " + s.Version
		}
		if s.Serves != "" {
			words = append(words, "started as "+s.Serves)
		}
		if s.Pid > 0 {
			words = append(words, "pid "+strconv.Itoa(s.Pid))
		}
		if s.Version != "" && gateway.Version != "" && s.Version != gateway.Version {
			words = append(words, "this command is "+gateway.Version)
		}
		f.Why = strings.Join(words, ", ")
		return f, s
	}
	f.State, f.Why = gateway.DoctorProblem, "no magpie answers there: open magpie, or run magpie serve"
	u, err := url.Parse(base)
	if err != nil {
		return f, s
	}
	port, err := strconv.Atoi(u.Port())
	if ip := net.ParseIP(u.Hostname()); err != nil || u.Hostname() != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return f, s // another computer's
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if h, ok := proc.PortHolder(ctx, port); ok {
		who := "pid " + strconv.Itoa(h.PID)
		if h.Name != "" {
			who = h.Name + " (" + who + ")"
		}
		f.Why = who + " holds the port, and doesn't answer as magpie: quit it, then open magpie, or run magpie serve"
	}
	return f, s
}

// doctorWait is how long the running magpie may take: every provider's
// address is tried in it.
const doctorWait = 45 * time.Second

// askDoctor is what the magpie at base finds; the error says in words why
// it couldn't be asked.
func askDoctor(base string, named bool) ([]gateway.Finding, error) {
	u := base + gateway.DoctorPath
	if named {
		u += "?accounts=1"
	}
	res, err := gateway.SelfClient(doctorWait).Get(u)
	if err != nil {
		return nil, errors.New("the running magpie didn't answer")
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, errors.New("the running magpie's answer was cut off")
	}
	if !gateway.DoctorAnswered(res) {
		// an older magpie's, or of another program there: no finding, and
		// none of its words, is told as doctor's
		if res.StatusCode == http.StatusOK || res.StatusCode == http.StatusNotFound {
			return nil, errors.New(olderGateway)
		}
		return nil, fmt.Errorf("the running gateway answered %s, and not with its checks: restart magpie, or update it if it still says so", strings.TrimSpace(strconv.Itoa(res.StatusCode)+" "+http.StatusText(res.StatusCode)))
	}
	if res.StatusCode != http.StatusOK {
		return nil, errors.New("the running magpie wouldn't say: " + pr.APIError(body, res.Status))
	}
	var got struct {
		Object string            `json:"object"`
		Data   []gateway.Finding `json:"data"`
	}
	if err := json.Unmarshal(body, &got); err != nil || got.Object != "list" || len(got.Data) == 0 {
		return nil, errors.New("the running magpie's answer can't be read")
	}
	return got.Data, nil
}

// doctorText is r as magpie doctor prints it: a line a check, and under it
// what isn't as it should be or has something to say. What a vendor or an
// agent wrote goes through termsafe.
func doctorText(r doctorReport, now time.Time) string {
	var b strings.Builder
	clean := func(s string) string { return strings.Join(strings.Fields(termsafe.Text(s)), " ") }
	until := func(t *time.Time) string {
		if t == nil {
			return ""
		}
		return " · until " + whenWords(*t, now)
	}
	line := func(label, state, s string) {
		fmt.Fprintln(&b, strings.TrimRight(fmt.Sprintf("%-10s %-8s %s", label, state, s), " "))
	}
	for _, c := range doctorChecks {
		var of []gateway.Finding
		for _, f := range r.Findings {
			if f.Check == c.check {
				of = append(of, f)
			}
		}
		if len(of) == 0 {
			continue
		}
		// one about the check as a whole has no name: it goes on its line
		head, bad, unknown := "", 0, 0
		for _, f := range of {
			switch {
			case f.Name == "":
				head = clean(f.Why)
			case f.State == gateway.DoctorProblem:
				bad++
			case f.State == gateway.DoctorUnknown:
				unknown++
			}
		}
		var said []string
		if bad > 0 {
			said = append(said, plural(bad, "problem"))
		}
		if unknown > 0 {
			said = append(said, strconv.Itoa(unknown)+" unknown")
		}
		if head != "" {
			said = append(said, head)
		}
		if len(said) == 0 {
			said = append(said, strconv.Itoa(len(of))+" checked")
		}
		if c.check == "accounts" && head == "" {
			said = append(said, "by what magpie last read")
		}
		switch c.check {
		case "gateway":
			said[0] = clean(of[0].About) + ": " + said[0]
		case "config":
			if id := clean(of[0].About); id != "" {
				said = []string{id, "\n" + strings.Repeat(" ", 20) + head}
			}
		}
		line(c.label, worstOf(of), strings.ReplaceAll(strings.Join(said, " · "), " · \n", "\n"))
		for _, f := range of {
			// an address that answers has nothing more to say
			if f.Name == "" || f.State == gateway.DoctorOK && (f.Why == "" || c.check == "reach") {
				continue
			}
			name := clean(f.Name)
			if id := clean(f.About); id != "" && id != name {
				name += " (" + id + ")"
			}
			state := f.State
			if state == gateway.DoctorOK {
				state = "note"
			}
			fmt.Fprintf(&b, "  %-8s %s: %s%s\n", state, name, clean(f.Why), until(f.Until))
			if len(f.Accounts) < 2 {
				continue
			}
			for _, a := range f.Accounts {
				if a.Why == "" {
					continue
				}
				who := clean(a.Account)
				if a.Name != "" {
					who = clean(a.Name) + " (" + who + ")"
				}
				fmt.Fprintf(&b, "           %s: %s%s\n", who, clean(a.Why), until(a.Until))
			}
		}
	}
	return b.String()
}
