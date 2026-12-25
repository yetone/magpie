package davsync

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/textproto"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

// gdrive keeps the backup in the user's Google Drive (shangyuan0818 on X),
// at My Drive/<prefix>/magpie/magpie.magpie-backup, usage beside it in
// magpie/usage. The user signs in with Google in the browser (the
// installed-app loopback flow, with PKCE); no key or token is ever pasted.
// Password is the refresh token that sign-in gave, kept in sync.json as
// every kind's secret is, never shown, never in the setup text.
//
// The scope is drive.file alone: magpie sees and changes only the files
// and folders it made itself, nothing else in the user's Drive, and the
// scope is one Google calls non-sensitive. The files are in My Drive,
// where the user can see and download them. A folder the user makes by
// hand isn't one magpie can see: it makes its own.
//
// Drive v3 has no conditional write magpie can count on, so a write is
// checked, then made (as S3's HEAD then PUT): the file's head revision is
// read, compared with the one this computer read, and the new content goes
// over it only when they are the same. The version written is said to be
// Blind, so the next sync reads it back and merges again when another
// computer's write went over it in the moment between. Two first writes
// at once can both make a file: the one made first (by createdTime, then
// id) is the file, and the other computer deletes its own and syncs again.
//
// The address is gdrive://<email>[/<prefix>]: the Google account signed
// in, and the folders in My Drive the magpie folder is made in.
type gdrive struct {
	email   string
	path    []string // the folders from My Drive to the magpie folder, magpie last
	refresh string
	client  *http.Client
	// the folders' ids as found or made by this one
	folders map[string]string
	usage   map[string]gdFile // sub's files by name, as list found them
	sub     sub
}

// gdriveClientID and gdriveClientSecret are magpie's own Google OAuth
// client, of the "Desktop app" type with the Drive API on, set when the
// release is built (-ldflags -X …/davsync.gdriveClientID=…). Google asks a
// desktop client for its secret too, which isn't secret in an app given
// to everyone. With none, Google Drive isn't offered (GDriveAvailable).
var (
	gdriveClientID     string
	gdriveClientSecret string
)

// Google's endpoints; tests point them at a fake.
var (
	gdriveAuthURL  = "https://accounts.google.com/o/oauth2/v2/auth"
	gdriveTokenURL = "https://oauth2.googleapis.com/token"
	gdriveAPI      = "https://www.googleapis.com"
)

// gdriveScope is what magpie asks for: the files it makes, nothing else.
const gdriveScope = "https://www.googleapis.com/auth/drive.file"

const gdriveFolderType = "application/vnd.google-apps.folder"

// GDriveAvailable is whether this build can sign in to Google Drive: it
// has magpie's Google client. Settings and the CLI offer Drive only then.
func GDriveAvailable() bool { return gdriveClientID != "" && gdriveClientSecret != "" }

// errNoGDrive is a Drive setup in a build without magpie's Google client.
var errNoGDrive = errors.New("this build of magpie can't sign in to Google Drive")

// GDrive is whether c keeps the file in Google Drive.
func (c Config) GDrive() bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(c.URL)), "gdrive://")
}

// gdriveParts are a gdrive:// address's account and folders.
func gdriveParts(address string) (email string, prefix []string) {
	rest := strings.TrimSpace(address)
	if len(rest) >= 9 && strings.EqualFold(rest[:9], "gdrive://") {
		rest = rest[9:]
	}
	email, rest, _ = strings.Cut(rest, "/")
	for _, p := range strings.Split(rest, "/") {
		if p = strings.TrimSpace(p); p != "" {
			prefix = append(prefix, p)
		}
	}
	return strings.ToLower(strings.TrimSpace(email)), prefix
}

// GDriveAddress is the address for account's Drive, the magpie folder in
// folder (a path in My Drive; none is My Drive itself).
func GDriveAddress(account, folder string) string {
	_, prefix := gdriveParts("x/" + folder)
	a := "gdrive://" + strings.ToLower(strings.TrimSpace(account))
	if len(prefix) > 0 {
		a += "/" + strings.Join(prefix, "/")
	}
	return a
}

// GDriveAccount is the Google account a gdrive:// address is in; none for
// another kind.
func GDriveAccount(address string) string {
	if !(Config{URL: address}).GDrive() {
		return ""
	}
	email, _ := gdriveParts(address)
	return email
}

// GDriveFolder is c's folder in My Drive, as the form shows it; none for
// My Drive itself or another kind.
func (c Config) GDriveFolder() string {
	if !c.GDrive() {
		return ""
	}
	_, prefix := gdriveParts(c.URL)
	return strings.Join(prefix, "/")
}

