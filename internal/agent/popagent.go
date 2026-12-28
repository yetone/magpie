package agent

// PopAgent (popagent.ai, a SwiftUI app on macOS; @imzaozao asked on X under
// its 1.0.10 post) is a desktop agent that runs a Pi-style agent of its own
// on the provider picked in its model picker. Its providers are one JSON
// document kept in its defaults domain, ai.popagent.app, as data under the
// key providerSettings.document (strings of its binary, 1.0.10; what its
// Providers page writes for a custom provider, read back with defaults):
//
//	{"instances":[…, {"sourceID":"custom",
//	   "id":"4D414750-4945-4000-8000-4D4147504945","displayName":"magpie",
//	   "baseURL":"http://127.0.0.1:3425/agent/popagent/v1","authKind":"none",
//	   "modelIDs":["<model>",…],"modelAliases":{},"supportsThinking":false,
//	   "thinkingSupport":"automatic","imageSupport":"automatic",
//	   "isEnabled":true,"createdAt":<seconds since 2001>}],
//	 "version":1}
//
// A custom provider is OpenAI's chat completions at baseURL. Its key, when
// it has one (authKind apiKey), is kept in the Keychain, which magpie
// doesn't write, so magpie's has none (authKind none): the gateway takes a
// request with no key from this computer, and the address names PopAgent
// (gateway.AgentPath) as its User-Agent does. The models are the ones
// picked for it, and PopAgent names them from the gateway's /v1/models. The
// pick is three keys beside the document: provider ("custom-" and the
// instance's id in lower case), modelId and modelSelection.
//
// PopAgent reads the document when it starts and holds it while it runs,
// writing it whole from what it holds when a provider changes in it, so
// magpie refuses a change while PopAgent runs. The document is edited in
// place: magpie's instance goes in and out, and the rest stays byte for
// byte; the user's name for magpie's instance, its on/off, its aliases and
// what PopAgent adds to it stay through a sync. A defaults domain is the
// account's own whatever HOME says (defaults and cfprefsd read it from the
// account's Library), so it is read and written there, and no test reaches
// it (popAgentPrefs).

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/proc"
)

// popAgentApp is PopAgent's macOS bundle.
var popAgentApp = desktopApp{id: "ai.popagent.app", names: []string{"PopAgent.app"}}

// popAgentDomain is PopAgent's defaults domain.
const popAgentDomain = "ai.popagent.app"

// popAgentDocKey is the key of its providers' document there.
const popAgentDocKey = "providerSettings.document"

// popAgentID is magpie's instance among PopAgent's providers: "MAGPIE" in
// hex, as a UUID, which PopAgent's ids are (upper case, as Swift writes one).
const popAgentID = "4D414750-4945-4000-8000-4D4147504945"

// popAgentPick is magpie's instance as PopAgent's provider key names it.
var popAgentPick = "custom-" + strings.ToLower(popAgentID)

// popAgentProc is PopAgent's process, the .app's executable wherever the
// bundle is.
var popAgentProc = []string{`PopAgent\.app/Contents/MacOS/PopAgent( |$)`}

var noticePopAgent = newNotice("PopAgent reads its providers when it starts and writes them all back when one changes in it — quit PopAgent before changing this, then open it and pick a magpie model in its model picker.")

// errPopAgentRunning is a change refused while PopAgent runs.
var errPopAgentRunning = errors.New("PopAgent writes its providers back over what magpie writes now: quit PopAgent, then try again")

func popAgent(home string) *Agent {
	plist := popAgentPlist(home)
	write := func(on bool) error {
		p, err := popAgentRead(plist)
		if err != nil {
			return err
		}
		if !on {
			doc, err := popAgentUnwire(p.doc)
			if err != nil {
				return err
			}
			return popAgentWrite(p, doc, p.pick == popAgentPick)
		}
		doc, err := popAgentWire(p.doc, popAgentInstanceFor(gateway.URL()), popAgentNow())
		if err != nil {
			return err
		}
		return popAgentWrite(p, doc, false)
	}
	wired := func() bool {
		p, err := popAgentRead(plist)
		if err != nil {
			return false
		}
		_, i, err := popAgentInstances(p.doc)
		return err == nil && i >= 0
	}
	return &Agent{
		ID: "popagent", Name: "PopAgent", Icon: "popagent", Aliases: []string{"pop-agent", "popagent-ai"},
		Path: plist,
		UA:   []string{"popagent"},
		detect: func() bool {
			return runtime.GOOS == "darwin" && macBundle(popAgentApp)
		},
		Notice: func() string {
			if wired() && Running(popAgentProc...) {
				return noticePopAgent.String()
			}
			return ""
		},
		// a sync while it runs is written as well: PopAgent's next save puts
		// back what it holds, and the next sync magpie's models
		Sync: func() error {
			if !wired() {
				return nil
			}
			return write(true)
		},
		ListsModels: true,
		Fields: []Field{{
			Key: "provider", Label: "provider", Wire: true,
			Get: func() string {
				if wired() {
					return magpieID
				}
				return ""
			},
			Set: func(v string) error {
				if popAgentRunning() {
					return errPopAgentRunning
				}
				return write(v != "")
			},
			Options: func(map[string]string) []Option {
				return []Option{{Value: magpieID, Label: "magpie", Icon: "magpie", Note: "every magpie model in PopAgent's model picker"}}
			},
		}},
	}
}

