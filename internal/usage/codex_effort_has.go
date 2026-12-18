package usage

// CodexModelEffortHas reports whether p has an answer CodexModelEffort
// gives without building one first: the kept one, or the last one while
// the next is built behind it (effortBehind). A period's first answer is
// the ledger of all history, and after an update that re-keys the request
// index, its call files are read again whole for it: the Sessions page
// waited minutes for it on a first open (Norethcy on X), so the page asks
// this first, and answers without the effort until it is built.
//
// It lives outside rowSource's and logSource's files: an edit to those
// re-keys every user's request cache, the very wait this saves.
func CodexModelEffortHas(p Period) bool {
	if LogCalls != nil {
		return true // built from the synthetic log at each ask, at once
	}
	codexEffort.Lock()
	defer codexEffort.Unlock()
	e := codexEffort.periods[p]
	return e != nil && e.have && e.root == requestRoot()
}
