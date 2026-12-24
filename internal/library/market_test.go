package library

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
)

func registryEntry(t *testing.T, s string) *registryServer {
	t.Helper()
	var r registryServer
	if err := json.Unmarshal([]byte(s), &r); err != nil {
		t.Fatal(err)
	}
	return &r
}

func TestFromRegistry(t *testing.T) {
	// a remote one: its fixed header kept, the one with a secret asked for
	m, ok := fromRegistry(registryEntry(t, `{
		"name": "io.github.acme/weather-mcp-server", "description": "Weather",
		"repository": {"url": "https://github.com/acme/weather"},
		"remotes": [
			{"type": "sse", "url": "https://acme.dev/sse"},
			{"type": "streamable-http", "url": "https://acme.dev/mcp", "headers": [
				{"name": "X-Client", "value": "magpie"},
				{"name": "Authorization", "value": "Bearer {token}", "isRequired": true, "isSecret": true}
			]}
		]}`))
	if !ok || m.Name != "weather" || m.Title != "weather" || m.Publisher != "acme" || m.Homepage != "https://github.com/acme/weather" ||
		m.Icon != gh("acme") || m.Transport != "http" || m.server.URL != "https://acme.dev/mcp" || m.server.Headers["X-Client"] != "magpie" {
		t.Fatalf("remote: %+v %v", m, ok)
	}
	if len(m.Inputs) != 1 || m.Inputs[0].Key != "Authorization" || m.Inputs[0].format != "Bearer {}" || !m.Inputs[0].Secret {
		t.Fatalf("remote inputs: %+v", m.Inputs)
	}

	// a package: npm before pypi, its secret env asked for, a required
	// positional argument asked for, one with a value passed as it is
	m, ok = fromRegistry(registryEntry(t, `{
		"name": "com.example/files", "icons": [{"src": "http://example.com/i.png"}, {"src": "https://example.com/i.png"}],
		"packages": [
			{"registryType": "pypi", "identifier": "files-py"},
			{"registryType": "npm", "identifier": "@example/files", "transport": {"type": "stdio"},
			 "environmentVariables": [{"name": "FILES_KEY", "isSecret": true, "isRequired": true}, {"name": "OPTIONAL"}],
			 "packageArguments": [
				{"type": "named", "name": "--mode", "value": "ro"},
				{"type": "positional", "valueHint": "directory", "isRequired": true}
			 ]}
		]}`))
	if !ok || m.Runs != "npx" || m.Publisher != "example.com" || m.Icon != "https://example.com/i.png" ||
		!slices.Equal(m.server.Args, []string{"-y", "@example/files", "--mode", "ro"}) {
		t.Fatalf("npm: %+v %v", m, ok)
	}
	if len(m.Inputs) != 2 || m.Inputs[0].Key != "FILES_KEY" || m.Inputs[0].Where != "env" || m.Inputs[1].Where != "arg" || m.Inputs[1].Label != "directory" {
		t.Fatalf("npm inputs: %+v", m.Inputs)
	}

	// docker: its env passed through by name, the image last
	m, ok = fromRegistry(registryEntry(t, `{"name": "io.github.o/db", "packages": [
		{"registryType": "oci", "identifier": "ghcr.io/o/db:1", "environmentVariables": [{"name": "DB_URL", "isRequired": true}]}]}`))
	if !ok || m.Icon != gh("o") || !slices.Equal(m.server.Args, []string{"run", "-i", "--rm", "-e", "DB_URL", "ghcr.io/o/db:1"}) {
		t.Fatalf("oci: %+v %v", m, ok)
	}

	// what magpie can't start: a URL with a variable in it, a package over
	// another transport, a named argument it would have to make up
	for _, s := range []string{
		`{"name": "a/b", "remotes": [{"type": "streamable-http", "url": "https://{tenant}.acme.dev/mcp"}]}`,
		`{"name": "a/b", "packages": [{"registryType": "npm", "identifier": "x", "transport": {"type": "streamable-http"}}]}`,
		`{"name": "a/b", "packages": [{"registryType": "npm", "identifier": "x", "packageArguments": [{"type": "named", "name": "--db", "isRequired": true}]}]}`,
		`{"name": "a/b", "packages": [{"registryType": "nuget", "identifier": "x"}]}`,
	} {
		if m, ok := fromRegistry(registryEntry(t, s)); ok {
			t.Errorf("%s taken: %+v", s, m)
		}
	}
}

func TestShortNameAndKey(t *testing.T) {
	for in, want := range map[string]string{
		"io.github.upstash/context7-mcp":         "context7",
		"io.github.x/mcp-server-postgres":        "postgres",
		"com.example/Weather_MCP":                "weather",
		"io.github.x/mcp":                        "mcp",
		"io.github.x/" + strings.Repeat("a", 80): strings.Repeat("a", 64),
	} {
		if got := shortName(in); got != want {
			t.Errorf("shortName(%s) = %s, want %s", in, got, want)
		}
	}
	for want, s := range map[string]Server{
		"https://acme.dev/mcp":       {Transport: "http", URL: "https://ACME.dev/mcp/"},
		"npx @scope/pkg":             {Command: "npx", Args: []string{"-y", "@scope/pkg@latest", "--flag"}},
		"docker ghcr.io/o/db:1":      {Command: "docker", Args: []string{"run", "-i", "--rm", "ghcr.io/o/db:1"}},
		"uvx mcp-server-fetch":       {Command: "uvx", Args: []string{"mcp-server-fetch"}},
		"/usr/local/bin/some-server": {Command: "/usr/local/bin/some-server"},
	} {
		if got := serverKey(&s); got != want {
			t.Errorf("serverKey(%+v) = %s, want %s", s, got, want)
		}
	}
}

