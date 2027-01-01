// Package backup packs what the user set up in magpie into one file, sealed
// with a passphrase, to carry to another machine: the providers (their keys
// too, unless left out), the pictures picked for them, the settings, the
// profiles, every agent's model and the library (the instructions, MCP
// servers and skills magpie gives the agents). Sign-ins (subscription
// accounts and the plugins') are in it only when the user asks for them
// (WithSignIns): each is the sign-in of an agent on this machine, and
// without them each machine signs in on its own. The usage history is in
// it when asked for (WithUsage), as the CLI and the Settings page's Export
// do unless told not to; a sync's and an automatic backup's never have it.
//
// The file is JSON: a header naming how it is sealed, and the bundle
// encrypted with AES-256-GCM under a key derived from the passphrase with
// PBKDF2-SHA256. Nothing in it can be read without the passphrase.
package backup

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/labels"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/memory"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/profile"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// Ext is the extension backups are saved with.
const Ext = ".magpie-backup"

const (
	format     = "magpie-backup"
	iterations = 600_000
)

// isBackupJSON says whether data begins like a sealed backup: Seal writes
// the envelope with MarshalIndent, so its head is a { then the format
// field. Whitespace is dropped so the check holds whatever the indent. A
// body that starts this way but won't parse whole is a backup cut short,
// not some other answer a server gave.
func isBackupJSON(data []byte) bool {
	head := strings.Map(func(r rune) rune {
		if r == ' ' || r == '\t' || r == '\n' || r == '\r' {
			return -1
		}
		return r
	}, string(data))
	return strings.HasPrefix(head, `{"format":"`+format+`"`)
}

// Bundle is what a backup holds.
type Bundle struct {
	Version     int                 `json:"version"`
	Created     time.Time           `json:"created"`
	App         string              `json:"app,omitempty"` // the magpie that made it
	Keys        bool                `json:"keys"`          // whole-backup credential policy
	Providers   []provider.Provider `json:"providers"`
	Icons       map[string][]byte   `json:"icons,omitempty"`  // pictures picked for providers, by file name
	Groups      []provider.Group    `json:"groups,omitempty"` // the user's model groups
	Settings    *settings.Settings  `json:"settings,omitempty"`
	GatewayKeys *[]access.Key       `json:"gatewayKeys,omitempty"`
	// AccountGroups are the account groups gateway keys name (LeiWang_2000
	// on X), carried with the keys; nil from a magpie before them.
	AccountGroups *[]access.AccountGroup     `json:"accountGroups,omitempty"`
	Profiles      map[string]profile.Profile `json:"profiles,omitempty"`
	Agents        map[string]string          `json:"agents,omitempty"`  // every agent's fields as they are now
	Library       *library.Bundle            `json:"library,omitempty"` // nil from a magpie before it, or with none
	// Searches are the web search APIs (#419), their keys with the
	// providers'; nil from a magpie before them.
	Searches *[]provider.SearchAPI `json:"searches,omitempty"`
	// Order is the order the user put the providers in (#499), by id;
	// none from a magpie before it went, or when they were never arranged.
	Order []string `json:"order,omitempty"`
	// GroupOrder is the order the user put the routing groups in (#779),
	// by id; none from a magpie before it, or when never arranged.
	GroupOrder []string `json:"groupOrder,omitempty"`
	// AutoGroups are the user's choices about the groups magpie finds
	// (provider.AutoGroupChoices): off, of one provider too, the
	// providers kept out. Nil from a magpie before them, which leaves the
	// choices where it is put back as they are.
	AutoGroups *provider.AutoGroupChoices `json:"autoGroups,omitempty"`
	// Plugins are the OpenCode plugins and middlewares added from npm or
	// git (provider.Carried), installed where the backup is put back:
	// the providers they serve come with them. Their sign-ins don't, as a
	// subscription's don't. Nil from a magpie before them.
	Plugins *[]plugin.Entry `json:"plugins,omitempty"`
	// PluginsLeft names the plugins added from a folder or a file on the
	// computer an exported file was made on, which aren't in it
	// (WithPluginsLeft). None in a sync's or an automatic backup's, and
	// from a magpie before it, which says nothing of them.
	PluginsLeft []string `json:"pluginsLeft,omitempty"`
	// Proxies are the proxies kept by name, which providers, accounts and
	// Settings name as "@id". They travel with the providers, passwords
	// only when the providers' keys do; nil from a magpie before them.
	Proxies *[]settings.NamedProxy `json:"proxies,omitempty"`
	// Sync can carry one part's credentials without changing the others'
	// Keys policy; these are absent from older backups and whole collects.
	ProvidersKeys *bool `json:"providersKeys,omitempty"`
	SettingsKeys  *bool `json:"settingsKeys,omitempty"`
	LibraryKeys   *bool `json:"libraryKeys,omitempty"`
	// SignIns are the subscription accounts and the plugins' sign-ins,
	// with their credentials: only when the user asked for them
	// (WithSignIns). Nil otherwise, and from a magpie before them.
	SignIns *provider.SignIns `json:"signIns,omitempty"`
	// Memory is what the agents know (memory.Collect): merged where it is
	// put back, memory by memory, never put over what is there. Nil from
	// a magpie before it, or with no memory.
	Memory *memory.Bundle `json:"memory,omitempty"`
	// Usage is the history of the calls made here and of the accounts'
	// windows (WithUsage): merged where it is put back, never put over
	// what is there. Nil when left out, and from a magpie before it.
	Usage *Usage `json:"usage,omitempty"`
	// AgentFiles are the agents' own settings (Claude Code's
	// settings.json, Codex's config.toml, Pi's settings.json, omp's
	// config.yml), key by key,
	// with magpie's own keys, the Library's and every secret left out
	// (library.CollectAgentFiles): only when the user asked for them
	// (WithAgentFiles). Nil otherwise, and from a magpie before them.
	AgentFiles *[]library.AgentFile `json:"agentFiles,omitempty"`
}

