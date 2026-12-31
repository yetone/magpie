// magpie — one place to pick every agent's model. The commands live in
// internal/cli; this is only where the binary starts.
package main

import (
	_ "embed"

	// before the window toolkit asks Windows for a DLL
	_ "github.com/yetone/magpie/internal/dllguard"
	// the heap is sampled once in 1 MB from the first inits on
	_ "github.com/yetone/magpie/internal/heaprate"
	// magpie's own MCP servers become the small helper program at once
	_ "github.com/yetone/magpie/internal/mcpearly"
	// the helpers agents start go on one P before the other inits
	_ "github.com/yetone/magpie/internal/onep"

	"github.com/yetone/magpie/internal/cli"
	"github.com/yetone/magpie/internal/notices"
	// the built-in plugins, registered with the runtime (internal/pluginrt)
	_ "github.com/yetone/magpie/plugins/all"
)

// version is set at build time: -ldflags "-X main.version=…" (Makefile,
// Dockerfile, magpie-releases), so it stays in package main.
var version = "dev"

// the notices of what is compiled into every build (moejs's Intl data and
// code), carried by the binary itself, since most release assets are a
// bare binary
//
//go:embed THIRD_PARTY_NOTICES
var thirdParty string

func main() {
	notices.Text = thirdParty
	cli.Main(version)
}
