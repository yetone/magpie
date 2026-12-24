// Package presence tells whether somebody is at the computer, from what
// the desktop knows of its keyboard, mouse and touch screen. It learns that
// they were touched and nothing of what was typed.
//
// A Wayland desktop with ext-idle-notify-v1 (niri, Hyprland, sway, KDE,
// COSMIC) says it over its own socket, GNOME through Mutter's IdleMonitor
// on the session bus. Anywhere else Watch is an error.
package presence

import (
	"context"
	"errors"
	"time"
)

// answerWithin is how long a desktop gets to answer each question.
const answerWithin = 5 * time.Second

// Watch sends true once nobody has touched the computer for after, and
// false at the first touch: the first one after Watch began as well, since
// it can't know what came before. The channel is closed when the desktop
// ends, no longer tells, or ctx does.
func Watch(ctx context.Context, after time.Duration) (<-chan bool, error) {
	told, wayland := watchWayland(ctx, after)
	if wayland == nil {
		return told, nil
	}
	told, mutter := watchMutter(ctx, after)
	if mutter == nil {
		return told, nil
	}
	return nil, errors.Join(wayland, mutter)
}

// tell sends one answer, or gives up with ctx.
func tell(ctx context.Context, to chan<- bool, away bool) bool {
	select {
	case to <- away:
		return true
	case <-ctx.Done():
		return false
	}
}
