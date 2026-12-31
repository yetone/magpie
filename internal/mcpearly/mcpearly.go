// Package mcpearly turns `magpie mcp memory`, and the other MCP servers of
// magpie's own that only pass messages on, into magpie's helper program
// (internal/helperexe, internal/ownmcp) as soon as the process starts. An
// agent keeps one of each running for every session it has open; as magpie
// itself each held several times the memory, nearly all of it for the
// packages of an app it never uses.
//
// The process stays the one the agent started: the same pid, command line,
// folder and pipes. What the helper program can't do as magpie does stays
// with magpie: Windows, a portable magpie, a gateway elsewhere, an
// environment magpie would say something about, and a build that carries no
// helper program.
//
// It imports little on purpose. What Go sets up before this package's init
// is paid for by every such process, and thrown away.
package mcpearly
