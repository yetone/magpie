// Package bridge ends a Skydive session's WebRTC here and starts it again:
// to the client this computer is ChatGPT, and to ChatGPT it is the client,
// each with keys of its own. What goes between the two is open on this
// computer, and only here: each message of the data channel is read, and
// may be changed, before it goes on, and each packet of sound or picture is
// opened with the keys of one end and sealed with those of the other.
//
// Nothing is decoded or drawn again, and the two ends' descriptions of the
// session pass as they were written but for the transport, so a session
// is what it would be without it: the same codecs, the same rate control
// from end to end, one hop more on the way.
//
// A session a Bridge can't end (ErrShape) can still be carried unread, by
// package relay.
//
// A session that isn't ChatGPT's at all has one end here and no other: Host
// answers the client itself, for whoever does the model's part.
package bridge

import (
	"cmp"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"iter"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/dtls/v3"
	"github.com/pion/dtls/v3/pkg/crypto/fingerprint"
	"github.com/pion/dtls/v3/pkg/crypto/selfsign"
	"github.com/pion/ice/v4"
	"github.com/pion/logging"
	"github.com/pion/sctp"
	"github.com/pion/srtp/v3"

	"github.com/yetone/magpie/internal/netguard"
	"github.com/yetone/magpie/internal/skydive/contain"
	"github.com/yetone/magpie/internal/skydive/relay"
)

// maxAt bounds the sockets the client is offered.
const maxAt = 6

var (
	// openWait is how long both ends are given to be there.
	openWait = 30 * time.Second
	// goneAfter is how long an end isn't heard from before it is gone, once
	// lostAfter has passed.
	lostAfter = 8 * time.Second
	goneAfter = 17 * time.Second
	// lastWords is how long what one end said as it left is given to reach
	// the other.
	lastWords = 500 * time.Millisecond
)

// Options say where a Bridge is reached, by whom, how it goes out and who
// reads along.
type Options struct {
	// At are this computer's addresses the client is given, best first.
	At []netip.Addr
	// From says whether packets from src are taken at the address at.
	From func(at, src netip.Addr) bool
	// Own are the addresses of this computer ChatGPT is told of.
	Own []netip.Addr
	// NoUDP has the packets go out over TCP alone, where ChatGPT takes it,
	// since a proxy carries nothing else.
	NoUDP bool
	// Dial opens a TCP connection out; nil dials the address itself.
	Dial func(ctx context.Context, addr string) (net.Conn, error)
	// Message is given each message of a data channel, in the order they
	// came on it, and gives what goes on in its place, nil for none, and
	// what the one that sent it is told, nil for nothing. What it is given
	// is its own to keep. It holds up that channel alone.
	Message func(Message) (on, back []byte)
	// Live says whether the session may go on; nil is always. It is asked
	// every Look, 0 for 5s. Of one that may not, last is a message the
	// client is told before it ends, nil for none.
	Live func() (last []byte, on bool)
	Look time.Duration
	// Sound is given the sound the client sends with Host, packet by packet
	// as it comes: its number, its time (48 kHz) and its Opus, which is the
	// caller's again once Sound returns. It must not wait. nil is a session
	// that takes no sound.
	Sound func(seq uint16, at uint32, opus []byte)
	// Opened is told of each channel the client opens with Host, once it
	// can be told something (Say). It holds up that channel alone.
	Opened func(channel string)
	// Ended is told once, when a session Answer or Host started is over.
	Ended func(Stats)
}

// Message is one of a data channel's.
type Message struct {
	Up      bool   // the client's, to ChatGPT
	Channel string // its label
	Text    bool   // and not bytes
	Data    []byte
	// Stream tells the one that sent it each of these, as bytes and in no
	// haste: what else it is told goes between them. It doesn't wait.
	Stream func(iter.Seq[[]byte])
}

// Stats is what went through a Bridge.
type Stats struct {
	Why    string // it ended
	For    time.Duration
	Opened time.Duration // the time it took to be open, 0 when it never was
	Client bool          // the client came
	Out    int64         // bytes to ChatGPT
	In     int64         // and from it
	Via    string        // the way most of them went: "udp 192.0.2.1:3478"
	// MediaOut and MediaIn are the sound and picture among them.
	MediaOut, MediaIn int64
	FarError          string // why the last way to ChatGPT that failed did
}

