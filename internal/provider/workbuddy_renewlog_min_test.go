package provider

import (
	"testing"

	"github.com/yetone/magpie/internal/update"
)

// A WorkBuddy account that signs itself out can only be explained by what its
// renewals said (plugins#2156; mikkkpp and 梦舟 on Discord). The plugin writes
// each renewal into magpie's log from 0.2.86 on, and the movers keep every
// moved user on a version that does.
func TestWorkBuddyMoversSayEachRenewal(t *testing.T) {
	for _, id := range []string{wbCN.id, wbAI.id} {
		if update.Newer("0.2.86", movers[id].min) {
			t.Errorf("the %s mover installs opencode-workbuddy-auth %s; 0.2.86 is the first that writes each renewal into magpie's log", id, movers[id].min)
		}
	}
}
