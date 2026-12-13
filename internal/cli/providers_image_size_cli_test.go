package cli

import (
	"strings"
	"testing"
)

// magpie provider set image-size=1024 fits every image of a request to the
// provider to 1024 px before it is sent (loved0ln on X), show says so,
// image-size=off sends them as they came again, and a size out of range
// is refused and leaves the saved one alone.
func TestProviderSetImageSize(t *testing.T) {
	groupsHome(t)
	if _, err := printed(t, func() error { return providerCmd([]string{"provider", "set", "a", "image-size=1024"}) }); err != nil {
		t.Fatal(err)
	}
	if p := mustFind(t, "a"); p.ImageSide != 1024 {
		t.Fatalf("image-size=1024: %d", p.ImageSide)
	}
	out, err := printed(t, func() error { return providerCmd([]string{"provider", "a"}) })
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "image-size") || !strings.Contains(out, "1024 px") {
		t.Fatalf("show doesn't say the size:\n%s", out)
	}
	for _, v := range []string{"-1", "100", "9000", "big"} {
		err := providerCmd([]string{"provider", "set", "a", "image-size=" + v})
		if err == nil || !strings.Contains(err.Error(), "image-size:") {
			t.Errorf("image-size=%q: %v", v, err)
		}
		if mustFind(t, "a").ImageSide != 1024 {
			t.Errorf("a refused image-size=%q changed it", v)
		}
	}
	if _, err := printed(t, func() error { return providerCmd([]string{"provider", "set", "a", "image-size=768px"}) }); err != nil {
		t.Fatal(err)
	}
	if p := mustFind(t, "a"); p.ImageSide != 768 {
		t.Fatalf("image-size=768px: %d", p.ImageSide)
	}
	if _, err := printed(t, func() error { return providerCmd([]string{"provider", "set", "a", "image-size=off"}) }); err != nil {
		t.Fatal(err)
	}
	if p := mustFind(t, "a"); p.ImageSide != 0 {
		t.Fatalf("image-size=off left %d", p.ImageSide)
	}
}
