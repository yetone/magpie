package memdistill

import "github.com/yetone/magpie/internal/provider"

// The model picked to read conversations with is named by the id its
// provider has now (#8934), so the picker still shows it picked after
// the provider is renamed or folded into another.
func init() { provider.OnRename(moveProvider) }

func moveProvider(from, to string) error {
	s, err := Load()
	if err != nil || provider.MovedRef(s.Model, from, to, false) == s.Model {
		return err
	}
	_, err = change(func(s *State) { s.Model = provider.MovedRef(s.Model, from, to, false) })
	return err
}
