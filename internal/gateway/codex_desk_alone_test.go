package gateway

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// AI_Pilot_Neo on X: ChatGPT removed from magpie's Providers so that
// magpie would leave the account Codex is signed in to alone, with Codex
// still on magpie for other providers' models. The Codex app's list was
// asked of the ChatGPT backend with that sign-in all the same, every
// hour. Removed or switched off, the backend is asked nothing, by a sync
// or by the gateway's loop, and Codex's own last list stands in for the
// app; added back, it is asked again.
func TestCodexDeskAskedNothingLeftAlone(t *testing.T) {
	for _, how := range []string{"removed", "off"} {
		t.Run(how, func(t *testing.T) {
			codexSignedIn(t)
			codexDeskReset(t)
			if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Anthropic: "http://127.0.0.1:1",
				Models: []string{"claude-opus-5.5"}}); err != nil {
				t.Fatal(err)
			}
			var asks atomic.Int32
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				asks.Add(1)
				io.WriteString(w, `{"models":[{"slug":"gpt-6.2-astra","priority":1,"visibility":"list"}]}`)
			}))
			t.Cleanup(up.Close)
			was := provider.CodexBase
			provider.CodexBase = up.URL + "/backend-api/codex"
			t.Cleanup(func() { provider.CodexBase = was })
			if err := os.WriteFile(catalog.CodexModelsCache(),
				[]byte(`{"etag":"x","models":[{"slug":"gpt-5.5","priority":1,"base_instructions":"You are Codex, based on GPT-5.","visibility":"list"}]}`), 0o644); err != nil {
				t.Fatal(err)
			}
			changes := make(chan struct{}, 8)
			CodexDesktopChanged = func() { changes <- struct{}{} }

			switch how {
			case "removed":
				if err := provider.Delete("codex"); err != nil {
					t.Fatal(err)
				}
			case "off":
				if err := provider.SetOff("codex", true); err != nil {
					t.Fatal(err)
				}
			}
			wasLook := codexDeskLook
			codexDeskLook = 10 * time.Millisecond
			t.Cleanup(func() { codexDeskLook = wasLook })
			ctx, cancel := context.WithCancel(context.Background())
			ended := make(chan struct{})
			go func() { KeepCodexDeskFresh(ctx); close(ended) }()
			t.Cleanup(func() { cancel(); <-ended; codexDeskDrain() })

			b, ok := CodexDesktopCatalog()
			if !ok || !strings.Contains(string(b), `"gpt-5.5"`) || !strings.Contains(string(b), "relay/claude-opus-5.5") {
				t.Fatalf("%s: want Codex's own cached list and magpie's models: %v\n%s", how, ok, b)
			}
			// the loop's looks, a list due all along
			for i := 0; i < 20; i++ {
				time.Sleep(10 * time.Millisecond)
				CodexDesktopCatalog()
			}
			codexDeskDrain()
			if n := asks.Load(); n != 0 {
				t.Fatalf("%s: the ChatGPT backend asked %d times with Codex's sign-in", how, n)
			}

			switch how {
			case "removed":
				if err := provider.ShowAccount("codex"); err != nil {
					t.Fatal(err)
				}
			case "off":
				if err := provider.SetOff("codex", false); err != nil {
					t.Fatal(err)
				}
			}
			CodexDesktopCatalog()
			select {
			case <-changes:
			case <-time.After(30 * time.Second):
				t.Fatalf("%s: back on, never asked (asks %d)", how, asks.Load())
			}
			if b, ok := CodexDesktopCatalog(); !ok || !strings.Contains(string(b), `"gpt-6.2-astra"`) {
				t.Fatalf("%s: back on, the backend's list: %v\n%s", how, ok, b)
			}
		})
	}
}
