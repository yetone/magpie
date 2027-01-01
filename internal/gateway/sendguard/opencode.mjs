// OpenCode 1 reads server(), OpenCode 2 setup(). Its rules in the
// configuration magpie starts it with (artifacts_send_guard.go) go by a path
// as written and don't know whose MCP server a tool is, so each call is
// looked at here too.
//
// OpenCode goes on without a plugin it can't load, so that configuration
// denies the build agent everything, and only what is here puts the real
// rules in its place: config() in 1; in 2, which reads its configuration
// after setup(), the prompt's hook, which runs before the agent is looked up.
const OC_FILES = {
  read: { keys: ["offset", "limit"] },
  write: { keys: ["content"], write: true },
  edit: { keys: ["oldString", "newString", "replaceAll"], write: true },
  glob: { keys: ["pattern", "hidden", "limit"], search: true },
  grep: { keys: ["pattern", "include", "literal", "caseSensitive", "limit"], search: true },
};

// OC_DENIED are what OpenCode is told outright to leave alone, so the agent
// isn't offered them either: commands, other folders, agents of its own
// (their calls are theirs) and the web.
const OC_DENIED = ["bash", "shell", "external_directory", "task", "subagent", "webfetch", "websearch"];

// checkOpenCode refuses a call, or has its path be the real one.
const checkOpenCode = (name, input, cwd) => {
  const reason = answer(() => {
    if (["skill", "todowrite", "question", "execute", "invalid"].includes(name)) return;
    if (/^magpie(-artifacts)?[._]/.test(name)) return;
    const tool = Object.hasOwn(OC_FILES, name) ? OC_FILES[name] : undefined;
    if (!tool) notHere(name);
    const key = input && Object.hasOwn(input, "filePath") ? "filePath" : "path";
    only(input, [key, ...tool.keys]);
    if (tool.search && /^[\\/~]|^[a-z]:|(^|[\\/{,])\.\.([\\/},]|$)/i.test(`${input.pattern ?? ""}`) && name === "glob") {
      refuse("Search from a folder in your own.");
    }
    const said = tool.search && (input[key] === undefined || input[key] === "") ? "." : input[key];
    input[key] = place(said, cwd, tool.write);
  });
  if (reason !== undefined) throw new Error(reason);
};

const held = {
  id: "magpie-held",
  async server({ directory }) {
    return {
      async config(cfg) {
        const rules = cfg.agent.build.permission;
        delete rules["**"];
        for (const action of OC_DENIED) {
          delete rules[action + "*"];
          rules[action + "*"] = "deny";
        }
      },
      async "tool.execute.before"(input, output) {
        checkOpenCode(input.tool, output.args, directory);
      },
    };
  },
  async setup(ctx) {
    await ctx.tool.hook("execute.before", (event) => checkOpenCode(event.tool, event.input, ROOT));
    let asked;
    await ctx.session.hook("prompt", () => (asked ??= ctx.agent.transform((agents) => agents.update("build", (agent) => {
      const at = agent.permissions.findLastIndex((r) => r.action === "*" && r.resource === "*" && r.effect === "deny");
      if (at >= 0) agent.permissions.splice(at, 1);
      for (const action of OC_DENIED) agent.permissions.push({ action, resource: "*", effect: "deny" });
    }))));
  },
};
