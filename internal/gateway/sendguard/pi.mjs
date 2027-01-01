
// Pi asks tool_call before each tool, one a codemode script calls too. Its
// own tools are changed to the real path: it tries other spellings of a
// name that isn't there.
const PI_FILES = {
  read: { keys: ["path", "offset", "limit"] },
  write: { keys: ["path", "content"], write: true },
  edit: { keys: ["path", "edits", "oldText", "newText"], write: true },
  grep: { keys: ["path", "pattern", "glob", "ignoreCase", "literal", "context", "limit"], search: true },
  find: { keys: ["path", "pattern", "limit"], search: true },
  ls: { keys: ["path", "limit"], search: true },
};

// viaAdapter is a call of pi-mcp-adapter's one tool for every server: a look
// at what there is, or one of magpie's own.
const viaAdapter = (input) => {
  only(input, ["tool", "args", "server", "search", "describe", "regex", "includeSchemas"]);
  if (input.tool === undefined) return;
  const ours = input.server === "magpie" || input.server === "magpie-artifacts";
  if (typeof input.tool !== "string") notHere("that tool");
  if (input.server !== undefined && !ours) notHere(input.tool);
  if (!/^magpie[_-]/.test(input.tool) && !(ours && HELD.tools.includes(input.tool))) notHere(input.tool);
};

export default function (pi) {
  pi.on("tool_call", (event, ctx) => {
    const { toolName: name, input } = event;
    const reason = answer(() => {
      if (name === "codemode" || name === "tool_search") return;
      if (/^mcp__magpie(_artifacts)?__/.test(name) || /^magpie_/.test(name)) return;
      if (name === "mcp") return viaAdapter(input);
      const tool = Object.hasOwn(PI_FILES, name) ? PI_FILES[name] : undefined;
      if (!tool) notHere(name);
      only(input, tool.keys);
      const said = tool.search && (input.path === undefined || input.path === "") ? "." : input.path;
      const at = place(said, ctx.cwd, tool.write);
      if (name !== "write" && !fs.existsSync(at)) refuse("There is no such file.");
      input.path = at;
    });
    return reason === undefined ? undefined : { block: true, reason };
  });
}
