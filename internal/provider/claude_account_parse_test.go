package provider

import (
	"encoding/json"
	"fmt"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

// bigClaudeState is a Claude Code state file of ~490 KB like a real one:
// the account a third of the way in, a large projects map after it.
func bigClaudeState() []byte {
	var b strings.Builder
	b.WriteString(`{"numStartups":412,"cachedGrowthBookFeatures":{`)
	for i := range 1500 {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `"feature_%d":{"value":true,"rule":"r-%d","weights":[0.5,0.25,0.25]}`, i, i)
	}
	b.WriteString(`},"oauthAccount":{"accountUuid":"00000000-0000-4000-8000-000000000000","emailAddress":"a@example.com","organizationUuid":"11111111-1111-4111-8111-111111111111","billingType":"stripe_subscription","seatCount":5,"rate":1.50},"projects":{`)
	for i := range 900 {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `"/Users/someone/work/project-%04d":{"allowedTools":[],"hasTrustDialogAccepted":true,"lastCost":0.1234,"lastSessionId":"%08d-0000-4000-8000-000000000000","history":["a prompt of some length to fill the file like a real one does"]}`, i, i)
	}
	b.WriteString(`}}`)
	return []byte(b.String())
}

// TestParseClaudeAccount: the account comes out as the decoder gave it,
// numbers kept as written; none, null or a file that doesn't parse is no
// account.
func TestParseClaudeAccount(t *testing.T) {
	acct, err := parseClaudeAccount(bigClaudeState())
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"accountUuid": "00000000-0000-4000-8000-000000000000", "emailAddress": "a@example.com",
		"organizationUuid": "11111111-1111-4111-8111-111111111111", "billingType": "stripe_subscription",
		"seatCount": json.Number("5"), "rate": json.Number("1.50"),
	}
	if !reflect.DeepEqual(acct, want) {
		t.Fatalf("account = %#v\nwant %#v", acct, want)
	}
	for _, in := range []string{`{}`, `{"oauthAccount":null}`, `{"projects":{}}`} {
		if acct, err := parseClaudeAccount([]byte(in)); err != nil || acct != nil {
			t.Fatalf("%s: %v, %v; want no account", in, acct, err)
		}
	}
	for _, in := range []string{``, `{"oauthAccount":{"a":`, `[1]`} {
		if _, err := parseClaudeAccount([]byte(in)); err == nil {
			t.Fatalf("%q parsed", in)
		}
	}
}

// TestParseClaudeAccountCopiesNoFile: a parse of a ~490 KB state file
// allocates about the account, not a copy of the file.
func TestParseClaudeAccountCopiesNoFile(t *testing.T) {
	b := bigClaudeState()
	parseClaudeAccount(b)
	var m0, m1 runtime.MemStats
	runtime.ReadMemStats(&m0)
	const n = 10
	for range n {
		if _, err := parseClaudeAccount(b); err != nil {
			t.Fatal(err)
		}
	}
	runtime.ReadMemStats(&m1)
	if per := (m1.TotalAlloc - m0.TotalAlloc) / n; per > uint64(len(b))/20 {
		t.Fatalf("a parse of %d bytes allocated %d bytes, want under %d", len(b), per, len(b)/20)
	}
}

func BenchmarkParseClaudeAccount(b *testing.B) {
	in := bigClaudeState()
	b.Logf("state file: %d bytes", len(in))
	b.ReportAllocs()
	for b.Loop() {
		if _, err := parseClaudeAccount(in); err != nil {
			b.Fatal(err)
		}
	}
}
