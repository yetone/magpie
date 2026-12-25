package artifact

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/lazyre"
)

// Sharing (docs/subsystems/artifacts.md, "Sharing"): the user shares an
// artifact on usemagpie.ai (site/shares.js), or has an agent share it
// (share_artifact), where anyone with its link opens it. The link shows the version shared, and
// each new version published after (ShareLatest), until the user stops
// sharing (Unshare) or deletes the artifact, which takes the link down
// first.
//
// share.json, beside meta.json and readable by the user alone, keeps the
// link and the token that updates it or takes it down: usemagpie.ai keeps
// the token only hashed, so a lost share.json leaves the link up for
// good, short of a report.

const (
	shareName       = "share.json"
	shareConfigName = "share_site.json"
	defaultShareURL = "https://usemagpie.ai"
	// sharePages is where a page shared on usemagpie.ai is opened: a domain
	// with nothing else on it (site/shares.js PAGES). Links given before it
	// was there are on usemagpie.ai, which sends them on.
	sharePages = "https://magpieusercontent.com"
)

// movedLink is a shared link, one given on usemagpie.ai where it is now.
func movedLink(u string) string {
	if rest, ok := strings.CutPrefix(u, defaultShareURL+"/a/"); ok {
		return sharePages + "/a/" + rest
	}
	return u
}

// MaxShared is the most a shared version's files hold together, as
// usemagpie.ai takes (site/shares.js MAX_BYTES).
const MaxShared = 32 << 20

type shareSiteConfig struct {
	URL string `json:"url,omitempty"`
}

func shareConfigPath() string { return filepath.Join(Dir(), shareConfigName) }

// ConfiguredShareSite returns the user-configured self-hosted sharing base URL
// from share_site.json ("" when using the default usemagpie.ai).
func ConfiguredShareSite() string {
	s, _ := configuredShareSite()
	return s
}

// configuredShareSite is ConfiguredShareSite, with why share_site.json
// doesn't read: that isn't "usemagpie.ai", where a page meant for the
// user's own site would be open to anyone.
func configuredShareSite() (string, error) {
	b, err := os.ReadFile(shareConfigPath())
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	var cfg shareSiteConfig
	if err := json.Unmarshal(b, &cfg); err != nil {
		return "", fmt.Errorf("%s doesn't read: %w", shareConfigPath(), err)
	}
	return strings.TrimRight(strings.TrimSpace(cfg.URL), "/"), nil
}

// errPlainShare refuses a share site or link whose page, token or invite
// would cross the internet unencrypted.
var errPlainShare = errors.New("a share site is reached over https; plain http is for this computer and the local network only")

