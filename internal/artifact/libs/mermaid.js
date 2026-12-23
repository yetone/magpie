// MagpieMermaid — zero-dependency offline SVG renderer for basic Mermaid diagrams.
(function (root) {
  "use strict";
  var PALETTE = ["#0a84ff", "#30d158", "#ff9f0a", "#ff453a", "#bf5af2", "#64d2ff", "#ffd60a"];

  function esc(s) {
    return String(s).replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");
  }

  function renderPie(lines) {
    var title = "", slices = [];
    lines.forEach(function (line) {
      var tm = line.match(/^\s*title\s+(.+)$/i);
      if (tm) { title = tm[1].trim(); return; }
      var sm = line.match(/^\s*"([^"]+)"\s*:\s*([0-9.]+)/);
      if (sm) slices.push({ label: sm[1], value: parseFloat(sm[2]) || 0 });
    });
    var total = slices.reduce(function (a, b) { return a + b.value; }, 0) || 1;
    var w = 420, h = 240, cx = 120, cy = 126, r = 82, a = -Math.PI / 2;
    var out = ['<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ' + w + ' ' + h + '" style="max-width:100%;height:auto;font:12px system-ui,sans-serif">'];
    if (title) out.push('<text x="' + (w / 2) + '" y="22" text-anchor="middle" font-weight="600" fill="currentColor">' + esc(title) + "</text>");
    slices.forEach(function (s, i) {
      var sweep = (s.value / total) * Math.PI * 2;
      var x1 = cx + r * Math.cos(a), y1 = cy + r * Math.sin(a);
      var x2 = cx + r * Math.cos(a + sweep), y2 = cy + r * Math.sin(a + sweep);
      var large = sweep > Math.PI ? 1 : 0;
      var col = PALETTE[i % PALETTE.length];
      out.push('<path d="M ' + cx + " " + cy + " L " + x1.toFixed(1) + " " + y1.toFixed(1) + " A " + r + " " + r + " 0 " + large + " 1 " + x2.toFixed(1) + " " + y2.toFixed(1) + ' Z" fill="' + col + '"/>');
      var ly = 56 + i * 20;
      out.push('<rect x="228" y="' + (ly - 9) + '" width="10" height="10" rx="2" fill="' + col + '"/>');
      out.push('<text x="244" y="' + ly + '" fill="currentColor">' + esc(s.label) + " (" + Math.round((s.value / total) * 100) + "%)</text>");
      a += sweep;
    });
    out.push("</svg>");
    return out.join("");
  }

  function renderSequence(lines) {
    var actors = [], msgs = [];
    function ensure(name) {
      name = name.trim();
      if (name && actors.indexOf(name) < 0) actors.push(name);
      return name;
    }
    lines.forEach(function (line) {
      var pm = line.match(/^\s*participant\s+(.+)$/i);
      if (pm) { ensure(pm[1]); return; }
      var mm = line.match(/^\s*([^:-]+?)\s*(->>|-->>|->|-->)\s*([^:]+?)\s*:\s*(.*)$/);
      if (mm) msgs.push({ from: ensure(mm[1]), dashed: mm[2].indexOf("--") === 0, to: ensure(mm[3]), text: mm[4].trim() });
    });
    if (!actors.length) actors = ["A", "B"];
    var colW = 150, w = Math.max(320, actors.length * colW + 40), h = 80 + msgs.length * 42;
    var out = ['<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ' + w + ' ' + h + '" style="max-width:100%;height:auto;font:12px system-ui,sans-serif">'];
    out.push('<defs><marker id="m-arr" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="6" markerHeight="6" orient="auto-start-reverse"><path d="M 0 1 L 10 5 L 0 9 z" fill="currentColor"/></marker></defs>');
    var xOf = function (a) { return 20 + actors.indexOf(a) * colW + colW / 2; };
    actors.forEach(function (a) {
      var x = xOf(a);
      out.push('<rect x="' + (x - 52) + '" y="14" width="104" height="28" rx="6" fill="none" stroke="currentColor" stroke-opacity=".35"/>');
      out.push('<text x="' + x + '" y="32" text-anchor="middle" font-weight="600" fill="currentColor">' + esc(a) + "</text>");
      out.push('<line x1="' + x + '" y1="42" x2="' + x + '" y2="' + (h - 14) + '" stroke="currentColor" stroke-opacity=".2" stroke-dasharray="4 4"/>');
    });
    msgs.forEach(function (m, i) {
      var y = 72 + i * 42, x1 = xOf(m.from), x2 = xOf(m.to);
      out.push('<line x1="' + x1 + '" y1="' + y + '" x2="' + x2 + '" y2="' + y + '" stroke="currentColor" stroke-width="1.4"' + (m.dashed ? ' stroke-dasharray="5 3"' : "") + ' marker-end="url(#m-arr)"/>');
      out.push('<text x="' + ((x1 + x2) / 2) + '" y="' + (y - 6) + '" text-anchor="middle" fill="currentColor">' + esc(m.text) + "</text>");
    });
    out.push("</svg>");
    return out.join("");
  }

  function parseNodeToken(tok) {
    tok = tok.trim();
    var m = tok.match(/^([A-Za-z0-9_]+)\s*(?:\[\s*"?([^"\]]+)"?\s*\]|\(\s*"?([^"\)]+)"?\s*\)|\{\s*"?([^"\}]+)"?\s*\})?$/);
    if (!m) return { id: tok, label: tok };
    return { id: m[1], label: (m[2] || m[3] || m[4] || m[1]).trim() };
  }

  function renderFlow(lines, horizontal) {
    var nodes = {}, order = [], edges = [];
    function put(n) {
      if (!nodes[n.id]) { nodes[n.id] = { id: n.id, label: n.label, depth: 0 }; order.push(n.id); }
      else if (n.label !== n.id) nodes[n.id].label = n.label;
      return n.id;
    }
    lines.forEach(function (line) {
      var m = line.match(/^\s*(.+?)\s*(?:-->|---|==>)\s*(?:\|([^|]+)\|\s*)?(.+?)\s*$/);
      if (m) {
        var a = put(parseNodeToken(m[1])), b = put(parseNodeToken(m[3]));
        edges.push({ from: a, to: b, label: (m[2] || "").trim() });
      }
    });
    if (!order.length) {
      return '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 320 60"><text x="16" y="34" fill="currentColor" font-family="system-ui,sans-serif" font-size="12">Empty diagram</text></svg>';
    }
    for (var pass = 0; pass < order.length; pass++) {
      edges.forEach(function (e) {
        if (nodes[e.to].depth <= nodes[e.from].depth) nodes[e.to].depth = nodes[e.from].depth + 1;
      });
    }
    var layers = {};
    order.forEach(function (id) {
      var d = nodes[id].depth;
      (layers[d] = layers[d] || []).push(id);
    });
    var depthKeys = Object.keys(layers).map(Number).sort(function (a, b) { return a - b; });
    var boxW = 128, boxH = 38, gapX = 56, gapY = 44;
    var maxPer = depthKeys.reduce(function (m, d) { return Math.max(m, layers[d].length); }, 1);
    var pos = {};
    depthKeys.forEach(function (d, li) {
      var ids = layers[d];
      ids.forEach(function (id, idx) {
        var cx = horizontal ? 24 + li * (boxW + gapX) + boxW / 2 : 24 + idx * (boxW + gapX) + boxW / 2;
        var cy = horizontal ? 24 + idx * (boxH + gapY) + boxH / 2 : 24 + li * (boxH + gapY) + boxH / 2;
        pos[id] = { x: cx, y: cy };
      });
    });
    var w = horizontal ? 48 + depthKeys.length * (boxW + gapX) - gapX : 48 + maxPer * (boxW + gapX) - gapX;
    var h = horizontal ? 48 + maxPer * (boxH + gapY) - gapY : 48 + depthKeys.length * (boxH + gapY) - gapY;
    var out = ['<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ' + Math.max(200, w) + ' ' + Math.max(90, h) + '" style="max-width:100%;height:auto;font:12px system-ui,sans-serif">'];
    out.push('<defs><marker id="f-arr" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="6" markerHeight="6" orient="auto-start-reverse"><path d="M 0 1 L 10 5 L 0 9 z" fill="currentColor"/></marker></defs>');
    edges.forEach(function (e) {
      var p1 = pos[e.from], p2 = pos[e.to];
      var x1 = horizontal ? p1.x + boxW / 2 : p1.x, y1 = horizontal ? p1.y : p1.y + boxH / 2;
      var x2 = horizontal ? p2.x - boxW / 2 : p2.x, y2 = horizontal ? p2.y : p2.y - boxH / 2;
      out.push('<line x1="' + x1 + '" y1="' + y1 + '" x2="' + x2 + '" y2="' + y2 + '" stroke="currentColor" stroke-opacity=".65" stroke-width="1.5" marker-end="url(#f-arr)"/>');
      if (e.label) out.push('<text x="' + ((x1 + x2) / 2) + '" y="' + ((y1 + y2) / 2 - 5) + '" text-anchor="middle" font-size="11" fill="currentColor">' + esc(e.label) + "</text>");
    });
    order.forEach(function (id) {
      var p = pos[id], n = nodes[id];
      out.push('<rect x="' + (p.x - boxW / 2) + '" y="' + (p.y - boxH / 2) + '" width="' + boxW + '" height="' + boxH + '" rx="8" fill="rgba(10,132,255,0.10)" stroke="#0a84ff" stroke-width="1.4"/>');
      out.push('<text x="' + p.x + '" y="' + (p.y + 4) + '" text-anchor="middle" font-weight="500" fill="currentColor">' + esc(n.label.slice(0, 18)) + "</text>");
    });
    out.push("</svg>");
    return out.join("");
  }

  function renderSVG(code) {
    var lines = String(code || "").split(/\r?\n/).map(function (l) { return l.trim(); }).filter(function (l) { return l && l.indexOf("%%") !== 0; });
    var head = (lines[0] || "").toLowerCase();
    if (/^pie\b/.test(head)) return renderPie(lines.slice(1));
    if (/^sequencediagram\b/.test(head)) return renderSequence(lines.slice(1));
    var horiz = /\b(lr|rl)\b/.test(head);
    return renderFlow(lines.slice(1), horiz);
  }

  var api = {
    initialize: function () {},
    render: function (id, code) {
      return Promise.resolve({ svg: renderSVG(code) });
    },
    run: function (opts) {
      var nodes = (opts && opts.nodes) || document.querySelectorAll(".mermaid");
      Array.prototype.forEach.call(nodes, function (el) {
        el.innerHTML = renderSVG(el.textContent || "");
      });
      return Promise.resolve();
    }
  };
  root.MagpieMermaid = api;
  if (!root.mermaid) root.mermaid = api;
})(typeof window !== "undefined" ? window : globalThis);
