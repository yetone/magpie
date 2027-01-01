package plugin

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"os/exec"
	"strconv"
	"sync/atomic"
	"testing"
)

// creditWire is the child's stdin as replyStreamHost's child reads it:
// each fetch frame's id, and the credit magpie gives back, counted.
type creditWire struct {
	fetch   chan int64
	credit  chan [2]int64 // a fetch's id, and the bytes given back
	credits atomic.Int64  // credit lines written
}

func (c *creditWire) Write(p []byte) (int, error) {
	var m struct {
		ID     int64  `json:"id"`
		Method string `json:"method"`
		Params struct {
			ID int64 `json:"id"`
			N  int   `json:"n"`
		} `json:"params"`
	}
	if bytes.Contains(p[:min(len(p), 64)], []byte(`"method":"fetch"`)) || bytes.Contains(p[:min(len(p), 64)], []byte(`"method":"credit"`)) {
		line, _, _ := bytes.Cut(p, []byte("\n")) // a fetch's body follows its line
		if json.Unmarshal(line, &m) == nil {
			switch m.Method {
			case "fetch":
				c.fetch <- m.ID
			case "credit":
				c.credits.Add(1)
				c.credit <- [2]int64{m.Params.ID, int64(m.Params.N)}
			}
		}
	}
	return len(p), nil
}

func (c *creditWire) Close() error { return nil }

// replyStreamHost makes the current host one whose child answers every
// fetch as host.js does: a head, then reply bytes in frames of frame
// bytes, each in base64 on a line of its own, as far ahead as the
// reader's credit lets it (host.js's gate), then the answer. The child
// writes each frame's line from one base64 made beforehand.
func replyStreamHost(tb testing.TB, frame, reply int) *creditWire {
	payload := bytes.Repeat([]byte("data: {\"type\":\"response.output_text.delta\",\"delta\":\"word\"}\n\n"), frame/32+1)[:frame]
	b64 := []byte(base64.StdEncoding.EncodeToString(payload))
	in := &creditWire{fetch: make(chan int64, 1), credit: make(chan [2]int64, 1<<16)}
	pr, pw := io.Pipe()
	hctx, hcancel := context.WithCancel(context.Background())
	h := &host{
		cmd: &exec.Cmd{}, in: in,
		calls:    map[int64]*call{},
		dead:     make(chan struct{}),
		slots:    make(chan struct{}, callLimit()),
		streams:  make(chan struct{}, streamLimit()),
		out:      make(chan writeReq, callLimit()),
		ctrl:     map[int64]*ctrl{},
		ctrlWake: make(chan struct{}, 1),
		ctx:      hctx,
		cancel:   hcancel,
	}
	go h.read(pr)
	go h.writerLoop()
	go h.ctrlLoop()
	tb.Cleanup(func() {
		_ = pw.CloseWithError(io.EOF)
		hcancel()
	})
	checkList()
	hostMu.Lock()
	prev, prevStale := current, hostStale.Swap(false)
	current = h
	hostMu.Unlock()
	tb.Cleanup(func() {
		hostMu.Lock()
		current = prev
		if prevStale {
			hostStale.Store(true)
		}
		hostMu.Unlock()
	})
	stop := make(chan struct{})
	tb.Cleanup(func() { close(stop) })
	go func() {
		line := make([]byte, 0, len(b64)+128)
		for {
			var id int64
			select {
			case <-stop:
				return
			case id = <-in.fetch:
			}
			for len(in.credit) > 0 {
				<-in.credit // the last reply's
			}
			line = append(line[:0], `{"id":`...)
			line = strconv.AppendInt(line, id, 10)
			line = append(line, `,"event":"head","status":200,"headers":{"content-type":"text/event-stream"}}`+"\n"...)
			_, _ = pw.Write(line)
			owed := 0
			for sent := 0; sent < reply; sent += frame {
				// host.js's gate: a frame goes while more than its
				// overhead of the window is left
				for owed+frame+frameOverhead > streamWindow {
					select {
					case <-stop:
						return
					case cr := <-in.credit:
						if cr[0] == id {
							owed -= int(cr[1])
						}
					}
				}
				line = append(line[:0], `{"id":`...)
				line = strconv.AppendInt(line, id, 10)
				line = append(line, `,"event":"chunk","data":"`...)
				line = append(line, b64...)
				line = append(line, "\"}\n"...)
				_, _ = pw.Write(line)
				owed += frame + frameOverhead
			}
			line = append(line[:0], `{"id":`...)
			line = strconv.AppendInt(line, id, 10)
			line = append(line, `,"result":null}`+"\n"...)
			_, _ = pw.Write(line)
		}
	}()
	return in
}

// readReply fetches one reply through the current host and reads it all.
func readReply(tb testing.TB, reply int) {
	res, err := Fetch(context.Background(), benchRequest([]byte(`{"model":"fake-1"}`)))
	if err != nil {
		tb.Fatal(err)
	}
	n, err := io.Copy(io.Discard, res.Body)
	res.Body.Close()
	if err != nil || n != int64(reply) {
		tb.Fatalf("read %d bytes, %v; want %d", n, err, reply)
	}
}

// BenchmarkFetchReplyStream is a long reply coming back from a plugin as
// host.js sends one: 4 MiB in 64 KiB frames, and a stream's events, 300
// bytes a frame. What is timed is magpie reading the lines, decoding
// them, queueing them, handing them to the reply's reader and giving the
// child its credit back; credits/op is the lines that took.
func BenchmarkFetchReplyStream(b *testing.B) {
	for _, tc := range []struct {
		name         string
		frame, reply int
	}{
		{"frames=64KiB", 64 << 10, 4 << 20},
		{"events=300B", 300, 3000 * 300},
	} {
		b.Run(tc.name, func(b *testing.B) {
			in := replyStreamHost(b, tc.frame, tc.reply)
			b.SetBytes(int64(tc.reply))
			b.ReportAllocs()
			start := in.credits.Load()
			for b.Loop() {
				readReply(b, tc.reply)
			}
			b.ReportMetric(float64(in.credits.Load()-start)/float64(b.N), "credits/op")
		})
	}
}

// TestReplyCreditsAQuarterWindow: a reader gives the child its credit back
// a quarter window at a time, not twice a frame; and a child that sends
// only as far as its credit lets it still gets a reply many windows long
// all the way through, in large frames and in small.
func TestReplyCreditsAQuarterWindow(t *testing.T) {
	for _, tc := range []struct {
		frame, reply int
	}{
		{64 << 10, 4 << 20},
		{300, 3000 * 300},
		{1, 600},
	} {
		in := replyStreamHost(t, tc.frame, tc.reply)
		readReply(t, tc.reply)
		frames := (tc.reply + tc.frame - 1) / tc.frame
		charged := tc.reply + frames*frameOverhead
		if got, most := in.credits.Load(), int64(charged/(streamWindow/4)); got > most {
			t.Fatalf("%d-byte frames: %d credit lines for %d frames, want at most %d", tc.frame, got, frames, most)
		}
	}
}
