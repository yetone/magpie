package clientapp

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"

	"github.com/yetone/magpie/internal/desktopiso"
	"github.com/yetone/magpie/internal/lazyre"
)

// bundleOf is the Mac app exe is in: the outermost ".app" folder on its
// path, so a helper app inside another ("Cherry Studio.app/Contents/
// Frameworks/Cherry Studio Helper.app/…") is the app's. "" when exe is in
// none.
func bundleOf(exe string) string {
	parts := strings.Split(filepath.ToSlash(exe), "/")
	for i, p := range parts {
		if i > 0 && strings.HasSuffix(strings.ToLower(p), ".app") {
			return filepath.FromSlash(strings.Join(parts[:i+1], "/"))
		}
	}
	return ""
}

var plistPair = lazyre.New(`(?s)<key>([^<]*)</key>\s*<string>([^<]*)</string>`)

// bundleApp is the Mac app at bundle: the name its Info.plist shows
// (CFBundleDisplayName, else CFBundleName), else its folder's, which is
// what Finder shows; and its icon (CFBundleIconFile's .icns, at 128
// pixels). A binary Info.plist is read for its folder's name only.
func bundleApp(bundle string) (App, bool) {
	if bundle == "" {
		return App{}, false
	}
	info := filepath.Join(bundle, "Contents", "Info.plist")
	b, err := os.ReadFile(info)
	if err != nil {
		return App{}, false
	}
	keys := map[string]string{}
	if !bytes.HasPrefix(b, []byte("bplist")) {
		for _, m := range plistPair.FindAllSubmatch(b, -1) {
			if k := string(m[1]); keys[k] == "" {
				keys[k] = strings.TrimSpace(xmlText(string(m[2])))
			}
		}
	}
	a := App{Name: keys["CFBundleDisplayName"]}
	if a.Name == "" || strings.Contains(a.Name, "$(") {
		a.Name = keys["CFBundleName"]
	}
	if a.Name == "" || strings.Contains(a.Name, "$(") {
		a.Name = strings.TrimSuffix(filepath.Base(bundle), filepath.Ext(bundle))
	}
	icon := keys["CFBundleIconFile"]
	if icon == "" {
		icon = strings.TrimSuffix(filepath.Base(bundle), filepath.Ext(bundle))
	}
	if filepath.Ext(icon) == "" {
		icon += ".icns"
	}
	if st, err := os.Stat(filepath.Join(bundle, "Contents", "Resources", filepath.Base(icon))); err == nil && st.Size() < 64<<20 {
		if icns, err := os.ReadFile(filepath.Join(bundle, "Contents", "Resources", filepath.Base(icon))); err == nil {
			if p, err := desktopiso.IcnsPNG(icns, 128); err == nil {
				a.Icon = p
			}
		}
	}
	return a, true
}

// xmlText is s with XML's five escapes read back.
func xmlText(s string) string {
	return strings.NewReplacer("&amp;", "&", "&lt;", "<", "&gt;", ">", "&quot;", `"`, "&apos;", "'").Replace(s)
}
