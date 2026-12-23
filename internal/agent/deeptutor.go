package agent

// DeepTutor (github.com/HKUDS/DeepTutor, v1.7.7 read) is an AI tutoring
// app: a Python core with a web UI, run from its CLI or from the Open
// DeepTutor desktop app (apps/desktop, Electron) for macOS, Windows and
// Linux. Everything it keeps lives under a runtime home
// (deeptutor/runtime/home.py): the CLI's is the folder it runs in or
// $DEEPTUTOR_HOME, and the desktop app's is a folder of its own
// (apps/desktop/src/main.mjs: Electron's appData, %LOCALAPPDATA% on
// Windows, + "Open DeepTutor/workspace"). magpie wires the desktop app's:
// a CLI's home is any folder at all, and nothing records which.
//
// Its models are in data/user/settings/model_catalog.json under that home
// (deeptutor/services/config/model_catalog.py), one list of profiles per
// service. The chat model is services.llm's active profile and its active
// model. magpie adds a profile of its own there, in the shape DeepTutor's
// own non-interactive setup writes one (deeptutor_cli/setup_config.py):
//
//	{"id":"llm-profile-magpie","name":"magpie","binding":"custom",
//	 "base_url":"http://127.0.0.1:3425/v1","api_key":"<key>",
//	 "api_version":"","extra_headers":{},"api_format":"openai_chat",
//	 "wire_api":"chat_completions",
//	 "models":[{"id":"llm-model-magpie","name":"<model>","model":"<model>"}],
//	 "service_overrides":{"search":{"enabled":true,"binding":"firecrawl",
//	  "base_url":"http://127.0.0.1:3425/firecrawl/v2/search"}}}
//
// and makes it the active one (services.llm.active_profile_id and
// active_model_id). Binding custom is DeepTutor's OpenAI-compatible
// endpoint of the user's (provider_registry.py), and openai_chat its chat
// completions; it sends api_key as a Bearer key, which names DeepTutor to
// the gateway (agentKeyAt). The user's own profiles, embedding, search and
// every other service stay as they are. The active ids the user had are
// kept aside (keyWas), and Disconnect takes magpie's profile out and puts
// them back, unless the user has picked another of their own since.
//
// DeepTutor writes the file whole, through a temporary file renamed over
// it, under a lock on .locks/model_catalog.json.lock beside it (fcntl's
// flock, msvcrt's lock on byte 0 on Windows); magpie takes the same lock
// for its read and write, so neither writes over the other.
//
// magpie sets the chat model only. The others are picked in DeepTutor's
// own Settings, which reads what a provider has from its /v1/models: the
// gateway lists DeepTutor's key its models for embeddings, speech,
// transcription and images too, marked as DeepTutor tells them apart
// (internal/gateway/deeptutor_models.go; anan_0615 on X). A knowledge
// base needs an embedding model, whose vectors its index is built with:
// one magpie switched would leave every index unreadable, so magpie never
// sets or changes it, and the row says where to pick one while none is
// set.
//
// Search is offered the same way, for DeepTutor to use the search set up in
// magpie rather than ask for a search key of its own: service_overrides
// says which services a provider is for and with which of DeepTutor's
// adapters, and its Firecrawl one posts to the base_url given as it is, so
// magpie's provider names the gateway's Firecrawl route
// (internal/gateway/firecrawl.go). That lists magpie among the providers a
// search can be added from; the search DeepTutor uses is the user's pick
// there, and never magpie's to change. A service_overrides.search of the
// user's own, off included, stays.
//
// What the user picked of magpie's for the other services stays through a
// Disconnect, broken until they connect again under the same profile id.
// Search can't: one search setup whose provider is gone fails every search
// (provider_runtime.py resolves them all, and raises), where DeepTutor
// would go on to another. So those on magpie's profile go out with it and
// come back with it (deeptutorSearchOut, deeptutorSearchBack).
//
// A running DeepTutor keeps the chat settings it resolved
// (services/llm/config.py's cache, cleared only by its own Settings), so
// an open Open DeepTutor needs a restart to use magpie's model: the row
// says so, and offers a Restart of Open DeepTutor.app on macOS
// (restartApps).

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/filelock"
	"github.com/yetone/magpie/internal/gateway"
)

