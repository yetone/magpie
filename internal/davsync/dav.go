package davsync

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	pathpkg "path"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/internal/redirect"
)

// folder and file are where the backup lives under the address given.
const (
	folder = "magpie"
	file   = "magpie.magpie-backup"
)

// errChanged is a PUT the server refused because the file changed since it
// was read: another computer synced in between.
var errChanged = errors.New("the file on the server changed meanwhile")

// errNotModified is a read sent with the version last seen that the server
// answered 304: the file is the one read then, and wasn't sent again.
var errNotModified = errors.New("the file on the server is unchanged")

// version is how the server tells one version of the file from another:
// its ETag, or, from a server without them, its Last-Modified — kept only
// when it was a second or more before the server's clock at the read, so
// that a write later in that same second can't go unseen.
type version struct {
	ETag     string `json:"etag,omitempty"`
	Modified string `json:"modified,omitempty"`
	// Blind: a put told it wrote without the server checking the version
	// it went over (s3.go's HEAD then PUT, where conditional writes are
	// refused): another computer's write in the moment between may have
	// gone over it (#1776)
	Blind bool `json:"-"`
	// NoCondRead: the server breaks on conditional reads — 123pan answers
	// a GET sent with If-None-Match 500 (#4993) — so no read asks it with
	// one again; the ETag stays, for the write to go over
	NoCondRead bool `json:"noCondRead,omitempty"`
	// NoMove: the server can't move a file over another (MOVE answered
	// as not done, or the real file's version can't be told before one),
	// so a write goes straight to the real name, as every write did
	// before they went through a temporary file; kept, so an upload isn't
	// made twice on every write
	NoMove bool `json:"noMove,omitempty"`
}

// conditions are the headers that ask for the file only when it isn't v.
// None for a server that breaks on conditional reads: it was asked with
// one once and said 500 (123pan, #4993), so it never is again — the ETag
// stays, for the write to go over.
func (v version) conditions() map[string]string {
	if v.NoCondRead {
		return nil
	}
	switch {
	case v.ETag != "":
		return map[string]string{"If-None-Match": v.ETag}
	case v.Modified != "":
		return map[string]string{"If-Modified-Since": v.Modified}
	}
	return nil
}

// versionOf is the version an answer's headers tell; none when they tell
// nothing that can be asked about again.
func versionOf(h http.Header) version {
	if e := h.Get("ETag"); e != "" {
		return version{ETag: e}
	}
	lm := h.Get("Last-Modified")
	t, err := http.ParseTime(lm)
	if err != nil {
		return version{}
	}
	if d, err := http.ParseTime(h.Get("Date")); err != nil || d.Sub(t) < time.Second {
		return version{}
	}
	return version{Modified: lm}
}

// rateLimited is a server that answered 429 Too Many Requests or 503: it
// is limiting how often it is reached — 坚果云 (Nutstore) counts requests
// and downloads per account — or is busy. Run waits longer before trying
// again: after, when the server said how long.
type rateLimited struct {
	kind   string // "WebDAV" or "S3"
	status int
	after  time.Duration
}

func (e *rateLimited) Error() string {
	if e.status == http.StatusTooManyRequests {
		return fmt.Sprintf("the %s server is limiting how often magpie may reach it (HTTP 429 Too Many Requests): sync waits longer before trying again", e.kind)
	}
	return fmt.Sprintf("the %s server is busy, or limiting how often magpie may reach it (HTTP %d): sync waits longer before trying again", e.kind, e.status)
}

// limited is the error for an answer that says the server is limiting
// requests; nil for any other.
func limited(kind string, status int, h http.Header) error {
	if status != http.StatusTooManyRequests && status != http.StatusServiceUnavailable {
		return nil
	}
	return &rateLimited{kind: kind, status: status, after: retryAfter(h.Get("Retry-After"))}
}

// retryAfter is a Retry-After header's wait, in seconds or until a time;
// 0 when it says none.
func retryAfter(v string) time.Duration {
	v = strings.TrimSpace(v)
	if n, err := strconv.Atoi(v); err == nil && n > 0 {
		return time.Duration(n) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		return max(time.Until(t), 0)
	}
	return 0
}

