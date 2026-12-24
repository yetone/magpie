package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/artifact"
	"github.com/yetone/magpie/internal/usage"
)

// The comments API (docs/subsystems/artifacts.md, "Comments"): what the
// viewer shell (shell.js) and a page that declares comments call, at
// <page>/_api/comments. The shell holds the shell's token and does all
// of it; the page holds its own and only writes, as the contract has it:
// nothing lists threads but the shell, and a page declared
// {comments: {composer_only: true}} writes nothing.

// artifactCommentCall is one comments call.
type artifactCommentCall struct {
	Token    string           `json:"t"`
	Op       string           `json:"op"`
	Thread   string           `json:"thread"`
	Comment  string           `json:"comment"`
	Anchor   *artifact.Anchor `json:"anchor"`
	Label    string           `json:"label"`
	Detail   string           `json:"detail"`
	Quote    string           `json:"quote"`
	Text     string           `json:"text"`
	Images   []string         `json:"images,omitempty"`
	Resolved bool             `json:"resolved"`
	// Send: the comment goes to the agent too; Agent, to which one
	// (commentAgentInfo's Agents), else commentSendAgent's
	Send  bool   `json:"send"`
	Agent string `json:"agent"`
	// Page: the shell passes on what the page asked (stopClaude), which
	// only a version declaring customAnchors may
	Page bool `json:"page"`
	// Version is the version the comment was made on
	Version int `json:"version"`
	// Comments are the ids of a visitor's thread the viewer sees as it
	// sends it to an agent, and Sum the change they see as they use it
	Comments []string `json:"comments"`
	Sum      string   `json:"sum"`
}

// commentPageOps are what a page's own token may do, with the full
// declaration: ask whether the agent can take a comment. Its writes go
// through the viewer's shell, which asks the viewer first and writes
// with the shell's token.
var commentPageOps = []string{"can"}

// commentWrites are the calls that write as the viewer.
var commentWrites = []string{"create", "reply", "resolve", "delete"}

// pageAnchors is whether the artifact's version n declares customAnchors:
// its page may hear which threads there are and stop an agent's run.
func pageAnchors(a *artifact.Artifact, n int) bool {
	v := a.Version(n)
	return v != nil && artifact.CommentsCustomAnchors(v.Capabilities)
}

