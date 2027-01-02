package agent

import (
	"crypto/sha256"
	"encoding/hex"
	"net"
	"net/url"
	"os"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/usage"
)

// keyAt is the key an agent that reaches the gateway at gw sends it. On
// this machine's loopback that is gateway.Token, which the gateway takes
// from this computer only; from another machine — a WSL distro under NAT,
// which asks Windows' address — the gateway turns a request without a
// named key away, so it is the LAN sharing key, while sharing is on
// (whqtian on Discord: omp, then OpenCode, in WSL were refused). At the
// address Windows has on a WSL network, which the gateway listens on while
// it is on loopback, it is the WSL key (gateway.WSLKey), sharing or not
// (zaidu259434 on X: Codex in WSL failed with sharing off). On this
// computer, while settings ask a key of its own callers too
// (gateway.KeyHere, mrchi110108 on X), it is the local key
// (gateway.OwnKey).
func keyAt(gw string) string {
	if k := genKeyAt(gw); k != "" {
		return k // a headless generation's own address (gen.go)
	}
	if onAnotherMachine(gw) {
		if gateway.OnWSLNet(gw) {
			if k := gateway.WSLKey(); k != "" {
				return k
			}
		}
		if k := access.LANSecret(); k != "" {
			edit.KnowKey(k) // it may be one the user chose
			return k
		}
		return gateway.Token
	}
	return gateway.OwnKey()
}

// KeyAt is keyAt, for what else magpie gives an agent that reaches the
// gateway at gw (the library's MCP servers relayed through it).
func KeyAt(gw string) string { return keyAt(gw) }

// ClientKeyAt is the key a command run on this computer (magpie mcp's
// bridges and image server, magpie tool) sends the gateway at base, which
// MAGPIE_GATEWAY may name. It is keyAt's only where base is this
// computer's own gateway: loopback, the address it listens at (URL,
// ClientURL, a pinned MAGPIE_ADDR), an address one of this computer's
// network cards has, Windows' on a WSL network, or a headless generation's
// own. Any other address is another computer, which is never handed this
// magpie's sharing key: with it, whoever runs that address could spend
// every subscription this magpie shares. There it is RemoteKeyEnv's, a
// gateway key of that computer's magpie, where the user gave one, or else
// the loopback token, which another computer's gateway refuses and which
// spends nothing here.
func ClientKeyAt(base string) string {
	if ownGateway(base) {
		return keyAt(base)
	}
	if k := strings.TrimSpace(os.Getenv(RemoteKeyEnv)); k != "" && strings.TrimRight(base, "/") == strings.TrimRight(os.Getenv("MAGPIE_GATEWAY"), "/") {
		return k
	}
	return gateway.Token
}

// RemoteKeyEnv is the variable a user gives the gateway key of the magpie on
// another computer in that MAGPIE_GATEWAY names (weixinzhuyi on Discord:
// `magpie mcp memory` pointed at a magpie on the LAN had no key it takes).
// It is a name of its own: MAGPIE_KEY and MAGPIE_GATEWAY_KEY hold this
// computer's key in the processes magpie gives them to (a plugin host, dsh),
// and theirs would go to that address with it.
const RemoteKeyEnv = "MAGPIE_REMOTE_KEY"

// ownGateway says base names this computer's gateway (ClientKeyAt).
func ownGateway(base string) bool {
	base = strings.TrimRight(base, "/")
	// read as the request reads it: "http://10.0.0.5:1@evil.example" goes
	// to evil.example, whatever a check reading the text before "@" says
	u, err := url.Parse(base)
	if err != nil || u.User != nil || u.Scheme != "http" && u.Scheme != "https" || u.Hostname() == "" {
		return false
	}
	if !onAnotherMachine(base) || genKeyAt(base) != "" || gateway.OnWSLNet(base) {
		return true
	}
	if base == strings.TrimRight(gateway.URL(), "/") || base == strings.TrimRight(gateway.ClientURL(), "/") {
		return true
	}
	ip := net.ParseIP(u.Hostname())
	if ip == nil {
		return false // a name, which DNS could point anywhere
	}
	return localIP(ip)
}

