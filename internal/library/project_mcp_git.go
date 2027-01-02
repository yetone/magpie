package library

// The library's servers go into the files a project's agents read
// (project_mcp.go) as they are, their keys in plain text. A file magpie makes
// there is kept out of git, but one of the user's own (.mcp.json is most often
// in the repository, for everyone who works on it) is committed and pushed as
// any other: a key written into it is published with it. So a key goes into a
// project's file only when the project's git neither keeps that file nor would
// add it. One that is in the server's entry there already stays as it is: it
// isn't magpie that puts it there, and the agent goes on working.

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/gitrun"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/internal/uncpath"
)

// ProjectKeySaid are the reasons a server isn't written into a project's file
// for a key in it, for the window's words (plugins/library/i18n.js): {name}
// is the file, {why} what was in the way of telling.
var ProjectKeySaid = []string{projectKeyInGit, projectKeyUnknown}

const (
	projectKeyInGit   = "{name} goes into the project's git, and a key of this server's would go with it in plain text: keep the key in a variable and name the variable in the server"
	projectKeyUnknown = "This server has a key, and magpie couldn't tell whether {name} stays out of the project's git ({why}): keep the key in a variable and name the variable in the server"
)

func projectKeyError(said, rel, why string) error {
	return errors.New(strings.NewReplacer("{name}", rel, "{why}", why).Replace(said))
}

// keyKept is why a key may not be written into the project's file rel: its
// git keeps that file or would add it, or there is no telling. A file that is
// made is one of magpie's, which keepOutOfGit has git leave out.
func (p *Project) keyKept(rel string, made bool) error {
	unknown := func(why string) error { return projectKeyError(projectKeyUnknown, rel, why) }
	if why := uncpath.GitLedAway(p.Dir); why != "" {
		return unknown(why)
	}
	dir, name, asIs, err := p.realFile(rel)
	if err != nil {
		return unknown(err.Error())
	}
	if !underGit(dir) {
		return nil
	}
	if made {
		g, ok := gitOf(p.Dir)
		if !ok {
			return unknown("its .git doesn't say which repository it is of")
		}
		if _, err := p.excludeFile(g); err != nil {
			return unknown(err.Error())
		}
	}
	git := gitPath()
	if git == "" {
		return unknown("git isn't installed here")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	out, err := gitrun.Output(ctx, git, dir, "ls-files", "-z", "--cached", "--", name)
	if err != nil {
		return unknown(err.Error())
	}
	if len(out) > 0 {
		return projectKeyError(projectKeyInGit, rel, "") // no exclude takes it out again
	}
	out, err = gitrun.Output(ctx, git, dir, "check-ignore", "-v", "-n", "--", name)
	if exit := new(exec.ExitError); errors.As(err, &exit) && exit.ExitCode() == 1 {
		err = nil // nothing has it left out
	}
	if err != nil {
		return unknown(err.Error())
	}
	if m := ignoredBy.FindSubmatch(out); m != nil {
		if len(m[1]) > 0 && m[1][0] == '!' { // .gitignore's word goes before info/exclude's
			return projectKeyError(projectKeyInGit, rel, "")
		}
		return nil
	}
	if made && asIs {
		return nil // keepOutOfGit's line has it left out from here on
	}
	return projectKeyError(projectKeyInGit, rel, "")
}

// ignoredBy is the pattern check-ignore -v names: "<file>:<line>:<pattern>",
// a tab and the path; "::" and those when there is none.
var ignoredBy = lazyre.New(`^.*?[^:]:[0-9]+:([^\t\n]*)\t`)

// realFile is where a write to the project's file rel ends up, as a folder
// there is and the path in it: a link in the project leads the write to
// another file of it (edit.Target), and that one is what git keeps. asIs says
// no link is on the way.
func (p *Project) realFile(rel string) (dir, name string, asIs bool, err error) {
	root, err := evalSymlinks(p.Dir)
	if err != nil {
		return "", "", false, err
	}
	want := filepath.Join(root, filepath.FromSlash(rel))
	if real, err := evalSymlinks(want); err == nil {
		return filepath.Dir(real), filepath.Base(real), real == want, nil
	}
	if _, err := os.Lstat(want); err == nil {
		return "", "", false, errors.New("it's a link to a file that isn't there")
	}
	for dir := filepath.Dir(want); ; dir = filepath.Dir(dir) {
		real, err := evalSymlinks(dir)
		if err == nil {
			name, err := filepath.Rel(dir, want)
			return real, filepath.ToSlash(name), real == dir, err
		}
		if _, lerr := os.Lstat(dir); lerr == nil || dir == filepath.Dir(dir) {
			return "", "", false, err
		}
	}
}

// underGit says dir or a folder it is in has a .git.
func underGit(dir string) bool {
	for {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			return true
		}
		up := filepath.Dir(dir)
		if up == dir {
			return false
		}
		dir = up
	}
}

