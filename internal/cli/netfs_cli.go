package cli

import "github.com/yetone/magpie/internal/netfs"

// onNetworkFS is magpie's folders on a network filesystem (netfs.Magpie),
// a variable so a test can name some.
var onNetworkFS = netfs.Magpie

// netfsLine is the start's warning that magpie's folder is on NFS, SMB or
// another network filesystem, where its SQLite files can be corrupted
// (kitemoon_X on X, /config on an NFS-backed Kubernetes volume); "" on a
// local disk, and on every system but Linux. `magpie serve` and
// `magpie web` print it once, as they start.
func netfsLine() string {
	if w := netfs.Warning(onNetworkFS()); w != "" {
		return amber.Render("!") + " " + w
	}
	return ""
}
