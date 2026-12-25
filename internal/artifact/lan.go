package artifact

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/edit"
)

// A page shared on the local network (docs/subsystems/artifacts.md, "On the
// local network"): anyone with the link, on the network this computer is
// on, reads it and comments on it, and nothing leaves for usemagpie.ai.
// This file is which pages are shared so; lanserve.go serves them.
//
// A page's share is in the page's folder, <id>/lan.json, and nowhere else: a
// page Sync gives another address takes it along (MovePage), and the page of
// another computer that comes to the old one has none. It is never sent to
// another computer (VersionFile takes a version's files alone), and a copy
// that gets there some other way shares nothing: it names this one.
//
// .lan.json, beside the pages, only says where to look: which pages have a
// share, and the port they were served on. An id in it whose folder has none
// shares nothing, and a list that is lost is made again from the folders.

const (
	lanName      = "lan.json"
	lanIndexName = ".lan.json"
)

// lanPort is the port tried first: not one of magpie's others.
const lanPort = 3428

// LANShare is a page's link on the local network.
type LANShare struct {
	// ID is the link's own, which its comments are kept under
	// (Thread.Link); a guest is never told it
	ID string `json:"id"`
	// Token is what the link holds: 160 random bits, new each time the
	// page is shared. It opens the page, so it is never logged.
	Token string    `json:"token"`
	At    time.Time `json:"at"`
	// Upto is the version the user has seen go to the link: one after it
	// that a visitor's comment asked for waits for them (UpdateLink)
	Upto int `json:"upto"`
	// Port is the one the link had first: when another program took it, a
	// link sent with it opens nothing, and the user is told
	Port int `json:"port,omitempty"`
	// Computer is the one the page is shared from: a copy of the file on
	// another shares nothing there
	Computer string `json:"computer"`
	// Nets are the networks this computer was on as the page was shared: it
	// is served on those alone, and on no other the computer joins later
	Nets []netip.Prefix `json:"nets,omitempty"`
}

// at is whether h, an address of this computer, is on a network l is for.
// Another network with the same range of addresses counts as the same one:
// nothing here tells them apart.
func (l LANShare) at(h netip.Prefix) bool { return slices.Contains(l.Nets, h.Masked()) }

// lanIndex is .lan.json.
type lanIndex struct {
	// Port is the one the pages are served on, or were last
	Port  int      `json:"port,omitempty"`
	Pages []string `json:"pages"`
}

func lanPath(id string) string { return filepath.Join(folder(id), lanName) }
func lanIndexPath() string     { return filepath.Join(Dir(), lanIndexName) }

// lanComputer is this computer's name in a page's lan.json.
var lanComputer = func() (string, error) {
	id := machineID()
	if id == "" {
		id, _ = os.Hostname()
	}
	k, err := pageSecret()
	if err != nil {
		return "", err
	}
	m := hmac.New(sha256.New, k)
	m.Write([]byte("lan:" + id))
	return hex.EncodeToString(m.Sum(nil)), nil
}

// readLAN is the share in the page's folder, nil when it has none. One that
// can't be read is an error, and nothing is served on its word; one from
// another computer (me is this one) shares nothing.
func readLAN(id, me string) (*LANShare, error) {
	b, err := os.ReadFile(lanPath(id))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	l := &LANShare{}
	if err := json.Unmarshal(b, l); err != nil {
		return nil, fmt.Errorf("%s: %w", lanPath(id), err)
	}
	if l.Computer != me || l.Token == "" {
		return nil, nil
	}
	return l, nil
}

// writeLAN keeps l as the page's share; the store is locked.
func writeLAN(id string, l LANShare) error { return writeOwn(lanPath(id), l) }

func writeOwn(p string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := edit.WriteAtomic(p, b); err != nil {
		return err
	}
	os.Chmod(p, 0o600)
	return nil
}

