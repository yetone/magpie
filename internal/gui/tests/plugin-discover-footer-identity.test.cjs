// A pure-memory fixture for Discover's footer. Listings answer after the
// page and are merged later; either redraw must leave the footer and its
// Write a plugin link as the same DOM nodes (#7140). A language change is
// the one redraw that makes them again.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const sourcePath = process.env.MAGPIE_PLUGINS_SOURCE ||
  path.join(__dirname, "../assets/plugins.js");
const source = fs.readFileSync(sourcePath, "utf8");
const appSource = fs.readFileSync(path.join(__dirname, "../assets/app.js"), "utf8");
let start = source.indexOf("let discoverFooter = null");
// Before the fix there was no cache variable; the same fixture still runs
// the footer function and fails on the second node's identity.
if (start < 0) start = source.indexOf("function footer()", source.indexOf("// what a plugin is to the reader"));
const end = source.indexOf("\n  // a package or a folder", start);
assert.ok(start >= 0 && end > start, "the Discover footer block is in plugins.js");
const replaceStart = appSource.indexOf("function replaceKeeping(parent, nodes) {");
const replaceEnd = appSource.indexOf("\n}\nfunction svg", replaceStart) + 2;
assert.ok(replaceStart >= 0 && replaceEnd > replaceStart, "replaceKeeping is in app.js");

class Node {
  constructor(tag, className = "", text = "") {
    this.tag = tag;
    this.className = className;
    this.textContent = text;
    this.children = [];
    this.parent = null;
    this.href = "";
    this.onclick = null;
  }

  append(...children) {
    for (const child of children) {
      child.remove();
      child.parent = this;
    }
    this.children.push(...children);
  }

  get childNodes() {
    return this.children;
  }

  get firstChild() {
    return this.children[0] || null;
  }

  get nextSibling() {
    if (!this.parent) return null;
    return this.parent.children[this.parent.children.indexOf(this) + 1] || null;
  }

  insertBefore(node, before) {
    node.remove();
    const at = before ? this.children.indexOf(before) : this.children.length;
    this.children.splice(at < 0 ? this.children.length : at, 0, node);
    node.parent = this;
    return node;
  }

  remove() {
    if (!this.parent) return;
    const at = this.parent.children.indexOf(this);
    if (at >= 0) this.parent.children.splice(at, 1);
    this.parent = null;
  }
}

const documentElement = { lang: "en" };
const document = { documentElement };
const context = vm.createContext({
  document,
  el: (tag, className, text) => new Node(tag, className, text),
  glyph: (name) => new Node("svg", name),
  SHIELD: "shield",
  OUTL: "outbound",
  t: (text) => text,
  lang: () => documentElement.lang,
  api: async () => ({}),
});

vm.runInContext(source.slice(start, end), context, { filename: sourcePath });
const dom = vm.createContext({});
vm.runInContext(appSource.slice(replaceStart, replaceEnd), dom, { filename: "app.js" });

function footer() {
  return vm.runInContext("footer()", context);
}

const body = new Node("div", "pm-body");
function draw(heading) {
  // The page's draw changes the market heading; replaceKeeping preserves the
  // footer node only when the same footer instance is offered again.
  dom.replaceKeeping(body, [new Node("div", "pm-heading", heading), footer()]);
  return body;
}

const first = draw("Subscriptions");
const firstFooter = first.children[1];
const firstLink = firstFooter.children[1];
assert.equal(firstFooter.className, "pm-foot");
assert.equal(firstLink.className, "pm-link pm-write");

const second = draw("Middleware");
assert.equal(second.children[1], firstFooter, "the footer node changed on a listings redraw");
assert.equal(second.children[1].children[1], firstLink, "the footer link changed on a listings redraw");

documentElement.lang = "zh";
const translated = draw("订阅");
assert.notEqual(translated.children[1], firstFooter, "a language change kept the old words");
assert.equal(translated.children[1].children[1].href, "https://usemagpie.ai/docs/zh/plugins");
