package gateway

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/budget"
	"github.com/yetone/magpie/internal/netguard"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// The gateway accepts named caller keys locally and, while shared or on the
// network, remotely. Loopback clients may still use any token, including a
// stale named key.

// listenAddr is where the gateway listens: every interface while it is
// shared, on its port, else its address. A host MAGPIE_ADDR names itself
// (127.0.0.1 behind Tailscale Serve, one interface's address) is kept
// while shared too: sharing asks remote callers for a gateway key, and
// never widens the listener past the address the user chose (#1112).
func listenAddr() string { return listenAddrOf(settings.Load()) }

// listenAddrOf is listenAddr by the settings st.
func listenAddrOf(st settings.Settings) string {
	a := os.Getenv("MAGPIE_ADDR")
	if a == "" {
		a = settings.SavedAddrOf(st)
	}
	if st.LAN && pinnedHost() == "" {
		return "0.0.0.0:" + portOf(a)
	}
	return a
}

// pinnedHost is the host MAGPIE_ADDR names, "" when it isn't set or names
// every interface (0.0.0.0, ::, or no host).
func pinnedHost() string {
	a := os.Getenv("MAGPIE_ADDR")
	if a == "" {
		return ""
	}
	h, _, err := net.SplitHostPort(a)
	if err != nil || h == "" {
		return ""
	}
	if ip := net.ParseIP(h); ip != nil && ip.IsUnspecified() {
		return ""
	}
	return h
}

// Port is the gateway's port.
func Port() string { return portOf(Addr()) }

// portOf is the port of the gateway's address a.
func portOf(a string) string {
	_, p, err := net.SplitHostPort(a)
	if err != nil {
		return strconv.Itoa(settings.DefaultPort)
	}
	return p
}

func migrateLANKey() error { return access.MigrateLegacyLANKey() }

func migrateLANKeyBestEffort() {
	access.MigrateLegacyLANKeyBestEffort()
}

func logInvalidPublicURL() {
	log.Printf("ignoring invalid MAGPIE_PUBLIC_URL: expected an HTTP or HTTPS address with a host")
}

var warnInvalidPublicURL = sync.OnceFunc(logInvalidPublicURL)

// publicURL is where other machines reach the gateway when the system
// says so: the validated MAGPIE_PUBLIC_URL, else a LazyCat app's own
// address (lazyCatURL).
func publicURL() string {
	if u := namedPublicURL(); u != "" {
		return u
	}
	return lazyCatURL()
}

// lazyCatURL is where a LazyCat (懒猫微服, lazycat.cloud) app is reached:
// LazyCat injects LAZYCAT_APP_DOMAIN (magpie.<box>.heiyu.space) into every
// container of an app, and serves the app there over HTTPS. Inside, magpie
// sees only its container's address (172.28.x.x), which nothing outside
// the box reaches, and Settings offered http://172.28.3.65:3425 under
// "Share on local network" (mtoolstec on X). The magpie-lzcapp package
// sets MAGPIE_PUBLIC_URL to the same domain through a manifest template,
// which a system before lzcos 1.3.8 doesn't render, and another package
// or a hand-written manifest may not set it at all. "" outside LazyCat,
// or when the value is no domain.
func lazyCatURL() string {
	d := strings.ToLower(strings.TrimSpace(os.Getenv("LAZYCAT_APP_DOMAIN")))
	if !domainName(d) {
		return ""
	}
	return "https://" + d
}

// domainName: d is a DNS name of two labels or more, each of letters,
// digits and hyphens.
func domainName(d string) bool {
	if len(d) > 253 || !strings.Contains(d, ".") {
		return false
	}
	for _, l := range strings.Split(d, ".") {
		if l == "" || len(l) > 63 || l[0] == '-' || l[len(l)-1] == '-' {
			return false
		}
		for _, c := range l {
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
				return false
			}
		}
	}
	return true
}

// namedPublicURL is the validated MAGPIE_PUBLIC_URL, with a scheme and
// without trailing slashes. An invalid value is treated as unset and
// warned once.
func namedPublicURL() string {
	u := strings.TrimSpace(os.Getenv("MAGPIE_PUBLIC_URL"))
	if u == "" {
		return ""
	}
	// Keep a scheme-only value invalid after trimming its slashes.
	hasScheme := strings.Contains(u, "://")
	u = strings.TrimRight(u, "/")
	if !hasScheme {
		u = Scheme() + "://" + u
	}
	parsed, err := url.Parse(u)
	// A query, a fragment or credentials would be lost or shown when the
	// address is joined with a path, so only a plain base URL is taken.
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") ||
		parsed.RawQuery != "" || parsed.Fragment != "" || parsed.User != nil {
		warnInvalidPublicURL()
		return ""
	}
	return u
}

// PublicURL is MAGPIE_PUBLIC_URL, with a scheme, else a LazyCat app's
// address; "" when neither is set.
func PublicURL() string { return publicURL() }

// OnNetwork: MAGPIE_ADDR puts the gateway beyond loopback (0.0.0.0 in the
// Docker image, a server's or one interface's address), so it is reached
// from other machines, and from a container's host, whether or not it is
// shared from Settings. Such callers need an enabled gateway key, as they
// do while it is shared: nothing that reaches it from elsewhere is let in
// on any key.
func OnNetwork() bool {
	h, _, err := net.SplitHostPort(Addr())
	return err == nil && h != "localhost" && !net.ParseIP(h).IsLoopback()
}

// remoteKeyed: requests from another machine are answered, with an enabled
// gateway key — while the gateway is shared, or listens on the network.
// A request's own decision is keyedFrom's, which also takes a tunnel on
// this computer in (TestRemoteKeyedOnlyThroughKeyedFrom); this bare one
// is for what isn't about one request (the page port's own answers, the
// tool text naming magpie web's address).
func remoteKeyed() bool { return settings.Ref().LAN || OnNetwork() }

// keyedFrom: r, from another machine, is answered with an enabled gateway
// key — while the gateway is shared or listens on the network
// (remoteKeyed), or r came through a tunnel on this computer while
// Settings → Network and sharing → Advanced takes tunnels in
// (tunnelKeyed). Every guard that asks whether a request from elsewhere
// is answered at all asks this, so none can drift from another.
func keyedFrom(r *http.Request) bool { return remoteKeyed() || tunnelKeyed(r) }