const (
	deeptutorID      = "deeptutor"
	deeptutorProfile = "llm-profile-magpie"
	deeptutorModel   = "llm-model-magpie"
)

// deeptutorMac is Open DeepTutor's macOS bundle (apps/desktop's
// scripts/lib/stage.mjs: org.deeptutor.open-desktop, named Open
// DeepTutor, Electron's executable of the same name).
var deeptutorMac = desktopApp{id: "org.deeptutor.open-desktop", names: []string{"Open DeepTutor.app"}}

// deeptutorProc is Open DeepTutor's process: its executable inside the
// bundle on macOS, and open-deeptutor (the deb's /usr/bin/open-deeptutor,
// the AppImage's) on Linux.
var deeptutorProc = []string{`Open DeepTutor\.app/Contents/MacOS/Open DeepTutor( |$)`, `(^|/)open-deeptutor( |$)`}

var (
	noticeDeepTutor      = newNotice("If Open DeepTutor is open, restart it to use magpie's models.")
	noticeDeepTutorEmbed = newNotice("magpie sets DeepTutor's chat model only. Knowledge bases also need an embedding model: set one in DeepTutor's Settings.")
	noticeDeepTutorPick  = newNotice("Knowledge bases also need an embedding model: pick one of magpie's in DeepTutor's Settings.")
)

// errDeepTutorFirst is a change asked for before Open DeepTutor has made
// its settings, which it does as it first starts.
var errDeepTutorFirst = errors.New("Open DeepTutor hasn't made its settings yet: open it once, then try again")

// deeptutorHome is Open DeepTutor's runtime home: Electron's appData
// (Application Support on macOS, $XDG_CONFIG_HOME or ~/.config on Linux),
// or %LOCALAPPDATA% on Windows, + Open DeepTutor/workspace.
func deeptutorHome(home, cfg string) string {
	base := cfg
	switch runtime.GOOS {
	case "darwin":
		base = filepath.Join(home, "Library", "Application Support")
	case "windows":
		base = appdir.Getenv("LOCALAPPDATA")
		if base == "" {
			base = filepath.Join(home, "AppData", "Local")
		}
	}
	return filepath.Join(base, "Open DeepTutor", "workspace")
}

