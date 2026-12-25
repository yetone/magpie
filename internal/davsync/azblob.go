package davsync

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// azure keeps the backup in an Azure Blob Storage container (canlee886 on
// X), at <prefix>/magpie/magpie.magpie-backup, as an S3 bucket does: the
// blob read with its ETag, written back with If-Match, the first one with
// If-None-Match: *. Every request goes to the Blob service's REST API
// itself (Get Blob, Put Blob, List Blobs, Delete Blob); no Azure SDK.
//
// The address is azure://<account>/<container>[/<prefix>]. Endpoint is the
// account's Blob service when it isn't https://<account>.blob.core.windows.net:
// another cloud's (https://<account>.blob.core.chinacloudapi.cn) or the
// emulator's (http://127.0.0.1:10000/devstoreaccount1). Password is a SAS
// token, sent as the query of every request, or the account's key, which
// signs each one (Shared Key) and is never sent.
type azure struct {
	base      *url.URL // the container's address, without a query
	account   string
	container string
	key       string // the backup's blob name
	sas       string // the SAS token's query; none with an account key
	sharedKey []byte // the account key, decoded; none with a SAS token
	client    *http.Client
	now       func() time.Time
	sub       sub
}

// azureVersion is the Blob service's API version every request asks for:
// one Azure and the emulator (Azurite) both take.
const azureVersion = "2021-08-06"

// Azure is whether c keeps the file in an Azure Blob Storage container.
func (c Config) Azure() bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(c.URL)), "azure://")
}

// azureEndpoint is the account's Blob service: the endpoint as typed, with
// https:// when it has no scheme; none is Azure's own for the account.
func azureEndpoint(endpoint, account string) string {
	e := strings.TrimRight(strings.TrimSpace(endpoint), "/")
	if e == "" {
		return "https://" + account + ".blob.core.windows.net"
	}
	if !strings.Contains(e, "://") {
		e = "https://" + e
	}
	return e
}

// azureAccount and azureContainer are Azure's own rules for the names
// (3 to 24 lowercase letters and digits; 3 to 63 lowercase letters,
// digits and single hyphens), said before anything is sent.
func azureAccount(s string) bool {
	if len(s) < 3 || len(s) > 24 {
		return false
	}
	for _, r := range s {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') {
			return false
		}
	}
	return true
}

func azureContainer(s string) bool {
	if len(s) < 3 || len(s) > 63 || s[0] == '-' || s[len(s)-1] == '-' || strings.Contains(s, "--") {
		return false
	}
	for _, r := range s {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' {
			return false
		}
	}
	return true
}

// azureToken is a SAS token as pasted, a whole SAS URL too: its query,
// without the "?". An account key has no "?" in it and stays as it is.
func azureToken(p string) string {
	p = strings.TrimSpace(p)
	if i := strings.IndexByte(p, '?'); i >= 0 {
		p = p[i+1:]
	}
	return p
}

// azureSecret tells a SAS token (a query with sig= in it) from an account
// key (base64): both are kept as the password.
func azureSecret(p string) (sas string, key []byte, err error) {
	p = azureToken(p)
	if p == "" {
		return "", nil, nil
	}
	if q, err := url.ParseQuery(p); err == nil && q.Get("sig") != "" {
		return p, nil, nil
	}
	if k, err := base64.StdEncoding.DecodeString(p); err == nil && len(k) >= 16 {
		return "", k, nil
	}
	return "", nil, errors.New("that is neither a SAS token (sv=…&sig=…, or the whole SAS URL) nor the storage account's key: copy one from the Azure portal")
}

