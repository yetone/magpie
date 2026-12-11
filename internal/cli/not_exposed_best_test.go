package cli

import (
	"fmt"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// Best in family serves the first 24 families' newest (#9871), so what it
// leaves out is an older one of its family, or a family past the 24th:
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
			ms = append(ms, catalog.Model{ID: fmt.Sprintf("fam%c-1", 'a'+i)})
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
	list(25) // 26 families: famx-1 and famy-1 are past the first 24
	if ids, why := notExposed(find()); fmt.Sprint(ids) != "[glm-5.3 famx-1 famy-1]" || why != "best in family: an older one of its family, or past the first 24" {
		t.Errorf("26 families: %v (%s)", ids, why)
	}
}
