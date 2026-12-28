package agent

// Tinycast (tinycast.dev, github.com/abue-ammar/tinycast; asked for on X)
// is a launcher for macOS with an AI chat and Quick AI. Its API
// connections are one JSON array kept in its defaults domain,
// com.abueammar.tinycast, as data under the key aiConnections: Swift's
// JSONEncoder over [AIConnection] (AISettingsStore.persistConnections),
// read back with JSONDecoder, all or nothing:
//
//	[…, {"id":"4D414750-4945-4000-8000-4D4147504945","name":"magpie",
//	     "provider":"openAICompatible",
//	     "baseURL":"http://127.0.0.1:3425/agent/tinycast/v1",
//	     "models":["<model>",…],"visionModels":[],
//	     "reasoningOptions":{"<model>":{"efforts":["default","low",…,"none"],
//	                                    "defaultEffort":"default"}}}]
//
// An openAICompatible connection posts OpenAI's chat completions to
// baseURL/chat/completions. Its key, when it has one, is in the Keychain,
// which magpie doesn't write; Tinycast asks for none at a loopback address
// (AIEndpointPolicy.isLoopback: localhost, 127.0.0.1, ::1), and the
// gateway takes a request with no key from this computer. The address
// names Tinycast (gateway.AgentPath). Each model that reasons gets the
// levels it has on Tinycast's ladder, as Tinycast's own declareLevels
// writes them for a gateway ("default" first, "none" last). The default
// pick is aiDefaultModel beside it, {"api":{"connection":<id>,"model":…}};
// magpie never sets it, and takes it out with magpie's connection when it
// names that connection, as Tinycast's removeConnection does.
//
// Only Tinycast's Settings window (a second process of the same
// executable, --role=settings) writes aiConnections; the app reads it when
// it starts and again when Settings tells it a setting changed. So magpie
// writes while Tinycast runs, and the Agents row offers a Restart for it
// to read magpie's connection (restartApps). The array is edited in
// place: magpie's connection goes in and out, the user's stay byte for
// byte, and the name the user gave magpie's, its visionModels and the
// reasoning levels they set for a model stay through a sync. AI is off in
// Tinycast until its Settings › AI › Enable AI is turned on, which is the
// user's to choose, so magpie says so (noticeTinycastAIOff) rather than
// turning it on. A defaults domain is the account's own whatever HOME
// says, so it is read and written there, and no test reaches it
// (tinycastPrefs).

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/proc"
)

// tinycastApp is Tinycast's macOS bundle (its release build's
// PRODUCT_BUNDLE_IDENTIFIER; the Debug build is ….dev, a separate domain).
var tinycastApp = desktopApp{id: "com.abueammar.tinycast", names: []string{"Tinycast.app"}}

// tinycastDomain is Tinycast's defaults domain.
const tinycastDomain = "com.abueammar.tinycast"

// tinycastKey is the key of its API connections there; tinycastPickKey
// is its default model's.
const (
	tinycastKey     = "aiConnections"
	tinycastPickKey = "aiDefaultModel"
)

// tinycastID is magpie's connection among Tinycast's: "MAGPIE" in hex, as
// a UUID, which Tinycast's ids are (upper case, as Swift writes one).
const tinycastID = "4D414750-4945-4000-8000-4D4147504945"

// tinycastLadder is Tinycast's ladder of reasoning levels
// (AIConnection.ReasoningOptions.ladder), in its order.
var tinycastLadder = []string{"minimal", "low", "medium", "high", "xhigh", "max"}

var noticeTinycastAIOff = newNotice("AI is off in Tinycast — turn on Enable AI in its Settings › AI to chat with magpie's models.")

