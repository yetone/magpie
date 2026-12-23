//go:build !windows

package bridge

import (
	"encoding/binary"
	"net/netip"
	"slices"
	"syscall"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/skydive/relay"
)

func cpu() time.Duration {
	var u syscall.Rusage
	_ = syscall.Getrusage(syscall.RUSAGE_SELF, &u)
	return time.Duration(u.Utime.Nano() + u.Stime.Nano())
}

// BenchmarkSession is what a session feels of what is between its ends:
// how long a packet of the screen, 30 pictures a second and 8 Mbit/s of
// them, and an event take from one end to the other, with nothing between,
// with a relay that can't read them and with a Bridge. cpu-ms/s is of both
// ends and all between: what is over "direct" is what the way costs.
func BenchmarkSession(b *testing.B) {
	ways := []struct {
		name string
		h    func(b *testing.B) how
	}{
		{"direct", func(*testing.B) how {
			return how{through: func(_ testing.TB, offer string, answer func(string) string) string { return answer(offer) }}
		}},
		{"relay", func(b *testing.B) how {
			return how{through: func(t testing.TB, offer string, answer func(string) string) string {
				back, r, err := relay.Open(answer(offer), relay.Options{At: []netip.Addr{here}, From: func(_, _ netip.Addr) bool { return true }})
				if err != nil {
					t.Fatal(err)
				}
				b.Cleanup(r.Close)
				return back
			}}
		}},
		{"bridge", func(*testing.B) how {
			return how{o: Options{Message: func(m Message) (on, back []byte) { return m.Data, nil }}}
		}},
	}
	for _, over := range []string{"udp", "tcp"} {
		for _, w := range ways {
			if over == "tcp" && w.name == "direct" {
				continue // the client has UDP alone
			}
			b.Run(over+"/"+w.name, func(b *testing.B) {
				var frames, events, opened []time.Duration
				var used, spent time.Duration
				for range b.N {
					h := w.h(b)
					if over == "tcp" {
						h.far = overTCP(b)
					}
					began := time.Now()
					s := start(b, h)
					opened = append(opened, time.Since(began))
					s.media(b)
					f, e, c, d := s.measure(b)
					frames, events, used, spent = append(frames, f...), append(events, e...), used+c, spent+d
				}
				at := func(ds []time.Duration, p float64) float64 {
					slices.Sort(ds)
					return float64(ds[int(float64(len(ds)-1)*p)].Microseconds())
				}
				b.ReportMetric(0, "ns/op")
				b.ReportMetric(at(frames, .5), "pic-p50-µs")
				b.ReportMetric(at(frames, .99), "pic-p99-µs")
				b.ReportMetric(at(events, .5), "event-p50-µs")
				b.ReportMetric(at(events, .99), "event-p99-µs")
				b.ReportMetric(at(opened, .5)/1000, "open-ms")
				b.ReportMetric(float64(used.Milliseconds())/spent.Seconds(), "cpu-ms/s")
				b.ReportMetric(float64(len(frames))/spent.Seconds(), "packets/s")
			})
		}
	}
}

// measure has the client send its screen for a while, and ChatGPT an event
// with every other picture.
func (s *session) measure(t testing.TB) (frames, events []time.Duration, used, spent time.Duration) {
	const pictures, packets, size = 120, 28, 1180
	zero := time.Now()
	stamp := func(p []byte) { binary.BigEndian.PutUint64(p, uint64(time.Since(zero))) }
	since := func(p []byte) time.Duration { return time.Since(zero) - time.Duration(binary.BigEndian.Uint64(p)) }
	for len(s.seen) > 0 {
		<-s.seen
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		quiet := time.NewTimer(time.Second)
		for len(frames) < pictures*packets {
			select {
			case p := <-s.seen:
				if len(p) == size {
					frames = append(frames, since(p))
				}
				quiet.Reset(time.Second)
			case <-quiet.C:
				return
			}
		}
	}()
	told := make(chan struct{})
	go func() {
		defer close(told)
		for len(events) < pictures/2 {
			select {
			case m := <-s.atClient:
				events = append(events, since(m.Data))
			case <-time.After(5 * time.Second):
				return
			}
		}
	}()
	cpu0 := cpu()
	n := uint16(5000)
	next := time.Now()
	for i := range pictures {
		for range packets {
			p := make([]byte, size)
			stamp(p)
			n++
			if err := s.screen.WriteRTP(picture(n, p)); err != nil {
				t.Fatal(err)
			}
		}
		if i%2 == 0 {
			p := make([]byte, 400)
			stamp(p)
			if err := s.down.Send(p); err != nil {
				t.Fatal(err)
			}
		}
		next = next.Add(time.Second / 30)
		time.Sleep(time.Until(next))
	}
	used, spent = cpu()-cpu0, time.Since(zero)
	<-done
	<-told
	if len(frames) < pictures*packets*99/100 || len(events) < pictures/2 {
		t.Fatalf("lost some: %d of %d packets, %d of %d events", len(frames), pictures*packets, len(events), pictures/2)
	}
	return frames, events, used, spent
}
