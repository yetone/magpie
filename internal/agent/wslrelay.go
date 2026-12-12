package agent

import (
	"fmt"
	"log"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/gateway"
)

// A relay in a WSL distro under NAT: 127.0.0.1:<the gateway's port> there,
// led to Windows' address on the WSL network, which the gateway listens on
// while it is on loopback. For an agent there that takes http only to a
// loopback address: Claude Science's daemon (claudescience_wsl.go), and
// the Antigravity app's language server, which ignores a gateway at any
// other http address (its log: `uses plain http to a non-loopback host;
// use https`) and so asks for a Google sign-in (antigravityIn).

// wslRelayPerl is the relay where the distro has no socat: perl is
// perl-base, there on every Debian and Ubuntu. Each connection is a fork
// of its own, one more for each way. No single quote in it: the script
// quotes it so.
const wslRelayPerl = `$SIG{CHLD}=q{IGNORE}; my ($p,$to)=@ARGV; ` +
	`my $l=IO::Socket::INET->new(LocalAddr=>q{127.0.0.1},LocalPort=>$p,Listen=>64,ReuseAddr=>1) or exit 4; ` +
	`sub cp { my ($x,$y)=@_; my $buf; while (1) { my $n=sysread($x,$buf,65536); last unless $n; my $o=0; ` +
	`while ($o<$n) { my $w=syswrite($y,$buf,$n-$o,$o); return unless defined $w; $o+=$w } } shutdown($y,1) } ` +
	`while (1) { my $c=$l->accept or next; my $k=fork; next unless defined $k; if ($k) { close $c; next } close $l; ` +
	`my $u=IO::Socket::INET->new(PeerAddr=>$to,Timeout=>10) or exit 1; if (fork) { cp($c,$u) } else { cp($u,$c) } exit 0 }`

// wslRelayScript starts the relay: $1 is the port it listens on at
// 127.0.0.1, $2 where it leads ("": stop it), $3 the file under $HOME its
// pid and where it leads are kept in, and the rest other agents' such
// files. One running to the same place, its own or another's, is left
// running (they share the port); one of its own to another place
// (Windows' address moved with a restart of WSL) is stopped first, with
// the connections it forked (its own process group, as setsid starts it).
// A pid in a file is taken for a relay only while /proc says it is socat
// or perl.
const wslRelayScript = `port=$1; to=$2; pf="$HOME/$3"; shift 3; ` +
	`alive() { pid=; was=; [ -r "$1" ] && read -r pid was < "$1"; [ -n "$pid" ] || return 1; case "$(cat /proc/$pid/comm 2>/dev/null)" in socat|perl) return 0;; esac; return 1; }; ` +
	`if alive "$pf"; then [ "$was" = "$to" ] && exit 0; kill -TERM -"$pid" 2>/dev/null || kill "$pid" 2>/dev/null; sleep 0.3; fi; rm -f "$pf"; ` +
	`[ -z "$to" ] && exit 0; ` +
	`for o in "$@"; do if alive "$HOME/$o" && [ "$was" = "$to" ]; then exit 0; fi; done; ` +
	`mkdir -p "$(dirname "$pf")"; ` +
	`if command -v socat >/dev/null 2>&1; then c=socat; setsid socat TCP-LISTEN:$port,bind=127.0.0.1,reuseaddr,fork TCP:$to </dev/null >/dev/null 2>&1 & pid=$!; ` +
	`elif command -v perl >/dev/null 2>&1; then c=perl; setsid perl -MIO::Socket::INET -e '` + wslRelayPerl + `' "$port" "$to" </dev/null >/dev/null 2>&1 & pid=$!; ` +
	`else echo "neither socat nor perl is installed in the distro (sudo apt install socat)"; exit 3; fi; sleep 0.5; ` +
	`if [ "$(cat /proc/$pid/comm 2>/dev/null)" = "$c" ]; then echo "$pid $to" > "$pf"; exit 0; fi; ` +
	`echo "$c couldn't listen on 127.0.0.1:$port there (taken by another program?)"; exit 4`

// The files under the distro's $HOME each agent's relay is kept in.
const (
	scienceRelayFile     = ".claude-science/magpie-relay"
	antigravityRelayFile = ".antigravity-server/magpie-relay"
)

// relayed is whether an agent in the distro that takes http only to
// loopback is given a relay: under NAT, where its 127.0.0.1 isn't
// Windows'.
func (d distro) relayed() bool { return !d.Mirrored && d.Gateway != "" }

// wslRelayRun runs the relay script in distro name; a var for tests.
var wslRelayRun = func(name string, args ...string) ([]byte, error) {
	return scienceWSLRun(name, 30*time.Second, wslRelayScript, args...)
}

// wslRelay starts the relay in distro name on port to to, kept in file,
// or stops it for to "". others are the other agents' files, whose relay
// to the same place serves this one too.
func wslRelay(name, port, to, file string, others ...string) error {
	out, err := wslRelayRun(name, append([]string{port, to, file}, others...)...)
	if err != nil {
		if said := strings.TrimSpace(string(out)); said != "" {
			return fmt.Errorf("the relay to magpie's gateway in WSL %s: %s", name, said)
		}
		return fmt.Errorf("the relay to magpie's gateway in WSL %s: %w", name, err)
	}
	return nil
}

// antigravityRelays is what the Antigravity app's relay last did in each
// distro: where it leads, when, and what went wrong ("": it runs).
var antigravityRelays = struct {
	sync.Mutex
	m map[string]relayRun
}{m: map[string]relayRun{}}

type relayRun struct {
	to  string
	at  time.Time
	err string
}

// antigravityRelayAgain is how long a relay started, or that failed to,
// isn't tried again but for a pick: every round of SyncCatalog and the
// watch ask for it.
var antigravityRelayAgain = 30 * time.Second

// antigravityRelay starts the Antigravity app's relay in distro d, unless
// it was tried to the same place within antigravityRelayAgain and now
// isn't a pick. What went wrong is logged and said on the distro's row
// (antigravityRelayErr); the file names the relay all the same, as the
// language server ignores Windows' address, the one other way there.
func antigravityRelay(d distro, pick bool) {
	to := net.JoinHostPort(d.host(), gateway.Port())
	antigravityRelays.Lock()
	r, ok := antigravityRelays.m[d.Name]
	antigravityRelays.Unlock()
	if !pick && ok && r.to == to && time.Since(r.at) < antigravityRelayAgain {
		return
	}
	r = relayRun{to: to, at: time.Now()}
	if err := wslRelay(d.Name, gateway.Port(), to, antigravityRelayFile, scienceRelayFile); err != nil {
		r.err = err.Error()
		log.Printf("antigravity: %v", err)
	}
	antigravityRelays.Lock()
	antigravityRelays.m[d.Name] = r
	antigravityRelays.Unlock()
}

// antigravityRelayErr is what went wrong the last time the Antigravity
// app's relay was started in distro d, or that it leads where Windows'
// address was before WSL restarted; "" when it runs, or wasn't started
// since magpie started (a sync starts it).
func antigravityRelayErr(d distro) string {
	antigravityRelays.Lock()
	r, ok := antigravityRelays.m[d.Name]
	antigravityRelays.Unlock()
	if !ok {
		return ""
	}
	if r.err != "" {
		return r.err
	}
	if to := net.JoinHostPort(d.host(), gateway.Port()); r.to != to {
		return "the relay to magpie's gateway in WSL " + d.Name + " leads to " + r.to + ", not " + to + " (WSL restarted)"
	}
	return ""
}
