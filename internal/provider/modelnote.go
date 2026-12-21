package provider

// A model's own note (lixiaoshuang15 on X): one line the user writes for
// one model of a provider, kept in settings' ModelNotes by "<provider
// id>/<model id>". It is shown only: the gateway puts it first in the
// description Claude Desktop's model menu shows under the model's name
// (desktopModels). No request, prompt or agent file carries it.

import (
	"fmt"
	"strings"

	"github.com/yetone/magpie/internal/settings"
)

// ModelNote is the note the user gave provider pid's model, "" for none.
func ModelNote(pid, model string) string {
	if pid == "" || model == "" {
		return ""
	}
	return heldSettings().ModelNotes[pid+"/"+model]
}

// maxModelNote bounds one model's note, in runes: a line under a name in a
// menu.
const maxModelNote = 160

// SetModelNote gives a provider's model, spelt "provider/model", the note
// text, in place of the one it had; "" takes it away. Its spaces and line
// breaks are made one space each, as it is shown on one line.
func SetModelNote(ref, text string) error {
	_, err := setModelNote(ref, text)
	return err
}

func setModelNote(ref, text string) (bool, error) {
	p, model, err := splitRef(ref)
	if err != nil {
		return false, err
	}
	text = strings.Join(strings.Fields(text), " ")
	if text != "" {
		if !p.serves(model) {
			return false, fmt.Errorf("%s has no model %s (magpie provider %s lists them)", p.ID, model, p.ID)
		}
		if n := len([]rune(text)); n > maxModelNote {
			return false, fmt.Errorf("a model's note is at most %d characters", maxModelNote)
		}
	}
	s := settings.Load()
	key := p.ID + "/" + model
	if s.ModelNotes[key] == text {
		return false, nil
	}
	if text == "" {
		delete(s.ModelNotes, key)
	} else {
		if s.ModelNotes == nil {
			s.ModelNotes = map[string]string{}
		}
		s.ModelNotes[key] = text
	}
	if err := settings.Save(s); err != nil {
		return false, err
	}
	return true, nil
}
