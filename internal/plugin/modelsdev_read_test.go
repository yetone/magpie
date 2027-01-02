package plugin

import (
	"bytes"
	"context"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// TestHostParsesOnlyItsProvidersOfModelsDev: host.js read the whole
// models.dev catalog (~7 MB) into objects at every start, and again for
// each provider asked of that it hadn't kept, to take a few providers'
// entries. It finds those by their bytes, a piece of the catalog at a time,
// and parses nothing else, in the catalog magpie is built with; each entry
// is what a whole parse gives, wherever a piece ends. A catalog written
// another way is still read, one half written is unknown, and a provider
// the catalog hasn't is known to be missing without another read.
func TestHostParsesOnlyItsProvidersOfModelsDev(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node on PATH")
	}
	bundled, err := filepath.Abs("../catalog/bundled/api.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "-e", modelsDevReadJS, filepath.Join(t.TempDir(), "models.json"), bundled)
	cmd.Stdin = bytes.NewReader(hostJS)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

const modelsDevReadJS = `
const assert = require('node:assert/strict')
const realFs = require('node:fs')
const vm = require('node:vm')
const source = realFs.readFileSync(0, 'utf8')
const start = source.indexOf('let modelsDev\n')
const end = source.indexOf('function cost(', start)
assert.ok(start >= 0 && end > start, 'production section exists')
const [path, bundled] = process.argv.slice(1)
const whole = require('node:zlib').gunzipSync(realFs.readFileSync(bundled))
const all = JSON.parse(whole.toString('utf8'))
let reads = 0, wholes = 0, parsed = 0, most = 0, short = Infinity
const fs = {
  ...realFs,
  openSync: (...a) => { reads++; return realFs.openSync(...a) },
  readFileSync: (...a) => { wholes++; return realFs.readFileSync(...a) },
  // a read may give fewer bytes than asked for
  readSync: (fd, b, at, n, from) => { most = Math.max(most, b.length); return realFs.readSync(fd, b, at, Math.min(n, short), from) },
}
const json = { parse: (s) => { parsed += s.length; return JSON.parse(s) } }
const host = (piece, again) => {
  const signIns = new Map()
  let js = source.slice(start, end)
  if (piece) {
    for (const [name, n] of [['PIECE', piece], ['AGAIN', again]]) {
      const was = js
      js = js.replace(new RegExp('const CATALOG_' + name + ' = .*'), 'const CATALOG_' + name + ' = ' + n)
      assert.notEqual(js, was, name)
    }
  }
  const context = vm.createContext({ fs, modelsDevPath: path, auths: () => signIns, Buffer, JSON: json })
  vm.runInContext(js, context)
  return { signIns, run: (code) => vm.runInContext(code, context), mdev: (id) => (reads = wholes = parsed = most = 0, context.mdev(id)) }
}
const same = (got, want, what) => assert.equal(JSON.stringify(got), JSON.stringify(want), what)
let at = Date.now() - 3600e3
const write = (b) => { realFs.writeFileSync(path, b); realFs.utimesSync(path, new Date(at), new Date(at += 1000)) }

// every provider of the catalog magpie is built with, in one host
write(whole)
const ids = Object.keys(all)
assert.ok(ids.length > 100 && ids.includes('openai'), 'the bundled catalog is models.dev')
let h = host()
same([...h.run('const fd = fs.openSync(modelsDevPath); const found = catalogAt(fd); fs.closeSync(fd); found.keys()')], ids, 'the providers found')
for (const id of ids) same(h.mdev(id)[id], all[id], id)

// a start parses its own providers' entries and no more, in one read
h = host()
h.signIns.set('openai', {})
h.signIns.set('not-in-the-catalog', {})
const md = h.mdev()
same(md, { openai: all.openai }, 'the entries kept')
assert.equal(reads, 1)
assert.equal(wholes, 0, 'the catalog is read whole')
assert.ok(parsed > 0 && parsed < whole.length / 20, 'parsed ' + parsed + ' of ' + whole.length + ' bytes')
assert.ok(most > 0 && most < whole.length / 20, 'held ' + most + ' of ' + whole.length + ' bytes at once')
// asked again: nothing is read
assert.equal(h.mdev(), md)
assert.equal(h.mdev('openai'), md)
assert.equal(reads, 0)
const openai = md.openai
// one it didn't keep: read into the same catalog
assert.equal(h.mdev('anthropic'), md)
same(md.anthropic, all.anthropic, 'a provider asked for later')
assert.equal(md.openai, openai, 'an entry kept is parsed again')
assert.equal(reads, 1)
// one the catalog hasn't: known without a read
assert.equal(h.mdev('nobody'), md)
assert.ok(!('nobody' in md))
assert.equal(reads, 0, 'a provider the catalog has not is looked for in the file again')

// wherever a piece ends, and however few bytes a read gives
const entry = (id, more) => ({ id, env: ['K'], npm: 'n', name: 'N', models: { m: { id: 'm', name: 'M' } }, ...more })
const few = { first: entry('first'), openai: entry('openai', { name: 'Ä}"{' }), 'a-much-longer-id': entry('a-much-longer-id', { doc: 'x'.repeat(150) }), last: entry('last') }
write(JSON.stringify(few))
for (let piece = 65; piece < 800; piece++) {
  short = piece % 3 ? Infinity : piece % 50 + 1
  const g = host(piece, 64)
  same(g.mdev('openai').openai, few.openai, 'in pieces of ' + piece)
  assert.equal(wholes, 0, 'not found in pieces of ' + piece)
  same([...g.run('modelsDevIds.keys()')], Object.keys(few), 'the providers in pieces of ' + piece)
  for (const id of Object.keys(few)) same(g.mdev(id)[id], few[id], id + ' in pieces of ' + piece)
}
short = Infinity

// the file written again: read again, the new entries
write(JSON.stringify({ openai: entry('openai'), nobody: entry('nobody') }))
same(h.mdev(), { openai: entry('openai'), nobody: entry('nobody') }, 'the catalog written again')
assert.equal(reads, 1)

// half written, wherever it is cut: what was read before stays, and the
// file is read again once it is whole, in the same mtime
const two = Buffer.from(JSON.stringify({ openai: entry('openai', { name: 'Ä}"{' }), anthropic: entry('anthropic', { doc: 'x' }) }))
for (let n = 0; n < two.length; n++) {
  write(two.subarray(0, n))
  const before = h.mdev()
  same(before.openai, entry('openai'), 'cut at ' + n)
  if (n % 50) continue
  at -= 1000
  write(two)
  same(h.mdev().openai, entry('openai', { name: 'Ä}"{' }), 'whole again after ' + n)
  write(JSON.stringify({ openai: entry('openai'), nobody: entry('nobody') }))
  h.mdev()
}

// whatever a catalog looks like, its entries are a whole parse's
const odd = {
  plain: entry('openai'),
  'a key that is not the id': entry('other'),
  'a key as long as the id': entry('opened'),
  'no env': { id: 'openai', name: 'N', models: { m: { id: 'm' } } },
  'no models': { id: 'openai', env: [] },
  'env later': { id: 'openai', name: 'N', env: [], models: {} },
  'a model with an env': entry('openai', { models: { m: { id: 'm', env: ['X'] } } }),
  'a model like a provider': entry('openai', { models: { anthropic: entry('anthropic') } }),
  'its bytes in a string': entry('openai', { name: '"anthropic":{"id":"anthropic","env":[],"models":{}}' }),
  'braces and quotes in strings': entry('openai', { name: '}{"\\', doc: '\\"}' }),
  null: null,
}
for (const [what, v] of Object.entries(odd)) {
  for (const catalog of [{ openai: v }, { first: entry('first'), openai: v }, { openai: v, last: entry('last') }, { first: entry('first'), openai: v, last: entry('last') },
    { 'q"uote': entry('q"uote'), openai: v }, { openai: v, 'back\\slash': entry('back\\slash') }]) {
    for (const s of [JSON.stringify(catalog), JSON.stringify(catalog) + '\n', JSON.stringify(catalog, null, 2), ' ' + JSON.stringify(catalog)]) {
      write(s)
      for (const id of ['openai', 'anthropic', 'first', 'last', 'q"uote', 'back\\slash', 'm', 'id', 'opened']) {
        const got = host().mdev(id)
        assert.equal(Object.hasOwn(got, id), Object.hasOwn(catalog, id), what + ': ' + id + ' in ' + s)
        same(got[id], catalog[id], what + ': ' + id + ' in ' + s)
      }
    }
  }
}
// one provider twice: the last, as a parse has it
const twice = '{"openai":' + JSON.stringify(entry('openai')) + ',"openai":' + JSON.stringify(entry('openai', { name: 'later' })) + '}'
write(twice)
same(host().mdev('openai').openai, JSON.parse(twice).openai, 'a provider twice')
// not a catalog at all
for (const s of ['', 'null', '[]', '{}', '"x"', '}', '{"openai":{"id":"openai","env":[],"models":{}}}x', 'x"openai":{"id":"openai","env":[],"models":{}}}']) {
  write(s)
  same(host().mdev('openai'), {}, 'from ' + s)
}
realFs.rmSync(path)
same(host().mdev('openai'), {}, 'no file')
`
