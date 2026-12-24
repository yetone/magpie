package artifact

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/MoeForge/moejs"
	"github.com/MoeForge/moejs/eventloop"
	"github.com/MoeForge/moejs/webapi"

	"github.com/yetone/magpie/internal/lazyre"
)

// Endpoints sandbox (runtime contract 0.2.110): runs an artifact's declared
// endpoint handler script (and agent run_script invocations) inside an
// isolated pure-Go moejs JavaScript VM with strict memory (32 MiB) and
// execution timeout limits, with controlled access to the artifact's db.

const (
	endpointTimeout = 15 * time.Second
	endpointHeap    = 32 << 20
	maxHandlerSize  = 1 << 20
	maxScriptLogs   = 32 << 10
)

// vmTurns has a place for each script that runs: one takes a core for up to
// endpointTimeout and endpointHeap of memory, and a page may ask for any
// number at once.
var vmTurns = make(chan struct{}, 4)

// takeVMTurn waits for one of vmTurns' places, at most endpointTimeout.
func takeVMTurn(ctx context.Context) (func(), error) {
	ctx, cancel := context.WithTimeout(ctx, endpointTimeout)
	defer cancel()
	select {
	case vmTurns <- struct{}{}:
		return func() { <-vmTurns }, nil
	case <-ctx.Done():
		return nil, errors.New("too many scripts of artifacts are running; try again")
	}
}

// readHandler reads a handler's or reducer's source.
func readHandler(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxHandlerSize+1))
	if err != nil {
		return "", err
	}
	if len(b) > maxHandlerSize {
		return "", fmt.Errorf("a handler script is at most %d MiB", maxHandlerSize>>20)
	}
	return string(b), nil
}

// EndpointFormFile is one uploaded file entry passed to an endpoint handler
// via multipart/FormData encoding.
type EndpointFormFile struct {
	Name        string `json:"name"`
	Filename    string `json:"filename,omitempty"`
	ContentType string `json:"contentType,omitempty"`
	DataBase64  string `json:"dataBase64"`
}

// EndpointRequest is an incoming call to an artifact's endpoint handler.
type EndpointRequest struct {
	Method     string             `json:"method"`
	Path       string             `json:"path"`
	Params     map[string]string  `json:"params,omitempty"`
	Query      map[string]string  `json:"query,omitempty"`
	Headers    map[string]string  `json:"headers,omitempty"`
	Body       any                `json:"body,omitempty"`
	BodyBase64 string             `json:"bodyBase64,omitempty"`
	FormFields map[string]string  `json:"formFields,omitempty"`
	FormFiles  []EndpointFormFile `json:"formFiles,omitempty"`
}

// EndpointResponse is the normalized HTTP-style answer from an endpoint handler.
type EndpointResponse struct {
	Status     int               `json:"status"`
	Headers    map[string]string `json:"headers,omitempty"`
	Body       any               `json:"body"`
	BodyBase64 string            `json:"bodyBase64,omitempty"`
	IsBase64   bool              `json:"isBase64,omitempty"`
	Chunks     []string          `json:"chunks,omitempty"`
}

// ScriptRunResult is the outcome of running an ad-hoc script against an artifact.
type ScriptRunResult struct {
	Result any    `json:"result,omitempty"`
	Logs   string `json:"logs,omitempty"`
	Error  string `json:"error,omitempty"`
}

var (
	endpointExportDefaultRe = lazyre.New(`(?m)^[ \t]*export[ \t]+default\b[ \t]*`)
	endpointHeaderNameRe    = lazyre.New(`^[!#$%&'*+.^_` + "`" + `|~0-9A-Za-z-]+$`)
)

// MatchEndpointPath checks whether method + reqPath matches any declared
// OpenAPI path template (e.g. "/items/{id}") and extracts path parameters.
func MatchEndpointPath(paths map[string]map[string]json.RawMessage, method, reqPath string) (map[string]string, bool) {
	if len(paths) == 0 {
		return nil, true
	}
	_, params, ok := matchEndpoint(paths, method, reqPath)
	return params, ok
}

