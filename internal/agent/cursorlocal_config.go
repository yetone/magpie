package agent

// From 3.35.4 Cursor Private Inference takes its endpoints from a
// private-inference.toml, not from cursorLocalVars. One the user wrote may
// still send it to magpie's gateway, with the key magpie sets named in its
// env_key (lcssos in #10521): magpie goes on setting the variables for
// that one, and for no other. The file is only read, never written.

import (
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/settings"
)

// cursorLocalConfig is the user's private-inference.toml:
// CURSOR_PRIVATE_INFERENCE_CONFIG's, which wins even when no file is there,
// else the computer's; "" when the variable has a relative path, which the
// app resolves against a folder magpie doesn't know. ask is as
// cursorLocalOwn's.
func cursorLocalConfig(ask bool) string {
	if p := strings.TrimSpace(cursorLocalConfigVar(ask)); p != "" {
		if !filepath.IsAbs(p) {
			return ""
		}
		return p
	}
	p := "/etc/cursor/private-inference.toml"
	switch runtime.GOOS {
	case "darwin":
		p = "/Library/Application Support/Cursor/private-inference.toml"
	case "windows":
		p = `C:\ProgramData\Cursor\private-inference.toml`
	}
	return proc.SystemDirs(p)[0]
}

// cursorLocalConfigVar is the variable's value: magpie's own environment's,
// else the login shell's, and on Windows the registry's as it is now
// first.
func cursorLocalConfigVar(ask bool) string {
	k := proc.CursorConfigVar
	if runtime.GOOS == "windows" {
		if v := proc.LoginVars([]string{k})[k]; v != "" {
			return v
		}
	}
	if v := os.Getenv(k); v != "" {
		return v
	}
	if ask {
		return proc.LoginEnv(k)
	}
	return proc.LoginEnvSaid(k)
}

// cursorLocalEndpoint is where a [model_providers.<name>] or a
// [model.<name>] sends its requests, and the variables its key is in.
type cursorLocalEndpoint struct {
	BaseURL    string `toml:"base_url"`
	APIBaseURL string `toml:"api_base_url"`
	ModelsURL  string `toml:"models_url"`
	EnvKey     any    `toml:"env_key"` // a name, or a list of them
	Provider   string `toml:"model_provider"`
}

// keyed says its key is in the variable k.
func (e cursorLocalEndpoint) keyed(k string) bool {
	if l, ok := e.EnvKey.([]any); ok {
		return slices.Contains(l, any(k))
	}
	return e.EnvKey == any(k)
}

// cursorLocalOwn says the user's config sends the build to this magpie's
// gateway with the key in CURSOR_LOCAL_AGENT_API_KEY: every endpoint that
// names the variable is at the gateway. One that is elsewhere, or a config
// that can't be read or parsed, isn't magpie's. ask waits for the login
// shell's word on where the config is; without it what the shell last said
// is taken, since a page's read mustn't wait on a shell.
func cursorLocalOwn(ask bool) bool {
	p := cursorLocalConfig(ask)
	if p == "" || !isFile(p) {
		return false
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return false
	}
	var c struct {
		Providers map[string]cursorLocalEndpoint `toml:"model_providers"`
		Models    map[string]cursorLocalEndpoint `toml:"model"`
	}
	if edit.UnmarshalTOML(b, &c) != nil {
		return false
	}
	var at []string
	add := func(es ...cursorLocalEndpoint) {
		for _, e := range es {
			for _, u := range []string{e.BaseURL, e.APIBaseURL, e.ModelsURL} {
				if u != "" {
					at = append(at, u)
				}
			}
		}
	}
	key := cursorLocalVars[1]
	for _, e := range c.Providers {
		if e.keyed(key) {
			add(e)
		}
	}
	for _, m := range c.Models {
		if p := c.Providers[m.Provider]; m.keyed(key) || m.EnvKey == nil && p.keyed(key) {
			add(m, p)
		}
	}
	return len(at) > 0 && !slices.ContainsFunc(at, func(u string) bool { return !cursorLocalAtGateway(u) })
}

// cursorLocalAtGateway says base is this magpie's gateway: on this
// computer, at the port it listens on or the one Settings has.
func cursorLocalAtGateway(base string) bool {
	if !ownGateway(base) {
		return false
	}
	port := func(s string) string {
		u, err := url.Parse(s)
		if err != nil {
			return ""
		}
		return u.Port()
	}
	p := port(base)
	return p != "" && slices.Contains([]string{port(gateway.URL()), port(gateway.ClientURL()), port("http://" + settings.SavedAddr())}, p)
}