// Bridge is one session's.
type Bridge struct {
	o      Options
	ctx    context.Context
	cancel context.CancelFunc
	cert   tls.Certificate
	me     party // for the client and for ChatGPT alike
	start  time.Time
	opened atomic.Int64
	begun  atomic.Bool
	once   sync.Once
	done   chan struct{}
	wg     sync.WaitGroup

	alone       bool // there is no far end: Host's
	client, far end
	up, down    crossing
	channels    channels

	theirs party // what the client's offer says
	doors  []*door
	udp    everywhere
	fars   []*far
	byAddr map[netip.AddrPort]*far // of those over UDP
	byName map[netip.AddrPort]*far // by far.as
	sock   *checks

	mu       sync.Mutex
	farError string
}

// end is one of the two ends of the session.
type end struct {
	name  string // as a reason for it to be over has it
	agent *ice.Agent
	talk  *talk
	to    atomic.Pointer[way]
	find  func(local, remote ice.Candidate) *way
	init  []byte // how the Bridge's SCTP with it begins, as its description says

	mu    sync.Mutex
	conn  *dtls.Conn
	assoc *sctp.Association
}

// quiet is the log of the libraries under this one: what goes wrong with a
// session is told once, when it ends.
var quiet = &logging.DefaultLoggerFactory{Writer: io.Discard, DefaultLogLevel: logging.LogLevelDisabled, ScopeLevels: map[string]logging.LogLevel{}}

// Open reads the client's offer and gives the one for ChatGPT, the
// Bridge's own. Nothing is sent until Answer; a Bridge that gets none is
// closed by whoever opened it.
func Open(offer string, o Options) (*Bridge, string, error) {
	b, err := newBridge(offer, o)
	if err != nil {
		return nil, "", err
	}
	if b.far.init, err = sctp.GenerateOutOfBandToken(association(b.far.name)...); err != nil {
		b.cancel()
		return nil, "", err
	}
	var cands []string
	if !o.NoUDP {
		if b.udp, err = listenEverywhere(); err != nil {
			b.cancel()
			return nil, "", err
		}
		for i, a := range o.Own {
			if c := b.udp.to(a.Unmap()); c != nil {
				cands = append(cands, hostCandidate(i, netip.AddrPortFrom(a, c.LocalAddr().(*net.UDPAddr).AddrPort().Port())))
			}
		}
	}
	ours := b.me
	ours.init = b.far.init
	return b, retold(offer, ours, cands, false), nil
}

// newBridge reads the client's offer and readies the Bridge's own keys.
func newBridge(offer string, o Options) (*Bridge, error) {
	theirs, err := describe(offer)
	if err != nil {
		return nil, err
	}
	b := &Bridge{o: o, theirs: theirs, start: time.Now(), done: make(chan struct{})}
	if b.cert, err = selfsign.GenerateSelfSigned(); err != nil {
		return nil, err
	}
	leaf, err := x509.ParseCertificate(b.cert.Certificate[0])
	if err != nil {
		return nil, err
	}
	if b.me.print, err = fingerprint.Fingerprint(leaf, crypto.SHA256); err != nil {
		return nil, err
	}
	b.me.ufrag, b.me.pwd = rand.Text()[:8], rand.Text()
	b.ctx, b.cancel = context.WithCancel(context.Background())
	b.client.name, b.far.name = "the client", "ChatGPT"
	b.up, b.down = crossing{to: &b.far, hold: 256}, crossing{to: &b.client, hold: 64}
	b.client.talk, b.far.talk = newTalk(&b.client.to), newTalk(&b.far.to)
	return b, nil
}

// hostCandidate is the i-th best of a list of candidates, at.
func hostCandidate(i int, at netip.AddrPort) string {
	return fmt.Sprintf("%d 1 udp %d %s %d typ host", i+1, 126<<24|(65535-i)<<8|255, at.Addr(), at.Port())
}