func newGDrive(c Config) (*gdrive, error) {
	if !GDriveAvailable() {
		return nil, errNoGDrive
	}
	email, prefix := gdriveParts(c.URL)
	if strings.Count(email, "@") != 1 || strings.HasPrefix(email, "@") || strings.HasSuffix(email, "@") {
		return nil, fmt.Errorf("%q is not a Google Drive address (gdrive://<email>[/<folder>]): sign in with Google", c.URL)
	}
	return &gdrive{email: email, path: append(prefix, folder), refresh: c.Password, client: syncClient,
		folders: map[string]string{}}, nil
}

// where names the backup in messages.
func (g *gdrive) where() string {
	return strings.Join(g.path, "/") + "/" + file + " in the Google Drive of " + g.email
}

// ---- access tokens ---------------------------------------------------------

// gdriveTokens are the access tokens the refresh tokens gave, by the
// refresh token's sum, until they expire: one per hour, not per request.
var gdriveTokens = struct {
	sync.Mutex
	m map[string]gdriveAccess
}{m: map[string]gdriveAccess{}}

type gdriveAccess struct {
	token  string
	expiry time.Time
}

// errGDriveSignedOut is a refresh token Google no longer takes: revoked,
// expired, or the account's password changed.
type errGDriveSignedOut struct{ email, why string }

func (e *errGDriveSignedOut) Error() string {
	return fmt.Sprintf("Google ended magpie's sign-in to the Google Drive of %s (%s): sign in with Google again in Settings › Sync (magpie drive on)", e.email, e.why)
}

// tokenErr is what a token endpoint said went wrong.
type tokenErr struct {
	Error       string `json:"error"`
	Description string `json:"error_description"`
}

// access is an access token for g's sign-in; a new one when fresh, or
// when the one held was refused.
func (g *gdrive) access(ctx context.Context, fresh bool) (string, error) {
	if g.refresh == "" {
		return "", fmt.Errorf("Google Drive sync has no sign-in for %s: sign in with Google in Settings › Sync (magpie drive on)", g.email)
	}
	key := sum([]byte(g.refresh))
	gdriveTokens.Lock()
	t, ok := gdriveTokens.m[key]
	gdriveTokens.Unlock()
	if ok && !fresh && time.Until(t.expiry) > time.Minute {
		return t.token, nil
	}
	form := url.Values{"grant_type": {"refresh_token"}, "refresh_token": {g.refresh},
		"client_id": {gdriveClientID}, "client_secret": {gdriveClientSecret}}
	var tok struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	if err := gdrivePostToken(ctx, g.client, form, &tok); err != nil {
		var te *tokenFailure
		if errors.As(err, &te) && te.Code == "invalid_grant" {
			gdriveTokens.Lock()
			delete(gdriveTokens.m, key)
			gdriveTokens.Unlock()
			return "", &errGDriveSignedOut{email: g.email, why: strings.TrimSuffix(te.Code+": "+te.Description, ": ")}
		}
		return "", err
	}
	if tok.AccessToken == "" {
		return "", errors.New("Google sent back no access token for Google Drive")
	}
	if tok.ExpiresIn <= 0 {
		tok.ExpiresIn = 3600
	}
	gdriveTokens.Lock()
	gdriveTokens.m[key] = gdriveAccess{token: tok.AccessToken, expiry: time.Now().Add(time.Duration(tok.ExpiresIn) * time.Second)}
	gdriveTokens.Unlock()
	return tok.AccessToken, nil
}

// tokenFailure is a refusal from Google's token endpoint.
type tokenFailure struct {
	Status            int
	Code, Description string
}

func (e *tokenFailure) Error() string {
	return "Google's sign-in said " + e.Code + ": " + e.Description
}

// gdrivePostToken posts form to Google's token endpoint and reads its
// answer into out.
func gdrivePostToken(ctx context.Context, client *http.Client, form url.Values, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, gdriveTokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return err
	}
	if res.StatusCode == http.StatusOK {
		if err := json.Unmarshal(b, out); err != nil {
			return fmt.Errorf("Google's sign-in answer couldn't be read: %w", err)
		}
		return nil
	}
	if e := limited("Google sign-in", res.StatusCode, res.Header); e != nil {
		return e
	}
	var te tokenErr
	json.Unmarshal(b, &te)
	switch te.Error {
	case "invalid_grant":
		return &tokenFailure{Status: res.StatusCode, Code: te.Error, Description: te.Description}
	case "invalid_client", "unauthorized_client":
		return fmt.Errorf("Google turned away magpie's Google client (%s): this build's Google Drive sign-in doesn't work; update magpie", te.Error)
	}
	if te.Error != "" {
		return fmt.Errorf("Google's sign-in said HTTP %d %s: %s", res.StatusCode, te.Error, te.Description)
	}
	return fmt.Errorf("Google's sign-in said HTTP %d", res.StatusCode)
}

