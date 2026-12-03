package library

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/proc"
)

// billion-context updates itself, but only while its proxy runs, and each
// version reaches a machine over 15 minutes to 48 hours of bili's staggered
// rollout, held back further by its remote policy; with a release every
// day or two a bili that runs now and then stays several versions behind
// (01huadalang on Discord, 11-30). So the tab says when npm has a newer
// one and offers to update, as RTK's card does: on the user's click, never
// on its own, so a `bili pin` of the user's or bili's own hold is never
// overridden behind their back.
//
// The update is bili's own, `bili update <version>`, run with the bili the
// tab found: it installs into the folder that bili runs from, so the npm
// prefix the user installed it under is kept, and it refuses a copy a host
// manages (pnpm's global, Pi's, OpenCode's, dsh's) or a source checkout,
// with what to run instead.

// biliLatest is npm's latest billion-context as last read: good for six
// hours, a failure for fifteen minutes.
var biliLatest struct {
	sync.Mutex
	v    string
	next time.Time
}

// biliNPMLatest reads npm's latest billion-context from the registry in
// use, through plugin downloads' proxy (#8233). A var for tests.
var biliNPMLatest = func() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	return plugin.NPMLatest(ctx, biliPackage)
}

// BiliLatest is npm's latest billion-context, from the registry unless it
// was read lately; "" when it can't be read and never could: unknown,
// which is neither up to date nor behind.
func BiliLatest() string {
	biliLatest.Lock()
	defer biliLatest.Unlock()
	if time.Now().Before(biliLatest.next) {
		return biliLatest.v
	}
	ver, err := biliNPMLatest()
	if err != nil || !biliVersionRe.MatchString(ver) {
		biliLatest.next = time.Now().Add(15 * time.Minute)
		return biliLatest.v // an older answer is better than none
	}
	biliLatest.v, biliLatest.next = strings.TrimPrefix(ver, "v"), time.Now().Add(6*time.Hour)
	return biliLatest.v
}

// CheckLatest fills in Latest for an installed bili that follows npm's
// latest. One the user set to another dist-tag (update.tag) follows that
// one, which npm's latest says nothing of.
func (v *BiliView) CheckLatest() {
	if v.Path == "" || v.Version == "" {
		return
	}
	if tag := biliSetting("ACP_UPDATE_TAG", "updateTag"); tag != "" && tag != "latest" {
		return
	}
	v.Latest = BiliLatest()
}

// biliSetting is a setting of bili's: its variable, else the key in
// billion-context.json; "" when neither says one, or the file can't be
// read.
func biliSetting(env, key string) string {
	if s := strings.TrimSpace(appdir.Getenv(env)); s != "" {
		return s
	}
	text, ok, err := biliText(BiliConfigFile())
	if err != nil || !ok {
		return ""
	}
	r, ok := biliParse(text)
	if !ok {
		return ""
	}
	return strings.TrimSpace(r.Get(key).String())
}

// biliUpdateEnv is what bili update runs with over magpie's environment:
// plugin downloads' proxy, which bili's updater takes from HTTPS_PROXY
// when its own config names none, and the registry magpie read the latest
// from, when that isn't npm's own and the user gave bili none of its own
// (BILI_UPDATE_REGISTRY, update.registry): a mirror magpie uses in China
// is the one bili then fetches the version from too.
func biliUpdateEnv() []string {
	env := npmOver(os.Environ())
	if r := plugin.Registry(); r.From != plugin.FromDefault && biliSetting("BILI_UPDATE_REGISTRY", "update.registry") == "" {
		env = append(env, "BILI_UPDATE_REGISTRY="+strings.TrimSuffix(r.URL, "/"))
	}
	return env
}

// UpdateBili updates the bili the tab found to npm's latest, with bili's
// own update; magpie's own bili start, if it runs one, starts again on the
// new version.
func UpdateBili() (*BiliView, error) {
	biliMu.Lock()
	defer biliMu.Unlock()
	bin := biliPath()
	if bin == "" {
		return nil, fmt.Errorf("billion-context isn't installed — install it first (%s)", BiliURL)
	}
	version := BiliLatest()
	if version == "" {
		return nil, errors.New("magpie can't tell which billion-context is the latest — check the network and try again")
	}
	out, err := biliRunEnv(bin, nil, 5*time.Minute, biliUpdateEnv(), "update", version)
	if err != nil {
		return nil, err
	}
	proc.Forget()
	v := readBili(detected())
	v.CheckLatest()
	if v.Version != version {
		why := lastLines(out, 3)
		if why == "" {
			why = "it said nothing"
		}
		return nil, fmt.Errorf("bili update %s ran, but bili is %s: %s", version, v.Version, why)
	}
	biliRestartServe(bin)
	return v, nil
}

// biliRestartServe starts magpie's own bili start again, on the bili
// just updated: a running one keeps the old version's code until it
// starts again (bili restarts itself only with autoRestartOnUpdate).
// A bili start that isn't magpie's is left to its owner. A var for tests.
var biliRestartServe = func(bin string) {
	biliServer.Lock()
	ours := biliServer.cancel != nil
	biliServer.Unlock()
	if !ours {
		return
	}
	biliStop()
	// the old one lets go of the port before the new one is asked to
	// answer there, or the old one's answer would be taken for the new
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end) && biliServing(); {
		time.Sleep(100 * time.Millisecond)
	}
	if err := biliServe(bin); err != nil {
		log.Println("library: billion-context:", err)
	}
}
