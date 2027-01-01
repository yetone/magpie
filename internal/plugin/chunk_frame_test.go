package plugin

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// TestChunkFrameReadsWithoutJSON: a chunk frame as host.js writes it
// (JSON.stringify({id, event: "chunk", data}), which chunkLine joins by
// hand) is read without encoding/json, and reads the same as through it.
// Any line of another shape goes through encoding/json as before.
func TestChunkFrameReadsWithoutJSON(t *testing.T) {
	raw := make([]byte, 70<<10)
	for i := range raw {
		raw[i] = byte(i * 31)
	}
	for _, tc := range []struct {
		id   int64
		data string
	}{
		{1, base64.StdEncoding.EncodeToString(raw)},
		{987654321, base64.StdEncoding.EncodeToString([]byte("data: {}\n\n"))},
		{42, "AA=="},
	} {
		b, err := json.Marshal(struct {
			ID    int64  `json:"id"`
			Event string `json:"event"`
			Data  string `json:"data"`
		}{tc.id, "chunk", tc.data})
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range []string{string(b) + "\n", string(b), string(b) + "\r\n"} {
			got, ok := chunkFrame([]byte(line))
			if !ok {
				t.Fatalf("a chunk frame as host.js writes it (%.60q…) went through encoding/json", line)
			}
			var want message
			if err := json.Unmarshal([]byte(line), &want); err != nil {
				t.Fatal(err)
			}
			back, err := base64.StdEncoding.DecodeString(want.Data)
			if err != nil {
				t.Fatal(err)
			}
			if got.ID != want.ID || got.Event != want.Event || got.Data != "" || !bytes.Equal(got.raw, back) {
				t.Fatalf("read as id %d %q %d bytes, encoding/json reads id %d %q %d bytes", got.ID, got.Event, len(got.raw), want.ID, want.Event, len(back))
			}
		}
	}
	for _, line := range []string{
		`{"id":1,"event":"head","status":200,"headers":{}}`,
		`{"id":1,"result":null}`,
		`{"id":1,"event":"chunk","data":"QU` + "\\" + `/A"}`, // an escape: JSON reads it otherwise
		`{"id":1,"event":"chunk","data":"QUFB\"}`,
		`{"id":-1,"event":"chunk","data":"QUFB"}`,
		`{"id":1e3,"event":"chunk","data":"QUFB"}`,
		`{"id":1,"event":"chunk","data":"QUFB","x":"y"}`,
		`{"id":1,"event":"chunk","data":"QUFB"} `,
		`{"id":1,"event":"chunk","data":"` + strings.Repeat("A", 8) + `"}x`,
		`{"id":12345678901234567890,"event":"chunk","data":"QUFB"}`,
		`{"event":"chunk","id":1,"data":"QUFB"}`,
		`{"id":1,"event":"chunk","data":"QUF!"}`, // not base64: push refuses it
		`{"id":1,"event":"chunk","data":"QUFB="}`,
	} {
		if m, ok := chunkFrame([]byte(line)); ok {
			t.Fatalf("%s read as a chunk frame %+v, want it left to encoding/json", line, m)
		}
	}
}

// TestReadBufHoldsAFrame: the reader on a host's stdout holds host.js's
// largest chunk line whole, so a stream's frames are each one ReadSlice,
// and a line longer than the buffer still reads whole through readLine.
func TestReadBufHoldsAFrame(t *testing.T) {
	m := regexp.MustCompile(`const MAX_FRAME = (\d+) << (\d+)`).FindSubmatch(hostJS)
	if m == nil {
		t.Fatal("host.js has no MAX_FRAME")
	}
	n, _ := strconv.Atoi(string(m[1]))
	sh, _ := strconv.Atoi(string(m[2]))
	line := `{"id":999999999999999999,"event":"chunk","data":"` +
		base64.StdEncoding.EncodeToString(make([]byte, n<<sh)) + "\"}\n"
	if len(line) > readBuf {
		t.Fatalf("a %d-byte frame's line is %d bytes, over readBuf %d", n<<sh, len(line), readBuf)
	}
	long := strings.Repeat("x", 3*readBuf+7) + "\n"
	r := bufio.NewReaderSize(strings.NewReader(line+long), readBuf)
	for _, want := range []string{line, long} {
		got, err := readLine(r, maxWireLine)
		if err != nil || string(got) != want {
			t.Fatalf("readLine = %d bytes, %v; want %d", len(got), err, len(want))
		}
	}
}

