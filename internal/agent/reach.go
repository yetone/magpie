package agent

import (
	"cmp"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/netguard"
	"github.com/yetone/magpie/internal/netproxy"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/wslrun"
)

// An agent pointed at magpie by an address other than this machine's
// loopback — this machine's Codex at Windows as WSL sees it or a forward of
// the user's (#816), an agent in a WSL distro under NAT — is connected by
// its config alone; whether anything answers there is another matter
// (#1013: a portproxy gone after a reboot, the Agents page still said
// connected). Drift asks: each such address is tried from here, in the
// background, and one that doesn't answer while the gateway does on
// loopback is told (Drift kind "unreachable"), with what listens there.

// reachAge is how long an answer is taken as it is: Drift is asked every
// few seconds while the window is up, a probe at most this often.
var reachAge = 20 * time.Second

// reachProbe says whether anything HTTP answers at base: any status will
// do (a gateway shared on the network answers 401 to no key), a refused or
// timed-out connection doesn't. A var for tests.
var reachProbe = realReachProbe

func realReachProbe(base string) bool {
	// a certificate magpie made itself isn't one this computer trusts, and
	// whether something answers is all that is asked here
	c := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, DialContext: netguard.Dial(nil)}}
	res, err := c.Get(strings.TrimSuffix(base, "/") + "/v1/models")
	if err != nil {
		return false
	}
	res.Body.Close()
	return true
}

// magpieProbe says whether base answers as this magpie's gateway: GET
// base/ is 200 with {"name":"magpie"} (the gateway's info), as it is
// through a reverse proxy that forwards base to it, and proves it is this
// magpie, not another one: a magpie on a server of the user's answers as
// magpie too (Alex on Discord: the cloud magpie in Nowledge Mem read as
// connected here). A var for tests.
var magpieProbe = realMagpieProbe

func realMagpieProbe(base string) bool {
	c := &http.Client{Timeout: 3 * time.Second}
	u, nonce := selfAsk(base)
	res, err := c.Get(u)
	if err != nil {
		return false
	}
	return answersAsMagpie(res, nonce)
}

// selfAsk is the URL of base's info asking whether it is this magpie
// (gateway.SelfProof), and the nonce asked with.
func selfAsk(base string) (u, nonce string) {
	b := make([]byte, 16)
	rand.Read(b)
	nonce = hex.EncodeToString(b)
	return strings.TrimSuffix(base, "/") + "/?" + gateway.SelfParam + "=" + nonce, nonce
}

// answersAsMagpie: res, closed here, is this magpie's gateway's info (GET
// /?self=nonce): named magpie, with this magpie's proof for nonce. Another
// magpie, or one from before the proof, names itself without it.
func answersAsMagpie(res *http.Response, nonce string) bool {
	defer res.Body.Close()
	var info struct {
		Name string `json:"name"`
		Self string `json:"self"`
	}
	return res.StatusCode == http.StatusOK && json.NewDecoder(res.Body).Decode(&info) == nil && info.Name == "magpie" && gateway.IsSelfProof(nonce, info.Self)
}

// magpieAt is whether base answers as magpie (magpieProbe), and whether
// that is known yet: the last probe's answer, a new one started in the
// background as reachable does, never waited for. A var for tests, which
// are told no without a probe.
var magpieAt = func(base string) (ok, known bool) {
	return probed("magpie "+base, func() bool { return magpieProbe(base) })
}

// proxyBase is v, the address an agent's config names where magpie wrote
// want, with want's path (/v1 where want has it) cut off its end, when
// that can be another way to magpie: a URL on another machine or a name,
// such as a company's reverse proxy in front of the gateway (davisjiahao,
// #1985: https://ai.corp.example/magpie forwarding to 127.0.0.1:3425), or
// one on this machine's loopback with a path of its own before magpie's (a
// compliance proxy's http://127.0.0.1:8788/claude-code-anthropic/<route>).
// One on loopback with none is magpie's own on an older port, never
// another way to it.
func proxyBase(v, want string) (string, bool) {
	w, err := url.Parse(want)
	if err != nil || (w.Scheme != "http" && w.Scheme != "https") || w.Host == "" {
		return "", false
	}
	base, ok := strings.CutSuffix(strings.TrimSuffix(strings.TrimSpace(v), "/"), strings.TrimSuffix(w.Path, "/"))
	if !ok || !onAnotherMachine(base) && !loopbackWithPath(base) {
		return "", false
	}
	if u, err := url.Parse(base); err != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", false
	}
	return base, true
}