// endpointSegs is a path's or a template's segments, one "/" at its end left
// out.
func endpointSegs(p string) []string {
	if len(p) > 1 {
		p = strings.TrimSuffix(p, "/")
	}
	return strings.Split(strings.TrimPrefix(p, "/"), "/")
}

// endpointParam is the parameter a template's segment names, "" for one that
// is written as it is.
func endpointParam(seg string) string {
	if len(seg) > 2 && strings.HasPrefix(seg, "{") && strings.HasSuffix(seg, "}") {
		return seg[1 : len(seg)-1]
	}
	return ""
}

// matchEndpoint is the declared template method + reqPath is, with its
// parameters: where several fit, the one written out furthest, as OpenAPI
// has it (/items/mine before /items/{id}).
func matchEndpoint(paths map[string]map[string]json.RawMessage, method, reqPath string) (tmpl string, params map[string]string, ok bool) {
	method = strings.ToUpper(strings.TrimSpace(method))
	got := endpointSegs(reqPath)
	var best string // tmpl with each parameter as \xff, which sorts last
	for t, ops := range paths {
		declared := false
		for m := range ops {
			declared = declared || strings.ToUpper(m) == method
		}
		segs := endpointSegs(t)
		if !declared || !strings.HasPrefix(t, "/") || len(segs) != len(got) {
			continue
		}
		ps, fits := map[string]string{}, true
		for i, seg := range segs {
			if name := endpointParam(seg); name != "" {
				fits = fits && got[i] != ""
				ps[name], segs[i] = got[i], "\xff"
			} else {
				fits = fits && seg == got[i]
			}
		}
		if key := strings.Join(segs, "/"); fits && (!ok || key < best || key == best && t < tmpl) {
			tmpl, params, best, ok = t, ps, key, true
		}
	}
	return tmpl, params, ok
}

// EndpointPath is the path of a call to the declared endpoint tmpl, its
// parameters from param. A caller allowed this endpoint alone (a tool of
// another page's manifest) can't reach another through a parameter: one that
// holds a separator, or makes the path of an endpoint written out, is
// refused.
func EndpointPath(cfg *EndpointsConfig, method, tmpl string, param func(name string) (string, bool)) (string, error) {
	segs := endpointSegs(tmpl)
	for i, seg := range segs {
		name := endpointParam(seg)
		if name == "" {
			continue
		}
		v, ok := param(name)
		if !ok || v == "" {
			return "", fmt.Errorf("%s %s needs %s", method, tmpl, name)
		}
		// read as a URL's too: a handler may take the path apart as one
		plain := v
		if u, err := url.PathUnescape(v); err == nil {
			plain = u
		}
		if strings.ContainsAny(v+plain, `/\?#`) || plain == "." || plain == ".." {
			return "", fmt.Errorf("%s %s: %q can't be its %s", method, tmpl, v, name)
		}
		segs[i] = v
	}
	p := "/" + strings.Join(segs, "/")
	if got, _, ok := matchEndpoint(cfg.Paths, method, p); !ok || got != tmpl {
		return "", fmt.Errorf("%s %s is another endpoint than %s", method, p, tmpl)
	}
	return p, nil
}

// endpointHandlers is the files an artifact with caps may run as its
// endpoints' handler, the first that is there: EndpointsConfig.Entry, then
// the usual names.
func endpointHandlers(caps Capabilities) []string {
	var names []string
	if raw, ok := caps["endpoints"]; ok {
		if cfg, err := ParseEndpointsConfig(raw); err == nil && cfg.Entry != "" {
			names = append(names, cfg.Entry)
		}
	}
	return append(names, "_endpoints.js", "endpoints.js", "server/endpoints.js", "api/endpoints.js")
}

// EndpointHandlerFile locates the endpoint script file inside version n of
// artifact id (endpointHandlers).
func EndpointHandlerFile(a *Artifact, n int) (name string, src string, err error) {
	v := a.Version(n)
	if v == nil {
		return "", "", ErrNotFound
	}
	for _, c := range endpointHandlers(v.Capabilities) {
		p, _, ferr := File(a.ID, v.N, c)
		if ferr != nil {
			continue
		}
		src, rerr := readHandler(p)
		if rerr != nil {
			return "", "", rerr
		}
		return c, src, nil
	}
	return "", "", ErrNotFound
}

