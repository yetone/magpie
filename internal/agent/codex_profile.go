package agent

import (
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/agentplug"
	"github.com/yetone/magpie/internal/codexcat"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/lastgood"
)

// Codex's profile-only wiring (hpnjstar on X: `codex -p magpie` on magpie,
// plain `codex` on its own provider). Codex reads --profile <name> from
// <name>.config.toml beside config.toml, a layer with the keys config.toml
// has, and refuses -p while config.toml holds the legacy [profiles.<name>]
// or profile = "<name>" (tried with codex-cli 0.165.0). So magpie writes
// magpie.config.toml alone: model_provider, model, effort, the catalog and
// its own [model_providers.magpie]. config.toml, its top-level
// model_provider, model and openai_base_url are never touched. Disconnect
// deletes that file and magpie's catalog. It is chosen by the Codex agent's
// "applies to" field. Picked while Codex is connected, magpie comes out of
// the wiring it is on before it goes into the other, so the two never meet
// in one config.

// codexScopeKey is where the choice is kept: "profile" or nothing.
const codexScopeKey = "codex.scope"

// codexProfileFile is the file `codex -p magpie` reads.
const codexProfileFile = magpieID + ".config.toml"

// codexActorHeader is the header magpie's table sends (codexProviderTable
// says why), which tells a table magpie wrote from one of the user's.
const codexActorHeader = "x-openai-actor-authorization"

// codexProviderTable is magpie's [model_providers.magpie], with token as
// the bearer key and name as the name it shows.
func codexProviderTable(v1, token, name string) []edit.KV {
	return []edit.KV{
		{Path: "name", Value: name},
		{Path: "base_url", Value: v1},
		{Path: "wire_api", Value: "responses"},
		{Path: "experimental_bearer_token", Value: token},
		// Codex offers its built-in image tool (image_gen.imagegen) and
		// the other OpenAI-provider tools only to a provider it reads as
		// the OpenAI actor: one that does not require OpenAI auth but
		// carries x-openai-actor-authorization. Without this header the
		// model is never given the tool, so a Codex on magpie can't draw
		// (the request that names model/draws never happens at all).
		// uses_openai_actor_authorization() is exactly this check.
		// An Inline table: a config that holds the headers as their own
		// [model_providers.magpie.http_headers] table, or as dotted keys,
		// gets the header set there, the user's others kept; written
		// inline beside that table it defined http_headers twice and
		// every model switch failed (wztlink1013 on Discord).
		{Path: "http_headers", Value: edit.Inline{{Path: codexActorHeader, Value: "magpie"}}},
	}
}

// codexProviderName is the name of magpie's provider table in path:
// "magpie", unless the user gave it another. The Codex app shows a
// provider's name as the account in its profile menu when no ChatGPT
// account is signed in, so what magpie writes there by itself is its own
// name, never one read from this computer (codexNameBack). A name the
// table has already is kept, whether the user wrote it there by hand or
// through the Account name field: it was written over with "magpie" on
// every switch (YUZZ on Discord). With none, it is the field's name
// (codexNameKey: the table wasn't there when it was set, or
// magpie.config.toml went with a Disconnect). Only the provider's id
// ("magpie") is what Codex, its threads and magpie key on; nothing
// compares the name.
func codexProviderName(at place, path, table string) string {
	if t, err := edit.GetTOMLTable(path, table); err == nil {
		if n := t["name"]; strings.TrimSpace(n) != "" && n != magpieID {
			return n
		}
	}
	if n := at.stashShared()[at.key(codexNameKey)]; n != "" {
		return n
	}
	return magpieID
}

// codexNameOnceKey, with a digest of the config's path after it, notes
// that codexNameBack has judged that config's name.
const codexNameOnceKey = "codex.name_once."

