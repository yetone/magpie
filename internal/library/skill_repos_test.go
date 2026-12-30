package library

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// fakeRepoSearch answers GitHub's repository search with answer, and
// counts what is asked.
func fakeRepoSearch(t *testing.T, answer http.HandlerFunc) *atomic.Int32 {
	t.Helper()
	asked := new(atomic.Int32)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/search/repositories" {
			http.NotFound(w, r)
			return
		}
		asked.Add(1)
		answer(w, r)
	}))
	t.Cleanup(srv.Close)
	old := githubAPI
	githubAPI = srv.URL
	forget := func() {
		skillRepos.Lock()
		defer skillRepos.Unlock()
		skillRepos.m, skillRepos.until = map[string]skillReposAnswer{}, time.Time{}
	}
	forget()
	t.Cleanup(func() { githubAPI = old; forget() })
	return asked
}

// LockUrLep on X: the market searched skills.sh only. GitHub's repositories
// of agent skills are found too, with their stars, and an app or a course
// that only says "skill" isn't one of them.
func TestSkillReposAreOfAgentSkills(t *testing.T) {
	var q string
	fakeRepoSearch(t, func(w http.ResponseWriter, r *http.Request) {
		q = r.URL.Query().Get("q")
		w.Write([]byte(`{"items":[
			{"full_name":"acme/pdf-skills","name":"pdf-skills","description":"PDF things","stargazers_count":120},
			{"full_name":"acme/tools","name":"tools","description":"Tools","topics":["agent-skills"],"stargazers_count":7},
			{"full_name":"acme/kit","name":"kit","description":"A PDF skill for Claude Code","stargazers_count":3},
			{"full_name":"quiz/pdf-course","name":"pdf-course","description":"Learn the skill of PDF","topics":["skill"],"stargazers_count":9000},
			{"full_name":"acme/old-skills","name":"old-skills","archived":true,"stargazers_count":50}]}`))
	})
	got, err := SkillRepos("  PDF  ")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, r := range got {
		names = append(names, r.Repo)
	}
	if s := strings.Join(names, " "); s != "acme/pdf-skills acme/tools acme/kit" {
		t.Errorf("repositories: %s", s)
	}
	if len(got) > 0 && (got[0].Stars != 120 || got[0].About != "PDF things" || got[0].Icon == "") {
		t.Errorf("the first: %+v", got[0])
	}
	// with a sign-in, GitHub would list the user's private ones too
	if !strings.HasPrefix(q, "pdf skill in:") || !strings.Contains(q, " is:public") {
		t.Errorf("asked for %q", q)
	}
}

// The same words are asked once, however they are typed; an address and a
// single letter aren't searched for at all.
func TestSkillReposAsksOnlyForNewWords(t *testing.T) {
	asked := fakeRepoSearch(t, func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"items":[]}`)) })
	for _, q := range []string{"pdf tools", "PDF  tools", " pdf tools "} {
		if _, err := SkillRepos(q); err != nil {
			t.Fatal(err)
		}
	}
	if n := asked.Load(); n != 1 {
		t.Errorf("asked %d times for the same words", n)
	}
	for _, q := range []string{"", "p", "owner/repo", "https://git.example/team/skills", `C:\work\skills`, "/work/skills", `"" ::`} {
		if got, err := SkillRepos(q); err != nil || len(got) != 0 {
			t.Errorf("%q: %v %v", q, got, err)
		}
	}
	if n := asked.Load(); n != 1 {
		t.Errorf("an address went to GitHub's search: asked %d times", n)
	}
}

// What was typed is words: none of the search's own syntax.
func TestGitHubWords(t *testing.T) {
	for in, want := range map[string]string{
		`pdf`: "pdf", `"pdf tools"`: "pdf tools", `user:acme -pdf`: "user acme pdf",
		`pdf not docx or (x)`: "pdf docx x", `--`: "",
	} {
		if got := githubWords(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// GitHub's search has a limit by the minute: once it says so nothing more
// is asked until it is over, and what was found before is still there.
func TestSkillReposRestsWhenLimited(t *testing.T) {
	var limited atomic.Bool
	asked := fakeRepoSearch(t, func(w http.ResponseWriter, r *http.Request) {
		if limited.Load() {
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.WriteHeader(http.StatusForbidden)
			w.Write([]byte(`{"message":"API rate limit exceeded"}`))
			return
		}
		w.Write([]byte(`{"items":[{"full_name":"acme/pdf-skills","name":"pdf-skills"}]}`))
	})
	if got, err := SkillRepos("pdf"); err != nil || len(got) != 1 {
		t.Fatal(got, err)
	}
	limited.Store(true)
	for _, q := range []string{"docx", "xlsx"} {
		_, err := SkillRepos(q)
		var se *SearchError
		if !errors.As(err, &se) || se.Source != "GitHub" || !errors.Is(se.Err, errSearchLimited) {
			t.Errorf("%s: %v", q, err)
		}
	}
	if n := asked.Load(); n != 2 {
		t.Errorf("asked %d times, want 2: none after the limit", n)
	}
	if got, err := SkillRepos("pdf"); err != nil || len(got) != 1 {
		t.Errorf("found before: %v %v", got, err)
	}
	skillRepos.Lock()
	left := time.Until(skillRepos.until)
	skillRepos.until = time.Now().Add(-time.Second)
	skillRepos.Unlock()
	if left > time.Minute {
		t.Errorf("shut for %s", left)
	}
	limited.Store(false)
	if got, err := SkillRepos("docx"); err != nil || len(got) != 1 {
		t.Errorf("after the limit: %v %v", got, err)
	}
}

// GitHub says when its limit is over on its own clock. A computer whose
// clock is ahead reads that as over already, and is still not to ask again
// at every search; one that reads it as far off waits a minute.
func TestSkillReposRestsOnAnotherClock(t *testing.T) {
	for name, off := range map[string]time.Duration{"ahead": -130 * time.Second, "behind": time.Hour} {
		t.Run(name, func(t *testing.T) {
			asked := fakeRepoSearch(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("X-RateLimit-Remaining", "0")
				w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(time.Now().Add(off).Unix(), 10))
				w.WriteHeader(http.StatusForbidden)
				w.Write([]byte(`{"message":"API rate limit exceeded"}`))
			})
			for _, q := range []string{"pdf", "docx", "xlsx"} {
				if _, err := SkillRepos(q); !errors.Is(err, errSearchLimited) {
					t.Errorf("%s: %v", q, err)
				}
			}
			if n := asked.Load(); n != 1 {
				t.Errorf("asked %d times, want 1", n)
			}
			skillRepos.Lock()
			left := time.Until(skillRepos.until)
			skillRepos.Unlock()
			if left <= 30*time.Second || left > time.Minute {
				t.Errorf("shut for %s, want a minute", left)
			}
		})
	}
}

// An answer that fails is not kept as nothing found.
func TestSkillReposFailureIsAskedAgain(t *testing.T) {
	var down atomic.Bool
	down.Store(true)
	fakeRepoSearch(t, func(w http.ResponseWriter, r *http.Request) {
		if down.Load() {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		w.Write([]byte(`{"items":[{"full_name":"acme/pdf-skills","name":"pdf-skills"}]}`))
	})
	if _, err := SkillRepos("pdf"); err == nil {
		t.Fatal("a 502 is no answer")
	}
	down.Store(false)
	if got, err := SkillRepos("pdf"); err != nil || len(got) != 1 {
		t.Errorf("asked again: %v %v", got, err)
	}
}