// loopbackWithPath says base is an http(s) address on this machine's
// loopback with a path: a local proxy's route, never the gateway's own
// address, which has none but the local key magpie puts first in it for
// an agent that can't send the key (keyPathAt).
func loopbackWithPath(base string) bool {
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || onAnotherMachine(base) {
		return false
	}
	p := strings.Trim(u.Path, "/")
	return p != "" && !gateway.LocalKeySegment(p)
}

// reachesMagpie says v reaches magpie another way (proxyBase) whose root
// answers as magpie. Until it has been tried it is taken as reaching
// magpie, as an address not yet tried isn't unreachable either: telling
// drift first would offer Reconnect, which writes the proxy away.
func reachesMagpie(v, want string) bool {
	if chainsToGateway(v, want) || gatewaySpelled(v, want) {
		return true
	}
	base, ok := proxyBase(v, want)
	if !ok {
		return false
	}
	ok, known := magpieAt(base)
	return ok || !known
}

// gatewaySpelled says v is want, magpie's gateway, spelled another way:
// without the /v1 magpie writes, or with localhost for 127.0.0.1. The
// gateway answers a model's calls with and without /v1, so requests sent
// there are magpie's already: the Agents page told a user whose Open Code
// Review had the address without it that it no longer went through magpie
// (Hexguu on X). On another port it is another gateway's, or an older one.
func gatewaySpelled(v, want string) bool {
	norm := func(u string) string {
		u = strings.TrimRight(strings.TrimSpace(u), "/")
		return strings.Replace(u, "://localhost:", "://127.0.0.1:", 1)
	}
	v, want = norm(v), norm(want)
	bare, ok := strings.CutSuffix(want, "/v1")
	return v != "" && (sameAddress(v, want) || ok && sameAddress(v, bare))
}

// surelyMagpie is reachesMagpie once magpie has answered there: what a
// write that keeps the address waits for (magpieAsked), so a relay not yet
// tried never gets magpie's model or key.
func surelyMagpie(v, want string) bool {
	if chainsToGateway(v, want) {
		return true
	}
	base, ok := proxyBase(v, want)
	if !ok {
		return false
	}
	ok, known := magpieAt(base)
	return ok && known
}

// chainsToGateway says v is a proxy on this machine's loopback that names
// want, magpie's gateway, as its upstream at the end of its path:
// billion-context's http://127.0.0.1:18787/bili/http://127.0.0.1:3425
// (its Claude Code lane, which the Library's billion-context tab installs;
// also /bili/anthropic/<upstream>, and bili start's 8787). Its requests
// reach magpie whether or not the proxy answers GET / as magpie: a bili
// lane runs only beside its agent, and magpieProbe asked it while it was
// down, so the Agents page told drift and Reconnect wrote the gateway over
// the user's billion-context (33sczf on X). No probe is needed, as the
// upstream is the gateway itself.
func chainsToGateway(v, want string) bool {
	v = strings.TrimSuffix(strings.TrimSpace(v), "/")
	if !loopbackWithPath(v) {
		return false
	}
	u, err := url.Parse(v)
	if err != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	rest := u.Path
	i := strings.Index(rest, "/http://")
	if j := strings.Index(rest, "/https://"); j >= 0 && (i < 0 || j < i) {
		i = j
	}
	if i < 0 {
		return false
	}
	up, err := url.Parse(rest[i+1:])
	if err != nil {
		return false
	}
	w, err := url.Parse(strings.TrimSuffix(want, "/"))
	if err != nil {
		return false
	}
	// want on another machine is the gateway as an agent in a NAT WSL
	// distro reaches it (Windows' address there, 172.x): bili runs in the
	// distro beside its agent (bili_wsl.go), on the distro's loopback,
	// and forwards to that address itself. Only that very host is magpie.
	if onAnotherMachine(want) || onAnotherMachine(rest[i+1:]) {
		if !onAnotherMachine(want) || !strings.EqualFold(up.Hostname(), w.Hostname()) {
			return false
		}
	}
	return up.Scheme == w.Scheme && up.Port() == w.Port() && up.Port() != "" &&
		strings.TrimSuffix(up.Path, "/") == strings.TrimSuffix(w.Path, "/") &&
		up.User == nil && up.RawQuery == ""
}

