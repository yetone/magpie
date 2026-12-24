// Run with Node's test runner; no browser. Which page errors page-going.cjs
// keeps from a test (#9680): WebKit's refusal of a read the page asked for as
// it was going, and no other. page-going-browser.test.cjs asks the browsers.
const assert = require("node:assert/strict");
const { EventEmitter } = require("node:events");
const path = require("node:path");
const { test } = require("node:test");
const { goingReadsAside } = require("./page-going.cjs");
const { recordNavigationErrors } = require("./reader.cjs");

const frame = (url) => ({ url: () => url });
function open() {
  const page = new EventEmitter(), main = frame("http://magpie.test/"), told = [];
  page.mainFrame = () => main;
  goingReadsAside(page);
  recordNavigationErrors(page, "webkit", told);
  const read = (over) => ({
    message: "/magpie.test/api/groups/saved?period=30d due to access control checks.",
    stack: "Fetch API cannot load http://magpie.test/api/groups/saved?period=30d due to access control checks.\n    at read (http://magpie.test/plugins/routing/saved.js:12:5)",
    ...over,
  });
  const request = (url, over) => ({ url: () => url, isNavigationRequest: () => true, frame: () => main, ...over });
  const count = (e) => { const n = told.length; page.emit("pageerror", e); return told.length - n; };
  return { page, main, told, read, request, count };
}

test("a read refused as the page goes isn't told", () => {
  const { page, read, request, count } = open();
  page.emit("request", request("http://magpie.test/?again"));
  assert.equal(count(read()), 0);
  // the page's own #hash on its way out isn't where it is going
  page.emit("framenavigated", Object.assign(page.mainFrame(), { url: () => "http://magpie.test/#routing" }));
  assert.equal(count(read()), 0);
});

test("the same words on a page that stays are told", () => {
  const { page, main, read, request, count } = open();
  assert.equal(count(read()), 1, "nothing asked for another document");
  page.emit("request", request("http://magpie.test/api/lanes", { isNavigationRequest: () => false }));
  assert.equal(count(read()), 1, "a read of the page's isn't its next document");
  page.emit("request", request("http://magpie.test/frame", { frame: () => frame("http://magpie.test/frame") }));
  assert.equal(count(read()), 1, "a frame in it went, not the page");
  const next = request("http://magpie.test/?again#top");
  page.emit("request", next);
  Object.assign(main, { url: () => "http://magpie.test/?again" });
  page.emit("framenavigated", main);
  assert.equal(count(read()), 1, "the next document is here, and it stays");
  page.emit("request", next);
  page.emit("requestfailed", next);
  assert.equal(count(read()), 1, "the next document didn't come");
});

test("another error of a page that goes is told", () => {
  const { page, read, request, count } = open();
  page.emit("request", request("http://magpie.test/?again"));
  assert.equal(count(read({ stack: "" })), 1, "a read sent, and refused by its answer");
  assert.equal(count({ message: "Load failed", stack: "TypeError: Load failed\n    at read (http://magpie.test/app.js:1:1)" }), 1);
  assert.equal(count({ message: "boom", stack: "Error: boom\n    at http://magpie.test/app.js:1:1" }), 1);
});

test('require("playwright") here is playwright.cjs', () => {
  assert.equal(require.resolve("playwright"), path.join(__dirname, "playwright.cjs"));
});