func TestMetaDescription(t *testing.T) {
	for page, want := range map[string]string{
		`<head><meta name="description" content="Turns &amp; checks PDFs &quot;fast&quot;"/></head>`: `Turns & checks PDFs "fast"`,
		`<meta name="description"  content="  spaced  ">`:                                            "spaced",
		`<meta property="og:description" content="not this one">`:                                    "",
		``: "",
	} {
		if got := metaDescription([]byte(page)); got != want {
			t.Errorf("%s: %q, want %q", page, got, want)
		}
	}
}

// @qingnianxiaozhe on X: of five Cloudflare servers added by hand only
// Cloudflare Docs, the featured one, had an icon. The registry lists
// Cloudflare's as one server with 15 remotes under mcp.cloudflare.com,
// the domain its name proves, and every remote of a registry server, or
// a host under that domain, takes its icon.
func TestPublisherIcons(t *testing.T) {
	icon := func(id string) string {
		i := slices.IndexFunc(popularServers(), func(m MarketServer) bool { return m.ID == id })
		if i < 0 || popularServers()[i].Icon == "" {
			t.Fatalf("%s isn't in the crawl with an icon", id)
		}
		return popularServers()[i].Icon
	}
	l := &Library{}
	remote := func(u string) *Server { return &Server{Name: "x", Transport: "http", URL: u} }
	for u, want := range map[string]string{
		"https://mcp.cloudflare.com/mcp":                    gh("cloudflare"),
		"https://bindings.mcp.cloudflare.com/mcp":           gh("cloudflare"),
		"https://builds.mcp.cloudflare.com/mcp":             gh("cloudflare"),
		"https://observability.mcp.cloudflare.com/mcp":      gh("cloudflare"),
		"https://observability.mcp.cloudflare.com/sse":      gh("cloudflare"),
		"https://docs.mcp.cloudflare.com/mcp":               gh("cloudflare"),
		"https://mcp.eu.postman.com/minimal":                icon("com.postman/postman-mcp-server"),
		"https://mcp.cryptosieve.com/mcp":                   icon("io.github.atilaahmettaner/tradingview-mcp"), // a GitHub account's: its remotes only
		"https://tcb-api.cloud.tencent.com/mcp/v1?env_id=a": icon("io.github.TencentCloudBase/cloudbase-mcp"),  // its query left out
		"https://cloudflare.com/mcp":                        "",                                                // above the domain proved
		"https://mcpcloudflare.com/mcp":                     "",
		"https://evil.mcp.cloudflare.com.example.org/mcp":   "",
		"https://other.cryptosieve.com/mcp":                 "",
		"https://mcp.example.org/mcp":                       "",
	} {
		if got := serverIcon(l, remote(u)); got != want {
			t.Errorf("%s: %q, want %q", u, got, want)
		}
	}
	if got := serverIcon(l, &Server{Name: "x", Command: "npx", Args: []string{"mcp.cloudflare.com"}}); got != "" {
		t.Errorf("a local server: %q", got)
	}

	// a search's servers too, and two publishers at one match are none
	seenServers.Lock()
	seenServers.m["dev.acme/one"] = MarketServer{ID: "dev.acme/one", Icon: "https://acme.dev/a.png", addrs: addrsOf("https://mcp.acme.dev/mcp")}
	seenServers.m["dev.acme.eu/one"] = MarketServer{ID: "dev.acme.eu/one", Icon: "https://acme.dev/eu.png"}
	seenServers.m["io.github.x/twin"] = MarketServer{ID: "io.github.x/twin", Icon: gh("x"), addrs: addrsOf("https://twin.example.net/mcp")}
	seenServers.m["io.github.y/twin"] = MarketServer{ID: "io.github.y/twin", Icon: gh("y"), addrs: addrsOf("https://twin.example.net/mcp")}
	seenServers.Unlock()
	t.Cleanup(func() {
		seenServers.Lock()
		for _, id := range []string{"dev.acme/one", "dev.acme.eu/one", "io.github.x/twin", "io.github.y/twin"} {
			delete(seenServers.m, id)
		}
		seenServers.Unlock()
	})
	for u, want := range map[string]string{
		"https://tools.acme.dev/mcp":    "https://acme.dev/a.png",
		"https://mcp.eu.acme.dev/mcp":   "https://acme.dev/eu.png", // the closer domain
		"https://twin.example.net/mcp/": "",
	} {
		if got := serverIcon(l, remote(u)); got != want {
			t.Errorf("%s: %q, want %q", u, got, want)
		}
		if got := serverIcon(l, remote(u)); got != "" && !offered(got) {
			t.Errorf("%s: %s isn't offered", u, got)
		}
	}
	for _, o := range registryOwners() {
		if !offered(o.icon) {
			t.Errorf("%v: %s isn't offered", o.addrs, o.icon)
		}
	}
}

func TestIcons(t *testing.T) {
	github := featured[slices.IndexFunc(featured, func(m MarketServer) bool { return m.ID == "github" })]
	l := &Library{Icons: map[string]string{"npx @acme/tool": "https://acme.dev/icon.png"}}
	for _, c := range []struct {
		s    Server
		want string
	}{
		{github.server, github.Icon}, // the featured server it is, under any name
		{Server{Name: "mine", Transport: "http", URL: strings.ToUpper(github.server.URL)}, github.Icon},
		{Server{Name: "tool", Command: "npx", Args: []string{"-y", "@acme/tool"}}, "https://acme.dev/icon.png"}, // the one it was added from
		{Server{Name: "GitHub", Command: "node", Args: []string{"gh.js"}}, github.Icon},                         // named after one
		{Server{Name: "something", Command: "node", Args: []string{"x.js"}}, ""},                                // none made up
	} {
		if got := serverIcon(l, &c.s); got != c.want {
			t.Errorf("serverIcon(%+v) = %q, want %q", c.s, got, c.want)
		}
	}
	for _, c := range []struct {
		s    Skill
		want string
	}{
		{Skill{Source: &Source{Kind: "github", Repo: "mattpocock/skills", Path: "grill-me"}}, gh("mattpocock")},
		{Skill{Source: &Source{Kind: "folder", Dir: "/x"}}, ""},
		{Skill{}, ""},
	} {
		if got := skillIcon(&c.s); got != c.want {
			t.Errorf("skillIcon(%+v) = %q, want %q", c.s, got, c.want)
		}
	}
}

