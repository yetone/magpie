package plugin

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// A plugin reports its models' loads through input.magpie.load (axelburks
// on Discord: an in-house vendor's busy models queue requests), when it
// likes, from its own timer: magpie keeps each, a percent from 0 up, past
// 100 for a vendor that queues (axelburks again: 200% happens), capped at
// LoadMost,
// matched by id whatever its case, and a null clears one. What isn't a
// number is dropped, and a call that isn't a provider and a map throws.
func TestPluginReportsModelLoad(t *testing.T) {
	sandbox(t)
	ForgetLoads()
	t.Cleanup(ForgetLoads)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	dir := filepath.Join(t.TempDir(), "loadco")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	src := `export default async (input) => {
  let threw = 0
  for (const bad of [[5, {}], ["loadco", null], ["loadco", [1]], ["", {}]]) {
    try { input.magpie.load(...bad) } catch (e) { if (e instanceof TypeError) threw++ }
  }
  const n = input.magpie.load("loadco", { Big: 87.5, small: 0, over: 250, huge: 1e9, under: -3, word: "busy", nan: NaN, inf: Infinity, threw })
  input.magpie.load("loadco", { taken: n })
  setTimeout(() => input.magpie.load("loadco", { small: null, later: 12 }), 50)
  return {}
}
`
	if err := os.WriteFile(filepath.Join(dir, "index.js"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Add(ctx, filepath.Join(dir, "index.js")); err != nil {
		t.Fatal(err)
	}
	if ls, err := Plugins(ctx); err != nil || len(ls) != 1 || ls[0].Error != "" {
		t.Fatalf("Plugins = %+v, %v", ls, err)
	}
	// the timer's call comes last: once it is in, so is everything before it
	for {
		if _, _, ok := ModelLoad("loadco", "later", time.Now()); ok {
			break
		}
		if ctx.Err() != nil {
			t.Fatal("the plugin's loads never arrived")
		}
		time.Sleep(10 * time.Millisecond)
	}
	now := time.Now()
	for model, want := range map[string]float64{"big": 87.5, "BIG": 87.5, "over": 250, "huge": LoadMost, "under": 0, "threw": 4, "taken": 6, "later": 12} {
		if got, _, ok := ModelLoad("loadco", model, now); !ok || got != want {
			t.Errorf("ModelLoad(%s) = %v, %v; want %v", model, got, ok, want)
		}
	}
	for _, model := range []string{"small", "word", "nan", "inf", "nobody"} {
		if got, _, ok := ModelLoad("loadco", model, now); ok {
			t.Errorf("ModelLoad(%s) = %v, want unknown", model, got)
		}
	}
	if _, _, ok := ModelLoad("other", "big", now); ok {
		t.Error("another provider's model has loadco's load")
	}
}

// A load counts for LoadFresh from the call that reported it, then is
// unknown, never taken for idle; a model@size has its model's load.
func TestModelLoadGoesStale(t *testing.T) {
	ForgetLoads()
	t.Cleanup(ForgetLoads)
	at := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	noteLoads("p", "", map[string]float64{"m": 80, "n": 10}, at)
	noteLoads("p", "", map[string]float64{"n": 20}, at.Add(4*time.Minute))
	if got, _, ok := ModelLoad("p", "m@256k", at.Add(LoadFresh)); !ok || got != 80 {
		t.Fatalf("m@256k at LoadFresh = %v, %v", got, ok)
	}
	later := at.Add(LoadFresh + time.Second)
	if got, _, ok := ModelLoad("p", "m", later); ok {
		t.Fatalf("m past LoadFresh = %v, want unknown", got)
	}
	if got, _, ok := ModelLoad("p", "n", later); !ok || got != 20 {
		t.Fatalf("n, reported again = %v, %v", got, ok)
	}
	noteLoads("p", "", map[string]float64{"n": -1}, later)
	if _, _, ok := ModelLoad("p", "n", later); ok {
		t.Fatal("a cleared load is still known")
	}
}

// An account's loads are its own (Axel Burks on Discord: one plugin
// provider's accounts differ in plan, permissions and pool, and one
// account's report overwrote another's): two accounts report the same
// model and each keeps its figure, an account that reported nothing goes
// by the provider's, and the provider's own figure is untouched by either.
// An account of another provider is not this one's to report.
func TestAccountLoadsKeptApart(t *testing.T) {
	ForgetLoads()
	t.Cleanup(ForgetLoads)
	now := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	noteLoads("p", "", map[string]float64{"m": 50}, now)
	noteLoads("p", "p", map[string]float64{"m": 90}, now)
	noteLoads("p", "p#2", map[string]float64{"M": 10}, now.Add(time.Second))
	noteLoads("p", "q#2", map[string]float64{"m": 70}, now)
	for _, c := range []struct {
		account string
		want    float64
	}{{"p", 90}, {"p#2", 10}, {"p#3", 50}, {"", 50}} {
		if got, _, ok := AccountLoad("p", c.account, "m@1m", now.Add(time.Second)); !ok || got != c.want {
			t.Errorf("AccountLoad(p, %q, m@1m) = %v, %v; want %v", c.account, got, ok, c.want)
		}
	}
	if got, _, ok := ModelLoad("p", "m", now); !ok || got != 50 {
		t.Errorf("ModelLoad(p, m) = %v, %v; want the provider's 50", got, ok)
	}
	if _, _, ok := AccountLoad("q", "q#2", "m", now); ok {
		t.Error("q#2's load, reported under p, counts for q")
	}
	if got := LoadedModels(now.Add(time.Second))["p"]; len(got) != 1 || got[0] != "m" {
		t.Errorf("LoadedModels[p] = %v, want [m]", got)
	}
	// an account past LoadFresh goes by the provider's figure again
	noteLoads("p", "", map[string]float64{"m": 40}, now.Add(LoadFresh))
	if got, _, ok := AccountLoad("p", "p#2", "m", now.Add(LoadFresh+2*time.Second)); !ok || got != 40 {
		t.Errorf("a stale account's load = %v, %v; want the provider's 40", got, ok)
	}
}

// A plugin naming a new account every call keeps at most loadAccounts of
// them; one whose loads went stale makes room.
func TestAccountLoadsCapped(t *testing.T) {
	ForgetLoads()
	t.Cleanup(ForgetLoads)
	now := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	for i := range loadAccounts + 5 {
		noteLoads("p", "p#"+strconv.Itoa(i), map[string]float64{"m": 1}, now)
	}
	if _, _, ok := AccountLoad("p", "p#"+strconv.Itoa(loadAccounts+1), "m", now); ok {
		t.Fatal("an account past the cap kept a load")
	}
	noteLoads("p", "p#new", map[string]float64{"m": 3}, now.Add(LoadFresh+time.Second))
	if got, _, ok := AccountLoad("p", "p#new", "m", now.Add(LoadFresh+time.Second)); !ok || got != 3 {
		t.Fatalf("an account after the others went stale = %v, %v", got, ok)
	}
}

// magpie.load's {account} files the loads under that account, as
// magpie.account names it; one of another provider, or not a string,
// throws, and a load with none is the provider's, as before.
func TestPluginReportsAccountLoad(t *testing.T) {
	sandbox(t)
	ForgetLoads()
	t.Cleanup(ForgetLoads)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	dir := filepath.Join(t.TempDir(), "acctco")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	src := `export default async (input) => {
  let threw = 0
  for (const bad of [{ account: "other#2" }, { account: 5 }, { account: "x".repeat(300) }, [1], "acctco"]) {
    try { input.magpie.load("acctco", { m: 1 }, bad) } catch (e) { if (e instanceof TypeError) threw++ }
  }
  input.magpie.load("acctco", { m: 30, threw })
  input.magpie.load("acctco", { m: 80 }, { account: "acctco#2" })
  setTimeout(() => input.magpie.load("acctco", { m: 5, done: 1 }, { account: "acctco" }), 50)
  return {}
}
`
	if err := os.WriteFile(filepath.Join(dir, "index.js"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Add(ctx, filepath.Join(dir, "index.js")); err != nil {
		t.Fatal(err)
	}
	if ls, err := Plugins(ctx); err != nil || len(ls) != 1 || ls[0].Error != "" {
		t.Fatalf("Plugins = %+v, %v", ls, err)
	}
	for {
		if _, _, ok := AccountLoad("acctco", "acctco", "done", time.Now()); ok {
			if _, _, ok := ModelLoad("acctco", "done", time.Now()); !ok {
				break
			}
			t.Fatal("an account's load counts for the provider as a whole")
		}
		if ctx.Err() != nil {
			t.Fatal("the plugin's loads never arrived")
		}
		time.Sleep(10 * time.Millisecond)
	}
	now := time.Now()
	for _, c := range []struct {
		account, model string
		want           float64
	}{{"", "m", 30}, {"", "threw", 5}, {"acctco#2", "m", 80}, {"acctco", "m", 5}, {"acctco#3", "m", 30}} {
		if got, _, ok := AccountLoad("acctco", c.account, c.model, now); !ok || got != c.want {
			t.Errorf("AccountLoad(%q, %s) = %v, %v; want %v", c.account, c.model, got, ok, c.want)
		}
	}
	if _, _, ok := AccountLoad("other", "other#2", "m", now); ok {
		t.Error("another provider's account took a load")
	}
}