// ---- requests ----------------------------------------------------------------

// send makes a request to Drive's API (path after www.googleapis.com) with
// the access token; one Google refuses is renewed and the request made
// once more.
func (g *gdrive) send(ctx context.Context, method, path string, body []byte, contentType string) (*http.Response, error) {
	for try := 0; ; try++ {
		tok, err := g.access(ctx, try > 0)
		if err != nil {
			return nil, err
		}
		var r io.Reader
		if body != nil {
			r = bytes.NewReader(body)
		}
		req, err := http.NewRequestWithContext(ctx, method, gdriveAPI+path, r)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+tok)
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		res, err := g.client.Do(req)
		if err != nil {
			return nil, err
		}
		if res.StatusCode != http.StatusUnauthorized || try > 0 {
			return res, nil
		}
		io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))
		res.Body.Close()
	}
}

// gdError is what Drive says went wrong.
type gdError struct {
	Status  int
	Reason  string
	Message string
	After   time.Duration
}

func readGDError(res *http.Response) gdError {
	var body struct {
		Error struct {
			Message string `json:"message"`
			Errors  []struct {
				Reason string `json:"reason"`
			} `json:"errors"`
			Status string `json:"status"`
		} `json:"error"`
	}
	b, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	json.Unmarshal(b, &body)
	e := gdError{Status: res.StatusCode, Message: strings.TrimSpace(body.Error.Message), After: retryAfter(res.Header.Get("Retry-After"))}
	if len(body.Error.Errors) > 0 {
		e.Reason = body.Error.Errors[0].Reason
	}
	if e.Reason == "" {
		e.Reason = body.Error.Status
	}
	return e
}

func (e gdError) String() string {
	s := fmt.Sprintf("HTTP %d", e.Status)
	if e.Reason != "" {
		s += " " + e.Reason
	}
	return s
}

// explain says what an answer to reading, writing, listing or removing
// meant.
func (g *gdrive) explain(op string, e gdError) error {
	verb := map[string]string{"read": "reading", "write": "writing", "list": "listing", "remove": "removing"}[op]
	switch {
	case e.Status == http.StatusTooManyRequests || e.Status == http.StatusServiceUnavailable ||
		e.Reason == "rateLimitExceeded" || e.Reason == "userRateLimitExceeded":
		return &rateLimited{kind: "Google Drive", status: e.Status, after: e.After}
	case e.Status == http.StatusUnauthorized:
		return fmt.Errorf("Google Drive refused magpie's sign-in for %s (%s): sign in with Google again in Settings › Sync (magpie drive on)", g.email, e)
	case e.Reason == "storageQuotaExceeded" || e.Reason == "quotaExceeded":
		return fmt.Errorf("the Google Drive of %s is full (%s): free some space in it, and sync again", g.email, e)
	case e.Reason == "insufficientPermissions" || e.Reason == "insufficientFilePermissions" || e.Reason == "PERMISSION_DENIED" && strings.Contains(e.Message, "scope"):
		return fmt.Errorf("Google Drive doesn't let magpie %s %s (%s): sign in with Google again, and allow magpie to see and change the files it makes", op, g.where(), e)
	case e.Reason == "accessNotConfigured" || e.Reason == "SERVICE_DISABLED":
		return fmt.Errorf("Google Drive's API is off for magpie's Google client (%s): update magpie", e)
	case e.Reason == "domainPolicy":
		return fmt.Errorf("the Google Workspace of %s doesn't let apps reach its Drive (%s): its administrator decides", g.email, e)
	}
	if e.Message != "" {
		return fmt.Errorf("%s %s: %s: %s", verb, g.where(), e, e.Message)
	}
	return fmt.Errorf("%s %s: %s", verb, g.where(), e)
}

// gdFile is a file or folder a listing names.
type gdFile struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	MimeType string `json:"mimeType"`
	Revision string `json:"headRevisionId"`
	MD5      string `json:"md5Checksum"`
	Created  string `json:"createdTime"`
	Trashed  bool   `json:"trashed"`
}

const gdFields = "id,name,mimeType,headRevisionId,md5Checksum,createdTime,trashed"

// tag is f's version: its id, its head revision and its content's sum,
// so another write to it, or another file in its place, is a new one.
func (f gdFile) tag() string { return f.ID + ":" + f.Revision + ":" + f.MD5 }

