package redact

import (
	"encoding/json"
	"strings"
	"testing"
)

// A reply's Set-Cookie went to the vendor as written: curl -i and curl -v
// print the reply's headers, and an agent reads them into its context.
// Only a Cookie or an Authorization header at a line's start was masked,
// so curl -v's > Cookie: and < Set-Cookie:, curl -H 'Cookie: …' in a
// command and {"Set-Cookie": …} in a dump of the headers went as written
// too (eiyuuzaki2333 on X).
func TestSetCookieMasked(t *testing.T) {
	const sid = "8f3kq2m9x7zp1v4c6b0n"
	o := Options{Secrets: true}
	t.Cleanup(Forget)
	for _, c := range []struct{ in, keep string }{
		{"HTTP/1.1 200 OK\r\nSet-Cookie: sessionid=" + sid + "; Path=/; HttpOnly\r\nContent-Type: text/html\r\n", "Set-Cookie: sessionid={{SECRET_"},
		{"< HTTP/2 200\n< set-cookie: __Secure-sid=" + sid + "; Secure; SameSite=Lax\n< content-length: 2\n", "< set-cookie: __Secure-sid={{SECRET_"},
		{"Set-Cookie2: sid=\"" + sid + "\"; Version=1", "Set-Cookie2: sid=\"{{SECRET_"},
		{"> GET / HTTP/1.1\n> Cookie: sid=" + sid + "\n> Accept: */*\n", "> Cookie: {{SECRET_"},
		{"> Authorization: Bearer " + sid, "> Authorization: {{SECRET_"},
		{"Proxy-Authorization: Basic dXNlcjo4ZjNrcTJtOXg3enAxdjRj" + sid, "Proxy-Authorization: {{SECRET_"},
		{"curl -H 'Cookie: sid=" + sid + "' https://shop.example/api", "curl -H 'Cookie: {{SECRET_"},
		{`curl --header "Authorization: Bearer ` + sid + `" https://shop.example/api`, `curl --header "Authorization: {{SECRET_`},
		{`{"Set-Cookie": ["sid=` + sid + `; Path=/"], "Content-Type": "text/html"}`, `{"Set-Cookie": ["sid={{SECRET_`},
		{`{'set-cookie': 'sid=` + sid + `; Path=/; HttpOnly'}`, `{'set-cookie': 'sid={{SECRET_`},
		{`{"cookie": "sid=` + sid + `"}`, `{"cookie": "{{SECRET_`},
	} {
		Forget() // each case on its own: a value masked is known after
		out, _ := Mask(c.in, o)
		if strings.Contains(out, sid) || !strings.Contains(out, c.keep) {
			t.Errorf("%q went as %q", c.in, out)
		}
		if out := Scrub(c.in); strings.Contains(out, sid) {
			t.Errorf("scrubbed: %q went as %q", c.in, out)
		}
	}

	Forget()
	// as a tool's result carries curl -i's output in a request
	result := "HTTP/1.1 302 Found\r\nLocation: /home\r\nSet-Cookie: sessionid=" + sid + "; Path=/; HttpOnly\r\n\r\n"
	body, _ := json.Marshal(map[string]any{"messages": []any{map[string]any{"role": "user", "content": []any{map[string]any{"type": "tool_result", "tool_use_id": "toolu_1", "content": result}}}}})
	out, n := MaskJSON(body, o)
	if n != 1 || strings.Contains(string(out), sid) || !strings.Contains(string(out), `Set-Cookie: sessionid={{SECRET_`) || !strings.Contains(string(out), "Path=/; HttpOnly") {
		t.Errorf("request: %d masked: %s", n, out)
	}

	// a header that holds no secret, a short or placeholder value, and
	// prose about the header go as written
	for _, in := range []string{
		"Set-Cookie: theme=dark; Path=/",
		"Set-Cookie: <name>=<value>; Domain=<domain-value>",
		"Set-Cookie: id=a3fWa; Expires=Wed, 21 Oct 2015 07:28:00 GMT",
		"> Accept: application/json\n< Content-Type: application/json; charset=utf-8",
		"> Cookie: see the docs for how they are kept",
		`curl -H "Accept: application/json" https://shop.example/api`,
		`{"cookies": 3, "set_cookie": true}`,
		"The server answers with a Set-Cookie: header and the browser sends it back.",
	} {
		if out, _ := Mask(in, o); out != in {
			t.Errorf("%q went as %q", in, out)
		}
	}
}
