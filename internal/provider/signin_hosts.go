package provider

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/yetone/magpie/internal/netproxy"
	"github.com/yetone/magpie/internal/settings"
)

// Claude Code's own hosts for a sign-in (its TOKEN_URL and BASE_API_URL,
// the same in 2.1.316 and 2.1.337): after the browser is done it trades
// the code at platform.claude.com, then reads the account at
// api.anthropic.com, through the proxy it was given.
const (
	claudeTokenHost = "platform.claude.com"
	claudeAPIHost   = "api.anthropic.com"
)

// SignInHosts are the hosts a sign-in to agent reaches through its proxy
// once the browser is done: the token exchange, then the account's first
// requests. A sign-in's Test asks them through the proxy as well as the
// trace page, since a proxy that carries other sites can still refuse
// these (YaCo on Discord: the Test passed, and Claude Code's exchange
// ended "Proxy connection ended before receiving CONNECT response"). site
// is the sign-in's (a Copilot account's GHE.com host); nil for a sign-in
// magpie doesn't know the hosts of, a plugin's.
func SignInHosts(agent, site string) []string {
	switch agent {
	case "claude":
		return []string{claudeTokenHost, claudeAPIHost}
	case "codex":
		return []string{HostOf(codexTokenURL), HostOf(CodexBase)}
	case "copilot":
		if h, err := CopilotHost(site); err == nil && h != "" {
			return []string{h}
		}
		return []string{HostOf(gitHubTokenURL)}
	case "gemini", "antigravity":
		return []string{HostOf(googleTokenURL)}
	}
	return nil
}

// proxyBroke is the line Claude Code ends `auth login` with when its
// proxy failed the token exchange, as 2.1.337 says it: the proxy closed
// the connection with no answer to the CONNECT (https-proxy-agent's
// words), reset it (a SOCKS-only port, which reads "CONNECT" as a bad
// version), or answered it with anything but 200 (Claude Code's words).
func proxyBroke(line string) (hungUp, refused bool) {
	switch {
	case strings.Contains(line, "Proxy connection ended before receiving CONNECT response"),
		strings.Contains(line, "ECONNRESET"),
		strings.Contains(line, "Socket is closed"),
		strings.Contains(line, "socket connection was closed"):
		return true, false
	case strings.Contains(line, "proxy refused the connection"):
		return false, true
	}
	return false, false
}

// The hints a failed Claude sign-in's line gets after " — ", for the
// card to say what to do (i18n.js HINTS translates them).
const (
	hintProxyHungUp  = "the proxy {proxy} hung up when asked for {host}: it may block that site, need a login, or not be an HTTP proxy. Test it, or sign in through another proxy"
	hintProxyRefused = "the proxy {proxy} refused to connect to {host}: it may block that site or need a login. Test it, or sign in through another proxy"
)

// claudeProxySaid is Claude Code's last line of a failed sign-in, with
// what the user can do after it when the line is its proxy failing the
// token exchange: which proxy, the host it was asked for, and the likely
// reasons, so the card says more than https-proxy-agent's words. choice
// is the sign-in's proxy (ProxyOfLogin's, or one picked for it). A line
// about anything else, or a sign-in with no proxy in force, is as said.
func claudeProxySaid(line, choice string) string {
	hungUp, refused := proxyBroke(line)
	if !hungUp && !refused {
		return line
	}
	name := ProxyNamed(choice)
	if name == "" {
		return line
	}
	hint := hintProxyRefused
	if hungUp {
		hint = hintProxyHungUp
	}
	return line + " — " + strings.NewReplacer("{proxy}", name, "{host}", claudeTokenHost).Replace(hint)
}

// ProxyNamed is the proxy a choice goes through as the user knows it: a
// saved proxy's name, else its address without its login; the global
// proxy for "", else the environment's or the system's; "" for none.
func ProxyNamed(choice string) string {
	c := strings.TrimSpace(choice)
	if c == "" {
		c = strings.TrimSpace(settings.Shared().Proxy)
	}
	switch {
	case c == "direct":
		return ""
	case settings.IsProxyRef(c):
		return settings.ProxyLabel(settings.ProxyID(c))
	case c != "":
		return netproxy.Redact(c)
	}
	p, _ := netproxy.Describe() // without its login
	return p
}

// reachSaid is a sign-in's request that got no answer at all, said as
// what it is: magpie couldn't reach the host it went to, and through
// which proxy, rather than Go's `Post "https://…": proxyconnect tcp: …`.
// An answer (a refusal) or anything else is as it was.
func reachSaid(err error, choice string) error {
	var ue *url.Error
	if !errors.As(err, &ue) || errors.Is(err, context.Canceled) {
		return err
	}
	host := HostOf(ue.URL)
	if host == "" {
		return err
	}
	via := ""
	if name := ProxyNamed(choice); name != "" {
		via = " through the proxy " + name
	}
	return fmt.Errorf("magpie couldn't reach %s%s: %w", host, via, ue.Err)
}
