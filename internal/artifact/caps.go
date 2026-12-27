package artifact

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/uncpath"
)

// Capabilities (docs/subsystems/artifacts.md, "Page runtime"): what a page
// may do beyond static HTML, declared at publish as Claude's Artifact tool
// declares them (`capabilities: {db: {}, user: {}}`), so a page written
// for a Claude artifact runs here as written. A version keeps the
// declaration it was published with: a publish that leaves it out carries
// the one before forward, an empty object clears it, and any other object
// is the whole set.

// RuntimeContract is the Claude artifact runtime contract version this
// magpie implements.
const RuntimeContract = "0.2.110"

// Capability names as Claude's runtime contract 0.2.110 has them. Those in
// ServedCaps are what this magpie serves; the rest are kept as declared and
// resolve null on the page, as an unserved capability does on claude.ai.
var capabilityNames = []string{
	"artifact", "assets", "call", "camera", "comments", "db", "desktop",
	"dictation", "downloads", "embed", "endpoints", "files", "geolocation",
	"mcp", "microphone", "midi", "motion", "network", "notifications",
	"paste", "reads", "room", "sample", "screenshare", "self", "server",
	"session", "speech", "trace", "tts", "ui", "user",
}

// DeviceCaps are the browser device permission capabilities: declared in
// capabilities and governed through permissions + iframe allow delegation
// rather than returning a claude.use() namespace object.
var DeviceCaps = []string{"camera", "geolocation", "microphone", "midi", "motion", "screenshare", "speech"}

// ServedCaps are the capabilities the page runtime gives a page that declares
// them; permissions is built in and never declared. self is artifact's
// former name, and resolves the same namespace.
var ServedCaps = []string{
	"artifact", "assets", "call", "camera", "comments", "db", "desktop",
	"dictation", "downloads", "embed", "endpoints", "files", "geolocation",
	"mcp", "microphone", "midi", "motion", "network", "paste", "reads",
	"room", "sample", "screenshare", "self", "server", "session", "speech",
	"trace", "tts", "ui", "user",
}

// Capabilities is a version's declaration, by name.
type Capabilities map[string]json.RawMessage

// Has is whether the declaration names capability name.
func (c Capabilities) Has(name string) bool { _, ok := c[name]; return ok }

// ParseCapabilities reads a declaration as a publish gives it: nil for
// none given (the one before is kept), an empty map for {} (cleared).
func ParseCapabilities(raw json.RawMessage) (Capabilities, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, errors.New("capabilities is an object of capability names, e.g. {\"db\": {}, \"user\": {}}")
	}
	c := Capabilities{}
	names := make([]string, 0, len(m))
	for k := range m {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, name := range names {
		v := bytes.TrimSpace(m[name])
		if name == "permissions" {
			return nil, errors.New("permissions is built in: call it on the page, never declare it")
		}
		if !slices.Contains(capabilityNames, name) {
			return nil, fmt.Errorf("%q isn't a capability; they are %s", name, strings.Join(capabilityNames, ", "))
		}
		// downloads is declared as true; the rest as an object
		if string(v) == "true" || string(v) == "null" || len(v) == 0 {
			v = json.RawMessage("{}")
		}
		if v[0] != '{' {
			return nil, fmt.Errorf("capability %s is declared as an object, e.g. {\"%s\": {}}", name, name)
		}
		c[name] = append(json.RawMessage(nil), v...)
	}
	if v, ok := c["db"]; ok {
		if _, err := ParseDBConfig(v); err != nil {
			return nil, fmt.Errorf("capability db: %w", err)
		}
	}
	if v, ok := c["user"]; ok {
		if _, err := ParseUserConfig(v); err != nil {
			return nil, fmt.Errorf("capability user: %w", err)
		}
	}
	if v, ok := c["assets"]; ok {
		if _, err := ParseAssetsConfig(v); err != nil {
			return nil, fmt.Errorf("capability assets: %w", err)
		}
	}
	if v, ok := c["comments"]; ok {
		if _, err := ParseCommentsConfig(v); err != nil {
			return nil, fmt.Errorf("capability comments: %w", err)
		}
	}
	if v, ok := c["sample"]; ok {
		if _, err := ParseSampleConfig(v); err != nil {
			return nil, fmt.Errorf("capability sample: %w", err)
		}
	}
	if v, ok := c["mcp"]; ok {
		if _, err := ParseMCPConfig(v); err != nil {
			return nil, fmt.Errorf("capability mcp: %w", err)
		}
	}
	if v, ok := c["files"]; ok {
		if _, err := ParseFilesConfig(v); err != nil {
			return nil, fmt.Errorf("capability files: %w", err)
		}
	}
	if v, ok := c["room"]; ok {
		if _, err := ParseRoomConfig(v); err != nil {
			return nil, fmt.Errorf("capability room: %w", err)
		}
	}
	if v, ok := c["network"]; ok {
		if _, err := ParseNetworkConfig(v); err != nil {
			return nil, fmt.Errorf("capability network: %w", err)
		}
	}
	if v, ok := c["reads"]; ok {
		if _, err := ParseReadsConfig(v); err != nil {
			return nil, fmt.Errorf("capability reads: %w", err)
		}
	}
	if v, ok := c["embed"]; ok {
		if _, err := ParseEmbedConfig(v); err != nil {
			return nil, fmt.Errorf("capability embed: %w", err)
		}
	}
	if v, ok := c["ui"]; ok {
		if _, err := ParseUIConfig(v); err != nil {
			return nil, fmt.Errorf("capability ui: %w", err)
		}
	}
	if v, ok := c["session"]; ok {
		if _, err := ParseSessionConfig(v); err != nil {
			return nil, fmt.Errorf("capability session: %w", err)
		}
	}
	if v, ok := c["endpoints"]; ok {
		if _, err := ParseEndpointsConfig(v); err != nil {
			return nil, fmt.Errorf("capability endpoints: %w", err)
		}
	}
	if v, ok := c["server"]; ok {
		if _, err := ParseServerConfig(v); err != nil {
			return nil, fmt.Errorf("capability server: %w", err)
		}
	}
	if v, ok := c["call"]; ok {
		if _, err := ParseCallConfig(v); err != nil {
			return nil, fmt.Errorf("capability call: %w", err)
		}
	}
	if v, ok := c["desktop"]; ok {
		if _, err := ParseDesktopConfig(v); err != nil {
			return nil, fmt.Errorf("capability desktop: %w", err)
		}
	}
	for _, name := range []string{"artifact", "self"} {
		if v, ok := c[name]; ok {
			if _, err := ParseArtifactConfig(v); err != nil {
				return nil, fmt.Errorf("capability %s: %w", name, err)
			}
		}
	}
	return c, nil
}

