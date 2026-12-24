package gui

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/settings"
)

// folderAnswer is what POST /api/appearance/folder answers.
type folderAnswer struct {
	Folder wallFolder `json:"folder"`
	Name   string     `json:"name"`
	Left   []string   `json:"left"`
	Said   string     `json:"said"`
	Error  string     `json:"error"`
}

func (f wallFolder) names() []string {
	out := []string{}
	for _, x := range f.Files {
		out = append(out, x.Name)
	}
	return out
}

// folderPost posts body to the folder's route; ok is whether it was taken.
func folderPost(t *testing.T, srv http.Handler, body any) (folderAnswer, bool) {
	t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	rec := lookServe(srv, "POST", "/api/appearance/folder", string(b))
	var a folderAnswer
	if err := json.Unmarshal(rec.Body.Bytes(), &a); err != nil {
		t.Fatalf("%s: %v", rec.Body, err)
	}
	return a, rec.Code == http.StatusOK
}

type m = map[string]any

// wallDir is a folder of one-colour pictures with these names, and a fake
// trash that notes what it was handed.
func wallDir(t *testing.T, names ...string) (dir string, trashed *[]string) {
	t.Helper()
	dir = t.TempDir()
	for i, n := range names {
		if err := os.WriteFile(filepath.Join(dir, n), tinyPNGColor(t, color.RGBA{uint8(i + 1), 30, 30, 255}), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	trashed = &[]string{}
	trash, has := wallTrash, wallHasTrash
	t.Cleanup(func() { wallTrash, wallHasTrash = trash, has })
	wallHasTrash = func() bool { return true }
	wallTrash = func(p string) error {
		*trashed = append(*trashed, filepath.Base(p))
		return os.Remove(p)
	}
	return dir, trashed
}

// The dialog lists the folder's pictures as a person counts, says which one
// is behind the pages, and its order is random until By name is picked,
// which goes through them one after the other and starts again (chen on
// Discord).
func TestWallpaperFolderOrder(t *testing.T) {
	srv := appearanceHome(t)
	dir, _ := wallDir(t, "10.png", "2.png", "B1.png", "a1.PNG")
	want := []string{"2.png", "10.png", "a1.PNG", "B1.png"}
	a, ok := folderPost(t, srv, m{"open": dir})
	if !ok || a.Folder.Dir != dir || !slices.Equal(a.Folder.names(), want) || a.Folder.Order != "" || !slices.Contains(want, a.Folder.Now) {
		t.Fatalf("open: %v %+v", ok, a)
	}
	// the folder already set keeps its picture: the dialog's Refresh
	was := settings.Load().Wallpaper
	if _, ok := folderPost(t, srv, m{"open": dir}); !ok || settings.Load().Wallpaper != was {
		t.Fatal("opening the same folder again changed the picture")
	}
	if a, ok := folderPost(t, srv, m{"order": "name"}); !ok || a.Folder.Order != "name" || settings.Load().Wallpaper != was {
		t.Fatalf("order: %v %+v", ok, a)
	}
	if _, ok := folderPost(t, srv, m{"order": "size"}); ok {
		t.Fatal("an order magpie doesn't have was saved")
	}
	if a, ok := folderPost(t, srv, m{"use": "10.png"}); !ok || a.Folder.Now != "10.png" {
		t.Fatalf("use: %v %+v", ok, a)
	}
	var got []string
	for range 5 {
		rotateWallpaperDir()
		got = append(got, settings.Load().WallpaperFile)
	}
	if want := []string{"a1.PNG", "B1.png", "2.png", "10.png", "a1.PNG"}; !slices.Equal(got, want) {
		t.Fatalf("by name went %v, want %v", got, want)
	}
	// the last one is gone: what comes after its name is next
	os.Remove(filepath.Join(dir, "a1.PNG"))
	if rotateWallpaperDir(); settings.Load().WallpaperFile != "B1.png" {
		t.Fatalf("after a picture that is gone came %q", settings.Load().WallpaperFile)
	}
	// By name goes with this computer's folder
	synced := settings.Settings{}
	if synced.KeepOwn(settings.Load()); synced.WallpaperOrder != settings.WallpaperByName {
		t.Fatal("KeepOwn lost the order")
	}
	// a new folder starts with its first
	other, _ := wallDir(t, "z.png", "c.png")
	if a, ok := folderPost(t, srv, m{"open": other}); !ok || a.Folder.Now != "c.png" {
		t.Fatalf("a new folder by name: %+v", a)
	}
	if _, ok := folderPost(t, srv, m{"open": filepath.Join(other, "nope")}); ok || settings.Load().WallpaperDir != other {
		t.Fatal("a folder that isn't there was saved")
	}
	// the folder can't be read: said, not shown as empty
	os.RemoveAll(other)
	var f wallFolder
	json.Unmarshal(lookServe(srv, "GET", "/api/appearance/folder", "").Body.Bytes(), &f)
	if f.Error == "" || f.Dir != other {
		t.Fatalf("a folder that is gone: %+v", f)
	}
}

func TestWallpaperFolderRename(t *testing.T) {
	srv := appearanceHome(t)
	dir, _ := wallDir(t, "one.png", "two.png")
	folderPost(t, srv, m{"open": dir})
	folderPost(t, srv, m{"use": "one.png"})
	stamp := settings.Load().Wallpaper
	a, ok := folderPost(t, srv, m{"rename": "one.png", "to": " 山 1 "})
	if !ok || a.Name != "山 1.png" || a.Folder.Now != "山 1.png" || !slices.Equal(a.Folder.names(), []string{"two.png", "山 1.png"}) {
		t.Fatalf("rename: %v %+v", ok, a)
	}
	if settings.Load().Wallpaper != stamp {
		t.Fatal("renaming the picture behind the pages drew it again")
	}
	// typed with its extension, and only its case changed
	for _, to := range []string{"Two.png", "two", "TWO"} {
		names := settings.Load().WallpaperDir
		cur, _ := wallpaperDirImages(names)
		if a, ok := folderPost(t, srv, m{"rename": cur[0], "to": to}); !ok || !strings.EqualFold(a.Name, "two.png") {
			t.Fatalf("rename to %q: %v %+v", to, ok, a)
		}
	}
	cur, _ := wallpaperDirImages(dir)
	for _, bad := range []string{"", "  ", ".x", "../x", `a\b`, "a/b", "a:b", "a\x00b", "山 1"} {
		if a, ok := folderPost(t, srv, m{"rename": cur[0], "to": bad}); ok {
			t.Errorf("renamed to %q: %+v", bad, a)
		}
	}
	if now, _ := wallpaperDirImages(dir); !slices.Equal(now, cur) {
		t.Fatalf("the refused names left %v, was %v", now, cur)
	}
	// a hard link of the picture is the same file under another name: a
	// rename onto it moves nothing, and would be told as done
	if err := os.Link(filepath.Join(dir, cur[0]), filepath.Join(dir, "link.png")); err != nil {
		t.Fatal(err)
	}
	if a, ok := folderPost(t, srv, m{"rename": cur[0], "to": "link"}); ok {
		t.Errorf("renamed onto its own hard link: %+v", a)
	}
}

// These routes reach the pictures right in the folder and nothing else on
// the disk.
func TestWallpaperFolderReachesOnlyItsPictures(t *testing.T) {
	srv := appearanceHome(t)
	dir, trashed := wallDir(t, "in.png", "in2.png")
	outside := filepath.Join(filepath.Dir(dir), "out.png")
	os.WriteFile(outside, tinyPNGColor(t, color.RGBA{9, 9, 9, 255}), 0o644)
	os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("mine"), 0o644)
	os.WriteFile(filepath.Join(dir, "fake.png"), []byte("<html>"), 0o644)
	os.WriteFile(filepath.Join(dir, ".h.png"), tinyPNGColor(t, color.RGBA{9, 9, 9, 255}), 0o644)
	os.Mkdir(filepath.Join(dir, "sub.png"), 0o755)
	os.Mkdir(filepath.Join(dir, "sub"), 0o755)
	os.WriteFile(filepath.Join(dir, "sub", "p.png"), tinyPNGColor(t, color.RGBA{9, 9, 9, 255}), 0o644)
	folderPost(t, srv, m{"open": dir})
	before, _ := os.ReadDir(dir)
	for _, name := range []string{"../out.png", outside, "notes.txt", "fake.png", ".h.png", "sub.png", "..", "", `..\out.png`, "./in.png", "sub/p.png", `sub\p.png`, "sub/../in.png"} {
		if rec := lookServe(srv, "GET", "/api/appearance/folder/thumb?name="+url.QueryEscape(name), ""); rec.Code != http.StatusNotFound {
			t.Errorf("thumb of %q: %d", name, rec.Code)
		}
		for _, body := range []m{{"use": name}, {"rename": name, "to": "x"}, {"remove": []string{"in.png", name}}, {"remove": []string{name}, "forever": true}} {
			if a, ok := folderPost(t, srv, body); ok {
				t.Errorf("%v was taken: %+v", body, a)
			}
		}
	}
	if after, _ := os.ReadDir(dir); len(after) != len(before) || len(*trashed) != 0 {
		t.Fatalf("%d files, was %d; trashed %v", len(after), len(before), *trashed)
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatal(err)
	}
}

// With no folder set, as after another window let go of it while this one's
// dialog was open, no name is a picture: not one in the folder magpie was
// started in either.
func TestWallpaperFolderNoneSet(t *testing.T) {
	srv := appearanceHome(t)
	dir, trashed := wallDir(t, "mine.png")
	t.Chdir(dir)
	for _, body := range []m{{"use": "mine.png"}, {"rename": "mine.png", "to": "x"}, {"remove": []string{"mine.png"}}, {"remove": []string{"mine.png"}, "forever": true}} {
		if a, ok := folderPost(t, srv, body); ok {
			t.Errorf("%v was taken: %+v", body, a)
		}
	}
	if _, err := os.Stat("mine.png"); err != nil || len(*trashed) != 0 {
		t.Fatalf("the file in the working folder: %v, trashed %v", err, *trashed)
	}
	if s := settings.Load(); s.Wallpaper != 0 || s.WallpaperFile != "" {
		t.Fatalf("a picture is behind the pages: %+v", s.WallpaperFile)
	}
}

// Deleting goes to the trash, or for good only when the page says so. The
// one behind the pages gives its place to the next, and an empty folder
// stays set with no picture.
func TestWallpaperFolderRemove(t *testing.T) {
	srv := appearanceHome(t)
	dir, trashed := wallDir(t, "1.png", "2.png", "3.png", "4.png")
	folderPost(t, srv, m{"open": dir})
	folderPost(t, srv, m{"order": "name"})
	folderPost(t, srv, m{"use": "2.png"})
	a, ok := folderPost(t, srv, m{"remove": []string{"1.png", "2.png"}})
	if !ok || !slices.Equal(*trashed, []string{"1.png", "2.png"}) || a.Folder.Now != "3.png" || len(a.Left) != 0 || !a.Folder.Trash {
		t.Fatalf("remove: %v %+v, trashed %v", ok, a, *trashed)
	}
	// the trash refuses: the picture stays, and the page is told
	wallTrash = func(string) error { return errors.New("no trash on this disk") }
	a, ok = folderPost(t, srv, m{"remove": []string{"3.png"}})
	if !ok || !slices.Equal(a.Left, []string{"3.png"}) || a.Said != "no trash on this disk" || a.Folder.Now != "3.png" || len(a.Folder.Files) != 2 {
		t.Fatalf("a refusing trash: %v %+v", ok, a)
	}
	a, ok = folderPost(t, srv, m{"remove": []string{"3.png", "4.png"}, "forever": true})
	s := settings.Load()
	if !ok || len(a.Folder.Files) != 0 || a.Folder.Now != "" || s.Wallpaper != 0 || s.WallpaperDir != dir {
		t.Fatalf("the last ones: %v %+v %+v", ok, a, s)
	}
	if _, err := os.Stat(settings.WallpaperPath()); !os.IsNotExist(err) {
		t.Fatalf("the deleted picture is still behind the pages: %v", err)
	}
}

// Pictures are brought in one by one: never written over another file, the
// same one kept once, and named so any system can hold them.
func TestWallpaperFolderAdd(t *testing.T) {
	srv := appearanceHome(t)
	red, blue := tinyPNGColor(t, color.RGBA{200, 0, 0, 255}), tinyPNGColor(t, color.RGBA{0, 0, 200, 255})
	add := func(name string, b []byte) m { return m{"add": m{"name": name, "data": b}} }
	if _, ok := folderPost(t, srv, add("a.png", red)); ok {
		t.Fatal("a picture was brought in with no folder set")
	}
	// a picture chosen on its own stays until the empty folder has one
	one, _ := json.Marshal(m{"data": red})
	lookServe(srv, "POST", "/api/appearance/wallpaper", string(one))
	was := settings.Load().Wallpaper
	dir, _ := wallDir(t)
	a, ok := folderPost(t, srv, m{"open": dir})
	if s := settings.Load(); !ok || s.WallpaperDir != dir || s.Wallpaper != was || a.Folder.Now != "" || len(a.Folder.Files) != 0 {
		t.Fatalf("an empty folder: %v %+v %+v", ok, a, s)
	}
	for _, c := range []struct {
		name string
		b    []byte
		want string
	}{
		{"a.png", red, "a.png"},
		{"a.png", blue, "a (2).png"},
		{"a.png", red, "a.png"},
		{`C:\pics\b?.JPG`, blue, "b-.png"},
		{"../../c.png", blue, "c.png"},
		{"...", red, "image.png"},
		{".hidden.png", red, "hidden.png"},
	} {
		if a, ok := folderPost(t, srv, add(c.name, c.b)); !ok || a.Name != c.want {
			t.Errorf("%q came in as %q (%s), want %q", c.name, a.Name, a.Error, c.want)
		}
	}
	if s := settings.Load(); s.WallpaperFile != "a.png" || s.Wallpaper == was {
		t.Fatalf("the first picture isn't behind the pages: %+v", s)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "a.png")); !bytes.Equal(got, red) {
		t.Fatal("a.png was written over")
	}
	if a, ok := folderPost(t, srv, add("x.png", []byte("<html>"))); ok {
		t.Fatalf("a file that is no picture came in: %+v", a)
	}
	if names, _ := wallpaperDirImages(dir); len(names) != 6 {
		t.Fatalf("the folder has %v", names)
	}
}

