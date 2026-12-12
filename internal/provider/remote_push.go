package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/update"
)

// An update pushed to a Remote magpie (KaCli on Discord: "本机网络质量好
// 但是上游网络不太行…从本地推给远程一个升级包"). This magpie, with the
// better link to GitHub, downloads the release file the remote installs
// from, for that computer's system, and sends it there with the release's
// signed checksum list, its signature and the attestation bundles found
// for it. The remote checks all of it as it would a download of its own
// (gateway's update_push.go, update's push.go) and trusts this magpie no
// more than a mirror: a file the release's signature doesn't vouch for is
// refused there, whoever sent it. It takes a gateway key of full access
// there, which the provider's key is when the owner set it up.

// errRemoteNoPush is a remote from before update.PushPath.
const errRemoteNoPush = "the magpie there is too old to take an update pushed from here: update it on that computer once"

// remotePushLookWait bounds asking a remote what it installs from;
// remotePushWait, sending it the file and its putting it in, a release's
// file of ~100 MB over a slow link included.
const (
	remotePushLookWait = 20 * time.Second
	remotePushWait     = 2 * time.Hour
)

// pushing is the Remote magpies a push to is under way, by provider id.
var pushing sync.Map

// RemotePush is what a Remote magpie's row offers to push to it: Have is
// the version it runs, Latest the one out here. State is "behind" (a push
// can go), "current", or why it can't take one: unsupported (Why, and a
// package manager's Manager and Command), old, refused.
type RemotePush struct {
	State   string `json:"state"`
	Have    string `json:"have,omitempty"`
	Latest  string `json:"latest,omitempty"`
	Why     string `json:"why,omitempty"`
	Manager string `json:"manager,omitempty"`
	Command string `json:"cmd,omitempty"`
	asset   string
}

// remotePushInfo is update.PushPath's GET answer from p, or the reason it
// gave none, as RemotePush.
func remotePushInfo(ctx context.Context, p Provider) (RemotePush, error) {
	b, err := remoteBodyAs(ctx, p, http.MethodGet, update.PushPath, remotePushLookWait, 1<<20, errRemoteNoPush)
	switch {
	case err == nil:
	case err.Error() == errRemoteNoPush:
		return RemotePush{State: "old"}, nil
	case errors.Is(err, errKeyHeld), err.Error() == errRemoteReadOnly, err.Error() == errRemoteKey, err.Error() == errRemoteNotShared:
		return RemotePush{State: "refused"}, nil
	default:
		return RemotePush{}, err
	}
	var out RemoteUpdate
	if err := json.Unmarshal(b, &out); err != nil || out.State == "" {
		return RemotePush{}, fmt.Errorf("%s answered what isn't magpie's", remoteName(p))
	}
	r := RemotePush{State: out.State, Have: out.Version, Why: out.Why, Manager: out.Manager, Command: out.Command, asset: out.Asset}
	if out.State == "ready" {
		r.State = "behind"
		if out.Asset == "" {
			return RemotePush{State: "unsupported", Have: out.Version, Why: "not-writable"}, nil
		}
	}
	return r, nil
}

// RemotePushLook is what a push to p would do: the version there and the
// latest here, and whether it can take it. latest is the feed's release
// (update.Latest), asked here.
func RemotePushLook(ctx context.Context, p Provider, latest func(context.Context) (*update.Release, error)) (RemotePush, error) {
	r, err := remotePushInfo(ctx, p)
	if err != nil || r.State != "behind" {
		return r, err
	}
	rel, err := latest(ctx)
	if err != nil {
		return RemotePush{}, err
	}
	r.Latest = rel.Version
	if !update.Released(r.Have) {
		return RemotePush{State: "unsupported", Have: r.Have, Latest: rel.Version, Why: "source"}, nil
	}
	if !update.Newer(rel.Version, r.Have) {
		r.State = "current"
	}
	return r, nil
}

