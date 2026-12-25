package netproxy

import (
	"bytes"
	"context"
	"encoding/xml"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/proc"
)

// toolWait is how long a tool that reads the system's proxy gets. scutil
// answers in milliseconds; one that never did held every request that
// asked for the system's proxy (#3421).
var toolWait = 10 * time.Second

// readTool runs a tool that prints the system's proxy and parses what it
// prints. A run that fails, or is ended at toolWait, is a failed read.
func readTool(parse func(string) Proxy, name string, args ...string) (Proxy, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), toolWait)
	defer cancel()
	out, err := proc.CommandContext(ctx, name, args...).Output()
	if err != nil {
		return Proxy{}, false
	}
	return parse(string(out)), true
}

// asking is the read askOnce has under way, nil for none.
var asking struct {
	sync.Mutex
	a *asked
}

type asked struct {
	done chan struct{}
	out  []byte
	ok   bool
}

// askOnce is what read answers within wait; one that hasn't by then is a
// failed read. It can't be ended as a tool is, so it is left to end, and
// until it has the next askOnce waits on it instead of starting another: a
// system that never answers holds one thread, not one more each read.
func askOnce(read func() ([]byte, bool), wait time.Duration) ([]byte, bool) {
	asking.Lock()
	a := asking.a
	if a == nil {
		a = &asked{done: make(chan struct{})}
		asking.a = a
		go func() {
			a.out, a.ok = read()
			asking.Lock()
			asking.a = nil
			asking.Unlock()
			close(a.done)
		}()
	}
	asking.Unlock()
	late := time.NewTimer(wait)
	defer late.Stop()
	select {
	case <-a.done:
		return a.out, a.ok
	case <-late.C:
		return nil, false
	}
}

// parseProxies reads the system's proxies as macOS gives them to a program
// that asks: an XML property list of the dictionary parseScutil reads as
// text, numbers and strings alone. ok is false for one it can't read.
func parseProxies(plist []byte) (p Proxy, ok bool) {
	kv := map[string]string{}
	var bypass []string
	d := xml.NewDecoder(bytes.NewReader(plist))
	var open []string // the elements the token is in
	var key string    // the top dictionary's, whose value is next
	var text []byte
	for {
		t, err := d.Token()
		if err != nil {
			return Proxy{}, false // the plist's own end ends the loop
		}
		switch t := t.(type) {
		case xml.StartElement:
			open = append(open, t.Name.Local)
			text = text[:0]
		case xml.CharData:
			text = append(text, t...)
		case xml.EndElement:
			switch in := strings.Join(open, " "); in {
			case "plist":
				return fromEntries(kv, bypass), true
			case "plist dict key":
				key = string(text)
			case "plist dict integer", "plist dict string":
				kv[key] = string(text)
			case "plist dict array string":
				if key == "ExceptionsList" {
					bypass = append(bypass, string(text))
				}
			}
			open = open[:len(open)-1]
		}
	}
}

// parseScutil reads `scutil --proxy`.
func parseScutil(out string) Proxy {
	kv := map[string]string{}
	var bypass []string
	inList := false
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if inList {
			if line == "}" {
				inList = false
			} else if _, v, ok := strings.Cut(line, " : "); ok {
				bypass = append(bypass, v)
			}
			continue
		}
		k, v, ok := strings.Cut(line, " : ")
		if !ok {
			continue
		}
		if k == "ExceptionsList" {
			inList = true
			continue
		}
		kv[k] = v
	}
	return fromEntries(kv, bypass)
}

// fromEntries is the proxy macOS' entries say (HTTPEnable, HTTPProxy,
// HTTPPort and the like). HTTPS wins over HTTP over SOCKS for URL; HTTP and
// SOCKS are each entry alone.
func fromEntries(kv map[string]string, bypass []string) Proxy {
	entry := func(key, scheme string) string {
		if kv[key+"Enable"] != "1" || kv[key+"Proxy"] == "" {
			return ""
		}
		host := kv[key+"Proxy"]
		if port := kv[key+"Port"]; port != "" {
			host = net.JoinHostPort(host, port)
		}
		return scheme + "://" + host
	}
	p := Proxy{HTTP: entry("HTTP", "http"), SOCKS: entry("SOCKS", "socks5")}
	for _, u := range []string{entry("HTTPS", "http"), p.HTTP, p.SOCKS} {
		if u != "" {
			p.URL, p.Bypass = u, bypass
			return p
		}
	}
	return Proxy{}
}