// deeptutorLock takes DeepTutor's own lock on its model catalog, as its
// ModelCatalogService does: the file in .locks beside it, written a
// zero byte first when empty as DeepTutor writes it (on Windows a
// DeepTutor writing that byte under magpie's lock would fail). Held by
// a DeepTutor past filelock.Wait, it is an error: magpie writes nothing
// it might write over.
func deeptutorLock(path string) (unlock func(), err error) {
	dir := filepath.Join(filepath.Dir(path), ".locks")
	lp := filepath.Join(dir, filepath.Base(path)+".lock")
	if !isFile(path) {
		return func() {}, nil // nothing to write over: deeptutorRead says so
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	if fi, err := os.Stat(lp); err != nil || fi.Size() == 0 {
		if f, err := os.OpenFile(lp, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); err == nil {
			if st, err := f.Stat(); err == nil && st.Size() == 0 {
				f.Write([]byte{0})
			}
			f.Close()
		}
	}
	unlock, held := filelock.Lock(lp, filelock.Wait)
	if !held {
		return nil, fmt.Errorf("DeepTutor is changing its settings (%s is held): try again", lp)
	}
	return unlock, nil
}

// deeptutorRead is the catalog as DeepTutor wrote it; an error when it
// isn't there, or can't be read as a JSON object, which magpie never
// writes over (DeepTutor itself would start again from its defaults).
func deeptutorRead(path string) (gjson.Result, error) {
	if !isFile(path) {
		return gjson.Result{}, errDeepTutorFirst
	}
	raw, err := edit.Read(path)
	if err != nil {
		return gjson.Result{}, err
	}
	if !json.Valid(raw) || !gjson.ParseBytes(raw).IsObject() {
		return gjson.Result{}, fmt.Errorf("%s isn't JSON magpie can read, so magpie leaves it as it is", path)
	}
	return gjson.ParseBytes(raw), nil
}

// deeptutorOurs is the index of magpie's profile in services.llm.profiles,
// -1 when it isn't there, and the profiles.
func deeptutorOurs(root gjson.Result) (int, []gjson.Result) {
	ps := root.Get("services.llm.profiles").Array()
	for i, p := range ps {
		if p.Get("id").String() == deeptutorProfile {
			return i, ps
		}
	}
	return -1, ps
}

// deeptutorActive is the chat model DeepTutor runs on, as its
// get_active_profile and get_active_model find it: the active profile,
// or the first with models that is not a provider only; its active
// model, or its first.
func deeptutorActive(root gjson.Result) (profile, model gjson.Result) {
	llm := root.Get("services.llm")
	ap, am := llm.Get("active_profile_id").String(), llm.Get("active_model_id").String()
	ps := llm.Get("profiles").Array()
	for _, p := range ps {
		if p.Get("id").String() == ap && !p.Get("provider_only").Bool() {
			profile = p
			break
		}
	}
	if !profile.Exists() {
		for _, p := range ps {
			if !p.Get("provider_only").Bool() && len(p.Get("models").Array()) > 0 {
				profile = p
				break
			}
		}
	}
	ms := profile.Get("models").Array()
	for _, m := range ms {
		if m.Get("id").String() == am {
			return profile, m
		}
	}
	if len(ms) > 0 {
		return profile, ms[0]
	}
	return profile, gjson.Result{}
}

// deeptutorOwnModels are the models of the user's own chat profiles:
// each one's profile id, model id and model, the first of a model named
// twice.
func deeptutorOwnModels(root gjson.Result) [][3]string {
	var out [][3]string
	seen := map[string]bool{}
	for _, p := range root.Get("services.llm.profiles").Array() {
		if p.Get("id").String() == deeptutorProfile || p.Get("provider_only").Bool() {
			continue
		}
		for _, m := range p.Get("models").Array() {
			v := m.Get("model").String()
			if v == "" || seen[v] {
				continue
			}
			seen[v] = true
			out = append(out, [3]string{p.Get("id").String(), m.Get("id").String(), v})
		}
	}
	return out
}

// deeptutorEmbeds says DeepTutor has an embedding model set.
func deeptutorEmbeds(root gjson.Result) bool {
	for _, p := range root.Get("services.embedding.profiles").Array() {
		for _, m := range p.Get("models").Array() {
			if m.Get("model").String() != "" {
				return true
			}
		}
	}
	return false
}

// deeptutorEntry is magpie's chat profile, in the order DeepTutor's own
// setup writes one.
type deeptutorEntry struct {
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	Binding      string            `json:"binding"`
	BaseURL      string            `json:"base_url"`
	APIKey       string            `json:"api_key"`
	APIVersion   string            `json:"api_version"`
	ExtraHeaders map[string]string `json:"extra_headers"`
	APIFormat    string            `json:"api_format"`
	WireAPI      string            `json:"wire_api"`
	Models       []deeptutorModelE `json:"models"`
	// Services is what the profile is for besides its own service, by
	// DeepTutor's name of each
	Services map[string]deeptutorService `json:"service_overrides"`
}

// deeptutorService is a service a profile is used for (DeepTutor's
// ProviderServiceOverrides): the adapter it is asked with and where.
type deeptutorService struct {
	Enabled bool   `json:"enabled"`
	Binding string `json:"binding"`
	BaseURL string `json:"base_url"`
}

type deeptutorModelE struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Model string `json:"model"`
}

func deeptutorEntryFor(gw, model string) deeptutorEntry {
	return deeptutorEntry{
		ID: deeptutorProfile, Name: "magpie", Binding: "custom",
		BaseURL: gw + "/v1", APIKey: agentKeyAt(deeptutorID, gw),
		ExtraHeaders: map[string]string{}, APIFormat: "openai_chat", WireAPI: "chat_completions",
		Models:   []deeptutorModelE{{ID: deeptutorModel, Name: model, Model: model}},
		Services: map[string]deeptutorService{"search": deeptutorSearchAt(gw)},
	}
}

