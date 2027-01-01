package sessions

import (
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/dirent"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

// pageOf is the management page of agent with the rows of from to to.
func pageOf(agent string, from, to int) (rows []Managed, n, conversations int) {
	v := Manage(ManageAsk{
		Pick: func([]AgentCount) string { return agent },
		Page: func(r ManagedRows) []int {
			n, conversations = r.Len(), r.Conversations()
			var at []int
			for i := min(from, n); i < min(to, n); i++ {
				at = append(at, i)
			}
			return at
		},
	})
	return v.Sessions, n, conversations
}

// TestManagePageIsPartOfTheList: a page's rows are the whole list's, each
// with what its subagents spent, copies and branches, wherever the page
// begins and ends: forks, threads other threads spawned, orphans and files
// removed among them.
func TestManagePageIsPartOfTheList(t *testing.T) {
	summed, copied, branched := 0, 0, 0
	for seed := range uint64(3) {
		claude, codex := setup(t)
		w := &statsWorld{t: t, r: rand.New(rand.NewPCG(seed, 541)), claude: claude, codex: codex, now: time.Now().Add(-time.Minute)}
		for range 70 {
			w.change()
		}
		for _, agent := range []string{"claude", "codex"} {
			all := ListAgent(agent)
			if len(all) < 8 {
				t.Fatalf("seed %d: only %d %s sessions", seed, len(all), agent)
			}
			for i := range all {
				if all[i].Whole != nil {
					summed++
				}
				if len(all[i].Copies) > 0 {
					copied++
				}
				if all[i].BranchOf != "" {
					branched++
				}
				if i > 0 && all[i].Last.After(all[i-1].Last) {
					t.Fatalf("seed %d %s: row %d is newer than the one before it", seed, agent, i)
				}
			}
			want := CountConversations(len(all), func(i int) *Session { return &all[i].Session })
			for range 6 {
				from := w.r.IntN(len(all))
				to := from + 1 + w.r.IntN(5)
				rows, n, conversations := pageOf(agent, from, to)
				if n != len(all) || conversations != want {
					t.Fatalf("seed %d %s: %d rows, %d conversations, the list has %d and %d", seed, agent, n, conversations, len(all), want)
				}
				if part := all[from:min(to, len(all))]; !reflect.DeepEqual(rows, part) {
					t.Fatalf("seed %d %s: rows %d to %d\n%+v\nthe list's\n%+v", seed, agent, from, to, rows, part)
				}
			}
		}
	}
	if summed == 0 || copied+branched == 0 {
		t.Fatalf("%d rows with subagents, %d with copies, %d branches: the lists show nothing of them", summed, copied, branched)
	}
}

// TestManageOrder: a Claude Code session is as recent as the last of its
// files, a subagent's among them, and one that says no time as recent as
// its file; those of one time come by id. The page and the list say the
// same.
func TestManageOrder(t *testing.T) {
	claude, _ := setup(t)
	dir := filepath.Join(claude, "projects", "-late")
	turn := func(path, id, at string, side bool) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		body := fmt.Sprintf(`{"type":"user","uuid":"u-%[1]s-%[3]t","sessionId":%[1]q,"isSidechain":%[3]t,"timestamp":%[2]q,"cwd":"/work","message":{"role":"user","content":"hi"}}
{"type":"assistant","uuid":"a-%[1]s-%[3]t","parentUuid":"u-%[1]s-%[3]t","sessionId":%[1]q,"isSidechain":%[3]t,"timestamp":%[2]q,"cwd":"/work","requestId":"r-%[1]s-%[3]t","message":{"id":"m-%[1]s-%[3]t","role":"assistant","model":"claude-sonnet-4-5","content":[{"type":"text","text":"ok"}],"usage":{"input_tokens":10,"output_tokens":5}}}
`, id, at, side)
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	const a, b = "aaaaaaaa-0000-4000-8000-000000000001", "bbbbbbbb-0000-4000-8000-000000000002"
	turn(filepath.Join(dir, a+".jsonl"), a, "2036-01-02T01:00:00Z", false)
	turn(filepath.Join(dir, a, "subagents", "agent-1.jsonl"), a, "2036-01-02T03:00:00Z", true)
	turn(filepath.Join(dir, b+".jsonl"), b, "2036-01-02T02:00:00Z", false)
	// two more of b's time, the later id read first
	const c, d, untimed = "cccccccc-0000-4000-8000-000000000003", "dddddddd-0000-4000-8000-000000000004", "eeeeeeee-0000-4000-8000-000000000005"
	turn(filepath.Join(claude, "projects", "-early", d+".jsonl"), d, "2036-01-02T02:00:00Z", false)
	turn(filepath.Join(claude, "projects", "-mid", c+".jsonl"), c, "2036-01-02T02:00:00Z", false)
	file := filepath.Join(dir, untimed+".jsonl")
	turn(file, untimed, "", false)
	if at := time.Date(2036, 1, 2, 2, 30, 0, 0, time.UTC); os.Chtimes(file, at, at) != nil {
		t.Fatal("no time set")
	}
	var ids []string
	for i, s := range ListAgent("claude") {
		if ids = append(ids, s.ID); i == 4 {
			break
		}
	}
	rows, _, _ := pageOf("claude", 0, 5)
	var got []string
	for _, r := range rows {
		got = append(got, r.ID)
	}
	if want := []string{a, untimed, b, c, d}; !slices.Equal(got, want) || !slices.Equal(ids, want) {
		t.Fatalf("the page begins with %v, the list with %v; want %v", got, ids, want)
	}
	if at := time.Date(2036, 1, 2, 3, 0, 0, 0, time.UTC); !rows[0].Last.Equal(at) {
		t.Fatalf("last active %s, its subagent was at %s", rows[0].Last, at)
	}
}

// TestGroupFiles: files grouped are byKey's groups, each in the order
// sortSessionFiles gives, and a session of one file is no copy of it.
func TestGroupFiles(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 541))
	var files []file
	for i := range 400 {
		key := fmt.Sprintf("claude:%d", r.IntN(200))
		files = append(files, file{key: key, path: fmt.Sprintf("/p/%03d.jsonl", r.IntN(1000)*400+i), agent: "claude", main: r.IntN(2) == 0})
	}
	was := slices.Clone(files)
	g := groupFiles(files)
	want := byKey(files, nil)
	if len(g.lists) != len(want) {
		t.Fatalf("%d sessions, want %d", len(g.lists), len(want))
	}
	one := 0
	for key, fs := range want {
		sortSessionFiles(fs)
		got := g.of(key)
		if !reflect.DeepEqual(got, fs) {
			t.Fatalf("%s: %+v, want %+v", key, got, fs)
		}
		if len(got) == 1 {
			one++
			if i := slices.IndexFunc(files, func(f file) bool { return f.path == got[0].path }); &files[i] != &got[0] {
				t.Fatalf("%s: a copy of its one file", key)
			}
		}
	}
	if one == 0 || one == len(want) {
		t.Fatalf("%d of %d sessions of one file", one, len(want))
	}
	if !reflect.DeepEqual(files, was) {
		t.Fatal("the files were moved")
	}
	if g.of("claude:none") != nil {
		t.Fatal("files for a session there is none of")
	}
}

