package masking

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image"
	"image/jpeg"
	"math/rand/v2"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/gwmw"
	"github.com/yetone/magpie/internal/imgmask"
	"github.com/yetone/magpie/internal/settings"
)

// apart are n images of data, each another by the bytes after its end.
func apart(t *testing.T, data string, n int) []string {
	t.Helper()
	b, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		t.Fatal(err)
	}
	all := make([]string, n)
	for i := range all {
		all[i] = base64.StdEncoding.EncodeToString(fmt.Appendf(bytes.Clone(b), "%04d", i))
	}
	return all
}

// askOf is a request with each of images, of media type typ.
func askOf(typ string, images []string) []byte {
	var b strings.Builder
	b.WriteString(`{"messages":[{"role":"user","content":[`)
	for i, data := range images {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(`{"type":"image","source":{"type":"base64","media_type":"` + typ + `","data":"` + data + `"}}`)
	}
	b.WriteString(`]}]}`)
	return []byte(b.String())
}

// untilGone reads an email in each image, once the request it is for has
// gone.
type untilGone struct {
	reader
	gone  <-chan struct{}
	asked chan struct{}
	once  sync.Once
	count atomic.Int32
}

func (u *untilGone) Read(m *image.RGBA) ([]imgmask.Line, error) {
	u.count.Add(1)
	u.once.Do(func() { close(u.asked) })
	<-u.gone
	return u.reader.Read(m)
}

// A request that ends while its images are read has no more of them read,
// two at a time at most, and isn't sent on with one unread: each of its 40
// images was read before, whoever had gone.
func TestImagesOfAGoneRequestAreReadNoFurther(t *testing.T) {
	imageSettings(t, settings.Settings{})
	ctx, gone := context.WithCancel(t.Context())
	defer gone()
	u := &untilGone{gone: ctx.Done(), asked: make(chan struct{})}
	t.Cleanup(imgmask.SetEngine(u))
	body := askOf("image/png", apart(t, whitePNG(t), 40))
	ended := make(chan error, 1)
	go func() {
		_, err := gwmw.Safely(func() []byte {
			b, _ := Masker{}.JSONHitsContext(ctx, body)
			return b
		})
		ended <- err
	}()
	<-u.asked
	gone()
	if err := <-ended; err == nil || !strings.Contains(err.Error(), "context canceled") {
		t.Errorf("the request went on: %v", err)
	}
	if n := u.count.Load(); n > 2 {
		t.Errorf("%d images were read for a request that was gone", n)
	}
}

// A request whose images grow past the bound by being covered is held
// back, not sent with a value showing: a JPEG packed hard is written again
// at quality 92, here three times its size.
func TestCoveredImagesHaveABound(t *testing.T) {
	imageSettings(t, settings.Settings{})
	was := coveredMost
	coveredMost = 512 << 10
	t.Cleanup(func() { coveredMost = was })
	t.Cleanup(imgmask.SetEngine(&reader{}))
	m := image.NewGray(image.Rect(0, 0, 512, 512))
	noise := rand.New(rand.NewPCG(1, 2))
	for i := range m.Pix {
		m.Pix[i] = byte(noise.Uint32())
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, m, &jpeg.Options{Quality: 2}); err != nil {
		t.Fatal(err)
	}
	all := apart(t, base64.StdEncoding.EncodeToString(b.Bytes()), 40)
	ask := func(n int) ([]byte, error) {
		return gwmw.Safely(func() []byte {
			b, _ := Masker{}.JSONHitsContext(t.Context(), askOf("image/jpeg", all[:n]))
			return b
		})
	}
	one, err := ask(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(one) < 3*len(all[0]) {
		t.Fatalf("an image of %d bytes went as %d: the case is one that grows", len(all[0]), len(one))
	}
	t.Logf("an image of %d bytes goes as %d", len(all[0]), len(one))
	if got, err := ask(40); err == nil || !strings.Contains(err.Error(), "covered") {
		t.Errorf("a request of %d bytes went on as %d: %v", 40*len(all[0]), len(got), err)
	}
}
