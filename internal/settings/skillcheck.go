package settings

import "github.com/yetone/magpie/internal/filememo"

// SkillCheckOff is whether the user turned the skill check off
// (Settings.SkillCheckOff), read for each check made: only once more
// after settings.json changes. A file that can't be read, with no good
// generation to read instead, is unknown, and an unknown answer checks:
// the check only reads and tags, and a check the user may have wanted
// is not left out on a failed read.
func SkillCheckOff() bool {
	fileMu.RLock()
	defer fileMu.RUnlock()
	off, err := filememo.Read("settings:skill-check-off", Path(), func(b []byte) (bool, error) {
		s, err := parse(b)
		return s.SkillCheckOff, err
	})
	return err == nil && off
}
