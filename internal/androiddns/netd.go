package androiddns

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"strings"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

// NetdSocket is where Android's netd takes lookups: bionic's getaddrinfo
// writes every app's there (android_getaddrinfo_proxy).
const NetdSocket = "/dev/socket/dnsproxyd"

// The parts of netd's dnsproxyd protocol a lookup uses, from AOSP's
// DnsProxyListener.cpp and bionic's getaddrinfo.c.
const (
	netdQueryResult = "222" // DnsProxyQueryResult: addrinfo entries follow
	aiAddrConfig    = 0x400 // bionic's AI_ADDRCONFIG, which Android's own lookups pass
	afInet          = 2
	afInet6         = 10
	sockStream      = 1
	eaiNoData       = 7 // bionic's EAI_NODATA: the name has no address of that family
	eaiNoName       = 8 // EAI_NONAME
)

// errNetd is netd answering in a way this reader doesn't know.
var errNetd = errors.New("netd answered something unexpected")

// dialNetd opens netd's socket for one query and hands Go a connection
// that speaks DNS over a stream, as it would to a server over TCP. The
// query is answered from netd's getaddrinfo, the same lookup every app on
// the device makes. A socket that can't be opened is the dial's error, so
// Go says why and tries its next server.
func dialNetd(ctx context.Context, socket string) (net.Conn, error) {
	var d net.Dialer
	nc, err := d.DialContext(ctx, "unix", socket)
	if err != nil {
		return nil, err
	}
	client, server := net.Pipe()
	go serveOne(ctx, server, nc)
	return client, nil
}

// serveOne answers the one query Go writes to c, from netd at nc, and
// closes both. Everything ends with ctx too: Go's exchange cancels it when
// it gives up on the query.
func serveOne(ctx context.Context, c, nc net.Conn) {
	defer c.Close()
	defer nc.Close()
	stop := context.AfterFunc(ctx, func() {
		c.Close()
		nc.Close()
	})
	defer stop()
	dl, ok := ctx.Deadline()
	if !ok {
		dl = time.Now().Add(netdTimeout)
	}
	nc.SetDeadline(dl)
	c.SetDeadline(dl)
	var n [2]byte
	if _, err := io.ReadFull(c, n[:]); err != nil {
		return
	}
	q := make([]byte, binary.BigEndian.Uint16(n[:]))
	if _, err := io.ReadFull(c, q); err != nil {
		return
	}
	a, err := answer(q, func(name string, family int) ([]netip.Addr, error) {
		return netdLookup(nc, name, family)
	})
	if err != nil {
		return
	}
	out := binary.BigEndian.AppendUint16(nil, uint16(len(a)))
	c.Write(append(out, a...))
}

// errNoData is a name with no address of the family asked: an empty
// answer, not a failure, so Go doesn't ask the next server.
var errNoData = errors.New("no such address")

// answer is the DNS reply to query, with the addresses lookup gives for
// an A or AAAA question. Any other question, and a lookup that failed for
// another reason than the name having no such address, is SERVFAIL, which
// Go takes as "try the next server".
func answer(query []byte, lookup func(name string, family int) ([]netip.Addr, error)) ([]byte, error) {
	var p dnsmessage.Parser
	h, err := p.Start(query)
	if err != nil {
		return nil, err
	}
	q, err := p.Question()
	if err != nil {
		return nil, err
	}
	reply := dnsmessage.Header{ID: h.ID, Response: true, RecursionDesired: h.RecursionDesired, RecursionAvailable: true}
	var addrs []netip.Addr
	family := 0
	switch q.Type {
	case dnsmessage.TypeA:
		family = afInet
	case dnsmessage.TypeAAAA:
		family = afInet6
	}
	if family == 0 || q.Class != dnsmessage.ClassINET {
		reply.RCode = dnsmessage.RCodeServerFailure
	} else if addrs, err = lookup(strings.TrimSuffix(q.Name.String(), "."), family); err != nil && !errors.Is(err, errNoData) {
		reply.RCode = dnsmessage.RCodeServerFailure
	}
	b := dnsmessage.NewBuilder(nil, reply)
	b.EnableCompression()
	if err := b.StartQuestions(); err != nil {
		return nil, err
	}
	if err := b.Question(q); err != nil {
		return nil, err
	}
	if err := b.StartAnswers(); err != nil {
		return nil, err
	}
	for _, a := range addrs {
		rh := dnsmessage.ResourceHeader{Name: q.Name, Class: dnsmessage.ClassINET, TTL: 60}
		switch {
		case family == afInet && a.Is4():
			err = b.AResource(rh, dnsmessage.AResource{A: a.As4()})
		case family == afInet6 && a.Is6() && !a.Is4In6():
			err = b.AAAAResource(rh, dnsmessage.AAAAResource{AAAA: a.As16()})
		}
		if err != nil {
			return nil, err
		}
	}
	return b.Finish()
}