// biliLaneRE is billion-context's lane in front of an address, as bili
// writes it (isBiliClaudeBaseUrl in its dist): its proxy on this
// machine's loopback, /bili/, a protocol bili names (anthropic/) or none,
// then the http(s) address it forwards to.
var biliLaneRE = lazyre.New(`^(https?://(?:127\.0\.0\.1|localhost|\[::1\]):\d{1,5}/bili/(?:[a-z][a-z0-9-]*/)?)(https?://\S+)$`)

// biliLane splits v, an address behind billion-context's lane
// (http://127.0.0.1:18787/bili/https://api.anthropic.com), into the lane
// (http://127.0.0.1:18787/bili/) and the address bili forwards to. bili
// reads its upstream from the path alone, so the gateway's address in
// that place is bili forwarding to magpie. A lane in front of another
// lane is split at the first, so writing the gateway after it leaves one.
func biliLane(v string) (prefix, upstream string, ok bool) {
	m := biliLaneRE.FindStringSubmatch(strings.TrimSpace(v))
	if m == nil {
		return "", "", false
	}
	return m[1], m[2], true
}

// biliToMagpie is the lane (biliLane) in front of v when what bili
// forwards to is on this machine: magpie's own provider in an agent's
// config behind bili's lane, at the gateway's address before its port
// moved (Rewire). "" for any other v.
func biliToMagpie(v string) string {
	p, up, ok := biliLane(v)
	if !ok || onAnotherMachine(up) {
		return ""
	}
	return p
}

// magpieAsked is magpieAt waited for, for a write: base, not asked yet, is
// asked now (probedNow), so what the write
// reads after is magpie's answer there. Unasked, surelyMagpie is no, and
// the first write in a magpie just started, the CLI's, took a proxy to
// magpie for the user's own endpoint (#1985). One answered before, at any
// age, is what the write goes by, as the reads do.
func magpieAsked(base string) {
	if _, known := magpieAt(base); !known {
		probedNow("magpie "+base, func() bool { return magpieProbe(base) })
	}
}

var reach struct {
	sync.Mutex
	m map[string]reachAnswer
}

type reachAnswer struct {
	at       time.Time // when the last probe finished; zero: none yet
	ok, busy bool
}

// reachable is what the last probe of base said, and whether there is one
// (known); a probe older than reachAge, or none, is started in the
// background and never waited for, so Drift stays quick.
func reachable(base string) (ok, known bool) {
	probe := reachProbe
	return probed(base, func() bool { return probe(base) })
}

// probed is reachable for any probe, kept under key: its last answer, and
// whether there is one, with a new one started in the background when
// that is older than reachAge.
func probed(key string, probe func() bool) (ok, known bool) {
	reach.Lock()
	defer reach.Unlock()
	if reach.m == nil {
		reach.m = map[string]reachAnswer{}
	}
	a := reach.m[key]
	if !a.busy && time.Since(a.at) > reachAge {
		a.busy = true
		reach.m[key] = a
		go func() {
			ok := probe()
			reach.Lock()
			reach.m[key] = reachAnswer{at: time.Now(), ok: ok}
			reach.Unlock()
		}()
	}
	return a.ok, !a.at.IsZero()
}

// probedNow is probed waited for: the last answer while it is fresh, else
// one asked now, which the next probed of key gets too.
func probedNow(key string, probe func() bool) bool {
	reach.Lock()
	a := reach.m[key]
	reach.Unlock()
	if !a.at.IsZero() && time.Since(a.at) <= reachAge {
		return a.ok
	}
	ok := probe()
	reach.Lock()
	if reach.m == nil {
		reach.m = map[string]reachAnswer{}
	}
	reach.m[key] = reachAnswer{at: time.Now(), ok: ok}
	reach.Unlock()
	return ok
}

// offLoopback: base is an http(s) address on a host other than this
// machine's loopback and the gateway's own.
func offLoopback(base string) bool {
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return false
	}
	h := u.Hostname()
	if h == "localhost" || sameHost(base, gateway.URL()) {
		return false
	}
	ip := net.ParseIP(h)
	return ip == nil || !ip.IsLoopback()
}

