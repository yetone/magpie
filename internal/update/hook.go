package update

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/netproxy"
	"github.com/yetone/magpie/internal/ownenv"
	"github.com/yetone/magpie/internal/settings"
)

// Hook is the update webhook a magpie in a container calls in place of
// replacing itself (Settings' UpdateHook; Sunwuyuan on Discord): Watchtower's
// /v1/update, a Portainer or Dokploy redeploy webhook, or the user's own
// script, which pulls the new image and recreates the container. URL and
// Token are secrets: only Host is ever said or logged.
type Hook struct {
	URL, Token string
	// Env: the hook is MAGPIE_UPDATE_HOOK's, Settings naming none
	Env bool
}

// UpdateHook is the hook set: Settings' UpdateHook and its token, else
// MAGPIE_UPDATE_HOOK and MAGPIE_UPDATE_HOOK_TOKEN, as a compose file sets
// them.
func UpdateHook() Hook { return HookOf(settings.Shared()) }

// HookOf is UpdateHook with s as the settings.
func HookOf(s settings.Settings) Hook {
	if u := strings.TrimSpace(s.UpdateHook); u != "" {
		return Hook{URL: u, Token: strings.TrimSpace(s.UpdateHookToken)}
	}
	if u := strings.TrimSpace(ownenv.Get(ownenv.UpdateHook)); u != "" {
		return Hook{URL: u, Token: strings.TrimSpace(ownenv.Get(ownenv.UpdateHookToken)), Env: true}
	}
	return Hook{}
}

// On is whether a hook is set.
func (h Hook) On() bool { return h.URL != "" }

// Host is what may be said of the hook: its host and port, never its
// login, path or query, which may hold its key.
func (h Hook) Host() string {
	u, err := url.Parse(h.URL)
	if err != nil {
		return ""
	}
	return u.Host
}

// hookWait is how long the hook is waited for. Watchtower's /v1/update
// answers once it has pulled the image and recreated the containers, this
// one among them, so its answer may never come: the container is gone
// first.
var hookWait = 3 * time.Minute

// hookClient follows the app's proxy, which goes around an address on the
// user's own network (a Watchtower beside this container), and follows no
// redirect: the token goes to the address the user gave, nowhere else.
var hookClient = &http.Client{
	Transport: func() http.RoundTripper {
		t := http.DefaultTransport.(*http.Transport).Clone()
		t.Proxy = netproxy.Func
		return netproxy.Dispatch(t)
	}(),
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// HookError is a hook that failed: Code its HTTP status when it answered,
// Timeout when it didn't in hookWait, else Detail is why it couldn't be
// reached. None names the hook's path, query or token.
type HookError struct {
	Host    string
	Code    int
	Timeout bool
	Detail  string
}

func (e *HookError) Error() string {
	switch {
	case e.Code != 0:
		return fmt.Sprintf("the update webhook at %s answered %d %s", e.Host, e.Code, http.StatusText(e.Code))
	case e.Timeout:
		return fmt.Sprintf("the update webhook at %s didn't answer in %s; the update may still be under way there", e.Host, hookWait)
	}
	return fmt.Sprintf("couldn't reach the update webhook at %s: %s", e.Host, e.Detail)
}

// CallHook POSTs h the version to update to: {"version", "current",
// "image"} as JSON, with h's token as a Bearer token when it has one. Only a
// 2xx answer is a success; a redirect isn't followed.
func CallHook(ctx context.Context, h Hook, version, current string) error {
	if err := settings.CheckUpdateHook(h.URL, h.Token); err != nil {
		return err
	}
	host := h.Host()
	body, _ := json.Marshal(map[string]string{
		"version": strings.TrimPrefix(version, "v"),
		"current": strings.TrimPrefix(current, "v"),
		"image":   Image(version),
	})
	ctx, cancel := context.WithTimeout(ctx, hookWait)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.URL, bytes.NewReader(body))
	if err != nil {
		return &HookError{Host: host, Detail: "the address can't be asked"}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "magpie/"+strings.TrimPrefix(current, "v"))
	if h.Token != "" {
		req.Header.Set("Authorization", "Bearer "+h.Token)
	}
	resp, err := hookClient.Do(req)
	if err != nil {
		var ne net.Error
		if errors.Is(err, context.DeadlineExceeded) || errors.As(err, &ne) && ne.Timeout() {
			return &HookError{Host: host, Timeout: true}
		}
		// a *url.Error names the whole address: only what is under it
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return &HookError{Host: host, Detail: hookScrub(err.Error(), h)}
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode/100 != 2 {
		return &HookError{Host: host, Code: resp.StatusCode}
	}
	return nil
}

// hookScrub takes the hook's address and token out of s, should a
// transport's error ever carry them.
func hookScrub(s string, h Hook) string {
	for _, v := range []string{h.URL, h.Token} {
		if v != "" {
			s = strings.ReplaceAll(s, v, "…")
		}
	}
	if u, err := url.Parse(h.URL); err == nil && u.RawQuery != "" {
		s = strings.ReplaceAll(s, u.RawQuery, "…")
	}
	return s
}

// HookState is the last call of the hook, which every page shows: State is
// "sending", "sent" or "error" (Err), for Version, at At.
type HookState struct {
	Version string
	State   string
	Err     *HookError
	At      time.Time
}

var hookNow struct {
	sync.Mutex
	HookState
}

// HookNow is the last call of the hook this process made.
func HookNow() HookState {
	hookNow.Lock()
	defer hookNow.Unlock()
	return hookNow.HookState
}

// hookAgain is how long a failed call waits before one nobody clicked
// (FireHook's again false) tries it again.
const hookAgain = 30 * time.Minute

// FireHook calls h for version in the background, and reports whether it
// started. One call runs at a time. again is a click's: anything but a call
// under way calls it again; without, a version already sent isn't sent
// again, and one that failed is tried again hookAgain after.
func FireHook(h Hook, version, current string, again bool) bool {
	if !h.On() {
		return false
	}
	hookNow.Lock()
	cur := hookNow.HookState
	switch {
	case cur.State == "sending":
		hookNow.Unlock()
		return false
	case !again && cur.Version == version && (cur.State == "sent" || time.Since(cur.At) < hookAgain):
		hookNow.Unlock()
		return false
	}
	hookNow.HookState = HookState{Version: version, State: "sending", At: time.Now()}
	hookNow.Unlock()
	go func() {
		log.Printf("update: asking the update webhook at %s for %s", h.Host(), version)
		err := CallHook(context.Background(), h, version, current)
		st := HookState{Version: version, State: "sent", At: time.Now()}
		if err != nil {
			st.State = "error"
			if !errors.As(err, &st.Err) {
				st.Err = &HookError{Host: h.Host(), Detail: err.Error()}
			}
			log.Printf("update: %v", st.Err)
		} else {
			log.Printf("update: the update webhook at %s took %s", h.Host(), version)
		}
		hookNow.Lock()
		hookNow.HookState = st
		hookNow.Unlock()
	}()
	return true
}
