// A plugin whose model list says how big the host's heap is, after a
// full collection: one model, "heap-<bytes>". The provider, heapco, has
// an entry in models.dev when the test writes one.
import { heapStats } from "bun:jsc"

export const HeapPlugin = async () => ({
  auth: {
    provider: "heapco",
    methods: [{ type: "api", label: "API key" }],
    loader: async () => ({ baseURL: "https://heap.invalid/v1" }),
  },
  provider: {
    id: "heapco",
    models: async (p) => {
      Bun.gc(true)
      return { ...p.models, ["heap-" + heapStats().heapSize]: { name: "Heap" } }
    },
  },
})