// UserConfig is the user capability's declaration.
type UserConfig struct {
	Scopes []string `json:"scopes,omitempty"`
}

// ParseUserConfig reads the user capability's declaration.
func ParseUserConfig(raw json.RawMessage) (*UserConfig, error) {
	u := &UserConfig{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, u); err != nil {
			return nil, errors.New("it is {} or {\"scopes\": [\"profile\", \"email\"]}")
		}
	}
	for _, s := range u.Scopes {
		if s != "profile" && s != "email" {
			return nil, fmt.Errorf("scope %q isn't one: they are profile and email", s)
		}
	}
	return u, nil
}

// AssetsConfig is the assets capability's declaration: upload "interact"
// lets people who can't edit upload too, on claude.ai; here the page's
// one viewer is its owner, who always may.
type AssetsConfig struct {
	Upload string `json:"upload,omitempty"`
}

// ParseAssetsConfig reads the assets capability's declaration.
func ParseAssetsConfig(raw json.RawMessage) (*AssetsConfig, error) {
	a := &AssetsConfig{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, a); err != nil {
			return nil, errors.New("it is {} or {\"upload\": \"interact\"}")
		}
	}
	if a.Upload != "" && a.Upload != "admin" && a.Upload != "interact" {
		return nil, fmt.Errorf("upload is \"interact\" or \"admin\", not %q", a.Upload)
	}
	return a, nil
}

// ArtifactConfig is the artifact capability's declaration (and self's,
// its former name): {publish: false} keeps the page from saving itself,
// {search: true} lets the page search artifacts, and kind names special
// document kinds (e.g. "live_doc").
type ArtifactConfig struct {
	Publish *bool  `json:"publish,omitempty"`
	Search  bool   `json:"search,omitempty"`
	Kind    string `json:"kind,omitempty"`
}

// ParseArtifactConfig reads the artifact capability's declaration.
func ParseArtifactConfig(raw json.RawMessage) (*ArtifactConfig, error) {
	a := &ArtifactConfig{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, a); err != nil {
			return nil, errors.New("it is {}, {\"publish\": false}, or {\"search\": true}")
		}
	}
	if len(a.Kind) > 64 || strings.ContainsFunc(a.Kind, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return nil, errors.New("kind is a short plain name")
	}
	return a, nil
}

// ArtifactSearch is whether the version's page declares artifact (or self)
// with search: true.
func (c Capabilities) ArtifactSearch() bool {
	for _, name := range []string{"artifact", "self"} {
		raw, ok := c[name]
		if !ok {
			continue
		}
		if a, err := ParseArtifactConfig(raw); err == nil && a.Search {
			return true
		}
	}
	return false
}

// CommentsConfig is the comments capability's declaration:
// composer_only grants only openComposer and anchorFor, which write
// nothing; customAnchors adds customAnchors().
type CommentsConfig struct {
	ComposerOnly  bool `json:"composer_only,omitempty"`
	CustomAnchors bool `json:"customAnchors,omitempty"`
}

// ParseCommentsConfig reads the comments capability's declaration.
func ParseCommentsConfig(raw json.RawMessage) (*CommentsConfig, error) {
	c := &CommentsConfig{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, c); err != nil {
			return nil, errors.New("it is {}, {\"composer_only\": true} or {\"customAnchors\": true}")
		}
	}
	return c, nil
}

// CommentsComposerOnly is whether the version's page declares comments
// as composer_only: it opens the composer and writes nothing.
func CommentsComposerOnly(c Capabilities) bool {
	raw, ok := c["comments"]
	if !ok {
		return false
	}
	cc, err := ParseCommentsConfig(raw)
	return err != nil || cc.ComposerOnly
}

// CommentsCustomAnchors is whether the version's page declares comments
// with customAnchors: it places the pins itself, and may stop an agent's
// run on a thread (stopClaude).
func CommentsCustomAnchors(c Capabilities) bool {
	raw, ok := c["comments"]
	if !ok {
		return false
	}
	cc, err := ParseCommentsConfig(raw)
	return err == nil && cc.CustomAnchors
}

// SampleConfig is the sample capability's declaration: {images: true}
// lets the page send images with its calls; {webSearch: true} or
// {webSearch: {maxSearches: N}} lets the page ask the model to search the web;
// {shared: true} opts into cloud AI sampling when shared on usemagpie.ai.
type SampleConfig struct {
	Images      bool            `json:"images,omitempty"`
	WebSearch   json.RawMessage `json:"webSearch,omitempty"`
	Shared      bool            `json:"shared,omitempty"`
	maxSearches int             // parsed from WebSearch (0 when disabled)
}

