package browsermcp

import (
	"io"

	"github.com/yetone/magpie/internal/imagemcp"
)

// Serve is `magpie mcp <name>` without arguments, served on in and out as
// the command serves its stdin and stdout, as if started in wd, until in
// ends: nil for a name it isn't. magpie's own MCP router runs these in its
// own process (library's dialStdio): each passes every call on to this
// computer's gateway, and a program each, five on a test Mac, took 10-11
// MB of footprint apiece for that.
func Serve(name string) func(in io.Reader, out io.Writer, wd string) error {
	switch name {
	case "image":
		return imagemcp.Serve
	case "browser":
		return func(in io.Reader, out io.Writer, _ string) error { return serve(in, out, gatewayBase()) }
	case "search":
		return func(in io.Reader, out io.Writer, _ string) error { return serveSearch(in, out, gatewayBase()) }
	case "vision":
		// wd is the router's, not the folder of the agent that asks: a
		// relative path of a video would be another file, so read_video
		// asks for a whole one
		return func(in io.Reader, out io.Writer, wd string) error {
			return serveVision(in, out, gatewayBase(), wd, "", nil)
		}
	case "memory":
		return func(in io.Reader, out io.Writer, wd string) error { return serveMemory(in, out, gatewayBase(), wd) }
	case "sessions":
		return func(in io.Reader, out io.Writer, _ string) error { return serveSessions(in, out, gatewayBase()) }
	case "settings":
		return func(in io.Reader, out io.Writer, _ string) error { return serveSettings(in, out, gatewayBase()) }
	case "mailbox":
		return func(in io.Reader, out io.Writer, wd string) error { return serveMailbox(in, out, gatewayBase(), wd) }
	case "artifacts":
		return func(in io.Reader, out io.Writer, wd string) error {
			return serveArtifacts(in, out, gatewayBase(), wd, nil)
		}
	}
	return nil
}
