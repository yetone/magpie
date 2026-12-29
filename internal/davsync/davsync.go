// Package davsync keeps magpie's setup the same on every computer through
// a WebDAV folder, an S3-compatible bucket or a GitHub repository. What goes there is a backup (see internal/backup),
// sealed with a passphrase before it leaves the computer, so the server
// only ever holds a file it can't read.
//
// The magpie serving the gateway syncs every few minutes. The setup is
// taken in five parts: providers (with their pictures and groups),
// settings, profiles, the agents' models and the library (instructions,
// MCP servers and skills). A part changed only here is
// pushed; one changed only on the server is brought in; one changed on
// both since the last sync keeps the newer, and the one it replaced is
// saved in the sync folder beside magpie's files and named in a notice.
// What the server holds is mirrored: a provider removed on one computer
// goes from the others. A computer joining a folder keeps the gateway keys
// the folder's store has never seen; after the join, a key removed on the
// folder goes from every computer.
package davsync

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/artifact"
	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/lastgood"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/memory"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/profile"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// addPlugins is backup.AddPlugins: a var so a test installs nothing.
var addPlugins = backup.AddPlugins

// removePlugin is provider.RemovePlugin, as the Plugins page removes one:
// a var so a test removes nothing.
var removePlugin = func(name string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	return provider.RemovePlugin(ctx, name)
}

// Every is how often the gateway's magpie syncs.
const Every = 3 * time.Minute

// Parts, in the order they are told.
var Parts = []string{"providers", "settings", "profiles", "agents", "library"}

// agentFilesPart is the agents' own settings (Config.AgentFiles): a part
// of a sync only for a computer that turned it on, so it is never listed
// as left out (left) for one that hasn't.
const agentFilesPart = "agentfiles"

// parts are the parts merged one by one with c: Parts, and the agents'
// own settings when they go.
func (c Config) parts() []string {
	if c.AgentFiles {
		return append(slices.Clone(Parts), agentFilesPart)
	}
	return Parts
}

// Config is the sync's setup, kept in sync.json beside magpie's other
// files, readable by the user alone, as provider keys are. An s3://bucket/prefix
// address is an S3-compatible bucket, User its access key ID and Password
// the secret, kept as a WebDAV password is. For github://owner/repo/prefix,
// Password is the repository's Contents token, independent of GitHubToken
// in settings (the library's).
type Config struct {
	URL        string `json:"url"`
	User       string `json:"user,omitempty"`
	Password   string `json:"password,omitempty"`
	Passphrase string `json:"passphrase"`
	// S3 alone: the server (none is AWS), its region (none is us-east-1,
	// auto for R2), and the bucket in the path rather than the host name
	Endpoint  string `json:"endpoint,omitempty"`
	Region    string `json:"region,omitempty"`
	PathStyle bool   `json:"pathStyle,omitempty"`
	// S3 and WebDAV alone: the User-Agent every request goes with, for a
	// server that takes a key only from the app it was made for
	// (useragent.go); none is Go's own, as ever
	UserAgent string `json:"userAgent,omitempty"`
	// Container is a container's address as the Azure portal gives it,
	// a SAS token after it or not, which Configure and PreviewWith read
	// into URL, Endpoint and Password (ParseAzureContainer): never saved.
	// Azure Blob's Endpoint is its Blob service when it isn't the
	// account's own at blob.core.windows.net, and Password its SAS token
	// or account key.
	Container string `json:"container,omitempty"`
	// GoogleSignIn is the Google sign-in (StartGDriveSignIn) the Settings
	// form names for Google Drive, which Configure and PreviewWith read
	// into URL's account and Password, its refresh token: never saved, so
	// the token never passes through the page.
	GoogleSignIn string `json:"googleSignIn,omitempty"`
	// GitHub alone: an empty branch uses the repository's default branch.
	Branch string `json:"branch,omitempty"`
	// GitHub alone: who the sync's commits are by, its author and
	// committer (#4579). Both empty, as in a setup made before the
	// choice, is DefaultCommitName and DefaultCommitEmail, so no sync
	// counts in the token owner's contribution graph.
	GitName  string `json:"gitName,omitempty"`
	GitEmail string `json:"gitEmail,omitempty"`
	Keys     bool   `json:"keys"`   // providers carry their API keys
	Agents   bool   `json:"agents"` // the agents' models go too
	// Providers, Settings and Profiles are whether each of those parts
	// goes; nil, as in a setup made before they could be left out, is yes.
	// A part left out stays as it is on each computer (jinpwng on X,
	// #6428: only the library and memory synced, each computer keeping its
	// own providers, settings and models).
	Providers *bool `json:"providers,omitempty"`
	Settings  *bool `json:"settings,omitempty"`
	Profiles  *bool `json:"profiles,omitempty"`
	// Library is whether the library goes too; nil, as in a setup made
	// before it could, is yes
	Library *bool `json:"library,omitempty"`
	// Skills and MCP are whether the library's skills and its MCP servers
	// go with it; nil, as in a setup made before the choice, is yes. One
	// left out stays as it is on this computer, and the server's goes on
	// as it was for the computers that sync it (GenevaVelm7852 on X: one
	// library on Ubuntu and on Windows 11, each keeping its own servers).
	Skills *bool `json:"skills,omitempty"`
	MCP    *bool `json:"mcp,omitempty"`
	// Memory is whether memory goes too (memory.Combine says how two
	// computers' are merged); nil, as in a setup made before it could,
	// is yes
	Memory *bool `json:"memory,omitempty"`
	// Usage is whether this computer shares its usage with the others
	// syncing to the server, and sees theirs (#542)
	Usage bool `json:"usage,omitempty"`
	// SessionTitles is whether the titles of the sessions Usage shares the
	// calls of go too, masked (titles_share.go): a title can quote what the
	// user wrote. Off unless the user turns it on, and only with Usage. The
	// choice is this computer's: the setup text doesn't carry it.
	SessionTitles bool `json:"sessionTitles,omitempty"`
	// SignIns is whether the subscription accounts and the plugins'
	// sign-ins go too, with their credentials, inside the file sealed with
	// Passphrase: off unless the user turns it on
	// (provider.MergeSignIns says how two computers' are merged).
	SignIns bool `json:"signIns,omitempty"`
	// SignInsExcept are the subscriptions (provider ids) whose sign-ins
	// this computer leaves out of SignIns (Ethereal499 on X: Claude's, as
	// Claude is wary of where its accounts are used): theirs here never go
	// up, the server's are never put in here, and theirs here are kept as
	// they are, none taken away for the server lacking it. The server's
	// copy goes on as it was for the computers that sync them. None, as
	// in a setup made before the choice, leaves none out.
	SignInsExcept []string `json:"signInsExcept,omitempty"`
	// SignInsPark keeps the sign-ins SignIns can't copy (a plugin whose
	// refresh token rotates, Stay) in the file too, for this computer
	// alone (provider.ParkedSignIns; migken, plugins#2476): none is put in
	// on another computer by itself, and a set taken there on purpose
	// (TakeParked) is let go here at the next sync. Off unless the user
	// turns it on, and only with SignIns. The choice is this computer's:
	// the setup text doesn't carry it.
	SignInsPark bool `json:"signInsPark,omitempty"`
	// AgentFiles is whether the agents' own settings go too: Claude Code's
	// settings.json, Codex's config.toml and Pi's settings.json, key by
	// key, without magpie's keys, the Library's or any secret
	// (library.CollectAgentFiles). Off unless the user turns it on; put in
	// here, a key is never taken out and each file is copied aside first
	// (library.PutAgentFiles).
	AgentFiles bool `json:"agentFiles,omitempty"`
	// Pages is whether the Artifacts pages go too, with every version
	// (pages.go): off unless the user turns it on.
	Pages bool `json:"artifacts,omitempty"`
	// ProviderSettingsHere keeps each provider's settings on this
	// computer, so only the list and the keys sync (provider.WithoutSettings;
	// StudyingPython on X: "只希望同步供应商的key和列表，不希望同步供应商设置"):
	// a setting made here (models, routing, limits, headers, proxy, on or
	// off…) never goes up, and the server's never comes in for a provider
	// here, while providers added, removed, renamed or given a new key
	// sync as ever. A provider new here takes the settings it came with,
	// and one new on the server goes up with this computer's. Off, as in a
	// setup made before the choice, the settings go with their providers.
	// The choice is this computer's: the setup text doesn't carry it.
	ProviderSettingsHere bool `json:"providerSettingsHere,omitempty"`
	// Other is the most recently left server, retained for older clients.
	// Servers holds every inactive kind. Nothing syncs to them.
	Other *Server `json:"other,omitempty"`
	// Servers keeps every inactive kind, including Other for older clients.
	Servers map[string]Server `json:"servers,omitempty"`
	// AutoEvery is how many minutes apart the gateway's magpie syncs by
	// itself: 0 is Every's 3, Manual never — then only Sync now syncs
	// (#847). Set by SetAuto alone; Configure keeps it.
	AutoEvery int `json:"autoEvery,omitempty"`
	// FollowServer is this computer following the setup on the server
	// rather than syncing both ways (Ramon317317 on X: one computer the
	// others all take theirs from). Each sync brings in every part that
	// changed on either side since the last one, and nothing goes up: a
	// change made here is replaced, a copy of it kept in the sync folder
	// and named in a notice. The computer the others follow keeps syncing
	// both ways. Set by SetFollowServer alone; Configure keeps it.
	FollowServer bool `json:"followServer,omitempty"`
	// UsageDays is how many of this computer's days of usage stay on the
	// server (Usage): 0 is usage.SharedDays, AllUsageDays every one. Set by
	// SetUsageDays alone; Configure keeps it. What the others keep there is
	// theirs to say, and is read whole.
	UsageDays int `json:"usageDays,omitempty"`
	// PageMB is how big a version of an Artifacts page may be to go to the
	// server (Pages), in MB: 0 is 32. Set by SetPageMB alone; Configure
	// keeps it. A bigger one of another computer's comes in all the same.
	PageMB int `json:"artifactMB,omitempty"`
}

// Manual is AutoEvery's never: sync runs only when asked.
const Manual = -1

// AutoChoices are the minutes SetAuto takes, Manual first (#847, #10960).
var AutoChoices = []int{Manual, 3, 15, 30, 60, 360, 720}

// auto is how often c syncs by itself; 0 when it doesn't.
func (c Config) auto() time.Duration {
	switch {
	case c.AutoEvery == Manual:
		return 0
	case c.AutoEvery > 0:
		return time.Duration(c.AutoEvery) * time.Minute
	}
	return Every
}

// Server is where a Config syncs to, without what it syncs or the
// passphrase: the other kind's, kept beside the one synced to.
type Server struct {
	URL       string `json:"url"`
	User      string `json:"user,omitempty"`
	Password  string `json:"password,omitempty"`
	Endpoint  string `json:"endpoint,omitempty"`
	Region    string `json:"region,omitempty"`
	PathStyle bool   `json:"pathStyle,omitempty"`
	UserAgent string `json:"userAgent,omitempty"`
	Branch    string `json:"branch,omitempty"`
	GitName   string `json:"gitName,omitempty"`
	GitEmail  string `json:"gitEmail,omitempty"`
}

func (c Config) where() Server {
	return Server{URL: c.URL, User: c.User, Password: c.Password, Endpoint: c.Endpoint, Region: c.Region, PathStyle: c.PathStyle, UserAgent: c.UserAgent, Branch: c.Branch,
		GitName: c.GitName, GitEmail: c.GitEmail}
}

func (s Server) config() Config {
	return Config{URL: s.URL, User: s.User, Password: s.Password, Endpoint: s.Endpoint, Region: s.Region, PathStyle: s.PathStyle, UserAgent: s.UserAgent, Branch: s.Branch,
		GitName: s.GitName, GitEmail: s.GitEmail}
}

// Kept is an inactive server, including setups saved before Servers existed.
func (c Config) Kept(kind string) (Server, bool) {
	kind = strings.ToLower(kind)
	if s, ok := c.Servers[kind]; ok {
		return s, true
	}
	if c.Other != nil && strings.EqualFold(c.Other.config().Kind(), kind) {
		return *c.Other, true
	}
	return Server{}, false
}

// saved is the setup whose password c may keep: old, or, for c of the
// other kind, the server of c's kind kept beside it, when there is one.
func (old Config) saved(c Config) Config {
	if old.Kind() != c.Kind() {
		if s, ok := old.Kept(c.Kind()); ok {
			return s.config()
		}
		return Config{}
	}
	return old
}

func (c Config) library() bool { return c.Library == nil || *c.Library }

// libOff is the library's parts c leaves out (library.Parts); none when
// the library itself isn't synced.
func (c Config) libOff() []string {
	if !c.library() {
		return nil
	}
	return backup.LibraryOff(c.Skills, c.MCP)
}

func (c Config) memoryOn() bool { return c.Memory == nil || *c.Memory }

// yes is a part's choice, nil (a setup from before it could be made) yes.
func yes(b *bool) bool { return b == nil || *b }

// S3 is whether c keeps the file in an S3 bucket rather than a WebDAV folder.
func (c Config) S3() bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(c.URL)), "s3://")
}

// GitHub is whether c keeps the file in a GitHub repository.
func (c Config) GitHub() bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(c.URL)), "github://")
}

// Kind is the server's kind, as the user reads it.
func (c Config) Kind() string {
	if c.GitHub() {
		return "GitHub"
	}
	if c.S3() {
		return "S3"
	}
	if c.Azure() {
		return "Azure"
	}
	if c.GDrive() {
		return "Drive"
	}
	return "WebDAV"
}

