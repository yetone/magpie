package settingsapi

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

// home gives the test a home of its own, with no settings.json yet.
func home(t *testing.T) {
	t.Helper()
	root := t.TempDir()
	testenv.SetHome(t, root)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, ".config"))
	t.Setenv("APPDATA", filepath.Join(root, "AppData", "Roaming"))
}

// sample is a value of t that isn't was, as JSON carries it.
func sample(t reflect.Type, key string, was reflect.Value) reflect.Value {
	v := reflect.New(t).Elem()
	switch t.Kind() {
	case reflect.Bool:
		v.SetBool(!was.Bool())
	case reflect.String:
		s := "x"
		switch key {
		case "vision", "imageGen", "speechToText", "textToSpeech", "searcher", "searcherThen":
			s = "off" // a model is checked against the catalog
		case "videoGen":
			s = "studio/clip-1" // a video model, videoModel's
		case "fallback":
			s = "studio/chat-1" // a model magpie routes to, videoModel's
		}
		for _, c := range Choices[key] {
			if c != was.String() {
				s = c
				break
			}
		}
		v.SetString(s)
	case reflect.Int, reflect.Int64, reflect.Int32:
		v.SetInt(was.Int() + 7)
	case reflect.Float64, reflect.Float32:
		v.SetFloat(was.Float() + 1.5)
	case reflect.Pointer:
		elem := reflect.Zero(t.Elem())
		if !was.IsNil() {
			elem = was.Elem()
		}
		v.Set(reflect.New(t.Elem()))
		v.Elem().Set(sample(t.Elem(), key, elem))
	case reflect.Slice:
		el := sample(t.Elem(), key, reflect.Zero(t.Elem()))
		v.Set(reflect.Append(reflect.MakeSlice(t, 0, 1), el))
	case reflect.Map:
		v.Set(reflect.MakeMap(t))
		v.SetMapIndex(sample(t.Key(), "", reflect.Zero(t.Key())), sample(t.Elem(), "", reflect.Zero(t.Elem())))
	case reflect.Struct:
		for i := range t.NumField() {
			if f := t.Field(i); f.IsExported() {
				v.Field(i).Set(sample(f.Type, "", reflect.Zero(f.Type)))
			}
		}
	}
	return v
}

// Keys are the fields POST /api/settings saves from what it's sent, no
// more and no fewer: each field of settings.Settings is sent changed, on
// its own, and the ones the save takes are compared with Keys. A field
// added to Settings that the save takes (or carries) without Keys knowing
// fails here, and so `magpie settings` can't fall behind the window
// (#4745).
func TestKeysAreWhatTheSaveWrites(t *testing.T) {
	home(t)
	videoModel(t)
	cur := settings.Defaults()
	curJSON, err := json.Marshal(cur)
	if err != nil {
		t.Fatal(err)
	}
	st := reflect.TypeFor[settings.Settings]()
	var written []string
	for i := range st.NumField() {
		f := st.Field(i)
		key, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if key == "" || key == "-" {
			continue
		}
		was := reflect.ValueOf(cur).Field(i)
		val := sample(f.Type, key, was)
		b, err := json.Marshal(val.Interface())
		if err != nil {
			t.Fatalf("%s: %v", key, err)
		}
		var m map[string]json.RawMessage
		_ = json.Unmarshal(curJSON, &m)
		m[key] = b
		body, _ := json.Marshal(m)
		in, err := Merge(body, cur, false)
		if err != nil {
			t.Fatalf("%s sent as %s: %v", key, b, err)
		}
		if !reflect.DeepEqual(reflect.ValueOf(in).Field(i).Interface(), was.Interface()) {
			written = append(written, key)
		}
	}
	// settings.Save keeps the file's own: the page can send it, and it
	// is never written by this save (SetSessionReads writes it)
	written = slices.DeleteFunc(written, func(k string) bool { return k == "sessionReads" })
	got, want := slices.Sorted(slices.Values(written)), slices.Sorted(slices.Values(Keys))
	if !slices.Equal(got, want) {
		t.Errorf("the save writes keys Keys doesn't name, or Keys names keys it doesn't write:\n only saved: %v\n only in Keys: %v",
			minus(got, want), minus(want, got))
	}
	for _, k := range Keys {
		if _, ok := Field(k); !ok {
			t.Errorf("Keys names %q, which settings.Settings doesn't have", k)
		}
	}
	if len(Keys) != len(slices.Compact(slices.Sorted(slices.Values(Keys)))) {
		t.Error("Keys names a key twice")
	}
}

