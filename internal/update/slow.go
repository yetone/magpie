package update

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/yetone/magpie/internal/source"
)

var errFasterRoute = errors.New("the other download route was faster")

// slowBody gives a large download that keeps trickling past the stall
// timer one chance to resume elsewhere. Keep the first response open
// while sampling so even an unreachable alternative costs only 1.25s.
type slowBody struct {
	io.Reader
	ctx        context.Context
	idle       *time.Timer
	url        string
	size, done int64
	start      time.Time
	window     int64
}

func (b *slowBody) Read(p []byte) (int, error) {
	n, err := b.Reader.Read(p)
	if n > 0 && b.idle != nil {
		// Reset the stall timer as soon as bytes arrive so a slow read
		// followed by the 1.25s alternate probe never trips stallAfter.
		b.idle.Reset(stallAfter)
	}
	if err != nil || b.url == "" {
		return n, err
	}
	b.done += int64(n)
	b.window += int64(n)
	elapsed := time.Since(b.start)
	if elapsed < 15*time.Second || b.size-b.done < 4<<20 {
		return n, nil
	}
	slow := float64(b.window)/elapsed.Seconds() < 100*1024
	b.start, b.window = time.Now(), 0
	if slow {
		faster := b.faster()
		b.url = ""
		if b.ctx.Err() != nil {
			return n, b.ctx.Err()
		}
		if faster {
			return n, errFasterRoute
		}
	}
	return n, nil
}

// A complete 256 KiB range in 1.25s (including redirects) beats twice
// the threshold. Never append sample data. The ordinary resume request
// and whole-file checksum remain the only path to installation.
func (b *slowBody) faster() bool {
	const sample = 256 << 10
	ctx, cancel := context.WithTimeout(b.ctx, 1250*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, b.url, nil)
	if err != nil {
		return false
	}
	end := b.done + sample - 1
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", b.done, end))
	res, err := source.Do(fileClient(), req)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusPartialContent || res.Header.Get("Content-Range") != fmt.Sprintf("bytes %d-%d/%d", b.done, end, b.size) {
		return false
	}
	_, err = io.CopyN(io.Discard, res.Body, sample)
	return err == nil && ctx.Err() == nil
}
