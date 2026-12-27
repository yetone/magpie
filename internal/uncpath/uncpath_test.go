package uncpath

import (
	"runtime"
	"testing"
)

// A path that would send the user's sign-in to a computer that isn't on
// their network is refused, however it is written; the user's own files,
// drives, WSL and local shares are opened.
func TestRefusal(t *testing.T) {
	for _, p := range []string{
		`\\evil.example\share\a.png`,
		`//evil.example/share/a.png`,
		`/\evil.example\share\a.png`,
		`\\\evil.example\share\a.png`,
		`\\evil.example`,
		`\\evil.example.\share\a.png`,
		`\\EVIL.EXAMPLE@SSL@443\dav\a.png`,
		`\\evil@80\dav\a.png`,
		`\\203.0.113.7\share\a.png`,
		`\\203.0.113.7@80\share\a.png`,
		`\\3405803783\share\a.png`,
		`\\0xcb007107\share\a.png`,
		`\\0313.0.0161.07\share\a.png`,
		`\\2001-db8--1.ipv6-literal.net\share\a.png`,
		`\\evil。example\share\a.png`,
		`\\evil%2eexample\share\a.png`,
		`\\wsl.localhost.evil.example\share\a.png`,
		`\\notcorp.contoso.com.evil.example\share\a.png`,
		`\\evilcorp.contoso.com\share\a.png`,
		`\\.local\share\a.png`,
		`\\?\UNC\evil.example\share\a.png`,
		`\\?\unc\evil.example\share\a.png`,
		`\\.\UNC\evil.example\share\a.png`,
		`//./UNC/evil.example/share/a.png`,
		`\??\UNC\evil.example\share\a.png`,
		`\\.\C:\..\UNC\evil.example\share\a.png`,
		`\\.\C:\.. \UNC\evil.example\share\a.png`,
		`\\.\.\UNC\evil.example\share\a.png`,
		`\\?\GLOBALROOT\Device\Mup\evil.example\share\a.png`,
		`\\.\GLOBALROOT\Device\Mup\evil.example\share\a.png`,
		`\\localhost\..\evil.example\share\a.png`,
		`\\.\pipe\x`,
		`\\.\C:x`,
		`\\?\UNC`,
		`\\.\`,
		`\\`,
	} {
		if refusal(p, "corp.contoso.com", "") == "" {
			t.Errorf("%s: opened", p)
		}
	}
	for _, p := range []string{
		`C:\Users\me\a.png`,
		`Z:\a.png`,
		`c:/Users/me/a.png`,
		`\Users\me\a.png`,
		`/home/me/a.png`,
		`a.png`,
		`..\a.png`,
		``,
		`\\?\C:\Users\me\a.png`,
		`\\.\C:\Users\me\a.png`,
		`\\?\Volume{26a21bda-a627-11d7-9931-806e6f6e6963}\a.png`,
		`\\wsl.localhost\Ubuntu\home\me\a.png`,
		`\\wsl$\Ubuntu\home\me\a.png`,
		`\\?\UNC\wsl.localhost\Ubuntu\home\me\a.png`,
		`\\localhost\c$\a.png`,
		`\\127.0.0.1\c$\a.png`,
		`\\192.168.1.5\share\a.png`,
		`\\NAS\share\a.png`,
		`\\nas-2\share\a.png`,
		`\\张三的电脑\share\a.png`,
		`\\nas.local\share\a.png`,
		`\\nas.home.arpa\share\a.png`,
		`\\files.corp.contoso.com\share\a.png`,
		`\\CORP.CONTOSO.COM\dfs\a.png`,
		`\\homes.example.edu\me\a.png`,
	} {
		if why := refusal(p, "corp.contoso.com", "homes.example.edu"); why != "" {
			t.Errorf("%s: refused: %s", p, why)
		}
	}
	// a computer in no domain has none to be in
	for _, domain := range []string{"", ".", "com"} {
		if refusal(`\\evil.com\share\a.png`, domain, "") == "" {
			t.Errorf("opened with the domain %q", domain)
		}
	}
}

// Only Windows sends a sign-in for a path; //host/share/x is a file of its
// own elsewhere.
func TestRefusalIsWindows(t *testing.T) {
	const p = "//evil.example/share/a.png"
	if got := Refusal(p) != ""; got != (runtime.GOOS == "windows") {
		t.Errorf("refused: %v on %s", got, runtime.GOOS)
	}
	old := GOOS
	t.Cleanup(func() { GOOS = old })
	GOOS = "windows"
	if Refusal(p) == "" {
		t.Error("opened on Windows")
	}
	GOOS = "linux"
	if why := Refusal(p); why != "" {
		t.Errorf("refused on Linux: %s", why)
	}
}

func TestElsewhere(t *testing.T) {
	was := GOOS
	t.Cleanup(func() { GOOS = was })
	GOOS = "windows"
	for _, c := range []struct {
		p    string
		own  string
		want bool
	}{
		{`C:\Users\me\x`, `C:\Users\me`, false},
		{`notes\x.txt`, `C:\Users\me`, false},
		{`\\?\C:\Users\me\x`, `C:\Users\me`, false},
		{`\\evil.example\share\x`, `C:\Users\me`, true},
		{`//nas/share/x`, `C:\Users\me`, true},
		{`\\127.0.0.1\c$\x`, `C:\Users\me`, true},
		{`\\.\pipe\x`, `C:\Users\me`, true},
		{`\\.\pipe\x`, `\\.\pipe`, true},
		{`\\?\GLOBALROOT\Device\Mup\evil.example\x`, `\\evil.example\x`, true},
		{`\\nas\share\x`, `\\NAS\proj`, false},
		{`\\?\UNC\nas\share\x`, `\\nas\proj`, false},
		{`\\nas2\share\x`, `\\nas\proj`, true},
		{`\\wsl$\Ubuntu\home\me\x`, `\\wsl.localhost\Ubuntu\home\me`, false},
		{`\\evil.example\share\x`, ``, true},
	} {
		if got := Elsewhere(c.p, `D:\app`, c.own); got != c.want {
			t.Errorf("Elsewhere(%s, %s) = %v", c.p, c.own, got)
		}
	}
	GOOS = "linux"
	if Elsewhere(`//evil.example/share/x`) {
		t.Error("only Windows opens such a path so")
	}
}

