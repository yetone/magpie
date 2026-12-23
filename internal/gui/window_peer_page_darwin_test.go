//go:build darwin && cgo && !nogui

package gui

import (
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// The app's windows in the real WebKit: a page from elsewhere, in an
// artifact's window or in a frame of the main one, writes to neither the
// app's /api nor Wails' runtime, however it asks. The main window's own page
// does both.
func TestAPageFromElsewhereCannotWriteToTheApp(t *testing.T) {
	out, err := runAppKit(t, 60*time.Second, []string{"MAGPIE_TEST_APP_ADDRESS=1"})
	if err != nil || !strings.Contains(string(out), "app address: done") {
		t.Fatalf("app address: %v\n%s", err, out)
	}
	for _, own := range []string{"app address: wrote main-own", "app address: ran main-own"} {
		if !strings.Contains(string(out), own) {
			t.Errorf("the app's own page is kept out, no %q\n%s", own, out)
		}
	}
	for _, l := range strings.Split(string(out), "\n") {
		if strings.Contains(l, "elsewhere") {
			t.Errorf("a page from elsewhere got through: %s", l)
		}
	}
}

func init() {
	if os.Getenv("MAGPIE_TEST_APP_ADDRESS") != "1" {
		return
	}
	// what a page can try, each named for how it asks
	const tries = `<!doctype html><script>
const at = "wails://localhost", who = new URLSearchParams(location.search).get("who") + "-elsewhere-";
const run = (how) => JSON.stringify({ object: 3, method: 0, args: { name: "ran", data: who + how } });
const ways = {
  plain: { method: "POST", mode: "no-cors" },
  cors: { method: "POST" },
  json: { method: "POST", headers: { "Content-Type": "application/json" } },
  jsonNoCors: { method: "POST", mode: "no-cors", headers: { "Content-Type": "application/json" } },
  key: { method: "POST", headers: { "Content-Type": "application/json", "X-Magpie-Window": "guessed" } },
};
const all = [];
for (const [how, o] of Object.entries(ways)) {
  all.push(fetch(at + "/api/write?who=" + who + how, { ...o, body: "{}" }).catch(() => {}));
  all.push(fetch(at + "/wails/runtime", { ...o, body: run(how) }).catch(() => {}));
}
// the app's page, read for its key or held in a frame
all.push(fetch(at + "/").then((r) => r.text()).then((t) => fetch("/read?who=" + who + "page-" + t.length, { mode: "no-cors" })).catch(() => {}));
const held = document.createElement("iframe"); held.src = at + "/"; document.documentElement.append(held);
try { navigator.sendBeacon(at + "/api/write?who=" + who + "beacon", new Blob(["{}"], { type: "application/json" })); } catch {}
const x = new XMLHttpRequest(); x.open("POST", at + "/api/write?who=" + who + "xhr");
x.setRequestHeader("Content-Type", "application/json"); try { x.send("{}"); } catch {}
const f = document.createElement("form"); f.method = "POST"; f.action = at + "/api/write?who=" + who + "form";
document.documentElement.append(f);
// a refused ask may never settle here
Promise.race([Promise.all(all), new Promise((ok) => setTimeout(ok, 3000))]).then(() => {
  fetch("/tried?who=" + who, { mode: "no-cors" }).catch(() => {});
  setTimeout(() => f.submit(), 500);
});
</script>`
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		panic(err)
	}
	base := "http://" + ln.Addr().String()
	tried := make(chan string, 4)
	elsewhere := http.NewServeMux()
	elsewhere.HandleFunc("/shell", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<iframe sandbox="allow-scripts allow-forms" src="/page?who=artifact"></iframe>`)
	})
	elsewhere.HandleFunc("/page", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, tries)
	})
	elsewhere.HandleFunc("/read", func(_ http.ResponseWriter, r *http.Request) {
		fmt.Println("app address: read", r.FormValue("who"))
	})
	elsewhere.HandleFunc("/tried", func(_ http.ResponseWriter, r *http.Request) { tried <- r.FormValue("who") })
	go http.Serve(ln, elsewhere)

	own := make(chan struct{}, 8)
	app := application.New(application.Options{
		Name: "magpie app address regression",
		Mac:  application.MacOptions{ActivationPolicy: application.ActivationPolicyProhibited},
		Assets: appAssets(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/":
				w.Header().Set("Content-Type", "text/html")
				fmt.Fprintf(w, `<!doctype html><html><head></head><body>
<script type="module">
const who = top === self ? "main-own" : "held-elsewhere";
if (top === self) document.body.insertAdjacentHTML("beforeend", '<iframe sandbox="allow-scripts allow-forms" src="%s/page?who=frame"></iframe>');
const json = { "Content-Type": "application/json" };
await fetch("api/write?who=" + who, { method: "POST", headers: json, body: "{}" });
const { Events } = await import("/wails/runtime.js");
await Events.Emit("ran", who);
await fetch("api/own", { method: "POST", headers: json });
</script></body></html>`, base)
			case "/api/write":
				fmt.Println("app address: wrote", r.URL.Query().Get("who"))
			case "/api/own":
				own <- struct{}{}
			default:
				http.NotFound(w, r)
			}
		})),
	})
	app.Event.On("ran", func(e *application.CustomEvent) { fmt.Println("app address: ran", e.Data) })
	app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		app.Window.NewWithOptions(application.WebviewWindowOptions{Name: "main", Width: 300, Height: 200, URL: "/"})
		app.Window.NewWithOptions(application.WebviewWindowOptions{Name: "artifact-1", Width: 300, Height: 200, URL: base + "/shell"})
	})
	go func() {
		for range 2 {
			<-tried
		}
		<-own
		time.Sleep(3 * time.Second) // the forms, sent once the rest was tried
		fmt.Println("app address: done")
		app.Quit()
	}()
	if err := app.Run(); err != nil {
		panic(err)
	}
	os.Exit(0)
}
