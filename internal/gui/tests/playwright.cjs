// What require("playwright") loads in this folder. package.json here names
// the folder "playwright", and Node looks a name up in the package a file is
// in before node_modules and NODE_PATH, so every test file gets this, run
// alone or with the rest, from any folder, with nothing to add to the file
// or the command. It is the Playwright installed, whole, but for a page's
// errors: a WebKit page doesn't report the reads it asks for as it goes
// (page-going.cjs), nor a ResizeObserver loop's notice (page-loops.cjs), and
// one no one listens for fails its test (page-unheard.cjs).
//
// The installed one is asked for as a package under node_modules here would
// ask: that is outside this package, and finds it where it always was found.
const { createRequire } = require("node:module");
const path = require("node:path");
const { goingReadsAside } = require("./page-going.cjs");
const { loopNoticeAside } = require("./page-loops.cjs");
const { unheardFails } = require("./page-unheard.cjs");

const installed = createRequire(path.join(__dirname, "node_modules", "any", "index.js"));
const playwright = installed("playwright");

for (const engine of ["chromium", "webkit"]) {
  const type = playwright[engine];
  const watch = (context) => {
    let opening = 0; // pages asked for that the test hasn't been given yet
    const { newPage } = context;
    context.newPage = async function (...args) {
      opening++;
      try { return await newPage.apply(this, args); } finally { opening--; }
    };
    const errors = (page) => {
      unheardFails(page, () => opening > 0 && page.url() === "about:blank");
      if (engine !== "webkit") return;
      goingReadsAside(page);
      loopNoticeAside(page);
    };
    context.pages().forEach(errors);
    context.on("page", errors);
    return context;
  };
  const { launch, launchPersistentContext } = type;
  type.launch = async function (...args) {
    const browser = await launch.apply(this, args);
    const newContext = browser.newContext;
    // browser.newPage makes its context here too
    browser.newContext = async function (...args) { return watch(await newContext.apply(this, args)); };
    return browser;
  };
  type.launchPersistentContext = async function (...args) { return watch(await launchPersistentContext.apply(this, args)); };
}

module.exports = playwright;
module.exports.installed = installed; // a file of its own, by name