// errEndpointEnv: secrets that can't be read are not "none set". The page
// reads this error, so it says nothing of the file.
var errEndpointEnv = errors.New("tool_error: the endpoint's secrets (env.json) can't be read")

func normalizeHandlerModule(code string) string {
	// Rewrite leading `export default` into `__epExport =` so plain ES modules run in moejs.
	if loc := endpointExportDefaultRe.FindStringIndex(code); loc != nil {
		code = code[:loc[0]] + "globalThis.__epExport = " + code[loc[1]:]
	}
	return code
}

func bindDBHelpers(vm *moejs.Runtime, db *DB) error {
	if db == nil {
		return vm.SetGlobal("__magpieDB", map[string]any{})
	}
	toJS := func(v any) (moejs.Value, error) {
		b, err := json.Marshal(v)
		if err != nil {
			return moejs.Undefined(), err
		}
		return vm.ParseJSON(b)
	}
	fromJS := func(v moejs.Value) (any, error) {
		if v.IsNullish() {
			return nil, nil
		}
		b, err := vm.AppendJSON(nil, v)
		if err != nil {
			return nil, err
		}
		var out any
		if err := json.Unmarshal(b, &out); err != nil {
			return nil, err
		}
		return out, nil
	}
	helpers := map[string]any{
		"get": moejs.NativeFunc(func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			p := ""
			if len(args) > 0 && !args[0].IsNullish() {
				p = args[0].String()
			}
			d, err := db.Get(p)
			if err != nil {
				return moejs.Undefined(), err
			}
			if d == nil {
				return moejs.Null(), nil
			}
			return toJS(d)
		}),
		"set": moejs.NativeFunc(func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			if len(args) < 2 {
				return moejs.Undefined(), errors.New("db.set(path, data) requires 2 arguments")
			}
			raw, err := fromJS(args[1])
			if err != nil {
				return moejs.Undefined(), err
			}
			m, ok := raw.(map[string]any)
			if !ok {
				return moejs.Undefined(), errors.New("db.set data must be a plain object")
			}
			if err := db.Set(args[0].String(), m); err != nil {
				return moejs.Undefined(), err
			}
			return moejs.Bool(true), nil
		}),
		"update": moejs.NativeFunc(func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			if len(args) < 2 {
				return moejs.Undefined(), errors.New("db.update(path, data) requires 2 arguments")
			}
			raw, err := fromJS(args[1])
			if err != nil {
				return moejs.Undefined(), err
			}
			m, ok := raw.(map[string]any)
			if !ok {
				return moejs.Undefined(), errors.New("db.update data must be a plain object")
			}
			if err := db.Update(args[0].String(), m); err != nil {
				return moejs.Undefined(), err
			}
			return moejs.Bool(true), nil
		}),
		"delete": moejs.NativeFunc(func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			if len(args) < 1 {
				return moejs.Undefined(), errors.New("db.delete(path) requires a path")
			}
			if err := db.Delete(args[0].String()); err != nil {
				return moejs.Undefined(), err
			}
			return moejs.Bool(true), nil
		}),
		"query": moejs.NativeFunc(func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			if len(args) < 1 {
				return moejs.Undefined(), errors.New("db.query(collection, opts?) requires a collection")
			}
			q := Query{Collection: args[0].String()}
			if len(args) > 1 && !args[1].IsNullish() {
				b, err := vm.AppendJSON(nil, args[1])
				if err == nil {
					_ = json.Unmarshal(b, &q)
					if q.Collection == "" {
						q.Collection = args[0].String()
					}
				}
			}
			docs, err := db.Run(q)
			if err != nil {
				return moejs.Undefined(), err
			}
			if docs == nil {
				docs = []*Doc{}
			}
			return toJS(docs)
		}),
	}
	return vm.SetGlobal("__magpieDB", helpers)
}

func runMoeJSAsync(ctx context.Context, setupCode string, db *DB) (val any, logs string, err error) {
	return runMoeJSAsyncWithOrigins(ctx, setupCode, db, nil)
}

