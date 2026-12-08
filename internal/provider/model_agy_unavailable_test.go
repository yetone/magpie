package provider

import "testing"

// The agy plugin's refusal of a model one signed-in account lacks is that
// account's model, and nothing else that names agy or a model is (#9129).
func TestAgyAccountModelUnavailableWords(t *testing.T) {
	for _, tc := range []struct {
		message string
		want    bool
	}{
		{"agy bridge: model gemini-4-neon is unavailable to this agy account; another signed-in agy account lists it", true},
		{`{"message":"Antigravity (local agy CLI): agy bridge: model gemini-4-neon is unavailable to this agy account; another signed-in agy account lists it (HTTP 400, invalid_request_error)"}`, true},
		{"agy bridge: model gemini-4-carbon is unavailable to this agy account", true},
		{"agy bridge: model gemini-4-carbon is unavailable to this agy account: session/set_model timed out", true},
		{"agy bridge: model gemini-4-neon is unavailable right now", false},
		{"agy bridge: this agy account is unavailable", false},
		{"agy bridge: request field model is unavailable", false},
	} {
		if got := ModelUnserved.MatchString(tc.message); got != tc.want {
			t.Errorf("model refusal = %v, want %v for %q", got, tc.want, tc.message)
		}
	}
}
