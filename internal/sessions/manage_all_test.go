package sessions

// managed is the management page with every row whole, and native's ids as
// the maps NativeIDs gives.
type managed struct {
	ManageView
	Native map[string]map[string]bool
}

func manageAll(native map[string]bool, pick func([]AgentCount, map[string]map[string]bool) string) managed {
	ids := map[string]map[string]bool{}
	for a := range native {
		ids[a] = map[string]bool{}
	}
	v := Manage(ManageAsk{
		Native: native,
		Keeps:  func(agent, id string) { ids[agent][id] = true },
		Pick:   func(counts []AgentCount) string { return pick(counts, ids) },
	})
	return managed{v, ids}
}