// The addresses are as Edge on Windows 11 parsed them: what it took for the
// host is what its \\host\share would be signed in to.
func TestAddressOnWindows(t *testing.T) {
	t.Setenv("USERDNSDOMAIN", "")
	for _, u := range []string{
		"file://evil.example/share/x.html",
		"FILE://evil.example/share",
		"file:evil.example/share",
		"file:/evil.example/share",
		"file:////evil.example/share",
		"file://///evil.example/share",
		`file:\\evil.example\share`,
		"file:///.//evil.example/share",
		"file:///a/%2E%2e//evil.example/share",
		"file://evil%2eexample/share",
		"file://me@evil.example/share",
		"file://evil.example@80/share",
		"file://./UNC/evil.example/share",
		"file://?/UNC/evil.example/share",
		"file://C:evil.example/share",
		"file://93.184.216.34/share",
		"view-source:file://evil.example/x",
		"View-Source: view-source:file://evil.example/x",
		" \u00a0\ufefffile://evil.example/x",
		"\x01file://evil.example/x",
		"\tfi\tle:/\n/evil.example/share",
	} {
		if AddressOnWindows(u) == "" {
			t.Errorf("%q is opened", u)
		}
	}
	for _, u := range []string{
		"", "evil.example", "https://evil.example/file://evil.example/x", "http://localhost:3000", "about:blank",
		"files.example/a", "view-source:https://evil.example/",
		"file:///C:/Users/me/a.html", "file://C:/a.html", "file:/c|/a.html", "file:C:/a//b.html", "file:///C:",
		"file:///Users/me/a//b.html", "file:///home/me/../you/a.html", "file:///",
		"file://localhost/a.html", "file://nas/share/a.html", "file://nas.local/share", "file://192.168.1.9/share",
	} {
		if why := AddressOnWindows(u); why != "" {
			t.Errorf("%q: %s", u, why)
		}
	}
}
