package gateway

import (
	"bytes"
	"compress/lzw"
	"encoding/base64"
	"encoding/binary"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// wideGIF is a GIF of side×side pixels, all of one colour, with that many
// frames as large as it and its trailer. With no frames it has one, whose
// data ends at once.
func wideGIF(t *testing.T, side, frames int) []byte {
	t.Helper()
	size := binary.LittleEndian.AppendUint16(nil, uint16(side))
	size = append(size, size...)
	b := append([]byte("GIF89a"), size...)
	b = append(b, 0x80, 0, 0) // two colours for all of it
	b = append(b, 0, 0, 0, 255, 255, 255)
	pic := append(append([]byte{0x2C, 0, 0, 0, 0}, size...), 0, 2)
	if frames == 0 {
		return append(append(b, pic...), 0, 0x3B)
	}
	var data bytes.Buffer
	w := lzw.NewWriter(&data, lzw.LSB, 2)
	row := make([]byte, side)
	for range side {
		if _, err := w.Write(row); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	for data.Len() > 0 {
		n := data.Next(255)
		pic = append(append(pic, byte(len(n))), n...)
	}
	pic = append(pic, 0)
	return append(append(b, bytes.Repeat(pic, frames)...), 0x3B)
}

// takenBy is how many bytes f takes on the heap in all, given back or not.
func takenBy(f func()) uint64 {
	var a, b runtime.MemStats
	runtime.ReadMemStats(&a)
	f()
	runtime.ReadMemStats(&b)
	return b.TotalAlloc - a.TotalAlloc
}

// TestGIFsEndIsFoundWithoutItsPixels: whether a GIF is whole is told from
// its blocks. Decoded to find out, 20 frames of 16 million pixels each in a
// request of 300 KB were held at once.
func TestGIFsEndIsFoundWithoutItsPixels(t *testing.T) {
	whole := wideGIF(t, 4096, 20)
	b64 := base64.StdEncoding.EncodeToString
	f := &fake{t: t, reply: sse(`data: {"type":"message_start","message":{"id":"m","model":"m1","usage":{"input_tokens":1}}}`,
		`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":1}}`, `data: {"type":"message_stop"}`)}
	setup(t, provider.Anthropic, f)
	for _, c := range []struct {
		name   string
		gif    []byte
		broken bool
	}{
		{"cut after its last frame", whole[:len(whole)-1], true},
		{"cut in a frame", whole[:len(whole)/2], true},
		{"whole, with bytes after its end", append(whole[:len(whole):len(whole)], 0, 0), false},
	} {
		t.Run(c.name, func(t *testing.T) {
			data := b64(c.gif)
			took := takenBy(func() {
				code, _ := post(t, "/v1/messages", `{"model":"fake/m1","max_tokens":9,"messages":[{"role":"user","content":[`+
					`{"type":"image","source":{"type":"base64","media_type":"image/gif","data":"`+data+`"}},{"type":"text","text":"what is it"}]}]}`)
				if code != 200 {
					t.Fatalf("answered %d", code)
				}
			})
			if took > 64<<20 {
				t.Errorf("a request of %d KB took %d MB", len(data)>>10, took>>20)
			}
			if text, pic := bytes.Contains(f.got, []byte(imageUnreadable)), bytes.Contains(f.got, []byte(data)); text != c.broken || pic == c.broken {
				t.Errorf("sent as text %v, as it came %v; broken %v", text, pic, c.broken)
			}
		})
	}
}

// TestImagesMadePNGsForGeminiAreBounded: an image Gemini doesn't read is
// decoded only as far as its request's images have room.
func TestImagesMadePNGsForGeminiAreBounded(t *testing.T) {
	ask := func(gifs ...[]byte) (made, left int, took uint64) {
		r := &Request{Messages: []Message{{Role: "user"}}}
		for _, g := range gifs {
			r.Messages[0].Parts = append(r.Messages[0].Parts, Part{Kind: Image, MediaType: "image/gif", Data: base64.StdEncoding.EncodeToString(g)})
		}
		var body string
		took = takenBy(func() { body = string(buildCodeAssist(r, "gemini-4-carbon", "gemini")) })
		return strings.Count(body, `"mimeType":"image/png"`), strings.Count(body, "image of type image/gif was left out"), took
	}
	small := wideGIF(t, 200, 1)
	if made, left, _ := ask(small, small, small); made != 3 || left != 0 {
		t.Errorf("of three small GIFs %d went as PNGs, %d were left out", made, left)
	}
	if made, left, took := ask(wideGIF(t, 65535, 0)); made != 0 || left != 1 || took > 64<<20 {
		t.Errorf("a GIF that says it is 65535 pixels each way took %d MB; %d made, %d left out", took>>20, made, left)
	}
	wide := wideGIF(t, 8192, 1)
	if len(wide) > 50<<10 {
		t.Fatalf("the wide GIF is %d bytes", len(wide))
	}
	if made, left, _ := ask(wide, wide, wide); made != 2 || left != 1 {
		t.Errorf("of three GIFs of 8192×8192 %d went as PNGs, %d were left out", made, left)
	}
}