// A photo's tile is small and the way up its camera says; what can't be
// drawn smaller is sent as it is.
func TestWallpaperFolderThumb(t *testing.T) {
	srv := appearanceHome(t)
	dir, _ := wallDir(t, "tiny.png")
	src := image.NewRGBA(image.Rect(0, 0, 1200, 600)) // left half red, right half blue
	for y := range 600 {
		for x := range 1200 {
			c := color.RGBA{220, 0, 0, 255}
			if x >= 600 {
				c = color.RGBA{0, 0, 220, 255}
			}
			src.SetRGBA(x, y, c)
		}
	}
	var j, p bytes.Buffer
	jpeg.Encode(&j, src, nil)
	src.SetRGBA(0, 0, color.RGBA{})
	png.Encode(&p, src)
	// EXIF orientation 6: seen turned a quarter clockwise, so red is on top
	tiff := append([]byte("MM\x00\x2a\x00\x00\x00\x08\x00\x01"), 0x01, 0x12, 0, 3, 0, 0, 0, 1, 0, 6, 0, 0)
	exif := append([]byte("Exif\x00\x00"), tiff...)
	turnedJPEG := append([]byte{0xFF, 0xD8, 0xFF, 0xE1}, binary.BigEndian.AppendUint16(nil, uint16(len(exif)+2))...)
	turnedJPEG = append(append(turnedJPEG, exif...), j.Bytes()[2:]...)
	os.WriteFile(filepath.Join(dir, "wide.png"), p.Bytes(), 0o644)
	os.WriteFile(filepath.Join(dir, "turned.jpg"), turnedJPEG, 0o644)
	broken := append([]byte("\x89PNG\r\n\x1a\n"), "cut short"...)
	os.WriteFile(filepath.Join(dir, "broken.png"), broken, 0o644)
	folderPost(t, srv, m{"open": dir})
	thumb := func(name string) (image.Image, string, []byte) {
		t.Helper()
		rec := lookServe(srv, "GET", "/api/appearance/folder/thumb?name="+name, "")
		if rec.Code != http.StatusOK || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("%s: %d %v", name, rec.Code, rec.Header())
		}
		b := rec.Body.Bytes()
		img, _, _ := image.Decode(bytes.NewReader(b))
		return img, rec.Header().Get("Content-Type"), b
	}
	if img, ct, _ := thumb("wide.png"); ct != "image/png" || img.Bounds().Dx() != 360 || img.Bounds().Dy() != 180 {
		t.Fatalf("wide.png: %s %v", ct, img.Bounds())
	}
	img, ct, b := thumb("turned.jpg")
	if ct != "image/jpeg" || img.Bounds().Dx() != 180 || img.Bounds().Dy() != 360 || len(b) > 20<<10 {
		t.Fatalf("turned.jpg: %s %v, %d bytes", ct, img.Bounds(), len(b))
	}
	if r, _, bl, _ := img.At(90, 40).RGBA(); r < bl {
		t.Fatal("turned.jpg isn't the way up its camera says")
	}
	if _, _, b := thumb("broken.png"); !bytes.Equal(b, broken) {
		t.Fatal("a picture that can't be decoded isn't sent as it is")
	}
	if _, _, b := thumb("tiny.png"); len(b) > 200 {
		t.Fatalf("a small picture came as %d bytes", len(b))
	}
}

// Every EXIF orientation puts the marked corner where a viewer sees it.
func TestWallpaperTurned(t *testing.T) {
	m := image.NewRGBA(image.Rect(0, 0, 3, 2))
	m.SetRGBA(0, 0, color.RGBA{255, 0, 0, 255})
	for o, want := range map[int]image.Point{1: {0, 0}, 2: {2, 0}, 3: {2, 1}, 4: {0, 1}, 5: {0, 0}, 6: {1, 0}, 7: {1, 2}, 8: {0, 2}, 9: {0, 0}} {
		got := turned(m, o)
		if c := got.RGBAAt(want.X, want.Y); c.R != 255 {
			t.Errorf("orientation %d: %v is %v in %v", o, want, c, got.Rect)
		}
	}
}
