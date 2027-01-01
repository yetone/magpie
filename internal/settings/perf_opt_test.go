package settings

import (
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv"
)

func refClock(at string) (hour, min int, ok bool) {
	for _, layout := range []string{"15:04", "15:04:05"} {
		if t, err := time.Parse(layout, at); err == nil {
			return t.Hour(), t.Minute(), true
		}
	}
	return 0, 0, false
}

func TestClockMatchesTimeParse(t *testing.T) {
	cases := []string{
		"", "0", "00", "9:0", "9:05", "0:00", "6:00", "06:00", "09:05",
		"12:34", "23:59", "24:00", "25:00", "-1:00", "06:60", "6:5", "06:5",
		"00:00:00", "6:00:00", "9:05:59", "9:05:60", "21:30:00", "23:59:59",
		"24:00:00", "9:05:00.5", "09:05:00.123", "09:05:00,5", "09:05:00.",
		"09:05:00.123456789", "09:05:00.1234567890", "9:05:5", "09:05:5",
		" 09:00", "09:00 ", " 9:00", "ab:cd", "6am", "12:34:56x", "12-34",
		"a:00", "0a:00", "00:a0", "00:00:a0", "123:00",
	}
	for _, tc := range cases {
		gh, gm, gok := Clock(tc)
		wh, wm, wok := refClock(tc)
		if gh != wh || gm != wm || gok != wok {
			t.Errorf("Clock(%q) = (%d, %d, %v), want (%d, %d, %v)", tc, gh, gm, gok, wh, wm, wok)
		}
	}
	for _, tc := range []string{"", "9:05", "06:00", "21:30:45", "bad"} {
		allocs := testenv.AllocsPerRun(100, func() {
			_, _, _ = Clock(tc)
		})
		if allocs != 0 {
			t.Errorf("Clock(%q) allocated %.1f times/op, want 0", tc, allocs)
		}
	}
}

func TestSharedDefaultTextSizeSwap(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	orig := DefaultTextSize
	t.Cleanup(func() { DefaultTextSize = orig })

	DefaultTextSize = func() int { return 14 }
	if got := Shared().TextSize; got != 14 {
		t.Fatalf("Shared().TextSize = %d, want 14", got)
	}
	DefaultTextSize = func() int { return 16 }
	if got := Shared().TextSize; got != 16 {
		t.Fatalf("after swap Shared().TextSize = %d, want 16", got)
	}
	if got := Load().TextSize; got != 16 {
		t.Fatalf("after swap Load().TextSize = %d, want 16", got)
	}
}

func TestSettingsCloneDeepCopy(t *testing.T) {
	b := true
	n := 3
	orig := Settings{
		Theme:            "dark",
		Lightweight:      &b,
		RefusalRetries:   &n,
		CardHide:         []string{"a", "b"},
		ClockZones:       map[string]string{"checkinAt": "UTC"},
		ModelNames:       map[string]string{"m1": "Model 1"},
		Visible:          map[string][]string{"claude": {"a", "b"}},
		ModelHeaders:     map[string]map[string]string{"m1": {"X-A": "1"}},
		OTel:             OTel{Enabled: true, Headers: map[string]string{"Auth": "x"}},
		RedactModelScore: map[string]float64{"SECRET": 0.8},
	}
	cp := orig.clone()
	*orig.Lightweight = false
	*orig.RefusalRetries = 99
	orig.CardHide[0] = "mut"
	orig.ClockZones["checkinAt"] = "Asia/Tokyo"
	orig.ModelNames["m1"] = "Mutated"
	orig.Visible["claude"][0] = "mut"
	orig.ModelHeaders["m1"]["X-A"] = "2"
	orig.OTel.Headers["Auth"] = "y"
	orig.RedactModelScore["SECRET"] = 0.1

	if !*cp.Lightweight || *cp.RefusalRetries != 3 {
		t.Fatalf("pointer fields aliased: lightweight=%v retries=%d", *cp.Lightweight, *cp.RefusalRetries)
	}
	if cp.CardHide[0] != "a" || cp.ClockZones["checkinAt"] != "UTC" || cp.ModelNames["m1"] != "Model 1" {
		t.Fatalf("top-level slice/map aliased: %+v %+v %+v", cp.CardHide, cp.ClockZones, cp.ModelNames)
	}
	if cp.Visible["claude"][0] != "a" || cp.ModelHeaders["m1"]["X-A"] != "1" || cp.OTel.Headers["Auth"] != "x" || cp.RedactModelScore["SECRET"] != 0.8 {
		t.Fatalf("nested map/slice aliased")
	}
}
