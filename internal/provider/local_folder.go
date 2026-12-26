package provider

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/plugin"
)

// AskerElsewhere, set by the gateway, is whether the agent whose request
// ctx carries doesn't connect to magpie directly on this computer (the
// gateway's agentElsewhere). A ctx of magpie's own work carries none, and
// is asked from here.
var AskerElsewhere func(ctx context.Context) bool

// LocalFolder is whether the provider works in a folder on the computer
// magpie runs on, as a vendor's CLI its plugin runs does
// (plugin.LocalFolder): it serves no agent on another computer.
func (p *Provider) LocalFolder() bool {
	return p.IsPlugin() && plugin.LocalFolder(p.Account.plugin.Spec, p.Account.plugin.ID)
}

// StaysHere is whether p is passed over for the request ctx carries: it
// works in a folder on this computer, and the agent asking isn't
// connected to magpie directly here.
func StaysHere(ctx context.Context, p Provider) bool {
	return AskerElsewhere != nil && AskerElsewhere(ctx) && p.LocalFolder()
}

// localFolderWords are the words of LocalFolderError and LocalFolderSkip
// that LocalFolderRefused knows them by, on a magpie that passed a request
// on to another one.
const localFolderWords = "works in a folder on the computer magpie runs on, so it only answers agents that connect to magpie directly on that computer"

// LocalFolderSkip is why p was passed over (StaysHere), for the call's
// record.
func LocalFolderSkip(p Provider) string {
	return cmp.Or(p.Name, p.ID) + " " + localFolderWords
}

// LocalFolderError is what a request for model is answered when p was all
// there was for it (StaysHere). It begins as a vendor's refusal of a model
// does (ModelUnserved): a magpie from before this, passing the request on,
// sets aside the model alone, never everything of this computer's.
func LocalFolderError(p Provider, model string) string {
	return "The model " + cmp.Or(model, "asked for") + " is not available to this request: " + LocalFolderSkip(p) +
		". This request came from another computer or through a proxy. Choose another model or provider."
}

// LocalFolderRefused is whether a failed reply is magpie's own
// LocalFolderError, this one's or that of one the request was passed on
// to: it says who asked, and nothing of the provider or the account.
func LocalFolderRefused(status int, body []byte) bool {
	return status == http.StatusForbidden && bytes.Contains(catalog.Words(body), []byte(localFolderWords))
}

// localFolderReply is LocalFolderError as p's own answer to req, nothing
// sent: every request to a plugin's account goes by here (do), a route
// that picks its own providers included.
func localFolderReply(p Provider, req *http.Request) *http.Response {
	b, _ := json.Marshal(map[string]any{"error": map[string]any{
		"message": LocalFolderError(p, ""), "type": "permission_error", "code": "local_folder",
	}})
	h := http.Header{}
	h.Set("Content-Type", "application/json")
	h.Set("Content-Length", strconv.Itoa(len(b)))
	return &http.Response{
		Status: "403 Forbidden", StatusCode: http.StatusForbidden,
		Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1,
		Header: h, Body: io.NopCloser(bytes.NewReader(b)), ContentLength: int64(len(b)), Request: req,
	}
}