// stillTaken: the connection r opened would still be taken from where it
// came. lanGuard judged that as it opened, so one that goes on past its
// request (an event stream, a WebSocket) asks this as it does: another
// machine's is let go once magpie is shared with it no more (keyedFrom),
// the allow list leaves its address out (allowed), or mTLS is on and its
// certificate isn't one magpie admits (mtlsRefuses).
func stillTaken(r *http.Request) bool {
	if local(r) {
		return true
	}
	_, _, ok := allowed(r)
	return ok && keyedFrom(r) && mtlsRefuses(r) == ""
}

// tunnelKeyed: r reached the gateway's own port on loopback through a
// proxy or tunnel on this computer (proxied: cloudflared, Tailscale
// Funnel, ngrok), and settings take tunnels in (settings.Tunnels; ZhenZhi
// on Discord: a cloud agent reaching magpie through a Cloudflare Tunnel,
// without sharing it on the LAN). The gateway still listens on loopback
// alone. magpie web's page port isn't taken in: it may listen on the
// network, and what it passes on carries X-Forwarded-For whoever sent
// it, so a peer on the LAN would come in as a tunnel.
func tunnelKeyed(r *http.Request) bool {
	if !settings.Ref().Tunnels || viaPagePort(r) || !proxied(r) {
		return false
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	ip := net.ParseIP(host)
	return err == nil && ip != nil && ip.IsLoopback()
}

// tunnelsOn: settings take a tunnel on this computer in (tunnelKeyed),
// for what asks it of no one request.
func tunnelsOn() bool { return settings.Ref().Tunnels }

// PublicHost is PublicURL's host, "" when it isn't set.
func PublicHost() string {
	u, err := url.Parse(publicURL())
	if err != nil {
		return ""
	}
	return u.Hostname()
}

// ContainerAddrs: the addresses magpie finds for itself are a container's,
// which other machines can't reach, and MAGPIE_PUBLIC_URL doesn't say the
// host's. A container on the host's network (network_mode: host, which
// NAS panels offer) has the host's own addresses, and they are said as
// they are.
func ContainerAddrs() bool {
	return publicURL() == "" && inContainer("/") && !hostNetwork(ifaceNames())
}

// hostNetwork: the interfaces names are the host's, not a container's own:
// a host running containers has their bridges and veth pairs (docker0,
// br-…, veth…, Podman's cni-podman0 or podman0), which a container on a
// bridge network never sees; it has its eth0 alone.
func hostNetwork(names []string) bool {
	for _, n := range names {
		for _, p := range []string{"docker0", "br-", "veth", "cni-podman", "podman"} {
			if strings.HasPrefix(n, p) {
				return true
			}
		}
	}
	return false
}

// ifaceNames are this system's network interfaces' names; a variable for
// the tests.
var ifaceNames = func() []string {
	ifs, _ := net.Interfaces()
	out := make([]string, 0, len(ifs))
	for _, i := range ifs {
		out = append(out, i.Name)
	}
	return out
}

// ContainerHostURL is where other containers on this host reach the
// gateway while magpie runs in a container on a bridge network: the host
// at the container's default route, the bridge's gateway (Docker's
// 172.17.0.1), on the gateway's port as published. The container's own
// address is reached only from its own Docker network, and the host's LAN
// address may not be reached from a container through the NAS's firewall
// (jiezhengj on Discord: 192.168.31.218 worked from other devices, and
// other containers on the NAS needed 172.17.0.1); host.docker.internal is
// not there on Linux unless a container is given it. "" when magpie is
// not in a container, is on the host's network, or has no default route.
//
// In a LazyCat app it is "" too: the bridge's gateway there is LazyCat's
// own, where no container port is published, and other LazyCat apps reach
// magpie at its domain.
func ContainerHostURL() string {
	if lazyCatURL() != "" || !inThisContainer() || hostNetwork(ifaceNames()) {
		return ""
	}
	gw := defaultGateway(routeTable())
	if gw == "" {
		return ""
	}
	return Scheme() + "://" + net.JoinHostPort(gw, Port())
}

// inThisContainer is inContainer("/"); a variable for the tests.
var inThisContainer = func() bool { return inContainer("/") }

// routeTable is Linux's IPv4 routing table; a variable for the tests.
var routeTable = func() string {
	b, _ := os.ReadFile("/proc/net/route")
	return string(b)
}

// defaultGateway is the gateway of /proc/net/route's default route: its
// Destination 00000000 with RTF_GATEWAY (0x2) set, the address in the
// kernel's byte order, little-endian on every machine Docker images are
// built for here (amd64, arm64). "" when there is none.
func defaultGateway(table string) string {
	for _, line := range strings.Split(table, "\n") {
		f := strings.Fields(line)
		if len(f) < 4 || f[1] != "00000000" {
			continue
		}
		flags, err := strconv.ParseUint(f[3], 16, 16)
		if err != nil || flags&0x2 == 0 {
			continue
		}
		v, err := strconv.ParseUint(f[2], 16, 32)
		if err != nil || v == 0 {
			continue
		}
		ip := netip.AddrFrom4([4]byte{byte(v), byte(v >> 8), byte(v >> 16), byte(v >> 24)})
		if ip.IsLoopback() || ip.IsUnspecified() {
			continue
		}
		return ip.String()
	}
	return ""
}

// InContainer: this magpie runs in a container (Docker, Podman, a
// Kubernetes pod, a LazyCat app), whose image is what gets updated, not
// its binary.
func InContainer() bool { return lazyCatURL() != "" || inContainer("/") }

// inContainer: the system under root is a container's — Docker's or
// Podman's marker file, a container runtime in PID 1's cgroup, a
// container's init (or magpie itself, as the image starts it) as PID 1,
// or the root of a cgroup namespace on an overlay root filesystem.
//
// Under cgroup v2 with a private cgroup namespace, Docker's default
// since 20.10, PID 1's cgroup reads "0::/" and names no runtime, and a
// runtime may write no marker file (a NAS's own, LazyCat's). A host's
// PID 1 is an init system (systemd, in /init.scope), and a host's root
// filesystem is rarely an overlay, so neither alone is taken for a
// container: a read-only overlay root (Raspberry Pi OS, overlayroot)
// sits under systemd in /init.scope, and an init without cgroups puts
// "0::/" on an ext4 or btrfs root.
func inContainer(root string) bool {
	for _, f := range []string{".dockerenv", "run/.containerenv"} {
		if _, err := os.Stat(filepath.Join(root, f)); err == nil {
			return true
		}
	}
	b, _ := os.ReadFile(filepath.Join(root, "proc/1/cgroup"))
	for _, w := range []string{"docker", "containerd", "kubepods", "libpod", "lxc"} {
		if strings.Contains(string(b), w) {
			return true
		}
	}
	comm, _ := os.ReadFile(filepath.Join(root, "proc/1/comm"))
	switch strings.TrimSpace(string(comm)) {
	case "magpie", "tini", "docker-init", "dumb-init", "catatonit":
		return true
	}
	if strings.TrimSpace(string(b)) == "0::/" {
		m, _ := os.ReadFile(filepath.Join(root, "proc/1/mountinfo"))
		return overlayRoot(string(m))
	}
	return false
}

// overlayRoot: in mountinfo (proc(5)), the filesystem mounted last at "/"
// is an overlay, as a container's image layers are.
func overlayRoot(mountinfo string) bool {
	fs := ""
	for _, line := range strings.Split(mountinfo, "\n") {
		f := strings.Fields(line)
		sep := slices.Index(f, "-")
		if sep < 5 || sep+1 >= len(f) || f[4] != "/" {
			continue
		}
		fs = f[sep+1]
	}
	switch fs {
	case "overlay", "fuse-overlayfs", "aufs":
		return true
	}
	return false
}

// LANURLs are the addresses other machines on the network reach the
// gateway at: MAGPIE_PUBLIC_URL when set, else one per IPv4 address this
// computer has there. In a LazyCat app on the box's network, the box's
// LAN addresses come first, before the app's domain, which only devices
// with LazyCat's client reach; a MAGPIE_PUBLIC_URL of the user's own
// (another domain, an address) stays first.
func LANURLs() []string {
	if u := publicURL(); u != "" {
		lc := lazyCatURL()
		if lc == "" || pinnedHost() != "" {
			return []string{u}
		}
		var box []string
		for _, h := range lazyCatBoxHosts() {
			box = append(box, Scheme()+"://"+net.JoinHostPort(h, Port()))
		}
		if len(box) == 0 {
			return []string{u}
		}
		if u == lc {
			return append(box, lc)
		}
		return slices.Concat([]string{u}, box, []string{lc})
	}
	// a gateway MAGPIE_ADDR keeps on one host is reached there alone; on
	// loopback, only through a proxy, whose address MAGPIE_PUBLIC_URL says
	if h := pinnedHost(); h != "" {
		if ip := net.ParseIP(h); h == "localhost" || ip != nil && ip.IsLoopback() {
			return nil
		}
		return []string{Scheme() + "://" + net.JoinHostPort(h, Port())}
	}
	var out []string
	for _, h := range LANHosts() {
		out = append(out, Scheme()+"://"+net.JoinHostPort(h, Port()))
	}
	return out
}

// LANHosts are this computer's IPv4 addresses other machines can reach it
// at, on every interface that is up: a private one, and a public one an
// ISP assigns to the network card itself. The gateway's addresses and
// `magpie web`'s links are both made from these, so the two list the
// same computer the same way (a static public address was in one and not
// the other). Private ones come first: in the interfaces' order the public
// one came first, and Settings offered it as the address under "Share on
// local network" (the same user, asking why sharing was on the internet).
// Of the private ones, RFC 1918's (a home or office network) come before
// carrier-grade NAT's (Tailscale). A proxy's TUN address is left out:
// 198.18.0.0/15 (netguard.FakeIP), which Clash, Mihomo, sing-box, Surge
// and Stash take for their TUN interfaces and fake-ip answers, and which
// no network hands out: no other device reaches this computer there, and
// Settings offered http://198.18.0.1 instead of 192.168.110.x (coeo91 on
// Discord). It goes by the address, not the interface's name: Tailscale's
// is a utun too, and its address is reached.
//
// A network this computer makes for its own containers or VMs is left out
// too (hostOnlyBridge): only they reach it there, never another machine.
// A Linux host running compose projects has a bridge for each, and the
// Gateway page listed 172.17.0.1 to 172.31.0.1 and 192.168.16.1 to
// 192.168.144.1 under Local network after its two real addresses (rgb_cn
// on X). When those are all it has, they are listed all the same: an
// address there is better than none.
func LANHosts() []string { return lanHostsAt(hostAddrs()) }

// lanHostsAt is LANHosts of the interfaces' addresses as.
func lanHostsAt(as []ifaceAddr) []string {
	var all, lan []net.IP
	for _, a := range as {
		all = append(all, a.IP)
		if !hostOnlyBridge(a.Name) {
			lan = append(lan, a.IP)
		}
	}
	if hs := lanHostsOf(lan); len(hs) > 0 {
		return hs
	}
	return lanHostsOf(all)
}

// hostOnlyBridge: the interface name is one a container or VM runtime
// gives the network it makes on this computer for its guests, which reach
// the computer there while nothing else on the LAN does: Docker's default
// bridge (docker0), a user-defined network's (br- and 12 hex digits of
// its id; a compose project makes one each) and Swarm's docker_gwbridge,
// Podman's (cni-podman0, podman0), libvirt's NAT network (virbr0), LXC's,
// LXD's and Incus's (lxcbr0, lxdbr0, incusbr0), VirtualBox's and VMware's
// host-only and NAT networks (vboxnet0, vmnet8, and their Windows
// adapters), a Kubernetes node's pod network (cni0, flannel.1,
// kube-bridge) and Hyper-V's Default Switch, which is always internal.
//
// A bridge the user made for the LAN keeps its address and stays: br0,
// OpenWrt's br-lan, Proxmox's vmbr0, macOS's bridge0 (Thunderbolt) and
// bridge100 (Internet Sharing, which other devices do reach), and Hyper-V's
// other vEthernet adapters, an external switch holding the LAN's address.
// So are WSL's (vEthernet (WSL…)): a distro reaches Windows there, and
// Claude Desktop's WSL sessions may be pointed at it (desktopLANURLs).
func hostOnlyBridge(name string) bool {
	switch name {
	case "docker0", "docker_gwbridge", "cni0", "kube-bridge", "vEthernet (Default Switch)":
		return true
	}
	if id, ok := strings.CutPrefix(name, "br-"); ok {
		return len(id) == 12 && strings.Trim(id, "0123456789abcdef") == ""
	}
	for _, p := range []string{"cni-podman", "podman", "virbr", "lxcbr", "lxdbr", "incusbr", "vboxnet", "vmnet", "flannel."} {
		if n, ok := strings.CutPrefix(name, p); ok && n != "" && strings.Trim(n, "0123456789") == "" {
			return true
		}
	}
	for _, p := range []string{"VirtualBox Host-Only Network", "VMware Network Adapter VMnet"} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// lanHostsOf is LANHosts of the addresses ips.
func lanHostsOf(ips []net.IP) []string {
	var home, near, far []string
	for _, ip := range ips {
		if ip.To4() == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() || fakeIP(ip) {
			continue
		}
		switch {
		case ip.IsPrivate():
			home = append(home, ip.String())
		case PublicIP(ip):
			far = append(far, ip.String())
		default:
			near = append(near, ip.String())
		}
	}
	return slices.Concat(home, near, far)
}

// fakeIP: ip is a proxy's TUN or fake-ip address (netguard.FakeIP).
func fakeIP(ip net.IP) bool {
	a, ok := netip.AddrFromSlice(ip)
	return ok && netguard.FakeIP(a)
}

// sharedRanges are IPv4 ranges outside RFC 1918 that still aren't the
// internet: carrier-grade NAT, which Tailscale uses, and the benchmarking
// range proxies' TUN interfaces (Clash, Surge) take.
var sharedRanges = []*net.IPNet{
	{IP: net.IPv4(100, 64, 0, 0), Mask: net.CIDRMask(10, 32)},
	{IP: net.IPv4(198, 18, 0, 0), Mask: net.CIDRMask(15, 32)},
}

// PublicIP: ip is an internet address, which any computer online may
// reach, not one on a private network.
func PublicIP(ip net.IP) bool {
	if !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return false
	}
	for _, n := range sharedRanges {
		if n.Contains(ip) {
			return false
		}
	}
	return true
}

// URLKind is what u's host is: "internet" for an address anyone online
// may reach (PublicIP), "local" for any other IP address (a home or
// office network's, Tailscale's, a Docker network's), and "" for a name,
// which magpie doesn't look up. MAGPIE_PUBLIC_URL is often a private one:
// a NAS's 192.168.31.218, which the GUI called "Public address" (公网地址)
// beside the 172.17.0.1 other containers on it use (jiezhengj on Discord).
func URLKind(u string) string {
	p, err := url.Parse(u)
	if err != nil {
		return ""
	}
	ip := net.ParseIP(p.Hostname())
	switch {
	case ip == nil:
		return ""
	case PublicIP(ip):
		return "internet"
	}
	return "local"
}

// PublicURLs are those of urls (LANURLs) at an internet address.
func PublicURLs(urls []string) []string {
	var out []string
	for _, u := range urls {
		p, err := url.Parse(u)
		if err != nil {
			continue
		}
		if ip := net.ParseIP(p.Hostname()); ip != nil && PublicIP(ip) {
			out = append(out, u)
		}
	}
	return out
}

// hostIPs are the addresses on this computer's interfaces that are up,
// loopback's left out; a variable for the tests.
var hostIPs = func() []net.IP {
	var out []net.IP
	for _, a := range hostAddrs() {
		out = append(out, a.IP)
	}
	return out
}

// ifaceAddr is an address on one of this computer's interfaces, and the
// interface's name.
type ifaceAddr struct {
	Name string
	IP   net.IP
}

// hostAddrs are the addresses on this computer's interfaces that are up,
// loopback's left out, each with its interface's name; a variable for the
// tests.
var hostAddrs = func() []ifaceAddr {
	var out []ifaceAddr
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok {
				out = append(out, ifaceAddr{i.Name, n.IP})
			}
		}
	}
	return out
}

