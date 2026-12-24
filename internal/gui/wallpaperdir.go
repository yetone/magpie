package gui

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/settings"
)

// The background image folder's dialog (wallfolder.js; chen on Discord):
// the pictures in WallpaperDir as thumbnails, one of them used, renamed or
// deleted, more brought in, and the order they come in. Every name the page
// sends is a picture right in that folder (wallpaperDirFile), so these
// routes reach nothing else on the disk.

// errNoWallpapers is a folder with nothing in it magpie can show.
var errNoWallpapers = errors.New("no PNG, JPEG, GIF or WebP images found in that folder")

// wallFile is one picture in the folder, as the dialog lists it.
type wallFile struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
	Mod  int64  `json:"mod"` // unix ms: with the size, what its thumbnail is cached by
}

// wallFolder is the folder as the dialog draws it.
type wallFolder struct {
	Dir   string     `json:"dir"`
	Files []wallFile `json:"files"`
	Now   string     `json:"now"`   // the one behind the pages
	Order string     `json:"order"` // settings.WallpaperOrder
	Trash bool       `json:"trash"` // a deleted one goes to the system's trash
	Error string     `json:"error,omitempty"`
}

// wallTrash puts a picture in the system's trash; a test's own.
var wallTrash, wallHasTrash = proc.TrashPath, proc.HasTrash