// shareReachable is whether u may be asked for a share: https, or plain
// http to this computer or the local network, by what its name says (no
// lookup: what a name resolves to can change under it).
func shareReachable(u *url.URL) bool {
	if u.Scheme == "https" {
		return true
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if u.Scheme != "http" || host == "" {
		return false
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast()
	}
	if !strings.Contains(host, ".") {
		return true
	}
	for _, end := range []string{".localhost", ".local", ".lan", ".internal", ".home.arpa"} {
		if strings.HasSuffix(host, end) {
			return true
		}
	}
	return false
}

// SetShareSite persists a custom self-hosted sharing base URL (e.g.
// "https://artifacts.company.internal"), or clears it back to default when "".
func SetShareSite(raw string) (string, error) {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	if raw != "" {
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.RawQuery != "" || u.Fragment != "" {
			return "", errors.New("share site must be an http(s) base URL with a host, e.g. https://share.example.com")
		}
		if !shareReachable(u) {
			return "", errPlainShare
		}
		raw = u.Scheme + "://" + u.Host + strings.TrimRight(u.EscapedPath(), "/")
	}
	if err := os.MkdirAll(Dir(), 0o700); err != nil {
		return "", err
	}
	if raw == "" {
		if err := os.Remove(shareConfigPath()); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		return defaultShareURL, nil
	}
	b, err := json.MarshalIndent(shareSiteConfig{URL: raw}, "", "  ")
	if err != nil {
		return "", err
	}
	if err := edit.WriteAtomic(shareConfigPath(), b); err != nil {
		return "", err
	}
	return raw, nil
}

// ShareSite is where artifacts are shared. MAGPIE_SHARE_SITE moves it, then
// the persisted self-hosted share_site.json config, then usemagpie.ai; tests
// never share on the real site.
var ShareSite = func() string {
	if s := os.Getenv("MAGPIE_SHARE_SITE"); s != "" {
		return strings.TrimRight(s, "/")
	}
	if s := ConfiguredShareSite(); s != "" {
		return s
	}
	if testing.Testing() {
		return ""
	}
	return defaultShareURL
}

// ErrSharedGone is a shared link usemagpie.ai took down on its side (a
// page reported): the artifact isn't shared any more.
var ErrSharedGone = errors.New("its shared link was taken down on usemagpie.ai")

// Share is an artifact's shared link, as share.json keeps it.
type Share struct {
	ID    string `json:"id"`
	URL   string `json:"url"`
	Token string `json:"token"`
	// Site is where it was shared: the one its token belongs to, whatever
	// ShareSite is by now
	Site string `json:"site,omitempty"`
	// Version is the artifact's version the link shows
	Version int       `json:"version"`
	At      time.Time `json:"at"`
	// Data: a version shared declared db, so usemagpie.ai may keep the
	// page's data, which goes back to the store here when it stops being
	// shared, whatever the version shown then declares
	Data bool `json:"data,omitempty"`
	// Comments is whether the link takes comments, as the site last said;
	// nil when it never did (visitors.go)
	Comments *bool `json:"comments,omitempty"`
	// Note is what didn't go with it (assets left out), for the user;
	// never kept
	Note string `json:"-"`
}

// site is where s is shared, the only place its token is sent: moving
// ShareSite moves new shares, never the link and token of one made
// before. A share.json from before Site was kept has it in its link.
func (s *Share) site() string {
	if s.Site != "" {
		return s.Site
	}
	base := s.base()
	if base == "" || testing.Testing() && base == defaultShareURL {
		return ShareSite()
	}
	return base
}

// base is the site s's link says it is shared on, "" when it says none.
func (s *Share) base() string {
	base, ok := strings.CutSuffix(s.URL, "/a/"+s.ID)
	if !ok {
		return ""
	}
	if base == sharePages {
		return defaultShareURL
	}
	return base
}

// shareMu is held over each share's talk with usemagpie.ai, so two at
// once (the user's click and an agent's publish) never share an artifact
// twice; nothing the store's own lock guards waits on it.
var shareMu sync.Mutex

// Shared is the artifact id's shared link, or nil when it isn't shared.
func Shared(id string) (*Share, error) {
	if !ValidID(id) {
		return nil, ErrNotFound
	}
	b, err := os.ReadFile(filepath.Join(folder(id), shareName))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	s := &Share{}
	if err := json.Unmarshal(b, s); err != nil || s.Token == "" || s.URL == "" {
		// unreadable is unknown: never taken for "not shared", which
		// would share it again under a second link
		return nil, fmt.Errorf("%s doesn't read: %v", filepath.Join(folder(id), shareName), err)
	}
	s.URL = movedLink(s.URL)
	return s, nil
}

func writeShare(id string, s *Share) error {
	defer lock()()
	return putShare(id, s)
}

// putShare is writeShare under the store's lock.
func putShare(id string, s *Share) error {
	if _, err := readMeta(id); err != nil {
		return err
	}
	if s == nil {
		err := os.Remove(filepath.Join(folder(id), shareName))
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err == nil {
			tell(Change{Artifact: id, Link: true})
		}
		return err
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	p := filepath.Join(folder(id), shareName)
	if err := edit.WriteAtomic(p, b); err != nil {
		return err
	}
	os.Chmod(p, 0o600)
	tell(Change{Artifact: id, Link: true})
	return nil
}

// changeShare lets fn change the artifact's share.json while it is still
// about link sid; fn returning false leaves it.
func changeShare(id, sid string, fn func(*Share) bool) error {
	defer lock()()
	s, err := Shared(id)
	if err != nil || s == nil || s.ID != sid || !fn(s) {
		return err
	}
	return putShare(id, s)
}

// ShareLatest shares the artifact's newest version, as the user asks: at a
// new link, or, shared already, at its link in place of the version it
// showed. A link with a version a visitor asked for to come (held) takes
// none here: ErrHeld.
func ShareLatest(ctx context.Context, id string) (*Share, error) {
	shareMu.Lock()
	defer shareMu.Unlock()
	return shareNewest(ctx, id, false, 0)
}

// UpdateLink gives the artifact's link version n, the newest, as its viewer
// asks in the page's viewer: the one way there for a version a visitor asked
// for. A newer one than they saw is not shared (ErrConflict). Its link on
// the local network takes it too; with only that one, the Share is nil.
func UpdateLink(ctx context.Context, id string, n int) (*Share, error) {
	shareMu.Lock()
	defer shareMu.Unlock()
	s, err := Shared(id)
	if err != nil {
		return nil, err
	}
	l, err := LANShared(id)
	if err != nil {
		return nil, err
	}
	if s == nil && l == nil {
		return nil, errors.New("it isn't shared")
	}
	if l != nil {
		if err := updateLAN(id, n); err != nil {
			return nil, err
		}
	}
	if s == nil {
		return nil, nil
	}
	return shareNewest(ctx, id, false, n)
}

// InviteComments has the artifact's link take comments, sharing its newest
// version first when it isn't shared. The page is sent again even at the
// version the link shows: what a visitor picks a place with goes into it
// as it is shared (runtime.js).
func InviteComments(ctx context.Context, id string) (*Share, error) {
	if ok, err := LinkComments(ctx, id); err != nil {
		return nil, err
	} else if !ok {
		return nil, errors.New("this share site takes no comments on a link")
	}
	shareMu.Lock()
	defer shareMu.Unlock()
	return shareNewest(ctx, id, true, 0)
}

// StopComments has the link take no more comments. What was written is
// copied here once nothing can be added; if that fails nothing is lost,
// since the site keeps it, and the next opening copies it.
func StopComments(ctx context.Context, id string) (*Share, error) {
	shareMu.Lock()
	defer shareMu.Unlock()
	s, err := Shared(id)
	if err != nil {
		return nil, err
	}
	if s == nil {
		return nil, errors.New("it isn't shared")
	}
	no := false
	got, err := SetShareAccess(ctx, id, ShareAccessPatch{Comments: &no})
	if errors.Is(err, ErrSharedGone) {
		_, err := sharedGone(id, errShareNotFound)
		return nil, err
	}
	if err != nil {
		return nil, err
	}
	if got.Comments == nil || *got.Comments {
		return nil, errors.New("the site still takes comments on the link")
	}
	if _, _, err := pullVisitors(ctx, id, s); err != nil {
		// not known to be copied: asked again at the next opening
		if err := changeShare(id, s.ID, func(s *Share) bool { s.Comments = nil; return true }); err != nil {
			return nil, err
		}
	}
	return Shared(id)
}

// shareNewest is ShareLatest under shareMu; invite asks for comments too,
// and seen is the version the user puts on a held link, 0 when they don't.
func shareNewest(ctx context.Context, id string, invite bool, seen int) (*Share, error) {
	a, err := readMeta(id)
	if err != nil {
		return nil, err
	}
	old, err := Shared(id)
	if err != nil {
		return nil, err
	}
	site := ShareSite()
	if old != nil {
		site = old.site()
	} else if _, err := configuredShareSite(); err != nil && os.Getenv("MAGPIE_SHARE_SITE") == "" {
		return nil, err
	}
	if site == "" {
		return nil, errors.New("sharing is off here")
	}
	v := a.Latest()
	switch {
	case seen > 0 && seen != v.N:
		return nil, fmt.Errorf("%w: version %d is the newest", ErrConflict, v.N)
	case seen == 0 && old != nil && held(a, old.Version):
		return nil, ErrHeld
	}
	var body []byte
	var ctype string
	if old == nil || old.Version != v.N || invite {
		if body, ctype, err = shareBody(ctx, a, v, invite); err != nil {
			return nil, err
		}
	}
	// its assets go up before the version pointing at them does
	note := ""
	if old != nil {
		if err := syncAssets(ctx, site, id, old); err != nil {
			if gone, err := sharedGone(id, err); gone {
				return nil, err
			}
			note = err.Error()
		}
		if old.Version == v.N && !invite {
			old.Note = note
			return old, nil
		}
	}
	method, u := http.MethodPost, site+"/api/shares"
	if old != nil {
		method, u = http.MethodPut, site+"/api/shares/"+old.ID
	}
	var got struct {
		ID       string `json:"id"`
		URL      string `json:"url"`
		Token    string `json:"token"`
		Version  int    `json:"version"`
		Comments *bool  `json:"comments"`
	}
	status, err := shareAsk(ctx, method, u, old, body, ctype, &got)
	if err = gone(status, err); old != nil && errors.Is(err, errShareNotFound) {
		_, err := sharedGone(id, err)
		return nil, err
	}
	if err != nil {
		return nil, err
	}
	s := &Share{ID: got.ID, URL: got.URL, Token: got.Token, Site: site, Version: v.N, At: time.Now().UTC(), Comments: got.Comments}
	if old != nil {
		s.ID, s.URL, s.Token, s.Data = old.ID, old.URL, old.Token, old.Data
		if s.Comments == nil {
			s.Comments = old.Comments
		}
	}
	s.Data = s.Data || v.Capabilities.Has("db")
	if !validShareID(s.ID) || !strings.HasPrefix(s.URL, "https://") && !strings.HasPrefix(s.URL, site) || s.Token == "" {
		return nil, fmt.Errorf("usemagpie.ai's answer doesn't read: %+v", got)
	}
	if err := writeShare(id, s); err != nil {
		return nil, err
	}
	if old == nil {
		// shared just now: its link isn't out yet
		if err := syncAssets(ctx, site, id, s); err != nil {
			note = err.Error()
		}
	}
	s.Note = note
	if invite && (got.Comments == nil || !*got.Comments) {
		return nil, errors.New("the page is shared, but the site takes no comments on its link")
	}
	return s, nil
}

// errShareNotFound is usemagpie.ai's 404 for a share's own address.
var errShareNotFound = errors.New("usemagpie.ai: no such shared page")

// sharedGone is whether err says the share was taken down there; if so
// it isn't shared here any more either (never shared again behind the
// user's back), and the error is ErrSharedGone.
func sharedGone(id string, err error) (bool, error) {
	if !errors.Is(err, errShareNotFound) {
		return false, err
	}
	if err := writeShare(id, nil); err != nil {
		return true, err
	}
	return true, ErrSharedGone
}

// Unshare takes the artifact's shared link down; one not shared, or taken
// down on usemagpie.ai already, is done.
func Unshare(ctx context.Context, id string) error {
	shareMu.Lock()
	defer shareMu.Unlock()
	return unshare(ctx, id, true)
}

// unshare takes the link down; keep takes its data back first, which a
// delete doesn't.
func unshare(ctx context.Context, id string, keep bool) error {
	s, err := Shared(id)
	if err != nil || s == nil {
		return err
	}
	site := s.site()
	if site == "" {
		return errors.New("sharing is off here")
	}
	// what its viewers wrote there comes back first: a page that keeps
	// its data on usemagpie.ai while shared doesn't lose it
	if keep {
		if err := takeBack(ctx, id, site, s); err != nil {
			return err
		}
	}
	for range 5 {
		// and what they wrote about it: the site deletes that with the link,
		// so a copy that isn't whole leaves the link up
		after := ""
		if keep {
			if after, err = takeComments(ctx, id, site, s); err != nil {
				return fmt.Errorf("the comments on its link weren't copied to this computer, so it is still shared: %w", err)
			}
		}
		// a 404 that doesn't say the share is gone isn't taken for one: the
		// token that takes it down would be lost with it still up
		var status int
		status, err = shareAsk(ctx, http.MethodDelete, site+"/api/shares/"+s.ID+after, s, nil, "", nil)
		if err = gone(status, err); err == nil || errors.Is(err, errShareNotFound) {
			return writeShare(id, nil)
		}
		if after == "" || status != http.StatusConflict {
			return err
		}
		// one was written since: that one comes too
	}
	return err
}

// takeComments copies the link's comments here, and is what the site is
// told of it as the link ends (?comments=): how far the copy goes, so that
// one written since is never deleted unread. "" for a site that takes none.
func takeComments(ctx context.Context, id, site string, s *Share) (string, error) {
	if ok, err := linkCommentsAt(ctx, site); err != nil || !ok {
		return "", err
	}
	seq, err := keepVisitors(ctx, id, s)
	if errors.Is(err, errShareNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("?comments=%d", seq), nil
}

// takeBack writes the shared page's data on usemagpie.ai into the
// artifact's store, in place of what it held, when the share keeps any:
// a version shared declared db, and usemagpie.ai says the data went
// there. Taken down there, there is nothing to take.
func takeBack(ctx context.Context, id, site string, s *Share) error {
	if _, err := readMeta(id); err != nil {
		return err
	}
	if !s.Data {
		return nil
	}
	var got struct {
		Held bool        `json:"held"`
		Docs []SharedDoc `json:"docs"`
	}
	err := gone(shareAsk(ctx, http.MethodGet, site+"/api/shares/"+s.ID+"/data", s, nil, "", &got))
	if errors.Is(err, errShareNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("the page's data on usemagpie.ai wasn't taken back, so it is still shared: %w", err)
	}
	if !got.Held {
		return nil
	}
	if err := RestoreDocs(id, got.Docs); err != nil {
		return fmt.Errorf("the page's data on usemagpie.ai doesn't fit its store here, so it is still shared: %w", err)
	}
	return nil
}

// OwnerLink is a link that opens the shared page as its owner, once:
// usemagpie.ai trades its code for a key the browser keeps.
func OwnerLink(ctx context.Context, id string) (string, error) {
	s, err := Shared(id)
	if err != nil {
		return "", err
	}
	if s == nil {
		return "", errors.New("it isn't shared")
	}
	site := s.site()
	if site == "" {
		return "", errors.New("sharing is off here")
	}
	var got struct {
		URL string `json:"url"`
	}
	err = gone(shareAsk(ctx, http.MethodPost, site+"/api/shares/"+s.ID+"/owner", s, nil, "", &got))
	if errors.Is(err, errShareNotFound) {
		return "", ErrSharedGone
	}
	if err != nil {
		return "", err
	}
	// one shared before links moved is answered at its old link, the only
	// one the magpie of then takes
	link := movedLink(got.URL)
	if !strings.HasPrefix(link, s.URL+"#owner=") {
		return "", fmt.Errorf("usemagpie.ai's answer doesn't read: %q", got.URL)
	}
	return link, nil
}

func validShareID(id string) bool {
	if len(id) != 16 {
		return false
	}
	for _, c := range id {
		if !(c >= 'a' && c <= 'z' || c >= '2' && c <= '7') {
			return false
		}
	}
	return true
}

var sharedLibRefRe = lazyre.New(`/a/_libs/([A-Za-z0-9][A-Za-z0-9_.-]{0,63})`)

// An esm-*.mjs shim fetches its library's script from beside itself, by a
// name sharedLibRefRe can't see. A page's import map names many shims, often
// every one, and few of them are imported.
var (
	sharedShimRefRe   = lazyre.New(`/a/_libs/(esm-[A-Za-z0-9_-]+\.mjs)`)
	sharedShimMapRe   = lazyre.New(`["']([^"'\s]+)["']\s*:\s*["']/a/_libs/(esm-[A-Za-z0-9_-]+\.mjs)["']`)
	sharedImportingRe = lazyre.New("\\b(?:from|import)\\s*\\(?\\s*[\"'`]([^\"'`\\s]+)[\"'`]")
)

// sharedShimScripts is the scripts that the shims texts really import load:
// one named by its path, or by a name an import map gives it.
func sharedShimScripts(texts [][]byte) []string {
	s := shimScan{}
	for _, b := range texts {
		s.add(b)
	}
	return s.scripts()
}

// shimScan is sharedShimScripts for texts read one after another.
type shimScan struct {
	named    map[string]map[string]bool // a name imported -> the shims it may be
	imported map[string]bool
	shims    map[string]bool
}

func (s *shimScan) add(b []byte) {
	if s.shims == nil {
		s.named, s.imported, s.shims = map[string]map[string]bool{}, map[string]bool{}, map[string]bool{}
	}
	eachMatch(sharedShimMapRe, b, func(m []int) {
		name := string(b[m[2]:m[3]])
		if s.named[name] == nil {
			s.named[name] = map[string]bool{}
		}
		s.named[name][string(b[m[4]:m[5]])] = true
	})
	bare := sharedShimMapRe.ReplaceAll(b, nil)
	eachMatch(sharedShimRefRe, bare, func(m []int) { s.shims[string(bare[m[2]:m[3]])] = true })
	eachMatch(sharedImportingRe, b, func(m []int) { s.imported[string(b[m[2]:m[3]])] = true })
}

// eachMatch gives fn each match of re in b, as FindAllSubmatchIndex has
// them, without a list of them all.
func eachMatch(re *lazyre.RE, b []byte, fn func(m []int)) {
	for at := 0; ; {
		m := re.FindSubmatchIndex(b[at:])
		if m == nil {
			return
		}
		for i := range m {
			if m[i] >= 0 {
				m[i] += at
			}
		}
		fn(m)
		at = m[1]
	}
}

func (s *shimScan) scripts() []string {
	shims := maps.Clone(s.shims)
	for name := range s.imported {
		for shim := range s.named[name] {
			shims[shim] = true
		}
	}
	var out []string
	for _, spec := range offlineESMLibs {
		if shims[spec.esmFile] {
			out = append(append(out, spec.deps...), spec.umdFile)
		}
	}
	return out
}

func isLibScannableText(name string) bool {
	ext := strings.ToLower(path.Ext(name))
	switch ext {
	case ".html", ".htm", ".js", ".mjs", ".jsx", ".tsx", ".ts", ".css":
		return true
	}
	return false
}

func relativeLibsPrefix(filePath string) string {
	dir := path.Dir(filePath)
	if dir == "." || dir == "" {
		return "./_libs/"
	}
	if dir == "_libs" {
		return "./"
	}
	depth := strings.Count(dir, "/") + 1
	return strings.Repeat("../", depth) + "_libs/"
}

// shareBody is version v of a as site/shares.js reads it: a meta part,
// then part i holding files[i], the page first. invite asks for comments on
// the link; without it the site leaves them as they are.
// The page's server code isn't in it (serverCode).
// Supporting .jsx/.tsx/.ts files are pre-transpiled to JS, and any bundled
// /a/_libs/<name> offline libraries referenced by the page (plus transitive
// font/CSS references) are packaged under _libs/<name> with rewritten relative
// URLs so shared pages run identically on usemagpie.ai with zero 404s.
func shareBody(ctx context.Context, a *Artifact, v *Version, invite bool) ([]byte, string, error) {
	if v.Size > MaxShared {
		return nil, "", fmt.Errorf("%s is %.1f MB with its files; a shared page holds %d MB at most", a.Title, float64(v.Size)/(1<<20), MaxShared>>20)
	}
	rt := SharedRuntime(v)
	// what runs for the page on this computer stays on it
	var left []string
	origNames := []string{Page}
	for _, name := range v.Files {
		if serverCode(v.Capabilities, name) {
			left = append(left, name)
		} else {
			origNames = append(origNames, name)
		}
	}
	nameLeft(rt.Caps, left)
	names := make([]string, 0, len(origNames))
	bodies := make([][]byte, 0, len(origNames))
	seenFiles := make(map[string]bool, len(origNames))
	var queueLibs []string
	queuedLib := map[string]bool{}
	enqueueLib := func(libName string) {
		if !queuedLib[libName] {
			queuedLib[libName] = true
			queueLibs = append(queueLibs, libName)
		}
	}
	enqueueLibs := func(raw []byte) {
		for _, m := range sharedLibRefRe.FindAllSubmatch(raw, -1) {
			enqueueLib(string(m[1]))
		}
	}

	var totalBytes int64
	var texts [][]byte
	for _, name := range origNames {
		b, err := os.ReadFile(filepath.Join(versionDir(a.ID, v.N), filepath.FromSlash(name)))
		if err != nil {
			return nil, "", err
		}
		if IsTranspilableScript(name) {
			compiled, err := TransformJSX(ctx, name, string(b))
			if err != nil {
				return nil, "", fmt.Errorf("compile %s for sharing: %w", name, err)
			}
			b = []byte(compiled)
		}
		if isLibScannableText(name) {
			enqueueLibs(b)
			texts = append(texts, b)
		}
		names = append(names, name)
		bodies = append(bodies, b)
		seenFiles[name] = true
		totalBytes += int64(len(b))
	}

	for _, libName := range sharedShimScripts(texts) {
		enqueueLib(libName)
	}

	// Resolve referenced bundled offline libraries transitively (e.g. fonts.css -> *.woff2).
	bundledLibs := map[string]bool{}
	for idx := 0; idx < len(queueLibs); idx++ {
		libName := queueLibs[idx]
		data, _, _, err := ReadLib(libName, "/a/_libs/", false)
		if err != nil || len(data) == 0 {
			continue
		}
		bundledLibs[libName] = true
		targetPath := "_libs/" + libName
		if seenFiles[targetPath] {
			continue
		}
		if isLibScannableText(targetPath) {
			enqueueLibs(data)
		}
		names = append(names, targetPath)
		bodies = append(bodies, data)
		seenFiles[targetPath] = true
		totalBytes += int64(len(data))
	}

	// Rewrite /a/_libs/<name> to relative _libs paths for every bundled lib,
	// and inject the shared runtime into HTML documents.
	for i, name := range names {
		b := bodies[i]
		if len(bundledLibs) > 0 && isLibScannableText(name) {
			prefix := relativeLibsPrefix(name)
			b = sharedLibRefRe.ReplaceAllFunc(b, func(match []byte) []byte {
				sub := sharedLibRefRe.FindSubmatch(match)
				if len(sub) == 2 && bundledLibs[string(sub[1])] {
					return []byte(prefix + string(sub[1]))
				}
				return match
			})
		}
		// its pages run window.claude there too, with only shared caps served
		if name == Page {
			b = WithRuntime(Served(b), rt)
		} else if htmlName(name) {
			b = WithRuntime(b, rt)
		}
		bodies[i] = b
	}
	if totalBytes > MaxShared {
		return nil, "", fmt.Errorf("%s is %.1f MB with bundled libraries; a shared page holds %d MB at most", a.Title, float64(totalBytes)/(1<<20), MaxShared>>20)
	}

	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	m := map[string]any{"title": a.Title, "description": a.Description, "files": names, "artifactVersion": v.N}
	if invite {
		m["comments"] = true
	}
	if len(rt.Caps) > 0 {
		// what usemagpie.ai serves the page (site/live.js), and who on it
		// is the owner: their data/users/<id>/ stay theirs there
		m["capabilities"] = rt.Caps
		owner, err := viewerID()
		if err != nil {
			return nil, "", err
		}
		m["owner"] = owner
	}
	meta, _ := json.Marshal(m)
	if err := w.WriteField("meta", string(meta)); err != nil {
		return nil, "", err
	}
	// the page's data goes with it; usemagpie.ai takes it only when the
	// share keeps none of its own yet
	if v.Capabilities.Has("db") {
		data, err := sharedDocsJSON(a.ID)
		if err != nil {
			return nil, "", err
		}
		if err := w.WriteField("data", string(data)); err != nil {
			return nil, "", err
		}
	}
	for i := range names {
		part, err := w.CreateFormFile(fmt.Sprint(i), "file")
		if err != nil {
			return nil, "", err
		}
		part.Write(bodies[i])
	}
	if err := w.Close(); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), w.FormDataContentType(), nil
}

// maxShareAnswer is the most a share site's answer holds: a bundle of
// MaxShared as base64, with room for its JSON.
const maxShareAnswer = MaxShared/3*4 + 4<<20

// shareClient asks a share site and stays on it: an answer that sends the
// ask to another host, or from https to http, is an answer, never
// followed. A page and its token go nowhere the user didn't name, and a
// link to import can't point magpie at this computer's own services.
var shareClient = &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error {
	if first := via[0].URL; req.URL.Scheme != first.Scheme || req.URL.Host != first.Host || len(via) > 5 {
		return http.ErrUseLastResponse
	}
	return nil
}}

// shareAsk asks usemagpie.ai, with s's token when s is given, and reads
// its JSON answer into out. Its error says what the site said.
func shareAsk(ctx context.Context, method, u string, s *Share, body []byte, ctype string, out any) (int, error) {
	return shareAskWith(ctx, method, u, s, body, ctype, "", out)
}

// shareAskWith is shareAsk with an invite link's token, in a header: an
// address is kept in the logs of every server it passes.
func shareAskWith(ctx context.Context, method, u string, s *Share, body []byte, ctype, invite string, out any) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return 0, err
	}
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	if !shareReachable(req.URL) {
		return 0, errPlainShare
	}
	if s != nil {
		req.Header.Set("Authorization", "Bearer "+s.Token)
	}
	if invite != "" {
		req.Header.Set("X-Magpie-Invite", invite)
	}
	res, err := shareClient.Do(req)
	if err != nil {
		return 0, fmt.Errorf("usemagpie.ai didn't answer: %w", err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, maxShareAnswer+1))
	if err != nil {
		return res.StatusCode, fmt.Errorf("usemagpie.ai's answer broke off: %w", err)
	}
	if len(b) > maxShareAnswer {
		return res.StatusCode, fmt.Errorf("usemagpie.ai's answer is over %d MB", maxShareAnswer>>20)
	}
	if res.StatusCode/100 != 2 {
		return res.StatusCode, siteError(res, b)
	}
	if out != nil {
		if err := json.Unmarshal(b, out); err != nil {
			return res.StatusCode, fmt.Errorf("usemagpie.ai's answer doesn't read: %v", err)
		}
	}
	return res.StatusCode, nil
}

