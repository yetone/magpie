package artifact

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"hash"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/MoeForge/moejs"

	"github.com/yetone/magpie/internal/netguard"
)

const (
	maxEndpointFetches   = 10
	maxEndpointRedirects = 5
	maxCryptoRandomBytes = 65536
	maxCryptoInputBytes  = 4 << 20
)

// endpointAllowLoopbackForTest lets unit tests exercise real httptest.Server
// round-trips over loopback while keeping production SSRF protection strict.
var endpointAllowLoopbackForTest atomic.Bool

// endpointAddrOK says an endpoint's fetch may connect to a: one on the open
// internet (netguard.Public, the gateway's rule for a URL magpie didn't
// choose). An IPv4 address inside an IPv6 one (NAT64, 6to4) is judged as
// itself.
func endpointAddrOK(a netip.Addr) bool {
	a = a.Unmap()
	return netguard.Public(a) || endpointAllowLoopbackForTest.Load() && a.IsLoopback()
}

// endpointAddrs is the addresses to dial of what a name resolved to: an
// error when any is not public. As for a provider's icon, a fake-IP
// resolver's answer (netguard.FakeIP: Clash's TUN, Surge) is dialled, since
// the TUN carries it to the host the name stands for, and the AAAA such a
// resolver makes up beside it is left out.
func endpointAddrs(host string, answers []netip.Addr) ([]netip.Addr, error) {
	var out []netip.Addr
	for _, a := range answers {
		switch {
		case endpointAddrOK(a) || netguard.FakeIP(a):
			out = append(out, a)
		case netguard.LoonPaired(a.Unmap(), answers) || netguard.FakePaired(a, answers):
		default:
			return nil, fmt.Errorf("%s is not on the public internet: an endpoint can't reach this computer or its network", host)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no IP addresses resolved for %s", host)
	}
	return out, nil
}

func normalizeOriginURL(u *url.URL) string {
	if u == nil {
		return ""
	}
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		port = ""
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if port != "" {
		return scheme + "://" + host + ":" + port
	}
	return scheme + "://" + host
}

func endpointAllowedOrigins(caps Capabilities) []string {
	raw, ok := caps["network"]
	if !ok {
		return nil
	}
	cfg, err := ParseNetworkConfig(raw)
	if err != nil || len(cfg.Origins) == 0 {
		return nil
	}
	out := make([]string, 0, len(cfg.Origins))
	for _, o := range cfg.Origins {
		if u, uerr := url.Parse(o); uerr == nil {
			if norm := normalizeOriginURL(u); norm != "" {
				out = append(out, norm)
			}
		}
	}
	return out
}

// newEndpointFetchClient builds an SSRF-hardened http.Client and webapi Allow
// hook restricted to allowedOrigins. When allowedOrigins is empty it returns
// (nil, nil), which leaves fetch with zero network access in moejs/webapi.
func newEndpointFetchClient(allowedOrigins []string) (*http.Client, func(*http.Request) error) {
	if len(allowedOrigins) == 0 {
		return nil, nil
	}
	allowed := make(map[string]bool, len(allowedOrigins))
	for _, o := range allowedOrigins {
		if u, err := url.Parse(o); err == nil {
			if norm := normalizeOriginURL(u); norm != "" {
				allowed[norm] = true
			}
		}
	}
	if len(allowed) == 0 {
		return nil, nil
	}

	var calls atomic.Int32
	allowFn := func(req *http.Request) error {
		if req == nil || req.URL == nil {
			return errors.New("missing request URL")
		}
		if calls.Add(1) > maxEndpointFetches {
			return fmt.Errorf("fetch limit exceeded (at most %d requests per invocation)", maxEndpointFetches)
		}
		scheme := strings.ToLower(req.URL.Scheme)
		if scheme != "http" && scheme != "https" {
			return fmt.Errorf("scheme %q is not allowed", req.URL.Scheme)
		}
		if req.URL.User != nil {
			return errors.New("credentials in URL are not allowed")
		}
		if req.Host != "" && !strings.EqualFold(req.Host, req.URL.Host) {
			return errors.New("Host header does not match request URL")
		}
		orig := normalizeOriginURL(req.URL)
		if !allowed[orig] {
			return fmt.Errorf("origin %s is not declared in capabilities.network.origins", orig)
		}
		if a, err := netip.ParseAddr(req.URL.Hostname()); err == nil && !endpointAddrOK(a) {
			return fmt.Errorf("%s is not on the public internet: an endpoint can't reach this computer or its network", a)
		}
		return nil
	}

	dial := netguard.Dial((&net.Dialer{Timeout: 8 * time.Second}).DialContext)
	safeDial := func(dctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		if err := netguard.Held(addr); err != nil {
			return nil, err
		}
		// each answer is dialled by address, so nothing resolves twice
		answers, err := net.DefaultResolver.LookupNetIP(dctx, "ip", host)
		if err != nil {
			return nil, err
		}
		addrs, err := endpointAddrs(host, answers)
		if err != nil {
			return nil, err
		}
		var lastErr error
		for _, a := range addrs {
			c, derr := dial(dctx, network, net.JoinHostPort(a.Unmap().String(), port))
			if derr == nil {
				return c, nil
			}
			lastErr = derr
		}
		return nil, lastErr
	}

	client := &http.Client{
		Transport: &http.Transport{
			DialContext:           safeDial,
			DisableKeepAlives:     true,
			MaxIdleConns:          0,
			ResponseHeaderTimeout: 10 * time.Second,
		},
		CheckRedirect: func(_ *http.Request, via []*http.Request) error {
			if len(via) >= maxEndpointRedirects {
				return fmt.Errorf("too many redirects (max %d)", maxEndpointRedirects)
			}
			return nil
		},
	}
	return client, allowFn
}

func hashCtorForAlg(name string) (func() hash.Hash, error) {
	switch strings.ToUpper(strings.TrimSpace(name)) {
	case "SHA-1", "SHA1":
		return sha1.New, nil
	case "SHA-256", "SHA256":
		return sha256.New, nil
	case "SHA-384", "SHA384":
		return sha512.New384, nil
	case "SHA-512", "SHA512":
		return sha512.New, nil
	default:
		return nil, fmt.Errorf("unsupported digest algorithm %q", name)
	}
}

func decodeB64Limited(s string, maxBytes int) ([]byte, error) {
	if base64.StdEncoding.DecodedLen(len(s)) > maxBytes+4 {
		return nil, errors.New("input exceeds maximum size")
	}
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil, err
	}
	if len(b) > maxBytes {
		return nil, errors.New("input exceeds maximum size")
	}
	return b, nil
}