// listen listens on addr, serving TLS to other computers when the gateway
// does; under lnMu, or before serving.
func (s *Server) listen(addr string) (net.Listener, error) {
	ln, err := Listen(addr)
	if err != nil || s.tls == nil {
		return ln, err
	}
	return newTLSListener(ln, s.tls), nil
}

// Relisten moves the gateway to where settings now say it listens — onto
// the network or back to loopback, or to another port. Requests in flight
// finish.
//
// A move it can't make leaves the gateway where it was only when that
// place is no wider than where settings say (wider): sharing turned off
// ends off the network whatever the bind on loopback says. It was put back
// on [::] when 127.0.0.1 was refused for a moment, and stayed shared
// (#9050, WSL: "can't move to 127.0.0.1:37963 ... address already in
// use"). Then it listens nowhere (offline) until a look of
// followSavedAddr's binds where settings say.
func (s *Server) Relisten() error {
	migrateLANKeyBestEffort()
	s.lnMu.Lock()
	defer s.lnMu.Unlock()
	if s.ln == nil {
		return nil // not serving
	}
	// where it listens now is what a command in another shell is told,
	// and nothing while it listens nowhere
	defer func() {
		if s.offline() {
			forgetListening()
			return
		}
		recordListening(s.ln.Addr())
	}()
	// one read of settings.json decides the move, the port included: a
	// look that found the file whole, then a read here that caught another
	// program's write of it (truncated first) moved the gateway to the
	// defaults' 127.0.0.1:3425, or to the last good generation's place
	// (#9094 again, ubuntu CI at 4700f8a21a). The write's end wakes
	// followSavedAddr, which moves it then.
	to, whole := savedListenAddr()
	if !whole {
		return nil
	}
	// 0.0.0.0 reads back as [::]: by string it was never the same, and
	// every look closed and opened the socket again
	if listensAt(s.ln.Addr(), to) {
		return nil
	}
	// listening nowhere, after a move it couldn't make: where settings
	// say, once it can
	if s.offline() {
		ln, err := s.listen(to)
		if err != nil {
			return err
		}
		s.ln.Close()
		s.ln = ln
		return nil
	}
	was := s.ln.Addr().String()
	stay := !wider(was, to)
	// another port (Settings' port changed): the new one is taken up before
	// the old one lets go, so one the gateway can't have leaves it serving
	// where it was, unless that is wider than where it goes
	if _, p, _ := net.SplitHostPort(was); p != portOf(to) {
		ln, err := s.listen(to)
		if err != nil {
			if !stay {
				s.goOffline()
				return closedFor(was, to, err)
			}
			return err
		}
		old := s.ln
		s.ln = ln
		old.Close()
		return nil
	}
	// the port is the same, so the old one goes first
	s.ln.Close()
	ln, err := s.listenOnceFreed(to)
	if err == nil {
		s.ln = ln
		return nil
	}
	if !stay {
		s.goOffline()
		return closedFor(was, to, err)
	}
	if ln, _ = s.listenOnceFreed(was); ln == nil {
		// not back where it was either: listening nowhere, rather than
		// on a socket it closed, which ended the gateway
		s.goOffline()
		return err
	}
	s.ln = ln
	return err
}

