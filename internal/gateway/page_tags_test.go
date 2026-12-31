package gateway

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/html"
)

var pageBase = &url.URL{Scheme: "https", Host: "site.example", Path: "/docs/a"}

// openTags is n tags left open, each unlike the others.
func openTags(tag string, n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "<%s a%d>", tag, i)
	}
	return b.String()
}

func pageNodes(t *testing.T, page string) int {
	t.Helper()
	doc, err := pageTree(strings.NewReader(page))
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for range doc.Descendants() {
		n++
	}
	return n
}

// A page of 12 KB made a million elements: each <b> left open is opened
// again in every paragraph after it.
func TestPageTreeGrowsWithThePage(t *testing.T) {
	for _, tag := range []string{"b", "big", "code", "em", "font", "i", "nobr", "s", "small", "strike", "strong", "tt", "u", "a"} {
		page := "<p>" + openTags(tag, 480) + strings.Repeat("<p>x", 2000)
		if got := pageNodes(t, page); got > 10_000 {
			t.Errorf("<%s>: %d bytes of page made %d elements", tag, len(page), got)
		}
	}
	// where the parser and the tokenizer don't read the same: a drawing's
	// <style> is a tag, a <title> in the page is text
	bomb := openTags("b", 480) + strings.Repeat("<p>x", 2000)
	for _, page := range []string{
		"<svg><style><p>" + bomb,
		"<svg><title><p>" + bomb,
		"<svg><foreignObject><style></style><p>" + bomb,
		"<math><style><p>" + bomb,
		"<math><mi><title><p>" + bomb,
		"<math><annotation-xml encoding=text/html><style><p>" + bomb,
		"<noscript><p>" + bomb,
		"<select><style><p>" + bomb,
		"<svg><![CDATA[><p>" + bomb,
		"<table><td><p>" + bomb,
		"<template><p>" + bomb,
		"<p title='" + strings.ReplaceAll(bomb, "'", "") + "'>",
		"<!DOCTYPE html" + html.EscapeString("><p>"+bomb) + ">" + strings.Repeat("<p>x", 2000),
		html.EscapeString("<p>"+bomb) + strings.Repeat("<p>x", 2000),
		"<title>" + html.EscapeString("</title><p>"+bomb) + "</title>" + strings.Repeat("<p>x", 2000),
		"<frameset><noframes><p>" + bomb,
		"<plaintext></plaintext><p>" + bomb,
	} {
		if got := pageNodes(t, page); got > 10_000 {
			t.Errorf("%.40s…: %d bytes of page made %d elements", page, len(page), got)
		}
	}
}

func TestPageTreeReadsSoManyTags(t *testing.T) {
	page := strings.Repeat("<p>x", pageMostTags+5000)
	if got := pageNodes(t, page); got > 2*pageMostTags+10 {
		t.Errorf("%d elements out of %d tags", got, pageMostTags+5000)
	}
	doc, err := pageTree(strings.NewReader("<p>first" + strings.Repeat("<p>x", pageMostTags) + "<p>last"))
	if err != nil {
		t.Fatal(err)
	}
	if got := htmlText(doc, pageBase)[1]; !strings.HasPrefix(got, "first\n") || strings.Contains(got, "last") {
		t.Errorf("text is %.20q … %.20q", got, got[max(len(got)-20, 0):])
	}
}

