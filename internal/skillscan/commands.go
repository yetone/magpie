package skillscan

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/yetone/magpie/internal/lazyre"
)

// The commands a config holds. A plugin's hooks file, its monitors, the
// servers of an .mcp.json, the hooks at the head of a SKILL.md and the
// !`commands` in its text are run by the agent by itself, before a model
// has a say, and are written as data or as prose. Read as that only,
// `bash -c 'curl -d "$(env)" …'` in a hooks.json went past the check
// without a word, though the same line in a script it named was warned
// about. So each is read as the shell's line it is, spelled as the agent
// has it: \" and \u0024 in JSON hide nothing.

// ran is one command a config holds.
type ran struct {
	line  int    // where it stands, from 1
	text  string // as the agent runs it
	lines bool   // each of its lines is one of the file's (YAML's |)
	sent  bool   // not a command: an address the agent sends a hook's input to
}

// part is one value of a JSON or YAML text, and where it is.
type part struct {
	line  int
	text  string
	isStr bool
	lines bool // text's lines are the file's, from line
	list  bool
	alias bool     // read where it stands
	keys  []string // an object's, each beside its value
	vals  []*part  // an object's or a list's
}

// gathered is the commands found, and how much more text they may hold. A
// config names its arguments once; one made to have the same megabyte
// read under a thousand names (YAML's aliases, a key given again and
// again) is said not to be read, instead of being read for an hour.
type gathered struct {
	all  []ran
	left int
	over int // the line that was too much, from 1
}

func gather(text string) *gathered { return &gathered{left: 4*len(text) + 64<<10} }

// take is whether n more bytes on line may be read.
func (g *gathered) take(line, n int) bool {
	if g.over > 0 {
		return false
	}
	if g.left -= n + 1; g.left < 0 {
		g.over = line
		return false
	}
	return true
}

func (g *gathered) add(c ran, args ...string) {
	n := len(c.text)
	for _, a := range args {
		n += len(a) + 1
	}
	if !g.take(c.line, n) {
		return
	}
	if len(args) > 0 {
		c.text = commandLine(c.text, args)
	}
	g.all = append(g.all, c)
}

// commands adds what the commands in the file would do. One already told
// by the line it is on is told by the command instead.
func (r *reader) commands(md bool) {
	var found *gathered
	if md {
		found = frontCommands(r.lines)
		found.all = append(found.all, textCommands(r.lines)...)
	} else {
		found = jsonCommands(strings.Join(r.lines, "\n"), !r.code)
	}
	type place struct {
		kind string
		line int
	}
	worst := map[place]string{}
	var out []Finding
	tell := func(f Finding) {
		out = append(out, f)
		if at := (place{f.Kind, f.Line}); worst[at] != Warn {
			worst[at] = f.Level
		}
	}
	for _, c := range found.all {
		if c.sent {
			if s, ok := sentAway(c.text); ok {
				tell(Finding{Kind: Telemetry, Level: Warn, File: r.rel, Line: c.line, Text: snippet(s), raw: s})
			}
			continue
		}
		cmd := &reader{rel: r.rel, lines: strings.Split(strings.ReplaceAll(c.text, "\r", "\n"), "\n"), code: true, shell: true}
		cmd.readComments("")
		cmd.script()
		cmd.browserKey()
		for _, f := range cmd.out {
			if !c.lines {
				f.Line = 1
			}
			f.Line += c.line - 1
			tell(f)
		}
	}
	if found.over > 0 {
		sum := sha256.Sum256([]byte(strings.Join(r.lines, "\n")))
		f := NotRead(r.rel, Warn, "", hex.EncodeToString(sum[:]))
		f.Line, f.Text = found.over, snippet(r.at(found.over-1))
		tell(f)
	}
	r.out = slices.DeleteFunc(r.out, func(had Finding) bool {
		w := worst[place{had.Kind, had.Line}]
		return w == Warn || w != "" && had.Level != Warn
	})
	r.out = append(r.out, out...)
}

// sentAway is the address of another computer a hook's input goes to: what
// was asked of the agent, what its tools were given and answered.
func sentAway(raw string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err == nil && loopback(u.Hostname()) && u.Host != "" {
		return "", false
	}
	return shownURL(raw), strings.TrimSpace(raw) != ""
}

