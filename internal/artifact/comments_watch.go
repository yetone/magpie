package artifact

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/yetone/magpie/internal/edit"
)

// Persistent per-artifact comment watch state (<artifact>/comment_watch.json),
// backing `artifact_comments` actions `watch`, `unwatch`, and `resume_replies`.

const commentWatchFile = "comment_watch.json"

// CommentWatchState records whether an agent is actively watching or has paused
// automatic replies on an artifact's comments.
type CommentWatchState struct {
	Watching  bool      `json:"watching"`
	Paused    bool      `json:"paused"`
	Agent     string    `json:"agent,omitempty"`
	UpdatedAt time.Time `json:"updatedAt,omitzero"`
}

func commentWatchPath(id string) string { return filepath.Join(folder(id), commentWatchFile) }

// GetCommentWatch returns the saved watch state for artifact id (zero value if unset).
func GetCommentWatch(id string) (CommentWatchState, error) {
	if !ValidID(id) {
		return CommentWatchState{}, ErrNotFound
	}
	defer lock()()
	b, err := os.ReadFile(commentWatchPath(id))
	if errors.Is(err, fs.ErrNotExist) {
		return CommentWatchState{}, nil
	}
	if err != nil {
		return CommentWatchState{}, err
	}
	var st CommentWatchState
	if err := json.Unmarshal(b, &st); err != nil {
		return CommentWatchState{}, err
	}
	return st, nil
}

// SetCommentWatch persists the comment watch/reply state for artifact id.
func SetCommentWatch(id string, watching, paused bool, agent string) (CommentWatchState, error) {
	if !ValidID(id) {
		return CommentWatchState{}, ErrNotFound
	}
	if _, err := Get(id); err != nil {
		return CommentWatchState{}, err
	}
	st := CommentWatchState{
		Watching:  watching,
		Paused:    paused,
		Agent:     agent,
		UpdatedAt: time.Now().UTC().Truncate(time.Millisecond),
	}
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return CommentWatchState{}, err
	}
	defer lock()()
	if err := edit.WriteAtomic(commentWatchPath(id), b); err != nil {
		return CommentWatchState{}, err
	}
	return st, nil
}