// remote is where the backup is kept.
type remote interface {
	// get reads the backup and its version; nil data and no error when
	// there is none yet. With have, the version last read, it is asked
	// for only if it changed since: errNotModified when it didn't.
	get(ctx context.Context, have version) (data []byte, v version, err error)
	// put writes it over the version read (etag) — with none, only where
	// there is none yet — and errChanged when another computer wrote in
	// between. The version written is the one the server says, if it does.
	put(ctx context.Context, data []byte, etag string) (version, error)
}

// newRemote selects the backend from c's address.
func newRemote(c Config) (remote, error) {
	if c.GitHub() {
		return newGitHub(c)
	}
	if c.S3() {
		return newS3(c)
	}
	if c.Azure() {
		return newAzure(c)
	}
	if c.GDrive() {
		return newGDrive(c)
	}
	return newDAV(c)
}

type dav struct {
	base       *url.URL
	user, pass string
	client     *http.Client
	// noCondRead: this server was asked with a condition once and broke
	// on it (#4993), so no read of it is sent with one again, this run —
	// and the version says so, for the runs after
	noCondRead bool
	// noMove: writes go straight to the real name (version.NoMove)
	noMove bool
	// userAgent is Config.UserAgent, "" for Go's own
	userAgent string
	sub       sub
}

func newDAV(c Config) (*dav, error) {
	u, err := url.Parse(strings.TrimSpace(c.URL))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return nil, fmt.Errorf("%q is not a WebDAV address (https://…)", c.URL)
	}
	ua, err := c.userAgent()
	if err != nil {
		return nil, err
	}
	u.Path = strings.TrimRight(u.Path, "/")
	// a server that asks for Digest instead of Basic is answered (digest.go)
	client := *syncClient
	client.Transport = &digestTransport{next: syncTransport(ua)}
	return &dav{base: u, user: c.User, pass: c.Password, client: &client, userAgent: ua}, nil
}

func (d *dav) url(parts ...string) string {
	u := *d.base
	u.Path += "/" + strings.Join(parts, "/")
	return u.String()
}

func (d *dav) do(ctx context.Context, method, u string, body []byte, h map[string]string) (*http.Response, error) {
	res, err := d.send(ctx, method, u, body, h)
	if err == nil && res.StatusCode == http.StatusForbidden {
		res.Body.Close()
		return nil, d.forbidden(ctx)
	}
	return res, err
}

// send is do with a 403 handed back as it is, for the calls that can tell
// what it meant.
func (d *dav) send(ctx context.Context, method, u string, body []byte, h map[string]string) (*http.Response, error) {
	var r io.Reader
	if body != nil {
		r = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, r)
	if err != nil {
		return nil, err
	}
	if d.user != "" || d.pass != "" {
		req.SetBasicAuth(d.user, d.pass)
	}
	for k, v := range h {
		req.Header.Set(k, v)
	}
	res, err := d.client.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode == http.StatusUnauthorized {
		res.Body.Close()
		return nil, d.refused()
	}
	if err := limited("WebDAV", res.StatusCode, res.Header); err != nil {
		res.Body.Close()
		return nil, err
	}
	// one that wasn't followed (redirect.Bare)
	if to := redirect.Where(res); to != "" {
		res.Body.Close()
		return nil, fmt.Errorf("the WebDAV server redirects to %s (HTTP %d), where the sync isn't sent: set that address if the server has moved there", to, res.StatusCode)
	}
	return res, nil
}

var errLogin = errors.New("the WebDAV server refused the user name or password (HTTP 401)")

// refused is what the server's 401 means.
func (d *dav) refused() error {
	if appBound(d.base.Hostname(), d.userAgent, http.StatusUnauthorized) {
		return errPasswordApp
	}
	return errLogin
}

