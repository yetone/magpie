package redact

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// harFile is a HAR as Chrome's DevTools saves it (Save all as HAR with
// content), cut to one entry.
const harFile = `{
  "log": {
    "version": "1.2",
    "creator": {"name": "WebInspector", "version": "537.36"},
    "entries": [
      {
        "request": {
          "method": "GET",
          "url": "https://shop.example/api/orders?page=2&access_token=q7Rk2mXv9pLw4nBt",
          "httpVersion": "http/2.0",
          "headers": [
            {"name": ":authority", "value": "shop.example"},
            {"name": "accept", "value": "application/json, text/plain, */*"},
            {"name": "authorization", "value": "Bearer tt5Za8wQ3nR7kLmxPq"},
            {"name": "cookie", "value": "sid=8f3kq2m9x7zp1v4c6b0n; theme=dark"},
            {"name": "user-agent", "value": "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36"}
          ],
          "queryString": [
            {"name": "page", "value": "2"},
            {"name": "access_token", "value": "q7Rk2mXv9pLw4nBt"}
          ],
          "cookies": [
            {
              "name": "sid",
              "value": "8f3kq2m9x7zp1v4c6b0n",
              "path": "/",
              "domain": "shop.example",
              "expires": "2027-01-18T09:12:44.000Z",
              "httpOnly": true,
              "secure": true
            },
            {"name": "theme", "value": "dark", "path": "/"},
            {"value": "Zq81mWx4Lp0vN7cB", "name": "csrftoken", "path": "/"}
          ]
        },
        "response": {
          "status": 200,
          "headers": [
            {"name": "content-type", "value": "application/json; charset=utf-8"},
            {"name": "set-cookie", "value": "refresh=Hb7Yt2Kq9Wm4Xr6Pz1; Path=/; HttpOnly"}
          ],
          "cookies": [
            {"name": "refresh", "value": "Hb7Yt2Kq9Wm4Xr6Pz1", "path": "/", "httpOnly": true}
          ],
          "content": {"size": 17, "mimeType": "application/json", "text": "{\"orders\":[]}"}
        }
      }
    ]
  }
}`

// the secrets harFile holds, and what goes as written beside them
var (
	harSecrets = []string{"8f3kq2m9x7zp1v4c6b0n", "Zq81mWx4Lp0vN7cB", "Hb7Yt2Kq9Wm4Xr6Pz1", "tt5Za8wQ3nR7kLmxPq", "q7Rk2mXv9pLw4nBt"}
	harKept    = []string{`"name": "sid"`, `"name": "csrftoken"`, `"value": "dark"`, `"value": "2"`, `"value": "shop.example"`,
		`"value": "application/json, text/plain, */*"`, `"value": "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36"`,
		`"value": "application/json; charset=utf-8"`, `"domain": "shop.example"`, `"expires": "2027-01-18T09:12:44.000Z"`}
)

// A HAR's cookies went to the vendor as written: a cookie's value is a
// bare string after "value", with its name beside it, and only a value
// that looked like a key was masked. Each value in a cookies array is
// masked now, and a headers' or a query's value whose name is a
// secret's, by where it sits (eiyuuzaki2333 on X).
func TestHARCookiesMasked(t *testing.T) {
	t.Cleanup(Forget)
	o := Options{Secrets: true}
	check := func(what, out string, kept []string) {
		t.Helper()
		for _, v := range harSecrets {
			if strings.Contains(out, v) {
				t.Errorf("%s: %s went as written:\n%s", what, v, out)
			}
		}
		for _, k := range kept {
			if !strings.Contains(out, k) {
				t.Errorf("%s: %s is gone:\n%s", what, k, out)
			}
		}
	}

	Forget()
	out, _ := Mask(harFile, o)
	check("the file", out, harKept)
	if !strings.Contains(out, `"value": "{{SECRET_`) {
		t.Errorf("no value masked as a secret:\n%s", out)
	}
	check("scrubbed", Scrub(harFile), harKept)

	// as an agent's Read tool gives it: a line number before each line
	Forget()
	var numbered strings.Builder
	for i, l := range strings.Split(harFile, "\n") {
		fmt.Fprintf(&numbered, "%6d→%s\n", i+1, l)
	}
	out, _ = Mask(numbered.String(), o)
	check("numbered", out, harKept)

	// cut short by a tool's limit, inside the second cookie
	Forget()
	cut := harFile[:strings.Index(harFile, `{"name": "theme"`)] + `{"name": "x", "value": "Pw0rd9Lk3jHq"`
	out, _ = Mask(cut, o)
	if strings.Contains(out, "8f3kq2m9x7zp1v4c6b0n") || strings.Contains(out, "Pw0rd9Lk3jHq") {
		t.Errorf("cut: %s", out)
	}

	// as a request carries it: the file in a tool's result, a JSON string
	// in a JSON body
	Forget()
	body, _ := json.Marshal(map[string]any{"messages": []any{map[string]any{"role": "user", "content": []any{map[string]any{"type": "tool_result", "tool_use_id": "toolu_1", "content": harFile}}}}})
	masked, _ := MaskJSON(body, o)
	var back struct {
		Messages []struct {
			Content []struct {
				Content string `json:"content"`
			} `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(masked, &back); err != nil {
		t.Fatalf("request: %v\n%s", err, masked)
	}
	check("request", back.Messages[0].Content[0].Content, harKept)
	check("archive", string(ScrubJSON(body)), nil)

	// a Playwright storageState.json, a Postman collection's header
	Forget()
	state := `{"cookies":[{"name":"__Host-session","value":"c2Vzc2lvbi0xMjM0NTY3","domain":"app.example","path":"/","expires":-1,"httpOnly":true,"secure":true,"sameSite":"Lax"}],"origins":[]}`
	postman := `{"request":{"method":"GET","header":[{"key":"X-Api-Key","value":"pmk9Xw2Lq7Rt4Vb"},{"key":"Accept-Language","value":"zh-CN,zh;q=0.9"}]}}`
	for _, c := range []struct{ in, secret, kept string }{
		{state, "c2Vzc2lvbi0xMjM0NTY3", `"domain":"app.example"`},
		{postman, "pmk9Xw2Lq7Rt4Vb", `"value":"zh-CN,zh;q=0.9"`},
	} {
		if out, _ := Mask(c.in, o); strings.Contains(out, c.secret) || !strings.Contains(out, c.kept) {
			t.Errorf("%s went as %s", c.in, out)
		}
	}

	// arrays of other things, and code that only looks like one, go as
	// written
	for _, in := range []string{
		`{"headers": ["Content-Type", "Authorization"], "cookies": 3}`,
		`{"cookies": [], "value": "somethingLong1234"}`,
		`{"cookies": [{"name": "theme", "value": "dark"}, {"name": "lang", "value": "zh-CN"}]}`,
		`{"headers": [{"name": "Accept-Language", "value": "zh-CN,zh;q=0.9,en;q=0.8"}]}`,
		`{"queryString": [{"name": "q", "value": "magpie router pricing"}]}`,
		"const headers = [{ name: 'authorization', value: tokenFromEnv }]",
		`{"cookies": [{"name": "sid", "value": "${SESSION_COOKIE_VALUE}"}]}`,
	} {
		Forget()
		if out, _ := Mask(in, o); out != in {
			t.Errorf("%q went as %q", in, out)
		}
	}
}