func tinycast(home string) *Agent {
	plist := tinycastPlist(home)
	write := func(on bool) error {
		p, err := tinycastRead(plist)
		if err != nil {
			return err
		}
		if !on {
			list, err := tinycastUnwire(p.list)
			if err != nil {
				return err
			}
			return tinycastWrite(p, list, tinycastPicked(p.pick))
		}
		list, err := tinycastWire(p.list, tinycastConnectionFor(gateway.URL()))
		if err != nil {
			return err
		}
		return tinycastWrite(p, list, false)
	}
	read := func() (tinycastPrefs, bool) {
		p, err := tinycastRead(plist)
		if err != nil {
			return p, false
		}
		_, i, err := tinycastConnections(p.list)
		return p, err == nil && i >= 0
	}
	return &Agent{
		ID: "tinycast", Name: "Tinycast", Icon: "tinycast",
		Path: plist,
		UA:   []string{"tinycast"},
		detect: func() bool {
			return runtime.GOOS == "darwin" && macBundle(tinycastApp)
		},
		Notice: func() string {
			if p, ok := read(); ok && !p.aiOn {
				return noticeTinycastAIOff.String()
			}
			return ""
		},
		Sync: func() error {
			if _, ok := read(); !ok {
				return nil
			}
			return write(true)
		},
		ListsModels: true,
		Fields: []Field{{
			Key: "provider", Label: "provider", Wire: true,
			Get: func() string {
				if _, ok := read(); ok {
					return magpieID
				}
				return ""
			},
			Set: func(v string) error { return write(v != "") },
			Options: func(map[string]string) []Option {
				return []Option{{Value: magpieID, Label: "magpie", Icon: "magpie", Note: "every magpie model in Tinycast's model picker"}}
			},
		}},
	}
}

// tinycastPlist is the file of Tinycast's defaults domain (it isn't
// sandboxed), in the account's own Library whatever HOME says, as
// defaults reads it; under test, home's.
func tinycastPlist(home string) string {
	if !testing.Testing() {
		if u, err := user.Current(); err == nil && u.HomeDir != "" {
			home = u.HomeDir
		}
	}
	return filepath.Join(home, "Library", "Preferences", tinycastDomain+".plist")
}

// tinycastReasoning is one model's AIConnection.ReasoningOptions.
type tinycastReasoning struct {
	Efforts       []string `json:"efforts"`
	DefaultEffort string   `json:"defaultEffort,omitempty"`
}

// tinycastConnection is magpie's connection, as Tinycast's Codable
// AIConnection reads one: every field but the two options required.
type tinycastConnection struct {
	ID               string                       `json:"id"`
	Name             string                       `json:"name"`
	Provider         string                       `json:"provider"`
	BaseURL          string                       `json:"baseURL"`
	Models           []string                     `json:"models"`
	VisionModels     []string                     `json:"visionModels"`
	ReasoningOptions map[string]tinycastReasoning `json:"reasoningOptions,omitempty"`
}

// tinycastConnectionFor is magpie's connection for a gateway at gw: chat
// completions at the address that names Tinycast, no key, the models
// picked for it, each once, and the reasoning levels of those that have
// some on Tinycast's ladder.
func tinycastConnectionFor(gw string) tinycastConnection {
	c := tinycastConnection{ID: tinycastID, Name: "magpie", Provider: "openAICompatible",
		BaseURL: keyedAgentURL(gw, "tinycast") + "/v1", Models: []string{}, VisionModels: []string{}}
	seen := map[string]bool{}
	for _, m := range sharedModels("tinycast") {
		if m.ID == "" || seen[m.ID] {
			continue
		}
		seen[m.ID] = true
		c.Models = append(c.Models, m.ID)
		if r, ok := tinycastLevels(m.Efforts); ok {
			if c.ReasoningOptions == nil {
				c.ReasoningOptions = map[string]tinycastReasoning{}
			}
			c.ReasoningOptions[m.ID] = r
		}
	}
	return c
}

// tinycastLevels are a model's efforts as Tinycast's declareLevels
// declares them for a gateway: the ones on its ladder, in its order,
// between "default" (picked at first) and "none" (thinking off); none
// when the model has no level on the ladder.
func tinycastLevels(efforts []string) (tinycastReasoning, bool) {
	var on []string
	for _, l := range tinycastLadder {
		if slices.Contains(efforts, l) {
			on = append(on, l)
		}
	}
	if len(on) == 0 {
		return tinycastReasoning{}, false
	}
	return tinycastReasoning{Efforts: append(append([]string{"default"}, on...), "none"), DefaultEffort: "default"}, true
}

// tinycastConnections are the connections of list as written, and the
// place of magpie's among them (-1 for none). A list that isn't a JSON
// array of objects is an error: Tinycast wouldn't read it as its
// connections, and magpie leaves it alone.
func tinycastConnections(list []byte) (out []json.RawMessage, i int, err error) {
	i = -1
	if list == nil {
		return nil, i, nil
	}
	if !json.Valid(list) || !gjson.ParseBytes(list).IsArray() || json.Unmarshal(list, &out) != nil {
		return nil, i, errors.New("Tinycast's AI connections aren't a list it reads, so magpie leaves them alone")
	}
	for j, e := range out {
		if !gjson.ParseBytes(e).IsObject() {
			return nil, -1, errors.New("Tinycast's AI connections aren't a list it reads, so magpie leaves them alone")
		}
		if i < 0 && strings.EqualFold(gjson.GetBytes(e, "id").String(), tinycastID) {
			i = j
		}
	}
	return out, i, nil
}

