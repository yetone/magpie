package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/artifact"
)

// artifact_comments MCP tool: lets an agent read comment threads on an
// artifact, reply to a thread, resolve/reopen, delete, check status, or
// long-poll watch for new viewer comments.

const artifactCommentsActions = "read, reply, resolve, reopen, delete, status, watch, unwatch or resume_replies"

func artifactCommentsToolCall(ctx context.Context, c *artifactCaller, a artifactArgs) (string, error) {
	art, _, err := artifactNamed(artifactArgs{ID: a.ID})
	if err != nil {
		return "", err
	}
	action := strings.TrimSpace(a.Action)
	if action == "" {
		action = "read"
	}
	show := func(v any) (string, error) {
		b, err := json.MarshalIndent(v, "", "  ")
		return string(b), err
	}
	switch action {
	case "status":
		ts, err := artifact.Threads(art.ID)
		if err != nil {
			return "", err
		}
		openCount, resolvedCount := 0, 0
		var latest time.Time
		for _, t := range ts {
			if t.Resolved {
				resolvedCount++
			} else {
				openCount++
			}
			if t.Created.After(latest) {
				latest = t.Created
			}
			for _, cm := range t.Comments {
				if cm.At.After(latest) {
					latest = cm.At
				}
			}
		}
		ws, _ := artifact.GetCommentWatch(art.ID)
		res := map[string]any{
			"id":          art.ID,
			"open":        openCount,
			"resolved":    resolvedCount,
			"total":       len(ts),
			"stamp":       artifact.CommentsStamp(art.ID),
			"watch_state": ws,
		}
		if !latest.IsZero() {
			res["latest_at"] = latest.UTC().Format(time.RFC3339Nano)
		}
		return show(res)

	case "read":
		if tid := strings.TrimSpace(a.ThreadID); tid != "" {
			th, err := artifact.GetThread(art.ID, tid)
			if err != nil {
				return "", err
			}
			return show(map[string]any{
				"id":     art.ID,
				"stamp":  artifact.CommentsStamp(art.ID),
				"thread": threadDetailJSON(art.ID, th),
			})
		}
		ts, err := artifact.Threads(art.ID)
		if err != nil {
			return "", err
		}
		statusFilter := strings.ToLower(strings.TrimSpace(a.Status))
		if statusFilter != "" && statusFilter != "all" && statusFilter != "open" && statusFilter != "resolved" {
			return "", fmt.Errorf("status must be all, open or resolved, not %q", a.Status)
		}
		filtered := make([]artifact.Thread, 0, len(ts))
		for _, t := range ts {
			if statusFilter == "open" && t.Resolved {
				continue
			}
			if statusFilter == "resolved" && !t.Resolved {
				continue
			}
			filtered = append(filtered, t)
		}
		offset := 0
		if cur := strings.TrimSpace(a.Cursor); cur != "" {
			n, err := strconv.Atoi(cur)
			if err != nil || n < 0 {
				return "", fmt.Errorf("invalid cursor %q", a.Cursor)
			}
			offset = n
		}
		limit := int(a.Limit)
		if limit <= 0 {
			limit = 25
		}
		if limit > 100 {
			limit = 100
		}
		var page []artifact.Thread
		next := ""
		if offset < len(filtered) {
			end := offset + limit
			if end > len(filtered) {
				end = len(filtered)
			} else if end < len(filtered) {
				next = strconv.Itoa(end)
			}
			page = filtered[offset:end]
		}
		items := make([]map[string]any, 0, len(page))
		for _, t := range page {
			items = append(items, threadDetailJSON(art.ID, t))
		}
		out := map[string]any{
			"id":      art.ID,
			"total":   len(filtered),
			"stamp":   artifact.CommentsStamp(art.ID),
			"threads": items,
		}
		if next != "" {
			out["next_cursor"] = next
		}
		return show(out)

	case "reply":
		tid := strings.TrimSpace(a.ThreadID)
		if tid == "" {
			return "", errors.New("reply requires thread_id")
		}
		agent := c.agent
		if agent == "" {
			agent = "agent"
		}
		cm, err := artifact.Reply(art.ID, tid, "", agent, a.Text, false)
		if err != nil {
			return "", err
		}
		return show(map[string]any{
			"id":        art.ID,
			"thread_id": tid,
			"comment":   cm,
			"stamp":     artifact.CommentsStamp(art.ID),
		})

	case "resolve", "reopen":
		tid := strings.TrimSpace(a.ThreadID)
		if tid == "" {
			return "", fmt.Errorf("%s requires thread_id", action)
		}
		resolved := action == "resolve"
		if err := artifact.Resolve(art.ID, tid, resolved); err != nil {
			return "", err
		}
		return show(map[string]any{
			"id":        art.ID,
			"thread_id": tid,
			"resolved":  resolved,
			"stamp":     artifact.CommentsStamp(art.ID),
		})

	case "delete":
		tid := strings.TrimSpace(a.ThreadID)
		if tid == "" {
			return "", errors.New("delete requires thread_id")
		}
		if cid := strings.TrimSpace(a.CommentID); cid != "" {
			if err := artifact.DeleteComment(art.ID, tid, cid); err != nil {
				return "", err
			}
			return show(map[string]any{"deleted": true, "thread_id": tid, "comment_id": cid})
		}
		if err := artifact.DeleteThread(art.ID, tid); err != nil {
			return "", err
		}
		return show(map[string]any{"deleted": true, "thread_id": tid})

	case "unwatch":
		st, err := artifact.SetCommentWatch(art.ID, false, true, c.agent)
		if err != nil {
			return "", err
		}
		return show(map[string]any{"id": art.ID, "watch_state": st})

	case "resume_replies":
		st, err := artifact.SetCommentWatch(art.ID, true, false, c.agent)
		if err != nil {
			return "", err
		}
		return show(map[string]any{"id": art.ID, "watch_state": st})

	case "watch":
		_, _ = artifact.SetCommentWatch(art.ID, true, false, c.agent)
		timeoutSec := int(a.TimeoutSeconds)
		if timeoutSec <= 0 {
			timeoutSec = 25
		}
		if timeoutSec > 60 {
			timeoutSec = 60
		}
		var since time.Time
		if s := strings.TrimSpace(a.Since); s != "" {
			parsed, err := time.Parse(time.RFC3339Nano, s)
			if err != nil {
				if parsed2, err2 := time.Parse(time.RFC3339, s); err2 == nil {
					parsed = parsed2
				} else {
					return "", fmt.Errorf("since must be RFC3339 timestamp: %v", err)
				}
			}
			since = parsed
		}
		afterStamp := strings.TrimSpace(a.AfterStamp)
		// Subscribe before checking current state so no concurrent write is missed.
		ch, stop := artifact.Watch(art.ID)
		defer stop()

		collect := func() ([]map[string]any, string, bool, error) {
			curStamp := artifact.CommentsStamp(art.ID)
			ts, err := artifact.Threads(art.ID)
			if err != nil {
				return nil, curStamp, false, err
			}
			changed := false
			if afterStamp != "" && curStamp != afterStamp {
				changed = true
			}
			var matching []map[string]any
			for _, t := range ts {
				if since.IsZero() {
					matching = append(matching, threadDetailJSON(art.ID, t))
					continue
				}
				hit := t.Created.After(since)
				for _, cm := range t.Comments {
					if cm.At.After(since) || (cm.Edited != nil && cm.Edited.After(since)) {
						hit = true
						break
					}
				}
				if hit {
					changed = true
					matching = append(matching, threadDetailJSON(art.ID, t))
				}
			}
			if matching == nil {
				matching = []map[string]any{}
			}
			return matching, curStamp, changed, nil
		}

		if items, curStamp, changed, err := collect(); err != nil {
			return "", err
		} else if changed {
			return show(map[string]any{"changed": true, "stamp": curStamp, "threads": items})
		}

		// Record baseline stamp when neither afterStamp nor since triggered immediately.
		baseStamp := afterStamp
		if baseStamp == "" {
			baseStamp = artifact.CommentsStamp(art.ID)
		}
		timer := time.NewTimer(time.Duration(timeoutSec) * time.Second)
		defer timer.Stop()
		poll := time.NewTicker(time.Second)
		defer poll.Stop()

		for {
			select {
			case <-ctx.Done():
				return show(map[string]any{"changed": false, "stamp": artifact.CommentsStamp(art.ID), "threads": []any{}})
			case <-timer.C:
				return show(map[string]any{"changed": false, "stamp": artifact.CommentsStamp(art.ID), "threads": []any{}})
			case ev := <-ch:
				if !ev.Comments && len(ev.Paths) > 0 {
					continue
				}
				items, curStamp, _, err := collect()
				if err != nil {
					return "", err
				}
				if curStamp != baseStamp || len(items) > 0 && !since.IsZero() {
					return show(map[string]any{"changed": true, "stamp": curStamp, "threads": items})
				}
			case <-poll.C:
				curStamp := artifact.CommentsStamp(art.ID)
				if curStamp != baseStamp {
					items, _, _, err := collect()
					if err != nil {
						return "", err
					}
					return show(map[string]any{"changed": true, "stamp": curStamp, "threads": items})
				}
			}
		}
	}
	return "", fmt.Errorf("%q isn't an action: %s", action, artifactCommentsActions)
}

