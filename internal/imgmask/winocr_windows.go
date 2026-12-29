//go:build windows

package imgmask

import (
	"errors"
	"fmt"
	"image"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/sys/windows"
)

// platform is Windows' own reader, Windows.Media.Ocr (Windows 10 and
// later), called through WinRT's ABI with no cgo: the Windows builds
// have none. It is nil where no recognizer can be made (no OCR language
// installed).
func platform() Engine {
	w := &winOCR{work: make(chan winJob)}
	ready := make(chan error)
	go w.loop(ready)
	if err := <-ready; err != nil {
		return nil
	}
	return w
}

// winOCR reads on a thread of its own, which WinRT is started on once.
type winOCR struct {
	work chan winJob
	name string
}

type winJob struct {
	img  *image.RGBA
	done chan winDone
}

type winDone struct {
	lines []Line
	err   error
}

func (w *winOCR) Name() string { return w.name }

// turnsCopies: see everyWay.
func (*winOCR) turnsCopies() {}

// Read reads img as it is, and turned each other way until it reads words:
// Windows says nothing of how sure it is, and there are three it knows in
// nearly any text that is upright, so few images are read again.
func (w *winOCR) Read(img *image.RGBA) ([]Line, error) {
	return everyWay(img, func(reading) []Turn { return []Turn{3, 1, 2} }, 3, 2, func(m *image.RGBA) (reading, error) {
		done := make(chan winDone, 1)
		w.work <- winJob{m, done}
		d := <-done
		return reading{d.lines, float64(wordsKnown(d.lines))}, d.err
	})
}

var (
	combase                    = windows.NewLazySystemDLL("combase.dll")
	procRoInitialize           = combase.NewProc("RoInitialize")
	procRoGetActivationFactory = combase.NewProc("RoGetActivationFactory")
	procWindowsCreateString    = combase.NewProc("WindowsCreateString")
	procWindowsDeleteString    = combase.NewProc("WindowsDeleteString")
	procWindowsGetStringRaw    = combase.NewProc("WindowsGetStringRawBuffer")
)

// The interfaces' ids, from the Windows SDK's metadata (winmd).
var (
	iidOcrEngineStatics          = guid("5bffa85a-3384-3540-9940-699120d428a8")
	iidLanguageFactory           = guid("9b0252ac-0c27-44f8-b792-9793fb66c63e")
	iidSoftwareBitmapStatics     = guid("df0385db-672f-4a9d-806e-c2442f343e86")
	iidCryptographicBufferStatic = guid("320b7e22-3cb0-4cdf-8663-1d28910065eb")
	iidAsyncInfo                 = guid("00000036-0000-0000-c000-000000000046")
	iidClosable                  = guid("30d5a829-7fa4-4026-83bb-d75bae4ea99e")
)

// The methods' places in each interface's table, after IInspectable's six.
const (
	release = 2
	qi      = 0

	ocrMaxImageDimension    = 6 // IOcrEngineStatics
	ocrIsLanguageSupported  = 8
	ocrTryCreateFromLang    = 9
	ocrTryCreateFromProfile = 10
	ocrRecognizeAsync       = 6 // IOcrEngine
	ocrRecognizerLanguage   = 7
	langCreate              = 6  // ILanguageFactory
	langTag                 = 6  // ILanguage
	bitmapCopyFromBuffer    = 9  // ISoftwareBitmapStatics
	bufferFromByteArray     = 9  // ICryptographicBufferStatics
	asyncStatus             = 7  // IAsyncInfo
	asyncErrorCode          = 8  // IAsyncInfo
	asyncGetResults         = 8  // IAsyncOperation<T>
	resultLines             = 6  // IOcrResult
	lineWords               = 6  // IOcrLine
	wordRect                = 6  // IOcrWord
	wordText                = 7  // IOcrWord
	vectorGetAt             = 6  // IVectorView<T>
	vectorSize              = 7  // IVectorView<T>
	pixelBgra8              = 87 // BitmapPixelFormat
	asyncStarted            = 0
	asyncCompleted          = 1
)

