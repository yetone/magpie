package turn

import (
	"bytes"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"
)

func noise(n int) []byte {
	r := rand.New(rand.NewPCG(1, 2))
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(r.Uint32())
	}
	return b
}

// A picture of any size arrives whole, in events the channel takes.
func TestStillParts(t *testing.T) {
	at := time.UnixMilli(1_800_000_000_123)
	for _, n := range []int{1, partBytes - 1, partBytes, partBytes + 1, 700_001} {
		in := Still{ID: "s1", Width: 1280, Height: 720, Type: StillType, At: at, Held: []string{"1", "shift"}, Data: noise(n)}
		evs := in.Events()
		var j Joiner
		var got *Still
		for i, e := range evs {
			if len(e) > 65536 {
				t.Fatalf("%d bytes: event %d has %d", n, i, len(e))
			}
			if got != nil {
				t.Fatalf("%d bytes: whole before its last part", n)
			}
			var err error
			if got, err = j.Add(e); err != nil {
				t.Fatal(err)
			}
		}
		if got == nil {
			t.Fatalf("%d bytes: never whole", n)
		}
		if !bytes.Equal(got.Data, in.Data) || got.ID != "s1" || got.Width != 1280 || got.Height != 720 || got.Type != StillType || got.At.UnixMilli() != at.UnixMilli() || !slices.Equal(got.Held, in.Held) {
			t.Errorf("%d bytes: got %d bytes, %+v", n, len(got.Data), got.At)
		}
	}
}

func TestStillRefused(t *testing.T) {
	evs := Still{ID: "s1", Code: Paused, Message: "held"}.Events()
	if len(evs) != 1 {
		t.Fatalf("%d events", len(evs))
	}
	var j Joiner
	got, err := j.Add(evs[0])
	if err != nil || got == nil || got.Code != Paused || got.Message != "held" || got.ID != "s1" {
		t.Errorf("%+v, %v", got, err)
	}
}

// Parts that don't belong together never make a picture.
func TestStillMixed(t *testing.T) {
	a := Still{ID: "a", Width: 8, Height: 8, Data: noise(2*partBytes + 5)}.Events()
	b := Still{ID: "b", Width: 8, Height: 8, Data: noise(2*partBytes + 5)}.Events()
	for name, evs := range map[string][][]byte{
		"a part lost":     {a[0], a[2]},
		"another's part":  {a[0], b[1], a[2]},
		"none to go with": {a[1]},
		"no size":         {[]byte(`{"type":"computer.still","still_id":"a","parts":1,"data":"AAAA"}`)},
		"too many parts":  {[]byte(`{"type":"computer.still","still_id":"a","parts":100000,"width":8,"height":8,"data":"AAAA"}`)},
		"nothing in it":   {[]byte(`{"type":"computer.still","still_id":"a","parts":1,"width":8,"height":8}`)},
		"another event":   {[]byte(`{"type":"session.close"}`)},
		"no JSON":         {[]byte(`{`)},
	} {
		var j Joiner
		failed := false
		for _, e := range evs {
			got, err := j.Add(e)
			if got != nil {
				t.Errorf("%s: a picture", name)
			}
			failed = failed || err != nil
		}
		if !failed {
			t.Errorf("%s: no error", name)
		}
	}
	// and the next one is whole again
	var j Joiner
	_, _ = j.Add(a[0])
	var got *Still
	for _, e := range b {
		got, _ = j.Add(e)
	}
	if got == nil || got.ID != "b" {
		t.Errorf("after a broken one: %+v", got)
	}
}

func TestRequest(t *testing.T) {
	in := Request{ID: "s7", Quiet: 150 * time.Millisecond, Most: 1500 * time.Millisecond}
	if got, err := ParseRequest(in.JSON()); err != nil || got != in {
		t.Errorf("%+v, %v", got, err)
	}
	got, err := ParseRequest([]byte(`{"type":"computer.still.request","still_id":"x","quiet_ms":9999999,"most_ms":9999999}`))
	if err != nil || got.Most != maxMost || got.Quiet != maxMost {
		t.Errorf("%+v, %v", got, err)
	}
	if got, err = ParseRequest([]byte(`{"type":"computer.still.request","still_id":"x","quiet_ms":-4,"most_ms":-4}`)); err != nil || got.Most != 0 || got.Quiet != 0 {
		t.Errorf("%+v, %v", got, err)
	}
	for _, bad := range []string{`{`, `{"type":"session.close","still_id":"x"}`, `{"type":"computer.still.request"}`, `{"type":"computer.still.request","still_id":"` + strings.Repeat("x", 200) + `"}`} {
		if _, err := ParseRequest([]byte(bad)); err == nil {
			t.Errorf("took %s", bad)
		}
	}
}

func TestFinished(t *testing.T) {
	if got := ParseFinished(Finished("e", `Done: "x" is typed`)); got != `Done: "x" is typed` {
		t.Errorf("%q", got)
	}
}

func TestByStills(t *testing.T) {
	for m, want := range map[string]bool{"": false, "sd-fast": false, "sd-ultrafast": false, "claude/opus": true, "codex/gpt-5.6": true} {
		if ByStills(m) != want {
			t.Errorf("%q: %v", m, !want)
		}
	}
}

func TestHears(t *testing.T) {
	const session = "v=0\r\na=sendrecv\r\n"
	const video = "m=video 9 UDP/TLS/RTP/SAVPF 96\r\na=recvonly\r\n"
	const audio = "m=audio 9 UDP/TLS/RTP/SAVPF 111\r\nc=IN IP4 0.0.0.0\r\n"
	for sdp, want := range map[string]bool{
		"":                               false,
		video:                            false,
		video + audio + "a=recvonly\r\n": true,
		video + audio + "a=sendrecv\r\n": true,
		video + audio:                    true, // both ways, when it says nothing
		video + audio + "a=inactive\r\n": false,
		video + audio + "a=sendonly\r\n": false,
		video + "m=audio 0 UDP/TLS/RTP/SAVPF 111\r\na=recvonly\r\n":                                false,
		audio + "a=inactive\r\n" + video:                                                           false,
		audio + "a=recvonly\r\nm=application 9 UDP/DTLS/SCTP webrtc-datachannel\r\na=inactive\r\n": true,
	} {
		if got := Hears(session + sdp); got != want {
			t.Errorf("%v for %q", got, sdp)
		}
	}
}

func TestPlain(t *testing.T) {
	for in, want := range map[string]string{
		"Done.":                      "Done.",
		"The largest tile is **4**.": "The largest tile is 4.",
		"最大的数字是**4**，共 **2** 个。":         "最大的数字是4，共 2 个。",
		"## Done\nSaved as `a_b.txt`.\n": "Done\nSaved as a_b.txt.",
		"2**8 is 256, 3**2 is 9":         "2**8 is 256, 3**2 is 9",
		"f(**kwargs)":                    "f(**kwargs)",
		"a ** b ** c":                    "a ** b ** c",
		"- one\n- two":                   "- one\n- two",
		"Number #3 is `":                 "Number #3 is `",
	} {
		if got := Plain(in); got != want {
			t.Errorf("%q is shown %q, not %q", in, got, want)
		}
	}
}
