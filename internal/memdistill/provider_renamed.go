package memdistill

import "github.com/yetone/magpie/internal/provider"

// The model picked to read conversations with is named by the id its
// provider has now (#8934), so the picker still shows it picked after
// the provider is renamed or folded into another.
func init() { provider.OnRename(moveProvider) }

func init() { provider.OnModelID(moveModel) }

func init() { provider.OnJobPicks(readerPick) }

// readerPick is the model conversations are read with and memories tidied,
// while either is on, by the switch the Library has it under: a routing
// group picked for it isn't removed, nor its model's provider
// (provider.InUse)
func readerPick() ([]provider.JobPick, error) {
	s, err := Load()
	if err != nil || s.Model == "" || !s.On && !s.Dream {
		return nil, err
	}
	label := "Learn from conversations"
	if !s.On {
		label = "Tidy up every night"
	}
	return []provider.JobPick{{Label: label, In: []string{"Library", "Memory"}, Ref: s.Model}}, nil
}

// moveModel keeps the memory reader on the same model when its listed id
// changes, including a pick written with an agent's magpie/ prefix
func moveModel(from, to string) error {
	s, err := Load()
	if err != nil || provider.MovedModelRef(s.Model, from, to) == s.Model {
		return err
	}
	_, err = change(func(s *State) { s.Model = provider.MovedModelRef(s.Model, from, to) })
	return err
}

func moveProvider(from, to string) error {
	s, err := Load()
	if err != nil || provider.MovedRef(s.Model, from, to, false) == s.Model {
		return err
	}
	_, err = change(func(s *State) { s.Model = provider.MovedRef(s.Model, from, to, false) })
	return err
}