// firstMade is the file of files that counts: the one made first, by
// createdTime and then by id, so two computers that each made one agree
// on which.
func firstMade(files []gdFile) gdFile {
	return slices.MinFunc(files, func(a, b gdFile) int {
		if c := strings.Compare(a.Created, b.Created); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
}

// quoted is s as a Drive query's string.
func quoted(s string) string {
	return "'" + strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(s) + "'"
}

// children are parent's files (folders, or not) under name, or all of
// them with no name: an error, never a part of the list, when it can't be
// read whole. pages bounds how many pages of 1000 are read.
func (g *gdrive) children(ctx context.Context, parent, name string, folders bool, pages int) ([]gdFile, error) {
	q := quoted(parent) + " in parents and trashed = false"
	if name != "" {
		q += " and name = " + quoted(name)
	}
	if folders {
		q += " and mimeType = " + quoted(gdriveFolderType)
	} else {
		q += " and mimeType != " + quoted(gdriveFolderType)
	}
	var out []gdFile
	seen := map[string]bool{}
	token := ""
	for page := 0; page < pages; page++ {
		v := url.Values{"q": {q}, "spaces": {"drive"}, "pageSize": {"1000"}, "orderBy": {"createdTime"},
			"fields": {"nextPageToken,files(" + gdFields + ")"}}
		if token != "" {
			v.Set("pageToken", token)
		}
		res, err := g.send(ctx, http.MethodGet, "/drive/v3/files?"+v.Encode(), nil, "")
		if err != nil {
			return nil, err
		}
		if res.StatusCode != http.StatusOK {
			e := readGDError(res)
			res.Body.Close()
			return nil, g.explain("list", e)
		}
		var l struct {
			Files []gdFile `json:"files"`
			Next  string   `json:"nextPageToken"`
		}
		err = json.NewDecoder(io.LimitReader(res.Body, 16<<20)).Decode(&l)
		res.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("listing %s in Google Drive: %w", strings.Join(g.path, "/"), err)
		}
		for _, f := range l.Files {
			if !f.Trashed && (name == "" || f.Name == name) {
				out = append(out, f)
			}
		}
		if l.Next == "" {
			return out, nil
		}
		if seen[l.Next] {
			return nil, fmt.Errorf("listing %s in Google Drive: incomplete listing (a repeated page token)", strings.Join(g.path, "/"))
		}
		seen[l.Next] = true
		token = l.Next
	}
	return nil, fmt.Errorf("listing %s in Google Drive: incomplete listing after %d pages", strings.Join(g.path, "/"), pages)
}

// folder is the id of the folder at path (from My Drive, path[0] first);
// none and no error when it isn't there and make is false. A folder made
// here that turns out to have a twin made first (another computer's at
// the same moment) is removed for it.
func (g *gdrive) folder(ctx context.Context, path []string, mk bool) (string, error) {
	parent := "root"
	for i, name := range path {
		key := strings.Join(path[:i+1], "/")
		if id := g.folders[key]; id != "" {
			parent = id
			continue
		}
		found, err := g.children(ctx, parent, name, true, 10)
		if err != nil {
			return "", err
		}
		if len(found) == 0 {
			if !mk {
				return "", nil
			}
			made, err := g.create(ctx, name, parent, gdriveFolderType, nil)
			if err != nil {
				return "", err
			}
			if found, err = g.children(ctx, parent, name, true, 10); err != nil {
				return "", err
			}
			if !slices.ContainsFunc(found, func(f gdFile) bool { return f.ID == made.ID }) {
				found = append(found, made)
			}
			if f := firstMade(found); f.ID != made.ID {
				g.delete(ctx, made.ID) // a twin made first: it is the folder
			}
		}
		parent = firstMade(found).ID
		g.folders[key] = parent
	}
	return parent, nil
}

// create makes a file (data, or none for a folder) named name in parent.
func (g *gdrive) create(ctx context.Context, name, parent, mimeType string, data []byte) (gdFile, error) {
	meta, _ := json.Marshal(map[string]any{"name": name, "parents": []string{parent}, "mimeType": mimeType})
	var res *http.Response
	var err error
	if mimeType == gdriveFolderType {
		res, err = g.send(ctx, http.MethodPost, "/drive/v3/files?fields="+url.QueryEscape(gdFields), meta, "application/json; charset=UTF-8")
	} else {
		var b bytes.Buffer
		w := multipart.NewWriter(&b)
		p, _ := w.CreatePart(textproto.MIMEHeader{"Content-Type": {"application/json; charset=UTF-8"}})
		p.Write(meta)
		p, _ = w.CreatePart(textproto.MIMEHeader{"Content-Type": {mimeType}})
		p.Write(data)
		w.Close()
		res, err = g.send(ctx, http.MethodPost, "/upload/drive/v3/files?uploadType=multipart&fields="+url.QueryEscape(gdFields), b.Bytes(), "multipart/related; boundary="+w.Boundary())
	}
	if err != nil {
		return gdFile{}, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return gdFile{}, g.explain("write", readGDError(res))
	}
	var f gdFile
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&f); err != nil || f.ID == "" {
		return gdFile{}, fmt.Errorf("writing %s: Google Drive's answer didn't name the file", g.where())
	}
	return f, nil
}

