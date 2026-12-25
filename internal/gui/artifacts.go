package gui

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/artifact"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/library"
)

// Work › Artifacts (docs/subsystems/artifacts.md): the pages agents
// published through Magpie Artifacts (`magpie mcp artifacts`), newest
// first, each with its versions. The page opens one in the browser, at
// the gateway's address for it (/a/<id>/, a version at /a/<id>@<n>/), and
// deletes one with every version it has.
//
// The user shares one on usemagpie.ai (artifact.ShareLatest), where anyone
// with its link opens it, and stops sharing it.
//
//   - GET /api/artifacts lists them, and ?recent=N only the N newest
//     (the tray panel's few, read each time it is shown, with no agents'
//     names for an empty list);
//   - POST /api/artifacts/delete {"id"} deletes one;
//   - POST /api/artifacts/share {"id"} shares one, answering {"url"};
//   - POST /api/artifacts/unshare {"id"} takes its shared link down;
//   - POST /api/artifacts/lan {"id", "on"} shares one on the local network
//     or stops that, and says how it stands.

// recentMax is the most ?recent= lists.
const recentMax = 20

type artifactVersionJSON struct {
	N     int       `json:"n"`
	At    time.Time `json:"at"`
	Label string    `json:"label,omitempty"`
	Agent string    `json:"agent,omitempty"`
	// the agent's name, as the Agents page says it ("codex" is Codex); an
	// agent magpie doesn't know goes by what it was called
	AgentName string `json:"agentName,omitempty"`
	Files     int    `json:"files"`
	Size      int64  `json:"size"`
	URL       string `json:"url"`
}

type artifactJSON struct {
	ID          string                `json:"id"`
	Title       string                `json:"title"`
	Description string                `json:"description,omitempty"`
	Icon        string                `json:"icon,omitempty"`
	Folder      string                `json:"folder,omitempty"`
	Pinned      bool                  `json:"pinned,omitempty"`
	Archived    bool                  `json:"archived,omitempty"`
	Created     time.Time             `json:"created"`
	Updated     time.Time             `json:"updated"`
	URL         string                `json:"url"`
	Versions    []artifactVersionJSON `json:"versions"` // newest first
	// Shared is its link on usemagpie.ai, SharedVersion the version it
	// shows; "" when it isn't shared
	Shared        string `json:"shared,omitempty"`
	SharedVersion int    `json:"sharedVersion,omitempty"`
	// LAN: it is shared on the local network
	LAN bool `json:"lan,omitempty"`

	DBDocs     int64 `json:"dbDocs,omitempty"`
	DBBytes    int64 `json:"dbBytes,omitempty"`
	AssetFiles int   `json:"assetFiles,omitempty"`
	AssetBytes int64 `json:"assetBytes,omitempty"`
	TotalBytes int64 `json:"totalBytes,omitempty"`
}

func oneArtifactJSON(a *artifact.Artifact, nameOf func(string) string) artifactJSON {
	j := artifactJSON{
		ID:          a.ID,
		Title:       a.Title,
		Description: a.Description,
		Icon:        a.Icon,
		Folder:      a.Folder,
		Pinned:      a.Pinned,
		Archived:    a.Archived,
		Created:     a.Created,
		Updated:     a.Updated,
		URL:         gateway.ArtifactLocalURL(a.ID, 0),
		Versions:    make([]artifactVersionJSON, 0, len(a.Versions)),
	}
	for i := len(a.Versions) - 1; i >= 0; i-- {
		v := a.Versions[i]
		vj := artifactVersionJSON{N: v.N, At: v.At, Label: v.Label, Agent: v.Agent, Files: len(v.Files), Size: v.Size, URL: gateway.ArtifactLocalURL(a.ID, v.N)}
		if v.Agent != "" && v.Agent != artifact.PageAgent {
			vj.AgentName = nameOf(v.Agent)
		}
		j.Versions = append(j.Versions, vj)
	}
	if sh, err := artifact.Shared(a.ID); err == nil && sh != nil {
		j.Shared, j.SharedVersion = sh.URL, sh.Version
	}
	if l, err := artifact.LANShared(a.ID); err == nil && l != nil {
		j.LAN = true
	}
	if st, err := artifact.StorageStats(a.ID); err == nil {
		j.DBDocs, j.DBBytes = st.DBDocs, st.DBBytes
		j.AssetFiles, j.AssetBytes = st.AssetFiles, st.AssetBytes
		j.TotalBytes = st.TotalBytes
	}
	return j
}

