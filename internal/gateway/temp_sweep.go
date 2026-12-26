package gateway

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// gatewayTemps are the files the gateway makes in the temporary folder, as
// appdir.CreateTemp is given them. Every one is removed once it is read, but by
// the magpie that made it: one quit for an update while a reply streams, or
// killed, left its files there, whole requests and replies as they were
// sent, their secrets not masked, and nothing removed them.
var gatewayTemps = []string{
	"magpie-archive-*", "magpie-conversation-*", "magpie-whole-*", "magpie-hook-*",
	"magpie-prevresp-*", "magpie-remoteturn-*",
	"magpie-send-*.txt", "magpie-send-agy-*.json",
}

func init() { WhileServing = append(WhileServing, keepTempsSwept) }

// keepTempsSwept sweeps as the gateway starts and each hour it runs.
func keepTempsSwept(ctx context.Context) {
	tick := time.NewTicker(time.Hour)
	defer tick.Stop()
	for {
		sweepGatewayTemps(os.TempDir())
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// sweepGatewayTemps removes the gatewayTemps in dir untouched for
// tempLongest. A newer one may be of a request still going, here or in
// another magpie (a dev build, one handing over): a reply's file is written
// as it streams, and a call waiting to be archived is saved well before.
func sweepGatewayTemps(dir string) {
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if !e.Type().IsRegular() || !gatewayTemp(e.Name()) {
			continue
		}
		if fi, err := e.Info(); err == nil && time.Since(fi.ModTime()) > tempLongest {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

// gatewayTemp is whether name is one appdir.CreateTemp made of a gatewayTemps:
// its number, and nothing else, where the * is.
func gatewayTemp(name string) bool {
	for _, p := range gatewayTemps {
		before, after, _ := strings.Cut(p, "*")
		n, ok := strings.CutPrefix(name, before)
		if !ok {
			continue
		}
		if n, ok = strings.CutSuffix(n, after); ok && n != "" && strings.Trim(n, "0123456789") == "" {
			return true
		}
	}
	return false
}