// Usage is the usage history a backup carries, so a restore on a new
// computer has it (JasonLeeForOnly on Discord): usage.jsonl's lines,
// gzipped (usage.LogBackup), and the quota cards' history as
// provider.QuotaHistoryData keeps it, gzipped too, with the labels put on
// sessions.
type Usage struct {
	Calls  int    `json:"calls"`            // how many lines Log has
	Log    []byte `json:"log,omitempty"`    // gzipped usage.jsonl
	Quotas []byte `json:"quotas,omitempty"` // gzipped quota-history.json
	Labels []byte `json:"labels,omitempty"` // gzipped session-labels.json
}

// WithPluginsLeft names in b the plugins a file leaves out: those added
// from a folder or a file on this computer.
func WithPluginsLeft(b *Bundle) { b.PluginsLeft = provider.LocalPluginNames() }

// NewPlugins is the plugins a restore of b would install here, by spec:
// a package's name, a git repository's address. An import and magpie
// restore show them before anything is put in.
func (b Bundle) NewPlugins() []string {
	if b.Plugins == nil {
		return nil
	}
	var out []string
	for _, e := range provider.PluginsNotHere(*b.Plugins) {
		out = append(out, shownSpec(e.Spec))
	}
	return out
}

// shownSpec is a plugin's spec as a list shows it, on one line and
// reading as what is installed: one with anything but plain letters,
// digits and marks (a space, a quote, a letter of another script) is
// quoted, with what isn't plain written out. No two specs are shown alike.
func shownSpec(spec string) string {
	if strings.ContainsFunc(spec, func(r rune) bool { return r <= ' ' || r > '~' || r == '"' || r == '\\' }) {
		return strconv.QuoteToASCII(spec)
	}
	return spec
}

// ShownNames is names (a plugin's folder's or file's) as a list shows
// them: one with a character that has no look of its own is quoted, with
// that character written out.
func ShownNames(names []string) []string {
	var out []string
	for _, n := range names {
		if strings.ContainsFunc(n, func(r rune) bool { return !unicode.IsPrint(r) }) {
			n = strconv.Quote(n)
		}
		out = append(out, n)
	}
	return out
}

// oneLine is s on one line, without the characters that have no look of
// their own.
func oneLine(s string) string {
	return strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case !unicode.IsPrint(r):
			return -1
		}
		return r
	}, s)), " ")
}

// pluginsNotInFile is PluginsLeft without those added here from a folder
// or a file too, as on the computer the file was made on.
func (b Bundle) pluginsNotInFile() []string {
	if len(b.PluginsLeft) == 0 {
		return nil
	}
	here := provider.LocalPluginNames()
	var out []string
	for _, n := range b.PluginsLeft {
		if !slices.Contains(here, n) {
			out = append(out, n)
		}
	}
	return ShownNames(out)
}

// WithUsage puts this computer's usage history in b. A log that can't be
// read is an error, never none.
func WithUsage(b *Bundle) error {
	lines, n, err := usage.LogBackup()
	if err != nil {
		return err
	}
	u := &Usage{Calls: n, Log: lines}
	if u.Quotas, err = zipped(provider.QuotaHistoryData()); err != nil {
		return err
	}
	// labels that can't be read are said, never left out as none
	ls, err := labels.Data()
	if err != nil {
		return err
	}
	if u.Labels, err = zipped(ls); err != nil {
		return err
	}
	b.Usage = u
	return nil
}

// zipped is b gzipped, nil for none.
func zipped(b []byte) ([]byte, error) {
	if len(b) == 0 {
		return nil, nil
	}
	var z bytes.Buffer
	w, _ := gzip.NewWriterLevel(&z, gzip.BestCompression)
	w.Write(b)
	if err := w.Close(); err != nil {
		return nil, err
	}
	return z.Bytes(), nil
}

// unzipped is what zipped was given.
func unzipped(b []byte) ([]byte, error) {
	if len(b) == 0 {
		return nil, nil
	}
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	return io.ReadAll(zr)
}

