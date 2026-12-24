package awake

import (
	"context"
	"log"
	"sync"
	"time"
)

// awayAfter is how long nobody has touched the computer before the sleep it
// is put to is taken for its own doing rather than somebody's choice. A
// desktop's timer to sleep shorter than this isn't held off; a longer one
// here would let more of them by.
var awayAfter = 2 * time.Minute

// watchAgain is how long until a desktop that couldn't tell who is there is
// asked again: it may start after magpie, or have been restarted.
var watchAgain = time.Minute

var sayCantTell sync.Once

// whileAway holds what take takes while nobody is at the computer, as told
// by watch, and lets go of it at the first touch: a Linux inhibitor against
// sleep also refuses the power key and a menu's Sleep, and logind can't
// tell those from a desktop's timer (akic404 on Discord: with sleep held
// off, niri's power key did nothing).
//
// It starts with the hold, since an agent may begin on a computer nobody
// has touched for an hour, and keeps it where nobody can tell who is there.
func whileAway(take func() (func(), error), watch func(context.Context, time.Duration) (<-chan bool, error)) (func(), error) {
	letGo, err := take()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	ended := make(chan struct{})
	set := func(away bool) {
		if away == (letGo != nil) {
			return
		}
		if !away {
			letGo()
			letGo = nil
			return
		}
		again, err := take()
		if err != nil {
			log.Printf("awake: %v; the computer may sleep", err)
			return
		}
		letGo = again
	}
	go func() {
		defer close(ended)
		defer func() { set(false) }()
		for {
			told, err := watch(ctx, awayAfter)
			if err == nil {
				for away := range told {
					set(away)
				}
			}
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				sayCantTell.Do(func() {
					log.Printf("awake: can't tell whether somebody is at the computer, so choosing Sleep is refused too while agents work: %v", err)
				})
			}
			set(true)
			select {
			case <-ctx.Done():
				return
			case <-time.After(watchAgain):
			}
		}
	}()
	return func() {
		cancel()
		<-ended
	}, nil
}