const (
	sampleWebSearchDefault = 5
	sampleWebSearchMax     = 20
)

// RoomConfig is the room capability's declaration: the event topics
// opened below Editors (admin), each to "interact" or "admin", and
// followView: true to expose room.follow(). Presence is anyone's in the room.
type RoomConfig struct {
	Topics     map[string]string `json:"topics,omitempty"`
	FollowView bool              `json:"followView,omitempty"`
}

var (
	roomTopicRe = lazyre.New(`^[a-z][a-z0-9_.-]{0,47}$`)
	roomLevels  = []string{"interact", "admin", "owner"}
)

// ParseRoomConfig reads the room capability's declaration.
func ParseRoomConfig(raw json.RawMessage) (*RoomConfig, error) {
	c := &RoomConfig{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, c); err != nil {
			return nil, errors.New(`it is {} or {"topics": {"move": "interact"}}`)
		}
	}
	if len(c.Topics) > 64 {
		return nil, errors.New("it opens 64 topics at most")
	}
	for t, lvl := range c.Topics {
		if !roomTopicRe.MatchString(t) {
			return nil, fmt.Errorf("topic %q: a topic is ^[a-z][a-z0-9_.-]{0,47}$", t)
		}
		if !slices.Contains(roomLevels, lvl) {
			return nil, fmt.Errorf("topic %s: its level is \"interact\" or \"admin\", never %q (Viewers don't send)", t, lvl)
		}
	}
	return c, nil
}

// ParseSampleConfig reads the sample capability's declaration.
func ParseSampleConfig(raw json.RawMessage) (*SampleConfig, error) {
	c := &SampleConfig{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, c); err != nil {
			return nil, errors.New("it is {}, {\"images\": true}, or {\"webSearch\": true}")
		}
	}
	if ws := bytes.TrimSpace(c.WebSearch); len(ws) > 0 && string(ws) != "null" && string(ws) != "false" {
		if string(ws) == "true" {
			c.maxSearches = sampleWebSearchDefault
		} else {
			var obj struct {
				MaxSearches *int `json:"maxSearches"`
			}
			if ws[0] != '{' || json.Unmarshal(ws, &obj) != nil {
				return nil, errors.New("webSearch is true, false, or {\"maxSearches\": 1..20}")
			}
			n := sampleWebSearchDefault
			if obj.MaxSearches != nil {
				n = *obj.MaxSearches
				if n < 1 || n > sampleWebSearchMax {
					return nil, fmt.Errorf("webSearch.maxSearches is 1 to %d, not %d", sampleWebSearchMax, n)
				}
			}
			c.maxSearches = n
		}
	}
	return c, nil
}

// SampleImages is whether the version's page may send images with its
// sample calls.
func (c Capabilities) SampleImages() bool {
	raw, ok := c["sample"]
	if !ok {
		return false
	}
	s, err := ParseSampleConfig(raw)
	return err == nil && s.Images
}

// SampleWebSearch reports whether the version's page may enable webSearch on
// sample calls, and the maximum searches allowed per call.
func (c Capabilities) SampleWebSearch() (bool, int) {
	raw, ok := c["sample"]
	if !ok {
		return false, 0
	}
	s, err := ParseSampleConfig(raw)
	if err != nil || s.maxSearches <= 0 {
		return false, 0
	}
	return true, s.maxSearches
}

// MCPConfig is the mcp capability's declaration: the manifest of the
// servers, and each one's tools, the page may call. A server is a
// Library MCP server's name, host:<name> for one on this computer, or an
// artifact-backed server (kind: "artifact" or listed in artifactServers)
// exposing another artifact's OpenAPI endpoints as MCP tools.
type MCPConfig struct {
	Servers         []MCPServerDecl `json:"servers"`
	ArtifactServers []MCPServerDecl `json:"artifactServers,omitempty"`
}

// MCPServerDecl is one server of the mcp manifest.
type MCPServerDecl struct {
	Server   string   `json:"server"`
	Kind     string   `json:"kind,omitempty"`     // "" | "connector" | "artifact"
	Artifact string   `json:"artifact,omitempty"` // target artifact id when Kind == "artifact"
	Tools    []string `json:"tools"`
	// Resources and Prompts: the page reads all of the server's resources,
	// or gets all of its prompts. A manifest doesn't pick among them, so
	// it says that it reads them, and the viewer is asked in those words.
	Resources bool `json:"resources,omitempty"`
	Prompts   bool `json:"prompts,omitempty"`
}

const (
	mcpMostServers = 32
	mcpMostTools   = 128
)

func mcpToolName(t string) bool {
	if len(t) == 0 || len(t) > 128 {
		return false
	}
	for _, r := range t {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '.' || r == '-') {
			return false
		}
	}
	return true
}

