package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

type codexPluginSubagentCtx struct{}

type codexPluginLineage struct {
	sub    string
	parent string
}

// withCodexPluginSubagent stores the Codex subagent thread id and its
// immediate parent subagent id extracted from the incoming request before
// translation strips client_metadata. serve always overwrites it so internal
// re-entries (such as searchWith) never inherit the outer request's lineage.
func withCodexPluginSubagent(ctx context.Context, sub, parent string) context.Context {
	return context.WithValue(ctx, codexPluginSubagentCtx{}, codexPluginLineage{sub: sub, parent: parent})
}

// tellPluginSession sets X-Magpie-Session, X-Magpie-Subagent, and
// X-Magpie-Parent-Subagent on a plugin's fetch request so plugins keeping
// per-conversation state can tell subagents and nested subagent trees apart
// from their lead (plugins#620): Claude Code by x-claude-code-agent-id and
// x-claude-code-parent-agent-id, Codex by its spawn thread id and parent
// thread id, and OpenCode by x-opencode-parent-session-id /
// x-opencode-session-id. Any client-sent headers of those names are dropped
// first; an explicit caller X-Magpie-Session still sets X-Magpie-Session.
// The plugin host strips all three headers before anything reaches a vendor
// (host.js).
func tellPluginSession(ctx context.Context, h, in http.Header, body []byte) {
	h.Del(provider.SessionToPluginHeader)
	h.Del(provider.SubagentToPluginHeader)
	h.Del(provider.ParentSubagentToPluginHeader)
	session, sub, parent := pluginSessionOf(ctx, in, body)
	if session != "" {
		h.Set(provider.SessionToPluginHeader, session)
	}
	if sub != "" {
		h.Set(provider.SubagentToPluginHeader, sub)
		if parent != "" {
			h.Set(provider.ParentSubagentToPluginHeader, parent)
		}
	}
}

func pluginSessionOf(ctx context.Context, in http.Header, body []byte) (session, sub, parent string) {
	session = sessionOf(in)
	if sub = subOf(in); sub != "" {
		// Read x-claude-code-parent-agent-id directly rather than subagentOf's
		// 128-byte truncated copy so validPluginID rejects overlong values.
		parent = validPluginID(in.Get("x-claude-code-parent-agent-id"))
		if parent == sub {
			parent = ""
		}
		if parent != "" {
			if root := rawNativeSession(in); root != "" && parent == root {
				parent = ""
			}
		}
		return session, sub, parent
	}
	if v, ok := ctx.Value(codexPluginSubagentCtx{}).(codexPluginLineage); ok {
		sub, parent = v.sub, v.parent
	} else {
		c, _ := ctx.Value(callerCtx{}).(caller)
		sub, parent = codexPluginSubagent(c.agent, in, body)
	}
	if sub != "" {
		return session, sub, parent
	}
	if ocParent, child, ok := openCodePluginSubagent(in); ok {
		if strings.TrimSpace(in.Get(SessionHeader)) != "" || (session != "" && session != child) {
			parentSub := ""
			// Only when the native session header names a distinct ancestor
			// (e.g. OpenCode 2 pinning x-session-affinity / x-opencode-session
			// to the root while x-opencode-parent-session-id names a child
			// subagent) can we know ocParent is itself a subagent rather than
			// the lead session.
			if native := rawNativeSession(in); native != "" && native != child && ocParent != native {
				parentSub = ocParent
			}
			return session, child, parentSub
		}
		return ocParent, child, ""
	}
	return session, "", ""
}

// openCodePluginSubagent returns (parent, child, true) when in carries
// OpenCode's own subagent headers (x-opencode-parent-session-id and a
// distinct x-opencode-session-id). A user-created fork in OpenCode 2
// carries no x-opencode-parent-session-id and returns false.
func openCodePluginSubagent(in http.Header) (parent, child string, ok bool) {
	parent = validPluginID(in.Get("x-opencode-parent-session-id"))
	child = validPluginID(in.Get("x-opencode-session-id"))
	if parent == "" || child == "" || child == parent {
		return "", "", false
	}
	return parent, child, true
}

// validPluginID trims raw and rejects empty strings, values over 128 bytes
// (so truncation cannot alias two ids), and ASCII control characters
// (C0 and DEL) that a header must not carry.
func validPluginID(raw string) string {
	v := strings.TrimSpace(raw)
	if v == "" || len(v) > 128 {
		return ""
	}
	for i := 0; i < len(v); i++ {
		if v[i] < 0x20 || v[i] == 0x7f {
			return ""
		}
	}
	return v
}

