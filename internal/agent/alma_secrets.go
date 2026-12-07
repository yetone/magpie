package agent

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// Alma's Secrets (Settings › Secrets) are the one place it keeps variables
// for what its agent runs: every local shell its tools start, and its ACP
// agents, get each secret whose env is on as an environment variable
// (secretsService.getEnvSecrets into shellManager's buildShellSpawn and
// acpSessionManager.useSecrets, Alma's electron/). Its API, on the port
// almaAPI is:
//
//	GET    /api/secrets         {"secrets":[{"name","note","env","createdAt","updatedAt","encrypted"},…]}:
//	                            names, never values
//	POST   /api/secrets         {"name","value","note","env"} → {"secret":{…}}: sets one, its
//	                            updatedAt made now
//	DELETE /api/secrets/:name   {"removed":true}, a 404 for none
//
// A name is ^[A-Z][A-Z0-9_]{0,63}$, never starting with ALMA_
// (SECRET_NAME_RE), and a value is never empty. Alma also takes each value
// of six characters or more out of what a command prints before its model
// sees it.

// AlmaSecret is one of Alma's secrets as it lists them: no value.
type AlmaSecret struct {
	Name      string `json:"name"`
	Env       bool   `json:"env"`
	UpdatedAt string `json:"updatedAt"`
}

// AlmaSecrets lists Alma's secrets. An answer without the list is an
// error, never "none".
func AlmaSecrets() ([]AlmaSecret, error) {
	var r struct {
		Secrets *[]AlmaSecret `json:"secrets"`
	}
	if err := almaDo("GET", "/api/secrets", nil, &r); err != nil {
		return nil, err
	}
	if r.Secrets == nil {
		return nil, errors.New("Alma answered without its secrets: update Alma and try again")
	}
	return *r.Secrets, nil
}

// AlmaSetSecret sets a secret in Alma, given to what its agent runs, and
// is what Alma then lists of it.
func AlmaSetSecret(name, value, note string) (AlmaSecret, error) {
	var r struct {
		Secret *AlmaSecret `json:"secret"`
	}
	if err := almaDo("POST", "/api/secrets", map[string]any{"name": name, "value": value, "note": note, "env": true}, &r); err != nil {
		return AlmaSecret{}, err
	}
	if r.Secret == nil || r.Secret.Name != name || r.Secret.UpdatedAt == "" {
		return AlmaSecret{}, fmt.Errorf("Alma didn't say it set %s", name)
	}
	return *r.Secret, nil
}

// AlmaDeleteSecret takes a secret out of Alma; one already gone is no
// error.
func AlmaDeleteSecret(name string) error {
	err := almaDo("DELETE", "/api/secrets/"+url.PathEscape(name), nil, nil)
	if err != nil && strings.Contains(err.Error(), ": 404 ") {
		return nil
	}
	return err
}

// AlmaSecretName is why Alma can't keep a secret called name, or "".
func AlmaSecretName(name string) string {
	ok := name != "" && len(name) <= 64 && name[0] >= 'A' && name[0] <= 'Z'
	for _, c := range name {
		ok = ok && (c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_')
	}
	switch {
	case !ok:
		return fmt.Sprintf("Alma takes only names in capitals, digits and _, starting with a letter, up to 64 characters: %s isn't one", name)
	case strings.HasPrefix(name, "ALMA_"):
		return fmt.Sprintf("Alma keeps names starting with ALMA_ for itself: %s can't be one of its secrets", name)
	}
	return ""
}
