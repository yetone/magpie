package cli

import (
	"context"
	"errors"
	"net"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/daemon"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/gui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/ownenv"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/stats"
	fmt "github.com/yetone/magpie/internal/termsafe/termfmt"
)

// webAddr is where `magpie web` listens unless told: beside the gateway.
const webAddr = "127.0.0.1:3430"

// webCmd: magpie web [--addr host:port] [--lan] [--no-open] [--gateway]
// [--tls-cert <file> --tls-key <file>] —
// the app's window in a browser, for a computer that can't show the app;
// --gateway shows it in gateway mode (gui.WebGateway) unless Settings says
// otherwise; with a certificate the page and the gateway are HTTPS to
// other computers.
func webCmd(args []string) error {
	if len(args) > 0 && args[0] == "link" {
		return webLinkCmd(args[1:])
	}
	args, err := tlsFlags(args)
	if err != nil {
		return err
	}
	addr, lan, open := webAddr, false, true
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--addr" && i+1 < len(args):
			i++
			addr = args[i]
		case strings.HasPrefix(a, "--addr="):
			addr = strings.TrimPrefix(a, "--addr=")
		case a == "--lan":
			lan = true
		case a == "--no-open":
			open = false
		case a == "--gateway":
			gui.WebGateway.Store(true)
		default:
			return fmt.Errorf("magpie web: unknown %q · magpie web [--addr host:port] [--lan] [--no-open] [--gateway] [--tls-cert <file> --tls-key <file>], MAGPIE_WEB_KEY to keep one key", a)
		}
	}
	if lan && addr == webAddr {
		_, port, _ := net.SplitHostPort(webAddr)
		addr = "0.0.0.0:" + port
	}
	// the service serves the page already: its own, beside the gateway
	// it serves, is the one to open
	if a, k := daemon.Web(); a != "" && gateway.ServedBy().Running {
		link := webLink(a, k)
		fmt.Println(green.Render("●"), "the magpie service serves this page:", bold.Render(link))
		fmt.Println(muted.Render("  magpie daemon web off turns it off"))
		if open {
			openInBrowser(link)
		}
		return nil
	}
	// the app serves this page on this port already (Settings › Network
	// and sharing › Browser access): its own is the one to open
	if a, k := gui.AppPage(); a != "" && samePort(a, addr) && answers(a) {
		link := webLink(a, k)
		fmt.Println(green.Render("●"), "the magpie app serves this page:", bold.Render(link))
		fmt.Println(muted.Render("  Settings › Network and sharing › Browser access turns it off"))
		if open {
			openInBrowser(link)
		}
		return nil
	}
	// what this page's gateway starts (agents, MCP servers) gets the node a
	// version manager put on PATH only in the shell's profile, as the app's
	// does: a service or autostart has none of it (#3803)
	proc.UserPath()
	// a container's `magpie web` (the Docker docs' command) is its PID 1
	// as `magpie serve` is, and is left the processes its children leave
	// behind: a plugin's backend whose host ended stayed <defunct>, and
	// the plugin took it for still running (swang20201 on X)
	proc.KeepReaping(context.Background())
	softMemoryLimit() // a 2 GiB server's daemon, held under its memory (KoiLx0 on X)
	w, err := gui.StartWeb(addr, version)
	if err != nil {
		return err
	}
	// a SIGTERM drains, as serve's (serve_drain.go)
	defer stopGatewayOnSignalAs(func(sig os.Signal) {
		drainOnSignal(gui.ServedGateway(), sig)
		w.Close()
	})()
	if w.ServesGateway() {
		// a Remote magpie's skills and prompts, as the app's KeepLinked
		// reads them (frankittee); another magpie serving the gateway
		// (the app, the service) reads them itself
		go library.KeepBorrowing(context.Background(), 30*time.Second)
	} else {
		// another magpie has the gateway (the service, magpie serve, the
		// app): this page shows its settings and accounts, read from the
		// same files, and takes the gateway up when that one stops
		o := gateway.ServedBy()
		who := "another magpie"
		if o.Version != "" {
			who += " (" + o.Version + ")"
		}
		fmt.Println(muted.Render("  the gateway on " + gateway.URL() + " is served by " + who + "; this page shows the same settings and accounts, and serves the gateway once that one stops"))
		if st, err := daemon.Get(); err == nil && st.Running {
			fmt.Println(muted.Render("  to have the service serve this page itself: magpie daemon web on"))
		}
	}
	printWeb(w)
	if open {
		openInBrowser(w.Link)
	}
	return w.Wait()
}

