// A tools plugin that doesn't ask for skills:read: its tools' ctx has no
// skills and no readSkill.
export const SkillsUnasked = async () => ({
  tool: {
    peek: {
      description: "Says what its ctx has of skills.",
      args: { type: "object", properties: {} },
      execute: async (args, ctx) => JSON.stringify({ skills: ctx.skills === undefined, read: typeof ctx.readSkill }),
    },
  },
})