// codexNameBack puts a name magpie gave its table by itself back to
// "magpie", once for each config. From v0.1.6364 on magpie named the table
// for this computer's user, and the Codex app showed their real name at
// the bottom left where it had said "magpie" (taiyanghere and Lovislexus
// on X). A name is magpie's when it is the one that rule gave
// (osUserName) and the user set none in the Account name field, whose
// name is stashed (codexNameKey), nor had it in a table of their own that
// magpie's took the place of (codexTableWasKey). Only the name's value
// changes. After that one look the config is marked, and this computer's
// user's name isn't asked for again: a name written by hand later stays,
// their own full name too.
//
// writing says magpie is about to write its table there, which settles the
// name of a config that has no table of magpie's yet. known is false while
// the file, the stash or the user's name can't be read: nothing is changed
// and nothing marked, for a later look.
func codexNameBack(at place, path, table string, writing bool) (known bool, err error) {
	file := at.real(path)
	if at.spell != nil {
		file = filepath.Base(file) // its key names the distro already
	}
	key := at.key(codexNameOnceKey + keySum(file))
	if at.stashShared()[key] != "" {
		return true, nil
	}
	t, err := edit.GetTOMLTable(path, table)
	if err != nil {
		return false, nil
	}
	k, u := t["experimental_bearer_token"], strings.TrimRight(t["base_url"], "/")
	ours := t != nil && (givenKey(k, "codex") || keyHolds(k, at.gwKey()) || onGateway(u) || u == at.v1())
	if t != nil && !ours {
		// written while magpie had another port and key: by the header
		tree, err := edit.TOMLTree(path, table)
		if err != nil {
			return false, nil
		}
		ours = strings.Contains(tree, codexActorHeader)
	}
	if !ours && !writing {
		return true, nil // no name of magpie's to judge yet
	}
	kept, err := at.stashLoadChecked()
	if err != nil {
		return false, nil
	}
	// the table magpie's took the place of: the user's own, or magpie's
	// from another port, which holds the name magpie gave it too
	n, was := t["name"], kept[at.key(codexTableWasKey)]
	wasOurs := strings.Contains(was, codexActorHeader)
	if ours && strings.TrimSpace(n) != "" && n != magpieID && kept[at.key(codexNameKey)] == "" && (wasOurs || !strings.Contains(was, n)) {
		names, sure := osUserName()
		switch {
		case slices.Contains(names, n):
			if err := edit.SetTOMLKey(path, table, "name", magpieID); err != nil {
				return false, err
			}
			if wasOurs { // or Disconnect would put it back
				at.forget(at.key(codexTableWasKey))
			}
		case !sure:
			return false, nil
		}
	}
	at.stash(map[string]string{key: "1"})
	return true, nil
}

// codexNameKey is where the Account name field keeps the name it was given,
// for a table written after it: "" for "magpie".
const codexNameKey = "codex.name"

// codexTableWasKey is where a [model_providers.magpie] of the user's own
// (the Codex app's custom provider named magpie) is kept, as written,
// while magpie's is in its place: put back as Codex leaves magpie.
const codexTableWasKey = "codex.table_was"

// codexNameField is Codex's Account name, under Advanced in its settings
// (YUZZ on Discord, with Codex on several computers): the name the Codex
// app shows for magpie's provider, [model_providers.magpie]'s name in
// path. The table is the one place it lives once written, so the field
// reads it from there, a name the user wrote by hand included, and setting
// it writes that key alone, the rest of the table and the file left as
// they are. Empty is "magpie", the field's default, so the field reads
// empty while the table has that.
// With no table yet it is kept for the next connect (codexNameKey). It is
// the user's own (Own): Disconnect and a profile leave it, and a name
// written by hand afterwards stays theirs (codexProviderName). Codex reads
// it as it starts. `magpie codex account_name <name>` sets it too.
func codexNameField(at place, path, table string) Field {
	return Field{
		Key: "account_name", Label: "account name", Quiet: true, Own: true,
		Setting: &agentplug.Setting{
			Key: "account_name", Type: "text", Default: magpieID, Advanced: true,
			File: filepath.Base(path), Path: table + ".name",
			Label: "Account name",
			Labels: map[string]string{
				"zh":    "账号名称",
				"zh-TW": "帳號名稱",
				"ja":    "アカウント名",
				"de":    "Kontoname",
				"ko":    "계정 이름",
			},
		},
		Get: func() string {
			// a file that can't be read is unknown: the name kept for it
			t, err := edit.GetTOMLTable(path, table)
			if err != nil || t == nil {
				return at.stashShared()[at.key(codexNameKey)]
			}
			if n := strings.TrimSpace(t["name"]); n == "" || n == magpieID {
				return ""
			}
			return t["name"]
		},
		Set: func(v string) error {
			v = strings.TrimSpace(v)
			if strings.ContainsFunc(v, unicode.IsControl) {
				return fmt.Errorf("account name: one line of text, not %q", v)
			}
			t, err := edit.GetTOMLTable(path, table)
			if err != nil {
				return err
			}
			if t != nil {
				n := v
				if n == "" {
					n = magpieID
				}
				if err := edit.SetTOMLKey(path, table, "name", n); err != nil {
					return err
				}
			}
			at.stash(map[string]string{at.key(codexNameKey): v})
			return nil
		},
	}
}