// bindWebCryptoAndEncoding exposes pure-Go cryptographic primitives (CSPRNG,
// UUIDv4, SHA-* digest, HMAC sign/verify) plus base64/UTF-8 helpers to moejs
// without touching the OS, filesystem, environment, or network.
func bindWebCryptoAndEncoding(vm *moejs.Runtime) error {
	helpers := map[string]any{
		"randomUUID": moejs.NativeFunc(func(_ *moejs.Realm, _ moejs.Value, _ []moejs.Value) (moejs.Value, error) {
			var b [16]byte
			if _, err := rand.Read(b[:]); err != nil {
				return moejs.Undefined(), err
			}
			b[6] = (b[6] & 0x0f) | 0x40
			b[8] = (b[8] & 0x3f) | 0x80
			u := fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
			return moejs.String(u), nil
		}),
		"randomBytes": moejs.NativeFunc(func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			if len(args) < 1 || !args[0].IsNumber() {
				return moejs.Undefined(), errors.New("randomBytes requires a numeric byte length")
			}
			n := int(args[0].AsNumber())
			if n < 0 || n > maxCryptoRandomBytes {
				return moejs.Undefined(), fmt.Errorf("getRandomValues byteLength must be 0..%d", maxCryptoRandomBytes)
			}
			buf := make([]byte, n)
			if n > 0 {
				if _, err := rand.Read(buf); err != nil {
					return moejs.Undefined(), err
				}
			}
			return moejs.String(base64.StdEncoding.EncodeToString(buf)), nil
		}),
		"digest": moejs.NativeFunc(func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			if len(args) < 2 {
				return moejs.Undefined(), errors.New("digest requires (algorithm, base64Data)")
			}
			ctor, err := hashCtorForAlg(args[0].String())
			if err != nil {
				return moejs.Undefined(), err
			}
			data, err := decodeB64Limited(args[1].String(), maxCryptoInputBytes)
			if err != nil {
				return moejs.Undefined(), err
			}
			h := ctor()
			_, _ = h.Write(data)
			return moejs.String(base64.StdEncoding.EncodeToString(h.Sum(nil))), nil
		}),
		"hmacSign": moejs.NativeFunc(func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			if len(args) < 3 {
				return moejs.Undefined(), errors.New("hmacSign requires (hash, keyB64, dataB64)")
			}
			ctor, err := hashCtorForAlg(args[0].String())
			if err != nil {
				return moejs.Undefined(), err
			}
			key, err := decodeB64Limited(args[1].String(), maxCryptoInputBytes)
			if err != nil {
				return moejs.Undefined(), err
			}
			data, err := decodeB64Limited(args[2].String(), maxCryptoInputBytes)
			if err != nil {
				return moejs.Undefined(), err
			}
			mac := hmac.New(ctor, key)
			_, _ = mac.Write(data)
			return moejs.String(base64.StdEncoding.EncodeToString(mac.Sum(nil))), nil
		}),
		"hmacVerify": moejs.NativeFunc(func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			if len(args) < 4 {
				return moejs.Undefined(), errors.New("hmacVerify requires (hash, keyB64, sigB64, dataB64)")
			}
			ctor, err := hashCtorForAlg(args[0].String())
			if err != nil {
				return moejs.Undefined(), err
			}
			key, err := decodeB64Limited(args[1].String(), maxCryptoInputBytes)
			if err != nil {
				return moejs.Undefined(), err
			}
			sig, err := decodeB64Limited(args[2].String(), maxCryptoInputBytes)
			if err != nil {
				return moejs.Undefined(), err
			}
			data, err := decodeB64Limited(args[3].String(), maxCryptoInputBytes)
			if err != nil {
				return moejs.Undefined(), err
			}
			mac := hmac.New(ctor, key)
			_, _ = mac.Write(data)
			expected := mac.Sum(nil)
			return moejs.Bool(subtle.ConstantTimeCompare(expected, sig) == 1), nil
		}),
	}
	return vm.SetGlobal("__magpieCrypto", helpers)
}

