package uilang

import "golang.org/x/sys/windows"

// System is the user's first display language, the one WebView2 hands
// the page as navigator.language.
func System() string {
	if ls := Systems(); len(ls) > 0 {
		return ls[0]
	}
	return ""
}

// Systems are all of them, the most preferred first.
func Systems() []string {
	ls, err := windows.GetUserPreferredUILanguages(windows.MUI_LANGUAGE_NAME)
	if err != nil {
		return nil
	}
	return ls
}