// Answer reads ChatGPT's answer to the offer Open gave, gives the one for
// the client and starts the session.
func (b *Bridge) Answer(answer string) (string, error) {
	p, err := describe(answer)
	if err != nil {
		return "", err
	}
	if p.setup != "active" && p.setup != "passive" {
		return "", misshapen("the answer doesn't say who starts")
	}
	if b.ctx.Err() != nil {
		return "", net.ErrClosed
	}
	b.reach(relay.Reachable(answer, b.o.NoUDP))
	if len(b.fars) == 0 {
		return "", relay.ErrNoAddress
	}
	cands, err := b.openDoors()
	if err != nil {
		return "", err
	}
	if err := b.far.listen(b, sockets{b.sock}); err != nil {
		return "", err
	}
	for _, f := range b.fars {
		c, err := ice.UnmarshalCandidate(fmt.Sprintf("1 1 udp %d %s %d typ host", max(f.Priority, 1), f.as.Addr(), f.as.Port()))
		if err == nil {
			err = b.far.agent.AddRemoteCandidate(c)
		}
		if err != nil {
			return "", err
		}
	}
	b.answerDoors(&b.up)
	b.udp.each(func(c *net.UDPConn) {
		b.goes(func() {
			receive(b.ctx, c, func(p []byte, from netip.AddrPort) {
				if f := b.byAddr[from]; f != nil {
					b.fromFar(f, p)
				}
			})
		})
	})
	b.start = time.Now()
	b.begun.Store(true)
	b.goes(b.watch)
	b.goes(func() {
		if who, err := b.join(p); err != nil {
			b.over(who, err)
		}
	})
	return retold(answer, b.me, cands, true), nil
}

// reach readies the ways to ChatGPT there are.
func (b *Bridge) reach(to []relay.Far) {
	b.byAddr, b.byName = map[netip.AddrPort]*far{}, map[netip.AddrPort]*far{}
	// addresses for documentation, seen by the agent alone
	name := func(i int) netip.AddrPort { return netip.AddrPortFrom(netip.AddrFrom4([4]byte{192, 0, 2, byte(i)}), 9) }
	b.sock = newChecks(name(1), func(p []byte, to netip.AddrPort) {
		if f := b.byName[to]; f != nil {
			f.way.send(p)
		}
	})
	for _, t := range to {
		f := &far{Far: t, as: name(len(b.fars) + 2)}
		if t.TCP {
			f.q = make(chan *[]byte, queued)
			f.way = &way{name: t.String(), send: func(p []byte) { f.out.Add(int64(len(p))); b.queue(f, p) }}
		} else {
			at, err := netip.ParseAddrPort(t.Addr)
			if err != nil {
				continue
			}
			f.udp = netip.AddrPortFrom(at.Addr().Unmap(), at.Port())
			udp := b.udp.to(f.udp.Addr())
			if udp == nil || netguard.HeldAddrPort(f.udp) != nil {
				continue
			}
			f.way = &way{name: t.String(), send: func(p []byte) {
				if _, err := udp.WriteToUDPAddrPort(p, f.udp); err != nil {
					b.failed(f, err)
					return
				}
				f.out.Add(int64(len(p)))
			}}
			b.byAddr[f.udp] = f
		}
		b.fars, b.byName[f.as] = append(b.fars, f), f
	}
	b.far.find = func(_, remote ice.Candidate) *way {
		if f := b.byName[addrOf(remote)]; f != nil {
			return f.way
		}
		return nil
	}
}

// openDoors opens the sockets the client is to reach, has its ICE agent
// listen on them, and gives the candidates that name them.
func (b *Bridge) openDoors() (cands []string, err error) {
	var failed error
	for _, at := range b.o.At[:min(len(b.o.At), maxAt)] {
		d, err := openDoor(at)
		if err != nil {
			failed = err
			continue
		}
		b.doors = append(b.doors, d)
	}
	if len(b.doors) == 0 {
		return nil, cmp.Or(failed, relay.ErrNoAddress)
	}
	var inner sockets
	for i, d := range b.doors {
		cands, inner = append(cands, hostCandidate(i, d.local.AddrPort())), append(inner, d.checks)
	}
	b.client.find = func(local, remote ice.Candidate) *way {
		for _, d := range b.doors {
			if d.local.AddrPort() == addrOf(local) {
				to := addrOf(remote)
				return &way{send: func(p []byte) { d.send(p, to) }}
			}
		}
		return nil
	}
	return cands, b.client.listen(b, inner)
}

// answerDoors takes what the client sends; its sound and picture go to
// media, nil for nowhere.
func (b *Bridge) answerDoors(media *crossing) {
	for _, d := range b.doors {
		b.goes(func() {
			receive(b.ctx, d.conn, func(p []byte, from netip.AddrPort) {
				if b.o.From(d.at, from.Addr()) {
					b.client.took(p, d.checks, from, media)
				}
			})
		})
	}
}

