package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/artifact"
	"github.com/yetone/magpie/internal/provider"
)

// Persistent per-artifact AI session threads for claude.use("session").
// POST /a/{ref}/_api/session supports list, warm, send, and stop.
// GET /a/{ref}/_api/session/events streams live message updates via SSE.

type artifactSessionCall struct {
	Token     string `json:"t"`
	Op        string `json:"op"` // "list" | "send" | "warm" | "stop"
	Thread    string `json:"thread"`
	Text      string `json:"text"`
	ID        string `json:"id"` // optional assistant message id for stop
	ModelTier string `json:"modelTier"`
	Model     string `json:"model"`
}

type sessionRun struct {
	msgID  string
	cancel context.CancelFunc
}

var (
	sessionRunsMu sync.Mutex
	sessionRuns   = map[string]*sessionRun{} // key: artID + "\x00" + thread
)

func sessionRunKey(artID, thread string) string { return artID + "\x00" + thread }

func registerSessionRun(artID, thread, msgID string, cancel context.CancelFunc) {
	k := sessionRunKey(artID, thread)
	sessionRunsMu.Lock()
	if prev := sessionRuns[k]; prev != nil {
		prev.cancel()
	}
	sessionRuns[k] = &sessionRun{msgID: msgID, cancel: cancel}
	sessionRunsMu.Unlock()
}

func clearSessionRun(artID, thread, msgID string) {
	k := sessionRunKey(artID, thread)
	sessionRunsMu.Lock()
	if cur := sessionRuns[k]; cur != nil && cur.msgID == msgID {
		delete(sessionRuns, k)
	}
	sessionRunsMu.Unlock()
}

func cancelSessionRun(artID, thread, msgID string) bool {
	sessionRunsMu.Lock()
	defer sessionRunsMu.Unlock()
	if msgID != "" {
		for k, cur := range sessionRuns {
			if strings.HasPrefix(k, artID+"\x00") && cur.msgID == msgID {
				cur.cancel()
				delete(sessionRuns, k)
				return true
			}
		}
		return false
	}
	if thread != "" {
		k := sessionRunKey(artID, thread)
		if cur := sessionRuns[k]; cur != nil {
			cur.cancel()
			delete(sessionRuns, k)
			return true
		}
		return false
	}
	stopped := false
	for k, cur := range sessionRuns {
		if strings.HasPrefix(k, artID+"\x00") {
			cur.cancel()
			delete(sessionRuns, k)
			stopped = true
		}
	}
	return stopped
}

