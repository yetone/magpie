package plugin

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"os/exec"
	"strconv"
	"testing"
)

// creditWire is the child's stdin as BenchmarkFetchReplyStream's child
// reads it: each fetch frame's id, and the credit magpie gives back.
type creditWire struct {
	fetch  chan int64
	credit chan [2]int64 // a fetch's id, and the bytes given back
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
		if json.Unmarshal(bytes.TrimSuffix(p, []byte("\n")), &m) == nil {
			switch m.Method {
			case "fetch":
				c.fetch <- m.ID
			case "credit":
				c.credit <- [2]int64{m.Params.ID, int64(m.Params.N)}
			}
		}
	}
	return len(p), nil
}

func (c *creditWire) Close() error { return nil }

// BenchmarkFetchReplyStream is a long reply coming back from a plugin as
// host.js sends one: a head, then 64 KiB frames, each in base64 on a line
// of its own, as far ahead as the reader's credit lets it, then the
// answer. What is timed is magpie reading the lines, decoding them,
// queueing them and handing them to the reply's reader; the child writes
// each frame's line from one base64 made before the timer.
func BenchmarkFetchReplyStream(b *testing.B) {
	const frame = 64 << 10
	const reply = 4 << 20
	payload := bytes.Repeat([]byte("data: {\"type\":\"response.output_text.delta\",\"delta\":\"word\"}\n\n"), frame/32)[:frame]
	b64 := []byte(base64.StdEncoding.EncodeToString(payload))
	in := &creditWire{fetch: make(chan int64, 1), credit: make(chan [2]int64, 4096)}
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
	b.Cleanup(func() {
		_ = pw.CloseWithError(io.EOF)
		hcancel()
	})
	checkList()
	hostMu.Lock()
	prev, prevStale := current, hostStale.Swap(false)
	current = h
	hostMu.Unlock()
	b.Cleanup(func() {
		hostMu.Lock()
		current = prev
		if prevStale {
			hostStale.Store(true)
		}
		hostMu.Unlock()
	})
	stop := make(chan struct{})
	b.Cleanup(func() { close(stop) })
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
				for owed+frame+frameOverhead > streamWindow {
					if cr := <-in.credit; cr[0] == id {
						owed -= int(cr[1])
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
	b.SetBytes(reply)
	b.ReportAllocs()
	for b.Loop() {
		res, err := Fetch(context.Background(), benchRequest([]byte(`{"model":"fake-1"}`)))
		if err != nil {
			b.Fatal(err)
		}
		n, err := io.Copy(io.Discard, res.Body)
		res.Body.Close()
		if err != nil || n != reply {
			b.Fatalf("read %d bytes, %v; want %d", n, err, reply)
		}
	}
}