// restoreUsage merges u into this computer's usage history, and says how
// many calls it added.
func restoreUsage(u *Usage) (int, error) {
	n, err := usage.MergeLog(u.Log)
	if err != nil {
		return n, err
	}
	q, err := unzipped(u.Quotas)
	if err != nil {
		return n, err
	}
	if len(q) > 0 {
		if err := provider.MergeQuotaHistory(q, time.Now()); err != nil {
			return n, err
		}
	}
	ls, err := unzipped(u.Labels)
	if err != nil {
		return n, err
	}
	if len(ls) > 0 {
		if err := labels.Merge(ls); err != nil {
			return n, err
		}
	}
	return n, nil
}

// WithSignIns puts this computer's sign-ins in b. One that can't be read
// is an error, never none.
func WithSignIns(b *Bundle) error {
	s, err := provider.CollectSignIns()
	if err != nil {
		return err
	}
	b.SignIns = s
	return nil
}

// WithAgentFiles puts the agents' own settings here in b.
func WithAgentFiles(b *Bundle) {
	fs := library.CollectAgentFiles()
	if fs == nil {
		fs = []library.AgentFile{}
	}
	b.AgentFiles = &fs
}

type envelope struct {
	Format     string `json:"format"`
	Version    int    `json:"version"`
	KDF        string `json:"kdf"`
	Iterations int    `json:"iterations"`
	Salt       []byte `json:"salt"`
	Nonce      []byte `json:"nonce"`
	Data       []byte `json:"data"`
}

// ErrPassphrase is a passphrase that does not open the backup.
var ErrPassphrase = errors.New("wrong passphrase, or the file was changed")

// ErrCorrupt is a file that isn't a backup at all, or one cut short: its
// JSON, format, or key-derivation fields don't read. It is told from a
// wrong passphrase and from a newer magpie's file, so a sync can rebuild
// the damaged one from this computer rather than fail on it forever.
var ErrCorrupt = errors.New("not a magpie backup")

// ErrNotBackup is a file that doesn't begin like a backup at all: an empty
// one, a page a server answered with, another app's file. It reads as
// ErrCorrupt does, but is never rebuilt over by a sync on its own.
var ErrNotBackup = errors.New("not a magpie backup")

// BundleVersion is the bundle's structure: 2 carries the per-part
// credential markers (ProvidersKeys, SettingsKeys, LibraryKeys) as their
// own three-state flags; 1 and before had the whole-bundle Keys alone.
const BundleVersion = 2

// Flag is a per-part credential marker as a bundle field takes one: the
// part's own, written when a sync merged it. Absent (nil) is a whole
// collect's or an older magpie's.
func Flag(keys bool) *bool { return &keys }

// scopedKeys is whether a part's credentials are in the bundle: the part's
// own marker when the bundle carries one — a sync writes it for every part
// it merges — and the whole-bundle bit for a whole collect or an older
// file, which have no per-part ones. An older writer can also drop the markers
// from a v2 file, so a version number alone never implies a credential scope.
func (b Bundle) scopedKeys(part string) bool {
	var own *bool
	switch part {
	case "settings":
		own = b.SettingsKeys
	case "library":
		own = b.LibraryKeys
	case "providers":
		own = b.ProvidersKeys
	}
	if own != nil {
		return *own
	}
	return b.Keys
}

