// A plugin whose refresh token is spent once, holding its sign-in in
// memory as the rotating ones do (WorkBuddy, Qoder): it renews in a
// request, under magpie's renewal lock (client.auth.lock), and with no
// sign-in stored there spends the one it holds. Each request first asks
// $FAKE_BASE/hold, which a test keeps waiting, then renews when due
// through $MOVED_TOKEN_URL (X-Refresh-Token), then sends the request.
export const MovedPlugin = async ({ client }) => ({
  config: async (cfg) => {
    cfg.provider = cfg.provider ?? {}
    cfg.provider.movedco = {
      name: "MovedCo",
      npm: "@ai-sdk/openai-compatible",
      api: "https://moved.invalid/v1",
      models: { "moved-1": { name: "Moved One", limit: { context: 1000, output: 100 } } },
    }
  },
  auth: {
    provider: "movedco",
    methods: [{ type: "api", label: "API key" }],
    loader: async (getAuth) => {
      const a = { ...(await getAuth()) }
      const renew = async () => {
        let ran = false
        const spend = async (stored) => {
          ran = true
          if (stored?.refresh && stored.refresh !== a.refresh) return Object.assign(a, stored)
          const res = await fetch(process.env.MOVED_TOKEN_URL, { method: "POST", headers: { "x-refresh-token": a.refresh } })
          const t = await res.json()
          if (!res.ok) throw new Error("MovedCo: " + (t.error ?? res.status))
          Object.assign(a, { access: t.access, refresh: t.refresh, expires: Date.now() + 3600e3 })
        }
        try {
          await client.auth.lock({ path: { id: "movedco" } }, spend)
        } catch (e) {
          if (ran) throw e
        }
        if (!ran) await spend(undefined)
      }
      return {
        baseURL: process.env.FAKE_BASE,
        async fetch(url, init) {
          const h = new Headers(init.headers)
          if (process.env.FAKE_RUN) h.set("x-fake-run", process.env.FAKE_RUN)
          await fetch(process.env.FAKE_BASE + "/hold", { headers: h })
          if (!a.expires || a.expires < Date.now() + 300e3) await renew()
          h.set("authorization", "Bearer " + a.access)
          return fetch(url, { ...init, headers: h })
        },
      }
    },
  },
})
