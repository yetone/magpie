// Every script that draws a row of an agent's Details, or of its settings
// sheet: app.js imports this before it opens the first one, so every row is
// there when the sheet is measured. Each was asked for by name in expandLink
// before, and one it left out drew its row after: Context window's and omp's
// Advisor's came once the sheet had slid to its height, which then jumped
// (#5360, #6373). A script that draws such a row goes here too.
import "./actioncheck.js";
import "./agentabout.js";
import "./agentcompact.js";
import "./agentmask.js";
import "./agentspeed.js";
import "./agentsuffix.js";
import "./agentwindow.js";
import "./desktopsessions.js";
import "./hermesrows.js";
import "./kimisub.js";
import "./menucap.js";
import "./ompadvisor.js";
window.agentRows = true;
