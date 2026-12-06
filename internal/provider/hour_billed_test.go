package provider

import (
	"compress/gzip"
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
)

// The Sessions page counts a call's tokens in peak hours apart only for a
// model HourBilled names (#8256): one a vendor bills by the hour that it
// left out would be priced off-peak at every hour again. Every model a
// peakBill lists, and every model of DeepSeek's own API in the catalog
// magpie ships (the API bills every model it serves so), is one; and every
// Peak a bill uses is one catalog.Peaks lists, which is what the page
// counts by.
func TestHourBilledCoversEveryPeakBill(t *testing.T) {
	for _, b := range peakBills {
		if !slices.Contains(catalog.Peaks, b.peak) {
			t.Errorf("peak %q of %v is not in catalog.Peaks", b.peak, b.ids)
		}
		for _, m := range b.models {
			for _, name := range []string{m, "deepseek/" + m, b.ids[0] + "/" + m, m + ":1017"} {
				if !HourBilled(name) {
					t.Errorf("%s, billed by %v's hours, is not HourBilled", name, b.ids)
				}
			}
		}
	}
	f, err := os.Open("../catalog/bundled/api.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	r, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	var all map[string]struct {
		Models map[string]json.RawMessage `json:"models"`
	}
	if err := json.NewDecoder(r).Decode(&all); err != nil {
		t.Fatal(err)
	}
	if len(all[deepSeekCatalog].Models) == 0 {
		t.Fatal("the shipped catalog has no DeepSeek models")
	}
	for m := range all[deepSeekCatalog].Models {
		if !HourBilled(m) || !HourBilled("DeepSeek/"+m) {
			t.Errorf("DeepSeek's own %s is not HourBilled", m)
		}
	}
	// as an agent may write the name: its case is no part of it
	for _, m := range []string{"DeepSeek-V4-Pro", "DEEPSEEK-CHAT", "openrouter/DeepSeek/DeepSeek-R1"} {
		if !HourBilled(m) {
			t.Errorf("%s is not HourBilled", m)
		}
	}
	for _, m := range []string{"claude-sonnet-4-5", "gpt-5.1", "kimi-k2", "glm-4.6", "qwen3-coder", ""} {
		if HourBilled(m) {
			t.Errorf("%q is HourBilled", m)
		}
	}
}
