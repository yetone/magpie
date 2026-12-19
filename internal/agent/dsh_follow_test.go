package agent

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// dshSavedFetched is a profile's patch list as dsh 0.3.0-rc.4's Models page
// saves it after Fetch available models, the model ticked, Update list and
// Apply on magpie's route (its own bytes, the address made the gateway's):
// the model fetched has no input, which dsh takes as text alone.
func dshSavedFetched(model string) string {
	return "# Your patch layer for this dsh profile, applied after every bundle layer:\n" +
		"# a top-level YAML array of loader patch entries (id-targeted config\n" +
		"# overrides, disables, and insert lists; `!!js` expressions allowed).\n" +
		"- id: llm-pi-ai # magpie\n" +
		"  name: \"@deepseek-ai/dsh-llm-pi-ai\"\n" +
		"  config:\n" +
		"    providers:\n" +
		"      magpie:\n" +
		"        displayName: Magpie\n" +
		"        apiKeyEnv: " + dshKeyRef + "\n" +
		"        api: openai-completions\n" +
		"        baseURL: " + gatewayV1() + "\n" +
		"        models:\n" +
		"          - id: " + model + "\n" +
		"            name: deepseek-v4.1-flash-1214 · Volcengine Ark\n" +
		"            contextWindow: 1048576\n" +
		"            maxTokens: 384000\n" +
		"        streamIdleTimeoutMs: 600000\n" +
		"        defaultMaxTokens: 384000\n" +
		"- id: agent-default-model # magpie\n" +
		"  config:\n" +
		"    provider: magpie\n" +
		"    model: \"" + model + "\"\n"
}

// dshTakesImages reports whether the patch list s lists model on magpie's
// route as taking images.
func dshTakesImages(s, model string) bool {
	_, entry, ok := strings.Cut(s, "- id: "+model+"\n")
	if !ok {
		return false
	}
	if i := strings.Index(entry, "- id: "); i >= 0 {
		entry = entry[:i]
	}
	return strings.Contains(entry, "image")
}

// POM_JUMPING on X: dsh said 当前模型不支持图片 for deepseek-v4.1-flash-1214,
// a model magpie has taking images. dsh's Models page saves magpie's route
// with the models it fetched, and dsh reads no input types from a model
// listing, so a model fetched there is text-only until magpie writes its
// route again: every 30 seconds, and an image sent before that was refused.
// A save of dsh's has magpie's route written again at once.
func TestDshImagesBackAtOnceAfterDshSaves(t *testing.T) {
	_, dir, web := dshHandHome(t)
	was := provider.Described
	provider.Described = func() bool { return false }
	t.Cleanup(func() { provider.Described = was })
	const model = "volcengine/deepseek-v4.1-flash-1214"
	if err := provider.Save(provider.Provider{ID: "volcengine", Name: "Volcengine Ark", Chat: "https://ark.cn-beijing.volces.com/api/v3", Key: "k", Models: []string{"deepseek-v4.1-flash-1214"}}); err != nil {
		t.Fatal(err)
	}
	on := true
	if err := provider.SetModelImage(model, &on); err != nil {
		t.Fatal(err)
	}
	record("dsh", "model", magpieID+"/"+model)
	dshKeyFixture(dir)
	saved := dshSavedFetched(model)
	if err := os.WriteFile(web, []byte(saved), 0o644); err != nil {
		t.Fatal(err)
	}
	if dshTakesImages(saved, model) {
		t.Fatal("dsh's save takes images: the fixture is not dsh's")
	}
	// magpie's route, as a round writes it, takes images
	dshWiredOnce()
	if b, _ := os.ReadFile(web); !dshTakesImages(string(b), model) {
		t.Fatalf("magpie's route has the model text-only:\n%s", b)
	}

	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	t.Cleanup(func() { stop(); <-done })
	// a round an hour apart: only a save of dsh's seen at once has the
	// route written again inside the test
	go func() { defer close(done); keepDshWired(ctx, time.Hour) }()
	// dsh saves while the route is magpie's, twice: the loop's first
	// round, done as it starts, may write the first back, and only a save
	// seen at once writes the second. A save made before the loop follows
	// the file is told to nobody, so one still text-only a second on is
	// made again.
	deadline := time.Now().Add(10 * time.Second)
	for save := 1; save <= 2; save++ {
		var at time.Time
		for {
			back := func() bool {
				dshWrites.Lock()
				defer dshWrites.Unlock()
				b, _ := os.ReadFile(web)
				if !at.IsZero() && dshTakesImages(string(b), model) {
					return true
				}
				if at.IsZero() || time.Since(at) > time.Second {
					if err := os.WriteFile(web, []byte(saved), 0o644); err != nil {
						t.Fatal(err)
					}
					at = time.Now()
				}
				return false
			}()
			if back {
				break
			}
			if time.Now().After(deadline) {
				b, _ := os.ReadFile(web)
				t.Fatalf("dsh's save %d left the model text-only past 10s, with magpie's next round an hour away:\n%s", save, b)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	b, _ := os.ReadFile(web)
	if !strings.Contains(string(b), "provider: magpie\n    model: \""+model+"\"") && !strings.Contains(string(b), "provider: magpie\n    model: "+model+"\n") {
		t.Fatalf("the model the session starts on is not the user's still:\n%s", b)
	}
}