func (s *Server) artifactSession(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, artifactAPIBody+1))
	if err != nil {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		artifactAPIError(w, http.StatusBadRequest, "unavailable", err.Error())
		return
	}
	if len(body) > artifactAPIBody {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		artifactAPIError(w, http.StatusRequestEntityTooLarge, "invalid_request", "session request is too large")
		return
	}
	var c artifactSessionCall
	if err := json.Unmarshal(body, &c); err != nil {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		artifactAPIError(w, http.StatusBadRequest, "invalid_request", "session request is not JSON")
		return
	}
	a, n, ok := artifactAPIOpen(w, r, c.Token, "session")
	if !ok {
		return
	}
	v := a.Version(n)
	var cfg *artifact.SessionConfig
	if v != nil {
		cfg, _ = artifact.ParseSessionConfig(v.Capabilities["session"])
	}
	if cfg == nil {
		cfg = &artifact.SessionConfig{}
	}

	switch c.Op {
	case "list":
		msgs, err := artifact.SessionMessages(a.ID, c.Thread)
		if err != nil {
			artifactAPIError(w, http.StatusInternalServerError, "unavailable", err.Error())
			return
		}
		if msgs == nil {
			msgs = []artifact.SessionMessage{}
		}
		writeJSON(w, http.StatusOK, map[string]any{"messages": msgs})

	case "warm":
		shown := sampleShown(r)
		sc := &sampleCall{Tier: c.ModelTier, Model: c.Model}
		if sc.Model == "" {
			sc.Model = cfg.Model
		}
		model, _, _ := sampleModel(shown, sc, false, time.Now(), map[string]bool{})
		if model == "" {
			artifactAPIError(w, http.StatusServiceUnavailable, "unavailable", "no model provider is configured")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "model": model})

	case "stop":
		stopped := cancelSessionRun(a.ID, c.Thread, c.ID)
		writeJSON(w, http.StatusOK, map[string]any{"stopped": stopped})

	case "send":
		text := strings.TrimSpace(c.Text)
		if text == "" {
			artifactAPIError(w, http.StatusBadRequest, "invalid_request", "message text cannot be empty")
			return
		}
		if len(text) > artifact.MaxSessionMsgBytes {
			artifactAPIError(w, http.StatusBadRequest, "invalid_request", "message text is too large")
			return
		}
		// a turn is a model call of the page's, as claude.use("sample")'s
		// are: both spend the same minute's calls and wait in one queue
		turn := artifactSampleQueue.join(a.ID)
		if turn == nil {
			artifactAPIError(w, http.StatusTooManyRequests, "rate_limited", fmt.Sprintf("%d calls of this page are running and %d waiting", artifactSampleRunning, artifactSampleWaiting))
			return
		}
		running := false
		defer func() {
			if !running {
				turn.done()
			}
		}()
		if !artifactSamples.allow(a.ID) {
			artifactAPIError(w, http.StatusTooManyRequests, "rate_limited", fmt.Sprintf("a page asks at most %d times a minute", artifactSampleMost))
			return
		}
		shown := sampleShown(r)
		sc := &sampleCall{Tier: c.ModelTier, Model: c.Model}
		if sc.Model == "" {
			sc.Model = cfg.Model
		}
		model, _, _ := sampleModel(shown, sc, false, time.Now(), map[string]bool{})
		if model == "" {
			artifactAPIError(w, http.StatusServiceUnavailable, "unavailable", "no model provider is configured")
			return
		}

		userMsg, err := artifact.SessionAppend(a.ID, artifact.SessionMessage{
			Thread: c.Thread,
			Role:   "user",
			Text:   text,
			Status: "done",
		})
		if err != nil {
			artifactAPIError(w, http.StatusBadRequest, "invalid_request", err.Error())
			return
		}
		asstMsg, err := artifact.SessionAppend(a.ID, artifact.SessionMessage{
			Thread: c.Thread,
			Role:   "assistant",
			Text:   "",
			Status: "streaming",
		})
		if err != nil {
			artifactAPIError(w, http.StatusBadRequest, "invalid_request", err.Error())
			return
		}

		// Build conversation history for this thread up to userMsg.
		history, _ := artifact.SessionMessages(a.ID, c.Thread)
		var msgs []map[string]any
		for _, m := range sessionHistory(history, asstMsg.ID) {
			if strings.TrimSpace(m.Text) == "" {
				continue
			}
			role := m.Role
			if len(msgs) > 0 && msgs[len(msgs)-1]["role"] == role {
				prev := msgs[len(msgs)-1]["content"].([]map[string]any)
				msgs[len(msgs)-1]["content"] = append(prev, map[string]any{"type": "text", "text": m.Text})
			} else {
				msgs = append(msgs, map[string]any{
					"role":    role,
					"content": []map[string]any{{"type": "text", "text": m.Text}},
				})
			}
		}
		system := sampleFraming
		if cfg.System != "" {
			system += "\n\n" + cfg.System
		}
		reqBody, _ := json.Marshal(map[string]any{
			"model":      model,
			"max_tokens": artifactSampleTokens,
			"stream":     true,
			"system":     system,
			"messages":   msgs,
		})

		host := r.Host
		// the turn outlives the page's request, and is still its viewer's:
		// at this computer, or at another one (sampleInner)
		runCtx, cancel := context.WithCancel(context.WithValue(context.Background(), callerCtx{}, callerOf(r)))
		registerSessionRun(a.ID, c.Thread, asstMsg.ID, cancel)
		running = true
		artifactWork.Go("a session's turn on "+a.ID, func() { s.runSessionTurn(runCtx, cancel, turn, a.ID, c.Thread, asstMsg.ID, host, reqBody) })

		writeJSON(w, http.StatusOK, map[string]any{
			"id":               asstMsg.ID,
			"userMessage":      userMsg,
			"assistantMessage": asstMsg,
		})

	default:
		artifactAPIError(w, http.StatusBadRequest, "invalid_request", "unknown session op")
	}
}

