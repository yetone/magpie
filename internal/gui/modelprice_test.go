package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

func modelPriceAsk(t *testing.T, mux *http.ServeMux, method, target, body string) (int, modelPriceJSON) {
	t.Helper()
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(method, target, strings.NewReader(body)))
	var out modelPriceJSON
	if w.Code == 200 {
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
	}
	return w.Code, out
}

// The Usage page's Set price… (soilzhu80 on X) prices a model no provider
// lists: it is kept as the model's price from any provider (*/model), the
// key `magpie model price '*/model'` writes and a session's model is
// counted at, and a null price takes it away again.
func TestModelPriceFromAnyProvider(t *testing.T) {
	sandboxHome(t)
	mux := http.NewServeMux()
	modelPriceRoutes(mux)

	code, got := modelPriceAsk(t, mux, "GET", "/api/model-price?model=Agent-Only-9", "")
	if code != 200 || got.Price != nil || got.Model != "Agent-Only-9" {
		t.Fatalf("before: %d %+v", code, got)
	}
	code, got = modelPriceAsk(t, mux, "POST", "/api/model-price", `{"model":"Agent-Only-9","price":{"input":1.5,"output":6,"cache_read":0.15,"cache_write":0}}`)
	if code != 200 || got.Price == nil || got.Price.Input != 1.5 || got.Price.Output != 6 || got.Price.CacheRead != 0.15 {
		t.Fatalf("set: %d %+v", code, got)
	}
	m, ok := settings.Load().ModelPrices["*/agent-only-9"]
	if !ok || m.Input == nil || *m.Input != 1.5 {
		t.Fatalf("not kept under */agent-only-9: %v", settings.Load().ModelPrices)
	}
	if _, got = modelPriceAsk(t, mux, "GET", "/api/model-price?model=agent-only-9", ""); got.Price == nil || got.Price.Output != 6 {
		t.Fatalf("read back: %+v", got)
	}
	// a price no vendor could charge, and no one model, are refused
	for _, body := range []string{`{"model":"agent-only-9","price":{"input":-1,"output":6}}`, `{"model":"*","price":{"input":1,"output":6}}`, `{"model":"*/x","price":{"input":1,"output":6}}`, `{"model":" ","price":null}`} {
		if code, _ := modelPriceAsk(t, mux, "POST", "/api/model-price", body); code != 400 {
			t.Errorf("%s: %d, want 400", body, code)
		}
	}
	if m := settings.Load().ModelPrices["*/agent-only-9"]; m.Input == nil || *m.Input != 1.5 {
		t.Fatalf("a refused price changed the kept one: %+v", m)
	}
	code, got = modelPriceAsk(t, mux, "POST", "/api/model-price", `{"model":"Agent-Only-9","price":null}`)
	if code != 200 || got.Price != nil {
		t.Fatalf("take away: %d %+v", code, got)
	}
	if _, ok := settings.Load().ModelPrices["*/agent-only-9"]; ok {
		t.Fatal("still kept after a null price")
	}
}

// Kelen_Yc on X: a relay's renamed model (gemini-4-neon-cc-format) no list
// prices. The sheet is offered the model it most likely is, can list
// every model a maker prices, and keeps the one picked, so the model is
// counted at that one's price; Restore default takes it away with the
// price.
func TestModelPriceLikeAnother(t *testing.T) {
	sandboxHome(t)
	os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755)
	os.WriteFile(catalog.CachePath(), []byte(`{"google":{"id":"google","models":{
	    "gemini-4-neon":{"id":"gemini-4-neon","name":"Gemini 4 Neon","cost":{"input":3,"output":15}}}}}`), 0o644)
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	mux := http.NewServeMux()
	modelPriceRoutes(mux)

	const target = "/api/model-price?model=gemini-4-neon-cc-format"
	code, got := modelPriceAsk(t, mux, "GET", target, "")
	if code != 200 || got.Maker != nil || got.Like != nil || got.Likely == nil || got.Likely.Model != "gemini-4-neon" || got.Likely.Price == nil || got.Likely.Price.Input != 3 {
		t.Fatalf("before: %d %+v likely %+v", code, got, got.Likely)
	}
	if _, got := modelPriceAsk(t, mux, "GET", "/api/model-price?model=gemini-4-neon", ""); got.Likely != nil {
		t.Errorf("a model with its maker's price was offered another's: %+v", got.Likely)
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/model-price/models", nil))
	var known []likeJSON
	if err := json.Unmarshal(w.Body.Bytes(), &known); err != nil || len(known) != 1 || known[0].Model != "gemini-4-neon" || known[0].Price.Output != 15 {
		t.Fatalf("models: %v %s", err, w.Body)
	}

	if code, _ := modelPriceAsk(t, mux, "POST", "/api/model-price", `{"model":"gemini-4-neon-cc-format","like":"no-such-model-9"}`); code != 400 {
		t.Errorf("priced like an unknown model: %d", code)
	}
	code, got = modelPriceAsk(t, mux, "POST", "/api/model-price", `{"model":"gemini-4-neon-cc-format","like":"gemini-4-neon"}`)
	if code != 200 || got.Like == nil || got.Like.Model != "gemini-4-neon" || got.Like.Price.Input != 3 || got.Likely != nil || got.Price != nil {
		t.Fatalf("link: %d %+v", code, got)
	}
	if pr, ok := provider.EffectivePrice(provider.SessionFileProvider, "gemini-4-neon-cc-format"); !ok || pr.Input != 3 {
		t.Fatalf("not counted at its price: %+v %v", pr, ok)
	}
	// Restore default: no price, no link
	code, got = modelPriceAsk(t, mux, "POST", "/api/model-price", `{"model":"gemini-4-neon-cc-format","price":null}`)
	if code != 200 || got.Like != nil || got.Likely == nil {
		t.Fatalf("restore: %d %+v", code, got)
	}
	if len(settings.Load().ModelSameAs) != 0 {
		t.Fatalf("link kept: %v", settings.Load().ModelSameAs)
	}
}
