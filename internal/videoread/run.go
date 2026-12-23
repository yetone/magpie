package videoread

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/proc"
)

// memoryEvery is how often a decoding process's memory is looked at.
var memoryEvery = 200 * time.Millisecond

// run runs one decoding process over s to its end and gives its stdout, up
// to most bytes. The process and all it started are killed when ctx ends or
// they hold more than memoryLimit.
func (s *source) run(ctx context.Context, most int64, name string, args ...string) ([]byte, error) {
	cmd := proc.CommandContext(ctx, name, args...)
	cmd.Dir = s.dir
	if s.inher {
		cmd.ExtraFiles = []*os.File{s.file} // descriptor 3
	}
	out, errs := &capped{most: most}, &capped{most: 64 << 10}
	cmd.Stdout, cmd.Stderr = out, errs
	tree, err := proc.StartTree(cmd)
	if err != nil {
		return nil, err
	}
	ended, watched := make(chan struct{}), make(chan struct{})
	var over bool
	go func() {
		defer close(watched)
		tick := time.NewTicker(memoryEvery)
		defer tick.Stop()
		for {
			select {
			case <-ended:
				return
			case <-ctx.Done():
				tree.Kill()
				return
			case <-tick.C:
				if held, ok := tree.RSS(); ok && held > memoryLimit {
					over = true
					tree.Kill()
					return
				}
			}
		}
	}()
	err = tree.Wait()
	close(ended)
	<-watched
	switch {
	case ctx.Err() != nil:
		return nil, context.Cause(ctx)
	case over:
		return nil, fmt.Errorf("decoding needed more than %d MB of memory and was stopped", memoryLimit>>20)
	case out.over:
		return nil, errors.New("the decoder said more than was expected of it and was stopped")
	case err != nil:
		if said := lastLine(errs.b.String()); said != "" {
			err = errors.New(said)
		}
		return nil, err
	}
	return out.b.Bytes(), nil
}

// capped is a buffer that refuses what is over most, which ends a process
// writing to it. It embeds no bytes.Buffer, whose ReadFrom would have os/exec
// fill it past Write.
type capped struct {
	b    bytes.Buffer
	most int64
	over bool
}

func (c *capped) Write(b []byte) (int, error) {
	if int64(c.b.Len()+len(b)) > c.most {
		c.over = true
		return 0, io.ErrShortWrite
	}
	return c.b.Write(b)
}

func lastLine(s string) string {
	s = strings.TrimSpace(s)
	return strings.TrimSpace(s[strings.LastIndexByte(s, '\n')+1:])
}
