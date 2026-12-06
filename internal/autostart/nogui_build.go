//go:build nogui

package autostart

// guiBuild: this magpie (magpie-cli, Docker) has no GUI, so started with
// Arg it exits; the record names the app instead (program).
var guiBuild = false
