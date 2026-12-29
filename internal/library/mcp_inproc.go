package library

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/browsermcp"
)

// ownServe is how the hub serves one of magpie's own servers in its own
// process (browsermcp.Serve): nil for a name it doesn't.
var ownServe = browsermcp.Serve

// inProcess is how the hub runs s without starting it, nil when it
// starts it: s is one of magpie's own `magpie mcp <name>` servers, by
// this magpie's own binary, with no arguments past its name and no env
// but the gateway's address this magpie has too. Each passes every call
// on to this computer's gateway, the one the hub is in, and as a program
// of its own each took 10-11 MB of footprint on a test Mac (five, for the
// Library's image, image recognition, browser, memory and artifacts).
func inProcess(s *Server) func(io.Reader, io.Writer, string) error {
	if s.Plugin != "" || !ownServer(s) || len(s.Args) != 2 {
		return nil
	}
	if exe, err := selfExe(); err != nil || s.Command != exe {
		return nil
	}
	for k, v := range s.Env {
		if k != "MAGPIE_ADDR" || v != os.Getenv("MAGPIE_ADDR") {
			return nil
		}
	}
	return ownServe(s.Args[1])
}

// dialInProcess serves run on a pair of pipes as dialStdio serves a
// command's stdin and stdout, in the home folder, where the hub starts
// every server.
func dialInProcess(run func(io.Reader, io.Writer, string) error, changed func()) *streamConn {
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	var runErr error
	exited := make(chan struct{})
	go func() {
		defer close(exited)
		defer func() {
			if p := recover(); p != nil {
				runErr = fmt.Errorf("panic: %v", p)
			}
			outW.Close()
			// nothing reads what is sent after it ended
			inR.CloseWithError(errors.New("it ended"))
		}()
		runErr = run(inR, outW, home())
	}()
	var wmu sync.Mutex
	c := &streamConn{}
	c.send = func(_ context.Context, b []byte) error {
		wmu.Lock()
		defer wmu.Unlock()
		_, err := inW.Write(append(b, '\n'))
		return err
	}
	c.stopped = func() {
		// asked to end, as a program is: its input closed; what it still
		// answers after a second goes nowhere
		inW.Close()
		select {
		case <-exited:
		case <-time.After(time.Second):
		}
		outR.CloseWithError(errors.New("stopped"))
	}
	go func() {
		sc := bufio.NewScanner(outR)
		sc.Buffer(make([]byte, 64*1024), messageMost)
		for sc.Scan() {
			c.read(sc.Bytes(), changed)
		}
		select {
		case <-exited:
			if runErr != nil {
				c.w.end(healthErr(failed("exited", runErr.Error())))
			} else {
				c.w.end(healthErr(failed("exited", "")))
			}
		case <-time.After(2 * time.Second):
			c.w.end(errors.New("it closed its output"))
		}
	}()
	return c
}