// pointedAt is the gateway's address in the agent's config: where it is
// kept apart from gateway.URL (this machine's Codex), a WSL distro's way to
// it, else "".
func (a *Agent) pointedAt() string {
	switch {
	case a.reach != nil:
		return a.reach()
	case a.Gateway != nil:
		return a.Gateway()
	}
	return ""
}

// what unreachable says, each sentence a notice, joined by spaces
var (
	noticeWSLShut      = newNotice("{agent} is pointed at magpie at {addr}, where magpie listens for WSL, but nothing answers there from WSL {distro}: Windows' firewall keeps WSL out.")
	noticeWSLAllow     = newNotice("Allow magpie in when Windows asks, or, in PowerShell as administrator: {command}.")
	noticeWSLMirrored  = newNotice("On Windows 11, networkingMode=mirrored under [wsl2] in %UserProfile%\\.wslconfig lets WSL reach magpie at 127.0.0.1 instead.")
	noticeWSLElsewhere = newNotice("{agent} is pointed at magpie at {addr}, where nothing answers from WSL {distro}, but magpie answers it at {to}: Use {host} points {agent} there.")
	noticeWSLMoved     = newNotice("WSL {distro} reaches Windows at {to} now, not {addr} as before: Use {host} points {agent} there.")
	noticeWSLNat       = newNotice("Under WSL's NAT networking, Windows as WSL sees it reaches magpie only while something listens on {host}: magpie itself with Settings › Network and sharing › Share on local network on (it then listens on every address, and asks other computers for a gateway key), or a forward of your own (netsh interface portproxy, which may need setting up again after Windows restarts).")
	noticeWSLPort      = newNotice("Once it answers here and WSL still can't connect, Windows' firewall may be keeping WSL out: allow the port {port} for the WSL network.")
	noticeNoAnswer     = newNotice("{agent} is pointed at magpie at {addr}, where nothing answers from this computer, though magpie answers at {url}.")
	noticeForwardGone  = newNotice("Whatever forwarded {host} to magpie isn't listening now; start it again, or point {agent} at {url}.")
)

// unreachable is the drift of an agent pointed at an address off loopback
// that doesn't answer from here while the gateway answers on loopback; nil
// when it answers, isn't asked yet, or the gateway itself is down (then
// nothing would, and that is no fault of the address).
func (a *Agent) unreachable(on Field, now string) *Drift {
	addr := a.pointedAt()
	if !offLoopback(addr) {
		return nil
	}
	// both asked at once, so one round of probes settles it
	inside := a.reachFrom != nil && gateway.OnWSLNet(addr)
	var ok, known bool
	if inside {
		ok, known = a.reachFrom(addr)
	} else {
		ok, known = reachable(addr)
	}
	up, upKnown := reachable(gateway.URL())
	if ok || !known || !up || !upKnown {
		return nil
	}
	d := &Drift{Kind: "unreachable", Field: on.Key, Now: now, Want: now, Addr: addr}
	host := strings.TrimPrefix(strings.TrimPrefix(addr, "http://"), "https://")
	if inside {
		// magpie listens there itself (gateway/wsl.go): what keeps WSL out
		// is Windows' firewall
		d.Detail = strings.Join([]string{
			noticeWSLShut.say("agent", a.Name, "addr", addr, "distro", a.WSL),
			noticeWSLAllow.say("command", wslFirewallCommand()),
			noticeWSLMirrored.String(),
		}, " ")
		if to, distro := wslMovedFrom(addr); to != "" {
			// another of Windows' addresses answers from WSL (wslFindVia)
			d.Move = to
			d.Detail = noticeWSLElsewhere.say("agent", a.Name, "addr", addr, "distro", distro, "to", to, "host", hostOf(to))
		}
		return d
	}
	said := []string{noticeNoAnswer.say("agent", a.Name, "addr", addr, "url", gateway.URL())}
	if a.WSL != "" || runtime.GOOS == "windows" {
		said = append(said, noticeWSLNat.say("host", host), noticeWSLPort.say("port", gateway.Port()), noticeWSLMirrored.String())
	} else {
		said = append(said, noticeForwardGone.say("host", host, "agent", a.Name, "url", gateway.URL()))
	}
	if to, distro := wslMovedFrom(addr); to != "" {
		d.Move = to
		said = append(said, noticeWSLMoved.say("distro", distro, "to", to, "addr", addr, "host", hostOf(to), "agent", a.Name))
	}
	d.Detail = strings.Join(said, " ")
	return d
}