// videoModel sets up a provider whose clip-1 the user marked a video
// model (#1399), so studio/clip-1 is one videoGen can name.
func videoModel(t *testing.T) {
	t.Helper()
	if err := provider.Save(provider.Provider{ID: "studio", Name: "Studio", Chat: "https://studio.example/v1", Key: "sk-studio", Models: []string{"chat-1", "clip-1"}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetModelKind("studio/clip-1", provider.KindVideo); err != nil {
		t.Fatal(err)
	}
}

// Settings › Models › Images' video model: a model that makes videos is saved, one
// that doesn't (a chat model, or none such) is refused, and a save from
// another row, which doesn't send it, keeps it.
func TestVideoGenCheckedAndKept(t *testing.T) {
	home(t)
	videoModel(t)
	for _, bad := range []string{"studio/chat-1", "studio/nope", "clip-1"} {
		if _, _, err := Apply([]byte(`{"videoGen":"`+bad+`"}`), false); err == nil {
			t.Errorf("%s was taken as a video model", bad)
		}
	}
	if _, _, err := Apply([]byte(`{"videoGen":"studio/clip-1"}`), false); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Apply([]byte(`{"theme":"dark"}`), false); err != nil {
		t.Fatal(err)
	}
	if got := settings.Load().VideoGen; got != "studio/clip-1" {
		t.Fatalf("videoGen %q after another row's save", got)
	}
	if _, _, err := Apply([]byte(`{"videoGen":""}`), false); err != nil {
		t.Fatal(err)
	}
	if got := settings.Load().VideoGen; got != "" {
		t.Fatalf("Automatic left videoGen %q", got)
	}
	// Off, as Image generation has (amuwall on X), kept by another row's save
	if _, _, err := Apply([]byte(`{"videoGen":"off"}`), false); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Apply([]byte(`{"theme":"light"}`), false); err != nil {
		t.Fatal(err)
	}
	if got := settings.Load().VideoGen; got != "off" {
		t.Fatalf("videoGen %q after Off", got)
	}
}

func minus(a, b []string) []string {
	var out []string
	for _, k := range a {
		if !slices.Contains(b, k) {
			out = append(out, k)
		}
	}
	return out
}

// Setting one key through Body leaves every other the user set as it
// is, and a key the save keeps when it isn't sent is set even to its
// zero value.
func TestBodySetsOneKeyOnly(t *testing.T) {
	home(t)
	s := settings.Defaults()
	s.Theme, s.NoBird, s.RedactShape, s.Currency, s.Proxy = "dark", true, true, "cny", "http://127.0.0.1:7890"
	two := 2
	s.RefusalRetries = &two
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	set := func(key, value string) settings.Settings {
		t.Helper()
		cur, err := settings.LoadChecked()
		if err != nil {
			t.Fatal(err)
		}
		body, err := Body(cur, key, json.RawMessage(value))
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := Apply(body, false); err != nil {
			t.Fatalf("%s=%s: %v", key, value, err)
		}
		return settings.Load()
	}
	got := set("noBird", "false")
	if got.NoBird {
		t.Error("noBird set to false stayed on: a zero value was read as not sent")
	}
	got = set("lang", `"ja"`)
	if got.Lang != "ja" || got.Theme != "dark" || !got.RedactShape || got.Currency != "cny" ||
		got.Proxy != "http://127.0.0.1:7890" || got.RefusalRetries == nil || *got.RefusalRetries != 2 {
		t.Errorf("setting lang changed what the user set: %+v", got)
	}
}

// A value the save refuses writes nothing, whichever way it came in.
func TestRefusedValueWritesNothing(t *testing.T) {
	home(t)
	s := settings.Defaults()
	s.Theme = "dark"
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(settings.Path())
	if err != nil {
		t.Fatal(err)
	}
	for key, value := range map[string]string{
		"theme":          `"neon"`,
		"lang":           `"xx"`,
		"trayUsageEvery": `4`,
		"vision":         `"nobody/nothing"`,
		"searcher":       `"nobody/nothing"`,
		"usageAlert":     `101`,
		"updateChannel":  `"nightly"`,
		"updateSource":   `"cloudflare"`,
		"whatsNew":       `"always"`,
	} {
		cur := settings.Load()
		body, err := Body(cur, key, json.RawMessage(value))
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := Apply(body, false); err == nil {
			t.Errorf("%s=%s was saved", key, value)
		}
		after, _ := os.ReadFile(settings.Path())
		if !bytes.Equal(before, after) {
			t.Fatalf("%s=%s was refused but settings.json changed", key, value)
		}
	}
	if _, err := Body(settings.Load(), "port", json.RawMessage(`1`)); err == nil {
		t.Error("Body took port, which has a route of its own")
	}
}

// "Don't ask again" on the Quit question (zhujiu on Discord) holds across
// a save from a page that doesn't send quitNoAsk (the tray panel, or a
// page from before it), and Settings › General's Ask before quitting
// sending it false turns the question back on.
func TestQuitNoAskKeptUnlessSent(t *testing.T) {
	cur := settings.Defaults()
	cur.QuitNoAsk = true
	in, err := Merge([]byte(`{"theme":"dark"}`), cur, false)
	if err != nil {
		t.Fatal(err)
	}
	if !in.QuitNoAsk {
		t.Error("a save that didn't send quitNoAsk turned the Quit question back on")
	}
	in, err = Merge([]byte(`{"theme":"dark","quitNoAsk":false}`), cur, false)
	if err != nil {
		t.Fatal(err)
	}
	if in.QuitNoAsk {
		t.Error("quitNoAsk sent false left the Quit question off")
	}
}

// emptyMemberLimit is written into settings.json by hand (#11019): no page
// sends it, so a save of any other setting, from the window or by `magpie
// settings set`, keeps it.
func TestEmptyMemberLimitKept(t *testing.T) {
	cur := settings.Defaults()
	cur.EmptyMemberLimit = 2
	body, err := Body(cur, "theme", []byte(`"dark"`))
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range []string{`{"theme":"dark"}`, string(body)} {
		in, err := Merge([]byte(b), cur, false)
		if err != nil {
			t.Fatal(err)
		}
		if in.EmptyMemberLimit != 2 {
			t.Errorf("a save of the theme left emptyMemberLimit %d, want 2", in.EmptyMemberLimit)
		}
	}
}

// Sync and backup's proxy is sent by its own row alone, so a save from
// any other row, or from a page that predates it, keeps it (yue_chen_0218
// on X).
func TestSyncProxyKeptUnlessSent(t *testing.T) {
	cur := settings.Defaults()
	cur.SyncProxy, cur.SyncProxyCustom = "direct", "http://u:p@10.0.0.4:3128"
	in, err := Merge([]byte(`{"theme":"dark","proxy":"http://127.0.0.1:7890"}`), cur, false)
	if err != nil {
		t.Fatal(err)
	}
	if in.SyncProxy != "direct" || in.SyncProxyCustom != cur.SyncProxyCustom {
		t.Errorf("a save that didn't send syncProxy changed it: %q, %q", in.SyncProxy, in.SyncProxyCustom)
	}
	in, err = Merge([]byte(`{"theme":"dark","syncProxy":""}`), cur, true)
	if err != nil {
		t.Fatal(err)
	}
	if in.SyncProxy != "" || in.SyncProxyCustom != cur.SyncProxyCustom {
		t.Errorf("syncProxy sent empty: %q, %q", in.SyncProxy, in.SyncProxyCustom)
	}
}

// What a reply's model name says is replyModel (ZoeCats on Discord). The
// page sends it; a page from before it sends memberModel, which changes
// it only when that page's switch was moved, so its save keeps a vendor
// name it can't show; and `magpie settings reset replyModel` (Body over
// a file with memberModel written beside it) is the model asked for.
func TestReplyModelSaves(t *testing.T) {
	for _, c := range []struct {
		name string
		cur  string // replyModel saved now
		body string
		want string // replyModel saved, "" the model asked for
	}{
		{"page picks vendor", settings.ReplyMember, `{"replyModel":"vendor","memberModel":true}`, settings.ReplyVendor},
		{"page picks asked", settings.ReplyMember, `{"replyModel":""}`, ""},
		{"page picks member", "", `{"replyModel":"member"}`, settings.ReplyMember},
		{"old page, vendor kept", settings.ReplyVendor, `{"memberModel":false}`, settings.ReplyVendor},
		{"old page turns it on", settings.ReplyVendor, `{"memberModel":true}`, settings.ReplyMember},
		{"old page turns it off", settings.ReplyMember, `{"memberModel":false}`, ""},
		{"old page, member kept", settings.ReplyMember, `{"memberModel":true}`, settings.ReplyMember},
		{"another page's save", settings.ReplyVendor, `{"theme":"dark"}`, settings.ReplyVendor},
	} {
		t.Run(c.name, func(t *testing.T) {
			home(t)
			if err := settings.Save(settings.Settings{ReplyModel: c.cur}); err != nil {
				t.Fatal(err)
			}
			if _, _, err := Apply([]byte(c.body), false); err != nil {
				t.Fatal(err)
			}
			if got := settings.Load().ReplyModel; got != c.want {
				t.Errorf("replyModel %q, want %q", got, c.want)
			}
		})
	}
	t.Run("reset", func(t *testing.T) {
		home(t)
		if err := settings.Save(settings.Settings{ReplyModel: settings.ReplyMember}); err != nil {
			t.Fatal(err)
		}
		cur := settings.Load()
		if !cur.MemberModel {
			t.Fatal("memberModel isn't written beside replyModel member")
		}
		body, err := Body(cur, "replyModel", json.RawMessage(`""`))
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := Apply(body, false); err != nil {
			t.Fatal(err)
		}
		if got := settings.Load().ReplyModel; got != "" {
			t.Errorf("reset left replyModel %q", got)
		}
	})
}

// Concise output is drawn by the gateway's settings script, not the core
// page. A save from a page or script that doesn't send the switch leaves it
// as it is rather than resetting it to off (#8530).
func TestConciseOutputSurvivesASaveThatDoesNotSendIt(t *testing.T) {
	home(t)
	videoModel(t)
	cur := settings.Load()
	cur.ConciseOutput = true
	if err := settings.Save(cur); err != nil {
		t.Fatal(err)
	}
	in, _, err := Apply([]byte(`{"theme":"light"}`), false)
	if err != nil {
		t.Fatal(err)
	}
	if !in.ConciseOutput || !settings.Load().ConciseOutput {
		t.Error("a theme save reset conciseOutput to off")
	}
}

// Put agents back when quitting: a save from a page that doesn't send
// restoreOnQuit (the tray panel, or a page from before it) keeps it, and
// one that sends it false turns it off.
func TestRestoreOnQuitKeptUnlessSent(t *testing.T) {
	cur := settings.Defaults()
	cur.RestoreOnQuit = true
	in, err := Merge([]byte(`{"theme":"dark"}`), cur, false)
	if err != nil {
		t.Fatal(err)
	}
	if !in.RestoreOnQuit {
		t.Error("a save that didn't send restoreOnQuit turned it off")
	}
	in, err = Merge([]byte(`{"theme":"dark","restoreOnQuit":false}`), cur, false)
	if err != nil {
		t.Fatal(err)
	}
	if in.RestoreOnQuit {
		t.Error("restoreOnQuit sent false left it on")
	}
}

// Show request content (llxth1 on X): a save from a page that doesn't send
// hideRequestText (the tray panel, or a page from before it) keeps it off,
// and one that sends it false turns it back on.
func TestHideRequestTextKeptUnlessSent(t *testing.T) {
	cur := settings.Defaults()
	cur.HideRequestText = true
	in, err := Merge([]byte(`{"theme":"dark"}`), cur, false)
	if err != nil {
		t.Fatal(err)
	}
	if !in.HideRequestText {
		t.Error("a save that didn't send hideRequestText showed request content again")
	}
	in, err = Merge([]byte(`{"theme":"dark","hideRequestText":false}`), cur, false)
	if err != nil {
		t.Fatal(err)
	}
	if in.HideRequestText {
		t.Error("hideRequestText sent false left it on")
	}
}

// Show request content turned on in gateway mode (TuChuan9527 on X) is
// the user's own choice: a save that doesn't send showRequestText (the
// tray panel, a page from before it) keeps it, and one that sends false
// takes it back.
func TestShowRequestTextKeptUnlessSent(t *testing.T) {
	cur := settings.Defaults()
	cur.ShowRequestText = true
	in, err := Merge([]byte(`{"theme":"dark"}`), cur, false)
	if err != nil {
		t.Fatal(err)
	}
	if !in.ShowRequestText {
		t.Error("a save that didn't send showRequestText hid request content again")
	}
	in, err = Merge([]byte(`{"theme":"dark","showRequestText":false}`), cur, false)
	if err != nil {
		t.Fatal(err)
	}
	if in.ShowRequestText {
		t.Error("showRequestText sent false left it on")
	}
}

// netube99 on X: Settings → Images refused minimax-cn/MiniMax-H3-Image with
// "no model … to generate images" when the key serves no chat model.
func TestImageGenAcceptsMiniMaxImageModel(t *testing.T) {
	home(t)
	for _, preset := range []string{"minimax-cn", "minimax"} {
		p, err := provider.FromPreset(preset)
		if err != nil {
			t.Fatal(err)
		}
		p.ID, p.Key, p.NoModels = preset, "key", true
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
		for _, m := range []string{"MiniMax-H3-Image", "MiniMax-H3-Image-Highspeed", "image-01"} {
			body, _ := json.Marshal(map[string]any{"imageGen": preset + "/" + m})
			if _, err := Merge(body, settings.Settings{}, true); err != nil {
				t.Errorf("%s/%s: %v", preset, m, err)
			}
		}
	}
	body, _ := json.Marshal(map[string]any{"imageGen": "minimax-cn/nothing"})
	if _, err := Merge(body, settings.Settings{}, true); err == nil {
		t.Error("a model it doesn't draw was taken")
	}
}

// The models folder is set by Move… on the redaction page, never by a
// settings save, whatever the body says.
func TestRedactModelDirIsNotASettingsSave(t *testing.T) {
	cur := settings.Defaults()
	cur.RedactModelDir = "/models"
	in, err := Merge([]byte(`{"theme":"dark","redactModelDir":"/elsewhere"}`), cur, false)
	if err != nil {
		t.Fatal(err)
	}
	if in.RedactModelDir != "/models" {
		t.Errorf("a save changed the models folder: %q", in.RedactModelDir)
	}
}

// Where the local model runs is set by its own picker, never by a
// settings save: a save from a page that doesn't know it would put the
// model back on the small GPU the user moved it off.
func TestRedactModelDeviceIsNotASettingsSave(t *testing.T) {
	cur := settings.Defaults()
	cur.RedactModelDevice = "Vulkan1"
	for _, body := range []string{`{"theme":"dark"}`, `{"theme":"dark","redactModelDevice":"cpu"}`} {
		in, err := Merge([]byte(body), cur, false)
		if err != nil {
			t.Fatal(err)
		}
		if in.RedactModelDevice != "Vulkan1" {
			t.Errorf("%s changed the device: %q", body, in.RedactModelDevice)
		}
	}
}

// How long and how much recorded gateway conversations are kept
// (wangdepan on X): a save that doesn't send them (another row of
// Settings, the tray panel, a page from before them) keeps what the user
// set, and one that sends them sets them, for ever (-1) too.
func TestGatewayKeepKeptUnlessSent(t *testing.T) {
	cur := settings.Defaults()
	cur.GatewayKeepDays, cur.GatewayKeepMB = -1, 4096
	in, err := Merge([]byte(`{"theme":"dark"}`), cur, false)
	if err != nil {
		t.Fatal(err)
	}
	if in.GatewayKeepDays != -1 || in.GatewayKeepMB != 4096 {
		t.Errorf("a save that didn't send them made them %d days, %d MiB", in.GatewayKeepDays, in.GatewayKeepMB)
	}
	in, err = Merge([]byte(`{"theme":"dark","gatewayKeepDays":30,"gatewayKeepMB":-1}`), cur, true)
	if err != nil {
		t.Fatal(err)
	}
	if in.GatewayKeepDays != 30 || in.GatewayKeepMB != -1 {
		t.Errorf("sent 30 days and no limit, got %d days, %d MiB", in.GatewayKeepDays, in.GatewayKeepMB)
	}
}

// What the allowance cards leave off (Yi_timeL on X): a save that doesn't
// send cardHide (the tray panel, or a page from before it) keeps it, and
// one that sends an empty list shows every part again.
func TestCardHideKeptUnlessSent(t *testing.T) {
	cur := settings.Defaults()
	cur.CardHide = []string{"pace", "whole"}
	in, err := Merge([]byte(`{"theme":"dark"}`), cur, false)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(in.CardHide, cur.CardHide) {
		t.Errorf("a save that didn't send cardHide: %v", in.CardHide)
	}
	in, err = Merge([]byte(`{"theme":"dark","cardHide":[]}`), cur, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(in.CardHide) != 0 {
		t.Errorf("cardHide sent empty: %v", in.CardHide)
	}
}

// The Usage cards' columns (VIDDsys39 on X): a save that doesn't send
// cardColumns keeps the number, and one that sends 0 is Automatic again.
func TestCardColumnsKeptUnlessSent(t *testing.T) {
	cur := settings.Defaults()
	cur.CardColumns = 3
	for body, want := range map[string]int{`{"theme":"dark"}`: 3, `{"theme":"dark","cardColumns":0}`: 0, `{"theme":"dark","cardColumns":2}`: 2} {
		in, err := Merge([]byte(body), cur, false)
		if err != nil {
			t.Fatal(err)
		}
		if in.CardColumns != want {
			t.Errorf("%s: %d columns, want %d", body, in.CardColumns, want)
		}
	}
}

// Settings › Models › Speech (Hank on Discord) takes a model of its own
// API, "off" or Automatic, and turns away one magpie can't find, as
// Images does: a transcription model isn't one to read text aloud with.
func TestSpeechPicksChecked(t *testing.T) {
	home(t)
	if err := provider.Save(provider.Provider{ID: "voice", Name: "Voice", Chat: "https://voice.example/v1", Key: "key", Models: []string{"gpt-4o-mini-tts", "whisper-1"}}); err != nil {
		t.Fatal(err)
	}
	for _, ok := range []map[string]any{
		{"speechToText": "voice/whisper-1", "textToSpeech": "voice/gpt-4o-mini-tts"},
		{"speechToText": "off", "textToSpeech": "off"},
		{"speechToText": "", "textToSpeech": ""},
	} {
		body, _ := json.Marshal(ok)
		in, err := Merge(body, settings.Settings{}, true)
		if err != nil {
			t.Errorf("%v: %v", ok, err)
		} else if in.SpeechToText != ok["speechToText"] || in.TextToSpeech != ok["textToSpeech"] {
			t.Errorf("%v: kept %q %q", ok, in.SpeechToText, in.TextToSpeech)
		}
	}
	for _, bad := range []map[string]any{
		{"speechToText": "voice/gpt-4o-mini-tts"},
		{"textToSpeech": "voice/whisper-1"},
		{"speechToText": "gone/whisper-1"},
		{"textToSpeech": "gone/tts-1"},
	} {
		body, _ := json.Marshal(bad)
		if _, err := Merge(body, settings.Settings{}, true); err == nil {
			t.Errorf("%v was taken", bad)
		}
	}
}

// How long a held stream waits before its 200 (#1421, LoneFireBlossom): a
// save from a page that doesn't send keepHeldAfter (the tray panel, or a
// page from before it) keeps the user's value, null sets it back to
// magpie's own, and -1 (never) is kept as sent.
func TestKeepHeldAfterKeptUnlessSent(t *testing.T) {
	cur := settings.Defaults()
	n := 30
	cur.KeepHeldAfter = &n
	in, err := Merge([]byte(`{"theme":"dark"}`), cur, false)
	if err != nil {
		t.Fatal(err)
	}
	if in.KeepHeldAfter == nil || *in.KeepHeldAfter != 30 {
		t.Errorf("a save that didn't send keepHeldAfter set it to %v", in.KeepHeldAfter)
	}
	in, err = Merge([]byte(`{"theme":"dark","keepHeldAfter":null}`), cur, false)
	if err != nil {
		t.Fatal(err)
	}
	if in.KeepHeldAfter != nil {
		t.Errorf("keepHeldAfter sent null kept %d", *in.KeepHeldAfter)
	}
	in, err = Merge([]byte(`{"theme":"dark","keepHeldAfter":-1}`), cur, false)
	if err != nil {
		t.Fatal(err)
	}
	if in.KeepHeldAfter == nil || *in.KeepHeldAfter != -1 {
		t.Errorf("keepHeldAfter sent -1 saved %v", in.KeepHeldAfter)
	}
}

// When to show what's new (humorce on Discord) and the switch it took the
// place of, which a magpie from before it reads: whichever a save changes
// decides, and the other follows it, from the window as from the CLI
// (Body, which sends the rest as it is). A value outside its three is
// refused in TestRefusedValueWritesNothing.
func TestWhatsNewAndTheOldSwitchFollowEachOther(t *testing.T) {
	type pair struct {
		when string
		off  bool
	}
	for _, c := range []struct {
		name string
		cur  pair
		body string
		want pair
	}{
		{"window picks Off", pair{}, `{"whatsNew":"off","noWhatsNew":false}`, pair{"off", true}},
		{"window picks After over the old switch off", pair{"", true}, `{"whatsNew":"after","noWhatsNew":true}`, pair{"after", false}},
		{"window picks Before from Off", pair{"off", true}, `{"whatsNew":"before","noWhatsNew":true}`, pair{"before", false}},
		{"another row's save keeps both", pair{"after", false}, `{"whatsNew":"after","noWhatsNew":false,"theme":"dark"}`, pair{"after", false}},
		{"another row's save keeps the old switch off", pair{"", true}, `{"noWhatsNew":true,"theme":"dark"}`, pair{"", true}},
		{"a page from before it turns the switch off", pair{"after", false}, `{"noWhatsNew":true}`, pair{"off", true}},
		{"a page from before it turns the switch on", pair{"off", true}, `{"noWhatsNew":false}`, pair{"", false}},
		{"a page from before it turns it on over After", pair{"after", false}, `{"noWhatsNew":false}`, pair{"after", false}},
		{"neither sent", pair{"after", false}, `{"theme":"dark"}`, pair{"after", false}},
	} {
		cur := settings.Defaults()
		cur.WhatsNew, cur.NoWhatsNew = c.cur.when, c.cur.off
		got, err := Merge([]byte(c.body), cur, false)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if (pair{got.WhatsNew, got.NoWhatsNew}) != c.want {
			t.Errorf("%s: whatsNew %q noWhatsNew %v, want %+v", c.name, got.WhatsNew, got.NoWhatsNew, c.want)
		}
	}
	// the CLI: magpie settings set, whose body is the rest as it is
	for _, c := range []struct {
		cur        pair
		key, value string
		want       pair
	}{
		{pair{"after", false}, "noWhatsNew", "true", pair{"off", true}},
		{pair{"off", true}, "noWhatsNew", "false", pair{"", false}},
		{pair{"", true}, "whatsNew", `"after"`, pair{"after", false}},
		{pair{"after", false}, "whatsNew", `"off"`, pair{"off", true}},
		{pair{"off", true}, "whatsNew", `""`, pair{"", false}},
	} {
		cur := settings.Defaults()
		cur.WhatsNew, cur.NoWhatsNew = c.cur.when, c.cur.off
		body, err := Body(cur, c.key, json.RawMessage(c.value))
		if err != nil {
			t.Fatal(err)
		}
		got, err := Merge(body, cur, false)
		if err != nil {
			t.Fatal(err)
		}
		if (pair{got.WhatsNew, got.NoWhatsNew}) != c.want {
			t.Errorf("set %s %s over %+v: whatsNew %q noWhatsNew %v, want %+v", c.key, c.value, c.cur, got.WhatsNew, got.NoWhatsNew, c.want)
		}
	}
}

// The check-in alert turned off (join_xin on X) stays off when a save
// doesn't send it, and is on until turned off.
func TestCheckinAlertOffKeptUnlessSent(t *testing.T) {
	cur := settings.Defaults()
	if cur.CheckinAlertOff {
		t.Error("off by default")
	}
	cur.CheckinAlertOff = true
	in, err := Merge([]byte(`{"theme":"dark"}`), cur, false)
	if err != nil {
		t.Fatal(err)
	}
	if !in.CheckinAlertOff {
		t.Error("a save that didn't send checkinAlertOff turned the alert back on")
	}
	if in, err = Merge([]byte(`{"checkinAlertOff":false}`), cur, false); err != nil {
		t.Fatal(err)
	}
	if in.CheckinAlertOff {
		t.Error("checkinAlertOff sent false left the alert off")
	}
}

// The skill check turned off (gandli on X) is the user's own choice: a
// save that doesn't send skillCheckOff (the tray panel, a page from
// before it) leaves it off, and one that sends false turns it back on.
func TestSkillCheckOffKeptUnlessSent(t *testing.T) {
	cur := settings.Defaults()
	cur.SkillCheckOff = true
	in, err := Merge([]byte(`{"theme":"dark"}`), cur, false)
	if err != nil {
		t.Fatal(err)
	}
	if !in.SkillCheckOff {
		t.Error("a save that didn't send skillCheckOff turned the check back on")
	}
	in, err = Merge([]byte(`{"theme":"dark","skillCheckOff":false}`), cur, false)
	if err != nil {
		t.Fatal(err)
	}
	if in.SkillCheckOff {
		t.Error("skillCheckOff sent false left the check off")
	}
	if settings.Defaults().SkillCheckOff {
		t.Error("off by default")
	}
}

// A save from a page that doesn't know the setting (an older tab) leaves a
// request held back until the local model has read it all.
func TestRedactModelStrictKeptUnlessSent(t *testing.T) {
	cur := settings.Settings{RedactModelStrict: true}
	in, err := Merge([]byte(`{"theme":"dark","redactImagesStrict":false}`), cur, false)
	if err != nil {
		t.Fatal(err)
	}
	if !in.RedactModelStrict {
		t.Error("a save without it turned it off")
	}
	in, err = Merge([]byte(`{"theme":"dark","redactModelStrict":false}`), cur, false)
	if err != nil {
		t.Fatal(err)
	}
	if in.RedactModelStrict {
		t.Error("turned off, it stayed on")
	}
}

// The projects sent unmasked are listed on their own route, which checks each
// folder, never by a settings save.
func TestUnmaskedProjectsAreNotASettingsSave(t *testing.T) {
	cur := settings.Defaults()
	cur.UnmaskedProjects = []string{"/work/site"}
	for _, body := range []string{`{"theme":"dark"}`, `{"theme":"dark","unmaskedProjects":["/"]}`, `{"theme":"dark","unmaskedProjects":[]}`} {
		in, err := Merge([]byte(body), cur, false)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(in.UnmaskedProjects, []string{"/work/site"}) {
			t.Errorf("%s made the list %q", body, in.UnmaskedProjects)
		}
	}
}
