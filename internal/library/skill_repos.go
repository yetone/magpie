package library

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/source"
)

// SkillRepo is a repository of agent skills GitHub's search finds: which
// skills it has isn't known until it is read (ProbeSkills).
type SkillRepo struct {
	Repo  string `json:"repo"` // owner/repo
	Stars int    `json:"stars"`
	About string `json:"about,omitempty"`
	Icon  string `json:"icon"`
}

const (
	// skillRepoPage is how many repositories one search reads. Without a
	// token GitHub takes ten searches a minute, so one page is all a
	// search asks for.
	skillRepoPage = 50
	// skillReposFor is how long a search's answer is used again
	skillReposFor = 10 * time.Minute
	// skillReposKept is how many searches' answers are kept
	skillReposKept = 64
)

// skillReposWait is how long the market waits for GitHub's search beside
// skills.sh's; a variable for tests.
var skillReposWait = 8 * time.Second

// errSearchLimited is GitHub taking no more searches for the moment: its
// search has a limit of its own, by the minute.
var errSearchLimited = errors.New("GitHub takes only a few searches a minute; try again in a minute")

type skillReposAnswer struct {
	at    time.Time
	repos []SkillRepo
}

var skillRepos = struct {
	sync.Mutex
	m map[string]skillReposAnswer
	// until is when GitHub takes searches again, after it refused one
	until time.Time
}{m: map[string]skillReposAnswer{}}

// SkillRepos is the repositories of agent skills GitHub's search finds for
// q, in GitHub's own order (LockUrLep on X: the market searched skills.sh
// only). An address isn't searched for: it is read as it is.
func SkillRepos(q string) ([]SkillRepo, error) {
	q = strings.ToLower(strings.Join(strings.Fields(q), " "))
	if len(q) < 2 || !strings.Contains(q, " ") && strings.ContainsAny(q, `/\`) {
		return nil, nil
	}
	now := time.Now()
	skillRepos.Lock()
	had, ok := skillRepos.m[q]
	limited := now.Before(skillRepos.until)
	skillRepos.Unlock()
	if ok && now.Sub(had.at) < skillReposFor {
		return had.repos, nil
	}
	if limited {
		return nil, &SearchError{Source: "GitHub", Err: errSearchLimited}
	}
	words := githubWords(q)
	if words == "" {
		return nil, nil
	}
	repos, err := searchSkillRepos(words)
	if err != nil {
		return nil, &SearchError{Source: "GitHub", Err: err}
	}
	skillRepos.Lock()
	defer skillRepos.Unlock()
	if len(skillRepos.m) >= skillReposKept {
		oldest := ""
		for k, a := range skillRepos.m {
			if oldest == "" || a.at.Before(skillRepos.m[oldest].at) {
				oldest = k
			}
		}
		delete(skillRepos.m, oldest)
	}
	skillRepos.m[q] = skillReposAnswer{at: now, repos: repos}
	return repos, nil
}

func searchSkillRepos(words string) ([]SkillRepo, error) {
	// public ones only: with a sign-in GitHub's search has the user's own
	// private repositories in it too, and this list is of what anyone can add
	req, err := http.NewRequest("GET", githubAPI+"/search/repositories?"+url.Values{
		"q": {words + " skill in:name,description,topics is:public"}, "per_page": {fmt.Sprint(skillRepoPage)},
	}.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "magpie")
	req.Header.Set("Accept", "application/vnd.github+json")
	c := &http.Client{Timeout: skillReposWait}
	resp, token, err := doGitHub(req, func(r *http.Request) (*http.Response, error) { return source.Do(c, r) })
	if err != nil {
		return nil, fmt.Errorf("couldn't reach GitHub: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if e, ok := limitedBy(resp, body, token); ok {
		skillRepos.Lock()
		// a minute is the search limit's own window; no time given, one
		// far off or one already over (GitHub says it on its own clock,
		// and one here two minutes ahead asked it again at every search)
		// is that minute
		now := time.Now()
		skillRepos.until = now.Add(time.Minute)
		if e.Until.After(now) && e.Until.Before(skillRepos.until) {
			skillRepos.until = e.Until
		}
		skillRepos.Unlock()
		return nil, errSearchLimited
	}
	if err != nil {
		return nil, fmt.Errorf("couldn't read GitHub's answer: %w", err)
	}
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("GitHub answered %s", resp.Status)
	}
	var found struct {
		Items []repoHit `json:"items"`
	}
	if err := json.Unmarshal(body, &found); err != nil {
		return nil, fmt.Errorf("couldn't read GitHub's answer: %w", err)
	}
	out := []SkillRepo{}
	for _, r := range found.Items {
		if r.Archived || !repoRe.MatchString(r.FullName) || !r.ofSkills() {
			continue
		}
		owner, _, _ := strings.Cut(r.FullName, "/")
		out = append(out, SkillRepo{Repo: r.FullName, Stars: r.Stars, About: r.Description, Icon: gh(owner)})
	}
	return out, nil
}

// githubWords is q with none of the search's own syntax: a quote, a colon,
// a minus in front of a word or a word like NOT asks for something else
// than what was typed.
func githubWords(q string) string {
	words := strings.FieldsFunc(q, func(r rune) bool { return strings.ContainsRune(` "():/\`, r) })
	for i, w := range words {
		words[i] = strings.TrimLeft(w, "-")
	}
	words = slices.DeleteFunc(words, func(w string) bool { return w == "" || w == "not" || w == "or" || w == "and" })
	return strings.Join(words, " ")
}

type repoHit struct {
	FullName    string   `json:"full_name"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Stars       int      `json:"stargazers_count"`
	Topics      []string `json:"topics"`
	Archived    bool     `json:"archived"`
}

var (
	skillTopicRe = lazyre.New(`(^|-)skills?(-md)?$`)
	skillNameRe  = lazyre.New(`(?i)skills?$`)
	agentWordRe  = lazyre.New(`(?i)\b(agents?|agentic|claude|codex|cursor|opencode|gemini|copilot|openclaw)\b|SKILL\.md`)
)

// ofSkills reports whether a repository "skill" was found in is one of
// agent skills: by a topic such as agent-skills, a name ending in skill or
// skills, or the word beside an agent's. The rest are quizzes, courses and
// apps.
func (r repoHit) ofSkills() bool {
	if slices.ContainsFunc(r.Topics, func(t string) bool { return t != "skill" && t != "skills" && skillTopicRe.MatchString(t) }) ||
		skillNameRe.MatchString(r.Name) {
		return true
	}
	said := r.Name + " " + r.Description
	return strings.Contains(strings.ToLower(said), "skill") && agentWordRe.MatchString(said+" "+strings.Join(r.Topics, " "))
}