// Notice says what a sync replaced when a part had changed on both sides,
// or when this computer first joined a folder with a setup in it.
type Notice struct {
	At    time.Time `json:"at"`
	Here  []string  `json:"here,omitempty"`  // this computer's parts, replaced by the server's
	There []string  `json:"there,omitempty"` // the server's parts, replaced by this computer's
	Saved string    `json:"saved,omitempty"` // the folder the replaced copies are kept in
	// Followed is that the parts in Here were changed here and replaced
	// because this computer follows the server (Config.FollowServer), not
	// because the server's were newer
	Followed bool `json:"followed,omitempty"`
	// Restored is a Restore's notice: Here are the parts it brought in,
	// what was here before kept in Saved, which Undo brings back
	Restored bool `json:"restored,omitempty"`
}

// state is what the last sync saw: the parts here and on the server, by
// hash, and the server's file.
type state struct {
	Key    string    `json:"key"` // the address, user and passphrase it was for
	Last   time.Time `json:"last,omitzero"`
	Error  string    `json:"error,omitempty"`
	Notice *Notice   `json:"notice,omitempty"`
	Sum    string    `json:"sum,omitempty"` // the server's file, hashed
	// Server is that file's version, as the server tells it: the next sync
	// asks for the file only if it isn't still this one
	Server version           `json:"server,omitzero"`
	Local  map[string]string `json:"local,omitempty"`
	Remote map[string]string `json:"remote,omitempty"`
	Usage  *usageState       `json:"usage,omitempty"`
	// TitlesLeft is why the titles shared before are still on the server,
	// after they were turned off (takeTitles)
	TitlesLeft string `json:"titlesLeft,omitempty"`
	// Agents is this computer's agents as put, and the others' brought in
	// (agents.go)
	Agents *agentsState `json:"agents,omitempty"`
	// Locals is the plugins added from a folder or a file as put, and the
	// other computers' brought in (locals.go)
	Locals *localsState `json:"locals,omitempty"`
	// Pages is this computer's Artifacts pages as put (pages.go)
	Pages *pagesState `json:"pages,omitempty"`
	// Undo is the file the last Restore kept this computer's setup in, from
	// just before it: Undo brings it back
	Undo string `json:"undo,omitempty"`
	// File is what the server held where the backup should be, when the
	// last sync couldn't read it as one
	File *ServerFile `json:"file,omitempty"`
	// Blind is the last write, when the server didn't check the version
	// it went over (version.Blind), until a sync reads it back
	Blind *blind `json:"blind,omitempty"`
	// Sending is the write this computer began last and hasn't seen end:
	// one cut off on the way (#8129) leaves the server a half file only
	// this computer can tell for its own
	Sending *sending `json:"sending,omitempty"`
	// justRead is the server's file as a run read it last, never saved:
	// Sync now from a preview checks the preview again and then syncs,
	// and the file the check read is the sync's when it is still there
	justRead *read
	// Brought is each agent field's value as the last sync that changed it
	// here wrote it, Replaced the value picked here that it wrote over,
	// and Own the fields put back to that value since: this computer's
	// own, never brought in or taken up (own.go). Follow is Settings
	// asking for the own ones to follow the others again, on the next
	// sync. They are this computer's choices, kept when sync moves to
	// another server.
	Brought  map[string]string `json:"brought,omitempty"`
	Replaced map[string]string `json:"replaced,omitempty"`
	Own      map[string]bool   `json:"own,omitempty"`
	Follow   bool              `json:"follow,omitempty"`
	// Here is the agents whose picks stayed on this computer (settings'
	// AgentsHere) as the last sync left them: an agent turned so since is
	// a change the next sync settles, its hashes made as before it.
	Here []string `json:"here,omitempty"`
	// Settings is Config.ProviderSettingsHere as the last sync had it, for
	// the same reason as Here: turning it on or off is no change on either
	// side.
	Settings bool `json:"providerSettings,omitempty"`
	// LibHere is the library's parts the last sync left out
	// (Config.libOff), for the same reason: turning one off is no change
	// on either side.
	LibHere []string `json:"libraryHere,omitempty"`
	// SignIns is the sign-ins (id → hash) the last sync left both on the
	// server and here: one gone from a side since was removed there. Nil
	// when not known (never synced with them, or a blind write went
	// over), when none is taken for removed.
	SignIns map[string]string `json:"signIns"`
	// SignInsStay are the subscriptions whose sign-ins stayed on another
	// computer and aren't signed in here, as the last sync said.
	SignInsStay []string `json:"signInsStay,omitempty"`
	// SignInsKept are the subscriptions (ids) this computer named in the
	// server's file at the last sync as signed in here and not carried
	// (SignIns.Kept): one gone from here since is taken out of the file.
	SignInsKept []string `json:"signInsKept,omitempty"`
	// Parked are the sets of sign-ins other computers keep in the
	// server's file (provider.SignIns.Parked) as the last sync read them:
	// names and times, never a token.
	Parked []Parked `json:"parked,omitempty"`
	// Took are the parked sets this computer took (TakeParked), by the id
	// of the computer they came from: named in the server's file as taken
	// until that computer says it let them go, or TakenKept passes.
	Took map[string]provider.TakenSignIns `json:"took,omitempty"`
	// take is the computer whose parked set the sync running now takes
	// (TakeParked), and took what that came to.
	take string
	took *provider.SignInsResult
	// Plugins is the plugins (by name) the last sync left both on the
	// server and here: one gone from a side since was removed there, and
	// goes from the other (pluginPlan). Nil when not known (never synced
	// with them, or a blind write went over), when none is taken for removed.
	Plugins []string `json:"plugins,omitempty"`
	// PluginsStay is the plugins another computer removed that stayed here,
	// as they serve a provider kept on this computer (pluginsStaying).
	PluginsStay []string `json:"pluginsStay,omitempty"`
	// Off is the parts the last sync left out (Config.syncs): one synced
	// again since is joined again, each side's own as on a first sync,
	// rather than taken as unchanged on both sides while they differ.
	Off []string `json:"off,omitempty"`
	// Applied is the last sync that brought parts in here, for UndoSync.
	Applied *applied `json:"applied,omitempty"`
	// LibraryLeft is the library's skills and plugins whose files the
	// last sync left out of the server's file, too big for it (#5715);
	// LibraryProblems what of the library the last sync that brought it
	// in couldn't put here, such as a skill not fetched from its source
	// yet. Both are said on the Settings page, never a silent success.
	LibraryLeft     []string          `json:"libraryLeft,omitempty"`
	LibraryProblems []library.Problem `json:"libraryProblems,omitempty"`
	// Proxies says the saved proxies the server's file carries were put in
	// here. A magpie before #8634 brought the providers in without them,
	// so a provider choosing "@id" was left naming a proxy this computer
	// lacked; a state from it has this false, and the next sync puts the
	// server's in once, whatever changed (healProxies).
	Proxies bool `json:"proxies,omitempty"`
}

// blind is a write the server didn't check: the file it wrote (Sum), and
// the parts on the server and here as they were before it, by hash. When
// the next sync finds another file, another computer's write may have
// gone over this one in the moment between the HEAD and the PUT, both
// told they wrote (#1776); that sync merges from before this write, so
// what this computer changed counts as changed here again and goes back
// up beside the other's, where taking the other's file as having seen
// this one's would bring the old parts in over this computer's changes.
// Remote and Local are nil for a write to an empty server: the next sync
// is then a first one, as it would have been.
type blind struct {
	Sum    string            `json:"sum"`
	Remote map[string]string `json:"remote,omitempty"`
	Local  map[string]string `json:"local,omitempty"`
}

// sending is a write of the backup this computer began, told by its head:
// the bytes through the random nonce up to the "data" key, which no other
// write shares, hashed (Head) and as they are (Begin: nothing secret, the
// file's own first bytes). Size is the whole write's, and Over the
// server's file it went over (state.Sum then), "" when there was none.
// A server file that begins with that head and is shorter is this write,
// cut off, and nothing but this computer's own merge over Over was lost.
type sending struct {
	Head  string `json:"head"`
	N     int    `json:"n"`
	Size  int    `json:"size"`
	Over  string `json:"over,omitempty"`
	Begin string `json:"begin,omitempty"`
}

// sendingOf is sealed as a write that may be cut off; nil when it has no
// "data" key to tell it by.
func sendingOf(sealed []byte, over string) *sending {
	i := bytes.Index(sealed, []byte(`"data"`))
	if i < 0 {
		return nil
	}
	n := i + len(`"data"`)
	return &sending{Head: sum(sealed[:n]), N: n, Size: len(sealed), Over: over, Begin: string(sealed[:n])}
}

// cut is whether data is this write cut short: past its head, the head is
// this write's; inside it, data is the head's beginning; and with nothing
// at all, the write is all that can have left it while it was under way.
// A server that makes the file as a write begins and keeps nothing of a
// dropped one leaves 0 bytes (Koofr, char1es_lu on X), and a cut can end
// before the "data" key as well as after it. A state saved before Begin
// was kept takes a file that begins like a backup there.
func (s *sending) cut(data []byte) bool {
	if s == nil || len(data) >= s.Size {
		return false
	}
	if len(data) >= s.N {
		return sum(data[:s.N]) == s.Head
	}
	if s.Begin != "" {
		return strings.HasPrefix(s.Begin, string(data))
	}
	return len(data) == 0 || backupHead(data)
}

// temps is a server that writes through a temporary file (dav.go): the
// one a write cut off left there is removed once the write is over.
type temps interface {
	dropTemp(ctx context.Context, s *sending)
}

// ended is the write st.Sending was over, the server's file now read
// whole, or as it was last read: what the write left behind is removed,
// and a damaged file the server holds later is no longer taken for it.
// Left there, a write that never reached the server (a computer offline)
// would claim a file another computer's write cut short afterwards.
func (st *state) ended(ctx context.Context, d remote) {
	if st.Sending == nil {
		return
	}
	if t, ok := d.(temps); ok {
		t.dropTemp(ctx, st.Sending)
	}
	st.Sending = nil
}

func path(name string) string { return filepath.Join(settings.Dir(), name) }

// loadReads counts Load's reads of the file, for a test.
var loadReads atomic.Int64

// Load reads the setup; false when sync is off. The file's bytes are
// read once until it changes (filememo), each caller given a Config of
// its own: every Providers page poll asked it, most often of a file that
// isn't there.
func Load() (Config, bool) {
	var c Config
	b, err := filememo.Read("davsync-setup", path("sync.json"), func(b []byte) ([]byte, error) {
		loadReads.Add(1)
		return bytes.Clone(b), nil // its own, not a buffer filememo reads into again
	})
	if err != nil || json.Unmarshal(b, &c) != nil || c.URL == "" {
		return Config{}, false
	}
	return c, true
}