// ParseMCPConfig reads the mcp capability's declaration.
func ParseMCPConfig(raw json.RawMessage) (*MCPConfig, error) {
	c := &MCPConfig{}
	shape := errors.New(`it is {"servers": [{"server": "<name>", "tools": ["<tool>", ...], "resources": <true to read its resources>, "prompts": <true to get its prompts>}]}`)
	if len(raw) == 0 || json.Unmarshal(raw, c) != nil {
		return nil, shape
	}
	total := len(c.Servers) + len(c.ArtifactServers)
	if total == 0 || total > mcpMostServers {
		return nil, fmt.Errorf("servers lists 1 to %d servers: %w", mcpMostServers, shape)
	}
	seen := map[string]bool{}
	checkList := func(list []MCPServerDecl, defaultKind string) error {
		for i := range list {
			s := &list[i]
			if s.Kind == "" {
				s.Kind = defaultKind
			}
			if s.Kind != "" && s.Kind != "connector" && s.Kind != "artifact" {
				return fmt.Errorf("server %q: kind must be connector or artifact", s.Server)
			}
			if s.Server == "" || len(s.Server) > 200 || strings.ContainsFunc(s.Server, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
				return fmt.Errorf("server %q isn't a server's name", s.Server)
			}
			if s.Kind == "artifact" {
				target := s.Artifact
				if target == "" {
					target = s.Server
				}
				if !ValidID(target) {
					return fmt.Errorf("artifact server %q must specify a valid target artifact id", s.Server)
				}
				s.Artifact = target
				if s.Resources || s.Prompts {
					return fmt.Errorf("artifact server %q has tools only, no resources or prompts", s.Server)
				}
			}
			if seen[s.Server] {
				return fmt.Errorf("server %q is listed twice", s.Server)
			}
			seen[s.Server] = true
			if len(s.Tools) == 0 && !s.Resources && !s.Prompts || len(s.Tools) > mcpMostTools {
				return fmt.Errorf("server %q lists 1 to %d tools", s.Server, mcpMostTools)
			}
			if s.Tools == nil {
				s.Tools = []string{}
			}
			tools := map[string]bool{}
			for _, t := range s.Tools {
				if !mcpToolName(t) {
					return fmt.Errorf("server %q: %q isn't a tool's name", s.Server, t)
				}
				if tools[t] {
					return fmt.Errorf("server %q lists tool %q twice", s.Server, t)
				}
				tools[t] = true
			}
		}
		return nil
	}
	if err := checkList(c.Servers, ""); err != nil {
		return nil, err
	}
	if err := checkList(c.ArtifactServers, "artifact"); err != nil {
		return nil, err
	}
	return c, nil
}

// AllServers returns connector servers followed by artifact-backed servers.
func (c *MCPConfig) AllServers() []MCPServerDecl {
	if c == nil {
		return nil
	}
	out := make([]MCPServerDecl, 0, len(c.Servers)+len(c.ArtifactServers))
	out = append(out, c.Servers...)
	out = append(out, c.ArtifactServers...)
	return out
}

// ServerDecl returns the manifest declaration for server, or nil.
func (c *MCPConfig) ServerDecl(server string) *MCPServerDecl {
	if c == nil {
		return nil
	}
	for i := range c.Servers {
		if c.Servers[i].Server == server {
			return &c.Servers[i]
		}
	}
	for i := range c.ArtifactServers {
		if c.ArtifactServers[i].Server == server {
			return &c.ArtifactServers[i]
		}
	}
	return nil
}

// Tools is the manifest's tools of server, nil if it isn't listed.
func (c *MCPConfig) Tools(server string) []string {
	if d := c.ServerDecl(server); d != nil {
		return d.Tools
	}
	return nil
}

// Allows is whether the manifest lists tool of server.
func (c *MCPConfig) Allows(server, tool string) bool {
	return slices.Contains(c.Tools(server), tool)
}

// MCP is the version's mcp manifest, nil if it declares none.
func (c Capabilities) MCP() *MCPConfig {
	raw, ok := c["mcp"]
	if !ok {
		return nil
	}
	m, err := ParseMCPConfig(raw)
	if err != nil {
		return nil
	}
	return m
}

// NetworkConfig is the network capability's declaration: the external
// origins the page declares it reaches (disclosed in Permissions).
type NetworkConfig struct {
	Origins []string `json:"origins,omitempty"`
}

const networkMostOrigins = 32

// ParseNetworkConfig reads and validates the network capability's declaration.
func ParseNetworkConfig(raw json.RawMessage) (*NetworkConfig, error) {
	c := &NetworkConfig{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, c); err != nil {
			return nil, errors.New(`it is {} or {"origins": ["https://api.example.com"]}`)
		}
	}
	if len(c.Origins) > networkMostOrigins {
		return nil, fmt.Errorf("origins lists at most %d origins", networkMostOrigins)
	}
	seen := map[string]bool{}
	norm := make([]string, 0, len(c.Origins))
	for _, rawOrigin := range c.Origins {
		u, err := url.Parse(strings.TrimSpace(rawOrigin))
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
			return nil, fmt.Errorf("origin %q must be an http or https origin without a path or query", rawOrigin)
		}
		o := strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host)
		if !seen[o] {
			seen[o] = true
			norm = append(norm, o)
		}
	}
	c.Origins = norm
	return c, nil
}

// ReadsConfig is the reads capability's declaration: read-only access to
// other local artifacts' db stores, addressed by declared aliases.
type ReadsConfig struct {
	Aliases []string          `json:"aliases,omitempty"`
	Sources map[string]string `json:"sources,omitempty"`
}

const readsMostAliases = 32

var (
	readsAliasRe    = lazyre.New(`^[A-Za-z0-9_-]{1,64}$`)
	readsRefExtract = lazyre.New(`(?:^|/a/)([a-z2-7]{26})(?:@\d+)?(?:/|$)`)
)