// Collect gathers the bundle; without keys, providers carry none, nor any
// header that looks like one, and the library's servers no environment
// variable or header that looks like one (their names stay).
func Collect(keys bool, app string) (Bundle, error) {
	b := Bundle{Version: 1, Created: time.Now().UTC(), App: app, Keys: keys}
	// a providers.json that can't be read stops the backup: carried as no
	// providers, it would take them all away where it is put back, or where
	// sync mirrors it
	stored, err := provider.Stored()
	if err != nil {
		return b, err
	}
	if b.Groups, err = provider.StoredGroups(); err != nil {
		return b, err
	}
	if b.Order, err = provider.StoredOrder(); err != nil {
		return b, err
	}
	if b.GroupOrder, err = provider.StoredGroupOrder(); err != nil {
		return b, err
	}
	auto, err := provider.StoredAutoGroupChoices()
	if err != nil {
		return b, err
	}
	b.AutoGroups = &auto
	if keys {
		access.MigrateLegacyLANKeyBestEffort()
		if _, err := os.Stat(access.Path()); err == nil {
			gatewayKeys, err := access.Export()
			if err != nil {
				return b, err
			}
			b.GatewayKeys = &gatewayKeys
		} else if !errors.Is(err, os.ErrNotExist) {
			return b, err
		}
		if _, err := os.Stat(access.GroupsPath()); err == nil {
			groups, err := access.ExportGroups()
			if err != nil {
				return b, err
			}
			b.AccountGroups = &groups
		} else if !errors.Is(err, os.ErrNotExist) {
			return b, err
		}
	}
	for _, p := range stored {
		if !keys {
			p = withoutKeys(p)
		}
		b.Providers = append(b.Providers, p)
		if name, ok := strings.CutPrefix(p.Icon, "file:"); ok {
			if f := provider.IconFile(name); f != "" {
				if data, err := os.ReadFile(f); err == nil {
					if b.Icons == nil {
						b.Icons = map[string][]byte{}
					}
					b.Icons[name] = data
				}
			}
		}
	}
	// one that can't be read stops it too, as providers.json does
	plugins, err := provider.Carried(keys)
	if err != nil {
		return b, err
	}
	if plugins == nil {
		plugins = []plugin.Entry{} // none, as against a file that carries no list
	}
	b.Plugins = &plugins
	searches := []provider.SearchAPI{}
	for _, a := range provider.StoredSearchAPIs() {
		if !keys {
			a = a.WithoutKeys() // those switched off too
		}
		searches = append(searches, a)
	}
	b.Searches = &searches
	// the saved proxies ride with the providers that name them
	proxies := settings.Load().Proxies
	if !keys {
		proxies = settings.WithoutProxyPasswords(proxies)
	}
	if len(proxies) > 0 {
		b.Proxies = &proxies
	}
	// a settings.json that can't be read stops it too: carried as the
	// defaults, it would put them over the settings where it is put back,
	// or on every other computer sync mirrors it to (#2269)
	if _, err := os.Stat(settings.Path()); err == nil {
		s, err := settings.LoadChecked()
		if err != nil {
			return b, err
		}
		// the saved proxies hold passwords and are this computer's own (KeepOwn)
		s.Proxies = nil
		// as is the update webhook, whose address and token are its keys
		s.UpdateHook, s.UpdateHookToken = "", ""
		// and the project folders sent unmasked, which are paths here
		s.UnmaskedProjects = nil
		if !keys {
			s.LANKey, s.LANKeyID = "", ""
			s.OTel.Headers = nil
			s.GitHubToken = ""
			s.BarkKey = ""
			// a bot's token and its chat go together: a chat with another
			// machine's token would be half a channel
			s.TelegramToken, s.TelegramChat, s.DiscordWebhook = "", "", ""
			s.PushoverToken, s.PushoverUser = "", ""
			s.DingTalkWebhook, s.DingTalkSecret, s.ServerChanKey = "", "", ""
			s.NtfyServer, s.NtfyTopic, s.NtfyToken = "", "", ""
		}
		b.Settings = &s
	}
	ps, err := profile.Load()
	if err != nil {
		return b, err
	}
	if len(ps) > 0 {
		b.Profiles = ps
	}
	// an agent whose look hasn't answered stops it too: unknown, not
	// missing from the backup's agents
	snap, err := profile.FieldsKnown()
	if err != nil {
		return b, fmt.Errorf("agents: %w", err)
	}
	if len(snap) > 0 {
		b.Agents = snap
	}
	if b.Library, err = library.Collect(); err != nil {
		return b, err
	}
	if !keys && b.Library != nil {
		b.Library.WithoutSecrets(Secret)
	}
	// memory that can't be read stops it too: unknown, not none
	if b.Memory, err = memory.Collect(); err != nil {
		return b, fmt.Errorf("memory: %w", err)
	}
	return b, nil
}

// Secret reports whether a header or an environment variable by that name
// looks like it holds a key: what a backup without keys leaves empty.
func Secret(name string) bool { return provider.SecretHeader(name) }

func withoutKeys(p provider.Provider) provider.Provider {
	p.Key, p.KeyName, p.Keys, p.KeyProtocol, p.KeyWeight, p.KeyWeightTenths, p.KeyPlan = "", "", nil, "", 0, 0, ""
	p.BalanceToken, p.KeyBalanceAuth, p.KeyAccessKeys = "", nil, nil
	p.AccessKeyID, p.SecretAccessKey, p.SessionToken = "", "", ""
	if len(p.Headers) > 0 {
		h := map[string]string{}
		for k, v := range p.Headers {
			if !Secret(k) {
				h[k] = v
			}
		}
		p.Headers = h
	}
	return p
}

// sealVersion is the envelope's version for b: 3 for sign-ins moved into
// it (provider.SignIns.Moved), which a magpie before it would leave out
// unread while the computer that made the file has let them go; 2 for a
// Library that leaves its skills or servers out (library.Bundle.Without),
// which a magpie before it would read as every one of them removed. Each
// is told to update instead. 1, as before, for every other.
func sealVersion(b Bundle) int {
	if b.SignIns != nil && len(b.SignIns.Moved) > 0 {
		return maxSealVersion
	}
	if b.Library != nil && len(b.Library.Without) > 0 {
		return 2
	}
	return 1
}

// LibraryOff is the Library's parts a choice leaves out (library.Parts):
// skills and mcp are nil or true for in.
func LibraryOff(skills, mcp *bool) []string {
	var off []string
	if skills != nil && !*skills {
		off = append(off, library.PartSkills)
	}
	if mcp != nil && !*mcp {
		off = append(off, library.PartMCP)
	}
	return off
}

// maxSealVersion is the newest envelope this magpie writes and reads.
const maxSealVersion = 3

