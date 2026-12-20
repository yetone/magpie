package provider

import "slices"

// AutoGroupChoices are what the user chose about the groups magpie finds
// on its own, as a backup and sync carry them with the providers
// (huipeng on Discord: a provider synced unlisted lost the auto/* group
// of its own models on the other computer, since "of one" stayed off
// there): found groups off (SetAutoGroups), a model one provider serves
// a group too (SetAutoGroupsOfOne), and the providers kept out of them
// (SetAutoGroupSkip).
type AutoGroupChoices struct {
	Off   bool     `json:"off,omitempty"`
	OfOne bool     `json:"ofOne,omitempty"`
	Skip  []string `json:"skip,omitempty"`
}

// Zero is whether c is magpie's default: found groups on, of two
// providers or more, none kept out.
func (c AutoGroupChoices) Zero() bool { return !c.Off && !c.OfOne && len(c.Skip) == 0 }

// StoredAutoGroupChoices are the choices as saved; as with Stored, a file
// that can't be read is an error.
func StoredAutoGroupChoices() (AutoGroupChoices, error) {
	f, err := read()
	return AutoGroupChoices{Off: f.NoAutoGroups, OfOne: f.AutoGroupsOfOne, Skip: slices.Clone(f.AutoGroupSkip)}, err
}

// MirrorAutoGroupChoices makes the choices here the ones another computer
// has, as a restore or sync brings them. A provider kept on this computer
// (OnThisDevice), which the other never names, stays kept out of the
// found groups when it is here. The groups the user made, and the records
// of those removed, come with the providers' part as they are; only what
// magpie finds follows these.
func MirrorAutoGroupChoices(c AutoGroupChoices) error {
	f, err := read()
	if err != nil {
		return err
	}
	skip := []string{}
	for _, id := range c.Skip {
		if id != "" && !slices.Contains(skip, id) {
			skip = append(skip, id)
		}
	}
	for _, id := range f.AutoGroupSkip {
		if slices.Contains(skip, id) {
			continue
		}
		if i := slices.IndexFunc(f.Providers, func(p Provider) bool { return p.ID == id }); i >= 0 && f.Providers[i].OnThisDevice() {
			skip = append(skip, id)
		}
	}
	if len(skip) == 0 {
		skip = nil
	}
	if f.NoAutoGroups == c.Off && f.AutoGroupsOfOne == c.OfOne && slices.Equal(skip, f.AutoGroupSkip) {
		return nil
	}
	f.NoAutoGroups, f.AutoGroupsOfOne, f.AutoGroupSkip = c.Off, c.OfOne, skip
	return store(f)
}
