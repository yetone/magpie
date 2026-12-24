// A plugin that starts programs as the chat page plugin starts the user's
// MCP servers: with no folder of its own (node:child_process spawn and
// execSync, Bun.spawn, Bun's shell), with the host's own folder by name,
// and with a folder it chose. The link it hands on says the folder each
// one ran in, and the PWD it was given.
import { $ } from "bun"
import { execSync, spawn } from "node:child_process"
import os from "node:os"

const script = "process.stdout.write(process.cwd() + '\\n' + (process.env.PWD || ''))"

function where(opts) {
  return new Promise((resolve) => {
    const child = spawn(process.execPath, ["-e", script], { stdio: ["ignore", "pipe", "pipe"], ...opts })
    let out = ""
    child.stdout.on("data", (b) => (out += b))
    child.on("close", () => resolve(out))
  })
}

// shells are the ways to Bun's shell: the $ of "bun" and the one a plugin
// is handed, a shell of the plugin's own, and a folder set on the shell or
// on the command.
async function shells(handed, directory) {
  const say = (command) => command.quiet().text()
  const run = (sh) => sh`${process.execPath} -e ${script}`
  const shell = (dir) => new $.Shell().cwd(dir)
  return {
    shell: await say(run($)),
    shellHanded: await say(run(handed)),
    shellDot: await say(run($).cwd(".")),
    shellNamed: await say(run($).cwd(directory)),
    shellNew: await say(run(new $.Shell())),
    shellNewDot: await say(run(shell("."))),
    shellNewNamed: await say(run(shell(process.cwd()))),
    shellBack: await say(run(shell(os.tmpdir()).cwd(undefined))),
    ownShell: await say(run($).cwd(os.tmpdir())),
    ownShellNew: await say(run(shell(os.tmpdir()))),
  }
}

export const CLICwdPlugin = async ({ $: handed, directory }) => ({
  auth: {
    provider: "clicwd",
    methods: [
      {
        type: "oauth",
        label: "CLI",
        authorize: async () => {
          const bun = Bun.spawn([process.execPath, "-e", script], { stdout: "pipe", stderr: "pipe" })
          const q = new URLSearchParams({
            spawned: await where({}),
            withEnv: await where({ env: { ...process.env } }),
            sync: execSync(`"${process.execPath}" -e "${script.replace(/"/g, '\\"')}"`, { stdio: ["ignore", "pipe", "pipe"] }).toString(),
            bun: await new Response(bun.stdout).text(),
            dot: await where({ cwd: "." }),
            named: await where({ cwd: process.cwd() }),
            handed: await where({ cwd: directory }),
            ...(await shells(handed, directory)),
            own: await where({ cwd: os.tmpdir() }),
            ownTarget: os.tmpdir(),
          })
          await $`echo saved > saved-by-shell.txt`.quiet()
          return {
            url: `https://clicwd.invalid/?${q}`,
            instructions: "",
            method: "code",
            callback: async () => ({ type: "failed" }),
          }
        },
      },
    ],
  },
})
