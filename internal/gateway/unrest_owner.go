package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// UnrestPath ends a rest in the magpie serving the gateway, for a magpie on
// this computer that shows its rests but doesn't serve it (a window opened
// beside `magpie serve`): its Try now and a replaced key lift the rest
// where requests are routed, not in a process that routes none (mayne_wong
// on X: Try now answered 400, and only a restart let the account be asked).
const UnrestPath = "/v1/magpie/unrest"

// unrestRefused: why an ask to lift a rest is turned away. Only a program
// on this computer asks, never a web page or anything a proxy hands on: a
// lifted rest spends the account's next request.
func unrestRefused(r *http.Request) string {
	switch {
	case !local(r):
		return "magpie lifts a rest only when a program on this computer asks, over loopback"
	case fromBrowser(r):
		return "magpie doesn't lift a rest when a web page asks: use Try now in magpie's window"
	case !loopbackHost(r.Host):
		return "magpie lifts a rest only on a call to localhost or a loopback address, not " + r.Host
	}
	return ""
}

func (s *Server) unrestAsked(w http.ResponseWriter, r *http.Request) {
	if why := unrestRefused(r); why != "" {
		log.Printf("refused %s %s from %s: %s", r.Method, r.URL.Path, PeerText(r), why)
		writeError(w, provider.Chat, http.StatusForbidden, why)
		return
	}
	if refuseHeld(w, r, "this gateway key is held to a budget, models or accounts, so it lifts no rest") {
		return
	}
	var in struct {
		Key string `json:"key"`
		All bool   `json:"all"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&in) != nil || in.Key == "" {
		writeError(w, provider.Chat, http.StatusBadRequest, "name the rest to lift: {\"key\": …}")
		return
	}
	if in.All {
		n := s.UnrestAll(in.Key)
		writeJSON(w, http.StatusOK, map[string]any{"lifted": n > 0, "count": n})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"lifted": s.Unrest(in.Key)})
}

// OwnerUnrest asks the magpie serving the gateway's address on this
// computer to lift the rest of key (all: its models' too, UnrestAll). The
// error says why it wasn't asked, or was refused: nothing answers there, a
// magpie too old to be asked, or its own reason.
func OwnerUnrest(ctx context.Context, key string, all bool) (bool, error) {
	base := ownerURL()
	if base == "" {
		return false, fmt.Errorf("the gateway listens at %s, not on this computer's loopback, so its rests are lifted in the magpie serving it", Addr())
	}
	body, _ := json.Marshal(map[string]any{"key": key, "all": all})
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+UnrestPath, strings.NewReader(string(body)))
	if err != nil {
		return false, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return false, fmt.Errorf("no magpie answers at %s, where the gateway is served, so the rest wasn't lifted: start the gateway, then try again", base)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	switch res.StatusCode {
	case http.StatusOK:
		var out struct {
			Lifted bool `json:"lifted"`
		}
		if json.Unmarshal(b, &out) != nil {
			return false, errors.New("the magpie serving the gateway at " + base + " answered the ask to lift a rest with something unreadable")
		}
		return out.Lifted, nil
	case http.StatusNotFound, http.StatusMethodNotAllowed:
		return false, fmt.Errorf("the magpie serving the gateway at %s is an older version that can't be asked to lift a rest: update it, or use Try now in its own window", base)
	}
	var e struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(b, &e) == nil && e.Error.Message != "" {
		return false, fmt.Errorf("the magpie serving the gateway at %s refused to lift the rest: %s", base, e.Error.Message)
	}
	return false, fmt.Errorf("the magpie serving the gateway at %s answered %d to the ask to lift a rest", base, res.StatusCode)
}
