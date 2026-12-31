// Run with Node's test runner and Playwright on the module path; see README.md.
// A smart routing group moves a turn the classifier took to be easy up to
// the hard rule's model when its tool rounds are stuck (the same failure
// twice, one no retry gets past, or still failing deep in the turn with
// nothing changed), and the Routing page says so: the request that moved,
// the turn's later requests held there, and a group in a group. A new turn
// that stays where its cache is says what staying and moving were
// reckoned to cost, and one that moves because moving costs less says
// that. A turn the classifier took to be hard moves down to the easy
// rule's model when its tool rounds change files with nothing failing and
// the rest of it costs less there, and the page says that too, with what
// staying and moving were reckoned to cost. A turn its rule moves off a
// warm cache for what it asks says what leaving the cache cost. The later
// requests of a turn no rule matched say that it was so as the turn began.
// In every language, and at a phone's width.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const HARD = "a hard task: designing, debugging, a change across several files, or planning";
const EASY = "an easy task: a quick question, a small edit, a lookup, or running a command";
const models = [
  { id: "a/strong", name: "strong", providerName: "A", icon: "generic", context: 1000000, ready: true },
  { id: "b/light", name: "light", providerName: "B", icon: "generic", context: 1000000, ready: true },
];
const groups = () => ({
  models,
  groups: [
    { id: "smart", name: "Smart", members: ["a/strong", "b/light"], routing: "order", ready: true, classifier: "b/light",
      memberInfo: [{ id: "a/strong", ready: true, context: 1000000 }, { id: "b/light", ready: true, context: 1000000 }],
      rules: [{ use: "a/strong", intent: HARD }, { use: "b/light", intent: EASY }] },
    { id: "main", name: "Main", members: ["group/smart"], routing: "order", ready: true,
      memberInfo: [{ id: "group/smart", ready: true, context: 1000000 }] },
  ],
  pools: [],
});
const now = Date.now();
const A = { id: "a", provider: "a", name: "A", kind: "key", model: "strong", known: true, used: 41 };
const B = { id: "b", provider: "b", name: "B", kind: "key", model: "light", known: true, used: 12 };
const base = (first, aff) => ({
  id: 7, seq: 7, time: new Date(now - 2000).toISOString(), agent: "claude", provider: first.id, done: true, status: 200, ms: 900, tokens: 48000,
  order: first === A ? [A, B] : [B, A],
  tries: [{ id: first.id, model: first.model, start: new Date(now - 2000).toISOString(), done: true, ms: 800, status: 200 }],
  affinity: { turn: 3, at: new Date(now - 40000).toISOString(), ...aff },
});
const smart = { id: "smart", name: "Smart", members: ["a/strong", "b/light"] };
const classified = { by: "b/light", intents: [HARD, EASY], intent: EASY, after: HARD, ms: 300 };
const stepRule = (step, held) => ({ n: 1, use: "a/strong", when: [`intent "${HARD}"`], turn: 3, tokens: 48000, ...(held ? { held: true } : {}),
  step: { n: 2, from: "b/light", patterns: ["runtime_panic"], ...step } });
const downRule = (held) => ({ n: 2, use: "b/light", when: [`intent "${EASY}"`], turn: 3, tokens: 48000, ...(held ? { held: true } : {}),
  down: { n: 1, from: "a/strong", why: "settled", depth: 6, cost: { steps: 3, stay: 0.27, move: 0.12164 } } });
