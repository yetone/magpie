package cli

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/settings"
)

// `gateway-key limit <id> month --reset-day 15 --reset-at 09:30 --zone …`
// renews the key's month on the 15th (OoopsHh on X); the flags are a
// month limit's only, and in range.
func TestParseMonthlyResetLimit(t *testing.T) {
	usage := errors.New("usage")
	l, err := parseKeyLimit("month", []string{"--reset-day", "15", "--reset-at=09:30", "--zone", "Asia/Shanghai", "--cost", "20"}, usage)
	if err != nil || l.Period != "month" || l.Monthly == nil || *l.Monthly != (access.MonthlyReset{Day: 15, Hour: 9, Minute: 30, Zone: "Asia/Shanghai"}) {
		t.Fatalf("%+v %v", l, err)
	}
	if l, err := parseKeyLimit("month", []string{"--cost", "20"}, usage); err != nil || l.Monthly != nil {
		t.Fatalf("a plain month: %+v %v", l, err)
	}
	for _, c := range []struct {
		window string
		args   []string
	}{
		{"week", []string{"--reset-day", "15", "--cost", "1"}},
		{"10d", []string{"--reset-day", "15", "--cost", "1"}},
		{"month", []string{"--reset-day", "0", "--cost", "1"}},
		{"month", []string{"--reset-day", "32", "--cost", "1"}},
		{"month", []string{"--reset-day", "15", "--reset-at", "24:00", "--cost", "1"}},
		{"month", []string{"--reset-day", "15", "--reset-at", "9", "--cost", "1"}},
		{"month", []string{"--reset-at", "09:30", "--cost", "1"}},
		{"month", []string{"--zone", "UTC", "--cost", "1"}},
	} {
		if l, err := parseKeyLimit(c.window, c.args, usage); err == nil {
			t.Errorf("%s %v taken: %+v", c.window, c.args, l)
		}
	}
}

// The CLI keeps the reset, says it, and sets the month from the 15th of a
// key that has it beside a month from the 1st.
func TestGatewayKeyMonthlyResetCLI(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := settings.Save(settings.Settings{LAN: true}); err != nil {
		t.Fatal(err)
	}
	call := func(args ...string) (string, error) {
		var out bytes.Buffer
		err := gatewayKeysTo(&out, append([]string{"gateway-key"}, args...))
		return out.String(), err
	}
	if _, err := call("add", "Phone"); err != nil {
		t.Fatal(err)
	}
	keys, _ := access.List()
	id := keys[0].ID
	if _, err := call("limit", id, "month", "--cost", "5"); err != nil {
		t.Fatal(err)
	}
	got, err := call("limit", id, "add", "month", "--reset-day", "31", "--zone", "Asia/Shanghai", "--cost", "20")
	if err != nil || !strings.Contains(got, "per month from day 31 at 00:00 (Asia/Shanghai)") || !strings.Contains(got, "per month,") {
		t.Fatal(got, err)
	}
	// the one from the 31st, of two months
	if _, err := call("limit", id, "month", "--reset-day", "31", "--zone", "Asia/Shanghai", "--cost", "30"); err != nil {
		t.Fatal(err)
	}
	keys, _ = access.List()
	ls := keys[0].Limits()
	if len(ls) != 2 || ls[0].Monthly != nil || ls[0].Cost != 5 || ls[1].Monthly == nil || ls[1].Cost != 30 {
		t.Fatalf("kept %+v %+v", ls[0], ls[1])
	}
	if got, _ := call("list"); !strings.Contains(got, "per month from day 31") {
		t.Fatal(got)
	}
}