// update puts data in place of file id's content.
func (g *gdrive) update(ctx context.Context, id string, data []byte) (gdFile, error) {
	if data == nil {
		data = []byte{}
	}
	res, err := g.send(ctx, http.MethodPatch, "/upload/drive/v3/files/"+url.PathEscape(id)+"?uploadType=media&fields="+url.QueryEscape(gdFields), data, "application/octet-stream")
	if err != nil {
		return gdFile{}, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		e := readGDError(res)
		if e.Status == http.StatusNotFound {
			return gdFile{}, errChanged // removed meanwhile
		}
		return gdFile{}, g.explain("write", e)
	}
	var f gdFile
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&f); err != nil || f.ID == "" {
		return gdFile{}, fmt.Errorf("writing %s: Google Drive's answer didn't name the file", g.where())
	}
	return f, nil
}

// meta is file id as it is now; ok false when it is gone or in the trash.
func (g *gdrive) meta(ctx context.Context, id string) (gdFile, bool, error) {
	res, err := g.send(ctx, http.MethodGet, "/drive/v3/files/"+url.PathEscape(id)+"?fields="+url.QueryEscape(gdFields), nil, "")
	if err != nil {
		return gdFile{}, false, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return gdFile{}, false, nil
	}
	if res.StatusCode != http.StatusOK {
		return gdFile{}, false, g.explain("read", readGDError(res))
	}
	var f gdFile
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&f); err != nil {
		return gdFile{}, false, fmt.Errorf("reading %s: %w", g.where(), err)
	}
	return f, !f.Trashed, nil
}

// download is file id's content; errChanged when it is gone.
func (g *gdrive) download(ctx context.Context, id string) ([]byte, error) {
	res, err := g.send(ctx, http.MethodGet, "/drive/v3/files/"+url.PathEscape(id)+"?alt=media", nil, "")
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return nil, errChanged
	}
	if res.StatusCode != http.StatusOK {
		return nil, g.explain("read", readGDError(res))
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, 64<<20))
	if err != nil {
		return nil, err
	}
	return unpacked("Google Drive", data, res.Header.Get("Content-Encoding"))
}

// delete removes file id for good (magpie's own: drive.file deletes no
// other); gone already is no error.
func (g *gdrive) delete(ctx context.Context, id string) error {
	res, err := g.send(ctx, http.MethodDelete, "/drive/v3/files/"+url.PathEscape(id), nil, "")
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode >= 200 && res.StatusCode < 300 || res.StatusCode == http.StatusNotFound {
		io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))
		return nil
	}
	return g.explain("remove", readGDError(res))
}

// ---- the backup ----------------------------------------------------------------

// get reads the backup; nil data and no error when there is none yet, and
// errNotModified when it is still have. Content that doesn't match the sum
// Drive gave for the revision listed (a write landing between the listing
// and the download) is read again.
func (g *gdrive) get(ctx context.Context, have version) ([]byte, version, error) {
	for try := 0; try < 3; try++ {
		dir, err := g.folder(ctx, g.path, false)
		if err != nil || dir == "" {
			return nil, version{}, err
		}
		found, err := g.children(ctx, dir, file, false, 10)
		if err != nil || len(found) == 0 {
			return nil, version{}, err
		}
		f := firstMade(found)
		if have.ETag != "" && have.ETag == f.tag() {
			return nil, have, errNotModified
		}
		data, err := g.download(ctx, f.ID)
		if errors.Is(err, errChanged) {
			continue // removed meanwhile: listed again
		}
		if err != nil {
			return nil, version{}, err
		}
		if f.MD5 != "" && md5hex(data) != f.MD5 {
			continue // another write meanwhile: read again
		}
		return data, version{ETag: f.tag()}, nil
	}
	return nil, version{}, fmt.Errorf("reading %s: it changed each time it was read; sync again", g.where())
}

func md5hex(b []byte) string {
	s := md5.Sum(b)
	return hex.EncodeToString(s[:])
}

