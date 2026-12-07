// A plugin that renews its sign-ins itself, inside a request, as
// WorkBuddy's does (its renewal before a request, its renewal after a
// 401), against a vendor that spends a refresh token once and revokes the
// whole sign-in when one is sent again. Within the host a renewal is made
// once (renewing, renewed); across hosts it is made under magpie's
// client.auth.lock when magpie offers it, and the sign-in another host
// renewed and saved meanwhile is taken rather than spent again. An older
// magpie answers auth.lock with a stub that never runs fn: then it renews
// as before. $RACE_TOKEN_URL exchanges a token; requests go to $FAKE_BASE;
// each renewal begun is written to $INBAND_LOG. $INBAND_NO_MEMO leaves out
// the memo of renewals made here, so the plugin goes by getAuth alone.
import fs from "node:fs"

const ID = "inbandco"
const renewing = new Map()
const renewed = new Map()

async function spend(a) {
  const res = await fetch(process.env.RACE_TOKEN_URL, { method: "POST", body: a.refresh })
  const t = await res.json()
  if (!res.ok || !t.refresh) throw Object.assign(new Error("InbandCo: " + (t.error ?? res.status)), { signIn: "expired" })
  return { ...a, access: t.access, refresh: t.refresh, expires: Date.now() + 3600e3 }
}

async function locked(client, work) {
  if (typeof client?.auth?.lock !== "function") return work(undefined)
  let ran = false
  let out
  await client.auth.lock({ path: { id: ID } }, async (stored) => {
    ran = true
    out = await work(stored)
  })
  return ran ? out : work(undefined)
}

function renew(client, a) {
  const done = process.env.INBAND_NO_MEMO ? undefined : renewed.get(a.refresh)
  if (done && Date.now() - done.at < 60e3) return Promise.resolve(done.next)
  if (process.env.INBAND_LOG) fs.appendFileSync(process.env.INBAND_LOG, `start ${process.pid} ${a.refresh}\n`)
  return locked(client, async (stored) => {
    // renewed and saved by another host while this one waited
    if (stored?.refresh && stored.refresh !== a.refresh) return stored
    let r = renewing.get(a.refresh)
    if (!r) {
      r = (async () => {
        const next = await spend(a)
        renewed.set(a.refresh, { next, at: Date.now() })
        await client.auth.set({ path: { id: ID }, body: next })
        return next
      })().finally(() => renewing.delete(a.refresh))
      renewing.set(a.refresh, r)
    }
    return r
  })
}

export const InbandPlugin = async ({ client }) => ({
  config: async (cfg) => {
    cfg.provider = cfg.provider ?? {}
    cfg.provider[ID] = {
      name: "InbandCo",
      npm: "@ai-sdk/openai-compatible",
      api: "https://inband.invalid/v1",
      models: { "inband-1": { name: "Inband One", limit: { context: 1000, output: 100 } } },
    }
  },
  auth: {
    provider: ID,
    methods: [{ type: "api", label: "API key" }],
    loader: async (getAuth) => ({
      baseURL: process.env.FAKE_BASE,
      async fetch(url, init) {
        let a = await getAuth()
        if (a.expires - Date.now() < 5 * 60e3) a = await renew(client, a)
        const h = new Headers(init.headers)
        h.set("authorization", "Bearer " + a.access)
        if (process.env.FAKE_RUN) h.set("x-fake-run", process.env.FAKE_RUN)
        return fetch(url, { ...init, headers: h })
      },
    }),
  },
})
