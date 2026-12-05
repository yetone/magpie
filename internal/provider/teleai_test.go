package provider

import (
	"slices"
	"testing"
)

// TeleAI (qtwaiter on X) is a vendor preset: China Telecom's 星辰MaaS, its
// own Xing and TeleChat models at api-maas.teleai.com.cn, chat completions,
// Responses and Anthropic messages at one /v1 address as its docs give them,
// no list to ask (no doc names one), so the three models the docs name, and
// an entry another app has there is the preset.
func TestTeleAIPreset(t *testing.T) {
	p, err := FromPreset("teleai")
	if err != nil {
		t.Fatal(err)
	}
	if p.Chat != "https://api-maas.teleai.com.cn/v1" || p.Responses != "https://api-maas.teleai.com.cn/v1" || p.Anthropic != "https://api-maas.teleai.com.cn" {
		t.Fatalf("endpoints: %q %q %q", p.Chat, p.Responses, p.Anthropic)
	}
	if p.Name != "TeleAI" || p.Icon != "teleai-color" || p.KeysURL != "https://console.teleai.com.cn/model-service-web/system-management/api-key" {
		t.Fatalf("preset: %+v", p)
	}
	pr := Preset("teleai")
	if pr == nil || pr.Kind != KindVendor || pr.Hosts || pr.NoKey || !pr.NoList {
		t.Fatalf("%+v", pr)
	}
	// ids as the docs write them: the vendor matches them case-sensitively
	if want := []string{"Xing4.0-29B-A4B", "TeleChat3-438B-A24B", "Xing4.1-Preview"}; !slices.Equal(pr.Models, want) {
		t.Fatalf("models %v, want %v", pr.Models, want)
	}
	for _, e := range []endpoints{{chat: "https://api-maas.teleai.com.cn/v1/"}, {anthropic: "https://api-maas.teleai.com.cn"}, {responses: "https://api-maas.teleai.com.cn/v1"}} {
		im, why := imported("星辰", "k", e, nil)
		if why != "" || im.Preset != "teleai" || im.Icon != "teleai-color" {
			t.Fatalf("imported %+v: %q %+v", e, why, im)
		}
	}
}
