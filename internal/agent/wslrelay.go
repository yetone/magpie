package agent

import (
	"errors"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/update"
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
//
// Either relay takes a connection at once and tries Windows' address
// again for wslRelayHold seconds, half a second apart: the Antigravity
// app's language server asks for its models once, at its first status,
// and a refused ask leaves it on its built-in models until it starts
// again, while an ask that waits gets them (2.40.0, with the gateway up
// 8 seconds late; one its caller gave up on is asked again). After WSL or the computer starts, the
// gateway listens on WSL's new adapter only within wslWatch of it
// coming up, and magpie itself may start after the app.
const wslRelayPerl = `$SIG{CHLD}=q{IGNORE}; my ($p,$to)=@ARGV; ` +
	`my $l=IO::Socket::INET->new(LocalAddr=>q{127.0.0.1},LocalPort=>$p,Listen=>64,ReuseAddr=>1) or exit 4; ` +
	`sub cp { my ($x,$y)=@_; my $buf; while (1) { my $n=sysread($x,$buf,65536); last unless $n; my $o=0; ` +
	`while ($o<$n) { my $w=syswrite($y,$buf,$n-$o,$o); return unless defined $w; $o+=$w } } shutdown($y,1) } ` +
	`while (1) { my $c=$l->accept or next; my $k=fork; next unless defined $k; if ($k) { close $c; next } close $l; ` +
	`my $u; my $e=time+` + wslRelayHold + `; until ($u=IO::Socket::INET->new(PeerAddr=>$to,Timeout=>5)) { exit 1 if time>=$e; select(undef,undef,undef,0.5) } ` +
	`if (fork) { cp($c,$u) } else { cp($u,$c) } exit 0 }`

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
	`if command -v socat >/dev/null 2>&1; then c=socat; setsid socat TCP-LISTEN:$port,bind=127.0.0.1,reuseaddr,fork TCP:$to,connect-timeout=5,retry=` + wslRelayRetries + `,interval=0.5 </dev/null >/dev/null 2>&1 & pid=$!; ` +
	`elif command -v perl >/dev/null 2>&1; then c=perl; setsid perl -MIO::Socket::INET -e '` + wslRelayPerl + `' "$port" "$to" </dev/null >/dev/null 2>&1 & pid=$!; ` +
	`else echo "neither socat nor perl is installed in the distro (sudo apt install socat)"; exit 3; fi; sleep 0.5; ` +
	`if [ "$(cat /proc/$pid/comm 2>/dev/null)" = "$c" ]; then echo "$pid $to" > "$pf"; exit 0; fi; ` +
	`echo "$c couldn't listen on 127.0.0.1:$port there (taken by another program?)"; exit 4`

// wslRelayHold is how long, in seconds, a connection to the relay waits
// for the gateway to answer at Windows' address; wslRelayRetries is
// socat's tries in it, half a second apart.
const (
	wslRelayHold    = "15"
	wslRelayRetries = "30"
)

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

// what is said of a distro's relay, Antigravity's Check its own
// (antigravityRelayErr)
var (
	noticeRelayFailed = newNotice("the relay to magpie's gateway in WSL {distro}: {error}")
	noticeRelayMoved  = newNotice("the relay to magpie's gateway in WSL {distro} leads to {url}, not {want} (WSL restarted).")
)

// wslRelay starts the relay in distro name on port to to, kept in file,
// or stops it for to "". others are the other agents' files, whose relay
// to the same place serves this one too.
func wslRelay(name, port, to, file string, others ...string) error {
	out, err := wslRelayRun(name, append([]string{port, to, file}, others...)...)
	if err != nil {
		if said := strings.TrimSpace(string(out)); said != "" {
			return errors.New(noticeRelayFailed.say("distro", name, "error", strings.Join(strings.Fields(said), " ")))
		}
		return errors.New(noticeRelayFailed.say("distro", name, "error", err.Error()))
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
	} else {
		antigravityHook(d, to)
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
		return noticeRelayMoved.say("distro", d.Name, "url", r.to, "want", to)
	}
	return ""
}

// After WSL or the computer restarts, the relay is gone, and the app
// starts its language server in the distro before magpie's watch starts
// the relay again: that server asked for its models through no relay,
// and stayed on its built-in ones until the user switched the app to
// Windows and back (CyberCaius on Discord). So magpie leaves the relay's
// start in the distro, where the app runs it itself: before each start
// of its server, the app reads the user's login shell's environment
// there (dist/wsl.js, buildWslLoginEnvProbeScript), with
// ANTIGRAVITY_RESOLVING_ENVIRONMENT=1 set, and the block magpie puts in
// the shells' profiles starts the relay then, from the script beside the
// relay's file (antigravityHookScript). It does nothing in any other
// shell, nor once the distro's config.json no longer names the relay.

// antigravityHookFile is the script under the distro's $HOME, and
// antigravityHookName the profiles' block that runs it.
const (
	antigravityHookFile = ".antigravity-server/magpie-relay.sh"
	antigravityHookName = "antigravity-relay"
)

// antigravityHookScript starts the relay on port to to, as wslRelay does,
// while the distro's config.json names it. follow: to is Windows' address
// on the WSL network as the distro's default route names it, which a
// restart of WSL can move, so the route then is taken.
func antigravityHookScript(port, to string, follow bool) string {
	q := func(v string) string { return "'" + strings.ReplaceAll(v, "'", `'\''`) + "'" }
	s := "# magpie: the relay to its gateway for the Antigravity app's language\n" +
		"# server, started as the app reads this distro's environment (the block\n" +
		"# magpie antigravity-relay in the shells' profiles)\n" +
		"port=" + q(port) + "; to=" + q(to) + "\n" +
		`grep -qsF "http://127.0.0.1:$port" "$HOME/.gemini/config/config.json" || exit 0` + "\n"
	if follow {
		s += `r=$(ip route show default 2>/dev/null | awk '{print $3; exit}'); [ -n "$r" ] && to="$r:$port"` + "\n"
	}
	return s + `set -- "$port" "$to" ` + antigravityRelayFile + " " + scienceRelayFile + "\n" + wslRelayScript + "\n"
}

// antigravityHookBlock is the profiles' block for a shell of kind.
func antigravityHookBlock(kind string) string {
	const f = "$HOME/" + antigravityHookFile
	if kind == "fish" {
		return `if test "$ANTIGRAVITY_RESOLVING_ENVIRONMENT" = 1; and test -f "` + f + `"` + "\n" +
			`    sh "` + f + `" </dev/null >/dev/null 2>&1` + "\nend"
	}
	return `if [ "${ANTIGRAVITY_RESOLVING_ENVIRONMENT:-}" = 1 ] && [ -f "` + f + `" ]; then sh "` + f + `" </dev/null >/dev/null 2>&1; fi`
}

// antigravityHooks is the script this magpie last left in each distro,
// "" for none: a profile is read again only when that changes.
var antigravityHooks = struct {
	sync.Mutex
	m map[string]string
}{m: map[string]string{}}

// antigravityHook leaves the relay's start to the app in distro d, the
// relay leading to to (antigravityHookScript).
func antigravityHook(d distro, to string) {
	_, port, _ := net.SplitHostPort(to)
	follow := d.Net != "bridged" && d.host() == d.Gateway && gateway.OnWSLNet(d.Gateway)
	antigravityHookSet(d, antigravityHookScript(port, to, follow))
}

// antigravityUnhook takes the relay's start out of distro d.
func antigravityUnhook(d distro) { antigravityHookSet(d, "") }

func antigravityHookSet(d distro, script string) {
	antigravityHooks.Lock()
	defer antigravityHooks.Unlock()
	if was, ok := antigravityHooks.m[d.Name]; ok && was == script {
		return
	}
	at := d.place("antigravity@wsl:" + d.Name)
	file := at.join(filepath.FromSlash(antigravityHookFile))
	if *at.unreached != nil {
		return
	}
	var err error
	if script != "" {
		if err = os.MkdirAll(filepath.Dir(file), 0o755); err == nil {
			err = edit.WriteAtomic(file, []byte(script))
		}
		if err == nil {
			_, err = update.ShellFunctionAt(agyDistroProfiles(at), antigravityHookName, antigravityHookBlock)
		}
	} else {
		err = update.DropShellFunctionAt(agyDistroProfiles(at), antigravityHookName)
		if rm := os.Remove(file); err == nil && rm != nil && !os.IsNotExist(rm) {
			err = rm
		}
	}
	if err != nil {
		log.Printf("antigravity: the relay's start in WSL %s: %v", d.Name, err)
		return
	}
	antigravityHooks.m[d.Name] = script
}