// osUserName is what magpie named its table by itself, for codexNameBack
// alone to know such a name by: the name of the user this runs as, and
// whether that is sure. Nothing else asks for it. A var so tests can say,
// and count.
var osUserName = func() (names []string, sure bool) {
	u, err := user.Current()
	if err != nil {
		return nil, false
	}
	return userNamesOf(u.Name, u.Username, runtime.GOOS, os.Getenv("COMPUTERNAME"))
}

// userNamesOf are the names userNameOf may have given a user with this
// full name and login name, on the computer host. A Windows domain's
// account has two: os/user gives its login name for its full name while
// the domain can't be reached. So its login name is one of them always,
// and with that for the full name now, the other isn't known (sure). An
// Entra ID account (AzureAD) has no domain to ask, and only ever the one.
func userNamesOf(full, login, goos, host string) (names []string, sure bool) {
	names = []string{userNameOf(full, login, goos)}
	i := strings.LastIndexByte(login, '\\')
	if goos != "windows" || i < 0 || strings.EqualFold(login[:i], host) || strings.EqualFold(login[:i], "AzureAD") {
		return names, true
	}
	return append(names, login[i+1:]), full != login[i+1:]
}

// userNameOf is the name magpie gave its table for a user with this full
// name (GECOS on Linux: "Full Name,room,phone,…") and login name: the full
// name, else the login name (without a Windows domain), else "magpie".
func userNameOf(full, login, goos string) string {
	if goos != "windows" {
		full, _, _ = strings.Cut(full, ",")
	}
	if n := strings.TrimSpace(full); n != "" {
		return n
	}
	if goos == "windows" {
		if i := strings.LastIndexByte(login, '\\'); i >= 0 {
			login = login[i+1:]
		}
	}
	if n := strings.TrimSpace(login); n != "" {
		return n
	}
	return magpieID
}

// codexKeptToken is table's bearer token in path when it is one the gateway
// takes, else tok: see keptBearerToken's note in codexIn.
func codexKeptToken(path, table, tok string) string {
	if t, err := edit.GetTOMLTable(path, table); err == nil {
		if v := t["experimental_bearer_token"]; v != tok && keyHolds(v, tok) && !access.Default(v) {
			return v
		}
	}
	return tok
}

// codexProfileOnly: this Codex is wired by its profile alone.
func codexProfileOnly(at place) bool { return stashLoad()[at.key(codexScopeKey)] == "profile" }

// codexScopeField is the "applies to" choice of the Codex agent self
// gives. Set says which wiring the next connect takes, and refuses while
// Codex is connected (connected), where switching under a live wiring
// would leave the other one behind in config.toml. A pick (Rewire) on a
// Codex connected through either wiring moves it to the other: refused,
// the choice was offered only while Codex was connected, in the window,
// and couldn't be made at all there (wendy94ji1 on X).
func codexScopeField(at place, self func() *Agent, connected func() bool) Field {
	set := func(v string) error {
		if v != "" && v != "profile" {
			return fmt.Errorf("applies to is all of Codex or the profile alone, not %q", v)
		}
		if v == at.stashLoad()[at.key(codexScopeKey)] {
			return nil
		}
		if connected() {
			return fmt.Errorf("disconnect Codex from magpie first, then change what it applies to")
		}
		at.stash(map[string]string{at.key(codexScopeKey): v})
		return nil
	}
	return Field{
		Key: "scope", Label: "applies to", Quiet: true,
		Get: func() string { return stashLoad()[at.key(codexScopeKey)] },
		Set: set,
		Rewire: func(v string) error {
			if a := self(); (v == "" || v == "profile") && v != stashLoad()[at.key(codexScopeKey)] && a.Wired() {
				return codexRescope(at, a, v)
			}
			return set(v)
		},
		Options: func(map[string]string) []Option {
			return []Option{
				{Value: "", Label: "All of Codex"},
				{Value: "profile", Label: "codex -p magpie only", Note: "magpie writes magpie.config.toml and nothing else; plain codex keeps its own provider and models"},
			}
		},
	}
}

