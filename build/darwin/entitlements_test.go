package darwin

import (
	"encoding/xml"
	"errors"
	"io"
	"os"
	"path"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/skydive"
)

// plistDict reads a plist file's top-level dict: each key and its value,
// a bool as "true"/"false" and anything else as its text.
func plistDict(t *testing.T, name string) map[string]string {
	t.Helper()
	f, err := os.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	d := xml.NewDecoder(f)
	d.Strict = false
	out := map[string]string{}
	depth, key := 0, ""
	for {
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			return out
		}
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		switch e := tok.(type) {
		case xml.StartElement:
			depth++
			// plist > dict > key or value
			if depth != 3 {
				continue
			}
			switch e.Name.Local {
			case "true", "false":
				out[key] = e.Name.Local
				continue
			}
			var s string
			if err := d.DecodeElement(&s, &e); err != nil && e.Name.Local == "key" {
				t.Fatalf("%s: %v", name, err)
			}
			depth--
			if e.Name.Local == "key" {
				key = s
			} else {
				out[key] = s
			}
		case xml.EndElement:
			depth--
		}
	}
}

// An MCP server, agent or tool magpie starts is magpie's child, so macOS
// asks about its Apple Events on magpie's behalf. Under the hardened
// runtime a signed app sends them only with the apple-events entitlement
// and an NSAppleEventsUsageDescription; without either, every event fails
// with -1743 (errAEEventNotPermitted) and no prompt is shown (ppt-mcp
// driving PowerPoint on v0.1.5326). yetone/magpie-releases signs
// magpie.app with magpie.entitlements.
func TestAppSendsAppleEvents(t *testing.T) {
	ent := plistDict(t, "magpie.entitlements")
	if ent["com.apple.security.automation.apple-events"] != "true" {
		t.Errorf("magpie.entitlements: com.apple.security.automation.apple-events = %q, want true (%v)", ent["com.apple.security.automation.apple-events"], ent)
	}
	info := plistDict(t, "Info.plist")
	if info["CFBundleIdentifier"] != "com.yetone.magpie" {
		t.Fatalf("Info.plist read wrong: CFBundleIdentifier = %q (%v)", info["CFBundleIdentifier"], info)
	}
	if strings.TrimSpace(info["NSAppleEventsUsageDescription"]) == "" {
		t.Errorf("Info.plist has no NSAppleEventsUsageDescription (%v)", info)
	}
}

// Skydive is talked to: under the hardened runtime a signed app gets the
// microphone only with the audio-input entitlement, and one that asks for it
// with no NSMicrophoneUsageDescription is ended by macOS.
func TestAppHearsSkydive(t *testing.T) {
	if ent := plistDict(t, "magpie.entitlements"); ent["com.apple.security.device.audio-input"] != "true" {
		t.Errorf("magpie.entitlements: com.apple.security.device.audio-input = %q, want true (%v)", ent["com.apple.security.device.audio-input"], ent)
	}
	info := plistDict(t, "Info.plist")
	if info["CFBundleIdentifier"] != "com.yetone.magpie" {
		t.Fatalf("Info.plist read wrong: CFBundleIdentifier = %q (%v)", info["CFBundleIdentifier"], info)
	}
	if strings.TrimSpace(info["NSMicrophoneUsageDescription"]) == "" {
		t.Errorf("Info.plist has no NSMicrophoneUsageDescription (%v)", info)
	}
}

// macOS asks to let magpie find devices on the local network when it, or
// a program it starts, first reaches one: a Remote magpie, a model served
// on the network. The ask says why only with an
// NSLocalNetworkUsageDescription (Apple's TN3179), which magpie didn't
// have (dannisun0412, #8280).
func TestAppSaysWhyItUsesTheLocalNetwork(t *testing.T) {
	info := plistDict(t, "Info.plist")
	if info["CFBundleIdentifier"] != "com.yetone.magpie" {
		t.Fatalf("Info.plist read wrong: CFBundleIdentifier = %q (%v)", info["CFBundleIdentifier"], info)
	}
	if strings.TrimSpace(info["NSLocalNetworkUsageDescription"]) == "" {
		t.Errorf("Info.plist has no NSLocalNetworkUsageDescription (%v)", info)
	}
}

// Each entitlement was added on purpose: a new key changes what macOS
// lets magpie, and everything it starts, do.
func TestEntitlementsKnown(t *testing.T) {
	known := map[string]bool{
		"com.apple.security.automation.apple-events": true,
		"com.apple.security.device.audio-input":      true, // Skydive's voice
	}
	for k := range plistDict(t, "magpie.entitlements") {
		if !known[k] {
			t.Errorf("magpie.entitlements has %s: add it to known here, with why", k)
		}
	}
}

// Skydive's engine is an app of its own inside magpie.app, so that macOS
// gives the screen and the keys to it and not to magpie and all magpie
// starts (#11191). It has an identifier of its own, under the hardened
// runtime the microphone alone, and is where magpie looks for it.
func TestSkydiveApp(t *testing.T) {
	info, app := plistDict(t, "skydive/Info.plist"), plistDict(t, "Info.plist")
	if id := info["CFBundleIdentifier"]; id != app["CFBundleIdentifier"]+".skydive" {
		t.Errorf("skydive/Info.plist: CFBundleIdentifier = %q", id)
	}
	want := "Helpers/" + info["CFBundleName"] + ".app/Contents/MacOS/" + info["CFBundleExecutable"]
	if skydive.OwnApp != want {
		t.Errorf("magpie looks for the engine at %q, and it is %q", skydive.OwnApp, want)
	}
	for _, k := range []string{"LSMinimumSystemVersion", "LSUIElement", "NSMicrophoneUsageDescription", "CFBundleVersion", "CFBundleShortVersionString"} {
		if info[k] == "" || info[k] != app[k] {
			t.Errorf("%s is %q for the engine and %q for magpie", k, info[k], app[k])
		}
	}
	ent := plistDict(t, "skydive/skydive.entitlements")
	if ent["com.apple.security.device.audio-input"] != "true" || len(ent) != 1 {
		t.Errorf("the engine is signed with %v, not the microphone alone", ent)
	}

	b, err := os.ReadFile("../../Makefile")
	if err != nil {
		t.Fatal(err)
	}
	made := string(b)
	for _, s := range []string{
		`SKYDIVE  = "magpie.app/Contents/` + strings.TrimSuffix(skydive.OwnApp, "/Contents/MacOS/"+path.Base(skydive.OwnApp)) + `"`,
		"-o $(SKYDIVE)/Contents/MacOS/" + path.Base(skydive.OwnApp) + " ./internal/skydive/app\n",
	} {
		if !strings.Contains(made, s) {
			t.Errorf("the Makefile has no %q: make app puts the engine elsewhere", s)
		}
	}
}