func readLANIndex() (x lanIndex, err error) {
	b, err := os.ReadFile(lanIndexPath())
	if errors.Is(err, fs.ErrNotExist) {
		return x, nil
	}
	if err == nil {
		err = json.Unmarshal(b, &x)
	}
	if err != nil {
		return lanIndex{}, fmt.Errorf("%s: %w", lanIndexPath(), err)
	}
	return x, nil
}

// changeLANIndex has fn change .lan.json; the store is locked, and fn
// returning false leaves the file.
func changeLANIndex(fn func(*lanIndex) bool) error {
	x, lost := readLANIndex()
	if lost != nil {
		var err error
		if x, err = findLAN(); err != nil {
			return errors.Join(lost, err)
		}
	}
	if !fn(&x) && lost == nil {
		return nil
	}
	return writeOwn(lanIndexPath(), x)
}

// findLAN is .lan.json as the pages' folders have it. A share that can't be
// read now is one still.
func findLAN() (x lanIndex, err error) {
	ents, err := os.ReadDir(Dir())
	if errors.Is(err, fs.ErrNotExist) {
		return x, nil
	}
	if err != nil {
		return x, err
	}
	for _, e := range ents {
		id := e.Name()
		if !ValidID(id) {
			continue
		}
		b, err := os.ReadFile(lanPath(id))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		l := LANShare{}
		if json.Unmarshal(b, &l); x.Port == 0 {
			x.Port = l.Port
		}
		x.Pages = append(x.Pages, id)
	}
	return x, nil
}

// mendLAN has .lan.json name every page with a share, as the gateway starts:
// a magpie stopped half way, or a file put back from elsewhere, may have
// left one out.
func mendLAN() error {
	defer lock()()
	f, err := findLAN()
	if err != nil {
		return err
	}
	return changeLANIndex(func(x *lanIndex) bool {
		slices.Sort(x.Pages)
		if slices.Equal(x.Pages, f.Pages) {
			return false
		}
		if x.Pages = f.Pages; x.Port == 0 {
			x.Port = f.Port
		}
		return true
	})
}

// lanShares is the pages this computer shares, by id, and the port they were
// served on last.
func lanShares() (map[string]LANShare, int, error) {
	x, err := readLANIndex()
	if err != nil || len(x.Pages) == 0 {
		return nil, x.Port, err
	}
	me, err := lanComputer()
	if err != nil {
		return nil, x.Port, err
	}
	out := map[string]LANShare{}
	for _, id := range x.Pages {
		if !ValidID(id) {
			continue
		}
		if l, err := readLAN(id, me); err == nil && l != nil {
			out[id] = *l
		}
	}
	return out, x.Port, nil
}

// LANShared is the artifact's link on the local network, nil when it has
// none. One that can't be known is an error, not none.
func LANShared(id string) (*LANShare, error) {
	if !ValidID(id) {
		return nil, nil
	}
	me, err := lanComputer()
	if err != nil {
		return nil, err
	}
	return readLAN(id, me)
}

// ShareLAN shares the artifact on the local network, its newest version
// now and each one after it. Shared already, its link stays, unless this
// computer is on none of the networks it is for: the page gets a new one.
func ShareLAN(id string) error {
	hosts := lanHosts()
	if LANCant() != "" || len(hosts) == 0 {
		return ErrNoLAN
	}
	me, err := lanComputer() // before the lock: it takes it for a new secret
	if err != nil {
		return err
	}
	if err := func() error {
		defer lock()()
		a, err := readMeta(id)
		if err != nil {
			return err
		}
		if a.Latest() == nil {
			return ErrNotFound
		}
		l, err := readLAN(id, me)
		if err != nil {
			return err
		}
		if l == nil || !slices.ContainsFunc(hosts, l.at) {
			var nets []netip.Prefix
			for _, h := range hosts {
				if n := h.Masked(); !slices.Contains(nets, n) {
					nets = append(nets, n)
				}
			}
			if err := writeLAN(id, LANShare{ID: newID(), Token: newLANToken(), At: time.Now().UTC(), Upto: a.Latest().N, Computer: me, Nets: nets}); err != nil {
				return err
			}
		}
		return changeLANIndex(func(x *lanIndex) bool {
			has := slices.Contains(x.Pages, id)
			if !has {
				x.Pages = append(x.Pages, id)
			}
			return !has
		})
	}(); err != nil {
		return err
	}
	lanChanged(id)
	return nil
}

