package artifact

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/uncpath"
)

// Desktop 3-tier permission model for `claude.use("desktop")`:
//   - "default": safe out-of-the-box window/os/screen/notification/menu/tray/install
//                and fs sandboxed strictly inside ~/.magpie/artifacts/<id>/appdata/
//   - "app":     adds project folder fs access (FilesDir), shell file reveal/open/trash
//                inside allowed directories, file dialogs, and
//                globalShortcut registration
//   - "full":    Full Computer Access — unrestricted fs, shell, childProcess, and pty

type DesktopTier string

const (
	DesktopTierDefault DesktopTier = "default"
	DesktopTierApp     DesktopTier = "app"
	DesktopTierFull    DesktopTier = "full"

	desktopPermsFile = "desktop_perms.json"
	desktopAppDir    = "appdata"
)

// DesktopPermsRecord is persisted at <artifact>/desktop_perms.json.
type DesktopPermsRecord struct {
	Tier      DesktopTier `json:"tier"`
	UpdatedAt time.Time   `json:"updatedAt"`
	// Viewer says the viewer chose it. In v0.1.7135 a page could set its own
	// tier, so a record without this is no one's word, and is asked again.
	Viewer bool `json:"viewer"`
}

// ParseDesktopTier parses a tier string ("default", "app", "full").
func ParseDesktopTier(s string) (DesktopTier, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "default":
		return DesktopTierDefault, true
	case "app":
		return DesktopTierApp, true
	case "full":
		return DesktopTierFull, true
	}
	return "", false
}

func desktopTierRank(t DesktopTier) int {
	switch t {
	case DesktopTierFull:
		return 3
	case DesktopTierApp:
		return 2
	default:
		return 1
	}
}

// DesktopTierAllows returns true when held tier satisfies need tier.
func DesktopTierAllows(held, need DesktopTier) bool {
	return desktopTierRank(held) >= desktopTierRank(need)
}

// RequiredDesktopTier returns the minimum tier required for a desktop RPC call.
func RequiredDesktopTier(module, method string) DesktopTier {
	switch module {
	case "childProcess", "pty":
		return DesktopTierFull
	case "shell", "globalShortcut", "dialog":
		return DesktopTierApp
	case "clipboard":
		// the shell adds what a tier doesn't say (desktopClipboard in
		// shell.js): below Full a click, and for reading paste's own grant
		if method == "writeText" {
			return DesktopTierDefault
		}
		return DesktopTierApp
	case "window":
		// a window the clicks go through, or one on every desktop, lies over
		// other apps
		switch method {
		case "setIgnoreMouseEvents", "setVisibleOnAllWorkspaces":
			return DesktopTierApp
		}
		return DesktopTierDefault
	case "fs":
		// Path check further gates default (appdata only) vs app (appdata + filesDir) vs full (anywhere).
		return DesktopTierDefault
	default:
		return DesktopTierDefault
	}
}

func desktopPermsPath(id string) string { return filepath.Join(folder(id), desktopPermsFile) }

// DesktopAppDataDir returns (and ensures) the artifact's sandboxed appdata dir.
func DesktopAppDataDir(id string) (string, error) {
	if !ValidID(id) {
		return "", ErrNotFound
	}
	dir := filepath.Join(folder(id), desktopAppDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return dir, nil
}

// GetDesktopTier reads the viewer's saved permission tier for artifact id.
func GetDesktopTier(id string) (DesktopTier, error) {
	if !ValidID(id) {
		return DesktopTierDefault, ErrNotFound
	}
	b, err := os.ReadFile(desktopPermsPath(id))
	if errors.Is(err, fs.ErrNotExist) {
		return DesktopTierDefault, nil
	}
	if err != nil {
		return DesktopTierDefault, err
	}
	var rec DesktopPermsRecord
	if err := json.Unmarshal(b, &rec); err != nil {
		return DesktopTierDefault, nil
	}
	if t, ok := ParseDesktopTier(string(rec.Tier)); ok && rec.Viewer {
		return t, nil
	}
	return DesktopTierDefault, nil
}

// SetDesktopTier persists the permission tier for artifact id.
func SetDesktopTier(id string, tier DesktopTier) error {
	if _, ok := ParseDesktopTier(string(tier)); !ok {
		return fmt.Errorf("invalid desktop tier %q", tier)
	}
	defer lock()()
	if _, err := readMeta(id); err != nil {
		return err
	}
	b, err := json.MarshalIndent(DesktopPermsRecord{
		Tier:      tier,
		UpdatedAt: time.Now().UTC().Truncate(time.Second),
		Viewer:    true,
	}, "", "  ")
	if err != nil {
		return err
	}
	return edit.WriteAtomic(desktopPermsPath(id), b)
}

func resolveDeepestSymlink(p string) string {
	cur := filepath.Clean(p)
	var tail []string
	for {
		if resolved, err := filepath.EvalSymlinks(cur); err == nil {
			for i := len(tail) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, tail[i])
			}
			return resolved
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return p
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
	}
}

