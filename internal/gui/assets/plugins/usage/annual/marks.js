import { soon } from "./common.js";

// Use the monochrome outlines from the same, bundled marks the window
// shows. Never fetch an icon URL from an account or a session.
const glyph = (d, box = [0, 0, 24, 24]) => ({ d, box, path: new Path2D(d) });
function asset(name) {
  if (!name) return "";
  const n = name.toLowerCase();
  if (n === "claude code") return "claudecode-color";
  if (n.startsWith("claude")) return "claude-color";
  if (n.startsWith("antigravity")) return "antigravity-color";
  if (/^(gpt|openai|codex|chatgpt|o[134])/.test(n)) return "openai";
  if (n.startsWith("anthropic")) return "anthropic";
  if (n.startsWith("gemini")) return "gemini-color";
  if (n.startsWith("deepseek")) return "deepseek-color";
  if (n === "opencode") return "opencode";
  return "";
}
export async function marks(raw, signal) {
  const shapes = {
    time: glyph(
      "M12 1.4a10.6 10.6 0 1 1 0 21.2A10.6 10.6 0 1 1 12 1.4ZM12 3.3a8.7 8.7 0 1 0 0 17.4A8.7 8.7 0 1 0 12 3.3ZM11.05 6.15h1.9v5.38l3.71 2.29-.98 1.63-4.63-2.87Z"
    ),
    model: glyph("M12 1 22 6.5v11L12 23 2 17.5v-11zM4.8 7 12 11l7.2-4L12 3zM4 8.8v7.6l7 3.8v-7.5zm9 4v7.5l7-3.8V8.8z"),
    provider: glyph("M2 4h20v7H2zm2 2v3h16V6zm1 1h2v1H5zM2 13h20v7H2zm2 2v3h16v-3zm1 1h2v1H5z"),
    agent: glyph(
      "M11 1h2v4h6a2 2 0 0 1 2 2v4h2v5h-2v3a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-3H1v-5h2V7a2 2 0 0 1 2-2h6zM5 7v12h14V7zM8 10h2v4H8zm6 0h2v4h-2z"
    ),
  };
  const drawn = Promise.all(
    ["agent", "model", "provider"].map(async (key) => {
      const id = asset(raw[key + "s"].favorite?.name);
      if (!id) return;
      try {
        const res = await fetch(new URL("../../../icons/" + id + ".svg", import.meta.url), { signal });
        if (!res.ok) return;
        const svg = new DOMParser().parseFromString(await res.text(), "image/svg+xml").documentElement;
        const d = svg.querySelector("path")?.getAttribute("d");
        const box = svg.getAttribute("viewBox")?.split(/\s+/).map(Number);
        if (d && box?.length === 4 && box[2] > 0 && box[3] > 0) shapes[key] = glyph(d, box);
      } catch {} // Leave the category glyph when a mark isn't available.
    })
  );
  await soon(drawn);
  return shapes;
}