// deeptutorSearchAt is magpie's search as DeepTutor's Firecrawl adapter
// asks it, at the gateway gw.
func deeptutorSearchAt(gw string) deeptutorService {
	return deeptutorService{Enabled: true, Binding: "firecrawl", BaseURL: gw + gateway.FirecrawlSearchPath}
}

// deeptutorSearch is what offers magpie's search on have, magpie's profile
// at path at: written when nothing is said of search there, and following
// the gateway's address; a search of the user's own is left as it is, and
// so is one they turned off.
func deeptutorSearch(at string, have gjson.Result, gw string) []edit.KV {
	want := deeptutorSearchAt(gw)
	services := have.Get("service_overrides")
	if !services.IsObject() {
		return []edit.KV{{Path: at + ".service_overrides", Value: map[string]deeptutorService{"search": want}}}
	}
	search := services.Get("search")
	if !search.IsObject() {
		return []edit.KV{{Path: at + ".service_overrides.search", Value: want}}
	}
	u := search.Get("base_url").String()
	if search.Get("binding").String() != want.Binding || !strings.HasSuffix(u, gateway.FirecrawlSearchPath) || u == want.BaseURL {
		return nil
	}
	// not magpie's own on an older port: the user's proxy or a Firecrawl of
	// theirs, unless it is where this profile's models were asked too
	was := strings.TrimSuffix(have.Get("base_url").String(), "/v1") + gateway.FirecrawlSearchPath
	if _, elsewhere := proxyBase(u, want.BaseURL); elsewhere && (u != was || reachesMagpie(u, want.BaseURL)) {
		return nil
	}
	return []edit.KV{{Path: at + ".service_overrides.search.base_url", Value: want.BaseURL}}
}

// deeptutorSearches is the search setups a Disconnect took out with
// magpie's profile, for the next connect to put back.
type deeptutorSearches struct {
	Profiles []json.RawMessage `json:"profiles"`
	// Active is the one of them DeepTutor searched with, and Then what it
	// was left on instead
	Active string `json:"active,omitempty"`
	Then   string `json:"then,omitempty"`
}

// deeptutorSearchOut is what takes the search setups on magpie's profile
// out of root, and what they were. With the one in use among them DeepTutor
// is left on the first of the user's own, else on none, which is its
// DuckDuckGo, as when one is deleted there (registry_edit.py's
// _select_remaining).
func deeptutorSearchOut(root gjson.Result) (set []edit.KV, out deeptutorSearches) {
	search := root.Get("services.search")
	active := search.Get("active_profile_id").String()
	keep := []json.RawMessage{}
	for _, p := range search.Get("profiles").Array() {
		if ref := p.Get("provider_ref"); ref.Get("service").String() == "llm" && ref.Get("profile_id").String() == deeptutorProfile {
			out.Profiles = append(out.Profiles, json.RawMessage(p.Raw))
			if id := p.Get("id").String(); id != "" && id == active {
				out.Active = id
			}
			continue
		}
		keep = append(keep, json.RawMessage(p.Raw))
		if out.Then == "" && !p.Get("provider_only").Bool() {
			out.Then = p.Get("id").String()
		}
	}
	if len(out.Profiles) == 0 {
		return nil, out
	}
	set = []edit.KV{{Path: "services.search.profiles", Value: keep}}
	if out.Active == "" {
		out.Then = ""
		return set, out
	}
	var then any // null
	if out.Then != "" {
		then = out.Then
	}
	return append(set, edit.KV{Path: "services.search.active_profile_id", Value: then}), out
}

// deeptutorSearchBack is what puts back into root the search setups a
// Disconnect took out, was, and the pick among them unless the user has
// picked another search since.
func deeptutorSearchBack(root gjson.Result, was string) []edit.KV {
	var out deeptutorSearches
	if was == "" || json.Unmarshal([]byte(was), &out) != nil {
		return nil
	}
	search := root.Get("services.search")
	have := map[string]bool{}
	var list []json.RawMessage
	for _, p := range search.Get("profiles").Array() {
		have[p.Get("id").String()] = true
		list = append(list, json.RawMessage(p.Raw))
	}
	n := len(list)
	for _, p := range out.Profiles {
		if id := gjson.GetBytes(p, "id").String(); !have[id] {
			have[id] = true
			list = append(list, p)
		}
	}
	var set []edit.KV
	if len(list) > n {
		set = append(set, edit.KV{Path: "services.search.profiles", Value: list})
	}
	if out.Active != "" && have[out.Active] && search.Get("active_profile_id").String() == out.Then {
		set = append(set, edit.KV{Path: "services.search.active_profile_id", Value: out.Active})
	}
	return set
}

