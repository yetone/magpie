package library

// Claude Science's skills and MCP servers, as its daemon keeps them (the
// claude-science 0.1.72 bundle, read in the Linux build installed in WSL;
// "operon" inside). The daemon reads ~/.claude-science/config.toml (magpie
// starts it with no --config): its data_dir, ~/.claude-science unless
// set, and [paths], whose auth_dir is ~/.claude-science whatever data_dir
// says and whose local_mcp_root is <data_dir>/mcp unless set; a leading ~
// is the home folder (Qm). A config it can't parse stops the daemon
// ("Invalid config"), so magpie writes nothing there either.
//
// Skills: <org data>/skills, where <org data> is <data_dir>/orgs/<uuid>
// once <auth_dir>/active-org.json names an org_uuid, else data_dir itself
// (s7, HJ: any failure to read that file is no org). A folder there
// with a SKILL.md is a skill, one whose name starts with a dot isn't, nor
// one holding .plugin (KUr). A folder or a file that is a link is
// skipped, and one under the skill cache is refused outright ("is a
// symlink under the skill cache"), so Claude Science gets copies. The
// skills it ships carry a .catalog_stamp; one without is the user's
// draft. At each start it puts every skill it ships back, a draft by that
// name removed first, so the library's skill by such a name isn't given
// it (a .catalog_stamp folder there is reported, not set aside), and the
// ones it ships aren't offered to bring in.
//
// MCP: the servers it runs itself are local-mcp.json in local_mcp_root
// (LocalMcpStore), read again at each list:
//
//	{"servers": [{"name": "fs", "command": "npx", "args": […],
//	  "env": {…}, "description": …, "origin": "user"|"agent", …}]}
//
// stdio alone. Its remote servers ("custom connectors") are rows of its
// database, operon-cli.db, with their headers encrypted: nothing magpie
// writes, so a remote server, magpie's router among them, isn't given it.
// The file is parsed whole (zod): one entry with no command, or a file
// that isn't JSON, and it lists no server at all and refuses to write the
// file ("would wipe your configured servers"); magpie writes over neither.
// Its own add (upsert) takes a name of lowercase letters, digits and
// hyphens, none at either end, at most 64, with neither "anthropic" nor
// "claude" in it (fqe), environment names /^[A-Za-z_][A-Za-z0-9_]*$/, and
// refuses the names of the servers it ships; magpie keeps to the same.
// It writes the file as indented JSON through a temporary file, 0600 in a
// 0700 folder, every entry with its args and env, as magpie does. It runs
// an entry's command with env as written (iCn): no ${NAME} is expanded.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/lazyre"
)

// scienceMCP is the file Claude Science keeps the servers it runs in.
const scienceMCP = "local-mcp.json"

// scienceStamp is the file in each skill Claude Science ships (catalog
// stamp, $c in its bundle).
const scienceStamp = ".catalog_stamp"

var scienceOrg = lazyre.New(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// sciencePlaces is where Claude Science keeps its skills and the file of
// its servers, for the home folder h and its folder dir there, as magpie
// opens them. linux, for one in a WSL distro, opens a path the distro
// spells (an absolute path in its config.toml); nil on this machine.
func sciencePlaces(h, dir string, linux func(string) string) (skills, mcp string, err error) {
	var c struct {
		DataDir string `toml:"data_dir"`
		Paths   struct {
			AuthDir      string `toml:"auth_dir"`
			LocalMCPRoot string `toml:"local_mcp_root"`
		} `toml:"paths"`
	}
	raw, err := os.ReadFile(filepath.Join(dir, "config.toml"))
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return "", "", fmt.Errorf("Claude Science's config.toml can't be read: %w", err)
	default:
		if err := toml.Unmarshal(raw, &c); err != nil {
			return "", "", fmt.Errorf("Claude Science's config.toml can't be read: %w", err)
		}
	}
	// a path as Qm makes it: ~ is the home folder, the rest as written
	at := func(v, def string) (string, error) {
		v = strings.TrimSpace(v)
		switch {
		case v == "":
			return def, nil
		case v == "~" || strings.HasPrefix(v, "~/"):
			return filepath.Join(h, filepath.FromSlash(v[1:])), nil
		case linux != nil && strings.HasPrefix(v, "/"):
			return linux(v), nil
		case linux == nil && filepath.IsAbs(v):
			return filepath.Clean(v), nil
		}
		// relative to wherever the daemon was started
		return "", fmt.Errorf("Claude Science's config.toml has a relative path, %s, which magpie can't tell the place of", v)
	}
	data, err := at(c.DataDir, dir)
	if err != nil {
		return "", "", err
	}
	auth, err := at(c.Paths.AuthDir, dir)
	if err != nil {
		return "", "", err
	}
	root, err := at(c.Paths.LocalMCPRoot, filepath.Join(data, "mcp"))
	if err != nil {
		return "", "", err
	}
	org := data
	var a struct {
		Org any `json:"org_uuid"`
	}
	if b, err := os.ReadFile(filepath.Join(auth, "active-org.json")); err == nil && json.Unmarshal(b, &a) == nil {
		if u, ok := a.Org.(string); ok && scienceOrg.MatchString(u) {
			org = filepath.Join(data, "orgs", u)
		}
	}
	return filepath.Join(org, "skills"), filepath.Join(root, scienceMCP), nil
}