// Seal encrypts the bundle under the passphrase.
func Seal(b Bundle, pass string) ([]byte, error) {
	if pass == "" {
		return nil, errors.New("a backup needs a passphrase")
	}
	plain, err := json.Marshal(b)
	if err != nil {
		return nil, err
	}
	e := envelope{Format: format, Version: sealVersion(b), KDF: "pbkdf2-sha256", Iterations: iterations,
		Salt: saltFor(pass), Nonce: make([]byte, 12)}
	rand.Read(e.Nonce)
	gcm, err := aead(pass, e)
	if err != nil {
		return nil, err
	}
	e.Data = gcm.Seal(nil, e.Nonce, plain, header(e))
	return json.MarshalIndent(e, "", "  ")
}

// Open decrypts a backup. A byte order mark in front of the JSON is read
// through: the file is written back through edit.WriteAtomic, which keeps
// the mark a Windows tool saved the file with (#1534), and a backup moved
// through an editor that writes one opens as it is.
func Open(data []byte, pass string) (Bundle, error) {
	data = edit.TrimBOM(data)
	var e envelope
	if json.Unmarshal(data, &e) != nil {
		// The JSON doesn't read whole. A backup a relay cut short ends in
		// the middle of its sealed data and fails here, so this is the
		// damaged-backup case — but so does any other non-JSON body a
		// server answers with (a captive portal's sign-in page), and that
		// isn't damage to rebuild over. Only a body that begins like a
		// magpie backup counts as one; anything else is what it is.
		if isBackupJSON(data) {
			return Bundle{}, ErrCorrupt
		}
		return Bundle{}, ErrNotBackup
	}
	if e.Format != format {
		return Bundle{}, ErrNotBackup
	}
	if e.Version < 1 || e.Version > maxSealVersion || e.KDF != "pbkdf2-sha256" {
		return Bundle{}, errors.New("this backup was made by a newer magpie; update magpie to open it")
	}
	if e.Iterations < 100_000 || e.Iterations > 10_000_000 || len(e.Nonce) != 12 || len(e.Salt) < 16 {
		return Bundle{}, ErrCorrupt
	}
	gcm, err := aead(pass, e)
	if err != nil {
		return Bundle{}, err
	}
	plain, err := gcm.Open(nil, e.Nonce, e.Data, header(e))
	if err != nil {
		return Bundle{}, ErrPassphrase
	}
	var b Bundle
	if err := json.Unmarshal(plain, &b); err != nil {
		return Bundle{}, err
	}
	if b.Plugins != nil {
		// a magpie before #8194 carried a git spec's token: never
		// installed, kept or sent on with it
		ps := plugin.EntriesWithoutUsers(*b.Plugins)
		b.Plugins = &ps
	}
	return b, nil
}

// header is what the sealing covers besides the bundle: the envelope's
// own fields, so none of them can be changed unnoticed.
func header(e envelope) []byte {
	return fmt.Appendf(nil, "%s/%d/%s/%d/%x", e.Format, e.Version, e.KDF, e.Iterations, e.Salt)
}

func aead(pass string, e envelope) (cipher.AEAD, error) {
	key, err := derived(pass, e)
	if err != nil {
		return nil, err
	}
	return gcmOf(key)
}

func deriveKey(pass string, e envelope) ([]byte, error) {
	return pbkdf2.Key(sha256.New, pass, e.Salt, e.Iterations, 32)
}

