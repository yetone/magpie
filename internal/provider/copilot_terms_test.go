package provider

import (
	"context"
	"testing"
	"time"
)

// A request looks up whether its model's terms wait while another, whose
// terms were just accepted, takes a model out of the same account's. Read
// outside the lock, Go ends the process with "concurrent map read and map
// write", and every request in flight with it.
func TestCopilotTermsReadWhileAccepted(t *testing.T) {
	app := copilotApp{Token: "gho_terms"}
	copilotTermsMu.Lock()
	was := copilotTerms
	copilotTerms = map[string]map[string]bool{app.Token: {"waits": true}}
	copilotTermsMu.Unlock()
	t.Cleanup(func() {
		copilotTermsMu.Lock()
		copilotTerms = was
		copilotTermsMu.Unlock()
	})

	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
			}
			// as copilotAccept does after Copilot said yes
			copilotTermsMu.Lock()
			copilotTerms[app.Token]["waits"] = true
			delete(copilotTerms[app.Token], "waits")
			copilotTermsMu.Unlock()
		}
	}()
	// a model with no terms to accept: nothing is asked of Copilot
	for end := time.Now().Add(300 * time.Millisecond); time.Now().Before(end); {
		for range 1000 {
			copilotAccept(context.Background(), app, copilotSession{}, "enabled")
		}
	}
	close(stop)
	<-done
}