// endpointWebPrelude wires standard Web Crypto, TextEncoder/TextDecoder, and
// atob/btoa globals on top of Go's __magpieCrypto host helpers inside moejs.
const endpointWebPrelude = `
(() => {
  const B64 = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";
  const b64EncodeBytes = (u8) => {
    let out = "";
    for (let i = 0; i < u8.length; i += 3) {
      const a = u8[i], b = i + 1 < u8.length ? u8[i + 1] : 0, c = i + 2 < u8.length ? u8[i + 2] : 0;
      const n = (a << 16) | (b << 8) | c;
      out += B64[(n >> 18) & 63] + B64[(n >> 12) & 63] + (i + 1 < u8.length ? B64[(n >> 6) & 63] : "=") + (i + 2 < u8.length ? B64[n & 63] : "=");
    }
    return out;
  };
  const b64DecodeBytes = (str) => {
    const clean = String(str).replace(/[\t\n\f\r ]+/g, "");
    if (clean.length % 4 === 1) throw new DOMException("Invalid base64 string", "InvalidCharacterError");
    const pad = clean.endsWith("==") ? 2 : clean.endsWith("=") ? 1 : 0;
    const len = ((clean.length * 3) >> 2) - pad;
    const out = new Uint8Array(Math.max(0, len));
    let o = 0;
    for (let i = 0; i < clean.length; i += 4) {
      const v0 = B64.indexOf(clean[i]);
      const v1 = B64.indexOf(clean[i + 1]);
      const v2 = clean[i + 2] === "=" ? 0 : B64.indexOf(clean[i + 2]);
      const v3 = clean[i + 3] === "=" ? 0 : B64.indexOf(clean[i + 3]);
      if (v0 < 0 || v1 < 0 || v2 < 0 || v3 < 0) throw new DOMException("Invalid base64 character", "InvalidCharacterError");
      const n = (v0 << 18) | (v1 << 12) | (v2 << 6) | v3;
      if (o < out.length) out[o++] = (n >> 16) & 255;
      if (o < out.length) out[o++] = (n >> 8) & 255;
      if (o < out.length) out[o++] = n & 255;
    }
    return out;
  };
  if (typeof globalThis.btoa !== "function") {
    globalThis.btoa = (s) => {
      const str = String(s);
      const u8 = new Uint8Array(str.length);
      for (let i = 0; i < str.length; i++) {
        const code = str.charCodeAt(i);
        if (code > 255) throw new DOMException("Character out of Latin-1 range", "InvalidCharacterError");
        u8[i] = code;
      }
      return b64EncodeBytes(u8);
    };
  }
  if (typeof globalThis.atob !== "function") {
    globalThis.atob = (s) => {
      const u8 = b64DecodeBytes(s);
      let out = "";
      for (let i = 0; i < u8.length; i++) out += String.fromCharCode(u8[i]);
      return out;
    };
  }
  const utf8Encode = (s) => {
    const str = String(s);
    const bytes = [];
    for (let i = 0; i < str.length; i++) {
      let cp = str.charCodeAt(i);
      if (cp >= 0xd800 && cp <= 0xdbff && i + 1 < str.length) {
        const lo = str.charCodeAt(i + 1);
        if (lo >= 0xdc00 && lo <= 0xdfff) {
          cp = 0x10000 + ((cp - 0xd800) << 10) + (lo - 0xdc00);
          i++;
        }
      }
      if (cp < 0x80) bytes.push(cp);
      else if (cp < 0x800) bytes.push(0xc0 | (cp >> 6), 0x80 | (cp & 0x3f));
      else if (cp < 0x10000) bytes.push(0xe0 | (cp >> 12), 0x80 | ((cp >> 6) & 0x3f), 0x80 | (cp & 0x3f));
      else bytes.push(0xf0 | (cp >> 18), 0x80 | ((cp >> 12) & 0x3f), 0x80 | ((cp >> 6) & 0x3f), 0x80 | (cp & 0x3f));
    }
    return new Uint8Array(bytes);
  };
  const utf8Decode = (input) => {
    if (!input) return "";
    const u8 = input instanceof Uint8Array ? input : ArrayBuffer.isView(input) ? new Uint8Array(input.buffer, input.byteOffset, input.byteLength) : input instanceof ArrayBuffer ? new Uint8Array(input) : new Uint8Array(0);
    let out = "";
    for (let i = 0; i < u8.length; ) {
      const b0 = u8[i++];
      if (b0 < 0x80) { out += String.fromCharCode(b0); continue; }
      if ((b0 & 0xe0) === 0xc0 && i < u8.length) {
        out += String.fromCharCode(((b0 & 0x1f) << 6) | (u8[i++] & 0x3f));
        continue;
      }
      if ((b0 & 0xf0) === 0xe0 && i + 1 < u8.length) {
        out += String.fromCharCode(((b0 & 0x0f) << 12) | ((u8[i++] & 0x3f) << 6) | (u8[i++] & 0x3f));
        continue;
      }
      if ((b0 & 0xf8) === 0xf0 && i + 2 < u8.length) {
        let cp = ((b0 & 0x07) << 18) | ((u8[i++] & 0x3f) << 12) | ((u8[i++] & 0x3f) << 6) | (u8[i++] & 0x3f);
        cp -= 0x10000;
        out += String.fromCharCode(0xd800 + (cp >> 10), 0xdc00 + (cp & 0x3ff));
        continue;
      }
      out += "\ufffd";
    }
    return out;
  };
  if (typeof globalThis.TextEncoder !== "function") {
    globalThis.TextEncoder = class TextEncoder {
      constructor() { this.encoding = "utf-8"; }
      encode(s = "") { return utf8Encode(s); }
    };
  }
  if (typeof globalThis.TextDecoder !== "function") {
    globalThis.TextDecoder = class TextDecoder {
      constructor(label = "utf-8") { this.encoding = String(label || "utf-8").toLowerCase(); }
      decode(buf) { return utf8Decode(buf); }
    };
  }
  const toBytes = (data) => {
    if (typeof data === "string") return utf8Encode(data);
    if (data instanceof Uint8Array) return data;
    if (ArrayBuffer.isView(data)) return new Uint8Array(data.buffer, data.byteOffset, data.byteLength);
    if (data instanceof ArrayBuffer) return new Uint8Array(data);
    throw new TypeError("expected BufferSource");
  };
  const algName = (a) => typeof a === "string" ? a : (a && a.name ? String(a.name) : "");
  const hashName = (a) => {
    const h = a && a.hash;
    return typeof h === "string" ? h : (h && h.name ? String(h.name) : "SHA-256");
  };
  if (typeof globalThis.crypto !== "object" || !globalThis.crypto) {
    const subtle = {
      async digest(algorithm, data) {
        const b64 = __magpieCrypto.digest(algName(algorithm), b64EncodeBytes(toBytes(data)));
        return b64DecodeBytes(b64).buffer;
      },
      async importKey(format, keyData, algorithm, extractable, usages) {
        if (format !== "raw") throw new Error("only raw HMAC keys are supported");
        const name = algName(algorithm).toUpperCase();
        if (name !== "HMAC") throw new Error("unsupported algorithm " + name);
        const h = hashName(algorithm);
        return Object.freeze({
          type: "secret",
          extractable: !!extractable,
          algorithm: Object.freeze({ name: "HMAC", hash: Object.freeze({ name: h }) }),
          usages: Object.freeze(Array.isArray(usages) ? usages.slice() : []),
          __rawB64: b64EncodeBytes(toBytes(keyData)),
        });
      },
      async sign(algorithm, key, data) {
        if (algName(algorithm).toUpperCase() !== "HMAC" || !key || !key.__rawB64) throw new Error("unsupported HMAC key");
        const b64 = __magpieCrypto.hmacSign(hashName(key.algorithm), key.__rawB64, b64EncodeBytes(toBytes(data)));
        return b64DecodeBytes(b64).buffer;
      },
      async verify(algorithm, key, signature, data) {
        if (algName(algorithm).toUpperCase() !== "HMAC" || !key || !key.__rawB64) throw new Error("unsupported HMAC key");
        return !!__magpieCrypto.hmacVerify(hashName(key.algorithm), key.__rawB64, b64EncodeBytes(toBytes(signature)), b64EncodeBytes(toBytes(data)));
      },
    };
    globalThis.crypto = {
      randomUUID: () => __magpieCrypto.randomUUID(),
      getRandomValues: (arr) => {
        if (!ArrayBuffer.isView(arr) || arr instanceof DataView) throw new TypeError("expected integer TypedArray");
        const raw = b64DecodeBytes(__magpieCrypto.randomBytes(arr.byteLength));
        new Uint8Array(arr.buffer, arr.byteOffset, arr.byteLength).set(raw);
        return arr;
      },
      subtle,
    };
  }
})();
`
