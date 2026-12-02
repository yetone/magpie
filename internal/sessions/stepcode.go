package sessions

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/yetone/magpie/internal/appdir"
)

// Step Code (StepFun's agent, `step`, a fork of Pi) writes Pi's session
// files, v3 JSONL through Pi's SessionManager, in its own folder:
// <agent folder>/sessions/--<cwd>--/<time>_<session id>.jsonl, the agent
// folder $STEP_CODING_AGENT_DIR, else ~/<$STEPCODE_CONFIG_DIR or
// .stepcode>/agent; or, told $STEP_CODING_AGENT_SESSION_DIR, flat in that
// folder (Step 0.1.8, packages/coding-agent/src/step/environment.ts's
// resolveStepAgentDir and step/session.ts's resolveStepSessionDir). They
// are read as Pi's, as agent "stepcode": each assistant message carries
// its provider, model and usage, and one on magpie's own entry (provider
// "magpie", which magpie writes into Step's models.json) is the gateway's
// already (piGateway). Asked on X by @kiva_sir.
//
// A subagent or workflow agent Step starts writes a session of its own in
// the same folder, an id it was given (subagent-<uuid>,
// workflow-<run>-<agent>) and a header naming its lead (origin
// "subagent", parentSessionId; core/child-session.ts). Its calls count in
// the lead's session, as Pi's subagents' do; the lead's tool result holds
// their usage only in its details, which is not read as a call.

// StepCodeDir is Step Code's agent folder.
func StepCodeDir() string {
	if d := strings.TrimSpace(appdir.Getenv("STEP_CODING_AGENT_DIR")); d != "" {
		if abs, err := filepath.Abs(expandHome(d)); err == nil {
			return abs
		}
		return expandHome(d)
	}
	name := strings.TrimSpace(appdir.Getenv("STEPCODE_CONFIG_DIR"))
	if name == "" {
		name = ".stepcode"
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, name, "agent")
}

// stepcodeSessionDir is the folder Step Code was told to keep its sessions
// in instead, "" for none. Step reads a relative one against the cwd it
// runs in, which isn't known here.
func stepcodeSessionDir() string {
	d := expandHome(strings.TrimSpace(appdir.Getenv("STEP_CODING_AGENT_SESSION_DIR")))
	if !filepath.IsAbs(d) {
		return ""
	}
	return filepath.Clean(d)
}

func stepcodeFiles() []file { return stepcodeFilesIn(StepCodeDir(), stepcodeSessionDir()) }

// stepcodeFilesIn are the sessions in a Step Code agent folder, and in the
// folder it was told to keep them in ("" for none), each child agent's in
// its lead's.
func stepcodeFilesIn(dir, sessionDir string) []file {
	if !Reads("stepcode") {
		return nil
	}
	paths, _ := filepath.Glob(filepath.Join(dir, "sessions", "*", "*.jsonl"))
	if sessionDir != "" {
		more, _ := filepath.Glob(filepath.Join(sessionDir, "*.jsonl"))
		paths = append(paths, more...)
	}
	out := piNamed("stepcode", paths)
	for i, f := range out {
		if !stepcodeChildID(piFileID(f.path)) {
			continue
		}
		if lead := stepcodeLeadOf(f.path); lead != "" {
			out[i].key, out[i].main = "stepcode:"+lead, false
		}
	}
	return out
}

// stepcodeChildID is whether a session id is one Step gives a child agent
// it starts (child-session.ts's isChildAgentSessionId).
func stepcodeChildID(id string) bool {
	return strings.HasPrefix(id, "subagent-") || strings.HasPrefix(id, "workflow-")
}

var stepcodeLeads sync.Map // path → lead session id, "" for none

// stepcodeLeadOf is the session a child agent's file at p ran for, its
// header's parentSessionId, "" for none: Step writes the header first and
// never again.
func stepcodeLeadOf(p string) string {
	if v, ok := stepcodeLeads.Load(p); ok {
		return v.(string)
	}
	fh, err := os.Open(p)
	if err != nil {
		return ""
	}
	defer fh.Close()
	b := make([]byte, 16<<10)
	n, _ := io.ReadFull(fh, b)
	line, _, done := bytes.Cut(b[:n], []byte("\n"))
	if !done && n == len(b) {
		return ""
	}
	var h struct {
		Type            string `json:"type"`
		ParentSessionID string `json:"parentSessionId"`
	}
	if json.Unmarshal(line, &h) != nil || h.Type != "session" {
		return ""
	}
	lead := h.ParentSessionID
	if strings.ContainsAny(lead, `/\:`) {
		lead = ""
	}
	stepcodeLeads.Store(p, lead)
	return lead
}