func threadDetailJSON(artID string, t artifact.Thread) map[string]any {
	comments := make([]map[string]any, 0, len(t.Comments))
	for _, cm := range t.Comments {
		entry := map[string]any{
			"id":     cm.ID,
			"author": cm.Author,
			"text":   cm.Text,
			"at":     cm.At.UTC().Format(time.RFC3339),
		}
		if cm.Agent != "" {
			entry["agent"] = cm.Agent
		}
		if cm.Edited != nil {
			entry["edited"] = cm.Edited.UTC().Format(time.RFC3339)
		}
		if cm.Sent {
			entry["sent"] = true
		}
		if len(cm.Images) > 0 {
			imgs := make([]map[string]string, 0, len(cm.Images))
			for _, imgID := range cm.Images {
				item := map[string]string{"id": imgID}
				if p, _, err := artifact.CommentImageFile(artID, imgID); err == nil {
					item["file_path"] = p
				}
				imgs = append(imgs, item)
			}
			entry["images"] = imgs
		}
		comments = append(comments, entry)
	}
	out := map[string]any{
		"id":       t.ID,
		"version":  t.Version,
		"author":   t.Author,
		"created":  t.Created.UTC().Format(time.RFC3339),
		"resolved": t.Resolved,
		"comments": comments,
	}
	if t.Anchor != nil {
		out["anchor"] = t.Anchor
	}
	if t.Label != "" {
		out["label"] = t.Label
	}
	if t.Detail != "" {
		out["detail"] = t.Detail
	}
	if t.Quote != "" {
		out["quote"] = t.Quote
	}
	if t.Run != nil {
		out["run"] = t.Run
	}
	return out
}

