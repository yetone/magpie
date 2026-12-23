package artifact

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/proc"
)

// Bun-backed sandbox runtime for artifact `endpoints` handlers and `run_script`:
// provides full ES/Web APIs (async/await, timers, crypto.subtle, URL,
// TextEncoder/Decoder), per-artifact ctx.env secrets, db access over an
// authenticated loopback RPC bridge, and SSRF-safe outbound `fetch` strictly
// restricted to declared capabilities.network.origins. Falls back seamlessly to
// moejs when Bun is not installed.

const (
	endpointFetchMaxBody = 2 << 20
	endpointBunOutLimit  = 4 << 20
	endpointBunSentinel  = "\n__MAGPIE_EP_RESULT__:"
)

// endpointBunBin locates the Bun executable; overridden in tests to test
// fallback or stubbing cleanly.
var endpointBunBin = defaultEndpointBunBin

// allowLoopbackEndpointFetch lets unit tests exercise scoped fetch against
// local httptest.Server origins while production strictly blocks all loopback,
// link-local, CGNAT, and RFC1918 targets.
var allowLoopbackEndpointFetch = false

func defaultEndpointBunBin() string {
	if strings.EqualFold(strings.TrimSpace(os.Getenv("MAGPIE_ENDPOINTS_RUNTIME")), "moejs") {
		return ""
	}
	if b := strings.TrimSpace(os.Getenv("MAGPIE_BUN")); b != "" {
		if fi, err := os.Stat(b); err == nil && !fi.IsDir() {
			return b
		}
	}
	exeName := "bun"
	magpieName := "magpie-bun"
	if runtime.GOOS == "windows" {
		exeName = "bun.exe"
		magpieName = "magpie-bun.exe"
	}
	// Check Magpie's managed Bun installation directory first.
	for _, root := range []string{appdir.Runtime("bun"), filepath.Join(appdir.Runtime("bun"), "musl")} {
		if ents, err := os.ReadDir(root); err == nil {
			for i := len(ents) - 1; i >= 0; i-- {
				if !ents[i].IsDir() {
					continue
				}
				for _, nm := range []string{magpieName, exeName} {
					p := filepath.Join(root, ents[i].Name(), nm)
					if fi, serr := os.Stat(p); serr == nil && !fi.IsDir() {
						return p
					}
				}
			}
		}
	}
	if p, err := proc.LookPath("bun"); err == nil {
		return p
	}
	if home, err := os.UserHomeDir(); err == nil {
		p := filepath.Join(home, ".bun", "bin", exeName)
		if fi, serr := os.Stat(p); serr == nil && !fi.IsDir() {
			return p
		}
	}
	return ""
}

func isPublicEndpointAddr(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsValid() {
		return false
	}
	if allowLoopbackEndpointFetch && ip.IsLoopback() {
		return true
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() || ip.IsInterfaceLocalMulticast() {
		return false
	}
	// Block RFC 6598 Carrier-Grade NAT (100.64.0.0/10) and IPv4 benchmark/reserved ranges.
	if ip.Is4() {
		b := ip.As4()
		if b[0] == 100 && b[1] >= 64 && b[1] <= 127 {
			return false
		}
		if b[0] == 192 && b[1] == 0 && b[2] == 0 {
			return false
		}
		if b[0] == 198 && (b[1] == 18 || b[1] == 19) {
			return false
		}
		if b[0] >= 240 {
			return false
		}
	}
	return true
}

func endpointOriginOf(rawURL string) (string, *url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return "", nil, errors.New("invalid_request: fetch URL must be an http or https URL without credentials")
	}
	return strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host), u, nil
}

func endpointFetchAllowed(rawURL string, allowedOrigins []string) (*url.URL, error) {
	origin, u, err := endpointOriginOf(rawURL)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(allowedOrigins, origin) {
		return nil, fmt.Errorf("not_granted: origin %s is not declared in capabilities.network.origins", origin)
	}
	return u, nil
}