// closedFor is the error of a move off the network that couldn't bind:
// the wider socket was closed all the same.
func closedFor(was, to string, err error) error {
	return fmt.Errorf("stopped listening on %s, and listens on %s once it can: %w", was, to, err)
}

// wider is whether a listener at was takes connections one at to doesn't:
// every interface beside one address, or an address other computers reach
// beside loopback. An address that doesn't parse is wider: unknown.
func wider(was, to string) bool {
	wh, _, err := net.SplitHostPort(was)
	if err != nil {
		return true
	}
	th, _, err := net.SplitHostPort(to)
	if err != nil {
		return true
	}
	if wh == "localhost" {
		return false
	}
	w, t := net.ParseIP(wh), net.ParseIP(th)
	switch {
	case w != nil && w.IsLoopback():
		return false
	case th == "" || t != nil && t.IsUnspecified():
		return false
	case wh == "" || w != nil && w.IsUnspecified():
		return true
	}
	return w == nil || t == nil || !w.Equal(t)
}

// closedSocketFor is how long a move on one port waits for the socket it
// closed to let go of the port.
const closedSocketFor = 2 * time.Second

// listenOnceFreed is listen, tried again for at most closedSocketFor while
// the address is in use, under lnMu. A child process being started
// (os/exec, between fork and exec) holds a copy of every descriptor, the
// listener's too, so a socket Relisten closed listens on until that child
// execs: the bind on the same port just after was refused, so sharing
// turned off in another window left the gateway shared (#8062, ubuntu CI:
// "can't move to 127.0.0.1:44363 as settings say: ... bind: address
// already in use"), and with the copy held through the bind back to where
// it was too, it ended.
func (s *Server) listenOnceFreed(addr string) (net.Listener, error) {
	deadline := time.Now().Add(closedSocketFor)
	wait := 5 * time.Millisecond
	for {
		ln, err := s.listen(addr)
		if err == nil || !addrInUse(err) || time.Now().After(deadline) {
			return ln, err
		}
		time.Sleep(wait)
		wait = min(2*wait, 100*time.Millisecond)
	}
}