// tinycastWire puts magpie's connection into list (nil for none, when one
// is made). A connection there already keeps the name the user gave it,
// its visionModels, and the reasoning levels set for a model it still
// has; the list is given back as it was when nothing would change.
func tinycastWire(list []byte, want tinycastConnection) ([]byte, error) {
	conns, i, err := tinycastConnections(list)
	if err != nil {
		return nil, err
	}
	if i < 0 {
		b, err := json.Marshal(want)
		if err != nil {
			return nil, err
		}
		return joinRaw(append(conns, b)), nil
	}
	entry := conns[i]
	models, _ := json.Marshal(want.Models)
	set := []jsonKV{
		{"provider", tinycastJSON(want.Provider)},
		{"baseURL", tinycastJSON(want.BaseURL)},
		{"models", models},
	}
	if v := gjson.GetBytes(entry, "visionModels"); !v.IsArray() {
		set = append(set, jsonKV{"visionModels", []byte("[]")})
	}
	if v := gjson.GetBytes(entry, "name"); v.Type != gjson.String {
		set = append(set, jsonKV{"name", tinycastJSON(want.Name)})
	}
	if raw, ok := tinycastMergeLevels(gjson.GetBytes(entry, "reasoningOptions"), want); ok {
		set = append(set, jsonKV{"reasoningOptions", raw})
	}
	// a value Swift wrote another way (it escapes "/" as "\/") is the same
	set = slices.DeleteFunc(set, func(kv jsonKV) bool { return tinycastSame(gjson.GetBytes(entry, kv.key), kv.raw) })
	if len(set) == 0 {
		return list, nil
	}
	next := jsonSetKeys(entry, set)
	conns[i] = next
	return joinRaw(conns), nil
}

// tinycastMergeLevels are magpie's connection's reasoning levels after a
// sync: the ones there for a model it still has, as they are, and
// magpie's for a model with none there. False when that is what is there
// already (whatever order Swift wrote the keys in), or there are none
// either way.
func tinycastMergeLevels(have gjson.Result, want tinycastConnection) ([]byte, bool) {
	old := map[string]json.RawMessage{}
	if have.Exists() && have.Type != gjson.Null {
		if !have.IsObject() || json.Unmarshal([]byte(have.Raw), &old) != nil {
			old = map[string]json.RawMessage{}
		}
	}
	merged := map[string]json.RawMessage{}
	for _, m := range want.Models {
		if r, ok := old[m]; ok {
			merged[m] = r
		} else if r, ok := want.ReasoningOptions[m]; ok {
			merged[m] = tinycastJSON(r)
		}
	}
	same := have.IsObject() && len(merged) == len(old)
	for k := range merged {
		if _, ok := old[k]; !ok || string(old[k]) != string(merged[k]) {
			same = false
		}
	}
	if same || len(merged) == 0 && (!have.Exists() || have.Type == gjson.Null) {
		return nil, false
	}
	b, err := json.Marshal(merged)
	if err != nil {
		return nil, false
	}
	return b, true
}

// tinycastUnwire takes magpie's connection out of list; a list left
// empty goes (nil), as Tinycast with none reads no key.
func tinycastUnwire(list []byte) ([]byte, error) {
	conns, i, err := tinycastConnections(list)
	if err != nil || list == nil {
		return list, err
	}
	if i < 0 {
		return list, nil
	}
	conns = append(conns[:i], conns[i+1:]...)
	if len(conns) == 0 {
		return nil, nil
	}
	return joinRaw(conns), nil
}

// tinycastPicked says Tinycast's default model pick is one of magpie's
// connection's.
func tinycastPicked(pick []byte) bool {
	return strings.EqualFold(gjson.GetBytes(pick, "api.connection").String(), tinycastID)
}

// tinycastSame says the value there is raw's, however either is written.
func tinycastSame(have gjson.Result, raw []byte) bool {
	if !have.Exists() {
		return false
	}
	var a, b any
	return json.Unmarshal([]byte(have.Raw), &a) == nil && json.Unmarshal(raw, &b) == nil && reflect.DeepEqual(a, b)
}

func tinycastJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

// tinycastPrefs is what magpie reads of Tinycast's defaults domain: its
// AI connections (nil for none), its default model pick (nil for none)
// and whether its AI is on.
type tinycastPrefs struct {
	list, pick []byte
	aiOn       bool
}

// tinycastRead reads Tinycast's defaults domain, whose file is at plist:
// nothing where there is none. Under test it reads no domain, as a
// defaults domain can't be put in a test's HOME; a test gives it a fake.
var tinycastRead = func(plist string) (tinycastPrefs, error) {
	if testing.Testing() {
		return tinycastPrefs{}, errors.New("Tinycast's defaults are isolated in tests")
	}
	if _, err := os.Stat(plist); errors.Is(err, os.ErrNotExist) {
		return tinycastPrefs{}, nil
	}
	return filememo.Read("tinycast defaults", plist, func([]byte) (tinycastPrefs, error) {
		out, err := proc.Command("defaults", "export", tinycastDomain, "-").Output()
		if err != nil {
			return tinycastPrefs{}, fmt.Errorf("Tinycast's settings could not be read: %w", err)
		}
		return tinycastParse(out)
	})
}

var (
	tinycastListRe = lazyre.New(`\n\t<key>aiConnections</key>\s*<data>([^<]*)</data>`)
	tinycastPickRe = lazyre.New(`\n\t<key>aiDefaultModel</key>\s*<data>([^<]*)</data>`)
	tinycastAIOnRe = lazyre.New(`\n\t<key>aiEnabled</key>\s*<(true|false|integer>1</integer)`)
)

// tinycastParse is what `defaults export` printed of Tinycast's domain:
// keys of its top dictionary are a tab in, so one of the same name in a
// dictionary under it isn't taken.
func tinycastParse(out []byte) (tinycastPrefs, error) {
	var p tinycastPrefs
	data := func(m [][]byte) ([]byte, error) {
		return base64.StdEncoding.DecodeString(strings.Join(strings.Fields(string(m[1])), ""))
	}
	if m := tinycastListRe.FindSubmatch(out); m != nil {
		b, err := data(m)
		if err != nil {
			return p, fmt.Errorf("Tinycast's AI connections could not be read: %w", err)
		}
		p.list = b
	}
	if m := tinycastPickRe.FindSubmatch(out); m != nil {
		p.pick, _ = data(m)
	}
	if m := tinycastAIOnRe.FindSubmatch(out); m != nil {
		p.aiOn = string(m[1]) != "false"
	}
	return p, nil
}

// tinycastPart is magpie's connection as Tinycast reads it at start: what
// a Restart is offered for when it changes (appReads), and not the rest
// of the domain, which Tinycast writes to often.
func tinycastPart(plist string) string {
	p, err := tinycastRead(plist)
	if err != nil {
		return ""
	}
	conns, i, err := tinycastConnections(p.list)
	if err != nil || i < 0 {
		return ""
	}
	return string(conns[i])
}

// tinycastWrite writes list as Tinycast's AI connections over was (nil
// takes the key out), and unpick takes its default model pick out with
// it. Nothing is written when nothing changes.
var tinycastWrite = func(was tinycastPrefs, list []byte, unpick bool) error {
	// defaults writes the user's own domain whatever HOME says, so the
	// disconnect preview's copy would be the real one (disconnectDryRun)
	if disconnectDryRun.Load() {
		return errPreviewLive
	}
	if testing.Testing() {
		return errors.New("Tinycast's defaults are isolated in tests")
	}
	defaults := func(args ...string) error {
		if out, err := proc.Command("defaults", args...).CombinedOutput(); err != nil {
			return fmt.Errorf("Tinycast's settings could not be written: %v: %s", err, strings.TrimSpace(string(out)))
		}
		return nil
	}
	defer filememo.DropKind("tinycast defaults")
	switch {
	case list == nil && was.list != nil:
		if err := defaults("delete", tinycastDomain, tinycastKey); err != nil {
			return err
		}
	case list != nil && string(list) != string(was.list):
		if err := defaults("write", tinycastDomain, tinycastKey, "-data", hex.EncodeToString(list)); err != nil {
			return err
		}
	}
	if unpick && was.pick != nil {
		return defaults("delete", tinycastDomain, tinycastPickKey)
	}
	return nil
}