// What is read of a page is what html.Parse alone gives.
func TestPageTreeReadsWhatThePageSays(t *testing.T) {
	for _, page := range []string{
		`<!DOCTYPE html PUBLIC "-//W3C//DTD HTML 4.01//EN"><html lang=en><head><meta charset=utf-8><title>A &amp; B &lt;b&gt;</title><style>p{}</style><script>if (a<b) document.write("<p>no</p>")</script></head><body class=x><h1>Head <em>line</em></h1><p>One <b>two</b> <a href="../x?a=1&amp;b=2#c">three <i>four</i></a>.</p></body></html>`,
		`<p>unclosed <b>bold <i>both<p>next <font color=red>para<p>last`,
		`<p>&lt;p&gt; &amp;amp; &quot;q&quot; &#39; &nbsp;x &copy; &notanentity; a < b && c > d`,
		"<pre>\n  a <b>b</b>\r\n\tc &lt;d&gt;\n\n</pre><pre><code class=\"go\">x := <span>1</span>\n</code></pre>after",
		`a <code>b</code>, <code hidden>no</code><span hidden>no</span><b aria-hidden=true>no</b><i aria-hidden="false">yes</i> c`,
		`<ul><li>one<li>two <ol><li>a<li>b</ol><li>three</ul><blockquote>said <p>it</blockquote>`,
		`<table><tr><th>h<th>i<tr><td>1<td><b>2</table> after <table><b>stray</b><tr><td>x</table>`,
		`x<svg viewBox="0 0 1 1"><title>Icon</title><style/><path d="M0"/><g><text>no</text></g></svg>y <svg/>z`,
		`<svg><style/></svg><p>after a drawing with a <code>style</code>`,
		`<svg><foreignObject><div>no</div><p>no</p></foreignObject><desc>no</desc></svg>yes`,
		`<svg><path><p>left the drawing</p><svg><g></div>`,
		`<div><svg><g></div><section>after the div</section>`,
		`<a href=x><svg><a><path/></a></svg> linked</a> not`,
		`<noscript><p>no</p></noscript><iframe><p>no</iframe><textarea><p>no</textarea>yes<select><option>no</select>!`,
		`<select><option>no<textarea>no</textarea>yes`,
		`<xmp><b>as it is</b></xmp> <noembed><i>e</i></noembed> text<plaintext><p>rest</p>`,
		`<math><mi>x</mi><annotation encoding="application/x-tex">\frac{a}{b}</annotation></math> m`,
		`<!-- <p>no --><![CDATA[no]]>yes<!---->!<?php no ?> <br/>b<hr>c</p>d</br>e`,
		`<a href=1>x<a href=2>y</a>z<a name=n>plain</a> <a href="javascript:x()">js</a> <a href="#f">frag</a> <a href=3><img src=i alt="pic &quot;1&quot;"></a><a href=4><img></a>`,
		`<p><a href=u>one<p>two<p>three</a> four`,
		`<b/>x<br>y <x-y z=1>w</x-y><div hidden=""><p>no</div><P HIDDEN>no<H2>Yes</H2>`,
		`<frameset><frame></frameset><noframes>n <b>o</b></noframes>`,
		`<template><p>no</p></template><object><p>no</p></object><button>no</button><form>yes<input></form>`,
		"<p>nul\x00 and \xff\xfe<p a\x00b=c>end",
		`<`, ``, `text only`, `<p`, `</`, `<title>open`, `<script>open`, `<svg>open`,
	} {
		want, err := html.Parse(strings.NewReader(page))
		if err != nil {
			t.Fatal(err)
		}
		got, err := pageTree(strings.NewReader(page))
		if err != nil {
			t.Fatal(err)
		}
		if g, w := htmlText(got, pageBase), htmlText(want, pageBase); g != w {
			t.Errorf("%s\n got %q\nwant %q", page, g, w)
		}
	}
}

// A link left open is written in every paragraph after it, and a list's
// indent on each of its lines: the text stops at webFetchRead too.
func TestPageTextIsBounded(t *testing.T) {
	for name, page := range map[string]string{
		"a long link":      "<p><a href=/" + strings.Repeat("u", 100_000) + ">x" + strings.Repeat("<p>x", 500),
		"a list in a list": strings.Repeat("<ul>", 400) + strings.Repeat("<li>x", 20_000),
	} {
		if got := fetchText([]byte(page), "text/html; charset=utf-8", "html", pageBase)[1]; len(got) > webFetchRead {
			t.Errorf("%s: %d bytes of page gave %d of text", name, len(page), len(got))
		} else if !strings.Contains(got, "x") {
			t.Errorf("%s: text is %.60q", name, got)
		}
	}
}

// Every <p> looked through all the line ends before it: this page took
// minutes. It takes well under a second now.
func TestPageOfLineEndsIsReadOnce(t *testing.T) {
	page := "<pre>x" + strings.Repeat("\n", 4<<20) + strings.Repeat("<p>", 150_000)
	done := make(chan string, 1)
	go func() { done <- fetchText([]byte(page), "text/html; charset=utf-8", "html", pageBase)[1] }()
	select {
	case got := <-done:
		if !strings.HasPrefix(got, "```\nx") {
			t.Errorf("text is %.40q", got)
		}
	case <-time.After(40 * time.Second):
		t.Fatal("still reading it after 40s")
	}
}

func TestWebFetchLongTitleAndURL(t *testing.T) {
	fresh(t)
	long := strings.Repeat("a", webFetchURL)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/title":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprintf(w, "<title>%s</title><p>text", strings.Repeat("word ", 100_000))
		case "/long":
			http.Redirect(w, r, "/"+long, http.StatusFound)
		default:
			fmt.Fprint(w, "read")
		}
	}))
	t.Cleanup(srv.Close)
	was := webFetchClient
	webFetchClient = srv.Client()
	t.Cleanup(func() { webFetchClient = was })
	h := lanGuard(New().Handler())
	if got, isErr := fetchText_(t, h, fetchCall(srv.URL+"/title", `,"max_chars":200`)); isErr || !strings.Contains(got, "\nTitle: word word") || !strings.HasSuffix(got, "\n\ntext") || len(got) > 1000 {
		t.Errorf("a long title: %v, %d bytes: %.80q", isErr, len(got), got)
	}
	if got, isErr := fetchText_(t, h, fetchCall(srv.URL+"/long", "")); !isErr || !strings.Contains(got, "redirects to a URL that is too long") || len(got) > 500 {
		t.Errorf("a redirect to a long URL: %v, %d bytes: %.120q", isErr, len(got), got)
	}
	if got, isErr := fetchText_(t, h, fetchCall(srv.URL+"/"+long, "")); !isErr || !strings.Contains(got, "URL is too long") {
		t.Errorf("a long URL: %v, %d bytes: %.120q", isErr, len(got), got)
	}
}