func TestOffered(t *testing.T) {
	sandbox(t)
	for u, want := range map[string]bool{
		featured[0].Icon:                          true,
		gh("someone"):                             true,
		"https://github.com/a/b.png?size=96":      false, // not an owner's
		"http://github.com/someone.png?size=96":   false,
		"https://evil.example/tracker.png":        false,
		"https://github.com/someone.png?size=960": false,
	} {
		if got := offered(u); got != want {
			t.Errorf("offered(%s) = %v", u, got)
		}
	}
}

// skillsSh is skills.sh as the market reads it: its front page with the
// list in its data, and a page for each skill.
func skillsSh(t *testing.T) *atomic.Int64 {
	t.Helper()
	hits := new(atomic.Int64) // the pages are asked for at once
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch r.URL.Path {
		case "/":
			list := `[{"source":"o/r","skillId":"pdf","name":"pdf","installs":9},{"source":"not a repo","skillId":"x","name":"x"},{"source":"o/r","skillId":"","name":"y"}]`
			js, _ := json.Marshal(`{"initialSkills":` + list + `}`)
			w.Write([]byte(`<html><script>self.__next_f.push([1,` + string(js) + `])</script></html>`))
		case "/o/r/pdf":
			w.Write([]byte(`<meta name="description" content="Reads &amp; fills PDFs">`))
		case "/o/r/plain":
			w.Write([]byte(`<html>no description</html>`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	was := skillsShURL
	skillsShURL = srv.URL
	t.Cleanup(func() { skillsShURL = was })
	abouts.Lock()
	abouts.m, abouts.loaded = map[string]string{}, false
	abouts.Unlock()
	return hits
}

func TestSkillsShPages(t *testing.T) {
	sandbox(t)
	// the cache kept on disk, in what Windows keeps caches in (blank in a sandbox)
	t.Setenv("LOCALAPPDATA", t.TempDir())
	hits := skillsSh(t)
	list, err := fetchPopular()
	if err != nil || len(list) != 1 || list[0].Source != "o/r" || list[0].SkillID != "pdf" || list[0].Installs != 9 {
		t.Fatalf("popular: %+v %v", list, err)
	}

	got := SkillsAbout([]string{"o/r/pdf", "o/r/plain", "o/r/missing", "../../etc", "o/r"})
	if len(got) != 1 || got["o/r/pdf"] != "Reads & fills PDFs" {
		t.Fatalf("about: %v", got)
	}
	// known ones come from what was kept, on disk too
	n := hits.Load()
	abouts.Lock()
	abouts.m, abouts.loaded = map[string]string{}, false
	abouts.Unlock()
	if got := SkillsAbout([]string{"o/r/pdf"}); got["o/r/pdf"] != "Reads & fills PDFs" || hits.Load() != n {
		t.Fatalf("kept: %v, %d fetches", got, hits.Load()-n)
	}
}

// magpie's own skills come first, marked official, and only where a
// search names them (ttmouse on X).
func TestFeaturedSkills(t *testing.T) {
	sandbox(t)
	t.Setenv("LOCALAPPDATA", t.TempDir())
	skillsSh(t)
	popular.Lock()
	popular.list = nil
	popular.Unlock()
	t.Cleanup(func() { popular.Lock(); popular.list = nil; popular.Unlock() })

	list, _ := MarketSkills("")
	if len(list) != 5 || list[0].ID != "magpie-community/plugins/magpie-setup" || list[1].ID != "magpie-community/plugins/magpie-quota" || list[2].ID != "magpie-community/plugins/magpie-sessions" ||
		list[3].ID != "magpie-community/plugins/magpie-api" || list[4].ID != "o/r/pdf" {
		t.Fatalf("market: %+v", list)
	}
	for _, m := range list[:4] {
		if !m.Official || !m.Featured || m.Description == "" || m.Icon != gh("magpie-community") || !offered(m.Icon) {
			t.Fatalf("magpie's own: %+v", m)
		}
	}
	if list, _ := MarketSkills("quota"); len(list) == 0 || list[0].SkillID != "magpie-quota" || slices.ContainsFunc(list, func(m MarketSkill) bool { return m.SkillID == "magpie-setup" }) {
		t.Fatalf("quota: %+v", list)
	}
	// yansheng1003 on X: an agent searches every agent's sessions
	for _, q := range []string{"sessions", "conversation"} {
		if list, _ := MarketSkills(q); len(list) == 0 || list[0].SkillID != "magpie-sessions" {
			t.Fatalf("%s: %+v", q, list)
		}
	}
	// Leyuu_5 on X: an agent sets magpie up; found by what a user searches
	for _, q := range []string{"setup", "routing", "gateway key"} {
		if list, _ := MarketSkills(q); len(list) == 0 || list[0].SkillID != "magpie-setup" {
			t.Fatalf("%s: %+v", q, list)
		}
	}
	// thedavidweng on X: an orchestrating agent reads magpie's own API
	for _, q := range []string{"http api", "orchestrat", "magpie-api"} {
		if list, _ := MarketSkills(q); len(list) == 0 || list[0].SkillID != "magpie-api" {
			t.Fatalf("%s: %+v", q, list)
		}
	}
	if list, _ := MarketSkills("pdf"); slices.ContainsFunc(list, func(m MarketSkill) bool { return m.Featured }) {
		t.Fatalf("pdf: %+v", list)
	}
}

func TestInstallFromRegistry(t *testing.T) {
	sandbox(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("search") != "acme" {
			t.Errorf("searched for %q", r.URL.RawQuery)
		}
		w.Write([]byte(`{"servers": [
			{"server": {"name": "io.github.acme/acme-mcp", "title": "Acme", "icons": [{"src": "https://acme.dev/logo.png"}],
			  "remotes": [{"type": "streamable-http", "url": "https://acme.dev/mcp",
			    "headers": [{"name": "Authorization", "value": "Bearer {key}", "isRequired": true, "isSecret": true}]}]}},
			{"server": {"name": "io.github.acme/old", "remotes": [{"type": "streamable-http", "url": "https://acme.dev/old"}]},
			 "_meta": {"io.modelcontextprotocol.registry/official": {"status": "deleted"}}}
		]}`))
	}))
	defer srv.Close()
	was := registryURL
	registryURL = srv.URL
	defer func() { registryURL = was }()

	list, err := MarketServers("acme")
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(list, func(m MarketServer) bool { return m.ID == "io.github.acme/acme-mcp" })
	if i < 0 || slices.ContainsFunc(list, func(m MarketServer) bool { return m.ID == "io.github.acme/old" }) {
		t.Fatalf("found: %+v", list)
	}
	if list[i].Have != "" || !offered("https://acme.dev/logo.png") {
		t.Fatalf("before: %+v", list[i])
	}

	if _, err := InstallServer("io.github.acme/acme-mcp", nil, []string{"claude"}); err == nil || !strings.Contains(err.Error(), "Authorization") {
		t.Fatalf("installed without its key: %v", err)
	}
	ok(t)(InstallServer("io.github.acme/acme-mcp", map[string]string{"Authorization": " k-123 "}, []string{"claude"}))
	if _, err := InstallServer("io.github.acme/acme-mcp", map[string]string{"Authorization": "k"}, []string{"claude"}); err == nil {
		t.Fatal("installed twice")
	}

	l, err := loadLocked()
	if err != nil || len(l.MCP) != 1 {
		t.Fatalf("library: %+v %v", l, err)
	}
	s := l.MCP[0]
	if s.Name != "acme" || s.URL != "https://acme.dev/mcp" || s.Headers["Authorization"] != "Bearer k-123" || !slices.Equal(s.Agents, []string{"claude"}) {
		t.Fatalf("server: %+v", s)
	}
	// its icon stays with it, and stays one magpie will fetch, once the
	// market has forgotten it
	seenServers.Lock()
	clear(seenServers.m)
	seenServers.Unlock()
	if serverIcon(l, s) != "https://acme.dev/logo.png" || !offered("https://acme.dev/logo.png") {
		t.Fatalf("icon: %q", serverIcon(l, s))
	}
	v, err := Read(nil)
	if err != nil || len(v.Servers) != 1 || v.Servers[0].Icon != "https://acme.dev/logo.png" {
		t.Fatalf("view: %+v %v", v, err)
	}
	if list, _ := MarketServers("acme"); !slices.ContainsFunc(list, func(m MarketServer) bool { return m.Have == "acme" }) {
		t.Fatalf("not marked as added: %+v", list)
	}
}

func TestMagpieImageIsOptIn(t *testing.T) {
	sandbox(t)
	ok(t)(InstallServer("magpie-image", nil, nil))
	list, err := MarketServers("")
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(list, func(m MarketServer) bool { return m.ID == "magpie-image" })
	if i < 0 || !list[i].OptIn || list[i].Have != "magpie-image" {
		t.Fatalf("market: %+v", list)
	}
	l, err := load()
	if err != nil {
		t.Fatal(err)
	}
	s := l.server("magpie-image")
	if s == nil || len(s.Agents) != 0 || !filepath.IsAbs(s.Command) || strings.Join(s.Args, " ") != "mcp image" {
		t.Fatalf("added as %+v", s)
	}
}

// Magpie Image's card doesn't say videos need a Grok subscription: the
// gateway also makes them with Seedance, another magpie and a provider whose
// model list marks video models (#1399).
func TestMagpieImageSaysVideoModels(t *testing.T) {
	d := selfServer().Description
	if strings.Contains(d, "Grok subscription") || !strings.Contains(d, "video model set up in Magpie") {
		t.Fatalf("description %q", d)
	}
}

// A skill taken in from an agent's folder has no GitHub source, and adding
// it from the market is turned away by its name; the market says it's had
// by the same name (#444).
func TestMarketSkillHadByName(t *testing.T) {
	l := &Library{Skills: []*Skill{
		{Name: "tdd", Source: &Source{Kind: "folder", Dir: "/home/u/.agents/skills/tdd"}},
		{Name: "grill-me"},
		{Name: "pdf", Source: &Source{Kind: "github", Repo: "anthropics/skills", Path: "skills/pdf"}},
	}}
	for _, c := range []struct{ source, id, name, want string }{
		{"mattpocock/skills", "tdd", "tdd", "tdd"},
		{"mattpocock/skills", "grill-me", "Grill Me", "grill-me"},
		{"anthropics/skills", "pdf", "pdf", "pdf"},
		{"anthropics/skills", "docx", "docx", ""},
	} {
		if got := l.haveSkill(c.source, c.id, c.name); got != c.want {
			t.Errorf("haveSkill(%s, %s) = %q, want %q", c.source, c.id, got, c.want)
		}
	}
}

// Magpie Browser is magpie's own too, `magpie mcp browser`, given only to
// the agents picked for it: it acts as the user wherever they're signed in.
func TestMagpieBrowserIsOptIn(t *testing.T) {
	sandbox(t)
	ok(t)(InstallServer(browserServerName, nil, nil))
	list, err := MarketServers("")
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(list, func(m MarketServer) bool { return m.ID == browserServerName })
	if i < 0 || !list[i].OptIn || list[i].Have != browserServerName {
		t.Fatalf("market: %+v", list)
	}
	l, err := load()
	if err != nil {
		t.Fatal(err)
	}
	s := l.server(browserServerName)
	if s == nil || len(s.Agents) != 0 || !filepath.IsAbs(s.Command) || strings.Join(s.Args, " ") != "mcp browser" {
		t.Fatalf("added as %+v", s)
	}
	if v, ok := valueOf((&mcpFile{Format: fmtCodex}).encode(s), "tool_timeout_sec"); !ok || v != 120 {
		t.Fatalf("Codex's entry: tool_timeout_sec = %v %v", v, ok)
	}
}

// Magpie Web Search is magpie's own too, `magpie mcp search` (lutra_fs on
// Discord: Settings named the search MCP, the Library didn't have it),
// given only to the agents picked for it: a search costs what the search
// set in Settings charges.
func TestMagpieWebSearchIsOptIn(t *testing.T) {
	sandbox(t)
	ok(t)(InstallServer(searchServerName, nil, nil))
	list, err := MarketServers("")
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(list, func(m MarketServer) bool { return m.ID == searchServerName })
	if i < 0 || !list[i].OptIn || list[i].Have != searchServerName || list[i].Title != "Magpie Web Search" {
		t.Fatalf("market: %+v", list)
	}
	l, err := load()
	if err != nil {
		t.Fatal(err)
	}
	s := l.server(searchServerName)
	if s == nil || len(s.Agents) != 0 || !filepath.IsAbs(s.Command) || strings.Join(s.Args, " ") != "mcp search" {
		t.Fatalf("added as %+v", s)
	}
	if v, ok := valueOf((&mcpFile{Format: fmtCodex}).encode(s), "tool_timeout_sec"); !ok || v != 120 {
		t.Fatalf("Codex's entry: tool_timeout_sec = %v %v", v, ok)
	}
	// written by hand with another magpie binary, it is the same server
	other := Server{Name: "web", Transport: "stdio", Command: "/opt/other/magpie", Args: []string{"mcp", "search"}}
	if serverKey(&other) != serverKey(s) {
		t.Fatalf("keys %q and %q", serverKey(&other), serverKey(s))
	}
}

// Magpie Image Recognition is in Discover beside Magpie Image and Magpie
// Web Search, added for no agent until the user picks them, with time to
// look (matrix0487 on Discord); any binary's `mcp vision` is the same
// server.
func TestMagpieImageRecognitionIsOptIn(t *testing.T) {
	sandbox(t)
	list, err := MarketServers("")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{selfServerName, searchServerName, visionServerName} {
		if !slices.ContainsFunc(list, func(m MarketServer) bool { return m.ID == id && m.OptIn }) {
			t.Fatalf("%s not in Discover: %+v", id, list)
		}
	}
	ok(t)(InstallServer(visionServerName, nil, nil))
	list, err = MarketServers("")
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(list, func(m MarketServer) bool { return m.ID == visionServerName })
	if i < 0 || list[i].Have != visionServerName || list[i].Title != "Magpie Image Recognition" {
		t.Fatalf("market: %+v", list)
	}
	l, err := load()
	if err != nil {
		t.Fatal(err)
	}
	s := l.server(visionServerName)
	if s == nil || len(s.Agents) != 0 || !filepath.IsAbs(s.Command) || strings.Join(s.Args, " ") != "mcp vision" {
		t.Fatalf("added as %+v", s)
	}
	if v, ok := valueOf((&mcpFile{Format: fmtCodex}).encode(s), "tool_timeout_sec"); !ok || v != 120 {
		t.Fatalf("Codex's entry: tool_timeout_sec = %v %v", v, ok)
	}
	other := Server{Name: "eyes", Transport: "stdio", Command: "/opt/other/magpie", Args: []string{"mcp", "vision"}}
	if serverKey(&other) != serverKey(s) {
		t.Fatalf("keys %q and %q", serverKey(&other), serverKey(s))
	}
	if search := (Server{Name: "web", Transport: "stdio", Command: s.Command, Args: []string{"mcp", "search"}}); serverKey(&search) == serverKey(s) {
		t.Fatal("vision and search share a key")
	}
}

// Magpie Memory is offered beside magpie's other servers and, being there
// to be shared, is given to every agent that can take it when added; a
// copy at another path is the same server.
func TestMemoryServerInDiscover(t *testing.T) {
	sandbox(t)
	list, err := MarketServers("")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(list, func(m MarketServer) bool { return m.ID == memoryServerName && !m.OptIn }) {
		t.Fatalf("%s not in Discover for everyone: %+v", memoryServerName, list)
	}
	ok(t)(InstallServer(memoryServerName, nil, nil))
	l, err := load()
	if err != nil {
		t.Fatal(err)
	}
	s := l.server(memoryServerName)
	if s == nil || len(s.Agents) == 0 || !filepath.IsAbs(s.Command) || strings.Join(s.Args, " ") != "mcp memory" {
		t.Fatalf("added as %+v", s)
	}
	other := Server{Name: "mem", Transport: "stdio", Command: "/opt/other/magpie", Args: []string{"mcp", "memory"}}
	if serverKey(&other) != serverKey(s) {
		t.Fatalf("keys %q and %q", serverKey(&other), serverKey(s))
	}
}

// Magpie Sessions is offered beside magpie's other servers but, since an
// agent given it reads the user's other conversations, only to the agents
// picked for it; it acts as this computer's user, and a copy at another
// path is the same server.
func TestSessionsServerInDiscover(t *testing.T) {
	sandbox(t)
	list, err := MarketServers("")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(list, func(m MarketServer) bool { return m.ID == sessionsServerName && m.OptIn }) {
		t.Fatalf("%s not in Discover as opt-in: %+v", sessionsServerName, list)
	}
	ok(t)(InstallServer(sessionsServerName, nil, []string{"claude"}))
	l, err := load()
	if err != nil {
		t.Fatal(err)
	}
	s := l.server(sessionsServerName)
	if s == nil || strings.Join(s.Agents, ",") != "claude" || !filepath.IsAbs(s.Command) || strings.Join(s.Args, " ") != "mcp sessions" {
		t.Fatalf("added as %+v", s)
	}
	if !hereOnly(s) {
		t.Fatal("the sessions server is offered to other computers")
	}
	other := Server{Name: "said", Transport: "stdio", Command: "/opt/other/magpie", Args: []string{"mcp", "sessions"}}
	if serverKey(&other) != serverKey(s) {
		t.Fatalf("keys %q and %q", serverKey(&other), serverKey(s))
	}
	if mem := (Server{Name: "m", Transport: "stdio", Command: s.Command, Args: []string{"mcp", "memory"}}); serverKey(&mem) == serverKey(s) {
		t.Fatal("memory and sessions share a key")
	}
}

// Magpie Settings is offered beside magpie's other servers but, since an
// agent given it changes what other agents run on, only to the agents
// picked for it; it acts as this computer's user, so the hub gives it to
// no other computer, and a copy at another path is the same server.
func TestSettingsServerInDiscover(t *testing.T) {
	sandbox(t)
	list, err := MarketServers("")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(list, func(m MarketServer) bool { return m.ID == settingsServerName && m.OptIn }) {
		t.Fatalf("%s not in Discover as opt-in: %+v", settingsServerName, list)
	}
	ok(t)(InstallServer(settingsServerName, nil, []string{"claude"}))
	l, err := load()
	if err != nil {
		t.Fatal(err)
	}
	s := l.server(settingsServerName)
	if s == nil || strings.Join(s.Agents, ",") != "claude" || !filepath.IsAbs(s.Command) || strings.Join(s.Args, " ") != "mcp settings" {
		t.Fatalf("added as %+v", s)
	}
	if !hereOnly(s) || !hubServerOf(s).HereOnly {
		t.Fatal("the settings server is offered to other computers")
	}
	if (gateway.HubVisitor{Away: true, Key: "k1"}).Gives(hubServerOf(s)) {
		t.Fatal("a keyed visitor from another computer is given the settings server")
	}
	other := Server{Name: "conf", Transport: "stdio", Command: "/opt/other/magpie", Args: []string{"mcp", "settings"}}
	if serverKey(&other) != serverKey(s) {
		t.Fatalf("keys %q and %q", serverKey(&other), serverKey(s))
	}
	if said := (Server{Name: "s", Transport: "stdio", Command: s.Command, Args: []string{"mcp", "sessions"}}); serverKey(&said) == serverKey(s) {
		t.Fatal("sessions and settings share a key")
	}
}

// Magpie Mailbox is in Discover, opt in, run by this magpie as `mcp
// mailbox`, and given only to the agents on this computer: what the
// agents here tell each other stays here (zhDoveLie on X).
func TestMailboxServerInDiscover(t *testing.T) {
	sandbox(t)
	list, err := MarketServers("")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(list, func(m MarketServer) bool { return m.ID == mailboxServerName && m.OptIn }) {
		t.Fatalf("%s not in Discover as opt-in: %+v", mailboxServerName, list)
	}
	ok(t)(InstallServer(mailboxServerName, nil, []string{"claude", "codex"}))
	l, err := load()
	if err != nil {
		t.Fatal(err)
	}
	s := l.server(mailboxServerName)
	if s == nil || strings.Join(s.Agents, ",") != "claude,codex" || !filepath.IsAbs(s.Command) || strings.Join(s.Args, " ") != "mcp mailbox" {
		t.Fatalf("added as %+v", s)
	}
	if !hereOnly(s) || !hubServerOf(s).HereOnly {
		t.Fatal("the mailbox is offered to other computers")
	}
	if (gateway.HubVisitor{Away: true, Key: "k1"}).Gives(hubServerOf(s)) {
		t.Fatal("a keyed visitor from another computer is given the mailbox")
	}
	if !wantsCaller(s, "post") || wantsCaller(s, "read") {
		t.Fatal("the router names the caller to read, or not to post")
	}
	other := Server{Name: "box", Transport: "stdio", Command: "/opt/other/magpie", Args: []string{"mcp", "mailbox"}}
	if serverKey(&other) != serverKey(s) {
		t.Fatalf("keys %q and %q", serverKey(&other), serverKey(s))
	}
}

// EverMe and Nowledge Mem are offered as memory sources, each added in one
// step with what its own docs give (OipsAnthony on X).
func TestThirdPartyMemoryServers(t *testing.T) {
	sandbox(t)
	ok(t)(InstallServer("nowledge-mem", nil, []string{"claude"}))
	if _, err := InstallServer("everme-memory", nil, []string{"claude"}); err == nil {
		t.Fatal("EverMe added without its token")
	}
	ok(t)(InstallServer("everme-memory", map[string]string{"EVERME_AGENT_ID": "agt_1", "EVERME_AGENT_TOKEN": "evt_x"}, []string{"claude"}))
	l, err := load()
	if err != nil {
		t.Fatal(err)
	}
	n, e := l.server("nowledge-mem"), l.server("everme-memory")
	if n == nil || n.Transport != "http" || n.URL != "http://127.0.0.1:14242/mcp" || len(n.Headers) != 0 {
		t.Fatalf("nowledge %+v", n)
	}
	if e == nil || e.Command != "npx" || strings.Join(e.Args, " ") != "-y @everme/memory-mcp" ||
		e.Env["EVERME_API_BASE"] != "https://api.everme.evermind.ai" || e.Env["EVERME_AGENT_TOKEN"] != "evt_x" || e.Env["EVERME_AGENT_ID"] != "agt_1" {
		t.Fatalf("everme %+v", e)
	}
}

func TestMarketSearchRanksAllSources(t *testing.T) {
	sandbox(t)
	servers := []string{`{"name":"io.github.morluto/rea","title":"REA","packages":[{"registryType":"npm","identifier":"rea-agents"}]}`}
	for i := range 100 {
		servers = append(servers, fmt.Sprintf(`{"name":"io.github.read/read-%d","title":"Read %d","description":"A read server.","packages":[{"registryType":"npm","identifier":"read-%d"}]}`, i, i, i))
	}
	fakeRegistry(t, servers...)

	list, err := MarketServers("REA")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) == 0 || list[0].ID != "io.github.morluto/rea" {
		t.Fatalf("REA ranking: first=%+v, total=%d", list[:min(len(list), 3)], len(list))
	}
	if slices.IndexFunc(list, func(m MarketServer) bool {
		return m.Featured && strings.Contains(strings.ToLower(m.Description), "real")
	}) >= 0 {
		t.Fatalf("description-only featured match was offered: %+v", list)
	}
}