func runMoeJSAsyncWithOrigins(ctx context.Context, setupCode string, db *DB, allowedOrigins []string) (val any, logs string, err error) {
	done, err := takeVMTurn(ctx)
	if err != nil {
		return nil, "", err
	}
	defer done()
	ctx, cancel := context.WithTimeout(ctx, endpointTimeout)
	defer cancel()

	vm := moejs.NewRuntime(moejs.Options{MutableIntrinsics: true, MaxDynamicSource: -1, MemoryLimit: endpointHeap})
	loop, lerr := eventloop.New(vm, eventloop.Options{TaskTimeout: endpointTimeout})
	if lerr != nil {
		return nil, "", lerr
	}
	client, allowFn := newEndpointFetchClient(allowedOrigins)
	api, werr := webapi.Install(loop, webapi.Options{
		Client:  client,
		Allow:   allowFn,
		Context: ctx,
	})
	if werr != nil {
		return nil, "", werr
	}
	defer api.Close()

	watch := make(chan struct{})
	defer close(watch)
	go func() {
		select {
		case <-watch:
		case <-ctx.Done():
			loop.Interrupt(ctx.Err())
		}
	}()

	var logBuf strings.Builder
	logFn := moejs.NativeFunc(func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		parts := make([]string, len(args))
		for i, a := range args {
			parts[i] = a.String()
		}
		line := strings.Join(parts, " ") + "\n"
		if logBuf.Len()+len(line) <= maxScriptLogs {
			logBuf.WriteString(line)
		}
		return moejs.Undefined(), nil
	})
	_ = vm.SetGlobal("console", map[string]any{"log": logFn, "info": logFn, "warn": logFn, "error": logFn})
	if err := bindDBHelpers(vm, db); err != nil {
		return nil, "", err
	}
	if err := bindWebCryptoAndEncoding(vm); err != nil {
		return nil, "", err
	}

	var doneVal []byte
	var doneErr string
	settled := false
	_ = vm.SetGlobal("__epResolve", moejs.NativeFunc(func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if settled {
			return moejs.Undefined(), nil
		}
		settled = true
		if len(args) > 0 && !args[0].IsUndefined() {
			b, jerr := vm.AppendJSON(nil, args[0])
			if jerr != nil {
				doneErr = "handler returned a non-JSON value: " + jerr.Error()
			} else {
				doneVal = b
			}
		} else {
			doneVal = []byte("null")
		}
		loop.StopNoWait()
		return moejs.Undefined(), nil
	}))
	_ = vm.SetGlobal("__epReject", moejs.NativeFunc(func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if settled {
			return moejs.Undefined(), nil
		}
		settled = true
		if len(args) > 0 && !args[0].IsNullish() {
			doneErr = args[0].String()
		} else {
			doneErr = "endpoint handler rejected"
		}
		loop.StopNoWait()
		return moejs.Undefined(), nil
	}))

	preludeProg, perr := moejs.CompileScript("web-prelude.js", endpointWebPrelude)
	if perr != nil {
		return nil, "", fmt.Errorf("internal prelude compile error: %w", perr)
	}
	prog, cerr := moejs.CompileScript("endpoints.js", setupCode)
	if cerr != nil {
		return nil, logBuf.String(), fmt.Errorf("syntax error: %w", cerr)
	}
	rerr := loop.Run(func(rt *moejs.Runtime) error {
		if _, err := rt.RunScript(preludeProg); err != nil {
			return err
		}
		_, err := rt.RunScript(prog)
		return err
	})
	if rerr != nil && !settled {
		return nil, logBuf.String(), rerr
	}
	if !settled {
		return nil, logBuf.String(), errors.New("endpoint promise never settled")
	}
	if doneErr != "" {
		return nil, logBuf.String(), errors.New(doneErr)
	}
	var out any
	if len(doneVal) > 0 {
		if uerr := json.Unmarshal(doneVal, &out); uerr != nil {
			return nil, logBuf.String(), fmt.Errorf("malformed JSON answer: %w", uerr)
		}
	}
	return out, logBuf.String(), nil
}

