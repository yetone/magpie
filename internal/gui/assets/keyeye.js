// Show/Hide beside a key's field (#8205): the field turns from password to
// text and back. A saved key read (read) into an empty field is taken out
// again on Hide, unless the user has typed one of their own (typed).
// app.js imports this on the first click, so it weighs nothing on the core.
window.keyEyeClick = async function (key, eye, read, typed) {
  const on = key.type === "password";
  if (on && read && !key.value) {
    try { key.value = await read(); eye.revealed = true; } catch (e) { statusErr(e); return; }
  }
  if (!on && eye.revealed && !typed()) key.value = "";
  if (!on) eye.revealed = false;
  key.type = on ? "text" : "password";
  eye.textContent = t(on ? "Hide" : "Show");
};