// Configure turns sync on, or changes it. A password or passphrase left
// empty keeps the one set before — the password only for the same server
// and user: it is never sent to another, and is asked for again there.
func Configure(c Config) error {
	c.Other = nil // kept here, never given
	c.Servers = nil
	c, err := c.fromContainer()
	if err != nil {
		return err
	}
	signIn := c.GoogleSignIn // taken once the setup is saved
	if c, err = c.fromGoogleSignIn(false); err != nil {
		return err
	}
	c.URL, c.User = strings.TrimSpace(c.URL), strings.TrimSpace(c.User)
	c.Endpoint, c.Region = strings.TrimSpace(c.Endpoint), strings.TrimSpace(c.Region)
	c.UserAgent = strings.Trim(c.UserAgent, " ")
	c.Branch = strings.TrimSpace(c.Branch)
	c.GitName, c.GitEmail = strings.TrimSpace(c.GitName), strings.TrimSpace(c.GitEmail)
	if c.GitName == DefaultCommitName && c.GitEmail == DefaultCommitEmail {
		c.GitName, c.GitEmail = "", "" // the default as typed stays the default
	}
	if !c.S3() { // WebDAV's own: nothing of an S3 setup left behind
		if !c.Azure() {
			c.Endpoint = ""
		}
		c.Region, c.PathStyle = "", false
		if c.Kind() != "WebDAV" {
			c.UserAgent = ""
		}
	}
	if c.Azure() { // a SAS token or key, no user; a SAS URL is its token
		c.User, c.Password = "", azureToken(c.Password)
	}
	if c.GDrive() { // the account is the address's; the sign-in's token
		email, prefix := gdriveParts(c.URL)
		c.URL = GDriveAddress(email, strings.Join(prefix, "/"))
		c.User, c.Password = "", strings.TrimSpace(c.Password)
	}
	if !c.GitHub() {
		c.Branch, c.GitName, c.GitEmail = "", "", ""
	} else {
		c.User = ""
		c.Password = strings.TrimSpace(c.Password)
	}
	if err := Check(c); err != nil {
		return err
	}
	if c.S3() && c.User == "" {
		return errors.New("S3 sync needs an access key ID, and its secret")
	}
	// after a sync in progress, which would save its state for the setup it
	// began with
	return locked(func() error {
		if old, ok := Load(); ok {
			kept, needed := password(old.saved(c), c)
			if kept {
				c.Password = old.saved(c).Password
			}
			if needed {
				if c.GitHub() {
					return errors.New("type a GitHub token for this repository: the saved token is only used with the repository it was given for")
				}
				if c.S3() {
					return fmt.Errorf("type the secret for the access key %s on %s: the one saved is only used with the server and key it was given for", c.User, c.server())
				}
				if c.Azure() {
					return fmt.Errorf("type a SAS token or account key for %s: the one saved is only used with the storage account it was given for", c.server())
				}
				if c.GDrive() {
					return fmt.Errorf("sign in with Google as %s: the sign-in saved is only used with the Google account it was made with", c.server())
				}
				who := c.server()
				if c.User != "" {
					who = c.User + " on " + who
				}
				return fmt.Errorf("type the password for %s: the one saved is only sent to the server and user it was given for", who)
			}
			if c.Passphrase == "" {
				c.Passphrase = old.Passphrase
			}
			// the other kind's server is kept: the one moved from, or the
			// one kept before
			c.Other = old.Other
			c.Servers = maps.Clone(old.Servers)
			if c.Servers == nil {
				c.Servers = map[string]Server{}
			}
			if old.Other != nil {
				c.Servers[strings.ToLower(old.Other.config().Kind())] = *old.Other
			}
			c.AutoEvery = old.AutoEvery       // SetAuto's, not the form's
			c.FollowServer = old.FollowServer // SetFollowServer's, not the form's
			c.UsageDays = old.UsageDays       // SetUsageDays', not the form's
			c.PageMB = old.PageMB             // SetPageMB's, not the form's
			if old.Kind() != c.Kind() {
				o := old.where()
				c.Other = &o
				c.Servers[strings.ToLower(old.Kind())] = o
			}
			delete(c.Servers, strings.ToLower(c.Kind()))
		}
		if c.GitHub() && c.Password == "" {
			return errors.New("GitHub sync needs a token with Contents read and write permission for the repository")
		}
		if c.S3() && c.Password == "" {
			return fmt.Errorf("type the secret for the access key %s", c.User)
		}
		if c.Azure() && c.Password == "" {
			return errors.New("Azure Blob sync needs a SAS token for the container, with Read, Add, Create, Write, Delete and List, or the storage account's key")
		}
		if c.GDrive() && c.Password == "" {
			return errors.New("Google Drive sync needs a sign-in with Google")
		}
		if c.Passphrase == "" {
			return errors.New("sync needs a passphrase: the file is sealed with it before it leaves this computer")
		}
		if c.Password != "" && c.Passphrase == c.Password {
			if c.GitHub() {
				return errors.New("the passphrase is the GitHub token: GitHub receives it, and could open the file with it. Pick a passphrase of its own")
			}
			// the server is sent the password (an S3 server holds the
			// secret): with it, it could open the file
			if c.S3() {
				return errors.New("the passphrase is the access key's secret: the S3 server holds it, and could open the file with it. Pick a passphrase of its own")
			}
			if c.Azure() {
				return errors.New("the passphrase is the SAS token or account key: Azure holds it, and could open the file with it. Pick a passphrase of its own")
			}
			return errors.New("the passphrase is the server's password: the server is sent the password, and could open the file with it. Pick a passphrase of its own")
		}
		c.SessionTitles = c.sharesTitles() // turned off with usage, not kept for its next time
		b, err := json.MarshalIndent(c, "", "  ")
		if err != nil {
			return err
		}
		os.MkdirAll(settings.Dir(), 0o755)
		if err := edit.WriteAtomic(path("sync.json"), b); err != nil {
			return err
		}
		if signIn != "" {
			signedIn(signIn, true) // sync.json holds its token now, alone
		}
		return os.Chmod(path("sync.json"), 0o600)
	})
}

// Check is Configure's look at the address (and an S3 endpoint), for a
// caller to make before asking for the password and passphrase.
func Check(c Config) error {
	_, err := newRemote(c)
	return err
}

// server is the host c's password or secret goes with: the WebDAV
// address's, the S3 endpoint's (AWS's when none is given), the Azure
// storage account's Blob service, or the Google account's email.
func (c Config) server() string {
	if c.GDrive() {
		email, _ := gdriveParts(c.URL)
		return email
	}
	a := strings.TrimSpace(c.URL)
	if c.Azure() {
		account, _, _ := azureParts(c.URL)
		a = azureEndpoint(c.Endpoint, account)
	}
	if c.S3() {
		if strings.TrimSpace(c.Endpoint) == "" {
			return "AWS"
		}
		a = s3Endpoint(c.Endpoint, "")
	}
	if u, err := url.Parse(a); err == nil && u.Host != "" {
		return u.Host
	}
	return a
}

// password is what becomes of the saved password when old is changed to
// c, with c's own left empty: kept, for the same server and user; or
// needed, a new one typed, for another — unless the user name was just
// taken away, for a server that asks for no sign-in.
func password(old, c Config) (kept, needed bool) {
	if c.Password != "" || old.Password == "" {
		return false, false
	}
	if c.sameAccount(old) {
		return true, false
	}
	cleared := strings.TrimSpace(c.User) == "" && strings.TrimSpace(old.User) != ""
	return false, !cleared
}

// SavedPassword is Configure's look at the saved password for c, with c's
// own left empty, for a caller to make before asking for one: whether it
// is kept, or a new one is needed.
func SavedPassword(c Config) (kept, needed bool) {
	old, ok := Load()
	if !ok {
		return false, false
	}
	c.Password = ""
	return password(old.saved(c), c)
}

// sameAccount is whether c and o are one user on one server: the password
// given for one is only ever sent to the other when they are.
func (c Config) sameAccount(o Config) bool {
	if c.GitHub() || o.GitHub() {
		a, ea := newGitHub(c)
		b, eb := newGitHub(o)
		return c.GitHub() && o.GitHub() && ea == nil && eb == nil && strings.EqualFold(a.repo, b.repo)
	}
	if c.GDrive() || o.GDrive() { // one Google account, whatever the folder
		ce, _ := gdriveParts(c.URL)
		oe, _ := gdriveParts(o.URL)
		return c.GDrive() && o.GDrive() && ce != "" && ce == oe
	}
	if c.Azure() || o.Azure() { // one storage account, whatever the container
		ca, _, _ := azureParts(c.URL)
		oa, _, _ := azureParts(o.URL)
		return c.Azure() && o.Azure() && ca == oa && strings.EqualFold(azureEndpoint(c.Endpoint, ca), azureEndpoint(o.Endpoint, oa))
	}
	if c.S3() || o.S3() { // one access key at one endpoint, whatever the bucket
		return c.S3() && o.S3() && strings.TrimSpace(c.User) == strings.TrimSpace(o.User) &&
			strings.EqualFold(s3Endpoint(c.Endpoint, ""), s3Endpoint(o.Endpoint, ""))
	}
	a, err := url.Parse(strings.TrimSpace(c.URL))
	if err != nil {
		return false
	}
	b, err := url.Parse(strings.TrimSpace(o.URL))
	if err != nil {
		return false
	}
	return a.Host != "" && a.Scheme == b.Scheme && strings.EqualFold(a.Host, b.Host) &&
		strings.TrimSpace(c.User) == strings.TrimSpace(o.User)
}

// Off turns sync off. The file on the server stays, and so does what this
// computer last synced with it: turned on again to the same server, it is
// not a new computer, so what was changed here while it was off goes up
// rather than the server's older setup coming down over it (#939: every
// agent back to how it was when sync was turned off). How the last sync
// went, its notice and a restore's undo go.
func Off() error {
	return locked(func() error {
		st := loadState()
		if st.Local == nil {
			os.Remove(path("sync-state.json"))
			os.Remove(path(cacheName))
		} else {
			st.Error, st.Notice, st.Undo, st.Usage, st.TitlesLeft, st.Applied, st.Agents = "", nil, "", nil, "", nil, nil
			st.Pages = st.Pages.off()
			saveState(st)
		}
		forgetTitles()
		usage.DropAllShared()          // the others' usage came by sync: it goes with it (#542)
		library.SetElsewhere(nil, nil) // and so did the others' agents (agents.go)
		// the pages that came stay: they are this computer's as well
		if _, _, err := artifact.CarryPages(false); err != nil {
			log.Printf("davsync: %v", err)
		}
		defer filememo.Forget() // read again, where a request holds it
		if err := os.Remove(path("sync.json")); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	})
}

// View is sync as the Settings page shows it: never the secrets.
type View struct {
	On            bool   `json:"on"`
	URL           string `json:"url,omitempty"`
	User          string `json:"user,omitempty"`
	PasswordSet   bool   `json:"passwordSet,omitempty"`
	PassphraseSet bool   `json:"passphraseSet,omitempty"`
	Keys          bool   `json:"keys"`
	Agents        bool   `json:"agents"`
	Kind          string `json:"kind,omitempty"` // "webdav", "s3", "github", "azure" or "drive", when on
	Endpoint      string `json:"endpoint,omitempty"`
	// Container is Azure Blob's container as the portal names it, with
	// its prefix and no token, and AccountKey whether the saved secret is
	// the account's key rather than a SAS token (azureView)
	Container  string `json:"container,omitempty"`
	AccountKey bool   `json:"accountKey,omitempty"`
	Region     string `json:"region,omitempty"`
	PathStyle  bool   `json:"pathStyle,omitempty"`
	UserAgent  string `json:"userAgent,omitempty"`
	Branch     string `json:"branch,omitempty"`
	// GitName and GitEmail are who GitHub sync commits as, none for
	// CommitDefault (Config.GitName)
	GitName  string `json:"gitName,omitempty"`
	GitEmail string `json:"gitEmail,omitempty"`
	// CommitDefault is who GitHub sync commits as when no one is named
	CommitDefault CommitAs `json:"commitDefault"`
	Library       bool     `json:"library"`
	// Skills and MCP: the library's skills and MCP servers go with it
	// (Config.Skills, MCP)
	Skills    bool `json:"skills"`
	MCP       bool `json:"mcp"`
	Memory    bool `json:"memory"`
	Providers bool `json:"providers"`
	Settings  bool `json:"settings"`
	Profiles  bool `json:"profiles"`
	Usage     bool `json:"usage,omitempty"`
	// SessionTitles is whether its sessions' titles go with Usage
	SessionTitles bool `json:"sessionTitles,omitempty"`
	SignIns       bool `json:"signIns,omitempty"`
	// SignInsExcept are the subscriptions whose sign-ins stay out
	// (Config.SignInsExcept)
	SignInsExcept []string `json:"signInsExcept,omitempty"`
	// SignInsPark is whether this computer keeps its sign-ins that work
	// on one computer at a time in the file too (Config.SignInsPark)
	SignInsPark bool `json:"signInsPark,omitempty"`
	// Parked are the sets of such sign-ins other computers keep there,
	// which this one can take (TakeParked)
	Parked []Parked `json:"parked,omitempty"`
	// AgentFiles is whether the agents' own settings go (Config.AgentFiles)
	AgentFiles bool `json:"agentFiles,omitempty"`
	// ProviderSettingsHere is whether the providers' settings stay on
	// this computer (Config.ProviderSettingsHere)
	ProviderSettingsHere bool `json:"providerSettingsHere,omitempty"`
	// Pages is whether the Artifacts pages go (Config.Pages), and PagesSaid
	// what is said of them
	Pages     bool   `json:"artifacts,omitempty"`
	PagesSaid *Pages `json:"artifactsSaid,omitempty"`
	// UsageError is why usage couldn't be shared the last time it was tried
	UsageError string `json:"usageError,omitempty"`
	// Plugins is what is said of the plugins added from a folder or a file
	Plugins *LocalPlugins `json:"plugins,omitempty"`
	Last    time.Time     `json:"last,omitzero"`
	Error   string        `json:"error,omitempty"`
	Notice  *Notice       `json:"notice,omitempty"`
	// Other is the other kind's server, kept for moving back to: not
	// synced to
	Other   *OtherView           `json:"other,omitempty"`
	Servers map[string]OtherView `json:"servers,omitempty"`
	// Auto is how many minutes apart it syncs by itself; 0 never: only when
	// asked
	Auto int `json:"auto"`
	// FollowServer is whether this computer takes the server's setup and
	// sends none of its own (Config.FollowServer)
	FollowServer bool `json:"followServer,omitempty"`
	// UsageDays is how many of this computer's days of usage stay on the
	// server, AllUsageDays every one (SetUsageDays)
	UsageDays int `json:"usageDays"`
	// PageMB is how big a version of a page may be to go, in MB (SetPageMB)
	PageMB int `json:"artifactMB"`
	// Undo is whether the last Restore can be undone
	Undo bool `json:"undo,omitempty"`
	// Applied is the last sync that brought parts in here, which
	// UndoSync takes back on this computer
	Applied *Applied `json:"applied,omitempty"`
	// File is what the server holds instead of a backup, when Error is
	// that it isn't one; File.Replace offers Upload
	File *ServerFile `json:"serverFile,omitempty"`
	// SignIn is the subscriptions whose settings sync brought with no
	// account here: sync carries no sign-in, so each is to be signed in to
	// on this computer before it is listed
	SignIn []string `json:"signIn,omitempty"`
	// SignInsStay are the subscriptions whose sign-ins stay on another
	// computer and aren't signed in here.
	SignInsStay []string `json:"signInsStay,omitempty"`
	// Own is the agent fields picked on this computer after a sync set
	// them, which sync leaves as they are here (own.go)
	Own []OwnField `json:"own,omitempty"`
	// LibraryLeft and LibraryProblems are the last sync's (state)
	LibraryLeft     []string `json:"libraryLeft,omitempty"`
	LibraryProblems []string `json:"libraryProblems,omitempty"`
	// Drive is whether this build offers Google Drive (GDriveAvailable)
	Drive bool `json:"drive,omitempty"`
	// Account is the Google account Google Drive sync is signed in as,
	// what the page shows where another kind shows its server
	Account string `json:"account,omitempty"`
}

