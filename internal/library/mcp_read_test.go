package library

import (
	"encoding/json"
	"math/rand/v2"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

// rpcLines are messages as servers write them, the odd ones too.
var rpcLines = []string{
	`{"jsonrpc":"2.0","id":1,"result":{"content":[{"type":"text","text":"hi"}]}}`,
	`{"result":{"a":[1,2,{"b":null}]},"id":"magpie-3","jsonrpc":"2.0"}`,
	" \t{ \"jsonrpc\" : \"2.0\" , \"id\" : 7 , \"result\" : { \"a\" : 1 } } \r\n",
	`{"jsonrpc":"2.0","id":1,"result":null}`,
	`{"jsonrpc":"2.0","id":null,"result":{}}`,
	`{"jsonrpc":"2.0","method":"notifications/progress","params":{"progress":0.5}}`,
	`{"jsonrpc":"2.0","id":4,"method":"roots\/list"}`,
	`{"jsonrpc":"2.0","id":4,"method":"\u0072oots/list","params":[]}`,
	`{"jsonrpc":"2.0","id":4,"method":"caf\ud800"}`,
	"{\"jsonrpc\":\"2.0\",\"id\":4,\"method\":\"caf\xff\"}",
	"{\"jsonrpc\":\"2.0\",\"id\":4,\"result\":\"caf\xff\"}",
	`{"jsonrpc":"2.0","id":4,"method":null}`,
	`{"jsonrpc":"2.0","id":4,"method":5}`,
	`{"jsonrpc":"2.0","id":5,"error":{"code":-32601,"message":"no such method","data":{"a":1}}}`,
	`{"jsonrpc":"2.0","id":5,"error":null}`,
	`{"jsonrpc":"2.0","id":5,"error":"down"}`,
	`{"jsonrpc":"2.0","id":5,"error":{"message":"down"},"result":{}}`,
	`{"jsonrpc":"2.0","ID":6,"Result":{"a":1}}`,
	`{"jsonrpc":"2.0","id":6,"id":7,"result":{"a":1},"result":{"b":2}}`,
	`{"jsonrpc":"2.0","method":"a","method":"b"}`,
	`{"jsonrpc":"2.0","id":6,"\u0072esult":{"a":1}}`,
	`{"jsonrpc":"2.0","id":6,"result":{"a":1},"_meta":{"x":1}}`,
	`{"jsonrpc":2,"id":6,"result":{"a":1}}`,
	`{"jsonrpc":"2.0","id":6,"result":{"a":1}} trailing`,
	`{"jsonrpc":"2.0","id":6,"result":{"a":1}`,
	`{"jsonrpc":"2.0","id":6,"result":{"a":1,}}`,
	`{"jsonrpc":"2.0","id":06,"result":{}}`,
	`{"jsonrpc":"2.0","id":6,"result":}`,
	`[{"jsonrpc":"2.0","id":6,"result":{}}]`,
	`{}`, `null`, `5`, `"text"`, ``, ` `, `Listening on stdio`, `{"level":"info","msg":"up"}`,
}

// TestRPCReadAsJSON: a message is read as encoding/json reads it, the odd
// ones and broken ones too, whichever way.
func TestRPCReadAsJSON(t *testing.T) {
	quick := 0
	check := func(line string) {
		t.Helper()
		var want rpcMsg
		wantErr := json.Unmarshal([]byte(line), &want)
		for how, read := range map[string]func(*rpcMsg, []byte) error{"read": (*rpcMsg).read, "view": (*rpcMsg).view} {
			var got rpcMsg
			if err := read(&got, []byte(line)); (err != nil) != (wantErr != nil) {
				t.Fatalf("%s of %q: %v, encoding/json says %v", how, line, err, wantErr)
			}
			if wantErr == nil && !reflect.DeepEqual(got, want) {
				t.Fatalf("%s of %q:\n got %+v\nwant %+v", how, line, got, want)
			}
		}
		if _, ok := rpcPartsOf([]byte(line)); ok {
			quick++
		}
	}
	for _, line := range rpcLines {
		check(line)
	}
	if quick < 8 {
		t.Errorf("%d read in one pass", quick)
	}
	rnd := rand.New(rand.NewPCG(3, 4))
	const odd = "{}[]\",:\\ u0e-.tfn\n\xff"
	for i := range 60000 {
		b := []byte(rpcLines[i%len(rpcLines)])
		for range 1 + i%2 {
			if len(b) == 0 {
				break
			}
			at := rnd.IntN(len(b))
			switch rnd.IntN(3) {
			case 0:
				b[at] = odd[rnd.IntN(len(odd))]
			case 1:
				b = append(b[:at], b[at+1:]...)
			default:
				b = append(b[:at], append([]byte{odd[rnd.IntN(len(odd))]}, b[at:]...)...)
			}
		}
		check(string(b))
	}
}

// TestRPCReadIsItsOwn: what is read of a scanner's line stays as it was
// when the next line is written over it.
func TestRPCReadIsItsOwn(t *testing.T) {
	for _, line := range []string{rpcLines[0], rpcLines[5], rpcLines[6]} {
		b := []byte(line)
		var got, want rpcMsg
		if got.read(b) != nil || json.Unmarshal([]byte(line), &want) != nil {
			t.Fatal(line)
		}
		for i := range b {
			b[i] = 'x'
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s became %+v", line, got)
		}
	}
}

// TestRPCReadCopiesOnce: a picture of 2 MB in a tool's answer is copied once
// from a line that will be written over, and not at all from an answer that
// won't.
func TestRPCReadCopiesOnce(t *testing.T) {
	if raceOn {
		t.Skip("the race detector allocates too")
	}
	b := []byte(`{"jsonrpc":"2.0","id":3,"result":{"content":[{"type":"image","data":"` + strings.Repeat("iVBOR+/0", 256<<10) + `"}]}}`)
	took := func(read func(*rpcMsg, []byte) error) uint64 {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		for range 4 {
			var m rpcMsg
			if read(&m, b) != nil || len(m.Result) < 2<<20 {
				t.Fatal("not read")
			}
		}
		runtime.ReadMemStats(&after)
		return (after.TotalAlloc - before.TotalAlloc) / 4
	}
	if n := took((*rpcMsg).read); n > 5<<20/2 {
		t.Errorf("a line's: %d KB for 2 MB", n>>10)
	}
	if n := took((*rpcMsg).view); n > 64<<10 {
		t.Errorf("an answer's: %d KB, want next to none", n>>10)
	}
}