// ParseReadsConfig reads and validates the reads capability's declaration.
func ParseReadsConfig(raw json.RawMessage) (*ReadsConfig, error) {
	c := &ReadsConfig{}
	if len(raw) > 0 {
		var obj struct {
			Aliases []string        `json:"aliases"`
			Sources json.RawMessage `json:"sources"`
		}
		if err := json.Unmarshal(raw, &obj); err != nil {
			return nil, errors.New(`it is {} or {"sources": {"alias": "<artifact-id>"}}`)
		}
		c.Aliases = obj.Aliases
		if s := bytes.TrimSpace(obj.Sources); len(s) > 0 && string(s) != "null" {
			c.Sources = map[string]string{}
			if s[0] == '{' {
				if err := json.Unmarshal(s, &c.Sources); err != nil {
					return nil, errors.New(`sources is an object mapping alias to artifact id/URL`)
				}
			} else if s[0] == '[' {
				var list []struct {
					Alias    string `json:"alias"`
					Artifact string `json:"artifact"`
					ID       string `json:"id"`
				}
				if err := json.Unmarshal(s, &list); err != nil {
					return nil, errors.New(`sources is an object {alias: id} or array [{alias, artifact}]`)
				}
				for _, item := range list {
					ref := item.Artifact
					if ref == "" {
						ref = item.ID
					}
					c.Sources[item.Alias] = ref
				}
			} else {
				return nil, errors.New(`sources is an object {alias: id} or array [{alias, artifact}]`)
			}
		}
	}
	seen := map[string]bool{}
	var aliases []string
	addAlias := func(a string) error {
		if !readsAliasRe.MatchString(a) {
			return fmt.Errorf("alias %q must match ^[A-Za-z0-9_-]{1,64}$", a)
		}
		if !seen[a] {
			seen[a] = true
			aliases = append(aliases, a)
		}
		return nil
	}
	for _, a := range c.Aliases {
		if err := addAlias(a); err != nil {
			return nil, err
		}
	}
	for a := range c.Sources {
		if err := addAlias(a); err != nil {
			return nil, err
		}
	}
	sort.Strings(aliases)
	if len(aliases) > readsMostAliases {
		return nil, fmt.Errorf("reads declares at most %d aliases", readsMostAliases)
	}
	c.Aliases = aliases
	return c, nil
}

// Resolve returns the target artifact ID for a declared reads alias, or "".
func (c *ReadsConfig) Resolve(alias string) string {
	if c == nil || !slices.Contains(c.Aliases, alias) {
		return ""
	}
	ref := strings.TrimSpace(c.Sources[alias])
	if ref == "" {
		ref = alias
	}
	if m := readsRefExtract.FindStringSubmatch(ref); m != nil {
		return m[1]
	}
	return ""
}

// Reads returns the parsed reads config for c, or nil.
func (c Capabilities) Reads() *ReadsConfig {
	raw, ok := c["reads"]
	if !ok {
		return nil
	}
	rc, err := ParseReadsConfig(raw)
	if err != nil {
		return nil
	}
	return rc
}

// EmbedPin is one pinned component in the embed capability declaration.
type EmbedPin struct {
	UUID   string `json:"uuid,omitempty"`
	ID     string `json:"id,omitempty"`
	Path   string `json:"path"`
	Module bool   `json:"module,omitempty"`
}

// EmbedConfig is the embed capability's declaration.
type EmbedConfig struct {
	Pins   []EmbedPin      `json:"pins,omitempty"`
	Frames bool            `json:"frames,omitempty"`
	Child  json.RawMessage `json:"child,omitempty"`
}

const embedMostPins = 32

// ParseEmbedConfig reads and validates the embed capability's declaration.
func ParseEmbedConfig(raw json.RawMessage) (*EmbedConfig, error) {
	c := &EmbedConfig{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, c); err != nil {
			return nil, errors.New(`it is {}, {"frames": true}, or {"pins": [{"uuid": "...", "path": "_dep/0/"}]}`)
		}
	}
	if len(c.Pins) > embedMostPins {
		return nil, fmt.Errorf("embed lists at most %d pins", embedMostPins)
	}
	for i, p := range c.Pins {
		if p.UUID == "" && p.ID == "" {
			return nil, fmt.Errorf("pin %d needs a uuid or id", i)
		}
		if p.Path == "" || strings.Contains(p.Path, "..") || strings.HasPrefix(p.Path, "/") || strings.ContainsRune(p.Path, '\\') {
			return nil, fmt.Errorf("pin %d has an invalid relative path %q", i, p.Path)
		}
	}
	return c, nil
}

// UIConfig is the ui capability's declaration.
type UIConfig struct {
	Composer bool `json:"composer,omitempty"`
}

// ParseUIConfig reads the ui capability's declaration.
func ParseUIConfig(raw json.RawMessage) (*UIConfig, error) {
	c := &UIConfig{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, c); err != nil {
			return nil, errors.New(`it is {} or {"composer": true}`)
		}
	}
	return c, nil
}

// SessionConfig is the session capability's declaration.
type SessionConfig struct {
	Model  string `json:"model,omitempty"`
	System string `json:"system,omitempty"`
}

// ParseSessionConfig reads the session capability's declaration.
func ParseSessionConfig(raw json.RawMessage) (*SessionConfig, error) {
	c := &SessionConfig{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, c); err != nil {
			return nil, errors.New(`it is {} or {"system": "..."}`)
		}
	}
	if len(c.Model) > 200 || len(c.System) > 16384 {
		return nil, errors.New("session model/system exceeds length limit")
	}
	return c, nil
}

// FilesConfig is the files capability's declaration. Claude's project is
// a Claude Code project's id; here it is a folder on this computer, given
// as an absolute path, and anything else (Claude's "chan_..." among them)
// is the folder the publishing agent worked in.
type FilesConfig struct {
	Project string `json:"project,omitempty"`
}

// ParseFilesConfig reads the files capability's declaration.
func ParseFilesConfig(raw json.RawMessage) (*FilesConfig, error) {
	c := &FilesConfig{}
	if len(raw) == 0 || json.Unmarshal(raw, c) != nil {
		return nil, errors.New(`it is {} for the folder the agent works in, or {"project": "<absolute folder>"}`)
	}
	if len(c.Project) > 4096 || strings.ContainsRune(c.Project, 0) {
		return nil, errors.New("project isn't a folder's path")
	}
	return c, nil
}