// lanGuard: a request from an address the allow list (allow.go) leaves out
// is refused first, whatever key it carries. A page the user listed can
// read each refusal, and its preflight is answered before any of them
// (corsAnswered, #2692). A request from another machine — any peer that isn't
// loopback, and a proxy's or tunnel's on loopback — needs an enabled gateway
// key, and is answered at all only while the gateway is shared or listens on
// the network (OnNetwork). Loopback clients may still use any token,
// including a stale named key, unless a key is asked of them too
// (KeyHere, localkey.go).
func lanGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// a page the user listed reads every refusal below, and its
		// preflight, which reaches nothing, is answered here (cors.go)
		if corsAnswered(w, r) {
			return
		}
		// with mTLS on, another machine's request needs magpie's client
		// certificate before anything else is looked at, a callback's
		// token and a gateway key included (mtls.go)
		// (a voice call's id out of the address first, as every refusal
		// here logs the path)
		r = takeVoiceCall(r)
		if refuseWithoutClientCert(w, r) {
			return
		}
		if ownCallback(r) || visitorRunOf(r) != nil {
			next.ServeHTTP(w, r)
			return
		}
		r = takePagePort(r)
		// a WSL distro's agent, at the address Windows has on its network
		// (wsl.go), is one of this computer's; one given the key in its
		// path (Claude Science's) has it taken off first
		r = takeWSLPathKey(r)
		// and one given the local key in its path, while a key is asked
		// on this computer too (localkey.go: Codex beside its ChatGPT
		// sign-in), has it taken off
		r = takeLocalPathKey(r)
		// an agent named in the path (AgentPath) is told by it
		r = takeAgentPath(r)
		wslKeyed := fromWSL(r)
		if wslKeyed {
			r = asFromLoopback(r)
		} else if local(r) {
			// and the WSL key from this computer itself is its token
			// too: Claude Desktop sends one here and from WSL alike, so
			// it is a key while one is asked here too (wslKeyHere)
			wslKeyed = wslKeyHere(r)
			r = wslKeyOnLoopback(r)
		}
		// the allow list comes before the key: one that leaked is of no
		// use from an address left out of it
		if refuseNotAllowed(w, r) {
			return
		}
		remote := !local(r)
		if !remote && rebound(r) {
			log.Printf("refused %s %s: a web page reached loopback under the name %q", r.Method, r.URL.Path, r.Host)
			writeError(w, provider.Chat, http.StatusForbidden, "magpie doesn't answer a browser that reached it as "+r.Host+" (a web site's name pointed at this computer): call it as localhost or 127.0.0.1, or send an enabled gateway key")
			return
		}
		if remote && !keyedFrom(r) {
			if viaPagePort(r) {
				log.Printf("refused %s %s on magpie web's page port: magpie isn't shared", r.Method, r.URL.Path)
				http.Error(w, "this request came to magpie web's page port, which answers the gateway's routes as from another machine (the port may sit behind a proxy or a forward): only while Settings → Network and sharing → Share on local network is on, with an enabled gateway key (Gateway → Gateway keys) sent as Authorization: Bearer <key> or x-api-key. An agent on this computer calls the gateway's own address ("+URL()+") instead, which needs no key", http.StatusForbidden)
				return
			}
			if proxied(r) {
				seen := forwardSeen(r)
				log.Printf("refused %s %s through a proxy or tunnel (%s): magpie isn't shared", r.Method, r.URL.Path, seen)
				http.Error(w, "this request came through a proxy or tunnel (it carries "+seen+"), so magpie answers it as one from another machine. An app whose servers make its model calls, with its client on this computer passing them on, arrives the same way (Trae CN does this for a custom model). It is answered only while Settings → Network and sharing → Share on local network is on, or Advanced → Answer tunnels on this computer is, with an enabled gateway key (Gateway → Gateway keys) sent as Authorization: Bearer <key> or x-api-key", http.StatusForbidden)
				return
			}
			if onWSLNet(r) {
				log.Printf("refused %s %s from WSL (%s) without magpie's WSL key", r.Method, r.URL.Path, r.RemoteAddr)
				http.Error(w, wslRefused, http.StatusForbidden)
				return
			}
			http.Error(w, "magpie isn't shared on the local network", http.StatusForbidden)
			return
		}
		// an app's own key, pasted into it by the user, is the token that
		// names the app, from this computer alone (appkey.go)
		appKey := false
		if !remote {
			r, appKey = appKeyed(r)
		}
		// what carries a proof of its own in place of a key (keyless)
		if remote && keyless(r) {
			next.ServeHTTP(w, r)
			return
		}
		// this computer's callers, while a key is asked of them too
		// (localkey.go): the local key, an app's own (appkey.go), an enabled
		// gateway key, or a route that needs none here; a WSL distro's came
		// with the WSL key
		if !remote && !wslKeyed && KeyHere() {
			if r2, ok := localKeyed(r); ok || appKey {
				next.ServeHTTP(w, r2)
				return
			}
			if keylessHere(r) {
				next.ServeHTTP(w, r)
				return
			}
			var ok bool
			if r, ok = identifyCaller(w, r); !ok {
				return
			}
			if access.Caller(r.Context()).KeyID == "" {
				log.Printf("refused %s %s from %s: no key, and one is asked on this computer", r.Method, r.URL.Path, PeerText(r))
				writeError(w, provider.Chat, http.StatusUnauthorized, keyHereRefused(r))
				return
			}
			next.ServeHTTP(w, r)
			return
		}
		if remote || managedKey(r) {
			var ok bool
			r, ok = identifyCaller(w, r)
			if !ok {
				return
			}
			if remote {
				r = r.WithContext(context.WithValue(r.Context(), lanKeyed{}, true))
			}
		}
		next.ServeHTTP(w, r)
	})
}

