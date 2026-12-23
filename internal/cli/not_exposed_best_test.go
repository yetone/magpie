package cli

import (
	"fmt"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// Best in family serves the first 48 families' newest (#9871), so what it
// leaves out is an older one of its family, or a family past the 48th:
// `magpie provider show` says both, not only the first.
func TestNotExposedBestInFamilyPastTheFirst(t *testing.T) {
	cliHome(t)
	const chat = "https://fam.example.invalid/v1"
	if err := provider.Save(provider.Provider{ID: "fam", Name: "Fam", Key: "sk-x", Chat: chat, BestInFamily: true}); err != nil {
		t.Fatal(err)
	}
	list := func(n int) {
		t.Helper()
		ms := []catalog.Model{{ID: "glm-5.4"}, {ID: "glm-5.3"}}
		for i := range n {
			ms = append(ms, catalog.Model{ID: fmt.Sprintf("fam%c%c-1", 'a'+i/26, 'a'+i%26)})
		}
		if err := catalog.SaveLive("fam", chat, ms); err != nil {
			t.Fatal(err)
		}
	}
	find := func() provider.Provider {
		t.Helper()
		p, err := provider.Find("fam")
		if err != nil {
			t.Fatal(err)
		}
		return *p
	}

	list(5)
	if ids, why := notExposed(find()); fmt.Sprint(ids) != "[glm-5.3]" || why != "best in family: an older one of its family" {
		t.Errorf("6 families: %v (%s)", ids, why)
	}
	list(29) // 30 families, as OpenCode Go had on 12-22: none past the first 48
	if ids, why := notExposed(find()); fmt.Sprint(ids) != "[glm-5.3]" || why != "best in family: an older one of its family" {
		t.Errorf("30 families: %v (%s)", ids, why)
	}
	list(49) // 50 families: fambv-1 and fambw-1 are past the first 48
	if ids, why := notExposed(find()); fmt.Sprint(ids) != "[glm-5.3 fambv-1 fambw-1]" || why != "best in family: an older one of its family, or past the first 48" {
		t.Errorf("50 families: %v (%s)", ids, why)
	}
}

// On Amazon Bedrock Opus 5.5 is served beside Opus 5.6, which AWS refuses
// until the account's data retention mode is changed (#11158), so neither
// is told as left out.
func TestNotExposedBestInFamilyOnBedrock(t *testing.T) {
	cliHome(t)
	p, err := provider.FromPreset("bedrock")
	if err != nil {
		t.Fatal(err)
	}
	p.Key, p.BestInFamily = "k", true
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	q, err := provider.Find(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	ids, why := notExposed(*q)
	if why != "best in family: an older one of its family" || !slices.Contains(ids, "global.anthropic.claude-opus-5") {
		t.Errorf("%v (%s)", ids, why)
	}
	for _, id := range []string{"global.anthropic.claude-opus-5-5", "global.anthropic.claude-opus-5-6"} {
		if slices.Contains(ids, id) {
			t.Errorf("%s is told as not exposed: %v", id, ids)
		}
	}
}
