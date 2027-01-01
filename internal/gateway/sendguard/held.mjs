// What an agent sent a page's comment may do, where the agent can't be told
// with options of its own (artifacts_send_guard.go). magpie writes HELD, a
// JSON object, above this text and the agent's own part below it:
//   root   the folder the comment's agent runs in
//   files  whether it may use files there at all (not in the user's home)
//   tools  magpie's artifact tools, by their own names
//   ask    what a refusal tells the agent to do instead
// Nothing passes that isn't named here: a tool magpie doesn't know, an
// argument it doesn't know and a path it can't follow are all refused.
import fs from "node:fs";
import path from "node:path";

const ROOT = fs.realpathSync.native(HELD.root);
const WIN = process.platform === "win32";

class Refused extends Error {}

const refuse = (why) => {
  throw new Refused(why + " " + HELD.ask);
};

// below is p's way down from the folder, "" for the folder itself, and
// undefined when p isn't in it.
const below = (p) => {
  const rel = path.relative(ROOT, p);
  if (rel === ".." || rel.startsWith(".." + path.sep) || path.isAbsolute(rel)) return undefined;
  return rel;
};

// real is p with every link on the way followed. Of a path that isn't there
// yet it is the nearest folder that is, and the rest as written; a link to
// nowhere is there, and is refused.
const real = (p) => {
  const rest = [];
  for (let at = p; ; ) {
    let there = true;
    try {
      fs.lstatSync(at);
    } catch (e) {
      if (e?.code !== "ENOENT") refuse("That path can't be read.");
      there = false;
    }
    if (there) {
      try {
        return path.join(fs.realpathSync.native(at), ...rest);
      } catch {
        refuse("That path can't be read.");
      }
    }
    const up = path.dirname(at);
    if (up === at) refuse("That path can't be read.");
    rest.unshift(path.basename(at));
    at = up;
  }
};

// place is the real path a file tool was given as said, seen from cwd. It is
// refused unless it is in the folder, and a write also in what starts with a
// dot there and OpenCode's settings: git, editors and agents run or obey
// those files.
const place = (said, cwd, write) => {
  if (!HELD.files) refuse("A comment's agent uses no files in the user's home folder.");
  if (typeof said !== "string" || said === "") refuse("The path has to be text.");
  if (/[\p{Cc}\p{Cf}\p{Zl}\p{Zp}]/u.test(said) || /^[~@]|^file:/i.test(said)) refuse("Write the path out in full.");
  if (WIN && (/^[\\/]{2}/.test(said) || said.replace(/^[a-z]:(?=[\\/])/i, "").includes(":"))) refuse("Write the path out in full.");
  if (typeof cwd !== "string" || !path.isAbsolute(cwd)) refuse("Write the path out in full.");
  const at = real(path.resolve(cwd, said));
  const rel = below(at);
  if (rel === undefined) refuse("A comment's agent uses only the files in its own folder.");
  if (write) {
    const parts = rel.split(/[\\/]/);
    if (rel === "" || parts.some((s) => /^\.|^opencode\.jsonc?$/i.test(s) || (WIN && /[. ]$|~\d/.test(s)))) {
      refuse("A comment's agent doesn't write that file.");
    }
  }
  return at;
};

// only refuses an argument that isn't one of names.
const only = (input, names) => {
  if (input === null || typeof input !== "object" || Array.isArray(input)) refuse("The arguments have to be an object.");
  for (const k of Object.keys(input)) {
    if (!names.includes(k)) refuse(`A comment's agent can't use "${k.slice(0, 40)}" here.`);
  }
};

const notHere = (name) => refuse(`A comment's agent can't use ${String(name).slice(0, 80)}.`);

// answer is why a call is refused, or undefined when it may go on. What the
// check itself trips over is a refusal too.
const answer = (check) => {
  try {
    check();
    return undefined;
  } catch (e) {
    return e instanceof Refused ? e.message : "This call couldn't be checked. " + HELD.ask;
  }
};