// callbacks are the callback tokens of the Claude subscription runs now
// live (addCallback, dropCallback).
var callbacks = struct {
	sync.Mutex
	tokens map[string]bool
}{tokens: map[string]bool{}}

// addCallback makes token, a run's callback token (randomToken: 24 bytes
// from crypto/rand), one ownCallback takes, until dropCallback.
func addCallback(token string) {
	callbacks.Lock()
	callbacks.tokens[token] = true
	callbacks.Unlock()
}

func dropCallback(token string) {
	callbacks.Lock()
	delete(callbacks.tokens, token)
	callbacks.Unlock()
}

// ownCallback: r is the MCP helper of a Claude Code magpie runs handing a
// tool call back, on the path it was given — POST claudeMCPPath and the
// callback token of a run now live, nothing else. It is let in without a
// gateway key from wherever it comes: the helper calls the address the
// gateway listens on, and with MAGPIE_ADDR on one interface's address (a
// LAN, Tailscale or loopback-alias IP), which isn't loopback, it was asked
// for a key it doesn't have (401). Its tool call never reached the run,
// so every turn with tool results found no run waiting and started a new
// Claude Code told the whole conversation, its prompt cache written anew
// (#1546, jiayeZhu). The token, unguessable and handed to the helper in a
// file only this user reads, is what lets it in: a wrong, spent or missing
// one, another method, or any other path is judged as every request is.
func ownCallback(r *http.Request) bool {
	if r.Method != http.MethodPost || r.URL.RawPath != "" {
		return false
	}
	token, ok := strings.CutPrefix(r.URL.Path, claudeMCPPath)
	if !ok || token == "" {
		return false
	}
	// while the magpie this one took the gateway over from finishes, a
	// token this one doesn't have may be one of that one's runs: it is
	// passed on there (forwardCallback), and that magpie judges it as it
	// would its own
	if forwarding() {
		return true
	}
	callbacks.Lock()
	defer callbacks.Unlock()
	found := false
	for t := range callbacks.tokens {
		if subtle.ConstantTimeCompare([]byte(t), []byte(token)) == 1 {
			found = true
		}
	}
	return found
}

// rebound: a browser sent this request to loopback under a hostname that
// isn't this computer's — a web site whose DNS answered 127.0.0.1 after its
// page loaded (DNS rebinding). The page is then same-origin with the
// gateway: it sends no Origin on a GET, or one equal to the Host, so
// corsGuard lets it by, and on loopback a call needs no key, so the page
// could read the models and quotas and spend the user's subscriptions.
// Agents call magpie as localhost or an IP, and send none of a browser's
// marks; a hostname of this computer's own (MAGPIE_PUBLIC_URL's,
// MAGPIE_ADDR's, its own name, a container runtime's name for the host)
// isn't a web site's. An enabled gateway key, which such a page can't
// know, still lets a call in.
func rebound(r *http.Request) bool {
	if !fromBrowser(r) || ownHost(r.Host) {
		return false
	}
	return !slices.ContainsFunc(callerKeys(r), func(k string) bool { _, ok := access.Authenticate(k); return ok })
}

