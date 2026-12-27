package gateway

import (
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/artifact"
)

// Sync can give a page of this computer another address, when another
// computer's version of it keeps the one both had (internal/artifact/carry.go,
// docs/subsystems/artifacts.md). Here is what the gateway keeps by a page's
// address, and what an agent that worked on the page is told.
func init() {
	artifact.OnMovePage(artifactInUse, artifactMoved)
}

// artifactInUse is whether an agent is at work for the page, or someone is
// on a call with it: it moves once that is over.
func artifactInUse(id string) bool {
	sends.Lock()
	busy := sends.busy[id] || len(sends.queue[id]) > 0
	sends.Unlock()
	if busy {
		return true
	}
	sessionRunsMu.Lock()
	for k := range sessionRuns {
		busy = busy || strings.HasPrefix(k, id+"\x00")
	}
	sessionRunsMu.Unlock()
	visitorRuns.Lock()
	for _, v := range visitorRuns.by {
		busy = busy || v.id == id
	}
	visitorRuns.Unlock()
	callSessMu.Lock()
	for _, c := range callSess {
		busy = busy || c.artID == id && time.Since(c.lastAt) < callMaxDuration
	}
	callSessMu.Unlock()
	return busy
}

// artifactMoved has nothing the gateway keeps for the page stay at the
// address it had. It runs again when magpie was stopped half way.
func artifactMoved(old, id string) {
	callSessMu.Lock()
	for k, c := range callSess {
		if c.artID == old {
			delete(callSess, k)
		}
	}
	callSessMu.Unlock()

	artifactTelemetryMu.Lock()
	if evs, ok := artifactTelemetryBuf[old]; ok {
		delete(artifactTelemetryBuf, old)
		artifactTelemetryBuf[id] = evs
	}
	artifactTelemetryMu.Unlock()

	desktopStatesMu.Lock()
	st := desktopStates[old]
	delete(desktopStates, old)
	desktopStatesMu.Unlock()
	desktopAsksMu.Lock()
	var asks []string
	for k, a := range desktopAsks {
		if a.artID == old {
			asks = append(asks, k)
		}
	}
	desktopAsksMu.Unlock()
	// what a tab has open at the old address ends by itself: its token is
	// refused there from now on (artifact.PageToken). What ends here waits
	// for processes and windows, and the store is held while a page moves.
	go func() {
		defer contained("the end of what a moved page had open")
		globalReplPool.closeArtifact(old, "")
		for _, k := range asks {
			endDesktopAsk(k)
		}
		if st != nil {
			st.end()
		}
	}()
	moveDesktopShortcut(old, id)
}

// moveDesktopShortcut has the page's shortcut on this computer open it where
// it is now.
func moveDesktopShortcut(old, id string) {
	rec, ok := readDesktopInstallRecord(id)
	if !ok || !strings.Contains(rec.URL, old) {
		return
	}
	now, err := installDesktopOSShortcut(rec.OS, id, rec.Title, strings.Replace(rec.URL, old, id, 1))
	if err != nil {
		log.Printf("the shortcut of artifact %s: %v", id, err)
		return
	}
	if now.EntryPath != rec.EntryPath {
		removeDesktopEntry(rec.OS, id, rec.EntryPath)
	}
}

// artifactLeft is whether the page a shell's stream is for has another
// address now; the shell is told, and goes there.
func artifactLeft(p *pageStream, id, token string) bool {
	if artifact.ShellTokenOK(id, token) {
		return false
	}
	if to := artifact.MovedTo(id); to != "" {
		p.send(map[string]any{"moved": to})
	}
	return true
}

// ownPages has a tool's call name the agent's own page, when the address the
// agent knows it by is another computer's page now, and gives what to tell
// the agent. It does so for the first call alone: from then on the address
// is that other page.
func (c *artifactCaller) ownPages(args json.RawMessage) (json.RawMessage, string) {
	var m map[string]json.RawMessage
	if json.Unmarshal(args, &m) != nil {
		return args, ""
	}
	var said []string
	own := func(raw json.RawMessage) (json.RawMessage, bool) {
		var ref string
		if json.Unmarshal(raw, &ref) != nil {
			return raw, false
		}
		old, _, ok := ArtifactRef(ref)
		if !ok {
			return raw, false
		}
		to, ok := artifact.MovedFor(old, c.agent)
		if !ok {
			return raw, false
		}
		whose := "another computer's page"
		if to.By != "" {
			whose = fmt.Sprintf("the page of the computer %q", to.By)
		}
		said = append(said, fmt.Sprintf("The page you know as %s has a new address: %s (id: %s). It was published on another computer too before the two synced, and both were kept: %s is %s now. "+
			"This call was for your page. From now on use %s for it; %s means the other page.", old, c.link(to.To, 0), to.To, old, whose, to.To, old))
		b, err := json.Marshal(strings.Replace(ref, old, to.To, 1))
		if err != nil {
			return raw, false
		}
		return b, true
	}
	changed := false
	for _, k := range []string{"id", "url", "from_id"} {
		if raw, ok := own(m[k]); ok {
			m[k], changed = raw, true
		}
	}
	var files map[string]json.RawMessage
	if json.Unmarshal(m["files"], &files) == nil {
		for name, f := range files {
			var src map[string]json.RawMessage
			if json.Unmarshal(f, &src) != nil {
				continue
			}
			raw, ok := own(src["artifact"])
			if !ok {
				continue
			}
			src["artifact"] = raw
			if b, err := json.Marshal(src); err == nil {
				files[name], changed = b, true
			}
		}
		if b, err := json.Marshal(files); changed && err == nil {
			m["files"] = b
		}
	}
	if !changed {
		return args, ""
	}
	b, err := json.Marshal(m)
	if err != nil {
		return args, strings.Join(said, "\n")
	}
	return b, strings.Join(said, "\n")
}

// unreadMoved is why the agent can't act on the page the call names yet:
// what it knows of that address is its own page, which moved, and the
// version it gives may be one of either.
func (c *artifactCaller) unreadMoved(tool string, a artifactArgs) error {
	switch tool {
	case artifactReadTool, artifactOpenTool, artifactListTool, artifactGuideTool:
		return nil
	case artifactPublishTool:
		if a.Force || a.OverwriteUnread {
			return nil
		}
	}
	id, _, ok := ArtifactRef(a.ID)
	if !ok || !artifact.MovedUnread(id, c.agent) {
		return nil
	}
	return fmt.Errorf("the page at %s is another computer's now, and you haven't read it: read it with %s first, and go on from what comes back", id, artifactReadTool)
}
