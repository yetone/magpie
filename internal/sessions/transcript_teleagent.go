package sessions

// teleAgentTranscript reads only a session discovered in a current account
// store. Matching both the exact escaped path and the public root id prevents a
// caller from opening an arbitrary database or crossing accounts that happen
// to use the same raw session id.
func teleAgentTranscript(s Session, add func(bool, Part) bool) error {
	storeMu.RLock()
	defer storeMu.RUnlock()
	mu.Lock()
	release := useDBs()
	files := teleAgentFiles()
	mu.Unlock()
	defer func() {
		mu.Lock()
		release()
		mu.Unlock()
	}()
	for _, f := range files {
		if f.path != s.Path || f.key != "teleagent:"+s.ID {
			continue
		}
		return openCodeTranscriptRows(f.m().oc, f.m().sid, add)
	}
	return ErrNoTranscript
}
