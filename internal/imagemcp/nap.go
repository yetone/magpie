package imagemcp

import (
	"encoding/json"
	"errors"
	"time"
)

// keptMost bounds what a server takes along over a nap: one that would
// take more stays awake.
const keptMost = 64 << 10

// kept is what a server knows that the next message may ask about: who
// the agent is, and what was made by which id.
type kept struct {
	Agent    string    `json:"agent"`
	Roots    bool      `json:"roots,omitempty"`
	Dir      string    `json:"dir,omitempty"`
	NextCall int       `json:"nextCall,omitempty"`
	NextJob  int       `json:"nextJob,omitempty"`
	Jobs     []keptJob `json:"jobs,omitempty"`
}

type keptJob struct {
	ID      string    `json:"id"`
	Tool    string    `json:"tool"`
	Started time.Time `json:"started"`
	Text    string    `json:"text,omitempty"`
	Err     *string   `json:"err,omitempty"`
	Model   string    `json:"model,omitempty"`
}

// Keep is mcpnap.Server's: no call, drawing or report may be under way.
func (s *server) Keep() (string, bool) {
	if s.busy.Load() != 0 {
		return "", false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	k := kept{Agent: s.agent, Roots: s.roots, Dir: s.wd, NextCall: s.nextCall, NextJob: s.nextJob}
	for _, j := range s.jobs {
		kj := keptJob{ID: j.id, Tool: j.tool, Started: j.started, Text: j.text, Model: j.model}
		if j.err != nil {
			said := j.err.Error()
			kj.Err = &said
		}
		k.Jobs = append(k.Jobs, kj)
	}
	b, err := json.Marshal(k)
	return string(b), err == nil && len(b) <= keptMost
}

// Restore is mcpnap.Server's. What it can't read leaves s as it was.
func (s *server) Restore(text string) {
	var k kept
	if json.Unmarshal([]byte(text), &k) != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.agent, s.roots, s.wd, s.nextCall, s.nextJob = k.Agent, k.Roots, k.Dir, k.NextCall, k.NextJob
	s.jobs = make(map[string]*job, len(k.Jobs))
	for _, kj := range k.Jobs {
		j := &job{id: kj.ID, tool: kj.Tool, started: kj.Started, done: make(chan struct{}), text: kj.Text, model: kj.Model}
		if kj.Err != nil {
			j.err = errors.New(*kj.Err)
		}
		close(j.done)
		s.jobs[j.id] = j
	}
}