// localIP says one of this computer's network cards has ip; a var for
// the tests.
var localIP = func(ip net.IP) bool {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return false
	}
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.Equal(ip) {
			return true
		}
	}
	return false
}

// keyPathAt is the local key as the first segment of a path, for an agent
// that reaches the gateway at gw and sends a sign-in of its own as its key
// (Claude Science, Codex beside its ChatGPT sign-in), so can't be given
// one: "/"+the key while settings ask a key of this computer's callers and
// gw is this computer's own (keyAt is the local key), "" otherwise. The
// gateway takes it off the path (gateway.takeLocalPathKey).
func keyPathAt(gw string) string {
	if k := keyAt(gw); k != gateway.Token && k == gateway.LocalKeyMade() {
		return "/" + k
	}
	return ""
}

// keyedV1 is gw's /v1 for an agent magpie writes no key for (its auth is
// none, or it sends one magpie can't set): with the local key first in
// its path while one is asked here (keyPathAt), as Codex's.
func keyedV1(gw string) string {
	gw = strings.TrimRight(gw, "/")
	return gw + keyPathAt(gw) + "/v1"
}

// keyedV1 is keyedV1 for the agent at p.
func (p place) keyedV1() string { return keyedV1(p.gw()) }

// keyedAgentURL is gateway.AgentURL, the address that names the agent, for
// such an agent: with the local key before it as keyedV1's.
func keyedAgentURL(gw, id string) string {
	gw = strings.TrimRight(gw, "/")
	return gateway.AgentURL(gw+keyPathAt(gw), id)
}

// namedAtPath are the agents keyedAgentURL is called for: magpie writes
// each of them the address that names it, <gateway>/agent/<id>/v1
// (TestNamedAtPathListsEveryAgentURL keeps the list to the calls).
var namedAtPath = []string{"cindy", "craft-agents", "infinitary", "obsidian", "openbot", "popagent", "tinycast"}

// V1 is the /v1 address magpie writes for a, with no key in it: at the
// gateway as a reaches it (Gateway: a WSL distro's way to it), gw when it
// has no way of its own, and at the address that names it for an agent
// magpie gives one (namedAtPath). `magpie models <agent>` prints it: it
// printed gw's /v1 for every agent, where Infinitary's connection file
// says /agent/infinitary/v1 (Arobotmaster, #10853).
func (a *Agent) V1(gw string) string {
	if a.Gateway != nil {
		gw = a.Gateway()
	}
	gw = strings.TrimRight(gw, "/")
	if kind, _, _ := strings.Cut(a.ID, "@"); slices.Contains(namedAtPath, kind) {
		return gateway.AgentURL(gw, kind) + "/v1"
	}
	return gw + "/v1"
}

// sameAddress says u, an address read from an agent's config, is want, one
// magpie writes, with or without a local key in its path: written before a
// key was asked here, or since.
func sameAddress(u, want string) bool {
	return gateway.WithoutLocalKey(strings.TrimRight(u, "/")) == gateway.WithoutLocalKey(strings.TrimRight(want, "/"))
}

// gwKey is keyAt for the agent at p.
func (p place) gwKey() string { return keyAt(p.gw()) }

// agentKeyAt is keyAt for an agent whose key on this machine names it
// (gateway.TokenFor), for requests that carry nothing else of it.
func agentKeyAt(agent, gw string) string {
	k := keyAt(gw)
	if wk := gateway.WSLKeyMade(); k == wk && wk != "" {
		return wk + "-" + agent // the gateway reads it as TokenFor(agent)
	}
	if lk := gateway.LocalKeyMade(); k == lk && lk != "" {
		return lk + "-" + agent // as the WSL key's
	}
	if k != gateway.Token {
		return k
	}
	return gateway.TokenFor(agent)
}