// SiteError is a share site's refusal, with the code it gave: some of its
// answers say it in words alone.
type SiteError struct {
	Status        int
	Code, Message string
}

func (e *SiteError) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("usemagpie.ai answered %d %s", e.Status, http.StatusText(e.Status))
	}
	return "usemagpie.ai: " + e.Message
}

func siteError(res *http.Response, body []byte) error {
	var e struct {
		Error json.RawMessage `json:"error"`
	}
	said := &SiteError{Status: res.StatusCode}
	if json.Unmarshal(body, &e) == nil && json.Unmarshal(e.Error, &said.Message) != nil {
		var in struct{ Code, Message string }
		if json.Unmarshal(e.Error, &in) == nil {
			said.Code, said.Message = in.Code, in.Message
		}
	}
	return said
}

// htmlName is whether a file is served as a page (text/html).
func htmlName(name string) bool {
	n := strings.ToLower(name)
	return strings.HasSuffix(n, ".html") || strings.HasSuffix(n, ".htm")
}

// ShareAccessState is the ACL, pending access requests, and invite links of a
// shared artifact on the sharing server.
type ShareAccessState struct {
	Access      string            `json:"access"`      // "anyone" | "invited"
	DefaultRole string            `json:"defaultRole"` // "view" | "comment" | "interact" | "edit" | "admin"
	Comments    *bool             `json:"comments,omitempty"`
	ACL         []ShareACLEntry   `json:"acl"`
	Requests    []ShareAccessReq  `json:"requests"`
	Links       []ShareInviteLink `json:"links"`
}