// newKeys says s holds a key in plain text that its entry in the file, old,
// doesn't: writing s would put it there.
func newKeys(s *Server, old map[string]any) bool {
	keys := plainKeys(s)
	if len(keys) == 0 {
		return false
	}
	var there []string
	texts(old, &there)
	return slices.ContainsFunc(keys, func(k string) bool {
		return !slices.ContainsFunc(there, func(t string) bool { return strings.Contains(t, k) })
	})
}

// texts adds each text v holds, at any level of it, to out.
func texts(v any, out *[]string) {
	switch v := v.(type) {
	case nil:
	case string:
		*out = append(*out, v)
	case []string:
		*out = append(*out, v...)
	case map[string]string:
		for _, x := range v {
			*out = append(*out, x)
		}
	case []any:
		for _, x := range v {
			texts(x, out)
		}
	case map[string]any:
		for _, x := range v {
			texts(x, out)
		}
	default:
		*out = append(*out, fmt.Sprint(v))
	}
}

// plainKeys are the keys and passwords s holds in plain text, in its
// environment, headers, address and arguments. One that names a variable
// (${NAME}, in any agent's syntax) isn't there itself.
func plainKeys(s *Server) []string {
	var keys []string
	add := func(name, v string) {
		if k := plainKey(name, v); k != "" {
			keys = append(keys, k)
		}
	}
	for k, v := range s.Env {
		add(k, v)
	}
	for k, v := range s.Headers {
		add(k, v)
	}
	add("", s.URL)
	add("", s.Command)
	flag := "" // the option whose value the next argument is
	for _, a := range s.Args {
		if m := namedArg.FindStringSubmatch(a); m != nil && !strings.HasPrefix(m[2], "//") {
			add(m[1], strings.TrimSpace(m[2])) // --api-key=x, NAME=x after -e, "Name: x" after --header
			flag = ""
			continue
		}
		if strings.HasPrefix(a, "-") {
			add("", a)
			flag = strings.TrimLeft(a, "-")
			continue
		}
		add(flag, a)
		flag = ""
	}
	return keys
}

// givesSecret says an agent's file that s is written to may hold a secret
// of the user's then: an API token in a variable or a header, its account's
// too, a password in its address or its arguments.
func givesSecret(s *Server) bool {
	s = s.live()
	return len(s.Env) > 0 || len(s.Headers) > 0 || len(plainKeys(s)) > 0
}

var namedArg = lazyre.New(`(?s)^-*([A-Za-z_][\w.-]*)(?:=|:)(.*)$`)