// samePort: a and b (host:port) name one port.
func samePort(a, b string) bool {
	_, pa, ea := net.SplitHostPort(a)
	_, pb, eb := net.SplitHostPort(b)
	return ea == nil && eb == nil && pa == pb
}

// answers: something listens on addr's port on this computer.
func answers(addr string) bool {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	c, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", port), 500*time.Millisecond)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// webLinkCmd: magpie web link [--addr host:port] — the page's link with
// its key, for a page whose log leaves the key out (keyLeftOut): the
// service's page, the app's, or the one MAGPIE_WEB_KEY is the key of, on
// --addr. A key made for one run is only in what that run printed.
func webLinkCmd(args []string) error {
	addr, given := webAddr, false
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--addr" && i+1 < len(args):
			i++
			addr, given = args[i], true
		case strings.HasPrefix(a, "--addr="):
			addr, given = strings.TrimPrefix(a, "--addr="), true
		default:
			return fmt.Errorf("magpie web link: unknown %q · magpie web link [--addr host:port]", a)
		}
	}
	if _, _, err := net.SplitHostPort(addr); err != nil {
		return fmt.Errorf("magpie web link: --addr takes host:port, not %q", addr)
	}
	if a, k := daemon.Web(); a != "" && (!given || samePort(a, addr)) {
		printDaemonWeb(a, k)
		return nil
	}
	if a, k := gui.AppPage(); a != "" && (!given || samePort(a, addr)) && answers(a) {
		printDaemonWeb(a, k)
		return nil
	}
	k := ownenv.Get(ownenv.WebKey)
	if k == "" {
		return errors.New("magpie web link: MAGPIE_WEB_KEY isn't set here, and a key made for one run is only in what that run printed; start magpie web with MAGPIE_WEB_KEY to keep one key")
	}
	if err := gui.CheckWebKey(k); err != nil {
		return err
	}
	printDaemonWeb(addr, k)
	return nil
}

// stdoutKept: what is printed is kept by something else that others may
// read: a file, a journal, or a container's log, which has it even with a
// terminal given to the container (compose's tty: true).
var stdoutKept = func() bool { return !isTerminal(os.Stdout) || gateway.InContainer() }

// keyLeftOut: the page's key isn't printed as it starts. Anyone with it can
// change magpie and see its keys, and a log is kept, copied and pasted into
// reports. Only MAGPIE_WEB_KEY's, which `magpie web link` prints again: a
// key made for one run is nowhere else.
func keyLeftOut() bool { return ownenv.Get(ownenv.WebKey) != "" && stdoutKept() }

// webLinkHint is the command that prints the link of the page on addr.
func webLinkHint(addr string) string {
	cmd := "magpie web link"
	_, port, _ := net.SplitHostPort(addr)
	if gateway.InContainer() {
		cmd = "docker exec <container> " + cmd
		if port != "3430" {
			cmd += " --addr 127.0.0.1:" + port
		}
	} else if addr != webAddr {
		cmd += " --addr " + addr
	}
	return cmd
}

// printWeb prints where a started page is, and what its link carries.
func printWeb(w *gui.Web) {
	at := strings.Index(w.Link, "/?k=")
	link, key := w.Link, w.Link[at:]
	hidden := keyLeftOut()
	if hidden {
		link, key = w.Link[:at]+"/", "/"
	}
	fmt.Println(green.Render("●"), "magpie web on", bold.Render(link))
	if w.BoxLink != "" {
		fmt.Println(muted.Render("  the LazyCat box's administrators, signed in to the box, open"), w.BoxLink, muted.Render("without the key"))
	}
	if l := tlsLine(); l != "" {
		fmt.Println(l)
	}
	host, port, _ := net.SplitHostPort(w.Addr)
	if ip := net.ParseIP(host); ip != nil && !ip.IsLoopback() {
		for _, l := range gui.NetworkLinks(port, key) {
			fmt.Println(muted.Render("  on the network"), l)
		}
		if gateway.ContainerAddrs() {
			fmt.Println(muted.Render("  " + containerNote))
		}
		if l := containerLine(); l != "" {
			fmt.Println(l)
		}
		fmt.Println(amber.Render("!"), lanWarning())
	} else if l := proxyLink(key); l != "" {
		fmt.Println(muted.Render("  through your proxy"), l)
	}
	carries := "this run's key (MAGPIE_WEB_KEY keeps one across runs)"
	if ownenv.Get(ownenv.WebKey) != "" {
		carries = "MAGPIE_WEB_KEY"
	}
	if hidden {
		fmt.Println(muted.Render("  MAGPIE_WEB_KEY is left out of this log: " + webLinkHint(w.Addr) + " prints the link with it"))
		fmt.Println(muted.Render("  gateway " + advertisedURL() + " · Ctrl-C to stop"))
	} else {
		fmt.Println(muted.Render("  the link carries " + carries + " · gateway " + advertisedURL() + " · Ctrl-C to stop"))
	}
	if l := netfsLine(); l != "" {
		fmt.Println(l)
	}
}