func guid(s string) windows.GUID {
	g, err := windows.GUIDFromString("{" + s + "}")
	if err != nil {
		panic(err)
	}
	return g
}

// addr is the memory at address a, which Windows gave and Go's heap
// doesn't hold (a COM object, its method table, an HSTRING's buffer), so
// the collector never moves it.
func addr(a uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&a)) }

// call calls method idx of COM object obj. Its arguments are often a
// Go variable's address as a uintptr, so they are kept on the heap and
// alive for the call, as for LazyProc.Call: a moved stack would leave
// Windows writing where the variable was.
//
//go:uintptrescapes
func call(obj uintptr, idx int, args ...uintptr) error {
	vtbl := *(*uintptr)(addr(obj))
	fn := *(*uintptr)(unsafe.Add(addr(vtbl), uintptr(idx)*unsafe.Sizeof(uintptr(0))))
	hr, _, _ := syscall.SyscallN(fn, append([]uintptr{obj}, args...)...)
	if int32(hr) < 0 {
		return fmt.Errorf("WinRT error 0x%08x", uint32(hr))
	}
	return nil
}

func free(obj uintptr) {
	if obj != 0 {
		call(obj, release)
	}
}

func hstring(s string) (uintptr, error) {
	u, err := windows.UTF16FromString(s)
	if err != nil {
		return 0, err
	}
	var h uintptr
	hr, _, _ := procWindowsCreateString.Call(uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(unsafe.Pointer(&h)))
	if int32(hr) < 0 {
		return 0, fmt.Errorf("WindowsCreateString: 0x%08x", uint32(hr))
	}
	return h, nil
}

func gostring(h uintptr) string {
	if h == 0 {
		return ""
	}
	var n uint32
	p, _, _ := procWindowsGetStringRaw.Call(h, uintptr(unsafe.Pointer(&n)))
	if p == 0 || n == 0 {
		return ""
	}
	return windows.UTF16ToString(unsafe.Slice((*uint16)(addr(p)), n))
}

func factory(class string, iid windows.GUID) (uintptr, error) {
	h, err := hstring(class)
	if err != nil {
		return 0, err
	}
	defer procWindowsDeleteString.Call(h)
	var f uintptr
	hr, _, _ := procRoGetActivationFactory.Call(h, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&f)))
	if int32(hr) < 0 {
		return 0, fmt.Errorf("%s: WinRT error 0x%08x", class, uint32(hr))
	}
	return f, nil
}

// winState is what the reading thread keeps: the recognizers, English's
// first (keys, addresses and numbers are written in its letters), the
// user's own languages' after it when they aren't English, and the
// factories each read needs.
type winState struct {
	engines []uintptr
	names   []string
	max     int
	bitmaps uintptr
	buffers uintptr
}

func (w *winOCR) loop(ready chan<- error) {
	runtime.LockOSThread()
	// RoInitialize(RO_INIT_MULTITHREADED): S_FALSE (already) is fine
	if hr, _, _ := procRoInitialize.Call(1); int32(hr) < 0 && uint32(hr) != 0x80010106 {
		ready <- fmt.Errorf("RoInitialize: 0x%08x", uint32(hr))
		return
	}
	st, err := winStart()
	if err != nil {
		ready <- err
		return
	}
	w.name = "Windows OCR (" + strings.Join(st.names, ", ") + ")"
	ready <- nil
	for j := range w.work {
		lines, err := st.read(j.img)
		j.done <- winDone{lines, err}
	}
}

