package sessions

import (
	"bytes"
	"encoding/binary"
	"encoding/gob"
	"fmt"
	"hash/crc32"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// gobShard is st's calls as a magpie before 0.1.5938 wrote them: frames
// of gob, each frame's header in front.
func gobShard(t *testing.T, st *callFile, frames int) []byte {
	t.Helper()
	var out []byte
	per := (len(st.Calls) + frames - 1) / frames
	for start := 0; start < len(st.Calls); start += per {
		frame := callFrame{State: diskCallState(st), Strings: []string{""}, More: start+per < len(st.Calls)}
		dict := map[string]uint32{"": 0}
		for i := start; i < min(start+per, len(st.Calls)); i++ {
			p := callPatch{Index: i, Call: st.Calls[i], Began: st.Began[st.Calls[i].Msg]}
			for j, field := range callText(&p.Call) {
				id, ok := dict[*field]
				if !ok {
					id = uint32(len(frame.Strings))
					dict[*field] = id
					frame.Strings = append(frame.Strings, *field)
				}
				p.Text[j] = id
				*field = ""
			}
			frame.Patches = append(frame.Patches, p)
		}
		var data bytes.Buffer
		if err := gob.NewEncoder(&data).Encode(frame); err != nil {
			t.Fatal(err)
		}
		var header [8]byte
		binary.LittleEndian.PutUint32(header[:4], uint32(data.Len()))
		binary.LittleEndian.PutUint32(header[4:], crc32.ChecksumIEEE(data.Bytes()))
		out = append(append(out, header[:]...), data.Bytes()...)
	}
	return out
}

// shardFrames says how many of b's frames are gob and how many binary.
func shardFrames(t *testing.T, b []byte) (gobs, bins int) {
	t.Helper()
	for len(b) >= 8 {
		size := int(binary.LittleEndian.Uint32(b))
		if hasBinMagic(b[8:8+size], binMagicCallFrame) {
			bins++
		} else {
			gobs++
		}
		b = b[8+size:]
	}
	return gobs, bins
}

func gobFixture(path string, n int) *callFile {
	st := &callFile{Path: path, Agent: "claude", Off: 77, Began: map[string]time.Time{}}
	for i := range n {
		msg := fmt.Sprint("msg", i)
		st.Calls = append(st.Calls, Call{Time: time.Unix(int64(i), 0), Agent: "claude", Session: "s", Model: fmt.Sprint("m", i%3), Msg: msg, Tokens: Tokens{Input: i, Output: 1}})
		st.Began[msg] = time.Unix(int64(i)-1, 0)
	}
	return st
}

// A shard an older magpie wrote in gob is written again in binary frames
// the first time it is read, with the same calls; one already binary is
// not written again, and a pack's gob frames are left in their pack.
func TestGobShardWrittenAgainInBinary(t *testing.T) {
	d := setupCalls(t)
	path := filepath.Join(d.claude, "projects", "p", "s.jsonl")
	const n = 600
	st := gobFixture(path, n)
	if err := os.MkdirAll(callCacheDir(), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(callCachePath(path), gobShard(t, st, 3), 0600); err != nil {
		t.Fatal(err)
	}
	check := func(what string) {
		t.Helper()
		got := loadKept(file{path: path, agent: "claude"})
		if got == nil || len(got.Calls) != n || got.Off != 77 {
			t.Fatalf("%s: not read back", what)
		}
		for i, c := range got.Calls {
			if c.Msg != fmt.Sprint("msg", i) || c.Model != fmt.Sprint("m", i%3) || c.Input != i || !c.Time.Equal(time.Unix(int64(i), 0)) || c.File != path {
				t.Fatalf("%s: call %d is %+v", what, i, c)
			}
			if !got.Began[c.Msg].Equal(time.Unix(int64(i)-1, 0)) || got.Msgs[c.Msg] != i {
				t.Fatalf("%s: message %d not read back", what, i)
			}
		}
	}
	shard := func() []byte {
		b, err := os.ReadFile(callCachePath(path))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	if g, b := shardFrames(t, shard()); g != 3 || b != 0 {
		t.Fatalf("fixture: %d gob frames, %d binary", g, b)
	}
	check("gob")
	written := shard()
	if g, b := shardFrames(t, written); g != 0 || b == 0 {
		t.Fatalf("read once: %d gob frames, %d binary", g, b)
	}
	check("written again")
	info, _ := os.Stat(callCachePath(path))
	time.Sleep(10 * time.Millisecond)
	check("binary")
	again, _ := os.Stat(callCachePath(path))
	if !os.SameFile(info, again) || !again.ModTime().Equal(info.ModTime()) || !bytes.Equal(shard(), written) {
		t.Fatal("a binary shard was written again")
	}

	// a pack an older magpie wrote, gob inside: read from the pack, and
	// no shard of its own made of it
	packed := filepath.Join(d.claude, "projects", "p", "packed.jsonl")
	pst := gobFixture(packed, 50)
	callPacks.Lock()
	packsFor(callCacheDir())
	r := &packRef{e: packEntry{Path: packed}, mem: gobShard(t, pst, 1)}
	callPacks.byPath[packed] = r
	callPacks.pending = append(callPacks.pending, r)
	callPacks.Unlock()
	flushCallPack()
	if got := loadKept(file{path: packed, agent: "claude"}); got == nil || len(got.Calls) != 50 || got.Calls[49].Input != 49 {
		t.Fatal("the packed calls not read back")
	}
	if _, err := os.Stat(callCachePath(packed)); err == nil {
		t.Fatal("a pack's gob frames were made a shard of their own")
	}
}
