// An artifact's events come over WebSockets, and over EventSource where
// none gets through (artifacts_stream.go). A fake magpie whose handler
// answers them as server-sent events answers both with overSockets(server):
// the handler is asked for a socket too, and each event it writes goes out
// as a message (res.socketed). A page's other sockets are the fake's own.
const crypto = require("node:crypto");
const { EventEmitter } = require("node:events");

const STREAM = /\/_api\/(shell|((reads|session|server|desktop)\/)?events)$/;

function frame(text) {
  const b = Buffer.from(text), n = b.length;
  return Buffer.concat([n < 126 ? Buffer.from([0x81, n]) : Buffer.from([0x81, 126, n >> 8, n & 255]), b]);
}

exports.overSockets = (server) => server.on("upgrade", (req, sock) => {
  if (!STREAM.test(new URL(req.url, "http://x").pathname)) {
    if (server.listenerCount("upgrade") === 1) sock.destroy();
    return;
  }
  const accept = crypto.createHash("sha1").update(req.headers["sec-websocket-key"] + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11").digest("base64");
  const res = Object.assign(new EventEmitter(), {
    socketed: true,
    writeHead(status) {
      sock.write(status === 200 ? `HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: ${accept}\r\n\r\n` : `HTTP/1.1 ${status} No\r\nContent-Length: 0\r\nConnection: close\r\n\r\n`);
      return res;
    },
    write(s) {
      for (const line of String(s).split("\n")) if (line.startsWith("data: ") && !sock.destroyed) sock.write(frame(line.slice(6)));
      return true;
    },
    end: () => sock.end(),
    destroy: () => sock.destroy(),
  });
  sock.on("error", () => {});
  sock.on("data", (d) => { if ((d[0] & 15) === 8) sock.end(); }); // the page's goodbye
  sock.on("close", () => { req.emit("close"); res.emit("close"); });
  server.emit("request", req, res);
});
