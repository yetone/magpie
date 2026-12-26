package agent

import "github.com/yetone/magpie/internal/proc"

// npxCopy is the agent's CLI as npx keeps it, for someone who has only ever
// started it with npx (npx @deepseek-ai/dsh@alpha web): the newest version
// in npm's cache of a package the agent is published as. dsh used that way
// had its ~/.dsh found and its row said "CLI not found", with no model to
// pick (#3303, Moody-Sin; Dazzle_sys on X, on Windows).
//
// It is the last place looked, and no install: npx fetches a newer one by
// itself and npm may clear its cache any time, after which the row says the
// CLI is not found again. So it says that the agent's folder is no leftover
// (cliHeld), which version writes and reads it, and what to run, but it is
// not cliBin's: there is nothing to update or uninstall. Its version is read
// from the package, never by running it.
func (a *Agent) npxCopy() (best proc.NpxTool, ok bool) {
	if a.WSL != "" || a.Bin == "" {
		return best, false
	}
	for _, t := range proc.NpxTools(goneOS, a.Bin, cliSpecs[a.ID].npm...) {
		if !ok || Newer(t.Version, best.Version) {
			best, ok = t, true
		}
	}
	return best, ok
}