// scienceShipped is whether the skill folder p is one Claude Science
// ships, which it puts back at each start.
func scienceShipped(p string) bool {
	fi, err := os.Lstat(filepath.Join(p, scienceStamp))
	return err == nil && fi.Mode().IsRegular()
}

// scienceOwn is whether the folder p in Claude Science's skills isn't a
// skill of the user's to bring in: one it ships, or a plugin's.
func scienceOwn(p string) bool {
	if scienceShipped(p) {
		return true
	}
	_, err := os.Lstat(filepath.Join(p, ".plugin"))
	return err == nil
}

// isScience is whether a's id is Claude Science's, here or in a distro.
func isScience(id string) bool {
	base, _, _ := strings.Cut(id, "@")
	return base == "claude-science"
}

var (
	scienceName    = lazyre.New(`^[a-z0-9](?:[a-z0-9-]{0,62}[a-z0-9])?$`)
	scienceEnvName = lazyre.New(`^[A-Za-z_][A-Za-z0-9_]*$`)
	scienceDirName = lazyre.New(`(?i)^directory-[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
)

// scienceBuiltins are the servers Claude Science 0.1.72 ships (its
// featured servers ra, their aliases XSt, and iEe and wle): its own add
// refuses a local server by one of these names, which would take that
// server's place.
var scienceBuiltins = []string{
	"biomart", "pubmed", "clinical-trials", "chembl", "biorxiv", "variants", "clinical-genomics",
	"expression", "regulation", "protein-annotation", "rna", "structures-interactions", "omics-archives",
	"genes-ontologies", "drug-regulatory", "research-resources", "cancer-models", "chemistry",
	"human-genetics", "literature", "genomes", "cellguide", "zinc", "ketcher-chemistry",
	"cellxgene-explorer", "bio", "knowledgebase", "tooluniverse", "cms-coverage", "npi-registry", "icd-10-codes",
}

// errScienceRemote: Claude Science keeps a remote server in its database.
var errScienceRemote = errors.New("Claude Science runs only a server it starts as a command: its remote ones are kept in its own database, which magpie doesn't write")

// scienceTakes says why Claude Science's own add would refuse s, or nil.
func scienceTakes(s *Server) error {
	if s.Remote() {
		return errScienceRemote
	}
	if n := s.Name; n != "" {
		switch {
		case !scienceName.MatchString(n):
			return errors.New("Claude Science takes a server name of at most 64 lowercase letters, digits and hyphens, with no hyphen at either end")
		case strings.Contains(n, "anthropic") || strings.Contains(n, "claude"):
			return errors.New(`Claude Science takes no server name with "anthropic" or "claude" in it`)
		case scienceDirName.MatchString(n):
			return errors.New("Claude Science keeps a name of the form directory-<uuid> for its own connectors")
		case slices.Contains(scienceBuiltins, n):
			return fmt.Errorf("Claude Science has a server called %s of its own: give the library's another name to give it to Claude Science", n)
		}
	}
	for k := range s.Env {
		if !scienceEnvName.MatchString(k) {
			return fmt.Errorf("Claude Science takes an environment variable named with letters, digits and _ alone, not starting with a digit: %q isn't", k)
		}
	}
	return nil
}

// scienceDoc is local-mcp.json: its servers in their order, each as
// written, and the rest of the file.
type scienceDoc struct {
	servers []json.RawMessage
	rest    map[string]json.RawMessage
}

func (d *scienceDoc) names() []string {
	out := make([]string, len(d.servers))
	for i, raw := range d.servers {
		var v struct {
			Name string `json:"name"`
		}
		json.Unmarshal(raw, &v)
		out[i] = v.Name
	}
	return out
}

// scienceRead is the file at path; none is no servers. One Claude Science
// can't parse is one it neither reads nor writes, nor does magpie.
func scienceRead(path string) (*scienceDoc, error) {
	d := &scienceDoc{rest: map[string]json.RawMessage{}}
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return d, nil
	}
	if err != nil {
		return nil, err
	}
	raw = edit.TrimBOM(raw)
	if len(bytes.TrimSpace(raw)) == 0 {
		return d, nil
	}
	bad := func(err error) error {
		return fmt.Errorf("%s isn't a file Claude Science can read, so it lists none of its servers and magpie leaves it as it is: %w", path, err)
	}
	if err := json.Unmarshal(raw, &d.rest); err != nil {
		return nil, bad(err)
	}
	if s := d.rest["servers"]; len(s) > 0 && string(s) != "null" {
		var es []map[string]any
		if err := json.Unmarshal(s, &d.servers); err != nil {
			return nil, bad(err)
		}
		if err := json.Unmarshal(s, &es); err != nil {
			return nil, bad(err)
		}
		// as its schema checks each entry (sCn)
		for i, e := range es {
			if err := scienceEntryOK(e); err != nil {
				return nil, bad(fmt.Errorf("servers[%d]: %w", i, err))
			}
		}
	}
	delete(d.rest, "servers")
	return d, nil
}

// scienceEntryOK says what Claude Science's schema refuses in an entry:
// a name and a command that are strings, the command not empty, args
// strings and env's values strings, either left out.
func scienceEntryOK(e map[string]any) error {
	if e == nil {
		return errors.New("not an object")
	}
	if _, ok := e["name"].(string); !ok {
		return errors.New("no name")
	}
	if c, ok := e["command"].(string); !ok || c == "" {
		return errors.New("no command")
	}
	if a, ok := e["args"]; ok {
		l, ok := a.([]any)
		if !ok {
			return errors.New("args isn't a list")
		}
		for _, v := range l {
			if _, ok := v.(string); !ok {
				return errors.New("args has a value that isn't text")
			}
		}
	}
	if v, ok := e["env"]; ok {
		m, ok := v.(map[string]any)
		if !ok {
			return errors.New("env isn't an object")
		}
		for _, x := range m {
			if _, ok := x.(string); !ok {
				return errors.New("env has a value that isn't text")
			}
		}
	}
	return nil
}

// write saves d at path as Claude Science saves it: indented JSON, the
// file its owner's alone, in a folder its owner's alone.
func (d *scienceDoc) write(path string) error {
	o := ordered{{"servers", d.servers}}
	if d.servers == nil {
		o[0].v = []json.RawMessage{}
	}
	for _, k := range slices.Sorted(func(yield func(string) bool) {
		for k := range d.rest {
			if !yield(k) {
				return
			}
		}
	}) {
		o = append(o, kv{k, d.rest[k]})
	}
	b, err := json.MarshalIndent(o, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	_, statErr := os.Stat(path)
	if err := edit.WriteAtomic(path, append(b, '\n')); err != nil {
		return err
	}
	if errors.Is(statErr, fs.ErrNotExist) {
		return os.Chmod(path, 0o600)
	}
	return nil
}

// scienceEntries is each server of the file by its name: the first by a
// name, as Claude Science finds one (get).
func scienceEntries(path string) (map[string]map[string]any, error) {
	d, err := scienceRead(path)
	if err != nil {
		return nil, err
	}
	out := map[string]map[string]any{}
	for i, n := range d.names() {
		if n == "" || out[n] != nil {
			continue
		}
		var m map[string]any
		if json.Unmarshal(d.servers[i], &m) == nil && m != nil {
			out[n] = m
		}
	}
	return out, nil
}

// sciencePut writes the server o as name's, in place of the one by that
// name or after the others.
func sciencePut(path, name string, o ordered) error {
	d, err := scienceRead(path)
	if err != nil {
		return err
	}
	entry := append(ordered{{"name", name}}, slices.DeleteFunc(slices.Clone(o), func(e kv) bool { return e.k == "name" })...)
	b, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	if i := slices.Index(d.names(), name); i >= 0 {
		d.servers[i] = b
	} else {
		d.servers = append(d.servers, b)
	}
	return d.write(path)
}

// scienceDel takes every server by that name out, as Claude Science's
// own remove does.
func scienceDel(path, name string) error {
	d, err := scienceRead(path)
	if err != nil {
		return err
	}
	names := d.names()
	if !slices.Contains(names, name) {
		return nil
	}
	var kept []json.RawMessage
	for i, n := range names {
		if n != name {
			kept = append(kept, d.servers[i])
		}
	}
	d.servers = kept
	return d.write(path)
}
