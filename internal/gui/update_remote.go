package gui

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/update"
)

// updateAsked answers provider.RemoteUpdatePath: another magpie using
// this one as its Remote magpie updated to want (nnlrl_75403 on Discord).
// This one updates as its own automatic update would, downloading the
// latest and restarting into it once nothing would be cut short
// (waitIdle), or says why it doesn't: nothing newer, automatic updates
// or downloads turned off here (the user's to keep), or a copy it can't
// replace (a container's image, a package manager's, a folder it can't
// write, a build from source).
func (u *updater) updateAsked(want string) provider.RemoteUpdate {
	switch {
	case !update.Released(Version):
		return provider.RemoteUpdate{State: "unsupported", Why: "source"}
	case !update.Newer(want, Version):
		return provider.RemoteUpdate{State: "current"}
	}
	if s := settings.Load(); s.NoAutoUpdate || s.NoAutoDownload {
		return provider.RemoteUpdate{State: "off"}
	}
	u.mu.Lock()
	restart, bundle, exe, stuck, packaged := u.autoRestart, u.bundle, u.exe, u.stuck, u.packaged
	u.mu.Unlock()
	if h := update.UpdateHook(); stuck == "container" && h.On() {
		// the update webhook pulls the image of want (Sunwuyuan on Discord)
		update.FireHook(h, want, Version, false)
		return provider.RemoteUpdate{State: "updating"}
	}
	if bundle == "" && exe == "" || restart == nil {
		out := provider.RemoteUpdate{State: "unsupported", Why: stuck}
		if stuck == "package" && packaged != nil {
			out.Manager, out.Command = packaged.Name(), packaged.Command()
		}
		if out.Why == "" || out.Why == "translocated" || out.Why == "read-only" {
			out.Why = "not-writable"
		}
		return out
	}
	u.download()
	u.waitIdle(restart, false)
	return provider.RemoteUpdate{State: "updating"}
}

// PushAsset is the release file an update pushed to this magpie must be
// (gateway's update_push.go, KaCli on Discord), or why it takes none, as
// updateAsked says it. A push is the owner's own ask, so Settings'
// automatic updates turned off here don't hold it back.
func (u *updater) PushAsset() (string, provider.RemoteUpdate) {
	if !update.Released(Version) {
		return "", provider.RemoteUpdate{State: "unsupported", Why: "source"}
	}
	u.mu.Lock()
	restart, bundle, exe, stuck, packaged := u.autoRestart, u.bundle, u.exe, u.stuck, u.packaged
	u.mu.Unlock()
	switch {
	case bundle == "" && exe == "" || restart == nil:
		out := provider.RemoteUpdate{State: "unsupported", Why: stuck}
		if stuck == "package" && packaged != nil {
			out.Manager, out.Command = packaged.Name(), packaged.Command()
		}
		if out.Why == "" || out.Why == "translocated" || out.Why == "read-only" {
			out.Why = "not-writable"
		}
		return "", out
	case bundle != "":
		return update.AppAsset(), provider.RemoteUpdate{}
	}
	return update.BinaryAsset(), provider.RemoteUpdate{}
}

// TakePush puts in rel, pushed to this magpie: its file, already checked
// against the signed checksum, is staged from the pushed copy under ctx
// as a download is (Stage checks the app's signer on macOS too), and the
// app restarts into it once nothing would be cut short, as with an update
// a magpie using this one asked for. The page's update row shows it
// coming in and ready.
func (u *updater) TakePush(ctx context.Context, rel *update.Release) error {
	if !u.begin() {
		return errors.New("an update is already downloading there; push again once it is in")
	}
	s := settings.Load()
	channel := s.UpdateChannel
	if channel != settings.UpdateStable && channel != settings.UpdateDaily {
		channel = ""
	}
	u.mu.Lock()
	restart, bundle := u.autoRestart, u.bundle
	u.state, u.done, u.total, u.staged, u.step, u.rate = "downloading", 0, 0, "", "", nil
	u.mu.Unlock()
	ctx = update.WithProgress(ctx, func(done, total int64) {
		u.mu.Lock()
		u.done, u.total = done, total
		u.rate = marked(u.rate, done, time.Now())
		u.mu.Unlock()
	})
	ctx = update.WithStep(ctx, func(step string) {
		u.mu.Lock()
		u.step = step
		u.mu.Unlock()
	})
	var staged string
	var err error
	if bundle != "" {
		staged, err = update.Stage(ctx, rel, bundle)
	} else {
		staged, err = update.StageBinary(ctx, rel)
	}
	u.mu.Lock()
	if err != nil {
		u.state, u.err = "error", err.Error()
		u.mu.Unlock()
		log.Println("update pushed:", err)
		return err
	}
	u.latest, u.notesIn, u.channel = rel, "", channel
	u.state, u.staged, u.stagedFound, u.stagedIn = "ready", staged, updateNow(), updateNow()
	if u.onReady != nil {
		go u.onReady(rel.Version)
	}
	u.mu.Unlock()
	if restart != nil {
		u.waitIdle(restart, false)
	}
	return nil
}

// remoteUpdateJSON is a Remote magpie's row's word on its last ask to
// update (provider.UpdateRemotes): Say on the row, Tip over it, each an
// English key the page translates with the rest as its values.
type remoteUpdateJSON struct {
	Say     string `json:"say"`
	Tip     string `json:"tip"`
	V       string `json:"v,omitempty"`
	Manager string `json:"manager,omitempty"`
	Cmd     string `json:"cmd,omitempty"`
	Image   string `json:"image,omitempty"`
}

// remoteUpdateNote is what the Remote magpie id's row says of its last
// ask to update, nil when nothing: one that is current, or not asked.
func remoteUpdateNote(id string, now time.Time) *remoteUpdateJSON {
	u, ok := provider.RemoteUpdateOf(id, now)
	if !ok {
		return nil
	}
	j := &remoteUpdateJSON{Say: "can't update itself", V: u.Version, Manager: u.Manager, Cmd: u.Command}
	switch u.State {
	case "updating":
		j.Say, j.Tip = "updating to {v}", "This magpie updated, so that one was asked to update to {v} too. It restarts into it once nothing is in flight."
	case "pushed":
		j.Say, j.Tip = "updating to {v}", "An update to {v} was pushed from here. It restarts into it once nothing is in flight."
	case "off":
		j.Say, j.Tip = "automatic updates off", "Automatic updates are turned off on that computer, so it stays on its version."
	case "old":
		j.Say, j.Tip = "update it there", "That magpie is too old to be updated from here: update it on that computer once."
	case "refused":
		j.Say, j.Tip = "update it there", "Updating it from here takes a gateway key with full access there; this provider's key is read-only or held."
	default:
		switch u.Why {
		case "container":
			j.Tip = "It runs in a container: pull the image of {v} (docker pull {image}) and recreate the container from it."
			j.Image = update.Image(u.Version)
		case "package":
			j.Tip = "{manager} installed it there: update it with {manager}."
			if u.Command != "" {
				j.Tip = "{manager} installed it there: update it with {cmd}"
			}
		case "source":
			j.Tip = "It was built from source: update it the way it was built."
		default:
			j.Tip = "magpie can't replace itself where it runs on that computer: update it there."
		}
	}
	return j
}