// manyThreads writes n Codex threads of one turn, and gives their folder.
func manyThreads(t *testing.T, codex string, n int) string {
	dir := filepath.Join(codex, "sessions", "2026", "09", "21")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for i := range n {
		id := fmt.Sprintf("%08x-0000-4000-8000-%012x", i+1, i+1)
		at := time.Date(2026, 9, 21, 1, 0, i, 0, time.UTC).Format(time.RFC3339)
		body := fmt.Sprintf(`{"timestamp":%q,"type":"session_meta","payload":{"id":%q,"timestamp":%q,"cwd":"/work"}}
{"timestamp":%q,"type":"turn_context","payload":{"model":"gpt-5","cwd":"/work"}}
{"timestamp":%q,"type":"event_msg","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":10,"output_tokens":5,"total_tokens":15},"total_token_usage":{"input_tokens":10,"output_tokens":5,"total_tokens":15}}}}
`, at, id, at, at, at)
		if err := os.WriteFile(filepath.Join(dir, "rollout-2026-09-21T01-00-00-"+id+".jsonl"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// TestManageMakesOnlyThePageWhole: a page of five of a thousand sessions
// costs a page of five, not every session priced, titled and its program
// looked for (~190 MB an open with ~11k Codex threads).
func TestManageMakesOnlyThePageWhole(t *testing.T) {
	_, codex := setup(t)
	manyThreads(t, codex, 1000)
	if rows, n, _ := pageOf("codex", 0, 5); len(rows) != 5 || n != 1001 {
		t.Fatalf("%d rows of %d", len(rows), n)
	}
	// the least of several: what runs beside them allocates too, more of it
	// on a busy machine
	least := func(f func()) float64 {
		n := math.Inf(1)
		for range 8 {
			n = min(n, testenv.AllocsPerRun(1, f))
		}
		return n
	}
	// Finding the files is every open's, whatever it shows, and where a
	// folder's files are asked after one by one (Linux) it is most of what a
	// page of 5 costs. It is left out of both.
	files := least(func() {
		storeMu.RLock()
		defer storeMu.RUnlock()
		mu.Lock()
		defer mu.Unlock()
		defer useDBs()()
		allFiles()
	})
	five := least(func() { pageOf("codex", 0, 5) }) - files
	every := least(func() { pageOf("codex", 0, 2000) }) - files
	t.Logf("beside %.0f objects for the files, %.0f for 5 rows, %.0f for 1001", files, five, every)
	if raceOn {
		return
	}
	if five*4 > every {
		t.Fatalf("%.0f objects for 5 rows of 1001, %.0f for all of them", five, every)
	}
}

// TestManageRowsSayHowToGoOn: a row of the page has the command that resumes
// it and says that its transcript can be read, as the rows of the list do.
func TestManageRowsSayHowToGoOn(t *testing.T) {
	setup(t)
	for _, agent := range []string{"claude", "codex"} {
		rows, _, _ := pageOf(agent, 0, 5)
		if len(rows) == 0 {
			t.Fatalf("no %s session on the page", agent)
		}
		for _, r := range rows {
			if r.Resume == "" || !r.Transcript {
				t.Errorf("%s %s: resumed by %q, transcript %v", agent, r.ID, r.Resume, r.Transcript)
			}
		}
	}
}

// TestManageCountsUnderTheAlias: a model the user counts under another name
// (`magpie model alias`) is that name on the page: in a session's own models
// and in what a subagent left off the page spent.
func TestManageCountsUnderTheAlias(t *testing.T) {
	_, codex := setup(t)
	if _, err := provider.SetUsageAlias("gpt-5.4", "my-codex"); err != nil {
		t.Fatal(err)
	}
	const lead, kid = "019d186b-a100-7aaa-8bbb-cccdddeeef01", "019d186b-a100-7aaa-8bbb-cccdddeeef02"
	at := time.Date(2036, 1, 2, 12, 0, 0, 0, time.UTC)
	wholeRollout(t, codex, at, lead, `"cli"`, "", 100, 0, 10)
	wholeRollout(t, codex, at.Add(-time.Minute), kid, fmt.Sprintf(`{"subagent":{"thread_spawn":{"parent_thread_id":%q,"depth":1}}}`, lead), "", 30, 0, 5)
	rows, _, _ := pageOf("codex", 0, 1)
	if len(rows) != 1 || rows[0].ID != lead || rows[0].Whole == nil {
		t.Fatalf("the page is %+v, not the lead with its subagent's share", rows)
	}
	for whose, ms := range map[string][]Model{"its own": rows[0].Models, "the whole's": rows[0].Whole.Models} {
		if len(ms) != 1 || ms[0].Model != "my-codex" {
			t.Errorf("%s models are %+v, want my-codex alone", whose, ms)
		}
	}
	if in := rows[0].Whole.Models[0].Input; in != 130 {
		t.Errorf("the whole took in %d, want 130", in)
	}
}

// TestOrphanSubagents: a subagent whose parent is gone is out, and one under
// it too, however the threads are ordered; a thread that names itself, and
// two that name each other, stay.
func TestOrphanSubagents(t *testing.T) {
	type thread struct{ id, parent string }
	for _, c := range []struct {
		name string
		in   []thread
		out  []string
	}{
		{"none is a subagent", []thread{{"a", ""}, {"b", ""}}, nil},
		{"the parent is there", []thread{{"b", "a"}, {"a", ""}}, nil},
		{"the parent is gone", []thread{{"b", "a"}, {"c", ""}}, []string{"b"}},
		{"and so is all under it", []thread{{"d", "c"}, {"c", "b"}, {"b", "a"}, {"e", ""}}, []string{"b", "c", "d"}},
		{"one names itself", []thread{{"a", "a"}, {"b", "a"}}, nil},
		{"two name each other", []thread{{"a", "b"}, {"b", "a"}}, nil},
	} {
		gone := orphanSubagents(len(c.in), func(i int) (string, string) { return c.in[i].id, c.in[i].parent })
		var out []string
		for i := range gone {
			if gone[i] {
				out = append(out, c.in[i].id)
			}
		}
		slices.Sort(out)
		if !slices.Equal(out, c.out) {
			t.Errorf("%s: %v are out, want %v", c.name, out, c.out)
		}
	}
}

// TestTopsStayApart: a subagent is part of the thread of its own agent and
// WSL distro that it names, not of one elsewhere with the same id.
func TestTopsStayApart(t *testing.T) {
	in := []struct {
		at     sessionAt
		parent string
	}{
		{sessionAt{"codex", "", "a"}, ""},
		{sessionAt{"codex", "Ubuntu", "a"}, ""},
		{sessionAt{"codex", "Ubuntu", "b"}, "a"},
		{sessionAt{"codex", "", "c"}, "a"},
		{sessionAt{"codex", "", "d"}, "c"},
		{sessionAt{"codex", "Debian", "e"}, "a"},
		{sessionAt{"codex", "", "f"}, "f"},
		{sessionAt{"codex", "", "g"}, "f"},
	}
	got := tops(len(in), func(i int) (sessionAt, string) { return in[i].at, in[i].parent })
	if want := []int{0, 1, 1, 0, 0, 5, 6, 6}; !slices.Equal(got, want) {
		t.Fatalf("tops %v, want %v", got, want)
	}
}

// TestRemovedAndAddedTogether: a file removed as another is added leaves as
// many files as there were, and the parse of the one removed goes all the
// same (holdsCache).
func TestRemovedAndAddedTogether(t *testing.T) {
	_, codex := setup(t)
	dir := manyThreads(t, codex, 3)
	List(All)
	files, err := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	if err != nil || len(files) != 3 {
		t.Fatal(files, err)
	}
	mu.Lock()
	had := cache[files[0]] != nil
	mu.Unlock()
	if !had {
		t.Fatalf("%s was not read", files[0])
	}
	body, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(files[0]); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "rollout-2026-09-21T02-00-00-0000ffff-0000-4000-8000-00000000ffff.jsonl"), body, 0o644); err != nil {
		t.Fatal(err)
	}
	List(All)
	mu.Lock()
	defer mu.Unlock()
	if cache[files[0]] != nil {
		t.Fatalf("%s is gone and its parse kept", files[0])
	}
}

// TestCopiesJudgedOncePerChange: what a list's copies and branches are is
// judged once while its files stand, and again when one of them changes.
func TestCopiesJudgedOncePerChange(t *testing.T) {
	claude, codex := setup(t)
	w := &statsWorld{t: t, r: rand.New(rand.NewPCG(1, 541)), claude: claude, codex: codex, now: time.Now().Add(-time.Minute)}
	for range 60 {
		w.change()
	}
	ListAgent("claude")
	judged := func() (copies, branches map[string]string) {
		all := allFiles()
		refresh(all, all)
		return ccFamily(all)
	}
	mu.Lock()
	defer mu.Unlock()
	c1, b1 := judged()
	if len(c1)+len(b1) == 0 {
		t.Fatal("no copy or branch among them")
	}
	c2, b2 := judged()
	if reflect.ValueOf(c1).Pointer() != reflect.ValueOf(c2).Pointer() || reflect.ValueOf(b1).Pointer() != reflect.ValueOf(b2).Pointer() {
		t.Fatal("judged again with no file changed")
	}
	for i := range 40 {
		mu.Unlock()
		w.change()
		mu.Lock()
		c, b := judged()
		wantC, wantB := ccFamilyJudged(allFiles())
		if len(c)+len(wantC) > 0 && !reflect.DeepEqual(c, wantC) || len(b)+len(wantB) > 0 && !reflect.DeepEqual(b, wantB) {
			t.Fatalf("change %d: copies %v branches %v\njudged again %v %v", i, c, b, wantC, wantB)
		}
	}
	// a file written again at the size it had may hold another conversation
	if _, b1 = judged(); len(b1) == 0 {
		t.Fatal("no branch left among them")
	}
	for _, f := range allFiles() {
		if f.main && f.agent == "claude" {
			if at := f.mod.Time().Add(time.Second); os.Chtimes(f.path, at, at) != nil {
				t.Fatal("no time set")
			}
			dirent.Changed(filepath.Dir(f.path))
		}
	}
	if _, b2 = judged(); reflect.ValueOf(b1).Pointer() == reflect.ValueOf(b2).Pointer() {
		t.Fatal("not judged again though its files were written again")
	}
}