type ShareACLEntry struct {
	Subject string `json:"subject"`
	Role    string `json:"role"`
	Label   string `json:"label,omitempty"`
	Created int64  `json:"created"`
}

type ShareAccessReq struct {
	ID      string `json:"id"`
	Visitor string `json:"visitor"`
	Name    string `json:"name"`
	Note    string `json:"note,omitempty"`
	Status  string `json:"status"`
	Created int64  `json:"created"`
}

type ShareInviteLink struct {
	Token   string `json:"token,omitempty"`
	ID      string `json:"id,omitempty"`
	URL     string `json:"url,omitempty"`
	Role    string `json:"role"`
	MaxUses int    `json:"maxUses"`
	Uses    int    `json:"uses"`
	Exp     int64  `json:"exp"`
}

// ShareAccessPatch updates a share's access mode, default role, or ACL entries.
type ShareAccessPatch struct {
	Access      string `json:"access,omitempty"`
	DefaultRole string `json:"defaultRole,omitempty"`
	InviteEmail string `json:"inviteEmail,omitempty"`
	InviteID    string `json:"inviteVisitor,omitempty"`
	InviteRole  string `json:"inviteRole,omitempty"`
	Remove      string `json:"remove,omitempty"`
	// Comments is whether the link takes comments
	Comments *bool `json:"comments,omitempty"`
}

