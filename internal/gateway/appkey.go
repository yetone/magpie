package gateway

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/settings"
)

// Infinitary refuses a whole reply that has its connection's key anywhere
// in it: the text, the thinking, a tool call's arguments (assertSafeOutput,
// src/core/pi/customApiTransport.ts at v0.8.21-alpha.247). The key magpie
// gave it was its token with the agent's name after it, magpie-infinitary,
// a word that turns up in ordinary work: in a folder named
// runbooks/magpie-infinitary-models every reply naming a path there was
// thrown away as CustomApiError("incompatible"), though the gateway had
// answered it whole (#11235, jinpwng on X).
//
// So an agent whose key the user pastes into its own form (agent.ChosenIn)
// is handed one of its own that can't come up by chance: local-, 48 random
// hex digits and the agent's name. It is made once, kept in magpie's
// folder readable by this user only, and ends with the user's own
// Disconnect (DropAppKey, agent.Leave). A new one has to be pasted again,
// so it is never made over a file that can't be read.
//
// It reaches no further than the local key (localkey.go): lanGuard takes it
// from this computer only, and puts the token it stands for in its place,
// so the rest of the gateway counts it as the agent's, corsGuard lets no
// other web page in with it, and no log has it. It names one agent, so it
// is no key at another one's address. The word handed out before goes on
// being taken like any token on loopback; AppKeyOld says the agent still
// sends it, for its row to offer the new one.

// appKeyAgents are the agents AppKey makes a key for: every one with a
// ChosenIn (TestAppKeyForEveryPastedKey in internal/agent).
var appKeyAgents = []string{"infinitary"}

// HasAppKey says the agent's key is one of its own (AppKey).
func HasAppKey(agent string) bool { return slices.Contains(appKeyAgents, agent) }

var appKeyMu sync.Mutex

func appKeyPath(agent string) string { return filepath.Join(settings.Dir(), "app-key-"+agent) }

// appKeyOldPath is a file there while the agent's last request had a word it
// was given before AppKey, holding that word (noteAppKey).
func appKeyOldPath(agent string) string { return appKeyPath(agent) + "-old" }

// appKeyMade is the agent's own key, "" when none was made yet, and an
// error when there is a file that can't be read as one. The file is looked
// at each time, so one another magpie made or ended counts at once.
func appKeyMade(agent string) (string, error) {
	path := appKeyPath(agent)
	k, err := filememo.Read("app-key", path, func(b []byte) (string, error) {
		k := strings.TrimSpace(string(b))
		if k == "" {
			return "", nil // made, and the write cut short: never handed out
		}
		if seg, ok := strings.CutSuffix(k, "-"+agent); !ok || !LocalKeySegment(seg) {
			return "", fmt.Errorf("%s isn't a key magpie wrote", path)
		}
		return k, nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	return k, err
}

// AppKey is the key the agent is handed for the user to paste into it, made
// the first time it is asked for. An error says why there is none: a file
// that can't be read is left as it is, as the key in it may be the one
// pasted.
func AppKey(agent string) (string, error) {
	appKeyMu.Lock()
	defer appKeyMu.Unlock()
	if k, err := appKeyMade(agent); k != "" || err != nil {
		return k, err
	}
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	if err := writeKeyFile(appKeyPath(agent), localKeyPrefix+hex.EncodeToString(buf)+"-"+agent); err != nil {
		return "", err
	}
	// as the file has it: another magpie may have made one meanwhile
	return appKeyMade(agent)
}

// writeKeyFile writes key, one of magpie's own, to path in its folder,
// readable by this user only.
func writeKeyFile(path, key string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	// made 0600 first, so the write keeps that mode
	if f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600); err == nil {
		f.Close()
	} else if !errors.Is(err, fs.ErrExist) {
		return err
	}
	return edit.WriteAtomic(path, []byte(key+"\n"))
}

// DropAppKey ends the agent's own key: while a key is asked on this
// computer (KeyHere) a request with it is refused from now on, and the next
// AppKey is a new one. A key file that can't be read goes too, as does a
// folder in its place: the row of the agent says a Disconnect ends either
// (agent.ChosenIn). A folder with something in it isn't magpie's to empty,
// so it is only set aside under another name.
func DropAppKey(agent string) error {
	appKeyMu.Lock()
	defer appKeyMu.Unlock()
	defer filememo.Forget()
	for _, p := range []string{appKeyPath(agent), appKeyOldPath(agent)} {
		err := os.Remove(p)
		if err == nil || errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if st, e := os.Lstat(p); e != nil || !st.IsDir() {
			return err
		}
		buf := make([]byte, 4)
		if _, err := rand.Read(buf); err != nil {
			return err
		}
		if err := os.Rename(p, p+"-aside-"+hex.EncodeToString(buf)); err != nil {
			return err
		}
	}
	return nil
}

// appKeyOldWords are the keys the agent was given before AppKey, and can
// still send.
func appKeyOldWords(agent string) []string { return []string{Token, TokenFor(agent)} }

// AppKeyOld is the word given before AppKey that the agent's last request
// had, so its replies are still refused by it whenever they have that word
// in them; "" when it had another key. Only those words are ever said, both
// of them public, whatever is in the file.
func AppKeyOld(agent string) string {
	b, err := os.ReadFile(appKeyOldPath(agent))
	if w := strings.TrimSpace(string(b)); err == nil && slices.Contains(appKeyOldWords(agent), w) {
		return w
	}
	return ""
}

// appKeyAgentOf is the agent with a key of its own (AppKey) r is from, by
// its path or by the key it sends, "" for none.
func appKeyAgentOf(r *http.Request) string {
	if id := pathAgent(r); id != "" {
		if HasAppKey(id) {
			return id
		}
		return "" // another agent's address
	}
	for _, v := range callerKeys(r) {
		for _, id := range appKeyAgents {
			if strings.HasSuffix(v, "-"+id) {
				return id
			}
		}
	}
	return ""
}

// appKeyed is r, from this computer, with the agent's own key it carries
// put back as the token that names the agent (TokenFor), and whether it
// carried it.
func appKeyed(r *http.Request) (*http.Request, bool) {
	id := appKeyAgentOf(r)
	if id == "" {
		return r, false
	}
	noteAppKey(r, id)
	var k string
	is := func(v string) bool {
		if v = strings.TrimSpace(v); !strings.HasPrefix(v, localKeyPrefix) {
			return false
		}
		if k == "" {
			k, _ = appKeyMade(id)
		}
		return k != "" && subtle.ConstantTimeCompare([]byte(v), []byte(k)) == 1
	}
	if !slices.ContainsFunc(callerKeys(r), is) {
		return r, false
	}
	r2 := r.Clone(r.Context())
	swapKeys(r2, func(v string) string {
		if is(v) {
			return TokenFor(id)
		}
		return ""
	})
	return r2, true
}

// noteAppKey keeps which word given before AppKey the agent id still sends,
// if any: told by its last request, and written only when that changes. A
// web page's request says nothing of the agent's.
func noteAppKey(r *http.Request, id string) {
	ks := callerKeys(r)
	if len(ks) == 0 || r.Header.Get("Origin") != "" {
		return
	}
	old := ""
	if i := slices.IndexFunc(ks, func(v string) bool { return slices.Contains(appKeyOldWords(id), v) }); i >= 0 {
		old = ks[i]
	}
	if old == AppKeyOld(id) {
		return
	}
	if old == "" {
		os.Remove(appKeyOldPath(id))
		return
	}
	writeKeyFile(appKeyOldPath(id), old)
}
