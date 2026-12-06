package gui

import (
	"errors"
	"net/http"

	"github.com/yetone/magpie/internal/claudemem"
	"github.com/yetone/magpie/internal/memory"
)

// claudeMemView is claude-mem's store as the Memory tab offers it (#8642):
// found, and how many of its memories aren't here yet; or why it couldn't
// be read, which says nothing about how many there are.
type claudeMemView struct {
	Found bool   `json:"found"`
	New   int    `json:"new"`
	Error string `json:"error,omitempty"`
}

// claudeMemories are claude-mem's memories as magpie's, "" path when
// claude-mem keeps none on this computer.
func claudeMemories() (path string, ms []*memory.Memory, ps []*memory.Project, err error) {
	path, err = claudemem.Find()
	if err != nil || path == "" {
		return path, nil, nil, err
	}
	s, err := claudemem.Read(path)
	if err != nil {
		return path, nil, nil, err
	}
	_, known, err := memory.All()
	if err != nil {
		return path, nil, nil, err
	}
	ms, ps = claudemem.Memories(s, known)
	return path, ms, ps, nil
}

func memoryClaudeMemRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/memory/claudemem", func(rw http.ResponseWriter, r *http.Request) {
		path, ms, _, err := claudeMemories()
		if err != nil {
			writeJSON(rw, claudeMemView{Found: true, Error: err.Error()})
			return
		}
		if path == "" {
			writeJSON(rw, claudeMemView{})
			return
		}
		n, err := memory.Importable(ms)
		if err != nil {
			writeJSON(rw, claudeMemView{Found: true, Error: err.Error()})
			return
		}
		writeJSON(rw, claudeMemView{Found: true, New: n})
	})
	// claude-mem's memories that aren't here yet, added To review
	mux.HandleFunc("POST /api/memory/claudemem", func(rw http.ResponseWriter, r *http.Request) {
		path, ms, ps, err := claudeMemories()
		if err == nil && path == "" {
			err = errNoClaudeMem
		}
		if err != nil {
			fail(rw, err)
			return
		}
		n, err := memory.Import(ms, ps)
		if err != nil {
			fail(rw, err)
			return
		}
		v, err := readMemory()
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, struct {
			*memoryView
			Imported int `json:"imported"`
		}{v, n})
	})
}

var errNoClaudeMem = errors.New("claude-mem keeps no memories on this computer")
