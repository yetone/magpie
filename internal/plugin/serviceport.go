package plugin

import (
	"log"
	"maps"
	"sync"
)

// Two plugins that are on may name one port for their pages' services:
// @magpie-community/page-contributors and magpie-model-pulse both say
// 3498. The first host to start held it, and the other's page, which asks
// magpie for its port and goes to 127.0.0.1 there, showed the first
// plugin's page under its own tab (贡献墙 showing ModelPulse). So each
// service past the first on a port is given a free one of its own, the
// same one to its host (hostOptions) and to its page (RunOptions), through
// the option its page names.

// MovedService is a page service run on a port other than the one its
// plugin names: Option set to Port in the options the plugin and its
// page are given.
type MovedService struct {
	Option string
	Port   int
}

// Apply is options with the service's option set to its port, a copy;
// options as they are when m is nil.
func (m *MovedService) Apply(options map[string]any) map[string]any {
	if m == nil {
		return options
	}
	out := make(map[string]any, len(options)+1)
	maps.Copy(out, options)
	out[m.Option] = float64(m.Port)
	return out
}

// movedPorts keeps a moved service's port for this run, by spec, so its
// host restarted and its page asking again get the same one.
var movedPorts struct {
	sync.Mutex
	by map[string]int
}

// MovedServices are the plugins on in l whose page service would share a
// port with another's, and the port each runs on instead, by spec. A
// service that can't move (no option names its port) or whose port the
// user chose (an option set to another port than the package's) keeps
// it, and the rest keep theirs in plugins.json's order: the first on a
// port keeps it, a later one is moved. Two the user put on one port stay
// there, as they set it.
func MovedServices(l List) map[string]*MovedService {
	type svc struct {
		spec string
		sv   *ServiceSpec
		port int
	}
	var fixed, movable []svc
	for _, e := range l.Plugins {
		if e.Off {
			continue
		}
		w, only := Window(Target(e.Spec))
		// a page alone has no host, so no service
		if w == nil || only || w.Page == nil || w.Page.Service == nil {
			continue
		}
		sv := w.Page.Service
		s := svc{e.Spec, sv, sv.ServicePort(e.Options)}
		if sv.Option == "" || s.port != sv.Port {
			fixed = append(fixed, s)
			continue
		}
		movable = append(movable, s)
	}
	if len(movable) == 0 {
		return nil
	}
	taken := map[int]bool{}
	for _, s := range fixed {
		taken[s.port] = true
	}
	movedPorts.Lock()
	defer movedPorts.Unlock()
	if movedPorts.by == nil {
		movedPorts.by = map[string]int{}
	}
	var out map[string]*MovedService
	for _, s := range movable {
		if !taken[s.port] {
			taken[s.port] = true
			delete(movedPorts.by, s.spec)
			continue
		}
		port := movedPorts.by[s.spec]
		for i := 0; port == 0 || taken[port]; i++ {
			if i == 8 {
				port = 0
				break
			}
			p, err := freePort()
			if err != nil {
				port = 0
				break
			}
			port = p
		}
		if port == 0 {
			continue // no port to be had: it stays, as before
		}
		if movedPorts.by[s.spec] != port {
			log.Printf("plugin %s: its page's service port %d is another plugin's; it runs on %d", s.spec, s.port, port)
		}
		movedPorts.by[s.spec] = port
		taken[port] = true
		if out == nil {
			out = map[string]*MovedService{}
		}
		out[s.spec] = &MovedService{Option: s.sv.Option, Port: port}
	}
	return out
}

// RunOptions are the options the plugin at spec runs with, as its page
// is to be told them: options, with its page's service on a port of its
// own when another plugin's names the same one (MovedServices).
func RunOptions(spec string, options map[string]any) map[string]any {
	return MovedServices(Load())[spec].Apply(options)
}