// UnshareLAN stops the artifact's sharing on the local network, its link on
// usemagpie.ai left as it is. The record goes first and each request reads
// it, so nothing more is served from here on.
func UnshareLAN(id string) error {
	if !ValidID(id) {
		return nil
	}
	gone, err := func() (bool, error) {
		defer lock()()
		err := os.Remove(lanPath(id))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return false, err
		}
		dropLAN(id)
		return err == nil, nil
	}()
	if gone {
		lanChanged(id)
	}
	return err
}

// dropLAN takes id, which has no share now, off .lan.json; the store is
// locked. Left there it shares nothing either.
func dropLAN(id string) {
	if err := changeLANIndex(func(x *lanIndex) bool {
		n := len(x.Pages)
		x.Pages = slices.DeleteFunc(x.Pages, func(p string) bool { return p == id })
		return len(x.Pages) != n
	}); err != nil {
		log.Printf("artifact: %v", err)
	}
}

// emptyLAN stops the page's sharing and leaves its record, which says only
// that it was shared: PageAway needs that until it has kept the page. The
// store is locked.
func emptyLAN(id string) error {
	if err := writeLAN(id, LANShare{}); err != nil {
		return err
	}
	dropLAN(id)
	lanChanged(id)
	return nil
}

// A page that Sync gives another address (MovePage) takes its share along in
// its folder: its link goes on opening it, and .lan.json says where it is.
// A guest who has it open is no reason to wait.
func init() {
	OnMovePage(func(string) bool { return false }, lanMoved)
}

// lanMoved runs under the store's lock, and again when magpie was stopped
// half way.
func lanMoved(old, id string) {
	if err := changeLANIndex(func(x *lanIndex) bool {
		n := len(x.Pages)
		x.Pages = slices.DeleteFunc(x.Pages, func(p string) bool { return p == old })
		moved := len(x.Pages) != n
		if _, err := os.Lstat(lanPath(id)); err == nil && !slices.Contains(x.Pages, id) {
			x.Pages = append(x.Pages, id)
			moved = true
		}
		return moved
	}); err != nil {
		log.Printf("artifact: where a page shared on the local network went couldn't be kept: %v", err)
	}
	kickLAN()
}

// updateLAN gives the link version n, which waited for the user's word and
// is the newest they saw. A newer one goes on waiting (ErrConflict).
func updateLAN(id string, n int) error {
	me, err := lanComputer()
	if err != nil {
		return err
	}
	if err := func() error {
		defer lock()()
		a, err := readMeta(id)
		if err != nil {
			return err
		}
		if v := a.Latest(); v == nil || v.N != n {
			return fmt.Errorf("%w: version %d isn't the newest", ErrConflict, n)
		}
		l, err := readLAN(id, me)
		if err != nil || l == nil || l.Upto >= n {
			return err
		}
		l.Upto = n
		return writeLAN(id, *l)
	}(); err != nil {
		return err
	}
	lanChanged(id)
	return nil
}

func lanChanged(id string) {
	kickLAN()
	tell(Change{Artifact: id, Link: true})
}

// newLANToken is 160 random bits, as an asset's id is.
func newLANToken() string {
	b := make([]byte, 20)
	rand.Read(b)
	return strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b))
}

// shown is the version of a the link shows: the newest, or the one before
// the first that a visitor's comment asked for and the user hasn't given
// it.
func (l LANShare) shown(a *Artifact) int {
	n := 0
	for _, v := range a.Versions {
		if v.Asked && v.N > l.Upto {
			break
		}
		n = v.N
	}
	return n
}

