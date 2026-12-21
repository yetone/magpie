package gateway

import (
	"fmt"
	"net"
	"slices"
	"testing"
)

// hostsAre has this computer's interfaces hold the addresses ips, each on
// an interface of its own, en0 and on, none of them a container's bridge.
func hostsAre(t *testing.T, ips ...string) {
	t.Helper()
	var as []ifaceAddr
	for i, s := range ips {
		as = append(as, ifaceAddr{fmt.Sprintf("en%d", i), net.ParseIP(s)})
	}
	ifacesAre(t, as)
}

// ifacesAre has this computer's interfaces hold the addresses as.
func ifacesAre(t *testing.T, as []ifaceAddr) {
	t.Helper()
	was := hostAddrs
	t.Cleanup(func() { hostAddrs = was })
	hostAddrs = func() []ifaceAddr { return as }
}

// A computer whose ISP assigns a static public address to its network
// card is reached there as well as at its private one: both are offered,
// private ones first, and the public ones are named. Loopback, link-local
// and IPv6 are not offered.
func TestLANHostsKeepAPublicAddress(t *testing.T) {
	t.Setenv("MAGPIE_PUBLIC_URL", "")
	t.Setenv("MAGPIE_ADDR", "")
	hostsAre(t, "203.236.50.70", "10.77.70.2", "100.64.0.1", "169.254.3.4", "127.0.0.2", "fe80::1", "2001:db8::5", "198.18.0.1", "8.8.4.4")
	// private ones first, so the address Settings offers by default is on
	// this network; the public ones after, in the interfaces' order
	want := []string{"10.77.70.2", "100.64.0.1", "203.236.50.70", "8.8.4.4"}
	if got := LANHosts(); !slices.Equal(got, want) {
		t.Fatalf("LANHosts: %v, want %v", got, want)
	}
	var urls []string
	for _, h := range want {
		urls = append(urls, Scheme()+"://"+net.JoinHostPort(h, Port()))
	}
	if got := LANURLs(); !slices.Equal(got, urls) {
		t.Errorf("LANURLs: %v, want %v", got, urls)
	}
	if got := PublicURLs(urls); !slices.Equal(got, urls[2:]) {
		t.Errorf("PublicURLs: %v, want %v", got, urls[2:])
	}
}

// A proxy's TUN interface (Clash, Surge, sing-box fake-ip) holds an
// address in 198.18.0.0/15, which may be listed before the Wi-Fi's. It is
// this computer's alone, so Settings never offers it: with it first,
// "Share on local network" showed http://198.18.0.1 instead of the
// 192.168.110.x other devices reach (coeo91 on Discord). A home network's
// address comes before Tailscale's carrier-grade NAT one.
func TestLANHostsLeaveOutAProxysTUN(t *testing.T) {
	t.Setenv("MAGPIE_PUBLIC_URL", "")
	t.Setenv("MAGPIE_ADDR", "")
	hostsAre(t, "198.18.0.1", "100.101.2.3", "198.19.255.1", "192.168.110.23")
	want := []string{"192.168.110.23", "100.101.2.3"}
	if got := LANHosts(); !slices.Equal(got, want) {
		t.Fatalf("LANHosts: %v, want %v", got, want)
	}
	if got := LANURLs(); len(got) == 0 || got[0] != Scheme()+"://192.168.110.23:"+Port() {
		t.Errorf("LANURLs: %v, want 192.168.110.23 first", got)
	}
	// it isn't on the internet either
	if PublicIP(net.ParseIP("198.18.0.1")) {
		t.Error("198.18.0.1 is called an internet address")
	}
}

// A Linux host running Docker networks has a bridge for each, holding the
// network's gateway address, which only its containers reach the host at.
// The Gateway page listed every one under Local network after the host's
// two real addresses (rgb_cn on X: 172.17.0.1 to 172.31.0.1 and
// 192.168.16.1 to 192.168.144.1, each on :3425): only the real ones are
// offered now, and magpie web's links, made from the same list, agree.
func TestLANHostsLeaveOutContainerBridges(t *testing.T) {
	t.Setenv("MAGPIE_PUBLIC_URL", "")
	t.Setenv("MAGPIE_ADDR", "")
	as := []ifaceAddr{
		{"enp3s0", net.ParseIP("192.168.1.63")},
		{"wlp4s0", net.ParseIP("192.168.1.10")},
		{"docker0", net.ParseIP("172.17.0.1")},
		{"veth3a1f2c9", net.ParseIP("fe80::1")},
		{"docker_gwbridge", net.ParseIP("172.18.0.1")},
	}
	// a compose project's network each: br- and 12 hex digits of its id
	for b := 19; b <= 31; b++ {
		as = append(as, ifaceAddr{fmt.Sprintf("br-%012x", 0x3f2a9c000000+b), net.ParseIP(fmt.Sprintf("172.%d.0.1", b))})
	}
	for c := 16; c <= 144; c += 16 {
		as = append(as, ifaceAddr{fmt.Sprintf("br-%012x", 0x7d10e5000000+c), net.ParseIP(fmt.Sprintf("192.168.%d.1", c))})
	}
	ifacesAre(t, as)
	want := []string{"192.168.1.63", "192.168.1.10"}
	if got := LANHosts(); !slices.Equal(got, want) {
		t.Fatalf("LANHosts: %v, want %v", got, want)
	}
	urls := []string{Scheme() + "://192.168.1.63:" + Port(), Scheme() + "://192.168.1.10:" + Port()}
	if got := LANURLs(); !slices.Equal(got, urls) {
		t.Errorf("LANURLs: %v, want %v", got, urls)
	}
}

