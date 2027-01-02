package agent

// Claude for Microsoft 365 is Anthropic's add-in for Excel, Word,
// PowerPoint and Outlook (#2692). Its sign-in screen has "Cloud provider or
// gateway", and under it "Gateway", which takes an address and a token
// (https://claude.com/docs/office-agents/third-party-platforms.md). Nothing
// writes those two but the user, so magpie's part is what stands behind
// them, and its row gives them to copy:
//
//   - the add-in is a web page, so a browser's rules hold for it: its
//     origin has to be among the pages the gateway answers (settings.
//     CORSOrigins), and a page is answered only with a gateway key, never
//     with an app's own (gateway.AppKey lets no page in);
//   - a gateway key made for it alone, so what it spends is told apart and
//     ending it ends nothing else.
//
// Both are made by the user's own Connect and never by a start or a sync,
// and both go with the user's own Disconnect (Left): the page only where
// this entry added it, so one the user allowed stays allowed. A pause or a
// quit keeps them, since the key is the one typed into the add-in.
//
// Office on a Mac shows the add-in in WebKit, which lets a page served over
// https ask no http address, this computer's own included: nothing of such
// a call leaves it (seen on macOS 27.0 in a WKWebView; the same page over
// http is answered). So there the address is the gateway's https one
// (gateway.LocalURL), once HTTPS is on and this computer trusts magpie's
// certificate, and until then the row says to turn those on. Chromium,
// which Office on Windows shows it in, lets such a page ask this computer
// once the user allows it. The add-in itself wasn't run.

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	satomic "sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/settings"
)

const claudeOfficeName = "Claude for Microsoft 365"

// claudeOfficeWhere is where in the add-in the address and the key are
// typed, in its own words (its sign-in screen).
const claudeOfficeWhere = "Cloud provider or gateway › Gateway"

var (
	claudeOfficePasteNotice = newNotice("In the add-in's sign-in choose {where}, then paste these.")
	claudeOfficeHTTPSNotice = newNotice("Office on a Mac connects to https addresses only. Turn on HTTPS and Trust on this computer in Settings › Network and sharing.")
	claudeOfficeKeyNotice   = newNotice("The gateway key made for {agent} is gone or turned off. Disconnect and connect again for a new one.")
	claudeOfficePageNotice  = newNotice("{page} is no longer among the web pages magpie answers. Disconnect and connect again to allow it.")
)

// claudeOfficeState is what magpie keeps of the entry, in a file of its own.
type claudeOfficeState struct {
	On bool `json:"on"`
	// Key is the id of the gateway key made for the add-in
	Key string `json:"key,omitempty"`
	// Page: the add-in's origin was added by this entry, not by the user
	Page bool `json:"page,omitempty"`
	// Held: the key was held to models once (claudeOfficeHold)
	Held bool `json:"held,omitempty"`
}

// claudeOfficeFile has a folder of its own, as Infinitary's has: the
// preview of a disconnect copies an agent's folder and shows what changes
// in it, and magpie's own holds everything else of magpie's.
func claudeOfficeFile() string {
	return filepath.Join(appdir.Config(), "claude-office", "connection.json")
}

// claudeOfficeRead is the state kept; none is the zero one. One that can't
// be read is an error, so nothing takes it for never connected and makes a
// second key.
func claudeOfficeRead() (claudeOfficeState, error) {
	var st claudeOfficeState
	b, err := os.ReadFile(claudeOfficeFile())
	if errors.Is(err, fs.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return st, err
	}
	return st, json.Unmarshal(b, &st)
}

func claudeOfficeWrite(st claudeOfficeState) error {
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(claudeOfficeFile()), 0o700); err != nil {
		return err
	}
	return edit.WriteAtomic(claudeOfficeFile(), append(b, '\n'))
}