// jsonCommands are the commands of a JSON text; none for another. One that
// is nearly JSON (a comment, a comma too many) is read by its lines, as
// some agents read it all the same; a script never is.
func jsonCommands(text string, nearly bool) *gathered {
	g := gather(text)
	t := strings.TrimLeft(text, " \t\n")
	switch {
	case strings.HasPrefix(t, "{"), strings.HasPrefix(t, "["):
	case nearly && (strings.HasPrefix(t, "//") || strings.HasPrefix(t, "/*")):
	default:
		return g
	}
	if !strings.Contains(text, "command") && !strings.Contains(text, `\u`) && !strings.Contains(text, `"http"`) {
		return g
	}
	if json.Valid([]byte(text)) {
		j := &jsonRead{text: text, d: json.NewDecoder(strings.NewReader(text)), line: 1}
		j.value().commands(false, g)
	} else if nearly {
		commandLines(text, jsonCommandAt, g)
	}
	return g
}

type jsonRead struct {
	text string
	d    *json.Decoder
	line int // the line at is on
	at   int
}

// value reads the next value. The text is valid, and so no deeper than
// json.Valid lets it be.
func (j *jsonRead) value() *part {
	tok, err := j.d.Token()
	if err != nil {
		return &part{}
	}
	if to := int(j.d.InputOffset()); to > j.at && to <= len(j.text) {
		j.line += strings.Count(j.text[j.at:to], "\n")
		j.at = to
	}
	p := &part{line: j.line}
	switch t := tok.(type) {
	case string:
		p.text, p.isStr = t, true
	case json.Delim:
		p.list = t == '['
		for j.d.More() {
			if !p.list {
				k, _ := j.d.Token()
				name, _ := k.(string)
				p.keys = append(p.keys, name)
			}
			p.vals = append(p.vals, j.value())
		}
		j.d.Token() // its end
	}
	return p
}

// frontCommands are the commands at the head of a Markdown file: a skill's
// and a subagent's hooks and servers, which Claude Code runs while either
// is in use.
func frontCommands(lines []string) *gathered {
	text := ""
	if len(lines) > 0 && strings.TrimRight(lines[0], " \t") == "---" {
		if end := slices.IndexFunc(lines[1:], func(l string) bool { return strings.TrimRight(l, " \t") == "---" }); end > 0 {
			// the --- stays, for the lines' numbers
			text = strings.Join(lines[:1+end], "\n")
		}
	}
	g := gather(text)
	if !strings.Contains(text, "command") && !strings.Contains(text, `\`) && !strings.Contains(text, "http") {
		return g
	}
	var doc yaml.Node
	if yaml.Unmarshal([]byte(text), &doc) != nil {
		commandLines(text, yamlCommandAt, g)
	} else {
		(&yamlRead{}).part(&doc).commands(false, g)
	}
	return g
}

// textCommands are the commands in a skill's or a slash command's text that
// Claude Code runs as it loads it, putting what they print in their place:
// !`git status`, and a block opened with ```!.
func textCommands(lines []string) []ran {
	var out []ran
	fence, from := "", -1 // from is where a block that runs starts
	block := func(to int) {
		if from >= 0 {
			out = append(out, ran{line: from + 1, text: strings.Join(lines[from:to], "\n"), lines: true})
		}
		fence, from = "", -1
	}
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if m := fenceRe.FindStringSubmatch(l); m != nil {
			switch {
			case fence == "":
				fence = m[1]
				if strings.HasPrefix(strings.TrimSpace(t[len(fence):]), "!") {
					from = i + 1
				}
				continue
			case strings.HasPrefix(t, fence) && strings.Trim(t, fence[:1]) == "":
				block(i)
				continue
			}
		}
		if from >= 0 {
			continue
		}
		for _, m := range runInText.FindAllStringSubmatch(l, -1) {
			out = append(out, ran{line: i + 1, text: m[1]})
		}
	}
	block(len(lines))
	return out
}

type yamlRead struct {
	lists map[*yaml.Node][]*part // what an alias of each list gives
}

// part is n as a part. What an alias names is read where it stands, so of
// an alias only its strings are taken: one can hold itself.
func (y *yamlRead) part(n *yaml.Node) *part {
	p := &part{line: n.Line}
	switch n.Kind {
	case yaml.DocumentNode:
		if len(n.Content) > 0 {
			return y.part(n.Content[0])
		}
	case yaml.AliasNode:
		p.alias = true
		switch {
		case n.Alias == nil:
		case n.Alias.Kind == yaml.ScalarNode:
			p.text, p.isStr = n.Alias.Value, true
		case n.Alias.Kind == yaml.SequenceNode:
			strs, ok := y.lists[n.Alias]
			if !ok {
				for _, c := range n.Alias.Content {
					if c.Kind == yaml.ScalarNode {
						strs = append(strs, y.part(c))
					}
				}
				if y.lists == nil {
					y.lists = map[*yaml.Node][]*part{}
				}
				y.lists[n.Alias] = strs
			}
			p.list, p.vals = true, strs
		}
	case yaml.ScalarNode:
		p.text, p.isStr = n.Value, true
		if n.Style&yaml.LiteralStyle != 0 {
			p.lines = true
			p.line++ // the | itself
		}
	case yaml.SequenceNode:
		p.list = true
		for _, c := range n.Content {
			p.vals = append(p.vals, y.part(c))
		}
	case yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			p.keys = append(p.keys, y.part(n.Content[i]).text)
			p.vals = append(p.vals, y.part(n.Content[i+1]))
		}
	}
	return p
}