// netdLookup asks netd for name's addresses of one family, as bionic's
// getaddrinfo does: the command, then either "222" and the addrinfo
// entries, or another code and the EAI error.
func netdLookup(nc net.Conn, name string, family int) ([]netip.Addr, error) {
	// bionic sends no name with a character the command would split on
	if name == "" || strings.ContainsAny(name, " \n\r\t^'\"\x00") {
		return nil, errNoData
	}
	// the netid 0 is NETID_UNSET: the calling app's default network
	cmd := fmt.Sprintf("getaddrinfo %s ^ %d %d %d %d %d\x00", name, aiAddrConfig, family, sockStream, 0, 0)
	if _, err := io.WriteString(nc, cmd); err != nil {
		return nil, err
	}
	r := bufio.NewReader(nc)
	var code [4]byte
	if _, err := io.ReadFull(r, code[:]); err != nil {
		return nil, err
	}
	if string(code[:3]) != netdQueryResult {
		// sendBinaryMsg: a length, then the int32 EAI code in netd's own
		// byte order, little-endian on every Android ABI
		n, err := readBE32(r)
		if err != nil {
			return nil, err
		}
		if n != 4 {
			return nil, fmt.Errorf("%w: code %q", errNetd, code[:3])
		}
		var rv [4]byte
		if _, err := io.ReadFull(r, rv[:]); err != nil {
			return nil, err
		}
		switch eai := int32(binary.LittleEndian.Uint32(rv[:])); eai {
		case eaiNoData, eaiNoName:
			return nil, errNoData
		default:
			return nil, fmt.Errorf("netd: getaddrinfo error %d", eai)
		}
	}
	var addrs []netip.Addr
	for {
		more, err := readBE32(r)
		if err != nil {
			return nil, err
		}
		if more == 0 {
			break
		}
		// ai_flags, ai_family, ai_socktype, ai_protocol
		var f [4]int32
		for i := range f {
			if f[i], err = readBE32(r); err != nil {
				return nil, err
			}
		}
		sa, err := readLenAndData(r, 128) // sizeof(sockaddr_storage)
		if err != nil {
			return nil, err
		}
		if _, err := readLenAndData(r, 1025); err != nil { // ai_canonname
			return nil, err
		}
		var a netip.Addr
		switch {
		case f[1] == afInet && len(sa) >= 8: // sockaddr_in: family, port, addr
			a = netip.AddrFrom4([4]byte(sa[4:8]))
		case f[1] == afInet6 && len(sa) >= 24: // sockaddr_in6: family, port, flowinfo, addr
			a = netip.AddrFrom16([16]byte(sa[8:24]))
		default:
			continue
		}
		if !containsAddr(addrs, a) {
			addrs = append(addrs, a)
		}
	}
	if len(addrs) == 0 {
		return nil, errNoData
	}
	return addrs, nil
}

func containsAddr(addrs []netip.Addr, a netip.Addr) bool {
	for _, x := range addrs {
		if x == a {
			return true
		}
	}
	return false
}

func readBE32(r io.Reader) (int32, error) {
	var b [4]byte
	if _, err := io.ReadFull(r, b[:]); err != nil {
		return 0, err
	}
	return int32(binary.BigEndian.Uint32(b[:])), nil
}

// readLenAndData reads netd's sendLenAndData: a big-endian length, then
// that many bytes, refusing a length past max.
func readLenAndData(r io.Reader, max int32) ([]byte, error) {
	n, err := readBE32(r)
	if err != nil {
		return nil, err
	}
	if n < 0 || n > max {
		return nil, fmt.Errorf("%w: a field of %d bytes", errNetd, n)
	}
	b := make([]byte, n)
	_, err = io.ReadFull(r, b)
	return b, err
}

// netdTimeout bounds a query when Go's context has no deadline of its own.
const netdTimeout = 10 * time.Second
