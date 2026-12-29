// A plugin giving web search APIs (the search hook), which magpie lists
// beside Tavily and the rest. No network: each answers from its arguments.
export default async () => ({
  search: {
    fake: {
      name: "Fake Search",
      keysURL: "https://example.com/keys",
      async execute({ query, count, key, url }) {
        if (key === "spent") {
          const e = new Error("quota spent for " + key)
          e.status = 429
          e.retryAfter = 30
          throw e
        }
        if (key === "boom") throw new Error("it broke")
        if (key === "hang") await new Promise(() => {})
        if (key === "shape") return "not a list"
        return { results: [{ title: "T " + query, url: "https://example.com/" + count, content: "key " + key + " url " + url, date: "2026" }, null, { title: 5 }] }
      },
      // reads a page as well (the read hook)
      async read({ url, key, base }) {
        if (key === "spent") {
          const e = new Error("quota spent for " + key)
          e.status = 402
          throw e
        }
        if (key === "boom") throw new Error("it broke")
        if (key === "plain") return "plain text of " + url
        return { title: "Read " + url, url: url + "#moved", markdown: "key " + key + " base " + base }
      },
    },
    own: { name: "Own", keyOptional: true, url: true, execute: async () => [] },
    paged: { name: "Paged", key: false, execute: async ({ key }) => [{ title: "key " + JSON.stringify(key), url: "https://example.com/" }] },
    "Bad Id": { name: "x", execute: async () => [] },
    noexec: { name: "x" },
  },
})