const routes = {
  // the request that moved: affinity would have kept it on b, the rule moved it
  step: () => ({ ...base(A, { why: "rule", last: "b" }), model: "smart", group: smart, rule: stepRule({ why: "repeated", depth: 7 }, false) }),
  // a later request of the turn, held where the step put it
  held: () => ({ ...base(A, { why: "turn", last: "a" }), model: "smart", group: smart, rule: stepRule({ why: "stalled", depth: 9 }, true) }),
  // a new turn kept where its cache is, with what each was reckoned to cost
  cost: () => ({ ...base(A, { why: "cache", last: "a", cacheRead: 45000, cacheWrite: 1000 }), model: "smart", group: smart,
    rule: { n: 1, use: "a/strong", when: [`intent "${HARD}"`], turn: 3, tokens: 48000, classified,
      stay: { n: 2, use: "b/light", tokens: 46000, cost: { steps: 2, stay: 0.18, move: 0.35164 } } } }),
  // a new turn that left the cache: moving costs less
  left: () => ({ ...base(B, { why: "rule", last: "a" }), model: "smart", group: smart,
    rule: { n: 2, use: "b/light", when: [`intent "${EASY}"`], turn: 3, tokens: 48000, classified, left: { steps: 10, stay: 0.9, move: 0.8238 } } }),
  // a harder turn its rule moved off the model its cache is warm on:
  // what leaving the cache was reckoned to cost
  switch: () => ({ ...base(A, { why: "rule", last: "b" }), model: "smart", group: smart,
    rule: { n: 1, use: "a/strong", when: [`intent "${HARD}"`], turn: 3, tokens: 48000, classified: { ...classified, intent: HARD, after: EASY },
      switch: { steps: 2, stay: 0.05, move: 0.285, from: "b/light" } } }),
  // a later request of a turn that no rule matched as it began: it said
  // nothing, beside a model none of the rules had picked
  unmatched: () => ({ ...base(A, { why: "turn", last: "a" }), model: "smart", group: smart, rule: { turn: 3, tokens: 48000, held: true } }),
  // a hard turn moved down the rules: files changed with nothing failing
  down: () => ({ ...base(B, { why: "rule", last: "a" }), model: "smart", group: smart, rule: downRule(false) }),
  // a later request of the turn, held where the move down put it
  downHeld: () => ({ ...base(B, { why: "turn", last: "b" }), model: "smart", group: smart, rule: downRule(true) }),
  downNested: () => {
    const r = base(B, { why: "rule", last: "a" });
    r.order = r.order.map((x) => ({ ...x, via: ["smart"] }));
    return { ...r, model: "main", group: { id: "main", name: "Main", members: ["a/strong", "b/light"], via: ["smart", "smart"], subs: [{ id: "smart", name: "Smart" }] },
      rule: { turn: 3, tokens: 48000 }, nested: [{ group: "smart", name: "Smart", rule: downRule(false) }] };
  },
  // moved within the turn because the conversation was refused in it
  turned: () => ({ ...base(A, { why: "rule", last: "b" }), model: "smart", group: smart,
    rule: { n: 1, use: "a/strong", when: ["refused"], turn: 3, tokens: 48000, turned: true } }),
  // moved down, then stuck there and moved back up: the step up is told
  back: () => ({ ...base(A, { why: "rule", last: "b" }), model: "smart", group: smart,
    rule: { ...stepRule({ why: "repeated", depth: 7 }, false), down: downRule(false).down } }),
  nested: () => {
    const r = base(A, { why: "rule", last: "b" });
    r.order = r.order.map((x) => ({ ...x, via: ["smart"] }));
    return { ...r, model: "main", group: { id: "main", name: "Main", members: ["a/strong", "b/light"], via: ["smart", "smart"], subs: [{ id: "smart", name: "Smart" }] },
      rule: { turn: 3, tokens: 48000 }, nested: [{ group: "smart", name: "Smart", rule: stepRule({ why: "repeated", depth: 7 }, false) }] };
  },
};