// put writes the backup over the version read (etag), checked just before
// (Drive has no conditional write), or, with none, as a new file where
// there is none: errChanged when another computer's write is there.
func (g *gdrive) put(ctx context.Context, data []byte, etag string) (version, error) {
	if etag != "" {
		id, _, _ := strings.Cut(etag, ":")
		f, ok, err := g.meta(ctx, id)
		if err != nil {
			return version{}, err
		}
		if !ok || f.tag() != etag {
			return version{}, errChanged
		}
		f, err = g.update(ctx, id, data)
		if err != nil {
			return version{}, err
		}
		return version{ETag: f.tag(), Blind: true}, nil
	}
	dir, err := g.folder(ctx, g.path, true)
	if err != nil {
		return version{}, err
	}
	found, err := g.children(ctx, dir, file, false, 10)
	if err != nil {
		return version{}, err
	}
	if len(found) > 0 {
		return version{}, errChanged // another computer's first write
	}
	if data == nil {
		data = []byte{}
	}
	made, err := g.create(ctx, file, dir, "application/octet-stream", data)
	if err != nil {
		return version{}, err
	}
	// two first writes at once: the file made first is the one
	if found, err = g.children(ctx, dir, file, false, 10); err != nil {
		return version{}, err
	}
	if !slices.ContainsFunc(found, func(f gdFile) bool { return f.ID == made.ID }) {
		found = append(found, made)
	}
	if f := firstMade(found); f.ID != made.ID {
		g.delete(ctx, made.ID)
		return version{}, errChanged
	}
	return version{ETag: made.tag(), Blind: true}, nil
}

// ---- usage files, in <prefix>/magpie/usage (usage.go) ----------------------------

func (g *gdrive) usagePath() []string { return slices.Concat(g.path, strings.Split(g.sub.dir(), "/")) }

func (g *gdrive) list(ctx context.Context) (map[string]string, error) {
	dir, err := g.folder(ctx, g.usagePath(), false)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	g.usage = map[string]gdFile{}
	if dir == "" {
		return out, nil
	}
	// shareWith removes cached days absent from the listing, so a partial
	// one is an error, never the whole set
	all, err := g.children(ctx, dir, "", false, 100)
	if err != nil {
		g.usage = nil
		return nil, err
	}
	byName := map[string][]gdFile{}
	for _, f := range all {
		if f.Name != "" && !strings.Contains(f.Name, "/") {
			byName[f.Name] = append(byName[f.Name], f)
		}
	}
	for name, fs := range byName {
		f := firstMade(fs)
		g.usage[name] = f
		out[name] = f.tag()
	}
	return out, nil
}

// usageFile is the usage file named name; ok false when there is none.
func (g *gdrive) usageFile(ctx context.Context, name string, mk bool) (dir string, f gdFile, ok bool, err error) {
	if dir, err = g.folder(ctx, g.usagePath(), mk); err != nil || dir == "" {
		return dir, gdFile{}, false, err
	}
	if g.usage != nil {
		f, ok = g.usage[name]
		return dir, f, ok, nil
	}
	found, err := g.children(ctx, dir, name, false, 10)
	if err != nil || len(found) == 0 {
		return dir, gdFile{}, false, err
	}
	return dir, firstMade(found), true, nil
}

func (g *gdrive) read(ctx context.Context, name string) ([]byte, error) {
	_, f, ok, err := g.usageFile(ctx, name, false)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("reading %s/%s in Google Drive: there is no such file", strings.Join(g.usagePath(), "/"), name)
	}
	data, err := g.download(ctx, f.ID)
	if errors.Is(err, errChanged) {
		return nil, fmt.Errorf("reading %s/%s in Google Drive: it was removed meanwhile", strings.Join(g.usagePath(), "/"), name)
	}
	return data, err
}

func (g *gdrive) write(ctx context.Context, name string, data []byte) error {
	dir, f, ok, err := g.usageFile(ctx, name, true)
	if err != nil {
		return err
	}
	if ok {
		nf, err := g.update(ctx, f.ID, data)
		if !errors.Is(err, errChanged) {
			if err == nil && g.usage != nil {
				g.usage[name] = nf
			}
			return err
		}
		// removed meanwhile: made again
	}
	if data == nil {
		data = []byte{}
	}
	nf, err := g.create(ctx, name, dir, "application/octet-stream", data)
	if err == nil && g.usage != nil {
		g.usage[name] = nf
	}
	return err
}

func (g *gdrive) remove(ctx context.Context, name string) error {
	dir, err := g.folder(ctx, g.usagePath(), false)
	if err != nil || dir == "" {
		return err
	}
	found, err := g.children(ctx, dir, name, false, 10)
	if err != nil {
		return err
	}
	for _, f := range found {
		if err := g.delete(ctx, f.ID); err != nil {
			return err
		}
	}
	delete(g.usage, name)
	return nil
}

// ---- signing in ------------------------------------------------------------------

// GDriveSignIn is how a sign-in to Google Drive went: Done when it ended,
// with the account's Email when it worked and Error when it didn't.
type GDriveSignIn struct {
	ID    string `json:"id"`
	URL   string `json:"url,omitempty"` // the page to open in the browser
	Done  bool   `json:"done"`
	Email string `json:"email,omitempty"`
	Error string `json:"error,omitempty"`
}

