import { GATEWAY, KEY } from "./config.js";

const zh = /^zh/i.test(navigator.language), hant = /^zh-(hant|tw|hk|mo)/i.test(navigator.language);
const say = hant
  ? { on: "已連線 magpie", off: "未連線 magpie", onHint: "透過 magpie 執行的 Agent 可以使用此瀏覽器的分頁，各自開啟的放在自己的「Magpie」群組中。", offHint: "請確認 magpie 正在執行，擴充功能會自動重新連線。", key: "閘道金鑰", gw: "magpie 的位址", save: "儲存並重新連線" }
  : zh
  ? { on: "已连接 magpie", off: "未连接 magpie", onHint: "通过 magpie 运行的 Agent 可以使用此浏览器的标签页，各自打开的放在自己的「Magpie」分组中。", offHint: "请确认 magpie 正在运行，扩展会自动重连。", key: "网关密钥", gw: "magpie 的地址", save: "保存并重连" }
  : { on: "Connected to Magpie", off: "Not connected to Magpie", onHint: "Agents you run through Magpie can use this browser's tabs. Each puts the tabs it opens in a \"Magpie\" group of its own.", offHint: "Check that Magpie is running. The extension reconnects by itself.", key: "Gateway key", gw: "Magpie's address", save: "Save and reconnect" };

async function show() {
  const { status } = await chrome.storage.session.get("status");
  const on = !!(status && status.connected);
  document.getElementById("dot").classList.toggle("on", on);
  document.getElementById("state").textContent = on ? say.on : say.off;
  document.getElementById("hint").textContent = on ? say.onHint : say.offHint;
}

const gw = document.getElementById("gw");
const key = document.getElementById("key");
document.querySelector('label[for="gw"]').textContent = say.gw;
document.getElementById("keyLabel").textContent = say.key;
document.getElementById("save").textContent = say.save;
chrome.storage.local.get(["gateway", "key"]).then(({ gateway, key: k }) => { gw.value = gateway || GATEWAY; key.value = k !== undefined ? k : KEY; });
document.getElementById("save").addEventListener("click", async () => {
  const v = gw.value.trim();
  if (!v || v === GATEWAY) await chrome.storage.local.remove("gateway");
  else await chrome.storage.local.set({ gateway: v.replace(/^http/, "ws") });
  const k = key.value.trim();
  if (k === KEY) await chrome.storage.local.remove("key");
  else await chrome.storage.local.set({ key: k });
  chrome.runtime.sendMessage({ type: "reconnect" }).catch(() => {});
});
chrome.storage.onChanged.addListener((c, area) => { if (area === "session" && c.status) show(); });
show();
