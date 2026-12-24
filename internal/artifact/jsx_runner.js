
;(function () {
  "use strict";
  var g = typeof globalThis !== "undefined" ? globalThis : window;

  // Expose LucideReact proxy so React/JSX components can render <Sparkles size={18} className="..." />
  // directly using the offline /a/_libs/lucide.js icon definitions with zero CDN.
  function makeLucideComponent(iconName) {
    return function LucideIcon(props) {
      var R = g.React;
      var L = g.lucide;
      if (!R) return null;
      var p = props || {};
      var def = L && L.icons ? (L.icons[iconName] || L.icons[iconName.replace(/Icon$/, "")]) : null;
      var size = p.size != null ? p.size : 20;
      var color = p.color != null ? p.color : "currentColor";
      var sw = p.strokeWidth != null ? p.strokeWidth : 2;
      var svgProps = {
        xmlns: "http://www.w3.org/2000/svg",
        width: size,
        height: size,
        viewBox: "0 0 24 24",
        fill: p.fill != null ? p.fill : "none",
        stroke: color,
        strokeWidth: sw,
        strokeLinecap: "round",
        strokeLinejoin: "round",
        className: p.className || "",
        style: p.style,
        "aria-hidden": p["aria-label"] ? undefined : "true",
        "aria-label": p["aria-label"]
      };
      var nodes = Array.isArray(def) && def[0] === "svg" && Array.isArray(def[2]) ? def[2] : (Array.isArray(def) ? def : null);
      if (!nodes) {
        return R.createElement("svg", svgProps, R.createElement("circle", { cx: 12, cy: 12, r: 9 }));
      }
      var children = nodes.map(function (node, idx) {
        if (!Array.isArray(node) || typeof node[0] !== "string") return null;
        var rawAttrs = node[1] && typeof node[1] === "object" ? node[1] : {};
        var attrs = { key: idx };
        for (var k in rawAttrs) {
          if (Object.prototype.hasOwnProperty.call(rawAttrs, k)) {
            var rk = k.replace(/-([a-z])/g, function (_, c) { return c.toUpperCase(); });
            attrs[rk] = rawAttrs[k];
          }
        }
        return R.createElement(node[0], attrs);
      });
      return R.createElement.apply(R, ["svg", svgProps].concat(children));
    };
  }

  var lucideCache = {};
  if (typeof Proxy === "function" && !g.LucideReact) {
    g.LucideReact = new Proxy({}, {
      get: function (_, prop) {
        if (typeof prop !== "string" || prop === "__esModule" || prop === "then") return undefined;
        if (!lucideCache[prop]) lucideCache[prop] = makeLucideComponent(prop);
        return lucideCache[prop];
      }
    });
  }

  var OFFLINE_GLOBALS = {
    "react": "React",
    "react-dom": "ReactDOM",
    "react-dom/client": "ReactDOM",
    "lucide-react": "LucideReact",
    "lucide": "lucide",
    "recharts": "Recharts",
    "papaparse": "Papa",
    "lodash": "_",
    "d3": "d3",
    "three": "THREE",
    "chart.js": "Chart",
    "chart.js/auto": "Chart",
    "katex": "katex",
    "marked": "marked",
    "mermaid": "mermaid",
    "pele": "pele"
  };

  // pele.js declares its global with a top-level var, which a const of the
  // same name in another script can't follow (offlineImportWord in jsx.go).
  function importWord(local, glob) {
    return local === glob && glob === "pele" ? "var " : "const ";
  }

  function rewriteOfflineImports(code) {
    return String(code || "").replace(
      /^[ \t]*import\s+([\s\S]*?)\s+from\s+["']([^"']+)["']\s*;?[ \t]*$/gm,
      function (full, clause, spec) {
        var glob = OFFLINE_GLOBALS[spec];
        if (!glob) return full;
        var c = clause.trim();
        var expr = "(globalThis." + glob + " || {})";
        var parts = [];
        var mStar = c.match(/^\*\s+as\s+([A-Za-z_$][\w$]*)$/);
        if (mStar) return importWord(mStar[1], glob) + mStar[1] + " = " + expr + ";";
        var braceIdx = c.indexOf("{");
        if (braceIdx >= 0) {
          var before = c.slice(0, braceIdx).replace(/,\s*$/, "").trim();
          var inside = c.slice(braceIdx + 1, c.lastIndexOf("}")).trim();
          if (before) parts.push(importWord(before, glob) + before + " = " + expr + ";");
          if (inside) {
            var mapped = inside.replace(/\b([A-Za-z_$][\w$]*)\s+as\s+([A-Za-z_$][\w$]*)\b/g, "$1: $2");
            parts.push("const { " + mapped + " } = " + expr + ";");
          }
          return parts.join(" ");
        }
        return importWord(c, glob) + c + " = " + expr + ";";
      }
    );
  }

  function transform(code, opts) {
    var S = g.Sucrase;
    if (!S || typeof S.transform !== "function") throw new Error("Sucrase compiler not loaded");
    var o = Object.assign({ transforms: ["typescript", "jsx"], jsxRuntime: "classic", production: true }, opts || {});
    var pre = rewriteOfflineImports(code);
    return S.transform(pre, o).code;
  }

  function runAll() {
    if (typeof document === "undefined") return;
    var nodes = document.querySelectorAll('script[type="text/babel"],script[type="text/jsx"],script[type="text/tsx"],script[type="text/typescript"]');
    for (var i = 0; i < nodes.length; i++) {
      var el = nodes[i];
      if (el.dataset.magpieJsxRan) continue;
      el.dataset.magpieJsxRan = "1";
      var src = el.textContent || "";
      if (!src.trim()) continue;
      var compiled = transform(src, {
        transforms: el.type === "text/typescript" ? ["typescript"] : ["typescript", "jsx"],
        jsxRuntime: "classic",
        production: true
      });
      var out = document.createElement("script");
      out.textContent = "(function(){\n" + compiled + "\n})();";
      el.parentNode.insertBefore(out, el.nextSibling);
    }
  }

  g.MagpieJSX = { transform: transform, runAll: runAll, rewriteOfflineImports: rewriteOfflineImports };

  if (typeof document !== "undefined") {
    if (document.readyState === "loading") {
      document.addEventListener("DOMContentLoaded", runAll, { once: true });
    } else {
      setTimeout(runAll, 0);
    }
  }
})();
