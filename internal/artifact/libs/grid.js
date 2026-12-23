// MagpieGrid — zero-dependency offline sortable/filterable data table for Magpie Artifacts.
(function (root) {
  "use strict";

  function csvCell(v) {
    var s = v == null ? "" : String(v);
    return /[",\r\n]/.test(s) ? '"' + s.replace(/"/g, '""') + '"' : s;
  }

  function MagpieGrid(container, opts) {
    this.el = typeof container === "string" ? document.querySelector(container) : container;
    opts = opts || {};
    this.columns = Array.isArray(opts.columns) ? opts.columns : [];
    this.rows = Array.isArray(opts.rows) ? opts.rows.slice() : [];
    this.sortCol = null;
    this.sortDir = 1;
    this.query = "";
    this.pageSize = opts.pageSize > 0 ? opts.pageSize : 100;
    this.page = 0;
    this.searchable = opts.searchable !== false;
    this.exportable = opts.exportable !== false;
    if (!this.columns.length && this.rows.length && typeof this.rows[0] === "object") {
      this.columns = Object.keys(this.rows[0]).map(function (k) { return { key: k, label: k }; });
    }
    this.render();
  }

  MagpieGrid.prototype.setData = function (rows, columns) {
    this.rows = Array.isArray(rows) ? rows.slice() : [];
    if (columns) this.columns = columns;
    this.page = 0;
    this.render();
  };

  MagpieGrid.prototype.filtered = function () {
    var q = this.query.trim().toLowerCase();
    var cols = this.columns;
    var out = q ? this.rows.filter(function (r) {
      for (var i = 0; i < cols.length; i++) {
        var v = r && r[cols[i].key];
        if (v != null && String(v).toLowerCase().indexOf(q) >= 0) return true;
      }
      return false;
    }) : this.rows.slice();
    if (this.sortCol != null) {
      var k = this.sortCol, dir = this.sortDir;
      out.sort(function (a, b) {
        var av = a ? a[k] : null, bv = b ? b[k] : null;
        if (av == null && bv == null) return 0;
        if (av == null) return 1;
        if (bv == null) return -1;
        var na = Number(av), nb = Number(bv);
        if (isFinite(na) && isFinite(nb) && av !== "" && bv !== "") return (na - nb) * dir;
        return String(av).localeCompare(String(bv)) * dir;
      });
    }
    return out;
  };

  MagpieGrid.prototype.toCSV = function () {
    var cols = this.columns;
    var lines = [cols.map(function (c) { return csvCell(c.label || c.key); }).join(",")];
    this.filtered().forEach(function (r) {
      lines.push(cols.map(function (c) { return csvCell(r ? r[c.key] : ""); }).join(","));
    });
    return lines.join("\r\n");
  };

  MagpieGrid.prototype.render = function () {
    var el = this.el, self = this;
    if (!el) return;
    el.textContent = "";
    var wrap = document.createElement("div");
    wrap.style.cssText = "font:13px/1.4 -apple-system,BlinkMacSystemFont,'Segoe UI',system-ui,sans-serif;width:100%";

    if (this.searchable || this.exportable) {
      var bar = document.createElement("div");
      bar.style.cssText = "display:flex;gap:8px;align-items:center;margin-bottom:8px;flex-wrap:wrap";
      if (this.searchable) {
        var inp = document.createElement("input");
        inp.type = "search";
        inp.placeholder = "Filter rows…";
        inp.value = this.query;
        inp.style.cssText = "flex:1;min-width:160px;padding:6px 10px;border:1px solid rgba(128,128,128,.3);border-radius:7px;background:transparent;color:inherit;font:inherit";
        inp.addEventListener("input", function () { self.query = inp.value; self.page = 0; self._renderBody(tbody, meta); });
        bar.appendChild(inp);
      }
      var meta = document.createElement("span");
      meta.style.cssText = "font-size:12px;opacity:.7;font-variant-numeric:tabular-nums";
      bar.appendChild(meta);
      if (this.exportable) {
        var btn = document.createElement("button");
        btn.type = "button";
        btn.textContent = "CSV";
        btn.style.cssText = "padding:5px 10px;border:1px solid rgba(128,128,128,.3);border-radius:7px;background:transparent;color:inherit;font:inherit;cursor:pointer";
        btn.addEventListener("click", function () {
          var csv = self.toCSV();
          if (window.claude && typeof window.claude.use === "function") {
            window.claude.use("downloads").then(function (dl) {
              if (dl) return dl.save({ filename: "table.csv", data: csv });
            }).catch(function () {});
          }
        });
        bar.appendChild(btn);
      }
      wrap.appendChild(bar);
    }

    var scroller = document.createElement("div");
    scroller.style.cssText = "overflow:auto;border:1px solid rgba(128,128,128,.22);border-radius:9px";
    var table = document.createElement("table");
    table.style.cssText = "width:100%;border-collapse:collapse;font-variant-numeric:tabular-nums";
    var thead = document.createElement("thead");
    var hr = document.createElement("tr");
    this.columns.forEach(function (c) {
      var th = document.createElement("th");
      th.style.cssText = "text-align:left;padding:8px 10px;border-bottom:1px solid rgba(128,128,128,.22);cursor:pointer;user-select:none;white-space:nowrap;font-weight:600";
      var arrow = self.sortCol === c.key ? (self.sortDir > 0 ? " ▲" : " ▼") : "";
      th.textContent = String(c.label || c.key) + arrow;
      th.addEventListener("click", function () {
        if (self.sortCol === c.key) self.sortDir = -self.sortDir;
        else { self.sortCol = c.key; self.sortDir = 1; }
        self.render();
      });
      hr.appendChild(th);
    });
    thead.appendChild(hr);
    table.appendChild(thead);
    var tbody = document.createElement("tbody");
    table.appendChild(tbody);
    scroller.appendChild(table);
    wrap.appendChild(scroller);
    el.appendChild(wrap);
    this._renderBody(tbody, wrap.querySelector("span"));
  };

  MagpieGrid.prototype._renderBody = function (tbody, meta) {
    var rows = this.filtered();
    var start = this.page * this.pageSize;
    var slice = rows.slice(start, start + this.pageSize);
    tbody.textContent = "";
    var cols = this.columns;
    slice.forEach(function (r) {
      var tr = document.createElement("tr");
      cols.forEach(function (c) {
        var td = document.createElement("td");
        td.style.cssText = "padding:7px 10px;border-bottom:1px solid rgba(128,128,128,.12)";
        var val = r ? r[c.key] : "";
        td.textContent = typeof c.format === "function" ? String(c.format(val, r)) : (val == null ? "" : String(val));
        tr.appendChild(td);
      });
      tbody.appendChild(tr);
    });
    if (meta) meta.textContent = rows.length + " rows";
  };

  root.MagpieGrid = MagpieGrid;
})(typeof window !== "undefined" ? window : globalThis);