// gdriveFlow is a sign-in under way, or ended and not yet taken by
// Configure: its refresh token is held here, never handed to the page.
type gdriveFlow struct {
	st                        GDriveSignIn
	verifier, state, redirect string
	refresh                   string
	ln                        net.Listener
	done                      chan struct{}
	ended                     time.Time
}

var gdriveFlows = struct {
	sync.Mutex
	m map[string]*gdriveFlow
}{m: map[string]*gdriveFlow{}}

// gdriveFlowWait is how long a sign-in waits for the browser, and
// gdriveFlowKeep how long one ended is kept for Configure to take.
var (
	gdriveFlowWait = 10 * time.Minute
	gdriveFlowKeep = 30 * time.Minute
)

func randomURLSafe(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// StartGDriveSignIn starts a sign-in to Google Drive: Google's page for
// the browser to open, at URL, and the id the sign-in is asked about by.
// Google sends the browser back to a port on this computer's loopback,
// which takes the code and trades it for tokens with PKCE.
func StartGDriveSignIn() (GDriveSignIn, error) {
	if !GDriveAvailable() {
		return GDriveSignIn{}, errNoGDrive
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return GDriveSignIn{}, fmt.Errorf("no port on this computer for Google to send the browser back to: %w", err)
	}
	f := &gdriveFlow{verifier: randomURLSafe(48), state: randomURLSafe(24), ln: ln, done: make(chan struct{})}
	f.st.ID = randomURLSafe(18)
	f.redirect = fmt.Sprintf("http://127.0.0.1:%d/", ln.Addr().(*net.TCPAddr).Port)
	challenge := sha256.Sum256([]byte(f.verifier))
	q := url.Values{"client_id": {gdriveClientID}, "redirect_uri": {f.redirect}, "response_type": {"code"},
		"scope": {gdriveScope}, "access_type": {"offline"}, "prompt": {"consent"}, "state": {f.state},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(challenge[:])}, "code_challenge_method": {"S256"}}
	f.st.URL = gdriveAuthURL + "?" + q.Encode()
	gdriveFlows.Lock()
	for id, o := range gdriveFlows.m { // ended long ago and never taken
		if !o.ended.IsZero() && time.Since(o.ended) > gdriveFlowKeep {
			delete(gdriveFlows.m, id)
		}
	}
	gdriveFlows.m[f.st.ID] = f
	gdriveFlows.Unlock()
	srv := &http.Server{Handler: http.HandlerFunc(f.callback), ReadHeaderTimeout: 10 * time.Second}
	go srv.Serve(ln)
	go func() {
		select {
		case <-f.done:
		case <-time.After(gdriveFlowWait):
			f.end("", "", errors.New("Google's sign-in page wasn't finished in time: sign in again"))
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		srv.Shutdown(ctx) // after the page's answer went out
	}()
	return f.st, nil
}

// end ends f: with the account and its refresh token, or err.
func (f *gdriveFlow) end(email, refresh string, err error) {
	gdriveFlows.Lock()
	defer gdriveFlows.Unlock()
	if f.st.Done {
		return
	}
	f.st.Done, f.st.Email, f.refresh, f.ended = true, email, refresh, time.Now()
	f.st.URL = ""
	if err != nil {
		f.st.Error = err.Error()
	}
	close(f.done)
}

const gdrivePage = `<!doctype html><meta charset="utf-8"><title>magpie</title>
<body style="font:15px -apple-system,system-ui,sans-serif;margin:4em auto;max-width:28em;text-align:center;color:#222">
<p>%s</p></body>`

// callback is where Google sends the browser back to.
func (f *gdriveFlow) callback(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	q := r.URL.Query()
	if q.Get("state") != f.state {
		http.Error(w, "this isn't the sign-in magpie started", http.StatusBadRequest)
		return
	}
	say := func(msg string) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, gdrivePage, html.EscapeString(msg))
	}
	if e := q.Get("error"); e != "" {
		err := fmt.Errorf("Google's sign-in said %s", e)
		if e == "access_denied" {
			err = errors.New("the Google sign-in was cancelled")
		}
		f.end("", "", err)
		say(err.Error() + ".")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
	defer cancel()
	email, refresh, err := gdriveExchange(ctx, q.Get("code"), f.verifier, f.redirect, q.Get("scope"))
	f.end(email, refresh, err)
	if err != nil {
		say(err.Error())
		return
	}
	say("Signed in to Google Drive as " + email + ". You can close this tab and go back to magpie.")
}

