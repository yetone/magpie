package gatewaymode

import (
	"os"
	"path/filepath"
	"testing"
)

// WaiooT on X: magpie web on a cloud server, with eight agents installed
// by their official scripts, had no Agents page. A container was a
// gateway whatever was found in it, and a server that is a container (an
// LXC VPS, a Docker-based cloud box someone logs into) counted as one. A
// container is a gateway by itself only when it runs magpie as its app,
// as magpie's image does (meili145 on X); one that is a machine is
// decided by the agents found in it, as any server is.
func TestMachineContainerKeepsItsAgents(t *testing.T) {
	yes := func() bool { return true }
	for _, c := range []struct {
		name, cmdline string // PID 1's, "" for none readable
		app           bool
	}{
		{"magpie's image", "/magpie\x00serve\x00", true},
		{"the image under docker run --init", "/sbin/docker-init\x00--\x00/magpie\x00serve\x00", true},
		{"tini", "/sbin/tini\x00--\x00/usr/local/bin/magpie\x00serve\x00", true},
		{"a shell's script", "/bin/sh\x00-c\x00exec /usr/local/bin/magpie serve --gateway\x00", true},
		{"PID 1's command line unreadable", "", true},
		{"an LXC VPS", "/sbin/init\x00", false},
		{"systemd", "/usr/lib/systemd/systemd\x00--system\x00--deserialize=33\x00", false},
		{"sshd", "/usr/sbin/sshd\x00-D\x00", false},
		{"a shell", "/bin/bash\x00", false},
		{"docker run … sleep infinity", "sleep\x00infinity\x00", false},
		{"a GPU box's init", "/bin/bash\x00/init/boot/boot.sh\x00", false},
		{"a copy of magpie named otherwise", "/sbin/tini\x00--\x00/opt/magpie-linux-x64\x00serve\x00", true},
	} {
		root := t.TempDir()
		os.WriteFile(filepath.Join(root, ".dockerenv"), nil, 0o644)
		if c.cmdline != "" {
			os.MkdirAll(filepath.Join(root, "proc/1"), 0o755)
			os.WriteFile(filepath.Join(root, "proc/1/cmdline"), []byte(c.cmdline), 0o644)
		}
		box := func() bool { return appContainer(yes, root, false, "magpie-linux-x64") }
		on, why := Decide(false, box, yes)
		if want := map[bool]string{true: "container", false: ""}[c.app]; on != c.app || why != want {
			t.Errorf("%s with agents installed: on=%v why=%q, want on=%v why=%q", c.name, on, why, c.app, want)
		}
		if !c.app {
			// none installed yet: a gateway, whose Agents page says how
			on, why := Decide(false, box, func() bool { return false })
			if !on || why != "no-agents" {
				t.Errorf("%s with no agent: on=%v why=%q, want no-agents", c.name, on, why)
			}
		}
	}

	machine := t.TempDir()
	os.MkdirAll(filepath.Join(machine, "proc/1"), 0o755)
	os.WriteFile(filepath.Join(machine, "proc/1/cmdline"), []byte("/sbin/init\x00"), 0o644)
	if appContainer(func() bool { return false }, machine, true, "magpie") {
		t.Error("not a container, yet taken for magpie's")
	}
	if !appContainer(yes, machine, true, "magpie") {
		t.Error("magpie as the container's PID 1 is its app")
	}
	t.Setenv("LAZYCAT_APP_DOMAIN", "magpie.box.heiyu.space")
	if !appContainer(yes, machine, false, "magpie") {
		t.Error("a LazyCat app is magpie's container whatever PID 1 is")
	}
}
