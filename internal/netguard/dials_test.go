package netguard

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// apart are the places that dial, look a name up or make a transport and
// don't ask Held themselves, each with why that is no way off this
// computer for a test. A name here that does none of it any more is an
// error too.
var apart = map[string]string{
	// asked by who calls them
	"internal/netproxy/dial.go dialerDial":                        "only compares the function",
	"internal/netproxy/bridge.go bridgeConn":                      "its transport dials by DialSOCKS, which asks (TestHeldDials)",
	"internal/netproxy/lan.go lanDialCap":                         "given a transport Dispatch holds",
	"internal/netproxy/v4fallback.go v4Fallback":                  "given a transport Dispatch holds",
	"internal/netproxy/resolve.go resolveTLS":                     "given a transport Dispatch holds",
	"internal/gateway/image_fetch_guard.go guardDialer":           "dialled by dialPinned, which asks",
	"internal/gateway/upstream_transport.go plainVendorTransport": "each is given to netproxy.Dispatch",

	// this computer only
	"internal/netproxy/shell.go dialPort":                        "a loopback proxy's port (listening)",
	"internal/gateway/gateway.go Taken":                          "the gateway's own address",
	"internal/cli/web_cli.go answers":                            "127.0.0.1",
	"internal/gui/pageservice.go pageServiceTransport":           "a page's service, on loopback",
	"internal/gui/dev_on.go backendClient":                       "the dev build's own backend",
	"internal/browsermcp/hub.go direct":                          "the gateway, on this computer",
	"internal/codexrelay/relay.go Leave":                         "a relay of magpie's on this computer",
	"internal/library/bili_saved.go biliFetch":                   "a bili on this computer",
	"internal/library/bili_config.go biliAskReload":              "a bili on this computer",
	"internal/provider/pluginsignin_paste.go openPastedCallback": "127.0.0.1",
	"internal/skydive/live/live.go loopback":                     "the gateway, on this computer",
	"internal/artifact/lan.go lanOpenAt":                         "an address of this computer's own (lanHosts)",
	"internal/artifact/lanserve.go lanListenAt":                  "the address it is about to listen at, this computer's own",

	// packets that go only to who sent one, or to an address asked about
	"internal/skydive/relay/relay.go listen":   "answers its client",
	"internal/skydive/bridge/ways.go listenOn": "its senders ask (openDoor, reach)",
	"internal/artifact/lan.go routedFrom":      "sends none: a UDP socket is only given its route",

	// Android's resolver, which no test on another system installs
	"internal/androiddns/androiddns.go Dial":       "the resolver's own way to its server",
	"internal/androiddns/install_linux.go Install": "sets that dial on Android",

	// the tests' own servers
	"internal/testenv/offline.go Offline":         "what sets the hold",
	"internal/testenv/vendorproxy.go VendorProxy": "to a test's own server",
}

// dials are the names of net, crypto/tls and net/http that open a
// connection or ask the system's resolver.
var dials = map[string]*regexp.Regexp{
	"net":        regexp.MustCompile(`^(Dial.*|Lookup.*|Resolver|DefaultResolver|ListenUDP|ListenPacket|ListenIP|ListenMulticastUDP)$`),
	"crypto/tls": regexp.MustCompile(`^Dial.*$`),
}

// A dial, a lookup or a transport added anywhere in magpie asks Held (or
// goes through what does: Dial, LookupIPAddr, netproxy.Dispatch), so that
// a test which reaches it stays off the network (testenv.Offline). A Unix
// socket is this computer's.
func TestEveryDialAsksHold(t *testing.T) {
	root := filepath.Join("..", "..")
	maybe := regexp.MustCompile(`\b(net|tls)\.(Dial|Lookup|Resolver|DefaultResolver|Listen(UDP|Packet|IP|Multicast))|http\.Transport\b`)
	seen, files := map[string]bool{}, 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if n := d.Name(); path != root && (strings.HasPrefix(n, ".") || n == "testdata" || n == "node_modules" || n == "third_party" || n == "site" || rel == "internal/netguard") {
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
		for name, at := range unheld(f) {
			seen[rel+" "+name] = true
			if _, ok := apart[rel+" "+name]; !ok {
				t.Errorf("%s: %s opens a connection or looks a name up without asking netguard.Held: use netguard.Dial, netguard.LookupIPAddr or netproxy.Dispatch, or say in apart why no test leaves this computer by it", fset.Position(at), name)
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
			t.Errorf("%s dials nothing unasked any more: take it out of apart", name)
		}
	}
}

// unheld are f's top-level functions and variables that open a connection,
// look a name up or make a transport, and ask no one, with where.
func unheld(f *ast.File) map[string]token.Pos {
	from := map[string]string{} // the name a package goes by here: its path
	for _, i := range f.Imports {
		p := strings.Trim(i.Path.Value, `"`)
		name := p[strings.LastIndex(p, "/")+1:]
		if i.Name != nil {
			name = i.Name.Name
		}
		from[name] = p
	}
	out := map[string]token.Pos{}
	look := func(name string, n ast.Node) {
		at, asks := token.NoPos, false
		of := func(e ast.Expr) (pkg, sel string) {
			if s, ok := e.(*ast.SelectorExpr); ok {
				if x, ok := s.X.(*ast.Ident); ok {
					return from[x.Name], s.Sel.Name
				}
			}
			return "", ""
		}
		calls, unix := 0, 0 // its dials, and those to a Unix socket
		ast.Inspect(n, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CallExpr:
				// a websocket's dial goes by the transport it is given
				pkg, _ := of(n.Fun)
				if s, ok := n.Fun.(*ast.SelectorExpr); ok && strings.HasPrefix(s.Sel.Name, "Dial") && !strings.HasSuffix(pkg, "/websocket") {
					calls++
					if slices.ContainsFunc(n.Args, func(a ast.Expr) bool {
						l, ok := a.(*ast.BasicLit)
						return ok && l.Value == `"unix"`
					}) {
						unix++
					}
				}
				// a clone of the default transport keeps the dial it had
				// before the hold was set
				if s, ok := n.Fun.(*ast.SelectorExpr); ok && s.Sel.Name == "Clone" {
					if a, ok := s.X.(*ast.TypeAssertExpr); ok {
						if pkg, sel := of(a.X); pkg == "net/http" && sel == "DefaultTransport" {
							at = n.Pos()
						}
					}
				}
			case *ast.CompositeLit:
				if pkg, sel := of(n.Type); pkg == "net/http" && sel == "Transport" {
					at = n.Pos()
				}
			case *ast.SelectorExpr:
				pkg, sel := of(n)
				if strings.HasSuffix(pkg, "/internal/netguard") && (strings.HasPrefix(sel, "Held") || sel == "Dial" || sel == "LookupIPAddr") ||
					strings.HasSuffix(pkg, "/internal/netproxy") && sel == "Dispatch" {
					asks = true
				}
				if r := dials[pkg]; r != nil && r.MatchString(sel) {
					at = n.Pos()
				}
			}
			return true
		})
		if at != token.NoPos && !asks && (calls == 0 || unix < calls) {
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