func newEndpointHTTPClient(allowedOrigins []string) *http.Client {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	tr := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
			if err != nil || len(ips) == 0 {
				return nil, fmt.Errorf("cannot resolve host %q", host)
			}
			for _, ip := range ips {
				if !isPublicEndpointAddr(ip) {
					return nil, fmt.Errorf("not_granted: host %q resolves to blocked address %s", host, ip.String())
				}
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(ips[0].String(), port))
		},
	}
	return &http.Client{
		Transport: tr,
		Timeout:   10 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			if _, err := endpointFetchAllowed(req.URL.String(), allowedOrigins); err != nil {
				return err
			}
			return nil
		},
	}
}

type bunSandboxSpec struct {
	Mode           string // "endpoint" or "script"
	Code           string
	Req            any
	Artifact       any
	Env            map[string]string
	Args           json.RawMessage
	DB             *DB
	AllowedOrigins []string
}

func startEndpointRPCBridge(db *DB, allowedOrigins []string) (rpcURL, token string, shutdown func(), err error) {
	tb := make([]byte, 32)
	if _, err := rand.Read(tb); err != nil {
		return "", "", nil, err
	}
	token = hex.EncodeToString(tb)
	client := newEndpointHTTPClient(allowedOrigins)

	mux := http.NewServeMux()
	auth := func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method != http.MethodPost || r.Header.Get("X-Magpie-RPC") != token {
			http.Error(w, "forbidden", http.StatusForbidden)
			return false
		}
		return true
	}
	writeRPC := func(w http.ResponseWriter, code int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(v)
	}

	mux.HandleFunc("/db", func(w http.ResponseWriter, r *http.Request) {
		if !auth(w, r) {
			return
		}
		if db == nil {
			writeRPC(w, http.StatusForbidden, map[string]any{"error": "db unavailable"})
			return
		}
		var req struct {
			Op         string         `json:"op"`
			Path       string         `json:"path"`
			Data       map[string]any `json:"data"`
			Collection string         `json:"collection"`
			Query      *Query         `json:"query"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&req); err != nil {
			writeRPC(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		switch req.Op {
		case "get":
			d, err := db.Get(req.Path)
			if err != nil {
				writeRPC(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
				return
			}
			writeRPC(w, http.StatusOK, map[string]any{"value": d})
		case "set":
			if req.Data == nil {
				writeRPC(w, http.StatusBadRequest, map[string]any{"error": "db.set data must be a plain object"})
				return
			}
			if err := db.Set(req.Path, req.Data); err != nil {
				writeRPC(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
				return
			}
			writeRPC(w, http.StatusOK, map[string]any{"value": true})
		case "update":
			if req.Data == nil {
				writeRPC(w, http.StatusBadRequest, map[string]any{"error": "db.update data must be a plain object"})
				return
			}
			if err := db.Update(req.Path, req.Data); err != nil {
				writeRPC(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
				return
			}
			writeRPC(w, http.StatusOK, map[string]any{"value": true})
		case "delete":
			if err := db.Delete(req.Path); err != nil {
				writeRPC(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
				return
			}
			writeRPC(w, http.StatusOK, map[string]any{"value": true})
		case "query":
			q := Query{Collection: req.Collection}
			if req.Query != nil {
				q = *req.Query
				if q.Collection == "" {
					q.Collection = req.Collection
				}
			}
			docs, err := db.Run(q)
			if err != nil {
				writeRPC(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
				return
			}
			if docs == nil {
				docs = []*Doc{}
			}
			writeRPC(w, http.StatusOK, map[string]any{"value": docs})
		default:
			writeRPC(w, http.StatusBadRequest, map[string]any{"error": "unknown db op"})
		}
	})

	mux.HandleFunc("/fetch", func(w http.ResponseWriter, r *http.Request) {
		if !auth(w, r) {
			return
		}
		var req struct {
			URL        string            `json:"url"`
			Method     string            `json:"method"`
			Headers    map[string]string `json:"headers"`
			BodyBase64 string            `json:"bodyBase64"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, endpointFetchMaxBody+64<<10)).Decode(&req); err != nil {
			writeRPC(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		targetURL, err := endpointFetchAllowed(req.URL, allowedOrigins)
		if err != nil {
			writeRPC(w, http.StatusForbidden, map[string]any{"error": err.Error()})
			return
		}
		method := strings.ToUpper(strings.TrimSpace(req.Method))
		if method == "" {
			method = http.MethodGet
		}
		var bodyReader io.Reader
		if req.BodyBase64 != "" {
			raw, derr := base64.StdEncoding.DecodeString(req.BodyBase64)
			if derr != nil {
				writeRPC(w, http.StatusBadRequest, map[string]any{"error": "invalid bodyBase64"})
				return
			}
			bodyReader = bytes.NewReader(raw)
		}
		outReq, err := http.NewRequestWithContext(r.Context(), method, targetURL.String(), bodyReader)
		if err != nil {
			writeRPC(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		for k, v := range req.Headers {
			if !endpointHeaderNameRe.MatchString(k) || strings.ContainsAny(v, "\r\n\x00") {
				continue
			}
			low := strings.ToLower(k)
			if low == "host" || low == "cookie" || low == "x-magpie-rpc" {
				continue
			}
			outReq.Header.Set(k, v)
		}
		resp, err := client.Do(outReq)
		if err != nil {
			writeRPC(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
			return
		}
		defer resp.Body.Close()
		rawResp, err := io.ReadAll(io.LimitReader(resp.Body, endpointFetchMaxBody+1))
		if err != nil {
			writeRPC(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
			return
		}
		if len(rawResp) > endpointFetchMaxBody {
			writeRPC(w, http.StatusBadGateway, map[string]any{"error": "remote response exceeds 2 MiB"})
			return
		}
		hdrs := map[string]string{}
		for k, vs := range resp.Header {
			low := strings.ToLower(k)
			if low == "set-cookie" || low == "set-cookie2" {
				continue
			}
			hdrs[low] = strings.Join(vs, ", ")
		}
		writeRPC(w, http.StatusOK, map[string]any{
			"status":     resp.StatusCode,
			"statusText": resp.Status,
			"headers":    hdrs,
			"bodyBase64": base64.StdEncoding.EncodeToString(rawResp),
		})
	})

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", "", nil, err
	}
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	return "http://" + ln.Addr().String(), token, func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
		client.CloseIdleConnections()
	}, nil
}

const bunSandboxRunner = `
const rawFetch = globalThis.fetch.bind(globalThis);
const writeOut = process.stdout.write.bind(process.stdout);
const Buf = Buffer;
const RPC_URL = process.env.MAGPIE_RPC_URL;
const RPC_TOK = process.env.MAGPIE_RPC_TOKEN;
const PAYLOAD_PATH = process.env.MAGPIE_EP_PAYLOAD;
const SENTINEL = "\n__MAGPIE_EP_RESULT__:";
const MAX_LOGS = 32768;

let logs = "";
const appendLog = (...args) => {
  const line = args.map((a) => (typeof a === "string" ? a : (() => { try { return JSON.stringify(a); } catch { return String(a); } })())).join(" ") + "\n";
  if (logs.length + line.length <= MAX_LOGS) logs += line;
};
const sandboxConsole = { log: appendLog, info: appendLog, warn: appendLog, error: appendLog };

async function rpc(path, payload) {
  const r = await rawFetch(RPC_URL + path, {
    method: "POST",
    headers: { "Content-Type": "application/json", "X-Magpie-RPC": RPC_TOK },
    body: JSON.stringify(payload),
  });
  const j = await r.json();
  if (!r.ok || j.error) throw new Error(j.error || ("rpc status " + r.status));
  return j;
}

const db = {
  get: async (path) => (await rpc("/db", { op: "get", path: String(path ?? "") })).value,
  set: async (path, data) => (await rpc("/db", { op: "set", path: String(path ?? ""), data })).value,
  update: async (path, data) => (await rpc("/db", { op: "update", path: String(path ?? ""), data })).value,
  delete: async (path) => (await rpc("/db", { op: "delete", path: String(path ?? "") })).value,
  query: async (collection, query) => (await rpc("/db", { op: "query", collection: String(collection ?? ""), query: query || undefined })).value,
};

async function scopedFetch(input, init) {
  const url = typeof input === "string" ? input : (input && typeof input.url === "string" ? input.url : String(input));
  const method = (init && init.method) || (input && input.method) || "GET";
  const headers = {};
  const rawHeaders = (init && init.headers) || (input && input.headers);
  if (rawHeaders instanceof Headers) {
    rawHeaders.forEach((v, k) => { headers[k] = v; });
  } else if (Array.isArray(rawHeaders)) {
    for (const pair of rawHeaders) if (Array.isArray(pair) && pair.length >= 2) headers[String(pair[0])] = String(pair[1]);
  } else if (rawHeaders && typeof rawHeaders === "object") {
    for (const [k, v] of Object.entries(rawHeaders)) headers[k] = String(v);
  }
  let bodyBase64 = "";
  const rawBody = init && init.body !== undefined ? init.body : undefined;
  if (rawBody !== undefined && rawBody !== null) {
    let bytes;
    if (typeof rawBody === "string") bytes = new TextEncoder().encode(rawBody);
    else if (rawBody instanceof Uint8Array) bytes = rawBody;
    else if (rawBody instanceof ArrayBuffer) bytes = new Uint8Array(rawBody);
    else if (typeof rawBody.arrayBuffer === "function") bytes = new Uint8Array(await rawBody.arrayBuffer());
    else bytes = new TextEncoder().encode(String(rawBody));
    bodyBase64 = Buf.from(bytes).toString("base64");
  }
  const j = await rpc("/fetch", { url, method, headers, bodyBase64 });
  const bytes = Buf.from(j.bodyBase64 || "", "base64");
  return new Response(bytes, { status: j.status, statusText: j.statusText || "", headers: j.headers || {} });
}

const payload = JSON.parse(await Bun.file(PAYLOAD_PATH).text());
globalThis.fetch = scopedFetch;
try { Object.defineProperty(globalThis, "Bun", { value: undefined, configurable: false }); } catch { try { delete globalThis.Bun; } catch {} }
try { Object.defineProperty(globalThis, "process", { value: undefined, configurable: false }); } catch { try { delete globalThis.process; } catch {} }
try { Object.defineProperty(globalThis, "require", { value: undefined, configurable: false }); } catch { try { delete globalThis.require; } catch {} }

// Hide host runtime globals inside user code via parameter shadowing too.
const runUser = async () => {
  if (payload.mode === "script") {
    const AsyncFunction = Object.getPrototypeOf(async function () {}).constructor;
    const fn = new AsyncFunction("db", "args", "env", "fetch", "console", "Bun", "process", "require", "Deno", payload.code);
    return await fn(db, payload.args || {}, Object.freeze(Object.assign({}, payload.env || {})), scopedFetch, sandboxConsole, undefined, undefined, undefined, undefined);
  }
  const moduleObj = { exports: {} };
  const fn = new Function("module", "exports", "db", "fetch", "console", "Bun", "process", "require", "Deno", payload.code + "\nreturn globalThis.__epExport || module.exports.default || module.exports;");
  const target = fn(moduleObj, moduleObj.exports, db, scopedFetch, sandboxConsole, undefined, undefined, undefined, undefined);
  const ctx = { db, artifact: payload.artifact, env: Object.freeze(Object.assign({}, payload.env || {})), fetch: scopedFetch };
  const req = payload.req;
  let res;
  if (typeof target === "function") res = await target(req, ctx);
  else if (target && typeof target.fetch === "function") res = await target.fetch(req, ctx);
  else if (target && typeof target === "object") {
    const key = req.method + " " + req.path;
    const handler = target[key] || target[req.path] || target[req.method.toLowerCase()];
    if (typeof handler === "function") res = await handler(req, ctx);
    else throw new Error("no handler matched " + key);
  } else {
    throw new Error("endpoint module must export a handler function or { fetch }");
  }
  if (res instanceof Response) {
    const hdrs = {};
    res.headers.forEach((v, k) => { hdrs[k] = v; });
    const txt = await res.text();
    let parsed = txt;
    try { parsed = JSON.parse(txt); } catch {}
    return { status: res.status, headers: hdrs, body: parsed };
  }
  if (res && typeof res === "object" && !Array.isArray(res) && typeof res.status === "number") return res;
  return { status: 200, body: res === undefined ? null : res };
};

try {
  const value = await runUser();
  writeOut(SENTINEL + JSON.stringify({ ok: true, value: value === undefined ? null : value, logs }) + "\n");
} catch (e) {
  const msg = e && e.message ? e.message : String(e);
  writeOut(SENTINEL + JSON.stringify({ ok: false, error: msg, logs }) + "\n");
}
`

func runBunSandbox(ctx context.Context, bin string, spec bunSandboxSpec) (val any, logs string, err error) {
	done, err := takeVMTurn(ctx)
	if err != nil {
		return nil, "", err
	}
	defer done()

	ctx, cancel := context.WithTimeout(ctx, endpointTimeout)
	defer cancel()

	rpcURL, rpcTok, shutdown, err := startEndpointRPCBridge(spec.DB, spec.AllowedOrigins)
	if err != nil {
		return nil, "", err
	}
	defer shutdown()

	tmpDir, err := os.MkdirTemp("", "magpie-ep-bun-*")
	if err != nil {
		return nil, "", err
	}
	defer os.RemoveAll(tmpDir)

	var argsVal any = map[string]any{}
	if len(spec.Args) > 0 && json.Valid(spec.Args) {
		_ = json.Unmarshal(spec.Args, &argsVal)
	}
	payloadBytes, err := json.Marshal(map[string]any{
		"mode":     spec.Mode,
		"code":     normalizeHandlerModule(spec.Code),
		"req":      spec.Req,
		"artifact": spec.Artifact,
		"env":      spec.Env,
		"args":     argsVal,
	})
	if err != nil {
		return nil, "", err
	}
	payloadPath := filepath.Join(tmpDir, "payload.json")
	runnerPath := filepath.Join(tmpDir, "runner.mjs")
	if err := os.WriteFile(payloadPath, payloadBytes, 0o600); err != nil {
		return nil, "", err
	}
	if err := os.WriteFile(runnerPath, []byte(bunSandboxRunner), 0o600); err != nil {
		return nil, "", err
	}

	cmd := proc.CommandContext(ctx, bin, "run", runnerPath)
	cmd.Dir = tmpDir
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + tmpDir,
		"TMPDIR=" + tmpDir,
		"NO_COLOR=1",
		"MAGPIE_RPC_URL=" + rpcURL,
		"MAGPIE_RPC_TOKEN=" + rpcTok,
		"MAGPIE_EP_PAYLOAD=" + payloadPath,
	}
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &limitedWriter{w: &outBuf, max: endpointBunOutLimit}
	cmd.Stderr = &limitedWriter{w: &errBuf, max: 64 << 10}

	runErr := cmd.Run()
	rawOut := outBuf.String()
	if idx := strings.LastIndex(rawOut, endpointBunSentinel); idx >= 0 {
		line := strings.TrimSpace(rawOut[idx+len(endpointBunSentinel):])
		if nl := strings.IndexByte(line, '\n'); nl >= 0 {
			line = line[:nl]
		}
		var res struct {
			OK    bool   `json:"ok"`
			Value any    `json:"value"`
			Logs  string `json:"logs"`
			Error string `json:"error"`
		}
		if jerr := json.Unmarshal([]byte(line), &res); jerr == nil {
			if !res.OK {
				return nil, res.Logs, errors.New(res.Error)
			}
			return res.Value, res.Logs, nil
		}
	}
	if ctx.Err() != nil {
		return nil, "", fmt.Errorf("endpoint timed out: %w", ctx.Err())
	}
	if runErr != nil {
		msg := strings.TrimSpace(errBuf.String())
		if msg == "" {
			msg = runErr.Error()
		}
		return nil, "", errors.New(msg)
	}
	return nil, "", errors.New("bun sandbox returned no result")
}

type limitedWriter struct {
	w   *bytes.Buffer
	max int
}

func (l *limitedWriter) Write(p []byte) (int, error) {
	rem := l.max - l.w.Len()
	if rem > 0 {
		if len(p) > rem {
			_, _ = l.w.Write(p[:rem])
		} else {
			_, _ = l.w.Write(p)
		}
	}
	return len(p), nil
}
