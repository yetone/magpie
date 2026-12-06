package catalog

import "testing"

// Z-Image draws on an images API, including when a relay namespaces its
// model id; a similar name or a video model doesn't select that API.
func TestZImageUsesImagesAPI(t *testing.T) {
	for _, c := range []struct {
		id   string
		want bool
	}{
		{"z-image", true},
		{"z-image-turbo", true},
		{"Z-Image-Turbo", true},
		{"alibaba/z-image-turbo", true},
		{"z-images", false},
		{"not-z-image-turbo", false},
		{"z-image-turbo-video", false},
		{"gemini-4-neon-image", false},
	} {
		if got := ImagesAPI(c.id); got != c.want {
			t.Errorf("ImagesAPI(%q) = %v, want %v", c.id, got, c.want)
		}
	}
}