func gcmOf(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// Parts picks what a restore puts back.
type Parts struct {
	Providers, Settings, Profiles, Agents, Library bool
	// Plugins are the plugins to install with the providers, each as
	// NewPlugins names it: the list the user was shown. One that isn't in
	// the backup, or is here by now, isn't installed; one in the backup and
	// not here that this leaves out, Result names.
	Plugins []string
	// SignIns puts the backup's sign-ins in, when it has them
	// (provider.RestoreSignIns: nothing renewed later here is written over).
	SignIns bool
	// Memory merges the backup's memory into this computer's
	// (memory.Put): a memory here is never taken away by it.
	Memory bool
	// Usage merges the backup's usage history into this computer's
	// (usage.MergeLog): a call here already is never added again.
	Usage bool
	// AgentFiles puts the backup's agents' own settings in, when it has
	// them (library.PutAgentFiles: a key here is never taken out, and each
	// file is copied aside before it is written).
	AgentFiles bool
	// KeepKeysHere: the gateway keys and account groups this computer
	// holds that the backup doesn't are kept beside the backup's, never
	// replaced by them (keysHere). A file import sets it: a key made here
	// may be the one another computer's remote-magpie provider sends, and
	// a file from another computer has never seen it (EKvan on Discord:
	// a backup imported on the computer sharing magpie, and every model
	// through it answered 401 for the key ending in 521d). Undo and sync
	// leave it off: there, a key the store lacks was taken away.
	KeepKeysHere bool
}

// All is every part; a backup's plugins are asked for by name (Plugins).
var All = Parts{Providers: true, Settings: true, Profiles: true, Agents: true, Library: true, SignIns: true, Memory: true, Usage: true, AgentFiles: true}

// Result says what a restore did.
type Result struct {
	Added, Replaced int      // providers
	NeedKey         []string // providers that came without a key and have none here
	// SignIn is the subscriptions whose settings came with no account
	// here: a backup carries no sign-in, so they are listed once one is
	SignIn []string `json:",omitempty"`
	// Plugins are the plugins installed for it, PluginErrors why the others
	// couldn't be, by spec as NewPlugins names it
	Plugins      []string          `json:",omitempty"`
	PluginErrors map[string]string `json:",omitempty"`
	// PluginsSkipped are the backup's plugins that aren't here and weren't
	// asked for (Parts.Plugins), as NewPlugins names them
	PluginsSkipped []string `json:",omitempty"`
	// PluginsLeft names the plugins the file says it leaves out, added
	// from a folder or a file on the computer it was made on, that aren't
	// here either
	PluginsLeft []string `json:",omitempty"`
	Settings    bool
	Profiles    int
	Agents      int      // agent fields changed
	Skipped     []string // agent fields left alone: the agent is not on this machine, or the value failed
	Library     bool     // the library was put in
	Memory      bool     `json:",omitempty"` // memory changed: the backup's merged in
	// Usage is how many of the backup's calls were added to the usage
	// history here; nil when it had none, or they weren't asked for.
	Usage           *int              `json:",omitempty"`
	LibraryProblems []library.Problem `json:",omitempty"` // what of it couldn't be given to an agent
	// SignIns is what putting the backup's sign-ins in did; nil when it
	// had none, or they weren't asked for.
	SignIns *provider.SignInsResult `json:",omitempty"`
	// SignInsLocked: the backup has sign-ins sealed with a passphrase
	// other than the one set now, so they were left out.
	SignInsLocked bool `json:",omitempty"`
	// AgentFiles is what putting the agents' own settings in did; nil
	// when the backup had none, or they weren't asked for.
	AgentFiles *library.AgentFilesResult `json:",omitempty"`
}

// keysHere is the backup's gateway keys with every key here it has never
// seen, by id or by value, after them: the backup's copy of a key it holds
// wins. This computer's default key stays its default when the backup
// brings none (keepDefault: the settings keep this computer's link to it),
// and is kept as an ordinary key when the backup brings its own, so a
// client sending it is still let in (demoted is its id).
func keysHere(file, here []access.Key, fileSettings *settings.Settings, cur settings.Settings) (merged []access.Key, keepDefault bool, demoted string) {
	merged = slices.Clone(file)
	seen := map[string]bool{}
	fileDefault := false
	for _, k := range file {
		seen[k.ID] = true
		if k.Secret != "" {
			seen[k.Secret] = true
		}
		if k.LAN || (fileSettings != nil && fileSettings.LANKeyID != "" && k.ID == fileSettings.LANKeyID) {
			fileDefault = true
		}
	}
	for _, k := range here {
		if k.Secret == "" || seen[k.ID] || seen[k.Secret] {
			continue
		}
		if k.LAN || (cur.LANKeyID != "" && k.ID == cur.LANKeyID) {
			if fileDefault {
				k.LAN, demoted = false, k.ID
			} else {
				keepDefault = true
			}
		}
		merged = append(merged, k)
		seen[k.ID], seen[k.Secret] = true, true
	}
	return merged, keepDefault, demoted
}

// Restore puts the chosen parts of the bundle in. Providers come first, so
// the agents' models that go through them resolve. Only agents on this
// machine are set.
func Restore(b Bundle, parts Parts) (Result, error) {
	var r Result
	// the sign-ins first: the subscriptions the providers name are signed
	// in to then, and aren't listed as not signed in (SignIn)
	if parts.SignIns && b.SignIns != nil {
		res, err := provider.RestoreSignIns(b.SignIns)
		if err != nil {
			return r, fmt.Errorf("putting the sign-ins in: %w", err)
		}
		r.SignIns = &res
	}
	if parts.Providers {
		// the proxies first: a provider's choice of one is checked against them
		if b.Proxies != nil {
			if err := settings.RestoreProxies(*b.Proxies, b.scopedKeys("providers")); err != nil {
				return r, fmt.Errorf("putting the saved proxies in: %w", err)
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
		var err error
		if r.Added, r.Replaced, err = provider.Restore(b.Providers); err != nil {
			return r, err
		}
		if err := provider.RestoreGroups(b.Groups); err != nil {
			return r, err
		}
		if err := provider.MirrorOrder(b.Order); err != nil {
			return r, err
		}
		if err := provider.MirrorGroupOrder(b.GroupOrder); err != nil {
			return r, err
		}
		if b.AutoGroups != nil {
			if err := provider.MirrorAutoGroupChoices(*b.AutoGroups); err != nil {
				return r, err
			}
		}
		if b.Searches != nil {
			if err := provider.RestoreSearchAPIs(*b.Searches); err != nil {
				return r, err
			}
			for _, a := range provider.StoredSearchAPIs() {
				if !a.Ready() && slices.ContainsFunc(*b.Searches, func(x provider.SearchAPI) bool { return x.Vendor == a.Vendor }) {
					r.NeedKey = append(r.NeedKey, a.Name())
				}
			}
		}
		if b.Plugins != nil {
			var es []plugin.Entry
			for _, e := range provider.PluginsNotHere(*b.Plugins) {
				if s := shownSpec(e.Spec); slices.Contains(parts.Plugins, s) {
					es = append(es, e)
				} else {
					r.PluginsSkipped = append(r.PluginsSkipped, s)
				}
			}
			r.addPlugins(es)
		}
		r.PluginsLeft = b.pluginsNotInFile()
		r.SignIn = provider.NotSignedIn(b.Providers)
		stored, err := provider.Stored()
		if err != nil {
			return r, err
		}
		for _, p := range stored {
			// a subscription is signed in to (SignIn), never keyed: its
			// entry has no name, and listed here it read "Needs a key: , "
			if !p.Ready() && !provider.OnlyPicks(p) && slices.ContainsFunc(b.Providers, func(q provider.Provider) bool { return q.ID == p.ID }) {
				r.NeedKey = append(r.NeedKey, p.Name)
			}
		}
	}
	if parts.Settings && (b.Settings != nil || b.GatewayKeys != nil) {
		keys := b.scopedKeys("settings")
		// the window's size, the proxy, the menu bar's usage are this machine's own
		cur := settings.Load()
		s := cur
		if b.Settings != nil {
			s = *b.Settings
		}
		s.KeepOwn(cur)
		if !keys {
			s.LANKey, s.LANKeyID = cur.LANKey, cur.LANKeyID
			s.GitHubToken = cur.GitHubToken
			// a key stays with the server it is sent to, as the OTLP
			// headers below do: a backup's own Bark or Telegram Bot API
			// server would be handed this machine's key or bot token
			s.BarkServer, s.BarkKey = cur.BarkServer, cur.BarkKey
			s.TelegramToken, s.TelegramChat, s.TelegramAPI, s.DiscordWebhook = cur.TelegramToken, cur.TelegramChat, cur.TelegramAPI, cur.DiscordWebhook
			s.PushoverToken, s.PushoverUser = cur.PushoverToken, cur.PushoverUser
			s.DingTalkWebhook, s.DingTalkSecret, s.ServerChanKey = cur.DingTalkWebhook, cur.DingTalkSecret, cur.ServerChanKey
			s.NtfyServer, s.NtfyTopic, s.NtfyToken = cur.NtfyServer, cur.NtfyTopic, cur.NtfyToken
			s.OTel.Headers = nil
			if strings.TrimRight(strings.TrimSpace(s.OTel.Endpoint), "/") == cur.OTel.Endpoint {
				s.OTel.Headers = cur.OTel.Headers
			}
		} else if b.GatewayKeys == nil {
			// An older backup may carry a marker without its named-key store.
			s.LANKeyID = ""
			keys, err := access.List()
			if err != nil {
				return r, err
			}
			if slices.ContainsFunc(keys, func(k access.Key) bool { return k.LAN }) {
				// Its missing store must not detach this machine's default key.
				s.LANKey, s.LANKeyID = cur.LANKey, cur.LANKeyID
			}
		}
		if keys && parts.KeepKeysHere && b.GatewayKeys != nil {
			// read before anything is written: a store that can't be read
			// is not an empty one, and the import stops here
			here, err := access.Export()
			if err != nil {
				return r, fmt.Errorf("reading this computer's gateway keys: %w", err)
			}
			groups, err := access.ExportGroups()
			if err != nil {
				return r, fmt.Errorf("reading this computer's account groups: %w", err)
			}
			merged, keepDefault, demoted := keysHere(*b.GatewayKeys, here, b.Settings, cur)
			b.GatewayKeys = &merged
			if keepDefault {
				s.LANKey, s.LANKeyID = cur.LANKey, cur.LANKeyID
			}
			if demoted != "" && s.LANKeyID == demoted {
				// a backup with keys and no settings file: the settings
				// here still name the key that is no longer the default
				for _, k := range merged {
					if k.LAN {
						s.LANKeyID = k.ID
						if !k.Off {
							s.LANKey = k.Secret
						}
						break
					}
				}
			}
			if b.AccountGroups != nil {
				all := slices.Clone(*b.AccountGroups)
				for _, g := range groups {
					if !slices.ContainsFunc(all, func(o access.AccountGroup) bool { return o.ID == g.ID }) {
						all = append(all, g)
					}
				}
				b.AccountGroups = &all
			}
		}
		if err := settings.SaveOver(cur, s); err != nil {
			return r, err
		}
		// the groups before the keys that name them
		if keys && b.AccountGroups != nil {
			if err := access.RestoreGroups(*b.AccountGroups); err != nil {
				if rollback := settings.Save(cur); rollback != nil {
					return r, errors.Join(err, fmt.Errorf("could not restore original settings after account-group restore failed: %w", rollback))
				}
				return r, err
			}
		}
		if keys && b.GatewayKeys != nil {
			if err := access.Restore(*b.GatewayKeys); err != nil {
				// Settings must be writable before replacing credentials. If the
				// store refuses the write, restore their original association.
				if rollback := settings.Save(cur); rollback != nil {
					return r, errors.Join(err, fmt.Errorf("could not restore original settings after gateway-key restore failed: %w", rollback))
				}
				return r, err
			}
		}
		if keys && b.GatewayKeys == nil {
			access.MigrateLegacyLANKeyBestEffort()
		}
		r.Settings = true
	}
	if parts.Profiles && len(b.Profiles) > 0 {
		for name, p := range b.Profiles {
			if err := profile.Save(name, p); err != nil {
				return r, err
			}
			r.Profiles++
		}
	}
	if parts.Agents && len(b.Agents) > 0 {
		here := map[string]bool{}
		for _, a := range agent.Detected() {
			here[a.ID] = true
		}
		// an agent whose picks stay on this computer (AgentsHere) takes
		// none from elsewhere; unread settings tell nothing, so none go in
		cur, err := settings.LoadChecked()
		if err != nil {
			return r, err
		}
		kept := map[string]bool{}
		for _, id := range cur.AgentsHere {
			kept[id] = true
		}
		// one value at a time, so one that fails (a model of a subscription
		// not signed in here) leaves the rest to go in
		for _, k := range profileKeys(b.Agents) {
			id := k[:max(strings.LastIndex(k, "."), 0)] // codex@wsl:Ubuntu-24.04.model
			if kept[id] {
				continue
			}
			if !here[id] {
				r.Skipped = append(r.Skipped, k)
				continue
			}
			n, err := profile.ApplyFields(map[string]string{k: b.Agents[k]})
			if err != nil {
				r.Skipped = append(r.Skipped, k)
				continue
			}
			r.Agents += n
		}
	}
	if parts.Library && b.Library != nil {
		// Even a keyed uploader can carry a redaction it downloaded and never
		// held a value for. Fill blanks from this computer at apply time: the
		// remote may never have held its private token. Nonempty replacements
		// and removed entries still take effect.
		have, err := library.Collect()
		if err != nil {
			return r, err
		}
		lib := b.Library.WithSecrets(have, Secret)
		res, err := library.Put(lib)
		if err != nil {
			return r, fmt.Errorf("the library: %w", err)
		}
		r.Library, r.LibraryProblems = true, res.Problems
	}
	if parts.AgentFiles && b.AgentFiles != nil {
		res, err := library.PutAgentFiles(*b.AgentFiles)
		if err != nil {
			return r, fmt.Errorf("the agents' settings: %w", err)
		}
		r.AgentFiles = res
	}
	if parts.Memory && b.Memory != nil {
		changed, err := memory.Put(b.Memory)
		if err != nil {
			return r, fmt.Errorf("memory: %w", err)
		}
		if r.Memory = changed; changed {
			// the agents' instructions given what came, as after a change
			// the user made to memory
			if _, err := library.PublishMemory(false); err != nil {
				log.Printf("backup: memory digest: %v", err)
			}
		}
	}
	if parts.Usage && b.Usage != nil {
		n, err := restoreUsage(b.Usage)
		if err != nil {
			return r, fmt.Errorf("the usage history: %w", err)
		}
		r.Usage = &n
	}
	return r, nil
}

// addPlugins is provider.AddPlugins: a var so a test installs nothing.
var addPlugins = provider.AddPlugins

// AddPlugins installs the plugins a backup or a sync carries that aren't
// here (provider.AddPlugins), giving each its time: a first one downloads
// Bun. It says why each it couldn't add wasn't, by spec.
func AddPlugins(es []plugin.Entry) ([]string, map[string]string) {
	return addPluginsIn(context.Background(), es)
}

// addPlugins is AddPlugins for a restore, which never puts one in the place
// of one here (plugin.KeepHere): r says what came of it.
func (r *Result) addPlugins(es []plugin.Entry) {
	if len(es) == 0 {
		return
	}
	added, errs := addPluginsIn(plugin.KeepHere(context.Background()), es)
	for _, s := range added {
		r.Plugins = append(r.Plugins, shownSpec(s))
	}
	for s, why := range errs {
		if r.PluginErrors == nil {
			r.PluginErrors = map[string]string{}
		}
		r.PluginErrors[shownSpec(s)] = oneLine(why)
	}
}

func addPluginsIn(ctx context.Context, es []plugin.Entry) ([]string, map[string]string) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	added, failed := addPlugins(ctx, es)
	var errs map[string]string
	for spec, err := range failed {
		if errs == nil {
			errs = map[string]string{}
		}
		errs[spec] = err.Error()
	}
	return added, errs
}

// profileKeys orders a profile's fields the way ApplyFields does: providers, then
// models, then the rest.
func profileKeys(p map[string]string) []string {
	rank := func(k string) int {
		switch {
		case strings.HasSuffix(k, ".provider"):
			return 0
		case strings.HasSuffix(k, ".model"):
			return 1
		}
		return 2
	}
	keys := slices.Collect(maps.Keys(p))
	slices.SortFunc(keys, func(a, b string) int {
		if ra, rb := rank(a), rank(b); ra != rb {
			return ra - rb
		}
		return strings.Compare(a, b)
	})
	return keys
}
