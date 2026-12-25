package netproxy

import (
	"reflect"
	"testing"
	"time"
)

const plistHead = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
`

// The dictionary macOS gives a program that asks reads as `scutil --proxy`
// printing the same one does.
func TestProxiesAsScutilPrintsThem(t *testing.T) {
	for name, c := range map[string]struct{ plist, printed string }{
		"every kind": {`<dict>
	<key>ExceptionsList</key>
	<array>
		<string>*.local</string>
		<string>169.254/16</string>
		<string>a&amp;b.example</string>
	</array>
	<key>ExcludeSimpleHostnames</key>
	<integer>1</integer>
	<key>FTPPassive</key>
	<integer>1</integer>
	<key>HTTPEnable</key>
	<integer>1</integer>
	<key>HTTPPort</key>
	<integer>7890</integer>
	<key>HTTPProxy</key>
	<string>127.0.0.1</string>
	<key>HTTPSEnable</key>
	<integer>1</integer>
	<key>HTTPSPort</key>
	<integer>7891</integer>
	<key>HTTPSProxy</key>
	<string>proxy.example</string>
	<key>SOCKSEnable</key>
	<integer>1</integer>
	<key>SOCKSPort</key>
	<integer>7892</integer>
	<key>SOCKSProxy</key>
	<string>127.0.0.1</string>
	<key>SupplementalMatchDomains</key>
	<array>
		<string>corp.example</string>
	</array>
	<key>__SCOPED__</key>
	<dict>
		<key>en0</key>
		<dict>
			<key>ExceptionsList</key>
			<array>
				<string>scoped.example</string>
			</array>
			<key>HTTPEnable</key>
			<integer>1</integer>
			<key>HTTPPort</key>
			<integer>1</integer>
			<key>HTTPProxy</key>
			<string>scoped.example</string>
		</dict>
	</dict>
</dict>
`, `<dictionary> {
  ExceptionsList : <array> {
    0 : *.local
    1 : 169.254/16
    2 : a&b.example
  }
  ExcludeSimpleHostnames : 1
  FTPPassive : 1
  HTTPEnable : 1
  HTTPPort : 7890
  HTTPProxy : 127.0.0.1
  HTTPSEnable : 1
  HTTPSPort : 7891
  HTTPSProxy : proxy.example
  SOCKSEnable : 1
  SOCKSPort : 7892
  SOCKSProxy : 127.0.0.1
  SupplementalMatchDomains : <array> {
    0 : corp.example
  }
}
`},
		"SOCKS alone, HTTP turned off": {`<dict>
	<key>HTTPEnable</key>
	<integer>0</integer>
	<key>HTTPPort</key>
	<integer>7890</integer>
	<key>HTTPProxy</key>
	<string>127.0.0.1</string>
	<key>SOCKSEnable</key>
	<integer>1</integer>
	<key>SOCKSPort</key>
	<integer>7892</integer>
	<key>SOCKSProxy</key>
	<string>::1</string>
</dict>
`, `<dictionary> {
  HTTPEnable : 0
  HTTPPort : 7890
  HTTPProxy : 127.0.0.1
  SOCKSEnable : 1
  SOCKSPort : 7892
  SOCKSProxy : ::1
}
`},
		"a script to choose by": {`<dict>
	<key>ProxyAutoConfigEnable</key>
	<integer>1</integer>
	<key>ProxyAutoConfigURLString</key>
	<string>http://wpad.example/wpad.dat</string>
</dict>
`, `<dictionary> {
  ProxyAutoConfigEnable : 1
  ProxyAutoConfigURLString : http://wpad.example/wpad.dat
}
`},
		"none set":     {"<dict>\n\t<key>FTPPassive</key>\n\t<integer>1</integer>\n</dict>\n", "<dictionary> {\n  FTPPassive : 1\n}\n"},
		"an empty one": {"<dict/>\n", "<dictionary> {\n}\n"},
	} {
		got, ok := parseProxies([]byte(plistHead + c.plist + "</plist>\n"))
		if want := parseScutil(c.printed); !ok || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %+v, %v\nscutil's print says: %+v", name, got, ok, want)
		}
	}
	// one is told from the other, so the comparison above says something
	if p := parseScutil("HTTPEnable : 1\nHTTPPort : 7890\nHTTPProxy : 127.0.0.1\n"); reflect.DeepEqual(p, Proxy{}) {
		t.Fatal("parseScutil read no proxy")
	}
}

// Settings that can't be read are a failed read, not a computer without a
// proxy.
func TestProxiesCutShortAreNoAnswer(t *testing.T) {
	for _, plist := range []string{"", "not a list", plistHead, plistHead + "<dict><key>HTTPEnable</key><integer>1</integer>",
		plistHead + "<dict><key>HTTPEnable</key><integer>1</dict></plist>"} {
		if p, ok := parseProxies([]byte(plist)); ok {
			t.Errorf("%q was read as %+v", plist, p)
		}
	}
}

// A system that doesn't answer is asked once: every read while it hasn't is
// a failed one, and none starts another. Once it does, it is asked again.
func TestStuckProxyReadIsOneRead(t *testing.T) {
	starts, answer := make(chan struct{}, 8), make(chan struct{})
	read := func() ([]byte, bool) {
		starts <- struct{}{}
		<-answer
		return []byte("late"), true
	}
	for range 3 {
		if out, ok := askOnce(read, 20*time.Millisecond); ok {
			t.Fatalf("a read with no answer came to %q", out)
		}
	}
	<-starts
	if n := len(starts); n > 0 {
		t.Fatalf("%d more reads were started while one had no answer", n)
	}
	close(answer)
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
		asking.Lock()
		under := asking.a != nil
		asking.Unlock()
		if !under {
			break
		}
		if time.Now().After(end) {
			t.Fatal("the read that ended is still waited on")
		}
	}
	if out, ok := askOnce(func() ([]byte, bool) { return []byte("now"), true }, time.Minute); !ok || string(out) != "now" {
		t.Fatalf("the next read: %q, %v", out, ok)
	}
	if out, ok := askOnce(func() ([]byte, bool) { return nil, false }, time.Minute); ok {
		t.Fatalf("a read that failed came to %q", out)
	}
}
