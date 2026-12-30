package gateway

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image"
	"image/png"
	"net/http/httptest"
	"strings"
	"testing"
)

// flatPicture is a grey PNG of one colour, w by h.
func flatPicture(t *testing.T, w, h int) string {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(b.Bytes())
}

// saidToBe is that picture with a header that says it is w by h.
func saidToBe(t *testing.T, w, h int) string {
	t.Helper()
	b, err := base64.StdEncoding.DecodeString(flatPicture(t, 8, 8))
	if err != nil {
		t.Fatal(err)
	}
	// signature, then the header's length, name, 13 bytes and checksum
	binary.BigEndian.PutUint32(b[16:], uint32(w))
	binary.BigEndian.PutUint32(b[20:], uint32(h))
	binary.BigEndian.PutUint32(b[29:], crc32.ChecksumIEEE(b[12:29]))
	return base64.StdEncoding.EncodeToString(b)
}

// The picture an extension answers with is measured before it is decoded or
// scaled: one of a few bytes that says it is 24,000 pixels each way, or that
// is a strip no window has the shape of, isn't made into pixels, for an
// action's picture or for a recording's frame.
func TestBrowserPicturesAreMeasured(t *testing.T) {
	if inOwnProcess(t) {
		return
	}
	fresh(t)
	s := New()
	srv := httptest.NewServer(lanGuard(s.Handler()))
	t.Cleanup(srv.Close)
	var picture string
	fakeExtension(t, srv.URL, func(id, session, tool string, args map[string]any) any {
		if tool == "browser_screenshot" {
			return map[string]any{"content": []any{map[string]any{"type": "image", "data": picture, "mimeType": "image/png"}}}
		}
		return map[string]any{"content": []any{map[string]any{"type": "text", "text": "done"}}}
	})
	browserConnected(t, s)
	call, ok := browserCaller(t, srv, "measured")
	for _, c := range []struct {
		what   string
		of     string
		frames string
	}{
		{"a window's", flatPicture(t, 1200, 900), "Recorded 1 frames"},
		{"a narrow window's", flatPicture(t, 300, 2000), "Recorded 1 frames"},
		{"one said to be 24,000 by 24,000", saidToBe(t, 24000, 24000), "no frames"},
		{"a strip of 8 by 480", flatPicture(t, 8, 480), "no frames"},
	} {
		picture = c.of
		ok("browser", map[string]any{"action": "record_start"}, "Recording")
		held := mostHeld(func() {
			ok("browser", map[string]any{"action": "back", "screenshot": true}, "done")
		})
		if held > 64<<20 {
			t.Errorf("%s picture: %d MB held", c.what, held>>20)
		}
		if got := fmt.Sprint(call("browser", map[string]any{"action": "record_stop"}).Result); !strings.Contains(got, c.frames) {
			t.Errorf("%s picture: %.200s, want %q", c.what, got, c.frames)
		}
	}
}

// What recordings nobody stops keep is bounded: the frames of one owner's
// together, however many sessions it names, and how many it has going.
// Another key's, and this computer's, are not in its way.
func TestBrowserRecordingsAreBounded(t *testing.T) {
	var rs browserRecs
	frame := make([]byte, 4<<20)
	rs.start("mine")
	for i := range 6 {
		session := fmt.Sprintf("key:k1/%d", i)
		rs.start(session)
		for range 40 {
			rs.add(session, frame)
		}
	}
	rs.add("mine", frame)
	rs.start("key:k2/a")
	rs.add("key:k2/a", frame)
	kept, full := 0, 0
	for i := range 6 {
		r := rs.stop(fmt.Sprintf("key:k1/%d", i))
		kept += len(r.frames)
		if r.full {
			full++
		}
	}
	if kept < 40 || kept > 80 || full == 0 {
		t.Errorf("one key's recordings keep %d MB of frames, %d of 6 said to be full", kept*4, full)
	}
	for _, session := range []string{"mine", "key:k2/a"} {
		if r := rs.stop(session); len(r.frames) != 1 || r.full {
			t.Errorf("%s: %d frames, full %v", session, len(r.frames), r.full)
		}
	}

	rs.start("mine")
	for i := range 1000 {
		rs.start(fmt.Sprintf("key:k1/%d", i))
	}
	if !rs.on("mine") || !rs.on("key:k1/999") {
		t.Error("this computer's recording, or the key's last one, isn't going any more")
	}
	if n := len(rs.m); n > 200 {
		t.Errorf("%d recordings are going", n)
	}
}

// A page's tree is kept to tell what changed since: not one longer than
// any the extension cuts.
func TestBrowserTreeKeptIsBounded(t *testing.T) {
	page := func(lines int) string {
		return "Tab t1: A page — https://example.com/\n9 refs\n\n" + strings.Repeat("- link \"a page's line\" [ref=e1]\n", lines)
	}
	var b browserPages
	if b.see("s", page(10_000), true, true); b.get(seenKey("s", "1")) == nil {
		t.Error("a page of 10,000 lines isn't kept")
	}
	long := page(200_000)
	if got := b.see("long", long, true, true); got != long {
		t.Error("a long page isn't handed on as it came")
	}
	if b.get(seenKey("long", "1")) != nil {
		t.Errorf("a page of %d MB is kept", len(long)>>20)
	}
}
