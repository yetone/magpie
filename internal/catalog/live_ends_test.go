package catalog

import "testing"

// A list's shutdown_date is a day, a time on it, or nothing that can be
// read, which is no day at all.
func TestEndsOn(t *testing.T) {
	for _, tc := range []struct {
		in   any
		want string
	}{
		{"2027-01-06", "2027-01-06"},
		{" 2027-01-06 ", "2027-01-06"},
		{"2027-01-06T00:00:00Z", "2027-01-06"},
		{nil, ""}, {"", ""}, {"null", ""}, {"soon", ""}, {"2027-13-06", ""}, {"01/06/2027", ""},
		{1799193600.0, ""}, {true, ""}, {[]any{"2027-01-06"}, ""}, {map[string]any{"on": "2027-01-06"}, ""},
	} {
		if got := endsOn(tc.in); got != tc.want {
			t.Errorf("endsOn(%v) = %q, want %q", tc.in, got, tc.want)
		}
	}
	got := Unique([]Model{{ID: "a"}, {ID: "a", Ends: "2027-01-06"}})
	if len(got) != 1 || got[0].Ends != "2027-01-06" {
		t.Errorf("listed twice: %+v", got)
	}
}
