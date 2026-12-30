package redirect

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Why a client in apart needs no rule.
const (
	local  = "asks an app on this computer, at a loopback address or a socket"
	own    = "asks this computer's own magpie, which alone is handed its key (agent.ClientKeyAt, SelfTransport, LocalKeyMade)"
	public = "asks for what anyone may read: no key, no header of the user's"
	gitHub = "a GitHub token goes in Authorization to api.github.com alone (ghtoken.Do), and net/http drops that on the way to another domain"
)

// apart are the clients with no rule of this package, each with why none
// is needed. A name here that has none any more is an error too.
var apart = map[string]string{
	"build/conpty/main.go fetch":                            public,
	"internal/agent/alma.go almaClient":                     local,
	"internal/agent/avibe.go avibeAt":                       local,
	"internal/agent/cliupdate.go channelVersion":            public,
	"internal/agent/cliupdate.go manifestVersion":           public,
	"internal/agent/codex_proxy.go realProxyProbe":          public,
	"internal/agent/hanako.go hanakoClient":                 local,
	"internal/agent/hanako.go hanakoProbe":                  local,
	"internal/agent/kun.go kunAt":                           local,
	"internal/agent/nowledgemem.go memConnect":              local,
	"internal/agent/reach.go realMagpieProbe":               public,
	"internal/agent/reach.go realReachProbe":                public,
	"internal/agent/shelley.go shelleySend":                 local,
	"internal/browsermcp/browsermcp.go serve":               own,
	"internal/browsermcp/browsermcp.go serveArtifacts":      own,
	"internal/browsermcp/browsermcp.go serveMailbox":        own,
	"internal/browsermcp/browsermcp.go serveMemory":         own,
	"internal/browsermcp/browsermcp.go serveSearch":         own,
	"internal/browsermcp/browsermcp.go serveSessions":       own,
	"internal/browsermcp/browsermcp.go serveSettings":       own,
	"internal/browsermcp/browsermcp.go serveVision":         own,
	"internal/browsermcp/hub.go serveHub":                   own,
	"internal/catalog/catalog.go syncLock":                  public,
	"internal/catalog/labs.go syncLabs":                     public,
	"internal/catalog/public.go PublicDrawers":              public,
	"internal/catalog/v2models.go syncV2":                   public,
	"internal/claudecode/claudecode.go downloadOnce":        public,
	"internal/claudecode/claudecode.go get":                 public,
	"internal/cli/goroutines_cli.go fetchGoroutines":        own,
	"internal/cli/healthcheck_cli.go healthcheck":           public,
	"internal/cli/tool_cli.go newToolGateway":               own,
	"internal/codexrelay/relay.go Leave":                    local,
	"internal/egress/egress.go Client":                      public,
	"internal/fx/fx.go fetchLive":                           public,
	"internal/gateway/artifacts_call_ws.go callUpstream":    "in process: a pipe to this gateway's own handler (ownSocket)",
	"internal/gateway/draw_workbuddy.go wbConfigClient":     "sent by Provider.Do, which holds it to KeepsCredentials",
	"internal/gateway/gateway.go ServedAt":                  public,
	"internal/gateway/handover.go awaitPredecessorSessions": local,
	"internal/gateway/localkey.go SelfClient":               own,
	"internal/gateway/search_quota.go quotaClient":          "askTavilyUsage copies it and follows no redirect",
	"internal/gui/dev_on.go backendClient":                  local,
	"internal/gui/proxies.go proxyTestClient":               public,
	"internal/gui/proxycheck.go handleProxyCheck":           public,
	"internal/imagemcp/imagemcp.go Serve":                   own,
	"internal/library/bili_config.go biliAskReload":         local,
	"internal/library/bili_saved.go biliFetch":              local,
	"internal/library/bili_url.go biliServing":              local,
	"internal/library/market.go client":                     public,
	"internal/library/market.go registryClient":             public,
	"internal/library/rtk_upgrade.go rtkFetch":              public,
	"internal/library/skill_repos.go searchSkillRepos":      gitHub,
	"internal/library/skillcheck.go apiGet":                 gitHub,
	"internal/library/skills.go askPublic":                  public,
	"internal/library/skills.go fetchWhole":                 gitHub,
	"internal/library/skilltree.go fetchSkillFiles":         gitHub,
	"internal/mcpauth/mcpauth.go Client":                    "reads servers' public metadata; what carries a code, a token or a client secret goes through signed()",
	"internal/mcpauth/mcpauthtest/fake.go finishSignIn":     "a test's own fake",
	"internal/oidc/verify.go Client":                        public,
	"internal/pii/fetch.go client":                          public,
	"internal/plugin/bun.go askURL":                         gitHub,
	"internal/plugin/market.go fetchJSONFrom":               gitHub,
	"internal/provider/cline.go clineFeed":                  public,
	"internal/provider/codex_continue.go dialCodexControl":  local,
	"internal/provider/google.go antigravityVersion":        public,
	"internal/provider/grok_install.go grokOpen":            public,
	"internal/provider/icon.go guardClient":                 public,
	"internal/provider/relay_price_read.go askNewAPI":       "Keyed when the request carries the key; without one it reads public prices",
	"internal/provider/signin.go listenCodexCallback":       local,
	"internal/skydive/live/live.go loopback":                local,
	"internal/stats/plugins.go PluginCounts":                public,
	"internal/stats/plugins.go post":                        public,
	"internal/stats/stats.go Send":                          public,
	"internal/update/update.go client":                      public,
	"internal/upstream/upstream.go client":                  public,
}

