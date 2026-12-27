package agent

// The admin of a ChatGPT workspace can name the providers Codex may use
// (allowed_model_providers). Codex fetches such rules from ChatGPT itself,
// never through magpie, for the plans below, and keeps a signed copy for an
// hour in its config folder. With any list in them it leaves the config's
// openai_base_url and [model_providers] out, magpie's included, and says
// nothing of it: the config is right, the row said connected, and Codex
// asked ChatGPT with none of magpie's models (seen with Codex 0.180.0
// against a fake ChatGPT).
//
// The rules are the admin's to set. magpie only reads the copy, to say on
// Codex's row what happens and who can change it: it never writes, renews
// or answers for them, and no log, sync or gateway answer holds any of it
// (Doctor says only that Codex isn't using magpie). It says so only where
// Codex itself would take the copy and no rules are set on the device, and
// nothing where any of that is unsure.

import (
	"bytes"
	"cmp"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/provider"
)

const (
	// codexRulesFrom is the first Codex that knows allowed_model_providers
	codexRulesFrom = "0.176.0"
	// codexRulesKey signs the copy: a constant of openai/codex
	// (cloud-config/src/cache.rs), which takes no copy signed otherwise
	codexRulesKey = "codex-cloud-config-bundle-cache-v1-6160ae70-bcfd-4ca8-a99b-40f73b3b072e"
)

// codexRulesPlans are the plans Codex fetches a workspace's rules for, as
// the sign-in's token names them (login/src/token_data.rs). "business" is
// ChatGPT Enterprise; ChatGPT Business is "team", which has none.
var codexRulesPlans = []string{"business", "ent26", "hc_consumption", "law", "finserv", "enterprise_cbp_automation",
	"enterprise_cbp_usage_based", "enterprise", "hc", "edu", "education", "edu_plus", "edu_pro", "sci", "sci_plus"}

// codexKeptOnChatGPT says whether the workspace that the Codex at at is
// signed in to keeps it on OpenAI's own provider, past magpie. own is the
// model_provider of Codex's config.
func codexKeptOnChatGPT(at place, dir, own string) bool {
	raw, err := os.ReadFile(filepath.Join(dir, "cloud-config-bundle-cache.json"))
	if err != nil {
		return false // no such rules, as nearly everywhere
	}
	if signedIn, known := codexChatGPTKnown(dir); !signedIn || !known {
		return false
	}
	user, workspace, plan := provider.CodexSignedInAs(dir)
	if !slices.Contains(codexRulesPlans, strings.ToLower(plan)) || !codexRulesDropMagpie(raw, user, workspace, own, time.Now()) {
		return false
	}
	if codexDeviceRules(runtime.GOOS, at) {
		return false
	}
	rs := codexReaders(at)
	return len(rs) > 0 && !slices.ContainsFunc(rs, func(r CodexReader) bool {
		return r.Version == "" || Newer(codexRulesFrom, r.Version)
	})
}

// codexLook looks whether a file is there; tests answer for this computer.
var codexLook = os.Lstat

// codexDeviceRules says whether the computer the Codex at at runs on may
// have rules or settings of its own for every Codex there. They go before
// or under a workspace's and can change what those do. magpie only looks
// whether there are any, in the places Codex 0.180.0 takes them from
// (openai/codex at rust-v0.180.0, codex-rs/config/src/loader: mod.rs,
// layer_io.rs and, for com.openai.codex's managed preferences, macos.rs).
func codexDeviceRules(goos string, at place) bool {
	files := []string{"/etc/codex/requirements.toml", "/etc/codex/managed_config.toml", "/etc/codex/config.toml"}
	switch {
	case at.sys != nil: // a WSL distro's own
		for i, f := range files {
			files[i] = at.sys(f)
		}
	case goos == "windows":
		files = codexWindowsFiles()
	case goos == "darwin":
		user := osUser()
		if user == "" {
			return true
		}
		files = append(files, "/Library/Managed Preferences/com.openai.codex.plist", "/Library/Managed Preferences/"+user+"/com.openai.codex.plist")
	}
	return slices.ContainsFunc(files, func(f string) bool {
		_, err := codexLook(f)
		return !errors.Is(err, fs.ErrNotExist)
	})
}

// codexRulesDropMagpie reads raw, Codex's copy of a workspace's rules, as
// Codex does (signed, of the version it knows, of this user and workspace,
// not expired) and says whether they allow OpenAI's provider and not
// magpie's, with Codex on OpenAI's.
func codexRulesDropMagpie(raw []byte, user, workspace, own string, now time.Time) bool {
	var file struct {
		Signed    json.RawMessage `json:"signed_payload"`
		Signature string          `json:"signature"`
	}
	type fragments struct {
		Managed []struct {
			Contents string `json:"contents"`
		} `json:"enterprise_managed"`
	}
	var copied struct {
		Version   int       `json:"version"`
		Expires   time.Time `json:"expires_at"`
		User      string    `json:"chatgpt_user_id"`
		Workspace string    `json:"account_id"`
		Bundle    struct {
			Config fragments `json:"config_toml"`
			Rules  fragments `json:"requirements_toml"`
		} `json:"bundle"`
	}
	var signed bytes.Buffer // it is signed without the file's own spacing
	if json.Unmarshal(raw, &file) != nil || json.Compact(&signed, file.Signed) != nil || json.Unmarshal(file.Signed, &copied) != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(codexRulesKey))
	mac.Write(signed.Bytes())
	if sig, err := base64.StdEncoding.DecodeString(file.Signature); err != nil || !hmac.Equal(sig, mac.Sum(nil)) {
		return false
	}
	if copied.Version != 1 || copied.User == "" || copied.User != user || copied.Workspace == "" || copied.Workspace != workspace || !copied.Expires.After(now) {
		return false
	}
	// of several fragments, the first that sets a key has it
	merged := func(fs fragments) (map[string]any, bool) {
		out := map[string]any{}
		for _, f := range fs.Managed {
			var m map[string]any
			if edit.UnmarshalTOML([]byte(f.Contents), &m) != nil {
				return nil, false
			}
			for k, v := range m {
				if _, set := out[k]; !set {
					out[k] = v
				}
			}
		}
		return out, true
	}
	rules, ok := merged(copied.Bundle.Rules)
	config, ok2 := merged(copied.Bundle.Config)
	if !ok || !ok2 {
		return false
	}
	// a gateway of the workspace's own: Codex doesn't go to ChatGPT then
	for _, k := range []string{"gateway", "config_server", "chatgpt_base_url"} {
		if _, set := rules[k]; set {
			return false
		}
	}
	allowed, _ := rules["allowed_model_providers"].([]any)
	if !slices.Contains(allowed, any("openai")) || slices.Contains(allowed, any(magpieID)) {
		return false
	}
	pin, _ := rules["model_provider"].(string)
	set, _ := config["model_provider"].(string)
	first, _ := allowed[0].(string)
	return cmp.Or(own, set, pin, first) == "openai" && cmp.Or(pin, "openai") == "openai"
}
