//go:build !packedassets

package library

import _ "embed"

// The market lists magpie ships with, for when their sites can't be
// reached, as they are in the tree. A release build embeds them gzipped
// (snapshots_packed.go).

//go:embed market_servers.json
var serversRaw []byte

//go:embed market_skills.json
var skillsRaw []byte

//go:embed market_claude.json
var claudeRaw []byte

//go:embed market_pi.json
var piRaw []byte

func serversSnapshot() []byte { return serversRaw }
func skillsSnapshot() []byte  { return skillsRaw }
func claudeSnapshot() []byte  { return claudeRaw }
func piSnapshot() []byte      { return piRaw }