// deeptutorKept is what changes to make have, magpie's profile at path at,
// one for entry again: the address, the key, the formats and magpie's own
// model of it. What the user or DeepTutor added stays: the services it is
// set to be used for (service_overrides), the list DeepTutor fetched from
// it (discovery), without which its Models pages don't offer the provider,
// further models, headers, a name of the user's.
func deeptutorKept(at string, have gjson.Result, entry deeptutorEntry) []edit.KV {
	var set []edit.KV
	for _, f := range []struct{ key, val string }{
		{"binding", entry.Binding}, {"base_url", entry.BaseURL}, {"api_key", entry.APIKey},
		{"api_format", entry.APIFormat}, {"wire_api", entry.WireAPI},
	} {
		if r := have.Get(f.key); r.Type != gjson.String || r.String() != f.val {
			set = append(set, edit.KV{Path: at + "." + f.key, Value: f.val})
		}
	}
	// a profile whose last model was removed in DeepTutor is kept as a
	// provider for the other services, which is no chat model's
	if have.Get("provider_only").Bool() {
		set = append(set, edit.KV{Path: at + ".provider_only", Value: false})
	}
	own := entry.Models[0]
	ms := have.Get("models").Array()
	for i, m := range ms {
		if m.Get("id").String() != own.ID {
			continue
		}
		// another model's: what DeepTutor keeps of the old one (its context
		// window) isn't this one's
		if m.Get("model").String() != own.Model {
			set = append(set, edit.KV{Path: fmt.Sprintf("%s.models.%d", at, i), Value: own})
		}
		return set
	}
	list := []any{own}
	for _, m := range ms {
		list = append(list, json.RawMessage(m.Raw))
	}
	return append(set, edit.KV{Path: at + ".models", Value: list})
}

// deeptutorWithout is the profiles with the one at i left out, each
// other one as it was written.
func deeptutorWithout(ps []gjson.Result, i int) json.RawMessage {
	out := make([]json.RawMessage, 0, len(ps))
	for j, p := range ps {
		if j != i {
			out = append(out, json.RawMessage(p.Raw))
		}
	}
	b, _ := json.Marshal(out)
	return b
}