// artifactRoomToolCall implements artifact_room: live broadcast (send) and
// connected peer inspection (peers).
func artifactRoomToolCall(c *artifactCaller, a artifactArgs) (string, error) {
	art, _, err := artifactNamed(artifactArgs{ID: a.ID})
	if err != nil {
		return "", err
	}
	action := strings.TrimSpace(a.Action)
	if action == "" {
		action = "send"
	}
	show := func(v any) (string, error) {
		b, err := json.MarshalIndent(v, "", "  ")
		return string(b), err
	}
	switch action {
	case "peers":
		roomName := strings.TrimSpace(a.Room)
		if roomName != "" && !roomNameRe.MatchString(roomName) {
			return "", errors.New("room name must match ^[a-z0-9][a-z0-9_.-]{0,47}$")
		}
		peers := rooms.Peers(art.ID, roomName)
		return show(map[string]any{"id": art.ID, "room": roomName, "count": len(peers), "peers": peers})
	case "send":
		topic := strings.TrimSpace(a.Topic)
		if topic == "" {
			return "", errors.New("send requires topic")
		}
		var data any
		hasData := false
		if raw := strings.TrimSpace(string(a.Data)); raw != "" && raw != "null" {
			if err := json.Unmarshal(a.Data, &data); err != nil {
				return "", fmt.Errorf("data must be JSON: %v", err)
			}
			hasData = true
		}
		reached, err := rooms.Broadcast(art.ID, strings.TrimSpace(a.Room), topic, data, hasData, c.agent)
		if err != nil {
			return "", err
		}
		res := map[string]any{"id": art.ID, "room": strings.TrimSpace(a.Room), "topic": topic, "reached": reached}
		if !art.Latest().Capabilities.Has("room") {
			res["note"] = "This artifact's latest version does not declare the room capability."
		}
		return show(res)
	}
	return "", fmt.Errorf("%q isn't an action: send or peers", action)
}

// ensure slices is referenced cleanly if needed
var _ = slices.Contains[[]string, string]
