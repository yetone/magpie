package provider

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/net/idna"
	"golang.org/x/net/publicsuffix"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/filememo"
)

// The icon of the website a host is part of, kept for something reached at
// that host that isn't a provider: an MCP server by URL shows its own
// site's (normalcoder_ on X). It is looked for as FaviconFor does, in the
// background (AskSiteIcons), and what came of it is kept by host in
// site-icons.json in magpie's cache folder, a miss too, so a restart asks
// nobody again; the pictures are with the providers' (StoreIcon), where
// pruneIcons leaves those named here.

// sharedHosts are platforms that serve many people's servers under a name
// of their own and aren't among the public suffix list's: the host says who
// runs the machine, not whose server it is.
var sharedHosts = []string{
	"aliyuncs.com", "alpic.live", "amazonaws.com", "azure-api.net", "azurecontainerapps.io", "devtunnels.ms",
	"fastmcp.app", "gradio.live", "loca.lt", "mcp.run", "modelscope.net", "smithery.ai",
}

// SiteHost is the host whose website is asked for the icon of what is at
// raw, a URL: the host alone, never its port, path, query or user. "" for
// one nobody is asked about: this computer or the local network, an
// address, a name that isn't the public DNS's (nas.lan, x.internal), or one
// under a platform others put their servers on (x.workers.dev,
// x.vercel.app: the public suffix list's private part, and sharedHosts).
func SiteHost(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "http" && u.Scheme != "https" {
		return ""
	}
	host, err := idna.Lookup.ToASCII(strings.TrimSuffix(u.Hostname(), "."))
	if err != nil || publicName(host) != nil || SiteOf(host) == "" {
		return ""
	}
	if _, icann := publicsuffix.PublicSuffix(host); !icann { // a platform's
		return ""
	}
	for _, p := range sharedHosts {
		if host == p || strings.HasSuffix(host, "."+p) {
			return ""
		}
	}
	return host
}

// keptSite is what came of asking a host's site.
type keptSite struct {
	// Icon is the picture found last, as StoreIcon made it, "" for none
	Icon string `json:"icon,omitempty"`
	// At is when it was asked last, and Misses how many times in a row it
	// had none, or couldn't be asked: which of the two isn't told apart
	At     time.Time `json:"at"`
	Misses int       `json:"misses,omitempty"`
}

const (
	siteIconFresh = 30 * 24 * time.Hour // a site found is asked again after
	siteIconRetry = time.Hour           // a miss is, then after four times as long each time
	siteIconSlow  = 7 * 24 * time.Hour  // up to this
	siteIconStale = 90 * 24 * time.Hour // one not asked about for this long is dropped
)

// due is whether the site is asked again at now.
func (k keptSite) due(now time.Time) bool {
	wait := siteIconFresh
	if k.Misses > 0 {
		wait = min(siteIconRetry<<(2*min(k.Misses-1, 8)), siteIconSlow)
	}
	since := now.Sub(k.At)
	return since < 0 || since >= wait || k.Misses == 0 && !iconThere(k.Icon)
}

// iconThere is whether a stored picture is on disk still.
func iconThere(icon string) bool {
	name, ok := strings.CutPrefix(icon, iconPrefix)
	if !ok {
		return false
	}
	f := IconFile(name)
	if f == "" {
		return false
	}
	_, err := os.Stat(f)
	return err == nil
}

func siteIconsFile() string { return filepath.Join(appdir.Cache(), "site-icons.json") }

// siteIcons is what is kept, by host. An error is a file that is there but
// can't be read, which is unknown, not none.
func siteIcons() (map[string]keptSite, error) {
	m, err := filememo.Read("provider.siteIcons", siteIconsFile(), func(b []byte) (map[string]keptSite, error) {
		var m map[string]keptSite
		return m, json.Unmarshal(b, &m)
	})
	if os.IsNotExist(err) {
		return nil, nil
	}
	return m, err
}

// SiteIcon is the icon kept for host's site (SiteHost), "" while none is.
// It asks nobody.
func SiteIcon(host string) string {
	if host == "" {
		return ""
	}
	kept, _ := siteIcons()
	if k := kept[host]; iconThere(k.Icon) {
		return k.Icon
	}
	return ""
}

