// The sponsors' own links on usemagpie.ai's "Sponsored by" and in the
// READMEs' Sponsors row. Neither page links a sponsor directly: each goes
// to usemagpie.ai/go/<id>/<where>, which counts the click and sends the
// browser here (worker.js), so a sponsor's clicks can be told per place.
//
//   id     a-z, 0-9 and "-"; the same as the sponsor's partners.js id when
//          it has an in-app seat too (whose /go links are keys and site)
//   home   where the home page's card sends the browser
//   readme where the READMEs' logo sends it (README.md, README.zh-CN.md)
//
// A link stays here after its seat ends: a copy of the README or the page
// may still point at it. A home seat that ended says so with homeEnded, so
// the page need not show it.
export const SPONSORS = [
  { id: "yylx", home: "https://app.yylx.io/register?aff=YETONE" },
  { id: "apinebula", home: "https://apinebula.cc/ref/Gs54HwyB", readme: "https://apinebula.ai/ref/qmXqFGpr" },
  { id: "zerotoken", readme: "https://zzq.si/go/22zuh4a" },
  { id: "kimi", readme: "https://www.kimi.ai/code?aff=magpie" },
  { id: "kimi-cn", readme: "https://www.kimi.com/code?aff=magpie" },
  { id: "apikeyfan", readme: "https://apikey.fan/?aff=mg_readme" },
  { id: "wandapi", readme: "https://wandapi.ai/r/magpierepo" },
  { id: "fastai", home: "https://www.fastaitoken.com/register?aff=MAGPIE&utm=official", homeEnded: "2026-11-26" },
  { id: "soleapi", home: "https://soleapi.com/r/magpie", homeEnded: "2026-11-27" },
  { id: "aigocode", home: "https://www.aigocode.net/invite/MAGPIE?utm_source=magpie&utm_medium=home", readme: "https://www.aigocode.net/invite/MAGPIE?utm_source=magpie&utm_medium=readme" },
  { id: "modelgo", home: "https://modelgo.ai/?utm_source=magpie&utm_medium=sponsorship&utm_content=home&campaign_id=magpie&ad_group_id=home", homeEnded: "2026-12-30", readme: "https://modelgo.ai/?utm_source=magpie&utm_medium=sponsorship&utm_content=readme&campaign_id=magpie&ad_group_id=readme" },
  { id: "x6ai", readme: "https://console.x6.ai/register?code=gkSc9RGu" },
  { id: "ccodes", home: "https://www.ccodes.dev/?utm_source=magpie&utm_medium=home", homeEnded: "2026-12-26", readme: "https://www.ccodes.dev" },
  { id: "packyapi", readme: "https://www.packyapi.net/register?aff=VU4a" },
  { id: "modelflare", home: "https://modelflare.dev/sign-up?utm_source=magpieweb&utm_campaign=magpie", readme: "https://modelflare.dev/sign-up?utm_source=github&utm_campaign=magpie" },
];