// OtherView is the other kind's server as the Settings page shows it.
type OtherView struct {
	Kind        string `json:"kind"` // "webdav", "s3", "github", "azure" or "drive"
	URL         string `json:"url"`
	User        string `json:"user,omitempty"`
	PasswordSet bool   `json:"passwordSet,omitempty"`
	Endpoint    string `json:"endpoint,omitempty"`
	Container   string `json:"container,omitempty"`
	AccountKey  bool   `json:"accountKey,omitempty"`
	Region      string `json:"region,omitempty"`
	PathStyle   bool   `json:"pathStyle,omitempty"`
	UserAgent   string `json:"userAgent,omitempty"`
	Branch      string `json:"branch,omitempty"`
	GitName     string `json:"gitName,omitempty"`
	GitEmail    string `json:"gitEmail,omitempty"`
}

// CommitAs is a commit's name and email.
type CommitAs struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

// Status is sync's setup and how the last sync went.
func Status() View {
	c, ok := Load()
	if !ok {
		return View{Keys: true, Agents: true, Library: true, Skills: true, MCP: true, Memory: true, Providers: true, Settings: true, Profiles: true, CommitDefault: commitDefault,
			Drive: GDriveAvailable()}
	}
	st := loadState()
	v := View{On: true, URL: c.URL, User: c.User, PasswordSet: c.Password != "", PassphraseSet: c.Passphrase != "",
		Keys: c.Keys, Agents: c.Agents, Library: c.library(), Memory: c.memoryOn(), Error: st.Error, Notice: st.Notice,
		Skills: yes(c.Skills), MCP: yes(c.MCP),
		Providers: c.syncs("providers"), Settings: c.syncs("settings"), Profiles: c.syncs("profiles"),
		Kind: strings.ToLower(c.Kind()), Endpoint: c.Endpoint, Region: c.Region, PathStyle: c.PathStyle, UserAgent: c.UserAgent, Branch: c.Branch,
		GitName: c.GitName, GitEmail: c.GitEmail, CommitDefault: commitDefault,
		Auto: int(c.auto() / time.Minute), FollowServer: c.FollowServer, UsageDays: c.usageDays(), PageMB: c.pageMB(), Drive: GDriveAvailable(), Account: GDriveAccount(c.URL)}
	if st.Key == stateKey(c) {
		v.Last = st.Last
		v.Undo = st.Undo != "" && isFile(st.Undo)
		if a := st.Applied; a != nil && isFile(a.File) {
			v.Applied = &Applied{At: a.At, Parts: a.Parts}
		}
		if st.Error != "" {
			v.File = st.File
		}
		if c.Usage && st.Usage != nil {
			v.UsageError = st.Usage.Error
		}
		if v.UsageError == "" {
			v.UsageError = st.TitlesLeft
		}
		if c.syncs("providers") && st.Locals != nil && !st.Locals.Say.none() {
			v.Plugins = &st.Locals.Say
		}
		if c.Pages && st.Pages != nil && !st.Pages.Say.none() {
			v.PagesSaid = &st.Pages.Say
		}
		if c.library() {
			// one settled since (Update fetched the skill) isn't said
			v.LibraryLeft, v.LibraryProblems = st.LibraryLeft, said(library.Unsettled(st.LibraryProblems))
		}
		if !st.Last.IsZero() {
			if ps, err := provider.Stored(); err == nil {
				v.SignIn = provider.NotSignedIn(ps)
			}
		}
		v.Parked = st.Parked
		if c.SignIns {
			v.SignInsStay = st.SignInsStay
			// one a parked set offers is said there instead
			for _, p := range st.Parked {
				v.SignInsStay = slices.DeleteFunc(slices.Clone(v.SignInsStay), func(n string) bool { return slices.Contains(p.Subs, n) })
			}
			if len(v.SignInsStay) == 0 {
				v.SignInsStay = nil
			}
		}
	}
	v.Usage, v.SignIns, v.SignInsExcept, v.ProviderSettingsHere = c.Usage, c.SignIns, c.SignInsExcept, c.ProviderSettingsHere
	v.AgentFiles, v.Pages, v.SignInsPark = c.AgentFiles, c.Pages, c.SignIns && c.SignInsPark
	v.SessionTitles = c.sharesTitles()
	if c.Agents {
		v.Own = ownFields(st)
	}
	v.Container, v.AccountKey = c.azureView()
	if o := c.Other; o != nil {
		v.Other = &OtherView{Kind: strings.ToLower(o.config().Kind()), URL: o.URL, User: o.User, PasswordSet: o.Password != "",
			Endpoint: o.Endpoint, Region: o.Region, PathStyle: o.PathStyle, UserAgent: o.UserAgent, Branch: o.Branch, GitName: o.GitName, GitEmail: o.GitEmail}
		v.Other.Container, v.Other.AccountKey = o.config().azureView()
	}
	for kind, s := range c.Servers {
		if v.Servers == nil {
			v.Servers = map[string]OtherView{}
		}
		ov := OtherView{Kind: kind, URL: s.URL, User: s.User, PasswordSet: s.Password != "",
			Endpoint: s.Endpoint, Region: s.Region, PathStyle: s.PathStyle, UserAgent: s.UserAgent, Branch: s.Branch, GitName: s.GitName, GitEmail: s.GitEmail}
		ov.Container, ov.AccountKey = s.config().azureView()
		v.Servers[kind] = ov
	}
	return v
}

// azureView is an Azure Blob setup's container address, as the Settings
// form shows it, and whether its secret is the account's key; none for
// another kind.
func (c Config) azureView() (container string, accountKey bool) {
	if !c.Azure() {
		return "", false
	}
	_, key, _ := azureSecret(c.Password)
	return c.AzureContainerURL(), key != nil
}

var commitDefault = CommitAs{DefaultCommitName, DefaultCommitEmail}

// Dismiss clears the notice, and with a restore's, its undo.
func Dismiss() error {
	return locked(func() error {
		st := loadState()
		st.Notice, st.Undo = nil, "" // a restore's undo goes with its notice
		saveState(st)
		return nil
	})
}

func loadState() state {
	var st state
	if b, err := os.ReadFile(path("sync-state.json")); err == nil {
		json.Unmarshal(b, &st)
	}
	return st
}

// saveState writes st. loadState reads a file that doesn't parse as no
// state, which starts sync afresh and loses a restore's Undo and the Blind
// guard: such a file is kept aside first, and one that can't be isn't
// written over.
func saveState(st state) {
	if lastgood.KeepUnparsed(path("sync-state.json"), lastgood.Into[state]) != nil {
		return
	}
	b, _ := json.MarshalIndent(st, "", "  ")
	edit.WriteAtomic(path("sync-state.json"), b)
}

// stateKey is the setup the state is for: an S3 endpoint too, when there is one
func stateKey(c Config) string {
	k := c.URL
	if c.Endpoint != "" {
		k += "\x00" + c.Endpoint
	}
	if c.GitHub() {
		k += "\x00" + c.Branch
	}
	return sum([]byte(k + "\x00" + c.User + "\x00" + c.Passphrase))
}

// cacheName is the copy of the server's file as last read or written, kept
// readable by the user alone: a sync that finds it unchanged on the server
// but something changed here merges with it, rather than reading it again.
const cacheName = "sync-server" + backup.Ext

// read is a file read from the server, with its version.
type read struct {
	data []byte
	v    version
}

// remember keeps data as the server's file last seen.
func remember(data []byte) {
	if b, err := os.ReadFile(path(cacheName)); err == nil && sum(b) == sum(data) {
		return
	}
	os.MkdirAll(settings.Dir(), 0o755)
	if edit.WriteAtomic(path(cacheName), data) == nil {
		os.Chmod(path(cacheName), 0o600)
	}
}

// cached is the server's file as last seen, when it is the one hashed to
// want; nil when it isn't kept.
func cached(want string) []byte {
	b, err := os.ReadFile(path(cacheName))
	if err != nil || want == "" || sum(b) != want {
		return nil
	}
	return b
}

// keepDamaged writes a server file that couldn't be read aside under the
// sync folder, so the damage is inspectable rather than silently replaced.
// It keeps the newest few: a sync that rebuilds on every tick (a server
// that always answers the same unreadable way) would otherwise pile up a
// copy each time. The name is sorted by time, so the oldest are the first
// to go.
func keepDamaged(data []byte) { keepAside(data, "server-damaged", 3) }

// keepAside writes data under the sync folder as <time>-<tag>, keeping the
// newest n so tagged.
func keepAside(data []byte, tag string, n int) error {
	dir := path("sync")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	name := filepath.Join(dir, time.Now().Format("2006-01-02-150405")+"-"+tag+backup.Ext)
	if err := edit.WriteAtomic(name, data); err != nil {
		return err
	}
	os.Chmod(name, 0o600)
	old, _ := filepath.Glob(filepath.Join(dir, "*-"+tag+backup.Ext))
	slices.Sort(old) // names begin with the time, so oldest first
	for len(old) > n {
		os.Remove(old[0])
		old = old[1:]
	}
	return nil
}

func sum(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

var mu sync.Mutex

// Now syncs once; nothing when sync is off. Usage is shared at most every
// usageEvery.
func Now(ctx context.Context) error { return syncNow(ctx, false, "") }

// SyncNow is Now asked for: usage is shared whatever the time.
func SyncNow(ctx context.Context) error { return syncNow(ctx, true, "") }

// SyncPreviewed is SyncNow for what Preview told, its Token: when the
// sync would now do anything else, nothing is done, and it is
// ErrPlanChanged.
func SyncPreviewed(ctx context.Context, token string) error {
	if token == "" {
		return errors.New("no preview to sync")
	}
	return syncNow(ctx, true, token)
}

func syncNow(ctx context.Context, force bool, expect string) error {
	_, err := syncRun(ctx, force, expect, "")
	return err
}

// syncRun is syncNow taking the parked set of the computer take, when
// one is named (TakeParked): what putting it in came to.
func syncRun(ctx context.Context, force bool, expect, take string) (*provider.SignInsResult, error) {
	if _, ok := Load(); !ok { // off: no lock taken, so none made
		if take != "" {
			return nil, errors.New("sync is off")
		}
		return nil, nil
	}
	// a sync has no time to end in (see stallAfter), a wait for another's
	// does
	lctx, lcancel := context.WithTimeout(ctx, wait)
	unlock, err := lock(lctx)
	lcancel()
	if err != nil {
		return nil, err
	}
	defer unlock()
	mu.Lock()
	defer mu.Unlock()
	// read again under the lock: another magpie may have turned sync off,
	// or changed it, while this one waited
	c, ok := Load()
	if !ok {
		if take != "" {
			return nil, errors.New("sync is off")
		}
		return nil, nil
	}
	st := loadState()
	if st.Key != stateKey(c) { // another folder or passphrase: start afresh
		st = state{Key: stateKey(c), Brought: st.Brought, Replaced: st.Replaced, Own: st.Own, Follow: st.Follow, Here: st.Here, Settings: st.Settings, LibHere: st.LibHere}
	}
	if expect != "" { // what the user saw previewed, or nothing
		st.justRead = &read{}
		p, err := preview(ctx, c, st)
		if err != nil {
			return nil, err
		}
		if p.Token != expect {
			return nil, ErrPlanChanged
		}
	}
	st.take = take
	err = syncOnce(ctx, c, &st, nil)
	if errors.Is(err, errChanged) { // another computer got in between: again, over its version
		err = syncOnce(ctx, c, &st, nil)
	}
	took := st.took
	st.Error, st.File = "", nil
	var nb *notBackup
	if errors.As(err, &nb) {
		st.File = &nb.f
	}
	if err != nil {
		st.Error = err.Error()
	} else {
		st.Last = time.Now()
		shareUsage(ctx, c, &st, force)
		st.TitlesLeft = ""
		if err := takeTitles(ctx, c); err != nil {
			st.TitlesLeft = err.Error()
		}
		shareAgents(ctx, c, &st, force)
		shareLocals(ctx, c, &st, force)
		sharePages(ctx, c, &st, force)
	}
	saveState(st)
	return took, err
}

// maxWait is the longest Run waits for a server that is limiting requests
// and didn't say for how long; one that says is waited for as long as it
// asks, up to limitWait.
const (
	maxWait   = 30 * time.Minute
	limitWait = 6 * time.Hour
)

// backoff is how long Run waits after a sync that ended with err, the last
// wait having been prev: Every, but longer for a server limiting requests
// (429, 503) — as long as its Retry-After says, or else twice the last
// wait, up to maxWait — so that a limit is not run into again and again.
func backoff(err error, prev time.Duration) time.Duration { return backoffFrom(err, prev, Every) }

// backoffFrom is backoff for a sync every base.
func backoffFrom(err error, prev, base time.Duration) time.Duration {
	var rl *rateLimited
	if !errors.As(err, &rl) {
		return base
	}
	if rl.after > 0 {
		return min(max(rl.after, base), max(limitWait, base))
	}
	return min(max(2*prev, 2*base), max(maxWait, base))
}

// poll is how often Run looks at the setup: whether sync is on, by
// itself, and how often (#847). Looking costs no request. A var for tests.
var poll = time.Minute

// Run syncs a little after it starts and every AutoEvery after that, until
// ctx ends — less often while the server is limiting requests, and never
// while sync is set to run only when asked. A failure is logged once, not
// on every try.
func Run(ctx context.Context) { run(ctx, 20*time.Second) }

func run(ctx context.Context, first time.Duration) {
	t := time.NewTimer(first)
	defer t.Stop()
	last := ""
	var tried time.Time // the last sync Run made
	var gap time.Duration
	limited := false
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		t.Reset(poll)
		cfg, ok := Load()
		every := cfg.auto()
		if !ok || every == 0 {
			continue
		}
		// a server limiting requests is waited for as backoff says; else the
		// time set now, which may have changed since the last sync
		w := every
		if limited {
			w = max(gap, every)
		}
		if !tried.IsZero() && time.Since(tried) < w {
			continue
		}
		// no request is let stand still for long (stallAfter), but a large
		// backup on a slow line takes what it takes: only an hour ends it
		c, cancel := context.WithTimeout(ctx, time.Hour)
		err := Now(c)
		cancel()
		tried = time.Now()
		if msg := fmt.Sprint(err); err != nil && msg != last {
			log.Printf("syncing through %s: %s", cfg.Kind(), msg)
			last = msg
		} else if err == nil {
			last = ""
		}
		gap = backoffFrom(err, w, every)
		var rl *rateLimited
		limited = errors.As(err, &rl)
	}
}

