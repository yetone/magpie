package provider

import (
	"testing"
	"time"
)

// WithImageLane adds the image row to a read ChatGPT account's card only,
// once, with no share, and none at all while nothing told it: a row that
// always said "Unknown" was noise (Yi_timeL on X).
func TestWithImageLaneOnlyReadCodexCards(t *testing.T) {
	was, heard := ImageRest, ImageHeard
	t.Cleanup(func() { ImageRest, ImageHeard = was, heard })
	ImageRest, ImageHeard = nil, nil
	now := time.Now()
	win := []QuotaWindow{{Name: "5 hours", Used: 100}}
	in := []SubscriptionQuota{
		{Provider: "codex", User: "a@x.com", Windows: win},
		{Provider: "codex", User: "b@x.com", Error: "not signed in"},
		{Provider: "codex", User: "c@x.com", From: "elsewhere", Windows: win},
		{Provider: "claude", User: "d@x.com", Windows: win},
	}
	out := WithImageLane(WithImageLane(in, now), now)
	for i := range in {
		if len(out[i].Windows) != len(in[i].Windows) {
			t.Errorf("card %d got a row with nothing told: %+v", i, out[i].Windows)
		}
	}
	until := now.Add(time.Hour)
	ImageRest = func(agent, user string, _ time.Time) (time.Time, bool) {
		return until, agent == "codex" && user == "a@x.com"
	}
	out = WithImageLane(WithImageLane(in, now), now)
	if len(out[0].Windows) != 2 || out[0].Windows[1].Lane != ImageLane || out[0].Windows[1].Used != 0 || !out[0].Windows[1].Text || !out[0].Windows[1].Aside {
		t.Fatalf("read card = %+v", out[0].Windows)
	}
	if w := out[0].Windows[1]; w.Display != "Used up" || w.ResetsAt == nil || !w.ResetsAt.Equal(until) || w.ResetSecs != 3600 {
		t.Fatalf("row = %+v", w)
	}
	for _, i := range []int{1, 2, 3} {
		if len(out[i].Windows) != len(in[i].Windows) {
			t.Errorf("card %d got a row: %+v", i, out[i].Windows)
		}
	}
	if len(in[0].Windows) != 1 {
		t.Fatalf("the cached card was written to: %+v", in[0].Windows)
	}
}