func claudeOffice(home string) *Agent {
	on := func() bool {
		st, err := claudeOfficeRead()
		return err == nil && st.On
	}
	return &Agent{
		ID: gateway.ClaudeOfficeID, Name: claudeOfficeName, Icon: "claude-color",
		Aliases: []string{"claude-for-microsoft-365", "claude-m365"},
		Dir:     filepath.Dir(claudeOfficeFile()), Path: claudeOfficeFile(),
		detect:      func() bool { return claudeOfficeApps(home) || on() },
		ChosenIn:    claudeOfficeChosen,
		Left:        claudeOfficeLeft,
		ListOnly:    true,
		Sync:        claudeOfficeSync,
		ListsModels: true, // it asks /v1/models at each sign-in and pane
		Fields: []Field{{
			Key: "provider", Label: "provider", Wire: true,
			Get: func() string {
				if on() {
					return magpieID
				}
				return ""
			},
			Set: func(v string) error {
				if v == "" {
					return claudeOfficeOff()
				}
				return claudeOfficeOn()
			},
			Options: func(map[string]string) []Option {
				return []Option{{Value: magpieID, Label: "magpie", Icon: "magpie", Note: "magpie's models in Excel, Word, PowerPoint and Outlook, once its address and key are typed into the add-in"}}
			},
		}},
	}
}

// claudeOfficeOn connects it. The user's first Connect makes its key and
// lets its page in; one after a pause or a restart makes neither again, so
// a page or key the user took away on magpie's own pages stays away, and the
// row says so (claudeOfficeChosen).
func claudeOfficeOn() error {
	st, err := claudeOfficeRead()
	if err != nil {
		return err
	}
	if st.Key == "" {
		if st, err = claudeOfficeFirst(); err != nil {
			return err
		}
	}
	if !st.Held {
		if err := claudeOfficeHold(st.Key); err != nil {
			return err
		}
		st.Held = true
	}
	st.On = true
	return claudeOfficeWrite(st)
}

// claudeOfficeSync holds a key made before keys were (claudeOfficeHold),
// at magpie's next start: a Connect of one connected already writes nothing.
func claudeOfficeSync() error {
	st, err := claudeOfficeRead()
	if err != nil || !st.On || st.Held {
		return err
	}
	return claudeOfficeOn()
}

// claudeOfficeHold holds the add-in's key to models: a web page keeps it,
// and the add-in asks for models alone, so it reaches no MCP server of the
// user's (access.NoMCP). Done once, before the row gives the key out; MCP
// servers the user picked for it on the Gateway page stay, then and after.
func claudeOfficeHold(id string) error {
	keys, err := access.List()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(keys, func(k access.Key) bool { return k.ID == id })
	if i < 0 || len(keys[i].MCP) > 0 {
		return nil
	}
	_, err = access.Update("mcp-key", access.Change{Key: id, MCP: []string{access.NoMCP}})
	return err
}

// claudeOfficeFirst makes the add-in's key and lets its page in, each
// written down before it is made or right after, so that Disconnect ends
// what this made and nothing of the user's. What can't be finished is taken
// back.
func claudeOfficeFirst() (claudeOfficeState, error) {
	var st claudeOfficeState
	now, err := settings.LoadChecked()
	if err != nil {
		return st, err
	}
	secret, err := access.Update("add-key", access.Change{Name: claudeOfficeName})
	if err != nil {
		return st, err
	}
	who, ok := access.Authenticate(secret)
	if !ok {
		return st, errors.New("the gateway key made for the add-in isn't on")
	}
	st = claudeOfficeState{Key: who.KeyID, Page: !slices.Contains(now.CORSOrigins, gateway.ClaudeOfficeOrigin)}
	if err := claudeOfficeWrite(st); err != nil {
		access.Update("remove-key", access.Change{Key: st.Key})
		return st, err
	}
	if !st.Page {
		return st, nil
	}
	if err := settings.Edit(func(s *settings.Settings) error {
		if !slices.Contains(s.CORSOrigins, gateway.ClaudeOfficeOrigin) {
			s.CORSOrigins = append(slices.Clip(s.CORSOrigins), gateway.ClaudeOfficeOrigin)
		}
		return nil
	}); err != nil {
		return st, errors.Join(err, claudeOfficeLeft())
	}
	return st, nil
}

// claudeOfficeOff says it is off and keeps the key and the page, as a pause
// or a quit wants them; the user's own Disconnect ends both after
// (claudeOfficeLeft).
func claudeOfficeOff() error {
	st, err := claudeOfficeRead()
	if err != nil || !st.On {
		return err
	}
	st.On = false
	return claudeOfficeWrite(st)
}