// oldKeyNotice and unreadKeyNotice are what Chosen.Say has to say: replies
// with the old key in them are refused whole by the app (#11235), and there
// is no key to give.
var (
	oldKeyNotice    = newNotice("Still on its old key {key}: {agent} rejects any reply with that word in it. Edit the magpie connection there and paste the new key.")
	unreadKeyNotice = newNotice("{agent}'s key can't be read: {error}. Disconnect and connect again for a new one.")
)

// chosenIn is Agent.ChosenIn for the agent id, name to the user, that takes
// its key pasted at where.
func chosenIn(id, name, where string) Chosen {
	k, err := pastedKey(id)
	c := Chosen{Where: where, Key: k, Err: err}
	if err != nil {
		// Windows ends its own errors with a full stop
		c.Say = unreadKeyNotice.say("agent", name, "error", strings.TrimSuffix(err.Error(), "."))
	} else if old := gateway.AppKeyOld(id); old != "" {
		c.Old = true
		c.Say = oldKeyNotice.say("key", old, "agent", name)
	}
	return c
}

// pastedKey is the key the user types into an app that takes it in its own
// form (Agent.ChosenIn): one made for the app alone (gateway.AppKey),
// whether or not a key is asked here, so turning that on or off doesn't end
// the one pasted; the sharing key where MAGPIE_ADDR pins the gateway beyond
// loopback, as agentKeyAt.
func pastedKey(agent string) (string, error) {
	if k := agentKey(agent); !namedKey(k, agent) {
		return k, nil
	}
	return gateway.AppKey(agent)
}

// hereKey is keyAt for the gateway's own address, gateway.URL(): an agent
// on this machine given that address sends the gateway's own token, unless
// MAGPIE_ADDR pins it to an address beyond loopback, which the gateway
// takes only a named key from (#1647, ggbdpq).
func hereKey() string { return keyAt(gateway.URL()) }

// agentKey is agentKeyAt for the gateway's own address, as hereKey.
func agentKey(agent string) string { return agentKeyAt(agent, gateway.URL()) }

// ourKey says k is a key magpie gives an agent: gateway.Token, the LAN
// sharing key one that reaches the gateway from elsewhere is given, the
// WSL key one in a WSL distro under NAT is, or the local key one on this
// computer is while a key is asked of it (gateway.LocalKey), kept so after
// that is turned off again.
func ourKey(k string) bool {
	if k == gateway.Token {
		return true
	}
	return k != "" && (k == access.LANSecret() || k == gateway.WSLKeyMade() || k == gateway.LocalKeyMade())
}

// givenKey says k is a key magpie gives agent: ourKey's or namedKey's.
func givenKey(k, agent string) bool {
	return ourKey(k) || namedKey(k, agent)
}

// namedKey says k is a key magpie gives agent by name: gateway.TokenFor it,
// or the WSL or local key naming it (agentKeyAt's), so one written while a
// key was asked here, or before, is still magpie's once that is turned off
// or on. Aside counts only these as its own; a bare shared token in its
// provider is the user's.
func namedKey(k, agent string) bool {
	if k == gateway.TokenFor(agent) {
		return true
	}
	for _, m := range []string{gateway.WSLKeyMade(), gateway.LocalKeyMade()} {
		if m != "" && k == m+"-"+agent {
			return true
		}
	}
	return false
}

// sealedKey ends a stash key holding a sum of the key magpie sealed into
// an agent's own store, which it can't read back (Avibe's Model Hub, Kun's
// credential store), so a key asked here, turned on or off, reaches it
// (setAgain keeps it).
const sealedKey = ".sealed_key"

func keySum(k string) string {
	s := sha256.Sum256([]byte(k))
	return hex.EncodeToString(s[:8])
}

// sealedStale says the key magpie sealed for agent, noted under stash key
// k, isn't agentKey(agent), the one it gives now. One sealed before magpie
// noted it is the one it gave then, before a key was asked here.
func sealedStale(k, agent string) bool {
	want := agentKey(agent)
	if had := unstashPeek(k); had != "" {
		return had != keySum(want)
	}
	lk := gateway.LocalKeyMade()
	return lk != "" && strings.HasPrefix(want, lk)
}