// ParseAzureContainer reads a container's address as the Azure portal
// gives it, https://<account>.blob.core.windows.net/<container>, a prefix
// after it or not, a SAS token after ? or not: the address sync keeps
// (azure://<account>/<container>[/<prefix>]), the endpoint when it isn't
// Azure's own for the account, and the SAS token, when there is one. The
// emulator's address names the account first in its path
// (http://127.0.0.1:10000/devstoreaccount1/<container>).
func ParseAzureContainer(raw string) (address, endpoint, sas string, err error) {
	raw = strings.TrimSpace(raw)
	u, perr := url.Parse(raw)
	bad := fmt.Errorf("%q isn't a container's address in Azure Blob Storage: https://<account>.blob.core.windows.net/<container>, as the container's Shared access tokens in the Azure portal give it", raw)
	if perr != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return "", "", "", bad
	}
	host := strings.ToLower(u.Hostname())
	rest := strings.Trim(u.Path, "/")
	var account string
	switch {
	case net.ParseIP(host) != nil || !strings.Contains(host, "."):
		// the emulator's: the account is the path's first name
		account, rest, _ = strings.Cut(rest, "/")
		endpoint = u.Scheme + "://" + u.Host + "/" + account
	case strings.Contains(host, ".blob."):
		account, _, _ = strings.Cut(host, ".")
		if u.Scheme != "https" || host != account+".blob.core.windows.net" {
			endpoint = u.Scheme + "://" + u.Host
		}
	default:
		return "", "", "", bad
	}
	if !azureAccount(account) {
		return "", "", "", bad
	}
	container, prefix, _ := strings.Cut(rest, "/")
	if container == "" {
		return "", "", "", fmt.Errorf("add the container's name to the address: %s/<container>", strings.TrimRight(azureEndpoint(endpoint, account), "/"))
	}
	if !azureContainer(container) {
		return "", "", "", fmt.Errorf("%q isn't a container's name: 3 to 63 lowercase letters, digits and hyphens", container)
	}
	address = "azure://" + account + "/" + container
	if prefix = strings.Trim(prefix, "/"); prefix != "" {
		address += "/" + prefix
	}
	if q, err := url.ParseQuery(u.RawQuery); err == nil && q.Get("sig") != "" {
		sas = u.RawQuery
	}
	return address, endpoint, sas, nil
}

// azureParts are an azure:// address's account, container and prefix.
func azureParts(address string) (account, container, prefix string) {
	rest := strings.TrimSpace(address)
	if len(rest) >= 8 && strings.EqualFold(rest[:8], "azure://") {
		rest = rest[8:]
	}
	account, rest, _ = strings.Cut(rest, "/")
	container, prefix, _ = strings.Cut(rest, "/")
	return account, container, strings.Trim(prefix, "/")
}

// AzureContainerURL is c's container as the Azure portal names it, with its
// prefix and without the SAS token: what the Settings form shows.
func (c Config) AzureContainerURL() string {
	account, container, prefix := azureParts(c.URL)
	u := azureEndpoint(c.Endpoint, account) + "/" + container
	if prefix != "" {
		u += "/" + prefix
	}
	return u
}

// fromContainer is c with the container's address the form sent
// (Container) read into its address, its endpoint and, with a SAS token
// in it, its password: an account key typed beside it is kept instead.
func (c Config) fromContainer() (Config, error) {
	raw := strings.TrimSpace(c.Container)
	c.Container = ""
	if raw == "" {
		return c, nil
	}
	address, endpoint, sas, err := ParseAzureContainer(raw)
	if err != nil {
		return c, err
	}
	c.URL, c.Endpoint = address, endpoint
	if strings.TrimSpace(c.Password) == "" {
		c.Password = sas
	}
	return c, nil
}

func newAzure(c Config) (*azure, error) {
	account, container, prefix := azureParts(c.URL)
	if !azureAccount(account) || !azureContainer(container) {
		return nil, fmt.Errorf("%q is not an Azure Blob address (azure://account/container or azure://account/container/prefix)", c.URL)
	}
	e, err := url.Parse(azureEndpoint(c.Endpoint, account))
	if err != nil || (e.Scheme != "https" && e.Scheme != "http") || e.Host == "" || e.RawQuery != "" {
		return nil, fmt.Errorf("%q is not an Azure Blob endpoint (https://<account>.blob.core.windows.net)", c.Endpoint)
	}
	sas, key, err := azureSecret(c.Password)
	if err != nil {
		return nil, err
	}
	e.Path = strings.TrimRight(e.Path, "/") + "/" + container
	e.RawPath = ""
	name := folder + "/" + file
	if prefix != "" {
		name = prefix + "/" + name
	}
	return &azure{base: e, account: account, container: container, key: name, sas: sas, sharedKey: key, client: syncClient, now: time.Now}, nil
}

// where names the blob in messages: container/name at the endpoint's host.
func (a *azure) where() string { return a.container + "/" + a.key + " at " + a.base.Host }

// urlOf is a blob's address; with no name, the container's.
func (a *azure) urlOf(name string) *url.URL {
	u := *a.base
	if name != "" {
		u.Path += "/" + name
	}
	u.RawPath = ""
	return &u
}