// popAgentRunning says PopAgent is open.
var popAgentRunning = func() bool { return Running(popAgentProc...) }

// popAgentPlist is the file of PopAgent's defaults domain, in the account's
// own Library whatever HOME says, as defaults reads it; under test,
// home's.
func popAgentPlist(home string) string {
	if !testing.Testing() {
		if u, err := user.Current(); err == nil && u.HomeDir != "" {
			home = u.HomeDir
		}
	}
	return filepath.Join(home, "Library", "Preferences", popAgentDomain+".plist")
}

// popAgentNow is the time as Swift's Date encodes it: seconds since 2001.
var popAgentNow = func() float64 {
	return time.Since(time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC)).Seconds()
}

// popAgentInstance is magpie's provider, as PopAgent's Providers page writes
// a custom one.
type popAgentInstance struct {
	SourceID         string            `json:"sourceID"`
	ID               string            `json:"id"`
	DisplayName      string            `json:"displayName"`
	BaseURL          string            `json:"baseURL"`
	AuthKind         string            `json:"authKind"`
	ModelIDs         []string          `json:"modelIDs"`
	ModelAliases     map[string]string `json:"modelAliases"`
	SupportsThinking bool              `json:"supportsThinking"`
	ThinkingSupport  string            `json:"thinkingSupport"`
	ImageSupport     string            `json:"imageSupport"`
	IsEnabled        bool              `json:"isEnabled"`
	CreatedAt        float64           `json:"createdAt"`
}

// popAgentInstanceFor is magpie's provider for a gateway at gw: its chat
// completions at the address that names PopAgent, no key, and the models
// picked for it, each once.
func popAgentInstanceFor(gw string) popAgentInstance {
	e := popAgentInstance{SourceID: "custom", ID: popAgentID, DisplayName: "magpie",
		BaseURL: keyedAgentURL(gw, "popagent") + "/v1", AuthKind: "none", ModelIDs: []string{},
		ModelAliases: map[string]string{}, ThinkingSupport: "automatic", ImageSupport: "automatic", IsEnabled: true}
	seen := map[string]bool{}
	for _, m := range sharedModels("popagent") {
		if m.ID == "" || seen[m.ID] {
			continue
		}
		seen[m.ID] = true
		e.ModelIDs = append(e.ModelIDs, m.ID)
	}
	return e
}

// popAgentInstances are the document's instances as written, and the place
// of magpie's among them (-1 for none). A document that isn't a JSON
// object, isn't version 1, or whose instances aren't a list is an error:
// PopAgent wouldn't read it as its providers, and magpie leaves it alone.
func popAgentInstances(doc []byte) (list []json.RawMessage, i int, err error) {
	i = -1
	if doc == nil {
		return nil, i, nil
	}
	if !json.Valid(doc) || !gjson.ParseBytes(doc).IsObject() {
		return nil, i, errors.New("PopAgent's providers aren't JSON it reads, so magpie leaves them alone")
	}
	if v := gjson.GetBytes(doc, "version"); v.Exists() && v.Raw != "1" {
		return nil, i, fmt.Errorf("PopAgent's providers are version %s, which magpie doesn't know, so it leaves them alone", v.Raw)
	}
	raw := gjson.GetBytes(doc, "instances")
	if !raw.Exists() || raw.Type == gjson.Null {
		return nil, i, nil
	}
	if !raw.IsArray() || json.Unmarshal([]byte(raw.Raw), &list) != nil {
		return nil, i, errors.New("PopAgent's providers aren't a list, so magpie leaves them alone")
	}
	for j, e := range list {
		if strings.EqualFold(gjson.GetBytes(e, "id").String(), popAgentID) {
			return list, j, nil
		}
	}
	return list, i, nil
}

// popAgentWire puts magpie's instance into the document doc (nil for none,
// when one is made). An instance there already keeps the name, the on/off
// and the aliases the user gave it, and what PopAgent added to it, and is
// stamped modifiedAt now when it changes; the document is given back as it
// was when nothing would change.
func popAgentWire(doc []byte, want popAgentInstance, now float64) ([]byte, error) {
	if doc == nil {
		doc = []byte(`{"instances":[],"version":1}`)
	}
	list, i, err := popAgentInstances(doc)
	if err != nil {
		return nil, err
	}
	if i < 0 {
		want.CreatedAt = now
		b, err := json.Marshal(want)
		if err != nil {
			return nil, err
		}
		return jsonSetKeys(doc, []jsonKV{{"instances", joinRaw(append(list, b))}}), nil
	}
	ids, _ := json.Marshal(want.ModelIDs)
	set := []jsonKV{
		{"sourceID", []byte(`"custom"`)},
		{"baseURL", popAgentJSON(want.BaseURL)},
		{"authKind", []byte(`"none"`)},
		{"modelIDs", ids},
	}
	entry := jsonSetKeys(list[i], set)
	if string(entry) == string(list[i]) {
		return doc, nil
	}
	list[i] = jsonSetKeys(entry, []jsonKV{{"modifiedAt", popAgentJSON(now)}})
	return jsonSetKeys(doc, []jsonKV{{"instances", joinRaw(list)}}), nil
}

