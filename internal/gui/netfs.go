package gui

import "github.com/yetone/magpie/internal/netfs"

// netfsMounts is magpie's folders on a network filesystem, read once a run
// (netfs.Magpie), for /api/state's netfs; a variable so a test can name
// some.
var netfsMounts = netfs.Magpie
