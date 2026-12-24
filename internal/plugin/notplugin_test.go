package plugin

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A package that is only a command — magpie-x-search 1.2.0's own
// package.json, an MCP stdio server with a bin and no main, exports or
// index file (#1327) — isn't added as a plugin: Add says what it is and
// where it goes instead. One on the list already (added before) says so
// when the host loads it, without a stack.
func TestCommandOnlyPackageIsNoPlugin(t *testing.T) {
	sandbox(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	abs, _ := filepath.Abs("testdata/notplugin/magpie-x-search")
	_, err := Add(ctx, abs)
	if err == nil || !strings.Contains(err.Error(), "magpie-x-search isn't an OpenCode or magpie plugin") || !strings.Contains(err.Error(), "Library › MCP servers") {
		t.Fatalf("Add = %v", err)
	}
	if l := Load().Plugins; len(l) != 0 {
		t.Fatalf("listed: %+v", l)
	}

	// added by an older magpie: the host says the same, plainly
	if err := save(List{Plugins: []Entry{{Spec: abs}}}); err != nil {
		t.Fatal(err)
	}
	Restart()
	ps, err := Plugins(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != 1 || !strings.Contains(ps[0].Error, "magpie-x-search isn't an OpenCode or magpie plugin") || !strings.Contains(ps[0].Error, "MCP servers") || strings.Contains(ps[0].Error, "    at ") {
		t.Fatalf("loaded: %+v", ps)
	}
}

// What a package that names no file still loads stays a plugin: an index
// file, main or exports; so do pi's packages and middleware, and a file.
func TestNotPluginKeepsPlugins(t *testing.T) {
	sandbox(t)
	pkg := func(json string, files ...string) string {
		d := t.TempDir()
		if err := os.WriteFile(filepath.Join(d, "package.json"), []byte(json), 0o644); err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			if err := os.WriteFile(filepath.Join(d, f), []byte("export default {}\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return d
	}
	for name, d := range map[string]string{
		"index.mjs":  pkg(`{"name":"a","bin":{"a":"cli.js"}}`, "index.mjs"),
		"main":       pkg(`{"name":"b","main":"dist/x.js"}`),
		"exports":    pkg(`{"name":"c","exports":{"./server":"./s.js"}}`),
		"middleware": pkg(`{"name":"d","magpie":{"middleware":"d.middleware.js"}}`),
		"pi":         pkg(`{"name":"e","pi":{"extensions":["./x.ts"]},"peerDependencies":{"@earendil-works/pi-coding-agent":"*"}}`),
	} {
		if err := notPlugin(d); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if abs, _ := filepath.Abs("testdata/fake/index.js"); notPlugin(abs) != nil {
		t.Error("a file")
	}
}

// commandMain is a command's own file as npm's orca has it: it reads its
// arguments and ends the process, and its words and comments speak of
// exporting and of this.
const commandMain = `#!/usr/bin/env node
const { basename } = require('path')
const BAD = 'Unrecognized command. Run pictures --help for more info'
const HELP = 'Usage: pictures <command>: one route per available export component'
// Check if this is a standalone installation
if (process.argv[2] === 'graph') {
  console.log(basename(process.argv[3]))
} else {
  console.log(process.argv.length > 2 ? BAD : HELP)
  process.exit(1)
}
`

// A command whose package names it as main too, npm's orca (meetingzw on
// X), was installed as a plugin and ended every plugin's process. It is
// refused before it is ever run, and nothing of it stays on the list.
func TestCommandAsMainIsNoPlugin(t *testing.T) {
	sandbox(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	d := exitPlugin(t, "pictures", "", "bin/main.js", commandMain,
		"package.json", `{"name":"pictures","version":"1.3.1","description":"Image-exporting utilities","main":"./bin/main.js","bin":{"pictures":"./bin/pictures.js"}}`)
	if err := os.Remove(filepath.Join(d, "index.js")); err != nil {
		t.Fatal(err)
	}
	_, err := Add(ctx, d)
	if err == nil || !strings.Contains(err.Error(), "pictures isn't an OpenCode or magpie plugin: it is a command (bin)") || !strings.Contains(err.Error(), "Library › MCP servers") {
		t.Fatalf("Add = %v", err)
	}
	if l := Load().Plugins; len(l) != 0 {
		t.Fatalf("listed: %+v", l)
	}
}

// Anything that could be a plugin of an odd shape is added: a command
// beside it, however its main gives its exports or whatever else its
// package says of itself.
func TestCommandBesidePluginIsKept(t *testing.T) {
	sandbox(t)
	pkg := func(js, more string) string {
		d := t.TempDir()
		for f, b := range map[string]string{
			"package.json": `{"name":"odd","bin":{"odd":"cli.js"},"main":"main.js"` + more + `}`,
			"main.js":      js,
		} {
			if err := os.WriteFile(filepath.Join(d, f), []byte(b), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return d
	}
	for _, js := range []string{
		"exports.P = async () => ({})",
		"module.exports = async () => ({})",
		"var a=async()=>({});0&&(module.exports={a});",
		"this.P = async () => ({})",
		"(function (root) { root.P = async () => ({}) })(this)",
		"(function () { this.P = async () => ({}) }).call(\n  this\n)",
		"const P=async()=>({});export{P as default}",
		"export*from'./p.js'",
		"export default async () => ({})",
		"export async function P() { return {} }",
		"export const P = async () => ({})",
		"define(['exports'], (e) => { e.P = async () => ({}) })",
		"eval(require('fs').readFileSync(__dirname + '/p.txt', 'utf8'))",
		"", // nothing to judge by
	} {
		if err := notPlugin(pkg(js, "")); err != nil {
			t.Errorf("%s: %v", js, err)
		}
	}
	for _, more := range []string{
		`,"keywords":["OpenCode"]`, `,"oc-plugin":["server"]`, `,"peerDependencies":{"@opencode-ai/plugin":"*"}`, `,"magpie":{"name":"Odd"}`,
		`,"module":"main.mjs"`, `,"exports":{"./server":"./s.js"}`, `,"main":"./lib"`, `,"main":"gone.js"`,
	} {
		if err := notPlugin(pkg(commandMain, more)); err != nil {
			t.Errorf("%s: %v", more, err)
		}
	}
	if err := notPlugin(pkg(commandMain, "")); err == nil {
		t.Error("the same package with none of these is a command, and isn't refused")
	}
}
