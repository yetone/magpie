package provider

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

// A gateway key here can be held to a Remote magpie's own accounts
// (equinox0253 on Discord: A shares its ChatGPT accounts with B through
// a Remote magpie, and B shares them on by account, a key of B's for
// each). The key's entry is "<remote>/<its provider>/<id>", the account
// as the remote's /v1/magpie/accounts lists it. This magpie passes the
// hold on with every request it sends the remote (RemoteHeldHeader), and
// the remote holds the request to it within what this magpie's key for
// it allows there: it narrows, never widens. A remote that doesn't say
// it holds requests so (RemoteHoldsHeader, a magpie from before) is sent
// no request a key held to its accounts makes.

// RemoteAccountsPath is a magpie's list of its accounts and keys, the
// gateway's AccountsPath.
const RemoteAccountsPath = "/v1/magpie/accounts"

// RemoteHeldHeader carries, on a request to a Remote magpie, the
// accounts of its own the request is held to: "<provider>/<ref>" to use
// and "<provider>/!<ref>" to keep out, comma-separated. RemoteHoldsAsk
// alone asks only whether it would hold them.
const RemoteHeldHeader = "X-Magpie-Held-Accounts"

// RemoteHoldsHeader is a magpie's answer, on its reply to a request that
// carried RemoteHeldHeader, that it holds the request to those accounts.
const RemoteHoldsHeader = "X-Magpie-Holds-Accounts"

// RemoteHoldsAsk is RemoteHeldHeader's value that holds to nothing and
// only asks.
const RemoteHoldsAsk = "?"

// RemoteAccount is one of a Remote magpie's accounts or keys as its
// /v1/magpie/accounts lists it.
type RemoteAccount struct {
	Provider     string `json:"provider"`
	ProviderName string `json:"providerName"`
	ID           string `json:"id"`
	Kind         string `json:"kind"`
	Label        string `json:"label"`
	Plan         string `json:"plan"`
	On           bool   `json:"on"`
}

// remoteAccountsRead is a remote's list as last read, and whether it said
// it holds a request to its accounts.
type remoteAccountsRead struct {
	accounts []RemoteAccount
	holds    bool
	err      error
	at       time.Time
}

var remoteAccountsCache struct {
	sync.Mutex
	m map[string]remoteAccountsRead
}

// remoteAccountsFresh and remoteAccountsRetry are how long a read and a
// failed one are kept.
var (
	remoteAccountsFresh = 5 * time.Minute
	remoteAccountsRetry = 30 * time.Second
)

func remoteAccountsKey(p Provider) string {
	return strings.ToLower(p.ID) + "\x00" + p.Anthropic + "\x00" + keyID(p.Key)
}

// RemoteAccounts are the accounts and keys the Remote magpie p lists to
// its key, and whether it holds a request to some of them
// (RemoteHoldsHeader), read at most every few minutes.
func RemoteAccounts(ctx context.Context, p Provider) ([]RemoteAccount, bool, error) {
	if !p.IsRemoteMagpie() || p.Key == "" || p.Anthropic == "" {
		return nil, false, fmt.Errorf("%s is no Remote magpie with a key", cmp.Or(p.Name, p.ID))
	}
	k := remoteAccountsKey(p)
	c := &remoteAccountsCache
	c.Lock()
	r, ok := c.m[k]
	c.Unlock()
	if ok && (r.err == nil && time.Since(r.at) < remoteAccountsFresh || r.err != nil && time.Since(r.at) < remoteAccountsRetry) {
		return r.accounts, r.holds, r.err
	}
	r = readRemoteAccounts(ctx, p)
	if ctx.Err() != nil && r.err != nil {
		return nil, false, r.err // the caller gave up: nothing learnt
	}
	c.Lock()
	if c.m == nil {
		c.m = map[string]remoteAccountsRead{}
	}
	c.m[k] = r
	c.Unlock()
	return r.accounts, r.holds, r.err
}

func readRemoteAccounts(ctx context.Context, p Provider) remoteAccountsRead {
	ctx, cancel := context.WithTimeout(p.Via(ctx), remoteWait)
	defer cancel()
	out := remoteAccountsRead{at: time.Now()}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.Anthropic+RemoteAccountsPath, nil)
	if err != nil {
		out.err = err
		return out
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set(RemoteHeldHeader, RemoteHoldsAsk)
	p.signRemote(req, p.Key)
	res, err := p.Do(http.DefaultClient, req)
	if err != nil {
		out.err = fmt.Errorf("%s %s: %w", errRemoteUnreachable, remoteName(p), WithRemoteReachHint(p, err))
		return out
	}
	defer res.Body.Close()
	// said on any answer it gives, a key held from the list too
	out.holds = res.Header.Get(RemoteHoldsHeader) == "1"
	b, err := remoteBodyRead(ctx, p, res, 8<<20, errRemoteNoShare)
	if err != nil {
		out.err = err
		return out
	}
	var list struct {
		Data []RemoteAccount `json:"data"`
	}
	if err := json.Unmarshal(b, &list); err != nil {
		out.err = fmt.Errorf("%s: %w", remoteName(p), err)
		return out
	}
	for _, a := range list.Data {
		if a.Provider == "" || a.ID == "" || strings.Contains(a.ID, "/") || strings.Contains(a.Provider, ",") || strings.Contains(a.ID, ",") {
			continue
		}
		out.accounts = append(out.accounts, a)
	}
	return out
}

// RemoteHolds says the Remote magpie p holds a request to the accounts of
// its own RemoteHeldHeader names: it said so on its last answer, read
// again when that is old.
func RemoteHolds(ctx context.Context, p Provider) bool {
	_, holds, _ := RemoteAccounts(ctx, p)
	return holds
}

// ResolveRemoteAccount is the entry "<remote>/<provider>/<id>" a gateway
// key keeps for the Remote magpie remote's account or key ref of its
// provider pid: by its id or the name it is shown by, as the remote
// lists them. It fails for a remote that can't be read now, so a typo
// can't hold a key to nothing.
func ResolveRemoteAccount(remote, pid, ref string) (string, error) {
	p, err := Find(remote)
	if err != nil {
		return "", err
	}
	if !p.IsRemoteMagpie() {
		return "", fmt.Errorf("%s has no account %q", p.Name, pid+"/"+ref)
	}
	ctx, cancel := context.WithTimeout(context.Background(), remoteWait)
	defer cancel()
	as, _, err := RemoteAccounts(ctx, *p)
	if err != nil {
		return "", err
	}
	for _, a := range as {
		if strings.EqualFold(a.Provider, pid) && (strings.EqualFold(a.ID, ref) || strings.EqualFold(a.Label, ref)) {
			return p.ID + "/" + a.Provider + "/" + a.ID, nil
		}
	}
	return "", fmt.Errorf("%s has no account %q", p.Name, pid+"/"+ref)
}

// RemoteAccountNames maps the entry of each Remote magpie's account as
// last read ("<remote>/<provider>/<id>") to how it is shown,
// "<remote>/<provider>/<label>", as AccountNames does this magpie's. It
// reads nothing.
func RemoteAccountNames() map[string]string {
	out := map[string]string{}
	ps := All()
	c := &remoteAccountsCache
	c.Lock()
	defer c.Unlock()
	for _, p := range ps {
		if !p.IsRemoteMagpie() {
			continue
		}
		for _, a := range c.m[remoteAccountsKey(p)].accounts {
			out[p.ID+"/"+a.Provider+"/"+a.ID] = p.ID + "/" + a.Provider + "/" + cmp.Or(a.Label, a.ID)
		}
	}
	return out
}