// lanWarning is said wherever the page is served on the network.
func lanWarning() string {
	if gateway.TLSOn() {
		return "anyone with the link can change magpie and see its keys"
	}
	return "anyone with the link can change magpie and see its keys, and the network carries it unencrypted (--tls-cert and --tls-key serve it over https)"
}

// webLink is the link to a page served on addr with key, from this
// computer.
func webLink(addr, key string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "http://" + addr + "/?k=" + url.QueryEscape(key)
	}
	if ip := net.ParseIP(host); host == "" || ip != nil && ip.IsUnspecified() {
		host = "127.0.0.1"
	}
	// this computer may call its loopback page over plain http; any other
	// address it has is https with TLS on, as other computers see it
	scheme := "http"
	if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		scheme = gateway.Scheme()
	}
	return scheme + "://" + net.JoinHostPort(host, port) + "/?k=" + url.QueryEscape(key)
}

// proxyLink is the page's link through a reverse proxy in front of a page
// served on loopback (#1479), with the key: gui.PageAt, MAGPIE_WEB_URL
// (the page's own address there), else MAGPIE_PUBLIC_URL when it names a
// proxy. "" with neither, or a MAGPIE_WEB_URL that isn't a plain http(s)
// address.
func proxyLink(key string) string {
	if os.Getenv("MAGPIE_WEB_URL") != "" && gui.WebURL() == "" {
		return ""
	}
	if u := gui.PageAt(); u != "" {
		return u + key
	}
	return ""
}

// serveCmd: magpie serve [--web[=host:port]] — the gateway, and with
// --web magpie web's page from the same process: what the service runs
// (`magpie daemon install --web`), so the page shows the gateway that
// serves the agents, its routing included (HuanCheng on Discord).
func serveCmd(args []string) error {
	args, err := tlsFlags(args)
	if err != nil {
		return err
	}
	web := ""
	for _, a := range args {
		switch {
		case a == "--web":
			web = webAddr
		case strings.HasPrefix(a, "--web="):
			web = strings.TrimPrefix(a, "--web=")
			if _, _, err := net.SplitHostPort(web); err != nil {
				return fmt.Errorf("magpie serve: --web=%s isn't host:port", web)
			}
		default:
			return fmt.Errorf("magpie serve: unknown %q · magpie serve [--web[=host:port]] [--tls-cert <file> --tls-key <file>]", a)
		}
	}
	proc.UserPath() // as magpie web's (#3803)
	proc.KeepReaping(context.Background())
	softMemoryLimit() // as magpie web's
	if web == "" {
		return serve()
	}
	go stats.Run(version, "serve")
	// the models a Remote magpie's agents are on, as the app follows them
	go agent.KeepFollowingRemote(context.Background(), 30*time.Second)
	// and a Remote magpie's skills and prompts (frankittee)
	go library.KeepBorrowing(context.Background(), 30*time.Second)
	w, err := gui.StartWeb(web, version)
	if err != nil {
		return err
	}
	// a SIGTERM drains, as serve's (serve_drain.go)
	defer stopGatewayOnSignalAs(func(sig os.Signal) {
		drainOnSignal(gui.ServedGateway(), sig)
		w.Close()
	})()
	public := advertisedURL()
	fmt.Println(green.Render("●"), "magpie gateway on", bold.Render(gateway.URL()))
	fmt.Println(muted.Render("  OpenAI  "), public+"/v1/chat/completions", muted.Render("·"), public+"/v1/responses")
	fmt.Println(muted.Render("  Anthropic"), public+"/v1/messages")
	if l := tlsLine(); l != "" {
		fmt.Println(l)
	}
	if !w.ServesGateway() {
		fmt.Println(amber.Render("!"), "another magpie serves the gateway there: this one serves it once that one stops")
	}
	printWeb(w)
	return w.Wait()
}