// fromBrowser: the request carries what a browser puts on every request
// and a page's script can't take off.
func fromBrowser(r *http.Request) bool {
	return r.Header.Get("Origin") != "" || r.Header.Get("Sec-Fetch-Site") != "" ||
		r.Header.Get("Sec-Fetch-Mode") != "" || strings.HasPrefix(r.UserAgent(), "Mozilla/")
}

// containerHostNames are the names container runtimes give the host.
var containerHostNames = []string{"host.docker.internal", "gateway.docker.internal", "host.containers.internal", "host.orb.internal", "docker.for.mac.localhost"}

// ownHost: host (a Host header) names this computer — an IP, localhost,
// or one of the names above. A subdomain of localhost doesn't (#2256):
// Safari and other WebKit views ask the DNS for it, so a page served at
// one from anywhere can have it turned to 127.0.0.1 after it loads.
func ownHost(host string) bool {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.TrimSuffix(strings.ToLower(strings.Trim(host, "[]")), ".")
	if host == "" || net.ParseIP(host) != nil || host == "localhost" || slices.Contains(containerHostNames, host) {
		return true
	}
	if strings.EqualFold(host, PublicHost()) {
		return true
	}
	if h, _, err := net.SplitHostPort(Addr()); err == nil && strings.EqualFold(host, h) {
		return true
	}
	if name, err := os.Hostname(); err == nil {
		name = strings.TrimSuffix(strings.ToLower(name), ".local")
		if name != "" && (host == name || host == name+".local") {
			return true
		}
	}
	return false
}

