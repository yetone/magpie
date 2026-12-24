package agent

// oi (egoist/oi, oi.egoist.dev) keeps its settings in config.json in
// $XDG_CONFIG_HOME/oi, else ~/.config/oi, on every system (util.configHome;
// on Windows home is USERPROFILE); a project's .oi/config.json and
// projects.json go over it key by key. Its model is the top-level "model",
// "<provider>/<model>" split at the first "/", and a provider of the user's
// own is an entry of "providers": {api, base_url, api_key, headers,
// models: {<id>: {name, context, max_output, reasoning, images, cost}}}
// (docs/providers.md, catalog.applyConfig). api_key may only name an
// environment variable or a keychain item, never hold a key; a provider
// with none whose base_url is on loopback is sent "Bearer local"
// (llm.credential), which the gateway takes on this machine. Its requests
// say User-Agent oi/<version> (transport.zig), which names it in usage.
//
// magpie writes providers.magpie, chat completions at the gateway's /v1
// with the catalog as its models, and points model at
// magpie/<provider>/<model>. oi reads a config model's window and reply
// limit from this file alone (128000 and 16384 without them), so both are
// written. The model the user had, and an entry of their own named magpie,
// are stashed and put back on Disconnect; a file magpie made goes again
// once nothing else is in it.

import (
	"encoding/json"
	"path/filepath"
	"strings"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
)

const (
	oiID    = "oi"
	oiEntry = "providers." + magpieID
)

func oi(cfg string) *Agent {
	dir := filepath.Join(cfg, "oi")
	return oneWrite(place{}, func() {}, func(at place, files []string) *Agent {
		return oiOn(at, dir, files[0])
	}, filepath.Join(dir, "config.json"))
}

// oiOn is oi on its config.json at path: the file, or its text in memory
// while a change to it is made (oneWrite).
func oiOn(at place, dir, path string) *Agent {
	v1 := func() string { return keyedV1(gateway.URL()) }
	file := at.real(path)
	keyModel := "oi:" + file + ":model"
	keyEntry := "oi:" + file + ":entry"
	// keyNew marks a file magpie made, which goes again once magpie's
	// provider and model are taken out of it and nothing is left
	keyNew := "oi:" + file + ":new"
	model := func() string { v, _ := edit.GetJSON(path, "model"); return v }
	entry := func() (string, bool) { return edit.GetJSONRaw(path, oiEntry) }
	// ours: oi runs a model through magpie's entry
	ours := func() bool {
		ref, ok := strings.CutPrefix(model(), magpieID+"/")
		_, has := entry()
		return ok && has && isMagpie(ref)
	}
	// an api the user set on magpie's entry is theirs (protocolKept)
	value := theirsKept(path, oiEntry, protocolKept(path, oiEntry, "api", oiServed, func() any { return oiProviderJSON(v1()) }), "models")
	setModel := func(v string) error {
		if v == "" {
			if !isFile(file) {
				return nil
			}
			return edit.DelJSON(path, "model")
		}
		return edit.SetJSON(path, edit.KV{Path: "model", Value: v})
	}
	// dropEntry takes magpie's entry out, an emptied providers with it,
	// and puts back one the user had named magpie before
	dropEntry := func() error {
		if _, ok := entry(); ok {
			if err := edit.DelJSON(path, oiEntry); err != nil {
				return err
			}
		}
		if was := at.unstash(keyEntry); was != "" {
			return edit.SetJSON(path, edit.KV{Path: oiEntry, Value: json.RawMessage(was)})
		}
		if raw, ok := edit.GetJSONRaw(path, "providers"); ok && len(gjson.Parse(raw).Map()) == 0 {
			return edit.DelJSON(path, "providers")
		}
		return nil
	}
	return &Agent{
		ID: oiID, Name: "oi", Icon: "oi", Spelled: prefixed,
		Bin: "oi", Dir: dir, Path: path,
		ListOnly: true,
		Notice: func() string {
			if Running(`(^|/)oi( |$)`) {
				return noticeOi.String()
			}
			return ""
		},
		Sync: func() error { return syncJSON(path, oiEntry, value) },
		Check: func() string {
			if !ours() {
				return ""
			}
			return wiringOff("oi", path, func(k string) (string, bool) {
				return edit.GetJSON(path, oiEntry+"."+k)
			}, "base_url", v1())
		},
		Fields: []Field{{
			Key: "model", Label: "model",
			Get: model,
			Set: func(v string) error {
				if ref, ok := strings.CutPrefix(v, magpieID+"/"); ok && isMagpie(ref) {
					// what the user had, unless magpie stashed it already
					if !ours() {
						at.forget(keyModel, keyEntry, keyNew)
						at.stash(map[string]string{keyModel: model()})
						if raw, ok := entry(); ok {
							at.stash(map[string]string{keyEntry: raw})
						}
						if !isFile(file) {
							at.stash(map[string]string{keyNew: "1"})
						}
					}
					if err := edit.SetJSON(path, edit.KV{Path: oiEntry, Value: value()}); err != nil {
						return err
					}
					return setModel(v)
				}
				made := false
				if ours() {
					made = at.unstash(keyNew) != ""
					// back to what the user had
					if v == "" {
						v = at.unstash(keyModel)
					} else {
						at.forget(keyModel)
					}
					if err := dropEntry(); err != nil {
						return err
					}
				}
				if err := setModel(v); err != nil {
					return err
				}
				if made {
					if raw, err := edit.Read(path); err == nil && len(gjson.ParseBytes(raw).Map()) == 0 {
						return edit.Remove(path)
					}
				}
				return nil
			},
			Options: func(cur map[string]string) []Option {
				var own []Option
				if c := cur["model"]; c != "" && !usesMagpie(c) {
					_, id, _ := strings.Cut(c, "/")
					own = append(own, Option{Value: c, Icon: modelIcon("", id)})
				}
				return withVia(group("oi", own), oiID, magpieID+"/")
			},
		}},
	}
}

// oiProviderJSON is magpie's entry in oi's providers, for the gateway's
// /v1 at v1. It has no api_key: oi refuses one written out, and sends
// "Bearer local" to a loopback base_url, which the gateway takes.
func oiProviderJSON(v1 string) any {
	ms := map[string]any{}
	for _, m := range sharedModels(oiID) {
		e := map[string]any{"name": m.Name}
		// oi sends reasoning_effort only for a model marked reasoning, and
		// takes every level for one with none listed (catalog.Model.effort);
		// the gateway fits them to the model
		if m.Reasoning || len(m.Efforts) > 0 {
			e["reasoning"] = true
		}
		if m.Images {
			e["images"] = true
		}
		if m.Context > 0 {
			e["context"] = m.Context
		}
		if m.Output > 0 {
			e["max_output"] = maxTokens(m)
		}
		ms[m.ID] = e
	}
	// an api the user set in place of openai-completions stays (protocolKept)
	return map[string]any{"name": "magpie", "api": "openai-completions", "base_url": v1, "models": ms}
}

// what oi says after a change (notice.go)
var (
	noticeOi = newNotice("oi reads its config at start-up — restart open oi sessions to use this.")
)
