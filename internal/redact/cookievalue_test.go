package redact

import "testing"

func TestCookiesInCodeMasked(t *testing.T) {
	goesMasked(t, madeUpOfTwoMakes, []string{
		"headers['Cookie'] = 'sid=%; theme=dark'", `headers: { cookie: "uid=12; sid=%" }`, `req.Header.Set("Cookie", "sid=%")`,
		"document.cookie = 'sid=%'", "document.cookie = 'sid=%; path=/; Secure'", "cookie: 'sid=%;'", "res.setHeader('Set-Cookie', 'sid=%; Path=/; HttpOnly')", "'Set-Cookie' => 'sid=%; Secure'",
		"COOKIE='sid=%'", "BILI_COOKIE=sid=%; uid=12", "export MY_COOKIES=sid=%", "'cookie' => 'sid=%'",
		"curl -b 'sid=%' https://a.internal", `curl --cookie "uid=12; sid=%" https://a.internal`,
		"cookies = {'sid': '%'}", "cookies = {\n    'uid': '1223334',\n    'sid': '%',\n}", "requests.get(u, cookies={'sid': '%'})",
		`cookie_dict = {"uid": "12", "sid": "%"}`, "s.cookies.set('sid', '%')", `context.cookies.add("sid", "%")`,
		".a.internal\tTRUE\t/\tTRUE\t1798761600\tsid\t%", "#HttpOnly_.a.internal\tTRUE\t/x\tFALSE\t0\tsid\t%",
		"     4→.a.internal\tTRUE\t/\tTRUE\t1798761600\tsid\t%",
		`[{"domain": ".a.internal", "httpOnly": true, "name": "sid", "value": "%"}]`, "{\n  \"name\": \"sid\",\n  \"value\": \"%\",\n  \"sameSite\": \"lax\"\n}",
	})
}

func TestCookieWordsGoAsWritten(t *testing.T) {
	goesAsWritten(t, []string{
		"cookie = 'theme=dark; lang=en'", "cookie = 'theme=d1; lang=en; size=12px'", "cookie: 'what the test of it=Zq8vR2mT6wLpX4nB9sKd3fHj'",
		"cookies.set('theme', 'solarizedlight')", "cookies.set('uid', '123456789012')", "cookies.set('next', '/account/orders2')", "cookies.set('greeting', 'hello world 2024')", "cookies.set('sid', '${sessionToken2}')", "document.cookie = 'sid=' + session2", "document.cookie = `sid=${session2.id}; path=/`", "cookieName = 'my-cookie-name-2024'",
		`cookies = {'theme': 'solarized-dark-2'}`, `cookies: {'theme': 'x'}, {'sid': 'Zq8vR2mT6wLpX4nB9sKd3fHj'}`, "curl -b cookies.txt https://a.internal", "curl -b 'cookies-2024-export.txt' https://a.internal",
		`"cookies": {"version": "0.9.1", "integrity": "sha512-TG2hpqe4ELx54QER/S3HQ9SRVnQnGBtKUz5bLQWtYAQ+o6GpgMs6sYUvaiJjVxb+UXwhRhAEP3m7LbsIZ77Hmw=="}`,
		`{"name": "theme", "value": "dark", "sameSite": "lax"}`, `{"name": "size", "value": "Zq8vR2mT6wLpX4nB9sKd3fHj"}, {"sameSite": "lax"}`, `{"httpOnly": true, "value": "${sessionToken2}"}`,
		".a.internal\tTRUE\t/\tTRUE\t0\tsid\t${SESSION_TOKEN}", `{"sameSite": "lax"}, {"name": "size", "value": "1024x768-large"}`,
		"a\tTRUE\tb\tTRUE\t12\tc\tsome words of a table",
	})
}
