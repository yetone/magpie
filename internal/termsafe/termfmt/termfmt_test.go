package termfmt

import (
	"errors"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

const (
	in   = "\x1b[1mbold\x1b[0m \x1b]52;c;aGk=\x07\x1b[2J\r\u009b2K end"
	want = "\x1b[1mbold\x1b[0m ]52;c;aGk=[2J2K end"
)

func TestEveryPrintIsKeptToStyledText(t *testing.T) {
	var b strings.Builder
	take := func() string { s := b.String(); b.Reset(); return s }
	Fprint(&b, in)
	if got := take(); got != want {
		t.Errorf("Fprint wrote %q", got)
	}
	Fprintf(&b, "%s|%d", in, 7)
	if got := take(); got != want+"|7" {
		t.Errorf("Fprintf wrote %q", got)
	}
	Fprintln(&b, in, errors.New(in))
	if got := take(); got != want+" "+want+"\n" {
		t.Errorf("Fprintln wrote %q", got)
	}

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	Print(in)
	Printf("|%s|", in)
	Println(in)
	os.Stdout = old
	w.Close()
	got, _ := io.ReadAll(r)
	if string(got) != want+"|"+want+"|"+want+"\n" {
		t.Errorf("Print, Printf and Println wrote %q", got)
	}
}

func TestErrorfWraps(t *testing.T) {
	if err := Errorf("why: %w", io.EOF); !errors.Is(err, io.EOF) || err.Error() != "why: EOF" {
		t.Errorf("Errorf gave %v", err)
	}
}