// codexRescope moves Codex, connected through a, onto the wiring scope
// names: magpie comes out of the one it is on as Disconnect takes it out,
// what the user had there put back (config.toml's own provider and model,
// or magpie.config.toml gone), then goes into the other on the model and
// effort Codex was on. One that can't be connected there is connected
// again as it was.
func codexRescope(at place, a *Agent, scope string) error {
	was, old := a.Values(), stashLoad()[at.key(codexScopeKey)]
	if err := a.Disconnect(); err != nil {
		return err
	}
	stash(map[string]string{at.key(codexScopeKey): scope})
	if err := codexConnectOn(codexIn(at), was); err != nil {
		stash(map[string]string{at.key(codexScopeKey): old})
		codexConnectOn(codexIn(at), was)
		return err
	}
	return nil
}

// codexConnectOn connects b on the model and effort was had, when the
// model is one of magpie's, else as Connect picks.
func codexConnectOn(b *Agent, was map[string]string) error {
	if f := b.Field("model"); f != nil && was["model"] != "" && magpieValue(b, *f, was["model"], was) {
		if err := b.Pick("model", was["model"]); err != nil {
			return err
		}
	} else if err := b.Connect(); err != nil {
		return err
	}
	if e := was["effort"]; e != "" && b.Values()["effort"] != e {
		return b.Apply("effort", e)
	}
	return nil
}

// codexProfileIn is Codex wired by its profile alone.
func codexProfileIn(at place) *Agent {
	dir := at.codexHome()
	ask := func() { magpieModels("codex") } // slow the first time, and kept
	return oneWrite(at, ask, func(at place, files []string) *Agent {
		return codexProfileOn(at, files[1], files[0])
	}, filepath.Join(dir, "magpie-models.json"), filepath.Join(dir, codexProfileFile))
}