func winStart() (*winState, error) {
	if err := procRoGetActivationFactory.Find(); err != nil {
		return nil, err
	}
	statics, err := factory("Windows.Media.Ocr.OcrEngine", iidOcrEngineStatics)
	if err != nil {
		return nil, err
	}
	defer free(statics)
	st := &winState{}
	var max uint32
	if call(statics, ocrMaxImageDimension, uintptr(unsafe.Pointer(&max))) == nil && max > 0 {
		st.max = int(max)
	} else {
		st.max = 10000
	}
	add := func(e uintptr) {
		if e == 0 {
			return
		}
		name := ""
		var lang uintptr
		if call(e, ocrRecognizerLanguage, uintptr(unsafe.Pointer(&lang))) == nil && lang != 0 {
			var tag uintptr
			if call(lang, langTag, uintptr(unsafe.Pointer(&tag))) == nil {
				name = gostring(tag)
				procWindowsDeleteString.Call(tag)
			}
			free(lang)
		}
		for _, n := range st.names {
			if strings.EqualFold(n, name) {
				free(e)
				return
			}
		}
		if strings.HasPrefix(strings.ToLower(name), "en") {
			for _, n := range st.names {
				if strings.HasPrefix(strings.ToLower(n), "en") {
					free(e) // one English recognizer is enough
					return
				}
			}
		}
		st.engines, st.names = append(st.engines, e), append(st.names, name)
	}
	if langs, err := factory("Windows.Globalization.Language", iidLanguageFactory); err == nil {
		if h, err := hstring("en-US"); err == nil {
			var lang uintptr
			if call(langs, langCreate, h, uintptr(unsafe.Pointer(&lang))) == nil {
				var ok bool
				if call(statics, ocrIsLanguageSupported, lang, uintptr(unsafe.Pointer(&ok))) == nil && ok {
					var e uintptr
					if call(statics, ocrTryCreateFromLang, lang, uintptr(unsafe.Pointer(&e))) == nil {
						add(e)
					}
				}
				free(lang)
			}
			procWindowsDeleteString.Call(h)
		}
		free(langs)
	}
	var e uintptr
	if call(statics, ocrTryCreateFromProfile, uintptr(unsafe.Pointer(&e))) == nil {
		add(e)
	}
	if len(st.engines) == 0 {
		return nil, errors.New("Windows has no OCR language installed")
	}
	if st.bitmaps, err = factory("Windows.Graphics.Imaging.SoftwareBitmap", iidSoftwareBitmapStatics); err != nil {
		return nil, err
	}
	if st.buffers, err = factory("Windows.Security.Cryptography.CryptographicBuffer", iidCryptographicBufferStatic); err != nil {
		return nil, err
	}
	return st, nil
}

// read reads img with each recognizer, scaled down first when it is
// larger than they read, the boxes scaled back up.
func (st *winState) read(img *image.RGBA) ([]Line, error) {
	b := img.Rect
	scale := 1.0
	src := img
	if d := max(b.Dx(), b.Dy()); d > st.max {
		scale = float64(d) / float64(st.max)
		w, h := max(1, int(float64(b.Dx())/scale)), max(1, int(float64(b.Dy())/scale))
		src = image.NewRGBA(image.Rect(0, 0, w, h))
		xdraw.ApproxBiLinear.Scale(src, src.Rect, img, b, xdraw.Src, nil)
	}
	bgra := make([]byte, len(src.Pix))
	for i := 0; i+3 < len(src.Pix); i += 4 {
		bgra[i], bgra[i+1], bgra[i+2], bgra[i+3] = src.Pix[i+2], src.Pix[i+1], src.Pix[i], src.Pix[i+3]
	}
	var buf uintptr
	if err := call(st.buffers, bufferFromByteArray, uintptr(len(bgra)), uintptr(unsafe.Pointer(&bgra[0])), uintptr(unsafe.Pointer(&buf))); err != nil {
		return nil, fmt.Errorf("CryptographicBuffer: %w", err)
	}
	defer free(buf)
	var bmp uintptr
	if err := call(st.bitmaps, bitmapCopyFromBuffer, buf, pixelBgra8, uintptr(src.Rect.Dx()), uintptr(src.Rect.Dy()), uintptr(unsafe.Pointer(&bmp))); err != nil {
		return nil, fmt.Errorf("SoftwareBitmap: %w", err)
	}
	defer func() {
		// SoftwareBitmap is IClosable: its pixels go now, not with the
		// last reference
		var c uintptr
		if call(bmp, qi, uintptr(unsafe.Pointer(&iidClosable)), uintptr(unsafe.Pointer(&c))) == nil {
			call(c, 6)
			free(c)
		}
		free(bmp)
	}()
	var all []Line
	for _, e := range st.engines {
		lines, err := recognize(e, bmp, scale)
		if err != nil {
			return nil, err
		}
		all = append(all, lines...)
	}
	return all, nil
}