func withinDir(root, target string) bool {
	if root == "" {
		return false
	}
	absRoot, err1 := filepath.Abs(root)
	absTarget, err2 := filepath.Abs(target)
	if err1 != nil || err2 != nil {
		return false
	}
	absRoot = resolveDeepestSymlink(absRoot)
	absTarget = resolveDeepestSymlink(absTarget)
	rel, err := filepath.Rel(absRoot, absTarget)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// RelInDir is path's place in the folder dir, both absolute, as an os.Root
// of dir opens it: links on the way to dir may be followed in one and not in
// the other (macOS's /var is /private/var), and path's own last part never
// is. False for a path outside dir, or a name the system reads another way
// (Windows' "a:b" and "NUL").
func RelInDir(dir, path string) (string, bool) {
	if dir == "" || !filepath.IsAbs(dir) || !filepath.IsAbs(path) {
		return "", false
	}
	if rel, err := filepath.Rel(dir, path); err == nil && filepath.IsLocal(rel) {
		return rel, true
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", false
	}
	path = filepath.Clean(path)
	if at, err := filepath.EvalSymlinks(path); err == nil && at == real {
		return ".", true
	}
	at := filepath.Join(resolveDeepestSymlink(filepath.Dir(path)), filepath.Base(path))
	rel, err := filepath.Rel(real, at)
	if err != nil || !filepath.IsLocal(rel) {
		return "", false
	}
	return rel, true
}

var errDesktopOutside = errors.New("EPERM: accessing paths outside the app folder requires Full Computer Access permission")

// ResolveDesktopPath enforces the 3-tier filesystem boundary for a desktop RPC.
// Relative paths resolve inside the artifact's sandboxed appdata directory;
// absolute paths require "app" (if inside filesDir) or "full" (anywhere else).
func ResolveDesktopPath(id, filesDir string, tier DesktopTier, rawPath string) (string, DesktopTier, error) {
	rawPath = strings.TrimSpace(rawPath)
	if rawPath == "" || strings.ContainsRune(rawPath, 0) {
		return "", DesktopTierDefault, errors.New("EINVAL: path cannot be empty")
	}
	appDir, err := DesktopAppDataDir(id)
	if err != nil {
		return "", DesktopTierDefault, err
	}
	var abs string
	if filepath.IsAbs(rawPath) {
		abs = filepath.Clean(rawPath)
	} else if strings.HasPrefix(rawPath, "~/") {
		home, herr := os.UserHomeDir()
		if herr != nil {
			return "", DesktopTierFull, herr
		}
		abs = filepath.Clean(filepath.Join(home, rawPath[2:]))
	} else {
		abs = filepath.Clean(filepath.Join(appDir, rawPath))
	}

	// a page's path on another computer is refused by its name, below Full:
	// to follow its links is to open it, which on Windows signs the user in
	// there before anyone has allowed the page anything
	if !DesktopTierAllows(tier, DesktopTierFull) && (uncpath.Elsewhere(rawPath, appDir, filesDir) || uncpath.Elsewhere(abs, appDir, filesDir)) {
		return "", DesktopTierFull, errDesktopOutside
	}
	if withinDir(appDir, abs) {
		return abs, DesktopTierDefault, nil
	}
	if filesDir != "" && withinDir(filesDir, abs) {
		if !DesktopTierAllows(tier, DesktopTierApp) {
			return "", DesktopTierApp, errors.New("EPERM: accessing project files requires App Access permission")
		}
		return abs, DesktopTierApp, nil
	}
	if !DesktopTierAllows(tier, DesktopTierFull) {
		return "", DesktopTierFull, errDesktopOutside
	}
	return abs, DesktopTierFull, nil
}
