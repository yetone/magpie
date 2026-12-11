package sessions

import (
	"context"
	"reflect"
	"strconv"
	"testing"
	"time"
)

// cryingLiu on X: 30 newer Codex sessions and one older Claude Code
// session all say 数据库连接, and the Codex page's Other agents showed
// nothing: the search cut every agent's hits at the limit, and the page
// left out Codex's only then. SearchSaid's not leaves an agent's sessions
// out before the limit counts.
func TestSearchSaidLeavesOutNotBeforeTheLimit(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	var list []saidSession
	for i := 1; i <= 30; i++ {
		id := "x" + strconv.Itoa(i)
		list = append(list, saidFile(t, dir, "codex", id, now.Add(-time.Duration(i)*time.Minute),
			`{"type":"session_meta","payload":{"id":"`+id+`"}}`,
			cxSaid("user", "数据库连接超时了，看一下")))
	}
	list = append(list, saidFile(t, dir, "claude", "c1", now.Add(-24*time.Hour),
		`{"type":"user","message":{"role":"user","content":"数据库连接池怎么配"},"uuid":"u1"}`))
	x := saidTestIndex(t, func() []saidSession { return list })
	ctx := context.Background()
	needle := NeedleOf("数据库连接")

	// every agent's: the 30 newer Codex sessions fill the limit
	f, err := x.searchPick(ctx, needle, saidPick{}, 30)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Hits) != 30 || f.Hits[29].Session.Agent != "codex" || !f.Cut {
		t.Fatalf("every agent's: %v (cut %v)", saidAgents(f), f.Cut)
	}
	// but Codex's: the Claude Code session, the limit not reached
	f, err = x.searchPick(ctx, needle, saidPick{not: "codex"}, 30)
	if err != nil {
		t.Fatal(err)
	}
	if got := saidAgents(f); !reflect.DeepEqual(got, []string{"claude:c1"}) || f.Cut {
		t.Fatalf("but codex's: %v (cut %v)", got, f.Cut)
	}
	// but Claude Code's: the Codex sessions, newest first, to the limit
	f, _ = x.searchPick(ctx, needle, saidPick{not: "claude"}, 20)
	if len(f.Hits) != 20 || f.Hits[0].Session.ID != "x1" || f.Hits[19].Session.ID != "x20" || !f.Cut {
		t.Fatalf("but claude's: %v (cut %v)", saidAgents(f), f.Cut)
	}
	// one agent's, and not another's: the agent's
	f, _ = x.searchPick(ctx, needle, saidPick{agent: "claude", not: "codex"}, 30)
	if got := saidAgents(f); !reflect.DeepEqual(got, []string{"claude:c1"}) {
		t.Fatalf("claude's but codex's: %v", got)
	}
}