// FilesDir is the folder a version declaring files reads: its project
// when that is an absolute path, else cwd, the folder the publishing
// agent worked in. It is refused when there is none, when it is a disk's
// root or the home folder or holds it, and when it isn't a folder.
func FilesDir(c Capabilities, cwd string) (string, error) {
	raw, ok := c["files"]
	if !ok {
		return "", nil
	}
	fc, err := ParseFilesConfig(raw)
	if err != nil {
		return "", err
	}
	dir := fc.Project
	if !filepath.IsAbs(dir) {
		dir = cwd
	}
	if dir == "" || !filepath.IsAbs(dir) {
		return "", errors.New(`files reads the folder the agent works in, and magpie wasn't told yours: declare {"files": {"project": "<absolute folder>"}}`)
	}
	// a folder the version names, not the agent's own: looking at one on a
	// stranger's computer signs the user in there on Windows
	if why := uncpath.Refusal(dir); why != "" && uncpath.Elsewhere(dir, cwd) {
		return "", errors.New("magpie " + why)
	}
	dir = filepath.Clean(dir)
	fi, err := os.Stat(dir)
	if err != nil || !fi.IsDir() {
		return "", fmt.Errorf("%s isn't a folder on this computer", dir)
	}
	if filesTooWide(fi) {
		return "", fmt.Errorf("files reads one project's folder, not %s: name the project's own folder", dir)
	}
	return dir, nil
}

// filesTooWide is whether the folder is a disk's root, or the home folder
// or one that holds it: more than one project's files. It compares the
// folders themselves, so another spelling (a symlink, /USERS on a disk
// that ignores case) is caught too, and a home folder it can't find
// leaves every folder too wide.
func filesTooWide(dir os.FileInfo) bool {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return true
	}
	for h := filepath.Clean(home); ; h = filepath.Dir(h) {
		if hi, err := os.Stat(h); err == nil && os.SameFile(dir, hi) {
			return true
		}
		if filepath.Dir(h) == h {
			return false
		}
	}
}

// PagePublishes is whether the version's page may publish itself: it
// declares artifact (or self) without {publish: false}. declared is
// whether it declares either at all.
func (c Capabilities) PagePublishes() (publishes, declared bool) {
	for _, name := range []string{"artifact", "self"} {
		raw, ok := c[name]
		if !ok {
			continue
		}
		declared = true
		if a, err := ParseArtifactConfig(raw); err == nil && (a.Publish == nil || *a.Publish) {
			publishes = true
		}
	}
	return publishes, declared
}

// Level is how far a viewer reaches into an artifact's data.
type Level int

const (
	LevelView Level = iota
	LevelInteract
	LevelAdmin
	LevelOwner
	// LevelSelf is held by nobody, the owner included
	LevelSelf
	levelUnset Level = -1
)

var levelNames = map[string]Level{"view": LevelView, "interact": LevelInteract, "admin": LevelAdmin, "owner": LevelOwner, "self": LevelSelf}

func (l Level) String() string {
	for k, v := range levelNames {
		if v == l {
			return k
		}
	}
	return "unset"
}

// Rule is one access rule of the db capability: the least level that
// reads and that writes at Path and below.
type Rule struct {
	Path  string `json:"path"`
	Read  string `json:"read,omitempty"`
	Write string `json:"write,omitempty"`
}

// DBConfig is the db capability's declaration.
type DBConfig struct {
	Rules []Rule `json:"rules,omitempty"`
}

const maxRules = 64

// ParseDBConfig reads and checks the db capability's declaration, as
// claude.ai checks it at publish.
func ParseDBConfig(raw json.RawMessage) (*DBConfig, error) {
	c := &DBConfig{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, c); err != nil {
			return nil, errors.New("it is {} or {\"rules\": [{\"path\": \"votes\", \"read\": \"view\", \"write\": \"owner\"}]}, where read and write are levels: view, interact, admin, owner or self")
		}
	}
	if len(c.Rules) > maxRules {
		return nil, fmt.Errorf("%d rules; the most is %d", len(c.Rules), maxRules)
	}
	seen := map[string]bool{}
	selfPrefix := map[string]bool{}
	for i, r := range c.Rules {
		segs := splitPath(r.Path)
		for j, s := range segs {
			if s == "{self}" {
				if j != len(segs)-1 || j == 0 {
					return nil, fmt.Errorf("rule %d: {self} is the last segment of a path below a prefix", i)
				}
				continue
			}
			if err := checkSegment(s); err != nil {
				return nil, fmt.Errorf("rule %d: %v", i, err)
			}
		}
		if len(segs) > maxSegments {
			return nil, fmt.Errorf("rule %d: a path has at most %d segments", i, maxSegments)
		}
		key := strings.Join(segs, "/")
		if seen[key] {
			return nil, fmt.Errorf("rule %d: a second rule for %q", i, r.Path)
		}
		seen[key] = true
		if len(segs) > 0 && segs[len(segs)-1] == "{self}" {
			selfPrefix[strings.Join(segs[:len(segs)-1], "/")] = true
		}
		for _, l := range []string{r.Read, r.Write} {
			if _, ok := levelNames[l]; l != "" && !ok {
				return nil, fmt.Errorf("rule %d: %q isn't a level; they are view, interact, admin, owner and self", i, l)
			}
		}
	}
	for i, r := range c.Rules {
		segs := splitPath(r.Path)
		key := strings.Join(segs, "/")
		self := len(segs) > 0 && segs[len(segs)-1] == "{self}"
		usesSelf := r.Read == "self" || r.Write == "self"
		switch {
		case usesSelf && (self || !selfPrefix[key]):
			return nil, fmt.Errorf("rule %d: self goes only on the rule at the prefix of a {self} rule", i)
		case r.Read == "self" && r.Write != "self":
			return nil, fmt.Errorf("rule %d: read self is valid only with write self", i)
		case selfPrefix[key] && (r.Read == "" || r.Write == ""):
			return nil, fmt.Errorf("rule %d: the rule at a {self} rule's prefix sets both read and write", i)
		case r.Read != "" && r.Write != "" && levelNames[r.Write] < levelNames[r.Read]:
			return nil, fmt.Errorf("rule %d: writing implies reading, so write is never below read", i)
		}
	}
	return c, nil
}