// sessionHistory is what of a thread a turn sends the model: the newest
// messages before upTo, the reply being written, that fit in what one
// claude.use("sample") call may carry, starting with the viewer's.
func sessionHistory(all []artifact.SessionMessage, upTo string) []artifact.SessionMessage {
	if i := slices.IndexFunc(all, func(m artifact.SessionMessage) bool { return m.ID == upTo }); i >= 0 {
		all = all[:i]
	}
	from, size := len(all), 0
	for from > 0 && size+len(all[from-1].Text) <= artifactSampleText {
		from--
		size += len(all[from].Text)
	}
	if from > 0 {
		for from < len(all) && all[from].Role != "user" {
			from++
		}
	}
	return all[from:]
}

func (s *Server) runSessionTurn(ctx context.Context, cancel context.CancelFunc, turn *queuedSample, artID, thread, msgID, host string, body []byte) {
	defer cancel()
	defer clearSessionRun(artID, thread, msgID)
	defer turn.done()
	looked := endWhenGone(ctx, cancel, func() bool { return pageGone(artID) })
	defer func() { cancel(); <-looked }()
	if turn.wait(ctx) != nil {
		_ = artifact.SessionUpdate(artID, msgID, func(m *artifact.SessionMessage) { m.Status = "stopped" })
		return
	}
	ctx, end := context.WithTimeout(ctx, artifactSampleRound)
	defer end()

	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "/v1/messages", nil)
	req.Host = host
	in := sampleInner(req, body)

	var text strings.Builder
	var lastFlush time.Time
	var errMsg string

	tap := &sseTap{h: http.Header{}, on: func(name string, data []byte) bool {
		if ctx.Err() != nil {
			return false
		}
		var ev map[string]any
		if json.Unmarshal(data, &ev) != nil {
			return true
		}
		switch name {
		case "content_block_delta":
			d, _ := ev["delta"].(map[string]any)
			if d["type"] == "text_delta" {
				if t, _ := d["text"].(string); t != "" {
					text.WriteString(t)
					if time.Since(lastFlush) >= 120*time.Millisecond {
						lastFlush = time.Now()
						cur := text.String()
						_ = artifact.SessionUpdate(artID, msgID, func(m *artifact.SessionMessage) {
							m.Text = cur
							m.Status = "streaming"
						})
					}
				}
			}
		case "error":
			e, _ := ev["error"].(map[string]any)
			if msg, _ := e["message"].(string); msg != "" {
				errMsg = msg
			} else {
				errMsg = string(data)
			}
		}
		return true
	}}

	keepsSignIn(s.handle(provider.Anthropic))(tap, in)

	finalText := text.String()
	status := "done"
	finalErr := ""
	switch {
	case errors.Is(ctx.Err(), context.Canceled):
		status = "stopped"
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		if finalText == "" {
			status = "error"
			finalErr = "request timed out"
		}
	case errMsg != "":
		status = "error"
		finalErr = errMsg
	case tap.status >= 400 && finalText == "":
		status = "error"
		if raw := strings.TrimSpace(tap.body.String()); raw != "" {
			finalErr = raw
		} else {
			finalErr = http.StatusText(tap.status)
		}
	}
	_ = artifact.SessionUpdate(artID, msgID, func(m *artifact.SessionMessage) {
		m.Text = finalText
		m.Status = status
		m.Error = finalErr
	})
}

func (s *Server) artifactSessionEvents(w http.ResponseWriter, r *http.Request) {
	a, _, ok := artifactAPIOpen(w, r, r.URL.Query().Get("t"), "session")
	if !ok {
		return
	}
	thread := r.URL.Query().Get("thread")
	changes, stop := artifact.SessionWatch(a.ID)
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
	pushSnapshot := func() bool {
		msgs, err := artifact.SessionMessages(a.ID, thread)
		if err != nil {
			return false
		}
		if msgs == nil {
			msgs = []artifact.SessionMessage{}
		}
		b, _ := json.Marshal(map[string]any{"messages": msgs})
		return send("data: " + string(b) + "\n\n")
	}
	if !send("retry: 2000\n: session\n\n") || !pushSnapshot() {
		return
	}
	beat := time.NewTicker(artifactBeat)
	defer beat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-s.streamsEnding():
			return
		case <-changes:
			if !pushSnapshot() {
				return
			}
		case <-beat.C:
			if !send(": beat\n\n") {
				return
			}
		}
	}
}
