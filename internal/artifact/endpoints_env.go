package artifact

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/lazyre"
)

// Per-artifact endpoint environment secrets (<artifact>/env.json, mode 0600):
// injected into endpoint handlers and scripts as ctx.env, never served in page
// HTML or exposed to client-side scripts.

const (
	endpointEnvFile   = "env.json"
	maxEndpointEnvKey = 64
	maxEndpointEnvVal = 16 << 10
	maxEndpointEnvCnt = 64
)

var endpointEnvKeyRe = lazyre.New(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)

func endpointEnvPath(id string) string { return filepath.Join(folder(id), endpointEnvFile) }

func readEndpointEnvUnlocked(id string) (map[string]string, error) {
	b, err := os.ReadFile(endpointEnvPath(id))
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, fmt.Errorf("%s: %w", endpointEnvPath(id), err)
	}
	return out, nil
}

func writeEndpointEnvUnlocked(id string, m map[string]string) error {
	p := endpointEnvPath(id)
	if len(m) == 0 {
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if err := edit.WriteAtomic(p, b); err != nil {
		return err
	}
	return os.Chmod(p, 0o600)
}

// GetEndpointEnv returns a copy of artifact id's configured secret env map.
func GetEndpointEnv(id string) (map[string]string, error) {
	if !ValidID(id) {
		return nil, ErrInvalid
	}
	defer lock()()
	return readEndpointEnvUnlocked(id)
}

// EndpointEnvKeys returns the sorted secret key names configured for artifact id
// without returning their values.
func EndpointEnvKeys(id string) ([]string, error) {
	m, err := GetEndpointEnv(id)
	if err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys, nil
}

// SetEndpointEnv merges kv into artifact id's secret env store. An empty value
// deletes that key.
func SetEndpointEnv(id string, kv map[string]string) ([]string, error) {
	if !ValidID(id) {
		return nil, ErrInvalid
	}
	if _, err := Get(id); err != nil {
		return nil, err
	}
	defer lock()()
	cur, err := readEndpointEnvUnlocked(id)
	if err != nil {
		return nil, err
	}
	for k, v := range kv {
		k = strings.TrimSpace(k)
		if !endpointEnvKeyRe.MatchString(k) {
			return nil, fmt.Errorf("invalid_argument: env key %q must match ^[A-Za-z_][A-Za-z0-9_]{0,%d}$", k, maxEndpointEnvKey-1)
		}
		if len(v) > maxEndpointEnvVal {
			return nil, fmt.Errorf("invalid_argument: env value for %s exceeds %d bytes", k, maxEndpointEnvVal)
		}
		if v == "" {
			delete(cur, k)
		} else {
			cur[k] = v
		}
	}
	if len(cur) > maxEndpointEnvCnt {
		return nil, fmt.Errorf("invalid_argument: at most %d env keys per artifact", maxEndpointEnvCnt)
	}
	if err := writeEndpointEnvUnlocked(id, cur); err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(cur))
	for k := range cur {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys, nil
}

// DeleteEndpointEnv removes key from artifact id's secret env store.
func DeleteEndpointEnv(id, key string) (bool, error) {
	if !ValidID(id) {
		return false, ErrInvalid
	}
	if _, err := Get(id); err != nil {
		return false, err
	}
	key = strings.TrimSpace(key)
	if !endpointEnvKeyRe.MatchString(key) {
		return false, fmt.Errorf("invalid_argument: invalid env key %q", key)
	}
	defer lock()()
	cur, err := readEndpointEnvUnlocked(id)
	if err != nil {
		return false, err
	}
	if _, ok := cur[key]; !ok {
		return false, nil
	}
	delete(cur, key)
	if err := writeEndpointEnvUnlocked(id, cur); err != nil {
		return false, err
	}
	return true, nil
}