// send makes a request to u, with the SAS token in its query or signed
// with the account key.
func (a *azure) send(ctx context.Context, method string, u *url.URL, body []byte, h map[string]string) (*http.Response, error) {
	if a.sas != "" {
		v := *u
		if v.RawQuery != "" {
			v.RawQuery += "&" + a.sas
		} else {
			v.RawQuery = a.sas
		}
		u = &v
	}
	var r io.Reader
	if body != nil {
		r = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), r)
	if err != nil {
		return nil, err
	}
	for k, v := range h {
		req.Header.Set(k, v)
	}
	req.Header.Set("x-ms-version", azureVersion)
	req.Header.Set("x-ms-date", a.now().UTC().Format(http.TimeFormat))
	if a.sharedKey != nil {
		req.Header.Set("Authorization", "SharedKey "+a.account+":"+sharedKeySignature(sharedKeyString(req, a.account, int64(len(body))), a.sharedKey))
	}
	return a.client.Do(req)
}

// sharedKeyString is what Shared Key signs for a Blob service request
// (version 2015-02-21 and later): the verb, the standard headers' values
// in their order, a Content-Length of 0 as none, then the x-ms- headers
// and the resource, canonicalized as
// https://learn.microsoft.com/rest/api/storageservices/authorize-with-shared-key
// says.
func sharedKeyString(req *http.Request, account string, length int64) string {
	h := req.Header
	n := ""
	if length > 0 {
		n = strconv.FormatInt(length, 10)
	}
	var b strings.Builder
	for _, v := range []string{req.Method, h.Get("Content-Encoding"), h.Get("Content-Language"), n, h.Get("Content-MD5"), h.Get("Content-Type"),
		"", // Date: x-ms-date is sent and signed instead
		h.Get("If-Modified-Since"), h.Get("If-Match"), h.Get("If-None-Match"), h.Get("If-Unmodified-Since"), h.Get("Range")} {
		b.WriteString(v)
		b.WriteByte('\n')
	}
	var names []string
	for k := range h {
		if l := strings.ToLower(k); strings.HasPrefix(l, "x-ms-") {
			names = append(names, l)
		}
	}
	slices.Sort(names)
	for _, k := range names {
		b.WriteString(k + ":" + strings.Join(strings.Fields(strings.Join(h.Values(k), ",")), " ") + "\n")
	}
	// the account, then the path as it is in the address (the emulator's
	// names the account again)
	b.WriteString("/" + account + req.URL.EscapedPath())
	q := req.URL.Query()
	params := map[string][]string{}
	for k, vs := range q {
		params[strings.ToLower(k)] = append(params[strings.ToLower(k)], vs...)
	}
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		vs := params[k]
		slices.Sort(vs)
		b.WriteString("\n" + k + ":" + strings.Join(vs, ","))
	}
	return b.String()
}

// sharedKeySignature is the signature of s with the account's key:
// Base64(HMAC-SHA256(key, s)).
func sharedKeySignature(s string, key []byte) string {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(s))
	return base64.StdEncoding.EncodeToString(m.Sum(nil))
}

// azError is what the Blob service says went wrong: its XML body's code,
// message and, for a refused signature or token, why.
type azError struct {
	Status  int           `xml:"-"`
	Code    string        `xml:"Code"`
	Message string        `xml:"Message"`
	Detail  string        `xml:"AuthenticationErrorDetail"`
	After   time.Duration `xml:"-"`
}

func readAzError(res *http.Response) azError {
	var e azError
	xml.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&e)
	e.Status = res.StatusCode
	if e.Code == "" { // a HEAD's, or a body that didn't parse
		e.Code = res.Header.Get("x-ms-error-code")
	}
	e.After = retryAfter(res.Header.Get("Retry-After"))
	e.Message, _, _ = strings.Cut(strings.TrimSpace(e.Message), "\n") // its RequestId and Time after
	return e
}

func (e azError) String() string {
	s := fmt.Sprintf("HTTP %d", e.Status)
	if e.Code != "" {
		s += " " + e.Code
	}
	return s
}

