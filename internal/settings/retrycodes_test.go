package settings

import "testing"

// #10287 (HeavenZhi on X): Settings' retries are saved and read back, and
// a count past RetryCountMost or a list that isn't 400-599 codes is
// refused, the saved ones kept.
func TestRetryRulesSaved(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	st := Load()
	if st.RetryCount != nil || st.RetryCodes != "" || st.PassCodes != "" {
		t.Fatalf("unset by default: %v %q %q", st.RetryCount, st.RetryCodes, st.PassCodes)
	}
	five := 5
	st.RetryCount, st.RetryCodes, st.PassCodes = &five, "429, 500-599", "400-403"
	if err := Save(st); err != nil {
		t.Fatal(err)
	}
	got := Load()
	if got.RetryCount == nil || *got.RetryCount != 5 || got.RetryCodes != "429, 500-599" || got.PassCodes != "400-403" {
		t.Fatalf("read back %v %q %q", got.RetryCount, got.RetryCodes, got.PassCodes)
	}
	for _, edit := range []func(*Settings){
		func(s *Settings) { n := RetryCountMost + 1; s.RetryCount = &n },
		func(s *Settings) { n := -1; s.RetryCount = &n },
		func(s *Settings) { s.RetryCodes = "5xx" },
		func(s *Settings) { s.PassCodes = "200-299" },
	} {
		s := Load()
		edit(&s)
		if err := Save(s); err == nil {
			t.Errorf("saved %v %q %q", s.RetryCount, s.RetryCodes, s.PassCodes)
		}
	}
	if got := Load(); got.RetryCount == nil || *got.RetryCount != 5 || got.RetryCodes != "429, 500-599" {
		t.Fatalf("a refused save changed them: %v %q", got.RetryCount, got.RetryCodes)
	}
}
