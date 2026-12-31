// Package ownmcp runs magpie's own MCP servers that only pass messages on
// (`magpie mcp memory`, `browser` and the others mcprelay.Names has) in
// magpie's helper program (internal/helperexe), which magpie turns into for
// them before it has set anything up (internal/mcpearly). It reads the two
// settings a relay rests on itself: the packages that keep them are what
// makes magpie large.
package ownmcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/yetone/magpie/internal/localkey"
	"github.com/yetone/magpie/internal/mcprelay"
	"github.com/yetone/magpie/internal/tuitools"
)

// Command is the first word of the command line these servers have, in
// magpie and in the helper program.
const Command = "mcp"

// Env names the magpie that turned into the helper program. While it is
// set, magpie stays the program it is, so one turned back to doesn't leave
// again.
const Env = "MAGPIE_MCP_FULL"

// defaultPort is settings.DefaultPort.
const defaultPort = 3425

// Run is `magpie mcp <name>`, its words after "mcp" in args.
func Run(args []string) error {
	if len(args) != 1 {
		return errors.New("magpie's helper program runs one of magpie's own MCP servers by its name")
	}
	dir := configDir()
	port, _, err := saved(dir)
	if err != nil {
		// Settings this can't make sense of are magpie's to read: it knows
		// the last good ones.
		if full := os.Getenv(Env); filepath.IsAbs(full) {
			err = syscall.Exec(full, os.Args, os.Environ())
		}
		return err
	}
	wd, _ := os.Getwd()
	ok, err := mcprelay.Serve(args[0], os.Stdin, os.Stdout, wd, with(dir, port))
	if !ok {
		return errors.New("magpie's helper program has no MCP server of that name")
	}
	return err
}

// with is how the relays here reach the gateway at port, with the key the
// settings in dir say.
func with(dir string, port int) mcprelay.With {
	return mcprelay.With{
		Base: "http://127.0.0.1:" + strconv.Itoa(port),
		// read for each message: the switch may be turned while an agent runs
		Key:    func(string) string { return key(dir) },
		Ask:    func(timeout time.Duration) mcprelay.Ask { return again(dir, tuitools.Ask(timeout)) },
		Random: tuitools.Random,
	}
}

// configDir is appdir.Config for a magpie that isn't a portable one, the
// only kind that turns into the helper program.
func configDir() string {
	if x := os.Getenv("XDG_CONFIG_HOME"); filepath.IsAbs(x) {
		return filepath.Join(x, "magpie")
	}
	return filepath.Join(os.Getenv("HOME"), ".config", "magpie")
}

// saved is the gateway's port and whether it asks this computer's agents
// for the local key, as settings.json in dir says.
func saved(dir string) (port int, localKey bool, err error) {
	b, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return defaultPort, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	var s struct {
		Port     int  `json:"port"`
		LocalKey bool `json:"localKey"`
	}
	if err := json.Unmarshal(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf")), &s); err != nil {
		return 0, false, err
	}
	if s.Port < 1024 || s.Port > 65535 {
		s.Port = defaultPort
	}
	return s.Port, s.LocalKey, nil
}

// key is what a message is sent with: the local key while the gateway asks
// for it, and, as in magpie, one that was made while the settings can't be
// read.
func key(dir string) string {
	if _, asks, err := saved(dir); err == nil && !asks {
		return localkey.Open
	}
	if k, _ := localkey.Read(localkey.File(dir)); k != "" {
		return k
	}
	return localkey.Open
}

// again sends a message the gateway turned away for want of a key once
// more with the local key: the gateway makes one when it is first asked
// for, and asks for it too when it can't read settings this reads.
func again(dir string, ask mcprelay.Ask) mcprelay.Ask {
	const field, open = "Authorization", "Bearer " + localkey.Open
	return func(ctx context.Context, url string, header map[string]string, body []byte) (*mcprelay.Reply, error) {
		reply, err := ask(ctx, url, header, body)
		if err != nil || reply.Status != 401 || header[field] != open {
			return reply, err
		}
		k, _ := localkey.Read(localkey.File(dir))
		if k == "" {
			return reply, nil
		}
		io.Copy(io.Discard, io.LimitReader(reply.Body, 1<<16))
		reply.Body.Close()
		header = maps.Clone(header)
		header[field] = "Bearer " + k
		return ask(ctx, url, header, body)
	}
}
