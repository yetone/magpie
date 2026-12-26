package proc

import (
	"fmt"
	"io"
	"net"
	"os"
	"runtime"
	"strconv"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv"
)

// The tests run in a home of their own, never the user's real files.
// With MAGPIE_PROC_RAN set, the test binary stands in for a program a
// probe asks its version (guiexe_windows_test.go): it notes that it was
// started there and answers.
//
// With MAGPIE_PROC_SLEEP set, it runs until its stdin closes
// (listener_test.go).
//
// With MAGPIE_PROC_LISTEN set to an address, it listens there first, says
// "listening" and then runs the same way (holder_test.go).
//
// With MAGPIE_PROC_DIAL set to an address, it connects there, says its
// end of the connection and then runs the same way (conn_test.go).
//
// With MAGPIE_PROC_HOLD set to a number of MiB, it holds that much
// resident until it is killed (rss_unix_test.go).
//
// With MAGPIE_PROC_ENV set, it prints the environment it was left with,
// one variable a line, which is what it would hand a program it started
// (hostauth_test.go).
//
// With MAGPIE_PROC_EXEC set, it puts another program in its own place
// (exec_test.go).
func TestMain(m *testing.M) {
	if what := os.Getenv("MAGPIE_PROC_EXEC"); what != "" {
		execChild(what)
		os.Exit(0)
	}
	if os.Getenv("MAGPIE_PROC_ENV") != "" {
		for _, e := range os.Environ() {
			fmt.Println(e)
		}
		os.Exit(0)
	}
	if mib, err := strconv.Atoi(os.Getenv("MAGPIE_PROC_HOLD")); err == nil && mib > 0 {
		b := make([]byte, mib<<20)
		for i := 0; i < len(b); i += 4096 {
			b[i] = 1
		}
		fmt.Println("holding")
		time.Sleep(time.Hour)
		runtime.KeepAlive(b)
		os.Exit(0)
	}
	if addr := os.Getenv("MAGPIE_PROC_LISTEN"); addr != "" {
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			fmt.Println("error", err)
			os.Exit(1)
		}
		defer ln.Close()
		fmt.Println("listening")
		io.Copy(io.Discard, os.Stdin)
		os.Exit(0)
	}
	if addr := os.Getenv("MAGPIE_PROC_DIAL"); addr != "" {
		c, err := net.Dial("tcp", addr)
		if err != nil {
			fmt.Println("error", err)
			os.Exit(1)
		}
		defer c.Close()
		fmt.Println(c.LocalAddr())
		io.Copy(io.Discard, os.Stdin)
		os.Exit(0)
	}
	if os.Getenv("MAGPIE_PROC_SLEEP") != "" {
		io.Copy(io.Discard, os.Stdin)
		os.Exit(0)
	}
	if ran := os.Getenv("MAGPIE_PROC_RAN"); ran != "" {
		if f, err := os.OpenFile(ran, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
			fmt.Fprintln(f, os.Args[0])
			f.Close()
		}
		fmt.Println("2.2.5")
		os.Exit(0)
	}
	testenv.Main(m)
}
