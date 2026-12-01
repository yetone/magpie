package sessions

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/provider"
)

// WorkBuddy's calls, read from the same lines its session summary is
// (workbuddy.go): a reply's usage is in providerData.usage of its assistant
// message (or its last function call), named by that reply's
// providerData.messageId. One line per reply carries it.
//
// As with dsh and ZCode, the Sessions page read these all along and the
// usage ledger did not, so WorkBuddy's tokens never reached the Usage page.
//
// A call WorkBuddy made to magpie's own gateway is not read here: the
// gateway logs it itself, with the provider and account that really
// answered, and this file has neither to pair it with (workbuddyGateway).

// workbuddyCallFiles are WorkBuddy's sessions as call sources. The subagent
// files under a session's subagents/ are its own calls to keep, as dsh's are
// (dshCallFiles): a call carries its id whatever file it was written in.
// Nothing in this path reads a file's main — that is the Sessions page's own
// mark for a session's file rather than a subagent's — so it is left as
// workbuddyFiles set it.
func workbuddyCallFiles() []file {
	return workbuddyFiles()
}

// codebuddyCallFiles are CodeBuddy Code's sessions as call sources (#1779).
// CodeBuddy Code is WorkBuddy's CLI sibling: the same projects/<cwd>/<id>.jsonl
// files, the same providerData.usage on a reply's function_call and assistant
// message lines, and the same models.json, so its calls are read as
// WorkBuddy's are, from its own folder.
func codebuddyCallFiles() []file {
	return codebuddyFiles()
}

// CodeBuddyDir is CodeBuddy Code's folder: $CODEBUDDY_CONFIG_DIR, else
// ~/.codebuddy, as internal/agent's codebuddy.go finds it.
func CodeBuddyDir() string {
	if d := strings.TrimSpace(appdir.Getenv("CODEBUDDY_CONFIG_DIR")); d != "" {
		return expandHome(d)
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".codebuddy")
}

// buddyDir is the folder an agent read here keeps its models.json in.
func buddyDir(agent string) string {
	switch agent {
	case "codebuddy":
		return CodeBuddyDir()
	case "workbuddy-ai":
		return WorkBuddyAIDir()
	}
	return WorkBuddyDir()
}

// workbuddyGateway is whether a model id is one WorkBuddy asks magpie's
// gateway for. A routing group's id says so on its own: "group/<id>" is a
// name only a magpie answers to (provider.GroupPrefix), so a call asked for
// under it went to a gateway whichever machine that was, and this file has
// nothing to pair it with. The rest are read from models.json, whose entries
// for magpie (internal/agent's workbuddy.go writes them: vendor "magpie",
// url this gateway's) are the ones WorkBuddy shows in its picker as
// "custom-local:<id>". An entry the user put there for another vendor keeps
// its own usage, so the vendor is read too and not only the prefix.
//
// models.json is the user's own configuration, not a record of the call: take
// magpie's models out of it and the calls made while they were in stop being
// read as the gateway's here, and are counted as the agent's own beside the
// gateway's rows for the same calls. It is the one shape this cannot tell
// from the file alone — WorkBuddy names no provider of its own, as dsh, ZCode
// and OpenCode do — so it is said here and pinned by a test.
func workbuddyGateway(id string) bool { return buddyGateway(WorkBuddyDir(), id) }

// buddyGateway is workbuddyGateway for the models.json in dir: WorkBuddy's,
// or CodeBuddy Code's, which names magpie's models the same way.
func buddyGateway(dir, id string) bool {
	_, ids := buddyGatewayIDs(dir)
	return buddyGatewayIn(ids, id)
}

// buddyGatewayIn is whether id is a group, or one of ids, the models a
// models.json names as magpie's.
func buddyGatewayIn(ids map[string]bool, id string) bool {
	const local = "custom-local:"
	if !strings.HasPrefix(id, local) {
		return false
	}
	id = id[len(local):]
	return provider.IsGroupRef(id) || ids[id]
}

// wbEntry is what is read of a models.json entry: its id and whose it is.
type wbEntry struct {
	ID     string `json:"id"`
	Vendor string `json:"vendor"`
}

// buddyModels is one reading of a models.json: the ids it names as
// magpie's, and the digest of the bytes they were read from.
type buddyModels struct {
	sum string
	ids map[string]bool
}

// buddyModelsHook, when a test sets it, is told of each look at a
// models.json.
var buddyModelsHook func(dir string)

// buddyGatewayIDs are the ids of the models the models.json in dir names
// as magpie's, an empty set when it names none (or cannot be read), and the
// digest of the bytes they were read from ("" for none).
//
// It is read through filememo, which reads a file written just now again
// and compares its bytes: one rewritten at the same size within a tick of
// the file system's clock keeps its size and mtime (Linux stamps a write
// from the kernel's coarse clock, HFS+ in whole seconds), and a stamp of
// those alone read the new configuration as the old (#8273).
func buddyGatewayIDs(dir string) (sum string, ids map[string]bool) {
	if buddyModelsHook != nil {
		buddyModelsHook(dir)
	}
	m, err := filememo.Read("sessions buddy models", filepath.Join(dir, "models.json"), func(b []byte) (buddyModels, error) {
		return buddyModels{bytesSum(b), parseBuddyModels(b)}, nil
	})
	if err != nil {
		return "", map[string]bool{}
	}
	return m.sum, m.ids
}