// claudeOfficeLeft ends the key made for the add-in and stops answering its
// page, where this entry is what let it in.
func claudeOfficeLeft() error {
	st, err := claudeOfficeRead()
	if err != nil {
		return err
	}
	if st.Key != "" {
		keys, err := access.List()
		if err != nil {
			return err
		}
		if slices.ContainsFunc(keys, func(k access.Key) bool { return k.ID == st.Key }) {
			if _, err := access.Update("remove-key", access.Change{Key: st.Key}); err != nil {
				return err
			}
		}
	}
	if st.Page {
		if err := settings.Edit(func(s *settings.Settings) error {
			s.CORSOrigins = slices.DeleteFunc(slices.Clone(s.CORSOrigins), func(o string) bool { return o == gateway.ClaudeOfficeOrigin })
			return nil
		}); err != nil {
			return err
		}
	}
	if err := os.Remove(claudeOfficeFile()); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// claudeOfficeChosen is what the row gives to type into the add-in.
func claudeOfficeChosen() Chosen {
	c := Chosen{Where: claudeOfficeWhere}
	st, err := claudeOfficeRead()
	if err == nil {
		if !access.On(st.Key) {
			err = errors.New("the gateway key made for the add-in is gone")
		} else {
			c.Key, err = access.Update("copy-key", access.Change{Key: st.Key})
		}
	}
	if err != nil {
		c.Key, c.Err, c.Say = "", err, claudeOfficeKeyNotice.say("agent", claudeOfficeName)
		return c
	}
	if !slices.Contains(settings.Ref().CORSOrigins, gateway.ClaudeOfficeOrigin) {
		c.Say = claudeOfficePageNotice.say("page", gateway.ClaudeOfficeOrigin)
		return c
	}
	if c.Address = claudeOfficeAddress(runtime.GOOS); c.Address == "" {
		c.Say = claudeOfficeHTTPSNotice.say()
		return c
	}
	c.Say = claudeOfficePasteNotice.say("where", claudeOfficeWhere)
	return c
}

// claudeOfficeTrusted says the gateway serves https and this computer
// trusts it; a var for the tests, which ask the system nothing. The Agents
// page asks at each look, and the system's verifier signs and checks a
// certificate for it: a yes is good for a minute, a no is asked again, so
// the address is there as soon as the user trusts it.
var claudeOfficeTrusted = func() bool {
	if !gateway.TLSOn() {
		return false
	}
	now := time.Now().UnixNano()
	if at := claudeOfficeTrustedAt.Load(); at != 0 && now-at >= 0 && now-at < int64(time.Minute) {
		return true
	}
	if !gateway.LocalTrustNow().Trusted {
		return false
	}
	claudeOfficeTrustedAt.Store(now)
	return true
}

// claudeOfficeTrustedAt: when the system last said yes, in Unix nanoseconds.
var claudeOfficeTrustedAt satomic.Int64

// claudeOfficeAddress is the gateway's address as the add-in can reach it
// on the system goos: https where this computer trusts it, else the plain
// one, and "" on a Mac, whose Office can't ask that one.
func claudeOfficeAddress(goos string) string {
	if claudeOfficeTrusted() {
		return gateway.LocalURL()
	}
	if goos == "darwin" {
		return ""
	}
	return gateway.URL()
}

// claudeOfficeApps reports whether an Office app the add-in goes in is
// installed: Office's own folders only, never its sandbox containers, which
// macOS asks the user about.
func claudeOfficeApps(home string) bool {
	var files []string
	switch runtime.GOOS {
	case "darwin":
		for _, d := range macAppFolders(home) {
			for _, n := range []string{"Excel", "Word", "PowerPoint", "Outlook"} {
				files = append(files, filepath.Join(d, "Microsoft "+n+".app"))
			}
		}
	case "windows":
		for _, v := range []string{"ProgramW6432", "ProgramFiles", "ProgramFiles(x86)"} {
			pf := os.Getenv(v)
			if pf == "" {
				continue
			}
			for _, d := range proc.SystemDirs(pf) {
				for _, n := range []string{"EXCEL", "WINWORD", "POWERPNT", "OUTLOOK"} {
					files = append(files, filepath.Join(d, "Microsoft Office", "root", "Office16", n+".EXE"))
				}
			}
		}
	}
	return slices.ContainsFunc(files, func(f string) bool {
		_, err := os.Stat(f)
		return err == nil
	})
}
