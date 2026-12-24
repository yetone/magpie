// What require("playwright") loads in this folder. package.json here names
// the folder "playwright", and Node looks a name up in the package a file is
// in before node_modules and NODE_PATH, so every test file gets this, run
// alone or with the rest, from any folder, with nothing to add to the file
// or the command. It is the Playwright installed, whole; only its WebKit's
// pages don't report the reads they ask for as they go (page-going.cjs).
//
// The installed one is asked for as a package under node_modules here would
// ask: that is outside this package, and finds it where it always was found.
const { createRequire } = require("node:module");
const path = require("node:path");
const { goingReadsAside } = require("./page-going.cjs");

const installed = createRequire(path.join(__dirname, "node_modules", "any", "index.js"));
const playwright = installed("playwright");

const { webkit } = playwright;
const launch = webkit.launch;
webkit.launch = async function (...args) {
  const browser = await launch.apply(this, args);
  const newContext = browser.newContext;
  // browser.newPage makes its context here too
  browser.newContext = async function (...args) {
    const context = await newContext.apply(this, args);
    context.on("page", goingReadsAside);
    return context;
  };
  return browser;
};

module.exports = playwright;
module.exports.installed = installed; // a file of its own, by name