// GetShareAccess reads the sharing server's ACL, requests, and active links.
func GetShareAccess(ctx context.Context, id string) (*ShareAccessState, error) {
	s, err := Shared(id)
	if err != nil {
		return nil, err
	}
	if s == nil {
		return nil, errors.New("it isn't shared")
	}
	site := s.site()
	if site == "" {
		return nil, errors.New("sharing is off here")
	}
	var out ShareAccessState
	err = gone(shareAsk(ctx, http.MethodGet, site+"/api/shares/"+s.ID+"/access", s, nil, "", &out))
	if errors.Is(err, errShareNotFound) {
		return nil, ErrSharedGone
	}
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// SetShareAccess updates access mode, default role, or per-user ACL on the sharing server.
func SetShareAccess(ctx context.Context, id string, patch ShareAccessPatch) (*ShareAccessState, error) {
	s, err := Shared(id)
	if err != nil {
		return nil, err
	}
	if s == nil {
		return nil, errors.New("it isn't shared")
	}
	site := s.site()
	if site == "" {
		return nil, errors.New("sharing is off here")
	}
	b, _ := json.Marshal(patch)
	var out ShareAccessState
	err = gone(shareAsk(ctx, http.MethodPatch, site+"/api/shares/"+s.ID+"/access", s, b, "application/json", &out))
	if errors.Is(err, errShareNotFound) {
		return nil, ErrSharedGone
	}
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// CreateShareInviteLink mints a one-time or bounded-use invite link with a role.
func CreateShareInviteLink(ctx context.Context, id, role string, maxUses int, ttl time.Duration) (*ShareInviteLink, error) {
	s, err := Shared(id)
	if err != nil {
		return nil, err
	}
	if s == nil {
		return nil, errors.New("it isn't shared")
	}
	site := s.site()
	if site == "" {
		return nil, errors.New("sharing is off here")
	}
	if role == "" {
		role = "interact"
	}
	if maxUses <= 0 {
		maxUses = 1
	}
	reqBody := map[string]any{"role": role, "maxUses": maxUses}
	if ttl > 0 {
		reqBody["ttlMs"] = ttl.Milliseconds()
	}
	b, _ := json.Marshal(reqBody)
	var out ShareInviteLink
	err = gone(shareAsk(ctx, http.MethodPost, site+"/api/shares/"+s.ID+"/links", s, b, "application/json", &out))
	if errors.Is(err, errShareNotFound) {
		return nil, ErrSharedGone
	}
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// DecideShareRequest approves or denies a pending visitor access request on the
// sharing server.
func DecideShareRequest(ctx context.Context, id, requestID, decision, role string) error {
	s, err := Shared(id)
	if err != nil {
		return err
	}
	if s == nil {
		return errors.New("it isn't shared")
	}
	site := s.site()
	if site == "" {
		return errors.New("sharing is off here")
	}
	requestID = strings.TrimSpace(requestID)
	if requestID == "" || strings.ContainsAny(requestID, "/\\?#") {
		return errors.New("invalid request id")
	}
	if decision != "approve" && decision != "deny" {
		return errors.New("decision must be approve or deny")
	}
	reqBody := map[string]any{"decision": decision}
	if role != "" {
		reqBody["role"] = role
	}
	b, _ := json.Marshal(reqBody)
	err = gone(shareAsk(ctx, http.MethodPost, site+"/api/shares/"+s.ID+"/requests/"+url.PathEscape(requestID), s, b, "application/json", nil))
	if errors.Is(err, errShareNotFound) {
		return ErrSharedGone
	}
	return err
}

// RevokeShareInviteLink deletes an active invite link on the sharing server.
func RevokeShareInviteLink(ctx context.Context, id, linkID string) error {
	s, err := Shared(id)
	if err != nil {
		return err
	}
	if s == nil {
		return errors.New("it isn't shared")
	}
	site := s.site()
	if site == "" {
		return errors.New("sharing is off here")
	}
	linkID = strings.TrimSpace(linkID)
	if linkID == "" {
		return errors.New("link id is required")
	}
	b, _ := json.Marshal(map[string]string{"id": linkID})
	err = gone(shareAsk(ctx, http.MethodDelete, site+"/api/shares/"+s.ID+"/links", s, b, "application/json", nil))
	if errors.Is(err, errShareNotFound) {
		return ErrSharedGone
	}
	return err
}

// ImportShared fetches a shared artifact bundle (from usemagpie.ai or a
// self-hosted share URL) and imports it as a fresh local artifact (Remix).
// Its server code isn't in the bundle: CodeStayed says whether it had some.
func ImportShared(ctx context.Context, shareURL, inviteToken, agent string) (*Artifact, error) {
	u, err := url.Parse(strings.TrimSpace(shareURL))
	if err == nil && u.Scheme == "http" && u.Host != "" && !shareReachable(u) {
		return nil, errPlainShare
	}
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, errors.New("give a valid shared artifact URL (e.g. https://magpieusercontent.com/a/<id>)")
	}
	if inviteToken == "" && u.Fragment != "" {
		for _, kv := range strings.Split(u.Fragment, "&") {
			if k, v, ok := strings.Cut(kv, "="); ok && k == "invite" {
				inviteToken = v
			}
		}
	}
	trimmed := strings.TrimPrefix(u.Path, "/a/")
	if trimmed == u.Path {
		return nil, errors.New("shared artifact URL must have path /a/<share-id>")
	}
	shareID, _, _ := strings.Cut(trimmed, "/")
	if !validShareID(shareID) {
		return nil, fmt.Errorf("invalid share id %q in URL", shareID)
	}
	bundleURL := u.Scheme + "://" + u.Host + "/api/shares/" + shareID + "/bundle"
	var got struct {
		Title        string          `json:"title"`
		Description  string          `json:"description"`
		Capabilities json.RawMessage `json:"capabilities"`
		Files        []struct {
			Path          string `json:"path"`
			ContentBase64 string `json:"contentBase64"`
		} `json:"files"`
	}
	if _, err := shareAskWith(ctx, http.MethodGet, bundleURL, nil, nil, "", inviteToken, &got); err != nil {
		return nil, err
	}
	var pageBytes []byte
	files := map[string][]byte{}
	for _, f := range got.Files {
		raw, err := base64.StdEncoding.DecodeString(f.ContentBase64)
		if err != nil {
			return nil, fmt.Errorf("decode %q: %w", f.Path, err)
		}
		if f.Path == Page {
			pageBytes = raw
			continue
		}
		clean, err := CleanPath(f.Path)
		if err != nil {
			return nil, fmt.Errorf("bundle file %q: %w", f.Path, err)
		}
		files[clean] = raw
	}
	if len(pageBytes) == 0 {
		return nil, errors.New("shared bundle has no index.html")
	}
	// the page is a stranger's: it keeps what a shared copy is served
	// (SharedCaps), which is all a share carries, and gets nothing of this
	// computer or the user's plans (a folder's files, MCP tools, a model, a
	// desktop) by a site's word that it declares them
	var caps Capabilities
	if len(got.Capabilities) > 0 && string(got.Capabilities) != "null" {
		var all map[string]json.RawMessage
		if err := json.Unmarshal(got.Capabilities, &all); err != nil {
			return nil, fmt.Errorf("the shared page's capabilities don't read: %w", err)
		}
		maps.DeleteFunc(all, func(name string, _ json.RawMessage) bool { return !slices.Contains(SharedCaps, name) })
		// nor does it run on its own: a shared copy's schedules aren't run,
		// and here they would, with the page never opened
		if raw, ok := all["endpoints"]; ok {
			var ep map[string]json.RawMessage
			if json.Unmarshal(raw, &ep) == nil {
				maps.DeleteFunc(ep, func(name string, _ json.RawMessage) bool { return strings.EqualFold(name, "schedules") })
				all["endpoints"], _ = json.Marshal(ep)
			}
		}
		if len(all) > 0 {
			kept, _ := json.Marshal(all)
			if caps, err = ParseCapabilities(kept); err != nil {
				return nil, fmt.Errorf("the shared page's capabilities: %w", err)
			}
		}
	}
	return PublishPage(Publish{
		Title:        got.Title,
		Description:  got.Description,
		Agent:        agent,
		Page:         pageBytes,
		Files:        files,
		Capabilities: caps,
	})
}