// InvokeEndpoint executes the artifact's endpoint handler for req inside an
// isolated moejs sandbox with db access scoped to who.
func InvokeEndpoint(ctx context.Context, id string, version int, req EndpointRequest, who Viewer) (*EndpointResponse, error) {
	a, err := Get(id)
	if err != nil {
		return nil, err
	}
	v := a.Version(version)
	if v == nil {
		return nil, ErrNotFound
	}
	if !v.Capabilities.Has("endpoints") {
		return nil, fmt.Errorf("not_granted: this version does not declare endpoints")
	}
	cfg, err := ParseEndpointsConfig(v.Capabilities["endpoints"])
	if err != nil {
		return nil, err
	}
	req.Method = strings.ToUpper(strings.TrimSpace(req.Method))
	if req.Method == "" {
		req.Method = "GET"
	}
	if !endpointMethods[req.Method] {
		return nil, fmt.Errorf("invalid_request: unsupported method %q", req.Method)
	}
	if !strings.HasPrefix(req.Path, "/") || len(req.Path) > 200 {
		return nil, errors.New("invalid_request: path must start with '/' and be at most 200 chars")
	}
	params, ok := MatchEndpointPath(cfg.Paths, req.Method, req.Path)
	if !ok {
		return nil, fmt.Errorf("invalid_request: no endpoint for %s %s is declared by this artifact", req.Method, req.Path)
	}
	req.Params = params

	_, handlerSrc, herr := EndpointHandlerFile(a, v.N)
	if herr != nil {
		if errors.Is(herr, ErrNotFound) {
			return nil, errors.New("tool_error: no endpoint handler script found (add _endpoints.js or set capabilities.endpoints.entry)")
		}
		return nil, herr
	}

	db, err := OpenDB(a.ID, v.N, who)
	if err != nil {
		return nil, err
	}
	envMap, err := GetEndpointEnv(a.ID)
	if err != nil {
		return nil, errEndpointEnv
	}

	reqObj := map[string]any{
		"method":     req.Method,
		"path":       req.Path,
		"params":     req.Params,
		"query":      req.Query,
		"headers":    req.Headers,
		"body":       req.Body,
		"bodyBase64": req.BodyBase64,
		"formFields": req.FormFields,
		"formFiles":  req.FormFiles,
		"viewer": map[string]any{
			"id":      who.ID,
			"level":   who.Level.String(),
			"isOwner": who.Level >= LevelOwner || who.Agent,
		},
	}
	artObj := map[string]any{"id": a.ID, "version": v.N}

	reqJSON, _ := json.Marshal(reqObj)
	artJSON, _ := json.Marshal(artObj)
	envJSON, _ := json.Marshal(envMap)

	driver := fmt.Sprintf(`
const module = { exports: {} };
const exports = module.exports;
const db = {
  get: async (p) => __magpieDB.get(p),
  set: async (p, d) => __magpieDB.set(p, d),
  update: async (p, d) => __magpieDB.update(p, d),
  delete: async (p) => __magpieDB.delete(p),
  query: async (c, o) => __magpieDB.query(c, o),
};
function __b64ToBytes(b64) {
  const s = atob(String(b64 || ""));
  const out = new Uint8Array(s.length);
  for (let i = 0; i < s.length; i++) out[i] = s.charCodeAt(i);
  return out;
}
function __bytesToB64(bytes) {
  const u = bytes instanceof Uint8Array ? bytes : new Uint8Array(bytes);
  let s = "";
  for (let i = 0; i < u.length; i++) s += String.fromCharCode(u[i]);
  return btoa(s);
}
%s;
(async () => {
  const req = %s;
  req.arrayBuffer = async () => {
    if (req.bodyBase64) return __b64ToBytes(req.bodyBase64).buffer;
    if (typeof req.body === "string") return new TextEncoder().encode(req.body).buffer;
    return new TextEncoder().encode(JSON.stringify(req.body ?? null)).buffer;
  };
  req.bytes = async () => new Uint8Array(await req.arrayBuffer());
  req.formData = async () => {
    const fields = req.formFields && typeof req.formFields === "object" ? req.formFields : {};
    const files = Array.isArray(req.formFiles) ? req.formFiles : [];
    const list = [];
    for (const k of Object.keys(fields)) list.push([k, String(fields[k])]);
    for (const f of files) {
      const data = __b64ToBytes(f.dataBase64 || "");
      list.push([f.name, { name: f.filename || f.name, type: f.contentType || "application/octet-stream", size: data.length, bytes: async () => data, arrayBuffer: async () => data.buffer, text: async () => new TextDecoder().decode(data) }]);
    }
    return {
      get: (k) => { const found = list.find((e) => e[0] === k); return found ? found[1] : null; },
      getAll: (k) => list.filter((e) => e[0] === k).map((e) => e[1]),
      has: (k) => list.some((e) => e[0] === k),
      entries: () => list.slice(),
      files: files.map((f) => ({ name: f.name, filename: f.filename || f.name, contentType: f.contentType || "application/octet-stream", bytes: __b64ToBytes(f.dataBase64 || "") })),
    };
  };
  const ctx = { db, artifact: %s, env: %s };
  const target = globalThis.__epExport || module.exports.default || module.exports;
  let res;
  if (typeof target === "function") {
    res = await target(req, ctx);
  } else if (target && typeof target.fetch === "function") {
    res = await target.fetch(req, ctx);
  } else if (target && typeof target === "object") {
    const key = req.method + " " + req.path;
    const fn = target[key] || target[req.path] || target[req.method.toLowerCase()];
    if (typeof fn === "function") {
      res = await fn(req, ctx);
    } else {
      throw new Error("no handler matched " + key);
    }
  } else {
    throw new Error("endpoint module must export a handler function or { fetch }");
  }
  if (res && typeof res === "object" && typeof res.arrayBuffer === "function" && typeof res.status === "number") {
    const hdrs = {};
    if (res.headers && typeof res.headers.forEach === "function") {
      res.headers.forEach((v, k) => { hdrs[k] = String(v); });
    }
    const ct = String(hdrs["content-type"] || "").toLowerCase();
    if (ct.includes("text/event-stream")) {
      const chunks = [];
      if (res.body && typeof res.body.getReader === "function") {
        const reader = res.body.getReader();
        const dec = new TextDecoder();
        let total = 0;
        while (chunks.length < 256 && total < 1048576) {
          const step = await reader.read();
          if (step.done) break;
          const piece = typeof step.value === "string" ? step.value : dec.decode(step.value, { stream: true });
          total += piece.length;
          chunks.push(piece);
        }
      } else {
        const txt = await res.text();
        if (txt) chunks.push(txt);
      }
      return { status: res.status, headers: hdrs, chunks };
    }
    const buf = new Uint8Array(await res.arrayBuffer());
    if (buf.length > 1048576) throw new Error("endpoint binary response exceeds 1 MiB");
    if (ct.includes("application/json")) {
      const txt = new TextDecoder().decode(buf);
      let parsed = txt;
      try { parsed = JSON.parse(txt); } catch (_) {}
      return { status: res.status, headers: hdrs, body: parsed };
    }
    if (ct.startsWith("text/") || ct === "") {
      return { status: res.status, headers: hdrs, body: new TextDecoder().decode(buf) };
    }
    return { status: res.status, headers: hdrs, bodyBase64: __bytesToB64(buf), isBase64: true };
  }
  if (res && typeof res === "object" && !Array.isArray(res) && typeof res.status === "number") {
    if (res.body instanceof Uint8Array) {
      return { status: res.status, headers: res.headers, bodyBase64: __bytesToB64(res.body), isBase64: true };
    }
    return res;
  }
  return { status: 200, body: res === undefined ? null : res };
})().then(__epResolve, (e) => __epReject(e && e.message ? (e.cause ? e.message + ": " + (e.cause.message || String(e.cause)) : e.message) : String(e)));
`, normalizeHandlerModule(handlerSrc), string(reqJSON), string(artJSON), string(envJSON))

	raw, _, rerr := runMoeJSAsyncWithOrigins(ctx, driver, db, endpointAllowedOrigins(v.Capabilities))
	if rerr != nil {
		return nil, fmt.Errorf("tool_error: %w", rerr)
	}
	return normalizeEndpointResponse(raw)
}

