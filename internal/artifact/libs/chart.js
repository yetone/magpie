// MagpieChart — zero-dependency offline canvas chart library for Magpie Artifacts.
// API-compatible with basic Chart.js usage: new Chart(canvasOrCtx, { type, data, options })
(function (root) {
  "use strict";
  var PALETTE = ["#0a84ff", "#30d158", "#ff9f0a", "#ff453a", "#bf5af2", "#64d2ff", "#ffd60a", "#ac8e68"];

  function colorAt(ds, i, fallbackIdx) {
    var c = ds && (ds.backgroundColor || ds.borderColor);
    if (Array.isArray(c)) return c[i % c.length] || PALETTE[(fallbackIdx + i) % PALETTE.length];
    if (typeof c === "string" && c) return c;
    return PALETTE[(fallbackIdx || 0) % PALETTE.length];
  }

  function darkMode() {
    var t = document.documentElement.dataset.theme;
    if (t === "dark") return true;
    if (t === "light") return false;
    return !!(window.matchMedia && window.matchMedia("(prefers-color-scheme: dark)").matches);
  }

  function niceMax(v) {
    if (!isFinite(v) || v <= 0) return 10;
    var p = Math.pow(10, Math.floor(Math.log10(v)));
    var n = v / p;
    return (n <= 1 ? 1 : n <= 2 ? 2 : n <= 5 ? 5 : 10) * p;
  }

  function MagpieChart(target, config) {
    this.canvas = target && target.canvas ? target.canvas : target;
    this.ctx = target && typeof target.fillRect === "function" ? target : this.canvas.getContext("2d");
    this.config = config || { type: "bar", data: { labels: [], datasets: [] }, options: {} };
    this.data = this.config.data || { labels: [], datasets: [] };
    this.options = this.config.options || {};
    this._ro = null;
    this.render();
    var self = this;
    if (typeof ResizeObserver === "function" && this.canvas && this.canvas.parentElement) {
      this._ro = new ResizeObserver(function () { self.render(); });
      this._ro.observe(this.canvas.parentElement);
    }
  }

  MagpieChart.prototype.update = function () { this.render(); };
  MagpieChart.prototype.destroy = function () {
    if (this._ro) { this._ro.disconnect(); this._ro = null; }
    if (this.ctx && this.canvas) this.ctx.clearRect(0, 0, this.canvas.width, this.canvas.height);
  };

  MagpieChart.prototype.render = function () {
    var canvas = this.canvas, ctx = this.ctx;
    if (!canvas || !ctx) return;
    var dpr = Math.max(1, Math.min(window.devicePixelRatio || 1, 3));
    var rect = canvas.getBoundingClientRect();
    var w = Math.max(120, Math.round(rect.width || canvas.width || 480));
    var h = Math.max(100, Math.round(rect.height || canvas.height || 260));
    canvas.width = Math.round(w * dpr);
    canvas.height = Math.round(h * dpr);
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    ctx.clearRect(0, 0, w, h);

    var dark = darkMode();
    var fg = dark ? "#f5f5f7" : "#1d1d1f";
    var mute = dark ? "#98989d" : "#6e6e73";
    var grid = dark ? "rgba(255,255,255,0.10)" : "rgba(0,0,0,0.08)";
    var type = String(this.config.type || "bar").toLowerCase();
    var data = this.data || {};
    var labels = Array.isArray(data.labels) ? data.labels : [];
    var datasets = Array.isArray(data.datasets) ? data.datasets : [];
    var title = this.options && this.options.plugins && this.options.plugins.title && this.options.plugins.title.display ? this.options.plugins.title.text : (this.options && this.options.title);
    var topPad = title ? 32 : 16;

    ctx.font = '12px -apple-system, BlinkMacSystemFont, "Segoe UI", system-ui, sans-serif';
    if (title) {
      ctx.fillStyle = fg;
      ctx.font = '600 13px -apple-system, BlinkMacSystemFont, "Segoe UI", system-ui, sans-serif';
      ctx.textAlign = "center";
      ctx.fillText(String(title), w / 2, 20);
      ctx.font = '12px -apple-system, BlinkMacSystemFont, "Segoe UI", system-ui, sans-serif';
    }

    if (type === "pie" || type === "doughnut") {
      var ds = datasets[0] || { data: [] };
      var vals = (ds.data || []).map(function (v) { return Math.max(0, Number(v) || 0); });
      var total = vals.reduce(function (a, b) { return a + b; }, 0) || 1;
      var cx = w * 0.38, cy = topPad + (h - topPad - 12) / 2;
      var rad = Math.max(24, Math.min(cx - 16, (h - topPad - 24) / 2));
      var a0 = -Math.PI / 2;
      for (var i = 0; i < vals.length; i++) {
        var sweep = (vals[i] / total) * Math.PI * 2;
        ctx.beginPath();
        ctx.moveTo(cx, cy);
        ctx.arc(cx, cy, rad, a0, a0 + sweep);
        ctx.closePath();
        ctx.fillStyle = colorAt(ds, i, i);
        ctx.fill();
        a0 += sweep;
      }
      if (type === "doughnut") {
        ctx.beginPath();
        ctx.arc(cx, cy, rad * 0.56, 0, Math.PI * 2);
        ctx.fillStyle = dark ? "#1c1c1e" : "#ffffff";
        ctx.fill();
      }
      var lx = cx + rad + 20, ly = topPad + 12;
      ctx.textAlign = "left";
      for (var j = 0; j < vals.length && ly < h - 10; j++) {
        ctx.fillStyle = colorAt(ds, j, j);
        ctx.fillRect(lx, ly - 9, 10, 10);
        ctx.fillStyle = fg;
        var pct = Math.round((vals[j] / total) * 100);
        ctx.fillText(String(labels[j] != null ? labels[j] : "#" + (j + 1)) + " (" + pct + "%)", lx + 16, ly);
        ly += 18;
      }
      return;
    }

    var padL = 46, padR = 16, padB = 30;
    var plotW = Math.max(40, w - padL - padR);
    var plotH = Math.max(40, h - topPad - padB);
    var maxVal = 0;
    datasets.forEach(function (ds) {
      (ds.data || []).forEach(function (pt) {
        var v = typeof pt === "object" && pt !== null ? Number(pt.y) : Number(pt);
        if (isFinite(v) && v > maxVal) maxVal = v;
      });
    });
    var yMax = niceMax(maxVal);

    // Grid & Y axis
    ctx.strokeStyle = grid;
    ctx.fillStyle = mute;
    ctx.textAlign = "right";
    ctx.lineWidth = 1;
    var ticks = 4;
    for (var t = 0; t <= ticks; t++) {
      var val = (yMax / ticks) * t;
      var yy = topPad + plotH - (val / yMax) * plotH;
      ctx.beginPath();
      ctx.moveTo(padL, yy);
      ctx.lineTo(padL + plotW, yy);
      ctx.stroke();
      ctx.fillText(String(Math.round(val * 100) / 100), padL - 6, yy + 4);
    }

    var n = Math.max(labels.length, datasets.reduce(function (m, ds) { return Math.max(m, (ds.data || []).length); }, 0), 1);
    if (type === "bar") {
      var groupW = plotW / n;
      var dsCount = Math.max(datasets.length, 1);
      var barW = Math.max(4, Math.min(36, (groupW * 0.72) / dsCount));
      datasets.forEach(function (ds, di) {
        (ds.data || []).forEach(function (raw, i) {
          var v = Math.max(0, Number(raw) || 0);
          var bh = (v / yMax) * plotH;
          var x = padL + i * groupW + (groupW - barW * dsCount) / 2 + di * barW;
          var y = topPad + plotH - bh;
          ctx.fillStyle = colorAt(ds, i, di);
          ctx.fillRect(x, y, Math.max(2, barW - 2), bh);
        });
      });
    } else if (type === "scatter") {
      var xMax = 0;
      datasets.forEach(function (ds) {
        (ds.data || []).forEach(function (pt) {
          var x = Number(pt && pt.x);
          if (isFinite(x) && x > xMax) xMax = x;
        });
      });
      xMax = niceMax(xMax || 10);
      datasets.forEach(function (ds, di) {
        ctx.fillStyle = colorAt(ds, 0, di);
        (ds.data || []).forEach(function (pt) {
          var px = padL + (Math.max(0, Number(pt && pt.x) || 0) / xMax) * plotW;
          var py = topPad + plotH - (Math.max(0, Number(pt && pt.y) || 0) / yMax) * plotH;
          ctx.beginPath();
          ctx.arc(px, py, 4, 0, Math.PI * 2);
          ctx.fill();
        });
      });
    } else {
      // line / area
      datasets.forEach(function (ds, di) {
        var pts = ds.data || [];
        if (!pts.length) return;
        var col = colorAt(ds, 0, di);
        ctx.strokeStyle = col;
        ctx.lineWidth = 2;
        ctx.beginPath();
        pts.forEach(function (raw, i) {
          var v = Math.max(0, Number(raw) || 0);
          var px = padL + (n === 1 ? plotW / 2 : (i / (n - 1)) * plotW);
          var py = topPad + plotH - (v / yMax) * plotH;
          if (i === 0) ctx.moveTo(px, py);
          else ctx.lineTo(px, py);
        });
        ctx.stroke();
        ctx.fillStyle = col;
        pts.forEach(function (raw, i) {
          var v = Math.max(0, Number(raw) || 0);
          var px = padL + (n === 1 ? plotW / 2 : (i / (n - 1)) * plotW);
          var py = topPad + plotH - (v / yMax) * plotH;
          ctx.beginPath();
          ctx.arc(px, py, 3, 0, Math.PI * 2);
          ctx.fill();
        });
      });
    }

    // X labels
    ctx.fillStyle = mute;
    ctx.textAlign = "center";
    var step = Math.max(1, Math.ceil(labels.length / Math.max(1, Math.floor(plotW / 60))));
    for (var k = 0; k < labels.length; k += step) {
      var lx2 = type === "bar" ? padL + (k + 0.5) * (plotW / n) : padL + (n === 1 ? plotW / 2 : (k / (n - 1)) * plotW);
      ctx.fillText(String(labels[k]).slice(0, 14), lx2, topPad + plotH + 18);
    }
  };

  root.MagpieChart = MagpieChart;
  if (!root.Chart) root.Chart = MagpieChart;
})(typeof window !== "undefined" ? window : globalThis);