// plainKey is the key v holds in plain text, "" when it holds none: v's name
// says it is one, or v looks like one whatever its name.
func plainKey(name, v string) string {
	v = strings.TrimSpace(v)
	bare := v
	for _, re := range []*lazyre.RE{cursorRef, envRef, openCodeRef} { // openCodeRef last: ${env:NAME} has its own in it
		bare = re.ReplaceAllString(bare, "\x00")
	}
	if strings.Contains(bare, "\x00") {
		if strings.HasPrefix(bare, "\x00/") || strings.HasPrefix(bare, "\x00\\") {
			return "" // a path or an address under the one a variable names
		}
		// what stands round a variable: "Token ", "key=", quotes
		bare = strings.TrimSpace(roundRef.ReplaceAllString(bare, ""))
		if letters(bare) < 8 {
			return ""
		}
		bare = v
	}
	key := authScheme.ReplaceAllString(bare, "")
	if key == "" || key == gateway.Token { // the one every magpie on its own computer has
		return ""
	}
	if strings.Contains(key, "://") {
		if urlKey(key) || secretText(key) {
			return key
		}
		return ""
	}
	if secretText(key) || key != bare && letters(key) >= 8 && !strings.ContainsAny(key, " \t\n") && strings.ContainsAny(key, "0123456789") {
		return key
	}
	if name == "" || !redact.SecretName(name) && !redact.SecretHeader(name) || notOfKey(name) || notKey(name, key) {
		return ""
	}
	return key
}

var (
	authScheme = lazyre.New(`(?i)^(?:bearer|basic|token|apikey|api-key)\s+`)
	roundRef   = lazyre.New(`(?:^[A-Za-z][\w-]*\s+)?(?:[\w.-]+\s*[=:]\s*)?["']?\x00["']?`)
)

func letters(s string) (n int) {
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			n++
		}
	}
	return n
}

// urlKey says the address u has a key in its query, or as a step of its path
// (https://mcp.example.com/s/<a long random one>/mcp).
func urlKey(u string) bool {
	x, err := url.Parse(u)
	if err != nil {
		return false // secretText judges it as text
	}
	for k, vs := range x.Query() {
		for _, v := range vs {
			if plainKey(k, v) != "" {
				return true
			}
		}
	}
	return slices.ContainsFunc(strings.Split(x.Path, "/"), func(step string) bool {
		return len(step) >= 40 && strings.ContainsAny(step, "0123456789") && longStep.MatchString(step)
	})
}

var longStep = lazyre.New(`^[A-Za-z0-9_=-]*[A-Za-z0-9]{20}[A-Za-z0-9_=-]*$`)

// notOfKey says the setting name is about a key and isn't one: TOKEN_FILE,
// AUTH_TYPE, SECRET_NAME.
func notOfKey(name string) bool {
	name = strings.ToLower(name)
	for _, end := range []string{"file", "path", "dir", "folder", "name", "type", "mode", "method", "scheme", "url", "uri", "endpoint", "host", "region", "header", "prefix", "store", "provider", "enabled", "ttl", "limit"} {
		if strings.HasSuffix(name, end) {
			return true
		}
	}
	return false
}

// notKey says v, the value of a setting named as a key's is, is none: a
// number or a word (AUTH=none), or where a file with the key is.
func notKey(name, v string) bool {
	pass := strings.Contains(strings.ToLower(name), "pass")
	if !pass && (number.MatchString(v) || len(v) < 8 && letterOnly.MatchString(v)) {
		return true
	}
	switch strings.ToLower(v) {
	case "true", "false", "yes", "no", "on", "off", "none", "null":
		return true
	}
	return pathLike.MatchString(v)
}

var (
	number     = lazyre.New(`^[0-9.,_]+$`)
	letterOnly = lazyre.New(`^[A-Za-z]+$`)
	// a path by its looks alone: a stat of a \\host\share would ask that host
	pathLike = lazyre.New(`^(?:~[/\\]|\.\.?[/\\]|[A-Za-z]:[/\\]|\\\\|/(?:Users|home|root|etc|var|opt|usr|tmp|private|mnt|media|run|srv|Volumes|app|data|workspace|workspaces|secrets|keys)/|/.*\.[A-Za-z0-9]{1,8}$)`)
)