// popAgentUnwire takes magpie's instance out of the document doc; a
// document left with nothing but what magpie made goes (nil).
func popAgentUnwire(doc []byte) ([]byte, error) {
	list, i, err := popAgentInstances(doc)
	if err != nil || doc == nil {
		return doc, err
	}
	if i < 0 {
		return doc, nil
	}
	list = append(list[:i], list[i+1:]...)
	doc = jsonSetKeys(doc, []jsonKV{{"instances", joinRaw(list)}})
	var rest map[string]json.RawMessage
	if len(list) == 0 && json.Unmarshal(doc, &rest) == nil && len(rest) == 2 && string(rest["version"]) == "1" {
		if _, ok := rest["instances"]; ok {
			return nil, nil
		}
	}
	return doc, nil
}

func popAgentJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

// popAgentPrefs is what magpie reads of PopAgent's defaults domain: its
// providers' document (nil for none) and its provider pick.
type popAgentPrefs struct {
	doc  []byte
	pick string
}

// popAgentRead reads PopAgent's defaults domain, whose file is at plist:
// nothing where there is none. Under test it reads no domain, as a
// defaults domain can't be put in a test's HOME; a test gives it a fake.
var popAgentRead = func(plist string) (popAgentPrefs, error) {
	if testing.Testing() {
		return popAgentPrefs{}, errors.New("PopAgent's defaults are isolated in tests")
	}
	if _, err := os.Stat(plist); errors.Is(err, os.ErrNotExist) {
		return popAgentPrefs{}, nil
	}
	return filememo.Read("popagent defaults", plist, func([]byte) (popAgentPrefs, error) {
		out, err := proc.Command("defaults", "export", popAgentDomain, "-").Output()
		if err != nil {
			return popAgentPrefs{}, fmt.Errorf("PopAgent's settings could not be read: %w", err)
		}
		return popAgentParse(out)
	})
}

var (
	popAgentDocRe  = lazyre.New(`\n\t<key>providerSettings\.document</key>\s*<data>([^<]*)</data>`)
	popAgentPickRe = lazyre.New(`\n\t<key>provider</key>\s*<string>([^<]*)</string>`)
)

// popAgentParse is what `defaults export` printed of PopAgent's domain:
// keys of its top dictionary are a tab in, so one of the same name in a
// dictionary under it isn't taken.
func popAgentParse(out []byte) (popAgentPrefs, error) {
	var p popAgentPrefs
	if m := popAgentDocRe.FindSubmatch(out); m != nil {
		b, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(string(m[1])), ""))
		if err != nil {
			return p, fmt.Errorf("PopAgent's providers could not be read: %w", err)
		}
		p.doc = b
	}
	if m := popAgentPickRe.FindSubmatch(out); m != nil {
		p.pick = html.UnescapeString(string(m[1]))
	}
	return p, nil
}

// popAgentWrite writes doc as PopAgent's providers' document over was (nil
// takes the key out), and unpick takes its provider pick out with it.
// Nothing is written when nothing changes.
var popAgentWrite = func(was popAgentPrefs, doc []byte, unpick bool) error {
	// defaults writes the user's own domain whatever HOME says, so the
	// disconnect preview's copy would be the real one (disconnectDryRun)
	if disconnectDryRun.Load() {
		return errPreviewLive
	}
	if testing.Testing() {
		return errors.New("PopAgent's defaults are isolated in tests")
	}
	defaults := func(args ...string) error {
		if out, err := proc.Command("defaults", args...).CombinedOutput(); err != nil {
			return fmt.Errorf("PopAgent's settings could not be written: %v: %s", err, strings.TrimSpace(string(out)))
		}
		return nil
	}
	switch {
	case doc == nil && was.doc != nil:
		if err := defaults("delete", popAgentDomain, popAgentDocKey); err != nil {
			return err
		}
	case doc != nil && string(doc) != string(was.doc):
		if err := defaults("write", popAgentDomain, popAgentDocKey, "-data", hex.EncodeToString(doc)); err != nil {
			return err
		}
	}
	filememo.DropKind("popagent defaults")
	if unpick {
		for _, k := range []string{"provider", "modelId", "modelSelection"} {
			defaults("delete", popAgentDomain, k) // one not there is fine
		}
	}
	return nil
}