// what it says, in each language: every piece shows
const words = {
  "turned": {
    "en": [
      "Within turn 3 the conversation was refused, so rule 1 (",
      ") moves it to a/strong.",
      "answered this conversation last, but within turn 3 the conversation was refused, so the group's rule 1 moves it to a/strong."
    ],
    "zh": [
      "第 3 轮中会话被拒答过，按规则 1（",
      "）换到 a/strong。",
      "上一次应答了这个会话，但第 3 轮中会话被拒答过，组的规则 1 把它换到 a/strong。"
    ],
    "zh-TW": [
      "第 3 輪中會話被拒答過，按規則 1（",
      "）換到 a/strong。",
      "上一次回應了這個會話，但第 3 輪中會話被拒答過，路由組的規則 1 把它換到 a/strong。"
    ],
    "ja": [
      "ターン 3 の中で会話が拒否されたため、ルール 1（",
      "）が a/strong に移します。",
      "がこの会話に最後に応答しましたが、ターン 3 の中で会話が拒否されたため、グループのルール 1 が a/strong に移します。"
    ],
    "de": [
      "In Runde 3 wurde die Unterhaltung abgelehnt, daher verschiebt Regel 1 (",
      ") sie zu a/strong.",
      "hat diese Unterhaltung zuletzt beantwortet, aber in Runde 3 wurde sie abgelehnt, daher verschiebt Regel 1 der Gruppe sie zu a/strong."
    ],
    "ko": [
      "3번째 turn 중에 대화가 거부되어 1번 규칙(",
      ")에 따라 a/strong에 넘겨요.",
      "3번째 turn 중에 대화가 거부되어 그룹의 1번 규칙에 따라 a/strong에 넘겨요."
    ]
  },
  "step": {
    "en": [
      "Within turn 3 the tool rounds on b/light failed the same way twice, so rule 1 (",
      ") moves the rest of the turn to a/strong.",
      "answered this conversation last, but its tool rounds in turn 3 failed the same way twice, so the group's rule 1 moves the rest of the turn to a/strong."
    ],
    "zh": [
      "第 3 轮中，b/light 上的工具调用两次以同样的方式失败，按规则 1（",
      "）把本轮余下的请求换到 a/strong。",
      "上一次应答了这个会话，但它在第 3 轮的工具调用两次以同样的方式失败，组的规则 1 把本轮余下的请求换到 a/strong。"
    ],
    "zh-TW": [
      "第 3 輪中，b/light 上的工具呼叫兩次以同樣的方式失敗，按規則 1（",
      "）把本輪餘下的請求換到 a/strong。",
      "上一次回應了這個會話，但它在第 3 輪的工具呼叫兩次以同樣的方式失敗，路由組的規則 1 把本輪餘下的請求換到 a/strong。"
    ],
    "ja": [
      "ターン 3 の中で b/light でのツール実行が同じ失敗を 2 回繰り返したため、ルール 1（",
      "）がターンの残りを a/strong に移します。",
      "がこの会話に最後に応答しましたが、ターン 3 のツール実行が同じ失敗を 2 回繰り返したため、グループのルール 1 がターンの残りを a/strong に移します。"
    ],
    "de": [
      "In Runde 3 haben die Werkzeugaufrufe auf b/light zweimal auf dieselbe Weise versagt, daher verschiebt Regel 1 (",
      ") den Rest der Runde zu a/strong.",
      "hat diese Unterhaltung zuletzt beantwortet, aber seine Werkzeugaufrufe in Runde 3 haben zweimal auf dieselbe Weise versagt, daher verschiebt Regel 1 der Gruppe den Rest der Runde zu a/strong."
    ]
  },
  "held": {
    "en": [
      "Within turn 3 the tool rounds on b/light were still failing 9 messages in, with no file changed, so rule 1 (",
      ") moves the rest of the turn to a/strong."
    ],
    "zh": [
      "第 3 轮中，b/light 上的工具调用到第 9 条消息仍在失败，且没有改动任何文件，按规则 1（",
      "）把本轮余下的请求换到 a/strong。"
    ],
    "zh-TW": [
      "第 3 輪中，b/light 上的工具呼叫到第 9 則訊息仍在失敗，且沒有改動任何檔案，按規則 1（",
      "）把本輪餘下的請求換到 a/strong。"
    ],
    "ja": [
      "ターン 3 の中で b/light でのツール実行が9 件目のメッセージまで失敗が続き、ファイルも変わっていないため、ルール 1（",
      "）がターンの残りを a/strong に移します。"
    ],
    "de": [
      "In Runde 3 haben die Werkzeugaufrufe auf b/light nach 9 Nachrichten noch immer versagt, ohne eine Datei zu ändern, daher verschiebt Regel 1 (",
      ") den Rest der Runde zu a/strong."
    ]
  },
  "cost": {
    "en": [
      "Staying is reckoned at about $0.180 for the turn, moving at $0.352."
    ],
    "zh": [
      "按本轮估算，留下约 $0.180，换过去约 $0.352。"
    ],
    "zh-TW": [
      "按本輪估算，留下約 $0.180，換過去約 $0.352。"
    ],
    "ja": [
      "このターンの見積もりは、留まると約 $0.180、移ると約 $0.352 です。"
    ],
    "de": [
      "Bleiben wird für die Runde auf etwa $0.180 geschätzt, Wechseln auf $0.352."
    ]
  },
  "left": {
    "en": [
      "Turn 3 begins and rule 2 matches —",
      "— so b/light goes first. The conversation is cached on another model, but over the about 10 requests a turn takes here, moving costs about $0.824 against $0.900 for staying."
    ],
    "zh": [
      "第 3 轮开始，匹配规则 2（",
      "），b/light 优先。会话缓存在另一个模型上，但按这里一轮约 10 次请求算，换过去约 $0.824，留下约 $0.900。"
    ],
    "zh-TW": [
      "第 3 輪開始，符合規則 2（",
      "），b/light 優先。會話快取在另一個模型上，但按這裡一輪約 10 次請求算，換過去約 $0.824，留下約 $0.900。"
    ],
    "ja": [
      "ターン 3 が始まりルール 2 に一致 —",
      "— したので b/light が先です。会話は別のモデルにキャッシュされていますが、ここでの 1 ターン約 10 回のリクエストで見ると、移ると約 $0.824、留まると約 $0.900 です。"
    ],
    "de": [
      "Runde 3 beginnt und Regel 2 passt —",
      "— daher geht b/light zuerst. Die Unterhaltung liegt im Cache eines anderen Modells, doch bei den etwa 10 Anfragen einer Runde hier kostet der Wechsel etwa $0.824 gegen $0.900 fürs Bleiben."
    ]
  },
  "switch": {
    "en": [
      "The conversation was cached on b/light: moving is reckoned at about $0.285 for the turn, against $0.050 for staying."
    ],
    "zh": [
      "对话缓存在 b/light 上：按本轮估算，换过去约 $0.285，留下约 $0.050。"
    ],
    "zh-TW": [
      "對話快取在 b/light 上：按本輪估算，換過去約 $0.285，留下約 $0.050。"
    ],
    "ja": [
      "会話は b/light にキャッシュされていました。このターンの見積もりは、移ると約 $0.285、留まると約 $0.050 です。"
    ],
    "de": [
      "Das Gespräch lag im Cache von b/light: Wechseln wird für die Runde auf etwa $0.285 geschätzt, Bleiben auf $0.050."
    ]
  },
  "unmatched": {
    "en": [
      "No rule matched as turn 3 began, so the rules wait for the next one."
    ],
    "zh": [
      "第 3 轮开始时没有命中规则，本轮不再判断。"
    ],
    "zh-TW": [
      "第 3 輪開始時沒有命中規則，本輪不再判斷。"
    ],
    "ja": [
      "ターン 3 の開始時に一致するルールがなかったため、ルールは次のターンまで待ちます。"
    ],
    "de": [
      "Zu Beginn von Runde 3 traf keine Regel zu, daher warten die Regeln auf die nächste."
    ],
    "ko": [
      "3번째 turn이 시작될 때 일치하는 규칙이 없어서 규칙은 다음 turn부터 적용돼요."
    ]
  },
  "nested": {
    "en": [
      "In Smart, within turn 3 the tool rounds on b/light failed the same way twice, so rule 1 moves the rest of the turn to a/strong."
    ],
    "zh": [
      "在 Smart 中，第 3 轮 b/light 上的工具调用两次以同样的方式失败，按规则 1 把本轮余下的请求换到 a/strong。"
    ],
    "zh-TW": [
      "在 Smart 中，第 3 輪 b/light 上的工具呼叫兩次以同樣的方式失敗，按規則 1 把本輪餘下的請求換到 a/strong。"
    ],
    "ja": [
      "Smart では、ターン 3 で b/light でのツール実行が同じ失敗を 2 回繰り返したため、ルール 1 がターンの残りを a/strong に移します。"
    ],
    "de": [
      "In Smart haben die Werkzeugaufrufe auf b/light in Runde 3 zweimal auf dieselbe Weise versagt, daher verschiebt Regel 1 den Rest der Runde zu a/strong."
    ]
  },
  "down": {
    "en": [
      "Within turn 3 the tool rounds on a/strong changed files with nothing failing, so rule 2 (",
      ") moves the rest of the turn to b/light, which costs less. Staying is reckoned at about $0.270 for the turn, moving at $0.122.",
      "answered this conversation last, but its tool rounds in turn 3 changed files with nothing failing, so the group's rule 2 moves the rest of the turn to b/light, which costs less."
    ],
    "zh": [
      "第 3 轮中，a/strong 上的工具调用改了文件且没有失败，按规则 2（",
      "）把本轮余下的请求换到更便宜的 b/light。 按本轮估算，留下约 $0.270，换过去约 $0.122。",
      "上一次应答了这个会话，它在第 3 轮的工具调用改了文件且没有失败，组的规则 2 把本轮余下的请求换到更便宜的 b/light。"
    ],
    "zh-TW": [
      "第 3 輪中，a/strong 上的工具呼叫改了檔案且沒有失敗，按規則 2（",
      "）把本輪餘下的請求換到更便宜的 b/light。 按本輪估算，留下約 $0.270，換過去約 $0.122。",
      "上一次回應了這個會話，它在第 3 輪的工具呼叫改了檔案且沒有失敗，路由組的規則 2 把本輪餘下的請求換到更便宜的 b/light。"
    ],
    "ja": [
      "ターン 3 の中で a/strong でのツール実行がファイルを変更し失敗もないため、ルール 2（",
      "）がターンの残りをより安い b/light に移します。 このターンの見積もりは、留まると約 $0.270、移ると約 $0.122 です。",
      "がこの会話に最後に応答しましたが、ターン 3 のツール実行がファイルを変更し失敗もないため、グループのルール 2 がターンの残りをより安い b/light に移します。"
    ],
    "de": [
      "In Runde 3 haben die Werkzeugaufrufe auf a/strong Dateien geändert, ohne dass etwas fehlschlug, daher verschiebt Regel 2 (",
      ") den Rest der Runde zum günstigeren b/light. Bleiben wird für die Runde auf etwa $0.270 geschätzt, Wechseln auf $0.122.",
      "hat diese Unterhaltung zuletzt beantwortet, aber seine Werkzeugaufrufe in Runde 3 haben Dateien geändert, ohne dass etwas fehlschlug, daher verschiebt Regel 2 der Gruppe den Rest der Runde zum günstigeren b/light."
    ]
  },
  "downHeld": {
    "en": [
      "Within turn 3 the tool rounds on a/strong changed files with nothing failing, so rule 2 (",
      ") moves the rest of the turn to b/light, which costs less. Staying is reckoned at about $0.270 for the turn, moving at $0.122."
    ],
    "zh": [
      "第 3 轮中，a/strong 上的工具调用改了文件且没有失败，按规则 2（",
      "）把本轮余下的请求换到更便宜的 b/light。 按本轮估算，留下约 $0.270，换过去约 $0.122。"
    ],
    "zh-TW": [
      "第 3 輪中，a/strong 上的工具呼叫改了檔案且沒有失敗，按規則 2（",
      "）把本輪餘下的請求換到更便宜的 b/light。 按本輪估算，留下約 $0.270，換過去約 $0.122。"
    ],
    "ja": [
      "ターン 3 の中で a/strong でのツール実行がファイルを変更し失敗もないため、ルール 2（",
      "）がターンの残りをより安い b/light に移します。 このターンの見積もりは、留まると約 $0.270、移ると約 $0.122 です。"
    ],
    "de": [
      "In Runde 3 haben die Werkzeugaufrufe auf a/strong Dateien geändert, ohne dass etwas fehlschlug, daher verschiebt Regel 2 (",
      ") den Rest der Runde zum günstigeren b/light. Bleiben wird für die Runde auf etwa $0.270 geschätzt, Wechseln auf $0.122."
    ]
  },
  "downNested": {
    "en": [
      "In Smart, within turn 3 the tool rounds on a/strong changed files with nothing failing, so rule 2 moves the rest of the turn to b/light, which costs less."
    ],
    "zh": [
      "在 Smart 中，第 3 轮 a/strong 上的工具调用改了文件且没有失败，按规则 2 把本轮余下的请求换到更便宜的 b/light。"
    ],
    "zh-TW": [
      "在 Smart 中，第 3 輪 a/strong 上的工具呼叫改了檔案且沒有失敗，按規則 2 把本輪餘下的請求換到更便宜的 b/light。"
    ],
    "ja": [
      "Smart では、ターン 3 で a/strong でのツール実行がファイルを変更し失敗もないため、ルール 2 がターンの残りをより安い b/light に移します。"
    ],
    "de": [
      "In Smart haben die Werkzeugaufrufe auf a/strong in Runde 3 Dateien geändert, ohne dass etwas fehlschlug, daher verschiebt Regel 2 den Rest der Runde zum günstigeren b/light."
    ]
  },
  "back": {
    "en": [
      "Within turn 3 the tool rounds on b/light failed the same way twice, so rule 1 (",
      ") moves the rest of the turn to a/strong.",
      "answered this conversation last, but its tool rounds in turn 3 failed the same way twice, so the group's rule 1 moves the rest of the turn to a/strong."
    ],
    "zh": [
      "第 3 轮中，b/light 上的工具调用两次以同样的方式失败，按规则 1（",
      "）把本轮余下的请求换到 a/strong。",
      "上一次应答了这个会话，但它在第 3 轮的工具调用两次以同样的方式失败，组的规则 1 把本轮余下的请求换到 a/strong。"
    ],
    "zh-TW": [
      "第 3 輪中，b/light 上的工具呼叫兩次以同樣的方式失敗，按規則 1（",
      "）把本輪餘下的請求換到 a/strong。",
      "上一次回應了這個會話，但它在第 3 輪的工具呼叫兩次以同樣的方式失敗，路由組的規則 1 把本輪餘下的請求換到 a/strong。"
    ],
    "ja": [
      "ターン 3 の中で b/light でのツール実行が同じ失敗を 2 回繰り返したため、ルール 1（",
      "）がターンの残りを a/strong に移します。",
      "がこの会話に最後に応答しましたが、ターン 3 のツール実行が同じ失敗を 2 回繰り返したため、グループのルール 1 がターンの残りを a/strong に移します。"
    ],
    "de": [
      "In Runde 3 haben die Werkzeugaufrufe auf b/light zweimal auf dieselbe Weise versagt, daher verschiebt Regel 1 (",
      ") den Rest der Runde zu a/strong.",
      "hat diese Unterhaltung zuletzt beantwortet, aber seine Werkzeugaufrufe in Runde 3 haben zweimal auf dieselbe Weise versagt, daher verschiebt Regel 1 der Gruppe den Rest der Runde zu a/strong."
    ]
  }
};