func addrOf(c ice.Candidate) netip.AddrPort {
	a, _ := netip.ParseAddr(c.Address())
	return netip.AddrPortFrom(a.Unmap(), uint16(c.Port()))
}

func (b *Bridge) fromFar(f *far, p []byte) {
	f.in.Add(int64(len(p)))
	b.far.took(p, b.sock, f.as, &b.down)
}

// took gives a packet from e to whom it is for (RFC 7983).
func (e *end) took(p []byte, c *checks, from netip.AddrPort, media *crossing) {
	switch first := p[0]; {
	case first < 4:
		c.took(p, from)
	case first >= 20 && first < 64:
		e.talk.took(p)
	case first >= 128 && first < 192 && media != nil:
		media.pass(p)
	}
}

// listen starts e's ICE agent, which answers and asks over mux.
func (e *end) listen(b *Bridge, mux sockets) error {
	a, err := ice.NewAgentWithOptions(
		ice.WithUDPMux(mux), ice.WithLocalCredentials(b.me.ufrag, b.me.pwd), ice.WithIncludeLoopback(),
		ice.WithNetworkTypes([]ice.NetworkType{ice.NetworkTypeUDP4, ice.NetworkTypeUDP6}),
		ice.WithCandidateTypes([]ice.CandidateType{ice.CandidateTypeHost}),
		ice.WithMulticastDNSMode(ice.MulticastDNSModeDisabled), ice.WithDisableActiveTCP(),
		// asked often, so as not to wait for the next time once a way is
		// open, and for as long as one may take to open
		ice.WithCheckInterval(50*time.Millisecond), ice.WithMaxBindingRequests(uint16(openWait/(50*time.Millisecond))),
		ice.WithKeepaliveInterval(2*time.Second), ice.WithDisconnectedTimeout(lostAfter), ice.WithFailedTimeout(goneAfter),
		ice.WithLoggerFactory(quiet),
	)
	if err != nil {
		return err
	}
	e.mu.Lock()
	e.agent = a
	e.mu.Unlock()
	gathered := make(chan struct{})
	err = errors.Join(
		a.OnCandidate(func(c ice.Candidate) {
			if c == nil {
				close(gathered)
			}
		}),
		a.OnSelectedCandidatePairChange(func(ice.Candidate, ice.Candidate) { e.follow() }),
		a.OnConnectionStateChange(func(s ice.ConnectionState) {
			if s == ice.ConnectionStateFailed {
				b.over(e, errGone)
			}
		}),
	)
	if err == nil {
		err = a.GatherCandidates()
	}
	if err != nil {
		return err
	}
	select {
	case <-gathered:
		return nil
	case <-time.After(5 * time.Second):
		return errors.New("no socket is ready")
	}
}

var errGone = errors.New("can't be reached any more")

// follow has what is for e take the way its agent has chosen.
func (e *end) follow() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if pair, err := e.agent.GetSelectedCandidatePair(); err == nil && pair != nil {
		if w := e.find(pair.Local, pair.Remote); w != nil {
			e.to.Store(w)
		}
	}
}

// join connects both ends, ChatGPT first: to the client the session is
// open once ChatGPT is there to hear it. It returns with the end that
// failed, and how.
func (b *Bridge) join(theirs party) (*end, error) {
	ctx, cancel := context.WithTimeout(b.ctx, openWait)
	defer cancel()
	came := make(chan error, 1)
	b.goes(func() {
		err := contain.ErrBroke
		defer func() { came <- err }()
		_, err = b.client.agent.Accept(ctx, b.theirs.ufrag, b.theirs.pwd)
	})
	if _, err := b.far.agent.Dial(ctx, theirs.ufrag, theirs.pwd); err != nil {
		return &b.far, notThere(err)
	}
	b.far.follow()
	// who starts DTLS is what the two agreed on, so each has the part with
	// the Bridge it has with the other
	farOpen, farSeal, err := b.far.secure(ctx, b.cert, theirs, theirs.setup == "passive")
	if err != nil {
		return &b.far, notThere(err)
	}
	if err := <-came; err != nil {
		return &b.client, notThere(err)
	}
	b.client.follow()
	clientOpen, clientSeal, err := b.client.secure(ctx, b.cert, b.theirs, theirs.setup == "active")
	if err != nil {
		return &b.client, notThere(err)
	}
	b.down.ready(farOpen, clientSeal)
	b.up.ready(clientOpen, farSeal)

	b.goes(func() {
		err := contain.ErrBroke
		defer func() { came <- err }()
		err = b.client.associate(ctx, b, nil)
	})
	err = b.far.associate(ctx, b, theirs.init)
	if err := <-came; err != nil {
		return &b.client, notThere(err)
	}
	if err != nil {
		return &b.far, notThere(err)
	}
	b.opened.Store(int64(max(time.Since(b.start), 1)))
	b.goes(func() { b.accept(&b.client) })
	b.goes(func() { b.accept(&b.far) })
	return nil, nil
}

