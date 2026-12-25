// The files of an artifact that magpie runs for its page, an endpoints'
// handler or a server's reducers, by name. They stay with the page's author:
// a shared page is served without them (shares.js).
//
// internal/artifact/servercode.go says the same to magpie, which leaves them
// out of what it sends; TestServerCodeIsTheSites there runs this file, and
// fails when the two differ.
const SERVER_CODE = {
  endpoints: ["_endpoints.js", "endpoints.js", "server/endpoints.js", "api/endpoints.js"],
  server: ["_server.js", "server.js"],
};

// entryOf is the file a capability names as its code, as CleanPath has it.
function entryOf(cap) {
  const out = [];
  for (const s of String(cap?.entry || "").trim().replaceAll("\\", "/").split("/")) {
    if (s === "..") out.pop();
    else if (s && s !== ".") out.push(s);
  }
  const p = out.join("/");
  return p === "index.html" ? "" : p;
}

const same = (a, b) => a.toLowerCase() === b.toLowerCase();

// serverCode is whether file name of a page with caps is code run for it. A
// page that declares neither capability may have an endpoints.js of its own;
// a name that starts with _ is never the page's.
export function serverCode(caps, name) {
  return Object.entries(SERVER_CODE).some(([c, names]) =>
    same(entryOf(caps[c]), name) || names.some((n) => same(n, name) && (caps[c] !== undefined || n[0] === "_")));
}

// nameLeft is caps with each capability naming the file it ran, one of left,
// so that a copy without the file still says there was one.
export function nameLeft(caps, left) {
  const out = { ...caps };
  for (const [c, names] of Object.entries(SERVER_CODE)) {
    if (out[c] === undefined) continue;
    const ran = [entryOf(out[c]), ...names].map((n) => left.find((f) => same(f, n))).find(Boolean);
    if (ran) out[c] = { ...out[c], entry: ran };
  }
  return out;
}
