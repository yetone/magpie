package gateway

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/yetone/magpie/internal/artifact"
)

// Cross-artifact read-only database access for claude.use("reads").
// POST /a/{ref}/_api/reads serves strictly read-only get/query calls against
// another local artifact's db declared under capabilities.reads.
// GET /a/{ref}/_api/reads/events streams live invalidations for a declared alias.

type artifactReadsCall struct {
	Token      string            `json:"t"`
	Op         string            `json:"op"` // "get" | "query"
	Alias      string            `json:"alias"`
	Path       string            `json:"path"`
	Collection string            `json:"collection"`
	Where      []artifact.Filter `json:"where"`
	OrderBy    string            `json:"orderBy"`
	Desc       bool              `json:"desc"`
	Limit      int               `json:"limit"`
}

func resolveReadsTarget(a *artifact.Artifact, n int, alias string) (string, int, string, string) {
	v := a.Version(n)
	if v == nil {
		return "", http.StatusNotFound, "revoked", "no such version"
	}
	rc := v.Capabilities.Reads()
	if rc == nil {
		return "", http.StatusForbidden, "not_granted", "this version does not declare reads"
	}
	targetID := rc.Resolve(alias)
	if targetID == "" {
		return "", http.StatusForbidden, "not_granted", fmt.Sprintf("reads alias %q is not declared or does not resolve to an artifact", alias)
	}
	target, err := artifact.Get(targetID)
	if err != nil {
		if errors.Is(err, artifact.ErrNotFound) {
			return "", http.StatusNotFound, "unavailable", "the target artifact does not exist"
		}
		return "", http.StatusInternalServerError, "unavailable", err.Error()
	}
	tv := target.Latest()
	if tv == nil || !tv.Capabilities.Has("db") {
		return "", http.StatusForbidden, "not_granted", "the target artifact does not declare db"
	}
	return target.ID, 0, "", ""
}

func (s *Server) artifactReads(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, artifactAPIBody+1))
	if err != nil {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		artifactAPIError(w, http.StatusBadRequest, "unavailable", err.Error())
		return
	}
	if len(body) > artifactAPIBody {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		artifactAPIError(w, http.StatusRequestEntityTooLarge, "invalid_argument", "a reads call is at most 1 MiB")
		return
	}
	var c artifactReadsCall
	if err := json.Unmarshal(body, &c); err != nil {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		artifactAPIError(w, http.StatusBadRequest, "transform_error", "the reads call isn't JSON: "+err.Error())
		return
	}
	a, n, ok := artifactAPIOpen(w, r, c.Token, "reads")
	if !ok {
		return
	}
	targetID, status, code, msg := resolveReadsTarget(a, n, c.Alias)
	if status != 0 {
		artifactAPIError(w, status, code, msg)
		return
	}
	who, err := artifact.LocalViewer()
	if err != nil {
		artifactAPIError(w, http.StatusInternalServerError, "unavailable", err.Error())
		return
	}
	db, err := artifact.OpenDB(targetID, 0, who)
	if err != nil {
		artifactAPIError(w, http.StatusNotFound, "unavailable", err.Error())
		return
	}
	var out any
	switch c.Op {
	case "get":
		var d *artifact.Doc
		if d, err = db.Get(c.Path); err == nil {
			out = map[string]any{"doc": d}
		}
	case "query":
		var docs []*artifact.Doc
		if docs, err = db.Run(artifact.Query{
			Collection: c.Collection,
			Where:      c.Where,
			OrderBy:    c.OrderBy,
			Desc:       c.Desc,
			Limit:      c.Limit,
		}); err == nil {
			out = map[string]any{"docs": docs, "partial": c.Limit > 0 && len(docs) >= c.Limit}
		}
	default:
		err = &artifact.DBError{Code: "invalid_argument", Message: fmt.Sprintf("reads is read-only: %q is not supported", c.Op)}
	}
	if err != nil {
		var de *artifact.DBError
		if errors.As(err, &de) {
			artifactAPIError(w, http.StatusBadRequest, de.Code, de.Message)
			return
		}
		if errors.Is(err, artifact.ErrNotFound) {
			artifactAPIError(w, http.StatusNotFound, "unavailable", "the target artifact is gone")
			return
		}
		artifactAPIError(w, http.StatusInternalServerError, "unavailable", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) artifactReadsEvents(w http.ResponseWriter, r *http.Request) {
	a, n, ok := artifactAPIOpen(w, r, r.URL.Query().Get("t"), "reads")
	if !ok {
		return
	}
	alias := r.URL.Query().Get("alias")
	targetID, status, code, msg := resolveReadsTarget(a, n, alias)
	if status != 0 {
		artifactAPIError(w, status, code, msg)
		return
	}
	changes, stop := artifact.Watch(targetID)
	defer stop()
	rc := http.NewResponseController(w)
	defer rc.SetWriteDeadline(time.Time{})
	h := w.Header()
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
	if !send("retry: 2000\n: reads\n\n") {
		return
	}
	poll := time.NewTicker(artifactPollEvery)
	defer poll.Stop()
	beat := time.NewTicker(artifactBeat)
	defer beat.Stop()
	seen := artifact.DataVersion(targetID)
	for {
		var line string
		select {
		case <-r.Context().Done():
			return
		case <-s.streamsEnding():
			return
		case c := <-changes:
			if c.Comments || c.Link || c.Version > 0 {
				continue
			}
			payload := map[string]any{"alias": alias}
			if c.Paths != nil {
				payload["paths"] = c.Paths
			}
			b, _ := json.Marshal(payload)
			line = "data: " + string(b) + "\n\n"
		case <-poll.C:
			if _, err := artifact.Get(targetID); errors.Is(err, artifact.ErrNotFound) {
				b, _ := json.Marshal(map[string]any{"alias": alias, "error": map[string]string{"code": "unavailable", "message": "the target artifact was deleted"}})
				send("data: " + string(b) + "\n\n")
				return
			}
			if v := artifact.DataVersion(targetID); v != seen {
				seen = v
				b, _ := json.Marshal(map[string]any{"alias": alias})
				line = "data: " + string(b) + "\n\n"
			}
		case <-beat.C:
			line = ": beat\n\n"
		}
		if line != "" && !send(line) {
			return
		}
	}
}