func collect(c Config) (backup.Bundle, error) {
	b, err := backup.Collect(c.Keys, "magpie")
	if b.Settings == nil {
		s := settings.Load()
		b.Settings = &s
	}
	// a provider kept on this computer (Provider.OnThisDevice: marked so,
	// or on its loopback) never goes out
	b.Providers, b.Order = provider.SyncedOnly(b.Providers, b.Order)
	if !c.Agents {
		b.Agents = nil
	}
	if !c.library() {
		b.Library = nil
	}
	if !c.memoryOn() {
		b.Memory = nil
	}
	if err == nil && c.SignIns {
		if serr := backup.WithSignIns(&b); serr != nil {
			return b, fmt.Errorf("the sign-ins couldn't be read: %w", serr)
		}
		// the subscriptions left out here never go up
		out, oerr := c.signInsOut()
		if oerr != nil {
			return b, fmt.Errorf("the sign-ins couldn't be read: %w", oerr)
		}
		b.SignIns, _ = b.SignIns.Except(out)
		// and the ones a copy can't carry, kept for this computer alone
		if perr := withParked(c, &b); perr != nil {
			return b, fmt.Errorf("the sign-ins couldn't be read: %w", perr)
		}
	}
	if err == nil && c.AgentFiles {
		backup.WithAgentFiles(&b)
	}
	return b, err
}

// hashes is each part of b, hashed: what is compared to tell a change.
func hashes(b backup.Bundle) map[string]string {
	h := func(v any) string { j, _ := json.Marshal(v); return sum(j) }
	var s settings.Settings
	if b.Settings != nil {
		s = *b.Settings
	}
	s.KeepOwn(settings.Settings{}) // this computer's own: never synced
	settingsHash := h(s)
	if b.GatewayKeys != nil { // a missing store keeps older bundles' hash
		settingsHash = h([]any{s, *b.GatewayKeys})
		if b.AccountGroups != nil { // nor do older bundles without groups
			settingsHash = h([]any{s, *b.GatewayKeys, *b.AccountGroups})
		}
	}
	providers := []any{syncedProviders(b.Providers), b.Icons, syncedGroups(b.Groups)}
	if b.Searches != nil && len(*b.Searches) > 0 { // as before them, without one
		providers = append(providers, *b.Searches)
	}
	if len(b.Order) > 0 { // as before it, when never arranged
		providers = append(providers, map[string][]string{"order": b.Order})
	}
	if len(b.GroupOrder) > 0 { // as before it, when never arranged
		providers = append(providers, map[string][]string{"groupOrder": b.GroupOrder})
	}
	if b.AutoGroups != nil && !b.AutoGroups.Zero() { // as before them, when left as they come
		providers = append(providers, map[string]provider.AutoGroupChoices{"autoGroups": *b.AutoGroups})
	}
	if b.Plugins != nil && len(*b.Plugins) > 0 { // as before them, without one
		providers = append(providers, map[string][]plugin.Entry{"plugins": *b.Plugins})
	}
	if b.Proxies != nil && len(*b.Proxies) > 0 { // as before them, without one
		providers = append(providers, map[string][]settings.NamedProxy{"proxies": *b.Proxies})
	}
	lib := b.Library
	if lib != nil && lib.Subagents != nil && len(*lib.Subagents) == 0 { // as before them, without one
		c := *lib
		c.Subagents = nil
		lib = &c
	}
	if lib != nil && lib.Commands != nil && len(*lib.Commands) == 0 { // as before them, without one
		c := *lib
		c.Commands = nil
		lib = &c
	}
	if lib != nil && lib.Rules != nil && len(*lib.Rules) == 0 { // as before them, without one
		c := *lib
		c.Rules = nil
		lib = &c
	}
	if lib != nil && lib.Hooks != nil && len(*lib.Hooks) == 0 { // as before them, without one
		c := *lib
		c.Hooks = nil
		lib = &c
	}
	if lib != nil && lib.Plugins != nil && len(*lib.Plugins) == 0 { // as before them, without one
		c := *lib
		c.Plugins = nil
		lib = &c
	}
	if lib != nil && lib.SkillGroups != nil && len(*lib.SkillGroups) == 0 { // as before them, without one
		c := *lib
		c.SkillGroups = nil
		lib = &c
	}
	out := map[string]string{
		"providers": h(providers),
		"settings":  settingsHash,
		"profiles":  h(orEmpty(b.Profiles)),
		"agents":    h(orEmpty(b.Agents)),
		"library":   h(lib),
	}
	if b.SignIns != nil { // as before them, without them
		signIns := b.SignIns.Hashes()
		out["signins"] = h(signIns)
		if len(b.SignIns.Stay) > 0 || len(b.SignIns.Local) > 0 {
			out["signins"] = h([]any{signIns, b.SignIns.Stay, b.SignIns.Local})
		}
		if p := parkedHash(b.SignIns); p != nil { // as before them, without them
			out["signins"] = h([]any{signIns, b.SignIns.Stay, b.SignIns.Local, p})
		}
	}
	if b.Memory != nil { // as before it, without it
		out["memory"] = b.Memory.Hash()
	}
	if b.AgentFiles != nil { // as before them, without them
		out[agentFilesPart] = h(*b.AgentFiles)
	}
	return out
}

// syncedProviders is ps as they are compared: this computer's own fields,
// kept by Mirror and never synced, left out.
func syncedProviders(ps []provider.Provider) []provider.Provider {
	ps = slices.Clone(ps)
	for i := range ps {
		ps[i].KeepLogin, ps[i].KeepLoginAs, ps[i].SwitchOnly, ps[i].RestartApp = false, "", false, false
		ps[i].KeepSelf, ps[i].AutoSwitch, ps[i].AutoSwitchSet = false, false, false
		ps[i].SwitchNext = ""
		ps[i].PiAutoSwitch, ps[i].PiPool = false, nil
		ps[i].CodexContinue = ""
		ps[i].Isolated = false
		// when it was edited goes with a change, never makes one: a
		// bundle from before the stamps hashes as it did
		ps[i].Edited = time.Time{}
	}
	return ps
}

// syncedGroups is gs as they are compared and uploaded: this computer's
// own Routing-stage pin (First) and local reroute stamps (RoutedAt,
// BehindAt), kept by Mirror and never synced, left out.
func syncedGroups(gs []provider.Group) []provider.Group {
	gs = slices.Clone(gs)
	for i := range gs {
		gs[i].First, gs[i].RoutedAt, gs[i].BehindAt = "", time.Time{}, nil
	}
	return gs
}

// unset says whether b holds nothing of its own in part p: no provider,
// routing group, proxy, search API or plugin, settings as a new magpie
// has them with no gateway key or account group, no profile, a library
// with nothing in it (libraryUnset). A computer joining a folder whose
// file's part is unset is joining a folder whose first writer had none
// of that part, not one where it was removed (#5642): a part is said
// unset only when nothing a user made is in it, so a part with anything
// in it is merged as before. Every kind of thing a part carries counts,
// or a computer with only that kind (#8931: the library's environment
// variables) loses it to an empty computer that synced first. The
// agents' part is never unset: it holds the models every installed
// agent reads as it is now, set up or not.
func unset(b backup.Bundle, p string) bool {
	switch p {
	case "providers":
		// the providers' pictures and their order name providers: with
		// none, nothing of them is left to keep
		return len(b.Providers) == 0 && len(b.Groups) == 0 && (b.Proxies == nil || len(*b.Proxies) == 0) &&
			(b.Searches == nil || len(*b.Searches) == 0) && (b.Plugins == nil || len(*b.Plugins) == 0)
	case "settings":
		if b.GatewayKeys != nil && slices.ContainsFunc(*b.GatewayKeys, func(k access.Key) bool { return !k.LAN }) {
			return false // the LAN key is each computer's own default one
		}
		if b.AccountGroups != nil && len(*b.AccountGroups) > 0 {
			return false
		}
		var s settings.Settings
		if b.Settings != nil {
			s = *b.Settings
		}
		d := settings.Defaults()
		s.KeepOwn(settings.Settings{})
		d.KeepOwn(settings.Settings{})
		j, _ := json.Marshal(s)
		dj, _ := json.Marshal(d)
		return bytes.Equal(j, dj)
	case "profiles":
		return len(b.Profiles) == 0
	case "library":
		if b.Library == nil {
			return false // from a magpie before the library went: handled apart
		}
		return libraryUnset(b.Library)
	case agentFilesPart:
		return b.AgentFiles == nil || !slices.ContainsFunc(*b.AgentFiles, func(f library.AgentFile) bool { return len(f.Keys) > 0 })
	}
	return false
}

// libraryUnset says whether l has nothing the user put in it: no text,
// server, skill, skill group, subagent, command, rule, hook, environment
// variable, plugin, Claude plugin or billion-context file, memory left on
// and no set of instructions but the default one. What is left out holds
// nothing without those (the servers' icons, which agents the text goes
// to) or says how the bundle was made (NoAgents, Without).
// TestLibraryUnsetCountsEveryField fails on a field of library.Bundle
// added without being counted here or said to hold nothing of its own.
func libraryUnset(l *library.Bundle) bool {
	blank := func(m map[string]string) bool {
		for _, t := range m {
			if strings.TrimSpace(t) != "" {
				return false
			}
		}
		return true
	}
	in := l.Instructions
	// a set's sub-rules are the user's, empty or not (library/instr_pack.go)
	for _, m := range l.Subs {
		if len(m) > 0 {
			return false
		}
	}
	return blank(l.Texts) && blank(l.Extra) && !in.NoMemory &&
		!slices.ContainsFunc(in.Sets, func(s library.InstrSet) bool {
			return s.ID != "" && s.ID != "default" || s.Name != "" || s.File != "" || len(s.Subs) > 0
		}) &&
		len(l.MCP) == 0 && len(l.Skills) == 0 && lenOf(l.SkillGroups) == 0 &&
		lenOf(l.Subagents) == 0 && lenOf(l.Commands) == 0 && lenOf(l.Rules) == 0 && lenOf(l.Hooks) == 0 &&
		lenOf(l.Env) == 0 && lenOf(l.Plugins) == 0 &&
		(l.Bili == nil || strings.TrimSpace(*l.Bili) == "") && l.ClaudePlugins == nil
}

// lenOf is how many s holds, none when it is nil.
func lenOf[T any](s *[]T) int {
	if s == nil {
		return 0
	}
	return len(*s)
}

func orEmpty[V any](m map[string]V) map[string]V {
	if m == nil {
		return map[string]V{}
	}
	return m
}

