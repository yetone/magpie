package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/artifact"
)

// Real-visit runtime error telemetry collector (POST /a/{ref}/_api/telemetry):
// captures uncaught runtime exceptions, unhandled promise rejections, and
// capability errors from live viewer sessions in a bounded in-memory ring
// buffer surfaced by `artifact_check` (`verify`).

const (
	artifactTelemetryBodyMax = 8 << 10
	artifactTelemetryPerArt  = 50
	artifactTelemetryMaxArts = 500
)

type artifactTelemetryEvent struct {
	Kind    string `json:"kind"` // "error" | "unhandledrejection" | "capability"
	Message string `json:"message"`
	Source  string `json:"source,omitempty"`
	Line    int    `json:"line,omitempty"`
	Col     int    `json:"col,omitempty"`
	Version int    `json:"version,omitempty"`
	At      string `json:"at"`
}

var (
	artifactTelemetryMu   sync.Mutex
	artifactTelemetryBuf  = map[string][]artifactTelemetryEvent{}
	artifactTelemetryRate = newMinuteLimit(60)
)

func recordArtifactTelemetry(id string, ev artifactTelemetryEvent) {
	artifactTelemetryMu.Lock()
	defer artifactTelemetryMu.Unlock()
	if _, ok := artifactTelemetryBuf[id]; !ok && len(artifactTelemetryBuf) >= artifactTelemetryMaxArts {
		for k := range artifactTelemetryBuf {
			delete(artifactTelemetryBuf, k)
			break
		}
	}
	list := append(artifactTelemetryBuf[id], ev)
	if len(list) > artifactTelemetryPerArt {
		list = list[len(list)-artifactTelemetryPerArt:]
	}
	artifactTelemetryBuf[id] = list
}

func recentArtifactTelemetry(id string, version int) []artifactTelemetryEvent {
	artifactTelemetryMu.Lock()
	defer artifactTelemetryMu.Unlock()
	all := artifactTelemetryBuf[id]
	if len(all) == 0 {
		return nil
	}
	out := make([]artifactTelemetryEvent, 0, len(all))
	for _, ev := range all {
		if version > 0 && ev.Version > 0 && ev.Version != version {
			continue
		}
		out = append(out, ev)
	}
	return out
}

func (s *Server) artifactTelemetry(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Cache-Control", "no-store")
	if !artifactViewerOK(r) {
		artifactAPIError(w, http.StatusForbidden, "unavailable", "telemetry runs in "+artifactViewerWhere())
		return
	}
	id, n, ok := ArtifactRef(r.PathValue("ref"))
	if !ok || strings.Contains(r.PathValue("ref"), "/") {
		artifactAPIError(w, http.StatusNotFound, "not_found", "no such artifact here")
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, artifactTelemetryBodyMax+1))
	if err != nil || len(body) > artifactTelemetryBodyMax {
		artifactAPIError(w, http.StatusRequestEntityTooLarge, "invalid_argument", "telemetry payload too large")
		return
	}
	var c struct {
		Token   string `json:"t"`
		Kind    string `json:"kind"`
		Message string `json:"message"`
		Source  string `json:"source,omitempty"`
		Line    int    `json:"line,omitempty"`
		Col     int    `json:"col,omitempty"`
		Version int    `json:"version,omitempty"`
	}
	if err := json.Unmarshal(body, &c); err != nil {
		artifactAPIError(w, http.StatusBadRequest, "invalid_argument", "invalid JSON")
		return
	}
	if !artifact.PageTokenOK(id, c.Token) {
		artifactAPIError(w, http.StatusForbidden, "not_granted", "invalid page token")
		return
	}
	if !artifactTelemetryRate.allow(id) {
		writeJSON(w, http.StatusTooManyRequests, map[string]any{"recorded": false})
		return
	}
	kind := strings.TrimSpace(c.Kind)
	if kind != "error" && kind != "unhandledrejection" && kind != "capability" {
		kind = "error"
	}
	msg := strings.TrimSpace(c.Message)
	if len(msg) > 1000 {
		msg = msg[:1000]
	}
	if msg == "" {
		writeJSON(w, http.StatusOK, map[string]any{"recorded": false})
		return
	}
	src := strings.TrimSpace(c.Source)
	if len(src) > 300 {
		src = src[:300]
	}
	ver := c.Version
	if ver <= 0 {
		ver = n
	}
	recordArtifactTelemetry(id, artifactTelemetryEvent{
		Kind:    kind,
		Message: msg,
		Source:  src,
		Line:    c.Line,
		Col:     c.Col,
		Version: ver,
		At:      time.Now().UTC().Format(time.RFC3339),
	})
	writeJSON(w, http.StatusOK, map[string]any{"recorded": true})
}