func notThere(err error) error {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, ice.ErrCanceledByCaller) {
		return errors.New("never came")
	}
	return err
}

// secure agrees on keys with e, whose certificate must be the one its
// description named, and gives what opens its packets and seals those for
// it.
func (e *end) secure(ctx context.Context, cert tls.Certificate, them party, starts bool) (open, seal *srtp.Context, err error) {
	both := []dtls.Option{
		dtls.WithCertificates(cert),
		dtls.WithInsecureSkipVerify(true), // no authority signs one: checked below
		dtls.WithExtendedMasterSecret(dtls.RequireExtendedMasterSecret),
		dtls.WithSRTPProtectionProfiles(dtls.SRTP_AEAD_AES_128_GCM, dtls.SRTP_AEAD_AES_256_GCM, dtls.SRTP_AES128_CM_HMAC_SHA1_80),
		dtls.WithFlightInterval(400 * time.Millisecond),
		dtls.WithLoggerFactory(quiet),
	}
	var conn *dtls.Conn
	if starts {
		var opts []dtls.ClientOption
		for _, o := range both {
			opts = append(opts, o)
		}
		conn, err = dtls.ClientWithOptions(e.talk, nowhere, opts...)
	} else {
		opts := []dtls.ServerOption{dtls.WithClientAuth(dtls.RequireAnyClientCert), dtls.WithInsecureSkipVerifyHello(true)}
		for _, o := range both {
			opts = append(opts, o)
		}
		conn, err = dtls.ServerWithOptions(e.talk, nowhere, opts...)
	}
	if err != nil {
		return nil, nil, err
	}
	e.mu.Lock()
	e.conn = conn
	e.mu.Unlock()
	if err := conn.HandshakeContext(ctx); err != nil {
		return nil, nil, err
	}
	state, ok := conn.ConnectionState()
	if !ok || len(state.PeerCertificates) == 0 {
		return nil, nil, errors.New("showed no certificate")
	}
	leaf, err := x509.ParseCertificate(state.PeerCertificates[0])
	if err != nil {
		return nil, nil, err
	}
	if got, err := fingerprint.Fingerprint(leaf, them.hash); err != nil || got != them.print {
		return nil, nil, errors.New("showed another certificate than its description names")
	}
	profile, ok := conn.SelectedSRTPProtectionProfile()
	if !ok {
		return nil, nil, errors.New("agreed on no way to seal sound and picture")
	}
	c := srtp.Config{Profile: srtp.ProtectionProfile(profile)}
	if err := c.ExtractSessionKeysFromDTLS(&state, starts); err != nil {
		return nil, nil, err
	}
	// a packet sent twice is sent on twice: whether it is one too many is
	// the other end's to say, which has the same number on it
	open, err = srtp.CreateContext(c.Keys.RemoteMasterKey, c.Keys.RemoteMasterSalt, c.Profile, srtp.SRTCPReplayProtection(64))
	if err != nil {
		return nil, nil, err
	}
	seal, err = srtp.CreateContext(c.Keys.LocalMasterKey, c.Keys.LocalMasterSalt, c.Profile)
	return open, seal, err
}

// hearing is e's DTLS as its data channels have it, which tells when e has
// left.
type hearing struct {
	*dtls.Conn
	b *Bridge
	e *end
}

func (h hearing) Read(p []byte) (int, error) {
	n, err := h.Conn.Read(p)
	if err != nil {
		h.b.over(h.e, errLeft)
	}
	return n, err
}

var errLeft = errors.New("left")

// association is how the Bridge's SCTP with an end is set up.
func association(name string) []sctp.ClientOption {
	return []sctp.ClientOption{sctp.WithName(name), sctp.WithLoggerFactory(quiet), sctp.WithMaxMessageSize(maxMessage)}
}

