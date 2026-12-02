package gateway

import (
	"sync"
	"time"
)

// videoModels are the models the videos magpie started were asked of, by
// the video's id here, for the proxy the user gave that model (rigentei on
// X): a video's id says its provider, not its model, and asking after it
// and fetching its bytes go where its start went. Kept a day, in memory:
// after a restart a video is asked after the provider's way, and its
// bytes by the model its vendor's answer names.
var videoModels = struct {
	sync.Mutex
	m map[string]videoModel
}{m: map[string]videoModel{}}

type videoModel struct {
	model string
	at    time.Time
}

const videoModelKept = 24 * time.Hour

// keepVideoModel says the video id was started on model.
func keepVideoModel(id, model string) {
	if id == "" || model == "" {
		return
	}
	now := time.Now()
	videoModels.Lock()
	defer videoModels.Unlock()
	for k, v := range videoModels.m {
		if now.Sub(v.at) > videoModelKept {
			delete(videoModels.m, k)
		}
	}
	videoModels.m[id] = videoModel{model, now}
}

// videoModelOf is the model the video id was started on, "" when this
// magpie didn't start it in the last day.
func videoModelOf(id string) string {
	videoModels.Lock()
	defer videoModels.Unlock()
	v, ok := videoModels.m[id]
	if !ok || time.Since(v.at) > videoModelKept {
		return ""
	}
	return v.model
}