func TestMarketSearchMatchTiers(t *testing.T) {
	for _, c := range []struct {
		name, text, q string
		want          bool
	}{
		{"description mid-word", "Reads files and searches", "rea", false},
		{"description word", "Use a postgres database", "postgres", true},
		{"multi-word description", "A browser automation server", "browser automation", true},
		{"Chinese description", "用于文件系统访问", "文件系统", true},
		{"long query mid-word", "Reads databases", "atabase", true},
		{"short Chinese query mid-text", "用于文件访问", "文件", true},
		{"package prefix", "@acme/postgres-mcp", "postgres", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := MarketServer{Description: c.text}
			if c.name == "package prefix" {
				m.server = Server{Command: "npx", Args: []string{"-y", m.Name}}
				m.server.Args[1] = c.text
			}
			if _, got := marketScore(m, c.q); got != c.want {
				t.Fatalf("marketScore(%q, %q) matched %v, want %v", c.text, c.q, got, c.want)
			}
		})
	}
}

// A word search lists every server that has the word, however many, each
// once at its best score (#7891): ranking the sources together dropped
// everything past 100, and a server two sources gave kept its first score.
func TestMarketBestKeepsEveryServerOnce(t *testing.T) {
	var list []scored
	for i := range 150 {
		m := MarketServer{ID: fmt.Sprintf("s%d", i)}
		m.server = Server{Command: "npx", Args: []string{"-y", fmt.Sprintf("pkg-%d", i)}}
		list = append(list, scored{m: m, score: 1000})
	}
	again := list[149]
	again.score = 8000
	list = append(list, again)
	out := best(list)
	if len(out) != 150 {
		t.Fatalf("%d servers, want 150", len(out))
	}
	if out[0].ID != "s149" || out[1].ID != "s0" {
		t.Fatalf("order: %s, %s, …", out[0].ID, out[1].ID)
	}
}