// A bridge the user made for the LAN holds this computer's own address
// there, and other machines reach it at that: it stays, beside the
// runtimes' bridges left out on the same computer.
func TestLANHostsKeepTheLANsOwnBridges(t *testing.T) {
	t.Setenv("MAGPIE_PUBLIC_URL", "")
	t.Setenv("MAGPIE_ADDR", "")
	ifacesAre(t, []ifaceAddr{
		{"br0", net.ParseIP("192.168.1.20")},
		{"br-lan", net.ParseIP("192.168.8.1")},
		{"vmbr0", net.ParseIP("10.0.0.5")},
		{"bridge0", net.ParseIP("169.254.10.2")},
		{"bridge100", net.ParseIP("192.168.2.1")},
		{"vEthernet (External)", net.ParseIP("192.168.31.7")},
		{"vEthernet (WSL (Hyper-V firewall))", net.ParseIP("172.29.0.1")},
		{"br-homelab", net.ParseIP("10.1.0.1")},
		{"virbr0", net.ParseIP("192.168.122.1")},
		{"lxdbr0", net.ParseIP("10.150.19.1")},
		{"vboxnet0", net.ParseIP("192.168.56.1")},
		{"vEthernet (Default Switch)", net.ParseIP("172.20.160.1")},
		{"cni0", net.ParseIP("10.244.0.1")},
		{"flannel.1", net.ParseIP("10.244.0.0")},
		{"podman0", net.ParseIP("10.88.0.1")},
		{"VirtualBox Host-Only Network #2", net.ParseIP("192.168.57.1")},
		{"VMware Network Adapter VMnet8", net.ParseIP("192.168.80.1")},
	})
	want := []string{"192.168.1.20", "192.168.8.1", "10.0.0.5", "192.168.2.1", "192.168.31.7", "172.29.0.1", "10.1.0.1"}
	if got := LANHosts(); !slices.Equal(got, want) {
		t.Fatalf("LANHosts: %v, want %v", got, want)
	}
}

// A computer whose only addresses are its containers' bridges (no network
// up, a server reached from its containers alone) still lists them: they
// are where its guests reach the gateway, and an empty list says it has no
// address at all.
func TestLANHostsBridgesWhenThereIsNothingElse(t *testing.T) {
	t.Setenv("MAGPIE_PUBLIC_URL", "")
	t.Setenv("MAGPIE_ADDR", "")
	ifacesAre(t, []ifaceAddr{
		{"eth0", net.ParseIP("fe80::2")},
		{"docker0", net.ParseIP("172.17.0.1")},
		{"br-0123456789ab", net.ParseIP("172.18.0.1")},
	})
	want := []string{"172.17.0.1", "172.18.0.1"}
	if got := LANHosts(); !slices.Equal(got, want) {
		t.Fatalf("LANHosts: %v, want %v", got, want)
	}
}

func TestHostOnlyBridge(t *testing.T) {
	for _, n := range []string{"docker0", "docker_gwbridge", "br-3f2a9c000013", "cni-podman0", "podman1", "virbr0",
		"lxcbr0", "lxdbr0", "incusbr0", "vboxnet3", "vmnet8", "cni0", "flannel.1", "kube-bridge",
		"vEthernet (Default Switch)", "VirtualBox Host-Only Network", "VMware Network Adapter VMnet1"} {
		if !hostOnlyBridge(n) {
			t.Errorf("%s is a runtime's own bridge", n)
		}
	}
	for _, n := range []string{"eth0", "enp3s0", "wlan0", "en0", "br0", "br-lan", "br-3F2A9C000013", "br-3f2a9c00001", "vmbr0",
		"bridge0", "bridge100", "docker", "podman", "virbr0-nic", "vEthernet (WSL)", "vEthernet (External)",
		"Ethernet", "Wi-Fi", "tailscale0", "utun4", "wg0"} {
		if hostOnlyBridge(n) {
			t.Errorf("%s is called a runtime's own bridge", n)
		}
	}
}
