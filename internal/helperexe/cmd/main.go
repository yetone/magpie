// The small program magpie's tui-helper and mcp-helper run as, its own MCP
// servers that only pass messages on, and the others while no one asks them
// anything (internal/helperexe): these and nothing else of magpie.
package main

import (
	"errors"
	"fmt"
	"os"

	// on one P before the other inits, as in magpie
	_ "github.com/yetone/magpie/internal/onep"

	"github.com/yetone/magpie/internal/mcpnap"
	"github.com/yetone/magpie/internal/ownmcp"
	"github.com/yetone/magpie/internal/termsafe"
	"github.com/yetone/magpie/internal/tuihelper"
	"github.com/yetone/magpie/internal/tuitools"
)

func main() {
	err := errors.New("magpie's helper program runs tui-helper, mcp-helper and magpie's own MCP servers only")
	if mcpnap.Napping() {
		err = mcpnap.Wait()
	} else if len(os.Args) > 1 {
		switch os.Args[1] {
		case tuihelper.Command:
			err = tuihelper.Run(os.Args[2:])
		case tuitools.Command:
			err = tuitools.RunMCP(os.Args[2:])
		case ownmcp.Command:
			err = ownmcp.Run(os.Args[2:])
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "magpie:", termsafe.Text(err.Error()))
		os.Exit(1)
	}
}