func TestReaKeepsItsOwnLogo(t *testing.T) {
	const logo = "https://rea.tools/assets/favicon.svg"
	i := slices.IndexFunc(popularServers(), func(m MarketServer) bool { return m.ID == "io.github.morluto/rea" })
	if i < 0 || popularServers()[i].Icon != logo {
		t.Fatalf("crawl icon: %v", i)
	}
	var r registryServer
	if err := json.Unmarshal([]byte(`{"name":"io.github.morluto/rea","repository":{"url":"https://github.com/morluto/rea"},"packages":[{"registryType":"npm","identifier":"rea-agents","transport":{"type":"stdio"}}]}`), &r); err != nil {
		t.Fatal(err)
	}
	m, ok := fromRegistry(&r)
	if !ok || m.Icon != logo {
		t.Fatalf("live icon: %q %v", m.Icon, ok)
	}
	s := popularServers()[i].server
	l := &Library{Icons: map[string]string{serverKey(&s): gh("morluto")}}
	if got := serverIcon(l, &s); got != logo {
		t.Fatalf("added with the avatar: %q", got)
	}
	if !offered(logo) {
		t.Fatal("not offered")
	}
}

// RockyShowlle on X: Figma couldn't be connected. Discover found Figma's
// remote server only as the registry's com.figma.mcp/mcp, added as "mcp"
// and put behind the MCP router, which can't sign in to it (Figma admits
// only the apps it lists, #1619). Searching figma now offers Figma, added
// as figma and kept direct so each agent signs in itself, and Figma
// Desktop, the server Figma's desktop app runs at 127.0.0.1:3845/mcp for
// any app, which the router serves like any other.
func TestFigmaInTheMarket(t *testing.T) {
	hubSandbox(t)
	fakeRegistry(t, `{"name": "com.figma.mcp/mcp", "title": "Figma MCP Server", "remotes": [{"type": "streamable-http", "url": "https://mcp.figma.com/mcp"}]}`)
	list, err := MarketServers("figma")
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, m := range list {
		if m.server.URL == "https://mcp.figma.com/mcp" || m.server.URL == "http://127.0.0.1:3845/mcp" {
			ids = append(ids, m.ID)
		}
	}
	if !slices.Equal(ids, []string{"figma", "figma-desktop"}) || list[0].ID != "figma" || list[1].ID != "figma-desktop" {
		t.Fatalf("figma finds %v first of %d", ids, len(list))
	}
	if !list[0].SignIn || list[1].SignIn {
		t.Fatalf("sign-in: %v %v", list[0].SignIn, list[1].SignIn)
	}

	ok(t)(SetMCPHub(true))
	ok(t)(InstallServer("figma", nil, []string{"claude"}))
	ok(t)(InstallServer("figma-desktop", nil, []string{"claude"}))
	l, err := load()
	if err != nil {
		t.Fatal(err)
	}
	if s := l.server("figma"); s == nil || s.URL != "https://mcp.figma.com/mcp" || s.Hub != HubDirect {
		t.Fatalf("figma %+v", s)
	}
	if s := l.server("figma-desktop"); s == nil || s.URL != "http://127.0.0.1:3845/mcp" || s.Transport != "http" || s.Hub != "" || len(s.Headers) != 0 {
		t.Fatalf("figma-desktop %+v", s)
	}
	got, err := targetByID("claude").MCP.read()
	if err != nil {
		t.Fatal(err)
	}
	if s := got["figma"]; s == nil || s.URL != "https://mcp.figma.com/mcp" {
		t.Fatalf("Claude Code isn't given Figma's own address: %+v", got)
	}
	if got["figma-desktop"] != nil || got[HubEntry] == nil {
		t.Fatalf("Figma Desktop isn't behind the router: %+v", got)
	}
	var routed []string
	for _, s := range hubServers("claude") {
		routed = append(routed, s.Name)
	}
	if !slices.Contains(routed, "figma-desktop") || slices.Contains(routed, "figma") {
		t.Fatalf("the router serves %v", routed)
	}
}