func recognize(engine, bmp uintptr, scale float64) ([]Line, error) {
	var op uintptr
	if err := call(engine, ocrRecognizeAsync, bmp, uintptr(unsafe.Pointer(&op))); err != nil {
		return nil, fmt.Errorf("RecognizeAsync: %w", err)
	}
	defer free(op)
	var info uintptr
	if err := call(op, qi, uintptr(unsafe.Pointer(&iidAsyncInfo)), uintptr(unsafe.Pointer(&info))); err != nil {
		return nil, err
	}
	defer free(info)
	deadline := time.Now().Add(time.Minute)
	for {
		var status int32
		if err := call(info, asyncStatus, uintptr(unsafe.Pointer(&status))); err != nil {
			return nil, err
		}
		if status == asyncCompleted {
			break
		}
		if status != asyncStarted {
			var code int32
			call(info, asyncErrorCode, uintptr(unsafe.Pointer(&code)))
			return nil, fmt.Errorf("RecognizeAsync ended with status %d (0x%08x)", status, uint32(code))
		}
		if time.Now().After(deadline) {
			call(info, 9) // Cancel
			return nil, errors.New("RecognizeAsync took over a minute")
		}
		time.Sleep(2 * time.Millisecond)
	}
	var res uintptr
	if err := call(op, asyncGetResults, uintptr(unsafe.Pointer(&res))); err != nil {
		return nil, err
	}
	defer free(res)
	var lv uintptr
	if err := call(res, resultLines, uintptr(unsafe.Pointer(&lv))); err != nil {
		return nil, err
	}
	defer free(lv)
	var out []Line
	err := each(lv, func(line uintptr) error {
		var wv uintptr
		if err := call(line, lineWords, uintptr(unsafe.Pointer(&wv))); err != nil {
			return err
		}
		defer free(wv)
		var l Line
		err := each(wv, func(word uintptr) error {
			var r struct{ X, Y, W, H float32 }
			if err := call(word, wordRect, uintptr(unsafe.Pointer(&r))); err != nil {
				return err
			}
			var h uintptr
			if err := call(word, wordText, uintptr(unsafe.Pointer(&h))); err != nil {
				return err
			}
			t := gostring(h)
			procWindowsDeleteString.Call(h)
			if t == "" {
				return nil
			}
			box := image.Rect(int(float64(r.X)*scale), int(float64(r.Y)*scale), int(float64(r.X+r.W)*scale+0.999), int(float64(r.Y+r.H)*scale+0.999))
			l = append(l, Word{Text: t, Box: box, Space: len(l) > 0 && spaced(l[len(l)-1].Text, t)})
			return nil
		})
		if len(l) > 0 {
			out = append(out, l)
		}
		return err
	})
	return out, err
}

// each calls fn with each item of the IVectorView v, released after.
func each(v uintptr, fn func(uintptr) error) error {
	var n uint32
	if err := call(v, vectorSize, uintptr(unsafe.Pointer(&n))); err != nil {
		return err
	}
	for i := uint32(0); i < n; i++ {
		var it uintptr
		if err := call(v, vectorGetAt, uintptr(i), uintptr(unsafe.Pointer(&it))); err != nil {
			return err
		}
		err := fn(it)
		free(it)
		if err != nil {
			return err
		}
	}
	return nil
}