// explain says what an answer to reading, writing, listing or removing
// meant.
func (a *azure) explain(op string, e azError) error {
	verb := map[string]string{"read": "reading", "write": "writing", "list": "listing", "remove": "removing"}[op]
	d := strings.ToLower(e.Detail + " " + e.Message)
	switch {
	case e.Status == http.StatusTooManyRequests || e.Status == http.StatusServiceUnavailable || e.Code == "ServerBusy":
		return &rateLimited{kind: "Azure Blob", status: e.Status, after: e.After}
	case e.Code == "AuthenticationFailed" && (strings.Contains(d, "expir") || strings.Contains(d, "time frame")):
		return fmt.Errorf("Azure says the SAS token has expired, or isn't valid yet (%s): make a new one for the container", e)
	case e.Code == "AuthenticationFailed" && (strings.Contains(d, "date header") || strings.Contains(d, "x-ms-date")):
		return fmt.Errorf("Azure says this computer's clock is off (%s): set it right and sync again", e)
	case e.Code == "AuthenticationFailed" || e.Code == "InvalidAuthenticationInfo" || e.Code == "NoAuthenticationInformation":
		return fmt.Errorf("Azure refused the SAS token or account key for %s (%s): copy it again from the Azure portal", a.account, e)
	case e.Code == "AuthorizationPermissionMismatch" || e.Code == "AuthorizationResourceTypeMismatch" || e.Code == "AuthorizationServiceMismatch":
		return fmt.Errorf("the SAS token doesn't let magpie %s %s (%s): make one for the container with Read, Add, Create, Write, Delete and List", op, a.where(), e)
	case e.Code == "AuthorizationFailure" || e.Code == "AuthorizationSourceIPMismatch" || e.Code == "AuthorizationProtocolMismatch":
		return fmt.Errorf("Azure doesn't let this computer reach %s (%s): the storage account's networking, or the SAS token's allowed IP addresses or protocols, leave it out", a.where(), e)
	case e.Code == "ContainerNotFound":
		return fmt.Errorf("there is no container %s in the storage account %s (%s): make it there first", a.container, a.account, e)
	case e.Status == http.StatusForbidden:
		return fmt.Errorf("Azure doesn't let magpie %s %s (%s): the SAS token needs Read, Add, Create, Write, Delete and List on the container", op, a.where(), e)
	}
	if e.Message != "" {
		return fmt.Errorf("%s %s on Azure Blob Storage: %s: %s", verb, a.where(), e, e.Message)
	}
	return fmt.Errorf("%s %s on Azure Blob Storage: %s", verb, a.where(), e)
}