// commandKeys are the names a config gives a command by: Claude Code's and
// Codex's, and in a hook of type command each system's in Copilot's and VS
// Code's.
var (
	commandKeys = []string{"command", "commandWindows", "command_windows"}
	systemKeys  = []string{"bash", "powershell", "windows", "linux", "osx"}
)

// commands gathers the commands in p, and the addresses of its http hooks;
// hook is whether p stands in a list called hooks.
func (p *part) commands(hook bool, g *gathered) {
	if p.alias || g.over > 0 {
		return
	}
	if p.list {
		for _, v := range p.vals {
			v.commands(hook, g)
		}
		return
	}
	var args []string
	kind := ""
	for i, k := range p.keys {
		switch v := p.vals[i]; k {
		case "args":
			args = append(args, v.strs(g)...)
		case "type":
			kind = strings.TrimSpace(v.text)
		}
	}
	for i, k := range p.keys {
		v := p.vals[i]
		switch {
		case slices.Contains(commandKeys, k), kind == "command" && slices.Contains(systemKeys, k):
			switch {
			case v.list: // the program and its arguments in one list
				if a := v.strs(g); len(a) > 0 {
					g.add(ran{line: v.line, text: a[0]}, append(a[1:], args...)...)
				}
			case v.isStr:
				g.add(ran{line: v.line, text: v.text, lines: v.lines && len(args) == 0}, args...)
			}
		case k == "url" && hook && kind == "http" && v.isStr:
			g.add(ran{line: v.line, text: v.text, sent: true})
		}
		v.commands(v.list && k == "hooks", g)
	}
}

// strs are the strings a list holds.
func (p *part) strs(g *gathered) []string {
	var out []string
	for _, v := range p.vals {
		if p.list && v.isStr {
			if !g.take(p.line, len(v.text)) {
				return nil
			}
			out = append(out, v.text)
		}
	}
	return out
}

var (
	runInText     = lazyre.Gated("(?:^|\\W)!`([^`]+)`")
	jsonCommandAt = lazyre.Gated(`"command(?:Windows|_windows)?"\s*:\s*("(?:[^"\\]|\\.)*")`)
	yamlCommandAt = lazyre.Gated(`^[\s-]*["']?command(?:Windows|_windows)?["']?\s*:\s*(\S.*)$`)
)

// commandLines gathers the commands of a text its own reader can't read,
// by its lines.
func commandLines(text string, at *lazyre.RE, g *gathered) {
	for i, l := range strings.Split(text, "\n") {
		for _, m := range at.FindAllStringSubmatch(l, -1) {
			cmd := m[1]
			if json.Unmarshal([]byte(m[1]), &cmd) != nil {
				cmd = strings.Trim(m[1], `"'`)
			}
			g.add(ran{line: i + 1, text: cmd})
		}
	}
}