// gdriveExchange trades the sign-in's code for tokens, and finds whose
// Drive it is. Google lets the user untick Drive on its page; a sign-in
// without it is refused here, said why.
func gdriveExchange(ctx context.Context, code, verifier, redirect, granted string) (email, refresh string, err error) {
	if code == "" {
		return "", "", errors.New("Google sent the browser back without a sign-in")
	}
	var tok struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		Scope        string `json:"scope"`
	}
	form := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {redirect},
		"client_id": {gdriveClientID}, "client_secret": {gdriveClientSecret}, "code_verifier": {verifier}}
	if err := gdrivePostToken(ctx, syncClient, form, &tok); err != nil {
		return "", "", err
	}
	if tok.AccessToken == "" || tok.RefreshToken == "" {
		return "", "", errors.New("Google sent back no token for Google Drive: sign in again")
	}
	scopes := tok.Scope
	if scopes == "" {
		scopes = granted
	}
	if scopes != "" && !slices.Contains(strings.Fields(scopes), gdriveScope) {
		return "", "", errors.New("Google Drive wasn't allowed on Google's page: sign in again and tick the box that lets magpie see, edit, create and delete the Google Drive files it uses")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, gdriveAPI+"/drive/v3/about?fields=user(emailAddress)", nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Authorization", "Bearer "+tok.AccessToken)
	res, err := syncClient.Do(req)
	if err != nil {
		return "", "", err
	}
	defer res.Body.Close()
	var about struct {
		User struct {
			Email string `json:"emailAddress"`
		} `json:"user"`
	}
	if res.StatusCode != http.StatusOK {
		e := readGDError(res)
		return "", "", fmt.Errorf("Google Drive didn't say whose it is (%s): sign in again", e)
	}
	if json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&about) != nil || !strings.Contains(about.User.Email, "@") {
		return "", "", errors.New("Google Drive didn't say whose it is: sign in again")
	}
	gdriveTokens.Lock()
	gdriveTokens.m[sum([]byte(tok.RefreshToken))] = gdriveAccess{token: tok.AccessToken, expiry: time.Now().Add(50 * time.Minute)}
	gdriveTokens.Unlock()
	return strings.ToLower(about.User.Email), tok.RefreshToken, nil
}

// GDriveSignInStatus is how sign-in id is going; false for none.
func GDriveSignInStatus(id string) (GDriveSignIn, bool) {
	gdriveFlows.Lock()
	defer gdriveFlows.Unlock()
	f, ok := gdriveFlows.m[id]
	if !ok {
		return GDriveSignIn{}, false
	}
	return f.st, true
}

// WaitGDriveSignIn waits for sign-in id to end, or ctx.
func WaitGDriveSignIn(ctx context.Context, id string) (GDriveSignIn, error) {
	gdriveFlows.Lock()
	f, ok := gdriveFlows.m[id]
	gdriveFlows.Unlock()
	if !ok {
		return GDriveSignIn{}, errors.New("no such Google sign-in")
	}
	select {
	case <-f.done:
	case <-ctx.Done():
		return GDriveSignIn{}, ctx.Err()
	}
	st, _ := GDriveSignInStatus(id)
	return st, nil
}

// CancelGDriveSignIn ends sign-in id, whatever it came to, and forgets it.
func CancelGDriveSignIn(id string) {
	gdriveFlows.Lock()
	f, ok := gdriveFlows.m[id]
	delete(gdriveFlows.m, id)
	gdriveFlows.Unlock()
	if ok {
		f.end("", "", errors.New("the Google sign-in was cancelled"))
	}
}

// signedIn is sign-in id's account and refresh token, taken (forgotten)
// when take; an error when it didn't end with one.
func signedIn(id string, take bool) (email, refresh string, err error) {
	gdriveFlows.Lock()
	defer gdriveFlows.Unlock()
	f, ok := gdriveFlows.m[id]
	switch {
	case !ok:
		return "", "", errors.New("the Google sign-in has ended: sign in with Google again")
	case !f.st.Done:
		return "", "", errors.New("the Google sign-in isn't finished: finish it in the browser first")
	case f.st.Error != "":
		return "", "", errors.New(f.st.Error)
	}
	if take {
		delete(gdriveFlows.m, id)
	}
	return f.st.Email, f.refresh, nil
}

// fromGoogleSignIn is c with the Google sign-in the form names
// (GoogleSignIn) read into its address's account and its password; the
// sign-in is taken when take, so its token is held by sync.json alone.
func (c Config) fromGoogleSignIn(take bool) (Config, error) {
	id := strings.TrimSpace(c.GoogleSignIn)
	c.GoogleSignIn = ""
	if id == "" {
		return c, nil
	}
	email, refresh, err := signedIn(id, take)
	if err != nil {
		return c, err
	}
	c.URL, c.User, c.Password = GDriveAddress(email, c.GDriveFolder()), "", refresh
	return c, nil
}
