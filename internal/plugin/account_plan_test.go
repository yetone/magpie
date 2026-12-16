package plugin

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPluginAccountPlanFromAuthMetadataAndModelsBackfill(t *testing.T) {
	sandbox(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	dir := t.TempDir()
	src := `export default async ({ client }) => ({
  auth: {
    provider: "planplug",
    methods: [{
      type: "oauth",
      label: "Code",
      authorize: async () => ({
        url: "https://planplug.invalid/login",
        instructions: "",
        method: "code",
        callback: async (code) => ({
          type: "success",
          key: "planplug:" + code,
          metadata: code === "pro"
            ? { email: "pro@planplug.invalid", plan: "Google AI Pro" }
            : { email: "legacy@planplug.invalid" },
        }),
      }),
    }],
    loader: async () => ({ baseURL: "https://planplug.invalid/v1", apiKey: "k" }),
  },
  config: async (cfg) => {
    cfg.provider ??= {}
    cfg.provider.planplug = { name: "PlanPlug", npm: "@ai-sdk/openai-compatible", api: "https://planplug.invalid/v1" }
  },
  provider: {
    id: "planplug",
    npm: "@ai-sdk/openai-compatible",
    models: async (_given, ctx) => {
      const auth = ctx?.auth
      if (auth?.metadata?.email === "legacy@planplug.invalid" && !auth.metadata.plan) {
        await client.auth.set({
          path: { id: "planplug" },
          body: { ...auth, metadata: { ...auth.metadata, plan: "Google AI Ultra" } },
        })
      }
      return {
        "m1": { id: "m1", name: "M1", npm: "@ai-sdk/openai-compatible", api: { id: "m1", url: "https://planplug.invalid/v1", npm: "@ai-sdk/openai-compatible" } },
      }
    },
  },
})
`
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"name":"opencode-planplug-auth","version":"0.0.1","type":"module","main":"./index.mjs"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.mjs"), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Add(ctx, dir); err != nil {
		t.Fatal(err)
	}
	for _, code := range []string{"pro", "legacy"} {
		a, err := Authorize(ctx, "planplug", 0, nil, NewAccount)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Finish(ctx, a.Session, code); err != nil {
			t.Fatal(err)
		}
	}

	ps, err := Providers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	byEmail := map[string]string{}
	for _, p := range ps {
		if p.ID != "planplug" {
			continue
		}
		for _, a := range p.Accounts {
			byEmail[a.AccountID] = a.Plan
		}
	}
	if byEmail["pro@planplug.invalid"] != "Google AI Pro" {
		t.Fatalf("pro plan from Providers() = %q, want Google AI Pro", byEmail["pro@planplug.invalid"])
	}
	if byEmail["legacy@planplug.invalid"] != "Google AI Ultra" {
		t.Fatalf("legacy backfilled plan from Providers() = %q, want Google AI Ultra", byEmail["legacy@planplug.invalid"])
	}

	// Cached() reads plugin-auth.json directly via accountsOf and keeps both plans.
	cachedByEmail := map[string]string{}
	for _, p := range Cached() {
		if p.ID != "planplug" {
			continue
		}
		for _, a := range p.Accounts {
			cachedByEmail[a.AccountID] = a.Plan
		}
	}
	if cachedByEmail["pro@planplug.invalid"] != "Google AI Pro" || cachedByEmail["legacy@planplug.invalid"] != "Google AI Ultra" {
		t.Fatalf("Cached() plans = %v", cachedByEmail)
	}
}
