package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/yetone/magpie/internal/provider"
)

// Claude Code names its session in the Messages body too, in
// metadata.user_id, and before it sent X-Claude-Code-Session-Id that was
// the only place it did (1.0.100 sends no session header at all). So does
// a client that speaks for Claude Code without its headers (gakiclin1 on
// X). Two forms, both read from Claude Code's own bundle:
//
//   - 2.x: a JSON string, {"device_id":"…","account_uuid":"…",
//     "session_id":"<uuid>"} (2.1.316 adds parent_session_id, and
//     CLAUDE_CODE_EXTRA_METADATA's members, beside them);
//   - 1.x: user_<64 hex>_account_<uuid, or nothing>_session_<uuid>.
//
// A Messages request that names no session in a header gets the one its
// user_id names in claudeSessionHeader, magpie's own: read after every
// agent's header (sessionHeaders), so it is the request's native session
// as Claude Code's header would be, and X-Magpie-Session still overrides
// it. Being magpie's (X-Magpie-), it never goes to a vendor
// (provider.RequestHeaderPassable, nativeHeaderDropped), and the body's
// metadata goes on as it came.
const claudeSessionHeader = "X-Magpie-Claude-Session"

// claudeUserSession is the session a Messages body's metadata.user_id
// names, in either of Claude Code's forms; "" when it names none, or one
// no header could carry (validPluginID: empty, over 128 bytes, a control
// character).
func claudeUserSession(body []byte) string {
	// a long body is split once (topMember) for every member asked of it,
	// so this walks no conversation again
	raw, found, ok := topMember(body, "metadata")
	if !ok || !found {
		return ""
	}
	var md struct {
		UserID json.RawMessage `json:"user_id"`
	}
	if json.Unmarshal(raw, &md) != nil {
		return ""
	}
	var user string
	if json.Unmarshal(md.UserID, &user) != nil {
		return ""
	}
	return userIDSession(user)
}

// userIDSession is the session user, a metadata.user_id, names: the JSON
// form's session_id, else the older form's part after _session_.
func userIDSession(user string) string {
	user = strings.TrimSpace(user)
	if strings.HasPrefix(user, "{") {
		var v struct {
			Session json.RawMessage `json:"session_id"`
		}
		if json.Unmarshal([]byte(user), &v) == nil {
			var s string
			if json.Unmarshal(v.Session, &s) == nil {
				if id := validPluginID(s); id != "" {
					return id
				}
			}
		}
	}
	if !strings.HasPrefix(user, "user_") {
		return ""
	}
	i := strings.LastIndex(user, "_session_")
	if i < 0 || !strings.Contains(user[:i], "_account_") {
		return ""
	}
	return validPluginID(user[i+len("_session_"):])
}

// claudeBodySession is r with the session its Messages body names
// (claudeUserSession) in claudeSessionHeader, when no header of an agent's
// names one; r as it came otherwise. The caller it is recorded as names it
// too, so a remote magpie it is passed on to records it the same.
func claudeBodySession(r *http.Request, from provider.Protocol, body []byte) *http.Request {
	if from != provider.Anthropic || rawNativeSession(r.Header) != "" {
		return r
	}
	id := claudeUserSession(body)
	if id == "" {
		return r
	}
	named := r.WithContext(r.Context())
	// a copy: the handlers r passed through keep the headers as they came
	named.Header = r.Header.Clone()
	named.Header.Set(claudeSessionHeader, id)
	if c, ok := r.Context().Value(callerCtx{}).(caller); ok && c.native[0] == "" {
		c.native = [2]string{claudeSessionHeader, id}
		named = named.WithContext(context.WithValue(named.Context(), callerCtx{}, c))
	}
	return named
}
