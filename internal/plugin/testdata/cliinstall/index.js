// A plugin that runs its vendor's CLI and installs it itself (magpie's
// auth.cli): the "CLI" is a file in HOME. HOME/cli-mode says how the
// install goes: "fail" throws, "hang" waits until magpie gives it up
// (and writes HOME/cli-aborted then), "slow" says it is half downloaded
// and waits for HOME/cli-go, anything else installs it.
import { existsSync, readFileSync, writeFileSync } from "node:fs"
import { homedir } from "node:os"
import { join } from "node:path"

const home = () => process.env.HOME || process.env.USERPROFILE || homedir()
const bin = () => join(home(), "fake-cli")
const mode = () => { try { return readFileSync(join(home(), "cli-mode"), "utf8").trim() } catch { return "" } }

export const CLIInstallPlugin = async () => ({
  auth: {
    provider: "cliinstall",
    cli: {
      name: "Fake CLI",
      manual: "curl -fsSL https://fake.invalid/install.sh | bash",
      installed: async () => existsSync(bin()),
      install: async ({ signal, progress } = {}) => {
        const m = mode()
        if (m === "fail") throw new Error("the download was refused")
        if (m === "slow") {
          // half "downloaded", then waits for HOME/cli-go
          progress?.(0, 300)
          progress?.(150, 300)
          while (!existsSync(join(home(), "cli-go"))) {
            if (signal?.aborted) throw new Error("aborted")
            await new Promise((r) => setTimeout(r, 20))
          }
        }
        if (m === "hang") {
          await new Promise((resolve) => signal?.addEventListener("abort", () => {
            writeFileSync(join(home(), "cli-aborted"), "1")
            resolve()
          }))
          throw new Error("aborted")
        }
        // its "download": what it says of it, and what magpie drops
        if (typeof progress === "function") {
          progress(-1, 300)
          progress(Number.NaN, 300)
          for (const done of [0, 100, 200, 300]) progress(done, 300)
        }
        writeFileSync(bin(), "#!/bin/sh\n")
      },
    },
    methods: [{
      type: "oauth", label: "Browser",
      authorize: async () => existsSync(bin())
        ? { url: "https://cliinstall.invalid/login", method: "code", instructions: "Paste the code", callback: async () => ({ type: "failed" }) }
        : { url: "", method: "code", callback: async () => ({ type: "failed", error: "Fake CLI not found" }) },
    }],
  },
})