func normalizeEndpointResponse(raw any) (*EndpointResponse, error) {
	m, ok := raw.(map[string]any)
	if !ok {
		return &EndpointResponse{Status: 200, Body: raw}, nil
	}
	status := 200
	if sv, has := m["status"]; has {
		sf, ok := sv.(float64)
		if !ok || sf != float64(int(sf)) || int(sf) < 200 || int(sf) > 599 {
			return nil, errors.New("tool_error: handler returned invalid HTTP status")
		}
		status = int(sf)
	}
	var hdrs map[string]string
	if hv, has := m["headers"]; has && hv != nil {
		hm, ok := hv.(map[string]any)
		if !ok {
			return nil, errors.New("tool_error: handler returned malformed headers")
		}
		hdrs = map[string]string{}
		for k, v := range hm {
			vs, ok := v.(string)
			if !ok || !endpointHeaderNameRe.MatchString(k) || strings.ContainsAny(vs, "\r\n\x00") {
				continue
			}
			low := strings.ToLower(k)
			if low == "set-cookie" || low == "set-cookie2" {
				continue
			}
			hdrs[k] = vs
		}
	}
	out := &EndpointResponse{Status: status, Headers: hdrs, Body: m["body"]}
	if isB64, _ := m["isBase64"].(bool); isB64 {
		b64, _ := m["bodyBase64"].(string)
		if len(b64) > (1<<20)*4/3+16 {
			return nil, errors.New("tool_error: binary response exceeds 1 MiB")
		}
		out.BodyBase64 = b64
		out.IsBase64 = true
		out.Body = nil
	}
	if rawChunks, ok := m["chunks"].([]any); ok && len(rawChunks) > 0 {
		chunks := make([]string, 0, min(len(rawChunks), 256))
		total := 0
		for _, item := range rawChunks {
			if len(chunks) >= 256 {
				break
			}
			s, _ := item.(string)
			total += len(s)
			if total > 1<<20 {
				break
			}
			chunks = append(chunks, s)
		}
		out.Chunks = chunks
		out.Body = nil
	}
	return out, nil
}

