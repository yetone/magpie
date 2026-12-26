package provider

// Keys of several Volcengine accounts in one provider (HeavenZhi on X:
// 火山方舟 keys of two accounts, one AccessKey ID and Secret). Ark tells a
// Coding or Agent Plan's windows only to the account's control plane,
// signed with that account's access key, so the provider's one pair read
// one account's plan and every key showed it. A key can carry the access
// key of its own account: its plan is read with that pair, on a card of
// its own. A key without one keeps the provider's (AccessKeyID,
// SecretAccessKey), as every key did before.

import (
	"fmt"
	"maps"
	"strings"
)

// KeyAccessKey is the access key of the account one key belongs to,
// where it isn't the provider's: a Volcengine AccessKey ID and Secret.
type KeyAccessKey struct {
	ID     string `json:"id"`
	Secret string `json:"secret"`
}

// KeyAccessKeyInfo is a key's own access key as its row tells it: the
// ID, and whether a Secret is saved (the Secret never goes to the page).
type KeyAccessKeyInfo struct {
	ID     string `json:"id"`
	Secret bool   `json:"secret"`
}

// TakesKeyAccessKey says a key of p can carry its own account's access
// key: a provider on Volcengine Ark (TakesVolcAccessKey), at its own
// endpoints or at a key's plan's (KeyAccount.Plan), whose plans' windows
// are told to the account's access key.
func TakesKeyAccessKey(p Provider) bool {
	if p.Account != nil {
		return false
	}
	if TakesVolcAccessKey(p) {
		return true
	}
	if p.KeyPlan != "" && TakesVolcAccessKey(p.atKeyPlan(p.KeyPlan)) {
		return true
	}
	for _, k := range p.Keys {
		if k.Plan != "" && TakesVolcAccessKey(p.atKeyPlan(k.Plan)) {
			return true
		}
	}
	return false
}

// keyAccessKeyOf is the key's own access key, by its KeyID.
func (p *Provider) keyAccessKeyOf(key string) (KeyAccessKey, bool) {
	if key == "" || len(p.KeyAccessKeys) == 0 {
		return KeyAccessKey{}, false
	}
	a, ok := p.KeyAccessKeys[keyID(key)]
	return a, ok && a.ID != "" && a.Secret != ""
}

// keyAccessKeyInfo is the key's own access key for its row; nil with
// none.
func (p *Provider) keyAccessKeyInfo(key string) *KeyAccessKeyInfo {
	a, ok := p.keyAccessKeyOf(key)
	if !ok {
		return nil
	}
	return &KeyAccessKeyInfo{ID: a.ID, Secret: true}
}

// withKeyAccessKey is p with its key in use's own access key in place of
// the provider's, when the key has one; p as it is otherwise.
func withKeyAccessKey(p Provider) Provider {
	if a, ok := p.keyAccessKeyOf(p.Key); ok {
		p.AccessKeyID, p.SecretAccessKey, p.SessionToken = a.ID, a.Secret, ""
	}
	return p
}

// SetKeyAccessKey gives the key ref (its id or name) of the provider id
// the AccessKey ID and Secret of its own account, which its plan's
// windows are read with. A blank secret keeps the saved one, when the ID
// is the saved one's; clear drops both, and the key's plan is read with
// the provider's access key again.
func SetKeyAccessKey(id, ref, akID, secret string, clear bool) error {
	p, err := Find(id)
	if err != nil {
		return err
	}
	if !clear && !TakesKeyAccessKey(*p) {
		return fmt.Errorf("%s isn't on Volcengine Ark: a key's own access key reads an Ark plan's usage", p.Name)
	}
	r, ok := p.accountRef(ref)
	if !ok {
		return fmt.Errorf("%s has no key %q", p.Name, ref)
	}
	k := strings.ToLower(r)
	m := maps.Clone(p.KeyAccessKeys)
	if m == nil {
		m = map[string]KeyAccessKey{}
	}
	if clear {
		if _, had := m[k]; !had {
			return nil
		}
		delete(m, k)
	} else {
		a := m[k]
		akID = strings.TrimSpace(akID)
		if akID == "" {
			akID = a.ID
		}
		if akID != a.ID {
			a.Secret = "" // another access key: the saved Secret isn't its
		}
		a.ID = akID
		if s := strings.TrimSpace(secret); s != "" {
			a.Secret = s
		}
		if a.ID == "" {
			return fmt.Errorf("give the AccessKey ID of the account this key belongs to")
		}
		if a.Secret == "" {
			return fmt.Errorf("give the Secret Access Key of the account this key belongs to")
		}
		m[k] = a
	}
	p.KeyAccessKeys = m
	if err := Save(*p); err != nil {
		return err
	}
	ForgetPlanQuotas()
	forgetKeyAllowances()
	return nil
}

// normalKeyAccessKeys is m as it is kept: key ids in lower case, only the
// keys p has, each with both an ID and a Secret; nil for none.
func normalKeyAccessKeys(m map[string]KeyAccessKey, p Provider) map[string]KeyAccessKey {
	if len(m) == 0 {
		return nil
	}
	have := map[string]bool{}
	if p.Key != "" {
		have[keyID(p.Key)] = true
	}
	for _, k := range p.Keys {
		if k.Key != "" {
			have[keyID(k.Key)] = true
		}
	}
	var out map[string]KeyAccessKey
	for k, a := range m {
		k = strings.ToLower(strings.TrimSpace(k))
		a.ID, a.Secret = strings.TrimSpace(a.ID), strings.TrimSpace(a.Secret)
		if !have[k] || a.ID == "" || a.Secret == "" {
			continue
		}
		if out == nil {
			out = map[string]KeyAccessKey{}
		}
		out[k] = a
	}
	return out
}