// sealedNote notes agentKey(agent) as the key sealed under stash key k.
func sealedNote(k, agent string) {
	stash(map[string]string{k: keySum(agentKey(agent))})
}

// gatewayTakes says the gateway would authenticate a request carrying k: a
// caller key of this magpie's own (one issued, or a value the user brought),
// so an agent holding it in its store of its own still goes through magpie
// (#1332). A key of another magpie's, which this gateway would refuse, is
// not.
func gatewayTakes(k string) bool {
	who, ok := access.Authenticate(k)
	// Magpie Browser's key reaches no model, so an agent holding it
	// doesn't go through magpie
	return ok && !who.Browser
}

// gatewayKey says want is a key magpie gives an agent for its gateway:
// gateway.Token, the LAN sharing key, the WSL or local key, or one naming
// the agent (gateway.TokenFor, or the WSL or local key's).
func gatewayKey(want string) bool {
	if ourKey(want) || strings.HasPrefix(want, gateway.Token+"-") && !strings.ContainsAny(want, "/:") {
		return true
	}
	for _, k := range []string{gateway.WSLKeyMade(), gateway.LocalKeyMade()} {
		if k != "" && strings.HasPrefix(want, k+"-") && !strings.ContainsAny(want, "/:") {
			return true
		}
	}
	return false
}

// keyHolds says the value v an agent's config has where magpie wrote want
// still reaches magpie: want itself, or, where want is magpie's key for its
// gateway, a key of the gateway's own the user put there instead (Gateway
// keys), which the gateway takes just the same (PaulT on Discord: Hermes
// with a key of his own was said not to go through magpie).
func keyHolds(v, want string) bool {
	return v == want || v != "" && gatewayKey(want) && gatewayTakes(v)
}

// keyLetIn says the value v of an agent's key field, where magpie wrote
// want, still gets its requests into the gateway as that agent's though it
// isn't magpie's own (keyHolds): the gateway asks this computer's callers for
// no key (gateway.KeyHere), and v is a keyless token as want is
// (gateway.TokenFor) that the gateway reads as the same agent (usage.AgentOf).
// Hexguu on X: Open Code Review's api_key read "magpie-opencodereview", which
// works, and magpie said its gateway wouldn't take it. Any other value is
// still told of: the plain token names no agent, and a real key may be one
// the gateway doesn't take. Only for what Check says (wiringOff): a
// sync still writes magpie's.
func keyLetIn(v, want string) bool {
	if w, ok := strings.CutPrefix(want, "Bearer "); ok {
		if v, ok = strings.CutPrefix(v, "Bearer "); !ok {
			return false
		}
		want = w
	}
	was, ok := keyless(want)
	is, same := keyless(v)
	if !ok || !same || gateway.KeyHere() {
		return false
	}
	return usage.AgentOf(is) == usage.AgentOf(was)
}

// keyless is the agent a keyless token names (gateway.TokenFor). One of
// several of an agent (codex#work, codex@wsl:Ubuntu) is told apart by the
// whole of it, so it is none here.
func keyless(token string) (string, bool) {
	name, ok := strings.CutPrefix(token, gateway.Token+"-")
	return name, ok && name != "" && !strings.ContainsAny(name, "/:# ")
}

// keyField says the setting k holds a key, not a name or an address: a
// provider's name is "magpie" too, gateway.Token's own word.
func keyField(k string) bool {
	k = strings.ToLower(k)
	if strings.HasPrefix(k, "key.") { // a list of keys (AstrBot)
		return true
	}
	k = k[strings.LastIndexByte(k, '.')+1:]
	for _, w := range []string{"key", "token", "authorization"} {
		if strings.HasSuffix(k, w) || strings.HasSuffix(k, w+"s") {
			return true
		}
	}
	return false
}