// take puts from's part in to. The merged bundle is a sync one (BundleVersion):
// its per-part markers, not the whole-bundle Keys bit, say which part
// carries credentials, so a keyed providers upload no longer tells a reader
// the settings and the library came with keys too. If an older writer drops
// those markers, readers fall back to Keys even if the version stays 2.
func take(to *backup.Bundle, from backup.Bundle, part string) {
	// Preserve every legacy part's scope before a providers upload changes
	// Keys for older readers. An untouched nil marker would otherwise inherit
	// that new value and turn a redaction into a credential-bearing update.
	if to.ProvidersKeys == nil {
		to.ProvidersKeys = backup.Flag(to.Keys)
	}
	if to.SettingsKeys == nil {
		to.SettingsKeys = backup.Flag(to.Keys)
	}
	if to.LibraryKeys == nil {
		to.LibraryKeys = backup.Flag(to.Keys)
	}
	switch part {
	case "providers":
		keys := from.Keys || (from.ProvidersKeys != nil && *from.ProvidersKeys)
		ps := from.Providers
		if to.Keys || (to.ProvidersKeys != nil && *to.ProvidersKeys) {
			// Keep the server's secrets the upload hasn't: all its keys when
			// it was sent without, and an access key or balance token a
			// keyed one from an older magpie doesn't know (#1821).
			server := map[string]provider.Provider{}
			for _, p := range to.Providers {
				server[p.ID] = p
			}
			ps = slices.Clone(ps)
			for i, p := range ps {
				if k, ok := server[p.ID]; ok {
					ps[i] = provider.KeepSecrets(p, k, !keys && p.Key == "" && len(p.Keys) == 0)
				}
			}
		}
		searches := from.Searches
		if searches != nil && !keys && (to.Keys || (to.ProvidersKeys != nil && *to.ProvidersKeys)) && to.Searches != nil { // the same for the search APIs
			keys := map[string]provider.SearchAPI{}
			for _, a := range *to.Searches {
				keys[a.Vendor] = a
			}
			ss := slices.Clone(*searches)
			for i, a := range ss {
				ss[i].KeepKeysOf(keys[a.Vendor]) // those switched off too
			}
			searches = &ss
		}
		to.Providers, to.Icons, to.Groups, to.Searches, to.Order, to.GroupOrder = ps, from.Icons, syncedGroups(from.Groups), searches, from.Order, from.GroupOrder
		to.AutoGroups = from.AutoGroups
		to.Plugins = from.Plugins
		if from.Proxies != nil { // the saved proxies the providers name, their passwords as the keys are
			px := slices.Clone(*from.Proxies)
			if !keys && to.Proxies != nil && (to.Keys || (to.ProvidersKeys != nil && *to.ProvidersKeys)) {
				for i := range px {
					if j := slices.IndexFunc(*to.Proxies, func(o settings.NamedProxy) bool { return o.ID == px[i].ID }); j >= 0 {
						px[i].KeepSecretsOf((*to.Proxies)[j]) // an SSH proxy's key with its password
					}
				}
			}
			to.Proxies = &px
		}
		to.ProvidersKeys = backup.Flag(keys || (to.ProvidersKeys != nil && *to.ProvidersKeys))
		to.Keys = to.Keys || keys // the whole-bundle bit follows it, for a magpie that reads no per-part ones: it keeps the server's keys on its own upload then
	case "settings":
		keys := from.Keys || (from.SettingsKeys != nil && *from.SettingsKeys)
		s := from.Settings
		if s != nil && !keys && (to.Keys || (to.SettingsKeys != nil && *to.SettingsKeys)) && to.Settings != nil {
			// Sent without keys: keep the ones the server has, as for providers.
			copy := *s
			copy.LANKey, copy.LANKeyID = to.Settings.LANKey, to.Settings.LANKeyID
			copy.GitHubToken = to.Settings.GitHubToken
			// each with the server it goes to (backup.Restore)
			copy.BarkServer, copy.BarkKey = to.Settings.BarkServer, to.Settings.BarkKey
			copy.TelegramToken, copy.TelegramChat, copy.TelegramAPI, copy.DiscordWebhook = to.Settings.TelegramToken, to.Settings.TelegramChat, to.Settings.TelegramAPI, to.Settings.DiscordWebhook
			copy.PushoverToken, copy.PushoverUser = to.Settings.PushoverToken, to.Settings.PushoverUser
			copy.DingTalkWebhook, copy.DingTalkSecret, copy.ServerChanKey = to.Settings.DingTalkWebhook, to.Settings.DingTalkSecret, to.Settings.ServerChanKey
			copy.NtfyServer, copy.NtfyTopic, copy.NtfyToken = to.Settings.NtfyServer, to.Settings.NtfyTopic, to.Settings.NtfyToken
			copy.OTel.Headers = nil
			if strings.TrimRight(strings.TrimSpace(copy.OTel.Endpoint), "/") == to.Settings.OTel.Endpoint {
				copy.OTel.Headers = to.Settings.OTel.Headers
			}
			s = &copy
		}
		if s != nil {
			to.Settings = s
		}
		if keys && from.GatewayKeys != nil {
			to.GatewayKeys = from.GatewayKeys // an explicit empty store clears it
		}
		if keys && from.AccountGroups != nil {
			to.AccountGroups = from.AccountGroups
		}
		to.SettingsKeys = backup.Flag(keys || (to.SettingsKeys != nil && *to.SettingsKeys))
	case "profiles":
		to.Profiles = from.Profiles
	case "agents":
		to.Agents = from.Agents
	case "library":
		keys := from.Keys || (from.LibraryKeys != nil && *from.LibraryKeys)
		lib := from.Library
		// An empty secret is not a clear: a keyed computer's library holds
		// "" for a server it synced and never held a token for, and writes
		// that over the token the keyless computer that set it up has. The
		// server's value is kept for such an entry whatever the policy; a
		// server taken out here is gone, as a part's own clearing works.
		if lib != nil && (to.Keys || (to.LibraryKeys != nil && *to.LibraryKeys)) {
			lib = lib.WithSecrets(to.Library, backup.Secret)
		}
		to.Library = lib
		to.LibraryKeys = backup.Flag(keys || (to.LibraryKeys != nil && *to.LibraryKeys))
	case agentFilesPart:
		to.AgentFiles = takeAgentFiles(to.AgentFiles, from.AgentFiles)
	}
	to.Version = backup.BundleVersion // the merged bundle is a sync one, whatever the server's file was
}

// changed is when a part was last changed here, as its files say.
func changed(part string, keys bool) time.Time {
	mtime := func(p string) time.Time {
		if fi, err := os.Stat(p); err == nil {
			return fi.ModTime()
		}
		return time.Time{}
	}
	switch part {
	case "providers":
		return mtime(provider.Path())
	case "settings":
		m := mtime(settings.Path())
		if k := mtime(access.Path()); keys && k.After(m) {
			m = k
		}
		if g := mtime(access.GroupsPath()); keys && g.After(m) {
			m = g
		}
		return m
	case "profiles":
		return mtime(profile.Path())
	case "library":
		return library.Changed()
	case agentFilesPart:
		return library.AgentFilesChanged()
	}
	var t time.Time
	for _, a := range agent.Detected() {
		if m := mtime(a.Path); m.After(t) {
			t = m
		}
	}
	return t
}

// bringBack is bring for a copy kept on this computer, as an undo puts it
// back: the providers' and groups' orders as the copy had them, none too
// (ManTouMT, #9123). bring keeps the order here where another computer's
// says none, which from a copy of this one's is the order never arranged.
func bringBack(kept backup.Bundle, part string, own map[string]bool) error {
	if err := bring(kept, part, own); err != nil || part != "providers" {
		return err
	}
	return errors.Join(provider.PutBackOrder(kept.Order), provider.PutBackGroupOrder(kept.GroupOrder))
}

// bring puts the server's part in here: providers and profiles mirrored,
// so what went elsewhere goes here too. The providers here keep their
// settings when own has them (withSettings).
func bring(b backup.Bundle, part string, own map[string]bool) error {
	switch part {
	case "providers":
		// the saved proxies first: the providers' "@id" choices name them,
		// merged as a backup's are (settings.MergeProxies), their passwords
		// when the providers' keys came (#8634)
		if b.Proxies != nil {
			if err := settings.RestoreProxies(*b.Proxies, providersKeys(b)); err != nil {
				return fmt.Errorf("putting the saved proxies in: %w", err)
			}
		}
		for name, data := range b.Icons {
			if f := provider.IconFile(name); f != "" && len(data) <= provider.MaxIcon {
				if _, err := os.Stat(f); err != nil {
					os.MkdirAll(filepath.Dir(f), 0o755)
					edit.WriteAtomic(f, data)
				}
			}
		}
		mirror := provider.Mirror
		if own[settingsOwn] {
			mirror = provider.MirrorKeepingSettings
		}
		if err := mirror(b.Providers, b.Groups); err != nil {
			return err
		}
		if err := provider.MirrorOrder(b.Order); err != nil {
			return err
		}
		if err := provider.MirrorGroupOrder(b.GroupOrder); err != nil {
			return err
		}
		if b.AutoGroups != nil { // nil from a magpie before them: the choices here stay
			if err := provider.MirrorAutoGroupChoices(*b.AutoGroups); err != nil {
				return err
			}
		}
		// the plugins the providers come from, added here; never taken
		// away, and one that can't be added is said, not a failed sync
		if b.Plugins != nil {
			if _, failed := addPlugins(*b.Plugins); len(failed) > 0 {
				for spec, err := range failed {
					log.Printf("sync: plugin %s: %s", spec, err)
				}
			}
		}
		if b.Searches == nil { // from a magpie before them: the ones here stay
			return nil
		}
		return provider.MirrorSearchAPIs(*b.Searches)
	case "settings":
		_, err := backup.Restore(b, backup.Parts{Settings: true})
		return err
	case "profiles":
		here, err := profile.Load()
		if err != nil {
			return err
		}
		for name := range here {
			if _, ok := b.Profiles[name]; !ok {
				if err := profile.Delete(name); err != nil {
					return err
				}
			}
		}
		_, err = backup.Restore(b, backup.Parts{Profiles: true})
		return err
	case "agents":
		_, err := backup.Restore(b, backup.Parts{Agents: true})
		return err
	case "library":
		_, err := bringLibrary(b, own)
		return err
	case agentFilesPart:
		if b.AgentFiles == nil {
			return nil
		}
		r, err := library.PutAgentFiles(*b.AgentFiles)
		if err == nil && r != nil {
			for _, p := range r.Problems {
				log.Printf("sync: %s's settings: %s", p.Agent, p.Error)
			}
		}
		return err
	}
	return nil
}

// providersKeys is whether b's providers part carries its credentials.
func providersKeys(b backup.Bundle) bool {
	return b.Keys || (b.ProvidersKeys != nil && *b.ProvidersKeys)
}

// healProxies is whether this sync must put the server's saved proxies in
// though nothing changed: the last ones, from a magpie before #8634,
// brought providers in without them (state.Proxies).
func healProxies(c Config, st *state) bool {
	return !st.Proxies && st.Local != nil && c.syncs("providers")
}

// takeAgentFiles is from's agents' settings over to's, an agent's that
// couldn't be read where from was collected kept as to has it: unknown
// there is not gone.
func takeAgentFiles(to, from *[]library.AgentFile) *[]library.AgentFile {
	if from == nil {
		return to
	}
	out := slices.Clone(*from)
	for i, f := range out {
		if !f.Unread || to == nil {
			continue
		}
		if j := slices.IndexFunc(*to, func(t library.AgentFile) bool { return t.Agent == f.Agent }); j >= 0 {
			out[i] = (*to)[j]
		}
	}
	return &out
}

// bringLibrary puts the library b carries here, and says what of it
// couldn't be: a skill not fetched from its source yet, one kept as it was
// changed here (library.Put). The parts own keeps here stay as they are.
func bringLibrary(b backup.Bundle, own map[string]bool) ([]library.Problem, error) {
	b.Library = b.Library.Leaving(libOf(own)...)
	r, err := backup.Restore(b, backup.Parts{Library: true})
	return r.LibraryProblems, err
}

// said is library problems as the Settings page says them: "pdf: why".
func said(probs []library.Problem) []string {
	var out []string
	for _, p := range probs {
		_, name, ok := strings.Cut(p.What, ":")
		if !ok {
			name = p.What
		}
		out = append(out, name+": "+p.Error)
	}
	return out
}

// leftOut is the skills and plugins whose files this computer's library
// leaves out of a sync, too big for it (library.Collect), or doesn't have
// as another computer left them out (library.Skill's Missing). A skill
// carried as its source isn't: each computer fetches it from there.
func leftOut(l *library.Bundle) []string {
	if l == nil {
		return nil
	}
	var names []string
	for _, s := range l.Skills {
		if len(s.Left) > 0 && !s.Fetch {
			names = append(names, s.Name)
		}
	}
	if l.Plugins != nil {
		for _, p := range *l.Plugins {
			if len(p.Left) > 0 {
				names = append(names, p.Name)
			}
		}
	}
	return names
}

// keepUnseenGatewayKeys puts the gateway keys this computer holds that the
// folder's store has never seen into the store a first sync is about to
// bring in (#1714, 8ugMak1r). The store rides the settings part, so a
// computer joining a folder whose store has none of its keys would have
// them replaced — credentials the folder never held a chance to revoke. A
// key the folder holds by id or by value is the folder's, and its copy
// wins; the default key (LAN) follows the folder's settings either way.
// This runs on the first sync alone: afterwards absence from a store this
// computer has seen means a removal, which must go from every computer.
func keepUnseenGatewayKeys(remote *backup.Bundle, local backup.Bundle) {
	// the account groups this computer's keys may name, by id, the same
	// way (LeiWang_2000 on X): one the folder holds is the folder's
	if local.AccountGroups != nil && len(*local.AccountGroups) > 0 {
		if remote.AccountGroups == nil {
			remote.AccountGroups = &[]access.AccountGroup{}
		}
		for _, g := range *local.AccountGroups {
			if !slices.ContainsFunc(*remote.AccountGroups, func(o access.AccountGroup) bool { return o.ID == g.ID }) {
				*remote.AccountGroups = append(*remote.AccountGroups, g)
			}
		}
	}
	if local.GatewayKeys == nil || len(*local.GatewayKeys) == 0 || remote.GatewayKeys == nil {
		return
	}
	seen := map[string]bool{}
	for _, k := range *remote.GatewayKeys {
		seen[k.ID], seen[k.Secret] = true, true
	}
	for _, k := range *local.GatewayKeys {
		if k.LAN || k.Secret == "" || seen[k.ID] || seen[k.Secret] {
			continue
		}
		*remote.GatewayKeys = append(*remote.GatewayKeys, k)
		seen[k.ID], seen[k.Secret] = true, true
	}
}