// forbidden says why a 403 was: servers answer it for a folder that isn't
// there as much as for one the account may not use — a Synology does for a
// shared folder not made — so the folder in the address is looked at first,
// and then magpie's own folder inside it, where the write went.
func (d *dav) forbidden(ctx context.Context) error {
	if appBound(d.base.Hostname(), d.userAgent, http.StatusForbidden) {
		return errPasswordApp
	}
	dir := d.base.Path
	if dir == "" {
		dir = "/"
	}
	req, err := http.NewRequestWithContext(ctx, "PROPFIND", d.url(), nil)
	if err == nil {
		req.Header.Set("Depth", "0")
		if d.user != "" || d.pass != "" {
			req.SetBasicAuth(d.user, d.pass)
		}
		if res, err := d.client.Do(req); err == nil {
			res.Body.Close()
			switch {
			case res.StatusCode == http.StatusUnauthorized:
				return d.refused()
			case res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusConflict || res.StatusCode == http.StatusGone:
				return fmt.Errorf("there is no folder %s on the WebDAV server (HTTP 403): make it there first, or leave it out of the address", dir)
			case res.StatusCode >= 200 && res.StatusCode < 300:
				// the address's folder lists fine, so the refusal is about
				// magpie's own folder inside it, where the write went: the
				// server may have kept the account from making it, or, with
				// it there, from changing files in it — 坚果云 (Nutstore)'s
				// free tier refuses writes with 403 once the account's
				// upload quota is used up (#4927)
				if !d.there(ctx, d.url(folder)+"/") {
					return fmt.Errorf("the WebDAV server doesn't let magpie make its folder %s (HTTP 403): make the folder %s there first, or put an existing folder in the address", pathpkg.Join(dir, folder), folder)
				}
				return fmt.Errorf("the WebDAV server doesn't let this account change files in %s (HTTP 403): check the account may change files in that folder, and the account's storage quota is not used up", pathpkg.Join(dir, folder))
			}
		}
	}
	return fmt.Errorf("the WebDAV server doesn't let this account use %s (HTTP 403): the folder may not be there, or the account may not have access to it", dir)
}

// there is whether PROPFIND finds u: a server that answers 403 for what
// isn't there may do so for PROPFIND too.
func (d *dav) there(ctx context.Context, u string) bool {
	req, err := http.NewRequestWithContext(ctx, "PROPFIND", u, nil)
	if err != nil {
		return true
	}
	req.Header.Set("Depth", "0")
	if d.user != "" || d.pass != "" {
		req.SetBasicAuth(d.user, d.pass)
	}
	res, err := d.client.Do(req)
	if err != nil {
		return true
	}
	res.Body.Close()
	// one sent elsewhere isn't one that isn't there
	return res.StatusCode >= 200 && res.StatusCode < 400
}

// get reads the backup; nil data and no error when there is none yet, and
// errNotModified when it is still have. A server that doesn't do
// conditional reads sends the file, as it always did.
//
// The read asks for the file as it is, not compressed: the ETag it gives
// back is what the write after it matches with If-Match, and a server that
// compresses changes that ETag for the compressed copy. Apache's
// mod_deflate — InfiniCLOUD's (TeraCloud's) WebDAV is Apache — adds
// "-gzip" inside the quotes, and nginx and other proxies weaken it to
// W/"…"; either never matches the file in an If-Match, so every write after
// such a read was refused as changed meanwhile (#1362).
func (d *dav) get(ctx context.Context, have version) (data []byte, v version, err error) {
	if have.NoCondRead {
		d.noCondRead = true
	}
	if have.NoMove {
		d.noMove = true
	}
	cond := have.conditions()
	// a server that can't be asked with a condition is asked whether the
	// file changed with a HEAD (or PROPFIND) instead: a request, where a
	// read in full of an unchanged file costs a download each sync — on
	// 坚果云 (Nutstore) a 48 MB backup every few minutes, against a plan
	// that caps monthly downloads (#4927)
	if cond == nil && d.noCondRead && (have.ETag != "" || have.Modified != "") && d.same(ctx, have) {
		return nil, have, errNotModified
	}
	return d.fetch(ctx, have, cond)
}