// RunEndpointScript executes an ad-hoc JS snippet against artifact id's db
// (used by agent MCP `artifact_endpoints` action `run_script`).
func RunEndpointScript(ctx context.Context, id string, version int, code string, args json.RawMessage, who Viewer) (*ScriptRunResult, error) {
	a, err := Get(id)
	if err != nil {
		return nil, err
	}
	v := a.Version(version)
	if v == nil {
		return nil, ErrNotFound
	}
	db, err := OpenDB(a.ID, v.N, who)
	if err != nil {
		return nil, err
	}
	envMap, err := GetEndpointEnv(a.ID)
	if err != nil {
		return nil, errEndpointEnv
	}
	argsLiteral := "{}"
	if len(args) > 0 && json.Valid(args) {
		argsLiteral = string(args)
	}
	envJSON, _ := json.Marshal(envMap)
	driver := fmt.Sprintf(`
const db = {
  get: async (p) => __magpieDB.get(p),
  set: async (p, d) => __magpieDB.set(p, d),
  update: async (p, d) => __magpieDB.update(p, d),
  delete: async (p) => __magpieDB.delete(p),
  query: async (c, o) => __magpieDB.query(c, o),
};
const args = %s;
const env = %s;
(async () => {
%s
})().then(__epResolve, (e) => __epReject(e && e.message ? (e.cause ? e.message + ": " + (e.cause.message || String(e.cause)) : e.message) : String(e)));
`, argsLiteral, string(envJSON), code)

	res, logs, rerr := runMoeJSAsyncWithOrigins(ctx, driver, db, endpointAllowedOrigins(v.Capabilities))
	out := &ScriptRunResult{Result: res, Logs: logs}
	if rerr != nil {
		out.Error = rerr.Error()
	}
	return out, nil
}
