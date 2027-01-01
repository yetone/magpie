
// DeepSeek Harness asks a guard last, after every other rule, and nothing
// turns a guard's no back. magpie's patch makes the runner need the service
// this gives, so nothing is run where this isn't.
const DSH_FILES = {
  read: { key: "file_path", keys: ["file_path", "offset", "limit"] },
  read_image: { key: "file_path", keys: ["file_path"] },
  write: { key: "file_path", keys: ["file_path", "content"], write: true },
  edit: { key: "file_path", keys: ["file_path", "old_string", "new_string", "replace_all"], write: true },
  glob: { key: "path", keys: ["pattern", "path"], search: true },
  grep: { key: "path", keys: ["pattern", "path", "include"], search: true },
};

export const name = "magpie-held";
export const inject = ["tools", "workingDirectory"];

export function apply(ctx) {
  ctx.tools.guard((exec) =>
    answer(() => {
      if (/^mcp__magpie(-artifacts)?__/.test(exec.name)) return;
      const tool = Object.hasOwn(DSH_FILES, exec.name) ? DSH_FILES[exec.name] : undefined;
      if (!tool || exec.host !== undefined) notHere(exec.name);
      const input = exec.arguments;
      only(input, tool.keys);
      if (exec.name === "glob" && (/^[\\/]|^[a-z]:/i.test(String(input.pattern)) || /(^|[\\/])\.\.([\\/]|$)/.test(String(input.pattern)))) {
        refuse("Search from a folder in your own.");
      }
      const cwd = ctx.workingDirectory.get(exec.agent.session);
      place(tool.search && input[tool.key] === undefined ? "." : input[tool.key], cwd, tool.write);
    }),
  );
  ctx.provide("magpieHeld", true);
}
