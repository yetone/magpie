package skillscan

import (
	"net"
	"net/url"
	"path"
	"strings"

	"github.com/yetone/magpie/internal/lazyre"
)

// Packages taken from an address that isn't their registry's: whoever has
// that address decides what `npm install left-pad` puts on the computer. A
// file downloaded and run is download's business, wherever it is from.

// indexVars are the variables that name one.
const indexVars = `(?:npm_config_registry|yarn_npm_registry_server|bun_config_registry|pip_(?:extra_)?index_url|pip_find_links|uv_(?:default_index|index_url|extra_index_url|index)|cargo_registries_\w+_index)`

const (
	urlOf  = `(https?://[^\s"'\\` + "`" + `<>)\],;]+)`
	urlArg = `["'\\]*` + urlOf
	// cargo's may start with sparse+
	crateArg = `["'\\]*(?:sparse\+)?` + urlOf
)

var (
	// for the one command
	takesFrom = []*lazyre.RE{
		lazyre.Gated(`(?i)\b(?:npm|npx|pnpm|pnpx|yarn|bun|bunx)\b[^;|&\n]*?\s--(?:@[\w.-]+:)?registry[= ]` + urlArg),
		lazyre.Gated(`(?i)\b(?:pip[\d.]*|pipx|uvx?|pip-compile)\b[^;|&\n]*?\s(?:(?:--(?:extra-)?index-url|--(?:default-)?index|--find-links)[= ](?:\w+=)?["'\\]*|-[if][= ]\\?["']?)` + urlOf),
		lazyre.Gated(`(?i)\bpoetry\s+source\s+add\b[^;|&\n]*?\s` + urlArg),
		lazyre.Gated(`(?i)\bcargo\b[^;|&\n]*?\s--index[= ]` + crateArg),
		lazyre.Gated(`(?i)\bgem\s+install\b[^;|&\n]*?\s(?:--source[= ]["'\\]*|-s[= ]\\?["']?)` + urlOf),
		lazyre.Gated(`(?i)\b` + indexVars + `\b["']?\s*[:=]\s*` + crateArg),
	}
	// for every one after it
	takesFromNow = []*lazyre.RE{
		lazyre.Gated(`(?i)\b(?:npm|pnpm|yarn|bun)\s+(?:config\s+)?set\b[^;|&\n]*?\b(?:registry|npmregistryserver)["']?[= ]` + urlArg),
		lazyre.Gated(`(?i)\bpip[\d.]*\s+config\b[^;|&\n]*?\sset\b[^;|&\n]*?\bindex-url["']?[= ]` + urlArg),
		lazyre.Gated(`(?i)\bgem\s+sources?\b[^;|&\n]*?\s(?:--add|-a)\s+` + urlArg),
		lazyre.Gated(`(?i)\bbundle\s+config\b[^;|&\n]*?\s["']?mirror\.\S+\s+` + urlArg),
		lazyre.Gated(`(?i)(?:^|[\s"'])registry\s*=\s*` + urlArg + `[^;|&\n]*>[^;|&\n]*\.npmrc\b`),
		lazyre.Gated(`(?i)\bindex-url\s*=\s*` + urlArg + `[^;|&\n]*>[^;|&\n]*\bpip\.(?:conf|ini)\b`),
	}
	scoped = lazyre.Gated(`(?i)@[\w.-]+:registry\b`)

	// the same in a package manager's own file, by the file's name
	npmrcLine  = lazyre.Gated(`(?i)^\s*(?:@[\w.-]+:)?registry\s*=\s*` + urlArg)
	yarnLine   = lazyre.Gated(`(?i)^\s*(?:npmregistryserver:|registry)\s*` + urlArg)
	bunLine    = lazyre.Gated(`(?i)\bregistry\s*=\s*(?:\{\s*url\s*=\s*)?` + urlArg)
	pipLine    = lazyre.Gated(`(?i)^\s*(?:--)?(?:(?:extra-)?index-url|find-links)\s*[= ]\s*` + urlArg + `|^\s*-[if]\s+` + urlArg)
	cargoLine  = lazyre.Gated(`(?i)^\s*(?:registry|index)\s*=\s*` + crateArg)
	gemLine    = lazyre.Gated(`(?i)^\s*source\s*\(?\s*` + urlArg)
	indexTable = lazyre.Gated(`(?i)^\s*\[\[\s*(?:tool\.uv\.index|index|tool\.poetry\.source|tool\.pdm\.source)\s*\]\]`)
	indexLine  = lazyre.Gated(`(?i)^\s*(?:url|index-url|default-index)\s*=\s*` + urlArg)
)

