package browserext

import (
	"context"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// A tab behind the user's is drawn for its picture (#9008): Chrome on
// Windows makes no frame for a hidden tab, so a bare Page.captureScreenshot
// waits until its 20s bound. capture keeps a 32×32 screencast going for
// the length of the picture, acks each of its frames, and stops it and
// drops its listener whether the picture came, failed or ran out of time.
// Two pictures at once in a tab share one screencast.
func TestCaptureDrawsAHiddenTab(t *testing.T) {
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
	out, err := exec.CommandContext(ctx, node, "--input-type=module", "-e", captureHiddenJS, dir).CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

const captureHiddenJS = `
import { pathToFileURL } from "node:url";
import path from "node:path";
const dir = process.argv[1];
const listeners = new Set();
let calls = [], mode = "hidden", casting = false, cast = null, acks = 0, unacked = 0, frameNo = 0;
// a hidden tab: a picture is drawn only once the screencast has drawn a
// frame and it was acked; a frame waits for the last one's ack
const waiting = [];
function frame() {
  if (!casting || unacked) return;
  unacked++;
  const p = { data: "", metadata: {}, sessionId: ++frameNo };
  for (const f of [...listeners]) f({ tabId: 1 }, "Page.screencastFrame", p);
}
globalThis.chrome = {
  debugger: {
    attach: async () => {},
    detach: async () => {},
    sendCommand: async (to, method, params) => {
      calls.push(method);
      switch (method) {
        case "Page.startScreencast":
          if (mode === "refused") throw new Error('{"code":-32000,"message":"Not allowed"}');
          if (params.maxWidth !== 32 || params.maxHeight !== 32) throw new Error("not a 32×32 screencast: " + JSON.stringify(params));
          casting = true;
          cast = setInterval(frame, 5);
          return {};
        case "Page.stopScreencast":
          casting = false;
          clearInterval(cast);
          return {};
        case "Page.screencastFrameAck":
          if (params.sessionId !== frameNo) throw new Error("acked frame " + params.sessionId + ", the last was " + frameNo);
          acks++;
          unacked = 0;
          for (const w of waiting.splice(0)) w();
          return {};
        case "Page.captureScreenshot":
          if (mode === "refused") return { data: "SHOWN" };
          if (mode === "throws") { await new Promise((r) => setTimeout(r, 30)); throw new Error('{"code":-32000,"message":"Unable to capture screenshot"}'); }
          if (mode === "hangs") return new Promise(() => {});
          await new Promise((r) => waiting.push(r));
          await new Promise((r) => waiting.push(r));
          return { data: "DRAWN" };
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
const t = cdp.state(1);
const base = listeners.size; // cdp.js's own
const ended = (when) => {
  if (casting) fail(when + ": the screencast is still going");
  if (listeners.size !== base) fail(when + ": " + (listeners.size - base) + " frame listener(s) left behind");
  const stop = calls.lastIndexOf("Page.stopScreencast"), shot = calls.lastIndexOf("Page.captureScreenshot");
  if (stop < shot) fail(when + ": no Page.stopScreencast after the picture: " + calls.join(", "));
};
const fresh = (m) => { mode = m; calls = []; acks = 0; };

// the tab is hidden: its picture comes, drawn by the screencast's frames
fresh("hidden");
let at = Date.now();
const r = await cdp.capture(t, { format: "png" }, 3000);
if (!r || r.data !== "DRAWN") fail("a hidden tab's picture didn't come in " + (Date.now() - at) + "ms (calls: " + calls.join(", ") + ")");
if (calls.indexOf("Page.startScreencast") < 0 || calls.indexOf("Page.startScreencast") > calls.indexOf("Page.captureScreenshot")) fail("no screencast started before the picture: " + calls.join(", "));
if (acks < 2) fail("frames weren't acked: " + acks);
ended("after a picture");

// the picture fails: the screencast stops all the same
fresh("throws");
let threw = null;
await cdp.capture(t, { format: "png" }, 3000).catch((e) => { threw = e; });
if (!threw || !/Unable to capture/.test(threw.message)) fail("a failed picture didn't throw its error: " + threw);
ended("after a failed picture");

// the picture never comes: null at the bound, and the screencast stops
fresh("hangs");
at = Date.now();
const none = await cdp.capture(t, { format: "png" }, 200);
if (none !== null) fail("a picture that never came answered " + JSON.stringify(none));
if (Date.now() - at > 2000) fail("the bound of 200ms took " + (Date.now() - at) + "ms");
ended("after a picture that never came");

// a browser that refuses the screencast still gets its picture
fresh("refused");
const shown = await cdp.capture(t, { format: "png" }, 3000);
if (!shown || shown.data !== "SHOWN") fail("a browser refusing the screencast got no picture: " + JSON.stringify(shown));
if (listeners.size !== base) fail("a refused screencast left its listener behind");

// two pictures at once share one screencast, stopped after both
fresh("hidden");
const two = await Promise.all([cdp.capture(t, { format: "png" }, 3000), cdp.capture(t, { format: "jpeg" }, 3000)]);
if (two.some((x) => !x || x.data !== "DRAWN")) fail("two pictures at once: " + JSON.stringify(two));
if (calls.filter((c) => c === "Page.startScreencast").length !== 1) fail("two pictures at once started " + calls.filter((c) => c === "Page.startScreencast").length + " screencasts");
if (calls.filter((c) => c === "Page.stopScreencast").length !== 1) fail("two pictures at once stopped the screencast " + calls.filter((c) => c === "Page.stopScreencast").length + " times, or one under the other: " + calls.join(", "));
ended("after two pictures at once");
process.exit(0);
`