// wslFirewallCommand lets magpie in from WSL's networks through Windows'
// firewall, for an administrator's PowerShell. WSL's network is a Public
// one, so a rule for Private networks only (what Windows' own prompt
// offers ticked) doesn't do.
func wslFirewallCommand() string {
	exe, err := os.Executable()
	if err != nil || exe == "" {
		exe = "magpie.exe"
	}
	return "New-NetFirewallRule -DisplayName 'magpie (WSL)' -Direction Inbound -Action Allow -Profile Any -InterfaceAlias 'vEthernet (WSL*)' -Program " + proc.PowerShellQuote(exe)
}

// wslMovedFrom is the address a WSL distro reaches Windows at now, when
// base is on one it reached Windows at before (its networking's address
// changed since, or it is in mirrored or consomme networking now, where
// that is 127.0.0.1), and that distro's name; "" otherwise. A host no
// distro was seen at is the user's own, and is never offered to be moved.
func wslMovedFrom(base string) (to, name string) {
	u, err := url.Parse(base)
	if err != nil {
		return "", ""
	}
	h, port := u.Hostname(), u.Port()
	wsl.Lock()
	defer wsl.Unlock()
	for n, d := range wsl.seen {
		if d == nil {
			continue
		}
		loopback := wslrun.HostLoopback(d.Net)
		host := d.host()
		if !loopback && (host == "" || host == h) {
			continue
		}
		// the WSL network's address, passed over for a via (wslFindVia),
		// is one it reached Windows at before too
		if !slices.Contains(d.Was, h) && (loopback || h != d.Gateway) {
			continue
		}
		if loopback {
			return gateway.URL(), n
		}
		if port == "" {
			port = gateway.Port()
		}
		return "http://" + net.JoinHostPort(host, port), n
	}
	return "", ""
}

// proxied is the drift of an agent whose requests for the gateway go
// through a proxy that doesn't pass them on to it, while the gateway
// answers here; nil when they get there, or it isn't known yet.
func (a *Agent) proxied(on Field, now string) *Drift {
	if a.viaProxy == nil {
		return nil
	}
	// with no proxy in the way, nothing is tried; with one, both are asked
	// at once, so one round of probes settles it
	ok, known, proxy, from := a.viaProxy()
	if proxy == "" {
		return nil
	}
	up, upKnown := reachable(gateway.URL())
	if ok || !known || !up || !upKnown {
		return nil
	}
	base := cmp.Or(a.pointedAt(), gateway.URL())
	return &Drift{Kind: "proxied", Field: on.Key, Now: now, Want: now, Addr: netproxy.Redact(proxy), Detail: codexProxiedDetail(base, proxy, from)}
}

// answeredElsewhere is the drift of an agent whose newest model request
// was answered at the gateway's address, since magpie set it and while
// this gateway was up, but never reached the gateway: something between
// them answered it, most likely a proxy magpie can't see (one set in the
// terminal the agent runs in), so it is "proxied", told how to fix it,
// rather than "bypassed", which says a restart helps when it doesn't
// (linrongbin16 on Discord). A request the gateway saw is answered within
// answeredWithin, so one seen in that stretch before the answer may have
// been it.
func (a *Agent) answeredElsewhere(on Field, now string, applied time.Time) *Drift {
	at, to, status := a.Answered(applied)
	if at.IsZero() || !at.After(started) || !at.After(applied) {
		return nil
	}
	if !sameHost(to, gateway.URL()) && !sameHost(to, a.pointedAt()) {
		return nil
	}
	if !lastSeen(a.ID).Before(at.Add(-answeredWithin)) {
		return nil
	}
	if up, known := reachable(gateway.URL()); !up || !known {
		return nil
	}
	return &Drift{Kind: "proxied", Field: on.Key, Now: now, Want: now, Detail: unseenProxyDetail(a.Name, to, status, at, codexProxyOS == "windows" && a.WSL == "")}
}

// answeredWithin is the longest a request that reached the gateway waits
// for its answer's status, past which one with nothing seen before it
// wasn't the gateway's.
const answeredWithin = 10 * time.Minute