// siteAsks are the hosts being asked now (true), and those whose answer
// couldn't be kept (false), which this process doesn't ask again.
var siteAsks = struct {
	sync.Mutex
	on      map[string]bool
	running sync.WaitGroup // for a test to wait on
}{on: map[string]bool{}}

// siteIconsInTests is whether a test binary asks: never, unless a test
// that stands in for the sites (askSite) says so.
var siteIconsInTests = false

// askSite finds host's site's icon; tests stand in for it.
var askSite = func(ctx context.Context, host string) (string, error) {
	c := guardClient()
	defer c.CloseIdleConnections()
	return siteIconOf(ctx, c, host, iconURL)
}

// AskSiteIcons asks the sites of hosts (SiteHost) that are due for their
// icons, behind the call, and says whether any is being asked: SiteIcon
// has what came of it once it is there. With what is kept unreadable
// nobody is asked, as the answer couldn't be kept.
func AskSiteIcons(hosts []string) (asking bool) {
	if testing.Testing() && !siteIconsInTests {
		return false
	}
	kept, err := siteIcons()
	if err != nil {
		return false
	}
	now := time.Now()
	siteAsks.Lock()
	defer siteAsks.Unlock()
	room := make(chan struct{}, 4)
	for _, host := range hosts {
		if on, known := siteAsks.on[host]; known {
			asking = asking || on
			continue
		}
		if k, ok := kept[host]; host == "" || ok && !k.due(now) {
			continue
		}
		asking = true
		siteAsks.on[host] = true
		siteAsks.running.Go(func() {
			room <- struct{}{}
			defer func() { <-room }()
			saved := askAndKeep(host)
			siteAsks.Lock()
			defer siteAsks.Unlock()
			if saved == nil {
				delete(siteAsks.on, host)
			} else {
				siteAsks.on[host] = false
			}
		})
	}
	return asking
}

// siteAskWait is all the time one host's ask may take, finding out where its
// name leads included. A var so a test can shorten it.
var siteAskWait = 45 * time.Second

// askAndKeep asks host's site and keeps what came of it. One another call
// kept after this one looked isn't asked again.
func askAndKeep(host string) error {
	kept, err := siteIcons()
	if err != nil {
		return err
	}
	if k, ok := kept[host]; ok && !k.due(time.Now()) {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), siteAskWait)
	defer cancel()
	icon, err := askSite(ctx, host)
	return keepSiteIcon(host, icon, err)
}

// siteIconOf is the picture host's site has: host's own page's, then that
// of each domain above it down to the registrable one. A host that is a
// machine of the user's network by a public name asks nobody, not the
// domain above it either.
func siteIconOf(ctx context.Context, c *http.Client, host string, check func(string) (string, error)) (string, error) {
	if err := publicHost(ctx, host); err != nil {
		return "", err
	}
	sites, err := faviconSites("https://" + host)
	if err != nil {
		return "", err
	}
	return siteFavicon(ctx, c, sites, check)
}

var keepingSite sync.Mutex

// keepSiteIcon keeps what came of asking host. A miss leaves the picture
// found before.
func keepSiteIcon(host, icon string, asked error) error {
	keepingSite.Lock()
	defer keepingSite.Unlock()
	kept, err := siteIcons()
	if err != nil {
		return err
	}
	now := time.Now()
	k := keptSite{Icon: icon, At: now}
	if asked != nil || icon == "" {
		k.Icon, k.Misses = kept[host].Icon, kept[host].Misses+1
		if !iconThere(k.Icon) {
			k.Icon = ""
		}
	}
	next := maps.Clone(kept)
	if next == nil {
		next = map[string]keptSite{}
	}
	maps.DeleteFunc(next, func(_ string, k keptSite) bool { return now.Sub(k.At) > siteIconStale })
	next[host] = k
	b, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	return errors.Join(os.MkdirAll(filepath.Dir(siteIconsFile()), 0o755), edit.WriteAtomic(siteIconsFile(), append(b, '\n')))
}

// keptSiteIcons are the pictures' names, which pruneIcons leaves.
func keptSiteIcons() ([]string, error) {
	kept, err := siteIcons()
	var out []string
	for k := range maps.Values(kept) {
		if name, ok := strings.CutPrefix(k.Icon, iconPrefix); ok {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out, err
}