// callerGuard also covers embedded handlers used by the web app and tests.
func callerGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if access.Caller(r.Context()).KeyID == "" && managedKey(r) && (local(r) || keyedFrom(r)) {
			var ok bool
			r, ok = identifyCaller(w, r)
			if !ok {
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func identifyCaller(w http.ResponseWriter, r *http.Request) (*http.Request, bool) {
	var who access.Identity
	ok := false
	var refused *access.Refused
	for _, k := range callerKeys(r) {
		var err error
		if who, err = access.Check(k); err == nil {
			ok = true
			break
		}
		if refused == nil {
			errors.As(err, &refused)
		}
	}
	if !ok && refused != nil {
		// an expired key, or one its issuer no longer lets in, is told so
		// on every route, from this computer too: a sandbox's agent on
		// loopback holding a key that has run out is not let on as one
		// with no key, which would hand it everything its key held it from
		log.Printf("refused %s %s from %s: %s", r.Method, r.URL.Path, PeerText(r), refused.Why)
		writeError(w, provider.Chat, http.StatusUnauthorized, refused.Why)
		return r, false
	}
	if !ok && !local(r) {
		if over, retry := tooManyAuthFails(); over {
			// A flood of wrong keys: stop answering each one (no 401 oracle,
			// no unbounded work) until the bucket refills. A valid key never
			// reaches here, so a real caller is not held.
			w.Header().Set("Retry-After", strconv.Itoa(int(retry.Seconds())+1))
			writeError(w, provider.Chat, http.StatusTooManyRequests, "too many failed authentications; slow down and send an enabled magpie gateway key")
			return r, false
		}
		msg := refusedKey(callerKey(r))
		log.Printf("refused %s %s from %s: %s", r.Method, r.URL.Path, PeerText(r), msg)
		writeError(w, provider.Chat, http.StatusUnauthorized, msg)
		return r, false
	}
	if ok {
		// a name for a found group stands for it by its listed id
		who = publicAliases(who)
		r = r.WithContext(access.WithIdentity(r.Context(), who))
		// the names the key gives models, before any route reads one
		r = aliasRequest(r, who)
	}
	r = keepCodexListAuth(r, ok)
	r.Header = r.Header.Clone()
	r.Header.Set("Authorization", "Bearer "+Token)
	for _, h := range []string{"X-Api-Key", "X-Goog-Api-Key"} {
		if r.Header.Get(h) != "" {
			r.Header.Set(h, Token)
		}
	}
	if q := r.URL.Query(); q.Get("key") != "" {
		q.Set("key", Token)
		u := *r.URL
		u.RawQuery = q.Encode()
		r.URL = &u
	}
	return r, true
}

// accountOf is the subscription account p answers as, named as the Routing
// trace names it (Account.User: an email, a login), never by a token; ""
// for a key or a provider without an account (#557).
func accountOf(p provider.Provider) string {
	if p.Account == nil {
		return ""
	}
	return p.Account.User
}

func appendUsage(r *http.Request, rec usage.Record) { appendUsageWith(r, rec, usage.Extra{}) }

// appendUsageWith is appendUsage for a row with an Extra to tell on its
// line beside the record (rowExtra).
func appendUsageWith(r *http.Request, rec usage.Record, x usage.Extra) {
	if rec.Session == "" {
		rec.Session = sessionOf(r.Header)
	}
	if rec.Session == "" {
		// an advisor call magpie made, in the session it was made for
		var native string
		if rec.Session, native = advisedFor(r); rec.NativeSession == "" {
			rec.NativeSession = native
		}
	}
	if rec.Subagent == "" {
		rec.Subagent, rec.ParentAgent = subagentOf(r.Header)
	}
	who := access.Caller(r.Context())
	rec.CallerKeyID, rec.CallerKeyName, rec.CallerIssuerID = who.KeyID, who.KeyName, who.IssuerID()
	rec.Local = local(r)
	rec.ClientIP, rec.ClientFwd = clientIP(r), clientFwd(r)
	if r.Context().Value(observedKey{}) != nil {
		rec.Watched = true
	}
	if !rec.IsProbe() {
		// a request an MCP tool call made: its row names the model (mcpUse)
		mcpUseOf(r.Context()).used(rec.Provider, rec.Model)
	}
	// the model the ChatGPT backend's header said ran the call
	// (served_check.go)
	servedFromHeader(r.Context(), &rec)
	if x.ViaID == "" && rec.Via != "" {
		x.ViaID = callerOf(r).viaID
	}
	// a relay check reads its calls' rows (relay_check.go)
	tapUsage(r, rec)
	// the session's round average on the Sessions page (session_speed.go)
	sessionPace(r, rec)
	budget.AppendWith(keptRow(rec), x)
}

// lanKeyed marks a request from another machine that carried the key.
type lanKeyed struct{}

// sharedWith: the request came from another machine with the key, the
// gateway shared from the Settings page.
func sharedWith(r *http.Request) bool {
	ok, _ := r.Context().Value(lanKeyed{}).(bool)
	return ok
}

// callerKey is the API key a request carries, however its client sends one:
// the first of callerKeys, "" for none.
func callerKey(r *http.Request) string {
	if ks := callerKeys(r); len(ks) > 0 {
		return ks[0]
	}
	return ""
}

// callerKeys are the API keys a request carries, in the order they are
// read: Authorization's bearer token, x-api-key, x-goog-api-key, ?key=. A
// header that carries none ("Authorization: Bearer ", sent beside an
// x-api-key by a client with no token set) is passed over, and a client
// that sends two different values — a stale or placeholder token in
// Authorization (ANTHROPIC_AUTH_TOKEN left at magpie), the key in x-api-key
// — is let in by whichever is an enabled gateway key. Loopback takes any
// token, so this mattered only from another computer, which was refused
// what this one was answered (悠悠哥 on Discord: a client's model list from
// magpie shared on a NAS failed, from magpie on 127.0.0.1 it came).
func callerKeys(r *http.Request) []string {
	var out []string
	add := func(v string) {
		if v = strings.TrimSpace(v); v != "" && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	a := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(a) >= 7 && strings.EqualFold(a[:7], "Bearer ") {
		a = a[7:]
	} else if strings.EqualFold(a, "Bearer") {
		a = ""
	}
	add(a)
	for _, h := range []string{"X-Api-Key", "X-Goog-Api-Key"} {
		add(r.Header.Get(h))
	}
	add(r.URL.Query().Get("key"))
	return out
}

// managedKey: the request carries a named gateway key's form (sk-magpie-…),
// or a key's own value a user gave it, in any of the places a key is read.
func managedKey(r *http.Request) bool {
	return slices.ContainsFunc(callerKeys(r), access.Named)
}

// refusedKey says why a caller's key was turned away: none came, or the
// one that came (its last four characters, and only of a long one) is no enabled
// gateway key, so a client that drops its key is told apart from a wrong
// key (#545). It says where the keys are: a magpie sending this one's key
// as a remote-magpie provider shows the text to its user, who has to find
// them on this computer (EKvan on Discord, after a backup imported here).
func refusedKey(key string) string {
	if key == "" {
		return "no API key was sent: send a magpie gateway key as Authorization: Bearer <key> (or x-api-key)"
	}
	which := "the API key sent"
	if len(key) >= 12 { // a short one isn't named, so as not to give most of it away
		which = "the API key ending in " + key[len(key)-4:]
	}
	return which + " is not an enabled magpie gateway key: it is disabled, removed or mistyped (the magpie answering lists its keys under Gateway → Gateway keys)"
}

// local is a request from this computer: one that reached the gateway on
// loopback, wasn't passed on by a proxy or tunnel running here, and didn't
// come through `magpie web`'s page port (viaPagePort).
func local(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback() && !proxied(r) && !viaPagePort(r)
}

// forwardHeaders are what a proxy or tunnel adds to a request it passes
// on: cloudflared (Cf-Connecting-IP, and X-Forwarded-For beside it),
// ngrok, Tailscale serve and funnel, frp's and Caddy's and nginx's HTTP
// proxies. An agent calling magpie sends none of them. Each tunnel's own
// mark is here too, beside the caller's address it may leave out:
// Cloudflare's Cf-Ray and Cdn-Loop, Tailscale Funnel's
// Tailscale-Funnel-Request (a Funnel request has no Tailscale-User-Login,
// its caller isn't on the tailnet), a proxy's X-Forwarded-Host and the
// Via every HTTP proxy may add.
var forwardHeaders = []string{"Forwarded", "X-Forwarded-For", "X-Real-IP", "Cf-Connecting-IP", "True-Client-IP", "Tailscale-User-Login",
	"Cf-Ray", "Cdn-Loop", "Tailscale-Funnel-Request", "X-Forwarded-Host", "Via"}

// proxied: the request came to loopback through a proxy or tunnel on this
// computer (#1022, znjhahaha: a Cloudflare Tunnel to 127.0.0.1:3425), so it
// is someone else's, from wherever the proxy reaches, and is treated as
// from another machine: answered only while magpie is shared, with an
// enabled gateway key. MAGPIE_TRUST_PROXY=1 says a proxy here signs its
// clients in itself, and keeps what it forwards local, as before.
func proxied(r *http.Request) bool {
	if trustProxy() {
		return false
	}
	return slices.ContainsFunc(forwardHeaders, func(h string) bool { return r.Header.Get(h) != "" })
}

// forwardSeen names the forwarding headers a proxied request carries,
// each with its value (cut at 64 bytes), so a refusal says what it saw:
// a user with no proxy of their own learns which header came, and from
// what (#3439, #5073: Trae CN's custom models are called from Trae's
// servers and replayed here by its client, with X-Forwarded-For set to
// an address on Trae's side). It never decides anything.
func forwardSeen(r *http.Request) string {
	var seen []string
	for _, h := range forwardHeaders {
		v := r.Header.Get(h)
		if v == "" {
			continue
		}
		if len(v) > 64 {
			v = strings.ToValidUTF8(v[:64], "") + "…"
		}
		seen = append(seen, h+": "+v)
	}
	return strings.Join(seen, ", ")
}

func trustProxy() bool {
	v, _ := strconv.ParseBool(strings.TrimSpace(os.Getenv("MAGPIE_TRUST_PROXY")))
	return v
}
