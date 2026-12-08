package awake

import (
	"bytes"
	"fmt"
	"log"
	"os/exec"
	"strings"
	"time"
)

// settle gives a refused helper time to exit before a hold is reported
// A later exit is still reaped and reported while the hold is requested
const settle = 500 * time.Millisecond

const sayMax = 512

// holdHelper reaps a sleep inhibitor whenever it ends, rather than only
// when the gateway releases its hold (#8482, ggbdpq's issue patch)
func holdHelper(cmd *exec.Cmd, kill func() error) (func(), error) {
	var said bytes.Buffer
	if cmd.Stderr == nil {
		cmd.Stderr = &said
	}
	// A helper's descendant can keep the captured stderr pipe open after
	// the helper exits; release must still finish and join the waiter
	cmd.WaitDelay = time.Second
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	done := make(chan struct{})
	var waitErr error
	go func() {
		waitErr = cmd.Wait()
		close(done)
	}()
	t := time.NewTimer(settle)
	defer t.Stop()
	select {
	case <-done:
	case <-t.C:
	}
	// Both may be ready after a scheduling delay; a known exit always
	// wins over the timer's suggestion that startup succeeded
	select {
	case <-done:
		return nil, fmt.Errorf("the helper quit as soon as it started (%s)%s", ending(waitErr), why(said.String()))
	default:
	}
	released := make(chan struct{})
	observed := make(chan struct{})
	go func() {
		defer close(observed)
		<-done
		select {
		case <-released:
		default:
			log.Printf("awake: the helper that keeps the computer awake quit (%s)%s; the computer may sleep", ending(waitErr), why(said.String()))
		}
	}()
	return func() {
		close(released)
		_ = kill()
		// The observer reads the ending and stderr too, so release joins it
		// as well as the process waiter before its caller can move on
		<-observed
	}, nil
}

func ending(err error) string {
	if err == nil {
		return "exit status 0"
	}
	return err.Error()
}

func why(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if len(s) > sayMax {
		s = s[:sayMax]
	}
	return ": " + s
}