// syncOnce syncs once. With pv, it is a preview: the server's file is
// read whole, what the sync would do is told in pv, and nothing is changed
// here or on the server.
func syncOnce(ctx context.Context, c Config, st *state, pv *Plan) error {
	d, err := newRemote(c)
	if err != nil {
		return err
	}
	// the file only if it changed since the last sync: one unchanged costs
	// a request, not a download. One read in full moments ago in this run
	// (st.justRead) is asked for only if it changed since that read.
	have, jr := st.Server, st.justRead
	if jr != nil && jr.data != nil && jr.v.conditions() != nil {
		have = jr.v
	}
	data, ver, err := d.get(ctx, have)
	unchanged := errors.Is(err, errNotModified)
	if unchanged && have != st.Server { // the file just read: as if read again
		data, ver, err, unchanged = jr.data, jr.v, nil, false
	}
	if err != nil && !unchanged {
		return err
	}
	if jr != nil && data != nil {
		jr.data, jr.v = data, ver
	}
	// a blind write read back: the server still has it, or another
	// computer's write went over it (blind)
	if b := st.Blind; b != nil {
		if !unchanged && sum(data) != b.Sum {
			st.Remote, st.Local = b.Remote, b.Local
			st.SignIns = nil // what went up may be gone: nothing is taken for removed
			st.Plugins = nil
		}
		st.Blind = nil
	}
	local, err := collect(c)
	if err != nil {
		return err
	}
	// An agent field picked here after a sync set it is this computer's
	// own from now on (own.go). prev is the own fields the last sync's
	// hashes left out, so this one's compare with them alike: a field
	// owned now is a change here, never a change on both sides. own is
	// every field kept here this time, and after what the next sync's
	// hashes leave out: none of them, once Settings gave them back.
	// An agent whose picks stay here (hereOf) is own in every field, as
	// the last sync had it in prev, as it is now in keep and afterW.
	// The providers' settings kept here (Config.ProviderSettingsHere) are
	// own the same way, as the last sync had them in prev (st.Settings).
	// So are the library's parts left out here (Config.libOff, st.LibHere).
	prev := withLib(withSettings(withHere(maps.Clone(st.Own), st.Here), st.Settings), st.LibHere)
	if c.Agents {
		noticeOwn(st, local.Agents)
	}
	own, after := st.Own, st.Own
	follow := st.Follow && len(own) > 0 && c.Agents
	if follow {
		after = nil
	}
	st.Follow = false
	kept := hereOf(c, local)
	libOff := c.libOff()
	moved := !slices.Equal(kept, st.Here) || st.Settings != c.ProviderSettingsHere || !slices.Equal(libOff, st.LibHere)
	keep, afterW := withLib(withSettings(withHere(own, kept), c.ProviderSettingsHere), libOff), withLib(withSettings(withHere(after, kept), c.ProviderSettingsHere), libOff)
	if c.syncs("providers") {
		// the providers kept here: the server's copies of them go up as
		// they were, never without them (keepTheirsOfHere)
		ids, err := provider.KeptHere()
		if err != nil {
			return err
		}
		keep = withProviders(keep, ids)
	}
	L := hashesOwn(local, prev)
	// parts left out at the last sync and synced now: joined again
	var rejoin []string
	for _, p := range st.Off {
		if slices.Contains(Parts, p) && c.syncs(p) {
			rejoin = append(rejoin, p)
		}
	}
	// a part of the library left out at the last sync and synced now:
	// the library joins again, that part by name (turnedOn, below)
	if c.library() && !slices.Contains(rejoin, "library") && len(turnedOn(st.LibHere, libOff)) > 0 {
		rejoin = append(rejoin, "library")
	}
	// a state written before Off was recorded (#3356): the last sync left
	// a part out but wrote no mark of it, and all it left of the part here
	// is the nothing-hash a left-out part carries. One that holds something
	// of its own now joins like one turned back on, its older content never
	// taken as a change here over the server's newer one.
	nothing := hashes(backup.Bundle{})
	for _, p := range Parts {
		if !c.syncs(p) || slices.Contains(rejoin, p) || st.Local == nil {
			continue
		}
		if st.Local[p] == nothing[p] && L[p] != st.Local[p] && !unset(local, p) {
			rejoin = append(rejoin, p)
		}
	}
	if unchanged {
		st.ended(ctx, d) // the server's file is the one last read whole
		if maps.Equal(L, st.Local) && !follow && !moved && len(rejoin) == 0 && !healProxies(c, st) && st.take == "" {
			if pv != nil && c.SignIns {
				pv.SignInsStay = slices.Clone(st.SignInsStay)
			}
			return nil // nothing changed on either side
		}
		// changed here: merged with the server's file as last seen, or,
		// when that copy is gone, with the file read again
		if data = cached(st.Sum); data == nil {
			if data, ver, err = d.get(ctx, version{}); err != nil {
				return err
			}
		}
	}
	etag := ver.ETag
	rebuilt := false // a damaged server file replaced by this computer's merge
	// push writes b over etag; were, as the parts on the server and here
	// were before it, is kept when the write is blind
	// over is the server's file the write goes over, hashed: "" for none.
	push := func(b backup.Bundle, etag, over string, were blind) error {
		b.Created, b.App = time.Now().UTC(), "magpie"
		sealed, err := backup.Seal(b, c.Passphrase)
		if err != nil {
			return err
		}
		// A write cut off on the way — magpie quitting for an update
		// mid-upload, a dropped line — can leave the server half of it
		// under the real name, and no check after the write runs (#8129).
		// What it was is saved before it starts, the state with it, so the
		// next run can tell that half file for this computer's own, even
		// after a quit that never got to save the state at the end.
		st.Sending = sendingOf(sealed, over)
		saveState(*st)
		v, err := d.put(ctx, sealed, etag)
		if errors.Is(err, errChanged) {
			// refused whole: nothing of this write is on the server
			st.ended(ctx, d)
		}
		if err != nil {
			return err
		}
		st.Sending = nil
		st.Sum, st.Server, st.Remote = sum(sealed), v, hashesOwn(b, afterW)
		if v.Blind {
			were.Sum = st.Sum
			st.Blind = &were
		}
		remember(sealed)
		return nil
	}
	// This computer's first write to the server, cut off on the way
	// (#8129): nothing was there before it, so nothing but this write is
	// lost, and it is made again over the half file, as the first one.
	firstOver := ""
	if data != nil && pv == nil && !c.FollowServer && st.Sending != nil && st.Sending.Over == "" && st.Sending.cut(data) {
		if len(data) > 0 {
			keepDamaged(data)
		}
		data, firstOver = nil, ver.ETag
	}
	if data == nil && c.FollowServer {
		return errNothingToFollow
	}
	if data == nil && pv != nil {
		pv.Empty = true
		for _, p := range c.Synced() {
			pv.Parts = append(pv.Parts, PartPlan{Part: p, Do: "up"})
		}
		return nil
	}
	if data == nil { // nothing there yet: this computer's setup is the first
		// the parts not synced go as unset, never this computer's (only)
		if err := push(c.only(local), firstOver, "", blind{}); err != nil {
			return err
		}
		st.Own, st.Here, st.Settings, st.LibHere = after, kept, c.ProviderSettingsHere, libOff
		st.Proxies = c.syncs("providers")
		st.Local = hashesOwn(local, afterW)
		st.SignIns = nil
		st.SignInsStay, st.SignInsKept, st.Parked = nil, nil, nil
		if c.SignIns {
			st.SignIns = local.SignIns.Hashes()
			st.SignInsKept = local.SignIns.Kept()
		}
		st.Plugins, st.PluginsStay = nil, nil
		if c.syncs("providers") {
			st.Plugins = pluginNames(local.Plugins)
		}
		st.Off = c.left()
		st.LibraryLeft = nil
		if c.library() {
			st.LibraryLeft = leftOut(local.Library)
		}
		return nil
	}
	if sum(data) == st.Sum && maps.Equal(L, st.Local) && !follow && !moved && len(rejoin) == 0 && !healProxies(c, st) && st.take == "" {
		st.ended(ctx, d)
		st.Server = ver
		remember(data)
		if pv != nil && c.SignIns {
			pv.SignInsStay = slices.Clone(st.SignInsStay)
		}
		return nil // nothing changed on either side
	}
	remote, err := backup.Open(data, c.Passphrase)
	if errors.Is(err, backup.ErrPassphrase) {
		return errors.New("the passphrase doesn't open the file on the server: it was sealed with another one; use the passphrase set on your other computers")
	}
	if err != nil {
		// The server's file can't be read as a backup: a write a relay or
		// tunnel cut short, or one damaged since. Failing here would stop
		// every sync after, because this computer's own setup is fine and
		// could never be pushed over the unreadable file. But rebuilding
		// must not lose another computer's newer setup that the damaged
		// write swallowed, so this is not a place to push this computer's
		// bundle as it is. It is a place to fall back to the last good copy
		// of the server's file — the one this computer read whole before it
		// broke — and merge over it as a normal sync would. That needs three
		// things to hold, and any one missing means the error stands:
		//   - this computer has synced before (st.Local): a fresh one has no
		//     last-good copy and no right to rebuild what it never saw;
		//   - the cached copy is the file this sync hashed (sum == st.Sum),
		//     so it is the version the damage replaced, not some older one;
		//   - the body really reads as a damaged backup, not as some other
		//     answer a server gave (a captive portal's page): a body that
		//     isn't backup-shaped at all is its own error, never rebuilt.
		// The merge then runs with the cached copy as the remote and the
		// damaged file's ETag as the version to replace, so the push is
		// still checked against the server and another computer's parts
		// survive the way they would on any sync.
		// A computer following the server never writes it, a rebuild
		// included: the computer it follows, or Upload, replaces the file.
		// Or the damaged body is this computer's own write over that very
		// version, cut off before it ended (#8129: magpie quit for an
		// update mid-upload): the write was a merge over the cached copy,
		// and the merge below makes it again, so nothing goes that the
		// write, had it ended, would have kept. Its head ties it to that
		// one write as the prefix check does, so another computer's cut is
		// never taken for it: that one stays an error here. A cut before
		// the head ends, empty included (a server that makes the file as
		// the write begins and keeps none of a dropped one: Koofr), is
		// taken for this write's too, while the record stands: any read of
		// the server's file whole since ends it (state.ended), and another
		// computer writes only over a file it read whole, so the case left
		// is a write of this computer's that never reached the server with
		// another's cut after it, before this computer read again. A server
		// that writes through a temporary file (dav.go) leaves no cut under
		// the real name at all.
		mine := st.Sending.cut(data) && st.Sending.Over == st.Sum
		if !(errors.Is(err, backup.ErrCorrupt) || mine && errors.Is(err, backup.ErrNotBackup)) || st.Local == nil || c.FollowServer || pv != nil {
			return described(c, data, err)
		}
		good := cached(st.Sum) // the version this computer last read whole
		// The damaged body must be that version cut short — a prefix of it,
		// which is what a relay that stops a long write leaves. But Seal
		// writes with json.MarshalIndent, so every version starts with the
		// same constant head up to the salt; a body cut inside that head is a
		// prefix of every version, including an out-of-date computer's older
		// cached copy. So the prefix check alone lets that computer rebuild
		// and drop a newer one's data. Only a body reaching past the random
		// fields — to the "data" key that follows them — is tied to the one
		// version it was cut from. Requiring it keeps an out-of-date computer
		// from rebuilding (its copy isn't the version that broke, so the body
		// isn't its prefix and the error stands), and a body cut before the
		// random fields stays an error for every computer, even the one that
		// saw the good version: better to fail loud than rebuild blind. A
		// sealed file holds a whole setup — hundreds of bytes at its very
		// smallest — and a relay cuts a real write deep into the data, well
		// past "data", so legit rebuilds still go.
		if good == nil || !mine && (!bytes.HasPrefix(good, data) || len(data) <= bytes.Index(good, []byte(`"data"`))) {
			return described(c, data, err)
		}
		remote, err = backup.Open(good, c.Passphrase)
		if err != nil {
			return err
		}
		if len(data) > 0 {
			keepDamaged(data) // the unreadable body, kept aside before it is replaced
		}
		data = good
		rebuilt = true // push the merged result even if it matches the cached copy
	} else {
		st.ended(ctx, d) // the server's file reads whole
	}
	// R compares with the last sync as its hashes were; Rafter is the
	// server's file as this sync leaves it read, both before the merge
	// below changes remote (a join's unseen gateway keys)
	R, Rafter := hashesOwn(remote, prev), hashesOwn(remote, afterW)
	first := st.Local == nil
	// plugins removed on one side since the last sync: gone from the other
	// too, and not brought back by the part that carries them
	// providers not synced: their plugins neither (they ride that part)
	var goneHere, goneThere, staying []string
	if c.syncs("providers") {
		goneHere, goneThere = pluginPlan(st.Plugins, local.Plugins, remote.Plugins)
		// but not one that serves a provider kept on this computer
		if staying, goneThere, err = pluginsStaying(st.PluginsStay, goneThere, local.Plugins, remote.Plugins); err != nil {
			return err
		}
	}
	if len(goneHere) > 0 && remote.Plugins != nil {
		kept := without(*remote.Plugins, goneHere)
		remote.Plugins = &kept
	}
	merged := remote
	// the server's file as the last sync left it, for joining providers
	// changed on both sides
	base, joinable := backup.Bundle{}, false
	if !first && L["providers"] != R["providers"] && L["providers"] != st.Local["providers"] && R["providers"] != st.Remote["providers"] {
		base, joinable = lastSeen(c, st, prev)
	}
	var bringIn, here, there []string
	for _, p := range c.parts() {
		if L[p] == R[p] || !c.syncs(p) {
			continue
		}
		if p == "library" && remote.Library == nil { // from a magpie before the library went: this computer's goes up
			take(&merged, local, p)
			keepServersOwn(&merged, remote, keep, p)
			continue
		}
		if p == agentFilesPart && remote.AgentFiles == nil { // no computer sent them yet: this one's go up
			if !c.FollowServer {
				take(&merged, local, p)
			}
			continue
		}
		lc := !first && L[p] != st.Local[p]
		rc := first || R[p] != st.Remote[p]
		again := !first && slices.Contains(rejoin, p)
		if again {
			// synced again after it was left out: each side's own counts
			// as changed there, as on joining; a side with none of its own
			// takes the other's (#5642), both with some, the newer stays
			lc, rc = !unset(local, p), !unset(remote, p)
			if !lc && !rc {
				lc, rc = true, true
			}
		}
		if c.FollowServer {
			// following the server: what changed on either side is the
			// server's, a change here kept aside first. A part the server's
			// file holds nothing of on joining is left as it is here
			// (#5642): nothing has been set there to follow yet.
			if remote.Library == nil && p == "library" || (first || again) && unset(remote, p) && !unset(local, p) {
				continue
			}
			if lc || rc {
				bringIn = append(bringIn, p)
			}
			if lc || first {
				here = append(here, p)
			}
			continue
		}
		switch {
		case lc && !rc:
			take(&merged, local, p)
			keepServersOwn(&merged, remote, keep, p)
		case rc && !lc && first && unset(remote, p) && !unset(local, p):
			// Joining a file whose part holds nothing of its own (its
			// first writer had no providers, no settings of its own, an
			// empty library): what this computer has goes up, never the
			// empty part down over it (#5642: three computers syncing the
			// library, and the one with providers and routing groups lost
			// them to a fresh one that wrote the file first). After the
			// join, a part emptied on purpose spreads as before.
			take(&merged, local, p)
			keepServersOwn(&merged, remote, keep, p)
			there = append(there, p)
		case rc && !lc:
			if first && p == "settings" {
				keepUnseenGatewayKeys(&remote, local)
			}
			bringIn = append(bringIn, p)
			if first {
				here = append(here, p)
			}
		case lc && rc && p == "providers" && !again && joinable:
			// both: joined provider by provider, each user's edit kept
			// over magpie's own changes, the newer edit over the older
			// (join.go)
			j := joinProviders(base, local, remote, afterW, changed(p, c.Keys), remote.Created)
			take(&merged, j.mix, p)
			keepServersOwn(&merged, remote, keep, p)
			if j.fromThere {
				remote = withProvidersOf(remote, merged)
				bringIn = append(bringIn, p)
			}
			if j.lostHere {
				here = append(here, p)
			}
			if j.lostThere {
				there = append(there, p)
			}
		case lc && rc: // both: the newer stays
			if changed(p, c.Keys).After(remote.Created) {
				take(&merged, local, p)
				keepServersOwn(&merged, remote, keep, p)
				there = append(there, p)
			} else {
				bringIn = append(bringIn, p)
				here = append(here, p)
			}
		}
	}
	// the library's parts turned back on here (skills, MCP servers) join
	// by name, whichever side's library is newer: what this computer kept
	// while they were left out and what the others have both stay, this
	// computer's on a name both have. What comes of it is brought here
	// and goes up.
	if back := turnedOn(st.LibHere, libOff); len(back) > 0 && c.syncs("library") && !c.FollowServer && remote.Library != nil {
		lib := local.Library
		if slices.Contains(bringIn, "library") {
			lib = remote.Library
		}
		for _, part := range back {
			if j := library.Joined(part, local.Library, remote.Library); j != nil {
				lib = lib.Leaving(part).With(part, j)
				merged.Library = merged.Library.Leaving(part).With(part, j)
			}
		}
		if lib != nil {
			remote.Library = lib
			if !slices.Contains(bringIn, "library") {
				bringIn, here = append(bringIn, "library"), append(here, "library")
			}
		}
	}
	if pv != nil {
		return previewed(pv, c, local, remote, merged, bringIn, here, there, goneThere, st.SignIns, st.SignInsKept)
	}
	var saved string
	if len(here)+len(there) > 0 {
		dir := path("sync")
		os.MkdirAll(dir, 0o700)
		stamp := time.Now().Format("2006-01-02-150405")
		if len(here) > 0 {
			if b, err := backup.Seal(local, c.Passphrase); err == nil {
				edit.WriteAtomic(filepath.Join(dir, stamp+"-this-computer"+backup.Ext), b)
			}
		}
		if len(there) > 0 {
			edit.WriteAtomic(filepath.Join(dir, stamp+"-server"+backup.Ext), data)
		}
		saved = dir
	}
	// what is here before the server's parts come in, sealed with the
	// keys, for UndoSync; a copy that can't be kept stops nothing
	var before string
	if len(bringIn) > 0 {
		var err error
		if before, err = keepSealed(c, "before-sync"); err != nil {
			log.Printf("sync: keeping this computer's setup before bringing in %v: %v", bringIn, err)
		}
	}
	broughtLib := false
	for _, p := range bringIn {
		if p == "agents" {
			got, err := bringAgents(remote.Agents, afterW)
			broughtIn(st, got)
			if err != nil {
				return fmt.Errorf("bringing in the %s: %w", p, err)
			}
			continue
		}
		if p == "library" {
			probs, err := bringLibrary(remote, afterW)
			st.LibraryProblems, broughtLib = probs, true
			if err != nil {
				return fmt.Errorf("bringing in the %s: %w", p, err)
			}
			continue
		}
		if err := bring(remote, p, afterW); err != nil {
			return fmt.Errorf("bringing in the %s: %w", p, err)
		}
	}
	// the saved proxies an older magpie's syncs left out (#8634), put in
	// once when the providers aren't brought in now, which puts them in
	healed := false
	if healProxies(c, st) && remote.Proxies != nil && !slices.Contains(bringIn, "providers") {
		if err := settings.RestoreProxies(*remote.Proxies, providersKeys(remote)); err != nil {
			return fmt.Errorf("putting the saved proxies in: %w", err)
		}
		healed = true
	}
	if c.syncs("providers") {
		st.Proxies = true
	}
	if follow && c.Agents && !slices.Contains(bringIn, "agents") {
		// the fields given back to sync take the server's values, the
		// agents' other fields left as they are here
		fields := map[string]string{}
		for k := range own {
			if v, ok := remote.Agents[k]; ok {
				fields[k] = v
			}
		}
		got, err := bringAgents(fields, nil)
		broughtIn(st, got)
		if err != nil {
			return fmt.Errorf("bringing in the agents: %w", err)
		}
	}
	st.Own, st.Here, st.Settings, st.LibHere, R = after, kept, c.ProviderSettingsHere, libOff, Rafter
	// the plugins the other computers removed, removed here as Settings
	// removes one; one that can't be (its agent is on magpie) is tried
	// again at the next sync, and isn't sent up meanwhile
	var stuck []string
	for _, name := range goneThere {
		if err := removePlugin(name); err != nil {
			log.Printf("sync: removing plugin %s, which another computer removed: %v", name, err)
			stuck = append(stuck, name)
		}
	}
	if gone := slices.Concat(goneHere, goneThere, staying); len(gone) > 0 && merged.Plugins != nil {
		kept := without(*merged.Plugins, gone)
		merged.Plugins = &kept
	}
	// the server's file is in; what is pushed next counts as changed here
	// until the push is done
	if len(bringIn) > 0 || follow || len(goneThere) > 0 || healed {
		if local, err = collect(c); err != nil {
			return err
		}
		// the server's agents' settings are put in without taking a key
		// out here, so what this computer has of its own besides goes up
		// with them, for the others
		if slices.Contains(bringIn, agentFilesPart) && !c.FollowServer {
			take(&merged, local, agentFilesPart)
		}
	}
	// a part of the library another computer left out of a file that
	// never had it: this computer's goes up, when it syncs that part
	if c.syncs("library") && !c.FollowServer {
		fillLibrary(&merged, local, libOff)
	}
	// the sign-ins, when they go: merged one by one, the later renewed of
	// each account staying, and what came from the server put in here
	// without writing over what changed here meanwhile
	var shared map[string]string
	var signInsStay []string
	if c.SignIns {
		var plan provider.SignInPlan
		// the server's of the subscriptions left out here: not put in
		// here, and going on up as they were, for the others
		out, err := c.signInsOut()
		if err != nil {
			return err
		}
		theirs, held := remote.SignIns.Except(out)
		theirs = theirs.LetGo(letGo(st.SignInsKept, local.SignIns))
		merged.SignIns, plan, shared = provider.MergeSignIns(local.SignIns, theirs, st.SignIns)
		merged.SignIns = merged.SignIns.With(held)
		res, err := provider.ApplySignIns(plan)
		if err != nil {
			return fmt.Errorf("bringing in the sign-ins: %w", err)
		}
		signInsStay = res.Stay
		if !plan.Empty() {
			if local, err = collect(c); err != nil {
				return err
			}
		}
	}
	// the sign-ins kept in the file for one computer alone: carried
	// beside the merge, which leaves them out; looked at whether or not
	// sign-ins sync here, so a set taken from here is let go all the same
	var parked []Parked
	if remote.SignIns != nil || local.SignIns != nil || st.take != "" || len(st.Took) > 0 {
		changedHere, err := park(c, st, local.SignIns, remote.SignIns, &merged)
		if err != nil {
			return fmt.Errorf("the sign-ins kept for one computer: %w", err)
		}
		if changedHere {
			if local, err = collect(c); err != nil {
				return err
			}
			parkOwn(c, local.SignIns, &merged)
		}
		parked = offers(c, merged.SignIns)
	}
	// memory, when it goes: merged memory by memory (memory.Combine),
	// what the server has put in here, and both sides' going up
	if c.memoryOn() && (local.Memory != nil || remote.Memory != nil) {
		merged.Memory = memory.Combine(local.Memory, remote.Memory)
		changed, err := memory.Put(remote.Memory)
		if err != nil {
			return fmt.Errorf("bringing in memory: %w", err)
		}
		if changed {
			// the agents' instructions given what came, as after a change
			// the user made to memory
			if _, err := library.PublishMemory(false); err != nil {
				log.Printf("sync: memory digest: %v", err)
			}
			if local, err = collect(c); err != nil {
				return err
			}
		}
	}
	now := hashesOwn(local, afterW)
	M, pending := hashesOwn(merged, afterW), map[string]string{}
	for _, p := range append(slices.Clone(Parts), "signins", "memory", agentFilesPart) {
		if _, ok := now[p]; !ok && (p == "signins" || p == "memory" || p == agentFilesPart) {
			continue
		}
		pending[p] = now[p]
		if M[p] != R[p] && st.Local != nil {
			pending[p] = st.Local[p]
		}
	}
	st.Local, st.Sum, st.Server, st.Remote = pending, sum(data), ver, R
	remember(data)
	if len(here)+len(there) > 0 {
		st.Notice = &Notice{At: time.Now(), Here: here, There: there, Saved: saved, Followed: c.FollowServer && !first}
		st.Undo = "" // a restore's undo goes with its notice
	}
	// A rebuild always writes back: the server's file is the damaged one,
	// so even a merge that matches the cached copy must replace it.
	if !c.FollowServer && (rebuilt || !maps.Equal(M, R)) {
		if err := push(merged, etag, st.Sum, blind{Remote: R, Local: pending}); err != nil {
			return err
		}
	}
	st.Local = now
	st.Off = c.left()
	if !broughtLib {
		st.LibraryProblems = library.Unsettled(st.LibraryProblems)
	}
	st.LibraryLeft = nil
	if c.library() {
		st.LibraryLeft = leftOut(local.Library)
	}
	if before != "" {
		st.Applied = &applied{At: time.Now(), Parts: bringIn, File: before, After: now}
	}
	st.SignIns = nil
	st.SignInsStay, st.SignInsKept, st.Parked = nil, nil, parked
	if c.SignIns {
		st.SignIns = bothSides(shared, local.SignIns.Hashes())
		st.SignInsStay = slices.Clone(signInsStay)
		st.SignInsKept = local.SignIns.Kept()
	}
	st.Plugins, st.PluginsStay = nil, staying
	if merged.Plugins != nil && c.syncs("providers") {
		// on both sides now; a removal that failed here stays known, so
		// the next sync tries it again
		both := slices.DeleteFunc(pluginNames(local.Plugins), func(n string) bool {
			return !slices.Contains(pluginNames(merged.Plugins), n)
		})
		st.Plugins = append(both, stuck...)
	}
	return nil
}