// splitPath is a path's segments; "" is the root, with none.
func splitPath(p string) []string {
	p = strings.Trim(p, "/")
	if p == "" {
		return nil
	}
	return strings.Split(p, "/")
}

// ParseLevel parses an access level name ("view", "interact", "admin", "owner").
func ParseLevel(s string) (Level, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "view":
		return LevelView, true
	case "interact":
		return LevelInteract, true
	case "admin":
		return LevelAdmin, true
	case "owner":
		return LevelOwner, true
	}
	return 0, false
}

// Viewer is who reaches into an artifact's data: the person viewing its
// page, at their level, or an agent, which reaches everything.
type Viewer struct {
	ID    string
	Level Level
	Agent bool
}

// access is the least level that reads and that writes the document or
// collection at segs, and whether that is a sibling's {self} subtree
// closed to v.
type ruleSet struct {
	rules []compiledRule
}

type compiledRule struct {
	segs        []string
	read, write Level
	self        bool // ends in {self}
}

// defaultRules are those every declaration starts from: everyone admitted
// reads, interact writes, and each viewer's data/users/<id>/ is theirs.
func compileRules(c *DBConfig) *ruleSet {
	rs := &ruleSet{}
	declared := map[string]bool{}
	if c != nil {
		for _, r := range c.Rules {
			cr := compiledRule{segs: splitPath(r.Path), read: levelUnset, write: levelUnset}
			if r.Read != "" {
				cr.read = levelNames[r.Read]
			}
			if r.Write != "" {
				cr.write = levelNames[r.Write]
			}
			cr.self = len(cr.segs) > 0 && cr.segs[len(cr.segs)-1] == "{self}"
			declared[strings.Join(cr.segs, "/")] = true
			rs.rules = append(rs.rules, cr)
		}
	}
	if !declared["data/users"] {
		rs.rules = append(rs.rules, compiledRule{segs: []string{"data", "users"}, read: LevelSelf, write: LevelSelf})
	}
	if !declared["data/users/{self}"] {
		rs.rules = append(rs.rules, compiledRule{segs: []string{"data", "users", "{self}"}, read: levelUnset, write: levelUnset, self: true})
	}
	// shallow first, so a deeper rule overrides
	sort.SliceStable(rs.rules, func(i, j int) bool { return len(rs.rules[i].segs) < len(rs.rules[j].segs) })
	return rs
}

// levels is the least level reading and writing segs take for viewer id.
func (rs *ruleSet) levels(segs []string, id string) (read, write Level) {
	read, write = LevelView, LevelInteract
	// what was in force above a {self} rule's prefix, for the own subtree
	type held struct{ read, write Level }
	above := map[string]held{}
	for _, r := range rs.rules {
		if len(r.segs) > len(segs) {
			continue
		}
		match := true
		own := false
		for i, s := range r.segs {
			if s == "{self}" {
				own = id != "" && segs[i] == id
				if !own {
					match = false
				}
				break
			}
			if segs[i] != s {
				match = false
				break
			}
		}
		if !match {
			continue
		}
		if r.self {
			// the viewer's own subtree: the {self} rule's levels, unset
			// ones from above its prefix, or the prefix's where it gives
			// more
			prefix := strings.Join(r.segs[:len(r.segs)-1], "/")
			base, ok := above[prefix]
			if !ok {
				base = held{read, write}
			}
			sr, sw := r.read, r.write
			if sr == levelUnset {
				sr = base.read
			}
			if sw == levelUnset {
				sw = base.write
			}
			read, write = min(read, sr), min(write, sw)
			continue
		}
		above[strings.Join(r.segs, "/")] = held{read, write}
		if r.read != levelUnset {
			read = r.read
		}
		if r.write != levelUnset {
			write = r.write
		}
		if write < read {
			write = read
		}
	}
	return read, write
}

// can is whether v reads (write false) or writes the path segs.
func (rs *ruleSet) can(v Viewer, segs []string, write bool) bool {
	if v.Agent {
		return true
	}
	r, w := rs.levels(segs, v.ID)
	need := r
	if write {
		need = w
	}
	return need != LevelSelf && v.Level >= need
}

// EndpointsConfig is the endpoints capability's OpenAPI 3.1 + handler declaration.
type EndpointSchedule struct {
	Name         string `json:"name"`
	EverySeconds int    `json:"everySeconds"`
	Method       string `json:"method,omitempty"`
	Path         string `json:"path"`
}

type EndpointsConfig struct {
	OpenAPI   string                                `json:"openapi,omitempty"`
	Info      map[string]string                     `json:"info,omitempty"`
	Paths     map[string]map[string]json.RawMessage `json:"paths,omitempty"`
	Entry     string                                `json:"entry,omitempty"`
	Schedules []EndpointSchedule                    `json:"schedules,omitempty"`
}

var (
	endpointMethods      = map[string]bool{"GET": true, "POST": true, "PUT": true, "PATCH": true, "DELETE": true}
	endpointScheduleName = lazyre.New(`^[A-Za-z0-9_.-]{1,64}$`)
)