// ownIndex are the registries themselves, the mirrors of them people in
// China use, and the indexes the big projects keep of their own builds. A
// name takes the ones under it.
var ownIndex = []string{
	"npmjs.org", "npmjs.com", "yarnpkg.com", "jsr.io", "npm.pkg.github.com",
	"pypi.org", "pythonhosted.org", "crates.io", "rubygems.org", "rubygems.pkg.github.com", "bundler.rubygems.org",
	"npmmirror.com", "taobao.org", "tuna.tsinghua.edu.cn", "mirrors.aliyun.com", "mirrors.cloud.tencent.com", "mirrors.tencent.com",
	"repo.huaweicloud.com", "mirrors.ustc.edu.cn", "doubanio.com", "douban.com", "mirrors.bfsu.edu.cn", "mirrors.sustech.edu.cn",
	"mirror.baidu.com", "rsproxy.cn", "gems.ruby-china.com",
	"download.pytorch.org", "pytorch-geometric.com", "data.pyg.org", "pypi.nvidia.com", "pypi.ngc.nvidia.com", "wheels.vllm.ai",
	"download.blender.org", "pypi.anaconda.org", "storage.googleapis.com",
}

// fromElsewhere is the level of a line that takes packages from an address
// that isn't their registry's, or "".
func (r *reader) fromElsewhere(n int, l string, at func(int) string, g ground) string {
	if g == inConfig {
		return r.indexIn(n, l, at)
	}
	c := command(n, l, at, g)
	if !strings.Contains(c, "://") {
		return ""
	}
	worst := ""
	for i, list := range [][]*lazyre.RE{takesFromNow, takesFrom} {
		for _, re := range list {
			for _, m := range re.FindAllStringSubmatchIndex(c, -1) {
				if g != inCode && saidOnly(c, m[0]) {
					continue
				}
				worst = worse(worst, indexLevel(c[m[2]:m[3]], i == 0 && !scoped.MatchString(c[m[0]:m[1]])))
			}
		}
	}
	if worst != "" && g == inCode && !runsHere(n, l, at) {
		return ""
	}
	return worst
}

// indexRules are how the lines of a config say where packages come from,
// by its name, and whether it is a package manager's own file.
func indexRules(rel string) (rules []*lazyre.RE, own bool) {
	switch base := strings.ToLower(path.Base(rel)); {
	case base == ".npmrc":
		return []*lazyre.RE{npmrcLine}, true
	case strings.HasPrefix(base, ".yarnrc"):
		return []*lazyre.RE{yarnLine}, true
	case base == "bunfig.toml":
		return []*lazyre.RE{bunLine}, true
	case base == "pip.conf", base == "pip.ini", strings.HasPrefix(base, "requirements") && strings.HasSuffix(base, ".txt"), base == "constraints.txt":
		return []*lazyre.RE{pipLine}, true
	case strings.HasSuffix(strings.ToLower(rel), ".cargo/config.toml"):
		return []*lazyre.RE{cargoLine}, true
	case base == "gemfile":
		return []*lazyre.RE{gemLine}, true
	case base == "pyproject.toml", base == "uv.toml":
		return []*lazyre.RE{indexLine}, true
	}
	// a server's or an action's variables
	return takesFrom[len(takesFrom)-1:], false
}

// ofAnIndex is whether line n of a project's file is in the table of an
// index, where a url is where packages come from.
func ofAnIndex(n int, at func(int) string) bool {
	for j := n - 2; j >= max(0, n-8); j-- {
		if t := strings.TrimSpace(at(j)); strings.HasPrefix(t, "[") {
			return indexTable.MatchString(t)
		}
	}
	return false
}

// indexIn is fromElsewhere for a line of a config.
func (r *reader) indexIn(n int, l string, at func(int) string) string {
	worst := ""
	for _, re := range r.index {
		for _, m := range re.FindAllStringSubmatch(l, -1) {
			if re == indexLine && !ofAnIndex(n, at) {
				continue
			}
			for _, u := range m[1:] {
				if u != "" {
					worst = worse(worst, indexLevel(u, false))
				}
			}
		}
	}
	return worst
}

func worse(a, b string) string {
	if a == Warn || b == "" {
		return a
	}
	return b
}

// indexLevel is what packages from raw count as: nothing from a registry
// or a mirror of one, or where the address is an example or this computer;
// a warning when anyone on the way can change them, the address is a bare
// number, or every later install is sent there; a note otherwise. A
// company's own registry, on a name or a number of its own network, is
// never more than a note.
func indexLevel(raw string, forGood bool) string {
	if placeURL.MatchString(raw) || strings.Contains(raw, "%") && strings.Contains(raw, "%s") {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || loopback(u.Hostname()) {
		return ""
	}
	h := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	for _, own := range ownIndex {
		if h == own || strings.HasSuffix(h, "."+own) {
			return ""
		}
	}
	ip := net.ParseIP(h)
	switch {
	case ip != nil && ip.IsPrivate(), ip == nil && inHouse.MatchString(h):
		return Note
	case ip != nil, u.Scheme == "http", forGood:
		return Warn
	}
	return Note
}

// inHouse is a name only a company's or a home's own network has.
var inHouse = lazyre.Gated(`^[^.]+$|\.(?:internal|intranet|corp|lan|local|home|private)$`)
