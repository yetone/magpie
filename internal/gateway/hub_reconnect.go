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

// HubReconnect is a Hub that connects anew to one of the servers it holds
// (the Library's Reconnect): its tools are listed again, and the hub's
// clients told when they changed (zhao_jiaxi_3261 on X: a server's new
// tools reached the agents only when magpie was restarted).
type HubReconnect interface {
	Reconnect(ctx context.Context, server string) error
}

// MCPReconnectPath has the magpie serving the gateway connect anew to an
// MCP server it holds, for a magpie window on this computer that doesn't
// serve it (one opened beside `magpie serve`): the connections are that
// magpie's.
const MCPReconnectPath = "/v1/magpie/mcp/reconnect"

// mcpReconnectRefused: why an ask to reconnect a server is turned away.
// Only a program on this computer asks, never a web page or anything a
// proxy hands on: a reconnect ends the server's calls under way.
func mcpReconnectRefused(r *http.Request) string {
	switch {
	case !local(r):
		return "magpie reconnects an MCP server only when a program on this computer asks, over loopback"
	case fromBrowser(r):
		return "magpie doesn't reconnect an MCP server when a web page asks: use Reconnect in magpie's Library"
	case !loopbackHost(r.Host):
		return "magpie reconnects an MCP server only on a call to localhost or a loopback address, not " + r.Host
	}
	return ""
}

func (s *Server) mcpReconnectAsked(w http.ResponseWriter, r *http.Request) {
	if why := mcpReconnectRefused(r); why != "" {
		log.Printf("refused %s %s from %s: %s", r.Method, r.URL.Path, PeerText(r), why)
		writeError(w, provider.Chat, http.StatusForbidden, why)
		return
	}
	if refuseHeld(w, r, "this gateway key is held to a budget, models or accounts, so it reconnects no MCP server") {
		return
	}
	var in struct {
		Name string `json:"name"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&in) != nil || in.Name == "" {
		writeError(w, provider.Chat, http.StatusBadRequest, "name the server to reconnect: {\"name\": …}")
		return
	}
	h, ok := MCPHub.(HubReconnect)
	if !ok {
		writeError(w, provider.Chat, http.StatusNotImplemented, "this magpie holds no MCP servers to reconnect")
		return
	}
	if err := h.Reconnect(r.Context(), in.Name); err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"reconnected": true, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"reconnected": true})
}

// OwnerReconnect asks the magpie serving the gateway's address on this
// computer to connect anew to the MCP server called name. The error says
// why it wasn't asked or was refused, or why the server's tools couldn't
// be listed again there.
func OwnerReconnect(ctx context.Context, name string) error {
	base := ownerURL()
	if base == "" {
		return fmt.Errorf("the gateway listens at %s, not on this computer's loopback, so its MCP servers are reconnected in the magpie serving it", Addr())
	}
	body, _ := json.Marshal(map[string]any{"name": name})
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+MCPReconnectPath, strings.NewReader(string(body)))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	// with the key while one is asked here too (#10253)
	res, err := selfAsks.Do(req)
	if err != nil {
		return fmt.Errorf("no magpie answers at %s, where the gateway is served, so %s wasn't reconnected: start the gateway, then try again", base, name)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	switch res.StatusCode {
	case http.StatusOK:
		var out struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(b, &out) != nil {
			return errors.New("the magpie serving the gateway at " + base + " answered the ask to reconnect with something unreadable")
		}
		if out.Error != "" {
			return errors.New(out.Error)
		}
		return nil
	case http.StatusNotFound, http.StatusMethodNotAllowed:
		return fmt.Errorf("the magpie serving the gateway at %s is an older version that can't be asked to reconnect a server: update it, or restart it", base)
	}
	var e struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(b, &e) == nil && e.Error.Message != "" {
		return fmt.Errorf("the magpie serving the gateway at %s refused to reconnect %s: %s", base, name, e.Error.Message)
	}
	return fmt.Errorf("the magpie serving the gateway at %s answered %d to the ask to reconnect %s", base, res.StatusCode, name)
}