func deeptutor(home, cfg string) *Agent {
	dir := deeptutorHome(home, cfg)
	path := filepath.Join(dir, "data", "user", "settings", "model_catalog.json")
	keyWas := "deeptutor:" + path + ":was"
	keySearch := "deeptutor:" + path + ":search"
	// read is the catalog for a look, which writes nothing: read again
	// only once the file changed (edit's held read), as a row's poll
	// asks on() and the model several times
	read := func() gjson.Result {
		raw, ok := edit.GetJSONRaw(path, "@this")
		if !ok {
			return gjson.Result{}
		}
		return gjson.Parse(raw)
	}
	// on: magpie added its profile and it is still the one DeepTutor runs
	// on. A model of the user's own spelled as one of magpie's (an
	// OpenRouter "vendor/model") is theirs otherwise.
	on := func() bool {
		if len(peek(keyWas)) == 0 {
			return false
		}
		p, _ := deeptutorActive(read())
		return p.Get("id").String() == deeptutorProfile
	}
	model := func() string {
		_, m := deeptutorActive(read())
		return m.Get("model").String()
	}
	// ours reads a key of magpie's profile, for wiringOff
	ours := func(k string) (string, bool) {
		i, ps := deeptutorOurs(read())
		if i < 0 {
			return "", false
		}
		r := ps[i].Get(k)
		return r.String(), r.Exists()
	}
	// pick makes the user's own model v the active one
	pick := func(root gjson.Result, v string) ([]edit.KV, error) {
		for _, m := range deeptutorOwnModels(root) {
			if m[2] == v {
				return []edit.KV{
					{Path: "services.llm.active_profile_id", Value: m[0]},
					{Path: "services.llm.active_model_id", Value: m[1]},
				}, nil
			}
		}
		return nil, fmt.Errorf("DeepTutor has no model %q of its own", v)
	}
	connect := func(v string) error {
		unlock, err := deeptutorLock(path)
		if err != nil {
			return err
		}
		defer unlock()
		root, err := deeptutorRead(path)
		if err != nil {
			return err
		}
		if len(peek(keyWas)) == 0 {
			was := map[string]json.RawMessage{}
			for _, k := range []string{"active_profile_id", "active_model_id"} {
				if r := root.Get("services.llm." + k); r.Exists() {
					was[k] = json.RawMessage(r.Raw)
				}
			}
			b, _ := json.Marshal(was)
			stash(map[string]string{keyWas: string(b)})
		}
		entry := deeptutorEntryFor(gateway.URL(), v)
		set := []edit.KV{
			{Path: "services.llm.active_profile_id", Value: deeptutorProfile},
			{Path: "services.llm.active_model_id", Value: deeptutorModel},
		}
		if i, ps := deeptutorOurs(root); i >= 0 {
			at := fmt.Sprintf("services.llm.profiles.%d", i)
			set = append(append(set, deeptutorKept(at, ps[i], entry)...), deeptutorSearch(at, ps[i], gateway.URL())...)
		} else {
			list := make([]any, 0, len(ps)+1)
			for _, p := range ps {
				list = append(list, json.RawMessage(p.Raw))
			}
			set = append(set, edit.KV{Path: "services.llm.profiles", Value: append(list, entry)})
		}
		searches := peek(keySearch)
		if err := edit.SetJSON(path, append(set, deeptutorSearchBack(root, searches[keySearch])...)...); err != nil {
			return err
		}
		forgetValues(searches)
		return nil
	}
	// restore takes magpie's profile out and puts back the active ids the
	// user had where magpie's are still the active ones, then v as the
	// model when it is one; the stash goes once that is written. The search
	// setups on magpie's profile go with it, kept aside for the next connect
	restore := func(v string, held map[string]string) error {
		unlock, err := deeptutorLock(path)
		if err != nil {
			return err
		}
		defer unlock()
		root, err := deeptutorRead(path)
		if errors.Is(err, errDeepTutorFirst) {
			forgetValues(held) // DeepTutor's settings are gone: nothing to put back
			return nil
		}
		if err != nil {
			return err
		}
		var was map[string]json.RawMessage
		if err := json.Unmarshal([]byte(held[keyWas]), &was); err != nil {
			return err
		}
		var set []edit.KV
		if i, ps := deeptutorOurs(root); i >= 0 {
			set = append(set, edit.KV{Path: "services.llm.profiles", Value: deeptutorWithout(ps, i)})
		}
		out, searches := deeptutorSearchOut(root)
		set = append(set, out...)
		// a fallback the user added on magpie's profile would name one gone
		if fb := root.Get("services.llm.fallbacks"); fb.IsArray() {
			var keep []json.RawMessage
			dropped := false
			for _, f := range fb.Array() {
				if f.Get("profile_id").String() == deeptutorProfile {
					dropped = true
					continue
				}
				keep = append(keep, json.RawMessage(f.Raw))
			}
			if dropped {
				if keep == nil {
					keep = []json.RawMessage{}
				}
				set = append(set, edit.KV{Path: "services.llm.fallbacks", Value: keep})
			}
		}
		if root.Get("services.llm.active_profile_id").String() == deeptutorProfile {
			for _, k := range []string{"active_profile_id", "active_model_id"} {
				val := json.RawMessage("null")
				if r, ok := was[k]; ok {
					val = r
				}
				set = append(set, edit.KV{Path: "services.llm." + k, Value: val})
			}
		}
		if v != "" {
			kv, err := pick(root, v)
			if err != nil {
				return err
			}
			set = append(set, kv...)
		}
		if len(searches.Profiles) > 0 {
			b, err := json.Marshal(searches)
			if err != nil {
				return err
			}
			if err := stashSave(map[string]string{keySearch: string(b)}); err != nil {
				return err
			}
		}
		if len(set) > 0 {
			if err := edit.SetJSON(path, set...); err != nil {
				return err
			}
		}
		forgetValues(held)
		return nil
	}
	return atomic(&Agent{
		ID: deeptutorID, Name: "DeepTutor", Icon: "deeptutor-color",
		Aliases: []string{"open-deeptutor", "deep-tutor"}, NoNames: true,
		Spelled: func(string) bool { return on() },
		Dir:     dir, Path: path,
		// installed on a Mac, an Open DeepTutor that has run here, or one
		// still on magpie's profile, which a Disconnect then takes out
		detect: func() bool {
			return runtime.GOOS == "darwin" && macBundle(deeptutorMac) || isDir(dir) || on()
		},
		Notice: func() string {
			if !on() {
				return ""
			}
			if Running(deeptutorProc...) {
				return noticeDeepTutor.String()
			}
			if deeptutorEmbeds(read()) {
				return ""
			}
			if len(gateway.EmbeddingModelsFor(deeptutorID)) > 0 {
				return noticeDeepTutorPick.String()
			}
			return noticeDeepTutorEmbed.String()
		},
		Check: func() string {
			if !on() {
				return ""
			}
			gw := gateway.URL()
			return wiringOff("DeepTutor", path, ours, "base_url", gw+"/v1", "api_key", agentKeyAt(deeptutorID, gw))
		},
		// the gateway's address or key moved: follow it while a model of
		// magpie's is picked, and write nothing when nothing moved. One
		// connected before magpie offered its search gets it here
		Sync: func() error {
			if !on() || !isMagpie(model()) {
				return nil
			}
			unlock, err := deeptutorLock(path)
			if err != nil {
				return err
			}
			defer unlock()
			root, err := deeptutorRead(path)
			if err != nil {
				return err
			}
			i, ps := deeptutorOurs(root)
			if i < 0 {
				return nil
			}
			gw := gateway.URL()
			key := agentKeyAt(deeptutorID, gw)
			at := fmt.Sprintf("services.llm.profiles.%d", i)
			set := deeptutorSearch(at, ps[i], gw)
			if u := ps[i].Get("base_url").String(); u != gw+"/v1" && !(u != "" && reachesMagpie(u, gw+"/v1")) {
				set = append(set, edit.KV{Path: at + ".base_url", Value: gw + "/v1"})
			}
			if k := ps[i].Get("api_key").String(); !keyHolds(k, key) {
				set = append(set, edit.KV{Path: at + ".api_key", Value: key})
			}
			if len(set) == 0 {
				return nil
			}
			return edit.SetJSON(path, set...)
		},
		Fields: []Field{{
			Key: "model", Label: "model",
			Get: model,
			Set: func(v string) error {
				if isMagpie(v) {
					return connect(v)
				}
				if held := peek(keyWas); held[keyWas] != "" {
					return restore(v, held)
				}
				if v == "" {
					return nil
				}
				unlock, err := deeptutorLock(path)
				if err != nil {
					return err
				}
				defer unlock()
				root, err := deeptutorRead(path)
				if err != nil {
					return err
				}
				kv, err := pick(root, v)
				if err != nil {
					return err
				}
				return edit.SetJSON(path, kv...)
			},
			Options: func(cur map[string]string) []Option {
				var own []Option
				for _, m := range deeptutorOwnModels(read()) {
					own = append(own, Option{Value: m[2], Icon: modelIcon("", m[2])})
				}
				return withVia(group("DeepTutor", own), deeptutorID, "")
			},
		}},
	}, path)
}

// deeptutorPart is what a running DeepTutor took from its catalog as it
// resolved its chat model: the active profile's address, key, format and
// model.
func deeptutorPart(path string) string {
	root, err := deeptutorRead(path)
	if err != nil {
		return ""
	}
	p, m := deeptutorActive(root)
	var b strings.Builder
	for _, v := range []string{p.Get("id").String(), p.Get("base_url").String(), p.Get("api_key").String(), p.Get("api_format").String(), m.Get("model").String()} {
		b.WriteString(v)
		b.WriteByte(0)
	}
	return b.String()
}