// what must not show: a turn moved back up after a move down tells the
// step up only
const absent = { back: { en: "changed files with nothing failing", zh: "改了文件且没有失败", "zh-TW": "改了檔案且沒有失敗", ja: "ファイルを変更し失敗もない", de: "ohne dass etwas fehlschlug" } };

function serve(lang, route) {
  const state = { agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings: { lang, theme: "light" } };
  let first = true;
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      const routes = first ? [route] : [];
      first = false;
      return json({ mine: true, now: new Date().toISOString(), seq: 7, totals: { requests: 1, rerouted: 0, errors: 0 }, routes });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json(groups());
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

async function open(t, engine, lang, width, route) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  t.after(() => browser.close());
  const page = await (await browser.newContext({ viewport: { width, height: 1400 } })).newPage();
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(lang, route));
  await page.goto("http://magpie.test/?view=routing");
  await page.locator("#view-routing .rt-stage").waitFor();
  return { page, errors };
}

const text = (page) => page.evaluate(() => document.documentElement.innerText);
const LINE_WAIT = 30000;

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const kind of Object.keys(routes)) {
    for (const lang of Object.keys(words[kind])) {
      for (const width of [1100, 390]) {
        test(`${engine} ${lang} ${width}px: ${kind} says why`, async (t) => {
          const { page, errors } = await open(t, engine, lang, width, routes[kind]());
          const want = words[kind][lang];
          // the line comes after the trace, the app's state and a frame: on a
          // loaded machine that took past the page's 5s (#9292), so the wait
          // has its own room, and a line still missing says it was waited for
          const late = await page.waitForFunction((ws) => ws.every((s) => document.documentElement.innerText.includes(s)), want, { timeout: LINE_WAIT })
            .then(() => "", () => ` after ${LINE_WAIT / 1000}s`);
          const said = await text(page);
          for (const w of want) assert(said.includes(w), `${JSON.stringify(w)} not told${late}: ${said.slice(0, 3000)}`);
          const no = absent[kind]?.[lang];
          if (no) assert(!said.includes(no), `${JSON.stringify(no)} told: ${said.slice(0, 3000)}`);
          assert(!/\{(turn|from|why|depth|n|m|use|when|who|stay|move|steps|group)\}/.test(said), "no placeholder left");
          const wide = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
          assert(wide <= 0, `no sideways scroll: ${wide}px`);
          assert.deepEqual(errors, []);
        });
      }
    }
  }
}