// PushRemoteUpdate pushes the latest release here to the Remote magpie p
// (RemotePushLook first): the file for its system, from this magpie's
// own copy or downloaded here, then sent with the signed list for it to
// check. The answer is the remote's, which restarts into it once idle;
// an error says why not, the remote's own reason when it refused.
func PushRemoteUpdate(ctx context.Context, p Provider, latest func(context.Context) (*update.Release, error)) (RemoteUpdate, error) {
	if _, busy := pushing.LoadOrStore(p.ID, true); busy {
		return RemoteUpdate{}, errors.New("an update is being pushed there already")
	}
	defer pushing.Delete(p.ID)
	r, err := remotePushInfo(ctx, p)
	if err != nil {
		return RemoteUpdate{}, err
	}
	switch r.State {
	case "behind":
	case "old":
		return RemoteUpdate{}, errors.New(errRemoteNoPush)
	case "refused":
		return RemoteUpdate{}, errors.New("pushing an update takes a gateway key with full access there; this provider's key is read-only, held or not taken")
	default:
		return RemoteUpdate{State: r.State, Version: r.Have, Why: r.Why, Manager: r.Manager, Command: r.Command}, nil
	}
	rel, err := latest(ctx)
	if err != nil {
		return RemoteUpdate{}, err
	}
	if !update.Released(r.Have) || !update.Newer(rel.Version, r.Have) {
		return RemoteUpdate{State: "current", Version: r.Have}, nil
	}
	meta, path, err := update.ForPush(ctx, rel, r.asset)
	if err != nil {
		return RemoteUpdate{}, err
	}
	out, err := sendPush(ctx, p, meta, path)
	if err != nil {
		log.Printf("update %s pushed to remote magpie %s: %v", rel.Version, remoteName(p), err)
		return RemoteUpdate{}, err
	}
	log.Printf("update %s pushed to remote magpie %s (%s): %s", rel.Version, remoteName(p), r.asset, out.State)
	if out.State == "updating" {
		out.Version = rel.Version
		noteRemoteUpdate(p.ID, "", RemoteUpdate{State: "pushed", Version: rel.Version}, time.Now())
	}
	return out, nil
}

// sendPush sends meta, then the file at path, to p's update.PushPath. The
// release goes first with ?check=1, so one the remote refuses (not
// newer, another system's) is said before the file is sent.
func sendPush(ctx context.Context, p Provider, meta update.PushMeta, path string) (RemoteUpdate, error) {
	b, err := json.Marshal(meta)
	if err != nil {
		return RemoteUpdate{}, err
	}
	if out, err := remotePushDo(ctx, p, update.PushPath+"?check=1", "application/json", bytes.NewReader(b)); err != nil || out.State != "ready" {
		return out, err
	}
	f, err := os.Open(path)
	if err != nil {
		return RemoteUpdate{}, err
	}
	defer f.Close()
	pr, pw := io.Pipe()
	defer pr.Close()
	mw := multipart.NewWriter(pw)
	go func() {
		pw.CloseWithError(func() error {
			w, err := mw.CreateFormField("release")
			if err != nil {
				return err
			}
			if _, err := w.Write(b); err != nil {
				return err
			}
			if w, err = mw.CreateFormFile("file", meta.Asset); err != nil {
				return err
			}
			if _, err := io.Copy(w, f); err != nil {
				return err
			}
			return mw.Close()
		}())
	}()
	return remotePushDo(ctx, p, update.PushPath, mw.FormDataContentType(), pr)
}

// remotePushDo POSTs body to p's path, with p's key and through p's own
// transport, and reads the answer as a RemoteUpdate.
func remotePushDo(ctx context.Context, p Provider, path, ctype string, body io.Reader) (RemoteUpdate, error) {
	ctx, cancel := context.WithTimeout(p.Via(ctx), remotePushWait)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.Anthropic+path, body)
	if err != nil {
		return RemoteUpdate{}, err
	}
	req.Header.Set("Content-Type", ctype)
	req.Header.Set("Accept", "application/json")
	p.signRemote(req, p.Key)
	res, err := p.Do(http.DefaultClient, req)
	if err != nil {
		return RemoteUpdate{}, fmt.Errorf("%s %s: %w", errRemoteUnreachable, remoteName(p), WithRemoteReachHint(p, err))
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusConflict {
		// it can't take one now (gateway's takePush): why, as its GET says
		var out RemoteUpdate
		if b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20)); json.Unmarshal(b, &out) == nil && out.State != "" {
			return out, nil
		}
		return RemoteUpdate{}, fmt.Errorf("%s answered %s", remoteName(p), res.Status)
	}
	b, err := remoteBodyRead(ctx, p, res, 1<<20, errRemoteNoPush)
	if err != nil {
		return RemoteUpdate{}, err
	}
	var out RemoteUpdate
	if err := json.Unmarshal(b, &out); err != nil || out.State == "" {
		return RemoteUpdate{}, fmt.Errorf("%s answered what isn't magpie's", remoteName(p))
	}
	return out, nil
}