// get reads the backup; nil data and no error when there is none yet, and
// errNotModified when it is still have.
func (a *azure) get(ctx context.Context, have version) (data []byte, v version, err error) {
	cond := have.conditions()
	res, err := a.send(ctx, http.MethodGet, a.urlOf(a.key), nil, cond)
	if err != nil {
		return nil, version{}, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotModified && cond != nil {
		return nil, have, errNotModified
	}
	if res.StatusCode != http.StatusOK {
		e := readAzError(res)
		if e.Status == http.StatusNotFound && e.Code != "ContainerNotFound" {
			return nil, version{}, nil
		}
		return nil, version{}, a.explain("read", e)
	}
	data, err = io.ReadAll(io.LimitReader(res.Body, 64<<20))
	if err != nil {
		return nil, version{}, err
	}
	if data, err = unpacked("Azure Blob", data, res.Header.Get("Content-Encoding")); err != nil {
		return nil, version{}, fmt.Errorf("reading %s: %w", a.where(), err)
	}
	return data, versionOf(res.Header), nil
}

// put writes the backup over the version read (etag) — or, with none, only
// where there is none yet — and errChanged when another computer wrote in
// between. Azure takes both conditions on Put Blob: 412 ConditionNotMet
// for If-Match, 409 BlobAlreadyExists for If-None-Match: *.
func (a *azure) put(ctx context.Context, data []byte, etag string) (version, error) {
	h := map[string]string{"Content-Type": "application/octet-stream", "x-ms-blob-type": "BlockBlob"}
	if etag != "" {
		h["If-Match"] = etag
	} else {
		h["If-None-Match"] = "*"
	}
	if data == nil {
		data = []byte{}
	}
	res, err := a.send(ctx, http.MethodPut, a.urlOf(a.key), data, h)
	if err != nil {
		return version{}, err
	}
	defer res.Body.Close()
	if res.StatusCode >= 200 && res.StatusCode < 300 {
		return version{ETag: res.Header.Get("ETag")}, nil
	}
	e := readAzError(res)
	if e.Status == http.StatusPreconditionFailed || e.Code == "ConditionNotMet" || e.Code == "BlobAlreadyExists" {
		return version{}, errChanged
	}
	return version{}, a.explain("write", e)
}

// azBlob is a blob a listing names.
type azBlob struct {
	Name  string `xml:"Name"`
	Props struct {
		Etag string `xml:"Etag"`
		Size int64  `xml:"Content-Length"`
	} `xml:"Properties"`
}

// each calls f with every blob whose name begins with prefix, a page of
// up to 5000 at a time, at most pages of them (0: no end): an error, never
// a part of the list, when it can't be read whole.
func (a *azure) each(ctx context.Context, prefix string, pages int, f func(b azBlob)) error {
	marker := ""
	seen := map[string]bool{}
	for page := 0; pages == 0 || page < pages; page++ {
		q := url.Values{"restype": {"container"}, "comp": {"list"}, "prefix": {prefix}}
		if marker != "" {
			q.Set("marker", marker)
		}
		u := a.urlOf("")
		u.RawQuery = strings.ReplaceAll(q.Encode(), "+", "%20")
		res, err := a.send(ctx, http.MethodGet, u, nil, nil)
		if err != nil {
			return err
		}
		if res.StatusCode != http.StatusOK {
			e := readAzError(res)
			res.Body.Close()
			return a.explain("list", e)
		}
		var l struct {
			Blobs []azBlob `xml:"Blobs>Blob"`
			Next  string   `xml:"NextMarker"`
		}
		err = xml.NewDecoder(io.LimitReader(res.Body, 16<<20)).Decode(&l)
		res.Body.Close()
		if err != nil {
			return fmt.Errorf("listing %s on Azure Blob Storage: %w", a.where(), err)
		}
		for _, b := range l.Blobs {
			if strings.HasPrefix(b.Name, prefix) {
				f(b)
			}
		}
		if l.Next == "" {
			return nil
		}
		if seen[l.Next] {
			return fmt.Errorf("listing %s on Azure Blob Storage: incomplete listing (a repeated marker)", a.where())
		}
		seen[l.Next] = true
		marker = l.Next
	}
	return fmt.Errorf("listing %s on Azure Blob Storage: incomplete listing after %d pages", a.where(), pages)
}

// open is the blob at name as it is read, and its size (-1 when unsaid);
// ErrNoObject when there is none. The caller closes it.
func (a *azure) open(ctx context.Context, name string) (io.ReadCloser, int64, error) {
	res, err := a.send(ctx, http.MethodGet, a.urlOf(name), nil, nil)
	if err != nil {
		return nil, 0, err
	}
	if res.StatusCode != http.StatusOK {
		defer res.Body.Close()
		e := readAzError(res)
		if e.Status == http.StatusNotFound && e.Code != "ContainerNotFound" {
			return nil, 0, ErrNoObject
		}
		return nil, 0, a.explain("read", e)
	}
	return res.Body, res.ContentLength, nil
}

// Usage files, at <prefix>/magpie/usage/<name> (usage.go)

func (a *azure) usageKey(name string) string {
	return strings.TrimSuffix(a.key, file) + a.sub.dir() + "/" + name
}

func (a *azure) list(ctx context.Context) (map[string]string, error) {
	prefix := a.usageKey("")
	out := map[string]string{}
	// shareWith removes cached days absent from the listing, so a partial
	// one is an error, never the whole set
	err := a.each(ctx, prefix, 100, func(b azBlob) {
		if name := strings.TrimPrefix(b.Name, prefix); !strings.Contains(name, "/") {
			out[name] = b.Props.Etag
		}
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (a *azure) read(ctx context.Context, name string) ([]byte, error) {
	res, err := a.send(ctx, http.MethodGet, a.urlOf(a.usageKey(name)), nil, nil)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, a.explain("read", readAzError(res))
	}
	return io.ReadAll(io.LimitReader(res.Body, 64<<20))
}

func (a *azure) write(ctx context.Context, name string, data []byte) error {
	return a.putBlob(ctx, a.usageKey(name), data, "application/octet-stream")
}

// putBlob writes data at name, over what is there.
func (a *azure) putBlob(ctx context.Context, name string, data []byte, contentType string) error {
	if data == nil {
		data = []byte{}
	}
	res, err := a.send(ctx, http.MethodPut, a.urlOf(name), data, map[string]string{"Content-Type": contentType, "x-ms-blob-type": "BlockBlob"})
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode >= 200 && res.StatusCode < 300 {
		io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))
		return nil
	}
	return a.explain("write", readAzError(res))
}

func (a *azure) remove(ctx context.Context, name string) error {
	return a.deleteBlob(ctx, a.usageKey(name))
}

// deleteBlob removes name; nothing there is no error.
func (a *azure) deleteBlob(ctx context.Context, name string) error {
	res, err := a.send(ctx, http.MethodDelete, a.urlOf(name), nil, nil)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode >= 200 && res.StatusCode < 300 || res.StatusCode == http.StatusNotFound {
		io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))
		return nil
	}
	return a.explain("remove", readAzError(res))
}