// ParseEndpointsConfig validates the endpoints capability declaration.
func ParseEndpointsConfig(raw json.RawMessage) (*EndpointsConfig, error) {
	c := &EndpointsConfig{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, c); err != nil {
			return nil, errors.New("it is {} or {\"openapi\": \"3.1.0\", \"paths\": {\"/items\": {\"get\": {}}}}")
		}
	}
	if c.OpenAPI == "" {
		c.OpenAPI = "3.1.0"
	}
	if len(c.Paths) > 64 {
		return nil, errors.New("endpoints declares at most 64 paths")
	}
	for p, ops := range c.Paths {
		if !strings.HasPrefix(p, "/") || len(p) > 200 {
			return nil, fmt.Errorf("endpoint path %q must start with '/' and be at most 200 chars", p)
		}
		for m := range ops {
			if !endpointMethods[strings.ToUpper(m)] {
				return nil, fmt.Errorf("endpoint %s: method %q must be GET, POST, PUT, PATCH or DELETE", p, m)
			}
		}
	}
	if c.Entry != "" {
		clean, err := CleanPath(c.Entry)
		if err != nil {
			return nil, fmt.Errorf("entry: %w", err)
		}
		c.Entry = clean
	}
	if len(c.Schedules) > 8 {
		return nil, errors.New("endpoints declares at most 8 schedules")
	}
	seenSched := map[string]bool{}
	for i := range c.Schedules {
		sc := &c.Schedules[i]
		if !endpointScheduleName.MatchString(sc.Name) {
			return nil, fmt.Errorf("schedule %q: name must match ^[A-Za-z0-9_.-]{1,64}$", sc.Name)
		}
		if seenSched[sc.Name] {
			return nil, fmt.Errorf("schedule %q declared twice", sc.Name)
		}
		seenSched[sc.Name] = true
		if sc.EverySeconds < 60 || sc.EverySeconds > 86400 {
			return nil, fmt.Errorf("schedule %s: everySeconds must be 60 to 86400", sc.Name)
		}
		if sc.Method == "" {
			sc.Method = "POST"
		}
		sc.Method = strings.ToUpper(strings.TrimSpace(sc.Method))
		if !endpointMethods[sc.Method] {
			return nil, fmt.Errorf("schedule %s: invalid method %q", sc.Name, sc.Method)
		}
		if !strings.HasPrefix(sc.Path, "/") || len(sc.Path) > 200 {
			return nil, fmt.Errorf("schedule %s: path must start with '/'", sc.Name)
		}
		if len(c.Paths) > 0 {
			if _, ok := MatchEndpointPath(c.Paths, sc.Method, sc.Path); !ok {
				return nil, fmt.Errorf("schedule %s: %s %s does not match any declared endpoint", sc.Name, sc.Method, sc.Path)
			}
		}
	}
	return c, nil
}

// ServerConfig is the server capability's local-first sync declaration.
// Scope is only ever "artifact": one state for everyone who has the page.
type ServerConfig struct {
	Scope     string   `json:"scope,omitempty"`
	Entry     string   `json:"entry,omitempty"`
	Computed  []string `json:"computed,omitempty"`
	TextPaths []string `json:"textPaths,omitempty"`
	Files     bool     `json:"files,omitempty"`
}

// ParseServerConfig validates the server capability declaration.
func ParseServerConfig(raw json.RawMessage) (*ServerConfig, error) {
	c := &ServerConfig{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, c); err != nil {
			return nil, errors.New("it is {} or {\"entry\": \"_server.js\"}")
		}
	}
	if c.Scope == "" {
		c.Scope = "artifact"
	}
	if c.Scope != "artifact" {
		// taken, a page would show each viewer what the others wrote as
		// their own
		return nil, fmt.Errorf("server scope %q isn't kept apart: everyone with the page has the same state, so leave scope out; what is one viewer's own goes in db, with rules", c.Scope)
	}
	if c.Entry != "" {
		clean, err := CleanPath(c.Entry)
		if err != nil {
			return nil, fmt.Errorf("entry: %w", err)
		}
		c.Entry = clean
	}
	return c, nil
}

// CallConfig is the call capability's voice session declaration.
type CallConfig struct {
	Voice    string `json:"voice,omitempty"`
	Language string `json:"language,omitempty"`
	Model    string `json:"model,omitempty"`
	CanShare bool   `json:"canShare,omitempty"`
}

// ParseCallConfig validates the call capability declaration.
func ParseCallConfig(raw json.RawMessage) (*CallConfig, error) {
	c := &CallConfig{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, c); err != nil {
			return nil, errors.New("it is {} or {\"voice\": \"buttery\", \"canShare\": true}")
		}
	}
	if c.Voice != "" && !slices.Contains([]string{"buttery", "airy", "glassy", "rounded"}, c.Voice) {
		return nil, fmt.Errorf("voice %q must be buttery, airy, glassy, or rounded", c.Voice)
	}
	return c, nil
}

// DesktopConfig is the desktop capability's standalone app window & OS bridge declaration.
type DesktopConfig struct {
	Title       string   `json:"title,omitempty"`
	Width       int      `json:"width,omitempty"`
	Height      int      `json:"height,omitempty"`
	Permissions []string `json:"permissions,omitempty"`
}

// ParseDesktopConfig validates the desktop capability declaration.
func ParseDesktopConfig(raw json.RawMessage) (*DesktopConfig, error) {
	c := &DesktopConfig{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, c); err != nil {
			return nil, errors.New("it is {} or {\"width\": 1000, \"height\": 700, \"permissions\": [\"app\"]}")
		}
	}
	if c.Width < 0 || c.Width > 7680 || c.Height < 0 || c.Height > 4320 {
		return nil, errors.New("desktop window dimensions must be positive and within screen bounds")
	}
	return c, nil
}
