package browserext

import (
	"context"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// A screenshot at a size of the agent's own (#9024, ztonyz123: 2560×1440
// at 150%, a phone at 390×844 @3): the tab is laid out at it with
// Emulation.setDeviceMetricsOverride for that one picture, and given its
// window's size back with clearDeviceMetricsOverride whether the picture
// came, threw or ran out its bound. A value out of range is refused,
// never put in range, and pictures in one tab take turns.
func TestScreenshotAtASize(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node on PATH")
	}
	dir, err := filepath.Abs("ext")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, node, "--input-type=module", "-e", sizedJS, dir).CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

const sizedJS = `
import { pathToFileURL } from "node:url";
import path from "node:path";
const dir = process.argv[1];
const listeners = new Set();
// the tab: its override, the calls made, and what each picture saw
let calls = [], override = null, mode = "draws", refuse = false;
globalThis.chrome = {
  debugger: {
    attach: async () => {},
    detach: async () => {},
    sendCommand: async (to, method, params) => {
      calls.push(method);
      switch (method) {
        case "Emulation.setDeviceMetricsOverride":
          if (refuse) throw new Error('{"code":-32602,"message":"Invalid parameters"}');
          override = params;
          return {};
        case "Emulation.clearDeviceMetricsOverride":
          override = null;
          return {};
        case "Page.captureScreenshot": {
          await new Promise((r) => setTimeout(r, 10));
          if (mode === "throws") throw new Error('{"code":-32000,"message":"Unable to capture screenshot"}');
          if (mode === "hangs") return new Promise(() => {});
          // the picture is the size the tab is laid out at
          const m = override || { width: 1280, height: 720, deviceScaleFactor: 1 };
          const s = m.deviceScaleFactor || 1;
          return { data: (m.width || 1280) * s + "x" + (m.height || 720) * s };
        }
      }
      return {};
    },
    onEvent: { addListener(f) { listeners.add(f); }, removeListener(f) { listeners.delete(f); } },
    onDetach: { addListener() {} },
  },
  tabs: { get: async () => ({ url: "https://example.com/" }) },
};
const cdp = await import(pathToFileURL(path.join(dir, "cdp.js")).href);
const fail = (m) => { console.error(m); process.exit(1); };
const same = (a, b) => JSON.stringify(a) === JSON.stringify(b);
const t = cdp.state(1);
const fresh = (m) => { mode = m; calls = []; refuse = false; };
const cleared = (when) => {
  if (override) fail(when + ": the tab is still laid out at " + JSON.stringify(override));
  const set = calls.lastIndexOf("Emulation.setDeviceMetricsOverride"), clear = calls.lastIndexOf("Emulation.clearDeviceMetricsOverride");
  if (clear < 0 || clear < set) fail(when + ": no clearDeviceMetricsOverride after the override: " + calls.join(", "));
  if (calls.lastIndexOf("Page.captureScreenshot") > clear) fail(when + ": the picture was taken after the size was given back: " + calls.join(", "));
};
const shot = (metrics, ms = 3000) => cdp.sized(t, metrics, () => cdp.capture(t, { format: "png" }, ms));

// the sizes asked for become the override's metrics; none asked, none set
if (cdp.viewport({}) !== null || cdp.viewport({ png: true, fullPage: true }) !== null) fail("a screenshot with no size has metrics");
for (const [args, want] of [
  [{ width: 2560, height: 1440, scale: 1.5 }, { width: 2560, height: 1440, deviceScaleFactor: 1.5, mobile: false }],
  [{ width: 390, height: 844, scale: 3, mobile: true }, { width: 390, height: 844, deviceScaleFactor: 3, mobile: true }],
  [{ scale: 2 }, { width: 0, height: 0, deviceScaleFactor: 2, mobile: false }],
  [{ width: 7680, height: 1, scale: 4 }, { width: 7680, height: 1, deviceScaleFactor: 4, mobile: false }],
]) {
  const got = cdp.viewport(args);
  if (!same(got, want)) fail(JSON.stringify(args) + " became " + JSON.stringify(got) + ", want " + JSON.stringify(want));
}
// a value out of range is refused, not put in range
for (const args of [
  { width: 0 }, { width: -390 }, { width: 390.5 }, { width: 7681 }, { width: "390" }, { height: 1e9 }, { height: NaN },
  { scale: 0 }, { scale: -1 }, { scale: 4.01 }, { scale: "2" }, { scale: Infinity }, { mobile: "yes" }, { mobile: 1 },
]) {
  let e = null;
  try { cdp.viewport(args); } catch (x) { e = x; }
  if (!e || e.code !== "BAD_ARGS") fail(JSON.stringify(args) + " wasn't refused: " + (e ? e.code + " " + e.message : "taken"));
}

// a picture at 2560×1440 @1.5: the override is set first, the picture is
// taken at it, and the tab is given its size back after
fresh("draws");
let r = await shot(cdp.viewport({ width: 2560, height: 1440, scale: 1.5 }));
if (!r || r.data !== "3840x2160") fail("the picture at 2560×1440 @1.5 is " + JSON.stringify(r) + ": " + calls.join(", "));
if (calls.indexOf("Emulation.setDeviceMetricsOverride") > calls.indexOf("Page.captureScreenshot")) fail("the override came after the picture: " + calls.join(", "));
cleared("after a picture");

// the picture throws: its error comes back and the size is given back
fresh("throws");
let threw = null;
await shot(cdp.viewport({ width: 390, height: 844, scale: 3, mobile: true })).catch((e) => { threw = e; });
if (!threw || !/Unable to capture/.test(threw.message)) fail("a failed picture didn't throw its error: " + threw);
cleared("after a failed picture");

// the picture never comes: null at its bound, and the size is given back
fresh("hangs");
const at = Date.now();
r = await shot(cdp.viewport({ width: 1920, height: 1080, scale: 2 }), 200);
if (r !== null) fail("a picture that never came answered " + JSON.stringify(r));
if (Date.now() - at > 2000) fail("the bound of 200ms took " + (Date.now() - at) + "ms");
cleared("after a picture that never came");

// Chrome refuses the override: its error, no picture, nothing left set
fresh("draws");
refuse = true;
threw = null;
await shot(cdp.viewport({ width: 390 })).catch((e) => { threw = e; });
if (!threw || !/Invalid parameters/.test(threw.message)) fail("a refused override didn't throw its error: " + threw);
if (calls.includes("Page.captureScreenshot")) fail("a picture was taken at the window's size after the override was refused");
if (override) fail("a refused override left " + JSON.stringify(override));

// no size: the window's, and no Emulation call
fresh("draws");
r = await shot(null);
if (!r || r.data !== "1280x720" || calls.some((c) => c.startsWith("Emulation."))) fail("a picture at the window's size: " + JSON.stringify(r) + ", " + calls.join(", "));

// pictures at once in one tab take turns: each is drawn at its own size,
// and the window's picture isn't taken at another's
fresh("draws");
const three = await Promise.all([
  shot(cdp.viewport({ width: 390, height: 844, scale: 3 })),
  shot(null),
  shot(cdp.viewport({ width: 2560, height: 1440 })),
]);
if (!same(three.map((x) => x && x.data), ["1170x2532", "1280x720", "2560x1440"])) fail("pictures at once: " + JSON.stringify(three) + " (" + calls.join(", ") + ")");
cleared("after pictures at once");
if (t.sizing) fail("the tab's turn was never given back");
process.exit(0);
`