// siteIconKept has host's website's icon kept, as provider.AskSiteIcons
// leaves it.
func siteIconKept(t *testing.T, host string) string {
	t.Helper()
	icon, err := provider.StoreIcon([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\x0dIHDR-" + host))
	if err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(appdir.Cache(), "site-icons.json")
	kept := map[string]map[string]any{}
	if b, err := os.ReadFile(f); err == nil {
		if err := json.Unmarshal(b, &kept); err != nil {
			t.Fatal(err)
		}
	}
	kept[host] = map[string]any{"icon": icon, "at": time.Now()}
	b, _ := json.Marshal(kept)
	if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := provider.SiteIcon(host); got != icon {
		t.Fatalf("%s's icon kept: %q, want %q", host, got, icon)
	}
	return icon
}

// A server by URL shows its website's icon before its publisher's GitHub
// avatar (normalcoder_ on X); the user's own and the market's logo stay
// before it, and a server with no website of its own has none.
func TestServerSiteIcon(t *testing.T) {
	sandbox(t)
	remote := func(u string) *Server { return &Server{Name: "x", Transport: "http", URL: u} }
	const cf = "https://mcp.cloudflare.com/mcp"
	l := &Library{Icons: map[string]string{
		serverKey(remote("https://mcp.avatar.dev/mcp")): gh("someone"),
		serverKey(remote("https://mcp.logo.dev/mcp")):   "https://logo.dev/logo.png",
	}}
	icons := map[string]string{}
	for _, h := range []string{"mcp.cloudflare.com", "mcp.avatar.dev", "mcp.logo.dev", "mcp.plain.dev", "me.workers.dev", "mcp.context7.com"} {
		icons[h] = siteIconKept(t, h)
	}
	var ctx7 MarketServer
	for _, m := range featuredServers() {
		if m.ID == "context7" {
			ctx7 = m
		}
	}
	own := remote(cf)
	kept, err := keepServerIcon([]byte("a picture"), "png")
	if err != nil {
		t.Fatal(err)
	}
	own.OwnIcon = kept
	bridge, plugin := remote(cf), remote("https://mcp.plain.dev/mcp")
	bridge.Bridge, plugin.Plugin = "home", "p"
	for name, c := range map[string]struct {
		s          *Server
		want, host string
	}{
		"the publisher's avatar":    {remote(cf), icons["mcp.cloudflare.com"], "mcp.cloudflare.com"},
		"added with an avatar":      {remote("https://mcp.avatar.dev/mcp"), icons["mcp.avatar.dev"], "mcp.avatar.dev"},
		"nothing known":             {remote("https://mcp.plain.dev/mcp?key=secret"), icons["mcp.plain.dev"], "mcp.plain.dev"},
		"not asked yet":             {remote("https://bindings.mcp.cloudflare.com/mcp"), gh("cloudflare"), "bindings.mcp.cloudflare.com"},
		"a featured one's logo":     {remote("https://docs.mcp.cloudflare.com/mcp"), gh("cloudflare"), ""},
		"added with a logo":         {remote("https://mcp.logo.dev/mcp"), "https://logo.dev/logo.png", ""},
		"the market's by its name":  {&Server{Name: "context7", Transport: "http", URL: "https://mcp.plain.dev/mcp"}, ctx7.Icon, ""},
		"the user's own":            {own, ownIconPrefix + own.OwnIcon, ""},
		"a platform others are on":  {remote("https://me.workers.dev/mcp"), "", ""},
		"this computer":             {remote("http://localhost:3000/mcp"), "", ""},
		"run by a command":          {&Server{Name: "x", Transport: "stdio", Command: "npx", Args: []string{"mcp-remote", "https://mcp.plain.dev/mcp"}}, "", ""},
		"a Remote magpie's servers": {bridge, gh("cloudflare"), ""},
		"a plugin's":                {plugin, "", ""},
	} {
		if got := serverIcon(l, c.s); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
		if _, host := marketIcon(l, c.s); host != c.host {
			t.Errorf("%s: asks %q, want %q", name, host, c.host)
		}
	}
	if ctx7.server.Remote() {
		if got := serverIcon(l, &ctx7.server); got != ctx7.Icon {
			t.Errorf("a market server: %q, want %q", got, ctx7.Icon)
		}
	}
}

// The page's servers, found ones too, say which websites to ask, and
// reading the page asks none.
func TestViewIconHosts(t *testing.T) {
	h := sandbox(t)
	write(t, filepath.Join(h, ".claude.json"), `{"mcpServers":{"found":{"type":"http","url":"https://found.dev/mcp"}}}`)
	ok(t)(SaveServer("", Server{Name: "mine", Transport: "http", URL: "https://mcp.plain.dev/k/secret?key=secret", Headers: map[string]string{"Authorization": "secret"}, Agents: []string{"claude"}}))
	ok(t)(SaveServer("", Server{Name: "lan", Transport: "http", URL: "http://192.168.1.2/mcp", Agents: []string{"claude"}}))
	for name, read := range map[string]func([]Problem) (*View, error){"Read": Read, "ReadMCP": ReadMCP} {
		v, err := read(nil)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(v.iconHosts, []string{"mcp.plain.dev", "found.dev"}) || v.IconsDue {
			t.Errorf("%s: asks %v, due %v", name, v.iconHosts, v.IconsDue)
		}
	}
}