// artifactsJSON is the artifacts as the Library's page lists them, at
// this computer's address wherever agents' links point (SetArtifactsAt):
// the app opens them here; artifacts.js chooses whether to use the Web
// page's own address. A limit over 0 keeps only that many, the newest.
func artifactsJSON(limit int) ([]artifactJSON, error) {
	list, err := artifact.List()
	if err != nil {
		return nil, err
	}
	if limit > 0 && len(list) > limit {
		list = list[:limit]
	}
	out := make([]artifactJSON, 0, len(list))
	names := map[string]string{}
	if len(list) > 0 {
		for _, g := range agent.All() {
			names[g.ID] = g.Name
		}
	}
	nameOf := func(id string) string {
		if n := names[id]; n != "" {
			return n
		}
		return id
	}
	for _, a := range list {
		out = append(out, oneArtifactJSON(a, nameOf))
	}
	return out, nil
}

// artifactsAgentNames is the names, as the Agents page says them, of the
// agents Magpie Artifacts is given to; nil when the library can't be read,
// so the page says nothing rather than "no agent".
func artifactsAgentNames() []string {
	ids, err := library.ArtifactsAgents()
	if err != nil {
		return nil
	}
	names := map[string]string{}
	for _, g := range agent.All() {
		names[g.ID] = g.Name
	}
	out := []string{}
	for _, id := range ids {
		n := names[id]
		if base, _, ok := strings.Cut(id, "@"); n == "" && ok {
			n = names[base] // one of an agent's own copies, as codex@work
		}
		if n == "" {
			n = id
		}
		if !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}

func artifactRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/artifacts", func(rw http.ResponseWriter, r *http.Request) {
		// the panel's few (panelart.js): at most recentMax, and nothing
		// the page alone draws
		recent, _ := strconv.Atoi(r.URL.Query().Get("recent"))
		recent = min(max(recent, 0), recentMax)
		list, err := artifactsJSON(recent)
		if err != nil {
			fail(rw, err)
			return
		}
		out := map[string]any{"artifacts": list}
		// full page gets agent names, built-in artifact types, and current share site
		if recent == 0 {
			out["agents"] = artifactsAgentNames()
			out["types"] = artifact.ArtifactTypes()
			out["shareSite"] = artifact.ShareSite()
		}
		writeJSON(rw, out)
	})
	mux.HandleFunc("POST /api/artifacts/meta", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			ID          string  `json:"id"`
			Title       *string `json:"title,omitempty"`
			Description *string `json:"description,omitempty"`
			Icon        *string `json:"icon,omitempty"`
			Folder      *string `json:"folder,omitempty"`
			Pinned      *bool   `json:"pinned,omitempty"`
			Archived    *bool   `json:"archived,omitempty"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		a, err := artifact.SetMeta(in.ID, artifact.MetaPatch{
			Title:       in.Title,
			Description: in.Description,
			Icon:        in.Icon,
			Folder:      in.Folder,
			Pinned:      in.Pinned,
			Archived:    in.Archived,
		})
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, map[string]any{
			"id":       a.ID,
			"title":    a.Title,
			"folder":   a.Folder,
			"pinned":   a.Pinned,
			"archived": a.Archived,
		})
	})
	mux.HandleFunc("POST /api/artifacts/duplicate", func(rw http.ResponseWriter, r *http.Request) {
		var in struct{ ID string }
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		dup, err := artifact.Duplicate(in.ID)
		if err != nil {
			fail(rw, err)
			return
		}
		names := map[string]string{}
		for _, g := range agent.All() {
			names[g.ID] = g.Name
		}
		nameOf := func(id string) string {
			if n := names[id]; n != "" {
				return n
			}
			return id
		}
		writeJSON(rw, map[string]any{"artifact": oneArtifactJSON(dup, nameOf)})
	})
	mux.HandleFunc("POST /api/artifacts/clear", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			ID   string `json:"id"`
			What string `json:"what"` // "db" | "assets"
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		switch strings.ToLower(strings.TrimSpace(in.What)) {
		case "db":
			if err := artifact.ClearData(in.ID); err != nil {
				fail(rw, err)
				return
			}
		case "assets":
			if err := artifact.ClearAssets(in.ID); err != nil {
				fail(rw, err)
				return
			}
		default:
			fail(rw, errors.New("what must be \"db\" or \"assets\""))
			return
		}
		st, _ := artifact.StorageStats(in.ID)
		writeJSON(rw, map[string]any{"cleared": in.What, "stats": st})
	})
	mux.HandleFunc("POST /api/artifacts/delete", func(rw http.ResponseWriter, r *http.Request) {
		var in struct{ ID string }
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		// one deleted already (by an agent, or another window) is gone
		// as asked
		if err := artifact.Delete(in.ID); err != nil && !errors.Is(err, artifact.ErrNotFound) {
			fail(rw, err)
			return
		}
		writeJSON(rw, map[string]bool{"deleted": true})
	})
	mux.HandleFunc("POST /api/artifacts/share", func(rw http.ResponseWriter, r *http.Request) {
		var in struct{ ID string }
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		sh, err := artifact.ShareLatest(r.Context(), in.ID)
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, map[string]any{"url": sh.URL, "version": sh.Version})
	})
	// the shared page, opened as its owner: a one-time code in its link
	mux.HandleFunc("POST /api/artifacts/owner-link", func(rw http.ResponseWriter, r *http.Request) {
		var in struct{ ID string }
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		u, err := artifact.OwnerLink(r.Context(), in.ID)
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, map[string]string{"url": u})
	})
	mux.HandleFunc("POST /api/artifacts/unshare", func(rw http.ResponseWriter, r *http.Request) {
		var in struct{ ID string }
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		if err := artifact.Unshare(r.Context(), in.ID); err != nil && !errors.Is(err, artifact.ErrNotFound) {
			fail(rw, err)
			return
		}
		writeJSON(rw, map[string]bool{"unshared": true})
	})
	// its link on the local network: how it stands, or, with "on", shared
	// or not from now on
	mux.HandleFunc("POST /api/artifacts/lan", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			ID string
			On *bool
		}
		err := json.NewDecoder(r.Body).Decode(&in)
		if err == nil && in.On != nil {
			if *in.On {
				err = artifact.ShareLAN(in.ID)
			} else {
				err = artifact.UnshareLAN(in.ID)
			}
		}
		var st artifact.LANState
		if err == nil {
			st, err = artifact.LANStateOf(r.Context(), in.ID)
		}
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, st)
	})
	mux.HandleFunc("POST /api/artifacts/new", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			Type        string `json:"type"`
			Title       string `json:"title"`
			Description string `json:"description"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		a, err := artifact.CreateFromType(in.Type, in.Title, in.Description, "")
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, map[string]any{"artifact": oneArtifactJSON(a, func(id string) string { return id })})
	})
	mux.HandleFunc("POST /api/artifacts/import", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			URL         string `json:"url"`
			InviteToken string `json:"inviteToken"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		a, err := artifact.ImportShared(r.Context(), in.URL, in.InviteToken, "")
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, map[string]any{"artifact": oneArtifactJSON(a, func(id string) string { return id }), "codeStayed": artifact.CodeStayed(a.Latest())})
	})
	mux.HandleFunc("POST /api/artifacts/share-site", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			URL string `json:"url"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		next, err := artifact.SetShareSite(in.URL)
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, map[string]string{"url": next})
	})
	mux.HandleFunc("POST /api/artifacts/share-access", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			ID          string `json:"id"`
			Action      string `json:"action"` // "get" | "set" | "invite_link" | "revoke_link" | "decide"
			Access      string `json:"access"`
			DefaultRole string `json:"defaultRole"`
			InviteEmail string `json:"inviteEmail"`
			InviteRole  string `json:"inviteRole"`
			Remove      string `json:"remove"`
			MaxUses     int    `json:"maxUses"`
			TTLHours    int    `json:"ttlHours"`
			LinkID      string `json:"linkId"`
			RequestID   string `json:"requestId"`
			Decision    string `json:"decision"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		switch strings.ToLower(strings.TrimSpace(in.Action)) {
		case "", "get":
			st, err := artifact.GetShareAccess(r.Context(), in.ID)
			if err != nil {
				fail(rw, err)
				return
			}
			writeJSON(rw, st)
		case "set":
			st, err := artifact.SetShareAccess(r.Context(), in.ID, artifact.ShareAccessPatch{
				Access:      in.Access,
				DefaultRole: in.DefaultRole,
				InviteEmail: in.InviteEmail,
				InviteRole:  in.InviteRole,
				Remove:      in.Remove,
			})
			if err != nil {
				fail(rw, err)
				return
			}
			writeJSON(rw, st)
		case "invite_link":
			link, err := artifact.CreateShareInviteLink(r.Context(), in.ID, in.InviteRole, in.MaxUses, time.Duration(in.TTLHours)*time.Hour)
			if err != nil {
				fail(rw, err)
				return
			}
			writeJSON(rw, link)
		case "revoke_link":
			if err := artifact.RevokeShareInviteLink(r.Context(), in.ID, in.LinkID); err != nil {
				fail(rw, err)
				return
			}
			st, err := artifact.GetShareAccess(r.Context(), in.ID)
			if err != nil {
				writeJSON(rw, map[string]bool{"deleted": true})
				return
			}
			writeJSON(rw, st)
		case "decide":
			if err := artifact.DecideShareRequest(r.Context(), in.ID, in.RequestID, in.Decision, in.InviteRole); err != nil {
				fail(rw, err)
				return
			}
			st, err := artifact.GetShareAccess(r.Context(), in.ID)
			if err != nil {
				writeJSON(rw, map[string]bool{"ok": true})
				return
			}
			writeJSON(rw, st)
		default:
			fail(rw, errors.New("action must be get, set, invite_link, revoke_link, or decide"))
		}
	})
}