// ErrNoLAN is a computer whose pages others on its network can't open.
var ErrNoLAN = errors.New("this computer has no address on a local network")

// LANContained is whether magpie runs in a container; the gateway, which
// knows, sets it. Its address there is the container's, which no other
// computer reaches.
var LANContained = func() bool { return false }

// LANCant is why no page can be shared on the local network here:
// "container", "address" for a computer with no private IPv4 address, or
// "" when one can.
func LANCant() string {
	if LANContained() {
		return "container"
	}
	if len(lanHosts()) == 0 {
		return "address"
	}
	return ""
}

// lanIface is a network interface, as pickLAN judges it.
type lanIface struct {
	name  string
	up    bool // up, neither loopback nor a tunnel
	addrs []netip.Prefix
}

// lanHosts is this computer's addresses on its local networks, each with
// its network's length, the one it reaches the internet from first.
var lanHosts = func() []netip.Prefix {
	is, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var all []lanIface
	for _, i := range is {
		l := lanIface{name: i.Name, up: i.Flags&net.FlagUp != 0 && i.Flags&(net.FlagLoopback|net.FlagPointToPoint) == 0}
		as, _ := i.Addrs()
		for _, a := range as {
			if n, ok := a.(*net.IPNet); ok {
				if ip, ok := netip.AddrFromSlice(n.IP); ok {
					ones, bits := n.Mask.Size()
					ip = ip.Unmap()
					l.addrs = append(l.addrs, netip.PrefixFrom(ip, ones-bits+ip.BitLen()))
				}
			}
		}
		all = append(all, l)
	}
	return pickLAN(all, routedFrom(), inWSL())
}

// pickLAN is the addresses other computers on the network may reach:
// private IPv4 ones. A public one would open the page to the internet; a
// link-local one is what a computer with no network gives itself; and a
// container's or a virtual machine's bridge has only this computer's own
// guests behind it, as WSL's has behind Windows.
func pickLAN(is []lanIface, first netip.Addr, wsl bool) []netip.Prefix {
	var out []netip.Prefix
	at := func(a netip.Addr) int {
		return slices.IndexFunc(out, func(h netip.Prefix) bool { return h.Addr() == a })
	}
	for _, i := range is {
		if !i.up || guestsOnly(i.name) {
			continue
		}
		for _, h := range i.addrs {
			if a := h.Addr(); h.IsValid() && a.Is4() && a.IsPrivate() && !(wsl && natted.Contains(a)) && at(a) < 0 {
				out = append(out, h)
			}
		}
	}
	if i := at(first); i > 0 {
		h := out[i]
		out = slices.Insert(slices.Delete(out, i, i+1), 0, h)
	}
	return out
}

// natted is where WSL gives its distros an address behind Windows' own.
var natted = netip.MustParsePrefix("172.16.0.0/12")

func inWSL() bool {
	if runtime.GOOS != "linux" {
		return false
	}
	b, _ := os.ReadFile("/proc/version")
	return strings.Contains(strings.ToLower(string(b)), "microsoft")
}

// guestsOnly: name is a bridge to containers or virtual machines on this
// computer.
func guestsOnly(name string) bool {
	if name == "cni0" || name == "kube-bridge" {
		return true
	}
	for _, p := range []string{"docker", "veth", "vEthernet (Default Switch)", "vEthernet (WSL", "cni-podman", "podman", "virbr", "lxcbr", "lxdbr", "incusbr", "vboxnet", "vmnet", "flannel.", "VirtualBox Host-Only", "VMware Network Adapter VMnet"} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	if id, ok := strings.CutPrefix(name, "br-"); ok {
		return len(id) == 12 && strings.Trim(id, "0123456789abcdef") == ""
	}
	// macOS's own for virtual machines; bridge0 is the Thunderbolt one
	n, ok := strings.CutPrefix(name, "bridge")
	return ok && len(n) == 3 && strings.Trim(n, "0123456789") == ""
}

