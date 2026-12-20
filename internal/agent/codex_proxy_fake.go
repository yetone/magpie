package agent

import "github.com/yetone/magpie/internal/netproxy"

// FakeCodexProxyEnv, for other packages' tests, is the environment and
// system proxy Codex is taken to run with (codexProxyFor): env's values
// alone, the login shell's and magpie's own not read, and sys as the
// system's proxy on macOS. The returned func puts back what was read.
func FakeCodexProxyEnv(env map[string]string, sys netproxy.Proxy) func() {
	e, s, o := codexProxyEnv, codexSystemProxy, codexProxyOS
	codexProxyEnv = func(k string) string { return env[k] }
	codexSystemProxy = func() netproxy.Proxy { return sys }
	codexProxyOS = "darwin"
	return func() { codexProxyEnv, codexSystemProxy, codexProxyOS = e, s, o }
}