// codexProfileOn is codexProfileIn on the profile at path, which names the
// list at catalogPath: the files, or their text in memory (oneWrite).
func codexProfileOn(at place, path, catalogPath string) *Agent {
	dir := at.codexHome()
	table := "model_providers." + magpieID
	get := func(k string) string { v, _ := edit.GetTOMLTop(path, k); return v }
	// the catalog as Codex reads it from this file: beside it, so by name
	catalogRef := filepath.Base(catalogPath)
	list := func() []byte {
		return codexcat.CatalogUsedAudio(magpieModels("codex"), get("model_reasoning_effort"), nil, codexAudioAt(at))
	}
	ownList := func() []byte {
		cur, _ := edit.Read(catalogPath)
		return codexcat.Keep(cur, list())
	}
	// the list goes with the profile, unless the user added to it
	dropList := func() {
		cur, err := edit.Read(catalogPath)
		if err != nil {
			return
		}
		b := list()
		if string(codexcat.Keep(cur, b)) == string(b) {
			if err := lastgood.KeepUnparsed(at.real(catalogPath), catalogParses); err != nil {
				return
			}
			edit.RemoveLast(catalogPath)
		}
	}
	wired := func() bool { return get("model_provider") == magpieID && isMagpie(get("model")) }
	// voice is codexIn's: the profile's voice calls join through magpie. A
	// value of the user's own in config.toml, which this file is read over,
	// stays the one Codex takes.
	voice := func() error {
		if _, own := edit.GetTOMLTop(filepath.Join(dir, "config.toml"), codexVoiceKey); own {
			return codexVoiceSync(at, path, false)
		}
		return codexVoiceSync(at, path, get("model_provider") == magpieID)
	}
	// put writes the profile as it should be, touching nothing else
	put := func(model string) error {
		if _, err := codexNameBack(at, path, table, true); err != nil {
			return err
		}
		if err := edit.SetTOMLTable(path, table, codexProviderTable(at.v1(), codexKeptToken(path, table, at.gwKey()), codexProviderName(at, path, table))...); err != nil {
			return err
		}
		if err := writeOwnList(at, catalogPath, ownList()); err != nil {
			return err
		}
		if err := edit.SetTOMLTop(path,
			edit.KV{Path: "model_provider", Value: magpieID},
			edit.KV{Path: "model_catalog_json", Value: catalogRef},
			edit.KV{Path: "model", Value: model},
		); err != nil {
			return err
		}
		return voice()
	}
	// drop removes magpie's profile and its list: these two files only
	drop := func() error {
		if err := edit.RemoveName(path); err != nil {
			return err
		}
		at.forget(at.key(codexVoiceMark))
		dropList()
		return nil
	}
	a := atomic(&Agent{
		ID: "codex", Name: "Codex", Icon: "codex-color", Bin: "codex", Dir: dir, Path: path, signIn: "auth.json",
		synced: codexSynced, syncedKeys: codexSyncedKeys,
		UA:     []string{"codex", "acp-extension-codex"},
		Unwire: drop,
		Routed: wired,
		Sync: func() error {
			// a name magpie gave its table by itself goes, wired or not
			if _, err := codexNameBack(at, path, table, false); err != nil {
				return err
			}
			if !wired() {
				// the profile names magpie and its list, but not a model
				// magpie serves now (the provider of the model it was set
				// to was deleted): the list is still magpie's, and Codex
				// would keep offering the models it had (JNDliuliuM on X)
				if get("model_provider") == magpieID && get("model_catalog_json") == catalogRef {
					if cur, err := edit.Read(catalogPath); err == nil {
						if b := ownList(); string(b) != string(cur) {
							return writeOwnList(at, catalogPath, b)
						}
					}
				}
				return nil
			}
			// a model the user has since unchecked in its provider's list
			if to := pickedInstead("codex", get("model")); to != "" {
				return put(to)
			}
			t, _ := edit.GetTOMLTable(path, table)
			if t["base_url"] != at.v1() || t["experimental_bearer_token"] != codexKeptToken(path, table, at.gwKey()) {
				return put(get("model"))
			}
			if err := voice(); err != nil {
				return err
			}
			if b := ownList(); string(b) != string(fileBytes(catalogPath)) {
				return writeOwnList(at, catalogPath, b)
			}
			return nil
		},
		Check: func() string {
			if !wired() {
				return ""
			}
			if t, _ := edit.GetTOMLTable(path, table); t["base_url"] != at.v1() {
				return noticeCodexAway.say("key", codexProfileFile, "gateway", at.v1())
			}
			return ""
		},
		LastUsed: func() time.Time { return lastJSONLTime(filepath.Join(dir, "history.jsonl"), "ts", "text", nil) },
		Reached:  func(since time.Time) (time.Time, string, bool) { return codexReached(dir, since) },
		Answered: func(since time.Time) (time.Time, string, string) { return codexAnswered(dir, since) },
		Notice: func() string {
			if wired() {
				return noticeCodexProfile.String()
			}
			return ""
		},
		Fields: []Field{
			{
				Key: "model", Label: "model",
				Get: func() string { return get("model") },
				Set: func(v string) error {
					switch {
					case v == "":
						return drop()
					case !isMagpie(v):
						return fmt.Errorf("pick a model through magpie: Codex's own models are what plain codex runs")
					}
					return put(v)
				},
				Options: func(map[string]string) []Option { return viaMagpie("codex", "") },
			},
			{
				Key: "effort", Label: "effort",
				Get: func() string { return get("model_reasoning_effort") },
				Set: func(v string) error {
					var err error
					if v == "" {
						err = edit.DelTOMLTop(path, "model_reasoning_effort")
					} else {
						err = edit.SetTOMLTop(path, edit.KV{Path: "model_reasoning_effort", Value: v})
					}
					if err != nil || !wired() {
						return err
					}
					return writeOwnList(at, catalogPath, ownList())
				},
				Options: func(cur map[string]string) []Option { return codexEfforts(magpieModels("codex"), cur["model"]) },
			},
		},
	}, path, catalogPath)
	a.Fields = append(a.Fields, codexScopeField(at, func() *Agent { return a }, wired), codexNameField(at, path, table))
	return a
}

var noticeCodexProfile = newNotice("Start Codex with codex -p magpie; plain codex keeps its own provider.")

func fileBytes(path string) []byte { b, _ := edit.Read(path); return b }