// A client added anywhere in magpie has a rule for redirects (Keep,
// KeepSecure, Bare, Unless or its own CheckRedirect), or is named in apart
// with why: Go's default sends x-api-key, and any header of the user's
// own, to whatever host an answer names.
func TestEveryClientHasARule(t *testing.T) {
	root := filepath.Join("..", "..")
	maybe := regexp.MustCompile(`\bhttp\.(Client|DefaultClient|Get|Head|Post|PostForm)\b`)
	seen, files := map[string]bool{}, 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if n := d.Name(); path != root && (strings.HasPrefix(n, ".") || n == "testdata" || n == "node_modules" || n == "third_party" || n == "site") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		files++
		src, err := os.ReadFile(path)
		if err != nil || !maybe.Match(src) {
			return err
		}
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, path, src, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		for name, at := range unruled(f) {
			seen[rel+" "+name] = true
			if _, ok := apart[rel+" "+name]; !ok {
				t.Errorf("%s: %s asks with a client that has no rule for redirects: give it redirect.Keep (or Keyed, KeepSecure, Bare, Unless), or name it in apart with why it carries no credential", fset.Position(at), name)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if files < 500 {
		t.Fatalf("read %d files: this looks in the wrong place", files)
	}
	for name := range apart {
		if !seen[name] {
			t.Errorf("%s has no client without a rule any more: take it out of apart", name)
		}
	}
}

// unruled are f's top-level functions and variables that make a client, or
// ask with Go's own, and give it no rule, with where.
func unruled(f *ast.File) map[string]token.Pos {
	is := func(e ast.Expr, names ...string) bool { return false }
	for _, i := range f.Imports {
		if strings.Trim(i.Path.Value, `"`) != "net/http" {
			continue
		}
		pkg := "http"
		if i.Name != nil {
			pkg = i.Name.Name
		}
		is = func(e ast.Expr, names ...string) bool {
			s, ok := e.(*ast.SelectorExpr)
			if !ok {
				return false
			}
			x, ok := s.X.(*ast.Ident)
			if !ok || x.Name != pkg {
				return false
			}
			for _, n := range names {
				if s.Sel.Name == n {
					return true
				}
			}
			return false
		}
	}
	out := map[string]token.Pos{}
	look := func(name string, n ast.Node) {
		at, ruled := token.NoPos, false
		keyed := map[ast.Node]bool{} // Go's own client given to what gives it a rule
		ast.Inspect(n, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.AssignStmt:
				for _, l := range n.Lhs {
					if s, ok := l.(*ast.SelectorExpr); ok && s.Sel.Name == "CheckRedirect" {
						ruled = true
					}
				}
			case *ast.CallExpr:
				to := ""
				switch f := n.Fun.(type) {
				case *ast.Ident:
					to = f.Name
				case *ast.SelectorExpr:
					to = f.Sel.Name
				}
				// Keyed, and Provider.Do, which sends by Keyed
				if len(n.Args) > 0 && (to == "Keyed" || to == "Do") {
					keyed[n.Args[0]] = true
				}
				if is(n.Fun, "Get", "Head", "Post", "PostForm") {
					at = n.Pos()
				}
				if x, ok := n.Fun.(*ast.Ident); ok && x.Name == "new" && len(n.Args) == 1 && is(n.Args[0], "Client") {
					at = n.Pos()
				}
			case *ast.CompositeLit:
				if !is(n.Type, "Client") {
					break
				}
				has := false
				for _, e := range n.Elts {
					if kv, ok := e.(*ast.KeyValueExpr); ok {
						k, _ := kv.Key.(*ast.Ident)
						has = has || k != nil && k.Name == "CheckRedirect"
					}
				}
				if !has {
					at = n.Pos()
				}
			case *ast.ValueSpec:
				if n.Type != nil && is(n.Type, "Client") && len(n.Values) == 0 {
					at = n.Pos()
				}
			case *ast.SelectorExpr:
				if is(n.X, "DefaultClient") && n.Sel.Name == "Transport" {
					keyed[n.X] = true // which has no redirects of its own
				}
				if is(n, "DefaultClient") && !keyed[n] {
					at = n.Pos()
				}
			}
			return true
		})
		if at != token.NoPos && !ruled {
			out[name] = at
		}
	}
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			look(d.Name.Name, d)
		case *ast.GenDecl:
			for _, s := range d.Specs {
				if v, ok := s.(*ast.ValueSpec); ok {
					look(v.Names[0].Name, v)
				}
			}
		}
	}
	return out
}
