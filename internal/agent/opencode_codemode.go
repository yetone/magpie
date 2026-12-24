package agent

// Whether an OpenCode searches its MCP tools itself, for the router
// (gateway.HubFindsFrom): OpenCode 2's code mode gives its model execute
// in place of every MCP server's tools, whose code finds them by search, so
// it is given every tool of the router's; find_tools in their place hid all
// but those always listed from that search (samwei12, #6200).

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/tidwall/gjson"
	"github.com/tidwall/jsonc"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/lazyre"
)

// HubFindsFrom is whether agent (opencode, or opencode@wsl:<distro>)
// searches its MCP tools itself at version v, "" for the one installed
// here: an OpenCode 2 whose settings leave code mode on for the router
// (HubSearchOff). An OpenCode 1, or one of a version not known, sends every
// tool it is given whole. For gateway.HubFindsFrom.
func HubFindsFrom(agent, v string) bool {
	if kind, _, _ := strings.Cut(agent, "@"); kind != "opencode" || HubSearchOff(agent) {
		return false
	}
	if v == "" {
		v = openCodeVersion()
	}
	n, ok := openCodeVersionParts(v)
	return ok && n[0] >= 2
}

// openCodeConfigsOf are the configs every project of an OpenCode reads:
// this computer's, or those in the distro that is running, nil when it
// isn't.
func openCodeConfigsOf(distro string, inWSL bool) []string {
	if !inWSL {
		_, cfg := homes()
		return openCodeShared(cfg)
	}
	for _, d := range wslReady("opencode") {
		if d.Name != distro {
			continue
		}
		var out []string
		for _, dir := range []string{d.local("/etc/opencode"), filepath.Join(d.local(d.Home), ".config", "opencode")} {
			out = append(out, filepath.Join(dir, "opencode.json"), filepath.Join(dir, "opencode.jsonc"))
		}
		return out
	}
	return nil
}

// openCodeCodeModeOff is whether files, an OpenCode's configs in the order
// it reads them, turn its code mode off, for the router's own server
// (codemode false) or for all of them (its execute tool denied): it then
// sends every MCP tool whole on every request. Not known is off: none of
// the files is there, or one can't be read or parsed. A project's own
// config, one OPENCODE_CONFIG names, and one agent's own permissions aren't
// read.
func openCodeCodeModeOff(files []string) bool {
	read, denied := false, false
	for _, p := range files {
		raw, err := os.ReadFile(p)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		raw = bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))
		if err != nil || !edit.ValidJSONC(raw) {
			return true
		}
		read = true
		c := gjson.ParseBytes(jsonc.ToJSON(raw))
		if openCodeRouterDirect(c.Get("mcp")) || openCodeRouterDirect(c.Get("mcp.servers")) {
			return true
		}
		openCodeRules(c, func(action, resource, effect string) {
			denied = openCodeExecuteDenied(denied, action, resource, effect)
		})
	}
	return !read || denied
}

// openCodeRouterDirect is whether servers, an OpenCode config's mcp (OpenCode
// 1's words) or its mcp.servers (OpenCode 2's), keep the router's own out of
// code mode.
func openCodeRouterDirect(servers gjson.Result) (off bool) {
	servers.ForEach(func(name, s gjson.Result) bool {
		if name.String() == "magpie" || strings.Contains(s.Get("url").String(), gateway.HubMCPPath) {
			off = off || s.Get("codemode").Type == gjson.False
		}
		return true
	})
	return off
}

// openCodeRules gives rule each permission rule of config c, in the order
// OpenCode 2 puts them in as it loads it (packages/core/src/config/
// normalize.ts at v2.6.7): OpenCode 1's tools, each on or off, and its
// permission, one word for every tool or one for each, whole or by what it
// is used on, then OpenCode 2's own permissions.
func openCodeRules(c gjson.Result, rule func(action, resource, effect string)) {
	c.Get("tools").ForEach(func(k, on gjson.Result) bool {
		switch on.Type {
		case gjson.True:
			rule(k.String(), "*", "allow")
		case gjson.False:
			rule(k.String(), "*", "deny")
		}
		return true
	})
	switch p := c.Get("permission"); {
	case p.Type == gjson.String:
		rule("*", "*", p.String())
	case p.IsObject():
		p.ForEach(func(k, v gjson.Result) bool {
			if v.Type == gjson.String {
				rule(k.String(), "*", v.String())
			}
			if v.IsObject() {
				v.ForEach(func(on, e gjson.Result) bool { rule(k.String(), on.String(), e.String()); return true })
			}
			return true
		})
	}
	c.Get("permissions").ForEach(func(_, r gjson.Result) bool {
		rule(r.Get("action").String(), r.Get("resource").String(), r.Get("effect").String())
		return true
	})
}

// openCodeEveryResource is a rule's resource that is every one.
var openCodeEveryResource = lazyre.New(`^\*+( \*)?$`)

// openCodeExecuteDenied is whether execute is denied whatever it is used
// on after one more rule, denied before it: the last rule for every
// resource says, and one for some takes a whole denial back when it allows
// or asks (isActionDenied, packages/core/src/permission/policy.ts).
func openCodeExecuteDenied(denied bool, action, resource, effect string) bool {
	switch effect {
	case "allow", "ask", "deny":
	default:
		return denied // OpenCode drops a word it doesn't know
	}
	if !openCodeActionMatches(action, "execute") {
		return denied
	}
	if openCodeEveryResource.MatchString(resource) {
		return effect == "deny"
	}
	return denied && effect == "deny"
}

// openCodeActionMatches is whether a rule's action, with * for any text, ?
// for one character and a last " *" that may be missing, is action
// (packages/core/src/util/wildcard.ts).
func openCodeActionMatches(pattern, action string) bool {
	re := strings.NewReplacer(`\*`, `.*`, `\?`, `.`).Replace(regexp.QuoteMeta(pattern))
	if head, ok := strings.CutSuffix(re, " .*"); ok {
		re = head + "( .*)?"
	}
	ok, _ := regexp.MatchString("(?s)^"+re+"$", action)
	return ok
}
