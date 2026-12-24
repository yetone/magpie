package plugin

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"sync"

	"github.com/yetone/magpie/internal/lazyre"
)

// quietHosts are, in one round of installs and updates, the hosts that
// sent nothing (wentSilent), each with the plugins that heard nothing from
// it since it last answered one. Asked again for each plugin it has, a
// host that is down would be waited for minutes at a time, one plugin
// after another (#11353).
type quietHosts struct {
	// after is how many other plugins hear nothing from a host before it
	// isn't asked for the next one
	after  int
	mu     sync.Mutex
	silent map[string][]string
}

type quietKey struct{}

func withQuietHosts(ctx context.Context, after int) context.Context {
	return context.WithValue(ctx, quietKey{}, &quietHosts{after: after, silent: map[string][]string{}})
}

// OneRound is ctx for updates magpie makes by itself, one after another: a
// host that sent nothing for one plugin isn't asked for the others until
// the next round.
func OneRound(ctx context.Context) context.Context { return withQuietHosts(ctx, 1) }

// hostQuiet is a host not asked for a plugin, as it sent nothing for
// another in the same round.
type hostQuiet struct{ host, plugin string }

func (e *hostQuiet) Error() string {
	return fmt.Sprintf("%s sent nothing for %s, so it wasn't asked for this one too", e.host, e.plugin)
}

// askHost runs ask, which has something of plugin name from the host spec
// comes from, unless that host is quiet in ctx's round, and notes there
// whether it answered.
func askHost(ctx context.Context, spec, name string, ask func() error) error {
	q, _ := ctx.Value(quietKey{}).(*quietHosts)
	if q == nil {
		return ask()
	}
	host := downloadHost(ctx, spec)
	if err := q.quiet(host, name); err != nil {
		return err
	}
	err := ask()
	if ctx.Err() == nil {
		q.note(ctx, host, name, err)
	}
	return err
}

func (q *quietHosts) quiet(host, name string) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	others := slices.DeleteFunc(slices.Clone(q.silent[host]), func(n string) bool { return n == name })
	if host == "" || len(others) < q.after {
		return nil
	}
	return &hostQuiet{host, others[0]}
}

// note keeps what asking host for name came to. A host that answered,
// whatever it said, isn't quiet; one that couldn't be reached at once says
// nothing either way.
func (q *quietHosts) note(ctx context.Context, host, name string, err error) {
	silent := wentSilent(err) || errors.Is(err, context.DeadlineExceeded)
	asLast(name, silent)
	if !silent && unanswered(err) {
		return
	}
	if silent {
		host = silentHost(ctx, host, err)
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if !silent {
		delete(q.silent, host)
	} else if !slices.Contains(q.silent[host], name) {
		q.silent[host] = append(q.silent[host], name)
	}
}

// lastSilent are the plugins that heard nothing when they were last asked
// for in a round. The next one asks for them last (SilentLast): a package
// its registry never answers for would have that registry skipped for all
// the others, every round.
var (
	lastSilentMu sync.Mutex
	lastSilent   = map[string]bool{}
)

func asLast(name string, silent bool) {
	lastSilentMu.Lock()
	defer lastSilentMu.Unlock()
	if silent {
		lastSilent[name] = true
	} else {
		delete(lastSilent, name)
	}
}

// SilentLast is xs with those whose plugin heard nothing the last time at
// the end, in the same order otherwise.
func SilentLast[T any](xs []T, name func(T) string) []T {
	lastSilentMu.Lock()
	defer lastSilentMu.Unlock()
	var first, last []T
	for _, x := range xs {
		if lastSilent[name(x)] {
			last = append(last, x)
		} else {
			first = append(first, x)
		}
	}
	return append(first, last...)
}

func silentLast(es []Entry) []Entry {
	return SilentLast(es, func(e Entry) string { return Name(e.Spec) })
}

// downloadHost is the host Bun downloads spec's package from: its git
// repository's, or the registry's, as ctx's bun is told it. "" when it
// can't be told.
func downloadHost(ctx context.Context, spec string) string {
	if IsGit(spec) {
		gh, remote, _ := gitSource(spec)
		if gh != "" {
			return "github.com"
		}
		return hostIn(remote)
	}
	name := Name(spec)
	if scope, _, ok := strings.Cut(name, "/"); ok && strings.HasPrefix(scope, "@") {
		for _, rc := range npmrcs() {
			if u, err := CleanRegistry(rc.scopes[scope]); err == nil && u != "" {
				return hostIn(u)
			}
		}
	}
	r := Registry()
	if r.From == FromChina && ctx.Value(npmOwnKey{}) != nil {
		return hostIn(npmDefault)
	}
	return hostIn(r.URL)
}

func hostIn(u string) string {
	p, err := url.Parse(u)
	if err != nil {
		return ""
	}
	return p.Host
}

// bunTimedOut names the package Bun gave up on, gitTimedOut the address
// git did.
var (
	bunTimedOut = lazyre.New(`(?m)^\s*error: Timeout downloading (?:package manifest|tarball) (\S+)`)
	gitTimedOut = lazyre.New(`(?m)^\s*fatal: unable to access '([^']+)': Operation too slow\.`)
)

// silentHost is the host err says sent nothing, when it says so: what
// didn't come may be a package spec's own depends on, of another registry.
func silentHost(ctx context.Context, host string, err error) string {
	for _, out := range bunWords(err) {
		if m := gitTimedOut.FindStringSubmatch(out); m != nil {
			return hostIn(m[1])
		}
		if m := bunTimedOut.FindStringSubmatch(out); m != nil {
			if strings.Contains(m[1], "github:") {
				return "github.com"
			}
			return downloadHost(ctx, Name(m[1]))
		}
	}
	return host
}