// wallpaperDirFile is the picture called name right in dir: a base name,
// not hidden, with a picture's extension, a regular file of maxWallpaper at
// most whose first bytes are a picture's. With no folder set there is none:
// name alone would be one in the folder magpie was started in.
func wallpaperDirFile(dir, name string) (wallFile, error) {
	none := fmt.Errorf("%q isn't a picture in that folder", name)
	if dir == "" || !filepath.IsLocal(name) || filepath.Base(name) != name || strings.ContainsAny(name, `/\`) || strings.HasPrefix(name, ".") ||
		!wallpaperExts[strings.ToLower(filepath.Ext(name))] {
		return wallFile{}, none
	}
	full := filepath.Join(dir, name)
	st, err := os.Stat(full)
	if err != nil {
		return wallFile{}, err
	}
	if !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > maxWallpaper {
		return wallFile{}, none
	}
	f, err := os.Open(full)
	if err != nil {
		return wallFile{}, err
	}
	defer f.Close()
	var hdr [512]byte
	n, _ := io.ReadFull(f, hdr[:])
	if _, err := wallpaperType(hdr[:n]); err != nil {
		return wallFile{}, none
	}
	return wallFile{Name: name, Size: st.Size(), Mod: st.ModTime().UnixMilli()}, nil
}

// wallpaperDirFiles lists the pictures directly in dir, by name as a person
// counts (wallNameCmp). Everything else in it is left out.
func wallpaperDirFiles(dir string) ([]wallFile, error) {
	fi, err := os.Stat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, errors.New("that folder isn't there")
	}
	if err != nil {
		return nil, err
	}
	if !fi.IsDir() {
		return nil, errors.New("that path isn't a folder")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	files := []wallFile{}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if f, err := wallpaperDirFile(dir, e.Name()); err == nil {
			files = append(files, f)
		}
	}
	slices.SortFunc(files, func(a, b wallFile) int { return wallNameCmp(a.Name, b.Name) })
	return files, nil
}

// wallpaperDirImages is wallpaperDirFiles' names; a folder with none is an
// error.
func wallpaperDirImages(dir string) ([]string, error) {
	files, err := wallpaperDirFiles(dir)
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, errNoWallpapers
	}
	names := make([]string, len(files))
	for i, f := range files {
		names[i] = f.Name
	}
	return names, nil
}

// wallNameCmp orders file names as file managers do: in either case, and a
// number by what it counts, so 2.jpg comes before 10.jpg.
func wallNameCmp(a, b string) int {
	digits := func(s []rune) int {
		n := 0
		for n < len(s) && s[n] >= '0' && s[n] <= '9' {
			n++
		}
		return n
	}
	x, y := []rune(strings.ToLower(a)), []rune(strings.ToLower(b))
	for len(x) > 0 && len(y) > 0 {
		if n, m := digits(x), digits(y); n > 0 && m > 0 {
			p, q := strings.TrimLeft(string(x[:n]), "0"), strings.TrimLeft(string(y[:m]), "0")
			if c := cmp.Or(cmp.Compare(len(p), len(q)), cmp.Compare(p, q)); c != 0 {
				return c
			}
			x, y = x[n:], y[m:]
			continue
		}
		if x[0] != y[0] {
			return cmp.Compare(x[0], y[0])
		}
		x, y = x[1:], y[1:]
	}
	return cmp.Or(cmp.Compare(len(x), len(y)), cmp.Compare(a, b))
}

// readWallpaperFile reads the picture called name in dir.
func readWallpaperFile(dir, name string) ([]byte, error) {
	f, err := os.Open(filepath.Join(dir, name))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxWallpaper+1))
	if err != nil {
		return nil, err
	}
	if _, err := wallpaperType(b); err != nil {
		return nil, err
	}
	return b, nil
}

// pickWallpaper is the next picture of names in dir: at random but not last
// again, or in WallpaperByName's order the one after last, from the first
// again past the end. last may be gone from the folder: the one that comes
// after its name is next.
func pickWallpaper(order, dir string, names []string, last string) (string, []byte, error) {
	if order != settings.WallpaperByName {
		return readRandomWallpaper(dir, names, last)
	}
	next := 0
	if last != "" {
		if i := slices.IndexFunc(names, func(n string) bool { return wallNameCmp(n, last) > 0 }); i > 0 {
			next = i
		}
	}
	for i := range names {
		name := names[(next+i)%len(names)]
		if b, err := readWallpaperFile(dir, name); err == nil {
			return name, b, nil
		}
	}
	return "", nil, errNoWallpapers
}

// wearWallpaper saves b, the picture called name in s.WallpaperDir, as the
// one behind the pages, and s with it. wallpaperMu is held.
func wearWallpaper(s settings.Settings, name string, b []byte) error {
	if err := os.MkdirAll(settings.Dir(), 0o700); err != nil {
		return err
	}
	if err := edit.WriteAtomic(settings.WallpaperPath(), b); err != nil {
		return err
	}
	s.WallpaperFile = name
	// a new stamp, so the page asks for the new picture, not its cached one
	s.Wallpaper = max(time.Now().UnixMilli(), s.Wallpaper+1)
	return settings.Save(s)
}

// wallFolderNow is the saved folder as it is on the disk.
func wallFolderNow() wallFolder {
	s := settings.Load()
	f := wallFolder{Dir: s.WallpaperDir, Files: []wallFile{}, Order: s.WallpaperOrder, Trash: wallHasTrash()}
	if s.WallpaperDir == "" {
		return f
	}
	files, err := wallpaperDirFiles(s.WallpaperDir)
	if err != nil {
		f.Error = err.Error()
		return f
	}
	f.Files = files
	if s.Wallpaper != 0 {
		f.Now = s.WallpaperFile
	}
	return f
}

// wallpaperDirRoutes serve the background image folder's dialog.
func wallpaperDirRoutes(mux *http.ServeMux, w Windows) {
	mux.HandleFunc("GET /api/appearance/folder", func(rw http.ResponseWriter, r *http.Request) {
		writeJSON(rw, wallFolderNow())
	})
	mux.HandleFunc("GET /api/appearance/folder/thumb", func(rw http.ResponseWriter, r *http.Request) {
		dir := settings.Load().WallpaperDir
		f, err := wallpaperDirFile(dir, r.URL.Query().Get("name"))
		if dir == "" || err != nil {
			http.NotFound(rw, r)
			return
		}
		b, err := readWallpaperFile(dir, f.Name)
		if err != nil {
			http.NotFound(rw, r)
			return
		}
		select { // a folder of photos is decoded a few at a time
		case wallThumbs <- struct{}{}:
			b = wallThumb(b)
			<-wallThumbs
		case <-r.Context().Done():
			return
		}
		ct, err := wallpaperType(b)
		if err != nil {
			http.NotFound(rw, r)
			return
		}
		rw.Header().Set("Content-Type", ct)
		rw.Header().Set("Cache-Control", "private, max-age=31536000, immutable") // its address changes with it (?v=)
		rw.Header().Set("X-Content-Type-Options", "nosniff")
		rw.Write(b)
	})
	// one change a request. {"open": "/path"} sets the folder, an empty one
	// too, and {"choose": true} picks it in the system's picker; {"use",
	// "rename"+"to", "remove", "order"} are the folder's own pictures';
	// {"add"} brings one in, as base64 like the wallpaper's own route.
	mux.HandleFunc("POST /api/appearance/folder", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			Open    string   `json:"open"`
			Choose  bool     `json:"choose"`
			Use     string   `json:"use"`
			Rename  string   `json:"rename"`
			To      string   `json:"to"`
			Remove  []string `json:"remove"`
			ForGood bool     `json:"forever"`
			Order   *string  `json:"order"`
			Add     *struct {
				Name string `json:"name"`
				Data []byte `json:"data"`
			} `json:"add"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(rw, r.Body, maxWallpaper*4/3+64<<10)).Decode(&in); err != nil {
			fail(rw, fmt.Errorf("a background image is a PNG, JPEG, GIF or WebP picture of %d MB at most", maxWallpaper>>20))
			return
		}
		out := map[string]any{}
		var err error
		switch {
		case in.Choose:
			if w == nil {
				err = errors.New("in the browser magpie can't show a folder picker: type the folder's path")
				break
			}
			var dir string
			if dir, err = w.ChooseFolder("Choose a background image folder"); err == nil && dir != "" {
				err = openWallpaperDir(dir)
			}
		case in.Open != "":
			err = openWallpaperDir(in.Open)
		case in.Use != "":
			err = useWallpaperFile(in.Use)
		case in.Rename != "":
			out["name"], err = renameWallpaperFile(in.Rename, in.To)
		case len(in.Remove) > 0:
			var left []string
			var said error
			if left, said, err = removeWallpaperFiles(in.Remove, in.ForGood); said != nil {
				out["left"], out["said"] = left, said.Error()
			}
		case in.Order != nil:
			err = setWallpaperOrder(*in.Order)
		case in.Add != nil:
			out["name"], err = addWallpaperFile(in.Add.Name, in.Add.Data)
		default:
			err = errors.New("nothing to change")
		}
		if err != nil {
			fail(rw, err)
			return
		}
		out["settings"], out["folder"] = settingsState(), wallFolderNow()
		writeJSON(rw, out)
	})
}