// routedFrom is the address this computer reaches the internet from. No
// packet is sent: a UDP socket is only given its route.
func routedFrom() netip.Addr {
	c, err := net.Dial("udp4", "192.0.2.1:9")
	if err != nil {
		return netip.Addr{}
	}
	defer c.Close()
	ap, _ := netip.ParseAddrPort(c.LocalAddr().String())
	return ap.Addr()
}

// LANState is how the artifact stands on the local network, for its owner.
type LANState struct {
	On bool `json:"on"`
	// Cant is why it can't be shared here (LANCant)
	Cant string `json:"cant,omitempty"`
	// URLs are its links, one for each address this computer has now, the
	// likeliest first
	URLs []string `json:"urls,omitempty"`
	// Away: it is shared on a network this computer isn't on now, and opens
	// again once it is back there
	Away bool `json:"away,omitempty"`
	// Down: it is shared, and nothing answers: no port could be opened, or
	// the gateway isn't running
	Down bool `json:"down,omitempty"`
	// Port is the one the links have; Was, the one they had before another
	// program took it
	Was  int `json:"was,omitempty"`
	Port int `json:"port,omitempty"`
	// Asks: this system's firewall may ask before it lets others in
	Asks bool `json:"asks,omitempty"`
}

// LANStateOf is the artifact's LANState. Shared a moment ago, it waits a
// little for the port to be open.
func LANStateOf(ctx context.Context, id string) (LANState, error) {
	st := LANState{Cant: LANCant(), Asks: runtime.GOOS == "darwin" || runtime.GOOS == "windows"}
	end := time.Now().Add(lanOpenWait)
	for {
		l, err := LANShared(id)
		if err != nil {
			return st, err
		}
		if l == nil || st.Cant != "" {
			st.On = l != nil
			return st, nil
		}
		hosts := slices.DeleteFunc(lanHosts(), func(h netip.Prefix) bool { return !l.at(h) })
		if st.On, st.Away = true, len(hosts) == 0; st.Away {
			return st, nil
		}
		x, err := readLANIndex()
		if err != nil {
			return st, err
		}
		var up []netip.Prefix
		if st.Port = x.Port; x.Port > 0 {
			up = lanOpenAt(ctx, hosts, x.Port)
		}
		if st.Was = 0; l.Port != x.Port {
			st.Was = l.Port
		}
		if len(up) > 0 {
			st.URLs = nil
			for _, h := range up {
				st.URLs = append(st.URLs, l.url(h.Addr(), x.Port))
			}
			return st, nil
		}
		if time.Since(l.At) > lanOpenWait || time.Now().After(end) || ctx.Err() != nil {
			st.Down = true
			return st, nil
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// lanOpenWait is how long a page just shared may take to open its port:
// longer than lanTick, which another magpie's gateway sees it by.
const lanOpenWait = 5 * time.Second

func (l LANShare) url(h netip.Addr, port int) string {
	return "http://" + net.JoinHostPort(h.String(), strconv.Itoa(port)) + "/" + l.Token + "/"
}

// lanOpenAt is those of hosts pages are served at, on port: by this process,
// or by another's gateway, which is asked by dialling it.
func lanOpenAt(ctx context.Context, hosts []netip.Prefix, port int) []netip.Prefix {
	if at := lanUp.Load(); at != nil {
		return slices.DeleteFunc(hosts, func(h netip.Prefix) bool { return (*at)[netip.AddrPortFrom(h.Addr(), uint16(port))] != h })
	}
	d := net.Dialer{Timeout: 300 * time.Millisecond}
	return slices.DeleteFunc(hosts, func(h netip.Prefix) bool {
		c, err := d.DialContext(ctx, "tcp4", netip.AddrPortFrom(h.Addr(), uint16(port)).String())
		if err != nil {
			return true
		}
		c.Close()
		return false
	})
}