// associate has e's data channels begin. When both descriptions say how
// (e.init, and theirs), nothing need be asked: that saves two round trips.
func (e *end) associate(ctx context.Context, b *Bridge, theirs []byte) error {
	o := append(association(e.name), sctp.WithNetConn(hearing{e.conn, b, e}))
	if len(e.init) > 0 && len(theirs) > 0 {
		o = append(o, sctp.WithSNAP(e.init, theirs))
	}
	a, err := sctp.ClientContext(ctx, o...)
	if err != nil {
		return err
	}
	e.mu.Lock()
	e.assoc = a
	e.mu.Unlock()
	return nil
}

func (b *Bridge) failed(f *far, err error) {
	b.mu.Lock()
	b.farError = f.String() + ": " + err.Error()
	b.mu.Unlock()
}

// watch ends the session once it may not go on.
func (b *Bridge) watch() {
	for b.o.Live != nil && pause(b.ctx, cmp.Or(b.o.Look, 5*time.Second)) {
		if last, on := b.o.Live(); !on {
			b.channels.say(last)
			b.end(nil, "it may no longer go on")
			return
		}
	}
}

// over ends the session for what became of e.
func (b *Bridge) over(e *end, err error) {
	if err != nil {
		b.end(e, e.name+" "+err.Error())
	}
}

// Came says the client's packets reach the bridge.
func (b *Bridge) Came() bool { return b.client.to.Load() != nil }

// Close ends the session, and returns once nothing of it is left.
func (b *Bridge) Close() {
	b.end(nil, "closed")
	<-b.done
}

func (b *Bridge) end(left *end, why string) {
	b.once.Do(func() {
		st := Stats{Why: why, Opened: time.Duration(b.opened.Load()), Client: b.Came()}
		go contain.Try("a session's end", func() { b.finish(left, st) })
	})
}

// goes starts do, which is over before the session is. It ends the session
// when it panics, and no other.
func (b *Bridge) goes(do func()) {
	b.wg.Go(func() {
		if contain.Try("a session", do) {
			b.end(nil, "it broke")
		}
	})
}

// finish tells each end that is there that the session is over, once it
// has what the one that left said last.
func (b *Bridge) finish(left *end, st Stats) {
	defer close(b.done)
	defer b.cancel()
	if left != nil {
		b.channels.drained(left == &b.client, lastWords)
	}
	ends := []*end{&b.client, &b.far}
	for _, e := range ends {
		if e != left {
			e.flush(lastWords)
		}
	}
	for _, e := range ends {
		e.hangUp()
	}
	for _, f := range b.fars {
		for n := 0; f.waiting.Load() > 0 && n < 40; n++ {
			time.Sleep(5 * time.Millisecond)
		}
	}
	b.cancel()
	for _, e := range ends {
		e.talk.Close()
		e.mu.Lock()
		agent := e.agent
		e.mu.Unlock()
		if agent != nil {
			_ = agent.Close()
		}
	}
	for _, d := range b.doors {
		d.conn.Close()
	}
	b.udp.each(func(c *net.UDPConn) { c.Close() })
	for _, f := range b.fars {
		f.mu.Lock() // who saw b on has started what it starts
		f.mu.Unlock()
	}
	b.wg.Wait()
	if b.o.Ended == nil || !b.begun.Load() {
		return
	}
	st.For = time.Since(b.start)
	most := int64(0)
	for _, f := range b.fars {
		out, in := f.out.Load(), f.in.Load()
		st.Out, st.In = st.Out+out, st.In+in
		// in alone says the way worked: a check that no one answers goes
		// out as well
		if in > most {
			most, st.Via = in, f.String()
		}
	}
	st.MediaOut, st.MediaIn = b.up.carried(), b.down.carried()
	b.mu.Lock()
	st.FarError = b.farError
	b.mu.Unlock()
	b.o.Ended(st)
}

// flush waits until e has what was sent it, d at most.
func (e *end) flush(d time.Duration) {
	e.mu.Lock()
	a := e.assoc
	e.mu.Unlock()
	for until := time.Now().Add(d); a != nil && a.BufferedAmount() > 0 && time.Now().Before(until); {
		time.Sleep(5 * time.Millisecond)
	}
}

func (e *end) hangUp() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.assoc != nil {
		_ = e.assoc.Close()
	}
	if e.conn != nil {
		_ = e.conn.Close()
	}
}
