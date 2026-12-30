package gateway

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"encoding/binary"
	"hash/crc32"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// lineOfPixels is a grey PNG w pixels wide and h tall, all of them black:
// written by hand, since one of a hundred million pixels is a hundred KB.
func lineOfPixels(t *testing.T, w, h int) []byte {
	t.Helper()
	var out bytes.Buffer
	out.WriteString("\x89PNG\r\n\x1a\n")
	chunk := func(name string, b []byte) {
		binary.Write(&out, binary.BigEndian, uint32(len(b)))
		sum := crc32.NewIEEE()
		both := io.MultiWriter(&out, sum)
		io.WriteString(both, name)
		both.Write(b)
		binary.Write(&out, binary.BigEndian, sum.Sum32())
	}
	head := binary.BigEndian.AppendUint32(nil, uint32(w))
	head = binary.BigEndian.AppendUint32(head, uint32(h))
	chunk("IHDR", append(head, 8, 0, 0, 0, 0)) // 8 bits, grey
	var data bytes.Buffer
	z := zlib.NewWriter(&data)
	row, some := w+1, make([]byte, 1<<20) // each row led by its filter's byte
	for left := row * h; left > 0; {
		n := min(left, len(some))
		if _, err := z.Write(some[:n]); err != nil {
			t.Fatal(err)
		}
		left -= n
	}
	z.Close()
	chunk("IDAT", data.Bytes())
	chunk("IEND", nil)
	return out.Bytes()
}

// A picture one pixel tall and as wide as its count of pixels allows goes
// as it came: scaled, each column of it takes four bytes of its row and
// eight of what it weighs, so a hundred KB held well over a gigabyte.
func TestLineOfPixelsIsNotScaled(t *testing.T) {
	if inOwnProcess(t) {
		return
	}
	const long = 100_000_000
	const most = 64 << 20
	for _, side := range []struct {
		name string
		w, h int
	}{{"wide", long, 1}, {"tall", 1, long}} {
		raw := lineOfPixels(t, side.w, side.h)
		b64 := base64.StdEncoding.EncodeToString(raw)
		for _, by := range []struct {
			name string
			fit  func() bool // whether it was made another
		}{
			{"Codex", func() bool { return codexImageRefit(b64, imageLimits{2048, 2500}).data != nil }},
			{"Claude Code", func() bool { return claudeImageRefit(b64).data != nil }},
			{"any other", func() bool { return shrinkRefit(b64, imageLimits{side: 1568, patches: -1}).data != nil }},
			{"the group's judge", func() bool { return classifyThumbOf(b64).data != nil }},
			{"Cloudflare", func() bool {
				_, err := cloudflareRef(picture{Mime: "image/png", Data: raw})
				return err == nil
			}},
		} {
			made := false
			if held := mostHeld(func() { made = by.fit() }); held > most || made {
				t.Errorf("%s, for %s: a picture of %d KB held %d MB, made another: %v", side.name, by.name, len(raw)>>10, held>>20, made)
			}
		}
	}
}

// The same through the gateway: it reaches the vendor as it came.
func TestLineOfPixelsAskedOfCodex(t *testing.T) {
	if inOwnProcess(t) {
		return
	}
	codexSignedIn(t, "spare@example.com")
	freshFitted(t, fittedBudget)
	url := "data:image/png;base64," + base64.StdEncoding.EncodeToString(lineOfPixels(t, 100_000_000, 1))
	var got []byte
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, _ = io.ReadAll(r.Body)
		io.WriteString(w, sse(
			`data: {"type":"response.created","response":{"id":"r1","model":"gpt-5.5"}}`,
			`data: {"type":"response.output_text.delta","delta":"a line"}`,
			`data: {"type":"response.completed","response":{"id":"r1","usage":{"input_tokens":7,"output_tokens":2}}}`))
	}))
	t.Cleanup(up.Close)
	was := provider.CodexBase
	provider.CodexBase = up.URL + "/backend-api/codex"
	t.Cleanup(func() { provider.CodexBase = was })

	body := strings.Replace(string(responsesWith(map[string]any{"type": "input_image", "image_url": url})),
		`"model":"gpt-5.5"`, `"model":"codex/gpt-5.5"`, 1)
	rec := httptest.NewRecorder()
	held := mostHeld(func() {
		New().Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/responses", strings.NewReader(body)))
	})
	if rec.Code != 200 || held > 128<<20 {
		t.Errorf("a request of %d KB: %d, held %d MB", len(body)>>10, rec.Code, held>>20)
	}
	if !bytes.Contains(got, []byte(url)) {
		t.Errorf("the picture didn't go as it came: %.200s", got)
	}
}

// A picture as long as any camera or screen makes one is still scaled.
func TestLongPictureIsStillScaled(t *testing.T) {
	b64 := base64.StdEncoding.EncodeToString(lineOfPixels(t, 1000, 60_000))
	if e := codexImageRefit(b64, imageLimits{2048, 2500}); e.data == nil {
		t.Error("a screenshot of a long page went as it came")
	}
}