// TestChunkFrameAllocatesItsBytesOnly: a reply's frame read off the wire
// is decoded into a buffer of the smallest class that holds it, and once
// a buffer of that class has been given back it allocates nothing: the
// line is the reader's own buffer, its base64 is never copied out, and
// the buffer is the last frame's. What push queues holds no base64
// beside the bytes.
func TestChunkFrameAllocatesItsBytesOnly(t *testing.T) {
	if raceOn {
		t.Skip("the race detector allocates on its own, and its sync.Pool drops at random")
	}
	for _, tc := range []struct{ n, class int }{{64 << 10, 64 << 10}, {64<<10 - 1, 64 << 10}, {64<<10 - 2, 64 << 10}, {1, 512}, {512, 512}, {513, 1024}, {300, 512}} {
		raw := make([]byte, tc.n)
		for i := range raw {
			raw[i] = byte(i * 7)
		}
		line := []byte(`{"id":7,"event":"chunk","data":"` + base64.StdEncoding.EncodeToString(raw) + "\"}\n")
		src := bytes.NewReader(line)
		r := bufio.NewReaderSize(src, readBuf)
		bad := ""
		read := func() {
			src.Reset(line)
			r.Reset(src)
			got, err := readLine(r, maxWireLine)
			if err != nil {
				t.Fatal(err)
			}
			m, _ := chunkFrame(got)
			if !bytes.Equal(m.raw, raw) || cap(m.raw) != tc.class || m.kept == nil {
				bad = fmt.Sprintf("%d bytes read into %d", len(m.raw), cap(m.raw))
			}
			freeFrameBuf(m.kept)
		}
		read() // the class's first buffer
		if a := testenv.AllocsPerRun(20, read); a != 0 || bad != "" {
			t.Fatalf("a %d-byte frame: %.0f allocations, %s; want none, its bytes in %d", tc.n, a, bad, tc.class)
		}
	}
	h := &host{calls: map[int64]*call{}}
	c := &call{h: h, state: callActive}
	if !c.push(message{Event: "chunk", Data: base64.StdEncoding.EncodeToString([]byte("reply"))}) {
		t.Fatal("a chunk was refused")
	}
	if q := c.queue[c.qhead]; q.Data != "" || string(q.raw) != "reply" {
		t.Fatalf("queued %q beside %q", q.Data, q.raw)
	}
}

// TestFrameDispatchAllocatesNothing: a chunk frame handed to its call and
// taken by the reader allocates nothing of its own. dispatch held the
// whole message on the heap for every frame (an answer's &m, and the
// host events' closures, shared its parameter), and a queue read empty
// was dropped and made again for the next frame.
func TestFrameDispatchAllocatesNothing(t *testing.T) {
	if raceOn {
		t.Skip("the race detector allocates")
	}
	f := newFakeHost(t)
	id, c := f.begin(t, true)
	frame := message{ID: id, Event: "chunk", raw: []byte("a stream's event")}
	f.host.dispatch(frame) // the queue's array, made once
	if _, ok := c.pop(); !ok {
		t.Fatal("the frame was not queued")
	}
	// 202 frames of this size are inside the call's window: no credit is
	// given, so the control loop the credit would wake allocates nothing
	a := testenv.AllocsPerRun(200, func() {
		f.host.dispatch(frame)
		if _, ok := c.pop(); !ok {
			t.Fatal("the frame was not queued")
		}
	})
	if a != 0 {
		t.Fatalf("a frame dispatched and popped: %.1f allocations, want 0", a)
	}
}

// TestCreditLineIsWhatMarshalWrote: a credit's line is the bytes
// json.Marshal wrote of it, in one allocation.
func TestCreditLineIsWhatMarshalWrote(t *testing.T) {
	for _, c := range []struct {
		id int64
		n  int
	}{{1, 1}, {7, streamWindow / 4}, {1<<53 + 1, 1 << 40}, {math.MaxInt64, math.MaxInt}, {-3, 0}} {
		want, err := json.Marshal(map[string]any{"method": "credit", "params": map[string]any{"id": c.id, "n": c.n}})
		if err != nil {
			t.Fatal(err)
		}
		want = append(want, '\n')
		if got := creditLine(c.id, c.n); !bytes.Equal(got, want) {
			t.Fatalf("creditLine(%d, %d) = %q, want %q", c.id, c.n, got, want)
		}
	}
	if raceOn {
		return
	}
	if a := testenv.AllocsPerRun(100, func() { _ = creditLine(math.MaxInt64, math.MaxInt) }); a != 1 {
		t.Fatalf("creditLine: %.1f allocations, want 1", a)
	}
}

// TestFrameBuffersAreNeverShared: two streams read at once, a few bytes
// at a time, each get their own bytes back whole, while their frames'
// buffers are given back and taken again under them: a buffer goes back
// only once its body has copied every byte out.
func TestFrameBuffersAreNeverShared(t *testing.T) {
	f := newFakeHost(t)
	type stream struct {
		id        int64
		b         *body
		want, got []byte
	}
	var ss [2]*stream
	for i := range ss {
		id, c := f.begin(t, true)
		ss[i] = &stream{id: id, b: &body{h: f.host, id: id, c: c, ctx: context.Background(), closed: make(chan struct{})}}
	}
	p := make([]byte, 37)
	read := func(s *stream) bool {
		n, err := s.b.Read(p)
		s.got = append(s.got, p[:n]...)
		if err == io.EOF {
			return false
		}
		if err != nil {
			t.Fatal(err)
		}
		return true
	}
	for k := range 60 {
		for i, s := range ss {
			frame := bytes.Repeat([]byte{byte('a' + i*13 + k%13)}, 300+k*37%700)
			frame[0] = byte(k) // a frame's own first byte, so a stale buffer shows
			s.want = append(s.want, frame...)
			fmt.Fprintf(f.pw, `{"id":%d,"event":"chunk","data":"%s"}`+"\n", s.id, base64.StdEncoding.EncodeToString(frame))
		}
		read(ss[k%2])
		read(ss[(k+1)%2])
	}
	for _, s := range ss {
		fmt.Fprintf(f.pw, `{"id":%d,"result":null}`+"\n", s.id)
	}
	for _, s := range ss {
		for read(s) {
		}
		if !bytes.Equal(s.got, s.want) {
			i := 0
			for i < min(len(s.got), len(s.want)) && s.got[i] == s.want[i] {
				i++
			}
			t.Fatalf("stream %d: read %d bytes, want %d; first differs at %d", s.id, len(s.got), len(s.want), i)
		}
	}
}