func firstValidPluginID(candidates ...string) string {
	for _, c := range candidates {
		if v := validPluginID(c); v != "" {
			return v
		}
	}
	return ""
}

type codexTurnIdentity struct {
	Session      string `json:"session_id"`
	Thread       string `json:"thread_id"`
	Parent       string `json:"parent_thread_id"`
	Source       string `json:"thread_source"`
	SubagentKind string `json:"subagent_kind"`
}

func parseCodexTurnJSON(raw []byte) (id codexTurnIdentity) {
	if len(raw) == 0 {
		return id
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		raw = []byte(text)
	}
	_ = json.Unmarshal(raw, &id)
	return id
}

func rawNativeSession(in http.Header) string {
	for _, h := range sessionHeaders {
		if v := sessionIn(in, h); v != "" {
			return v
		}
	}
	return ""
}

// codexPluginSubagent returns the thread id and immediate parent subagent id
// of a Codex spawned subagent request (collab_spawn / thread_spawn /
// agent_job), or ("", "") for the lead, non-spawn helper calls (thread_title,
// guardian, review, memory), or requests that carry no explicit thread id
// distinct from the root session. parent is non-empty only when the root
// session is known and parent is distinct from both root and self.
func codexPluginSubagent(agent string, in http.Header, body []byte) (sub, parent string) {
	if agent != "codex" && !fromCodex(in) && !codexTurnHeaders(in) {
		return "", ""
	}
	hdrSubagent := strings.TrimSpace(in.Get("x-openai-subagent"))
	if hdrSubagent != "" && usage.PurposeOf(hdrSubagent) != "kind:collab_spawn" {
		return "", ""
	}
	if hdrSubagent == "" {
		if k := callKind(in); k != "" && usage.PurposeOf(k) != "kind:collab_spawn" {
			return "", ""
		}
	}

	var bodyInner, bodyFlat codexTurnIdentity
	var bodySubagent, bodyFlatParentHeader string
	if len(body) > 0 && (len(body) >= validMemoMin || bodyHas(body, "client_metadata")) {
		var md map[string]json.RawMessage
		if metadataOf(body, &md) && len(md) > 0 {
			if raw := md["x-codex-turn-metadata"]; len(raw) > 0 {
				bodyInner = parseCodexTurnJSON(raw)
			}
			_ = json.Unmarshal(md["session_id"], &bodyFlat.Session)
			_ = json.Unmarshal(md["thread_id"], &bodyFlat.Thread)
			_ = json.Unmarshal(md["parent_thread_id"], &bodyFlat.Parent)
			_ = json.Unmarshal(md["x-codex-parent-thread-id"], &bodyFlatParentHeader)
			_ = json.Unmarshal(md["thread_source"], &bodyFlat.Source)
			_ = json.Unmarshal(md["subagent_kind"], &bodyFlat.SubagentKind)
			_ = json.Unmarshal(md["x-openai-subagent"], &bodySubagent)
		}
	}
	var hdrMeta codexTurnIdentity
	if raw := in.Get("x-codex-turn-metadata"); raw != "" {
		hdrMeta = parseCodexTurnJSON([]byte(raw))
	}
	if hdrSubagent == "" {
		for _, src := range []string{bodyInner.Source, bodyFlat.Source, hdrMeta.Source} {
			switch strings.TrimSpace(src) {
			case "", "user", "subagent":
			default:
				return "", ""
			}
		}
	}

	kind := hdrSubagent
	for _, k := range []string{bodySubagent, bodyInner.SubagentKind, bodyFlat.SubagentKind, hdrMeta.SubagentKind} {
		if kind != "" {
			break
		}
		kind = strings.TrimSpace(k)
	}
	if usage.PurposeOf(kind) != "kind:collab_spawn" {
		return "", ""
	}

	thread := firstValidPluginID(bodyInner.Thread, bodyFlat.Thread, hdrMeta.Thread, in.Get("thread-id"))
	if thread == "" {
		return "", ""
	}
	root := rawNativeSession(in)
	if root == "" {
		root = firstValidPluginID(bodyInner.Session, bodyFlat.Session, hdrMeta.Session)
	}
	if root != "" && thread == root {
		return "", ""
	}
	parent = firstValidPluginID(
		bodyInner.Parent,
		bodyFlat.Parent,
		bodyFlatParentHeader,
		hdrMeta.Parent,
		in.Get("x-codex-parent-thread-id"),
	)
	// Emit parent only when we know the root session and parent is distinct
	// from both root and self (i.e. a nested subagent, not a direct child of
	// the lead or an unknown-root request).
	if parent == "" || parent == thread || root == "" || parent == root {
		parent = ""
	}
	return thread, parent
}
