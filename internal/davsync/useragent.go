package davsync

import (
	"errors"
	"net/http"
	"strings"
	"unicode"
)

// Some servers take a key only from the app it was made for, and tell the
// app by the request's User-Agent: 中科院数据胶囊 (cstcloud.cn) makes an
// access key, or a WebDAV password, for Rclone, Zotero and the like, and
// answers every other client 401 AccessDenied, the key right as it is
// (zxg1350480 on X, #11241). Config.UserAgent is what such a server is
// told.

// userAgent is c.UserAgent as it goes out, or why it can't: a line break
// or another control character has no place in a header.
func (c Config) userAgent() (string, error) {
	ua := strings.Trim(c.UserAgent, " ")
	if strings.ContainsFunc(ua, unicode.IsControl) {
		return "", errors.New("the User-Agent can't have a line break or a control character in it")
	}
	return ua, nil
}

// asApp sends every request with ua as its User-Agent. It sits under what
// builds and signs the request, so each one that reaches the server has it
// — a listing, a retry, one signed again for Digest, one after a redirect —
// and S3's signature is made without it, as without the conditions
// (unsigned): a proxy on the way may write a User-Agent of its own.
type asApp struct {
	ua   string
	next http.RoundTripper
}

func (t asApp) RoundTrip(req *http.Request) (*http.Response, error) {
	r := req.Clone(req.Context())
	r.Header.Set("User-Agent", t.ua)
	return t.next.RoundTrip(r)
}

// syncTransport is syncClient's transport for a server told ua: the same
// one, and so the same requests as ever, when there is none.
func syncTransport(ua string) http.RoundTripper {
	if ua == "" {
		return syncClient.Transport
	}
	return asApp{ua, syncClient.Transport}
}

// What a refusal from a server that takes a key only from its own app
// means, where no User-Agent is set.
var (
	errKeyApp      = errors.New("this server takes an access key only from the app it was made for: put that app's name (for Rclone, rclone/v1.71.0) in User-Agent, under Advanced in the sync settings")
	errPasswordApp = errors.New("this server takes a password only from the app it was made for: put that app's name (for Zotero, Zotero/8.0) in User-Agent, under Advanced in the sync settings")
)

// AppRefused is the kind of server, "s3" or "webdav", whose refusal of the
// app said is about, said being a sync's error as Status or the sync gives
// it; "" for every other error. The command adds its own way to set the
// app's name.
func AppRefused(said string) string {
	switch {
	case strings.Contains(said, errKeyApp.Error()):
		return "s3"
	case strings.Contains(said, errPasswordApp.Error()):
		return "webdav"
	}
	return ""
}

// appBound is whether host is one of cstcloud.cn's, whose keys are each
// made for one app, reached with no User-Agent set: its 401 or 403 is
// about the app, not the key. Every other server's is as it says.
func appBound(host, ua string, status int) bool {
	host = strings.ToLower(host)
	return ua == "" && (status == http.StatusUnauthorized || status == http.StatusForbidden) &&
		(host == "cstcloud.cn" || strings.HasSuffix(host, ".cstcloud.cn"))
}
