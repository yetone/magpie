// A plugin giving its providers their own icons and its key a title and a
// hint: the auth hook's icon (magpie's own field), else package.json's
// magpie.icon (and so maxConcurrency and maxAccounts); an "api" method's label and placeholder;
// the page its keys are made on (keysUrl, magpie's own field: the auth
// hook's, else the config hook's).
const svg = "data:image/svg+xml;base64," + btoa('<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><circle cx="8" cy="8" r="7" fill="#fd0"/></svg>')

export const Lemon = async () => ({
  auth: {
    provider: "lemon",
    icon: svg,
    keysUrl: "  https://lemon.example/keys?from=magpie  ",
    maxConcurrency: 3, // how many each account takes at once
    maxAccounts: 4, // how many of its accounts take requests at once
    methods: [
      { type: "api", label: "Lemon API key (from lemon.example/keys)", placeholder: "sk-lemon-…" },
      { type: "oauth", label: "Browser", placeholder: "not a key's", authorize: async () => ({ url: "https://lemon.invalid", instructions: "", method: "auto", callback: async () => ({ type: "failed" }) }) },
    ],
  },
})

export const Lime = async () => ({
  // the config's keysUrl, plain http, taken when the auth hook's is refused
  config: async (cfg) => {
    cfg.provider ??= {}
    cfg.provider.lime = { ...(cfg.provider.lime ?? {}), keysUrl: "http://lime.example/keys" }
  },
  auth: {
    provider: "lime",
    icon: "javascript:alert(1)", // refused: package.json's instead
    // a page dressed as another's (its host is evil.example): refused
    keysUrl: "https://lemon.example@evil.example/keys",
    maxConcurrency: 2.5, // not a whole number: package.json's instead
    maxAccounts: "3", // not a number: package.json's instead
    methods: [{ type: "api", label: "API key", placeholder: 42 }],
  },
})

export const Lychee = async () => ({
  auth: {
    provider: "lychee",
    keysUrl: "javascript:alert(1)", // refused, and no config's: none
    methods: [{ type: "api", label: "API key" }],
  },
})
