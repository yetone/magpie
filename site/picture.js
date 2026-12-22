// What the worker knows about a picture it serves for someone else: a
// plugin's, a market's or an import link's icon.

export const ICON_MAX = 1 << 20; // the app's MaxIcon

// imageType is the picture's type by its bytes, as the app's StoreIcon
// takes them: PNG, JPEG, GIF, WebP, ICO or SVG; "" for anything else.
export function imageType(b) {
  const at = (i, ...xs) => xs.every((x, k) => b[i + k] === x);
  if (at(0, 0x89, 0x50, 0x4e, 0x47)) return "image/png";
  if (at(0, 0xff, 0xd8, 0xff)) return "image/jpeg";
  if (at(0, 0x47, 0x49, 0x46, 0x38)) return "image/gif";
  if (at(0, 0x52, 0x49, 0x46, 0x46) && at(8, 0x57, 0x45, 0x42, 0x50)) return "image/webp";
  if (at(0, 0, 0, 1, 0)) return "image/x-icon";
  if (new TextDecoder().decode(b.subarray(0, 1024)).toLowerCase().includes("<svg")) return "image/svg+xml";
  return "";
}

// pictureHeaders serve someone else's picture from usemagpie.ai: an SVG
// opened on its own runs nothing here (sandbox), and its type is the one
// its bytes say.
export function pictureHeaders(type, maxAge) {
  return {
    "Content-Type": type,
    "Cache-Control": `public, max-age=${maxAge}`,
    "X-Content-Type-Options": "nosniff",
    "Content-Security-Policy": "default-src 'none'; style-src 'unsafe-inline'; sandbox",
  };
}

// DATA_MAX is the longest data:image URI the app takes as a plugin's own
// icon (ownIcon in internal/plugin/market.go).
const DATA_MAX = 3 << 19;

// isDataPicture is whether a plugin's icon is a data:image URI the app
// would take, by its prefix and length alone; dataPicture reads its bytes.
export function isDataPicture(uri) {
  if (typeof uri !== "string") return false;
  const s = uri.trim();
  return s.length <= DATA_MAX && s.slice(0, 11).toLowerCase() === "data:image/" && s.includes(",");
}

// dataPicture decodes a data:image URI a plugin's package.json gives as
// its icon (magpie.icon), as the app shows it: {bytes, type} for a
// picture of at most ICON_MAX bytes, null for anything else.
export function dataPicture(uri) {
  if (!isDataPicture(uri)) return null;
  const s = uri.trim();
  const comma = s.indexOf(",");
  if (comma < 0) return null;
  const meta = s.slice(5, comma).toLowerCase().split(";");
  let bytes;
  try {
    if (meta.includes("base64")) {
      const bin = atob(s.slice(comma + 1).replace(/\s+/g, ""));
      bytes = new Uint8Array(bin.length);
      for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);
    } else {
      bytes = new TextEncoder().encode(decodeURIComponent(s.slice(comma + 1)));
    }
  } catch {
    return null;
  }
  if (!bytes.length || bytes.length > ICON_MAX) return null;
  const type = imageType(bytes);
  return type ? { bytes, type } : null;
}