// openWallpaperDir makes raw the folder the pictures come from. The one
// already set is left as it is; a new one gives its first picture at once
// (pickWallpaper), and one with none in it yet leaves the picture behind
// the pages alone until one is brought in.
func openWallpaperDir(raw string) error {
	dir, err := expandWallpaperDir(raw)
	if err != nil {
		return err
	}
	files, err := wallpaperDirFiles(dir)
	if err != nil {
		return err
	}
	if len(files) > 0 && settings.Load().WallpaperDir != dir {
		return setWallpaperDir(dir)
	}
	return changeWallpaper(func(s *settings.Settings) {
		if s.WallpaperDir != dir {
			s.WallpaperDir, s.WallpaperFile = dir, ""
		}
	})
}

// changeWallpaper saves what change does to the settings.
func changeWallpaper(change func(*settings.Settings)) error {
	wallpaperMu.Lock()
	defer wallpaperMu.Unlock()
	s, err := settings.LoadChecked()
	if err != nil {
		return err
	}
	was := s
	change(&s)
	if s.WallpaperDir == was.WallpaperDir && s.WallpaperFile == was.WallpaperFile && s.WallpaperOrder == was.WallpaperOrder {
		return nil
	}
	return settings.Save(s)
}

// setWallpaperOrder saves how the next picture is picked.
func setWallpaperOrder(order string) error {
	if order != "" && order != settings.WallpaperByName {
		return fmt.Errorf("the background images' order is random or by name, not %q", order)
	}
	return changeWallpaper(func(s *settings.Settings) { s.WallpaperOrder = order })
}

// useWallpaperFile puts the folder's picture called name behind the pages.
func useWallpaperFile(name string) error {
	wallpaperMu.Lock()
	defer wallpaperMu.Unlock()
	s, err := settings.LoadChecked()
	if err != nil {
		return err
	}
	if _, err := wallpaperDirFile(s.WallpaperDir, name); err != nil {
		return err
	}
	b, err := readWallpaperFile(s.WallpaperDir, name)
	if err != nil {
		return err
	}
	s.WallpaperOff = false
	return wearWallpaper(s, name, b)
}

// wallNameRunes is whether name can be a file's on every system magpie runs
// on.
func wallNameRunes(name string) bool {
	return !strings.ContainsFunc(name, func(r rune) bool { return unicode.IsControl(r) || strings.ContainsRune(`/\:*?"<>|`, r) })
}

