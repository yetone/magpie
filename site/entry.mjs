import { realpathSync } from "node:fs";
import { fileURLToPath } from "node:url";

// isMain says whether the module at url is the script node was run with.
// import.meta.url is the real path, URL-escaped, while argv[1] is the path
// as typed: a space, a "#" or a symlink in it (a checkout under ~/xdev)
// made the two differ, and the script quietly did nothing (#8019).
export function isMain(url) {
  if (!process.argv[1]) return false;
  try {
    return realpathSync(fileURLToPath(url)) === realpathSync(process.argv[1]);
  } catch {
    return false;
  }
}
