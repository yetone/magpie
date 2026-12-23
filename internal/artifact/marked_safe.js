
// What a page renders as Markdown is often someone else's text: a comment, a
// row of the page's db another viewer wrote, a model's answer. As Marked
// comes, that text runs as the page, with what the page was granted: raw
// HTML goes through as it is, a link takes any scheme, and an image's alt
// text can close its own quotes. So every Renderer here, one a page makes
// with new marked.Renderer() too, writes raw HTML as text (a few bare tags
// aside), drops a link or an image whose address could be a script, and
// escapes the alt text. A page that writes its own renderer answers for it.
;(function (root) {
  "use strict";
  var marked = root && root.marked;
  if (!marked || !marked.Renderer || !marked.Tokenizer) return;
  var R = marked.Renderer.prototype, T = marked.Tokenizer.prototype;
  var link = R.link, image = R.image, inlineText = T.inlineText;

  function esc(s) {
    return String(s).replace(/&(?!(?:#\d{1,7}|#x[\da-f]{1,6}|\w+);)/gi, "&amp;")
      .replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;").replace(/'/g, "&#39;");
  }

  // A tag with no attributes can carry nothing.
  var bare = /&lt;(\/?(?:b|br|code|del|details|em|hr|i|ins|kbd|mark|p|s|small|strong|sub|summary|sup|u))\s*\/?&gt;/gi;

  // Is href, as written into an attribute, a web address, one relative to the
  // page, or (for an image) a picture? What comes before the first / ? or #
  // decides: a scheme is there or nowhere. A browser reads entities in it
  // ("javascript&colon;", "java&#115;cript:"), so one there is refused.
  function safe(href, picture) {
    href = String(href == null ? "" : href);
    var head = href.split(/[\/?#]/)[0].replace(/&amp;/gi, "");
    if (/&(\w+;|$)/.test(head)) return false;
    if (head.indexOf(":") < 0) return true;
    if (picture && /^(?:blob:|data:image\/)/i.test(href)) return true;
    return /^(?:https?|mailto|tel):/i.test(head);
  }

  R.html = function (token) {
    return esc(String(token.text).replace(/<!--[\s\S]*?-->/g, "")).replace(bare, "<$1>");
  };
  R.link = function (token) {
    return safe(token.href) ? link.call(this, token) : this.parser.parseInline(token.tokens);
  };
  R.image = function (token) {
    var alt = esc(token.tokens ? this.parser.parseInline(token.tokens, this.parser.textRenderer) : token.text);
    return safe(token.href, true) ? image.call(this, { href: token.href, title: token.title, text: alt }) : alt;
  };
  // Marked leaves text after a raw <pre> or <code> as it is, for the HTML it
  // would have written; here that tag is text itself, or bare.
  T.inlineText = function (src) {
    var token = inlineText.call(this, src);
    if (token) token.escaped = false;
    return token;
  };
})(typeof globalThis !== "undefined" ? globalThis : this);