// renameWallpaperFile gives the folder's picture called name the name to,
// typed without its extension, which stays. A name another file has is
// refused, never written over.
func renameWallpaperFile(name, to string) (string, error) {
	wallpaperMu.Lock()
	defer wallpaperMu.Unlock()
	s, err := settings.LoadChecked()
	if err != nil {
		return "", err
	}
	if _, err := wallpaperDirFile(s.WallpaperDir, name); err != nil {
		return "", err
	}
	ext := filepath.Ext(name)
	to = strings.TrimSpace(to)
	if strings.EqualFold(filepath.Ext(to), ext) { // typed with it
		to = strings.TrimSpace(to[:len(to)-len(ext)])
	}
	if to == "" || strings.HasPrefix(to, ".") || !wallNameRunes(to) || !filepath.IsLocal(to+ext) {
		return "", errors.New(`a picture's name isn't empty, doesn't start with a dot and has none of / \ : * ? " < > |`)
	}
	to += ext
	if to == name {
		return name, nil
	}
	from, there := filepath.Join(s.WallpaperDir, name), filepath.Join(s.WallpaperDir, to)
	if st, err := os.Lstat(there); err == nil {
		// the same file on a disk that takes either case: only the case changes
		if was, err := os.Lstat(from); err != nil || !os.SameFile(st, was) || !strings.EqualFold(name, to) {
			return "", fmt.Errorf("there is a file called %q already", to)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if err := os.Rename(from, there); err != nil {
		return "", err
	}
	if s.WallpaperFile == name {
		s.WallpaperFile = to
		if err := settings.Save(s); err != nil {
			return "", err
		}
	}
	return to, nil
}

// removeWallpaperFiles puts the folder's pictures called names in the
// system's trash, or with forever deletes them. The ones that couldn't go
// are left, with what the last of them said. When the picture behind the
// pages went, the next one takes its place; with none left there is no
// picture, and the folder stays set.
func removeWallpaperFiles(names []string, forever bool) (left []string, said, err error) {
	dir := settings.Load().WallpaperDir
	for _, name := range names {
		if _, err := wallpaperDirFile(dir, name); errors.Is(err, os.ErrNotExist) {
			continue // gone already
		} else if err != nil {
			return nil, nil, err
		}
	}
	// not under wallpaperMu: a trash can take its time over each one, and
	// the page's next read waits for the lock
	for _, name := range names {
		drop := wallTrash
		if forever {
			drop = os.Remove
		}
		if err := drop(filepath.Join(dir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			left, said = append(left, name), err
		}
	}
	wallpaperMu.Lock()
	defer wallpaperMu.Unlock()
	s, err := settings.LoadChecked()
	if err != nil {
		return nil, nil, err
	}
	if s.WallpaperDir != dir || !slices.Contains(names, s.WallpaperFile) || slices.Contains(left, s.WallpaperFile) {
		return left, said, nil
	}
	files, err := wallpaperDirImages(dir)
	if err != nil && !errors.Is(err, errNoWallpapers) {
		return nil, nil, err
	}
	if len(files) > 0 {
		picked, b, err := pickWallpaper(s.WallpaperOrder, dir, files, s.WallpaperFile)
		if err != nil {
			return nil, nil, err
		}
		return left, said, wearWallpaper(s, picked, b)
	}
	s.Wallpaper, s.WallpaperFile = 0, ""
	if err := settings.Save(s); err != nil {
		return nil, nil, err
	}
	if err := os.Remove(settings.WallpaperPath()); err != nil && !os.IsNotExist(err) {
		return nil, nil, err
	}
	return left, said, nil
}

// wallAddName is the name a picture brought in is saved under: the one it
// came with, without a path or what a file can't be called, and with an
// extension of its type.
func wallAddName(name, ct string) string {
	name = name[strings.LastIndexAny(name, `/\`)+1:]
	ext := filepath.Ext(name)
	stem := strings.Map(func(r rune) rune {
		if !wallNameRunes(string(r)) {
			return '-'
		}
		return r
	}, strings.TrimSuffix(name, ext))
	if r := []rune(stem); len(r) > 80 {
		stem = string(r[:80])
	}
	stem = strings.Trim(stem, " .")
	exts := map[string][]string{"image/png": {".png"}, "image/jpeg": {".jpg", ".jpeg"}, "image/gif": {".gif"}, "image/webp": {".webp"}}[ct]
	if !slices.Contains(exts, strings.ToLower(ext)) {
		ext = exts[0]
	}
	if stem == "" || !filepath.IsLocal(stem+ext) {
		stem = "image"
	}
	return stem + ext
}

// addWallpaperFile saves b in the folder as name, or as "name (2)" when
// another file is called that; the same picture there already is that one.
// The first one of a folder that had none goes behind the pages.
func addWallpaperFile(name string, b []byte) (string, error) {
	ct, err := wallpaperType(b)
	if err != nil {
		return "", err
	}
	wallpaperMu.Lock()
	defer wallpaperMu.Unlock()
	s, err := settings.LoadChecked()
	if err != nil {
		return "", err
	}
	if s.WallpaperDir == "" {
		return "", errors.New("choose a background image folder first")
	}
	name = wallAddName(name, ct)
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for n := 2; ; n++ {
		full := filepath.Join(s.WallpaperDir, name)
		f, err := os.OpenFile(full, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, os.ErrExist) {
			if was, err := readWallpaperFile(s.WallpaperDir, name); err == nil && bytes.Equal(was, b) {
				break
			}
			name = stem + " (" + strconv.Itoa(n) + ")" + ext
			continue
		}
		if err != nil {
			return "", err
		}
		_, err = f.Write(b)
		if err = cmp.Or(err, f.Close()); err != nil {
			os.Remove(full)
			return "", err
		}
		break
	}
	if s.WallpaperFile != "" {
		return name, nil
	}
	s.WallpaperOff = false
	return name, wearWallpaper(s, name, b)
}

const (
	wallThumbSide = 360      // a thumbnail's longer side, twice the tile's
	wallThumbMost = 50 << 20 // pixels: a larger picture is sent as it is
)

// wallThumbs lets two pictures be decoded at once, fewer on a small
// computer: a photo is ~100 MB while it is.
var wallThumbs = make(chan struct{}, min(2, runtime.GOMAXPROCS(0)))

// wallThumb is b drawn small, the way up its camera says, or b itself when
// it is small already or can't be decoded here (an animated WebP).
func wallThumb(b []byte) []byte {
	cfg, kind, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > wallThumbMost {
		return b
	}
	long := max(cfg.Width, cfg.Height)
	if long <= wallThumbSide && kind != "gif" { // an animated GIF would play in every tile
		return b
	}
	src, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return b
	}
	side := min(long, wallThumbSide)
	dst := image.NewRGBA(image.Rect(0, 0, max(1, cfg.Width*side/long), max(1, cfg.Height*side/long)))
	xdraw.BiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), xdraw.Src, nil)
	if kind == "jpeg" {
		dst = turned(dst, jpegOrientation(b))
	}
	var out bytes.Buffer
	if dst.Opaque() {
		err = jpeg.Encode(&out, dst, &jpeg.Options{Quality: 82})
	} else {
		err = png.Encode(&out, dst)
	}
	if err != nil {
		return b
	}
	return out.Bytes()
}

// turned is m the way up EXIF orientation o (1 to 8) says it is seen; the
// browser turns the picture itself by the same tag.
func turned(m *image.RGBA, o int) *image.RGBA {
	if o < 2 || o > 8 {
		return m
	}
	w, h := m.Rect.Dx(), m.Rect.Dy()
	r := image.Rect(0, 0, w, h)
	if o >= 5 {
		r = image.Rect(0, 0, h, w)
	}
	out := image.NewRGBA(r)
	for y := range h {
		for x := range w {
			i, j := x, y
			switch o {
			case 2:
				i = w - 1 - x
			case 3:
				i, j = w-1-x, h-1-y
			case 4:
				j = h - 1 - y
			case 5:
				i, j = y, x
			case 6:
				i, j = h-1-y, x
			case 7:
				i, j = h-1-y, w-1-x
			case 8:
				i, j = y, w-1-x
			}
			copy(out.Pix[out.PixOffset(i, j):][:4], m.Pix[m.PixOffset(x, y):][:4])
		}
	}
	return out
}

// jpegOrientation is the orientation tag of b's EXIF block, 1 when it has
// none.
func jpegOrientation(b []byte) int {
	for i := 2; i+4 <= len(b) && b[i] == 0xFF && b[i+1] != 0xDA; {
		n := int(binary.BigEndian.Uint16(b[i+2:]))
		if n < 2 || i+2+n > len(b) {
			return 1
		}
		seg := b[i+4 : i+2+n]
		if b[i+1] == 0xE1 && bytes.HasPrefix(seg, []byte("Exif\x00\x00")) {
			return tiffOrientation(seg[6:])
		}
		i += 2 + n
	}
	return 1
}

func tiffOrientation(t []byte) int {
	var order binary.ByteOrder = binary.BigEndian
	if bytes.HasPrefix(t, []byte("II")) {
		order = binary.LittleEndian
	}
	if len(t) < 8 {
		return 1
	}
	at := int64(order.Uint32(t[4:]))
	if at+2 > int64(len(t)) {
		return 1
	}
	for i, n := at+2, order.Uint16(t[at:]); n > 0 && i+12 <= int64(len(t)); i, n = i+12, n-1 {
		if order.Uint16(t[i:]) == 0x0112 {
			return int(order.Uint16(t[i+8:]))
		}
	}
	return 1
}