// letGo is the subscriptions this computer named as kept here at its last
// sync (state.SignInsKept) that local no longer has: signed out here since,
// so the server's file stops naming them, or every other computer would be
// told to sign in to them for good (#9861).
func letGo(was []string, local *provider.SignIns) []string {
	now := local.Kept()
	return slices.DeleteFunc(slices.Clone(was), func(id string) bool { return slices.Contains(now, id) })
}

// pluginNames is the names of the plugins in es, nil for none.
func pluginNames(es *[]plugin.Entry) []string {
	if es == nil {
		return nil
	}
	var out []string
	for _, e := range *es {
		out = append(out, plugin.Name(e.Spec))
	}
	return out
}

// without is es less the plugins named.
func without(es []plugin.Entry, names []string) []plugin.Entry {
	out := []plugin.Entry{}
	for _, e := range es {
		if !slices.Contains(names, plugin.Name(e.Spec)) {
			out = append(out, e)
		}
	}
	return out
}

// pluginPlan tells which plugins one side removed since the last sync (base,
// the names both had then), as sign-ins are told: a plugin base had that
// here lacks was removed here (goneHere), and one the server lacks was
// removed there (goneThere, still here). A plugin on one side that base
// never had is a new one, and stays. Nothing is told when base is unknown
// or the server's file carries no plugin list (an older magpie).
func pluginPlan(base []string, local, remote *[]plugin.Entry) (goneHere, goneThere []string) {
	if len(base) == 0 || remote == nil {
		return nil, nil
	}
	here, there := pluginNames(local), pluginNames(remote)
	for _, n := range base {
		switch inHere, inThere := slices.Contains(here, n), slices.Contains(there, n); {
		case !inHere && inThere:
			goneHere = append(goneHere, n)
		case inHere && !inThere:
			goneThere = append(goneThere, n)
		}
	}
	return goneHere, goneThere
}

// bothSides is the sign-ins on the server (shared) that are here too, as
// the server has them: one the server has that wasn't put in here (more
// than one account here could be it, the agent's own here) isn't taken
// for removed here at the next sync.
func bothSides(shared, here map[string]string) map[string]string {
	out := map[string]string{}
	for id, h := range shared {
		if _, ok := here[id]; ok {
			out[id] = h
		}
	}
	return out
}
