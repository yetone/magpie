// A tools plugin that asks for skills:read in its package.json: its tools'
// ctx has skills (the Library skills the calling agent is given) and
// readSkill(name), a listed skill's SKILL.md.
const any = { type: "object", properties: { name: { type: "string" } } }

export const SkillsReader = async () => ({
  tool: {
    list: {
      description: "Lists the caller's skills.",
      args: any,
      execute: async (args, ctx) => JSON.stringify({ agent: ctx.agent, skills: ctx.skills, error: ctx.skillsError }),
    },
    read: {
      description: "Reads one skill.",
      args: any,
      execute: async (args, ctx) => ctx.readSkill(args.name),
    },
  },
})
