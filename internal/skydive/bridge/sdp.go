package bridge

import (
	"cmp"
	"crypto"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/pion/dtls/v3/pkg/crypto/fingerprint"
)

// ErrShape is a description of a session that can't end here: one that
// doesn't put everything on a single transport, which is all a Bridge has
// for each end.
var ErrShape = errors.New("the session can't be opened by magpie")

func misshapen(why string) error { return fmt.Errorf("%w: %s", ErrShape, why) }

// party is what a description says of the transport of the one who wrote it.
type party struct {
	ufrag, pwd string
	hash       crypto.Hash
	print      string // the certificate's fingerprint, as fingerprint.Fingerprint writes one
	setup      string // active, passive or actpass
	init       []byte // how its SCTP begins, nil when it doesn't say (a=sctp-init)
}

// section is a part of a description: what comes before the first m= line,
// or one m= line and what is under it.
type section struct {
	lines []string // without their ends
	media string   // the m= line, "" for the first part
}

func sections(sdp string) (parts []section, end string) {
	end = "\r\n"
	if !strings.Contains(sdp, "\r\n") {
		end = "\n"
	}
	parts = []section{{}}
	for l := range strings.SplitSeq(sdp, "\n") {
		if l = strings.TrimRight(l, "\r"); l == "" {
			continue
		}
		if strings.HasPrefix(l, "m=") {
			parts = append(parts, section{media: l})
		}
		p := &parts[len(parts)-1]
		p.lines = append(p.lines, l)
	}
	return parts, end
}

// value is the value of the section's first attribute a=name:…
func (s section) value(name string) string {
	for _, l := range s.lines {
		if v, ok := strings.CutPrefix(l, "a="+name+":"); ok {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func (s section) has(name string) bool { return slices.Contains(s.lines, "a="+name) }

// refused is a section the answerer took none of.
func (s section) refused() bool {
	f := strings.Fields(s.media)
	return len(f) > 1 && f[1] == "0" && !s.has("bundle-only")
}

// describe reads the transport sdp's writer has. Every section must share
// it, and one must be the data channel.
func describe(sdp string) (party, error) {
	parts, _ := sections(sdp)
	top := parts[0]
	var bundle []string
	for _, l := range top.lines {
		if v, ok := strings.CutPrefix(l, "a=group:BUNDLE"); ok {
			bundle = append(bundle, strings.Fields(v)...)
		}
	}
	var p party
	var init []byte
	taken, data := 0, false
	for _, s := range parts[1:] {
		f := strings.Fields(s.media)
		if len(f) < 4 { // what, its port, over what, and as what
			return p, misshapen("one of its sections doesn't say what it is")
		}
		if s.refused() {
			continue
		}
		q := s.party(top)
		if taken++; taken == 1 {
			p = q
		}
		// what a section leaves out is as the first of its bundle says
		if cmp.Or(q.ufrag, p.ufrag) != p.ufrag || cmp.Or(q.pwd, p.pwd) != p.pwd || cmp.Or(q.setup, p.setup) != p.setup ||
			q.print != "" && (q.print != p.print || q.hash != p.hash) {
			return p, misshapen("its sections don't share one transport")
		}
		if f[0] == "m=application" {
			if data || !strings.Contains(s.media, "webrtc-datachannel") {
				return p, misshapen("its data channel isn't one magpie knows")
			}
			data = true
			init, _ = base64.StdEncoding.DecodeString(s.value("sctp-init"))
		} else if taken == 1 && !s.has("rtcp-mux") {
			return p, misshapen("its sound or picture has a transport of its own for RTCP")
		}
		if mid := s.value("mid"); mid != "" && len(parts) > 2 && !slices.Contains(bundle, mid) {
			return p, misshapen("its sections aren't bundled")
		}
	}
	switch {
	case !data:
		return p, misshapen("it has no data channel")
	case p.ufrag == "" || p.pwd == "":
		return p, misshapen("it has no ICE credentials")
	case p.print == "":
		return p, misshapen("it names no certificate magpie can check")
	}
	p.init = init
	return p, nil
}

// party is the transport the section names, or top for all of them.
func (s section) party(top section) party {
	of := func(name string) string {
		if v := s.value(name); v != "" {
			return v
		}
		return top.value(name)
	}
	p := party{ufrag: of("ice-ufrag"), pwd: of("ice-pwd"), setup: of("setup")}
	from := s
	if s.value("fingerprint") == "" {
		from = top
	}
	for _, l := range from.lines {
		v, ok := strings.CutPrefix(l, "a=fingerprint:")
		if !ok {
			continue
		}
		f := strings.Fields(v)
		if len(f) != 2 {
			continue
		}
		// one only the certificate's owner can match, not any there is
		if h, err := fingerprint.HashFromString(strings.ToLower(f[0])); err == nil && h != crypto.SHA1 && h != crypto.MD5 && h.Available() {
			p.hash, p.print = h, strings.ToLower(f[1])
			break
		}
	}
	return p
}

// retold is sdp with its writer's transport swapped for me, reached at
// cands (the candidates' values). Everything else a session is made of
// (codecs, payload types, streams, header extensions, which end starts
// DTLS) stays as it was written, so that what goes through needs no
// change either. An answer drops what its writer said of its own ICE. How
// the writer's SCTP begins is dropped too: me's stands there, if it has one.
func retold(sdp string, me party, cands []string, answer bool) string {
	parts, end := sections(sdp)
	var out []string
	placed := false
	for _, s := range parts {
		printed, listed := false, false
		if s.media != "" && !s.refused() && !placed {
			listed = true // the first section stands for all bundled with it
			placed = true
		}
		for _, l := range s.lines {
			name, _, _ := strings.Cut(strings.TrimPrefix(l, "a="), ":")
			switch {
			case strings.HasPrefix(l, "m="):
				if f := strings.Fields(l); len(f) > 1 && f[1] != "0" {
					f[1] = "9"
					l = strings.Join(f, " ")
				}
			case strings.HasPrefix(l, "c="):
				l = "c=IN IP4 0.0.0.0"
			case !strings.HasPrefix(l, "a="):
			case name == "ice-ufrag":
				l = "a=ice-ufrag:" + me.ufrag
			case name == "ice-pwd":
				l = "a=ice-pwd:" + me.pwd
			case name == "fingerprint":
				if printed {
					continue
				}
				printed = true
				l = "a=fingerprint:sha-256 " + strings.ToUpper(me.print)
			case name == "rtcp":
				l = "a=rtcp:9 IN IP4 0.0.0.0"
			case name == "sctp-port":
				l = "a=sctp-port:5000"
			case name == "candidate", name == "remote-candidates", name == "end-of-candidates", name == "sctp-init", name == "tls-id":
				continue
			case answer && (name == "ice-lite" || name == "ice-options"):
				continue
			}
			out = append(out, l)
		}
		if len(me.init) > 0 && strings.HasPrefix(s.media, "m=application") && !s.refused() {
			out = append(out, "a=sctp-init:"+base64.StdEncoding.EncodeToString(me.init))
		}
		if listed {
			for _, c := range cands {
				out = append(out, "a=candidate:"+c)
			}
			out = append(out, "a=end-of-candidates")
		}
	}
	return strings.Join(out, end) + end
}