// fetch is get's GET of the file, sent with cond.
func (d *dav) fetch(ctx context.Context, have version, cond map[string]string) (data []byte, v version, err error) {
	h := map[string]string{"Accept-Encoding": "identity"}
	for k, v := range cond {
		h[k] = v
	}
	res, err := d.send(ctx, http.MethodGet, d.url(folder, file), nil, h)
	if err != nil {
		return nil, version{}, err
	}
	// A server that breaks on a conditional read — 123pan answers a GET
	// sent with If-None-Match 500, half a minute later, where a file
	// unchanged was to be answered 304 (#4993); 坚果云 (Nutstore) answers
	// one 403 once the file is over about 10 MB, whatever the ETag, while
	// the same GET without it is 200 (#4927, measured by crispinzhao) — is
	// asked again without the conditions, and the version is marked, so no
	// read of this server is sent with a condition again: whether the file
	// changed is asked of a HEAD from then on (same). A read without
	// conditions that fails all the same is a server trouble of its own,
	// said as it is: a 403 then is the account's. That is why this read is
	// a GET, not same's HEAD: a HEAD that goes through says nothing of a
	// read refused.
	if cond != nil && (res.StatusCode >= 500 || res.StatusCode == http.StatusForbidden) {
		res.Body.Close()
		d.noCondRead = true
		return d.fetch(ctx, version{ETag: have.ETag, Modified: have.Modified, NoCondRead: true}, nil)
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotModified && cond != nil {
		return nil, have, errNotModified
	}
	// a Synology answers 403, not 404, for a file in a folder that isn't
	// there: before the first sync, magpie's folder isn't
	if res.StatusCode == http.StatusForbidden {
		if !d.there(ctx, d.url(folder)+"/") {
			return nil, version{}, nil
		}
		return nil, version{}, d.forbidden(ctx)
	}
	switch {
	// 409: the folder isn't there yet — how 坚果云 (Nutstore) answers a
	// read in it, where others say 404; put makes it
	case res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusGone || res.StatusCode == http.StatusConflict:
		return nil, version{}, nil
	case res.StatusCode != http.StatusOK:
		return nil, version{}, fmt.Errorf("reading %s from the WebDAV server: HTTP %d", file, res.StatusCode)
	}
	data, err = io.ReadAll(io.LimitReader(res.Body, 64<<20))
	if err != nil {
		return nil, version{}, err
	}
	// asked for as it is, the file still came compressed: Go unpacks it
	// only when it asked for gzip itself
	if data, err = unpacked("WebDAV", data, res.Header.Get("Content-Encoding")); err != nil {
		return nil, version{}, fmt.Errorf("reading %s from the WebDAV server: %w", file, err)
	}
	// a redirect that ended at something other than the file — a web
	// app's sign-in or files page — is said with where it went: the
	// address is the thing to fix
	if res.Request != nil && res.Request.Response != nil && !backupHead(bytes.TrimSpace(data)) {
		if f := whatIs(data); !f.Replace {
			to := *res.Request.URL
			to.RawQuery, to.Fragment, to.User = "", "", nil
			f.Moved = to.Host + to.Path
			return nil, version{}, &notBackup{f: f, where: "the file " + folder + "/" + file + " on the WebDAV server", cmd: "webdav", err: backup.ErrNotBackup}
		}
	}
	// the marking rides on every version read here, so the next sync
	// doesn't ask this server with a condition again
	v = versionOf(res.Header)
	v.NoCondRead, v.NoMove = d.noCondRead, d.noMove
	return data, v, nil
}

// same is whether the file is still have, as a HEAD of it says — or, from
// a HEAD that says no ETag, PROPFIND's getetag — for a server that can't be
// asked with a condition. ETags are compared weakly, as If-None-Match
// compares them: 坚果云 (Nutstore) says its ETags without quotes. False
// when neither says a version to compare, or anything fails: the file is
// then read in full, as before.
func (d *dav) same(ctx context.Context, have version) bool {
	u := d.url(folder, file)
	res, err := d.send(ctx, http.MethodHead, u, nil, nil)
	if err != nil {
		return false
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return false
	}
	hv := versionOf(res.Header)
	if have.ETag == "" {
		return hv.ETag == "" && have.Modified != "" && hv.Modified == have.Modified
	}
	e := hv.ETag
	if e == "" {
		_, _, e = d.stat(ctx, u)
	}
	return e != "" && weakETag(e) == weakETag(have.ETag)
}

// weakETag is an ETag as a weak comparison sees it: without W/ and quotes.
func weakETag(e string) string {
	return strings.Trim(strings.TrimPrefix(strings.TrimSpace(e), "W/"), `"`)
}

// put writes the backup, only over the version read (etag) when there was
// one, making the folder if the server has none. A write cut off on the way
// (magpie quitting for an update, a dropped line) leaves the server what
// came of it under the name it went to: 0 bytes on Koofr (char1es_lu on
// X), half of it on fnOS (#8129). Under the real name that is the last
// whole backup gone, and every sync after stops on it. So a write over a
// version read goes up under a temporary name first, is checked whole
// there, and is moved over the real one (MOVE, Overwrite: T): the server's
// file is the last whole backup until the move, and the new one after it.
// A first write, and a server that can't move one file over another, are
// written straight, as before.
func (d *dav) put(ctx context.Context, data []byte, etag string) (version, error) {
	if !d.noMove {
		if v, done, err := d.putMoved(ctx, data, etag); done {
			return v, err
		}
	}
	v, err := d.putAs(ctx, file, data, etag)
	v.NoMove = d.noMove
	return v, err
}

// tempName is the temporary file a write of data goes up as: named by its
// head, which holds its random nonce, so no other write (another
// computer's at the same moment) ever goes to it, and the next sync can
// remove the one a write cut off left (dropTemp).
func tempName(data []byte) string {
	h := sum(data)
	if s := sendingOf(data, ""); s != nil {
		h = s.Head
	}
	return tempFor(h)
}

func tempFor(head string) string { return file + "." + head[:min(len(head), 16)] + tempExt }

// tempExt ends the temporary file's name. It was .part once, a
// name Nextcloud keeps for its own uploads and answers 400 to, whatever its
// config says, so every write over a backup there failed (#8863; fadelldan
// on X).
const tempExt, oldTempExt = ".tmp", ".part"

// dropTemp removes the temporary file the write s went up as, if a cut
// left one there.
func (d *dav) dropTemp(ctx context.Context, s *sending) {
	if s == nil || d.noMove {
		return
	}
	d.drop(ctx, tempFor(s.Head))
	// one cut off by a magpie from before tempExt changed
	d.drop(ctx, strings.TrimSuffix(tempFor(s.Head), tempExt)+oldTempExt)
}

// drop removes name from magpie's folder: best effort, on its own short
// clock, so a write whose context ended still has its temporary file
// removed when the line is there.
func (d *dav) drop(ctx context.Context, name string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	if res, err := d.send(ctx, http.MethodDelete, d.url(folder, name), nil, nil); err == nil {
		res.Body.Close()
	}
}

// nameRefused is a PUT answer that may be about the temporary file's name
// and not about the write: the name isn't one the server takes (400, 422),
// or files of its kind aren't allowed there (403, 405, 415). The write then
// goes straight to the real name, and a refusal of that one is said as it is.
func nameRefused(code int) bool {
	switch code {
	case http.StatusBadRequest, http.StatusForbidden, http.StatusMethodNotAllowed,
		http.StatusUnsupportedMediaType, http.StatusUnprocessableEntity:
		return true
	}
	return false
}

// statusError is a write the server refused, with the status it answered.
type statusError struct {
	code int
	err  error
}

func (e *statusError) Error() string { return e.err.Error() }
func (e *statusError) Unwrap() error { return e.err }

// moveRefused is a MOVE answer that says the server can't do it here: not
// as asked (400), not allowed (403, 405), not done (501), not to that
// place (502), not over a file there (412), or the temporary file not
// found under its name (404, 409: a cloud drive behind the server that
// files an upload later). The write then goes straight to the real name.
func moveRefused(code int) bool {
	switch code {
	case http.StatusBadRequest, http.StatusForbidden, http.StatusNotFound, http.StatusMethodNotAllowed,
		http.StatusConflict, http.StatusPreconditionFailed, http.StatusNotImplemented, http.StatusBadGateway:
		return true
	}
	return false
}

// putMoved is put through a temporary file; done false when it goes
// straight to the real name instead: nothing written yet, and no temporary
// file left.
func (d *dav) putMoved(ctx context.Context, data []byte, etag string) (v version, done bool, err error) {
	// With no version read there is no whole backup there to keep (a first
	// write, or over a file that wasn't one): it goes straight, and a cut
	// first write is made again by its writer (TestSyncHealsAFirstWriteCutOffByQuitting).
	if etag == "" {
		return version{}, false, nil
	}
	real := d.url(folder, file)
	// A move can't be made only over the version read, as a PUT's
	// If-Match is: the real file's version is asked right before it, and
	// the write is told blind (version.Blind), so the next sync finds
	// another computer's write in the moment between (#1776). When the
	// version can't be told, or isn't the one read, the server judges: the
	// write goes straight, If-Match and all, and a 412 is another
	// computer's write, as it always was.
	e, err := d.etagOf(ctx, real)
	if err != nil {
		return version{}, false, nil
	}
	if e == "" {
		d.noMove = true // its versions can't be told before a move
		return version{}, false, nil
	}
	if weakETag(e) != weakETag(etag) {
		return version{}, false, nil
	}
	tmp := tempName(data)
	if _, err := d.putAs(ctx, tmp, data, ""); err != nil {
		d.drop(ctx, tmp)
		if se := (*statusError)(nil); errors.As(err, &se) && nameRefused(se.code) {
			d.noMove = true
			return version{}, false, nil
		}
		return version{}, true, err
	}
	res, err := d.send(ctx, "MOVE", d.url(folder, tmp), nil, map[string]string{"Destination": real, "Overwrite": "T"})
	if err != nil {
		// whether it moved is unknown: the real file is whole either way,
		// the old one or this one, and the next sync reads which
		return version{}, true, err
	}
	res.Body.Close()
	switch {
	case res.StatusCode >= 200 && res.StatusCode < 300:
	case moveRefused(res.StatusCode):
		d.drop(ctx, tmp)
		d.noMove = true
		return version{}, false, nil
	default:
		d.drop(ctx, tmp)
		return version{}, true, fmt.Errorf("moving %s into place on the WebDAV server: HTTP %d", file, res.StatusCode)
	}
	if _, err := d.check(ctx, real, file, len(data)); err != nil {
		return version{}, true, err
	}
	// Only an ETag the MOVE answered is this write's version, as only the
	// PUT's is in putAs: one read after it may be another computer's
	// write since. With none, the next sync reads the file in full.
	return version{ETag: res.Header.Get("ETag"), NoCondRead: d.noCondRead, Blind: true}, true, nil
}

// etagOf is the file at u's ETag, as a HEAD says it or else PROPFIND's
// getetag; "" when neither says one, and an error when the server
// couldn't be asked.
func (d *dav) etagOf(ctx context.Context, u string) (string, error) {
	res, err := d.send(ctx, http.MethodHead, u, nil, nil)
	if err != nil {
		return "", err
	}
	res.Body.Close()
	if res.StatusCode >= 500 && res.StatusCode != http.StatusNotImplemented {
		return "", fmt.Errorf("asking the WebDAV server for %s: HTTP %d", file, res.StatusCode)
	}
	if res.StatusCode == http.StatusOK {
		if e := res.Header.Get("ETag"); e != "" {
			return e, nil
		}
	}
	_, _, e := d.stat(ctx, u)
	return e, nil
}

// putAs PUTs data as name in magpie's folder, only over the version etag
// when there is one, making the folder if the server has none. Relays and
// tunnels cut long writes short, and the half that lands reads back as
// "not a magpie backup" on every sync after, so what a write kept is read
// back and compared; a short write is tried again and told as itself in
// the end.
func (d *dav) putAs(ctx context.Context, name string, data []byte, etag string) (version, error) {
	h := map[string]string{"Content-Type": "application/octet-stream"}
	if etag != "" {
		h["If-Match"] = etag
	}
	u := d.url(folder, name)
	for try, writes := 0, 0; ; try++ {
		res, err := d.send(ctx, http.MethodPut, u, data, h)
		if err != nil {
			return version{}, err
		}
		res.Body.Close()
		switch {
		case res.StatusCode >= 200 && res.StatusCode < 300:
			writes++
			he, cerr := d.check(ctx, u, name, len(data))
			if cerr != nil {
				if writes < 3 {
					// the half file is a new version: the retry matches
					// it — the ETag the PUT answered, else the one the
					// check read; with neither, the old one goes, for it
					// can't hold any more
					if e := res.Header.Get("ETag"); e != "" {
						h["If-Match"] = e
					} else if he != "" {
						h["If-Match"] = he
					} else {
						delete(h, "If-Match")
					}
					continue
				}
				return version{}, cerr
			}
			// an ETag said here is the version written; with none, the
			// next sync reads the file in full, as before. noCondRead
			// rides along: it is the server's, not the version's, and the
			// write's version is the one the next sync reads with
			return version{ETag: res.Header.Get("ETag"), NoCondRead: d.noCondRead}, nil
		case res.StatusCode == http.StatusPreconditionFailed:
			return version{}, errChanged
		case res.StatusCode == http.StatusForbidden && (try > 0 || d.there(ctx, d.url(folder)+"/")):
			return version{}, &statusError{res.StatusCode, d.forbidden(ctx)}
		// a 403 for a folder not there (a Synology) is made as a 404 is
		case (res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusConflict || res.StatusCode == http.StatusForbidden) && try == 0:
			if err := d.mkcol(ctx); err != nil {
				return version{}, err
			}
			continue
		case res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusConflict:
			return version{}, d.nowhere(ctx, res.StatusCode)
		}
		return version{}, &statusError{res.StatusCode, fmt.Errorf("writing %s to the WebDAV server: HTTP %d", name, res.StatusCode)}
	}
}

// check says so when the server kept less than what was sent: relays and
// tunnels cut long writes short, and the half that lands reads back as
// "not a magpie backup" on every sync after. The size is enough — a short
// file is the whole failure — so no download rides on a write. It gives
// back the ETag it saw, for a retry to match the file as the short write
// left it. A HEAD that can't be done — an error, or not a 200 — leaves the
// write unchecked: it landed either way. A HEAD that says short is asked
// again of PROPFIND, which costs a request only then.
func (d *dav) check(ctx context.Context, u, name string, want int) (etag string, err error) {
	res, err := d.send(ctx, http.MethodHead, u, nil, nil)
	if err != nil {
		return "", nil
	}
	res.Body.Close()
	// a server without a say on HEAD can't be checked; the read after it
	// tells
	if res.StatusCode != http.StatusOK {
		return "", nil
	}
	etag = res.Header.Get("ETag")
	n := res.ContentLength
	if n < 0 || int(n) >= want {
		return etag, nil
	}
	// a HEAD's Content-Length isn't always the file's: 坚果云 (Nutstore)
	// answered a 6869-byte usage file's with 0 on every try (#1259). The
	// length WebDAV keeps for a file is PROPFIND's getcontentlength, which
	// every client of it reads, so a short HEAD is asked of that before it
	// is believed; with no length there, the HEAD's stands
	if m, ok := d.length(ctx, u); ok {
		if m >= int64(want) {
			return etag, nil
		}
		n = m
	}
	return etag, fmt.Errorf("the WebDAV server kept %d of %d bytes of %s: the write was cut short — sync again, and if it keeps happening the network to the server is dropping long uploads", n, want, name)
}

// length is the file at u's size as PROPFIND (Depth 0) says it; false when
// it says none.
func (d *dav) length(ctx context.Context, u string) (int64, bool) {
	n, ok, _ := d.stat(ctx, u)
	return n, ok
}

// stat is the file at u as PROPFIND (Depth 0) says it: its size (false when
// it says none) and its getetag ("" when none).
func (d *dav) stat(ctx context.Context, u string) (n int64, hasLen bool, etag string) {
	res, err := d.send(ctx, "PROPFIND", u, nil, map[string]string{"Depth": "0"})
	if err != nil {
		return 0, false, ""
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusMultiStatus {
		return 0, false, ""
	}
	var ms struct {
		Responses []struct {
			Length string `xml:"propstat>prop>getcontentlength"`
			ETag   string `xml:"propstat>prop>getetag"`
		} `xml:"response"`
	}
	if xml.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&ms) != nil {
		return 0, false, ""
	}
	for _, r := range ms.Responses {
		if etag == "" {
			etag = strings.TrimSpace(r.ETag)
		}
		if hasLen {
			continue
		}
		if m, err := strconv.ParseInt(strings.TrimSpace(r.Length), 10, 64); err == nil && m >= 0 {
			n, hasLen = m, true
		}
	}
	return n, hasLen, etag
}

func (d *dav) mkcol(ctx context.Context) error {
	res, err := d.do(ctx, "MKCOL", d.url(folder)+"/", nil, nil)
	if err != nil {
		return err
	}
	res.Body.Close()
	// 405: it is there already; 409: the folder above it isn't
	if res.StatusCode == http.StatusConflict {
		return fmt.Errorf("there is no folder %s on the WebDAV server (HTTP 409): make it there first, or leave it out of the address", d.base.Path)
	}
	if res.StatusCode >= 300 && res.StatusCode != http.StatusMethodNotAllowed {
		return fmt.Errorf("making the folder %s on the WebDAV server: HTTP %d", folder, res.StatusCode)
	}
	return nil
}

// nowhere is a folder made, or said to be there, that a file still can't be
// put in: OpenList's and Alist's /dav/ is a list of their storages, where
// MKCOL answers 405 and PUT 404 — the address has to go into one of them.
func (d *dav) nowhere(ctx context.Context, code int) error {
	dir := d.base.Path
	if dir == "" {
		dir = "/"
	}
	subs, status := d.folders(ctx)
	if status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusGone {
		return fmt.Errorf("there is no folder %s on the WebDAV server (HTTP %d): make it there first, or leave it out of the address", dir, code)
	}
	msg := fmt.Sprintf("the WebDAV server has nowhere to put the folder %s in %s (HTTP %d): the address has to be a folder files can be written in", folder, dir, code)
	if len(subs) > 0 {
		u := *d.base
		u.Path = strings.TrimRight(u.Path, "/") + "/" + subs[0]
		msg += fmt.Sprintf(" — on OpenList or Alist, one of its storages (%s), like %s", strings.Join(subs, ", "), u.String())
	}
	return errors.New(msg)
}

// folders are the folders in the address's folder, as PROPFIND lists them,
// and what it answered.
func (d *dav) folders(ctx context.Context) ([]string, int) {
	req, err := http.NewRequestWithContext(ctx, "PROPFIND", d.url(), nil)
	if err != nil {
		return nil, 0
	}
	req.Header.Set("Depth", "1")
	if d.user != "" || d.pass != "" {
		req.SetBasicAuth(d.user, d.pass)
	}
	res, err := d.client.Do(req)
	if err != nil {
		return nil, 0
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusMultiStatus {
		return nil, res.StatusCode
	}
	var ms struct {
		Responses []struct {
			Href       string    `xml:"href"`
			Collection *struct{} `xml:"propstat>prop>resourcetype>collection"`
		} `xml:"response"`
	}
	if xml.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&ms) != nil {
		return nil, res.StatusCode
	}
	self := strings.TrimRight(d.base.Path, "/")
	var out []string
	for _, r := range ms.Responses {
		h := r.Href
		if u, err := url.Parse(h); err == nil {
			h = u.Path
		}
		h = strings.TrimRight(h, "/")
		if r.Collection == nil || h == self || pathpkg.Dir(h) != self && !(self == "" && pathpkg.Dir(h) == "/") {
			continue
		}
		if len(out) < 5 {
			out = append(out, pathpkg.Base(h))
		}
	}
	return out, res.StatusCode
}
