package gateway

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/artifact"
)

// Server capability sync API (POST /a/{ref}/_api/server + GET /a/{ref}/_api/server/events):
// backs local-first journal, offline unsent queue flush, computed projections,
// collaborative text splices, and scoped server files.

type artifactServerCall struct {
	Token       string              `json:"t"`
	Op          string              `json:"op"` // "get" | "sync" | "push" | "file_put" | "file_delete"
	SinceSeq    int64               `json:"sinceSeq,omitempty"`
	Ops         []artifact.ServerOp `json:"ops,omitempty"`
	Name        string              `json:"name,omitempty"`
	ContentType string              `json:"contentType,omitempty"`
	Text        string              `json:"text,omitempty"`
}

func (s *Server) artifactServer(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, artifactAPIBody+1))
	if err != nil {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		artifactAPIError(w, http.StatusBadRequest, "unavailable", err.Error())
		return
	}
	if len(body) > artifactAPIBody {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		artifactAPIError(w, http.StatusRequestEntityTooLarge, "invalid_argument", "server call exceeds 1 MiB")
		return
	}
	var c artifactServerCall
	if err := json.Unmarshal(body, &c); err != nil {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		artifactAPIError(w, http.StatusBadRequest, "invalid_argument", "call isn't JSON: "+err.Error())
		return
	}
	a, n, ok := artifactAPIOpen(w, r, c.Token, "server")
	if !ok {
		return
	}
	who, err := artifact.LocalViewer()
	if err != nil {
		artifactAPIError(w, http.StatusInternalServerError, "unavailable", err.Error())
		return
	}

	switch c.Op {
	case "", "get":
		snap, err := artifact.GetServerState(a.ID, n, c.SinceSeq)
		if err != nil {
			artifactAPIError(w, http.StatusBadRequest, "unavailable", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, snap)

	case "sync", "push":
		snap, err := artifact.SyncServerOps(r.Context(), a.ID, n, c.SinceSeq, c.Ops, who)
		if err != nil {
			code, msg := "unavailable", err.Error()
			if k, rest, ok := strings.Cut(msg, ": "); ok {
				code, msg = k, rest
			}
			artifactAPIError(w, http.StatusBadRequest, code, msg)
			return
		}
		writeJSON(w, http.StatusOK, snap)

	case "file_put":
		meta, err := artifact.PutServerFile(a.ID, n, c.Name, c.ContentType, c.Text)
		if full := (*artifact.DBError)(nil); errors.As(err, &full) {
			artifactAPIError(w, http.StatusBadRequest, full.Code, full.Message)
			return
		}
		if err != nil {
			artifactAPIError(w, http.StatusBadRequest, "invalid_argument", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"file": meta})

	case "file_delete":
		deleted, err := artifact.DeleteServerFile(a.ID, n, c.Name)
		if err != nil {
			artifactAPIError(w, http.StatusBadRequest, "invalid_argument", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"deleted": deleted})

	default:
		artifactAPIError(w, http.StatusBadRequest, "invalid_argument", fmt.Sprintf("unknown server op %q", c.Op))
	}
}

func (s *Server) artifactServerEvents(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("t")
	a, n, ok := artifactAPIOpen(w, r, token, "server")
	if !ok {
		return
	}
	ch, stop := artifact.WatchServer(a.ID)
	defer stop()
	p, ok := openPageStream(w, r, false)
	if !ok {
		return
	}
	defer p.close()
	// where the server is now: a page that is behind it, from before its
	// stream was open or while it was down, syncs
	if st, err := artifact.GetServerState(a.ID, n, math.MaxInt64); err == nil && !p.send(map[string]any{"seq": st.Seq}) {
		return
	}
	beat := time.NewTicker(artifactBeat)
	defer beat.Stop()
	for {
		select {
		case <-p.ctx.Done():
			return
		case <-s.streamsEnding():
			return
		case seq := <-ch:
			if !artifact.PageTokenOK(a.ID, token) || !p.send(map[string]any{"seq": seq}) {
				return
			}
		case <-beat.C:
			if !p.beat() {
				return
			}
		}
	}
}
