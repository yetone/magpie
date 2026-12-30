package access

import (
	"errors"
	"os"
	"strings"

	"github.com/yetone/magpie/internal/provider"
)

// cleanIcon is a key's icon as kept: one of magpie's own by its name, or a
// picture provider.StoreIcon keeps ("file:…") that is there; "" is none.
func cleanIcon(v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" || v == "generic" {
		return "", nil
	}
	// provider.StoreIcon's own words, which every language has
	bad := errors.New("not a picture magpie can show: use PNG, JPEG, GIF, WebP, ICO or SVG")
	if name, ok := strings.CutPrefix(v, "file:"); ok {
		p := provider.IconFile(name)
		if p == "" {
			return "", bad
		}
		if _, err := os.Stat(p); err != nil {
			return "", bad
		}
		return v, nil
	}
	if len(v) > 80 || strings.ContainsFunc(v, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.')
	}) {
		return "", bad
	}
	return v, nil
}

// The pictures the keys show are in use, though no provider points at them.
// Read without mu: the file is replaced whole, and a provider may be saved
// while a key is.
func init() {
	provider.KeyIcons = func() ([]string, error) {
		keys, err := load()
		if err != nil {
			return nil, err
		}
		var out []string
		for _, k := range keys {
			if k.Icon != "" {
				out = append(out, k.Icon)
			}
		}
		return out, nil
	}
}