// parseBuddyModels are the ids a models.json's bytes name as magpie's.
func parseBuddyModels(b []byte) map[string]bool {
	ids := map[string]bool{}
	// a bare list of entries, or an object with a "models" list, as
	// workbuddyRead in internal/agent reads both; that package cannot be
	// imported from here (it imports this one)
	var list []wbEntry
	var doc struct{ Models []wbEntry }
	if json.Unmarshal(b, &list) == nil {
		for _, e := range list {
			if e.Vendor == "magpie" && e.ID != "" {
				ids[e.ID] = true
			}
		}
	} else if json.Unmarshal(b, &doc) == nil {
		for _, e := range doc.Models {
			if e.Vendor == "magpie" && e.ID != "" {
				ids[e.ID] = true
			}
		}
	}
	return ids
}

// bytesSum is a digest of b, to tell one reading of a file from another
// by its bytes.
func bytesSum(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// buddyCallCarry is the last usage line's reply id, and the configuration
// used to leave gateway calls out, rebuilding the calls on the next
// append when that configuration changes, as the whole-file reader did.
// ModelsStamp is the digest of models.json's bytes (buddyGatewayIDs), not
// its size and time, which a rewrite within one mtime tick at the same size
// keeps (#8273). A shard kept with the stamp of size and time it held before
// is read again once.
//
// gateway is the ids one read of the file leaves out, taken once a read
// (begin, or the first line read on from a kept shard) rather than a line,
// and never older than ModelsStamp: a models.json changed in between leaves
// ModelsStamp behind, so the next append reads the file again from the start.
// It is not kept on disk, and a clone starts without it (cloneState).
type buddyCallCarry struct {
	Last, ModelsStamp string
	gateway           map[string]bool
}

func buddyCallsBegin(st *callFile, f file) {
	st.Session = strings.TrimPrefix(f.key, f.agent+":")
	sum, ids := buddyGatewayIDs(buddyDir(f.agent))
	st.Buddy = &buddyCallCarry{ModelsStamp: sum, gateway: ids}
}

func buddyCallsKept(st *callFile) bool {
	if st.Buddy == nil {
		return false
	}
	sum, _ := buddyGatewayIDs(buddyDir(st.Agent))
	return st.Buddy.ModelsStamp == sum
}

// buddyGatewayCall is buddyGateway for a usage line of the read st is in.
func buddyGatewayCall(st *callFile, id string) bool {
	if st.Buddy.gateway == nil {
		_, st.Buddy.gateway = buddyGatewayIDs(buddyDir(st.Agent))
	}
	return buddyGatewayIn(st.Buddy.gateway, id)
}

// buddyCallLine reads WorkBuddy's or CodeBuddy Code's usage lines, which repeat
// the same messageId as a reply goes on, so the last line for a reply is the
// one that counts. A reply WorkBuddy brought over from its older history
// names no messageId at all, and each of those is a call of its own, as the
// summary reader counts them (workbuddyLine replaces the call before it only
// when the id is the same non-empty one).
func buddyCallLine(st *callFile, b []byte) {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || len(b) > maxLine || !bytes.Contains(b, wbUsage) {
		return
	}
	var l wbLine
	if json.Unmarshal(b, &l) != nil || l.ProviderData.Usage == nil {
		return
	}
	// A zero-token usage line still ends the previous reply's run, as the
	// summary reader counts it, even though it adds no call of its own
	id := st.str(l.ProviderData.MessageID)
	if c, ok := workbuddyCall(st, l, b); ok {
		if n := len(st.Calls); c.Msg != "" && c.Msg == st.Buddy.Last && n > 0 && st.Calls[n-1].Msg == c.Msg {
			st.Calls[n-1] = c
			if st.dirty != nil {
				st.dirty[n-1] = true
			}
		} else {
			st.Calls = append(st.Calls, c)
		}
	}
	st.Buddy.Last = id
}

// workbuddyCall is a line's providerData.usage as a call: the reply's model,
// its tokens (input with the cache read and written taken out of it, as its
// summary counts them) and the time it was written.
func workbuddyCall(st *callFile, l wbLine, b []byte) (Call, bool) {
	// a call made to magpie's gateway is the gateway's record to keep, not
	// this one's: see workbuddyGateway
	if buddyGatewayCall(st, l.ProviderData.RequestModel) {
		return Call{}, false
	}
	u := l.ProviderData.Usage
	if u == nil {
		return Call{}, false
	}
	t := numTS(b)
	if t.IsZero() {
		return Call{}, false
	}
	in, out := cmp.Or(u.Input, u.OldInput), cmp.Or(u.Output, u.OldOutput)
	read := u.InputDetails.sum("cached_tokens") + u.OldDetails.sum("cached_tokens")
	write := cmp.Or(u.CacheWrite, u.OldCacheWrite)
	c := Call{
		Agent:   st.Agent,
		Time:    t,
		Session: st.Session,
		Model:   st.str(cmp.Or(l.ProviderData.Model, l.ProviderData.RequestModel)),
		Msg:     st.str(l.ProviderData.MessageID),
		Tokens:  Tokens{Input: max(0, in-read-write), Output: out, CacheRead: read, CacheWrite: write},
	}
	if c.Session == "" {
		c.Session = st.str(l.SessionID)
	}
	if c.Tokens.zero() {
		return Call{}, false
	}
	return c, true
}
