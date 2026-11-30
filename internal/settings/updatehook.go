package settings

import (
	"errors"
	"net/url"
	"strings"
)

// CheckUpdateHook says what is wrong with an update webhook's address and
// its token ("" for both is off), or nil: an http:// or https:// address,
// and a token of one line, as it goes in an Authorization header. Neither
// is named in the error: a redeploy webhook's path is its key.
func CheckUpdateHook(hook, token string) error {
	hook, token = strings.TrimSpace(hook), strings.TrimSpace(token)
	if hook == "" {
		if token != "" {
			return errors.New("an update webhook's token needs the webhook's address")
		}
		return nil
	}
	u, err := url.Parse(hook)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.Fragment != "" || strings.ContainsAny(hook, " \t\r\n") {
		return errors.New("an update webhook is an http:// or https:// address, like http://watchtower:8080/v1/update")
	}
	if strings.ContainsAny(token, "\r\n\x00") {
		return errors.New("an update webhook's token is one line")
	}
	return nil
}
