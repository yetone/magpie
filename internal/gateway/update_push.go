package gateway

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/update"
)

// A Pusher is what this magpie does with an update another magpie pushes
// to it (update.PushPath, KaCli on Discord): the gui's updater and magpie
// serve set one.
type Pusher interface {
	// PushAsset is the release file this magpie installs from; out, with
	// its State set, is why it takes none (a container, a package
	// manager's copy, a folder it can't write, a build from source).
	PushAsset() (asset string, out provider.RemoteUpdate)
	// TakePush puts rel in, its file read under ctx (update.WithPushed),
	// and restarts into it once nothing would be cut short.
	TakePush(ctx context.Context, rel *update.Release) error
}

var selfPusher atomic.Pointer[Pusher]

// SetPusher has update.PushPath hand pushed updates to p; nil, it takes
// none.
func SetPusher(p Pusher) {
	if p == nil {
		selfPusher.Store(nil)
		return
	}
	selfPusher.Store(&p)
}

// pushTakeMost bounds putting a pushed update in once its file is here:
// copying it, unpacking and checking the app's signature on macOS.
const pushTakeMost = 15 * time.Minute

// pushAllowed is whether r may push an update to this magpie, the owner's
// to do as remoteUpdate's ask is: from another machine only while magpie
// is shared, never from a web page, and with an enabled gateway key of
// full access, none read-only and none held to a budget, models or
// accounts. It answers r when not.
func pushAllowed(w http.ResponseWriter, r *http.Request) bool {
	if !local(r) && !sharedWith(r) {
		writeError(w, provider.Chat, http.StatusForbidden, "an update is pushed to magpie from another machine only when it is shared on the local network (Settings → Network and sharing → Share on local network) and the request carries its API key")
		return false
	}
	if fromBrowser(r) {
		writeError(w, provider.Chat, http.StatusForbidden, "magpie doesn't take an update a web page pushes")
		return false
	}
	who := access.Caller(r.Context())
	if who.KeyID == "" || who.ReadOnly {
		writeError(w, provider.Chat, http.StatusUnauthorized, "pushing an update to magpie takes an enabled magpie gateway key with full access (Gateway → Gateway keys), sent as Authorization: Bearer <key> or x-api-key, from this computer too")
		return false
	}
	return !refuseHeld(w, r, "this gateway key is held to a budget, models or accounts, so it doesn't push updates to magpie: use a key with full access")
}

// pushInfo answers GET update.PushPath: the version this magpie runs and
// the release file it installs from, or why it takes no update pushed.
func (s *Server) pushInfo(w http.ResponseWriter, r *http.Request) {
	if !pushAllowed(w, r) {
		return
	}
	out := provider.RemoteUpdate{State: "unsupported", Why: "source"}
	if p := selfPusher.Load(); p != nil {
		var asset string
		if asset, out = (*p).PushAsset(); out.State == "" {
			out = provider.RemoteUpdate{State: "ready", Asset: asset}
		}
	}
	out.Version = Version
	writeJSON(w, http.StatusOK, out)
}

// takePush answers POST update.PushPath. With ?check=1 its body is the
// release alone (update.PushMeta), checked and answered, so a push that
// would be refused is told why before its file is sent. Without, it is
// multipart: a "release" part, then a "file" part of the release's file,
// checked as it comes and put in as this magpie's own update is.
func (s *Server) takePush(w http.ResponseWriter, r *http.Request) {
	if !pushAllowed(w, r) {
		return
	}
	who := access.Caller(r.Context())
	p := selfPusher.Load()
	if p == nil {
		writeError(w, provider.Chat, http.StatusConflict, "this magpie was built from source, so it doesn't take a release")
		return
	}
	asset, out := (*p).PushAsset()
	if out.State != "" {
		out.Version = Version
		writeJSON(w, http.StatusConflict, out)
		return
	}
	refuse := func(err error) {
		log.Printf("update pushed by gateway key %q from %s refused: %v", who.KeyName, PeerText(r), err)
		writeError(w, provider.Chat, http.StatusUnprocessableEntity, err.Error())
	}
	if r.URL.Query().Get("check") != "" {
		var m update.PushMeta
		if err := json.NewDecoder(io.LimitReader(r.Body, update.PushMetaMax)).Decode(&m); err != nil {
			writeError(w, provider.Chat, http.StatusBadRequest, "the release pushed couldn't be read: "+err.Error())
			return
		}
		rel, err := update.PushedRelease(m, Version, asset)
		if err != nil {
			refuse(err)
			return
		}
		writeJSON(w, http.StatusOK, provider.RemoteUpdate{State: "ready", Version: rel.Version, Asset: asset})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, update.PushFileMax+update.PushMetaMax+1<<20)
	mr, err := r.MultipartReader()
	if err != nil {
		writeError(w, provider.Chat, http.StatusBadRequest, "an update is pushed as multipart/form-data: "+err.Error())
		return
	}
	part, err := mr.NextPart()
	if err != nil || part.FormName() != "release" {
		writeError(w, provider.Chat, http.StatusBadRequest, "an update pushed starts with its release")
		return
	}
	var m update.PushMeta
	if err := json.NewDecoder(io.LimitReader(part, update.PushMetaMax)).Decode(&m); err != nil {
		writeError(w, provider.Chat, http.StatusBadRequest, "the release pushed couldn't be read: "+err.Error())
		return
	}
	rel, err := update.PushedRelease(m, Version, asset)
	if err != nil {
		refuse(err)
		return
	}
	if part, err = mr.NextPart(); err != nil || part.FormName() != "file" {
		writeError(w, provider.Chat, http.StatusBadRequest, "an update pushed has its file after its release")
		return
	}
	path, err := update.ReceivePushed(part, rel, asset)
	if err != nil {
		refuse(err)
		return
	}
	defer os.Remove(path)
	// put in whether or not the pusher waits on: it has sent all of it
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), pushTakeMost)
	defer cancel()
	if err := (*p).TakePush(update.WithPushed(ctx, rel, asset, path), rel); err != nil {
		refuse(err)
		return
	}
	log.Printf("update to %s pushed by gateway key %q from %s: restarting into it once idle", rel.Version, who.KeyName, PeerText(r))
	writeJSON(w, http.StatusOK, provider.RemoteUpdate{State: "updating", Version: rel.Version})
}