func (s *Server) artifactComments(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	body, err := io.ReadAll(io.LimitReader(r.Body, 64<<10+1))
	if err != nil || len(body) > 64<<10 {
		artifactAPIError(w, http.StatusBadRequest, "invalid", "a comments call is at most 64 KiB")
		return
	}
	var c artifactCommentCall
	if err := json.Unmarshal(body, &c); err != nil {
		artifactAPIError(w, http.StatusBadRequest, "transform_error", "the call isn't JSON: "+err.Error())
		return
	}
	if !artifactViewerOK(r) {
		artifactAPIError(w, http.StatusForbidden, "unavailable", "an artifact's comments are reached from "+artifactViewerWhere())
		return
	}
	id, n, ok := ArtifactRef(r.PathValue("ref"))
	if !ok || strings.Contains(r.PathValue("ref"), "/") {
		artifactAPIError(w, http.StatusNotFound, "not_found", "no such artifact here")
		return
	}
	a, err := artifact.Get(id)
	if err != nil {
		artifactAPIError(w, http.StatusNotFound, "unavailable", "the artifact is gone")
		return
	}
	shell := artifact.ShellTokenOK(id, c.Token)
	if !shell {
		// the page's own: from a version declaring comments in full
		h.Set("Access-Control-Allow-Origin", "*")
		if !artifact.PageTokenOK(id, c.Token) {
			artifactAPIError(w, http.StatusForbidden, "not_granted", "this isn't the artifact's own page")
			return
		}
		v := a.Version(n)
		if v == nil || !v.Capabilities.Has("comments") {
			artifactAPIError(w, http.StatusForbidden, "not_granted", "this version of the page doesn't declare comments")
			return
		}
		if artifact.CommentsComposerOnly(v.Capabilities) {
			artifactAPIError(w, http.StatusForbidden, "not_granted", "the page declares comments as composer_only: it opens the composer, and writes nothing")
			return
		}
		if slices.Contains(commentWrites, c.Op) {
			artifactAPIError(w, http.StatusForbidden, "consent_required", "a page's comments are written through magpie's viewer, which asks the viewer first")
			return
		}
		if !slices.Contains(commentPageOps, c.Op) {
			artifactAPIError(w, http.StatusForbidden, "not_granted", "a page writes comments; the shell lists them")
			return
		}
	}
	if c.Version <= 0 {
		c.Version = a.Latest().N
		if n > 0 {
			c.Version = n
		}
	}
	who, err := artifact.LocalViewer()
	if err != nil {
		artifactAPIError(w, http.StatusInternalServerError, "unavailable", err.Error())
		return
	}
	var out any = map[string]any{}
	var visitors *artifact.Thread
	if c.Thread != "" {
		visitors, err = artifact.VisitorThread(id, c.Thread)
	}
	switch {
	case err != nil:
	case visitors != nil:
		out, err = s.visitorComments(r.Context(), id, visitors, c)
	default:
		out, err = s.ownComments(r.Context(), a, who.ID, c)
	}
	if err != nil {
		var ce *artifact.CommentError
		switch {
		case errors.As(err, &ce):
			status := http.StatusBadRequest
			if ce.Code == "not_found" {
				status = http.StatusNotFound
			}
			artifactAPIError(w, status, ce.Code, ce.Message)
		case errors.Is(err, artifact.ErrNotFound):
			artifactAPIError(w, http.StatusNotFound, "unavailable", "the artifact is gone")
		default:
			artifactLinkError(w, err)
		}
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// artifactLinkError answers a failure that may be the share site's: the
// shell says one that can't be reached in the viewer's words.
func artifactLinkError(w http.ResponseWriter, err error) {
	if artifact.LinkAway(err) {
		artifactAPIError(w, http.StatusBadGateway, "link_unreachable", err.Error())
		return
	}
	artifactAPIError(w, http.StatusInternalServerError, "upstream_error", err.Error())
}

// visitorComments does a comments call on t, a thread the artifact's
// visitors started on its shared link: the viewer answers, resolves and
// deletes it there, or has an agent draft what it asks for
// (artifacts_visitors.go) and looks at that before it is used.
func (s *Server) visitorComments(ctx context.Context, id string, t *artifact.Thread, c artifactCommentCall) (any, error) {
	switch {
	case c.Op == "reply" && !c.Send && len(c.Images) == 0:
		cm, err := artifact.ReplyVisitor(ctx, id, t, c.Text)
		return map[string]any{"threadId": t.ID, "commentId": cm.ID}, err
	case c.Op == "resolve":
		return map[string]any{}, artifact.ResolveVisitor(ctx, id, t, c.Resolved)
	case c.Op == "delete":
		return map[string]any{}, artifact.DeleteVisitor(ctx, id, t, c.Comment)
	case c.Op == "send":
		return map[string]any{}, s.sendVisitor(id, t, c.Comments)
	case c.Op == "stop":
		if !stopVisitorRuns(nil, func(v *visitorRun) bool { return v.id == id && v.thread == t.ID }) {
			return nil, &artifact.CommentError{Code: "not_found", Message: "no agent is on it"}
		}
		return map[string]any{}, nil
	case c.Op == "changes":
		return draftChanges(id, t.ID)
	case c.Op == "use":
		a, err := artifact.UseDraft(id, t.ID, c.Sum)
		if err != nil {
			return nil, draftError(err)
		}
		return map[string]any{"version": a.Latest().N}, nil
	case c.Op == "discard":
		return map[string]any{}, artifact.SetVisitorRun(id, t.ID, nil)
	}
	return nil, &artifact.CommentError{Code: "unavailable", Message: "a visitor's comment is answered in words, resolved or deleted"}
}

// ownComments does a comments call on the viewer's own threads, or lists
// them with the link's.
func (s *Server) ownComments(ctx context.Context, a *artifact.Artifact, me string, c artifactCommentCall) (out any, err error) {
	id := a.ID
	out = map[string]any{}
	switch c.Op {
	case "pull", "list":
		if c.Op == "pull" {
			artifact.PullVisitors(ctx, id, true)
		}
		var ts []artifact.ListedThread
		var link *artifact.LinkState
		if ts, link, err = artifact.ListAll(a, c.Version); err == nil {
			out = map[string]any{"threads": ts, "link": link, "version": a.Latest().N, "versions": shellVersions(a), "agent": s.commentAgent(a), "me": me, "customAnchors": pageAnchors(a, c.Version)}
			if slices.ContainsFunc(ts, func(t artifact.ListedThread) bool { return t.Link != "" }) {
				out.(map[string]any)["visitorAgent"] = s.visitorOffer()
			}
		}
	case "can":
		out = map[string]any{"can": s.commentAgent(a).Can}
	case "create":
		var ag string
		if c.Send {
			if ag, err = commentSendAgent(a, c.Agent, nil); err != nil {
				break
			}
		}
		var t artifact.Thread
		t, err = artifact.StartThread(id, artifact.NewThread{Anchor: c.Anchor, Label: c.Label, Detail: c.Detail, Quote: c.Quote, Version: c.Version, Author: me, Text: c.Text, Images: c.Images, Sent: c.Send})
		if err == nil {
			if c.Send {
				err = s.sendThread(a, t.ID, ag)
			}
			out = map[string]any{"threadId": t.ID, "commentId": t.Comments[0].ID}
		}
	case "reply":
		var ag string
		if c.Send {
			var t artifact.Thread
			if t, err = artifact.GetThread(id, c.Thread); err != nil {
				break
			}
			if ag, err = commentSendAgent(a, c.Agent, &t); err != nil {
				break
			}
		}
		var cm artifact.Comment
		if cm, err = artifact.ReplyWithImages(id, c.Thread, me, "", c.Text, c.Send, c.Images); err == nil {
			if c.Send {
				err = s.sendThread(a, c.Thread, ag)
			}
			out = map[string]any{"threadId": c.Thread, "commentId": cm.ID}
		}
	case "edit":
		var cm artifact.Comment
		if cm, err = artifact.EditComment(id, c.Thread, c.Comment, me, c.Text); err == nil {
			out = map[string]any{"comment": cm}
		}
	case "send":
		// a thread already written, to the agent: Try again
		var t artifact.Thread
		if t, err = artifact.GetThread(id, c.Thread); err != nil {
			break
		}
		var ag string
		if ag, err = commentSendAgent(a, c.Agent, &t); err == nil {
			err = s.sendThread(a, c.Thread, ag)
		}
	case "stop":
		if c.Page {
			if !pageAnchors(a, c.Version) {
				err = &artifact.CommentError{Code: "not_granted", Message: "this version of the page doesn't declare {comments: {customAnchors: true}}"}
				break
			}
		}
		err = s.stopThread(id, c.Thread)
	case "resolve":
		err = artifact.Resolve(id, c.Thread, c.Resolved)
	case "delete":
		if c.Comment != "" {
			err = artifact.DeleteComment(id, c.Thread, c.Comment)
		} else {
			s.stopThread(id, c.Thread)
			err = artifact.DeleteThread(id, c.Thread)
		}
	default:
		err = &artifact.CommentError{Code: "capability_removed", Message: c.Op + " isn't a comments call"}
	}
	return out, err
}

// artifactCommentImageUpload stores one image attachment for a comment,
// uploaded by the viewer shell with its shell token in X-Magpie-Token.
func (s *Server) artifactCommentImageUpload(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	if !artifactViewerOK(r) {
		artifactAPIError(w, http.StatusForbidden, "unavailable", "an artifact's comments are reached from "+artifactViewerWhere())
		return
	}
	id, _, ok := ArtifactRef(r.PathValue("ref"))
	if !ok || strings.Contains(r.PathValue("ref"), "/") {
		artifactAPIError(w, http.StatusNotFound, "not_found", "no such artifact here")
		return
	}
	if !artifact.ShellTokenOK(id, r.Header.Get("X-Magpie-Token")) {
		artifactAPIError(w, http.StatusForbidden, "not_granted", "only the viewer's shell attaches comment images")
		return
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, artifact.MaxCommentImage+1))
	if err != nil || len(data) > artifact.MaxCommentImage {
		artifactAPIError(w, http.StatusRequestEntityTooLarge, "invalid", fmt.Sprintf("a comment image is at most %d MiB", artifact.MaxCommentImage>>20))
		return
	}
	imgID, err := artifact.SaveCommentImage(id, data, r.Header.Get("Content-Type"))
	if err != nil {
		var ce *artifact.CommentError
		if errors.As(err, &ce) {
			artifactAPIError(w, http.StatusBadRequest, ce.Code, ce.Message)
			return
		}
		if errors.Is(err, artifact.ErrNotFound) {
			artifactAPIError(w, http.StatusNotFound, "unavailable", "the artifact is gone")
			return
		}
		artifactAPIError(w, http.StatusInternalServerError, "upstream_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": imgID})
}

// artifactCommentImage serves one comment image to the viewer shell.
func (s *Server) artifactCommentImage(w http.ResponseWriter, r *http.Request) {
	if !artifactViewerOK(r) {
		http.Error(w, "an artifact's comments are reached from "+artifactViewerWhere(), http.StatusForbidden)
		return
	}
	id, _, ok := ArtifactRef(r.PathValue("ref"))
	if !ok || strings.Contains(r.PathValue("ref"), "/") || !artifact.ShellTokenOK(id, r.URL.Query().Get("t")) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	p, ct, err := artifact.CommentImageFile(id, r.PathValue("img"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(p)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		http.NotFound(w, r)
		return
	}
	h := w.Header()
	h.Set("Content-Type", ct)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "private, max-age=31536000, immutable")
	h.Set("Content-Security-Policy", "sandbox; default-src 'none'; img-src 'self'")
	http.ServeContent(w, r, "", fi.ModTime(), f)
}

// artifactShellVersion is one version entry the shell's toolbar lists
// (newest first, via shellVersions): never exposes local paths (cwd,
// filesDir) or file lists.
type artifactShellVersion struct {
	N         int       `json:"n"`
	At        time.Time `json:"at"`
	Label     string    `json:"label,omitempty"`
	Agent     string    `json:"agent,omitempty"`
	AgentName string    `json:"agentName,omitempty"`
}

func shellVersions(a *artifact.Artifact) []artifactShellVersion {
	out := make([]artifactShellVersion, 0, len(a.Versions))
	for i := len(a.Versions) - 1; i >= 0; i-- {
		v := a.Versions[i]
		sv := artifactShellVersion{N: v.N, At: v.At, Label: v.Label, Agent: v.Agent}
		if v.Agent != "" && v.Agent != artifact.PageAgent {
			if ag := sendAgentOf(v.Agent); ag != "" {
				sv.AgentName = sendAgentNames[ag]
			} else if n := usage.AgentName(v.Agent); n != v.Agent {
				sv.AgentName = n
			}
		}
		out = append(out, sv)
	}
	return out
}

// artifactShellEvents is the viewer shell's stream, at
// <page>/_api/shell?t=<shell token>: {"comments":true} when the threads
// change, here or in another process, {"link":true} when the shared link
// or its visitors' comments do, and {"version":n} when a version is
// published, so a shell showing the newest loads it (a comment sent to the
// agent ends in one). The link's comments are fetched while it is open.
func (s *Server) artifactShellEvents(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	if !artifactViewerOK(r) {
		artifactAPIError(w, http.StatusForbidden, "unavailable", "an artifact's comments are reached from "+artifactViewerWhere())
		return
	}
	id, _, ok := ArtifactRef(r.PathValue("ref"))
	if !ok || strings.Contains(r.PathValue("ref"), "/") || !artifact.ShellTokenOK(id, r.URL.Query().Get("t")) {
		artifactAPIError(w, http.StatusForbidden, "not_granted", "this isn't the artifact's viewer")
		return
	}
	a, err := artifact.Get(id)
	if err != nil {
		artifactAPIError(w, http.StatusNotFound, "unavailable", "the artifact is gone")
		return
	}
	changes, stop := artifact.Watch(id)
	defer stop()
	rc := http.NewResponseController(w)
	defer rc.SetWriteDeadline(time.Time{})
	h.Set("Content-Type", "text/event-stream")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	send := func(line string) bool {
		_ = rc.SetWriteDeadline(time.Now().Add(10 * time.Second))
		if _, err := io.WriteString(w, line); err != nil {
			return false
		}
		return rc.Flush() == nil
	}
	if !send("retry: 2000\n: magpie\n\n") {
		return
	}
	ctx, leave := context.WithCancel(r.Context())
	left := make(chan struct{})
	go func() {
		defer close(left)
		artifact.FollowVisitors(ctx, id)
	}()
	defer func() { leave(); <-left }()
	newest, stamp, linkStamp := a.Latest().N, artifact.CommentsStamp(id), artifact.LinkStamp(id)
	poll := time.NewTicker(artifactPollEvery)
	defer poll.Stop()
	beat := time.NewTicker(artifactBeat)
	defer beat.Stop()
	const comments, link = "data: {\"comments\":true}\n\n", "data: {\"link\":true}\n\n"
	for {
		var line string
		select {
		case <-r.Context().Done():
			return
		case <-s.streamsEnding():
			return
		case c := <-changes:
			switch {
			case c.Comments:
				stamp = artifact.CommentsStamp(id)
				line = comments
			case c.Link:
				linkStamp = artifact.LinkStamp(id)
				line = link
			case c.Version > newest:
				newest = c.Version
				line = fmt.Sprintf("data: {\"version\":%d}\n\n", newest)
			case c.Version == 0 && c.Paths == nil:
				// fell behind: the threads again, and the newest version
				line = link
				if a, err := artifact.Get(id); err == nil && a.Latest().N > newest {
					newest = a.Latest().N
					line += fmt.Sprintf("data: {\"version\":%d}\n\n", newest)
				}
			}
		case <-poll.C:
			a, err := artifact.Get(id)
			if errors.Is(err, artifact.ErrNotFound) {
				return
			}
			// another process's writes (`magpie mcp artifacts`)
			if st := artifact.CommentsStamp(id); st != stamp {
				stamp = st
				line = comments
			}
			if st := artifact.LinkStamp(id); st != linkStamp {
				linkStamp = st
				line = link
			}
			if err == nil && a.Latest().N > newest {
				newest = a.Latest().N
				line += fmt.Sprintf("data: {\"version\":%d}\n\n", newest)
			}
		case <-beat.C:
			line = ": beat\n\n"
		}
		if line != "" && !send(line) {
			return
		}
	}
}
