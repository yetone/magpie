import { escaped, icon, prepareDialog } from "./common.js";

export function shell(ui, birdPath) {
  // The window's title bar is outside this shadow tree.
  ui.classList.toggle("mac-window", document.body.matches(".window.mac"));
  ui.innerHTML = `<div id="shell" tabindex="-1">
<header>
  <button id="toEntry" class="quiet iconbtn" title="${escaped(t("Back to Usage"))}" aria-label="${escaped(t("Back to Usage"))}" data-icon="back"></button>
  <button id="home" aria-label="${escaped(t("Back to cover"))}" title="${escaped(t("Back to cover"))}"><svg viewBox="0 0 44 44" class="logo"><path d="${birdPath}" fill-rule="evenodd"/></svg><span>magpie</span></button>
  <span class="edition">${escaped(t("Year in review"))}</span>
  <nav id="trail" aria-label="${escaped(t("Recap progress"))}"></nav>
  <div class="toolbox">
    <button id="sound" class="quiet iconbtn" aria-pressed="true" aria-label="${escaped(t("Sound"))}" title="${escaped(t("Sound"))}"><span class="bars" aria-hidden="true"><i></i><i></i><i></i><i></i><i></i></span></button>
    <button id="tone" class="quiet iconbtn" aria-label="${escaped(t("Light mode"))}" title="${escaped(t("Light mode"))}" data-icon="contrast"></button>
    <button id="settings" class="quiet iconbtn" aria-label="${escaped(t("Recap settings"))}" title="${escaped(t("Recap settings"))}" data-icon="dots"></button>
  </div>
</header>
<main id="stage">
 <section id="copy" class="copy" aria-live="polite"></section>
 <div id="picture">
  <canvas id="art" role="img" aria-label="${escaped(t("Daily activity"))}"></canvas>
  <div id="floater" aria-hidden="true"></div>
 </div>
</main>
<section id="studio" aria-label="${escaped(t("Share your recap"))}" hidden></section>
<section id="rail" aria-label="${escaped(t("Monthly records"))}"></section>
<canvas id="flight" aria-hidden="true"></canvas>
<footer>
 <button id="profiles" class="mutebtn"><i data-icon="lock"></i><span>${escaped(t("Your data"))}</span><i data-icon="down"></i></button>
 <span class="smallprint" id="cutoff"></span>
 <button id="language" class="mutebtn" title="${escaped(t("Poster language"))}" aria-label="${escaped(t("Poster language"))}" hidden><i data-icon="globe"></i><span></span><i data-icon="down"></i></button>
 <button id="skip" class="mutebtn">${escaped(t("View poster"))}<i data-icon="upright"></i></button>
 <div id="pageBtns" hidden>
  <button id="transport" title="${escaped(t("Play"))}" aria-label="${escaped(t("Play"))}"></button>
  <button id="prev" class="quiet iconbtn" aria-label="${escaped(t("Previous"))}" data-icon="back" title="${escaped(t("Previous"))}"></button>
  <button id="next" class="primary"><span>${escaped(t("Next"))}</span><i data-icon="next"></i></button>
 </div>
 <button id="return" class="mutebtn" hidden><i data-icon="repeat"></i>${escaped(t("Replay"))}</button>
</footer>
</div>
<dialog id="detail" aria-labelledby="detailTitle"></dialog>
<dialog id="month" aria-label="${escaped(t("Monthly records"))}"></dialog>
<dialog id="info" aria-labelledby="dialogTitle"><div class="sheet">
  <div class="inline space"><h2 id="dialogTitle">${escaped(t("About this recap"))}</h2><button class="iconbtn quiet" id="closeInfo" aria-label="${escaped(t("Close"))}" data-icon="x"></button></div>
  <p class="subtle" id="periodNote"></p>
  <div class="dataSep"></div>
  <div class="setting"><span>${escaped(t("Include cached tokens"))}</span><button id="cacheOption" class="switch" role="switch" aria-label="${escaped(t("Include cached tokens"))}"></button></div>
  <div class="setting"><span>${escaped(t("Reduce motion"))}</span><button id="motionOption" class="switch" role="switch" aria-label="${escaped(t("Reduce motion"))}"></button></div>
  <div id="exact"></div>
  <details><summary>${escaped(t("How the figures are counted"))}</summary>
  <p>${escaped(t("Usage follows your time zone. Sessions and memories use the dates recorded on the host."))}</p>
  <p>${escaped(t("Estimated cost uses known prices in USD. Subscriptions, credits and discounts can change what you pay."))}</p>
  <p id="routeNote" hidden>${escaped(t("Model Routing compares the same tokens at the selected model’s price and at the group’s highest list price. It uses current groups, accounts for cache and peak rates, and excludes calls without prices."))}</p>
  <p>${escaped(t("Tokens include input and output. Including cache adds reads and writes without changing the cost."))}</p>
  <p>${escaped(t("Tools and skills come from sessions. MCP includes failed calls through magpie and may overlap with the tool count."))}</p>
  <p>${escaped(t("Each returned memory counts as a recall. Saving it again counts as an update."))}</p>
  <p>${escaped(t("Top choices are ranked by calls with a recognized name. The busiest three hours use session activity and can cross midnight."))}</p>
  <p>${escaped(t("Check the preview before sharing. Accounts, paths, messages and memory text stay off the card."))}</p>
  </details>
</div></dialog>
<dialog id="languages" aria-label="${escaped(t("Poster language"))}"></dialog>
<dialog id="large" aria-label="${escaped(t("Preview poster"))}"><div id="largeInner"><button class="quiet iconbtn" id="closeLarge" aria-label="${escaped(t("Close"))}" data-icon="x"></button></div></dialog>
<div id="toast" role="status" aria-live="polite"></div>
`;
  for (const box of ui.querySelectorAll("dialog")) prepareDialog(box);
  for (const i of ui.querySelectorAll("[data-icon]")) i.innerHTML = icon(i.dataset.icon);
}
